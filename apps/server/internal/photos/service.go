package photos

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/geodata"
	"github.com/mavioai/mavio/libs/imaging"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/library/storage"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// Options configures the Photos service.
type Options struct {
	Store      core.Store
	Storages   *library.Storages
	QuietGate  *storage.QuietGate
	CacheDir   string
	UploadDir  string
	FFmpegPath string
	GeodataDir string
	// Vision returns the ready VisionProviderServiceClient from
	// plugins/photo-analysis, or nil when not installed/enabled.
	Vision func() pluginv1connect.VisionProviderServiceClient
}

// Service implements Mavio's photo & home-video ingest, caching, editing,
// memories, deduplication, vault unlock and resumable upload engine.
type Service struct {
	store       core.Store
	storages    *library.Storages
	quietGate   *storage.QuietGate
	geo         *geodata.Index
	cacheDir    string
	uploadDir   string
	ffmpegPath  string
	vision      func() pluginv1connect.VisionProviderServiceClient
	shareSecret []byte

	mu            sync.Mutex
	quotaMu       sync.Mutex
	inFlightQuota map[core.ID]int64
	hlsLocks      sync.Map
	queues        *photoQueueManager
	uploads       map[string]*uploadSession
	lockedTokens  map[string]lockedTokenEntry
}

type uploadSession struct {
	ID                 string
	UserID             core.ID
	LibraryID          core.ID
	AlbumID            *core.ID
	Filename           string
	TempPath           string
	TotalLength        int64
	Offset             int64
	ExpectedSHA256     string
	DeviceID           string
	DeviceAssetID      string
	TakenAt            time.Time
	LocalOffsetMinutes int
	LivePhotoVideoID   *core.ID
	IsLivePhotoMotion  bool
	CreatedAt          time.Time
	mu                 sync.Mutex
}

type lockedTokenEntry struct {
	UserID    core.ID
	ExpiresAt time.Time
}

// New creates a Photos Service.
func New(opts Options) *Service {
	geo := geodata.NewDefault()
	if opts.GeodataDir != "" {
		admin1Path := filepath.Join(opts.GeodataDir, "admin1CodesASCII.txt")
		if _, err := os.Stat(admin1Path); err == nil {
			if n, err := geo.LoadAdmin1File(admin1Path); err == nil {
				slog.Info("photos: loaded geonames admin1 dataset", "path", admin1Path, "regions", n)
			}
		}
		for _, cand := range []string{"cities500.txt", "cities1000.txt"} {
			p := filepath.Join(opts.GeodataDir, cand)
			if _, err := os.Stat(p); err == nil {
				if n, err := geo.LoadGeoNamesFile(p); err == nil {
					slog.Info("photos: loaded geonames dataset", "path", p, "cities", n)
					break
				}
			}
		}
	}
	cacheDir := opts.CacheDir
	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "mavio-photos-cache")
	}
	uploadDir := opts.UploadDir
	if uploadDir == "" {
		uploadDir = filepath.Join(cacheDir, "uploads")
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	return &Service{
		store:         opts.Store,
		storages:      opts.Storages,
		quietGate:     opts.QuietGate,
		geo:           geo,
		cacheDir:      cacheDir,
		uploadDir:     uploadDir,
		ffmpegPath:    opts.FFmpegPath,
		vision:        opts.Vision,
		shareSecret:   secret,
		inFlightQuota: make(map[core.ID]int64),
		queues:        newPhotoQueueManager(),
		uploads:       make(map[string]*uploadSession),
		lockedTokens:  make(map[string]lockedTokenEntry),
	}
}

// MintShareGrant signs a short-lived HMAC grant token for a password-verified
// public shared link so plaintext passwords never appear in media URLs.
func (s *Service) MintShareGrant(linkID core.ID, ttl time.Duration) string {
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	exp := time.Now().UTC().Add(ttl).Unix()
	payload := fmt.Sprintf("%s.%d", linkID.String(), exp)
	mac := hmac.New(sha256.New, s.shareSecret)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig
}

// VerifyShareGrant checks whether grant is a valid, unexpired HMAC token for linkID.
func (s *Service) VerifyShareGrant(linkID core.ID, grant string) bool {
	parts := strings.Split(grant, ".")
	if len(parts) != 3 || parts[0] != linkID.String() {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().UTC().Unix() > exp {
		return false
	}
	payload := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, s.shareSecret)
	mac.Write([]byte(payload))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(parts[2]), []byte(want))
}

// CanReadAsset enforces multi-tenant photo ownership, Locked Folder PIN vault
// isolation, partner timeline sharing, shared non-personal libraries, and
// shared album membership.
func (s *Service) CanReadAsset(ctx context.Context, user core.User, asset *core.PhotoAsset, lockedToken string) error {
	if asset.Visibility == core.PhotoVisibilityLocked {
		if asset.OwnerID != user.ID {
			return fmt.Errorf("%w: locked asset belongs to another user", core.ErrForbidden)
		}
		if !s.VerifyLockedToken(user.ID, lockedToken) {
			return fmt.Errorf("%w: locked folder requires PIN unlock", core.ErrForbidden)
		}
		return nil
	}
	if asset.OwnerID == user.ID {
		return nil
	}
	if asset.TrashedAt != nil || asset.Visibility == core.PhotoVisibilityHidden || asset.Visibility == core.PhotoVisibilityArchive {
		return fmt.Errorf("%w: cannot access photo asset", core.ErrForbidden)
	}
	// Partner sharing grants read access to non-trashed timeline assets.
	if asset.Visibility == core.PhotoVisibilityTimeline {
		if partners, err := s.store.PhotoShares().ListPartners(ctx, user.ID); err == nil {
			for _, pt := range partners {
				if pt.SharedByID == asset.OwnerID && pt.SharedWithID == user.ID {
					return nil
				}
			}
		}
	}
	// Shared library access (ONLY non-personal libraries where OwnerUserID == nil).
	access := user.EffectiveAccess()
	if lib, err := s.store.Libraries().Get(ctx, asset.LibraryID); err == nil &&
		(lib.OwnerUserID == nil || lib.OwnerUserID.IsZero()) && access.CanSeeLibrary(&lib) {
		return nil
	}
	// Shared album access (explicit member or active AutoHome member).
	if albums, err := s.store.PhotoAlbums().ListAlbumsForAsset(ctx, asset.ItemID); err == nil {
		for _, al := range albums {
			if al.OwnerID == user.ID {
				return nil
			}
			if al.AutoHome && !user.Disabled {
				return nil
			}
			if members, merr := s.store.PhotoAlbums().ListMembers(ctx, al.ID); merr == nil {
				for _, m := range members {
					if m.UserID == user.ID {
						return nil
					}
				}
			}
		}
	}
	return fmt.Errorf("%w: cannot access photo asset", core.ErrForbidden)
}

// FindPartialUpload looks up an in-progress resumable upload session matching
// userID and either expectedSHA256 or deviceAssetID so CheckAssetsBulk can
// instruct mobile clients to resume from the exact byte offset.
func (s *Service) FindPartialUpload(userID core.ID, expectedSHA, deviceAssetID string) (uploadID string, offset int64, ok bool) {
	s.mu.Lock()
	for id, sess := range s.uploads {
		if sess.UserID != userID {
			continue
		}
		if (expectedSHA != "" && sess.ExpectedSHA256 == expectedSHA) ||
			(deviceAssetID != "" && sess.DeviceAssetID == deviceAssetID) {
			off := sess.Offset
			s.mu.Unlock()
			return id, off, true
		}
	}
	s.mu.Unlock()
	if dbSess, err := s.store.PhotoExtras().FindUploadSession(context.Background(), userID, expectedSHA, deviceAssetID); err == nil && dbSess != nil {
		return dbSess.ID, dbSess.Offset, true
	}
	return "", 0, false
}

// CleanupStaleUploads removes abandoned resumable upload sessions and .part
// files older than maxAge.
func (s *Service) CleanupStaleUploads(maxAge time.Duration) int {
	if maxAge <= 0 {
		maxAge = 6 * time.Hour
	}
	cutoff := time.Now().UTC().Add(-maxAge)
	removed := 0
	s.mu.Lock()
	for id, sess := range s.uploads {
		if sess.CreatedAt.Before(cutoff) {
			_ = os.Remove(sess.TempPath)
			delete(s.uploads, id)
			removed++
		}
	}
	s.mu.Unlock()
	// Also sweep any orphaned .part files left from prior process runs.
	if entries, err := os.ReadDir(s.uploadDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".part") {
				continue
			}
			if fi, err := e.Info(); err == nil && fi.ModTime().Before(cutoff) {
				if os.Remove(filepath.Join(s.uploadDir, e.Name())) == nil {
					removed++
				}
			}
		}
	}
	if stale, err := s.store.PhotoExtras().DeleteStaleUploadSessions(context.Background(), cutoff); err == nil {
		for _, st := range stale {
			if st.TempPath != "" {
				_ = os.Remove(st.TempPath)
			}
		}
	}
	return removed
}

// DeleteAssetsPermanently permanently removes managed-upload assets (physical
// file, cached WebP tiers, Vision index vector, photo_assets row and core.Item)
// and cascades to Apple Live Photo companion videos. For read-only external
// scan libraries (ManagedUpload == false), it preserves the original disk file
// and marks the asset Hidden (clearing TrashedAt and cached tiers) so the next
// library scan never resurrects it into the timeline.
func (s *Service) DeleteAssetsPermanently(ctx context.Context, ids []core.ID) error {
	if len(ids) == 0 {
		return nil
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return err
	}
	// Expand with Apple Live Photo companion video IDs.
	expanded := make([]core.ID, 0, len(ids))
	seen := make(map[core.ID]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			expanded = append(expanded, id)
		}
		if entry, ok := bundle[id]; ok && entry.Asset.LivePhotoVideoID != nil {
			cid := *entry.Asset.LivePhotoVideoID
			if !seen[cid] {
				seen[cid] = true
				expanded = append(expanded, cid)
			}
		}
	}
	if len(expanded) > len(ids) {
		if more, merr := s.store.PhotoAssets().GetMany(ctx, expanded); merr == nil {
			bundle = more
		}
	}

	libs, _ := s.store.Libraries().List(ctx)
	managedLibs := make(map[core.ID]bool, len(libs))
	for _, l := range libs {
		if l.ManagedUpload {
			managedLibs[l.ID] = true
		}
	}

	var managedIDs, externalIDs []core.ID
	var vectorRemove []string
	for _, id := range expanded {
		vectorRemove = append(vectorRemove, id.String())
		// Always purge cached WebP tiers (original and edited).
		_ = os.RemoveAll(filepath.Join(s.cacheDir, "photos", id.String()))
		entry, ok := bundle[id]
		if ok && managedLibs[entry.Asset.LibraryID] {
			managedIDs = append(managedIDs, id)
		} else {
			externalIDs = append(externalIDs, id)
		}
	}

	// Remove from Vision vector index if active.
	if vc := s.Vision(); vc != nil && len(vectorRemove) > 0 {
		_, _ = vc.UpsertVectors(ctx, pluginv1.UpsertVectorsRequest_builder{
			RemoveItemIds: vectorRemove,
		}.Build())
	}

	// Managed upload libraries: remove physical file, photo_assets row, and core.Item.
	if len(managedIDs) > 0 {
		for _, id := range managedIDs {
			if it, ierr := s.store.Items().Get(ctx, id); ierr == nil && it.Path != "" {
				_ = os.Remove(filepath.FromSlash(it.Path))
			}
		}
		if err := s.store.PhotoAssets().Delete(ctx, managedIDs...); err != nil {
			return err
		}
		_ = s.store.Items().Delete(ctx, managedIDs...)
	}

	// External read-only libraries: suppress as Hidden & untrashed so rescan never resurrects.
	if len(externalIDs) > 0 {
		hidden := core.PhotoVisibilityHidden
		_ = s.store.PhotoAssets().SetTrashed(ctx, externalIDs, nil)
		if err := s.store.PhotoAssets().UpdateMeta(ctx, externalIDs, core.PhotoMetaPatch{Visibility: &hidden}); err != nil {
			return err
		}
	}
	return nil
}

// PurgeExpiredTrash purges all trashed photo assets older than cutoff using
// DeleteAssetsPermanently so managed files, caches and core.Items are cleaned
// up without causing rescan resurrection.
func (s *Service) PurgeExpiredTrash(ctx context.Context, cutoff time.Time) (int, error) {
	expired, err := s.store.PhotoAssets().ListExpiredTrashed(ctx, cutoff)
	if err != nil || len(expired) == 0 {
		return 0, err
	}
	ids := make([]core.ID, len(expired))
	for i, a := range expired {
		ids[i] = a.ItemID
	}
	if err := s.DeleteAssetsPermanently(ctx, ids); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// openStorageFile opens an item's path either via library.Storages (for rclone
// remote: paths and configured storages) or direct local os.Open.
func (s *Service) openStorageFile(ctx context.Context, slashPath string) (core.File, error) {
	if s.storages != nil && (strings.HasPrefix(slashPath, core.RemoteScheme) || slashPath != "") {
		if f, err := s.storages.OpenPath(ctx, slashPath); err == nil {
			return f, nil
		}
	}
	if strings.HasPrefix(slashPath, core.RemoteScheme) {
		return nil, fmt.Errorf("remote storage unavailable for %s", slashPath)
	}
	return os.Open(filepath.FromSlash(slashPath))
}

func (s *Service) readStorageFile(ctx context.Context, slashPath string) ([]byte, error) {
	if !strings.HasPrefix(slashPath, core.RemoteScheme) {
		if b, err := os.ReadFile(filepath.FromSlash(slashPath)); err == nil {
			return b, nil
		}
	}
	f, err := s.openStorageFile(ctx, slashPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// Store returns the underlying store.
func (s *Service) Store() core.Store { return s.store }

// Geo returns the offline reverse geocoding index.
func (s *Service) Geo() *geodata.Index { return s.geo }

// Vision returns the ready VisionProviderServiceClient, or nil.
func (s *Service) Vision() pluginv1connect.VisionProviderServiceClient {
	if s.vision == nil {
		return nil
	}
	return s.vision()
}

// UnlockLockedFolder verifies pin against the user's PIN credential (falling
// back to their password credential if no PIN is configured) and mints a
// short-lived vault session token valid for 15 minutes.
func (s *Service) UnlockLockedFolder(ctx context.Context, userID core.ID, pin string) (string, time.Time, error) {
	if pin == "" {
		return "", time.Time{}, fmt.Errorf("%w: pin is required", core.ErrInvalid)
	}
	cred, err := s.store.Credentials().Get(ctx, userID, core.CredentialPIN)
	if errors.Is(err, core.ErrNotFound) {
		cred, err = s.store.Credentials().Get(ctx, userID, core.CredentialPassword)
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: no PIN or password configured", core.ErrForbidden)
	}
	ok, _, err := auth.VerifyPassword(cred.Data, pin)
	if err != nil || !ok {
		return "", time.Time{}, fmt.Errorf("%w: invalid PIN", core.ErrForbidden)
	}
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	tok := hex.EncodeToString(raw[:])
	exp := time.Now().UTC().Add(15 * time.Minute)
	s.mu.Lock()
	// Prune expired tokens opportunistically.
	now := time.Now().UTC()
	for k, v := range s.lockedTokens {
		if now.After(v.ExpiresAt) {
			delete(s.lockedTokens, k)
		}
	}
	s.lockedTokens[tok] = lockedTokenEntry{UserID: userID, ExpiresAt: exp}
	s.mu.Unlock()
	return tok, exp, nil
}

// VerifyLockedToken reports whether tok grants userID access to their Locked folder.
func (s *Service) VerifyLockedToken(userID core.ID, tok string) bool {
	if tok == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.lockedTokens[tok]
	if !ok || entry.UserID != userID || time.Now().UTC().After(entry.ExpiresAt) {
		return false
	}
	return true
}

// IngestParams configures ingesting a scanned or uploaded photo/home-video file.
type IngestParams struct {
	Item               core.Item
	OwnerID            core.ID
	FilePath           string // local filesystem path (or empty to read via library storage)
	DeviceID           string
	DeviceAssetID      string
	TakenAtOverride    time.Time
	LocalOffsetMinutes int
	LivePhotoVideoID   *core.ID
	IsLivePhotoMotion  bool
	Language           string
}

// IngestFile reads a photo or home-video file, computes SHA-256, extracts
// EXIF/XMP/QuickTime metadata and offline city/country, renders multi-tier
// WebP thumbnails + ThumbHash + pHash, persists PhotoAsset & AssetExif, pairs
// Apple Live Photos and optionally submits the preview to plugins/photo-analysis.
func (s *Service) IngestFile(ctx context.Context, p IngestParams) (core.PhotoAssetWithExif, error) {
	isVideo := p.Item.Kind == core.KindVideo
	mediaType := core.PhotoMediaImage
	if isVideo {
		mediaType = core.PhotoMediaVideo
	}

	var data []byte
	var fileSize int64
	var fileMod time.Time
	var err error
	slashPath := p.Item.Path
	if slashPath == "" && p.FilePath != "" {
		slashPath = filepath.ToSlash(p.FilePath)
	}

	if p.FilePath != "" && !strings.HasPrefix(slashPath, core.RemoteScheme) {
		fi, serr := os.Stat(p.FilePath)
		if serr != nil {
			return core.PhotoAssetWithExif{}, fmt.Errorf("photos: stat %s: %w", p.FilePath, serr)
		}
		fileSize = fi.Size()
		fileMod = fi.ModTime().UTC()
		if !isVideo || fileSize <= 32<<20 {
			data, err = os.ReadFile(p.FilePath)
			if err != nil {
				return core.PhotoAssetWithExif{}, fmt.Errorf("photos: read %s: %w", p.FilePath, err)
			}
		}
	} else if slashPath != "" {
		f, oerr := s.openStorageFile(ctx, slashPath)
		if oerr != nil {
			return core.PhotoAssetWithExif{}, fmt.Errorf("photos: open %s: %w", slashPath, oerr)
		}
		if fi, serr := f.Stat(); serr == nil {
			fileSize = fi.Size()
			fileMod = fi.ModTime().UTC()
		}
		if !isVideo || fileSize <= 32<<20 {
			data, err = io.ReadAll(f)
		}
		f.Close()
		if err != nil {
			return core.PhotoAssetWithExif{}, fmt.Errorf("photos: read %s: %w", slashPath, err)
		}
	}

	var contentHash []byte
	if len(data) > 0 {
		sum := sha256.Sum256(data)
		contentHash = sum[:]
	} else if p.FilePath != "" {
		if h, herr := hashFileSHA256(p.FilePath); herr == nil {
			contentHash = h
		}
	}

	var meta imaging.PhotoMeta
	if isVideo {
		if len(data) > 0 {
			meta = imaging.ExtractQuickTimeMeta(data)
		} else if p.FilePath != "" {
			if head, err := readHeadTail(p.FilePath, 2<<20); err == nil {
				meta = imaging.ExtractQuickTimeMeta(head)
			}
		}
	} else if len(data) > 0 {
		meta = imaging.ParsePhotoMeta(data)
	}

	// Merge optional .xmp sidecar beside the file.
	if p.FilePath != "" {
		for _, xmpPath := range []string{
			p.FilePath + ".xmp",
			strings.TrimSuffix(p.FilePath, filepath.Ext(p.FilePath)) + ".xmp",
		} {
			if xb, xerr := os.ReadFile(xmpPath); xerr == nil {
				imaging.ParseXMP(xb, &meta)
				break
			}
		}
	}

	// Process image or video frame into multi-tier thumbnails + ThumbHash + pHash.
	var tiers imaging.PhotoTiers
	var durationMs int
	var mediaWidth, mediaHeight int
	var mediaHDR bool
	if isVideo {
		if sources, serr := s.store.MediaSources().ListForItem(ctx, p.Item.ID); serr == nil && len(sources) > 0 {
			src := sources[0]
			if src.Duration > 0 {
				durationMs = int(src.Duration / time.Millisecond)
			}
			for _, st := range src.Streams {
				if st.Kind == core.StreamVideo {
					if st.Width > 0 && st.Height > 0 {
						mediaWidth, mediaHeight = st.Width, st.Height
					}
					if st.VideoRange() == core.RangeHDR || st.DolbyVision != nil || st.HDR10Plus ||
						strings.Contains(strings.ToLower(st.ColorTransfer), "2084") || strings.Contains(strings.ToLower(st.ColorTransfer), "hlg") {
						mediaHDR = true
					}
					break
				}
			}
		}
	}
	if !isVideo && len(data) > 0 {
		ext := strings.ToLower(filepath.Ext(p.Item.Path))
		wantFull := ext == ".heic" || ext == ".heif" || ext == ".avif" || ext == ".jxl" ||
			ext == ".dng" || ext == ".cr2" || ext == ".cr3" || ext == ".arw" || ext == ".nef" || ext == ".raf" || ext == ".orf" || ext == ".rw2" || ext == ".pef"
		tiers, err = imaging.ProcessPhoto(data, s.photoImagingOptions(ctx, wantFull, slashPath))
		if err != nil {
			slog.WarnContext(ctx, "photos: image tier generation failed; indexing metadata only", "item", p.Item.ID, "err", err)
		}
	} else if isVideo {
		var frameBytes []byte
		var ferr error
		if p.FilePath != "" && !strings.HasPrefix(slashPath, core.RemoteScheme) {
			frameBytes, ferr = s.extractVideoFrame(ctx, p.FilePath)
		} else if len(data) > 0 {
			frameBytes, ferr = s.extractVideoFrameFromBytes(ctx, data, path.Ext(slashPath))
		} else if slashPath != "" {
			if f, oerr := s.openStorageFile(ctx, slashPath); oerr == nil {
				head, _ := io.ReadAll(io.LimitReader(f, 8<<20))
				f.Close()
				if len(head) > 0 {
					frameBytes, ferr = s.extractVideoFrameFromBytes(ctx, head, path.Ext(slashPath))
				}
			}
		}
		if ferr == nil && len(frameBytes) > 0 {
			if vt, terr := imaging.ProcessPhoto(frameBytes, s.photoImagingOptions(ctx, false, "")); terr == nil {
				tiers = vt
			}
		}
	}

	// Persist cached thumbnail tiers to disk.
	if len(tiers.Thumbnail) > 0 || len(tiers.Preview) > 0 || len(tiers.Fullsize) > 0 {
		_ = s.writeCachedTiers(p.Item.ID, false, tiers)
	}

	// Resolve capture timestamp & local offset.
	takenAt := fileMod
	if takenAt.IsZero() {
		takenAt = time.Now().UTC()
	}
	localOffset := p.LocalOffsetMinutes
	if meta.DateTimeOriginal != nil && !meta.DateTimeOriginal.IsZero() {
		takenAt = meta.DateTimeOriginal.UTC()
		if meta.HasLocalOffset {
			localOffset = meta.LocalOffsetMinutes
		}
	} else if !p.TakenAtOverride.IsZero() {
		takenAt = p.TakenAtOverride.UTC()
	}
	localDate, takenMonth := core.ComputeLocalDateFields(takenAt, localOffset)

	vis := core.PhotoVisibilityTimeline
	if p.IsLivePhotoMotion {
		vis = core.PhotoVisibilityHidden
	}

	// Offline reverse geocoding.
	var geohashStr, country, state, city string
	if meta.Latitude != nil && meta.Longitude != nil && geodata.ValidCoords(*meta.Latitude, *meta.Longitude) {
		geohashStr = geodata.EncodeGeohash(*meta.Latitude, *meta.Longitude, 8)
		if place, ok := s.geo.Lookup(*meta.Latitude, *meta.Longitude); ok {
			lang := p.Language
			if lang == "" {
				lang = "en"
			}
			city, state, country = place.Localized(lang)
		}
	}

	width, height := tiers.Width, tiers.Height
	if width == 0 && mediaWidth > 0 {
		width, height = mediaWidth, mediaHeight
	}
	aspect := 1.0
	if width > 0 && height > 0 {
		aspect = float64(width) / float64(height)
	}
	if mediaHDR {
		meta.IsHDR = true
	}

	origName := path.Base(p.Item.Path)
	if origName == "" || origName == "." {
		origName = p.Item.Name
	}

	asset := core.PhotoAsset{
		ItemID:             p.Item.ID,
		LibraryID:          p.Item.LibraryID,
		OwnerID:            p.OwnerID,
		MediaType:          mediaType,
		OriginalFileName:   origName,
		TakenAt:            takenAt,
		LocalOffsetMinutes: localOffset,
		LocalTakenDate:     localDate,
		TakenMonth:         takenMonth,
		Width:              width,
		Height:             height,
		AspectRatio:        aspect,
		DurationMs:         durationMs,
		FileSize:           fileSize,
		ContentHash:        contentHash,
		PHash:              tiers.PHash,
		Thumbhash:          tiers.Thumbhash,
		Palette:            tiers.Palette,
		Visibility:         vis,
		LivePhotoVideoID:   p.LivePhotoVideoID,
		MotionOffset:       meta.MotionOffset,
		MotionLength:       meta.MotionLength,
		DeviceID:           p.DeviceID,
		DeviceAssetID:      p.DeviceAssetID,
	}
	exif := core.AssetExif{
		ItemID:         p.Item.ID,
		Make:           meta.Make,
		Model:          meta.Model,
		LensModel:      meta.LensModel,
		FocalLength:    meta.FocalLength,
		FNumber:        meta.FNumber,
		ExposureTime:   meta.ExposureTime,
		ISO:            meta.ISO,
		Orientation:    meta.Orientation,
		Colorspace:     meta.Colorspace,
		IsHDR:          meta.IsHDR,
		ProjectionType: meta.ProjectionType,
		Latitude:       meta.Latitude,
		Longitude:      meta.Longitude,
		Geohash:        geohashStr,
		Country:        country,
		State:          state,
		City:           city,
		LivePhotoCID:   meta.LivePhotoCID,
		AutoStackID:    meta.AutoStackID,
		Description:    meta.Description,
		Rating:         meta.Rating,
		Tags:           meta.Tags,
	}

	// Preserve user-edited LockedFields on rescan/re-ingest.
	if prev, perr := s.store.PhotoAssets().Get(ctx, p.Item.ID); perr == nil {
		if prev.Asset.Visibility == core.PhotoVisibilityLocked || prev.Asset.Visibility == core.PhotoVisibilityArchive || prev.Asset.Visibility == core.PhotoVisibilityHidden {
			asset.Visibility = prev.Asset.Visibility
		}
		if prev.Asset.TrashedAt != nil {
			asset.TrashedAt = prev.Asset.TrashedAt
		}
		if prev.Exif != nil && len(prev.Exif.LockedFields) > 0 {
			exif.LockedFields = prev.Exif.LockedFields
			for _, lf := range prev.Exif.LockedFields {
				switch lf {
				case "taken_at":
					asset.TakenAt = prev.Asset.TakenAt
					asset.LocalOffsetMinutes = prev.Asset.LocalOffsetMinutes
					asset.LocalTakenDate = prev.Asset.LocalTakenDate
					asset.TakenMonth = prev.Asset.TakenMonth
				case "description":
					exif.Description = prev.Exif.Description
				case "rating":
					exif.Rating = prev.Exif.Rating
				case "coords":
					exif.Latitude = prev.Exif.Latitude
					exif.Longitude = prev.Exif.Longitude
					exif.Geohash = prev.Exif.Geohash
					exif.Country = prev.Exif.Country
					exif.State = prev.Exif.State
					exif.City = prev.Exif.City
				case "tags":
					exif.Tags = prev.Exif.Tags
				}
			}
		}
	}

	// Automatic Apple Live Photo pairing via ContentIdentifier, with same-stem
	// + short video (<= 6s) + |Δt| <= 3s fallback when ContentIdentifier was stripped.
	stem := strings.TrimSuffix(origName, path.Ext(origName))
	if mediaType == core.PhotoMediaImage && asset.LivePhotoVideoID == nil {
		var sibling *core.PhotoAsset
		if meta.LivePhotoCID != "" {
			sibling, _ = s.store.PhotoAssets().FindByLivePhotoCID(ctx, p.Item.LibraryID, meta.LivePhotoCID, core.PhotoMediaVideo)
		}
		if sibling == nil && stem != "" {
			sibling, _ = s.store.PhotoAssets().FindLivePhotoFallback(ctx, p.Item.LibraryID, stem, core.PhotoMediaVideo, takenAt)
		}
		if sibling != nil {
			asset.LivePhotoVideoID = &sibling.ItemID
			hidden := core.PhotoVisibilityHidden
			_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{sibling.ItemID}, core.PhotoMetaPatch{Visibility: &hidden})
		}
	} else if mediaType == core.PhotoMediaVideo {
		var sibling *core.PhotoAsset
		if meta.LivePhotoCID != "" {
			sibling, _ = s.store.PhotoAssets().FindByLivePhotoCID(ctx, p.Item.LibraryID, meta.LivePhotoCID, core.PhotoMediaImage)
		}
		if sibling == nil && stem != "" && (durationMs == 0 || durationMs <= 6000) {
			sibling, _ = s.store.PhotoAssets().FindLivePhotoFallback(ctx, p.Item.LibraryID, stem, core.PhotoMediaImage, takenAt)
		}
		if sibling != nil {
			asset.Visibility = core.PhotoVisibilityHidden
			vid := p.Item.ID
			_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{sibling.ItemID}, core.PhotoMetaPatch{LivePhotoVideoID: &vid})
		}
	}

	if err := s.store.PhotoAssets().Upsert(ctx, &asset, &exif); err != nil {
		return core.PhotoAssetWithExif{}, err
	}
	// G-12: Fire asset.metadata workflow trigger after EXIF & reverse geodata extraction.
	if asset.Visibility == core.PhotoVisibilityTimeline && asset.TrashedAt == nil {
		s.TriggerWorkflows(ctx, asset.OwnerID, "asset.metadata", []core.ID{asset.ItemID})
	}

	// Automatic stacking: burst groups (AutoStackID) & RAW+JPEG same-stem pairs.
	if mediaType == core.PhotoMediaImage && asset.Visibility == core.PhotoVisibilityTimeline {
		s.tryAutoStack(ctx, &asset, &exif)
	}

	// Import MWG-RS face regions from embedded XMP or adjacent .xmp sidecar.
	if mediaType == core.PhotoMediaImage && asset.Visibility != core.PhotoVisibilityHidden {
		s.ImportMWGFaces(ctx, asset.OwnerID, asset.ItemID, data, p.FilePath, exif.Orientation)
	}

	// Optional Tier 1 visual intelligence analysis via plugins/photo-analysis.
	if len(tiers.Preview) > 0 && s.Vision() != nil && asset.Visibility != core.PhotoVisibilityHidden {
		s.analyzeWithVision(ctx, asset.ItemID, asset.OwnerID, tiers.Preview)
	}

	return core.PhotoAssetWithExif{Asset: asset, Exif: &exif}, nil
}

func (s *Service) tryAutoStack(ctx context.Context, asset *core.PhotoAsset, exif *core.AssetExif) {
	if asset.StackID != nil {
		return
	}
	// 1. Burst AutoStackID (Apple BurstUUID / camera burst group).
	if exif.AutoStackID != "" {
		siblings, err := s.store.PhotoAssets().FindAutoStackSiblings(ctx, asset.OwnerID, asset.LibraryID, exif.AutoStackID)
		if err == nil && len(siblings) >= 2 {
			var ids []core.ID
			for _, sib := range siblings {
				if sib.StackID != nil {
					return
				}
				ids = append(ids, sib.ItemID)
			}
			st := core.PhotoStack{OwnerID: asset.OwnerID, PrimaryItemID: ids[0], Kind: core.PhotoStackBurst}
			if err := s.store.PhotoAssets().CreateStack(ctx, &st, ids); err == nil {
				asset.StackID = &st.ID
				return
			}
		}
	}
	// 2. RAW + JPEG/HEIC same-stem pair within 2 seconds.
	ext := strings.ToLower(path.Ext(asset.OriginalFileName))
	isRaw := isRawExt(ext)
	isWebStill := ext == ".jpg" || ext == ".jpeg" || ext == ".heic" || ext == ".heif"
	if !isRaw && !isWebStill {
		return
	}
	stem := strings.TrimSuffix(asset.OriginalFileName, path.Ext(asset.OriginalFileName))
	if stem == "" {
		return
	}
	sib, err := s.store.PhotoAssets().FindLivePhotoFallback(ctx, asset.LibraryID, stem, core.PhotoMediaImage, asset.TakenAt)
	if err != nil || sib == nil || sib.ItemID == asset.ItemID || sib.StackID != nil || sib.OwnerID != asset.OwnerID {
		return
	}
	sibExt := strings.ToLower(path.Ext(sib.OriginalFileName))
	if (isRaw && (sibExt == ".jpg" || sibExt == ".jpeg" || sibExt == ".heic" || sibExt == ".heif")) ||
		(isWebStill && isRawExt(sibExt)) {
		primary := asset.ItemID
		if isRaw {
			primary = sib.ItemID
		}
		st := core.PhotoStack{OwnerID: asset.OwnerID, PrimaryItemID: primary, Kind: core.PhotoStackRawJPEG}
		if err := s.store.PhotoAssets().CreateStack(ctx, &st, []core.ID{primary, otherID(primary, asset.ItemID, sib.ItemID)}); err == nil {
			asset.StackID = &st.ID
		}
	}
}

func isRawExt(ext string) bool {
	switch ext {
	case ".dng", ".cr2", ".cr3", ".arw", ".nef", ".raf", ".orf", ".rw2", ".pef":
		return true
	}
	return false
}

func otherID(primary, a, b core.ID) core.ID {
	if primary == a {
		return b
	}
	return a
}

// SyncScannedLibrary ingests any newly scanned or modified KindPhoto and
// KindVideo items belonging to a LibraryPhotos or LibraryHomeVideos library
// into photo_assets, extracting EXIF/QuickTime metadata, offline geocoding,
// thumbnails, ThumbHash, pHash and Live Photo pairings.
func (s *Service) SyncScannedLibrary(ctx context.Context, lib core.Library) (int, error) {
	if lib.Kind != core.LibraryPhotos && lib.Kind != core.LibraryHomeVideos {
		return 0, nil
	}
	var ownerID core.ID
	if lib.OwnerUserID != nil && !lib.OwnerUserID.IsZero() {
		ownerID = *lib.OwnerUserID
	} else if users, err := s.store.Users().List(ctx); err == nil {
		for _, u := range users {
			if u.IsAdmin() {
				ownerID = u.ID
				break
			}
		}
		if ownerID.IsZero() && len(users) > 0 {
			ownerID = users[0].ID
		}
	}
	if ownerID.IsZero() {
		return 0, nil
	}
	ingested := 0
	offset := 0
	for {
		page, err := s.store.Items().Query(ctx, core.ItemQuery{
			LibraryIDs: []core.ID{lib.ID},
			Kinds:      []core.ItemKind{core.KindPhoto, core.KindVideo},
			Limit:      500,
			Offset:     offset,
		})
		if err != nil {
			return ingested, err
		}
		if len(page.Items) == 0 {
			break
		}
		ids := make([]core.ID, len(page.Items))
		for i, it := range page.Items {
			ids[i] = it.ID
		}
		existing, _ := s.store.PhotoAssets().GetMany(ctx, ids)
		for _, it := range page.Items {
			if it.Path == "" {
				continue
			}
			if s.quietGate != nil {
				if err := s.quietGate.PauseOrCancel(ctx); err != nil {
					return ingested, err
				}
			}
			var sz int64
			localPath := ""
			if strings.HasPrefix(it.Path, core.RemoteScheme) {
				if f, oerr := s.openStorageFile(ctx, it.Path); oerr == nil {
					if fi, serr := f.Stat(); serr == nil {
						sz = fi.Size()
					}
					f.Close()
				} else {
					continue
				}
			} else {
				localPath = filepath.FromSlash(it.Path)
				fi, serr := os.Stat(localPath)
				if serr != nil {
					continue
				}
				sz = fi.Size()
			}
			if prev, ok := existing[it.ID]; ok && prev.Asset.FileSize == sz && len(prev.Asset.ContentHash) > 0 {
				continue
			}
			if _, err := s.IngestFile(ctx, IngestParams{
				Item:     it,
				OwnerID:  ownerID,
				FilePath: localPath,
			}); err == nil {
				ingested++
				s.TriggerWorkflows(ctx, ownerID, "asset.scan", []core.ID{it.ID})
			}
		}
		offset += len(page.Items)
		if offset >= page.Total {
			break
		}
	}
	return ingested, nil
}

// StatStorageFile returns the byte size of a local or remote (rclone) storage
// file so VerifyBackedUpAssets works seamlessly on both local and cloud libraries.
func (s *Service) StatStorageFile(ctx context.Context, slashPath string) (int64, error) {
	if slashPath == "" {
		return 0, os.ErrNotExist
	}
	if !strings.HasPrefix(slashPath, core.RemoteScheme) {
		fi, err := os.Stat(filepath.FromSlash(slashPath))
		if err != nil {
			return 0, err
		}
		return fi.Size(), nil
	}
	f, err := s.openStorageFile(ctx, slashPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// OriginalImageDimensions returns the EXIF-oriented pixel width and height of
// the unedited source image file for itemID so repeated non-destructive edits
// always validate against the original coordinate space rather than previously
// overwritten edited dimensions.
func (s *Service) OriginalImageDimensions(ctx context.Context, itemID core.ID) (int, int, error) {
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil {
		return 0, 0, err
	}
	data, err := s.readStorageFile(ctx, it.Path)
	if err != nil {
		return 0, 0, err
	}
	tiers, err := imaging.ProcessPhoto(data, s.photoImagingOptions(ctx, false, it.Path))
	if err != nil {
		return 0, 0, err
	}
	return tiers.Width, tiers.Height, nil
}

// RenderEditedTiers regenerates cached edited thumbnails after SetAssetEdits
// and updates the asset's displayed Width/Height/AspectRatio so justified grids
// never stretch rotated or cropped photos.
func (s *Service) RenderEditedTiers(ctx context.Context, itemID core.ID, edits []core.AssetEdit) error {
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil {
		return err
	}
	data, err := s.readStorageFile(ctx, it.Path)
	if err != nil {
		if len(edits) == 0 {
			_ = os.RemoveAll(s.tierDir(itemID, true))
			return nil
		}
		return err
	}
	if len(edits) == 0 {
		_ = os.RemoveAll(s.tierDir(itemID, true))
		// Restore original oriented dimensions when reverting edits.
		if tiers, perr := imaging.ProcessPhoto(data, s.photoImagingOptions(ctx, false, it.Path)); perr == nil && tiers.Width > 0 && tiers.Height > 0 {
			w, h := tiers.Width, tiers.Height
			_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{itemID}, core.PhotoMetaPatch{Width: &w, Height: &h})
		}
		return nil
	}
	ops := make([]imaging.EditOp, len(edits))
	for i, e := range edits {
		ops[i] = imaging.EditOp{
			Action: string(e.Action),
			X:      e.CropX, Y: e.CropY, W: e.CropW, H: e.CropH,
			Angle: e.Angle, Axis: string(e.Axis),
		}
	}
	opts := s.photoImagingOptions(ctx, true, it.Path)
	opts.Edits = ops
	tiers, err := imaging.ProcessPhoto(data, opts)
	if err != nil {
		return err
	}
	if tiers.Width > 0 && tiers.Height > 0 {
		w, h := tiers.Width, tiers.Height
		_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{itemID}, core.PhotoMetaPatch{Width: &w, Height: &h})
	}
	return s.writeCachedTiers(itemID, true, tiers)
}

func (s *Service) analyzeWithVision(ctx context.Context, itemID, ownerID core.ID, previewBytes []byte) {
	s.analyzeWithVisionScoped(ctx, itemID, ownerID, previewBytes, true, true, true)
}

func (s *Service) analyzeWithVisionScoped(ctx context.Context, itemID, ownerID core.ID, previewBytes []byte, detectFaces, computeEmbedding, extractOCR bool) {
	vc := s.Vision()
	if vc == nil {
		return
	}
	resp, err := vc.AnalyzeImage(ctx, pluginv1.AnalyzeImageRequest_builder{
		ItemId:           new(itemID.String()),
		ImageBytes:       previewBytes,
		DetectFaces:      new(detectFaces),
		ComputeEmbedding: new(computeEmbedding),
		ExtractOcr:       new(extractOCR),
	}.Build())
	if err != nil {
		slog.DebugContext(ctx, "photos: vision analysis skipped", "item", itemID, "err", err)
		return
	}
	// P0-05: Never upsert vectors for Locked Folder, Hidden, or Trashed assets into
	// the shared in-process search index; explicitly purge them instead.
	vectorIndexAllowed := true
	if cur, cerr := s.store.PhotoAssets().Get(ctx, itemID); cerr == nil {
		if cur.Asset.TrashedAt != nil ||
			cur.Asset.Visibility == core.PhotoVisibilityLocked ||
			cur.Asset.Visibility == core.PhotoVisibilityHidden {
			vectorIndexAllowed = false
		}
	}
	if computeEmbedding {
		if sem := resp.GetSemantic(); sem != nil && len(sem.GetQuantized()) > 0 {
			_ = s.store.PhotoAssets().UpsertEmbedding(ctx, &core.PhotoEmbedding{
				ItemID:    itemID,
				Model:     resp.GetSemanticModel(),
				Dim:       int(sem.GetDim()),
				Scale:     sem.GetScale(),
				Quantized: sem.GetQuantized(),
			})
			if vectorIndexAllowed {
				_, _ = vc.UpsertVectors(ctx, pluginv1.UpsertVectorsRequest_builder{
					Vectors: []*pluginv1.QuantizedVector{
						pluginv1.QuantizedVector_builder{
							ItemId:    new(itemID.String()),
							Dim:       new(sem.GetDim()),
							Scale:     new(sem.GetScale()),
							Quantized: sem.GetQuantized(),
							OwnerId:   new(ownerID.String()),
						}.Build(),
					},
				}.Build())
			} else {
				_, _ = vc.UpsertVectors(ctx, pluginv1.UpsertVectorsRequest_builder{
					RemoveItemIds: []string{itemID.String()},
				}.Build())
			}
		} else if !vectorIndexAllowed {
			_, _ = vc.UpsertVectors(ctx, pluginv1.UpsertVectorsRequest_builder{
				RemoveItemIds: []string{itemID.String()},
			}.Build())
		}
	}
	if extractOCR {
		if ocrBoxes := resp.GetOcrBoxes(); len(ocrBoxes) > 0 {
			entries := make([]core.AssetOcr, len(ocrBoxes))
			for i, b := range ocrBoxes {
				entries[i] = core.AssetOcr{
					ItemID: itemID,
					X1:     b.GetX1(), Y1: b.GetY1(),
					X2: b.GetX2(), Y2: b.GetY2(),
					X3: b.GetX3(), Y3: b.GetY3(),
					X4: b.GetX4(), Y4: b.GetY4(),
					Text:      b.GetText(),
					BoxScore:  b.GetBoxScore(),
					TextScore: b.GetTextScore(),
				}
			}
			_ = s.store.PhotoAssets().ReplaceOcr(ctx, itemID, entries)
			// G-12: Fire asset.ocr workflow trigger after OCR text extraction.
			s.TriggerWorkflows(ctx, ownerID, "asset.ocr", []core.ID{itemID})
		}
	}
	if detectFaces {
		// P1-03: Preserve PersonID assignments on re-run by IoU matching against
		// existing ML faces and deleting stale unmatched ML faces so boxes never duplicate.
		existingFaces, _ := s.store.PhotoPeople().ListFacesForAsset(ctx, itemID)
		matchedExisting := make(map[core.ID]bool, len(existingFaces))
		for _, f := range resp.GetFaces() {
			var embBytes []byte
			if emb := f.GetEmbedding(); len(emb) > 0 {
				embBytes = encodeFloat32s(emb)
			}
			face := core.PhotoFace{
				ItemID: itemID,
				X1:     f.GetX1(), Y1: f.GetY1(),
				X2: f.GetX2(), Y2: f.GetY2(),
				Source:    core.PhotoFaceSourceML,
				Score:     f.GetScore(),
				Embedding: embBytes,
			}
			var bestMatch *core.PhotoFace
			bestIoU := float32(0.5)
			for i := range existingFaces {
				ef := &existingFaces[i]
				if ef.Source != core.PhotoFaceSourceML || matchedExisting[ef.ID] {
					continue
				}
				if iou := faceBoxIoU(ef.X1, ef.Y1, ef.X2, ef.Y2, face.X1, face.Y1, face.X2, face.Y2); iou >= bestIoU {
					bestIoU = iou
					bestMatch = ef
				}
			}
			if bestMatch != nil {
				matchedExisting[bestMatch.ID] = true
				face.ID = bestMatch.ID
				face.PersonID = bestMatch.PersonID
				face.Hidden = bestMatch.Hidden
			}
			_ = s.store.PhotoPeople().UpsertFace(ctx, &face)
		}
		for _, ef := range existingFaces {
			if ef.Source == core.PhotoFaceSourceML && !matchedExisting[ef.ID] {
				_ = s.store.PhotoPeople().DeleteFace(ctx, ef.ID)
			}
		}
	}
}

func faceBoxIoU(ax1, ay1, ax2, ay2, bx1, by1, bx2, by2 float32) float32 {
	ix1 := max(ax1, bx1)
	iy1 := max(ay1, by1)
	ix2 := min(ax2, bx2)
	iy2 := min(ay2, by2)
	if ix2 <= ix1 || iy2 <= iy1 {
		return 0
	}
	inter := (ix2 - ix1) * (iy2 - iy1)
	areaA := max(float32(0), ax2-ax1) * max(float32(0), ay2-ay1)
	areaB := max(float32(0), bx2-bx1) * max(float32(0), by2-by1)
	union := areaA + areaB - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

// photoImagingOptions builds imaging.PhotoOptions from persisted PhotoSystemConfig (P1-02).
func (s *Service) photoImagingOptions(ctx context.Context, wantFull bool, slashPath string) imaging.PhotoOptions {
	cfg, _ := s.store.PhotoExtras().GetSystemConfig(ctx)
	opts := imaging.PhotoOptions{
		WantFullsize: wantFull,
		ThumbSize:    cfg.ThumbnailSize,
		PreviewSize:  cfg.PreviewSize,
		FullsizeSize: cfg.FullsizeSize,
		Quality:      cfg.ImageQuality,
		SkipRawEmbed: !cfg.ExtractRawEmbed,
	}
	if slashPath != "" {
		opts.FallbackDecoder = s.ffmpegDecodeImage(ctx, slashPath)
	}
	return opts
}

// activeClipModel returns the canonical semantic CLIP/SigLIP model name from
// PhotoSystemConfig (or live plugin capabilities when connected, P1-03 & R3-P1-01).
func (s *Service) activeClipModel(ctx context.Context) string {
	if vc := s.Vision(); vc != nil {
		if caps, err := vc.GetVisionCapabilities(ctx, &pluginv1.GetVisionCapabilitiesRequest{}); err == nil && caps.GetSemanticModel() != "" {
			return core.NormalizePhotoClipModel(caps.GetSemanticModel())
		}
	}
	if cfg, err := s.store.PhotoExtras().GetSystemConfig(ctx); err == nil && cfg.MLClipModel != "" {
		return core.NormalizePhotoClipModel(cfg.MLClipModel)
	}
	return ""
}

// SyncVisionIndex pushes persisted PhotoSystemConfig to plugins/photo-analysis
// and hydrates its in-process vector index from persisted photo_embeddings rows
// matching the active semantic model (P1-03).
func (s *Service) SyncVisionIndex(ctx context.Context) (int, error) {
	vc := s.Vision()
	if vc == nil {
		return 0, nil
	}
	if cfg, cerr := s.store.PhotoExtras().GetSystemConfig(ctx); cerr == nil {
		_ = s.SyncVisionConfig(ctx, cfg)
	}
	model := s.activeClipModel(ctx)
	embs, err := s.store.PhotoAssets().ListEmbeddings(ctx, model)
	if err != nil || len(embs) == 0 {
		return 0, err
	}
	ids := make([]core.ID, len(embs))
	for i, e := range embs {
		ids[i] = e.ItemID
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return 0, err
	}
	synced := 0
	for chunk := range slices.Chunk(embs, 500) {
		upserts := make([]*pluginv1.QuantizedVector, 0, len(chunk))
		for _, e := range chunk {
			pa, ok := bundle[e.ItemID]
			if !ok || pa.Asset.TrashedAt != nil || pa.Asset.Visibility == core.PhotoVisibilityHidden || pa.Asset.Visibility == core.PhotoVisibilityLocked {
				continue
			}
			upserts = append(upserts, pluginv1.QuantizedVector_builder{
				ItemId:    new(e.ItemID.String()),
				Dim:       new(int32(e.Dim)),
				Scale:     new(e.Scale),
				Quantized: e.Quantized,
				OwnerId:   new(pa.Asset.OwnerID.String()),
			}.Build())
		}
		if len(upserts) == 0 {
			continue
		}
		if _, err := vc.UpsertVectors(ctx, pluginv1.UpsertVectorsRequest_builder{Vectors: upserts}.Build()); err != nil {
			return synced, err
		}
		synced += len(upserts)
	}
	return synced, nil
}

// SyncAssetVectors reconciles plugins/photo-analysis's in-process vector index
// for the given item IDs after visibility changes (e.g. moving into or out of
// the Private Locked Folder) or trash restores.
func (s *Service) SyncAssetVectors(ctx context.Context, ids []core.ID) {
	vc := s.Vision()
	if vc == nil || len(ids) == 0 {
		return
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return
	}
	var removeIDs []string
	wantUpsert := make(map[core.ID]core.ID)
	for _, id := range ids {
		pa, ok := bundle[id]
		if !ok || pa.Asset.TrashedAt != nil ||
			pa.Asset.Visibility == core.PhotoVisibilityLocked ||
			pa.Asset.Visibility == core.PhotoVisibilityHidden {
			removeIDs = append(removeIDs, id.String())
		} else {
			wantUpsert[id] = pa.Asset.OwnerID
		}
	}
	var upserts []*pluginv1.QuantizedVector
	if len(wantUpsert) > 0 {
		if embs, err := s.store.PhotoAssets().ListEmbeddings(ctx, s.activeClipModel(ctx)); err == nil {
			for _, e := range embs {
				if ownerID, ok := wantUpsert[e.ItemID]; ok && len(e.Quantized) > 0 {
					upserts = append(upserts, pluginv1.QuantizedVector_builder{
						ItemId:    new(e.ItemID.String()),
						Dim:       new(int32(e.Dim)),
						Scale:     new(e.Scale),
						Quantized: e.Quantized,
						OwnerId:   new(ownerID.String()),
					}.Build())
				}
			}
		}
	}
	if len(upserts) == 0 && len(removeIDs) == 0 {
		return
	}
	_, _ = vc.UpsertVectors(ctx, pluginv1.UpsertVectorsRequest_builder{
		Vectors:       upserts,
		RemoveItemIds: removeIDs,
	}.Build())
}

// RunFaceClustering clusters unassigned ML face embeddings for ownerID via
// plugins/photo-analysis and persists PhotoPerson assignments.
func (s *Service) RunFaceClustering(ctx context.Context, ownerID core.ID) (int, error) {
	vc := s.Vision()
	if vc == nil {
		return 0, nil
	}
	faces, err := s.store.PhotoPeople().ListAllFaces(ctx, ownerID)
	if err != nil || len(faces) == 0 {
		return 0, err
	}
	// Load photo capture dates and people's birth dates for birthdate-aware clustering.
	itemIDs := make([]core.ID, 0, len(faces))
	seenItem := make(map[core.ID]bool, len(faces))
	for _, f := range faces {
		if !seenItem[f.ItemID] {
			seenItem[f.ItemID] = true
			itemIDs = append(itemIDs, f.ItemID)
		}
	}
	assetMap, _ := s.store.PhotoAssets().GetMany(ctx, itemIDs)
	peopleList, _ := s.store.PhotoPeople().List(ctx, ownerID, true)
	birthByPerson := make(map[core.ID]int64, len(peopleList))
	for _, p := range peopleList {
		if p.BirthDate != nil {
			birthByPerson[p.ID] = p.BirthDate.UTC().Unix()
		}
	}
	var inputs []*pluginv1.FaceVectorInput
	for _, f := range faces {
		if f.Hidden || len(f.Embedding) < 16 || len(f.Embedding)%4 != 0 {
			continue
		}
		var existingPID string
		var birthUnix int64
		if f.PersonID != nil {
			existingPID = f.PersonID.String()
			birthUnix = birthByPerson[*f.PersonID]
		}
		var takenUnix int64
		if e, ok := assetMap[f.ItemID]; ok && !e.Asset.TakenAt.IsZero() {
			takenUnix = e.Asset.TakenAt.UTC().Unix()
		}
		inputs = append(inputs, pluginv1.FaceVectorInput_builder{
			FaceId:        new(f.ID.String()),
			Embedding:     decodeFloat32s(f.Embedding),
			PersonId:      new(existingPID),
			TakenAtUnix:   new(takenUnix),
			BirthDateUnix: new(birthUnix),
		}.Build())
	}
	if len(inputs) == 0 {
		return 0, nil
	}
	// P1-03: Respect user's configured PeopleMinFaces threshold.
	sysCfg, _ := s.store.PhotoExtras().GetSystemConfig(ctx)
	minFaces := sysCfg.MLDefaultMinFaces
	if minFaces <= 0 {
		minFaces = 3
	}
	if us, uerr := s.store.PhotoExtras().GetUserSettings(ctx, ownerID); uerr == nil && us.PeopleMinFaces > 0 {
		minFaces = us.PeopleMinFaces
	}
	maxDist := sysCfg.MLMaxFaceDistance
	if maxDist <= 0 {
		maxDist = 0.5
	}
	// P0-04: Include active family cluster group members' named centroids as reference
	// seeds so newly clustered household faces can auto-align names across opted-in family members.
	groupSeedNames := make(map[core.ID]string)
	if groups, memMap, gerr := s.store.PhotoExtras().ListClusterGroups(ctx, ownerID); gerr == nil && len(groups) > 0 {
		peerIDs := make(map[core.ID]bool)
		for _, g := range groups {
			callerActive := g.OwnerID == ownerID
			for _, m := range memMap[g.ID] {
				if m.UserID == ownerID && m.Status == "active" {
					callerActive = true
					break
				}
			}
			if !callerActive {
				continue
			}
			for _, m := range memMap[g.ID] {
				if m.Status == "active" && m.UserID != ownerID {
					peerIDs[m.UserID] = true
				}
			}
		}
		for peerID := range peerIDs {
			peerPeople, _ := s.store.PhotoPeople().List(ctx, peerID, false)
			for _, pp := range peerPeople {
				if strings.TrimSpace(pp.Name) == "" {
					continue
				}
				pfaces, _ := s.store.PhotoPeople().ListFacesForPerson(ctx, pp.ID)
				for _, pf := range pfaces {
					if pf.Hidden || len(pf.Embedding) < 16 || len(pf.Embedding)%4 != 0 {
						continue
					}
					groupSeedNames[pp.ID] = pp.Name
					inputs = append(inputs, pluginv1.FaceVectorInput_builder{
						FaceId:    new("seed:" + pf.ID.String()),
						Embedding: decodeFloat32s(pf.Embedding),
						PersonId:  new("seed:" + pp.ID.String()),
					}.Build())
					break
				}
			}
		}
	}
	resp, err := vc.ClusterFaces(ctx, pluginv1.ClusterFacesRequest_builder{
		Faces:       inputs,
		MinFaces:    new(int32(minFaces)),
		MaxDistance: new(maxDist),
	}.Build())
	if err != nil {
		return 0, err
	}
	assigned := 0
	for _, cl := range resp.GetClusters() {
		var personID core.ID
		var seededName string
		if rawPID := cl.GetPersonId(); rawPID != "" {
			if strings.HasPrefix(rawPID, "seed:") {
				if spid, perr := core.ParseID(strings.TrimPrefix(rawPID, "seed:")); perr == nil {
					seededName = groupSeedNames[spid]
				}
			} else if pid, perr := core.ParseID(rawPID); perr == nil {
				personID = pid
			}
		}
		var fids []core.ID
		for _, raw := range cl.GetFaceIds() {
			if strings.HasPrefix(raw, "seed:") {
				continue
			}
			if fid, perr := core.ParseID(raw); perr == nil {
				fids = append(fids, fid)
			}
		}
		if len(fids) == 0 {
			continue
		}
		if personID.IsZero() && seededName != "" {
			for _, lp := range peopleList {
				if strings.EqualFold(lp.Name, seededName) {
					personID = lp.ID
					break
				}
			}
			if personID.IsZero() {
				np := core.PhotoPerson{OwnerID: ownerID, Name: seededName}
				if cerr := s.store.PhotoPeople().Create(ctx, &np); cerr == nil {
					personID = np.ID
					peopleList = append(peopleList, np)
				}
			}
		}
		if len(fids) == 0 {
			continue
		}
		if personID.IsZero() {
			coverFace := fids[0]
			person := core.PhotoPerson{OwnerID: ownerID, CoverFaceID: &coverFace}
			if err := s.store.PhotoPeople().Create(ctx, &person); err != nil {
				continue
			}
			personID = person.ID
		}
		if err := s.store.PhotoPeople().ReassignFaces(ctx, fids, &personID); err == nil {
			assigned += len(fids)
		}
	}
	return assigned, nil
}

// ScanDuplicates groups visually similar photos for ownerID by 64-bit pHash
// Hamming distance <= 6 using exact 7-band Multi-Index Hashing (6×9-bit +
// 1×10-bit = 64 bits; by the pigeonhole principle, any two hashes within
// Hamming distance <= 6 MUST collide in at least one band -> 100% exact recall
// in near-O(N) time).
func (s *Service) ScanDuplicates(ctx context.Context, ownerID core.ID) (int, error) {
	rows, err := s.store.PhotoAssets().ListPHashes(ctx, ownerID)
	if err != nil {
		return 0, err
	}
	n := len(rows)
	if n < 2 {
		return 0, nil
	}
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}

	// 7 disjoint bands covering all 64 bits: offsets [0,9,18,27,36,45,54].
	bandShifts := [7]uint{0, 9, 18, 27, 36, 45, 54}
	bandMasks := [7]uint64{0x1ff, 0x1ff, 0x1ff, 0x1ff, 0x1ff, 0x1ff, 0x3ff}
	var tables [7]map[uint16][]int
	for b := range tables {
		tables[b] = make(map[uint16][]int, n)
	}
	for i, row := range rows {
		for b := range 7 {
			key := uint16((row.PHash >> bandShifts[b]) & bandMasks[b])
			for _, j := range tables[b][key] {
				if core.HammingDistance64(row.PHash, rows[j].PHash) <= 6 {
					union(i, j)
				}
			}
			tables[b][key] = append(tables[b][key], i)
		}
	}

	clusters := make(map[int][]core.ID)
	for i := range n {
		r := find(i)
		clusters[r] = append(clusters[r], rows[i].ItemID)
	}
	groups := 0
	for _, members := range clusters {
		if len(members) < 2 {
			continue
		}
		gid := core.NewID()
		if err := s.store.PhotoAssets().SetDuplicateGroup(ctx, &gid, members); err != nil {
			return groups, err
		}
		groups++
	}
	return groups, nil
}

// ResolveDuplicateGroup resolves one duplicate group by trashing trashIDs,
// clearing duplicate_group_id on keepIDs and — when keeping a single keeper —
// automatically merging albums, tags, favorite, unique GPS, highest rating and
// unique description lines (ported from Immich DuplicateService.resolveGroup).
func (s *Service) ResolveDuplicateGroup(ctx context.Context, ownerID core.ID, keepIDs, trashIDs []core.ID) error {
	allIDs := append(slices.Clone(keepIDs), trashIDs...)
	bundle, err := s.store.PhotoAssets().GetMany(ctx, allIDs)
	if err != nil {
		return err
	}
	if len(keepIDs) == 1 && len(trashIDs) > 0 {
		keeperID := keepIDs[0]
		mergedTags := map[string]bool{}
		var descLines []string
		descSeen := map[string]bool{}
		var maxRating int
		var hasRating bool
		var lats, lons []float64
		anyFav := false

		for _, id := range allIDs {
			entry, ok := bundle[id]
			if !ok {
				continue
			}
			if ud, uerr := s.store.UserData().Get(ctx, ownerID, id); uerr == nil && ud.Favorite {
				anyFav = true
			}
			if albums, aerr := s.store.PhotoAlbums().ListAlbumsForAsset(ctx, id); aerr == nil {
				for _, al := range albums {
					_, _ = s.store.PhotoAlbums().AddAssets(ctx, al.ID, ownerID, []core.ID{keeperID})
				}
			}
			if entry.Exif != nil {
				for _, tag := range entry.Exif.Tags {
					mergedTags[tag] = true
				}
				for _, line := range strings.Split(entry.Exif.Description, "\n") {
					line = strings.TrimSpace(line)
					if line != "" && !descSeen[line] {
						descSeen[line] = true
						descLines = append(descLines, line)
					}
				}
				if entry.Exif.Rating != nil && (!hasRating || *entry.Exif.Rating > maxRating) {
					maxRating = *entry.Exif.Rating
					hasRating = true
				}
				if entry.Exif.Latitude != nil && entry.Exif.Longitude != nil {
					lats = append(lats, *entry.Exif.Latitude)
					lons = append(lons, *entry.Exif.Longitude)
				}
			}
		}

		var patch core.PhotoMetaPatch
		if len(descLines) > 0 {
			joined := strings.Join(descLines, "\n")
			patch.Description = &joined
		}
		if hasRating {
			patch.Rating = &maxRating
		}
		if len(mergedTags) > 0 {
			tags := make([]string, 0, len(mergedTags))
			for t := range mergedTags {
				tags = append(tags, t)
			}
			slices.Sort(tags)
			patch.Tags = tags
			patch.SetTags = true
		}
		// Keep GPS if unique across duplicates.
		if len(lats) > 0 && allEqualFloat(lats) && allEqualFloat(lons) {
			patch.Latitude = &lats[0]
			patch.Longitude = &lons[0]
		}
		_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{keeperID}, patch)
		if anyFav {
			ud, err := s.store.UserData().Get(ctx, ownerID, keeperID)
			if err != nil {
				ud = core.UserData{UserID: ownerID, ItemID: keeperID}
			}
			ud.Favorite = true
			_ = s.store.UserData().Put(ctx, &ud)
		}
	}

	if len(keepIDs) > 0 {
		if err := s.store.PhotoAssets().SetDuplicateGroup(ctx, nil, keepIDs); err != nil {
			return err
		}
	}
	if len(trashIDs) > 0 {
		now := time.Now().UTC()
		_ = s.store.PhotoAssets().SetDuplicateGroup(ctx, nil, trashIDs)
		if err := s.store.PhotoAssets().SetTrashed(ctx, trashIDs, &now); err != nil {
			return err
		}
	}
	return nil
}

func allEqualFloat(vs []float64) bool {
	if len(vs) <= 1 {
		return true
	}
	for _, v := range vs[1:] {
		if v != vs[0] {
			return false
		}
	}
	return true
}

// GenerateMemories creates On This Day, Birthday and Smart Trip memories for
// ownerID for today.
func (s *Service) GenerateMemories(ctx context.Context, ownerID core.ID, now time.Time) (int, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	page, err := s.store.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
		OwnerIDs: []core.ID{ownerID},
		Limit:    10000,
	}, ownerID)
	if err != nil {
		return 0, err
	}
	if len(page.Items) == 0 {
		return 0, nil
	}

	existing, _ := s.store.PhotoMemories().List(ctx, ownerID, nil)
	existingKey := make(map[string]bool, len(existing))
	for _, m := range existing {
		existingKey[string(m.Kind)+":"+m.Title+":"+m.MemoryDate.Format("2006-01-02")] = true
	}

	created := 0
	showAt := now.Truncate(24 * time.Hour)
	hideAt := showAt.Add(72 * time.Hour)
	ty, tm, td := now.Date()

	// 1. On This Day across past years (+/- 1 day, observing Feb 29 on Feb 28).
	byYear := make(map[int][]core.ID)
	for _, entry := range page.Items {
		loc := time.FixedZone("local", entry.Asset.LocalOffsetMinutes*60)
		lt := entry.Asset.TakenAt.In(loc)
		y, m, d := lt.Date()
		if y >= ty {
			continue
		}
		match := (m == tm && absInt(d-td) <= 1) ||
			(core.IsLeapDayObserved(ty, int(tm), td) && m == time.February && d == 29)
		if match && len(byYear[y]) < 25 {
			byYear[y] = append(byYear[y], entry.Asset.ItemID)
		}
	}
	for y, ids := range byYear {
		if len(ids) == 0 {
			continue
		}
		yearsAgo := ty - y
		title := fmt.Sprintf("%d years ago", yearsAgo)
		if yearsAgo == 1 {
			title = "1 year ago"
		}
		memDate := time.Date(y, tm, td, 0, 0, 0, 0, time.UTC)
		key := string(core.PhotoMemoryOnThisDay) + ":" + title + ":" + memDate.Format("2006-01-02")
		if existingKey[key] {
			continue
		}
		m := core.PhotoMemory{
			OwnerID:    ownerID,
			Kind:       core.PhotoMemoryOnThisDay,
			Title:      title,
			Subtitle:   memDate.Format("Jan 2, 2006"),
			MemoryDate: memDate,
			ShowAt:     &showAt,
			HideAt:     &hideAt,
			ItemIDs:    ids,
		}
		if err := s.store.PhotoMemories().Create(ctx, &m); err == nil {
			existingKey[key] = true
			created++
		}
	}

	// 2. Birthday Memories for named PhotoPeople whose birthday matches today (+/- 1 day).
	if people, perr := s.store.PhotoPeople().List(ctx, ownerID, false); perr == nil {
		for _, person := range people {
			if person.BirthDate == nil || person.Name == "" {
				continue
			}
			_, bm, bd := person.BirthDate.Date()
			if bm != tm || absInt(bd-td) > 1 {
				continue
			}
			faces, ferr := s.store.PhotoPeople().ListFacesForPerson(ctx, person.ID)
			if ferr != nil || len(faces) == 0 {
				continue
			}
			candIDs := make([]core.ID, 0, len(faces))
			seen := make(map[core.ID]bool, len(faces))
			for _, f := range faces {
				if !seen[f.ItemID] {
					seen[f.ItemID] = true
					candIDs = append(candIDs, f.ItemID)
				}
			}
			assetMap, aerr := s.store.PhotoAssets().GetMany(ctx, candIDs)
			if aerr != nil {
				continue
			}
			var ids []core.ID
			for _, cid := range candIDs {
				if e, ok := assetMap[cid]; ok && e.Asset.TrashedAt == nil && e.Asset.Visibility == core.PhotoVisibilityTimeline {
					ids = append(ids, cid)
					if len(ids) >= 25 {
						break
					}
				}
			}
			if len(ids) == 0 {
				continue
			}
			title := fmt.Sprintf("%s's Birthday", person.Name)
			sub := now.Format("Jan 2, 2006")
			if years, _, ok := core.CalculateAge(*person.BirthDate, now); ok && years > 0 {
				sub = fmt.Sprintf("Turning %d", years)
			}
			key := string(core.PhotoMemoryBirthday) + ":" + title + ":" + now.Format("2006-01-02")
			if existingKey[key] {
				continue
			}
			m := core.PhotoMemory{
				OwnerID:    ownerID,
				Kind:       core.PhotoMemoryBirthday,
				Title:      title,
				Subtitle:   sub,
				MemoryDate: showAt,
				ShowAt:     &showAt,
				HideAt:     &hideAt,
				ItemIDs:    ids,
			}
			if err := s.store.PhotoMemories().Create(ctx, &m); err == nil {
				existingKey[key] = true
				created++
			}
		}
	}

	// 3. Smart Trips: estimate home city as most frequent city, then cluster
	// away-from-home (>80 km) assets chronologically using a 36-hour gap
	// threshold so separate trips to the same city stay distinct and multi-city
	// road trips group together naturally.
	cityFreq := map[string]int{}
	cityCoord := map[string][2]float64{}
	for _, entry := range page.Items {
		if entry.Exif != nil && entry.Exif.City != "" && entry.Exif.Latitude != nil && entry.Exif.Longitude != nil {
			cityFreq[entry.Exif.City]++
			cityCoord[entry.Exif.City] = [2]float64{*entry.Exif.Latitude, *entry.Exif.Longitude}
		}
	}
	var homeCity string
	homeCount := 0
	for c, n := range cityFreq {
		if n > homeCount {
			homeCity = c
			homeCount = n
		}
	}
	if homeCity != "" {
		homeLat, homeLon := cityCoord[homeCity][0], cityCoord[homeCity][1]
		var away []core.PhotoAssetWithExif
		for _, entry := range page.Items {
			if entry.Exif == nil || entry.Exif.Latitude == nil || entry.Exif.Longitude == nil {
				continue
			}
			if geodata.HaversineKm(homeLat, homeLon, *entry.Exif.Latitude, *entry.Exif.Longitude) < 80 {
				continue
			}
			away = append(away, entry)
		}
		slices.SortFunc(away, func(a, b core.PhotoAssetWithExif) int {
			return a.Asset.TakenAt.Compare(b.Asset.TakenAt)
		})
		const tripGap = 36 * time.Hour
		var clusters [][]core.PhotoAssetWithExif
		for _, e := range away {
			if len(clusters) == 0 {
				clusters = append(clusters, []core.PhotoAssetWithExif{e})
				continue
			}
			last := clusters[len(clusters)-1]
			if e.Asset.TakenAt.Sub(last[len(last)-1].Asset.TakenAt) <= tripGap {
				clusters[len(clusters)-1] = append(last, e)
			} else {
				clusters = append(clusters, []core.PhotoAssetWithExif{e})
			}
		}
		for _, cl := range clusters {
			if len(cl) < 2 {
				continue
			}
			// Pick dominant city in cluster for the trip label.
			cCount := map[string]int{}
			topCity := ""
			topN := 0
			ids := make([]core.ID, 0, min(25, len(cl)))
			for _, e := range cl {
				if len(ids) < 25 {
					ids = append(ids, e.Asset.ItemID)
				}
				if e.Exif != nil && e.Exif.City != "" {
					cCount[e.Exif.City]++
					if cCount[e.Exif.City] > topN {
						topN = cCount[e.Exif.City]
						topCity = e.Exif.City
					}
				}
			}
			if topCity == "" {
				continue
			}
			startT := cl[0].Asset.TakenAt
			endT := cl[len(cl)-1].Asset.TakenAt
			title := fmt.Sprintf("%s · %s", startT.Format("Jan 2006"), topCity)
			sub := fmt.Sprintf("%s – %s · %d", startT.Format("Jan 2"), endT.Format("Jan 2, 2006"), len(cl))
			key := string(core.PhotoMemoryTrip) + ":" + title + ":" + startT.Format("2006-01-02")
			if existingKey[key] {
				continue
			}
			m := core.PhotoMemory{
				OwnerID:    ownerID,
				Kind:       core.PhotoMemoryTrip,
				Title:      title,
				Subtitle:   sub,
				MemoryDate: startT,
				ShowAt:     &showAt,
				Saved:      true,
				ItemIDs:    ids,
			}
			if err := s.store.PhotoMemories().Create(ctx, &m); err == nil {
				existingKey[key] = true
				created++
			}
		}
	}

	// 4. Year in Review: during December/January (or for previous year with >=10
	// photos), generate a highlight story picking favorites first.
	reviewYear := ty - 1
	if tm == time.December {
		reviewYear = ty
	}
	var yearFavs, yearOther []core.ID
	for _, entry := range page.Items {
		loc := time.FixedZone("local", entry.Asset.LocalOffsetMinutes*60)
		if entry.Asset.TakenAt.In(loc).Year() != reviewYear {
			continue
		}
		if entry.Favorite {
			yearFavs = append(yearFavs, entry.Asset.ItemID)
		} else {
			yearOther = append(yearOther, entry.Asset.ItemID)
		}
	}
	if len(yearFavs)+len(yearOther) >= 10 {
		picks := append(yearFavs, yearOther...)
		if len(picks) > 30 {
			picks = picks[:30]
		}
		title := fmt.Sprintf("%d Year in Review", reviewYear)
		memDate := time.Date(reviewYear, time.December, 31, 0, 0, 0, 0, time.UTC)
		key := string(core.PhotoMemoryYearInReview) + ":" + title + ":" + memDate.Format("2006-01-02")
		if !existingKey[key] {
			m := core.PhotoMemory{
				OwnerID:    ownerID,
				Kind:       core.PhotoMemoryYearInReview,
				Title:      title,
				Subtitle:   fmt.Sprintf("%d highlights from %d", len(picks), reviewYear),
				MemoryDate: memDate,
				ShowAt:     &showAt,
				Saved:      true,
				ItemIDs:    picks,
			}
			if err := s.store.PhotoMemories().Create(ctx, &m); err == nil {
				existingKey[key] = true
				created++
			}
		}
	}

	return created, nil
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (s *Service) tierDir(itemID core.ID, edited bool) string {
	sub := "orig"
	if edited {
		sub = "edited"
	}
	return filepath.Join(s.cacheDir, "photos", itemID.String(), sub)
}

func (s *Service) tierPath(itemID core.ID, edited bool, tier string) string {
	return filepath.Join(s.tierDir(itemID, edited), tier+".webp")
}

func (s *Service) writeCachedTiers(itemID core.ID, edited bool, tiers imaging.PhotoTiers) error {
	dir := s.tierDir(itemID, edited)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if len(tiers.Thumbnail) > 0 {
		_ = os.WriteFile(filepath.Join(dir, "thumb.webp"), tiers.Thumbnail, 0o644)
	}
	if len(tiers.Preview) > 0 {
		_ = os.WriteFile(filepath.Join(dir, "preview.webp"), tiers.Preview, 0o644)
	}
	if len(tiers.Fullsize) > 0 {
		_ = os.WriteFile(filepath.Join(dir, "fullsize.webp"), tiers.Fullsize, 0o644)
	}
	return nil
}

func (s *Service) ffmpegDecodeImage(ctx context.Context, slashPath string) func([]byte) (image.Image, error) {
	if s.ffmpegPath == "" {
		return nil
	}
	return func(raw []byte) (image.Image, error) {
		inputPath := ""
		if slashPath != "" && !strings.HasPrefix(slashPath, core.RemoteScheme) {
			localPath := filepath.FromSlash(slashPath)
			if _, err := os.Stat(localPath); err == nil {
				inputPath = localPath
			}
		}
		if inputPath == "" {
			if len(raw) == 0 {
				return nil, errors.New("ffmpeg decode: empty input")
			}
			ext := path.Ext(slashPath)
			tmp, err := os.CreateTemp("", "mavio-img-*"+ext)
			if err != nil {
				return nil, err
			}
			tmpPath := tmp.Name()
			defer os.Remove(tmpPath)
			if _, err := tmp.Write(raw); err != nil {
				tmp.Close()
				return nil, err
			}
			if err := tmp.Close(); err != nil {
				return nil, err
			}
			inputPath = tmpPath
		}
		cmd := exec.CommandContext(ctx, s.ffmpegPath,
			"-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-frames:v", "1",
			"-f", "image2pipe", "-vcodec", "mjpeg", "-q:v", "2", "pipe:1",
		)
		out, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		return jpeg.Decode(bytes.NewReader(out))
	}
}

func (s *Service) extractVideoFrameFromBytes(ctx context.Context, raw []byte, ext string) ([]byte, error) {
	if s.ffmpegPath == "" || len(raw) == 0 {
		return nil, errors.New("ffmpeg unavailable")
	}
	tmp, err := os.CreateTemp("", "mavio-vid-*"+ext)
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	return s.extractVideoFrame(ctx, tmpPath)
}

func (s *Service) extractVideoFrame(ctx context.Context, filePath string) ([]byte, error) {
	if s.ffmpegPath == "" {
		return nil, errors.New("ffmpeg unavailable")
	}
	cmd := exec.CommandContext(ctx, s.ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-ss", "00:00:00.5",
		"-i", filePath,
		"-frames:v", "1",
		"-f", "image2pipe", "-vcodec", "mjpeg", "-q:v", "3", "pipe:1",
	)
	return cmd.Output()
}

func hashFileSHA256(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

func readHeadTail(p string, chunk int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.Size() <= chunk*2 {
		return io.ReadAll(f)
	}
	head := make([]byte, chunk)
	n1, _ := io.ReadFull(f, head)
	tail := make([]byte, chunk)
	n2, _ := f.ReadAt(tail, fi.Size()-chunk)
	return append(head[:n1], tail[:n2]...), nil
}

func encodeFloat32s(fs []float32) []byte {
	out := make([]byte, len(fs)*4)
	for i, f := range fs {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(f))
	}
	return out
}

func decodeFloat32s(b []byte) []float32 {
	n := len(b) / 4
	out := make([]float32, n)
	for i := range n {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

package photos

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/imaging"
	"github.com/mavioai/mavio/libs/library"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// ============================================================================
// 1. Cropped Face Portrait Thumbnails (250x250 WebP)
// ============================================================================

func (s *Service) faceThumbPath(faceID core.ID) string {
	return filepath.Join(s.cacheDir, "photos", "faces", faceID.String()+".webp")
}

// GetOrRenderFaceThumbnail returns the local filesystem path to a cached
// 250x250 WebP portrait cropped around faceID with 45% context padding.
func (s *Service) GetOrRenderFaceThumbnail(ctx context.Context, faceID core.ID) (string, error) {
	dst := s.faceThumbPath(faceID)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	face, err := s.store.PhotoPeople().GetFace(ctx, faceID)
	if err != nil {
		return "", err
	}
	entry, err := s.store.PhotoAssets().Get(ctx, face.ItemID)
	if err != nil {
		return "", err
	}
	item, err := s.store.Items().Get(ctx, face.ItemID)
	if err != nil {
		return "", err
	}
	raw, err := s.readStorageFile(ctx, item.Path)
	if err != nil {
		return "", err
	}
	thumb, err := imaging.CropFaceThumbnail(raw, face.X1, face.Y1, face.X2, face.Y2, imaging.PhotoOptions{
		ThumbSize:       imaging.DefaultFaceThumbSize,
		Quality:         84,
		FallbackDecoder: s.ffmpegDecodeImage(ctx, item.Path),
	})
	if err != nil {
		return "", err
	}
	_ = entry
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, thumb, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

// ============================================================================
// 2. Web-Safe Home Video Transcode Stream (H.264 SDR MP4 + faststart)
// ============================================================================

func (s *Service) transcodedVideoPath(itemID core.ID) string {
	return filepath.Join(s.cacheDir, "photos", itemID.String(), "video.mp4")
}

// GetOrTranscodeVideo returns a browser-playable H.264 SDR MP4 path for a home
// video. If the original file is already a standard SDR MP4/WebM or ffmpeg is
// unavailable, it returns the original local path with isTranscoded=false.
func (s *Service) GetOrTranscodeVideo(ctx context.Context, itemID core.ID) (path string, isTranscoded bool, err error) {
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		return "", false, err
	}
	item, err := s.store.Items().Get(ctx, itemID)
	if err != nil {
		return "", false, err
	}
	dst := s.transcodedVideoPath(itemID)
	if _, serr := os.Stat(dst); serr == nil {
		return dst, true, nil
	}

	origLocal := filepath.FromSlash(item.Path)
	ext := strings.ToLower(filepath.Ext(item.Path))
	needsTranscode := (entry.Exif != nil && entry.Exif.IsHDR) || (ext != ".mp4" && ext != ".webm")
	if !needsTranscode || s.ffmpegPath == "" || strings.HasPrefix(item.Path, core.RemoteScheme) {
		return origLocal, false, nil
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return origLocal, false, nil
	}
	tmp := dst + ".part.mp4"
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", origLocal,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-pix_fmt", "yuv420p",
		"-vf", "scale='min(1920,iw)':-2",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "+faststart",
		tmp,
	}
	if err := exec.CommandContext(ctx, s.ffmpegPath, args...).Run(); err != nil {
		_ = os.Remove(tmp)
		return origLocal, false, nil
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return origLocal, false, nil
	}
	return dst, true, nil
}

// ============================================================================
// 3. Non-Destructive XMP Sidecar Writeback & MWG Face Import
// ============================================================================

// WriteAssetSidecar writes editable asset metadata (description, takenAt, GPS,
// rating, flat & hierarchical tags) non-destructively to <originalPath>.xmp,
// preserving any unknown XMP nodes.
func (s *Service) WriteAssetSidecar(ctx context.Context, itemID core.ID) error {
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		return err
	}
	item, err := s.store.Items().Get(ctx, itemID)
	if err != nil || item.Path == "" || strings.HasPrefix(item.Path, core.RemoteScheme) {
		return err
	}
	localPath := filepath.FromSlash(item.Path)
	sidecarPath := localPath + ".xmp"
	existing, _ := os.ReadFile(sidecarPath)

	var flatTags []string
	var hierTags []string
	if entry.Exif != nil {
		flatTags = slices.Clone(entry.Exif.Tags)
	}
	if htags, err := s.store.PhotoTags().ListTagsForAsset(ctx, itemID); err == nil {
		for _, t := range htags {
			hierTags = append(hierTags, t.Value)
			if !slices.Contains(flatTags, t.Name) {
				flatTags = append(flatTags, t.Name)
			}
		}
	}

	fields := imaging.SidecarFields{
		TakenAt:            &entry.Asset.TakenAt,
		LocalOffsetMinutes: entry.Asset.LocalOffsetMinutes,
		Tags:               flatTags,
		HierarchicalTags:   hierTags,
		WriteTags:          true,
	}
	if entry.Exif != nil {
		desc := entry.Exif.Description
		fields.Description = &desc
		fields.Latitude = entry.Exif.Latitude
		fields.Longitude = entry.Exif.Longitude
		fields.Rating = entry.Exif.Rating
	}
	out, err := imaging.WriteXMPSidecar(existing, fields)
	if err != nil {
		return err
	}
	tmp := sidecarPath + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, sidecarPath)
}

// ImportMWGFaces extracts MWG-RS tagged faces from raw photo bytes or adjacent
// .xmp sidecar and creates matching PhotoFace + PhotoPerson rows.
func (s *Service) ImportMWGFaces(ctx context.Context, ownerID, itemID core.ID, raw []byte, filePath string, orientation int) int {
	regions := imaging.ParseMWGFaces(raw, orientation)
	if len(regions) == 0 && filePath != "" && !strings.HasPrefix(filePath, core.RemoteScheme) {
		for _, cand := range []string{filePath + ".xmp", strings.TrimSuffix(filePath, filepath.Ext(filePath)) + ".xmp"} {
			if sidecar, err := os.ReadFile(cand); err == nil {
				if r := imaging.ParseMWGFaces(sidecar, orientation); len(r) > 0 {
					regions = r
					break
				}
			}
		}
	}
	if len(regions) == 0 {
		return 0
	}
	people, _ := s.store.PhotoPeople().List(ctx, ownerID, true)
	byName := make(map[string]core.ID, len(people))
	for _, p := range people {
		if p.Name != "" {
			byName[strings.ToLower(p.Name)] = p.ID
		}
	}
	existingFaces, _ := s.store.PhotoPeople().ListFacesForAsset(ctx, itemID)
	imported := 0
	for _, reg := range regions {
		pid, ok := byName[strings.ToLower(reg.Name)]
		if !ok {
			p := core.PhotoPerson{OwnerID: ownerID, Name: reg.Name}
			if err := s.store.PhotoPeople().Create(ctx, &p); err != nil {
				continue
			}
			pid = p.ID
			byName[strings.ToLower(reg.Name)] = pid
		}
		dup := false
		for _, ef := range existingFaces {
			if ef.PersonID != nil && *ef.PersonID == pid {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		face := core.PhotoFace{
			ItemID:   itemID,
			PersonID: &pid,
			X1:       reg.X1, Y1: reg.Y1,
			X2: reg.X2, Y2: reg.Y2,
			Source: core.PhotoFaceSourceManual,
			Score:  1.0,
		}
		if err := s.store.PhotoPeople().UpsertFace(ctx, &face); err == nil {
			imported++
		}
	}
	return imported
}

// ============================================================================
// 4. Declarative Rule-Based Automation Workflows Engine
// ============================================================================

type workflowFilterSpec struct {
	MediaType        string `json:"mediaType"`
	Make             string `json:"make"`
	Model            string `json:"model"`
	CameraModel      string `json:"camera_model"` // alias emitted by web builder (P1-02)
	City             string `json:"city"`
	Country          string `json:"country"`
	FilenameContains string `json:"filenameContains"`
	MinRating        int    `json:"minRating"`
	HasLocation      *bool  `json:"hasLocation"`
	Favorite         *bool  `json:"favorite"`
	Tag              string `json:"tag"`
}

type workflowActionSpec struct {
	Type         string `json:"type"` // "add_tag", "add_to_album", "favorite"/"set_favorite", "archive", "set_description"
	Value        string `json:"value"`
	AlbumID      string `json:"albumId"`
	AlbumIDSnake string `json:"album_id"`
	Flag         bool   `json:"flag"`
}

func (a workflowActionSpec) resolvedAlbumID() string {
	if a.AlbumID != "" {
		return a.AlbumID
	}
	if a.AlbumIDSnake != "" {
		return a.AlbumIDSnake
	}
	return a.Value
}

func normalizeWorkflowTrigger(trigger string) string {
	switch strings.ToLower(strings.TrimSpace(trigger)) {
	case "asset_create", "asset.upload", "upload":
		return "asset.upload"
	case "asset_scan", "asset.scan", "scan":
		return "asset.scan"
	case "asset_metadata", "asset.metadata", "asset_metadata_extraction":
		return "asset.metadata"
	case "asset_ocr", "asset.ocr", "asset_ocr_extraction":
		return "asset.ocr"
	case "asset_tag", "asset.tagged", "asset_tagged":
		return "asset.tagged"
	case "manual", "":
		return "manual"
	default:
		return strings.ToLower(strings.TrimSpace(trigger))
	}
}

// WorkflowTemplate describes a built-in curated workflow preset (G-12).
type WorkflowTemplate struct {
	Key         string
	Name        string
	Description string
	Trigger     string
	FiltersJSON string
	ActionsJSON string
}

// WorkflowTemplates returns built-in curated workflow templates.
func WorkflowTemplates() []WorkflowTemplate {
	return []WorkflowTemplate{
		{
			Key:         "archive-screenshots",
			Name:        "Archive Screenshots",
			Description: "Automatically archive uploaded screenshots and tag them under Utilities/Screenshots",
			Trigger:     "asset.upload",
			FiltersJSON: `{"filenameContains":"Screenshot"}`,
			ActionsJSON: `[{"type":"add_tag","value":"Utilities/Screenshots"},{"type":"archive"}]`,
		},
		{
			Key:         "tag-receipts-ocr",
			Name:        "Tag Receipts (OCR)",
			Description: "Tag receipts or invoices automatically once OCR finishes extracting text",
			Trigger:     "asset.ocr",
			FiltersJSON: `{"filenameContains":""}`,
			ActionsJSON: `[{"type":"add_tag","value":"Documents/OCR"}]`,
		},
		{
			Key:         "favorite-five-star",
			Name:        "Favorite 5-Star Photos",
			Description: "Mark 5-star rated camera imports as favorites automatically after metadata extraction",
			Trigger:     "asset.metadata",
			FiltersJSON: `{"minRating":5}`,
			ActionsJSON: `[{"type":"set_favorite","value":"true"}]`,
		},
		{
			Key:         "tag-videos",
			Name:        "Tag Home Videos",
			Description: "Automatically tag newly uploaded or scanned videos under Media/Home Videos",
			Trigger:     "asset.upload",
			FiltersJSON: `{"mediaType":"video"}`,
			ActionsJSON: `[{"type":"add_tag","value":"Media/Home Videos"}]`,
		},
		{
			Key:         "tag-geotagged-trips",
			Name:        "Tag Geotagged Photos",
			Description: "Tag photos containing GPS coordinates under Places/Geotagged after metadata extraction",
			Trigger:     "asset.metadata",
			FiltersJSON: `{"hasLocation":true}`,
			ActionsJSON: `[{"type":"add_tag","value":"Places/Geotagged"}]`,
		},
	}
}

// ValidateWorkflowActions validates action syntax and enforces album editor
// authorization on any add_to_album target at workflow save time (P0-03).
func (s *Service) ValidateWorkflowActions(ctx context.Context, ownerID core.ID, actionsJSON string) error {
	var actions []workflowActionSpec
	if err := json.Unmarshal([]byte(actionsJSON), &actions); err != nil {
		return fmt.Errorf("%w: invalid workflow actions JSON: %w", core.ErrInvalid, err)
	}
	for _, act := range actions {
		switch act.Type {
		case "add_tag", "favorite", "set_favorite", "archive", "set_description":
		case "add_to_album":
			aidStr := act.resolvedAlbumID()
			aid, err := core.ParseID(aidStr)
			if err != nil {
				return fmt.Errorf("%w: invalid album id %q", core.ErrInvalid, aidStr)
			}
			if !s.canEditAlbum(ctx, ownerID, aid) {
				return fmt.Errorf("%w: no editor access to album %s", core.ErrForbidden, aid)
			}
		default:
			return fmt.Errorf("%w: unknown workflow action %q", core.ErrInvalid, act.Type)
		}
	}
	return nil
}

func (s *Service) canEditAlbum(ctx context.Context, userID, albumID core.ID) bool {
	al, err := s.store.PhotoAlbums().Get(ctx, albumID)
	if err != nil {
		return false
	}
	if al.OwnerID == userID {
		return true
	}
	members, err := s.store.PhotoAlbums().ListMembers(ctx, albumID)
	if err != nil {
		return false
	}
	for _, m := range members {
		if m.UserID == userID && (m.Role == core.PhotoAlbumRoleOwner || m.Role == core.PhotoAlbumRoleEditor) {
			return true
		}
	}
	return false
}

// TriggerWorkflows evaluates all enabled workflows owned by ownerID matching
// trigger against itemIDs.
func (s *Service) TriggerWorkflows(ctx context.Context, ownerID core.ID, trigger string, itemIDs []core.ID) {
	if len(itemIDs) == 0 {
		return
	}
	wfs, err := s.store.PhotoExtras().ListWorkflows(ctx, ownerID)
	if err != nil || len(wfs) == 0 {
		return
	}
	wantTrigger := normalizeWorkflowTrigger(trigger)
	for i := range wfs {
		if !wfs[i].Enabled || (normalizeWorkflowTrigger(wfs[i].Trigger) != wantTrigger && wantTrigger != "manual") {
			continue
		}
		_, _, _ = s.RunWorkflow(ctx, &wfs[i], itemIDs)
	}
}

// RunWorkflow runs a single workflow against itemIDs (or all recent timeline
// assets owned by wf.OwnerID when itemIDs is empty).
func (s *Service) RunWorkflow(ctx context.Context, wf *core.PhotoWorkflow, itemIDs []core.ID) (matched, executed int, err error) {
	var filter workflowFilterSpec
	_ = json.Unmarshal([]byte(wf.FiltersJSON), &filter)
	var actions []workflowActionSpec
	if err := json.Unmarshal([]byte(wf.ActionsJSON), &actions); err != nil {
		return 0, 0, fmt.Errorf("%w: invalid workflow actions JSON: %w", core.ErrInvalid, err)
	}
	if len(actions) == 0 {
		return 0, 0, nil
	}

	var entries []core.PhotoAssetWithExif
	if len(itemIDs) > 0 {
		bundle, berr := s.store.PhotoAssets().GetMany(ctx, itemIDs)
		if berr != nil {
			return 0, 0, berr
		}
		for _, id := range itemIDs {
			// P0-03: Strictly exclude Locked Folder, Hidden, and Trashed assets from workflows.
			if e, ok := bundle[id]; ok && e.Asset.OwnerID == wf.OwnerID &&
				e.Asset.TrashedAt == nil &&
				e.Asset.Visibility != core.PhotoVisibilityLocked &&
				e.Asset.Visibility != core.PhotoVisibilityHidden {
				entries = append(entries, e)
			}
		}
	} else {
		page, serr := s.store.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
			OwnerIDs: []core.ID{wf.OwnerID},
			Limit:    2000,
		}, wf.OwnerID)
		if serr != nil {
			return 0, 0, serr
		}
		entries = page.Items
	}

	for i := range entries {
		e := &entries[i]
		if !s.workflowMatches(ctx, wf.OwnerID, e, &filter) {
			continue
		}
		matched++
		var msgs []string
		status := "ok"
		for _, act := range actions {
			if aerr := s.executeWorkflowAction(ctx, wf.OwnerID, e.Asset.ItemID, act); aerr != nil {
				status = "error"
				msgs = append(msgs, act.Type+": "+aerr.Error())
			} else {
				msgs = append(msgs, act.Type)
			}
		}
		executed++
		_ = s.store.PhotoExtras().AddWorkflowLog(ctx, &core.PhotoWorkflowLog{
			WorkflowID: wf.ID,
			ItemID:     e.Asset.ItemID,
			Status:     status,
			Message:    strings.Join(msgs, ", "),
		})
	}
	return matched, executed, nil
}

func (s *Service) workflowMatches(ctx context.Context, ownerID core.ID, e *core.PhotoAssetWithExif, f *workflowFilterSpec) bool {
	if f.MediaType != "" && !strings.EqualFold(string(e.Asset.MediaType), f.MediaType) {
		return false
	}
	if f.FilenameContains != "" && !strings.Contains(strings.ToLower(e.Asset.OriginalFileName), strings.ToLower(f.FilenameContains)) {
		return false
	}
	if f.Make != "" && (e.Exif == nil || !strings.Contains(strings.ToLower(e.Exif.Make), strings.ToLower(f.Make))) {
		return false
	}
	wantModel := f.Model
	if wantModel == "" {
		wantModel = f.CameraModel
	}
	if wantModel != "" && (e.Exif == nil || !strings.Contains(strings.ToLower(e.Exif.Model), strings.ToLower(wantModel))) {
		return false
	}
	if f.City != "" && (e.Exif == nil || !strings.EqualFold(e.Exif.City, f.City)) {
		return false
	}
	if f.Country != "" && (e.Exif == nil || !strings.EqualFold(e.Exif.Country, f.Country)) {
		return false
	}
	if f.MinRating > 0 && (e.Exif == nil || e.Exif.Rating == nil || *e.Exif.Rating < f.MinRating) {
		return false
	}
	if f.HasLocation != nil {
		hasLoc := e.Exif != nil && e.Exif.Latitude != nil && e.Exif.Longitude != nil
		if hasLoc != *f.HasLocation {
			return false
		}
	}
	if f.Favorite != nil {
		fav := e.Favorite
		if ud, err := s.store.UserData().Get(ctx, ownerID, e.Asset.ItemID); err == nil {
			fav = ud.Favorite
		}
		if fav != *f.Favorite {
			return false
		}
	}
	if f.Tag != "" {
		found := false
		if tags, err := s.store.PhotoTags().ListTagsForAsset(ctx, e.Asset.ItemID); err == nil {
			for _, t := range tags {
				if strings.EqualFold(t.Value, f.Tag) || strings.EqualFold(t.Name, f.Tag) {
					found = true
					break
				}
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (s *Service) executeWorkflowAction(ctx context.Context, ownerID, itemID core.ID, act workflowActionSpec) error {
	switch act.Type {
	case "add_tag":
		if strings.TrimSpace(act.Value) == "" {
			return nil
		}
		tag, err := s.store.PhotoTags().UpsertByValue(ctx, ownerID, act.Value, "")
		if err != nil {
			return err
		}
		_, err = s.store.PhotoTags().TagAssets(ctx, tag.ID, []core.ID{itemID})
		return err
	case "add_to_album":
		aidStr := act.resolvedAlbumID()
		aid, err := core.ParseID(aidStr)
		if err != nil {
			return err
		}
		// P0-03: Re-verify editor/owner permission on target album at execution time.
		if !s.canEditAlbum(ctx, ownerID, aid) {
			return fmt.Errorf("%w: no editor access to album %s", core.ErrForbidden, aid)
		}
		_, err = s.store.PhotoAlbums().AddAssets(ctx, aid, ownerID, []core.ID{itemID})
		return err
	case "set_favorite", "favorite":
		ud, err := s.store.UserData().Get(ctx, ownerID, itemID)
		if err != nil {
			ud = core.UserData{UserID: ownerID, ItemID: itemID}
		}
		ud.Favorite = true
		if strings.EqualFold(act.Value, "false") {
			ud.Favorite = false
		}
		return s.store.UserData().Put(ctx, &ud)
	case "archive":
		vis := core.PhotoVisibilityArchive
		return s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{itemID}, core.PhotoMetaPatch{Visibility: &vis})
	case "set_description":
		desc := act.Value
		return s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{itemID}, core.PhotoMetaPatch{Description: &desc})
	default:
		return fmt.Errorf("unknown workflow action %q", act.Type)
	}
}

// ============================================================================
// 5. Storage Template Migration & Empty-Directory Pruning
// ============================================================================

// MigrateStorageTemplate moves managed-upload photo assets into the path layout
// defined by their library's StorageTemplate, moving companion .xmp sidecars
// alongside and pruning empty directories.
func (s *Service) MigrateStorageTemplate(ctx context.Context, libraryID *core.ID, dryRun bool) (scanned, moved, failed int, err error) {
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	sysCfg, _ := s.store.PhotoExtras().GetSystemConfig(ctx)
	for _, lib := range libs {
		if !lib.ManagedUpload || (lib.Kind != core.LibraryPhotos && lib.Kind != core.LibraryHomeVideos) || len(lib.Paths) == 0 {
			continue
		}
		if libraryID != nil && !libraryID.IsZero() && lib.ID != *libraryID {
			continue
		}
		rootDir := filepath.FromSlash(lib.Paths[0])
		var libItems []core.Item
		for it, werr := range s.store.Items().Walk(ctx, core.ItemQuery{
			LibraryIDs: []core.ID{lib.ID},
			Kinds:      []core.ItemKind{core.KindPhoto, core.KindVideo},
		}) {
			if werr != nil {
				return scanned, moved, failed, werr
			}
			libItems = append(libItems, it)
		}
		ids := make([]core.ID, len(libItems))
		for i, it := range libItems {
			ids[i] = it.ID
		}
		bundle, _ := s.store.PhotoAssets().GetMany(ctx, ids)
		labelCache := make(map[core.ID]string)

		for _, it := range libItems {
			if it.Path == "" || strings.HasPrefix(it.Path, core.RemoteScheme) {
				continue
			}
			entry, ok := bundle[it.ID]
			if !ok {
				continue
			}
			scanned++
			label, ok := labelCache[entry.Asset.OwnerID]
			if !ok {
				if us, uerr := s.store.PhotoExtras().GetUserSettings(ctx, entry.Asset.OwnerID); uerr == nil {
					label = us.StorageLabel
				}
				labelCache[entry.Asset.OwnerID] = label
			}
			var albumName string
			var albumStart, albumEnd *time.Time
			if albums, aerr := s.store.PhotoAlbums().ListAlbumsForAsset(ctx, it.ID); aerr == nil && len(albums) > 0 {
				albumName = albums[0].Name
				albumStart = albums[0].StartDate
				albumEnd = albums[0].EndDate
			}
			origLocal := filepath.FromSlash(it.Path)
			ext := strings.TrimPrefix(filepath.Ext(entry.Asset.OriginalFileName), ".")
			base := strings.TrimSuffix(entry.Asset.OriginalFileName, filepath.Ext(entry.Asset.OriginalFileName))
			tmpl := lib.StorageTemplate
			if tmpl == "" {
				tmpl = sysCfg.DefaultStorageTemplate
			}
			rel, rerr := core.RenderStorageTemplate(tmpl, core.StorageTemplateMeta{
				TakenAt:            entry.Asset.TakenAt,
				LocalOffsetMinutes: entry.Asset.LocalOffsetMinutes,
				Filename:           base,
				Extension:          ext,
				AssetID:            it.ID,
				AlbumName:          albumName,
				AlbumStartDate:     albumStart,
				AlbumEndDate:       albumEnd,
				StorageLabel:       label,
			})
			if rerr != nil {
				failed++
				continue
			}
			targetLocal := filepath.Join(rootDir, filepath.FromSlash(rel))
			if filepath.Clean(origLocal) == filepath.Clean(targetLocal) {
				continue
			}
			if dryRun {
				moved++
				continue
			}
			if _, statErr := os.Stat(origLocal); statErr != nil {
				failed++
				continue
			}
			destLocal := uniqueDestPath(targetLocal)
			if mkErr := os.MkdirAll(filepath.Dir(destLocal), 0o755); mkErr != nil {
				failed++
				continue
			}
			if mvErr := moveFile(origLocal, destLocal); mvErr != nil {
				failed++
				_ = s.store.PhotoExtras().RecordStorageMove(ctx, &core.PhotoStorageMove{
					ItemID: it.ID, OldPath: origLocal, NewPath: destLocal, Status: "failed",
				})
				continue
			}
			// Move companion .xmp sidecar if present.
			if _, xerr := os.Stat(origLocal + ".xmp"); xerr == nil {
				_ = moveFile(origLocal+".xmp", destLocal+".xmp")
			}
			it.Path = filepath.ToSlash(destLocal)
			if uerr := s.store.Items().Upsert(ctx, it); uerr != nil {
				// Best-effort rollback on DB error.
				_ = moveFile(destLocal, origLocal)
				failed++
				continue
			}
			_ = s.store.PhotoExtras().RecordStorageMove(ctx, &core.PhotoStorageMove{
				ItemID: it.ID, OldPath: origLocal, NewPath: destLocal, Status: "done",
			})
			pruneEmptyDirs(filepath.Dir(origLocal), rootDir)
			moved++
		}
	}
	return scanned, moved, failed, nil
}

func pruneEmptyDirs(dir, stopAt string) {
	stopClean := filepath.Clean(stopAt)
	cur := filepath.Clean(dir)
	for cur != stopClean && strings.HasPrefix(cur, stopClean+string(filepath.Separator)) {
		entries, err := os.ReadDir(cur)
		if err != nil || len(entries) > 0 {
			break
		}
		if os.Remove(cur) != nil {
			break
		}
		cur = filepath.Dir(cur)
	}
}

// ============================================================================
// 6. Storage Integrity Scanner (Untracked / Missing / Checksum Mismatch) + CSV
// ============================================================================

// RunIntegrityCheck scans photo/home-video libraries for untracked files on
// disk, missing DB files, and SHA-256 checksum mismatches.
func (s *Service) RunIntegrityCheck(ctx context.Context, kind string, libraryID *core.ID) (untracked, missing, mismatch int, err error) {
	if kind == "" {
		kind = "all"
	}
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	var untrackedReps, missingReps, mismatchReps []core.PhotoIntegrityReport

	for _, lib := range libs {
		if lib.Kind != core.LibraryPhotos && lib.Kind != core.LibraryHomeVideos {
			continue
		}
		if libraryID != nil && !libraryID.IsZero() && lib.ID != *libraryID {
			continue
		}
		var libItems []core.Item
		for it, werr := range s.store.Items().Walk(ctx, core.ItemQuery{
			LibraryIDs: []core.ID{lib.ID},
			Kinds:      []core.ItemKind{core.KindPhoto, core.KindVideo},
		}) {
			if werr != nil {
				return untracked, missing, mismatch, werr
			}
			libItems = append(libItems, it)
		}
		knownPaths := make(map[string]core.Item, len(libItems))
		ids := make([]core.ID, len(libItems))
		for i, it := range libItems {
			ids[i] = it.ID
			knownPaths[filepath.Clean(filepath.FromSlash(it.Path))] = it
		}
		bundle, _ := s.store.PhotoAssets().GetMany(ctx, ids)

		if kind == "all" || kind == "missing" || kind == "checksum_mismatch" {
			for _, it := range libItems {
				if it.Path == "" || strings.HasPrefix(it.Path, core.RemoteScheme) {
					continue
				}
				localPath := filepath.FromSlash(it.Path)
				fi, statErr := os.Stat(localPath)
				if statErr != nil {
					if kind == "all" || kind == "missing" {
						idCopy := it.ID
						missingReps = append(missingReps, core.PhotoIntegrityReport{
							Kind:      "missing",
							LibraryID: lib.ID,
							ItemID:    &idCopy,
							Path:      it.Path,
						})
						offline := true
						_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{it.ID}, core.PhotoMetaPatch{IsOffline: &offline})
					}
					continue
				}
				if (kind == "all" || kind == "checksum_mismatch") && bundle[it.ID].Asset.ContentHash != nil {
					want := hex.EncodeToString(bundle[it.ID].Asset.ContentHash)
					if actual, herr := hashFileSHA256(localPath); herr == nil {
						got := hex.EncodeToString(actual)
						if want != "" && got != want {
							idCopy := it.ID
							mismatchReps = append(mismatchReps, core.PhotoIntegrityReport{
								Kind:         "checksum_mismatch",
								LibraryID:    lib.ID,
								ItemID:       &idCopy,
								Path:         it.Path,
								ExpectedHash: want,
								ActualHash:   got,
								FileSize:     fi.Size(),
							})
						}
					}
				}
			}
		}

		if (kind == "all" || kind == "untracked") && len(lib.Paths) > 0 {
			exclRules := library.ParseExclusionPatterns(lib.EffectiveExclusionPatterns())
			for _, rootSlash := range lib.Paths {
				if strings.HasPrefix(rootSlash, core.RemoteScheme) {
					continue
				}
				rootDir := filepath.FromSlash(rootSlash)
				ignores := &library.IgnoreFiles{
					FS:         os.DirFS(rootDir),
					ExtraRules: exclRules,
				}
				_ = filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, werr error) error {
					if werr != nil {
						return nil
					}
					if p != rootDir {
						if rel, rerr := filepath.Rel(rootDir, p); rerr == nil {
							relSlash := filepath.ToSlash(rel)
							if ign, _ := ignores.Ignored(relSlash, d.IsDir()); ign {
								if d.IsDir() {
									return filepath.SkipDir
								}
								return nil
							}
						}
					}
					if d.IsDir() {
						return nil
					}
					name := d.Name()
					if strings.HasPrefix(name, ".") || strings.HasSuffix(strings.ToLower(name), ".xmp") || strings.HasSuffix(strings.ToLower(name), ".part") {
						return nil
					}
					if _, ok := knownPaths[filepath.Clean(p)]; !ok {
						var sz int64
						if fi, err := d.Info(); err == nil {
							sz = fi.Size()
						}
						untrackedReps = append(untrackedReps, core.PhotoIntegrityReport{
							Kind:      "untracked",
							LibraryID: lib.ID,
							Path:      filepath.ToSlash(p),
							FileSize:  sz,
						})
					}
					return nil
				})
			}
		}
	}

	if kind == "all" || kind == "untracked" {
		if err := s.store.PhotoExtras().ReplaceIntegrityReports(ctx, "untracked", untrackedReps); err != nil {
			return 0, 0, 0, err
		}
	}
	if kind == "all" || kind == "missing" {
		if err := s.store.PhotoExtras().ReplaceIntegrityReports(ctx, "missing", missingReps); err != nil {
			return 0, 0, 0, err
		}
	}
	if kind == "all" || kind == "checksum_mismatch" {
		if err := s.store.PhotoExtras().ReplaceIntegrityReports(ctx, "checksum_mismatch", mismatchReps); err != nil {
			return 0, 0, 0, err
		}
	}
	return len(untrackedReps), len(missingReps), len(mismatchReps), nil
}

// csvSafeCell neutralizes spreadsheet formula injection (=, +, -, @, tab, CR)
// in exported CSV fields (P1-05).
func csvSafeCell(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	default:
		return v
	}
}

// ExportIntegrityCSV renders unresolved integrity reports as a CSV byte buffer.
func (s *Service) ExportIntegrityCSV(ctx context.Context, kind string) ([]byte, error) {
	reps, _, err := s.store.PhotoExtras().ListIntegrityReports(ctx, kind, false, 50000, 0)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"id", "kind", "library_id", "item_id", "path", "expected_hash", "actual_hash", "file_size", "created_at"})
	for _, r := range reps {
		itemID := ""
		if r.ItemID != nil {
			itemID = r.ItemID.String()
		}
		_ = w.Write([]string{
			r.ID.String(), r.Kind, r.LibraryID.String(), itemID, csvSafeCell(r.Path),
			csvSafeCell(r.ExpectedHash), csvSafeCell(r.ActualHash), strconv.FormatInt(r.FileSize, 10), r.CreatedAt.Format(time.RFC3339),
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ============================================================================
// 7. Per-Asset & Global Photo Jobs, Closest People, Locked PIN Management
// ============================================================================

// RunAssetJobs re-runs a targeted pipeline stage on a set of assets.
func (s *Service) RunAssetJobs(ctx context.Context, itemIDs []core.ID, jobKind string) (int, error) {
	// Validate jobKind up front and map to canonical queue name for concurrency/metrics (P2-02).
	queueName := jobKind
	switch jobKind {
	case "regenerate_thumbnail", "thumbnails":
		queueName = "thumbnails"
	case "refresh_metadata", "metadata":
		queueName = "metadata"
	case "refresh_faces", "faces":
		queueName = "faces"
	case "semantic", "ocr":
		queueName = jobKind
	case "write_sidecar", "sidecar_write":
		queueName = "sidecar_write"
	case "transcode_video":
		queueName = "thumbnails"
	default:
		return 0, fmt.Errorf("%w: unknown job kind %q", core.ErrInvalid, jobKind)
	}
	conc := 2
	if s.queues != nil {
		conc = s.queues.concurrency(queueName)
		s.queues.enqueue(queueName, len(itemIDs))
	}
	var doneCount atomic.Int64
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, id := range itemIDs {
		g.Go(func() error {
			if s.queues != nil {
				s.queues.startOne(queueName)
			}
			var itemErr error
			okRun := false
			defer func() {
				if s.queues != nil {
					if okRun {
						s.queues.finish(queueName, 1, id.String(), nil)
					} else {
						s.queues.finish(queueName, 0, id.String(), itemErr)
					}
				}
			}()
			entry, err := s.store.PhotoAssets().Get(gctx, id)
			if err != nil {
				itemErr = err
				return nil
			}
			item, err := s.store.Items().Get(gctx, id)
			if err != nil {
				itemErr = err
				return nil
			}
			switch jobKind {
			case "regenerate_thumbnail", "thumbnails":
				_ = os.RemoveAll(filepath.Join(s.cacheDir, "photos", id.String()))
				if entry.Asset.IsEdited && len(entry.Edits) > 0 {
					itemErr = s.RenderEditedTiers(gctx, id, entry.Edits)
				} else if raw, rerr := s.readStorageFile(gctx, item.Path); rerr == nil && entry.Asset.MediaType == core.PhotoMediaImage {
					if tiers, perr := imaging.ProcessPhoto(raw, s.photoImagingOptions(gctx, false, item.Path)); perr == nil {
						_ = s.writeCachedTiers(id, false, tiers)
					} else {
						itemErr = perr
					}
				}
				if itemErr == nil {
					okRun = true
					doneCount.Add(1)
				}
			case "refresh_metadata", "metadata":
				if item.Path != "" {
					localPath := ""
					if !strings.HasPrefix(item.Path, core.RemoteScheme) {
						localPath = filepath.FromSlash(item.Path)
					}
					if _, err := s.IngestFile(gctx, IngestParams{
						Item:     item,
						OwnerID:  entry.Asset.OwnerID,
						FilePath: localPath,
					}); err == nil {
						okRun = true
						doneCount.Add(1)
					} else {
						itemErr = err
					}
				}
			case "refresh_faces", "faces", "semantic", "ocr":
				p := s.tierPath(id, false, "preview")
				raw, rerr := os.ReadFile(p)
				// P1-03: If preview cache is cold, render unedited preview on-demand first.
				if (rerr != nil || len(raw) == 0) && entry.Asset.MediaType == core.PhotoMediaImage {
					if src, serr := s.readStorageFile(gctx, item.Path); serr == nil {
						if tiers, perr := imaging.ProcessPhoto(src, s.photoImagingOptions(gctx, false, item.Path)); perr == nil {
							_ = s.writeCachedTiers(id, false, tiers)
							raw = tiers.Preview
						}
					}
				}
				if len(raw) > 0 {
					runFaces := jobKind == "refresh_faces" || jobKind == "faces"
					runSem := jobKind == "semantic"
					runOCR := jobKind == "ocr"
					s.analyzeWithVisionScoped(gctx, id, entry.Asset.OwnerID, raw, runFaces, runSem, runOCR)
					okRun = true
					doneCount.Add(1)
				}
			case "write_sidecar", "sidecar_write":
				if err := s.WriteAssetSidecar(gctx, id); err == nil {
					okRun = true
					doneCount.Add(1)
				} else {
					itemErr = err
				}
			case "transcode_video":
				if entry.Asset.MediaType == core.PhotoMediaVideo {
					if _, _, err := s.GetOrTranscodeVideo(gctx, id); err == nil {
						okRun = true
						doneCount.Add(1)
					} else {
						itemErr = err
					}
				}
			}
			return nil
		})
	}
	_ = g.Wait()
	return int(doneCount.Load()), nil
}

// PhotoJobStat summarizes total vs pending assets for an admin job queue.
type PhotoJobStat struct {
	Name         string
	TotalAssets  int
	MissingCount int
}

// GetPhotoJobStats returns queue summary counts for the Admin Photo Console.
func (s *Service) GetPhotoJobStats(ctx context.Context) ([]PhotoJobStat, error) {
	users, err := s.store.Users().List(ctx)
	if err != nil {
		return nil, err
	}
	var totalAssets, totalImages, missingThumbs, missingGeo, unclusteredFaces, missingEmb int
	activeModel := s.activeClipModel(ctx)
	embSet := make(map[core.ID]bool)
	if embs, err := s.store.PhotoAssets().ListEmbeddings(ctx, activeModel); err == nil {
		for _, e := range embs {
			embSet[e.ItemID] = true
		}
	}
	for _, u := range users {
		page, err := s.store.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
			OwnerIDs: []core.ID{u.ID},
			Limit:    20000,
		}, u.ID)
		if err != nil {
			continue
		}
		for _, e := range page.Items {
			totalAssets++
			if e.Asset.MediaType == core.PhotoMediaImage {
				totalImages++
				if !embSet[e.Asset.ItemID] {
					missingEmb++
				}
			}
			if _, serr := os.Stat(s.tierPath(e.Asset.ItemID, false, "thumb")); serr != nil {
				missingThumbs++
			}
			if e.Exif != nil && e.Exif.Latitude != nil && e.Exif.City == "" {
				missingGeo++
			}
		}
		if faces, err := s.store.PhotoPeople().ListAllFaces(ctx, u.ID); err == nil {
			for _, f := range faces {
				if f.PersonID == nil && !f.Hidden {
					unclusteredFaces++
				}
			}
		}
	}
	return []PhotoJobStat{
		{Name: "thumbnails", TotalAssets: totalAssets, MissingCount: missingThumbs},
		{Name: "metadata", TotalAssets: totalAssets, MissingCount: missingGeo},
		{Name: "semantic", TotalAssets: totalImages, MissingCount: missingEmb},
		{Name: "face_clustering", TotalAssets: totalImages, MissingCount: unclusteredFaces},
		{Name: "duplicates", TotalAssets: totalAssets, MissingCount: 0},
		{Name: "sidecar_write", TotalAssets: totalAssets, MissingCount: 0},
		{Name: "memories", TotalAssets: totalAssets, MissingCount: 0},
		{Name: "storage_migration", TotalAssets: totalAssets, MissingCount: 0},
		{Name: "trash_purge", TotalAssets: totalAssets, MissingCount: 0},
		{Name: "person_cleanup", TotalAssets: totalImages, MissingCount: 0},
		{Name: "tag_cleanup", TotalAssets: totalAssets, MissingCount: 0},
		{Name: "memory_cleanup", TotalAssets: totalAssets, MissingCount: 0},
	}, nil
}

// RunPhotoJob executes a global maintenance job across all users.
func (s *Service) RunPhotoJob(ctx context.Context, jobKind string, all bool) (int, error) {
	if s.queues != nil && s.queues.isPaused(jobKind) {
		return 0, fmt.Errorf("%w: queue %q is currently paused", core.ErrInvalid, jobKind)
	}
	if s.queues != nil {
		s.queues.begin(jobKind, 1)
	}
	processed, err := s.runPhotoJobInner(ctx, jobKind, all)
	if s.queues != nil {
		s.queues.finish(jobKind, processed, "", err)
	}
	return processed, err
}

func (s *Service) runPhotoJobInner(ctx context.Context, jobKind string, all bool) (int, error) {
	users, err := s.store.Users().List(ctx)
	if err != nil {
		return 0, err
	}
	switch jobKind {
	case "person_cleanup":
		return s.RunPersonCleanup(ctx)
	case "tag_cleanup":
		return s.RunTagCleanup(ctx)
	case "memory_cleanup":
		return s.RunMemoryCleanup(ctx)
	case "storage_migration":
		_, moved, _, err := s.MigrateStorageTemplate(ctx, nil, false)
		return moved, err
	case "trash_purge":
		days := 30
		if cfg, cerr := s.store.PhotoExtras().GetSystemConfig(ctx); cerr == nil && cfg.TrashRetentionDays > 0 {
			days = cfg.TrashRetentionDays
		}
		cutoff := time.Now().UTC().AddDate(0, 0, -days)
		expired, err := s.store.PhotoAssets().ListExpiredTrashed(ctx, cutoff)
		if err != nil {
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
	case "duplicates":
		total := 0
		for _, u := range users {
			n, _ := s.ScanDuplicates(ctx, u.ID)
			total += n
		}
		return total, nil
	case "face_clustering":
		total := 0
		for _, u := range users {
			n, _ := s.RunFaceClustering(ctx, u.ID)
			total += n
		}
		return total, nil
	case "memories":
		total := 0
		now := time.Now().UTC()
		for _, u := range users {
			n, _ := s.GenerateMemories(ctx, u.ID, now)
			total += n
		}
		return total, nil
	case "thumbnails", "metadata", "faces", "semantic", "ocr", "sidecar_write":
		var embSet map[core.ID]bool
		if !all && jobKind == "semantic" {
			embSet = make(map[core.ID]bool)
			if embs, err := s.store.PhotoAssets().ListEmbeddings(ctx, s.activeClipModel(ctx)); err == nil {
				for _, e := range embs {
					embSet[e.ItemID] = true
				}
			}
		}
		var targetIDs []core.ID
		for _, u := range users {
			page, err := s.store.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
				OwnerIDs: []core.ID{u.ID},
				Limit:    10000,
			}, u.ID)
			if err != nil {
				continue
			}
			for _, e := range page.Items {
				if !all && jobKind == "thumbnails" {
					if _, serr := os.Stat(s.tierPath(e.Asset.ItemID, false, "thumb")); serr == nil {
						continue
					}
				}
				if !all && jobKind == "semantic" {
					if e.Asset.MediaType != core.PhotoMediaImage || embSet[e.Asset.ItemID] {
						continue
					}
				}
				targetIDs = append(targetIDs, e.Asset.ItemID)
			}
		}
		return s.RunAssetJobs(ctx, targetIDs, jobKind)
	default:
		return 0, fmt.Errorf("%w: unknown photo job %q", core.ErrInvalid, jobKind)
	}
}

// PersonSimilarity pairs a PhotoPerson with their cosine similarity to a target person.
type PersonSimilarity struct {
	Person core.PhotoPerson
	Score  float32
}

// FindClosestPeople computes embedding centroids per person for ownerID and
// returns the most similar other people (used by Merge People UI).
func (s *Service) FindClosestPeople(ctx context.Context, ownerID, targetPersonID core.ID, limit int) ([]PersonSimilarity, error) {
	if limit <= 0 {
		limit = 20
	}
	faces, err := s.store.PhotoPeople().ListAllFaces(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	byPerson := make(map[core.ID][][]float32)
	for _, f := range faces {
		if f.PersonID == nil || f.Hidden || len(f.Embedding) < 16 || len(f.Embedding)%4 != 0 {
			continue
		}
		byPerson[*f.PersonID] = append(byPerson[*f.PersonID], decodeFloat32s(f.Embedding))
	}
	centroid := func(vecs [][]float32) []float32 {
		if len(vecs) == 0 {
			return nil
		}
		dim := len(vecs[0])
		sum := make([]float32, dim)
		for _, v := range vecs {
			if len(v) != dim {
				continue
			}
			for i := range dim {
				sum[i] += v[i]
			}
		}
		var norm float64
		for _, x := range sum {
			norm += float64(x) * float64(x)
		}
		if norm == 0 {
			return nil
		}
		inv := float32(1.0 / math.Sqrt(norm))
		for i := range sum {
			sum[i] *= inv
		}
		return sum
	}
	targetCent := centroid(byPerson[targetPersonID])
	if len(targetCent) == 0 {
		return nil, nil
	}
	people, err := s.store.PhotoPeople().List(ctx, ownerID, true)
	if err != nil {
		return nil, err
	}
	var out []PersonSimilarity
	for _, person := range people {
		if person.ID == targetPersonID {
			continue
		}
		c := centroid(byPerson[person.ID])
		if len(c) != len(targetCent) {
			continue
		}
		var dot float32
		for i := range targetCent {
			dot += targetCent[i] * c[i]
		}
		out = append(out, PersonSimilarity{Person: person, Score: dot})
	}
	slices.SortFunc(out, func(a, b PersonSimilarity) int {
		return cmp.Compare(b.Score, a.Score)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// HasLockedFolderPin reports whether userID has a dedicated PIN credential.
func (s *Service) HasLockedFolderPin(ctx context.Context, userID core.ID) bool {
	_, err := s.store.Credentials().Get(ctx, userID, core.CredentialPIN)
	return err == nil
}

// SetLockedFolderPin creates, rotates or clears a user's Locked Folder PIN
// after verifying their account password credential (or existing PIN for
// passwordless Passkey/cloud accounts, P0-05).
func (s *Service) SetLockedFolderPin(ctx context.Context, userID core.ID, currentPassword, newPin string, clearPin bool) (bool, error) {
	if pwCred, err := s.store.Credentials().Get(ctx, userID, core.CredentialPassword); err == nil && pwCred.Data != "" {
		ok, _, verr := auth.VerifyPassword(pwCred.Data, currentPassword)
		if verr != nil || !ok {
			return false, fmt.Errorf("%w: invalid account password", core.ErrForbidden)
		}
	} else if pinCred, perr := s.store.Credentials().Get(ctx, userID, core.CredentialPIN); perr == nil && pinCred.Data != "" {
		ok, _, verr := auth.VerifyPassword(pinCred.Data, currentPassword)
		if verr != nil || !ok {
			return false, fmt.Errorf("%w: invalid current PIN", core.ErrForbidden)
		}
	}
	if clearPin {
		if err := s.store.Credentials().Delete(ctx, userID, core.CredentialPIN); err != nil && !errors.Is(err, core.ErrNotFound) {
			return false, err
		}
	} else {
		newPin = strings.TrimSpace(newPin)
		if len(newPin) < 4 || len(newPin) > 32 {
			return false, fmt.Errorf("%w: PIN must be between 4 and 32 characters", core.ErrInvalid)
		}
		if err := s.store.Credentials().Put(ctx, &core.Credential{
			UserID: userID,
			Kind:   core.CredentialPIN,
			Data:   auth.HashPassword(newPin),
		}); err != nil {
			return false, err
		}
	}
	// Revoke active vault tokens for this user when PIN changes/clears.
	s.mu.Lock()
	for tok, entry := range s.lockedTokens {
		if entry.UserID == userID {
			delete(s.lockedTokens, tok)
		}
	}
	s.mu.Unlock()
	return !clearPin, nil
}

// PlanDownloadArchives splits a set of assets into multi-part ZIP archive
// plans bounded by archiveSizeMB (default 4096 MB) while optionally including
// Apple Live Photo companion videos.
type DownloadArchivePlan struct {
	ItemIDs    []core.ID
	TotalBytes int64
}

func (s *Service) PlanDownloadArchives(ctx context.Context, user core.User, ids []core.ID, archiveSizeMB int, includeMotion bool) (int64, []DownloadArchivePlan, error) {
	if archiveSizeMB <= 0 {
		archiveSizeMB = 4096
	}
	limitBytes := int64(archiveSizeMB) * 1024 * 1024
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return 0, nil, err
	}
	var allIDs []core.ID
	var sizes []int64
	seen := make(map[core.ID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		e, ok := bundle[id]
		if !ok || e.Asset.TrashedAt != nil {
			continue
		}
		if s.CanReadAsset(ctx, user, &e.Asset, "") != nil {
			continue
		}
		seen[id] = true
		allIDs = append(allIDs, id)
		sizes = append(sizes, max(int64(1), e.Asset.FileSize))
		if includeMotion && e.Asset.LivePhotoVideoID != nil && !seen[*e.Asset.LivePhotoVideoID] {
			cid := *e.Asset.LivePhotoVideoID
			if ce, err := s.store.PhotoAssets().Get(ctx, cid); err == nil {
				seen[cid] = true
				allIDs = append(allIDs, cid)
				sizes = append(sizes, max(int64(1), ce.Asset.FileSize))
			}
		}
	}
	var totalBytes int64
	var parts []DownloadArchivePlan
	var cur DownloadArchivePlan
	for i, id := range allIDs {
		sz := sizes[i]
		totalBytes += sz
		if len(cur.ItemIDs) > 0 && cur.TotalBytes+sz > limitBytes {
			parts = append(parts, cur)
			cur = DownloadArchivePlan{}
		}
		cur.ItemIDs = append(cur.ItemIDs, id)
		cur.TotalBytes += sz
	}
	if len(cur.ItemIDs) > 0 {
		parts = append(parts, cur)
	}
	return totalBytes, parts, nil
}

// CheckQuota verifies that adding incomingBytes does not exceed userID's
// configured PhotoUserSettings.QuotaBytes (0 = unlimited), including in-flight
// uploads currently being finalized for userID.
func (s *Service) CheckQuota(ctx context.Context, userID core.ID, incomingBytes int64) error {
	settings, err := s.store.PhotoExtras().GetUserSettings(ctx, userID)
	if err != nil || settings.QuotaBytes <= 0 {
		return nil
	}
	stats, err := s.store.PhotoAssets().StorageStats(ctx, []core.ID{userID})
	if err != nil {
		return nil
	}
	s.quotaMu.Lock()
	inFlight := s.inFlightQuota[userID]
	s.quotaMu.Unlock()
	used := stats.PhotoBytes + stats.VideoBytes + inFlight
	if used+incomingBytes > settings.QuotaBytes {
		return fmt.Errorf("storage quota exceeded (%d + %d > %d bytes)", used, incomingBytes, settings.QuotaBytes)
	}
	return nil
}

// reserveQuota atomically checks and reserves incomingBytes for userID under a
// short critical section (R2-P2-02) so concurrent uploads cannot race past
// QuotaBytes without serializing hashing, ffmpeg, thumbnails or ONNX inference.
func (s *Service) reserveQuota(ctx context.Context, userID core.ID, incomingBytes int64) (func(), error) {
	if incomingBytes <= 0 {
		return func() {}, nil
	}
	s.quotaMu.Lock()
	settings, err := s.store.PhotoExtras().GetUserSettings(ctx, userID)
	if err == nil && settings.QuotaBytes > 0 {
		if stats, serr := s.store.PhotoAssets().StorageStats(ctx, []core.ID{userID}); serr == nil {
			used := stats.PhotoBytes + stats.VideoBytes + s.inFlightQuota[userID]
			if used+incomingBytes > settings.QuotaBytes {
				s.quotaMu.Unlock()
				return nil, fmt.Errorf("storage quota exceeded (%d + %d > %d bytes)", used, incomingBytes, settings.QuotaBytes)
			}
		}
	}
	if s.inFlightQuota == nil {
		s.inFlightQuota = make(map[core.ID]int64)
	}
	s.inFlightQuota[userID] += incomingBytes
	s.quotaMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.quotaMu.Lock()
			if s.inFlightQuota[userID] <= incomingBytes {
				delete(s.inFlightQuota, userID)
			} else {
				s.inFlightQuota[userID] -= incomingBytes
			}
			s.quotaMu.Unlock()
		})
	}, nil
}

// SaveUploadSession persists an active resumable upload session to both memory
// and the database so uploads survive server restarts.
func (s *Service) saveUploadSession(ctx context.Context, sess *uploadSession) {
	s.mu.Lock()
	s.uploads[sess.ID] = sess
	s.mu.Unlock()
	_ = s.store.PhotoExtras().PutUploadSession(ctx, &core.PhotoUploadSession{
		ID:                 sess.ID,
		UserID:             sess.UserID,
		LibraryID:          sess.LibraryID,
		TempPath:           sess.TempPath,
		Filename:           sess.Filename,
		ExpectedSHA256:     sess.ExpectedSHA256,
		DeviceID:           sess.DeviceID,
		DeviceAssetID:      sess.DeviceAssetID,
		TakenAt:            sess.TakenAt,
		LocalOffsetMinutes: sess.LocalOffsetMinutes,
		LivePhotoVideoID:   sess.LivePhotoVideoID,
		IsLivePhotoMotion:  sess.IsLivePhotoMotion,
		AlbumID:            sess.AlbumID,
		ExpectedLength:     sess.TotalLength,
		Offset:             sess.Offset,
		CreatedAt:          sess.CreatedAt,
	})
}

func (s *Service) loadUploadSession(ctx context.Context, uploadID string) (*uploadSession, bool) {
	s.mu.Lock()
	sess, ok := s.uploads[uploadID]
	s.mu.Unlock()
	if ok {
		return sess, true
	}
	dbSess, err := s.store.PhotoExtras().GetUploadSession(ctx, uploadID)
	if err != nil {
		return nil, false
	}
	sess = &uploadSession{
		ID:                 dbSess.ID,
		UserID:             dbSess.UserID,
		LibraryID:          dbSess.LibraryID,
		AlbumID:            dbSess.AlbumID,
		Filename:           dbSess.Filename,
		TempPath:           dbSess.TempPath,
		TotalLength:        dbSess.ExpectedLength,
		Offset:             dbSess.Offset,
		ExpectedSHA256:     dbSess.ExpectedSHA256,
		DeviceID:           dbSess.DeviceID,
		DeviceAssetID:      dbSess.DeviceAssetID,
		TakenAt:            dbSess.TakenAt,
		LocalOffsetMinutes: dbSess.LocalOffsetMinutes,
		LivePhotoVideoID:   dbSess.LivePhotoVideoID,
		IsLivePhotoMotion:  dbSess.IsLivePhotoMotion,
		CreatedAt:          dbSess.CreatedAt,
	}
	s.mu.Lock()
	s.uploads[uploadID] = sess
	s.mu.Unlock()
	return sess, true
}

func (s *Service) removeUploadSession(ctx context.Context, uploadID string) {
	s.mu.Lock()
	delete(s.uploads, uploadID)
	s.mu.Unlock()
	_ = s.store.PhotoExtras().DeleteUploadSession(ctx, uploadID)
}

var (
	_ = errors.Is
	_ = pluginv1.FaceVectorInput_builder{}
)

// ListAssetFiles inspects all derived and companion files on disk for itemID (G-15).
func (s *Service) ListAssetFiles(ctx context.Context, itemID core.ID) ([]core.PhotoAssetFile, error) {
	if _, err := s.store.PhotoAssets().Get(ctx, itemID); err != nil {
		return nil, err
	}
	var out []core.PhotoAssetFile
	addIfExists := func(kind, p string) {
		if p == "" {
			return
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			out = append(out, core.PhotoAssetFile{
				Kind:       kind,
				Filename:   filepath.Base(p),
				Path:       p,
				SizeBytes:  fi.Size(),
				ModifiedAt: fi.ModTime().UTC(),
			})
		}
	}
	addIfExists("thumb", s.tierPath(itemID, false, "thumb"))
	addIfExists("preview", s.tierPath(itemID, false, "preview"))
	addIfExists("fullsize", s.tierPath(itemID, false, "fullsize"))
	addIfExists("edited_thumb", s.tierPath(itemID, true, "thumb"))
	addIfExists("edited_preview", s.tierPath(itemID, true, "preview"))
	addIfExists("edited_fullsize", s.tierPath(itemID, true, "fullsize"))
	addIfExists("encoded_video", s.transcodedVideoPath(itemID))
	if it, err := s.store.Items().Get(ctx, itemID); err == nil && it.Path != "" && !strings.HasPrefix(it.Path, core.RemoteScheme) {
		addIfExists("sidecar", filepath.FromSlash(it.Path)+".xmp")
	}
	return out, nil
}

// DeleteAssetFile deletes one cached derived file (or XMP sidecar) for itemID (G-15).
func (s *Service) DeleteAssetFile(ctx context.Context, itemID core.ID, kind string) error {
	if _, err := s.store.PhotoAssets().Get(ctx, itemID); err != nil {
		return err
	}
	switch kind {
	case "thumb":
		return removeIgnoreNotExist(s.tierPath(itemID, false, "thumb"))
	case "preview":
		return removeIgnoreNotExist(s.tierPath(itemID, false, "preview"))
	case "fullsize":
		return removeIgnoreNotExist(s.tierPath(itemID, false, "fullsize"))
	case "edited_thumb":
		return removeIgnoreNotExist(s.tierPath(itemID, true, "thumb"))
	case "edited_preview":
		return removeIgnoreNotExist(s.tierPath(itemID, true, "preview"))
	case "edited_fullsize":
		return removeIgnoreNotExist(s.tierPath(itemID, true, "fullsize"))
	case "encoded_video":
		_ = os.RemoveAll(filepath.Join(s.cacheDir, "photos", itemID.String(), "hls"))
		return removeIgnoreNotExist(s.transcodedVideoPath(itemID))
	case "sidecar":
		it, err := s.store.Items().Get(ctx, itemID)
		if err != nil || it.Path == "" || strings.HasPrefix(it.Path, core.RemoteScheme) {
			return fmt.Errorf("%w: sidecar not available for remote asset", core.ErrInvalid)
		}
		return removeIgnoreNotExist(filepath.FromSlash(it.Path) + ".xmp")
	default:
		return fmt.Errorf("%w: unknown asset file kind %q", core.ErrInvalid, kind)
	}
}

func removeIgnoreNotExist(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func newConfigureVisionReq(cfg core.PhotoSystemConfig) *pluginv1.ConfigureVisionRequest {
	return pluginv1.ConfigureVisionRequest_builder{
		ClipModel:        new(cfg.MLClipModel),
		FaceModel:        new(cfg.MLFaceModel),
		OcrModel:         new(cfg.MLOcrModel),
		MinFaceScore:     new(cfg.MLMinFaceScore),
		OcrMaxResolution: new(int32(cfg.MLOcrMaxResolution)),
		ModelTtlSeconds:  new(int32(cfg.MLModelTTLSeconds)),
		PreferHardwareEp: new(cfg.MLPreferHardwareEP),
	}.Build()
}

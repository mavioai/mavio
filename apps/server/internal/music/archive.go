package music

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/metadata"
)

// JobArchive is the background job kind queued when archiving streaming tracks
// into a local or rclone-mounted Music library.
const JobArchive = "music.archive"

// ArchivePayload is the JSON payload persisted on a JobArchive job.
type ArchivePayload struct {
	ItemID        string `json:"item_id"`
	LibraryID     string `json:"library_id"`
	ArchiveKind   string `json:"archive_kind,omitempty"` // "track", "album", or "playlist"
	PluginID      string `json:"plugin_id"`
	ExternalIDKey string `json:"external_id_key"`
	ExternalID    string `json:"external_id"`
	Title         string `json:"title"`
	Artist        string `json:"artist"`
	Album         string `json:"album"`
	CoverURL      string `json:"cover_url,omitempty"`
	ISRC          string `json:"isrc,omitempty"`
	TrackNumber   int    `json:"track_number,omitempty"`
	Year          int    `json:"year,omitempty"`
	DurationMs    int64  `json:"duration_ms"`
}

// Archiver executes background JobArchive tasks with full P0 resource closure:
//   - Reuses completed audio from the server's stream LRU cache when present;
//   - Falls back to resolving & downloading the best lossless/high stream;
//   - Writes embedded tags via lofty WASM (metadata.WriteAudioTags);
//   - Organizes singles under "_Singles/" (never polluting Albums) and full
//     albums under "<Artist>/<Album>/" with Artist/Album parent items;
//   - Writes to both local folders and rclone remote paths via library.Storages;
//   - Writes synced .lrc lyrics sidecars when available;
//   - Attaches MediaSource, flips Virtual=false, invalidates Matcher, and
//     enqueues library.JobProbe for ffprobe & acoustic analysis.
type Archiver struct {
	Store         core.Store
	Storages      *library.Storages
	HTTPClient    *http.Client
	Matcher       *LibraryMatcher
	LookupCache   func(pluginID, extKey, extID string) (filePath, contentType string, ok bool)
	ResolveStream func(ctx context.Context, p ArchivePayload) (rawURL string, headers map[string]string, effectivePlugin string, err error)
	WithPluginCtx func(ctx context.Context, pluginID string) context.Context
	StreamHeaders func(ctx context.Context, rawURL string) map[string]string
	LookupLyrics  func(ctx context.Context, pluginID, extID, title, artist string) string
	WakeProbe     func()
}

// Run executes a single JobArchive background job.
func (a *Archiver) Run(ctx context.Context, job core.Job) error {
	if a.Store == nil {
		return fmt.Errorf("music archive: store unavailable")
	}
	var payload ArchivePayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("decode music archive payload: %w", err)
	}
	itemID, err := core.ParseID(payload.ItemID)
	if err != nil {
		return fmt.Errorf("parse archive item ID: %w", err)
	}
	it, err := a.Store.Items().Get(ctx, itemID)
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("load archive item: %w", err)
	}
	if !it.Virtual {
		if existing, merr := a.Store.MediaSources().ListForItem(ctx, it.ID); merr == nil && len(existing) > 0 {
			return nil
		}
	}
	lib, err := a.Store.Libraries().Get(ctx, it.LibraryID)
	if err != nil {
		return fmt.Errorf("load target music library: %w", err)
	}
	targetRoot := pickTargetLibraryPath(lib.Paths, a.Storages != nil)
	if targetRoot == "" {
		return fmt.Errorf("music archive: library %q has no writable path", lib.Name)
	}

	// 1. Obtain audio bytes: prefer reusing an already-cached lossless stream
	// file from the LRU cache before touching any upstream streaming plugin.
	audioBytes, contentType, sourceURL, err := a.acquireAudioBytes(ctx, payload)
	if err != nil {
		return err
	}
	if len(audioBytes) < 4096 {
		return fmt.Errorf("music archive: audio payload too small (%d bytes)", len(audioBytes))
	}
	ext, container := InferAudioExt(contentType, sourceURL)

	// 2. Embed normalized audio tags using the zero-CGO lofty WASM tagger.
	audioBytes = a.embedAudioTags(ctx, ext, audioBytes, payload)

	// 3. Choose storage layout: singles go to "_Singles/<Artist> - <Title><ext>"
	// so they never synthesize bogus 1-track albums; album archives go to
	// "<Artist>/<Album>/<Title><ext>".
	artistSeg := SanitizeSegment(FirstArtist(payload.Artist), "Unknown Artist")
	albumSeg := SanitizeSegment(payload.Album, "Singles")
	titleSeg := SanitizeSegment(payload.Title, itemID.String())
	isAlbumArchive := strings.EqualFold(payload.ArchiveKind, "album") && strings.TrimSpace(payload.Album) != ""

	var relDir, relFinal string
	if isAlbumArchive {
		relDir = path.Join(artistSeg, albumSeg)
		if payload.TrackNumber > 0 {
			relFinal = path.Join(relDir, fmt.Sprintf("%02d - %s%s", payload.TrackNumber, titleSeg, ext))
		} else {
			relFinal = path.Join(relDir, titleSeg+ext)
		}
	} else {
		relDir = "_Singles"
		relFinal = path.Join(relDir, fmt.Sprintf("%s - %s%s", artistSeg, titleSeg, ext))
	}

	// 4. Persist audio (and optional .lrc lyrics sidecar) to local or rclone storage.
	var lrcText string
	if a.LookupLyrics != nil {
		lrcText = strings.TrimSpace(a.LookupLyrics(ctx, payload.PluginID, payload.ExternalID, payload.Title, payload.Artist))
	}
	if err := a.writeToTarget(ctx, targetRoot, relDir, relFinal, audioBytes, lrcText); err != nil {
		return err
	}

	// 5. Link Album/Artist parent items for album archives so the archived album
	// appears immediately in My Library -> Albums & Artists.
	if isAlbumArchive {
		if albumID := a.ensureAlbumHierarchy(ctx, lib.ID, targetRoot, artistSeg, albumSeg, payload); !albumID.IsZero() {
			it.ParentID = albumID
		}
	}

	fullPath := joinTargetPath(targetRoot, relFinal)
	now := time.Now().UTC()
	src := core.MediaSource{
		ID:        core.NewID(),
		ItemID:    it.ID,
		Path:      fullPath,
		Container: container,
		Size:      int64(len(audioBytes)),
		Modified:  now,
		Duration:  time.Duration(payload.DurationMs) * time.Millisecond,
	}
	if err := a.Store.MediaSources().Replace(ctx, it.ID, []core.MediaSource{src}); err != nil {
		return fmt.Errorf("music archive: save media source: %w", err)
	}
	it.Path = fullPath
	it.Virtual = false
	if payload.ISRC != "" && it.ISRC == "" {
		it.ISRC = payload.ISRC
	}
	if err := a.Store.Items().Upsert(ctx, it); err != nil {
		return fmt.Errorf("music archive: mark item local: %w", err)
	}

	if a.Matcher != nil {
		a.Matcher.Invalidate()
	}

	// 6. Enqueue media.probe so ffprobe extracts exact streams/bit-depth/sample-rate
	// and downstream audio analysis computes LUFS & BPM.
	if probePayload, merr := json.Marshal(library.ProbePayload{ItemID: it.ID, LibraryID: lib.ID}); merr == nil {
		_, _ = a.Store.Jobs().Enqueue(ctx, &core.Job{
			ID:          core.NewID(),
			Kind:        library.JobProbe,
			UniqueKey:   library.JobProbe + ":" + it.ID.String(),
			Payload:     probePayload,
			State:       core.JobPending,
			MaxAttempts: 3,
			RunAt:       now,
			CreatedAt:   now,
		})
		if a.WakeProbe != nil {
			a.WakeProbe()
		}
	}

	slog.InfoContext(ctx, "archived online track to music library",
		"item", it.ID, "path", fullPath, "bytes", len(audioBytes), "has_lrc", lrcText != "")
	return nil
}

func (a *Archiver) acquireAudioBytes(ctx context.Context, p ArchivePayload) ([]byte, string, string, error) {
	if a.LookupCache != nil {
		if cachedPath, ct, ok := a.LookupCache(p.PluginID, p.ExternalIDKey, p.ExternalID); ok && cachedPath != "" {
			if data, err := os.ReadFile(cachedPath); err == nil && len(data) >= 4096 {
				slog.DebugContext(ctx, "music archive reusing cached stream", "path", cachedPath, "bytes", len(data))
				return data, ct, cachedPath, nil
			}
		}
	}
	if a.ResolveStream == nil {
		return nil, "", "", fmt.Errorf("music archive: stream resolver unavailable")
	}
	rawURL, hdrs, effPlugin, err := a.ResolveStream(ctx, p)
	if err != nil || rawURL == "" {
		return nil, "", "", fmt.Errorf("music archive: no playable stream found for %q - %q", p.Artist, p.Title)
	}
	reqCtx := ctx
	if a.WithPluginCtx != nil {
		reqCtx = a.WithPluginCtx(ctx, effPlugin)
	}
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", "", fmt.Errorf("music archive: build request: %w", err)
	}
	if a.StreamHeaders != nil {
		for k, v := range a.StreamHeaders(ctx, rawURL) {
			httpReq.Header.Set(k, v)
		}
	}
	for k, v := range hdrs {
		httpReq.Header.Set(k, v)
	}
	client := a.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, "", "", fmt.Errorf("music archive: fetch audio stream: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", fmt.Errorf("music archive: upstream returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return nil, "", "", fmt.Errorf("music archive: read stream body: %w", err)
	}
	return data, resp.Header.Get("Content-Type"), rawURL, nil
}

func (a *Archiver) embedAudioTags(ctx context.Context, ext string, data []byte, p ArchivePayload) []byte {
	patch := metadata.AudioTagPatch{}
	if t := strings.TrimSpace(p.Title); t != "" {
		patch.Title = &t
	}
	if ar := strings.TrimSpace(p.Artist); ar != "" {
		patch.Artist = &ar
		fa := FirstArtist(ar)
		patch.AlbumArtist = &fa
	}
	if al := strings.TrimSpace(p.Album); al != "" {
		patch.Album = &al
	}
	if isrc := strings.TrimSpace(p.ISRC); isrc != "" {
		patch.ISRC = &isrc
	}
	if p.TrackNumber > 0 {
		tn := uint32(p.TrackNumber)
		patch.TrackNumber = &tn
	}
	if p.Year > 0 {
		yr := uint32(p.Year)
		patch.Year = &yr
	}
	tagged, err := metadata.WriteAudioTags(ctx, "track"+ext, data, patch)
	if err != nil {
		slog.DebugContext(ctx, "music archive: tag write skipped", "ext", ext, "err", err)
		return data
	}
	return tagged
}

func (a *Archiver) writeToTarget(ctx context.Context, targetRoot, relDir, relFinal string, audioBytes []byte, lrcText string) error {
	// Prefer library.Storages so both local folders and rclone remote paths work uniformly.
	if a.Storages != nil {
		st, err := a.Storages.Open(ctx, targetRoot)
		if err != nil {
			return fmt.Errorf("music archive: open storage %q: %w", targetRoot, err)
		}
		defer st.Close()
		if err := st.MkdirAll(ctx, relDir); err != nil {
			return fmt.Errorf("music archive: mkdir %q: %w", relDir, err)
		}
		// Remove any existing file at relFinal before creating.
		_ = st.Remove(ctx, relFinal)
		w, err := st.Create(ctx, relFinal)
		if err != nil {
			return fmt.Errorf("music archive: create %q: %w", relFinal, err)
		}
		if _, werr := w.Write(audioBytes); werr != nil {
			_ = w.Close()
			_ = st.Remove(ctx, relFinal)
			return fmt.Errorf("music archive: write %q: %w", relFinal, werr)
		}
		if cerr := w.Close(); cerr != nil {
			_ = st.Remove(ctx, relFinal)
			return fmt.Errorf("music archive: close %q: %w", relFinal, cerr)
		}
		if lrcText != "" {
			lrcPath := strings.TrimSuffix(relFinal, path.Ext(relFinal)) + ".lrc"
			_ = st.WriteFile(ctx, lrcPath, []byte(lrcText))
		}
		return nil
	}

	// Direct local fallback via os.OpenRoot (used in tests without library.Storages).
	localRoot := filepath.FromSlash(targetRoot)
	root, err := os.OpenRoot(localRoot)
	if err != nil {
		return fmt.Errorf("music archive: open library root %q: %w", localRoot, err)
	}
	defer root.Close()
	osDir := filepath.FromSlash(relDir)
	if err := root.MkdirAll(osDir, 0o755); err != nil {
		return fmt.Errorf("music archive: create folder %q: %w", osDir, err)
	}
	osFinal := filepath.FromSlash(relFinal)
	osPart := osFinal + ".part"
	f, err := root.OpenFile(osPart, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("music archive: create file %q: %w", osPart, err)
	}
	_, werr := f.Write(audioBytes)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = root.Remove(osPart)
		if werr != nil {
			return fmt.Errorf("music archive: write audio: %w", werr)
		}
		return fmt.Errorf("music archive: close audio: %w", cerr)
	}
	if err := root.Rename(osPart, osFinal); err != nil {
		_ = root.Remove(osPart)
		return fmt.Errorf("music archive: finalize file: %w", err)
	}
	if lrcText != "" {
		osLrc := strings.TrimSuffix(osFinal, filepath.Ext(osFinal)) + ".lrc"
		if lf, lerr := root.OpenFile(osLrc, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); lerr == nil {
			_, _ = lf.Write([]byte(lrcText))
			_ = lf.Close()
		}
	}
	return nil
}

func (a *Archiver) ensureAlbumHierarchy(ctx context.Context, libID core.ID, targetRoot, artistSeg, albumSeg string, p ArchivePayload) core.ID {
	artistPath := joinTargetPath(targetRoot, artistSeg)
	albumPath := joinTargetPath(targetRoot, path.Join(artistSeg, albumSeg))

	var artistID core.ID
	if existing, err := a.Store.Items().GetByPath(ctx, libID, artistPath); err == nil {
		artistID = existing.ID
	} else {
		artistName := FirstArtist(p.Artist)
		if artistName == "" {
			artistName = artistSeg
		}
		artistID = core.NewID()
		_ = a.Store.Items().Upsert(ctx, core.Item{
			ID:        artistID,
			LibraryID: libID,
			Kind:      core.KindMusicArtist,
			Name:      artistName,
			Path:      artistPath,
			DateAdded: time.Now().UTC(),
		})
	}

	if existing, err := a.Store.Items().GetByPath(ctx, libID, albumPath); err == nil {
		return existing.ID
	}
	albumID := core.NewID()
	_ = a.Store.Items().Upsert(ctx, core.Item{
		ID:             albumID,
		LibraryID:      libID,
		ParentID:       artistID,
		Kind:           core.KindMusicAlbum,
		Name:           strings.TrimSpace(p.Album),
		AlbumArtists:   []string{FirstArtist(p.Artist)},
		ProductionYear: p.Year,
		Path:           albumPath,
		DateAdded:      time.Now().UTC(),
	})
	return albumID
}

func pickTargetLibraryPath(paths []string, allowRemote bool) string {
	// Prefer a local path first for lowest latency; fall back to rclone remote
	// when the library lives exclusively on cloud storage.
	for _, p := range paths {
		if p != "" && !core.IsRemotePath(p) {
			return p
		}
	}
	if allowRemote {
		for _, p := range paths {
			if p != "" {
				return p
			}
		}
	}
	return ""
}

func joinTargetPath(root, rel string) string {
	root = strings.TrimRight(root, "/")
	rel = strings.TrimLeft(rel, "/")
	if root == "" {
		return rel
	}
	return root + "/" + rel
}

// SanitizeSegment cleans a single directory or file name component.
func SanitizeSegment(s, fallback string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\x00':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(strings.TrimSpace(b.String()), ".")
	if out == "" {
		return fallback
	}
	if len(out) > 120 {
		out = strings.TrimSpace(out[:120])
	}
	return out
}

// InferAudioExt maps an HTTP Content-Type or URL path to (fileExt, container).
func InferAudioExt(contentType, rawURL string) (string, string) {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	switch {
	case strings.Contains(ct, "flac"):
		return ".flac", "flac"
	case strings.Contains(ct, "mp4"), strings.Contains(ct, "m4a"), strings.Contains(ct, "aac"):
		return ".m4a", "m4a"
	case strings.Contains(ct, "ogg"), strings.Contains(ct, "opus"):
		return ".ogg", "ogg"
	case strings.Contains(ct, "wav"):
		return ".wav", "wav"
	case strings.Contains(ct, "mpeg"), strings.Contains(ct, "mp3"):
		return ".mp3", "mp3"
	}
	if u, err := url.Parse(rawURL); err == nil {
		switch strings.ToLower(filepath.Ext(u.Path)) {
		case ".flac":
			return ".flac", "flac"
		case ".m4a", ".mp4", ".aac":
			return ".m4a", "m4a"
		case ".ogg", ".opus":
			return ".ogg", "ogg"
		case ".wav":
			return ".wav", "wav"
		case ".mp3":
			return ".mp3", "mp3"
		}
	}
	return ".mp3", "mp3"
}

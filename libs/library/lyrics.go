package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

// MaxLyricsSize bounds downloaded lyrics.
const MaxLyricsSize = 1 << 20

// LyricsProvider finds lyrics of tracks in an external source, such as a
// lyrics provider plugin.
type LyricsProvider interface {
	Name() string
	SearchLyrics(ctx context.Context, q LyricsQuery) ([]RemoteLyrics, error)
	// DownloadLyrics returns lyrics SearchLyrics found: LRC when synced,
	// else plain text.
	DownloadLyrics(ctx context.Context, id string) (content string, synced bool, err error)
}

// LyricsQuery describes the track lyrics are searched for.
type LyricsQuery struct {
	Name        string
	Artists     []string
	Album       string
	Duration    time.Duration
	ExternalIDs map[core.Provider]string
}

// RemoteLyrics are lyrics a provider has.
type RemoteLyrics struct {
	// Provider names the provider; ID is its ID of the lyrics.
	Provider, ID string
	Name         string
	Artists      []string
	Album        string
	Duration     time.Duration
	Synced       bool
	Score        float64
}

// Lyrics finds lyrics of tracks through the lyrics providers and saves
// them beside the tracks.
type Lyrics struct {
	Store core.Store
	// Source gives the providers, in order.
	Source func() []LyricsProvider
	// Storages opens the storage of library paths; nil opens local
	// folders only.
	Storages *Storages
	Logger   *slog.Logger
}

// providers returns the lyrics providers a library uses, in its order.
func (l *Lyrics) providers(lib core.Library) []LyricsProvider {
	if l.Source == nil {
		return nil
	}
	return ordered(l.Source(), lib.Providers.Lyrics)
}

func (l *Lyrics) logger() *slog.Logger {
	if l.Logger != nil {
		return l.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// track returns a track.
func (l *Lyrics) track(ctx context.Context, itemID core.ID) (core.Item, error) {
	it, err := l.Store.Items().Get(ctx, itemID)
	if err != nil {
		return it, err
	}
	if it.Kind != core.KindTrack {
		return it, fmt.Errorf("%w: only tracks have lyrics", core.ErrInvalid)
	}
	return it, nil
}

// Search asks the library's lyrics providers for lyrics of a track, in
// their order, each provider's best first. A provider failing leaves the
// others' results.
func (l *Lyrics) Search(ctx context.Context, lib core.Library, itemID core.ID) ([]RemoteLyrics, error) {
	it, err := l.track(ctx, itemID)
	if err != nil {
		return nil, err
	}
	q := LyricsQuery{Name: it.Name, Artists: it.Artists, Album: it.Album, Duration: it.Runtime, ExternalIDs: it.ExternalIDs}
	if q.Duration == 0 {
		if sources, err := l.Store.MediaSources().ListForItem(ctx, it.ID); err == nil && len(sources) > 0 {
			q.Duration = sources[0].Duration
		}
	}
	var out []RemoteLyrics
	for _, p := range l.providers(lib) {
		found, err := p.SearchLyrics(ctx, q)
		if err != nil {
			l.logger().WarnContext(ctx, "lyrics search failed", "provider", p.Name(), "item", it.ID, "err", err)
			continue
		}
		for _, f := range found {
			f.Provider = p.Name()
			out = append(out, f)
		}
	}
	return out, nil
}

// Download saves a provider's lyrics beside a track, as "<track>.lrc"
// when synced and "<track>.txt" otherwise, replacing the track's other
// lyric files.
func (l *Lyrics) Download(ctx context.Context, lib core.Library, itemID core.ID, provider, id string) error {
	providers := l.providers(lib)
	i := slices.IndexFunc(providers, func(p LyricsProvider) bool { return p.Name() == provider })
	if i < 0 {
		return fmt.Errorf("lyrics provider %s: %w", provider, core.ErrNotFound)
	}
	it, err := l.track(ctx, itemID)
	if err != nil {
		return err
	}
	return l.save(ctx, lib, it, providers[i], id)
}

// Preview downloads a provider's lyrics of a track, as Download would
// save them, without saving them.
func (l *Lyrics) Preview(ctx context.Context, lib core.Library, itemID core.ID, provider, id string) (*metadata.Lyrics, error) {
	providers := l.providers(lib)
	i := slices.IndexFunc(providers, func(p LyricsProvider) bool { return p.Name() == provider })
	if i < 0 {
		return nil, fmt.Errorf("lyrics provider %s: %w", provider, core.ErrNotFound)
	}
	if _, err := l.track(ctx, itemID); err != nil {
		return nil, err
	}
	_, _, parsed, err := download(ctx, providers[i], id)
	return parsed, err
}

// download downloads a provider's lyrics and parses them, returning the
// extension of their file.
func download(ctx context.Context, p LyricsProvider, id string) (string, string, *metadata.Lyrics, error) {
	content, synced, err := p.DownloadLyrics(ctx, id)
	if err != nil {
		return "", "", nil, fmt.Errorf("download lyrics: %w", err)
	}
	ext := ".txt"
	if synced {
		trimmed := strings.TrimSpace(content)
		if strings.HasPrefix(trimmed, "<") && strings.Contains(trimmed, "<tt") {
			ext = ".ttml"
		} else {
			ext = ".lrc"
		}
	}
	if len(content) > MaxLyricsSize {
		return "", "", nil, fmt.Errorf("download lyrics: %d bytes; at most %d", len(content), MaxLyricsSize)
	}
	parsed, ok := metadata.ParseLyrics("lyrics"+ext, content)
	if !ok || synced && !parsed.Metadata.Synced || !slices.ContainsFunc(parsed.Lines, func(line metadata.LyricLine) bool { return line.Text != "" }) {
		return "", "", nil, errors.New("download lyrics: no lyrics in what the provider gave")
	}
	return content, ext, parsed, nil
}

// LyricStem returns the relative sidecar lyric path stem (without extension)
// for a media file path relative to its library root. For CUE virtual tracks
// ("Album/CDImage.flac#track=02"), it returns a per-track stem
// ("Album/CDImage.track02") so individual tracks never collide on one .lrc file.
func LyricStem(rel string) string {
	if base, trackSuffix, ok := strings.Cut(rel, "#track="); ok {
		cleanBase := strings.TrimSuffix(base, path.Ext(base))
		if trackSuffix != "" {
			return cleanBase + ".track" + trackSuffix
		}
		return cleanBase
	}
	return strings.TrimSuffix(rel, path.Ext(rel))
}

// save downloads a provider's lyrics and saves them beside a track.
func (l *Lyrics) save(ctx context.Context, lib core.Library, it core.Item, p LyricsProvider, id string) error {
	content, ext, _, err := download(ctx, p, id)
	if err != nil {
		return err
	}
	root, rel, ok := libraryRoot(lib, it.Path)
	if !ok {
		return fmt.Errorf("%w: %s is outside the library's folders", core.ErrInvalid, it.Path)
	}
	stem := LyricStem(rel)
	if l.Storages == nil {
		osRoot, err := os.OpenRoot(filepath.FromSlash(root))
		if err != nil {
			return err
		}
		defer osRoot.Close()
		if err := writeAtomicInRoot(osRoot, stem+ext, []byte(content)); err != nil {
			return fmt.Errorf("save lyrics: %w", err)
		}
		for _, other := range metadata.LyricExtensions {
			if other != ext {
				if err := osRoot.Remove(filepath.FromSlash(stem + other)); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return fmt.Errorf("remove old lyrics: %w", err)
				}
			}
		}
		return nil
	}
	st, err := l.Storages.Open(ctx, root)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.WriteFile(ctx, stem+ext, []byte(content)); err != nil {
		return fmt.Errorf("save lyrics: %w", err)
	}
	for _, other := range metadata.LyricExtensions {
		if other != ext {
			if err := st.Remove(ctx, stem+other); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("remove old lyrics: %w", err)
			}
		}
	}
	return nil
}

// Fetch saves the first lyrics the library's providers find that download
// beside a track without lyric files; a track with any is left alone.
func (l *Lyrics) Fetch(ctx context.Context, lib core.Library, it core.Item) error {
	if l.hasLyrics(ctx, lib, it.Path) {
		return nil
	}
	found, err := l.Search(ctx, lib, it.ID)
	if err != nil {
		return err
	}
	providers := l.providers(lib)
	for _, f := range found {
		i := slices.IndexFunc(providers, func(p LyricsProvider) bool { return p.Name() == f.Provider })
		if i < 0 {
			continue
		}
		if err := l.save(ctx, lib, it, providers[i], f.ID); err != nil {
			l.logger().WarnContext(ctx, "lyrics download failed", "provider", f.Provider, "item", it.ID, "err", err)
			continue
		}
		return nil
	}
	return nil
}

// hasLyrics reports whether a lyric file lies beside a media file; when it
// cannot tell, it says there is one.
func (l *Lyrics) hasLyrics(ctx context.Context, lib core.Library, media string) bool {
	root, rel, ok := libraryRoot(lib, media)
	if !ok {
		return true
	}
	stemRel := LyricStem(rel)
	dirRel := path.Dir(stemRel)
	stemBase := path.Base(stemRel)
	if l.Storages == nil {
		osRoot, err := os.OpenRoot(filepath.FromSlash(root))
		if err != nil {
			return true
		}
		defer osRoot.Close()
		des, err := fs.ReadDir(osRoot.FS(), dirRel)
		if err != nil {
			return true
		}
		for _, de := range des {
			for _, ext := range metadata.LyricExtensions {
				if strings.EqualFold(de.Name(), stemBase+ext) {
					return true
				}
			}
		}
		return false
	}
	// The folder is listed once rather than each lyric file stat'ed: on
	// cloud drives each stat lists the folder.
	st, err := l.Storages.Open(core.WithReadIntent(ctx, core.ReadIntent{Kind: core.ReadBackground}), root)
	if err != nil {
		return true
	}
	defer st.Close()
	des, err := st.ReadDir(ctx, dirRel)
	if err != nil {
		return true
	}
	for _, de := range des {
		for _, ext := range metadata.LyricExtensions {
			if strings.EqualFold(de.Name(), stemBase+ext) {
				return true
			}
		}
	}
	return false
}

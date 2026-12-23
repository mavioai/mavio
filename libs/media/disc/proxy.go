package disc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// OpenFunc opens the underlying .iso file for reading.
type OpenFunc func(ctx context.Context) (core.File, error)

// Resolver parses and caches disc image layouts and serves resolved titles
// over a loopback HTTP proxy so ffprobe, ffmpeg and direct play can read them
// as standard seekable .m2ts / .vob streams.
type Resolver struct {
	cacheDir string

	mu        sync.Mutex
	layouts   map[string]*Layout
	fileInfos map[string]cachedInfo
	tokens    map[string]*proxyEntry

	srv     *http.Server
	baseURL string
}

type cachedInfo struct {
	info fs.FileInfo
	at   time.Time
}

type proxyEntry struct {
	open     OpenFunc
	info     fs.FileInfo
	infoName string
	intent   core.ReadIntent
	extents  []Extent
	name     string
	modTime  time.Time
	used     time.Time
}

const (
	proxyTokenTTL = 6 * time.Hour
	fileInfoTTL   = 5 * time.Minute
)

// NewResolver starts a loopback HTTP proxy for virtual disc streams and loads
// layout cache entries from cacheDir when non-empty.
func NewResolver(cacheDir string) (*Resolver, error) {
	r := &Resolver{
		cacheDir:  cacheDir,
		layouts:   map[string]*Layout{},
		fileInfos: map[string]cachedInfo{},
		tokens:    map[string]*proxyEntry{},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("disc proxy listen: %w", err)
	}
	r.baseURL = "http://" + ln.Addr().String()
	r.srv = &http.Server{
		Handler:           http.HandlerFunc(r.serveHTTP),
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() { _ = r.srv.Serve(ln) }()
	return r, nil
}

// Close stops the loopback HTTP proxy.
func (r *Resolver) Close() error {
	if r == nil || r.srv == nil {
		return nil
	}
	return r.srv.Close()
}

// Layout returns the cached or freshly parsed Layout of the .iso at path.
func (r *Resolver) Layout(ctx context.Context, isoPath string, open OpenFunc) (*Layout, error) {
	layout, _, err := r.layoutAndInfo(ctx, isoPath, open, false)
	return layout, err
}

func (r *Resolver) layoutAndInfo(ctx context.Context, isoPath string, open OpenFunc, allowCachedInfo bool) (*Layout, fs.FileInfo, error) {
	isoPath, _ = SplitPath(isoPath)
	if allowCachedInfo {
		now := time.Now()
		r.mu.Lock()
		cached := r.layouts[isoPath]
		ci, hasInfo := r.fileInfos[isoPath]
		r.mu.Unlock()
		if cached != nil && hasInfo && now.Sub(ci.at) < fileInfoTTL {
			return cached, ci.info, nil
		}
	}
	f, err := open(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	size, modUnix := info.Size(), info.ModTime().Unix()

	// Check in-memory cache.
	r.mu.Lock()
	r.fileInfos[isoPath] = cachedInfo{info: info, at: time.Now()}
	cached := r.layouts[isoPath]
	r.mu.Unlock()
	if cached != nil && cached.Size == size && cached.ModUnix == modUnix {
		return cached, info, nil
	}

	// Check on-disk cache.
	if cached := r.loadDiskCache(isoPath, size, modUnix); cached != nil {
		r.mu.Lock()
		r.layouts[isoPath] = cached
		r.mu.Unlock()
		return cached, info, nil
	}

	ra, ok := f.(io.ReaderAt)
	if !ok {
		ra = &seekerReaderAt{rs: f}
	}
	layout, err := Parse(ra, size, info.ModTime())
	if err != nil {
		return nil, nil, err
	}
	r.mu.Lock()
	r.layouts[isoPath] = layout
	r.mu.Unlock()
	r.saveDiskCache(isoPath, layout)
	return layout, info, nil
}

// CachedLayout returns the layout of isoPath from the in-memory cache without
// opening the file, or nil if not cached.
func (r *Resolver) CachedLayout(p string) *Layout {
	if r == nil {
		return nil
	}
	isoPath, _ := SplitPath(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.layouts[isoPath]
}

// OpenTitle opens the resolved title inside p (which may include "#title=...")
// as a seekable virtual core.File whose Name ends with .m2ts or .vob.
func (r *Resolver) OpenTitle(ctx context.Context, p string, open OpenFunc) (core.File, *Title, error) {
	isoPath, titleID := SplitPath(p)
	layout, info, err := r.layoutAndInfo(ctx, isoPath, open, true)
	if err != nil {
		return nil, nil, err
	}
	title := layout.TitleByID(titleID)
	if title == nil {
		return nil, nil, fmt.Errorf("%w: title %q not found in %s", core.ErrNotFound, titleID, isoPath)
	}
	openCtx := ctx
	if info != nil {
		openCtx = core.WithFileInfo(openCtx, path.Base(isoPath), info)
	}
	f, err := open(openCtx)
	if err != nil {
		return nil, nil, err
	}
	if info == nil {
		info, err = f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, nil, err
		}
	}
	ra, ok := f.(io.ReaderAt)
	if !ok {
		ra = &seekerReaderAt{rs: f}
	}
	vname := strings.TrimSuffix(info.Name(), filepath.Ext(info.Name())) + "." + title.Container
	return NewExtentReader(ra, f, title.Extents, vname, info.ModTime()).WithReadSeeker(f), title, nil
}

// MediaURL registers a proxy token for the resolved title of p and returns a
// loopback HTTP URL ending in .m2ts or .vob for ffprobe / ffmpeg.
func (r *Resolver) MediaURL(ctx context.Context, p string, open OpenFunc) (string, *Title, error) {
	isoPath, titleID := SplitPath(p)
	layout, info, err := r.layoutAndInfo(ctx, isoPath, open, true)
	if err != nil {
		return "", nil, err
	}
	title := layout.TitleByID(titleID)
	if title == nil {
		return "", nil, fmt.Errorf("%w: title %q not found in %s", core.ErrNotFound, titleID, isoPath)
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	name := "title." + title.Container

	now := time.Now()
	r.mu.Lock()
	for k, e := range r.tokens {
		if now.Sub(e.used) > proxyTokenTTL {
			delete(r.tokens, k)
		}
	}
	r.tokens[token] = &proxyEntry{
		open:     open,
		info:     info,
		infoName: path.Base(isoPath),
		intent:   core.ReadIntentOf(ctx),
		extents:  title.Extents,
		name:     name,
		modTime:  time.Unix(layout.ModUnix, 0),
		used:     now,
	}
	r.mu.Unlock()
	return r.baseURL + "/" + token + "/" + name, title, nil
}

func (r *Resolver) serveHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	token, _, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/"), "/")
	now := time.Now()
	r.mu.Lock()
	entry, ok := r.tokens[token]
	if ok {
		entry.used = now
	}
	r.mu.Unlock()
	if !ok {
		http.NotFound(w, req)
		return
	}
	openCtx := req.Context()
	if entry.info != nil {
		openCtx = core.WithFileInfo(openCtx, entry.infoName, entry.info)
	}
	if entry.intent.Kind != 0 {
		openCtx = core.WithReadIntent(openCtx, entry.intent)
	}
	f, err := entry.open(openCtx)
	if err != nil {
		if req.Context().Err() == nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
		}
		return
	}
	defer func() { _ = f.Close() }()
	ra, ok := f.(io.ReaderAt)
	if !ok {
		ra = &seekerReaderAt{rs: f}
	}
	rd := NewExtentReader(ra, nil, entry.extents, entry.name, entry.modTime).WithReadSeeker(f)
	if strings.HasSuffix(entry.name, ".m2ts") {
		w.Header().Set("Content-Type", "video/mp2t")
	} else {
		w.Header().Set("Content-Type", "video/mpeg")
	}
	http.ServeContent(w, req, entry.name, entry.modTime, rd)
}

func (r *Resolver) cacheFile(isoPath string) string {
	if r.cacheDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(isoPath))
	return filepath.Join(r.cacheDir, hex.EncodeToString(sum[:16])+".json")
}

func (r *Resolver) loadDiskCache(isoPath string, size, modUnix int64) *Layout {
	p := r.cacheFile(isoPath)
	if p == "" {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var l Layout
	if json.Unmarshal(data, &l) != nil || l.Size != size || l.ModUnix != modUnix || len(l.Titles) == 0 {
		return nil
	}
	return &l
}

func (r *Resolver) saveDiskCache(isoPath string, l *Layout) {
	p := r.cacheFile(isoPath)
	if p == "" {
		return
	}
	_ = os.MkdirAll(r.cacheDir, 0o755)
	if data, err := json.Marshal(l); err == nil {
		_ = os.WriteFile(p, data, 0o644)
	}
}

// seekerReaderAt adapts an io.ReadSeeker into a mutex-protected io.ReaderAt
// when the underlying core.File does not directly implement io.ReaderAt.
type seekerReaderAt struct {
	mu sync.Mutex
	rs io.ReadSeeker
}

func (s *seekerReaderAt) ReadAt(p []byte, off int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.rs.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(s.rs, p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return n, io.EOF
	}
	return n, err
}

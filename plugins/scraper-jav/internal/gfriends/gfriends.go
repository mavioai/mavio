// Package gfriends reads the index of Gfriends, the gallery of actresses'
// headshots: Filetree.json, the snapshot of its file tree, maps each name
// to the files of the source directories holding the actress's pictures.
package gfriends

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Raw is the root of the gallery's files.
const Raw = "https://raw.githubusercontent.com/gfriends/gfriends/master/"

const (
	// indexURL is the index's address.
	indexURL = Raw + "Filetree.json"
	// maxIndex bounds the index, about 6.5 MB.
	maxIndex = 32 << 20
	// maxAge is how long the index is kept: the gallery grows daily.
	maxAge = 24 * time.Hour
	// retry is how long a failed download is not tried again.
	retry = time.Hour
	// fileName is the index's file in the plugin's state.
	fileName = "gfriends-filetree.json"
	// order ranks the source directories by the first character of their
	// names: hand uploads first, then studios' and agencies' own pictures,
	// then the large databases; unknown ones last.
	order = "0123456789abcdefghijklmnopqrstuvwxyz"
)

// file is a picture: its source directory and its file name.
type file struct{ dir, name string }

func rank(f file) int {
	if f.dir == "" {
		return len(order)
	}
	if i := strings.IndexByte(order, strings.ToLower(f.dir[:1])[0]); i >= 0 {
		return i
	}
	return len(order)
}

// URL returns the picture's address.
func (f file) URL() string {
	return Raw + "Content/" + url.PathEscape(f.dir) + "/" + url.PathEscape(f.name)
}

// Index is the gallery's index, downloaded once a day into a folder.
type Index struct {
	log  *slog.Logger
	dir  string
	now  func() time.Time
	http func() *http.Client

	mu      sync.Mutex
	names   map[string][]file
	loaded  time.Time
	tried   time.Time
	loading bool
}

// New returns the index kept in dir, downloaded with the client hc gives;
// with an empty dir it is never downloaded and finds nothing.
func New(log *slog.Logger, dir string, now func() time.Time, hc func() *http.Client) *Index {
	return &Index{log: log, dir: dir, now: now, http: hc}
}

// Headshot returns the address of the picture to try first for the first of
// names the gallery has; "" when it has none. It never waits for the
// index: a missing or old one is downloaded in the background.
func (x *Index) Headshot(names ...string) string {
	if x.dir == "" {
		return ""
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.names == nil && x.loaded.IsZero() {
		x.loaded = x.now()
		if err := x.read(); err != nil && !errors.Is(err, os.ErrNotExist) {
			x.log.Warn("read the Gfriends index", "err", err)
		}
	}
	if stale := x.now().Sub(x.loaded) > maxAge; (stale || x.names == nil) && !x.loading && x.now().Sub(x.tried) > retry {
		x.loading, x.tried = true, x.now()
		go x.download()
	}
	var found []file
	for _, n := range names {
		found = append(found, x.names[normalize(n)]...)
	}
	if len(found) == 0 {
		return ""
	}
	return slices.MinFunc(found, func(a, b file) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.dir, b.dir), cmp.Compare(a.name, b.name))
	}).URL()
}

// read loads the kept index; x.mu is held.
func (x *Index) read() error {
	path := filepath.Join(x.dir, fileName)
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	names, err := parse(data)
	if err != nil {
		return err
	}
	x.names, x.loaded = names, info.ModTime()
	return nil
}

func (x *Index) download() {
	err := x.fetch(context.Background())
	x.mu.Lock()
	defer x.mu.Unlock()
	x.loading = false
	if err != nil {
		x.log.Warn("download the Gfriends index", "err", err)
	}
}

// fetch downloads the index, keeping it only when it parses.
func (x *Index) fetch(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, indexURL, nil)
	if err != nil {
		return err
	}
	resp, err := x.http().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("gfriends: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIndex+1))
	if err != nil {
		return err
	}
	if len(data) > maxIndex {
		return errors.New("gfriends: the index is too large")
	}
	names, err := parse(data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(x.dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(x.dir, fileName+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(x.dir, fileName)); err != nil {
		return err
	}
	x.mu.Lock()
	x.names, x.loaded = names, x.now()
	x.mu.Unlock()
	return nil
}

// parse reads Filetree.json: {"Content": {dir: {"name.jpg": "file.jpg?t=…"}}}.
func parse(data []byte) (map[string][]file, error) {
	var tree struct {
		Content map[string]map[string]string `json:"Content"`
	}
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil, fmt.Errorf("gfriends: %w", err)
	}
	if tree.Content == nil {
		return nil, errors.New("gfriends: no content in the index")
	}
	names := map[string][]file{}
	for dir, files := range tree.Content {
		for shown, stored := range files {
			if i := strings.LastIndexByte(shown, '.'); i > 0 {
				shown = shown[:i]
			}
			stored, _, _ = strings.Cut(stored, "?")
			key := normalize(shown)
			names[key] = append(names[key], file{dir: dir, name: stored})
		}
	}
	return names, nil
}

// normalize collapses white space and lowers the case.
func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// Package access paces and pauses the requests to the sites (docs/jav.md
// §8.2): an interval between two requests to a site, an exponential
// cooldown when a site blocks the address (15 minutes, doubling, at most
// 6 hours, or the time the site gives), and on disk, under the plugin's
// data folder, the cooldowns, the sites' answers for 7 days and their
// saying they have nothing for 7 days.
package access

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// The cooldown's bounds.
const (
	FirstCooldown = 15 * time.Minute
	MaxCooldown   = 6 * time.Hour
)

// Keep is how long answers and misses are remembered.
const Keep = 7 * 24 * time.Hour

// Gate implements source.Gate.
type Gate struct {
	log *slog.Logger
	// dir holds cooldowns.json; empty keeps the state in memory only.
	dir string
	now func() time.Time

	mu    sync.Mutex
	sites map[string]*site
}

type site struct {
	// next is when the site may be asked again, the interval kept.
	next time.Time
	// Until is when its cooldown ends; Streak the cooldowns in a row.
	Until  time.Time `json:"until"`
	Streak int       `json:"streak"`
	Reason string    `json:"reason"`
}

// New returns a gate keeping its state in dir, in memory when dir is
// empty.
func New(log *slog.Logger, dir string, now func() time.Time) *Gate {
	g := &Gate{log: log, dir: dir, now: now, sites: map[string]*site{}}
	if dir != "" {
		if b, err := os.ReadFile(filepath.Join(dir, "cooldowns.json")); err == nil {
			if err := json.Unmarshal(b, &g.sites); err != nil {
				log.Warn("read cooldowns", "err", err)
			}
		}
	}
	return g
}

func (g *Gate) site(name string) *site {
	s := g.sites[name]
	if s == nil {
		s = &site{}
		g.sites[name] = s
	}
	return s
}

// Wait implements source.Gate.
func (g *Gate) Wait(ctx context.Context, c source.Config) error {
	interval := c.Interval
	if interval == 0 {
		interval = source.DefaultInterval
	}
	g.mu.Lock()
	s := g.site(c.Name)
	now := g.now()
	if now.Before(s.Until) {
		until, reason := s.Until, s.Reason
		g.mu.Unlock()
		return &source.Failure{Reason: source.Reason(reason), Message: fmt.Sprintf("%s cooling down until %s", c.Label, until.Format(time.RFC3339)), Until: until}
	}
	wait := s.next.Sub(now)
	s.next = now.Add(max(wait, 0) + interval)
	g.mu.Unlock()
	if wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Failed implements source.Gate: a failure blocking the site starts a
// cooldown, doubling the last one.
func (g *Gate) Failed(c source.Config, f *source.Failure) {
	if !f.Reason.Blocks() {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.site(c.Name)
	now := g.now()
	if now.Before(s.Until) {
		return
	}
	until := f.Until
	if until.IsZero() || !until.After(now) {
		until = now.Add(min(FirstCooldown<<min(s.Streak, 10), MaxCooldown))
	}
	s.Until, s.Reason = until, string(f.Reason)
	s.Streak++
	g.log.Warn("site cooling down", "site", c.Name, "reason", f.Reason, "until", until)
	g.save()
}

// Succeeded implements source.Gate: an answer ends the doubling.
func (g *Gate) Succeeded(c source.Config) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := g.site(c.Name); s.Streak > 0 {
		s.Streak, s.Reason = 0, ""
		g.save()
	}
}

// save writes the cooldowns; g.mu is held.
func (g *Gate) save() {
	if g.dir == "" {
		return
	}
	b, err := json.Marshal(g.sites)
	if err == nil {
		err = writeFile(filepath.Join(g.dir, "cooldowns.json"), b)
	}
	if err != nil {
		g.log.Warn("save cooldowns", "err", err)
	}
}

// Cache remembers the sites' answers and misses on disk.
type Cache struct {
	dir string
	now func() time.Time
}

// NewCache returns a cache under dir; with dir empty it remembers nothing.
func NewCache(dir string, now func() time.Time) *Cache { return &Cache{dir: dir, now: now} }

type entry struct {
	At      time.Time       `json:"at"`
	Missing bool            `json:"missing,omitempty"`
	Records []source.Record `json:"records,omitempty"`
}

func (c *Cache) path(site, key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, "cache", site, hex.EncodeToString(sum[:8])+".json")
}

// Get returns the site's answer for the code key remembered in the last 7
// days: its records, or missing when it said it has none.
func (c *Cache) Get(site, key string) (records []source.Record, missing, ok bool) {
	if c.dir == "" {
		return nil, false, false
	}
	b, err := os.ReadFile(c.path(site, key))
	if err != nil {
		return nil, false, false
	}
	var e entry
	if json.Unmarshal(b, &e) != nil || c.now().Sub(e.At) > Keep {
		return nil, false, false
	}
	return e.Records, e.Missing, true
}

// Put remembers the site's records of the code key, or that it has none
// when records is nil.
func (c *Cache) Put(site, key string, records []source.Record) error {
	if c.dir == "" {
		return nil
	}
	b, err := json.Marshal(entry{At: c.now(), Missing: records == nil, Records: records})
	if err != nil {
		return err
	}
	return writeFile(c.path(site, key), b)
}

// writeFile writes a file whole, through a temporary file.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

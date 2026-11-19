package access

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

func TestCooldown(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	dir := t.TempDir()
	g := New(slog.Default(), dir, clock)
	c := source.Config{Name: "javdb", Label: "JavDB", Interval: time.Nanosecond}
	ctx := context.Background()
	if err := g.Wait(ctx, c); err != nil {
		t.Fatalf("Wait: got = %v, want = nil", err)
	}
	g.Failed(c, &source.Failure{Reason: source.ReasonNotFound})
	if err := g.Wait(ctx, c); err != nil {
		t.Fatalf("Wait after not found: got = %v, want = nil", err)
	}
	for i, want := range []time.Duration{FirstCooldown, 2 * FirstCooldown, 4 * FirstCooldown} {
		g.Failed(c, &source.Failure{Reason: source.ReasonChallenge})
		var f *source.Failure
		if err := g.Wait(ctx, c); !errors.As(err, &f) || f.Reason != source.ReasonChallenge {
			t.Fatalf("Wait %d: got = %v, want = a challenge cooldown", i, err)
		}
		if got := f.Until.Sub(now); got != want {
			t.Errorf("cooldown %d: got = %v, want = %v", i, got, want)
		}
		now = f.Until
	}
	// The state survives a restart; an answer ends the doubling.
	g.Failed(c, &source.Failure{Reason: source.ReasonRateLimited, Until: now.Add(time.Minute)})
	g = New(slog.Default(), dir, clock)
	if err := g.Wait(ctx, c); err == nil {
		t.Fatalf("Wait after restart: got = nil, want = a cooldown")
	}
	now = now.Add(time.Minute)
	g.Succeeded(c)
	g.Failed(c, &source.Failure{Reason: source.ReasonIPBanned})
	var f *source.Failure
	if err := g.Wait(ctx, c); !errors.As(err, &f) || f.Until.Sub(now) != FirstCooldown {
		t.Errorf("cooldown after an answer: got = %v, want = %v", err, FirstCooldown)
	}
	for i := 0; i < 8; i++ {
		now = f.Until
		g.Failed(c, &source.Failure{Reason: source.ReasonIPBanned})
		_ = g.Wait(ctx, c)
		g.mu.Lock()
		f = &source.Failure{Until: g.sites["javdb"].Until}
		g.mu.Unlock()
	}
	if got := f.Until.Sub(now); got != MaxCooldown {
		t.Errorf("longest cooldown: got = %v, want = %v", got, MaxCooldown)
	}
}

func TestCache(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	c := NewCache(t.TempDir(), func() time.Time { return now })
	if err := c.Put("dmm", "SSIS-001", []source.Record{{Source: "dmm", Code: "SSIS-001", Title: "t"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.Put("javbus", "SSIS-001", nil); err != nil {
		t.Fatal(err)
	}
	if recs, missing, ok := c.Get("dmm", "SSIS-001"); !ok || missing || len(recs) != 1 || recs[0].Title != "t" {
		t.Errorf("Get dmm: got = %v %v %v, want = one record", recs, missing, ok)
	}
	if _, missing, ok := c.Get("javbus", "SSIS-001"); !ok || !missing {
		t.Errorf("Get javbus: got = %v %v, want = missing", missing, ok)
	}
	now = now.Add(Keep + time.Second)
	if _, _, ok := c.Get("dmm", "SSIS-001"); ok {
		t.Errorf("Get after a week: got = ok, want = forgotten")
	}
}

package gfriends

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const tree = `{"Content": {
	"z-Minnano": {"新ありな.jpg": "新ありな.jpg?t=1"},
	"8-Warashi": {"橋本ありな.jpg": "AI-Fix-橋本ありな.jpg?t=2"},
	"0-Hand-Storage": {"橋本ありな.jpg": "橋本ありな.jpg?t=3"},
	"3-S1": {"Arina Hashimoto.png": "arina.png"}
}}`

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHeadshot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(tree), 0o644); err != nil {
		t.Fatal(err)
	}
	var downloads atomic.Int32
	hc := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		downloads.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})}
	x := New(slog.Default(), dir, time.Now, func() *http.Client { return hc })
	tests := []struct {
		names []string
		want  string
	}{
		{[]string{"新ありな", "橋本ありな"}, Raw + "Content/0-Hand-Storage/%E6%A9%8B%E6%9C%AC%E3%81%82%E3%82%8A%E3%81%AA.jpg"},
		{[]string{"新ありな"}, Raw + "Content/z-Minnano/%E6%96%B0%E3%81%82%E3%82%8A%E3%81%AA.jpg"},
		{[]string{"arina  HASHIMOTO"}, Raw + "Content/3-S1/arina.png"},
		{[]string{"葵つかさ"}, ""},
	}
	for _, tt := range tests {
		if got := x.Headshot(tt.names...); got != tt.want {
			t.Errorf("Headshot(%v): got = %q, want = %q", tt.names, got, tt.want)
		}
	}
	if got := downloads.Load(); got != 0 {
		t.Errorf("downloads with a fresh index: got = %d, want = 0", got)
	}
}

func TestHeadshotDownloads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hc := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: nopCloser{strings.NewReader(tree)}}, nil
		})}
		dir := t.TempDir()
		x := New(slog.Default(), dir, time.Now, func() *http.Client { return hc })
		if got := x.Headshot("新ありな"); got != "" {
			t.Errorf("before the download: got = %q, want = none", got)
		}
		synctest.Wait()
		if x.Headshot("新ありな") == "" {
			t.Error("after the download: got = none, want = a headshot")
		}
		if _, err := os.Stat(filepath.Join(dir, fileName)); err != nil {
			t.Errorf("kept index: %v", err)
		}
	})
}

type nopCloser struct{ *strings.Reader }

func (nopCloser) Close() error { return nil }

package app

import (
	"testing"
	"time"
)

func TestWantedSearchDone(t *testing.T) {
	queued := time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)
	before := queued.Add(-time.Hour)
	tests := []struct {
		name      string
		from      time.Time
		last, now time.Time
		want      bool
	}{
		{"not searched yet", before, before, queued.Add(time.Second), false},
		{"searched after it was queued", before, queued.Add(30 * time.Second), queued.Add(31 * time.Second), true},
		{"first search", time.Time{}, time.Time{}, queued.Add(time.Second), false},
		{"first search done", time.Time{}, queued.Add(time.Second), queued.Add(time.Second), true},
		{"given up", before, before, queued.Add(searchWait), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := wantedSearch{from: tt.from, queued: queued}
			if got := s.done(tt.last, tt.now); got != tt.want {
				t.Errorf("done = %v, want = %v", got, tt.want)
			}
		})
	}
}

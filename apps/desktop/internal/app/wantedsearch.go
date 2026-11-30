package app

import (
	"time"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
)

// How often a search shown searching reloads what it searched, and how
// long it is shown searching at most.
const (
	searchPoll = 3 * time.Second
	searchWait = 2 * time.Minute
)

// wantedSearch is a search for a wanted item, queued as a job: shown
// searching, what it searched reloaded, until the last search time of the
// movie or series searched (an episode's or season's series) moves past
// the one it had when the search was queued, or for searchWait at most.
type wantedSearch struct {
	from   time.Time // the last search time when it was queued; zero for none
	queued time.Time
}

// done reports whether the search has ended at now, the movie's or
// series' last search time being last.
func (s wantedSearch) done(last, now time.Time) bool {
	return last.After(s.from) || now.Sub(s.queued) >= searchWait
}

// pollSearch reloads with reload after searchPoll, once while *polling
// is set; reload runs on the main thread.
func (a *App) pollSearch(polling *bool, reload func()) {
	if *polling {
		return
	}
	*polling = true
	time.AfterFunc(searchPoll, func() {
		a.opts.Update(func() {
			*polling = false
			reload()
		})
	})
}

// lastSearch returns when a wanted movie or series was last searched for;
// zero when never.
func lastSearch(w *acquisitionv1.Wanted) time.Time {
	if !w.HasLastSearchTime() {
		return time.Time{}
	}
	return w.GetLastSearchTime().AsTime()
}

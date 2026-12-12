package rclone

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// The request budget of a remote: how many requests Mavio has the rcd
// make of each remote at once. A cloud drive limits the calls of its
// API and the downloads it serves, and answers whoever asks more by
// pacing them, or by refusing them for a while: requests over the budget
// wait in Mavio, where a request whose reader went away leaves the queue,
// rather than in the rcd, where it would take a turn from the requests
// behind it. Reads of data and calls of the API have budgets of their
// own, since a backend paces them apart.
const (
	// dataBudget is how many reads of a remote's data run at once.
	dataBudget = 4
	// apiBudget is how many calls of a remote's API run at once.
	apiBudget = 4
)

// Priority orders the requests waiting for a remote's budget: a request
// of a higher priority goes first, and requests of each priority may
// take no more than their share of the budget, so that the others find
// room even while long reads hold theirs.
type Priority int

const (
	// PriorityBackground is of background jobs, which may take half of a
	// budget.
	PriorityBackground Priority = iota
	// PriorityInteractive is of what a user waits for, which may take all
	// of a budget but one.
	PriorityInteractive
	// PriorityPlayback is of playback, which may take all of a budget.
	PriorityPlayback
)

// String implements fmt.Stringer.
func (p Priority) String() string {
	switch p {
	case PriorityBackground:
		return "background"
	case PriorityPlayback:
		return "playback"
	}
	return "interactive"
}

// priorityOf is the priority of the requests made for intent.
func priorityOf(intent core.ReadIntent) Priority {
	switch intent.Kind {
	case core.ReadPlayback:
		return PriorityPlayback
	case core.ReadBackground:
		return PriorityBackground
	}
	return PriorityInteractive
}

// share is how many of a budget of n the requests of p may hold.
func share(n int, p Priority) int {
	switch p {
	case PriorityBackground:
		return max(n/2, 1)
	case PriorityInteractive:
		return max(n-1, 1)
	}
	return n
}

// lane is the kind of requests a budget counts.
type lane int

const (
	laneData lane = iota
	laneAPI
)

func (l lane) String() string {
	if l == laneAPI {
		return "api"
	}
	return "data"
}

// budgets are the request budgets of the remotes.
type budgets struct {
	mu sync.Mutex
	m  map[budgetKey]*budget
	// sizes are the budgets of the lanes; dataBudget and apiBudget unless
	// set.
	sizes [2]int
}

type budgetKey struct {
	remote string
	lane   lane
}

// budget is the budget of one lane of one remote.
type budget struct {
	size int
	// held counts the requests running, by priority.
	held [3]int
	// queue is the requests waiting, by priority, each in the order it
	// came.
	queue [3][]*waiter
	stats budgetStats
}

type waiter struct {
	ready chan struct{}
	// granted is set, with the budgets' lock held, when the waiter is
	// given its turn.
	granted bool
}

// budgetStats counts a budget's requests.
type budgetStats struct {
	requests, waited, timeouts atomic.Int64
}

// remoteOf returns the remote an fs string names: "name" of "name:path".
func remoteOf(fsName string) string {
	name, _, _ := strings.Cut(fsName, ":")
	return name
}

func (bs *budgets) get(remote string, l lane) *budget {
	k := budgetKey{remote, l}
	b := bs.m[k]
	if b == nil {
		if bs.m == nil {
			bs.m = map[budgetKey]*budget{}
		}
		size := bs.sizes[l]
		if size <= 0 {
			size = dataBudget
			if l == laneAPI {
				size = apiBudget
			}
		}
		b = &budget{size: size}
		bs.m[k] = b
	}
	return b
}

// acquire waits for a turn of remote's budget of l, for a request of
// priority p, and returns the function that gives it back; it fails with
// ctx's error once ctx ends first.
func (bs *budgets) acquire(ctx context.Context, remote string, l lane, p Priority) (func(), error) {
	bs.mu.Lock()
	b := bs.get(remote, l)
	b.stats.requests.Add(1)
	if b.queued(p) == 0 && b.fits(p) {
		b.held[p]++
		bs.mu.Unlock()
		return bs.releaser(b, p), nil
	}
	w := &waiter{ready: make(chan struct{})}
	b.queue[p] = append(b.queue[p], w)
	b.stats.waited.Add(1)
	bs.mu.Unlock()
	select {
	case <-w.ready:
		return bs.releaser(b, p), nil
	case <-ctx.Done():
		bs.mu.Lock()
		if w.granted {
			// Given its turn as ctx ended: pass it on.
			b.held[p]--
			b.grant()
		} else {
			for i, x := range b.queue[p] {
				if x == w {
					b.queue[p] = append(b.queue[p][:i:i], b.queue[p][i+1:]...)
					break
				}
			}
		}
		bs.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (bs *budgets) releaser(b *budget, p Priority) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			bs.mu.Lock()
			b.held[p]--
			b.grant()
			bs.mu.Unlock()
		})
	}
}

// queued is how many requests of priority p or above wait.
func (b *budget) queued(p Priority) int {
	n := 0
	for q := p; q <= PriorityPlayback; q++ {
		n += len(b.queue[q])
	}
	return n
}

// fits reports whether a request of priority p may run now: the budget
// has room, and the requests of p and below hold less than p's share.
func (b *budget) fits(p Priority) bool {
	total, below := 0, 0
	for q := range b.held {
		total += b.held[q]
		if Priority(q) <= p {
			below += b.held[q]
		}
	}
	return total < b.size && below < share(b.size, p)
}

// grant gives turns to the waiters that fit, highest priority first.
// Call with the budgets' lock held.
func (b *budget) grant() {
	for p := PriorityPlayback; p >= PriorityBackground; p-- {
		for len(b.queue[p]) > 0 && b.fits(p) {
			w := b.queue[p][0]
			b.queue[p] = b.queue[p][1:]
			b.held[p]++
			w.granted = true
			close(w.ready)
		}
	}
}

// BudgetStats is the state of one lane of a remote's request budget.
type BudgetStats struct {
	Remote string
	// Lane is "data" or "api".
	Lane string
	// Size is how many requests may run at once; Running run, Queued
	// wait.
	Size, Running, Queued int
	// Requests counts the requests made, Waited those that waited for a
	// turn, Timeouts those the rcd answered too slowly.
	Requests, Waited, Timeouts int64
}

// Budgets returns the state of the remotes' request budgets.
func (c *Client) Budgets() []BudgetStats {
	bs := &c.budgets
	bs.mu.Lock()
	defer bs.mu.Unlock()
	out := make([]BudgetStats, 0, len(bs.m))
	for k, b := range bs.m {
		s := BudgetStats{
			Remote: k.remote, Lane: k.lane.String(), Size: b.size,
			Requests: b.stats.requests.Load(), Waited: b.stats.waited.Load(), Timeouts: b.stats.timeouts.Load(),
		}
		for p := range b.held {
			s.Running += b.held[p]
			s.Queued += len(b.queue[p])
		}
		out = append(out, s)
	}
	return out
}

// timedOut counts a request of remote's lane l that the rcd answered too
// slowly.
func (bs *budgets) timedOut(remote string, l lane) {
	bs.mu.Lock()
	b := bs.get(remote, l)
	bs.mu.Unlock()
	b.stats.timeouts.Add(1)
}

// backlog is how many requests waiting for a remote's budget make it
// worth a warning.
const backlog = 8

// WatchBudgets logs the remotes' request budgets every period until ctx
// ends: a warning for a lane with a backlog, or with requests the rcd
// answered too slowly since the last look, and the requests of each lane
// at debug level.
func (c *Client) WatchBudgets(ctx context.Context, log *slog.Logger, every time.Duration) {
	last := map[string]BudgetStats{}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, s := range c.Budgets() {
			k := s.Remote + "/" + s.Lane
			prev := last[k]
			last[k] = s
			attrs := []any{
				"remote", s.Remote, "lane", s.Lane, "running", s.Running, "queued", s.Queued, "size", s.Size,
				"requests", s.Requests - prev.Requests, "waited", s.Waited - prev.Waited, "timeouts", s.Timeouts - prev.Timeouts, "in", every,
			}
			if s.Queued >= backlog || s.Timeouts > prev.Timeouts {
				log.WarnContext(ctx, "rclone remote backlog", attrs...)
			} else if s.Requests > prev.Requests {
				log.DebugContext(ctx, "rclone remote requests", attrs...)
			}
		}
	}
}

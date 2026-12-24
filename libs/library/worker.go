package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mavioai/mavio/libs/core"
)

// Handler runs one kind of job. Jobs it returns are enqueued once the job
// has completed, such as the next scheduled run, which could not be
// enqueued while the job itself still holds its unique key. They are
// enqueued after a failure too, unless the failed job is to be retried
// under the same key.
type Handler func(ctx context.Context, job core.Job) ([]core.Job, error)

type resultKey struct{}

// SetResult records the summary of what the job a Handler runs did, which
// the worker stores as the job's Result once it succeeds; the last call
// wins. Outside a worker's job it does nothing.
func SetResult(ctx context.Context, result string) {
	if r, ok := ctx.Value(resultKey{}).(*string); ok {
		*r = result
	}
}

// Recurring wraps a scheduled handler so that even if run returns an error or
// panics, next is still consulted to enqueue the following scheduled run,
// preventing recurring chains from stopping silently until restart.
func Recurring(next func(core.Job) (core.Job, bool), run func(context.Context, core.Job) error) Handler {
	return func(ctx context.Context, job core.Job) (follow []core.Job, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("job panicked: %v", r)
			}
			if n, ok := next(job); ok {
				follow = []core.Job{n}
			}
		}()
		return nil, run(ctx, job)
	}
}

// Worker leases jobs from the queue and runs their handlers, extending the
// lease while a job runs. A crashed worker's jobs return to the queue when
// their leases expire; on graceful shutdown, leased jobs are released back to
// pending without consuming an attempt.
type Worker struct {
	Queue    core.JobQueue
	Owner    string
	Handlers map[string]Handler
	// Concurrency is how many jobs this worker runs in parallel; values <= 1
	// run one job at a time.
	Concurrency int
	// Notifier, when set, wakes idle slots immediately when a handled kind is
	// enqueued; Idle then acts as the fallback poll interval for due RunAt jobs.
	Notifier *JobNotifier
	// LeaseTTL is how long a lease lasts without being extended; default
	// one minute. Leases are extended at a third of it.
	LeaseTTL time.Duration
	// Idle is how long the worker waits when no job is due; default one
	// second (five seconds when Notifier is set).
	Idle   time.Duration
	Logger *slog.Logger
}

func (w *Worker) logger() *slog.Logger {
	if w.Logger != nil {
		return w.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// Run works until ctx is canceled.
func (w *Worker) Run(ctx context.Context) error {
	n := max(w.Concurrency, 1)
	if n == 1 {
		return w.runLoop(ctx, w.Owner)
	}
	var g errgroup.Group
	for i := range n {
		owner := fmt.Sprintf("%s#%d", w.Owner, i+1)
		g.Go(func() error {
			return w.runLoop(ctx, owner)
		})
	}
	return g.Wait()
}

func (w *Worker) runLoop(ctx context.Context, owner string) error {
	idle := w.Idle
	if idle <= 0 {
		if w.Notifier != nil {
			idle = 5 * time.Second
		} else {
			idle = time.Second
		}
	}
	var wake <-chan struct{}
	if w.Notifier != nil {
		var cancel func()
		wake, cancel = w.Notifier.Subscribe(slices.Sorted(maps.Keys(w.Handlers)))
		defer cancel()
	}
	for {
		ran, err := w.runOne(ctx, owner)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil {
			w.logger().ErrorContext(ctx, "job queue", "err", err)
		}
		if ran {
			continue
		}
		t := time.NewTimer(idle)
		select {
		case <-ctx.Done():
			t.Stop()
			return context.Cause(ctx)
		case <-wake:
			t.Stop()
		case <-t.C:
		}
	}
}

func (w *Worker) ttl() time.Duration {
	if w.LeaseTTL > 0 {
		return w.LeaseTTL
	}
	return time.Minute
}

// RunOne leases one due job and runs it; it reports whether there was one.
func (w *Worker) RunOne(ctx context.Context) (bool, error) {
	return w.runOne(ctx, w.Owner)
}

func (w *Worker) runOne(ctx context.Context, owner string) (bool, error) {
	kinds := slices.Sorted(maps.Keys(w.Handlers))
	job, err := w.Queue.Lease(ctx, owner, kinds, w.ttl())
	if errors.Is(err, core.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	log := w.logger().With("job", job.ID, "kind", job.Kind, "attempt", job.Attempts)

	jobCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan struct{})
	go func() {
		// Keep the lease while the job runs; losing it means another worker
		// may take the job, so this one stops.
		t := time.NewTicker(w.ttl() / 3)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if err := w.Queue.Extend(ctx, job.ID, owner, w.ttl()); err != nil {
					cancel(fmt.Errorf("lease lost: %w", err))
					return
				}
			}
		}
	}()
	var result string
	next, runErr := w.run(context.WithValue(jobCtx, resultKey{}, &result), job)
	close(done)

	if ctx.Err() != nil {
		// Shutting down: release the job back to pending without consuming an
		// attempt so a restarting worker resumes it ahead of newer pending ones.
		releaseCtx, releaseCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		_ = w.Queue.Release(releaseCtx, job.ID, owner)
		releaseCancel()
		return true, nil
	}
	if runErr != nil {
		log.WarnContext(ctx, "job failed", "err", runErr)
		if err := w.Queue.Fail(ctx, job.ID, owner, runErr); err != nil {
			return true, err
		}
	} else if err := w.Queue.Complete(ctx, job.ID, owner, result); err != nil {
		return true, err
	}
	for i := range next {
		if _, err := w.Queue.Enqueue(ctx, &next[i]); err != nil {
			return true, err
		}
	}
	if runErr == nil {
		log.DebugContext(ctx, "job done")
	}
	return true, nil
}

func (w *Worker) run(ctx context.Context, job core.Job) (next []core.Job, err error) {
	h, ok := w.Handlers[job.Kind]
	if !ok {
		return nil, fmt.Errorf("no handler for job kind %q", job.Kind)
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("job panicked: %v", r)
		}
	}()
	return h(ctx, job)
}

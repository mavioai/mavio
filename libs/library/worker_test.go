package library

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

func enqueue(t *testing.T, m *memStore, kind, key string) core.Job {
	t.Helper()
	j := core.Job{ID: core.NewID(), Kind: kind, UniqueKey: key, MaxAttempts: 2, RunAt: m.clock()}
	if _, err := m.Jobs().Enqueue(t.Context(), &j); err != nil {
		t.Fatal(err)
	}
	return j
}

func (m *memStore) job(id core.ID) core.Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == id {
			return j
		}
	}
	return core.Job{}
}

func TestWorker(t *testing.T) {
	m := newMemStore()
	ran := 0
	w := &Worker{Queue: m.Jobs(), Owner: "w1", Handlers: map[string]Handler{
		"ok": func(ctx context.Context, _ core.Job) ([]core.Job, error) {
			ran++
			SetResult(ctx, "did it")
			// The follow-up shares the job's key, so it can only be
			// enqueued once the job completed.
			return []core.Job{{ID: core.NewID(), Kind: "later", UniqueKey: "ok", MaxAttempts: 1, RunAt: m.clock().Add(time.Hour)}}, nil
		},
		"bad": func(context.Context, core.Job) ([]core.Job, error) {
			// Follow-ups of failed jobs are enqueued too.
			return []core.Job{{ID: core.NewID(), Kind: "after-bad", MaxAttempts: 1, RunAt: m.clock().Add(time.Hour)}}, errors.New("boom")
		},
		"panic": func(context.Context, core.Job) ([]core.Job, error) { panic("oops") },
	}}
	ok := enqueue(t, m, "ok", "ok")
	bad := enqueue(t, m, "bad", "")
	pan := enqueue(t, m, "panic", "")
	for range 3 {
		if ran, err := w.RunOne(t.Context()); !ran || err != nil {
			t.Fatalf("RunOne = %v, %v", ran, err)
		}
	}
	if ran, _ := w.RunOne(t.Context()); ran {
		t.Error("ran a job that is not due")
	}
	if got := m.job(ok.ID); got.State != core.JobSucceeded || got.Result != "did it" || ran != 1 {
		t.Errorf("ok = %+v", got)
	}
	kinds := map[string]bool{}
	for _, j := range m.jobs {
		kinds[j.Kind] = true
	}
	if len(m.jobs) != 5 || !kinds["later"] || !kinds["after-bad"] {
		t.Errorf("follow-ups = %+v", m.jobs)
	}
	if got := m.job(bad.ID); got.State != core.JobPending || got.LastError != "boom" {
		t.Errorf("bad = %+v", got)
	}
	if got := m.job(pan.ID); got.LastError == "" {
		t.Errorf("panic = %+v", got)
	}
}

func TestWorkerExtendsLease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newMemStore()
		m.clock = time.Now
		w := &Worker{Queue: m.Jobs(), Owner: "w1", LeaseTTL: 30 * time.Second, Handlers: map[string]Handler{
			"long": func(ctx context.Context, _ core.Job) ([]core.Job, error) {
				time.Sleep(2 * time.Minute)
				return nil, ctx.Err()
			},
		}}
		j := enqueue(t, m, "long", "")
		if _, err := w.RunOne(t.Context()); err != nil {
			t.Fatal(err)
		}
		// A job longer than its lease completes because the lease was
		// extended.
		if got := m.job(j.ID); got.State != core.JobSucceeded {
			t.Errorf("job = %+v", got)
		}
	})
}

func TestWorkerStopsOnLostLease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newMemStore()
		m.clock = time.Now
		var cause error
		w := &Worker{Queue: m.Jobs(), Owner: "w1", LeaseTTL: 30 * time.Second, Handlers: map[string]Handler{
			"long": func(ctx context.Context, _ core.Job) ([]core.Job, error) {
				<-ctx.Done()
				cause = context.Cause(ctx)
				return nil, cause
			},
		}}
		j := enqueue(t, m, "long", "")
		go func() {
			// Another worker takes the job over.
			time.Sleep(5 * time.Second)
			m.mu.Lock()
			for i := range m.jobs {
				if m.jobs[i].ID == j.ID {
					m.jobs[i].LeaseOwner = "w2"
				}
			}
			m.mu.Unlock()
		}()
		if _, err := w.RunOne(t.Context()); !errors.Is(err, core.ErrConflict) {
			t.Errorf("RunOne = %v, want the conflict of failing a lost job", err)
		}
		if !errors.Is(cause, core.ErrConflict) {
			t.Errorf("cause = %v", cause)
		}
	})
}

func TestWorkerExpiresLeaseOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newMemStore()
		m.clock = time.Now
		ctx, cancel := context.WithCancel(t.Context())
		started := make(chan struct{})
		w := &Worker{Queue: m.Jobs(), Owner: "w1", LeaseTTL: time.Minute, Handlers: map[string]Handler{
			"long": func(ctx context.Context, _ core.Job) ([]core.Job, error) {
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}}
		j1 := enqueue(t, m, "long", "k1")
		// A newer pending job queued after j1.
		time.Sleep(time.Second)
		_ = enqueue(t, m, "long", "k2")

		go func() {
			<-started
			cancel()
		}()
		if ran, err := w.RunOne(ctx); !ran || err != nil {
			t.Fatalf("RunOne = %v, %v; want true, nil", ran, err)
		}
		// Immediately after shutdown, a new worker resumes j1 ahead of k2 without consuming an attempt.
		leased, err := m.Jobs().Lease(t.Context(), "w2", []string{"long"}, time.Minute)
		if err != nil {
			t.Fatalf("Lease = %v", err)
		}
		if leased.ID != j1.ID || leased.Attempts != 1 {
			t.Errorf("leased = %s (attempts=%d), want = %s (attempts=1)", leased.ID, leased.Attempts, j1.ID)
		}
	})
}

func TestWorkerConcurrency(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newMemStore()
		m.clock = time.Now
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		bothStarted := make(chan struct{}, 2)
		release := make(chan struct{})
		w := &Worker{
			Queue: m.Jobs(), Owner: "pool", Concurrency: 2, Idle: time.Minute,
			Handlers: map[string]Handler{
				"work": func(_ context.Context, _ core.Job) ([]core.Job, error) {
					bothStarted <- struct{}{}
					<-release
					return nil, nil
				},
			},
		}
		enqueue(t, m, "work", "a")
		enqueue(t, m, "work", "b")

		done := make(chan error, 1)
		go func() { done <- w.Run(ctx) }()

		<-bothStarted
		<-bothStarted
		close(release)
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want context.Canceled", err)
		}
	})
}

func TestWorkerNotifier(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newMemStore()
		m.clock = time.Now
		n := NewJobNotifier()
		q := NotifyingQueue(m.Jobs(), n)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		ran := make(chan struct{}, 1)
		w := &Worker{
			Queue: q, Owner: "fast", Notifier: n, Idle: time.Hour,
			Handlers: map[string]Handler{
				"ping": func(_ context.Context, _ core.Job) ([]core.Job, error) {
					ran <- struct{}{}
					return nil, nil
				},
			},
		}
		done := make(chan error, 1)
		go func() { done <- w.Run(ctx) }()
		synctest.Wait()

		j := core.Job{Kind: "ping", MaxAttempts: 1, RunAt: time.Now()}
		if _, err := q.Enqueue(ctx, &j); err != nil {
			t.Fatal(err)
		}
		<-ran
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want context.Canceled", err)
		}
	})
}

func TestRecurringSurvivesPanic(t *testing.T) {
	m := newMemStore()
	j := core.Job{ID: core.NewID(), Kind: "tick", UniqueKey: "tick:scheduled", State: core.JobPending, MaxAttempts: 1}
	if _, err := m.Jobs().Enqueue(t.Context(), &j); err != nil {
		t.Fatal(err)
	}
	w := &Worker{
		Queue: m.Jobs(), Owner: "w1",
		Handlers: map[string]Handler{
			"tick": Recurring(func(_ core.Job) (core.Job, bool) {
				return core.Job{ID: core.NewID(), Kind: "tick", UniqueKey: "tick:scheduled", State: core.JobPending, MaxAttempts: 1, RunAt: time.Now().Add(time.Minute)}, true
			}, func(_ context.Context, _ core.Job) error {
				panic("boom")
			}),
		},
	}
	if ran, err := w.RunOne(t.Context()); !ran || err != nil {
		t.Fatalf("RunOne = %v, %v; want true, nil", ran, err)
	}
	pending, err := m.Jobs().List(t.Context(), core.JobQuery{Kinds: []string{"tick"}, States: []core.JobState{core.JobPending}})
	if err != nil || len(pending.Items) != 1 {
		t.Fatalf("pending = %+v, %v; want 1 rescheduled job", pending.Items, err)
	}
}

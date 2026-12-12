package rclone

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
)

func TestBudgetShares(t *testing.T) {
	tests := []struct {
		name string
		p    Priority
		want int // requests of p that run at once, alone
	}{
		{"background", PriorityBackground, 2},
		{"interactive", PriorityInteractive, 3},
		{"playback", PriorityPlayback, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var bs budgets
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				running := 0
				for range 6 {
					go func() {
						if _, err := bs.acquire(ctx, "r", laneData, tt.p); err == nil {
							bs.mu.Lock()
							running++
							bs.mu.Unlock()
						}
					}()
				}
				synctest.Wait()
				if running != tt.want {
					t.Errorf("running = %d, want = %d", running, tt.want)
				}
			})
		})
	}
}

func TestBudgetOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var bs budgets
		ctx := t.Context()
		var held []func()
		for range 4 {
			release, err := bs.acquire(ctx, "r", laneData, PriorityPlayback)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, release)
		}
		var order []Priority
		for _, p := range []Priority{PriorityBackground, PriorityInteractive, PriorityPlayback} {
			go func() {
				release, err := bs.acquire(ctx, "r", laneData, p)
				if err != nil {
					return
				}
				bs.mu.Lock()
				order = append(order, p)
				bs.mu.Unlock()
				_ = release
			}()
			synctest.Wait()
		}
		for _, release := range held {
			release()
			synctest.Wait()
		}
		want := []Priority{PriorityPlayback, PriorityInteractive, PriorityBackground}
		if len(order) != len(want) {
			t.Fatalf("order = %v, want = %v", order, want)
		}
		for i := range want {
			if order[i] != want[i] {
				t.Fatalf("order = %v, want = %v", order, want)
			}
		}
	})
}

func TestBudgetCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Client{}
		bs := &c.budgets
		bs.sizes[laneAPI] = 1
		release, err := bs.acquire(t.Context(), "r", laneAPI, PriorityInteractive)
		if err != nil {
			t.Fatal(err)
		}
		// A request whose reader went away leaves the queue: it takes no
		// turn from the ones behind it.
		ctx, cancel := context.WithCancel(t.Context())
		errc := make(chan error, 1)
		go func() {
			_, err := bs.acquire(ctx, "r", laneAPI, PriorityInteractive)
			errc <- err
		}()
		synctest.Wait()
		cancel()
		if err := <-errc; !errors.Is(err, context.Canceled) {
			t.Fatalf("acquire() error = %v, want = %v", err, context.Canceled)
		}
		got := make(chan struct{})
		go func() {
			if _, err := bs.acquire(t.Context(), "r", laneAPI, PriorityInteractive); err == nil {
				close(got)
			}
		}()
		synctest.Wait()
		release()
		<-got
		stats := c.Budgets()
		if len(stats) != 1 || stats[0].Running != 1 || stats[0].Queued != 0 || stats[0].Requests != 3 {
			t.Errorf("Budgets() = %+v, want 1 running of 3 requests", stats)
		}
	})
}

func TestRemoteOfURL(t *testing.T) {
	tests := []struct{ u, want string }{
		{"unix:///x/[115:]/a/b.mkv", "115"},
		{"http://h/[gd:Movies]/a.mkv", "gd"},
		{"http://h/obj", ""},
	}
	for _, tt := range tests {
		if got := remoteOfURL(tt.u); got != tt.want {
			t.Errorf("remoteOfURL(%q) = %q, want = %q", tt.u, got, tt.want)
		}
	}
}

func TestServeHoldsThrottledReads(t *testing.T) {
	reqs := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"open: too many requests","status":500}`))
	}))
	defer srv.Close()
	c, err := NewClient(Endpoint{URL: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func(p Priority) (*http.Response, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/[r:]/a.mkv", nil)
		if err != nil {
			t.Fatal(err)
		}
		return c.serve(req, dataRequest{remote: "r", priority: p})
	}
	resp, err := get(PriorityBackground)
	if err != nil {
		t.Fatal(err)
	}
	if e := serveError(resp); !throttled(e) {
		t.Fatalf("serveError() = %v, want a throttled error", e)
	}
	// The remote's background reads wait now, its playback does not.
	if _, err := get(PriorityBackground); err == nil || reqs != 1 {
		t.Errorf("background read: err = %v, requests = %d; want an error, 1 request", err, reqs)
	}
	if _, err := get(PriorityPlayback); err != nil || reqs != 2 {
		t.Errorf("playback read: err = %v, requests = %d; want nil, 2 requests", err, reqs)
	}
}

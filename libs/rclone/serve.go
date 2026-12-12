package rclone

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// stallTimeout is how long a request waits for the rcd's answer, and
// then for each read of its bytes, before it fails: a storage that stops
// sending fails the request rather than hanging its reader.
const stallTimeout = time.Minute

// errStalled is a request to the rcd that went without an answer, or
// without more of its bytes, for longer than its reader waits.
var errStalled error = temporary{errors.New("the rcd stopped answering")}

// temporary is an error of what may succeed when tried again.
type temporary struct{ error }

// Temporary tells that what failed may succeed when tried again.
func (temporary) Temporary() bool { return true }

// stallWatch fails a request once the rcd keeps it waiting too long. It
// times only the waits for the rcd, not the time a reader takes between
// reads, as a player that paused does.
type stallWatch struct {
	t *time.Timer
	d time.Duration
}

// watchStalls returns a context derived from parent that ends with
// errStalled once the watch, started, runs for d.
func watchStalls(parent context.Context, d time.Duration) (context.Context, *stallWatch, context.CancelCauseFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	t := time.AfterFunc(d, func() { cancel(errStalled) })
	t.Stop()
	return ctx, &stallWatch{t: t, d: d}, cancel
}

func (w *stallWatch) start() { w.t.Reset(w.d) }
func (w *stallWatch) stop()  { w.t.Stop() }

// stalled wraps err, a request's, when its context ended stalled.
func stalled(ctx context.Context, d time.Duration, err error) error {
	if err != nil && errors.Is(context.Cause(ctx), errStalled) && !errors.Is(err, errStalled) {
		return fmt.Errorf("%w for %v: %w", errStalled, d, err)
	}
	return err
}

// dataRequest is a read of a remote's data through --rc-serve.
type dataRequest struct {
	// remote is the remote read, whose budget the request takes.
	remote   string
	priority Priority
	// stall is how long the request waits for the rcd; stallTimeout
	// when 0.
	stall time.Duration
}

// dataHold is the key of the hold on a remote's background reads, apart
// from the hold on its calls.
func dataHold(remote string) string { return remote + "\x00data" }

// serve sends req, a read of r's remote, once the remote's budget has
// room. Reads in the background fail at once while the remote's reads
// are held, after the storage limited them. The response's body gives the
// turn back when it is closed; the request fails once the rcd keeps it
// waiting, for its answer or for its bytes, longer than r.stall.
func (c *Client) serve(req *http.Request, r dataRequest) (*http.Response, error) {
	if r.stall <= 0 {
		r.stall = stallTimeout
	}
	if r.priority == PriorityBackground {
		if err := c.holds.check(dataHold(r.remote), "serve"); err != nil {
			return nil, err
		}
	}
	release, err := c.budgets.acquire(req.Context(), r.remote, laneData, r.priority)
	if err != nil {
		return nil, err
	}
	ctx, watch, cancel := watchStalls(req.Context(), r.stall)
	watch.start()
	resp, err := c.http.Do(req.WithContext(ctx))
	watch.stop()
	if err != nil {
		cancel(nil)
		release()
		if errors.Is(context.Cause(ctx), errStalled) {
			c.budgets.timedOut(r.remote, laneData)
		}
		return nil, stalled(ctx, r.stall, err)
	}
	if resp.StatusCode >= 400 {
		// The error is read here, to tell whether the storage limits
		// the remote's reads; the body keeps it for the caller.
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		_ = resp.Body.Close()
		cancel(nil)
		release()
		resp.Body = io.NopCloser(bytes.NewReader(data))
		e := serveError(resp)
		resp.Body = io.NopCloser(bytes.NewReader(data))
		if throttled(e) {
			c.holds.start(dataHold(r.remote), e)
		}
		return resp, nil
	}
	c.holds.release(dataHold(r.remote))
	resp.Body = &watchedBody{rc: resp.Body, ctx: ctx, watch: watch, cancel: cancel, release: release, onStall: func() { c.budgets.timedOut(r.remote, laneData) }}
	return resp, nil
}

// watchedBody reads a response's body, timing each read with its stall
// watch; closing it gives the request's turn back.
type watchedBody struct {
	rc      io.ReadCloser
	ctx     context.Context
	watch   *stallWatch
	cancel  context.CancelCauseFunc
	release func()
	onStall func()
	once    sync.Once
}

func (b *watchedBody) Read(p []byte) (int, error) {
	b.watch.start()
	n, err := b.rc.Read(p)
	b.watch.stop()
	if err != nil && !errors.Is(err, io.EOF) {
		if errors.Is(context.Cause(b.ctx), errStalled) {
			b.once.Do(b.onStall)
		}
		err = stalled(b.ctx, b.watch.d, err)
	}
	return n, err
}

func (b *watchedBody) Close() error {
	err := b.rc.Close()
	b.watch.stop()
	b.cancel(nil)
	b.release()
	return err
}

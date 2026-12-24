package library

import (
	"context"
	"sync"

	"github.com/mavioai/mavio/libs/core"
)

// JobNotifier wakes idle workers as soon as a job of a kind they handle is
// enqueued, avoiding the wait for the polling interval.
type JobNotifier struct {
	mu      sync.Mutex
	waiters map[string][]chan struct{}
}

// NewJobNotifier returns a notifier ready to connect enqueuers and workers.
func NewJobNotifier() *JobNotifier {
	return &JobNotifier{waiters: map[string][]chan struct{}{}}
}

// Subscribe returns a buffered wakeup channel notified whenever Wake is called
// for any of kinds, along with a cancel function to unregister it.
func (n *JobNotifier) Subscribe(kinds []string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	n.mu.Lock()
	for _, k := range kinds {
		n.waiters[k] = append(n.waiters[k], ch)
	}
	n.mu.Unlock()
	cancel := func() {
		n.mu.Lock()
		for _, k := range kinds {
			list := n.waiters[k]
			for i := range list {
				if list[i] == ch {
					list = append(list[:i], list[i+1:]...)
					break
				}
			}
			if len(list) == 0 {
				delete(n.waiters, k)
			} else {
				n.waiters[k] = list
			}
		}
		n.mu.Unlock()
	}
	return ch, cancel
}

// Wake notifies every subscriber interested in kind without blocking.
func (n *JobNotifier) Wake(kind string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	list := n.waiters[kind]
	for _, ch := range list {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	n.mu.Unlock()
}

// NotifyingQueue wraps a JobQueue so that every newly enqueued job wakes
// workers subscribed to its kind on n.
func NotifyingQueue(q core.JobQueue, n *JobNotifier) core.JobQueue {
	if n == nil {
		return q
	}
	return notifyingQueue{JobQueue: q, notifier: n}
}

type notifyingQueue struct {
	core.JobQueue
	notifier *JobNotifier
}

func (q notifyingQueue) Enqueue(ctx context.Context, job *core.Job) (bool, error) {
	added, err := q.JobQueue.Enqueue(ctx, job)
	if err == nil && added {
		q.notifier.Wake(job.Kind)
	}
	return added, err
}

package server

import (
	"context"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
)

// notifyStore wraps a core.Store so every job enqueued through Jobs().Enqueue
// wakes workers subscribed to its kind on notifier. Jobs enqueued inside InTx
// wake workers only after the transaction commits.
func notifyStore(s core.Store, notifier *library.JobNotifier) core.Store {
	if notifier == nil {
		return s
	}
	return &notifyingStore{Store: s, notifier: notifier}
}

type notifyingStore struct {
	core.Store
	notifier *library.JobNotifier
}

func (s *notifyingStore) Jobs() core.JobQueue {
	return library.NotifyingQueue(s.Store.Jobs(), s.notifier)
}

func (s *notifyingStore) InTx(ctx context.Context, fn func(tx core.Store) error) error {
	var kinds []string
	err := s.Store.InTx(ctx, func(tx core.Store) error {
		return fn(&txNotifyingStore{Store: tx, kinds: &kinds})
	})
	if err == nil {
		for _, k := range kinds {
			s.notifier.Wake(k)
		}
	}
	return err
}

type txNotifyingStore struct {
	core.Store
	kinds *[]string
}

func (s *txNotifyingStore) Jobs() core.JobQueue {
	return txNotifyingQueue{JobQueue: s.Store.Jobs(), kinds: s.kinds}
}

type txNotifyingQueue struct {
	core.JobQueue
	kinds *[]string
}

func (q txNotifyingQueue) Enqueue(ctx context.Context, job *core.Job) (bool, error) {
	added, err := q.JobQueue.Enqueue(ctx, job)
	if err == nil && added {
		*q.kinds = append(*q.kinds, job.Kind)
	}
	return added, err
}

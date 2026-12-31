package photos

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// PhotoFailedJobEntry captures a recent background job failure for admin UI inspection (G-09).
type PhotoFailedJobEntry struct {
	ID           string
	Queue        string
	ItemID       string
	ErrorMessage string
	FailedAt     time.Time
}

// PhotoQueueSnapshot reports live runtime status for one managed photo queue.
type PhotoQueueSnapshot struct {
	Name           string
	Waiting        int
	Active         int
	Completed      int
	Failed         int
	Paused         bool
	Concurrency    int
	RecentFailures []PhotoFailedJobEntry
}

var managedPhotoQueueNames = []string{
	"thumbnails",
	"metadata",
	"faces",
	"face_clustering",
	"semantic",
	"ocr",
	"duplicates",
	"sidecar_write",
	"storage_migration",
	"trash_purge",
	"memories",
	"person_cleanup",
	"tag_cleanup",
	"memory_cleanup",
}

type photoQueueState struct {
	waiting        int
	active         int
	completed      int
	failed         int
	paused         bool
	concurrency    int
	recentFailures []PhotoFailedJobEntry
}

type photoQueueManager struct {
	mu     sync.Mutex
	queues map[string]*photoQueueState
}

func newPhotoQueueManager() *photoQueueManager {
	m := &photoQueueManager{queues: make(map[string]*photoQueueState, len(managedPhotoQueueNames))}
	for _, name := range managedPhotoQueueNames {
		conc := 2
		if name == "thumbnails" || name == "metadata" {
			conc = 4
		}
		m.queues[name] = &photoQueueState{concurrency: conc}
	}
	return m
}

func (m *photoQueueManager) getOrCreate(name string) *photoQueueState {
	st, ok := m.queues[name]
	if !ok {
		st = &photoQueueState{concurrency: 2}
		m.queues[name] = st
	}
	return st
}

func (m *photoQueueManager) list() []PhotoQueueSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PhotoQueueSnapshot, 0, len(managedPhotoQueueNames))
	for _, name := range managedPhotoQueueNames {
		st := m.getOrCreate(name)
		fails := make([]PhotoFailedJobEntry, len(st.recentFailures))
		copy(fails, st.recentFailures)
		out = append(out, PhotoQueueSnapshot{
			Name:           name,
			Waiting:        st.waiting,
			Active:         st.active,
			Completed:      st.completed,
			Failed:         st.failed,
			Paused:         st.paused,
			Concurrency:    st.concurrency,
			RecentFailures: fails,
		})
	}
	return out
}

func (m *photoQueueManager) update(name string, setPaused, paused bool, concurrency int) PhotoQueueSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.getOrCreate(name)
	if setPaused {
		st.paused = paused
	}
	if concurrency > 0 {
		st.concurrency = min(16, concurrency)
	}
	fails := make([]PhotoFailedJobEntry, len(st.recentFailures))
	copy(fails, st.recentFailures)
	return PhotoQueueSnapshot{
		Name:           name,
		Waiting:        st.waiting,
		Active:         st.active,
		Completed:      st.completed,
		Failed:         st.failed,
		Paused:         st.paused,
		Concurrency:    st.concurrency,
		RecentFailures: fails,
	}
}

func (m *photoQueueManager) emptyFailed(name string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.getOrCreate(name)
	n := len(st.recentFailures)
	st.recentFailures = nil
	st.failed = 0
	return n
}

func (m *photoQueueManager) isKnown(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.queues[name]
	return ok
}

func (m *photoQueueManager) concurrency(name string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.getOrCreate(name).concurrency
	if c <= 0 {
		return 2
	}
	return c
}

func (m *photoQueueManager) enqueue(name string, n int) {
	if n <= 0 {
		return
	}
	m.mu.Lock()
	m.getOrCreate(name).waiting += n
	m.mu.Unlock()
}

func (m *photoQueueManager) startOne(name string) {
	m.mu.Lock()
	st := m.getOrCreate(name)
	if st.waiting > 0 {
		st.waiting--
	}
	st.active++
	m.mu.Unlock()
}

func (m *photoQueueManager) isPaused(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.getOrCreate(name).paused
}

func (m *photoQueueManager) begin(name string, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.getOrCreate(name)
	st.active += count
}

func (m *photoQueueManager) finish(name string, succeeded int, itemID string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.getOrCreate(name)
	if st.active > 0 {
		st.active--
	}
	if err != nil {
		st.failed++
		entry := PhotoFailedJobEntry{
			ID:           core.NewID().String(),
			Queue:        name,
			ItemID:       itemID,
			ErrorMessage: err.Error(),
			FailedAt:     time.Now().UTC(),
		}
		st.recentFailures = append(st.recentFailures, entry)
		if len(st.recentFailures) > 50 {
			st.recentFailures = st.recentFailures[len(st.recentFailures)-50:]
		}
	} else {
		st.completed += max(1, succeeded)
	}
}

// IsKnownPhotoQueue reports whether name is a registered managed photo queue (P2-02).
func (s *Service) IsKnownPhotoQueue(name string) bool {
	if s.queues == nil {
		return false
	}
	return s.queues.isKnown(name)
}

// ListPhotoQueues returns live queue metrics, pause states, concurrency and recent failures.
func (s *Service) ListPhotoQueues() []PhotoQueueSnapshot {
	if s.queues == nil {
		return nil
	}
	return s.queues.list()
}

// UpdatePhotoQueue updates pause state and/or concurrency for a named photo queue.
func (s *Service) UpdatePhotoQueue(name string, setPaused, paused bool, concurrency int) PhotoQueueSnapshot {
	return s.queues.update(name, setPaused, paused, concurrency)
}

// EmptyPhotoQueue clears failed job counters and failure records for a queue.
func (s *Service) EmptyPhotoQueue(name string) int {
	return s.queues.emptyFailed(name)
}

// RunPersonCleanup deletes unnamed PhotoPeople that have zero remaining faces (G-09).
func (s *Service) RunPersonCleanup(ctx context.Context) (int, error) {
	users, err := s.store.Users().List(ctx)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, u := range users {
		people, err := s.store.PhotoPeople().List(ctx, u.ID, true)
		if err != nil {
			continue
		}
		for _, p := range people {
			if p.Name != "" {
				continue
			}
			faces, err := s.store.PhotoPeople().ListFacesForPerson(ctx, p.ID)
			if err != nil || len(faces) > 0 {
				continue
			}
			if derr := s.store.PhotoPeople().Delete(ctx, p.ID); derr == nil {
				deleted++
			}
		}
	}
	return deleted, nil
}

// RunTagCleanup removes empty orphan leaf tags that have zero tagged assets and zero children (G-09).
func (s *Service) RunTagCleanup(ctx context.Context) (int, error) {
	users, err := s.store.Users().List(ctx)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, u := range users {
		tags, err := s.store.PhotoTags().List(ctx, u.ID)
		if err != nil {
			continue
		}
		hasChild := make(map[core.ID]bool, len(tags))
		for _, t := range tags {
			if t.ParentID != nil {
				hasChild[*t.ParentID] = true
			}
		}
		for _, t := range tags {
			if t.AssetCount == 0 && !hasChild[t.ID] {
				if derr := s.store.PhotoTags().Delete(ctx, t.ID); derr == nil {
					deleted++
				}
			}
		}
	}
	return deleted, nil
}

// RunMemoryCleanup purges expired unsaved PhotoMemories whose HideAt has passed (G-09).
func (s *Service) RunMemoryCleanup(ctx context.Context) (int, error) {
	users, err := s.store.Users().List(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	deleted := 0
	for _, u := range users {
		mems, err := s.store.PhotoMemories().List(ctx, u.ID, nil)
		if err != nil {
			continue
		}
		for _, m := range mems {
			if !m.Saved && m.HideAt != nil && m.HideAt.Before(now) {
				if derr := s.store.PhotoMemories().Delete(ctx, m.ID); derr == nil {
					deleted++
				}
			}
		}
	}
	return deleted, nil
}

// SyncVisionConfig pushes current PhotoSystemConfig vision settings to plugins/photo-analysis (G-13).
func (s *Service) SyncVisionConfig(ctx context.Context, cfg core.PhotoSystemConfig) error {
	vc := s.Vision()
	if vc == nil {
		return nil
	}
	_, err := vc.ConfigureVision(ctx, newConfigureVisionReq(cfg))
	if err != nil {
		return fmt.Errorf("configure vision plugin: %w", err)
	}
	return nil
}

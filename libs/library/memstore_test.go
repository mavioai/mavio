package library

import (
	"cmp"
	"context"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// memStore is an in-memory core.Store with what scans use; the store's own
// tests cover the real implementations on SQLite and PostgreSQL.
type memStore struct {
	mu      sync.Mutex
	items   map[core.ID]core.Item
	sources map[core.ID][]core.MediaSource
	folders map[string]core.FolderState
	gens    map[core.ID]int64
	jobs    []core.Job
	libs    map[core.ID]core.Library
	people  map[core.ID]core.Person
	credits map[core.ID][]core.Credit
	images  map[core.ID][]core.Image
	links   map[core.ID][]core.Link
	tricks  map[core.ID][]core.Trickplay
	segs    map[core.ID][]core.MediaSegment
	locs    map[core.ID]map[string]core.ItemLocalization
	studios map[core.ID]core.Studio
	genres  map[string]core.Genre
	cands   map[core.ID][]core.MetadataCandidate
	audio   map[core.ID]core.AudioAnalysis
	// moved are the items whose history went to others.
	moved map[core.ID]core.ID
	clock func() time.Time
}

// memSettings serves the default settings; memSessions and memInvitations
// are empty.
type (
	memSettings    struct{ core.SettingsRepository }
	memSessions    struct{ core.AuthSessionRepository }
	memInvitations struct{ core.InvitationRepository }
)

func (memSettings) Get(context.Context) (core.ServerSettings, error) {
	return core.DefaultServerSettings(), nil
}

func (memSessions) PurgeIdle(context.Context, time.Time) (int, error)       { return 0, nil }
func (memInvitations) PurgeExpired(context.Context, time.Time) (int, error) { return 0, nil }

// memHistory records the items whose history moves.
type memHistory struct{ m *memStore }

func (memHistory) Add(context.Context, ...core.HistoryEvent) error { panic("unused") }

func (memHistory) List(context.Context, core.HistoryQuery) (core.Page[core.HistoryEvent], error) {
	panic("unused")
}

func (memHistory) Purge(context.Context, time.Time) (int, error) { panic("unused") }

func (h memHistory) MoveItems(_ context.Context, to core.ID, from ...core.ID) error {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	for _, id := range from {
		h.m.moved[id] = to
	}
	return nil
}

func newMemStore() *memStore {
	return &memStore{
		items: map[core.ID]core.Item{}, sources: map[core.ID][]core.MediaSource{}, folders: map[string]core.FolderState{},
		gens: map[core.ID]int64{}, libs: map[core.ID]core.Library{}, people: map[core.ID]core.Person{},
		credits: map[core.ID][]core.Credit{}, images: map[core.ID][]core.Image{}, links: map[core.ID][]core.Link{},
		tricks: map[core.ID][]core.Trickplay{}, segs: map[core.ID][]core.MediaSegment{}, locs: map[core.ID]map[string]core.ItemLocalization{}, studios: map[core.ID]core.Studio{}, genres: map[string]core.Genre{}, cands: map[core.ID][]core.MetadataCandidate{}, audio: map[core.ID]core.AudioAnalysis{}, moved: map[core.ID]core.ID{}, clock: time.Now,
	}
}

func (m *memStore) Libraries() core.LibraryRepository                     { return memLibs{m} }
func (m *memStore) Items() core.ItemRepository                            { return memItems{m} }
func (m *memStore) MediaSources() core.MediaSourceRepository              { return memSources{m} }
func (m *memStore) Images() core.ImageRepository                          { return memImages{m} }
func (m *memStore) People() core.PersonRepository                         { return memPeople{m} }
func (m *memStore) Users() core.UserRepository                            { panic("unused") }
func (m *memStore) Credentials() core.CredentialRepository                { panic("unused") }
func (m *memStore) UserData() core.UserDataRepository                     { panic("unused") }
func (m *memStore) Jobs() core.JobQueue                                   { return memJobs{m} }
func (m *memStore) Scans() core.ScanRepository                            { return memScans{m} }
func (m *memStore) AuthSessions() core.AuthSessionRepository              { return memSessions{} }
func (m *memStore) PluginConfigs() core.PluginConfigRepository            { panic("unused") }
func (m *memStore) PluginAccounts() core.PluginAccountRepository          { panic("unused") }
func (m *memStore) PluginContainers() core.PluginContainerRepository      { panic("unused") }
func (m *memStore) DisplayPreferences() core.DisplayPreferencesRepository { panic("unused") }
func (m *memStore) Settings() core.SettingsRepository                     { return memSettings{} }
func (m *memStore) APIKeys() core.APIKeyRepository                        { panic("unused") }
func (m *memStore) Invitations() core.InvitationRepository                { return memInvitations{} }

func (m *memStore) Activities() core.ActivityRepository                      { panic("unused") }
func (m *memStore) Trickplay() core.TrickplayRepository                      { return memTricks{m} }
func (m *memStore) MediaSegments() core.MediaSegmentRepository               { return memSegs{m} }
func (m *memStore) Localizations() core.LocalizationRepository               { return memLocs{m} }
func (m *memStore) QualityDefinitions() core.QualityDefinitionRepository     { panic("unused") }
func (m *memStore) QualityProfiles() core.QualityProfileRepository           { panic("unused") }
func (m *memStore) CustomFormats() core.CustomFormatRepository               { panic("unused") }
func (m *memStore) DelayProfiles() core.DelayProfileRepository               { panic("unused") }
func (m *memStore) ReleaseProfiles() core.ReleaseProfileRepository           { panic("unused") }
func (m *memStore) TitleRules() core.TitleRuleRepository                     { panic("unused") }
func (m *memStore) LibraryRules() core.LibraryRuleRepository                 { panic("unused") }
func (m *memStore) Wanted() core.WantedRepository                            { panic("unused") }
func (m *memStore) EpisodeStates() core.EpisodeStateRepository               { panic("unused") }
func (m *memStore) Downloads() core.DownloadRepository                       { panic("unused") }
func (m *memStore) History() core.HistoryRepository                          { return memHistory{m} }
func (m *memStore) Blocklist() core.BlocklistRepository                      { panic("unused") }
func (m *memStore) PendingReleases() core.PendingReleaseRepository           { panic("unused") }
func (m *memStore) DownloadPathMappings() core.DownloadPathMappingRepository { panic("unused") }
func (m *memStore) SubtitleProfiles() core.SubtitleProfileRepository         { panic("unused") }
func (m *memStore) SubtitleProfileAssignments() core.SubtitleProfileAssignmentRepository {
	panic("unused")
}
func (m *memStore) SubtitleHistory() core.SubtitleHistoryRepository              { panic("unused") }
func (m *memStore) SubtitleBlocklist() core.SubtitleBlocklistRepository          { panic("unused") }
func (m *memStore) SubtitleSearchAttempts() core.SubtitleSearchAttemptRepository { panic("unused") }
func (m *memStore) SubtitleWanted() core.SubtitleWantedRepository                { panic("unused") }
func (m *memStore) Requests() core.RequestRepository                             { panic("unused") }
func (m *memStore) Issues() core.IssueRepository                                 { panic("unused") }
func (m *memStore) BlockedTitles() core.BlockedTitleRepository                   { panic("unused") }
func (m *memStore) Studios() core.StudioRepository                               { return memStudios{m} }

func (m *memStore) Genres() core.GenreRepository                            { return memGenres{m} }
func (m *memStore) ImportLists() core.ImportListRepository                  { panic("unused") }
func (m *memStore) MetadataCandidates() core.MetadataCandidateRepository    { return memCandidates{m} }
func (m *memStore) ExtraFiles() core.ExtraFileRepository                    { panic("unused") }
func (m *memStore) Proxies() core.ProxyRepository                           { panic("unused") }
func (m *memStore) StorageJobs() core.StorageJobRepository                  { panic("unused") }
func (m *memStore) AudioAnalyses() core.AudioAnalysisRepository             { return memAudioAnalyses{m} }
func (m *memStore) UserLibrary() core.UserLibraryRepository                 { panic("unused") }
func (m *memStore) PlayEvents() core.PlayEventRepository                    { panic("unused") }
func (m *memStore) PlayQueues() core.PlayQueueRepository                    { panic("unused") }
func (m *memStore) Flows() core.FlowRepository                              { panic("unused") }
func (m *memStore) MusicTaste() core.MusicTasteRepository                   { panic("unused") }
func (m *memStore) MixedPlaylists() core.MixedPlaylistRepository            { panic("unused") }
func (m *memStore) TrackSourceMappings() core.TrackSourceMappingRepository  { panic("unused") }
func (m *memStore) PhotoAssets() core.PhotoAssetRepository                  { panic("unused") }
func (m *memStore) PhotoAlbums() core.PhotoAlbumRepository                  { panic("unused") }
func (m *memStore) PhotoPeople() core.PhotoPersonRepository                 { panic("unused") }
func (m *memStore) PhotoShares() core.PhotoShareRepository                  { panic("unused") }
func (m *memStore) PhotoMemories() core.PhotoMemoryRepository               { panic("unused") }
func (m *memStore) PhotoSync() core.PhotoSyncRepository                     { panic("unused") }
func (m *memStore) PhotoTags() core.PhotoTagRepository                      { panic("unused") }
func (m *memStore) PhotoExtras() core.PhotoExtrasRepository                 { panic("unused") }
func (m *memStore) InTx(_ context.Context, fn func(core.Store) error) error { return fn(m) }

// present returns the items not missing, by path.
func (m *memStore) present() map[string]core.Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]core.Item{}
	for _, it := range m.items {
		if it.MissingSince == nil && it.Path != "" {
			out[it.Path] = it
		}
	}
	return out
}

// byPath returns the item at a path, missing or not.
func (m *memStore) byPath(p string) core.Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.Path == p {
			return it
		}
	}
	return core.Item{}
}

type memItems struct{ m *memStore }

func (r memItems) Get(_ context.Context, id core.ID) (core.Item, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	it, ok := r.m.items[id]
	if !ok {
		return core.Item{}, core.ErrNotFound
	}
	return it, nil
}

func (r memItems) GetMany(_ context.Context, ids []core.ID) (map[core.ID]core.Item, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	out := make(map[core.ID]core.Item, len(ids))
	for _, id := range ids {
		if it, ok := r.m.items[id]; ok {
			out[id] = it
		}
	}
	return out, nil
}

func (r memItems) GetByPath(_ context.Context, lib core.ID, path string) (core.Item, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, it := range r.m.items {
		if it.LibraryID == lib && it.Path == path && path != "" {
			return it, nil
		}
	}
	return core.Item{}, core.ErrNotFound
}

func (r memItems) GetByCode(_ context.Context, lib core.ID, key string) (core.Item, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, it := range r.m.items {
		if it.LibraryID == lib && it.CodeKey == key && key != "" {
			return it, nil
		}
	}
	return core.Item{}, core.ErrNotFound
}

// Query filters as Walk does, ordered by ID.
func (r memItems) Query(ctx context.Context, q core.ItemQuery) (core.Page[core.Item], error) {
	var page core.Page[core.Item]
	for it := range r.Walk(ctx, q) {
		page.Items = append(page.Items, it)
	}
	slices.SortFunc(page.Items, func(a, b core.Item) int { return strings.Compare(a.ID.String(), b.ID.String()) })
	page.Total = len(page.Items)
	return page, nil
}

// Walk filters by library, kind, parent (recursively), virtual and
// monitored state and numbers; missing items and extras are not left
// out.
func (r memItems) Walk(_ context.Context, q core.ItemQuery) iter.Seq2[core.Item, error] {
	r.m.mu.Lock()
	under := func(it core.Item) bool {
		for p := it.ParentID; !p.IsZero(); p = r.m.items[p].ParentID {
			if p == q.ParentID {
				return true
			}
			if !q.Recursive {
				return false
			}
		}
		return false
	}
	eq := func(want, got *int) bool { return want == nil || (got != nil && *got == *want) }
	var found []core.Item
	for _, it := range r.m.items {
		if (len(q.LibraryIDs) == 0 || slices.Contains(q.LibraryIDs, it.LibraryID)) && (len(q.Kinds) == 0 || slices.Contains(q.Kinds, it.Kind)) &&
			(q.ParentID.IsZero() || under(it)) && (it.Virtual == q.OnlyVirtual || (q.IncludeVirtual && !q.OnlyVirtual)) &&
			(q.Monitored == nil || it.Monitored == *q.Monitored) && eq(q.IndexNumber, it.IndexNumber) && eq(q.ParentIndexNumber, it.ParentIndexNumber) {
			found = append(found, it)
		}
	}
	r.m.mu.Unlock()
	return func(yield func(core.Item, error) bool) {
		for _, it := range found {
			if !yield(it, nil) {
				return
			}
		}
	}
}

func (r memItems) Values(context.Context, core.ValueQuery) ([]core.ValueCount, error) {
	panic("unused")
}

func (r memItems) Links(_ context.Context, id core.ID) ([]core.Link, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return slices.Clone(r.m.links[id]), nil
}

func (r memItems) ReplaceLinks(_ context.Context, id core.ID, links []core.Link) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.links[id] = slices.Clone(links)
	return nil
}

func (r memItems) Upsert(_ context.Context, items ...core.Item) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, it := range items {
		if err := it.Validate(); err != nil {
			return err
		}
		it.FileModified = stored(it.FileModified)
		r.m.items[it.ID] = it
	}
	return nil
}

func (r memItems) Delete(_ context.Context, ids ...core.ID) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, id := range ids {
		delete(r.m.items, id)
		delete(r.m.sources, id)
		for cid, it := range r.m.items {
			if it.ParentID == id || it.OwnerID == id {
				delete(r.m.items, cid)
			}
		}
	}
	return nil
}

func (r memItems) update(lib core.ID, match func(core.Item) bool, f func(*core.Item)) int {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	n := 0
	for id, it := range r.m.items {
		if it.LibraryID == lib && it.Path != "" && match(it) {
			f(&it)
			r.m.items[id] = it
			n++
		}
	}
	return n
}

func (r memItems) MarkSeen(_ context.Context, lib core.ID, prefix string, gen int64) error {
	prefix = strings.TrimSuffix(prefix, "/")
	r.update(lib, func(it core.Item) bool {
		return it.MissingSince == nil && (it.Path == prefix || strings.HasPrefix(it.Path, prefix+"/"))
	}, func(it *core.Item) { it.ScanGeneration = gen })
	return nil
}

func (r memItems) Touch(_ context.Context, lib core.ID, gen int64, paths ...string) error {
	set := map[string]bool{}
	for _, p := range paths {
		set[p] = true
	}
	r.update(lib, func(it core.Item) bool { return set[it.Path] }, func(it *core.Item) { it.ScanGeneration, it.MissingSince = gen, nil })
	return nil
}

func (r memItems) MarkMissing(_ context.Context, lib core.ID, gen int64, now time.Time) ([]core.ID, error) {
	var ids []core.ID
	r.update(lib, func(it core.Item) bool { return it.ScanGeneration < gen && it.MissingSince == nil },
		func(it *core.Item) { t := now; it.MissingSince = &t; ids = append(ids, it.ID) })
	return ids, nil
}

func (r memItems) PurgeMissing(ctx context.Context, lib core.ID, before time.Time) ([]core.ID, error) {
	r.m.mu.Lock()
	var ids []core.ID
	for id, it := range r.m.items {
		if it.LibraryID == lib && it.MissingSince != nil && it.MissingSince.Before(before) {
			ids = append(ids, id)
		}
	}
	r.m.mu.Unlock()
	return ids, r.Delete(ctx, ids...)
}

type memSources struct{ m *memStore }

func (r memSources) ListForItem(_ context.Context, id core.ID) ([]core.MediaSource, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return append([]core.MediaSource(nil), r.m.sources[id]...), nil
}

func (r memSources) ListForItems(_ context.Context, ids []core.ID) (map[core.ID][]core.MediaSource, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	out := make(map[core.ID][]core.MediaSource, len(ids))
	for _, id := range ids {
		if srcs := r.m.sources[id]; len(srcs) > 0 {
			out[id] = append([]core.MediaSource(nil), srcs...)
		}
	}
	return out, nil
}

func (r memSources) Replace(_ context.Context, id core.ID, sources []core.MediaSource) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.sources[id] = append([]core.MediaSource(nil), sources...)
	for i := range r.m.sources[id] {
		r.m.sources[id][i].Modified = stored(r.m.sources[id][i].Modified)
	}
	return nil
}

type memScans struct{ m *memStore }

func (r memScans) NextGeneration(_ context.Context, lib core.ID) (int64, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.gens[lib]++
	return r.m.gens[lib], nil
}

func (r memScans) Folder(_ context.Context, lib core.ID, path string) (core.FolderState, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	f, ok := r.m.folders[lib.String()+path]
	if !ok {
		return core.FolderState{}, core.ErrNotFound
	}
	return f, nil
}

func (r memScans) PutFolders(_ context.Context, folders ...core.FolderState) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, f := range folders {
		f.ModTime = stored(f.ModTime)
		r.m.folders[f.LibraryID.String()+f.Path] = f
	}
	return nil
}

func (r memScans) DeleteFolders(_ context.Context, lib core.ID, before int64) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for k, f := range r.m.folders {
		if f.LibraryID == lib && f.Generation < before {
			delete(r.m.folders, k)
		}
	}
	return nil
}

type memJobs struct{ m *memStore }

func (r memJobs) Enqueue(_ context.Context, j *core.Job) (bool, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, k := range r.m.jobs {
		active := k.State == "" || k.State == core.JobPending || k.State == core.JobRunning
		if j.UniqueKey != "" && k.UniqueKey == j.UniqueKey && active {
			return false, nil
		}
	}
	r.m.jobs = append(r.m.jobs, *j)
	return true, nil
}

func (r memJobs) Lease(_ context.Context, owner string, kinds []string, ttl time.Duration) (core.Job, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	now := r.m.clock()
	best := -1
	for i, j := range r.m.jobs {
		due := (j.State == "" || j.State == core.JobPending) && !j.RunAt.After(now)
		expired := j.State == core.JobRunning && now.After(j.LeaseExpiresAt)
		if (due || expired) && slicesContains(kinds, j.Kind) && (best < 0 || j.Priority > r.m.jobs[best].Priority) {
			best = i
		}
	}
	if best < 0 {
		return core.Job{}, core.ErrNotFound
	}
	j := &r.m.jobs[best]
	j.State, j.LeaseOwner, j.LeaseExpiresAt = core.JobRunning, owner, now.Add(ttl)
	j.Attempts++
	return *j, nil
}

func (r memJobs) find(id core.ID, owner string) (*core.Job, error) {
	for i := range r.m.jobs {
		if j := &r.m.jobs[i]; j.ID == id {
			if j.State != core.JobRunning || j.LeaseOwner != owner {
				return nil, core.ErrConflict
			}
			return j, nil
		}
	}
	return nil, core.ErrNotFound
}

func (r memJobs) Extend(_ context.Context, id core.ID, owner string, ttl time.Duration) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	j, err := r.find(id, owner)
	if err == nil {
		j.LeaseExpiresAt = r.m.clock().Add(ttl)
	}
	return err
}

func (r memJobs) Release(_ context.Context, id core.ID, owner string) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	j, err := r.find(id, owner)
	if err != nil {
		return err
	}
	if j.UniqueKey != "" {
		for i := range r.m.jobs {
			other := &r.m.jobs[i]
			if other.ID != j.ID && other.UniqueKey == j.UniqueKey && other.State == core.JobPending {
				now := r.m.clock()
				j.State, j.LeaseOwner, j.LeaseExpiresAt, j.FinishedAt = core.JobSucceeded, "", time.Time{}, &now
				return nil
			}
		}
	}
	j.State = core.JobPending
	if j.Attempts > 0 {
		j.Attempts--
	}
	j.LeaseOwner = ""
	j.LeaseExpiresAt = time.Time{}
	return nil
}

func (r memJobs) Complete(_ context.Context, id core.ID, owner, result string) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	j, err := r.find(id, owner)
	if err == nil {
		now := r.m.clock()
		j.State, j.Result, j.FinishedAt = core.JobSucceeded, result, &now
	}
	return err
}

func (r memJobs) List(_ context.Context, q core.JobQuery) (core.Page[core.Job], error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	var out core.Page[core.Job]
	for _, j := range slices.Backward(r.m.jobs) {
		if (len(q.Kinds) == 0 || slices.Contains(q.Kinds, j.Kind)) && (len(q.States) == 0 || slices.Contains(q.States, j.State)) {
			out.Items = append(out.Items, j)
		}
	}
	out.Total = len(out.Items)
	out.Items = out.Items[min(q.Offset, out.Total):min(q.Offset+q.PageSize(), out.Total)]
	return out, nil
}

func (r memJobs) Purge(_ context.Context, before time.Time) (int, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	n := len(r.m.jobs)
	r.m.jobs = slices.DeleteFunc(r.m.jobs, func(j core.Job) bool {
		return (j.State == core.JobSucceeded || j.State == core.JobFailed) && j.FinishedAt != nil && j.FinishedAt.Before(before)
	})
	return n - len(r.m.jobs), nil
}

func (r memJobs) Fail(_ context.Context, id core.ID, owner string, cause error) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	j, err := r.find(id, owner)
	if err != nil {
		return err
	}
	j.LastError = cause.Error()
	if core.IsCanceled(cause) {
		j.State = core.JobCanceled
	} else if j.Attempts >= j.MaxAttempts || core.IsFinal(cause) {
		j.State = core.JobFailed
	} else {
		j.State, j.RunAt = core.JobPending, r.m.clock().Add(core.RetryDelay(j.Attempts))
	}
	return nil
}

func (r memJobs) Cancel(_ context.Context, id core.ID, reason string) (bool, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for i := range r.m.jobs {
		j := &r.m.jobs[i]
		if j.ID == id && (j.State == "" || j.State == core.JobPending) {
			now := r.m.clock()
			j.State, j.LastError, j.FinishedAt = core.JobCanceled, reason, &now
			return true, nil
		}
	}
	return false, nil
}

func slicesContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

type memLibs struct{ m *memStore }

func (r memLibs) Get(_ context.Context, id core.ID) (core.Library, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	l, ok := r.m.libs[id]
	if !ok {
		return core.Library{}, core.ErrNotFound
	}
	return l, nil
}

func (r memLibs) List(context.Context) ([]core.Library, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	var out []core.Library
	for _, l := range r.m.libs {
		out = append(out, l)
	}
	return out, nil
}

func (r memLibs) Create(_ context.Context, l *core.Library) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	if l.ID.IsZero() {
		l.ID = core.NewID()
	}
	r.m.libs[l.ID] = *l
	return nil
}

func (r memLibs) Update(ctx context.Context, l *core.Library) error { return r.Create(ctx, l) }
func (r memLibs) Delete(context.Context, core.ID) error             { panic("unused") }

type memPeople struct{ m *memStore }

func (r memPeople) Get(_ context.Context, id core.ID) (core.Person, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return r.m.people[id], nil
}

func (r memPeople) FindByName(_ context.Context, name string) (core.Person, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, p := range r.m.people {
		if strings.EqualFold(p.Name, name) {
			return p, nil
		}
	}
	return core.Person{}, core.ErrNotFound
}

func (r memPeople) Upsert(_ context.Context, people ...core.Person) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, p := range people {
		r.m.people[p.ID] = p
	}
	return nil
}

func (r memPeople) Search(context.Context, core.PersonQuery) ([]core.PersonCount, error) {
	panic("unused")
}

func (r memPeople) CreditsForItem(_ context.Context, id core.ID) ([]core.Credit, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return r.m.credits[id], nil
}

func (r memPeople) ReplaceCredits(_ context.Context, id core.ID, credits []core.Credit) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.credits[id] = credits
	return nil
}

func (r memPeople) Match(_ context.Context, name string, ids map[core.Provider]string) ([]core.Person, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	var out []core.Person
	for _, p := range r.m.people {
		for prov, id := range ids {
			if id != "" && p.ExternalIDs[prov] == id {
				out = append(out, p)
				break
			}
		}
	}
	if len(out) > 0 || core.SingleWordName(name) {
		return out, nil
	}
	for _, p := range r.m.people {
		if strings.EqualFold(p.Name, name) || slices.ContainsFunc(p.Aliases, func(a core.PersonAlias) bool { return strings.EqualFold(a.Name, name) }) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r memPeople) Merge(context.Context, core.ID, core.ID) error { panic("unused") }

type memStudios struct{ m *memStore }

func (r memStudios) Get(_ context.Context, id core.ID) (core.Studio, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	s, ok := r.m.studios[id]
	if !ok {
		return core.Studio{}, core.ErrNotFound
	}
	return s, nil
}

func (r memStudios) GetMany(_ context.Context, ids []core.ID) ([]core.Studio, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	var out []core.Studio
	for _, id := range ids {
		if s, ok := r.m.studios[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r memStudios) List(context.Context, core.StudioQuery) (core.Page[core.Studio], error) {
	panic("unused")
}

func (r memStudios) Create(_ context.Context, s *core.Studio) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.studios[s.ID] = *s
	return nil
}

func (r memStudios) Update(ctx context.Context, s *core.Studio) error { return r.Create(ctx, s) }
func (r memStudios) Delete(context.Context, core.ID) error            { panic("unused") }
func (r memStudios) Merge(context.Context, core.ID, core.ID) error    { panic("unused") }

func (r memStudios) Match(_ context.Context, ref core.StudioRef) ([]core.Studio, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	var out []core.Studio
	for _, s := range r.m.studios {
		for prov, id := range ref.ExternalIDs {
			if id != "" && s.ExternalIDs[prov] == id {
				out = append(out, s)
				break
			}
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	for _, s := range r.m.studios {
		if s.Kind == cmp.Or(ref.Kind, core.StudioGeneric) && slices.ContainsFunc(s.Names(), func(n string) bool {
			return strings.EqualFold(n, ref.Name) || ref.OriginalName != "" && strings.EqualFold(n, ref.OriginalName)
		}) {
			out = append(out, s)
		}
	}
	return out, nil
}

type memGenres struct{ m *memStore }

func (r memGenres) Get(_ context.Context, key string) (core.Genre, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	g, ok := r.m.genres[key]
	if !ok {
		return core.Genre{}, core.ErrNotFound
	}
	return g, nil
}

func (r memGenres) List(context.Context, string) ([]core.Genre, error) { panic("unused") }

func (r memGenres) Merge(_ context.Context, list ...core.Genre) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, g := range list {
		if old, ok := r.m.genres[g.Key]; ok {
			maps.Copy(old.Names, g.Names)
			old.Aliases = append(old.Aliases, g.Aliases...)
			g = old
		}
		r.m.genres[g.Key] = g
	}
	return nil
}

func (r memGenres) Replace(ctx context.Context, g *core.Genre) error { return r.Merge(ctx, *g) }
func (r memGenres) Delete(context.Context, string) error             { panic("unused") }

func (r memGenres) MatchAlias(_ context.Context, word string) ([]string, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	var out []string
	for key, g := range r.m.genres {
		if slices.ContainsFunc(append(slices.Collect(maps.Values(g.Names)), g.Aliases...), func(a string) bool { return strings.EqualFold(a, word) }) {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out, nil
}

type memCandidates struct{ m *memStore }

func (r memCandidates) Get(context.Context, core.ID) (core.MetadataCandidate, error) {
	panic("unused")
}

func (r memCandidates) List(_ context.Context, q core.CandidateQuery) (core.Page[core.MetadataCandidate], error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	list := r.m.cands[q.ItemID]
	return core.Page[core.MetadataCandidate]{Items: list, Total: len(list)}, nil
}

func (r memCandidates) ReplacePending(_ context.Context, itemID core.ID, list []core.MetadataCandidate) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.cands[itemID] = list
	return nil
}

func (r memCandidates) SetStatus(context.Context, core.ID, core.CandidateStatus) error {
	panic("unused")
}

type memAudioAnalyses struct{ m *memStore }

func (r memAudioAnalyses) Get(_ context.Context, itemID core.ID) (core.AudioAnalysis, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	a, ok := r.m.audio[itemID]
	if !ok {
		return a, core.ErrNotFound
	}
	return a, nil
}

func (r memAudioAnalyses) GetMany(_ context.Context, ids []core.ID) (map[core.ID]core.AudioAnalysis, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	out := make(map[core.ID]core.AudioAnalysis, len(ids))
	for _, id := range ids {
		if a, ok := r.m.audio[id]; ok {
			out[id] = a
		}
	}
	return out, nil
}

func (r memAudioAnalyses) Put(_ context.Context, a *core.AudioAnalysis) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.audio[a.ItemID] = *a
	return nil
}

func (r memAudioAnalyses) ListAll(_ context.Context, _ core.ID, limit int) ([]core.AudioAnalysis, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	out := make([]core.AudioAnalysis, 0, len(r.m.audio))
	for _, a := range r.m.audio {
		out = append(out, a)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (r memAudioAnalyses) Delete(_ context.Context, itemID core.ID) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	delete(r.m.audio, itemID)
	return nil
}

type memImages struct{ m *memStore }

func (r memImages) ListForOwner(_ context.Context, id core.ID) ([]core.Image, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return r.m.images[id], nil
}

func (r memImages) Get(context.Context, core.ID) (core.Image, error) { panic("unused") }

func (r memImages) ListForOwners(context.Context, []core.ID) (map[core.ID][]core.Image, error) {
	panic("unused")
}

func (r memImages) Replace(_ context.Context, id core.ID, images []core.Image) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.images[id] = images
	return nil
}

// stored returns a time as libs/store returns it: to the microsecond.
func stored(t time.Time) time.Time { return t.Truncate(time.Microsecond) }

type memLocs struct{ m *memStore }

func (r memLocs) Get(_ context.Context, id core.ID, lang string) (core.ItemLocalization, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	l, ok := r.m.locs[id][lang]
	if !ok {
		return l, core.ErrNotFound
	}
	return l, nil
}

func (r memLocs) GetMany(_ context.Context, ids []core.ID, lang string) (map[core.ID]core.ItemLocalization, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	out := map[core.ID]core.ItemLocalization{}
	for _, id := range ids {
		if l, ok := r.m.locs[id][lang]; ok {
			out[id] = l
		}
	}
	return out, nil
}

func (r memLocs) Languages(_ context.Context, id core.ID) ([]string, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return slices.Sorted(maps.Keys(r.m.locs[id])), nil
}

func (r memLocs) Put(_ context.Context, l *core.ItemLocalization) error {
	if err := l.Validate(); err != nil {
		return err
	}
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	if r.m.locs[l.ItemID] == nil {
		r.m.locs[l.ItemID] = map[string]core.ItemLocalization{}
	}
	r.m.locs[l.ItemID][l.Language] = *l
	return nil
}

type memTricks struct{ m *memStore }

func (r memTricks) Put(_ context.Context, t *core.Trickplay) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	list := slices.DeleteFunc(r.m.tricks[t.ItemID], func(o core.Trickplay) bool { return o.Width == t.Width })
	r.m.tricks[t.ItemID] = append(list, *t)
	return t.Validate()
}

func (r memTricks) List(_ context.Context, id core.ID) ([]core.Trickplay, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return slices.Clone(r.m.tricks[id]), nil
}

func (r memTricks) Delete(_ context.Context, id core.ID) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	delete(r.m.tricks, id)
	return nil
}

type memSegs struct{ m *memStore }

func (r memSegs) List(_ context.Context, id core.ID) ([]core.MediaSegment, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return slices.Clone(r.m.segs[id]), nil
}

func (r memSegs) Replace(_ context.Context, id core.ID, segs []core.MediaSegment) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.segs[id] = slices.Clone(segs)
	return nil
}

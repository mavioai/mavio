package store

import (
	"context"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/audioanalysis"
	"github.com/mavioai/mavio/libs/store/internal/ent/flowconfig"
	"github.com/mavioai/mavio/libs/store/internal/ent/item"
	"github.com/mavioai/mavio/libs/store/internal/ent/musictasteprofile"
	"github.com/mavioai/mavio/libs/store/internal/ent/playevent"
	"github.com/mavioai/mavio/libs/store/internal/ent/playqueue"
	"github.com/mavioai/mavio/libs/store/internal/ent/userlibraryentry"
)

type audioAnalyses struct{ s *Store }

func (r audioAnalyses) Get(ctx context.Context, itemID core.ID) (core.AudioAnalysis, error) {
	row, err := r.s.read.AudioAnalysis.Query().Where(audioanalysis.ItemID(itemID)).Only(ctx)
	if err != nil {
		return core.AudioAnalysis{}, mapErr(err, "get audio analysis")
	}
	return toAudioAnalysis(row), nil
}

func (r audioAnalyses) GetMany(ctx context.Context, itemIDs []core.ID) (map[core.ID]core.AudioAnalysis, error) {
	out := make(map[core.ID]core.AudioAnalysis, len(itemIDs))
	if len(itemIDs) == 0 {
		return out, nil
	}
	rows, err := r.s.read.AudioAnalysis.Query().Where(audioanalysis.ItemIDIn(itemIDs...)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "get audio analyses")
	}
	for _, row := range rows {
		a := toAudioAnalysis(row)
		out[a.ItemID] = a
	}
	return out, nil
}

func (r audioAnalyses) Put(ctx context.Context, a *core.AudioAnalysis) error {
	if err := a.Validate(); err != nil {
		return err
	}
	at := orNow(a.AnalyzedAt)
	err := r.s.write.AudioAnalysis.Create().
		SetItemID(a.ItemID).
		SetLoudnessLufs(a.LoudnessLUFS).
		SetTruePeakDbtp(a.TruePeakDBTP).
		SetFadeIn(a.FadeIn).
		SetFadeOut(a.FadeOut).
		SetBpm(a.BPM).
		SetBpmConfidence(a.BPMConfidence).
		SetMusicalKey(a.Key).
		SetKeyConfidence(a.KeyConfidence).
		SetEnergy(a.Energy).
		SetDanceability(a.Danceability).
		SetValence(a.Valence).
		SetAcousticness(a.Acousticness).
		SetWaveformPeaks(slices.Clone(a.WaveformPeaks)).
		SetFingerprint(a.Fingerprint).
		SetEmbedding(slices.Clone(a.Embedding)).
		SetEmbeddingModel(a.EmbeddingModel).
		SetAnalyzedAt(at).
		OnConflict(sql.ConflictColumns(audioanalysis.FieldItemID)).
		UpdateNewValues().
		Exec(ctx)
	if err != nil {
		return mapErr(err, "put audio analysis")
	}
	a.AnalyzedAt = at.UTC()
	return nil
}

func (r audioAnalyses) ListAll(ctx context.Context, libraryID core.ID, limit int) ([]core.AudioAnalysis, error) {
	q := r.s.read.AudioAnalysis.Query()
	if !libraryID.IsZero() {
		q = q.Where(audioanalysis.HasItemWith(item.LibraryID(libraryID)))
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows, err := q.Order(ent.Desc(audioanalysis.FieldAnalyzedAt)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list audio analyses")
	}
	out := make([]core.AudioAnalysis, len(rows))
	for i, row := range rows {
		out[i] = toAudioAnalysis(row)
	}
	return out, nil
}

func (r audioAnalyses) Delete(ctx context.Context, itemID core.ID) error {
	_, err := r.s.write.AudioAnalysis.Delete().Where(audioanalysis.ItemID(itemID)).Exec(ctx)
	return mapErr(err, "delete audio analysis")
}

func toAudioAnalysis(e *ent.AudioAnalysis) core.AudioAnalysis {
	return core.AudioAnalysis{
		ItemID:         e.ItemID,
		LoudnessLUFS:   e.LoudnessLufs,
		TruePeakDBTP:   e.TruePeakDbtp,
		FadeIn:         e.FadeIn,
		FadeOut:        e.FadeOut,
		BPM:            e.Bpm,
		BPMConfidence:  e.BpmConfidence,
		Key:            e.MusicalKey,
		KeyConfidence:  e.KeyConfidence,
		Energy:         e.Energy,
		Danceability:   e.Danceability,
		Valence:        e.Valence,
		Acousticness:   e.Acousticness,
		WaveformPeaks:  slices.Clone(e.WaveformPeaks),
		Fingerprint:    e.Fingerprint,
		Embedding:      slices.Clone(e.Embedding),
		EmbeddingModel: e.EmbeddingModel,
		AnalyzedAt:     e.AnalyzedAt.UTC(),
	}
}

type userLibraryRepo struct{ s *Store }

func (r userLibraryRepo) Add(ctx context.Context, entry *core.UserLibraryEntry) error {
	if entry.ID.IsZero() {
		entry.ID = core.NewID()
	}
	if err := entry.Validate(); err != nil {
		return err
	}
	at := orNow(entry.AddedAt)
	err := r.s.write.UserLibraryEntry.Create().
		SetID(entry.ID).
		SetUserID(entry.UserID).
		SetItemID(entry.ItemID).
		SetKind(string(entry.Kind)).
		SetPinned(entry.Pinned).
		SetAddedAt(at).
		OnConflict(sql.ConflictColumns(userlibraryentry.FieldUserID, userlibraryentry.FieldItemID)).
		Update(func(u *ent.UserLibraryEntryUpsert) {
			u.SetPinned(entry.Pinned)
		}).
		Exec(ctx)
	if err != nil {
		return mapErr(err, "add user library entry")
	}
	row, err := r.s.read.UserLibraryEntry.Query().
		Where(userlibraryentry.UserID(entry.UserID), userlibraryentry.ItemID(entry.ItemID)).Only(ctx)
	if err != nil {
		return mapErr(err, "reload user library entry")
	}
	*entry = toUserLibraryEntry(row)
	return nil
}

func (r userLibraryRepo) Remove(ctx context.Context, userID, itemID core.ID) error {
	_, err := r.s.write.UserLibraryEntry.Delete().
		Where(userlibraryentry.UserID(userID), userlibraryentry.ItemID(itemID)).Exec(ctx)
	return mapErr(err, "remove user library entry")
}

func (r userLibraryRepo) Has(ctx context.Context, userID, itemID core.ID) (bool, error) {
	ok, err := r.s.read.UserLibraryEntry.Query().
		Where(userlibraryentry.UserID(userID), userlibraryentry.ItemID(itemID)).Exist(ctx)
	return ok, mapErr(err, "check user library entry")
}

func (r userLibraryRepo) List(ctx context.Context, userID core.ID, kind core.ItemKind, limit, offset int) ([]core.UserLibraryEntry, int, error) {
	q := r.s.read.UserLibraryEntry.Query().Where(userlibraryentry.UserID(userID))
	if kind != "" {
		q = q.Where(userlibraryentry.Kind(string(kind)))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, mapErr(err, "count user library entries")
	}
	q = q.Order(ent.Desc(userlibraryentry.FieldPinned), ent.Desc(userlibraryentry.FieldAddedAt))
	if offset > 0 {
		q = q.Offset(offset)
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, 0, mapErr(err, "list user library entries")
	}
	out := make([]core.UserLibraryEntry, len(rows))
	for i, row := range rows {
		out[i] = toUserLibraryEntry(row)
	}
	return out, total, nil
}

func (r userLibraryRepo) SetPinned(ctx context.Context, userID, itemID core.ID, pinned bool) error {
	n, err := r.s.write.UserLibraryEntry.Update().
		Where(userlibraryentry.UserID(userID), userlibraryentry.ItemID(itemID)).
		SetPinned(pinned).
		Save(ctx)
	if err != nil {
		return mapErr(err, "pin user library entry")
	}
	if n == 0 {
		return core.ErrNotFound
	}
	return nil
}

func toUserLibraryEntry(e *ent.UserLibraryEntry) core.UserLibraryEntry {
	return core.UserLibraryEntry{
		ID:      e.ID,
		UserID:  e.UserID,
		ItemID:  e.ItemID,
		Kind:    core.ItemKind(e.Kind),
		Pinned:  e.Pinned,
		AddedAt: e.AddedAt.UTC(),
	}
}

type playEventsRepo struct{ s *Store }

func (r playEventsRepo) Add(ctx context.Context, ev *core.PlayEvent) error {
	if ev.ID.IsZero() {
		ev.ID = core.NewID()
	}
	if err := ev.Validate(); err != nil {
		return err
	}
	at := orNow(ev.PlayedAt)
	src := ev.Source
	if src == "" {
		src = "library"
	}
	b := r.s.write.PlayEvent.Create().
		SetID(ev.ID).
		SetUserID(ev.UserID).
		SetItemID(ev.ItemID).
		SetArtistName(ev.ArtistName).
		SetPlayedAt(at).
		SetDurationPlayed(ev.DurationPlayed).
		SetTrackDuration(ev.TrackDuration).
		SetCompleted(ev.Completed).
		SetSource(src).
		SetScrobbled(ev.Scrobbled)
	if !ev.AlbumID.IsZero() {
		b.SetAlbumID(ev.AlbumID)
	}
	row, err := b.Save(ctx)
	if err != nil {
		return mapErr(err, "add play event")
	}
	*ev = toPlayEvent(row)
	return nil
}

func (r playEventsRepo) List(ctx context.Context, q core.PlayEventQuery) ([]core.PlayEvent, int, error) {
	eq := r.s.read.PlayEvent.Query()
	if !q.UserID.IsZero() {
		eq = eq.Where(playevent.UserID(q.UserID))
	}
	if !q.ItemID.IsZero() {
		eq = eq.Where(playevent.ItemID(q.ItemID))
	}
	if q.Since != nil {
		eq = eq.Where(playevent.PlayedAtGTE(*q.Since))
	}
	if q.Until != nil {
		eq = eq.Where(playevent.PlayedAtLTE(*q.Until))
	}
	total, err := eq.Clone().Count(ctx)
	if err != nil {
		return nil, 0, mapErr(err, "count play events")
	}
	eq = eq.Order(ent.Desc(playevent.FieldPlayedAt), ent.Desc(playevent.FieldID))
	if q.Offset > 0 {
		eq = eq.Offset(q.Offset)
	}
	if q.Limit > 0 {
		eq = eq.Limit(q.Limit)
	}
	rows, err := eq.All(ctx)
	if err != nil {
		return nil, 0, mapErr(err, "list play events")
	}
	out := make([]core.PlayEvent, len(rows))
	for i, row := range rows {
		out[i] = toPlayEvent(row)
	}
	return out, total, nil
}

func (r playEventsRepo) MarkScrobbled(ctx context.Context, ids ...core.ID) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.s.write.PlayEvent.Update().
		Where(playevent.IDIn(ids...)).
		SetScrobbled(true).
		Save(ctx)
	return mapErr(err, "mark play events scrobbled")
}

func toPlayEvent(e *ent.PlayEvent) core.PlayEvent {
	out := core.PlayEvent{
		ID:             e.ID,
		UserID:         e.UserID,
		ItemID:         e.ItemID,
		ArtistName:     e.ArtistName,
		PlayedAt:       e.PlayedAt.UTC(),
		DurationPlayed: e.DurationPlayed,
		TrackDuration:  e.TrackDuration,
		Completed:      e.Completed,
		Source:         e.Source,
		Scrobbled:      e.Scrobbled,
	}
	if e.AlbumID != nil {
		out.AlbumID = *e.AlbumID
	}
	return out
}

type playQueuesRepo struct{ s *Store }

func (r playQueuesRepo) Get(ctx context.Context, userID core.ID, deviceID string) (core.PlayQueue, error) {
	row, err := r.s.read.PlayQueue.Query().
		Where(playqueue.UserID(userID), playqueue.DeviceID(deviceID)).Only(ctx)
	if err != nil {
		return core.PlayQueue{}, mapErr(err, "get play queue")
	}
	return toPlayQueue(row), nil
}

func (r playQueuesRepo) GetLatest(ctx context.Context, userID core.ID) (core.PlayQueue, error) {
	row, err := r.s.read.PlayQueue.Query().
		Where(playqueue.UserID(userID)).
		Order(ent.Desc(playqueue.FieldUpdatedAt)).First(ctx)
	if err != nil {
		return core.PlayQueue{}, mapErr(err, "get latest play queue")
	}
	return toPlayQueue(row), nil
}

func (r playQueuesRepo) Put(ctx context.Context, q *core.PlayQueue) error {
	if q.ID.IsZero() {
		q.ID = core.NewID()
	}
	if err := q.Validate(); err != nil {
		return err
	}
	now := orNow(q.UpdatedAt)
	err := r.s.write.PlayQueue.Create().
		SetID(q.ID).
		SetUserID(q.UserID).
		SetDeviceID(q.DeviceID).
		SetItemIds(slices.Clone(q.ItemIDs)).
		SetCurrentIndex(q.CurrentIndex).
		SetPosition(q.Position).
		SetShuffle(q.Shuffle).
		SetRepeatMode(string(q.Repeat)).
		SetUpdatedAt(now).
		OnConflict(sql.ConflictColumns(playqueue.FieldUserID, playqueue.FieldDeviceID)).
		Update(func(u *ent.PlayQueueUpsert) {
			u.UpdateItemIds()
			u.UpdateCurrentIndex()
			u.UpdatePosition()
			u.UpdateShuffle()
			u.UpdateRepeatMode()
			u.UpdateUpdatedAt()
		}).
		Exec(ctx)
	if err != nil {
		return mapErr(err, "put play queue")
	}
	got, err := r.Get(ctx, q.UserID, q.DeviceID)
	if err != nil {
		return err
	}
	*q = got
	return nil
}

func (r playQueuesRepo) Delete(ctx context.Context, userID core.ID, deviceID string) error {
	_, err := r.s.write.PlayQueue.Delete().
		Where(playqueue.UserID(userID), playqueue.DeviceID(deviceID)).Exec(ctx)
	return mapErr(err, "delete play queue")
}

func toPlayQueue(e *ent.PlayQueue) core.PlayQueue {
	return core.PlayQueue{
		ID:           e.ID,
		UserID:       e.UserID,
		DeviceID:     e.DeviceID,
		ItemIDs:      slices.Clone(e.ItemIds),
		CurrentIndex: e.CurrentIndex,
		Position:     e.Position,
		Shuffle:      e.Shuffle,
		Repeat:       core.RepeatMode(e.RepeatMode),
		UpdatedAt:    e.UpdatedAt.UTC(),
	}
}

type flowsRepo struct{ s *Store }

func (r flowsRepo) Get(ctx context.Context, id core.ID) (core.FlowConfig, error) {
	row, err := r.s.read.FlowConfig.Get(ctx, id)
	if err != nil {
		return core.FlowConfig{}, mapErr(err, "get flow "+id.String())
	}
	return toFlowConfig(row), nil
}

func (r flowsRepo) ListForUser(ctx context.Context, userID core.ID) ([]core.FlowConfig, error) {
	rows, err := r.s.read.FlowConfig.Query().
		Where(flowconfig.UserID(userID)).
		Order(ent.Desc(flowconfig.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list flows")
	}
	out := make([]core.FlowConfig, len(rows))
	for i, row := range rows {
		out[i] = toFlowConfig(row)
	}
	return out, nil
}

func (r flowsRepo) ListDue(ctx context.Context, now time.Time) ([]core.FlowConfig, error) {
	rows, err := r.s.read.FlowConfig.Query().
		Where(
			flowconfig.Enabled(true),
			flowconfig.Or(flowconfig.NextRotateAtIsNil(), flowconfig.NextRotateAtLTE(now)),
		).
		Order(ent.Asc(flowconfig.FieldNextRotateAt)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list due flows")
	}
	out := make([]core.FlowConfig, len(rows))
	for i, row := range rows {
		out[i] = toFlowConfig(row)
	}
	return out, nil
}

func (r flowsRepo) Put(ctx context.Context, f *core.FlowConfig) error {
	if f.ID.IsZero() {
		f.ID = core.NewID()
	}
	if err := f.Validate(); err != nil {
		return err
	}
	now := time.Now().UTC()
	created := orNow(f.CreatedAt)
	b := r.s.write.FlowConfig.Create().
		SetID(f.ID).
		SetUserID(f.UserID).
		SetName(f.Name).
		SetSeedKind(string(f.SeedKind)).
		SetSeedValue(f.SeedValue).
		SetTargetCount(f.TargetCount).
		SetRotateEveryHours(f.RotateEveryHours).
		SetDownloadBudgetMB(f.DownloadBudgetMB).
		SetEnabled(f.Enabled).
		SetNillableLastRotatedAt(utcPtr(f.LastRotatedAt)).
		SetNillableNextRotateAt(utcPtr(f.NextRotateAt)).
		SetCreatedAt(created).
		SetUpdatedAt(now)
	if !f.LibraryID.IsZero() {
		b.SetLibraryID(f.LibraryID)
	}
	if !f.PlaylistID.IsZero() {
		b.SetPlaylistID(f.PlaylistID)
	}
	err := b.OnConflict(sql.ConflictColumns(flowconfig.FieldID)).
		UpdateNewValues().
		Exec(ctx)
	if err != nil {
		return mapErr(err, "put flow")
	}
	got, err := r.Get(ctx, f.ID)
	if err != nil {
		return err
	}
	*f = got
	return nil
}

func (r flowsRepo) Delete(ctx context.Context, id core.ID) error {
	return mapErr(r.s.write.FlowConfig.DeleteOneID(id).Exec(ctx), "delete flow")
}

func toFlowConfig(e *ent.FlowConfig) core.FlowConfig {
	out := core.FlowConfig{
		ID:               e.ID,
		UserID:           e.UserID,
		Name:             e.Name,
		SeedKind:         core.FlowSeedKind(e.SeedKind),
		SeedValue:        e.SeedValue,
		TargetCount:      e.TargetCount,
		RotateEveryHours: e.RotateEveryHours,
		DownloadBudgetMB: e.DownloadBudgetMB,
		Enabled:          e.Enabled,
		LastRotatedAt:    utcPtr(e.LastRotatedAt),
		NextRotateAt:     utcPtr(e.NextRotateAt),
		CreatedAt:        e.CreatedAt.UTC(),
		UpdatedAt:        e.UpdatedAt.UTC(),
	}
	if e.LibraryID != nil {
		out.LibraryID = *e.LibraryID
	}
	if e.PlaylistID != nil {
		out.PlaylistID = *e.PlaylistID
	}
	return out
}

type musicTasteRepo struct{ s *Store }

func (r musicTasteRepo) Get(ctx context.Context, userID core.ID) (core.MusicTasteProfile, error) {
	row, err := r.s.read.MusicTasteProfile.Query().Where(musictasteprofile.UserID(userID)).Only(ctx)
	if err != nil {
		return core.MusicTasteProfile{}, mapErr(err, "get music taste profile")
	}
	return core.MusicTasteProfile{
		UserID:     row.UserID,
		TopGenres:  slices.Clone(row.TopGenres),
		Groups:     slices.Clone(row.Groups),
		ComputedAt: row.ComputedAt.UTC(),
	}, nil
}

func (r musicTasteRepo) Put(ctx context.Context, p *core.MusicTasteProfile) error {
	if p.UserID.IsZero() {
		return core.ErrInvalid
	}
	at := orNow(p.ComputedAt)
	err := r.s.write.MusicTasteProfile.Create().
		SetUserID(p.UserID).
		SetTopGenres(slices.Clone(p.TopGenres)).
		SetGroups(slices.Clone(p.Groups)).
		SetComputedAt(at).
		OnConflict(sql.ConflictColumns(musictasteprofile.FieldUserID)).
		UpdateNewValues().
		Exec(ctx)
	if err != nil {
		return mapErr(err, "put music taste profile")
	}
	p.ComputedAt = at.UTC()
	return nil
}

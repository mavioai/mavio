package store_test

import (
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store"
)

func TestMusicRepositories(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()

		u := core.User{Name: "listener", Kind: core.UserAdmin, MusicLibraryScope: core.MusicScopePersonal}
		if err := s.Users().Create(ctx, &u); err != nil {
			t.Fatalf("Users().Create: %v", err)
		}
		if got, err := s.Users().Get(ctx, u.ID); err != nil || got.MusicLibraryScope != core.MusicScopePersonal {
			t.Fatalf("User.MusicLibraryScope = %q, err = %v", got.MusicLibraryScope, err)
		}

		lib := core.Library{Name: "Music", Kind: core.LibraryMusic, Paths: []string{"/music"}}
		if err := s.Libraries().Create(ctx, &lib); err != nil {
			t.Fatalf("Libraries().Create: %v", err)
		}

		album := core.Item{
			ID:             core.NewID(),
			LibraryID:      lib.ID,
			Kind:           core.KindMusicAlbum,
			Name:           "叶惠美",
			ReleaseType:    "album",
			ReleaseEdition: "2003 Original",
			CatalogNumber:  "ALFA-001",
			Popularity:     92.5,
			Palette: &core.CoverPalette{
				Dominant:     "#1a2b3c",
				DarkSurface:  "#0d141c",
				LightSurface: "#eef2f6",
				Accent:       "#4ea1ff",
			},
			DateAdded: time.Now(),
		}
		track := core.Item{
			ID:        core.NewID(),
			LibraryID: lib.ID,
			ParentID:  album.ID,
			Kind:      core.KindTrack,
			Name:      "晴天",
			Album:     "叶惠美",
			Artists:   []string{"周杰伦"},
			ISRC:      "TWK970300403",
			DateAdded: time.Now(),
		}
		if err := s.Items().Upsert(ctx, album, track); err != nil {
			t.Fatalf("Items().Upsert: %v", err)
		}
		gotAlbum, err := s.Items().Get(ctx, album.ID)
		if err != nil || gotAlbum.ReleaseType != "album" || gotAlbum.Palette == nil || gotAlbum.Palette.Accent != "#4ea1ff" {
			t.Fatalf("Get(album) = %+v, err=%v", gotAlbum, err)
		}

		// CUE slice on MediaSource.
		src := core.MediaSource{
			ID:       core.NewID(),
			ItemID:   track.ID,
			Path:     "/music/album.flac",
			Duration: 4*time.Minute + 29*time.Second,
			CueStart: 9*time.Minute + 20*time.Second,
			CueEnd:   13*time.Minute + 49*time.Second,
		}
		if err := s.MediaSources().Replace(ctx, track.ID, []core.MediaSource{src}); err != nil {
			t.Fatalf("MediaSources().Replace: %v", err)
		}
		gotSrcs, err := s.MediaSources().ListForItem(ctx, track.ID)
		if err != nil || len(gotSrcs) != 1 || gotSrcs[0].CueStart != src.CueStart || gotSrcs[0].CueEnd != src.CueEnd {
			t.Fatalf("ListForItem = %+v, err=%v", gotSrcs, err)
		}

		// AudioAnalysis.
		aa := core.AudioAnalysis{
			ItemID:        track.ID,
			LoudnessLUFS:  -12.4,
			TruePeakDBTP:  -0.8,
			FadeIn:        300 * time.Millisecond,
			FadeOut:       4*time.Minute + 20*time.Second,
			BPM:           74.5,
			BPMConfidence: 0.88,
			Key:           "G major",
			Energy:        0.58,
			Valence:       0.64,
			WaveformPeaks: []uint8{10, 40, 200, 120},
			Fingerprint:   "abc123",
			Embedding:     []float32{0.1, 0.2, 0.3},
		}
		if err := s.AudioAnalyses().Put(ctx, &aa); err != nil {
			t.Fatalf("AudioAnalyses().Put: %v", err)
		}
		gotAA, err := s.AudioAnalyses().Get(ctx, track.ID)
		if err != nil || gotAA.Key != "G major" || len(gotAA.WaveformPeaks) != 4 || len(gotAA.Embedding) != 3 {
			t.Fatalf("AudioAnalyses().Get = %+v, err=%v", gotAA, err)
		}

		// UserLibraryEntry.
		entry := core.UserLibraryEntry{UserID: u.ID, ItemID: album.ID, Kind: core.KindMusicAlbum}
		if err := s.UserLibrary().Add(ctx, &entry); err != nil {
			t.Fatalf("UserLibrary().Add: %v", err)
		}
		if err := s.UserLibrary().SetPinned(ctx, u.ID, album.ID, true); err != nil {
			t.Fatalf("UserLibrary().SetPinned: %v", err)
		}
		entries, total, err := s.UserLibrary().List(ctx, u.ID, core.KindMusicAlbum, 10, 0)
		if err != nil || total != 1 || !entries[0].Pinned {
			t.Fatalf("UserLibrary().List = %+v total=%d err=%v", entries, total, err)
		}

		// PlayEvent.
		ev := core.PlayEvent{
			UserID:         u.ID,
			ItemID:         track.ID,
			AlbumID:        album.ID,
			ArtistName:     "周杰伦",
			DurationPlayed: 4 * time.Minute,
			TrackDuration:  4*time.Minute + 29*time.Second,
			Completed:      true,
			Source:         "library",
		}
		if err := s.PlayEvents().Add(ctx, &ev); err != nil {
			t.Fatalf("PlayEvents().Add: %v", err)
		}
		if err := s.PlayEvents().MarkScrobbled(ctx, ev.ID); err != nil {
			t.Fatalf("PlayEvents().MarkScrobbled: %v", err)
		}
		evs, evTotal, err := s.PlayEvents().List(ctx, core.PlayEventQuery{UserID: u.ID, Limit: 10})
		if err != nil || evTotal != 1 || !evs[0].Scrobbled {
			t.Fatalf("PlayEvents().List = %+v total=%d err=%v", evs, evTotal, err)
		}

		// PlayQueue.
		pq := core.PlayQueue{
			UserID:       u.ID,
			DeviceID:     "web-browser",
			ItemIDs:      []core.ID{track.ID},
			CurrentIndex: 0,
			Position:     42 * time.Second,
			Shuffle:      true,
			Repeat:       core.RepeatAll,
		}
		if err := s.PlayQueues().Put(ctx, &pq); err != nil {
			t.Fatalf("PlayQueues().Put: %v", err)
		}
		gotPQ, err := s.PlayQueues().GetLatest(ctx, u.ID)
		if err != nil || len(gotPQ.ItemIDs) != 1 || gotPQ.Position != 42*time.Second || !gotPQ.Shuffle {
			t.Fatalf("PlayQueues().GetLatest = %+v err=%v", gotPQ, err)
		}

		// FlowConfig.
		fc := core.FlowConfig{
			UserID:           u.ID,
			LibraryID:        lib.ID,
			Name:             "Mandopop Chill",
			SeedKind:         core.FlowSeedGenre,
			SeedValue:        "Mandopop",
			TargetCount:      20,
			RotateEveryHours: 24,
			DownloadBudgetMB: 300,
			Enabled:          true,
		}
		if err := s.Flows().Put(ctx, &fc); err != nil {
			t.Fatalf("Flows().Put: %v", err)
		}
		due, err := s.Flows().ListDue(ctx, time.Now())
		if err != nil || len(due) != 1 || due[0].Name != "Mandopop Chill" {
			t.Fatalf("Flows().ListDue = %+v err=%v", due, err)
		}

		// MusicTasteProfile.
		tp := core.MusicTasteProfile{
			UserID:    u.ID,
			TopGenres: []string{"Mandopop", "Dream Pop"},
			Groups:    []core.TasteGroup{{ID: "g1", Name: "Late Night Acoustic", MeanBPM: 82}},
		}
		if err := s.MusicTaste().Put(ctx, &tp); err != nil {
			t.Fatalf("MusicTaste().Put: %v", err)
		}
		gotTP, err := s.MusicTaste().Get(ctx, u.ID)
		if err != nil || len(gotTP.Groups) != 1 || gotTP.Groups[0].Name != "Late Night Acoustic" {
			t.Fatalf("MusicTaste().Get = %+v err=%v", gotTP, err)
		}
	})
}

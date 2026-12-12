package rpc

import (
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

func TestTranslatedSubtitles(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	lib := core.Library{ID: core.NewID(), Name: "Films", Kind: core.LibraryMovies, Paths: []string{t.TempDir()}}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	it := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Film", Path: "/f.mkv"}
	if err := db.Items().Upsert(ctx, it); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour)
	for i, e := range []core.SubtitleHistoryEvent{
		// Translated, then translated again by another translator.
		{Action: core.SubtitleTranslated, Path: "/f.fr.srt", Translation: &core.SubtitleTranslationRecord{Credit: "Old"}},
		{Action: core.SubtitleTranslated, Path: "/f.fr.srt", Translation: &core.SubtitleTranslationRecord{Credit: "DeepSeek: V4"}},
		// Translated, then synchronized.
		{
			Action: core.SubtitleTranslated, Path: "/f.de.srt", Translation: &core.SubtitleTranslationRecord{},
			// Recorded before translations recorded their credit.
			Description: "ja subtitles translated to zh-Hans with DeepSeek: DeepSeek V4 Flash Latest.",
		},
		{Action: core.SubtitleSynced, Path: "/f.de.srt"},
		// Translated, then replaced by a download.
		{Action: core.SubtitleTranslated, Path: "/f.es.srt", Translation: &core.SubtitleTranslationRecord{Credit: "Old"}},
		{Action: core.SubtitleDownloaded, Path: "/f.es.srt", Provider: "p/x"},
	} {
		e.ID, e.ItemID, e.Date, e.Language = core.NewID(), it.ID, start.Add(time.Duration(i)*time.Minute), core.SubtitleLanguage{Language: "fr"}
		if err := db.SubtitleHistory().Add(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	got := NewPlaybackService(nil, db).translatedSubtitles(ctx, it.ID)
	for p, want := range map[string]string{
		"/f.fr.srt": "DeepSeek: V4",
		"/f.de.srt": "DeepSeek: DeepSeek V4 Flash Latest",
		"/f.es.srt": "",
		"/f.it.srt": "",
	} {
		if r := got[p]; r.Credit != want {
			t.Errorf("translated[%s] got = %q, want = %q", p, r.Credit, want)
		}
	}
}

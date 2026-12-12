package subtitles

import (
	"path"
	"reflect"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// TestSeriesKnowledge checks that an episode's translation goes on with
// the glossaries of the series' other episodes and the summary of the
// episode before it.
func TestSeriesKnowledge(t *testing.T) {
	e := newEnv(t)
	series := core.Item{
		ID: core.NewID(), LibraryID: e.lib.ID, Kind: core.KindSeries, Name: "Show", Overview: "A chemistry teacher cooks.",
		Path: path.Join(e.dir, "Show"),
	}
	if err := e.db.Items().Upsert(e.ctx, series); err != nil {
		t.Fatal(err)
	}
	episodes := make([]core.Item, 3)
	for i := range episodes {
		season, number := 1, i+1
		episodes[i] = core.Item{
			ID: core.NewID(), LibraryID: e.lib.ID, Kind: core.KindEpisode, Name: "Episode", ParentID: series.ID,
			ParentIndexNumber: &season, IndexNumber: &number, Path: path.Join(e.dir, "Show", "e"+string(rune('1'+i))+".mkv"),
		}
		if i == 1 {
			episodes[i].Overview = "Walter meets Jesse."
		}
	}
	if err := e.db.Items().Upsert(e.ctx, episodes...); err != nil {
		t.Fatal(err)
	}
	add := func(ep core.Item, lang, summary string, terms ...core.SubtitleGlossaryTerm) {
		t.Helper()
		if err := e.db.SubtitleHistory().Add(e.ctx, core.SubtitleHistoryEvent{
			ID: core.NewID(), Action: core.SubtitleTranslated, ItemID: ep.ID, ParentID: series.ID, Date: time.Now(),
			Language: core.SubtitleLanguage{Language: lang}, Translation: &core.SubtitleTranslationRecord{Glossary: terms, Summary: summary},
		}); err != nil {
			t.Fatal(err)
		}
	}
	add(episodes[0], "fr", "Walter falls ill.", core.SubtitleGlossaryTerm{Source: "Walter", Target: "Walter"})
	add(episodes[2], "fr", "Jesse runs.", core.SubtitleGlossaryTerm{Source: "Jesse", Target: "Jessé"}, core.SubtitleGlossaryTerm{Source: "Walter", Target: "Gauthier"})
	add(episodes[0], "de", "Walter wird krank.", core.SubtitleGlossaryTerm{Source: "Skyler", Target: "Skyla"})

	tg := &target{item: episodes[1], owner: series, series: &series}
	k := e.rt.seriesKnowledge(e.ctx, tg, "fr")
	want := []core.SubtitleGlossaryTerm{{Source: "Jesse", Target: "Jessé"}, {Source: "Walter", Target: "Gauthier"}}
	if !reflect.DeepEqual(k.terms, want) || k.previous != "Walter falls ill." {
		t.Errorf("seriesKnowledge = %+v, want = the newest glossaries' terms %v and the first episode's summary", k, want)
	}
	if got, want := background(tg, k.previous), "The series: A chemistry teacher cooks.\nThis episode: Walter meets Jesse.\n"+
		"What happened by the end of the episode before: Walter falls ill."; got != want {
		t.Errorf("background = %q, want = %q", got, want)
	}
	if k := e.rt.seriesKnowledge(e.ctx, &target{item: e.movie, owner: e.movie}, "fr"); k.terms != nil || k.previous != "" {
		t.Errorf("seriesKnowledge of a movie = %+v, want none", k)
	}
}

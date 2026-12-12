package subtitles

import (
	"encoding/json"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

func TestSceneEnd(t *testing.T) {
	const s = time.Second
	items := make([]*cueItem, 10)
	at := time.Duration(0)
	for i := range items {
		gap := s
		if i == 7 {
			gap = 10 * s
		}
		at += gap
		items[i] = &cueItem{start: at, end: at + s}
		at += s
	}
	for _, c := range []struct{ start, size, want int }{
		{0, 9, 7}, // at the long pause before the eighth cue
		{0, 5, 5}, // no pause stands out: as long as it may be
		{7, 9, 10},
	} {
		if got := sceneEnd(items, c.start, c.size); got != c.want {
			t.Errorf("sceneEnd(%d, %d) = %d, want = %d", c.start, c.size, got, c.want)
		}
	}
}

func TestTranslateGlossary(t *testing.T) {
	e := newEnv(t)
	neo := core.Person{ID: core.NewID(), Name: "Keanu Reeves"}
	if err := e.db.People().Upsert(e.ctx, neo); err != nil {
		t.Fatal(err)
	}
	if err := e.db.People().ReplaceCredits(e.ctx, e.movie.ID, []core.Credit{
		{ItemID: e.movie.ID, PersonID: neo.ID, Kind: core.CreditActor, Role: "Neo"},
	}); err != nil {
		t.Fatal(err)
	}
	ai := &fakeAI{}
	e.rt.AI = func() (pluginv1connect.AiGatewayServiceClient, bool) { return ai, true }
	ts := &e.s.Translation
	ts.Translator, ts.RetryDelay, ts.Batch = "ai/p/m", 0, true
	en, err := e.rt.Upload(e.ctx, e.movie.ID, []byte("1\n00:00:01,000 --> 00:00:02,000\nHi Neo\n"), "srt", core.SubtitleLanguage{Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	ai.answer = func(req *pluginv1.CompleteAiRequest) (string, error) {
		if strings.Contains(req.GetOutputSchema(), "terms") {
			return `{"terms":[{"source":"Neo","target":"Néo"},{"source":"Keanu Reeves","target":"Keanu Reeves"}]}`, nil
		}
		var batch []batchItem
		if err := json.Unmarshal([]byte(req.GetMessages()[len(req.GetMessages())-1].GetText()), &batch); err != nil {
			return "", err
		}
		return `{"translations":[{"position":1,"line":"Salut Néo"}]}`, nil
	}
	ev, err := e.rt.Translate(e.ctx, TranslatePayload{ItemID: e.movie.ID, Path: en, Language: core.SubtitleLanguage{Language: "fr"}})
	if err != nil {
		t.Fatal(err)
	}
	reqs := ai.take()
	if len(reqs) != 2 || reqs[0].GetMessages()[0].GetText() != "The Matrix\nKeanu Reeves\nNeo" {
		t.Fatalf("requests = %v, want the glossary of the title and cast, then the batch", reqs)
	}
	if sys := reqs[1].GetSystem(); !strings.Contains(sys, "Neo → Néo") {
		t.Errorf("batch's instructions = %q, want the glossary", sys)
	}
	if got, want := e.file(path.Base(ev.Path)), "1\n00:00:01,000 --> 00:00:02,000\nSalut Néo\n\n"; got != want {
		t.Errorf("translation = %q, want = %q", got, want)
	}
}

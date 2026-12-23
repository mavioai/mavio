package subtitles

import (
	"strings"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/subtitle"
)

func TestProofreadTranscription(t *testing.T) {
	e := newEnv(t)
	var sawPrompt string
	ai := &fakeAI{
		answer: func(req *pluginv1.CompleteAiRequest) (string, error) {
			sawPrompt = req.GetSystem() + "\n" + req.GetMessages()[0].GetText()
			return `{"fixes":[{"index":2,"text":"お二人とも人妻です"},{"index":99,"text":"ignored"}]}`, nil
		},
	}
	e.rt.AI = func() (pluginv1connect.AiGatewayServiceClient, bool) { return ai, true }
	e.s.Translation.Translator = "ai/p/m"
	tgt := &target{item: e.movie, owner: e.movie}
	cues := []subtitle.Cue{
		{Index: 1, Start: time.Second, End: 2 * time.Second, Text: "はじめまして"},
		{Index: 2, Start: 3 * time.Second, End: 5 * time.Second, Text: "お二人とも一妻です"},
		{Index: 3, Start: 6 * time.Second, End: 7 * time.Second, Text: "はい"},
	}
	prog := e.rt.progressOf(core.NewID(), nil)
	got := e.rt.proofreadTranscription(e.ctx, tgt, "ja", cues, prog, &e.s)
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want = 3", len(got))
	}
	if got[0].Text != "はじめまして" || got[1].Text != "お二人とも人妻です" || got[2].Text != "はい" {
		t.Errorf("got = [%q, %q, %q], want = [はじめまして, お二人とも人妻です, はい]", got[0].Text, got[1].Text, got[2].Text)
	}
	if !strings.Contains(sawPrompt, "Japanese") || !strings.Contains(sawPrompt, "2: お二人とも一妻です") {
		t.Errorf("prompt missing expected context: %s", sawPrompt)
	}
	if prog.Proofread.Finished == nil || prog.Proofread.Done != 1 || prog.Proofread.Total != 1 {
		t.Errorf("progress = %+v, want finished 1/1", prog.Proofread)
	}
}

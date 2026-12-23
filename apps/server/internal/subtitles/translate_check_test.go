package subtitles

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestCheckTranslation(t *testing.T) {
	tr := &translation{
		source: "ja", target: "zh-Hans", s: &core.SubtitleTranslationSettings{},
		terms: []glossaryTerm{{Source: "愛弓りょう", Target: "爱弓凉"}},
	}
	for _, c := range []struct {
		line, translated string
		wrong            bool
	}{
		{"はい", "是的", false},
		{"はい", "はい", true},
		{"会長", "会长", false},
		// Kanji alone may read the same in Chinese.
		{"先生", "先生", false},
		{"OK", "OK", false},
		{"じゃあお願いします", "原作・HGTラボ 那就拜托了", true},
		{"はい", "好的，我正在为您翻译。以下是翻译结果：", true},
		{"ご", "爱弓凉", true},
		{"愛弓りょうさん", "爱弓凉小姐", false},
		{"DVDを見た", "看了DVD", false},
		// A line of a few kanji may read the same in Chinese.
		{"東京", "東京", false},
	} {
		why := tr.checkTranslation(&cueItem{lines: []string{c.line}}, c.translated, 0)
		if (why != "") != c.wrong {
			t.Errorf("checkTranslation(%q, %q) = %q, want wrong = %v", c.line, c.translated, why, c.wrong)
		}
	}
	// A language of the Latin script left as it is is not told apart
	// from a line that reads the same.
	tr.source, tr.target = "en", "ru"
	if why := tr.checkTranslation(&cueItem{lines: []string{"Hello"}}, "Hello", 0); why == "" {
		t.Error(`checkTranslation(en "Hello" to ru "Hello") = "", want it left untranslated`)
	}
}

// TestTranslateBatchRetranslates checks that a batch's cues translated
// wrongly are asked for again, told why, and kept when still wrong; and
// that the batch's summary goes on to the next batch.
func TestTranslateBatchRetranslates(t *testing.T) {
	s := core.DefaultSubtitleSettings().Translation
	s.RetryDelay, s.MaxBatchSize = 0, 3
	var requests []*pluginv1.CompleteAiRequest
	answer := func(_ context.Context, req *pluginv1.CompleteAiRequest) (string, error) {
		requests = append(requests, req)
		msgs := req.GetMessages()
		last := msgs[len(msgs)-1].GetText()
		var batch []batchItem
		_ = json.Unmarshal([]byte(last[strings.Index(last, "["):]), &batch)
		retry := strings.HasPrefix(last, "The translations of these lines were wrong")
		for i, b := range batch {
			switch {
			case b.Line == "はい" && !retry:
				batch[i].Line = "好的，我正在为您翻译。以下是翻译结果："
			case b.Line == "はい":
				batch[i].Line = "是的"
			case b.Line == "えっ":
				batch[i].Line = "えっ"
			default:
				batch[i].Line = "译" + b.Line
			}
		}
		out, _ := json.Marshal(batchReply{Translations: batch, Summary: "摘要" + string(rune('0'+len(requests)))})
		return string(out), nil
	}
	ai := &scriptedAI{answer: answer}
	c := chained{translator: &translator{name: "ai/p/m", credit: "M", ai: ai, provider: "p", model: "m"}, source: "ja", target: "zh-Hans"}
	items := []*cueItem{cue(1, "はい"), cue(2, "えっ"), cue(3, "会長"), cue(4, "先生")}
	tr := &translation{
		r: &Runtime{}, s: &s, source: "ja", target: "zh-Hans", candidates: []chained{c}, transcribed: true,
		logger: slog.New(slog.DiscardHandler), items: items, record: &core.SubtitleTranslationRecord{},
	}
	if err := tr.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 {
		t.Fatalf("requests = %d, want 3: a batch, its wrong cues again, the next batch", len(requests))
	}
	if sys := requests[0].GetSystem(); !strings.Contains(sys, "Speech recognition wrote these lines") {
		t.Errorf("system prompt = %q, want the transcription's instructions", sys)
	}
	again := requests[1].GetMessages()
	if last := again[len(again)-1].GetText(); !strings.Contains(last, "position 1: it is far longer") ||
		!strings.Contains(last, "position 2: it was left untranslated") || strings.Contains(last, "会長") {
		t.Errorf("retranslation = %q, want only the wrong cues, told why", last)
	}
	if first := requests[2].GetMessages()[0].GetText(); first != "What has happened so far, for context only:\n摘要1" {
		t.Errorf("next batch's first message = %q, want the summary so far", first)
	}
	if tr.record.Retranslated != 2 || tr.record.Kept != 1 {
		t.Errorf("record = %d translated again, %d kept; want 2 and 1", tr.record.Retranslated, tr.record.Kept)
	}
	for _, c := range []struct {
		it   *cueItem
		want string
		kept bool
	}{
		{items[0], "是的", false}, {items[1], "えっ", true}, {items[2], "译会長", false}, {items[3], "译先生", false},
	} {
		if got := strings.Join(c.it.translated, "\n"); got != c.want || c.it.kept != c.kept {
			t.Errorf("cue %d = %q, kept %v; want %q, kept %v", c.it.position, got, c.it.kept, c.want, c.kept)
		}
	}
}

// TestCheckTranslationPairs checks the checks across languages: the
// lengths of scripts weighed, lines left as they are in languages of the
// same script, and Japanese and Korean without their own scripts.
func TestCheckTranslationPairs(t *testing.T) {
	for _, c := range []struct {
		source, target, line, translated string
		ratio                            float64
		wrong                            bool
	}{
		{"ja", "en", "そうこれから仕事なのね", "Right, so you're off to work now, aren't you?", 0, false},
		{"ja", "en", "はい", "Yes, that's right.", 0, false},
		{"ja", "en", "はい", "Sure! Here is the translation of the line you sent me: Yes.", 0, true},
		{"en", "zh-Hans", "Okay.", "好的。", 0, false},
		{"en", "zh-Hans", "Okay.", "好的，请提供需要翻译的内容。", 0, true},
		{"zh-Hans", "ja", "是的", "はい、そうです", 0, false},
		{"zh-Hans", "ja", "我们明天一起去学校吧", "我们明天一起去学校吧", 0, true},
		{"zh-Hans", "ja", "我们明天一起去学校吧", "明日一緒に学校へ行こう", 0, false},
		{"zh-Hans", "ja", "他是东京大学的医学教授", "東京大学医学部教授", 0, true},
		{"en", "fr", "I don't know what you mean", "I don't know what you mean", 0, true},
		{"en", "fr", "Paris", "Paris", 0, false},
		{"en", "fr", "Walter", "Walter", 0, false},
		{"en", "ko", "Hello there, my friend", "你好我的朋友们", 0, true},
		{"en", "ko", "Hello there, my friend", "안녕, 친구", 0, false},
		// A batch whose translations all run long tells the line is not.
		{"en", "de", "No.", "Nein, auf gar keinen Fall, niemals.", 10, false},
		{"en", "de", "No.", "Nein, auf gar keinen Fall, niemals.", 1, true},
	} {
		tr := &translation{source: c.source, target: c.target, s: &core.SubtitleTranslationSettings{}}
		why := tr.checkTranslation(&cueItem{lines: []string{c.line}}, c.translated, c.ratio)
		if (why != "") != c.wrong {
			t.Errorf("checkTranslation(%s %q to %s %q) = %q, want wrong = %v", c.source, c.line, c.target, c.translated, why, c.wrong)
		}
	}
}

func TestChineseConverter(t *testing.T) {
	r := &Runtime{}
	for _, c := range []struct{ target, in, want string }{
		{"zh-Hans", "這裡的頭髮", "这里的头发"},
		{"zh-Hant", "这里的头发", "這裏的頭髮"},
		{"zh-TW", "我们", "我們"},
		{"zh", "我們", "我们"},
	} {
		conv := r.chineseConverter(t.Context(), c.target)
		if conv == nil {
			t.Fatalf("chineseConverter(%q) = nil", c.target)
		}
		if got := conv(c.in); got != c.want {
			t.Errorf("chineseConverter(%q)(%q) = %q, want = %q", c.target, c.in, got, c.want)
		}
	}
	if conv := r.chineseConverter(t.Context(), "ja"); conv != nil {
		t.Error("chineseConverter(ja) converts, want nil")
	}
}

// TestTranslateBatchRefused checks that a batch a model refuses goes to
// the next translator, and that the last one keeps what it cannot.
func TestTranslateBatchRefused(t *testing.T) {
	s := core.DefaultSubtitleSettings().Translation
	s.RetryDelay, s.MaxBatchSize = 0, 10
	model := func(refuse bool) *scriptedAI {
		return &scriptedAI{answer: func(_ context.Context, req *pluginv1.CompleteAiRequest) (string, error) {
			msgs := req.GetMessages()
			last := msgs[len(msgs)-1].GetText()
			var batch []batchItem
			_ = json.Unmarshal([]byte(last[strings.Index(last, "["):]), &batch)
			for i, b := range batch {
				if refuse {
					batch[i].Line = "I'm sorry, I can't assist with that."
				} else {
					batch[i].Line = "译" + b.Line
				}
			}
			out, _ := json.Marshal(batchReply{Translations: batch})
			return string(out), nil
		}}
	}
	chain := func(m ...*scriptedAI) []chained {
		var out []chained
		for i, ai := range m {
			name := fmt.Sprintf("ai/p/m%d", i)
			out = append(out, chained{translator: &translator{name: name, ai: ai, provider: "p", model: name}, source: "ja", target: "zh-Hans"})
		}
		return out
	}
	items := func() []*cueItem {
		return []*cueItem{cue(1, "会長"), cue(2, "先生"), cue(3, "行こう"), cue(4, "待って")}
	}
	refusing, willing := model(true), model(false)
	tr := &translation{
		r: &Runtime{}, s: &s, source: "ja", target: "zh-Hans", candidates: chain(refusing, willing),
		logger: slog.New(slog.DiscardHandler), items: items(), record: &core.SubtitleTranslationRecord{},
	}
	if err := tr.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tr.items[0].translated, ""); got != "译会長" {
		t.Errorf("cue 1 = %q, want the next translator's", got)
	}
	if !slices.Equal(tr.record.Translators, []string{"ai/p/m1"}) {
		t.Errorf("translators = %v, want only the one that translated", tr.record.Translators)
	}

	// The last translator refusing keeps the cues as they are.
	tr = &translation{
		r: &Runtime{}, s: &s, source: "ja", target: "zh-Hans", candidates: chain(model(true)),
		logger: slog.New(slog.DiscardHandler), items: items(), record: &core.SubtitleTranslationRecord{},
	}
	if err := tr.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !tr.items[0].kept || tr.record.Kept != 4 {
		t.Errorf("kept = %v, %d; want every cue kept", tr.items[0].kept, tr.record.Kept)
	}
}

func TestRefusal(t *testing.T) {
	for text, want := range map[string]bool{
		"I'm sorry, but I can't help with that request.": true,
		"抱歉，我无法协助翻译此内容。":                                 true,
		"I'm sorry.":                      false,
		"对不起":                             false,
		"Help me, I can't do this alone!": false,
	} {
		if got := refusal(text); got != want {
			t.Errorf("refusal(%q) = %v, want = %v", text, got, want)
		}
	}
}

func TestPreferredFor(t *testing.T) {
	r := &Runtime{AdultModel: func() string { return "ai/local/m" }}
	jav := &target{lib: core.Library{Kind: core.LibraryJAV}}
	movie := &target{lib: core.Library{Kind: core.LibraryMovies}}
	for _, c := range []struct {
		t          *target
		name, want string
	}{
		{jav, "", "ai/local/m"},
		{jav, "ai/p/asked", ""},
		{movie, "", ""},
		{&target{lib: core.Library{Kind: core.LibraryMovies}, item: core.Item{Adult: true}}, "", "ai/local/m"},
	} {
		if got := r.preferredFor(c.t, c.name); got != c.want {
			t.Errorf("preferredFor(%s, %q) = %q, want = %q", c.t.lib.Kind, c.name, got, c.want)
		}
	}
}

func TestGlossaryTermMentioned(t *testing.T) {
	tests := []struct {
		source, termSource, termTarget string
		want                           bool
	}{
		{"don't you think Mr sasaki", "Sasaki", "佐佐木", true},
		{"With my friend Park Tae-young", "Park Taeyoung", "朴泰英", true},
		{"사스키가 잃은 돈을 전부", "Sasaki", "佐佐木", true},
		{"かねこ", "Kaneko", "金子", true},
		{"ㅎㅎ 니 친구 장태영이가", "Jang Taeyoung", "张泰英", true},
		{"Hello world", "Sasaki", "佐佐木", false},
	}
	for _, tt := range tests {
		if got := glossaryTermMentioned(tt.source, tt.termSource, tt.termTarget); got != tt.want {
			t.Errorf("glossaryTermMentioned(%q, %q, %q) got = %v, want = %v", tt.source, tt.termSource, tt.termTarget, got, tt.want)
		}
	}
}

package speech

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

func TestSpeaks(t *testing.T) {
	for _, tc := range []struct {
		languages []string
		language  string
		want      bool
	}{
		{nil, "ja", true},
		{[]string{"en", "zh-Hans"}, "", true},
		{[]string{"en", "zh-Hans"}, "zh-CN", true},
		{[]string{"en", "zh-Hans"}, "en_US", true},
		{[]string{"en", "zh-Hans"}, "ja", false},
	} {
		if got := Speaks(tc.languages, tc.language); got != tc.want {
			t.Errorf("Speaks(%v, %q) = %v, want = %v", tc.languages, tc.language, got, tc.want)
		}
	}
}

// fakePlugin lists transcribers.
type fakePlugin struct {
	pluginv1connect.SpeechToTextServiceClient
	list []*pluginv1.TranscriberInfo
}

func (f fakePlugin) ListTranscribers(context.Context, *pluginv1.ListTranscribersRequest) (*pluginv1.ListTranscribersResponse, error) {
	return pluginv1.ListTranscribersResponse_builder{Transcribers: f.list}.Build(), nil
}

func TestTranscribers(t *testing.T) {
	info := func(id string, enabled, ready bool) *pluginv1.TranscriberInfo {
		return pluginv1.TranscriberInfo_builder{Id: &id, Enabled: &enabled, Ready: &ready}.Build()
	}
	p := Plugin{ID: "dev.mavio.pipecat", Client: fakePlugin{list: []*pluginv1.TranscriberInfo{
		info("t1", true, true), info("off", false, true), info("missing", true, false), info("t2", true, true),
	}}}
	var got []string
	for _, tr := range Transcribers(t.Context(), []Plugin{p}, slog.Default()) {
		got = append(got, tr.ID)
	}
	if want := []string{"dev.mavio.pipecat/t1", "dev.mavio.pipecat/t2"}; !slices.Equal(got, want) {
		t.Errorf("Transcribers = %q, want = %q", got, want)
	}
}

func TestFor(t *testing.T) {
	rec := func(id string, languages ...string) Transcriber {
		return Transcriber{ID: id, Info: pluginv1.TranscriberInfo_builder{Id: &id, Languages: languages}.Build()}
	}
	list := []Transcriber{rec("p/kotoba", "ja"), rec("p/turbo"), rec("p/en", "en"), rec("p/small"), rec("p/cloud", "en", "ja", "fr")}
	ids := func(l []Transcriber) []string {
		var out []string
		for _, t := range l {
			out = append(out, t.ID)
		}
		return out
	}
	for _, tc := range []struct {
		language string
		want     []string
	}{
		{"ja", []string{"p/kotoba"}},
		{"ja-JP", []string{"p/kotoba"}},
		{"en", []string{"p/en"}},
		{"fr", []string{"p/cloud"}},
		{"de", []string{"p/turbo", "p/small"}},
		{"", []string{"p/kotoba", "p/en"}},
	} {
		if got := ids(For(list, tc.language)); !slices.Equal(got, tc.want) {
			t.Errorf("For(%q) = %v, want = %v", tc.language, got, tc.want)
		}
	}
	if !Preferred(list, list[0], "ja") || Preferred(list, list[1], "ja") || !Preferred(list, list[1], "de") {
		t.Error("Preferred disagrees with For")
	}
	if got, ok := Detector(list); !ok || got.ID != "p/turbo" {
		t.Errorf("Detector = %v, want = p/turbo", got.ID)
	}
	if got, ok := Detector([]Transcriber{list[0], list[4]}); !ok || got.ID != "p/cloud" {
		t.Errorf("Detector(kotoba, cloud) = %v, want = p/cloud", got.ID)
	}
	if _, ok := Detector(nil); ok {
		t.Error("Detector(nil) found one")
	}

	// Of transcribers for as many languages, the best model comes first.
	ranked := func(id string, quality int32) Transcriber {
		return Transcriber{ID: id, Info: pluginv1.TranscriberInfo_builder{Id: &id, Quality: &quality}.Build()}
	}
	list = []Transcriber{ranked("p/small", 3), ranked("p/unknown", 0), ranked("p/large", 6)}
	if got := ids(For(list, "de")); !slices.Equal(got, []string{"p/large", "p/small", "p/unknown"}) {
		t.Errorf("For(de) of ranked = %v, want the best first", got)
	}
	if got, _ := Detector(list); got.ID != "p/large" {
		t.Errorf("Detector of ranked = %v, want = p/large", got.ID)
	}
}

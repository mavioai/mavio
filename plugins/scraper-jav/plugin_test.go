package main

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// fakeSite answers with a record, or a failure when rec is nil.
type fakeSite struct {
	cfg   source.Config
	rec   *source.Record
	asked *[]string
}

func (f fakeSite) Config() source.Config { return f.cfg }

func (f fakeSite) Query(_ context.Context, _ *source.Session, code string) ([]source.Record, error) {
	*f.asked = append(*f.asked, f.cfg.Name)
	if f.rec == nil {
		return nil, source.Fail(source.ReasonNotFound, "no %s", code)
	}
	r := *f.rec
	r.Code = code
	return []source.Record{r}, nil
}

func newTestPlugin(t *testing.T, recs map[string]*source.Record, stages map[string]source.Stage) (*plugin, *[]string) {
	t.Helper()
	var asked []string
	sites := map[string]source.Source{}
	for name, r := range recs {
		sites[name] = fakeSite{cfg: source.Config{Name: name, Stage: stages[name]}, rec: r, asked: &asked}
	}
	p := newPlugin(slog.Default(), "test", t.TempDir(), nil, sites)
	p.headshot = func(names ...string) string {
		if slices.Contains(names, "葵つかさ") {
			return "https://gfriends/aoi.jpg"
		}
		return ""
	}
	return p, &asked
}

func lookup(code, system string) *pluginv1.Lookup {
	return pluginv1.Lookup_builder{Kind: pluginv1.MediaKind_MEDIA_KIND_JAV.Enum(), Code: proto.String(code), JavSystem: proto.String(system), Language: proto.String("en")}.Build()
}

func TestChainStopsWhenSettled(t *testing.T) {
	full := &source.Record{
		Title: "一ヶ月間の禁欲", TitleEN: "A Month", Studio: "S1 NO.1 STYLE", Label: "S1 NO.1 STYLE", ReleaseDate: "2021-02-19", Runtime: 147,
		Performers: []source.Performer{{Name: "葵つかさ", Kana: "あおいつかさ", IDs: map[string]string{"dmm": "1006229"}}},
		Covers:     []string{"https://pics.dmm.co.jp/digital/video/ssis00001/ssis00001pl.jpg"}, Samples: []string{"s1.jpg"},
		IDs: map[string]string{"dmm_cid": "ssis00001"}, Tags: []string{},
	}
	p, asked := newTestPlugin(t, map[string]*source.Record{"r18dev": full, "dmm": nil, "javdb": {Title: "x"}},
		map[string]source.Stage{"r18dev": source.StageMirror, "dmm": source.StageOfficial})
	resp, err := p.GetMetadata(context.Background(), pluginv1.GetMetadataRequest_builder{Lookup: lookup("ssis001", "censored")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*asked, []string{"r18dev"}) {
		t.Errorf("asked: got = %v, want = [r18dev]", *asked)
	}
	m := resp.GetMetadata()
	if !resp.GetFound() || m.GetName() != "A Month" || m.GetOriginalTitle() != "一ヶ月間の禁欲" || m.GetPremiereDate() != "2021-02-19" || m.GetProductionYear() != 2021 {
		t.Errorf("metadata: got = %v, want = r18dev's", m)
	}
	if got := m.GetRuntime().AsDuration().Minutes(); got != 147 {
		t.Errorf("runtime: got = %v, want = 147", got)
	}
	if len(m.GetPeople()) != 1 || m.GetPeople()[0].GetExternalIds()["dmm_actress"] != "1006229" || m.GetPeople()[0].GetGender() != pluginv1.Gender_GENDER_FEMALE ||
		m.GetPeople()[0].GetImageUrl() != "https://gfriends/aoi.jpg" {
		t.Errorf("people: got = %v, want = 葵つかさ with her DMM id", m.GetPeople())
	}
	if len(m.GetStudioCredits()) != 2 || m.GetStudioCredits()[0].GetKind() != pluginv1.StudioKind_STUDIO_KIND_MAKER {
		t.Errorf("studios: got = %v, want = the maker and the label", m.GetStudioCredits())
	}
	var kinds []string
	for _, img := range m.GetImages() {
		kinds = append(kinds, img.GetKind().String()+"/"+img.GetCrop().String())
	}
	want := []string{"IMAGE_KIND_PRIMARY/IMAGE_CROP_SLEEVE_FRONT", "IMAGE_KIND_BACKDROP/IMAGE_CROP_UNSPECIFIED", "IMAGE_KIND_SCREENSHOT/IMAGE_CROP_UNSPECIFIED"}
	if !slices.Equal(kinds, want) {
		t.Errorf("images: got = %v, want = %v", kinds, want)
	}

	// The answer is remembered: asking again asks no site.
	*asked = nil
	if _, err := p.GetMetadata(context.Background(), pluginv1.GetMetadataRequest_builder{Lookup: lookup("SSIS-001", "censored")}.Build()); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 0 {
		t.Errorf("asked again: got = %v, want = none", *asked)
	}
}

func TestChainGoesOnUntilSettled(t *testing.T) {
	p, asked := newTestPlugin(t, map[string]*source.Record{
		"r18dev": {Title: "t", Studio: "s", ReleaseDate: "2021-01-01"},
		"dmm":    nil,
		"avbase": {Performers: []source.Performer{{Name: "a"}}},
		"javbus": nil,
		"javdb":  {Title: "t2"},
	}, map[string]source.Stage{"r18dev": source.StageMirror, "dmm": source.StageOfficial})
	resp, err := p.GetMetadata(context.Background(), pluginv1.GetMetadataRequest_builder{Lookup: lookup("SSIS-001", "censored")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"r18dev", "dmm", "avbase", "javbus", "javdb"}; !slices.Equal(*asked, want) {
		t.Errorf("asked: got = %v, want = %v", *asked, want)
	}
	if got := resp.GetMetadata().GetPeople(); len(got) != 1 || got[0].GetName() != "a" {
		t.Errorf("cast: got = %v, want = a", got)
	}
}

func TestNotJAV(t *testing.T) {
	p, asked := newTestPlugin(t, map[string]*source.Record{"r18dev": {Title: "t"}}, nil)
	l := pluginv1.Lookup_builder{Kind: pluginv1.MediaKind_MEDIA_KIND_MOVIE.Enum(), Name: proto.String("SSIS-001")}.Build()
	resp, err := p.GetMetadata(context.Background(), pluginv1.GetMetadataRequest_builder{Lookup: l}.Build())
	if err != nil || resp.GetFound() || len(*asked) != 0 {
		t.Errorf("movie: got = %v %v %v, want = not found, nothing asked", resp.GetFound(), err, *asked)
	}
	resp, err = p.GetMetadata(context.Background(), pluginv1.GetMetadataRequest_builder{Lookup: lookup("SSIS-001", "censored")}.Build())
	if err != nil || !resp.GetFound() {
		t.Errorf("found: got = %v %v, want = found", resp.GetFound(), err)
	}
	p2, _ := newTestPlugin(t, map[string]*source.Record{"r18dev": nil}, nil)
	resp, err = p2.GetMetadata(context.Background(), pluginv1.GetMetadataRequest_builder{Lookup: lookup("SSIS-001", "censored")}.Build())
	if err != nil || resp.GetFound() {
		t.Errorf("no site has it: got = %v %v, want = not found", resp.GetFound(), err)
	}
}

package acquisition

import (
	"context"
	"errors"
	"testing"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// fakeJAVMetadata knows SSIS-001 by its code, in Chinese when asked; it
// fails when failing is set.
type fakeJAVMetadata struct {
	pluginv1connect.MetadataProviderServiceClient
	pluginv1connect.ImageProviderServiceClient
	failing bool
}

func (f fakeJAVMetadata) GetMetadata(_ context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	l := req.GetLookup()
	if f.failing {
		return nil, errors.New("site down")
	}
	if l.GetKind() != pluginv1.MediaKind_MEDIA_KIND_JAV || l.GetCode() != "SSIS-001" || l.GetJavSystem() != string(core.JAVSystemCensored) {
		return pluginv1.GetMetadataResponse_builder{Found: new(false)}.Build(), nil
	}
	name := "タイトル"
	if l.GetLanguage() == "zh" {
		name = "标题"
	}
	return pluginv1.GetMetadataResponse_builder{Found: new(true), Metadata: pluginv1.Metadata_builder{
		Name: new(name), OriginalTitle: new("タイトル"), PremiereDate: new("2021-02-19"),
		ExternalIds: map[string]string{"dmm_cid": "ssis00001"},
	}.Build()}.Build(), nil
}

func (fakeJAVMetadata) GetImages(context.Context, *pluginv1.GetImagesRequest) (*pluginv1.GetImagesResponse, error) {
	img := func(kind pluginv1.ImageKind, url string, score float64) *pluginv1.RemoteImage {
		return pluginv1.RemoteImage_builder{Kind: kind.Enum(), Url: new(url), Score: new(score)}.Build()
	}
	return pluginv1.GetImagesResponse_builder{Images: []*pluginv1.RemoteImage{
		img(pluginv1.ImageKind_IMAGE_KIND_PRIMARY, "https://img/ps.jpg", 1),
		img(pluginv1.ImageKind_IMAGE_KIND_BACKDROP, "https://img/other.jpg", 0.5),
		img(pluginv1.ImageKind_IMAGE_KIND_BACKDROP, "https://img/pl.jpg", 1),
	}}.Build(), nil
}

func TestFindJAV(t *testing.T) {
	e := newEnv(t)
	fake := fakeJAVMetadata{}
	providers := []MetadataProvider{
		// TMDB gives no JAV and is not asked.
		{ID: "scraper-tmdb", Client: fakeJAVMetadata{failing: true}},
		{ID: "scraper-jav", Client: fake, Images: fake, JAV: true},
	}
	e.rt.MetadataProviders = func() []MetadataProvider { return providers }
	code, _ := jav.Parse("ssis001")
	le, err := e.rt.FindJAV(e.ctx, code, "zh")
	if err != nil || le == nil {
		t.Fatalf("FindJAV(SSIS-001) = %v, %v, want = the work", le, err)
	}
	en := le.Entry
	got := []any{en.GetKind(), en.GetName(), en.GetOriginalName(), en.GetYear(), en.GetReleaseDate(), en.GetImageUrl(), en.GetExternalIds()["code"], en.GetExternalIds()["dmm_cid"]}
	want := []any{pluginv1.MediaKind_MEDIA_KIND_JAV, "标题", "タイトル", int32(2021), "2021-02-19", "https://img/pl.jpg", "SSIS-001", "ssis00001"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry field %d = %v, want = %v", i, got[i], want[i])
		}
	}
	if !le.ItemID.IsZero() || le.Wanted || le.Blocked {
		t.Errorf("marks = %+v, want = none", le)
	}

	// Blocklisted, it is marked so.
	if err := e.db.BlockedTitles().Add(e.ctx, &core.BlockedTitle{TitleKey: core.JAVTitle(code.Key)}); err != nil {
		t.Fatal(err)
	}
	if le, err := e.rt.FindJAV(e.ctx, code, ""); err != nil || le == nil || !le.Blocked || le.Entry.GetName() != "タイトル" {
		t.Errorf("FindJAV(blocklisted) = %+v, %v, want = blocked, named in Japanese", le, err)
	}

	other, _ := jav.Parse("ABP-123")
	if le, err := e.rt.FindJAV(e.ctx, other, ""); le != nil || err != nil {
		t.Errorf("FindJAV(unknown) = %v, %v, want = nil, nil", le, err)
	}
	providers[1].Client = fakeJAVMetadata{failing: true}
	if le, err := e.rt.FindJAV(e.ctx, code, ""); le != nil || err == nil {
		t.Errorf("FindJAV(failing) = %v, %v, want = an error", le, err)
	}
}

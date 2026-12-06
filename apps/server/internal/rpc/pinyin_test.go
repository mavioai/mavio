package rpc

import (
	"net/http"
	"slices"
	"testing"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
)

// TestConvertPinyin offers the titles a user may access first, adult ones
// only to a user mixing them in, found by full pinyin, initials and a mix
// of both.
func TestConvertPinyin(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	movies := core.Library{ID: core.NewID(), Name: "Movies", Kind: core.LibraryMovies, Paths: []string{t.TempDir()}}
	adult := core.Library{ID: core.NewID(), Name: "JAV", Kind: core.LibraryJAV, Paths: []string{t.TempDir()}}
	for _, lib := range []*core.Library{&movies, &adult} {
		if err := db.Libraries().Create(ctx, lib); err != nil {
			t.Fatal(err)
		}
	}
	for _, it := range []core.Item{
		{LibraryID: movies.ID, Name: "银翼杀手2049"},
		{LibraryID: movies.ID, Name: "Farewell My Concubine", OriginalTitle: "霸王别姬"},
		{LibraryID: movies.ID, Name: "银行风云"},
		{LibraryID: adult.ID, Name: "银翼杀戮", Adult: true},
	} {
		it.ID, it.Kind, it.Path = core.NewID(), core.KindMovie, t.TempDir()+"/"+it.Name+".mkv"
		if err := db.Items().Upsert(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	// An English item found by its Chinese localized name.
	express := core.Item{ID: core.NewID(), LibraryID: movies.ID, Kind: core.KindMovie, Name: "Chungking Express", Path: t.TempDir() + "/express.mkv"}
	if err := db.Items().Upsert(ctx, express); err != nil {
		t.Fatal(err)
	}
	if err := db.Localizations().Put(ctx, &core.ItemLocalization{ItemID: express.ID, Language: "zh", Name: "重庆森林"}); err != nil {
		t.Fatal(err)
	}
	url := testHandlers(t, func(opts connect.HandlerOption) (string, http.Handler) {
		return libraryv1connect.NewItemServiceHandler(NewItemService(db), opts)
	})
	for _, tc := range []struct {
		role, input string
		want        string
		consumed    int32
	}{
		{"user", "yyss", "银翼杀手", 4},
		{"user", "yinyishashou", "银翼杀手", 12},
		{"user", "yinyss", "银翼杀手", 6},
		{"user", "bwbj", "霸王别姬", 4},
		{"user", "yhfy", "银行风云", 4},
		{"admin", "yysl", "", 0},
		{"mixed", "yysl", "银翼杀戮", 4},
		{"user", "faxian", "发现", 6},
		{"user", "cqsl", "重庆森林", 4},
	} {
		c := libraryv1connect.NewItemServiceClient(http.DefaultClient, url, as(tc.role))
		res, err := c.ConvertPinyin(ctx, libraryv1.ConvertPinyinRequest_builder{Input: &tc.input}.Build())
		if err != nil {
			t.Fatalf("ConvertPinyin(%q) as %s: %v", tc.input, tc.role, err)
		}
		texts := []string{}
		for _, cand := range res.GetCandidates() {
			texts = append(texts, cand.GetText())
		}
		switch got := res.GetCandidates(); {
		case tc.want == "" && slices.Contains(texts, "银翼杀戮"):
			t.Errorf("ConvertPinyin(%q) as %s got = %q, want = no adult title", tc.input, tc.role, texts)
		case tc.want != "" && (len(got) == 0 || got[0].GetText() != tc.want || got[0].GetConsumed() != tc.consumed):
			t.Errorf("ConvertPinyin(%q) as %s got = %q, want = %s (%d) first", tc.input, tc.role, texts, tc.want, tc.consumed)
		}
	}
	c := libraryv1connect.NewItemServiceClient(http.DefaultClient, url, as("user"))
	for _, input := range []string{"", "Yyss", "yy ss", "银翼"} {
		_, err := c.ConvertPinyin(ctx, libraryv1.ConvertPinyinRequest_builder{Input: &input}.Build())
		wantCode(t, "ConvertPinyin("+input+")", err, connect.CodeInvalidArgument)
	}
}

func TestTitleReadings(t *testing.T) {
	for _, tc := range []struct {
		title string
		want  [][]string
	}{
		{"银翼杀手2049", [][]string{{"yin", "yi", "sha", "shou"}}},
		{"Blade Runner", nil},
		{"重庆森林", [][]string{{"zhong", "qing", "sen", "lin"}, {"chong", "qing", "sen", "lin"}}},
	} {
		var got [][]string
		for _, ph := range titleReadings(tc.title) {
			got = append(got, ph.Syllables)
		}
		if !slices.EqualFunc(got, tc.want, slices.Equal) {
			t.Errorf("titleReadings(%q) got = %q, want = %q", tc.title, got, tc.want)
		}
	}
}

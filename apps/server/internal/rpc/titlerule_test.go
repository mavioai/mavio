package rpc

import (
	"net/http"
	"slices"
	"testing"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/libs/core"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
)

// TestTitleRuleService runs TitleRuleService against a store: creating,
// listing by scope, updating, reordering, testing and deleting rules.
func TestTitleRuleService(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	lib := core.Library{ID: core.NewID(), Name: "Shows", Kind: core.LibraryShows, Paths: []string{t.TempDir()}}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	series := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindSeries, Name: "Frieren", Path: "/Frieren"}
	if err := db.Items().Upsert(ctx, series); err != nil {
		t.Fatal(err)
	}
	url := testHandlers(t, func(opts connect.HandlerOption) (string, http.Handler) {
		return acquisitionv1connect.NewTitleRuleServiceHandler(NewTitleRuleService(db), opts)
	})
	admin := acquisitionv1connect.NewTitleRuleServiceClient(http.DefaultClient, url, as("admin"))
	user := acquisitionv1connect.NewTitleRuleServiceClient(http.DefaultClient, url, as("user"))

	create := func(line, item string) *acquisitionv1.TitleRule {
		t.Helper()
		b := acquisitionv1.TitleRule_builder{Line: new(line), Enabled: new(true)}
		if item != "" {
			b.ItemId = new(item)
		}
		res, err := admin.CreateTitleRule(ctx, acquisitionv1.CreateTitleRuleRequest_builder{Rule: b.Build()}.Build())
		if err != nil {
			t.Fatalf("CreateTitleRule(%q): %v", line, err)
		}
		return res.GetRule()
	}
	lines := func(item string) []string {
		t.Helper()
		req := acquisitionv1.ListTitleRulesRequest_builder{}
		if item != "" {
			req.ItemId = new(item)
		}
		res, err := admin.ListTitleRules(ctx, req.Build())
		if err != nil {
			t.Fatalf("ListTitleRules: %v", err)
		}
		var out []string
		for _, r := range res.GetRules() {
			out = append(out, r.GetLine())
		}
		return out
	}

	_, err := user.ListTitleRules(ctx, &acquisitionv1.ListTitleRulesRequest{})
	wantCode(t, "ListTitleRules as a user", err, connect.CodePermissionDenied)
	_, err = admin.CreateTitleRule(ctx, acquisitionv1.CreateTitleRuleRequest_builder{Rule: acquisitionv1.TitleRule_builder{Line: new("# a comment")}.Build()}.Build())
	wantCode(t, "CreateTitleRule of a comment", err, connect.CodeInvalidArgument)
	_, err = admin.CreateTitleRule(ctx, acquisitionv1.CreateTitleRuleRequest_builder{Rule: acquisitionv1.TitleRule_builder{Line: new("a <> b >> EP+")}.Build()}.Build())
	wantCode(t, "CreateTitleRule of a bad expression", err, connect.CodeInvalidArgument)

	block := create("国语中字", "")
	if got, want := block.GetKind(), acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_BLOCK; got != want {
		t.Errorf("kind = %v, want = %v", got, want)
	}
	replace := create("葬送的芙莉莲 => Frieren", "")
	offset := create("Frieren <> \\[ >> EP-28", series.ID.String())
	if got, want := offset.GetKind(), acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_OFFSET; got != want {
		t.Errorf("kind = %v, want = %v", got, want)
	}
	if got, want := lines(""), []string{"国语中字", "葬送的芙莉莲 => Frieren"}; !slices.Equal(got, want) {
		t.Errorf("global rules = %q, want = %q", got, want)
	}
	if got, want := lines(series.ID.String()), []string{"Frieren <> \\[ >> EP-28"}; !slices.Equal(got, want) {
		t.Errorf("series rules = %q, want = %q", got, want)
	}

	// Reordering names every rule of the scope.
	_, err = admin.ReorderTitleRules(ctx, acquisitionv1.ReorderTitleRulesRequest_builder{Ids: []string{replace.GetId()}}.Build())
	wantCode(t, "ReorderTitleRules of part of the scope", err, connect.CodeInvalidArgument)
	if _, err := admin.ReorderTitleRules(ctx, acquisitionv1.ReorderTitleRulesRequest_builder{Ids: []string{replace.GetId(), block.GetId()}}.Build()); err != nil {
		t.Fatalf("ReorderTitleRules: %v", err)
	}
	if got, want := lines(""), []string{"葬送的芙莉莲 => Frieren", "国语中字"}; !slices.Equal(got, want) {
		t.Errorf("global rules = %q, want = %q", got, want)
	}

	// Testing applies the global rules, then the series'.
	res, err := admin.TestTitleRules(ctx, acquisitionv1.TestTitleRulesRequest_builder{
		Title: new("[喵萌奶茶屋] 葬送的芙莉莲 - 30 [1080p] 国语中字 {[tmdbid=209867;type=tv]}"), ItemId: new(series.ID.String()),
	}.Build())
	if err != nil {
		t.Fatalf("TestTitleRules: %v", err)
	}
	if got, want := res.GetTitle(), "[喵萌奶茶屋] Frieren - 2 [1080p]"; got != want {
		t.Errorf("title = %q, want = %q", got, want)
	}
	if got, want := len(res.GetApplied()), 3; got != want {
		t.Errorf("applied = %q, want %d rules", res.GetApplied(), want)
	}
	if got, want := res.GetExplicitIds()["tmdb"], "209867"; got != want {
		t.Errorf("tmdb = %q, want = %q", got, want)
	}
	if got, want := res.GetParsed().GetEpisodes(), []int32{2}; !slices.Equal(got, want) && !slices.Equal(res.GetParsed().GetAbsoluteEpisodes(), want) {
		t.Errorf("episodes = %v / %v, want = %v", got, res.GetParsed().GetAbsoluteEpisodes(), want)
	}

	// Lines given stand for the stored rules, and those that do not parse
	// are reported.
	res, err = admin.TestTitleRules(ctx, acquisitionv1.TestTitleRulesRequest_builder{
		Title: new("Show S01E01 1080p"), Lines: []string{"Show => Other", "a <> b >> EP+"},
	}.Build())
	if err != nil {
		t.Fatalf("TestTitleRules with lines: %v", err)
	}
	if got, want := res.GetTitle(), "Other S01E01 1080p"; got != want {
		t.Errorf("title = %q, want = %q", got, want)
	}
	if got := res.GetInvalid(); len(got) != 1 || got[0].GetLine() != "a <> b >> EP+" {
		t.Errorf("invalid = %v, want the bad expression", got)
	}

	// Updating keeps the scope; disabling leaves a rule out of tests.
	if _, err := admin.UpdateTitleRule(ctx, acquisitionv1.UpdateTitleRuleRequest_builder{Rule: acquisitionv1.TitleRule_builder{
		Id: new(block.GetId()), Line: new("国语中字"), Enabled: new(false), Comment: new("off"),
	}.Build()}.Build()); err != nil {
		t.Fatalf("UpdateTitleRule: %v", err)
	}
	res, err = admin.TestTitleRules(ctx, acquisitionv1.TestTitleRulesRequest_builder{Title: new("Movie 2020 国语中字")}.Build())
	if err != nil {
		t.Fatalf("TestTitleRules: %v", err)
	}
	if got, want := res.GetTitle(), "Movie 2020 国语中字"; got != want {
		t.Errorf("title = %q, want = %q", got, want)
	}

	if _, err := admin.DeleteTitleRule(ctx, acquisitionv1.DeleteTitleRuleRequest_builder{Id: new(offset.GetId())}.Build()); err != nil {
		t.Fatalf("DeleteTitleRule: %v", err)
	}
	if got := lines(series.ID.String()); len(got) != 0 {
		t.Errorf("series rules = %q, want none", got)
	}
}

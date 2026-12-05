package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

// fakeRules are a server's title rules and library rules.
type fakeRules struct {
	acquisitionv1connect.UnimplementedTitleRuleServiceHandler
	acquisitionv1connect.UnimplementedLibraryRuleServiceHandler

	mu      sync.Mutex
	next    int
	titles  []*acquisitionv1.TitleRule
	library []*acquisitionv1.LibraryRule
}

// newFakeRules returns rules with one title rule of every title's and a
// library rule of movies.
func newFakeRules() *fakeRules {
	return &fakeRules{
		titles: []*acquisitionv1.TitleRule{acquisitionv1.TitleRule_builder{
			Id: new("t1"), Line: new("国语中字"), Kind: new(acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_BLOCK), Enabled: new(true), Comment: new("Subtitled"),
		}.Build()},
		library: []*acquisitionv1.LibraryRule{acquisitionv1.LibraryRule_builder{
			Id: new("l1"), Name: new("Anime Movies"), Kind: new(libraryv1.ItemKind_ITEM_KIND_MOVIE), Enabled: new(true),
			Languages: []string{"ja"}, Genres: []string{"tmdb:16"}, LibraryId: new("movies"),
		}.Build()},
	}
}

func (f *fakeRules) id() string {
	f.next++
	return fmt.Sprint("r", f.next)
}

func (f *fakeRules) ListTitleRules(_ context.Context, r *acquisitionv1.ListTitleRulesRequest) (*acquisitionv1.ListTitleRulesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*acquisitionv1.TitleRule
	for _, x := range f.titles {
		if x.GetItemId() == r.GetItemId() {
			out = append(out, x)
		}
	}
	return acquisitionv1.ListTitleRulesResponse_builder{Rules: out}.Build(), nil
}

func (f *fakeRules) CreateTitleRule(_ context.Context, r *acquisitionv1.CreateTitleRuleRequest) (*acquisitionv1.CreateTitleRuleResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	x := proto.CloneOf(r.GetRule())
	if x.HasId() {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("a new rule has no ID"))
	}
	x.SetId(f.id())
	x.SetKind(acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_REPLACE)
	f.titles = append(f.titles, x)
	return acquisitionv1.CreateTitleRuleResponse_builder{Rule: x}.Build(), nil
}

func (f *fakeRules) UpdateTitleRule(_ context.Context, r *acquisitionv1.UpdateTitleRuleRequest) (*acquisitionv1.UpdateTitleRuleResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.titles, func(x *acquisitionv1.TitleRule) bool { return x.GetId() == r.GetRule().GetId() })
	if i < 0 {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	f.titles[i] = proto.CloneOf(r.GetRule())
	return acquisitionv1.UpdateTitleRuleResponse_builder{Rule: f.titles[i]}.Build(), nil
}

func (f *fakeRules) DeleteTitleRule(_ context.Context, r *acquisitionv1.DeleteTitleRuleRequest) (*acquisitionv1.DeleteTitleRuleResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.titles = slices.DeleteFunc(f.titles, func(x *acquisitionv1.TitleRule) bool { return x.GetId() == r.GetId() })
	return &acquisitionv1.DeleteTitleRuleResponse{}, nil
}

// TestTitleRules finds a line with "=>" and nothing after it invalid, and
// otherwise replaces 国语 in the title.
func (f *fakeRules) TestTitleRules(_ context.Context, r *acquisitionv1.TestTitleRulesRequest) (*acquisitionv1.TestTitleRulesResponse, error) {
	res := acquisitionv1.TestTitleRulesResponse_builder{}
	for _, l := range r.GetLines() {
		if strings.HasSuffix(strings.TrimSpace(l), "=>") {
			res.Invalid = append(res.Invalid, acquisitionv1.InvalidTitleRule_builder{Line: new(l), Message: new("nothing to replace with")}.Build())
		}
	}
	title := strings.ReplaceAll(r.GetTitle(), "国语", "")
	res.Title, res.Description = &title, new(r.GetDescription())
	if title != r.GetTitle() {
		res.Applied = []string{"国语 => "}
	}
	res.Parsed = acquisitionv1.ParsedRelease_builder{Titles: []string{"Three Body"}, Year: new(int32(2023)), Season: new(int32(1)), Episodes: []int32{3}}.Build()
	res.ExplicitIds = map[string]string{"tmdb": "108545"}
	return res.Build(), nil
}

func (f *fakeRules) ListLibraryRules(context.Context, *acquisitionv1.ListLibraryRulesRequest) (*acquisitionv1.ListLibraryRulesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return acquisitionv1.ListLibraryRulesResponse_builder{
		Rules: slices.Clone(f.library),
		Presets: []*acquisitionv1.LibraryRulePreset{acquisitionv1.LibraryRulePreset_builder{
			Name: new("Chinese Movies"), Kind: new(libraryv1.ItemKind_ITEM_KIND_MOVIE), Languages: []string{"zh"},
		}.Build()},
	}.Build(), nil
}

func (f *fakeRules) CreateLibraryRule(_ context.Context, r *acquisitionv1.CreateLibraryRuleRequest) (*acquisitionv1.CreateLibraryRuleResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	x := proto.CloneOf(r.GetRule())
	if x.HasId() || x.HasQualityProfileId() && x.GetQualityProfileId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("a field set empty"))
	}
	x.SetId(f.id())
	f.library = append(f.library, x)
	return acquisitionv1.CreateLibraryRuleResponse_builder{Rule: x}.Build(), nil
}

func (f *fakeRules) UpdateLibraryRule(_ context.Context, r *acquisitionv1.UpdateLibraryRuleRequest) (*acquisitionv1.UpdateLibraryRuleResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.library, func(x *acquisitionv1.LibraryRule) bool { return x.GetId() == r.GetRule().GetId() })
	if i < 0 {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	f.library[i] = proto.CloneOf(r.GetRule())
	return acquisitionv1.UpdateLibraryRuleResponse_builder{Rule: f.library[i]}.Build(), nil
}

func (f *fakeRules) DeleteLibraryRule(_ context.Context, r *acquisitionv1.DeleteLibraryRuleRequest) (*acquisitionv1.DeleteLibraryRuleResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.library = slices.DeleteFunc(f.library, func(x *acquisitionv1.LibraryRule) bool { return x.GetId() == r.GetId() })
	return &acquisitionv1.DeleteLibraryRuleResponse{}, nil
}

func (f *fakeRules) ReorderLibraryRules(_ context.Context, r *acquisitionv1.ReorderLibraryRulesRequest) (*acquisitionv1.ReorderLibraryRulesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	slices.SortStableFunc(f.library, func(x, y *acquisitionv1.LibraryRule) int {
		return slices.Index(r.GetIds(), x.GetId()) - slices.Index(r.GetIds(), y.GetId())
	})
	return acquisitionv1.ReorderLibraryRulesResponse_builder{Rules: slices.Clone(f.library)}.Build(), nil
}

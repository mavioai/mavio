package acquire

import (
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func TestTitleRulesRewrite(t *testing.T) {
	show := core.NewID()
	rules, errs := CompileTitleRules([]core.TitleRule{
		{ID: core.NewID(), Line: "国语中字", Kind: core.TitleRuleBlock, Enabled: true},
		{ID: core.NewID(), Line: "disabled => x", Kind: core.TitleRuleReplace},
		{ID: core.NewID(), Line: "(unclosed => x", Kind: core.TitleRuleReplace, Enabled: true},
		{ID: core.NewID(), Line: "Kusuriya no Hitorigoto => 药屋少女的呢喃 {[tmdbid=220150;type=tv;s=2]}", Kind: core.TitleRuleReplace, Enabled: true, ItemID: show},
	})
	if len(errs) != 1 {
		t.Errorf("errors = %v, want the unclosed rule's", errs)
	}
	name := "[LoliHouse] Kusuriya no Hitorigoto - 29 [WebRip 1080p] 国语中字"
	fresh := func() *Release { return &Release{Title: name} }

	// A search for the show applies its rules.
	r := fresh()
	got := rules.RewriteRelease(r, &Search{TargetID: show}, nil)
	if got.ParseTitle != "[LoliHouse] 药屋少女的呢喃  - 29 [WebRip 1080p]" || got.TmdbID != 220150 || len(got.TitleRules) != 2 {
		t.Errorf("search: ParseTitle = %q, TmdbID = %d, rules = %q", got.ParseTitle, got.TmdbID, got.TitleRules)
	}
	if got != r {
		t.Error("the release was not rewritten in place")
	}

	// An RSS sync keeps the item's rewrite only when the release then
	// matches the item.
	var tried []core.ID
	got = rules.RewriteRelease(fresh(), nil, func(c *Release, rw Rewrite) bool {
		tried = append(tried, rw.Item)
		return c.TmdbID == 220150
	})
	if !slices.Equal(tried, []core.ID{show}) || got.TmdbID != 220150 {
		t.Errorf("RSS matching: tried = %v, TmdbID = %d", tried, got.TmdbID)
	}
	got = rules.RewriteRelease(fresh(), nil, func(*Release, Rewrite) bool { return false })
	if got.ParseTitle != "[LoliHouse] Kusuriya no Hitorigoto - 29 [WebRip 1080p]" || got.TmdbID != 0 {
		t.Errorf("RSS without a match: ParseTitle = %q, TmdbID = %d, want the global rules alone", got.ParseTitle, got.TmdbID)
	}

	var none *TitleRules
	if got := none.RewriteRelease(fresh(), nil, nil); got.ParseTitle != name {
		t.Errorf("no rules: ParseTitle = %q", got.ParseTitle)
	}
}

func TestTitleRuleKind(t *testing.T) {
	for line, want := range map[string]core.TitleRuleKind{
		"国语中字": core.TitleRuleBlock, "a => b": core.TitleRuleReplace, "第 <> 集 >> EP-1": core.TitleRuleOffset,
		"a => b && 第 <> 集 >> EP+1": core.TitleRuleReplaceOffset,
	} {
		if got, err := TitleRuleKind(line); err != nil || got != want {
			t.Errorf("TitleRuleKind(%q) = %q, %v, want = %q", line, got, err, want)
		}
	}
	for _, line := range []string{"(unclosed", "第 <> 集 >> 2EP", "# comment"} {
		if _, err := TitleRuleKind(line); err == nil {
			t.Errorf("TitleRuleKind(%q) = nil error, want ErrInvalid", line)
		}
	}
}

package rpc

import (
	"context"
	"testing"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// TestFindJAV checks a search's code finds a work for those who see adult
// content, and nothing for other text or for those who do not.
func TestFindJAV(t *testing.T) {
	var asked []string
	s := &DiscoverService{Works: func(_ context.Context, code jav.Code, language string) (*acquisition.ListedEntry, error) {
		asked = append(asked, code.Display+" "+language)
		return &acquisition.ListedEntry{Entry: pluginv1.ListEntry_builder{Name: new("标题")}.Build(), Wanted: true}, nil
	}}
	users := map[string]core.User{
		"admin":   {Name: "admin", Kind: core.UserAdmin},
		"adult":   {Name: "adult", Kind: core.UserMember, Access: core.LibraryAccess{AllowAdult: true}},
		"mixed":   {Name: "mixed", Kind: core.UserMember, Access: core.LibraryAccess{AllowAdult: true}, AdultPlacement: core.AdultMixed},
		"hidden":  {Name: "hidden", Kind: core.UserAdmin, AdultPlacement: core.AdultHidden},
		"none":    {Name: "none", Kind: core.UserMember},
		"noadult": {Name: "noadult", Kind: core.UserAdmin, NoAdult: true},
	}
	cases := []struct {
		user, query   string
		found, canAdd bool
		wantAsked     string
	}{
		{"admin", "ssis001", true, true, "SSIS-001 zh"},
		{"adult", "SSIS-001", true, false, "SSIS-001 zh"},
		{"mixed", "ssis 001", true, false, "SSIS-001 zh"},
		{"admin", "星际穿越", false, false, ""},
		{"hidden", "ssis001", false, false, ""},
		{"none", "ssis001", false, false, ""},
		{"noadult", "ssis001", false, false, ""},
	}
	for _, c := range cases {
		asked = nil
		ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: users[c.user]})
		resp, err := s.FindJAV(ctx, acquisitionv1.FindJAVRequest_builder{Query: new(c.query), Language: new("zh")}.Build())
		if err != nil {
			t.Fatalf("%s %q: %v", c.user, c.query, err)
		}
		got := []any{resp.HasWork(), resp.GetCanAdd(), resp.GetWork().GetWanted(), len(asked) > 0 && asked[0] == c.wantAsked}
		want := []any{c.found, c.canAdd, c.found, c.wantAsked != ""}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s %q: got = %v (found, can add, wanted, asked %v), want = %v", c.user, c.query, got, asked, want)
				break
			}
		}
		if c.wantAsked == "" && len(asked) > 0 {
			t.Errorf("%s %q: asked %v, want = none", c.user, c.query, asked)
		}
	}
}

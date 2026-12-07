package acquisition

import (
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/release"
)

func TestAddDefaultProfiles(t *testing.T) {
	e := newEnv(t)
	names := func(kind core.ItemKind) []string {
		t.Helper()
		ps, err := e.db.QualityProfiles().List(e.ctx, kind)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range ps {
			out = append(out, p.Name)
		}
		slices.Sort(out)
		return out
	}
	// The movies and JAV works have a profile already; the series have
	// none.
	for range 2 {
		if err := e.rt.AddDefaultProfiles(e.ctx); err != nil {
			t.Fatal(err)
		}
		if got, want := names(core.KindMovie), []string{"HD"}; !slices.Equal(got, want) {
			t.Errorf("movie profiles = %v, want = %v", got, want)
		}
		want := []string{"Any", "HD - 720p/1080p", "HD-1080p", "HD-720p", "SD", "Ultra-HD"}
		if got := names(core.KindSeries); !slices.Equal(got, want) {
			t.Errorf("series profiles = %v, want = %v", got, want)
		}
		if got, want := names(core.KindJAV), []string{"HD"}; !slices.Equal(got, want) {
			t.Errorf("JAV profiles = %v, want = %v", got, want)
		}
	}
}

// TestAddJAVProfiles checks a server that ranked JAV works with movie
// profiles gets copies of them and of the movie definitions, its JAV
// works and JAV import lists moving to the copies, and a new server the
// default JAV profiles, which allow Unknown.
func TestAddJAVProfiles(t *testing.T) {
	e := newEnv(t)
	lib := core.Library{ID: core.NewID(), Name: "JAV", Kind: core.LibraryJAV, Paths: []string{t.TempDir()}}
	if err := e.db.Libraries().Create(e.ctx, &lib); err != nil {
		t.Fatal(err)
	}
	work, w, err := e.rt.AddJAV(e.ctx, NewJAV{LibraryID: lib.ID, Code: "SSIS-001", QualityProfileID: e.javProfile})
	if err != nil {
		t.Fatal(err)
	}
	movie := e.addMovie()
	// As before JAV profiles: the work wanted with a movie profile.
	w.QualityProfileID = e.profile
	if err := e.db.Wanted().Put(e.ctx, &w); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QualityProfiles().Delete(e.ctx, e.javProfile); err != nil {
		t.Fatal(err)
	}
	lists := map[core.ItemKind]core.ID{}
	for _, kind := range []core.ItemKind{core.KindJAV, core.KindMovie} {
		l := core.ImportList{
			ID: core.NewID(), Kind: kind, Name: string(kind), Plugin: "p", List: "l",
			LibraryID: lib.ID, QualityProfileID: e.profile, Monitor: core.ListMonitorNone, Enabled: true,
		}
		if kind == core.KindMovie {
			l.LibraryID = e.lib.ID
		}
		if err := e.db.ImportLists().Create(e.ctx, &l); err != nil {
			t.Fatal(err)
		}
		lists[kind] = l.ID
	}
	unknown := core.QualityDefinition{Kind: core.KindMovie, Quality: 0, Title: "Unknown", PreferredSize: 95}
	if err := e.db.QualityDefinitions().Replace(e.ctx, core.KindMovie, []core.QualityDefinition{unknown}); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := e.rt.AddDefaultProfiles(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	javs, err := e.db.QualityProfiles().List(e.ctx, core.KindJAV)
	if err != nil {
		t.Fatal(err)
	}
	if len(javs) != 1 || javs[0].Name != "HD" || javs[0].ID == e.profile {
		t.Fatalf("JAV profiles = %+v, want = a copy of HD", javs)
	}
	copied := javs[0].ID
	wanted := func(id core.ID) core.ID {
		t.Helper()
		w, err := e.db.Wanted().Get(e.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return w.QualityProfileID
	}
	list := func(kind core.ItemKind) core.ID {
		t.Helper()
		l, err := e.db.ImportLists().Get(e.ctx, lists[kind])
		if err != nil {
			t.Fatal(err)
		}
		return l.QualityProfileID
	}
	got := []core.ID{wanted(work.ID), wanted(movie.ID), list(core.KindJAV), list(core.KindMovie)}
	want := []core.ID{copied, e.profile, copied, e.profile}
	if !slices.Equal(got, want) {
		t.Errorf("profiles of the work, the movie, the JAV list and the movie list = %v, want = %v", got, want)
	}
	defs, err := e.db.QualityDefinitions().List(e.ctx, core.KindJAV)
	if err != nil {
		t.Fatal(err)
	}
	unknown.Kind = core.KindJAV
	if len(defs) != 1 || defs[0] != unknown {
		t.Errorf("JAV definitions = %+v, want = [%+v]", defs, unknown)
	}

	// A new server gets the defaults.
	e = newEnv(t)
	for _, id := range []core.ID{e.profile, e.javProfile} {
		if err := e.db.QualityProfiles().Delete(e.ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.rt.AddDefaultProfiles(e.ctx); err != nil {
		t.Fatal(err)
	}
	if javs, err = e.db.QualityProfiles().List(e.ctx, core.KindJAV); err != nil {
		t.Fatal(err)
	}
	if len(javs) != 6 {
		t.Fatalf("len(JAV profiles) = %d, want = 6", len(javs))
	}
	for _, p := range javs {
		ap, err := acquire.QualityProfileFromCore(p)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(ap.Items, func(it acquire.ProfileItem) bool { return !it.IsGroup() && it.Quality == release.Unknown })
		if i < 0 || !ap.Items[i].Allowed {
			t.Errorf("JAV profile %q: Unknown allowed = false, want = true", p.Name)
		}
	}
}

package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// The indexer search, an advanced tool (docs/clients.md §6.3.21), as the
// web UI's: a search of the indexers by text, as Prowlarr's, whose
// releases are sent to a download client without a library item. With a
// Mavio account it searches every server the user administers, or one
// chosen, each server's releases a group of their own pages.

// tools are the advanced tools: the sections of the settings' Advanced
// group, for administrators, which can be pinned to the sidebar's
// Features group to open in the app's own layout.
var tools = []settingsSection{
	{id: "indexer-search", icon: "indexers", color: mygostyle.RGB(0x0A, 0x84, 0xFF), title: "indexers.title", tool: true},
}

// toolPath returns the page of a tool pinned to the sidebar.
func toolPath(id string) string { return "/tools/" + id }

// pinned reports whether a tool is pinned to the sidebar.
func (a *App) pinned(id string) bool { return slices.Contains(a.prefs.Pinned, id) }

// togglePin pins a tool to the sidebar, or unpins it.
func (a *App) togglePin(id string) {
	if a.pinned(id) {
		a.prefs.Pinned = slices.DeleteFunc(slices.Clone(a.prefs.Pinned), func(p string) bool { return p == id })
	} else {
		a.prefs.Pinned = append(slices.Clone(a.prefs.Pinned), id)
	}
	a.savePreferences()
}

// pinnedTools returns the tools pinned to the sidebar, in the order
// pinned; they are an administrator's.
func (a *App) pinnedTools() []settingsSection {
	if admins, _ := a.adminServers(); len(admins) == 0 {
		return nil
	}
	var out []settingsSection
	for _, id := range a.prefs.Pinned {
		if i := slices.IndexFunc(tools, func(s settingsSection) bool { return s.id == id }); i >= 0 {
			out = append(out, tools[i])
		}
	}
	return out
}

// adminServers returns the servers the user administers; known tells
// whether that is known of every server yet.
func (a *App) adminServers() (list []*capiv1.ServerRecord, known bool) {
	known = true
	for _, s := range a.servers {
		u := a.currentUser(s.GetId())
		if !u.loaded {
			known = false
		}
		if u.value.GetAdmin() {
			list = append(list, s)
		}
	}
	return list, known
}

// toolPage builds a tool pinned to the sidebar, in the app's own layout.
func (a *App) toolPage(r *ui.Route) {
	c := ui.Current()
	if r.Param("tool") != "indexer-search" {
		a.home()
		return
	}
	r.Title(style.T("indexers.title"))
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		top := max(c.TitleBar().Get().Height, 12)
		ui.Column().Style(mygostyle.Padding(top+28, style.Layout().Margin, 40), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(1200), mygostyle.Gap(28)).Children(func() { a.indexerSearch() })
		})
	})
}

// indexerSearchState is the indexer search's: the form, the search run
// and each server's releases of it.
type indexerSearchState struct {
	// server is the ID of the server to search, every one when empty.
	server string
	query  string
	// kind, category and indexer are the choices', indices of their
	// options.
	kind, category, indexer int
	search                  *releaseSearch
	// searches counts the searches run, each starting the servers again
	// at their first page.
	searches int
	sort     releaseSort
	results  map[string]*serverReleases
	indexers map[string]*task[*acquisitionv1.ListIndexersResponse]
}

// releaseSearch is a search of the indexers run.
type releaseSearch struct {
	query      string
	kind       acquisitionv1.ReleaseSearchType
	categories []int32
	indexers   []*acquisitionv1.IndexerRef
}

// releaseSort is the column releases are sorted by, none when key is
// empty.
type releaseSort struct {
	key  string
	desc bool
}

// serverReleases are a server's releases of a search, the page shown,
// and what was done with each, by its key.
type serverReleases struct {
	found task[*acquisitionv1.StreamSearchReleasesResponse]
	page  int
	sends map[string]*releaseSend
}

// releaseSend is a release sent to a download client, and its magnet
// link copied.
type releaseSend struct {
	busy   bool
	client string
	err    error
	copied bool
}

// releasePageSize is how many releases a page shows.
const releasePageSize = 50

var releaseKinds = []struct {
	kind  acquisitionv1.ReleaseSearchType
	label string
}{
	{acquisitionv1.ReleaseSearchType_RELEASE_SEARCH_TYPE_UNSPECIFIED, "indexers.typeAny"},
	{acquisitionv1.ReleaseSearchType_RELEASE_SEARCH_TYPE_MOVIE, "indexers.typeMovie"},
	{acquisitionv1.ReleaseSearchType_RELEASE_SEARCH_TYPE_TV, "indexers.typeTv"},
}

type newznabCategory struct {
	id    int32
	label string
}

// newznabCategories are Newznab's top categories, by their first number.
var newznabCategories = []newznabCategory{
	{1000, "indexers.categoryConsole"},
	{2000, "indexers.categoryMovies"},
	{3000, "indexers.categoryAudio"},
	{4000, "indexers.categoryPc"},
	{5000, "indexers.categoryTv"},
	{6000, "indexers.categoryXxx"},
	{7000, "indexers.categoryBooks"},
	{8000, "indexers.categoryOther"},
}

// categoryNames returns the top categories of a release's categories, by
// name.
func categoryNames(list []int32) string {
	var names []string
	var seen []int32
	for _, id := range list {
		top := id / 1000 * 1000
		if slices.Contains(seen, top) {
			continue
		}
		seen = append(seen, top)
		if i := slices.IndexFunc(newznabCategories, func(x newznabCategory) bool { return x.id == top }); i >= 0 {
			names = append(names, style.T(newznabCategories[i].label))
		}
	}
	return strings.Join(names, ", ")
}

// releaseAge tells how long ago a release was published: in days from a
// day, as Prowlarr tells.
func releaseAge(r *acquisitionv1.Release) string {
	if !r.HasPublishDate() {
		return ""
	}
	d := time.Since(r.GetPublishDate().AsTime())
	if d >= 24*time.Hour {
		d = d.Truncate(24 * time.Hour)
	}
	return lengthOf(d)
}

// releaseProtocol names a release's protocol.
func releaseProtocol(p acquisitionv1.DownloadProtocol) string {
	switch p {
	case acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT:
		return style.T("indexers.torrent")
	case acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K:
		return style.T("acquisition.edonkey")
	}
	return style.T("acquire.usenet")
}

func isTorrent(r *acquisitionv1.Release) bool {
	return r.GetProtocol() == acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT
}

// pick builds a drop-down of labels choosing *value, an index of them,
// and calls onChange on a new choice.
func pick(label string, value *int, labels []string, onChange ...func(int)) {
	chosen := labels[max(0, min(*value, len(labels)-1))]
	selectOf(&chosen, labels, func(v string) {
		if i := slices.Index(labels, v); i >= 0 && i != *value {
			*value = i
			if len(onChange) > 0 && onChange[0] != nil {
				onChange[0](i)
			}
		}
	}).Label(label)
}

// indexerSearch builds the indexer search: the servers to search, the
// search, and each server's releases.
func (a *App) indexerSearch() {
	st := &a.settingsState.indexers
	sectionHeader(style.T("indexers.title"), style.T("indexers.message"))
	admins, _ := a.adminServers()
	var one *capiv1.ServerRecord
	if a.account != nil {
		if i := slices.IndexFunc(admins, func(s *capiv1.ServerRecord) bool { return s.GetId() == st.server }); i >= 0 {
			one = admins[i]
		}
	} else if len(admins) > 0 {
		one = admins[0]
	}
	searched := admins
	if one != nil {
		searched = []*capiv1.ServerRecord{one}
	}
	var enabled []*acquisitionv1.Indexer
	if one != nil {
		for _, x := range a.searchIndexers(one.GetId()).value.GetIndexers() {
			if x.GetEnabled() {
				enabled = append(enabled, x)
			}
		}
	}
	doSearch := func() {
		query := strings.TrimSpace(st.query)
		if query == "" {
			return
		}
		s := &releaseSearch{query: query, kind: releaseKinds[st.kind].kind}
		if st.category > 0 {
			s.categories = []int32{newznabCategories[st.category-1].id}
		}
		if one != nil && st.indexer > 0 && st.indexer <= len(enabled) {
			x := enabled[st.indexer-1]
			s.indexers = []*acquisitionv1.IndexerRef{acquisitionv1.IndexerRef_builder{PluginId: new(x.GetPluginId()), IndexerId: new(x.GetId())}.Build()}
		}
		st.search = s
		st.searches++
		st.results = map[string]*serverReleases{}
		a.dirty()
	}
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("indexers.query")
		ui.SearchField(bindStringDirty(&st.query)).Placeholder(label).OnSubmit(doSearch).Style(mygostyle.Grow(1), mygostyle.MinWidth(224)).Label(label)
		if a.account != nil && len(admins) > 0 {
			labels := []string{style.T("indexers.allServers")}
			chosen := 0
			for i, s := range admins {
				labels = append(labels, s.GetName())
				if s.GetId() == st.server {
					chosen = i + 1
				}
			}
			pick(style.T("settings.serverChoice"), &chosen, labels, func(chosen int) {
				st.server, st.indexer = "", 0
				if chosen > 0 {
					st.server = admins[chosen-1].GetId()
				}
			})
		}
		kinds := make([]string, len(releaseKinds))
		for i, k := range releaseKinds {
			kinds[i] = style.T(k.label)
		}
		pick(style.T("indexers.type"), &st.kind, kinds)
		categories := []string{style.T("indexers.allCategories")}
		for _, x := range newznabCategories {
			categories = append(categories, style.T(x.label))
		}
		pick(style.T("indexers.category"), &st.category, categories)
		if one != nil {
			indexers := []string{style.T("indexers.allIndexers")}
			for _, x := range enabled {
				indexers = append(indexers, x.GetName())
			}
			pick(style.T("indexers.indexer"), &st.indexer, indexers)
		}
		query := strings.TrimSpace(st.query)
		ui.PrimaryButton(style.T("indexers.search")).Disabled(query == "").OnClick(doSearch)
	})
	if st.search == nil {
		secondaryText(style.T("indexers.prompt"))
		return
	}
	for _, s := range searched {
		a.serverReleases(s, one == nil)
	}
}

// searchIndexers loads a server's indexers, for the choice of one.
func (a *App) searchIndexers(server string) *task[*acquisitionv1.ListIndexersResponse] {
	st := &a.settingsState.indexers
	if st.indexers == nil {
		st.indexers = map[string]*task[*acquisitionv1.ListIndexersResponse]{}
	}
	t := st.indexers[server]
	if t == nil {
		t = &task[*acquisitionv1.ListIndexersResponse]{}
		st.indexers[server] = t
	}
	return load(a, t, key("search-indexers", server, a.generation), func(ctx context.Context) (*acquisitionv1.ListIndexersResponse, error) {
		return a.releaseService(server).ListIndexers(ctx, &acquisitionv1.ListIndexersRequest{})
	})
}

// releaseKey returns the key of a release among a search's.
func releaseKey(r *acquisitionv1.Release) string {
	return r.GetPluginId() + "/" + r.GetIndexerId() + "/" + r.GetGuid()
}

// serverReleases builds a server's releases of the search, page by page,
// named by the server when every server is searched.
func (a *App) serverReleases(s *capiv1.ServerRecord, named bool) {
	st := &a.settingsState.indexers
	colors := style.Colors()
	id := s.GetId()
	sr := st.results[id]
	if sr == nil {
		sr = &serverReleases{sends: map[string]*releaseSend{}}
		st.results[id] = sr
	}
	search := st.search
	k := key("indexer-search", id, a.generation, st.searches)
	found := load(a, &sr.found, k, func(ctx context.Context) (*acquisitionv1.StreamSearchReleasesResponse, error) {
		return a.searchReleases(ctx, id, search, func(r *acquisitionv1.StreamSearchReleasesResponse) {
			if sr.found.key == k {
				sr.found.value = r
			}
		})
	})
	all := found.value.GetReleases()
	list := sortedReleases(all, st.sort)
	pages := max(1, (len(list)+releasePageSize-1)/releasePageSize)
	sr.page = min(sr.page, pages-1)
	shown := list[sr.page*releasePageSize : min(len(list), (sr.page+1)*releasePageSize)]
	names := map[string]string{}
	for _, r := range all {
		names[r.GetPluginId()+"/"+r.GetIndexerId()] = r.GetIndexerName()
	}
	title := ""
	var count func()
	if named {
		title = s.GetName()
		if found.loaded && found.err == nil {
			count = func() {
				style.Text(ui.Text(style.T("indexers.results", "count", len(all))), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
			}
		}
	}
	compact := a.contentWidth < 860
	ui.Column().Style(mygostyle.Gap(8)).Children(func() {
		groupWith("releases", title, count, "", func(g *settingsGroup) {
			line := func(key, text string, danger bool) {
				ui.Box().Key(key).Style(mygostyle.Padding(10, 16)).Children(func() { footnote(text, danger) })
			}
			for _, f := range found.value.GetFailures() {
				k := f.GetPluginId() + "/" + f.GetIndexerId()
				line("failure-"+k, style.T("acquire.indexerFailed", "indexer", cmpOr(names[k], f.GetIndexerId(), f.GetPluginId()), "message", f.GetMessage()), true)
			}
			switch {
			case found.err != nil:
				line("status", errorMessage(found.err), true)
			case !found.loaded && len(all) == 0:
				line("status", style.T("acquire.searchingIndexers"), false)
			case found.loaded && len(all) == 0:
				line("status", style.T("acquire.noReleases"), false)
			}
			if len(shown) == 0 {
				return
			}
			if n := found.value.GetWaiting(); n > 0 && !found.loaded {
				line("waiting", style.T("indexers.waiting", "count", n), false)
			}
			if compact {
				for i, r := range shown {
					if i > 0 {
						ui.Box().Key(key("divider", i)).Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
					}
					a.releaseItem(id, sr, r)
				}
				return
			}
			a.releaseTable(id, sr, shown)
		})
		if pages > 1 {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.End), mygostyle.Padding(0, 4)).Children(func() {
				footnote(style.T("indexers.page", "page", sr.page+1, "pages", pages), false)
				pageButton("back", style.T("indexers.previous"), sr.page == 0, func() {
					sr.page--
				})
				pageButton("forward", style.T("indexers.next"), sr.page+1 >= pages, func() {
					sr.page++
				})
			})
		}
	})
}

// searchReleases searches a server's indexers by text. A search of every
// enabled indexer asks each on its own, telling part the releases of
// those that have answered, by indexer priority and then newest, and how
// many it still waits for, so that slower indexers keep none waiting.
func (a *App) searchReleases(ctx context.Context, server string, search *releaseSearch, part func(*acquisitionv1.StreamSearchReleasesResponse)) (*acquisitionv1.StreamSearchReleasesResponse, error) {
	request := func(indexers []*acquisitionv1.IndexerRef) *acquisitionv1.SearchReleasesRequest {
		return acquisitionv1.SearchReleasesRequest_builder{
			Query: &search.query, Type: &search.kind, Categories: search.categories, Indexers: indexers,
		}.Build()
	}
	var each []*acquisitionv1.Indexer
	if len(search.indexers) == 0 {
		// The search as given when the server cannot list its indexers.
		if res, err := a.releaseService(server).ListIndexers(ctx, &acquisitionv1.ListIndexersRequest{}); err == nil {
			for _, x := range res.GetIndexers() {
				if x.GetEnabled() {
					each = append(each, x)
				}
			}
		}
	}
	if len(each) < 2 {
		res, err := a.releaseService(server).SearchReleases(ctx, request(search.indexers))
		if err != nil {
			return nil, err
		}
		return acquisitionv1.StreamSearchReleasesResponse_builder{Releases: res.GetReleases(), Failures: res.GetFailures(), Indexers: new(int32(1))}.Build(), nil
	}
	priority := map[string]int32{}
	type answer struct {
		x   *acquisitionv1.Indexer
		res *acquisitionv1.SearchReleasesResponse
		err error
	}
	answers := make(chan answer, len(each))
	for _, x := range each {
		priority[x.GetPluginId()+"/"+x.GetId()] = x.GetPriority()
		ref := acquisitionv1.IndexerRef_builder{PluginId: new(x.GetPluginId()), IndexerId: new(x.GetId())}.Build()
		go func() {
			res, err := a.releaseService(server).SearchReleases(ctx, request([]*acquisitionv1.IndexerRef{ref}))
			answers <- answer{x, res, err}
		}()
	}
	var (
		releases []*acquisitionv1.Release
		failures []*acquisitionv1.IndexerFailure
	)
	result := func(waiting int) *acquisitionv1.StreamSearchReleasesResponse {
		slices.SortStableFunc(releases, func(x, y *acquisitionv1.Release) int {
			if n := priority[x.GetPluginId()+"/"+x.GetIndexerId()] - priority[y.GetPluginId()+"/"+y.GetIndexerId()]; n != 0 {
				return int(n)
			}
			return y.GetPublishDate().AsTime().Compare(x.GetPublishDate().AsTime())
		})
		return acquisitionv1.StreamSearchReleasesResponse_builder{
			Releases: slices.Clone(releases), Failures: slices.Clone(failures), Indexers: new(int32(len(each))), Waiting: new(int32(waiting)),
		}.Build()
	}
	for waiting := len(each); waiting > 0; {
		var r answer
		select {
		case r = <-answers:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		waiting--
		if r.err != nil {
			// An indexer of several fails on its own.
			failures = append(failures, acquisitionv1.IndexerFailure_builder{
				PluginId: new(r.x.GetPluginId()), IndexerId: new(r.x.GetId()), Message: new(r.err.Error()),
			}.Build())
		} else {
			releases = append(releases, r.res.GetReleases()...)
			failures = append(failures, r.res.GetFailures()...)
		}
		if waiting > 0 {
			m := result(waiting)
			a.opts.Update(func() { part(m) })
		}
	}
	return result(0), nil
}

// sortedReleases returns releases sorted by a column, as they came when
// by none.
func sortedReleases(list []*acquisitionv1.Release, s releaseSort) []*acquisitionv1.Release {
	if s.key == "" {
		return list
	}
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(x, y *acquisitionv1.Release) int {
		var n int
		switch s.key {
		case "age":
			n = -x.GetPublishDate().AsTime().Compare(y.GetPublishDate().AsTime())
		case "title":
			n = strings.Compare(strings.ToLower(x.GetTitle()), strings.ToLower(y.GetTitle()))
		case "indexer":
			n = strings.Compare(strings.ToLower(x.GetIndexerName()), strings.ToLower(y.GetIndexerName()))
		case "size":
			n = cmpInt(x.GetSize(), y.GetSize())
		case "grabs":
			n = cmpInt(x.GetGrabs(), y.GetGrabs())
		case "peers":
			n = cmpInt(x.GetSeeders(), y.GetSeeders())
		}
		if s.desc {
			return -n
		}
		return n
	})
	return out
}

func cmpInt[T int32 | int64](x, y T) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// pageButton builds a button of an icon turning a page.
func pageButton(icon, label string, disabled bool, onClick func()) {
	colors := style.Colors()
	attrs := []mygostyle.Attr{
		mygostyle.Width(28),
		mygostyle.Height(28),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
	}
	fg := colors.TextPrimary
	if disabled {
		fg = colors.TextDisabled
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Key(icon).Style(attrs...).Label(label).Tooltip(label).Disabled(disabled)
	b.Children(func() {
		ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(fg)))
	})
	if !disabled && onClick != nil {
		dirty := currentDirty()
		b.OnClick(func() {
			onClick()
			dirty()
		})
	}
}

// releaseColumn is a column of the releases' table: sorted by its key,
// when it has one; as wide as the room left when its width is zero.
type releaseColumn struct {
	label, key string
	width      float32
	end        bool
}

var releaseColumns = []releaseColumn{
	{label: "indexers.protocol", width: 72},
	{label: "indexers.age", key: "age", width: 64},
	{label: "indexers.releaseTitle", key: "title"},
	{label: "indexers.indexer", key: "indexer", width: 96},
	{label: "indexers.size", key: "size", width: 72, end: true},
	{label: "indexers.grabs", key: "grabs", width: 52, end: true},
	{label: "indexers.peers", key: "peers", width: 64, end: true},
	{label: "indexers.category", width: 88},
	{width: 88},
}

// releaseCell builds a cell of a column in the releases' table.
func releaseCell(col releaseColumn, fn func()) {
	attrs := []mygostyle.Attr{mygostyle.Align(mygostyle.Center), mygostyle.NoShrink(true)}
	if col.width == 0 {
		attrs = append(attrs, mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(160))
	} else {
		attrs = append(attrs, mygostyle.Width(col.width))
	}
	if col.end {
		attrs = append(attrs, mygostyle.Justify(mygostyle.End))
	}
	ui.Row().Style(attrs...).Children(fn)
}

// releaseTable builds a page of releases as a table, as Prowlarr's search
// lists them; a column's heading sorts by it.
func (a *App) releaseTable(server string, sr *serverReleases, releases []*acquisitionv1.Release) {
	st := &a.settingsState.indexers
	colors := style.Colors()
	ui.Row().Key("head").Style(mygostyle.Padding(8, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		for _, col := range releaseColumns {
			col := col
			releaseCell(col, func() {
				if col.label == "" {
					return
				}
				label := style.T(col.label)
				if col.key == "" {
					style.Text(ui.Text(label), style.Type().Footnote).Style(mygostyle.FontWeight(500), mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
					return
				}
				hovered := ui.NewSignal(false)
				b := ui.ButtonBase().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Label(label).OnHover(hovered.Set)
				fgColor := mygostyle.TextColor(func() mygostyle.Color {
					if hovered.Get() {
						return style.Color(colors.TextPrimary)
					}
					return style.Color(colors.TextSecondary)
				})
				b.Children(func() {
					style.Text(ui.Text(label), style.Type().Footnote).Style(mygostyle.FontWeight(500), fgColor, mygostyle.SingleLine(true))
					if st.sort.key == col.key {
						iconAttrs := []mygostyle.Attr{mygostyle.Width(12), mygostyle.Height(12), fgColor}
						if !st.sort.desc {
							iconAttrs = append(iconAttrs, mygostyle.Rotate(180))
						}
						ui.Icon(style.Icon("expand", false)).Style(iconAttrs...)
					}
				})
				b.OnClick(func() {
					desc := col.key == "size" || col.key == "grabs" || col.key == "peers"
					if st.sort.key == col.key {
						desc = !st.sort.desc
					}
					st.sort = releaseSort{key: col.key, desc: desc}
					a.dirty()
				})
			})
		}
	})
	for _, r := range releases {
		ui.Box().Key("divider-"+releaseKey(r)).Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
		a.releaseLine(server, sr, r)
	}
}

// releaseLine builds a release's row of the table.
func (a *App) releaseLine(server string, sr *serverReleases, r *acquisitionv1.Release) {
	colors := style.Colors()
	torrent := isTorrent(r)
	text := func(s string, fg design.Color) {
		style.Text(ui.Text(s), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(fg)), mygostyle.SingleLine(true))
	}
	ui.Row().Style(mygostyle.Padding(8, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		for i, col := range releaseColumns {
			releaseCell(col, func() {
				switch i {
				case 0:
					protocolBadge(r.GetProtocol())
				case 1:
					text(releaseAge(r), colors.TextSecondary)
				case 2:
					style.Text(ui.Text(r.GetTitle()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Shrink(1), mygostyle.MinWidth(0)).Selectable()
				case 3:
					text(r.GetIndexerName(), colors.TextSecondary)
				case 4:
					if r.GetSize() > 0 {
						text(sizeOf(r.GetSize()), colors.TextPrimary)
					}
				case 5:
					if r.GetGrabs() > 0 {
						text(strconv.Itoa(int(r.GetGrabs())), colors.TextSecondary)
					}
				case 6:
					if torrent {
						text(strconv.Itoa(int(r.GetSeeders()))+" / "+strconv.Itoa(int(r.GetPeers())), colors.TextPrimary)
					}
				case 7:
					text(categoryNames(r.GetCategories()), colors.TextSecondary)
				case 8:
					a.releaseActions(server, sr, r)
				}
			})
		}
	})
}

// protocolBadge builds the badge of a release's protocol.
func protocolBadge(protocol acquisitionv1.DownloadProtocol) {
	colors := style.Colors()
	bg, fg, label := colors.Fill, colors.TextSecondary, releaseProtocol(protocol)
	if protocol == acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT {
		bg, fg = colors.FillSelected, colors.TextPrimary
	}
	ui.Box().Style(mygostyle.Padding(2, 6), mygostyle.Radius(4), mygostyle.Background(style.Color(bg))).Children(func() {
		style.Text(ui.Text(label), style.Type().Caption).Style(mygostyle.FontWeight(500), mygostyle.TextColor(style.Color(fg)), mygostyle.SingleLine(true))
	})
}

// releaseItem builds a release where the table has no room: its title,
// and what the table's columns would tell, in a line under it.
func (a *App) releaseItem(server string, sr *serverReleases, r *acquisitionv1.Release) {
	colors := style.Colors()
	protocol := releaseProtocol(r.GetProtocol())
	var peers string
	if isTorrent(r) {
		peers = style.T("acquire.peers", "seeders", r.GetSeeders(), "peers", r.GetPeers())
	}
	var size string
	if r.GetSize() > 0 {
		size = sizeOf(r.GetSize())
	}
	ui.Row().Style(mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
			style.Text(ui.Text(r.GetTitle()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			footnote(joinDetail(protocol, releaseAge(r), r.GetIndexerName(), size, peers, categoryNames(r.GetCategories())), false)
		})
		a.releaseActions(server, sr, r)
	})
}

// releaseActions builds the release's page on the indexer, opened in the
// browser, copying its magnet link, and sending it to a download client.
func (a *App) releaseActions(server string, sr *serverReleases, r *acquisitionv1.Release) {
	c := ui.Current()
	colors := style.Colors()
	k := releaseKey(r)
	s := sr.sends[k]
	if s == nil {
		s = &releaseSend{}
		sr.sends[k] = s
	}
	ui.Row().Style(mygostyle.Gap(2), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.End), mygostyle.Width(mygostyle.Fill)).Children(func() {
		if u := r.GetInfoUrl(); u != "" && a.opts.OpenURL != nil {
			releaseAction("info", "external", style.T("indexers.info"), colors.TextSecondary, false, func() {
				_ = a.opts.OpenURL(u)
			})
		}
		if m := r.GetMagnetUrl(); m != "" {
			label, icon, fg := style.T("indexers.magnet"), "magnet", colors.TextSecondary
			if s.copied {
				label, icon, fg = style.T("indexers.magnetCopied"), "check", colors.Success
			}
			releaseAction("magnet", icon, label, fg, false, func() {
				c.WriteClipboard(m)
				s.copied = true
			})
		}
		label, icon, fg := style.T("indexers.send"), "downloads", colors.AccentText
		switch {
		case s.client != "":
			label, icon, fg = style.T("indexers.sent", "client", s.client), "check", colors.Success
		case s.err != nil:
			label, icon, fg = errorMessage(s.err), "error", colors.Danger
		case s.busy:
			fg = colors.TextTertiary
		}
		releaseAction("send", icon, label, fg, s.busy || s.client != "", func() {
			s.busy, s.err = true, nil
			go func() {
				res, err := a.downloadService(server).GrabRelease(a.ctx, acquisitionv1.GrabReleaseRequest_builder{Release: r}.Build())
				a.opts.Update(func() {
					s.busy, s.err = false, err
					if err == nil {
						s.client = cmpOr(res.GetClientName(), "?")
					}
				})
			}()
		})
	})
}

// releaseAction builds a button of an icon acting on a release, its label
// its tooltip.
func releaseAction(key, icon, label string, fg design.Color, disabled bool, onClick func()) {
	colors := style.Colors()
	attrs := []mygostyle.Attr{
		mygostyle.Width(28),
		mygostyle.Height(28),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
	}
	if !disabled {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(label).Tooltip(label).Disabled(disabled)
	b.Children(func() {
		ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(fg)))
	})
	if !disabled && onClick != nil {
		dirty := currentDirty()
		b.OnClick(func() {
			onClick()
			dirty()
		})
	}
}

// toolLink builds a tool's link in the settings' sidebar, with its pin,
// shown while pinned or pointed at.
func (a *App) toolLink(s settingsSection, selected bool) {
	colors := style.Colors()
	rowHovered := ui.NewSignal(false)
	row := ui.Box().Key("tool-" + s.id).OnHover(rowHovered.Set)
	row.Children(func() {
		a.sidebarLink(s, selected)
		on := a.pinned(s.id)
		label := style.T("settings.pin")
		fg := colors.TextTertiary
		if on {
			label, fg = style.T("settings.unpin"), colors.AccentText
		}
		ui.Show(func() bool { return on || rowHovered.Get() }, func() {
			ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Right(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				pinHovered := ui.NewSignal(false)
				b := ui.ButtonBase().Key("pin").Style(mygostyle.Width(24), mygostyle.Height(24), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Label(label).Tooltip(label).Selected(on).OnHover(pinHovered.Set)
				b.Children(func() {
					ui.Icon(style.Icon("pin", on)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(func() mygostyle.Color {
						if pinHovered.Get() && !on {
							return style.Color(colors.TextPrimary)
						}
						return style.Color(fg)
					}))
				})
				b.OnClick(func() {
					a.togglePin(s.id)
					a.dirty()
				})
			})
		})
	})
}

// toolTile builds a tool's icon on its colored tile, size DIPs wide, in
// the app's sidebar.
func toolTile(icon string, color mygostyle.Color, size float32) {
	ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(size/4), mygostyle.Background(color), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		ui.Icon(style.Icon(icon, true)).Style(mygostyle.Width(size*0.62), mygostyle.Height(size*0.62), mygostyle.TextColor(mygostyle.RGB(255, 255, 255)))
	})
}

package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// productionStatuses name where a title is in its making and run.
var productionStatuses = map[pluginv1.ProductionStatus]string{
	pluginv1.ProductionStatus_PRODUCTION_STATUS_RUMORED:         "discover.statusRumored",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_PLANNED:         "discover.statusPlanned",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_IN_PRODUCTION:   "discover.statusInProduction",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_POST_PRODUCTION: "discover.statusPostProduction",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_RELEASED:        "discover.statusReleased",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_CANCELED:        "discover.statusCanceled",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_PILOT:           "discover.statusPilot",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_RETURNING:       "discover.statusReturning",
	pluginv1.ProductionStatus_PRODUCTION_STATUS_ENDED:           "discover.statusEnded",
}

// crewJobs are the jobs Seerr shows first of a title's crew, in its order,
// after a series' creators.
var crewJobs = []string{"Director", "Creator", "Screenplay", "Writer", "Original Music Composer", "Composer", "Editor", "Producer", "Co-Producer", "Executive Producer", "Animation"}

// kindJobs are the jobs of credits without a more specific one.
var kindJobs = map[libraryv1.CreditKind]string{
	libraryv1.CreditKind_CREDIT_KIND_DIRECTOR: "Director",
	libraryv1.CreditKind_CREDIT_KIND_CREATOR:  "Creator",
	libraryv1.CreditKind_CREDIT_KIND_WRITER:   "Writer",
	libraryv1.CreditKind_CREDIT_KIND_COMPOSER: "Composer",
	libraryv1.CreditKind_CREDIT_KIND_PRODUCER: "Producer",
}

// jobRank returns where a crew credit comes among the leading crew, as
// Seerr orders it: a series' creators, then by crewJobs.
func jobRank(e creditEntry) int {
	if e.kind == libraryv1.CreditKind_CREDIT_KIND_CREATOR {
		return -1
	}
	job := e.role
	if job == "" {
		job = kindJobs[e.kind]
	}
	if i := slices.Index(crewJobs, job); i >= 0 {
		return i
	}
	return len(crewJobs)
}

// titleCredits returns a discovered title's credits, an actor credited
// for several characters once.
func titleCredits(title *acquisitionv1.Title) []creditEntry {
	seen := map[string]bool{}
	var out []creditEntry
	for _, cr := range title.GetCredits() {
		e := creditEntry{
			name: cr.GetName(), role: cr.GetRole(), kind: cr.GetKind(), order: cr.GetOrder(),
			photo: sized(cr.GetImageUrl(), 185), tmdb: cr.GetExternalIds()["tmdb"],
		}
		if e.cast() {
			id := e.tmdb + "|" + e.name
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		out = append(out, e)
	}
	return out
}

// regionName names an ISO 3166-1 country in the app's language.
func regionName(code string) string {
	c := ui.Current()
	region, err := language.ParseRegion(code)
	if err != nil {
		return code
	}
	name := code
	if namer := display.Regions(language.Make(c.Locale())); namer != nil {
		if n := namer.Name(region); n != "" {
			name = n
		}
	} else if n := display.Regions(language.English).Name(region); n != "" {
		name = n
	}
	return name
}

// countryName names an ISO 3166-1 country in the app's language, after
// its flag.
func countryName(code string) string {
	name := regionName(code)
	if _, err := language.ParseRegion(code); err == nil && len(code) == 2 {
		var flag strings.Builder
		for _, r := range strings.ToUpper(code) {
			flag.WriteRune(0x1F1A5 + r)
		}
		return flag.String() + " " + name
	}
	return name
}

// moneyText formats US dollars as the web UI's, without cents.
func moneyText(dollars int64) string {
	if dollars <= 0 {
		return ""
	}
	s := strconv.FormatInt(dollars, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return "$" + b.String()
}

// titleOverview builds a discovered title's overview, leading crew and
// keywords beside its collection and facts, as Seerr's. On the
// television it is a region of the page's flow, its two columns side by
// side (docs/tv.md §6.3).
func (a *App) titleOverview(server string, title *acquisitionv1.Title) {
	a.inFlow(func() {
		ui.Row().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.GapX(32), mygostyle.GapY(32), mygostyle.Align(mygostyle.Start), mygostyle.Wrap(true)).Children(func() {
			a.inColumn(func() { a.overviewColumn(server, title) })
			a.inColumn(func() {
				a.marked(focusMarks{beside: true}, func() {
					ui.Column().Style(mygostyle.Basis(320), mygostyle.MaxWidth(380), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(24)).Children(func() {
						a.collectionCard(server, title)
						a.titleFactBox(server, title)
					})
				})
			})
		})
	})
}

// overviewColumn builds a title's tagline, overview, leading crew and
// keywords.
func (a *App) overviewColumn(server string, title *acquisitionv1.Title) {
	colors := style.Colors()
	ui.Column().Style(mygostyle.Basis(480), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(16)).Children(func() {
		if t := title.GetTagline(); t != "" {
			style.Text(ui.Text(t), style.Type().Title3).Style(mygostyle.FontWeight(400), mygostyle.Italic(true), mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
		style.Text(ui.Text(style.T("discover.overview")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
		overview := title.GetOverview()
		if overview == "" {
			overview = style.T("discover.noOverview")
		}
		style.Text(ui.Text(overview), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
		a.leadingCrew(server, titleCredits(title), func() {
			a.router.Push(titlePath(server, title.GetMediaKind(), title.GetTmdbId()) + "/crew")
			a.dirty()
		})
		a.marked(focusMarks{block: "keywords"}, func() {
			a.keywords(server, title)
		})
	})
}

// leadingCrew builds the leading crew, as Seerr's: six of them, a series'
// creators first, then by the jobs Seerr shows first, each opening their
// page; and under them the link to the whole crew.
func (a *App) leadingCrew(server string, credits []creditEntry, more func()) {
	type ranked struct {
		e    creditEntry
		rank int
	}
	var crew []ranked
	for _, e := range credits {
		if !e.cast() && crewRank(e.kind) < len(crewLabels) {
			crew = append(crew, ranked{e, jobRank(e)})
		}
	}
	if len(crew) == 0 {
		return
	}
	slices.SortStableFunc(crew, func(x, y ranked) int { return x.rank - y.rank })
	names := make([]creditEntry, 0, 6)
	for _, r := range crew[:min(len(crew), 6)] {
		names = append(names, r.e)
	}
	ui.Column().Style(mygostyle.Gap(12), mygostyle.Padding(8, 0, 0)).Children(func() {
		a.marked(focusMarks{block: "crew", beside: true}, func() {
			a.crewNames(server, names)
		})
		a.marked(focusMarks{block: "crew", beside: true, end: true}, func() {
			a.crewMore().OnClick(func() {
				more()
			})
		})
	})
}

// keywords builds a title's keywords as pills, each opening the popular
// titles of the keyword where a catalog can filter by it.
func (a *App) keywords(server string, title *acquisitionv1.Title) {
	refs := title.GetKeywordRefs()
	if len(refs) == 0 {
		for _, k := range title.GetKeywords() {
			refs = append(refs, pluginv1.Reference_builder{Name: &k}.Build())
		}
	}
	if len(refs) == 0 {
		return
	}
	colors := style.Colors()
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true), mygostyle.Padding(8, 0, 0)).Children(func() {
		for i, k := range refs {
			linked := k.GetId() != "" && a.alikePath(server, title.GetMediaKind(), catalogFilter{Keywords: namedOf([]*pluginv1.Reference{k})}) != ""
			if !linked {
				style.Text(ui.Text(k.GetName()).Key(i), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Padding(4, 12), mygostyle.Radius(design.RadiusFull), mygostyle.Background(style.Color(colors.Fill)))
				continue
			}
			b := ui.ButtonBase().Key(i).Label(k.GetName())
			fg := style.Color(colors.TextPrimary)
			attrs := []mygostyle.Attr{mygostyle.Padding(4, 12), mygostyle.Radius(design.RadiusFull), mygostyle.Background(style.Color(colors.Fill))}
			if a.tvLink(b, design.RadiusFull) {
				fg = mygostyle.RGB(0, 0, 0)
			} else {
				attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))))
			}
			b.Style(attrs...)
			b.Children(func() {
				style.Text(ui.Text(k.GetName()), style.Type().Footnote).Style(mygostyle.TextColor(fg))
			})
			b.OnClick(func() {
				a.router.Push(a.alikePath(server, title.GetMediaKind(), catalogFilter{Keywords: namedOf([]*pluginv1.Reference{k})}))
				a.dirty()
			})
		}
	})
}

// collectionCard builds a movie's collection as Seerr's card: its
// backdrop and name, opening its page.
func (a *App) collectionCard(server string, title *acquisitionv1.Title) {
	id64, _ := strconv.ParseInt(title.GetExternalIds()["tmdb_collection"], 10, 32)
	id := int32(id64)
	if id <= 0 {
		return
	}
	col := a.collection(server, id).value
	name := col.GetName()
	if name == "" {
		name = title.GetCollectionName()
	}
	if name == "" {
		name = style.T("item.collection")
	}
	white := mygostyle.RGB(255, 255, 255)
	hoveredSig := ui.NewSignal(false)
	b := ui.ButtonBase().Style(mygostyle.Height(80), mygostyle.Radius(14), mygostyle.Overflow(mygostyle.Clip), mygostyle.Align(mygostyle.Center), mygostyle.Background(style.Color(design.DarkColors.SurfaceRaised))).Label(name).OnHover(hoveredSig.Set)
	focused := a.tvFocus(b, false)
	if focused {
		artRing(b, true)
	}
	b.Children(func() {
		backdrop := col.GetBackdropUrl()
		if backdrop == "" {
			backdrop = col.GetPosterUrl()
		}
		if bitmap := a.opts.Images.Get(sized(backdrop, 780), 380, scale); bitmap != nil {
			imgAttrs := []mygostyle.Attr{mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)}
			if focused {
				imgAttrs = append(imgAttrs, mygostyle.Scale(1.05))
			} else {
				imgAttrs = append(imgAttrs, hoverStyle(hoveredSig, mygostyle.Scale(1.05)))
			}
			ui.Image(bitmap).Fit(ui.Cover).Style(imgAttrs...)
		}
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.45)}, {At: 1, Color: mygostyle.RGBA(0, 0, 0, 0.8)}},
		}))
		// Above the backdrop and its gradient, which are drawn after the flow.
		ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(16), mygostyle.Right(16), mygostyle.Bottom(0), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(name), style.Type().Headline).Style(mygostyle.TextColor(white), mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0))
			style.Text(ui.Text(style.T("collection.view")), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(white), mygostyle.Padding(4, 12), mygostyle.Radius(design.RadiusFull), mygostyle.Background(white.Alpha(0.2)), mygostyle.NoShrink(true))
		})
	})
	b.OnClick(func() {
		a.router.Push(collectionPath(server, id))
		a.dirty()
	})
}

// ratings loads a title's ratings elsewhere.
func (a *App) ratings(server string, kind acquisitionv1.MediaKind, tmdb int32) *task[[]*pluginv1.Rating] {
	st := &a.discoveredState
	return load(a, taskIn(&st.ratings, key(server, kind, tmdb)), key("ratings", server, kind, tmdb, a.generation), func(ctx context.Context) ([]*pluginv1.Rating, error) {
		res, err := a.discoverService(server).GetRatings(ctx, acquisitionv1.GetRatingsRequest_builder{MediaKind: &kind, TmdbId: &tmdb}.Build())
		return res.GetRatings(), err
	})
}

// ratingOrder are the ratings shown beside TMDB's score, in Seerr's order.
var ratingOrder = []pluginv1.RatingSource{
	pluginv1.RatingSource_RATING_SOURCE_ROTTEN_TOMATOES_CRITICS,
	pluginv1.RatingSource_RATING_SOURCE_ROTTEN_TOMATOES_AUDIENCE,
	pluginv1.RatingSource_RATING_SOURCE_IMDB,
	pluginv1.RatingSource_RATING_SOURCE_DOUBAN,
}

// titleRatings builds a title's ratings as Seerr's: Rotten Tomatoes', IMDb's
// and Douban's, then TMDB's score, each opening its page. Douban's logo,
// which the services' logos lack, is its name on its green.
func (a *App) titleRatings(server string, title *acquisitionv1.Title) {
	kind, tmdb := title.GetMediaKind(), title.GetTmdbId()
	rs := a.ratings(server, kind, tmdb).value
	type shown struct {
		logo            string
		score, tip, url string
	}
	var all []shown
	for _, src := range ratingOrder {
		for _, r := range rs {
			if r.GetSource() != src {
				continue
			}
			fresh := r.GetScore() >= 60
			switch src {
			case pluginv1.RatingSource_RATING_SOURCE_DOUBAN:
				all = append(all, shown{"", fmt.Sprintf("%.1f", r.GetScore()), style.T("discover.doubanScore", "votes", compactCount(r.GetVotes())), r.GetUrl()})
			case pluginv1.RatingSource_RATING_SOURCE_IMDB:
				all = append(all, shown{"imdb", fmt.Sprintf("%.1f", r.GetScore()), style.T("discover.imdbScore", "votes", compactCount(r.GetVotes())), r.GetUrl()})
			case pluginv1.RatingSource_RATING_SOURCE_ROTTEN_TOMATOES_CRITICS:
				tip := style.T("discover.tomatometer")
				if r.GetCertified() {
					tip = style.T("discover.tomatometerCertified")
				}
				logo := "rt-fresh"
				if !fresh {
					logo = "rt-rotten"
				}
				all = append(all, shown{logo, fmt.Sprintf("%.0f%%", r.GetScore()), tip, r.GetUrl()})
			default:
				logo := "rt-aud-fresh"
				if !fresh {
					logo = "rt-aud-rotten"
				}
				all = append(all, shown{logo, fmt.Sprintf("%.0f%%", r.GetScore()), style.T("discover.audienceScore"), r.GetUrl()})
			}
		}
	}
	if title.GetVoteCount() > 0 {
		all = append(all, shown{"tmdb-wide", fmt.Sprintf("%.0f%%", title.GetCommunityRating()*10), style.T("discover.tmdbScore"), tmdbURL(kind, tmdb)})
	}
	if len(all) == 0 {
		return
	}
	colors := style.Colors()
	ui.Row().Style(mygostyle.Padding(10, 16), mygostyle.GapX(16), mygostyle.GapY(4), mygostyle.Justify(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		for i, s := range all {
			hovered := ui.NewSignal(false)
			b := ui.ButtonBase().Key(i).Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Label(s.tip).Tooltip(s.tip).OnHover(hovered.Set)
			fg := style.Color(colors.TextPrimary)
			lit := a.tvLink(b, 6)
			if lit {
				fg = mygostyle.RGB(0, 0, 0)
			}
			b.Children(func() {
				// The logos 20 high, TMDB's wide one 16, as the web UI's.
				if s.logo == "" {
					ui.Row().Style(mygostyle.Height(20), mygostyle.Padding(0, 4), mygostyle.Radius(4), mygostyle.Align(mygostyle.Center), mygostyle.Background(mygostyle.RGB(0x00, 0xB5, 0x1D))).Children(func() {
						style.Text(ui.Text(style.T("discover.douban")), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.RGB(255, 255, 255)))
					})
				} else {
					logo, h := style.Service(s.logo, false), float32(20)
					if s.logo == "tmdb-wide" {
						h = 16
					}
					w, lh := logo.Size()
					ui.Image(logo).Style(mygostyle.Width(h*w/lh), mygostyle.Height(h)).Label(s.tip)
				}
				tAttrs := []mygostyle.Attr{mygostyle.FontWeight(600), mygostyle.TextColor(fg)}
				if !lit {
					tAttrs = append(tAttrs, hoverStyle(hovered, mygostyle.Underline(true)))
				}
				style.Text(ui.Text(s.score), style.Type().Callout).Style(tAttrs...)
			})
			b.OnClick(func() {
				if s.url != "" && a.opts.OpenURL != nil {
					_ = a.opts.OpenURL(s.url)
				}
			})
		}
	})
}

// compactCount formats a count as the web UI's compact numbers, such as
// 1.2M.
func compactCount(n int64) string {
	f := float64(n)
	switch {
	case n >= 1_000_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", f/1e9), ".0") + "B"
	case n >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", f/1e6), ".0") + "M"
	case n >= 1_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", f/1e3), ".0") + "K"
	}
	return strconv.FormatInt(n, 10)
}

// tmdbURL returns a title's page on TMDB in the app's language.
func tmdbURL(kind acquisitionv1.MediaKind, tmdb int32) string {
	c := ui.Current()
	k := "movie"
	if kind == acquisitionv1.MediaKind_MEDIA_KIND_SERIES {
		k = "tv"
	}
	return fmt.Sprintf("https://www.themoviedb.org/%s/%d?language=%s", k, tmdb, c.Locale())
}

// titleLinks returns the links of a title elsewhere, as Seerr's.
func titleLinks(title *acquisitionv1.Title, ratings []*pluginv1.Rating) []externalLink {
	series := title.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES
	tmdb := title.GetTmdbId()
	imdb := title.GetExternalIds()["imdb"]
	tvdb := title.GetExternalIds()["tvdb"]
	if tvdb == "" && title.GetTvdbId() > 0 {
		tvdb = strconv.Itoa(int(title.GetTvdbId()))
	}
	links := []externalLink{{"TMDB", tmdbURL(title.GetMediaKind(), tmdb)}}
	if series && tvdb != "" {
		links = append(links, externalLink{"TVDB", "https://www.thetvdb.com/dereferrer/series/" + tvdb})
	}
	if imdb != "" {
		links = append(links, externalLink{"IMDb", "https://www.imdb.com/title/" + imdb})
	}
	for _, r := range ratings {
		if src := r.GetSource(); src != pluginv1.RatingSource_RATING_SOURCE_IMDB && src != pluginv1.RatingSource_RATING_SOURCE_DOUBAN && r.GetUrl() != "" {
			links = append(links, externalLink{"Rotten Tomatoes", r.GetUrl()})
			break
		}
	}
	if imdb != "" {
		kind := "movies"
		if series {
			kind = "shows"
		}
		links = append(links,
			externalLink{"Trakt", "https://trakt.tv/" + kind + "/" + imdb},
			externalLink{"Simkl", "https://api.simkl.com/redirect?to=Simkl&imdb=" + imdb})
	}
	if !series {
		links = append(links, externalLink{"Letterboxd", fmt.Sprintf("https://letterboxd.com/tmdb/%d", tmdb)})
	}
	return links
}

// serviceLogos are the logos of titleLinks' links, and of the sites the
// server names its items' links by, by name, as Seerr's: each as wide as
// Seerr's, the mono ones white alone and drawn in the text's color.
var serviceLogos = map[string]struct {
	logo  string
	width float32
	mono  bool
}{
	"TMDB":            {"tmdb", 32, false},
	"TVDB":            {"tvdb", 36, true},
	"TheTVDB":         {"tvdb", 36, true},
	"IMDb":            {"imdb", 32, false},
	"Rotten Tomatoes": {"rt", 56, false},
	"Trakt":           {"trakt", 32, false},
	"Simkl":           {"simkl", 32, true},
	"Letterboxd":      {"letterboxd", 32, false},
}

// serviceLinks builds links elsewhere whose names serviceLogos has as
// their logos.
func (a *App) serviceLinks(links []externalLink) {
	for i, l := range links {
		s := serviceLogos[l.name]
		a.logoLink(l.name, func(fg mygostyle.Color) {
			logo := style.Service(s.logo, s.mono)
			w, h := logo.Size()
			if s.mono {
				ui.Icon(logo).Style(mygostyle.Width(s.width), mygostyle.Height(s.width*h/w), mygostyle.TextColor(fg))
			} else {
				ui.Image(logo).Style(mygostyle.Width(s.width), mygostyle.Height(s.width*h/w))
			}
		}).Key(i).OnClick(func() {
			_ = a.opts.OpenURL(l.url)
		})
	}
}

// logoLink builds a link elsewhere as its logo, which logo builds in the
// color given, faint until hovered or focused, as the web UI's.
func (a *App) logoLink(label string, logo func(fg mygostyle.Color)) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label)
	fg := style.Color(style.Colors().TextPrimary)
	attrs := []mygostyle.Attr{mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)}
	if a.tvLink(b, 6) {
		fg = mygostyle.RGB(0, 0, 0)
	} else {
		attrs = append(attrs, mygostyle.Opacity(0.5), mygostyle.Hover(mygostyle.Opacity(1)))
	}
	b.Style(attrs...)
	b.Children(func() { logo(fg) })
	return b
}

// minStudios are the studios shown before Show More.
const minStudios = 5

// titleFactBox builds a discovered title's facts in a bordered box, as
// Seerr's: its ratings, then each fact its label beside its value, its
// streaming services, and its links elsewhere.
func (a *App) titleFactBox(server string, title *acquisitionv1.Title) {
	colors := style.Colors()
	st := &a.discoveredState
	series := title.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES
	kind := title.GetMediaKind()
	divider := func(i int) {
		if i > 0 {
			ui.Box().Key(key("divider", i)).Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
		}
	}
	n := 0
	row := func(label string, values func()) {
		divider(n)
		n++
		ui.Row().Key(label).Style(mygostyle.Padding(10, 16), mygostyle.Gap(16), mygostyle.Align(mygostyle.Start), mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
			style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.NoShrink(true))
			ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Align(mygostyle.End)).Children(values)
		})
	}
	value := func(text string) {
		style.Text(ui.Text(text).Key(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.End)).Selectable()
	}
	linked := func(text string, f catalogFilter) {
		path := a.alikePath(server, kind, f)
		if path == "" {
			value(text)
			return
		}
		hovered := ui.NewSignal(false)
		b := ui.ButtonBase().Key(text).Style(mygostyle.Cursor(mygostyle.CursorPointer)).Label(text).OnHover(hovered.Set)
		lit := a.tvLink(b, 6)
		b.Children(func() {
			tAttrs := []mygostyle.Attr{mygostyle.TextAlign(mygostyle.End)}
			if lit {
				tAttrs = append(tAttrs, mygostyle.TextColor(mygostyle.RGB(0, 0, 0)))
			} else {
				tAttrs = append(tAttrs, mygostyle.TextColor(style.Color(colors.TextSecondary)), hoverStyle(hovered, mygostyle.Underline(true)))
			}
			style.Text(ui.Text(text), style.Type().Callout).Style(tAttrs...)
		})
		b.OnClick(func() {
			a.router.Push(path)
			a.dirty()
		})
	}
	rs := a.ratings(server, kind, title.GetTmdbId()).value
	ui.Column().Style(mygostyle.Radius(14), mygostyle.Overflow(mygostyle.Clip), mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border))).Children(func() {
		before := n
		a.titleRatings(server, title)
		if len(rs) > 0 || title.GetVoteCount() > 0 {
			n = before + 1
		}
		if o := title.GetOriginalTitle(); o != "" && title.GetOriginalLanguage() != discoverLanguage() {
			row(style.T("item.originalTitle"), func() { value(o) })
		}
		if s, ok := productionStatuses[title.GetProductionStatus()]; ok {
			row(style.T("item.status"), func() { value(style.T(s)) })
		}
		type release struct{ icon, label, date string }
		var releases []release
		if !series {
			for _, r := range []release{
				{"movies", style.T("discover.theatricalRelease"), title.GetTheatricalReleaseDate()},
				{"devices", style.T("item.digitalRelease"), title.GetDigitalReleaseDate()},
				{"collections", style.T("item.physicalRelease"), title.GetPhysicalReleaseDate()},
			} {
				if r.date != "" {
					releases = append(releases, r)
				}
			}
		}
		switch {
		case len(releases) > 0:
			label := style.T("discover.releaseDate")
			if len(releases) > 1 {
				label = style.T("discover.releaseDates")
			}
			row(label, func() {
				// Each date with the icon of how it was released, named on
				// hover.
				for _, r := range releases {
					ui.Row().Key(r.label).Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Tooltip(r.label).Children(func() {
						ui.Icon(style.Icon(r.icon, false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.TextSecondary))).Label(r.label)
						style.Text(ui.Text(dayText(r.date)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					})
				}
			})
		case title.GetPremiereDate() != "":
			label := style.T("item.released")
			if series {
				label = style.T("item.firstAired")
			}
			row(label, func() { value(dayText(title.GetPremiereDate())) })
		}
		if series && title.GetEndDate() != "" && title.GetProductionStatus() == pluginv1.ProductionStatus_PRODUCTION_STATUS_ENDED {
			row(style.T("item.lastAired"), func() { value(dayText(title.GetEndDate())) })
		}
		if series && title.GetNextAirDate() != "" {
			row(style.T("item.nextAirDate"), func() { value(dayText(title.GetNextAirDate())) })
		}
		if m := title.GetRuntimeMinutes(); m > 0 {
			label := style.T("item.runtime")
			if series {
				label = style.T("discover.episodeRuntime")
			}
			row(label, func() { value(style.T("time.minutes", "count", int(m))) })
		}
		if s := moneyText(title.GetRevenue()); s != "" {
			row(style.T("item.revenue"), func() { value(s) })
		}
		if s := moneyText(title.GetBudget()); s != "" {
			row(style.T("item.budget"), func() { value(s) })
		}
		if l := title.GetOriginalLanguage(); l != "" {
			row(style.T("item.originalLanguage"), func() { linked(languageName(l), catalogFilter{OriginalLanguage: l}) })
		}
		countries := title.GetProductionLocations()
		if codes := title.GetProductionCountries(); len(codes) > 0 {
			countries = nil
			for _, code := range codes {
				countries = append(countries, countryName(code))
			}
		}
		if len(countries) > 0 {
			row(style.T("item.country"), func() {
				for _, s := range countries {
					value(s)
				}
			})
		}
		studios := title.GetStudioRefs()
		if len(studios) == 0 {
			for _, s := range title.GetStudios() {
				studios = append(studios, pluginv1.Reference_builder{Name: &s}.Build())
			}
		}
		if len(studios) > 0 {
			label := style.T("item.studio")
			if series {
				label = style.T("item.networks")
			}
			row(label, func() {
				shown := studios
				if !st.allStudios {
					shown = studios[:min(len(studios), minStudios)]
				}
				for _, s := range shown {
					if s.GetId() == "" {
						value(s.GetName())
						continue
					}
					f := catalogFilter{Studios: namedOf([]*pluginv1.Reference{s})}
					if series {
						f = catalogFilter{Networks: namedOf([]*pluginv1.Reference{s})}
					}
					linked(s.GetName(), f)
				}
				if len(studios) > minStudios {
					label := style.T("discover.showMore")
					if st.allStudios {
						label = style.T("action.showLess")
					}
					b := ui.ButtonBase().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Label(label)
					fg := style.Color(colors.TextSecondary)
					if a.tvLink(b, 6) {
						fg = mygostyle.RGB(0, 0, 0)
					}
					b.Children(func() {
						style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(fg))
						chevronAttrs := []mygostyle.Attr{mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(fg)}
						if st.allStudios {
							chevronAttrs = append(chevronAttrs, mygostyle.Rotate(180))
						}
						ui.Icon(style.Icon("expand", false)).Style(chevronAttrs...)
					})
					b.OnClick(func() {
						st.allStudios = !st.allStudios
						a.dirty()
					})
				}
			})
		}
		if ps := title.GetWatchProviders(); len(ps) > 0 {
			divider(n)
			n++
			ui.Column().Style(mygostyle.Padding(10, 16), mygostyle.Gap(8)).Children(func() {
				style.Text(ui.Text(style.T("item.streaming")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary)))
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Wrap(true)).Children(func() {
					for i, p := range ps {
						if bitmap := a.opts.Images.Get(p.GetLogoUrl(), 32, scale); bitmap != nil {
							ui.Box().Key(i).Style(mygostyle.Width(32), mygostyle.Height(32), mygostyle.Radius(6), mygostyle.Overflow(mygostyle.Clip), mygostyle.Opacity(0.7)).Tooltip(p.GetName()).Children(func() {
								ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
							})
						} else {
							style.Text(ui.Text(p.GetName()).Key(i), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
						}
					}
				})
			})
		}
		divider(n)
		ui.Column().Style(mygostyle.Padding(12, 16), mygostyle.Align(mygostyle.Start)).Children(func() {
			ui.Row().Style(mygostyle.GapX(20), mygostyle.GapY(12), mygostyle.Justify(mygostyle.Start), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				// First Mavio's, opening the item when the server has it,
				// where Seerr links its media server.
				if id := title.GetItemId(); id != "" {
					a.logoLink(style.T("discover.openItem"), func(mygostyle.Color) {
						ui.Image(style.Wordmark).Style(mygostyle.Width(14*244.0/64), mygostyle.Height(14))
					}).OnClick(func() {
						a.router.Push("/item/" + server + "/" + id)
						a.dirty()
					})
				}
				if a.opts.OpenURL != nil {
					a.serviceLinks(titleLinks(title, rs))
				}
			})
		})
	})
}

// titleCreditsPage builds the whole cast and crew of a discovered title,
// which the cast's See All opens, or with crew its crew alone, by job,
// which View Full Crew opens, as Seerr's crew page.
func (a *App) titleCreditsPage(r *ui.Route, crew bool) {
	server, kind, tmdb := r.Param("server"), mediaKindOf(r.Param("kind")), tmdbParam(r)
	t := a.discoveredTitle(server, kind, tmdb)
	if taskStatus(t, func() { a.discoverState.titles[key(server, kind, tmdb)].key = "" }, nil) {
		return
	}
	title := style.T("item.cast")
	credits := titleCredits(t.value)
	if crew {
		title = style.T("credits.fullCrew")
		credits = slices.DeleteFunc(credits, creditEntry.cast)
	}
	r.Title(title)
	of := func(kind libraryv1.CreditKind) []creditEntry {
		var out []creditEntry
		for _, e := range credits {
			if e.kind == kind {
				out = append(out, e)
			}
		}
		slices.SortStableFunc(out, func(x, y creditEntry) int { return int(x.order - y.order) })
		return out
	}
	colors := style.Colors()
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Gap(24), mygostyle.Padding(0, 0, 40)).Children(func() {
			a.pageHeader(title, func() {
				style.Text(ui.Text(t.value.GetName()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			})
			if len(credits) == 0 {
				style.Text(ui.Text(style.T("credits.none")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Margin(0, style.Layout().Margin))
			}
			a.people(server, style.T("credits.cast"), of(libraryv1.CreditKind_CREDIT_KIND_ACTOR))
			a.people(server, style.T("credits.guestStars"), of(libraryv1.CreditKind_CREDIT_KIND_GUEST_STAR))
			for _, l := range crewLabels {
				a.people(server, style.T(l.label), of(l.kind))
			}
		})
	})
}

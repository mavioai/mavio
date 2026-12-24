package app

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// detailsState is an item's details page's state.
type detailsState struct {
	details task[*capiv1.Details]
	// season is the season of a series shown, its index among the
	// seasons, -1 until the next episode's season is known.
	season       int
	seasonDetail task[*capiv1.Details]
	source       int
	overviewOpen bool
	info         task[*itemInfo]
	// episodeInfo are the server's own episodes of the season shown;
	// scrolledTo tells that an episode's season scrolled to it.
	episodeInfo task[map[string]*libraryv1.Item]
	scrolledTo  bool
	more        moreState
	allStudios  bool // the studios shown past minStudios
	acquire     acquireState
	subs        itemSubsState
}

// details builds an item's details, as the web UI's
// (apps/web/src/screens/details.tsx): the header with the actions, the
// episodes, the cast, the extras, the collection, similar items, the
// recommendations, and the details at the foot.
func (a *App) details(r *ui.Route, server, id string) {
	st := a.detailStates[key(server, id)]
	if st == nil {
		st = &detailsState{season: -1}
		a.detailStates[key(server, id)] = st
	}
	t := load(a, &st.details, key("details", server, id, a.generation), func(ctx context.Context) (*capiv1.Details, error) {
		return a.getDetails(ctx, server, id)
	})
	if taskStatus(t, func() { st.details.key = "" }, nil) {
		return
	}
	d := t.value
	r.Title(d.GetCard().GetTitle())
	// Offline, or before the server answers, the core's details tell what
	// they can.
	info := a.loadInfo(st, server, id)
	credits := coreCredits(d)
	if info.value != nil {
		credits = a.libraryCredits(server, info.value.item.GetCredits())
	}
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Padding(0, 0, 40)).Children(func() {
			a.detailsHeader(st, d, info.value)
			ui.Column().Style(mygostyle.Gap(32), mygostyle.Padding(28, 0, 0)).Children(func() {
				a.episodes(st, d, info.value)
				a.castShelf(server, id, credits)
				if info.value != nil {
					a.extrasShelf(server, d, info.value.extras)
					a.collectionBanner(server, d, info.value.collection)
				}
				if similar := d.GetSimilar(); len(similar) > 0 {
					a.shelf(key("similar", server, id), style.T("item.similar"), nil, func() {
						for _, card := range similar {
							a.posterCard(card, style.Layout().Poster)
						}
					})
				}
				if info.value != nil {
					a.recommendations(info.value.item.GetItem())
					a.about(st, d, info.value, credits)
					a.acquisition(&st.acquire, server, info.value.item.GetItem())
					a.itemSubtitles(&st.subs, server, info.value.item.GetItem())
					a.itemIssues(server, info.value.item.GetItem())
				} else {
					a.facts(st, d)
				}
			})
		})
	})
	a.requestDialog(server)
	a.issueDialogs(server)
}

// mediaKindOfItem returns the kind of title discovery knows a movie or
// series as, unspecified for anything else.
func mediaKindOfItem(it *libraryv1.Item) acquisitionv1.MediaKind {
	switch it.GetKind() {
	case libraryv1.ItemKind_ITEM_KIND_MOVIE:
		return acquisitionv1.MediaKind_MEDIA_KIND_MOVIE
	case libraryv1.ItemKind_ITEM_KIND_SERIES:
		return acquisitionv1.MediaKind_MEDIA_KIND_SERIES
	}
	return acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED
}

// tmdbOfItem returns an item's TMDB ID, 0 for none.
func tmdbOfItem(it *libraryv1.Item) int32 {
	n, _ := strconv.ParseInt(it.GetExternalIds()["tmdb"], 10, 32)
	return int32(max(n, 0))
}

// recommendations builds the titles the discovery providers recommend to
// those who liked a movie or series, those in a library opening their
// details there.
func (a *App) recommendations(it *libraryv1.Item) {
	kind, tmdb := mediaKindOfItem(it), tmdbOfItem(it)
	if kind == acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED || tmdb == 0 {
		return
	}
	server, catalogs, _ := a.discovery()
	if server == "" {
		return
	}
	i := slices.IndexFunc(catalogs, func(cat *acquisitionv1.Catalog) bool {
		return cat.GetKind() == pluginv1.CatalogKind_CATALOG_KIND_RECOMMENDATIONS && slices.Contains(cat.GetMediaKinds(), kind)
	})
	if i < 0 {
		return
	}
	a.catalogShelf(server, catalogRow{catalogs[i], kind}, style.T("discover.recommendations"), tmdb)
}

func (a *App) getDetails(ctx context.Context, server, id string) (*capiv1.Details, error) {
	m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{GetDetails: capiv1.GetDetails_builder{ServerId: server, ItemId: id}.Build()}.Build())
	return m.GetDetails(), err
}

var episodeNumbers = regexp.MustCompile(`S(\d+):E(\d+)`)

// episodeName returns how an action names an episode: "S1 E2", else its
// title.
func episodeName(card *capiv1.Card) string {
	if m := episodeNumbers.FindStringSubmatch(card.GetSubtitle()); m != nil {
		return style.T("item.episodeShort", "season", m[1], "episode", m[2])
	}
	return card.GetTitle()
}

// nextEpisode returns the episode to watch next of episodes: the first
// unfinished one, else the first unplayed one, else the first.
func nextEpisode(episodes []*capiv1.Card) *capiv1.Card {
	if len(episodes) == 0 {
		return nil
	}
	for _, e := range episodes {
		if e.HasProgress() && e.GetProgress() > 0 && !e.GetPlayed() {
			return e
		}
	}
	for _, e := range episodes {
		if !e.GetPlayed() {
			return e
		}
	}
	return episodes[0]
}

// episodesOf returns the episodes shown of a series or season: a season's
// own, or those of the series' season shown.
func (a *App) episodesOf(st *detailsState, d *capiv1.Details) []*capiv1.Card {
	switch d.GetCard().GetKind() {
	case capiv1.CardKind_CARD_KIND_SEASON:
		return d.GetChildren()
	case capiv1.CardKind_CARD_KIND_SERIES:
		seasons := d.GetChildren()
		if len(seasons) == 0 {
			return nil
		}
		if st.season < 0 || st.season >= len(seasons) {
			st.season = 0
			for i, s := range seasons {
				if !s.GetPlayed() {
					st.season = i
					break
				}
			}
		}
		season := seasons[st.season]
		t := load(a, &st.seasonDetail, key("season", season.GetServerId(), season.GetItemId(), a.generation), func(ctx context.Context) (*capiv1.Details, error) {
			return a.getDetails(ctx, season.GetServerId(), season.GetItemId())
		})
		if t.loaded && t.err == nil && t.value.GetCard().GetItemId() == season.GetItemId() {
			return t.value.GetChildren()
		}
	}
	return nil
}

// detailsHeader builds the top of the details, as the web UI's: the
// artwork, and over its lower left the series an episode or season
// belongs to, the logo or title, the facts and badges, the overview and
// the actions. On the television the artwork fills 86 % of the screen,
// under the title at 72 points, two lines of overview and no tagline, the
// text at most 960 wide (docs/tv.md §6.2).
func (a *App) detailsHeader(st *detailsState, d *capiv1.Details, info *itemInfo) {
	c := ui.Current()
	card := d.GetCard()
	server := card.GetServerId()
	kind := card.GetKind()
	_, wh := windowSize(c)
	tv := style.TV()
	height := min(max(wh*0.7, 520), 700)
	// posterW is the width the poster is loaded at, posterPad the height
	// the header keeps above and below it.
	textWidth, posterW, posterPad, logoH, seriesLogoH, titleSize, longTitleSize := float32(640), float32(500), float32(80), float32(112), float32(48), float32(52), float32(36)
	if tv {
		height, textWidth, posterW, posterPad, logoH, seriesLogoH, titleSize, longTitleSize = wh*0.86, 960, 700, wh*0.2, 160, 80, 72, 52
	}
	textWidth = min(textWidth, a.contentWidth-2*style.Layout().Margin)
	white := mygostyle.RGB(255, 255, 255)
	inSeries := kind == capiv1.CardKind_CARD_KIND_EPISODE || kind == capiv1.CardKind_CARD_KIND_SEASON
	var it, series *libraryv1.Item
	if info != nil {
		it, series = info.item.GetItem(), info.series
	}
	// An episode or season wears its series' artwork where it has none.
	image := d.GetBackdrop().GetUrl()
	if image == "" && series != nil {
		image = a.imageOf(server, series.GetImages(), libraryv1.ImageKind_IMAGE_KIND_BACKDROP).GetUrl()
	}
	if image == "" && kind == capiv1.CardKind_CARD_KIND_EPISODE {
		image = card.GetThumb().GetUrl()
	}
	poster := ""
	if image == "" {
		poster = card.GetPoster().GetUrl()
	}
	logo := d.GetLogo().GetUrl()
	if inSeries {
		logo = ""
	}
	ui.Box().Style(mygostyle.Height(height), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(design.DarkColors.Surface))).DragWindow().Children(func() {
		if image != "" {
			if bitmap := a.opts.Images.Get(image, a.contentWidth, scale); bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0))
			}
		} else if bitmap := a.opts.Images.Get(poster, 400, scale); bitmap != nil {
			// Without a backdrop the poster, blurred, colors the header.
			ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Opacity(0.7), mygostyle.Scale(1.25)).Blur(48)
		}
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.82)}, {At: 0.45, Color: mygostyle.RGBA(0, 0, 0, 0.45)}, {At: 0.75, Color: mygostyle.RGBA(0, 0, 0, 0)}},
		}))
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 0,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.75)}, {At: 0.55, Color: mygostyle.RGBA(0, 0, 0, 0)}},
		}))
		blockPad := mygostyle.Padding(40)
		if tv {
			blockPad = mygostyle.Padding(0, style.Layout().Margin, wh*0.1)
		}
		block := ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), blockPad, mygostyle.Gap(40), mygostyle.Align(mygostyle.End), mygostyle.Justify(mygostyle.SpaceBetween))
		block.Children(func() {
			ui.Column().Style(mygostyle.MinWidth(0), mygostyle.MaxWidth(textWidth), mygostyle.Shrink(1), mygostyle.Gap(12)).Children(func() {
				if inSeries && it.GetSeriesId() != "" {
					a.seriesLink(server, it, series, seriesLogoH)
				}
				if kind == capiv1.CardKind_CARD_KIND_EPISODE && it.GetIndexNumber() > 0 {
					style.Text(ui.Text(style.T("item.episodeNumber", "season", it.GetParentIndexNumber(), "episode", it.GetIndexNumber())), style.Type().Headline).
						Style(mygostyle.TextColor(white.Alpha(0.85)))
				}
				if bitmap := a.opts.Images.Get(logo, 800, scale); bitmap != nil {
					ui.Image(bitmap).Fit(ui.Contain).Style(mygostyle.MaxWidth(textWidth*0.8), mygostyle.MaxHeight(logoH), mygostyle.AlignSelf(mygostyle.Start))
				} else {
					title := headerTitle(d)
					if utf8.RuneCountInString(title) > longTitle {
						titleSize = longTitleSize
					}
					style.Text(ui.Text(title), style.Type().Display).Style(mygostyle.FontSize(titleSize), mygostyle.FontWeight(700), mygostyle.LineHeight(1.05), mygostyle.TextColor(white), mygostyle.MaxLines(3))
				}
				if facts := detailFacts(d, it); facts != "" {
					style.Text(ui.Text(facts), style.Type().Callout).Style(mygostyle.TextColor(white.Alpha(0.8)))
				}
				badges := detailBadges(d, a.chosenSource(st, d, info))
				several := len(a.servers) > 1 && d.GetServerName() != ""
				if len(badges) > 0 || several || info != nil {
					ui.Row().Style(mygostyle.GapX(12), mygostyle.GapY(6), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center)).Children(func() {
						for _, b := range badges {
							style.Text(ui.Text(b).Key(b), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(white.Alpha(0.9)), mygostyle.Padding(0, 6), mygostyle.Radius(4), mygostyle.BorderWidth(1), mygostyle.BorderColor(white.Alpha(0.5)))
						}
						if several {
							style.Text(ui.Text(d.GetServerName()), style.Type().Caption).Style(mygostyle.TextColor(white.Alpha(0.8)), mygostyle.Padding(0, 6), mygostyle.Radius(4), mygostyle.Background(white.Alpha(0.2)))
						}
						if info != nil {
							a.downloadBadge(&st.acquire, d.GetCard().GetServerId(), info.item.GetItem())
						}
					})
				}
				if d.GetTagline() != "" && !tv {
					style.Text(ui.Text(d.GetTagline()), style.Type().Headline).Style(mygostyle.TextColor(white.Alpha(0.9)))
				}
				a.headerOverview(st, d)
				a.actions(st, d, info)
			})
			// Without a backdrop the poster stands at the right, as tall as
			// the header allows and at most half its width, centered between
			// its top and bottom.
			if bitmap := a.opts.Images.Get(poster, posterW, scale); bitmap != nil {
				if bw, bh := bitmap.Size(); bw > 0 && bh > 0 {
					ph := height - posterPad
					pw := ph * float32(bw) / float32(bh)
					if most := a.contentWidth * 0.5; pw > most {
						pw, ph = most, most*float32(bh)/float32(bw)
					}
					ui.Box().Style(mygostyle.Width(pw), mygostyle.Height(ph), mygostyle.NoShrink(true), mygostyle.AlignSelf(mygostyle.Center), mygostyle.Radius(design.RadiusLg), mygostyle.Overflow(mygostyle.Clip), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.4)})).Children(func() {
						ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
					})
				}
			}
		})
	})
}

// longTitle is the length beyond which a header's title is a size smaller.
const longTitle = 40

// headerTitle returns the title of an item's header: a JAV work's led by
// its code.
func headerTitle(d *capiv1.Details) string {
	if t := d.GetTitle(); t != "" {
		return t
	}
	return d.GetCard().GetTitle()
}

// genreList joins genres by slashes, a line breaking between genres, not
// within one.
func genreList(genres []string) string {
	kept := make([]string, len(genres))
	for i, g := range genres {
		kept[i] = strings.ReplaceAll(g, " ", "\u00a0")
	}
	return strings.Join(kept, "\u00a0/ ")
}

// seriesLink builds the series an episode or season belongs to, its logo
// else its name, opening it.
func (a *App) seriesLink(server string, it, series *libraryv1.Item, logoH float32) {
	white := mygostyle.RGB(255, 255, 255)
	name := it.GetSeriesName()
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("series").Style(mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.AlignSelf(mygostyle.Start)).Label(name).OnHover(hovered.Set)
	lit := a.tvLink(b, design.RadiusSm)
	logo := a.imageOf(server, series.GetImages(), libraryv1.ImageKind_IMAGE_KIND_LOGO).GetUrl()
	b.Children(func() {
		if bitmap := a.opts.Images.Get(logo, 400, scale); bitmap != nil {
			ui.Image(bitmap).Fit(ui.Contain).Style(mygostyle.MaxWidth(400), mygostyle.MaxHeight(logoH))
			return
		}
		tAttrs := []mygostyle.Attr{mygostyle.SingleLine(true)}
		if lit {
			tAttrs = append(tAttrs, mygostyle.TextColor(mygostyle.RGB(0, 0, 0)))
		} else {
			tAttrs = append(tAttrs, mygostyle.TextColor(white.Alpha(0.85)), hoverStyle(hovered, mygostyle.TextColor(white)))
		}
		style.Text(ui.Text(name), style.Type().Headline).Style(tAttrs...)
	})
	b.OnClick(func() {
		a.router.Push("/item/" + server + "/" + it.GetSeriesId())
		a.dirty()
	})
}

// headerOverview builds the overview over the artwork: three lines, two on
// the television, which a click opens whole.
func (a *App) headerOverview(st *detailsState, d *capiv1.Details) {
	if d.GetOverview() == "" {
		return
	}
	white := mygostyle.RGB(255, 255, 255)
	attrs := []mygostyle.Attr{mygostyle.TextColor(white.Alpha(0.85))}
	switch {
	case style.TV():
		attrs = append(attrs, mygostyle.MaxLines(2))
	case !st.overviewOpen:
		attrs = append(attrs, mygostyle.MaxLines(3), mygostyle.Cursor(mygostyle.CursorPointer))
	}
	o := style.Text(ui.Text(d.GetOverview()), style.Type().Body).Style(attrs...)
	if !style.TV() && !st.overviewOpen {
		o.Tooltip(style.T("item.more"))
	}
	o.OnClick(func() {
		st.overviewOpen = !st.overviewOpen
		a.dirty()
	})
}

// detailFacts returns the line of an item's facts, as the web UI's: a
// series' years and seasons, an episode's air date, a season's episodes,
// else the year; the runtime but a series'; and the genres but an
// episode's.
func detailFacts(d *capiv1.Details, it *libraryv1.Item) string {
	card := d.GetCard()
	var facts []string
	switch card.GetKind() {
	case capiv1.CardKind_CARD_KIND_SERIES:
		if y := card.GetYear(); y > 0 {
			to := 0
			if it.HasEndDate() {
				to = it.GetEndDate().AsTime().Year()
			}
			switch {
			case to > 0 && to != int(y):
				facts = append(facts, fmt.Sprintf("%d–%d", y, to))
			case it.GetSeriesStatus() == libraryv1.SeriesStatus_SERIES_STATUS_CONTINUING || it == nil:
				facts = append(facts, fmt.Sprintf("%d–", y))
			default:
				facts = append(facts, fmt.Sprint(y))
			}
		}
		if n := len(d.GetChildren()); n > 0 {
			facts = append(facts, style.T("item.seasonCount", "count", n))
		}
	case capiv1.CardKind_CARD_KIND_SEASON:
		if card.GetYear() > 0 {
			facts = append(facts, fmt.Sprint(card.GetYear()))
		}
		if n := len(d.GetChildren()); n > 0 {
			facts = append(facts, style.T("item.episodeCount", "count", n))
		}
	case capiv1.CardKind_CARD_KIND_EPISODE:
		if d.HasPremiereMs() {
			facts = append(facts, time.UnixMilli(d.GetPremiereMs()).Format("Jan 2, 2006"))
		}
	default:
		if card.GetYear() > 0 {
			facts = append(facts, fmt.Sprint(card.GetYear()))
		}
	}
	if card.GetRuntimeMs() > 0 && card.GetKind() != capiv1.CardKind_CARD_KIND_SERIES {
		facts = append(facts, runtime(time.Duration(card.GetRuntimeMs())*time.Millisecond))
	}
	if genres := d.GetGenres(); len(genres) > 0 && card.GetKind() != capiv1.CardKind_CARD_KIND_EPISODE {
		facts = append(facts, genreList(genres[:min(len(genres), 3)]))
	}
	return joinFacts(facts)
}

// detailBadges returns the badges of an item and its version chosen: its
// content rating, the resolution, range and surround sound of the version,
// and CC where it has subtitles.
func detailBadges(d *capiv1.Details, s *libraryv1.MediaSource) []string {
	badges := []string{d.GetOfficialRating(), resolutionOf(s)}
	if v := videoOf(s); v != nil {
		badges = append(badges, rangeNames[v.GetRange()])
	}
	most := int32(0)
	subtitles := false
	for _, m := range s.GetStreams() {
		switch m.GetKind() {
		case libraryv1.StreamKind_STREAM_KIND_AUDIO:
			most = max(most, m.GetChannels())
		case libraryv1.StreamKind_STREAM_KIND_SUBTITLE:
			subtitles = true
		}
	}
	switch {
	case most >= 8:
		badges = append(badges, "7.1")
	case most >= 6:
		badges = append(badges, "5.1")
	}
	if subtitles {
		badges = append(badges, "CC")
	}
	return slices.DeleteFunc(badges, func(b string) bool { return b == "" })
}

// chosenSource returns the server's media source of the version chosen,
// nil until the item's info is loaded or for a copy on another server.
func (a *App) chosenSource(st *detailsState, d *capiv1.Details, info *itemInfo) *libraryv1.MediaSource {
	sources := d.GetSources()
	if info == nil || st.source >= len(sources) || sources[st.source].GetServerId() != d.GetCard().GetServerId() {
		return nil
	}
	id := sources[st.source].GetMediaSourceId()
	i := slices.IndexFunc(info.item.GetMediaSources(), func(s *libraryv1.MediaSource) bool { return s.GetId() == id })
	if i < 0 {
		return nil
	}
	return info.item.GetMediaSources()[i]
}

// actions builds the details' actions, as the web UI's: Play or Resume,
// of the item or of the episode to watch next, from the beginning, the
// trailer, favorite, played and the version to play; and under them the
// status line, with the progress, the episode's name, the time left and
// when it would end. On the television focus starts on Play. A movie or
// episode the library has no file for says so, and an administrator
// searches for it there when it is monitored.
func (a *App) actions(st *detailsState, d *capiv1.Details, info *itemInfo) {
	c := ui.Current()
	card := d.GetCard()
	white := mygostyle.RGB(255, 255, 255)
	tv := style.TV()
	target, label, position := card, "", d.GetPositionMs()
	// The episodes after the target, which play in a row.
	var following []*capiv1.Card
	switch card.GetKind() {
	case capiv1.CardKind_CARD_KIND_SERIES, capiv1.CardKind_CARD_KIND_SEASON:
		episodes := a.episodesOf(st, d)
		target = nextEpisode(episodes)
		if i := slices.Index(episodes, target); i >= 0 {
			following = episodes[i+1:]
		}
		position = 0
		if target != nil {
			name := episodeName(target)
			label = style.T("item.playEpisode", "episode", name)
			if target.HasProgress() && target.GetProgress() > 0 {
				label = style.T("item.resumeEpisode", "episode", name)
				position = int64(float64(target.GetRuntimeMs()) * float64(target.GetProgress()))
			}
		}
	case capiv1.CardKind_CARD_KIND_MOVIE, capiv1.CardKind_CARD_KIND_EPISODE, capiv1.CardKind_CARD_KIND_VIDEO, capiv1.CardKind_CARD_KIND_MUSIC_VIDEO:
		label = style.T("item.play")
		if position > 0 {
			label = style.T("item.resume")
		}
		if len(d.GetSources()) == 0 {
			target = nil
		}
	default:
		target = nil
	}
	own := target == card
	var missing *libraryv1.Item
	if k := card.GetKind(); target == nil && info != nil && info.item.GetItem().GetVirtual() &&
		(k == capiv1.CardKind_CARD_KIND_MOVIE || k == capiv1.CardKind_CARD_KIND_EPISODE || k == capiv1.CardKind_CARD_KIND_JAV) {
		missing = info.item.GetItem()
	}
	sources := d.GetSources()
	source := ""
	if st.source < len(sources) && sources[st.source].GetServerId() == card.GetServerId() {
		source = sources[st.source].GetMediaSourceId()
	}
	var trailer *libraryv1.Item
	var trailerURL string
	if info != nil {
		if i := slices.IndexFunc(info.extras, func(e *libraryv1.Item) bool { return e.GetExtra() == libraryv1.ExtraKind_EXTRA_KIND_TRAILER }); i >= 0 {
			trailer = info.extras[i]
		}
		// A television opens no web pages (docs/tv.md §1).
		if t := info.item.GetItem().GetRemoteTrailers(); len(t) > 0 && !tv && a.opts.OpenURL != nil {
			trailerURL = t[0]
		}
	}
	ui.Column().Style(mygostyle.Gap(12), mygostyle.Margin(4, 0, 0)).Children(func() {
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center)).Children(func() {
			if target != nil {
				var b ui.Element
				a.initialFocus(func() { b = a.playButton(label) })
				b.OnClick(func() {
					opts := capiv1.PlaybackOptions_builder{}
					if own {
						opts.MediaSourceId = source
					}
					if position > 0 {
						opts.StartPositionMs = new(position)
					}
					a.play(target.GetServerId(), target.GetItemId(), opts.Build(), following...)
					a.dirty()
				})
				if position > 0 {
					a.overButton("previous", style.T("item.fromStart"), false).OnClick(func() {
						opts := capiv1.PlaybackOptions_builder{StartPositionMs: new(int64(0))}
						if own {
							opts.MediaSourceId = source
						}
						a.play(target.GetServerId(), target.GetItemId(), opts.Build(), following...)
						a.dirty()
					})
				}
			}
			if missing != nil && missing.GetMonitored() && a.isAdmin(card.GetServerId()) {
				acq := &st.acquire
				label := style.T("acquire.search")
				if acq.searched != nil {
					label = style.T("wanted.searching")
				}
				var b ui.Element
				a.initialFocus(func() {
					b = a.primaryOverButton("search", style.Icon("search", false), label, acq.busy || acq.searched != nil)
				})
				b.OnClick(func() {
					// The search is recorded on the movie, or on the episode's series.
					searched := acq.wanted.value
					if missing.GetKind() == libraryv1.ItemKind_ITEM_KIND_EPISODE {
						searched = acq.series.value
					}
					a.searchItem(acq, card.GetServerId(), missing.GetId(), lastSearch(searched))
					a.dirty()
				})
			}
			switch {
			case trailer != nil:
				a.overButton("movies", style.T("item.trailer"), false).OnClick(func() {
					a.play(card.GetServerId(), trailer.GetId(), nil)
					a.dirty()
				})
			case trailerURL != "":
				a.overButton("movies", style.T("item.trailer"), false).OnClick(func() {
					_ = a.opts.OpenURL(trailerURL)
				})
			}
			a.overButton("favorite", style.T("item.favorite"), card.GetFavorite()).OnClick(func() {
				card.SetFavorite(!card.GetFavorite())
				a.setUserData(card, capiv1.Request_builder{SetFavorite: capiv1.SetFavorite_builder{ServerId: card.GetServerId(), ItemId: card.GetItemId(), Favorite: card.GetFavorite()}.Build()})
				a.dirty()
			})
			playedLabel := style.T("item.markPlayed")
			if card.GetPlayed() {
				playedLabel = style.T("item.markUnplayed")
			}
			a.overButton("played", playedLabel, card.GetPlayed()).OnClick(func() {
				card.SetPlayed(!card.GetPlayed())
				a.setUserData(card, capiv1.Request_builder{SetPlayed: capiv1.SetPlayed_builder{ServerId: card.GetServerId(), ItemId: card.GetItemId(), Played: card.GetPlayed()}.Build()})
				a.dirty()
			})
			if len(sources) > 1 {
				a.versionMenu(st, d)
			}
			if info != nil {
				a.moreMenu(st, card.GetServerId(), info.item.GetItem())
			}
		})
		if missing != nil {
			ui.Row().Key("missing").Style(mygostyle.GapX(12), mygostyle.GapY(4), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(style.T("item.notDownloaded")), style.Type().Footnote).Style(mygostyle.TextColor(white.Alpha(0.8)))
				if err := st.acquire.err; err != nil {
					style.Text(ui.Text(errorMessage(err)), style.Type().Footnote).Style(mygostyle.TextColor(white)).Selectable()
				}
			})
		}
		if target == nil {
			return
		}
		var status []string
		if !own {
			status = append(status, target.GetTitle())
		}
		runtimeMs := target.GetRuntimeMs()
		if position > 0 && runtimeMs > 0 {
			status = append(status, style.T("item.timeLeft", "time", runtime(time.Duration(runtimeMs-position)*time.Millisecond)))
		}
		if left := runtimeMs - position; runtimeMs > 0 && left > 0 {
			status = append(status, style.T("item.endsAt", "time", c.Now().Add(time.Duration(left)*time.Millisecond).Format("15:04")))
		}
		ui.Row().Style(mygostyle.GapX(12), mygostyle.GapY(4), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center)).Children(func() {
			if position > 0 && runtimeMs > 0 {
				ui.Box().Style(mygostyle.Width(160), mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(white.Alpha(0.35))).Children(func() {
					ui.Box().Style(mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Width(mygostyle.Percent(min(float32(position)/float32(runtimeMs), 1)*100)), mygostyle.Background(white))
				})
			}
			style.Text(ui.Text(joinFacts(status)), style.Type().Footnote).Style(mygostyle.TextColor(white.Alpha(0.8)))
		})
	})
}

// playButton builds Play over artwork: white with black content, and on
// the television glass like the other buttons until it has focus, white
// belonging to focus (docs/tv.md §4).
func (a *App) playButton(label string) ui.Element {
	return a.primaryOverButton("play", style.Icon("play", true), label, false)
}

// primaryOverButton builds the primary action over artwork, as Play.
func (a *App) primaryOverButton(key string, icon *ui.SVG, label string, disabled bool) ui.Element {
	tv := style.TV()
	b := ui.ButtonBase().Key(key).Label(label).Disabled(disabled)
	size := float32(20)
	fg, bg := mygostyle.RGB(0, 0, 0), mygostyle.RGB(255, 255, 255)
	attrs := []mygostyle.Attr{mygostyle.Gap(8), mygostyle.Radius(10), mygostyle.Align(mygostyle.Center), mygostyle.Pressed(mygostyle.Opacity(0.8))}
	if tv {
		attrs = append(attrs, mygostyle.Height(64), mygostyle.Padding(0, 40))
		size = 28
		if !a.tvFocus(b, false) {
			fg, bg = mygostyle.RGB(255, 255, 255), mygostyle.RGBA(255, 255, 255, 0.2)
		}
		attrs = append(attrs, mygostyle.Background(bg))
	} else {
		attrs = append(attrs, mygostyle.Height(44), mygostyle.Padding(0, 24), mygostyle.Background(bg), mygostyle.Hover(mygostyle.Background(bg.Alpha(0.9))))
	}
	if disabled {
		attrs = append(attrs, mygostyle.Opacity(0.6))
	}
	b.Style(attrs...)
	b.Children(func() {
		ui.Icon(icon).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.TextColor(fg))
		style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg), mygostyle.SingleLine(true))
	})
	return b
}

// setUserData sends a change of the user's data of card.
func (a *App) setUserData(card *capiv1.Card, req capiv1.Request_builder) {
	go func() {
		if _, err := a.opts.Core.Call(a.ctx, req.Build()); err != nil {
			a.opts.Update(func() { a.generation++ })
		}
	}()
}

// overButton builds a round button over artwork, 44 points wide, its icon
// filled while on, a favorite's red; on the television 64 points wide,
// white with black content with focus.
func (a *App) overButton(icon, label string, on bool) ui.Element {
	white := mygostyle.RGB(255, 255, 255)
	tv := style.TV()
	b := ui.ButtonBase().Key(icon).Label(label).Tooltip(label)
	fg, size := white, float32(20)
	attrs := []mygostyle.Attr{mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Pressed(mygostyle.Opacity(0.8))}
	if tv {
		attrs = append(attrs, mygostyle.Width(64), mygostyle.Height(64), mygostyle.Radius(32))
		size = 28
		if a.tvFocus(b, false) {
			attrs = append(attrs, mygostyle.Background(white))
			fg = mygostyle.RGB(0, 0, 0)
		} else {
			attrs = append(attrs, mygostyle.Background(white.Alpha(0.2)))
		}
	} else {
		attrs = append(attrs, mygostyle.Width(44), mygostyle.Height(44), mygostyle.Radius(22), mygostyle.Background(white.Alpha(0.2)), mygostyle.Hover(mygostyle.Background(white.Alpha(0.3))))
	}
	b.Style(attrs...)
	if icon == "favorite" && on {
		fg = mygostyle.RGB(0xFF, 0x45, 0x3A)
	}
	b.Children(func() {
		ui.Icon(style.Icon(icon, on)).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.TextColor(fg))
	})
	return b
}

// versionMenu builds the pill choosing the version played.
func (a *App) versionMenu(st *detailsState, d *capiv1.Details) {
	white := mygostyle.RGB(255, 255, 255)
	sources := d.GetSources()
	name := func(s *capiv1.Source) string {
		if s.GetServerId() != d.GetCard().GetServerId() {
			return style.T("item.onServer", "server", s.GetServerName())
		}
		parts := []string{s.GetName()}
		if s.GetContainer() != "" {
			parts = append(parts, strings.ToUpper(s.GetContainer()))
		}
		if s.GetSize() > 0 {
			parts = append(parts, size(s.GetSize()))
		}
		return joinFacts(parts)
	}
	st.source = min(st.source, len(sources)-1)
	tv := style.TV()
	b := ui.ButtonBase().Key("version").Label(style.T("item.versions"))
	font := style.Type().Callout
	fg, dim := white, white.Alpha(0.7)
	attrs := []mygostyle.Attr{mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)}
	if tv {
		attrs = append(attrs, mygostyle.Height(64), mygostyle.Padding(0, 24), mygostyle.Radius(32))
		font = style.Type().Headline
		if a.tvFocus(b, false) {
			attrs = append(attrs, mygostyle.Background(white))
			fg, dim = mygostyle.RGB(0, 0, 0), mygostyle.RGBA(0, 0, 0, 0.6)
		} else {
			attrs = append(attrs, mygostyle.Background(white.Alpha(0.2)))
		}
	} else {
		attrs = append(attrs, mygostyle.Height(44), mygostyle.Padding(0, 16), mygostyle.Radius(22), mygostyle.Background(white.Alpha(0.2)), mygostyle.Hover(mygostyle.Background(white.Alpha(0.3))))
	}
	b.Style(attrs...)
	b.Children(func() {
		style.Text(ui.Text(style.T("item.version")), font).Style(mygostyle.FontWeight(600), mygostyle.TextColor(dim), mygostyle.SingleLine(true))
		style.Text(ui.Text(sources[st.source].GetName()), font).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg), mygostyle.SingleLine(true), mygostyle.MaxWidth(240))
		ui.Icon(style.Icon("expand", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(fg))
	})
	b.Menu(func(m *ui.Menu) {
		for i, s := range sources {
			m.Item(name(s)).Checked(i == st.source).OnClick(func() {
				if s.GetServerId() != d.GetCard().GetServerId() {
					a.router.Push("/item/" + s.GetServerId() + "/" + s.GetItemId())
				} else {
					st.source = i
				}
				a.dirty()
			})
		}
	})
}

// size returns a size in bytes as "4.2 GB".
func size(b uint64) string {
	const unit = 1000
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "kMGTPE"[exp])
}

// episodeItems returns the server's own episodes of a season by their
// IDs, which tell their overviews and air dates; none while they load.
func (a *App) episodeItems(st *detailsState, server, season string) map[string]*libraryv1.Item {
	if season == "" {
		return nil
	}
	t := load(a, &st.episodeInfo, key("episodes", server, season, a.generation), func(ctx context.Context) (map[string]*libraryv1.Item, error) {
		res, err := a.itemService(server).ListItems(ctx, libraryv1.ListItemsRequest_builder{
			ParentId: &season, Kinds: []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_EPISODE},
		}.Build())
		if err != nil {
			return nil, err
		}
		items := map[string]*libraryv1.Item{}
		for _, it := range res.GetItems() {
			items[it.GetId()] = it
		}
		return items, nil
	})
	return t.value
}

// episodes builds the episodes of the item, as the web UI's: a series'
// seasons to choose from beside their title, and the chosen one's
// episodes in a row; a season's one under another; and the other
// episodes of an episode's season, from it on.
func (a *App) episodes(st *detailsState, d *capiv1.Details, info *itemInfo) {
	card := d.GetCard()
	server := card.GetServerId()
	colors := style.Colors()
	margin := style.Layout().Margin
	switch card.GetKind() {
	case capiv1.CardKind_CARD_KIND_SERIES:
		seasons := d.GetChildren()
		if len(seasons) == 0 {
			return
		}
		episodes := a.episodesOf(st, d)
		next := nextEpisode(episodes)
		season := seasons[st.season]
		items := a.episodeItems(st, server, season.GetItemId())
		ui.Column().Style(mygostyle.Gap(12)).Children(func() {
			ui.Row().Style(mygostyle.Padding(0, margin), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(style.T("item.episodes")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.NoShrink(true))
				if len(seasons) > 1 {
					a.seasonPills(st, card.GetItemId(), seasons)
				} else {
					style.Text(ui.Text(season.GetTitle()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
				}
				ui.Spacer()
				if info != nil {
					a.requestMore(server, info.item.GetItem())
				}
				a.moreLink(style.T("home.more")).OnClick(func() {
					a.open(season)
					a.dirty()
				})
			})
			if len(episodes) == 0 {
				placeholderShelf(4)
				return
			}
			a.cardRow(a.shelfScroll(key("episodes", season.GetItemId())), func() {
				for _, e := range episodes {
					a.episodeCard(e, items[e.GetItemId()], e == next)
				}
			})
		})
	case capiv1.CardKind_CARD_KIND_SEASON:
		episodes := d.GetChildren()
		if len(episodes) == 0 {
			return
		}
		next := nextEpisode(episodes)
		items := a.episodeItems(st, server, card.GetItemId())
		ui.Column().Style(mygostyle.Gap(4)).Children(func() {
			style.Text(ui.Text(style.T("item.episodes")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Margin(0, margin, 4))
			for _, e := range episodes {
				a.episodeRow(e, items[e.GetItemId()], e == next)
			}
		})
	case capiv1.CardKind_CARD_KIND_EPISODE:
		if info == nil {
			return
		}
		it := info.item.GetItem()
		season := it.GetSeasonId()
		if season == "" {
			return
		}
		t := load(a, &st.seasonDetail, key("season", server, season, a.generation), func(ctx context.Context) (*capiv1.Details, error) {
			return a.getDetails(ctx, server, season)
		})
		episodes := t.value.GetChildren()
		if len(episodes) < 2 {
			return
		}
		items := a.episodeItems(st, server, season)
		name := it.GetSeasonName()
		if name == "" {
			name = fmt.Sprint(it.GetParentIndexNumber())
		}
		scroll := a.shelfScroll(key("season", server, season, card.GetItemId()))
		ui.Column().Style(mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("item.moreFrom", "season", name)), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Margin(0, margin))
			a.cardRow(scroll, func() {
				for _, e := range episodes {
					a.episodeCard(e, items[e.GetItemId()], e.GetItemId() == card.GetItemId())
				}
			})
		})
		// The row starts at the episode shown, as a season's list would.
		if !st.scrolledTo && scroll.MaxX() > 0 {
			st.scrolledTo = true
			if i := slices.IndexFunc(episodes, func(e *capiv1.Card) bool { return e.GetItemId() == card.GetItemId() }); i > 0 {
				step := style.Layout().Thumbnail + style.Layout().Gutter*1.5
				if style.TV() {
					step = style.Layout().Thumbnail + style.Layout().Gutter
				}
				scroll.ScrollTo(min(float32(i)*step, scroll.MaxX()), 0, ui.Animation{})
			}
		}
	}
}

// seasonPills builds a series' seasons to choose from, as pills in a row
// that scrolls without bars; on the television focus on a season's pill
// chooses it (docs/tv.md §6.2).
func (a *App) seasonPills(st *detailsState, id string, seasons []*capiv1.Card) {
	colors := style.Colors()
	scroll := a.shelfScroll(key("seasons", id))
	row := ui.ScrollView().Style(mygostyle.Direction(mygostyle.Horizontal), mygostyle.Overflow(mygostyle.ScrollX), mygostyle.Shrink(1), mygostyle.MinWidth(0)).TrackScroll(scroll).Scrollbars(false)
	row.Children(func() {
		a.inScrollRow(row.Bounds(), scroll, func() {
			a.inChoice(func() {
				ui.Row().Style(mygostyle.Padding(4, 0), mygostyle.Gap(8)).Role(ui.RoleTabList).Label(style.T("item.seasons")).Children(func() {
					for i, s := range seasons {
						pill := ui.ButtonBase().Key(s.GetItemId()).Label(s.GetTitle()).Selected(i == st.season)
						if style.TV() {
							pill.Style(mygostyle.Cursor(mygostyle.CursorPointer))
							focused := a.tvFocus(pill, i == st.season)
							pillLook(pill, s.GetTitle(), focused, i == st.season)
							if focused && st.season != i {
								st.season = i
								a.dirty()
							}
							pill.OnClick(func() {
								st.season = i
								a.dirty()
							})
							continue
						}
						attrs := []mygostyle.Attr{
							mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Height(32), mygostyle.Padding(0, 14), mygostyle.Radius(16),
							mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
						}
						fg := colors.TextPrimary
						if i == st.season {
							attrs = append(attrs, mygostyle.Background(style.Color(colors.Button)))
							fg = colors.OnButton
						} else {
							attrs = append(attrs, mygostyle.Background(style.Color(colors.Fill)), mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))))
						}
						pill.Style(attrs...)
						pill.Children(func() {
							style.Text(ui.Text(s.GetTitle()), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(fg)), mygostyle.SingleLine(true))
						})
						pill.OnClick(func() {
							st.season = i
							a.dirty()
						})
					}
				})
			})
		})
	})
}

// moreLink builds a link of accent text at the end of a section's title,
// white with black text with focus on the television.
func (a *App) moreLink(label string) ui.Element {
	colors := style.Colors()
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key(label).Style(mygostyle.NoShrink(true)).Label(label).OnHover(hovered.Set)
	lit := a.tvLink(b, 6)
	b.Children(func() {
		tAttrs := []mygostyle.Attr{mygostyle.FontWeight(600)}
		if lit {
			tAttrs = append(tAttrs, mygostyle.TextColor(mygostyle.RGB(0, 0, 0)))
		} else {
			tAttrs = append(tAttrs, mygostyle.TextColor(style.Color(colors.AccentText)), hoverStyle(hovered, mygostyle.Underline(true)))
		}
		style.Text(ui.Text(label), style.Type().Callout).Style(tAttrs...)
	})
	return b
}

// episodeCard builds an episode in a row, as the web UI's: its still with
// the progress and played mark, its numbers, the current one's accented,
// with its runtime and air date, its name, and three lines of overview.
func (a *App) episodeCard(e *capiv1.Card, it *libraryv1.Item, current bool) {
	colors := style.Colors()
	w := style.Layout().Thumbnail
	b := ui.ButtonBase().Key(e.GetItemId()).Style(
		mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(w), mygostyle.Gap(2), mygostyle.Align(mygostyle.Start),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	).Label(e.GetTitle())
	hovered := a.cardFocus(b)
	b.Children(func() {
		a.episodeStill(e, w, hovered)
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Width(w), mygostyle.Align(mygostyle.Center), mygostyle.Margin(6, 0, 0)).Children(func() {
			if number := episodeNumber(e, it); number != "" {
				nc := colors.TextSecondary
				if current {
					nc = colors.AccentText
				}
				style.Text(ui.Text(number), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(nc)), mygostyle.NoShrink(true))
			}
			style.Text(ui.Text(episodeFacts(e, it)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.SingleLine(true), mygostyle.MinWidth(0))
		})
		style.Text(ui.Text(e.GetTitle()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Width(w))
		if o := it.GetOverview(); o != "" {
			style.Text(ui.Text(o), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.MaxLines(3), mygostyle.Width(w), mygostyle.Margin(2, 0, 0))
		}
	})
	b.OnClick(func() {
		a.open(e)
		a.dirty()
	})
}

// episodeStill builds an episode's still width wide, with a bar of its
// progress inset at its foot and the mark of a played one.
func (a *App) episodeStill(e *capiv1.Card, width float32, hovered bool) {
	white := mygostyle.RGB(255, 255, 255)
	ui.Box().Children(func() {
		a.artwork(e.GetThumb(), "shows", nil, width, width*9/16, hovered)
		if e.HasProgress() && e.GetProgress() > 0 {
			ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(10), mygostyle.Right(10), mygostyle.Bottom(10), mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(white.Alpha(0.35))).Children(func() {
				ui.Box().Style(mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Width(mygostyle.Percent(min(e.GetProgress(), 1)*100)), mygostyle.Background(white))
			})
		}
		if e.GetPlayed() {
			ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(6), mygostyle.Right(6), mygostyle.Width(22), mygostyle.Height(22), mygostyle.Radius(11), mygostyle.Background(style.Color(style.Colors().Scrim)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
				ui.Icon(style.Icon("played", true)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(white))
			})
		}
	})
}

// episodeNumber returns an episode's short numbers, as "S1 E2".
func episodeNumber(e *capiv1.Card, it *libraryv1.Item) string {
	if it.GetIndexNumber() > 0 {
		return style.T("item.episodeShort", "season", it.GetParentIndexNumber(), "episode", it.GetIndexNumber())
	}
	if m := episodeNumbers.FindStringSubmatch(e.GetSubtitle()); m != nil {
		return style.T("item.episodeShort", "season", m[1], "episode", m[2])
	}
	return ""
}

// episodeFacts returns an episode's runtime and air date.
func episodeFacts(e *capiv1.Card, it *libraryv1.Item) string {
	var facts []string
	if e.GetRuntimeMs() > 0 {
		facts = append(facts, runtime(time.Duration(e.GetRuntimeMs())*time.Millisecond))
	}
	if it.HasPremiereDate() {
		facts = append(facts, it.GetPremiereDate().AsTime().Format("Jan 2, 2006"))
	}
	return joinFacts(facts)
}

// episodeRow builds an episode in a season's list, as the web UI's: its
// still, then its numbers, name, runtime and air date, and three lines of
// overview.
func (a *App) episodeRow(e *capiv1.Card, it *libraryv1.Item, current bool) {
	colors := style.Colors()
	margin := style.Layout().Margin
	w := min(max(a.contentWidth*0.32, 140), style.Layout().Thumbnail)
	b := ui.ButtonBase().Key(e.GetItemId()).Label(e.GetTitle())
	attrs := []mygostyle.Attr{mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Gap(20), mygostyle.Align(mygostyle.Start)}
	if a.tvFocusLit(b, false) {
		attrs = append(attrs, mygostyle.Margin(0, margin/2), mygostyle.Padding(12, margin/2), mygostyle.Radius(design.RadiusLg))
		colors = &design.LightColors
	} else {
		attrs = append(attrs, mygostyle.Padding(12, margin), mygostyle.Hover(mygostyle.Background(style.Color(colors.Surface))))
	}
	b.Style(attrs...)
	b.Children(func() {
		a.episodeStill(e, w, false)
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Padding(4, 0)).Children(func() {
			nc := colors.TextSecondary
			if current {
				nc = colors.AccentText
			}
			style.Text(ui.Text(episodeNumber(e, it)), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(nc)))
			style.Text(ui.Text(e.GetTitle()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			style.Text(ui.Text(episodeFacts(e, it)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
			if o := it.GetOverview(); o != "" {
				style.Text(ui.Text(o), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.MaxLines(3), mygostyle.MaxWidth(760), mygostyle.Margin(6, 0, 0))
			}
		})
	})
	b.OnClick(func() {
		a.open(e)
		a.dirty()
	})
}

func initials(name string) string {
	var s []rune
	for _, f := range strings.Fields(name) {
		s = append(s, []rune(strings.ToUpper(f))[0])
		if len(s) == 2 {
			break
		}
	}
	return string(s)
}

// facts builds the details at the foot: the overview, then the facts and
// the chosen version's file, each a caption over its value.
func (a *App) facts(st *detailsState, d *capiv1.Details) {
	colors := style.Colors()
	type fact struct{ caption, value string }
	var facts []fact
	if d.HasPremiereMs() {
		caption := "item.released"
		if d.GetCard().GetKind() == capiv1.CardKind_CARD_KIND_SERIES {
			caption = "item.firstAired"
		}
		facts = append(facts, fact{style.T(caption), time.UnixMilli(d.GetPremiereMs()).Format("January 2, 2006")})
	}
	if ms := d.GetCard().GetRuntimeMs(); ms > 0 {
		facts = append(facts, fact{style.T("item.runtime"), runtime(time.Duration(ms) * time.Millisecond)})
	}
	if r := d.GetOfficialRating(); r != "" {
		facts = append(facts, fact{style.T("item.rated"), r})
	}
	if g := d.GetGenres(); len(g) > 0 {
		facts = append(facts, fact{style.T("item.genres"), strings.Join(g, ", ")})
	}
	if sources := d.GetSources(); st.source < len(sources) && sources[st.source].GetServerId() == d.GetCard().GetServerId() {
		s := sources[st.source]
		if s.GetContainer() != "" || s.GetSize() > 0 {
			var parts []string
			if s.GetContainer() != "" {
				parts = append(parts, strings.ToUpper(s.GetContainer()))
			}
			if s.GetSize() > 0 {
				parts = append(parts, size(s.GetSize()))
			}
			facts = append(facts, fact{style.T("item.file"), joinFacts(parts)})
		}
		var audio []string
		for _, as := range s.GetAudio() {
			parts := []string{trackName(as.GetTitle(), as.GetLanguage(), as.GetIndex())}
			if as.GetCodec() != "" {
				parts = append(parts, strings.ToUpper(as.GetCodec()))
			}
			audio = append(audio, joinFacts(parts))
		}
		if len(audio) > 0 {
			facts = append(facts, fact{style.T("item.audioTracks"), strings.Join(audio, "\n")})
		}
	}
	if len(facts) == 0 && d.GetOverview() == "" {
		return
	}
	ui.Column().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(16)).Children(func() {
		style.Text(ui.Text(style.T("item.details")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
		ui.Row().Style(mygostyle.Gap(48), mygostyle.Align(mygostyle.Start), mygostyle.Wrap(true)).Children(func() {
			if d.GetOverview() != "" {
				ui.Column().Style(mygostyle.Basis(320), mygostyle.Grow(1), mygostyle.MaxWidth(640), mygostyle.Gap(8)).Children(func() {
					if d.GetTagline() != "" {
						style.Text(ui.Text(d.GetTagline()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
					}
					style.Text(ui.Text(d.GetOverview()), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
				})
			}
			ui.Column().Style(mygostyle.Basis(240), mygostyle.Grow(1), mygostyle.Gap(12)).Children(func() {
				for _, f := range facts {
					ui.Column().Style(mygostyle.Gap(2)).Children(func() {
						style.Text(ui.Text(f.caption), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
						style.Text(ui.Text(f.value), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
					})
				}
			})
		})
	})
}

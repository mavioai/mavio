package app

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// itemInfo is what the details show of the server's own item beyond the
// core's details: its credits by job, facts and files, its extras, and
// the collection it belongs to, and the series of an episode or season.
type itemInfo struct {
	item       *libraryv1.GetItemResponse
	extras     []*libraryv1.Item
	collection *libraryv1.Item
	series     *libraryv1.Item
}

// loadInfo loads an item's info from its server.
func (a *App) loadInfo(st *detailsState, server, id string) *task[*itemInfo] {
	return load(a, &st.info, key("info", server, id, a.generation), func(ctx context.Context) (*itemInfo, error) {
		items := a.itemService(server)
		res, err := items.GetItem(ctx, libraryv1.GetItemRequest_builder{Id: &id}.Build())
		if err != nil {
			return nil, err
		}
		info := &itemInfo{item: res}
		extras, err := items.ListItems(ctx, libraryv1.ListItemsRequest_builder{
			OwnerId: &id, Sort: []*libraryv1.SortSpec{libraryv1.SortSpec_builder{Field: new(libraryv1.SortField_SORT_FIELD_NAME)}.Build()},
		}.Build())
		if err != nil {
			return nil, err
		}
		// Theme songs and videos play behind the screen elsewhere; the
		// other extras are watched.
		for _, e := range extras.GetItems() {
			if e.GetExtra() != libraryv1.ExtraKind_EXTRA_KIND_THEME_SONG && e.GetExtra() != libraryv1.ExtraKind_EXTRA_KIND_THEME_VIDEO {
				info.extras = append(info.extras, e)
			}
		}
		if sid := res.GetItem().GetSeriesId(); sid != "" {
			series, err := items.GetItem(ctx, libraryv1.GetItemRequest_builder{Id: &sid}.Build())
			if err != nil {
				return nil, err
			}
			info.series = series.GetItem()
		}
		if it := res.GetItem(); it.GetCollectionName() != "" {
			cols, err := items.ListItems(ctx, libraryv1.ListItemsRequest_builder{
				Kinds: []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_COLLECTION},
			}.Build())
			if err != nil {
				return nil, err
			}
			id, name := it.GetExternalIds()["tmdb_collection"], strings.ToLower(it.GetCollectionName())
			for _, c := range cols.GetItems() {
				if (id != "" && c.GetExternalIds()["tmdb_collection"] == id) || (id == "" && strings.ToLower(c.GetName()) == name) {
					info.collection = c
					break
				}
			}
		}
		return info, nil
	})
}

var extraLabels = map[libraryv1.ExtraKind]string{
	libraryv1.ExtraKind_EXTRA_KIND_TRAILER:           "extra.trailer",
	libraryv1.ExtraKind_EXTRA_KIND_CLIP:              "extra.clip",
	libraryv1.ExtraKind_EXTRA_KIND_BEHIND_THE_SCENES: "extra.behindTheScenes",
	libraryv1.ExtraKind_EXTRA_KIND_DELETED_SCENE:     "extra.deletedScene",
	libraryv1.ExtraKind_EXTRA_KIND_INTERVIEW:         "extra.interview",
	libraryv1.ExtraKind_EXTRA_KIND_SCENE:             "extra.scene",
	libraryv1.ExtraKind_EXTRA_KIND_SAMPLE:            "extra.sample",
	libraryv1.ExtraKind_EXTRA_KIND_FEATURETTE:        "extra.featurette",
	libraryv1.ExtraKind_EXTRA_KIND_SHORT:             "extra.short",
}

// extrasShelf builds an item's trailers, featurettes and other extras,
// each played by itself; those without a thumbnail wear the item's
// backdrop.
func (a *App) extrasShelf(server string, d *capiv1.Details, extras []*libraryv1.Item) {
	if len(extras) == 0 {
		return
	}
	colors := style.Colors()
	white := mygostyle.RGB(255, 255, 255)
	width := style.Layout().Thumbnail
	a.shelf(key("extras", server, d.GetCard().GetItemId()), style.T("item.extras"), nil, func() {
		for _, e := range extras {
			card := a.cardOf(server, e)
			if card.GetThumb() == nil {
				card.SetThumb(d.GetBackdrop())
			}
			b := ui.ButtonBase().Key(e.GetId()).Style(mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(width), mygostyle.Gap(6), mygostyle.Align(mygostyle.Start), mygostyle.Pressed(mygostyle.Opacity(0.8))).Label(e.GetName())
			hovered := a.cardFocus(b)
			b.Children(func() {
				ui.Box().Children(func() {
					a.artwork(card.GetThumb(), "shows", nil, width, width*9/16, hovered)
					ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(8), mygostyle.Bottom(8), mygostyle.Width(26), mygostyle.Height(26), mygostyle.Radius(13), mygostyle.Background(style.Color(colors.Scrim)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
						ui.Icon(style.Icon("play", true)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(white))
					})
				})
				style.Text(ui.Text(e.GetName()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Width(width))
				label := extraLabels[e.GetExtra()]
				if label == "" {
					label = "extra.other"
				}
				sub := []string{style.T(label)}
				if e.HasRuntime() {
					sub = append(sub, runtime(e.GetRuntime().AsDuration()))
				}
				style.Text(ui.Text(joinFacts(sub)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true), mygostyle.Width(width))
			})
			b.OnClick(func() {
				a.play(server, e.GetId(), nil)
				a.dirty()
			})
		}
	})
}

// collectionBanner builds the collection a movie belongs to over its
// artwork, else the movie's.
func (a *App) collectionBanner(server string, d *capiv1.Details, col *libraryv1.Item) {
	if col == nil {
		return
	}
	white := mygostyle.RGB(255, 255, 255)
	image := a.imageOf(server, col.GetImages(), libraryv1.ImageKind_IMAGE_KIND_BACKDROP).GetUrl()
	if image == "" {
		image = d.GetBackdrop().GetUrl()
	}
	// On the television it is taller, its name larger (docs/tv.md §6.2).
	tv := style.TV()
	height, padX, name := float32(112), float32(24), style.Type().Title3
	if tv {
		height, padX, name = 160, 40, style.Type().Title1
	}
	b := ui.ButtonBase().Style(mygostyle.Margin(0, style.Layout().Margin), mygostyle.Height(height), mygostyle.Radius(14), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(style.Colors().SurfaceRaised))).Label(col.GetName())
	hovered := ui.NewSignal(false)
	b.OnHover(hovered.Set)
	focused := a.tvFocus(b, false)
	if focused {
		artRing(b, true)
	}
	b.Children(func() {
		if bitmap := a.opts.Images.Get(image, a.contentWidth, scale); bitmap != nil {
			imgAttrs := []mygostyle.Attr{mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)}
			if focused {
				imgAttrs = append(imgAttrs, mygostyle.Scale(1.05))
			} else {
				imgAttrs = append(imgAttrs, hoverStyle(hovered, mygostyle.Scale(1.05)))
			}
			ui.Image(bitmap).Fit(ui.Cover).Style(imgAttrs...)
		}
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.8)}, {At: 0.6, Color: mygostyle.RGBA(0, 0, 0, 0.55)}, {At: 1, Color: mygostyle.RGBA(0, 0, 0, 0.3)}},
		}))
		// Over the artwork, which is positioned as well.
		ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Padding(20, padX), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
				style.Text(ui.Text(style.T("item.collection")), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(white.Alpha(0.7)))
				style.Text(ui.Text(col.GetName()), name).Style(mygostyle.TextColor(white), mygostyle.SingleLine(true))
			})
			pillAttrs := []mygostyle.Attr{mygostyle.Height(36), mygostyle.Padding(0, 16), mygostyle.Gap(4), mygostyle.Radius(18), mygostyle.Align(mygostyle.Center), mygostyle.Background(white.Alpha(0.2))}
			if focused {
				pillAttrs = append(pillAttrs, mygostyle.Background(white.Alpha(0.3)))
			} else {
				pillAttrs = append(pillAttrs, hoverStyle(hovered, mygostyle.Background(white.Alpha(0.3))))
			}
			ui.Row().Style(pillAttrs...).Children(func() {
				style.Text(ui.Text(style.T("item.viewCollection")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(white))
				ui.Icon(style.Icon("forward", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(white))
			})
		})
	})
	b.OnClick(func() {
		a.router.Push("/item/" + server + "/" + col.GetId())
		a.dirty()
	})
}

// fact is a caption over its value, which build draws when it links.
type fact struct {
	caption, value string
	build          func()
}

// about builds the details at the foot, as the web UI's: the overview
// with the tagline, the leading crew, tags and links beside the ratings,
// the facts, where the title streams and the media of the version chosen.
// What the metadata providers tell of a movie or series beyond what the
// library keeps, as Seerr shows, fills in its status, releases, next
// episode, budget and takings. On the television it is a region in the
// page's flow, its two columns crossed from the leading crew (docs/tv.md
// §6.2).
func (a *App) about(st *detailsState, d *capiv1.Details, info *itemInfo, credits []creditEntry) {
	colors := style.Colors()
	card := d.GetCard()
	server := card.GetServerId()
	it := info.item.GetItem()
	tv := style.TV()
	kind, tmdb := mediaKindOfItem(it), tmdbOfItem(it)
	titled := kind != acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED && tmdb > 0
	var title *acquisitionv1.Title
	if titled {
		title = a.discoveredTitle(server, kind, tmdb).value
	}
	var facts []fact
	add := func(caption, value string) {
		if value != "" {
			facts = append(facts, fact{style.T(caption), value, nil})
		}
	}
	day := func(t time.Time) string { return t.Local().Format("Jan 2, 2006") }
	// A movie's releases together, what the library keeps first.
	var releases []string
	if it.GetKind() == libraryv1.ItemKind_ITEM_KIND_MOVIE {
		for _, r := range []struct {
			ts  interface{ AsTime() time.Time }
			has bool
			alt string
		}{
			{it.GetPremiereDate(), it.HasPremiereDate(), title.GetTheatricalReleaseDate()},
			{it.GetDigitalReleaseDate(), it.HasDigitalReleaseDate(), title.GetDigitalReleaseDate()},
			{it.GetPhysicalReleaseDate(), it.HasPhysicalReleaseDate(), title.GetPhysicalReleaseDate()},
		} {
			switch {
			case r.has:
				releases = append(releases, day(r.ts.AsTime()))
			case r.alt != "":
				releases = append(releases, dayText(r.alt))
			}
		}
	}
	switch {
	case len(releases) > 1:
		add("discover.releaseDates", strings.Join(releases, "\n"))
	case len(releases) == 1:
		add("discover.releaseDate", releases[0])
	case d.HasPremiereMs():
		caption := "item.released"
		switch card.GetKind() {
		case capiv1.CardKind_CARD_KIND_SERIES:
			caption = "item.firstAired"
		case capiv1.CardKind_CARD_KIND_EPISODE:
			caption = "item.aired"
		}
		add(caption, day(time.UnixMilli(d.GetPremiereMs())))
	case it.HasPremiereDate():
		add("item.released", day(it.GetPremiereDate().AsTime()))
	}
	series := it.GetKind() == libraryv1.ItemKind_ITEM_KIND_SERIES
	switch {
	case series && it.GetSeriesStatus() == libraryv1.SeriesStatus_SERIES_STATUS_CONTINUING:
		add("item.status", style.T("item.continuing"))
	case series && it.GetSeriesStatus() == libraryv1.SeriesStatus_SERIES_STATUS_ENDED:
		add("item.status", style.T("item.ended"))
	default:
		if s, ok := productionStatuses[title.GetProductionStatus()]; ok {
			add("item.status", style.T(s))
		}
	}
	if series && it.GetSeriesStatus() == libraryv1.SeriesStatus_SERIES_STATUS_ENDED && it.HasEndDate() {
		add("item.lastAired", day(it.GetEndDate().AsTime()))
	}
	if series && title.GetNextAirDate() != "" {
		add("item.nextAirDate", dayText(title.GetNextAirDate()))
	}
	if ms := card.GetRuntimeMs(); ms > 0 {
		add("item.runtime", runtime(time.Duration(ms)*time.Millisecond))
	}
	add("item.rated", d.GetOfficialRating())
	// An episode or season shows its series' genres and studios; the core
	// names the genres in the UI's language, as the server's genres name
	// them, each filtering by the word scraped.
	genres, values := d.GetGenres(), d.GetGenreValues()
	if len(values) != len(genres) {
		values = genres
	}
	owner := it
	if len(it.GetStudios()) == 0 {
		owner = info.series
	}
	studios, makers, labels := studiosByKind(owner)
	// Genres and studios open their items in the library.
	library := cmpOr(it.GetLibraryId(), info.series.GetLibraryId())
	if len(genres) > 0 {
		facts = append(facts, fact{style.T("item.genres"), strings.Join(genres, ", "), func() {
			a.namedLinks(server, library, "genre", genres, values, nil)
		}})
	}
	studioCaption := "item.studio"
	switch it.GetKind() {
	case libraryv1.ItemKind_ITEM_KIND_SERIES, libraryv1.ItemKind_ITEM_KIND_SEASON, libraryv1.ItemKind_ITEM_KIND_EPISODE:
		studioCaption = "item.networks"
	}
	if len(studios) > 0 {
		facts = append(facts, fact{style.T(studioCaption), strings.Join(studios, ", "), func() {
			shown := studios
			if !st.allStudios {
				shown = studios[:min(len(studios), minStudios)]
			}
			a.valueLinks(server, library, "studio", shown, func() {
				if len(studios) > minStudios {
					a.showMoreToggle(&st.allStudios)
				}
			})
		}})
	}
	// A JAV work's maker and label have rows of their own.
	for _, row := range []struct {
		caption string
		names   []string
	}{{"item.maker", makers}, {"item.label", labels}} {
		if len(row.names) > 0 {
			facts = append(facts, fact{style.T(row.caption), strings.Join(row.names, ", "), func() {
				a.valueLinks(server, library, "studio", row.names, nil)
			}})
		}
	}
	countries := it.GetProductionLocations()
	if len(countries) == 0 {
		for _, code := range title.GetProductionCountries() {
			countries = append(countries, countryName(code))
		}
	}
	add("item.country", strings.Join(countries, "\n"))
	add("item.originalLanguage", languageName(cmpOr(it.GetOriginalLanguage(), title.GetOriginalLanguage())))
	if it.GetOriginalTitle() != it.GetName() {
		add("item.originalTitle", it.GetOriginalTitle())
	}
	add("item.budget", moneyText(title.GetBudget()))
	add("item.revenue", moneyText(title.GetRevenue()))
	if it.HasDateAdded() && !it.GetVirtual() {
		add("item.dateAdded", day(it.GetDateAdded().AsTime()))
	}
	media := a.mediaFacts(st, d, info)
	var tags []string
	if it.GetKind() != libraryv1.ItemKind_ITEM_KIND_EPISODE && it.GetKind() != libraryv1.ItemKind_ITEM_KIND_SEASON {
		tags = it.GetTags()
	}
	// A television opens no web pages (docs/tv.md §1); a movie or series
	// links elsewhere as its discovered title does, and the links of
	// another item to a site with a logo show its logo too.
	var siteLinks, links []externalLink
	if a.opts.OpenURL != nil && !tv {
		if titled {
			if title != nil {
				siteLinks = titleLinks(title, a.ratings(server, kind, tmdb).value)
			}
		} else {
			for _, l := range it.GetExternalUrls() {
				if _, ok := serviceLogos[l.GetName()]; ok {
					siteLinks = append(siteLinks, externalLink{l.GetName(), l.GetUrl()})
				} else {
					links = append(links, externalLink{l.GetName(), l.GetUrl()})
				}
			}
		}
	}
	scored := title != nil && (title.GetVoteCount() > 0 || len(a.ratings(server, kind, tmdb).value) > 0)
	ratings := scored || it.GetCommunityRating() > 0 || it.GetCriticRating() > 0
	leading := slices.ContainsFunc(credits, func(e creditEntry) bool { return !e.cast() })
	streaming := title.GetWatchProviders()
	text := d.GetOverview()
	if text == "" && !ratings && !leading && len(tags) == 0 && len(facts) == 0 && len(media) == 0 && len(links) == 0 && len(siteLinks) == 0 && len(streaming) == 0 {
		return
	}
	// Side by side where there is room, else one under the other.
	wide := a.contentWidth >= 1024
	ui.Column().Style(mygostyle.Padding(4, style.Layout().Margin, 0), mygostyle.Gap(16)).Children(func() {
		style.Text(ui.Text(style.T("item.details")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
		a.inFlow(func() {
			box := ui.Column().Style(mygostyle.Gap(32))
			if wide {
				box = ui.Row().Style(mygostyle.Gap(64), mygostyle.Align(mygostyle.Start))
			}
			box.Children(func() {
				if text != "" || leading || len(tags) > 0 || len(links) > 0 || len(siteLinks) > 0 {
					a.inColumn(func() {
						col := ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Gap(20))
						if wide {
							col.Style(mygostyle.Width(mygostyle.Percent(44)), mygostyle.Shrink(0))
						}
						col.Children(func() {
							if text != "" {
								ui.Column().Style(mygostyle.Gap(8)).Children(func() {
									if d.GetTagline() != "" {
										style.Text(ui.Text(d.GetTagline()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
									}
									style.Text(ui.Text(text), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
								})
							}
							a.crewList(server, card.GetItemId(), credits)
							if len(tags) > 0 {
								ui.Column().Style(mygostyle.Gap(8)).Children(func() {
									style.Text(ui.Text(style.T("item.tags")), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextSecondary)))
									ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true)).Children(func() {
										for _, tag := range tags {
											a.tagChip(tag).Key(tag).OnClick(func() {
												a.router.Push(libraryPath(server, library, "tag", tag))
												a.dirty()
											})
										}
									})
								})
							}
							if len(links) > 0 {
								ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true)).Children(func() {
									for i, l := range links {
										a.linkChip(l.name).Key(i).OnClick(func() {
											_ = a.opts.OpenURL(l.url)
										})
									}
								})
							}
							if len(siteLinks) > 0 {
								ui.Row().Style(mygostyle.Padding(8, 0, 0), mygostyle.GapX(20), mygostyle.GapY(12), mygostyle.Justify(mygostyle.Start), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
									a.serviceLinks(siteLinks)
								})
							}
						})
					})
				}
				a.inColumn(func() {
					a.marked(focusMarks{beside: true}, func() {
						// Beside the overview it takes the rest of the row; under
						// it, its own height.
						col := ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Gap(32))
						if wide {
							col.Style(mygostyle.Grow(1), mygostyle.Basis(0))
						}
						col.Children(func() {
							switch {
							case scored:
								ui.Row().Style(mygostyle.Justify(mygostyle.Start)).Children(func() { a.titleRatings(server, title) })
							case ratings:
								ratingRow(it)
							}
							factGrid(facts)
							watchProviders(a, streaming)
							factGrid(media)
						})
					})
				})
			})
		})
	})
}

// watchProviders builds where a title streams: the services' logos, else
// their names.
func watchProviders(a *App, ps []*pluginv1.WatchProvider) {
	if len(ps) == 0 {
		return
	}
	colors := style.Colors()
	ui.Column().Style(mygostyle.Gap(8)).Children(func() {
		style.Text(ui.Text(style.T("item.streaming")), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextSecondary)))
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Wrap(true)).Children(func() {
			for i, p := range ps {
				if bitmap := a.opts.Images.Get(p.GetLogoUrl(), 40, scale); bitmap != nil {
					ui.Box().Key(i).Style(mygostyle.Width(40), mygostyle.Height(40), mygostyle.Radius(8), mygostyle.Overflow(mygostyle.Clip)).Tooltip(p.GetName()).Children(func() {
						ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
					})
				} else {
					style.Text(ui.Text(p.GetName()).Key(i), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
				}
			}
		})
	})
}

// linkChip builds a pill opening a page elsewhere.
func (a *App) linkChip(label string) ui.Element {
	colors := style.Colors()
	b := ui.ButtonBase().Style(mygostyle.Height(30), mygostyle.Padding(0, 14), mygostyle.Gap(6), mygostyle.Radius(design.RadiusFull), mygostyle.Align(mygostyle.Center), mygostyle.Background(style.Color(colors.Fill))).Label(label)
	fg, sub := style.Color(colors.TextPrimary), style.Color(colors.TextSecondary)
	if a.tvLink(b, design.RadiusFull) {
		fg, sub = mygostyle.RGB(0, 0, 0), style.Color(design.LightColors.TextSecondary)
	} else {
		b.Style(mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))))
	}
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg))
		ui.Icon(style.Icon("external", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(sub))
	})
	return b
}

// valueLinks builds an item's genres or studios, each opening the items
// of the library that have it, and then after.
func (a *App) valueLinks(server, library, kind string, values []string, after func()) {
	a.namedLinks(server, library, kind, values, values, after)
}

// namedLinks builds values shown by names, each name opening the items of
// the library that have its value, and then after.
func (a *App) namedLinks(server, library, kind string, names, values []string, after func()) {
	colors := style.Colors()
	ui.Row().Style(mygostyle.GapY(2), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center)).Children(func() {
		for i, v := range values {
			name := names[i]
			b := ui.ButtonBase().Key(v).Style(mygostyle.Cursor(mygostyle.CursorPointer)).Label(name)
			lit := a.tvLink(b, 6)
			hovered := ui.NewSignal(false)
			if !lit {
				b.OnHover(hovered.Set)
			}
			b.Children(func() {
				if lit {
					style.Text(ui.Text(name), style.Type().Callout).Style(mygostyle.TextColor(mygostyle.RGB(0, 0, 0)))
				} else {
					style.Text(ui.Text(name), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), hoverStyle(hovered, mygostyle.Underline(true)))
				}
			})
			b.OnClick(func() {
				if library != "" {
					a.router.Push(libraryPath(server, library, kind, v))
					a.dirty()
				}
			})
			if i < len(values)-1 {
				style.Text(ui.Text(",").Key(i), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
				ui.Box().Key(key("space", i)).Style(mygostyle.Width(4))
			}
		}
		if after != nil {
			ui.Box().Style(mygostyle.Width(8))
			after()
		}
	})
}

// showMoreToggle builds Show More, or Show Less once on, beside values
// shortened.
func (a *App) showMoreToggle(on *bool) {
	colors := style.Colors()
	label := style.T("discover.showMore")
	if *on {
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
		if *on {
			chevronAttrs = append(chevronAttrs, mygostyle.Rotate(180))
		}
		ui.Icon(style.Icon("expand", false)).Style(chevronAttrs...)
	})
	b.OnClick(func() {
		*on = !*on
		a.dirty()
	})
}

// tagChip builds a keyword's pill, which opens its items in the library.
func (a *App) tagChip(tag string) ui.Element {
	colors := style.Colors()
	b := ui.ButtonBase().Style(mygostyle.Padding(4, 12), mygostyle.Radius(design.RadiusFull), mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border)), mygostyle.Cursor(mygostyle.CursorPointer)).Label(tag)
	fg := style.Color(colors.TextPrimary)
	if a.tvLink(b, design.RadiusFull) {
		fg = mygostyle.RGB(0, 0, 0)
	} else {
		b.Style(mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b.Children(func() {
		style.Text(ui.Text(tag), style.Type().Footnote).Style(mygostyle.TextColor(fg))
	})
	return b
}

// factGrid builds facts in columns at least 200 wide.
func factGrid(facts []fact) {
	if len(facts) == 0 {
		return
	}
	colors := style.Colors()
	ui.Row().Style(mygostyle.GapX(32), mygostyle.GapY(20), mygostyle.Wrap(true)).Children(func() {
		for _, f := range facts {
			ui.Column().Key(f.caption).Style(mygostyle.Basis(200), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(4)).Children(func() {
				style.Text(ui.Text(f.caption), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextSecondary)))
				if f.build != nil {
					f.build()
					return
				}
				style.Text(ui.Text(f.value), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			})
		}
	})
}

// ratingRow builds the audience's rating out of 10 and the critics'
// score out of 100 in a row, as a discovered title's ratings are, each
// named when pointed at.
func ratingRow(it *libraryv1.Item) {
	colors := style.Colors()
	fg := style.Color(colors.TextPrimary)
	ui.Row().Style(mygostyle.GapX(16), mygostyle.GapY(4), mygostyle.Justify(mygostyle.Start), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		if r := it.GetCommunityRating(); r > 0 {
			label := fmt.Sprintf("%s %.1f / 10", style.T("item.communityRating"), r)
			ui.Row().Key("community").Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Label(label).Tooltip(label).Children(func() {
				ui.Icon(style.Icon("rating", true)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.TextColor(mygostyle.RGB(0xFF, 0xD6, 0x0A)))
				style.Text(ui.Textf("%.1f", r), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg))
			})
		}
		if r := it.GetCriticRating(); r > 0 {
			label := fmt.Sprintf("%s %.0f%%", style.T("item.criticRating"), r)
			style.Text(ui.Text(label).Key("critic"), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg)).Tooltip(label)
		}
	})
}

// mediaFacts returns the media of the version chosen: its video, audio and
// subtitle streams, and its file.
func (a *App) mediaFacts(st *detailsState, d *capiv1.Details, info *itemInfo) []fact {
	sources := d.GetSources()
	if st.source >= len(sources) || sources[st.source].GetServerId() != d.GetCard().GetServerId() {
		return nil
	}
	id := sources[st.source].GetMediaSourceId()
	i := slices.IndexFunc(info.item.GetMediaSources(), func(s *libraryv1.MediaSource) bool { return s.GetId() == id })
	if i < 0 {
		return nil
	}
	s := info.item.GetMediaSources()[i]
	var facts []fact
	add := func(caption, value string) {
		if value != "" {
			facts = append(facts, fact{style.T(caption), value, nil})
		}
	}
	streams := func(kind libraryv1.StreamKind) []string {
		var out []string
		for _, m := range s.GetStreams() {
			if m.GetKind() == kind {
				out = append(out, streamText(m))
			}
		}
		return out
	}
	if v := videoOf(s); v != nil {
		parts := []string{resolutionOf(s), strings.ToUpper(v.GetCodec()), rangeNames[v.GetRange()]}
		add("item.video", joinFacts(slices.DeleteFunc(parts, func(p string) bool { return p == "" })))
	}
	add("item.audioTracks", strings.Join(streams(libraryv1.StreamKind_STREAM_KIND_AUDIO), "\n"))
	add("item.subtitleTracks", strings.Join(streams(libraryv1.StreamKind_STREAM_KIND_SUBTITLE), "\n"))
	file := []string{path.Base(s.GetPath())}
	if s.GetSizeBytes() > 0 {
		file = append(file, size(uint64(s.GetSizeBytes())))
	}
	if s.GetPath() != "" {
		add("item.file", strings.Join(file, "\n"))
	}
	return facts
}

func videoOf(s *libraryv1.MediaSource) *libraryv1.MediaStream {
	for _, m := range s.GetStreams() {
		if m.GetKind() == libraryv1.StreamKind_STREAM_KIND_VIDEO {
			return m
		}
	}
	return nil
}

// resolutionOf names the resolution of a source's video, as "4K".
func resolutionOf(s *libraryv1.MediaSource) string {
	v := videoOf(s)
	switch {
	case v == nil || v.GetHeight() == 0:
		return ""
	case v.GetWidth() >= 3200 || v.GetHeight() >= 2000:
		return "4K"
	case v.GetWidth() >= 1800 || v.GetHeight() >= 1000:
		return "1080p"
	case v.GetWidth() >= 1200 || v.GetHeight() >= 700:
		return "720p"
	}
	return fmt.Sprintf("%dp", v.GetHeight())
}

var rangeNames = map[libraryv1.VideoRange]string{
	libraryv1.VideoRange_VIDEO_RANGE_HDR10:        "HDR10",
	libraryv1.VideoRange_VIDEO_RANGE_HDR10_PLUS:   "HDR10+",
	libraryv1.VideoRange_VIDEO_RANGE_HLG:          "HLG",
	libraryv1.VideoRange_VIDEO_RANGE_DOLBY_VISION: "Dolby Vision",
}

// streamText returns a stream's language or title, codec and channels,
// as the details list them.
func streamText(m *libraryv1.MediaStream) string {
	var channels string
	switch n := m.GetChannels(); {
	case n == 6:
		channels = "5.1"
	case n == 8:
		channels = "7.1"
	case n > 0:
		channels = fmt.Sprintf("%d ch", n)
	}
	parts := []string{trackName(m.GetTitle(), m.GetLanguage(), m.GetIndex()), strings.ToUpper(m.GetCodec()), channels}
	return joinFacts(slices.DeleteFunc(parts, func(p string) bool { return p == "" }))
}

// studiosByKind splits an item's studios into its makers, its labels and
// the rest, by the kinds that follow its studio IDs.
func studiosByKind(it *libraryv1.Item) (studios, makers, labels []string) {
	kinds := it.GetStudioKinds()
	for i, name := range it.GetStudios() {
		var kind libraryv1.StudioKind
		if len(kinds) == len(it.GetStudios()) {
			kind = kinds[i]
		}
		switch kind {
		case libraryv1.StudioKind_STUDIO_KIND_MAKER:
			makers = append(makers, name)
		case libraryv1.StudioKind_STUDIO_KIND_LABEL:
			labels = append(labels, name)
		default:
			studios = append(studios, name)
		}
	}
	return studios, makers, labels
}

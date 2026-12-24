package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// discoveredState is the state of the pages of discovered people and
// collections.
type discoveredState struct {
	people      map[string]*task[*acquisitionv1.Person]
	collections map[string]*task[*acquisitionv1.Collection]
	ratings     map[string]*task[[]*pluginv1.Rating]
	allStudios  bool // a title's studios shown past minStudios
	kinds       int  // the kinds of a person's titles shown: all, movies or series
	more        bool // a person's whole biography shown

	asking   bool // the dialog choosing a collection's movies is open
	chosen   map[int32]bool
	blocking bool
	err      error
}

// taskIn returns the task of m under k, made when there is none.
func taskIn[T any](m *map[string]*task[T], k string) *task[T] {
	if *m == nil {
		*m = map[string]*task[T]{}
	}
	t := (*m)[k]
	if t == nil {
		t = &task[T]{}
		(*m)[k] = t
	}
	return t
}

// discoveredPersonPath returns the path of a discovered person's page.
func discoveredPersonPath(server, tmdb string) string {
	return "/discover/person/" + server + "/" + tmdb
}

// collectionPath returns the path of a discovered collection's page.
func collectionPath(server string, tmdb int32) string {
	return "/discover/collection/" + server + "/" + strconv.Itoa(int(tmdb))
}

// tmdbParam returns a route's TMDB ID.
func tmdbParam(r *ui.Route) int32 {
	n, _ := strconv.ParseInt(r.Param("tmdb"), 10, 32)
	return int32(n)
}

// discoveredPersonPage builds a discovered person's page, as Seerr's: their
// photo, dates, other names, biography and links, then the titles they
// play in and work on, the department they are known for first.
func (a *App) discoveredPersonPage(r *ui.Route) {
	server, tmdb := r.Param("server"), tmdbParam(r)
	st := &a.discoveredState
	language := discoverLanguage()
	t := load(a, taskIn(&st.people, key(server, tmdb)), key("dperson", server, tmdb, language, a.generation, a.discoverState.reload), func(ctx context.Context) (*acquisitionv1.Person, error) {
		res, err := a.discoverService(server).GetPerson(ctx, acquisitionv1.GetPersonRequest_builder{TmdbId: &tmdb, Language: &language}.Build())
		return res.GetPerson(), err
	})
	if taskStatus(t, func() { st.people[key(server, tmdb)].key = "" }, nil) {
		return
	}
	p := t.value
	if p == nil {
		statusView("error", style.T("state.notFound"), style.T("state.notFoundMessage"), nil)
		return
	}
	r.Title(p.GetName())
	of := func(ts []*acquisitionv1.PersonTitle) []*acquisitionv1.PersonTitle {
		var out []*acquisitionv1.PersonTitle
		for _, pt := range ts {
			series := pt.GetTitle().GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES
			if pt.GetTitle() != nil && (st.kinds == 0 || series == (st.kinds == 2)) {
				out = append(out, pt)
			}
		}
		return out
	}
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Gap(32), mygostyle.Padding(0, 0, 40)).Children(func() {
			a.discoveredPersonHeader(p)
			cast := func() { a.personTitleGrid(server, style.T("person.appearances"), of(p.GetCast()), false) }
			crew := func() { a.personTitleGrid(server, style.T("person.crew"), of(p.GetCrew()), true) }
			if d := p.GetKnownForDepartment(); d == "" || d == "Acting" {
				cast()
				crew()
			} else {
				crew()
				cast()
			}
		})
	})
}

func (a *App) discoveredPersonHeader(p *acquisitionv1.Person) {
	colors := style.Colors()
	st := &a.discoveredState
	const w = 176
	ui.Row().Style(mygostyle.Padding(a.pageTop(), style.Layout().Margin, 0), mygostyle.Gap(24), mygostyle.Align(mygostyle.Start)).Children(func() {
		ui.Box().Style(mygostyle.Width(w), mygostyle.Height(w), mygostyle.NoShrink(true), mygostyle.Radius(w/2), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(colors.Fill)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
			if bitmap := a.opts.Images.Get(sized(p.GetImageUrl(), 342), w, scale); bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
			} else {
				noArtwork("profile", w)
			}
		})
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MaxWidth(768), mygostyle.Gap(12), mygostyle.Align(mygostyle.Start)).Children(func() {
			style.Text(ui.Text(p.GetName()), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			var facts []string
			if born, err := parseDay(p.GetBirthday()); err == nil {
				end := time.Now()
				if died, err := parseDay(p.GetDeathday()); err == nil {
					end = died
				}
				facts = append(facts, style.T("person.born", "date", longDate(born), "age", yearsBetween(born, end)))
			}
			if place := p.GetPlaceOfBirth(); place != "" {
				facts = append(facts, place)
			}
			if died, err := parseDay(p.GetDeathday()); err == nil {
				facts = append(facts, style.T("person.died", "date", longDate(died)))
			}
			if len(facts) > 0 {
				style.Text(ui.Text(strings.Join(facts, " | ")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
			if names := p.GetAlsoKnownAs(); len(names) > 0 {
				style.Text(ui.Text(style.T("person.alsoKnownAs", "names", strings.Join(names, ", "))), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
			var links []externalLink
			if id := p.GetExternalIds()["tmdb"]; id != "" {
				links = append(links, externalLink{"TMDB", "https://www.themoviedb.org/person/" + id})
			}
			if id := p.GetExternalIds()["imdb"]; id != "" {
				links = append(links, externalLink{"IMDb", "https://www.imdb.com/name/" + id})
			}
			a.externalLinks(links)
			if bio := p.GetBiography(); bio != "" {
				ui.Column().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Start)).Children(func() {
					attrs := []mygostyle.Attr{mygostyle.TextColor(style.Color(colors.TextPrimary))}
					if !st.more {
						attrs = append(attrs, mygostyle.MaxLines(6))
					}
					style.Text(ui.Text(bio), style.Type().Body).Style(attrs...).Selectable()
					label := style.T("person.more")
					if st.more {
						label = style.T("person.less")
					}
					linkButton(label).OnClick(func() {
						st.more = !st.more
						a.dirty()
					})
				})
			}
			segmented(&st.kinds, style.T("person.allKinds"), style.T("person.movies"), style.T("person.series")).Style(mygostyle.Width(300))
		})
	})
}

// externalLink is a link to a title or person elsewhere.
type externalLink struct{ name, url string }

// externalLinks builds links elsewhere as pills, as the library person's.
func (a *App) externalLinks(links []externalLink) {
	if len(links) == 0 || a.opts.OpenURL == nil {
		return
	}
	colors := style.Colors()
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true)).Children(func() {
		for i, l := range links {
			b := ui.ButtonBase().Key(i).Style(
				mygostyle.Height(30), mygostyle.Padding(0, 14), mygostyle.Gap(6), mygostyle.Radius(design.RadiusFull), mygostyle.Align(mygostyle.Center),
				mygostyle.Background(style.Color(colors.Fill)),
				mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))),
			).Label(l.name)
			b.Children(func() {
				style.Text(ui.Text(l.name), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary)))
				ui.Icon(style.Icon("external", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.TextSecondary)))
			})
			b.OnClick(func() {
				_ = a.opts.OpenURL(l.url)
			})
		}
	})
}

// personTitleGrid builds a section of a discovered person's titles, each
// with the role they have in it; with jobs, their roles are crew jobs,
// joined with commas.
func (a *App) personTitleGrid(server, title string, titles []*acquisitionv1.PersonTitle, jobs bool) {
	if len(titles) == 0 {
		return
	}
	colors := style.Colors()
	width, _ := a.gridColumns()
	ui.Column().Key(title).Style(mygostyle.Gap(12)).Children(func() {
		ui.Row().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(8), mygostyle.Align(mygostyle.End)).Children(func() {
			style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			style.Text(ui.Text(fmt.Sprint(len(titles))), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		})
		ui.Row().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.GapX(style.Layout().Gutter), mygostyle.GapY(24), mygostyle.Wrap(true)).Children(func() {
			for i, pt := range titles {
				role := pt.GetRole()
				if jobs {
					role = jobNames(role)
				}
				a.discoveredCard(server, pt.GetTitle(), width, role).Key(i)
			}
		})
	})
}

// collectionStatus returns what the server has of a collection, as Seerr
// marks it: available when it has every movie, partially available when
// some, requested when every other movie is requested, blocklisted when
// every movie is.
func collectionStatus(parts []*acquisitionv1.DiscoveredTitle) acquisitionv1.MediaStatus {
	if len(parts) == 0 {
		return acquisitionv1.MediaStatus_MEDIA_STATUS_UNSPECIFIED
	}
	every := func(f func(s acquisitionv1.MediaStatus) bool) bool {
		for _, p := range parts {
			if !f(p.GetStatus()) {
				return false
			}
		}
		return true
	}
	is := func(want ...acquisitionv1.MediaStatus) func(acquisitionv1.MediaStatus) bool {
		return func(s acquisitionv1.MediaStatus) bool {
			for _, w := range want {
				if s == w {
					return true
				}
			}
			return false
		}
	}
	has := is(acquisitionv1.MediaStatus_MEDIA_STATUS_AVAILABLE, acquisitionv1.MediaStatus_MEDIA_STATUS_PARTIALLY_AVAILABLE)
	switch {
	case every(is(acquisitionv1.MediaStatus_MEDIA_STATUS_BLOCKLISTED)):
		return acquisitionv1.MediaStatus_MEDIA_STATUS_BLOCKLISTED
	case every(is(acquisitionv1.MediaStatus_MEDIA_STATUS_AVAILABLE)):
		return acquisitionv1.MediaStatus_MEDIA_STATUS_AVAILABLE
	case !every(func(s acquisitionv1.MediaStatus) bool { return !has(s) }):
		return acquisitionv1.MediaStatus_MEDIA_STATUS_PARTIALLY_AVAILABLE
	case every(is(acquisitionv1.MediaStatus_MEDIA_STATUS_REQUESTED, acquisitionv1.MediaStatus_MEDIA_STATUS_WANTED)):
		return acquisitionv1.MediaStatus_MEDIA_STATUS_REQUESTED
	}
	return acquisitionv1.MediaStatus_MEDIA_STATUS_UNSPECIFIED
}

// collection loads a collection of a server.
func (a *App) collection(server string, tmdb int32) *task[*acquisitionv1.Collection] {
	st := &a.discoveredState
	language := discoverLanguage()
	return load(a, taskIn(&st.collections, key(server, tmdb)), key("collection", server, tmdb, language, a.generation, a.discoverState.reload), func(ctx context.Context) (*acquisitionv1.Collection, error) {
		res, err := a.discoverService(server).GetCollection(ctx, acquisitionv1.GetCollectionRequest_builder{TmdbCollectionId: &tmdb, Language: &language}.Build())
		return res.GetCollection(), err
	})
}

// collectionPage builds a discovered collection, as Seerr's: its backdrop,
// poster, name and overview, Request asking for the movies of it chosen,
// and for administrators Blocklist, then its movies.
func (a *App) collectionPage(r *ui.Route) {
	server, tmdb := r.Param("server"), tmdbParam(r)
	t := a.collection(server, tmdb)
	if taskStatus(t, func() { a.discoveredState.collections[key(server, tmdb)].key = "" }, nil) {
		return
	}
	col := t.value
	if col == nil {
		statusView("error", style.T("state.notFound"), style.T("state.notFoundMessage"), nil)
		return
	}
	r.Title(col.GetName())
	colors := style.Colors()
	width, _ := a.gridColumns()
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Gap(32), mygostyle.Padding(0, 0, 40)).Children(func() {
			a.collectionHeader(server, tmdb, col)
			ui.Column().Style(mygostyle.Gap(12)).Children(func() {
				style.Text(ui.Text(style.T("collection.movies")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Margin(0, style.Layout().Margin))
				ui.Row().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.GapX(style.Layout().Gutter), mygostyle.GapY(24), mygostyle.Wrap(true)).Children(func() {
					for i, p := range col.GetParts() {
						a.discoveredCard(server, p, width, "").Key(i)
					}
				})
			})
		})
	})
	a.collectionDialog(server, col)
}

func (a *App) collectionHeader(server string, tmdb int32, col *acquisitionv1.Collection) {
	c := ui.Current()
	st := &a.discoveredState
	_, wh := windowSize(c)
	height := min(max(wh*0.6, 440), 600)
	white := mygostyle.RGB(255, 255, 255)
	status := collectionStatus(col.GetParts())
	blocked := status == acquisitionv1.MediaStatus_MEDIA_STATUS_BLOCKLISTED
	requestable := false
	for _, p := range col.GetParts() {
		requestable = requestable || p.GetRequestable()
	}
	ui.Box().Style(mygostyle.Height(height), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(design.DarkColors.SurfaceRaised))).DragWindow().Children(func() {
		if bitmap := a.opts.Images.Get(sized(col.GetBackdropUrl(), 1280), a.contentWidth, scale); bitmap != nil {
			ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0))
		}
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 55,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.9)}, {At: 0.5, Color: mygostyle.RGBA(0, 0, 0, 0.45)}, {At: 1, Color: mygostyle.RGBA(0, 0, 0, 0)}},
		}))
		ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(40), mygostyle.Right(40), mygostyle.Bottom(40), mygostyle.Gap(40), mygostyle.Align(mygostyle.End)).Children(func() {
			if poster := a.opts.Images.Get(sized(col.GetPosterUrl(), 500), 200, scale); poster != nil {
				ui.Box().Style(mygostyle.Width(200), mygostyle.Height(300), mygostyle.NoShrink(true), mygostyle.Radius(8), mygostyle.Overflow(mygostyle.Clip), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.4)})).Children(func() {
					ui.Image(poster).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
				})
			}
			ui.Column().Style(mygostyle.MaxWidth(640), mygostyle.MinWidth(0), mygostyle.Gap(12)).Children(func() {
				style.Text(ui.Text(col.GetName()), style.Type().Display).Style(mygostyle.TextColor(white), mygostyle.MaxLines(3)).Selectable()
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
					style.Text(ui.Text(style.T("collection.movieCount", "count", len(col.GetParts()))), style.Type().Callout).Style(mygostyle.TextColor(white.Alpha(0.8)))
					if s := statusLabel(status); s != "" {
						style.Text(ui.Text(s), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(white), mygostyle.Padding(1, 6), mygostyle.Radius(4), mygostyle.Background(white.Alpha(0.2)))
					}
				})
				if o := col.GetOverview(); o != "" {
					style.Text(ui.Text(o), style.Type().Body).Style(mygostyle.TextColor(white.Alpha(0.85)), mygostyle.MaxLines(4))
				}
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Wrap(true), mygostyle.Padding(8, 0, 0)).Children(func() {
					if requestable {
						a.heroButton("add", style.T("collection.request"), true).OnClick(func() {
							st.asking, st.err, st.chosen = true, nil, map[int32]bool{}
							for _, p := range col.GetParts() {
								if p.GetRequestable() {
									st.chosen[tmdbOf(p)] = true
								}
							}
							a.dirty()
						})
					}
					if a.isAdmin(server) {
						icon, label := "close", style.T("collection.block")
						if blocked {
							icon, label = "check", style.T("collection.unblock")
						}
						b := a.heroButton(icon, label, false)
						if st.blocking {
							b.Style(mygostyle.Opacity(0.5))
						}
						b.OnClick(func() {
							if !st.blocking {
								a.blockCollection(server, tmdb, !blocked)
							}
						})
					}
				})
				if st.err != nil && !st.asking {
					style.Text(ui.Text(errorMessage(st.err)), style.Type().Callout).Style(mygostyle.TextColor(white)).Selectable()
				}
			})
		})
	})
}

// blockCollection blocklists a collection's movies, or takes them off the
// blocklist.
func (a *App) blockCollection(server string, tmdb int32, block bool) {
	st := &a.discoveredState
	st.blocking, st.err = true, nil
	a.dirty()
	go func() {
		svc := a.requestService(server)
		var err error
		if block {
			_, err = svc.BlockCollection(a.ctx, acquisitionv1.BlockCollectionRequest_builder{TmdbCollectionId: &tmdb}.Build())
		} else {
			_, err = svc.UnblockCollection(a.ctx, acquisitionv1.UnblockCollectionRequest_builder{TmdbCollectionId: &tmdb}.Build())
		}
		a.opts.Update(func() {
			st.blocking, st.err = false, err
			a.discoverState.reload++
		})
	}()
}

// collectionDialog builds the dialog choosing the movies of a collection
// to request, all those not requested yet at first.
func (a *App) collectionDialog(server string, col *acquisitionv1.Collection) {
	st := &a.discoveredState
	if !st.asking {
		return
	}
	colors := style.Colors()
	var open, chosen []int32
	for _, p := range col.GetParts() {
		if p.GetRequestable() {
			open = append(open, tmdbOf(p))
			if st.chosen[tmdbOf(p)] {
				chosen = append(chosen, tmdbOf(p))
			}
		}
	}
	ui.Dialog(bindBool(&st.asking), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(440), mygostyle.MaxHeight(600), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("discover.requestTitle", "name", col.GetName())), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
				ui.Column().Style(mygostyle.Gap(2)).Children(func() {
					all := len(chosen) == len(open)
					ui.Checkbox(bindBoolChange(&all, func(v bool) {
						for _, n := range open {
							st.chosen[n] = v
						}
					}), style.T("collection.allMovies")).Style(mygostyle.MinHeight(40))
					for _, p := range col.GetParts() {
						id := tmdbOf(p)
						on := st.chosen[id]
						ui.Row().Key(id).Style(mygostyle.MinHeight(40), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
							ui.Checkbox(bindBoolChange(&on, func(v bool) {
								st.chosen[id] = v
							}), p.GetName()).Style(mygostyle.Grow(1)).Disabled(!p.GetRequestable())
							if p.GetYear() > 0 {
								style.Text(ui.Text(fmt.Sprint(p.GetYear())), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
							}
							if l := statusLabel(p.GetStatus()); l != "" {
								style.Text(ui.Text(l), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
							}
						})
					}
				})
			})
			if st.err != nil {
				style.Text(ui.Text(style.T("discover.requestFailed", "reason", errorMessage(st.err))), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Justify(mygostyle.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					st.asking = false
					a.dirty()
				})
				ui.PrimaryButton(style.T("collection.requestMovies", "count", len(chosen))).Disabled(st.blocking || len(chosen) == 0).OnClick(func() {
					a.requestMovies(server, chosen)
				})
			})
		})
	})
}

// requestMovies requests movies one by one, stopping at the first that
// fails.
func (a *App) requestMovies(server string, ids []int32) {
	st := &a.discoveredState
	st.blocking, st.err = true, nil
	a.dirty()
	go func() {
		kind := acquisitionv1.MediaKind_MEDIA_KIND_MOVIE
		var err error
		for _, id := range ids {
			if _, err = a.requestService(server).CreateRequest(a.ctx, acquisitionv1.CreateRequestRequest_builder{MediaKind: &kind, TmdbId: &id}.Build()); err != nil {
				break
			}
		}
		a.opts.Update(func() {
			st.blocking, st.err = false, err
			if err == nil {
				st.asking = false
			}
			a.discoverState.reload++
		})
	}()
}

package app

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// metadataState is the state of an item's metadata dialogs, as the web
// UI's (apps/web/src/screens/metadata.tsx).
type metadataState struct {
	busy bool
	err  error
	// before and form are the edit form's fields as the item had them and
	// as edited.
	before, form metadataForm
	idKinds      task[[]*libraryv1.ExternalIdKind]
	// name and year are the identify search's fields; query is what was
	// searched.
	name, year string
	query      string
	results    task[[]*libraryv1.RemoteSearchResult]
	replace    bool
	// imageKind is the kind of images shown, an index of imageKinds;
	// deleting is the URL of the image asked about deleting.
	imageKind int
	remote    task[[]*libraryv1.RemoteImage]
	deleting  string
	// closing asks before the edit form closes with its changes.
	closing closeGuard
}

// metadataForm is the edit form's fields: text by ItemMetadata's field
// name, external IDs, and locks.
type metadataForm struct {
	text         map[string]string
	status       int
	externalIDs  map[string]string
	locked       bool
	lockedFields []libraryv1.MetadataField
}

func (a *App) metadataService(id string) libraryv1connect.MetadataServiceClient {
	return libraryv1connect.NewMetadataServiceClient(a.connectHTTP(), serverURL(id))
}

// identifiable reports whether the providers identify an item of a kind.
func identifiable(kind libraryv1.ItemKind) bool {
	switch kind {
	case libraryv1.ItemKind_ITEM_KIND_MOVIE, libraryv1.ItemKind_ITEM_KIND_SERIES, libraryv1.ItemKind_ITEM_KIND_MUSIC_ARTIST,
		libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM, libraryv1.ItemKind_ITEM_KIND_MUSIC_VIDEO, libraryv1.ItemKind_ITEM_KIND_BOOK,
		libraryv1.ItemKind_ITEM_KIND_AUDIOBOOK:
		return true
	}
	return false
}

// metadataDone ends a change of the item's metadata: the dialog closes
// as it went, and what shows the item loads again.
func (a *App) metadataDone(m *moreState, err error, close bool) {
	m.metadata.busy, m.metadata.err = false, err
	if err != nil {
		return
	}
	if close {
		m.open = false
	}
	a.generation++
}

// dayOf returns a time's day as "2006-01-02", empty for none.
func dayOf(ts *timestamppb.Timestamp) string {
	if ts == nil {
		return ""
	}
	return ts.AsTime().UTC().Format(time.DateOnly)
}

// numberOf returns a number as text, empty for 0.
func numberOf[T int32 | float64](n T) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func formOf(it *libraryv1.Item) metadataForm {
	runtime := ""
	if it.HasRuntime() {
		runtime = strconv.Itoa(int(it.GetRuntime().AsDuration().Round(time.Minute).Minutes()))
	}
	list := func(v []string) string { return strings.Join(v, ", ") }
	return metadataForm{
		text: map[string]string{
			"name": it.GetName(), "original_title": it.GetOriginalTitle(), "sort_name": it.GetSortName(),
			"overview": it.GetOverview(), "tagline": it.GetTagline(), "production_year": numberOf(it.GetProductionYear()),
			"premiere_date": dayOf(it.GetPremiereDate()), "end_date": dayOf(it.GetEndDate()), "runtime": runtime,
			"official_rating": it.GetOfficialRating(), "custom_rating": it.GetCustomRating(),
			"community_rating": numberOf(it.GetCommunityRating()), "critic_rating": numberOf(it.GetCriticRating()),
			"genres": list(it.GetGenres()), "tags": list(it.GetTags()), "studios": list(it.GetStudios()),
			"production_locations": list(it.GetProductionLocations()), "artists": list(it.GetArtists()),
			"album_artists": list(it.GetAlbumArtists()), "index_number": numberOf(it.GetIndexNumber()),
			"parent_index_number": numberOf(it.GetParentIndexNumber()), "absolute_number": numberOf(it.GetAbsoluteNumber()),
			"metadata_language": it.GetMetadataLanguage(), "metadata_country": it.GetMetadataCountry(),
		},
		status:       int(it.GetSeriesStatus()),
		externalIDs:  maps.Clone(it.GetExternalIds()),
		locked:       it.GetLocked(),
		lockedFields: slices.Clone(it.GetLockedFields()),
	}
}

// unlist splits text separated by commas.
func unlist(v string) []string {
	var out []string
	for s := range strings.SplitSeq(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// changesOf returns the form's changed fields as ItemMetadata and its
// update mask's paths; bad is a field whose text is not a valid value.
func changesOf(before, after metadataForm) (md *libraryv1.ItemMetadata, paths []string, bad string) {
	t := after.text
	for _, k := range slices.Sorted(maps.Keys(t)) {
		if t[k] != before.text[k] {
			paths = append(paths, k)
		}
	}
	if after.status != before.status {
		paths = append(paths, "series_status")
	}
	ids := map[string]string{}
	for k, v := range after.externalIDs {
		if v = strings.TrimSpace(v); v != "" || before.externalIDs[k] != "" {
			ids[k] = v
		}
	}
	if !maps.Equal(ids, before.externalIDs) {
		paths = append(paths, "external_ids")
	}
	if after.locked != before.locked {
		paths = append(paths, "locked")
	}
	if !slices.Equal(after.lockedFields, before.lockedFields) {
		paths = append(paths, "locked_fields")
	}
	number := func(k string, lo, hi float64) (float64, bool) {
		s := strings.TrimSpace(t[k])
		if s == "" {
			return 0, true
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || n < lo || n > hi {
			bad = k
			return 0, false
		}
		return n, true
	}
	day := func(k string) *timestamppb.Timestamp {
		s := strings.TrimSpace(t[k])
		if s == "" {
			return nil
		}
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			bad = k
			return nil
		}
		return timestamppb.New(d)
	}
	b := libraryv1.ItemMetadata_builder{
		Name: new(strings.TrimSpace(t["name"])), OriginalTitle: new(strings.TrimSpace(t["original_title"])),
		SortName: new(strings.TrimSpace(t["sort_name"])), Overview: new(strings.TrimSpace(t["overview"])),
		Tagline: new(strings.TrimSpace(t["tagline"])), PremiereDate: day("premiere_date"), EndDate: day("end_date"),
		OfficialRating: new(strings.TrimSpace(t["official_rating"])), CustomRating: new(strings.TrimSpace(t["custom_rating"])),
		Genres: unlist(t["genres"]), Tags: unlist(t["tags"]), Studios: unlist(t["studios"]),
		ProductionLocations: unlist(t["production_locations"]), Artists: unlist(t["artists"]), AlbumArtists: unlist(t["album_artists"]),
		SeriesStatus: new(libraryv1.SeriesStatus(after.status)), ExternalIds: ids,
		Locked: new(after.locked), LockedFields: after.lockedFields,
		MetadataLanguage: new(t["metadata_language"]), MetadataCountry: new(t["metadata_country"]),
	}
	if n, ok := number("production_year", 0, 9999); ok {
		b.ProductionYear = new(int32(n))
	}
	if n, ok := number("runtime", 0, 100000); ok && strings.TrimSpace(t["runtime"]) != "" {
		b.Runtime = durationpb.New(time.Duration(n * float64(time.Minute)))
	}
	if n, ok := number("community_rating", 0, 10); ok {
		b.CommunityRating = new(n)
	}
	if n, ok := number("critic_rating", 0, 100); ok {
		b.CriticRating = new(n)
	}
	for k, f := range map[string]**int32{"index_number": &b.IndexNumber, "parent_index_number": &b.ParentIndexNumber, "absolute_number": &b.AbsoluteNumber} {
		if n, ok := number(k, 0, 1e6); ok && strings.TrimSpace(t[k]) != "" {
			*f = new(int32(n))
		}
	}
	return b.Build(), paths, bad
}

// lockable are the fields locked one by one, with their labels' keys.
var lockable = []struct {
	field libraryv1.MetadataField
	label string
}{
	{libraryv1.MetadataField_METADATA_FIELD_NAME, "metadata.lockName"},
	{libraryv1.MetadataField_METADATA_FIELD_OVERVIEW, "metadata.overview"},
	{libraryv1.MetadataField_METADATA_FIELD_GENRES, "metadata.genres"},
	{libraryv1.MetadataField_METADATA_FIELD_TAGS, "metadata.tags"},
	{libraryv1.MetadataField_METADATA_FIELD_STUDIOS, "metadata.studios"},
	{libraryv1.MetadataField_METADATA_FIELD_PRODUCTION_LOCATIONS, "metadata.locations"},
	{libraryv1.MetadataField_METADATA_FIELD_OFFICIAL_RATING, "metadata.officialRating"},
	{libraryv1.MetadataField_METADATA_FIELD_RUNTIME, "metadata.runtime"},
	{libraryv1.MetadataField_METADATA_FIELD_CAST, "metadata.cast"},
}

// metadataField builds a labelled field of the edit form: half the
// form's width, or all of it when wide.
func metadataField(label string, wide bool, field func() ui.Element) {
	colors := style.Colors()
	w := mygostyle.Width(300)
	if wide {
		w = mygostyle.Width(mygostyle.Percent(100))
	}
	ui.Column().Key(label).Style(mygostyle.Gap(4), mygostyle.MinWidth(0), w).Children(func() {
		style.Text(ui.Text(label), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		field().Style(mygostyle.Width(mygostyle.Fill)).Label(label)
	})
}

// switchRow builds a toggle with its label before it.
func switchRow(label string, on *bool, width float32, onChange ...func(bool)) {
	var cb func(bool)
	if len(onChange) > 0 {
		cb = onChange[0]
	}
	ui.Row().Key(label).Style(mygostyle.Width(width), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextPrimary)))
		ui.Switch(bindBoolChange(on, cb), label)
	})
}

// metadataChoice builds the edit form's select of a field's code among
// those choices lists, the first following the library.
func (a *App) metadataChoice(server string, f *metadataForm, k, label string,
	choices func(server, none, current string) ([]string, []string),
) {
	metadataField(label, false, func() ui.Element {
		codes, labels := choices(server, style.T("metadata.libraryDefault"), f.text[k])
		chosen := labels[max(slices.Index(codes, f.text[k]), 0)]
		return selectOf(&chosen, labels, func(v string) {
			f.text[k] = codes[slices.Index(labels, v)]
		})
	})
}

// editDialog builds the dialog editing the item's fields and locks,
// which saves only those changed.
func (a *App) editDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	md := &m.metadata
	f := &md.form
	kind := it.GetKind()
	kinds := load(a, &md.idKinds, key("idKinds", server, kind), func(ctx context.Context) ([]*libraryv1.ExternalIdKind, error) {
		res, err := a.metadataService(server).ListExternalIdKinds(ctx, libraryv1.ListExternalIdKindsRequest_builder{ItemKind: &kind}.Build())
		return res.GetKinds(), err
	})
	video := kind == libraryv1.ItemKind_ITEM_KIND_MOVIE || kind == libraryv1.ItemKind_ITEM_KIND_EPISODE ||
		kind == libraryv1.ItemKind_ITEM_KIND_VIDEO || kind == libraryv1.ItemKind_ITEM_KIND_MUSIC_VIDEO
	music := kind == libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM || kind == libraryv1.ItemKind_ITEM_KIND_TRACK || kind == libraryv1.ItemKind_ITEM_KIND_MUSIC_VIDEO
	series := kind == libraryv1.ItemKind_ITEM_KIND_SERIES
	episode := kind == libraryv1.ItemKind_ITEM_KIND_EPISODE
	metadata, paths, bad := changesOf(md.before, *f)
	save := func() {
		if len(paths) == 0 {
			m.open = false
			return
		}
		id := it.GetId()
		md.busy, md.err = true, nil
		go func() {
			_, err := a.metadataService(server).UpdateItem(a.ctx, libraryv1.UpdateItemRequest_builder{
				Id: &id, Metadata: metadata, UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
			}.Build())
			a.opts.Update(func() { a.metadataDone(m, err, true) })
		}()
	}
	text := func(k, label string, wide bool, placeholder string) {
		metadataField(label, wide, func() ui.Element {
			v := f.text[k]
			sig := bindSignal(&v, func(val string) {
				f.text[k] = val
				a.dirty()
			})
			return ui.TextInput(sig).Placeholder(placeholder).Style()
		})
	}
	commas := style.T("metadata.commas")
	md.closing.changed = len(paths) > 0
	guardClose(&m.open, &md.closing, func(open *bool) {
		ui.Dialog(bindBool(open), func(_ ui.Element) {
			ui.Column().Style(mygostyle.Width(620), mygostyle.MaxHeight(720), mygostyle.Gap(12)).Children(func() {
				style.Text(ui.Text(style.T("metadata.editTitle", "name", it.GetName())), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
				ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
					ui.Column().Style(mygostyle.Gap(12), mygostyle.Padding(0, 4, 4, 0)).Children(func() {
						ui.Row().Style(mygostyle.Wrap(true), mygostyle.GapX(16), mygostyle.GapY(12)).Children(func() {
							text("name", style.T("metadata.name"), true, "")
							text("original_title", style.T("metadata.originalTitle"), false, "")
							text("sort_name", style.T("metadata.sortName"), false, f.text["name"])
							metadataField(style.T("metadata.overview"), true, func() ui.Element {
								v := f.text["overview"]
								sig := bindSignal(&v, func(val string) {
									f.text["overview"] = val
									a.dirty()
								})
								return ui.TextArea(sig).Style(mygostyle.Height(112))
							})
							if kind == libraryv1.ItemKind_ITEM_KIND_MOVIE || series {
								text("tagline", style.T("metadata.tagline"), true, "")
							}
							if kind == libraryv1.ItemKind_ITEM_KIND_SEASON {
								text("index_number", style.T("metadata.seasonNumber"), false, "")
							}
							if episode {
								text("parent_index_number", style.T("metadata.seasonNumber"), false, "")
							}
							switch kind {
							case libraryv1.ItemKind_ITEM_KIND_EPISODE:
								text("index_number", style.T("metadata.episodeNumber"), false, "")
								text("absolute_number", style.T("metadata.absoluteNumber"), false, "")
							case libraryv1.ItemKind_ITEM_KIND_TRACK:
								text("index_number", style.T("metadata.trackNumber"), false, "")
							}
							text("production_year", style.T("metadata.year"), false, "")
							premiere := style.T("metadata.releaseDate")
							if series {
								premiere = style.T("metadata.firstAired")
							}
							text("premiere_date", premiere, false, "YYYY-MM-DD")
							if series {
								text("end_date", style.T("metadata.endDate"), false, "YYYY-MM-DD")
								metadataField(style.T("metadata.status"), false, func() ui.Element {
									labels := []string{
										style.T("metadata.statusUnknown"), style.T("metadata.continuing"),
										style.T("metadata.ended"), style.T("metadata.unreleased"),
									}
									chosen := labels[min(max(f.status, 0), len(labels)-1)]
									return selectOf(&chosen, labels, func(v string) {
										f.status = slices.Index(labels, v)
									})
								})
							}
							if video {
								text("runtime", style.T("metadata.runtimeMinutes"), false, "")
							}
							text("official_rating", style.T("metadata.officialRating"), false, "")
							text("custom_rating", style.T("metadata.customRating"), false, "")
							text("community_rating", style.T("metadata.communityRating"), false, "")
							text("critic_rating", style.T("metadata.criticRating"), false, "")
							if music {
								text("artists", style.T("metadata.artists"), true, commas)
							}
							if kind == libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM {
								text("album_artists", style.T("metadata.albumArtists"), true, commas)
							}
							text("genres", style.T("metadata.genres"), true, commas)
							text("tags", style.T("metadata.tags"), true, commas)
							text("studios", style.T("metadata.studios"), true, commas)
							text("production_locations", style.T("metadata.locations"), true, commas)
							if identifiable(kind) {
								a.metadataChoice(server, f, "metadata_language", style.T("libraries.language"), a.languageChoices)
								a.metadataChoice(server, f, "metadata_country", style.T("libraries.country"), a.countryChoices)
							}
						})
						if len(kinds.value) > 0 {
							style.Text(ui.Text(style.T("metadata.externalIds")), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Margin(8, 0, 0))
							ui.Row().Style(mygostyle.Wrap(true), mygostyle.GapX(16), mygostyle.GapY(12)).Children(func() {
								for _, x := range kinds.value {
									metadataField(x.GetName(), false, func() ui.Element {
										v := f.externalIDs[x.GetKey()]
										sig := bindSignal(&v, func(val string) {
											if f.externalIDs == nil {
												f.externalIDs = map[string]string{}
											}
											f.externalIDs[x.GetKey()] = val
											a.dirty()
										})
										return ui.TextInput(sig).Style()
									})
								}
							})
						}
						style.Text(ui.Text(style.T("metadata.locks")), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Margin(8, 0, 0))
						switchRow(style.T("metadata.lockAll"), &f.locked, 612)
						if !f.locked {
							ui.Row().Style(mygostyle.Wrap(true), mygostyle.GapX(16), mygostyle.GapY(8)).Children(func() {
								for _, l := range lockable {
									on := slices.Contains(f.lockedFields, l.field)
									switchRow(style.T(l.label), &on, 300, func(v bool) {
										if v {
											f.lockedFields = append(f.lockedFields, l.field)
										} else {
											f.lockedFields = slices.DeleteFunc(slices.Clone(f.lockedFields), func(x libraryv1.MetadataField) bool { return x == l.field })
										}
									})
								}
							})
						}
						style.Text(ui.Text(style.T("metadata.locksFooter")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					})
				})
				if md.err != nil {
					style.Text(ui.Text(errorMessage(md.err)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)))
				}
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Justify(mygostyle.End)).Children(func() {
					secondaryButton("", style.T("action.cancel")).OnClick(func() {
						m.open = false
						a.dirty()
					})
					label := style.T("metadata.save")
					if md.busy {
						label = "…"
					}
					ui.PrimaryButton(label).Disabled(md.busy || strings.TrimSpace(f.text["name"]) == "" || bad != "").OnClick(func() {
						save()
						a.dirty()
					})
				})
			})
		})
	})
}

// identifyDialog builds the dialog searching the providers for what the
// item is, and identifying it as a result.
func (a *App) identifyDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	md := &m.metadata
	results := load(a, &md.results, key("identify", server, it.GetId(), md.query), func(ctx context.Context) ([]*libraryv1.RemoteSearchResult, error) {
		name, year, _ := strings.Cut(md.query, "\x00")
		b := libraryv1.SearchRemoteRequest_builder{ItemId: new(it.GetId()), Name: &name}
		if y, err := strconv.Atoi(year); err == nil && y > 0 {
			b.Year = new(int32(y))
		}
		res, err := a.metadataService(server).SearchRemote(ctx, b.Build())
		return res.GetResults(), err
	})
	search := func() {
		md.query = strings.TrimSpace(md.name) + "\x00" + strings.TrimSpace(md.year)
	}
	ui.Dialog(bindBool(&m.open), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(620), mygostyle.MaxHeight(680), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("metadata.identifyTitle", "name", it.GetName())), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				nameSig := bindString(&md.name)
				yearSig := bindString(&md.year)
				canSearch := func() bool { return strings.TrimSpace(nameSig.Get()) != "" }
				doSearch := func() {
					if canSearch() {
						search()
						a.dirty()
					}
				}
				ui.TextInput(nameSig).Placeholder(style.T("metadata.name")).OnSubmit(doSearch).Style(mygostyle.Grow(1)).Label(style.T("metadata.name"))
				ui.TextInput(yearSig).Placeholder(style.T("metadata.year")).OnSubmit(doSearch).Style(mygostyle.Width(120)).Label(style.T("metadata.year"))
				secondaryButton("", style.T("metadata.search")).Disabled(func() bool { return !canSearch() }).OnClick(doSearch)
			})
			ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinHeight(120)).Children(func() {
				ui.Column().Children(func() {
					note := func(s string, color mygostyle.Color) {
						style.Text(ui.Text(s), style.Type().Callout).Style(mygostyle.TextColor(color), mygostyle.Padding(12, 0))
					}
					switch {
					case results.loading:
						note(style.T("metadata.searching"), style.Color(colors.TextSecondary))
						return
					case results.err != nil:
						note(errorMessage(results.err), style.Color(colors.Danger))
						return
					case results.loaded && len(results.value) == 0:
						note(style.T("metadata.noResults"), style.Color(colors.TextSecondary))
						return
					}
					for i, r := range results.value {
						a.resultRow(i, r, md.busy, func() {
							ids, id := r.GetExternalIds(), it.GetId()
							md.busy, md.err = true, nil
							go func() {
								_, err := a.metadataService(server).IdentifyItem(a.ctx, libraryv1.IdentifyItemRequest_builder{ItemId: &id, ExternalIds: ids}.Build())
								a.opts.Update(func() { a.metadataDone(m, err, true) })
							}()
							a.dirty()
						})
					}
				})
			})
			if md.err != nil {
				style.Text(ui.Text(errorMessage(md.err)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(mygostyle.Justify(mygostyle.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					m.open = false
					a.dirty()
				})
			})
		})
	})
}

// resultRow builds a provider's search result with its poster, its IDs
// and its overview, and the button identifying the item as it.
func (a *App) resultRow(i int, r *libraryv1.RemoteSearchResult, busy bool, identify func()) {
	colors := style.Colors()
	ui.Row().Key(i).Style(mygostyle.Gap(12), mygostyle.Padding(12, 0), mygostyle.Align(mygostyle.Start), mygostyle.BorderColor(style.Color(colors.Border)), mygostyle.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Box().Style(mygostyle.Width(56), mygostyle.Height(84), mygostyle.NoShrink(true), mygostyle.Radius(6), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(colors.Fill))).Children(func() {
			if bitmap := a.opts.Images.Get(r.GetImageUrl(), 56, scale); bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
			}
		})
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
			name := r.GetName()
			if r.GetYear() > 0 {
				name += fmt.Sprintf(" (%d)", r.GetYear())
			}
			style.Text(ui.Text(name), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			facts := []string{r.GetProvider()}
			for _, k := range slices.Sorted(maps.Keys(r.GetExternalIds())) {
				facts = append(facts, k+" "+r.GetExternalIds()[k])
			}
			style.Text(ui.Text(strings.Join(facts, " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			if r.GetOverview() != "" {
				style.Text(ui.Text(r.GetOverview()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.MaxLines(2))
			}
		})
		secondaryButton("", style.T("metadata.identify")).Disabled(busy).OnClick(func() {
			identify()
		})
	})
}

// refreshDialog builds the dialog refreshing the item's metadata, filling
// what is missing or replacing all of it.
func (a *App) refreshDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	md := &m.metadata
	ui.Dialog(bindBool(&m.open), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(440), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("metadata.refreshTitle", "name", it.GetName())), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			switchRow(style.T("metadata.replace"), &md.replace, 400)
			footer := style.T("metadata.refreshFooter")
			if md.replace {
				footer = style.T("metadata.replaceFooter")
			}
			style.Text(ui.Text(footer), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			if md.err != nil {
				style.Text(ui.Text(errorMessage(md.err)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Justify(mygostyle.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					m.open = false
					a.dirty()
				})
				label := style.T("metadata.refresh")
				if md.busy {
					label = style.T("metadata.refreshing")
				}
				ui.PrimaryButton(label).Disabled(md.busy).OnClick(func() {
					id, replace := it.GetId(), md.replace
					md.busy, md.err = true, nil
					go func() {
						_, err := a.metadataService(server).RefreshItem(a.ctx, libraryv1.RefreshItemRequest_builder{Id: &id, ReplaceMetadata: &replace}.Build())
						a.opts.Update(func() { a.metadataDone(m, err, true) })
					}()
					a.dirty()
				})
			})
		})
	})
}

// imageKinds are the kinds of images chosen, with their labels' keys.
var imageKinds = []struct {
	kind  libraryv1.ImageKind
	label string
}{
	{libraryv1.ImageKind_IMAGE_KIND_PRIMARY, "metadata.primary"},
	{libraryv1.ImageKind_IMAGE_KIND_BACKDROP, "metadata.backdrop"},
	{libraryv1.ImageKind_IMAGE_KIND_LOGO, "metadata.logo"},
	{libraryv1.ImageKind_IMAGE_KIND_THUMB, "metadata.thumb"},
	{libraryv1.ImageKind_IMAGE_KIND_BANNER, "metadata.banner"},
	{libraryv1.ImageKind_IMAGE_KIND_ART, "metadata.art"},
	{libraryv1.ImageKind_IMAGE_KIND_DISC, "metadata.disc"},
}

// setImage sets the item's image of a kind from a URL or from data.
func (a *App) setImage(m *moreState, server, item string, kind libraryv1.ImageKind, url string, data []byte) {
	md := &m.metadata
	md.busy, md.err = true, nil
	go func() {
		b := libraryv1.SetItemImageRequest_builder{ItemId: &item, Kind: &kind}
		if data != nil {
			b.Data = data
		} else {
			b.Url = &url
		}
		_, err := a.metadataService(server).SetItemImage(a.ctx, b.Build())
		a.opts.Update(func() { a.metadataDone(m, err, false) })
	}()
}

// imagesDialog builds the dialog of the item's images of a kind: deleted,
// replaced from the providers' or by a file.
func (a *App) imagesDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	md := &m.metadata
	kind := imageKinds[md.imageKind].kind
	remote := load(a, &md.remote, key("images", server, it.GetId(), kind), func(ctx context.Context) ([]*libraryv1.RemoteImage, error) {
		res, err := a.metadataService(server).ListRemoteImages(ctx, libraryv1.ListRemoteImagesRequest_builder{ItemId: new(it.GetId()), Kind: &kind}.Build())
		return res.GetImages(), err
	})
	wide := kind != libraryv1.ImageKind_IMAGE_KIND_PRIMARY && kind != libraryv1.ImageKind_IMAGE_KIND_DISC
	width, height := float32(130), float32(195)
	if wide {
		width, height = 280, 158
	}
	var current []*libraryv1.Image
	for _, i := range it.GetImages() {
		if i.GetKind() == kind && i.GetUrl() != "" {
			current = append(current, i)
		}
	}
	upload := func() {
		go func() {
			path, err := a.opts.ChooseFile(style.T("metadata.imageKind"), []string{"jpg", "jpeg", "png", "webp", "gif"})
			var data []byte
			if err == nil && path != "" {
				data, err = os.ReadFile(path)
			}
			a.opts.Update(func() {
				switch {
				case err != nil:
					md.err = err
				case data != nil:
					a.setImage(m, server, it.GetId(), kind, "", data)
				}
			})
		}()
	}
	ui.Dialog(bindBool(&m.open), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(620), mygostyle.MaxHeight(720), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("metadata.imagesTitle", "name", it.GetName())), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				labels := make([]string, len(imageKinds))
				for i, k := range imageKinds {
					labels[i] = style.T(k.label)
				}
				chosen := labels[md.imageKind]
				selectOf(&chosen, labels, func(v string) {
					md.imageKind, md.deleting = slices.Index(labels, v), ""
				}).Label(style.T("metadata.imageKind"))
				if a.opts.ChooseFile != nil {
					secondaryButton("", style.T("metadata.uploadImage")).Disabled(md.busy).OnClick(func() {
						upload()
						a.dirty()
					})
				}
				if md.busy {
					style.Text(ui.Text("…"), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				}
			})
			if md.err != nil {
				style.Text(ui.Text(errorMessage(md.err)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)))
			}
			heading := func(s string) {
				style.Text(ui.Text(s), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			}
			secondary := func(s string, color mygostyle.Color) {
				style.Text(ui.Text(s), style.Type().Callout).Style(mygostyle.TextColor(color))
			}
			ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
				ui.Column().Style(mygostyle.Gap(16), mygostyle.Padding(0, 4, 4, 0)).Children(func() {
					ui.Column().Style(mygostyle.Gap(8)).Children(func() {
						heading(style.T("metadata.current"))
						if len(current) == 0 {
							secondary(style.T("metadata.noImage"), style.Color(colors.TextSecondary))
						}
						ui.Row().Style(mygostyle.Wrap(true), mygostyle.Gap(12)).Children(func() {
							for _, i := range current {
								a.currentImage(m, server, it.GetId(), i, width, height)
							}
						})
					})
					ui.Column().Style(mygostyle.Gap(8)).Children(func() {
						heading(style.T("metadata.fromProviders"))
						switch {
						case remote.loading:
							secondary(style.T("metadata.searching"), style.Color(colors.TextSecondary))
							return
						case remote.err != nil:
							secondary(errorMessage(remote.err), style.Color(colors.Danger))
							return
						case remote.loaded && len(remote.value) == 0:
							secondary(style.T("metadata.noRemoteImages"), style.Color(colors.TextSecondary))
							return
						}
						ui.Row().Style(mygostyle.Wrap(true), mygostyle.Gap(12)).Children(func() {
							for _, r := range remote.value {
								hovered := ui.NewSignal(false)
								b := ui.ButtonBase().Key(r.GetUrl()).Style(mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(width), mygostyle.Gap(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(r.GetProvider()).Disabled(md.busy)
								b.OnHover(hovered.Set)
								b.Children(func() {
									art := ui.Box().Style(
										mygostyle.Width(width), mygostyle.Height(height), mygostyle.Radius(6),
										mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(colors.Fill)),
										mygostyle.BorderColor(style.Color(colors.Accent)),
										mygostyle.Dynamic(func() mygostyle.Attr {
											if hovered.Get() || a.tvFocus(b, false) {
												return mygostyle.BorderWidth(2)
											}
											return mygostyle.BorderWidth(0)
										}),
									)
									art.Children(func() {
										if bitmap := a.opts.Images.Get(r.GetUrl(), width, scale); bitmap != nil {
											ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
										}
									})
									var facts []string
									for _, f := range []string{r.GetProvider(), dimensions(r.GetWidth(), r.GetHeight()), r.GetLanguage()} {
										if f != "" {
											facts = append(facts, f)
										}
									}
									style.Text(ui.Text(strings.Join(facts, " · ")), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
								})
								b.OnClick(func() {
									a.setImage(m, server, it.GetId(), kind, r.GetUrl(), nil)
									a.dirty()
								})
							}
						})
					})
				})
			})
			ui.Row().Style(mygostyle.Justify(mygostyle.End)).Children(func() {
				ui.PrimaryButton(style.T("keys.done")).OnClick(func() {
					m.open = false
					a.dirty()
				})
			})
		})
	})
}

// dimensions returns an image's size as "1920×1080", empty when unknown.
func dimensions(w, h int32) string {
	if w == 0 || h == 0 {
		return ""
	}
	return fmt.Sprintf("%d×%d", w, h)
}

// currentImage builds one of the item's images, deleted after asking.
func (a *App) currentImage(m *moreState, server, item string, i *libraryv1.Image, width, height float32) {
	colors := style.Colors()
	md := &m.metadata
	link := func(label string, color mygostyle.Color, onClick func()) {
		b := ui.ButtonBase().Key(label).Label(label).Style(mygostyle.Cursor(mygostyle.CursorPointer))
		b.Children(func() {
			style.Text(ui.Text(label), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(color))
		})
		b.OnClick(func() {
			onClick()
			a.dirty()
		})
	}
	ui.Column().Key(i.GetId()).Style(mygostyle.Width(width), mygostyle.Gap(4)).Children(func() {
		ui.Box().Style(mygostyle.Width(width), mygostyle.Height(height), mygostyle.Radius(6), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(colors.Fill))).Children(func() {
			if bitmap := a.opts.Images.Get(a.serverURLOf(server, i.GetUrl()), width, scale); bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
			}
		})
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
			style.Text(ui.Text(dimensions(i.GetWidth(), i.GetHeight())), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			if md.deleting != i.GetUrl() {
				link(style.T("metadata.deleteImage"), style.Color(colors.Danger), func() {
					md.deleting = i.GetUrl()
				})
				return
			}
			ui.Row().Style(mygostyle.Gap(12)).Children(func() {
				link(style.T("action.cancel"), style.Color(colors.TextPrimary), func() {
					md.deleting = ""
				})
				link(style.T("metadata.confirmDelete"), style.Color(colors.Danger), func() {
					if md.busy {
						return
					}
					id := i.GetId()
					md.busy, md.err, md.deleting = true, nil, ""
					go func() {
						_, err := a.metadataService(server).DeleteItemImage(a.ctx, libraryv1.DeleteItemImageRequest_builder{ItemId: &item, ImageId: &id}.Build())
						a.opts.Update(func() { a.metadataDone(m, err, false) })
					}()
				})
			})
		})
	})
}

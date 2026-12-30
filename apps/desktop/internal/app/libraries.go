package app

import (
	"context"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/types/known/durationpb"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	storagev1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/storage/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/storage/v1/storagev1connect"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// librariesState is the state of the settings' Libraries: the library
// edited and the folders browsed for it.
type librariesState struct {
	form    libraryForm
	dirs    map[string]*task[*systemv1.ListDirectoryResponse]
	folders map[string]*task[[]string]
	status  task[*storagev1.GetStatusResponse]
	remotes task[[]*storagev1.Remote]
	busy    string // the change being made
}

// libraryDraft is a library as edited: the fields of LibrarySpec the
// page shows.
type libraryDraft struct {
	name                                                 string
	kind                                                 libraryv1.LibraryKind
	paths                                                []string
	classes                                              map[string]libraryv1.StorageClass
	scan                                                 time.Duration
	language, country                                    string
	saveLocal, autoCollections, trickplay, chapterImages bool
	loudness, lyrics, missing, unaired, specials         bool
	graceDays                                            float64
}

// libraryForm is the page of a library: the draft of it as loaded and as
// edited, and the folder picker's place.
type libraryForm struct {
	id           string // the library's, or "new"
	draft, saved libraryDraft
	picking      bool
	path, typed  string
	err          error
	notice       string
	confirming   bool
}

// libraryKindOrder is the order the kinds are offered in.
var libraryKindOrder = []libraryv1.LibraryKind{
	libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, libraryv1.LibraryKind_LIBRARY_KIND_SHOWS, libraryv1.LibraryKind_LIBRARY_KIND_MUSIC,
	libraryv1.LibraryKind_LIBRARY_KIND_MUSIC_VIDEOS, libraryv1.LibraryKind_LIBRARY_KIND_HOME_VIDEOS, libraryv1.LibraryKind_LIBRARY_KIND_BOOKS,
	libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS, libraryv1.LibraryKind_LIBRARY_KIND_MIXED,
}

// libraryKindOf returns how a kind shows, mixed content's for a kind not
// offered.
func libraryKindOf(k libraryv1.LibraryKind) struct {
	title, icon string
	color       mygostyle.Color
} {
	if x, ok := libraryKinds[k]; ok {
		return x
	}
	return libraryKinds[libraryv1.LibraryKind_LIBRARY_KIND_MIXED]
}

// kindsOf tells the kinds a library's options apply to.
func kindsOf(kinds ...libraryv1.LibraryKind) func(libraryv1.LibraryKind) bool {
	return func(k libraryv1.LibraryKind) bool { return slices.Contains(kinds, k) }
}

var (
	videoKinds = kindsOf(libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, libraryv1.LibraryKind_LIBRARY_KIND_SHOWS,
		libraryv1.LibraryKind_LIBRARY_KIND_MUSIC_VIDEOS, libraryv1.LibraryKind_LIBRARY_KIND_HOME_VIDEOS, libraryv1.LibraryKind_LIBRARY_KIND_MIXED)
	musicKinds = kindsOf(libraryv1.LibraryKind_LIBRARY_KIND_MUSIC, libraryv1.LibraryKind_LIBRARY_KIND_MUSIC_VIDEOS,
		libraryv1.LibraryKind_LIBRARY_KIND_MIXED)
	movieKinds = kindsOf(libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, libraryv1.LibraryKind_LIBRARY_KIND_MIXED)
	showKinds  = kindsOf(libraryv1.LibraryKind_LIBRARY_KIND_SHOWS, libraryv1.LibraryKind_LIBRARY_KIND_MIXED)
)

// scanIntervals are the intervals of automatic scans offered; 0 for none.
var scanIntervals = []time.Duration{0, time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

func scanIntervalTitle(d time.Duration) string {
	switch d {
	case 0:
		return style.T("libraries.scanNever")
	case time.Hour:
		return style.T("libraries.scanHourly")
	case 24 * time.Hour:
		return style.T("libraries.scanDaily")
	case 7 * 24 * time.Hour:
		return style.T("libraries.scanWeekly")
	}
	return style.T("libraries.scanEveryHours", "hours", int(d.Hours()))
}

// storageClasses are the storage classes a folder is given, by title.
var storageClasses = []struct {
	class libraryv1.StorageClass
	title string
}{
	{libraryv1.StorageClass_STORAGE_CLASS_LOCAL, "libraries.storageLocal"},
	{libraryv1.StorageClass_STORAGE_CLASS_NETWORK, "libraries.storageNetwork"},
	{libraryv1.StorageClass_STORAGE_CLASS_CLOUD, "libraries.storageCloud"},
}

func (a *App) storageService(id string) storagev1connect.StorageServiceClient {
	return storagev1connect.NewStorageServiceClient(a.connectClient(id))
}

func librariesPath(library string) string {
	if library == "" {
		return "/settings/libraries"
	}
	return "/settings/libraries?library=" + url.QueryEscape(library)
}

func libraryDraftOf(l *libraryv1.Library) libraryDraft {
	if l == nil {
		return libraryDraft{kind: libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, paths: []string{}, classes: map[string]libraryv1.StorageClass{}, scan: 12 * time.Hour}
	}
	v := l.GetVirtualEpisodes()
	d := libraryDraft{
		name: l.GetName(), kind: l.GetKind(), paths: append([]string{}, l.GetPaths()...), classes: map[string]libraryv1.StorageClass{},
		language: l.GetPreferredLanguage(), country: l.GetMetadataCountry(),
		saveLocal: l.GetSaveLocalMetadata(), autoCollections: l.GetAutoCollections(), trickplay: l.GetExtractTrickplay(),
		chapterImages: l.GetExtractChapterImages(), loudness: l.GetAnalyzeLoudness(), lyrics: l.GetDownloadLyrics(),
		missing: v.GetMissing(), unaired: v.GetUnaired(), specials: v.GetSpecials(), graceDays: float64(v.GetGraceDays()),
	}
	maps.Copy(d.classes, l.GetStorageClasses())
	if l.HasScanInterval() {
		d.scan = l.GetScanInterval().AsDuration()
	}
	return d
}

// spec returns the spec of a draft, keeping what the page does not show
// of the library l.
func (d libraryDraft) spec(l *libraryv1.Library) *libraryv1.LibrarySpec {
	classes := map[string]libraryv1.StorageClass{}
	for p, class := range d.classes {
		if slices.Contains(d.paths, p) && class != libraryv1.StorageClass_STORAGE_CLASS_UNSPECIFIED {
			classes[p] = class
		}
	}
	b := libraryv1.LibrarySpec_builder{
		Name: new(strings.TrimSpace(d.name)), Kind: new(d.kind), Paths: d.paths,
		PreferredLanguage: new(d.language), MetadataCountry: new(d.country),
		SaveLocalMetadata: new(d.saveLocal), AutoCollections: new(d.autoCollections),
		ExtractTrickplay: new(d.trickplay), ExtractChapterImages: new(d.chapterImages),
		AnalyzeLoudness: new(d.loudness), DownloadLyrics: new(d.lyrics),
		ProviderOrder: l.GetProviderOrder(), Hubs: l.GetHubs(), StorageClasses: classes,
		VirtualEpisodes: libraryv1.VirtualEpisodes_builder{
			Missing: new(d.missing), Unaired: new(d.unaired), Specials: new(d.specials), GraceDays: new(int32(d.graceDays)),
		}.Build(),
	}
	if d.scan > 0 {
		b.ScanInterval = durationpb.New(d.scan)
	}
	return b.Build()
}

func (a *App) librariesSection(r *ui.Route) {
	if id := r.Query("library"); id != "" {
		a.libraryPage(id)
		return
	}
	a.libraryList()
}

func (a *App) libraryList() {
	st := &a.settingsState.admin
	sectionHeader(style.T("settings.libraries"), style.T("libraries.message"))
	t := a.adminLibraries()
	if taskStatus(t, func() { st.libs.key = "" }, nil) {
		return
	}
	var libs []*libraryv1.Library
	for _, l := range t.value {
		if accessible(l) {
			libs = append(libs, l)
		}
	}
	slices.SortFunc(libs, func(x, y *libraryv1.Library) int {
		return strings.Compare(strings.ToLower(x.GetName()), strings.ToLower(y.GetName()))
	})
	colors := style.Colors()
	group("libraries", "", "", func(g *settingsGroup) {
		if len(libs) == 0 {
			g.note(style.T("libraries.none"), false)
		}
		for _, l := range libs {
			k := libraryKindOf(l.GetKind())
			detail := style.T(k.title) + " · " + style.T("libraries.folderCount", "count", len(l.GetPaths()))
			id := l.GetId()
			progress := a.scans[a.chosenServer().GetId()][id]
			switch n, ok := st.notices[id]; {
			case progress != nil:
				detail = scanDetail(progress)
			case st.scanned[id]:
				detail = style.T("libraries.scanDone")
			case ok:
				detail = n
			}
			g.divider()
			ui.Row().Key(id).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				hovered := ui.NewSignal(false)
				b := ui.ButtonBase().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start)).Label(l.GetName())
				b.OnHover(hovered.Set)
				b.Children(func() {
					sectionTile(k.icon, k.color)
					ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
						style.Text(ui.Text(l.GetName()), style.Type().Body).Style(
							mygostyle.TextColor(style.Color(colors.TextPrimary)),
							hoverStyle(hovered, mygostyle.Underline(true)),
						)
						style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
						if progress != nil {
							ui.Box().Style(mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Margin(4, 0, 0, 0), mygostyle.Background(style.Color(colors.Fill))).Role(ui.RoleProgress).Children(func() {
								ui.Box().Style(mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Width(mygostyle.Percent(float32(min(max(progress.GetFraction(), 0), 1)*100))), mygostyle.Background(style.Color(colors.Accent)))
							})
						}
					})
				})
				b.OnClick(func() {
					a.router.Push(librariesPath(id))
					a.dirty()
				})
				a.scanButton(id, func(notice string, err error) { a.notice(id, notice, err) })
			})
		}
		g.addRow(style.T("libraries.add"), func() {
			a.router.Push(librariesPath("new"))
		})
	})
}

// scanButton builds the button scanning a library; done takes the
// notice of the scan, or its error.
func (a *App) scanButton(id string, done func(notice string, err error)) {
	st := &a.settingsState.admin
	server := a.chosenServer().GetId()
	label := style.T("libraries.scan")
	if st.running == id {
		label = "…"
	}
	smallButton(label, st.running != "", func() {
		delete(st.scanned, id)
		a.startAction(id, func(ctx context.Context) (string, error) {
			res, err := a.libraryService(server).ScanLibrary(ctx, libraryv1.ScanLibraryRequest_builder{Id: &id}.Build())
			if res.GetEnqueued() {
				return "libraries.scanQueued", err
			}
			return "libraries.scanPending", err
		}, done)
	}).Key("scan-" + id)
}

// scanDetail tells what a library's scan does, and how far it has come.
func scanDetail(p *capiv1.ScanProgress) string {
	if p.GetReadingFolders() {
		return style.T("libraries.scanFolders", "done", p.GetFoldersDone(), "total", p.GetFoldersTotal())
	}
	return style.T("libraries.scanItems", "done", p.GetItemsDone(), "total", p.GetItemsTotal())
}

// listedScans takes the scans of a server's libraries as listed, which
// the server's events then carry on.
func (a *App) listedScans(server string, libs []*libraryv1.Library) {
	scans := map[string]*capiv1.ScanProgress{}
	for _, l := range libs {
		if !l.HasScanProgress() {
			continue
		}
		p := l.GetScanProgress()
		scans[l.GetId()] = capiv1.ScanProgress_builder{
			ReadingFolders: p.GetPhase() == libraryv1.ScanPhase_SCAN_PHASE_FOLDERS,
			FoldersDone:    p.GetFoldersDone(),
			FoldersTotal:   p.GetFoldersTotal(),
			ItemsDone:      p.GetItemsDone(),
			ItemsTotal:     p.GetItemsTotal(),
			Fraction:       p.GetFraction(),
		}.Build()
	}
	if a.scans == nil {
		a.scans = map[string]map[string]*capiv1.ScanProgress{}
	}
	a.scans[server] = scans
}

// scanChanged takes how far a library's scan has come, or that it ended.
func (a *App) scanChanged(server string, e *capiv1.ScanProgressChanged) {
	if a.scans == nil {
		a.scans = map[string]map[string]*capiv1.ScanProgress{}
	}
	if a.scans[server] == nil {
		a.scans[server] = map[string]*capiv1.ScanProgress{}
	}
	st := &a.settingsState.admin
	if e.HasProgress() {
		a.scans[server][e.GetLibraryId()] = e.GetProgress()
		return
	}
	delete(a.scans[server], e.GetLibraryId())
	if st.scanned == nil {
		st.scanned = map[string]bool{}
	}
	st.scanned[e.GetLibraryId()] = true
}

// libraryPage builds a library's page, or that of a new one when id is
// "new".
func (a *App) libraryPage(id string) {
	st := &a.settingsState.admin
	a.backTo(style.T("settings.libraries"), librariesPath(""))
	t := a.adminLibraries()
	if taskStatus(t, func() { st.libs.key = "" }, nil) {
		return
	}
	var library *libraryv1.Library
	if id != "new" {
		i := slices.IndexFunc(t.value, func(l *libraryv1.Library) bool { return l.GetId() == id })
		if i < 0 {
			secondaryText(style.T("libraries.notFound"))
			return
		}
		library = t.value[i]
	}
	a.libraryForm(id, library)
}

// trailingSlashes are the slashes ending a path, but its first.
var trailingSlashes = regexp.MustCompile(`(.)/+$`)

func (a *App) libraryForm(id string, library *libraryv1.Library) {
	ls := &a.settingsState.admin.libraries
	f := &ls.form
	if f.id != id {
		*f = libraryForm{id: id, draft: libraryDraftOf(library), saved: libraryDraftOf(library), picking: library == nil}
	}
	d := &f.draft
	server := a.chosenServer().GetId()
	colors := style.Colors()
	k := libraryKindOf(d.kind)
	title := style.T("libraries.add")
	if library != nil {
		title = library.GetName()
	}
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Box().Style(mygostyle.Width(40), mygostyle.Height(40), mygostyle.NoShrink(true), mygostyle.Radius(10), mygostyle.Background(k.color), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
			ui.Icon(style.Icon(k.icon, true)).Style(mygostyle.Width(24), mygostyle.Height(24), mygostyle.TextColor(mygostyle.RGB(0xFF, 0xFF, 0xFF)))
		})
		style.Text(ui.Text(title), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
	})
	group("library", "", "", func(g *settingsGroup) {
		g.row(style.T("libraries.name"), "", nil, func() {
			ui.TextInput(bindStringDirty(&d.name)).Style(mygostyle.Width(288)).Label(style.T("libraries.name"))
		})
		g.row(style.T("libraries.kind"), "", nil, func() {
			labels := make([]string, len(libraryKindOrder))
			for i, x := range libraryKindOrder {
				labels[i] = style.T(libraryKinds[x].title)
			}
			i := max(slices.Index(libraryKindOrder, d.kind), 0)
			choose(style.T("libraries.kind"), &i, labels, func(i int) {
				d.kind = libraryKindOrder[i]
			})
		})
	})
	a.foldersGroup(server, library)
	group("metadata", style.T("libraries.metadata"), "", func(g *settingsGroup) {
		g.row(style.T("libraries.language"), "", nil, func() {
			codes, labels := a.languageChoices(server, style.T("libraries.serverDefault"), d.language)
			i := slices.Index(codes, d.language)
			choose(style.T("libraries.language"), &i, labels, func(i int) {
				d.language = codes[i]
			})
		})
		g.row(style.T("libraries.country"), "", nil, func() {
			codes, labels := a.countryChoices(server, style.T("libraries.serverDefault"), d.country)
			i := slices.Index(codes, d.country)
			choose(style.T("libraries.country"), &i, labels, func(i int) {
				d.country = codes[i]
			})
		})
		g.switchRow(style.T("libraries.saveLocalMetadata"), style.T("libraries.saveLocalMetadataDetail"), &d.saveLocal)
		if movieKinds(d.kind) {
			g.switchRow(style.T("libraries.autoCollections"), style.T("libraries.autoCollectionsDetail"), &d.autoCollections)
		}
		if musicKinds(d.kind) {
			g.switchRow(style.T("libraries.downloadLyrics"), "", &d.lyrics)
		}
	})
	group("scanning", style.T("libraries.scanning"), "", func(g *settingsGroup) {
		g.row(style.T("libraries.scanInterval"), "", nil, func() {
			values := slices.Clone(scanIntervals)
			if !slices.Contains(values, d.scan) {
				values = append(values, d.scan)
			}
			labels := make([]string, len(values))
			for i, v := range values {
				labels[i] = scanIntervalTitle(v)
			}
			i := slices.Index(values, d.scan)
			choose(style.T("libraries.scanInterval"), &i, labels, func(i int) {
				d.scan = values[i]
			})
		})
		if videoKinds(d.kind) {
			g.switchRow(style.T("libraries.trickplay"), style.T("libraries.trickplayDetail"), &d.trickplay)
			g.switchRow(style.T("libraries.chapterImages"), "", &d.chapterImages)
		}
		if musicKinds(d.kind) {
			g.switchRow(style.T("libraries.loudness"), style.T("libraries.loudnessDetail"), &d.loudness)
		}
	})
	if showKinds(d.kind) {
		group("missing", style.T("libraries.missingEpisodes"), style.T("libraries.missingEpisodesFooter"), func(g *settingsGroup) {
			g.switchRow(style.T("libraries.missingAired"), "", &d.missing)
			g.switchRow(style.T("libraries.missingUnaired"), "", &d.unaired)
			g.switchRow(style.T("libraries.missingSpecials"), "", &d.specials)
			if !d.missing {
				g.row(style.T("libraries.graceDays"), style.T("libraries.graceDaysDetail"), nil, func() {
					ui.NumberInput(bindFloat(&d.graceDays), 0, 3650, 1).Label(style.T("libraries.graceDays"))
				})
			}
		})
	}
	changed := !reflect.DeepEqual(*d, f.saved)
	a.guardUnsaved(changed, func() { f.id = "" })
	valid := strings.TrimSpace(d.name) != "" && len(d.paths) > 0
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("action.save")
		if library == nil {
			label = style.T("libraries.create")
		}
		if ls.busy == "save" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!changed || !valid || ls.busy != "").OnClick(func() {
			a.saveLibrary(library)
			a.dirty()
		})
		if library != nil {
			a.scanButton(library.GetId(), func(notice string, err error) {
				f.err = err
				if err == nil {
					f.notice = notice
				}
			})
		}
		if f.notice != "" && !changed {
			secondaryText(style.T(f.notice))
		}
		if f.err != nil {
			dangerText(errorMessage(f.err))
		}
	})
	if library == nil {
		return
	}
	ui.Row().Children(func() {
		dangerButton(style.T("action.delete"), ls.busy != "", func() {
			f.confirming = true
		})
	})
	title = style.T("libraries.deleteTitle", "name", library.GetName())
	ui.AlertDialog(bindBool(&f.confirming), title, style.T("libraries.deleteMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("action.delete"), OnClick: func() {
			id := library.GetId()
			a.libraryAction("delete", func(ctx context.Context) error {
				_, err := a.libraryService(server).DeleteLibrary(ctx, libraryv1.DeleteLibraryRequest_builder{Id: &id}.Build())
				return err
			}, func(err error) {
				f.err = err
				if err == nil {
					a.replace(librariesPath(""))
				}
			})
			a.dirty()
		}},
	)
}

// saveLibrary adds the library drafted, or saves the changes of library.
func (a *App) saveLibrary(library *libraryv1.Library) {
	f := &a.settingsState.admin.libraries.form
	server := a.chosenServer().GetId()
	draft := f.draft
	spec := draft.spec(library)
	f.err = nil
	if library == nil {
		var created string
		a.libraryAction("save", func(ctx context.Context) error {
			res, err := a.libraryService(server).CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{Spec: spec}.Build())
			created = res.GetLibrary().GetId()
			return err
		}, func(err error) {
			f.err = err
			if err == nil {
				f.id = created
				f.saved = draft
				a.replace(librariesPath(created))
			}
		})
		return
	}
	id := library.GetId()
	a.libraryAction("save", func(ctx context.Context) error {
		_, err := a.libraryService(server).UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{Id: &id, Spec: spec}.Build())
		return err
	}, func(err error) {
		f.err = err
		if err == nil {
			f.saved, f.notice = draft, "libraries.saved"
		}
	})
}

// libraryAction runs a change of the libraries in the background, keyed
// what; done takes its error on the main thread.
func (a *App) libraryAction(what string, fn func(ctx context.Context) error, done func(err error)) {
	ls := &a.settingsState.admin.libraries
	ls.busy = what
	go func() {
		err := fn(a.ctx)
		a.opts.Update(func() {
			ls.busy = ""
			if err == nil {
				a.settingsState.admin.reload++
			}
			done(err)
		})
	}()
}

// foldersGroup builds a library's folders, with their storage classes,
// and adding folders typed or chosen from the server's.
func (a *App) foldersGroup(server string, library *libraryv1.Library) {
	f := &a.settingsState.admin.libraries.form
	d := &f.draft
	colors := style.Colors()
	addPath := func(p string) {
		p = trailingSlashes.ReplaceAllString(strings.TrimSpace(p), "$1")
		if p != "" && !slices.Contains(d.paths, p) {
			d.paths = append(slices.Clone(d.paths), p)
		}
	}
	group("folders", style.T("libraries.folders"), style.T("libraries.foldersFooter"), func(g *settingsGroup) {
		for _, p := range d.paths {
			g.divider()
			ui.Row().Key(p).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(p), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.MinWidth(0)).Selectable()
				auto := style.T("libraries.storageAuto")
				for _, s := range storageClasses {
					if s.class == library.GetEffectiveStorageClasses()[p] {
						auto = style.T("libraries.storageAutoIs", "storage", style.T(s.title))
					}
				}
				labels := []string{auto}
				values := []libraryv1.StorageClass{libraryv1.StorageClass_STORAGE_CLASS_UNSPECIFIED}
				for _, s := range storageClasses {
					labels, values = append(labels, style.T(s.title)), append(values, s.class)
				}
				i := max(slices.Index(values, d.classes[p]), 0)
				choose(style.T("libraries.storageClass"), &i, labels, func(i int) {
					classes := maps.Clone(d.classes)
					classes[p] = values[i]
					d.classes = classes
				})
				iconButton("close", style.T("libraries.removeFolder")).Style(mygostyle.Width(32), mygostyle.Height(32)).OnClick(func() {
					d.paths = slices.DeleteFunc(slices.Clone(d.paths), func(x string) bool { return x == p })
					a.dirty()
				})
			})
		}
		g.divider()
		ui.Row().Key("add").Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			submitPath := func() {
				if strings.TrimSpace(f.typed) != "" {
					addPath(f.typed)
					f.typed = ""
					a.dirty()
				}
			}
			ui.TextInput(bindStringDirty(&f.typed)).Placeholder(style.T("libraries.folderPath")).OnSubmit(submitPath).Style(mygostyle.Grow(1), mygostyle.MinWidth(224)).Label(style.T("libraries.folderPath"))
			smallButton(style.T("libraries.addFolder"), strings.TrimSpace(f.typed) == "", submitPath)
			browseAttrs := []mygostyle.Attr{
				mygostyle.Height(28), mygostyle.Padding(0, 10), mygostyle.Radius(8), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center),
				mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
			}
			if f.picking {
				browseAttrs = append(browseAttrs, mygostyle.Background(style.Color(colors.Fill)))
			}
			b := ui.ButtonBase().Style(browseAttrs...).Label(style.T("libraries.browse"))
			b.Children(func() {
				ui.Icon(style.Icon("folder", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.AccentText)))
				style.Text(ui.Text(style.T("libraries.browse")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.AccentText)))
			})
			b.OnClick(func() {
				f.picking = !f.picking
				a.dirty()
			})
		})
		if f.picking {
			g.divider()
			a.folderPicker(server, d.paths, style.T("libraries.chooseFolder"), &f.path, addPath)
		}
	})
}

// folderPicker builds the folders of the server's file system and of its
// rclone remotes, to walk from *at and choose from with label.
func (a *App) folderPicker(server string, chosen []string, label string, at *string, choose func(path string)) {
	ls := &a.settingsState.admin.libraries
	colors := style.Colors()
	path := *at
	type folder struct{ path, name string }
	var (
		folders []folder
		here    = path
		parent  string
		loaded  bool
		err     error
	)
	if strings.HasPrefix(path, "remote:") {
		t := load(a, taskIn(&ls.folders, path), key("folders", server, path, a.generation), func(ctx context.Context) ([]string, error) {
			res, err := a.storageService(server).ListFolders(ctx, storagev1.ListFoldersRequest_builder{Path: &path}.Build())
			return res.GetFolders(), err
		})
		loaded, err = t.loaded, t.err
		for _, p := range t.value {
			sep := ":"
			if strings.Contains(p, "/") {
				sep = "/"
			}
			folders = append(folders, folder{p, p[strings.LastIndex(p, sep)+1:]})
		}
		switch {
		case regexp.MustCompile(`^remote:[^:]*:$`).MatchString(path):
			parent = ""
		case strings.Contains(path, "/"):
			parent = path[:strings.LastIndex(path, "/")]
		default:
			parent = path[:strings.Index(path[7:], ":")+8]
		}
	} else {
		t := load(a, taskIn(&ls.dirs, path), key("dir", server, path, a.generation), func(ctx context.Context) (*systemv1.ListDirectoryResponse, error) {
			return a.systemService(server).ListDirectory(ctx, systemv1.ListDirectoryRequest_builder{Path: &path}.Build())
		})
		loaded, err = t.loaded, t.err
		for _, e := range t.value.GetEntries() {
			if e.GetIsDir() {
				folders = append(folders, folder{e.GetPath(), e.GetName()})
			}
		}
		if t.value != nil {
			here, parent = t.value.GetPath(), t.value.GetParent()
		}
		if path == "" {
			status := load(a, &ls.status, key("storage", server, a.generation), func(ctx context.Context) (*storagev1.GetStatusResponse, error) {
				return a.storageService(server).GetStatus(ctx, &storagev1.GetStatusRequest{})
			})
			if status.value.GetAvailable() {
				remotes := load(a, &ls.remotes, key("remotes", server, a.generation), func(ctx context.Context) ([]*storagev1.Remote, error) {
					res, err := a.storageService(server).ListRemotes(ctx, &storagev1.ListRemotesRequest{})
					return res.GetRemotes(), err
				})
				for _, r := range remotes.value {
					p := "remote:" + r.GetName() + ":"
					folders = append(folders, folder{p, p})
				}
			}
		}
	}
	ui.Column().Key("picker").Style(mygostyle.Background(style.Color(colors.Background))).Children(func() {
		ui.Row().Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(cmpOr(here, style.T("libraries.roots"))), style.Type().Callout).
				Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Grow(1), mygostyle.MinWidth(0)).Selectable()
			smallButton(label, here == "" || slices.Contains(chosen, here), func() {
				choose(here)
			})
		})
		ui.Box().Style(mygostyle.Height(1), mygostyle.Width(mygostyle.Fill), mygostyle.Background(style.Color(colors.Border)))
		ui.ScrollView().Key(path).Style(mygostyle.MaxHeight(320)).Children(func() {
			ui.Column().Children(func() {
				row := func(key, label, icon, to string) {
					b := ui.ButtonBase().Key(key).Style(
						mygostyle.MinHeight(44), mygostyle.Padding(0, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start),
						mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
					).Label(label)
					b.Children(func() {
						ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.NoShrink(true), mygostyle.TextColor(style.Color(colors.TextSecondary)))
						style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.MaxLines(1), mygostyle.Grow(1), mygostyle.MinWidth(0))
					})
					b.OnClick(func() {
						*at = to
						a.dirty()
					})
				}
				if here != "" {
					row("..", style.T("libraries.parentFolder"), "back", parent)
				}
				for _, x := range folders {
					row(x.path, x.name, "folder", x.path)
				}
				switch {
				case err != nil:
					style.Text(ui.Text(errorMessage(err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger)), mygostyle.Padding(12, 16))
				case loaded && len(folders) == 0:
					style.Text(ui.Text(style.T("libraries.noFolders")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(12, 16))
				}
			})
		})
	})
}

// languageChoices returns the server's metadata languages' codes and
// names, after an empty code named none and with current kept.
func (a *App) languageChoices(server, none, current string) (codes, labels []string) {
	codes, labels = []string{""}, []string{none}
	for _, l := range a.languages(server) {
		if l.GetCode() != "" && !slices.Contains(codes, l.GetCode()) {
			codes, labels = append(codes, l.GetCode()), append(labels, cmpOr(languageName(l.GetCode()), l.GetName()))
		}
	}
	if !slices.Contains(codes, current) {
		codes, labels = append(codes, current), append(labels, languageName(current))
	}
	return codes, labels
}

// countryChoices returns the server's metadata countries' codes and
// names, after an empty code named none and with current kept.
func (a *App) countryChoices(server, none, current string) (codes, labels []string) {
	codes, labels = []string{""}, []string{none}
	for _, x := range a.countries(server) {
		if x.GetCode() != "" && !slices.Contains(codes, x.GetCode()) {
			codes, labels = append(codes, x.GetCode()), append(labels, regionName(x.GetCode()))
		}
	}
	if !slices.Contains(codes, current) {
		codes, labels = append(codes, current), append(labels, regionName(current))
	}
	return codes, labels
}

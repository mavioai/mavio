package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// downloadsState is the state of the settings' Downloads: the tab shown,
// its lists, the dialog removing a download and the sheet importing one,
// and the files of manual imports.
type downloadsState struct {
	tab       int // the index of the tabs: queue, history, blocklist, import
	finished  bool
	queue     task[*acquisitionv1.ListQueueResponse]
	history   task[*acquisitionv1.ListHistoryResponse]
	blocklist task[*acquisitionv1.ListBlocklistResponse]
	untracked task[*acquisitionv1.ListUntrackedDownloadsResponse]
	limits    [3]int // how many of the queue, history and blocklist to list
	event     int    // the index of historyTypes shown, 0 for all
	// The download removed or imported, and whether its dialog or sheet
	// shows.
	removing, importing    *acquisitionv1.QueueItem
	removeOpen, importOpen bool
	confirming             bool                                         // the alert marking st.confirm failed shows
	items                  map[string]*task[*libraryv1.GetItemResponse] // the items of events, by ID
	details                map[string]bool                              // the events whose data shows
	picking                bool                                         // the folder picker of a manual import shows
	at                     string                                       // the folder the picker shows
	removals               map[string]*removal
	files                  map[string]*task[*acquisitionv1.ListManualImportResponse] // by importTarget's key
	modes                  map[string]int                                            // the index of importModes, by importTarget's key
	imported               map[string]bool                                           // by importTarget's key and path
	busy                   string
	errs                   map[string]error // of what was done to a download, an event, an entry or a file
	confirm                string           // the grabbed event marking failed is confirmed for
	path                   string           // the folder typed
	folder                 string           // the folder scanned
}

// removal is how a download is removed from the queue.
type removal struct{ fromClient, blocklist, search bool }

// importTarget is a tracked download or a folder whose files are imported.
type importTarget struct{ id, folder string }

func (t importTarget) key() string { return t.id + "\x00" + t.folder }

var (
	historyTypes = []acquisitionv1.HistoryEventType{
		acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_GRABBED,
		acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_IMPORTED,
		acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_DOWNLOAD_FAILED,
		acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_FILE_DELETED,
		acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_FILE_RENAMED,
		acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_IGNORED,
	}
	importModes = []acquisitionv1.ImportMode{
		acquisitionv1.ImportMode_IMPORT_MODE_UNSPECIFIED,
		acquisitionv1.ImportMode_IMPORT_MODE_MOVE,
		acquisitionv1.ImportMode_IMPORT_MODE_COPY,
	}
)

// downloadsPage is how many more of a list a page shows.
const downloadsPage = 50

func downloadStateName(s acquisitionv1.DownloadState) string {
	switch s {
	case acquisitionv1.DownloadState_DOWNLOAD_STATE_DOWNLOADING:
		return style.T("downloads.downloading")
	case acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORT_BLOCKED:
		return style.T("downloads.importBlocked")
	case acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORT_PENDING:
		return style.T("downloads.importPending")
	case acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORTING:
		return style.T("downloads.importing")
	case acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORTED:
		return style.T("downloads.imported")
	case acquisitionv1.DownloadState_DOWNLOAD_STATE_FAILED_PENDING, acquisitionv1.DownloadState_DOWNLOAD_STATE_FAILED:
		return style.T("downloads.failed")
	case acquisitionv1.DownloadState_DOWNLOAD_STATE_IGNORED:
		return style.T("downloads.ignored")
	}
	return ""
}

func downloadStatusName(s acquisitionv1.DownloadStatus) string {
	switch s {
	case acquisitionv1.DownloadStatus_DOWNLOAD_STATUS_QUEUED:
		return style.T("downloads.queued")
	case acquisitionv1.DownloadStatus_DOWNLOAD_STATUS_PAUSED:
		return style.T("downloads.paused")
	case acquisitionv1.DownloadStatus_DOWNLOAD_STATUS_WARNING:
		return style.T("downloads.warning")
	}
	return ""
}

func historyName(t acquisitionv1.HistoryEventType) string {
	switch t {
	case acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_GRABBED:
		return style.T("downloads.grabbed")
	case acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_IMPORTED:
		return style.T("downloads.imported")
	case acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_DOWNLOAD_FAILED:
		return style.T("downloads.failed")
	case acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_FILE_DELETED:
		return style.T("downloads.fileDeleted")
	case acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_FILE_RENAMED:
		return style.T("downloads.fileRenamed")
	case acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_IGNORED:
		return style.T("downloads.ignored")
	}
	return ""
}

// sizeOf returns a size in bytes in gigabytes or megabytes, as the web
// UI's.
func sizeOf(b int64) string {
	n, unit := float64(b)/1e6, "MB"
	if b >= 1e9 {
		n, unit = float64(b)/1e9, "GB"
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", n), ".0") + " " + unit
}

func (a *App) downloadsSection() {
	st := &a.settingsState.admin.downloads
	sectionHeader(style.T("settings.downloads"), style.T("downloads.message"))
	segmented(&st.tab, style.T("downloads.queue"), style.T("downloads.history"), style.T("downloads.blocklist"), style.T("downloads.import")).
		Style(mygostyle.AlignSelf(mygostyle.Start)).Label(style.T("settings.downloads"))
	for i := range st.limits {
		if st.limits[i] == 0 {
			st.limits[i] = downloadsPage
		}
	}
	switch st.tab {
	case 0:
		a.downloadQueue()
	case 1:
		a.downloadHistory()
	case 2:
		a.downloadBlocklist()
	default:
		a.folderImport()
	}
}

// downloadAction runs a change of downloads in the background, keyed
// what, which shows busy until it ends and keeps its error under key;
// done runs on the main thread if it succeeded.
func (a *App) downloadAction(what, key string, fn func(ctx context.Context, d acquisitionv1connect.DownloadServiceClient) error, done func()) {
	st := &a.settingsState.admin.downloads
	if st.errs == nil {
		st.errs = map[string]error{}
	}
	st.busy = what
	delete(st.errs, key)
	d := a.downloadService(a.chosenServer().GetId())
	go func() {
		err := fn(a.ctx, d)
		a.opts.Update(func() {
			st.busy = ""
			if err != nil {
				st.errs[key] = err
				return
			}
			a.settingsState.admin.reload++
			if done != nil {
				done()
			}
		})
	}()
}

// itemLink builds an item's name opening its details, or the name alone
// without an item, of a type.
func (a *App) itemLink(id, name string, ts design.TypeStyle) {
	colors := style.Colors()
	if id == "" {
		style.Text(ui.Text(name), ts).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
		return
	}
	if name == "" {
		name = style.T("downloads.item")
	}
	server := a.chosenServer().GetId()
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Style(mygostyle.AlignSelf(mygostyle.Start)).Label(name).OnHover(hovered.Set)
	b.Children(func() {
		style.Text(ui.Text(name), ts).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), hoverStyle(hovered, mygostyle.Underline(true)))
	})
	b.OnClick(func() {
		a.router.Push("/item/" + server + "/" + id)
	})
}

// pill builds a state's rounded label, of the danger color when danger.
func pill(label string, danger bool) {
	colors := style.Colors()
	bg, fg := style.Color(colors.Fill), style.Color(colors.TextPrimary)
	if danger {
		bg, fg = style.Color(colors.Danger), mygostyle.RGB(0xFF, 0xFF, 0xFF)
	}
	ui.Box().Style(mygostyle.Padding(2, 8), mygostyle.Radius(999), mygostyle.Background(bg)).Children(func() {
		style.Text(ui.Text(label), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg))
	})
}

func footnote(text string, danger bool) {
	colors := style.Colors()
	color := colors.TextSecondary
	if danger {
		color = colors.Danger
	}
	style.Text(ui.Text(text), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(color))).Selectable()
}

func (a *App) downloadQueue() {
	st := &a.settingsState.admin.downloads
	finished, limit := st.finished, int32(st.limits[0])
	t := adminTask(a, &st.queue, "queue", func(ctx context.Context, s string) (*acquisitionv1.ListQueueResponse, error) {
		return a.downloadService(s).ListQueue(ctx, acquisitionv1.ListQueueRequest_builder{IncludeFinished: &finished, Limit: &limit}.Build())
	}, finished, limit)
	footer := ""
	if t.loaded && t.err == nil {
		if len(t.value.GetItems()) > 0 {
			footer = style.T("downloads.count", "count", t.value.GetTotal())
		}
	}
	group("queue", "", footer, func(g *settingsGroup) {
		g.switchRow(style.T("downloads.showFinished"), "", &st.finished, func(bool) {
			st.limits[0] = downloadsPage
		})
		items := t.value.GetItems()
		for _, i := range items {
			g.divider()
			ui.Column().Key(i.GetId()).Style(mygostyle.Padding(12, 16), mygostyle.Gap(6)).Children(func() { a.queueRow(i) })
		}
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(items) == 0:
			g.note(style.T("downloads.queueEmpty"), false)
		case int32(len(items)) < t.value.GetTotal():
			g.more(style.T("activity.showMore"), func() {
				st.limits[0] += downloadsPage
			})
		}
	})
	if r := st.removing; r != nil && st.removeOpen {
		a.removeDialog(r)
	}
	if i := st.importing; i != nil && st.importOpen {
		formSheet(&st.importOpen, nil, style.T("downloads.importTitle", "name", cmpOr(i.GetItemName(), i.GetTitle())), func() {
			a.importFiles(importTarget{id: i.GetId()})
		}, func() {
			ui.PrimaryButton(style.T("keys.done")).OnClick(func() {
				st.importOpen = false
				a.dirty()
			})
		})
	}
}

// queueRow builds a tracked download: its item, state, release, progress
// and messages, and removing and importing it.
func (a *App) queueRow(i *acquisitionv1.QueueItem) {
	st := &a.settingsState.admin.downloads
	colors := style.Colors()
	id, state := i.GetId(), i.GetState()
	downloading := state == acquisitionv1.DownloadState_DOWNLOAD_STATE_DOWNLOADING
	size := i.GetSize()
	// A download the client has not started, or stopped, is not
	// downloading.
	held := downloading && (i.GetStatus() == acquisitionv1.DownloadStatus_DOWNLOAD_STATUS_QUEUED || i.GetStatus() == acquisitionv1.DownloadStatus_DOWNLOAD_STATUS_PAUSED)
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		a.itemLink(i.GetItemId(), i.GetItemName(), style.Type().Headline)
		name := downloadStateName(state)
		if held {
			name = downloadStatusName(i.GetStatus())
		}
		pill(name, state == acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORT_BLOCKED ||
			state == acquisitionv1.DownloadState_DOWNLOAD_STATE_FAILED || state == acquisitionv1.DownloadState_DOWNLOAD_STATE_FAILED_PENDING)
		if s := downloadStatusName(i.GetStatus()); s != "" && !held {
			footnote(s, false)
		}
	})
	style.Text(ui.Text(i.GetTitle()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
	detail := []string{i.GetQuality(), releaseLanguageList(i.GetLanguages())}
	if size > 0 {
		detail = append(detail, sizeOf(size))
	}
	detail = append(detail, i.GetIndexerName())
	if i.HasRemainingTime() && downloading && !held {
		detail = append(detail, style.T("downloads.left", "time", lengthOf(i.GetRemainingTime().AsDuration())))
	}
	if i.HasGrabTime() {
		detail = append(detail, fromNow(i.GetGrabTime().AsTime()))
	}
	footnote(joinDetail(detail...), false)
	if size > 0 && downloading && !held {
		done := max(0, min(1, 1-float64(i.GetRemainingSize())/float64(size)))
		ui.Box().Style(mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Background(style.Color(colors.Fill))).Children(func() {
			ui.Box().Style(mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Width(mygostyle.Percent(float32(done*100))), mygostyle.Background(style.Color(colors.Accent)))
		})
	}
	for k, m := range i.GetMessages() {
		style.Text(ui.Text(m).Key(k), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
	}
	finished := state == acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORTED || state == acquisitionv1.DownloadState_DOWNLOAD_STATE_FAILED ||
		state == acquisitionv1.DownloadState_DOWNLOAD_STATE_IGNORED
	if finished {
		return
	}
	importable := state == acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORT_BLOCKED || state == acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORT_PENDING
	// Importing opens a sheet and removing a dialog over the queue.
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true), mygostyle.Padding(4, 0, 0, 0)).Children(func() {
		if importable {
			smallButton(style.T("downloads.manualImport"), false, func() {
				st.importing, st.importOpen = i, true
				a.dirty()
			})
		}
		ui.ButtonBase().Style(mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Align(mygostyle.Center)).Label(style.T("downloads.remove")).Children(func() {
			style.Text(ui.Text(style.T("downloads.remove")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.Danger)))
		}).OnClick(func() {
			st.removing, st.removeOpen = i, true
			if st.removals == nil {
				st.removals = map[string]*removal{}
			}
			st.removals[id] = &removal{fromClient: true}
			delete(st.errs, id)
			a.dirty()
		})
	})
}

// switchLine builds a line of a panel's switch, which a click anywhere on
// the line toggles.
func switchLine(label string, on *bool, onChange ...func(bool)) {
	var cb func(bool)
	if len(onChange) > 0 {
		cb = onChange[0]
	}
	sig := bindBoolChange(on, cb)
	b := ui.ButtonBase().Key(label).Style(mygostyle.MinHeight(44), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Label(label)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextPrimary)), mygostyle.Grow(1))
		ui.Switch(sig, "").Label(label)
	})
	b.OnClick(func() {
		sig.Set(!sig.Peek())
	})
}

// removeDialog builds the dialog removing a download from the queue: from
// its client too or not, its release blocklisted and searched for again or
// not.
func (a *App) removeDialog(i *acquisitionv1.QueueItem) {
	st := &a.settingsState.admin.downloads
	id := i.GetId()
	r := st.removals[id]
	if r == nil {
		r = &removal{fromClient: true}
		st.removals[id] = r
	}
	formDialog(&st.removeOpen, nil, style.T("downloads.removeTitle", "name", cmpOr(i.GetItemName(), i.GetTitle())), func() {
		footnote(i.GetTitle(), false)
		switchLine(style.T("downloads.removeFromClient"), &r.fromClient)
		switchLine(style.T("downloads.blocklistRelease"), &r.blocklist, func(v bool) {
			if !v {
				r.search = false
			}
		})
		if r.blocklist {
			switchLine(style.T("downloads.searchAgain"), &r.search)
		}
		if err := st.errs[id]; err != nil {
			footnote(errorMessage(err), true)
		}
	}, func() {
		secondaryButton("", style.T("action.cancel")).OnClick(func() {
			st.removeOpen = false
			a.dirty()
		})
		dangerButton(style.T("downloads.remove"), st.busy == "remove"+id, func() {
			req := acquisitionv1.RemoveFromQueueRequest_builder{Id: &id, RemoveFromClient: &r.fromClient, Blocklist: &r.blocklist, Search: &r.search}.Build()
			a.downloadAction("remove"+id, id, func(ctx context.Context, d acquisitionv1connect.DownloadServiceClient) error {
				_, err := d.RemoveFromQueue(ctx, req)
				return err
			}, func() {
				st.removeOpen = false
				delete(st.removals, id)
			})
			a.dirty()
		})
	})
}

// importFiles builds the files a manual import would take from a
// download or a folder, each imported on its own.
func (a *App) importFiles(target importTarget) {
	st := &a.settingsState.admin.downloads
	k := target.key()
	if st.modes == nil {
		st.modes = map[string]int{}
	}
	mode := st.modes[k]
	t := adminTask(a, taskIn(&st.files, k), "manual-import", func(ctx context.Context, s string) (*acquisitionv1.ListManualImportResponse, error) {
		req := acquisitionv1.ListManualImportRequest_builder{}
		if target.id != "" {
			req.Id = &target.id
		} else {
			req.Folder = &target.folder
		}
		return a.downloadService(s).ListManualImport(ctx, req.Build())
	}, k)
	ui.Column().Style(mygostyle.Gap(4)).Children(func() {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			style.Text(ui.Text(style.T("downloads.files")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(style.Colors().TextPrimary)), mygostyle.Grow(1))
			choose(style.T("downloads.mode"), &mode, []string{style.T("downloads.modeAuto"), style.T("downloads.modeMove"), style.T("downloads.modeCopy")}, func(mode int) {
				st.modes[k] = mode
			})
		})
		switch {
		case !t.loaded:
			activityIndicator(20, t.started)
		case t.err != nil:
			footnote(errorMessage(t.err), true)
		case len(t.value.GetFiles()) == 0:
			secondaryText(style.T("downloads.noFiles"))
		}
		for _, f := range t.value.GetFiles() {
			a.importFile(target, f, importModes[mode])
		}
	})
}

func (a *App) importFile(target importTarget, f *acquisitionv1.ManualImportFile, mode acquisitionv1.ImportMode) {
	st := &a.settingsState.admin.downloads
	colors := style.Colors()
	key := target.key() + "\x00" + f.GetPath()
	ui.Box().Key("divider"+f.GetPath()).Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
	ui.Row().Key(f.GetPath()).Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Padding(4, 0)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			name := f.GetRelativePath()
			if name == "" {
				name = f.GetPath()
			}
			style.Text(ui.Text(name), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			footnote(joinDetail(sizeOf(f.GetSize()), f.GetQuality(), releaseLanguageList(f.GetLanguages()), f.GetReleaseGroup()), false)
			for k, r := range f.GetRejections() {
				style.Text(ui.Text(r).Key(k), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
			}
			if err := st.errs[key]; err != nil {
				footnote(errorMessage(err), true)
			}
		})
		label := style.T("downloads.importFile")
		if st.imported[key] {
			label = style.T("downloads.importedFile")
		}
		smallButton(label, f.GetMovieId() == "" || st.busy == key || st.imported[key], func() {
			req := acquisitionv1.ManualImportRequest_builder{Path: new(f.GetPath()), Mode: &mode}
			if target.id != "" {
				req.Id = &target.id
			} else {
				req.Folder = &target.folder
			}
			a.downloadAction(key, key, func(ctx context.Context, d acquisitionv1connect.DownloadServiceClient) error {
				_, err := d.ManualImport(ctx, req.Build())
				return err
			}, func() {
				if st.imported == nil {
					st.imported = map[string]bool{}
				}
				st.imported[key] = true
			})
			a.dirty()
		})
	})
}

func (a *App) downloadHistory() {
	st := &a.settingsState.admin.downloads
	labels := []string{style.T("downloads.allEvents")}
	for _, x := range historyTypes {
		labels = append(labels, historyName(x))
	}
	choose(style.T("downloads.eventType"), &st.event, labels, func(int) {
		st.limits[1] = downloadsPage
	})
	var types []acquisitionv1.HistoryEventType
	if st.event > 0 {
		types = historyTypes[st.event-1 : st.event]
	}
	limit := int32(st.limits[1])
	t := adminTask(a, &st.history, "history", func(ctx context.Context, s string) (*acquisitionv1.ListHistoryResponse, error) {
		return a.downloadService(s).ListHistory(ctx, acquisitionv1.ListHistoryRequest_builder{Types: types, Limit: &limit}.Build())
	}, st.event, limit)
	footer := ""
	if t.loaded && t.err == nil {
		footer = style.T("downloads.eventCount", "count", t.value.GetTotal())
	}
	group("history", "", footer, func(g *settingsGroup) {
		events := t.value.GetEvents()
		for _, e := range events {
			g.divider()
			ui.Column().Key(e.GetId()).Style(mygostyle.Padding(12, 16), mygostyle.Gap(4)).Children(func() { a.historyRow(e) })
		}
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(events) == 0:
			g.note(style.T("downloads.historyEmpty"), false)
		case int32(len(events)) < t.value.GetTotal():
			g.more(style.T("activity.showMore"), func() {
				st.limits[1] += downloadsPage
			})
		}
	})
}

// historyRow builds an event: what happened, of which release and item,
// its details, and marking a grab failed.
func (a *App) historyRow(e *acquisitionv1.HistoryEvent) {
	st := &a.settingsState.admin.downloads
	colors := style.Colors()
	id := e.GetId()
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		pill(historyName(e.GetType()), e.GetType() == acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_DOWNLOAD_FAILED)
		var when string
		if e.HasTime() {
			when = fromNow(e.GetTime().AsTime())
		}
		footnote(joinDetail(e.GetQuality(), releaseLanguageList(e.GetLanguages()), when), false)
	})
	style.Text(ui.Text(e.GetSourceTitle()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
	if e.GetItemId() != "" {
		a.itemLink(e.GetItemId(), a.eventItemName(e.GetItemId()), style.Type().Footnote)
	}
	// The event's raw data, behind a disclosure.
	if data := e.GetData(); len(data) > 0 {
		open := st.details[id]
		b := ui.ButtonBase().Key("details").Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Label(style.T("downloads.eventDetails"))
		b.Children(func() {
			icon := "forward"
			if open {
				icon = "expand"
			}
			ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.TextColor(style.Color(colors.TextSecondary)))
			style.Text(ui.Text(style.T("downloads.eventDetails")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		})
		b.OnClick(func() {
			if st.details == nil {
				st.details = map[string]bool{}
			}
			st.details[id] = !open
			a.dirty()
		})
		if open {
			var parts []string
			for _, k := range slices.Sorted(maps.Keys(data)) {
				parts = append(parts, k+"="+data[k])
			}
			style.Text(ui.Text(strings.Join(parts, "   ")), style.Type().Caption).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
		}
	}
	if e.GetType() != acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_GRABBED {
		return
	}
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true), mygostyle.Padding(4, 0, 0, 0)).Children(func() {
		ui.ButtonBase().Style(mygostyle.Height(28), mygostyle.Align(mygostyle.Center)).Label(style.T("downloads.markFailed")).Children(func() {
			style.Text(ui.Text(style.T("downloads.markFailed")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.Danger)))
		}).OnClick(func() {
			st.confirm, st.confirming = id, true
			delete(st.errs, id)
			a.dirty()
		})
		if err := st.errs[id]; err != nil {
			footnote(errorMessage(err), true)
		}
	})
	// Marking it failed asks to confirm in an alert.
	if st.confirm == id && st.confirming {
		ui.AlertDialog(bindBool(&st.confirming), style.T("downloads.markFailedTitle"), e.GetSourceTitle(),
			ui.AlertButton{Label: style.T("action.cancel")},
			ui.AlertButton{Label: style.T("downloads.markFailed"), OnClick: func() {
				a.downloadAction("fail"+id, id, func(ctx context.Context, d acquisitionv1connect.DownloadServiceClient) error {
					_, err := d.MarkFailed(ctx, acquisitionv1.MarkFailedRequest_builder{HistoryEventId: &id}.Build())
					return err
				}, func() { st.confirm = "" })
				a.dirty()
			}},
		)
	}
}

// eventItemName names the item an event is of, an episode with its series
// and numbers too: a series' events are its episodes', otherwise alike.
func (a *App) eventItemName(id string) string {
	st := &a.settingsState.admin.downloads
	server := a.chosenServer().GetId()
	t := load(a, taskIn(&st.items, id), key("event-item", server, id), func(ctx context.Context) (*libraryv1.GetItemResponse, error) {
		return a.itemService(server).GetItem(ctx, libraryv1.GetItemRequest_builder{Id: &id}.Build())
	})
	it := t.value.GetItem()
	if it.GetKind() == libraryv1.ItemKind_ITEM_KIND_EPISODE && it.GetIndexNumber() > 0 {
		var parts []string
		for _, p := range []string{it.GetSeriesName(), style.T("item.episodeNumber", "season", it.GetParentIndexNumber(), "episode", it.GetIndexNumber()), it.GetName()} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		return strings.Join(parts, " · ")
	}
	return cmpOr(it.GetName(), style.T("downloads.item"))
}

func (a *App) downloadBlocklist() {
	st := &a.settingsState.admin.downloads
	limit := int32(st.limits[2])
	t := adminTask(a, &st.blocklist, "blocklist", func(ctx context.Context, s string) (*acquisitionv1.ListBlocklistResponse, error) {
		return a.downloadService(s).ListBlocklist(ctx, acquisitionv1.ListBlocklistRequest_builder{Limit: &limit}.Build())
	}, limit)
	group("blocklist", "", style.T("downloads.blocklistFooter"), func(g *settingsGroup) {
		entries := t.value.GetEntries()
		for _, e := range entries {
			g.divider()
			a.blocklistRow(e)
		}
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(entries) == 0:
			g.note(style.T("downloads.blocklistEmpty"), false)
		case int32(len(entries)) < t.value.GetTotal():
			g.more(style.T("activity.showMore"), func() {
				st.limits[2] += downloadsPage
			})
		}
	})
}

func (a *App) blocklistRow(e *acquisitionv1.BlocklistEntry) {
	st := &a.settingsState.admin.downloads
	colors := style.Colors()
	id := e.GetId()
	ui.Row().Key(id).Style(mygostyle.Padding(12, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
			style.Text(ui.Text(e.GetSourceTitle()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			detail := []string{e.GetQuality(), releaseLanguageList(e.GetLanguages())}
			if e.GetSize() > 0 {
				detail = append(detail, sizeOf(e.GetSize()))
			}
			detail = append(detail, e.GetIndexerName())
			if e.HasTime() {
				detail = append(detail, fromNow(e.GetTime().AsTime()))
			}
			footnote(joinDetail(detail...), false)
			if e.GetMessage() != "" {
				footnote(e.GetMessage(), false)
			}
			if e.GetItemId() != "" {
				a.itemLink(e.GetItemId(), style.T("downloads.item"), style.Type().Footnote)
			}
			if err := st.errs[id]; err != nil {
				footnote(errorMessage(err), true)
			}
		})
		dangerButton(style.T("downloads.unblock"), st.busy == "unblock"+id, func() {
			a.downloadAction("unblock"+id, id, func(ctx context.Context, d acquisitionv1connect.DownloadServiceClient) error {
				_, err := d.DeleteBlocklist(ctx, acquisitionv1.DeleteBlocklistRequest_builder{Ids: []string{id}}.Build())
				return err
			}, nil)
			a.dirty()
		})
	})
}

// folderImport builds the completed downloads no grab tracks, and a
// folder's files, typed or chosen in the folder picker, imported for the
// wanted movies their names match.
func (a *App) folderImport() {
	st := &a.settingsState.admin.downloads
	server := a.chosenServer().GetId()
	scan := func(p string) {
		st.path, st.folder, st.picking = p, p, false
		a.dirty()
	}
	a.untrackedDownloads(scan)
	group("import", "", style.T("downloads.importFooter"), func(g *settingsGroup) {
		g.divider()
		ui.Row().Key("folder").Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			label := style.T("downloads.folder")
			doScan := func() {
				if trimmed := strings.TrimSpace(st.path); trimmed != "" {
					st.folder = trimmed
					a.dirty()
				}
			}
			ui.TextInput(bindStringDirty(&st.path)).Placeholder(style.T("downloads.folderPlaceholder")).OnSubmit(doScan).Style(mygostyle.Grow(1), mygostyle.MinWidth(224), mygostyle.Font("SF Mono, Menlo, monospace")).Label(label)
			empty := strings.TrimSpace(st.path) == ""
			ui.PrimaryButton(style.T("downloads.scan")).Disabled(empty).OnClick(doScan)
			attrs := []mygostyle.Attr{
				mygostyle.Height(28),
				mygostyle.Padding(0, 8),
				mygostyle.Gap(6),
				mygostyle.Radius(8),
				mygostyle.Align(mygostyle.Center),
				mygostyle.Hover(mygostyle.Background(style.Color(style.Colors().Fill))),
			}
			if st.picking {
				attrs = append(attrs, mygostyle.Background(style.Color(style.Colors().Fill)))
			}
			b := ui.ButtonBase().Style(attrs...).Label(style.T("libraries.browse"))
			b.Children(func() {
				ui.Icon(style.Icon("folder", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(style.Colors().AccentText)))
				style.Text(ui.Text(style.T("libraries.browse")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(style.Colors().AccentText)))
			})
			b.OnClick(func() {
				st.picking = !st.picking
				a.dirty()
			})
		})
		if st.picking {
			g.divider()
			var chosen []string
			if st.folder != "" {
				chosen = []string{st.folder}
			}
			a.folderPicker(server, chosen, style.T("downloads.scanFolder"), &st.at, scan)
		}
		if st.folder != "" {
			ui.Column().Key("files").Style(mygostyle.Padding(0, 16, 12, 16)).Children(func() {
				a.importFiles(importTarget{folder: st.folder})
			})
		}
	})
}

// untrackedDownloads builds the completed downloads of the clients that no
// grab tracks, each scanned as a folder to import.
func (a *App) untrackedDownloads(scan func(path string)) {
	st := &a.settingsState.admin.downloads
	t := adminTask(a, &st.untracked, "untracked", func(ctx context.Context, s string) (*acquisitionv1.ListUntrackedDownloadsResponse, error) {
		return a.downloadService(s).ListUntrackedDownloads(ctx, &acquisitionv1.ListUntrackedDownloadsRequest{})
	})
	colors := style.Colors()
	group("untracked", style.T("downloads.untracked"), style.T("downloads.untrackedFooter"), func(g *settingsGroup) {
		list := t.value.GetDownloads()
		switch {
		case !t.loaded:
			g.block(func() { activityIndicator(20, t.started) })
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		}
		if failed := t.value.GetFailedClients(); len(failed) > 0 {
			g.note(style.T("downloads.clientsFailed", "names", strings.Join(failed, ", ")), true)
		}
		if t.loaded && t.err == nil && len(list) == 0 {
			g.note(style.T("downloads.untrackedNone"), false)
		}
		for _, d := range list {
			g.divider()
			ui.Row().Key(d.GetClientPluginId()+"/"+d.GetClientId()+"/"+d.GetDownloadId()).Style(mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
					style.Text(ui.Text(d.GetTitle()), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
					size := ""
					if d.GetSize() > 0 {
						size = sizeOf(d.GetSize())
					}
					footnote(joinDetail(cmpOr(d.GetClientName(), d.GetClientId()), size), false)
					if d.GetPath() == "" {
						footnote(style.T("downloads.untrackedNoPath", "path", d.GetOutputPath()), true)
					}
				})
				p := d.GetPath()
				smallButton(style.T("downloads.scan"), p == "" || p == st.folder, func() {
					scan(p)
				})
			})
		}
	})
}

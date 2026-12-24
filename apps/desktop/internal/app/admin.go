package app

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	playbackv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// adminState is the state of the sections of a server's administration.
type adminState struct {
	reload int // counts the changes the sections made

	info        task[*systemv1.GetSystemInfoResponse]
	health      task[*systemv1.GetHealthResponse]
	users       task[[]*userv1.User]
	people      usersState
	server      serverSettingsState
	proxies     proxiesState
	storage     storageState
	acquisition acquisitionState
	wanted      wantedState
	downloads   downloadsState
	backups     backupsState
	plugins     pluginsState
	ai          aiState
	subtitles   subtitlesState
	libraries   librariesState
	libs        task[[]*libraryv1.Library]
	sessions    task[[]*sessionv1.Session]

	activities    task[*systemv1.ListActivitiesResponse]
	severity      int // the index of the severities shown
	activityLimit int
	tasks         task[[]*systemv1.Task]
	jobs          task[*systemv1.ListJobsResponse]
	jobFilter     int
	jobLimit      int
	logs          task[[]*systemv1.LogRecord]
	overview      overviewState
	logLevel      int
	logPeriod     int
	logFilter     string
	logRefresh    int
	notices       map[string]string // of tasks run and libraries scanned
	running       string            // the task or library being started
	scanned       map[string]bool   // the libraries whose scan ended
}

func (a *App) systemService(id string) systemv1connect.SystemServiceClient {
	return systemv1connect.NewSystemServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) taskService(id string) systemv1connect.TaskServiceClient {
	return systemv1connect.NewTaskServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) activityService(id string) systemv1connect.ActivityServiceClient {
	return systemv1connect.NewActivityServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) libraryService(id string) libraryv1connect.LibraryServiceClient {
	return libraryv1connect.NewLibraryServiceClient(a.connectHTTP(), serverURL(id))
}

// fromNow tells how long ago, or how soon, a time is, as the web UI's
// relative times.
func fromNow(t time.Time) string {
	d := time.Until(t)
	past := d < 0
	if past {
		d = -d
	}
	var unit string
	var n int
	switch {
	case d < time.Minute:
		return style.T("time.justNow")
	case d < time.Hour:
		unit, n = "Minutes", int((d+30*time.Second)/time.Minute)
	case d < 24*time.Hour:
		unit, n = "Hours", int((d+30*time.Minute)/time.Hour)
	default:
		unit, n = "Days", int((d+12*time.Hour)/(24*time.Hour))
	}
	if past {
		return style.T("time."+strings.ToLower(unit)+"Ago", "count", n)
	}
	return style.T("time.in"+unit, "count", n)
}

// lengthOf tells a length of time as its largest whole unit or two, as
// "2 hr 5 min" or "3 days".
func lengthOf(d time.Duration) string {
	f := func(unit string, n int) string { return style.T("time."+unit, "count", n) }
	m := int((d + 30*time.Second) / time.Minute)
	switch {
	case m < 1:
		return f("seconds", max(0, int(d/time.Second)))
	case m < 60:
		return f("minutes", m)
	}
	h := m / 60
	if h < 24 {
		if m%60 != 0 {
			return f("hours", h) + " " + f("minutes", m%60)
		}
		return f("hours", h)
	}
	if h%24 != 0 {
		return f("days", h/24) + " " + f("hours", h%24)
	}
	return f("days", h/24)
}

// dot builds a small round mark of a color.
func dot(color mygostyle.Color) {
	ui.Box().Style(mygostyle.Width(8), mygostyle.Height(8), mygostyle.NoShrink(true), mygostyle.Radius(4), mygostyle.Background(color))
}

// note adds a row of a line of text to a group: an empty list's, or an
// error's when danger.
func (g *settingsGroup) note(text string, danger bool) {
	g.divider()
	colors := style.Colors()
	color := colors.TextSecondary
	if danger {
		color = colors.Danger
	}
	style.Text(ui.Text(text).Key(g.rows), style.Type().Callout).Style(mygostyle.TextColor(style.Color(color)), mygostyle.Padding(12, 16)).Selectable()
}

// more adds a row showing more of a list.
func (g *settingsGroup) more(label string, onClick ...func()) ui.Element {
	g.divider()
	colors := style.Colors()
	dirty := currentDirty()
	b := ui.ButtonBase().Key(g.rows).Style(
		mygostyle.MinHeight(44),
		mygostyle.Padding(0, 16),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(label)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.AccentText)))
	})
	if len(onClick) > 0 && onClick[0] != nil {
		fn := onClick[0]
		b.OnClick(func() {
			fn()
			dirty()
		})
	}
	return b
}

// smallButton builds a small button of the secondary look, as the web UI's.
func smallButton(label string, disabled bool, onClick ...func()) ui.Element {
	colors := style.Colors()
	dirty := currentDirty()
	attrs := []mygostyle.Attr{
		mygostyle.Height(28),
		mygostyle.Padding(0, 12),
		mygostyle.Radius(8),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Background(style.Color(colors.Fill)),
	}
	if disabled {
		attrs = append(attrs, mygostyle.Opacity(0.5))
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label).Disabled(disabled)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary)))
	})
	if !disabled && len(onClick) > 0 && onClick[0] != nil {
		fn := onClick[0]
		b.OnClick(func() {
			fn()
			dirty()
		})
	}
	return b
}

// adminTask loads a value of the server chosen for a section, again as
// the sections change it.
func adminTask[T any](a *App, t *task[T], name string, fn func(ctx context.Context, server string) (T, error), parts ...any) *task[T] {
	server := a.chosenServer().GetId()
	k := key(append([]any{name, server, a.generation, a.settingsState.admin.reload}, parts...)...)
	return load(a, t, k, func(ctx context.Context) (T, error) { return fn(ctx, server) })
}

// startAction runs a change of a section in the background: what is
// keyed id, which shows busy until it ends; done takes its result on the
// main thread.
func (a *App) startAction(id string, fn func(ctx context.Context) (string, error), done func(notice string, err error)) {
	st := &a.settingsState.admin
	st.running = id
	go func() {
		notice, err := fn(a.ctx)
		a.opts.Update(func() {
			st.running = ""
			done(notice, err)
		})
	}()
}

func (a *App) overviewSection() {
	colors := style.Colors()
	st := &a.settingsState.admin
	sectionHeader(style.T("settings.overview"), "")
	info := adminTask(a, &st.info, "info", func(ctx context.Context, s string) (*systemv1.GetSystemInfoResponse, error) {
		return a.systemService(s).GetSystemInfo(ctx, &systemv1.GetSystemInfoRequest{})
	})
	health := adminTask(a, &st.health, "health", func(ctx context.Context, s string) (*systemv1.GetHealthResponse, error) {
		return a.systemService(s).GetHealth(ctx, &systemv1.GetHealthRequest{})
	})
	group("server", style.T("overview.server"), "", func(g *settingsGroup) {
		g.row(style.T("overview.status"), "", nil, func() {
			serving := health.value.GetStatus() == systemv1.GetHealthResponse_STATUS_SERVING
			color, text := style.Color(colors.Danger), style.T("overview.notServing")
			switch {
			case !health.loaded:
				color, text = style.Color(colors.Fill), "…"
			case health.err != nil:
				text = errorMessage(health.err)
			case serving:
				color, text = mygostyle.RGB(0x34, 0xC7, 0x59), style.T("overview.serving")
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				dot(color)
				style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			})
		})
		if !info.loaded {
			return
		}
		if info.err != nil {
			g.note(errorMessage(info.err), true)
			return
		}
		i := info.value
		database := map[string]string{"postgres": "PostgreSQL", "sqlite": "SQLite"}[i.GetDatabase()]
		ffmpeg := cmp.Or(i.GetFfmpegVersion(), style.T("overview.ffmpegMissing"))
		facts := [][2]string{
			{style.T("overview.version"), i.GetVersion()},
			{style.T("overview.platform"), i.GetOs() + "/" + i.GetArch()},
			{style.T("overview.database"), cmp.Or(database, i.GetDatabase())},
			{style.T("overview.ffmpeg"), ffmpeg},
		}
		if i.HasStartTime() {
			facts = append(facts, [2]string{style.T("overview.uptime"), lengthOf(time.Since(i.GetStartTime().AsTime()))})
		}
		for _, f := range facts {
			if f[1] == "" {
				continue
			}
			g.row(f[0], "", nil, func() {
				style.Text(ui.Text(f[1]), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.End), mygostyle.MaxWidth(480)).Selectable()
			})
			if f[0] == style.T("overview.ffmpeg") {
				a.containerEngineRow(g)
				a.rcloneRow(g)
			}
		}
	})
	a.loadGroup()
	a.containersGroup()
}

// containerEngineRow adds the container engine the server found, with its
// endpoint, or why it found none.
func (a *App) containerEngineRow(g *settingsGroup) {
	colors := style.Colors()
	engine, endpoint := a.containerEngine()
	if engine == "" {
		return
	}
	g.row(style.T("overview.containerEngine"), "", nil, func() {
		ui.Column().Style(mygostyle.Align(mygostyle.End), mygostyle.MaxWidth(480)).Children(func() {
			style.Text(ui.Text(engine), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.End)).Selectable()
			if endpoint != "" {
				style.Text(ui.Text(endpoint), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.End)).Selectable()
			}
		})
	})
}

// rcloneRow adds whether the server reaches rclone, its version, and
// whose rcd it is.
func (a *App) rcloneRow(g *settingsGroup) {
	colors := style.Colors()
	status := a.storageStatus()
	s := status.value
	color, text := style.Color(colors.Danger), cmpOr(s.GetError(), style.T("storage.unavailable"))
	switch {
	case !status.loaded:
		color, text = style.Color(colors.Fill), "…"
	case status.err != nil:
		text = errorMessage(status.err)
	case s.GetAvailable():
		color, text = mygostyle.RGB(0x34, 0xC7, 0x59), style.T("storage.available")
		if s.GetVersion() != "" {
			text += " · " + s.GetVersion()
		}
	}
	g.row(style.T("overview.rclone"), "", nil, func() {
		ui.Column().Style(mygostyle.Align(mygostyle.End), mygostyle.MaxWidth(480)).Children(func() {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.MinWidth(0)).Children(func() {
				dot(color)
				style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.End)).Selectable()
			})
			if s.GetAvailable() {
				whose := style.T("overview.rcloneExternal")
				if s.GetManaged() {
					whose = style.T("overview.rcloneManaged")
				}
				style.Text(ui.Text(whose), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.End))
			}
		})
	})
}

// libraryKinds are how libraries of each kind show.
var libraryKinds = map[libraryv1.LibraryKind]struct {
	title, icon string
	color       mygostyle.Color
}{
	libraryv1.LibraryKind_LIBRARY_KIND_MOVIES:       {"libraries.kindMovies", "movies", mygostyle.RGB(0xFF, 0x95, 0x00)},
	libraryv1.LibraryKind_LIBRARY_KIND_SHOWS:        {"libraries.kindShows", "shows", mygostyle.RGB(0x00, 0x7A, 0xFF)},
	libraryv1.LibraryKind_LIBRARY_KIND_MUSIC:        {"libraries.kindMusic", "music", mygostyle.RGB(0xFF, 0x2D, 0x55)},
	libraryv1.LibraryKind_LIBRARY_KIND_MUSIC_VIDEOS: {"libraries.kindMusicVideos", "music", mygostyle.RGB(0xAF, 0x52, 0xDE)},
	libraryv1.LibraryKind_LIBRARY_KIND_HOME_VIDEOS:  {"libraries.kindHomeVideos", "homeVideos", mygostyle.RGB(0x34, 0xC7, 0x59)},
	libraryv1.LibraryKind_LIBRARY_KIND_BOOKS:        {"libraries.kindBooks", "books", mygostyle.RGB(0xA2, 0x84, 0x5E)},
	libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS:       {"libraries.kindPhotos", "photos", mygostyle.RGB(0x32, 0xAD, 0xE6)},
	libraryv1.LibraryKind_LIBRARY_KIND_MIXED:        {"libraries.kindMixed", "folder", mygostyle.RGB(0x8E, 0x8E, 0x93)},
}

// notice keeps the notice of an action on what is keyed id: the string
// notice, or the error.
func (a *App) notice(id, notice string, err error) {
	st := &a.settingsState.admin
	if st.notices == nil {
		st.notices = map[string]string{}
	}
	if err != nil {
		st.notices[id] = errorMessage(err)
		return
	}
	st.notices[id] = style.T(notice)
	st.reload++
}

// playMethods name how a session plays.
var playMethods = map[playbackv1.PlayMethod]string{
	playbackv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY:   "activity.directPlay",
	playbackv1.PlayMethod_PLAY_METHOD_DIRECT_STREAM: "activity.directStream",
	playbackv1.PlayMethod_PLAY_METHOD_TRANSCODE:     "activity.transcode",
}

// severities are the activities shown: all, or warnings and errors, or
// errors.
var severities = []struct {
	min   systemv1.Severity
	label string
}{
	{systemv1.Severity_SEVERITY_UNSPECIFIED, "activity.activityAll"},
	{systemv1.Severity_SEVERITY_WARNING, "activity.activityWarnings"},
	{systemv1.Severity_SEVERITY_ERROR, "activity.activityErrors"},
}

func severityColor(s systemv1.Severity) mygostyle.Color {
	switch s {
	case systemv1.Severity_SEVERITY_WARNING:
		return mygostyle.RGB(0xFF, 0x95, 0x00)
	case systemv1.Severity_SEVERITY_ERROR:
		return mygostyle.RGB(0xFF, 0x3B, 0x30)
	}
	return style.Color(style.Colors().TextTertiary)
}

func (a *App) activitySection() {
	colors := style.Colors()
	st := &a.settingsState.admin
	sectionHeader(style.T("settings.activity"), style.T("settings.activityMessage"))
	sessions := adminTask(a, &st.sessions, "allSessions", func(ctx context.Context, s string) ([]*sessionv1.Session, error) {
		res, err := a.sessionService(s).ListSessions(ctx, sessionv1.ListSessionsRequest_builder{AllUsers: new(true)}.Build())
		return res.GetSessions(), err
	})
	group("playing", style.T("activity.nowPlaying"), "", func(g *settingsGroup) {
		var playing []*sessionv1.Session
		for _, s := range sessions.value {
			if s.GetNowPlaying().GetItem() != nil {
				playing = append(playing, s)
			}
		}
		switch {
		case sessions.err != nil:
			g.note(errorMessage(sessions.err), true)
		case sessions.loaded && len(playing) == 0:
			g.note(style.T("activity.nothingPlaying"), false)
		}
		for _, s := range playing {
			np := s.GetNowPlaying()
			item := np.GetItem()
			g.block(func() {
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
					icon, color := "play", mygostyle.RGB(0x34, 0xC7, 0x59)
					if np.GetPaused() {
						icon, color = "pause", mygostyle.RGB(0x8E, 0x8E, 0x93)
					}
					sectionTile(icon, color)
					ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
						title := item.GetName()
						if sub := a.cardOf(a.chosenServer().GetId(), item).GetSubtitle(); sub != "" {
							title += " · " + sub
						}
						style.Text(ui.Text(title), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
						var who []string
						for _, w := range []string{cmp.Or(s.GetUserName(), s.GetPluginId()), s.GetDeviceName(), s.GetClient()} {
							if w != "" {
								who = append(who, w)
							}
						}
						style.Text(ui.Text(strings.Join(who, " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
					})
					if m, ok := playMethods[np.GetMethod()]; ok {
						style.Text(ui.Text(style.T(m)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					}
				})
				runtime, position := item.GetRuntime().AsDuration(), np.GetPosition().AsDuration()
				if runtime > 0 {
					ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 0, 0, 40)).Children(func() {
						ui.Box().Style(mygostyle.Grow(1), mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(colors.Fill)), mygostyle.Direction(mygostyle.Horizontal)).Children(func() {
							ui.Box().Style(mygostyle.Height(4), mygostyle.Width(0), mygostyle.Basis(0), mygostyle.Grow(float32(min(1, position.Seconds()/runtime.Seconds()))), mygostyle.Radius(2), mygostyle.Background(style.Color(colors.Accent)))
							ui.Box().Style(mygostyle.Basis(0), mygostyle.Grow(float32(max(0, 1-position.Seconds()/runtime.Seconds()))))
						})
						style.Text(ui.Text(clock(position)+" / "+clock(runtime)), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					})
				}
			})
		}
	})
	if st.activityLimit == 0 {
		st.activityLimit = 20
	}
	min := severities[st.severity].min
	limit := int32(st.activityLimit)
	t := adminTask(a, &st.activities, "activities", func(ctx context.Context, s string) (*systemv1.ListActivitiesResponse, error) {
		return a.activityService(s).ListActivities(ctx, systemv1.ListActivitiesRequest_builder{MinSeverity: &min, Limit: &limit}.Build())
	}, st.severity, st.activityLimit)
	filter := func() {
		labels := make([]string, len(severities))
		for i, s := range severities {
			labels[i] = style.T(s.label)
		}
		choose(style.T("activity.activityShown"), &st.severity, labels)
	}
	groupWith("activities", style.T("activity.recent"), filter, "", func(g *settingsGroup) {
		list := t.value.GetActivities()
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(list) == 0:
			g.note(style.T("activity.noActivity"), false)
		}
		for _, act := range list {
			g.divider()
			ui.Row().Key(act.GetId()).Style(mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Start)).Children(func() {
				ui.Box().Style(mygostyle.Padding(6, 0, 0)).Children(func() { dot(severityColor(act.GetSeverity())) })
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					style.Text(ui.Text(activityTitle(act)), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
					if act.GetMessage() != "" {
						style.Text(ui.Text(act.GetMessage()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
					}
				})
				if act.HasTime() {
					style.Text(ui.Text(fromNow(act.GetTime().AsTime())), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).
						Tooltip(mediumDateTime(act.GetTime().AsTime()))
				}
			})
		}
		if int(t.value.GetTotal()) > len(list) {
			g.more(style.T("activity.showMore"), func() {
				st.activityLimit += 50
			})
		}
	})
}

// jobStates are how jobs of each state show.
var jobStates = map[systemv1.JobState]struct {
	title string
	color mygostyle.Color
}{
	systemv1.JobState_JOB_STATE_PENDING:   {"tasks.pending", mygostyle.RGB(0x8E, 0x8E, 0x93)},
	systemv1.JobState_JOB_STATE_RUNNING:   {"tasks.running", mygostyle.RGB(0x00, 0x7A, 0xFF)},
	systemv1.JobState_JOB_STATE_SUCCEEDED: {"tasks.succeeded", mygostyle.RGB(0x34, 0xC7, 0x59)},
	systemv1.JobState_JOB_STATE_FAILED:    {"tasks.failed", mygostyle.RGB(0xFF, 0x3B, 0x30)},
	systemv1.JobState_JOB_STATE_CANCELED:  {"tasks.canceled", mygostyle.RGB(0x8E, 0x8E, 0x93)},
}

// jobFilters are the jobs shown, by their states.
var jobFilters = []struct {
	label  string
	states []systemv1.JobState
}{
	{"tasks.jobsAll", nil},
	{"tasks.jobsActive", []systemv1.JobState{systemv1.JobState_JOB_STATE_PENDING, systemv1.JobState_JOB_STATE_RUNNING}},
	{"tasks.jobsFailed", []systemv1.JobState{systemv1.JobState_JOB_STATE_FAILED}},
	{"tasks.jobsSucceeded", []systemv1.JobState{systemv1.JobState_JOB_STATE_SUCCEEDED}},
}

func ago(ts *timestamppb.Timestamp) string {
	if ts == nil {
		return ""
	}
	return fromNow(ts.AsTime())
}

func (a *App) tasksSection() {
	st := &a.settingsState.admin
	sectionHeader(style.T("settings.tasks"), style.T("tasks.message"))
	t := adminTask(a, &st.tasks, "tasks", func(ctx context.Context, s string) ([]*systemv1.Task, error) {
		res, err := a.taskService(s).ListTasks(ctx, &systemv1.ListTasksRequest{})
		return res.GetTasks(), err
	})
	if t.err != nil {
		style.Text(ui.Text(errorMessage(t.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().Danger)))
	}
	var own, plugins []*systemv1.Task
	for _, task := range t.value {
		if task.GetPluginId() == "" {
			own = append(own, task)
		} else {
			plugins = append(plugins, task)
		}
	}
	byName := func(x, y *systemv1.Task) int {
		return strings.Compare(strings.ToLower(taskName(x)), strings.ToLower(taskName(y)))
	}
	slices.SortFunc(own, byName)
	slices.SortFunc(plugins, byName)
	a.taskGroup("own", style.T("tasks.server"), own)
	a.taskGroup("plugins", style.T("settings.plugins"), plugins)
	a.jobs()
}

func (a *App) taskGroup(k, title string, tasks []*systemv1.Task) {
	if len(tasks) == 0 {
		return
	}
	colors := style.Colors()
	st := &a.settingsState.admin
	server := a.chosenServer().GetId()
	group(k, title, "", func(g *settingsGroup) {
		for _, task := range tasks {
			last := task.GetLastRun()
			status := style.T("tasks.neverRun")
			color := style.Color(colors.Fill)
			switch {
			case task.GetRunning():
				// A running task tells what it is doing, untranslated.
				parts := []string{style.T("tasks.runningNow")}
				if p := task.GetProgress(); p > 0 {
					parts = append(parts, fmt.Sprintf("%d%%", int(math.Round(p*100))))
				}
				if s := task.GetStatus(); s != "" {
					parts = append(parts, s)
				}
				status, color = strings.Join(parts, " · "), jobStates[systemv1.JobState_JOB_STATE_RUNNING].color
			case last != nil:
				s := jobStates[last.GetState()]
				status, color = strings.TrimSpace(style.T(s.title)+" "+ago(cmp.Or(last.GetFinishTime(), last.GetRunTime()))), s.color
			}
			if n, ok := st.notices[task.GetId()]; ok && !task.GetRunning() {
				status = n
			}
			every := style.T("tasks.onDemand")
			if task.HasInterval() {
				every = style.T("tasks.every", "length", lengthOf(task.GetInterval().AsDuration()))
			}
			line := status + " · " + every
			if task.HasNextRunTime() && !task.GetRunning() {
				// A run overdue, waiting for the queue, runs now rather than
				// ago.
				when := style.T("time.now")
				if time.Until(task.GetNextRunTime().AsTime()) >= time.Minute {
					when = ago(task.GetNextRunTime())
				}
				line += " · " + style.T("tasks.next", "when", when)
			}
			g.divider()
			ui.Row().Key(task.GetId()).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
					style.Text(ui.Text(taskName(task)), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
					if d := taskDescription(task); d != "" {
						style.Text(ui.Text(d), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					}
					ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
						dot(color)
						style.Text(ui.Text(line), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					})
					if last.GetState() == systemv1.JobState_JOB_STATE_FAILED && last.GetLastError() != "" && !task.GetRunning() {
						style.Text(ui.Text(last.GetLastError()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
					}
					// A run that succeeded tells what it did.
					if last.GetState() == systemv1.JobState_JOB_STATE_SUCCEEDED && last.GetResult() != "" && !task.GetRunning() {
						style.Text(ui.Text(last.GetResult()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
					}
				})
				id := task.GetId()
				label := style.T("tasks.run")
				if st.running == id {
					label = "…"
				}
				smallButton(label, st.running != "" || task.GetRunning(), func() {
					a.startAction(id, func(ctx context.Context) (string, error) {
						res, err := a.taskService(server).RunTask(ctx, systemv1.RunTaskRequest_builder{Id: &id}.Build())
						if res.GetEnqueued() {
							return "tasks.queued", err
						}
						return "tasks.alreadyQueued", err
					}, func(notice string, err error) { a.notice(id, notice, err) })
				})
			})
		}
	})
}

func (a *App) jobs() {
	colors := style.Colors()
	st := &a.settingsState.admin
	if st.jobLimit == 0 {
		st.jobLimit = 50
	}
	states := jobFilters[st.jobFilter].states
	limit := int32(st.jobLimit)
	t := adminTask(a, &st.jobs, "jobs", func(ctx context.Context, s string) (*systemv1.ListJobsResponse, error) {
		return a.taskService(s).ListJobs(ctx, systemv1.ListJobsRequest_builder{States: states, Limit: &limit}.Build())
	}, st.jobFilter, st.jobLimit)
	filter := func() {
		labels := make([]string, len(jobFilters))
		for i, f := range jobFilters {
			labels[i] = style.T(f.label)
		}
		choose(style.T("tasks.jobsShown"), &st.jobFilter, labels)
	}
	groupWith("jobs", style.T("tasks.jobs"), filter, style.T("tasks.jobsFooter"), func(g *settingsGroup) {
		list := t.value.GetJobs()
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(list) == 0:
			g.note(style.T("tasks.noJobs"), false)
		}
		for _, j := range list {
			s := jobStates[j.GetState()]
			var when string
			switch {
			case j.GetState() == systemv1.JobState_JOB_STATE_PENDING:
				if j.HasRunTime() {
					when = style.T("tasks.runs", "when", ago(j.GetRunTime()))
				}
			case j.HasFinishTime():
				when = ago(j.GetFinishTime())
			default:
				when = ago(cmp.Or(j.GetRunTime(), j.GetCreateTime()))
			}
			parts := []string{style.T(s.title)}
			// Progress shows only while the job runs.
			if j.GetState() == systemv1.JobState_JOB_STATE_RUNNING && j.GetProgress() > 0 {
				parts = append(parts, fmt.Sprintf("%d%%", int(j.GetProgress()*100)))
			}
			if j.GetStatus() != "" {
				parts = append(parts, j.GetStatus())
			}
			if when != "" {
				parts = append(parts, when)
			}
			if j.GetAttempts() > 1 {
				parts = append(parts, style.T("tasks.attempts", "attempts", j.GetAttempts(), "max", j.GetMaxAttempts()))
			}
			g.divider()
			ui.Column().Key(j.GetId()).Style(mygostyle.Padding(10, 16), mygostyle.Gap(2)).Children(func() {
				style.Text(ui.Text(jobKind(j.GetKind())), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
				ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
					dot(s.color)
					style.Text(ui.Text(strings.Join(parts, " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				})
				if j.GetLastError() != "" {
					style.Text(ui.Text(j.GetLastError()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
				}
				if j.GetState() == systemv1.JobState_JOB_STATE_SUCCEEDED && j.GetResult() != "" {
					style.Text(ui.Text(j.GetResult()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
				}
			})
		}
		if int(t.value.GetTotal()) > len(list) {
			g.more(style.T("tasks.showMore"), func() {
				st.jobLimit += 100
			})
		}
	})
}

// logLevels are the levels of the logs shown, the least severe first.
var logLevels = []struct {
	level systemv1.LogLevel
	label string
}{
	{systemv1.LogLevel_LOG_LEVEL_DEBUG, "logs.debug"},
	{systemv1.LogLevel_LOG_LEVEL_INFO, "logs.info"},
	{systemv1.LogLevel_LOG_LEVEL_WARN, "logs.warn"},
	{systemv1.LogLevel_LOG_LEVEL_ERROR, "logs.error"},
}

// logPeriods are how far back the logs go: an hour, a day, or all.
var logPeriods = []struct {
	label string
	age   time.Duration
}{
	{"logs.lastHour", time.Hour},
	{"logs.lastDay", 24 * time.Hour},
	{"logs.all", 0},
}

func logColor(l systemv1.LogLevel) mygostyle.Color {
	colors := style.Colors()
	switch l {
	case systemv1.LogLevel_LOG_LEVEL_DEBUG:
		return style.Color(colors.TextTertiary)
	case systemv1.LogLevel_LOG_LEVEL_WARN:
		return mygostyle.RGB(0xFF, 0x9F, 0x0A)
	case systemv1.LogLevel_LOG_LEVEL_ERROR:
		return style.Color(colors.Danger)
	}
	return style.Color(colors.TextSecondary)
}

func (a *App) logsSection() {
	st := &a.settingsState.admin
	sectionHeader(style.T("settings.logs"), style.T("logs.message"))
	if st.logLevel == 0 && st.logPeriod == 0 && st.logs.key == "" {
		st.logLevel, st.logPeriod = 1, 1 // info, the last day
	}
	level := logLevels[st.logLevel].level
	b := systemv1.ListLogsRequest_builder{MinLevel: &level}
	if age := logPeriods[st.logPeriod].age; age > 0 {
		b.MaxAge = durationpb.New(age)
	}
	req := b.Build()
	t := adminTask(a, &st.logs, "logs", func(ctx context.Context, s string) ([]*systemv1.LogRecord, error) {
		res, err := a.systemService(s).ListLogs(ctx, req)
		return res.GetRecords(), err
	}, st.logLevel, st.logPeriod, st.logRefresh)
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		levels := make([]string, len(logLevels))
		for i, l := range logLevels {
			levels[i] = style.T(l.label)
		}
		choose(style.T("logs.level"), &st.logLevel, levels)
		periods := make([]string, len(logPeriods))
		for i, p := range logPeriods {
			periods[i] = style.T(p.label)
		}
		choose(style.T("logs.period"), &st.logPeriod, periods)
		ui.TextInput(bindStringDirty(&st.logFilter)).Placeholder(style.T("logs.filter")).Style(mygostyle.Grow(1), mygostyle.MinWidth(160)).Label(style.T("logs.filter"))
		label := style.T("logs.refresh")
		if t.loading {
			label = "…"
		}
		smallButton(label, t.loading, func() {
			st.logRefresh++
		})
	})
	words := strings.Fields(strings.ToLower(st.logFilter))
	var shown []*systemv1.LogRecord
	for _, r := range t.value {
		text := strings.ToLower(r.GetMessage())
		for k, v := range r.GetAttributes() {
			text += " " + strings.ToLower(k) + " " + strings.ToLower(v)
		}
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			shown = append(shown, r)
		}
	}
	footer := ""
	if t.loaded && t.err == nil {
		footer = style.T("logs.count", "count", len(shown))
	}
	group("logs", "", footer, func(g *settingsGroup) {
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(shown) == 0:
			g.note(style.T("logs.none"), false)
		}
		for i, r := range shown {
			logRow(g, i, r)
		}
	})
}

// logRow adds a log record to g: its time, level, message and attributes.
func logRow(g *settingsGroup, i int, r *systemv1.LogRecord) {
	colors := style.Colors()
	g.divider()
	ui.Column().Key(i).Style(mygostyle.Padding(8, 16), mygostyle.Gap(2)).Children(func() {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.End)).Children(func() {
			if r.HasTime() {
				style.Text(ui.Text(r.GetTime().AsTime().Local().Format("1/2/06, 3:04:05 PM")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
			name := ""
			for _, l := range logLevels {
				if l.level == r.GetLevel() {
					name = style.T(l.label)
				}
			}
			style.Text(ui.Text(name), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(logColor(r.GetLevel())))
		})
		style.Text(ui.Text(r.GetMessage()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
		if attrs := r.GetAttributes(); len(attrs) > 0 {
			var parts []string
			for _, k := range slices.Sorted(maps.Keys(attrs)) {
				parts = append(parts, k+"="+attrs[k])
			}
			style.Text(ui.Text(strings.Join(parts, "   ")), style.Type().Caption).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
		}
	})
}

package app

import (
	"context"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// issuesState is the state of the issues reported with items, as the web
// UI's (apps/web/src/screens/issues.tsx): the open issues of the items
// shown, the issue open in its dialog, and the problem being reported.
type issuesState struct {
	lists  map[string]*task[[]*acquisitionv1.Issue] // by server and item
	reload int                                      // counts the changes made

	// The issue's dialog: the issue of a server, and the name of its item.
	open             bool
	server, id, name string
	issue            task[*acquisitionv1.Issue]
	comment          string
	deleting, busy   bool
	err              error

	// The settings' Issues: the statuses shown, among issueFilters, how
	// many, and the names of the issues' items, by server and item.
	filter int
	limit  int
	all    task[*acquisitionv1.ListIssuesResponse]
	names  map[string]*task[string]

	// The report's dialog, of an item.
	reporting       bool
	item            *libraryv1.Item
	kind            int // among issueTypes
	season, episode float64
	message         string
}

// issueTypes are the kinds of problem reported, with their names.
var issueTypes = []struct {
	value acquisitionv1.IssueType
	label string
}{
	{acquisitionv1.IssueType_ISSUE_TYPE_VIDEO, "issues.video"},
	{acquisitionv1.IssueType_ISSUE_TYPE_AUDIO, "issues.audio"},
	{acquisitionv1.IssueType_ISSUE_TYPE_SUBTITLES, "issues.subtitles"},
	{acquisitionv1.IssueType_ISSUE_TYPE_OTHER, "issues.other"},
}

func (a *App) issueService(id string) acquisitionv1connect.IssueServiceClient {
	return acquisitionv1connect.NewIssueServiceClient(a.connectHTTP(), serverURL(id))
}

// reportable reports whether problems are reported with items of a kind.
func reportable(kind libraryv1.ItemKind) bool {
	switch kind {
	case libraryv1.ItemKind_ITEM_KIND_MOVIE, libraryv1.ItemKind_ITEM_KIND_SERIES, libraryv1.ItemKind_ITEM_KIND_SEASON, libraryv1.ItemKind_ITEM_KIND_EPISODE:
		return true
	}
	return false
}

// mayReport reports whether the user may report problems on a server:
// administrators, and users allowed to.
func (a *App) mayReport(server string) bool {
	me := a.currentUser(server).value
	return me.GetAdmin() || me.GetPolicy().GetReportIssues()
}

// issueTypeName names the kind of an issue.
func issueTypeName(t acquisitionv1.IssueType) string {
	for _, x := range issueTypes {
		if x.value == t {
			return style.T(x.label)
		}
	}
	return ""
}

// issueNumbers tells the season or episode of a series an issue is about.
func issueNumbers(i *acquisitionv1.Issue) string {
	switch {
	case i.GetSeasonNumber() <= 0:
		return ""
	case i.GetEpisodeNumber() > 0:
		return episodeCode(i.GetSeasonNumber(), i.GetEpisodeNumber())
	}
	return style.T("discover.season", "number", i.GetSeasonNumber())
}

// issueUserName names a user of a server on its issues: everyone for
// administrators, else the user and "Administrator".
func (a *App) issueUserName(server, id string) string {
	me := a.currentUser(server).value
	if id == me.GetId() {
		return userName(me)
	}
	if me.GetAdmin() {
		if name := a.serverUsers(server)[id]; name != "" {
			return name
		}
	}
	return style.T("issues.administrator")
}

// openIssues loads the open issues of an item.
func (a *App) openIssues(server, item string) *task[[]*acquisitionv1.Issue] {
	st := &a.issues
	if st.lists == nil {
		st.lists = map[string]*task[[]*acquisitionv1.Issue]{}
	}
	t := st.lists[key(server, item)]
	if t == nil {
		t = &task[[]*acquisitionv1.Issue]{}
		st.lists[key(server, item)] = t
	}
	return load(a, t, key("issues", server, item, a.generation, st.reload), func(ctx context.Context) ([]*acquisitionv1.Issue, error) {
		res, err := a.issueService(server).ListIssues(ctx, acquisitionv1.ListIssuesRequest_builder{
			ItemId: &item, Statuses: []acquisitionv1.IssueStatus{acquisitionv1.IssueStatus_ISSUE_STATUS_OPEN},
		}.Build())
		return res.GetIssues(), err
	})
}

// openIssue opens an issue of a server in its dialog; name is its item's.
func (a *App) openIssue(server, id, name string) {
	st := &a.issues
	st.open, st.server, st.id, st.name = true, server, id, name
	st.issue, st.comment, st.deleting, st.busy, st.err = task[*acquisitionv1.Issue]{}, "", false, false, nil
}

// report opens the dialog reporting a problem with an item.
func (a *App) report(it *libraryv1.Item) {
	st := &a.issues
	st.reporting, st.item, st.kind, st.season, st.episode, st.message, st.busy, st.err = true, it, 0, 0, 0, "", false, nil
}

// itemIssues builds the open issues of an item on its details, for whoever
// may see them, each opening its dialog.
func (a *App) itemIssues(server string, it *libraryv1.Item) {
	issues := a.openIssues(server, it.GetId()).value
	if len(issues) == 0 {
		return
	}
	colors := style.Colors()
	ui.Column().Style(mygostyle.Padding(4, style.Layout().Margin, 0), mygostyle.Gap(16)).Children(func() {
		style.Text(ui.Text(style.T("issues.itemTitle")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
		ui.Column().Style(mygostyle.MaxWidth(768)).Children(func() { a.issueList(server, issues, "", it.GetName()) })
	})
}

// issueList builds issues in a group under a title, each opening its
// dialog; item is the name of their item.
func (a *App) issueList(server string, issues []*acquisitionv1.Issue, title, item string) {
	group("issues", title, "", func(g *settingsGroup) {
		for k, i := range issues {
			if k > 0 {
				g.divider()
			}
			a.issueRow(server, i, item, false)
		}
	})
}

// issueRow builds an issue in a list: its item when showItem, its kind
// and numbers, what it says, who reported it, when it last changed and
// its status; it opens the issue's dialog.
func (a *App) issueRow(server string, i *acquisitionv1.Issue, item string, showItem bool) {
	colors := style.Colors()
	label := joinDetail(issueTypeName(i.GetType()), issueNumbers(i))
	if showItem {
		label = joinDetail(item, label)
	}
	var first string
	if cs := i.GetComments(); len(cs) > 0 {
		first = strings.ReplaceAll(cs[0].GetMessage(), "\n", " ")
	}
	var changed string
	if i.HasUpdateTime() {
		changed = fromNow(i.GetUpdateTime().AsTime())
	}
	b := ui.ButtonBase().Key(i.GetId()).Style(
		mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(label)
	b.Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
			style.Text(ui.Text(joinDetail(first, a.issueUserName(server, i.GetCreatedBy()), changed)), style.Type().Footnote).
				Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
		})
		statusBadge(i.GetStatus())
	})
	b.OnClick(func() {
		a.openIssue(server, i.GetId(), item)
		a.dirty()
	})
}

// choiceChip builds a chip of a single choice, filled when chosen.
func choiceChip(label string, on bool, onClick ...func()) ui.Element {
	colors := style.Colors()
	dirty := currentDirty()
	attrs := []mygostyle.Attr{
		mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.MinHeight(32), mygostyle.Padding(0, 12),
		mygostyle.Radius(design.RadiusFull), mygostyle.Align(mygostyle.Center),
	}
	tc := style.Color(colors.TextPrimary)
	if on {
		attrs = append(attrs, mygostyle.Background(style.Color(colors.Accent)))
		tc = style.Color(colors.OnAccent)
	} else {
		attrs = append(attrs,
			mygostyle.Background(style.Color(colors.Fill)),
			mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))),
		)
	}
	b := ui.ButtonBase().Style(attrs...).Label(label)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(tc))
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

// statusBadge builds an issue's status: open, or resolved in green.
func statusBadge(s acquisitionv1.IssueStatus) {
	colors := style.Colors()
	label, bg, fg := style.T("issues.open"), style.Color(colors.Button), style.Color(colors.OnButton)
	if s != acquisitionv1.IssueStatus_ISSUE_STATUS_OPEN {
		label, bg, fg = style.T("issues.resolved"), mygostyle.RGB(0x34, 0xC7, 0x59), mygostyle.RGB(0xFF, 0xFF, 0xFF)
	}
	ui.Box().Style(mygostyle.NoShrink(true), mygostyle.Padding(2, 8), mygostyle.Radius(999), mygostyle.Background(bg)).Children(func() {
		style.Text(ui.Text(label), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg))
	})
}

// issueDialogs builds the dialog reporting a problem and the dialog of an
// issue, whichever is open.
func (a *App) issueDialogs(server string) {
	st := &a.issues
	if st.reporting {
		a.reportDialog(server)
	}
	if st.open {
		a.issueDialog()
	}
}

// issueAct changes an issue in the background, its dialog busy until it
// ends; done runs on the main thread with the issue changed, if it was.
func (a *App) issueAct(fn func(ctx context.Context, s acquisitionv1connect.IssueServiceClient) (*acquisitionv1.Issue, error), done func(*acquisitionv1.Issue)) {
	st := &a.issues
	st.busy, st.err = true, nil
	s := a.issueService(st.server)
	go func() {
		i, err := fn(a.ctx, s)
		a.opts.Update(func() {
			st.busy, st.err = false, err
			if err != nil {
				return
			}
			st.reload++
			if done != nil {
				done(i)
			}
		})
	}()
}

// reportDialog builds reporting a problem with an item: its kind, for a
// series the season and episode, and what is wrong; the issue reported
// then opens.
func (a *App) reportDialog(server string) {
	st := &a.issues
	colors := style.Colors()
	it := st.item
	series := it.GetKind() == libraryv1.ItemKind_ITEM_KIND_SERIES
	send := func() {
		id, kind, message := it.GetId(), issueTypes[st.kind].value, strings.TrimSpace(st.message)
		var season, episode int32
		if series {
			season = int32(st.season)
			if season > 0 {
				episode = int32(st.episode)
			}
		}
		st.server = server
		a.issueAct(func(ctx context.Context, s acquisitionv1connect.IssueServiceClient) (*acquisitionv1.Issue, error) {
			res, err := s.CreateIssue(ctx, acquisitionv1.CreateIssueRequest_builder{
				ItemId: &id, Type: &kind, SeasonNumber: &season, EpisodeNumber: &episode, Message: &message,
			}.Build())
			return res.GetIssue(), err
		}, func(i *acquisitionv1.Issue) {
			st.reporting = false
			if i != nil {
				a.openIssue(server, i.GetId(), it.GetName())
			}
		})
	}
	ui.Dialog(bindBool(&st.reporting), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(min(520, a.contentWidth-64)), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("issues.reportTitle", "name", it.GetName())), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true)).Children(func() {
				for i, x := range issueTypes {
					choiceChip(style.T(x.label), st.kind == i, func() {
						st.kind = i
					}).Key(x.label)
				}
			})
			if series {
				ui.Row().Style(mygostyle.Gap(12)).Children(func() {
					for _, f := range []struct {
						label string
						value *float64
					}{{style.T("issues.season"), &st.season}, {style.T("issues.episode"), &st.episode}} {
						ui.Column().Key(f.label).Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.Gap(4)).Children(func() {
							footnote(f.label, false)
							in := ui.NumberInput(bindFloat(f.value), 0, 9999, 1).Style(mygostyle.Width(mygostyle.Fill)).Label(f.label)
							if f.value == &st.episode && st.season == 0 {
								st.episode = 0
								in.Disabled(true)
							}
						})
					}
				})
				footnote(style.T("issues.allNumbers"), false)
			}
			msgSig := bindString(&st.message)
			canSend := func() bool { return strings.TrimSpace(msgSig.Get()) != "" && !st.busy }
			ui.TextArea(msgSig).Placeholder(style.T("issues.message")).AutoFocus().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(112)).Label(style.T("issues.message"))
			if st.err != nil {
				footnote(errorMessage(st.err), true)
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Justify(mygostyle.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					st.reporting = false
					a.dirty()
				})
				ui.PrimaryButton(style.T("issues.send")).Disabled(func() bool { return !canSend() }).OnClick(func() {
					if canSend() {
						send()
						a.dirty()
					}
				})
			})
		})
	})
}

// issueDialog builds an issue: its status, item, numbers and who reported
// it, its comments, a comment added, and resolving, reopening or deleting
// it.
func (a *App) issueDialog() {
	st := &a.issues
	colors := style.Colors()
	server, id := st.server, st.id
	t := load(a, &st.issue, key("issue", server, id, a.generation), func(ctx context.Context) (*acquisitionv1.Issue, error) {
		res, err := a.issueService(server).GetIssue(ctx, acquisitionv1.GetIssueRequest_builder{Id: &id}.Build())
		return res.GetIssue(), err
	})
	i := t.value
	set := func(changed *acquisitionv1.Issue) {
		if changed != nil {
			st.issue.value = changed
		}
	}
	title := style.T("issues.title")
	if i != nil {
		title = joinDetail(issueTypeName(i.GetType()), st.name)
	}
	open := i.GetStatus() == acquisitionv1.IssueStatus_ISSUE_STATUS_OPEN
	w := min(640, a.contentWidth-64)
	ui.Dialog(bindBool(&st.open), func(panel ui.Element) {
		panel.Style(mygostyle.MaxWidth(w + 48))
		ui.Column().Style(mygostyle.Width(w), mygostyle.MaxHeight(640), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			if i != nil {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
					statusBadge(i.GetStatus())
					if st.name != "" {
						linkButton(st.name).OnClick(func() {
							st.open = false
							a.router.Push("/item/" + server + "/" + i.GetItemId())
							a.dirty()
						})
					}
					if n := issueNumbers(i); n != "" {
						secondaryText(n)
					}
					secondaryText(style.T("issues.reportedBy", "name", a.issueUserName(server, i.GetCreatedBy())))
				})
				ui.ScrollView().Style(mygostyle.Shrink(1)).Children(func() {
					ui.Column().Style(mygostyle.Gap(12)).Children(func() {
						for _, m := range i.GetComments() {
							var when string
							if m.HasCreateTime() {
								when = fromNow(m.GetCreateTime().AsTime())
							}
							ui.Column().Key(m.GetId()).Style(mygostyle.Padding(10, 14), mygostyle.Gap(2), mygostyle.Radius(12), mygostyle.Background(style.Color(colors.Fill))).Children(func() {
								footnote(joinDetail(a.issueUserName(server, m.GetUserId()), when), false)
								style.Text(ui.Text(m.GetMessage()), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
							})
						}
					})
				})
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.End)).Children(func() {
					commentSig := bindString(&st.comment)
					ui.TextArea(commentSig).Placeholder(style.T("issues.comment")).Style(mygostyle.Grow(1), mygostyle.Height(56)).Label(style.T("issues.comment"))
					secondaryButton("", style.T("issues.commentSend")).Disabled(func() bool {
						return strings.TrimSpace(commentSig.Get()) == "" || st.busy
					}).OnClick(func() {
						comment := strings.TrimSpace(st.comment)
						if comment == "" || st.busy {
							return
						}
						a.issueAct(func(ctx context.Context, s acquisitionv1connect.IssueServiceClient) (*acquisitionv1.Issue, error) {
							res, err := s.AddComment(ctx, acquisitionv1.AddCommentRequest_builder{Id: &id, Message: &comment}.Build())
							return res.GetIssue(), err
						}, func(changed *acquisitionv1.Issue) {
							st.comment = ""
							set(changed)
						})
						a.dirty()
					})
				})
			}
			for _, err := range []error{t.err, st.err} {
				if err != nil {
					footnote(errorMessage(err), true)
				}
			}
			if st.deleting {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
					style.Text(ui.Text(style.T("issues.confirmDelete")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1))
					linkButton(style.T("action.cancel")).OnClick(func() {
						st.deleting = false
						a.dirty()
					})
					dangerButton(style.T("issues.delete"), st.busy, func() {
						a.issueAct(func(ctx context.Context, s acquisitionv1connect.IssueServiceClient) (*acquisitionv1.Issue, error) {
							_, err := s.DeleteIssue(ctx, acquisitionv1.DeleteIssueRequest_builder{Id: &id}.Build())
							return nil, err
						}, func(*acquisitionv1.Issue) { st.open = false })
					})
				})
				return
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				if i != nil {
					b := ui.ButtonBase().Key("delete").Style(mygostyle.Height(32), mygostyle.Padding(0, 8), mygostyle.Align(mygostyle.Center)).Label(style.T("issues.delete"))
					b.Children(func() {
						style.Text(ui.Text(style.T("issues.delete")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.Danger)))
					})
					b.OnClick(func() {
						st.deleting = true
						a.dirty()
					})
				}
				ui.Box().Style(mygostyle.Grow(1))
				if i != nil {
					label := style.T("issues.reopen")
					if open {
						label = style.T("issues.resolve")
					}
					secondaryButton("", label).Disabled(st.busy).OnClick(func() {
						if st.busy {
							return
						}
						a.issueAct(func(ctx context.Context, s acquisitionv1connect.IssueServiceClient) (*acquisitionv1.Issue, error) {
							if open {
								res, err := s.ResolveIssue(ctx, acquisitionv1.ResolveIssueRequest_builder{Id: &id}.Build())
								return res.GetIssue(), err
							}
							res, err := s.ReopenIssue(ctx, acquisitionv1.ReopenIssueRequest_builder{Id: &id}.Build())
							return res.GetIssue(), err
						}, set)
						a.dirty()
					})
				}
				ui.PrimaryButton(style.T("keys.done")).OnClick(func() {
					st.open = false
					a.dirty()
				})
			})
		})
	})
}

// manageDialog builds what an administrator manages of a discovered
// title, as Seerr's manage panel: its requests, downloads and open
// issues, and the blocklist.
func (a *App) manageDialog(server string, title *acquisitionv1.Title) {
	st := &a.discoverState
	colors := style.Colors()
	item := title.GetItemId()
	blocked := title.GetStatus() == acquisitionv1.MediaStatus_MEDIA_STATUS_BLOCKLISTED
	blockable := title.GetStatus() == acquisitionv1.MediaStatus_MEDIA_STATUS_UNSPECIFIED && len(title.GetRequests()) == 0
	w := min(720, a.contentWidth-64)
	ui.Dialog(bindBool(&st.managing), func(panel ui.Element) {
		panel.Style(mygostyle.MaxWidth(w + 48))
		ui.Column().Style(mygostyle.Width(w), mygostyle.MaxHeight(720), mygostyle.Gap(12)).Children(func() {
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(style.T("discover.manageTitle", "name", title.GetName())), style.Type().Title3).
					Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.Shrink(1))
				linkButton(style.T("keys.done")).OnClick(func() {
					st.managing = false
					a.dirty()
				})
			})
			ui.ScrollView().Style(mygostyle.Shrink(1)).Children(func() {
				ui.Column().Style(mygostyle.Gap(24), mygostyle.Padding(0, 0, 4)).Children(func() {
					users := a.serverUsers(server)
					group("requests", style.T("requests.title"), "", func(g *settingsGroup) {
						for k, r := range title.GetRequests() {
							if k > 0 {
								g.divider()
							}
							ui.Column().Key(r.GetId()).Style(mygostyle.Padding(12, 16)).Children(func() {
								a.requestRow(server, r, true, users[r.GetRequestedBy()])
							})
						}
						if len(title.GetRequests()) == 0 {
							g.note(style.T("discover.noRequests"), false)
						}
					})
					if item == "" {
						return
					}
					if queue := a.itemQueue(&st.manage, server, item).value; len(queue) > 0 {
						group("queue", style.T("downloads.queue"), "", func(g *settingsGroup) {
							a.asItemServer(server, func() {
								for k, d := range queue {
									if k > 0 {
										g.divider()
									}
									ui.Column().Key(d.GetId()).Style(mygostyle.Padding(12, 16), mygostyle.Gap(6)).Children(func() { a.queueRow(d) })
								}
							})
						})
					}
					if issues := a.openIssues(server, item).value; len(issues) > 0 {
						a.issueList(server, issues, style.T("issues.itemTitle"), title.GetName())
					}
					ui.Row().Children(func() {
						linkButton(style.T("discover.openItem")).OnClick(func() {
							st.managing = false
							a.router.Push("/item/" + server + "/" + item)
							a.dirty()
						})
					})
				})
				if !blocked && !blockable {
					return
				}
				footer := style.T("discover.blockFooter")
				if blocked {
					footer = ""
				}
				group("block", "", footer, func(g *settingsGroup) {
					ui.Row().Style(mygostyle.Padding(12, 16)).Children(func() {
						label := style.T("collection.block")
						if blocked {
							label = style.T("collection.unblock")
						}
						act := func() {
							if !st.busy {
								a.blockTitle(server, title, !blocked)
							}
						}
						if blocked {
							smallButton(label, st.busy, act)
						} else {
							dangerButton(label, st.busy, act)
						}
					})
				})
			})
		})
	})
}

// blockTitle blocklists a title, or takes it off the blocklist.
func (a *App) blockTitle(server string, title *acquisitionv1.Title, block bool) {
	st := &a.discoverState
	st.busy, st.err = true, nil
	kind, tmdb := title.GetMediaKind(), title.GetTmdbId()
	go func() {
		svc := a.requestService(server)
		var err error
		if block {
			_, err = svc.BlockTitle(a.ctx, acquisitionv1.BlockTitleRequest_builder{MediaKind: &kind, TmdbId: &tmdb}.Build())
		} else {
			_, err = svc.UnblockTitle(a.ctx, acquisitionv1.UnblockTitleRequest_builder{MediaKind: &kind, TmdbId: &tmdb}.Build())
		}
		a.opts.Update(func() {
			st.busy, st.err = false, err
			st.reload++
		})
	}()
}

// titleItem is the library's item of a discovered title, as reporting a
// problem with it needs.
func titleItem(title *acquisitionv1.Title) *libraryv1.Item {
	kind := libraryv1.ItemKind_ITEM_KIND_MOVIE
	if title.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES {
		kind = libraryv1.ItemKind_ITEM_KIND_SERIES
	}
	return libraryv1.Item_builder{Id: new(title.GetItemId()), Name: new(title.GetName()), Kind: &kind}.Build()
}

// issueFilters are the statuses the settings' Issues show, with their names.
var issueFilters = []struct {
	label    string
	statuses []acquisitionv1.IssueStatus
}{
	{"issues.open", []acquisitionv1.IssueStatus{acquisitionv1.IssueStatus_ISSUE_STATUS_OPEN}},
	{"issues.resolved", []acquisitionv1.IssueStatus{acquisitionv1.IssueStatus_ISSUE_STATUS_RESOLVED}},
	{"issues.all", nil},
}

// issuesSection builds the settings' Issues, as the web UI's: the issues
// reported on the server chosen, the user's own or everyone's for
// administrators, by status, each with its item and opening its dialog.
func (a *App) issuesSection() {
	st := &a.issues
	server := a.chosenServer().GetId()
	sectionHeader(style.T("settings.issues"), style.T("issues.intro"))
	filters := make([]string, len(issueFilters))
	for i, f := range issueFilters {
		filters[i] = style.T(f.label)
	}
	ui.Row().Children(func() {
		choose(style.T("issues.filter"), &st.filter, filters, func(int) {
			st.limit = 0
		})
	})
	limit := max(st.limit, 50)
	statuses := issueFilters[st.filter].statuses
	t := adminTask(a, &st.all, "all-issues", func(ctx context.Context, s string) (*acquisitionv1.ListIssuesResponse, error) {
		return a.issueService(s).ListIssues(ctx, acquisitionv1.ListIssuesRequest_builder{Statuses: statuses, Limit: new(int32(limit))}.Build())
	}, st.filter, limit, st.reload)
	footer := ""
	if t.loaded && t.err == nil {
		footer = style.T("issues.count", "count", int(t.value.GetTotal()))
	}
	issues := t.value.GetIssues()
	group("all-issues", "", footer, func(g *settingsGroup) {
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(issues) == 0:
			g.note(style.T("issues.none"), false)
		}
		for k, i := range issues {
			if k > 0 {
				g.divider()
			}
			a.issueRow(server, i, a.issueItemName(server, i.GetItemId()), true)
		}
		if int(t.value.GetTotal()) > len(issues) {
			g.more(style.T("activity.showMore"), func() {
				st.limit = limit + 50
			})
		}
	})
	a.issueDialogs(server)
}

// issueItemName loads the name of an issue's item.
func (a *App) issueItemName(server, item string) string {
	st := &a.issues
	if st.names == nil {
		st.names = map[string]*task[string]{}
	}
	k := key(server, item)
	t := st.names[k]
	if t == nil {
		t = &task[string]{}
		st.names[k] = t
	}
	return load(a, t, key("issue-item", server, item, a.generation), func(ctx context.Context) (string, error) {
		res, err := a.itemService(server).GetItem(ctx, libraryv1.GetItemRequest_builder{Id: &item}.Build())
		return res.GetItem().GetName(), err
	}).value
}

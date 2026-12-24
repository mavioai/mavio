package app

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// offlineProvider is the provider of remotes' offline downloads, built
// into the server.
const offlineProvider = "dev.mavio.rclone-offline"

// folderDraft is a download client's folder being edited: an added one
// names the client's folder too; one mounted in the client's managed
// container is not edited here.
type folderDraft struct {
	remote, local    string
	added, container bool
}

// folderDrafts are a download client's folders as edited, and the
// response they were drafted from.
type folderDrafts struct {
	from *acquisitionv1.GetDownloadClientPathsResponse
	list []folderDraft
}

func folderDraftsOf(paths []*acquisitionv1.DownloadClientPath) []folderDraft {
	out := make([]folderDraft, len(paths))
	for i, p := range paths {
		out[i] = folderDraft{remote: p.GetRemotePath(), local: p.GetLocalPath(), container: p.GetContainer()}
	}
	return out
}

// serverFolder is the pattern of where the server may read a folder: an
// absolute path or a remote's folder.
var serverFolder = regexp.MustCompile(`^(/|[A-Za-z]:[\\/]|\\\\)|^remote:[^/\\:]+:[^/]?`)

func validServerFolder(s string) bool {
	v := strings.TrimSpace(s)
	return v == "" || serverFolder.MatchString(v)
}

// downloadClientPage builds a download client's page, id being
// "<plugin>/<client>": a link to the plugin that set it up, or the remote
// whose offline downloads it is, and the folders the client puts
// downloads in, with where the server reads each, whether it can, and the
// libraries imports from it hard link to. A container's client takes no
// folders of its own: they are its container's.
func (a *App) downloadClientPage(id string) {
	st := &a.settingsState.admin.acquisition
	pluginID, clientID, _ := strings.Cut(id, "/")
	clients := adminTask(a, &st.clients, "download-clients", func(ctx context.Context, s string) (*acquisitionv1.ListDownloadClientsResponse, error) {
		return a.downloadService(s).ListDownloadClients(ctx, &acquisitionv1.ListDownloadClientsRequest{})
	})
	var client *acquisitionv1.DownloadClient
	for _, x := range clients.value.GetClients() {
		if x.GetPluginId() == pluginID && x.GetId() == clientID {
			client = x
		}
	}
	offline := pluginID == offlineProvider
	readOnly := client.GetContainer() != "" || offline
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(cmpOr(client.GetName(), clientID), style.T("client.message"))
	t := adminTask(a, &st.paths, "client-paths/"+id, func(ctx context.Context, s string) (*acquisitionv1.GetDownloadClientPathsResponse, error) {
		return a.downloadService(s).GetDownloadClientPaths(ctx, acquisitionv1.GetDownloadClientPathsRequest_builder{PluginId: &pluginID, ClientId: &clientID}.Build())
	})
	group("link", "", "", func(g *settingsGroup) {
		if offline {
			g.link("remote", "cloud", mygostyle.RGB(0x30, 0xB0, 0xC7), style.T("client.remote"), clientID, true, func() {
				a.router.Push(storagePath(clientID))
			})
			return
		}
		name := pluginID
		for _, p := range st.plugins.value {
			if m := p.GetManifest(); m.GetId() == pluginID && m.GetName() != "" {
				name = m.GetName()
			}
		}
		g.link("plugin", "plugins", mygostyle.RGB(0x58, 0x56, 0xD6), style.T("client.settings"), name, true, func() {
			a.router.Push(pluginsPath(pluginID, false))
		})
	})
	saved := t.value.GetPaths()
	if t.loaded && (st.folders == nil || st.folders.from != t.value && slices.Equal(st.folders.list, folderDraftsOf(st.folders.from.GetPaths()))) {
		st.folders = &folderDrafts{from: t.value, list: folderDraftsOf(saved)}
	}
	var d []folderDraft
	if st.folders != nil {
		d = st.folders.list
	}
	footer := "client.foldersFooter"
	switch {
	case offline:
		footer = "client.offlineFooter"
	case client.GetContainer() != "":
		footer = "client.containerFooter"
	}
	colors := style.Colors()
	group("folders", style.T("client.folders"), style.T(footer), func(g *settingsGroup) {
		for i := range d {
			x := &d[i]
			var p *acquisitionv1.DownloadClientPath
			if !x.added {
				for _, s := range saved {
					if s.GetRemotePath() == x.remote {
						p = s
					}
				}
			}
			fixed := x.container || readOnly
			unchanged := p != nil && x.local == p.GetLocalPath()
			g.divider()
			ui.Column().Key(fmt.Sprint("folder-", i)).Style(mygostyle.Padding(12, 16), mygostyle.Gap(8)).Children(func() {
				mono := func(s string) ui.Element {
					return style.Text(ui.Text(s), style.Type().Body).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
				}
				if x.added {
					ui.TextInput(bindStringDirty(&x.remote)).Placeholder(style.T("client.clientFolder")).Style(mygostyle.Width(mygostyle.Fill)).Label(style.T("client.clientFolder"))
				} else {
					mono(x.remote)
				}
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					secondaryText("→")
					if fixed {
						mono(x.local).Style(mygostyle.Grow(1))
					} else {
						attrs := []mygostyle.Attr{mygostyle.Grow(1)}
						if !validServerFolder(x.local) {
							attrs = append(attrs, mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Danger)))
						}
						ui.TextInput(bindStringDirty(&x.local)).Placeholder(style.T("client.readAt")).Style(attrs...).Label(style.T("client.serverFolder"))
					}
					if !fixed && (x.added || (p != nil && !p.GetRootFolder())) {
						idx := i
						linkButton(style.T("rules.remove")).OnClick(func() {
							st.folders.list = slices.Delete(slices.Clone(d), idx, idx+1)
							a.dirty()
						})
					}
				})
				if p == nil || !unchanged {
					return
				}
				var parts []string
				if x.container {
					parts = append(parts, style.T("client.containerFolder"))
				}
				if p.GetReadable() {
					how := "client.copies"
					switch {
					case len(p.GetLinkLibraryPaths()) > 0 && p.GetMoves():
						how = "client.moves"
					case len(p.GetLinkLibraryPaths()) > 0:
						how = "client.links"
					case p.GetMoves():
						how = "client.transfers"
					}
					ui.Row().Style(mygostyle.Gap(4), mygostyle.Wrap(true)).Children(func() {
						for _, s := range parts {
							secondaryText(s + " ·")
						}
						style.Text(ui.Text(style.T("client.readable")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Success)))
						style.Text(ui.Text("· "+style.T(how, "paths", strings.Join(p.GetLinkLibraryPaths(), ", "))), style.Type().Footnote).
							Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					})
				} else {
					style.Text(ui.Text(strings.Join(append(parts, p.GetError()), " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)))
				}
				if !fixed && !p.GetReadable() && p.GetSuggestedPath() != "" && x.local == "" {
					suggested := p.GetSuggestedPath()
					smallButton(style.T("client.use", "path", suggested), false, func() {
						x.local = suggested
						a.dirty()
					})
				}
			})
		}
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.value.GetFailure() != "":
			g.note(style.T("client.unreported", "failure", t.value.GetFailure()), true)
		case t.loaded && len(d) == 0:
			g.note(style.T("client.noFolders"), false)
		}
		if st.folders != nil && !readOnly {
			g.addRow(style.T("client.addFolder"), func() {
				st.folders.list = append(slices.Clone(d), folderDraft{added: true})
			})
		}
	})
	if st.folders == nil || readOnly {
		return
	}
	changed := !slices.Equal(d, folderDraftsOf(saved))
	valid := !slices.ContainsFunc(d, func(x folderDraft) bool { return strings.TrimSpace(x.remote) == "" || !validServerFolder(x.local) })
	a.acquisitionSave(style.T("action.save"), changed && valid, changed, func() {
		var paths []*acquisitionv1.DownloadClientPath
		for _, x := range d {
			if !x.container && strings.TrimSpace(x.local) != "" {
				paths = append(paths, acquisitionv1.DownloadClientPath_builder{RemotePath: new(strings.TrimSpace(x.remote)), LocalPath: new(strings.TrimSpace(x.local))}.Build())
			}
		}
		a.acquisitionAction("save", func(ctx context.Context, server string) error {
			_, err := a.downloadService(server).UpdateDownloadClientPaths(ctx, acquisitionv1.UpdateDownloadClientPathsRequest_builder{
				PluginId: &pluginID, ClientId: &clientID, Paths: paths,
			}.Build())
			return err
		}, func() { st.folders = nil })
	})
}

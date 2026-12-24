package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// backupsState is the state of the server's backups.
type backupsState struct {
	list     task[[]*systemv1.Backup]
	creating bool
	busy     bool
	err      error // of making a backup
	// removing is the backup asked to be removed; removeErr why it was
	// not.
	removing   *systemv1.Backup
	confirming bool
	removeErr  error
}

func (a *App) backupService(id string) systemv1connect.BackupServiceClient {
	return systemv1connect.NewBackupServiceClient(a.connectHTTP(), serverURL(id))
}

// backupsSection builds the server's backups, as the web UI's: making
// one, and those made, newest first, to remove.
func (a *App) backupsSection() {
	st := &a.settingsState.admin.backups
	sectionHeader(style.T("settings.backups"), style.T("backups.message"))
	t := adminTask(a, &st.list, "backups", func(ctx context.Context, s string) ([]*systemv1.Backup, error) {
		res, err := a.backupService(s).ListBackups(ctx, &systemv1.ListBackupsRequest{})
		return res.GetBackups(), err
	})
	server := a.chosenServer().GetId()
	group("create", "", style.T("backups.restoreFooter"), func(g *settingsGroup) {
		detail, label := style.T("backups.createDetail"), style.T("backups.createAction")
		if st.creating {
			detail, label = style.T("backups.creating"), "…"
		}
		g.row(style.T("backups.create"), detail, nil, func() {
			smallButton(label, st.creating, func() {
				st.creating, st.err = true, nil
				client := a.backupService(server)
				go func() {
					_, err := client.CreateBackup(a.ctx, &systemv1.CreateBackupRequest{})
					a.opts.Update(func() {
						st.creating, st.err = false, err
						if err == nil {
							a.settingsState.admin.reload++
						}
					})
				}()
			})
		})
		if st.err != nil {
			g.note(errorMessage(st.err), true)
		}
	})
	group("backups", style.T("backups.list"), "", func(g *settingsGroup) {
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(t.value) == 0:
			g.note(style.T("backups.none"), false)
		}
		for _, b := range t.value {
			var parts []string
			if b.HasCreateTime() {
				parts = append(parts, fromNow(b.GetCreateTime().AsTime()))
			}
			parts = append(parts, sizeOf(b.GetSizeBytes()))
			if v := b.GetVersion(); v != "" {
				parts = append(parts, style.T("backups.version", "version", v))
			}
			g.row(b.GetName(), strings.Join(parts, " · "), nil, func() {
				dangerButton(style.T("backups.remove"), st.busy, func() {
					st.removing, st.confirming, st.removeErr = b, true, nil
				}).Key(b.GetName())
			})
		}
	})
	if st.removing == nil {
		return
	}
	message := style.T("backups.removeMessage")
	if st.removeErr != nil {
		message = errorMessage(st.removeErr)
	}
	b := st.removing
	ui.AlertDialog(bindBool(&st.confirming), style.T("backups.removeTitle", "name", b.GetName()), message,
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("backups.remove"), OnClick: func() {
			name := b.GetName()
			st.busy = true
			client := a.backupService(server)
			go func() {
				_, err := client.DeleteBackup(a.ctx, systemv1.DeleteBackupRequest_builder{Name: &name}.Build())
				a.opts.Update(func() {
					st.busy, st.removeErr = false, err
					if err == nil {
						a.settingsState.admin.reload++
					} else {
						// The dialog stays, telling why.
						st.confirming = true
					}
				})
			}()
			a.dirty()
		}},
	)
	if !st.confirming && !st.busy {
		st.removing = nil
	}
}

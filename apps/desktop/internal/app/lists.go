package app

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// moreDialog names a dialog of an item's More menu.
type moreDialog int

const (
	moreNone moreDialog = iota
	morePlayOn
	moreReport
	morePlaylist
	moreCollection
	moreEdit
	moreIdentify
	moreRefresh
	moreImages
	moreRename
	moreDelete
	moreDeleteItem
)

// moreState is the state of an item's More menu's dialogs.
type moreState struct {
	dialog moreDialog
	open   bool // the dialog shows
	// lists are the playlists or collections offered to add to; name is
	// a new one's name or the new name, added the list added to, and
	// addedTo the lists it was added to here, which a second click would
	// add it to again.
	lists   task[[]*libraryv1.Item]
	name    string
	added   string
	addedTo map[string]bool
	busy    bool
	err     error
	// remote is Play On's.
	remote remoteState
	// metadata is the metadata dialogs'.
	metadata metadataState
	// deletePreview is DeleteItem's preview.
	deletePreview task[*libraryv1.GetItemDeletePreviewResponse]
}

func (a *App) playlistService(id string) libraryv1connect.PlaylistServiceClient {
	return libraryv1connect.NewPlaylistServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) collectionService(id string) libraryv1connect.CollectionServiceClient {
	return libraryv1connect.NewCollectionServiceClient(a.connectHTTP(), serverURL(id))
}

// deletable reports whether an administrator can permanently delete an item
// of a kind and its files from storage.
func deletable(kind libraryv1.ItemKind) bool {
	switch kind {
	case libraryv1.ItemKind_ITEM_KIND_MOVIE,
		libraryv1.ItemKind_ITEM_KIND_SERIES,
		libraryv1.ItemKind_ITEM_KIND_SEASON,
		libraryv1.ItemKind_ITEM_KIND_EPISODE,
		libraryv1.ItemKind_ITEM_KIND_JAV,
		libraryv1.ItemKind_ITEM_KIND_VIDEO,
		libraryv1.ItemKind_ITEM_KIND_MUSIC_VIDEO,
		libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM,
		libraryv1.ItemKind_ITEM_KIND_TRACK,
		libraryv1.ItemKind_ITEM_KIND_BOOK,
		libraryv1.ItemKind_ITEM_KIND_AUDIOBOOK:
		return true
	}
	return false
}

// listable reports whether an item of a kind can be put in a playlist or
// a collection.
func listable(kind libraryv1.ItemKind) bool {
	switch kind {
	case libraryv1.ItemKind_ITEM_KIND_PLAYLIST, libraryv1.ItemKind_ITEM_KIND_COLLECTION, libraryv1.ItemKind_ITEM_KIND_FOLDER:
		return false
	}
	return true
}

// moreMenu builds the More button of an item's actions, as the web UI's
// (apps/web/src/screens/lists.tsx): adding the item to a playlist, or for
// administrators to a collection, and renaming or deleting a playlist or
// collection; and the dialogs it opens.
func (a *App) moreMenu(st *detailsState, server string, it *libraryv1.Item) {
	admin := a.isAdmin(server)
	kind := it.GetKind()
	own := kind == libraryv1.ItemKind_ITEM_KIND_PLAYLIST || kind == libraryv1.ItemKind_ITEM_KIND_COLLECTION && admin
	type entry struct {
		dialog moreDialog
		label  string
	}
	// The entries in groups, separated: playing, adding to lists,
	// metadata, reporting, and renaming or deleting a list, the deletion
	// last.
	var groups [][]entry
	add := func(g ...entry) {
		if len(g) > 0 {
			groups = append(groups, g)
		}
	}
	if playable(kind) {
		add(entry{morePlayOn, style.T("remote.playOn")})
	}
	if listable(kind) {
		g := []entry{{morePlaylist, style.T("lists.addToPlaylist")}}
		if admin {
			g = append(g, entry{moreCollection, style.T("lists.addToCollection")})
		}
		add(g...)
	}
	if admin && kind != libraryv1.ItemKind_ITEM_KIND_PLAYLIST {
		g := []entry{{moreEdit, style.T("metadata.edit")}}
		if identifiable(kind) {
			g = append(g, entry{moreIdentify, style.T("metadata.identify")})
		}
		if kind != libraryv1.ItemKind_ITEM_KIND_COLLECTION {
			g = append(g, entry{moreRefresh, style.T("metadata.refresh")})
		}
		add(append(g, entry{moreImages, style.T("metadata.images")})...)
	}
	if reportable(kind) && a.mayReport(server) {
		add(entry{moreReport, style.T("issues.report")})
	}
	if own {
		add(entry{moreRename, style.T("lists.rename")}, entry{moreDelete, style.T("lists.delete")})
	}
	if admin && deletable(kind) {
		add(entry{moreDeleteItem, style.T("item.delete")})
	}
	if len(groups) == 0 {
		return
	}
	m := &st.more
	a.overButton("more", style.T("lists.more"), false).Menu(func(menu *ui.Menu) {
		for i, e := range slices.Concat(groups...) {
			if i > 0 && slices.ContainsFunc(groups, func(g []entry) bool { return g[0] == e }) {
				menu.Separator()
			}
			// Plain names, without the ellipsis some strings end in.
			menu.Item(strings.TrimSuffix(e.label, "…")).OnClick(func() {
				if e.dialog == moreReport {
					a.report(it)
					a.dirty()
					return
				}
				*m = moreState{dialog: e.dialog, open: true, remote: remoteState{open: true, volume: 100}}
				switch e.dialog {
				case moreRename:
					m.name = it.GetName()
				case moreEdit:
					m.metadata.before, m.metadata.form = formOf(it), formOf(it)
				case moreIdentify:
					m.metadata.name, m.metadata.year = it.GetName(), numberOf(it.GetProductionYear())
					m.metadata.query = m.metadata.name + "\x00" + m.metadata.year
				}
				a.dirty()
			})
		}
	})
	if !m.open {
		m.dialog = moreNone
		return
	}
	switch m.dialog {
	case morePlayOn:
		a.playOnDialog(&m.remote, server, it)
		m.open = m.remote.open
	case morePlaylist, moreCollection:
		a.addListDialog(m, server, it)
	case moreEdit:
		a.editDialog(m, server, it)
	case moreIdentify:
		a.identifyDialog(m, server, it)
	case moreRefresh:
		a.refreshDialog(m, server, it)
	case moreImages:
		a.imagesDialog(m, server, it)
	case moreRename:
		a.renameDialog(m, server, it)
	case moreDelete:
		a.deleteListDialog(m, server, it)
	case moreDeleteItem:
		a.deleteItemDialog(m, server, it)
	}
}

// markAdded records that the item was added to the list id here.
func (m *moreState) markAdded(id string) {
	if m.addedTo == nil {
		m.addedTo = map[string]bool{}
	}
	m.addedTo[id] = true
}

// addListDialog builds the dialog adding the item to a playlist or
// collection, or to a new one.
func (a *App) addListDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	playlist := m.dialog == morePlaylist
	lists := load(a, &m.lists, key("lists", server, playlist, a.generation), func(ctx context.Context) ([]*libraryv1.Item, error) {
		if playlist {
			res, err := a.playlistService(server).ListPlaylists(ctx, &libraryv1.ListPlaylistsRequest{})
			return res.GetPlaylists(), err
		}
		res, err := a.itemService(server).ListItems(ctx, libraryv1.ListItemsRequest_builder{
			Kinds: []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_COLLECTION},
			Sort:  []*libraryv1.SortSpec{libraryv1.SortSpec_builder{Field: new(libraryv1.SortField_SORT_FIELD_NAME)}.Build()},
		}.Build())
		return res.GetItems(), err
	})
	title, icon, placeholder := style.T("lists.addToCollection"), "collections", style.T("lists.newCollection")
	if playlist {
		title, icon, placeholder = style.T("lists.addToPlaylist"), "playlists", style.T("lists.newPlaylist")
	}
	add := func(id, name string) {
		m.busy, m.err = true, nil
		a.dirty()
		go func() {
			var err error
			if playlist {
				_, err = a.playlistService(server).AddToPlaylist(a.ctx, libraryv1.AddToPlaylistRequest_builder{Id: &id, ItemIds: []string{it.GetId()}}.Build())
			} else {
				_, err = a.collectionService(server).AddToCollection(a.ctx, libraryv1.AddToCollectionRequest_builder{Id: &id, ItemIds: []string{it.GetId()}}.Build())
			}
			a.opts.Update(func() {
				m.busy, m.err = false, err
				if err == nil {
					m.added = name
					m.markAdded(id)
				}
			})
		}()
	}
	create := func(name string) {
		m.busy, m.err = true, nil
		a.dirty()
		go func() {
			var (
				created *libraryv1.Item
				err     error
			)
			if playlist {
				var res *libraryv1.CreatePlaylistResponse
				res, err = a.playlistService(server).CreatePlaylist(a.ctx, libraryv1.CreatePlaylistRequest_builder{Name: &name, ItemIds: []string{it.GetId()}}.Build())
				created = res.GetPlaylist()
			} else {
				var res *libraryv1.CreateCollectionResponse
				res, err = a.collectionService(server).CreateCollection(a.ctx, libraryv1.CreateCollectionRequest_builder{Name: &name, ItemIds: []string{it.GetId()}}.Build())
				created = res.GetCollection()
			}
			a.opts.Update(func() {
				m.busy, m.err = false, err
				if err == nil {
					m.added, m.name = name, ""
					m.lists.key = ""
					if created.GetId() != "" {
						m.markAdded(created.GetId())
					}
				}
			})
		}()
	}
	ui.Dialog(bindBool(&m.open), func(_ ui.Element) {
		ui.Column().Style(s.Width(440), s.MaxHeight(600), s.Gap(12)).Children(func() {
			style.Text(ui.Text(title), style.Type().Title3).Style(s.TextColor(style.Color(colors.TextPrimary)))
			note := it.GetName()
			if m.added != "" {
				note = style.T("lists.added", "name", it.GetName(), "list", m.added)
			}
			style.Text(ui.Text(note), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)))
			ui.ScrollView().Style(s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					for _, l := range lists.value {
						b := ui.ButtonBase().Key(l.GetId()).Label(l.GetName()).Disabled(m.busy || m.addedTo[l.GetId()])
						attrs := []s.Attr{s.MinHeight(44), s.Padding(0, 12), s.Gap(12), s.Radius(8), s.Align(s.Center), s.Cursor(s.CursorPointer)}
						if a.tvFocus(b, false) {
							attrs = append(attrs, s.Background(style.Color(colors.Fill)))
						} else if !m.addedTo[l.GetId()] {
							attrs = append(attrs, s.Hover(s.Background(style.Color(colors.Fill))))
						}
						b.Style(attrs...)
						b.Children(func() {
							ui.Icon(style.Icon(icon, false)).Style(s.Width(18), s.Height(18), s.TextColor(style.Color(colors.TextSecondary)))
							style.Text(ui.Text(l.GetName()), style.Type().Body).Style(s.TextColor(style.Color(colors.TextPrimary)), s.SingleLine(true), s.Grow(1))
							if m.addedTo[l.GetId()] {
								ui.Icon(style.Icon("check", false)).Style(s.Width(16), s.Height(16), s.TextColor(style.Color(colors.Accent)))
							}
						})
						b.OnClick(func() {
							if !m.busy && !m.addedTo[l.GetId()] {
								add(l.GetId(), l.GetName())
							}
						})
					}
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				nameSig := bindString(&m.name)
				canCreate := func() bool { n := len(nameSig.Get()); return n > 0 && n <= 200 && !m.busy }
				ui.TextInput(nameSig).Placeholder(placeholder).OnSubmit(func() {
					if canCreate() {
						create(m.name)
					}
				}).Style(s.Grow(1)).Label(placeholder)
				secondaryButton("", style.T("lists.create")).Disabled(func() bool { return !canCreate() }).OnClick(func() {
					if canCreate() {
						create(m.name)
					}
				})
			})
			if err := m.err; err != nil {
				style.Text(ui.Text(errorMessage(err)), style.Type().Footnote).Style(s.TextColor(style.Color(colors.Danger)))
			} else if err := lists.err; err != nil {
				style.Text(ui.Text(errorMessage(err)), style.Type().Footnote).Style(s.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				ui.PrimaryButton(style.T("keys.done")).OnClick(func() {
					m.open = false
					a.dirty()
				})
			})
		})
	})
}

// renameDialog builds the dialog renaming a playlist or collection.
func (a *App) renameDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	save := func() {
		id, name := it.GetId(), m.name
		m.busy, m.err = true, nil
		a.dirty()
		go func() {
			var err error
			if it.GetKind() == libraryv1.ItemKind_ITEM_KIND_PLAYLIST {
				_, err = a.playlistService(server).UpdatePlaylist(a.ctx, libraryv1.UpdatePlaylistRequest_builder{Id: &id, Name: &name}.Build())
			} else {
				_, err = a.collectionService(server).UpdateCollection(a.ctx, libraryv1.UpdateCollectionRequest_builder{Id: &id, Name: &name}.Build())
			}
			a.opts.Update(func() {
				m.busy, m.err = false, err
				if err == nil {
					m.open = false
					a.generation++
				}
			})
		}()
	}
	ui.Dialog(bindBool(&m.open), func(_ ui.Element) {
		ui.Column().Style(s.Width(400), s.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("lists.rename")), style.Type().Title3).Style(s.TextColor(style.Color(colors.TextPrimary)))
			nameSig := bindString(&m.name)
			canSave := func() bool { n := len(nameSig.Get()); return n > 0 && n <= 200 && !m.busy }
			ui.TextInput(nameSig).OnSubmit(func() {
				if canSave() {
					save()
				}
			}).Label(style.T("lists.name")).AutoFocus()
			if m.err != nil {
				style.Text(ui.Text(errorMessage(m.err)), style.Type().Footnote).Style(s.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					m.open = false
					a.dirty()
				})
				ui.PrimaryButton(style.T("lists.save")).Disabled(func() bool { return !canSave() }).OnClick(func() {
					if canSave() {
						save()
					}
				})
			})
		})
	})
}

// deleteListDialog builds the dialog asking before deleting a playlist or
// collection, whose page is then left for its library.
func (a *App) deleteListDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	playlist := it.GetKind() == libraryv1.ItemKind_ITEM_KIND_PLAYLIST
	detail := style.T("lists.deleteCollection")
	if playlist {
		detail = style.T("lists.deletePlaylist")
	}
	ui.Dialog(bindBool(&m.open), func(_ ui.Element) {
		ui.Column().Style(s.Width(400), s.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("lists.deleteTitle", "name", it.GetName())), style.Type().Title3).Style(s.TextColor(style.Color(colors.TextPrimary)))
			style.Text(ui.Text(detail), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)))
			if m.err != nil {
				style.Text(ui.Text(errorMessage(m.err)), style.Type().Footnote).Style(s.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					m.open = false
					a.dirty()
				})
				destructiveButton(style.T("lists.delete")).Disabled(m.busy).OnClick(func() {
					if m.busy {
						return
					}
					id := it.GetId()
					m.busy, m.err = true, nil
					a.dirty()
					go func() {
						var err error
						if playlist {
							_, err = a.playlistService(server).DeletePlaylist(a.ctx, libraryv1.DeletePlaylistRequest_builder{Id: &id}.Build())
						} else {
							_, err = a.collectionService(server).DeleteCollection(a.ctx, libraryv1.DeleteCollectionRequest_builder{Id: &id}.Build())
						}
						a.opts.Update(func() {
							m.busy, m.err = false, err
							if err != nil {
								return
							}
							m.open = false
							a.generation++
							if lib := it.GetLibraryId(); lib != "" {
								a.router.Replace("/library/" + server + "/" + lib)
							} else {
								a.router.Replace("/libraries")
							}
						})
					}()
				})
			})
		})
	})
}

// deleteItemDialog builds the dialog confirming permanent deletion of a
// library item and its storage files, showing a preview first.
func (a *App) deleteItemDialog(m *moreState, server string, it *libraryv1.Item) {
	colors := style.Colors()
	id := it.GetId()
	preview := load(a, &m.deletePreview, key("delete-preview", server, id, a.generation), func(ctx context.Context) (*libraryv1.GetItemDeletePreviewResponse, error) {
		return a.itemService(server).GetItemDeletePreview(ctx, libraryv1.GetItemDeletePreviewRequest_builder{ItemId: &id}.Build())
	})
	ui.Dialog(bindBool(&m.open), func(_ ui.Element) {
		ui.Column().Style(s.Width(440), s.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("item.deleteTitle", "name", it.GetName())), style.Type().Title3).Style(s.TextColor(style.Color(colors.TextPrimary)))
			style.Text(ui.Text(style.T("item.deleteWarning")), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)))
			if preview.err != nil {
				style.Text(ui.Text(errorMessage(preview.err)), style.Type().Footnote).Style(s.TextColor(style.Color(colors.Danger)))
			}
			if p := preview.value; p != nil {
				style.Text(ui.Text(style.T("item.deleteSummary", "files", p.GetFileCount(), "size", sizeOf(p.GetTotalSize()))), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextPrimary)))
				if p.GetCloud() {
					style.Text(ui.Text(style.T("item.deleteCloudWarning")), style.Type().Footnote).Style(s.TextColor(style.Color(colors.Warning)))
				}
				if p.GetRemovesFolder() {
					style.Text(ui.Text(style.T("item.deleteFolderNote")), style.Type().Footnote).Style(s.TextColor(style.Color(colors.TextSecondary)))
				}
				if p.GetDescendantCount() > 0 {
					style.Text(ui.Text(style.T("item.deleteDescendantsNote", "count", p.GetDescendantCount())), style.Type().Footnote).Style(s.TextColor(style.Color(colors.TextSecondary)))
				}
			}
			if m.err != nil {
				style.Text(ui.Text(errorMessage(m.err)), style.Type().Footnote).Style(s.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).Disabled(m.busy).OnClick(func() {
					m.open = false
					a.dirty()
				})
				destructiveButton(style.T("item.deleteAction")).Disabled(m.busy).OnClick(func() {
					if m.busy {
						return
					}
					m.busy, m.err = true, nil
					a.dirty()
					go func() {
						_, err := a.itemService(server).DeleteItem(a.ctx, libraryv1.DeleteItemRequest_builder{ItemId: &id}.Build())
						a.opts.Update(func() {
							m.busy, m.err = false, err
							if err != nil {
								return
							}
							m.open = false
							a.generation++
							if parent := it.GetParentId(); parent != "" {
								a.router.Replace("/item/" + server + "/" + parent)
							} else if lib := it.GetLibraryId(); lib != "" {
								a.router.Replace("/library/" + server + "/" + lib)
							} else {
								a.router.Replace("/libraries")
							}
						})
					}()
				})
			})
		})
	})
}

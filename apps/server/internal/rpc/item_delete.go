package rpc

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

// folderRemover is implemented by storage backends that can purge a
// directory tree directly (such as rclone.Storage via operations/purge).
type folderRemover interface {
	RemoveAll(ctx context.Context, name string) error
}

// deletePlan describes the storage paths and database items that DeleteItem
// will remove for a target item.
type deletePlan struct {
	item            core.Item
	lib             core.Library
	deletingIDs     map[core.ID]struct{}
	folders         []string // full library paths (local or remote:) of exclusive folders to purge
	files           []string // full library paths of individual files not inside any planned folder
	fileCount       int
	totalSize       int64
	cloud           bool
	descendantCount int
}

// deletableItemKind reports whether an item kind represents a library media
// resource or container that can be permanently deleted via DeleteItem.
func deletableItemKind(k core.ItemKind) bool {
	switch k {
	case core.KindCollection, core.KindPlaylist, core.KindFolder:
		return false
	default:
		return true
	}
}

// containerItemKind reports whether an item's own Path is a directory whose
// subtree holds its descendants.
func containerItemKind(k core.ItemKind) bool {
	switch k {
	case core.KindSeries, core.KindSeason, core.KindMusicArtist, core.KindMusicAlbum, core.KindPhotoAlbum:
		return true
	default:
		return false
	}
}

// standaloneWorkKind reports whether a leaf media item typically owns its
// parent folder (e.g. "Movie (2020)/Movie.mkv" or "ATID-555/ATID-555.mp4").
func standaloneWorkKind(k core.ItemKind) bool {
	switch k {
	case core.KindMovie, core.KindJAV, core.KindVideo, core.KindMusicVideo, core.KindAudioBook, core.KindBook:
		return true
	default:
		return false
	}
}

// GetItemDeletePreview returns the storage paths, file count, size, and
// descendant count that DeleteItem will permanently remove.
func (s *ItemService) GetItemDeletePreview(ctx context.Context, req *libraryv1.GetItemDeletePreviewRequest) (*libraryv1.GetItemDeletePreviewResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	plan, err := s.buildDeletePlan(ctx, req.GetItemId())
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(plan.folders)+len(plan.files))
	paths = append(paths, plan.folders...)
	paths = append(paths, plan.files...)
	removesFolder := len(plan.folders) > 0
	fileCount := int32(plan.fileCount)
	descendants := int32(plan.descendantCount)
	return libraryv1.GetItemDeletePreviewResponse_builder{
		Paths:           paths,
		FileCount:       &fileCount,
		TotalSize:       &plan.totalSize,
		RemovesFolder:   &removesFolder,
		Cloud:           &plan.cloud,
		DescendantCount: &descendants,
	}.Build(), nil
}

// DeleteItem permanently deletes an item's media files (and its dedicated
// folder when exclusive to the item) from storage, then removes the item
// and its descendants from the library database.
func (s *ItemService) DeleteItem(ctx context.Context, req *libraryv1.DeleteItemRequest) (*libraryv1.DeleteItemResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	plan, err := s.buildDeletePlan(ctx, req.GetItemId())
	if err != nil {
		return nil, err
	}
	deletedFolders, deletedFiles, err := s.executeStorageDelete(ctx, plan)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("delete files from storage: %w", err))
	}
	// Remove any acquisition wanted record so the deleted work is not
	// automatically re-downloaded later.
	if err := s.store.Wanted().Delete(ctx, plan.item.ID); err != nil && !errors.Is(err, core.ErrNotFound) {
		slog.WarnContext(ctx, "delete wanted record after item deletion", "item", plan.item.ID, "err", err)
	}
	if err := s.store.Items().Delete(ctx, plan.item.ID); err != nil {
		return nil, connectError(ctx, err)
	}
	slog.InfoContext(ctx, "permanently deleted library item",
		"item", plan.item.ID,
		"name", plan.item.Name,
		"kind", plan.item.Kind,
		"deleted_folders", deletedFolders,
		"deleted_files", deletedFiles,
		"descendants", plan.descendantCount,
	)
	df := int32(deletedFiles)
	dd := int32(deletedFolders)
	return libraryv1.DeleteItemResponse_builder{
		DeletedFiles:   &df,
		DeletedFolders: &dd,
	}.Build(), nil
}

// buildDeletePlan computes the exact set of exclusive folders and individual
// files to delete for itemID, ensuring no sibling item's files are touched.
func (s *ItemService) buildDeletePlan(ctx context.Context, rawID string) (*deletePlan, error) {
	id, err := core.ParseID(rawID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid item_id: %w", err))
	}
	it, err := s.store.Items().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if !deletableItemKind(it.Kind) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("item kind %s cannot be deleted with DeleteItem", it.Kind))
	}
	lib, err := s.store.Libraries().Get(ctx, it.LibraryID)
	if err != nil {
		return nil, connectError(ctx, err)
	}

	// Stream all items in this library once so we can find every descendant
	// of `it` and verify folder exclusivity against all non-deleting items.
	var allItems []core.Item
	byID := make(map[core.ID]core.Item)
	for cur, walkErr := range s.store.Items().Walk(ctx, core.ItemQuery{LibraryIDs: []core.ID{it.LibraryID}}) {
		if walkErr != nil {
			return nil, connectError(ctx, walkErr)
		}
		allItems = append(allItems, cur)
		byID[cur.ID] = cur
	}
	deletingIDs := map[core.ID]struct{}{it.ID: {}}
	isDescendant := func(cur core.Item) bool {
		seen := map[core.ID]struct{}{}
		pid := cur.ParentID
		for !pid.IsZero() {
			if pid == it.ID {
				return true
			}
			if _, loop := seen[pid]; loop {
				return false
			}
			seen[pid] = struct{}{}
			parent, ok := byID[pid]
			if !ok {
				return false
			}
			pid = parent.ParentID
		}
		return false
	}
	for _, cur := range allItems {
		if cur.ID != it.ID && isDescendant(cur) {
			deletingIDs[cur.ID] = struct{}{}
		}
	}

	// Collect all paths owned by other (non-deleting) items in this library.
	otherPaths := make([]string, 0, len(allItems))
	for _, cur := range allItems {
		if _, del := deletingIDs[cur.ID]; del {
			continue
		}
		if cur.Path != "" {
			otherPaths = append(otherPaths, cur.Path)
		}
	}

	// Collect every media file, external subtitle, extra file, and local
	// artwork belonging to the deleting items.
	fileSet := map[string]struct{}{}
	addFile := func(p string) {
		if p == "" {
			return
		}
		if _, _, ok := library.RootOf(lib.Paths, p); ok {
			fileSet[p] = struct{}{}
		}
	}

	var totalSize int64
	candidateFolders := map[string]struct{}{}
	if containerItemKind(it.Kind) && it.Path != "" {
		candidateFolders[it.Path] = struct{}{}
	}

	for delID := range deletingIDs {
		sources, err := s.store.MediaSources().ListForItem(ctx, delID)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		for _, src := range sources {
			addFile(src.Path)
			totalSize += src.Size
			for _, st := range src.Streams {
				if st.ExternalPath != "" {
					addFile(st.ExternalPath)
				}
			}
			if standaloneWorkKind(it.Kind) && src.Path != "" {
				if dir := parentDir(src.Path); dir != "" {
					candidateFolders[dir] = struct{}{}
				}
			}
		}
		extras, err := s.store.ExtraFiles().List(ctx, delID)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		for _, ex := range extras {
			addFile(ex.Path)
		}
		images, err := s.store.Images().ListForOwner(ctx, delID)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		for _, img := range images {
			addFile(img.Path)
		}
	}

	// Filter candidate folders: must be strictly below a library root and
	// must not contain any non-deleting item.
	var folders []string
	for dir := range candidateFolders {
		if !strictlyUnderRoot(lib.Paths, dir) {
			continue
		}
		if folderHasOther(dir, otherPaths) {
			continue
		}
		folders = append(folders, dir)
	}
	slices.Sort(folders)
	// Deduplicate nested folders (keep only the outermost folder).
	var topFolders []string
	for _, f := range folders {
		if len(topFolders) > 0 && pathUnder(f, topFolders[len(topFolders)-1]) {
			continue
		}
		topFolders = append(topFolders, f)
	}

	// Keep individual files that are not already covered by a top folder.
	var files []string
	for f := range fileSet {
		covered := false
		for _, dir := range topFolders {
			if pathUnder(f, dir) {
				covered = true
				break
			}
		}
		if !covered {
			files = append(files, f)
		}
	}
	slices.Sort(files)

	cloud := slices.ContainsFunc(lib.Paths, core.IsRemotePath)
	return &deletePlan{
		item:            it,
		lib:             lib,
		deletingIDs:     deletingIDs,
		folders:         topFolders,
		files:           files,
		fileCount:       len(fileSet),
		totalSize:       totalSize,
		cloud:           cloud,
		descendantCount: len(deletingIDs) - 1,
	}, nil
}

// executeStorageDelete removes every planned folder and file from its
// library storage, returning counts of deleted folders and files.
func (s *ItemService) executeStorageDelete(ctx context.Context, plan *deletePlan) (deletedFolders, deletedFiles int, err error) {
	opened := map[string]core.Storage{}
	defer func() {
		for _, st := range opened {
			_ = st.Close()
		}
	}()
	openRoot := func(root string) (core.Storage, error) {
		if st, ok := opened[root]; ok {
			return st, nil
		}
		st, err := s.Storages.Open(ctx, root)
		if err != nil {
			return nil, err
		}
		opened[root] = st
		return st, nil
	}

	for _, folder := range plan.folders {
		root, rel, ok := library.RootOf(plan.lib.Paths, folder)
		if !ok || rel == "" || rel == "." {
			return deletedFolders, deletedFiles, fmt.Errorf("refusing to delete library root %q", folder)
		}
		st, err := openRoot(root)
		if err != nil {
			return deletedFolders, deletedFiles, err
		}
		if err := removeAllFromStorage(ctx, st, rel); err != nil {
			return deletedFolders, deletedFiles, err
		}
		deletedFolders++
	}

	for _, file := range plan.files {
		root, rel, ok := library.RootOf(plan.lib.Paths, file)
		if !ok || rel == "" || rel == "." {
			continue
		}
		st, err := openRoot(root)
		if err != nil {
			return deletedFolders, deletedFiles, err
		}
		if err := st.Remove(ctx, rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return deletedFolders, deletedFiles, err
		}
		deletedFiles++
	}
	return deletedFolders, deletedFiles, nil
}

// removeAllFromStorage removes a directory tree (or file) on any core.Storage.
// Uses folderRemover.RemoveAll when supported (rclone operations/purge), else
// walks bottom-up with ReadDir and Remove (confined by os.Root on local disk).
func removeAllFromStorage(ctx context.Context, st core.Storage, rel string) error {
	if fr, ok := st.(folderRemover); ok {
		return fr.RemoveAll(ctx, rel)
	}
	info, err := st.Stat(ctx, rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		err := st.Remove(ctx, rel)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	entries, err := st.ReadDir(ctx, rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		child := path.Join(rel, e.Name())
		if e.IsDir() {
			if err := removeAllFromStorage(ctx, st, child); err != nil {
				return err
			}
		} else {
			if err := st.Remove(ctx, child); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	err = st.Remove(ctx, rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// parentDir returns the parent directory of a slash-separated local or
// remote: path, or "" if p has no parent.
func parentDir(p string) string {
	if remote, rest, ok := core.SplitRemotePath(p); ok {
		d := path.Dir(strings.TrimSuffix(rest, "/"))
		if d == "." || d == "/" || d == "" {
			return ""
		}
		return core.RemoteScheme + remote + ":" + d
	}
	d := path.Dir(strings.TrimSuffix(p, "/"))
	if d == "." || d == "/" || d == "" {
		return ""
	}
	return d
}

// strictlyUnderRoot reports whether p is strictly inside one of roots (never
// equal to a root itself).
func strictlyUnderRoot(roots []string, p string) bool {
	_, rel, ok := library.RootOf(roots, p)
	return ok && rel != "" && rel != "."
}

// pathUnder reports whether p equals dir or lies underneath dir.
func pathUnder(p, dir string) bool {
	dir = strings.TrimSuffix(dir, "/")
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// folderHasOther reports whether any path in others lies at or under dir,
// or is an ancestor of dir (which is safe to ignore).
func folderHasOther(dir string, others []string) bool {
	for _, o := range others {
		if pathUnder(o, dir) {
			return true
		}
	}
	return false
}

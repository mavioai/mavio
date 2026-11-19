package library

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
)

// resolveJAV resolves a folder of a JAV library (docs/jav.md §7). Folders
// are never items: each video file is read for its code, and the files of
// one code in the folder become one work, its versions told apart by their
// variants and its parts joined when they make one release. Files without
// a code JAV covers are ignored, only counted. The scan joins a work's
// files across folders by its code key.
func (r *Resolver) resolveJAV(scope Scope, dir string, entries []Entry, l Lister) (Result, error) {
	files, dirs := split(entries)
	var res Result
	type file struct {
		path  string
		code  jav.Code
		hints jav.Hints
	}
	groups := map[string][]file{}
	var keys []string
	for _, f := range files {
		if !r.Parser.IsVideoFile(f.Path) || sampleName.MatchString(f.Name()) {
			continue
		}
		if v, ok := r.Parser.ResolveVideo(f.Path, false, false, dir); ok && v.Extra != "" {
			continue // the works' extras, found below
		}
		c, hints, ok := jav.FromFilename(f.Name())
		if ok {
			c.System = jav.Classify(c, jav.Evidence{Paths: append(strings.Split(strings.TrimPrefix(dir, scope.Root), "/"), f.Name())})
		}
		if !ok || c.System == core.JAVSystemNone {
			res.Ignored++
			continue
		}
		if _, seen := groups[c.Key]; !seen {
			keys = append(keys, c.Key)
		}
		groups[c.Key] = append(groups[c.Key], file{f.Path, c, hints})
	}
	slices.Sort(keys)
	for _, key := range keys {
		group := groups[key]
		slices.SortFunc(group, func(a, b file) int { return strings.Compare(a.path, b.path) })
		// Files of one variant are the parts of one version when they make
		// one release, else versions of their own.
		var versions []Version
		for len(group) > 0 {
			variant := group[0].hints.Variant
			var same, rest []file
			for _, f := range group {
				if f.hints.Variant == variant {
					same = append(same, f)
				} else {
					rest = append(rest, f)
				}
			}
			group = rest
			parts := make([]jav.PartFile, len(same))
			for i, f := range same {
				parts[i] = jav.PartFile{Name: path.Base(f.path), Code: f.code.Display}
			}
			if order := jav.OrderParts(parts); len(same) > 1 && order != nil {
				v := Version{Path: same[order[0]].path, Variant: variant}
				for _, i := range order[1:] {
					v.Parts = append(v.Parts, same[i].path)
				}
				versions = append(versions, v)
				continue
			}
			for _, f := range same {
				versions = append(versions, Version{Path: f.path, Variant: variant})
			}
		}
		c := groups[key][0].code
		first := versions[0]
		n := Node{
			Kind: core.KindJAV, Path: first.Path, Name: c.Display, Parts: first.Parts, Variant: first.Variant,
			Versions: versions[1:], Code: c.Display, CodeKey: c.Key, JAVSystem: c.System, InMixedFolder: true,
		}
		extras, err := r.Extras(n, false, entries, l)
		if err != nil {
			return res, err
		}
		n.Extras = extras
		res.Items = append(res.Items, n)
	}
	for _, d := range dirs {
		if _, extras := r.extrasFolderKind(d.Name()); !extras {
			res.Subfolders = append(res.Subfolders, Subfolder{Path: d.Path, Scope: Scope{Kind: scope.Kind, Root: scope.Root}})
		}
	}
	return res, nil
}

// dropGoneVersions drops the versions of JAV works whose files left the
// folder dir, given its entries before and now, when the works' own paths
// are in other folders: their folders, unchanged, are not saved again, so
// nothing else would see that the files went (docs/jav.md §7).
func (sc *scan) dropGoneVersions(ctx context.Context, dir string, before, now []core.FolderEntry) error {
	here := make(map[string]bool, len(now))
	for _, e := range now {
		here[e.Name] = true
	}
	for _, e := range before {
		if e.IsDir || here[e.Name] {
			continue
		}
		c, _, ok := jav.FromFilename(e.Name)
		if !ok {
			continue
		}
		file := path.Join(dir, e.Name)
		err := sc.Store.InTx(ctx, func(tx core.Store) error {
			it, err := tx.Items().GetByCode(ctx, sc.lib.ID, c.Key)
			if errors.Is(err, core.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if path.Dir(it.Path) == dir {
				// Saved with the folder, or missing with its file.
				return nil
			}
			srcs, err := tx.MediaSources().ListForItem(ctx, it.ID)
			if err != nil {
				return err
			}
			kept := slices.DeleteFunc(slices.Clone(srcs), func(s core.MediaSource) bool {
				return s.Path == file || slices.Contains(s.Parts, file)
			})
			if len(kept) == len(srcs) || len(kept) == 0 {
				return nil
			}
			return tx.MediaSources().Replace(ctx, it.ID, kept)
		})
		if err != nil {
			return fmt.Errorf("drop the version %s: %w", file, err)
		}
	}
	return nil
}

package library

import (
	"path"
	"strings"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/naming"
)

// resolveMusic resolves a folder of a music library: a folder with audio
// files, directly or in disc folders such as "CD1", is an album; a folder
// of albums is an artist.
func (r *Resolver) resolveMusic(scope Scope, dir string, entries []Entry, l Lister) (Result, error) {
	files, dirs := split(entries)
	var res Result
	tracks := r.tracks(files)
	top := dir == scope.Root
	var discs, others []Entry
	for _, d := range dirs {
		_, isDisc := naming.ParseDiscNumber(d.Name())
		if r.Parser.IsMultiPartAlbum(d.Path) || isDisc {
			discs = append(discs, d)
		} else {
			others = append(others, d)
		}
	}
	descend := func(c Container) {
		for _, d := range others {
			res.Subfolders = append(res.Subfolders, Subfolder{d.Path, Scope{Kind: scope.Kind, Root: scope.Root, Parent: c, ParentPath: dir}})
		}
	}
	// Library root and dedicated "_Singles" folders hold standalone tracks
	// without synthesizing a single-track album container.
	if top || strings.EqualFold(path.Base(dir), "_Singles") {
		res.Items = tracks
		descend(InFolder)
		return res, nil
	}
	// If a top-level folder (not inside an artist yet) has album subfolders
	// alongside stray loose tracks (and no disc subfolders), keep it as an
	// Artist container so child albums keep their Artist parent.
	if scope.Parent == InFolder && l != nil && len(discs) == 0 && len(others) > 0 {
		for _, d := range others {
			sub, err := l.List(d.Path)
			if err != nil {
				return res, err
			}
			subFiles, subDirs := split(sub)
			hasDiscs := false
			for _, s := range subDirs {
				_, isDisc := naming.ParseDiscNumber(s.Name())
				hasDiscs = hasDiscs || r.Parser.IsMultiPartAlbum(s.Path) || isDisc
			}
			if len(r.tracks(subFiles)) > 0 || hasDiscs {
				artist := Node{Kind: core.KindMusicArtist, Path: dir, Name: path.Base(dir)}
				res.Item = &artist
				res.Items = tracks
				descend(InMusicArtist)
				return res, nil
			}
		}
	}
	if len(tracks) > 0 || len(discs) > 0 {
		folderInfo := naming.ParseMusicAlbumFolder(path.Base(dir))
		albumName := folderInfo.Name
		if albumName == "" {
			albumName = path.Base(dir)
		}
		album := Node{Kind: core.KindMusicAlbum, Path: dir, Name: albumName, Year: folderInfo.Year}
		res.Item = &album
		res.Items = tracks
		for i, d := range discs {
			if l == nil {
				break
			}
			sub, err := l.List(d.Path)
			if err != nil {
				return res, err
			}
			subFiles, _ := split(sub)
			disc := i + 1
			if n, ok := naming.ParseDiscNumber(d.Name()); ok && n > 0 {
				disc = n
			}
			for _, t := range r.tracks(subFiles) {
				dCopy := disc
				t.ParentIndex = &dCopy
				res.Items = append(res.Items, t)
			}
		}
		descend(InFolder)
		return res, nil
	}
	descend(InFolder)
	return res, nil
}

// tracks makes a track of every audio file; cue sheets are not tracks.
func (r *Resolver) tracks(files []Entry) []Node {
	var nodes []Node
	for _, f := range files {
		if !r.Parser.IsAudioFile(f.Path) || strings.EqualFold(path.Ext(f.Path), ".cue") {
			continue
		}
		parsed := naming.ParseMusicTrack(path.Base(f.Path))
		name := parsed.Title
		if name == "" {
			name = fileNameWithoutExt(f.Path)
		}
		n := Node{
			Kind:          core.KindTrack,
			Path:          f.Path,
			Name:          name,
			Index:         parsed.TrackNumber,
			ParentIndex:   parsed.DiscNumber,
			InMixedFolder: true,
		}
		nodes = append(nodes, n)
	}
	return nodes
}

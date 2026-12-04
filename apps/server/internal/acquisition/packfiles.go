package acquisition

import (
	"context"
	"fmt"
	"slices"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/acquire/series"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/naming"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// selectPackFiles fetches the torrent file of a pack narrowed to the
// episodes wanted into req and selects the files holding them
// (docs/chinese.md §5): each video file's name is parsed, with the title
// rules, and mapped to the series' episodes. It returns the size of the
// files selected. A pack none of whose files holds an episode wanted fails
// with errReleaseUnavailable; one whose torrent file does not decode, or
// that leads to a magnet link, is downloaded whole.
func (r *Runtime) selectPackFiles(ctx context.Context, rn *run, g grabRequest, req *pluginv1.AddDownloadRequest) (int64, error) {
	rel := g.rel
	if err := r.releaseFile(ctx, rel, req); err != nil {
		return 0, err
	}
	if len(req.GetData()) == 0 {
		return rel.Size, nil
	}
	files, err := acquire.TorrentFiles(req.GetData())
	if err != nil {
		r.logger().WarnContext(ctx, "couldn't read torrent's files; downloading it whole", "release", rel.Title, "err", err)
		return rel.Size, nil
	}
	ps, err := rn.parsing(ctx)
	if err != nil {
		return 0, err
	}
	wanted := map[core.ID]bool{}
	for _, ep := range g.episodes {
		wanted[ep.ID] = true
	}
	parser := naming.Default()
	var selected []int32
	var size int64
	for _, f := range files {
		if !parser.IsVideoFile(f.Path) {
			continue
		}
		parsed := rn.parseEpisodePath(g.show.item.ID, f.Path)
		if parsed == nil || parsed.FullSeason {
			continue
		}
		m, err := ps.Map(ctx, parsed, 0, 0, "", g.show.series, nil)
		if err != nil {
			return 0, err
		}
		if m != nil && slices.ContainsFunc(m.Episodes, func(ep *series.Episode) bool { return wanted[ep.ID] }) {
			selected = append(selected, int32(f.Index))
			size += f.Size
		}
	}
	if len(selected) == 0 {
		return 0, fmt.Errorf("%w: no file of %s holds the episodes wanted", errReleaseUnavailable, rel.Title)
	}
	req.SetSelectedFiles(selected)
	return size, nil
}

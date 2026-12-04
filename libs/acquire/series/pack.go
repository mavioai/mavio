package series

import (
	"context"
)

// selectPack narrows a pack to the episodes it is wanted for when packs'
// files are selected (docs/chinese.md §5): the episodes that are monitored
// and that the release improves on disk. A pack wanted for all or none of
// its episodes stays as it is, for the specifications to decide on. Only a
// torrent whose torrent file is offered is narrowed, its file list being
// what selects the files.
func (e *Engine) selectPack(ctx context.Context, c *Candidate, s *Search) error {
	if !e.Env.Config.SelectPackFiles || len(c.Episodes) < 2 || !c.Release.TorrentFile {
		return nil
	}
	var kept []*Episode
	for _, ep := range c.Episodes {
		one := *c
		one.Episodes = []*Episode{ep}
		wanted := true
		for _, spec := range []Spec{MonitoredEpisode{}, UpgradeDisk{}} {
			rej, err := spec.Check(ctx, e.Env, &one, s)
			if err != nil {
				return err
			}
			if rej != nil {
				wanted = false
				break
			}
		}
		if wanted {
			kept = append(kept, ep)
		}
	}
	if len(kept) == 0 || len(kept) == len(c.Episodes) {
		return nil
	}
	c.PackEpisodes = len(c.Episodes)
	c.Episodes = kept
	return nil
}

// size returns the size of what the candidate downloads: the release's,
// or for a narrowed pack, its share of the episodes selected.
func (c *Candidate) size() int64 {
	if c.PackEpisodes > 0 && c.Release.Size > 0 {
		return c.Release.Size * int64(len(c.Episodes)) / int64(c.PackEpisodes)
	}
	return c.Release.Size
}

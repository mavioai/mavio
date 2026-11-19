package plugins

import (
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/plugin/manifest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// loadGenres merges the genre vocabulary a ready genre provider gives
// into the server's, in the background: listing it may take the plugin
// many requests to its sources.
func (m *Manager) loadGenres(e *entry) {
	if e.plugin == nil || e.plugin.Genres() == nil || !manifest.HasCapability(e.manifest, pluginv1.Capability_CAPABILITY_GENRE_PROVIDER) {
		return
	}
	id, client := e.manifest.GetId(), e.plugin.Genres()
	go func() {
		ctx := m.ctx
		resp, err := client.ListGenres(ctx, &pluginv1.ListGenresRequest{})
		if err != nil {
			m.log.WarnContext(ctx, "list plugin genres", "plugin", id, "err", err)
			return
		}
		var genres []core.Genre
		for _, d := range resp.GetGenres() {
			g := core.Genre{Key: d.GetKey(), Names: d.GetNames(), Aliases: d.GetAliases()}
			if err := g.Validate(); err != nil {
				m.log.WarnContext(ctx, "dropped a plugin genre", "plugin", id, "err", err)
				continue
			}
			genres = append(genres, g)
		}
		if err := m.store.Genres().Merge(ctx, genres...); err != nil {
			m.log.WarnContext(ctx, "merge plugin genres", "plugin", id, "err", err)
			return
		}
		m.log.InfoContext(ctx, "merged plugin genres", "plugin", id, "genres", len(genres))
	}()
}

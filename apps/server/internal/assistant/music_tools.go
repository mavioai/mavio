package assistant

import (
	"encoding/json"
	"strings"

	"google.golang.org/protobuf/proto"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
)

func musicTools(def func(name, desc string, params, returns map[string]any, fn func(*call, json.RawMessage) (any, error)) *tool) []*tool {
	trackSchema := obj(map[string]any{
		"id": str(""), "title": str(""), "artist": str(""), "album": str(""),
		"source": str("local or streaming plugin name"), "plugin_id": str(""), "external_id": str(""),
	})
	return []*tool{
		def("search_music", "Searches music tracks across both the user's local library and connected online streaming platforms (QQ Music, NetEase, YouTube Music).",
			obj(map[string]any{
				"query": str("Song title, artist, or album keywords"),
				"limit": integer("Max results per source, default 10, up to 25"),
			}, "query"),
			obj(map[string]any{"tracks": arrOf(trackSchema)}),
			(*call).searchMusic),
		def("list_flows", "Lists the user's rotating music discovery playlists (Flows) with their seeds and offline download budgets.",
			obj(map[string]any{}),
			obj(map[string]any{"flows": arrOf(obj(map[string]any{
				"id": str(""), "name": str(""), "seed_kind": str(""), "seed_value": str(""),
				"target_count": integer(""), "rotate_every_hours": integer(""), "download_budget_mb": integer(""),
			}))}),
			(*call).listFlows),
		def("create_flow", "Creates a managed rotating discovery playlist (Flow) seeded by an artist, genre, mood, or mix.",
			obj(map[string]any{
				"name":               str("Display name of the Flow"),
				"seed_kind":          str("Seed type", "artist", "genre", "mood", "era", "mix"),
				"seed_value":         str("Seed value, e.g. artist name or genre"),
				"target_count":       integer("Tracks per rotation, default 25"),
				"rotate_every_hours": integer("Hours between automatic rotations, default 24"),
				"download_budget_mb": integer("Offline temporary staging budget in MB, default 250"),
			}, "name", "seed_kind"),
			obj(map[string]any{"id": str(""), "name": str(""), "playlist_id": str("")}),
			(*call).createFlow),
		def("music_song_radio", "Generates a sonic Song Radio queue of acoustically similar tracks seeded by a local music track ID.",
			obj(map[string]any{
				"seed_item_id": str("Seed track ID"),
				"limit":        integer("Number of tracks to return, default 15"),
			}, "seed_item_id"),
			obj(map[string]any{"items": arrOf(itemSchema)}),
			(*call).musicSongRadio),
		def("bridge_two_songs", "Builds a smooth acoustic transition sequence bridging two local music tracks by BPM, energy, and timbre.",
			obj(map[string]any{
				"from_item_id": str("Starting track ID"),
				"to_item_id":   str("Destination track ID"),
				"steps":        integer("Number of intermediate bridge tracks, default 4"),
			}, "from_item_id", "to_item_id"),
			obj(map[string]any{"items": arrOf(itemSchema)}),
			(*call).bridgeTwoSongs),
	}
}

func (c *call) searchMusic(raw json.RawMessage) (any, error) {
	var a struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	limit := a.Limit
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	type trackRow struct {
		ID         string `json:"id,omitempty"`
		Title      string `json:"title"`
		Artist     string `json:"artist,omitempty"`
		Album      string `json:"album,omitempty"`
		Source     string `json:"source"`
		PluginID   string `json:"plugin_id,omitempty"`
		ExternalID string `json:"external_id,omitempty"`
	}
	var tracks []trackRow
	if c.s.cfg.Services.Items != nil {
		if resp, err := c.s.cfg.Services.Items.ListItems(c.ctx, libraryv1.ListItemsRequest_builder{
			Search: proto.String(strings.TrimSpace(a.Query)),
			Kinds:  []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_TRACK},
			Limit:  proto.Int32(int32(limit)),
		}.Build()); err == nil {
			for _, it := range resp.GetItems() {
				tracks = append(tracks, trackRow{
					ID:     it.GetId(),
					Title:  it.GetName(),
					Artist: strings.Join(it.GetArtists(), ", "),
					Album:  it.GetAlbumName(),
					Source: "local",
				})
			}
		}
	}
	if c.s.cfg.Services.MusicDiscover != nil {
		if resp, err := c.s.cfg.Services.MusicDiscover.SearchOnlineMusic(c.ctx, musicv1.SearchOnlineMusicRequest_builder{
			Query: proto.String(strings.TrimSpace(a.Query)),
		}.Build()); err == nil {
			for i, tr := range resp.GetTracks() {
				if i >= limit {
					break
				}
				src := tr.GetPluginName()
				if src == "" {
					src = tr.GetPluginId()
				}
				tracks = append(tracks, trackRow{
					ID:         tr.GetLocalItemId(),
					Title:      tr.GetTitle(),
					Artist:     tr.GetArtist(),
					Album:      tr.GetAlbum(),
					Source:     src,
					PluginID:   tr.GetPluginId(),
					ExternalID: tr.GetExternalId(),
				})
			}
		}
	}
	return map[string]any{"tracks": tracks}, nil
}

func (c *call) listFlows(_ json.RawMessage) (any, error) {
	if c.s.cfg.Services.MusicFlows == nil {
		return map[string]any{"flows": []any{}}, nil
	}
	resp, err := c.s.cfg.Services.MusicFlows.ListFlows(c.ctx, &musicv1.ListFlowsRequest{})
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(resp.GetFlows()))
	for _, f := range resp.GetFlows() {
		out = append(out, map[string]any{
			"id":                 f.GetId(),
			"name":               f.GetName(),
			"seed_kind":          f.GetSeedKind(),
			"seed_value":         f.GetSeedValue(),
			"target_count":       f.GetTargetCount(),
			"rotate_every_hours": f.GetRotateEveryHours(),
			"download_budget_mb": f.GetDownloadBudgetMb(),
		})
	}
	return map[string]any{"flows": out}, nil
}

func (c *call) createFlow(raw json.RawMessage) (any, error) {
	if c.s.cfg.Services.MusicFlows == nil {
		return nil, errUnavailable("music flows")
	}
	var a struct {
		Name             string `json:"name"`
		SeedKind         string `json:"seed_kind"`
		SeedValue        string `json:"seed_value"`
		TargetCount      int32  `json:"target_count"`
		RotateEveryHours int32  `json:"rotate_every_hours"`
		DownloadBudgetMB int32  `json:"download_budget_mb"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if a.TargetCount <= 0 {
		a.TargetCount = 25
	}
	if a.RotateEveryHours <= 0 {
		a.RotateEveryHours = 24
	}
	resp, err := c.s.cfg.Services.MusicFlows.CreateFlow(c.ctx, musicv1.CreateFlowRequest_builder{
		Name:             proto.String(strings.TrimSpace(a.Name)),
		SeedKind:         proto.String(strings.TrimSpace(a.SeedKind)),
		SeedValue:        proto.String(strings.TrimSpace(a.SeedValue)),
		TargetCount:      proto.Int32(a.TargetCount),
		RotateEveryHours: proto.Int32(a.RotateEveryHours),
		DownloadBudgetMb: proto.Int32(a.DownloadBudgetMB),
	}.Build())
	if err != nil {
		return nil, err
	}
	f := resp.GetFlow()
	return map[string]any{
		"id":          f.GetId(),
		"name":        f.GetName(),
		"playlist_id": f.GetPlaylistId(),
	}, nil
}

func (c *call) musicSongRadio(raw json.RawMessage) (any, error) {
	if c.s.cfg.Services.MusicLibrary == nil {
		return nil, errUnavailable("music library")
	}
	var a struct {
		SeedItemID string `json:"seed_item_id"`
		Limit      int32  `json:"limit"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if a.Limit <= 0 {
		a.Limit = 15
	}
	resp, err := c.s.cfg.Services.MusicLibrary.GetSongRadio(c.ctx, musicv1.GetSongRadioRequest_builder{
		SeedItemId: proto.String(strings.TrimSpace(a.SeedItemID)),
		Limit:      proto.Int32(a.Limit),
	}.Build())
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": summaries(resp.GetTracks())}, nil
}

func (c *call) bridgeTwoSongs(raw json.RawMessage) (any, error) {
	if c.s.cfg.Services.MusicLibrary == nil {
		return nil, errUnavailable("music library")
	}
	var a struct {
		FromItemID string `json:"from_item_id"`
		ToItemID   string `json:"to_item_id"`
		Steps      int32  `json:"steps"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if a.Steps <= 0 {
		a.Steps = 4
	}
	resp, err := c.s.cfg.Services.MusicLibrary.BridgeTwoSongs(c.ctx, musicv1.BridgeTwoSongsRequest_builder{
		StartItemId: proto.String(strings.TrimSpace(a.FromItemID)),
		EndItemId:   proto.String(strings.TrimSpace(a.ToItemID)),
		Steps:       proto.Int32(a.Steps),
	}.Build())
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": summaries(resp.GetTracks())}, nil
}

func errUnavailable(what string) error {
	return &unavailableError{what: what}
}

type unavailableError struct{ what string }

func (e *unavailableError) Error() string { return e.what + " service is unavailable" }

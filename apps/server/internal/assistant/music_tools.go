package assistant

import (
	"cmp"
	"encoding/json"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	assistantv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
)

func musicTools(def func(name, desc string, params, returns map[string]any, fn func(*call, json.RawMessage) (any, error)) *tool) []*tool {
	trackSchema := obj(map[string]any{
		"id": str(""), "title": str(""), "artist": str(""), "album": str(""),
		"source": str("local or streaming plugin name"), "plugin_id": str(""),
		"external_id_key": str(""), "external_id": str(""),
	})
	return []*tool{
		def("search_music", "Searches music tracks across both the user's local library and connected online streaming platforms (QQ Music, NetEase, YouTube Music).",
			obj(map[string]any{
				"query": str("Song title, artist, or album keywords"),
				"limit": integer("Max results per source, default 10, up to 25"),
			}, "query"),
			obj(map[string]any{"tracks": arrOf(trackSchema)}),
			(*call).searchMusic),
		def("play_online_music", "Plays an online streaming track found by search_music on the current or named device and updates the cross-device mixed play queue.",
			obj(map[string]any{
				"plugin_id":       str("Streaming plugin ID from search_music"),
				"external_id":     str("Track external_id from search_music"),
				"external_id_key": str("External ID key from search_music (e.g. qqmusic, netease, youtube)"),
				"title":           str("Track title"),
				"artist":          str("Track artist"),
				"album":           str("Optional album title"),
				"local_item_id":   str("Optional local library item ID returned by search_music"),
				"device_id":       str("Target device name or ID; omit to play on the current device"),
			}, "plugin_id", "external_id", "title"),
			obj(map[string]any{"playing": str(""), "local_item_id": str(""), "device": str("")}),
			(*call).playOnlineMusic),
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
		ID            string `json:"id,omitempty"`
		Title         string `json:"title"`
		Artist        string `json:"artist,omitempty"`
		Album         string `json:"album,omitempty"`
		Source        string `json:"source"`
		PluginID      string `json:"plugin_id,omitempty"`
		ExternalIDKey string `json:"external_id_key,omitempty"`
		ExternalID    string `json:"external_id,omitempty"`
	}
	tracks := make([]trackRow, 0)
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
				extKey := strings.TrimSpace(tr.GetExternalIdKey())
				if extKey == "" {
					extKey = defaultMusicExtKey(tr.GetPluginId())
				}
				tracks = append(tracks, trackRow{
					ID:            tr.GetLocalItemId(),
					Title:         tr.GetTitle(),
					Artist:        tr.GetArtist(),
					Album:         tr.GetAlbum(),
					Source:        src,
					PluginID:      tr.GetPluginId(),
					ExternalIDKey: extKey,
					ExternalID:    tr.GetExternalId(),
				})
			}
		}
	}
	return map[string]any{"tracks": tracks}, nil
}

func defaultMusicExtKey(pluginID string) string {
	switch strings.TrimSpace(pluginID) {
	case "dev.mavio.music-qq":
		return "qqmusic"
	case "dev.mavio.music-netease":
		return "netease"
	case "dev.mavio.music-youtube":
		return "youtube"
	default:
		return "track_id"
	}
}

func (c *call) playOnlineMusic(raw json.RawMessage) (any, error) {
	if err := c.commit(); err != nil {
		return nil, err
	}
	if c.s.cfg.Services.MusicDiscover == nil {
		return nil, errUnavailable("music discover")
	}
	var a struct {
		PluginID      string `json:"plugin_id"`
		ExternalID    string `json:"external_id"`
		ExternalIDKey string `json:"external_id_key"`
		Title         string `json:"title"`
		Artist        string `json:"artist"`
		Album         string `json:"album"`
		LocalItemID   string `json:"local_item_id"`
		DeviceID      string `json:"device_id"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	pluginID := strings.TrimSpace(a.PluginID)
	extID := strings.TrimSpace(a.ExternalID)
	extKey := strings.TrimSpace(a.ExternalIDKey)
	if extKey == "" {
		extKey = defaultMusicExtKey(pluginID)
	}
	title := strings.TrimSpace(a.Title)
	artist := strings.TrimSpace(a.Artist)
	album := strings.TrimSpace(a.Album)
	localID := strings.TrimSpace(a.LocalItemID)

	// Resolve target device safely before dispatching any ClientAction so
	// headless/device-less calls never panic on nil c.act.
	devArg := strings.TrimSpace(a.DeviceID)
	var (
		tgt target
		err error
	)
	if devArg == "" || (strings.EqualFold(devArg, "web") && c.act != nil) {
		tgt, err = c.target("")
	} else {
		tgt, err = c.target(devArg)
	}
	if err != nil {
		return nil, err
	}

	// Opportunistically match a local library track without allocating an
	// upstream streaming buffer twice (the playing client resolves the stream).
	if localID == "" && c.s.cfg.Services.Items != nil && title != "" {
		if resp, lerr := c.s.cfg.Services.Items.ListItems(c.ctx, libraryv1.ListItemsRequest_builder{
			Search: proto.String(title),
			Kinds:  []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_TRACK},
			Limit:  proto.Int32(8),
		}.Build()); lerr == nil {
			wantTitle := normalize(title)
			wantArtist := normalize(artist)
			for _, it := range resp.GetItems() {
				if normalize(it.GetName()) != wantTitle {
					continue
				}
				if wantArtist != "" {
					matched := false
					for _, ar := range it.GetArtists() {
						if strings.Contains(normalize(ar), wantArtist) || strings.Contains(wantArtist, normalize(ar)) {
							matched = true
							break
						}
					}
					if !matched {
						continue
					}
				}
				localID = it.GetId()
				break
			}
		}
	}

	track := musicv1.OnlineMusicTrack_builder{
		PluginId:      proto.String(pluginID),
		ExternalIdKey: proto.String(extKey),
		ExternalId:    proto.String(extID),
		Title:         proto.String(title),
		Artist:        proto.String(artist),
		Album:         proto.String(album),
		LocalItemId:   proto.String(localID),
	}.Build()

	targetDevice := "here"
	queueDev := "web"
	if tgt.here {
		if c.act == nil {
			return nil, failure("no_device", map[string]string{"device": "here"}, "the request has no device; name one from list_devices")
		}
		p, _ := auth.FromContext(c.ctx)
		clientLower := strings.ToLower(strings.TrimSpace(p.Session.Client))
		isWebCaller := clientLower == "" || strings.Contains(clientLower, "web")
		if !isWebCaller && strings.TrimSpace(p.Session.DeviceID) != "" {
			queueDev = strings.TrimSpace(p.Session.DeviceID)
		}
		if dName := strings.TrimSpace(p.Session.DeviceName); dName != "" {
			targetDevice = dName
		}
		// Native clients currently execute PlayAction via ItemIds; when a non-Web
		// client requests an online-only track with no local library copy, persist
		// it into that device's mixed queue and return queued:true instead of
		// emitting an empty-ItemIds action that triggers assistant.cantDo.
		if !isWebCaller && localID == "" {
			if c.s.cfg.Services.MusicLibrary != nil {
				entry := musicv1.MixedPlaylistEntryInput_builder{
					OnlineTrack: track,
				}.Build()
				_, _ = c.s.cfg.Services.MusicLibrary.SaveMixedPlayQueue(c.ctx, musicv1.SaveMixedPlayQueueRequest_builder{
					DeviceId:     proto.String(queueDev),
					Entries:      []*musicv1.MixedPlaylistEntryInput{entry},
					CurrentIndex: proto.Int32(0),
				}.Build())
			}
			return map[string]any{
				"playing":       "",
				"queued":        true,
				"local_item_id": "",
				"device":        cmp.Or(targetDevice, "here"),
			}, nil
		}
		// Always include OnlineTracks (with LocalItemId populated when matched) so
		// Web routes music playback through MusicPlayerProvider (local-first) instead
		// of navigating to the full-screen video player route.
		playAct := assistantv1.PlayAction_builder{
			OnlineTracks: []*musicv1.OnlineMusicTrack{track},
			StartIndex:   proto.Int32(0),
		}
		if localID != "" {
			playAct.ItemIds = []string{localID}
		}
		c.action(assistantv1.ClientAction_builder{
			Play: playAct.Build(),
		}.Build())
	} else if tgt.session != nil {
		targetDevice = tgt.session.GetDeviceName()
		if strings.Contains(strings.ToLower(tgt.session.GetClient()), "web") {
			queueDev = "web"
		} else if d := strings.TrimSpace(tgt.session.GetDeviceId()); d != "" {
			queueDev = d
		}
		if localID != "" {
			cmd := sessionv1.Command_builder{
				Play: sessionv1.Play_builder{
					ItemIds:    []string{localID},
					StartIndex: proto.Int32(0),
				}.Build(),
			}.Build()
			if err := c.send(tgt, cmd); err != nil {
				return nil, err
			}
		} else {
			// Save to the remote device's mixed queue and report cleanly.
			if c.s.cfg.Services.MusicLibrary != nil {
				entry := musicv1.MixedPlaylistEntryInput_builder{
					OnlineTrack: track,
				}.Build()
				_, _ = c.s.cfg.Services.MusicLibrary.SaveMixedPlayQueue(c.ctx, musicv1.SaveMixedPlayQueueRequest_builder{
					DeviceId:     proto.String(queueDev),
					Entries:      []*musicv1.MixedPlaylistEntryInput{entry},
					CurrentIndex: proto.Int32(0),
				}.Build())
			}
			return map[string]any{
				"playing":       title,
				"local_item_id": "",
				"device":        targetDevice,
				"queued":        true,
			}, nil
		}
	}

	if c.s.cfg.Services.MusicLibrary != nil {
		entry := musicv1.MixedPlaylistEntryInput_builder{
			ItemId:      proto.String(localID),
			OnlineTrack: track,
		}.Build()
		_, _ = c.s.cfg.Services.MusicLibrary.SaveMixedPlayQueue(c.ctx, musicv1.SaveMixedPlayQueueRequest_builder{
			DeviceId:     proto.String(queueDev),
			Entries:      []*musicv1.MixedPlaylistEntryInput{entry},
			CurrentIndex: proto.Int32(0),
		}.Build())
	}
	return map[string]any{
		"playing":       title,
		"local_item_id": localID,
		"device":        targetDevice,
	}, nil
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
	if err := c.commit(); err != nil {
		return nil, err
	}
	if c.s.cfg.Services.MusicFlows == nil {
		return nil, errUnavailable("music flows")
	}
	var a struct {
		Name             string `json:"name"`
		SeedKind         string `json:"seed_kind"`
		SeedValue        string `json:"seed_value"`
		TargetCount      int32  `json:"target_count"`
		RotateEveryHours int32  `json:"rotate_every_hours"`
		DownloadBudgetMB *int32 `json:"download_budget_mb"`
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
	budget := int32(250)
	if a.DownloadBudgetMB != nil && *a.DownloadBudgetMB >= 0 {
		budget = *a.DownloadBudgetMB
	}
	resp, err := c.s.cfg.Services.MusicFlows.CreateFlow(c.ctx, musicv1.CreateFlowRequest_builder{
		Name:             proto.String(strings.TrimSpace(a.Name)),
		SeedKind:         proto.String(strings.TrimSpace(a.SeedKind)),
		SeedValue:        proto.String(strings.TrimSpace(a.SeedValue)),
		TargetCount:      proto.Int32(a.TargetCount),
		RotateEveryHours: proto.Int32(a.RotateEveryHours),
		DownloadBudgetMb: proto.Int32(budget),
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

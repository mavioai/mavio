package assistant

import (
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"

	assistantv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1"
	photosv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
)

func photoTools(def func(name, desc string, params, returns map[string]any, fn func(*call, json.RawMessage) (any, error)) *tool) []*tool {
	photoSchema := obj(map[string]any{
		"item_id": str(""), "file_name": str(""), "media_type": str("image or video"),
		"taken_at": str(""), "city": str(""), "country": str(""), "description": str(""),
	})
	return []*tool{
		def("search_photos", "Searches the user's Photos and Home Videos space using natural language, OCR text, people, camera, city/country, or tags.",
			obj(map[string]any{
				"query":         str("Natural language, OCR text, or description keywords"),
				"city":          str("Optional city name filter"),
				"country":       str("Optional country name filter"),
				"favorite":      boolean("Only return favorite photos/videos"),
				"with_partners": boolean("Include partner-shared timeline photos"),
				"limit":         integer("Max results, default 12, up to 50"),
			}),
			obj(map[string]any{"assets": arrOf(photoSchema), "total": integer(""), "used_semantic": boolean("")}),
			(*call).searchPhotos),
		def("list_photo_memories", "Lists the user's curated photo memories (On This Day, Birthdays, and Smart Trips).",
			obj(map[string]any{
				"include_all": boolean("Include past/seen memories in addition to today's active stories"),
			}),
			obj(map[string]any{"memories": arrOf(obj(map[string]any{
				"id": str(""), "title": str(""), "subtitle": str(""), "count": integer(""),
			}))}),
			(*call).listPhotoMemories),
		def("create_photo_album", "Creates a new virtual photo album (optionally shared with the family Home) and adds matching photo item IDs.",
			obj(map[string]any{
				"name":        str("Album title"),
				"description": str("Optional description"),
				"item_ids":    arrOf(str("Photo asset item_id")),
				"auto_home":   boolean("Automatically share album with all Mavio Home family members"),
			}, "name"),
			obj(map[string]any{"id": str(""), "name": str(""), "asset_count": integer("")}),
			(*call).createPhotoAlbum),
		def("cast_photo_slideshow", "Starts a living-room photo cinema slideshow on a named remote TV or client device.",
			obj(map[string]any{
				"device_id": str("Target device name or session ID"),
				"item_ids":  arrOf(str("Photo/home-video item IDs to play in the slideshow")),
			}, "device_id", "item_ids"),
			obj(map[string]any{"device": str(""), "count": integer("")}),
			(*call).castPhotoSlideshow),
	}
}

func (c *call) searchPhotos(raw json.RawMessage) (any, error) {
	if c.s.cfg.Services.PhotoSearch == nil {
		return map[string]any{"assets": []any{}, "total": 0, "used_semantic": false}, nil
	}
	var a struct {
		Query        string `json:"query"`
		City         string `json:"city"`
		Country      string `json:"country"`
		Favorite     bool   `json:"favorite"`
		WithPartners bool   `json:"with_partners"`
		Limit        int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	limit := a.Limit
	if limit <= 0 || limit > 50 {
		limit = 12
	}
	resp, err := c.s.cfg.Services.PhotoSearch.SearchPhotos(c.ctx, photosv1.SearchPhotosRequest_builder{
		Query:        new(strings.TrimSpace(a.Query)),
		City:         new(strings.TrimSpace(a.City)),
		Country:      new(strings.TrimSpace(a.Country)),
		FavoriteOnly: new(a.Favorite),
		WithPartners: new(a.WithPartners),
		Limit:        new(int32(limit)),
	}.Build())
	if err != nil {
		return nil, err
	}
	type row struct {
		ItemID      string `json:"item_id"`
		FileName    string `json:"file_name"`
		MediaType   string `json:"media_type"`
		TakenAt     string `json:"taken_at"`
		City        string `json:"city,omitempty"`
		Country     string `json:"country,omitempty"`
		Description string `json:"description,omitempty"`
	}
	assets := make([]row, 0, len(resp.GetAssets()))
	for _, it := range resp.GetAssets() {
		mt := "image"
		if it.GetMediaType() == photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_VIDEO {
			mt = "video"
		}
		var city, country, desc string
		if ex := it.GetExif(); ex != nil {
			city, country, desc = ex.GetCity(), ex.GetCountry(), ex.GetDescription()
		}
		var taken string
		if ts := it.GetTakenAt(); ts != nil {
			taken = ts.AsTime().Format("2006-01-02")
		}
		assets = append(assets, row{
			ItemID: it.GetItemId(), FileName: it.GetOriginalFileName(),
			MediaType: mt, TakenAt: taken, City: city, Country: country, Description: desc,
		})
	}
	return map[string]any{
		"assets":        assets,
		"total":         resp.GetTotal(),
		"used_semantic": resp.GetUsedSemantic(),
	}, nil
}

func (c *call) listPhotoMemories(raw json.RawMessage) (any, error) {
	if c.s.cfg.Services.PhotoTimeline == nil {
		return map[string]any{"memories": []any{}}, nil
	}
	var a struct {
		IncludeAll bool `json:"include_all"`
	}
	_ = json.Unmarshal(raw, &a)
	resp, err := c.s.cfg.Services.PhotoTimeline.ListMemories(c.ctx, photosv1.ListMemoriesRequest_builder{
		IncludeAll: new(a.IncludeAll),
	}.Build())
	if err != nil {
		return nil, err
	}
	type row struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Subtitle string `json:"subtitle,omitempty"`
		Count    int    `json:"count"`
	}
	out := make([]row, 0, len(resp.GetMemories()))
	for _, m := range resp.GetMemories() {
		out = append(out, row{
			ID: m.GetId(), Title: m.GetTitle(), Subtitle: m.GetSubtitle(), Count: len(m.GetAssets()),
		})
	}
	return map[string]any{"memories": out}, nil
}

func (c *call) createPhotoAlbum(raw json.RawMessage) (any, error) {
	if c.s.cfg.Services.PhotoAlbums == nil {
		return nil, errUnavailable("photos")
	}
	var a struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		ItemIDs     []string `json:"item_ids"`
		AutoHome    bool     `json:"auto_home"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	resp, err := c.s.cfg.Services.PhotoAlbums.CreateAlbum(c.ctx, photosv1.CreateAlbumRequest_builder{
		Name:            new(strings.TrimSpace(a.Name)),
		Description:     new(a.Description),
		ItemIds:         a.ItemIDs,
		AutoHome:        new(a.AutoHome),
		ActivityEnabled: new(true),
	}.Build())
	if err != nil {
		return nil, err
	}
	al := resp.GetAlbum()
	return map[string]any{
		"id":          al.GetId(),
		"name":        al.GetName(),
		"asset_count": al.GetAssetCount(),
	}, nil
}

func (c *call) castPhotoSlideshow(raw json.RawMessage) (any, error) {
	var a struct {
		DeviceID string   `json:"device_id"`
		ItemIDs  []string `json:"item_ids"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if len(a.ItemIDs) == 0 {
		return map[string]any{"device": a.DeviceID, "count": 0}, nil
	}
	if c.s.cfg.Services.PhotoAssets == nil {
		return nil, fmt.Errorf("photo assets service is unavailable")
	}
	// Verify every requested item via PhotoAssetService (without any locked
	// folder token) so Locked Vault, trashed, hidden and foreign-user assets
	// can NEVER be cast to another screen.
	allowed := make([]string, 0, len(a.ItemIDs))
	seen := make(map[string]bool, len(a.ItemIDs))
	for _, rawID := range a.ItemIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		resp, err := c.s.cfg.Services.PhotoAssets.GetAssetDetail(c.ctx, photosv1.GetAssetDetailRequest_builder{
			ItemId: new(id),
		}.Build())
		if err != nil {
			continue
		}
		asset := resp.GetAsset()
		if asset == nil || asset.GetTrashed() ||
			asset.GetVisibility() == photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED ||
			asset.GetVisibility() == photosv1.PhotoVisibility_PHOTO_VISIBILITY_HIDDEN {
			continue
		}
		allowed = append(allowed, id)
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("no accessible non-private photo assets to cast")
	}
	tgt, err := c.target(strings.TrimSpace(a.DeviceID))
	if err != nil {
		return nil, err
	}
	if tgt.here {
		c.action(assistantv1.ClientAction_builder{
			Play: assistantv1.PlayAction_builder{
				ItemIds:    allowed,
				StartIndex: proto.Int32(0),
			}.Build(),
		}.Build())
		return map[string]any{"device": "here", "count": len(allowed)}, nil
	}
	cmd := sessionv1.Command_builder{
		Play: sessionv1.Play_builder{
			ItemIds:    allowed,
			StartIndex: proto.Int32(0),
		}.Build(),
	}.Build()
	if err := c.send(tgt, cmd); err != nil {
		return nil, err
	}
	name := a.DeviceID
	if tgt.session != nil && tgt.session.GetDeviceName() != "" {
		name = tgt.session.GetDeviceName()
	}
	return map[string]any{"device": name, "count": len(allowed)}, nil
}

// Command subsonic implements the OpenSubsonic HTTP gateway plugin for Mavio,
// allowing third-party Subsonic/OpenSubsonic music players (Symfonium,
// Feishin, Amperfy, Supersonic, Substreamer) to browse, search, scrobble,
// sync queues, and stream tracks from Mavio.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	"github.com/mavioai/mavio/libs/plugin/guest/process"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
	playbackv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1/playbackv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

//go:embed manifest.json
var manifestJSON []byte

var shipped = func() *pluginv1.Manifest {
	m := &pluginv1.Manifest{}
	if err := protojson.Unmarshal(manifestJSON, m); err != nil {
		panic(fmt.Sprintf("manifest.json: %v", err))
	}
	return m
}()

const (
	subsonicVersion = "1.16.1"
	serverType      = "mavio"
	serverVersion   = "0.1.0"
)

func main() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	guest.HandleHTTP(p.httpHandler())
	if err := process.Serve(context.Background(), shipped.GetId()); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	DefaultUser       string `json:"default_user"`
	EnableTranscoding *bool  `json:"enable_transcoding"`
}

type plugin struct {
	mu  sync.RWMutex
	cfg config

	// Host clients (overridable in unit tests).
	items      libraryv1connect.ItemServiceClient
	libraries  libraryv1connect.LibraryServiceClient
	playlists  libraryv1connect.PlaylistServiceClient
	playQueues playbackv1connect.PlayQueueServiceClient
	musicLib   musicv1connect.MusicLibraryServiceClient
	musicStats musicv1connect.MusicStatsServiceClient
}

func newPlugin() *plugin {
	return &plugin{}
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg config
	if req.GetConfigJson() != "" {
		if err := json.Unmarshal([]byte(req.GetConfigJson()), &cfg); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "configuration: %v", err).WithCause(err)
		}
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

func (p *plugin) initHostClients() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.items != nil {
		return
	}
	hc := guest.HostClient()
	base := guest.HostURL
	if hc == nil {
		return
	}
	cc := guest.ConnectClient(hc, base)
	p.items = libraryv1connect.NewItemServiceClient(cc)
	p.libraries = libraryv1connect.NewLibraryServiceClient(cc)
	p.playlists = libraryv1connect.NewPlaylistServiceClient(cc)
	p.playQueues = playbackv1connect.NewPlayQueueServiceClient(cc)
	p.musicLib = musicv1connect.NewMusicLibraryServiceClient(cc)
	p.musicStats = musicv1connect.NewMusicStatsServiceClient(cc)
}

func writeSubsonic(w http.ResponseWriter, r *http.Request, body map[string]any) {
	env := map[string]any{
		"status":        "ok",
		"version":       subsonicVersion,
		"type":          serverType,
		"serverVersion": serverVersion,
		"openSubsonic":  true,
	}
	for k, v := range body {
		env[k] = v
	}
	format := strings.ToLower(r.URL.Query().Get("f"))
	if format == "json" || format == "jsonp" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		payload, _ := json.Marshal(map[string]any{"subsonic-response": env})
		if format == "jsonp" {
			if cb := r.URL.Query().Get("callback"); cb != "" {
				_, _ = fmt.Fprintf(w, "%s(%s);", cb, payload)
				return
			}
		}
		_, _ = w.Write(payload)
		return
	}
	// Minimal XML envelope for legacy Subsonic clients requesting default XML.
	type xmlResp struct {
		XMLName       xml.Name `xml:"subsonic-response"`
		Xmlns         string   `xml:"xmlns,attr"`
		Status        string   `xml:"status,attr"`
		Version       string   `xml:"version,attr"`
		Type          string   `xml:"type,attr"`
		ServerVersion string   `xml:"serverVersion,attr"`
		OpenSubsonic  bool     `xml:"openSubsonic,attr"`
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(xmlResp{
		Xmlns:         "http://subsonic.org/restapi",
		Status:        "ok",
		Version:       subsonicVersion,
		Type:          serverType,
		ServerVersion: serverVersion,
		OpenSubsonic:  true,
	})
}

func subsonicSong(it *libraryv1.Item) map[string]any {
	artist := ""
	if len(it.GetArtists()) > 0 {
		artist = it.GetArtists()[0]
	} else if len(it.GetAlbumArtists()) > 0 {
		artist = it.GetAlbumArtists()[0]
	}
	dur := 0
	if it.HasRuntime() {
		dur = int(it.GetRuntime().AsDuration().Seconds())
	}
	m := map[string]any{
		"id":         it.GetId(),
		"parent":     it.GetParentId(),
		"isDir":      false,
		"title":      it.GetName(),
		"album":      it.GetAlbumName(),
		"albumId":    it.GetAlbumId(),
		"artist":     artist,
		"track":      it.GetIndexNumber(),
		"discNumber": it.GetParentIndexNumber(),
		"year":       it.GetProductionYear(),
		"duration":   dur,
		"type":       "music",
	}
	if len(it.GetGenres()) > 0 {
		m["genre"] = it.GetGenres()[0]
	}
	if len(it.GetImages()) > 0 {
		m["coverArt"] = it.GetImages()[0].GetId()
	}
	return m
}

func subsonicAlbum(it *libraryv1.Item) map[string]any {
	artist := ""
	if len(it.GetAlbumArtists()) > 0 {
		artist = it.GetAlbumArtists()[0]
	} else if len(it.GetArtists()) > 0 {
		artist = it.GetArtists()[0]
	}
	m := map[string]any{
		"id":       it.GetId(),
		"name":     it.GetName(),
		"title":    it.GetName(),
		"artist":   artist,
		"artistId": it.GetParentId(),
		"year":     it.GetProductionYear(),
	}
	if len(it.GetGenres()) > 0 {
		m["genre"] = it.GetGenres()[0]
	}
	if len(it.GetImages()) > 0 {
		m["coverArt"] = it.GetImages()[0].GetId()
	}
	return m
}

func (p *plugin) httpHandler() http.Handler {
	mux := http.NewServeMux()
	handle := func(ep string, fn http.HandlerFunc) {
		mux.HandleFunc("/rest/"+ep, fn)
		mux.HandleFunc("/rest/"+ep+".view", fn)
	}

	handle("ping", func(w http.ResponseWriter, r *http.Request) {
		writeSubsonic(w, r, nil)
	})
	handle("getOpenSubsonicExtensions", func(w http.ResponseWriter, r *http.Request) {
		writeSubsonic(w, r, map[string]any{
			"openSubsonicExtensions": []map[string]any{
				{"name": "songLyrics", "versions": []int{1}},
				{"name": "transcodeOffset", "versions": []int{1}},
			},
		})
	})
	handle("getLicense", func(w http.ResponseWriter, r *http.Request) {
		writeSubsonic(w, r, map[string]any{
			"license": map[string]any{"valid": true, "email": "selfhosted@mavio.local"},
		})
	})
	handle("getMusicFolders", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		folders := []map[string]any{}
		if p.libraries != nil {
			if resp, err := p.libraries.ListLibraries(r.Context(), &libraryv1.ListLibrariesRequest{}); err == nil {
				for i, lib := range resp.GetLibraries() {
					if lib.GetKind() == libraryv1.LibraryKind_LIBRARY_KIND_MUSIC {
						folders = append(folders, map[string]any{"id": i + 1, "name": lib.GetName()})
					}
				}
			}
		}
		writeSubsonic(w, r, map[string]any{"musicFolders": map[string]any{"musicFolder": folders}})
	})
	handle("getAlbumList2", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		size, _ := strconv.Atoi(r.URL.Query().Get("size"))
		if size <= 0 || size > 200 {
			size = 40
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		albums := []map[string]any{}
		if p.items != nil {
			resp, err := p.items.ListItems(r.Context(), libraryv1.ListItemsRequest_builder{
				Kinds:  []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM},
				Limit:  proto.Int32(int32(size)),
				Offset: proto.Int32(int32(offset)),
			}.Build())
			if err == nil {
				for _, it := range resp.GetItems() {
					albums = append(albums, subsonicAlbum(it))
				}
			}
		}
		writeSubsonic(w, r, map[string]any{"albumList2": map[string]any{"album": albums}})
	})
	handle("getArtists", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		artists := []map[string]any{}
		if p.items != nil {
			resp, err := p.items.ListItems(r.Context(), libraryv1.ListItemsRequest_builder{
				Kinds: []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_MUSIC_ARTIST},
				Limit: proto.Int32(500),
			}.Build())
			if err == nil {
				for _, it := range resp.GetItems() {
					artists = append(artists, map[string]any{"id": it.GetId(), "name": it.GetName()})
				}
			}
		}
		writeSubsonic(w, r, map[string]any{
			"artists": map[string]any{
				"index": []map[string]any{{"name": "#", "artist": artists}},
			},
		})
	})
	handle("getAlbum", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		id := r.URL.Query().Get("id")
		alb := map[string]any{"id": id, "song": []map[string]any{}}
		if p.items != nil && id != "" {
			if resp, err := p.items.GetItem(r.Context(), libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build()); err == nil && resp.HasItem() {
				alb = subsonicAlbum(resp.GetItem())
			}
			if trs, err := p.items.ListItems(r.Context(), libraryv1.ListItemsRequest_builder{
				ParentId: proto.String(id),
				Kinds:    []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_TRACK},
				Limit:    proto.Int32(200),
			}.Build()); err == nil {
				songs := make([]map[string]any, 0, len(trs.GetItems()))
				for _, tr := range trs.GetItems() {
					songs = append(songs, subsonicSong(tr))
				}
				alb["song"] = songs
				alb["songCount"] = len(songs)
			}
		}
		writeSubsonic(w, r, map[string]any{"album": alb})
	})
	handle("getSong", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		id := r.URL.Query().Get("id")
		var song map[string]any
		if p.items != nil && id != "" {
			if resp, err := p.items.GetItem(r.Context(), libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build()); err == nil && resp.HasItem() {
				song = subsonicSong(resp.GetItem())
			}
		}
		writeSubsonic(w, r, map[string]any{"song": song})
	})
	handle("search3", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		q := strings.TrimSpace(r.URL.Query().Get("query"))
		artists, albums, songs := []map[string]any{}, []map[string]any{}, []map[string]any{}
		if p.items != nil && q != "" {
			if resp, err := p.items.ListItems(r.Context(), libraryv1.ListItemsRequest_builder{
				Search: proto.String(q),
				Kinds: []libraryv1.ItemKind{
					libraryv1.ItemKind_ITEM_KIND_MUSIC_ARTIST,
					libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM,
					libraryv1.ItemKind_ITEM_KIND_TRACK,
				},
				Limit: proto.Int32(60),
			}.Build()); err == nil {
				for _, it := range resp.GetItems() {
					switch it.GetKind() {
					case libraryv1.ItemKind_ITEM_KIND_MUSIC_ARTIST:
						artists = append(artists, map[string]any{"id": it.GetId(), "name": it.GetName()})
					case libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM:
						albums = append(albums, subsonicAlbum(it))
					case libraryv1.ItemKind_ITEM_KIND_TRACK:
						songs = append(songs, subsonicSong(it))
					}
				}
			}
		}
		writeSubsonic(w, r, map[string]any{
			"searchResult3": map[string]any{"artist": artists, "album": albums, "song": songs},
		})
	})
	handle("getSimilarSongs2", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		id := r.URL.Query().Get("id")
		songs := []map[string]any{}
		if p.musicLib != nil && id != "" {
			if resp, err := p.musicLib.FindSimilarByEar(r.Context(), musicv1.FindSimilarByEarRequest_builder{
				SeedItemId: proto.String(id),
				Limit:      proto.Int32(25),
			}.Build()); err == nil {
				for _, s := range resp.GetTracks() {
					songs = append(songs, subsonicSong(s.GetTrack()))
				}
			}
		}
		writeSubsonic(w, r, map[string]any{"similarSongs2": map[string]any{"song": songs}})
	})
	handle("getPlayQueue", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		var pq map[string]any
		if p.playQueues != nil {
			if resp, err := p.playQueues.GetPlayQueue(r.Context(), &playbackv1.GetPlayQueueRequest{}); err == nil && resp.HasQueue() {
				q := resp.GetQueue()
				entries := make([]map[string]any, 0, len(q.GetItems()))
				for _, it := range q.GetItems() {
					entries = append(entries, subsonicSong(it))
				}
				cur := ""
				if idx := int(q.GetCurrentIndex()); idx >= 0 && idx < len(q.GetItemIds()) {
					cur = q.GetItemIds()[idx]
				}
				pq = map[string]any{
					"entry":    entries,
					"current":  cur,
					"position": q.GetPosition().AsDuration().Milliseconds(),
				}
			}
		}
		writeSubsonic(w, r, map[string]any{"playQueue": pq})
	})
	handle("savePlayQueue", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		ids := r.URL.Query()["id"]
		cur := r.URL.Query().Get("current")
		curIdx := 0
		for i, id := range ids {
			if id == cur {
				curIdx = i
				break
			}
		}
		if p.playQueues != nil {
			_, _ = p.playQueues.SavePlayQueue(r.Context(), playbackv1.SavePlayQueueRequest_builder{
				DeviceId:     proto.String("subsonic"),
				ItemIds:      ids,
				CurrentIndex: proto.Int32(int32(curIdx)),
			}.Build())
		}
		writeSubsonic(w, r, nil)
	})
	handle("getPlaylists", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		lists := []map[string]any{}
		if p.playlists != nil {
			if resp, err := p.playlists.ListPlaylists(r.Context(), &libraryv1.ListPlaylistsRequest{}); err == nil {
				for _, pl := range resp.GetPlaylists() {
					lists = append(lists, map[string]any{"id": pl.GetId(), "name": pl.GetName()})
				}
			}
		}
		writeSubsonic(w, r, map[string]any{"playlists": map[string]any{"playlist": lists}})
	})
	handle("scrobble", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		id := r.URL.Query().Get("id")
		if p.musicStats != nil && id != "" {
			_, _ = p.musicStats.RecordPlayEvent(r.Context(), musicv1.RecordPlayEventRequest_builder{
				ItemId:    proto.String(id),
				Completed: proto.Bool(r.URL.Query().Get("submission") != "false"),
				Source:    proto.String("subsonic"),
			}.Build())
		}
		writeSubsonic(w, r, nil)
	})
	handle("stream", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if id == "" {
			http.Error(w, "missing id", http.StatusBadRequest)
			return
		}
		// Redirect Subsonic player to Mavio's direct audio endpoint.
		http.Redirect(w, r, "/media/direct/"+id, http.StatusTemporaryRedirect)
	})
	handle("getCoverArt", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if id == "" {
			http.Error(w, "missing id", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/images/"+id, http.StatusTemporaryRedirect)
	})
	handle("star", func(w http.ResponseWriter, r *http.Request) { writeSubsonic(w, r, nil) })
	handle("unstar", func(w http.ResponseWriter, r *http.Request) { writeSubsonic(w, r, nil) })

	return mux
}

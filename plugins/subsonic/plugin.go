// Command subsonic implements the OpenSubsonic HTTP gateway plugin for Mavio,
// allowing third-party Subsonic/OpenSubsonic music players (Symfonium,
// Feishin, Amperfy, Supersonic, Substreamer) to browse, search, scrobble,
// sync queues, and stream tracks from Mavio.
package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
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

var validJSONPCallbackRe = regexp.MustCompile(`^[A-Za-z0-9_$.]{1,64}$`)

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
	SubsonicPassword  string `json:"subsonic_password"`
	EnableTranscoding *bool  `json:"enable_transcoding"`
}

type plugin struct {
	mu  sync.RWMutex
	cfg config

	// Host clients (overridable in unit tests).
	hostHTTP   *http.Client
	hostBase   string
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
	p.hostHTTP = hc
	p.hostBase = strings.TrimRight(base, "/")
	cc := guest.ConnectClient(hc, base)
	p.items = libraryv1connect.NewItemServiceClient(cc)
	p.libraries = libraryv1connect.NewLibraryServiceClient(cc)
	p.playlists = libraryv1connect.NewPlaylistServiceClient(cc)
	p.playQueues = playbackv1connect.NewPlayQueueServiceClient(cc)
	p.musicLib = musicv1connect.NewMusicLibraryServiceClient(cc)
	p.musicStats = musicv1connect.NewMusicStatsServiceClient(cc)
}

// authenticate enforces standard Subsonic auth (u + p / enc:<hex>, or u + t + s
// MD5(password+salt)) or Bearer token matching the configured subsonic_password.
func (p *plugin) authenticate(r *http.Request) (int, string, bool) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	secret := strings.TrimSpace(cfg.SubsonicPassword)
	if secret == "" {
		return 40, "Subsonic password is not configured on this server", false
	}

	// Allow Authorization: Bearer <subsonic_password> for API/test clients.
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		tok := strings.TrimSpace(authz[7:])
		if subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1 {
			return 0, "", true
		}
		return 40, "Wrong username or password", false
	}

	q := r.URL.Query()
	u := strings.TrimSpace(q.Get("u"))
	if u == "" {
		return 10, "Required parameter 'u' is missing", false
	}
	if cfg.DefaultUser != "" && !strings.EqualFold(u, strings.TrimSpace(cfg.DefaultUser)) {
		return 40, "Wrong username or password", false
	}

	if tok := strings.TrimSpace(q.Get("t")); tok != "" {
		salt := q.Get("s")
		if salt == "" {
			return 10, "Required parameter 's' is missing", false
		}
		sum := md5.Sum([]byte(secret + salt))
		want := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(tok)), []byte(want)) == 1 {
			return 0, "", true
		}
		return 40, "Wrong username or password", false
	}

	pass := q.Get("p")
	if strings.HasPrefix(pass, "enc:") {
		decoded, err := hex.DecodeString(strings.TrimPrefix(pass, "enc:"))
		if err != nil {
			return 40, "Wrong username or password", false
		}
		pass = string(decoded)
	}
	if pass != "" && subtle.ConstantTimeCompare([]byte(pass), []byte(secret)) == 1 {
		return 0, "", true
	}
	return 40, "Wrong username or password", false
}

func writeSubsonicError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	writeSubsonicStatus(w, r, "failed", map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	})
}

func writeSubsonic(w http.ResponseWriter, r *http.Request, body map[string]any) {
	writeSubsonicStatus(w, r, "ok", body)
}

func writeSubsonicStatus(w http.ResponseWriter, r *http.Request, status string, body map[string]any) {
	env := map[string]any{
		"status":        status,
		"version":       subsonicVersion,
		"type":          serverType,
		"serverVersion": serverVersion,
		"openSubsonic":  true,
	}
	for k, v := range body {
		if v != nil {
			env[k] = v
		}
	}
	format := strings.ToLower(r.URL.Query().Get("f"))
	if format == "json" || format == "jsonp" {
		payload, _ := json.Marshal(map[string]any{"subsonic-response": env})
		if format == "jsonp" {
			cb := r.URL.Query().Get("callback")
			if cb != "" {
				if !validJSONPCallbackRe.MatchString(cb) {
					http.Error(w, "invalid jsonp callback", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				_, _ = fmt.Fprintf(w, "%s(%s);", cb, payload)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(payload)
		return
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	rootAttrs := []xml.Attr{
		{Name: xml.Name{Local: "xmlns"}, Value: "http://subsonic.org/restapi"},
		{Name: xml.Name{Local: "status"}, Value: status},
		{Name: xml.Name{Local: "version"}, Value: subsonicVersion},
		{Name: xml.Name{Local: "type"}, Value: serverType},
		{Name: xml.Name{Local: "serverVersion"}, Value: serverVersion},
		{Name: xml.Name{Local: "openSubsonic"}, Value: "true"},
	}
	start := xml.StartElement{Name: xml.Name{Local: "subsonic-response"}, Attr: rootAttrs}
	_ = enc.EncodeToken(start)
	writeXMLChildren(enc, body)
	_ = enc.EncodeToken(start.End())
	_ = enc.Flush()

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

// writeXMLChildren serializes a Subsonic response map into XML elements using
// Subsonic's convention: scalar fields become attributes on the element, while
// nested maps and slices become child elements.
func writeXMLChildren(enc *xml.Encoder, m map[string]any) {
	if len(m) == 0 {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		encodeXMLValue(enc, k, m[k])
	}
}

func encodeXMLValue(enc *xml.Encoder, name string, v any) {
	if v == nil {
		return
	}
	switch val := v.(type) {
	case map[string]any:
		var attrs []xml.Attr
		var nestedKeys []string
		var textValue string
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			cv := val[k]
			if cv == nil {
				continue
			}
			if k == "value" {
				if s, ok := scalarToString(cv); ok {
					textValue = s
					continue
				}
			}
			if s, ok := scalarToString(cv); ok {
				attrs = append(attrs, xml.Attr{Name: xml.Name{Local: k}, Value: s})
			} else {
				nestedKeys = append(nestedKeys, k)
			}
		}
		start := xml.StartElement{Name: xml.Name{Local: name}, Attr: attrs}
		_ = enc.EncodeToken(start)
		if textValue != "" {
			_ = enc.EncodeToken(xml.CharData(textValue))
		}
		for _, k := range nestedKeys {
			encodeXMLValue(enc, k, val[k])
		}
		_ = enc.EncodeToken(start.End())
	case []map[string]any:
		for _, item := range val {
			encodeXMLValue(enc, name, item)
		}
	case []any:
		for _, item := range val {
			encodeXMLValue(enc, name, item)
		}
	case []int:
		for _, item := range val {
			encodeXMLValue(enc, name, item)
		}
	case []string:
		for _, item := range val {
			encodeXMLValue(enc, name, item)
		}
	default:
		if s, ok := scalarToString(v); ok {
			start := xml.StartElement{Name: xml.Name{Local: name}}
			_ = enc.EncodeToken(start)
			_ = enc.EncodeToken(xml.CharData(s))
			_ = enc.EncodeToken(start.End())
		}
	}
}

func scalarToString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int32:
		return strconv.FormatInt(int64(x), 10), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case uint32:
		return strconv.FormatUint(uint64(x), 10), true
	case uint64:
		return strconv.FormatUint(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	default:
		return "", false
	}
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

func (p *plugin) proxyHostPath(w http.ResponseWriter, r *http.Request, hostPath string) {
	p.initHostClients()
	p.mu.RLock()
	hc := p.hostHTTP
	base := p.hostBase
	p.mu.RUnlock()
	if hc == nil || base == "" {
		http.Error(w, "host media client unavailable", http.StatusServiceUnavailable)
		return
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, base+hostPath, nil)
	if err != nil {
		http.Error(w, "invalid media request", http.StatusBadRequest)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		upReq.Header.Set("Range", rng)
	}
	resp, err := hc.Do(upReq)
	if err != nil {
		http.Error(w, "upstream media unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, hdr := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Cache-Control", "ETag"} {
		if v := resp.Header.Get(hdr); v != "" {
			w.Header().Set(hdr, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

func (p *plugin) httpHandler() http.Handler {
	mux := http.NewServeMux()
	handle := func(ep string, fn http.HandlerFunc) {
		wrapped := func(w http.ResponseWriter, r *http.Request) {
			if code, msg, ok := p.authenticate(r); !ok {
				writeSubsonicError(w, r, code, msg)
				return
			}
			fn(w, r)
		}
		mux.HandleFunc("/rest/"+ep, wrapped)
		mux.HandleFunc("/rest/"+ep+".view", wrapped)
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
	handle("getArtist", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		art := map[string]any{"id": id, "album": []map[string]any{}}
		if p.items != nil {
			if resp, err := p.items.GetItem(r.Context(), libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build()); err == nil && resp.HasItem() {
				it := resp.GetItem()
				art["name"] = it.GetName()
				if len(it.GetImages()) > 0 {
					art["coverArt"] = it.GetImages()[0].GetId()
				}
			}
			if albs, err := p.items.ListItems(r.Context(), libraryv1.ListItemsRequest_builder{
				ParentId: proto.String(id),
				Kinds:    []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM},
				Limit:    proto.Int32(200),
			}.Build()); err == nil {
				albums := make([]map[string]any, 0, len(albs.GetItems()))
				for _, a := range albs.GetItems() {
					albums = append(albums, subsonicAlbum(a))
				}
				art["album"] = albums
				art["albumCount"] = len(albums)
			}
		}
		writeSubsonic(w, r, map[string]any{"artist": art})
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
	handle("getLyricsBySongId", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		structured := []map[string]any{}
		if p.items != nil && id != "" {
			if resp, err := p.items.GetLyrics(r.Context(), libraryv1.GetLyricsRequest_builder{ItemId: proto.String(id)}.Build()); err == nil && len(resp.GetLines()) > 0 {
				lines := make([]map[string]any, 0, len(resp.GetLines()))
				synced := false
				for _, ln := range resp.GetLines() {
					entry := map[string]any{"value": ln.GetText()}
					if ln.HasStart() {
						synced = true
						entry["start"] = ln.GetStart().AsDuration().Milliseconds()
					}
					lines = append(lines, entry)
				}
				structured = append(structured, map[string]any{
					"synced": synced || resp.GetSynced(),
					"lang":   "und",
					"line":   lines,
				})
			}
		}
		writeSubsonic(w, r, map[string]any{
			"lyricsList": map[string]any{"structuredLyrics": structured},
		})
	})
	handle("getLyrics", func(w http.ResponseWriter, r *http.Request) {
		writeSubsonic(w, r, map[string]any{
			"lyrics": map[string]any{
				"artist": r.URL.Query().Get("artist"),
				"title":  r.URL.Query().Get("title"),
			},
		})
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
	handle("getPlaylist", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		pl := map[string]any{"id": id, "entry": []map[string]any{}}
		if p.items != nil {
			if resp, err := p.items.GetItem(r.Context(), libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build()); err == nil && resp.HasItem() {
				pl["name"] = resp.GetItem().GetName()
			}
		}
		if p.playlists != nil {
			if resp, err := p.playlists.ListPlaylistEntries(r.Context(), libraryv1.ListPlaylistEntriesRequest_builder{Id: proto.String(id)}.Build()); err == nil {
				entries := make([]map[string]any, 0, len(resp.GetEntries()))
				for _, entry := range resp.GetEntries() {
					if entry.HasItem() {
						entries = append(entries, subsonicSong(entry.GetItem()))
					}
				}
				pl["entry"] = entries
				pl["songCount"] = len(entries)
			}
		}
		writeSubsonic(w, r, map[string]any{"playlist": pl})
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
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		p.proxyHostPath(w, r, "/media/direct/"+url.PathEscape(id))
	})
	handle("getCoverArt", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		p.proxyHostPath(w, r, "/images/"+url.PathEscape(id))
	})
	handle("star", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		if p.musicLib != nil {
			for _, id := range append(append(r.URL.Query()["id"], r.URL.Query()["albumId"]...), r.URL.Query()["artistId"]...) {
				if strings.TrimSpace(id) != "" {
					_, _ = p.musicLib.AddToMyMusicLibrary(r.Context(), musicv1.AddToMyMusicLibraryRequest_builder{
						ItemId: proto.String(id),
					}.Build())
				}
			}
		}
		writeSubsonic(w, r, nil)
	})
	handle("unstar", func(w http.ResponseWriter, r *http.Request) {
		p.initHostClients()
		if p.musicLib != nil {
			for _, id := range append(append(r.URL.Query()["id"], r.URL.Query()["albumId"]...), r.URL.Query()["artistId"]...) {
				if strings.TrimSpace(id) != "" {
					_, _ = p.musicLib.RemoveFromMyMusicLibrary(r.Context(), musicv1.RemoveFromMyMusicLibraryRequest_builder{
						ItemId: proto.String(id),
					}.Build())
				}
			}
		}
		writeSubsonic(w, r, nil)
	})

	return mux
}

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
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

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
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"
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
	mavioUserHeader = "Mavio-User"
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
	playback   playbackv1connect.PlaybackServiceClient
	playQueues playbackv1connect.PlayQueueServiceClient
	musicLib   musicv1connect.MusicLibraryServiceClient
	musicStats musicv1connect.MusicStatsServiceClient
	userData   userv1connect.UserDataServiceClient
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
	if p.items != nil || p.playback != nil || p.hostHTTP != nil {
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
	p.playback = playbackv1connect.NewPlaybackServiceClient(cc)
	p.playQueues = playbackv1connect.NewPlayQueueServiceClient(cc)
	p.musicLib = musicv1connect.NewMusicLibraryServiceClient(cc)
	p.musicStats = musicv1connect.NewMusicStatsServiceClient(cc)
	p.userData = userv1connect.NewUserDataServiceClient(cc)
}

// withMavioUser attaches the Mavio-User header required by host UserBoundProcedures
// so every Connect RPC acts strictly as the authenticated Mavio user.
func withMavioUser(ctx context.Context, username string) context.Context {
	if strings.TrimSpace(username) == "" {
		return ctx
	}
	nctx, ci := connect.NewClientContext(ctx)
	ci.RequestHeader().Set(mavioUserHeader, strings.TrimSpace(username))
	return nctx
}

// authenticate enforces standard Subsonic auth (u + p / enc:<hex>, or u + t + s
// MD5(password+salt)) or Bearer token matching the configured subsonic_password,
// returning the resolved Mavio username to propagate in Mavio-User.
func (p *plugin) authenticate(r *http.Request) (string, int, string, bool) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	secret := strings.TrimSpace(cfg.SubsonicPassword)
	if secret == "" {
		return "", 40, "Subsonic password is not configured on this server", false
	}

	// Shared subsonic_password must be explicitly bound to a configured Mavio
	// user so callers cannot impersonate arbitrary administrators via ?u=.
	defaultUser := strings.TrimSpace(cfg.DefaultUser)
	if defaultUser == "" {
		return "", 40, "Subsonic default_user must be configured on this server", false
	}
	// Allow Authorization: Bearer <subsonic_password> for API/test clients.
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		tok := strings.TrimSpace(authz[7:])
		if subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1 {
			if u := strings.TrimSpace(r.URL.Query().Get("u")); u != "" && !strings.EqualFold(u, defaultUser) {
				return "", 40, "Wrong username or password", false
			}
			return defaultUser, 0, "", true
		}
		return "", 40, "Wrong username or password", false
	}

	q := r.URL.Query()
	u := strings.TrimSpace(q.Get("u"))
	if u == "" {
		return "", 10, "Required parameter 'u' is missing", false
	}
	if !strings.EqualFold(u, defaultUser) {
		return "", 40, "Wrong username or password", false
	}

	if tok := strings.TrimSpace(q.Get("t")); tok != "" {
		salt := q.Get("s")
		if salt == "" {
			return "", 10, "Required parameter 's' is missing", false
		}
		sum := md5.Sum([]byte(secret + salt))
		want := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(tok)), []byte(want)) == 1 {
			return defaultUser, 0, "", true
		}
		return "", 40, "Wrong username or password", false
	}

	pass := q.Get("p")
	if strings.HasPrefix(pass, "enc:") {
		decoded, err := hex.DecodeString(strings.TrimPrefix(pass, "enc:"))
		if err != nil {
			return "", 40, "Wrong username or password", false
		}
		pass = string(decoded)
	}
	if pass != "" && subtle.ConstantTimeCompare([]byte(pass), []byte(secret)) == 1 {
		return defaultUser, 0, "", true
	}
	return "", 40, "Wrong username or password", false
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

func (p *plugin) proxyHostURL(w http.ResponseWriter, r *http.Request, username, hostTarget string) {
	p.initHostClients()
	p.mu.RLock()
	hc := p.hostHTTP
	base := p.hostBase
	p.mu.RUnlock()
	if hc == nil || base == "" {
		http.Error(w, "host media client unavailable", http.StatusServiceUnavailable)
		return
	}
	target := hostTarget
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		target = base + "/" + strings.TrimLeft(target, "/")
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, nil)
	if err != nil {
		http.Error(w, "invalid media request", http.StatusBadRequest)
		return
	}
	if username != "" {
		upReq.Header.Set(mavioUserHeader, username)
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
	handle := func(ep string, fn func(w http.ResponseWriter, r *http.Request, username string)) {
		wrapped := func(w http.ResponseWriter, r *http.Request) {
			username, code, msg, ok := p.authenticate(r)
			if !ok {
				writeSubsonicError(w, r, code, msg)
				return
			}
			fn(w, r, username)
		}
		mux.HandleFunc("/rest/"+ep, wrapped)
		mux.HandleFunc("/rest/"+ep+".view", wrapped)
	}

	handle("ping", func(w http.ResponseWriter, r *http.Request, _ string) {
		writeSubsonic(w, r, nil)
	})
	handle("getOpenSubsonicExtensions", func(w http.ResponseWriter, r *http.Request, _ string) {
		writeSubsonic(w, r, map[string]any{
			"openSubsonicExtensions": []map[string]any{
				{"name": "songLyrics", "versions": []int{1}},
			},
		})
	})
	handle("getLicense", func(w http.ResponseWriter, r *http.Request, _ string) {
		writeSubsonic(w, r, map[string]any{
			"license": map[string]any{"valid": true, "email": "selfhosted@mavio.local"},
		})
	})
	handle("getMusicFolders", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		folders := []map[string]any{}
		if p.libraries != nil {
			resp, err := p.libraries.ListLibraries(withMavioUser(r.Context(), username), &libraryv1.ListLibrariesRequest{})
			if err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
			for _, lib := range resp.GetLibraries() {
				if lib.GetKind() == libraryv1.LibraryKind_LIBRARY_KIND_MUSIC {
					folders = append(folders, map[string]any{"id": lib.GetId(), "name": lib.GetName()})
				}
			}
		}
		writeSubsonic(w, r, map[string]any{"musicFolders": map[string]any{"musicFolder": folders}})
	})
	handle("getAlbumList2", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		size, _ := strconv.Atoi(r.URL.Query().Get("size"))
		if size <= 0 || size > 200 {
			size = 40
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		reqBuilder := libraryv1.ListItemsRequest_builder{
			Kinds:  []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM},
			Limit:  proto.Int32(int32(size)),
			Offset: proto.Int32(int32(offset)),
		}
		if folderID := strings.TrimSpace(r.URL.Query().Get("musicFolderId")); folderID != "" {
			reqBuilder.LibraryIds = []string{folderID}
		}
		switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type"))) {
		case "newest":
			reqBuilder.Sort = []*libraryv1.SortSpec{
				libraryv1.SortSpec_builder{
					Field:      libraryv1.SortField_SORT_FIELD_DATE_ADDED.Enum(),
					Descending: proto.Bool(true),
				}.Build(),
			}
		case "recent":
			reqBuilder.Sort = []*libraryv1.SortSpec{
				libraryv1.SortSpec_builder{
					Field:      libraryv1.SortField_SORT_FIELD_LAST_PLAYED.Enum(),
					Descending: proto.Bool(true),
				}.Build(),
			}
		case "frequent":
			reqBuilder.Sort = []*libraryv1.SortSpec{
				libraryv1.SortSpec_builder{
					Field:      libraryv1.SortField_SORT_FIELD_PLAY_COUNT.Enum(),
					Descending: proto.Bool(true),
				}.Build(),
			}
		case "alphabeticalbyname", "alphabeticalbyartist":
			reqBuilder.Sort = []*libraryv1.SortSpec{
				libraryv1.SortSpec_builder{
					Field: libraryv1.SortField_SORT_FIELD_NAME.Enum(),
				}.Build(),
			}
		case "starred":
			reqBuilder.Favorite = proto.Bool(true)
		case "byyear":
			reqBuilder.Sort = []*libraryv1.SortSpec{
				libraryv1.SortSpec_builder{
					Field:      libraryv1.SortField_SORT_FIELD_PREMIERE_DATE.Enum(),
					Descending: proto.Bool(true),
				}.Build(),
			}
		case "random":
			reqBuilder.Sort = []*libraryv1.SortSpec{
				libraryv1.SortSpec_builder{
					Field: libraryv1.SortField_SORT_FIELD_RANDOM.Enum(),
				}.Build(),
			}
		}
		albums := []map[string]any{}
		if p.items != nil {
			resp, err := p.items.ListItems(withMavioUser(r.Context(), username), reqBuilder.Build())
			if err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
			for _, it := range resp.GetItems() {
				albums = append(albums, subsonicAlbum(it))
			}
		}
		writeSubsonic(w, r, map[string]any{"albumList2": map[string]any{"album": albums}})
	})
	handle("getArtists", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		reqBuilder := libraryv1.ListItemsRequest_builder{
			Kinds: []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_MUSIC_ARTIST},
			Limit: proto.Int32(500),
		}
		if folderID := strings.TrimSpace(r.URL.Query().Get("musicFolderId")); folderID != "" {
			reqBuilder.LibraryIds = []string{folderID}
		}
		artists := []map[string]any{}
		if p.items != nil {
			resp, err := p.items.ListItems(withMavioUser(r.Context(), username), reqBuilder.Build())
			if err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
			for _, it := range resp.GetItems() {
				artists = append(artists, map[string]any{"id": it.GetId(), "name": it.GetName()})
			}
		}
		writeSubsonic(w, r, map[string]any{
			"artists": map[string]any{
				"index": []map[string]any{{"name": "#", "artist": artists}},
			},
		})
	})
	handle("getArtist", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		uCtx := withMavioUser(r.Context(), username)
		art := map[string]any{"id": id, "album": []map[string]any{}}
		if p.items != nil {
			resp, err := p.items.GetItem(uCtx, libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build())
			if err != nil {
				writeSubsonicError(w, r, 70, err.Error())
				return
			}
			if resp.HasItem() {
				it := resp.GetItem()
				art["name"] = it.GetName()
				if len(it.GetImages()) > 0 {
					art["coverArt"] = it.GetImages()[0].GetId()
				}
			}
			if albs, err := p.items.ListItems(uCtx, libraryv1.ListItemsRequest_builder{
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
	handle("getAlbum", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		uCtx := withMavioUser(r.Context(), username)
		alb := map[string]any{"id": id, "song": []map[string]any{}}
		if p.items != nil {
			resp, err := p.items.GetItem(uCtx, libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build())
			if err != nil {
				writeSubsonicError(w, r, 70, err.Error())
				return
			}
			if resp.HasItem() {
				alb = subsonicAlbum(resp.GetItem())
			}
			if trs, err := p.items.ListItems(uCtx, libraryv1.ListItemsRequest_builder{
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
	handle("getSong", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		var song map[string]any
		if p.items != nil {
			resp, err := p.items.GetItem(withMavioUser(r.Context(), username), libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build())
			if err != nil {
				writeSubsonicError(w, r, 70, err.Error())
				return
			}
			if resp.HasItem() {
				song = subsonicSong(resp.GetItem())
			}
		}
		writeSubsonic(w, r, map[string]any{"song": song})
	})
	handle("getLyricsBySongId", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		structured := []map[string]any{}
		if p.items != nil && id != "" {
			if resp, err := p.items.GetLyrics(withMavioUser(r.Context(), username), libraryv1.GetLyricsRequest_builder{ItemId: proto.String(id)}.Build()); err == nil && len(resp.GetLines()) > 0 {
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
	handle("getLyrics", func(w http.ResponseWriter, r *http.Request, _ string) {
		writeSubsonic(w, r, map[string]any{
			"lyrics": map[string]any{
				"artist": r.URL.Query().Get("artist"),
				"title":  r.URL.Query().Get("title"),
			},
		})
	})
	handle("search3", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		q := strings.TrimSpace(r.URL.Query().Get("query"))
		artists, albums, songs := []map[string]any{}, []map[string]any{}, []map[string]any{}
		if p.items != nil && q != "" {
			resp, err := p.items.ListItems(withMavioUser(r.Context(), username), libraryv1.ListItemsRequest_builder{
				Search: proto.String(q),
				Kinds: []libraryv1.ItemKind{
					libraryv1.ItemKind_ITEM_KIND_MUSIC_ARTIST,
					libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM,
					libraryv1.ItemKind_ITEM_KIND_TRACK,
				},
				Limit: proto.Int32(60),
			}.Build())
			if err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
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
		writeSubsonic(w, r, map[string]any{
			"searchResult3": map[string]any{"artist": artists, "album": albums, "song": songs},
		})
	})
	handle("getSimilarSongs2", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		songs := []map[string]any{}
		if p.musicLib != nil && id != "" {
			resp, err := p.musicLib.FindSimilarByEar(withMavioUser(r.Context(), username), musicv1.FindSimilarByEarRequest_builder{
				SeedItemId: proto.String(id),
				Limit:      proto.Int32(25),
			}.Build())
			if err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
			for _, s := range resp.GetTracks() {
				songs = append(songs, subsonicSong(s.GetTrack()))
			}
		}
		writeSubsonic(w, r, map[string]any{"similarSongs2": map[string]any{"song": songs}})
	})
	handle("getPlayQueue", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		var pq map[string]any
		if p.playQueues != nil {
			resp, err := p.playQueues.GetPlayQueue(withMavioUser(r.Context(), username), &playbackv1.GetPlayQueueRequest{})
			if err != nil && connect.CodeOf(err) != connect.CodeNotFound {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
			if resp != nil && resp.HasQueue() {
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
	handle("savePlayQueue", func(w http.ResponseWriter, r *http.Request, username string) {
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
			if _, err := p.playQueues.SavePlayQueue(withMavioUser(r.Context(), username), playbackv1.SavePlayQueueRequest_builder{
				DeviceId:     proto.String("subsonic"),
				ItemIds:      ids,
				CurrentIndex: proto.Int32(int32(curIdx)),
			}.Build()); err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
		}
		writeSubsonic(w, r, nil)
	})
	handle("getPlaylists", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		lists := []map[string]any{}
		if p.playlists != nil {
			resp, err := p.playlists.ListPlaylists(withMavioUser(r.Context(), username), &libraryv1.ListPlaylistsRequest{})
			if err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
			for _, pl := range resp.GetPlaylists() {
				lists = append(lists, map[string]any{"id": pl.GetId(), "name": pl.GetName()})
			}
		}
		writeSubsonic(w, r, map[string]any{"playlists": map[string]any{"playlist": lists}})
	})
	handle("getPlaylist", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		uCtx := withMavioUser(r.Context(), username)
		pl := map[string]any{"id": id, "entry": []map[string]any{}}
		if p.items != nil {
			if resp, err := p.items.GetItem(uCtx, libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build()); err == nil && resp.HasItem() {
				pl["name"] = resp.GetItem().GetName()
			}
		}
		entries := []map[string]any{}
		seen := map[string]bool{}
		if p.playlists != nil {
			resp, err := p.playlists.ListPlaylistEntries(uCtx, libraryv1.ListPlaylistEntriesRequest_builder{Id: proto.String(id)}.Build())
			if err != nil {
				writeSubsonicError(w, r, 70, err.Error())
				return
			}
			for _, entry := range resp.GetEntries() {
				if entry.HasItem() {
					it := entry.GetItem()
					seen[it.GetId()] = true
					entries = append(entries, subsonicSong(it))
				}
			}
		}
		// Include local tracks added via Mavio Web's cross-source mixed playlists.
		if p.musicLib != nil {
			if mresp, err := p.musicLib.ListMixedPlaylistEntries(uCtx, musicv1.ListMixedPlaylistEntriesRequest_builder{PlaylistId: proto.String(id)}.Build()); err == nil {
				for _, me := range mresp.GetEntries() {
					if me.HasItem() && !seen[me.GetItem().GetId()] {
						seen[me.GetItem().GetId()] = true
						entries = append(entries, subsonicSong(me.GetItem()))
					}
				}
			}
		}
		pl["entry"] = entries
		pl["songCount"] = len(entries)
		writeSubsonic(w, r, map[string]any{"playlist": pl})
	})
	handle("scrobble", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if p.musicStats != nil && id != "" {
			if _, err := p.musicStats.RecordPlayEvent(withMavioUser(r.Context(), username), musicv1.RecordPlayEventRequest_builder{
				ItemId:    proto.String(id),
				Completed: proto.Bool(r.URL.Query().Get("submission") != "false"),
				Source:    proto.String("subsonic"),
			}.Build()); err != nil {
				writeSubsonicError(w, r, 0, err.Error())
				return
			}
		}
		writeSubsonic(w, r, nil)
	})
	handle("stream", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		if p.playback == nil {
			writeSubsonicError(w, r, 0, "host PlaybackService unavailable")
			return
		}
		uCtx := withMavioUser(r.Context(), username)
		var maxBitrateBps int64
		if rawBR := strings.TrimSpace(r.URL.Query().Get("maxBitRate")); rawBR != "" {
			if kbps, err := strconv.ParseInt(rawBR, 10, 64); err == nil && kbps > 0 {
				maxBitrateBps = kbps * 1000
			}
		}
		var timeOffsetSec int64
		if rawOff := strings.TrimSpace(r.URL.Query().Get("timeOffset")); rawOff != "" {
			if sec, err := strconv.ParseInt(rawOff, 10, 64); err == nil && sec > 0 {
				timeOffsetSec = sec
			}
		}
		reqFormat := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
		p.mu.RLock()
		allowTranscode := p.cfg.EnableTranscoding == nil || *p.cfg.EnableTranscoding
		p.mu.RUnlock()
		if !allowTranscode {
			// When server admin disables Subsonic transcoding, ignore lossy
			// bitrate caps so direct play is preferred for regular tracks.
			maxBitrateBps = 0
		}
		pbReq := playbackv1.StartPlaybackRequest_builder{
			ItemId:       proto.String(id),
			Capabilities: subsonicAudioCapabilities(reqFormat, maxBitrateBps, timeOffsetSec, allowTranscode),
		}
		if maxBitrateBps > 0 {
			pbReq.MaxBitrate = proto.Int64(maxBitrateBps)
		}
		if timeOffsetSec > 0 {
			pbReq.StartPosition = durationpb.New(time.Duration(timeOffsetSec) * time.Second)
		}
		resp, err := p.playback.StartPlayback(uCtx, pbReq.Build())
		if err != nil {
			writeSubsonicError(w, r, 70, err.Error())
			return
		}
		if pbID := resp.GetPlaybackId(); pbID != "" {
			defer func() {
				// Pass Position=0 so releasing the HTTP stream session frees
				// server resources without falsely marking the track as played;
				// Subsonic play counts are recorded via /rest/scrobble.
				stopCtx := withMavioUser(context.Background(), username)
				_, _ = p.playback.StopPlayback(stopCtx, playbackv1.StopPlaybackRequest_builder{
					PlaybackId: proto.String(pbID),
					Position:   durationpb.New(0),
				}.Build())
			}()
		}
		streamURL := strings.TrimSpace(resp.GetUrl())
		if streamURL == "" {
			writeSubsonicError(w, r, 70, "no playable stream url")
			return
		}
		p.proxyHostURL(w, r, username, streamURL)
	})
	handle("getCoverArt", func(w http.ResponseWriter, r *http.Request, username string) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeSubsonicError(w, r, 10, "Required parameter 'id' is missing")
			return
		}
		p.proxyHostURL(w, r, username, "/images/"+url.PathEscape(id))
	})
	handle("star", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		uCtx := withMavioUser(r.Context(), username)
		ids := append(append(r.URL.Query()["id"], r.URL.Query()["albumId"]...), r.URL.Query()["artistId"]...)
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if p.userData != nil {
				if _, err := p.userData.UpdateUserData(uCtx, userv1.UpdateUserDataRequest_builder{
					ItemId:   proto.String(id),
					Favorite: proto.Bool(true),
				}.Build()); err != nil {
					writeSubsonicError(w, r, 0, err.Error())
					return
				}
			}
			if p.musicLib != nil {
				_, _ = p.musicLib.AddToMyMusicLibrary(uCtx, musicv1.AddToMyMusicLibraryRequest_builder{
					ItemId: proto.String(id),
				}.Build())
			}
		}
		writeSubsonic(w, r, nil)
	})
	handle("unstar", func(w http.ResponseWriter, r *http.Request, username string) {
		p.initHostClients()
		uCtx := withMavioUser(r.Context(), username)
		ids := append(append(r.URL.Query()["id"], r.URL.Query()["albumId"]...), r.URL.Query()["artistId"]...)
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if p.userData != nil {
				if _, err := p.userData.UpdateUserData(uCtx, userv1.UpdateUserDataRequest_builder{
					ItemId:   proto.String(id),
					Favorite: proto.Bool(false),
				}.Build()); err != nil {
					writeSubsonicError(w, r, 0, err.Error())
					return
				}
			}
			if p.musicLib != nil {
				_, _ = p.musicLib.RemoveFromMyMusicLibrary(uCtx, musicv1.RemoveFromMyMusicLibraryRequest_builder{
					ItemId: proto.String(id),
				}.Build())
			}
		}
		writeSubsonic(w, r, nil)
	})

	return mux
}

// subsonicAudioCapabilities constructs valid MEDIA_KIND_AUDIO ClientCapabilities
// matching Subsonic format/maxBitRate/timeOffset parameters and the plugin's
// enable_transcoding policy so host buf.validate and decision.Builder.Audio
// resolve direct play or progressive HTTP transcoding (including CUE slicing).
func subsonicAudioCapabilities(format string, maxBitrateBps, timeOffsetSec int64, allowTranscode bool) *playbackv1.ClientCapabilities {
	audio := playbackv1.MediaKind_MEDIA_KIND_AUDIO
	httpProto := playbackv1.Protocol_PROTOCOL_HTTP
	streaming := playbackv1.Context_CONTEXT_STREAMING

	var directPlay []*playbackv1.DirectPlayProfile
	var transcoding []*playbackv1.TranscodingProfile

	addTranscode := func(container, codec string) {
		transcoding = append(transcoding, playbackv1.TranscodingProfile_builder{
			Kind:       &audio,
			Context:    &streaming,
			Protocol:   &httpProto,
			Container:  proto.String(container),
			AudioCodec: proto.String(codec),
		}.Build())
	}

	if !allowTranscode {
		// Direct play all audio containers; keep only lossless FLAC fallback
		// so monolithic CUE sheets can still be sliced cleanly without lossy transcode.
		directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
			Kind:      &audio,
			Container: proto.String("mp3,m4a,mp4,aac,flac,wav,aiff,alac,ogg,oga,opus,webm,mka,ape,wv,dsf"),
		}.Build())
		addTranscode("flac", "flac")
		return playbackv1.ClientCapabilities_builder{
			Name:        proto.String("OpenSubsonic"),
			DirectPlay:  directPlay,
			Transcoding: transcoding,
		}.Build()
	}

	// Only allow raw direct play when no seek timeOffset is requested;
	// non-zero timeOffset requires a progressive ffmpeg seek (-ss).
	switch format {
	case "", "raw":
		if timeOffsetSec == 0 {
			directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
				Kind:      &audio,
				Container: proto.String("mp3,m4a,mp4,aac,flac,wav,aiff,alac,ogg,oga,opus,webm,mka,ape,wv,dsf"),
			}.Build())
		}
		if maxBitrateBps > 0 {
			addTranscode("mp3", "mp3")
			addTranscode("ogg", "opus")
			addTranscode("flac", "flac")
		} else {
			// Lossless progressive fallback for CUE slicing or unsupported containers.
			addTranscode("flac", "flac")
			addTranscode("mp3", "mp3")
		}
	case "mp3":
		if timeOffsetSec == 0 {
			directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
				Kind: &audio, Container: proto.String("mp3"), AudioCodec: proto.String("mp3"),
			}.Build())
		}
		addTranscode("mp3", "mp3")
	case "opus":
		if timeOffsetSec == 0 {
			directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
				Kind: &audio, Container: proto.String("ogg,opus,webm"), AudioCodec: proto.String("opus"),
			}.Build())
		}
		addTranscode("ogg", "opus")
	case "ogg", "vorbis":
		if timeOffsetSec == 0 {
			directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
				Kind: &audio, Container: proto.String("ogg,oga"), AudioCodec: proto.String("vorbis"),
			}.Build())
		}
		addTranscode("ogg", "vorbis")
	case "aac", "m4a":
		if timeOffsetSec == 0 {
			directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
				Kind: &audio, Container: proto.String("m4a,mp4,aac"), AudioCodec: proto.String("aac"),
			}.Build())
		}
		addTranscode("m4a", "aac")
	case "flac":
		if timeOffsetSec == 0 {
			directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
				Kind: &audio, Container: proto.String("flac"), AudioCodec: proto.String("flac"),
			}.Build())
		}
		addTranscode("flac", "flac")
	case "wav":
		if timeOffsetSec == 0 {
			directPlay = append(directPlay, playbackv1.DirectPlayProfile_builder{
				Kind: &audio, Container: proto.String("wav"), AudioCodec: proto.String("pcm_s16le"),
			}.Build())
		}
		addTranscode("wav", "pcm_s16le")
	default:
		addTranscode("mp3", "mp3")
		addTranscode("flac", "flac")
	}

	b := playbackv1.ClientCapabilities_builder{
		Name:        proto.String("OpenSubsonic"),
		DirectPlay:  directPlay,
		Transcoding: transcoding,
	}
	if maxBitrateBps > 0 {
		b.MaxStreamingBitrate = proto.Int64(maxBitrateBps)
		b.MusicStreamingTranscodingBitrate = proto.Int64(maxBitrateBps)
	}
	return b.Build()
}

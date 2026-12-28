package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	ytMusicOrigin = "https://music.youtube.com"
	ytWebUA       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"
	ytAndroidUA   = "com.google.android.apps.youtube.music/7.21.50 (Linux; U; Android 14) gzip"
	ytVisionUA    = "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
)

type ytClientProfile struct {
	client    map[string]any
	headers   map[string]string
	anonymous bool
}

func ytClientWebRemix(lang string) ytClientProfile {
	hl := "en"
	if strings.HasPrefix(strings.ToLower(lang), "zh") {
		hl = "zh-CN"
	}
	ver := "1." + time.Now().UTC().Format("20060102") + ".01.00"
	return ytClientProfile{
		client: map[string]any{
			"clientName":    "WEB_REMIX",
			"clientVersion": ver,
			"hl":            hl,
		},
	}
}

func ytClientAndroidMusic() ytClientProfile {
	return ytClientProfile{
		client: map[string]any{
			"clientName":        "ANDROID_MUSIC",
			"clientVersion":     "7.21.50",
			"androidSdkVersion": 34,
		},
		headers: map[string]string{
			"User-Agent": ytAndroidUA,
		},
	}
}

func ytClientVisionOS(visitorData string) ytClientProfile {
	return ytClientProfile{
		client: map[string]any{
			"clientName":    "VISIONOS",
			"clientVersion": "1.02",
			"deviceMake":    "Apple",
			"deviceModel":   "RealityDevice17,1",
			"userAgent":     ytVisionUA,
			"osName":        "visionOS",
			"osVersion":     "26.5.23O471",
			"visitorData":   visitorData,
		},
		headers: map[string]string{
			"User-Agent":               ytVisionUA,
			"X-Goog-Visitor-Id":        visitorData,
			"X-YouTube-Client-Name":    "101",
			"X-YouTube-Client-Version": "1.02",
		},
		anonymous: true,
	}
}

func (p *plugin) callInnertube(ctx context.Context, endpoint string, body map[string]any, prof ytClientProfile) (map[string]any, error) {
	payload := make(map[string]any, len(body)+1)
	for k, v := range body {
		payload[k] = v
	}
	payload["context"] = map[string]any{"client": prof.client}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.innertubeEP+"/"+endpoint+"?prettyPrint=false", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ytWebUA)
	req.Header.Set("Origin", ytMusicOrigin)
	req.Header.Set("X-Origin", ytMusicOrigin)
	if !prof.anonymous {
		applyInnertubeAuth(req, p.resolvedCred(ctx))
	}
	for k, v := range prof.headers {
		req.Header.Set(k, v)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, connect.NewError(connect.CodeUnauthenticated, "YouTube Music session expired; please sign in again")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("innertube %s: HTTP %d", endpoint, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ============================================================================
// InnerTube JSON tree traversal helpers
// ============================================================================

func ytFindAll(node any, key string) []any {
	var out []any
	var walk func(v any)
	walk = func(v any) {
		switch m := v.(type) {
		case map[string]any:
			for k, val := range m {
				if k == key {
					out = append(out, val)
				} else {
					walk(val)
				}
			}
		case []any:
			for _, item := range m {
				walk(item)
			}
		}
	}
	walk(node)
	return out
}

func ytFindOne(node any, key string) any {
	all := ytFindAll(node, key)
	if len(all) == 0 {
		return nil
	}
	return all[0]
}

func ytAsMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func ytAsSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func ytAsStr(v any) string {
	s, _ := v.(string)
	return s
}

func ytTextOf(v any) string {
	m := ytAsMap(v)
	if m == nil {
		return ""
	}
	if st := ytAsStr(m["simpleText"]); st != "" {
		return st
	}
	var b strings.Builder
	for _, r := range ytAsSlice(m["runs"]) {
		if rm := ytAsMap(r); rm != nil {
			b.WriteString(ytAsStr(rm["text"]))
		}
	}
	return b.String()
}

var ytThumbSizeRE = regexp.MustCompile(`=w\d+-h\d+[^/]*$`)

func ytImageOf(node any) string {
	list := ytAsSlice(ytFindOne(node, "thumbnails"))
	if len(list) == 0 {
		return ""
	}
	last := ytAsMap(list[len(list)-1])
	u := ytAsStr(last["url"])
	if u == "" {
		return ""
	}
	return ytThumbSizeRE.ReplaceAllString(u, "=w544-h544-l90-rj")
}

var (
	ytDurationRE = regexp.MustCompile(`^\d+(:\d+)+$`)
	ytYearRE     = regexp.MustCompile(`^\d{4}$`)
	ytSepRE      = regexp.MustCompile(`^\s*[•·,&、]\s*$`)
)

func ytMsOf(text string) int64 {
	text = strings.TrimSpace(text)
	if !ytDurationRE.MatchString(text) {
		return 0
	}
	var total int64
	for _, part := range strings.Split(text, ":") {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total * 1000
}

func ytPageTypeOf(nav any) string {
	be := ytAsMap(ytAsMap(nav)["browseEndpoint"])
	cfg := ytAsMap(ytAsMap(be["browseEndpointContextSupportedConfigs"])["browseEndpointContextMusicConfig"])
	return ytAsStr(cfg["pageType"])
}

type ytCredits struct {
	artists  []*pluginv1.MusicArtistRef
	album    *pluginv1.MusicAlbumRef
	duration int64
	names    []string
}

func ytCreditsOf(runs []any) ytCredits {
	var out ytCredits
	for _, raw := range runs {
		rm := ytAsMap(raw)
		if rm == nil {
			continue
		}
		txt := ytAsStr(rm["text"])
		if txt == "" || ytSepRE.MatchString(txt) {
			continue
		}
		nav := rm["navigationEndpoint"]
		pt := ytPageTypeOf(nav)
		bid := ytAsStr(ytAsMap(ytAsMap(nav)["browseEndpoint"])["browseId"])
		switch {
		case pt == "MUSIC_PAGE_TYPE_ARTIST" || pt == "MUSIC_PAGE_TYPE_USER_CHANNEL":
			out.artists = append(out.artists, pluginv1.MusicArtistRef_builder{
				Id:   proto.String(bid),
				Name: proto.String(txt),
			}.Build())
		case pt == "MUSIC_PAGE_TYPE_ALBUM" || pt == "MUSIC_PAGE_TYPE_AUDIOBOOK":
			out.album = pluginv1.MusicAlbumRef_builder{
				Id:   proto.String(bid),
				Name: proto.String(txt),
			}.Build()
		case ytMsOf(txt) > 0:
			out.duration = ytMsOf(txt)
		default:
			out.names = append(out.names, txt)
		}
	}
	return out
}

type ytParsedItem struct {
	kind     string // "track", "album", "artist", "playlist"
	track    *pluginv1.MusicTrack
	album    *pluginv1.MusicAlbumRef
	artist   *pluginv1.MusicArtistRef
	playlist *pluginv1.MusicPlaylistRef
}

func ytTrackFrom(id, name string, credits ytCredits, image string, unavailable bool) *pluginv1.MusicTrack {
	artists := credits.artists
	if len(artists) == 0 && len(credits.names) > 0 {
		artists = []*pluginv1.MusicArtistRef{
			pluginv1.MusicArtistRef_builder{Name: proto.String(credits.names[0])}.Build(),
		}
	}
	var alb *pluginv1.MusicAlbumRef
	if credits.album != nil {
		alb = pluginv1.MusicAlbumRef_builder{
			Id:       proto.String(credits.album.GetId()),
			Name:     proto.String(credits.album.GetName()),
			ImageUrl: proto.String(image),
		}.Build()
	}
	if image == "" && id != "" {
		image = "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg"
	}
	return pluginv1.MusicTrack_builder{
		Id:          proto.String(id),
		Title:       proto.String(name),
		Artists:     artists,
		Album:       alb,
		DurationMs:  proto.Int64(credits.duration),
		CoverUrl:    proto.String(image),
		Unavailable: proto.Bool(unavailable),
	}.Build()
}

func ytCollectionOf(nav any, name string, runs []any, image string) *ytParsedItem {
	id := ytAsStr(ytAsMap(ytAsMap(nav)["browseEndpoint"])["browseId"])
	if id == "" {
		return nil
	}
	credits := ytCreditsOf(runs)
	switch ytPageTypeOf(nav) {
	case "MUSIC_PAGE_TYPE_ARTIST", "MUSIC_PAGE_TYPE_USER_CHANNEL":
		return &ytParsedItem{
			kind: "artist",
			artist: pluginv1.MusicArtistRef_builder{
				Id:       proto.String(id),
				Name:     proto.String(name),
				ImageUrl: proto.String(image),
			}.Build(),
		}
	case "MUSIC_PAGE_TYPE_ALBUM", "MUSIC_PAGE_TYPE_AUDIOBOOK":
		released := ""
		for _, n := range credits.names {
			if ytYearRE.MatchString(n) {
				released = n
				break
			}
		}
		return &ytParsedItem{
			kind: "album",
			album: pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(id),
				Name:     proto.String(name),
				ImageUrl: proto.String(image),
				Artists:  credits.artists,
				Released: proto.String(released),
			}.Build(),
		}
	case "MUSIC_PAGE_TYPE_PLAYLIST":
		owner := ""
		if len(credits.artists) > 0 {
			owner = credits.artists[0].GetName()
		} else if len(credits.names) > 1 {
			owner = credits.names[1]
		}
		return &ytParsedItem{
			kind: "playlist",
			playlist: pluginv1.MusicPlaylistRef_builder{
				Id:       proto.String(strings.TrimPrefix(id, "VL")),
				Name:     proto.String(name),
				ImageUrl: proto.String(image),
				Owner:    proto.String(owner),
			}.Build(),
		}
	}
	return nil
}

func ytRowOf(r map[string]any) *ytParsedItem {
	flexCols := ytAsSlice(r["flexColumns"])
	cols := make([]map[string]any, 0, len(flexCols))
	for _, fc := range flexCols {
		col := ytAsMap(ytAsMap(ytAsMap(fc)["musicResponsiveListItemFlexColumnRenderer"])["text"])
		cols = append(cols, col)
	}
	if len(cols) == 0 {
		return nil
	}
	name := ytTextOf(cols[0])
	var firstNav any
	if runs0 := ytAsSlice(cols[0]["runs"]); len(runs0) > 0 {
		firstNav = ytAsMap(runs0[0])["navigationEndpoint"]
	}
	videoID := ytAsStr(ytAsMap(r["playlistItemData"])["videoId"])
	if videoID == "" {
		videoID = ytAsStr(ytAsMap(ytAsMap(firstNav)["watchEndpoint"])["videoId"])
	}
	var runs []any
	for _, c := range cols[1:] {
		runs = append(runs, ytAsSlice(c["runs"])...)
		runs = append(runs, map[string]any{"text": "•"})
	}
	credits := ytCreditsOf(runs)
	if credits.duration == 0 {
		for _, fc := range ytAsSlice(r["fixedColumns"]) {
			txt := ytTextOf(ytAsMap(ytAsMap(fc)["musicResponsiveListItemFixedColumnRenderer"])["text"])
			if ms := ytMsOf(txt); ms > 0 {
				credits.duration = ms
				break
			}
		}
	}
	image := ytImageOf(r["thumbnail"])
	if videoID != "" {
		grey := ytAsStr(r["musicItemRendererDisplayPolicy"]) == "MUSIC_ITEM_RENDERER_DISPLAY_POLICY_GREY_OUT"
		return &ytParsedItem{
			kind:  "track",
			track: ytTrackFrom(videoID, name, credits, image, grey),
		}
	}
	parsed := ytCollectionOf(r["navigationEndpoint"], name, runs, image)
	if parsed != nil && parsed.kind == "playlist" && parsed.playlist != nil {
		ytApplyPlaylistMenuOwnership(r["menu"], parsed.playlist)
	}
	return parsed
}

func ytApplyPlaylistMenuOwnership(menu any, pl *pluginv1.MusicPlaylistRef) {
	if menu == nil || pl == nil {
		return
	}
	var owned, saved bool
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if _, ok := x["deletePlaylistEndpoint"]; ok {
				owned = true
			}
			if _, ok := x["playlistEditorEndpoint"]; ok {
				owned = true
			}
			if _, ok := x["playlistEditEndpoint"]; ok {
				owned = true
			}
			if _, ok := x["likeEndpoint"]; ok {
				saved = true
			}
			if ic, ok := x["iconType"].(string); ok {
				switch ic {
				case "DELETE", "EDIT":
					owned = true
				case "LIBRARY_SAVED", "LIBRARY_REMOVE", "BOOKMARK":
					saved = true
				}
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(menu)
	if owned {
		pl.SetMine(true)
	} else if saved {
		pl.SetSaved(true)
	}
}

func ytCardOf(r map[string]any) *ytParsedItem {
	name := ytTextOf(r["title"])
	runs := ytAsSlice(ytAsMap(r["subtitle"])["runs"])
	image := ytImageOf(r["thumbnailRenderer"])
	nav := r["navigationEndpoint"]
	if vid := ytAsStr(ytAsMap(ytAsMap(nav)["watchEndpoint"])["videoId"]); vid != "" {
		credits := ytCreditsOf(runs)
		if len(credits.names) > 1 {
			credits.names = credits.names[1:]
		}
		return &ytParsedItem{
			kind:  "track",
			track: ytTrackFrom(vid, name, credits, image, false),
		}
	}
	parsed := ytCollectionOf(nav, name, runs, image)
	if parsed != nil && parsed.kind == "playlist" && parsed.playlist != nil {
		ytApplyPlaylistMenuOwnership(r["menu"], parsed.playlist)
	}
	return parsed
}

func ytItemsOf(list []any) []*ytParsedItem {
	var out []*ytParsedItem
	for _, item := range list {
		m := ytAsMap(item)
		if m == nil {
			continue
		}
		if row := ytAsMap(m["musicResponsiveListItemRenderer"]); row != nil {
			if parsed := ytRowOf(row); parsed != nil {
				out = append(out, parsed)
			}
		} else if card := ytAsMap(m["musicTwoRowItemRenderer"]); card != nil {
			if parsed := ytCardOf(card); parsed != nil {
				out = append(out, parsed)
			}
		}
	}
	return out
}

func ytNextToken(node any) string {
	if node == nil {
		return ""
	}
	if old := ytAsMap(ytFindOne(node, "nextContinuationData")); old != nil {
		if tok := ytAsStr(old["continuation"]); tok != "" {
			return tok
		}
	}
	if cmd := ytAsMap(ytFindOne(node, "continuationCommand")); cmd != nil {
		return ytAsStr(cmd["token"])
	}
	return ""
}

func ytRowsOf(answer map[string]any) ([]*ytParsedItem, string) {
	further := ytFindOne(answer, "onResponseReceivedActions")
	if further == nil {
		further = ytFindOne(answer, "musicShelfContinuation")
	}
	if further == nil {
		further = ytFindOne(answer, "musicPlaylistShelfContinuation")
	}
	if further != nil {
		conts := ytFindAll(further, "continuationItems")
		var list []any
		if len(conts) > 0 {
			list = ytAsSlice(conts[0])
		} else if fm := ytAsMap(further); fm != nil {
			list = ytAsSlice(fm["contents"])
		}
		return ytItemsOf(list), ytNextToken(further)
	}
	shelf := ytAsMap(ytFindOne(answer, "musicPlaylistShelfRenderer"))
	if shelf == nil {
		shelf = ytAsMap(ytFindOne(answer, "musicShelfRenderer"))
	}
	if shelf == nil {
		return nil, ""
	}
	return ytItemsOf(ytAsSlice(shelf["contents"])), ytNextToken(shelf)
}

func ytPanelTrack(v map[string]any) *pluginv1.MusicTrack {
	credits := ytCreditsOf(ytAsSlice(ytAsMap(v["longBylineText"])["runs"]))
	if ms := ytMsOf(ytTextOf(v["lengthText"])); ms > 0 {
		credits.duration = ms
	}
	return ytTrackFrom(ytAsStr(v["videoId"]), ytTextOf(v["title"]), credits, ytImageOf(v["thumbnail"]), false)
}

func (p *plugin) ytEnrichDurations(ctx context.Context, tracks []*pluginv1.MusicTrack) {
	var missing []string
	seen := make(map[string]struct{})
	for _, tr := range tracks {
		if tr.GetDurationMs() == 0 && tr.GetId() != "" {
			if _, ok := seen[tr.GetId()]; !ok {
				seen[tr.GetId()] = struct{}{}
				missing = append(missing, tr.GetId())
				if len(missing) >= 100 {
					break
				}
			}
		}
	}
	if len(missing) == 0 {
		return
	}
	qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	r, err := p.callInnertube(qctx, "music/get_queue", map[string]any{"videoIds": missing}, ytClientWebRemix("en"))
	if err != nil {
		return
	}
	known := make(map[string]int64)
	for _, raw := range ytFindAll(r, "playlistPanelVideoRenderer") {
		if vm := ytAsMap(raw); vm != nil {
			if vid := ytAsStr(vm["videoId"]); vid != "" {
				if ms := ytMsOf(ytTextOf(vm["lengthText"])); ms > 0 {
					known[vid] = ms
				}
			}
		}
	}
	for _, tr := range tracks {
		if tr.GetDurationMs() == 0 {
			if ms := known[tr.GetId()]; ms > 0 {
				tr.SetDurationMs(ms)
			}
		}
	}
}

func (p *plugin) ytSectionsOf(ctx context.Context, answer map[string]any) []*pluginv1.MusicSection {
	lists := append(ytFindAll(answer, "sectionListRenderer"), ytFindAll(answer, "sectionListContinuation")...)
	var sections []*pluginv1.MusicSection
	for _, rawList := range lists {
		lm := ytAsMap(rawList)
		if lm == nil {
			continue
		}
		for _, entry := range ytAsSlice(lm["contents"]) {
			em := ytAsMap(entry)
			if em == nil {
				continue
			}
			var shelf map[string]any
			for _, k := range []string{"musicCarouselShelfRenderer", "musicShelfRenderer", "musicPlaylistShelfRenderer", "gridRenderer"} {
				if s := ytAsMap(em[k]); s != nil {
					shelf = s
					break
				}
			}
			if shelf == nil {
				continue
			}
			rawItems := ytAsSlice(shelf["contents"])
			if len(rawItems) == 0 {
				rawItems = ytAsSlice(shelf["items"])
			}
			parsed := ytItemsOf(rawItems)
			if len(parsed) == 0 {
				continue
			}
			title := ytTextOf(shelf["title"])
			if title == "" {
				title = ytTextOf(ytFindOne(shelf["header"], "title"))
			}
			var tracks []*pluginv1.MusicTrack
			var albums []*pluginv1.MusicAlbumRef
			var artists []*pluginv1.MusicArtistRef
			var playlists []*pluginv1.MusicPlaylistRef
			for _, it := range parsed {
				switch it.kind {
				case "track":
					tracks = append(tracks, it.track)
				case "album":
					albums = append(albums, it.album)
				case "artist":
					artists = append(artists, it.artist)
				case "playlist":
					playlists = append(playlists, it.playlist)
				}
			}
			if len(tracks) > 0 {
				p.ytEnrichDurations(ctx, tracks)
			}
			kind := "tracks"
			switch {
			case len(tracks) > 0:
				kind = "tracks"
			case len(playlists) > 0:
				kind = "playlists"
			case len(albums) > 0:
				kind = "albums"
			case len(artists) > 0:
				kind = "artists"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:        proto.String(fmt.Sprintf("yt_sec_%d", len(sections))),
				Title:     proto.String(title),
				Kind:      proto.String(kind),
				Tracks:    tracks,
				Albums:    albums,
				Artists:   artists,
				Playlists: playlists,
			}.Build())
		}
	}
	return sections
}

// ============================================================================
// Direct VISIONOS Audio Resolution (Zero yt-dlp in the happy path!)
// ============================================================================

type ytCachedStream struct {
	url     string
	format  string
	bitrate int32
	at      time.Time
}

const ytVisitorTTL = 25 * time.Minute

func (p *plugin) getVisitorData(ctx context.Context) (string, error) {
	p.mu.RLock()
	vd := p.visitorData
	fresh := vd != "" && time.Since(p.visitorAt) < ytVisitorTTL
	p.mu.RUnlock()
	if fresh {
		return vd, nil
	}
	prof := ytClientWebRemix("en")
	prof.anonymous = true
	r, err := p.callInnertube(ctx, "visitor_id", map[string]any{}, prof)
	if err != nil {
		return "", err
	}
	vd = ytAsStr(ytAsMap(r["responseContext"])["visitorData"])
	if vd == "" {
		return "", fmt.Errorf("youtube visitor_id returned empty visitorData")
	}
	p.mu.Lock()
	p.visitorData = vd
	p.visitorAt = time.Now()
	p.mu.Unlock()
	return vd, nil
}

func (p *plugin) clearVisitorData() {
	p.mu.Lock()
	p.visitorData = ""
	p.visitorAt = time.Time{}
	p.mu.Unlock()
}

func (p *plugin) resolveVisionOSStream(ctx context.Context, videoID string, forceRefresh bool) (*ytCachedStream, error) {
	if !forceRefresh {
		p.mu.RLock()
		if cached, ok := p.streamCache[videoID]; ok && time.Since(cached.at) < 50*time.Minute {
			p.mu.RUnlock()
			return &cached, nil
		}
		p.mu.RUnlock()
	} else {
		p.mu.Lock()
		delete(p.streamCache, videoID)
		p.visitorData = ""
		p.visitorAt = time.Time{}
		p.mu.Unlock()
	}

	vd, err := p.getVisitorData(ctx)
	if err != nil {
		return nil, err
	}
	r, err := p.callInnertube(ctx, "player", map[string]any{
		"videoId":        videoID,
		"contentCheckOk": true,
		"racyCheckOk":    true,
	}, ytClientVisionOS(vd))
	if err != nil {
		p.clearVisitorData()
		return nil, err
	}
	status := ytAsMap(r["playabilityStatus"])
	if st := ytAsStr(status["status"]); st != "OK" {
		reason := ytAsStr(status["reason"])
		if reason == "" {
			reason = "playabilityStatus=" + st
		}
		if st == "UNPLAYABLE" || st == "ERROR" {
			return nil, connect.NewError(connect.CodeNotFound, reason)
		}
		p.clearVisitorData()
		return nil, fmt.Errorf("youtube visionOS: %s", reason)
	}

	formats := ytAsSlice(ytAsMap(r["streamingData"])["adaptiveFormats"])
	var bestURL, bestFmt string
	var bestBitrate int32
	for _, rawF := range formats {
		f := ytAsMap(rawF)
		if f == nil {
			continue
		}
		mime := ytAsStr(f["mimeType"])
		u := ytAsStr(f["url"])
		if !strings.HasPrefix(mime, "audio/") || u == "" {
			continue
		}
		if drc, _ := f["isDrc"].(bool); drc {
			continue
		}
		if at := ytAsMap(f["audioTrack"]); at != nil {
			if isDef, ok := at["audioIsDefault"].(bool); ok && !isDef {
				continue
			}
		}
		brF, _ := f["bitrate"].(float64)
		br := int32(brF / 1000)
		// Prefer audio/mp4 (m4a) when within 25 kbps of the highest stream so
		// Safari/WebKit/iOS and Chrome all play cleanly regardless of list order.
		ext := "webm"
		if strings.Contains(mime, "mp4") {
			ext = "m4a"
		}
		better := false
		switch {
		case bestURL == "":
			better = true
		case ext == "m4a" && bestFmt != "m4a":
			better = br >= bestBitrate-25
		case ext != "m4a" && bestFmt == "m4a":
			better = br > bestBitrate+25
		default:
			better = br > bestBitrate
		}
		if better {
			bestURL = u
			bestFmt = ext
			bestBitrate = br
		}
	}
	if bestURL == "" {
		p.clearVisitorData()
		return nil, fmt.Errorf("youtube visionOS listed no direct audio formats")
	}

	entry := ytCachedStream{url: bestURL, format: bestFmt, bitrate: bestBitrate, at: time.Now()}
	p.mu.Lock()
	if p.streamCache == nil {
		p.streamCache = make(map[string]ytCachedStream)
	}
	p.streamCache[videoID] = entry
	p.mu.Unlock()
	return &entry, nil
}

func (p *plugin) resolveYtDlpFallback(ctx context.Context, videoID string) (string, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()
	cred := p.resolvedCred(ctx)

	args := []string{"--no-warnings", "--no-playlist", "--no-progress"}
	if cred.CookiesTxt != "" {
		args = append(args, "--extractor-args", "youtube:player_client=web_safari", "-f", "bestaudio[protocol^=m3u8]/bestaudio[ext=m4a]/bestaudio")
	} else {
		args = append(args, "--extractor-args", "youtube:skip=hls,dash", "-f", "bestaudio[ext=m4a]/bestaudio[protocol^=http]/bestaudio")
	}
	if cfg.Proxy != "" {
		args = append(args, "--proxy", cfg.Proxy)
	}
	if bg := p.bgutilURL(ctx); bg != "" {
		args = append(args, "--extractor-args", "youtubepot-bgutilhttp:base_url="+bg)
	} else if cfg.POToken != "" {
		args = append(args, "--extractor-args", "youtube:po_token=web+"+cfg.POToken)
	}
	for _, rt := range []string{"deno", "node", "bun"} {
		if path, err := exec.LookPath(rt); err == nil {
			args = append(args, "--js-runtimes", rt+":"+path)
			break
		}
	}
	if cred.CookiesTxt != "" {
		if cookiePath, cleanup, err := writeTempCookies(cred.CookiesTxt); err == nil {
			defer cleanup()
			args = append(args, "--cookies", cookiePath)
		}
	}
	args = append(args, "-g", "https://www.youtube.com/watch?v="+videoID)
	ytBin, _ := p.resolveYtDlpBin()
	out, err := exec.CommandContext(ctx, ytBin, args...).Output()
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines {
		if u := strings.TrimSpace(line); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			return u, nil
		}
	}
	return strings.TrimSpace(string(out)), nil
}

// ============================================================================
// LyricsProviderService (Better Lyrics Apple Music TTML + ANDROID_MUSIC LRC)
// ============================================================================

func (p *plugin) fetchBetterLyricsTTML(ctx context.Context, track *pluginv1.MusicTrack) string {
	if track == nil || track.GetTitle() == "" {
		return ""
	}
	var artistNames []string
	for _, a := range track.GetArtists() {
		if a.GetName() != "" {
			artistNames = append(artistNames, a.GetName())
		}
	}
	q := url.Values{
		"s": {track.GetTitle()},
		"a": {strings.Join(artistNames, ", ")},
	}
	if alb := track.GetAlbum().GetName(); alb != "" {
		q.Set("al", alb)
	}
	if d := track.GetDurationMs(); d > 0 {
		q.Set("d", strconv.FormatInt((d+500)/1000, 10))
	}
	ep := p.betterLyricsEP
	if ep == "" {
		ep = "https://api.betterlyrics.org"
	}
	lctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(lctx, http.MethodGet, ep+"/getLyrics?"+q.Encode(), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mavio (https://github.com/mavioai/mavio)")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var payload struct {
		TTML string `json:"ttml"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload) != nil {
		return ""
	}
	return strings.TrimSpace(payload.TTML)
}

func (p *plugin) fetchAndroidMusicLyrics(ctx context.Context, next map[string]any, prof ytClientProfile) (content string, synced bool) {
	var lyricsID string
	for _, b := range ytFindAll(next, "browseId") {
		if s := ytAsStr(b); strings.HasPrefix(s, "MPLY") {
			lyricsID = s
			break
		}
	}
	if lyricsID == "" {
		return "", false
	}
	r, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": lyricsID}, prof)
	if err != nil {
		return "", false
	}
	if timed := ytAsSlice(ytFindOne(r, "timedLyricsData")); len(timed) > 0 {
		var b strings.Builder
		for _, raw := range timed {
			m := ytAsMap(raw)
			line := strings.TrimSpace(ytAsStr(m["lyricLine"]))
			if line == "" {
				continue
			}
			startStr := ytAsStr(ytAsMap(m["cueRange"])["startTimeMilliseconds"])
			ms, err := strconv.ParseInt(startStr, 10, 64)
			if err != nil || ms < 0 {
				continue
			}
			minPart := ms / 60000
			secPart := (ms % 60000) / 1000
			csPart := (ms % 1000) / 10
			fmt.Fprintf(&b, "[%02d:%02d.%02d]%s\n", minPart, secPart, csPart, line)
		}
		if b.Len() > 0 {
			return b.String(), true
		}
	}
	// Plain unsynced lyrics fallback from musicDescriptionShelfRenderer.
	if shelf := ytAsMap(ytFindOne(r, "musicDescriptionShelfRenderer")); shelf != nil {
		if plain := strings.TrimSpace(ytTextOf(shelf["description"])); plain != "" {
			return plain, false
		}
	}
	return "", false
}

func (p *plugin) SearchLyrics(ctx context.Context, req *pluginv1.SearchLyricsRequest) (*pluginv1.SearchLyricsResponse, error) {
	q := strings.TrimSpace(req.GetName())
	if len(req.GetArtists()) > 0 {
		q = req.GetArtists()[0] + " " + q
	}
	if q == "" {
		return &pluginv1.SearchLyricsResponse{}, nil
	}
	tracks, _, err := p.ytSearchKind(ctx, q, "tracks", 5, "en")
	if err != nil {
		return &pluginv1.SearchLyricsResponse{}, nil
	}
	out := make([]*pluginv1.RemoteLyrics, 0, len(tracks))
	for i, tr := range tracks {
		var arts []string
		for _, a := range tr.GetArtists() {
			arts = append(arts, a.GetName())
		}
		out = append(out, pluginv1.RemoteLyrics_builder{
			Id:       proto.String(tr.GetId()),
			Name:     proto.String(tr.GetTitle()),
			Artists:  arts,
			Album:    proto.String(tr.GetAlbum().GetName()),
			Duration: durationpb.New(time.Duration(tr.GetDurationMs()) * time.Millisecond),
			Synced:   proto.Bool(true),
			Score:    proto.Float64(max(0.5, 0.92-float64(i)*0.08)),
		}.Build())
	}
	return pluginv1.SearchLyricsResponse_builder{Lyrics: out}.Build(), nil
}

func (p *plugin) DownloadLyrics(ctx context.Context, req *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing video id")
	}
	prof := ytClientAndroidMusic()
	next, err := p.callInnertube(ctx, "next", map[string]any{"videoId": id, "isAudioOnly": true}, prof)
	if err != nil {
		prof = ytClientWebRemix("en")
		next, err = p.callInnertube(ctx, "next", map[string]any{"videoId": id, "isAudioOnly": true}, prof)
		if err != nil {
			return nil, err
		}
	}
	var playing *pluginv1.MusicTrack
	for _, raw := range ytFindAll(next, "playlistPanelVideoRenderer") {
		if vm := ytAsMap(raw); vm != nil && ytAsStr(vm["videoId"]) == id {
			playing = ytPanelTrack(vm)
			break
		}
	}

	// Only query Better Lyrics when a custom/test endpoint is explicitly set;
	// public api.betterlyrics.org now requires an X-API-Key (HTTP 401 after ~4s).
	var ttml, content string
	var synced bool
	if p.betterLyricsEP != "" {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			ttml = p.fetchBetterLyricsTTML(ctx, playing)
		}()
		go func() {
			defer wg.Done()
			content, synced = p.fetchAndroidMusicLyrics(ctx, next, prof)
		}()
		wg.Wait()
	} else {
		content, synced = p.fetchAndroidMusicLyrics(ctx, next, prof)
	}

	if ttml != "" && strings.Contains(ttml, "<p") {
		return pluginv1.DownloadLyricsResponse_builder{
			Content: proto.String(ttml),
			Synced:  proto.Bool(true),
			Format:  proto.String("ttml"),
		}.Build(), nil
	}
	if content != "" {
		format := "txt"
		if synced {
			format = "lrc"
		}
		return pluginv1.DownloadLyricsResponse_builder{
			Content: proto.String(content),
			Synced:  proto.Bool(synced),
			Format:  proto.String(format),
		}.Build(), nil
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no lyrics for %s", id)
}

// ============================================================================
// YouTube Web Comments (www.youtube.com/youtubei/v1/next)
// ============================================================================

const ytWebOrigin = "https://www.youtube.com"

func (p *plugin) callYouTubeWeb(ctx context.Context, endpoint string, body map[string]any) (map[string]any, error) {
	ep := p.youtubeWebEP
	if ep == "" {
		ep = ytWebOrigin + "/youtubei/v1"
	}
	payload := make(map[string]any, len(body)+1)
	for k, v := range body {
		payload[k] = v
	}
	payload["context"] = map[string]any{
		"client": map[string]any{
			"clientName":    "WEB",
			"clientVersion": "2." + time.Now().UTC().Format("20060102") + ".00.00",
			"hl":            "zh-CN",
			"gl":            "US",
		},
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/"+endpoint+"?prettyPrint=false", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ytWebUA)
	req.Header.Set("Origin", ytWebOrigin)
	req.Header.Set("X-Origin", ytWebOrigin)
	req.Header.Set("Referer", ytWebOrigin+"/")
	applyInnertubeAuthOrigin(req, p.resolvedCred(ctx), ytWebOrigin)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube web %s: HTTP %d", endpoint, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

var (
	ytCountRE   = regexp.MustCompile(`(?i)([\d,.]+)\s*(万|萬|亿|億|k|m|b)?`)
	ytRelTimeRE = regexp.MustCompile(`(?i)(\d+)\s*(秒|分钟|分鐘|小时|小時|天|周|週|个月|個月|年|seconds?|minutes?|hours?|days?|weeks?|months?|years?)`)
)

func parseYouTubeCount(s string) int32 {
	m := ytCountRE.FindStringSubmatch(strings.TrimSpace(s))
	if len(m) < 2 {
		return 0
	}
	numStr := strings.ReplaceAll(m[1], ",", "")
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil || val < 0 {
		return 0
	}
	switch strings.ToLower(m[2]) {
	case "k":
		val *= 1_000
	case "万", "萬":
		val *= 10_000
	case "m":
		val *= 1_000_000
	case "亿", "億":
		val *= 100_000_000
	case "b":
		val *= 1_000_000_000
	}
	if val > 2_000_000_000 {
		return 2_000_000_000
	}
	return int32(val)
}

func parseYouTubeRelativeTimeMs(s string, now time.Time) int64 {
	m := ytRelTimeRE.FindStringSubmatch(s)
	if len(m) < 3 {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0
	}
	unit := strings.ToLower(m[2])
	var d time.Duration
	switch {
	case strings.HasPrefix(unit, "second") || unit == "秒":
		d = time.Duration(n) * time.Second
	case strings.HasPrefix(unit, "minute") || unit == "分钟" || unit == "分鐘":
		d = time.Duration(n) * time.Minute
	case strings.HasPrefix(unit, "hour") || unit == "小时" || unit == "小時":
		d = time.Duration(n) * time.Hour
	case strings.HasPrefix(unit, "day") || unit == "天":
		d = time.Duration(n) * 24 * time.Hour
	case strings.HasPrefix(unit, "week") || unit == "周" || unit == "週":
		d = time.Duration(n) * 7 * 24 * time.Hour
	case strings.HasPrefix(unit, "month") || unit == "个月" || unit == "個月":
		d = time.Duration(n) * 30 * 24 * time.Hour
	case strings.HasPrefix(unit, "year") || unit == "年":
		d = time.Duration(n) * 365 * 24 * time.Hour
	default:
		return 0
	}
	return now.Add(-d).UnixMilli()
}

func ytExtractCommentsTokenAndTotal(next map[string]any) (token string, total int32) {
	for _, raw := range ytAsSlice(next["engagementPanels"]) {
		panel := ytAsMap(ytAsMap(raw)["engagementPanelSectionListRenderer"])
		if panel == nil || ytAsStr(panel["panelIdentifier"]) != "engagement-panel-comments-section" {
			continue
		}
		if hdr := ytAsMap(ytFindOne(panel["header"], "engagementPanelTitleHeaderRenderer")); hdr != nil {
			total = parseYouTubeCount(ytTextOf(hdr["contextualInfo"]))
		}
		if tok := ytNextToken(panel); tok != "" {
			return tok, total
		}
	}
	for _, raw := range ytFindAll(next, "itemSectionRenderer") {
		sec := ytAsMap(raw)
		if sec == nil || ytAsStr(sec["sectionIdentifier"]) != "comment-item-section" {
			continue
		}
		if tok := ytNextToken(sec); tok != "" {
			return tok, total
		}
	}
	return "", total
}

func ytParseCommentsPage(page map[string]any, now time.Time) (comments []*pluginv1.MusicComment, nextCursor string, total int32) {
	if hdr := ytAsMap(ytFindOne(page, "commentsHeaderRenderer")); hdr != nil {
		if t := parseYouTubeCount(ytTextOf(hdr["countText"])); t > 0 {
			total = t
		}
	}

	seen := map[string]struct{}{}
	// Modern YouTube entityBatchUpdate format (commentEntityPayload).
	for _, raw := range ytFindAll(page, "commentEntityPayload") {
		m := ytAsMap(raw)
		if m == nil {
			continue
		}
		props := ytAsMap(m["properties"])
		author := ytAsMap(m["author"])
		toolbar := ytAsMap(m["toolbar"])
		id := ytAsStr(props["commentId"])
		text := strings.TrimSpace(ytAsStr(ytAsMap(props["content"])["content"]))
		if text == "" {
			continue
		}
		if id == "" {
			id = fmt.Sprintf("yt-%d", len(comments))
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		authorName := strings.TrimPrefix(strings.TrimSpace(ytAsStr(author["displayName"])), "@")
		if authorName == "" {
			authorName = "YouTube"
		}
		avatar := ytAsStr(author["avatarThumbnailUrl"])
		likes := parseYouTubeCount(ytAsStr(toolbar["likeCountNotliked"]))
		if likes == 0 {
			likes = parseYouTubeCount(ytAsStr(toolbar["likeCountA11y"]))
		}
		timeMs := parseYouTubeRelativeTimeMs(ytAsStr(props["publishedTime"]), now)
		comments = append(comments, pluginv1.MusicComment_builder{
			Id:        proto.String(id),
			Author:    proto.String(authorName),
			AvatarUrl: proto.String(avatar),
			Text:      proto.String(text),
			TimeMs:    proto.Int64(timeMs),
			Likes:     proto.Int32(likes),
			Section:   proto.String("latest"),
		}.Build())
	}

	// Legacy commentRenderer fallback.
	if len(comments) == 0 {
		for _, raw := range ytFindAll(page, "commentRenderer") {
			m := ytAsMap(raw)
			if m == nil {
				continue
			}
			id := ytAsStr(m["commentId"])
			text := strings.TrimSpace(ytTextOf(m["contentText"]))
			if text == "" {
				continue
			}
			if id == "" {
				id = fmt.Sprintf("yt-%d", len(comments))
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			authorName := strings.TrimPrefix(strings.TrimSpace(ytTextOf(m["authorText"])), "@")
			if authorName == "" {
				authorName = "YouTube"
			}
			avatar := ytImageOf(m["authorThumbnail"])
			likes := parseYouTubeCount(ytTextOf(m["voteCount"]))
			timeMs := parseYouTubeRelativeTimeMs(ytTextOf(m["publishedTimeText"]), now)
			comments = append(comments, pluginv1.MusicComment_builder{
				Id:        proto.String(id),
				Author:    proto.String(authorName),
				AvatarUrl: proto.String(avatar),
				Text:      proto.String(text),
				TimeMs:    proto.Int64(timeMs),
				Likes:     proto.Int32(likes),
				Section:   proto.String("latest"),
			}.Build())
		}
	}

	// Extract next-page continuation token (top-level comments list, ignoring reply continuations).
	for _, raw := range ytFindAll(page, "continuationItems") {
		items := ytAsSlice(raw)
		for _, item := range items {
			if ci := ytAsMap(ytAsMap(item)["continuationItemRenderer"]); ci != nil {
				if tok := ytNextToken(ci); tok != "" {
					nextCursor = tok
				}
			}
		}
	}
	return comments, nextCursor, total
}

func (p *plugin) fetchYouTubeComments(ctx context.Context, videoID, cursor string) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	token := strings.TrimSpace(cursor)
	var total int32
	if token == "" {
		next, err := p.callYouTubeWeb(ctx, "next", map[string]any{"videoId": videoID})
		if err != nil {
			return &pluginv1.GetMusicTrackCommentsResponse{}, nil
		}
		token, total = ytExtractCommentsTokenAndTotal(next)
		if token == "" {
			return &pluginv1.GetMusicTrackCommentsResponse{}, nil
		}
	}
	page, err := p.callYouTubeWeb(ctx, "next", map[string]any{"continuation": token})
	if err != nil {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	comments, nextCursor, pageTotal := ytParseCommentsPage(page, time.Now())
	if pageTotal > 0 {
		total = pageTotal
	}
	if total == 0 && len(comments) > 0 {
		total = int32(len(comments))
	}
	return pluginv1.GetMusicTrackCommentsResponse_builder{
		Comments:   comments,
		Total:      proto.Int32(total),
		HasMore:    proto.Bool(nextCursor != "" && len(comments) > 0),
		NextCursor: proto.String(nextCursor),
	}.Build(), nil
}

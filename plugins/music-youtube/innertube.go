package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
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
	ytWebOrigin   = "https://www.youtube.com"
	ytWebUA       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"
	ytAndroidUA   = "com.google.android.apps.youtube.music/7.21.50 (Linux; U; Android 14) gzip"
	ytAndroidVRUA = "com.google.android.apps.youtube.vr.oculus/1.61.48 (Linux; U; Android 12L; eureka-user Build/SQ3A.220605.009.A1) gzip"
	ytIOSUA       = "com.google.ios.youtube/20.10.4 (iPhone16,2; U; CPU iOS 18_3_2 like Mac OS X;)"
	ytTVUA        = "Mozilla/5.0 (ChromiumStylePlatform) Cobalt/Version"
	ytVisionUA    = "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
)

type ytClientProfile struct {
	client    map[string]any
	headers   map[string]string
	origin    string
	useWebEP  bool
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

func ytClientVisionOS(visitorData string, anonymous bool) ytClientProfile {
	cli := map[string]any{
		"clientName":    "VISIONOS",
		"clientVersion": "1.02",
		"deviceMake":    "Apple",
		"deviceModel":   "RealityDevice17,1",
		"userAgent":     ytVisionUA,
		"osName":        "visionOS",
		"osVersion":     "26.5.23O471",
	}
	hdrs := map[string]string{
		"User-Agent":               ytVisionUA,
		"X-YouTube-Client-Name":    "101",
		"X-YouTube-Client-Version": "1.02",
	}
	if visitorData != "" {
		cli["visitorData"] = visitorData
		hdrs["X-Goog-Visitor-Id"] = visitorData
	}
	return ytClientProfile{
		client:    cli,
		headers:   hdrs,
		origin:    ytWebOrigin,
		useWebEP:  true,
		anonymous: anonymous,
	}
}

func ytClientAndroidVR(visitorData string, anonymous bool) ytClientProfile {
	cli := map[string]any{
		"clientName":        "ANDROID_VR",
		"clientVersion":     "1.61.48",
		"deviceMake":        "Oculus",
		"deviceModel":       "Quest 3",
		"osName":            "Android",
		"osVersion":         "12L",
		"androidSdkVersion": 32,
		"hl":                "en",
		"gl":                "US",
	}
	hdrs := map[string]string{
		"User-Agent":               ytAndroidVRUA,
		"X-YouTube-Client-Name":    "28",
		"X-YouTube-Client-Version": "1.61.48",
	}
	if visitorData != "" {
		cli["visitorData"] = visitorData
		hdrs["X-Goog-Visitor-Id"] = visitorData
	}
	return ytClientProfile{
		client:    cli,
		headers:   hdrs,
		origin:    ytWebOrigin,
		useWebEP:  true,
		anonymous: anonymous,
	}
}

func ytClientIOS(visitorData string) ytClientProfile {
	cli := map[string]any{
		"clientName":    "IOS",
		"clientVersion": "20.10.4",
		"deviceMake":    "Apple",
		"deviceModel":   "iPhone16,2",
		"osName":        "iPhone",
		"osVersion":     "18.3.2.22D82",
		"hl":            "en",
		"gl":            "US",
	}
	hdrs := map[string]string{
		"User-Agent":               ytIOSUA,
		"X-YouTube-Client-Name":    "5",
		"X-YouTube-Client-Version": "20.10.4",
	}
	if visitorData != "" {
		cli["visitorData"] = visitorData
		hdrs["X-Goog-Visitor-Id"] = visitorData
	}
	return ytClientProfile{
		client:    cli,
		headers:   hdrs,
		origin:    ytWebOrigin,
		useWebEP:  true,
		anonymous: true,
	}
}

func ytClientTVHTML5(visitorData string) ytClientProfile {
	cli := map[string]any{
		"clientName":    "TVHTML5",
		"clientVersion": "7.20250319.10.00",
		"hl":            "en",
		"gl":            "US",
	}
	hdrs := map[string]string{
		"User-Agent":               ytTVUA,
		"X-YouTube-Client-Name":    "7",
		"X-YouTube-Client-Version": "7.20250319.10.00",
	}
	if visitorData != "" {
		cli["visitorData"] = visitorData
		hdrs["X-Goog-Visitor-Id"] = visitorData
	}
	return ytClientProfile{
		client:    cli,
		headers:   hdrs,
		origin:    ytWebOrigin,
		useWebEP:  true,
		anonymous: false,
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
	base := p.innertubeEP
	if prof.useWebEP && p.youtubeWebEP != "" && (p.innertubeEP == "https://music.youtube.com/youtubei/v1" || p.youtubeWebEP != "https://www.youtube.com/youtubei/v1") {
		base = p.youtubeWebEP
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/"+endpoint+"?prettyPrint=false", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	origin := prof.origin
	if origin == "" {
		origin = ytMusicOrigin
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ytWebUA)
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Origin", origin)
	if !prof.anonymous {
		applyInnertubeAuthOrigin(req, p.resolvedCred(ctx), origin)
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
			for _, k := range slices.Sorted(maps.Keys(m)) {
				val := m[k]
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
		MvId:        proto.String(id),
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
	if videoID == "" {
		videoID = ytAsStr(ytAsMap(ytFindOne(r["overlay"], "watchEndpoint"))["videoId"])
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

func ytCardShelfOf(r map[string]any) *ytParsedItem {
	name := ytTextOf(r["title"])
	if name == "" {
		return nil
	}
	runs := ytAsSlice(ytAsMap(r["subtitle"])["runs"])
	image := ytImageOf(r["thumbnail"])
	var nav any
	if titleRuns := ytAsSlice(ytAsMap(r["title"])["runs"]); len(titleRuns) > 0 {
		nav = ytAsMap(titleRuns[0])["navigationEndpoint"]
	}
	if nav == nil {
		nav = r["onTap"]
	}
	if vid := ytAsStr(ytAsMap(ytAsMap(nav)["watchEndpoint"])["videoId"]); vid != "" {
		credits := ytCreditsOf(runs)
		return &ytParsedItem{
			kind:  "track",
			track: ytTrackFrom(vid, name, credits, image, false),
		}
	}
	return ytCollectionOf(nav, name, runs, image)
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
	var out []*ytParsedItem
	seenTrack := map[string]bool{}
	if topCard := ytAsMap(ytFindOne(answer, "musicCardShelfRenderer")); topCard != nil {
		if parsed := ytCardShelfOf(topCard); parsed != nil {
			out = append(out, parsed)
			if parsed.kind == "track" && parsed.track != nil && parsed.track.GetId() != "" {
				seenTrack[parsed.track.GetId()] = true
			}
		}
	}
	shelf := ytAsMap(ytFindOne(answer, "musicPlaylistShelfRenderer"))
	if shelf == nil {
		shelf = ytAsMap(ytFindOne(answer, "musicShelfRenderer"))
	}
	if shelf == nil {
		return out, ""
	}
	for _, it := range ytItemsOf(ytAsSlice(shelf["contents"])) {
		if it.kind == "track" && it.track != nil && seenTrack[it.track.GetId()] {
			continue
		}
		out = append(out, it)
	}
	return out, ytNextToken(shelf)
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
// Tier 1: Pure-Go Multi-Client InnerTube Audio Resolution + bgutil-pot PO Token
// Tier 2: Optional yt-dlp Container HTTP Fallback (Zero Host Binaries)
// ============================================================================

type ytCachedStream struct {
	url        string
	format     string
	bitrate    int32
	headers    map[string]string
	sourceName string
	at         time.Time
}

const (
	ytVisitorTTL = 25 * time.Minute
	ytPOTokenTTL = 20 * time.Minute
)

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

// resolvePOToken returns a Proof-of-Origin token from the optional bgutil-pot
// container (POST /get_pot).
func (p *plugin) resolvePOToken(ctx context.Context, binding string, forceRefresh bool) string {
	bg := p.bgutilURL(ctx)
	if bg == "" {
		return ""
	}
	cacheKey := binding
	if cacheKey == "" {
		cacheKey = "_default"
	}
	if !forceRefresh {
		p.mu.RLock()
		if entry, ok := p.poTokenCache[cacheKey]; ok && time.Now().Before(entry.expires) && entry.token != "" {
			p.mu.RUnlock()
			return entry.token
		}
		p.mu.RUnlock()
	}
	bodyMap := map[string]any{"bypass_cache": forceRefresh}
	if binding != "" {
		bodyMap["content_binding"] = binding
	}
	rawReq, _ := json.Marshal(bodyMap)
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodPost, bg+"/get_pot", bytes.NewReader(rawReq))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.localHTTP().Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var out struct {
		POToken   string `json:"poToken"`
		ExpiresAt string `json:"expiresAt"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out) != nil || strings.TrimSpace(out.POToken) == "" {
		return ""
	}
	tok := strings.TrimSpace(out.POToken)
	exp := time.Now().Add(ytPOTokenTTL)
	if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(out.ExpiresAt)); err == nil {
		if d := time.Until(ts) - 2*time.Minute; d > time.Minute {
			if d > 6*time.Hour {
				d = 6 * time.Hour
			}
			exp = time.Now().Add(d)
		}
	}
	p.mu.Lock()
	if p.poTokenCache == nil {
		p.poTokenCache = make(map[string]ytCachedPOToken)
	}
	if len(p.poTokenCache) >= 64 {
		clear(p.poTokenCache)
	}
	p.poTokenCache[cacheKey] = ytCachedPOToken{token: tok, binding: binding, expires: exp}
	p.mu.Unlock()
	return tok
}

func isDefinitiveUnavailable(status, reason string) bool {
	if status != "UNPLAYABLE" && status != "ERROR" {
		return false
	}
	low := strings.ToLower(reason)
	// Bot checks, sign-in walls, age gates and premium gates should fall through
	// to other clients or the optional yt-dlp container rather than aborting.
	for _, retryable := range []string{"bot", "sign in", "login", "confirm", "age", "members", "premium"} {
		if strings.Contains(low, retryable) {
			return false
		}
	}
	for _, hard := range []string{"unavailable", "removed", "private", "does not exist", "deleted", "terminated"} {
		if strings.Contains(low, hard) {
			return true
		}
	}
	return false
}

func pickBestAudioFormat(playerResp map[string]any) (bestURL, bestFmt string, bestBitrate int32) {
	formats := ytAsSlice(ytAsMap(playerResp["streamingData"])["adaptiveFormats"])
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
	return bestURL, bestFmt, bestBitrate
}

func appendPOTParam(streamURL, poToken string) string {
	if poToken == "" || !strings.Contains(streamURL, "googlevideo.com") || strings.Contains(streamURL, "pot=") {
		return streamURL
	}
	sep := "?"
	if strings.Contains(streamURL, "?") {
		sep = "&"
	}
	return streamURL + sep + "pot=" + url.QueryEscape(poToken)
}

func (p *plugin) streamCacheKey(ctx context.Context, videoID string) string {
	return p.userCacheKey(ctx) + ":" + videoID
}

// resolveVisionOSStream resolves a direct audio stream via pure-Go InnerTube
// clients (starting with authenticated clients when linked, then VISIONOS,
// ANDROID_VR and IOS) and injects a bgutil-pot PO Token when available.
func (p *plugin) resolveVisionOSStream(ctx context.Context, videoID string, forceRefresh bool) (*ytCachedStream, error) {
	return p.resolveDirectAudioStream(ctx, videoID, forceRefresh)
}

func (p *plugin) resolveDirectAudioStream(ctx context.Context, videoID string, forceRefresh bool) (*ytCachedStream, error) {
	cacheKey := p.streamCacheKey(ctx, videoID)
	if !forceRefresh {
		p.mu.RLock()
		if cached, ok := p.streamCache[cacheKey]; ok && time.Since(cached.at) < 50*time.Minute {
			p.mu.RUnlock()
			return &cached, nil
		}
		p.mu.RUnlock()
	} else {
		p.mu.Lock()
		delete(p.streamCache, cacheKey)
		p.visitorData = ""
		p.visitorAt = time.Time{}
		clear(p.poTokenCache)
		p.mu.Unlock()
	}

	vd, _ := p.getVisitorData(ctx)
	binding := vd
	if binding == "" {
		binding = videoID
	}
	poToken := p.resolvePOToken(ctx, binding, forceRefresh)
	cred := p.resolvedCred(ctx)

	type attempt struct {
		name string
		prof ytClientProfile
		ua   string
	}
	var attempts []attempt
	if cred.AccessToken != "" {
		attempts = append(attempts,
			attempt{name: "tvhtml5-oauth", prof: ytClientTVHTML5(vd), ua: ytTVUA},
			attempt{name: "android-vr-oauth", prof: ytClientAndroidVR(vd, false), ua: ytAndroidVRUA},
		)
	} else if cred.CookiesTxt != "" {
		// VISIONOS rejects web SAPISIDHASH cookies with HTTP 400; use TVHTML5
		// on www.youtube.com for cookie-authenticated playback first.
		attempts = append(attempts,
			attempt{name: "tvhtml5-cookie", prof: ytClientTVHTML5(vd), ua: ytTVUA},
		)
	}
	attempts = append(attempts,
		attempt{name: "visionos", prof: ytClientVisionOS(vd, true), ua: ytVisionUA},
		attempt{name: "android-vr", prof: ytClientAndroidVR(vd, true), ua: ytAndroidVRUA},
	)
	hasContainer := p.ytdlpURL(ctx) != ""
	// When no optional yt-dlp container is running, also try IOS as a last pure-Go attempt.
	if !hasContainer {
		attempts = append(attempts, attempt{name: "ios", prof: ytClientIOS(vd), ua: ytIOSUA})
	}

	var lastErr error
	gated := 0
	for _, a := range attempts {
		body := map[string]any{
			"videoId":        videoID,
			"contentCheckOk": true,
			"racyCheckOk":    true,
		}
		if poToken != "" {
			body["serviceIntegrityDimensions"] = map[string]any{"poToken": poToken}
		}
		actx, acancel := context.WithTimeout(ctx, 4*time.Second)
		r, err := p.callInnertube(actx, "player", body, a.prof)
		acancel()
		if err != nil {
			lastErr = fmt.Errorf("youtube %s: %w", a.name, err)
			gated++
			if gated >= 2 && hasContainer {
				break
			}
			continue
		}
		status := ytAsMap(r["playabilityStatus"])
		st := ytAsStr(status["status"])
		if st != "OK" {
			reason := ytAsStr(status["reason"])
			if reason == "" {
				reason = "playabilityStatus=" + st
			}
			if isDefinitiveUnavailable(st, reason) {
				return nil, connect.NewError(connect.CodeNotFound, reason)
			}
			lastErr = fmt.Errorf("youtube %s: %s", a.name, reason)
			low := strings.ToLower(reason)
			if strings.Contains(low, "bot") || st == "LOGIN_REQUIRED" {
				gated++
				// Once 2 clients hit the IP bot/login gate and yt-dlp container is available,
				// hand off quickly instead of burning the stream budget on remaining clients.
				if gated >= 2 && hasContainer {
					break
				}
			}
			continue
		}
		bestURL, bestFmt, bestBitrate := pickBestAudioFormat(r)
		if bestURL == "" {
			lastErr = fmt.Errorf("youtube %s listed no direct audio formats", a.name)
			continue
		}
		bestURL = appendPOTParam(bestURL, poToken)
		entry := ytCachedStream{
			url:        bestURL,
			format:     bestFmt,
			bitrate:    bestBitrate,
			headers:    map[string]string{"User-Agent": a.ua},
			sourceName: "YouTube Music",
			at:         time.Now(),
		}
		p.mu.Lock()
		if p.streamCache == nil {
			p.streamCache = make(map[string]ytCachedStream)
		}
		p.streamCache[cacheKey] = entry
		p.mu.Unlock()
		return &entry, nil
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("youtube direct InnerTube returned no playable audio")
	}
	if hasContainer && gated >= 2 {
		p.mu.Lock()
		p.directBotGatedUntil = time.Now().Add(5 * time.Minute)
		p.mu.Unlock()
	}
	log.Printf("music-youtube direct stream failed video=%s auth=%t pot=%t err=%v", videoID, cred.AccessToken != "" || cred.CookiesTxt != "", poToken != "", lastErr)
	return nil, lastErr
}

// resolveYtDlpContainer resolves a direct audio URL via the optional yt-dlp
// container's HTTP API (POST /resolve), forwarding user cookies and the cached
// session-level GVS PO Token without invoking any host binaries.
func (p *plugin) resolveYtDlpContainer(ctx context.Context, videoID string, forceRefresh bool) (*ytCachedStream, error) {
	base := p.ytdlpURL(ctx)
	if base == "" {
		return nil, fmt.Errorf("optional yt-dlp container is not enabled")
	}
	cred := p.resolvedCred(ctx)

	payload := map[string]any{
		"video_id": videoID,
	}
	if cred.CookiesTxt != "" {
		payload["cookies_txt"] = cred.CookiesTxt
	}
	// Reuse the cached visitorData-bound session GVS PO Token (correct binding
	// for *.gvs tokens and avoids a duplicate bgutil-pot round-trip per track).
	binding, _ := p.getVisitorData(ctx)
	if binding == "" {
		binding = videoID
	}
	if pot := p.resolvePOToken(ctx, binding, forceRefresh); pot != "" {
		payload["po_token"] = pot
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, base+"/resolve", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.localHTTP().Do(req)
	if err != nil {
		return nil, fmt.Errorf("yt-dlp container request: %w", err)
	}
	defer resp.Body.Close()

	var out struct {
		URL     string            `json:"url"`
		Format  string            `json:"format"`
		Bitrate int32             `json:"bitrate"`
		Headers map[string]string `json:"headers"`
		Error   string            `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("yt-dlp container decode (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(out.URL) == "" {
		msg := strings.TrimSpace(out.Error)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("yt-dlp container: %s", msg)
	}

	ext := strings.ToLower(strings.TrimSpace(out.Format))
	if ext == "" || ext == "mp4" {
		ext = "m4a"
	}
	hdrs := make(map[string]string, len(out.Headers)+1)
	for k, v := range out.Headers {
		if k != "" && v != "" {
			hdrs[k] = v
		}
	}
	if hdrs["User-Agent"] == "" {
		hdrs["User-Agent"] = ytWebUA
	}
	entry := ytCachedStream{
		url:        strings.TrimSpace(out.URL),
		format:     ext,
		bitrate:    out.Bitrate,
		headers:    hdrs,
		sourceName: "YouTube Music (yt-dlp)",
		at:         time.Now(),
	}
	cacheKey := p.streamCacheKey(ctx, videoID)
	p.mu.Lock()
	if p.streamCache == nil {
		p.streamCache = make(map[string]ytCachedStream)
	}
	p.streamCache[cacheKey] = entry
	p.mu.Unlock()
	return &entry, nil
}

// resolveBestAudioStream executes Tier 1 (pure-Go multi-client InnerTube + PO
// Token) and falls back to Tier 2 (optional yt-dlp container) on bot/gate errors.
func (p *plugin) resolveBestAudioStream(ctx context.Context, videoID string, forceRefresh bool) (*ytCachedStream, error) {
	// If direct InnerTube recently hit IP bot checks and the optional yt-dlp
	// container is online, skip burning ~2-3s on doomed direct attempts per track
	// (re-probing direct InnerTube every 5 minutes or on forceRefresh).
	if !forceRefresh && p.ytdlpURL(ctx) != "" {
		cacheKey := p.streamCacheKey(ctx, videoID)
		p.mu.RLock()
		cached, hasCached := p.streamCache[cacheKey]
		skipDirect := time.Now().Before(p.directBotGatedUntil)
		p.mu.RUnlock()
		if hasCached && time.Since(cached.at) < 50*time.Minute {
			return &cached, nil
		}
		if skipDirect {
			if cont, contErr := p.resolveYtDlpContainer(ctx, videoID, false); contErr == nil && cont != nil && cont.url != "" {
				return cont, nil
			}
		}
	}
	direct, directErr := p.resolveDirectAudioStream(ctx, videoID, forceRefresh)
	if directErr == nil && direct != nil && direct.url != "" {
		return direct, nil
	}
	if connect.CodeOf(directErr) == connect.CodeNotFound {
		return nil, directErr
	}
	if cont, contErr := p.resolveYtDlpContainer(ctx, videoID, forceRefresh); contErr == nil && cont != nil && cont.url != "" {
		return cont, nil
	} else if contErr != nil {
		log.Printf("music-youtube yt-dlp container fallback failed video=%s err=%v", videoID, contErr)
	}
	if directErr != nil {
		return nil, directErr
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no playable stream for %s", videoID)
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

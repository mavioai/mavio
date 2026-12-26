package server_test

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/release"
)

// The series of the Chinese acquisition test, as SkyHook and TMDB number
// them: 庆余年 (Joy of Life), whose second season of 36 episodes releases
// name in Chinese, and 繁花 (Blossoms Shanghai), which is requested.
const (
	joyOfLifeTvdbID = 900100
	blossomsTvdbID  = 900200
	blossomsTmdbID  = 200100
)

// Douban's subjects of 庆余年's seasons, each season being a subject on
// Douban.
const (
	joyOfLifeDouban  = "25853071"
	joyOfLifeDouban2 = "34937650"
)

// doubanPlugin is scraper-douban, built once per test binary.
var doubanPlugin = processPlugin{
	name: "scraper-douban", wasm: true,
	build: sync.OnceValues(func() (string, error) { return buildScraper("scraper-douban", "") }),
}

// The plugin IDs of the metadata providers, in the order the libraries of
// the test ask them.
const (
	servarrPlugin = "dev.mavio.scraper-servarr"
	tmdbPlugin    = "dev.mavio.scraper-tmdb"
	doubanID      = "dev.mavio.scraper-douban"
)

// chineseRoutes are the answers of SkyHook, TMDB and Douban's Frodo API
// for the Chinese acquisition test. SkyHook knows 庆余年 by its English
// title alone, and TMDB not at all; Douban finds it by its IMDb ID and
// gives its Chinese title, and its second season by searching that title.
// 繁花 is a Chinese series TMDB tells the language and country of.
func chineseRoutes(t *testing.T) map[string]string {
	var episodes []map[string]any
	for n := 1; n <= 2; n++ {
		episodes = append(episodes, map[string]any{
			"tvdbId": 9101000 + n, "seasonNumber": 1, "episodeNumber": n, "title": fmt.Sprintf("第%d集", n),
			"airDate": time.Date(2019, 11, 26, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n-1).Format(time.DateOnly),
		})
	}
	for n := 1; n <= 36; n++ {
		episodes = append(episodes, map[string]any{
			"tvdbId": 9102000 + n, "seasonNumber": 2, "episodeNumber": n, "title": fmt.Sprintf("第%d集", n),
			"airDate": time.Date(2024, 5, 16, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n-1).Format(time.DateOnly),
		})
	}
	blossoms := []map[string]any{
		{"tvdbId": 9201001, "seasonNumber": 1, "episodeNumber": 1, "title": "第1集", "airDate": "2023-12-27"},
		{"tvdbId": 9201002, "seasonNumber": 1, "episodeNumber": 2, "title": "第2集", "airDate": "2023-12-28"},
	}
	const frodo = "frodo.douban.com/api/v2/"
	// Douban's subjects, as its app's API gives them, without posters.
	subject := func(id, title string, aka []string, year string) string {
		akaJSON, err := json.Marshal(aka)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"id": %q, "title": %q, "original_title": "", "aka": %s, "intro": "范闲。", "year": %q,
			"genres": ["剧情", "古装"], "countries": ["中国大陆"], "languages": ["汉语普通话"], "episodes_count": 36,
			"rating": {"value": 7.9, "count": 650000}, "type": "tv", "subtype": "tv", "is_tv": true}`, id, title, akaJSON, year)
	}
	return map[string]string{
		fmt.Sprintf("skyhook.sonarr.tv/v1/tvdb/shows/en/%d", joyOfLifeTvdbID): skyHookJSON(t, joyOfLifeTvdbID, "Joy of Life", "2019-11-26",
			map[string]any{"imdbId": "tt9000100", "originalLanguage": "zh"}, episodes),
		fmt.Sprintf("skyhook.sonarr.tv/v1/tvdb/shows/en/%d", blossomsTvdbID): skyHookJSON(t, blossomsTvdbID, "Blossoms Shanghai", "2023-12-27",
			map[string]any{"tmdbId": blossomsTmdbID, "originalLanguage": "zh"}, blossoms),
		// SkyHook finds 繁花 by its TMDB ID.
		fmt.Sprintf("skyhook.sonarr.tv/v1/tvdb/search/en/?term=tmdb%%3A%d", blossomsTmdbID): fmt.Sprintf(`[{"tvdbId": %d, "title": "Blossoms Shanghai",
			"firstAired": "2023-12-27"}]`, blossomsTvdbID),
		fmt.Sprintf("api.themoviedb.org/3/find/%d", joyOfLifeTvdbID): `{"tv_results": []}`,
		"api.themoviedb.org/3/find/tt9000100":                        `{"tv_results": []}`,
		"thexem.info/map/all":                                        `{"result": "success", "data": [], "message": ""}`,
		"api.themoviedb.org/3/search/tv":                             `{"page": 1, "results": [], "total_pages": 0, "total_results": 0}`,
		fmt.Sprintf("api.themoviedb.org/3/tv/%d", blossomsTmdbID): fmt.Sprintf(`{"id": %d, "name": "Blossoms Shanghai", "original_name": "繁花",
			"original_language": "zh", "production_countries": [{"iso_3166_1": "CN", "name": "China"}], "genres": [{"id": 18, "name": "Drama"}],
			"overview": "TMDB: Shanghai in the nineties.", "first_air_date": "2023-12-27", "external_ids": {"tvdb_id": %d}}`, blossomsTmdbID, blossomsTvdbID),
		fmt.Sprintf("api.themoviedb.org/3/tv/%d/season/1", blossomsTmdbID): `{"id": 300100, "name": "Season 1", "season_number": 1}`,
		// Douban: the subject of the first season by its IMDb ID, and the
		// second season's by searching the series' Chinese title; their
		// titles, as Douban's, name the seasons.
		"api.douban.com/v2/movie/imdb/tt9000100": `{"id": "https://api.douban.com/movie/` + joyOfLifeDouban + `", "title": "Joy of Life",
			"alt_title": "庆余年", "attrs": {"year": ["2019"]}}`,
		frodo + "tv/" + joyOfLifeDouban:                   subject(joyOfLifeDouban, "庆余年 第一季", []string{"Joy of Life", "庆余年"}, "2019"),
		frodo + "tv/" + joyOfLifeDouban + "/celebrities":  `{"directors": [], "actors": []}`,
		frodo + "tv/" + joyOfLifeDouban2:                  subject(joyOfLifeDouban2, "庆余年 第二季", []string{"Joy of Life 2", "庆余年2"}, "2024"),
		frodo + "tv/" + joyOfLifeDouban2 + "/celebrities": `{"directors": [], "actors": []}`,
		frodo + "search/weixin": `{"count": 20, "start": 0, "total": 2, "items": [
			{"layout": "subject", "type_name": "电视剧", "target_type": "tv", "target_id": "` + joyOfLifeDouban + `",
				"target": {"id": "` + joyOfLifeDouban + `", "title": "庆余年 第一季", "year": "2019"}},
			{"layout": "subject", "type_name": "电视剧", "target_type": "tv", "target_id": "` + joyOfLifeDouban2 + `",
				"target": {"id": "` + joyOfLifeDouban2 + `", "title": "庆余年 第二季", "year": "2024"}}]}`,
	}
}

// torrentEntry is a file of a torrent file made by makeTorrent.
type torrentEntry struct {
	name string
	size int64
}

// makeTorrent encodes a BitTorrent v1 torrent file of several files under
// a name (BEP 3), with a made-up piece.
func makeTorrent(name string, files []torrentEntry) []byte {
	str := func(s string) string { return fmt.Sprintf("%d:%s", len(s), s) }
	var info strings.Builder
	info.WriteString("d5:filesl")
	for _, f := range files {
		fmt.Fprintf(&info, "d6:lengthi%de4:pathl%see", f.size, str(f.name))
	}
	info.WriteString("e4:name" + str(name) + "12:piece lengthi4194304e6:pieces" + str(strings.Repeat("\x00", 20)) + "e")
	return []byte("d8:announce" + str("http://tracker.invalid/announce") + "4:info" + info.String() + "e")
}

// TestChineseAcquisition runs the assembled server with the indexers,
// download clients and Douban plugins against a Torznab indexer and
// qBittorrent faked on the loopback interface, and the metadata plugins
// against fakes of SkyHook, TMDB and Douban's Frodo API (P37's done
// criteria, docs/chinese.md):
//
//  1. a wanted Chinese series, which SkyHook knows by its English title
//     alone, is named by its Chinese title from Douban, and an RSS sync
//     finds and imports 庆余年 第二季 第05集 2160p WEB-DL-HHWEB by it;
//  2. with the series' title rule "第 <> 集 >> EP-46", a release numbered
//     第47集, as its site numbers the second season on from the first's 46
//     episodes, imports as S02E01;
//  3. with the selection of packs' files on, a season pack of 36
//     episodes, so numbered too, is grabbed by its torrent file with only
//     the files of the 4 episodes wanted selected in qBittorrent, the
//     others given priority 0, and those 4 are imported;
//  4. a requested Chinese series is added to the library its library rule
//     chooses, while other series go to the request settings' library.
//
// The goldens exported from MoviePilot (libs/release/testdata/chinese)
// are tested by libs/release.
func TestChineseAcquisition(t *testing.T) {
	t.Parallel()
	s := startAcquisition(t, chineseRoutes(t), true, doubanPlugin)
	ctx := t.Context()
	video := s.video("3840x2160", 20)

	shows, chinese, downloads := t.TempDir(), t.TempDir(), t.TempDir()
	indexer := newFakeTorznab(t)
	qb := newFakeQBittorrent(t, downloads, downloads)
	// library creates a show library asking the metadata providers in an
	// order: in Shows Douban is asked last, its Chinese title kept over
	// SkyHook's English one.
	library := func(name, path string, providers ...string) string {
		t.Helper()
		lib, err := s.libraries.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
			Spec: libraryv1.LibrarySpec_builder{
				Name: new(name), Kind: new(libraryv1.LibraryKind_LIBRARY_KIND_SHOWS), Paths: []string{path},
				ProviderOrder: libraryv1.ProviderOrder_builder{Metadata: libraryv1.ProviderList_builder{PluginIds: providers}.Build()}.Build(),
			}.Build(),
		}.Build())
		if err != nil {
			t.Fatalf("CreateLibrary %s: %v", name, err)
		}
		return lib.GetLibrary().GetId()
	}
	showsLib := library("Shows", shows, servarrPlugin, tmdbPlugin, doubanID)
	chineseLib := library("华语剧集", chinese, servarrPlugin, tmdbPlugin)
	profile := s.profile(release.Series, release.WEBDL2160p, release.WEBDL1080p, release.WEBDL2160p)
	s.plugins([]any{
		map[string]any{"id": "tz", "name": "Torznab", "definition": "torznab", "settings": map[string]any{"base_url": indexer.URL, "api_key": "nzbkey"}},
	}, []any{
		map[string]any{"id": "qb", "name": "qBittorrent", "definition": "qbittorrent", "settings": map[string]any{
			"host": "127.0.0.1", "port": qb.Listener.Addr().(*net.TCPAddr).Port, "movie_category": "movies", "tv_category": "tv",
		}},
	})
	clients, err := s.downloads.ListDownloadClients(ctx, &acquisitionv1.ListDownloadClientsRequest{})
	if err != nil || clients.GetClients()[0].GetProtocol() != acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT {
		t.Fatalf("ListDownloadClients = %v, %v; want = qBittorrent, for torrents", clients, err)
	}

	// The series, with its episodes of the second season wanted that the
	// test grabs: 1, 5 and 10 to 13.
	seriesID := s.addSeries(showsLib, profile, joyOfLifeTvdbID, libraryv1.SeriesType_SERIES_TYPE_STANDARD, 38)
	series := s.item(seriesID)
	if series.GetName() != "庆余年" || series.GetExternalIds()["douban"] != joyOfLifeDouban || series.GetExternalIds()["imdb"] != "tt9000100" {
		t.Fatalf("added series = %q %v, want = 庆余年 from Douban, by its IMDb ID", series.GetName(), series.GetExternalIds())
	}
	// Its seasons, virtual until files come, are refreshed when made, so
	// that Douban gives the second its own subject.
	seasonDouban := func() []string {
		var out []string
		for _, season := range s.children(seriesID, libraryv1.ItemKind_ITEM_KIND_SEASON) {
			out = append(out, fmt.Sprintf("%d:%s", season.GetIndexNumber(), season.GetExternalIds()["douban"]))
		}
		slices.Sort(out)
		return out
	}
	want := []string{"1:" + joyOfLifeDouban, "2:" + joyOfLifeDouban2}
	waitFor(t, "the seasons' Douban IDs", func() bool { return slices.Equal(seasonDouban(), want) }, func() any { return seasonDouban() })
	wantedEpisodes := []int32{1, 5, 10, 11, 12, 13}
	var unwanted []string
	for _, ep := range s.children(seriesID, libraryv1.ItemKind_ITEM_KIND_EPISODE) {
		if ep.GetParentIndexNumber() != 2 || !slices.Contains(wantedEpisodes, ep.GetIndexNumber()) {
			unwanted = append(unwanted, ep.GetId())
		}
	}
	if _, err := s.wanted.SetMonitored(ctx, acquisitionv1.SetMonitoredRequest_builder{
		Items: acquisitionv1.MonitoredItems_builder{ItemIds: unwanted, Monitored: new(false)}.Build(),
	}.Build()); err != nil {
		t.Fatalf("SetMonitored: %v", err)
	}

	day := time.Now().Add(-48 * time.Hour)
	tv := []int{5000, 5040}
	folder := filepath.Join(shows, "庆余年", "Season 2")
	// syncs offers a release, which an RSS sync grabs, and waits for it to
	// download in qBittorrent.
	syncs := func(rel offered) {
		t.Helper()
		indexer.offer(rel)
		if _, err := s.wanted.SyncRSS(ctx, &acquisitionv1.SyncRSSRequest{}); err != nil {
			t.Fatalf("SyncRSS: %v", err)
		}
		waitFor(t, rel.title+" grabbed", func() bool { return s.download(rel.title) != nil }, s.describeWanted(seriesID))
		q := s.waitForDownload(rel.title, acquisitionv1.DownloadState_DOWNLOAD_STATE_DOWNLOADING)
		if q.GetQuality() != "WEBDL-2160p" || q.GetItemId() != seriesID || q.GetClientId() != "qb" {
			t.Errorf("queued %s = %v, want = WEBDL-2160p in qBittorrent, for 庆余年", rel.title, q)
		}
	}
	// imported waits for a download's import, and checks the episodes it
	// holds have their files.
	imported := func(rel offered, numbers ...int32) {
		t.Helper()
		s.waitForDownload(rel.title, acquisitionv1.DownloadState_DOWNLOAD_STATE_IMPORTED)
		for _, n := range numbers {
			ep := s.episode(seriesID, 2, n)
			want := filepath.ToSlash(filepath.Join(folder, fmt.Sprintf("庆余年 - S02E%02d - 第%d集 WEBDL-2160p.mkv", n, n)))
			if ep.GetVirtual() || ep.GetPath() != want {
				t.Errorf("S02E%02d after the import of %s: virtual=%v path=%q, want = %q", n, rel.title, ep.GetVirtual(), ep.GetPath(), want)
			}
			if _, err := os.Stat(filepath.FromSlash(want)); err != nil {
				t.Errorf("imported file: %v", err)
			}
			if grabs := s.history(ep.GetId(), acquisitionv1.HistoryEventType_HISTORY_EVENT_TYPE_GRABBED); len(grabs) != 1 || grabs[0].GetSourceTitle() != rel.title {
				t.Errorf("grabs of S02E%02d = %v, want = %s", n, grabs, rel.title)
			}
		}
	}

	// 1. An RSS sync finds the fifth episode by the Chinese title.
	fifth := offered{id: "qyn05", title: "庆余年 第二季 第05集 2160p WEB-DL-HHWEB", size: 300 << 20, published: day, categories: tv, attrs: [][2]string{}}
	syncs(fifth)
	qb.complete(t, infoHash(fifth.id), video)
	imported(fifth, 5)

	// 2. The series' title rule offsets the episodes another site numbers
	// on from the first season's 46. That site names the season S02: the
	// rule shifts every number from the first 第 to 集, which would make
	// 第二季 第47集 第负四十四季 第1集, as MoviePilot does (the golden
	// words-a2f3ea8807 of libs/release/testdata/chinese/rules).
	titleRules := acquisitionv1connect.NewTitleRuleServiceClient(rpcClient(http.DefaultClient, s.url, s.token))
	const offset = "第 <> 集 >> EP-46"
	rule, err := titleRules.CreateTitleRule(ctx, acquisitionv1.CreateTitleRuleRequest_builder{
		Rule: acquisitionv1.TitleRule_builder{Line: new(offset), Enabled: new(true), ItemId: new(seriesID)}.Build(),
	}.Build())
	if err != nil || rule.GetRule().GetKind() != acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_OFFSET {
		t.Fatalf("CreateTitleRule = %v, %v; want = an offset", rule, err)
	}
	first := offered{id: "qyn47", title: "庆余年 S02 第47集 2160p WEB-DL-HHWEB", size: 300 << 20, published: day, categories: tv, attrs: [][2]string{}}
	tested, err := titleRules.TestTitleRules(ctx, acquisitionv1.TestTitleRulesRequest_builder{Title: new(first.title), ItemId: new(seriesID)}.Build())
	if err != nil {
		t.Fatalf("TestTitleRules: %v", err)
	}
	if p := tested.GetParsed(); !slices.Equal(tested.GetApplied(), []string{offset}) || p.GetSeason() != 2 || !slices.Equal(p.GetEpisodes(), []int32{1}) {
		t.Errorf("TestTitleRules(%s) = %q applying %q, S%d %v; want = S02E01 by %q", first.title, tested.GetTitle(), tested.GetApplied(), p.GetSeason(), p.GetEpisodes(), offset)
	}
	syncs(first)
	qb.complete(t, infoHash(first.id), video)
	imported(first, 1)

	// 3. A season pack of 36 episodes, numbered on from 47 too, is
	// grabbed with the files of episodes 10 to 13 alone, the others being
	// unmonitored or on disk.
	s.acquisitionSettings(func(acq *acquisitionv1.AcquisitionSettings) { acq.SetSelectPackFiles(true) })
	const packName = "庆余年 S02 全36集 2160p WEB-DL-HHWEB"
	var files []torrentEntry
	for n := 47; n <= 82; n++ {
		files = append(files, torrentEntry{name: fmt.Sprintf("庆余年 S02 第%d集 2160p WEB-DL-HHWEB.mkv", n), size: 300 << 20})
	}
	pack := offered{
		id: "qyns2", title: packName, size: 36 * 300 << 20, published: day, categories: tv, attrs: [][2]string{},
		torrent: makeTorrent(packName, files),
	}
	hash := torrentInfoHash(pack.torrent)
	syncs(pack)
	tr := qb.torrent(hash)
	if tr == nil || len(tr.files) != 36 {
		t.Fatalf("pack in qBittorrent = %+v, want = its torrent file's 36 files", tr)
	}
	var selected []int
	for i, f := range tr.files {
		if f.priority != 0 {
			selected = append(selected, i)
		}
	}
	// Episodes 10 to 13 are the files 第56集 to 第59集.
	if want := []int{9, 10, 11, 12}; !slices.Equal(selected, want) {
		t.Errorf("files of the pack downloaded = %v, want = %v, the 32 others given priority 0", selected, want)
	}
	if tr.state != "downloading" {
		t.Errorf("pack in qBittorrent %s, want = started once its files were selected", tr.state)
	}
	if q := s.download(pack.title); q.GetDownloadId() != strings.ToUpper(hash) {
		t.Errorf("pack's download ID = %s, want = its torrent's info hash %s", q.GetDownloadId(), strings.ToUpper(hash))
	}
	if got := qb.completeFiles(t, hash, video); len(got) != 4 {
		t.Fatalf("pack completed with %d files, want = 4", len(got))
	}
	imported(pack, 10, 11, 12, 13)
	for _, n := range []int32{2, 9, 14, 36} {
		if ep := s.episode(seriesID, 2, n); !ep.GetVirtual() {
			t.Errorf("S02E%02d, not selected, imported to %s", n, ep.GetPath())
		}
	}

	// 4. Requested, a Chinese series goes to the library its rule chooses;
	// others to the request settings' library.
	s.requestSettings(func(settings *acquisitionv1.RequestSettings) {
		settings.SetSeriesLibraryId(showsLib)
		settings.SetSeriesQualityProfileId(profile)
		settings.SetSeasonFolder(true)
	})
	libraryRules := acquisitionv1connect.NewLibraryRuleServiceClient(rpcClient(http.DefaultClient, s.url, s.token))
	created, err := libraryRules.CreateLibraryRule(ctx, acquisitionv1.CreateLibraryRuleRequest_builder{
		Rule: acquisitionv1.LibraryRule_builder{
			Name: new("华语剧集"), Kind: new(libraryv1.ItemKind_ITEM_KIND_SERIES), Enabled: new(true),
			Languages: []string{"zh"}, Countries: []string{"CN", "TW", "HK"}, LibraryId: new(chineseLib),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibraryRule: %v", err)
	}
	ruleID := created.GetRule().GetId()
	match := func(tmdbID int32) *acquisitionv1.MatchLibraryRuleResponse {
		t.Helper()
		resp, err := libraryRules.MatchLibraryRule(ctx, acquisitionv1.MatchLibraryRuleRequest_builder{
			Kind: new(libraryv1.ItemKind_ITEM_KIND_SERIES), TmdbId: new(tmdbID),
		}.Build())
		if err != nil {
			t.Fatalf("MatchLibraryRule %d: %v", tmdbID, err)
		}
		return resp
	}
	if m := match(blossomsTmdbID); m.GetRuleId() != ruleID || m.GetLibraryId() != chineseLib || m.GetQualityProfileId() != profile {
		t.Errorf("MatchLibraryRule of 繁花 = %v, want = the rule's library %s, with the settings' profile", m, chineseLib)
	}
	if m := match(1396); m.GetRuleId() != "" || m.GetLibraryId() != showsLib {
		t.Errorf("MatchLibraryRule of Breaking Bad = %v, want = no rule, the settings' library %s", m, showsLib)
	}
	req, err := s.requests.CreateRequest(ctx, acquisitionv1.CreateRequestRequest_builder{
		MediaKind: new(acquisitionv1.MediaKind_MEDIA_KIND_SERIES), TmdbId: new(int32(blossomsTmdbID)), AllSeasons: new(true),
	}.Build())
	if err != nil {
		t.Fatalf("CreateRequest of 繁花: %v", err)
	}
	r := req.GetRequest()
	if r.GetStatus() == acquisitionv1.RequestStatus_REQUEST_STATUS_PENDING {
		approved, err := s.requests.ApproveRequest(ctx, acquisitionv1.ApproveRequestRequest_builder{Id: new(r.GetId())}.Build())
		if err != nil {
			t.Fatalf("ApproveRequest: %v", err)
		}
		r = approved.GetRequest()
	}
	if r.GetStatus() != acquisitionv1.RequestStatus_REQUEST_STATUS_APPROVED || r.GetItemId() == "" {
		t.Fatalf("request of 繁花 = %v, want = approved, with its series", r)
	}
	if it := s.item(r.GetItemId()); it.GetLibraryId() != chineseLib || it.GetExternalIds()["tvdb"] != fmt.Sprint(blossomsTvdbID) {
		t.Errorf("requested series = %q in library %s %v, want = 繁花 in 华语剧集 (%s)", it.GetName(), it.GetLibraryId(), it.GetExternalIds(), chineseLib)
	}
}

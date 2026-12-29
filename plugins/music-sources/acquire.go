package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	maxCachedGrabPayloads   = 512
	defaultSlskdDownloadDir = "/app/downloads"
)

var slskdDiscFolderRe = regexp.MustCompile(`(?i)^(?:cd|disc|disk)\s*\d+$`)

func slskdReleaseFolderName(normDir string) string {
	leaf := path.Base(normDir)
	if leaf == "" || leaf == "." || leaf == "/" {
		return ""
	}
	if slskdDiscFolderRe.MatchString(leaf) {
		parent := path.Base(path.Dir(normDir))
		if parent != "" && parent != "." && parent != "/" {
			return parent + " - " + leaf
		}
	}
	return leaf
}

func slskdLocalOutputPath(localDownloadDir, normDir string) string {
	if localDownloadDir == "" {
		localDownloadDir = defaultSlskdDownloadDir
	}
	leaf := path.Base(normDir)
	if leaf == "" || leaf == "." || leaf == "/" {
		return ""
	}
	// Official slskd stores completed transfers directly under <download_dir>/<leaf_folder>
	// (it does not mirror remote parent folders on disk by default).
	return path.Join(localDownloadDir, leaf)
}

type slskdSearchResponse struct {
	Username          string      `json:"username"`
	HasFreeUploadSlot bool        `json:"hasFreeUploadSlot"`
	UploadSpeed       int64       `json:"uploadSpeed"`
	Files             []slskdFile `json:"files"`
}

type slskdFile struct {
	Filename   string `json:"filename"`
	Size       int64  `json:"size"`
	BitRate    int    `json:"bitRate"`
	BitDepth   int    `json:"bitDepth"`
	SampleRate int    `json:"sampleRate"`
	Length     int    `json:"length"`
}

type slskdGrabPayload struct {
	Username string      `json:"username"`
	Dir      string      `json:"dir"`
	Files    []slskdFile `json:"files"`
}

func normalizeSlskdDir(raw string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	norm = strings.TrimSuffix(norm, "/")
	norm = strings.TrimPrefix(norm, "/")
	return norm
}

func slskdDownloadID(username, rawDir string) string {
	return username + "/" + normalizeSlskdDir(rawDir)
}

// ============================================================================
// IndexerProviderService (slskd + Tidarr integration with libs/acquire)
// ============================================================================

func (p *plugin) ListDefinitions(context.Context, *pluginv1.ListDefinitionsRequest) (*pluginv1.ListDefinitionsResponse, error) {
	return pluginv1.ListDefinitionsResponse_builder{
		Definitions: []*pluginv1.IndexerDefinition{
			pluginv1.IndexerDefinition_builder{
				Id:          proto.String("slskd"),
				Name:        proto.String("slskd (Soulseek)"),
				Description: proto.String("Search Soulseek peers via slskd for lossless FLAC and MP3 music releases"),
				Protocol:    pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
				Privacy:     pluginv1.IndexerPrivacy_INDEXER_PRIVACY_PUBLIC.Enum(),
			}.Build(),
			pluginv1.IndexerDefinition_builder{
				Id:          proto.String("tidarr"),
				Name:        proto.String("Tidarr"),
				Description: proto.String("Search and queue lossless Tidal releases through a configured Tidarr instance"),
				Protocol:    pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
				Privacy:     pluginv1.IndexerPrivacy_INDEXER_PRIVACY_PRIVATE.Enum(),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) ListIndexers(context.Context, *pluginv1.ListIndexersRequest) (*pluginv1.ListIndexersResponse, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	audioCats := []*pluginv1.IndexerCategory{
		pluginv1.IndexerCategory_builder{
			Id:   proto.Int32(3000),
			Name: proto.String("Audio"),
			Subcategories: []*pluginv1.IndexerCategory{
				pluginv1.IndexerCategory_builder{Id: proto.Int32(3010), Name: proto.String("Audio/MP3")}.Build(),
				pluginv1.IndexerCategory_builder{Id: proto.Int32(3040), Name: proto.String("Audio/Lossless")}.Build(),
			},
		}.Build(),
	}
	caps := pluginv1.IndexerCapabilities_builder{
		SearchParams: []string{"q"},
		Categories:   audioCats,
		LimitDefault: proto.Int32(50),
		LimitMax:     proto.Int32(100),
	}.Build()

	var indexers []*pluginv1.Indexer
	if strings.TrimSpace(cfg.SlskdURL) != "" {
		indexers = append(indexers, pluginv1.Indexer_builder{
			Id:               proto.String("slskd"),
			Name:             proto.String("slskd (Soulseek)"),
			DefinitionId:     proto.String("slskd"),
			Protocol:         pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
			Privacy:          pluginv1.IndexerPrivacy_INDEXER_PRIVACY_PUBLIC.Enum(),
			Enabled:          proto.Bool(true),
			Priority:         proto.Int32(10),
			Capabilities:     caps,
			DownloadClientId: proto.String("dev.mavio.music-sources/slskd"),
		}.Build())
	}
	if strings.TrimSpace(cfg.TidarrURL) != "" {
		indexers = append(indexers, pluginv1.Indexer_builder{
			Id:               proto.String("tidarr"),
			Name:             proto.String("Tidarr"),
			DefinitionId:     proto.String("tidarr"),
			Protocol:         pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
			Privacy:          pluginv1.IndexerPrivacy_INDEXER_PRIVACY_PRIVATE.Enum(),
			Enabled:          proto.Bool(true),
			Priority:         proto.Int32(20),
			Capabilities:     caps,
			DownloadClientId: proto.String("dev.mavio.music-sources/tidarr"),
		}.Build())
	}
	return pluginv1.ListIndexersResponse_builder{Indexers: indexers}.Build(), nil
}

func (p *plugin) TestIndexer(ctx context.Context, req *pluginv1.TestIndexerRequest) (*pluginv1.TestIndexerResponse, error) {
	id := req.GetIndexerId()
	if id == "" {
		id = req.GetDefinitionId()
	}
	if err := p.probeBackend(ctx, id); err != nil {
		return pluginv1.TestIndexerResponse_builder{Failure: proto.String(err.Error())}.Build(), nil
	}
	return &pluginv1.TestIndexerResponse{}, nil
}

func (p *plugin) SearchReleases(ctx context.Context, req *pluginv1.SearchReleasesRequest) (*pluginv1.SearchReleasesResponse, error) {
	// Never handle movie or TV searches and never leak non-audio queries
	// (such as movie titles or JAV codes) onto the public Soulseek network.
	switch req.GetType() {
	case pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_MOVIE,
		pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_TV:
		return &pluginv1.SearchReleasesResponse{}, nil
	}
	if cats := req.GetCategories(); len(cats) > 0 {
		hasAudioCat := false
		for _, cat := range cats {
			if cat >= 3000 && cat < 4000 {
				hasAudioCat = true
				break
			}
		}
		if !hasAudioCat {
			return &pluginv1.SearchReleasesResponse{}, nil
		}
	}
	query := strings.TrimSpace(req.GetQuery())
	if query == "" {
		query = strings.TrimSpace(req.GetTitle())
	}
	if query == "" {
		return &pluginv1.SearchReleasesResponse{}, nil
	}
	wantSlskd := len(req.GetIndexerIds()) == 0 || slices.Contains(req.GetIndexerIds(), "slskd")
	wantTidarr := len(req.GetIndexerIds()) == 0 || slices.Contains(req.GetIndexerIds(), "tidarr")
	p.mu.RLock()
	hasSlskd := strings.TrimSpace(p.cfg.SlskdURL) != ""
	hasTidarr := strings.TrimSpace(p.cfg.TidarrURL) != ""
	p.mu.RUnlock()

	var (
		releases []*pluginv1.Release
		failures []*pluginv1.IndexerFailure
	)
	if wantSlskd && hasSlskd {
		raw, err := p.searchSlskd(ctx, query)
		if err != nil {
			failures = append(failures, pluginv1.IndexerFailure_builder{
				IndexerId: proto.String("slskd"),
				Message:   proto.String(err.Error()),
			}.Build())
		} else {
			releases = append(releases, p.slskdResponsesToReleases(raw, int(req.GetLimit()))...)
		}
	}
	if wantTidarr && hasTidarr {
		rels, err := p.searchTidarrReleases(ctx, query, int(req.GetLimit()))
		if err != nil {
			failures = append(failures, pluginv1.IndexerFailure_builder{
				IndexerId: proto.String("tidarr"),
				Message:   proto.String(err.Error()),
			}.Build())
		} else {
			releases = append(releases, rels...)
		}
	}
	return pluginv1.SearchReleasesResponse_builder{
		Releases: releases,
		Failures: failures,
	}.Build(), nil
}

func (p *plugin) GetReleaseFile(_ context.Context, req *pluginv1.GetReleaseFileRequest) (*pluginv1.GetReleaseFileResponse, error) {
	u := strings.TrimSpace(req.GetDownloadUrl())
	if u == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing download_url")
	}
	if strings.HasPrefix(u, "slskd://grab/") {
		guid := strings.TrimPrefix(u, "slskd://grab/")
		p.mu.RLock()
		payload, ok := p.grabPayloads[guid]
		p.mu.RUnlock()
		if ok {
			raw, _ := json.Marshal(payload)
			return pluginv1.GetReleaseFileResponse_builder{
				Data:        raw,
				ContentType: proto.String("application/json"),
				FileName:    proto.String(guid + ".slskd.json"),
				MagnetUrl:   proto.String(u),
			}.Build(), nil
		}
	}
	return pluginv1.GetReleaseFileResponse_builder{
		MagnetUrl: proto.String(u),
	}.Build(), nil
}

func (p *plugin) cacheGrabPayload(guid string, payload slskdGrabPayload) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.grabPayloads == nil {
		p.grabPayloads = map[string]slskdGrabPayload{}
	}
	if len(p.grabPayloads) >= maxCachedGrabPayloads {
		// Evict one arbitrary old entry to bound memory.
		for k := range p.grabPayloads {
			delete(p.grabPayloads, k)
			break
		}
	}
	p.grabPayloads[guid] = payload
}

func (p *plugin) slskdResponsesToReleases(raw []byte, limit int) []*pluginv1.Release {
	var peers []slskdSearchResponse
	if err := json.Unmarshal(raw, &peers); err != nil {
		return nil
	}
	type folderGroup struct {
		username   string
		folder     string
		freeSlot   bool
		files      []slskdFile
		totalSize  int64
		codec      string
		lossless   bool
		maxBitRate int
		bitDepth   int
		sampleRate int
	}
	var groups []*folderGroup
	byKey := map[string]*folderGroup{}
	for _, peer := range peers {
		for _, f := range peer.Files {
			norm := strings.ReplaceAll(f.Filename, "\\", "/")
			ext := strings.ToLower(path.Ext(norm))
			if !isAudioReleaseExt(ext) {
				continue
			}
			dir := normalizeSlskdDir(path.Dir(norm))
			key := peer.Username + "\x00" + dir
			g := byKey[key]
			if g == nil {
				g = &folderGroup{
					username: peer.Username,
					folder:   dir,
					freeSlot: peer.HasFreeUploadSlot,
				}
				byKey[key] = g
				groups = append(groups, g)
			}
			g.files = append(g.files, f)
			g.totalSize += f.Size
			codec := strings.ToUpper(strings.TrimPrefix(ext, "."))
			if isLosslessExt(ext) {
				g.lossless = true
				g.codec = codec
			} else if g.codec == "" {
				g.codec = codec
			}
			if f.BitRate > g.maxBitRate {
				g.maxBitRate = f.BitRate
			}
			if f.BitDepth > g.bitDepth {
				g.bitDepth = f.BitDepth
			}
			if f.SampleRate > g.sampleRate {
				g.sampleRate = f.SampleRate
			}
		}
	}

	if limit <= 0 {
		limit = 50
	}
	var out []*pluginv1.Release
	for _, g := range groups {
		if len(out) >= limit {
			break
		}
		folderTitle := slskdReleaseFolderName(g.folder)
		if folderTitle == "" {
			folderTitle = strings.TrimSuffix(path.Base(strings.ReplaceAll(g.files[0].Filename, "\\", "/")), path.Ext(g.files[0].Filename))
		}
		qualTag := g.codec
		if g.lossless && g.bitDepth > 0 && g.sampleRate > 0 {
			qualTag = fmt.Sprintf("%s %d-%g", g.codec, g.bitDepth, float64(g.sampleRate)/1000.0)
		} else if !g.lossless && g.maxBitRate > 0 {
			qualTag = fmt.Sprintf("%s %d", g.codec, g.maxBitRate)
		}
		title := fmt.Sprintf("%s [%s]", folderTitle, qualTag)
		payload := slskdGrabPayload{Username: g.username, Dir: g.folder, Files: g.files}
		payloadBytes, _ := json.Marshal(payload)
		sum := sha256.Sum256(payloadBytes)
		guid := hex.EncodeToString(sum[:16])
		p.cacheGrabPayload(guid, payload)
		// Short deterministic grab handle avoids URL length truncation for multi-disc albums.
		grabURI := "slskd://grab/" + guid

		cats := []int32{3000}
		if g.lossless {
			cats = append(cats, 3040)
		} else {
			cats = append(cats, 3010)
		}
		seeders := int32(1)
		if g.freeSlot {
			seeders = 5
		}
		out = append(out, pluginv1.Release_builder{
			IndexerId:            proto.String("slskd"),
			Guid:                 proto.String("slskd:" + guid),
			Title:                proto.String(title),
			Size:                 proto.Int64(g.totalSize),
			DownloadUrl:          proto.String(grabURI),
			MagnetUrl:            proto.String(grabURI),
			InfoHash:             proto.String(guid),
			Protocol:             pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
			Categories:           cats,
			Files:                proto.Int32(int32(len(g.files))),
			Seeders:              proto.Int32(seeders),
			Peers:                proto.Int32(seeders),
			DownloadVolumeFactor: proto.Float64(0),
			Origin:               proto.String("Soulseek"),
			Source:               proto.String("slskd"),
			Container:            proto.String(g.codec),
			Codec:                proto.String(g.codec),
		}.Build())
	}
	return out
}

func (p *plugin) searchTidarrReleases(ctx context.Context, query string, limit int) ([]*pluginv1.Release, error) {
	p.mu.RLock()
	base := strings.TrimSuffix(p.cfg.TidarrURL, "/")
	tok := p.cfg.TidarrToken
	p.mu.RUnlock()
	if base == "" {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/search?q="+url.QueryEscape(query), nil)
	if err != nil {
		return nil, err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tidarr search status %d", resp.StatusCode)
	}
	var payload struct {
		Albums struct {
			Items []struct {
				ID           any    `json:"id"`
				Title        string `json:"title"`
				URL          string `json:"url"`
				AudioQuality string `json:"audioQuality"`
				Artist       struct {
					Name string `json:"name"`
				} `json:"artist"`
				NumberOfTracks int `json:"numberOfTracks"`
			} `json:"items"`
		} `json:"albums"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 25
	}
	var out []*pluginv1.Release
	for _, a := range payload.Albums.Items {
		if len(out) >= limit {
			break
		}
		target := strings.TrimSpace(a.URL)
		if target == "" {
			target = fmt.Sprintf("https://tidal.com/browse/album/%v", a.ID)
		}
		qual := strings.TrimSpace(a.AudioQuality)
		if qual == "" {
			qual = "LOSSLESS"
		}
		title := fmt.Sprintf("%s - %s [FLAC %s]", strings.TrimSpace(a.Artist.Name), strings.TrimSpace(a.Title), qual)
		guid := fmt.Sprintf("tidarr:%v", a.ID)
		out = append(out, pluginv1.Release_builder{
			IndexerId:            proto.String("tidarr"),
			Guid:                 proto.String(guid),
			Title:                proto.String(title),
			DownloadUrl:          proto.String(target),
			MagnetUrl:            proto.String(target),
			InfoHash:             proto.String(guid),
			Protocol:             pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
			Categories:           []int32{3000, 3040},
			Files:                proto.Int32(int32(max(a.NumberOfTracks, 1))),
			Seeders:              proto.Int32(10),
			Peers:                proto.Int32(10),
			DownloadVolumeFactor: proto.Float64(0),
			Origin:               proto.String("Tidal"),
			Source:               proto.String("tidarr"),
			Container:            proto.String("FLAC"),
			Codec:                proto.String("FLAC"),
		}.Build())
	}
	return out, nil
}

func isAudioReleaseExt(ext string) bool {
	switch ext {
	case ".flac", ".alac", ".ape", ".wv", ".wav", ".aiff", ".dsf", ".dff", ".mp3", ".m4a", ".aac", ".ogg", ".opus":
		return true
	default:
		return false
	}
}

func isLosslessExt(ext string) bool {
	switch ext {
	case ".flac", ".alac", ".ape", ".wv", ".wav", ".aiff", ".dsf", ".dff":
		return true
	default:
		return false
	}
}

// ============================================================================
// DownloadClientProviderService (slskd + Tidarr downloads)
// ============================================================================

func (p *plugin) ListDownloadClientDefinitions(_ context.Context, req *pluginv1.ListDownloadClientDefinitionsRequest) (*pluginv1.ListDownloadClientDefinitionsResponse, error) {
	defs := []*pluginv1.DownloadClientDefinition{
		pluginv1.DownloadClientDefinition_builder{
			Id:          proto.String("slskd"),
			Name:        proto.String("slskd"),
			Description: proto.String("Soulseek peer-to-peer music downloader via slskd"),
			Protocol:    pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
		}.Build(),
	}
	if !req.GetContainers() {
		defs = append(defs, pluginv1.DownloadClientDefinition_builder{
			Id:          proto.String("tidarr"),
			Name:        proto.String("Tidarr"),
			Description: proto.String("Tidal lossless downloader via Tidarr"),
			Protocol:    pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
		}.Build())
	}
	return pluginv1.ListDownloadClientDefinitionsResponse_builder{Definitions: defs}.Build(), nil
}

func (p *plugin) ListDownloadClients(context.Context, *pluginv1.ListDownloadClientsRequest) (*pluginv1.ListDownloadClientsResponse, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	var clients []*pluginv1.DownloadClient
	if strings.TrimSpace(cfg.SlskdURL) != "" {
		clients = append(clients, pluginv1.DownloadClient_builder{
			Id:                       proto.String("slskd"),
			Name:                     proto.String("slskd"),
			DefinitionId:             proto.String("slskd"),
			Protocol:                 pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
			Enabled:                  proto.Bool(true),
			Priority:                 proto.Int32(1),
			RemoveCompletedDownloads: proto.Bool(true),
			Container:                proto.String("slskd"),
		}.Build())
	}
	if strings.TrimSpace(cfg.TidarrURL) != "" {
		clients = append(clients, pluginv1.DownloadClient_builder{
			Id:                       proto.String("tidarr"),
			Name:                     proto.String("Tidarr"),
			DefinitionId:             proto.String("tidarr"),
			Protocol:                 pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
			Enabled:                  proto.Bool(true),
			Priority:                 proto.Int32(2),
			RemoveCompletedDownloads: proto.Bool(true),
		}.Build())
	}
	return pluginv1.ListDownloadClientsResponse_builder{Clients: clients}.Build(), nil
}

func (p *plugin) TestDownloadClient(ctx context.Context, req *pluginv1.TestDownloadClientRequest) (*pluginv1.TestDownloadClientResponse, error) {
	id := req.GetClientId()
	if id == "" {
		id = req.GetDefinitionId()
	}
	if err := p.probeBackend(ctx, id); err != nil {
		return pluginv1.TestDownloadClientResponse_builder{Failure: proto.String(err.Error())}.Build(), nil
	}
	return &pluginv1.TestDownloadClientResponse{}, nil
}

func (p *plugin) AddDownload(ctx context.Context, req *pluginv1.AddDownloadRequest) (*pluginv1.AddDownloadResponse, error) {
	switch req.GetClientId() {
	case "slskd":
		return p.addSlskdDownload(ctx, req)
	case "tidarr":
		target := strings.TrimSpace(req.GetMagnetUrl())
		if target == "" {
			target = strings.TrimSpace(req.GetTitle())
		}
		raw, err := p.queueTidarr(ctx, target)
		if err != nil {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "tidarr download: %v", err)
		}
		var respDoc struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &respDoc)
		dlID := strings.TrimSpace(respDoc.ID)
		if dlID == "" {
			sum := sha256.Sum256([]byte(target))
			dlID = "tidarr:" + hex.EncodeToString(sum[:8])
		}
		return pluginv1.AddDownloadResponse_builder{
			DownloadId: proto.String(dlID),
		}.Build(), nil
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown download client %q", req.GetClientId())
	}
}

func (p *plugin) addSlskdDownload(ctx context.Context, req *pluginv1.AddDownloadRequest) (*pluginv1.AddDownloadResponse, error) {
	p.mu.RLock()
	base := strings.TrimSuffix(p.cfg.SlskdURL, "/")
	key := p.cfg.SlskdAPIKey
	p.mu.RUnlock()
	if base == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "slskd not configured")
	}
	var payload slskdGrabPayload
	switch {
	case len(req.GetData()) > 0:
		if err := json.Unmarshal(req.GetData(), &payload); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid slskd payload: %v", err)
		}
	case strings.HasPrefix(req.GetMagnetUrl(), "slskd://grab/"):
		guid := strings.TrimPrefix(req.GetMagnetUrl(), "slskd://grab/")
		p.mu.RLock()
		cached, ok := p.grabPayloads[guid]
		p.mu.RUnlock()
		if !ok {
			return nil, connect.NewError(connect.CodeNotFound, "slskd release payload expired; re-search")
		}
		payload = cached
	default:
		if u, err := url.Parse(req.GetMagnetUrl()); err == nil && u.Scheme == "slskd" {
			b64 := u.Query().Get("payload")
			dec, derr := base64.RawURLEncoding.DecodeString(b64)
			if derr != nil || json.Unmarshal(dec, &payload) != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, "invalid slskd grab URI")
			}
		}
	}
	if payload.Username == "" || len(payload.Files) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "slskd download requires username and files")
	}
	body, _ := json.Marshal(payload.Files)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v0/transfers/downloads/"+url.PathEscape(payload.Username), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if key != "" {
		httpReq.Header.Set("X-API-Key", key)
	}
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "slskd enqueue: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "slskd enqueue status %d", resp.StatusCode)
	}
	dir := payload.Dir
	if dir == "" {
		dir = path.Dir(strings.ReplaceAll(payload.Files[0].Filename, "\\", "/"))
	}
	return pluginv1.AddDownloadResponse_builder{
		DownloadId: proto.String(slskdDownloadID(payload.Username, dir)),
	}.Build(), nil
}

func (p *plugin) ListDownloads(ctx context.Context, req *pluginv1.ListDownloadsRequest) (*pluginv1.ListDownloadsResponse, error) {
	wantSlskd := len(req.GetClientIds()) == 0 || slices.Contains(req.GetClientIds(), "slskd")
	wantTidarr := len(req.GetClientIds()) == 0 || slices.Contains(req.GetClientIds(), "tidarr")
	p.mu.RLock()
	slskdBase := strings.TrimSuffix(p.cfg.SlskdURL, "/")
	slskdKey := p.cfg.SlskdAPIKey
	slskdDir := strings.TrimSuffix(strings.ReplaceAll(strings.TrimSpace(p.cfg.SlskdDownloadDir), "\\", "/"), "/")
	tidarrBase := strings.TrimSuffix(p.cfg.TidarrURL, "/")
	tidarrTok := p.cfg.TidarrToken
	p.mu.RUnlock()

	var (
		downloads []*pluginv1.Download
		failures  []*pluginv1.DownloadClientFailure
	)
	if wantSlskd && slskdBase != "" {
		dls, err := p.listSlskdDownloads(ctx, slskdBase, slskdKey, slskdDir)
		if err != nil {
			failures = append(failures, pluginv1.DownloadClientFailure_builder{
				ClientId: proto.String("slskd"),
				Message:  proto.String(err.Error()),
			}.Build())
		} else {
			downloads = append(downloads, dls...)
		}
	}
	if wantTidarr && tidarrBase != "" {
		dls, err := p.listTidarrDownloads(ctx, tidarrBase, tidarrTok)
		if err != nil {
			failures = append(failures, pluginv1.DownloadClientFailure_builder{
				ClientId: proto.String("tidarr"),
				Message:  proto.String(err.Error()),
			}.Build())
		} else {
			downloads = append(downloads, dls...)
		}
	}
	return pluginv1.ListDownloadsResponse_builder{
		Downloads: downloads,
		Failures:  failures,
	}.Build(), nil
}

func (p *plugin) GetDownload(ctx context.Context, req *pluginv1.GetDownloadRequest) (*pluginv1.GetDownloadResponse, error) {
	listed, err := p.ListDownloads(ctx, pluginv1.ListDownloadsRequest_builder{
		ClientIds: []string{req.GetClientId()},
	}.Build())
	if err != nil {
		return nil, err
	}
	for _, dl := range listed.GetDownloads() {
		if dl.GetId() == req.GetDownloadId() {
			return pluginv1.GetDownloadResponse_builder{Download: dl}.Build(), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, "download not found")
}

// RemoveDownload removes ONLY the specific download identified by
// req.GetDownloadId(), never clearing unrelated completed transfers.
func (p *plugin) RemoveDownload(ctx context.Context, req *pluginv1.RemoveDownloadRequest) (*pluginv1.RemoveDownloadResponse, error) {
	dlID := strings.TrimSpace(req.GetDownloadId())
	if dlID == "" {
		return &pluginv1.RemoveDownloadResponse{}, nil
	}
	switch req.GetClientId() {
	case "slskd":
		username, targetDir, ok := strings.Cut(dlID, "/")
		if !ok || username == "" {
			return &pluginv1.RemoveDownloadResponse{}, nil
		}
		p.mu.RLock()
		base := strings.TrimSuffix(p.cfg.SlskdURL, "/")
		key := p.cfg.SlskdAPIKey
		p.mu.RUnlock()
		if base == "" {
			return &pluginv1.RemoveDownloadResponse{}, nil
		}
		if err := p.removeSlskdDirectoryTransfers(ctx, base, key, username, targetDir); err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "remove slskd download: %v", err)
		}
	case "tidarr":
		p.mu.RLock()
		base := strings.TrimSuffix(p.cfg.TidarrURL, "/")
		tok := p.cfg.TidarrToken
		p.mu.RUnlock()
		if base != "" {
			body, _ := json.Marshal(map[string]string{"id": dlID})
			httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/remove", bytes.NewReader(body))
			if err == nil {
				httpReq.Header.Set("Content-Type", "application/json")
				if tok != "" {
					httpReq.Header.Set("Authorization", "Bearer "+tok)
				}
				if resp, derr := p.httpClient.Do(httpReq); derr == nil {
					_ = resp.Body.Close()
				}
			}
		}
	}
	return &pluginv1.RemoveDownloadResponse{}, nil
}

func (p *plugin) removeSlskdDirectoryTransfers(ctx context.Context, base, key, username, targetDir string) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v0/transfers/downloads/"+url.PathEscape(username), nil)
	if err != nil {
		return err
	}
	if key != "" {
		httpReq.Header.Set("X-API-Key", key)
	}
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("slskd get user transfers status %d", resp.StatusCode)
	}
	var user struct {
		Directories []struct {
			Directory string `json:"directory"`
			Files     []struct {
				ID string `json:"id"`
			} `json:"files"`
		} `json:"directories"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&user); err != nil {
		return err
	}
	wantDir := normalizeSlskdDir(targetDir)
	for _, dir := range user.Directories {
		if normalizeSlskdDir(dir.Directory) != wantDir {
			continue
		}
		for _, f := range dir.Files {
			if f.ID == "" {
				continue
			}
			delURL := fmt.Sprintf("%s/api/v0/transfers/downloads/%s/%s?remove=true",
				base, url.PathEscape(username), url.PathEscape(f.ID))
			delReq, derr := http.NewRequestWithContext(ctx, http.MethodDelete, delURL, nil)
			if derr != nil {
				continue
			}
			if key != "" {
				delReq.Header.Set("X-API-Key", key)
			}
			if delResp, derr := p.httpClient.Do(delReq); derr == nil {
				_ = delResp.Body.Close()
			}
		}
	}
	return nil
}

func (p *plugin) MarkDownloadImported(context.Context, *pluginv1.MarkDownloadImportedRequest) (*pluginv1.MarkDownloadImportedResponse, error) {
	return &pluginv1.MarkDownloadImportedResponse{}, nil
}

func (p *plugin) listSlskdDownloads(ctx context.Context, base, key, localDownloadDir string) ([]*pluginv1.Download, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v0/transfers/downloads", nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		httpReq.Header.Set("X-API-Key", key)
	}
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("slskd transfers status %d", resp.StatusCode)
	}
	var users []struct {
		Username    string `json:"username"`
		Directories []struct {
			Directory string `json:"directory"`
			Files     []struct {
				ID               string `json:"id"`
				Filename         string `json:"filename"`
				Size             int64  `json:"size"`
				BytesRemaining   int64  `json:"bytesRemaining"`
				State            string `json:"state"`
				StateDescription string `json:"stateDescription"`
			} `json:"files"`
		} `json:"directories"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&users); err != nil {
		return nil, err
	}
	var out []*pluginv1.Download
	for _, u := range users {
		for _, dir := range u.Directories {
			var total, rem int64
			allDone := len(dir.Files) > 0
			anyFailed := false
			anyActive := false
			for _, f := range dir.Files {
				total += f.Size
				rem += f.BytesRemaining
				st := strings.ToLower(f.State)
				switch {
				case strings.Contains(st, "succeeded"):
				case strings.Contains(st, "errored"), strings.Contains(st, "rejected"), strings.Contains(st, "cancelled"), strings.Contains(st, "timedout"):
					anyFailed = true
					allDone = false
				case strings.Contains(st, "inprogress"):
					anyActive = true
					allDone = false
				default:
					allDone = false
				}
			}
			status := pluginv1.DownloadStatus_DOWNLOAD_STATUS_QUEUED
			switch {
			case anyFailed:
				status = pluginv1.DownloadStatus_DOWNLOAD_STATUS_FAILED
			case allDone:
				status = pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED
			case anyActive:
				status = pluginv1.DownloadStatus_DOWNLOAD_STATUS_DOWNLOADING
			}
			normDir := normalizeSlskdDir(dir.Directory)
			title := slskdReleaseFolderName(normDir)
			if title == "" {
				title = path.Base(normDir)
			}
			// slskd stores completed transfers under <slskd_download_dir>/<leaf_folder>
			// (defaulting to /app/downloads when unset, and preserving parent album
			// folders for multi-disc CD1/Disc 2 subdirectories).
			outputPath := slskdLocalOutputPath(localDownloadDir, normDir)
			out = append(out, pluginv1.Download_builder{
				ClientId:      proto.String("slskd"),
				Id:            proto.String(slskdDownloadID(u.Username, normDir)),
				Title:         proto.String(title),
				Category:      proto.String("music"),
				TotalSize:     proto.Int64(total),
				RemainingSize: proto.Int64(rem),
				OutputPath:    proto.String(outputPath),
				Status:        status.Enum(),
				CanMoveFiles:  proto.Bool(false),
				CanBeRemoved:  proto.Bool(true),
			}.Build())
		}
	}
	return out, nil
}

func (p *plugin) listTidarrDownloads(ctx context.Context, base, tok string) ([]*pluginv1.Download, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/list", nil)
	if err != nil {
		return nil, err
	}
	if tok != "" {
		httpReq.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tidarr list status %d", resp.StatusCode)
	}
	var items []struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		Status     string `json:"status"`
		OutputPath string `json:"outputPath"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&items); err != nil {
		return nil, err
	}
	var out []*pluginv1.Download
	for _, it := range items {
		st := pluginv1.DownloadStatus_DOWNLOAD_STATUS_QUEUED
		switch strings.ToLower(it.Status) {
		case "finished", "completed", "done":
			st = pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED
		case "error", "failed":
			st = pluginv1.DownloadStatus_DOWNLOAD_STATUS_FAILED
		case "processing", "downloading":
			st = pluginv1.DownloadStatus_DOWNLOAD_STATUS_DOWNLOADING
		}
		out = append(out, pluginv1.Download_builder{
			ClientId:     proto.String("tidarr"),
			Id:           proto.String(it.ID),
			Title:        proto.String(it.Title),
			Category:     proto.String("music"),
			OutputPath:   proto.String(it.OutputPath),
			Status:       st.Enum(),
			CanMoveFiles: proto.Bool(false),
			CanBeRemoved: proto.Bool(true),
		}.Build())
	}
	return out, nil
}

func (p *plugin) probeBackend(ctx context.Context, id string) error {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()
	var targetURL, headerName, headerVal string
	switch id {
	case "slskd":
		if strings.TrimSpace(cfg.SlskdURL) == "" {
			return fmt.Errorf("slskd URL is not configured")
		}
		targetURL = strings.TrimSuffix(cfg.SlskdURL, "/") + "/api/v0/application"
		headerName, headerVal = "X-API-Key", cfg.SlskdAPIKey
	case "tidarr":
		if strings.TrimSpace(cfg.TidarrURL) == "" {
			return fmt.Errorf("tidarr URL is not configured")
		}
		targetURL = strings.TrimSuffix(cfg.TidarrURL, "/") + "/api/status"
		if cfg.TidarrToken != "" {
			headerName, headerVal = "Authorization", "Bearer "+cfg.TidarrToken
		}
	default:
		return fmt.Errorf("unknown backend %q", id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	if headerName != "" && headerVal != "" {
		req.Header.Set(headerName, headerVal)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s returned HTTP %d", id, resp.StatusCode)
	}
	return nil
}

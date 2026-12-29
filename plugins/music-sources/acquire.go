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
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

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
	Files    []slskdFile `json:"files"`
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
				Description: proto.String("Queue lossless Tidal releases through a configured Tidarr instance"),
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
	query := strings.TrimSpace(req.GetQuery())
	if query == "" {
		query = strings.TrimSpace(req.GetTitle())
	}
	if query == "" {
		return &pluginv1.SearchReleasesResponse{}, nil
	}
	wantSlskd := len(req.GetIndexerIds()) == 0 || slices.Contains(req.GetIndexerIds(), "slskd")
	p.mu.RLock()
	hasSlskd := strings.TrimSpace(p.cfg.SlskdURL) != ""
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
			releases = append(releases, slskdResponsesToReleases(raw, int(req.GetLimit()))...)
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
	return pluginv1.GetReleaseFileResponse_builder{
		MagnetUrl: proto.String(u),
	}.Build(), nil
}

func slskdResponsesToReleases(raw []byte, limit int) []*pluginv1.Release {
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
			dir := path.Dir(norm)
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
		folderTitle := path.Base(g.folder)
		if folderTitle == "." || folderTitle == "/" || folderTitle == "" {
			folderTitle = strings.TrimSuffix(path.Base(strings.ReplaceAll(g.files[0].Filename, "\\", "/")), path.Ext(g.files[0].Filename))
		}
		qualTag := g.codec
		if g.lossless && g.bitDepth > 0 && g.sampleRate > 0 {
			qualTag = fmt.Sprintf("%s %d-%g", g.codec, g.bitDepth, float64(g.sampleRate)/1000.0)
		} else if !g.lossless && g.maxBitRate > 0 {
			qualTag = fmt.Sprintf("%s %d", g.codec, g.maxBitRate)
		}
		title := fmt.Sprintf("%s [%s]", folderTitle, qualTag)
		payloadBytes, _ := json.Marshal(slskdGrabPayload{Username: g.username, Files: g.files})
		grabURI := "slskd://" + url.PathEscape(g.username) + "?payload=" + base64.RawURLEncoding.EncodeToString(payloadBytes)
		sum := sha256.Sum256(payloadBytes)
		guid := hex.EncodeToString(sum[:16])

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
		if _, err := p.queueTidarr(ctx, target); err != nil {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "tidarr download: %v", err)
		}
		sum := sha256.Sum256([]byte(target))
		return pluginv1.AddDownloadResponse_builder{
			DownloadId: proto.String("tidarr:" + hex.EncodeToString(sum[:8])),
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
	if raw := req.GetData(); len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid slskd payload: %v", err)
		}
	} else if u, err := url.Parse(req.GetMagnetUrl()); err == nil && u.Scheme == "slskd" {
		b64 := u.Query().Get("payload")
		dec, derr := base64.RawURLEncoding.DecodeString(b64)
		if derr != nil || json.Unmarshal(dec, &payload) != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid slskd grab URI")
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
	dlID := payload.Username + "/" + path.Dir(strings.ReplaceAll(payload.Files[0].Filename, "\\", "/"))
	return pluginv1.AddDownloadResponse_builder{
		DownloadId: proto.String(dlID),
	}.Build(), nil
}

func (p *plugin) ListDownloads(ctx context.Context, req *pluginv1.ListDownloadsRequest) (*pluginv1.ListDownloadsResponse, error) {
	wantSlskd := len(req.GetClientIds()) == 0 || slices.Contains(req.GetClientIds(), "slskd")
	p.mu.RLock()
	base := strings.TrimSuffix(p.cfg.SlskdURL, "/")
	key := p.cfg.SlskdAPIKey
	p.mu.RUnlock()

	var (
		downloads []*pluginv1.Download
		failures  []*pluginv1.DownloadClientFailure
	)
	if wantSlskd && base != "" {
		dls, err := p.listSlskdDownloads(ctx, base, key)
		if err != nil {
			failures = append(failures, pluginv1.DownloadClientFailure_builder{
				ClientId: proto.String("slskd"),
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

func (p *plugin) RemoveDownload(ctx context.Context, req *pluginv1.RemoveDownloadRequest) (*pluginv1.RemoveDownloadResponse, error) {
	if req.GetClientId() == "slskd" {
		p.mu.RLock()
		base := strings.TrimSuffix(p.cfg.SlskdURL, "/")
		key := p.cfg.SlskdAPIKey
		p.mu.RUnlock()
		if base != "" {
			httpReq, err := http.NewRequestWithContext(ctx, http.MethodDelete, base+"/api/v0/transfers/downloads/all/completed", nil)
			if err == nil {
				if key != "" {
					httpReq.Header.Set("X-API-Key", key)
				}
				if resp, derr := p.httpClient.Do(httpReq); derr == nil {
					_ = resp.Body.Close()
				}
			}
		}
	}
	return &pluginv1.RemoveDownloadResponse{}, nil
}

func (p *plugin) MarkDownloadImported(context.Context, *pluginv1.MarkDownloadImportedRequest) (*pluginv1.MarkDownloadImportedResponse, error) {
	return &pluginv1.MarkDownloadImportedResponse{}, nil
}

func (p *plugin) listSlskdDownloads(ctx context.Context, base, key string) ([]*pluginv1.Download, error) {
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
			normDir := strings.ReplaceAll(dir.Directory, "\\", "/")
			out = append(out, pluginv1.Download_builder{
				ClientId:      proto.String("slskd"),
				Id:            proto.String(u.Username + "/" + normDir),
				Title:         proto.String(path.Base(normDir)),
				Category:      proto.String("music"),
				TotalSize:     proto.Int64(total),
				RemainingSize: proto.Int64(rem),
				OutputPath:    proto.String(normDir),
				Status:        status.Enum(),
				CanMoveFiles:  proto.Bool(true),
				CanBeRemoved:  proto.Bool(true),
			}.Build())
		}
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

// Command music-sources provides login-free 30s official track previews
// (Deezer / iTunes) and bridges music acquisition downloaders (slskd,
// Tidarr, deemix) for Mavio Music.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	"github.com/mavioai/mavio/libs/plugin/guest/process"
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

func main() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMediaSourceProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterIndexerProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDownloadClientProviderServiceHandler(guest.Server(), p)
	guest.HandleHTTP(p.httpHandler())
	if err := process.Serve(context.Background(), shipped.GetId()); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	SlskdURL         string `json:"slskd_url"`
	SlskdAPIKey      string `json:"slskd_api_key"`
	SlskdDownloadDir string `json:"slskd_download_dir"`
	TidarrURL        string `json:"tidarr_url"`
	TidarrToken      string `json:"tidarr_token"`
	EnablePreviews   *bool  `json:"enable_previews"`
}

func (c config) previewsEnabled() bool {
	return c.EnablePreviews == nil || *c.EnablePreviews
}

type plugin struct {
	mu                 sync.RWMutex
	cfg                config
	httpClient         *http.Client
	deezerBase         string
	itunesBase         string
	grabPayloads       map[string]slskdGrabPayload
	slskdPollInterval  time.Duration
	slskdMinCollect    time.Duration
	slskdSearchTimeout time.Duration
}

func newPlugin() *plugin {
	return &plugin{
		httpClient:         &http.Client{},
		deezerBase:         "https://api.deezer.com",
		itunesBase:         "https://itunes.apple.com",
		grabPayloads:       map[string]slskdGrabPayload{},
		slskdPollInterval:  400 * time.Millisecond,
		slskdMinCollect:    2 * time.Second,
		slskdSearchTimeout: 3200 * time.Millisecond,
	}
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

func (p *plugin) GetMediaSources(ctx context.Context, req *pluginv1.GetMediaSourcesRequest) (*pluginv1.GetMediaSourcesResponse, error) {
	if kind := req.GetKind(); kind != pluginv1.MediaKind_MEDIA_KIND_UNSPECIFIED && kind != pluginv1.MediaKind_MEDIA_KIND_TRACK {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	p.mu.RLock()
	enabled := p.cfg.previewsEnabled()
	p.mu.RUnlock()
	if !enabled {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	query := strings.TrimSpace(req.GetName())
	if query == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	var sources []*pluginv1.RemoteMediaSource
	if u, ok := p.deezerPreview(ctx, query); ok {
		sources = append(sources, pluginv1.RemoteMediaSource_builder{
			Id:   proto.String("deezer-preview"),
			Name: proto.String("Deezer 30s Official Preview"),
			Url:  proto.String(u),
		}.Build())
	}
	if u, ok := p.itunesPreview(ctx, query); ok {
		sources = append(sources, pluginv1.RemoteMediaSource_builder{
			Id:   proto.String("itunes-preview"),
			Name: proto.String("iTunes 30s Official Preview"),
			Url:  proto.String(u),
		}.Build())
	}
	return pluginv1.GetMediaSourcesResponse_builder{Sources: sources}.Build(), nil
}

func (p *plugin) deezerPreview(ctx context.Context, query string) (string, bool) {
	u := p.deezerBase + "/search?limit=1&q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", false
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var payload struct {
		Data []struct {
			Preview string `json:"preview"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", false
	}
	if len(payload.Data) > 0 && payload.Data[0].Preview != "" {
		return payload.Data[0].Preview, true
	}
	return "", false
}

func (p *plugin) itunesPreview(ctx context.Context, query string) (string, bool) {
	u := p.itunesBase + "/search?media=music&entity=song&limit=1&term=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", false
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var payload struct {
		Results []struct {
			PreviewURL string `json:"previewUrl"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", false
	}
	if len(payload.Results) > 0 && payload.Results[0].PreviewURL != "" {
		return payload.Results[0].PreviewURL, true
	}
	return "", false
}

// searchSlskd dispatches a search query to the configured slskd instance and
// polls briefly for peer file responses before returning the aggregated JSON.
func (p *plugin) searchSlskd(ctx context.Context, query string) ([]byte, error) {
	p.mu.RLock()
	base := strings.TrimSuffix(p.cfg.SlskdURL, "/")
	key := p.cfg.SlskdAPIKey
	p.mu.RUnlock()
	if base == "" {
		return nil, fmt.Errorf("slskd not configured")
	}
	body, _ := json.Marshal(map[string]any{"searchText": query})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v0/searches", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("slskd search status %d", resp.StatusCode)
	}

	var created struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &created) != nil || strings.TrimSpace(created.ID) == "" {
		return raw, nil
	}
	// Always clean up the server-side slskd search state after collecting peer
	// responses so slskd does not accumulate stale searches in memory.
	defer func(searchID string) {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		delReq, derr := http.NewRequestWithContext(cctx, http.MethodDelete, base+"/api/v0/searches/"+url.PathEscape(searchID), nil)
		if derr != nil {
			return
		}
		if key != "" {
			delReq.Header.Set("X-API-Key", key)
		}
		if delResp, derr := p.httpClient.Do(delReq); derr == nil {
			_ = delResp.Body.Close()
		}
	}(created.ID)

	pollInterval := p.slskdPollInterval
	if pollInterval <= 0 {
		pollInterval = 400 * time.Millisecond
	}
	minCollect := p.slskdMinCollect
	if minCollect <= 0 {
		minCollect = 2 * time.Second
	}
	searchTimeout := p.slskdSearchTimeout
	if searchTimeout <= 0 {
		searchTimeout = 3200 * time.Millisecond
	}
	// Accumulate peer responses over at least minCollect (~2s) so slower FLAC
	// peers are not discarded in favor of the first fast MP3 packet.
	start := time.Now()
	deadline := start.Add(searchTimeout)
	var latest []byte
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			if len(latest) > 0 {
				return latest, nil
			}
			return raw, nil
		case <-time.After(pollInterval):
		}
		pollReq, perr := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v0/searches/"+url.PathEscape(created.ID)+"/responses", nil)
		if perr != nil {
			break
		}
		if key != "" {
			pollReq.Header.Set("X-API-Key", key)
		}
		pollResp, perr := p.httpClient.Do(pollReq)
		if perr != nil {
			continue
		}
		pollRaw, _ := io.ReadAll(io.LimitReader(pollResp.Body, 4<<20))
		_ = pollResp.Body.Close()
		if pollResp.StatusCode == http.StatusOK && len(bytes.TrimSpace(pollRaw)) > 2 {
			latest = pollRaw
			if time.Since(start) >= minCollect {
				return latest, nil
			}
		}
	}
	if len(latest) > 0 {
		return latest, nil
	}
	return raw, nil
}

// queueTidarr queues an album/track URL or ID on a configured Tidarr instance.
func (p *plugin) queueTidarr(ctx context.Context, targetURL string) ([]byte, error) {
	p.mu.RLock()
	base := strings.TrimSuffix(p.cfg.TidarrURL, "/")
	tok := p.cfg.TidarrToken
	p.mu.RUnlock()
	if base == "" {
		return nil, fmt.Errorf("tidarr not configured")
	}
	body, _ := json.Marshal(map[string]any{"url": targetURL})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/save", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("tidarr status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func (p *plugin) httpHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.RLock()
		cfg := p.cfg
		p.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"slskd_configured":  cfg.SlskdURL != "",
			"tidarr_configured": cfg.TidarrURL != "",
			"previews_enabled":  cfg.previewsEnabled(),
		})
	})
	mux.HandleFunc("POST /slskd/search", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Query) == "" {
			http.Error(w, "missing query", http.StatusBadRequest)
			return
		}
		raw, err := p.searchSlskd(r.Context(), in.Query)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	})
	mux.HandleFunc("POST /tidarr/download", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.URL) == "" {
			http.Error(w, "missing url", http.StatusBadRequest)
			return
		}
		raw, err := p.queueTidarr(r.Context(), in.URL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	})
	return mux
}

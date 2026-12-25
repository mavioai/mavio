// Command lyrics is the LRCLIB lyrics provider plugin for Mavio.
// It searches and downloads synced LRC and plain lyrics from lrclib.net
// with zero configuration required.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/mavioai/mavio/libs/plugin/guest"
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

const defaultBaseURL = "https://lrclib.net"

func init() {
	p := &plugin{baseURL: defaultBaseURL}
	guest.Handle(pluginv1connect.NewPluginServiceHandler(p))
	guest.Handle(pluginv1connect.NewLyricsProviderServiceHandler(p))
}

type config struct {
	BaseURL string `json:"base_url"`
}

type plugin struct {
	mu         sync.RWMutex
	baseURL    string
	httpClient *http.Client
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg config
	if req.GetConfigJson() != "" {
		if err := json.Unmarshal([]byte(req.GetConfigJson()), &cfg); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("configuration: %w", err))
		}
	}
	p.mu.Lock()
	p.baseURL = strings.TrimSuffix(strings.TrimSpace(cfg.BaseURL), "/")
	if p.baseURL == "" {
		p.baseURL = defaultBaseURL
	}
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

func (p *plugin) client() (*http.Client, string) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	c := p.httpClient
	if c == nil {
		c = guest.HTTPClient()
	}
	return c, p.baseURL
}

type lrclibEntry struct {
	ID           int     `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

func (p *plugin) SearchLyrics(ctx context.Context, req *pluginv1.SearchLyricsRequest) (*pluginv1.SearchLyricsResponse, error) {
	track := strings.TrimSpace(req.GetName())
	if track == "" {
		return &pluginv1.SearchLyricsResponse{}, nil
	}
	artist := ""
	if len(req.GetArtists()) > 0 {
		artist = strings.TrimSpace(req.GetArtists()[0])
	}

	httpClient, base := p.client()
	params := url.Values{}
	params.Set("track_name", track)
	if artist != "" {
		params.Set("artist_name", artist)
	}
	if alb := strings.TrimSpace(req.GetAlbum()); alb != "" {
		params.Set("album_name", alb)
	}
	u := base + "/api/search?" + params.Encode()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("User-Agent", "Mavio/1.0 (https://github.com/mavioai/mavio)")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("lrclib search: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &pluginv1.SearchLyricsResponse{}, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var entries []lrclibEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("decode lrclib search: %w", err)
	}

	wantDur := 0.0
	if req.HasDuration() {
		wantDur = req.GetDuration().AsDuration().Seconds()
	}

	type scored struct {
		rl    *pluginv1.RemoteLyrics
		score float64
	}
	var list []scored
	for _, e := range entries {
		if e.Instrumental || (strings.TrimSpace(e.SyncedLyrics) == "" && strings.TrimSpace(e.PlainLyrics) == "") {
			continue
		}
		synced := strings.TrimSpace(e.SyncedLyrics) != ""
		sc := 0.5
		if synced {
			sc += 0.25
		}
		if strings.EqualFold(e.TrackName, track) {
			sc += 0.1
		}
		if artist != "" && strings.EqualFold(e.ArtistName, artist) {
			sc += 0.1
		}
		if wantDur > 0 && e.Duration > 0 {
			diff := math.Abs(e.Duration - wantDur)
			if diff <= 2 {
				sc += 0.15
			} else if diff > 10 {
				sc -= 0.25
			}
		}
		sc = max(0.0, min(1.0, sc))
		var artists []string
		if e.ArtistName != "" {
			artists = []string{e.ArtistName}
		}
		var durPB *durationpb.Duration
		if e.Duration > 0 {
			durPB = durationpb.New(time.Duration(e.Duration * float64(time.Second)))
		}
		rl := pluginv1.RemoteLyrics_builder{
			Id:       proto.String(strconv.Itoa(e.ID)),
			Name:     proto.String(e.TrackName),
			Artists:  artists,
			Album:    proto.String(e.AlbumName),
			Duration: durPB,
			Synced:   proto.Bool(synced),
			Score:    proto.Float64(sc),
		}.Build()
		list = append(list, scored{rl: rl, score: sc})
	}
	slices.SortFunc(list, func(a, b scored) int {
		if b.score > a.score {
			return 1
		}
		if b.score < a.score {
			return -1
		}
		return 0
	})
	out := make([]*pluginv1.RemoteLyrics, len(list))
	for i, s := range list {
		out[i] = s.rl
	}
	return pluginv1.SearchLyricsResponse_builder{Lyrics: out}.Build(), nil
}

func (p *plugin) DownloadLyrics(ctx context.Context, req *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("missing lyrics id"))
	}
	httpClient, base := p.client()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/get/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("User-Agent", "Mavio/1.0 (https://github.com/mavioai/mavio)")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("lrclib get: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("lyrics %s not found", id))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lrclib get status %d", resp.StatusCode)
	}
	var e lrclibEntry
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&e); err != nil {
		return nil, err
	}
	if s := strings.TrimSpace(e.SyncedLyrics); s != "" {
		return pluginv1.DownloadLyricsResponse_builder{
			Content: proto.String(s),
			Synced:  proto.Bool(true),
		}.Build(), nil
	}
	return pluginv1.DownloadLyricsResponse_builder{
		Content: proto.String(strings.TrimSpace(e.PlainLyrics)),
		Synced:  proto.Bool(false),
	}.Build(), nil
}

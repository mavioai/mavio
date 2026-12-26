package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/plugin/challenge"
	"github.com/mavioai/mavio/libs/plugin/proxy"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/access"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/gfriends"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// requestTimeout bounds one request to a site.
const requestTimeout = 30 * time.Second

// config is the plugin's configuration.
type config struct {
	// Proxy is the ID of the server's proxy the sites are reached
	// through: the system proxy when unset, none when empty.
	Proxy *string `json:"proxy"`
	// Exclude are the hosts reached directly.
	Exclude []string `json:"exclude"`
	// Cookies are the Cookie headers of the sites behind an age gate or a
	// login, by site: javbus, javdb.
	Cookies map[string]string `json:"cookies"`
	// Disabled are the sites never asked.
	Disabled []string `json:"disabled"`
}

func (c *config) proxyID() string {
	if c.Proxy == nil {
		return proxy.SystemID
	}
	return *c.Proxy
}

// hostService is the server's host API the plugin calls.
type hostService interface {
	proxy.Lister
	challenge.Solver
}

// plugin implements the plugin's services.
type plugin struct {
	log     *slog.Logger
	version string
	// host is the host API, nil without one.
	host hostService
	// sites are every site the plugin reads, by name.
	sites map[string]source.Source
	gate  *access.Gate
	cache *access.Cache
	// headshot returns the address of a headshot of the performer of the
	// names; "" without one.
	headshot func(names ...string) string
	// placeholder reports whether an image's address answers with a
	// placeholder rather than the image (dmmPlaceholder).
	placeholder func(ctx context.Context, hc *http.Client, url string) bool

	mu sync.RWMutex
	q  *querier
}

func newPlugin(log *slog.Logger, version, dataDir string, host hostService, sites map[string]source.Source) *plugin {
	stateDir := ""
	if dataDir != "" {
		stateDir = filepath.Join(dataDir, "state")
	}
	p := &plugin{
		log: log, version: version, host: host, sites: sites,
		gate: access.New(log, stateDir, time.Now), cache: access.NewCache(stateDir, time.Now),
		placeholder: dmmPlaceholder,
	}
	p.q = p.querier(&http.Client{Timeout: requestTimeout}, config{})
	p.headshot = gfriends.New(log, stateDir, time.Now, func() *http.Client { return p.current().sess.HTTP }).Headshot
	return p
}

func (p *plugin) querier(hc *http.Client, c config) *querier {
	sites := map[string]source.Source{}
	for name, s := range p.sites {
		disabled := false
		for _, d := range c.Disabled {
			disabled = disabled || d == name
		}
		if !disabled {
			sites[name] = s
		}
	}
	return &querier{
		log: p.log, sites: sites, cache: p.cache, sess: &source.Session{HTTP: hc, Gate: p.gate, Cookies: c.Cookies},
		placeholder: func(ctx context.Context, u string) bool { return p.placeholder(ctx, hc, u) },
	}
}

func (p *plugin) current() *querier {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.q
}

// Describe implements PluginService.
func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	m := pluginv1.Manifest_builder{Id: proto.String(ID), Version: proto.String(p.version)}.Build()
	return pluginv1.DescribeResponse_builder{Manifest: m}.Build(), nil
}

// Configure implements PluginService: the sites are reached through the
// configured proxy, solving challenges through the server.
func (p *plugin) Configure(ctx context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var c config
	if s := req.GetConfigJson(); s != "" {
		if err := json.Unmarshal([]byte(s), &c); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
	}
	hc, err := p.client(ctx, c)
	if err != nil {
		return nil, err
	}
	q := p.querier(hc, c)
	p.mu.Lock()
	p.q = q
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

// client returns the HTTP client of a configuration.
func (p *plugin) client(ctx context.Context, c config) (*http.Client, error) {
	exclude := c.Exclude
	if exclude == nil {
		exclude = []string{"localhost", "127.0.0.1"}
	}
	var px *pluginv1.Proxy
	if id := c.proxyID(); id != "" && p.host != nil {
		proxies, err := proxy.List(ctx, p.host, id)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
		}
		if px = proxies[id]; px == nil {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "proxy %s: %v", id, proxy.ErrNotFound)
		}
	}
	var rt http.RoundTripper = proxy.Transport(px, proxy.Bypass(exclude))
	if p.host != nil {
		rt = &challenge.Transport{Next: rt, Solver: p.host, ProxyID: px.GetId()}
	}
	return &http.Client{Transport: rt, Timeout: requestTimeout}, nil
}

// Health implements PluginService.
func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

// Shutdown implements PluginService.
func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

// lookupWork runs the lookup's chain; found is false when it is no JAV
// work or no site has it.
func (p *plugin) lookupWork(ctx context.Context, l *pluginv1.Lookup) (w work, found bool, err error) {
	if l.GetKind() != pluginv1.MediaKind_MEDIA_KIND_JAV {
		return work{}, false, nil
	}
	c, ok := codeOf(l.GetCode(), l.GetName())
	if !ok {
		return work{}, false, nil
	}
	s, err := p.current().query(ctx, c, core.JAVSystem(l.GetJavSystem()), []string{l.GetName()})
	if errors.Is(err, errNoSource) {
		return work{}, false, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return work{}, false, err
		}
		return work{}, false, connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	}
	return work{Work: s, code: c.Display}, true, nil
}

// Search implements MetadataProviderService: a code names one work, the
// only result.
func (p *plugin) Search(ctx context.Context, req *pluginv1.SearchRequest) (*pluginv1.SearchResponse, error) {
	w, found, err := p.lookupWork(ctx, req.GetLookup())
	if err != nil || !found {
		return &pluginv1.SearchResponse{}, err
	}
	year, _ := strconv.Atoi(firstN(w.ReleaseDate, 4))
	r := pluginv1.SearchResult_builder{
		Name: proto.String(w.code + " " + w.Title), Year: proto.Int32(int32(year)), Overview: proto.String(w.Overview),
		ExternalIds: w.externalIDs(), ImageUrl: proto.String(w.Cover), Score: proto.Float64(1),
	}.Build()
	return pluginv1.SearchResponse_builder{Results: []*pluginv1.SearchResult{r}}.Build(), nil
}

// GetMetadata implements MetadataProviderService.
func (p *plugin) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	l := req.GetLookup()
	w, found, err := p.lookupWork(ctx, l)
	if err != nil || !found {
		return &pluginv1.GetMetadataResponse{}, err
	}
	return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(true), Metadata: w.metadata(l.GetLanguage(), p.headshot)}.Build(), nil
}

// GetImages implements ImageProviderService.
func (p *plugin) GetImages(ctx context.Context, req *pluginv1.GetImagesRequest) (*pluginv1.GetImagesResponse, error) {
	w, found, err := p.lookupWork(ctx, req.GetLookup())
	if err != nil || !found {
		return &pluginv1.GetImagesResponse{}, err
	}
	return pluginv1.GetImagesResponse_builder{Images: w.images()}.Build(), nil
}

var (
	_ pluginv1connect.PluginServiceHandler           = (*plugin)(nil)
	_ pluginv1connect.MetadataProviderServiceHandler = (*plugin)(nil)
	_ pluginv1connect.ImageProviderServiceHandler    = (*plugin)(nil)
)

func firstN(s string, n int) string {
	if len(s) < n {
		return s
	}
	return s[:n]
}

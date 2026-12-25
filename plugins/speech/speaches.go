// Whisper, Kokoro and Piper on speaches (docs/plugins.md §8.16): the plugin's
// container dependency "speaches", which the server runs on a container engine
// with a GPU when it gives one, or an administrator elsewhere.

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// containerName is the container dependency's name in manifest.json.
const containerName = "speaches"

// speachesClient tracks the speaches container's address from HostService and
// manages models downloaded into its volume.
type speachesClient struct {
	host       pluginv1connect.HostServiceClient
	httpClient *http.Client
	log        *slog.Logger

	mu      sync.RWMutex
	address string
	state   string
}

func newSpeachesClient(hostHTTP *http.Client, address string, log *slog.Logger) *speachesClient {
	if log == nil {
		log = slog.Default()
	}
	var hostClient pluginv1connect.HostServiceClient
	if hostHTTP != nil {
		hostClient = pluginv1connect.NewHostServiceClient(hostHTTP, guest.HostURL)
	}
	return &speachesClient{
		host:       hostClient,
		httpClient: &http.Client{},
		log:        log,
		address:    strings.TrimRight(address, "/"),
	}
}

func (s *speachesClient) baseURL() (string, error) {
	s.mu.RLock()
	addr, state := s.address, s.state
	s.mu.RUnlock()
	if addr == "" {
		if state == "" {
			state = "unset"
		}
		return "", fmt.Errorf("speaches container is not running (%s)", state)
	}
	return addr + "/v1", nil
}

func (s *speachesClient) setAddress(address, state string) {
	s.mu.Lock()
	s.address = strings.TrimRight(address, "/")
	s.state = state
	s.mu.Unlock()
}

// refresh reads the speaches container's address from the host API.
func (s *speachesClient) refresh(ctx context.Context) {
	if s.host == nil {
		return
	}
	resp, err := s.host.ListContainers(ctx, &pluginv1.ListContainersRequest{})
	if err != nil {
		s.log.WarnContext(ctx, "list container dependencies", "err", err)
		return
	}
	for _, c := range resp.GetContainers() {
		if c.GetName() != containerName {
			continue
		}
		state := strings.ToLower(strings.TrimPrefix(c.GetState().String(), "CONTAINER_STATE_"))
		if c.GetError() != "" {
			state += ": " + c.GetError()
		}
		s.setAddress(c.GetAddress(), state)
		return
	}
	s.setAddress("", "")
}

func (s *speachesClient) modelURL(model string) (string, error) {
	base, err := s.baseURL()
	if err != nil {
		return "", err
	}
	return base + "/models/" + escapeModelPath(model), nil
}

func escapeModelPath(model string) string {
	parts := strings.Split(model, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// has reports whether model is downloaded in speaches.
func (s *speachesClient) has(ctx context.Context, model string) bool {
	u, err := s.modelURL(model)
	if err != nil {
		return false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return false
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// download asks speaches to download model into its volume.
func (s *speachesClient) download(ctx context.Context, model string) error {
	u, err := s.modelURL(model)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return fmt.Errorf("download %s: %w", model, err)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", model, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return fmt.Errorf("download %s: %d %s", model, resp.StatusCode, string(body))
	}
	return nil
}

// load warms a downloaded model into speaches' memory.
func (s *speachesClient) load(ctx context.Context, model string) error {
	s.mu.RLock()
	addr := s.address
	s.mu.RUnlock()
	if addr == "" {
		return fmt.Errorf("load %s: speaches container is not running", model)
	}
	u := addr + "/api/ps/" + escapeModelPath(model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return fmt.Errorf("load %s: %w", model, err)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("load %s: %w", model, err)
	}
	defer resp.Body.Close()
	// 409 means already loaded.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusConflict {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return fmt.Errorf("load %s: %d %s", model, resp.StatusCode, string(body))
	}
	return nil
}

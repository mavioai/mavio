package wasm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/plugin/internal/abi"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestPluginFetchHonorsRequestTimeoutMs(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-time.After(5 * time.Second):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	p := &Plugin{
		manifest: &pluginv1.Manifest{},
		opts: Options{
			FetchClient: srv.Client(),
			AllowHost:   func(context.Context, string, string) bool { return true },
		},
	}

	rawReq, err := json.Marshal(abi.FetchRequest{
		Method:    http.MethodGet,
		URL:       srv.URL + "/slow",
		TimeoutMs: 120,
	})
	if err != nil {
		t.Fatalf("marshal FetchRequest: %v", err)
	}

	start := time.Now()
	resp := p.fetch(context.Background(), rawReq)
	elapsed := time.Since(start)
	<-started

	if resp.Error == "" {
		t.Fatalf("expected timeout error from slow upstream, got status=%d", resp.Status)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("fetch took %v, expected cancellation near 120ms", elapsed)
	}
}

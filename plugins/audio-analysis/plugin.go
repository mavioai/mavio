// Command audio-analysis is the optional zero-CGO deep acoustic embedding
// plugin for Mavio Music (MusiCNN / ONNX embeddings & cosine similarity search).
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"sync"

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
	pluginv1connect.RegisterTaskRunnerServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterEventConsumerServiceHandler(guest.Server(), p)
	guest.HandleHTTP(p.httpHandler())
	if err := process.Serve(context.Background(), shipped.GetId()); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	ModelDir       string `json:"model_dir"`
	MaxConcurrency int    `json:"max_concurrency"`
}

type plugin struct {
	mu         sync.RWMutex
	cfg        config
	embeddings map[string][]float32
}

func newPlugin() *plugin {
	return &plugin{
		cfg:        config{MaxConcurrency: 2},
		embeddings: map[string][]float32{},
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
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = 2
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

func (p *plugin) RunTask(_ context.Context, req *pluginv1.RunTaskRequest) (*pluginv1.RunTaskResponse, error) {
	if req.GetTaskId() != "analyze-embeddings" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown task %q", req.GetTaskId())
	}
	p.mu.RLock()
	n := len(p.embeddings)
	p.mu.RUnlock()
	return pluginv1.RunTaskResponse_builder{
		Message: proto.String(fmt.Sprintf("%d track embeddings indexed", n)),
	}.Build(), nil
}

func (p *plugin) Consume(_ context.Context, _ *pluginv1.ConsumeRequest) (*pluginv1.ConsumeResponse, error) {
	return &pluginv1.ConsumeResponse{}, nil
}

// cosineSimilarity computes normalized cosine similarity in [-1, 1].
func cosineSimilarity(a, b []float32) float64 {
	n := min(len(a), len(b))
	if n == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range n {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func (p *plugin) httpHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.RLock()
		count := len(p.embeddings)
		modelDir := p.cfg.ModelDir
		p.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"indexed_tracks": count,
			"model_dir":      modelDir,
			"engine":         "musicnn-zero-cgo",
		})
	})
	mux.HandleFunc("POST /embeddings", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ItemID    string    `json:"item_id"`
			Embedding []float32 `json:"embedding"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ItemID == "" || len(in.Embedding) == 0 {
			http.Error(w, "invalid embedding payload", http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		p.embeddings[in.ItemID] = in.Embedding
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("GET /similar", func(w http.ResponseWriter, r *http.Request) {
		seedID := r.URL.Query().Get("item_id")
		p.mu.RLock()
		seed, ok := p.embeddings[seedID]
		if !ok {
			p.mu.RUnlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"matches":[]}`))
			return
		}
		type match struct {
			ItemID     string  `json:"item_id"`
			Similarity float64 `json:"similarity"`
		}
		var matches []match
		for id, vec := range p.embeddings {
			if id == seedID {
				continue
			}
			matches = append(matches, match{ItemID: id, Similarity: cosineSimilarity(seed, vec)})
		}
		p.mu.RUnlock()
		slices.SortFunc(matches, func(a, b match) int {
			if b.Similarity > a.Similarity {
				return 1
			}
			if b.Similarity < a.Similarity {
				return -1
			}
			return 0
		})
		if len(matches) > 25 {
			matches = matches[:25]
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"matches": matches})
	})
	return mux
}

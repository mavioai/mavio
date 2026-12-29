// Command audio-analysis is the optional zero-CGO deep acoustic embedding
// plugin for Mavio Music (MusiCNN / ONNX Runtime via purego + log-mel
// spectral fallback & cosine similarity search).
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	"github.com/mavioai/mavio/libs/plugin/guest/process"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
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
	FFmpegPath     string `json:"ffmpeg_path"`
}

type storedEmbedding struct {
	Model      string    `json:"model"`
	Vector     []float32 `json:"vector"`
	HostSynced bool      `json:"host_synced,omitempty"`
}

type plugin struct {
	mu         sync.RWMutex
	cfg        config
	embeddings map[string]storedEmbedding
	sess       *ortSession
	modelPath  string
	engineName string
}

func newPlugin() *plugin {
	return &plugin{
		cfg:        config{MaxConcurrency: 2},
		embeddings: map[string]storedEmbedding{},
		engineName: "logmel-spectral-fallback",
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
	if p.sess != nil {
		p.sess.close()
		p.sess = nil
	}
	p.cfg = cfg
	p.modelPath = ""
	p.engineName = "logmel-spectral-fallback"
	p.mu.Unlock()

	p.tryLoadONNX(cfg.ModelDir)
	p.loadDiskIndex(cfg.ModelDir)
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) tryLoadONNX(modelDir string) {
	if strings.TrimSpace(modelDir) == "" {
		return
	}
	candidates := []string{
		filepath.Join(modelDir, "musicnn.onnx"),
		filepath.Join(modelDir, "msd-musicnn-1.onnx"),
		filepath.Join(modelDir, "clap_audio.onnx"),
	}
	var found string
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			found = c
			break
		}
	}
	if found == "" {
		return
	}
	sess, err := newORTSession(found, true, modelDir)
	if err != nil {
		slog.Warn("audio-analysis ONNX session unavailable, using log-mel spectral fallback", "model", found, "err", err)
		return
	}
	p.mu.Lock()
	p.sess = sess
	p.modelPath = found
	p.engineName = "musicnn-onnx"
	p.mu.Unlock()
	slog.Info("audio-analysis loaded zero-CGO ONNX model", "model", found)
}

func (p *plugin) loadDiskIndex(modelDir string) {
	if strings.TrimSpace(modelDir) == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(modelDir, "embeddings.json"))
	if err != nil {
		return
	}
	var disk map[string]storedEmbedding
	if json.Unmarshal(raw, &disk) != nil {
		return
	}
	p.mu.Lock()
	for k, v := range disk {
		if len(v.Vector) > 0 {
			p.embeddings[k] = v
		}
	}
	p.mu.Unlock()
}

func (p *plugin) saveDiskIndex() {
	p.mu.RLock()
	dir := strings.TrimSpace(p.cfg.ModelDir)
	if dir == "" {
		p.mu.RUnlock()
		return
	}
	snap := make(map[string]storedEmbedding, len(p.embeddings))
	for k, v := range p.embeddings {
		snap[k] = v
	}
	p.mu.RUnlock()
	raw, err := json.Marshal(snap)
	if err != nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	tmp := filepath.Join(dir, "embeddings.json.tmp")
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, filepath.Join(dir, "embeddings.json"))
	}
}

func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	p.saveDiskIndex()
	p.mu.Lock()
	if p.sess != nil {
		p.sess.close()
		p.sess = nil
	}
	p.mu.Unlock()
	return &pluginv1.ShutdownResponse{}, nil
}

// analyzeFile decodes an audio file (honoring optional CUE start/end offsets)
// and computes its normalized acoustic embedding using ONNX MusiCNN when loaded
// or the log-mel spectral fallback.
func (p *plugin) analyzeFile(ctx context.Context, audioPath string, startSec, durSec float64) ([]float32, string, error) {
	p.mu.RLock()
	ff := p.cfg.FFmpegPath
	sess := p.sess
	engine := p.engineName
	p.mu.RUnlock()

	pcm, err := decodeMonoPCM16k(ctx, ff, audioPath, startSec, durSec)
	if err != nil {
		return nil, "", err
	}
	return p.embedPCM(pcm, sess, engine)
}

func (p *plugin) hostMusicClient() musicv1connect.MusicLibraryServiceClient {
	hc := guest.HostClient()
	if hc == nil || guest.HostURL == "" {
		return nil
	}
	return musicv1connect.NewMusicLibraryServiceClient(guest.ConnectClient(hc, guest.HostURL))
}

func (p *plugin) pushHostEmbedding(ctx context.Context, itemID, model string, vec []float32) error {
	cli := p.hostMusicClient()
	if cli == nil {
		return fmt.Errorf("host music client unavailable")
	}
	if itemID == "" || len(vec) == 0 {
		return fmt.Errorf("empty item_id or embedding")
	}
	if _, err := cli.UpsertAudioEmbedding(ctx, musicv1.UpsertAudioEmbeddingRequest_builder{
		ItemId:    proto.String(itemID),
		Model:     proto.String(model),
		Embedding: vec,
	}.Build()); err != nil {
		slog.Warn("audio-analysis failed to persist embedding to host store", "item", itemID, "model", model, "err", err)
		return err
	}
	return nil
}

func (p *plugin) needsRecompute(itemID string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	cur, ok := p.embeddings[itemID]
	if !ok || len(cur.Vector) == 0 {
		return true
	}
	// Recompute whenever the active engine upgraded (e.g. fallback -> musicnn-onnx)
	// or a previous host UpsertAudioEmbedding failed and must be retried.
	return cur.Model != p.engineName || !cur.HostSynced
}

func (p *plugin) pendingHostSync(itemID string) (storedEmbedding, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	cur, ok := p.embeddings[itemID]
	if ok && len(cur.Vector) > 0 && cur.Model == p.engineName && !cur.HostSynced {
		return cur, true
	}
	return storedEmbedding{}, false
}

func cueBoundsForSource(src *libraryv1.MediaSource) (startSec, durSec float64) {
	if src == nil {
		return 0, 0
	}
	if src.GetCueStart() != nil {
		startSec = src.GetCueStart().AsDuration().Seconds()
	}
	if src.GetCueEnd() != nil {
		endSec := src.GetCueEnd().AsDuration().Seconds()
		if endSec > startSec {
			durSec = endSec - startSec
		}
	}
	return startSec, durSec
}

func (p *plugin) embedPCM(pcm []float32, sess *ortSession, engine string) ([]float32, string, error) {
	mel := extractLogMelSpectrogram(pcm, melSampleRate, melNFFT, melHopLength, melNumBands)
	if len(mel) == 0 {
		return nil, "", fmt.Errorf("audio too short for mel spectrogram")
	}
	if sess != nil {
		if vec, err := computeONNXEmbedding(sess, mel); err == nil && len(vec) > 0 {
			return vec, engine, nil
		}
	}
	vec := computeSpectralEmbedding(mel)
	if len(vec) == 0 {
		return nil, "", fmt.Errorf("failed to compute spectral embedding")
	}
	return vec, "logmel-spectral-fallback", nil
}

func (p *plugin) hostItemsClient() libraryv1connect.ItemServiceClient {
	hc := guest.HostClient()
	if hc == nil || guest.HostURL == "" {
		return nil
	}
	return libraryv1connect.NewItemServiceClient(guest.ConnectClient(hc, guest.HostURL))
}

func (p *plugin) RunTask(ctx context.Context, req *pluginv1.RunTaskRequest) (*pluginv1.RunTaskResponse, error) {
	if req.GetTaskId() != "analyze-embeddings" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown task %q", req.GetTaskId())
	}
	var analyzed, synced, dirty int
	if itemsCli := p.hostItemsClient(); itemsCli != nil {
		const pageSize int32 = 200
		for offset := int32(0); ; offset += pageSize {
			resp, err := itemsCli.ListItems(ctx, libraryv1.ListItemsRequest_builder{
				Kinds:  []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_TRACK},
				Limit:  proto.Int32(pageSize),
				Offset: proto.Int32(offset),
			}.Build())
			if err != nil || len(resp.GetItems()) == 0 {
				break
			}
			for _, it := range resp.GetItems() {
				id := it.GetId()
				if !p.needsRecompute(id) {
					continue
				}
				// If the vector is already up to date locally and only failed
				// host persistence previously, retry UpsertAudioEmbedding directly.
				if cached, ok := p.pendingHostSync(id); ok {
					if p.pushHostEmbedding(ctx, id, cached.Model, cached.Vector) == nil {
						p.mu.Lock()
						cached.HostSynced = true
						p.embeddings[id] = cached
						p.mu.Unlock()
						synced++
						dirty++
						if dirty%20 == 0 {
							p.saveDiskIndex()
						}
					}
					continue
				}
				det, derr := itemsCli.GetItem(ctx, libraryv1.GetItemRequest_builder{Id: proto.String(id)}.Build())
				if derr != nil || len(det.GetMediaSources()) == 0 {
					continue
				}
				src := det.GetMediaSources()[0]
				fp := src.GetPath()
				if fp == "" {
					continue
				}
				startSec, durSec := cueBoundsForSource(src)
				vec, model, aerr := p.analyzeFile(ctx, fp, startSec, durSec)
				if aerr != nil {
					continue
				}
				hostOK := p.pushHostEmbedding(ctx, id, model, vec) == nil
				p.mu.Lock()
				p.embeddings[id] = storedEmbedding{Model: model, Vector: vec, HostSynced: hostOK}
				p.mu.Unlock()
				analyzed++
				dirty++
				if dirty%20 == 0 {
					p.saveDiskIndex()
				}
			}
			if int32(len(resp.GetItems())) < pageSize {
				break
			}
		}
	}
	if dirty > 0 {
		p.saveDiskIndex()
	}
	p.mu.RLock()
	total := len(p.embeddings)
	eng := p.engineName
	p.mu.RUnlock()
	return pluginv1.RunTaskResponse_builder{
		Message: proto.String(fmt.Sprintf("%d track embeddings indexed (%d newly analyzed, %d re-synced via %s)", total, analyzed, synced, eng)),
	}.Build(), nil
}

func (p *plugin) Consume(ctx context.Context, req *pluginv1.ConsumeRequest) (*pluginv1.ConsumeResponse, error) {
	itemsCli := p.hostItemsClient()
	if itemsCli == nil {
		return &pluginv1.ConsumeResponse{}, nil
	}
	updated := false
	for _, ev := range req.GetEvents() {
		if ev.GetType() != "item.added" || ev.GetItemId() == "" {
			continue
		}
		det, err := itemsCli.GetItem(ctx, libraryv1.GetItemRequest_builder{Id: proto.String(ev.GetItemId())}.Build())
		if err != nil || det.GetItem().GetKind() != libraryv1.ItemKind_ITEM_KIND_TRACK || len(det.GetMediaSources()) == 0 {
			continue
		}
		src := det.GetMediaSources()[0]
		fp := src.GetPath()
		if fp == "" {
			continue
		}
		startSec, durSec := cueBoundsForSource(src)
		if vec, model, aerr := p.analyzeFile(ctx, fp, startSec, durSec); aerr == nil && len(vec) > 0 {
			hostOK := p.pushHostEmbedding(ctx, ev.GetItemId(), model, vec) == nil
			p.mu.Lock()
			p.embeddings[ev.GetItemId()] = storedEmbedding{Model: model, Vector: vec, HostSynced: hostOK}
			p.mu.Unlock()
			updated = true
		}
	}
	if updated {
		p.saveDiskIndex()
	}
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
		modelPath := p.modelPath
		engine := p.engineName
		onnxReady := p.sess != nil
		p.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"indexed_tracks": count,
			"model_dir":      modelDir,
			"model_path":     modelPath,
			"onnx_ready":     onnxReady,
			"engine":         engine,
		})
	})
	mux.HandleFunc("POST /analyze", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ItemID   string `json:"item_id"`
			FilePath string `json:"file_path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ItemID == "" || in.FilePath == "" {
			http.Error(w, "item_id and file_path required", http.StatusBadRequest)
			return
		}
		vec, model, err := p.analyzeFile(r.Context(), in.FilePath, 0, 0)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		hostOK := p.pushHostEmbedding(r.Context(), in.ItemID, model, vec) == nil
		p.mu.Lock()
		p.embeddings[in.ItemID] = storedEmbedding{Model: model, Vector: vec, HostSynced: hostOK}
		p.mu.Unlock()
		p.saveDiskIndex()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"item_id":   in.ItemID,
			"model":     model,
			"dim":       len(vec),
			"embedding": vec,
		})
	})
	mux.HandleFunc("POST /embeddings", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ItemID    string    `json:"item_id"`
			Model     string    `json:"model"`
			Embedding []float32 `json:"embedding"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ItemID == "" || len(in.Embedding) == 0 {
			http.Error(w, "invalid embedding payload", http.StatusBadRequest)
			return
		}
		model := in.Model
		if model == "" {
			model = "external"
		}
		p.mu.Lock()
		p.embeddings[in.ItemID] = storedEmbedding{Model: model, Vector: l2Normalize(in.Embedding)}
		p.mu.Unlock()
		p.saveDiskIndex()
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
		for id, entry := range p.embeddings {
			if id == seedID || entry.Model != seed.Model || len(entry.Vector) != len(seed.Vector) {
				continue
			}
			matches = append(matches, match{ItemID: id, Similarity: cosineSimilarity(seed.Vector, entry.Vector)})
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

// Command photo-analysis is the optional zero-CGO visual intelligence plugin
// for Mavio Photos (InsightFace face recognition + DBSCAN clustering,
// multilingual SigLIP2/CLIP semantic search, PP-OCRv5 live text, and an
// in-process int8 quantized vector index).
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	_ "golang.org/x/image/webp"
	"google.golang.org/protobuf/encoding/protojson"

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
	pluginv1connect.RegisterVisionProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterTaskRunnerServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterEventConsumerServiceHandler(guest.Server(), p)
	if err := process.Serve(context.Background(), shipped.GetId()); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	EnableFaces      *bool   `json:"enable_faces"`
	FaceModel        string  `json:"face_model"`
	EnableSemantic   *bool   `json:"enable_semantic"`
	SemanticModel    string  `json:"semantic_model"`
	EnableOCR        *bool   `json:"enable_ocr"`
	OCRModel         string  `json:"ocr_model"`
	ModelDir         string  `json:"model_dir"`
	HFMirror         string  `json:"hf_mirror"`
	IdleTTLSeconds   int     `json:"idle_ttl_seconds"`
	RemoteMLURL      string  `json:"remote_ml_url"`
	MaxConcurrency   int     `json:"max_concurrency"`
	MinFaceScore     float32 `json:"min_face_score"`
	OCRMaxResolution int     `json:"ocr_max_resolution"`
	PreferHardwareEP bool    `json:"prefer_hardware_ep"`
}

func normalizeModelAlias(kind, name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "siglip2-base", "vit-b-16-siglip2-256":
		return "ViT-B-16-SigLIP2-256"
	case "siglip2-so400m", "vit-so400m-16-siglip2-384":
		return "ViT-SO400M-16-SigLIP2-384"
	case "xlm-roberta-large", "xlm-roberta-large-vit-b-16plus":
		return "XLM-Roberta-Large-Vit-B-16Plus"
	case "nllb-clip", "nllb-clip-base-siglip":
		return "nllb-clip-base-siglip"
	case "buffalo_s":
		return "buffalo_s"
	case "buffalo_l":
		return "buffalo_l"
	case "antelopev2":
		return "antelopev2"
	case "pp-ocrv5-mobile", "pp-ocrv5_mobile":
		return "PP-OCRv5_mobile"
	case "pp-ocrv5-server", "pp-ocrv5_server":
		return "PP-OCRv5_server"
	default:
		if _, ok := knownModels[name]; ok {
			return name
		}
		switch kind {
		case "faces":
			return "buffalo_l"
		case "ocr":
			return "PP-OCRv5_mobile"
		default:
			return "ViT-B-16-SigLIP2-256"
		}
	}
}

func detectExecutionProvider(modelDir string, preferHW bool) string {
	ortPath := findORTLibrary(modelDir)
	if ortPath == "" {
		return "none"
	}
	if preferHW {
		dir := filepath.Dir(ortPath)
		switch runtime.GOOS {
		case "darwin":
			if runtime.GOARCH == "arm64" {
				return "coreml"
			}
		case "linux":
			if _, err := os.Stat(filepath.Join(dir, "libonnxruntime_providers_cuda.so")); err == nil {
				return "cuda"
			}
			if _, err := os.Stat(filepath.Join(dir, "libonnxruntime_providers_openvino.so")); err == nil {
				return "openvino"
			}
		case "windows":
			if _, err := os.Stat(filepath.Join(dir, "onnxruntime_providers_cuda.dll")); err == nil {
				return "cuda"
			}
		}
	}
	return "onnxruntime-cpu"
}

func (c config) facesEnabled() bool    { return c.EnableFaces == nil || *c.EnableFaces }
func (c config) semanticEnabled() bool { return c.EnableSemantic == nil || *c.EnableSemantic }
func (c config) ocrEnabled() bool      { return c.EnableOCR == nil || *c.EnableOCR }

type plugin struct {
	mu      sync.RWMutex
	cfg     config
	pool    *sessionPool
	vectors *VectorIndex
	httpCli *http.Client
	sem     chan struct{}
}

func newPlugin() *plugin {
	p := &plugin{
		cfg: config{
			FaceModel:      "buffalo_l",
			SemanticModel:  "ViT-B-16-SigLIP2-256",
			OCRModel:       "PP-OCRv5_mobile",
			IdleTTLSeconds: 300,
			MaxConcurrency: 2,
		},
		pool: newSessionPool(5*time.Minute, func(v any) {
			if s, ok := v.(*ortSession); ok {
				s.close()
			}
		}),
		vectors: NewVectorIndex(),
		httpCli: &http.Client{Timeout: 60 * time.Second},
		sem:     make(chan struct{}, 2),
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if n := p.pool.EvictIdle(); n > 0 {
				slog.Info("photo-analysis: evicted idle ONNX sessions", "count", n)
			}
		}
	}()
	return p
}

// Describe returns the plugin manifest.
func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

// Configure applies plugin settings, reloads the persisted int8 vector index
// and resets the ONNX session pool TTL.
func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	cfg := config{
		FaceModel:      "buffalo_l",
		SemanticModel:  "ViT-B-16-SigLIP2-256",
		OCRModel:       "PP-OCRv5_mobile",
		IdleTTLSeconds: 300,
		MaxConcurrency: 2,
	}
	if req.GetConfigJson() != "" {
		if err := json.Unmarshal([]byte(req.GetConfigJson()), &cfg); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "configuration: %v", err).WithCause(err)
		}
	}
	if cfg.ModelDir == "" {
		cfg.ModelDir = os.Getenv("MAVIO_PLUGIN_DATA_DIR")
	}
	if cfg.IdleTTLSeconds < 30 {
		cfg.IdleTTLSeconds = 300
	}
	if cfg.MaxConcurrency < 1 {
		cfg.MaxConcurrency = 2
	}

	p.mu.Lock()
	p.cfg = cfg
	p.sem = make(chan struct{}, cfg.MaxConcurrency)
	p.mu.Unlock()

	p.pool.CloseAll()
	p.pool.SetTTL(time.Duration(cfg.IdleTTLSeconds) * time.Second)
	if cfg.ModelDir != "" {
		_ = p.vectors.Load(filepath.Join(cfg.ModelDir, "vectors.bin"))
	}
	return &pluginv1.ConfigureResponse{}, nil
}

// Health reports plugin liveness.
func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: new(true)}.Build(), nil
}

// Shutdown flushes the vector index and releases all ONNX sessions.
func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	p.mu.RLock()
	modelDir := p.cfg.ModelDir
	p.mu.RUnlock()
	if modelDir != "" {
		_ = p.vectors.Save(filepath.Join(modelDir, "vectors.bin"))
	}
	p.pool.CloseAll()
	return &pluginv1.ShutdownResponse{}, nil
}

// ============================================================================
// VisionProviderService
// ============================================================================

func (p *plugin) acquireSlot(ctx context.Context) (func(), error) {
	p.mu.RLock()
	sem := p.sem
	p.mu.RUnlock()
	if sem == nil {
		return func() {}, nil
	}
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *plugin) semanticModelReady(cfg config, ortReady bool) bool {
	if cfg.RemoteMLURL != "" {
		return true
	}
	if !ortReady || !cfg.semanticEnabled() {
		return false
	}
	spec, ok := knownModels[cfg.SemanticModel]
	return ok && modelFilesPresent(cfg.ModelDir, spec)
}

// GetVisionCapabilities reports enabled capabilities, selected models and
// whether ONNX Runtime + semantic models are ready on this host.
func (p *plugin) GetVisionCapabilities(context.Context, *pluginv1.GetVisionCapabilitiesRequest) (*pluginv1.GetVisionCapabilitiesResponse, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()
	ortReady := findORTLibrary(cfg.ModelDir) != ""
	ep := "none"
	if cfg.RemoteMLURL != "" {
		ep = "remote-gpu"
	} else if ortReady {
		ep = detectExecutionProvider(cfg.ModelDir, cfg.PreferHardwareEP)
	}
	return pluginv1.GetVisionCapabilitiesResponse_builder{
		FacesEnabled:      new(cfg.facesEnabled()),
		SemanticEnabled:   new(cfg.semanticEnabled()),
		OcrEnabled:        new(cfg.ocrEnabled()),
		FaceModel:         new(cfg.FaceModel),
		SemanticModel:     new(cfg.SemanticModel),
		OcrModel:          new(cfg.OCRModel),
		OrtReady:          new(ortReady),
		ExecutionProvider: new(ep),
		SemanticReady:     new(p.semanticModelReady(cfg, ortReady)),
	}.Build(), nil
}

// ConfigureVision hot-updates model selection, detection thresholds, hardware
// execution provider preference and idle session TTL (G-13).
func (p *plugin) ConfigureVision(ctx context.Context, req *pluginv1.ConfigureVisionRequest) (*pluginv1.ConfigureVisionResponse, error) {
	p.mu.Lock()
	changedModels := false
	semanticChanged := false
	if m := strings.TrimSpace(req.GetClipModel()); m != "" {
		norm := normalizeModelAlias("semantic", m)
		if norm != p.cfg.SemanticModel {
			p.cfg.SemanticModel = norm
			changedModels = true
			semanticChanged = true
		}
	}
	if m := strings.TrimSpace(req.GetFaceModel()); m != "" {
		norm := normalizeModelAlias("faces", m)
		if norm != p.cfg.FaceModel {
			p.cfg.FaceModel = norm
			changedModels = true
		}
	}
	if m := strings.TrimSpace(req.GetOcrModel()); m != "" {
		norm := normalizeModelAlias("ocr", m)
		if norm != p.cfg.OCRModel {
			p.cfg.OCRModel = norm
			changedModels = true
		}
	}
	if req.GetMinFaceScore() > 0 && req.GetMinFaceScore() < 1 {
		p.cfg.MinFaceScore = req.GetMinFaceScore()
	}
	if req.GetOcrMaxResolution() >= 320 && req.GetOcrMaxResolution() <= 4096 {
		p.cfg.OCRMaxResolution = int(req.GetOcrMaxResolution())
	}
	if req.GetModelTtlSeconds() >= 0 {
		p.cfg.IdleTTLSeconds = int(req.GetModelTtlSeconds())
	}
	changedEP := req.GetPreferHardwareEp() != p.cfg.PreferHardwareEP
	p.cfg.PreferHardwareEP = req.GetPreferHardwareEp()
	ttl := p.cfg.IdleTTLSeconds
	modelDir := p.cfg.ModelDir
	p.mu.Unlock()

	if changedModels || changedEP {
		p.pool.CloseAll()
	}
	if semanticChanged {
		p.vectors.Clear()
		if modelDir != "" {
			_ = p.vectors.Save(filepath.Join(modelDir, "vectors.bin"))
		}
	}
	p.pool.SetTTL(time.Duration(ttl) * time.Second)
	caps, err := p.GetVisionCapabilities(ctx, &pluginv1.GetVisionCapabilitiesRequest{})
	if err != nil {
		return nil, err
	}
	return pluginv1.ConfigureVisionResponse_builder{Capabilities: caps}.Build(), nil
}

// AnalyzeImage runs local ONNX Runtime pipelines (SigLIP2/CLIP visual encoder,
// InsightFace SCRFD+ArcFace, PP-OCRv5 DBNet+CTC) or forwards to RemoteMLURL.
// Never fabricates fake semantic embeddings when ONNX models are absent.
func (p *plugin) AnalyzeImage(ctx context.Context, req *pluginv1.AnalyzeImageRequest) (*pluginv1.AnalyzeImageResponse, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	releaseSlot, err := p.acquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseSlot()

	if cfg.RemoteMLURL != "" {
		if resp, err := p.analyzeRemote(ctx, cfg.RemoteMLURL, req); err == nil {
			return resp, nil
		}
	}

	resp := pluginv1.AnalyzeImageResponse_builder{
		SemanticModel: new(cfg.SemanticModel),
	}

	if len(req.GetImageBytes()) == 0 {
		return resp.Build(), nil
	}
	img, _, decErr := image.Decode(bytes.NewReader(req.GetImageBytes()))
	if decErr != nil {
		return resp.Build(), nil
	}

	if req.GetComputeEmbedding() && cfg.semanticEnabled() {
		if vec := p.computeImageEmbeddingLocal(cfg, img); len(vec) > 0 {
			q, scale := QuantizeInt8(vec)
			// Do NOT upsert into p.vectors here: AnalyzeImage carries no owner_id;
			// the host persists the embedding and calls UpsertVectors with the
			// authoritative owner_id (and excludes locked/hidden/trashed assets).
			resp.Semantic = pluginv1.QuantizedVector_builder{
				ItemId:    new(req.GetItemId()),
				Dim:       new(int32(len(vec))),
				Scale:     new(scale),
				Quantized: q,
			}.Build()
		}
	}

	if req.GetDetectFaces() && cfg.facesEnabled() {
		if faces := p.detectFacesLocal(cfg, img); len(faces) > 0 {
			resp.Faces = faces
		}
	}

	if req.GetExtractOcr() && cfg.ocrEnabled() {
		if ocrBoxes := p.extractOCRLocal(cfg, img); len(ocrBoxes) > 0 {
			resp.OcrBoxes = ocrBoxes
		}
	}

	return resp.Build(), nil
}

// EncodeText encodes a multilingual query into the exact same embedding space
// as visual.onnx using tokenizer.json + textual.onnx (or RemoteMLURL). Returns
// an empty vector when neither local ONNX models nor RemoteMLURL are ready so
// the server falls back honestly to structured/OCR/Pinyin search.
func (p *plugin) EncodeText(ctx context.Context, req *pluginv1.EncodeTextRequest) (*pluginv1.EncodeTextResponse, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	q := strings.TrimSpace(req.GetQuery())
	if q == "" || !cfg.semanticEnabled() {
		return pluginv1.EncodeTextResponse_builder{Model: new(cfg.SemanticModel)}.Build(), nil
	}

	releaseSlot, err := p.acquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseSlot()

	if cfg.RemoteMLURL != "" {
		if vec, err := p.encodeTextRemote(ctx, cfg.RemoteMLURL, q, req.GetLanguage()); err == nil && len(vec) > 0 {
			return pluginv1.EncodeTextResponse_builder{
				Embedding: l2Normalize(vec),
				Model:     new(cfg.SemanticModel),
			}.Build(), nil
		}
	}

	vec := p.encodeTextLocal(cfg, q, req.GetLanguage())
	return pluginv1.EncodeTextResponse_builder{
		Embedding: vec,
		Model:     new(cfg.SemanticModel),
	}.Build(), nil
}

// SearchSimilarVectors searches the in-process int8 quantized vector index,
// pre-filtering by owner_ids before top-K selection.
func (p *plugin) SearchSimilarVectors(_ context.Context, req *pluginv1.SearchSimilarVectorsRequest) (*pluginv1.SearchSimilarVectorsResponse, error) {
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 50
	}
	minScore := req.GetMinScore()
	owners := req.GetOwnerIds()
	var hits []VectorMatch
	if seed := req.GetSeedItemId(); seed != "" {
		hits = p.vectors.SearchByItem(seed, limit, minScore, owners...)
	} else {
		hits = p.vectors.Search(req.GetQueryEmbedding(), limit, minScore, owners...)
	}
	out := make([]*pluginv1.VectorMatch, len(hits))
	for i, h := range hits {
		out[i] = pluginv1.VectorMatch_builder{
			ItemId: new(h.ItemID),
			Score:  new(h.Score),
		}.Build()
	}
	return pluginv1.SearchSimilarVectorsResponse_builder{Matches: out}.Build(), nil
}

// UpsertVectors hydrates or updates the in-process vector index from Mavio's
// database (SQLite or PostgreSQL) with per-owner tenant metadata.
func (p *plugin) UpsertVectors(_ context.Context, req *pluginv1.UpsertVectorsRequest) (*pluginv1.UpsertVectorsResponse, error) {
	for _, v := range req.GetVectors() {
		p.vectors.Upsert(v.GetItemId(), v.GetOwnerId(), v.GetQuantized(), v.GetScale())
	}
	for _, id := range req.GetRemoveItemIds() {
		p.vectors.Remove(id)
	}
	p.mu.RLock()
	modelDir := p.cfg.ModelDir
	p.mu.RUnlock()
	if modelDir != "" {
		_ = p.vectors.Save(filepath.Join(modelDir, "vectors.bin"))
	}
	return pluginv1.UpsertVectorsResponse_builder{
		IndexedCount: new(int32(p.vectors.Count())),
	}.Build(), nil
}

// ClusterFaces clusters face embeddings with birthdate-aware DBSCAN cosine distance.
func (p *plugin) ClusterFaces(_ context.Context, req *pluginv1.ClusterFacesRequest) (*pluginv1.ClusterFacesResponse, error) {
	samples := make([]faceSample, len(req.GetFaces()))
	for i, f := range req.GetFaces() {
		samples[i] = faceSample{
			FaceID:        f.GetFaceId(),
			PersonID:      f.GetPersonId(),
			Embedding:     f.GetEmbedding(),
			TakenAtUnix:   f.GetTakenAtUnix(),
			BirthDateUnix: f.GetBirthDateUnix(),
		}
	}
	clusters := clusterFacesDBSCAN(samples, req.GetMaxDistance(), int(req.GetMinFaces()))
	out := make([]*pluginv1.FaceCluster, len(clusters))
	for i, c := range clusters {
		out[i] = pluginv1.FaceCluster_builder{
			PersonId: new(c.PersonID),
			FaceIds:  c.FaceIDs,
		}.Build()
	}
	return pluginv1.ClusterFacesResponse_builder{Clusters: out}.Build(), nil
}

// ============================================================================
// TaskRunnerService & EventConsumerService
// ============================================================================

// RunTask executes maintenance tasks ("download-models", "cluster-faces").
func (p *plugin) RunTask(ctx context.Context, req *pluginv1.RunTaskRequest) (*pluginv1.RunTaskResponse, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	switch req.GetTaskId() {
	case "download-models":
		var targets []string
		if cfg.facesEnabled() {
			targets = append(targets, cfg.FaceModel)
		}
		if cfg.semanticEnabled() {
			targets = append(targets, cfg.SemanticModel)
		}
		if cfg.ocrEnabled() {
			targets = append(targets, cfg.OCRModel)
		}
		for _, name := range targets {
			spec, ok := knownModels[name]
			if !ok {
				continue
			}
			if err := downloadModel(ctx, p.httpCli, cfg.ModelDir, cfg.HFMirror, spec); err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "download %s: %v", name, err)
			}
		}
		return &pluginv1.RunTaskResponse{}, nil

	case "cluster-faces":
		return &pluginv1.RunTaskResponse{}, nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unknown task %q", req.GetTaskId())
	}
}

// Consume receives host lifecycle events.
func (p *plugin) Consume(context.Context, *pluginv1.ConsumeRequest) (*pluginv1.ConsumeResponse, error) {
	return &pluginv1.ConsumeResponse{}, nil
}

// ============================================================================
// ONNX Semantic Image & Text Inference + Remote GPU Client
// ============================================================================

func (p *plugin) computeImageEmbeddingLocal(cfg config, img image.Image) []float32 {
	spec, ok := knownModels[cfg.SemanticModel]
	if !ok || !modelFilesPresent(cfg.ModelDir, spec) {
		return nil
	}
	visualPath := modelLocalPath(cfg.ModelDir, spec.Name, "visual.onnx")
	sessAny, release, err := p.pool.Acquire("visual:"+visualPath, func() (any, error) {
		return newORTSession(visualPath, cfg.PreferHardwareEP, cfg.ModelDir)
	})
	if err != nil {
		return nil
	}
	defer release()
	sess, ok := sessAny.(*ortSession)
	if !ok {
		return nil
	}
	side := 256
	if strings.Contains(cfg.SemanticModel, "384") {
		side = 384
	}
	prepCfg := loadCLIPPreprocessCfg(modelLocalPath(cfg.ModelDir, spec.Name, "preprocess_cfg.json"), side)
	tensor := imageCLIPPreprocessToCHW(img, prepCfg)
	out, _, rerr := sess.runFloat32(tensor, []int64{1, 3, int64(prepCfg.Size), int64(prepCfg.Size)})
	if rerr != nil || len(out) == 0 {
		return nil
	}
	return l2Normalize(out)
}

func (p *plugin) encodeTextLocal(cfg config, query, lang string) []float32 {
	spec, ok := knownModels[cfg.SemanticModel]
	if !ok || !modelFilesPresent(cfg.ModelDir, spec) {
		return nil
	}
	tokPath := modelLocalPath(cfg.ModelDir, spec.Name, "tokenizer.json")
	tokAny, releaseTok, err := p.pool.Acquire("tok:"+tokPath, func() (any, error) {
		return loadHFTokenizer(tokPath)
	})
	if err != nil {
		return nil
	}
	defer releaseTok()
	tok, ok := tokAny.(*hfTokenizer)
	if !ok {
		return nil
	}

	textPath := modelLocalPath(cfg.ModelDir, spec.Name, "textual.onnx")
	sessAny, releaseSess, err := p.pool.Acquire("textual:"+textPath, func() (any, error) {
		return newORTSession(textPath, cfg.PreferHardwareEP, cfg.ModelDir)
	})
	if err != nil {
		return nil
	}
	defer releaseSess()
	sess, ok := sessAny.(*ortSession)
	if !ok {
		return nil
	}

	seqLen := 64
	if strings.Contains(strings.ToUpper(cfg.SemanticModel), "CLIP") && !strings.Contains(strings.ToUpper(cfg.SemanticModel), "SIGLIP") {
		seqLen = 77
	}
	if prefix := flores200Prefix(cfg.SemanticModel, lang); prefix != "" {
		query = prefix + query
	}
	ids, mask := tok.Encode(query, seqLen)
	out, _, rerr := sess.runInt64(ids, mask, []int64{1, int64(seqLen)})
	if rerr != nil || len(out) == 0 {
		return nil
	}
	return l2Normalize(out)
}

func imageToCHWTensor(data []byte, w, h int) ([]float32, bool) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, false
	}
	return imageToCHW(img, w, h), true
}

func imageToCHW(img image.Image, w, h int) []float32 {
	b := img.Bounds()
	bw, bh := b.Dx(), b.Dy()
	out := make([]float32, 3*w*h)
	plane := w * h
	for y := range h {
		sy := b.Min.Y + y*bh/h
		for x := range w {
			sx := b.Min.X + x*bw/w
			r, g, bl, _ := img.At(sx, sy).RGBA()
			idx := y*w + x
			out[idx] = (float32(r>>8)/255.0 - 0.5) / 0.5
			out[plane+idx] = (float32(g>>8)/255.0 - 0.5) / 0.5
			out[2*plane+idx] = (float32(bl>>8)/255.0 - 0.5) / 0.5
		}
	}
	return out
}

func (p *plugin) encodeTextRemote(ctx context.Context, baseURL, query, lang string) ([]float32, error) {
	payload, _ := json.Marshal(map[string]string{"query": query, "language": lang})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/encode-text", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := p.httpCli.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote encode-text status %d", resp.StatusCode)
	}
	var out struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Embedding, nil
}

func (p *plugin) analyzeRemote(ctx context.Context, baseURL string, req *pluginv1.AnalyzeImageRequest) (*pluginv1.AnalyzeImageResponse, error) {
	url := strings.TrimRight(baseURL, "/") + "/analyze"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(req.GetImageBytes()))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/octet-stream")
	httpReq.Header.Set("X-Item-Id", req.GetItemId())
	resp, err := p.httpCli.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote ML status %d", resp.StatusCode)
	}
	var out pluginv1.AnalyzeImageResponse
	dec := json.NewDecoder(resp.Body)
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	if err := protojson.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

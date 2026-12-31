package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestQuantizeInt8AndOwnerScopedVectorIndex(t *testing.T) {
	t.Parallel()
	idx := NewVectorIndex()

	v1 := make([]float32, 512)
	v2 := make([]float32, 512)
	v3 := make([]float32, 512)
	for i := range 512 {
		v1[i] = float32(math.Sin(float64(i) * 0.05))
		v2[i] = v1[i] + 0.05*float32(math.Cos(float64(i)*0.1)) // very close to v1
		v3[i] = -v1[i]                                         // opposite direction
	}

	q1, s1 := QuantizeInt8(v1)
	q2, s2 := QuantizeInt8(v2)
	q3, s3 := QuantizeInt8(v3)
	if len(q1) != 512 {
		t.Fatalf("quantized length = %d, want 512", len(q1))
	}
	dq1 := DequantizeInt8(q1, s1)
	n1 := l2Normalize(v1)
	var dot float32
	for i := range n1 {
		dot += n1[i] * dq1[i]
	}
	if dot < 0.995 {
		t.Fatalf("quantization recall dot = %f, want >= 0.995", dot)
	}

	// Owner-scoped indexing (P1-4): alice owns photo-1, bob owns photo-2 & photo-3.
	idx.Upsert("photo-1", "alice", q1, s1)
	idx.Upsert("photo-2", "bob", q2, s2)
	idx.Upsert("photo-3", "bob", q3, s3)

	// Unfiltered search sees both photo-1 and photo-2.
	allHits := idx.Search(v1, 10, 0.5)
	if len(allHits) != 2 || allHits[0].ItemID != "photo-1" || allHits[1].ItemID != "photo-2" {
		t.Fatalf("Search hits = %+v, want [photo-1, photo-2]", allHits)
	}
	// Owner-scoped search for bob MUST NOT return alice's photo-1 even though photo-1 scores higher!
	bobHits := idx.Search(v1, 1, 0.5, "bob")
	if len(bobHits) != 1 || bobHits[0].ItemID != "photo-2" {
		t.Fatalf("Search(owner=bob) = %+v, want [photo-2]", bobHits)
	}
	byItem := idx.SearchByItem("photo-1", 10, 0.5)
	if len(byItem) != 1 || byItem[0].ItemID != "photo-2" {
		t.Fatalf("SearchByItem = %+v, want [photo-2]", byItem)
	}

	// Disk persistence roundtrip (MVIX v2 preserves owner_id!).
	p := filepath.Join(t.TempDir(), "vectors.bin")
	if err := idx.Save(p); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded := NewVectorIndex()
	if err := loaded.Load(p); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Count() != 3 {
		t.Fatalf("loaded count = %d, want 3", loaded.Count())
	}
	bobLoaded := loaded.Search(v1, 1, 0.5, "bob")
	if len(bobLoaded) != 1 || bobLoaded[0].ItemID != "photo-2" {
		t.Fatalf("loaded owner-scoped search = %+v, want [photo-2]", bobLoaded)
	}
	loaded.Remove("photo-2")
	if loaded.Count() != 2 {
		t.Fatalf("after remove count = %d, want 2", loaded.Count())
	}
}

func TestClusterFacesDBSCAN(t *testing.T) {
	t.Parallel()
	samples := []faceSample{
		{FaceID: "f-alice-seed", PersonID: "person-alice", Embedding: []float32{1, 0, 0, 0}},
		{FaceID: "f-alice-new1", Embedding: []float32{0.98, 0.05, 0, 0}},
		{FaceID: "f-alice-new2", Embedding: []float32{0.95, -0.1, 0, 0}},
		{FaceID: "f-bob-1", Embedding: []float32{0, 1, 0, 0}},
		{FaceID: "f-bob-2", Embedding: []float32{0.05, 0.99, 0.02, 0}},
		{FaceID: "f-bob-3", Embedding: []float32{-0.04, 0.98, -0.05, 0}},
		{FaceID: "f-noise", Embedding: []float32{0, 0, 1, 0}},
	}
	clusters := clusterFacesDBSCAN(samples, 0.5, 3)
	if len(clusters) != 2 {
		t.Fatalf("clusters = %+v, want 2", clusters)
	}
	var sawAlice, sawBob bool
	for _, c := range clusters {
		if c.PersonID == "person-alice" && len(c.FaceIDs) == 2 {
			sawAlice = true
		}
		if c.PersonID == "" && len(c.FaceIDs) == 3 {
			sawBob = true
		}
	}
	if !sawAlice || !sawBob {
		t.Fatalf("unexpected clusters: %+v", clusters)
	}
}

func TestSessionPoolRefCountedEvictionAndCloseAll(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	closed := 0
	pool := newSessionPool(5*time.Minute, func(any) { closed++ })
	pool.now = func() time.Time { return now }

	// Borrow session (refs=1). Even after TTL elapses, EvictIdle MUST NOT close it (no UAF!).
	_, release1, err := pool.Acquire("k1", func() (any, error) { return "sess1", nil })
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Minute)
	if n := pool.EvictIdle(); n != 0 || closed != 0 {
		t.Fatalf("evicted active borrowed session: n=%d closed=%d", n, closed)
	}

	// CloseAll while borrowed must defer closing until release1() runs.
	pool.CloseAll()
	if closed != 0 {
		t.Fatalf("CloseAll freed in-flight session early: closed=%d", closed)
	}
	release1()
	if closed != 1 {
		t.Fatalf("expected deferred close on release: closed=%d, want 1", closed)
	}

	// Idle session (refs=0) evicts normally after TTL.
	_, release2, err := pool.Acquire("k2", func() (any, error) { return "sess2", nil })
	if err != nil {
		t.Fatal(err)
	}
	release2()
	now = now.Add(6 * time.Minute)
	if n := pool.EvictIdle(); n != 1 || closed != 2 {
		t.Fatalf("expected idle eviction: n=%d closed=%d", n, closed)
	}
}

func TestTokenizerCTCNMSAndNoFakeSemanticFallback(t *testing.T) {
	t.Parallel()
	// 1. HuggingFace tokenizer.json (Unigram/SentencePiece) parsing & encoding.
	tokFile := filepath.Join(t.TempDir(), "tokenizer.json")
	tokJSON := `{
		"model": {
			"type": "Unigram",
			"vocab": [["<pad>", 0], ["<s>", 0], ["</s>", 0], ["<unk>", 0], ["▁sunset", -1], ["▁beach", -1], ["▁东京", -1]]
		}
	}`
	if err := os.WriteFile(tokFile, []byte(tokJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	tok, err := loadHFTokenizer(tokFile)
	if err != nil {
		t.Fatalf("loadHFTokenizer: %v", err)
	}
	ids, mask := tok.Encode("sunset 东京", 8)
	if ids[0] != 1 || ids[1] != 4 || ids[2] != 6 || ids[3] != 2 || mask[3] != 1 || mask[4] != 0 {
		t.Fatalf("Encode = ids:%v mask:%v", ids, mask)
	}

	// 2. PP-OCRv5 greedy CTC decoding (deduplicates repeats & drops blank=0).
	dict := []string{"", "H", "I", "!"}
	// 5 steps x 4 classes: H, H, blank, I, ! -> "HI!"
	logits := []float32{
		0.1, 0.9, 0.0, 0.0,
		0.1, 0.8, 0.0, 0.0,
		0.9, 0.0, 0.0, 0.0,
		0.0, 0.0, 0.9, 0.0,
		0.0, 0.0, 0.0, 0.95,
	}
	text, score := ctcDecodeGreedy(logits, 5, 4, dict)
	if text != "HI!" || score < 0.8 {
		t.Fatalf("ctcDecodeGreedy = (%q, %f), want (HI!, >=0.8)", text, score)
	}

	// 3. SCRFD NMS removes overlapping duplicate box.
	kept := nmsFaceBoxes([]faceBox{
		{x1: 0.1, y1: 0.1, x2: 0.5, y2: 0.5, score: 0.95},
		{x1: 0.12, y1: 0.12, x2: 0.51, y2: 0.51, score: 0.80},
		{x1: 0.6, y1: 0.6, x2: 0.9, y2: 0.9, score: 0.90},
	}, 0.4)
	if len(kept) != 2 {
		t.Fatalf("nmsFaceBoxes kept %d, want 2", len(kept))
	}

	// 4. Without ONNX models or RemoteMLURL, plugin MUST report SemanticReady=false
	// and MUST NOT fabricate fake FNV-hash or byte-n-gram vectors (P0-6).
	p := newPlugin()
	ctx := context.Background()
	if _, err := p.Configure(ctx, pluginv1.ConfigureRequest_builder{
		ConfigJson: new(`{"model_dir":"` + filepath.ToSlash(t.TempDir()) + `"}`),
	}.Build()); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	caps, err := p.GetVisionCapabilities(ctx, &pluginv1.GetVisionCapabilitiesRequest{})
	if err != nil || caps.GetSemanticReady() {
		t.Fatalf("expected SemanticReady=false without models, got %+v err=%v", caps, err)
	}
	enc, err := p.EncodeText(ctx, pluginv1.EncodeTextRequest_builder{Query: new("sunset")}.Build())
	if err != nil || len(enc.GetEmbedding()) != 0 {
		t.Fatalf("expected empty embedding when no text model ready, got len=%d err=%v", len(enc.GetEmbedding()), err)
	}

	// 5. RemoteMLURL forwards EncodeText cleanly and reports SemanticReady=true.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/encode-text" {
			_ = json.NewEncoder(w).Encode(map[string]any{"embedding": []float32{3, 4}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	if _, err := p.Configure(ctx, pluginv1.ConfigureRequest_builder{
		ConfigJson: new(`{"model_dir":"` + filepath.ToSlash(t.TempDir()) + `","remote_ml_url":"` + srv.URL + `"}`),
	}.Build()); err != nil {
		t.Fatalf("Configure(remote): %v", err)
	}
	capsR, _ := p.GetVisionCapabilities(ctx, &pluginv1.GetVisionCapabilitiesRequest{})
	if !capsR.GetSemanticReady() {
		t.Fatalf("expected SemanticReady=true with remote_ml_url")
	}
	encR, err := p.EncodeText(ctx, pluginv1.EncodeTextRequest_builder{Query: new("sunset")}.Build())
	if err != nil || len(encR.GetEmbedding()) != 2 || math.Abs(float64(encR.GetEmbedding()[0]-0.6)) > 0.01 {
		t.Fatalf("remote EncodeText = %+v, err=%v", encR.GetEmbedding(), err)
	}

	// 6. Verify imageToCHWTensor decodes JPEG cleanly.
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 128, B: 0, A: 255})
	var jbuf bytes.Buffer
	_ = jpeg.Encode(&jbuf, img, nil)
	if tensor, ok := imageToCHWTensor(jbuf.Bytes(), 8, 8); !ok || len(tensor) != 3*8*8 {
		t.Fatalf("imageToCHWTensor(jpeg) = ok:%v len:%d", ok, len(tensor))
	}

	// 7. Model mirror URL check.
	u := modelDownloadURL("https://hf-mirror.com/", "immich-app/buffalo_l", "detection/model.onnx")
	if want := "https://hf-mirror.com/immich-app/buffalo_l/resolve/main/detection/model.onnx"; u != want {
		t.Fatalf("modelDownloadURL = %q, want %q", u, want)
	}

	// 8. Face model local path resolution matches knownModels LocalName (R2-P0-2).
	for _, name := range []string{"buffalo_l", "buffalo_s"} {
		spec := knownModels[name]
		detP, recP, ok := faceModelPaths("/models", spec)
		if !ok || filepath.Base(detP) != spec.Files[0].LocalName || filepath.Base(recP) != spec.Files[1].LocalName {
			t.Fatalf("faceModelPaths(%s) = (%q, %q, %v), want (%s, %s)", name, detP, recP, ok, spec.Files[0].LocalName, spec.Files[1].LocalName)
		}
	}

	// 9. BGR channel order & PaddleOCR ImageNet normalization (R2-P0-2).
	pxImg := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := range 2 {
		for x := range 2 {
			pxImg.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	// Pure red pixel (R=255, G=0, B=0) in BGR ImageNet space:
	// plane 0 (B=0): (0 - 0.485)/0.229 ≈ -2.118; plane 2 (R=1): (1 - 0.406)/0.225 ≈ +2.640.
	bgrTensor := imageCropToCHW(pxImg, 0, 0, 1, 1, 2, 2, true, 1.0/255.0,
		[3]float32{0.485, 0.456, 0.406}, [3]float32{0.229, 0.224, 0.225})
	if bgrTensor[0] > -2.0 || bgrTensor[8] < 2.5 {
		t.Fatalf("expected BGR ImageNet tensor planes, got C0=%f C2=%f", bgrTensor[0], bgrTensor[8])
	}

	// 10. Dynamic SCRFD output tensor decoding works regardless of export order (R2-P0-2).
	mkHead := func(anchors, lastDim int) ortTensorOut {
		return ortTensorOut{
			Data:  make([]float32, anchors*lastDim),
			Shape: []int64{int64(anchors), int64(lastDim)},
		}
	}
	// Stride 8 -> 80*80*2 = 12800; stride 16 -> 3200; stride 32 -> 800.
	s8, s16, s32 := mkHead(12800, 1), mkHead(3200, 1), mkHead(800, 1)
	b8, b16, b32 := mkHead(12800, 4), mkHead(3200, 4), mkHead(800, 4)
	k8 := mkHead(12800, 10)
	// Place one confident detection at stride 32, cell (10,10) -> cx=320, cy=320, box [256..384].
	idx32 := (10*20 + 10) * 2
	s32.Data[idx32] = 0.92
	b32.Data[idx32*4] = 2.0   // left = 64px
	b32.Data[idx32*4+1] = 2.0 // top = 64px
	b32.Data[idx32*4+2] = 2.0 // right = 64px
	b32.Data[idx32*4+3] = 2.0 // bottom = 64px
	// Deliberately shuffle output order!
	shuffled := []ortTensorOut{b32, s16, k8, b8, s32, b16, s8}
	gotBoxes := decodeSCRFD(shuffled, 640, 0.7)
	if len(gotBoxes) != 1 || math.Abs(float64(gotBoxes[0].x1-0.4)) > 0.02 || math.Abs(float64(gotBoxes[0].x2-0.6)) > 0.02 {
		t.Fatalf("decodeSCRFD(shuffled) = %+v, want 1 box around [0.4..0.6]", gotBoxes)
	}
}

func TestConfigureVisionAndModelRegistry(t *testing.T) {
	t.Parallel()
	// Verify expanded G-13 model registry contains Immich's flagship models.
	for _, key := range []string{
		"buffalo_l", "buffalo_s", "antelopev2",
		"ViT-B-16-SigLIP2-256", "ViT-SO400M-16-SigLIP2-384", "XLM-Roberta-Large-Vit-B-16Plus",
		"nllb-clip-base-siglip", "PP-OCRv5_mobile", "PP-OCRv5_server",
	} {
		spec, ok := knownModels[key]
		if !ok || len(spec.Files) == 0 {
			t.Fatalf("expected knownModels[%q] with files, got %+v", key, spec)
		}
	}
	// Verify Immich-style alias normalization.
	if got := normalizeModelAlias("semantic", "siglip2-so400m"); got != "ViT-SO400M-16-SigLIP2-384" {
		t.Fatalf("normalizeModelAlias(siglip2-so400m) = %q, want ViT-SO400M-16-SigLIP2-384", got)
	}
	if got := normalizeModelAlias("semantic", "xlm-roberta-large"); got != "XLM-Roberta-Large-Vit-B-16Plus" {
		t.Fatalf("normalizeModelAlias(xlm-roberta-large) = %q, want XLM-Roberta-Large-Vit-B-16Plus", got)
	}
	if got := normalizeModelAlias("faces", "antelopev2"); got != "antelopev2" {
		t.Fatalf("normalizeModelAlias(antelopev2) = %q, want antelopev2", got)
	}

	p := newPlugin()
	ctx := context.Background()
	if _, err := p.Configure(ctx, pluginv1.ConfigureRequest_builder{
		ConfigJson: new(`{"model_dir":"` + filepath.ToSlash(t.TempDir()) + `"}`),
	}.Build()); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// ConfigureVision hot-updates active models, thresholds, TTL, and hardware EP preference.
	res, err := p.ConfigureVision(ctx, pluginv1.ConfigureVisionRequest_builder{
		ClipModel:        new("siglip2-so400m"),
		FaceModel:        new("antelopev2"),
		OcrModel:         new("PP-OCRv5_server"),
		MinFaceScore:     new(float32(0.8)),
		OcrMaxResolution: new(int32(1024)),
		ModelTtlSeconds:  new(int32(120)),
		PreferHardwareEp: new(false),
	}.Build())
	if err != nil {
		t.Fatalf("ConfigureVision: %v", err)
	}
	if res.GetCapabilities().GetSemanticModel() != "ViT-SO400M-16-SigLIP2-384" ||
		res.GetCapabilities().GetFaceModel() != "antelopev2" ||
		res.GetCapabilities().GetOcrModel() != "PP-OCRv5_server" {
		t.Fatalf("ConfigureVision capabilities = %+v", res.GetCapabilities())
	}
	if p.cfg.IdleTTLSeconds != 120 || p.cfg.MinFaceScore != 0.8 || p.cfg.OCRMaxResolution != 1024 {
		t.Fatalf("ConfigureVision did not update plugin cfg: %+v", p.cfg)
	}

	// P1-03: ModelTtlSeconds=0 disables idle eviction; toggling PreferHardwareEP closes pooled sessions.
	now := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	closed := 0
	p.pool = newSessionPool(5*time.Minute, func(any) { closed++ })
	p.pool.now = func() time.Time { return now }
	_, rel, err := p.pool.Acquire("ep-test", func() (any, error) { return "s1", nil })
	if err != nil {
		t.Fatal(err)
	}
	rel()
	if _, err := p.ConfigureVision(ctx, pluginv1.ConfigureVisionRequest_builder{
		ModelTtlSeconds:  new(int32(0)),
		PreferHardwareEp: new(false),
	}.Build()); err != nil {
		t.Fatalf("ConfigureVision(ttl=0): %v", err)
	}
	now = now.Add(24 * time.Hour)
	if n := p.pool.EvictIdle(); n != 0 || closed != 0 {
		t.Fatalf("TTL=0 should disable idle eviction, got evicted=%d closed=%d", n, closed)
	}
	if _, err := p.ConfigureVision(ctx, pluginv1.ConfigureVisionRequest_builder{
		PreferHardwareEp: new(true),
	}.Build()); err != nil {
		t.Fatalf("ConfigureVision(toggle EP): %v", err)
	}
	if closed != 1 {
		t.Fatalf("toggling PreferHardwareEP must close pooled sessions: closed=%d, want 1", closed)
	}

	// R2-P1-01: Switching ClipModel MUST clear the in-process VectorIndex so
	// incompatible embedding spaces (even with matching 768-dim width) never mix.
	qBytes, qScale := QuantizeInt8([]float32{1, 0, 0, 0})
	p.vectors.Upsert("asset-1", "owner-1", qBytes, qScale)
	if p.vectors.Count() != 1 {
		t.Fatalf("vectors.Count before switch = %d, want 1", p.vectors.Count())
	}
	// Same model must preserve indexed vectors.
	if _, err := p.ConfigureVision(ctx, pluginv1.ConfigureVisionRequest_builder{
		ClipModel: new("ViT-SO400M-16-SigLIP2-384"),
	}.Build()); err != nil {
		t.Fatalf("ConfigureVision(same clip model): %v", err)
	}
	if p.vectors.Count() != 1 {
		t.Fatalf("ConfigureVision with unchanged ClipModel cleared index: count=%d, want 1", p.vectors.Count())
	}
	// Different model MUST clear indexed vectors.
	if _, err := p.ConfigureVision(ctx, pluginv1.ConfigureVisionRequest_builder{
		ClipModel: new("nllb-clip-base-siglip"),
	}.Build()); err != nil {
		t.Fatalf("ConfigureVision(switch clip model): %v", err)
	}
	if p.vectors.Count() != 0 {
		t.Fatalf("R2-P1-01 VIOLATION: switching ClipModel left %d stale vectors in index, want 0", p.vectors.Count())
	}
}

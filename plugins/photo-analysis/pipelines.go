package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"image"
	"math"
	"os"
	"slices"
	"strings"
	"unicode"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// ============================================================================
// HuggingFace tokenizer.json Loader (SigLIP2 / XLM-R / CLIP BPE & Unigram)
// ============================================================================

type hfTokenizer struct {
	vocab      map[string]int64
	padID      int64
	eosID      int64
	bosID      int64
	unkID      int64
	hasBOS     bool
	isUnigram  bool
	maxPieceLn int
}

func loadHFTokenizer(path string) (*hfTokenizer, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Model struct {
			Type  string          `json:"type"`
			Vocab json.RawMessage `json:"vocab"`
		} `json:"model"`
		AddedTokens []struct {
			ID      int64  `json:"id"`
			Content string `json:"content"`
		} `json:"added_tokens"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	tok := &hfTokenizer{
		vocab:     make(map[string]int64),
		isUnigram: strings.EqualFold(doc.Model.Type, "Unigram"),
	}
	// Model.Vocab is either map[string]int64 (BPE/WordPiece) or [][token, score] (Unigram/SentencePiece).
	var mapVocab map[string]int64
	if err := json.Unmarshal(doc.Model.Vocab, &mapVocab); err == nil && len(mapVocab) > 0 {
		tok.vocab = mapVocab
	} else {
		var listVocab [][]json.RawMessage
		if err := json.Unmarshal(doc.Model.Vocab, &listVocab); err == nil {
			for i, pair := range listVocab {
				if len(pair) == 0 {
					continue
				}
				var piece string
				if json.Unmarshal(pair[0], &piece) == nil {
					tok.vocab[piece] = int64(i)
				}
			}
		}
	}
	for _, at := range doc.AddedTokens {
		tok.vocab[at.Content] = at.ID
	}
	for k := range tok.vocab {
		if len(k) > tok.maxPieceLn {
			tok.maxPieceLn = len(k)
		}
	}
	if tok.maxPieceLn > 64 {
		tok.maxPieceLn = 64
	}
	lookupFirst := func(names ...string) (int64, bool) {
		for _, n := range names {
			if id, ok := tok.vocab[n]; ok {
				return id, true
			}
		}
		return 0, false
	}
	if id, ok := lookupFirst("<pad>", "[PAD]", "<|endoftext|>"); ok {
		tok.padID = id
	}
	if id, ok := lookupFirst("</s>", "<|endoftext|>", "<eos>", "[SEP]"); ok {
		tok.eosID = id
	}
	if id, ok := lookupFirst("<s>", "<|startoftext|>", "<bos>", "[CLS]"); ok {
		tok.bosID = id
		tok.hasBOS = true
	}
	if id, ok := lookupFirst("<unk>", "[UNK]"); ok {
		tok.unkID = id
	}
	return tok, nil
}

// Encode tokenizes text into fixed-length int64 token IDs and attention mask
// using greedy longest-match subword segmentation (SentencePiece ▁ or BPE).
func (t *hfTokenizer) Encode(text string, seqLen int) (ids, mask []int64) {
	if seqLen <= 0 {
		seqLen = 64
	}
	ids = make([]int64, seqLen)
	mask = make([]int64, seqLen)
	for i := range seqLen {
		ids[i] = t.padID
	}
	pos := 0
	if t.hasBOS && pos < seqLen-1 {
		ids[pos] = t.bosID
		mask[pos] = 1
		pos++
	}
	norm := strings.TrimSpace(strings.ToLower(text))
	// SentencePiece models prefix word starts with U+2581 ('▁').
	sp := "\u2581" + strings.Join(strings.Fields(norm), "\u2581")
	runes := []rune(sp)
	for i := 0; i < len(runes) && pos < seqLen-1; {
		matched := false
		maxEnd := min(len(runes), i+24)
		for end := maxEnd; end > i; end-- {
			cand := string(runes[i:end])
			if id, ok := t.vocab[cand]; ok {
				ids[pos] = id
				mask[pos] = 1
				pos++
				i = end
				matched = true
				break
			}
			// Fallback without ▁ prefix for BPE/WordPiece vocabs.
			plain := strings.TrimPrefix(cand, "\u2581")
			if plain != "" && plain != cand {
				if id, ok := t.vocab[plain]; ok {
					ids[pos] = id
					mask[pos] = 1
					pos++
					i = end
					matched = true
					break
				}
			}
		}
		if !matched {
			if runes[i] != '\u2581' && !unicode.IsSpace(runes[i]) {
				ids[pos] = t.unkID
				mask[pos] = 1
				pos++
			}
			i++
		}
	}
	if pos < seqLen {
		ids[pos] = t.eosID
		mask[pos] = 1
	}
	return ids, mask
}

// ============================================================================
// InsightFace SCRFD Face Detection + ArcFace Recognition Pipeline
// ============================================================================

type faceBox struct {
	x1, y1, x2, y2 float32
	score          float32
	hasKPS         bool
	// 5 facial landmarks in letterbox-canvas pixel space (converted to source
	// image pixels by scale before Umeyama alignment).
	kps [5][2]float64
}

func iouBox(a, b faceBox) float32 {
	ix1 := max(a.x1, b.x1)
	iy1 := max(a.y1, b.y1)
	ix2 := min(a.x2, b.x2)
	iy2 := min(a.y2, b.y2)
	iw := max(float32(0), ix2-ix1)
	ih := max(float32(0), iy2-iy1)
	inter := iw * ih
	if inter <= 0 {
		return 0
	}
	areaA := max(float32(0), a.x2-a.x1) * max(float32(0), a.y2-a.y1)
	areaB := max(float32(0), b.x2-b.x1) * max(float32(0), b.y2-b.y1)
	union := areaA + areaB - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func nmsFaceBoxes(boxes []faceBox, iouThresh float32) []faceBox {
	if len(boxes) <= 1 {
		return boxes
	}
	slices.SortFunc(boxes, func(a, b faceBox) int {
		return cmp.Compare(b.score, a.score)
	})
	suppressed := make([]bool, len(boxes))
	var keep []faceBox
	for i := range boxes {
		if suppressed[i] {
			continue
		}
		keep = append(keep, boxes[i])
		for j := i + 1; j < len(boxes); j++ {
			if !suppressed[j] && iouBox(boxes[i], boxes[j]) > iouThresh {
				suppressed[j] = true
			}
		}
	}
	return keep
}

// decodeSCRFD decodes standard InsightFace SCRFD 3-stride outputs (strides 8, 16, 32)
// into normalized [0..1] face bounding boxes and 5-point facial landmarks.
// Outputs are dynamically classified by trailing dimension (1=scores, 4=bboxes,
// 10=kps) and sorted descending by anchor count.
func decodeSCRFD(outputs []ortTensorOut, detSize int, scoreThresh float32) []faceBox {
	return decodeSCRFDLetterbox(outputs, detSize, 1.0, detSize, detSize, scoreThresh)
}

func decodeSCRFDLetterbox(outputs []ortTensorOut, detSize int, scale float32, origW, origH int, scoreThresh float32) []faceBox {
	if len(outputs) < 6 {
		return nil
	}
	if scale <= 0 {
		scale = 1
	}
	if origW <= 0 {
		origW = detSize
	}
	if origH <= 0 {
		origH = detSize
	}
	var scoreHeads, bboxHeads, kpsHeads []ortTensorOut
	for _, out := range outputs {
		if len(out.Data) == 0 {
			continue
		}
		lastDim := 0
		if len(out.Shape) > 0 {
			lastDim = int(out.Shape[len(out.Shape)-1])
		}
		switch lastDim {
		case 1:
			scoreHeads = append(scoreHeads, out)
		case 4:
			bboxHeads = append(bboxHeads, out)
		case 10:
			kpsHeads = append(kpsHeads, out)
		default:
			if len(out.Shape) == 1 {
				scoreHeads = append(scoreHeads, out)
			}
		}
	}
	if len(scoreHeads) < 3 || len(bboxHeads) < 3 {
		return nil
	}
	slices.SortFunc(scoreHeads, func(a, b ortTensorOut) int {
		return cmp.Compare(len(b.Data), len(a.Data))
	})
	slices.SortFunc(bboxHeads, func(a, b ortTensorOut) int {
		return cmp.Compare(len(b.Data), len(a.Data))
	})
	slices.SortFunc(kpsHeads, func(a, b ortTensorOut) int {
		return cmp.Compare(len(b.Data), len(a.Data))
	})
	strides := [3]int{8, 16, 32}
	invScaleW := float32(1.0) / (scale * float32(origW))
	invScaleH := float32(1.0) / (scale * float32(origH))
	var boxes []faceBox
	for sIdx, stride := range strides {
		scores := scoreHeads[sIdx].Data
		bboxPreds := bboxHeads[sIdx].Data
		if len(scores) == 0 || len(bboxPreds) < len(scores)*4 {
			continue
		}
		var kpsPreds []float32
		if sIdx < len(kpsHeads) && len(kpsHeads[sIdx].Data) >= len(scores)*10 {
			kpsPreds = kpsHeads[sIdx].Data
		}
		cols := detSize / stride
		rows := detSize / stride
		numAnchors := len(scores) / max(1, rows*cols)
		if numAnchors < 1 {
			numAnchors = 1
		}
		for i, sc := range scores {
			if sc < scoreThresh {
				continue
			}
			cell := i / numAnchors
			cy := float32((cell / cols) * stride)
			cx := float32((cell % cols) * stride)
			d0 := bboxPreds[i*4] * float32(stride)
			d1 := bboxPreds[i*4+1] * float32(stride)
			d2 := bboxPreds[i*4+2] * float32(stride)
			d3 := bboxPreds[i*4+3] * float32(stride)
			x1 := max(float32(0), min(float32(1), (cx-d0)*invScaleW))
			y1 := max(float32(0), min(float32(1), (cy-d1)*invScaleH))
			x2 := max(float32(0), min(float32(1), (cx+d2)*invScaleW))
			y2 := max(float32(0), min(float32(1), (cy+d3)*invScaleH))
			if x2 > x1 && y2 > y1 {
				fb := faceBox{x1: x1, y1: y1, x2: x2, y2: y2, score: sc}
				if kpsPreds != nil {
					fb.hasKPS = true
					for k := range 5 {
						kx := (cx + kpsPreds[i*10+k*2]*float32(stride)) / scale
						ky := (cy + kpsPreds[i*10+k*2+1]*float32(stride)) / scale
						fb.kps[k] = [2]float64{float64(kx), float64(ky)}
					}
				}
				boxes = append(boxes, fb)
			}
		}
	}
	return nmsFaceBoxes(boxes, 0.4)
}

// imageCropToCHW crops normalized [x1,y1,x2,y2], resizes to w×h, and writes a
// CHW float32 tensor. When bgr is true, planes are emitted in OpenCV BGR order
// (C0=B, C1=G, C2=R); otherwise RGB order. Pixel values in [0,255] are first
// multiplied by scale (e.g. 1.0 or 1/255.0) before per-plane (v - mean[c]) / std[c].
func imageCropToCHW(img image.Image, x1, y1, x2, y2 float32, w, h int, bgr bool, scale float32, mean, std [3]float32) []float32 {
	b := img.Bounds()
	bw, bh := float32(b.Dx()), float32(b.Dy())
	rx0 := b.Min.X + int(x1*bw)
	ry0 := b.Min.Y + int(y1*bh)
	rx1 := b.Min.X + int(x2*bw)
	ry1 := b.Min.Y + int(y2*bh)
	cw := max(1, rx1-rx0)
	ch := max(1, ry1-ry0)
	out := make([]float32, 3*w*h)
	plane := w * h
	for y := range h {
		sy := min(b.Max.Y-1, max(b.Min.Y, ry0+y*ch/h))
		for x := range w {
			sx := min(b.Max.X-1, max(b.Min.X, rx0+x*cw/w))
			r, g, bl, _ := img.At(sx, sy).RGBA()
			c0, c1, c2 := float32(r>>8)*scale, float32(g>>8)*scale, float32(bl>>8)*scale
			if bgr {
				c0, c2 = c2, c0
			}
			idx := y*w + x
			out[idx] = (c0 - mean[0]) / std[0]
			out[plane+idx] = (c1 - mean[1]) / std[1]
			out[2*plane+idx] = (c2 - mean[2]) / std[2]
		}
	}
	return out
}

// faceModelPaths resolves the local ONNX filenames declared in knownModels for
// a face model spec (e.g. det_10g.onnx + w600k_r50.onnx for buffalo_l).
func faceModelPaths(modelDir string, spec modelSpec) (detPath, recPath string, ok bool) {
	if len(spec.Files) < 2 {
		return "", "", false
	}
	return modelLocalPath(modelDir, spec.Name, spec.Files[0].LocalName),
		modelLocalPath(modelDir, spec.Name, spec.Files[1].LocalName), true
}

func (p *plugin) detectFacesLocal(cfg config, img image.Image) []*pluginv1.DetectedFace {
	spec, ok := knownModels[cfg.FaceModel]
	if !ok || !modelFilesPresent(cfg.ModelDir, spec) {
		return nil
	}
	detPath, recPath, ok := faceModelPaths(cfg.ModelDir, spec)
	if !ok {
		return nil
	}
	detAny, releaseDet, err := p.pool.Acquire("face-det:"+detPath, func() (any, error) {
		return newORTSession(detPath, cfg.PreferHardwareEP, cfg.ModelDir)
	})
	if err != nil {
		return nil
	}
	defer releaseDet()
	detSess, ok := detAny.(*ortSession)
	if !ok {
		return nil
	}
	const detSize = 640
	// Aspect-preserving letterbox into 640x640 OpenCV BGR canvas (InsightFace/Immich).
	detTensor, scale, origW, origH := letterboxToCHW(img, detSize)
	outs, err := detSess.runMultiOutputFloat32(detTensor, []int64{1, 3, detSize, detSize})
	if err != nil {
		return nil
	}
	minScore := cfg.MinFaceScore
	if minScore <= 0 || minScore >= 1 {
		minScore = 0.65
	}
	boxes := decodeSCRFDLetterbox(outs, detSize, scale, origW, origH, minScore)
	if len(boxes) == 0 {
		return nil
	}

	recAny, releaseRec, err := p.pool.Acquire("face-rec:"+recPath, func() (any, error) {
		return newORTSession(recPath, cfg.PreferHardwareEP, cfg.ModelDir)
	})
	var recSess *ortSession
	if err == nil {
		defer releaseRec()
		recSess, _ = recAny.(*ortSession)
	}

	faces := make([]*pluginv1.DetectedFace, 0, len(boxes))
	for _, bx := range boxes {
		var emb []float32
		if recSess != nil {
			var crop []float32
			if bx.hasKPS {
				crop, _ = alignFaceToCHW(img, bx.kps, 112, 112)
			}
			if len(crop) == 0 {
				// Fallback to bbox crop if model omitted 5-point landmarks.
				crop = imageCropToCHW(img, bx.x1, bx.y1, bx.x2, bx.y2, 112, 112, true, 1.0,
					[3]float32{127.5, 127.5, 127.5}, [3]float32{127.5, 127.5, 127.5})
			}
			if rawEmb, _, rerr := recSess.runFloat32(crop, []int64{1, 3, 112, 112}); rerr == nil && len(rawEmb) > 0 {
				emb = l2Normalize(rawEmb)
			}
		}
		faces = append(faces, pluginv1.DetectedFace_builder{
			X1:        new(bx.x1),
			Y1:        new(bx.y1),
			X2:        new(bx.x2),
			Y2:        new(bx.y2),
			Score:     new(bx.score),
			Embedding: emb,
		}.Build())
	}
	return faces
}

// ============================================================================
// PP-OCRv5 DBNet Detection + CTC Recognition Pipeline
// ============================================================================

func loadOCRDict(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	// Index 0 is CTC blank; lines 1..N are characters, trailing space appended.
	dict := []string{""}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		dict = append(dict, sc.Text())
	}
	dict = append(dict, " ")
	return dict
}

// ctcDecodeGreedy performs greedy CTC decoding over logits of shape [1, T, C].
func ctcDecodeGreedy(logits []float32, steps, classes int, dict []string) (string, float32) {
	if steps <= 0 || classes <= 0 || len(logits) < steps*classes {
		return "", 0
	}
	var sb strings.Builder
	var confSum float64
	confCnt := 0
	prevIdx := 0
	for t := range steps {
		base := t * classes
		bestIdx := 0
		bestVal := logits[base]
		for c := 1; c < classes; c++ {
			if logits[base+c] > bestVal {
				bestVal = logits[base+c]
				bestIdx = c
			}
		}
		if bestIdx != 0 && bestIdx != prevIdx && bestIdx < len(dict) {
			sb.WriteString(dict[bestIdx])
			// Softmax/prob clamp for score reporting.
			p := bestVal
			if p < 0 || p > 1 {
				p = float32(1.0 / (1.0 + math.Exp(float64(-bestVal))))
			}
			confSum += float64(p)
			confCnt++
		}
		prevIdx = bestIdx
	}
	if confCnt == 0 {
		return "", 0
	}
	return strings.TrimSpace(sb.String()), float32(confSum / float64(confCnt))
}

// extractDBNetQuads finds connected components above thresh in a DBNet [1,1,H,W]
// probability map, fits rotated minimum-area bounding quads with DBNet unclip,
// maps them to original image pixel space, and sorts them in reading order.
func extractDBNetQuads(probMap []float32, mw, mh, origW, origH int, thresh float32) []ocrQuad {
	if len(probMap) < mw*mh || mw <= 0 || mh <= 0 || origW <= 0 || origH <= 0 {
		return nil
	}
	visited := make([]bool, mw*mh)
	var quads []ocrQuad
	type pt struct{ x, y int }
	queue := make([]pt, 0, 256)
	sx := float32(origW) / float32(mw)
	sy := float32(origH) / float32(mh)

	for y := range mh {
		for x := range mw {
			idx := y*mw + x
			if visited[idx] || probMap[idx] < thresh {
				continue
			}
			visited[idx] = true
			queue = queue[:0]
			queue = append(queue, pt{x, y})
			var boundary []pt2
			var sum float64
			cnt := 0
			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				sum += float64(probMap[cur.y*mw+cur.x])
				cnt++
				isBorder := false
				for _, d := range [4]pt{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
					nx, ny := cur.x+d.x, cur.y+d.y
					if nx < 0 || nx >= mw || ny < 0 || ny >= mh || probMap[ny*mw+nx] < thresh {
						isBorder = true
					} else {
						ni := ny*mw + nx
						if !visited[ni] {
							visited[ni] = true
							queue = append(queue, pt{nx, ny})
						}
					}
				}
				if isBorder {
					boundary = append(boundary, pt2{x: float64(cur.x), y: float64(cur.y)})
				}
			}
			if cnt < 12 || len(boundary) < 4 {
				continue
			}
			score := float32(sum / float64(cnt))
			if score < 0.5 {
				continue
			}
			corners, sside := minAreaRectUnclipped(boundary, 1.6)
			if sside < 5 {
				continue
			}
			for i := range 4 {
				corners[i][0] = max(float32(0), min(float32(origW-1), corners[i][0]*sx))
				corners[i][1] = max(float32(0), min(float32(origH-1), corners[i][1]*sy))
			}
			quads = append(quads, ocrQuad{pts: corners, score: score})
		}
	}
	return sortOCRReadingOrder(quads)
}

func (p *plugin) extractOCRLocal(cfg config, img image.Image) []*pluginv1.DetectedOcrBox {
	spec, ok := knownModels[cfg.OCRModel]
	if !ok || !modelFilesPresent(cfg.ModelDir, spec) {
		return nil
	}
	b := img.Bounds()
	origW, origH := b.Dx(), b.Dy()
	if origW < 32 || origH < 32 {
		return nil
	}
	detPath := modelLocalPath(cfg.ModelDir, spec.Name, "det.onnx")
	recPath := modelLocalPath(cfg.ModelDir, spec.Name, "rec.onnx")
	dictPath := modelLocalPath(cfg.ModelDir, spec.Name, "dict.txt")
	dict := loadOCRDict(dictPath)
	if len(dict) <= 1 {
		return nil
	}
	detAny, releaseDet, err := p.pool.Acquire("ocr-det:"+detPath, func() (any, error) {
		return newORTSession(detPath, cfg.PreferHardwareEP, cfg.ModelDir)
	})
	if err != nil {
		return nil
	}
	defer releaseDet()
	detSess, ok := detAny.(*ortSession)
	if !ok {
		return nil
	}
	// Aspect-preserving 32-aligned resize (Immich / PaddleOCR PP-OCRv5 DBNet):
	// OpenCV BGR planes normalized with ImageNet mean/std in BGR order
	// (RGB [123.675, 116.28, 103.53] / [58.395, 57.12, 57.375], P1-04 & P1-03).
	maxOCR := cfg.OCRMaxResolution
	if maxOCR < 320 || maxOCR > 4096 {
		maxOCR = 736
	}
	detW, detH := ocrResizeDims(origW, origH, maxOCR)
	detInput := imageCropToCHW(img, 0, 0, 1, 1, detW, detH, true, 1.0,
		[3]float32{103.53, 116.28, 123.675}, [3]float32{57.375, 57.12, 58.395})
	probMap, outShape, err := detSess.runFloat32(detInput, []int64{1, 3, int64(detH), int64(detW)})
	if err != nil || len(outShape) < 4 {
		return nil
	}
	mh, mw := int(outShape[2]), int(outShape[3])
	quads := extractDBNetQuads(probMap, mw, mh, origW, origH, 0.3)
	if len(quads) == 0 {
		return nil
	}

	recAny, releaseRec, err := p.pool.Acquire("ocr-rec:"+recPath, func() (any, error) {
		return newORTSession(recPath, cfg.PreferHardwareEP, cfg.ModelDir)
	})
	if err != nil {
		return nil
	}
	defer releaseRec()
	recSess, ok := recAny.(*ortSession)
	if !ok {
		return nil
	}

	var out []*pluginv1.DetectedOcrBox
	const recH = 48
	invW := float32(1.0) / float32(origW)
	invH := float32(1.0) / float32(origH)
	for _, q := range quads {
		crop, recW, ok := warpOCRQuadToCHW(img, q.pts, recH)
		if !ok || recW <= 0 {
			continue
		}
		logits, rShape, rerr := recSess.runFloat32(crop, []int64{1, 3, recH, int64(recW)})
		if rerr != nil || len(rShape) < 3 {
			continue
		}
		text, score := ctcDecodeGreedy(logits, int(rShape[1]), int(rShape[2]), dict)
		if text == "" || score < 0.5 {
			continue
		}
		out = append(out, pluginv1.DetectedOcrBox_builder{
			X1: new(q.pts[0][0] * invW), Y1: new(q.pts[0][1] * invH),
			X2: new(q.pts[1][0] * invW), Y2: new(q.pts[1][1] * invH),
			X3: new(q.pts[2][0] * invW), Y3: new(q.pts[2][1] * invH),
			X4: new(q.pts[3][0] * invW), Y4: new(q.pts[3][1] * invH),
			Text:      new(text),
			BoxScore:  new(q.score),
			TextScore: new(score),
		}.Build())
	}
	return out
}

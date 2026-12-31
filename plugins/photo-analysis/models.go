package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// modelSpec describes an ONNX vision model artifact that photo-analysis can
// load locally or download on demand into model_dir.
type modelSpec struct {
	Name        string
	Capability  string // "faces", "semantic", "ocr"
	RepoID      string
	Files       []modelFile
	ApproxBytes int64
}

type modelFile struct {
	RemotePath string
	LocalName  string
	SHA256     string // optional verification pin when set
}

// knownModels lists the supported on-demand ONNX models documented in
// docs/photos.md §10.
var knownModels = map[string]modelSpec{
	"buffalo_l": {
		Name:        "buffalo_l",
		Capability:  "faces",
		RepoID:      "immich-app/buffalo_l",
		ApproxBytes: 280 << 20,
		Files: []modelFile{
			{RemotePath: "detection/model.onnx", LocalName: "det_10g.onnx"},
			{RemotePath: "recognition/model.onnx", LocalName: "w600k_r50.onnx"},
		},
	},
	"buffalo_s": {
		Name:        "buffalo_s",
		Capability:  "faces",
		RepoID:      "immich-app/buffalo_s",
		ApproxBytes: 155 << 20,
		Files: []modelFile{
			{RemotePath: "detection/model.onnx", LocalName: "det_500m.onnx"},
			{RemotePath: "recognition/model.onnx", LocalName: "w600k_mbf.onnx"},
		},
	},
	"antelopev2": {
		Name:        "antelopev2",
		Capability:  "faces",
		RepoID:      "immich-app/antelopev2",
		ApproxBytes: 360 << 20,
		Files: []modelFile{
			{RemotePath: "detection/model.onnx", LocalName: "scrfd_10g_bnkps.onnx"},
			{RemotePath: "recognition/model.onnx", LocalName: "glintr100.onnx"},
		},
	},
	"ViT-B-16-SigLIP2-256": {
		Name:        "ViT-B-16-SigLIP2-256",
		Capability:  "semantic",
		RepoID:      "immich-app/ViT-B-16-SigLIP2-256",
		ApproxBytes: 420 << 20,
		Files: []modelFile{
			{RemotePath: "visual/model.onnx", LocalName: "visual.onnx"},
			{RemotePath: "textual/model.onnx", LocalName: "textual.onnx"},
			{RemotePath: "textual/tokenizer.json", LocalName: "tokenizer.json"},
		},
	},
	"ViT-SO400M-16-SigLIP2-384": {
		Name:        "ViT-SO400M-16-SigLIP2-384",
		Capability:  "semantic",
		RepoID:      "immich-app/ViT-SO400M-16-SigLIP2-384",
		ApproxBytes: 1200 << 20,
		Files: []modelFile{
			{RemotePath: "visual/model.onnx", LocalName: "visual.onnx"},
			{RemotePath: "textual/model.onnx", LocalName: "textual.onnx"},
			{RemotePath: "textual/tokenizer.json", LocalName: "tokenizer.json"},
		},
	},
	"XLM-Roberta-Large-Vit-B-16Plus": {
		Name:        "XLM-Roberta-Large-Vit-B-16Plus",
		Capability:  "semantic",
		RepoID:      "immich-app/XLM-Roberta-Large-Vit-B-16Plus",
		ApproxBytes: 1450 << 20,
		Files: []modelFile{
			{RemotePath: "visual/model.onnx", LocalName: "visual.onnx"},
			{RemotePath: "textual/model.onnx", LocalName: "textual.onnx"},
			{RemotePath: "textual/tokenizer.json", LocalName: "tokenizer.json"},
		},
	},
	"nllb-clip-base-siglip": {
		Name:        "nllb-clip-base-siglip",
		Capability:  "semantic",
		RepoID:      "immich-app/nllb-clip-base-siglip__mrl",
		ApproxBytes: 620 << 20,
		Files: []modelFile{
			{RemotePath: "visual/model.onnx", LocalName: "visual.onnx"},
			{RemotePath: "textual/model.onnx", LocalName: "textual.onnx"},
			{RemotePath: "textual/tokenizer.json", LocalName: "tokenizer.json"},
		},
	},
	"PP-OCRv5_mobile": {
		Name:        "PP-OCRv5_mobile",
		Capability:  "ocr",
		RepoID:      "immich-app/PP-OCRv5_mobile",
		ApproxBytes: 22 << 20,
		Files: []modelFile{
			{RemotePath: "detection/model.onnx", LocalName: "det.onnx"},
			{RemotePath: "recognition/model.onnx", LocalName: "rec.onnx"},
			{RemotePath: "recognition/dict.txt", LocalName: "dict.txt"},
		},
	},
	"PP-OCRv5_server": {
		Name:        "PP-OCRv5_server",
		Capability:  "ocr",
		RepoID:      "immich-app/PP-OCRv5_server",
		ApproxBytes: 170 << 20,
		Files: []modelFile{
			{RemotePath: "detection/model.onnx", LocalName: "det.onnx"},
			{RemotePath: "recognition/model.onnx", LocalName: "rec.onnx"},
			{RemotePath: "recognition/dict.txt", LocalName: "dict.txt"},
		},
	},
}

// modelDownloadURL builds the HuggingFace or configured mirror URL for a model file.
func modelDownloadURL(mirror, repoID, remotePath string) string {
	base := strings.TrimRight(strings.TrimSpace(mirror), "/")
	if base == "" {
		base = "https://huggingface.co"
	}
	return fmt.Sprintf("%s/%s/resolve/main/%s", base, strings.Trim(repoID, "/"), strings.TrimLeft(remotePath, "/"))
}

// modelLocalPath returns the local filesystem path for one model artifact.
func modelLocalPath(modelDir, modelName, localName string) string {
	return filepath.Join(modelDir, modelName, localName)
}

// modelFilesPresent reports whether every required file for spec exists on disk.
func modelFilesPresent(modelDir string, spec modelSpec) bool {
	if modelDir == "" {
		return false
	}
	for _, f := range spec.Files {
		fi, err := os.Stat(modelLocalPath(modelDir, spec.Name, f.LocalName))
		if err != nil || fi.Size() <= 0 {
			return false
		}
	}
	return true
}

// downloadModel downloads missing files for spec atomically into modelDir.
func downloadModel(ctx context.Context, client *http.Client, modelDir, mirror string, spec modelSpec) error {
	if modelDir == "" {
		return fmt.Errorf("model_dir is empty")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	dir := filepath.Join(modelDir, spec.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range spec.Files {
		dst := filepath.Join(dir, f.LocalName)
		if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 {
			continue
		}
		u := modelDownloadURL(mirror, spec.RepoID, f.RemotePath)
		if err := downloadFileAtomic(ctx, client, u, dst, f.SHA256); err != nil {
			return fmt.Errorf("download %s/%s: %w", spec.Name, f.LocalName, err)
		}
	}
	return nil
}

func downloadFileAtomic(ctx context.Context, client *http.Client, url, dst, wantSHA string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http status %d", resp.StatusCode)
	}
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, h), resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if wantSHA != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, wantSHA) {
			_ = os.Remove(tmp)
			return fmt.Errorf("sha256 mismatch: got %s, want %s", got, wantSHA)
		}
	}
	return os.Rename(tmp, dst)
}

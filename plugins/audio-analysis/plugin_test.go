package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAudioAnalysisEmbeddingsSimilarity(t *testing.T) {
	p := newPlugin()
	h := p.httpHandler()

	post := func(id string, vec []float32) {
		body, _ := json.Marshal(map[string]any{"item_id": id, "embedding": vec})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/embeddings", bytes.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /embeddings %s status=%d", id, rec.Code)
		}
	}
	post("t1", []float32{1, 0, 0})
	post("t2", []float32{0.95, 0.1, 0})
	post("t3", []float32{0, 1, 0})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/similar?item_id=t1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /similar status=%d", rec.Code)
	}
	var resp struct {
		Matches []struct {
			ItemID     string  `json:"item_id"`
			Similarity float64 `json:"similarity"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Matches) != 2 || resp.Matches[0].ItemID != "t2" || resp.Matches[0].Similarity < 0.9 {
		t.Fatalf("unexpected matches = %+v", resp.Matches)
	}
}

func TestAudioAnalysisHostSyncRetryFlag(t *testing.T) {
	p := newPlugin()
	p.embeddings["unsynced"] = storedEmbedding{
		Model:      p.engineName,
		Vector:     []float32{0.5, 0.5},
		HostSynced: false,
	}
	p.embeddings["synced"] = storedEmbedding{
		Model:      p.engineName,
		Vector:     []float32{0.5, 0.5},
		HostSynced: true,
	}
	if !p.needsRecompute("unsynced") {
		t.Fatalf("needsRecompute(unsynced) = false, want true so failed host sync retries")
	}
	if _, ok := p.pendingHostSync("unsynced"); !ok {
		t.Fatalf("pendingHostSync(unsynced) = false, want true")
	}
	if p.needsRecompute("synced") {
		t.Fatalf("needsRecompute(synced) = true, want false")
	}
}

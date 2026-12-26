package apidocs

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mavioai/mavio/libs/proto/openapi"
)

//go:embed index.html
var index []byte

//go:embed scalar.js.gz
var scalarGzip []byte

// Handler serves GET /api/spec.json (the OpenAPI 3.1 document of version
// with public procedures marked as taking no token), GET /api/scalar.js
// (the embedded Scalar UI bundle for offline LAN use), and GET /api (the
// interactive API reference).
func Handler(version string, public []string) (http.Handler, error) {
	spec, err := Spec(version, public)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/spec.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(spec)
	})
	mux.HandleFunc("GET /api/scalar.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Vary", "Accept-Encoding")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(scalarGzip)
			return
		}
		gr, err := gzip.NewReader(bytes.NewReader(scalarGzip))
		if err != nil {
			http.Error(w, "scalar bundle unavailable", http.StatusInternalServerError)
			return
		}
		defer gr.Close()
		_, _ = io.Copy(w, gr)
	})
	reference := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	}
	mux.HandleFunc("GET /api", reference)
	mux.HandleFunc("GET /api/{$}", reference)
	return mux, nil
}

// Spec returns the OpenAPI document of version, with public procedures
// marked as taking no token and any empty path items removed.
func Spec(version string, public []string) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(openapi.Spec, &doc); err != nil {
		return nil, fmt.Errorf("openapi document: %w", err)
	}
	if info, ok := doc["info"].(map[string]any); ok {
		info["version"] = version
	}
	paths, _ := doc["paths"].(map[string]any)
	opsByID := map[string]map[string]any{}
	for path, item := range paths {
		ops, ok := item.(map[string]any)
		if !ok || len(ops) == 0 {
			delete(paths, path)
			continue
		}
		for method, v := range ops {
			if op, ok := v.(map[string]any); ok && method == strings.ToLower(method) {
				if id, _ := op["operationId"].(string); id != "" {
					opsByID[id] = op
				}
			}
		}
	}
	for _, procedure := range public {
		opID := strings.ReplaceAll(strings.TrimPrefix(procedure, "/"), "/", ".")
		op, ok := opsByID[opID]
		if !ok {
			return nil, fmt.Errorf("openapi document: no public procedure %s", procedure)
		}
		op["security"] = []any{}
	}
	return json.Marshal(doc)
}

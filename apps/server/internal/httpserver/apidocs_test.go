package httpserver_test

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/grpcreflect/v2"
)

func TestAPIDocs(t *testing.T) {
	url := newServer(t)
	get := func(path string) (string, string) {
		t.Helper()
		resp, err := http.Get(url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d, want = 200", path, resp.StatusCode)
		}
		return resp.Header.Get("Content-Type"), string(body)
	}

	// The reference needs no token and loads embedded Scalar locally.
	for _, path := range []string{"/api", "/api/"} {
		typ, body := get(path)
		if !strings.HasPrefix(typ, "text/html") || !strings.Contains(body, "/api/spec.json") || !strings.Contains(body, "/api/scalar.js") {
			t.Errorf("GET %s = %s %.120q, want = reference loading /api/scalar.js and /api/spec.json", path, typ, body)
		}
		if strings.Contains(body, "cdn.jsdelivr.net") {
			t.Errorf("GET %s still references external CDN", path)
		}
	}

	// Embedded Scalar JS serves both gzipped and uncompressed.
	for _, acceptGzip := range []bool{true, false} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+"/api/scalar.js", nil)
		if err != nil {
			t.Fatal(err)
		}
		tr := &http.Transport{DisableCompression: true}
		if acceptGzip {
			req.Header.Set("Accept-Encoding", "gzip")
		}
		resp, err := (&http.Client{Transport: tr}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body []byte
		if acceptGzip {
			if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
				t.Errorf("scalar.js gzip Content-Encoding = %q, want = gzip", got)
			}
			gr, err := gzip.NewReader(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			body, err = io.ReadAll(gr)
			_ = gr.Close()
			if err != nil {
				t.Fatal(err)
			}
		} else {
			if got := resp.Header.Get("Content-Encoding"); got != "" {
				t.Errorf("scalar.js plain Content-Encoding = %q, want = empty", got)
			}
			body, err = io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "javascript") || len(body) < 100_000 {
			t.Errorf("GET /api/scalar.js (gzip=%v) = %d %s len=%d", acceptGzip, resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
		}
	}

	typ, body := get("/api/spec.json")
	if typ != "application/json" {
		t.Errorf("spec content type = %q", typ)
	}
	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct{ Version string }
		Paths   map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Security    *[]any
		}
	}
	if err := json.Unmarshal([]byte(body), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.OpenAPI != "3.1.0" {
		t.Errorf("openapi = %q, want = 3.1.0", spec.OpenAPI)
	}
	if spec.Info.Version != "v-test" {
		t.Errorf("version = %q, want = v-test", spec.Info.Version)
	}
	for _, tc := range []struct {
		method string
		path   string
		public bool
	}{
		{"post", "/v1/auth/login", true},
		{"get", "/v1/system/health", true},
		{"get", "/v1/items/{id}", false},
		{"post", "/v1/system/backups", false},
		{"get", "/v1/music/flows", false},
	} {
		op, ok := spec.Paths[tc.path][tc.method]
		if !ok {
			t.Errorf("%s %s missing", strings.ToUpper(tc.method), tc.path)
			continue
		}
		if public := op.Security != nil && len(*op.Security) == 0; public != tc.public {
			t.Errorf("%s %s public = %v, want = %v", strings.ToUpper(tc.method), tc.path, public, tc.public)
		}
	}
	for path, item := range spec.Paths {
		if len(item) == 0 {
			t.Errorf("%s has no operations", path)
		}
		if strings.HasPrefix(path, "/mavio.") {
			t.Errorf("%s is a Connect RPC path; OpenAPI should describe REST routes only", path)
		}
	}
	if _, ok := spec.Paths["/media/{playback}/{file}"]; !ok {
		t.Error("media route missing")
	}
}

func TestReflection(t *testing.T) {
	h, _ := newHandler(t, nil)
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	// Reflection needs no token, and lists every service the server
	// serves: those of the OpenAPI document and EventService, whose only
	// method streams.
	stream := grpcreflect.NewClient(rpcClient(srv.Client(), srv.URL)).NewStream(t.Context())
	t.Cleanup(func() { _ = stream.Close() })
	names, err := stream.ListServices()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(names))
	for _, n := range names {
		if !strings.HasPrefix(string(n), "grpc.reflection.") {
			got = append(got, string(n))
		}
	}
	slices.Sort(got)

	resp, err := srv.Client().Get(srv.URL + "/api/spec.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	want := []string{"mavio.session.v1.EventService"}
	for _, item := range spec.Paths {
		for _, op := range item {
			if strings.HasPrefix(op.OperationID, "mavio.") {
				if idx := strings.LastIndex(op.OperationID, "."); idx > 0 {
					service := op.OperationID[:idx]
					if !slices.Contains(want, service) {
						want = append(want, service)
					}
				}
			}
		}
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("reflected services = %v, want = %v", got, want)
	}
}

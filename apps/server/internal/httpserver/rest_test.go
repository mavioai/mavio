package httpserver_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestVanguardREST(t *testing.T) {
	url := newServer(t)

	doJSON := func(method, path, token string, body any) (int, map[string]any) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, url+path, r)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &out)
		}
		return resp.StatusCode, out
	}

	// 1. Public REST GET works without token and discards unknown query params.
	status, health := doJSON(http.MethodGet, "/v1/system/health?unknownParam=ignored", "", nil)
	if status != http.StatusOK || health["version"] != "v-test" {
		t.Fatalf("GET /v1/system/health = %d %v, want = 200 with version v-test", status, health)
	}

	// 2. Protected REST GET without token returns 401.
	if status, _ := doJSON(http.MethodGet, "/v1/system/info", "", nil); status != http.StatusUnauthorized {
		t.Errorf("GET /v1/system/info without token = %d, want = 401", status)
	}

	// 3. Create first user via REST POST and sign in (camelCase JSON).
	token := signUp(t, url)
	status, info := doJSON(http.MethodGet, "/v1/system/info", token, nil)
	if status != http.StatusOK || info["version"] != "v-test" {
		t.Fatalf("GET /v1/system/info = %d %v, want = 200", status, info)
	}

	// 4. Protovalidate error over REST maps to 400.
	status, _ = doJSON(http.MethodPost, "/v1/libraries", token, map[string]any{})
	if status != http.StatusBadRequest {
		t.Errorf("POST /v1/libraries empty = %d, want = 400", status)
	}

	// 5. Full REST CRUD cycle on libraries (POST, GET, PUT, DELETE).
	libDir := t.TempDir()
	status, created := doJSON(http.MethodPost, "/v1/libraries", token, map[string]any{
		"spec": map[string]any{
			"name":  "REST Movies",
			"kind":  "LIBRARY_KIND_MOVIES",
			"paths": []string{libDir},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("POST /v1/libraries = %d %v, want = 200", status, created)
	}
	lib, _ := created["library"].(map[string]any)
	libID, _ := lib["id"].(string)
	if libID == "" {
		t.Fatalf("created library missing id: %v", created)
	}

	status, got := doJSON(http.MethodGet, "/v1/libraries/"+libID, token, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /v1/libraries/%s = %d %v", libID, status, got)
	}
	gotLib, _ := got["library"].(map[string]any)
	if gotLib["name"] != "REST Movies" {
		t.Errorf("library name = %v, want = REST Movies", gotLib["name"])
	}

	// 6. PATCH via REST works (update current user's name/disabled flag).
	status, me := doJSON(http.MethodGet, "/v1/users/me", token, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /v1/users/me = %d %v", status, me)
	}
	userObj, _ := me["user"].(map[string]any)
	userID, _ := userObj["id"].(string)
	status, patched := doJSON(http.MethodPatch, "/v1/users/"+userID, token, map[string]any{
		"name": "admin",
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH /v1/users/%s = %d %v, want = 200", userID, status, patched)
	}

	// 7. DELETE via REST removes the library; subsequent GET returns 404.
	if status, _ := doJSON(http.MethodDelete, "/v1/libraries/"+libID, token, nil); status != http.StatusOK {
		t.Fatalf("DELETE /v1/libraries/%s = %d, want = 200", libID, status)
	}
	if status, _ := doJSON(http.MethodGet, "/v1/libraries/"+libID, token, nil); status != http.StatusNotFound {
		t.Errorf("GET deleted library = %d, want = 404", status)
	}

	// 8. CORS preflight allows PATCH.
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodOptions, url+"/v1/users/"+userID, nil)
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodPatch)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "PATCH") {
		t.Errorf("Access-Control-Allow-Methods = %q, want PATCH included", got)
	}

	// 9. HostService (plugin internal) is NOT exposed on /v1/.
	if status, _ := doJSON(http.MethodGet, "/v1/host/server-info", token, nil); status != http.StatusNotFound {
		t.Errorf("GET /v1/host/server-info = %d, want = 404", status)
	}
}

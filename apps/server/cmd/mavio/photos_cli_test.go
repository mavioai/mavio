package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUploadOnePhotoFailClosed(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		withXMP    bool
		handler    http.HandlerFunc
		wantErr    bool
		wantItemID string
	}{
		{
			name: "truncated non-JSON 200 fails closed",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("<html>502 proxy truncated</html>"))
			},
			wantErr: true,
		},
		{
			name: "200 JSON missing itemId fails closed",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"status":"created"}`))
			},
			wantErr: true,
		},
		{
			name:    "sidecar upload missing uploadId fails closed",
			withXMP: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"status":"created","itemId":"abc"}`))
			},
			wantErr: true,
		},
		{
			name:    "sidecar finalize malformed JSON fails closed",
			withXMP: true,
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"status":"uploading","uploadId":"u1","offset":4}`))
				case http.MethodPut:
					w.WriteHeader(http.StatusNoContent)
				case http.MethodPatch:
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("not-json"))
				}
			},
			wantErr: true,
		},
		{
			name: "valid JSON returns itemId",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"status":"created","itemId":"item-123"}`))
			},
			wantErr:    false,
			wantItemID: "item-123",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			fpath := filepath.Join(dir, "img.jpg")
			if err := os.WriteFile(fpath, []byte("jpeg"), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.withXMP {
				if err := os.WriteFile(fpath+".xmp", []byte("<x:xmpmeta/>"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()

			_, itemID, _, err := uploadOnePhoto(context.Background(), srv.Client(), srv.URL, "tok", "", fpath, true)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("uploadOnePhoto() err = nil, want non-nil error")
				}
				return
			}
			if err != nil {
				t.Fatalf("uploadOnePhoto() unexpected err = %v", err)
			}
			if itemID != tc.wantItemID {
				t.Fatalf("uploadOnePhoto() itemID = %q, want %q", itemID, tc.wantItemID)
			}
		})
	}
}

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSubsonicPingAndExtensions(t *testing.T) {
	p := newPlugin()
	h := p.httpHandler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ping status = %d", rec.Code)
	}
	var resp struct {
		Subsonic struct {
			Status       string `json:"status"`
			OpenSubsonic bool   `json:"openSubsonic"`
			Type         string `json:"type"`
		} `json:"subsonic-response"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Subsonic.Status != "ok" || !resp.Subsonic.OpenSubsonic || resp.Subsonic.Type != "mavio" {
		t.Fatalf("unexpected ping response: %+v", resp)
	}

	recExt := httptest.NewRecorder()
	h.ServeHTTP(recExt, httptest.NewRequest(http.MethodGet, "/rest/getOpenSubsonicExtensions?f=json", nil))
	if recExt.Code != http.StatusOK {
		t.Fatalf("extensions status = %d", recExt.Code)
	}
}

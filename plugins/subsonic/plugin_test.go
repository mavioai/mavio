package main

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubsonicAuthXMLAndJSONP(t *testing.T) {
	p := newPlugin()
	p.cfg = config{DefaultUser: "alice", SubsonicPassword: "s3cret-password"}
	h := p.httpHandler()

	// 1. Unauthenticated request must be rejected with Subsonic error code 40 / 10.
	unauth := httptest.NewRecorder()
	h.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json", nil))
	if !strings.Contains(unauth.Body.String(), `"status":"failed"`) {
		t.Fatalf("expected failed auth status, got %s", unauth.Body.String())
	}

	// 2. Salt + MD5 token auth succeeds for JSON.
	salt := "xyz123"
	sum := md5.Sum([]byte("s3cret-password" + salt))
	tok := hex.EncodeToString(sum[:])
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json&u=alice&t="+tok+"&s="+salt, nil))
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

	// 3. Default XML response must serialize full body (never drop payload).
	recXML := httptest.NewRecorder()
	h.ServeHTTP(recXML, httptest.NewRequest(http.MethodGet, "/rest/getOpenSubsonicExtensions?u=alice&t="+tok+"&s="+salt, nil))
	if recXML.Code != http.StatusOK {
		t.Fatalf("extensions XML status = %d", recXML.Code)
	}
	xmlBody := recXML.Body.String()
	if !strings.Contains(xmlBody, `openSubsonicExtensions`) || !strings.Contains(xmlBody, `name="songLyrics"`) {
		t.Fatalf("expected serialized XML body, got %s", xmlBody)
	}

	// 4. Malicious JSONP callback must be rejected (prevents reflected XSS).
	recXSS := httptest.NewRecorder()
	h.ServeHTTP(recXSS, httptest.NewRequest(http.MethodGet, "/rest/ping?f=jsonp&u=alice&t="+tok+"&s="+salt+"&callback=alert(1)//", nil))
	if recXSS.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid jsonp callback, got %d", recXSS.Code)
	}

	// 5. Valid JSONP callback succeeds with application/javascript.
	recJSONP := httptest.NewRecorder()
	h.ServeHTTP(recJSONP, httptest.NewRequest(http.MethodGet, "/rest/ping?f=jsonp&u=alice&t="+tok+"&s="+salt+"&callback=cb_123", nil))
	if recJSONP.Code != http.StatusOK || !strings.HasPrefix(recJSONP.Body.String(), "cb_123(") {
		t.Fatalf("unexpected valid jsonp response: status=%d body=%s", recJSONP.Code, recJSONP.Body.String())
	}
}

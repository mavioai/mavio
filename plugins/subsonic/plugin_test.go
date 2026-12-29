package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	playbackv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1/playbackv1connect"
)

type stubPlaybackClient struct {
	playbackv1connect.PlaybackServiceClient
	streamURL    string
	gotUser      string
	gotItemID    string
	stoppedID    string
	gotMaxBitrat int64
}

func (s *stubPlaybackClient) StartPlayback(ctx context.Context, req *playbackv1.StartPlaybackRequest) (*playbackv1.StartPlaybackResponse, error) {
	if ci, ok := connect.CallInfoForClientContext(ctx); ok {
		s.gotUser = ci.RequestHeader().Get(mavioUserHeader)
	}
	s.gotItemID = req.GetItemId()
	s.gotMaxBitrat = req.GetMaxBitrate()
	return playbackv1.StartPlaybackResponse_builder{
		PlaybackId: proto.String("pb-session-1"),
		Url:        proto.String(s.streamURL),
	}.Build(), nil
}

func (s *stubPlaybackClient) StopPlayback(_ context.Context, req *playbackv1.StopPlaybackRequest) (*playbackv1.StopPlaybackResponse, error) {
	s.stoppedID = req.GetPlaybackId()
	return &playbackv1.StopPlaybackResponse{}, nil
}

func TestSubsonicAuthXMLJSONPAndRealPlaybackStream(t *testing.T) {
	// Fake host serving the REAL Mavio playback route /media/{playback}/{file}
	// (never /media/direct/{id}!).
	var gotMediaUser string
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/media/pb-session-1/track.flac" {
			http.NotFound(w, r)
			return
		}
		gotMediaUser = r.Header.Get(mavioUserHeader)
		w.Header().Set("Content-Type", "audio/flac")
		_, _ = w.Write([]byte("FLAC_STREAM_BYTES"))
	}))
	defer host.Close()

	pb := &stubPlaybackClient{streamURL: "/media/pb-session-1/track.flac"}
	p := newPlugin()
	p.cfg = config{DefaultUser: "alice", SubsonicPassword: "s3cret-password"}
	p.hostHTTP = host.Client()
	p.hostBase = host.URL
	p.playback = pb
	h := p.httpHandler()

	// 1. Unauthenticated request must be rejected.
	unauth := httptest.NewRecorder()
	h.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json", nil))
	if !strings.Contains(unauth.Body.String(), `"status":"failed"`) {
		t.Fatalf("expected failed auth status, got %s", unauth.Body.String())
	}

	// 2. Salt + MD5 token auth succeeds for JSON.
	salt := "xyz123"
	sum := md5.Sum([]byte("s3cret-password" + salt))
	tok := hex.EncodeToString(sum[:])
	authQ := "u=alice&t=" + tok + "&s=" + salt

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json&"+authQ, nil))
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

	// 3. Default XML response must serialize full body & omit unimplemented transcodeOffset.
	recXML := httptest.NewRecorder()
	h.ServeHTTP(recXML, httptest.NewRequest(http.MethodGet, "/rest/getOpenSubsonicExtensions?"+authQ, nil))
	xmlBody := recXML.Body.String()
	if !strings.Contains(xmlBody, `name="songLyrics"`) || strings.Contains(xmlBody, `transcodeOffset`) {
		t.Fatalf("unexpected XML extensions body: %s", xmlBody)
	}

	// 4. Malicious JSONP callback must be rejected.
	recXSS := httptest.NewRecorder()
	h.ServeHTTP(recXSS, httptest.NewRequest(http.MethodGet, "/rest/ping?f=jsonp&"+authQ+"&callback=alert(1)//", nil))
	if recXSS.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid jsonp callback, got %d", recXSS.Code)
	}

	// 5. Real stream endpoint must start a PlaybackService session with Mavio-User,
	// proxy /media/{playback}/{file}, and stop the session afterward.
	recStream := httptest.NewRecorder()
	h.ServeHTTP(recStream, httptest.NewRequest(http.MethodGet, "/rest/stream?id=track-42&maxBitRate=320&"+authQ, nil))
	if recStream.Code != http.StatusOK || recStream.Body.String() != "FLAC_STREAM_BYTES" {
		t.Fatalf("stream status=%d body=%q", recStream.Code, recStream.Body.String())
	}
	if pb.gotUser != "alice" || gotMediaUser != "alice" {
		t.Fatalf("Mavio-User propagation failed: rpc=%q media=%q", pb.gotUser, gotMediaUser)
	}
	if pb.gotItemID != "track-42" || pb.gotMaxBitrat != 320_000 {
		t.Fatalf("StartPlayback args: item=%q bitrate=%d", pb.gotItemID, pb.gotMaxBitrat)
	}
	if pb.stoppedID != "pb-session-1" {
		t.Fatalf("expected StopPlayback(pb-session-1), got %q", pb.stoppedID)
	}
}

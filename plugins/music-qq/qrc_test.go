package main

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func encryptQRCForTest(t *testing.T, plain string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write([]byte(plain)); err != nil {
		t.Fatalf("zlib write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zlib close: %v", err)
	}
	data := buf.Bytes()
	if rem := len(data) % 8; rem != 0 {
		data = append(data, make([]byte, 8-rem)...)
	}
	sched := qrcTripleDESKeySetup(qrc3DESKey, false)
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += 8 {
		var blk [8]byte
		copy(blk[:], data[i:i+8])
		enc := qrcTripleDESBlock(blk, &sched)
		copy(out[i:i+8], enc[:])
	}
	return strings.ToUpper(hex.EncodeToString(out))
}

func TestDecryptQRCRoundTrip(t *testing.T) {
	want := `<?xml version="1.0" encoding="utf-8"?>
<QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[ti:晴天]
[1000,2000]故事(1000,1000)的小黄花(2000,1000)"/></LyricInfo></QrcInfos>`
	enc := encryptQRCForTest(t, want)
	got, err := decryptQRC(enc)
	if err != nil {
		t.Fatalf("decryptQRC err = %v", err)
	}
	if got != want {
		t.Fatalf("got = %q, want = %q", got, want)
	}
}

func TestDownloadLyricsQRC(t *testing.T) {
	qrcXML := `<?xml version="1.0" encoding="utf-8"?><QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[1000,2000]故事(1000,1000)的小黄花(2000,1000)"/></LyricInfo></QrcInfos>`
	transLRC := "[00:01.00]The little yellow flower"
	encQRC := encryptQRCForTest(t, qrcXML)
	encTrans := encryptQRCForTest(t, transLRC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/musicu.fcg" {
			_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"lyric":"` + encQRC + `","trans":"` + encTrans + `"}}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.LyricBase = srv.URL

	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("0039MnYb0qxYhV")}.Build())
	if err != nil {
		t.Fatalf("DownloadLyrics err = %v", err)
	}
	if got, want := dl.GetFormat(), "qrc"; got != want {
		t.Fatalf("format = %q, want %q", got, want)
	}
	if !dl.GetSynced() {
		t.Fatal("synced = false, want true")
	}
	if !strings.Contains(dl.GetContent(), "故事(1000,1000)") {
		t.Fatalf("content = %q, want QRC content", dl.GetContent())
	}
	if got, want := dl.GetTranslation(), transLRC; got != want {
		t.Fatalf("translation = %q, want %q", got, want)
	}
}

func TestDecryptQRCSampleFile(t *testing.T) {
	path := os.Getenv("MAVIO_QRC_SAMPLE")
	if path == "" {
		t.Skip("MAVIO_QRC_SAMPLE not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	var payload struct {
		Req0 struct {
			Data struct {
				Lyric string `json:"lyric"`
				Trans string `json:"trans"`
				Roma  string `json:"roma"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	plain, err := decryptQRC(payload.Req0.Data.Lyric)
	if err != nil {
		t.Fatalf("decryptQRC failed: %v", err)
	}
	preview := plain
	if len(preview) > 500 {
		preview = preview[:500]
	}
	t.Logf("decrypted QRC (%d bytes):\n%s", len(plain), preview)
}

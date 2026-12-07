package amule

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mavioai/mavio/plugins/download-clients/internal/client"
)

const (
	testPassword = "secret"
	testSalt     = 0x0ABCDEF012345678
	hashA        = "0123456789ABCDEF0123456789ABCDEF"
	hashB        = "FEDCBA9876543210FEDCBA9876543210"
)

// fakeAMule answers EC requests as aMule does after signing in with
// testPassword; requests are the opcodes it was sent.
type fakeAMule struct {
	handle   func(p packet) packet
	requests []byte
}

func (f *fakeAMule) serve(nc net.Conn) {
	defer nc.Close()
	for {
		p, err := readPacket(nc)
		if err != nil {
			return
		}
		f.requests = append(f.requests, p.op)
		var resp packet
		switch p.op {
		case opAuthReq:
			resp = packet{op: opAuthSalt, tags: []tag{intTag(tagPasswdSalt, testSalt)}}
		case opAuthPasswd:
			h, _ := p.tag(tagPasswdHash)
			if !bytes.Equal(h.data, passwordHash(testPassword, testSalt)) {
				resp = packet{op: opAuthFail, tags: []tag{stringTag(tagString, "Authentication failed.")}}
			} else {
				resp = packet{op: opAuthOK, tags: []tag{stringTag(tagServerVersion, "3.2.0")}}
			}
		default:
			resp = f.handle(p)
		}
		if _, err := nc.Write(resp.marshal()); err != nil {
			return
		}
	}
}

func newTestClient(t *testing.T, f *fakeAMule, settings map[string]any) *aMule {
	t.Helper()
	raw, _ := json.Marshal(settings)
	c, err := Definitions()[0].New(raw, client.Env{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	a := c.(*aMule)
	a.dial = func(context.Context, string, string) (net.Conn, error) {
		local, remote := net.Pipe()
		go f.serve(remote)
		return local, nil
	}
	return a
}

func TestPacketRoundTrip(t *testing.T) {
	p := packet{op: opSearchStart, tags: []tag{
		intTag(tagSearchType, 2, stringTag(tagSearchName, "电影"), intTag(tagSearchMinSize, 5<<30)),
		stringTag(tagString, "x"),
	}}
	got, err := readPacket(bytes.NewReader(p.marshal()))
	if err != nil {
		t.Fatal(err)
	}
	st, _ := got.tag(tagSearchType)
	name, _ := st.child(tagSearchName)
	size, _ := st.child(tagSearchMinSize)
	if got.op != opSearchStart || len(got.tags) != 2 || st.uint() != 2 || name.string() != "电影" || size.uint() != 5<<30 || got.message() != "x" {
		t.Errorf("readPacket(marshal()) = %+v, want = %+v", got, p)
	}
}

func TestPasswordHash(t *testing.T) {
	// The salt in hex has no leading zeros, and both MD5s are in lower
	// case: md5("e10adc3949ba59abbe56e057f20f883e" + md5("ABC")).
	got := passwordHash("123456", 0xABC)
	want, _ := hex.DecodeString("4e59ce3fed5c1090a56d3b22540f8036")
	if !bytes.Equal(got, want) {
		t.Errorf("passwordHash() = %x, want = %x", got, want)
	}
}

func TestAuthFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestClient(t, &fakeAMule{}, map[string]any{"password": "wrong"})
		var auth *client.AuthError
		if err := a.Test(t.Context()); !errors.As(err, &auth) {
			t.Errorf("Test() = %v, want = an AuthError", err)
		}
	})
}

func TestAdd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var added string
		f := &fakeAMule{handle: func(p packet) packet {
			added = p.message()
			return packet{op: opNoop}
		}}
		a := newTestClient(t, f, map[string]any{"password": testPassword})
		link := "ed2k://|file|Movie.mkv|1000|" + "0123456789abcdef0123456789abcdef|/"
		id, err := a.Add(t.Context(), &client.Release{Title: "Movie", Ed2kURL: link})
		if err != nil {
			t.Fatal(err)
		}
		if id != hashA || added != link {
			t.Errorf("Add() = %q adding %q, want = %q adding %q", id, added, hashA, link)
		}
		if _, err := a.Add(t.Context(), &client.Release{Title: "Movie", Ed2kURL: link, BlocklistedHashes: []string{hashA}}); !errors.Is(err, client.ErrReleaseBlocked) {
			t.Errorf("Add() of a blocklisted hash = %v, want = ErrReleaseBlocked", err)
		}
		if _, err := a.Add(t.Context(), &client.Release{Title: "Movie", MagnetURL: "magnet:?xt=urn:btih:x"}); !errors.Is(err, client.ErrReleaseRejected) {
			t.Errorf("Add() of a magnet link = %v, want = ErrReleaseRejected", err)
		}
	})
}

func hash16(t *testing.T, name uint16, h string) tag {
	t.Helper()
	tg, err := hashTag(name, h)
	if err != nil {
		t.Fatal(err)
	}
	return tg
}

func TestItems(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeAMule{handle: func(p packet) packet {
			switch p.op {
			case opGetDloadQueue:
				return packet{op: opDloadQueue, tags: []tag{
					intTag(tagPartfile, 1, stringTag(tagPartfileName, "Downloading.mkv"), hash16(t, tagPartfileHash, hashA),
						intTag(tagPartfileSizeFull, 1000), intTag(tagPartfileSizeDone, 400), intTag(tagPartfileSpeed, 100),
						intTag(tagPartfileStatus, psReady), intTag(tagPartfileSources, 3), intTag(tagPartfileXfer, 1)),
				}}
			case opGetSharedFiles:
				return packet{op: opSharedFiles, tags: []tag{
					intTag(tagKnownfile, 2, stringTag(tagPartfileName, "Done.mkv"), hash16(t, tagPartfileHash, hashB),
						intTag(tagPartfileSizeFull, 2000), stringTag(tagKnownfileFilename, "/downloads/incoming")),
				}}
			}
			return packet{op: opFailed}
		}}
		a := newTestClient(t, f, map[string]any{"password": testPassword})
		items, err := a.Items(t.Context(), client.Options{RemoveCompletedDownloads: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 2 {
			t.Fatalf("Items() = %+v, want = 2 items", items)
		}
		d, done := items[0], items[1]
		if d.ID != hashA || d.Status != client.Downloading || d.RemainingSize != 600 || d.RemainingTime == nil || *d.RemainingTime != 6*time.Second {
			t.Errorf("downloading item = %+v, want = %s downloading with 600 bytes in 6s", d, hashA)
		}
		if done.ID != hashB || done.Status != client.Completed || done.OutputPath != "/downloads/incoming/Done.mkv" || !done.CanMoveFiles || !done.CanBeRemoved {
			t.Errorf("completed item = %+v, want = %s completed in /downloads/incoming/Done.mkv", done, hashB)
		}
	})
}

func TestRemove(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeAMule{handle: func(packet) packet { return packet{op: opNoop} }}
		a := newTestClient(t, f, map[string]any{"password": testPassword})
		if err := a.Remove(t.Context(), client.Item{ID: hashA, Status: client.Downloading}, true); err != nil {
			t.Fatal(err)
		}
		if err := a.Remove(t.Context(), client.Item{ID: hashB, Status: client.Completed}, true); err != nil {
			t.Fatal(err)
		}
		var sent []byte
		for _, op := range f.requests {
			if op != opAuthReq && op != opAuthPasswd {
				sent = append(sent, op)
			}
		}
		if want := []byte{opPartfileDelete, opSharedFilesReload}; !slices.Equal(sent, want) {
			t.Errorf("requests = %x, want = %x", sent, want)
		}
	})
}

func TestSearch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var query string
		var searchType uint64
		progress := 0
		f := &fakeAMule{handle: func(p packet) packet {
			switch p.op {
			case opGetConnState:
				return packet{op: opMiscData, tags: []tag{intTag(tagConnState, connKad|connKadRunning)}}
			case opSearchStart:
				st, _ := p.tag(tagSearchType)
				n, _ := st.child(tagSearchName)
				query, searchType = n.string(), st.uint()
				return packet{op: opStrings, tags: []tag{stringTag(tagString, "Search in progress.")}}
			case opSearchProgress:
				progress++
				status := uint64(0)
				if progress == 3 {
					status = 0xFFFE
				}
				return packet{op: opSearchProgress, tags: []tag{intTag(tagSearchStatus, status)}}
			case opSearchResults:
				return packet{op: opSearchResults, tags: []tag{
					intTag(tagSearchFile, 1, stringTag(tagPartfileName, "Movie 2024.mkv"), hash16(t, tagPartfileHash, hashA),
						intTag(tagPartfileSizeFull, 4096), intTag(tagPartfileSources, 12), intTag(tagPartfileXfer, 4)),
					intTag(tagSearchFile, 2, stringTag(tagPartfileName, "no hash.mkv"), intTag(tagPartfileSizeFull, 1)),
				}}
			}
			return packet{op: opMiscData}
		}}
		a := newTestClient(t, f, map[string]any{"password": testPassword})
		start := time.Now()
		got, err := a.Search(t.Context(), client.SearchQuery{Text: "movie 2024"})
		if err != nil {
			t.Fatal(err)
		}
		if query != "movie 2024" || searchType != searchTypes[networkKad] {
			t.Errorf("search = %q of type %d, want = %q of Kad", query, searchType, "movie 2024")
		}
		if waited := time.Since(start); waited != 3*searchPoll {
			t.Errorf("search took %v, want = %v", waited, 3*searchPoll)
		}
		want := []client.SearchResult{{
			Name: "Movie 2024.mkv", Size: 4096, Hash: hashA, Sources: 12, CompleteSources: 4,
			Link: "ed2k://|file|Movie%202024.mkv|4096|" + hashA + "|/",
		}}
		if !slices.Equal(got, want) {
			t.Errorf("Search() = %+v, want = %+v", got, want)
		}
	})
}

func TestKeywords(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"ATID-555", "ATID 555"},
		{"  Movie: Part.2 (2024) ", "Movie Part 2 2024"},
		{"白峰ミウ ATID-555", "白峰ミウ ATID 555"},
	} {
		if got := keywords(tt.text); got != tt.want {
			t.Errorf("keywords(%q) = %q, want = %q", tt.text, got, tt.want)
		}
	}
}

func TestParseLink(t *testing.T) {
	l, ok := ParseLink("ed2k://|file|%E7%94%B5%E5%BD%B1.mkv|100|0123456789abcdef0123456789abcdef|h=X|/")
	if want := (Link{Name: "电影.mkv", Size: 100, Hash: hashA}); !ok || l != want {
		t.Errorf("ParseLink() = %+v, %v, want = %+v", l, ok, want)
	}
	if got, ok := ParseLink(l.String()); !ok || got != l {
		t.Errorf("ParseLink(String()) = %+v, want = %+v", got, l)
	}
	if _, ok := ParseLink("ed2k://|server|1.2.3.4|4661|/"); ok {
		t.Error("ParseLink() of a server link = ok, want = not")
	}
}

var _ io.Closer = (*conn)(nil)

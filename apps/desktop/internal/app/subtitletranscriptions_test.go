package app

import (
	"testing"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
)

func TestReleaseFromLink(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantNil  bool
		wantGuid string
		wantName string
		wantSize int64
		wantProt acquisitionv1.DownloadProtocol
	}{
		{
			name:     "ed2k file link",
			input:    "  ed2k://|file|Movie%20Name.mkv|123456789|0123456789abcdef0123456789abcdef|/  ",
			wantGuid: "ed2k:0123456789ABCDEF0123456789ABCDEF",
			wantName: "Movie Name.mkv",
			wantSize: 123456789,
			wantProt: acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K,
		},
		{
			name:     "magnet link with hex btih and dn and xl",
			input:    "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Sample+Release&xl=987654",
			wantGuid: "magnet:0123456789ABCDEF0123456789ABCDEF01234567",
			wantName: "Sample Release",
			wantSize: 987654,
			wantProt: acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT,
		},
		{
			name:    "invalid text",
			input:   "https://example.com/file.torrent",
			wantNil: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := releaseFromLink(tc.input)
			if tc.wantNil {
				if got != nil {
					t.Fatalf("got = %v, want = nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("got = nil, want non-nil release")
			}
			if got.GetGuid() != tc.wantGuid {
				t.Errorf("guid: got = %q, want = %q", got.GetGuid(), tc.wantGuid)
			}
			if got.GetTitle() != tc.wantName {
				t.Errorf("title: got = %q, want = %q", got.GetTitle(), tc.wantName)
			}
			if got.GetSize() != tc.wantSize {
				t.Errorf("size: got = %d, want = %d", got.GetSize(), tc.wantSize)
			}
			if got.GetProtocol() != tc.wantProt {
				t.Errorf("protocol: got = %v, want = %v", got.GetProtocol(), tc.wantProt)
			}
		})
	}
}

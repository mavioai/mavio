package indexer

import "testing"

func TestToEd2k(t *testing.T) {
	const link = "ed2k://|file|Movie.mkv|100|0123456789abcdef0123456789abcdef|/"
	size := int64(7)
	tests := []struct {
		name     string
		r        Release
		want     bool
		wantSize int64
	}{
		{name: "download link", r: Release{DownloadURL: link, InfoHash: "x"}, want: true, wantSize: 100},
		{name: "magnet field", r: Release{MagnetURL: link, Size: &size}, want: true, wantSize: 7},
		{name: "magnet", r: Release{MagnetURL: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"}},
		{name: "server link", r: Release{DownloadURL: "ed2k://|server|1.2.3.4|4661|/"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := tt.r
			if got := toEd2k(&r); got != tt.want {
				t.Fatalf("toEd2k = %v, want = %v", got, tt.want)
			}
			if !tt.want {
				return
			}
			if r.Protocol != ProtocolEd2k || r.DownloadURL != link || r.MagnetURL != "" || r.InfoHash != "" || *r.Size != tt.wantSize {
				t.Errorf("release = %+v, want = ed2k %q of %d bytes", r, link, tt.wantSize)
			}
		})
	}
}

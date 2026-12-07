package core

import "testing"

func TestParseEd2kLink(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Ed2kLink
		ok   bool
	}{
		{
			name: "plain",
			in:   "ed2k://|file|Movie.2020.1080p.mkv|1234567890|0123456789abcdef0123456789ABCDEF|/",
			want: Ed2kLink{Name: "Movie.2020.1080p.mkv", Size: 1234567890, Hash: "0123456789ABCDEF0123456789ABCDEF"},
			ok:   true,
		},
		{
			name: "escaped name, part hashes and sources",
			in:   "ED2K://|file|%E7%94%B5%E5%BD%B1.mkv|100|0123456789abcdef0123456789abcdef|h=ABCDEF|/|sources,1.2.3.4:4662|/",
			want: Ed2kLink{Name: "电影.mkv", Size: 100, Hash: "0123456789ABCDEF0123456789ABCDEF"},
			ok:   true,
		},
		{name: "magnet", in: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"},
		{name: "server link", in: "ed2k://|server|1.2.3.4|4661|/"},
		{name: "short hash", in: "ed2k://|file|a.mkv|100|0123|/"},
		{name: "bad size", in: "ed2k://|file|a.mkv|x|0123456789abcdef0123456789abcdef|/"},
		{name: "not hex", in: "ed2k://|file|a.mkv|100|0123456789abcdef0123456789abcdeg|/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseEd2kLink(tt.in)
			if ok != tt.ok || got != tt.want {
				t.Errorf("ParseEd2kLink(%q) = %+v, %v, want = %+v, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

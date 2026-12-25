package naming

import "testing"

func TestParseDiscNumber(t *testing.T) {
	tests := []struct {
		dir  string
		want int
		ok   bool
	}{
		{"CD 1", 1, true},
		{"CD2", 2, true},
		{"Disc 03", 3, true},
		{"Disk-4 (Bonus)", 4, true},
		{"Vinyl 2", 2, true},
		{"Album (2020)", 0, false},
		{"", 0, false},
	}
	for _, tt := range tests {
		got, ok := ParseDiscNumber(tt.dir)
		if got != tt.want || ok != tt.ok {
			t.Errorf("ParseDiscNumber(%q): got = (%d, %v), want = (%d, %v)", tt.dir, got, ok, tt.want, tt.ok)
		}
	}
}

func TestParseMusicTrack(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	tests := []struct {
		path string
		want MusicTrack
	}{
		{
			path: "Artist/Album/01 - Opening Track.flac",
			want: MusicTrack{TrackNumber: intPtr(1), Title: "Opening Track", Container: "flac"},
		},
		{
			path: "Artist/Album/2-05 - Jay Chou - 晴天.flac",
			want: MusicTrack{DiscNumber: intPtr(2), TrackNumber: intPtr(5), Artist: "Jay Chou", Title: "晴天", Container: "flac"},
		},
		{
			path: "Artist/Album/CD 2/03. Nightfall.mp3",
			want: MusicTrack{DiscNumber: intPtr(2), TrackNumber: intPtr(3), Title: "Nightfall", Container: "mp3"},
		},
		{
			path: "Artist/Album/1999.flac",
			want: MusicTrack{Title: "1999", Container: "flac"},
		},
	}
	for _, tt := range tests {
		got := ParseMusicTrack(tt.path)
		if got.Artist != tt.want.Artist || got.Title != tt.want.Title || got.Container != tt.want.Container ||
			compareOptional(got.DiscNumber, tt.want.DiscNumber) != 0 || compareOptional(got.TrackNumber, tt.want.TrackNumber) != 0 {
			t.Errorf("ParseMusicTrack(%q): got = %+v, want = %+v", tt.path, got, tt.want)
		}
	}
}

func TestParseMusicAlbumFolder(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	tests := []struct {
		dir  string
		want MusicAlbumFolder
	}{
		{
			dir:  "2003 - 叶惠美 (Deluxe Edition) [FLAC 24bit-96kHz] [SBM-001]",
			want: MusicAlbumFolder{Name: "叶惠美", Year: intPtr(2003), Edition: "Deluxe Edition", Format: "FLAC 24bit-96kHz", CatalogNumber: "SBM-001"},
		},
		{
			dir:  "Random Access Memories (2013) [WEB FLAC]",
			want: MusicAlbumFolder{Name: "Random Access Memories", Year: intPtr(2013), Format: "WEB FLAC"},
		},
		{
			dir:  "OK Computer (OKNOTOK 1997 2017) (Remastered) [2017]",
			want: MusicAlbumFolder{Name: "OK Computer (OKNOTOK 1997 2017)", Year: intPtr(2017), Edition: "Remastered"},
		},
	}
	for _, tt := range tests {
		got := ParseMusicAlbumFolder(tt.dir)
		if got.Name != tt.want.Name || got.Edition != tt.want.Edition || got.Format != tt.want.Format ||
			got.CatalogNumber != tt.want.CatalogNumber || compareOptional(got.Year, tt.want.Year) != 0 {
			t.Errorf("ParseMusicAlbumFolder(%q): got = %+v, want = %+v", tt.dir, got, tt.want)
		}
	}
}

package acquire

import (
	"slices"
	"testing"
)

func TestTorrentFiles(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    []TorrentFile
		wantErr bool
	}{
		{
			name: "single file",
			data: "d8:announce3:url4:infod6:lengthi1024e4:name9:movie.mkv12:piece lengthi16384e6:pieces0:ee",
			want: []TorrentFile{{Path: "movie.mkv", Size: 1024}},
		},
		{
			name: "files with padding",
			data: "d4:infod5:filesl" +
				"d6:lengthi100e4:pathl10:S01E01.mkvee" +
				"d4:attr1:p6:lengthi7e4:pathl4:.pad1:0ee" +
				"d6:lengthi200e4:pathl4:Subs7:E02.mkvee" +
				"e4:name4:Showee",
			want: []TorrentFile{{Index: 0, Path: "Show/S01E01.mkv", Size: 100}, {Index: 2, Path: "Show/Subs/E02.mkv", Size: 200}},
		},
		{
			name: "utf-8 paths",
			data: "d4:infod5:filesld6:lengthi5e4:pathl1:xe10:path.utf-8l8:第01集eee4:name1:Nee",
			want: []TorrentFile{{Path: "N/第01集", Size: 5}},
		},
		{name: "truncated", data: "d4:infod5:filesld6:lengthi5e", wantErr: true},
		{name: "huge string", data: "d4:info99999:x", wantErr: true},
		{name: "not a dictionary", data: "i3e", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := TorrentFiles([]byte(tt.data))
			if (err != nil) != tt.wantErr {
				t.Fatalf("TorrentFiles() error = %v, wantErr = %v", err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("TorrentFiles() = %+v, want = %+v", got, tt.want)
			}
		})
	}
}

func FuzzTorrentFiles(f *testing.F) {
	f.Add([]byte("d4:infod6:lengthi1e4:name1:aee"))
	f.Fuzz(func(_ *testing.T, data []byte) { _, _ = TorrentFiles(data) })
}

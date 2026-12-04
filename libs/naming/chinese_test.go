package naming

import "testing"

func TestChineseEpisodePaths(t *testing.T) {
	p, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		path            string
		season, episode int
	}{
		{"/tv/庆余年/Season 2/庆余年 第二季 第05集.mkv", 2, 5},
		{"/tv/庆余年/第二季/第05集.mkv", -1, 5},
		{"/tv/庆余年/第二季/庆余年 第05集 1080p.mkv", -1, 5},
		{"/tv/庆余年/庆余年.第2季.第12集.2160p.mkv", 2, 12},
		{"/tv/三体/三体 第十二集.mp4", -1, 12},
		{"/tv/Show/Season 1/Show S01E02.mkv", 1, 2},
	} {
		r := p.ParseEpisodePath(tt.path, false, EpisodeOptions{})
		if !r.Success || r.EpisodeNumber == nil || *r.EpisodeNumber != tt.episode {
			t.Errorf("ParseEpisodePath(%q) = %+v, want episode = %d", tt.path, r, tt.episode)
			continue
		}
		if tt.season >= 0 && (r.SeasonNumber == nil || *r.SeasonNumber != tt.season) {
			t.Errorf("ParseEpisodePath(%q) season = %v, want = %d", tt.path, r.SeasonNumber, tt.season)
		}
	}
}

func TestChineseSeasonPaths(t *testing.T) {
	for _, tt := range []struct {
		path string
		want int
	}{
		{"/tv/庆余年/第二季", 2}, {"/tv/庆余年/第 2 季", 2}, {"/tv/庆余年/第十一季", 11}, {"/tv/庆余年/Season 3", 3},
	} {
		r := ParseSeasonPath(tt.path, "/tv/庆余年", true, true)
		if !r.Success || *r.SeasonNumber != tt.want {
			t.Errorf("ParseSeasonPath(%q) = %+v, want = %d", tt.path, r, tt.want)
		}
	}
}

func TestParseHanNumberNaming(t *testing.T) {
	for in, want := range map[string]int{"05": 5, "１２": 12, "十": 10, "十二": 12, "二十三": 23, "一百零五": 105, "两": 2} {
		if got, ok := parseHanNumber(in); !ok || got != want {
			t.Errorf("parseHanNumber(%q) = %d, %v, want = %d", in, got, ok, want)
		}
	}
}

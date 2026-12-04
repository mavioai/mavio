package main

import (
	"testing"
)

func TestParseTitle(t *testing.T) {
	tests := []struct {
		title      string
		wantName   string
		wantSeason int
	}{
		{"肖申克的救赎", "肖申克的救赎", 0},
		{"庆余年第二季", "庆余年", 2},
		{"庆余年 第2季", "庆余年", 2},
		{"请回答1988", "请回答1988", 0},
		{"小谢尔顿 第七季", "小谢尔顿", 7},
		{"老友记 第十季", "老友记", 10},
		{"名侦探柯南 第二十三季", "名侦探柯南", 23},
		{"Friends Season 3", "friends", 3},
		{"Friends S03", "friends", 3},
		{"Agents of S.H.I.E.L.D.", "agentsofshield", 0},
		{"沙丘(2021)", "沙丘", 0},
		{"Ｔｈｅ　Ｍａｔｒｉｘ：重装上阵", "thematrix重装上阵", 0},
		{"第 2 季", "", 2},
	}
	for _, tt := range tests {
		got := parseTitle(tt.title)
		if got.name != tt.wantName || got.season != tt.wantSeason {
			t.Errorf("parseTitle(%q) = %q season %d, want = %q season %d", tt.title, got.name, got.season, tt.wantName, tt.wantSeason)
		}
	}
}

func TestNumbers(t *testing.T) {
	tests := []struct {
		chinese string
		n       int
	}{
		{"一", 1}, {"十", 10}, {"十一", 11}, {"二十", 20}, {"二十三", 23}, {"九十九", 99},
	}
	for _, tt := range tests {
		if got := parseNumber(tt.chinese); got != tt.n {
			t.Errorf("parseNumber(%q) = %d, want = %d", tt.chinese, got, tt.n)
		}
		if got := chineseNumber(tt.n); got != tt.chinese {
			t.Errorf("chineseNumber(%d) = %q, want = %q", tt.n, got, tt.chinese)
		}
	}
	if got := parseNumber("两"); got != 2 {
		t.Errorf("parseNumber(两) = %d, want = 2", got)
	}
	if got := parseNumber("x"); got != 0 {
		t.Errorf("parseNumber(x) = %d, want = 0", got)
	}
}

func TestAccepts(t *testing.T) {
	movie := wanted{kind: kindMovie, names: []string{"肖申克的救赎"}, year: 1994}
	series := wanted{kind: kindTV, names: []string{"庆余年"}, year: 2019, season: 1}
	season2 := wanted{kind: kindTV, names: []string{"庆余年"}, year: 2024, season: 2}
	anyYear := wanted{kind: kindMovie, names: []string{"肖申克的救赎"}}
	tests := []struct {
		name string
		w    wanted
		kind string
		s    subject
		want bool
	}{
		{"same movie", movie, kindMovie, subject{Title: "肖申克的救赎", Year: 1994}, true},
		{"punctuation and case ignored", movie, kindMovie, subject{Title: "肖申克的 救赎！", Year: 1994}, true},
		{"series of the movie's name", movie, kindTV, subject{Title: "肖申克的救赎", Year: 1994}, false},
		{"another year", movie, kindMovie, subject{Title: "肖申克的救赎", Year: 1995}, false},
		{"any year", anyYear, kindMovie, subject{Title: "肖申克的救赎", Year: 1995}, true},
		{"another name", movie, kindMovie, subject{Title: "肖申克的救赎：幕后", Year: 1994}, false},
		{"movie with a season", movie, kindMovie, subject{Title: "肖申克的救赎 第二季", Year: 1994}, false},
		{"series as its first season", series, kindTV, subject{Title: "庆余年", Year: 2019}, true},
		{"series' second season", series, kindTV, subject{Title: "庆余年第二季", Year: 2019}, false},
		{"second season", season2, kindTV, subject{Title: "庆余年第二季", Year: 2024}, true},
		{"second season, first season's subject", season2, kindTV, subject{Title: "庆余年", Year: 2024}, false},
		{"second season of another year", season2, kindTV, subject{Title: "庆余年第二季", Year: 2019}, false},
		{"book", movie, "", subject{Title: "肖申克的救赎", Year: 1994}, false},
	}
	for _, tt := range tests {
		if got := tt.w.accepts(tt.kind, tt.s); got != tt.want {
			t.Errorf("%s: accepts = %v, want = %v", tt.name, got, tt.want)
		}
	}
}

func TestQuery(t *testing.T) {
	tests := []struct {
		w    wanted
		name string
		want string
	}{
		{wanted{kind: kindMovie, year: 1994}, "肖申克的救赎", "肖申克的救赎 1994"},
		{wanted{kind: kindMovie}, "1917", "1917"},
		{wanted{kind: kindTV, season: 1, year: 2019}, "庆余年", "庆余年 2019"},
		{wanted{kind: kindTV, season: 2, year: 2024}, "庆余年", "庆余年 第二季 2024"},
		{wanted{kind: kindTV, season: 2}, "2", ""},
		{wanted{kind: kindTV, season: 2}, "Season 2", ""},
		{wanted{kind: kindTV, season: 2}, " ", ""},
	}
	for _, tt := range tests {
		if got := tt.w.query(tt.name); got != tt.want {
			t.Errorf("query(%q) = %q, want = %q", tt.name, got, tt.want)
		}
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		name string
		w    wanted
		want string
	}{
		{"by IMDb ID", wanted{kind: kindMovie, names: []string{"x"}, imdb: "tt0111161"}, "1292052"},
		{"unknown IMDb ID, then by name", wanted{kind: kindMovie, names: []string{"肖申克的救赎"}, year: 1994, imdb: "tt9999999"}, "1292052"},
		{"by English name, compared with the original title", wanted{kind: kindMovie, names: []string{"The Shawshank Redemption"}, year: 1994}, "1292052"},
		{"second season", wanted{kind: kindTV, names: []string{"庆余年"}, year: 2024, season: 2}, "34937650"},
		{"none", wanted{kind: kindMovie, names: []string{"不存在"}, year: 2000}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _, _ := newTestPlugin(t)
			s, err := p.frodo.match(t.Context(), tt.w)
			if tt.want == "" {
				if err == nil {
					t.Errorf("match = %q, want = none", s.ID)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(s.ID) != tt.want {
				t.Errorf("match = %q, want = %q", s.ID, tt.want)
			}
		})
	}
}

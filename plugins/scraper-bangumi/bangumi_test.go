package main

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestAliases(t *testing.T) {
	tests := []struct {
		name, infobox string
		want          []string
	}{
		{"list", `[{"key":"中文名","value":"你的名字。"},{"key":"别名","value":[{"v":"Kimi no Na wa."},{"v":"Your Name."}]}]`, []string{"Kimi no Na wa.", "Your Name."}},
		{"keyed items", `[{"key":"别名","value":[{"k":"英文名","v":"Your Name."},{"k":"罗马字","v":" Kimi no Na wa. "}]}]`, []string{"Your Name.", "Kimi no Na wa."}},
		{"plain strings and blanks", `[{"key":"别名","value":["Your Name.",{"v":""},42]}]`, []string{"Your Name."}},
		{"string", `[{"key":"别名","value":"Your Name."}]`, []string{"Your Name."}},
		{"empty string", `[{"key":"别名","value":""}]`, nil},
		{"first entry only", `[{"key":"别名","value":"A"},{"key":"别名","value":"B"}]`, []string{"A"}},
		{"none", `[{"key":"中文名","value":"你的名字。"}]`, nil},
		{"no infobox", `null`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var s subject
			if err := json.Unmarshal([]byte(tt.infobox), &s.Infobox); err != nil {
				t.Fatal(err)
			}
			if got := s.aliases(); !slices.Equal(got, tt.want) {
				t.Errorf("got = %q, want = %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeImageURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{"http://lain.bgm.tv/pic/cover/l/a.jpg", "https://lain.bgm.tv/pic/cover/l/a.jpg"},
		{"https://lain.bgm.tv/pic/cover/l/a.jpg", "https://lain.bgm.tv/pic/cover/l/a.jpg"},
		{"http://lain.bgm.tv.example.com/a.jpg", "http://lain.bgm.tv.example.com/a.jpg"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := normalizeImageURL(tt.in); got != tt.want {
			t.Errorf("normalizeImageURL(%q) got = %q, want = %q", tt.in, got, tt.want)
		}
	}
}

func TestMatch(t *testing.T) {
	sub := func(id, typ int, name, nameCN, date, platform string) subject {
		return subject{ID: id, Type: typ, Name: name, NameCN: nameCN, Date: date, Platform: platform}
	}
	tests := []struct {
		name  string
		found []subject
		query string
		year  int
		want  int
	}{
		{"exact before contained", []subject{sub(1, 2, "A 2nd", "甲 第二季", "2020-01-01", "TV"), sub(2, 2, "A", "甲", "2020-01-01", "TV")}, "甲", 2020, 2},
		{"original title", []subject{sub(1, 2, "葬送のフリーレン", "葬送的芙莉莲", "2023-09-29", "TV")}, "葬送のフリーレン", 2023, 1},
		{"punctuation and width", []subject{sub(1, 2, "Ｋｉｍｉ no Na wa.", "", "2016-08-26", "WEB")}, "kimi no na wa", 0, 1},
		{"wrong year", []subject{sub(1, 2, "A", "甲", "2020-01-01", "TV")}, "甲", 2021, 0},
		{"undated, exact", []subject{sub(1, 2, "A", "甲", "", "TV")}, "甲", 2021, 1},
		{"undated, contained", []subject{sub(1, 2, "A", "甲 第三季", "", "TV")}, "甲", 2021, 0},
		{"book", []subject{sub(1, 1, "A", "甲", "2020-01-01", "漫画")}, "甲", 2020, 0},
		{"film", []subject{sub(1, 2, "A", "甲", "2020-01-01", "剧场版")}, "甲", 2020, 0},
		{"Movie platform", []subject{sub(1, 2, "A", "甲", "2020-01-01", "Movie")}, "甲", 2020, 0},
		{"title mismatch", []subject{sub(1, 2, "A", "甲", "2020-01-01", "TV")}, "乙", 2020, 0},
		{"beyond the first ten", append(make([]subject, 10), sub(11, 2, "A", "甲", "2020-01-01", "TV")), "甲", 2020, 0},
		{"empty query", []subject{sub(1, 2, "A", "甲", "2020-01-01", "TV")}, "!!", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := 0
			if s := match(tt.found, tt.query, tt.year); s != nil {
				got = s.ID
			}
			if got != tt.want {
				t.Errorf("got = %d, want = %d", got, tt.want)
			}
		})
	}
}

func TestGenericSeason(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"Season 2", true},
		{"season 10", true},
		{"第 2 季", true},
		{"第二季", true},
		{"第2期", true},
		{"Specials", true},
		{"特别篇", true},
		{"葬送的芙莉莲 第二季", false},
		{"Season of the Witch", false},
		{"2nd Season", false},
	}
	for _, tt := range tests {
		if got := genericSeason.MatchString(tt.name); got != tt.want {
			t.Errorf("genericSeason(%q) got = %v, want = %v", tt.name, got, tt.want)
		}
	}
}

func TestTitleSeason(t *testing.T) {
	tests := []struct {
		title string
		want  int
	}{
		{"葬送的芙莉莲 第二季", 2},
		{"葬送のフリーレン 第2期", 2},
		{"葬送的芙莉莲 第三季 黄金乡篇", 3},
		{"进击的巨人 第十二季", 12},
		{"某作品 第二十一季", 21},
		{"葬送的芙莉莲 ～●●的魔法～2期", 2},
		{"第２季", 2},
		{"Sousou no Frieren 2nd Season", 2},
		{"Frieren: Beyond Journey's End Season 2", 2},
		{"葬送的芙莉莲", 0},
		{"Sousou no Frieren (2026)", 0},
	}
	for _, tt := range tests {
		if got, _ := titleSeason(tt.title); got != tt.want {
			t.Errorf("titleSeason(%q) got = %d, want = %d", tt.title, got, tt.want)
		}
	}
}

func TestSeasonOf(t *testing.T) {
	tests := []struct {
		name string
		s    subject
		want int
	}{
		{"Chinese title", subject{NameCN: "甲 第二季", Name: "A"}, 2},
		{"original title", subject{NameCN: "甲", Name: "A 第3期"}, 3},
		{"alias", subject{NameCN: "甲", Name: "A", Infobox: []infoboxEntry{{Key: "别名", Value: json.RawMessage(`[{"v":"A 4th Season"}]`)}}}, 4},
		{"none", subject{NameCN: "甲", Name: "A"}, 1},
	}
	for _, tt := range tests {
		if got := seasonOf(&tt.s); got != tt.want {
			t.Errorf("%s: got = %d, want = %d", tt.name, got, tt.want)
		}
	}
}

func TestSeasonQueries(t *testing.T) {
	tests := []struct {
		n    int
		want []string
	}{
		{1, []string{"甲"}},
		{2, []string{"甲 第二季", "甲 第2季", "甲"}},
		{10, []string{"甲 第十季", "甲 第10季", "甲"}},
		{13, []string{"甲 第十三季", "甲 第13季", "甲"}},
		{20, []string{"甲 第二十季", "甲 第20季", "甲"}},
	}
	for _, tt := range tests {
		if got := seasonQueries("甲", tt.n); !slices.Equal(got, tt.want) {
			t.Errorf("seasonQueries(%d) got = %q, want = %q", tt.n, got, tt.want)
		}
	}
}

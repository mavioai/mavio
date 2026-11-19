package jav

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// whisparrSkipped are Whisparr's cases of should_correctly_parse_code not
// matched, by case ID, with the reason.
var whisparrSkipped = map[string]string{
	"should_correctly_parse_code/6":  "Peach splits titles into tokens at _, where codes are creators' accounts; JKL_345 is not read",
	"should_correctly_parse_code/7":  "Peach does not read a code separated by a dot (MNO.678) in a title",
	"should_correctly_parse_code/8":  "Peach splits titles into tokens at spaces; ABCD 123 is not read",
	"should_correctly_parse_code/12": "Peach requires FC2 numbers of at least five digits; FC2-PPV-1234 is not one",
	"should_correctly_parse_code/13": "Peach requires FC2 numbers of at least five digits; FC2-PPV-4321 is not one",
	"should_correctly_parse_code/22": "SCENE is not among Peach's stop words; Scene-123 is read as a code, left to the sources to find nothing",
	"should_correctly_parse_code/23": "Peach scans every token of a title, so a code after the title (Some Title [FHD] ABC-123) is read",
}

// TestWhisparrCodes runs Whisparr's release titles with and without codes
// (testdata/cases, ported by tools/testport) through FromRelease. Whisparr
// returns the code as written, so a found code matches when it names the
// same work. Titles that are file names go through FromFilename.
func TestWhisparrCodes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "cases", "parse_movie_title.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Source struct {
			Repository string `json:"repository"`
			Commit     string `json:"commit"`
			Path       string `json:"path"`
		} `json:"source"`
		Theories []struct {
			Method string `json:"method"`
			Cases  []struct {
				ID   string `json:"id"`
				Line int    `json:"line"`
				Args struct {
					Title  string  `json:"title"`
					Result *string `json:"result"`
				} `json:"args"`
			} `json:"cases"`
		} `json:"theories"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, theory := range file.Theories {
		if theory.Method != "should_correctly_parse_code" {
			continue
		}
		for _, c := range theory.Cases {
			ran++
			t.Run(c.ID, func(t *testing.T) {
				if reason, ok := whisparrSkipped[c.ID]; ok {
					t.Skip(reason)
				}
				read := FromRelease
				if reAssetExtension.Search(c.Args.Title).ok() {
					read = FromFilename
				}
				code, _, ok := read(c.Args.Title)
				switch {
				case c.Args.Result == nil && ok:
					t.Errorf("FromRelease(%q) = %q, want = no code (line %d)", c.Args.Title, code.Display, c.Line)
				case c.Args.Result != nil && (!ok || !SameRelease(code.Display, *c.Args.Result)):
					t.Errorf("FromRelease(%q) = %q, %v, want = %q (line %d)", c.Args.Title, code.Display, ok, *c.Args.Result, c.Line)
				}
			})
		}
	}
	if ran == 0 {
		t.Fatal("no cases of should_correctly_parse_code")
	}
	for id := range whisparrSkipped {
		found := false
		for _, theory := range file.Theories {
			for _, c := range theory.Cases {
				found = found || (theory.Method == "should_correctly_parse_code" && c.ID == id)
			}
		}
		if !found {
			t.Errorf("skipped case %s does not exist", id)
		}
	}
}

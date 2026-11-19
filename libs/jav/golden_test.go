package jav

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// golden is one line of testdata/<purpose>/<fn>.jsonl: Peach's output for
// one input, computed at the commit tools/testport/upstreams.toml records.
type golden struct {
	ID     string          `json:"id"`
	Fn     string          `json:"fn"`
	Input  json.RawMessage `json:"input"`
	Output json.RawMessage `json:"output"`
	Origin string          `json:"origin"`
}

// skipped are the goldens not matched, by function and ID
// ("filename/jav_code_domain/L12/1"), with the reason.
var skipped = map[string]string{}

// str decodes a string input; Python's None is "".
func str(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s *string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("input %s: %v", raw, err)
	}
	if s == nil {
		return ""
	}
	return *s
}

func pair(t *testing.T, raw json.RawMessage, first, second string) (string, string) {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("input %s: %v", raw, err)
	}
	return str(t, orNull(m[first])), str(t, orNull(m[second]))
}

func orNull(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return json.RawMessage("null")
	}
	return raw
}

// none is Python's None for a function returning a code or nothing.
func none(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// list keeps an empty result a list, as Peach's is.
func list(values []string) any {
	if values == nil {
		return []string{}
	}
	return values
}

// peachSystems are Peach's content types as JAV systems: kmib is MIB;
// other (Chinese, Western) and unknown are no system.
var peachSystems = map[string]string{"kmib": "mib", "other": "", "unknown": ""}

var goldenFunctions = map[string]func(t *testing.T, input json.RawMessage) any{
	"key":       func(t *testing.T, in json.RawMessage) any { return Normalize(str(t, in)) },
	"is_code":   func(t *testing.T, in json.RawMessage) any { return IsCode(str(t, in)) },
	"text":      func(t *testing.T, in json.RawMessage) any { return none(textCode(str(t, in))) },
	"filename":  func(t *testing.T, in json.RawMessage) any { return none(filenameCode(str(t, in))) },
	"identity":  func(t *testing.T, in json.RawMessage) any { return Identity(str(t, in)) },
	"tokyo_hot": func(t *testing.T, in json.RawMessage) any { return TokyoHotCode(str(t, in)) },
	"western":   func(t *testing.T, in json.RawMessage) any { return WesternIdentity(str(t, in)) },
	"repost":    func(t *testing.T, in json.RawMessage) any { return IsRepostSiteLabel(str(t, in)) },
	"store":     func(t *testing.T, in json.RawMessage) any { return WithoutStorePrefix(str(t, in)) },
	"stopword":  func(t *testing.T, in json.RawMessage) any { return IsStopword(str(t, in)) },
	"release":   func(t *testing.T, in json.RawMessage) any { return none(scanCode(str(t, in), false)) },
	"mib":       func(t *testing.T, in json.RawMessage) any { return IsKoreanMIB(str(t, in)) },
	"marker":    func(t *testing.T, in json.RawMessage) any { return PartMarker(str(t, in)) },
	"variants":  func(t *testing.T, in json.RawMessage) any { return list(queryVariants(str(t, in))) },
	"uncensored_shape": func(t *testing.T, in json.RawMessage) any {
		return IsUncensoredCode(str(t, in))
	},
	"product": func(t *testing.T, in json.RawMessage) any {
		c, ok := FromProduct(str(t, in))
		if !ok {
			return nil
		}
		return c.Display
	},
	"same": func(t *testing.T, in json.RawMessage) any {
		var args []json.RawMessage
		if err := json.Unmarshal(in, &args); err != nil || len(args) != 2 {
			t.Fatalf("input %s: want two arguments", in)
		}
		return SameRelease(str(t, args[0]), str(t, args[1]))
	},
	"release_match": func(t *testing.T, in json.RawMessage) any {
		title, code := pair(t, in, "title", "code")
		return matchesRelease(title, code)
	},
	"edition": func(t *testing.T, in json.RawMessage) any {
		name, code := pair(t, in, "name", "code")
		return list(editionBadges(name, code))
	},
	"fc2_label": func(t *testing.T, in json.RawMessage) any {
		name, code := pair(t, in, "name", "code")
		return FC2PartLabel(name, code)
	},
	"classify": func(t *testing.T, in json.RawMessage) any {
		var args struct {
			Code  *string   `json:"code"`
			Hints []*string `json:"hints"`
		}
		if err := json.Unmarshal(in, &args); err != nil {
			t.Fatalf("input %s: %v", in, err)
		}
		var hints []string
		for _, h := range args.Hints {
			if h != nil {
				hints = append(hints, *h)
			}
		}
		code := ""
		if args.Code != nil {
			code = *args.Code
		}
		return string(classify(code, hints...))
	},
	"order": func(t *testing.T, in json.RawMessage) any {
		var items []struct {
			ID       json.RawMessage `json:"id"`
			Name     *string         `json:"name"`
			Code     *string         `json:"code"`
			Duration *float64        `json:"duration"`
		}
		if err := json.Unmarshal(in, &items); err != nil {
			t.Fatalf("input %s: %v", in, err)
		}
		files := make([]PartFile, len(items))
		for i, item := range items {
			if item.Name != nil {
				files[i].Name = *item.Name
			}
			if item.Code != nil {
				files[i].Code = *item.Code
			}
			if item.Duration != nil {
				files[i].Duration = *item.Duration
			}
		}
		ids := []json.RawMessage{}
		for _, i := range OrderParts(files) {
			ids = append(ids, items[i].ID)
		}
		return ids
	},
}

func TestGoldens(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("testdata", "*", "*.jsonl"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no goldens: %v", err)
	}
	for _, path := range paths {
		for _, g := range readGoldens(t, path) {
			t.Run(g.Fn+"/"+g.ID, func(t *testing.T) {
				if reason, ok := skipped[g.Fn+"/"+g.ID]; ok {
					t.Skip(reason)
				}
				run, ok := goldenFunctions[g.Fn]
				if !ok {
					t.Fatalf("no function for golden %s", g.Fn)
				}
				want := canonical(t, g.Output)
				if g.Fn == "classify" {
					var system string
					_ = json.Unmarshal(g.Output, &system)
					if mapped, ok := peachSystems[system]; ok {
						system = mapped
					}
					want = canonical(t, mustJSON(t, system))
				}
				got := canonical(t, mustJSON(t, run(t, g.Input)))
				if got != want {
					t.Errorf("%s(%s) = %s, want = %s (%s)", g.Fn, g.Input, got, want, g.Origin)
				}
			})
		}
	}
	for id := range skipped {
		if !knownGolden(t, paths, id) {
			t.Errorf("skipped golden %s does not exist", id)
		}
	}
}

func readGoldens(t *testing.T, path string) []golden {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []golden
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var g golden
		if err := json.Unmarshal([]byte(line), &g); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out = append(out, g)
	}
	return out
}

func knownGolden(t *testing.T, paths []string, id string) bool {
	for _, path := range paths {
		for _, g := range readGoldens(t, path) {
			if g.Fn+"/"+g.ID == id {
				return true
			}
		}
	}
	return false
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// canonical re-encodes JSON so that equal values compare equal.
func canonical(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("output %s: %v", raw, err)
	}
	return string(mustJSON(t, v))
}

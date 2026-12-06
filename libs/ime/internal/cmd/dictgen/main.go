// Command dictgen converts AOSP PinyinIME's raw dictionary
// (rawdict_utf16_65105_freq.txt, see data/NOTICE) into the dictionary the
// package embeds, data/dict.tsv.gz.
//
//	go run ./internal/cmd/dictgen -o data/dict.tsv.gz rawdict_utf16_65105_freq.txt
//
// The raw file is UTF-16LE with a byte order mark, as published, or UTF-8.
// Each of its lines is "word frequency flag syllable...". Rare characters
// (flag 1) are dropped, and so are the words read with an interjection's
// syllable without a vowel (m, n, ng, hm, hng), which would otherwise match
// the initials typed. The output is gzip of "word<TAB>frequency<TAB>
// syllables" lines, the syllables separated by spaces and the frequency
// multiplied by 10 and rounded, sorted by syllables and then by frequency,
// highest first.
package main

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

func main() {
	out := flag.String("o", "data/dict.tsv.gz", "output file")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: dictgen [-o data/dict.tsv.gz] rawdict.txt")
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *out); err != nil {
		slog.Error("dictgen failed", "err", err)
		os.Exit(1)
	}
}

// word is a dictionary entry.
type word struct {
	text      string
	freq      int64
	syllables string
}

// vowelless are the interjections' syllables that are dropped.
var vowelless = []string{"m", "n", "ng", "hm", "hng"}

func run(in, out string) error {
	raw, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	text, err := decode(raw)
	if err != nil {
		return err
	}
	var words []word
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 {
			return fmt.Errorf("line %d: %d fields, want at least 4", i+1, len(f))
		}
		freq, err := strconv.ParseFloat(f[1], 64)
		if err != nil || freq < 0 || math.IsInf(freq, 0) {
			return fmt.Errorf("line %d: bad frequency %q", i+1, f[1])
		}
		if f[2] == "1" {
			continue
		}
		syls := f[3:]
		if utf8.RuneCountInString(f[0]) != len(syls) {
			return fmt.Errorf("line %d: %d syllables for %q", i+1, len(syls), f[0])
		}
		if slices.ContainsFunc(syls, func(s string) bool { return slices.Contains(vowelless, s) }) {
			continue
		}
		for _, s := range syls {
			if s == "" || strings.ContainsFunc(s, func(r rune) bool { return r < 'a' || r > 'z' }) {
				return fmt.Errorf("line %d: bad syllable %q", i+1, s)
			}
		}
		words = append(words, word{f[0], max(1, int64(math.Round(freq*10))), strings.Join(syls, " ")})
	}
	slices.SortStableFunc(words, func(a, b word) int {
		return cmp.Or(strings.Compare(a.syllables, b.syllables), cmp.Compare(b.freq, a.freq), strings.Compare(a.text, b.text))
	})
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return err
	}
	for _, w := range words {
		fmt.Fprintf(zw, "%s\t%d\t%s\n", w.text, w.freq, w.syllables)
	}
	if err := zw.Close(); err != nil {
		return err
	}
	slog.Info("dictionary written", "words", len(words), "bytes", buf.Len(), "path", out)
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

// decode returns raw as text: UTF-16LE when it starts with that byte order
// mark, otherwise UTF-8, without a byte order mark.
func decode(raw []byte) (string, error) {
	if bytes.HasPrefix(raw, []byte{0xff, 0xfe}) {
		raw = raw[2:]
		if len(raw)%2 != 0 {
			return "", errors.New("odd length UTF-16")
		}
		u := make([]uint16, len(raw)/2)
		for i := range u {
			u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
		}
		return string(utf16.Decode(u)), nil
	}
	if !utf8.Valid(raw) {
		return "", errors.New("neither UTF-16LE with a byte order mark nor UTF-8")
	}
	return strings.TrimPrefix(string(raw), "\xef\xbb\xbf"), nil
}

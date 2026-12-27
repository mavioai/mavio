package metadata

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ttmlSpan struct {
	text  string
	start *time.Duration
	end   *time.Duration
	role  string
}

// parseTTML parses TTML lyrics including Apple Music's syllable-timed TTML
// extensions (begin/end on <p> and <span>, ttm:agent for duet/voice splits,
// ttm:role="x-bg" for background vocals, and inline x-translation / x-roman).
func parseTTML(content string) (*Lyrics, bool) {
	dec := xml.NewDecoder(strings.NewReader(content))
	var out Lyrics

	type pRec struct {
		start  *time.Duration
		end    *time.Duration
		voice  string
		spans  []ttmlSpan
		direct strings.Builder
	}

	var curP *pRec
	var curSpan *ttmlSpan
	var depthInSpan int

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			switch local {
			case "p":
				p := &pRec{}
				for _, a := range t.Attr {
					switch strings.ToLower(a.Name.Local) {
					case "begin":
						if d, ok := parseTTMLTime(a.Value); ok {
							p.start = &d
						}
					case "end":
						if d, ok := parseTTMLTime(a.Value); ok {
							p.end = &d
						}
					case "agent":
						p.voice = strings.TrimSpace(a.Value)
					}
				}
				curP = p
			case "span":
				if curP == nil {
					continue
				}
				if curSpan != nil {
					depthInSpan++
					continue
				}
				s := &ttmlSpan{}
				for _, a := range t.Attr {
					switch strings.ToLower(a.Name.Local) {
					case "begin":
						if d, ok := parseTTMLTime(a.Value); ok {
							s.start = &d
						}
					case "end":
						if d, ok := parseTTMLTime(a.Value); ok {
							s.end = &d
						}
					case "role":
						s.role = strings.ToLower(strings.TrimSpace(a.Value))
					}
				}
				curSpan = s
			}
		case xml.CharData:
			if curP == nil {
				continue
			}
			txt := string(t)
			if curSpan != nil {
				curSpan.text += txt
			} else {
				curP.direct.WriteString(txt)
			}
		case xml.EndElement:
			local := strings.ToLower(t.Name.Local)
			switch local {
			case "span":
				if depthInSpan > 0 {
					depthInSpan--
					continue
				}
				if curP != nil && curSpan != nil {
					curP.spans = append(curP.spans, *curSpan)
					curSpan = nil
				}
			case "p":
				if curP == nil {
					continue
				}
				lines := buildTTMLLines(curP.start, curP.end, curP.voice, curP.direct.String(), curP.spans)
				out.Lines = append(out.Lines, lines...)
				curP = nil
				curSpan = nil
				depthInSpan = 0
			}
		}
	}

	if len(out.Lines) == 0 {
		return nil, false
	}
	for _, l := range out.Lines {
		if l.Start != nil {
			out.Metadata.Synced = true
			break
		}
	}
	return &out, true
}

func buildTTMLLines(pStart, pEnd *time.Duration, voice, direct string, spans []ttmlSpan) []LyricLine {
	if len(spans) == 0 {
		txt := collapse(direct)
		if txt == "" {
			return nil
		}
		return []LyricLine{{
			Text:  txt,
			Start: pStart,
			End:   pEnd,
			Voice: voice,
		}}
	}

	var mainText strings.Builder
	var mainCues []LyricCue
	var translation, romanization string
	var bgLines []LyricLine

	for _, s := range spans {
		switch s.role {
		case "x-translation":
			if t := collapse(s.text); t != "" {
				translation = t
			}
			continue
		case "x-roman":
			if t := collapse(s.text); t != "" {
				romanization = t
			}
			continue
		case "x-bg":
			txt := collapse(s.text)
			if txt != "" {
				st := s.start
				if st == nil {
					st = pStart
				}
				en := s.end
				if en == nil {
					en = pEnd
				}
				bgLines = append(bgLines, LyricLine{
					Text:       txt,
					Start:      st,
					End:        en,
					Voice:      voice,
					Background: true,
				})
			}
			continue
		}
		seg := s.text
		if strings.TrimSpace(seg) == "" {
			if mainText.Len() > 0 && !strings.HasSuffix(mainText.String(), " ") {
				mainText.WriteByte(' ')
			}
			continue
		}
		startPos := utf16Len(mainText.String())
		trimmed := strings.TrimLeft(seg, " \t\r\n")
		if len(trimmed) < len(seg) && mainText.Len() > 0 && !strings.HasSuffix(mainText.String(), " ") {
			mainText.WriteByte(' ')
			startPos = utf16Len(mainText.String())
		}
		word := strings.TrimRight(trimmed, " \t\r\n")
		mainText.WriteString(word)
		endPos := utf16Len(mainText.String())
		if s.start != nil {
			mainCues = append(mainCues, LyricCue{
				Position:    startPos,
				EndPosition: endPos,
				Start:       *s.start,
				End:         s.end,
			})
		}
		if len(word) < len(trimmed) {
			mainText.WriteByte(' ')
		}
	}

	txt := strings.TrimSpace(mainText.String())
	if txt == "" && direct != "" {
		txt = collapse(direct)
	}
	var res []LyricLine
	if txt != "" {
		res = append(res, LyricLine{
			Text:         txt,
			Start:        pStart,
			End:          pEnd,
			Voice:        voice,
			Translation:  translation,
			Romanization: romanization,
			Cues:         mainCues,
		})
	}
	res = append(res, bgLines...)
	return res
}

func utf16Len(s string) int {
	units := utf16Offsets([]rune(s))
	return units[len(units)-1]
}

// parseTTMLTime parses TTML clock expressions: "HH:MM:SS.mmm", "MM:SS.mmm",
// "SS.mmm", "12.5s", "1250ms".
func parseTTMLTime(raw string) (time.Duration, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if strings.HasSuffix(s, "ms") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "ms"), 64)
		if err != nil || v < 0 {
			return 0, false
		}
		return time.Duration(v*float64(time.Millisecond) + 0.5), true
	}
	if strings.HasSuffix(s, "s") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64)
		if err != nil || v < 0 {
			return 0, false
		}
		return time.Duration(v*float64(time.Second) + 0.5), true
	}
	parts := strings.Split(s, ":")
	switch len(parts) {
	case 1:
		v, err := strconv.ParseFloat(parts[0], 64)
		if err != nil || v < 0 {
			return 0, false
		}
		return time.Duration(v*float64(time.Second) + 0.5), true
	case 2:
		m, err1 := strconv.Atoi(parts[0])
		sec, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 != nil || err2 != nil || m < 0 || sec < 0 {
			return 0, false
		}
		return time.Duration(m)*time.Minute + time.Duration(sec*float64(time.Second)+0.5), true
	case 3:
		h, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		sec, err3 := strconv.ParseFloat(parts[2], 64)
		if err1 != nil || err2 != nil || err3 != nil || h < 0 || m < 0 || sec < 0 {
			return 0, false
		}
		return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec*float64(time.Second)+0.5), true
	default:
		return 0, false
	}
}

var (
	yrcLineRe = regexp.MustCompile(`^\[(\d+),(\d+)\](.*)$`)
	yrcWordRe = regexp.MustCompile(`\((\d+),(\d+),\d+\)`)
	qrcWordRe = regexp.MustCompile(`([^(]+?)\((\d+),(\d+)\)`)
)

// ParseYRC parses NetEase Cloud Music word-timed lyrics (YRC format):
//
//	[lineStartMs,lineDurMs](wordStartMs,wordDurMs,0)word...
func ParseYRC(content string) (*Lyrics, bool) {
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	var out Lyrics
	for raw := range strings.SplitSeq(content, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "{") {
			continue
		}
		m := yrcLineRe.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		startMs, err1 := strconv.ParseInt(m[1], 10, 64)
		durMs, err2 := strconv.ParseInt(m[2], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		start := time.Duration(startMs) * time.Millisecond
		end := time.Duration(startMs+durMs) * time.Millisecond
		body := m[3]
		locs := yrcWordRe.FindAllStringSubmatchIndex(body, -1)
		if len(locs) == 0 {
			txt := strings.TrimSpace(body)
			if txt != "" {
				out.Lines = append(out.Lines, LyricLine{Text: txt, Start: &start, End: &end})
			}
			continue
		}
		var text strings.Builder
		var cues []LyricCue
		for i, loc := range locs {
			ws, _ := strconv.ParseInt(body[loc[2]:loc[3]], 10, 64)
			wd, _ := strconv.ParseInt(body[loc[4]:loc[5]], 10, 64)
			segEnd := len(body)
			if i+1 < len(locs) {
				segEnd = locs[i+1][0]
			}
			word := body[loc[1]:segEnd]
			if word == "" {
				continue
			}
			pos := utf16Len(text.String())
			text.WriteString(word)
			endPos := utf16Len(text.String())
			if strings.TrimSpace(word) != "" {
				wEnd := time.Duration(ws+wd) * time.Millisecond
				cues = append(cues, LyricCue{
					Position:    pos,
					EndPosition: endPos,
					Start:       time.Duration(ws) * time.Millisecond,
					End:         &wEnd,
				})
			}
		}
		if text.Len() > 0 {
			out.Lines = append(out.Lines, LyricLine{
				Text:  strings.TrimSpace(text.String()),
				Start: &start,
				End:   &end,
				Cues:  cues,
			})
		}
	}
	if len(out.Lines) == 0 {
		return nil, false
	}
	out.Metadata.Synced = true
	return &out, true
}

// ParseQRC parses QQ Music word-timed lyrics (QRC format):
//
//	[lineStartMs,lineDurMs]word(wordStartMs,wordDurMs)...
//
// If content is wrapped in a <QrcInfos><LyricInfo><Lyric_1 LyricContent="..."/>
// XML envelope, the LyricContent attribute is extracted first.
func ParseQRC(content string) (*Lyrics, bool) {
	if strings.Contains(content, "LyricContent=") {
		dec := xml.NewDecoder(strings.NewReader(content))
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if se, ok := tok.(xml.StartElement); ok {
				for _, a := range se.Attr {
					if a.Name.Local == "LyricContent" {
						content = a.Value
						break
					}
				}
			}
		}
	}
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	var out Lyrics
	for raw := range strings.SplitSeq(content, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if m := idTag.FindStringSubmatch(raw); m != nil {
			out.Metadata.set(strings.ToLower(m[1]), strings.TrimSpace(m[2]))
			continue
		}
		m := yrcLineRe.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		startMs, err1 := strconv.ParseInt(m[1], 10, 64)
		durMs, err2 := strconv.ParseInt(m[2], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		start := time.Duration(startMs) * time.Millisecond
		end := time.Duration(startMs+durMs) * time.Millisecond
		body := m[3]
		matches := qrcWordRe.FindAllStringSubmatch(body, -1)
		if len(matches) == 0 {
			if txt := strings.TrimSpace(body); txt != "" {
				out.Lines = append(out.Lines, LyricLine{Text: txt, Start: &start, End: &end})
			}
			continue
		}
		var text strings.Builder
		var cues []LyricCue
		for _, wm := range matches {
			word := wm[1]
			ws, _ := strconv.ParseInt(wm[2], 10, 64)
			wd, _ := strconv.ParseInt(wm[3], 10, 64)
			pos := utf16Len(text.String())
			text.WriteString(word)
			endPos := utf16Len(text.String())
			if strings.TrimSpace(word) != "" {
				wEnd := time.Duration(ws+wd) * time.Millisecond
				cues = append(cues, LyricCue{
					Position:    pos,
					EndPosition: endPos,
					Start:       time.Duration(ws) * time.Millisecond,
					End:         &wEnd,
				})
			}
		}
		if text.Len() > 0 {
			out.Lines = append(out.Lines, LyricLine{
				Text:  strings.TrimSpace(text.String()),
				Start: &start,
				End:   &end,
				Cues:  cues,
			})
		}
	}
	if len(out.Lines) == 0 {
		return nil, false
	}
	out.Metadata.Synced = true
	return &out, true
}

// MergeLyricTranslations attaches line-synced translation and romanization
// lyrics (e.g. NetEase tlyric/romalrc or QQ trans) onto a primary Lyrics
// track by nearest timestamp within 1500ms (matching mygo-music), skipping
// empty/"//" placeholder lines and preserving primary word cues.
func MergeLyricTranslations(main, translation, romanization *Lyrics) *Lyrics {
	if main == nil {
		return nil
	}
	out := &Lyrics{
		Metadata: main.Metadata,
		Lines:    slices.Clone(main.Lines),
	}
	const tolerance = 1500 * time.Millisecond
	attach := func(src *Lyrics, get func(*LyricLine) string, set func(*LyricLine, string)) {
		if src == nil || len(src.Lines) == 0 {
			return
		}
		for _, sl := range src.Lines {
			if sl.Start == nil {
				continue
			}
			txt := strings.TrimSpace(sl.Text)
			if txt == "" || txt == "//" {
				continue
			}
			bestIdx := -1
			bestDiff := tolerance + 1
			for i := range out.Lines {
				if out.Lines[i].Start == nil || strings.TrimSpace(out.Lines[i].Text) == "" {
					continue
				}
				diff := *out.Lines[i].Start - *sl.Start
				if diff < 0 {
					diff = -diff
				}
				if diff <= tolerance && diff < bestDiff {
					bestDiff = diff
					bestIdx = i
				}
			}
			if bestIdx >= 0 && get(&out.Lines[bestIdx]) == "" {
				set(&out.Lines[bestIdx], txt)
			}
		}
	}
	attach(translation, func(l *LyricLine) string { return l.Translation }, func(l *LyricLine, s string) { l.Translation = s })
	attach(romanization, func(l *LyricLine) string { return l.Romanization }, func(l *LyricLine, s string) { l.Romanization = s })
	return out
}

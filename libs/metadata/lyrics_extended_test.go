package metadata

import (
	"testing"
	"time"
)

func TestParseTTMLSyllableAndDuet(t *testing.T) {
	ttml := `<?xml version="1.0" encoding="UTF-8"?>
<tt xmlns="http://www.w3.org/ns/ttml" xmlns:ttm="http://www.w3.org/ns/ttml#metadata">
  <body>
    <div>
      <p begin="00:01.000" end="00:04.500" ttm:agent="v1">
        <span begin="00:01.000" end="00:01.800">Hello </span>
        <span begin="00:01.800" end="00:03.200">world</span>
        <span ttm:role="x-bg" begin="00:03.200" end="00:04.500">(yeah)</span>
        <span ttm:role="x-translation">你好世界</span>
        <span ttm:role="x-roman">ni hao shi jie</span>
      </p>
      <p begin="00:05.000" end="00:07.000" ttm:agent="v2">Second voice</p>
    </div>
  </body>
</tt>`
	l, ok := ParseLyrics("track.ttml", ttml)
	if !ok {
		t.Fatal("ParseLyrics(.ttml) = false, want true")
	}
	if !l.Metadata.Synced || len(l.Lines) != 3 {
		t.Fatalf("synced=%v len=%d, want true/3", l.Metadata.Synced, len(l.Lines))
	}
	main := l.Lines[0]
	if main.Text != "Hello world" || main.Voice != "v1" || main.Translation != "你好世界" || main.Romanization != "ni hao shi jie" {
		t.Errorf("main = %+v", main)
	}
	if len(main.Cues) != 2 || main.Cues[0].Position != 0 || main.Cues[0].EndPosition != 5 || main.Cues[1].Position != 6 || main.Cues[1].EndPosition != 11 {
		t.Errorf("cues = %+v", main.Cues)
	}
	bg := l.Lines[1]
	if !bg.Background || bg.Text != "(yeah)" || *bg.Start != 3200*time.Millisecond {
		t.Errorf("bg = %+v", bg)
	}
	v2 := l.Lines[2]
	if v2.Voice != "v2" || v2.Text != "Second voice" {
		t.Errorf("v2 = %+v", v2)
	}
}

func TestParseYRCAndMergeTranslations(t *testing.T) {
	yrc := `{"t":0,"c":[{"tx":"作词: 方文山"}]}
[12000,3000](12000,500,0)天(12500,500,0)青(13000,1000,0)色
[16000,2500](16000,1000,0)  等(17000,1500,0)烟雨`
	l, ok := ParseLyrics("track.yrc", yrc)
	if !ok || len(l.Lines) != 2 {
		t.Fatalf("ParseLyrics(.yrc) = %v, %+v", ok, l)
	}
	if l.Lines[0].Text != "天青色" || len(l.Lines[0].Cues) != 3 {
		t.Errorf("line0 = %+v", l.Lines[0])
	}
	if l.Lines[0].Cues[2].Start != 13*time.Second || *l.Lines[0].Cues[2].End != 14*time.Second {
		t.Errorf("cue2 = %+v", l.Lines[0].Cues[2])
	}
	// Leading whitespace trimmed without shifting cue offsets out of bounds.
	if l.Lines[1].Text != "等烟雨" || l.Lines[1].Cues[0].Position != 0 || l.Lines[1].Cues[0].EndPosition != 1 {
		t.Errorf("line1 = %+v", l.Lines[1])
	}
	tlyric, _ := ParseLyrics("t.lrc", "[00:12.05]Sky blue\n[00:16.00]Waiting for rain\n")
	merged := MergeLyricTranslations(l, tlyric, nil)
	if merged.Lines[0].Translation != "Sky blue" || merged.Lines[1].Translation != "Waiting for rain" {
		t.Errorf("merged translations = %+v", merged.Lines)
	}
}

func TestParseQRC(t *testing.T) {
	qrc := `<?xml version="1.0" encoding="utf-8"?>
<QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[ti:晴天]
[1000,2000]故事(1000,1000)的小黄花(2000,1000)
[3500,1500](Ooh)(3500,500) 晴天(4000,1000)"/></LyricInfo></QrcInfos>`
	l, ok := ParseLyrics("track.qrc", qrc)
	if !ok || len(l.Lines) != 2 {
		t.Fatalf("ParseLyrics(.qrc) = %v, %+v", ok, l)
	}
	if l.Metadata.Title != "晴天" || l.Lines[0].Text != "故事的小黄花" || len(l.Lines[0].Cues) != 2 {
		t.Errorf("qrc line0 = %+v", l.Lines[0])
	}
	if l.Lines[1].Text != "(Ooh) 晴天" || len(l.Lines[1].Cues) != 2 || l.Lines[1].Cues[0].Position != 0 || l.Lines[1].Cues[0].EndPosition != 5 {
		t.Errorf("qrc line1 = %+v", l.Lines[1])
	}
}

func TestBilingualLRCMergeAndOffsetYRCQRC(t *testing.T) {
	// Same-timestamp translation line in bilingual .lrc merges into primary line's Translation,
	// and the last word's cue.End skips the same-timestamp translation line to reach the next line (4s).
	lrc := "[00:01.00]<00:01.00>Hello <00:01.50>world\n[00:01.00]你好世界\n[00:04.00]Привет мир\n[00:04.00]你好世界\n"
	parsed, ok := ParseLyrics("bilingual.lrc", lrc)
	if !ok {
		t.Fatal("ParseLyrics(bilingual.lrc) = false")
	}
	if len(parsed.Lines) != 2 {
		t.Fatalf("got %d lines, want 2 (bilingual merged): %+v", len(parsed.Lines), parsed.Lines)
	}
	if parsed.Lines[0].Text != "Hello world" || parsed.Lines[0].Translation != "你好世界" || len(parsed.Lines[0].Cues) != 2 {
		t.Fatalf("line0 = %+v, want merged translation preserving cues", parsed.Lines[0])
	}
	if parsed.Lines[0].Cues[1].End == nil || *parsed.Lines[0].Cues[1].End != 4*time.Second {
		t.Fatalf("last cue End = %v, want 4s (must not invert to same-timestamp translation)", parsed.Lines[0].Cues[1].End)
	}
	if parsed.Lines[1].Text != "Привет мир" || parsed.Lines[1].Translation != "你好世界" {
		t.Fatalf("Cyrillic+Chinese bilingual pair not merged: %+v", parsed.Lines[1])
	}

	// Trailing closing word tag preserves exact last-word End even when followed by bilingual translation.
	lrcClosed := "[00:01.00]<00:01.00>Hello <00:01.50>world<00:02.20>\n[00:01.00]你好世界\n[00:05.00]Next\n"
	closed, ok := ParseLyrics("closed.lrc", lrcClosed)
	if !ok || len(closed.Lines) != 2 || closed.Lines[0].Cues[1].End == nil || *closed.Lines[0].Cues[1].End != 2200*time.Millisecond {
		t.Fatalf("closed trailing tag End = %+v, want 2200ms", closed)
	}

	// QRC [offset:500] shifts line and word cue timestamps earlier by 500ms (LRC convention) and sorts lines.
	qrc := "[offset:500]\n[3000,1000]Second(3000,1000)\n[1000,1000]First(1000,1000)\n"
	ql, ok := ParseQRC(qrc)
	if !ok || len(ql.Lines) != 2 {
		t.Fatalf("ParseQRC(offset) = %v, %+v", ok, ql)
	}
	if ql.Lines[0].Text != "First" || *ql.Lines[0].Start != 500*time.Millisecond || ql.Lines[0].Cues[0].Start != 500*time.Millisecond {
		t.Fatalf("qrc shifted line0 = %+v, want First @ 500ms", ql.Lines[0])
	}

	// YRC [offset:500] shifts timestamps earlier by 500ms and clamps at 0.
	yrc := "[offset:500]\n[300,1000](300,500,0)Hi\n[2000,1000](2000,500,0)There\n"
	yl, ok := ParseYRC(yrc)
	if !ok || len(yl.Lines) != 2 {
		t.Fatalf("ParseYRC(offset) = %v, %+v", ok, yl)
	}
	if *yl.Lines[0].Start != 0 || yl.Lines[0].Cues[0].Start != 0 {
		t.Fatalf("yrc clamped line0 = %+v, want 0ms", yl.Lines[0])
	}
	if *yl.Lines[1].Start != 1500*time.Millisecond || yl.Lines[1].Cues[0].Start != 1500*time.Millisecond {
		t.Fatalf("yrc shifted line1 = %+v, want 1500ms", yl.Lines[1])
	}
}

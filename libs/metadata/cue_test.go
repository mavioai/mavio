package metadata

import (
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestParseCueSingleFileUTF8(t *testing.T) {
	raw := `REM GENRE Mandopop
REM DATE 2003
REM DISCID 8B0A3E0B
REM DISCNUMBER 1
REM TOTALDISCS 1
CATALOG 0123456789012
PERFORMER "周杰伦"
TITLE "叶惠美"
FILE "Jay Chou - Ye Hui Mei.flac" WAVE
  TRACK 01 AUDIO
    TITLE "以父之名"
    PERFORMER "周杰伦"
    ISRC TWK970300401
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "懦夫"
    INDEX 00 05:39:15
    INDEX 01 05:42:00
  TRACK 03 AUDIO
    TITLE "晴天"
    INDEX 01 09:20:37
`
	sheet, err := ParseCue([]byte(raw))
	if err != nil {
		t.Fatalf("ParseCue() error = %v", err)
	}
	if sheet.Title != "叶惠美" || sheet.Performer != "周杰伦" || sheet.Date != "2003" || sheet.Genre != "Mandopop" {
		t.Errorf("header = %+v", sheet)
	}
	if sheet.Catalog != "0123456789012" || sheet.DiscNumber != 1 || sheet.TotalDiscs != 1 {
		t.Errorf("catalog/disc = %q %d/%d", sheet.Catalog, sheet.DiscNumber, sheet.TotalDiscs)
	}
	if !sheet.ReferencesFile("jay chou - ye hui mei.flac") {
		t.Errorf("ReferencesFile() = false, want true")
	}
	if len(sheet.Tracks) != 3 {
		t.Fatalf("len(Tracks) = %d, want 3", len(sheet.Tracks))
	}
	// Track 1 ends at Track 2's INDEX 00 (05:39:15 = 339.200s).
	wantEnd1 := 5*time.Minute + 39*time.Second + 200*time.Millisecond
	if sheet.Tracks[0].Start != 0 || sheet.Tracks[0].End != wantEnd1 {
		t.Errorf("track 1 = [%v, %v], want [0, %v]", sheet.Tracks[0].Start, sheet.Tracks[0].End, wantEnd1)
	}
	if sheet.Tracks[0].ISRC != "TWK970300401" {
		t.Errorf("track 1 ISRC = %q, want TWK970300401", sheet.Tracks[0].ISRC)
	}
	// Track 2 inherits album PERFORMER and starts at 05:42:00.
	if sheet.Tracks[1].Performer != "周杰伦" {
		t.Errorf("track 2 Performer = %q, want 周杰伦", sheet.Tracks[1].Performer)
	}
	wantStart2 := 5*time.Minute + 42*time.Second
	if sheet.Tracks[1].Start != wantStart2 {
		t.Errorf("track 2 Start = %v, want %v", sheet.Tracks[1].Start, wantStart2)
	}
	// Last track has End == 0 and TrackDuration uses fileDuration.
	if sheet.Tracks[2].End != 0 {
		t.Errorf("track 3 End = %v, want 0", sheet.Tracks[2].End)
	}
	fileDur := 13*time.Minute + 50*time.Second
	gotDur := sheet.TrackDuration(2, fileDur)
	if gotDur <= 4*time.Minute || gotDur >= 5*time.Minute {
		t.Errorf("TrackDuration(2) = %v, want ~4m29.5s", gotDur)
	}
}

func TestParseCueEncodings(t *testing.T) {
	utf8GBK := `PERFORMER "王菲"
TITLE "寓言"
FILE "Faye Wong.ape" WAVE
  TRACK 01 AUDIO
    TITLE "寒武纪"
    INDEX 01 00:00:00
`
	gbkBytes, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(utf8GBK))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := ParseCue(gbkBytes)
	if err != nil {
		t.Fatalf("ParseCue(GB18030) error = %v", err)
	}
	if sheet.Performer != "王菲" || sheet.Title != "寓言" || sheet.Tracks[0].Title != "寒武纪" {
		t.Errorf("GB18030 decoded = %+v, track0 = %+v", sheet, sheet.Tracks[0])
	}

	utf8SJIS := `PERFORMER "宇多田ヒカル"
TITLE "First Love"
FILE "First Love.flac" WAVE
  TRACK 01 AUDIO
    TITLE "自動巻きの時計"
    INDEX 01 00:00:00
`
	sjisBytes, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(utf8SJIS))
	if err != nil {
		t.Fatal(err)
	}
	sheetJP, err := ParseCue(sjisBytes)
	if err != nil {
		t.Fatalf("ParseCue(Shift-JIS) error = %v", err)
	}
	if sheetJP.Performer != "宇多田ヒカル" || sheetJP.Tracks[0].Title != "自動巻きの時計" {
		t.Errorf("Shift-JIS decoded = %+v, track0 = %+v", sheetJP, sheetJP.Tracks[0])
	}
}

func TestParseCueMultiFile(t *testing.T) {
	raw := `PERFORMER "Artist"
TITLE "Album"
FILE "01 - Track One.flac" WAVE
  TRACK 01 AUDIO
    TITLE "Track One"
    INDEX 01 00:00:00
FILE "02 - Track Two.flac" WAVE
  TRACK 02 AUDIO
    TITLE "Track Two"
    INDEX 01 00:00:00
`
	sheet, err := ParseCue([]byte(raw))
	if err != nil {
		t.Fatalf("ParseCue(multi-file) error = %v", err)
	}
	if len(sheet.Files) != 2 || len(sheet.Tracks) != 2 {
		t.Fatalf("files=%d tracks=%d, want 2/2", len(sheet.Files), len(sheet.Tracks))
	}
	if sheet.Tracks[0].End != 0 || sheet.Tracks[1].End != 0 {
		t.Errorf("multi-file tracks should have End=0, got %v / %v", sheet.Tracks[0].End, sheet.Tracks[1].End)
	}
	if sheet.Tracks[0].File != "01 - Track One.flac" || sheet.Tracks[1].File != "02 - Track Two.flac" {
		t.Errorf("track files = %q / %q", sheet.Tracks[0].File, sheet.Tracks[1].File)
	}
}

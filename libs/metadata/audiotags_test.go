package metadata

import (
	"bytes"
	"context"
	"testing"
)

func minimalFLAC() []byte {
	out := []byte("fLaC")
	out = append(out, 0x00, 0x00, 0x00, 0x22)
	si := make([]byte, 34)
	si[0] = 0x10
	si[2] = 0x10
	si[10] = 0x0A
	si[11] = 0xC4
	si[12] = 0x42
	si[13] = 0xF0
	si[17] = 44
	out = append(out, si...)
	out = append(out, 0x81, 0x00, 0x00, 0x10)
	out = append(out, make([]byte, 16)...)
	return out
}

func TestAudioTagsRoundTrip(t *testing.T) {
	ctx := context.Background()
	flac := minimalFLAC()

	title := "晴天"
	artist := "周杰伦"
	album := "叶惠美"
	albumArtist := "周杰伦"
	track := uint32(3)
	trackTotal := uint32(11)
	year := uint32(2003)
	isrc := "TWK970300403"
	mbRec := "11111111-2222-3333-4444-555555555555"

	written, err := WriteAudioTags(ctx, "03.flac", flac, AudioTagPatch{
		Title:                  &title,
		Artist:                 &artist,
		Album:                  &album,
		AlbumArtist:            &albumArtist,
		TrackNumber:            &track,
		TrackTotal:             &trackTotal,
		Year:                   &year,
		ISRC:                   &isrc,
		MusicBrainzRecordingID: &mbRec,
	})
	if err != nil {
		t.Fatalf("WriteAudioTags() error = %v", err)
	}

	got, err := ReadAudioTagsHeader(ctx, "03.flac", bytes.NewReader(written), 64*1024)
	if err != nil {
		t.Fatalf("ReadAudioTagsHeader() error = %v", err)
	}
	if got.Title != title || got.Artist != artist || got.Album != album || got.AlbumArtist != albumArtist {
		t.Errorf("core tags = %+v", got)
	}
	if got.TrackNumber != 3 || got.TrackTotal != 11 || got.Year != 2003 {
		t.Errorf("numbers = track %d/%d year %d", got.TrackNumber, got.TrackTotal, got.Year)
	}
	if got.ISRC != isrc || got.MusicBrainzRecordingID != mbRec {
		t.Errorf("ids = ISRC %q MB %q", got.ISRC, got.MusicBrainzRecordingID)
	}
	if got.SampleRate != 44100 || got.BitDepth != 16 || got.Channels != 2 || got.FileType != "flac" {
		t.Errorf("stream props = %dHz %dbit %dch %s", got.SampleRate, got.BitDepth, got.Channels, got.FileType)
	}
	_, _, hasPic, err := ExtractAudioCover(ctx, "03.flac", written)
	if err != nil || hasPic {
		t.Errorf("ExtractAudioCover() = hasPic=%v err=%v, want false/nil", hasPic, err)
	}
}

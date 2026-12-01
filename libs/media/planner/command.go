package planner

import (
	"strconv"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// HLSOutput names the files of an HLS transcode.
type HLSOutput struct {
	// Playlist is the media playlist path ffmpeg writes.
	Playlist string
	// Segments is the segment path pattern, e.g. "/tmp/x/seg%d.mp4".
	Segments string
	// Init is the fMP4 initialization segment's file name, relative to
	// the playlist.
	Init string
	// StartNumber is the number of the first segment written, for
	// transcodes that start at a seek position.
	StartNumber int
	// KeyframeChunks cuts copied video at every keyframe instead of after
	// each segment length, so that each file holds one group of pictures
	// and is numbered by its keyframe whatever position the transcode
	// started at; segments are then made of consecutive files.
	KeyframeChunks bool
	// Subtitles are embedded text streams of the source written alongside
	// the segments, each as one WebVTT file that grows as the transcode
	// reads on, with the segments' timestamps.
	Subtitles []SubtitleOutput
}

// SubtitleOutput is an embedded subtitle stream written as WebVTT.
type SubtitleOutput struct {
	Stream *core.MediaStream
	Path   string
}

func (p *Planner) commonArgs() []string {
	return []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
}

// videoArgs returns the video codec, filter and bitstream options.
func (p *Planner) videoArgs(j *Job, keyframes bool) []string {
	if j.Video == nil || !j.isVideo() {
		return nil
	}
	encoder := p.VideoEncoder(j)
	if encoder == Copy {
		args := []string{"-codec:v:0", Copy}
		args = append(args, p.BitstreamArgs(j, core.StreamVideo)...)
		return append(args, p.copyTagArgs(j)...)
	}
	args := []string{"-codec:v:0", encoder}
	args = append(args, p.videoQualityArgs(j, encoder)...)
	if keyframes {
		args = append(args, p.keyframeArgs(j, encoder)...)
	}
	g := p.VideoFilters(j, encoder)
	subInput, subIndex := 0, 0
	if j.Subtitle != nil {
		subIndex = inFileIndex(j.Source, j.Subtitle)
		if p.externalSubtitleInput(j) {
			subInput = 1
		}
	}
	return append(args, g.Args(inFileIndex(j.Source, j.Video), subInput, subIndex)...)
}

// copyTagArgs tags copied video: Dolby Vision sample entries when the
// client takes Dolby Vision and the stream keeps it, which needs ffmpeg's
// experimental mode, and hvc1 rather than hev1 for other HEVC.
func (p *Planner) copyTagArgs(j *Job) []string {
	v := j.Video
	dv := IsDOVI(v) && containsFold(j.requestedRangeTypes(v.Codec), string(core.RangeTypeDOVI)) && !p.DOVIRemoved(j)
	switch {
	case isH265(v) && dv:
		return []string{"-tag:v:0", DolbyVisionHEVCTag(v), "-strict", "-2"}
	case isAV1(v) && dv:
		return []string{"-tag:v:0", "dav1", "-strict", "-2"}
	case isH265(v):
		return []string{"-tag:v:0", "hvc1"}
	}
	return nil
}

// DolbyVisionHEVCTag returns the sample entry tag of copied Dolby Vision
// HEVC: hvc1 for profile 8, whose base layer plays without Dolby Vision,
// dvh1 for the others.
func DolbyVisionHEVCTag(st *core.MediaStream) string {
	if st.DolbyVision != nil && st.DolbyVision.Profile == 8 {
		return "hvc1"
	}
	return "dvh1"
}

// streamArgs returns the maps and stream options shared by all outputs.
func (p *Planner) streamArgs(j *Job, keyframes bool, segmentContainer string) []string {
	var args []string
	g := VideoGraph{}
	if j.Video != nil && j.isVideo() && p.VideoEncoder(j) != Copy {
		g = p.VideoFilters(j, p.VideoEncoder(j))
	}
	maps := p.MapArgs(j, j.Video != nil)
	if len(g.Overlay) > 0 {
		// The complex graph feeds the video; the plain map would add it
		// again.
		maps = dropVideoMap(maps)
	}
	args = append(args, maps...)
	args = append(args, "-map_metadata", "-1", "-map_chapters", "-1")
	if p.Options.Threads > 0 {
		args = append(args, "-threads", strconv.Itoa(p.Options.Threads))
	}
	if len(p.hwDecodeArgs(j)) > 0 {
		// Hardware frames must not meet an automatically inserted software
		// scaler when the resolution changes.
		args = append(args, "-noautoscale")
	}
	args = append(args, p.videoArgs(j, keyframes)...)
	if j.Audio == nil {
		return args
	}
	encoder := p.AudioEncoder(j)
	if j.AudioCodec == Copy {
		encoder = Copy
	}
	args = append(args, p.audioArgs(j, encoder)...)
	var filters []string
	if encoder == Copy {
		filters = p.audioBitstreamFilters(j, segmentContainer, j.inputContainer())
	}
	if segmentContainer == "mp4" {
		// fMP4 segments time each track by its tfdt, an unsigned field
		// that Media3 rejects when negative; audio that starts before
		// zero, as encoder priming and the priming of AAC in MP4 sources
		// do, is shifted to zero, and plays that much late.
		filters = append(filters, `setts=ts=TS-min(STARTPTS\,0)`)
	}
	if len(filters) > 0 {
		args = append(args, "-bsf:a", strings.Join(filters, ","))
	}
	return args
}

func dropVideoMap(maps []string) []string {
	if len(maps) >= 2 && maps[0] == "-map" {
		return maps[2:]
	}
	return maps
}

// HLSArgs returns the ffmpeg arguments writing the job as HLS segments.
// Segments are fMP4 (CMAF) unless the job asks for MPEG-TS. Their
// timestamps are the source's from where it starts, as ffmpeg times
// extracted subtitles: they continue from the start position so that
// seeking transcodes line up with the playlist, and the video's may be
// negative (-avoid_negative_ts disabled) rather than shifting the output
// by the delay of reordered frames. Audio in fMP4 starts at zero at the
// earliest (streamArgs).
func (p *Planner) HLSArgs(j *Job, out HLSOutput) []string {
	seg := j.SegmentContainer
	if seg == "" {
		seg = "mp4"
	}
	length := j.SegmentLength
	if length <= 0 {
		length = 6 * time.Second
	}
	// ffmpeg reads the keys of its supervisor from stdin, which pause,
	// resume and end it: unlike other commands, it runs without -nostdin.
	args := []string{"-hide_banner", "-loglevel", "error"}
	args = append(args, p.inputArgs(j)...)
	args = append(args, p.streamArgs(j, true, seg)...)
	if j.Start > 0 {
		args = append(args, "-output_ts_offset", formatSeconds(j.Start))
	}
	args = append(args, "-avoid_negative_ts", "disabled")
	if j.padsAudio() {
		args = append(args, "-shortest")
	}
	hlsTime := formatSeconds(length)
	if out.KeyframeChunks {
		// Shorter than any group of pictures: every keyframe cuts.
		hlsTime = "0.001"
	}
	// Segments appear under their names once complete, and replace older
	// copies without truncating them for readers.
	args = append(args, "-max_muxing_queue_size", "2048", "-f", "hls", "-max_delay", "5000000",
		"-hls_time", hlsTime, "-hls_flags", "temp_file", "-hls_list_size", "0", "-hls_playlist_type", "vod",
		"-start_number", strconv.Itoa(out.StartNumber))
	if seg == "mp4" {
		init := out.Init
		if init == "" {
			init = "init.mp4"
		}
		args = append(args, "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", init)
		if j.Video != nil && j.isVideo() {
			// frag_discont writes each track's first timestamp into the
			// fragments; without a sidx ffmpeg leaves the presentation
			// times of open-GOP boundaries as they are.
			args = append(args, "-hls_segment_options", "movflags=+frag_discont+skip_sidx")
		}
	} else {
		args = append(args, "-hls_segment_type", "mpegts")
	}
	args = append(args, "-hls_segment_filename", out.Segments, "-y", out.Playlist)
	for _, s := range out.Subtitles {
		// Each cue is written out as soon as it is read.
		args = append(args, "-map", "0:"+strconv.Itoa(inFileIndex(j.Source, s.Stream)), "-c:s", "webvtt", "-flush_packets", "1")
		if j.Start > 0 {
			args = append(args, "-output_ts_offset", formatSeconds(j.Start))
		}
		args = append(args, "-f", "webvtt", "-y", s.Path)
	}
	return args
}

// ProgressiveArgs returns the ffmpeg arguments writing a video job as one
// progressive file or stream; MP4 output is fragmented so that it can be
// streamed while written.
func (p *Planner) ProgressiveArgs(j *Job, output string) []string {
	if !j.isVideo() {
		return append(p.commonArgs(), p.ProgressiveAudioArgs(j, output)...)
	}
	args := p.commonArgs()
	args = append(args, p.inputArgs(j)...)
	args = append(args, p.streamArgs(j, false, "")...)
	switch j.Container {
	case "mp4", "m4v", "mov":
		args = append(args, "-movflags", "frag_keyframe+empty_moov+delay_moov", "-f", "mp4")
	case "mkv":
		args = append(args, "-f", "matroska")
	case "ts":
		args = append(args, "-f", "mpegts")
	case "":
	default:
		args = append(args, "-f", j.Container)
	}
	return append(args, "-y", output)
}

func formatSeconds(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', -1, 64) }

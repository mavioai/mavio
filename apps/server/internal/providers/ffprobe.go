package providers

import (
	"context"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/media/disc"
	"github.com/mavioai/mavio/libs/media/probe"
)

// FFprobe probes media files with ffprobe as a library.Prober.
type FFprobe struct {
	Prober *probe.Prober
	Disc   *disc.Resolver
}

// Probe probes a media file, with its chapters: a local one by its path,
// and others through their URL, read as little as ffprobe can.
func (f FFprobe) Probe(ctx context.Context, m library.MediaFile, audio bool) (library.ProbeResult, error) {
	req := probe.Request{Path: m.Local, Audio: audio, Chapters: true}
	if m.Remote() {
		req.Path, req.Remote = m.URL, true
	}
	r, err := f.Prober.Probe(ctx, req)
	if err != nil {
		return library.ProbeResult{}, err
	}
	src := withAttachments(r)
	if f.Disc != nil && disc.IsISO(m.Path) {
		enrichFromDisc(&src, f.Disc.CachedLayout(m.Path), m.Path)
	}
	return library.ProbeResult{Source: src, Tags: r.Metadata, ContainerTitle: r.ContainerTitle}, nil
}

func enrichFromDisc(src *core.MediaSource, layout *disc.Layout, p string) {
	if layout == nil {
		return
	}
	_, titleID := disc.SplitPath(p)
	title := layout.TitleByID(titleID)
	if title == nil {
		return
	}
	if title.Container != "" {
		src.Container = title.Container
	}
	if src.Size == 0 && title.Size > 0 {
		src.Size = title.Size
	}
	if src.Duration == 0 && title.Duration > 0 {
		src.Duration = title.Duration
	}
	if len(src.Chapters) == 0 && len(title.Chapters) > 0 {
		src.Chapters = make([]core.Chapter, len(title.Chapters))
		for i, ch := range title.Chapters {
			src.Chapters[i] = core.Chapter{Start: ch.Start, Title: ch.Title}
		}
	}
	if len(title.StreamLangs) > 0 {
		var audioLangs, subLangs []string
		for _, sl := range title.StreamLangs {
			switch sl.Kind {
			case "audio":
				audioLangs = append(audioLangs, sl.Language)
			case "subtitle":
				subLangs = append(subLangs, sl.Language)
			}
		}
		ai, si := 0, 0
		for i := range src.Streams {
			switch src.Streams[i].Kind {
			case core.StreamAudio:
				if src.Streams[i].Language == "" && ai < len(audioLangs) {
					src.Streams[i].Language = audioLangs[ai]
				}
				ai++
			case core.StreamSubtitle:
				if src.Streams[i].Language == "" && si < len(subLangs) {
					src.Streams[i].Language = subLangs[si]
				}
				si++
			}
		}
	}
}

// ProbeURL probes the media at an http(s) URL, with its chapters.
func (f FFprobe) ProbeURL(ctx context.Context, url string, audio bool) (core.MediaSource, error) {
	r, err := f.Prober.Probe(ctx, probe.Request{Path: url, Audio: audio, Remote: true, Chapters: true})
	if err != nil {
		return core.MediaSource{}, err
	}
	return withAttachments(r), nil
}

// withAttachments returns the probed source with its attached files.
func withAttachments(r probe.Result) core.MediaSource {
	// Attached files, such as the fonts of ASS subtitles, are streams too;
	// attached pictures are cover art, not files.
	for _, a := range r.Attachments {
		if a.FileName == "" && a.MimeType == "" {
			continue
		}
		r.Source.Streams = append(r.Source.Streams, core.MediaStream{
			Index: a.Index, Kind: core.StreamAttachment, Codec: a.Codec, Title: a.FileName, MimeType: a.MimeType,
		})
	}
	return r.Source
}

var _ library.URLProber = FFprobe{}

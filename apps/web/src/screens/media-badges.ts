// The badges of a source's video and sound, as the details and the
// television's player show them: its resolution, dynamic range and surround.
import { type MediaSource, type MediaStream, StreamKind, VideoRange } from "@mavio/proto/mavio/library/v1/media_pb";

/** The resolution of a source's first video stream, as "4K" or "1080p". */
export function resolutionOf(source?: MediaSource): string | undefined {
  const v = videoOf(source);
  if (!v?.height) return undefined;
  if (v.width >= 3200 || v.height >= 2000) return "4K";
  if (v.width >= 1800 || v.height >= 1000) return "1080p";
  if (v.width >= 1200 || v.height >= 700) return "720p";
  return `${v.height}p`;
}

/** A source's first video stream. */
export function videoOf(source?: MediaSource): MediaStream | undefined {
  return source?.streams.find((s) => s.kind === StreamKind.VIDEO);
}

const rangeNames: Partial<Record<VideoRange, string>> = {
  [VideoRange.HDR10]: "HDR10",
  [VideoRange.HDR10_PLUS]: "HDR10+",
  [VideoRange.HLG]: "HLG",
  [VideoRange.DOLBY_VISION]: "Dolby Vision",
};

/** The dynamic range of a source's video when it is HDR. */
export function rangeOf(source?: MediaSource): string | undefined {
  const v = videoOf(source);
  return v ? rangeNames[v.range] : undefined;
}

/** The most channels of a source's audio, as "5.1" or "7.1", when it is surround. */
export function surroundOf(source?: MediaSource): string | undefined {
  const most = Math.max(0, ...(source?.streams.filter((s) => s.kind === StreamKind.AUDIO).map((s) => s.channels) ?? []));
  return most >= 8 ? "7.1" : most >= 6 ? "5.1" : undefined;
}

// Hot comment interlude overlay modeled directly on mygo-music/internal/app/ui_quiet.go:
// During silent intros, interludes, or outros (>= 8s without singing) — or throughout
// instrumental tracks without lyrics — the lyrics dim and a top-liked comment floats
// gently into view, rotating every ~10s and opening the Comments tab on click.
import { durationMs as pbDurationMs } from "@bufbuild/protobuf/wkt";
import { sizedMusicCover } from "@mavio/client-ts";
import type { LyricLine } from "@mavio/proto/mavio/library/v1/item_pb";
import type { OnlineTrackComment } from "@mavio/proto/mavio/music/v1/music_pb";

import { t } from "../i18n.ts";
import { Artwork } from "../ui.tsx";

const QUIET_LEAST_MS = 8_000;
const QUIET_LEAD_MS = 1_200;
const QUIET_TAIL_MS = 1_000;
const QUIET_SLOT_MS = 10_000;
const QUIET_MAX_CHARS = 140;

interface QuietSpan {
  from: number;
  to: number;
}

function findQuietSpans(lines: LyricLine[], durationMs: number): QuietSpan[] {
  if (durationMs < QUIET_LEAST_MS) return [];
  if (lines.length === 0) {
    return [{ from: 0, to: durationMs }];
  }
  const timed = lines
    .map((l) => ({
      at: l.start ? pbDurationMs(l.start) : -1,
      end: l.cues.length > 0 && l.cues[l.cues.length - 1]?.end ? pbDurationMs(l.cues[l.cues.length - 1]!.end!) : -1,
    }))
    .filter((x) => x.at >= 0);
  if (timed.length === 0) return [];

  const spans: QuietSpan[] = [];
  // Intro before first sung line.
  if (timed[0]!.at >= QUIET_LEAST_MS) {
    spans.push({ from: 0, to: timed[0]!.at });
  }
  // Interludes between lines.
  for (let i = 0; i + 1 < timed.length; i++) {
    const cur = timed[i]!;
    const next = timed[i + 1]!;
    const curEnd = cur.end > cur.at ? cur.end : cur.at + 3_500;
    if (next.at - curEnd >= QUIET_LEAST_MS) {
      spans.push({ from: curEnd, to: next.at });
    }
  }
  // Outro after final line.
  const last = timed[timed.length - 1]!;
  const lastEnd = last.end > last.at ? last.end : last.at + 4_000;
  if (durationMs - lastEnd >= QUIET_LEAST_MS) {
    spans.push({ from: lastEnd, to: durationMs });
  }
  return spans;
}

export function activeQuietComment(
  lines: LyricLine[],
  lyricsLoaded: boolean,
  durationMs: number,
  positionMs: number,
  comments: OnlineTrackComment[] | undefined,
): OnlineTrackComment | null {
  if (!comments || comments.length === 0 || durationMs < QUIET_LEAST_MS) return null;
  if (lines.length === 0 && !lyricsLoaded) return null;

  const hot = comments
    .filter((c) => {
      const text = c.text.trim();
      return text.length > 0 && Array.from(text).length <= QUIET_MAX_CHARS && (c.hot || c.likes > 0);
    })
    .sort((a, b) => b.likes - a.likes)
    .slice(0, 10);
  if (hot.length === 0) return null;

  const spans = findQuietSpans(lines, durationMs);
  let shownBefore = 0;
  for (const sp of spans) {
    const from = sp.from + QUIET_LEAD_MS;
    const to = sp.to - QUIET_TAIL_MS;
    if (to <= from) continue;
    if (positionMs < from) return null;
    const slots = Math.max(1, Math.floor((to - from + QUIET_SLOT_MS / 2) / QUIET_SLOT_MS));
    const each = (to - from) / slots;
    if (positionMs < to) {
      const slot = Math.min(slots - 1, Math.floor((positionMs - from) / each));
      return hot[(shownBefore + slot) % hot.length] ?? null;
    }
    shownBefore += slots;
  }
  return null;
}

function formatCompactCount(n: number): string {
  if (n >= 100_000_000) return `${(n / 100_000_000).toFixed(1)}亿`;
  if (n >= 10_000) return `${(n / 10_000).toFixed(1)}万`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

export function QuietHotCommentCard({
  comment,
  centered = false,
  onClick,
}: {
  comment: OnlineTrackComment | null;
  centered?: boolean;
  onClick: () => void;
}) {
  if (!comment) return null;
  return (
    <div
      className={
        centered
          ? "pointer-events-none absolute inset-0 z-20 flex items-center justify-center px-8"
          : "pointer-events-none absolute inset-x-0 top-[18%] z-20 pr-6"
      }
    >
      <button
        key={comment.id}
        type="button"
        onClick={onClick}
        className={`pointer-events-auto group flex flex-col items-start gap-3.5 rounded-2xl px-4 py-4 text-left transition-all duration-500 hover:bg-white/[0.06] ${
          centered ? "max-w-[700px]" : "w-full"
        }`}
        style={{ animation: "mavio-quiet-rise 600ms cubic-bezier(0.22, 1, 0.36, 1) both" }}
      >
        <div className="flex items-center gap-1.5 text-[12.5px] font-bold tracking-[0.06em] text-white/50">
          <svg viewBox="0 0 20 20" fill="currentColor" className="size-3.5">
            <path d="M3 4.75A1.75 1.75 0 0 1 4.75 3h10.5A1.75 1.75 0 0 1 17 4.75v7.5A1.75 1.75 0 0 1 15.25 14H8.62l-3.28 2.62A.75.75 0 0 1 4.12 16v-2H4.75A1.75 1.75 0 0 1 3 12.25v-7.5Z" />
          </svg>
          <span>{t("music.hotComments")}</span>
        </div>

        <p
          className={`line-clamp-6 leading-[1.5] font-semibold text-white/92 ${
            centered ? "text-[24px] sm:text-[30px]" : "text-[20px] sm:text-[22px]"
          }`}
        >
          {comment.text}
        </p>

        <div className="flex items-center gap-2 text-[13px] text-white/60">
          <Artwork
            src={sizedMusicCover(comment.avatarUrl, 64)}
            alt={comment.author}
            icon="profile"
            className="size-[22px] shrink-0 rounded-full"
          />
          <span className="truncate">{comment.author}</span>
          {comment.likes > 0 && (
            <span className="ml-1.5 inline-flex items-center gap-1 text-[12px] text-white/45 tabular-nums">
              <span>♥</span>
              <span>{formatCompactCount(comment.likes)}</span>
            </span>
          )}
        </div>
      </button>

      <style>{`@keyframes mavio-quiet-rise{from{opacity:0;transform:translate3d(0,18px,0)}to{opacity:1;transform:translate3d(0,0,0)}}`}</style>
    </div>
  );
}

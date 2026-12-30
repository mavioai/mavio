// Borderless oversized lyrics stream & 60fps word-by-word karaoke sweep
// extracted from full-player.tsx for clean modular separation.
import { durationMs as pbDurationMs } from "@bufbuild/protobuf/wkt";
import { lyricLineAt, useLyrics } from "@mavio/client-ts";
import type { LyricLine } from "@mavio/proto/mavio/library/v1/item_pb";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { usePrefs } from "../prefs.ts";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";
import { OverlayScrollArea } from "./overlay-scroll.tsx";

/**
 * Borderless oversized lyrics stream (mygo-music lyricsPane + timedLines):
 * - 30px font-extrabold lines floating directly on the ambient backdrop,
 * - Smooth per-word alpha interpolation (0.38 -> 1.0) on word-timed karaoke lines,
 * - Auto-hiding overlay scrollbar revealed only when the user manually scrolls,
 * - Pauses auto-scroll when scrolling manually (with a quick snap-back button).
 */
export function BorderlessLyricsPane({
  positionMs,
  onSeek,
  offsetMs = 0,
  chromeVisible = false,
  onAdjustOffset,
  onResetOffset,
}: {
  positionMs: number;
  onSeek: (ms: number) => void;
  offsetMs?: number;
  chromeVisible?: boolean;
  onAdjustOffset?: (deltaMs: number) => void;
  onResetOffset?: () => void;
}) {
  const { server, current, onlineMeta, resolving, lyricsLoading, playing, getLivePositionMs } = useMusicPlayer();
  const mp = usePrefs().music;
  const isOnline = isOnlineTrackId(current?.id);
  const q = useLyrics(server!, current?.id ?? "", !!server && !!current && !isOnline);
  const scrollRef = useRef<HTMLDivElement>(null);
  const activeRef = useRef<HTMLButtonElement>(null);
  const suppressAutoScrollRef = useRef(0);
  const offsetRef = useRef(offsetMs);
  offsetRef.current = offsetMs;
  const [userScrolling, setUserScrolling] = useState(false);
  const scrollReleaseTimerRef = useRef<number | null>(null);

  const effectivePosMs = Math.max(0, positionMs + offsetMs);
  const getLiveLyricsPositionMs = useCallback(
    () => Math.max(0, getLivePositionMs() + offsetRef.current),
    [getLivePositionMs],
  );

  const lyricsData = isOnline && current ? onlineMeta[current.id]?.lyrics : q.data;
  const lines = lyricsData?.lines ?? [];
  const activeIdx = lyricsData?.synced ? lyricLineAt(lines, effectivePosMs) : -1;

  const scrollToActive = useCallback((behavior: ScrollBehavior = "smooth") => {
    const container = scrollRef.current;
    const el = activeRef.current;
    if (!container || !el) return;
    suppressAutoScrollRef.current = performance.now() + 750;
    const targetTop = el.offsetTop - container.clientHeight * 0.3;
    container.scrollTo({ top: Math.max(0, targetTop), behavior });
  }, []);

  // Reset manual scroll lock on track change.
  useEffect(() => {
    setUserScrolling(false);
    if (scrollReleaseTimerRef.current) window.clearTimeout(scrollReleaseTimerRef.current);
  }, [current?.id]);

  // Scroll active line to ~30% down the scroll viewport unless the user is manually browsing lyrics.
  useEffect(() => {
    if (userScrolling) return;
    scrollToActive("smooth");
  }, [activeIdx, scrollToActive, userScrolling]);

  useEffect(() => {
    return () => {
      if (scrollReleaseTimerRef.current) window.clearTimeout(scrollReleaseTimerRef.current);
    };
  }, []);

  const markManualScroll = () => {
    setUserScrolling(true);
    if (scrollReleaseTimerRef.current) window.clearTimeout(scrollReleaseTimerRef.current);
    scrollReleaseTimerRef.current = window.setTimeout(() => setUserScrolling(false), 4500);
  };

  if (isOnline ? (resolving || lyricsLoading) && !lyricsData : q.isPending) {
    return (
      <div className="flex flex-1 flex-col gap-5 py-12">
        {[72, 54, 84, 48, 66].map((w, idx) => (
          <div key={idx} className="h-8 animate-pulse rounded-xl bg-white/10" style={{ width: `${w}%` }} />
        ))}
      </div>
    );
  }

  if (!lyricsData || lines.length === 0) {
    return (
      <div className="relative flex flex-1 items-center justify-center px-6 text-center">
        <p className="text-2xl font-bold text-white/40">{t("music.noLyrics")}</p>
      </div>
    );
  }

  const fontSizeClass =
    mp.lyricsSize === "small"
      ? "text-[22px] sm:text-[24px]"
      : mp.lyricsSize === "large"
        ? "text-[30px] sm:text-[34px]"
        : "text-[26px] sm:text-[30px]";

  return (
    <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
      <OverlayScrollArea
        scrollRef={scrollRef}
        suppressAutoScrollRef={suppressAutoScrollRef}
        trackInsetTop={72}
        trackInsetBottom={56}
        onWheel={markManualScroll}
        onTouchMove={markManualScroll}
        className="pt-[12vh] pr-5 pb-[45vh]"
        style={{
          maskImage: "linear-gradient(180deg, transparent 0%, black 11%, black 80%, transparent 100%)",
          WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 11%, black 80%, transparent 100%)",
        }}
      >
        <div className="flex flex-col gap-2">
          {lines.map((line, i) => {
            const isActive = i === activeIdx;
            const startMs = line.start ? pbDurationMs(line.start) : undefined;
            const hasCues = mp.karaokeHighlight && isActive && line.cues.length > 0;
            const cleanTranslation = line.translation?.trim();
            const showTrans = mp.showTranslation && !!cleanTranslation && cleanTranslation !== "//";
            return (
              <button
                key={i}
                ref={isActive ? activeRef : undefined}
                type="button"
                disabled={startMs === undefined}
                onClick={() => {
                  if (startMs !== undefined) {
                    setUserScrolling(false);
                    onSeek(Math.max(0, startMs - offsetMs));
                  }
                }}
                className={`group block w-full origin-left rounded-xl px-2.5 py-2 text-left transition-[transform,opacity,background-color] duration-300 ease-out hover:bg-white/[0.05] ${
                  isActive
                    ? "scale-100 opacity-100 [text-shadow:0_2px_14px_rgba(0,0,0,0.28)]"
                    : "scale-[0.96] opacity-40 hover:opacity-70"
                }`}
              >
                <div className={`${fontSizeClass} leading-[1.3] font-bold tracking-[-0.02em] text-white`}>
                  {hasCues ? (
                    <SmoothWordKaraoke
                      text={line.text}
                      cues={line.cues}
                      positionMs={effectivePosMs}
                      lineStartMs={startMs ?? 0}
                      playing={playing}
                      getLivePositionMs={getLiveLyricsPositionMs}
                    />
                  ) : (
                    line.text || "♪"
                  )}
                </div>
                {showTrans && (
                  <div className="mt-1.5 text-[15px] leading-snug font-medium text-white/55">{cleanTranslation}</div>
                )}
                {mp.showRomanization && line.romanization && (
                  <div className="mt-0.5 text-[13px] font-medium text-white/45">{line.romanization}</div>
                )}
              </button>
            );
          })}
        </div>
      </OverlayScrollArea>

      {/* Bottom-right floating controls: snap-back pill & synced lyrics timing offset */}
      <div className="pointer-events-none absolute right-5 bottom-4 z-30 flex items-center gap-2">
        {lyricsData.synced && onAdjustOffset && (
          <div
            data-testid="lyrics-offset-controls"
            className={`pointer-events-auto flex items-center gap-0.5 rounded-full border border-white/15 bg-black/50 px-1.5 py-1 text-[11.5px] font-semibold text-white/80 shadow-lg backdrop-blur-xl transition-opacity duration-200 hover:opacity-100 ${
              offsetMs !== 0 || chromeVisible ? "opacity-90" : "opacity-0"
            }`}
          >
            <button
              type="button"
              onClick={() => onAdjustOffset(-500)}
              aria-label="Delay lyrics by 0.5s"
              title="-0.5s"
              className="rounded-full px-2 py-0.5 text-white/75 transition hover:bg-white/15 hover:text-white"
            >
              -0.5s
            </button>
            <button
              type="button"
              onClick={() => onResetOffset?.()}
              disabled={offsetMs === 0}
              aria-label="Reset lyrics offset"
              title="Reset offset"
              className="min-w-[44px] rounded-full px-1.5 py-0.5 text-center tabular-nums transition hover:bg-white/15 disabled:opacity-65 disabled:hover:bg-transparent"
            >
              {offsetMs === 0 ? "0.0s" : `${offsetMs > 0 ? "+" : ""}${(offsetMs / 1000).toFixed(1)}s`}
            </button>
            <button
              type="button"
              onClick={() => onAdjustOffset(500)}
              aria-label="Advance lyrics by 0.5s"
              title="+0.5s"
              className="rounded-full px-2 py-0.5 text-white/75 transition hover:bg-white/15 hover:text-white"
            >
              +0.5s
            </button>
          </div>
        )}
        {userScrolling && activeIdx >= 0 && (
          <button
            type="button"
            onClick={() => {
              setUserScrolling(false);
              scrollToActive("smooth");
            }}
            className="pointer-events-auto rounded-full border border-white/15 bg-black/55 px-3.5 py-1.5 text-xs font-semibold text-white/85 shadow-lg backdrop-blur-xl transition hover:bg-black/75 hover:text-white"
          >
            回到当前歌词
          </button>
        )}
      </div>
    </div>
  );
}

interface KaraokeSegment {
  chunk: string;
  startMs: number;
  endMs: number;
  inlineBlock: boolean;
}

/**
 * 60fps word-by-word karaoke sweep highlight:
 * - Un-sung characters stay softly dimmed (rgba 0.34),
 * - Currently sung word sweeps left-to-right via linear-gradient text clip with gentle lift & soft glow,
 * - Already sung words hold full crisp white with subtle luminance.
 * Directly updates span styles inside requestAnimationFrame so playback never triggers 60Hz React re-renders.
 */
function SmoothWordKaraoke({
  text,
  cues,
  positionMs,
  lineStartMs,
  playing,
  getLivePositionMs,
}: {
  text: string;
  cues: LyricLine["cues"];
  positionMs: number;
  lineStartMs: number;
  playing: boolean;
  getLivePositionMs: () => number;
}) {
  const segments = useMemo<KaraokeSegment[]>(() => {
    const out: KaraokeSegment[] = [];
    let cursor = 0;
    let prevEndMs = lineStartMs;
    for (let i = 0; i < cues.length; i++) {
      const c = cues[i]!;
      const next = cues[i + 1];
      const startPos = Math.max(cursor, Math.min(text.length, c.position));
      const endPos =
        c.endPosition > startPos
          ? Math.min(text.length, c.endPosition)
          : next
            ? Math.min(text.length, next.position)
            : text.length;
      const sMs = c.start ? pbDurationMs(c.start) : lineStartMs;
      const eMs = c.end ? pbDurationMs(c.end) : next?.start ? pbDurationMs(next.start) : sMs + 300;
      if (startPos > cursor) {
        const gap = text.slice(cursor, startPos);
        out.push({
          chunk: gap,
          startMs: prevEndMs,
          endMs: Math.max(prevEndMs + 1, sMs),
          inlineBlock: false,
        });
      }
      const chunk = text.slice(startPos, endPos);
      if (chunk) {
        out.push({
          chunk,
          startMs: sMs,
          endMs: Math.max(sMs + 50, eMs),
          inlineBlock: !/\s/.test(chunk),
        });
      }
      cursor = endPos;
      prevEndMs = Math.max(sMs + 50, eMs);
    }
    if (cursor < text.length) {
      out.push({
        chunk: text.slice(cursor),
        startMs: prevEndMs,
        endMs: prevEndMs + 200,
        inlineBlock: false,
      });
    }
    return out;
  }, [text, cues, lineStartMs]);

  const spanRefs = useRef<(HTMLSpanElement | null)[]>([]);

  const paintAt = useCallback(
    (nowMs: number) => {
      // Skip 60fps DOM/style writes when the active line has been scrolled offscreen.
      const firstEl = spanRefs.current[0];
      if (firstEl) {
        const rect = firstEl.getBoundingClientRect();
        if (rect.bottom < -40 || rect.top > window.innerHeight + 40) return;
      }
      for (let i = 0; i < segments.length; i++) {
        const el = spanRefs.current[i];
        const seg = segments[i];
        if (!el || !seg) continue;
        const dur = Math.max(50, seg.endMs - seg.startMs);
        const frac = Math.max(0, Math.min(1, (nowMs - seg.startMs) / dur));
        if (frac <= 0) {
          el.style.backgroundImage = "none";
          el.style.webkitBackgroundClip = "";
          el.style.backgroundClip = "";
          el.style.color = "rgba(255,255,255,0.34)";
          el.style.textShadow = "none";
          if (seg.inlineBlock) el.style.transform = "";
        } else if (frac >= 1) {
          el.style.backgroundImage = "none";
          el.style.webkitBackgroundClip = "";
          el.style.backgroundClip = "";
          el.style.color = "rgba(255,255,255,1)";
          el.style.textShadow = "0 0 14px rgba(255,255,255,0.22)";
          if (seg.inlineBlock) el.style.transform = "";
        } else {
          // Soft 24% feather gradient sweeping cleanly from 0% to 100% across the word.
          const edge = frac * 124 - 12;
          const p1 = Math.max(0, Math.min(100, edge - 12)).toFixed(1);
          const p2 = Math.max(0, Math.min(100, edge + 12)).toFixed(1);
          el.style.backgroundImage = `linear-gradient(90deg, rgba(255,255,255,1) 0%, rgba(255,255,255,1) ${p1}%, rgba(255,255,255,0.34) ${p2}%, rgba(255,255,255,0.34) 100%)`;
          el.style.webkitBackgroundClip = "text";
          el.style.backgroundClip = "text";
          el.style.color = "transparent";
          const pulse = Math.sin(Math.PI * frac);
          el.style.textShadow = `0 0 ${(10 * pulse).toFixed(1)}px rgba(255,255,255,${(0.35 * pulse).toFixed(2)})`;
          if (seg.inlineBlock) {
            el.style.transform = `translate3d(0,${(-1.4 * pulse).toFixed(2)}px,0)`;
          }
        }
      }
    },
    [segments],
  );

  // Sync immediately when paused or scrubbing while paused.
  useEffect(() => {
    if (!playing) {
      paintAt(positionMs);
    }
  }, [paintAt, playing, positionMs]);

  // Drive smooth 60fps sweep uninterrupted while actively playing.
  useEffect(() => {
    if (!playing) return;
    paintAt(getLivePositionMs());
    let raf = 0;
    const step = () => {
      paintAt(getLivePositionMs());
      raf = window.requestAnimationFrame(step);
    };
    raf = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(raf);
  }, [playing, paintAt, getLivePositionMs]);

  return (
    <>
      {segments.map((seg, i) => (
        <span
          key={i}
          ref={(el) => {
            spanRefs.current[i] = el;
          }}
          className={seg.inlineBlock ? "inline-block" : "inline whitespace-pre-wrap"}
          style={{ color: "rgba(255,255,255,0.34)" }}
        >
          {seg.chunk}
        </span>
      ))}
    </>
  );
}

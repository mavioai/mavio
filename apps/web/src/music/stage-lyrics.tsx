// Full-viewport animated Lyrics Stage (Flow / Steps / Tilt + Interlude + Sparks),
// adapted from mygo-music/internal/app/ui_stage.go and ui_stage_styles.go.
import { durationMs } from "@bufbuild/protobuf/wkt";
import { lyricLineAt, useLyrics } from "@mavio/client-ts";
import type { LyricLine } from "@mavio/proto/mavio/library/v1/item_pb";
import type { OnlineTrackComment } from "@mavio/proto/mavio/music/v1/music_pb";
import { useMemo } from "react";

import { t } from "../i18n.ts";
import { type StageStyle, usePrefs } from "../prefs.ts";
import { type RGB, rgbCss } from "./ambient-backdrop.tsx";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";
import { activeQuietComment, QuietHotCommentCard } from "./quiet-comment.tsx";

interface StageWord {
  text: string;
  startMs: number;
  endMs: number;
}

function lineRandom(seed: number, offset: number): number {
  const x = Math.sin(seed + offset) * 10000;
  return x - Math.floor(x);
}

function clamp01(v: number): number {
  return Math.max(0, Math.min(1, v));
}

function lerp(a: number, b: number, k: number): number {
  return a + (b - a) * k;
}

function easeOutCubic(v: number): number {
  const c = clamp01(v);
  return 1 - (1 - c) * (1 - c) * (1 - c);
}

/** Critically-ish damped spring matching mygo-music/Folia (stiffness 200, damping 20). */
function springStep(tSec: number): number {
  if (tSec <= 0) return 0;
  const e = Math.exp(-10 * tSec);
  return 1 - e * (Math.cos(10 * tSec) + Math.sin(10 * tSec));
}

/** Splits a lyric line into word-timed spans (using real karaoke cues when present, else synthesizing even timings). */
function wordsForLine(line: LyricLine, nextLine: LyricLine | undefined): StageWord[] {
  const lineStart = line.start ? durationMs(line.start) : 0;
  const nextStart = nextLine?.start ? durationMs(nextLine.start) : lineStart + 3600;
  const lineEnd = Math.max(lineStart + 600, Math.min(nextStart, lineStart + 8000));

  if (line.cues && line.cues.length > 0) {
    let cursor = 0;
    const out: StageWord[] = [];
    for (let idx = 0; idx < line.cues.length; idx++) {
      const c = line.cues[idx]!;
      const startPos = c.position > 0 ? c.position : cursor;
      const endPos = c.endPosition > startPos ? c.endPosition : line.text.length;
      cursor = endPos;
      const text = line.text.slice(startPos, endPos);
      if (!text) continue;
      const s = c.start ? durationMs(c.start) : lineStart;
      const nextCue = line.cues[idx + 1];
      const e = c.end ? durationMs(c.end) : nextCue?.start ? durationMs(nextCue.start) : lineEnd;
      out.push({ text, startMs: s, endMs: Math.max(s + 140, e) });
    }
    if (out.length > 0) return out;
  }

  // Tokenize cleanly: spaces separate Latin words; CJK characters split into natural 1-2 char clusters.
  const raw = line.text.trim();
  if (!raw) return [];
  const tokens: string[] = [];
  let buf = "";
  for (const ch of raw) {
    const isCJK = /[\u3040-\u30ff\u3400-\u9fff\uac00-\ud7af]/.test(ch);
    if (isCJK) {
      if (buf.trim()) tokens.push(buf);
      buf = "";
      tokens.push(ch);
    } else if (/\s/.test(ch)) {
      if (buf) {
        tokens.push(buf + " ");
        buf = "";
      }
    } else {
      buf += ch;
    }
  }
  if (buf) tokens.push(buf);
  if (tokens.length === 0) return [{ text: raw, startMs: lineStart, endMs: lineEnd }];

  const span = Math.max(400, (lineEnd - lineStart) * 0.85);
  const each = span / tokens.length;
  return tokens.map((text, i) => ({
    text,
    startMs: lineStart + i * each,
    endMs: lineStart + (i + 1) * each + 120,
  }));
}

/** Splits words into 2–4 staggered groups for Steps / Tilt visualizers. */
function splitWordGroups(words: StageWord[], targetRows: number): StageWord[][] {
  if (words.length <= 1 || targetRows <= 1) return [words];
  const n = Math.min(targetRows, words.length);
  const out: StageWord[][] = [];
  for (let r = 0; r < n; r++) {
    const from = Math.floor((words.length * r) / n);
    const to = Math.floor((words.length * (r + 1)) / n);
    if (to > from) out.push(words.slice(from, to));
  }
  return out;
}

export function StageLyricsView({
  positionMs,
  durationMs: trackDurationMs = 0,
  accent,
  stageStyle,
  sparks,
  comments,
  onOpenComments,
}: {
  positionMs: number;
  durationMs?: number;
  accent: RGB;
  stageStyle: StageStyle;
  sparks: boolean;
  comments?: OnlineTrackComment[];
  onOpenComments?: () => void;
}) {
  const { server, current, onlineMeta, resolving } = useMusicPlayer();
  const mp = usePrefs().music;
  const isOnline = isOnlineTrackId(current?.id);
  const q = useLyrics(server!, current?.id ?? "", !!server && !!current && !isOnline);

  const lyricsData = isOnline && current ? onlineMeta[current.id]?.lyrics : q.data;
  const lines = lyricsData?.lines ?? [];
  const lyricsLoaded = isOnline ? !resolving || !!lyricsData : !q.isPending;
  const activeIdx = lyricsData?.synced ? lyricLineAt(lines, positionMs) : -1;

  const activeLine = activeIdx >= 0 ? lines[activeIdx] : undefined;
  const nextLine = activeIdx + 1 < lines.length ? lines[activeIdx + 1] : undefined;
  const activeWords = useMemo(
    () => (activeLine ? wordsForLine(activeLine, nextLine) : []),
    [activeLine, nextLine],
  );
  const quietComment = activeQuietComment(lines, lyricsLoaded, trackDurationMs, positionMs, comments);

  if (isOnline ? resolving && !lyricsData : q.isPending) {
    return (
      <div className="flex flex-1 items-center justify-center">
        <div className="h-10 w-64 animate-pulse rounded-2xl bg-white/10" />
      </div>
    );
  }
  if (!lyricsData || lines.length === 0) {
    return (
      <div className="relative flex flex-1 items-center justify-center px-8 text-center">
        <p
          className={`text-2xl font-extrabold tracking-tight text-white/40 transition-opacity duration-500 ${
            quietComment ? "opacity-5" : "opacity-100"
          }`}
        >
          {t("music.noLyrics")}
        </p>
        {onOpenComments && <QuietHotCommentCard comment={quietComment} centered onClick={onOpenComments} />}
      </div>
    );
  }

  const firstStart = lines[0]?.start ? durationMs(lines[0].start) : 0;
  const curEnd = activeWords.length > 0 ? activeWords[activeWords.length - 1]!.endMs : 0;
  const nextStart = nextLine?.start ? durationMs(nextLine.start) : 0;
  const inBreak =
    activeIdx < 0 ||
    (!!nextLine && positionMs > curEnd + 1000 && nextStart - curEnd > 4000);

  const accentCss = rgbCss(accent);

  return (
    <div className="relative flex min-h-0 flex-1 flex-col items-center justify-center overflow-hidden px-[8vw] select-none">
      <div
        className={`flex size-full flex-col items-center justify-center transition-opacity duration-500 ${
          quietComment ? "opacity-[0.06]" : "opacity-100"
        }`}
      >
        {inBreak ? (
          <InterludeDots
            positionMs={positionMs}
            fromMs={activeIdx < 0 ? 0 : curEnd}
            toMs={activeIdx < 0 ? firstStart : nextStart}
          />
        ) : stageStyle === "steps" ? (
          <StepsLine
            key={activeIdx}
            words={activeWords}
            positionMs={positionMs}
            accent={accent}
            sparks={sparks}
          />
        ) : stageStyle === "tilt" ? (
          <TiltLine
            key={activeIdx}
            words={activeWords}
            lineSeed={activeLine?.start ? durationMs(activeLine.start) : activeIdx}
            positionMs={positionMs}
            accent={accent}
            sparks={sparks}
          />
        ) : (
          <FlowLine
            key={activeIdx}
            words={activeWords}
            lineSeed={activeLine?.start ? durationMs(activeLine.start) : activeIdx}
            positionMs={positionMs}
            accent={accent}
            sparks={sparks}
          />
        )}

        {/* Subtle translation and upcoming line preview at the foot of the stage */}
        <div className="pointer-events-none absolute inset-x-8 bottom-4 flex flex-col items-center gap-1.5 text-center">
          {mp.showTranslation && activeLine?.translation && !inBreak && (
            <p className="max-w-3xl text-lg font-semibold text-white/75 drop-shadow">{activeLine.translation}</p>
          )}
          {mp.showRomanization && activeLine?.romanization && !inBreak && (
            <p className="max-w-3xl text-xs font-medium text-white/48 drop-shadow">{activeLine.romanization}</p>
          )}
          {nextLine?.text && (
            <p className="max-w-2xl truncate text-sm font-medium text-white/32">{nextLine.text}</p>
          )}
        </div>
      </div>

      {/* Hot comment gently centered during silent intro / interlude / outro (mygo-music ui_quiet.go) */}
      {onOpenComments && <QuietHotCommentCard comment={quietComment} centered onClick={onOpenComments} />}

      {/* Accent ambient glow tint reference */}
      <span className="sr-only" style={{ color: accentCss }} />
    </div>
  );
}

/** 3 breathing dots during intros and >4s instrumental interludes (mygo-music ui_stage.go). */
function InterludeDots({ positionMs, fromMs, toMs }: { positionMs: number; fromMs: number; toMs: number }) {
  const span = Math.max(200, toMs - fromMs);
  const progress = clamp01((positionMs - fromMs) / span);
  const breath = 1 + 0.12 * Math.sin(positionMs / 420);
  return (
    <div className="flex items-center justify-center gap-5">
      {[0, 1, 2].map((i) => {
        const lit = clamp01(progress * 3 - i);
        return (
          <span
            key={i}
            className="size-4 rounded-full bg-white"
            style={{
              opacity: 0.2 + 0.72 * lit,
              transform: `scale(${breath})`,
              boxShadow: lit > 0.3 ? `0 0 18px rgba(255,255,255,${0.55 * lit})` : "none",
            }}
          />
        );
      })}
    </div>
  );
}

/** Flow (流光): words scattered slightly, springing in with luminous accent glow and gentle drift. */
function FlowLine({
  words,
  lineSeed,
  positionMs,
  accent,
  sparks,
}: {
  words: StageWord[];
  lineSeed: number;
  positionMs: number;
  accent: RGB;
  sparks: boolean;
}) {
  const justifyClasses = ["justify-start", "justify-center", "justify-end"] as const;
  const justify = justifyClasses[Math.abs(Math.floor(lineSeed)) % 3]!;
  const liftY = [-32, 0, 26][Math.abs(Math.floor(lineSeed * 2)) % 3]!;

  return (
    <div
      className={`flex max-w-5xl flex-wrap items-center gap-y-4 ${justify}`}
      style={{ transform: `translateY(${liftY}px)` }}
    >
      {words.map((w, i) => {
        const ws = lineSeed + i;
        const sx = (lineRandom(ws, 1) - 0.5) * 24;
        const sy = (lineRandom(ws, 2) - 0.5) * 24;
        const sRot = (lineRandom(ws, 3) - 0.5) * 8;
        const sScale = 1.04 + lineRandom(ws, 4) * 0.14;
        const sDrift = (lineRandom(ws, 5) - 0.5) * 8;

        const lookahead = 80;
        const since = (positionMs - (w.startMs - lookahead)) / 1000;
        const after = (positionMs - w.endMs) / 1000;
        const singing = Math.max(0.08, (w.endMs - w.startMs) / 1000);

        let x = sx + Math.sin(sy) * 48;
        let y = sy + Math.cos(sx) * 24;
        let scale = 0.55;
        let rotate = sRot + 16;
        let opacity = 0;
        let blur = 8;
        let textAlpha = 0.5;
        let glow = 0;

        if (since > 0) {
          const e = springStep(since);
          x = lerp(x, sx, e);
          y = lerp(y, sy, e);
          scale = lerp(0.55, sScale * 1.24, e);
          rotate = lerp(sRot + 16, sRot, e);
          opacity = clamp01(since / 0.1);
          blur = 8 * (1 - clamp01(since / 0.18));
          textAlpha = lerp(0.5, 1, clamp01(since / singing));
          glow = clamp01(since / Math.max(0.08, 0.3 * singing));
        }
        if (after > 0) {
          const q = easeOutCubic(after / 0.5);
          scale = lerp(sScale * 1.24, sScale, q);
          opacity = lerp(1, 0.84, q);
          rotate = sRot + sDrift * clamp01(after / 5);
          textAlpha = lerp(1, 0.55, easeOutCubic(after / 0.8));
          glow = 1 - clamp01(after / 0.9);
        }

        const sparkSince = (positionMs - w.startMs) / 1000;
        return (
          <span
            key={i}
            className="relative inline-block px-2 font-extrabold tracking-tight whitespace-pre"
            style={{
              fontSize: "clamp(32px, 4.4vw, 62px)",
              opacity,
              transform: `translate3d(${x}px, ${y}px, 0) rotate(${rotate}deg) scale(${scale})`,
              color: `rgba(255,255,255,${textAlpha})`,
              filter: blur > 0.4 ? `blur(${blur.toFixed(1)}px)` : undefined,
              textShadow: glow > 0.02 ? `0 0 28px ${rgbCss(accent, 0.82 * glow)}` : undefined,
            }}
          >
            {w.text}
            {sparks && sparkSince >= 0 && sparkSince < 0.55 && (
              <WordSparks since={sparkSince} seed={w.startMs} accent={accent} last={i === words.length - 1} />
            )}
          </span>
        );
      })}
    </div>
  );
}

/** Steps (云阶): alternating left/right staggered rows with L-shaped geometric guide lines. */
function StepsLine({
  words,
  positionMs,
  accent,
  sparks,
}: {
  words: StageWord[];
  positionMs: number;
  accent: RGB;
  sparks: boolean;
}) {
  const rowCount = words.length <= 4 ? 1 : words.length <= 10 ? 2 : 3;
  const groups = useMemo(() => splitWordGroups(words, rowCount), [rowCount, words]);

  return (
    <div className="flex w-full max-w-4xl flex-col items-center justify-center gap-7">
      {groups.map((rowWords, ri) => {
        const left = ri % 2 === 0;
        const firstStart = rowWords[0]?.startMs ?? 0;
        const lastEnd = rowWords[rowWords.length - 1]?.endMs ?? firstStart + 400;
        const since = (positionMs - (firstStart - 80)) / 1000;
        const after = (positionMs - lastEnd) / 1000;
        const e = since > 0 ? springStep(since) : 0;
        const staggerX = (left ? -1 : 1) * (28 + (ri % 3) * 26);
        const slideX = lerp(staggerX + (left ? -40 : 40), staggerX, e);
        const scale = lerp(0.86, 1, e);
        const opacity = since > 0 ? clamp01(since / 0.12) : 0;
        const guide = easeOutCubic(since / 0.4);
        const activeRow = since > 0 && after <= 0;
        const guideColor = activeRow ? rgbCss(accent, 0.92 * guide) : `rgba(255,255,255,${(after > 0 ? 0.24 : 0.14) * guide})`;

        return (
          <div
            key={ri}
            className="relative flex flex-wrap items-center justify-center px-4 py-1.5"
            style={{
              opacity,
              transform: `translate3d(${slideX}px, 0, 0) scale(${scale})`,
            }}
          >
            {/* L-shaped geometric guide frame */}
            {guide > 0.01 && (
              <span
                aria-hidden
                className={`pointer-events-none absolute -bottom-2 h-6 ${left ? "-left-3 border-l" : "-right-3 border-r"} border-b transition-colors duration-300`}
                style={{
                  width: `${Math.round(guide * 100)}%`,
                  borderColor: guideColor,
                }}
              />
            )}
            {rowWords.map((w, wi) => {
              const wSince = (positionMs - (w.startMs - 80)) / 1000;
              const wAfter = (positionMs - w.endMs) / 1000;
              const lit = wSince > 0 ? clamp01(wSince / 0.14) : 0;
              const wScale = wSince > 0 && wAfter <= 0 ? 1 + 0.12 * springStep(wSince) : 1;
              const sparkSince = (positionMs - w.startMs) / 1000;
              return (
                <span
                  key={wi}
                  className="relative inline-block px-1.5 font-extrabold tracking-tight whitespace-pre"
                  style={{
                    fontSize: "clamp(28px, 3.6vw, 50px)",
                    color: `rgba(255,255,255,${wAfter > 0 ? 0.68 : lerp(0.35, 1, lit)})`,
                    transform: `scale(${wScale})`,
                    textShadow: wSince > 0 && wAfter <= 0.4 ? `0 0 22px ${rgbCss(accent, 0.72)}` : undefined,
                  }}
                >
                  {w.text}
                  {sparks && sparkSince >= 0 && sparkSince < 0.55 && (
                    <WordSparks
                      since={sparkSince}
                      seed={w.startMs}
                      accent={accent}
                      last={ri === groups.length - 1 && wi === rowWords.length - 1}
                    />
                  )}
                </span>
              );
            })}
          </div>
        );
      })}
    </div>
  );
}

/** Tilt (倾诉): editorial oversized tiers, one leaning italic in accent with wave characters. */
function TiltLine({
  words,
  lineSeed,
  positionMs,
  accent,
  sparks,
}: {
  words: StageWord[];
  lineSeed: number;
  positionMs: number;
  accent: RGB;
  sparks: boolean;
}) {
  const rowCount = words.length <= 4 ? 1 : words.length <= 9 ? 2 : 3;
  const groups = useMemo(() => splitWordGroups(words, rowCount), [rowCount, words]);
  const leanIdx = groups.length > 1 ? Math.abs(Math.floor(lineRandom(lineSeed, 200) * groups.length)) : 0;

  return (
    <div className="flex w-full max-w-5xl flex-col items-center justify-center gap-4">
      {groups.map((partWords, pi) => {
        const lean = pi === leanIdx;
        const firstStart = partWords[0]?.startMs ?? 0;
        const since = (positionMs - (firstStart - 250)) / 1000;
        const inEase = clamp01(1 - Math.pow(1 - clamp01(since / (lean ? 0.6 : 0.55)), 2));

        return (
          <div
            key={pi}
            className="flex flex-wrap items-center justify-center"
            style={{
              opacity: inEase,
              transform: `translate3d(0, ${(lean ? 24 : 18) * (1 - inEase)}px, 0) scale(${lean ? 0.92 + 0.08 * inEase : 1})`,
            }}
          >
            {partWords.map((w, wi) => {
              const chars = [...w.text];
              const eachMs = (w.endMs - w.startMs) / Math.max(1, chars.length);
              const sparkSince = (positionMs - w.startMs) / 1000;
              return (
                <span key={wi} className="relative inline-flex items-baseline">
                  {chars.map((ch, ci) => {
                    const charStart = w.startMs + ci * eachMs;
                    const ct = (positionMs - charStart) / 1000;
                    const dur = Math.min(Math.max(eachMs / 1000, 0.2), 0.85);
                    let swell = 0;
                    if (ct >= 0 && ct <= dur) swell = Math.sin((ct / dur) * Math.PI);
                    else if (ct > dur) swell = 0.22 * clamp01((ct - dur) / (dur * 1.2));
                    const sc = 1 + swell * (lean ? 0.18 : 0.14);
                    const y = lean ? ((wi + ci) % 2 === 0 ? -1 : 1) * 7 * (2 - inEase) : 0;
                    return (
                      <span
                        key={ci}
                        className={`inline-block whitespace-pre ${lean ? "italic font-light tracking-[0.14em]" : "font-normal tracking-[0.07em]"}`}
                        style={{
                          fontSize: "clamp(34px, 5.2vw, 76px)",
                          lineHeight: 1.22,
                          color: lean ? rgbCss(accent) : "#ffffff",
                          transform: `translate3d(0, ${y}px, 0) scale(${sc})`,
                        }}
                      >
                        {ch}
                      </span>
                    );
                  })}
                  {sparks && sparkSince >= 0 && sparkSince < 0.55 && (
                    <WordSparks
                      since={sparkSince}
                      seed={w.startMs}
                      accent={accent}
                      last={pi === groups.length - 1 && wi === partWords.length - 1}
                    />
                  )}
                </span>
              );
            })}
          </div>
        );
      })}
    </div>
  );
}

/** Short white-hot radial sparks thrown off a word as it lands (mygo-music stageSparks). */
function WordSparks({
  since,
  seed,
  accent,
  last,
}: {
  since: number;
  seed: number;
  accent: RGB;
  last: boolean;
}) {
  const tNorm = clamp01(since / 0.55);
  const out = 1 - Math.pow(1 - tNorm, 3);
  const fade = (1 - tNorm) * (1 - tNorm);
  const count = last ? 12 : 7;
  const reach = last ? 54 : 34;

  return (
    <svg
      aria-hidden
      viewBox="-70 -70 140 140"
      className="pointer-events-none absolute top-1/2 left-1/2 size-36 -translate-x-1/2 -translate-y-1/2 overflow-visible"
    >
      {Array.from({ length: count }, (_, i) => {
        const angle = (2 * Math.PI * (i + lineRandom(seed, i) * 0.7)) / count;
        const dx = Math.cos(angle);
        const dy = Math.sin(angle);
        const head = 16 + reach * (0.55 + 0.45 * lineRandom(seed, i + 50)) * out;
        const tail = Math.max(14, head - reach * 0.35 * (1 - tNorm));
        return (
          <line
            key={i}
            x1={dx * tail}
            y1={dy * tail}
            x2={dx * head}
            y2={dy * head}
            stroke={rgbCss(accent, 0.9 * fade)}
            strokeWidth={1 + 1.4 * (1 - tNorm)}
            strokeLinecap="round"
          />
        );
      })}
    </svg>
  );
}

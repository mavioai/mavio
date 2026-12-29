// Exact canvas port of mygo-music/internal/app/ui_player.go scrubber + drawSmoke
// + AppKit-style vertical Volume Popover + slim horizontal volume slider.
//
// Draws all 6 scrubber layers in exact mygo-music paint order on one high-DPI canvas:
//   1. Track capsule (smoothly animated 4px -> 6px on hover/drag)
//   2. Buffered/downloaded progress band
//   3. Played streak (solid fill paused/dragging, or luminous comet gradient streak playing)
//   4. 24 rising curling bass-reactive smoke/flame wisps (1.4s life, mygo-music drawSmoke)
//   5. Playhead fireball glow (9 + 8*bass) + white-hot core (th * (1 + 0.25*bass))
//   6. Hover/drag circular knob (smoothly animated 0 -> 12px with 0 1px 3px rgba(0,0,0,0.3) shadow)
import { formatTrackTime } from "@mavio/client-ts";
import { useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import type { MusicAudioEngine } from "./audio-engine.ts";

interface RGBA {
  r: number;
  g: number;
  b: number;
  a: number;
}

const WHITE: RGBA = { r: 255, g: 255, b: 255, a: 1 };

function lineRandom(seed: number, offset: number): number {
  const x = Math.sin(seed + offset) * 10000;
  return x - Math.floor(x);
}

function mixRgba(a: RGBA, b: RGBA, tVal: number): RGBA {
  const k = Math.max(0, Math.min(1, tVal));
  return {
    r: a.r + (b.r - a.r) * k,
    g: a.g + (b.g - a.g) * k,
    b: a.b + (b.b - a.b) * k,
    a: a.a + (b.a - a.a) * k,
  };
}

function rgbaStr(c: RGBA, alphaScale = 1): string {
  const a = Math.max(0, Math.min(1, c.a * alphaScale));
  return `rgba(${Math.round(c.r)},${Math.round(c.g)},${Math.round(c.b)},${a.toFixed(4)})`;
}

// Resolve any CSS color string (including var(--...), color-mix(...), hex, rgba)
// into exact [r, g, b, a] using the browser's own color resolver on a 1×1 canvas.
let probeCtx: CanvasRenderingContext2D | null = null;
function resolveCssColor(css: string, host: HTMLElement | null): RGBA {
  if (typeof document === "undefined") return { r: 255, g: 255, b: 255, a: 0.8 };
  let resolved = css;
  if (host && (css.includes("var(") || css.includes("color-mix("))) {
    const tmp = document.createElement("span");
    tmp.style.display = "none";
    tmp.style.color = css;
    host.appendChild(tmp);
    resolved = getComputedStyle(tmp).color || css;
    tmp.remove();
  }
  if (!probeCtx) {
    const c = document.createElement("canvas");
    c.width = 1;
    c.height = 1;
    probeCtx = c.getContext("2d", { willReadFrequently: true });
  }
  if (!probeCtx) return { r: 255, g: 255, b: 255, a: 0.8 };
  probeCtx.clearRect(0, 0, 1, 1);
  probeCtx.fillStyle = "rgba(0,0,0,0)";
  probeCtx.fillStyle = resolved;
  probeCtx.fillRect(0, 0, 1, 1);
  const d = probeCtx.getImageData(0, 0, 1, 1).data;
  return { r: d[0]!, g: d[1]!, b: d[2]!, a: d[3]! / 255 };
}

function fillCapsule(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  fill: string | CanvasGradient,
) {
  if (w <= 0 || h <= 0) return;
  const r = Math.min(h / 2, w / 2);
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.lineTo(x + w - r, y);
  ctx.arcTo(x + w, y, x + w, y + r, r);
  ctx.lineTo(x + w, y + h - r);
  ctx.arcTo(x + w, y + h, x + w - r, y + h, r);
  ctx.lineTo(x + r, y + h);
  ctx.arcTo(x, y + h, x, y + h - r, r);
  ctx.lineTo(x, y + r);
  ctx.arcTo(x, y, x + r, y, r);
  ctx.closePath();
  ctx.fillStyle = fill;
  ctx.fill();
}

/**
 * Abramowitz & Stegun 7.1.26 error-function approximation (max error 1.5e-7).
 */
function erf(x: number): number {
  const sign = x < 0 ? -1 : 1;
  const a = Math.abs(x);
  const t = 1 / (1 + 0.3275911 * a);
  const y =
    1 -
    (((((1.061405429 * t - 1.453152027) * t + 1.421413741) * t - 0.284496736) * t + 0.254829592) * t) *
      Math.exp(-a * a);
  return sign * y;
}

/**
 * Exact 2D Gaussian-convolved box shadow matching MyGo's
 * `p.Shadow(Rect{x, y, 0, 0}, 0, 0, 0, blur, spread, color)` (internal/raster/raster.go):
 * sigma = blur / 2, box half-size h = spread, profile v(r) = p(r) * p(0) where
 * p(d) = 0.5 * (erf((d + h) / (sqrt(2)*sigma)) - erf((d - h) / (sqrt(2)*sigma))).
 */
function drawGlowPoint(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  blur: number,
  spread: number,
  color: RGBA,
  alpha: number,
) {
  if (alpha < 0.008) return;
  const sigma = blur / 2;
  if (sigma < 0.25) return;
  const h = Math.max(0, spread);
  const k = Math.SQRT1_2 / sigma;
  const outer = h + 2.6 * sigma;
  if (outer <= 0.5) return;

  const p0 = erf(h * k);
  const peak = p0 * p0 * alpha;
  if (peak < 0.004) return;

  const grad = ctx.createRadialGradient(x, y, 0, x, y, outer);
  const stops = [0, 0.16, 0.34, 0.55, 0.78, 1];
  for (const s of stops) {
    if (s === 1) {
      grad.addColorStop(1, rgbaStr(color, 0));
    } else {
      const d = s * outer;
      const pd = 0.5 * (erf((d + h) * k) - erf((d - h) * k));
      grad.addColorStop(s, rgbaStr(color, pd * p0 * alpha));
    }
  }
  ctx.fillStyle = grad;
  ctx.beginPath();
  ctx.arc(x, y, outer, 0, Math.PI * 2);
  ctx.fill();
}

const SMOKE_LIFE = 1.4; // seconds (mygo-music ui_player.go)
const SMOKE_WISPS = 24; // alive at once, at most
// Generous asymmetric canvas overhang so smoke drifting left (up to 48px + blur)
// and rising upward (up to 48px + blur) is never clipped even at 0:00.
const PAD_LEFT = 92;
const PAD_RIGHT = 32;
const PAD_TOP = 84;
const PAD_BOTTOM = 12;

export function CometScrubber({
  trackKey,
  positionMs,
  durationMs,
  bufferedRatio = 0,
  playing,
  loading = false,
  onSeek,
  onScrubPreview,
  showHoverBubble = true,
  engine,
  trackColor = "rgba(255,255,255,0.18)",
  bufferColor = "rgba(255,255,255,0.28)",
  fillColor = "rgba(255,255,255,0.88)",
  smokeColor = "#f0412f",
  height = 16,
  ariaLabel = "Seek",
}: {
  trackKey?: string;
  positionMs: number;
  durationMs: number;
  bufferedRatio?: number;
  playing: boolean;
  loading?: boolean;
  onSeek: (ms: number) => void;
  onScrubPreview?: (ms: number | null) => void;
  showHoverBubble?: boolean;
  engine: MusicAudioEngine;
  trackColor?: string;
  bufferColor?: string;
  fillColor?: string;
  smokeColor?: string;
  height?: number;
  ariaLabel?: string;
}) {
  const barRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [hovered, setHovered] = useState(false);
  const [hoverFrac, setHoverFrac] = useState<number | null>(null);
  const [dragging, setDragging] = useState(false);
  const [dragMs, setDragMs] = useState<number | null>(null);

  // Cancel any in-progress drag preview cleanly when switching tracks.
  useEffect(() => {
    setDragging(false);
    setDragMs(null);
    onScrubPreview?.(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [trackKey]);

  const effectiveMs = dragMs !== null ? dragMs : positionMs;
  const ratio = durationMs > 0 ? Math.max(0, Math.min(1, effectiveMs / durationMs)) : 0;
  const hot = hovered || dragging;

  // Keep latest props & resolved theme colors accessible inside the RAF draw loop without restarting it.
  const stateRef = useRef({
    ratio,
    bufferedRatio,
    playing,
    loading,
    dragging,
    hot,
    trackColor,
    bufferColor,
    fillColor,
    smokeColor,
    colorsDirty: true,
    trRgba: { r: 255, g: 255, b: 255, a: 0.18 } as RGBA,
    bufRgba: { r: 255, g: 255, b: 255, a: 0.28 } as RGBA,
    flRgba: { r: 255, g: 255, b: 255, a: 0.88 } as RGBA,
    smRgba: { r: 240, g: 65, b: 47, a: 1 } as RGBA,
  });

  const prev = stateRef.current;
  const colorsChanged =
    prev.trackColor !== trackColor ||
    prev.bufferColor !== bufferColor ||
    prev.fillColor !== fillColor ||
    prev.smokeColor !== smokeColor;
  stateRef.current = {
    ...prev,
    ratio,
    bufferedRatio,
    playing,
    loading,
    dragging,
    hot,
    trackColor,
    bufferColor,
    fillColor,
    smokeColor,
    colorsDirty: prev.colorsDirty || colorsChanged,
  };

  // Re-resolve CSS theme colors whenever `data-theme` or system color-scheme changes.
  useEffect(() => {
    const markDirty = () => {
      stateRef.current.colorsDirty = true;
    };
    const mq = window.matchMedia("(prefers-color-scheme: light)");
    mq.addEventListener("change", markDirty);
    const mo = new MutationObserver(markDirty);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    return () => {
      mq.removeEventListener("change", markDirty);
      mo.disconnect();
    };
  }, []);

  // Unified 6-layer canvas loop faithfully matching mygo-music/internal/app/ui_player.go.
  useEffect(() => {
    const canvas = canvasRef.current;
    const host = barRef.current;
    if (!canvas || !host) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    const reduced = typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    let raf = 0;
    let lastTs = performance.now();
    let lastSmokePaint = 0;

    // Animated floats matching mygo-music: thick (4 <-> 6), knob (0 <-> 1), smoking (0 <-> 1), bass (barState).
    let thick = stateRef.current.hot ? 6 : 4;
    let knob = stateRef.current.hot ? 1 : 0;
    let smoking =
      !reduced && stateRef.current.playing && !stateRef.current.loading && !stateRef.current.dragging ? 1 : 0;
    let smoothBass = 0;
    let lastRatio = -1;
    let lastBuffered = -1;
    let lastLoading = stateRef.current.loading;
    let paintedOnce = false;
    const bins = new Uint8Array(new ArrayBuffer(64));

    // Cache CSS canvas dimensions via ResizeObserver so the rAF loop never calls
    // getBoundingClientRect() (avoiding forced synchronous layouts during scrolling).
    let cssW = canvas.clientWidth;
    let cssH = canvas.clientHeight;
    let sizeDirty = true;
    const ro = new ResizeObserver((entries) => {
      const box = entries[0]?.contentRect;
      if (box && (box.width !== cssW || box.height !== cssH)) {
        cssW = box.width;
        cssH = box.height;
        sizeDirty = true;
      }
    });
    ro.observe(canvas);

    const draw = (now: number) => {
      raf = requestAnimationFrame(draw);
      const st = stateRef.current;

      const dt = Math.min(0.1, Math.max(0.001, (now - lastTs) / 1000));
      lastTs = now;

      // Resolve CSS colors lazily when props or theme change.
      if (st.colorsDirty) {
        st.trRgba = resolveCssColor(st.trackColor, host);
        st.bufRgba = resolveCssColor(st.bufferColor, host);
        st.flRgba = resolveCssColor(st.fillColor, host);
        st.smRgba = resolveCssColor(st.smokeColor, host);
        st.colorsDirty = false;
        sizeDirty = true;
      }

      // Snappy ease for thick (4 -> 6) and knob (0 -> 1), 600ms ease for smoking (mygo-music ui_player.go).
      const wantThick = st.hot ? 6 : 4;
      const wantKnob = st.hot ? 1 : 0;
      const wantSmoke = !reduced && st.smRgba.a > 0.01 && st.playing && !st.loading && !st.dragging ? 1 : 0;

      const snappyK = Math.min(1, 20 * dt);
      const smokeK = Math.min(1, 4.5 * dt);
      thick += (wantThick - thick) * snappyK;
      if (Math.abs(wantThick - thick) < 0.01) thick = wantThick;
      knob += (wantKnob - knob) * snappyK;
      if (Math.abs(wantKnob - knob) < 0.005) knob = wantKnob;
      // Immediately clear comet flame when track starts loading so switching tracks snaps cleanly to 0:00.
      if (st.loading && !lastLoading) {
        smoking = 0;
      } else {
        smoking += (wantSmoke - smoking) * smokeK;
        if (Math.abs(wantSmoke - smoking) < 0.005) smoking = wantSmoke;
      }

      // Skip redundant repaints when idle/paused; throttle steady-state smoke frames to ~30fps.
      const stateJumped =
        !paintedOnce ||
        sizeDirty ||
        Math.abs(st.ratio - lastRatio) > 0.0005 ||
        Math.abs(st.bufferedRatio - lastBuffered) > 0.005 ||
        st.loading !== lastLoading;
      const animatingFast =
        stateJumped || Math.abs(wantThick - thick) > 0.01 || Math.abs(wantKnob - knob) > 0.005 || st.dragging;
      if (!animatingFast) {
        if (smoking <= 0.01) return;
        if (now - lastSmokePaint < 30) return;
      }
      if (cssW <= 0 || cssH <= 0) {
        cssW = canvas.clientWidth;
        cssH = canvas.clientHeight;
        if (cssW <= 0 || cssH <= 0) return;
      }
      paintedOnce = true;
      sizeDirty = false;
      lastSmokePaint = now;
      lastRatio = st.ratio;
      lastBuffered = st.bufferedRatio;
      lastLoading = st.loading;

      // Audio bass level normalized to mygo-music's (db+60)/52 scale (stream.go)
      // and smoothed with exact mygo-music barState (attack 18, release 6).
      let rawBass = 0;
      if (st.playing && !reduced && engine.getFrequencyData(bins)) {
        // Web Audio getByteFrequencyData maps [-100dB, -30dB] -> [0, 255].
        for (let i = 0; i < 4; i++) {
          const db = -100 + ((bins[i] ?? 0) / 255) * 70;
          rawBass += Math.max(0, Math.min(1, (db + 60) / 52));
        }
        rawBass /= 4;
      }
      const bassK = rawBass > smoothBass ? 18 : 6;
      smoothBass += (rawBass - smoothBass) * Math.min(1, bassK * dt);
      const bass = Math.min(1, smoothBass);

      const dpr = Math.min(2, window.devicePixelRatio || 1);
      const cw = Math.max(1, Math.round(cssW * dpr));
      const ch = Math.max(1, Math.round(cssH * dpr));
      if (canvas.width !== cw || canvas.height !== ch) {
        canvas.width = cw;
        canvas.height = ch;
      }
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, cssW, cssH);

      const x0 = PAD_LEFT;
      const trackW = Math.max(1, cssW - PAD_LEFT - PAD_RIGHT);
      const cy = PAD_TOP + height / 2;
      const y = cy - thick / 2;
      const head = x0 + trackW * st.ratio;

      // 1. Background track capsule
      fillCapsule(ctx, x0, y, trackW, thick, rgbaStr(st.trRgba));

      // 2. Buffered / downloaded bar
      if (st.bufferedRatio > 0.005 && st.bufferedRatio < 0.998) {
        const bw = Math.max(thick, trackW * Math.min(1, st.bufferedRatio));
        fillCapsule(ctx, x0, y, bw, thick, rgbaStr(st.bufRgba));
      }

      // 3. Played streak
      const playedW = Math.max(thick, head - x0);
      if (smoking > 0.01) {
        const fromCol = mixRgba(st.flRgba, st.smRgba, smoking);
        const toCol = mixRgba(st.flRgba, st.smRgba, 0.8 * smoking);
        const grad = ctx.createLinearGradient(x0, cy, x0 + playedW, cy);
        grad.addColorStop(0, rgbaStr(fromCol, 0.3));
        grad.addColorStop(1, rgbaStr(toCol, 1));
        fillCapsule(ctx, x0, y, playedW, thick, grad);

        // 4. Rising curling smoke / flame wisps (exact mygo-music drawSmoke)
        const tSec = Date.now() / 1000;
        const interval = SMOKE_LIFE / SMOKE_WISPS;
        const first = Math.floor(tSec / interval);
        for (let j = 0; j < SMOKE_WISPS; j++) {
          const k = first - j;
          const age = tSec - k * interval;
          if (age < 0 || age > SMOKE_LIFE) continue;
          if (lineRandom(k, 5) > 0.6 + 0.4 * bass) continue;
          const f = age / SMOKE_LIFE;
          const wx = head - age * (12 + 22 * lineRandom(k, 1));
          const wy =
            cy -
            age * (12 + 18 * lineRandom(k, 2)) +
            Math.sin(age * (2.5 + 2 * lineRandom(k, 3)) + lineRandom(k, 4) * Math.PI * 2) * 6 * f;
          const size = 3 + f * (12 + 10 * lineRandom(k, 4));
          const alpha = 0.5 * Math.pow(1 - f, 1.4) * smoking * (0.75 + 0.5 * bass);
          drawGlowPoint(ctx, wx, wy, size, size * 0.45, st.smRgba, alpha);
        }

        // 5. Glowing fireball head + white-hot core (ui_player.go lines 162-165)
        const glow = 9 + 8 * bass;
        const glowSpread = 2.5 + 2.5 * bass;
        drawGlowPoint(ctx, head, cy, glow, glowSpread, st.smRgba, 0.95 * smoking);

        const core = thick * (1 + 0.25 * bass);
        const coreColor = mixRgba(WHITE, st.smRgba, 0.15);
        ctx.beginPath();
        ctx.arc(head, cy, core / 2, 0, Math.PI * 2);
        ctx.fillStyle = rgbaStr(coreColor, smoking);
        ctx.fill();
      } else {
        fillCapsule(ctx, x0, y, playedW, thick, rgbaStr(st.flRgba));
      }

      // 6. Animated 0 -> 12px hover/drag knob with crisp drop shadow (ui_player.go lines 170-173)
      if (knob > 0.01) {
        const k = 12 * knob;
        ctx.save();
        ctx.shadowColor = "rgba(0,0,0,0.3)";
        ctx.shadowBlur = 3;
        ctx.shadowOffsetX = 0;
        ctx.shadowOffsetY = 1;
        ctx.beginPath();
        ctx.arc(head, cy, k / 2, 0, Math.PI * 2);
        ctx.fillStyle = rgbaStr(st.flRgba, 1);
        ctx.fill();
        ctx.restore();
      }
    };

    raf = requestAnimationFrame(draw);
    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
    };
  }, [engine, height]);

  const computeFrac = (clientX: number) => {
    const el = barRef.current;
    if (!el || durationMs <= 0) return 0;
    const rect = el.getBoundingClientRect();
    return Math.max(0, Math.min(1, (clientX - rect.left) / Math.max(1, rect.width)));
  };

  const previewFrac = dragging ? ratio : hoverFrac;
  const previewMs = previewFrac !== null && durationMs > 0 ? previewFrac * durationMs : null;

  return (
    <div
      ref={barRef}
      role="slider"
      tabIndex={0}
      aria-label={ariaLabel}
      aria-valuemin={0}
      aria-valuemax={Math.round(durationMs)}
      aria-valuenow={Math.round(effectiveMs)}
      style={{ height }}
      onPointerEnter={(e) => {
        setHovered(true);
        if (durationMs > 0) setHoverFrac(computeFrac(e.clientX));
      }}
      onPointerLeave={() => {
        setHovered(false);
        setHoverFrac(null);
      }}
      onPointerDown={(e) => {
        if (e.button !== 0 || durationMs <= 0) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        const f = computeFrac(e.clientX);
        const ms = f * durationMs;
        setDragging(true);
        setDragMs(ms);
        setHoverFrac(f);
        onScrubPreview?.(ms);
      }}
      onPointerMove={(e) => {
        if (durationMs <= 0) return;
        const f = computeFrac(e.clientX);
        setHoverFrac(f);
        if (dragging) {
          const ms = f * durationMs;
          setDragMs(ms);
          onScrubPreview?.(ms);
        }
      }}
      onPointerUp={(e) => {
        if (!dragging) return;
        const target = computeFrac(e.clientX) * durationMs;
        setDragging(false);
        setDragMs(null);
        onScrubPreview?.(null);
        onSeek(Math.min(target, Math.max(0, durationMs - 500)));
      }}
      onPointerCancel={() => {
        setDragging(false);
        setDragMs(null);
        onScrubPreview?.(null);
      }}
      onKeyDown={(e) => {
        if (e.key === "ArrowRight") onSeek(Math.min(durationMs, positionMs + 5000));
        else if (e.key === "ArrowLeft") onSeek(Math.max(0, positionMs - 5000));
      }}
      className="relative flex w-full cursor-pointer items-center select-none touch-none"
    >
      {/* Unified high-DPI scrubber + comet flame/smoke canvas (overhang prevents left/top clipping at 0:00) */}
      <canvas
        ref={canvasRef}
        aria-hidden
        style={{
          height: height + PAD_TOP + PAD_BOTTOM,
          width: `calc(100% + ${PAD_LEFT + PAD_RIGHT}px)`,
          left: -PAD_LEFT,
          top: -PAD_TOP,
        }}
        className="pointer-events-none absolute [transform:translateZ(0)]"
      />

      {/* Crisp floating timestamp preview bubble on hover / drag */}
      {showHoverBubble && hot && previewFrac !== null && previewMs !== null && (
        <span
          aria-hidden
          style={{ left: `${Math.max(5, Math.min(95, previewFrac * 100))}%` }}
          className="pointer-events-none absolute -top-7 z-30 -translate-x-1/2 rounded-md bg-black/78 px-1.5 py-0.5 text-[10.5px] font-semibold text-white shadow-md backdrop-blur-md tabular-nums"
        >
          {formatTrackTime(previewMs)}
        </span>
      )}
    </div>
  );
}

/** Smooth trackpad vs discrete mouse-wheel volume delta (matching mygo-music volumeScroll). */
function wheelVolumeDelta(e: React.WheelEvent): number {
  if (Math.abs(e.deltaY) < 40 && e.deltaMode === 0) {
    return -e.deltaY / 400;
  }
  return e.deltaY > 0 ? -0.035 : e.deltaY < 0 ? 0.035 : 0;
}

/** Speaker icon with three distinct levels: mute, low (<40%), high (>=40%). */
function SpeakerGlyph({ level, size = 17 }: { level: number; size?: number }) {
  if (level <= 0.001) return <Icon name="mute" size={size} />;
  if (level < 0.4) {
    return (
      <svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
        <path d="M11 5L6 9H3v6h3l5 4V5z" fill="currentColor" stroke="none" />
        <path d="M15.2 8.8a4.5 4.5 0 0 1 0 6.4" />
      </svg>
    );
  }
  return <Icon name="volume" size={size} />;
}

/**
 * Native AppKit-style Volume button & vertical popover (mygo-music ui_player.go):
 * - Wheel / trackpad scrolling directly over the speaker adjusts volume smoothly without opening.
 * - Clicking opens a refined 52px popover with percentage readout and custom 4px track + 20px tactile knob.
 */
export function VolumePopoverButton({
  volume,
  muted,
  onVolumeChange,
  onToggleMute,
  className = "",
}: {
  volume: number;
  muted: boolean;
  onVolumeChange: (v: number) => void;
  onToggleMute: () => void;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [dragging, setDragging] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const trackRef = useRef<HTMLDivElement>(null);
  const effectiveVol = muted ? 0 : volume;

  useEffect(() => {
    if (!open) return;
    const onDocDown = (e: PointerEvent) => {
      if (!wrapRef.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", onDocDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDocDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const handleWheel = (e: React.WheelEvent) => {
    e.preventDefault();
    const d = wheelVolumeDelta(e);
    if (d !== 0) onVolumeChange(Math.max(0, Math.min(1, effectiveVol + d)));
  };

  const applyClientY = (clientY: number) => {
    const el = trackRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const pad = 10;
    const top = rect.top + pad;
    const foot = rect.bottom - pad;
    const frac = 1 - (clientY - top) / Math.max(1, foot - top);
    onVolumeChange(Math.max(0, Math.min(1, frac)));
  };

  return (
    <div ref={wrapRef} className="relative" onWheel={handleWheel}>
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        onDoubleClick={onToggleMute}
        aria-label={t("player.volume")}
        aria-expanded={open}
        title={`${t("player.volume")} ${Math.round(effectiveVol * 100)}%`}
        className={`flex size-8 items-center justify-center rounded-full text-text-secondary transition-colors hover:bg-fill hover:text-on-background ${className}`}
      >
        <SpeakerGlyph level={effectiveVol} size={17} />
      </button>

      {open && (
        <div
          role="dialog"
          aria-label={t("player.volume")}
          className="music-liquid-glass absolute bottom-full left-1/2 z-50 mb-3 flex w-[52px] -translate-x-1/2 flex-col items-center gap-2 rounded-2xl py-3"
        >
          <span className="relative z-10 text-[11px] font-medium text-text-secondary tabular-nums">
            {Math.round(effectiveVol * 100)}%
          </span>

          {/* Custom AppKit vertical slider: 4px track + accent fill + 20px floating knob */}
          <div
            ref={trackRef}
            role="slider"
            tabIndex={0}
            aria-label={t("player.volume")}
            aria-orientation="vertical"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(effectiveVol * 100)}
            onPointerDown={(e) => {
              if (e.button !== 0) return;
              e.currentTarget.setPointerCapture(e.pointerId);
              setDragging(true);
              applyClientY(e.clientY);
            }}
            onPointerMove={(e) => {
              if (dragging) applyClientY(e.clientY);
            }}
            onPointerUp={() => setDragging(false)}
            onPointerCancel={() => setDragging(false)}
            onKeyDown={(e) => {
              if (e.key === "ArrowUp") {
                e.preventDefault();
                onVolumeChange(Math.min(1, effectiveVol + 0.05));
              } else if (e.key === "ArrowDown") {
                e.preventDefault();
                onVolumeChange(Math.max(0, effectiveVol - 0.05));
              }
            }}
            className="relative z-10 flex h-[124px] w-7 cursor-pointer items-center justify-center select-none touch-none"
          >
            <div className="relative h-[104px] w-1 overflow-hidden rounded-full bg-on-background/14">
              <div
                className="absolute inset-x-0 bottom-0 rounded-full bg-accent"
                style={{ height: `${effectiveVol * 100}%` }}
              />
            </div>
            <span
              aria-hidden
              style={{ bottom: `calc(10px + ${effectiveVol} * 104px)` }}
              className={`pointer-events-none absolute left-1/2 size-5 -translate-x-1/2 translate-y-1/2 rounded-full border border-black/10 shadow-[0_1px_3px_rgba(0,0,0,0.32),0_2px_6px_rgba(0,0,0,0.14)] transition-colors ${
                dragging ? "bg-[#e9e9ec]" : "bg-white"
              }`}
            />
          </div>

          <button
            type="button"
            onClick={onToggleMute}
            aria-label={t("player.mute")}
            className="relative z-10 flex size-6 items-center justify-center rounded-full text-text-tertiary transition-colors hover:bg-fill hover:text-on-background"
          >
            <SpeakerGlyph level={effectiveVol} size={13} />
          </button>
        </div>
      )}
    </div>
  );
}

/**
 * Slim horizontal volume slider for Now Playing (mygo-music volumeSlider):
 * thickens smoothly 4px -> 5px on hover/drag and supports wheel scrolling.
 */
export function SlimVolumeSlider({
  volume,
  muted,
  onVolumeChange,
  onToggleMute,
  width = 180,
}: {
  volume: number;
  muted: boolean;
  onVolumeChange: (v: number) => void;
  onToggleMute: () => void;
  width?: number;
}) {
  const [hovered, setHovered] = useState(false);
  const [dragging, setDragging] = useState(false);
  const barRef = useRef<HTMLDivElement>(null);
  const effectiveVol = muted ? 0 : volume;
  const hot = hovered || dragging;

  const applyClientX = (clientX: number) => {
    const el = barRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    onVolumeChange(Math.max(0, Math.min(1, (clientX - rect.left) / Math.max(1, rect.width))));
  };

  const handleWheel = (e: React.WheelEvent) => {
    e.preventDefault();
    const d = wheelVolumeDelta(e);
    if (d !== 0) onVolumeChange(Math.max(0, Math.min(1, effectiveVol + d)));
  };

  return (
    <div className="flex items-center justify-center gap-2" onWheel={handleWheel}>
      <button
        type="button"
        onClick={onToggleMute}
        aria-label={t("player.mute")}
        className="flex size-8 items-center justify-center rounded-full text-white/70 transition-colors hover:text-white"
      >
        <SpeakerGlyph level={effectiveVol} size={16} />
      </button>
      <div
        ref={barRef}
        role="slider"
        tabIndex={0}
        aria-label={t("player.volume")}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(effectiveVol * 100)}
        style={{ width }}
        onPointerEnter={() => setHovered(true)}
        onPointerLeave={() => setHovered(false)}
        onPointerDown={(e) => {
          if (e.button !== 0) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          setDragging(true);
          applyClientX(e.clientX);
        }}
        onPointerMove={(e) => {
          if (dragging) applyClientX(e.clientX);
        }}
        onPointerUp={() => setDragging(false)}
        onPointerCancel={() => setDragging(false)}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight") onVolumeChange(Math.min(1, effectiveVol + 0.05));
          else if (e.key === "ArrowLeft") onVolumeChange(Math.max(0, effectiveVol - 0.05));
        }}
        className="relative flex h-5 cursor-pointer items-center select-none touch-none"
      >
        <div
          className="relative w-full overflow-hidden rounded-full bg-white/18 transition-[height] duration-150"
          style={{ height: hot ? 5 : 4 }}
        >
          <div
            className="h-full rounded-full bg-white/75 transition-colors"
            style={{ width: `${Math.max(hot ? 3 : 2, effectiveVol * 100)}%` }}
          />
        </div>
      </div>
    </div>
  );
}

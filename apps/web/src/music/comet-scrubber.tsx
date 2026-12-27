// Comet progress scrubber with bass-reactive glowing playhead, rising smoke wisps,
// hover/drag timestamp preview, plus AppKit-style vertical Volume Popover and slim horizontal slider,
// faithfully crafted after mygo-music/internal/app/ui_player.go.
import { formatTrackTime } from "@mavio/client-ts";
import { useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import type { MusicAudioEngine } from "./audio-engine.ts";

function lineRandom(seed: number, offset: number): number {
  const x = Math.sin(seed + offset) * 10000;
  return x - Math.floor(x);
}

const SMOKE_LIFE = 1.4;
const SMOKE_WISPS = 24;

export function CometScrubber({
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

  const effectiveMs = dragMs !== null ? dragMs : positionMs;
  const ratio = durationMs > 0 ? Math.max(0, Math.min(1, effectiveMs / durationMs)) : 0;
  const hot = hovered || dragging;

  const stateRef = useRef({ ratio, playing, loading, dragging, smokeColor });
  stateRef.current = { ratio, playing, loading, dragging, smokeColor };

  // Comet glow + rising bass-reactive smoke wisps on canvas overlay (~30fps matching mygo-music).
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const reduced = typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    if (reduced) return;

    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    let raf = 0;
    let lastDraw = 0;
    let smoothBass = 0;
    let smokeOpacity = 0;
    const bins = new Uint8Array(new ArrayBuffer(64));

    const draw = (now: number) => {
      raf = requestAnimationFrame(draw);
      if (now - lastDraw < 31) return;
      lastDraw = now;

      const { ratio: frac, playing: isPlaying, loading: isLoading, dragging: isDragging, smokeColor: smCol } = stateRef.current;
      const wantSmoke = isPlaying && !isLoading && !isDragging && frac > 0.002 ? 1 : 0;
      smokeOpacity += (wantSmoke - smokeOpacity) * 0.1;
      if (Math.abs(wantSmoke - smokeOpacity) < 0.005) smokeOpacity = wantSmoke;

      const dpr = Math.min(2, window.devicePixelRatio || 1);
      const rect = canvas.getBoundingClientRect();
      const cw = Math.max(1, Math.round(rect.width * dpr));
      const ch = Math.max(1, Math.round(rect.height * dpr));
      if (canvas.width !== cw || canvas.height !== ch) {
        canvas.width = cw;
        canvas.height = ch;
      }
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, rect.width, rect.height);

      if (smokeOpacity < 0.01) return;

      let rawBass = 0;
      if (isPlaying && engine.getFrequencyData(bins)) {
        for (let i = 0; i < 6; i++) rawBass += (bins[i] ?? 0) / 255;
        rawBass /= 6;
      }
      smoothBass += (rawBass - smoothBass) * 0.25;

      const padX = 16;
      const trackW = Math.max(1, rect.width - padX * 2);
      const headX = padX + trackW * frac;
      const cy = rect.height - height / 2 - 4;
      const tSec = now / 1000;
      const interval = SMOKE_LIFE / SMOKE_WISPS;
      const first = Math.floor(tSec / interval);

      // Rising curling wisps drifting back from the playhead.
      for (let j = 0; j < SMOKE_WISPS; j++) {
        const k = first - j;
        const age = tSec - k * interval;
        if (age < 0 || age > SMOKE_LIFE) continue;
        if (lineRandom(k, 5) > 0.6 + 0.4 * smoothBass) continue;
        const f = age / SMOKE_LIFE;
        const wx = headX - age * (12 + 22 * lineRandom(k, 1));
        const wy =
          cy -
          age * (12 + 18 * lineRandom(k, 2)) +
          Math.sin(age * (2.5 + 2 * lineRandom(k, 3)) + lineRandom(k, 4) * Math.PI * 2) * 6 * f;
        const radius = 2.5 + f * (9 + 8 * lineRandom(k, 4));
        const alpha = 0.44 * Math.pow(1 - f, 1.4) * smokeOpacity * (0.75 + 0.5 * smoothBass);
        if (alpha < 0.01 || wx < -20) continue;
        const grad = ctx.createRadialGradient(wx, wy, 0, wx, wy, radius);
        grad.addColorStop(0, smCol);
        grad.addColorStop(1, "rgba(0,0,0,0)");
        ctx.save();
        ctx.globalAlpha = alpha;
        ctx.fillStyle = grad;
        ctx.beginPath();
        ctx.arc(wx, wy, radius, 0, Math.PI * 2);
        ctx.fill();
        ctx.restore();
      }

      // Luminous glowing head & white-hot core pulsing with the bass.
      const glowR = 9 + 8 * smoothBass;
      const headGrad = ctx.createRadialGradient(headX, cy, 0, headX, cy, glowR);
      headGrad.addColorStop(0, "#ffffff");
      headGrad.addColorStop(0.36, smCol);
      headGrad.addColorStop(1, "rgba(0,0,0,0)");
      ctx.save();
      ctx.globalAlpha = 0.92 * smokeOpacity;
      ctx.fillStyle = headGrad;
      ctx.beginPath();
      ctx.arc(headX, cy, glowR, 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    };

    raf = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(raf);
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
      {/* Smoke canvas extends beyond edges so playhead glow never clips at 0% or 100% */}
      <canvas
        ref={canvasRef}
        aria-hidden
        style={{ height: height + 34, width: "calc(100% + 32px)", left: -16, bottom: -4 }}
        className="pointer-events-none absolute"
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

      {/* Base track */}
      <div
        className="relative w-full overflow-visible rounded-full transition-[height] duration-150"
        style={{ height: hot ? 6 : 4, backgroundColor: trackColor }}
      >
        {/* Buffered / downloaded progress band (matching mygo-music ui_player.go) */}
        {bufferedRatio > 0.005 && (
          <div
            aria-hidden
            className="pointer-events-none absolute inset-y-0 left-0 rounded-full transition-[width,opacity] duration-300 ease-out"
            style={{
              width: `${Math.min(100, Math.max(0, bufferedRatio * 100))}%`,
              backgroundColor: bufferColor,
              opacity: bufferedRatio >= 0.995 ? 0.65 : 1,
            }}
          />
        )}

        {/* Played fill (luminous comet streak when playing) */}
        <div
          className="relative h-full rounded-full"
          style={{
            width: `${ratio * 100}%`,
            background:
              playing && !loading && !dragging
                ? `linear-gradient(90deg, ${trackColor} 0%, ${fillColor} 62%, ${smokeColor} 100%)`
                : fillColor,
          }}
        />

        {/* Hover / drag circular knob */}
        <span
          className="pointer-events-none absolute top-1/2 rounded-full shadow-[0_1px_4px_rgba(0,0,0,0.35)] transition-[transform,opacity] duration-150"
          style={{
            left: `${ratio * 100}%`,
            width: 12,
            height: 12,
            backgroundColor: fillColor,
            transform: `translate(-50%, -50%) scale(${hot ? 1 : 0})`,
            opacity: hot ? 1 : 0,
          }}
        />
      </div>
    </div>
  );
}

/** Smooth trackpad vs discrete mouse-wheel volume delta (matching mygo-music volumeScroll). */
function wheelVolumeDelta(e: React.WheelEvent): number {
  // Touchpad emits small fractional deltaY values; mouse wheels emit larger notched steps.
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
    const pad = 10; // half of 20px knob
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
          className="absolute bottom-full left-1/2 z-50 mb-3 flex w-[52px] -translate-x-1/2 flex-col items-center gap-2 rounded-xl border border-border/85 bg-surface-overlay/96 py-3 shadow-[0_10px_28px_-4px_rgba(0,0,0,0.28)] backdrop-blur-2xl"
        >
          <span className="text-[11px] font-medium text-text-secondary tabular-nums">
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
            className="relative flex h-[124px] w-7 cursor-pointer items-center justify-center select-none touch-none"
          >
            {/* Track rail */}
            <div className="relative h-[104px] w-1 overflow-hidden rounded-full bg-on-background/14">
              <div
                className="absolute inset-x-0 bottom-0 rounded-full bg-accent"
                style={{ height: `${effectiveVol * 100}%` }}
              />
            </div>
            {/* Tactile 20px circular knob */}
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
            className="flex size-6 items-center justify-center rounded-full text-text-tertiary transition-colors hover:bg-fill hover:text-on-background"
          >
            <SpeakerGlyph level={effectiveVol} size={13} />
          </button>

          {/* Pointing downward arrow */}
          <span
            aria-hidden
            className="pointer-events-none absolute -bottom-1.5 left-1/2 size-3 -translate-x-1/2 rotate-45 border-r border-b border-border/85 bg-surface-overlay"
          />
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
        className="flex size-8 items-center justify-center rounded-full text-white/70 transition-colors hover:bg-white/10 hover:text-white"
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

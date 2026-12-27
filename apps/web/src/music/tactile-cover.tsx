// Tactile Now Playing artwork deck:
// 1. Cover mode: 3D perspective pointer tilt, sweeping specular glare, breathing pause scale,
//    and horizontal drag/fling to skip tracks (mygo-music/internal/app/ui_cover.go).
// 2. Vinyl mode: spinning 33⅓ RPM grooved turntable with articulated tonearm tracking song progress
//    and glowing strobe lamp (mygo-music/internal/app/ui_retro.go).
// 3. Cassette mode: retro shell tinted with cover hue, handwritten-style label, and dual tape reels
//    whose magnetic tape transfers physically from left reel to right reel as the track plays.
import { useRef, useState } from "react";

import type { CoverStyle } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { type RGB, rgbCss } from "./ambient-backdrop.tsx";

export function TactileCover({
  coverUrl,
  title,
  artist,
  playing,
  progress,
  tint,
  styleMode,
  onNext,
  onPrev,
}: {
  coverUrl?: string;
  title: string;
  artist: string;
  playing: boolean;
  progress: number;
  tint: RGB;
  styleMode: CoverStyle;
  onNext: () => void;
  onPrev: () => void;
}) {
  const boxRef = useRef<HTMLDivElement>(null);
  const [hovered, setHovered] = useState(false);
  const [tilt, setTilt] = useState({ rx: 0, ry: 0, gx: 50, gy: 50 });
  const [dragX, setDragX] = useState(0);
  const [dragging, setDragging] = useState(false);
  const dragStartRef = useRef<{ x: number; w: number } | null>(null);

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const el = boxRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    if (dragging && dragStartRef.current) {
      const dx = e.clientX - dragStartRef.current.x;
      // Soft rubberband resistance beyond 45% width.
      const maxD = rect.width * 0.55;
      const rubber = Math.sign(dx) * Math.min(Math.abs(dx), maxD * (1 - Math.exp(-Math.abs(dx) / maxD)));
      setDragX(rubber);
      return;
    }
    const nx = ((e.clientX - rect.left) / Math.max(1, rect.width)) * 2 - 1;
    const ny = ((e.clientY - rect.top) / Math.max(1, rect.height)) * 2 - 1;
    setTilt({
      rx: -ny * 7,
      ry: nx * 7,
      gx: ((e.clientX - rect.left) / Math.max(1, rect.width)) * 100,
      gy: ((e.clientY - rect.top) / Math.max(1, rect.height)) * 100,
    });
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    const rect = e.currentTarget.getBoundingClientRect();
    e.currentTarget.setPointerCapture(e.pointerId);
    dragStartRef.current = { x: e.clientX, w: rect.width };
    setDragging(true);
  };

  const finishDrag = () => {
    if (!dragging) return;
    const w = dragStartRef.current?.w ?? 360;
    const dx = dragX;
    dragStartRef.current = null;
    setDragging(false);
    setDragX(0);
    if (dx < -w * 0.28) onNext();
    else if (dx > w * 0.28) onPrev();
  };

  // Breathing scale: shrinks gently to 0.88 when paused in Cover mode, rises slightly on hover.
  const breatheScale = styleMode === "cover" ? (playing ? 1 : 0.88) * (hovered && !dragging ? 1.02 : 1) : hovered && !dragging ? 1.015 : 1;
  const swingDeg = (dragX / 360) * 16;
  const ry = dragging ? swingDeg : hovered ? tilt.ry : 0;
  const rx = dragging ? 0 : hovered ? tilt.rx : 0;
  const dragFade = Math.max(0.25, 1 - Math.abs(dragX) / 420);

  return (
    <div
      ref={boxRef}
      onPointerEnter={() => setHovered(true)}
      onPointerLeave={() => {
        setHovered(false);
        setTilt({ rx: 0, ry: 0, gx: 50, gy: 50 });
      }}
      onPointerMove={handlePointerMove}
      onPointerDown={handlePointerDown}
      onPointerUp={finishDrag}
      onPointerCancel={finishDrag}
      style={{
        transform: `translate3d(${dragX}px, 0, 0) perspective(900px) rotateX(${rx}deg) rotateY(${ry}deg) scale(${breatheScale})`,
        opacity: dragFade,
        transition: dragging
          ? "none"
          : "transform 520ms cubic-bezier(0.22, 1, 0.36, 1), opacity 300ms ease",
      }}
      className="relative aspect-square w-full cursor-grab select-none touch-none active:cursor-grabbing"
    >
      {styleMode === "vinyl" ? (
        <VinylDeck coverUrl={coverUrl} title={title} playing={playing} progress={progress} tint={tint} />
      ) : styleMode === "cassette" ? (
        <CassetteDeck coverUrl={coverUrl} title={title} artist={artist} playing={playing} progress={progress} tint={tint} />
      ) : (
        <div className="relative size-full overflow-hidden rounded-2xl shadow-[0_30px_60px_-12px_rgba(0,0,0,0.58)] ring-1 ring-white/12">
          <Artwork src={coverUrl} alt={title} icon="music" className="size-full rounded-2xl" />
          {/* Specular pointer glare following the cursor */}
          <div
            aria-hidden
            className="pointer-events-none absolute inset-0 rounded-2xl transition-opacity duration-300"
            style={{
              opacity: hovered && !dragging ? 1 : 0,
              background: `radial-gradient(circle at ${tilt.gx}% ${tilt.gy}%, rgba(255,255,255,0.28) 0%, rgba(255,255,255,0.06) 36%, rgba(255,255,255,0) 68%)`,
            }}
          />
        </div>
      )}
    </div>
  );
}

/** Spinning 33⅓ RPM Vinyl Turntable with articulated tonearm & strobe lamp. */
function VinylDeck({
  coverUrl,
  title,
  playing,
  progress,
  tint,
}: {
  coverUrl?: string;
  title: string;
  playing: boolean;
  progress: number;
  tint: RGB;
}) {
  // Tonearm angle: rests at 0deg beside record when paused; sweeps 24deg -> 43deg across grooves while playing.
  const armAngle = playing ? 24 + Math.max(0, Math.min(1, progress)) * 19 : 0;

  return (
    <div
      className="relative flex size-full items-center justify-center overflow-hidden rounded-2xl border border-white/10 shadow-[0_30px_60px_-12px_rgba(0,0,0,0.65)]"
      style={{
        background: "linear-gradient(145deg, #25262b 0%, #16171a 55%, #0f1012 100%)",
      }}
    >
      {/* Subtle brushed deck sheen */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 opacity-30"
        style={{
          background: "linear-gradient(125deg, rgba(255,255,255,0.16) 0%, transparent 40%, rgba(0,0,0,0.35) 100%)",
        }}
      />

      {/* Glowing strobe lamp (bottom left) */}
      <div className="absolute bottom-[10%] left-[8.5%] flex items-center gap-2">
        <span
          className="size-2.5 rounded-full transition-all duration-500"
          style={{
            backgroundColor: playing ? "#ff6a4a" : "#4a1d18",
            boxShadow: playing ? "0 0 14px 4px rgba(255,90,50,0.75)" : "none",
          }}
        />
        <span className="font-mono text-[9px] font-bold tracking-widest text-white/45">33⅓</span>
      </div>

      {/* Platter & spinning grooved record */}
      <div className="relative -ml-[5%] aspect-square w-[80%] rounded-full border-[3px] border-[#3d3e45] bg-[#0b0b0d] p-[2%] shadow-[0_14px_34px_rgba(0,0,0,0.75)]">
        <div
          className="relative flex size-full items-center justify-center rounded-full"
          style={{
            background:
              "repeating-radial-gradient(circle at center, #111114 0px, #111114 2px, #1a1a1f 2.6px, #111114 4px)",
            animation: "spin 4.2s linear infinite",
            animationPlayState: playing ? "running" : "paused",
          }}
        >
          {/* Diagonal vinyl light reflections */}
          <div
            aria-hidden
            className="pointer-events-none absolute inset-0 rounded-full opacity-35"
            style={{
              background:
                "conic-gradient(from 35deg, transparent 0deg, rgba(255,255,255,0.22) 22deg, transparent 48deg, transparent 180deg, rgba(255,255,255,0.18) 202deg, transparent 230deg)",
            }}
          />

          {/* Center printed cover label */}
          <div
            className="relative size-[40%] overflow-hidden rounded-full border-2 border-black/60 shadow-inner"
            style={{ backgroundColor: rgbCss(tint) }}
          >
            {coverUrl && <img src={coverUrl} alt={title} className="size-full object-cover" />}
            {/* Matte paper vignette */}
            <div
              aria-hidden
              className="pointer-events-none absolute inset-0 rounded-full"
              style={{
                background:
                  "radial-gradient(circle, transparent 62%, rgba(0,0,0,0.42) 100%), linear-gradient(135deg, rgba(255,255,255,0.15), rgba(0,0,0,0.2))",
              }}
            />
          </div>

          {/* Chrome center spindle */}
          <span
            aria-hidden
            className="absolute size-3 rounded-full shadow-[0_1px_3px_rgba(0,0,0,0.7)]"
            style={{
              background: "radial-gradient(circle at 35% 30%, #ffffff 0%, #a5a5ac 48%, #34343a 100%)",
            }}
          />
        </div>
      </div>

      {/* Articulated metallic tonearm (top right pivot) */}
      <div
        aria-hidden
        className="pointer-events-none absolute top-[11%] right-[11%] origin-[50%_18%] transition-transform duration-700 ease-out"
        style={{
          width: "16%",
          height: "64%",
          transform: `rotate(${armAngle}deg)`,
          filter: playing
            ? "drop-shadow(3px 6px 6px rgba(0,0,0,0.55))"
            : "drop-shadow(7px 14px 10px rgba(0,0,0,0.45))",
        }}
      >
        {/* Pivot base */}
        <div className="mx-auto flex size-10 items-center justify-center rounded-full border border-white/20 bg-gradient-to-br from-[#52545c] to-[#1e1f23] shadow-lg">
          <div className="size-4 rounded-full bg-gradient-to-br from-[#d0d2d8] to-[#565860]" />
        </div>
        {/* Arm tube */}
        <div className="mx-auto -mt-2 h-[74%] w-1.5 rounded-full bg-gradient-to-r from-[#8d9099] via-[#e2e4ea] to-[#5a5c64]" />
        {/* Cartridge headshell */}
        <div className="mx-auto -mt-1 h-6 w-3.5 rotate-[14deg] rounded-sm border border-white/20 bg-[#232429] shadow" />
      </div>
    </div>
  );
}

/** Retro Cassette Deck with dual spinning reels and physically transferring tape radius. */
function CassetteDeck({
  coverUrl,
  title,
  artist,
  playing,
  progress,
  tint,
}: {
  coverUrl?: string;
  title: string;
  artist: string;
  playing: boolean;
  progress: number;
  tint: RGB;
}) {
  const p = Math.max(0, Math.min(1, progress));
  // Physical conservation of tape area: r = sqrt(r_hub^2 + (r_full^2 - r_hub^2) * frac).
  const leftTapePct = Math.sqrt(0.32 * 0.32 + (1 - 0.32 * 0.32) * (1 - p));
  const rightTapePct = Math.sqrt(0.32 * 0.32 + (1 - 0.32 * 0.32) * p);

  return (
    <div className="flex size-full items-center justify-center">
      <div
        className="relative flex aspect-[1.58/1] w-full flex-col justify-between overflow-hidden rounded-2xl border border-white/15 p-[5.5%] shadow-[0_30px_60px_-12px_rgba(0,0,0,0.65)]"
        style={{
          background: `linear-gradient(155deg, ${rgbCss(tint, 0.92)} 0%, #1b1b20 100%)`,
        }}
      >
        {/* Corner cassette screws */}
        {(["top-2.5 left-2.5", "top-2.5 right-2.5", "bottom-2.5 left-2.5", "bottom-2.5 right-2.5"] as const).map((pos) => (
          <span key={pos} aria-hidden className={`absolute ${pos} size-2 rounded-full bg-black/45 ring-1 ring-white/20`} />
        ))}

        {/* Paper label strip at top */}
        <div className="flex items-center gap-3 rounded-xl bg-[#f4efe4] px-3.5 py-2.5 text-[#1a1f36] shadow-inner">
          <div className="size-11 shrink-0 overflow-hidden rounded-lg bg-black/10 shadow-sm">
            {coverUrl && <img src={coverUrl} alt={title} className="size-full object-cover" />}
          </div>
          <div className="min-w-0 flex-1 border-b border-[#1a1f36]/15 pb-1">
            <div className="truncate text-sm font-bold tracking-tight text-[#1d2a6b]">{title}</div>
            <div className="truncate text-xs font-medium text-[#1d2a6b]/70">{artist || "SIDE A · HI-FI"}</div>
          </div>
          <span className="shrink-0 font-mono text-[10px] font-extrabold tracking-wider text-[#c73c2e]">A·90</span>
        </div>

        {/* Transparent reel window */}
        <div className="relative mx-auto my-2 flex h-[40%] w-[78%] items-center justify-between overflow-hidden rounded-full border border-white/15 bg-[#121215] px-[10%] shadow-inner">
          {[
            { id: "L", tape: leftTapePct },
            { id: "R", tape: rightTapePct },
          ].map((reel) => (
            <div key={reel.id} className="relative flex aspect-square h-[88%] items-center justify-center">
              {/* Wound magnetic brown tape ring */}
              <div
                className="absolute rounded-full bg-[#2e1e15] shadow-[inset_0_0_8px_rgba(0,0,0,0.85)]"
                style={{
                  width: `${Math.round(reel.tape * 100)}%`,
                  height: `${Math.round(reel.tape * 100)}%`,
                }}
              />
              {/* Spinning white toothed hub */}
              <div
                className="relative flex size-[44%] items-center justify-center rounded-full border-2 border-[#d8d8de] bg-[#141418]"
                style={{
                  animation: "spin 2.4s linear infinite",
                  animationPlayState: playing ? "running" : "paused",
                }}
              >
                <span className="h-full w-0.5 bg-[#d8d8de]" />
                <span className="absolute h-0.5 w-full bg-[#d8d8de]" />
                <span className="absolute size-2 rounded-full bg-[#141418]" />
              </div>
            </div>
          ))}
        </div>

        {/* Trapezoid magnetic head housing at foot */}
        <div className="mx-auto flex h-[15%] w-[58%] items-center justify-around rounded-t-xl border-t border-x border-white/12 bg-black/35 px-4">
          <span className="size-2 rounded-full bg-black/60 ring-1 ring-white/15" />
          <span className="h-1.5 w-10 rounded-full bg-white/15" />
          <span className="size-2 rounded-full bg-black/60 ring-1 ring-white/15" />
        </div>
      </div>
    </div>
  );
}

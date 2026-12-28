// Tactile Now Playing artwork deck modeled after mygo-music/internal/app/ui_cover.go & ui_retro.go:
// 1. Cover mode: 3D perspective pointer tilt, sweeping specular glare, breathing pause scale,
//    directional spring slide on track changes, pointer drag/fling & two-finger trackpad swipe to skip.
// 2. Vinyl mode: 33⅓ RPM grooved turntable whose rotation tracks positionMs (200°/s),
//    with stroboscopic platter dots, START/33/45 markings, warm orange strobe lamp, and
//    articulated S-curve tonearm with lift-reactive shadow tracking song progress.
// 3. Cassette mode: matte retro shell with cream ruled paper label, italic blue-ink title/artist,
//    cover-tinted color stripes, mini cover stamp, and position-synced reels (150°/s) whose
//    conic-lit magnetic tape transfers physically from left spool to right spool.
import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { Icon } from "../icon.tsx";
import type { CoverStyle } from "../prefs.ts";
import { mixRgb, type RGB, rgbCss } from "./ambient-backdrop.tsx";
import { isCoverLoaded, markCoverLoaded } from "./cover-cache.ts";
import { useMusicPlayer } from "./music-context.tsx";

/**
 * Zero-blank player artwork:
 * - Renders synchronously at opacity 1 when the high-res URL is already cached/decoded.
 * - Falls back seamlessly to the cached low-res `previewUrl` (160px) while 800px downloads.
 * - Uses a soft cover-tinted backdrop instead of a stark blank gray box when uncached.
 */
function SmoothCoverImage({
  src,
  previewUrl,
  alt,
  tint,
  className = "",
}: {
  src?: string;
  previewUrl?: string;
  alt: string;
  tint: RGB;
  className?: string;
}) {
  const imgRef = useRef<HTMLImageElement>(null);
  const [loaded, setLoaded] = useState(() => isCoverLoaded(src));
  const [failed, setFailed] = useState(false);

  // Sync loaded state immediately when src changes (including browser-cached hits
  // that already completed before React committed).
  useLayoutEffect(() => {
    setFailed(false);
    if (!src) {
      setLoaded(false);
      return;
    }
    if (isCoverLoaded(src)) {
      setLoaded(true);
      return;
    }
    const el = imgRef.current;
    if (el && el.complete && el.naturalWidth > 0) {
      markCoverLoaded(src);
      setLoaded(true);
    } else {
      setLoaded(false);
    }
  }, [src]);

  const showPreview = !!previewUrl && previewUrl !== src && (!loaded || failed);

  return (
    <div
      className={`relative overflow-hidden ${className}`}
      style={{
        background: `linear-gradient(145deg, ${rgbCss(mixRgb(tint, { r: 255, g: 255, b: 255 }, 0.08), 0.55)}, ${rgbCss(mixRgb(tint, { r: 0, g: 0, b: 0 }, 0.45), 0.85)})`,
      }}
    >
      {!src && !previewUrl && (
        <div className="absolute inset-0 flex items-center justify-center text-white/35">
          <Icon name="music" size={44} />
        </div>
      )}
      {showPreview && (
        <img
          src={previewUrl}
          alt=""
          loading="eager"
          decoding="sync"
          draggable={false}
          className="absolute inset-0 size-full scale-[1.02] object-cover blur-[2px]"
        />
      )}
      {src && !failed && (
        <img
          ref={imgRef}
          src={src}
          alt={alt}
          loading="eager"
          fetchPriority="high"
          decoding={loaded ? "sync" : "async"}
          draggable={false}
          onLoad={() => {
            markCoverLoaded(src);
            setLoaded(true);
          }}
          onError={() => setFailed(true)}
          className={`absolute inset-0 size-full object-cover ${loaded ? "opacity-100" : "opacity-0"} ${
            showPreview ? "transition-opacity duration-200 ease-out" : "transition-opacity duration-220 ease-out"
          }`}
        />
      )}
    </div>
  );
}

interface OutgoingCover {
  id: number;
  coverUrl?: string;
  previewUrl?: string;
  title: string;
  tint: RGB;
  dir: number;
  exiting: boolean;
}

export function TactileCover({
  trackKey,
  trackIndex,
  coverUrl,
  previewUrl,
  title,
  artist,
  playing,
  positionMs,
  progress,
  tint,
  styleMode,
  onNext,
  onPrev,
}: {
  trackKey: string;
  trackIndex: number;
  coverUrl?: string;
  previewUrl?: string;
  title: string;
  artist: string;
  playing: boolean;
  positionMs: number;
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
  const [enterOffset, setEnterOffset] = useState(0);
  const [outgoing, setOutgoing] = useState<OutgoingCover | null>(null);
  const dragStartRef = useRef<{ x: number; w: number } | null>(null);
  const swipeRef = useRef<{ acc: number; timer: number | null; locked: boolean }>({ acc: 0, timer: null, locked: false });
  const latestRef = useRef({ coverUrl, previewUrl, title, tint, styleMode });
  latestRef.current = { coverUrl, previewUrl, title, tint, styleMode };
  const prevTrackRef = useRef<{ key: string; idx: number; coverUrl?: string; previewUrl?: string; title: string; tint: RGB }>({
    key: trackKey,
    idx: trackIndex,
    coverUrl,
    previewUrl,
    title,
    tint,
  });
  const exitSeqRef = useRef(0);

  // Keep prevTrackRef's metadata fresh for the currently visible track (e.g. once cover tint resolves).
  if (prevTrackRef.current.key === trackKey) {
    prevTrackRef.current.coverUrl = coverUrl;
    prevTrackRef.current.previewUrl = previewUrl;
    prevTrackRef.current.title = title;
    prevTrackRef.current.tint = tint;
  }

  // Dual-layer directional spring transition matching mygo-music/internal/app/ui_cover.go:
  // useLayoutEffect guarantees outgoing starts at 0px and incoming starts at +dir*130px
  // BEFORE the first paint (zero 1-frame jump).
  useLayoutEffect(() => {
    const prev = prevTrackRef.current;
    if (prev.key === trackKey) return;
    const cur = latestRef.current;
    const dir = trackIndex >= prev.idx ? 1 : -1;
    const snapshot = { ...prev };
    prevTrackRef.current = {
      key: trackKey,
      idx: trackIndex,
      coverUrl: cur.coverUrl,
      previewUrl: cur.previewUrl,
      title: cur.title,
      tint: cur.tint,
    };

    const reduced =
      typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    const slideDist = reduced ? 0 : dir * 130;

    let raf1 = 0;
    let raf2 = 0;
    let timer = 0;

    if (cur.styleMode === "cover" && (snapshot.coverUrl || snapshot.previewUrl)) {
      const id = ++exitSeqRef.current;
      setOutgoing({
        id,
        coverUrl: snapshot.coverUrl,
        previewUrl: snapshot.previewUrl,
        title: snapshot.title,
        tint: snapshot.tint,
        dir: reduced ? 0 : dir,
        exiting: false,
      });
      setEnterOffset(slideDist);
      raf1 = requestAnimationFrame(() => {
        setOutgoing((o) => (o && o.id === id ? { ...o, exiting: true } : o));
        raf2 = requestAnimationFrame(() => setEnterOffset(0));
      });
      timer = window.setTimeout(() => {
        setOutgoing((o) => (o && o.id === id ? null : o));
      }, 480);
    } else {
      setOutgoing(null);
      setEnterOffset(slideDist);
      raf1 = requestAnimationFrame(() => {
        raf2 = requestAnimationFrame(() => setEnterOffset(0));
      });
    }

    return () => {
      cancelAnimationFrame(raf1);
      cancelAnimationFrame(raf2);
      if (timer) window.clearTimeout(timer);
    };
  }, [trackIndex, trackKey]);

  useEffect(() => {
    return () => {
      if (swipeRef.current.timer !== null) window.clearTimeout(swipeRef.current.timer);
    };
  }, []);

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const el = boxRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    if (dragging && dragStartRef.current) {
      const dx = e.clientX - dragStartRef.current.x;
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

  // Two-finger horizontal trackpad swipe over the cover skips tracks (mygo-music ui_cover.go).
  const handleWheel = (e: React.WheelEvent<HTMLDivElement>) => {
    if (Math.abs(e.deltaX) <= Math.abs(e.deltaY) || Math.abs(e.deltaX) < 1) return;
    e.preventDefault();
    const sw = swipeRef.current;
    if (sw.locked) return;
    const w = boxRef.current?.getBoundingClientRect().width ?? 360;
    sw.acc -= e.deltaX;
    const maxD = w * 0.52;
    const rubber = Math.sign(sw.acc) * maxD * (1 - Math.exp(-Math.abs(sw.acc) / maxD));
    setDragX(rubber);
    if (sw.timer !== null) window.clearTimeout(sw.timer);
    sw.timer = window.setTimeout(() => {
      sw.timer = null;
      const acc = sw.acc;
      sw.acc = 0;
      setDragX(0);
      if (acc < -w * 0.34) {
        sw.locked = true;
        onNext();
        window.setTimeout(() => {
          sw.locked = false;
        }, 420);
      } else if (acc > w * 0.34) {
        sw.locked = true;
        onPrev();
        window.setTimeout(() => {
          sw.locked = false;
        }, 420);
      }
    }, 140);
  };

  const breatheScale =
    styleMode === "cover" ? (playing ? 1 : 0.88) * (hovered && !dragging ? 1.02 : 1) : hovered && !dragging ? 1.015 : 1;
  const entering = enterOffset !== 0;
  const totalX = entering ? enterOffset : dragX;
  const swingDeg = (dragX / 360) * 16;
  const ry = dragging || dragX !== 0 ? swingDeg : hovered ? tilt.ry : 0;
  const rx = dragging || dragX !== 0 ? 0 : hovered ? tilt.rx : 0;
  const dragFade = entering ? 0.15 : Math.max(0.25, 1 - Math.abs(dragX) / 420);
  const effectiveScale = entering ? breatheScale * 0.92 : breatheScale;

  return (
    <div className="relative aspect-square w-full">
      {/* Outgoing cover sliding away cleanly during track switch (mygo-music ChildExit) */}
      {styleMode === "cover" && outgoing && (
        <div
          aria-hidden
          style={{
            transform: outgoing.exiting
              ? `translate3d(${-outgoing.dir * 130}px, 0, 0) scale(${breatheScale * 0.91})`
              : `translate3d(0, 0, 0) scale(${breatheScale})`,
            opacity: outgoing.exiting ? 0 : 1,
            transition:
              "transform 460ms cubic-bezier(0.22, 1, 0.36, 1), opacity 320ms ease-out",
          }}
          className="pointer-events-none absolute inset-0 overflow-hidden rounded-[14px] shadow-[0_30px_60px_-12px_rgba(0,0,0,0.58)]"
        >
          <SmoothCoverImage
            src={outgoing.coverUrl}
            previewUrl={outgoing.previewUrl}
            alt=""
            tint={outgoing.tint}
            className="size-full rounded-[14px]"
          />
        </div>
      )}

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
        onWheel={handleWheel}
        style={{
          transform: `translate3d(${totalX}px, 0, 0) perspective(900px) rotateX(${rx}deg) rotateY(${ry}deg) scale(${effectiveScale})`,
          opacity: dragFade,
          transition:
            dragging || entering
              ? "none"
              : "transform 520ms cubic-bezier(0.22, 1, 0.36, 1), opacity 340ms ease",
        }}
        className="relative size-full cursor-grab select-none touch-none active:cursor-grabbing"
      >
        {styleMode === "vinyl" ? (
          <VinylDeck
            coverUrl={coverUrl}
            previewUrl={previewUrl}
            title={title}
            playing={playing}
            positionMs={positionMs}
            progress={progress}
            tint={tint}
          />
        ) : styleMode === "cassette" ? (
          <CassetteDeck
            coverUrl={coverUrl}
            previewUrl={previewUrl}
            title={title}
            artist={artist}
            playing={playing}
            positionMs={positionMs}
            progress={progress}
            tint={tint}
          />
        ) : (
          <div className="relative size-full overflow-hidden rounded-[14px] shadow-[0_30px_60px_-12px_rgba(0,0,0,0.58)]">
            <SmoothCoverImage
              key={trackKey}
              src={coverUrl}
              previewUrl={previewUrl}
              alt={title}
              tint={tint}
              className="size-full rounded-[14px]"
            />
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
    </div>
  );
}

/**
 * Spinning 33⅓ RPM Vinyl Turntable (mygo-music/internal/app/ui_retro.go):
 * Rotation angle tracks live playback time monotonically at 200°/s via rAF
 * (never modulo-wrapping through CSS transitions, so the record never snaps backwards).
 */
function VinylDeck({
  coverUrl,
  previewUrl,
  title,
  playing,
  positionMs,
  progress,
  tint,
}: {
  coverUrl?: string;
  previewUrl?: string;
  title: string;
  playing: boolean;
  positionMs: number;
  progress: number;
  tint: RGB;
}) {
  const { getLivePositionMs } = useMusicPlayer();
  const discRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!playing && discRef.current) {
      discRef.current.style.transform = `rotate(${((positionMs / 1000) * 200).toFixed(2)}deg)`;
    }
  }, [playing, positionMs]);

  useEffect(() => {
    const apply = (ms: number) => {
      if (discRef.current) {
        discRef.current.style.transform = `rotate(${((ms / 1000) * 200).toFixed(2)}deg)`;
      }
    };
    if (!playing) return;
    apply(getLivePositionMs());
    let raf = 0;
    const step = () => {
      apply(getLivePositionMs());
      raf = window.requestAnimationFrame(step);
    };
    raf = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(raf);
  }, [playing, getLivePositionMs]);

  // Tonearm rests beside platter at 0° when paused; tracks outer edge (23°) -> inner label (42°) while playing.
  const armAngle = playing ? 23 + Math.max(0, Math.min(1, progress)) * 19 : 0;

  return (
    <div
      className="relative flex size-full items-center justify-center overflow-hidden rounded-2xl border border-white/12 shadow-[0_30px_60px_-12px_rgba(0,0,0,0.68)]"
      style={{
        background: "linear-gradient(148deg, #2b2c32 0%, #1a1b20 52%, #111216 100%)",
      }}
    >
      {/* Subtle brushed anodized aluminum deck sheen */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 opacity-35"
        style={{
          background:
            "linear-gradient(125deg, rgba(255,255,255,0.18) 0%, transparent 38%, rgba(0,0,0,0.38) 100%)",
        }}
      />

      {/* Bottom-left START / 33 / 45 controls & glowing strobe LED (mygo-music ui_retro.go) */}
      <div className="absolute bottom-[5.5%] left-[5.5%] flex items-end gap-3">
        <div className="flex h-6 w-11 items-center justify-center rounded-[4px] border border-white/10 bg-gradient-to-b from-[#d2d4da] to-[#9b9ea6] shadow-[inset_0_1px_0_rgba(255,255,255,0.6),0_2px_4px_rgba(0,0,0,0.5)]">
          <span className="font-mono text-[8px] font-extrabold tracking-[0.12em] text-black/65">START</span>
        </div>
        <div className="flex items-center gap-2.5 pb-0.5">
          <div className="flex flex-col items-center gap-1">
            <span
              className="size-1.5 rounded-full transition-all duration-500"
              style={{
                backgroundColor: playing ? "#ff6a4a" : "#4a1d18",
                boxShadow: playing ? "0 0 10px 3px rgba(255,106,74,0.8)" : "none",
              }}
            />
            <span className="font-mono text-[8.5px] font-bold tracking-wider text-white/75">33</span>
          </div>
          <div className="flex flex-col items-center gap-1">
            <span className="size-1.5 rounded-full bg-[#3a201c]" />
            <span className="font-mono text-[8.5px] font-bold tracking-wider text-white/40">45</span>
          </div>
        </div>
      </div>

      {/* Warm orange strobe tower light near platter rim */}
      <span
        aria-hidden
        className="pointer-events-none absolute bottom-[22%] left-[9%] size-2.5 rounded-full transition-opacity duration-500"
        style={{
          opacity: playing ? 1 : 0.12,
          backgroundColor: "#ffbda0",
          boxShadow: playing ? "0 0 22px 8px rgba(255,75,40,0.72)" : "none",
        }}
      />

      {/* Machined platter rim + stroboscopic ring + grooved vinyl */}
      <div
        className="relative -mt-[2%] -ml-[6%] aspect-square w-[80%] rounded-full p-[2.2%] shadow-[0_16px_38px_rgba(0,0,0,0.78)]"
        style={{
          background:
            "conic-gradient(from 40deg, #52545d, #9ea1ab, #3c3e45, #8a8d96, #3c3e45, #52545d)",
        }}
      >
        <div className="relative size-full overflow-hidden rounded-full bg-[#0c0c0f]">
          <div
            ref={discRef}
            className="relative flex size-full items-center justify-center rounded-full will-change-transform"
            style={{
              backgroundImage:
                "repeating-radial-gradient(circle at center, #111115 0px, #111115 1.8px, #1d1d23 2.4px, #111115 3.8px)",
            }}
          >
            {/* Center printed matte-paper cover label */}
            <div
              className="relative size-[40%] overflow-hidden rounded-full border-2 border-black/65 shadow-inner"
              style={{ backgroundColor: rgbCss(tint) }}
            >
              {coverUrl || previewUrl ? (
                <SmoothCoverImage
                  src={coverUrl}
                  previewUrl={previewUrl}
                  alt={title}
                  tint={tint}
                  className="size-full rounded-full"
                />
              ) : (
                <div className="absolute inset-x-0 top-[42%] h-[16%] bg-white/25" />
              )}
              <div
                aria-hidden
                className="pointer-events-none absolute inset-0 rounded-full"
                style={{
                  background:
                    "radial-gradient(circle, transparent 62%, rgba(0,0,0,0.42) 100%), linear-gradient(135deg, rgba(255,255,255,0.14), rgba(0,0,0,0.2))",
                }}
              />
            </div>

            {/* Chrome center spindle */}
            <span
              aria-hidden
              className="absolute size-3 rounded-full shadow-[1px_2px_4px_rgba(0,0,0,0.75)]"
              style={{
                background: "radial-gradient(circle at 35% 30%, #ffffff 0%, #a5a5ac 46%, #34343a 100%)",
              }}
            />
          </div>

          {/* Stationary room-light diagonal specular reflections over the spinning grooves */}
          <div
            aria-hidden
            className="pointer-events-none absolute inset-0 rounded-full opacity-40"
            style={{
              background:
                "conic-gradient(from 32deg, transparent 0deg, rgba(255,255,255,0.24) 20deg, transparent 46deg, transparent 180deg, rgba(255,255,255,0.18) 200deg, transparent 228deg)",
            }}
          />
        </div>
      </div>

      {/* Articulated metallic S-curve tonearm with counterweight & lift-reactive shadow */}
      <div
        aria-hidden
        className="pointer-events-none absolute top-[10%] right-[9.5%] origin-[50%_17%] transition-transform duration-700 ease-out"
        style={{
          width: "16%",
          height: "66%",
          transform: `rotate(${armAngle}deg)`,
          filter: playing
            ? "drop-shadow(3px 5px 5px rgba(0,0,0,0.58))"
            : "drop-shadow(8px 15px 11px rgba(0,0,0,0.48))",
        }}
      >
        {/* Counterweight cylinder */}
        <div className="mx-auto -mt-2 h-3.5 w-5 rounded-sm border border-white/15 bg-gradient-to-r from-[#45474e] via-[#8b8e98] to-[#32343a]" />
        {/* Gimbal pivot housing */}
        <div className="mx-auto -mt-1 flex size-10 items-center justify-center rounded-full border border-white/20 bg-gradient-to-br from-[#585a64] to-[#1e1f24] shadow-lg">
          <div className="size-4.5 rounded-full border border-black/35 bg-gradient-to-br from-[#dcdee4] to-[#62646d]" />
        </div>
        {/* Arm tube */}
        <div className="mx-auto -mt-2 h-[72%] w-1.5 rounded-full bg-gradient-to-r from-[#8d9099] via-[#e8eaef] to-[#565860]" />
        {/* Angled cartridge headshell */}
        <div className="mx-auto -mt-1.5 h-6.5 w-3.5 rotate-[15deg] rounded-sm border border-white/22 bg-gradient-to-b from-[#2f3138] to-[#16171b] shadow" />
      </div>
    </div>
  );
}

/**
 * Retro Cassette Deck faithfully crafted after mygo-music/internal/app/ui_retro.go:
 * Cream ruled paper label with italic blue-ink handwriting, cover-tinted color bands,
 * mini cover stamp, and position-synced reels (150°/s) with physically conserved tape area.
 */
function CassetteDeck({
  coverUrl,
  previewUrl,
  title,
  artist,
  playing,
  positionMs,
  progress,
  tint,
}: {
  coverUrl?: string;
  previewUrl?: string;
  title: string;
  artist: string;
  playing: boolean;
  positionMs: number;
  progress: number;
  tint: RGB;
}) {
  const { getLivePositionMs } = useMusicPlayer();
  const reelRefs = useRef<(HTMLDivElement | null)[]>([]);
  const p = Math.max(0, Math.min(1, progress));
  // Physical conservation of wound tape area: r = sqrt(r_hub^2 + (r_full^2 - r_hub^2) * frac).
  const leftTapePct = Math.sqrt(0.32 * 0.32 + (1 - 0.32 * 0.32) * (1 - p));
  const rightTapePct = Math.sqrt(0.32 * 0.32 + (1 - 0.32 * 0.32) * p);
  const stripeLight = mixRgb(tint, { r: 255, g: 255, b: 255 }, 0.4);

  useEffect(() => {
    if (!playing) {
      const tf = `rotate(${((positionMs / 1000) * 150).toFixed(2)}deg)`;
      for (const el of reelRefs.current) {
        if (el) el.style.transform = tf;
      }
    }
  }, [playing, positionMs]);

  useEffect(() => {
    const apply = (ms: number) => {
      const tf = `rotate(${((ms / 1000) * 150).toFixed(2)}deg)`;
      for (const el of reelRefs.current) {
        if (el) el.style.transform = tf;
      }
    };
    if (!playing) return;
    apply(getLivePositionMs());
    let raf = 0;
    const step = () => {
      apply(getLivePositionMs());
      raf = window.requestAnimationFrame(step);
    };
    raf = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(raf);
  }, [playing, getLivePositionMs]);

  return (
    <div className="flex size-full items-center justify-center">
      <div
        className="relative flex aspect-[1.58/1] w-full flex-col justify-between overflow-hidden rounded-[18px] border border-white/14 p-[4.8%] shadow-[0_30px_60px_-12px_rgba(0,0,0,0.68)]"
        style={{
          background: "linear-gradient(160deg, #2d2d33 0%, #1d1d22 52%, #131317 100%)",
        }}
      >
        {/* Corner Philips-head screws */}
        {(["top-2.5 left-2.5", "top-2.5 right-2.5", "bottom-2.5 left-2.5", "bottom-2.5 right-2.5"] as const).map((pos) => (
          <span
            key={pos}
            aria-hidden
            className={`absolute ${pos} size-2.5 rounded-full bg-[#121216] shadow-[inset_0_1px_1px_rgba(255,255,255,0.22)] ring-1 ring-black/60`}
          />
        ))}

        {/* Iconic cream paper cassette label (mygo-music ui_retro.go) */}
        <div className="relative flex flex-1 flex-col justify-between overflow-hidden rounded-[10px] bg-[#f4efe3] shadow-[inset_0_1px_2px_rgba(255,255,255,0.9),0_1px_4px_rgba(0,0,0,0.45)]">
          {/* Handwritten italic blue-ink title & artist on ruled lines */}
          <div className="px-4 pt-2.5 pb-1">
            <div className="truncate border-b border-[#1d2a6b]/18 pb-0.5 text-[15px] leading-snug font-semibold italic text-[#1d2a6b]">
              {title}
            </div>
            <div className="mt-1 truncate border-b border-[#1d2a6b]/14 pb-0.5 text-[11px] leading-snug font-medium italic text-[#1d2a6b]/78">
              {artist || "Side A · High Bias 90"}
            </div>
          </div>

          {/* Middle band: mini cover stamp + transparent dark reel window + bold "A" side marker */}
          <div className="flex items-center gap-2.5 px-3.5 py-1.5">
            {/* Mini printed cover square */}
            <div
              className="size-10 shrink-0 overflow-hidden rounded-[3px] border border-black/25 shadow-sm"
              style={{ backgroundColor: rgbCss(tint) }}
            >
              {(coverUrl || previewUrl) && (
                <SmoothCoverImage
                  src={coverUrl}
                  previewUrl={previewUrl}
                  alt={title}
                  tint={tint}
                  className="size-full"
                />
              )}
            </div>

            {/* Transparent center tape window */}
            <div className="relative flex h-12 flex-1 items-center justify-between overflow-hidden rounded-full border border-black/35 bg-[#141417] px-[10%] shadow-[inset_0_2px_6px_rgba(0,0,0,0.85)]">
              {[
                { id: "L", tape: leftTapePct },
                { id: "R", tape: rightTapePct },
              ].map((reel, idx) => (
                <div key={reel.id} className="relative flex aspect-square h-[125%] items-center justify-center">
                  {/* Wound magnetic brown tape with conic sheen + groove rings */}
                  <div
                    className="absolute rounded-full border border-black/60 shadow-[0_2px_6px_rgba(0,0,0,0.65)]"
                    style={{
                      width: `${Math.round(reel.tape * 100)}%`,
                      height: `${Math.round(reel.tape * 100)}%`,
                      backgroundColor: "#2c1e16",
                      backgroundImage:
                        "conic-gradient(from 135deg, transparent 0deg, rgba(255,220,190,0.22) 85deg, transparent 145deg, transparent 215deg, rgba(255,220,190,0.16) 270deg, transparent 325deg)",
                    }}
                  />
                  {/* Position-synced white 6-tooth hub */}
                  <div
                    ref={(el) => {
                      reelRefs.current[idx] = el;
                    }}
                    className="relative flex size-[42%] items-center justify-center rounded-full border-[2px] border-[#e2e2e8] bg-[#16161a] will-change-transform"
                  >
                    <span className="h-full w-0.5 bg-[#e2e2e8]" />
                    <span className="absolute h-0.5 w-full bg-[#e2e2e8]" />
                    <span className="absolute h-full w-0.5 rotate-45 bg-[#e2e2e8]/65" />
                    <span className="absolute size-2 rounded-full bg-[#16161a]" />
                  </div>
                </div>
              ))}
            </div>

            {/* Bold side marker */}
            <span className="w-7 shrink-0 text-center text-2xl leading-none font-extrabold tracking-tight text-[#2a2420]">
              A
            </span>
          </div>

          {/* Two cover-tinted color bands along the bottom edge of the label */}
          <div className="mt-1 flex flex-col">
            <div className="h-2 w-full" style={{ backgroundColor: rgbCss(tint, 0.88) }} />
            <div className="h-1 w-full" style={{ backgroundColor: rgbCss(stripeLight, 0.88) }} />
          </div>
        </div>

        {/* Bottom trapezoid magnetic head housing */}
        <div className="mx-auto mt-2 flex h-[15%] w-[62%] items-center justify-around rounded-t-xl border-x border-t border-white/10 bg-black/38 px-5">
          <span className="size-2.5 rounded-full bg-[#0e0e11] ring-1 ring-white/18" />
          <span className="h-1.5 w-11 rounded-full bg-white/14" />
          <span className="size-2.5 rounded-full bg-[#0e0e11] ring-1 ring-white/18" />
        </div>
      </div>
    </div>
  );
}

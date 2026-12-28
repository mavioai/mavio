import { type ReactNode, type RefObject, useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon, type IconName } from "../icon.tsx";

// The player on touch screens (docs/clients.md §6.5): swipes for the
// brightness, the volume and seeking, a held press playing faster, the lock,
// the screenshot and the notice of where the playback resumed.

/** How long a sideways swipe across the whole width seeks, in seconds. */
const SWIPE_SEEK = 180;
/** The speed a held press plays at. */
export const HELD_SPEED = 3;
/** How long a press is held before it plays faster, in milliseconds. */
const HOLD_MS = 500;
/** How far a touch moves before it is a swipe, in pixels. */
const SLOP = 16;
/** The edges the system keeps for its own gestures, in pixels. */
const EDGE = 60;

const coarse = typeof matchMedia === "undefined" ? undefined : matchMedia("(pointer: coarse)");

/** Whether the screen is touched rather than pointed at with a mouse. */
export function useTouch(): boolean {
  const [touch, setTouch] = useState(() => coarse?.matches ?? false);
  useEffect(() => {
    if (!coarse) return;
    const change = () => setTouch(coarse.matches);
    coarse.addEventListener("change", change);
    return () => coarse.removeEventListener("change", change);
  }, []);
  return touch;
}

/** A time as hours, minutes and seconds, 00:47:12. */
export function hms(seconds: number): string {
  const s = Number.isFinite(seconds) ? Math.max(Math.floor(seconds), 0) : 0;
  const two = (n: number) => String(n).padStart(2, "0");
  return `${two(Math.floor(s / 3600))}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}`;
}

/** What a swipe or a held press shows at the top of the player. */
type Shown =
  | { kind: "seek"; forward: boolean; target: number; total: number }
  | { kind: "level"; icon: IconName; value: number }
  | { kind: "held" };

/** The touch in progress. */
interface Touch {
  id: number;
  x: number;
  y: number;
  axis?: "seek" | "brightness" | "volume" | "none";
  from: number;
  target?: number;
  held?: number;
  timer?: ReturnType<typeof setTimeout>;
}

/**
 * The surface over a touch screen's video: a tap shows or hides the
 * controls, a double tap seeks ten seconds back on the left half and forward
 * on the right, a held press plays at triple speed, a vertical swipe sets the
 * brightness on the left half and the volume on the right, and a sideways
 * swipe seeks, the screen's width being three minutes. Locked, a tap only
 * shows the lock.
 */
export function TouchSurface({
  video,
  locked,
  busy,
  canSpeed,
  onTap,
  seekTo,
  seekBy,
  onSeekPreview,
}: {
  video: RefObject<HTMLVideoElement | null>;
  locked: boolean;
  /** Whether a panel is open, which a tap closes and which keeps swipes off. */
  busy: boolean;
  /** Whether the speed is the player's to change, not a group's. */
  canSpeed: boolean;
  onTap: () => void;
  seekTo: (s: number) => void;
  seekBy: (s: number) => void;
  onSeekPreview: (s?: number) => void;
}) {
  const el = useRef<HTMLDivElement>(null);
  const touch = useRef<Touch>(undefined);
  const lastTap = useRef<{ at: number; timer?: ReturnType<typeof setTimeout> }>({ at: 0 });
  const [shown, setShown] = useState<Shown>();
  const hideTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  // The page cannot set the screen's brightness: the picture dims instead.
  const [brightness, setBrightness] = useState(1);
  useEffect(
    () => () => {
      clearTimeout(hideTimer.current);
      clearTimeout(lastTap.current.timer);
      clearTimeout(touch.current?.timer);
    },
    [],
  );

  const show = (s?: Shown) => {
    clearTimeout(hideTimer.current);
    setShown(s);
  };
  const fade = () => {
    clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(() => setShown(undefined), 700);
  };

  const end = (tapped: boolean, x: number) => {
    const g = touch.current;
    touch.current = undefined;
    if (!g) return;
    clearTimeout(g.timer);
    const v = video.current;
    if (g.held !== undefined) {
      if (v) v.playbackRate = g.held;
      show(undefined);
      return;
    }
    if (g.axis === "seek") {
      if (g.target !== undefined) seekTo(g.target);
      onSeekPreview(undefined);
      show(undefined);
      return;
    }
    if (g.axis) {
      fade();
      return;
    }
    if (!tapped) return;
    // A second tap soon after the first is a double tap.
    const now = performance.now();
    const last = lastTap.current;
    if (now - last.at < 300) {
      clearTimeout(last.timer);
      last.at = 0;
      if (locked || busy) onTap();
      else seekBy(x < (el.current?.clientWidth ?? 0) / 2 ? -10 : 10);
      return;
    }
    last.at = now;
    last.timer = setTimeout(onTap, 250);
  };

  return (
    <div
      ref={el}
      className="absolute inset-0 touch-none"
      onContextMenu={(e) => e.preventDefault()}
      onPointerDown={(e) => {
        if (touch.current) return;
        const g: Touch = { id: e.pointerId, x: e.clientX, y: e.clientY, from: 0 };
        touch.current = g;
        // A pointer the browser no longer tracks cannot be captured.
        try {
          e.currentTarget.setPointerCapture(e.pointerId);
        } catch {
          // The touch is followed over the surface alone.
        }
        g.timer = setTimeout(() => {
          const v = video.current;
          if (touch.current !== g || g.axis || locked || busy || !canSpeed || !v) return;
          g.held = v.playbackRate;
          v.playbackRate = HELD_SPEED;
          show({ kind: "held" });
        }, HOLD_MS);
      }}
      onPointerMove={(e) => {
        const g = touch.current;
        const v = video.current;
        const box = el.current?.getBoundingClientRect();
        if (!g || g.id !== e.pointerId || !v || !box || g.held !== undefined) return;
        const dx = e.clientX - g.x;
        const dy = e.clientY - g.y;
        if (!g.axis) {
          if (Math.hypot(dx, dy) < SLOP) return;
          clearTimeout(g.timer);
          const y = g.y - box.top;
          if (locked || busy || y < EDGE || y > box.height - EDGE) g.axis = "none";
          else if (Math.abs(dx) > Math.abs(dy)) {
            g.axis = Number.isFinite(v.duration) && v.duration > 0 ? "seek" : "none";
            g.from = v.currentTime;
          } else if (g.x - box.left < box.width / 2) {
            g.axis = "brightness";
            g.from = brightness;
          } else {
            g.axis = "volume";
            g.from = v.muted ? 0 : v.volume;
          }
        }
        if (g.axis === "seek") {
          const target = Math.min(Math.max(g.from + (dx / box.width) * SWIPE_SEEK, 0), v.duration);
          g.target = target;
          onSeekPreview(target);
          show({ kind: "seek", forward: target >= g.from, target, total: v.duration });
        } else if (g.axis === "brightness" || g.axis === "volume") {
          const value = Math.min(Math.max(g.from - dy / (box.height * 0.6), 0), 1);
          if (g.axis === "brightness") setBrightness(value);
          else {
            v.volume = value;
            v.muted = false;
          }
          show({ kind: "level", icon: g.axis === "brightness" ? "lightMode" : value === 0 ? "mute" : "volume", value });
        }
      }}
      onPointerUp={(e) => touch.current?.id === e.pointerId && end(true, e.clientX - (el.current?.getBoundingClientRect().left ?? 0))}
      onPointerCancel={(e) => touch.current?.id === e.pointerId && end(false, 0)}
    >
      {brightness < 1 && <div className="pointer-events-none absolute inset-0 bg-black" style={{ opacity: (1 - brightness) * 0.85 }} />}
      {shown && (
        <div className="pointer-events-none absolute inset-x-0 top-[max(72px,calc(env(safe-area-inset-top)+56px))] flex justify-center">
          {shown.kind === "seek" && (
            <Indicator icon={shown.forward ? "fastForward" : "rewind"}>
              <span className="tabular-nums">
                {hms(shown.target)} / {hms(shown.total)}
              </span>
            </Indicator>
          )}
          {shown.kind === "held" && <FastForwarding />}
          {shown.kind === "level" && (
            <Indicator icon={shown.icon}>
              <span className="block h-1 w-[120px] overflow-hidden rounded-full bg-[var(--player-track-bg)]">
                <span className="block h-full bg-[var(--player-track-played)]" style={{ width: `${shown.value * 100}%` }} />
              </span>
            </Indicator>
          )}
        </div>
      )}
    </div>
  );
}

/** What the player shows at its top for a while: an icon beside its content, in dark glass. */
function Indicator({ icon, children }: { icon?: IconName; children: ReactNode }) {
  return (
    <div role="status" className="flex h-10 items-center gap-3 rounded-full border border-[var(--player-glass-border)] bg-[var(--player-glass)] px-4 type-callout font-semibold text-[var(--player-ink-primary)] backdrop-blur-xl">
      {icon && <Icon name={icon} fill size={18} />}
      {children}
    </div>
  );
}

/** A held press's triple speed: three triangles lit one after another, and what it does. */
function FastForwarding() {
  const [lit, setLit] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => setLit((l) => (l + 1) % 3), 250);
    return () => clearInterval(timer);
  }, []);
  return (
    <Indicator>
      <span className="flex items-center">
        {[0, 1, 2].map((i) => (
          <svg key={i} width="10" height="12" viewBox="0 0 10 12" className={i > 0 ? "-ml-0.5" : ""} aria-hidden>
            <path d="M0 0 L10 6 L0 12 Z" fill="currentColor" fillOpacity={i === lit ? 1 : 0.35} />
          </svg>
        ))}
      </span>
      <span className="tabular-nums">{t("player.fastForwarding", { speed: HELD_SPEED })}</span>
    </Indicator>
  );
}

/** A button at the side of a touch screen's player, in dark glass: the lock and the screenshot. */
export function SideButton({ icon, fill, label, onClick }: { icon: IconName; fill?: boolean; label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-label={label}
      onClick={onClick}
      className="pointer-events-auto flex size-11 items-center justify-center rounded-full border border-[var(--player-glass-border)] bg-[var(--player-glass)] text-[var(--player-ink-primary)] backdrop-blur-xl"
    >
      <Icon name={icon} fill={fill} size={22} />
    </button>
  );
}

/** Where playback resumed, as "Resumed from 00:47:12", and Play from Beginning. */
export function Resumed({ at, onStart, className }: { at: number; onStart: () => void; className: string }) {
  return (
    <div className={`pointer-events-none absolute inset-x-0 flex justify-center ${className}`}>
      <div role="status" className="pointer-events-auto flex h-10 items-center gap-3 rounded-full border border-[var(--player-glass-border)] bg-[var(--player-glass)] px-4 type-footnote text-[var(--player-ink-secondary)] backdrop-blur-xl">
        <span className="tabular-nums">{t("player.resumedFrom", { time: hms(at) })}</span>
        <span className="h-4 w-px bg-[var(--player-glass-border)]" />
        <button type="button" onClick={onStart} className="font-semibold text-[var(--player-accent)] hover:underline">
          {t("item.fromStart")}
        </button>
      </div>
    </div>
  );
}

/** Downloads the picture the video shows as an image, and says whether it could. */
export async function screenshot(v: HTMLVideoElement, name: string): Promise<boolean> {
  if (!v.videoWidth || !v.videoHeight) return false;
  const canvas = document.createElement("canvas");
  canvas.width = v.videoWidth;
  canvas.height = v.videoHeight;
  const context = canvas.getContext("2d");
  if (!context) return false;
  context.drawImage(v, 0, 0);
  // A video from another origin without CORS taints the canvas, which then
  // gives nothing.
  const blob = await new Promise<Blob | null>((done) => {
    try {
      canvas.toBlob(done, "image/jpeg", 0.92);
    } catch {
      done(null);
    }
  });
  if (!blob) return false;
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `${name.replace(/[\\/:*?"<>|]+/g, " ").trim() || "Mavio"} ${hms(v.currentTime).replaceAll(":", "-")}.jpg`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
  return true;
}

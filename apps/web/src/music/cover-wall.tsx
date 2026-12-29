// Living Cover Wall pane inside Now Playing, faithfully crafted after mygo-music/internal/app/ui_wall.go:
// - Top hero band: breathing cover, track title + heart, artist link, radio chip, and live current + next lyric line.
// - Below it: gently swaying rows of queue covers (alternating horizontal drift while playing, settling when paused)
//   with frosted gradient masks top & bottom, pointer-panning support, and glowing active tile ring.
import { lyricLineAt, useLyrics } from "@mavio/client-ts";
import { useNavigate } from "@tanstack/react-router";
import { useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { type RGB, rgbCss } from "./ambient-backdrop.tsx";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";

export function CoverWallPane({
  positionMs,
  accent,
}: {
  positionMs: number;
  accent: RGB;
}) {
  const navigate = useNavigate();
  const {
    server,
    queue,
    index,
    current,
    playing,
    onlineMeta,
    activeStation,
    platformOf,
    coverUrlFor,
    jumpTo,
    toggleOnlineLike,
    exitStation,
    setViewMode,
  } = useMusicPlayer();
  const isOnline = isOnlineTrackId(current?.id);
  const meta = isOnline && current ? onlineMeta[current.id] : undefined;
  const liked = isOnline ? (meta?.liked ?? meta?.track.liked ?? false) : Boolean(current?.userData?.favorite);
  const canLike = !!current && (isOnline ? !!platformOf(meta?.track.pluginId)?.supportsLikeTrack : true);
  const q = useLyrics(server!, current?.id ?? "", !!server && !!current && !isOnline);
  const mp = usePrefs().music;
  const lyricsData = isOnline && current ? onlineMeta[current.id]?.lyrics : q.data;
  const lines = lyricsData?.lines ?? [];
  const activeIdx = lyricsData?.synced ? lyricLineAt(lines, positionMs) : -1;
  const activeLine = activeIdx >= 0 ? lines[activeIdx] : undefined;
  const activeText = activeLine?.text;
  const activeTrans = mp.showTranslation ? activeLine?.translation : undefined;
  const nextText = activeIdx + 1 < lines.length ? lines[activeIdx + 1]?.text : undefined;

  // Pointer drag pan for the wall area (matching mygo-music's tactile wall glide).
  const scrollRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<{ x: number; y: number; sl: number; st: number; moved: boolean } | null>(null);
  const [panning, setPanning] = useState(false);

  // Split queue into rows of ~8 tiles so each row sways gently in alternating directions while playing.
  const rows = useMemo(() => {
    const perRow = queue.length <= 12 ? Math.max(4, queue.length) : 8;
    const out: { item: (typeof queue)[number]; idx: number }[][] = [];
    for (let i = 0; i < queue.length; i += perRow) {
      out.push(queue.slice(i, i + perRow).map((item, k) => ({ item, idx: i + k })));
    }
    return out;
  }, [queue]);

  if (!current) return null;

  const activeCover = coverUrlFor(current, 500);
  const artists = (current.artists.length ? current.artists : current.albumArtists).join(", ");

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Top Hero Band: breathing cover + title/heart + artist + live current & next lyric */}
      <div className="mx-auto flex w-full max-w-4xl shrink-0 items-center justify-center gap-8 px-8 pt-6 pb-4 sm:gap-10">
        <div
          className="size-36 shrink-0 overflow-hidden rounded-2xl shadow-[0_24px_50px_-12px_rgba(0,0,0,0.58)] ring-1 ring-white/15 transition-transform duration-500 sm:size-48"
          style={{ transform: `scale(${playing ? 1 : 0.92})` }}
        >
          <Artwork src={activeCover} alt={current.name} icon="music" className="size-full rounded-2xl" />
        </div>

        <div className="min-w-0 flex-1">
          {activeStation && (
            <button
              type="button"
              onClick={exitStation}
              className="mb-1.5 inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11.5px] font-bold tracking-wide text-white/70 transition-colors hover:bg-white/12 hover:text-white"
            >
              <Icon name="discover" size={12} />
              <span>{activeStation.name}</span>
              <Icon name="close" size={11} className="opacity-65" />
            </button>
          )}
          <div className="flex items-center gap-2">
            <h2 className="min-w-0 truncate text-2xl font-extrabold tracking-[-0.02em] text-white sm:text-[26px]">
              {current.name}
            </h2>
            {canLike && (
              <button
                type="button"
                onClick={() => void toggleOnlineLike(current)}
                aria-label={liked ? t("music.unlike") : t("music.like")}
                className={`flex size-9 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-white/10 ${
                  liked ? "text-[#ff4d6d]" : "text-white/70 hover:text-white"
                }`}
              >
                <Icon name="favorite" fill={liked} size={20} />
              </button>
            )}
          </div>
          <div className="mt-1 truncate text-sm text-white/60">
            {isOnline && meta?.track.artistId ? (
              <button
                type="button"
                onClick={() => {
                  setViewMode("bar");
                  void navigate({
                    to: "/music/artist/$pluginId/$artistId",
                    params: { pluginId: meta.track.pluginId, artistId: meta.track.artistId },
                  });
                }}
                className="transition-colors hover:text-white hover:underline"
              >
                {artists}
              </button>
            ) : (
              <span>{artists}</span>
            )}
          </div>
          {activeText && (
            <div className="mt-3.5 space-y-1">
              <p className="line-clamp-2 text-[17px] leading-snug font-bold text-white/88">{activeText}</p>
              {activeTrans && <p className="line-clamp-1 text-[14px] font-semibold text-white/62">{activeTrans}</p>}
              {nextText && <p className="line-clamp-1 text-[13.5px] font-medium text-white/35">{nextText}</p>}
            </div>
          )}
        </div>
      </div>

      {/* Full-bleed Living Cover Wall with frosted fade masks and alternating swaying rows */}
      <div
        ref={scrollRef}
        onPointerDown={(e) => {
          if (e.button !== 0 || !scrollRef.current) return;
          dragRef.current = {
            x: e.clientX,
            y: e.clientY,
            sl: scrollRef.current.scrollLeft,
            st: scrollRef.current.scrollTop,
            moved: false,
          };
        }}
        onPointerMove={(e) => {
          const d = dragRef.current;
          const el = scrollRef.current;
          if (!d || !el) return;
          const dx = e.clientX - d.x;
          const dy = e.clientY - d.y;
          if (!d.moved && Math.hypot(dx, dy) > 6) {
            d.moved = true;
            setPanning(true);
          }
          if (d.moved) {
            el.scrollLeft = d.sl - dx;
            el.scrollTop = d.st - dy;
          }
        }}
        onPointerUp={() => {
          dragRef.current = null;
          if (panning) window.setTimeout(() => setPanning(false), 60);
        }}
        onPointerCancel={() => {
          dragRef.current = null;
          setPanning(false);
        }}
        className={`min-h-0 flex-1 overflow-auto px-8 py-8 select-none [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ${
          panning ? "cursor-grabbing" : "cursor-grab"
        }`}
        style={{
          maskImage: "linear-gradient(180deg, transparent 0%, black 14%, black 86%, transparent 100%)",
          WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 14%, black 86%, transparent 100%)",
        }}
      >
        <div className="mx-auto flex max-w-6xl flex-col items-center gap-3.5">
          {rows.map((row, rowIdx) => (
            <div
              key={rowIdx}
              className="flex items-center justify-center gap-3.5"
              style={{
                animation: `mavio-wall-sway-${rowIdx % 2 === 0 ? "a" : "b"} ${13 + (rowIdx % 3) * 3}s ease-in-out infinite alternate`,
                animationPlayState: playing ? "running" : "paused",
              }}
            >
              {row.map(({ item, idx }) => {
                const isActive = idx === index;
                const src = coverUrlFor(item, 220);
                return (
                  <button
                    key={`${item.id}-${idx}`}
                    type="button"
                    onClick={() => {
                      if (!panning) jumpTo(idx);
                    }}
                    title={`${item.name} — ${(item.artists.length ? item.artists : item.albumArtists).join(", ")}`}
                    className={`group relative size-[96px] shrink-0 overflow-hidden rounded-[12px] bg-white/8 transition-all duration-300 hover:z-10 hover:scale-[1.07] sm:size-[112px] ${
                      isActive ? "scale-[1.05] shadow-2xl" : "opacity-82 hover:opacity-100"
                    }`}
                    style={
                      isActive
                        ? { boxShadow: `0 0 0 2.5px ${rgbCss(accent)}, 0 14px 32px rgba(0,0,0,0.58)` }
                        : undefined
                    }
                  >
                    <Artwork src={src} alt={item.name} icon="music" className="size-full rounded-[12px]" />
                    <span
                      className={`absolute inset-0 flex items-center justify-center bg-black/40 text-white transition-opacity ${
                        isActive ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                      }`}
                    >
                      {isActive && playing ? (
                        <span className="flex items-end gap-0.5">
                          <span className="h-3 w-0.5 animate-pulse rounded-full bg-white" />
                          <span className="h-4.5 w-0.5 animate-pulse rounded-full bg-white [animation-delay:150ms]" />
                          <span className="h-2.5 w-0.5 animate-pulse rounded-full bg-white [animation-delay:300ms]" />
                        </span>
                      ) : (
                        <Icon name="play" fill size={22} />
                      )}
                    </span>
                  </button>
                );
              })}
            </div>
          ))}
        </div>
      </div>

      <style>{`
        @keyframes mavio-wall-sway-a { from { transform: translate3d(-14px, 0, 0); } to { transform: translate3d(14px, 0, 0); } }
        @keyframes mavio-wall-sway-b { from { transform: translate3d(14px, 0, 0); } to { transform: translate3d(-14px, 0, 0); } }
        @media (prefers-reduced-motion: reduce) {
          [style*="mavio-wall-sway"] { animation: none !important; }
        }
      `}</style>
    </div>
  );
}

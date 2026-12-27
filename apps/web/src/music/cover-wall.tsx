// Interactive Cover Wall pane inside Now Playing, adapted from mygo-music/internal/app/ui_wall.go:
// Top hero displays the active song's breathing cover, title, and live lyric line;
// below it, a full-bleed cover wall of the queue fades smoothly through top/bottom frosted masks.
import { lyricLineAt, useLyrics } from "@mavio/client-ts";

import { Icon } from "../icon.tsx";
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
  const { server, queue, index, current, playing, onlineMeta, coverUrlFor, jumpTo } = useMusicPlayer();
  const isOnline = isOnlineTrackId(current?.id);
  const q = useLyrics(server!, current?.id ?? "", !!server && !!current && !isOnline);
  const lyricsData = isOnline && current ? onlineMeta[current.id]?.lyrics : q.data;
  const lines = lyricsData?.lines ?? [];
  const activeIdx = lyricsData?.synced ? lyricLineAt(lines, positionMs) : -1;
  const activeText = activeIdx >= 0 ? lines[activeIdx]?.text : undefined;
  const nextText = activeIdx + 1 < lines.length ? lines[activeIdx + 1]?.text : undefined;

  if (!current) return null;

  const activeCover = coverUrlFor(current, 500);
  const artists = (current.artists.length ? current.artists : current.albumArtists).join(", ");

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Top Hero Band: breathing cover + title + live lyric line */}
      <div className="mx-auto flex w-full max-w-4xl shrink-0 items-center justify-center gap-8 px-8 pt-10 pb-6">
        <div
          className="size-40 shrink-0 overflow-hidden rounded-2xl shadow-[0_24px_48px_-12px_rgba(0,0,0,0.58)] ring-1 ring-white/15 transition-transform duration-500 sm:size-48"
          style={{ transform: `scale(${playing ? 1 : 0.92})` }}
        >
          <Artwork src={activeCover} alt={current.name} icon="music" className="size-full rounded-2xl" />
        </div>
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-2xl font-extrabold tracking-tight text-white sm:text-3xl">{current.name}</h2>
          <p className="mt-1 truncate text-base text-white/65">{artists}</p>
          {activeText && (
            <div className="mt-4 space-y-1">
              <p className="line-clamp-2 text-lg font-bold text-white/95">{activeText}</p>
              {nextText && <p className="line-clamp-1 text-sm text-white/40">{nextText}</p>}
            </div>
          )}
        </div>
      </div>

      {/* Full-bleed Cover Wall with frosted fade mask along top & bottom */}
      <div
        className="min-h-0 flex-1 overflow-y-auto px-8 py-6 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        style={{
          maskImage: "linear-gradient(180deg, transparent 0%, black 12%, black 88%, transparent 100%)",
          WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 12%, black 88%, transparent 100%)",
        }}
      >
        <div className="mx-auto grid max-w-6xl grid-cols-3 gap-3.5 sm:grid-cols-5 md:grid-cols-7 lg:grid-cols-9">
          {queue.map((item, i) => {
            const isActive = i === index;
            const src = coverUrlFor(item, 220);
            return (
              <button
                key={`${item.id}-${i}`}
                type="button"
                onClick={() => jumpTo(i)}
                title={`${item.name} — ${(item.artists.length ? item.artists : item.albumArtists).join(", ")}`}
                className={`group relative aspect-square overflow-hidden rounded-xl bg-white/8 transition-all duration-300 hover:z-10 hover:scale-105 ${
                  isActive ? "scale-[1.04] shadow-2xl" : "opacity-80 hover:opacity-100"
                }`}
                style={
                  isActive
                    ? { boxShadow: `0 0 0 2.5px ${rgbCss(accent)}, 0 14px 32px rgba(0,0,0,0.55)` }
                    : undefined
                }
              >
                <Artwork src={src} alt={item.name} icon="music" className="size-full rounded-xl" />
                <span
                  className={`absolute inset-0 flex items-center justify-center bg-black/40 text-white transition-opacity ${
                    isActive ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                  }`}
                >
                  <Icon name={isActive && playing ? "pause" : "play"} fill size={22} />
                </span>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}

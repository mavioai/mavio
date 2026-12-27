// Full-Screen Listening Mode (docs/music.md §6.1):
// cover-driven WCAG palette backdrop, live canvas spectrum visualizer,
// 128-bin waveform seek bar, live karaoke lyrics, queue, and Similar By Ear.
import {
  decodeWaveformPeaks,
  formatTrackTime,
  useFindSimilarByEar,
  useMusicLibraryActions,
} from "@mavio/client-ts";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";
import { DrawerLyrics } from "./queue-drawer.tsx";

export function FullPlayer() {
  const {
    server,
    queue,
    index,
    current,
    analysis,
    playing,
    positionMs,
    durationMs,
    shuffle,
    repeat,
    engine,
    coverUrlFor,
    togglePlay,
    next,
    prev,
    seek,
    toggleShuffle,
    cycleRepeat,
    jumpTo,
    setViewMode,
    startSongRadio,
    playTracks,
    enqueue,
  } = useMusicPlayer();

  const [rightTab, setRightTab] = useState<"lyrics" | "queue" | "similar">("lyrics");
  const coverBackdrop = usePrefs().music.coverBackdrop;
  const libActions = useMusicLibraryActions(server);
  const isOnline = isOnlineTrackId(current?.id);
  const similar = useFindSimilarByEar(server, current?.id, 15, rightTab === "similar" && !!current && !isOnline);

  const peaks = useMemo(() => decodeWaveformPeaks(analysis?.waveformPeaks), [analysis?.waveformPeaks]);
  const canvasRef = useRef<HTMLCanvasElement>(null);

  // Real-time 32-bar Web Audio spectrum visualizer.
  useEffect(() => {
    let raf = 0;
    const bins = new Uint8Array(new ArrayBuffer(64));
    const draw = () => {
      const canvas = canvasRef.current;
      if (canvas) {
        const ctx = canvas.getContext("2d");
        if (ctx) {
          const w = canvas.width;
          const h = canvas.height;
          ctx.clearRect(0, 0, w, h);
          const hasAudio = playing && engine.getFrequencyData(bins);
          const bars = 32;
          const gap = 4;
          const barW = (w - gap * (bars - 1)) / bars;
          for (let i = 0; i < bars; i++) {
            const v = hasAudio ? (bins[i] ?? 0) / 255 : 0.06;
            const bh = Math.max(3, v * h);
            ctx.fillStyle = "rgba(255,255,255,0.72)";
            ctx.beginPath();
            ctx.roundRect(i * (barW + gap), h - bh, barW, bh, 2);
            ctx.fill();
          }
        }
      }
      raf = requestAnimationFrame(draw);
    };
    raf = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(raf);
  }, [engine, playing]);

  if (!current || !server) return null;

  const coverUrl = coverUrlFor(current, 800);
  const artists = (current.artists.length ? current.artists : current.albumArtists).join(", ");
  const palette = coverBackdrop ? current.palette : undefined;
  const bgStart = palette?.darkSurface || "#13151d";
  const bgMid = palette?.dominant || "#1f2436";
  const accent = palette?.accent || "#fa2d48";
  const progressRatio = durationMs > 0 ? Math.max(0, Math.min(1, positionMs / durationMs)) : 0;

  return (
    <div
      className="fixed inset-0 z-50 flex flex-col overflow-hidden text-white"
      style={{
        background: `radial-gradient(circle at 22% 25%, ${bgMid} 0%, ${bgStart} 68%, #090a0f 100%)`,
      }}
    >
      {/* Top header */}
      <header className="flex shrink-0 items-center justify-between px-6 py-4">
        <div className="flex items-center gap-2 text-sm text-white/75">
          <Icon name="music" size={18} />
          <span>{current.albumName || t("music.title")}</span>
        </div>
        <button
          type="button"
          onClick={() => setViewMode("bar")}
          aria-label={t("action.close")}
          className="flex size-10 items-center justify-center rounded-full bg-white/10 hover:bg-white/20"
        >
          <Icon name="exitFullScreen" size={20} />
        </button>
      </header>

      {/* Main split */}
      <div className="mx-auto grid min-h-0 w-full max-w-6xl flex-1 grid-cols-1 gap-8 overflow-y-auto px-6 pb-8 lg:grid-cols-2 lg:overflow-hidden">
        {/* Left: Cover art, visualizer, metadata, waveform seek, transport */}
        <div className="flex flex-col items-center justify-center gap-5">
          <div className="relative w-full max-w-sm">
            <Artwork
              src={coverUrl}
              alt={current.name}
              icon="music"
              className="aspect-square w-full rounded-2xl shadow-2xl ring-1 ring-white/15"
            />
          </div>

          <canvas ref={canvasRef} width={360} height={36} className="h-9 w-full max-w-sm opacity-90" />

          <div className="w-full max-w-md text-center">
            <h1 className="truncate text-2xl font-bold">{current.name}</h1>
            <p className="mt-1 truncate text-base text-white/75">{artists}</p>
            {analysis && (
              <div className="mt-2 flex flex-wrap justify-center gap-2 text-xs text-white/70">
                {analysis.bpm > 0 && (
                  <span className="rounded-full bg-white/10 px-2.5 py-0.5">{Math.round(analysis.bpm)} BPM</span>
                )}
                {analysis.musicalKey && (
                  <span className="rounded-full bg-white/10 px-2.5 py-0.5">{analysis.musicalKey}</span>
                )}
                {analysis.loudnessLufs !== 0 && (
                  <span className="rounded-full bg-white/10 px-2.5 py-0.5">{analysis.loudnessLufs.toFixed(1)} LUFS</span>
                )}
              </div>
            )}
          </div>

          {/* Interactive Waveform Seek Bar */}
          <div className="w-full max-w-md">
            <div
              role="slider"
              tabIndex={0}
              aria-label="Waveform Seek"
              aria-valuemin={0}
              aria-valuemax={Math.round(durationMs)}
              aria-valuenow={Math.round(positionMs)}
              onClick={(e) => {
                const rect = e.currentTarget.getBoundingClientRect();
                const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
                seek(ratio * durationMs);
              }}
              className="flex h-12 cursor-pointer items-center gap-[2px]"
            >
              {peaks.length > 0 ? (
                peaks.map((amp, i) => {
                  const barPos = i / peaks.length;
                  const played = barPos <= progressRatio;
                  return (
                    <div
                      key={i}
                      className="flex-1 rounded-full transition-colors"
                      style={{
                        height: `${Math.round(amp * 100)}%`,
                        backgroundColor: played ? accent : "rgba(255,255,255,0.28)",
                      }}
                    />
                  );
                })
              ) : (
                <div className="h-1.5 w-full overflow-hidden rounded-full bg-white/25">
                  <div className="h-full rounded-full" style={{ width: `${progressRatio * 100}%`, backgroundColor: accent }} />
                </div>
              )}
            </div>
            <div className="mt-1 flex justify-between text-xs text-white/65 tabular-nums">
              <span>{formatTrackTime(positionMs)}</span>
              <span>{formatTrackTime(durationMs)}</span>
            </div>
          </div>

          {/* Transport + Actions */}
          <div className="flex items-center gap-4">
            <button
              type="button"
              onClick={toggleShuffle}
              className={`flex size-10 items-center justify-center rounded-full hover:bg-white/10 ${shuffle ? "text-white" : "text-white/50"}`}
            >
              <Icon name="shuffle" size={20} />
            </button>
            <button
              type="button"
              onClick={prev}
              className="flex size-11 items-center justify-center rounded-full hover:bg-white/10"
            >
              <Icon name="previous" fill size={24} />
            </button>
            <button
              type="button"
              onClick={togglePlay}
              className="flex size-14 items-center justify-center rounded-full text-white shadow-lg hover:scale-105 transition-transform"
              style={{ backgroundColor: accent }}
            >
              <Icon name={playing ? "pause" : "play"} fill size={28} />
            </button>
            <button
              type="button"
              onClick={next}
              className="flex size-11 items-center justify-center rounded-full hover:bg-white/10"
            >
              <Icon name="next" fill size={24} />
            </button>
            <button
              type="button"
              onClick={cycleRepeat}
              className={`relative flex size-10 items-center justify-center rounded-full hover:bg-white/10 ${repeat !== RepeatMode.OFF ? "text-white" : "text-white/50"}`}
            >
              <Icon name="loop" size={20} />
              {repeat === RepeatMode.ONE && <span className="absolute right-1.5 bottom-1.5 text-[10px] font-bold">1</span>}
            </button>
          </div>

          {!isOnline && (
            <div className="flex flex-wrap justify-center gap-2">
              <button
                type="button"
                onClick={() => void startSongRadio(server, current)}
                className="inline-flex items-center gap-1.5 rounded-full bg-white/12 px-4 py-1.5 text-sm font-medium hover:bg-white/20"
              >
                <Icon name="discover" size={16} />
                {t("music.songRadio")}
              </button>
              <button
                type="button"
                onClick={() => libActions.add.mutate({ itemId: current.id, pinned: true })}
                className="inline-flex items-center gap-1.5 rounded-full bg-white/12 px-4 py-1.5 text-sm font-medium hover:bg-white/20"
              >
                <Icon name="favorite" size={16} />
                {t("music.addToMyLibrary")}
              </button>
            </div>
          )}
        </div>

        {/* Right: Lyrics / Up Next / Similar By Ear */}
        <div className="flex min-h-80 flex-col overflow-hidden rounded-2xl bg-black/25 ring-1 ring-white/10 backdrop-blur-md">
          <div className="flex gap-1 border-b border-white/10 p-2">
            {(isOnline ? (["lyrics", "queue"] as const) : (["lyrics", "queue", "similar"] as const)).map((tab) => (
              <button
                key={tab}
                type="button"
                onClick={() => setRightTab(tab)}
                className={`flex-1 rounded-xl py-2 text-sm font-semibold transition-colors ${
                  rightTab === tab ? "bg-white/20 text-white" : "text-white/60 hover:text-white"
                }`}
              >
                {tab === "lyrics" ? t("music.lyrics") : tab === "queue" ? t("music.queue") : t("music.byEarTitle")}
              </button>
            ))}
          </div>

          {rightTab === "lyrics" && <DrawerLyrics positionMs={positionMs} onSeek={seek} large />}

          {rightTab === "queue" && (
            <ol className="flex-1 space-y-1 overflow-y-auto p-3">
              {queue.map((item, i) => (
                <li key={`${item.id}-${i}`}>
                  <button
                    type="button"
                    onClick={() => jumpTo(i)}
                    className={`flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left transition-colors ${
                      i === index ? "bg-white/20 font-semibold" : "hover:bg-white/10"
                    }`}
                  >
                    <span className="w-5 text-right text-xs text-white/50">{i + 1}</span>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-sm">{item.name}</div>
                      <div className="truncate text-xs text-white/65">
                        {(item.artists.length ? item.artists : item.albumArtists).join(", ")}
                      </div>
                    </div>
                  </button>
                </li>
              ))}
            </ol>
          )}

          {rightTab === "similar" && (
            <div className="flex-1 space-y-1.5 overflow-y-auto p-3">
              {similar.isPending && <p className="p-4 text-center text-sm text-white/65">…</p>}
              {similar.data?.map((st) => {
                const tr = st.track;
                if (!tr) return null;
                return (
                  <div key={tr.id} className="flex items-center gap-3 rounded-xl px-3 py-2 hover:bg-white/10">
                    <button
                      type="button"
                      onClick={() => playTracks(server, [tr], 0)}
                      className="min-w-0 flex-1 text-left"
                    >
                      <div className="truncate text-sm font-medium">{tr.name}</div>
                      <div className="truncate text-xs text-white/65">
                        {(tr.artists.length ? tr.artists : tr.albumArtists).join(", ")}
                        {st.reason ? ` · ${st.reason}` : ""}
                      </div>
                    </button>
                    <span className="rounded-full bg-white/12 px-2 py-0.5 text-xs tabular-nums">
                      {Math.round(st.similarity * 100)}%
                    </span>
                    <button
                      type="button"
                      onClick={() => enqueue(server, [tr])}
                      aria-label="Add to queue"
                      className="flex size-8 items-center justify-center rounded-full bg-white/10 hover:bg-white/20"
                    >
                      <Icon name="add" size={14} />
                    </button>
                  </div>
                );
              })}
              {similar.isSuccess && (similar.data?.length ?? 0) === 0 && (
                <p className="p-4 text-center text-sm text-white/65">{t("state.empty")}</p>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

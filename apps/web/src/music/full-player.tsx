// Full-Screen Listening Mode (docs/music.md §6.1):
// fluid cover-driven backdrop, live spectrum visualizer, waveform seek bar,
// multi-style lyric stage (Flow / Steps / Tilt), hot track comments, Up Next
// queue, bidirectional like, and Similar By Ear for local tracks.
import {
  decodeWaveformPeaks,
  formatTrackTime,
  isUnauthenticated,
  sizedMusicCover,
  useFindSimilarByEar,
  useLikeOnlineComment,
  useMusicLibraryActions,
  useOnlineTrackComments,
  usePostOnlineComment,
} from "@mavio/client-ts";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";
import { DrawerLyrics, type LyricStageStyle } from "./queue-drawer.tsx";

export function FullPlayer() {
  const navigate = useNavigate();
  const {
    server,
    queue,
    index,
    current,
    analysis,
    onlineMeta,
    activeStation,
    playing,
    positionMs,
    durationMs,
    shuffle,
    repeat,
    engine,
    platformOf,
    promptPlatformSignIn,
    coverUrlFor,
    togglePlay,
    toggleOnlineLike,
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

  const [rightTab, setRightTab] = useState<"lyrics" | "comments" | "queue" | "similar">("lyrics");
  const [stageStyle, setStageStyle] = useState<LyricStageStyle>("flow");
  const [commentText, setCommentText] = useState("");
  const [likedComments, setLikedComments] = useState<Record<string, boolean>>({});
  const coverBackdrop = usePrefs().music.coverBackdrop;
  const libActions = useMusicLibraryActions(server);
  const postComment = usePostOnlineComment(server);
  const likeComment = useLikeOnlineComment(server);
  const isOnline = isOnlineTrackId(current?.id);
  const meta = isOnline && current ? onlineMeta[current.id] : undefined;
  const platCaps = platformOf(meta?.track.pluginId);
  const liked = meta?.liked ?? meta?.track.liked ?? false;
  const canLike = isOnline && !!platCaps?.supportsLikeTrack;
  const canComments = isOnline && !!platCaps?.supportsComments;
  const canPostComment = isOnline && !!platCaps?.supportsPostComment;
  const canLikeComment = isOnline && !!platCaps?.supportsLikeComment;

  const similar = useFindSimilarByEar(server, current?.id, 15, rightTab === "similar" && !!current && !isOnline);
  const comments = useOnlineTrackComments(
    server,
    meta?.track.pluginId ?? "",
    meta?.track.externalId ?? "",
    canComments && rightTab === "comments",
  );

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
  const bgStart = palette?.darkSurface || "#141218";
  const bgMid = palette?.dominant || "#2a1f24";
  const accent = palette?.accent || "#ff7a33";
  const progressRatio = durationMs > 0 ? Math.max(0, Math.min(1, positionMs / durationMs)) : 0;

  const tabs: { id: "lyrics" | "comments" | "queue" | "similar"; label: string }[] = [
    { id: "lyrics", label: t("music.lyrics") },
    ...(canComments ? [{ id: "comments" as const, label: t("music.comments") }] : []),
    { id: "queue", label: t("music.queue") },
    ...(!isOnline ? [{ id: "similar" as const, label: t("music.byEarTitle") }] : []),
  ];

  const activeRightTab = tabs.some((x) => x.id === rightTab) ? rightTab : "lyrics";

  return (
    <div
      className="fixed inset-0 z-50 flex flex-col overflow-hidden text-white"
      style={{
        background: `radial-gradient(circle at 22% 25%, ${bgMid} 0%, ${bgStart} 68%, #09080c 100%)`,
      }}
    >
      {/* Blurred fluid cover atmosphere */}
      {coverBackdrop && coverUrl && (
        <img
          src={coverUrl}
          alt=""
          aria-hidden
          className="pointer-events-none absolute inset-0 size-full scale-125 object-cover opacity-28 blur-3xl saturate-150"
        />
      )}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 bg-gradient-to-b from-black/30 via-black/45 to-black/75"
      />

      {/* Top header */}
      <header className="relative z-10 flex shrink-0 items-center justify-between px-6 py-4">
        <div className="flex items-center gap-2 text-sm text-white/75">
          <Icon name="music" size={18} />
          <span>{activeStation ? `FM · ${activeStation.name}` : current.albumName || t("music.title")}</span>
          {meta?.sourceName && (
            <span className="rounded-full bg-white/12 px-2.5 py-0.5 text-xs font-medium text-white/85">
              {meta.quality === "lossless" || meta.quality === "hires" ? "FLAC" : meta.sourceName}
            </span>
          )}
        </div>
        <button
          type="button"
          onClick={() => setViewMode("bar")}
          aria-label={t("action.close")}
          className="flex size-10 items-center justify-center rounded-full bg-white/10 transition hover:bg-white/20"
        >
          <Icon name="exitFullScreen" size={20} />
        </button>
      </header>

      {/* Main split */}
      <div className="relative z-10 mx-auto grid min-h-0 w-full max-w-6xl flex-1 grid-cols-1 gap-8 overflow-y-auto px-6 pb-8 lg:grid-cols-2 lg:overflow-hidden">
        {/* Left: Cover art, visualizer, metadata, waveform seek, transport */}
        <div className="flex flex-col items-center justify-center gap-5">
          <div className="relative w-full max-w-sm">
            <Artwork
              src={coverUrl}
              alt={current.name}
              icon="music"
              className="aspect-square w-full rounded-3xl shadow-2xl ring-1 ring-white/15"
            />
          </div>

          <canvas ref={canvasRef} width={360} height={32} className="h-8 w-full max-w-sm opacity-85" />

          <div className="w-full max-w-md text-center">
            <div className="flex items-center justify-center gap-2">
              <h1 className="truncate text-2xl font-bold">{current.name}</h1>
              {canLike && (
                <button
                  type="button"
                  onClick={() => void toggleOnlineLike(current)}
                  aria-label={liked ? t("music.unlike") : t("music.like")}
                  className={`flex size-9 shrink-0 items-center justify-center rounded-full transition hover:bg-white/12 ${
                    liked ? "text-[#ff4d6d]" : "text-white/60 hover:text-white"
                  }`}
                >
                  <Icon name="favorite" fill={liked} size={20} />
                </button>
              )}
            </div>
            <div className="mt-1 flex items-center justify-center gap-1.5 truncate text-base text-white/75">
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
                  className="truncate hover:text-white hover:underline"
                >
                  {artists}
                </button>
              ) : (
                <span className="truncate">{artists}</span>
              )}
              {isOnline && meta?.track.album && meta.track.albumId && (
                <>
                  <span className="opacity-50">—</span>
                  <button
                    type="button"
                    onClick={() => {
                      setViewMode("bar");
                      void navigate({
                        to: "/music/album/$pluginId/$albumId",
                        params: { pluginId: meta.track.pluginId, albumId: meta.track.albumId },
                      });
                    }}
                    className="truncate hover:text-white hover:underline"
                  >
                    {meta.track.album}
                  </button>
                </>
              )}
            </div>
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

          {/* Interactive Waveform / Glowing Progress Bar */}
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
              className="group flex h-10 cursor-pointer items-center gap-[2px]"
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
                <div className="h-1.5 w-full overflow-hidden rounded-full bg-white/22 transition-all group-hover:h-2">
                  <div
                    className="h-full rounded-full shadow-[0_0_12px_rgba(255,154,46,0.75)]"
                    style={{ width: `${progressRatio * 100}%`, backgroundColor: accent }}
                  />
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
              className="flex size-14 items-center justify-center rounded-full text-white shadow-lg transition-transform hover:scale-105"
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

        {/* Right: Lyrics Stage / Comments / Up Next / Similar By Ear */}
        <div className="flex min-h-80 flex-col overflow-hidden rounded-3xl bg-black/28 ring-1 ring-white/12 backdrop-blur-xl">
          <div className="flex items-center justify-between gap-2 border-b border-white/10 p-2.5">
            <div className="flex flex-1 gap-1">
              {tabs.map((tab) => (
                <button
                  key={tab.id}
                  type="button"
                  onClick={() => setRightTab(tab.id)}
                  className={`flex-1 rounded-xl py-1.5 text-sm font-semibold transition-colors ${
                    activeRightTab === tab.id ? "bg-white/20 text-white" : "text-white/60 hover:text-white"
                  }`}
                >
                  {tab.label}
                </button>
              ))}
            </div>
            {activeRightTab === "lyrics" && (
              <div className="flex shrink-0 gap-0.5 rounded-lg bg-white/10 p-0.5 text-xs">
                {(
                  [
                    { id: "flow", label: t("music.stageFlow") },
                    { id: "steps", label: t("music.stageSteps") },
                    { id: "tilt", label: t("music.stageTilt") },
                  ] as const
                ).map((st) => (
                  <button
                    key={st.id}
                    type="button"
                    onClick={() => setStageStyle(st.id)}
                    className={`rounded-md px-2 py-1 font-medium transition ${
                      stageStyle === st.id ? "bg-white/22 text-white" : "text-white/60 hover:text-white"
                    }`}
                  >
                    {st.label}
                  </button>
                ))}
              </div>
            )}
          </div>

          {activeRightTab === "lyrics" && <DrawerLyrics positionMs={positionMs} onSeek={seek} large stageStyle={stageStyle} />}

          {activeRightTab === "comments" && (
            <div className="flex min-h-0 flex-1 flex-col">
              {canPostComment && meta && (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    const text = commentText.trim();
                    if (!text || postComment.isPending) return;
                    postComment.mutate(
                      { pluginId: meta.track.pluginId, trackId: meta.track.externalId, text },
                      {
                        onSuccess: () => setCommentText(""),
                        onError: (err) => {
                          if (isUnauthenticated(err)) promptPlatformSignIn(server, meta.track.pluginId);
                        },
                      },
                    );
                  }}
                  className="flex items-center gap-2 border-b border-white/10 p-3"
                >
                  <input
                    type="text"
                    value={commentText}
                    onChange={(e) => setCommentText(e.target.value)}
                    placeholder={t("music.commentPlaceholder")}
                    className="h-9 min-w-0 flex-1 rounded-xl bg-white/10 px-3 text-sm text-white outline-none placeholder:text-white/45 focus:bg-white/15"
                  />
                  <button
                    type="submit"
                    disabled={!commentText.trim() || postComment.isPending}
                    className="h-9 shrink-0 rounded-xl bg-white/20 px-3.5 text-xs font-semibold text-white transition hover:bg-white/30 disabled:opacity-40"
                  >
                    {t("music.postComment")}
                  </button>
                </form>
              )}
              <div className="flex-1 space-y-3 overflow-y-auto p-4">
                {comments.isPending && <p className="p-6 text-center text-sm text-white/65">…</p>}
                {!comments.isPending && (comments.data?.comments.length ?? 0) === 0 && (
                  <p className="p-6 text-center text-sm text-white/65">{t("music.noComments")}</p>
                )}
                {comments.data?.comments.map((cm) => {
                  const cmLiked = likedComments[cm.id] ?? cm.liked;
                  const delta = cmLiked === cm.liked ? 0 : cmLiked ? 1 : -1;
                  const likeCount = Math.max(0, cm.likes + delta);
                  return (
                    <div key={cm.id} className="flex gap-3 rounded-2xl bg-white/[0.06] p-3.5">
                      <Artwork
                        src={sizedMusicCover(cm.avatarUrl, 80)}
                        alt={cm.author}
                        icon="profile"
                        className="size-9 shrink-0 rounded-full"
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 truncate">
                            <span className="truncate text-xs font-semibold text-white/90">{cm.author}</span>
                            {cm.hot && (
                              <span className="rounded bg-[#ff7a33]/25 px-1.5 py-0.5 text-[10px] font-semibold text-[#ffd34e]">
                                {t("music.hotComments")}
                              </span>
                            )}
                          </div>
                          {canLikeComment && meta ? (
                            <button
                              type="button"
                              onClick={() => {
                                const next = !cmLiked;
                                setLikedComments((prev) => ({ ...prev, [cm.id]: next }));
                                likeComment.mutate(
                                  { pluginId: meta.track.pluginId, trackId: meta.track.externalId, commentId: cm.id, like: next },
                                  {
                                    onError: (err) => {
                                      setLikedComments((prev) => ({ ...prev, [cm.id]: !next }));
                                      if (isUnauthenticated(err)) promptPlatformSignIn(server, meta.track.pluginId);
                                    },
                                  },
                                );
                              }}
                              className={`inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[11px] tabular-nums transition hover:bg-white/12 ${
                                cmLiked ? "text-[#ff6b81]" : "text-white/55 hover:text-white"
                              }`}
                            >
                              <span>{cmLiked ? "♥" : "♡"}</span>
                              {likeCount > 0 && <span>{likeCount}</span>}
                            </button>
                          ) : (
                            cm.likes > 0 && (
                              <span className="shrink-0 text-[11px] text-white/55 tabular-nums">♥ {cm.likes}</span>
                            )
                          )}
                        </div>
                        <p className="mt-1.5 text-sm leading-relaxed whitespace-pre-wrap text-white/85">{cm.text}</p>
                        {cm.timeMs > 0n && (
                          <div className="mt-1.5 text-[11px] text-white/45">
                            {new Date(Number(cm.timeMs)).toLocaleDateString()}
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {activeRightTab === "queue" && (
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
                    <Artwork src={coverUrlFor(item, 80)} alt={item.name} icon="music" className="size-9 shrink-0 rounded-lg" />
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

          {activeRightTab === "similar" && (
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

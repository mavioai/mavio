// Full-Screen Now Playing overlay modeled comprehensively after mygo-music/internal/app/ui_nowplaying.go:
// - Living cover-tinted Ambient Fog WebGL backdrop (with smooth song-to-song crossfade)
// - Auto-revealing top bar (centered down chevron + Escape + drag-down to dismiss) and floating pill tabs
// - Three full-viewport layouts:
//   1. Standard Split: Tactile 3D Cover / Vinyl Turntable / Cassette Deck + Comet Scrubber + Lossless badge
//      paired with borderless oversized Lyrics / Up Next / Comments / Similar By Ear floating on the backdrop
//   2. Full-Screen Stage: Folia-inspired Flow / Steps / Tilt visualizers + Sparks + Interlude + slim Stage Bar
//   3. Cover Wall: Breathing hero cover + live lyric over a frosted full-bleed queue cover wall + slim Stage Bar
import { durationMs as pbDurationMs } from "@bufbuild/protobuf/wkt";
import {
  formatTrackTime,
  isUnauthenticated,
  lyricLineAt,
  lyricSungLength,
  sizedMusicCover,
  useFindSimilarByEar,
  useLikeOnlineComment,
  useLyrics,
  useMusicLibraryActions,
  useOnlineTrackComments,
  usePostOnlineComment,
} from "@mavio/client-ts";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { type CoverStyle, setMusicPrefs, type StageStyle, usePrefs } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { AmbientBackdrop, luminousAccent, mixRgb, rgbCss, useCoverTint } from "./ambient-backdrop.tsx";
import { CometScrubber } from "./comet-scrubber.tsx";
import { CoverWallPane } from "./cover-wall.tsx";
import { isOnlineTrackId, type NowPlayingPane, useMusicClock, useMusicPlayer } from "./music-context.tsx";
import { StageLyricsView } from "./stage-lyrics.tsx";
import { TactileCover } from "./tactile-cover.tsx";

function formatShortCount(n: number): string {
  if (n <= 0) return "";
  if (n >= 100_000_000) return `${(n / 100_000_000).toFixed(1)}亿`;
  if (n >= 10_000) return `${(n / 10_000).toFixed(1)}万`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

export function FullPlayer() {
  const navigate = useNavigate();
  const {
    server,
    queue,
    index,
    current,
    onlineMeta,
    activeStation,
    resolving,
    playing,
    shuffle,
    repeat,
    volume,
    muted,
    nowPlayingPane,
    engine,
    platformOf,
    promptPlatformSignIn,
    coverUrlFor,
    togglePlay,
    toggleOnlineLike,
    exitStation,
    next,
    prev,
    seek,
    toggleShuffle,
    cycleRepeat,
    setVolume,
    toggleMute,
    jumpTo,
    setViewMode,
    setNowPlayingPane,
    startSongRadio,
    playTracks,
    enqueue,
  } = useMusicPlayer();
  const { positionMs, durationMs, bufferedRatio, buffering } = useMusicClock();
  const isBuffering = resolving || buffering;

  const mp = usePrefs().music;
  const libActions = useMusicLibraryActions(server);
  const postComment = usePostOnlineComment(server);
  const likeComment = useLikeOnlineComment(server);

  const [mounted, setMounted] = useState(false);
  const [closing, setClosing] = useState(false);
  const [pullY, setPullY] = useState(0);
  const [chromeVisible, setChromeVisible] = useState(true);
  const [commentText, setCommentText] = useState("");
  const [likedComments, setLikedComments] = useState<Record<string, boolean>>({});
  const pullStartRef = useRef<number | null>(null);
  const idleTimerRef = useRef<number | null>(null);

  // Trigger smooth spring entrance on mount.
  useEffect(() => {
    const id = requestAnimationFrame(() => setMounted(true));
    return () => cancelAnimationFrame(id);
  }, []);

  const dismiss = () => {
    if (closing) return;
    setClosing(true);
    window.setTimeout(() => setViewMode("bar"), 280);
  };

  // Close on Escape key.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") dismiss();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [closing]);

  // Auto-reveal top chevron & tabs on pointer motion (mygo-music reveal()).
  const bumpChrome = () => {
    setChromeVisible(true);
    if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
    idleTimerRef.current = window.setTimeout(() => setChromeVisible(false), 3800);
  };
  useEffect(() => {
    return () => {
      if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
    };
  }, []);

  const isOnline = isOnlineTrackId(current?.id);
  const meta = isOnline && current ? onlineMeta[current.id] : undefined;
  const platCaps = platformOf(meta?.track.pluginId);
  const liked = meta?.liked ?? meta?.track.liked ?? false;
  const canLike = isOnline && !!platCaps?.supportsLikeTrack;
  const canComments = isOnline && !!platCaps?.supportsComments;
  const canPostComment = isOnline && !!platCaps?.supportsPostComment;
  const canLikeComment = isOnline && !!platCaps?.supportsLikeComment;

  const coverUrl = current ? coverUrlFor(current, 800) : undefined;
  const tint = useCoverTint(coverUrl, current?.palette?.dominant, current?.id ?? "mavio");
  const accent = luminousAccent(tint);
  const smokeRgb = mixRgb(accent, { r: 255, g: 255, b: 255 }, 0.35);

  const similar = useFindSimilarByEar(server, current?.id, 15, nowPlayingPane === "similar" && !!current && !isOnline);
  const comments = useOnlineTrackComments(
    server,
    meta?.track.pluginId ?? "",
    meta?.track.externalId ?? "",
    canComments && !!current,
  );

  if (!current || !server) return null;

  const artists = (current.artists.length ? current.artists : current.albumArtists).join(", ");
  const progress = durationMs > 0 ? Math.max(0, Math.min(1, positionMs / durationMs)) : 0;
  const remainingMs = Math.max(0, durationMs - positionMs);
  const isLossless =
    meta?.quality === "lossless" ||
    meta?.quality === "hires" ||
    !!meta?.localItemId ||
    (!isOnline && !!current);

  const tabs: { id: NowPlayingPane; label: string; count?: number }[] = [
    { id: "lyrics", label: t("music.lyrics") },
    { id: "stage", label: t("music.paneStage") },
    { id: "queue", label: t("music.queue") },
    { id: "wall", label: t("music.paneWall") },
    ...(canComments ? [{ id: "comments" as const, label: t("music.comments"), count: comments.data?.total ?? 0 }] : []),
    ...(!isOnline ? [{ id: "similar" as const, label: t("music.byEarTitle") }] : []),
  ];
  const activePane: NowPlayingPane = tabs.some((x) => x.id === nowPlayingPane) ? nowPlayingPane : "lyrics";
  const isFullViewportPane = activePane === "stage" || activePane === "wall";

  const effectiveVol = muted ? 0 : volume;
  const translateY = closing ? "100%" : mounted ? `${pullY}px` : "100%";

  return (
    <div
      onPointerMove={bumpChrome}
      style={{
        transform: `translate3d(0, ${translateY}, 0)`,
        transition: pullStartRef.current !== null ? "none" : "transform 340ms cubic-bezier(0.22, 1, 0.36, 1)",
      }}
      className="fixed inset-0 z-50 flex flex-col overflow-hidden bg-[#0b0b0d] text-white"
    >
      {/* Living Cover-Tinted Ambient Backdrop (WebGL Fog or smooth HSV gradient) */}
      <AmbientBackdrop
        tint={tint}
        coverUrl={coverUrl}
        playing={playing}
        fog={mp.coverBackdrop && mp.fogBackdrop}
        engine={engine}
      />

      {/* Top dismiss strip (supports drag-down to dismiss & centered down chevron) */}
      <header
        onPointerDown={(e) => {
          if ((e.target as HTMLElement).closest("button")) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          pullStartRef.current = e.clientY;
        }}
        onPointerMove={(e) => {
          if (pullStartRef.current === null) return;
          const dy = Math.max(0, e.clientY - pullStartRef.current);
          setPullY(dy);
        }}
        onPointerUp={() => {
          if (pullStartRef.current === null) return;
          pullStartRef.current = null;
          if (pullY > 140) dismiss();
          else setPullY(0);
        }}
        onPointerCancel={() => {
          pullStartRef.current = null;
          setPullY(0);
        }}
        className="relative z-20 flex h-11 shrink-0 cursor-grab items-center justify-center active:cursor-grabbing"
      >
        <button
          type="button"
          onClick={dismiss}
          aria-label={t("action.close")}
          className={`flex h-8 w-14 items-center justify-center rounded-full text-white/75 transition-all duration-200 hover:bg-white/10 hover:text-white ${
            chromeVisible ? "opacity-100" : "opacity-35 hover:opacity-100"
          }`}
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" className="size-5.5">
            <path d="M6 9l6 6 6-6" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </button>
      </header>

      {/* Floating Pill Tabs Row — aligned with cover left edge (mygo-music npTabsRow) */}
      <div
        className={`relative z-20 mx-auto flex w-full max-w-[1280px] shrink-0 flex-wrap items-center justify-between gap-3 px-6 pb-2 transition-opacity duration-200 sm:px-14 ${
          chromeVisible ? "opacity-100" : "opacity-30 hover:opacity-100"
        }`}
      >
        <div role="tablist" className="flex flex-wrap items-center gap-1.5">
          {tabs.map((tab) => {
            const selected = activePane === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={selected}
                onClick={() => setNowPlayingPane(tab.id)}
                className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-[13px] font-semibold transition-colors ${
                  selected ? "bg-white/15 text-white" : "text-white/55 hover:bg-white/8 hover:text-white/85"
                }`}
              >
                <span>{tab.label}</span>
                {tab.count !== undefined && tab.count > 0 && (
                  <span className="text-[12px] opacity-80 tabular-nums">{formatShortCount(tab.count)}</span>
                )}
              </button>
            );
          })}
        </div>

        {/* Right contextual controls: Stage Style / Cover Style / Fog toggle */}
        <div className="flex flex-wrap items-center gap-1.5">
          {activePane === "stage" ? (
            <>
              <div className="flex items-center rounded-full bg-white/10 p-0.5 text-xs">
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
                    onClick={() => setMusicPrefs({ stageStyle: st.id as StageStyle })}
                    className={`rounded-full px-2.5 py-1 font-semibold transition-colors ${
                      mp.stageStyle === st.id ? "bg-white/22 text-white" : "text-white/60 hover:text-white"
                    }`}
                  >
                    {st.label}
                  </button>
                ))}
              </div>
              <button
                type="button"
                onClick={() => setMusicPrefs({ stageSparks: !mp.stageSparks })}
                className={`rounded-full px-3 py-1 text-xs font-semibold transition-colors ${
                  mp.stageSparks ? "bg-white/20 text-white" : "bg-white/8 text-white/55 hover:text-white"
                }`}
              >
                ✦ {t("music.stageSparks")}
              </button>
            </>
          ) : !isFullViewportPane ? (
            <div className="flex items-center rounded-full bg-white/10 p-0.5 text-xs">
              {(
                [
                  { id: "cover", label: t("music.styleCover") },
                  { id: "vinyl", label: t("music.styleVinyl") },
                  { id: "cassette", label: t("music.styleCassette") },
                ] as const
              ).map((cs) => (
                <button
                  key={cs.id}
                  type="button"
                  onClick={() => setMusicPrefs({ coverStyle: cs.id as CoverStyle })}
                  className={`rounded-full px-2.5 py-1 font-semibold transition-colors ${
                    mp.coverStyle === cs.id ? "bg-white/22 text-white" : "text-white/60 hover:text-white"
                  }`}
                >
                  {cs.label}
                </button>
              ))}
            </div>
          ) : null}

          <button
            type="button"
            onClick={() => setMusicPrefs({ fogBackdrop: !mp.fogBackdrop })}
            title={t("music.fogBackdrop")}
            className={`rounded-full px-3 py-1 text-xs font-semibold transition-colors ${
              mp.fogBackdrop ? "bg-white/18 text-white" : "bg-white/8 text-white/50 hover:text-white"
            }`}
          >
            {t("music.fogBackdrop")}
          </button>
        </div>
      </div>

      {/* Main Content Area: Stage / Cover Wall (full-viewport) OR Standard Split */}
      {isFullViewportPane ? (
        <div className="relative z-10 flex min-h-0 flex-1 flex-col">
          {activePane === "stage" ? (
            <StageLyricsView
              positionMs={positionMs}
              accent={accent}
              stageStyle={mp.stageStyle}
              sparks={mp.stageSparks}
            />
          ) : (
            <CoverWallPane positionMs={positionMs} accent={accent} />
          )}

          {/* Slim Stage/Wall Footer Bar (mygo-music stageBar) */}
          <div className="mx-auto flex w-full max-w-[1280px] shrink-0 flex-col gap-2.5 px-6 pb-7 sm:px-14">
            <CometScrubber
              positionMs={positionMs}
              durationMs={durationMs}
              bufferedRatio={bufferedRatio}
              playing={playing}
              loading={isBuffering}
              onSeek={seek}
              engine={engine}
              trackColor="rgba(255,255,255,0.16)"
              bufferColor="rgba(255,255,255,0.34)"
              fillColor="rgba(255,255,255,0.9)"
              smokeColor={rgbCss(smokeRgb)}
              height={14}
            />
            <div className="flex items-center gap-4">
              <div className="flex min-w-0 flex-1 basis-0 items-center gap-3">
                <Artwork src={coverUrlFor(current, 120)} alt={current.name} icon="music" className="size-11 shrink-0 rounded-lg shadow-lg" />
                <div className="min-w-0">
                  <div className="truncate text-sm font-bold text-white">{current.name}</div>
                  <div className="truncate text-xs text-white/60">{artists}</div>
                </div>
                {canLike && (
                  <button
                    type="button"
                    onClick={() => void toggleOnlineLike(current)}
                    aria-label={liked ? t("music.unlike") : t("music.like")}
                    className={`flex size-8 shrink-0 items-center justify-center rounded-full hover:bg-white/10 ${
                      liked ? "text-[#ff4d6d]" : "text-white/60 hover:text-white"
                    }`}
                  >
                    <Icon name="favorite" fill={liked} size={17} />
                  </button>
                )}
              </div>

              <div className="flex items-center gap-3">
                <button
                  type="button"
                  onClick={toggleShuffle}
                  aria-label={t("music.shuffleAll")}
                  className="flex size-9 items-center justify-center rounded-full hover:bg-white/10"
                  style={{ color: shuffle ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
                >
                  <Icon name="shuffle" size={16} />
                </button>
                <button
                  type="button"
                  onClick={prev}
                  aria-label="Previous"
                  className="flex size-9 items-center justify-center rounded-full text-white hover:bg-white/10"
                >
                  <Icon name="previous" fill size={20} />
                </button>
                <button
                  type="button"
                  onClick={togglePlay}
                  aria-label={playing ? t("player.pause") : t("player.play")}
                  className="flex size-11 items-center justify-center rounded-full text-white transition-transform hover:scale-105 hover:bg-white/10"
                >
                  <Icon name={playing ? "pause" : "play"} fill size={26} />
                </button>
                <button
                  type="button"
                  onClick={next}
                  aria-label="Next"
                  className="flex size-9 items-center justify-center rounded-full text-white hover:bg-white/10"
                >
                  <Icon name="next" fill size={20} />
                </button>
                <button
                  type="button"
                  onClick={cycleRepeat}
                  aria-label="Repeat"
                  className="relative flex size-9 items-center justify-center rounded-full hover:bg-white/10"
                  style={{ color: repeat !== RepeatMode.OFF ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
                >
                  <Icon name="loop" size={16} />
                  {repeat === RepeatMode.ONE && <span className="absolute right-1.5 bottom-1 text-[9px] font-bold">1</span>}
                </button>
              </div>

              <div className="hidden flex-1 basis-0 justify-end text-xs text-white/55 tabular-nums sm:flex">
                {formatTrackTime(positionMs)} / {formatTrackTime(durationMs)}
              </div>
            </div>
          </div>
        </div>
      ) : (
        /* Standard Split Layout (mygo-music ui_nowplaying.go):
           Left column = Tactile Cover + Metadata + Comet Scrubber + Lossless badge + Transport + Volume
           Right column = Borderless Lyrics / Up Next / Comments / Similar floating directly over ambient backdrop */
        <div className="relative z-10 mx-auto flex min-h-0 w-full max-w-[1280px] flex-1 flex-col gap-10 overflow-y-auto px-6 pt-3 pb-10 sm:px-14 lg:flex-row lg:items-stretch lg:gap-16 lg:overflow-hidden">
          {/* Left Column */}
          <div className="mx-auto flex w-full max-w-[420px] shrink-0 flex-col justify-center lg:mx-0 lg:w-[clamp(290px,34vw,420px)]">
            <TactileCover
              coverUrl={coverUrl}
              title={current.name}
              artist={artists}
              playing={playing}
              progress={progress}
              tint={tint}
              styleMode={mp.coverStyle}
              onNext={next}
              onPrev={prev}
            />

            {/* Track Title, Radio Chip, Artist Link & Heart */}
            <div className="mt-7 mb-4 flex items-center gap-3">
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
                <h1 className="truncate text-[22px] leading-tight font-bold tracking-[-0.02em] text-white">
                  {current.name}
                </h1>
                <div className="mt-1 flex items-center gap-1.5 truncate text-[15px] text-white/60">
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
                      className="truncate transition-colors hover:text-white hover:underline"
                    >
                      {artists}
                    </button>
                  ) : (
                    <span className="truncate">{artists}</span>
                  )}
                  {isOnline && meta?.track.album && meta.track.albumId && (
                    <>
                      <span className="opacity-45">—</span>
                      <button
                        type="button"
                        onClick={() => {
                          setViewMode("bar");
                          void navigate({
                            to: "/music/album/$pluginId/$albumId",
                            params: { pluginId: meta.track.pluginId, albumId: meta.track.albumId },
                          });
                        }}
                        className="truncate transition-colors hover:text-white hover:underline"
                      >
                        {meta.track.album}
                      </button>
                    </>
                  )}
                </div>
              </div>

              {canLike && (
                <button
                  type="button"
                  onClick={() => void toggleOnlineLike(current)}
                  aria-label={liked ? t("music.unlike") : t("music.like")}
                  className={`flex size-10 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-white/10 ${
                    liked ? "text-[#ff4d6d]" : "text-white/70 hover:text-white"
                  }`}
                >
                  <Icon name="favorite" fill={liked} size={22} />
                </button>
              )}
            </div>

            {/* Comet Scrubber */}
            <CometScrubber
              positionMs={positionMs}
              durationMs={durationMs}
              bufferedRatio={bufferedRatio}
              playing={playing}
              loading={isBuffering}
              onSeek={seek}
              engine={engine}
              trackColor="rgba(255,255,255,0.16)"
              bufferColor="rgba(255,255,255,0.34)"
              fillColor="rgba(255,255,255,0.9)"
              smokeColor={rgbCss(smokeRgb)}
              height={16}
            />

            {/* Time + Golden Lossless Badge + Remaining Time (fixed height h-5 so badge never shifts layout) */}
            <div className="mt-1 flex h-5 items-center justify-between text-[11px] text-white/50 tabular-nums">
              <span>{formatTrackTime(positionMs)}</span>
              {isLossless && (
                <span className="rounded border border-[#f5d58a]/55 px-1.5 py-0.5 text-[9.5px] leading-none font-extrabold tracking-[0.06em] text-[#f5d58a]">
                  {meta?.localItemId ? t("music.localLossless") : t("music.losslessBadge")}
                </span>
              )}
              <span>{isBuffering ? t("music.buffering") : `-${formatTrackTime(remainingMs)}`}</span>
            </div>

            {/* Large Clean Transport Controls */}
            <div className="my-4 flex items-center justify-center gap-5">
              <button
                type="button"
                onClick={toggleShuffle}
                aria-label={t("music.shuffleAll")}
                className="flex size-10 items-center justify-center rounded-full transition-colors hover:bg-white/10"
                style={{ color: shuffle ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
              >
                <Icon name="shuffle" size={18} />
              </button>
              <button
                type="button"
                onClick={prev}
                aria-label="Previous"
                className="flex size-11 items-center justify-center rounded-full text-white transition-transform hover:scale-105 hover:bg-white/10"
              >
                <Icon name="previous" fill size={25} />
              </button>
              <button
                type="button"
                onClick={togglePlay}
                aria-label={playing ? t("player.pause") : t("player.play")}
                className="flex size-14 items-center justify-center rounded-full text-white transition-transform hover:scale-105 hover:bg-white/10 active:scale-95"
              >
                <Icon name={playing ? "pause" : "play"} fill size={34} />
              </button>
              <button
                type="button"
                onClick={next}
                aria-label="Next"
                className="flex size-11 items-center justify-center rounded-full text-white transition-transform hover:scale-105 hover:bg-white/10"
              >
                <Icon name="next" fill size={25} />
              </button>
              <button
                type="button"
                onClick={cycleRepeat}
                aria-label="Repeat"
                className="relative flex size-10 items-center justify-center rounded-full transition-colors hover:bg-white/10"
                style={{ color: repeat !== RepeatMode.OFF ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
              >
                <Icon name="loop" size={18} />
                {repeat === RepeatMode.ONE && <span className="absolute right-1.5 bottom-1.5 text-[10px] font-bold">1</span>}
              </button>
            </div>

            {/* Centered Slim Volume Slider (180px wide, matching mygo-music) */}
            <div className="flex items-center justify-center gap-2.5">
              <button
                type="button"
                onClick={toggleMute}
                aria-label={t("player.mute")}
                className="flex size-8 items-center justify-center rounded-full text-white/70 hover:bg-white/10 hover:text-white"
              >
                <Icon name={effectiveVol <= 0 ? "mute" : "volume"} size={16} />
              </button>
              <div className="relative flex h-4 w-44 items-center">
                <div className="h-1 w-full overflow-hidden rounded-full bg-white/18">
                  <div className="h-full rounded-full bg-white/75" style={{ width: `${effectiveVol * 100}%` }} />
                </div>
                <input
                  type="range"
                  min={0}
                  max={1}
                  step={0.01}
                  value={effectiveVol}
                  onChange={(e) => setVolume(Number(e.target.value))}
                  aria-label={t("player.volume")}
                  className="absolute inset-0 cursor-pointer opacity-0"
                />
              </div>
            </div>

            {!isOnline && (
              <div className="mt-4 flex flex-wrap justify-center gap-2">
                <button
                  type="button"
                  onClick={() => void startSongRadio(server, current)}
                  className="inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3.5 py-1.5 text-xs font-semibold text-white/85 hover:bg-white/18"
                >
                  <Icon name="discover" size={14} />
                  {t("music.songRadio")}
                </button>
                <button
                  type="button"
                  onClick={() => libActions.add.mutate({ itemId: current.id, pinned: true })}
                  className="inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3.5 py-1.5 text-xs font-semibold text-white/85 hover:bg-white/18"
                >
                  <Icon name="favorite" size={14} />
                  {t("music.addToMyLibrary")}
                </button>
              </div>
            )}
          </div>

          {/* Right Column: Borderless floating content directly on the ambient backdrop */}
          <div className="flex min-h-80 min-w-0 flex-1 flex-col overflow-hidden">
            {activePane === "lyrics" && <BorderlessLyricsPane positionMs={positionMs} onSeek={seek} />}

            {activePane === "queue" && (
              <ol
                className="flex-1 space-y-1 overflow-y-auto pr-2 pb-12 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
                style={{
                  maskImage: "linear-gradient(180deg, transparent 0%, black 4%, black 92%, transparent 100%)",
                  WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 4%, black 92%, transparent 100%)",
                }}
              >
                {queue.map((item, i) => {
                  const active = i === index;
                  return (
                    <li key={`${item.id}-${i}`}>
                      <button
                        type="button"
                        onClick={() => jumpTo(i)}
                        className={`flex h-[58px] w-full items-center gap-3.5 rounded-xl px-3 text-left transition-colors ${
                          active ? "bg-white/14 font-semibold text-white" : "text-white/80 hover:bg-white/8 hover:text-white"
                        }`}
                      >
                        <Artwork src={coverUrlFor(item, 96)} alt={item.name} icon="music" className="size-10 shrink-0 rounded-lg shadow" />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[14.5px] font-semibold">{item.name}</div>
                          <div className="truncate text-[12.5px] text-white/55">
                            {(item.artists.length ? item.artists : item.albumArtists).join(", ")}
                          </div>
                        </div>
                        {active && (
                          <span className="flex items-end gap-0.5 pr-1">
                            <span className="h-3 w-0.5 animate-pulse rounded-full bg-white" />
                            <span className="h-4 w-0.5 animate-pulse rounded-full bg-white [animation-delay:150ms]" />
                            <span className="h-2.5 w-0.5 animate-pulse rounded-full bg-white [animation-delay:300ms]" />
                          </span>
                        )}
                      </button>
                    </li>
                  );
                })}
              </ol>
            )}

            {activePane === "comments" && (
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
                    className="mb-3 flex items-center gap-2 pr-2"
                  >
                    <input
                      type="text"
                      value={commentText}
                      onChange={(e) => setCommentText(e.target.value)}
                      placeholder={t("music.commentPlaceholder")}
                      className="h-10 min-w-0 flex-1 rounded-xl bg-white/10 px-3.5 text-sm text-white outline-none placeholder:text-white/45 focus:bg-white/16"
                    />
                    <button
                      type="submit"
                      disabled={!commentText.trim() || postComment.isPending}
                      className="h-10 shrink-0 rounded-full bg-white/16 px-4 text-[13px] font-semibold text-white transition hover:bg-white/25 disabled:opacity-40"
                    >
                      {t("music.postComment")}
                    </button>
                  </form>
                )}

                <div
                  className="flex-1 space-y-1 overflow-y-auto pr-2 pb-12 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
                  style={{
                    maskImage: "linear-gradient(180deg, transparent 0%, black 3%, black 92%, transparent 100%)",
                    WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 3%, black 92%, transparent 100%)",
                  }}
                >
                  {comments.isPending && <p className="p-8 text-center text-sm text-white/55">…</p>}
                  {!comments.isPending && (comments.data?.comments.length ?? 0) === 0 && (
                    <p className="p-8 text-center text-base font-semibold text-white/45">{t("music.noComments")}</p>
                  )}
                  {comments.data?.comments.map((cm) => {
                    const cmLiked = likedComments[cm.id] ?? cm.liked;
                    const delta = cmLiked === cm.liked ? 0 : cmLiked ? 1 : -1;
                    const likeCount = Math.max(0, cm.likes + delta);
                    return (
                      <div key={cm.id} className="flex gap-3 rounded-xl p-3 transition-colors hover:bg-white/[0.05]">
                        <Artwork
                          src={sizedMusicCover(cm.avatarUrl, 80)}
                          alt={cm.author}
                          icon="profile"
                          className="size-[34px] shrink-0 rounded-full"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center justify-between gap-2">
                            <div className="flex items-center gap-2 truncate">
                              <span className="truncate text-[13px] font-semibold text-white/60">{cm.author}</span>
                              {cm.hot && (
                                <span className="rounded bg-white/12 px-1.5 py-0.5 text-[10px] font-semibold text-[#f5d58a]">
                                  {t("music.hotComments")}
                                </span>
                              )}
                            </div>
                            {canLikeComment && meta ? (
                              <button
                                type="button"
                                onClick={() => {
                                  const nextLiked = !cmLiked;
                                  setLikedComments((prevState) => ({ ...prevState, [cm.id]: nextLiked }));
                                  likeComment.mutate(
                                    { pluginId: meta.track.pluginId, trackId: meta.track.externalId, commentId: cm.id, like: nextLiked },
                                    {
                                      onError: (err) => {
                                        setLikedComments((prevState) => ({ ...prevState, [cm.id]: !nextLiked }));
                                        if (isUnauthenticated(err)) promptPlatformSignIn(server, meta.track.pluginId);
                                      },
                                    },
                                  );
                                }}
                                className={`inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[12px] tabular-nums transition hover:bg-white/10 ${
                                  cmLiked ? "text-[#ff5c77]" : "text-white/45 hover:text-white/80"
                                }`}
                              >
                                <span>{cmLiked ? "♥" : "♡"}</span>
                                {likeCount > 0 && <span>{formatShortCount(likeCount)}</span>}
                              </button>
                            ) : (
                              cm.likes > 0 && (
                                <span className="shrink-0 text-[12px] text-white/45 tabular-nums">
                                  ♥ {formatShortCount(cm.likes)}
                                </span>
                              )
                            )}
                          </div>
                          <p className="mt-1.5 text-[15px] leading-[1.55] whitespace-pre-wrap text-white/92">{cm.text}</p>
                          {cm.timeMs > 0n && (
                            <div className="mt-1.5 text-[11.5px] text-white/38">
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

            {activePane === "similar" && (
              <div className="flex-1 space-y-1.5 overflow-y-auto pr-2 pb-12">
                {similar.isPending && <p className="p-6 text-center text-sm text-white/60">…</p>}
                {similar.data?.map((st) => {
                  const tr = st.track;
                  if (!tr) return null;
                  return (
                    <div key={tr.id} className="flex items-center gap-3 rounded-xl px-3 py-2.5 hover:bg-white/10">
                      <button
                        type="button"
                        onClick={() => playTracks(server, [tr], 0)}
                        className="min-w-0 flex-1 text-left"
                      >
                        <div className="truncate text-[14.5px] font-semibold text-white">{tr.name}</div>
                        <div className="truncate text-xs text-white/60">
                          {(tr.artists.length ? tr.artists : tr.albumArtists).join(", ")}
                          {st.reason ? ` · ${st.reason}` : ""}
                        </div>
                      </button>
                      <span className="rounded-full bg-white/12 px-2.5 py-0.5 text-xs tabular-nums">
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
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * Borderless oversized lyrics stream (mygo-music lyricsPane + timedLines):
 * 30px font-extrabold lines floating directly on the ambient backdrop,
 * active line at opacity 1 & scale 1 with word-by-word karaoke sweep,
 * inactive lines at opacity 0.28 & scale 0.94 (0.55 on hover), scrolled to ~30% from top.
 */
function BorderlessLyricsPane({
  positionMs,
  onSeek,
}: {
  positionMs: number;
  onSeek: (ms: number) => void;
}) {
  const { server, current, onlineMeta, resolving } = useMusicPlayer();
  const mp = usePrefs().music;
  const isOnline = isOnlineTrackId(current?.id);
  const q = useLyrics(server!, current?.id ?? "", !!server && !!current && !isOnline);
  const scrollRef = useRef<HTMLDivElement>(null);
  const activeRef = useRef<HTMLButtonElement>(null);

  const lyricsData = isOnline && current ? onlineMeta[current.id]?.lyrics : q.data;
  const lines = lyricsData?.lines ?? [];
  const activeIdx = lyricsData?.synced ? lyricLineAt(lines, positionMs) : -1;

  // Scroll active line to ~30% down the scroll viewport (matching mygo-music box.H * 0.3).
  useEffect(() => {
    const container = scrollRef.current;
    const el = activeRef.current;
    if (!container || !el) return;
    const targetTop = el.offsetTop - container.clientHeight * 0.3;
    container.scrollTo({ top: Math.max(0, targetTop), behavior: "smooth" });
  }, [activeIdx]);

  if (isOnline ? resolving && !lyricsData : q.isPending) {
    return (
      <div className="flex flex-1 flex-col gap-5 py-12">
        {[72, 54, 84, 48, 66].map((w, idx) => (
          <div key={idx} className="h-8 animate-pulse rounded-xl bg-white/10" style={{ width: `${w}%` }} />
        ))}
      </div>
    );
  }

  if (!lyricsData || lines.length === 0) {
    return (
      <div className="flex flex-1 items-center justify-center px-6 text-center">
        <p className="text-2xl font-bold text-white/40">{t("music.noLyrics")}</p>
      </div>
    );
  }

  const fontSizeClass =
    mp.lyricsSize === "small"
      ? "text-[22px] sm:text-[24px]"
      : mp.lyricsSize === "large"
        ? "text-[30px] sm:text-[34px]"
        : "text-[26px] sm:text-[30px]";

  return (
    <div
      ref={scrollRef}
      className="relative flex-1 overflow-y-auto pt-4 pr-3 pb-[45vh] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      style={{
        maskImage: "linear-gradient(180deg, transparent 0%, black 6%, black 82%, transparent 100%)",
        WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 6%, black 82%, transparent 100%)",
      }}
    >
      <div className="flex flex-col gap-1.5">
        {lines.map((line, i) => {
          const isActive = i === activeIdx;
          const startMs = line.start ? pbDurationMs(line.start) : undefined;
          const sungLen = isActive ? lyricSungLength(line, positionMs) : 0;
          const hasCues = mp.karaokeHighlight && isActive && line.cues.length > 0;
          const ext = line as { translation?: string; romanization?: string };
          return (
            <button
              key={i}
              ref={isActive ? activeRef : undefined}
              type="button"
              disabled={startMs === undefined}
              onClick={() => startMs !== undefined && onSeek(startMs)}
              className={`group block w-full origin-left rounded-xl px-3 py-2.5 text-left transition-all duration-500 ease-out hover:bg-white/[0.06] ${
                isActive ? "scale-100 opacity-100" : "scale-[0.94] opacity-28 hover:opacity-58"
              }`}
            >
              <div className={`${fontSizeClass} leading-[1.25] font-extrabold tracking-[-0.02em] text-white`}>
                {hasCues ? (
                  <>
                    <span className="text-white">{line.text.slice(0, sungLen)}</span>
                    <span className="text-white/38">{line.text.slice(sungLen)}</span>
                  </>
                ) : (
                  line.text || "♪"
                )}
              </div>
              {mp.showTranslation && ext.translation && (
                <div className="mt-1.5 text-[17px] leading-snug font-semibold text-white/70">{ext.translation}</div>
              )}
              {mp.showRomanization && ext.romanization && (
                <div className="mt-0.5 text-[13px] font-medium text-white/48">{ext.romanization}</div>
              )}
            </button>
          );
        })}
      </div>
    </div>
  );
}

// Full-Screen Now Playing overlay modeled comprehensively after mygo-music/internal/app/ui_nowplaying.go:
// - Living cover-tinted Ambient Fog WebGL backdrop (with smooth song-to-song crossfade)
// - Velocity-aware pull-down to dismiss with card shrink & rounded corners + Escape + 1..5 tab shortcuts
// - True auto-revealing top chevron & minimal pill tabs (fading cleanly to 0% when pointer leaves or idles)
// - Three full-viewport layouts:
//   1. Standard Split: Tactile 3D Cover / Position-Synced Vinyl / Handwritten Cassette + Song Action Menu (•••)
//      + Comet Scrubber (with live drag preview) + Golden Lossless badge + SlimVolumeSlider
//      paired with borderless Lyrics (smooth word-by-word karaoke + manual-scroll lock + Quiet Hot Comments),
//      auto-scrolling Up Next Queue (with durations & hover remove), Comments (with relative timestamps & skeletons),
//      and Similar By Ear.
//   2. Full-Screen Stage: Folia-inspired Flow / Steps / Tilt visualizers + Sparks + Quiet Hot Comments + slim Stage Bar
//   3. Cover Wall: Breathing hero cover + live lyric over a swaying queue cover wall + slim Stage Bar
import { durationMs as pbDurationMs } from "@bufbuild/protobuf/wkt";
import {
  formatTrackTime,
  lyricLineAt,
  useArchiveOnlineMusic,
  useFindSimilarByEar,
  useLyrics,
  useMusicLibraryActions,
  useOnlineTrackComments,
  useTrackSources,
} from "@mavio/client-ts";
import type { LyricLine } from "@mavio/proto/mavio/library/v1/item_pb";
import { useNavigate } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { type CoverStyle, setMusicPrefs, type StageStyle, usePrefs } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { AmbientBackdrop, luminousAccent, mixRgb, rgbCss, useCoverTint } from "./ambient-backdrop.tsx";
import { CometScrubber, VolumePopoverButton } from "./comet-scrubber.tsx";
import { MusicCommentsPane } from "./comments-pane.tsx";
import { CoverWallPane } from "./cover-wall.tsx";
import { isOnlineTrackId, type NowPlayingPane, useMusicClock, useMusicPlayer } from "./music-context.tsx";
import {
  MusicHeartIcon,
  MusicMoreIcon,
  MusicNextIcon,
  MusicPauseIcon,
  MusicPlayIcon,
  MusicPrevIcon,
  MusicRepeatIcon,
  MusicShuffleIcon,
} from "./music-icons.tsx";
import { OverlayScrollArea } from "./overlay-scroll.tsx";
import { StageLyricsView } from "./stage-lyrics.tsx";
import { TactileCover } from "./tactile-cover.tsx";

function formatShortCount(n: number): string {
  if (n <= 0) return "";
  if (n >= 100_000_000) return `${(n / 100_000_000).toFixed(1)}亿`;
  if (n >= 10_000) return `${(n / 10_000).toFixed(1)}万`;
  return String(n);
}

export function FullPlayer({ onOpaqueChange }: { onOpaqueChange?: (opaque: boolean) => void } = {}) {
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
    playMode,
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
    cyclePlayMode,
    setVolume,
    toggleMute,
    jumpTo,
    removeAt,
    setViewMode,
    setNowPlayingPane,
    startSongRadio,
    playTracks,
    switchTrackSource,
    enqueue,
  } = useMusicPlayer();
  const { positionMs, durationMs, bufferedRatio, buffering } = useMusicClock();
  const isBuffering = resolving || buffering;

  const mp = usePrefs().music;
  const libActions = useMusicLibraryActions(server);

  const [mounted, setMounted] = useState(false);
  const [entered, setEntered] = useState(false);
  const [closing, setClosing] = useState(false);
  const [pullY, setPullY] = useState(0);
  const [chromeVisible, setChromeVisible] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const [archiveNotice, setArchiveNotice] = useState<string | null>(null);
  const archiveMut = useArchiveOnlineMusic(server);
  const [scrubPreviewMs, setScrubPreviewMs] = useState<number | null>(null);
  const pullRef = useRef<{ startY: number; samples: { t: number; y: number }[] } | null>(null);
  const idleTimerRef = useRef<number | null>(null);
  const lastPointerRef = useRef<{ x: number; y: number } | null>(null);
  const menuWrapRef = useRef<HTMLDivElement>(null);
  const activeQueueRowRef = useRef<HTMLLIElement>(null);

  // Lock underlying document scrollbars and macOS elastic overscroll while the
  // full-screen player overlay is mounted so neither page scrollbars nor
  // underlying page covers can ever flash through during fast lyrics scrolling.
  useEffect(() => {
    const html = document.documentElement;
    const body = document.body;
    const prevHtmlOverflow = html.style.overflow;
    const prevBodyOverflow = body.style.overflow;
    const prevHtmlOverscroll = html.style.overscrollBehavior;
    const prevBodyOverscroll = body.style.overscrollBehavior;
    html.style.overflow = "hidden";
    body.style.overflow = "hidden";
    html.style.overscrollBehavior = "none";
    body.style.overscrollBehavior = "none";
    return () => {
      html.style.overflow = prevHtmlOverflow;
      body.style.overflow = prevBodyOverflow;
      html.style.overscrollBehavior = prevHtmlOverscroll;
      body.style.overscrollBehavior = prevBodyOverscroll;
    };
  }, []);

  // Trigger smooth spring entrance on mount, then drop the root CSS transform
  // at rest so WebGL backdrop + masked scroller never share an offscreen transform layer.
  useEffect(() => {
    const id = requestAnimationFrame(() => setMounted(true));
    const done = window.setTimeout(() => setEntered(true), 380);
    return () => {
      cancelAnimationFrame(id);
      window.clearTimeout(done);
    };
  }, []);

  const dismiss = useCallback(() => {
    if (closing) return;
    setClosing(true);
    window.setTimeout(() => setViewMode("bar"), 280);
  }, [closing, setViewMode]);

  // Auto-reveal top chevron & tabs on intentional pointer motion (ignoring 1-2px
  // trackpad jitter during fast lyrics scrolling), fading cleanly to 0% when idle.
  const bumpChrome = useCallback(() => {
    setChromeVisible(true);
    if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
    idleTimerRef.current = window.setTimeout(() => setChromeVisible(false), 2400);
  }, []);

  const handleRootPointerMove = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      const prev = lastPointerRef.current;
      if (prev && Math.hypot(e.clientX - prev.x, e.clientY - prev.y) < 8) return;
      lastPointerRef.current = { x: e.clientX, y: e.clientY };
      bumpChrome();
    },
    [bumpChrome],
  );

  useEffect(() => {
    return () => {
      if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
    };
  }, []);

  // Dismiss song action popover on outside click.
  useEffect(() => {
    if (!menuOpen) return;
    const onDown = (e: PointerEvent) => {
      if (!menuWrapRef.current?.contains(e.target as Node)) setMenuOpen(false);
    };
    document.addEventListener("pointerdown", onDown);
    return () => document.removeEventListener("pointerdown", onDown);
  }, [menuOpen]);

  const isOnline = isOnlineTrackId(current?.id);
  const meta = isOnline && current ? onlineMeta[current.id] : undefined;
  const platCaps = platformOf(meta?.track.pluginId);
  const liked = meta?.liked ?? meta?.track.liked ?? false;
  const canLike = isOnline && !!platCaps?.supportsLikeTrack;
  // Both streaming tracks (via owning plugin) AND local/cloud tracks (via pluginId="auto") get community comments.
  const canComments = !isOnline || !!platCaps?.supportsComments;
  const canPostComment = isOnline && !!platCaps?.supportsPostComment;
  const canLikeComment = isOnline && !!platCaps?.supportsLikeComment;

  const coverUrl = current ? coverUrlFor(current, 800) : undefined;
  const tintCoverUrl = current ? coverUrlFor(current, 160) : undefined;
  const tint = useCoverTint(server?.url, tintCoverUrl, current?.palette?.dominant);
  const accent = luminousAccent(tint);
  const smokeRgb = mixRgb(accent, { r: 255, g: 255, b: 255 }, 0.35);

  const artistSummary = current ? (current.artists.length ? current.artists : current.albumArtists).join(", ") : "";
  const similar = useFindSimilarByEar(server, current?.id, 15, nowPlayingPane === "similar" && !!current && !isOnline);
  const comments = useOnlineTrackComments(
    server,
    isOnline ? (meta?.track.pluginId ?? "") : "auto",
    isOnline ? (meta?.track.externalId ?? "") : (current?.id ?? ""),
    canComments && !!current,
    current?.name ?? "",
    artistSummary,
  );
  const sourcesQuery = useTrackSources(
    server,
    {
      itemId: !isOnline ? current?.id : meta?.localItemId,
      pluginId: meta?.track.pluginId,
      externalId: meta?.track.externalId,
      title: current?.name ?? "",
      artist: artistSummary,
      album: meta?.track.album || current?.albumName || "",
      durationMs,
    },
    menuOpen && sourcesOpen && !!current,
  );

  // Close the sources sub-panel when the menu closes or the active track changes
  // so ListTrackSources never fires automatically in the background.
  useEffect(() => {
    if (!menuOpen) setSourcesOpen(false);
  }, [menuOpen]);
  useEffect(() => {
    setSourcesOpen(false);
  }, [current?.id]);

  const tabs: { id: NowPlayingPane; label: string; count?: number }[] = [
    { id: "lyrics", label: t("music.lyrics") },
    { id: "stage", label: t("music.paneStage") },
    { id: "queue", label: t("music.queue") },
    { id: "wall", label: t("music.paneWall") },
    ...(canComments ? [{ id: "comments" as const, label: t("music.comments"), count: comments.data?.total ?? 0 }] : []),
    ...(!isOnline ? [{ id: "similar" as const, label: t("music.byEarTitle") }] : []),
  ];
  const activePane: NowPlayingPane = tabs.some((x) => x.id === nowPlayingPane) ? nowPlayingPane : "lyrics";

  // Escape to close; 1..6 (or Cmd/Ctrl + 1..6) to switch Now Playing panes (mygo-music ui_main.go).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (menuOpen) setMenuOpen(false);
        else dismiss();
        return;
      }
      const target = e.target;
      if (target instanceof HTMLElement && ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName)) return;
      const num = Number(e.key);
      if (num >= 1 && num <= tabs.length && !e.altKey) {
        e.preventDefault();
        setNowPlayingPane(tabs[num - 1]!.id);
        bumpChrome();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [bumpChrome, dismiss, menuOpen, setNowPlayingPane, tabs]);

  // Auto-scroll active track into view when opening the Queue pane (mygo-music queuePane).
  useEffect(() => {
    if (activePane !== "queue") return;
    activeQueueRowRef.current?.scrollIntoView({ block: "center", behavior: "smooth" });
  }, [activePane, index]);

  if (!current || !server) return null;

  const artists = (current.artists.length ? current.artists : current.albumArtists).join(", ");
  const shownPosMs = scrubPreviewMs ?? positionMs;
  const progress = durationMs > 0 ? Math.max(0, Math.min(1, shownPosMs / durationMs)) : 0;
  const remainingMs = Math.max(0, durationMs - shownPosMs);
  const isLossless = meta?.quality === "lossless" || meta?.quality === "hires";

  const isFullViewportPane = activePane === "stage" || activePane === "wall";
  const vh = typeof window !== "undefined" ? Math.max(1, window.innerHeight) : 900;
  const pulledFrac = Math.min(1, Math.max(0, pullY / vh));
  const pullScale = pullY > 0 ? 1 - 0.1 * pulledFrac : 1;
  const pullRadius = pullY > 0 ? Math.min(28, (pullY / 120) * 28) : 0;
  const translateY = closing ? "100%" : mounted ? `${pullY}px` : "100%";

  const finishPull = () => {
    const p = pullRef.current;
    if (!p) return;
    pullRef.current = null;
    let vy = 0;
    if (p.samples.length >= 2) {
      const last = p.samples[p.samples.length - 1]!;
      const first = p.samples[0]!;
      const dt = (last.t - first.t) / 1000;
      if (dt > 0.005) vy = (last.y - first.y) / dt;
    }
    if (pullY > vh * 0.2 || (pullY > 28 && vy > 700)) {
      dismiss();
    } else {
      setPullY(0);
    }
  };

  const atRest = entered && !closing && pullY === 0;

  // Hide the underlying app subtree from the browser compositor while the
  // full-screen player completely covers the viewport at rest, restoring it
  // immediately on entrance, pull-to-dismiss, or close.
  useEffect(() => {
    onOpaqueChange?.(atRest);
  }, [atRest, onOpaqueChange]);

  useEffect(() => {
    return () => onOpaqueChange?.(false);
  }, [onOpaqueChange]);

  return (
    <div
      onPointerMove={handleRootPointerMove}
      onPointerLeave={() => {
        lastPointerRef.current = null;
        if (!menuOpen) setChromeVisible(false);
      }}
      style={
        atRest
          ? undefined
          : {
              transform: `translate3d(0, ${translateY}, 0) scale(${pullScale})`,
              borderRadius: `${pullRadius}px`,
              transformOrigin: "50% 0%",
              transition:
                pullRef.current !== null
                  ? "none"
                  : "transform 340ms cubic-bezier(0.22, 1, 0.36, 1), border-radius 240ms ease",
            }
      }
      className="fixed inset-0 z-50 isolate flex flex-col overflow-hidden overscroll-none bg-[#0b0b0d] text-white"
    >
      {/* Living Cover-Tinted Ambient Backdrop (WebGL Fog or smooth HSV gradient) */}
      <AmbientBackdrop
        tint={tint}
        coverUrl={coverUrl}
        playing={playing}
        fog={mp.coverBackdrop && mp.fogBackdrop}
        engine={engine}
      />

      {/* Overlaid top dismiss strip & auto-hiding pill tabs (never push cover/lyrics down, matching mygo-music) */}
      <header
        onPointerDown={(e) => {
          if ((e.target as HTMLElement).closest("button")) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          pullRef.current = { startY: e.clientY, samples: [{ t: performance.now(), y: e.clientY }] };
        }}
        onPointerMove={(e) => {
          const p = pullRef.current;
          if (!p) return;
          const dy = Math.max(0, e.clientY - p.startY);
          p.samples.push({ t: performance.now(), y: e.clientY });
          if (p.samples.length > 6) p.samples.shift();
          setPullY(dy);
        }}
        onPointerUp={finishPull}
        onPointerCancel={finishPull}
        className="absolute inset-x-0 top-0 z-30 flex h-11 cursor-grab items-center justify-center active:cursor-grabbing"
      >
        <button
          type="button"
          onClick={dismiss}
          aria-label={t("action.close")}
          className={`flex h-8 w-14 items-center justify-center rounded-full text-white/70 transition-all duration-200 hover:bg-white/10 hover:text-white ${
            chromeVisible ? "opacity-100" : "opacity-0 hover:opacity-100"
          }`}
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" className="size-5">
            <path d="M6 9l6 6 6-6" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </button>
      </header>

      {/* Overlaid Pill Tabs aligned strictly with cover's left edge (npTabsRow in mygo-music) */}
      <div
        className={`pointer-events-none absolute inset-x-0 top-11 z-30 mx-auto flex w-full max-w-[1280px] flex-wrap items-center gap-2 px-6 transition-opacity duration-250 sm:px-[72px] ${
          chromeVisible || menuOpen ? "opacity-100" : "opacity-0 hover:opacity-100"
        }`}
      >
        <div role="tablist" className="pointer-events-auto flex flex-wrap items-center gap-1">
          {tabs.map((tab, idx) => {
            const selected = activePane === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={selected}
                title={`${tab.label} (${idx + 1})`}
                onClick={() => setNowPlayingPane(tab.id)}
                className={`inline-flex h-7 items-center gap-1.5 rounded-full px-3 text-[12.5px] font-semibold transition-colors ${
                  selected ? "bg-white/16 text-white" : "text-white/55 hover:bg-white/8 hover:text-white/90"
                }`}
              >
                <span>{tab.label}</span>
                {tab.count !== undefined && tab.count > 0 && (
                  <span className="text-[11.5px] opacity-80 tabular-nums">{formatShortCount(tab.count)}</span>
                )}
              </button>
            );
          })}
        </div>

        {/* Stage style switcher sits subtly beside tabs only in Stage mode */}
        {activePane === "stage" && (
          <div className="pointer-events-auto ml-auto flex flex-wrap items-center gap-1.5">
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
                  className={`rounded-full px-2.5 py-0.5 font-semibold transition-colors ${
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
          </div>
        )}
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
              trackKey={current.id}
              positionMs={positionMs}
              durationMs={durationMs}
              bufferedRatio={bufferedRatio}
              playing={playing}
              loading={isBuffering}
              onSeek={seek}
              onScrubPreview={setScrubPreviewMs}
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
                    className={`flex size-8 shrink-0 items-center justify-center rounded-full transition-colors ${
                      liked ? "text-[#ff4d6d]" : "text-white/60 hover:text-white"
                    }`}
                  >
                    <MusicHeartIcon size={17} filled={liked} />
                  </button>
                )}
              </div>

              <div className="flex items-center gap-4">
                <button
                  type="button"
                  onClick={cyclePlayMode}
                  aria-label={
                    playMode === "one"
                      ? t("music.playModeOne")
                      : playMode === "shuffle"
                        ? t("music.playModeShuffle")
                        : t("music.playModeOrder")
                  }
                  title={
                    playMode === "one"
                      ? t("music.playModeOne")
                      : playMode === "shuffle"
                        ? t("music.playModeShuffle")
                        : t("music.playModeOrder")
                  }
                  className="flex size-8 items-center justify-center rounded-full text-white/65 transition-colors hover:text-white active:scale-90"
                >
                  {playMode === "shuffle" ? (
                    <MusicShuffleIcon size={17} />
                  ) : (
                    <MusicRepeatIcon size={17} one={playMode === "one"} />
                  )}
                </button>
                <button
                  type="button"
                  onClick={prev}
                  aria-label={t("player.previous")}
                  className="flex size-9 items-center justify-center rounded-full text-white/90 transition-all hover:text-white active:scale-90"
                >
                  <MusicPrevIcon size={20} />
                </button>
                <button
                  type="button"
                  onClick={togglePlay}
                  aria-label={playing ? t("player.pause") : t("player.play")}
                  className="flex size-10 items-center justify-center rounded-full text-white transition-transform hover:scale-108 active:scale-92"
                >
                  {playing ? <MusicPauseIcon size={24} /> : <MusicPlayIcon size={25} />}
                </button>
                <button
                  type="button"
                  onClick={next}
                  aria-label={t("player.next")}
                  className="flex size-9 items-center justify-center rounded-full text-white/90 transition-all hover:text-white active:scale-90"
                >
                  <MusicNextIcon size={20} />
                </button>
                <VolumePopoverButton
                  volume={volume}
                  muted={muted}
                  onVolumeChange={setVolume}
                  onToggleMute={toggleMute}
                  tone="dark"
                  iconSize={19}
                  className="size-8 active:scale-90"
                />
              </div>

              <div className="hidden flex-1 basis-0 justify-end text-xs text-white/55 tabular-nums sm:flex">
                {formatTrackTime(shownPosMs)} / {formatTrackTime(durationMs)}
              </div>
            </div>
          </div>
        </div>
      ) : (
        /* Standard Split Layout (exact proportions of mygo-music ui_nowplaying.go) */
        <div className="relative z-10 mx-auto flex min-h-0 w-full max-w-[1280px] flex-1 flex-col gap-10 overflow-y-auto px-6 py-10 [scrollbar-width:none] sm:px-[72px] lg:flex-row lg:items-stretch lg:gap-[72px] lg:overflow-visible lg:py-0 [&::-webkit-scrollbar]:hidden">
          {/* Left Column: Centered vertically in the full viewport */}
          <div className="relative isolate mx-auto flex w-full max-w-[420px] shrink-0 flex-col justify-center lg:mx-0 lg:w-[clamp(280px,34vw,420px)]">
            <TactileCover
              trackKey={current.id}
              trackIndex={index}
              coverUrl={coverUrl}
              previewUrl={tintCoverUrl}
              title={current.name}
              artist={artists}
              playing={playing}
              positionMs={shownPosMs}
              progress={progress}
              tint={tint}
              styleMode={mp.coverStyle}
              onNext={next}
              onPrev={prev}
            />

            {/* Track Title, Radio Chip, Artist/Album Links, Heart & Song Menu (•••) */}
            <div className="mt-7 mb-4 flex items-center gap-1.5">
              <div className="min-w-0 flex-1 pr-1">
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
                {meta?.rescuedByPluginName && (
                  <div className="mt-1 inline-flex items-center gap-1 rounded-full bg-white/12 px-2 py-0.5 text-[10.5px] font-medium text-white/75">
                    <span>{t("music.rescuedBy", { platform: meta.rescuedByPluginName })}</span>
                  </div>
                )}
                {archiveNotice && (
                  <div className="mt-1 inline-flex items-center gap-1 rounded-full bg-accent/25 px-2.5 py-0.5 text-[11px] font-medium text-white">
                    <span>{archiveNotice}</span>
                  </div>
                )}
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
                  className={`flex size-9 shrink-0 items-center justify-center rounded-full transition-colors ${
                    liked ? "text-[#ff4d6d]" : "text-white/65 hover:text-white"
                  }`}
                >
                  <MusicHeartIcon size={21} filled={liked} />
                </button>
              )}

              {/* Contextual Song & Visual Menu (mygo-music songMenu beside Heart, including Cover/Vinyl/Cassette) */}
              <div ref={menuWrapRef} className="relative -mr-1.5">
                <button
                  type="button"
                  onClick={() => setMenuOpen((v) => !v)}
                  aria-label="More options"
                  aria-expanded={menuOpen}
                  className="flex size-9 shrink-0 items-center justify-center rounded-full text-white/65 transition-colors hover:text-white"
                >
                  <MusicMoreIcon size={20} />
                </button>
                {menuOpen && (
                  <div
                    role="menu"
                    className="absolute right-0 bottom-full z-40 mb-2 w-56 rounded-2xl border border-white/14 bg-[#1c1c20]/94 p-1.5 text-[13px] text-white shadow-2xl backdrop-blur-2xl"
                  >
                    <div className="flex items-center gap-1 rounded-xl bg-white/8 p-1">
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
                          onClick={() => {
                            setMusicPrefs({ coverStyle: cs.id as CoverStyle });
                            setMenuOpen(false);
                          }}
                          className={`flex-1 rounded-lg py-1 text-center text-[12px] font-semibold transition-colors ${
                            mp.coverStyle === cs.id ? "bg-white/20 text-white" : "text-white/60 hover:text-white"
                          }`}
                        >
                          {cs.label}
                        </button>
                      ))}
                    </div>
                    <div className="my-1 h-px bg-white/10" />
                    <button
                      type="button"
                      onClick={() => {
                        setMusicPrefs({ fogBackdrop: !mp.fogBackdrop });
                        setMenuOpen(false);
                      }}
                      className="flex w-full items-center justify-between rounded-xl px-3 py-2 text-left hover:bg-white/10"
                    >
                      <span>{t("music.fogBackdrop")}</span>
                      <span className="text-xs text-white/60">{mp.fogBackdrop ? "ON" : "OFF"}</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setMusicPrefs({ karaokeHighlight: !mp.karaokeHighlight });
                        setMenuOpen(false);
                      }}
                      className="flex w-full items-center justify-between rounded-xl px-3 py-2 text-left hover:bg-white/10"
                    >
                      <span>{t("musicSettings.karaoke")}</span>
                      <span className="text-xs text-white/60">{mp.karaokeHighlight ? "ON" : "OFF"}</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setMusicPrefs({ showTranslation: !mp.showTranslation });
                        setMenuOpen(false);
                      }}
                      className="flex w-full items-center justify-between rounded-xl px-3 py-2 text-left hover:bg-white/10"
                    >
                      <span>{t("musicSettings.showTranslation")}</span>
                      <span className="text-xs text-white/60">{mp.showTranslation ? "ON" : "OFF"}</span>
                    </button>
                    <div className="my-1 h-px bg-white/10" />
                    <button
                      type="button"
                      onClick={() => setSourcesOpen((v) => !v)}
                      className="flex w-full items-center justify-between gap-2 rounded-xl px-3 py-2 text-left hover:bg-white/10"
                    >
                      <span className="flex items-center gap-2">
                        <Icon name="audio" size={14} />
                        <span>{t("music.sourcesTitle")}</span>
                      </span>
                      <Icon name="expand" size={12} className={`transition-transform ${sourcesOpen ? "rotate-180" : ""}`} />
                    </button>
                    {sourcesOpen && (
                      <div className="mx-1 mb-1 max-h-44 space-y-1 overflow-y-auto rounded-xl bg-white/[0.06] p-1.5">
                        {sourcesQuery.isPending ? (
                          <div className="px-2 py-1.5 text-[11.5px] text-white/60">{t("music.sourcesLoading")}</div>
                        ) : (sourcesQuery.data?.sources.length ?? 0) === 0 ? (
                          <div className="px-2 py-1.5 text-[11.5px] text-white/60">{t("music.sourcesEmpty")}</div>
                        ) : (
                          sourcesQuery.data!.sources.map((opt, idx) => {
                            const isCurrentOpt =
                              (!isOnline && opt.localItemId === current.id) ||
                              (isOnline && opt.pluginId === meta?.track.pluginId && opt.externalId === meta?.track.externalId);
                            return (
                              <button
                                key={`${opt.kind}:${opt.localItemId || opt.pluginId}:${opt.externalId}:${idx}`}
                                type="button"
                                disabled={!opt.available}
                                onClick={() => {
                                  setMenuOpen(false);
                                  setSourcesOpen(false);
                                  void switchTrackSource(opt);
                                }}
                                className={`flex w-full items-center justify-between gap-2 rounded-lg px-2 py-1.5 text-left text-[12px] transition-colors disabled:opacity-40 ${
                                  isCurrentOpt ? "bg-white/18 font-semibold text-white" : "text-white/80 hover:bg-white/10"
                                }`}
                              >
                                <span className="min-w-0 truncate">
                                  {opt.kind === "local"
                                    ? t("music.sourceLocal")
                                    : opt.kind === "cloud"
                                      ? t("music.sourceCloud")
                                      : opt.pluginName || opt.pluginId}
                                </span>
                                <span className="shrink-0 text-[10.5px] text-white/55">
                                  {opt.qualityLabel || (opt.lossless ? "FLAC" : "")}
                                </span>
                              </button>
                            );
                          })
                        )}
                      </div>
                    )}
                    {isOnline && meta?.track && !meta.localItemId && (
                      <button
                        type="button"
                        disabled={archiveMut.isPending}
                        onClick={() => {
                          setMenuOpen(false);
                          archiveMut.mutate(
                            {
                              kind: "track",
                              tracks: [meta.track],
                              title: meta.track.title,
                              artist: meta.track.artist,
                            },
                            {
                              onSuccess: (res) => {
                                const msg =
                                  res.statusMessage === "no_music_library"
                                    ? t("music.archivedNoLibrary")
                                    : res.queuedCount > 0
                                      ? t("music.archivedQueued", { count: res.queuedCount })
                                      : t("music.archivedAlreadyLocal");
                                setArchiveNotice(msg);
                                window.setTimeout(() => setArchiveNotice(null), 4000);
                              },
                            },
                          );
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-left hover:bg-white/10"
                      >
                        <Icon name="downloads" size={14} />
                        <span>{t("music.archiveToLibrary")}</span>
                      </button>
                    )}
                    {isOnline && meta?.track.artistId && (
                      <button
                        type="button"
                        onClick={() => {
                          setMenuOpen(false);
                          setViewMode("bar");
                          void navigate({
                            to: "/music/artist/$pluginId/$artistId",
                            params: { pluginId: meta.track.pluginId, artistId: meta.track.artistId },
                          });
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-left hover:bg-white/10"
                      >
                        <Icon name="profile" size={14} />
                        <span className="truncate">{artists}</span>
                      </button>
                    )}
                    {isOnline && meta?.track.albumId && (
                      <button
                        type="button"
                        onClick={() => {
                          setMenuOpen(false);
                          setViewMode("bar");
                          void navigate({
                            to: "/music/album/$pluginId/$albumId",
                            params: { pluginId: meta.track.pluginId, albumId: meta.track.albumId },
                          });
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-left hover:bg-white/10"
                      >
                        <Icon name="music" size={14} />
                        <span className="truncate">{meta.track.album || t("music.albums")}</span>
                      </button>
                    )}
                    {!isOnline && (
                      <>
                        <button
                          type="button"
                          onClick={() => {
                            setMenuOpen(false);
                            void startSongRadio(server, current);
                          }}
                          className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-left hover:bg-white/10"
                        >
                          <Icon name="discover" size={14} />
                          <span>{t("music.songRadio")}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            setMenuOpen(false);
                            libActions.add.mutate({ itemId: current.id, pinned: true });
                          }}
                          className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-left hover:bg-white/10"
                        >
                          <Icon name="favorite" size={14} />
                          <span>{t("music.addToMyLibrary")}</span>
                        </button>
                      </>
                    )}
                    <button
                      type="button"
                      onClick={() => {
                        setMenuOpen(false);
                        setViewMode("bar");
                        void navigate({ to: "/settings/$section", params: { section: "music" } });
                      }}
                      className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-left text-white/80 hover:bg-white/10 hover:text-white"
                    >
                      <Icon name="settings" size={14} />
                      <span>{t("settings.music")}</span>
                    </button>
                  </div>
                )}
              </div>
            </div>

            {/* Comet Scrubber */}
            <CometScrubber
              trackKey={current.id}
              positionMs={positionMs}
              durationMs={durationMs}
              bufferedRatio={bufferedRatio}
              playing={playing}
              loading={isBuffering}
              onSeek={seek}
              onScrubPreview={setScrubPreviewMs}
              engine={engine}
              trackColor="rgba(255,255,255,0.16)"
              bufferColor="rgba(255,255,255,0.34)"
              fillColor="rgba(255,255,255,0.9)"
              smokeColor={rgbCss(smokeRgb)}
              height={16}
            />

            {/* Time + Golden Lossless Badge + Remaining Time (fixed height h-5 so badge never shifts layout) */}
            <div className="mt-1 flex h-5 items-center justify-between text-[11px] text-white/50 tabular-nums">
              <span>{formatTrackTime(shownPosMs)}</span>
              {isLossless && (
                <span className="rounded border border-[#f5d58a]/55 px-1.5 py-0.5 text-[9.5px] leading-none font-extrabold tracking-[0.06em] text-[#f5d58a]">
                  {meta?.localItemId ? t("music.localLossless") : t("music.losslessBadge")}
                </span>
              )}
              <span>{isBuffering ? t("music.buffering") : `-${formatTrackTime(remainingMs)}`}</span>
            </div>

            {/* Large Clean Transport Controls — Unified Play Mode (left), Prev / Play / Next, Volume Popover (right) */}
            <div className="mt-4 flex items-center justify-center gap-6">
              <button
                type="button"
                onClick={cyclePlayMode}
                aria-label={
                  playMode === "one"
                    ? t("music.playModeOne")
                    : playMode === "shuffle"
                      ? t("music.playModeShuffle")
                      : t("music.playModeOrder")
                }
                title={
                  playMode === "one"
                    ? t("music.playModeOne")
                    : playMode === "shuffle"
                      ? t("music.playModeShuffle")
                      : t("music.playModeOrder")
                }
                className="flex size-9 items-center justify-center rounded-full text-white/65 transition-colors hover:text-white active:scale-90"
              >
                {playMode === "shuffle" ? (
                  <MusicShuffleIcon size={19} />
                ) : (
                  <MusicRepeatIcon size={19} one={playMode === "one"} />
                )}
              </button>
              <button
                type="button"
                onClick={prev}
                aria-label={t("player.previous")}
                className="flex size-10 items-center justify-center rounded-full text-white/90 transition-all hover:scale-105 hover:text-white active:scale-90"
              >
                <MusicPrevIcon size={24} />
              </button>
              <button
                type="button"
                onClick={togglePlay}
                aria-label={playing ? t("player.pause") : t("player.play")}
                className="flex size-13 items-center justify-center rounded-full text-white transition-transform hover:scale-108 active:scale-92"
              >
                {playing ? <MusicPauseIcon size={32} /> : <MusicPlayIcon size={33} />}
              </button>
              <button
                type="button"
                onClick={next}
                aria-label={t("player.next")}
                className="flex size-10 items-center justify-center rounded-full text-white/90 transition-all hover:scale-105 hover:text-white active:scale-90"
              >
                <MusicNextIcon size={24} />
              </button>
              <VolumePopoverButton
                volume={volume}
                muted={muted}
                onVolumeChange={setVolume}
                onToggleMute={toggleMute}
                tone="dark"
                iconSize={21}
                className="size-9 active:scale-90"
              />
            </div>
          </div>

          {/* Right Column: Borderless floating content directly on the ambient backdrop */}
          <div className="relative flex min-h-80 min-w-0 flex-1 flex-col overflow-hidden">
            {activePane === "lyrics" && <BorderlessLyricsPane positionMs={positionMs} onSeek={seek} />}

            {activePane === "queue" && (
              <OverlayScrollArea
                trackInsetTop={64}
                trackInsetBottom={32}
                className="pt-[10vh] pr-4 pb-16"
                style={{
                  maskImage: "linear-gradient(180deg, transparent 0%, black 10%, black 88%, transparent 100%)",
                  WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 10%, black 88%, transparent 100%)",
                }}
              >
                <ol className="space-y-0.5">
                  {queue.map((item, i) => {
                    const active = i === index;
                    const itemDurMs = item.runtime ? pbDurationMs(item.runtime) : 0;
                    return (
                      <li key={`${item.id}-${i}`} ref={active ? activeQueueRowRef : undefined} className="group relative">
                        <button
                          type="button"
                          onClick={() => jumpTo(i)}
                          className={`flex h-[58px] w-full items-center gap-3.5 rounded-[12px] px-2.5 pr-4 text-left transition-colors ${
                            active ? "bg-white/12 text-white" : "text-white/88 hover:bg-white/8 hover:text-white"
                          }`}
                        >
                          <Artwork src={coverUrlFor(item, 96)} alt={item.name} icon="music" className="size-[42px] shrink-0 rounded-[7px] shadow-sm" />
                          <div className="min-w-0 flex-1">
                            <div className="truncate text-[14px] font-semibold">{item.name}</div>
                            <div className="mt-0.5 truncate text-[12.5px] text-white/55">
                              {(item.artists.length ? item.artists : item.albumArtists).join(", ")}
                            </div>
                          </div>
                          {itemDurMs > 0 && (
                            <span
                              className={`text-[12px] text-white/40 tabular-nums transition-opacity ${
                                active ? "" : "group-hover:opacity-0"
                              }`}
                            >
                              {formatTrackTime(itemDurMs)}
                            </span>
                          )}
                        </button>
                        {!active && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              removeAt(i);
                            }}
                            aria-label={t("action.close")}
                            className="absolute top-1/2 right-2.5 flex size-7 -translate-y-1/2 items-center justify-center rounded-full text-white/50 opacity-0 transition-opacity hover:bg-white/14 hover:text-white group-hover:opacity-100"
                          >
                            <Icon name="close" size={13} />
                          </button>
                        )}
                      </li>
                    );
                  })}
                </ol>
              </OverlayScrollArea>
            )}

            {activePane === "comments" && (
              <MusicCommentsPane
                server={server}
                pluginId={isOnline ? (meta?.track.pluginId ?? "") : "auto"}
                trackId={isOnline ? (meta?.track.externalId ?? "") : current.id}
                initialData={comments.data}
                initialLoading={comments.isPending}
                canPostComment={canPostComment}
                canLikeComment={canLikeComment}
                onRequireSignIn={() => {
                  if (meta?.track.pluginId) promptPlatformSignIn(server, meta.track.pluginId);
                }}
              />
            )}

            {activePane === "similar" && (
              <div className="flex-1 space-y-1.5 overflow-y-auto pt-[10vh] pr-2 pb-12">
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
 * - 30px font-extrabold lines floating directly on the ambient backdrop,
 * - Smooth per-word alpha interpolation (0.38 -> 1.0) on word-timed karaoke lines,
 * - Auto-hiding overlay scrollbar revealed only when the user manually scrolls,
 * - Pauses auto-scroll when scrolling manually (with a quick snap-back button).
 */
function BorderlessLyricsPane({
  positionMs,
  onSeek,
}: {
  positionMs: number;
  onSeek: (ms: number) => void;
}) {
  const { server, current, onlineMeta, resolving, lyricsLoading, playing, getLivePositionMs } = useMusicPlayer();
  const mp = usePrefs().music;
  const isOnline = isOnlineTrackId(current?.id);
  const q = useLyrics(server!, current?.id ?? "", !!server && !!current && !isOnline);
  const scrollRef = useRef<HTMLDivElement>(null);
  const activeRef = useRef<HTMLButtonElement>(null);
  const suppressAutoScrollRef = useRef(0);
  const [userScrolling, setUserScrolling] = useState(false);
  const scrollReleaseTimerRef = useRef<number | null>(null);

  const lyricsData = isOnline && current ? onlineMeta[current.id]?.lyrics : q.data;
  const lines = lyricsData?.lines ?? [];
  const activeIdx = lyricsData?.synced ? lyricLineAt(lines, positionMs) : -1;

  const scrollToActive = useCallback((behavior: ScrollBehavior = "smooth") => {
    const container = scrollRef.current;
    const el = activeRef.current;
    if (!container || !el) return;
    suppressAutoScrollRef.current = performance.now() + 750;
    const targetTop = el.offsetTop - container.clientHeight * 0.3;
    container.scrollTo({ top: Math.max(0, targetTop), behavior });
  }, []);

  // Reset manual scroll lock on track change.
  useEffect(() => {
    setUserScrolling(false);
    if (scrollReleaseTimerRef.current) window.clearTimeout(scrollReleaseTimerRef.current);
  }, [current?.id]);

  // Scroll active line to ~30% down the scroll viewport unless the user is manually browsing lyrics.
  useEffect(() => {
    if (userScrolling) return;
    scrollToActive("smooth");
  }, [activeIdx, scrollToActive, userScrolling]);

  useEffect(() => {
    return () => {
      if (scrollReleaseTimerRef.current) window.clearTimeout(scrollReleaseTimerRef.current);
    };
  }, []);

  const markManualScroll = () => {
    setUserScrolling(true);
    if (scrollReleaseTimerRef.current) window.clearTimeout(scrollReleaseTimerRef.current);
    scrollReleaseTimerRef.current = window.setTimeout(() => setUserScrolling(false), 4500);
  };

  if (isOnline ? (resolving || lyricsLoading) && !lyricsData : q.isPending) {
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
      <div className="relative flex flex-1 items-center justify-center px-6 text-center">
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
    <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
      <OverlayScrollArea
        scrollRef={scrollRef}
        suppressAutoScrollRef={suppressAutoScrollRef}
        trackInsetTop={72}
        trackInsetBottom={56}
        onWheel={markManualScroll}
        onTouchMove={markManualScroll}
        className="pt-[12vh] pr-5 pb-[45vh]"
        style={{
          maskImage: "linear-gradient(180deg, transparent 0%, black 11%, black 80%, transparent 100%)",
          WebkitMaskImage: "linear-gradient(180deg, transparent 0%, black 11%, black 80%, transparent 100%)",
        }}
      >
        <div className="flex flex-col gap-2">
          {lines.map((line, i) => {
            const isActive = i === activeIdx;
            const startMs = line.start ? pbDurationMs(line.start) : undefined;
            const hasCues = mp.karaokeHighlight && isActive && line.cues.length > 0;
            const cleanTranslation = line.translation?.trim();
            const showTrans = mp.showTranslation && !!cleanTranslation && cleanTranslation !== "//";
            return (
              <button
                key={i}
                ref={isActive ? activeRef : undefined}
                type="button"
                disabled={startMs === undefined}
                onClick={() => {
                  if (startMs !== undefined) {
                    setUserScrolling(false);
                    onSeek(startMs);
                  }
                }}
                className={`group block w-full origin-left rounded-xl px-2.5 py-2 text-left transition-[transform,opacity,background-color] duration-300 ease-out hover:bg-white/[0.05] ${
                  isActive
                    ? "scale-100 opacity-100 [text-shadow:0_2px_14px_rgba(0,0,0,0.28)]"
                    : "scale-[0.96] opacity-40 hover:opacity-70"
                }`}
              >
                <div className={`${fontSizeClass} leading-[1.3] font-bold tracking-[-0.02em] text-white`}>
                  {hasCues ? (
                    <SmoothWordKaraoke
                      text={line.text}
                      cues={line.cues}
                      positionMs={positionMs}
                      lineStartMs={startMs ?? 0}
                      playing={playing}
                      getLivePositionMs={getLivePositionMs}
                    />
                  ) : (
                    line.text || "♪"
                  )}
                </div>
                {showTrans && (
                  <div className="mt-1.5 text-[15px] leading-snug font-medium text-white/55">{cleanTranslation}</div>
                )}
                {mp.showRomanization && line.romanization && (
                  <div className="mt-0.5 text-[13px] font-medium text-white/45">{line.romanization}</div>
                )}
              </button>
            );
          })}
        </div>
      </OverlayScrollArea>

      {/* Snap-back pill when user scrolls manually away from the active line */}
      {userScrolling && activeIdx >= 0 && (
        <button
          type="button"
          onClick={() => {
            setUserScrolling(false);
            scrollToActive("smooth");
          }}
          className="absolute right-5 bottom-4 z-30 rounded-full border border-white/15 bg-black/55 px-3.5 py-1.5 text-xs font-semibold text-white/85 shadow-lg backdrop-blur-xl transition hover:bg-black/75 hover:text-white"
        >
          回到当前歌词
        </button>
      )}
    </div>
  );
}

interface KaraokeSegment {
  chunk: string;
  startMs: number;
  endMs: number;
  inlineBlock: boolean;
}

/**
 * 60fps word-by-word karaoke sweep highlight:
 * - Un-sung characters stay softly dimmed (rgba 0.34),
 * - Currently sung word sweeps left-to-right via linear-gradient text clip with gentle lift & soft glow,
 * - Already sung words hold full crisp white with subtle luminance.
 * Directly updates span styles inside requestAnimationFrame so playback never triggers 60Hz React re-renders.
 */
function SmoothWordKaraoke({
  text,
  cues,
  positionMs,
  lineStartMs,
  playing,
  getLivePositionMs,
}: {
  text: string;
  cues: LyricLine["cues"];
  positionMs: number;
  lineStartMs: number;
  playing: boolean;
  getLivePositionMs: () => number;
}) {
  const segments = useMemo<KaraokeSegment[]>(() => {
    const out: KaraokeSegment[] = [];
    let cursor = 0;
    let prevEndMs = lineStartMs;
    for (let i = 0; i < cues.length; i++) {
      const c = cues[i]!;
      const next = cues[i + 1];
      const startPos = Math.max(cursor, Math.min(text.length, c.position));
      const endPos =
        c.endPosition > startPos
          ? Math.min(text.length, c.endPosition)
          : next
            ? Math.min(text.length, next.position)
            : text.length;
      const sMs = c.start ? pbDurationMs(c.start) : lineStartMs;
      const eMs = c.end ? pbDurationMs(c.end) : next?.start ? pbDurationMs(next.start) : sMs + 300;
      if (startPos > cursor) {
        const gap = text.slice(cursor, startPos);
        out.push({
          chunk: gap,
          startMs: prevEndMs,
          endMs: Math.max(prevEndMs + 1, sMs),
          inlineBlock: false,
        });
      }
      const chunk = text.slice(startPos, endPos);
      if (chunk) {
        out.push({
          chunk,
          startMs: sMs,
          endMs: Math.max(sMs + 50, eMs),
          inlineBlock: !/\s/.test(chunk),
        });
      }
      cursor = endPos;
      prevEndMs = Math.max(sMs + 50, eMs);
    }
    if (cursor < text.length) {
      out.push({
        chunk: text.slice(cursor),
        startMs: prevEndMs,
        endMs: prevEndMs + 200,
        inlineBlock: false,
      });
    }
    return out;
  }, [text, cues, lineStartMs]);

  const spanRefs = useRef<(HTMLSpanElement | null)[]>([]);

  const paintAt = useCallback(
    (nowMs: number) => {
      // Skip 60fps DOM/style writes when the active line has been scrolled offscreen.
      const firstEl = spanRefs.current[0];
      if (firstEl) {
        const rect = firstEl.getBoundingClientRect();
        if (rect.bottom < -40 || rect.top > window.innerHeight + 40) return;
      }
      for (let i = 0; i < segments.length; i++) {
        const el = spanRefs.current[i];
        const seg = segments[i];
        if (!el || !seg) continue;
        const dur = Math.max(50, seg.endMs - seg.startMs);
        const frac = Math.max(0, Math.min(1, (nowMs - seg.startMs) / dur));
        if (frac <= 0) {
          el.style.backgroundImage = "none";
          el.style.webkitBackgroundClip = "";
          el.style.backgroundClip = "";
          el.style.color = "rgba(255,255,255,0.34)";
          el.style.textShadow = "none";
          if (seg.inlineBlock) el.style.transform = "";
        } else if (frac >= 1) {
          el.style.backgroundImage = "none";
          el.style.webkitBackgroundClip = "";
          el.style.backgroundClip = "";
          el.style.color = "rgba(255,255,255,1)";
          el.style.textShadow = "0 0 14px rgba(255,255,255,0.22)";
          if (seg.inlineBlock) el.style.transform = "";
        } else {
          // Soft 24% feather gradient sweeping cleanly from 0% to 100% across the word.
          const edge = frac * 124 - 12;
          const p1 = Math.max(0, Math.min(100, edge - 12)).toFixed(1);
          const p2 = Math.max(0, Math.min(100, edge + 12)).toFixed(1);
          el.style.backgroundImage = `linear-gradient(90deg, rgba(255,255,255,1) 0%, rgba(255,255,255,1) ${p1}%, rgba(255,255,255,0.34) ${p2}%, rgba(255,255,255,0.34) 100%)`;
          el.style.webkitBackgroundClip = "text";
          el.style.backgroundClip = "text";
          el.style.color = "transparent";
          const pulse = Math.sin(Math.PI * frac);
          el.style.textShadow = `0 0 ${(10 * pulse).toFixed(1)}px rgba(255,255,255,${(0.35 * pulse).toFixed(2)})`;
          if (seg.inlineBlock) {
            el.style.transform = `translate3d(0,${(-1.4 * pulse).toFixed(2)}px,0)`;
          }
        }
      }
    },
    [segments],
  );

  // Sync immediately when paused or scrubbing while paused.
  useEffect(() => {
    if (!playing) {
      paintAt(positionMs);
    }
  }, [paintAt, playing, positionMs]);

  // Drive smooth 60fps sweep uninterrupted while actively playing.
  useEffect(() => {
    if (!playing) return;
    paintAt(getLivePositionMs());
    let raf = 0;
    const step = () => {
      paintAt(getLivePositionMs());
      raf = window.requestAnimationFrame(step);
    };
    raf = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(raf);
  }, [playing, paintAt, getLivePositionMs]);

  return (
    <>
      {segments.map((seg, i) => (
        <span
          key={i}
          ref={(el) => {
            spanRefs.current[i] = el;
          }}
          className={seg.inlineBlock ? "inline-block" : "inline whitespace-pre-wrap"}
          style={{ color: "rgba(255,255,255,0.34)" }}
        >
          {seg.chunk}
        </span>
      ))}
    </>
  );
}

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
  isUnauthenticated,
  lyricLineAt,
  sizedMusicCover,
  useFindSimilarByEar,
  useLikeOnlineComment,
  useLyrics,
  useMusicLibraryActions,
  useOnlineTrackComments,
  usePostOnlineComment,
} from "@mavio/client-ts";
import type { LyricLine } from "@mavio/proto/mavio/library/v1/item_pb";
import type { OnlineTrackComment } from "@mavio/proto/mavio/music/v1/music_pb";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { useNavigate } from "@tanstack/react-router";
import { type ReactNode, type RefObject, useCallback, useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { type CoverStyle, setMusicPrefs, type StageStyle, usePrefs } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { AmbientBackdrop, luminousAccent, mixRgb, rgbCss, useCoverTint } from "./ambient-backdrop.tsx";
import { CometScrubber, SlimVolumeSlider } from "./comet-scrubber.tsx";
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
import { StageLyricsView } from "./stage-lyrics.tsx";
import { TactileCover } from "./tactile-cover.tsx";

function formatShortCount(n: number): string {
  if (n <= 0) return "";
  if (n >= 100_000_000) return `${(n / 100_000_000).toFixed(1)}亿`;
  if (n >= 10_000) return `${(n / 10_000).toFixed(1)}万`;
  return String(n);
}

function formatCommentDate(ms: number): string {
  const diffSec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diffSec < 60) return "刚刚";
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`;
  const d = new Date(ms);
  const pad = (v: number) => String(v).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** Crisp thumb-up icon modeled on QQ Music macOS comments. */
function ThumbUpIcon({ filled = false, size = 14 }: { filled?: boolean; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 20 20" fill={filled ? "currentColor" : "none"} aria-hidden>
      <path
        d="M6.2 9.1 9.1 3.3a1.45 1.45 0 0 1 2.7.95l-.65 2.85h4.25a1.8 1.8 0 0 1 1.76 2.18l-1.15 5.4a2.2 2.2 0 0 1-2.15 1.72H6.2m0-7.3H3.8A1.3 1.3 0 0 0 2.5 10.4v4.7a1.3 1.3 0 0 0 1.3 1.3h2.4m0-7.3v7.3"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

/**
 * macOS / mygo-music style overlay scroll container:
 * - Always hides the clunky OS scrollbar track.
 * - Renders a delicate 4px translucent pill thumb on the right edge that fades
 *   in ONLY while scrolling (or hovering/dragging the track) and fades out
 *   smoothly 900ms after scroll ends.
 * - Supports `onlyManualReveal` so auto-following lyrics stay 100% clean until
 *   the user actually scrolls manually.
 */
function OverlayScrollArea({
  scrollRef: externalRef,
  className = "",
  style,
  trackInsetTop = 16,
  trackInsetBottom = 16,
  suppressAutoScrollRef,
  onWheel,
  onTouchMove,
  children,
}: {
  scrollRef?: RefObject<HTMLDivElement | null>;
  className?: string;
  style?: React.CSSProperties;
  trackInsetTop?: number;
  trackInsetBottom?: number;
  suppressAutoScrollRef?: RefObject<number>;
  onWheel?: React.WheelEventHandler<HTMLDivElement>;
  onTouchMove?: React.TouchEventHandler<HTMLDivElement>;
  children: ReactNode;
}) {
  const internalRef = useRef<HTMLDivElement>(null);
  const elRef = externalRef ?? internalRef;
  const [thumb, setThumb] = useState<{ top: number; height: number; scrollable: boolean }>({
    top: 0,
    height: 0,
    scrollable: false,
  });
  const [visible, setVisible] = useState(false);
  const [hoverTrack, setHoverTrack] = useState(false);
  const [dragging, setDragging] = useState(false);
  const hideTimerRef = useRef<number | null>(null);
  const dragRef = useRef<{ startY: number; startScroll: number; maxScroll: number; trackTravel: number } | null>(null);

  const measure = useCallback(() => {
    const el = elRef.current;
    if (!el) return;
    const { scrollTop, scrollHeight, clientHeight } = el;
    const maxScroll = scrollHeight - clientHeight;
    if (maxScroll <= 4 || clientHeight <= 0) {
      setThumb((prev) => (prev.scrollable ? { top: 0, height: 0, scrollable: false } : prev));
      return;
    }
    const trackH = Math.max(24, clientHeight - trackInsetTop - trackInsetBottom);
    const thumbH = Math.max(32, Math.min(trackH, (clientHeight / scrollHeight) * trackH));
    const travel = Math.max(0, trackH - thumbH);
    const top = trackInsetTop + (scrollTop / maxScroll) * travel;
    setThumb({ top, height: thumbH, scrollable: true });
  }, [elRef, trackInsetBottom, trackInsetTop]);

  const reveal = useCallback(() => {
    measure();
    setVisible(true);
    if (hideTimerRef.current) window.clearTimeout(hideTimerRef.current);
    hideTimerRef.current = window.setTimeout(() => setVisible(false), 950);
  }, [measure]);

  useEffect(() => {
    measure();
    const el = elRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [elRef, measure]);

  useEffect(() => {
    return () => {
      if (hideTimerRef.current) window.clearTimeout(hideTimerRef.current);
    };
  }, []);

  const showThumb = thumb.scrollable && (visible || hoverTrack || dragging);

  return (
    <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
      <div
        ref={elRef}
        onScroll={() => {
          measure();
          if (!suppressAutoScrollRef || performance.now() > suppressAutoScrollRef.current) {
            reveal();
          }
        }}
        onWheel={(e) => {
          if (suppressAutoScrollRef) suppressAutoScrollRef.current = 0;
          reveal();
          onWheel?.(e);
        }}
        onTouchMove={(e) => {
          if (suppressAutoScrollRef) suppressAutoScrollRef.current = 0;
          reveal();
          onTouchMove?.(e);
        }}
        style={style}
        className={`flex-1 overflow-y-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ${className}`}
      >
        {children}
      </div>

      {/* Auto-hiding overlay scrollbar track + draggable thumb */}
      <div
        aria-hidden
        onPointerEnter={() => {
          measure();
          setHoverTrack(true);
        }}
        onPointerLeave={() => setHoverTrack(false)}
        className="absolute inset-y-0 right-0 z-20 w-3.5"
      >
        <div
          onPointerDown={(e) => {
            const el = elRef.current;
            if (!el || !thumb.scrollable) return;
            e.preventDefault();
            e.stopPropagation();
            e.currentTarget.setPointerCapture(e.pointerId);
            const trackH = Math.max(24, el.clientHeight - trackInsetTop - trackInsetBottom);
            const travel = Math.max(1, trackH - thumb.height);
            dragRef.current = {
              startY: e.clientY,
              startScroll: el.scrollTop,
              maxScroll: Math.max(1, el.scrollHeight - el.clientHeight),
              trackTravel: travel,
            };
            setDragging(true);
            setVisible(true);
          }}
          onPointerMove={(e) => {
            const d = dragRef.current;
            const el = elRef.current;
            if (!d || !el) return;
            const dy = e.clientY - d.startY;
            el.scrollTop = Math.max(0, Math.min(d.maxScroll, d.startScroll + (dy / d.trackTravel) * d.maxScroll));
            measure();
          }}
          onPointerUp={() => {
            if (!dragRef.current) return;
            dragRef.current = null;
            setDragging(false);
            reveal();
          }}
          onPointerCancel={() => {
            dragRef.current = null;
            setDragging(false);
          }}
          style={{
            transform: `translate3d(0, ${thumb.top}px, 0)`,
            height: `${thumb.height}px`,
            opacity: showThumb ? 1 : 0,
            transition: dragging
              ? "opacity 150ms ease, background-color 150ms ease, width 150ms ease"
              : "opacity 420ms ease, background-color 150ms ease, width 150ms ease",
          }}
          className={`absolute right-1 cursor-pointer rounded-full ${
            dragging || hoverTrack ? "w-[6px] bg-white/48" : "w-[4px] bg-white/28"
          }`}
        />
      </div>
    </div>
  );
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
    removeAt,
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
  const [chromeVisible, setChromeVisible] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [scrubPreviewMs, setScrubPreviewMs] = useState<number | null>(null);
  const [commentText, setCommentText] = useState("");
  const [likedComments, setLikedComments] = useState<Record<string, boolean>>({});
  const pullRef = useRef<{ startY: number; samples: { t: number; y: number }[] } | null>(null);
  const idleTimerRef = useRef<number | null>(null);
  const menuWrapRef = useRef<HTMLDivElement>(null);
  const activeQueueRowRef = useRef<HTMLLIElement>(null);

  // Lock underlying document scrollbars while the full-screen player overlay is mounted
  // so no page scrollbar ever shows along the far right edge of the viewport.
  useEffect(() => {
    const html = document.documentElement;
    const body = document.body;
    const prevHtmlOverflow = html.style.overflow;
    const prevBodyOverflow = body.style.overflow;
    html.style.overflow = "hidden";
    body.style.overflow = "hidden";
    return () => {
      html.style.overflow = prevHtmlOverflow;
      body.style.overflow = prevBodyOverflow;
    };
  }, []);

  // Trigger smooth spring entrance on mount.
  useEffect(() => {
    const id = requestAnimationFrame(() => setMounted(true));
    return () => cancelAnimationFrame(id);
  }, []);

  const dismiss = useCallback(() => {
    if (closing) return;
    setClosing(true);
    window.setTimeout(() => setViewMode("bar"), 280);
  }, [closing, setViewMode]);

  // Auto-reveal top chevron & tabs on pointer motion, fading cleanly to 0% when idle or pointer leaves.
  const bumpChrome = useCallback(() => {
    setChromeVisible(true);
    if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
    idleTimerRef.current = window.setTimeout(() => setChromeVisible(false), 2400);
  }, []);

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
  const canComments = isOnline && !!platCaps?.supportsComments;
  const canPostComment = isOnline && !!platCaps?.supportsPostComment;
  const canLikeComment = isOnline && !!platCaps?.supportsLikeComment;

  const coverUrl = current ? coverUrlFor(current, 800) : undefined;
  const tintCoverUrl = current ? coverUrlFor(current, 160) : undefined;
  const tint = useCoverTint(server?.url, tintCoverUrl, current?.palette?.dominant);
  const accent = luminousAccent(tint);
  const smokeRgb = mixRgb(accent, { r: 255, g: 255, b: 255 }, 0.35);

  const similar = useFindSimilarByEar(server, current?.id, 15, nowPlayingPane === "similar" && !!current && !isOnline);
  const comments = useOnlineTrackComments(
    server,
    meta?.track.pluginId ?? "",
    meta?.track.externalId ?? "",
    canComments && !!current,
  );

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

  return (
    <div
      onPointerMove={bumpChrome}
      onPointerLeave={() => {
        if (!menuOpen) setChromeVisible(false);
      }}
      style={{
        transform: `translate3d(0, ${translateY}, 0) scale(${pullScale})`,
        borderRadius: `${pullRadius}px`,
        transformOrigin: "50% 0%",
        transition:
          pullRef.current !== null
            ? "none"
            : "transform 340ms cubic-bezier(0.22, 1, 0.36, 1), border-radius 240ms ease",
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
                  onClick={toggleShuffle}
                  aria-label={t("music.shuffleAll")}
                  className="flex size-8 items-center justify-center rounded-full transition-opacity hover:opacity-100"
                  style={{ color: shuffle ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
                >
                  <MusicShuffleIcon size={15} />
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
                <button
                  type="button"
                  onClick={cycleRepeat}
                  aria-label="Repeat"
                  className="flex size-8 items-center justify-center rounded-full transition-opacity hover:opacity-100"
                  style={{ color: repeat !== RepeatMode.OFF ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
                >
                  <MusicRepeatIcon size={15} one={repeat === RepeatMode.ONE} />
                </button>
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
          <div className="mx-auto flex w-full max-w-[420px] shrink-0 flex-col justify-center lg:mx-0 lg:w-[clamp(280px,34vw,420px)]">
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

            {/* Large Clean Transport Controls matching MyGo Music */}
            <div className="my-4 flex items-center justify-center gap-6">
              <button
                type="button"
                onClick={toggleShuffle}
                aria-label={t("music.shuffleAll")}
                className="flex size-9 items-center justify-center rounded-full transition-opacity hover:opacity-100 active:scale-90"
                style={{ color: shuffle ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
              >
                <MusicShuffleIcon size={17} />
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
              <button
                type="button"
                onClick={cycleRepeat}
                aria-label="Repeat"
                className="flex size-9 items-center justify-center rounded-full transition-opacity hover:opacity-100 active:scale-90"
                style={{ color: repeat !== RepeatMode.OFF ? rgbCss(accent) : "rgba(255,255,255,0.45)" }}
              >
                <MusicRepeatIcon size={17} one={repeat === RepeatMode.ONE} />
              </button>
            </div>

            {/* Slim Hover-Thickening Volume Slider with Wheel Support (mygo-music volumeSlider) */}
            <SlimVolumeSlider
              volume={volume}
              muted={muted}
              onVolumeChange={setVolume}
              onToggleMute={toggleMute}
              width={180}
            />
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

            {activePane === "comments" && (() => {
              const allComments = comments.data?.comments ?? [];
              const hotList = allComments.filter((c) => c.hot);
              const latestList = allComments.filter((c) => !c.hot);
              const renderCommentRow = (cm: OnlineTrackComment, isLast: boolean) => {
                const cmLiked = likedComments[cm.id] ?? cm.liked;
                const delta = cmLiked === cm.liked ? 0 : cmLiked ? 1 : -1;
                const likeCount = Math.max(0, cm.likes + delta);
                return (
                  <div
                    key={cm.id}
                    className={`flex gap-3 py-4 ${isLast ? "" : "border-b border-white/[0.07]"}`}
                  >
                    <Artwork
                      src={sizedMusicCover(cm.avatarUrl, 80)}
                      alt={cm.author}
                      icon="profile"
                      className="mt-0.5 size-[34px] shrink-0 rounded-full"
                    />
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-[13.5px] leading-snug font-semibold text-white/75">
                        {cm.author}
                      </div>
                      {cm.timeMs > 0n && (
                        <div className="mt-0.5 text-[11.5px] text-white/40 tabular-nums">
                          {formatCommentDate(Number(cm.timeMs))}
                        </div>
                      )}
                      <p className="mt-2 text-[14.5px] leading-[1.65] break-words whitespace-pre-wrap text-white/92">
                        {cm.text}
                      </p>
                      <div className="mt-2.5 flex items-center gap-4">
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
                            className={`inline-flex items-center gap-1.5 rounded-full py-0.5 text-[12.5px] tabular-nums transition-colors ${
                              cmLiked ? "text-[#ff5c77]" : "text-white/48 hover:text-white/85"
                            }`}
                          >
                            <ThumbUpIcon filled={cmLiked} size={14} />
                            {likeCount > 0 && <span>{formatShortCount(likeCount)}</span>}
                          </button>
                        ) : (
                          likeCount > 0 && (
                            <span className="inline-flex items-center gap-1.5 text-[12.5px] text-white/48 tabular-nums">
                              <ThumbUpIcon size={14} />
                              <span>{formatShortCount(likeCount)}</span>
                            </span>
                          )
                        )}
                      </div>
                    </div>
                  </div>
                );
              };

              return (
                <div className="flex min-h-0 flex-1 flex-col pt-[9vh]">
                  {/* QQ Music style section title bar */}
                  <div className="mb-2 flex items-baseline gap-2 pr-4 pb-2.5 border-b border-white/[0.08]">
                    <span className="text-[16px] font-bold text-white">{t("music.comments")}</span>
                    {(comments.data?.total ?? 0) > 0 && (
                      <span className="text-[13px] font-medium text-white/48 tabular-nums">
                        {comments.data!.total.toLocaleString()}
                      </span>
                    )}
                  </div>

                  <OverlayScrollArea
                    trackInsetTop={12}
                    trackInsetBottom={24}
                    className="pr-4 pb-10"
                    style={{
                      maskImage: "linear-gradient(180deg, black 0%, black 92%, transparent 100%)",
                      WebkitMaskImage: "linear-gradient(180deg, black 0%, black 92%, transparent 100%)",
                    }}
                  >
                    {comments.isPending && (
                      <div className="space-y-5 py-4">
                        {[78, 92, 64, 86, 70].map((w, idx) => (
                          <div key={idx} className="flex gap-3">
                            <div className="size-[34px] shrink-0 animate-pulse rounded-full bg-white/10" />
                            <div className="flex-1 space-y-2 pt-0.5">
                              <div className="h-3 w-24 animate-pulse rounded bg-white/10" />
                              <div className="h-2.5 w-32 animate-pulse rounded bg-white/8" />
                              <div className="h-4 animate-pulse rounded bg-white/10" style={{ width: `${w}%` }} />
                            </div>
                          </div>
                        ))}
                      </div>
                    )}
                    {!comments.isPending && allComments.length === 0 && (
                      <p className="p-10 text-center text-base font-semibold text-white/45">{t("music.noComments")}</p>
                    )}

                    {hotList.length > 0 && (
                      <section className="pt-2">
                        <h3 className="mb-1 text-[13.5px] font-bold tracking-wide text-white/80">
                          {t("music.hotComments")}
                        </h3>
                        {hotList.map((cm, idx) => renderCommentRow(cm, idx === hotList.length - 1))}
                      </section>
                    )}

                    {latestList.length > 0 && (
                      <section className={hotList.length > 0 ? "pt-6" : "pt-2"}>
                        {hotList.length > 0 && (
                          <h3 className="mb-1 text-[13.5px] font-bold tracking-wide text-white/80">
                            {t("music.comments")}
                          </h3>
                        )}
                        {latestList.map((cm, idx) => renderCommentRow(cm, idx === latestList.length - 1))}
                      </section>
                    )}
                  </OverlayScrollArea>

                  {/* Bottom sticky composer (QQ Music style) — only shown when the plugin genuinely supports posting */}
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
                      className="flex shrink-0 items-center gap-2.5 border-t border-white/10 py-3 pr-4"
                    >
                      <input
                        type="text"
                        value={commentText}
                        onChange={(e) => setCommentText(e.target.value)}
                        placeholder={t("music.commentPlaceholder")}
                        className="h-9 min-w-0 flex-1 rounded-full bg-white/10 px-4 text-[13.5px] text-white outline-none placeholder:text-white/42 focus:bg-white/16"
                      />
                      <button
                        type="submit"
                        disabled={!commentText.trim() || postComment.isPending}
                        className="h-9 shrink-0 rounded-full bg-white/18 px-4 text-[13px] font-semibold text-white transition hover:bg-white/28 disabled:opacity-35"
                      >
                        {t("music.postComment")}
                      </button>
                    </form>
                  )}
                </div>
              );
            })()}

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
  const { server, current, onlineMeta, resolving } = useMusicPlayer();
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
                className={`group block w-full origin-left rounded-xl px-2.5 py-2 text-left transition-all duration-500 ease-out hover:bg-white/[0.05] ${
                  isActive
                    ? "scale-100 opacity-100 drop-shadow-[0_2px_14px_rgba(0,0,0,0.28)]"
                    : "scale-[0.96] opacity-40 hover:opacity-70"
                }`}
              >
                <div className={`${fontSizeClass} leading-[1.3] font-bold tracking-[-0.02em] text-white`}>
                  {hasCues ? (
                    <SmoothWordKaraoke text={line.text} cues={line.cues} positionMs={positionMs} lineStartMs={startMs ?? 0} />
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

/** Smooth per-word brightness interpolation (0.38 -> 1.0) matching mygo-music timedLines. */
function SmoothWordKaraoke({
  text,
  cues,
  positionMs,
  lineStartMs,
}: {
  text: string;
  cues: LyricLine["cues"];
  positionMs: number;
  lineStartMs: number;
}) {
  const spans: { key: number; chunk: string; alpha: number }[] = [];
  let cursor = 0;
  for (let i = 0; i < cues.length; i++) {
    const c = cues[i]!;
    const next = cues[i + 1];
    const startPos = Math.max(cursor, Math.min(text.length, c.position));
    const endPos = c.endPosition > startPos ? Math.min(text.length, c.endPosition) : next ? Math.min(text.length, next.position) : text.length;
    if (startPos > cursor) {
      spans.push({ key: spans.length, chunk: text.slice(cursor, startPos), alpha: 1 });
    }
    const sMs = c.start ? pbDurationMs(c.start) : lineStartMs;
    const eMs = c.end ? pbDurationMs(c.end) : next?.start ? pbDurationMs(next.start) : sMs + 300;
    const frac = Math.max(0, Math.min(1, (positionMs - sMs) / Math.max(50, eMs - sMs)));
    spans.push({ key: spans.length, chunk: text.slice(startPos, endPos), alpha: 0.38 + 0.62 * frac });
    cursor = endPos;
  }
  if (cursor < text.length) {
    spans.push({ key: spans.length, chunk: text.slice(cursor), alpha: 0.38 });
  }
  return (
    <>
      {spans.map((sp) => (
        <span key={sp.key} style={{ color: `rgba(255,255,255,${sp.alpha.toFixed(3)})` }}>
          {sp.chunk}
        </span>
      ))}
    </>
  );
}

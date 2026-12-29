// Content-scoped Liquid Glass bottom Player Bar & compact Pill, modeled after
// MyGo Music (ui_player.go): flush to the content area (never overlapping the
// left sidebar), crisp Apple-style transport icons, comet scrubber, and clean
// Lyrics / Playlist (right drawer) / Volume controls.
import { formatTrackTime } from "@mavio/client-ts";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { Link, useLocation } from "@tanstack/react-router";
import { useLayoutEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs, useWidthClass } from "../prefs.ts";
import { isTabPlace } from "../shell/places.ts";
import { sidebarWidth } from "../shell/sidebar.tsx";
import { CometScrubber, VolumePopoverButton } from "./comet-scrubber.tsx";
import { isCoverLoaded, markCoverLoaded } from "./cover-cache.ts";
import { isOnlineTrackId, useMusicBuffering, useMusicClock, useMusicPlayer } from "./music-context.tsx";
import {
  MusicHeartIcon,
  MusicLyricsIcon,
  MusicNextIcon,
  MusicPauseIcon,
  MusicPlayIcon,
  MusicPrevIcon,
  MusicQueueIcon,
  MusicRepeatIcon,
  MusicShuffleIcon,
} from "./music-icons.tsx";

/** Zero-blank mini cover: paints cached covers synchronously on Frame 1 and crossfades smoothly without flashing blank. */
function MiniCover({ src, alt, className }: { src?: string; alt: string; className: string }) {
  const imgRef = useRef<HTMLImageElement>(null);
  const [prevSrc, setPrevSrc] = useState<string | undefined>(undefined);
  const [loaded, setLoaded] = useState(() => isCoverLoaded(src));
  const lastLoadedRef = useRef<string | undefined>(isCoverLoaded(src) ? src : undefined);

  useLayoutEffect(() => {
    if (!src) {
      setLoaded(false);
      setPrevSrc(undefined);
      return;
    }
    if (isCoverLoaded(src)) {
      lastLoadedRef.current = src;
      setPrevSrc(undefined);
      setLoaded(true);
      return;
    }
    const el = imgRef.current;
    if (el && el.complete && el.naturalWidth > 0) {
      markCoverLoaded(src);
      lastLoadedRef.current = src;
      setPrevSrc(undefined);
      setLoaded(true);
      return;
    }
    setPrevSrc(lastLoadedRef.current !== src ? lastLoadedRef.current : undefined);
    setLoaded(false);
  }, [src]);

  return (
    <div className={`relative overflow-hidden bg-fill ${className}`}>
      {!src && !prevSrc && (
        <span className="absolute inset-0 flex items-center justify-center text-text-tertiary">
          <Icon name="music" size={18} />
        </span>
      )}
      {prevSrc && !loaded && (
        <img src={prevSrc} alt="" loading="eager" decoding="sync" className="absolute inset-0 size-full object-cover" />
      )}
      {src && (
        <img
          ref={imgRef}
          src={src}
          alt={alt}
          loading="eager"
          decoding={loaded ? "sync" : "async"}
          onLoad={() => {
            markCoverLoaded(src);
            lastLoadedRef.current = src;
            setLoaded(true);
            setPrevSrc(undefined);
          }}
          className={`absolute inset-0 size-full object-cover transition-opacity duration-200 ${loaded ? "opacity-100" : "opacity-0"}`}
        />
      )}
    </div>
  );
}

/** Isolated 10Hz scrubber + timestamp row so progress ticks never re-render the glass bar shell. */
function MiniPlayerProgress({
  trackKey,
  playing,
  resolving,
  onSeek,
  engine,
  smokeColor,
}: {
  trackKey: string;
  playing: boolean;
  resolving: boolean;
  onSeek: (ms: number) => void;
  engine: ReturnType<typeof useMusicPlayer>["engine"];
  smokeColor: string;
}) {
  const { positionMs, durationMs, bufferedRatio, buffering } = useMusicClock();
  const [scrubPreviewMs, setScrubPreviewMs] = useState<number | null>(null);
  const shownPosMs = scrubPreviewMs ?? positionMs;

  return (
    <div className="-mt-0.5 flex items-center gap-2.5">
      <span className="w-8 shrink-0 text-right text-[10.5px] text-text-tertiary tabular-nums">
        {formatTrackTime(shownPosMs)}
      </span>
      <div className="min-w-0 flex-1">
        <CometScrubber
          trackKey={trackKey}
          positionMs={positionMs}
          durationMs={durationMs}
          bufferedRatio={bufferedRatio}
          playing={playing}
          loading={resolving || buffering}
          onSeek={onSeek}
          onScrubPreview={setScrubPreviewMs}
          showHoverBubble={false}
          engine={engine}
          trackColor="color-mix(in srgb, var(--color-on-background) 13%, transparent)"
          bufferColor="color-mix(in srgb, var(--color-on-background) 24%, transparent)"
          fillColor="color-mix(in srgb, var(--color-on-background) 78%, transparent)"
          smokeColor={smokeColor}
          height={14}
        />
      </div>
      <span className="w-8 shrink-0 text-[10.5px] text-text-tertiary tabular-nums">
        {formatTrackTime(durationMs)}
      </span>
    </div>
  );
}

export function MiniPlayer() {
  const {
    server,
    current,
    onlineMeta,
    activeStation,
    resolving,
    playing,
    shuffle,
    repeat,
    volume,
    muted,
    viewMode,
    drawerTab,
    error,
    engine,
    platformOf,
    coverUrlFor,
    togglePlay,
    toggleOnlineLike,
    next,
    prev,
    seek,
    toggleShuffle,
    cycleRepeat,
    setVolume,
    toggleMute,
    setViewMode,
    setDrawerTab,
    openNowPlaying,
  } = useMusicPlayer();
  const buffering = useMusicBuffering();
  const prefs = usePrefs();
  const width = useWidthClass();
  const { pathname } = useLocation();
  const isBuffering = resolving || buffering;

  if (!current || !server) return null;

  const isOnline = isOnlineTrackId(current.id);
  const meta = isOnline ? onlineMeta[current.id] : undefined;
  const liked = meta?.liked ?? meta?.track.liked ?? false;
  const canLike = isOnline && !!platformOf(meta?.track.pluginId)?.supportsLikeTrack;
  const coverUrl = coverUrlFor(current, 160);
  const artistText = (current.artists.length ? current.artists : current.albumArtists).join(", ");
  // Matching mygo-music ui_player.go line 592: bottom bar comet smoke uses the app accent color.
  const accent = "var(--mavio-color-accent)";
  const queueOpen = drawerTab === "queue";

  // Confine the player bar strictly to the content column beside the sidebar.
  const compact = width === "compact";
  const hasPhoneTabs = compact && !prefs.tv && isTabPlace(pathname);
  const contentLeft =
    prefs.tv || compact
      ? "0px"
      : pathname.startsWith("/settings")
        ? sidebarWidth
        : width === "medium" || !prefs.sidebar
          ? "var(--mavio-layout-rail)"
          : sidebarWidth;

  if (viewMode === "pill") {
    return (
      <div
        data-music-bar
        className="music-liquid-glass fixed right-4 bottom-4 z-40 flex items-center gap-2.5 rounded-full py-1.5 pr-3 pl-1.5"
      >
        <button
          type="button"
          onClick={() => setViewMode("bar")}
          aria-label={t("music.title")}
          className="relative z-10 flex items-center gap-2.5 text-left"
        >
          <MiniCover src={coverUrl} alt={current.name} className="size-9 shrink-0 rounded-full" />
          <div className="max-w-36 min-w-0">
            <div className="truncate type-footnote font-semibold">{current.name}</div>
            {artistText && <div className="truncate text-[11px] text-text-secondary">{artistText}</div>}
          </div>
        </button>
        <button
          type="button"
          onClick={togglePlay}
          aria-label={playing ? t("player.pause") : t("player.play")}
          className="relative z-10 flex size-8 items-center justify-center rounded-full bg-accent text-on-accent transition-transform hover:opacity-90 active:scale-95"
        >
          {playing ? <MusicPauseIcon size={15} /> : <MusicPlayIcon size={15} />}
        </button>
        <button
          type="button"
          onClick={() => openNowPlaying()}
          aria-label={t("music.openFullPlayer")}
          className="relative z-10 flex size-8 items-center justify-center rounded-full transition-colors hover:bg-[var(--music-glass-pill)]"
        >
          <Icon name="fullScreen" size={16} />
        </button>
      </div>
    );
  }

  return (
    <div
      role="region"
      aria-label={t("music.title")}
      data-music-bar
      style={{
        left: contentLeft,
        bottom: hasPhoneTabs ? "calc(72px + max(12px, env(safe-area-inset-bottom)))" : "0px",
      }}
      className="fixed right-0 z-40 h-[76px] pb-[env(safe-area-inset-bottom)]"
    >
      {/* Dedicated static GPU-promoted glass backdrop plate: isolated from the
          overflowing CometScrubber canvas and 10Hz progress ticks so Chromium's
          compositor never invalidates or drops the backdrop-filter pass while scrolling. */}
      <div aria-hidden className="music-liquid-glass-bar pointer-events-none absolute inset-0" />
      <div className="relative z-10 flex h-full w-full items-center gap-4 px-5 sm:gap-5">
          {/* Left: Cover with subtle hover chevron + title/artist + sleek heart */}
          <div className="flex min-w-[150px] flex-1 basis-0 items-center gap-1.5 overflow-hidden">
            <div
              role="button"
              tabIndex={0}
              onClick={() => openNowPlaying()}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  openNowPlaying();
                }
              }}
              aria-label={t("music.openFullPlayer")}
              className="group flex min-w-0 shrink cursor-pointer items-center gap-3 rounded-lg py-1 pr-1.5 text-left"
            >
              <div className="relative size-[46px] shrink-0 overflow-hidden rounded-[8px] bg-fill shadow-[0_2px_10px_rgba(0,0,0,0.2)] transition-transform duration-200 group-hover:scale-[1.03]">
                <MiniCover src={coverUrl} alt={current.name} className="size-[46px] rounded-[8px]" />
                <span className="absolute inset-0 flex items-center justify-center bg-black/35 text-white opacity-0 transition-opacity duration-150 group-hover:opacity-100">
                  <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.2" className="size-4">
                    <path d="M5 12.5 10 7.5l5 5" strokeLinecap="round" strokeLinejoin="round" />
                  </svg>
                </span>
              </div>

              <div className="min-w-0 shrink">
                <div className="flex items-center gap-1.5">
                  <span className="truncate text-[13.5px] leading-snug font-semibold text-on-background group-hover:underline">
                    {current.name}
                  </span>
                  {activeStation && (
                    <span className="hidden shrink-0 rounded-full bg-accent/14 px-2 py-0.5 text-[10px] font-bold text-accent-text xl:inline">
                      FM
                    </span>
                  )}
                </div>
                <div className="mt-0.5 truncate text-[12px] leading-snug">
                  {isBuffering ? (
                    <span className="text-text-secondary">{t("music.buffering")}</span>
                  ) : error ? (
                    <span className="text-accent-text">{error}</span>
                  ) : isOnline && meta?.track.artistId ? (
                    <Link
                      to="/music/artist/$pluginId/$artistId"
                      params={{ pluginId: meta.track.pluginId, artistId: meta.track.artistId }}
                      onClick={(e) => e.stopPropagation()}
                      className="text-text-secondary transition-colors hover:text-on-background hover:underline"
                    >
                      {artistText || current.albumName || t("music.title")}
                    </Link>
                  ) : (
                    <span className="text-text-secondary">{artistText || current.albumName || t("music.title")}</span>
                  )}
                </div>
              </div>
            </div>

            {canLike && (
              <button
                type="button"
                onClick={() => void toggleOnlineLike(current)}
                aria-label={liked ? t("music.unlike") : t("music.like")}
                className={`flex size-8 shrink-0 items-center justify-center rounded-full transition-colors active:scale-95 ${
                  liked ? "text-danger" : "text-text-tertiary hover:text-on-background"
                }`}
              >
                <MusicHeartIcon size={16} filled={liked} />
              </button>
            )}
          </div>

          {/* Center: Crisp Apple/MyGo Music 5-button Transport over Comet Scrubber */}
          <div className="flex w-[440px] max-w-[46vw] min-w-[240px] shrink flex-col items-stretch">
            <div className="flex items-center justify-center gap-3.5">
              <button
                type="button"
                onClick={toggleShuffle}
                aria-label={t("music.shuffleAll")}
                className={`flex size-7 items-center justify-center rounded-full transition-colors active:scale-95 ${
                  shuffle ? "text-accent-text" : "text-text-tertiary hover:text-on-background"
                }`}
              >
                <MusicShuffleIcon size={14} />
              </button>
              <button
                type="button"
                onClick={prev}
                aria-label={t("player.previous")}
                className="flex size-8 items-center justify-center rounded-full text-on-background/85 transition-all hover:text-on-background active:scale-90"
              >
                <MusicPrevIcon size={18} />
              </button>
              <button
                type="button"
                onClick={togglePlay}
                aria-label={playing ? t("player.pause") : t("player.play")}
                className="flex size-9 items-center justify-center rounded-full text-on-background transition-transform hover:scale-108 active:scale-92"
              >
                {playing ? <MusicPauseIcon size={22} /> : <MusicPlayIcon size={23} />}
              </button>
              <button
                type="button"
                onClick={next}
                aria-label={t("player.next")}
                className="flex size-8 items-center justify-center rounded-full text-on-background/85 transition-all hover:text-on-background active:scale-90"
              >
                <MusicNextIcon size={18} />
              </button>
              <button
                type="button"
                onClick={cycleRepeat}
                aria-label="Repeat"
                className={`flex size-7 items-center justify-center rounded-full transition-colors active:scale-95 ${
                  repeat !== RepeatMode.OFF ? "text-accent-text" : "text-text-tertiary hover:text-on-background"
                }`}
              >
                <MusicRepeatIcon size={14} one={repeat === RepeatMode.ONE} />
              </button>
            </div>

            <MiniPlayerProgress
              trackKey={current.id}
              playing={playing}
              resolving={resolving}
              onSeek={seek}
              engine={engine}
              smokeColor={accent}
            />
          </div>

          {/* Right: Clean 3-button cluster matching MyGo Music — Lyrics, Playlist drawer, Volume */}
          <div className="flex min-w-[116px] flex-1 basis-0 items-center justify-end gap-1.5">
            <button
              type="button"
              onClick={() => openNowPlaying("lyrics")}
              aria-label={t("music.lyrics")}
              title={t("music.lyrics")}
              className="flex size-8 items-center justify-center rounded-full text-text-secondary transition-colors hover:bg-[var(--music-glass-pill)] hover:text-on-background active:scale-95"
            >
              <MusicLyricsIcon size={17} />
            </button>
            <button
              type="button"
              onClick={() => setDrawerTab(queueOpen ? "none" : "queue")}
              aria-label={t("music.queue")}
              aria-expanded={queueOpen}
              aria-controls="music-queue-drawer"
              title={t("music.queue")}
              className={`flex size-8 items-center justify-center rounded-full transition-colors active:scale-95 ${
                queueOpen
                  ? "bg-[var(--music-glass-pill)] text-accent-text"
                  : "text-text-secondary hover:bg-[var(--music-glass-pill)] hover:text-on-background"
              }`}
            >
              <MusicQueueIcon size={17} />
            </button>

            <VolumePopoverButton
              volume={volume}
              muted={muted}
              onVolumeChange={setVolume}
              onToggleMute={toggleMute}
              className="hover:bg-[var(--music-glass-pill)]"
            />
          </div>
        </div>
      </div>
  );
}

// Floating Liquid Glass bottom Player Bar & compact Pill, modeled after
// mygo-music/internal/app/ui_player.go and confined strictly to the content
// area beside the sidebar (never overlapping the left navigation rail).
import { formatTrackTime } from "@mavio/client-ts";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { Link, useLocation } from "@tanstack/react-router";
import { useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs, useWidthClass } from "../prefs.ts";
import { isTabPlace } from "../shell/places.ts";
import { sidebarWidth } from "../shell/sidebar.tsx";
import { Artwork } from "../ui.tsx";
import { CometScrubber, VolumePopoverButton } from "./comet-scrubber.tsx";
import { isOnlineTrackId, useMusicClock, useMusicPlayer } from "./music-context.tsx";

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
    clearQueue,
  } = useMusicPlayer();
  const { positionMs, durationMs, bufferedRatio, buffering } = useMusicClock();
  const [scrubPreviewMs, setScrubPreviewMs] = useState<number | null>(null);
  const prefs = usePrefs();
  const width = useWidthClass();
  const { pathname } = useLocation();
  const isBuffering = resolving || buffering;
  const shownPosMs = scrubPreviewMs ?? positionMs;

  if (!current || !server) return null;

  const isOnline = isOnlineTrackId(current.id);
  const meta = isOnline ? onlineMeta[current.id] : undefined;
  const liked = meta?.liked ?? meta?.track.liked ?? false;
  const canLike = isOnline && !!platformOf(meta?.track.pluginId)?.supportsLikeTrack;
  const coverUrl = coverUrlFor(current, 160);
  const artistText = (current.artists.length ? current.artists : current.albumArtists).join(", ");
  const accent = current.palette?.accent || "#f0412f";
  const queueOpen = drawerTab === "queue";

  // Confine the player bar to the content column so it never extends under or over the sidebar.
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
        className="music-liquid-glass fixed right-4 bottom-4 z-30 flex items-center gap-2.5 rounded-full py-1.5 pr-3 pl-1.5"
      >
        <button
          type="button"
          onClick={() => setViewMode("bar")}
          aria-label={t("music.title")}
          className="relative z-10 flex items-center gap-2.5 text-left"
        >
          <Artwork src={coverUrl} alt={current.name} icon="music" className="size-9 shrink-0 rounded-full" />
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
          <Icon name={playing ? "pause" : "play"} fill size={15} />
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
      style={{
        left: contentLeft,
        bottom: hasPhoneTabs
          ? "calc(76px + max(12px, env(safe-area-inset-bottom)))"
          : "max(14px, env(safe-area-inset-bottom))",
      }}
      className="pointer-events-none fixed right-0 z-30 px-3.5 sm:px-4"
    >
      <div
        role="region"
        aria-label={t("music.title")}
        data-music-bar
        className="music-liquid-glass pointer-events-auto relative mx-auto flex h-[74px] w-full items-center gap-3.5 rounded-[22px] px-4 sm:gap-5 sm:px-5"
      >
        {/* Subtle chromatic cover refraction inside the Liquid Glass capsule */}
        <div
          aria-hidden
          className="pointer-events-none absolute inset-0 overflow-hidden rounded-[inherit]"
          style={{
            background: `radial-gradient(420px 150px at 8% 52%, color-mix(in srgb, ${accent} 14%, transparent), transparent 72%)`,
          }}
        />

        {/* Left: Cover with hover upward chevron + title/artist + like heart */}
        <div className="relative z-10 flex min-w-[140px] flex-1 basis-0 items-center gap-2 overflow-hidden">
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
            className="group flex min-w-0 shrink cursor-pointer items-center gap-3 rounded-xl py-1 pr-2 text-left"
          >
            <div className="relative size-12 shrink-0 overflow-hidden rounded-[10px] bg-fill shadow-[0_3px_10px_rgba(0,0,0,0.28)] ring-1 ring-white/10 transition-transform duration-200 group-hover:scale-[1.03]">
              <Artwork src={coverUrl} alt={current.name} icon="music" className="size-12 rounded-[10px]" />
              <span className="absolute inset-0 flex items-center justify-center bg-black/38 text-white opacity-0 transition-opacity duration-150 group-hover:opacity-100">
                <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.2" className="size-4.5">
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
              className={`ml-0.5 flex size-8 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-[var(--music-glass-pill)] active:scale-95 ${
                liked ? "text-danger" : "text-text-secondary hover:text-on-background"
              }`}
            >
              <Icon name="favorite" fill={liked} size={16} />
            </button>
          )}
        </div>

        {/* Center: Clean 5-button Transport perched closely over the Comet Scrubber */}
        <div className="relative z-10 flex w-[430px] max-w-[46vw] min-w-[230px] shrink flex-col items-stretch">
          <div className="flex items-center justify-center gap-2">
            <button
              type="button"
              onClick={toggleShuffle}
              aria-label={t("music.shuffleAll")}
              className={`flex size-8 items-center justify-center rounded-full transition-colors hover:bg-[var(--music-glass-pill)] active:scale-95 ${
                shuffle ? "text-accent-text" : "text-text-secondary hover:text-on-background"
              }`}
            >
              <Icon name="shuffle" size={14} />
            </button>
            <button
              type="button"
              onClick={prev}
              aria-label={t("player.previous")}
              className="flex size-8 items-center justify-center rounded-full text-on-background transition-colors hover:bg-[var(--music-glass-pill)] active:scale-95"
            >
              <Icon name="previous" fill size={17} />
            </button>
            <button
              type="button"
              onClick={togglePlay}
              aria-label={playing ? t("player.pause") : t("player.play")}
              className="flex size-9 items-center justify-center rounded-full text-on-background transition-transform hover:scale-105 hover:bg-[var(--music-glass-pill)] active:scale-95"
            >
              <Icon name={playing ? "pause" : "play"} fill size={23} />
            </button>
            <button
              type="button"
              onClick={next}
              aria-label={t("player.next")}
              className="flex size-8 items-center justify-center rounded-full text-on-background transition-colors hover:bg-[var(--music-glass-pill)] active:scale-95"
            >
              <Icon name="next" fill size={17} />
            </button>
            <button
              type="button"
              onClick={cycleRepeat}
              aria-label="Repeat"
              className={`relative flex size-8 items-center justify-center rounded-full transition-colors hover:bg-[var(--music-glass-pill)] active:scale-95 ${
                repeat !== RepeatMode.OFF ? "text-accent-text" : "text-text-secondary hover:text-on-background"
              }`}
            >
              <Icon name="loop" size={14} />
              {repeat === RepeatMode.ONE && (
                <span className="absolute right-1 bottom-1 text-[9px] leading-none font-bold">1</span>
              )}
            </button>
          </div>

          <div className="-mt-0.5 flex items-center gap-2.5">
            <span className="w-9 shrink-0 text-right text-[10.5px] text-text-tertiary tabular-nums">
              {formatTrackTime(shownPosMs)}
            </span>
            <div className="min-w-0 flex-1">
              <CometScrubber
                positionMs={positionMs}
                durationMs={durationMs}
                bufferedRatio={bufferedRatio}
                playing={playing}
                loading={isBuffering}
                onSeek={seek}
                onScrubPreview={setScrubPreviewMs}
                showHoverBubble={false}
                engine={engine}
                trackColor="color-mix(in srgb, var(--color-on-background) 14%, transparent)"
                bufferColor="color-mix(in srgb, var(--color-on-background) 26%, transparent)"
                fillColor="color-mix(in srgb, var(--color-on-background) 82%, transparent)"
                smokeColor={accent}
                height={14}
              />
            </div>
            <span className="w-9 shrink-0 text-[10.5px] text-text-tertiary tabular-nums">
              {formatTrackTime(durationMs)}
            </span>
          </div>
        </div>

        {/* Right: Lyrics (full-screen), Queue (floating right panel), Volume Popover & Dismiss */}
        <div className="relative z-10 flex min-w-[120px] flex-1 basis-0 items-center justify-end gap-1">
          <button
            type="button"
            onClick={() => openNowPlaying("lyrics")}
            aria-label={t("music.lyrics")}
            title={t("music.lyrics")}
            className="flex size-8 items-center justify-center rounded-full text-text-secondary transition-colors hover:bg-[var(--music-glass-pill)] hover:text-on-background active:scale-95"
          >
            <Icon name="subtitles" size={16} />
          </button>
          <button
            type="button"
            onClick={() => setDrawerTab(queueOpen ? "none" : "queue")}
            aria-label={t("music.queue")}
            aria-expanded={queueOpen}
            aria-controls="music-queue-drawer"
            title={t("music.queue")}
            className={`flex size-8 items-center justify-center rounded-full transition-all active:scale-95 ${
              queueOpen
                ? "bg-[var(--music-glass-pill)] text-accent-text shadow-[inset_0_0_0_1px_var(--music-glass-edge)]"
                : "text-text-secondary hover:bg-[var(--music-glass-pill)] hover:text-on-background"
            }`}
          >
            <Icon name="playlists" size={16} />
          </button>

          <VolumePopoverButton
            volume={volume}
            muted={muted}
            onVolumeChange={setVolume}
            onToggleMute={toggleMute}
            className="hover:bg-[var(--music-glass-pill)]"
          />

          <button
            type="button"
            onClick={clearQueue}
            aria-label={t("action.close")}
            title={t("action.close")}
            className="hidden size-8 items-center justify-center rounded-full text-text-tertiary transition-colors hover:bg-[var(--music-glass-pill)] hover:text-on-background active:scale-95 md:flex"
          >
            <Icon name="close" size={14} />
          </button>
        </div>
      </div>
    </div>
  );
}

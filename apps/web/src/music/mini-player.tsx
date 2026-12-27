// Bottom Player Bar & compact Pill, modeled after mygo-music/internal/app/ui_player.go:
// Full-width frosted scroll-edge dock, left cover with hover upward chevron + title/artist + heart,
// centered transport above the bass-reactive Comet Scrubber with time readouts,
// and right-side Lyrics / Queue / EQ buttons + native vertical Volume Popover (with wheel scroll).
import { formatTrackTime } from "@mavio/client-ts";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { Link } from "@tanstack/react-router";
import { useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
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

  if (viewMode === "pill") {
    return (
      <div className="fixed right-4 bottom-4 z-40 flex items-center gap-2.5 rounded-full border border-border/80 bg-surface-overlay/92 py-1.5 pr-3 pl-1.5 shadow-level3 backdrop-blur-2xl">
        <button
          type="button"
          onClick={() => setViewMode("bar")}
          aria-label={t("music.title")}
          className="flex items-center gap-2.5 text-left"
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
          className="flex size-8 items-center justify-center rounded-full bg-accent text-on-accent hover:opacity-90"
        >
          <Icon name={playing ? "pause" : "play"} fill size={15} />
        </button>
        <button
          type="button"
          onClick={() => openNowPlaying()}
          aria-label={t("music.openFullPlayer")}
          className="flex size-8 items-center justify-center rounded-full hover:bg-fill"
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
      className="fixed inset-x-0 bottom-0 z-40 h-[82px] border-t border-border/70 bg-surface-overlay/88 backdrop-blur-2xl supports-[backdrop-filter]:bg-surface-overlay/78"
    >
      <div className="mx-auto flex h-full max-w-[1680px] items-center gap-5 px-5">
        {/* Left: Whole song block opens Now Playing and reveals cover chevron on hover (mygo-music ui_player.go) */}
        <div className="flex min-w-[150px] flex-1 basis-0 items-center gap-2 overflow-hidden">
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
            className="group flex min-w-0 shrink cursor-pointer items-center gap-3 rounded-xl py-1 pr-2 text-left outline-none"
          >
            <div className="relative size-12 shrink-0 overflow-hidden rounded-[8px] bg-fill shadow-[0_2px_8px_rgba(0,0,0,0.22)] transition-transform duration-200 group-hover:scale-[1.03]">
              <Artwork src={coverUrl} alt={current.name} icon="music" className="size-12 rounded-[8px]" />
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
              className={`ml-0.5 flex size-8 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-fill ${
                liked ? "text-danger" : "text-text-secondary hover:text-on-background"
              }`}
            >
              <Icon name="favorite" fill={liked} size={16} />
            </button>
          )}
        </div>

        {/* Center: Clean 5-button Transport perched closely over the Comet Scrubber */}
        <div className="flex w-[440px] max-w-[46vw] min-w-[260px] shrink flex-col items-stretch">
          <div className="flex items-center justify-center gap-2.5">
            <button
              type="button"
              onClick={toggleShuffle}
              aria-label={t("music.shuffleAll")}
              className={`flex size-8 items-center justify-center rounded-full transition-colors hover:bg-fill ${
                shuffle ? "text-accent-text" : "text-text-secondary hover:text-on-background"
              }`}
            >
              <Icon name="shuffle" size={14} />
            </button>
            <button
              type="button"
              onClick={prev}
              aria-label="Previous"
              className="flex size-8 items-center justify-center rounded-full text-on-background transition-colors hover:bg-fill"
            >
              <Icon name="previous" fill size={17} />
            </button>
            <button
              type="button"
              onClick={togglePlay}
              aria-label={playing ? t("player.pause") : t("player.play")}
              className="flex size-9 items-center justify-center rounded-full text-on-background transition-transform hover:scale-105 hover:bg-fill active:scale-95"
            >
              <Icon name={playing ? "pause" : "play"} fill size={23} />
            </button>
            <button
              type="button"
              onClick={next}
              aria-label="Next"
              className="flex size-8 items-center justify-center rounded-full text-on-background transition-colors hover:bg-fill"
            >
              <Icon name="next" fill size={17} />
            </button>
            <button
              type="button"
              onClick={cycleRepeat}
              aria-label="Repeat"
              className={`relative flex size-8 items-center justify-center rounded-full transition-colors hover:bg-fill ${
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
                trackColor="var(--color-fill)"
                bufferColor="color-mix(in srgb, var(--color-on-background) 26%, transparent)"
                fillColor="color-mix(in srgb, var(--color-on-background) 78%, transparent)"
                smokeColor={accent}
                height={14}
              />
            </div>
            <span className="w-9 shrink-0 text-[10.5px] text-text-tertiary tabular-nums">
              {formatTrackTime(durationMs)}
            </span>
          </div>
        </div>

        {/* Right: Lyrics, Queue, EQ, Native Volume Popover & Dismiss */}
        <div className="flex min-w-[130px] flex-1 basis-0 items-center justify-end gap-1">
          <button
            type="button"
            onClick={() => openNowPlaying("lyrics")}
            aria-label={t("music.lyrics")}
            title={t("music.lyrics")}
            className="flex size-8 items-center justify-center rounded-full text-text-secondary transition-colors hover:bg-fill hover:text-on-background"
          >
            <Icon name="subtitles" size={16} />
          </button>
          <button
            type="button"
            onClick={() => openNowPlaying("queue")}
            aria-label={t("music.queue")}
            title={t("music.queue")}
            className="flex size-8 items-center justify-center rounded-full text-text-secondary transition-colors hover:bg-fill hover:text-on-background"
          >
            <Icon name="playlists" size={16} />
          </button>
          <button
            type="button"
            onClick={() => setDrawerTab(drawerTab === "eq" ? "none" : "eq")}
            aria-label={t("music.equalizer")}
            title={t("music.equalizer")}
            className={`hidden size-8 items-center justify-center rounded-full transition-colors hover:bg-fill sm:flex ${
              drawerTab === "eq" ? "bg-fill-selected text-accent-text" : "text-text-secondary hover:text-on-background"
            }`}
          >
            <Icon name="audio" size={16} />
          </button>

          <VolumePopoverButton
            volume={volume}
            muted={muted}
            onVolumeChange={setVolume}
            onToggleMute={toggleMute}
          />

          <button
            type="button"
            onClick={clearQueue}
            aria-label={t("action.close")}
            title={t("action.close")}
            className="hidden size-8 items-center justify-center rounded-full text-text-tertiary transition-colors hover:bg-fill hover:text-on-background md:flex"
          >
            <Icon name="close" size={14} />
          </button>
        </div>
      </div>
    </div>
  );
}

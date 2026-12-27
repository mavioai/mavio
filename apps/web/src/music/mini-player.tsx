// Persistent floating translucent Mini Player & compact Pill (docs/music.md §6.1).
// Inspired by mygo-music's floating glass bar while strictly using Mavio's design tokens.
import { formatTrackTime } from "@mavio/client-ts";
import { RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { Link } from "@tanstack/react-router";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { Artwork } from "../ui.tsx";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";

export function MiniPlayer() {
  const {
    server,
    current,
    onlineMeta,
    activeStation,
    resolving,
    playing,
    positionMs,
    durationMs,
    shuffle,
    repeat,
    volume,
    muted,
    viewMode,
    drawerTab,
    error,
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
    clearQueue,
  } = useMusicPlayer();

  if (!current || !server) return null;

  const isOnline = isOnlineTrackId(current.id);
  const meta = isOnline ? onlineMeta[current.id] : undefined;
  const liked = meta?.liked ?? meta?.track.liked ?? false;
  const canLike =
    isOnline && (meta?.track.pluginId === "dev.mavio.music-qq" || meta?.track.pluginId === "dev.mavio.music-netease");
  const coverUrl = coverUrlFor(current, 160);
  const artistText = (current.artists.length ? current.artists : current.albumArtists).join(", ");
  const accent = current.palette?.accent || undefined;
  const darkTint = current.palette?.darkSurface || undefined;
  const pct = durationMs > 0 ? Math.min(100, (positionMs / durationMs) * 100) : 0;
  const qualityBadge = meta?.localItemId
    ? t("music.localLossless")
    : meta?.quality === "lossless" || meta?.quality === "hires"
      ? "FLAC"
      : meta?.sourceName;

  if (viewMode === "pill") {
    return (
      <div
        className="fixed right-4 bottom-4 z-40 flex items-center gap-2.5 rounded-full border border-border/80 bg-surface-overlay/92 py-1.5 pr-3 pl-1.5 shadow-level3 backdrop-blur-2xl"
        style={darkTint ? { backgroundColor: `${darkTint}e8`, color: "#fff" } : undefined}
      >
        <button
          type="button"
          onClick={() => setViewMode("bar")}
          aria-label={t("music.title")}
          className="flex items-center gap-2.5 text-left"
        >
          <Artwork src={coverUrl} alt={current.name} icon="music" className="size-9 shrink-0 rounded-full" />
          <div className="max-w-36 min-w-0">
            <div className="truncate type-footnote font-semibold">{current.name}</div>
            {artistText && <div className="truncate text-[11px] opacity-75">{artistText}</div>}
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
          onClick={() => setViewMode("full")}
          aria-label={t("music.openFullPlayer")}
          className="flex size-8 items-center justify-center rounded-full hover:bg-fill"
        >
          <Icon name="fullScreen" size={16} />
        </button>
      </div>
    );
  }

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-0 z-40 px-3 pb-3 sm:px-4">
      <div
        className="pointer-events-auto mx-auto max-w-screen-2xl overflow-hidden rounded-2xl border border-border/80 bg-surface-overlay/92 shadow-level3 backdrop-blur-2xl"
        style={
          darkTint
            ? {
                background: `linear-gradient(90deg, ${darkTint}e6 0%, var(--color-surface-overlay) 48%)`,
              }
            : undefined
        }
      >
        {/* Interactive scrubber along top edge */}
        <div
          role="slider"
          tabIndex={0}
          aria-label="Seek"
          aria-valuemin={0}
          aria-valuemax={Math.round(durationMs)}
          aria-valuenow={Math.round(positionMs)}
          onClick={(e) => {
            const rect = e.currentTarget.getBoundingClientRect();
            const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
            seek(ratio * durationMs);
          }}
          onKeyDown={(e) => {
            if (e.key === "ArrowRight") seek(Math.min(durationMs, positionMs + 5000));
            else if (e.key === "ArrowLeft") seek(Math.max(0, positionMs - 5000));
          }}
          className="group relative h-1.5 w-full cursor-pointer bg-fill/80 transition-all hover:h-2"
        >
          <div
            className="relative h-full transition-[width] duration-150"
            style={{ width: `${pct}%`, backgroundColor: accent ?? "var(--color-accent)" }}
          >
            <span
              className="absolute top-1/2 right-0 size-2.5 translate-x-1/2 -translate-y-1/2 rounded-full opacity-0 shadow-level1 transition-opacity group-hover:opacity-100"
              style={{ backgroundColor: accent ?? "var(--color-accent)" }}
            />
          </div>
        </div>

        <div className="flex h-[68px] items-center gap-3 px-3.5 sm:px-4">
          {/* Left: Track artwork, clickable meta, quality badge, heart */}
          <div className="flex min-w-0 flex-1 items-center gap-3">
            <button
              type="button"
              onClick={() => setViewMode("full")}
              aria-label={t("music.openFullPlayer")}
              className="group relative shrink-0 overflow-hidden rounded-xl shadow-level1"
            >
              <Artwork src={coverUrl} alt={current.name} icon="music" className="size-12 rounded-xl" />
              <span className="absolute inset-0 flex items-center justify-center bg-black/45 text-white opacity-0 transition-opacity group-hover:opacity-100">
                <Icon name="fullScreen" size={16} />
              </span>
            </button>
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5">
                {isOnline ? (
                  <button
                    type="button"
                    onClick={() => setViewMode("full")}
                    className="truncate text-left type-callout font-semibold hover:underline"
                  >
                    {current.name}
                  </button>
                ) : (
                  <Link
                    to="/s/$serverId/item/$itemId"
                    params={{ serverId: server.id, itemId: current.id }}
                    className="truncate type-callout font-semibold hover:underline"
                  >
                    {current.name}
                  </Link>
                )}
                {canLike && (
                  <button
                    type="button"
                    onClick={() => void toggleOnlineLike(current)}
                    aria-label={liked ? t("music.unlike") : t("music.like")}
                    className={`flex size-6 shrink-0 items-center justify-center rounded-full transition hover:bg-fill ${
                      liked ? "text-danger" : "text-text-tertiary hover:text-on-background"
                    }`}
                  >
                    <Icon name="favorite" fill={liked} size={14} />
                  </button>
                )}
              </div>
              <div className="flex items-center gap-1.5 truncate type-footnote text-text-secondary">
                {isOnline && meta?.track.artistId ? (
                  <Link
                    to="/music/artist/$pluginId/$artistId"
                    params={{ pluginId: meta.track.pluginId, artistId: meta.track.artistId }}
                    className="truncate hover:text-on-background hover:underline"
                  >
                    {artistText || current.albumName || t("music.title")}
                  </Link>
                ) : (
                  <span className="truncate">{artistText || current.albumName || t("music.title")}</span>
                )}
                {qualityBadge && (
                  <span className="shrink-0 rounded-md bg-fill px-1.5 py-0.5 text-[10px] font-semibold text-text-secondary">
                    {qualityBadge}
                  </span>
                )}
                {activeStation && (
                  <span className="hidden shrink-0 rounded-md bg-accent/15 px-1.5 py-0.5 text-[10px] font-semibold text-accent-text sm:inline">
                    FM · {activeStation.name}
                  </span>
                )}
                {resolving && <span className="shrink-0 text-[11px] text-accent-text">{t("music.resolvingStream")}</span>}
              </div>
              {error && <div className="truncate text-[11px] text-danger">{error}</div>}
            </div>
          </div>

          {/* Center: Transport controls */}
          <div className="flex flex-col items-center gap-0.5">
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={toggleShuffle}
                aria-label={t("music.shuffleAll")}
                className={`flex size-8 items-center justify-center rounded-full hover:bg-fill ${shuffle ? "text-accent-text" : "text-text-secondary"}`}
              >
                <Icon name="shuffle" size={16} />
              </button>
              <button
                type="button"
                onClick={prev}
                aria-label="Previous"
                className="flex size-8 items-center justify-center rounded-full hover:bg-fill"
              >
                <Icon name="previous" fill size={18} />
              </button>
              <button
                type="button"
                onClick={togglePlay}
                aria-label={playing ? t("player.pause") : t("player.play")}
                className="flex size-10 items-center justify-center rounded-full bg-accent text-on-accent shadow-level1 transition-transform hover:scale-105"
                style={accent ? { backgroundColor: accent } : undefined}
              >
                <Icon name={playing ? "pause" : "play"} fill size={20} />
              </button>
              <button
                type="button"
                onClick={next}
                aria-label="Next"
                className="flex size-8 items-center justify-center rounded-full hover:bg-fill"
              >
                <Icon name="next" fill size={18} />
              </button>
              <button
                type="button"
                onClick={cycleRepeat}
                aria-label="Repeat"
                className={`relative flex size-8 items-center justify-center rounded-full hover:bg-fill ${repeat !== RepeatMode.OFF ? "text-accent-text" : "text-text-secondary"}`}
              >
                <Icon name="loop" size={16} />
                {repeat === RepeatMode.ONE && (
                  <span className="absolute right-1 bottom-1 text-[9px] font-bold">1</span>
                )}
              </button>
            </div>
            <div className="hidden items-center gap-1.5 text-[11px] text-text-tertiary tabular-nums sm:flex">
              <span>{formatTrackTime(positionMs)}</span>
              <span>/</span>
              <span>{formatTrackTime(durationMs)}</span>
            </div>
          </div>

          {/* Right: Volume, EQ, Lyrics, Queue, Fullscreen, Pill, Close */}
          <div className="flex flex-1 items-center justify-end gap-0.5 sm:gap-1">
            <div className="hidden items-center gap-1.5 md:flex">
              <button
                type="button"
                onClick={toggleMute}
                aria-label="Mute"
                className="flex size-8 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background"
              >
                <Icon name={muted || volume === 0 ? "mute" : "volume"} size={17} />
              </button>
              <input
                type="range"
                min={0}
                max={1}
                step={0.02}
                value={muted ? 0 : volume}
                onChange={(e) => setVolume(Number(e.target.value))}
                aria-label="Volume"
                className="h-1 w-20 cursor-pointer accent-accent"
              />
            </div>

            <button
              type="button"
              onClick={() => setDrawerTab(drawerTab === "eq" ? "none" : "eq")}
              aria-label={t("music.equalizer")}
              title={t("music.equalizer")}
              className={`flex size-8 items-center justify-center rounded-full hover:bg-fill ${drawerTab === "eq" ? "bg-fill-selected text-accent-text" : "text-text-secondary"}`}
            >
              <Icon name="audio" size={17} />
            </button>
            <button
              type="button"
              onClick={() => setDrawerTab(drawerTab === "lyrics" ? "none" : "lyrics")}
              aria-label={t("music.lyrics")}
              title={t("music.lyrics")}
              className={`flex size-8 items-center justify-center rounded-full hover:bg-fill ${drawerTab === "lyrics" ? "bg-fill-selected text-accent-text" : "text-text-secondary"}`}
            >
              <Icon name="subtitles" size={17} />
            </button>
            <button
              type="button"
              onClick={() => setDrawerTab(drawerTab === "queue" ? "none" : "queue")}
              aria-label={t("music.queue")}
              title={t("music.queue")}
              className={`flex size-8 items-center justify-center rounded-full hover:bg-fill ${drawerTab === "queue" ? "bg-fill-selected text-accent-text" : "text-text-secondary"}`}
            >
              <Icon name="playlists" size={17} />
            </button>
            <button
              type="button"
              onClick={() => setViewMode("full")}
              aria-label={t("music.openFullPlayer")}
              title={t("music.openFullPlayer")}
              className="flex size-8 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background"
            >
              <Icon name="fullScreen" size={16} />
            </button>
            <button
              type="button"
              onClick={() => setViewMode("pill")}
              aria-label={t("music.collapsePlayer")}
              title={t("music.collapsePlayer")}
              className="hidden size-8 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background sm:flex"
            >
              <Icon name="expand" size={15} />
            </button>
            <button
              type="button"
              onClick={clearQueue}
              aria-label={t("action.close")}
              title={t("action.close")}
              className="flex size-8 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-danger"
            >
              <Icon name="close" size={15} />
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

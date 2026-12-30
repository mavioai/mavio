// Unified Music Videos screen (/music/videos) and reusable 16:9 MV card/grid
// primitives (docs/music.md §7.2). Combines local LibraryKind.MUSIC_VIDEOS and
// streaming MVs from QQ Music, NetEase Cloud Music, and YouTube Music.
import { formatTrackTime, type ServerEntry, sizedMusicCover, useOnlineMusicVideos } from "@mavio/client-ts";
import type { OnlineMusicVideo } from "@mavio/proto/mavio/music/v1/music_pb";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { useMemo, useState } from "react";

import { discoverLanguage, t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { useMusicPlayer } from "../../music/music-context.tsx";
import { Artwork, Loading, StatusView } from "../../ui.tsx";
import { useActiveMusicServer, useMusicPlatformMap } from "./shared.tsx";

const CONCERT_THRESHOLD_MS = 15 * 60 * 1000;

function mvKindLabel(kind: string, durationMs: bigint): string {
  const k = kind.toLowerCase();
  if (k === "concert" || Number(durationMs) >= CONCERT_THRESHOLD_MS) return t("music.mvConcertBadge");
  if (k === "live") return t("music.mvLiveBadge");
  return t("music.mvBadge");
}

function mvCoverSrc(server: ServerEntry, v: OnlineMusicVideo): string | undefined {
  if (!v.coverUrl) return undefined;
  if (v.coverUrl.startsWith("/")) {
    const base = server.url.replace(/\/$/, "");
    return `${base}${v.coverUrl}`;
  }
  return sizedMusicCover(v.coverUrl, 640);
}

/** Semantic 16:9 Music Video card built with <article> and a native <button>. */
export function MusicVideoCard({
  server,
  video,
  onSelect,
}: {
  server: ServerEntry;
  video: OnlineMusicVideo;
  onSelect: (video: OnlineMusicVideo) => void;
}) {
  const cover = mvCoverSrc(server, video);
  const isLocal = video.pluginId === "local" || !!video.localItemId;
  const kindBadge = mvKindLabel(video.videoKind, video.durationMs);
  const dur = Number(video.durationMs);

  return (
    <article className="group flex flex-col gap-2">
      <button
        type="button"
        onClick={() => onSelect(video)}
        className="relative aspect-video w-full overflow-hidden rounded-xl bg-fill text-left shadow-level1 transition-transform duration-200 hover:-translate-y-0.5 hover:shadow-level2 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
      >
        <Artwork src={cover} alt={video.title} icon="movies" className="aspect-video size-full object-cover" />
        <div className="pointer-events-none absolute inset-0 bg-gradient-to-t from-black/70 via-transparent to-black/15 opacity-75 transition-opacity group-hover:opacity-90" />

        {/* Top-left source + version badges */}
        <div className="pointer-events-none absolute top-2 left-2 flex items-center gap-1.5">
          <span className="rounded-full bg-black/68 px-2 py-0.5 text-[10.5px] font-semibold text-white backdrop-blur-xs">
            {isLocal ? t("music.mvLocal") : video.pluginName || video.pluginId}
          </span>
          {kindBadge !== t("music.mvBadge") && (
            <span className="rounded-full bg-accent/85 px-2 py-0.5 text-[10.5px] font-semibold text-on-accent">
              {kindBadge}
            </span>
          )}
        </div>

        {/* Top-right resolution badge */}
        {video.resolutionLabel && (
          <span className="pointer-events-none absolute top-2 right-2 rounded-md bg-black/70 px-1.5 py-0.5 text-[10.5px] font-semibold text-white backdrop-blur-xs">
            {video.resolutionLabel}
          </span>
        )}

        {/* Bottom-right duration pill */}
        {dur > 0 && (
          <span className="pointer-events-none absolute right-2 bottom-2 rounded-md bg-black/75 px-1.5 py-0.5 text-[11px] font-medium text-white tabular-nums">
            {formatTrackTime(dur)}
          </span>
        )}

        {/* Centered play affordance on hover */}
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 flex items-center justify-center opacity-0 transition-opacity group-hover:opacity-100"
        >
          <span className="flex size-11 items-center justify-center rounded-full bg-white/92 text-black shadow-level2">
            <Icon name="play" fill size={18} />
          </span>
        </span>
      </button>

      <div className="min-w-0 px-0.5">
        <h3 className="truncate type-callout font-semibold text-on-background">
          <button
            type="button"
            onClick={() => onSelect(video)}
            className="max-w-full truncate text-left hover:text-accent-text focus-visible:underline"
          >
            {video.title}
          </button>
        </h3>
        <p className="truncate type-caption text-text-secondary">
          {video.artist || (video.year > 0 ? String(video.year) : "")}
        </p>
      </div>
    </article>
  );
}

/** Responsive 16:9 Music Video grid. */
export function MusicVideoGrid({
  server,
  videos,
  onSelect,
}: {
  server: ServerEntry;
  videos: OnlineMusicVideo[];
  onSelect?: (video: OnlineMusicVideo) => void;
}) {
  const player = useMusicPlayer();
  const navigate = useNavigate();
  const location = useLocation();

  const handleSelect = (v: OnlineMusicVideo) => {
    if (onSelect) {
      onSelect(v);
      return;
    }
    const isConcert = v.videoKind.toLowerCase() === "concert" || Number(v.durationMs) >= CONCERT_THRESHOLD_MS;
    if (isConcert && v.localItemId) {
      // Concerts (>15 min) launch Mavio's full Video Player (HDR/chapters/JASSUB)
      // while carrying the originating /music/* return path across history/reloads.
      const from = `${location.pathname}${location.searchStr ?? ""}`;
      void navigate({
        to: "/s/$serverId/play/$itemId",
        params: { serverId: server.id, itemId: v.localItemId },
        search: { from: from.startsWith("/") ? from : "/music/videos" },
      });
      return;
    }
    player.playMusicVideo(server, v);
  };

  return (
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
      {videos.map((v, idx) => (
        <MusicVideoCard
          key={`${v.pluginId}:${v.mvId || v.localItemId}:${idx}`}
          server={server}
          video={v}
          onSelect={handleSelect}
        />
      ))}
    </div>
  );
}

type SourceFilter = "all" | "local" | "online";
type BrowseBucket = "featured" | "new" | "charts";

export function MusicVideosScreen() {
  const { server, pending } = useActiveMusicServer();
  const platformMap = useMusicPlatformMap(server);
  const [sourceFilter, setSourceFilter] = useState<SourceFilter>("all");
  const [bucket, setBucket] = useState<BrowseBucket>("featured");
  const [pluginFilter, setPluginFilter] = useState<string>("");

  const mvPlatforms = useMemo(
    () => [...platformMap.values()].filter((p) => p.supportsMusicVideo),
    [platformMap],
  );

  const query = useOnlineMusicVideos(
    server,
    {
      pluginId: sourceFilter === "local" ? "local" : pluginFilter,
      browseKind: bucket,
      limit: 48,
      language: discoverLanguage,
    },
    !!server,
  );

  const videos = useMemo(() => {
    const all = query.data?.videos ?? [];
    if (sourceFilter === "local") return all.filter((v) => v.pluginId === "local" || !!v.localItemId);
    if (sourceFilter === "online") return all.filter((v) => v.pluginId !== "local");
    return all;
  }, [query.data?.videos, sourceFilter]);

  if (!server) {
    if (pending) return <Loading />;
    return <StatusView icon="movies" title={t("music.videos")} message={t("music.noVideos")} />;
  }

  return (
    <div className="flex flex-col gap-6 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <header className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex flex-wrap items-center gap-4">
          <h1 className="type-title1">{t("music.videos")}</h1>
          <div role="tablist" aria-label={t("music.videos")} className="flex rounded-[9px] bg-fill p-0.5">
            {(
              [
                { id: "all", label: t("music.mvAll") },
                { id: "local", label: t("music.mvLocal") },
                { id: "online", label: t("music.mvOnline") },
              ] as const
            ).map((tab) => (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={sourceFilter === tab.id}
                onClick={() => {
                  setSourceFilter(tab.id);
                  if (tab.id === "local") setPluginFilter("");
                }}
                className={`rounded-[7px] px-3.5 py-1 type-callout font-semibold transition-colors ${
                  sourceFilter === tab.id
                    ? "bg-surface-overlay text-on-background shadow-level1"
                    : "text-text-secondary hover:text-on-background"
                }`}
              >
                {tab.label}
              </button>
            ))}
          </div>
        </div>

        {sourceFilter !== "local" && (
          <div className="flex flex-wrap items-center gap-2">
            {(
              [
                { id: "featured", label: t("music.tabExplore") },
                { id: "charts", label: t("music.chartsHeading") },
                { id: "new", label: t("libraries.hubRecentlyAdded") },
              ] as const
            ).map((b) => (
              <button
                key={b.id}
                type="button"
                onClick={() => setBucket(b.id)}
                className={`rounded-full px-3 py-1 type-caption font-semibold transition-colors ${
                  bucket === b.id
                    ? "bg-accent text-on-accent"
                    : "bg-fill text-text-secondary hover:text-on-background"
                }`}
              >
                {b.label}
              </button>
            ))}
            {mvPlatforms.length > 1 && (
              <select
                value={pluginFilter}
                onChange={(e) => setPluginFilter(e.target.value)}
                aria-label="Platform"
                className="rounded-full border border-border bg-surface-overlay px-3 py-1 type-caption text-on-background"
              >
                <option value="">{t("music.allPlatforms")}</option>
                {mvPlatforms.map((p) => (
                  <option key={p.pluginId} value={p.pluginId}>
                    {p.name}
                  </option>
                ))}
              </select>
            )}
          </div>
        )}
      </header>

      {query.isPending ? (
        <Loading />
      ) : videos.length === 0 ? (
        <StatusView icon="movies" title={t("music.videos")} message={t("music.noVideos")} />
      ) : (
        <MusicVideoGrid server={server} videos={videos} />
      )}
    </div>
  );
}

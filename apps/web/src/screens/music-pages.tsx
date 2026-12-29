// Dedicated Music Space screens (docs/music.md §7.2):
// Discover home (Daily Picks vinyl hero, Featured Playlists, New Albums, Radio & FM),
// Charts & Radio, Multi-kind Search, Liked Songs, Album, Artist, and Playlist detail pages.
import { durationMs } from "@bufbuild/protobuf/wkt";
import {
  artwork,
  formatTrackTime,
  isUnauthenticated,
  type ServerEntry,
  sizedMusicCover,
  useArchiveOnlineMusic,
  useBrowseMusicCatalog,
  useCheckOnlineLiked,
  useLibraries,
  useManageOnlinePlaylist,
  useMixedPlaylistActions,
  useMixedPlaylistEntries,
  useMusicCatalogs,
  useMusicDiscovery,
  useMusicStats,
  useOnlineAlbum,
  useOnlineArtist,
  useOnlineMusicBrowse,
  useOnlineMusicHome,
  useOnlinePlaylist,
  useOnlineUserLibrary,
  usePlaylists,
  useSearchOnlineMusicRich,
  useServersStore,
  useSetOnlineFavorite,
  useUserData,
} from "@mavio/client-ts";
import { ImageKind, type Item, ItemKind, ItemService, SortField } from "@mavio/proto/mavio/library/v1/item_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { PlaylistService } from "@mavio/proto/mavio/library/v1/playlist_pb";
import type {
  OnlineMusicAlbum,
  OnlineMusicArtist,
  OnlineMusicLink,
  OnlineMusicPlatform,
  OnlineMusicPlaylist,
  OnlineMusicSection,
  OnlineMusicStation,
  OnlineMusicTrack,
} from "@mavio/proto/mavio/music/v1/music_pb";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams, useSearch } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";

import { Confirm, Sheet } from "../controls/dialog.tsx";
import { input } from "../controls/styles.ts";
import { discoverLanguage, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { isOnlineTrackId, onlineTrackId, useMusicPlayer } from "../music/music-context.tsx";
import { prefs, usePrefs } from "../prefs.ts";
import { Artwork, Button, ItemCard, Loading, Shelf, StatusView } from "../ui.tsx";
import { UnifiedSearchTrackTable } from "./music/unified-search-table.tsx";

/** Returns the active music server and its local Music library IDs. */
function useActiveMusicServer(): { server?: ServerEntry; libraryIds: string[]; pending: boolean } {
  const online = useMusicDiscovery(discoverLanguage);
  const libraries = useLibraries();
  const localEntry = libraries.find((s) => s.libraries.some((l) => l.kind === LibraryKind.MUSIC));
  const server = online.server ?? localEntry?.server;
  const serverEntry = server ? libraries.find((s) => s.server.id === server.id) : undefined;
  const libraryIds = useMemo(
    () => (serverEntry?.libraries ?? []).filter((l) => l.kind === LibraryKind.MUSIC).map((l) => l.id),
    [serverEntry],
  );
  return { server, libraryIds, pending: online.pending && !localEntry };
}

/** Shared self-declared platform capability map (backed by cached GetOnlineMusicHome). */
function useMusicPlatformMap(server: ServerEntry | undefined): Map<string, OnlineMusicPlatform> {
  const home = useOnlineMusicHome(server, "", discoverLanguage, !!server);
  return useMemo(() => {
    const m = new Map<string, OnlineMusicPlatform>();
    for (const p of home.data?.platforms ?? []) m.set(p.pluginId, p);
    return m;
  }, [home.data?.platforms]);
}

function formatPlayCount(n: bigint | number): string {
  const num = Number(n);
  if (!Number.isFinite(num) || num <= 0) return "";
  if (num >= 100_000_000) return `${(num / 100_000_000).toFixed(1)}亿`;
  if (num >= 10_000) return `${(num / 10_000).toFixed(1)}万`;
  return String(num);
}

// ============================================================================
// 1. Discover Home (/music)
// ============================================================================

export function MusicDiscoverScreen() {
  const { server, pending } = useActiveMusicServer();
  const player = useMusicPlayer();
  const [pluginFilter, setPluginFilter] = useState("");
  const homeQuery = useOnlineMusicHome(server, pluginFilter, discoverLanguage, !!server);
  const catalogsQuery = useMusicCatalogs(server, discoverLanguage, !!server);
  const statsQuery = useMusicStats(server, 30, 12);

  const platforms = homeQuery.data?.platforms ?? [];
  const sections = homeQuery.data?.sections ?? [];
  const recentUnified = useMemo(
    () => (statsQuery.data?.recentUnifiedPlays ?? []).filter((r) => !!r.item || !!r.onlineTrack),
    [statsQuery.data?.recentUnifiedPlays],
  );
  const dailySections = useMemo(
    () => sections.filter((s) => s.kind === "daily_picks" && s.tracks.length > 0),
    [sections],
  );
  const mergedDailyTracks = useMemo(() => {
    const out: OnlineMusicTrack[] = [];
    const seen = new Set<string>();
    const maxLen = Math.max(0, ...dailySections.map((s) => s.tracks.length));
    for (let i = 0; i < maxLen && out.length < 30; i++) {
      for (const sec of dailySections) {
        const tr = sec.tracks[i];
        if (!tr) continue;
        const k = `${tr.pluginId}:${tr.externalId}`;
        if (seen.has(k)) continue;
        seen.add(k);
        out.push(tr);
      }
    }
    return out;
  }, [dailySections]);

  if (pending || (homeQuery.isPending && !homeQuery.data)) return <Loading />;
  if (!server) {
    return <StatusView icon="music" title={t("music.title")} message={t("state.empty")} />;
  }

  const playlistSections = sections.filter((s) => s.kind === "playlists" && s.playlists.length > 0);
  const albumSections = sections.filter((s) => s.kind === "albums" && s.albums.length > 0);
  const stationSections = sections.filter((s) => s.kind === "stations" && s.stations.length > 0);
  const linkSections = sections.filter((s) => s.kind === "links" && s.links.length > 0);
  const trackSections = sections.filter((s) => s.kind === "tracks" && s.tracks.length > 0);
  const catalogs = (catalogsQuery.data?.catalogs ?? []).filter((c) => !pluginFilter || c.pluginId === pluginFilter);

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      {/* Header & platform scope pills */}
      <header className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="type-title1">{t("music.tabExplore")}</h1>
        {platforms.length > 1 && (
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              onClick={() => setPluginFilter("")}
              className={`rounded-full px-3.5 py-1.5 type-footnote font-semibold transition-colors ${
                pluginFilter === "" ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
              }`}
            >
              {t("music.allPlatforms")}
            </button>
            {platforms.map((p) => (
              <button
                key={p.pluginId}
                type="button"
                onClick={() => setPluginFilter(p.pluginId)}
                className={`rounded-full px-3.5 py-1.5 type-footnote font-semibold transition-colors ${
                  pluginFilter === p.pluginId ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
                }`}
              >
                {p.name}
              </button>
            ))}
          </div>
        )}
      </header>

      {/* Daily Picks Vinyl Hero Card (mygo-music inspiration x Mavio aesthetic) */}
      {mergedDailyTracks.length > 0 && (
        <DailyPicksHeroCard
          server={server}
          title={dailySections.length === 1 ? dailySections[0]!.title : t("music.dailyPicks")}
          subtitle={dailySections.length === 1 && dailySections[0]!.subtitle ? dailySections[0]!.subtitle : t("music.dailySubtitle")}
          tracks={mergedDailyTracks}
        />
      )}

      {/* Cross-source Recently Played (Local/Cloud + Streaming unified history) */}
      {!pluginFilter && recentUnified.length > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <h2 className="type-title2">{t("music.recentlyPlayed")}</h2>
            <Button
              variant="secondary"
              onClick={() =>
                player.playMixedTracks(
                  server,
                  recentUnified.map((r) => ({ item: r.item, onlineTrack: r.onlineTrack })),
                  0,
                )
              }
            >
              <Icon name="play" fill size={14} />
              {t("music.playAll")}
            </Button>
          </div>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6">
            {recentUnified.slice(0, 6).map((rec, idx) => {
              const local = rec.item;
              const online = rec.onlineTrack;
              const title = local?.name || online?.title || "";
              const subtitle = local
                ? (local.artists.length ? local.artists : local.albumArtists).join(", ") || local.albumName
                : online?.artist || online?.pluginName || "";
              const imgUrl = local
                ? artwork(server, local, ImageKind.PRIMARY, 240)?.url
                : sizedMusicCover(online?.coverUrl, 240);
              const badge = local ? t("music.localLossless") : online?.pluginName || "";
              return (
                <button
                  key={`recent-${local?.id ?? online?.externalId ?? idx}-${idx}`}
                  type="button"
                  onClick={() =>
                    player.playMixedTracks(
                      server,
                      recentUnified.map((r) => ({ item: r.item, onlineTrack: r.onlineTrack })),
                      idx,
                    )
                  }
                  className="group flex flex-col gap-2 text-left"
                >
                  <div className="relative aspect-square overflow-hidden rounded-2xl bg-fill shadow-level1 transition-transform duration-300 group-hover:-translate-y-0.5 group-hover:shadow-level2">
                    <Artwork src={imgUrl} alt={title} icon="music" className="aspect-square w-full rounded-2xl" />
                    {badge && (
                      <span className="absolute top-2 left-2 rounded-full bg-black/68 px-2 py-0.5 text-[10px] font-semibold text-white">
                        {badge}
                      </span>
                    )}
                    <span className="absolute right-2.5 bottom-2.5 flex size-9 items-center justify-center rounded-full bg-accent text-on-accent opacity-0 shadow-level2 transition-opacity group-hover:opacity-100">
                      <Icon name="play" fill size={16} />
                    </span>
                  </div>
                  <div className="min-w-0">
                    <div className="truncate type-callout font-semibold group-hover:text-accent-text">{title}</div>
                    <div className="truncate type-caption text-text-secondary">{subtitle}</div>
                  </div>
                </button>
              );
            })}
          </div>
        </section>
      )}

      {/* Featured Playlists Shelves */}
      {playlistSections.map((sec) => (
        <section key={sec.id} className="flex flex-col gap-3">
          <SectionHeading section={sec} />
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {sec.playlists.slice(0, 12).map((pl) => (
              <PlaylistCard key={`${pl.pluginId}:${pl.id}`} playlist={pl} />
            ))}
          </div>
        </section>
      ))}

      {/* New Albums Shelves */}
      {albumSections.map((sec) => (
        <section key={sec.id} className="flex flex-col gap-3">
          <SectionHeading section={sec} />
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {sec.albums.slice(0, 12).map((alb) => (
              <AlbumCard key={`${alb.pluginId}:${alb.id}`} album={alb} />
            ))}
          </div>
        </section>
      ))}

      {/* Platform-published Browse Channels (Links) */}
      {linkSections.map((sec) => (
        <section key={sec.id} className="flex flex-col gap-3">
          <SectionHeading section={sec} />
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
            {sec.links.map((ln) => (
              <ChannelLinkCard key={`${ln.pluginId}:${ln.page}`} link={ln} />
            ))}
          </div>
        </section>
      ))}

      {/* Radio & Personal FM */}
      {stationSections.length > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <h2 className="type-title2">{t("music.stations")}</h2>
            <Link to="/music/charts" className="type-callout font-medium text-accent-text hover:underline">
              {t("home.more")}
            </Link>
          </div>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {stationSections.flatMap((sec) => sec.stations).map((st) => (
              <StationCard key={`${st.pluginId}:${st.id}`} server={server} station={st} />
            ))}
          </div>
        </section>
      )}

      {/* Additional Track Sections (e.g. YouTube Trending) */}
      {trackSections.map((sec) => (
        <section key={sec.id} className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <h2 className="type-title2">{sec.title}</h2>
            <div className="flex items-center gap-2">
              {sec.morePage && (
                <Link
                  to="/music/browse/$pluginId/$page"
                  params={{ pluginId: sec.pluginId, page: sec.morePage }}
                  className="type-callout font-medium text-accent-text hover:underline"
                >
                  {t("music.browseMore")}
                </Link>
              )}
              <Button variant="secondary" onClick={() => player.playOnlineTracks(server, sec.tracks, 0)}>
                <Icon name="play" fill size={14} />
                {t("music.playAll")}
              </Button>
            </div>
          </div>
          <MusicTrackTable server={server} tracks={sec.tracks.slice(0, 10)} numbered />
        </section>
      ))}

      {/* Charts Quick Access Wall */}
      {catalogs.length > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <h2 className="type-title2">{t("music.chartsHeading")}</h2>
            <Link to="/music/charts" className="type-callout font-medium text-accent-text hover:underline">
              {t("home.more")}
            </Link>
          </div>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
            {catalogs.slice(0, 8).map((c) => (
              <Link
                key={c.id}
                to="/music/charts"
                className="group flex items-center gap-3 rounded-2xl border border-border/70 bg-surface p-3.5 transition hover:border-accent/40 hover:bg-fill/60"
              >
                <div className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-accent/12 text-accent-text">
                  <Icon name="music" size={20} />
                </div>
                <div className="min-w-0">
                  <div className="truncate type-callout font-semibold group-hover:text-accent-text">{c.name}</div>
                  <div className="truncate type-caption text-text-secondary">{c.pluginName}</div>
                </div>
              </Link>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}

/** Daily Picks Vinyl Hero Card inspired by mygo-music ui_daily.go with Mavio's warm obsidian-amber polish. */
function DailyPicksHeroCard({
  server,
  title,
  subtitle,
  tracks,
}: {
  server: ServerEntry;
  title: string;
  subtitle: string;
  tracks: OnlineMusicTrack[];
}) {
  const player = useMusicPlayer();
  const now = new Date();
  const dayNum = now.getDate();
  const dateLabel = now.toLocaleDateString(discoverLanguage || undefined, { month: "long", day: "numeric", weekday: "short" });
  const leadCover = sizedMusicCover(tracks[0]?.coverUrl, 500);
  const secondCover = sizedMusicCover(tracks[1]?.coverUrl, 300);
  const thirdCover = sizedMusicCover(tracks[2]?.coverUrl, 300);
  const artistsPreview = [...new Set(tracks.map((tr) => tr.artist).filter(Boolean))].slice(0, 4).join(" · ");

  const isPlayingDaily = useMemo(() => {
    if (!player.current || !isOnlineTrackId(player.current.id)) return false;
    return tracks.some((tr) => onlineTrackId(tr) === player.current!.id);
  }, [player.current, tracks]);

  return (
    <div className="group relative overflow-hidden rounded-3xl border border-white/10 bg-[#18161a] text-white shadow-level3 [contain:layout_paint]">
      {/* Blurred atmospheric backdrop from lead cover */}
      {leadCover && (
        <img
          src={leadCover}
          alt=""
          aria-hidden
          className="pointer-events-none absolute inset-0 size-full scale-125 object-cover opacity-30 blur-3xl saturate-150"
        />
      )}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0"
        style={{
          background:
            "linear-gradient(115deg, rgba(24,20,24,0.88) 0%, rgba(36,24,22,0.72) 48%, rgba(240,65,47,0.22) 100%)",
        }}
      />
      {/* Huge faint day watermark */}
      <div
        aria-hidden
        className="pointer-events-none absolute right-[24%] -bottom-10 hidden select-none text-[200px] leading-none font-black tracking-tighter text-white/[0.05] lg:block"
      >
        {dayNum}
      </div>

      <div className="relative z-10 flex flex-col items-start justify-between gap-6 p-6 sm:p-7 lg:flex-row lg:items-center">
        {/* Left: title + artists + play button */}
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <span className="type-caption font-semibold tracking-wide text-white/65 uppercase">{dateLabel}</span>
          <h2 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{title}</h2>
          <p className="line-clamp-1 type-callout text-white/75">{artistsPreview || subtitle}</p>
          <div className="mt-3 flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              onClick={() => {
                if (isPlayingDaily) player.togglePlay();
                else player.playOnlineTracks(server, tracks, 0);
              }}
              className="inline-flex h-10 items-center gap-2 rounded-full bg-accent px-5 type-callout font-semibold text-on-accent shadow-level2 transition hover:scale-[1.02] hover:opacity-95"
            >
              <Icon name={isPlayingDaily && player.playing ? "pause" : "play"} fill size={16} />
              {t("music.playAll")}
            </button>
            <button
              type="button"
              onClick={() => {
                const shuffled = [...tracks].sort(() => Math.random() - 0.5);
                player.playOnlineTracks(server, shuffled, 0);
              }}
              className="inline-flex h-10 items-center gap-2 rounded-full bg-white/15 px-4 type-callout font-medium text-white transition hover:bg-white/24"
            >
              <Icon name="shuffle" size={16} />
              {t("music.shuffleAll")}
            </button>
          </div>
        </div>

        {/* Middle (wide screens): Top 3 clickable picks */}
        <div className="hidden w-72 shrink-0 flex-col gap-1.5 xl:flex">
          {tracks.slice(0, 3).map((tr, i) => {
            const active = isOnlineTrackId(player.current?.id) && player.current?.id === onlineTrackId(tr);
            return (
              <button
                key={`${tr.pluginId}:${tr.externalId}:${i}`}
                type="button"
                onClick={() => player.playOnlineTracks(server, tracks, i)}
                className={`flex items-center gap-2.5 rounded-xl px-2.5 py-1.5 text-left transition ${
                  active ? "bg-white/20" : "bg-white/[0.06] hover:bg-white/14"
                }`}
              >
                <Artwork src={sizedMusicCover(tr.coverUrl, 100)} alt={tr.title} icon="music" className="size-9 shrink-0 rounded-lg" />
                <div className="min-w-0 flex-1">
                  <div className="truncate type-footnote font-semibold text-white">{tr.title}</div>
                  <div className="truncate text-[11px] text-white/65">{tr.artist || tr.pluginName}</div>
                </div>
                <Icon name={active && player.playing ? "pause" : "play"} fill size={14} className="shrink-0 text-white/80" />
              </button>
            );
          })}
        </div>

        {/* Right: Cover Sleeve Stack + Sliding Vinyl Disc */}
        <div className="relative hidden h-40 w-56 shrink-0 items-center sm:flex">
          {/* Vinyl disc peeking out & sliding further on hover/playing */}
          <div
            className={`absolute top-2 left-16 size-36 rounded-full border border-white/15 bg-gradient-to-br from-[#1f1f23] via-[#0c0c0e] to-[#26242a] shadow-2xl transition-transform duration-700 ${
              isPlayingDaily && player.playing
                ? "translate-x-10 animate-[spin_10s_linear_infinite]"
                : "translate-x-3 group-hover:translate-x-8"
            }`}
          >
            <div className="absolute inset-3 rounded-full border border-white/10" />
            <div className="absolute inset-7 rounded-full border border-white/10" />
            <div className="absolute inset-11 overflow-hidden rounded-full border-2 border-white/20 bg-accent/80">
              {leadCover && <img src={leadCover} alt="" className="size-full object-cover" />}
            </div>
          </div>
          {/* Back stacked sleeves */}
          {thirdCover && (
            <img
              src={thirdCover}
              alt=""
              className="absolute top-6 left-0 size-28 -rotate-6 rounded-xl object-cover opacity-55 shadow-lg transition-transform duration-500 group-hover:-translate-x-2 group-hover:-rotate-10"
            />
          )}
          {secondCover && (
            <img
              src={secondCover}
              alt=""
              className="absolute top-4 left-3 size-32 -rotate-3 rounded-xl object-cover opacity-80 shadow-xl transition-transform duration-500 group-hover:-translate-x-1 group-hover:-rotate-5"
            />
          )}
          {/* Front lead cover sleeve */}
          <div className="relative z-10 ml-6 size-36 overflow-hidden rounded-2xl shadow-2xl ring-1 ring-white/20">
            <Artwork src={leadCover} alt={title} icon="music" className="size-36 rounded-2xl" />
          </div>
        </div>
      </div>
    </div>
  );
}

// ============================================================================
// 2. Charts & Radio (/music/charts)
// ============================================================================

export function MusicChartsScreen() {
  const { server, pending } = useActiveMusicServer();
  const player = useMusicPlayer();
  const catalogsQuery = useMusicCatalogs(server, discoverLanguage, !!server);
  const homeQuery = useOnlineMusicHome(server, "", discoverLanguage, !!server);
  const [selectedId, setSelectedId] = useState("");
  const [pluginFilter, setPluginFilter] = useState("");

  const catalogs = catalogsQuery.data?.catalogs ?? [];
  const filteredCatalogs = useMemo(
    () => catalogs.filter((c) => !pluginFilter || c.pluginId === pluginFilter),
    [catalogs, pluginFilter],
  );
  const platforms = useMemo(() => {
    const m = new Map<string, string>();
    for (const c of catalogs) if (!m.has(c.pluginId)) m.set(c.pluginId, c.pluginName || c.pluginId);
    return [...m.entries()].map(([id, name]) => ({ id, name }));
  }, [catalogs]);

  const activeCatalog =
    filteredCatalogs.find((c) => c.id === selectedId) ??
    filteredCatalogs.find((c) => c.catalogId === "qq_hot") ??
    filteredCatalogs[0];

  const browseQuery = useBrowseMusicCatalog(
    server,
    activeCatalog?.pluginId ?? "",
    activeCatalog?.catalogId ?? "",
    discoverLanguage,
    !!server && !!activeCatalog,
  );

  if (pending || (catalogsQuery.isPending && !catalogsQuery.data)) return <Loading />;
  if (!server) return <StatusView icon="music" title={t("music.chartsHeading")} message={t("state.empty")} />;

  const stations = (homeQuery.data?.sections ?? []).filter((s) => s.kind === "stations").flatMap((s) => s.stations);

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <header className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="type-title1">{t("music.chartsHeading")}</h1>
        {platforms.length > 1 && (
          <div className="flex flex-wrap gap-1.5">
            <button
              type="button"
              onClick={() => setPluginFilter("")}
              className={`rounded-full px-3 py-1 type-caption font-semibold ${
                pluginFilter === "" ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
              }`}
            >
              {t("music.allPlatforms")}
            </button>
            {platforms.map((p) => (
              <button
                key={p.id}
                type="button"
                onClick={() => setPluginFilter(p.id)}
                className={`rounded-full px-3 py-1 type-caption font-semibold ${
                  pluginFilter === p.id ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
                }`}
              >
                {p.name}
              </button>
            ))}
          </div>
        )}
      </header>

      {stations.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.stations")}</h2>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {stations.map((st) => (
              <StationCard key={`${st.pluginId}:${st.id}`} server={server} station={st} />
            ))}
          </div>
        </section>
      )}

      <section className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap gap-2">
            {filteredCatalogs.map((c) => {
              const selected = activeCatalog?.id === c.id;
              return (
                <button
                  key={c.id}
                  type="button"
                  onClick={() => setSelectedId(c.id)}
                  className={`rounded-xl px-3.5 py-2 type-callout transition-colors ${
                    selected
                      ? "bg-fill-selected font-semibold text-accent-text ring-1 ring-accent/30"
                      : "bg-surface text-text-secondary hover:bg-fill hover:text-on-background"
                  }`}
                >
                  {c.name}
                </button>
              );
            })}
          </div>
          {(browseQuery.data?.tracks.length ?? 0) > 0 && (
            <Button variant="secondary" onClick={() => player.playOnlineTracks(server, browseQuery.data!.tracks, 0)}>
              <Icon name="play" fill size={14} />
              {t("music.playAll")}
            </Button>
          )}
        </div>

        {browseQuery.isPending ? (
          <Loading />
        ) : (browseQuery.data?.tracks.length ?? 0) === 0 ? (
          <p className="rounded-2xl bg-surface p-8 text-center type-callout text-text-secondary">{t("music.noOnlineResults")}</p>
        ) : (
          <MusicTrackTable server={server} tracks={browseQuery.data!.tracks} numbered />
        )}
      </section>
    </div>
  );
}

// ============================================================================
// 3. Multi-kind Music Search (/music/search)
// ============================================================================

export function MusicSearchScreen() {
  const { server, libraryIds, pending } = useActiveMusicServer();
  const servers = useServersStore();
  const navigate = useNavigate();
  const searchParams = useSearch({ strict: false }) as { q?: string; kind?: string; plugin?: string };
  const [queryText, setQueryText] = useState(searchParams.q ?? "");
  const [debounced, setDebounced] = useState(searchParams.q ?? "");
  const [kind, setKind] = useState(searchParams.kind || "all");
  const [pluginFilter, setPluginFilter] = useState(searchParams.plugin || "");

  useEffect(() => {
    setQueryText(searchParams.q ?? "");
    setDebounced(searchParams.q ?? "");
  }, [searchParams.q]);

  useEffect(() => {
    const id = setTimeout(() => setDebounced(queryText.trim()), 320);
    return () => clearTimeout(id);
  }, [queryText]);

  const homeQuery = useOnlineMusicHome(server, "", discoverLanguage, !!server);
  const platforms = homeQuery.data?.platforms ?? [];
  const wantLocal = libraryIds.length > 0 && (pluginFilter === "" || pluginFilter === "local");
  const wantOnline = pluginFilter !== "local";

  const localKinds = useMemo(() => {
    if (kind === "tracks") return [ItemKind.TRACK];
    if (kind === "albums") return [ItemKind.MUSIC_ALBUM];
    if (kind === "artists") return [ItemKind.MUSIC_ARTIST];
    if (kind === "playlists") return [] as ItemKind[];
    return [ItemKind.TRACK, ItemKind.MUSIC_ALBUM, ItemKind.MUSIC_ARTIST];
  }, [kind]);

  const localRes = useQuery({
    queryKey: ["server", server?.id ?? "", "music-search-local", libraryIds.join(","), debounced, localKinds.join(",")],
    queryFn: async () =>
      (
        await servers.client(ItemService, server!).listItems({
          libraryIds,
          kinds: localKinds,
          search: debounced,
          limit: 40,
          sort: [{ field: SortField.NAME }],
        })
      ).items,
    enabled: !!server?.token && wantLocal && debounced.length > 0 && localKinds.length > 0,
    staleTime: 30_000,
  });

  const res = useSearchOnlineMusicRich(
    server,
    debounced,
    kind,
    wantOnline ? pluginFilter : "",
    discoverLanguage,
    !!server && wantOnline && debounced.length > 0,
  );

  if (pending) return <Loading />;
  if (!server) return <StatusView icon="search" title={t("nav.search")} message={t("state.empty")} />;

  const selectedPlatform = pluginFilter && pluginFilter !== "local" ? platforms.find((p) => p.pluginId === pluginFilter) : undefined;
  const allowedKinds =
    selectedPlatform && selectedPlatform.searchKinds.length > 0
      ? new Set(["all", ...selectedPlatform.searchKinds])
      : undefined;
  const allKinds = [
    { id: "all", label: t("music.searchAll") },
    { id: "tracks", label: t("music.searchTracks") },
    { id: "artists", label: t("music.searchArtists") },
    { id: "albums", label: t("music.searchAlbums") },
    { id: "playlists", label: t("music.searchPlaylists") },
  ];
  const kinds = allowedKinds ? allKinds.filter((k) => allowedKinds.has(k.id)) : allKinds;

  const localItems = wantLocal ? (localRes.data ?? []) : [];
  const localTracks = localItems.filter((it) => it.kind === ItemKind.TRACK);
  const localAlbums = localItems.filter((it) => it.kind === ItemKind.MUSIC_ALBUM);
  const localArtists = localItems.filter((it) => it.kind === ItemKind.MUSIC_ARTIST);
  const localTrackIdSet = new Set(localTracks.map((tr) => tr.id));

  const rawOnlineTracks = wantOnline ? (res.data?.tracks ?? []) : [];
  const tracks =
    pluginFilter === ""
      ? rawOnlineTracks.filter((tr) => !tr.localItemId || !localTrackIdSet.has(tr.localItemId))
      : rawOnlineTracks;
  const artists = wantOnline ? (res.data?.artists ?? []) : [];
  const albums = wantOnline ? (res.data?.albums ?? []) : [];
  const playlists = wantOnline ? (res.data?.playlists ?? []) : [];
  const isSearching = (wantOnline && res.isPending) || (wantLocal && localKinds.length > 0 && localRes.isPending);
  const totalCount =
    localTracks.length + localAlbums.length + localArtists.length + tracks.length + artists.length + albums.length + playlists.length;
  const empty = !isSearching && debounced.length > 0 && totalCount === 0;

  return (
    <div className="flex flex-col gap-6 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <header className="flex flex-col gap-4">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const q = queryText.trim();
            setDebounced(q);
            void navigate({ to: "/music/search", search: { q: q || undefined, kind: kind === "all" ? undefined : kind } });
          }}
          className="flex items-center gap-2"
        >
          <div className="flex h-11 flex-1 items-center gap-2.5 rounded-xl border border-border bg-surface px-3.5 text-text-tertiary focus-within:border-accent">
            <Icon name="search" size={18} className="shrink-0" />
            <input
              type="search"
              value={queryText}
              onChange={(e) => setQueryText(e.target.value)}
              placeholder={t("music.searchPlaceholder")}
              aria-label={t("music.searchPlaceholder")}
              className="min-w-0 flex-1 bg-transparent type-body text-on-background outline-none placeholder:text-text-tertiary"
            />
          </div>
          {queryText && (
            <Button
              type="button"
              variant="secondary"
              aria-label={t("action.close")}
              onClick={() => {
                setQueryText("");
                setDebounced("");
              }}
            >
              <Icon name="close" size={15} />
            </Button>
          )}
        </form>

        <div className="flex flex-wrap items-center justify-between gap-3">
          <div role="tablist" className="flex flex-wrap rounded-[10px] bg-fill p-0.5">
            {kinds.map((k) => (
              <button
                key={k.id}
                type="button"
                role="tab"
                aria-selected={kind === k.id}
                onClick={() => setKind(k.id)}
                className={`rounded-[8px] px-3.5 py-1 type-callout font-semibold transition-colors ${
                  kind === k.id ? "bg-surface-overlay text-on-background shadow-level1" : "text-text-secondary hover:text-on-background"
                }`}
              >
                {k.label}
              </button>
            ))}
          </div>
          {(platforms.length > 0 || libraryIds.length > 0) && (
            <div className="flex flex-wrap gap-1.5">
              <button
                type="button"
                onClick={() => setPluginFilter("")}
                className={`rounded-full px-3 py-1 type-caption font-semibold ${
                  pluginFilter === "" ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
                }`}
              >
                {t("music.sourceScopeAll")}
              </button>
              {libraryIds.length > 0 && (
                <button
                  type="button"
                  onClick={() => setPluginFilter("local")}
                  className={`rounded-full px-3 py-1 type-caption font-semibold ${
                    pluginFilter === "local" ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
                  }`}
                >
                  {t("music.sourceScopeLocal")}
                </button>
              )}
              {platforms.map((p) => (
                <button
                  key={p.pluginId}
                  type="button"
                  onClick={() => setPluginFilter(p.pluginId)}
                  className={`rounded-full px-3 py-1 type-caption font-semibold ${
                    pluginFilter === p.pluginId ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
                  }`}
                >
                  {p.name}
                </button>
              ))}
            </div>
          )}
        </div>
      </header>

      {!debounced && (
        <div className="rounded-2xl border border-border/60 bg-surface p-10 text-center type-callout text-text-secondary">
          {t("music.searchPlaceholder")}
        </div>
      )}

      {debounced && isSearching && totalCount === 0 && <Loading />}

      {empty && (
        <div className="rounded-2xl border border-border/60 bg-surface p-10 text-center type-callout text-text-secondary">
          {t("music.noOnlineResults")}
        </div>
      )}

      {/* Entity-Aggregated Tracks in "All Sources" mode (merges local + multi-platform duplicates) */}
      {pluginFilter === "" && (localTracks.length > 0 || tracks.length > 0) && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.searchTracks")}</h2>
          <UnifiedSearchTrackTable server={server} localTracks={localTracks} onlineTracks={rawOnlineTracks} />
        </section>
      )}

      {/* Single-scope Local Tracks */}
      {pluginFilter === "local" && localTracks.length > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex items-center gap-2">
            <h2 className="type-title3">{t("music.searchTracks")}</h2>
            <span className="rounded-full bg-accent/15 px-2.5 py-0.5 type-caption font-semibold text-accent-text">
              {t("music.sourceScopeLocal")}
            </span>
          </div>
          <LocalMusicTrackList server={server} tracks={localTracks} />
        </section>
      )}

      {localAlbums.length > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex items-center gap-2">
            <h2 className="type-title3">{t("music.searchAlbums")}</h2>
            <span className="rounded-full bg-accent/15 px-2.5 py-0.5 type-caption font-semibold text-accent-text">
              {t("music.sourceScopeLocal")}
            </span>
          </div>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {localAlbums.map((item) => (
              <ItemCard key={item.id} server={server} serverId={server.id} item={item} shape="square" fluid />
            ))}
          </div>
        </section>
      )}

      {localArtists.length > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex items-center gap-2">
            <h2 className="type-title3">{t("music.searchArtists")}</h2>
            <span className="rounded-full bg-accent/15 px-2.5 py-0.5 type-caption font-semibold text-accent-text">
              {t("music.sourceScopeLocal")}
            </span>
          </div>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-5 lg:grid-cols-6">
            {localArtists.map((item) => (
              <ItemCard key={item.id} server={server} serverId={server.id} item={item} shape="square" fluid />
            ))}
          </div>
        </section>
      )}

      {/* Online Artists */}
      {artists.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.searchArtists")}</h2>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-5 lg:grid-cols-6">
            {artists.map((ar) => (
              <ArtistCard key={`${ar.pluginId}:${ar.id}`} artist={ar} />
            ))}
          </div>
        </section>
      )}

      {/* Single-platform Online Songs (All Sources mode already rendered aggregated tracks above) */}
      {pluginFilter !== "" && tracks.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.searchTracks")}</h2>
          <MusicTrackTable server={server} tracks={tracks} />
        </section>
      )}

      {/* Online Albums */}
      {albums.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.searchAlbums")}</h2>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {albums.map((alb) => (
              <AlbumCard key={`${alb.pluginId}:${alb.id}`} album={alb} />
            ))}
          </div>
        </section>
      )}

      {/* Online Playlists */}
      {playlists.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.searchPlaylists")}</h2>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {playlists.map((pl) => (
              <PlaylistCard key={`${pl.pluginId}:${pl.id}`} playlist={pl} />
            ))}
          </div>
        </section>
      )}
    </div>
  );
}

// ============================================================================
// 4. Liked Songs (/music/liked)
// ============================================================================

export function MusicLikedScreen() {
  const { server, libraryIds, pending } = useActiveMusicServer();
  const servers = useServersStore();
  const player = useMusicPlayer();
  const userLib = useOnlineUserLibrary(server, "", discoverLanguage, !!server);
  const archiveMut = useArchiveOnlineMusic(server);
  const [scope, setScope] = useState<"all" | "local" | "streaming">("all");
  const [archiveNotice, setArchiveNotice] = useState<string | null>(null);

  const localFavs = useQuery({
    queryKey: ["server", server?.id ?? "", "music-liked-local", libraryIds.join(",")],
    queryFn: async () =>
      (
        await servers.client(ItemService, server!).listItems({
          libraryIds,
          kinds: [ItemKind.TRACK],
          favorite: true,
          limit: 300,
          sort: [{ field: SortField.NAME }],
        })
      ).items,
    enabled: !!server?.token && libraryIds.length > 0,
    staleTime: 60_000,
  });

  if (pending || (userLib.isPending && !userLib.data && localFavs.isPending)) return <Loading />;
  if (!server) return <StatusView icon="favorite" title={t("music.likedSongs")} message={t("state.empty")} />;

  const localLiked = localFavs.data ?? [];
  const onlineLiked = userLib.data?.likedTracks ?? [];
  const savedAlbums = userLib.data?.savedAlbums ?? [];
  const showLocal = scope === "all" || scope === "local";
  const showStreaming = scope === "all" || scope === "streaming";

  const mixedEntries = [
    ...(showLocal ? localLiked.map((item) => ({ item })) : []),
    ...(showStreaming ? onlineLiked.map((onlineTrack) => ({ onlineTrack })) : []),
  ];
  const unarchivedOnline = onlineLiked.filter((tr) => !tr.localItemId);

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      {/* Editorial Liked Songs Hero */}
      <div
        className="flex flex-col items-start gap-6 rounded-3xl p-6 text-white shadow-level3 sm:flex-row sm:items-end sm:p-8"
        style={{ background: "linear-gradient(135deg, #c72c48 0%, #f0412f 52%, #ff9a2e 100%)" }}
      >
        <div className="flex size-36 shrink-0 items-center justify-center rounded-2xl bg-white/20 shadow-xl">
          <Icon name="favorite" fill size={60} />
        </div>
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <span className="type-caption font-semibold tracking-wider text-white/80 uppercase">{t("music.title")}</span>
          <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{t("music.likedSongs")}</h1>
          <p className="type-callout text-white/85">{t("music.songsCount", { count: mixedEntries.length })}</p>
          <div className="mt-2 flex flex-wrap items-center gap-2.5">
            {mixedEntries.length > 0 && (
              <>
                <button
                  type="button"
                  onClick={() => player.playMixedTracks(server, mixedEntries, 0)}
                  className="inline-flex h-10 items-center gap-2 rounded-full bg-white px-5 type-callout font-semibold text-[#18161a] shadow-level2 transition hover:scale-[1.02]"
                >
                  <Icon name="play" fill size={16} />
                  {t("music.playAll")}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    const shuffled = [...mixedEntries].sort(() => Math.random() - 0.5);
                    player.playMixedTracks(server, shuffled, 0);
                  }}
                  className="inline-flex h-10 items-center gap-2 rounded-full bg-white/20 px-4 type-callout font-medium text-white transition hover:bg-white/30"
                >
                  <Icon name="shuffle" size={16} />
                  {t("music.shuffleAll")}
                </button>
              </>
            )}
            {unarchivedOnline.length > 0 && (
              <button
                type="button"
                disabled={archiveMut.isPending}
                onClick={() => {
                  archiveMut.mutate(
                    { kind: "playlist", tracks: unarchivedOnline, title: t("music.likedSongs") },
                    {
                      onSuccess: (res) => {
                        setArchiveNotice(
                          res.statusMessage === "no_music_library"
                            ? t("music.archivedNoLibrary")
                            : res.queuedCount > 0
                              ? t("music.archivedQueued", { count: res.queuedCount })
                              : t("music.archivedAlreadyLocal"),
                        );
                        window.setTimeout(() => setArchiveNotice(null), 4500);
                      },
                    },
                  );
                }}
                className="inline-flex h-10 items-center gap-2 rounded-full bg-white/18 px-4 type-callout font-medium text-white transition hover:bg-white/28 disabled:opacity-50"
              >
                <Icon name="downloads" size={16} />
                {t("music.archiveToLibrary")}
              </button>
            )}
          </div>
          {archiveNotice && <p className="mt-1 type-footnote font-medium text-white/95">{archiveNotice}</p>}
        </div>
      </div>

      {/* Unified Source Scope Pills */}
      <div className="flex flex-wrap items-center gap-1.5">
        {(
          [
            { id: "all", label: t("music.sourceScopeAll") },
            { id: "local", label: t("music.sourceScopeLocal") },
            { id: "streaming", label: t("music.sourceScopeStreaming") },
          ] as const
        ).map((opt) => (
          <button
            key={opt.id}
            type="button"
            onClick={() => setScope(opt.id)}
            className={`rounded-full px-3.5 py-1.5 type-footnote font-semibold transition-colors ${
              scope === opt.id ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
            }`}
          >
            {opt.label}
          </button>
        ))}
      </div>

      {mixedEntries.length === 0 ? (
        <div className="flex flex-col items-center gap-3 rounded-2xl border border-border bg-surface px-6 py-12 text-center">
          <Icon name="favorite" size={28} className="text-text-tertiary" />
          <p className="max-w-md type-callout text-text-secondary">{t("music.signInSyncHint")}</p>
          <Link
            to="/settings/$section"
            params={{ section: "music" }}
            search={{ server: server.id }}
            className="mt-1 inline-flex h-9 items-center gap-1.5 rounded-lg bg-accent px-4 type-callout font-semibold text-on-accent hover:opacity-90"
          >
            <Icon name="settings" size={16} />
            {t("musicSettings.openSettings")}
          </Link>
        </div>
      ) : (
        <div className="flex flex-col gap-6">
          {showLocal && localLiked.length > 0 && (
            <section className="flex flex-col gap-2.5">
              {showStreaming && onlineLiked.length > 0 && (
                <h2 className="type-title3">{t("music.sourceScopeLocal")}</h2>
              )}
              <LocalMusicTrackList server={server} tracks={localLiked} numbered />
            </section>
          )}
          {showStreaming && onlineLiked.length > 0 && (
            <section className="flex flex-col gap-2.5">
              {showLocal && localLiked.length > 0 && (
                <h2 className="type-title3">{t("music.sourceScopeStreaming")}</h2>
              )}
              <MusicTrackTable server={server} tracks={onlineLiked} numbered />
            </section>
          )}
        </div>
      )}

      {showStreaming && savedAlbums.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title2">{t("music.savedAlbums")}</h2>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
            {savedAlbums.map((alb) => (
              <AlbumCard key={`${alb.pluginId}:${alb.id}`} album={alb} />
            ))}
          </div>
        </section>
      )}
    </div>
  );
}

// ============================================================================
// 5. Album Detail (/music/album/$pluginId/$albumId)
// ============================================================================

export function MusicAlbumScreen() {
  const { pluginId, albumId } = useParams({ strict: false }) as { pluginId: string; albumId: string };
  const { server, pending } = useActiveMusicServer();
  const player = useMusicPlayer();
  const musicPrefs = usePrefs().music;
  const platforms = useMusicPlatformMap(server);
  const q = useOnlineAlbum(server, pluginId, albumId, discoverLanguage, !!server);
  const fav = useSetOnlineFavorite(server);
  const archiveMut = useArchiveOnlineMusic(server);
  const [savedOverride, setSavedOverride] = useState<boolean>();
  const [archiveNotice, setArchiveNotice] = useState<string | null>(null);

  if (pending || q.isPending) return <Loading />;
  if (!server || !q.data?.album) return <StatusView icon="music" title={t("music.albums")} message={t("state.empty")} />;

  const alb = q.data.album;
  const tracks = q.data.tracks;
  const isSaved = savedOverride ?? alb.saved;
  const canSave = !!platforms.get(alb.pluginId)?.supportsSaveAlbum;

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <div className="flex flex-col items-start gap-6 sm:flex-row sm:items-end">
        <Artwork
          src={sizedMusicCover(alb.imageUrl, 600)}
          alt={alb.name}
          icon="music"
          className="size-48 shrink-0 rounded-2xl shadow-level3 sm:size-52"
        />
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <div className="flex items-center gap-2">
            <span className="type-caption font-semibold text-accent-text uppercase">{t("music.albums")}</span>
            <span className="rounded-full bg-fill px-2 py-0.5 type-caption text-text-secondary">{alb.pluginName}</span>
          </div>
          <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{alb.name}</h1>
          <div className="flex flex-wrap items-center gap-1.5 type-callout text-text-secondary">
            {alb.artist &&
              (alb.artistId ? (
                <Link
                  to="/music/artist/$pluginId/$artistId"
                  params={{ pluginId: alb.pluginId, artistId: alb.artistId }}
                  className="font-semibold text-on-background hover:underline"
                >
                  {alb.artist}
                </Link>
              ) : (
                <span className="font-semibold text-on-background">{alb.artist}</span>
              ))}
            {alb.released && <span>· {alb.released}</span>}
            <span>· {t("music.songsCount", { count: tracks.length || alb.trackCount })}</span>
          </div>
          {alb.description && <p className="mt-1 line-clamp-2 max-w-2xl type-footnote text-text-secondary">{alb.description}</p>}
          <div className="mt-3 flex flex-wrap gap-2.5">
            {tracks.length > 0 && (
              <>
                <Button onClick={() => player.playOnlineTracks(server, tracks, 0)}>
                  <Icon name="play" fill size={15} />
                  {t("music.playAll")}
                </Button>
                <Button
                  variant="secondary"
                  onClick={() => player.playOnlineTracks(server, [...tracks].sort(() => Math.random() - 0.5), 0)}
                >
                  <Icon name="shuffle" size={15} />
                  {t("music.shuffleAll")}
                </Button>
              </>
            )}
            {canSave && (
              <Button
                variant="secondary"
                onClick={() => {
                  const next = !isSaved;
                  setSavedOverride(next);
                  fav.mutate(
                    { pluginId: alb.pluginId, kind: "album", id: alb.id, favorite: next },
                    {
                      onError: (err) => {
                        setSavedOverride(!next);
                        if (isUnauthenticated(err)) player.promptPlatformSignIn(server, alb.pluginId);
                      },
                    },
                  );
                }}
              >
                <Icon name={isSaved ? "check" : "add"} size={15} />
                {isSaved ? t("music.saved") : t("music.save")}
              </Button>
            )}
            {tracks.some((tr) => !tr.localItemId) && (
              <Button
                variant="secondary"
                disabled={archiveMut.isPending}
                onClick={() => {
                  archiveMut.mutate(
                    {
                      kind: "album",
                      tracks: tracks.filter((tr) => !tr.localItemId),
                      title: alb.name,
                      artist: alb.artist,
                    },
                    {
                      onSuccess: (res) => {
                        setArchiveNotice(
                          res.statusMessage === "no_music_library"
                            ? t("music.archivedNoLibrary")
                            : res.queuedCount > 0
                              ? t("music.archivedQueued", { count: res.queuedCount })
                              : t("music.archivedAlreadyLocal"),
                        );
                        window.setTimeout(() => setArchiveNotice(null), 4500);
                      },
                    },
                  );
                }}
              >
                <Icon name="downloads" size={15} />
                {t("music.archiveToLibrary")}
              </Button>
            )}
          </div>
          {archiveNotice && <p className="mt-1 type-footnote font-medium text-accent-text">{archiveNotice}</p>}
        </div>
      </div>

      <MusicTrackTable server={server} tracks={tracks} numbered />
    </div>
  );
}

// ============================================================================
// 6. Artist Detail (/music/artist/$pluginId/$artistId)
// ============================================================================

export function MusicArtistScreen() {
  const { pluginId, artistId } = useParams({ strict: false }) as { pluginId: string; artistId: string };
  const { server, pending } = useActiveMusicServer();
  const player = useMusicPlayer();
  const musicPrefs = usePrefs().music;
  const platforms = useMusicPlatformMap(server);
  const q = useOnlineArtist(server, pluginId, artistId, discoverLanguage, !!server);
  const fav = useSetOnlineFavorite(server);
  const [followingOverride, setFollowingOverride] = useState<boolean>();
  const [tab, setTab] = useState<"tracks" | "albums">("tracks");

  if (pending || q.isPending) return <Loading />;
  if (!server || !q.data?.artist) return <StatusView icon="music" title={t("music.searchArtists")} message={t("state.empty")} />;

  const ar = q.data.artist;
  const tracks = q.data.tracks;
  const albums = q.data.albums;
  const isFollowing = followingOverride ?? ar.following;
  const canFollow = !!platforms.get(ar.pluginId)?.supportsFollowArtist;
  const activeTab = tracks.length === 0 ? "albums" : albums.length === 0 ? "tracks" : tab;

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <div className="flex flex-col items-start gap-6 sm:flex-row sm:items-end">
        <Artwork
          src={sizedMusicCover(ar.imageUrl, 500)}
          alt={ar.name}
          icon="profile"
          className="size-40 shrink-0 rounded-full shadow-level3 sm:size-44"
        />
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <div className="flex items-center gap-2">
            <span className="type-caption font-semibold text-accent-text uppercase">{t("music.searchArtists")}</span>
            <span className="rounded-full bg-fill px-2 py-0.5 type-caption text-text-secondary">{ar.pluginName}</span>
          </div>
          <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{ar.name}</h1>
          {ar.bio && <p className="line-clamp-3 max-w-2xl type-footnote text-text-secondary">{ar.bio}</p>}
          <div className="mt-3 flex flex-wrap gap-2.5">
            {tracks.length > 0 && (
              <Button onClick={() => player.playOnlineTracks(server, tracks, 0)}>
                <Icon name="play" fill size={15} />
                {t("music.playAll")}
              </Button>
            )}
            {canFollow && (
              <Button
                variant="secondary"
                onClick={() => {
                  const next = !isFollowing;
                  setFollowingOverride(next);
                  fav.mutate(
                    { pluginId: ar.pluginId, kind: "artist", id: ar.id, favorite: next },
                    {
                      onError: (err) => {
                        setFollowingOverride(!next);
                        if (isUnauthenticated(err)) player.promptPlatformSignIn(server, ar.pluginId);
                      },
                    },
                  );
                }}
              >
                <Icon name={isFollowing ? "check" : "add"} size={15} />
                {isFollowing ? t("music.following") : t("music.follow")}
              </Button>
            )}
          </div>
        </div>
      </div>

      {tracks.length > 0 && albums.length > 0 && (
        <div role="tablist" className="inline-flex w-fit rounded-[10px] bg-fill p-0.5">
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "tracks"}
            onClick={() => setTab("tracks")}
            className={`rounded-[8px] px-4 py-1.5 type-callout font-semibold ${
              activeTab === "tracks" ? "bg-surface-overlay text-on-background shadow-level1" : "text-text-secondary"
            }`}
          >
            {t("music.topSongs")}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "albums"}
            onClick={() => setTab("albums")}
            className={`rounded-[8px] px-4 py-1.5 type-callout font-semibold ${
              activeTab === "albums" ? "bg-surface-overlay text-on-background shadow-level1" : "text-text-secondary"
            }`}
          >
            {t("music.albums")}
          </button>
        </div>
      )}

      {activeTab === "tracks" ? (
        <MusicTrackTable server={server} tracks={tracks} numbered />
      ) : (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
          {albums.map((alb) => (
            <AlbumCard key={`${alb.pluginId}:${alb.id}`} album={alb} />
          ))}
        </div>
      )}
    </div>
  );
}

// ============================================================================
// 7. Playlist Detail (/music/playlist/$pluginId/$playlistId)
// ============================================================================

export function MusicPlaylistScreen() {
  const { pluginId, playlistId } = useParams({ strict: false }) as { pluginId: string; playlistId: string };
  const navigate = useNavigate();
  const { server, pending } = useActiveMusicServer();
  const player = useMusicPlayer();
  const musicPrefs = usePrefs().music;
  const platforms = useMusicPlatformMap(server);
  const q = useOnlinePlaylist(server, pluginId, playlistId, discoverLanguage, !!server);
  const userLib = useOnlineUserLibrary(server, pluginId, discoverLanguage, !!server);
  const fav = useSetOnlineFavorite(server);
  const manage = useManageOnlinePlaylist(server);
  const archiveMut = useArchiveOnlineMusic(server);
  const [savedOverride, setSavedOverride] = useState<boolean>();
  const [archiveNotice, setArchiveNotice] = useState<string | null>(null);
  const [renaming, setRenaming] = useState(false);
  const [renameText, setRenameText] = useState("");
  const [confirmDelete, setConfirmDelete] = useState(false);

  if (pending || q.isPending) return <Loading />;
  if (!server || !q.data?.playlist) return <StatusView icon="playlists" title={t("music.searchPlaylists")} message={t("state.empty")} />;

  const pl = q.data.playlist;
  const tracks = q.data.tracks;
  const isSaved = savedOverride ?? pl.saved;
  const ownedEntry = (userLib.data?.myPlaylists ?? []).find((p) => p.pluginId === pl.pluginId && p.id === pl.id);
  const isMine = pl.mine || !!ownedEntry;
  const isFixed = pl.fixed || !!ownedEntry?.fixed;
  const plat = platforms.get(pl.pluginId);
  const canSave = !isMine && !!plat?.supportsSavePlaylist;
  const canManage = isMine && !isFixed && !!plat?.supportsManagePlaylists;

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <div className="flex flex-col items-start gap-6 sm:flex-row sm:items-end">
        <Artwork
          src={sizedMusicCover(pl.imageUrl, 600)}
          alt={pl.name}
          icon="playlists"
          className="size-48 shrink-0 rounded-2xl shadow-level3 sm:size-52"
        />
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <div className="flex items-center gap-2">
            <span className="type-caption font-semibold text-accent-text uppercase">{t("music.searchPlaylists")}</span>
            <span className="rounded-full bg-fill px-2 py-0.5 type-caption text-text-secondary">{pl.pluginName}</span>
          </div>
          <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{pl.name}</h1>
          <div className="flex flex-wrap items-center gap-1.5 type-callout text-text-secondary">
            {pl.owner && <span className="font-medium text-on-background">{pl.owner}</span>}
            <span>· {t("music.songsCount", { count: tracks.length || pl.trackCount })}</span>
            {pl.playCount > 0n && <span>· {formatPlayCount(pl.playCount)}</span>}
          </div>
          {pl.description && <p className="mt-1 line-clamp-2 max-w-2xl type-footnote text-text-secondary">{pl.description}</p>}
          <div className="mt-3 flex flex-wrap gap-2.5">
            {tracks.length > 0 && (
              <>
                <Button onClick={() => player.playOnlineTracks(server, tracks, 0)}>
                  <Icon name="play" fill size={15} />
                  {t("music.playAll")}
                </Button>
                <Button
                  variant="secondary"
                  onClick={() => player.playOnlineTracks(server, [...tracks].sort(() => Math.random() - 0.5), 0)}
                >
                  <Icon name="shuffle" size={15} />
                  {t("music.shuffleAll")}
                </Button>
              </>
            )}
            {canSave && (
              <Button
                variant="secondary"
                onClick={() => {
                  const next = !isSaved;
                  setSavedOverride(next);
                  fav.mutate(
                    { pluginId: pl.pluginId, kind: "playlist", id: pl.id, favorite: next },
                    {
                      onError: (err) => {
                        setSavedOverride(!next);
                        if (isUnauthenticated(err)) player.promptPlatformSignIn(server, pl.pluginId);
                      },
                    },
                  );
                }}
              >
                <Icon name={isSaved ? "check" : "add"} size={15} />
                {isSaved ? t("music.saved") : t("music.save")}
              </Button>
            )}
            {tracks.some((tr) => !tr.localItemId) && (
              <Button
                variant="secondary"
                disabled={archiveMut.isPending}
                onClick={() => {
                  archiveMut.mutate(
                    {
                      kind: "playlist",
                      tracks: tracks.filter((tr) => !tr.localItemId),
                      title: pl.name,
                    },
                    {
                      onSuccess: (res) => {
                        setArchiveNotice(
                          res.statusMessage === "no_music_library"
                            ? t("music.archivedNoLibrary")
                            : res.queuedCount > 0
                              ? t("music.archivedQueued", { count: res.queuedCount })
                              : t("music.archivedAlreadyLocal"),
                        );
                        window.setTimeout(() => setArchiveNotice(null), 4500);
                      },
                    },
                  );
                }}
              >
                <Icon name="downloads" size={15} />
                {t("music.archiveToLibrary")}
              </Button>
            )}
            {canManage && (
              <>
                <Button
                  variant="secondary"
                  onClick={() => {
                    setRenameText(pl.name);
                    setRenaming(true);
                  }}
                >
                  {t("music.renamePlaylist")}
                </Button>
                <Button variant="plain" className="text-danger" onClick={() => setConfirmDelete(true)}>
                  {t("music.deletePlaylist")}
                </Button>
              </>
            )}
          </div>
          {archiveNotice && <p className="mt-1 type-footnote font-medium text-accent-text">{archiveNotice}</p>}
        </div>
      </div>

      <MusicTrackTable
        server={server}
        tracks={tracks}
        numbered
        removableFromPlaylist={canManage ? { pluginId: pl.pluginId, playlistId: pl.id } : undefined}
      />

      {renaming && (
        <Sheet title={t("music.renamePlaylist")} onClose={() => setRenaming(false)}>
          <form
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              const nextName = renameText.trim();
              if (!nextName || manage.isPending) return;
              manage.mutate(
                { pluginId: pl.pluginId, action: "rename", playlistId: pl.id, name: nextName },
                {
                  onSuccess: () => setRenaming(false),
                  onError: (err) => {
                    if (isUnauthenticated(err)) {
                      setRenaming(false);
                      player.promptPlatformSignIn(server, pl.pluginId);
                    }
                  },
                },
              );
            }}
          >
            <input
              type="text"
              value={renameText}
              onChange={(e) => setRenameText(e.target.value)}
              placeholder={t("music.playlistNamePlaceholder")}
              className={input}
              autoFocus
            />
            <div className="flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => setRenaming(false)}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={!renameText.trim() || manage.isPending}>
                {t("action.save")}
              </Button>
            </div>
          </form>
        </Sheet>
      )}

      {confirmDelete && (
        <Confirm
          title={t("music.deletePlaylist")}
          message={pl.name}
          action={t("action.delete")}
          busy={manage.isPending}
          onConfirm={() => {
            manage.mutate(
              { pluginId: pl.pluginId, action: "delete", playlistId: pl.id },
              {
                onSuccess: () => {
                  setConfirmDelete(false);
                  void navigate({ to: "/music" });
                },
                onError: (err) => {
                  setConfirmDelete(false);
                  if (isUnauthenticated(err)) player.promptPlatformSignIn(server, pl.pluginId);
                },
              },
            );
          }}
          onCancel={() => setConfirmDelete(false)}
        />
      )}
    </div>
  );
}

// ============================================================================
// 8. Generic Plugin Browse Channel (/music/browse/$pluginId/$page)
// ============================================================================

export function MusicBrowseScreen() {
  const { pluginId, page } = useParams({ strict: false }) as { pluginId: string; page: string };
  const { server, pending } = useActiveMusicServer();
  const player = useMusicPlayer();
  const q = useOnlineMusicBrowse(server, pluginId, page, discoverLanguage, !!server);

  if (pending || q.isPending) return <Loading />;
  if (!server || !q.data) return <StatusView icon="discover" title={t("music.exploreChannels")} message={t("state.empty")} />;

  const data = q.data;
  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <header className="flex flex-col items-start gap-5 sm:flex-row sm:items-end">
        {data.imageUrl && (
          <Artwork
            src={sizedMusicCover(data.imageUrl, 400)}
            alt={data.title}
            icon="discover"
            className="size-36 shrink-0 rounded-2xl shadow-level2"
          />
        )}
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{data.title || page}</h1>
          {data.subtitle && <p className="type-callout text-text-secondary">{data.subtitle}</p>}
          {data.description && <p className="max-w-2xl type-footnote text-text-secondary">{data.description}</p>}
        </div>
      </header>

      {data.sections.map((sec) => (
        <section key={sec.id} className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              {sec.title && sec.title !== data.title && <h2 className="type-title2">{sec.title}</h2>}
              {sec.subtitle && <p className="type-footnote text-text-secondary">{sec.subtitle}</p>}
            </div>
            <div className="flex items-center gap-2">
              {sec.morePage && (
                <Link
                  to="/music/browse/$pluginId/$page"
                  params={{ pluginId: sec.pluginId, page: sec.morePage }}
                  className="type-callout font-medium text-accent-text hover:underline"
                >
                  {t("music.browseMore")}
                </Link>
              )}
              {sec.tracks.length > 0 && (
                <Button variant="secondary" onClick={() => player.playOnlineTracks(server, sec.tracks, 0)}>
                  <Icon name="play" fill size={14} />
                  {t("music.playAll")}
                </Button>
              )}
            </div>
          </div>

          {sec.playlists.length > 0 && (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
              {sec.playlists.map((pl) => (
                <PlaylistCard key={`${pl.pluginId}:${pl.id}`} playlist={pl} />
              ))}
            </div>
          )}
          {sec.albums.length > 0 && (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
              {sec.albums.map((alb) => (
                <AlbumCard key={`${alb.pluginId}:${alb.id}`} album={alb} />
              ))}
            </div>
          )}
          {sec.artists.length > 0 && (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-5 lg:grid-cols-6">
              {sec.artists.map((ar) => (
                <ArtistCard key={`${ar.pluginId}:${ar.id}`} artist={ar} />
              ))}
            </div>
          )}
          {sec.stations.length > 0 && (
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {sec.stations.map((st) => (
                <StationCard key={`${st.pluginId}:${st.id}`} server={server} station={st} />
              ))}
            </div>
          )}
          {sec.links.length > 0 && (
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
              {sec.links.map((ln) => (
                <ChannelLinkCard key={`${ln.pluginId}:${ln.page}`} link={ln} />
              ))}
            </div>
          )}
          {sec.tracks.length > 0 && <MusicTrackTable server={server} tracks={sec.tracks} numbered />}
          {sec.playlists.length === 0 &&
            sec.albums.length === 0 &&
            sec.artists.length === 0 &&
            sec.stations.length === 0 &&
            sec.links.length === 0 &&
            sec.tracks.length === 0 &&
            sec.emptyMessage && (
              <p className="rounded-2xl bg-surface p-8 text-center type-callout text-text-secondary">{sec.emptyMessage}</p>
            )}
        </section>
      ))}
    </div>
  );
}

// ============================================================================
// Shared Visual Cards & Track Table
// ============================================================================

function SectionHeading({ section }: { section: OnlineMusicSection }) {
  return (
    <div className="flex items-center justify-between gap-2">
      <div className="flex items-center gap-2.5">
        <h2 className="type-title2">{section.title}</h2>
        <span className="rounded-full bg-fill px-2.5 py-0.5 type-caption text-text-secondary">{section.pluginName}</span>
      </div>
      {section.morePage && (
        <Link
          to="/music/browse/$pluginId/$page"
          params={{ pluginId: section.pluginId, page: section.morePage }}
          className="type-callout font-medium text-accent-text hover:underline"
        >
          {t("music.browseMore")}
        </Link>
      )}
    </div>
  );
}

function ChannelLinkCard({ link }: { link: OnlineMusicLink }) {
  return (
    <Link
      to="/music/browse/$pluginId/$page"
      params={{ pluginId: link.pluginId, page: link.page }}
      className="group relative flex items-center gap-3.5 overflow-hidden rounded-2xl border border-border/70 bg-surface p-3.5 transition hover:border-accent/40 hover:bg-fill/60"
    >
      <Artwork
        src={sizedMusicCover(link.imageUrl, 150)}
        alt={link.title}
        icon="discover"
        className="size-12 shrink-0 rounded-xl shadow-level1"
      />
      <div className="min-w-0 flex-1">
        <div className="truncate type-callout font-semibold group-hover:text-accent-text">{link.title}</div>
        {link.subtitle && <div className="mt-0.5 line-clamp-1 type-caption text-text-secondary">{link.subtitle}</div>}
      </div>
      <Icon name="forward" size={16} className="shrink-0 text-text-tertiary group-hover:text-accent-text" />
    </Link>
  );
}

function PlaylistCard({ playlist }: { playlist: OnlineMusicPlaylist }) {
  return (
    <Link
      to="/music/playlist/$pluginId/$playlistId"
      params={{ pluginId: playlist.pluginId, playlistId: playlist.id }}
      className="group flex flex-col gap-2"
    >
      <div className="relative aspect-square overflow-hidden rounded-2xl bg-fill shadow-level1 transition-transform duration-300 group-hover:-translate-y-0.5 group-hover:shadow-level2">
        <Artwork src={sizedMusicCover(playlist.imageUrl, 300)} alt={playlist.name} icon="playlists" className="aspect-square w-full rounded-2xl" />
        {playlist.playCount > 0n && (
          <span className="absolute top-2 right-2 rounded-full bg-black/70 px-2 py-0.5 text-[11px] font-medium text-white">
            {formatPlayCount(playlist.playCount)}
          </span>
        )}
        <span className="absolute right-2.5 bottom-2.5 flex size-10 items-center justify-center rounded-full bg-accent text-on-accent opacity-0 shadow-level2 transition-opacity group-hover:opacity-100">
          <Icon name="play" fill size={18} />
        </span>
      </div>
      <div className="min-w-0">
        <div className="line-clamp-2 type-callout leading-snug font-semibold group-hover:text-accent-text">{playlist.name}</div>
        {playlist.owner && <div className="mt-0.5 truncate type-caption text-text-secondary">{playlist.owner}</div>}
      </div>
    </Link>
  );
}

function AlbumCard({ album }: { album: OnlineMusicAlbum }) {
  return (
    <Link
      to="/music/album/$pluginId/$albumId"
      params={{ pluginId: album.pluginId, albumId: album.id }}
      className="group flex flex-col gap-2"
    >
      <div className="relative aspect-square overflow-hidden rounded-2xl bg-fill shadow-level1 transition-transform duration-300 group-hover:-translate-y-0.5 group-hover:shadow-level2">
        <Artwork src={sizedMusicCover(album.imageUrl, 300)} alt={album.name} icon="music" className="aspect-square w-full rounded-2xl" />
        <span className="absolute right-2.5 bottom-2.5 flex size-10 items-center justify-center rounded-full bg-accent text-on-accent opacity-0 shadow-level2 transition-opacity group-hover:opacity-100">
          <Icon name="play" fill size={18} />
        </span>
      </div>
      <div className="min-w-0">
        <div className="truncate type-callout font-semibold group-hover:text-accent-text">{album.name}</div>
        <div className="truncate type-caption text-text-secondary">{album.artist || album.released || album.pluginName}</div>
      </div>
    </Link>
  );
}

function ArtistCard({ artist }: { artist: OnlineMusicArtist }) {
  return (
    <Link
      to="/music/artist/$pluginId/$artistId"
      params={{ pluginId: artist.pluginId, artistId: artist.id }}
      className="group flex flex-col items-center gap-2.5 rounded-2xl p-3 text-center transition hover:bg-fill/60"
    >
      <Artwork
        src={sizedMusicCover(artist.imageUrl, 300)}
        alt={artist.name}
        icon="profile"
        className="aspect-square w-full max-w-32 rounded-full shadow-level1 transition-transform duration-300 group-hover:scale-[1.03]"
      />
      <div className="w-full min-w-0">
        <div className="truncate type-callout font-semibold group-hover:text-accent-text">{artist.name}</div>
        <div className="truncate type-caption text-text-secondary">{artist.pluginName}</div>
      </div>
    </Link>
  );
}

function StationCard({ server, station }: { server: ServerEntry; station: OnlineMusicStation }) {
  const player = useMusicPlayer();
  const active = player.activeStation?.pluginId === station.pluginId && player.activeStation?.stationId === station.id;
  return (
    <button
      type="button"
      onClick={() => void player.startOnlineStation(server, station.pluginId, station.id, station.name)}
      className={`group flex items-center gap-4 rounded-2xl border p-3.5 text-left transition ${
        active
          ? "border-accent/50 bg-fill-selected shadow-level1"
          : "border-border/70 bg-surface hover:border-accent/35 hover:bg-fill/60"
      }`}
    >
      <div className="relative size-16 shrink-0 overflow-hidden rounded-xl bg-fill">
        <Artwork src={sizedMusicCover(station.imageUrl, 150)} alt={station.name} icon="audio" className="size-16 rounded-xl" />
        <span
          className={`absolute inset-0 flex items-center justify-center bg-black/40 text-white transition-opacity ${
            active ? "opacity-100" : "opacity-0 group-hover:opacity-100"
          }`}
        >
          <Icon name={active && player.playing ? "pause" : "play"} fill size={22} />
        </span>
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className={`truncate type-headline ${active ? "text-accent-text" : ""}`}>{station.name}</span>
        </div>
        {station.description && <div className="mt-0.5 line-clamp-1 type-footnote text-text-secondary">{station.description}</div>}
        <div className="mt-1 type-caption text-text-tertiary">{station.pluginName}</div>
      </div>
    </button>
  );
}

/** High-density interactive track table with batch liked check, Mavio + platform playlist add/remove, archive action, and local badge. */
export function MusicTrackTable({
  server,
  tracks,
  numbered = false,
  removableFromPlaylist,
}: {
  server: ServerEntry;
  tracks: OnlineMusicTrack[];
  numbered?: boolean;
  removableFromPlaylist?: { pluginId: string; playlistId: string };
}) {
  const player = useMusicPlayer();
  const musicPrefs = usePrefs().music;
  const platforms = useMusicPlatformMap(server);
  const fav = useSetOnlineFavorite(server);
  const manage = useManageOnlinePlaylist(server);
  const archiveMut = useArchiveOnlineMusic(server);
  const mavioPlaylistsQuery = usePlaylists(server);
  const mixedActions = useMixedPlaylistActions(server);
  const userLib = useOnlineUserLibrary(server, "", discoverLanguage, !!server);
  const [likedMap, setLikedMap] = useState<Record<string, boolean>>({});
  const [archivedKeys, setArchivedKeys] = useState<Record<string, string>>({});
  const [pickerTrack, setPickerTrack] = useState<OnlineMusicTrack | null>(null);
  const playableTracks = useMemo(() => tracks.filter((tr) => tr.kind !== "artist"), [tracks]);
  const mavioPlaylists = mavioPlaylistsQuery.data ?? [];

  const likeQueries = useMemo(
    () =>
      tracks
        .filter((tr) => !tr.liked && platforms.get(tr.pluginId)?.supportsLikeTrack && tr.externalId)
        .map((tr) => ({ pluginId: tr.pluginId, trackId: tr.externalId })),
    [platforms, tracks],
  );
  const checkedLiked = useCheckOnlineLiked(server, likeQueries, likeQueries.length > 0);
  const checkedMap = checkedLiked.data ?? {};

  const writablePlaylistsFor = (pluginId: string) =>
    (userLib.data?.myPlaylists ?? []).filter((pl) => pl.pluginId === pluginId && !pl.fixed);

  return (
    <>
      <div className="divide-y divide-border/50 overflow-hidden rounded-2xl border border-border/80 bg-surface">
        {tracks.map((tr, i) => {
          const trackItemId = onlineTrackId(tr);
          const isActive = isOnlineTrackId(player.current?.id) && player.current?.id === trackItemId;
          const playableIdx = playableTracks.indexOf(tr);
          const checkKey = `${tr.pluginId}:${tr.externalId}`;
          const liked = likedMap[trackItemId] ?? player.onlineMeta[trackItemId]?.liked ?? (tr.liked || !!checkedMap[checkKey]);
          const plat = platforms.get(tr.pluginId);
          const canLike = !!plat?.supportsLikeTrack;
          const hasWritablePlatform = !!plat?.supportsManagePlaylists && writablePlaylistsFor(tr.pluginId).length > 0;
          const canAddToPlaylist = mavioPlaylists.length > 0 || hasWritablePlatform;
          const isUnavailable = tr.unavailable && !tr.localItemId;
          // When cross-platform rescue is enabled, unavailable rows stay clickable so
          // ResolveOnlineTrack can rescue them from sibling platforms on click.
          const isBlocked = isUnavailable && !musicPrefs.crossPlatformRescue;
          const archivedMsg = archivedKeys[trackItemId];

          return (
            <div
              key={`${tr.pluginId}:${tr.externalIdKey}:${tr.externalId}:${i}`}
              className={`group flex items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-fill/65 ${
                isActive ? "bg-fill-selected/70" : ""
              } ${isBlocked ? "opacity-55" : isUnavailable ? "opacity-80" : ""}`}
            >
              {numbered && (
                <span className="w-6 shrink-0 text-right type-footnote font-semibold text-text-tertiary tabular-nums">
                  {i + 1}
                </span>
              )}
              <button
                type="button"
                disabled={isBlocked}
                onClick={() => {
                  if (playableIdx >= 0) player.playOnlineTracks(server, playableTracks, playableIdx);
                  else player.playOnlineTracks(server, [tr], 0);
                }}
                className="relative size-11 shrink-0 overflow-hidden rounded-lg bg-fill disabled:cursor-not-allowed"
                aria-label={t("player.play")}
              >
                <Artwork src={sizedMusicCover(tr.coverUrl, 100)} alt={tr.title} icon="music" className="size-11 rounded-lg" />
                {!isBlocked && (
                  <span
                    className={`absolute inset-0 flex items-center justify-center bg-black/45 text-white transition-opacity ${
                      isActive ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                    }`}
                  >
                    <Icon name={isActive && player.playing ? "pause" : "play"} fill size={17} />
                  </span>
                )}
              </button>

              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={isBlocked}
                    onClick={() => {
                      if (playableIdx >= 0) player.playOnlineTracks(server, playableTracks, playableIdx);
                      else player.playOnlineTracks(server, [tr], 0);
                    }}
                    className={`truncate text-left type-callout font-semibold hover:underline disabled:cursor-not-allowed disabled:no-underline ${
                      isActive ? "text-accent-text" : ""
                    }`}
                  >
                    {tr.title}
                  </button>
                  {tr.localItemId && (
                    <span className="shrink-0 rounded bg-accent/15 px-1.5 py-0.5 text-[10px] font-semibold text-accent-text">
                      {t("music.localLossless")}
                    </span>
                  )}
                  {archivedMsg && (
                    <span className="shrink-0 rounded bg-fill px-1.5 py-0.5 text-[10px] font-medium text-accent-text">
                      {archivedMsg}
                    </span>
                  )}
                  {isUnavailable && (
                    <span className="shrink-0 rounded bg-fill px-1.5 py-0.5 text-[10px] font-medium text-text-tertiary">
                      {t("music.unavailable")}
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-1 truncate type-footnote text-text-secondary">
                  {tr.artist &&
                    (tr.artistId ? (
                      <Link
                        to="/music/artist/$pluginId/$artistId"
                        params={{ pluginId: tr.pluginId, artistId: tr.artistId }}
                        className="truncate hover:text-on-background hover:underline"
                      >
                        {tr.artist}
                      </Link>
                    ) : (
                      <span className="truncate">{tr.artist}</span>
                    ))}
                  {tr.album && (
                    <>
                      <span className="opacity-50">·</span>
                      {tr.albumId ? (
                        <Link
                          to="/music/album/$pluginId/$albumId"
                          params={{ pluginId: tr.pluginId, albumId: tr.albumId }}
                          className="hidden truncate hover:text-on-background hover:underline sm:inline"
                        >
                          {tr.album}
                        </Link>
                      ) : (
                        <span className="hidden truncate sm:inline">{tr.album}</span>
                      )}
                    </>
                  )}
                </div>
              </div>

              {tr.durationMs > 0n && (
                <span className="hidden shrink-0 type-caption text-text-tertiary tabular-nums md:inline">
                  {formatTrackTime(Number(tr.durationMs))}
                </span>
              )}

              <span className="hidden shrink-0 rounded-full bg-fill px-2.5 py-0.5 type-caption text-text-secondary lg:inline-block">
                {tr.pluginName}
              </span>

              {!tr.localItemId && !archivedMsg && (
                <button
                  type="button"
                  disabled={archiveMut.isPending}
                  onClick={() => {
                    archiveMut.mutate(
                      { kind: "track", tracks: [tr], title: tr.title, artist: tr.artist },
                      {
                        onSuccess: (res) => {
                          const msg =
                            res.statusMessage === "no_music_library"
                              ? t("music.archivedNoLibrary")
                              : res.queuedCount > 0
                                ? t("music.archivedQueued", { count: res.queuedCount })
                                : t("music.archivedAlreadyLocal");
                          setArchivedKeys((m) => ({ ...m, [trackItemId]: msg }));
                        },
                      },
                    );
                  }}
                  aria-label={t("music.archiveToLibrary")}
                  title={t("music.archiveToLibrary")}
                  className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-tertiary opacity-0 transition hover:bg-fill hover:text-on-background group-hover:opacity-100"
                >
                  <Icon name="downloads" size={15} />
                </button>
              )}

              {canLike && (
                <button
                  type="button"
                  aria-label={liked ? t("music.unlike") : t("music.like")}
                  onClick={() => {
                    const next = !liked;
                    setLikedMap((m) => ({ ...m, [trackItemId]: next }));
                    fav.mutate(
                      { pluginId: tr.pluginId, kind: "track", id: tr.externalId, favorite: next },
                      {
                        onSuccess: () => {
                          if (next && prefs().music.autoArchiveLiked && !tr.localItemId) {
                            archiveMut.mutate({ kind: "track", tracks: [tr], title: tr.title, artist: tr.artist });
                          }
                        },
                        onError: (err) => {
                          setLikedMap((m) => ({ ...m, [trackItemId]: !next }));
                          if (isUnauthenticated(err)) player.promptPlatformSignIn(server, tr.pluginId);
                        },
                      },
                    );
                  }}
                  className={`flex size-8 shrink-0 items-center justify-center rounded-full transition hover:bg-fill ${
                    liked ? "text-danger" : "text-text-tertiary opacity-60 hover:opacity-100"
                  }`}
                >
                  <Icon name="favorite" fill={liked} size={15} />
                </button>
              )}

              {canAddToPlaylist && (
                <button
                  type="button"
                  onClick={() => setPickerTrack(tr)}
                  aria-label={t("music.addToPlaylist")}
                  title={t("music.addToPlaylist")}
                  className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-secondary opacity-70 hover:bg-fill hover:text-on-background hover:opacity-100"
                >
                  <Icon name="playlists" size={15} />
                </button>
              )}

              {removableFromPlaylist && removableFromPlaylist.pluginId === tr.pluginId && (
                <button
                  type="button"
                  onClick={() =>
                    manage.mutate(
                      {
                        pluginId: removableFromPlaylist.pluginId,
                        action: "remove_tracks",
                        playlistId: removableFromPlaylist.playlistId,
                        trackIds: [tr.externalId],
                      },
                      {
                        onError: (err) => {
                          if (isUnauthenticated(err)) player.promptPlatformSignIn(server, tr.pluginId);
                        },
                      },
                    )
                  }
                  aria-label={t("music.removeFromPlaylist")}
                  title={t("music.removeFromPlaylist")}
                  className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-tertiary opacity-0 transition hover:bg-fill hover:text-danger group-hover:opacity-100"
                >
                  <Icon name="close" size={14} />
                </button>
              )}

              <button
                type="button"
                disabled={isBlocked}
                onClick={() => player.enqueueOnline(server, [tr])}
                aria-label={t("music.queue")}
                title={t("music.queue")}
                className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background disabled:opacity-30"
              >
                <Icon name="add" size={16} />
              </button>
            </div>
          );
        })}
      </div>

      {pickerTrack && (
        <Sheet title={t("music.addToPlaylist")} onClose={() => setPickerTrack(null)}>
          <div className="flex flex-col gap-3">
            {mavioPlaylists.length > 0 && (
              <div className="flex flex-col gap-1">
                <div className="px-3 type-caption font-semibold text-text-tertiary uppercase">
                  {t("music.mavioPlaylists")}
                </div>
                {mavioPlaylists.map((pl) => (
                  <button
                    key={pl.id}
                    type="button"
                    disabled={mixedActions.add.isPending}
                    onClick={() => {
                      mixedActions.add.mutate(
                        {
                          playlistId: pl.id,
                          entries: [
                            {
                              onlineTrack: {
                                pluginId: pickerTrack.pluginId,
                                pluginName: pickerTrack.pluginName,
                                externalIdKey: pickerTrack.externalIdKey,
                                externalId: pickerTrack.externalId,
                                title: pickerTrack.title,
                                artist: pickerTrack.artist,
                                artistId: pickerTrack.artistId,
                                album: pickerTrack.album,
                                albumId: pickerTrack.albumId,
                                coverUrl: pickerTrack.coverUrl,
                                durationMs: pickerTrack.durationMs,
                              },
                            },
                          ],
                        },
                        { onSuccess: () => setPickerTrack(null) },
                      );
                    }}
                    className="flex items-center gap-3 rounded-xl px-3 py-2 text-left transition hover:bg-fill"
                  >
                    <div className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-accent/15 text-accent-text">
                      <Icon name="playlists" size={18} />
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="truncate type-callout font-semibold">{pl.name}</div>
                      <div className="truncate type-caption text-text-secondary">{t("music.mavioPlaylists")}</div>
                    </div>
                  </button>
                ))}
              </div>
            )}
            {writablePlaylistsFor(pickerTrack.pluginId).length > 0 && (
              <div className="flex flex-col gap-1">
                <div className="px-3 type-caption font-semibold text-text-tertiary uppercase">
                  {pickerTrack.pluginName}
                </div>
                {writablePlaylistsFor(pickerTrack.pluginId).map((pl) => (
                  <button
                    key={`${pl.pluginId}:${pl.id}`}
                    type="button"
                    disabled={manage.isPending}
                    onClick={() => {
                      manage.mutate(
                        {
                          pluginId: pl.pluginId,
                          action: "add_tracks",
                          playlistId: pl.id,
                          trackIds: [pickerTrack.externalId],
                        },
                        {
                          onSuccess: () => setPickerTrack(null),
                          onError: (err) => {
                            setPickerTrack(null);
                            if (isUnauthenticated(err)) player.promptPlatformSignIn(server, pl.pluginId);
                          },
                        },
                      );
                    }}
                    className="flex items-center gap-3 rounded-xl px-3 py-2 text-left transition hover:bg-fill"
                  >
                    <Artwork src={sizedMusicCover(pl.imageUrl, 80)} alt={pl.name} icon="playlists" className="size-10 shrink-0 rounded-lg" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate type-callout font-semibold">{pl.name}</div>
                      <div className="truncate type-caption text-text-secondary">{pl.pluginName}</div>
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>
        </Sheet>
      )}
    </>
  );
}

/** Reusable local/cloud music track table with Add-to-Mavio-Playlist picker and Song Radio. */
export function LocalMusicTrackList({
  server,
  tracks,
  numbered = false,
}: {
  server: ServerEntry;
  tracks: Item[];
  numbered?: boolean;
}) {
  const player = useMusicPlayer();
  const qc = useQueryClient();
  const userDataMut = useUserData(server);
  const mavioPlaylistsQuery = usePlaylists(server);
  const mixedActions = useMixedPlaylistActions(server);
  const [pickerItem, setPickerItem] = useState<Item | null>(null);
  const [favOverrides, setFavOverrides] = useState<Record<string, boolean>>({});
  const mavioPlaylists = mavioPlaylistsQuery.data ?? [];

  return (
    <>
      <div className="divide-y divide-border/50 overflow-hidden rounded-2xl border border-border/80 bg-surface">
        {tracks.map((tr, i) => {
          const isActive = player.current?.id === tr.id;
          const isFav = favOverrides[tr.id] ?? !!tr.userData?.favorite;
          const img = artwork(server, tr, ImageKind.PRIMARY, 96);
          const artistText = (tr.artists.length ? tr.artists : tr.albumArtists).join(", ");
          return (
            <div
              key={`${tr.id}-${i}`}
              className={`group flex items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-fill/65 ${
                isActive ? "bg-fill-selected/70" : ""
              }`}
            >
              {numbered && (
                <span className="w-6 shrink-0 text-right type-footnote font-semibold text-text-tertiary tabular-nums">
                  {i + 1}
                </span>
              )}
              <button
                type="button"
                onClick={() => player.playTracks(server, tracks, i)}
                className="relative size-11 shrink-0 overflow-hidden rounded-lg bg-fill"
                aria-label={t("player.play")}
              >
                <Artwork src={img?.url} alt={tr.name} icon="music" className="size-11 rounded-lg" />
                <span
                  className={`absolute inset-0 flex items-center justify-center bg-black/45 text-white transition-opacity ${
                    isActive ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                  }`}
                >
                  <Icon name={isActive && player.playing ? "pause" : "play"} fill size={17} />
                </span>
              </button>
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => player.playTracks(server, tracks, i)}
                    className={`truncate text-left type-callout font-semibold hover:underline ${
                      isActive ? "text-accent-text" : ""
                    }`}
                  >
                    {tr.name}
                  </button>
                  <span className="shrink-0 rounded bg-accent/15 px-1.5 py-0.5 text-[10px] font-semibold text-accent-text">
                    {t("music.localLossless")}
                  </span>
                </div>
                <div className="flex items-center gap-1 truncate type-footnote text-text-secondary">
                  {artistText && <span className="truncate">{artistText}</span>}
                  {tr.albumName && (
                    <>
                      {artistText && <span className="opacity-50">·</span>}
                      <span className="hidden truncate sm:inline">{tr.albumName}</span>
                    </>
                  )}
                </div>
              </div>
              {tr.runtime && (
                <span className="hidden shrink-0 type-caption text-text-tertiary tabular-nums md:inline">
                  {formatTrackTime(durationMs(tr.runtime))}
                </span>
              )}
              <button
                type="button"
                aria-label={isFav ? t("music.unlike") : t("music.like")}
                title={isFav ? t("music.unlike") : t("music.like")}
                onClick={() => {
                  const next = !isFav;
                  setFavOverrides((m) => ({ ...m, [tr.id]: next }));
                  userDataMut.mutate(
                    { itemId: tr.id, favorite: next },
                    {
                      onSuccess: () => {
                        void qc.invalidateQueries({ queryKey: ["server", server.id, "music-liked-local"] });
                      },
                      onError: () => {
                        setFavOverrides((m) => ({ ...m, [tr.id]: !next }));
                      },
                    },
                  );
                }}
                className={`flex size-8 shrink-0 items-center justify-center rounded-full transition hover:bg-fill ${
                  isFav ? "text-danger" : "text-text-tertiary opacity-60 hover:opacity-100"
                }`}
              >
                <Icon name="favorite" fill={isFav} size={15} />
              </button>
              <button
                type="button"
                onClick={() => void player.startSongRadio(server, tr)}
                aria-label={t("music.songRadio")}
                title={t("music.songRadio")}
                className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-tertiary opacity-0 transition hover:bg-fill hover:text-on-background group-hover:opacity-100"
              >
                <Icon name="discover" size={15} />
              </button>
              {mavioPlaylists.length > 0 && (
                <button
                  type="button"
                  onClick={() => setPickerItem(tr)}
                  aria-label={t("music.addToMavioPlaylist")}
                  title={t("music.addToMavioPlaylist")}
                  className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-secondary opacity-70 hover:bg-fill hover:text-on-background hover:opacity-100"
                >
                  <Icon name="playlists" size={15} />
                </button>
              )}
              <button
                type="button"
                onClick={() => player.enqueue(server, [tr])}
                aria-label={t("music.queue")}
                title={t("music.queue")}
                className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background"
              >
                <Icon name="add" size={16} />
              </button>
            </div>
          );
        })}
      </div>

      {pickerItem && (
        <Sheet title={t("music.addToMavioPlaylist")} onClose={() => setPickerItem(null)}>
          <div className="flex flex-col gap-1.5">
            {mavioPlaylists.map((pl) => (
              <button
                key={pl.id}
                type="button"
                disabled={mixedActions.add.isPending}
                onClick={() => {
                  mixedActions.add.mutate(
                    { playlistId: pl.id, entries: [{ itemId: pickerItem.id }] },
                    { onSuccess: () => setPickerItem(null) },
                  );
                }}
                className="flex items-center gap-3 rounded-xl px-3 py-2 text-left transition hover:bg-fill"
              >
                <div className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-accent/15 text-accent-text">
                  <Icon name="playlists" size={18} />
                </div>
                <div className="min-w-0 flex-1">
                  <div className="truncate type-callout font-semibold">{pl.name}</div>
                  <div className="truncate type-caption text-text-secondary">{t("music.mavioPlaylists")}</div>
                </div>
              </button>
            ))}
          </div>
        </Sheet>
      )}
    </>
  );
}

// ============================================================================
// 9. Mavio Cross-Source Mixed Playlist (/music/mavio-playlist/$playlistId)
// ============================================================================

export function MavioMixedPlaylistScreen() {
  const { playlistId } = useParams({ strict: false }) as { playlistId: string };
  const navigate = useNavigate();
  const { server, pending } = useActiveMusicServer();
  const servers = useServersStore();
  const qc = useQueryClient();
  const player = useMusicPlayer();
  const playlistsQuery = usePlaylists(server);
  const entriesQuery = useMixedPlaylistEntries(server, playlistId, !!server && !!playlistId);
  const mixedActions = useMixedPlaylistActions(server);
  const archiveMut = useArchiveOnlineMusic(server);

  const [renaming, setRenaming] = useState(false);
  const [renameText, setRenameText] = useState("");
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [busyMut, setBusyMut] = useState(false);
  const [archiveNotice, setArchiveNotice] = useState<string | null>(null);

  if (pending || (entriesQuery.isPending && !entriesQuery.data)) return <Loading />;
  if (!server) return <StatusView icon="playlists" title={t("music.mavioPlaylists")} message={t("state.empty")} />;

  const playlist = (playlistsQuery.data ?? []).find((p) => p.id === playlistId);
  const entries = entriesQuery.data?.entries ?? [];
  const name = playlist?.name || t("music.mavioPlaylists");
  const unarchivedOnline = entries
    .map((e) => e.onlineTrack)
    .filter((tr): tr is OnlineMusicTrack => !!tr && !tr.localItemId);

  const leadCover = (() => {
    const first = entries[0];
    if (!first) return undefined;
    if (first.item) return artwork(server, first.item, ImageKind.PRIMARY, 400)?.url;
    return sizedMusicCover(first.onlineTrack?.coverUrl, 400);
  })();

  const validEntries = entries.filter((e) => !!e.item || !!e.onlineTrack);
  const mixedPlayable = validEntries.map((e) => ({ item: e.item, onlineTrack: e.onlineTrack }));

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <div className="flex flex-col items-start gap-6 sm:flex-row sm:items-end">
        <Artwork
          src={leadCover}
          alt={name}
          icon="playlists"
          className="size-48 shrink-0 rounded-2xl shadow-level3 sm:size-52"
        />
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <div className="flex items-center gap-2">
            <span className="type-caption font-semibold text-accent-text uppercase">{t("music.mavioPlaylists")}</span>
          </div>
          <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{name}</h1>
          <p className="type-callout text-text-secondary">
            {t("music.songsCount", { count: entries.length })} · {t("music.mixedPlaylistHint")}
          </p>
          <div className="mt-3 flex flex-wrap gap-2.5">
            {mixedPlayable.length > 0 && (
              <>
                <Button onClick={() => player.playMixedTracks(server, mixedPlayable, 0)}>
                  <Icon name="play" fill size={15} />
                  {t("music.playAll")}
                </Button>
                <Button
                  variant="secondary"
                  onClick={() =>
                    player.playMixedTracks(
                      server,
                      [...mixedPlayable].sort(() => Math.random() - 0.5),
                      0,
                    )
                  }
                >
                  <Icon name="shuffle" size={15} />
                  {t("music.shuffleAll")}
                </Button>
              </>
            )}
            {unarchivedOnline.length > 0 && (
              <Button
                variant="secondary"
                disabled={archiveMut.isPending}
                onClick={() => {
                  archiveMut.mutate(
                    { kind: "playlist", tracks: unarchivedOnline, title: name },
                    {
                      onSuccess: (res) => {
                        setArchiveNotice(
                          res.statusMessage === "no_music_library"
                            ? t("music.archivedNoLibrary")
                            : res.queuedCount > 0
                              ? t("music.archivedQueued", { count: res.queuedCount })
                              : t("music.archivedAlreadyLocal"),
                        );
                        window.setTimeout(() => setArchiveNotice(null), 4500);
                      },
                    },
                  );
                }}
              >
                <Icon name="downloads" size={15} />
                {t("music.archiveToLibrary")}
              </Button>
            )}
            <Button
              variant="secondary"
              onClick={() => {
                setRenameText(name);
                setRenaming(true);
              }}
            >
              {t("music.renamePlaylist")}
            </Button>
            <Button variant="plain" className="text-danger" onClick={() => setConfirmDelete(true)}>
              {t("music.deletePlaylist")}
            </Button>
          </div>
          {archiveNotice && <p className="mt-1 type-footnote font-medium text-accent-text">{archiveNotice}</p>}
        </div>
      </div>

      {validEntries.length === 0 ? (
        <div className="rounded-2xl border border-border/60 bg-surface p-10 text-center type-callout text-text-secondary">
          {t("music.mixedPlaylistHint")}
        </div>
      ) : (
        <div className="divide-y divide-border/50 overflow-hidden rounded-2xl border border-border/80 bg-surface">
          {validEntries.map((entry, idx) => {
            const local = entry.item;
            const online = entry.onlineTrack;
            const title = local?.name || online?.title || "";
            const artist = local
              ? (local.artists.length ? local.artists : local.albumArtists).join(", ")
              : online?.artist || "";
            const album = local?.albumName || online?.album || "";
            const cover = local
              ? artwork(server, local, ImageKind.PRIMARY, 96)?.url
              : sizedMusicCover(online?.coverUrl, 96);
            const durMs = local?.runtime ? durationMs(local.runtime) : Number(online?.durationMs ?? 0n);
            const active = local
              ? player.current?.id === local.id
              : !!online && player.current?.id === onlineTrackId(online);

            return (
              <div
                key={entry.id || `entry-${idx}`}
                className={`group flex items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-fill/65 ${
                  active ? "bg-fill-selected/70" : ""
                }`}
              >
                <span className="w-6 shrink-0 text-right type-footnote font-semibold text-text-tertiary tabular-nums">
                  {idx + 1}
                </span>
                <button
                  type="button"
                  onClick={() => player.playMixedTracks(server, mixedPlayable, idx)}
                  className="relative size-11 shrink-0 overflow-hidden rounded-lg bg-fill"
                  aria-label={t("player.play")}
                >
                  <Artwork src={cover} alt={title} icon="music" className="size-11 rounded-lg" />
                  <span
                    className={`absolute inset-0 flex items-center justify-center bg-black/45 text-white transition-opacity ${
                      active ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                    }`}
                  >
                    <Icon name={active && player.playing ? "pause" : "play"} fill size={17} />
                  </span>
                </button>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => player.playMixedTracks(server, mixedPlayable, idx)}
                      className={`truncate text-left type-callout font-semibold hover:underline ${
                        active ? "text-accent-text" : ""
                      }`}
                    >
                      {title}
                    </button>
                    {(local || online?.localItemId) && (
                      <span className="shrink-0 rounded bg-accent/15 px-1.5 py-0.5 text-[10px] font-semibold text-accent-text">
                        {t("music.localLossless")}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-1 truncate type-footnote text-text-secondary">
                    {artist && <span className="truncate">{artist}</span>}
                    {album && (
                      <>
                        {artist && <span className="opacity-50">·</span>}
                        <span className="hidden truncate sm:inline">{album}</span>
                      </>
                    )}
                  </div>
                </div>
                {durMs > 0 && (
                  <span className="hidden shrink-0 type-caption text-text-tertiary tabular-nums md:inline">
                    {formatTrackTime(durMs)}
                  </span>
                )}
                <span className="hidden shrink-0 rounded-full bg-fill px-2.5 py-0.5 type-caption text-text-secondary lg:inline-block">
                  {local ? t("music.sourceLocal") : online?.pluginName || ""}
                </span>
                {entry.id && !entry.id.startsWith("legacy:") && (
                  <button
                    type="button"
                    onClick={() => mixedActions.remove.mutate({ playlistId, entryIds: [entry.id] })}
                    aria-label={t("music.removeFromPlaylist")}
                    title={t("music.removeFromPlaylist")}
                    className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-tertiary opacity-0 transition hover:bg-fill hover:text-danger group-hover:opacity-100"
                  >
                    <Icon name="close" size={14} />
                  </button>
                )}
              </div>
            );
          })}
        </div>
      )}

      {renaming && (
        <Sheet title={t("music.renamePlaylist")} onClose={() => setRenaming(false)}>
          <form
            className="flex flex-col gap-4"
            onSubmit={async (e) => {
              e.preventDefault();
              const nextName = renameText.trim();
              if (!nextName || busyMut) return;
              setBusyMut(true);
              try {
                await servers.client(PlaylistService, server).updatePlaylist({ id: playlistId, name: nextName });
                await qc.invalidateQueries({ queryKey: ["server", server.id, "playlists"] });
                setRenaming(false);
              } finally {
                setBusyMut(false);
              }
            }}
          >
            <input
              type="text"
              value={renameText}
              onChange={(e) => setRenameText(e.target.value)}
              placeholder={t("music.playlistNamePlaceholder")}
              className={input}
              autoFocus
            />
            <div className="flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => setRenaming(false)}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={!renameText.trim() || busyMut}>
                {t("action.save")}
              </Button>
            </div>
          </form>
        </Sheet>
      )}

      {confirmDelete && (
        <Confirm
          title={t("music.deletePlaylist")}
          message={name}
          action={t("action.delete")}
          busy={busyMut}
          onConfirm={async () => {
            setBusyMut(true);
            try {
              await servers.client(PlaylistService, server).deletePlaylist({ id: playlistId });
              await qc.invalidateQueries({ queryKey: ["server", server.id, "playlists"] });
              setConfirmDelete(false);
              void navigate({ to: "/music" });
            } finally {
              setBusyMut(false);
            }
          }}
          onCancel={() => setConfirmDelete(false)}
        />
      )}
    </div>
  );
}

// Export cards so unified /music/library can render saved streaming albums/playlists alongside local items.
export { AlbumCard, PlaylistCard, Shelf };

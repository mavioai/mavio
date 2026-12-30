// Music Discover, Charts & Radio, and Browse screens.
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

import { Confirm, Sheet } from "../../controls/dialog.tsx";
import { input } from "../../controls/styles.ts";
import { discoverLanguage, t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { isOnlineTrackId, onlineTrackId, useMusicPlayer } from "../../music/music-context.tsx";
import { prefs, usePrefs } from "../../prefs.ts";
import { Artwork, Button, ItemCard, Loading, Shelf, StatusView } from "../../ui.tsx";
import { UnifiedSearchTrackTable } from "./unified-search-table.tsx";
import { AlbumCard, ArtistCard, ChannelLinkCard, formatPlayCount, PlaylistCard, SectionHeading, StationCard, useActiveMusicServer, useMusicPlatformMap } from "./shared.tsx";
import { MusicTrackTable } from "./track-tables.tsx";
import { MusicVideoGrid } from "./videos-screen.tsx";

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
  const videoSections = sections.filter((s) => (s.kind === "music_videos" || s.videos.length > 0) && s.videos.length > 0);
  const stationSections = sections.filter((s) => s.kind === "stations" && s.stations.length > 0);
  const linkSections = sections.filter((s) => s.kind === "links" && s.links.length > 0);
  const trackSections = sections.filter((s) => s.kind === "tracks" && s.tracks.length > 0);
  const catalogs = (catalogsQuery.data?.catalogs ?? []).filter((c) => !pluginFilter || c.pluginId === pluginFilter);

  return (
    <div className="flex flex-col gap-8 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      {/* Header & platform scope pills */}
      <header className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="type-title1">{t("music.tabExplore")}</h1>
        <div className="flex flex-wrap items-center gap-2">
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
          <button
            type="button"
            onClick={() => player.setDrawerTab(player.drawerTab === "queue" ? "none" : "queue")}
            className={`inline-flex min-h-8 items-center gap-1.5 rounded-full px-3.5 py-1.5 type-footnote font-semibold transition-colors ${
              player.jam
                ? "bg-accent/18 text-accent-text hover:bg-accent/25"
                : "bg-fill text-on-background hover:bg-fill-selected"
            }`}
          >
            <Icon name="music" size={14} />
            <span>{player.jam ? `Jam · ${player.jam.code}` : "Jam"}</span>
          </button>
        </div>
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

      {/* Music Videos Shelves (16:9) */}
      {videoSections.map((sec) => (
        <section key={sec.id} className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <SectionHeading section={sec} />
            <Link to="/music/videos" className="type-callout font-medium text-accent-text hover:underline">
              {t("music.videos")}
            </Link>
          </div>
          <MusicVideoGrid server={server} videos={sec.videos.slice(0, 8)} />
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


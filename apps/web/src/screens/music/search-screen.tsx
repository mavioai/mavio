// Cross-platform and local Music Search screen.
import { create } from "@bufbuild/protobuf";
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
import {
  type OnlineMusicAlbum,
  type OnlineMusicArtist,
  type OnlineMusicLink,
  type OnlineMusicPlatform,
  type OnlineMusicPlaylist,
  type OnlineMusicSection,
  type OnlineMusicStation,
  type OnlineMusicTrack,
  type OnlineMusicVideo,
  OnlineMusicVideoSchema,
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
import { AlbumCard, ArtistCard, PlaylistCard, useActiveMusicServer } from "./shared.tsx";
import { LocalMusicTrackList, MusicTrackTable } from "./track-tables.tsx";
import { MusicVideoGrid } from "./videos-screen.tsx";

// ============================================================================
// 3. Multi-kind Music Search (/music/search)
// ============================================================================

export function MusicSearchScreen() {
  const { server, libraryIds, mvLibraryIds, pending } = useActiveMusicServer();
  const allLocalLibIds = useMemo(() => [...libraryIds, ...mvLibraryIds], [libraryIds, mvLibraryIds]);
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
  const wantLocal = allLocalLibIds.length > 0 && (pluginFilter === "" || pluginFilter === "local");
  const wantOnline = pluginFilter !== "local";

  const localKinds = useMemo(() => {
    if (kind === "tracks") return [ItemKind.TRACK];
    if (kind === "albums") return [ItemKind.MUSIC_ALBUM];
    if (kind === "artists") return [ItemKind.MUSIC_ARTIST];
    if (kind === "videos") return [ItemKind.MUSIC_VIDEO];
    if (kind === "playlists") return [] as ItemKind[];
    return [ItemKind.TRACK, ItemKind.MUSIC_ALBUM, ItemKind.MUSIC_ARTIST, ItemKind.MUSIC_VIDEO];
  }, [kind]);

  const localRes = useQuery({
    queryKey: ["server", server?.id ?? "", "music-search-local", allLocalLibIds.join(","), debounced, localKinds.join(",")],
    queryFn: async () =>
      (
        await servers.client(ItemService, server!).listItems({
          libraryIds: allLocalLibIds,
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
    { id: "videos", label: t("music.tabVideos") },
    { id: "artists", label: t("music.searchArtists") },
    { id: "albums", label: t("music.searchAlbums") },
    { id: "playlists", label: t("music.searchPlaylists") },
  ];
  const kinds = allowedKinds ? allKinds.filter((k) => allowedKinds.has(k.id)) : allKinds;

  const localItems = wantLocal ? (localRes.data ?? []) : [];
  const localTracks = localItems.filter((it) => it.kind === ItemKind.TRACK);
  const localAlbums = localItems.filter((it) => it.kind === ItemKind.MUSIC_ALBUM);
  const localArtists = localItems.filter((it) => it.kind === ItemKind.MUSIC_ARTIST);
  const localMusicVideos: OnlineMusicVideo[] = localItems
    .filter((it) => it.kind === ItemKind.MUSIC_VIDEO)
    .map((it) => {
      const dur = it.runtime ? durationMs(it.runtime) : 0;
      const artist = (it.artists.length ? it.artists : it.albumArtists).join(", ");
      return create(OnlineMusicVideoSchema, {
        pluginId: "local",
        pluginName: t("music.mvLocal"),
        mvId: it.id,
        localItemId: it.id,
        title: it.name,
        artist,
        coverUrl: artwork(server, it, ImageKind.PRIMARY, 640)?.url ?? "",
        durationMs: dur > 0 ? BigInt(dur) : 0n,
        year: it.productionYear,
        videoKind: dur >= 15 * 60 * 1000 ? "concert" : "mv",
      });
    });
  const localVideoIdSet = new Set(localMusicVideos.map((v) => v.localItemId));
  const localTrackIdSet = new Set(localTracks.map((tr) => tr.id));

  const rawOnlineTracks = wantOnline ? (res.data?.tracks ?? []) : [];
  const tracks =
    pluginFilter === ""
      ? rawOnlineTracks.filter((tr) => !tr.localItemId || !localTrackIdSet.has(tr.localItemId))
      : rawOnlineTracks;
  const artists = wantOnline ? (res.data?.artists ?? []) : [];
  const albums = wantOnline ? (res.data?.albums ?? []) : [];
  const playlists = wantOnline ? (res.data?.playlists ?? []) : [];
  const onlineVideos = wantOnline ? (res.data?.videos ?? []) : [];
  const videos = [
    ...localMusicVideos,
    ...onlineVideos.filter((v) => !v.localItemId || !localVideoIdSet.has(v.localItemId)),
  ];
  const isSearching = (wantOnline && res.isPending) || (wantLocal && localKinds.length > 0 && localRes.isPending);
  const totalCount =
    localTracks.length +
    localAlbums.length +
    localArtists.length +
    tracks.length +
    artists.length +
    albums.length +
    playlists.length +
    videos.length;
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
          {(platforms.length > 0 || allLocalLibIds.length > 0) && (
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
              {allLocalLibIds.length > 0 && (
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

      {/* Music Videos */}
      {videos.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.videos")}</h2>
          <MusicVideoGrid server={server} videos={videos} />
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


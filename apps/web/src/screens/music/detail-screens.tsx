// Music Liked Songs, Album, Artist, Online Playlist, and Mavio Mixed Playlist screens.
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
import { AlbumCard, formatPlayCount, PlaylistCard, useActiveMusicServer, useMusicPlatformMap } from "./shared.tsx";
import { LocalMusicTrackList, MusicTrackTable } from "./track-tables.tsx";
import { MusicVideoGrid } from "./videos-screen.tsx";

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
  const [tab, setTab] = useState<"tracks" | "albums" | "videos">("tracks");

  if (pending || q.isPending) return <Loading />;
  if (!server || !q.data?.artist) return <StatusView icon="music" title={t("music.searchArtists")} message={t("state.empty")} />;

  const ar = q.data.artist;
  const tracks = q.data.tracks;
  const albums = q.data.albums;
  const videos = q.data.videos ?? [];
  const isFollowing = followingOverride ?? ar.following;
  const canFollow = !!platforms.get(ar.pluginId)?.supportsFollowArtist;
  const activeTab =
    tab === "videos" && videos.length > 0
      ? "videos"
      : tab === "albums" && albums.length > 0
        ? "albums"
        : tracks.length > 0
          ? "tracks"
          : albums.length > 0
            ? "albums"
            : "videos";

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

      {(tracks.length > 0 ? 1 : 0) + (albums.length > 0 ? 1 : 0) + (videos.length > 0 ? 1 : 0) > 1 && (
        <div role="tablist" className="inline-flex w-fit rounded-[10px] bg-fill p-0.5">
          {tracks.length > 0 && (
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
          )}
          {albums.length > 0 && (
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
          )}
          {videos.length > 0 && (
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === "videos"}
              onClick={() => setTab("videos")}
              className={`rounded-[8px] px-4 py-1.5 type-callout font-semibold ${
                activeTab === "videos" ? "bg-surface-overlay text-on-background shadow-level1" : "text-text-secondary"
              }`}
            >
              {t("music.videos")}
            </button>
          )}
        </div>
      )}

      {activeTab === "tracks" ? (
        <MusicTrackTable server={server} tracks={tracks} numbered />
      ) : activeTab === "videos" ? (
        <MusicVideoGrid server={server} videos={videos} />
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

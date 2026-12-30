// Shared hooks and card primitives for dedicated Music Space screens.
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

/** Returns the active music server and its local Music & Music Video library IDs. */
export function useActiveMusicServer(): { server?: ServerEntry; libraryIds: string[]; mvLibraryIds: string[]; pending: boolean } {
  const online = useMusicDiscovery(discoverLanguage);
  const libraries = useLibraries();
  const localEntry = libraries.find((s) =>
    s.libraries.some((l) => l.kind === LibraryKind.MUSIC || l.kind === LibraryKind.MUSIC_VIDEOS),
  );
  const server = online.server ?? localEntry?.server;
  const serverEntry = server ? libraries.find((s) => s.server.id === server.id) : undefined;
  const libraryIds = useMemo(
    () => (serverEntry?.libraries ?? []).filter((l) => l.kind === LibraryKind.MUSIC).map((l) => l.id),
    [serverEntry],
  );
  const mvLibraryIds = useMemo(
    () => (serverEntry?.libraries ?? []).filter((l) => l.kind === LibraryKind.MUSIC_VIDEOS).map((l) => l.id),
    [serverEntry],
  );
  return { server, libraryIds, mvLibraryIds, pending: online.pending && !localEntry };
}

/** Shared self-declared platform capability map (backed by cached GetOnlineMusicHome). */
export function useMusicPlatformMap(server: ServerEntry | undefined): Map<string, OnlineMusicPlatform> {
  const home = useOnlineMusicHome(server, "", discoverLanguage, !!server);
  return useMemo(() => {
    const m = new Map<string, OnlineMusicPlatform>();
    for (const p of home.data?.platforms ?? []) m.set(p.pluginId, p);
    return m;
  }, [home.data?.platforms]);
}

export function formatPlayCount(n: bigint | number): string {
  const num = Number(n);
  if (!Number.isFinite(num) || num <= 0) return "";
  if (num >= 100_000_000) return `${(num / 100_000_000).toFixed(1)}亿`;
  if (num >= 10_000) return `${(num / 10_000).toFixed(1)}万`;
  return String(num);
}



export function SectionHeading({ section }: { section: OnlineMusicSection }) {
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

export function ChannelLinkCard({ link }: { link: OnlineMusicLink }) {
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

export function PlaylistCard({ playlist }: { playlist: OnlineMusicPlaylist }) {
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

export function AlbumCard({ album }: { album: OnlineMusicAlbum }) {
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

export function ArtistCard({ artist }: { artist: OnlineMusicArtist }) {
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

export function StationCard({ server, station }: { server: ServerEntry; station: OnlineMusicStation }) {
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


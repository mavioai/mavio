// Music services (docs/music.md): personal music shelf, track audio analysis,
// sonic radio/bridge/similarity, Flows, smart playlists, listening statistics,
// and server-persisted cross-device play queues.
import { durationFromMs } from "@bufbuild/protobuf/wkt";
import { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import {
  type SmartRuleGroup,
  SmartPlaylistService,
} from "@mavio/proto/mavio/library/v1/playlist_pb";
import {
  FlowService,
  type MusicCatalog,
  MusicDiscoverService,
  MusicLibraryScope,
  MusicLibraryService,
  MusicStatsService,
} from "@mavio/proto/mavio/music/v1/music_pb";
import { PlayQueueService, RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import { libraryStaleTime, serverKey, useServersStore, useSignedIn } from "./hooks.ts";
import type { ServerEntry } from "./servers.ts";

/**
 * Resolves a dynamic `{size}` cover URL template returned by music plugins
 * (QQ Music `T002R{size}x{size}M000`, NetEase `?param={size}y{size}`, Apple
 * `{size}x{size}bb`) to an appropriate pixel size for the target UI slot.
 *
 * QQ Music (`y.gtimg.cn`) only serves discrete buckets (150, 300, 500, 800),
 * so requests targeting `y.gtimg.cn` are snapped to the smallest bucket >= size.
 */
export function sizedMusicCover(url: string | undefined, size: number): string | undefined {
  if (!url) return undefined;
  if (!url.includes("{size}") && !url.includes("%7Bsize%7D")) return url;
  const clamped = Math.max(32, Math.round(size));
  let resolved = clamped;
  if (url.includes("y.gtimg.cn")) {
    const buckets = [150, 300, 500, 800];
    resolved = buckets.find((b) => b >= clamped) ?? 800;
  }
  const s = String(resolved);
  return url.replaceAll("{size}", s).replaceAll("%7Bsize%7D", s);
}

/** Computes linear gain multiplier for EBU R128 loudness normalization, clamped to [-12 dB, +12 dB]. */
export function loudnessGainLinear(lufs: number | undefined, targetLufs = -14): number {
  if (lufs === undefined || !Number.isFinite(lufs) || lufs === 0) return 1;
  const deltaDb = Math.max(-12, Math.min(12, targetLufs - lufs));
  return Math.pow(10, deltaDb / 20);
}

/** Decodes packed uint8 waveform peaks (0..255) into normalized [0..1] bars. */
export function decodeWaveformPeaks(peaks: Uint8Array | undefined): number[] {
  if (!peaks || peaks.length === 0) return [];
  const out = new Array<number>(peaks.length);
  for (let i = 0; i < peaks.length; i++) {
    out[i] = Math.max(0.04, (peaks[i] ?? 0) / 255);
  }
  return out;
}

/** Formats milliseconds as m:ss or h:mm:ss for track durations. */
export function formatTrackTime(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "0:00";
  const totalSec = Math.floor(ms / 1000);
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  const ss = s < 10 ? `0${s}` : String(s);
  if (h > 0) {
    const mm = m < 10 ? `0${m}` : String(m);
    return `${h}:${mm}:${ss}`;
  }
  return `${m}:${ss}`;
}

/** Server-persisted play queue for the caller (cross-device resume). */
export function useServerPlayQueue(server: ServerEntry | undefined, deviceId = "", enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "play-queue", deviceId) : ["play-queue", "none"],
    queryFn: async () => (await servers.client(PlayQueueService, server!).getPlayQueue({ deviceId })).queue ?? null,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

/** Mutations for persisting or clearing the server play queue. */
export function usePlayQueueActions(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return {
    save: useMutation({
      mutationFn: async (v: {
        deviceId?: string;
        itemIds: string[];
        currentIndex: number;
        positionMs: number;
        shuffle: boolean;
        repeatMode: RepeatMode;
      }) => {
        if (!server) return undefined;
        return (
          await servers.client(PlayQueueService, server).savePlayQueue({
            deviceId: v.deviceId ?? "",
            itemIds: v.itemIds,
            currentIndex: v.currentIndex,
            position: durationFromMs(Math.max(0, Math.round(v.positionMs))),
            shuffle: v.shuffle,
            repeatMode: v.repeatMode,
          })
        ).queue;
      },
      onSuccess: () => {
        if (server) void qc.invalidateQueries({ queryKey: serverKey(server.id, "play-queue") });
      },
    }),
    clear: useMutation({
      mutationFn: async (deviceId?: string) => {
        if (!server) return;
        await servers.client(PlayQueueService, server).clearPlayQueue({ deviceId: deviceId ?? "" });
      },
      onSuccess: () => {
        if (server) void qc.invalidateQueries({ queryKey: serverKey(server.id, "play-queue") });
      },
    }),
  };
}

/** The caller's personal music library entries ("My Library") and current scope preference. */
export function useMyMusicLibrary(server: ServerEntry | undefined, kind: ItemKind = ItemKind.UNSPECIFIED, limit = 200, offset = 0, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "my-library", kind, limit, offset) : ["music", "none"],
    queryFn: () => servers.client(MusicLibraryService, server!).getMyMusicLibrary({ kind, limit, offset }),
    enabled: !!server?.token && enabled,
    staleTime: libraryStaleTime,
  });
}

/** Acoustic analysis (LUFS, BPM, musical key, fade points, waveform) for a track. */
export function useTrackAnalysis(server: ServerEntry | undefined, itemId: string | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server && itemId ? serverKey(server.id, "music", "analysis", itemId) : ["music", "analysis", "none"],
    queryFn: async () => (await servers.client(MusicLibraryService, server!).getTrackAnalysis({ itemId: itemId! })).analysis ?? null,
    enabled: !!server?.token && !!itemId && enabled,
    staleTime: 10 * 60_000,
    retry: false,
  });
}

/** Endless radio seeded from a single track. */
export function useSongRadio(server: ServerEntry | undefined, seedItemId: string | undefined, limit = 25, enabled = false) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server && seedItemId ? serverKey(server.id, "music", "radio", seedItemId, limit) : ["music", "radio", "none"],
    queryFn: async () => (await servers.client(MusicLibraryService, server!).getSongRadio({ seedItemId: seedItemId!, limit })).tracks,
    enabled: !!server?.token && !!seedItemId && enabled,
    staleTime: 5 * 60_000,
  });
}

/** Geodesic transition playlist bridging two tracks. */
export function useBridgeTwoSongs(
  server: ServerEntry | undefined,
  startItemId: string | undefined,
  endItemId: string | undefined,
  steps = 8,
  enabled = false,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "bridge", startItemId ?? "", endItemId ?? "", steps) : ["music", "bridge", "none"],
    queryFn: async () =>
      (await servers.client(MusicLibraryService, server!).bridgeTwoSongs({ startItemId: startItemId!, endItemId: endItemId!, steps })).tracks,
    enabled: !!server?.token && !!startItemId && !!endItemId && startItemId !== endItemId && enabled,
    staleTime: 5 * 60_000,
  });
}

/** Tracks acoustically similar to a seed track ("Find Similar By Ear"). */
export function useFindSimilarByEar(server: ServerEntry | undefined, seedItemId: string | undefined, limit = 20, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server && seedItemId ? serverKey(server.id, "music", "similar-by-ear", seedItemId, limit) : ["music", "similar-by-ear", "none"],
    queryFn: async () => (await servers.client(MusicLibraryService, server!).findSimilarByEar({ seedItemId: seedItemId!, limit })).tracks,
    enabled: !!server?.token && !!seedItemId && enabled,
    staleTime: 5 * 60_000,
  });
}

/** Personal music shelf mutations, scope toggle, and Picard-style library management preview/apply/undo. */
export function useMusicLibraryActions(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const refresh = () => {
    if (server) void qc.invalidateQueries({ queryKey: serverKey(server.id, "music") });
  };
  return {
    add: useMutation({
      mutationFn: (v: { itemId: string; pinned?: boolean }) =>
        servers.client(MusicLibraryService, server!).addToMyMusicLibrary({ itemId: v.itemId, pinned: !!v.pinned }),
      onSuccess: refresh,
    }),
    remove: useMutation({
      mutationFn: (itemId: string) => servers.client(MusicLibraryService, server!).removeFromMyMusicLibrary({ itemId }),
      onSuccess: refresh,
    }),
    setScope: useMutation({
      mutationFn: (scope: MusicLibraryScope) => servers.client(MusicLibraryService, server!).setMusicLibraryScope({ scope }),
      onSuccess: refresh,
    }),
    fetchSongRadio: useMutation({
      mutationFn: async (v: { seedItemId: string; limit?: number }) =>
        (await servers.client(MusicLibraryService, server!).getSongRadio({ seedItemId: v.seedItemId, limit: v.limit ?? 25 })).tracks,
    }),
    previewManage: useMutation({
      mutationFn: (v: { itemIds: string[]; writeTags: boolean; organizeFiles: boolean }) =>
        servers.client(MusicLibraryService, server!).previewLibraryManagement(v),
    }),
    applyManage: useMutation({
      mutationFn: (planId: string) => servers.client(MusicLibraryService, server!).applyLibraryManagement({ planId }),
      onSuccess: refresh,
    }),
    undoManage: useMutation({
      mutationFn: (undoId: string) => servers.client(MusicLibraryService, server!).undoLibraryManagement({ undoId }),
      onSuccess: refresh,
    }),
  };
}

/** Smart playlist creation, updating, Navidrome .nsp import, and evaluation. */
export function useSmartPlaylistActions(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const refresh = () => {
    if (server) void qc.invalidateQueries({ queryKey: serverKey(server.id, "playlists") });
  };
  return {
    create: useMutation({
      mutationFn: async (v: { name: string; rules: SmartRuleGroup }) =>
        (await servers.client(SmartPlaylistService, server!).createSmartPlaylist(v)).playlist,
      onSuccess: refresh,
    }),
    update: useMutation({
      mutationFn: async (v: { id: string; name: string; rules: SmartRuleGroup }) =>
        (await servers.client(SmartPlaylistService, server!).updateSmartPlaylist(v)).playlist,
      onSuccess: refresh,
    }),
    importNsp: useMutation({
      mutationFn: (v: { name: string; nspJson: string }) =>
        servers.client(SmartPlaylistService, server!).importNavidromeSmartPlaylist(v),
      onSuccess: refresh,
    }),
    evaluate: useMutation({
      mutationFn: (v: { id?: string; rules?: SmartRuleGroup; limit?: number }) =>
        servers.client(SmartPlaylistService, server!).evaluateSmartPlaylist({
          id: v.id ?? "",
          rules: v.rules,
          limit: v.limit ?? 100,
        }),
    }),
  };
}

/** Active discovery Flows for the caller. */
export function useFlows(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "flows") : ["music", "flows", "none"],
    queryFn: async () => (await servers.client(FlowService, server!).listFlows({})).flows,
    enabled: !!server?.token && enabled,
    staleTime: libraryStaleTime,
  });
}

/** Flow lifecycle mutations: create, update, delete, rotate now, and promote track. */
export function useFlowActions(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const refresh = () => {
    if (server) {
      void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "flows") });
      void qc.invalidateQueries({ queryKey: serverKey(server.id, "playlists") });
    }
  };
  return {
    create: useMutation({
      mutationFn: async (v: {
        libraryId?: string;
        name: string;
        seedKind: string;
        seedValue: string;
        targetCount?: number;
        rotateEveryHours?: number;
        downloadBudgetMb?: number;
      }) =>
        (
          await servers.client(FlowService, server!).createFlow({
            libraryId: v.libraryId ?? "",
            name: v.name,
            seedKind: v.seedKind,
            seedValue: v.seedValue,
            targetCount: v.targetCount ?? 25,
            rotateEveryHours: v.rotateEveryHours ?? 168,
            downloadBudgetMb: v.downloadBudgetMb ?? 0,
          })
        ).flow,
      onSuccess: refresh,
    }),
    update: useMutation({
      mutationFn: async (v: {
        id: string;
        name: string;
        seedKind: string;
        seedValue: string;
        targetCount: number;
        rotateEveryHours: number;
        downloadBudgetMb: number;
        enabled: boolean;
      }) => (await servers.client(FlowService, server!).updateFlow(v)).flow,
      onSuccess: refresh,
    }),
    remove: useMutation({
      mutationFn: (id: string) => servers.client(FlowService, server!).deleteFlow({ id }),
      onSuccess: refresh,
    }),
    rotateNow: useMutation({
      mutationFn: (id: string) => servers.client(FlowService, server!).rotateFlowNow({ id }),
      onSuccess: refresh,
    }),
    promoteTrack: useMutation({
      mutationFn: (v: { flowId: string; itemId: string }) => servers.client(FlowService, server!).promoteFlowTrack(v),
      onSuccess: refresh,
    }),
  };
}

/** Listening statistics: total plays, listening time, top tracks, On Repeat, top artists, and recent plays. */
export function useMusicStats(server: ServerEntry | undefined, days = 30, limit = 20, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "stats", days, limit) : ["music", "stats", "none"],
    queryFn: () => servers.client(MusicStatsService, server!).getMusicStats({ days, limit }),
    enabled: !!server?.token && enabled,
    staleTime: 60_000,
  });
}

/** Acoustic taste profile and Sound Groups. */
export function useTasteProfile(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "taste") : ["music", "taste", "none"],
    queryFn: () => servers.client(MusicStatsService, server!).getTasteProfile({}),
    enabled: !!server?.token && enabled,
    staleTime: 5 * 60_000,
  });
}

/** Listening event recording, taste profile rebuild, and Spotify/CSV history import. */
export function useMusicStatsActions(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return {
    recordPlay: useMutation({
      mutationFn: (v: { itemId: string; durationMs: number; completed: boolean; source?: string }) =>
        servers.client(MusicStatsService, server!).recordPlayEvent({
          itemId: v.itemId,
          durationPlayed: durationFromMs(Math.max(0, Math.round(v.durationMs))),
          completed: v.completed,
          source: v.source ?? "web",
        }),
      onSuccess: () => {
        if (server) void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "stats") });
      },
    }),
    rebuildTaste: useMutation({
      mutationFn: () => servers.client(MusicStatsService, server!).rebuildTasteProfile({}),
      onSuccess: () => {
        if (server) void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "taste") });
      },
    }),
    importHistory: useMutation({
      mutationFn: (v: { format: string; payload: Uint8Array }) =>
        servers.client(MusicStatsService, server!).importListeningHistory(v),
      onSuccess: () => {
        if (server) void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "stats") });
      },
    }),
  };
}

/**
 * Online music discovery across signed-in servers: returns the first server
 * that has active music plugins along with its online charts/catalogs.
 */
export function useMusicDiscovery(language: string): {
  server?: ServerEntry;
  available: boolean;
  catalogs: MusicCatalog[];
  pending: boolean;
} {
  const servers = useServersStore();
  const list = useSignedIn();
  return useQueries({
    queries: list.map((s) => ({
      queryKey: serverKey(s.id, "music", "discover", "catalogs", language),
      queryFn: () => servers.client(MusicDiscoverService, s).listMusicCatalogs({ language }),
      staleTime: 10 * 60_000,
      retry: false,
    })),
    combine: (results) => {
      for (const [i, r] of results.entries()) {
        if (r.data?.available) {
          return {
            server: list[i],
            available: true,
            catalogs: r.data.catalogs,
            pending: false,
          };
        }
      }
      return {
        server: undefined,
        available: false,
        catalogs: [],
        pending: results.some((r) => r.isPending),
      };
    },
  });
}

/** Online music charts/catalogs published by a specific server's music plugins. */
export function useMusicCatalogs(server: ServerEntry | undefined, language: string, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "discover", "catalogs", language) : ["music", "discover", "catalogs", "none"],
    queryFn: () => servers.client(MusicDiscoverService, server!).listMusicCatalogs({ language }),
    enabled: !!server?.token && enabled,
    staleTime: 10 * 60_000,
    retry: false,
  });
}

/** Tracks in one online music chart/catalog. */
export function useBrowseMusicCatalog(
  server: ServerEntry | undefined,
  pluginId: string,
  catalogId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && pluginId && catalogId
        ? serverKey(server.id, "music", "discover", "browse", pluginId, catalogId, language)
        : ["music", "discover", "browse", "none"],
    queryFn: () =>
      servers.client(MusicDiscoverService, server!).browseMusicCatalog({
        pluginId,
        catalogId,
        language,
        page: 1,
      }),
    enabled: !!server?.token && !!pluginId && !!catalogId && enabled,
    staleTime: 10 * 60_000,
    retry: false,
  });
}

/** Live online music search fanned out across active music plugins. */
export function useSearchOnlineMusic(
  server: ServerEntry | undefined,
  query: string,
  pluginId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  const q = query.trim();
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "music", "discover", "search", pluginId, q, language)
      : ["music", "discover", "search", "none"],
    queryFn: () =>
      servers.client(MusicDiscoverService, server!).searchOnlineMusic({
        query: q,
        pluginId,
        language,
      }),
    enabled: !!server?.token && q.length > 0 && enabled,
    staleTime: 2 * 60_000,
    retry: false,
  });
}

/** Structured streaming music Discover home (daily picks, playlists, new albums, stations). */
export function useOnlineMusicHome(
  server: ServerEntry | undefined,
  pluginId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "music", "discover", "home", pluginId, language)
      : ["music", "discover", "home", "none"],
    queryFn: () => servers.client(MusicDiscoverService, server!).getOnlineMusicHome({ pluginId, language }),
    enabled: !!server?.token && enabled,
    staleTime: 5 * 60_000,
    retry: false,
  });
}

/** Multi-kind streaming search across tracks, albums, artists, and playlists. */
export function useSearchOnlineMusicRich(
  server: ServerEntry | undefined,
  query: string,
  kind: string,
  pluginId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  const q = query.trim();
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "music", "discover", "search-rich", pluginId, kind, q, language)
      : ["music", "discover", "search-rich", "none"],
    queryFn: () =>
      servers.client(MusicDiscoverService, server!).searchOnlineMusicRich({
        query: q,
        kind,
        pluginId,
        limit: 25,
        language,
      }),
    enabled: !!server?.token && q.length > 0 && enabled,
    staleTime: 2 * 60_000,
    retry: false,
  });
}

/** Online album details and tracklist. */
export function useOnlineAlbum(
  server: ServerEntry | undefined,
  pluginId: string,
  albumId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && pluginId && albumId
        ? serverKey(server.id, "music", "discover", "album", pluginId, albumId, language)
        : ["music", "discover", "album", "none"],
    queryFn: () => servers.client(MusicDiscoverService, server!).getOnlineAlbum({ pluginId, albumId, language }),
    enabled: !!server?.token && !!pluginId && !!albumId && enabled,
    staleTime: 10 * 60_000,
    retry: false,
  });
}

/** Online artist profile, top songs, and albums. */
export function useOnlineArtist(
  server: ServerEntry | undefined,
  pluginId: string,
  artistId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && pluginId && artistId
        ? serverKey(server.id, "music", "discover", "artist", pluginId, artistId, language)
        : ["music", "discover", "artist", "none"],
    queryFn: () => servers.client(MusicDiscoverService, server!).getOnlineArtist({ pluginId, artistId, language }),
    enabled: !!server?.token && !!pluginId && !!artistId && enabled,
    staleTime: 10 * 60_000,
    retry: false,
  });
}

/** Online playlist metadata and tracks. */
export function useOnlinePlaylist(
  server: ServerEntry | undefined,
  pluginId: string,
  playlistId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && pluginId && playlistId
        ? serverKey(server.id, "music", "discover", "playlist", pluginId, playlistId, language)
        : ["music", "discover", "playlist", "none"],
    queryFn: () => servers.client(MusicDiscoverService, server!).getOnlinePlaylist({ pluginId, playlistId, language }),
    enabled: !!server?.token && !!pluginId && !!playlistId && enabled,
    staleTime: 5 * 60_000,
    retry: false,
  });
}

/** User's synced liked songs, playlists, and saved albums from linked music accounts. */
export function useOnlineUserLibrary(
  server: ServerEntry | undefined,
  pluginId: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "music", "discover", "user-library", pluginId, language)
      : ["music", "discover", "user-library", "none"],
    queryFn: () => servers.client(MusicDiscoverService, server!).getOnlineUserLibrary({ pluginId, language }),
    enabled: !!server?.token && enabled,
    staleTime: 3 * 60_000,
    retry: false,
  });
}

/** Hot and recent comments for a streaming or local/cloud track (pluginId="auto" searches by title+artist). */
export function useOnlineTrackComments(
  server: ServerEntry | undefined,
  pluginId: string,
  trackId: string,
  enabled = true,
  title = "",
  artist = "",
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && pluginId && trackId
        ? serverKey(server.id, "music", "discover", "comments", pluginId, trackId, title, artist)
        : ["music", "discover", "comments", "none"],
    queryFn: () =>
      servers.client(MusicDiscoverService, server!).getOnlineTrackComments({
        pluginId,
        trackId,
        offset: 0,
        limit: 30,
        title,
        artist,
      }),
    enabled: !!server?.token && !!pluginId && !!trackId && enabled,
    staleTime: 5 * 60_000,
    retry: false,
  });
}

/** Bidirectional like/save/follow mutation for online tracks, albums, artists, and playlists. */
export function useSetOnlineFavorite(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { pluginId: string; kind: "track" | "album" | "artist" | "playlist"; id: string; favorite: boolean }) =>
      servers.client(MusicDiscoverService, server!).setOnlineFavorite(v),
    onSuccess: () => {
      if (server) {
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "discover", "user-library") });
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "discover", "liked-check") });
      }
    },
  });
}

/** Plugin-defined generic browse channel page (/music/browse/:pluginId/:page). */
export function useOnlineMusicBrowse(
  server: ServerEntry | undefined,
  pluginId: string,
  page: string,
  language: string,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && pluginId && page
        ? serverKey(server.id, "music", "discover", "browse-page", pluginId, page, language)
        : ["music", "discover", "browse-page", "none"],
    queryFn: () => servers.client(MusicDiscoverService, server!).getOnlineMusicBrowse({ pluginId, page, language }),
    enabled: !!server?.token && !!pluginId && !!page && enabled,
    staleTime: 5 * 60_000,
    retry: false,
  });
}

/** Batch-checks liked status for a visible list of online tracks across platforms. */
export function useCheckOnlineLiked(
  server: ServerEntry | undefined,
  tracks: Array<{ pluginId: string; trackId: string }>,
  enabled = true,
) {
  const servers = useServersStore();
  const key = tracks
    .map((t) => `${t.pluginId}:${t.trackId}`)
    .sort()
    .join(",");
  return useQuery({
    queryKey: server && key ? serverKey(server.id, "music", "discover", "liked-check", key) : ["music", "discover", "liked-check", "none"],
    queryFn: async () =>
      (
        await servers.client(MusicDiscoverService, server!).checkOnlineLiked({
          tracks: tracks.map((t) => ({ pluginId: t.pluginId, trackId: t.trackId })),
        })
      ).liked,
    enabled: !!server?.token && tracks.length > 0 && enabled,
    staleTime: 2 * 60_000,
    retry: false,
  });
}

/** Create, rename, delete, or add/remove tracks in a user's streaming platform playlist. */
export function useManageOnlinePlaylist(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: {
      pluginId: string;
      action: "create" | "rename" | "delete" | "add_tracks" | "remove_tracks";
      playlistId?: string;
      name?: string;
      trackIds?: string[];
    }) =>
      servers.client(MusicDiscoverService, server!).manageOnlinePlaylist({
        pluginId: v.pluginId,
        action: v.action,
        playlistId: v.playlistId ?? "",
        name: v.name ?? "",
        trackIds: v.trackIds ?? [],
      }),
    onSuccess: () => {
      if (server) {
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "discover", "user-library") });
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "discover", "playlist") });
      }
    },
  });
}

/** Post a new comment on a streaming track. */
export function usePostOnlineComment(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { pluginId: string; trackId: string; text: string }) =>
      servers.client(MusicDiscoverService, server!).postOnlineComment(v),
    onSuccess: (_data, vars) => {
      if (server) {
        void qc.invalidateQueries({
          queryKey: serverKey(server.id, "music", "discover", "comments", vars.pluginId, vars.trackId),
        });
      }
    },
  });
}

/** Like or unlike a comment on a streaming track. */
export function useLikeOnlineComment(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { pluginId: string; trackId: string; commentId: string; like: boolean }) =>
      servers.client(MusicDiscoverService, server!).likeOnlineComment(v),
    onSuccess: (_data, vars) => {
      if (server) {
        void qc.invalidateQueries({
          queryKey: serverKey(server.id, "music", "discover", "comments", vars.pluginId, vars.trackId),
        });
      }
    },
  });
}

/** Discovers every available local, cloud, and streaming source version for a track. */
export function useTrackSources(
  server: ServerEntry | undefined,
  params: {
    itemId?: string;
    pluginId?: string;
    externalId?: string;
    title: string;
    artist: string;
    album?: string;
    durationMs?: number;
  },
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && (params.itemId || params.title)
        ? serverKey(server.id, "music", "sources", params.itemId ?? "", params.pluginId ?? "", params.externalId ?? "", params.title, params.artist)
        : ["music", "sources", "none"],
    queryFn: () =>
      servers.client(MusicDiscoverService, server!).listTrackSources({
        itemId: params.itemId ?? "",
        pluginId: params.pluginId ?? "",
        externalId: params.externalId ?? "",
        title: params.title,
        artist: params.artist,
        album: params.album ?? "",
        durationMs: BigInt(Math.max(0, Math.round(params.durationMs ?? 0))),
      }),
    enabled: !!server?.token && !!(params.itemId || params.title) && enabled,
    staleTime: 3 * 60_000,
    retry: false,
  });
}

/** Queues online tracks, albums, or playlists for background archival into the local Music library. */
export function useArchiveOnlineMusic(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: {
      kind: "track" | "album" | "playlist";
      tracks: Array<{
        pluginId: string;
        pluginName?: string;
        externalIdKey: string;
        externalId: string;
        title: string;
        artist?: string;
        album?: string;
        coverUrl?: string;
        durationMs?: bigint;
      }>;
      title?: string;
      artist?: string;
      libraryId?: string;
    }) =>
      servers.client(MusicDiscoverService, server!).archiveOnlineMusic({
        kind: v.kind,
        tracks: v.tracks.map((tr) => ({
          pluginId: tr.pluginId,
          pluginName: tr.pluginName ?? "",
          externalIdKey: tr.externalIdKey,
          externalId: tr.externalId,
          title: tr.title,
          artist: tr.artist ?? "",
          album: tr.album ?? "",
          coverUrl: tr.coverUrl ?? "",
          durationMs: tr.durationMs ?? 0n,
          kind: "track",
        })),
        title: v.title ?? "",
        artist: v.artist ?? "",
        libraryId: v.libraryId ?? "",
      }),
    onSuccess: () => {
      if (server) {
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "my-library") });
      }
    },
  });
}

/** Lists cross-source (local + streaming) entries inside a Mavio playlist. */
export function useMixedPlaylistEntries(
  server: ServerEntry | undefined,
  playlistId: string | undefined,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey:
      server && playlistId
        ? serverKey(server.id, "music", "mixed-playlist", playlistId)
        : ["music", "mixed-playlist", "none"],
    queryFn: () =>
      servers.client(MusicLibraryService, server!).listMixedPlaylistEntries({
        playlistId: playlistId!,
      }),
    enabled: !!server?.token && !!playlistId && enabled,
    staleTime: 60_000,
    retry: false,
  });
}

/** Adds or removes local and streaming entries inside a Mavio cross-source playlist. */
export function useMixedPlaylistActions(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const invalidate = (playlistId: string) => {
    if (!server) return;
    void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "mixed-playlist", playlistId) });
    void qc.invalidateQueries({ queryKey: serverKey(server.id, "playlists") });
  };
  const add = useMutation({
    mutationFn: (v: {
      playlistId: string;
      entries: Array<{
        itemId?: string;
        onlineTrack?: {
          pluginId: string;
          pluginName?: string;
          externalIdKey: string;
          externalId: string;
          title: string;
          artist?: string;
          artistId?: string;
          album?: string;
          albumId?: string;
          coverUrl?: string;
          durationMs?: bigint;
        };
      }>;
    }) =>
      servers.client(MusicLibraryService, server!).addMixedPlaylistEntries({
        playlistId: v.playlistId,
        entries: v.entries.map((e) => ({
          itemId: e.itemId ?? "",
          onlineTrack: e.onlineTrack
            ? {
                pluginId: e.onlineTrack.pluginId,
                pluginName: e.onlineTrack.pluginName ?? "",
                externalIdKey: e.onlineTrack.externalIdKey,
                externalId: e.onlineTrack.externalId,
                title: e.onlineTrack.title,
                artist: e.onlineTrack.artist ?? "",
                artistId: e.onlineTrack.artistId ?? "",
                album: e.onlineTrack.album ?? "",
                albumId: e.onlineTrack.albumId ?? "",
                coverUrl: e.onlineTrack.coverUrl ?? "",
                durationMs: e.onlineTrack.durationMs ?? 0n,
                kind: "track",
              }
            : undefined,
        })),
      }),
    onSuccess: (_d, vars) => invalidate(vars.playlistId),
  });
  const remove = useMutation({
    mutationFn: (v: { playlistId: string; entryIds: string[] }) =>
      servers.client(MusicLibraryService, server!).removeMixedPlaylistEntries(v),
    onSuccess: (_d, vars) => invalidate(vars.playlistId),
  });
  return { add, remove };
}

/** Reads the caller's server-synced music routing and archival preferences. */
export function useMusicPreferences(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "preferences") : ["music", "preferences", "none"],
    queryFn: async () => (await servers.client(MusicLibraryService, server!).getMusicPreferences({})).preferences,
    enabled: !!server?.token && enabled,
    staleTime: 5 * 60_000,
    retry: false,
  });
}

/** Persists the caller's server-synced music preferences across devices. */
export function useUpdateMusicPreferences(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: {
      sourcePriority: string;
      crossPlatformRescue: boolean;
      autoArchiveLiked: boolean;
      archiveLibraryId: string;
    }) =>
      servers.client(MusicLibraryService, server!).updateMusicPreferences({
        preferences: v,
      }),
    onSuccess: () => {
      if (server) {
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "preferences") });
      }
    },
  });
}

/** Lists recent music.archive background jobs; auto-refreshes while active jobs exist. */
export function useArchiveJobs(server: ServerEntry | undefined, limit = 25, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "music", "archive-jobs", limit) : ["music", "archive-jobs", "none"],
    queryFn: async () => (await servers.client(MusicDiscoverService, server!).listArchiveJobs({ limit })).jobs,
    enabled: !!server?.token && enabled,
    staleTime: 10_000,
    refetchInterval: (q) => {
      const jobs = q.state.data ?? [];
      return jobs.some((j) => j.state === "pending" || j.state === "running") ? 4_000 : false;
    },
    retry: false,
  });
}

/** Retries a failed music.archive job immediately. */
export function useRetryArchiveJob(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (jobId: string) => servers.client(MusicDiscoverService, server!).retryArchiveJob({ jobId }),
    onSuccess: () => {
      if (server) {
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "music", "archive-jobs") });
      }
    },
  });
}

/** Lists local/cloud and streaming Music Videos (featured, artist-scoped, or search). */
export function useOnlineMusicVideos(
  server: ServerEntry | undefined,
  opts: {
    pluginId?: string;
    artistId?: string;
    trackId?: string;
    title?: string;
    artist?: string;
    browseKind?: string;
    offset?: number;
    limit?: number;
    language?: string;
  } = {},
  enabled = true,
) {
  const servers = useServersStore();
  const pluginId = opts.pluginId ?? "";
  const artistId = opts.artistId ?? "";
  const trackId = opts.trackId ?? "";
  const title = opts.title ?? "";
  const artist = opts.artist ?? "";
  const browseKind = opts.browseKind ?? "";
  const offset = opts.offset ?? 0;
  const limit = opts.limit ?? 30;
  const language = opts.language ?? "";
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "music", "videos", pluginId, artistId, trackId, title, artist, browseKind, offset, limit, language)
      : ["music", "videos", "none"],
    queryFn: () =>
      servers.client(MusicDiscoverService, server!).listOnlineMusicVideos({
        pluginId,
        artistId,
        trackId,
        title,
        artist,
        browseKind,
        offset,
        limit,
        language,
      }),
    enabled: !!server?.token && enabled,
    staleTime: 3 * 60_000,
    retry: false,
  });
}

/** Resolves an online or matched local Music Video into a playable stream or local item ID. */
export function useResolveOnlineMusicVideo(server: ServerEntry | undefined) {
  const servers = useServersStore();
  return useMutation({
    mutationFn: (v: {
      pluginId?: string;
      mvId?: string;
      trackId?: string;
      localTrackId?: string;
      title?: string;
      artist?: string;
      maxHeight?: number;
      preferAudioOnly?: boolean;
    }) =>
      servers.client(MusicDiscoverService, server!).resolveOnlineMusicVideo({
        pluginId: v.pluginId ?? "",
        mvId: v.mvId ?? "",
        trackId: v.trackId ?? "",
        localTrackId: v.localTrackId ?? "",
        title: v.title ?? "",
        artist: v.artist ?? "",
        maxHeight: v.maxHeight ?? 1080,
        preferAudioOnly: v.preferAudioOnly ?? false,
      }),
  });
}

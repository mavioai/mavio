// Integrated Music Workspace (docs/music.md §7.2):
// Entity-first My Library (Songs, Albums, Artists, Playlists & Flows, For You,
// and Sonic Discovery) with unified source scope (All / Local & Cloud / Streaming).
import { create } from "@bufbuild/protobuf";
import { durationMs } from "@bufbuild/protobuf/wkt";
import {
  artwork,
  errorMessage,
  formatTrackTime,
  type ServerEntry,
  sizedMusicCover,
  useBridgeTwoSongs,
  useFindSimilarByEar,
  useFlowActions,
  useFlows,
  useLibraries,
  useLinkedAccounts,
  useMusicDiscovery,
  useMusicLibraryActions,
  useMusicStats,
  useMusicStatsActions,
  useMyMusicLibrary,
  useOnlineMusicVideos,
  useOnlineUserLibrary,
  usePlaylists,
  useServersStore,
  useSmartPlaylistActions,
  useTasteProfile,
} from "@mavio/client-ts";
import { ImageKind, type Item, ItemKind, ItemService, SortField } from "@mavio/proto/mavio/library/v1/item_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { SmartRuleGroupSchema, SmartRuleSchema } from "@mavio/proto/mavio/library/v1/playlist_pb";
import { MusicLibraryScope, MusicLibraryService } from "@mavio/proto/mavio/music/v1/music_pb";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useMemo, useState } from "react";

import { input } from "../controls/styles.ts";
import { discoverLanguage, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { useMusicPlayer } from "../music/music-context.tsx";
import { Artwork, Button, Group, ItemCard, Loading, minutesText, Row, StatusView } from "../ui.tsx";
import { ArchiveQueuePanel } from "./music/archive-queue.tsx";
import { AlbumCard, PlaylistCard } from "./music/shared.tsx";
import { LocalMusicTrackList, MusicTrackTable } from "./music/track-tables.tsx";
import { MusicVideoGrid } from "./music/videos-screen.tsx";

type MusicTab = "songs" | "albums" | "artists" | "videos" | "playlists" | "forYou" | "sonic";
type SourceScope = "all" | "local" | "streaming";

export function MusicScreen() {
  const allLibraries = useLibraries();
  const onlineMusic = useMusicDiscovery(discoverLanguage);

  const musicServers = useMemo(() => {
    const byId = new Map<string, { server: ServerEntry; libraryIds: string[]; hasOnline: boolean }>();
    for (const entry of allLibraries) {
      const libs = entry.libraries
        .filter((l) => l.kind === LibraryKind.MUSIC || l.kind === LibraryKind.MUSIC_VIDEOS)
        .map((l) => l.id);
      if (libs.length > 0) {
        byId.set(entry.server.id, { server: entry.server, libraryIds: libs, hasOnline: false });
      }
    }
    if (onlineMusic.available && onlineMusic.server) {
      const existing = byId.get(onlineMusic.server.id);
      if (existing) {
        existing.hasOnline = true;
      } else {
        byId.set(onlineMusic.server.id, { server: onlineMusic.server, libraryIds: [], hasOnline: true });
      }
    }
    return [...byId.values()];
  }, [allLibraries, onlineMusic.available, onlineMusic.server]);

  const [selectedServerId, setSelectedServerId] = useState<string>("");
  const activeEntry = musicServers.find((m) => m.server.id === selectedServerId) ?? musicServers[0];
  const hasLocalLibrary = (activeEntry?.libraryIds.length ?? 0) > 0;
  const [tab, setTab] = useState<MusicTab>("songs");
  const [sourceScope, setSourceScope] = useState<SourceScope>("all");

  const activeServer = activeEntry?.server;
  const libraryIds = activeEntry?.libraryIds ?? [];
  const linkedAccounts = useLinkedAccounts(activeServer, "music");
  const linkedCount = (linkedAccounts.data ?? []).filter(
    (a) => a.status === 2 || a.status === 3 || a.usingSharedFallback,
  ).length;
  const totalLinkable = (linkedAccounts.data ?? []).length;

  if (musicServers.length === 0) {
    if (onlineMusic.pending) return <Loading />;
    return <StatusView icon="music" title={t("music.myLibrary")} message={t("state.empty")} />;
  }

  const server = activeServer!;
  const player = useMusicPlayer();

  const tabs: { id: MusicTab; label: string }[] = [
    { id: "songs", label: t("music.tabSongs") },
    { id: "albums", label: t("music.tabAlbums") },
    { id: "artists", label: t("music.tabArtists") },
    { id: "videos", label: t("music.tabVideos") },
    { id: "playlists", label: t("music.tabPlaylists") },
    { id: "forYou", label: t("music.tabForYou") },
    { id: "sonic", label: t("music.tabSonic") },
  ];

  const showScopeBar = tab === "songs" || tab === "albums" || tab === "artists" || tab === "videos" || tab === "playlists";

  return (
    <div className="flex flex-col gap-6 px-margin pt-6 pb-32 [main:has([data-back-row])_&]:pt-0">
      <header className="flex flex-wrap items-center gap-4">
        <h1 className="type-title1">{t("music.myLibrary")}</h1>
        <div role="tablist" className="flex flex-wrap rounded-[9px] bg-fill p-0.5">
          {tabs.map((item) => (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={tab === item.id}
              onClick={() => setTab(item.id)}
              className={`rounded-[7px] px-3.5 py-1 type-callout font-semibold transition-colors ${
                tab === item.id
                  ? "bg-surface-overlay text-on-background shadow-level1"
                  : "text-text-secondary hover:text-on-background"
              }`}
            >
              {item.label}
            </button>
          ))}
        </div>
        <div className="ms-auto flex items-center gap-2">
          <button
            type="button"
            onClick={() => player.setDrawerTab(player.drawerTab === "queue" ? "none" : "queue")}
            className={`inline-flex min-h-8 items-center gap-1.5 rounded-md px-3 type-callout font-medium transition ${
              player.jam
                ? "bg-accent/18 text-accent-text hover:bg-accent/25"
                : "bg-fill text-on-background hover:bg-fill-selected"
            }`}
          >
            <Icon name="music" size={15} />
            <span>{player.jam ? `Jam · ${player.jam.code}` : "Jam"}</span>
          </button>
          <Link
            to="/settings/$section"
            params={{ section: "music" }}
            search={{ server: server.id }}
            className="inline-flex min-h-8 items-center gap-1.5 rounded-md bg-fill px-3 type-callout font-medium text-on-background transition hover:bg-fill-selected"
          >
            <Icon name="settings" size={15} />
            <span>{t("musicSettings.openSettings")}</span>
            {totalLinkable > 0 && (
              <span className="rounded-full bg-surface-overlay px-1.5 py-0.5 type-caption2 text-text-secondary">
                {linkedCount}/{totalLinkable}
              </span>
            )}
          </Link>
          {musicServers.length > 1 && (
            <select
              value={server.id}
              onChange={(e) => setSelectedServerId(e.target.value)}
              aria-label="Server"
              className="rounded-md bg-fill px-3 py-1.5 type-callout"
            >
              {musicServers.map((m) => (
                <option key={m.server.id} value={m.server.id}>
                  {m.server.name}
                </option>
              ))}
            </select>
          )}
        </div>
      </header>

      {showScopeBar && (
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
              onClick={() => setSourceScope(opt.id)}
              className={`rounded-full px-3.5 py-1.5 type-footnote font-semibold transition-colors ${
                sourceScope === opt.id ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      )}

      {tab === "songs" && <ArchiveQueuePanel server={server} compact />}

      {(tab === "songs" || tab === "albums" || tab === "artists") && (
        <UnifiedEntityLibraryTab
          server={server}
          libraryIds={libraryIds}
          hasLocalLibrary={hasLocalLibrary}
          entity={tab}
          sourceScope={sourceScope}
        />
      )}
      {tab === "videos" && <MusicLibraryVideosTab server={server} sourceScope={sourceScope} />}
      {tab === "playlists" && (
        <PlaylistsAndFlowsTab
          server={server}
          defaultLibraryId={libraryIds[0] ?? ""}
          hasLocalLibrary={hasLocalLibrary}
          sourceScope={sourceScope}
        />
      )}
      {tab === "forYou" && <ForYouTab server={server} hasLocalLibrary={hasLocalLibrary} />}
      {tab === "sonic" && (hasLocalLibrary ? <SonicTab server={server} libraryIds={libraryIds} /> : <NoLocalMusicLibraryCard server={server} />)}
    </div>
  );
}

function NoLocalMusicLibraryCard({ server }: { server: ServerEntry }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 rounded-2xl border border-border bg-surface px-6 py-12 text-center">
      <div className="flex size-12 items-center justify-center rounded-2xl bg-fill text-text-secondary">
        <Icon name="music" size={24} />
      </div>
      <h2 className="type-title3">{t("music.noLocalLibraryTitle")}</h2>
      <p className="max-w-md type-callout text-text-secondary">{t("music.noLocalLibraryDetail")}</p>
      <Link
        to="/settings/$section"
        params={{ section: "libraries" }}
        search={{ server: server.id }}
        className="mt-2 inline-flex min-h-9 items-center gap-1.5 rounded-lg bg-accent px-4 type-callout font-semibold text-on-accent hover:opacity-90"
      >
        <Icon name="settings" size={16} />
        {t("music.addLibraryAction")}
      </Link>
    </div>
  );
}

/** Shared query fetching tracks/albums/artists in a server's music libraries. */
function useServerMusicItems(server: ServerEntry, libraryIds: string[], kind: ItemKind, limit = 500) {
  const servers = useServersStore();
  return useQuery({
    queryKey: ["server", server.id, "music-items", libraryIds.join(","), kind, limit],
    queryFn: async () =>
      (
        await servers.client(ItemService, server).listItems({
          libraryIds,
          kinds: [kind],
          limit,
          sort: [{ field: SortField.NAME }],
        })
      ).items,
    enabled: libraryIds.length > 0,
    staleTime: 60_000,
  });
}

function ForYouTab({ server, hasLocalLibrary }: { server: ServerEntry; hasLocalLibrary: boolean }) {
  const stats = useMusicStats(server, 30, 12);
  const taste = useTasteProfile(server);
  const flows = useFlows(server);
  const statsActions = useMusicStatsActions(server);
  const flowActions = useFlowActions(server);
  const player = useMusicPlayer();

  if (stats.isPending && taste.isPending) return <Loading />;

  const listenMins = stats.data?.totalListeningTime ? Math.round(durationMs(stats.data.totalListeningTime) / 60_000) : 0;
  const recentUnified = (stats.data?.recentUnifiedPlays ?? []).filter((r) => !!r.item || !!r.onlineTrack);

  return (
    <div className="flex flex-col gap-8">
      {/* Stats Summary */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div className="rounded-xl bg-surface p-4">
          <div className="type-caption text-text-secondary">30-Day Plays</div>
          <div className="mt-1 text-3xl font-bold tabular-nums">{stats.data?.totalPlays ?? 0}</div>
        </div>
        <div className="rounded-xl bg-surface p-4">
          <div className="type-caption text-text-secondary">Listening Time</div>
          <div className="mt-1 text-3xl font-bold">{listenMins > 0 ? minutesText(listenMins) : "0m"}</div>
        </div>
        <div className="rounded-xl bg-surface p-4">
          <div className="type-caption text-text-secondary">{t("music.topArtists")}</div>
          <div className="mt-1 truncate text-lg font-semibold">
            {stats.data?.topArtists[0]?.artistName || "—"}
          </div>
          {stats.data?.topArtists[0] && (
            <div className="type-caption text-text-secondary">
              {t("music.playsCount", { count: stats.data.topArtists[0].playCount })}
            </div>
          )}
        </div>
      </div>

      {/* Sound Groups (Taste Profile) */}
      <section className="flex flex-col gap-3">
        <div className="flex items-center justify-between">
          <h2 className="type-title3">{t("music.tasteGroups")}</h2>
          <Button
            variant="secondary"
            disabled={statsActions.rebuildTaste.isPending}
            onClick={() => statsActions.rebuildTaste.mutate()}
          >
            {statsActions.rebuildTaste.isPending ? "…" : t("music.rebuildTaste")}
          </Button>
        </div>
        {(taste.data?.groups.length ?? 0) === 0 ? (
          <p className="type-callout text-text-secondary">{t("state.empty")}</p>
        ) : (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {taste.data!.groups.map((g) => (
              <div key={g.id} className="flex flex-col gap-2 rounded-xl bg-surface p-4">
                <div className="flex items-center justify-between gap-2">
                  <div className="truncate type-headline">{g.name}</div>
                  {g.tracks.length > 0 && (
                    <button
                      type="button"
                      onClick={() => player.playTracks(server, g.tracks, 0)}
                      className="flex size-8 shrink-0 items-center justify-center rounded-full bg-accent text-on-accent"
                      aria-label={t("player.play")}
                    >
                      <Icon name="play" fill size={14} />
                    </button>
                  )}
                </div>
                {g.description && <p className="type-footnote text-text-secondary">{g.description}</p>}
                <div className="flex flex-wrap gap-1.5 text-[11px] text-text-secondary">
                  {g.meanBpm > 0 && <span className="rounded-full bg-fill px-2 py-0.5">{Math.round(g.meanBpm)} BPM</span>}
                  {g.seedTags.map((tag) => (
                    <span key={tag} className="rounded-full bg-fill px-2 py-0.5">
                      {tag}
                    </span>
                  ))}
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Active Flows */}
      {(flows.data?.length ?? 0) > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.flows")}</h2>
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {flows.data!.map((f) => (
              <div key={f.id} className="flex flex-col gap-2 rounded-xl bg-surface p-4">
                <div className="flex items-center justify-between">
                  <div className="truncate type-headline">{f.name}</div>
                  <span className="rounded-full bg-fill px-2 py-0.5 type-caption text-text-secondary">{f.seedKind}</span>
                </div>
                <div className="type-footnote text-text-secondary">
                  {f.seedValue || "Auto"} · {f.targetCount} tracks
                </div>
                <div className="mt-1 flex gap-2">
                  <Button
                    variant="secondary"
                    disabled={flowActions.rotateNow.isPending}
                    onClick={() =>
                      flowActions.rotateNow.mutate(f.id, {
                        onSuccess: (res) => {
                          if (res.tracks.length > 0) player.playTracks(server, res.tracks, 0);
                        },
                      })
                    }
                  >
                    {t("music.rotateNow")}
                  </Button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* On Repeat & Recently Played */}
      <div className="grid gap-6 lg:grid-cols-2">
        <section className="flex flex-col gap-2">
          <h2 className="type-title3">{t("music.onRepeat")}</h2>
          {(() => {
            const unifiedRep = (stats.data?.unifiedOnRepeat ?? []).filter((r) => !!r.item || !!r.onlineTrack);
            if (unifiedRep.length === 0) {
              return <p className="type-callout text-text-secondary">{t("state.empty")}</p>;
            }
            return (
              <div className="rounded-xl bg-surface p-2">
                {unifiedRep.map((r, i) => {
                  const local = r.item;
                  const online = r.onlineTrack;
                  const title = local?.name || online?.title || "";
                  const artist = local
                    ? (local.artists.length ? local.artists : local.albumArtists).join(", ")
                    : online?.artist || "";
                  return (
                    <button
                      key={`${local?.id ?? online?.externalId ?? i}-${i}`}
                      type="button"
                      onClick={() =>
                        player.playMixedTracks(
                          server,
                          unifiedRep.map((x) => ({ item: x.item, onlineTrack: x.onlineTrack })),
                          i,
                        )
                      }
                      className="flex w-full items-center gap-3 rounded-lg px-2 py-1.5 text-left hover:bg-fill"
                    >
                      <span className="w-5 text-right type-caption text-text-tertiary">{i + 1}</span>
                      <div className="min-w-0 flex-1">
                        <div className="truncate type-callout font-medium">{title}</div>
                        <div className="truncate type-caption text-text-secondary">{artist}</div>
                      </div>
                      <span className="type-caption text-text-secondary tabular-nums">
                        {t("music.playsCount", { count: r.playCount })}
                      </span>
                    </button>
                  );
                })}
              </div>
            );
          })()}
        </section>

        <section className="flex flex-col gap-2">
          <h2 className="type-title3">{t("music.recentlyPlayed")}</h2>
          {recentUnified.length === 0 ? (
            <p className="type-callout text-text-secondary">{t("state.empty")}</p>
          ) : (
            <div className="rounded-xl bg-surface p-2">
              {recentUnified.map((r, i) => {
                const local = r.item;
                const online = r.onlineTrack;
                const title = local?.name || online?.title || "";
                const artist = local
                  ? (local.artists.length ? local.artists : local.albumArtists).join(", ")
                  : online?.artist || "";
                const badge = local ? t("music.localLossless") : online?.pluginName || "";
                return (
                  <button
                    key={`${local?.id ?? online?.externalId ?? i}-${i}`}
                    type="button"
                    onClick={() =>
                      player.playMixedTracks(
                        server,
                        recentUnified.map((x) => ({ item: x.item, onlineTrack: x.onlineTrack })),
                        i,
                      )
                    }
                    className="flex w-full items-center gap-3 rounded-lg px-2 py-1.5 text-left hover:bg-fill"
                  >
                    <Icon name="play" size={14} className="shrink-0 text-text-tertiary" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate type-callout font-medium">{title}</div>
                      <div className="truncate type-caption text-text-secondary">{artist}</div>
                    </div>
                    {badge && (
                      <span className="shrink-0 rounded-full bg-fill px-2 py-0.5 text-[10px] text-text-secondary">{badge}</span>
                    )}
                  </button>
                );
              })}
            </div>
          )}
        </section>
      </div>

      {!hasLocalLibrary && <NoLocalMusicLibraryCard server={server} />}
    </div>
  );
}

function UnifiedEntityLibraryTab({
  server,
  libraryIds,
  hasLocalLibrary,
  entity,
  sourceScope,
}: {
  server: ServerEntry;
  libraryIds: string[];
  hasLocalLibrary: boolean;
  entity: "songs" | "albums" | "artists";
  sourceScope: SourceScope;
}) {
  const [filterText, setFilterText] = useState("");
  const myLib = useMyMusicLibrary(server, ItemKind.UNSPECIFIED, 500, 0);
  const libActions = useMusicLibraryActions(server);
  const userLib = useOnlineUserLibrary(server, "", discoverLanguage, !!server);
  const player = useMusicPlayer();

  const scope = myLib.data?.scope ?? MusicLibraryScope.SERVER;
  const kind = entity === "songs" ? ItemKind.TRACK : entity === "albums" ? ItemKind.MUSIC_ALBUM : ItemKind.MUSIC_ARTIST;
  const serverItems = useServerMusicItems(server, libraryIds, kind, 500);

  const showLocal = sourceScope === "all" || sourceScope === "local";
  const showStreaming = sourceScope === "all" || sourceScope === "streaming";

  const localItems = useMemo(() => {
    if (!hasLocalLibrary || !showLocal) return [];
    const base =
      scope === MusicLibraryScope.PERSONAL
        ? (myLib.data?.entries ?? []).map((e) => e.item).filter((x): x is Item => !!x && x.kind === kind)
        : (serverItems.data ?? []);
    const q = filterText.trim().toLowerCase();
    if (!q) return base;
    return base.filter(
      (i) =>
        i.name.toLowerCase().includes(q) ||
        i.albumName.toLowerCase().includes(q) ||
        i.artists.some((a) => a.toLowerCase().includes(q)),
    );
  }, [filterText, hasLocalLibrary, kind, myLib.data, scope, serverItems.data, showLocal]);

  const onlineTracks = useMemo(() => {
    if (!showStreaming) return [];
    const base = userLib.data?.likedTracks ?? [];
    const q = filterText.trim().toLowerCase();
    if (!q) return base;
    return base.filter(
      (tr) =>
        tr.title.toLowerCase().includes(q) ||
        tr.artist.toLowerCase().includes(q) ||
        tr.album.toLowerCase().includes(q),
    );
  }, [filterText, showStreaming, userLib.data?.likedTracks]);

  const onlineAlbums = useMemo(() => {
    if (!showStreaming) return [];
    const base = userLib.data?.savedAlbums ?? [];
    const q = filterText.trim().toLowerCase();
    if (!q) return base;
    return base.filter((alb) => alb.name.toLowerCase().includes(q) || alb.artist.toLowerCase().includes(q));
  }, [filterText, showStreaming, userLib.data?.savedAlbums]);

  const onlineArtists = useMemo(() => {
    if (!showStreaming) return [];
    const map = new Map<string, { pluginId: string; pluginName: string; id: string; name: string; imageUrl: string }>();
    for (const tr of userLib.data?.likedTracks ?? []) {
      if (!tr.artist || !tr.artistId) continue;
      const k = `${tr.pluginId}:${tr.artistId}`;
      if (!map.has(k)) {
        map.set(k, {
          pluginId: tr.pluginId,
          pluginName: tr.pluginName,
          id: tr.artistId,
          name: tr.artist,
          imageUrl: tr.coverUrl,
        });
      }
    }
    const list = [...map.values()];
    const q = filterText.trim().toLowerCase();
    if (!q) return list;
    return list.filter((ar) => ar.name.toLowerCase().includes(q));
  }, [filterText, showStreaming, userLib.data?.likedTracks]);

  if (sourceScope === "local" && !hasLocalLibrary) {
    return <NoLocalMusicLibraryCard server={server} />;
  }

  const mixedSongs = [
    ...localItems.map((item) => ({ item })),
    ...onlineTracks.map((onlineTrack) => ({ onlineTrack })),
  ];

  const loading =
    (showLocal && hasLocalLibrary && serverItems.isPending && localItems.length === 0) &&
    (showStreaming && userLib.isPending);

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center gap-3">
        <input
          type="search"
          value={filterText}
          onChange={(e) => setFilterText(e.target.value)}
          placeholder={t("nav.search")}
          className={`${input} max-w-xs`}
        />

        {showLocal && hasLocalLibrary && (
          <button
            type="button"
            onClick={() =>
              libActions.setScope.mutate(
                scope === MusicLibraryScope.PERSONAL ? MusicLibraryScope.SERVER : MusicLibraryScope.PERSONAL,
              )
            }
            className={`inline-flex h-9 items-center gap-1.5 rounded-full px-3.5 type-footnote font-semibold transition-colors ${
              scope === MusicLibraryScope.PERSONAL
                ? "bg-fill-selected text-accent-text ring-1 ring-accent/35"
                : "bg-fill text-text-secondary hover:text-on-background"
            }`}
          >
            <Icon name="favorite" fill={scope === MusicLibraryScope.PERSONAL} size={13} />
            <span>{t("music.onlyMyShelf")}</span>
          </button>
        )}

        {entity === "songs" && mixedSongs.length > 0 && (
          <div className="ms-auto flex gap-2">
            <Button onClick={() => player.playMixedTracks(server, mixedSongs, 0)}>{t("music.playAll")}</Button>
            <Button
              variant="secondary"
              onClick={() => {
                const shuffled = [...mixedSongs].sort(() => Math.random() - 0.5);
                player.playMixedTracks(server, shuffled, 0);
              }}
            >
              {t("music.shuffleAll")}
            </Button>
          </div>
        )}
      </div>

      {loading ? (
        <Loading />
      ) : entity === "songs" ? (
        mixedSongs.length === 0 ? (
          <StatusView icon="music" title={t("state.empty")} />
        ) : (
          <div className="flex flex-col gap-6">
            {localItems.length > 0 && (
              <section className="flex flex-col gap-2.5">
                {onlineTracks.length > 0 && <h2 className="type-title3">{t("music.sourceScopeLocal")}</h2>}
                <LocalMusicTrackList server={server} tracks={localItems} numbered />
              </section>
            )}
            {onlineTracks.length > 0 && (
              <section className="flex flex-col gap-2.5">
                {localItems.length > 0 && <h2 className="type-title3">{t("music.sourceScopeStreaming")}</h2>}
                <MusicTrackTable server={server} tracks={onlineTracks} numbered />
              </section>
            )}
          </div>
        )
      ) : entity === "albums" ? (
        localItems.length === 0 && onlineAlbums.length === 0 ? (
          <StatusView icon="music" title={t("state.empty")} />
        ) : (
          <div className="flex flex-col gap-6">
            {localItems.length > 0 && (
              <section className="flex flex-col gap-2.5">
                {onlineAlbums.length > 0 && <h2 className="type-title3">{t("music.sourceScopeLocal")}</h2>}
                <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
                  {localItems.map((item) => (
                    <ItemCard key={item.id} server={server} serverId={server.id} item={item} shape="square" fluid />
                  ))}
                </div>
              </section>
            )}
            {onlineAlbums.length > 0 && (
              <section className="flex flex-col gap-2.5">
                {localItems.length > 0 && <h2 className="type-title3">{t("music.sourceScopeStreaming")}</h2>}
                <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
                  {onlineAlbums.map((alb) => (
                    <AlbumCard key={`${alb.pluginId}:${alb.id}`} album={alb} />
                  ))}
                </div>
              </section>
            )}
          </div>
        )
      ) : localItems.length === 0 && onlineArtists.length === 0 ? (
        <StatusView icon="profile" title={t("state.empty")} />
      ) : (
        <div className="flex flex-col gap-6">
          {localItems.length > 0 && (
            <section className="flex flex-col gap-2.5">
              {onlineArtists.length > 0 && <h2 className="type-title3">{t("music.sourceScopeLocal")}</h2>}
              <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
                {localItems.map((item) => (
                  <ItemCard key={item.id} server={server} serverId={server.id} item={item} shape="square" fluid />
                ))}
              </div>
            </section>
          )}
          {onlineArtists.length > 0 && (
            <section className="flex flex-col gap-2.5">
              {localItems.length > 0 && <h2 className="type-title3">{t("music.sourceScopeStreaming")}</h2>}
              <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-5 lg:grid-cols-6">
                {onlineArtists.map((ar) => (
                  <Link
                    key={`${ar.pluginId}:${ar.id}`}
                    to="/music/artist/$pluginId/$artistId"
                    params={{ pluginId: ar.pluginId, artistId: ar.id }}
                    className="group flex flex-col items-center gap-2.5 rounded-2xl p-3 text-center transition hover:bg-fill/60"
                  >
                    <Artwork
                      src={sizedMusicCover(ar.imageUrl, 240)}
                      alt={ar.name}
                      icon="profile"
                      className="aspect-square w-full max-w-32 rounded-full shadow-level1 transition-transform duration-300 group-hover:scale-[1.03]"
                    />
                    <div className="w-full min-w-0">
                      <div className="truncate type-callout font-semibold group-hover:text-accent-text">{ar.name}</div>
                      <div className="truncate type-caption text-text-secondary">{ar.pluginName}</div>
                    </div>
                  </Link>
                ))}
              </div>
            </section>
          )}
        </div>
      )}
    </div>
  );
}

function PlaylistsAndFlowsTab({
  server,
  defaultLibraryId,
  hasLocalLibrary,
  sourceScope,
}: {
  server: ServerEntry;
  defaultLibraryId: string;
  hasLocalLibrary: boolean;
  sourceScope: SourceScope;
}) {
  const playlists = usePlaylists(server);
  const flows = useFlows(server);
  const servers = useServersStore();
  const userLib = useOnlineUserLibrary(server, "", discoverLanguage, !!server);
  const smartActions = useSmartPlaylistActions(server);
  const flowActions = useFlowActions(server);
  const player = useMusicPlayer();

  // Smart playlist quick builder state
  const [spName, setSpName] = useState("");
  const [spField, setSpField] = useState("bpm");
  const [spOp, setSpOp] = useState("gt");
  const [spValue, setSpValue] = useState("115");
  const [nspName, setNspName] = useState("");
  const [nspJson, setNspJson] = useState("");

  // Flow builder state
  const [flowName, setFlowName] = useState("");
  const [flowSeedKind, setFlowSeedKind] = useState("genre");
  const [flowSeedValue, setFlowSeedValue] = useState("");
  const [flowCount, setFlowCount] = useState(25);

  const showLocal = sourceScope === "all" || sourceScope === "local";
  const showStreaming = sourceScope === "all" || sourceScope === "streaming";
  const streamingPlaylists = [
    ...(userLib.data?.myPlaylists ?? []),
    ...(userLib.data?.savedPlaylists ?? []),
  ];

  const createSmart = () => {
    if (!spName.trim()) return;
    const rules = create(SmartRuleGroupSchema, {
      match: "all",
      rules: [create(SmartRuleSchema, { field: spField, operator: spOp, value: spValue })],
      limit: 50,
    });
    smartActions.create.mutate(
      { name: spName.trim(), rules },
      { onSuccess: () => setSpName("") },
    );
  };

  return (
    <div className="flex flex-col gap-8">
      {showStreaming && streamingPlaylists.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="type-title3">{t("music.sourceScopeStreaming")}</h2>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {streamingPlaylists.map((pl) => (
              <PlaylistCard key={`${pl.pluginId}:${pl.id}`} playlist={pl} />
            ))}
          </div>
        </section>
      )}

      {showLocal && (
        <div className="grid gap-8 lg:grid-cols-2">
          {/* Mavio Cross-Source Playlists & Smart Playlists */}
          <div className="flex flex-col gap-4">
            <h2 className="type-title3">{t("music.mavioPlaylists")}</h2>
            <Group title={t("music.mavioPlaylists")}>
              {(playlists.data ?? []).map((p) => (
                <Row key={p.id} label={p.name}>
                  <div className="flex items-center gap-2">
                    <Link
                      to="/music/mavio-playlist/$playlistId"
                      params={{ playlistId: p.id }}
                      className="inline-flex h-8 items-center rounded-md bg-fill px-3 type-footnote font-semibold text-on-background hover:bg-fill-selected"
                    >
                      {t("music.browseMore")}
                    </Link>
                    <Button
                      variant="secondary"
                      onClick={async () => {
                        try {
                          const mixed = await servers
                            .client(MusicLibraryService, server)
                            .listMixedPlaylistEntries({ playlistId: p.id });
                          const playable = mixed.entries
                            .filter((e) => !!e.item || !!e.onlineTrack)
                            .map((e) => ({ item: e.item, onlineTrack: e.onlineTrack }));
                          if (playable.length > 0) {
                            player.playMixedTracks(server, playable, 0);
                            return;
                          }
                        } catch {
                          // Fall through to Smart Playlist evaluation.
                        }
                        smartActions.evaluate.mutate(
                          { id: p.id, limit: 100 },
                          {
                            onSuccess: (res) => {
                              if (res.items.length > 0) player.playTracks(server, res.items, 0);
                            },
                          },
                        );
                      }}
                    >
                      {t("player.play")}
                    </Button>
                  </div>
                </Row>
              ))}
              {playlists.isSuccess && playlists.data.length === 0 && (
                <div className="p-4 type-callout text-text-secondary">{t("music.mixedPlaylistHint")}</div>
              )}
            </Group>

            {hasLocalLibrary && (
              <>
                <h2 className="type-title3">{t("music.smartPlaylists")}</h2>
                <Group title={t("music.createSmartPlaylist")}>
                  <div className="flex flex-col gap-3 p-4">
                    <input
                      className={input}
                      placeholder="Playlist name (e.g. Upbeat Workout)"
                      value={spName}
                      onChange={(e) => setSpName(e.target.value)}
                    />
                    <div className="grid grid-cols-3 gap-2">
                      <select className={input} value={spField} onChange={(e) => setSpField(e.target.value)}>
                        <option value="bpm">BPM</option>
                        <option value="genre">Genre</option>
                        <option value="artist">Artist</option>
                        <option value="year">Year</option>
                        <option value="energy">Energy (0-1)</option>
                        <option value="play_count">Play Count</option>
                      </select>
                      <select className={input} value={spOp} onChange={(e) => setSpOp(e.target.value)}>
                        <option value="gt">&gt;</option>
                        <option value="lt">&lt;</option>
                        <option value="is">is</option>
                        <option value="contains">contains</option>
                      </select>
                      <input className={input} value={spValue} onChange={(e) => setSpValue(e.target.value)} />
                    </div>
                    <div className="flex items-center gap-2">
                      <Button disabled={!spName.trim() || smartActions.create.isPending} onClick={createSmart}>
                        {t("music.createSmartPlaylist")}
                      </Button>
                      {smartActions.create.isError && (
                        <span className="type-footnote text-danger">{errorMessage(smartActions.create.error)}</span>
                      )}
                    </div>
                  </div>
                </Group>

                <Group title={t("music.importNsp")}>
                  <div className="flex flex-col gap-2.5 p-4">
                    <input
                      className={input}
                      placeholder="Imported playlist name"
                      value={nspName}
                      onChange={(e) => setNspName(e.target.value)}
                    />
                    <textarea
                      rows={3}
                      className={`${input} font-mono text-xs`}
                      placeholder='{"all":[{"gt":{"playCount":3}}],"sort":"playCount","order":"desc","limit":50}'
                      value={nspJson}
                      onChange={(e) => setNspJson(e.target.value)}
                    />
                    <Button
                      variant="secondary"
                      disabled={!nspName.trim() || !nspJson.trim() || smartActions.importNsp.isPending}
                      onClick={() =>
                        smartActions.importNsp.mutate(
                          { name: nspName.trim(), nspJson },
                          {
                            onSuccess: () => {
                              setNspName("");
                              setNspJson("");
                            },
                          },
                        )
                      }
                    >
                      {t("music.importNsp")}
                    </Button>
                    {smartActions.importNsp.isError && (
                      <span className="type-footnote text-danger">{errorMessage(smartActions.importNsp.error)}</span>
                    )}
                  </div>
                </Group>
              </>
            )}
          </div>

          {/* Flows */}
          <div className="flex flex-col gap-4">
            <h2 className="type-title3">{t("music.flows")}</h2>
            {hasLocalLibrary ? (
              <>
                <Group title={t("music.createFlow")}>
                  <div className="flex flex-col gap-3 p-4">
                    <input
                      className={input}
                      placeholder="Flow name (e.g. Weekly Shoegaze Discovery)"
                      value={flowName}
                      onChange={(e) => setFlowName(e.target.value)}
                    />
                    <div className="grid grid-cols-3 gap-2">
                      <select className={input} value={flowSeedKind} onChange={(e) => setFlowSeedKind(e.target.value)}>
                        <option value="genre">Genre</option>
                        <option value="artist">Artist</option>
                        <option value="mood">Mood</option>
                        <option value="taste_group">Sound Group</option>
                      </select>
                      <input
                        className={input}
                        placeholder="Seed value"
                        value={flowSeedValue}
                        onChange={(e) => setFlowSeedValue(e.target.value)}
                      />
                      <input
                        type="number"
                        min={5}
                        max={100}
                        className={input}
                        value={flowCount}
                        onChange={(e) => setFlowCount(Number(e.target.value))}
                      />
                    </div>
                    <Button
                      disabled={!flowName.trim() || flowActions.create.isPending}
                      onClick={() =>
                        flowActions.create.mutate(
                          {
                            libraryId: defaultLibraryId,
                            name: flowName.trim(),
                            seedKind: flowSeedKind,
                            seedValue: flowSeedValue.trim(),
                            targetCount: flowCount,
                          },
                          {
                            onSuccess: () => {
                              setFlowName("");
                              setFlowSeedValue("");
                            },
                          },
                        )
                      }
                    >
                      {t("music.createFlow")}
                    </Button>
                  </div>
                </Group>

                <Group title="Active Flows">
                  {(flows.data ?? []).map((f) => (
                    <Row key={f.id} label={f.name} detail={`${f.seedKind}: ${f.seedValue || "auto"} · ${f.targetCount} tracks`}>
                      <div className="flex gap-2">
                        <Button
                          variant="secondary"
                          disabled={flowActions.rotateNow.isPending}
                          onClick={() =>
                            flowActions.rotateNow.mutate(f.id, {
                              onSuccess: (res) => {
                                if (res.tracks.length > 0) player.playTracks(server, res.tracks, 0);
                              },
                            })
                          }
                        >
                          {t("music.rotateNow")}
                        </Button>
                        <Button variant="secondary" className="text-danger" onClick={() => flowActions.remove.mutate(f.id)}>
                          {t("action.delete")}
                        </Button>
                      </div>
                    </Row>
                  ))}
                  {flows.isSuccess && flows.data.length === 0 && (
                    <div className="p-4 type-callout text-text-secondary">{t("state.empty")}</div>
                  )}
                </Group>
              </>
            ) : (
              <NoLocalMusicLibraryCard server={server} />
            )}
          </div>
        </div>
      )}
    </div>
  );
}

function SonicTab({ server, libraryIds }: { server: ServerEntry; libraryIds: string[] }) {
  const tracksQuery = useServerMusicItems(server, libraryIds, ItemKind.TRACK, 300);
  const tracks = tracksQuery.data ?? [];
  const [startId, setStartId] = useState("");
  const [endId, setEndId] = useState("");
  const [steps, setSteps] = useState(8);
  const [similarSeedId, setSimilarSeedId] = useState("");
  const player = useMusicPlayer();

  const bridge = useBridgeTwoSongs(server, startId, endId, steps, !!startId && !!endId && startId !== endId);
  const similar = useFindSimilarByEar(server, similarSeedId, 15, !!similarSeedId);

  return (
    <div className="grid gap-8 lg:grid-cols-2">
      {/* Bridge Two Songs */}
      <section className="flex flex-col gap-4">
        <h2 className="type-title3">{t("music.bridgeTitle")}</h2>
        <Group>
          <div className="flex flex-col gap-3 p-4">
            <select className={input} value={startId} onChange={(e) => setStartId(e.target.value)}>
              <option value="">Select start track…</option>
              {tracks.map((tr) => (
                <option key={tr.id} value={tr.id}>
                  {tr.name} — {(tr.artists[0] ?? tr.albumArtists[0] ?? "")}
                </option>
              ))}
            </select>
            <select className={input} value={endId} onChange={(e) => setEndId(e.target.value)}>
              <option value="">Select destination track…</option>
              {tracks.map((tr) => (
                <option key={tr.id} value={tr.id}>
                  {tr.name} — {(tr.artists[0] ?? tr.albumArtists[0] ?? "")}
                </option>
              ))}
            </select>
            <label className="flex items-center justify-between type-callout">
              <span>Steps: {steps}</span>
              <input type="range" min={3} max={20} value={steps} onChange={(e) => setSteps(Number(e.target.value))} className="w-40 accent-accent" />
            </label>
            {bridge.data && bridge.data.length > 0 && (
              <div className="flex flex-col gap-2 pt-2">
                <Button onClick={() => player.playTracks(server, bridge.data!, 0)}>
                  {t("music.playAll")} ({bridge.data.length})
                </Button>
                <ol className="divide-y divide-border/50 rounded-lg bg-fill/40">
                  {bridge.data.map((tr, i) => (
                    <li key={`${tr.id}-${i}`} className="flex items-center gap-3 px-3 py-2 type-callout">
                      <span className="w-5 text-right type-caption text-text-tertiary">{i + 1}</span>
                      <span className="flex-1 truncate">{tr.name}</span>
                      <span className="truncate type-caption text-text-secondary">{tr.artists[0] ?? ""}</span>
                    </li>
                  ))}
                </ol>
              </div>
            )}
          </div>
        </Group>
      </section>

      {/* Find Similar By Ear */}
      <section className="flex flex-col gap-4">
        <h2 className="type-title3">{t("music.byEarTitle")}</h2>
        <Group>
          <div className="flex flex-col gap-3 p-4">
            <select className={input} value={similarSeedId} onChange={(e) => setSimilarSeedId(e.target.value)}>
              <option value="">Select seed track…</option>
              {tracks.map((tr) => (
                <option key={tr.id} value={tr.id}>
                  {tr.name} — {(tr.artists[0] ?? tr.albumArtists[0] ?? "")}
                </option>
              ))}
            </select>
            {similar.isPending && similarSeedId && <Loading />}
            {similar.data && similar.data.length > 0 && (
              <div className="flex flex-col gap-2">
                <Button
                  variant="secondary"
                  onClick={() =>
                    player.playTracks(
                      server,
                      similar.data!.map((s) => s.track).filter((x): x is Item => !!x),
                      0,
                    )
                  }
                >
                  {t("music.playAll")}
                </Button>
                <div className="divide-y divide-border/50 rounded-lg bg-fill/40">
                  {similar.data.map((s) => {
                    const tr = s.track;
                    if (!tr) return null;
                    return (
                      <div key={tr.id} className="flex items-center gap-3 px-3 py-2">
                        <button
                          type="button"
                          onClick={() => player.playTracks(server, [tr], 0)}
                          className="min-w-0 flex-1 text-left"
                        >
                          <div className="truncate type-callout font-medium">{tr.name}</div>
                          <div className="truncate type-caption text-text-secondary">
                            {(tr.artists[0] ?? "")} {s.reason ? `· ${s.reason}` : ""}
                          </div>
                        </button>
                        <span className="rounded-full bg-fill px-2 py-0.5 type-caption tabular-nums">
                          {Math.round(s.similarity * 100)}%
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        </Group>
      </section>
    </div>
  );
}

function MusicLibraryVideosTab({ server, sourceScope }: { server: ServerEntry; sourceScope: SourceScope }) {
  const q = useOnlineMusicVideos(
    server,
    {
      pluginId: sourceScope === "local" ? "local" : "",
      browseKind: "featured",
      limit: 48,
      language: discoverLanguage,
    },
    true,
  );
  const videos = useMemo(() => {
    const all = q.data?.videos ?? [];
    if (sourceScope === "local") return all.filter((v) => v.pluginId === "local" || !!v.localItemId);
    if (sourceScope === "streaming") return all.filter((v) => v.pluginId !== "local");
    return all;
  }, [q.data?.videos, sourceScope]);

  if (q.isPending) return <Loading />;
  if (videos.length === 0) return <StatusView icon="movies" title={t("music.videos")} message={t("music.noVideos")} />;
  return <MusicVideoGrid server={server} videos={videos} />;
}

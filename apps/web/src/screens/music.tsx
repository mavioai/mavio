// Integrated Music Workspace (docs/music.md §7.2):
// For You (stats, On Repeat, Sound Groups, Flows), Library (My Library vs Whole Server,
// high-density track table), Playlists & Flows (Smart Playlists + .nsp import + Flows),
// and Bridge Two Songs & Find Similar By Ear.
import { create } from "@bufbuild/protobuf";
import { durationMs } from "@bufbuild/protobuf/wkt";
import {
  artwork,
  errorMessage,
  formatTrackTime,
  type ServerEntry,
  useBridgeTwoSongs,
  useBrowseMusicCatalog,
  useFindSimilarByEar,
  useFlowActions,
  useFlows,
  useLibraries,
  useLinkedAccounts,
  useMusicCatalogs,
  useMusicDiscovery,
  useMusicLibraryActions,
  useMusicStats,
  useMusicStatsActions,
  useMyMusicLibrary,
  usePlaylists,
  useSearchOnlineMusic,
  useServersStore,
  useSmartPlaylistActions,
  useTasteProfile,
} from "@mavio/client-ts";
import { ImageKind, type Item, ItemKind, ItemService, SortField } from "@mavio/proto/mavio/library/v1/item_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { SmartRuleGroupSchema, SmartRuleSchema } from "@mavio/proto/mavio/library/v1/playlist_pb";
import { MusicLibraryScope, type OnlineMusicTrack } from "@mavio/proto/mavio/music/v1/music_pb";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";

import { discoverLanguage, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { isOnlineTrackId, onlineTrackId, useMusicPlayer } from "../music/music-context.tsx";
import { Artwork, Button, Group, ItemCard, Loading, minutesText, Row, StatusView } from "../ui.tsx";
import { input } from "../controls/styles.ts";

type MusicTab = "explore" | "forYou" | "library" | "playlists" | "sonic";

export function MusicScreen() {
  const allLibraries = useLibraries();
  const onlineMusic = useMusicDiscovery(discoverLanguage);

  const musicServers = useMemo(() => {
    const byId = new Map<string, { server: ServerEntry; libraryIds: string[]; hasOnline: boolean }>();
    for (const entry of allLibraries) {
      const libs = entry.libraries.filter((l) => l.kind === LibraryKind.MUSIC).map((l) => l.id);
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
  const [tab, setTab] = useState<MusicTab | null>(null);
  const activeTab: MusicTab = tab ?? (hasLocalLibrary ? "forYou" : "explore");

  const activeServer = activeEntry?.server;
  const libraryIds = activeEntry?.libraryIds ?? [];
  const linkedAccounts = useLinkedAccounts(activeServer, "music");
  const linkedCount = (linkedAccounts.data ?? []).filter(
    (a) => a.status === 2 || a.status === 3 || a.usingSharedFallback,
  ).length;
  const totalLinkable = (linkedAccounts.data ?? []).length;

  if (musicServers.length === 0) {
    if (onlineMusic.pending) return <Loading />;
    return <StatusView icon="music" title={t("music.title")} message={t("state.empty")} />;
  }

  const server = activeServer!;

  const tabs: { id: MusicTab; label: string }[] = [
    { id: "explore", label: t("music.tabExplore") },
    { id: "forYou", label: t("music.tabForYou") },
    { id: "library", label: t("music.tabLibrary") },
    { id: "playlists", label: t("music.tabPlaylists") },
    { id: "sonic", label: t("music.tabSonic") },
  ];

  return (
    <div className="flex flex-col gap-6 px-margin pt-6 pb-28">
      <header className="flex flex-wrap items-center gap-4">
        <h1 className="type-title1">{t("music.title")}</h1>
        <div role="tablist" className="flex flex-wrap rounded-[9px] bg-fill p-0.5">
          {tabs.map((item) => (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={activeTab === item.id}
              onClick={() => setTab(item.id)}
              className={`rounded-[7px] px-3.5 py-1 type-callout font-semibold transition-colors ${
                activeTab === item.id
                  ? "bg-surface-overlay text-on-background shadow-level1"
                  : "text-text-secondary hover:text-on-background"
              }`}
            >
              {item.label}
            </button>
          ))}
        </div>
        <div className="ms-auto flex items-center gap-2">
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

      {activeTab === "explore" && <ExploreTab server={server} />}
      {activeTab === "forYou" && (hasLocalLibrary ? <ForYouTab server={server} /> : <NoLocalMusicLibraryCard server={server} />)}
      {activeTab === "library" && (hasLocalLibrary ? <LibraryTab server={server} libraryIds={libraryIds} /> : <NoLocalMusicLibraryCard server={server} />)}
      {activeTab === "playlists" &&
        (hasLocalLibrary ? (
          <PlaylistsAndFlowsTab server={server} defaultLibraryId={libraryIds[0] ?? ""} />
        ) : (
          <NoLocalMusicLibraryCard server={server} />
        ))}
      {activeTab === "sonic" && (hasLocalLibrary ? <SonicTab server={server} libraryIds={libraryIds} /> : <NoLocalMusicLibraryCard server={server} />)}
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

function ExploreTab({ server }: { server: ServerEntry }) {
  const player = useMusicPlayer();
  const catalogsQuery = useMusicCatalogs(server, discoverLanguage);
  const catalogs = catalogsQuery.data?.catalogs ?? [];

  const [queryText, setQueryText] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [pluginFilter, setPluginFilter] = useState("");
  const [selectedCatalogKey, setSelectedCatalogKey] = useState("");

  useEffect(() => {
    const id = setTimeout(() => setDebouncedQuery(queryText.trim()), 350);
    return () => clearTimeout(id);
  }, [queryText]);

  // Distinct music platforms from published catalogs for filter chips.
  const platforms = useMemo(() => {
    const seen = new Map<string, string>();
    for (const c of catalogs) {
      if (!seen.has(c.pluginId)) seen.set(c.pluginId, c.pluginName || c.pluginId);
    }
    return [...seen.entries()].map(([id, name]) => ({ id, name }));
  }, [catalogs]);

  const activeCatalog = useMemo(() => {
    if (selectedCatalogKey) {
      const found = catalogs.find((c) => c.id === selectedCatalogKey);
      if (found) return found;
    }
    return (
      catalogs.find((c) => c.catalogId === "qq_hot") ??
      catalogs.find((c) => c.catalogId === "netease_hot") ??
      catalogs.find((c) => c.catalogId === "apple_top_songs") ??
      catalogs[0]
    );
  }, [catalogs, selectedCatalogKey]);

  const searchQuery = useSearchOnlineMusic(server, debouncedQuery, pluginFilter, discoverLanguage, debouncedQuery.length > 0);
  const browseQuery = useBrowseMusicCatalog(
    server,
    activeCatalog?.pluginId ?? "",
    activeCatalog?.catalogId ?? "",
    discoverLanguage,
    debouncedQuery.length === 0 && !!activeCatalog,
  );

  const isSearching = debouncedQuery.length > 0;

  return (
    <div className="flex flex-col gap-6">
      {/* Live online search & platform filter */}
      <div className="flex flex-col gap-3">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            setDebouncedQuery(queryText.trim());
          }}
          className="flex items-center gap-2"
        >
          <div className="flex h-10 flex-1 items-center gap-2 rounded-lg border border-border bg-surface px-3 text-text-tertiary focus-within:border-accent">
            <Icon name="search" size={16} className="shrink-0" />
            <input
              type="search"
              value={queryText}
              onChange={(e) => setQueryText(e.target.value)}
              placeholder={t("music.searchPlaceholder")}
              aria-label={t("music.searchPlaceholder")}
              className="min-w-0 flex-1 bg-transparent type-callout text-on-background outline-none placeholder:text-text-tertiary"
            />
          </div>
          {queryText && (
            <Button
              type="button"
              variant="secondary"
              aria-label={t("action.close")}
              onClick={() => {
                setQueryText("");
                setDebouncedQuery("");
              }}
            >
              <Icon name="close" size={14} />
            </Button>
          )}
        </form>

        {platforms.length > 1 && (
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              onClick={() => setPluginFilter("")}
              className={`rounded-full px-3 py-1 type-caption font-semibold transition-colors ${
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
                className={`rounded-full px-3 py-1 type-caption font-semibold transition-colors ${
                  pluginFilter === p.id ? "bg-accent text-on-accent" : "bg-fill text-text-secondary hover:text-on-background"
                }`}
              >
                {p.name}
              </button>
            ))}
          </div>
        )}
      </div>

      {/* Search results mode */}
      {isSearching ? (
        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <h2 className="type-title3">{t("music.searchResults")}</h2>
            {(searchQuery.data?.tracks.length ?? 0) > 0 && (
              <Button
                variant="secondary"
                onClick={() => player.playOnlineTracks(server, searchQuery.data!.tracks, 0)}
              >
                <Icon name="play" fill size={14} />
                {t("music.playAll")}
              </Button>
            )}
          </div>
          {searchQuery.isPending ? (
            <Loading />
          ) : (searchQuery.data?.tracks.length ?? 0) === 0 ? (
            <p className="rounded-xl bg-surface p-8 text-center type-callout text-text-secondary">
              {t("music.noOnlineResults")}
            </p>
          ) : (
            <OnlineTrackList server={server} tracks={searchQuery.data!.tracks} />
          )}
        </section>
      ) : (
        /* Charts & Trending mode */
        <section className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="type-title3">{t("music.chartsHeading")}</h2>
            {activeCatalog && (browseQuery.data?.tracks.length ?? 0) > 0 && (
              <Button
                variant="secondary"
                onClick={() => player.playOnlineTracks(server, browseQuery.data!.tracks, 0)}
              >
                <Icon name="play" fill size={14} />
                {t("music.playAll")}
              </Button>
            )}
          </div>

          {catalogsQuery.isPending ? (
            <Loading />
          ) : catalogs.length === 0 ? (
            <p className="rounded-xl bg-surface p-8 text-center type-callout text-text-secondary">
              {t("music.noOnlineResults")}
            </p>
          ) : (
            <>
              {/* Chart selector pills */}
              <div className="flex flex-wrap gap-2">
                {catalogs
                  .filter((c) => !pluginFilter || c.pluginId === pluginFilter)
                  .map((c) => {
                    const selected = activeCatalog?.id === c.id;
                    return (
                      <button
                        key={c.id}
                        type="button"
                        onClick={() => setSelectedCatalogKey(c.id)}
                        className={`rounded-xl px-3.5 py-2 type-callout font-medium transition-colors ${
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

              {browseQuery.isPending ? (
                <Loading />
              ) : (browseQuery.data?.tracks.length ?? 0) === 0 ? (
                <p className="rounded-xl bg-surface p-8 text-center type-callout text-text-secondary">
                  {t("music.noOnlineResults")}
                </p>
              ) : (
                <OnlineTrackList server={server} tracks={browseQuery.data!.tracks} numbered />
              )}
            </>
          )}
        </section>
      )}
    </div>
  );
}

function OnlineTrackList({
  server,
  tracks,
  numbered = false,
}: {
  server: ServerEntry;
  tracks: OnlineMusicTrack[];
  numbered?: boolean;
}) {
  const player = useMusicPlayer();
  const playableTracks = useMemo(() => tracks.filter((tr) => tr.kind !== "artist"), [tracks]);

  return (
    <div className="divide-y divide-border/60 overflow-hidden rounded-2xl border border-border bg-surface">
      {tracks.map((tr, i) => {
        const trackItemId = onlineTrackId(tr);
        const isActive = isOnlineTrackId(player.current?.id) && player.current?.id === trackItemId;
        const playableIdx = playableTracks.indexOf(tr);
        return (
          <div
            key={`${tr.pluginId}:${tr.externalIdKey}:${tr.externalId}:${i}`}
            className={`group flex items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-fill/70 ${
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
              onClick={() => {
                if (playableIdx >= 0) player.playOnlineTracks(server, playableTracks, playableIdx);
                else player.playOnlineTracks(server, [tr], 0);
              }}
              className="flex min-w-0 flex-1 items-center gap-3 text-left"
            >
              <div className="relative size-11 shrink-0 overflow-hidden rounded-lg bg-fill">
                <Artwork src={tr.coverUrl || undefined} alt={tr.title} icon="music" className="size-11 rounded-lg" />
                <span
                  className={`absolute inset-0 flex items-center justify-center bg-black/45 text-white transition-opacity ${
                    isActive ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                  }`}
                >
                  <Icon name={isActive && player.playing ? "pause" : "play"} fill size={18} />
                </span>
              </div>
              <div className="min-w-0 flex-1">
                <div className={`truncate type-callout font-semibold ${isActive ? "text-accent-text" : ""}`}>
                  {tr.title}
                </div>
                <div className="truncate type-footnote text-text-secondary">
                  {[tr.artist, tr.album].filter(Boolean).join(" · ") || tr.pluginName}
                </div>
              </div>
            </button>
            <span className="hidden shrink-0 rounded-full bg-fill px-2.5 py-0.5 type-caption text-text-secondary sm:inline-block">
              {tr.pluginName}
            </span>
            <button
              type="button"
              onClick={() => player.enqueueOnline(server, [tr])}
              aria-label="Add to queue"
              title={t("music.queue")}
              className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background"
            >
              <Icon name="add" size={16} />
            </button>
          </div>
        );
      })}
    </div>
  );
}

/** Shared query fetching tracks in a server's music libraries. */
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
    staleTime: 60_000,
  });
}

function ForYouTab({ server }: { server: ServerEntry }) {
  const stats = useMusicStats(server, 30, 12);
  const taste = useTasteProfile(server);
  const flows = useFlows(server);
  const statsActions = useMusicStatsActions(server);
  const flowActions = useFlowActions(server);
  const player = useMusicPlayer();

  if (stats.isPending && taste.isPending) return <Loading />;

  const listenMins = stats.data?.totalListeningTime ? Math.round(durationMs(stats.data.totalListeningTime) / 60_000) : 0;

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
          {(stats.data?.onRepeat.length ?? 0) === 0 ? (
            <p className="type-callout text-text-secondary">{t("state.empty")}</p>
          ) : (
            <div className="rounded-xl bg-surface p-2">
              {stats.data!.onRepeat.map((r, i) => {
                const tr = r.item;
                if (!tr) return null;
                return (
                  <button
                    key={`${tr.id}-${i}`}
                    type="button"
                    onClick={() =>
                      player.playTracks(
                        server,
                        stats.data!.onRepeat.map((x) => x.item).filter((x): x is Item => !!x),
                        i,
                      )
                    }
                    className="flex w-full items-center gap-3 rounded-lg px-2 py-1.5 text-left hover:bg-fill"
                  >
                    <span className="w-5 text-right type-caption text-text-tertiary">{i + 1}</span>
                    <div className="min-w-0 flex-1">
                      <div className="truncate type-callout font-medium">{tr.name}</div>
                      <div className="truncate type-caption text-text-secondary">
                        {(tr.artists.length ? tr.artists : tr.albumArtists).join(", ")}
                      </div>
                    </div>
                    <span className="type-caption text-text-secondary tabular-nums">
                      {t("music.playsCount", { count: r.playCount })}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </section>

        <section className="flex flex-col gap-2">
          <h2 className="type-title3">{t("music.recentlyPlayed")}</h2>
          {(stats.data?.recentPlays.length ?? 0) === 0 ? (
            <p className="type-callout text-text-secondary">{t("state.empty")}</p>
          ) : (
            <div className="rounded-xl bg-surface p-2">
              {stats.data!.recentPlays.map((r, i) => {
                const tr = r.item;
                if (!tr) return null;
                return (
                  <button
                    key={`${tr.id}-${i}`}
                    type="button"
                    onClick={() => player.playTracks(server, [tr], 0)}
                    className="flex w-full items-center gap-3 rounded-lg px-2 py-1.5 text-left hover:bg-fill"
                  >
                    <Icon name="play" size={14} className="shrink-0 text-text-tertiary" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate type-callout font-medium">{tr.name}</div>
                      <div className="truncate type-caption text-text-secondary">
                        {(tr.artists.length ? tr.artists : tr.albumArtists).join(", ")}
                      </div>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}

function LibraryTab({ server, libraryIds }: { server: ServerEntry; libraryIds: string[] }) {
  const [sub, setSub] = useState<"tracks" | "albums" | "artists">("tracks");
  const [filterText, setFilterText] = useState("");
  const myLib = useMyMusicLibrary(server, ItemKind.UNSPECIFIED, 500, 0);
  const libActions = useMusicLibraryActions(server);
  const player = useMusicPlayer();

  const scope = myLib.data?.scope ?? MusicLibraryScope.SERVER;
  const personalIds = useMemo(() => new Set((myLib.data?.entries ?? []).map((e) => e.itemId)), [myLib.data]);

  const kind = sub === "tracks" ? ItemKind.TRACK : sub === "albums" ? ItemKind.MUSIC_ALBUM : ItemKind.MUSIC_ARTIST;
  const serverItems = useServerMusicItems(server, libraryIds, kind, 500);

  const items = useMemo(() => {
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
  }, [filterText, kind, myLib.data, scope, serverItems.data]);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        {/* Personal vs Server scope toggle */}
        <div className="flex rounded-[9px] bg-fill p-0.5">
          <button
            type="button"
            onClick={() => libActions.setScope.mutate(MusicLibraryScope.SERVER)}
            className={`rounded-[7px] px-3 py-1 type-footnote font-semibold ${
              scope !== MusicLibraryScope.PERSONAL ? "bg-surface-overlay shadow-level1" : "text-text-secondary"
            }`}
          >
            {t("music.scopeServer")}
          </button>
          <button
            type="button"
            onClick={() => libActions.setScope.mutate(MusicLibraryScope.PERSONAL)}
            className={`rounded-[7px] px-3 py-1 type-footnote font-semibold ${
              scope === MusicLibraryScope.PERSONAL ? "bg-surface-overlay shadow-level1" : "text-text-secondary"
            }`}
          >
            {t("music.scopePersonal")}
          </button>
        </div>

        {/* Sub-view switcher */}
        <div className="flex rounded-[9px] bg-fill p-0.5">
          {(["tracks", "albums", "artists"] as const).map((k) => (
            <button
              key={k}
              type="button"
              onClick={() => setSub(k)}
              className={`rounded-[7px] px-3 py-1 type-footnote font-semibold capitalize ${
                sub === k ? "bg-surface-overlay shadow-level1" : "text-text-secondary"
              }`}
            >
              {k}
            </button>
          ))}
        </div>

        <input
          type="search"
          value={filterText}
          onChange={(e) => setFilterText(e.target.value)}
          placeholder={t("nav.search")}
          className={`${input} max-w-xs`}
        />

        {sub === "tracks" && items.length > 0 && (
          <div className="ms-auto flex gap-2">
            <Button onClick={() => player.playTracks(server, items, 0)}>{t("music.playAll")}</Button>
            <Button
              variant="secondary"
              onClick={() => {
                const shuffled = [...items].sort(() => Math.random() - 0.5);
                player.playTracks(server, shuffled, 0);
              }}
            >
              {t("music.shuffleAll")}
            </Button>
          </div>
        )}
      </div>

      {serverItems.isPending ? (
        <Loading />
      ) : items.length === 0 ? (
        <StatusView icon="music" title={t("state.empty")} />
      ) : sub === "tracks" ? (
        <div className="overflow-x-auto rounded-xl bg-surface">
          <table className="w-full text-left">
            <thead className="border-b border-border type-caption text-text-secondary">
              <tr>
                <th className="w-10 px-3 py-2.5">#</th>
                <th className="px-3 py-2.5">Title</th>
                <th className="hidden px-3 py-2.5 sm:table-cell">Artist</th>
                <th className="hidden px-3 py-2.5 md:table-cell">Album</th>
                <th className="px-3 py-2.5 text-right">Time</th>
                <th className="w-36 px-3 py-2.5 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/50">
              {items.map((tr, i) => {
                const inPersonal = personalIds.has(tr.id);
                const img = artwork(server, tr, ImageKind.PRIMARY, 64);
                return (
                  <tr key={tr.id} className="group hover:bg-fill/60">
                    <td className="px-3 py-2 type-caption text-text-tertiary tabular-nums">{i + 1}</td>
                    <td className="px-3 py-2">
                      <button
                        type="button"
                        onClick={() => player.playTracks(server, items, i)}
                        className="flex min-w-0 items-center gap-2.5 text-left"
                      >
                        <Artwork src={img?.url} alt={tr.name} icon="music" className="size-8 shrink-0 rounded" />
                        <span className="truncate type-callout font-medium hover:underline">{tr.name}</span>
                      </button>
                    </td>
                    <td className="hidden px-3 py-2 type-footnote text-text-secondary sm:table-cell">
                      {(tr.artists.length ? tr.artists : tr.albumArtists).join(", ")}
                    </td>
                    <td className="hidden px-3 py-2 type-footnote text-text-secondary md:table-cell">
                      {tr.albumName}
                    </td>
                    <td className="px-3 py-2 text-right type-caption text-text-secondary tabular-nums">
                      {tr.runtime ? formatTrackTime(durationMs(tr.runtime)) : ""}
                    </td>
                    <td className="px-3 py-2 text-right">
                      <div className="inline-flex items-center gap-1">
                        <button
                          type="button"
                          title={t("music.songRadio")}
                          onClick={() => void player.startSongRadio(server, tr)}
                          className="rounded p-1.5 text-text-secondary hover:bg-fill hover:text-on-background"
                        >
                          <Icon name="discover" size={14} />
                        </button>
                        <button
                          type="button"
                          title="Add to queue"
                          onClick={() => player.enqueue(server, [tr])}
                          className="rounded p-1.5 text-text-secondary hover:bg-fill hover:text-on-background"
                        >
                          <Icon name="add" size={14} />
                        </button>
                        <button
                          type="button"
                          title={inPersonal ? t("music.removeFromMyLibrary") : t("music.addToMyLibrary")}
                          onClick={() =>
                            inPersonal ? libActions.remove.mutate(tr.id) : libActions.add.mutate({ itemId: tr.id })
                          }
                          className={`rounded p-1.5 hover:bg-fill ${inPersonal ? "text-accent-text" : "text-text-secondary"}`}
                        >
                          <Icon name="favorite" fill={inPersonal} size={14} />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
          {items.map((item) => (
            <ItemCard key={item.id} server={server} serverId={server.id} item={item} shape="square" fluid />
          ))}
        </div>
      )}
    </div>
  );
}

function PlaylistsAndFlowsTab({ server, defaultLibraryId }: { server: ServerEntry; defaultLibraryId: string }) {
  const playlists = usePlaylists(server);
  const flows = useFlows(server);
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
    <div className="grid gap-8 lg:grid-cols-2">
      {/* Smart Playlists & Navidrome .nsp import */}
      <div className="flex flex-col gap-4">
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
                <option value="playCount">Play Count</option>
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

        <Group title="Playlists">
          {(playlists.data ?? []).map((p) => (
            <Row key={p.id} label={p.name}>
              <Button
                variant="secondary"
                onClick={() =>
                  smartActions.evaluate.mutate(
                    { id: p.id, limit: 100 },
                    {
                      onSuccess: (res) => {
                        if (res.items.length > 0) player.playTracks(server, res.items, 0);
                      },
                    },
                  )
                }
              >
                {t("player.play")}
              </Button>
            </Row>
          ))}
          {playlists.isSuccess && playlists.data.length === 0 && (
            <div className="p-4 type-callout text-text-secondary">{t("state.empty")}</div>
          )}
        </Group>
      </div>

      {/* Flows */}
      <div className="flex flex-col gap-4">
        <h2 className="type-title3">{t("music.flows")}</h2>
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
      </div>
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

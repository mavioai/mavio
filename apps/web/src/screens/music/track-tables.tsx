// High-density online and local/cloud music track tables with virtualization.
import { durationMs } from "@bufbuild/protobuf/wkt";
import {
  artwork,
  formatTrackTime,
  isUnauthenticated,
  type ServerEntry,
  sizedMusicCover,
  useArchiveOnlineMusic,
  useCheckOnlineLiked,
  useManageOnlinePlaylist,
  useMixedPlaylistActions,
  useOnlineUserLibrary,
  usePlaylists,
  useSetOnlineFavorite,
  useUserData,
} from "@mavio/client-ts";
import { ImageKind, type Item } from "@mavio/proto/mavio/library/v1/item_pb";
import type { OnlineMusicTrack } from "@mavio/proto/mavio/music/v1/music_pb";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useWindowVirtualizer } from "@tanstack/react-virtual";
import { type ReactNode, useLayoutEffect, useMemo, useRef, useState } from "react";

import { Sheet } from "../../controls/dialog.tsx";
import { discoverLanguage, t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { isOnlineTrackId, onlineTrackId, useMusicPlayer } from "../../music/music-context.tsx";
import { prefs, usePrefs } from "../../prefs.ts";
import { Artwork } from "../../ui.tsx";
import { useMusicPlatformMap } from "./shared.tsx";

const VIRTUALIZE_THRESHOLD = 60;
const TRACK_ROW_ESTIMATE_PX = 64;

function VirtualizedTrackRows({
  count,
  renderRow,
}: {
  count: number;
  renderRow: (index: number) => ReactNode;
}) {
  const listRef = useRef<HTMLDivElement | null>(null);
  const [scrollMargin, setScrollMargin] = useState(0);
  const virtualize = count > VIRTUALIZE_THRESHOLD;

  useLayoutEffect(() => {
    if (!virtualize) return;
    const measure = () => {
      const el = listRef.current;
      if (!el) return;
      const top = Math.round(el.getBoundingClientRect().top + window.scrollY);
      setScrollMargin((prev) => (prev === top ? prev : top));
    };
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [virtualize, count]);

  const virtualizer = useWindowVirtualizer({
    count: virtualize ? count : 0,
    estimateSize: () => TRACK_ROW_ESTIMATE_PX,
    overscan: 10,
    scrollMargin,
  });

  if (!virtualize) {
    return (
      <div className="divide-y divide-border/50 overflow-hidden rounded-2xl border border-border/80 bg-surface">
        {Array.from({ length: count }, (_, i) => renderRow(i))}
      </div>
    );
  }

  return (
    <div
      ref={listRef}
      className="overflow-hidden rounded-2xl border border-border/80 bg-surface"
      style={{ height: `${virtualizer.getTotalSize()}px`, position: "relative" }}
    >
      {virtualizer.getVirtualItems().map((vRow) => (
        <div
          key={vRow.key}
          data-index={vRow.index}
          ref={virtualizer.measureElement}
          className="border-b border-border/50 last:border-b-0"
          style={{
            position: "absolute",
            top: 0,
            left: 0,
            width: "100%",
            transform: `translateY(${vRow.start - virtualizer.options.scrollMargin}px)`,
          }}
        >
          {renderRow(vRow.index)}
        </div>
      ))}
    </div>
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
      <VirtualizedTrackRows
        count={tracks.length}
        renderRow={(i) => {
          const tr = tracks[i]!;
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
        }}
      />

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
      <VirtualizedTrackRows
        count={tracks.length}
        renderRow={(i) => {
          const tr = tracks[i]!;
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
                  player.syncLocalFavorite(tr.id, next);
                  userDataMut.mutate(
                    { itemId: tr.id, favorite: next },
                    {
                      onSuccess: () => {
                        void qc.invalidateQueries({ queryKey: ["server", server.id, "music-liked-local"] });
                      },
                      onError: () => {
                        setFavOverrides((m) => ({ ...m, [tr.id]: !next }));
                        player.syncLocalFavorite(tr.id, !next);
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
        }}
      />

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


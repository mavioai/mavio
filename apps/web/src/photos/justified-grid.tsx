// Shared Immich-grade JustifiedPhotoGrid and PhotoSelectionBar used across
// Timeline, Explore, Albums, People, Tags, Places, Archive, Favorites,
// Recently Added, Folders, Locked Vault, Trash and Public Shares.
import {
  computeJustifiedRows,
  downloadPhotosZip,
  formatPhotoDuration,
  type PhotoAsset,
  PhotoMediaType,
  photoMediaUrl,
  PhotoVisibility,
  type ServerEntry,
  thumbHashToDataURL,
  usePhotoActions,
  usePhotoAlbums,
  usePhotoTags,
} from "@mavio/client-ts";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { Icon } from "../icon.tsx";
import { PhotoHlsVideo } from "./hls-video.tsx";
import { LocationPickerDialog } from "./map-view.tsx";
import { SharedLinkDialog, ShiftDateDialog } from "./modals.tsx";
import { usePhotoSpace } from "./photo-context.tsx";

export interface GridTile {
  id: string;
  aspectRatio: number;
  thumbUrl: string;
  thumbhash?: Uint8Array;
  motionUrl?: string;
  streamUrl?: string;
  isVideo?: boolean;
  isFavorite?: boolean;
  isLivePhoto?: boolean;
  isMotionPhoto?: boolean;
  isHDR?: boolean;
  isEdited?: boolean;
  stackCount?: number;
  durationMs?: number;
  takenUnix?: number;
  localOffsetMinutes?: number;
  city?: string;
  asset?: PhotoAsset;
}

export function photoAssetToGridTile(server: ServerEntry | undefined, a: PhotoAsset): GridTile {
  return {
    id: a.itemId,
    aspectRatio: a.aspectRatio > 0 ? a.aspectRatio : a.width > 0 && a.height > 0 ? a.width / a.height : 1.33,
    thumbUrl: photoMediaUrl(server, a.thumbUrl || a.previewUrl),
    thumbhash: a.thumbhash,
    motionUrl: a.motionUrl ? photoMediaUrl(server, a.motionUrl) : undefined,
    streamUrl: a.streamUrl ? photoMediaUrl(server, a.streamUrl) : undefined,
    isVideo: a.mediaType === PhotoMediaType.VIDEO,
    isFavorite: a.favorite,
    isLivePhoto: !!a.livePhotoVideoId,
    isMotionPhoto: a.isMotionPhoto,
    isHDR: a.exif?.isHdr,
    isEdited: a.isEdited,
    stackCount: a.stackCount,
    durationMs: a.durationMs,
    takenUnix: a.takenAt ? Number(a.takenAt.seconds) : undefined,
    localOffsetMinutes: a.localOffsetMinutes,
    city: a.exif?.city,
    asset: a,
  };
}

function formatDayHeading(unixSec: number, offsetMin = 0): string {
  const d = new Date((unixSec + offsetMin * 60) * 1000);
  try {
    return new Intl.DateTimeFormat(undefined, {
      weekday: "short",
      month: "short",
      day: "numeric",
      year: "numeric",
      timeZone: "UTC",
    }).format(d);
  } catch {
    return d.toISOString().slice(0, 10);
  }
}

function dayKeyOf(unixSec: number, offsetMin = 0): string {
  const d = new Date((unixSec + offsetMin * 60) * 1000);
  return d.toISOString().slice(0, 10);
}

export function JustifiedPhotoGrid({
  tiles,
  selectedIds,
  onToggleSelect,
  onRangeSelect,
  onSelectGroup,
  onOpen,
  targetRowHeight = 200,
  gap = 4,
  groupByDay = false,
  hoverPlay,
  selectable = true,
  emptyLabel = "No photos yet",
}: {
  tiles: GridTile[];
  selectedIds?: ReadonlySet<string>;
  onToggleSelect?: (id: string) => void;
  onRangeSelect?: (ids: string[]) => void;
  onSelectGroup?: (ids: string[], allSelected: boolean) => void;
  onOpen: (id: string, index: number) => void;
  targetRowHeight?: number;
  gap?: number;
  groupByDay?: boolean;
  hoverPlay?: boolean;
  selectable?: boolean;
  emptyLabel?: string;
}) {
  const { server, userSettings, lockedToken } = usePhotoSpace();
  const effectiveHoverPlay = hoverPlay ?? userSettings?.hoverPlayLive ?? true;
  const containerRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(960);
  const lastClickedIdxRef = useRef<number | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => {
      const w = el.clientWidth;
      if (w > 0) setWidth(w);
    };
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const selecting = (selectedIds?.size ?? 0) > 0;

  const indexMap = useMemo(() => {
    const m = new Map<string, number>();
    tiles.forEach((t, i) => m.set(t.id, i));
    return m;
  }, [tiles]);

  const groups = useMemo(() => {
    if (!groupByDay) {
      return [{ key: "all", label: "", location: "", items: tiles }];
    }
    const map = new Map<string, { key: string; label: string; cities: Set<string>; items: GridTile[] }>();
    for (const tile of tiles) {
      const k = tile.takenUnix ? dayKeyOf(tile.takenUnix, tile.localOffsetMinutes ?? 0) : "undated";
      let g = map.get(k);
      if (!g) {
        g = {
          key: k,
          label: tile.takenUnix ? formatDayHeading(tile.takenUnix, tile.localOffsetMinutes ?? 0) : "Undated",
          cities: new Set<string>(),
          items: [],
        };
        map.set(k, g);
      }
      if (tile.city) g.cities.add(tile.city);
      g.items.push(tile);
    }
    return Array.from(map.values()).map((g) => ({
      key: g.key,
      label: g.label,
      location: Array.from(g.cities).slice(0, 2).join(" · "),
      items: g.items,
    }));
  }, [groupByDay, tiles]);

  const handleTileClick = useCallback(
    (tile: GridTile, e: React.MouseEvent) => {
      const idx = indexMap.get(tile.id) ?? 0;
      if (selectable && (e.shiftKey || selecting || e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        if (e.shiftKey && lastClickedIdxRef.current !== null && onRangeSelect) {
          const lo = Math.min(lastClickedIdxRef.current, idx);
          const hi = Math.max(lastClickedIdxRef.current, idx);
          onRangeSelect(tiles.slice(lo, hi + 1).map((x) => x.id));
        } else {
          onToggleSelect?.(tile.id);
        }
        lastClickedIdxRef.current = idx;
        return;
      }
      lastClickedIdxRef.current = idx;
      onOpen(tile.id, idx);
    },
    [indexMap, onOpen, onRangeSelect, onToggleSelect, selectable, selecting, tiles],
  );

  if (tiles.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-border py-16 text-center text-text-secondary">
        <Icon name="photos" size={32} className="mb-2 opacity-50" />
        <p className="type-callout">{emptyLabel}</p>
      </div>
    );
  }

  return (
    <div ref={containerRef} className="flex flex-col gap-5">
      {groups.map((grp) => {
        const rows = computeJustifiedRows(
          grp.items.map((it) => ({ id: it.id, aspectRatio: it.aspectRatio })),
          width,
          targetRowHeight,
          gap,
        );
        const byId = new Map(grp.items.map((it) => [it.id, it]));
        const allGroupSelected =
          selectable && selectedIds && grp.items.length > 0 && grp.items.every((it) => selectedIds.has(it.id));

        return (
          <section key={grp.key} className="flex flex-col gap-1.5">
            {groupByDay && grp.label && (
              <div className="group/day flex items-center gap-2 pt-1">
                {selectable && onSelectGroup && (
                  <button
                    type="button"
                    aria-label={`Select ${grp.label}`}
                    onClick={() => onSelectGroup(grp.items.map((i) => i.id), !!allGroupSelected)}
                    className={`flex size-5 items-center justify-center rounded-full border transition ${
                      allGroupSelected
                        ? "border-accent bg-accent text-white"
                        : "border-border bg-surface text-transparent opacity-60 group-hover/day:opacity-100"
                    }`}
                  >
                    <Icon name="check" size={12} />
                  </button>
                )}
                <h3 className="type-callout font-semibold text-on-background">{grp.label}</h3>
                {grp.location && <span className="type-caption text-text-secondary">{grp.location}</span>}
              </div>
            )}
            <div className="flex flex-col" style={{ gap }}>
              {rows.map((row, rIdx) => (
                <div key={rIdx} className="flex" style={{ gap, height: row.height }}>
                  {row.tiles.map((layout) => {
                    const tile = byId.get(layout.id);
                    if (!tile) return null;
                    const isSel = selectedIds?.has(tile.id) ?? false;
                    const placeholder = tile.thumbhash ? thumbHashToDataURL(tile.thumbhash) : undefined;
                    const hoverVideoSrc = effectiveHoverPlay && hoveredId === tile.id ? tile.motionUrl || (tile.isVideo ? tile.streamUrl : undefined) : undefined;

                    return (
                      <div
                        key={tile.id}
                        role="button"
                        tabIndex={0}
                        onClick={(e) => handleTileClick(tile, e)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            onOpen(tile.id, indexMap.get(tile.id) ?? 0);
                          }
                        }}
                        onMouseEnter={() => setHoveredId(tile.id)}
                        onMouseLeave={() => setHoveredId((cur) => (cur === tile.id ? null : cur))}
                        style={{
                          width: layout.width,
                          height: layout.height,
                          backgroundImage: placeholder ? `url(${placeholder})` : undefined,
                          backgroundSize: "cover",
                        }}
                        className={`group relative shrink-0 cursor-pointer overflow-hidden rounded-md bg-surface-raised select-none transition-transform focus-visible:outline-2 focus-visible:outline-accent ${
                          isSel ? "ring-3 ring-accent scale-[0.96]" : ""
                        }`}
                      >
                        <img
                          src={tile.thumbUrl}
                          alt=""
                          loading="lazy"
                          decoding="async"
                          className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03]"
                        />
                        {hoverVideoSrc && (
                          <PhotoHlsVideo
                            src={hoverVideoSrc}
                            fallbackUrl={tile.asset?.originalUrl ? photoMediaUrl(server, tile.asset.originalUrl) : undefined}
                            server={server}
                            lockedToken={lockedToken}
                            autoPlay
                            controls={false}
                            muted
                            loop
                            playsInline
                            className="pointer-events-none absolute inset-0 h-full w-full object-cover"
                          />
                        )}

                        {/* Selection checkbox */}
                        {selectable && onToggleSelect && (
                          <button
                            type="button"
                            aria-label={isSel ? "Deselect photo" : "Select photo"}
                            onClick={(e) => {
                              e.stopPropagation();
                              const idx = indexMap.get(tile.id) ?? 0;
                              if (e.shiftKey && lastClickedIdxRef.current !== null && onRangeSelect) {
                                const lo = Math.min(lastClickedIdxRef.current, idx);
                                const hi = Math.max(lastClickedIdxRef.current, idx);
                                onRangeSelect(tiles.slice(lo, hi + 1).map((x) => x.id));
                              } else {
                                onToggleSelect(tile.id);
                              }
                              lastClickedIdxRef.current = idx;
                            }}
                            className={`absolute top-2 left-2 flex size-6 items-center justify-center rounded-full border transition ${
                              isSel
                                ? "border-accent bg-accent text-white opacity-100"
                                : "border-white/80 bg-black/35 text-transparent opacity-0 group-hover:opacity-100"
                            }`}
                          >
                            <Icon name="check" size={14} />
                          </button>
                        )}

                        {/* Top-right badges */}
                        <div className="pointer-events-none absolute top-1.5 right-1.5 flex items-center gap-1">
                          {(tile.stackCount ?? 0) > 1 && (
                            <span className="rounded bg-black/65 px-1.5 py-0.5 text-[10px] font-semibold text-white backdrop-blur-sm">
                              {tile.stackCount}
                            </span>
                          )}
                          {(tile.isLivePhoto || tile.isMotionPhoto) && (
                            <span className="rounded bg-black/65 px-1.5 py-0.5 text-[10px] font-semibold text-white backdrop-blur-sm">
                              LIVE
                            </span>
                          )}
                          {tile.isHDR && (
                            <span className="rounded bg-black/65 px-1 py-0.5 text-[10px] font-semibold text-amber-300 backdrop-blur-sm">
                              HDR
                            </span>
                          )}
                          {tile.isVideo && (
                            <span className="flex items-center gap-0.5 rounded bg-black/65 px-1.5 py-0.5 text-[10px] font-semibold text-white backdrop-blur-sm">
                              <Icon name="play" size={10} fill />
                              {formatPhotoDuration(tile.durationMs ?? 0)}
                            </span>
                          )}
                        </div>

                        {/* Bottom-left favorite & edited indicator */}
                        {(tile.isFavorite || tile.isEdited) && (
                          <div className="pointer-events-none absolute bottom-1.5 left-1.5 flex items-center gap-1 text-white drop-shadow">
                            {tile.isFavorite && <Icon name="favorite" size={14} fill className="text-rose-400" />}
                            {tile.isEdited && (
                              <span className="rounded bg-black/55 px-1 text-[9px] font-medium">Edited</span>
                            )}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              ))}
            </div>
          </section>
        );
      })}
    </div>
  );
}

/**
 * Floating bulk-action bar shown whenever 1+ photos are selected across any
 * photo screen (Timeline, Explore, Albums, People, Tags, Archive, Favorites,
 * Folders, Trash, Locked).
 */
export function PhotoSelectionBar({
  server,
  selectedIds,
  onClear,
  mode = "default",
  extraAction,
  tiles,
}: {
  server: ServerEntry | undefined;
  selectedIds: string[];
  onClear: () => void;
  mode?: "default" | "archive" | "trash" | "locked";
  extraAction?: React.ReactNode;
  tiles?: GridTile[];
}) {
  const { userSettings, lockedToken } = usePhotoSpace();
  const actions = usePhotoActions(server);
  const albums = usePhotoAlbums(server, false, selectedIds.length > 0).data ?? [];
  const tags = usePhotoTags(server, selectedIds.length > 0).data ?? [];

  const [showAlbumPicker, setShowAlbumPicker] = useState(false);
  const [showTagPicker, setShowTagPicker] = useState(false);
  const [newTagInput, setNewTagInput] = useState("");
  const [showShiftDate, setShowShiftDate] = useState(false);
  const [showLocationPicker, setShowLocationPicker] = useState(false);
  const [showShareModal, setShowShareModal] = useState(false);

  if (selectedIds.length === 0) return null;

  return (
    <>
      <div className="sticky top-2 z-30 mx-auto mb-3 flex flex-wrap items-center gap-1.5 rounded-2xl border border-border bg-surface-raised/95 px-3 py-2 shadow-level3 backdrop-blur-xl">
        <button
          type="button"
          onClick={onClear}
          className="flex items-center gap-1.5 rounded-lg px-2 py-1 type-callout font-semibold hover:bg-fill"
        >
          <Icon name="close" size={16} />
          <span>{selectedIds.length} selected</span>
        </button>

        <div className="mx-1 h-4 w-px bg-border" />

        {mode === "trash" ? (
          <>
            <button
              type="button"
              onClick={() => actions.restoreAssets.mutate(selectedIds, { onSuccess: onClear })}
              className="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-white hover:opacity-90"
            >
              Restore
            </button>
            <button
              type="button"
              onClick={() => {
                const needConfirm = userSettings?.confirmPermanentDelete ?? true;
                if (!needConfirm || confirm(`Permanently delete ${selectedIds.length} item(s)?`)) {
                  actions.deletePermanently.mutate(selectedIds, { onSuccess: onClear });
                }
              }}
              className="rounded-lg bg-danger px-3 py-1.5 text-xs font-medium text-white hover:opacity-90"
            >
              Delete forever
            </button>
          </>
        ) : (
          <>
            <button
              type="button"
              title="Favorite"
              onClick={() =>
                actions.updateAssets.mutate(
                  { itemIds: selectedIds, setFavorite: true, favorite: true, lockedToken },
                  { onSuccess: onClear },
                )
              }
              className="flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
            >
              <Icon name="favorite" size={15} /> Favorite
            </button>

            <div className="relative">
              <button
                type="button"
                onClick={() => {
                  setShowAlbumPicker((v) => !v);
                  setShowTagPicker(false);
                }}
                className="flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
              >
                <Icon name="collections" size={15} /> Album
              </button>
              {showAlbumPicker && (
                <div className="absolute left-0 top-full z-40 mt-1 w-56 rounded-xl border border-border bg-surface-raised p-2 shadow-level3">
                  <div className="mb-1 px-2 text-xs font-semibold text-text-secondary">Add to album</div>
                  <div className="max-h-48 overflow-y-auto">
                    {albums.map((al) => (
                      <button
                        key={al.id}
                        type="button"
                        onClick={() => {
                          actions.addAlbumAssets.mutate(
                            { albumId: al.id, itemIds: selectedIds },
                            {
                              onSuccess: () => {
                                setShowAlbumPicker(false);
                                onClear();
                              },
                            },
                          );
                        }}
                        className="flex w-full items-center justify-between rounded-lg px-2 py-1.5 text-left text-xs hover:bg-fill"
                      >
                        <span className="truncate">{al.name}</span>
                        <span className="text-text-tertiary">{al.assetCount}</span>
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>

            <div className="relative">
              <button
                type="button"
                onClick={() => {
                  setShowTagPicker((v) => !v);
                  setShowAlbumPicker(false);
                }}
                className="flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
              >
                # Tag
              </button>
              {showTagPicker && (
                <div className="absolute left-0 top-full z-40 mt-1 w-64 rounded-xl border border-border bg-surface-raised p-2 shadow-level3">
                  <form
                    onSubmit={async (e) => {
                      e.preventDefault();
                      const val = newTagInput.trim();
                      if (!val) return;
                      const created = await actions.createTag.mutateAsync({ value: val });
                      if (created.tag?.id) {
                        await actions.tagAssets.mutateAsync({ tagId: created.tag.id, itemIds: selectedIds });
                      }
                      setNewTagInput("");
                      setShowTagPicker(false);
                      onClear();
                    }}
                    className="mb-1.5 flex gap-1"
                  >
                    <input
                      value={newTagInput}
                      onChange={(e) => setNewTagInput(e.target.value)}
                      placeholder="New tag (e.g. Travel/Japan)"
                      className="min-w-0 flex-1 rounded-lg border border-border bg-surface px-2 py-1 text-xs"
                    />
                    <button type="submit" className="rounded-lg bg-accent px-2 py-1 text-xs text-white">
                      Add
                    </button>
                  </form>
                  <div className="max-h-40 overflow-y-auto">
                    {tags.map((tg) => (
                      <button
                        key={tg.id}
                        type="button"
                        onClick={() => {
                          actions.tagAssets.mutate(
                            { tagId: tg.id, itemIds: selectedIds },
                            {
                              onSuccess: () => {
                                setShowTagPicker(false);
                                onClear();
                              },
                            },
                          );
                        }}
                        className="flex w-full items-center justify-between rounded-lg px-2 py-1 text-left text-xs hover:bg-fill"
                      >
                        <span className="truncate">{tg.value}</span>
                        <span className="text-text-tertiary">{tg.assetCount}</span>
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>

            {selectedIds.length >= 2 && (
              <button
                type="button"
                onClick={() => actions.createStack.mutate(selectedIds, { onSuccess: onClear })}
                className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
              >
                Stack
              </button>
            )}

            {/* G-02: Manual Link / Unlink Live Photo when 1 photo + 1 video or 1 Live Photo is selected */}
            {tiles &&
              selectedIds.length === 2 &&
              (() => {
                const pair = selectedIds.map((id) => tiles.find((t) => t.id === id)).filter((x): x is GridTile => !!x);
                const still = pair.find((t) => !t.isVideo);
                const vid = pair.find((t) => t.isVideo);
                if (!still || !vid) return null;
                return (
                  <button
                    type="button"
                    onClick={() =>
                      actions.updateAssets.mutate(
                        { itemIds: [still.id], setLivePhotoVideoId: true, livePhotoVideoId: vid.id, lockedToken },
                        { onSuccess: onClear },
                      )
                    }
                    className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
                  >
                    Link Live Photo
                  </button>
                );
              })()}
            {tiles &&
              selectedIds.length === 1 &&
              tiles.find((t) => t.id === selectedIds[0])?.isLivePhoto && (
                <button
                  type="button"
                  onClick={() =>
                    actions.updateAssets.mutate(
                      { itemIds: [selectedIds[0]!], setLivePhotoVideoId: true, livePhotoVideoId: "", lockedToken },
                      { onSuccess: onClear },
                    )
                  }
                  className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
                >
                  Unlink Live
                </button>
              )}

            <button
              type="button"
              onClick={() => setShowShiftDate(true)}
              className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
            >
              Date/TZ
            </button>

            <button
              type="button"
              onClick={() => setShowLocationPicker(true)}
              className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
            >
              Location
            </button>

            <button
              type="button"
              onClick={() =>
                actions.updateAssets.mutate(
                  {
                    itemIds: selectedIds,
                    visibility:
                      mode === "archive" ? PhotoVisibility.TIMELINE : PhotoVisibility.ARCHIVE,
                    lockedToken,
                  },
                  { onSuccess: onClear },
                )
              }
              className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
            >
              {mode === "archive" ? "Unarchive" : "Archive"}
            </button>

            {mode !== "locked" ? (
              <button
                type="button"
                onClick={() =>
                  actions.updateAssets.mutate(
                    { itemIds: selectedIds, visibility: PhotoVisibility.LOCKED, lockedToken },
                    { onSuccess: onClear },
                  )
                }
                className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
              >
                Lock
              </button>
            ) : (
              <button
                type="button"
                onClick={() =>
                  actions.updateAssets.mutate(
                    { itemIds: selectedIds, visibility: PhotoVisibility.TIMELINE, lockedToken },
                    { onSuccess: onClear },
                  )
                }
                className="rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
              >
                Move out of Vault
              </button>
            )}

            <button
              type="button"
              onClick={() => setShowShareModal(true)}
              className="flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
            >
              <Icon name="share" size={14} /> Share
            </button>

            {server && (
              <button
                type="button"
                onClick={() =>
                  void downloadPhotosZip(server, {
                    itemIds: selectedIds,
                    includeMotion: userSettings?.includeMotionInDownload ?? true,
                    archiveSplitMb: userSettings?.archiveSplitMb,
                  })
                }
                className="flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-fill"
              >
                <Icon name="downloads" size={14} /> ZIP
              </button>
            )}

            {extraAction}

            <button
              type="button"
              onClick={() => actions.trashAssets.mutate(selectedIds, { onSuccess: onClear })}
              className="flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-danger hover:bg-danger/10"
            >
              <Icon name="trash" size={14} /> Trash
            </button>
          </>
        )}
      </div>

      {showShiftDate && (
        <ShiftDateDialog
          open={showShiftDate}
          count={selectedIds.length}
          onClose={() => setShowShiftDate(false)}
          onSubmit={(deltaMinutes, timeZone) => {
            actions.shiftAssetsTakenAt.mutate(
              { itemIds: selectedIds, deltaMinutes, timeZone },
              {
                onSuccess: () => {
                  setShowShiftDate(false);
                  onClear();
                },
              },
            );
          }}
        />
      )}

      {showLocationPicker && (
        <LocationPickerDialog
          open={showLocationPicker}
          server={server}
          onClose={() => setShowLocationPicker(false)}
          onConfirm={(lat, lon) => {
            actions.updateAssets.mutate(
              { itemIds: selectedIds, setCoords: true, latitude: lat, longitude: lon, lockedToken },
              {
                onSuccess: () => {
                  setShowLocationPicker(false);
                  onClear();
                },
              },
            );
          }}
        />
      )}

      {showShareModal && (
        <SharedLinkDialog
          open={showShareModal}
          server={server}
          itemIds={selectedIds}
          onClose={() => setShowShareModal(false)}
        />
      )}
    </>
  );
}

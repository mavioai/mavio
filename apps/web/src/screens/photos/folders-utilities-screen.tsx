// Physical Folders View (naturally separated by LibraryKind.Photos vs
// LibraryKind.HomeVideos) + Utilities (Duplicates Resolver, Large Files,
// Bulk Geolocation, Workflows Automation, Storage Stats, PIN-protected
// Locked Folder vault, and 30-day Trash).
import {
  formatPhotoBytes,
  formatPhotoMonth,
  photoMediaUrl,
  PhotoVisibility,
  type ServerEntry,
  type TimelineFilter,
  usePhotoActions,
  usePhotoDuplicates,
  usePhotoFolders,
  usePhotoLargeAssets,
  usePhotoSearch,
  usePhotoStorageStats,
  usePhotoTimeBucket,
  usePhotoTimeBuckets,
  usePhotoWorkflowLogs,
  usePhotoWorkflows,
  usePhotoWorkflowTemplates,
} from "@mavio/client-ts";
import { Link } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { JustifiedPhotoGrid, photoAssetToGridTile, PhotoSelectionBar } from "../../photos/justified-grid.tsx";
import { PhotoLightbox } from "../../photos/lightbox.tsx";
import { LocationPickerDialog } from "../../photos/map-view.tsx";
import { usePhotoSpace } from "../../photos/photo-context.tsx";
import { Button } from "../../ui.tsx";

function useSelection() {
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const toggle = useCallback((id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }, []);
  const addRange = useCallback((ids: string[]) => {
    setSelected((prev) => {
      const next = new Set(prev);
      ids.forEach((id) => next.add(id));
      return next;
    });
  }, []);
  const toggleGroup = useCallback((ids: string[], allSelected: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev);
      for (const id of ids) {
        if (allSelected) next.delete(id);
        else next.add(id);
      }
      return next;
    });
  }, []);
  const clear = useCallback(() => setSelected(new Set()), []);
  return { selected, selectedList: Array.from(selected), toggle, addRange, toggleGroup, clear };
}

export function PhotosFoldersScreen() {
  const { server } = usePhotoSpace();
  const [crumbs, setCrumbs] = useState<{ libraryId: string; parentId: string; name: string }[]>([]);
  const current = crumbs.at(-1);
  const folders = usePhotoFolders(server, current?.libraryId ?? "", current?.parentId ?? "");
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);
  const sel = useSelection();

  const folderList = folders.data?.folders ?? [];
  const assets = folders.data?.assets ?? [];
  const tiles = useMemo(() => assets.map((a) => photoAssetToGridTile(server, a)), [assets, server]);

  if (!server) return null;
  const photoLibs = folderList.filter((f) => f.libraryKind === "photos");
  const videoLibs = folderList.filter((f) => f.libraryKind === "home_videos");
  const atRoot = crumbs.length === 0;

  return (
    <div className="flex flex-1 flex-col gap-6 px-margin pt-4 pb-20">
      <header className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={() => {
            setCrumbs([]);
            sel.clear();
          }}
          className="type-title2 font-bold hover:text-accent-text"
        >
          {t("photos.folders")}
        </button>
        {crumbs.map((c, idx) => (
          <div key={`${c.libraryId}-${c.parentId}`} className="flex items-center gap-2 text-sm text-text-secondary">
            <span>/</span>
            <button
              type="button"
              onClick={() => {
                setCrumbs(crumbs.slice(0, idx + 1));
                sel.clear();
              }}
              className="hover:text-on-background"
            >
              {c.name}
            </button>
          </div>
        ))}
      </header>

      <PhotoSelectionBar server={server} selectedIds={sel.selectedList} onClear={sel.clear} />

      {atRoot ? (
        <div className="flex flex-col gap-6">
          <FolderGroup
            title={t("photos.onlyPhotos")}
            icon="photos"
            folders={photoLibs}
            server={server}
            onOpen={(f) => setCrumbs([{ libraryId: f.libraryId, parentId: f.itemId, name: f.name }])}
          />
          <FolderGroup
            title={t("photos.onlyVideos")}
            icon="homeVideos"
            folders={videoLibs}
            server={server}
            onOpen={(f) => setCrumbs([{ libraryId: f.libraryId, parentId: f.itemId, name: f.name }])}
          />
        </div>
      ) : (
        <div className="flex flex-col gap-5">
          {folderList.length > 0 && (
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
              {folderList.map((f) => (
                <button
                  key={f.itemId || f.libraryId}
                  type="button"
                  onClick={() => {
                    setCrumbs([...crumbs, { libraryId: f.libraryId, parentId: f.itemId, name: f.name }]);
                    sel.clear();
                  }}
                  className="flex items-center gap-3 rounded-2xl border border-border bg-surface-raised p-3 text-left hover:border-accent"
                >
                  <Icon name="folder" size={22} className="shrink-0 text-accent-text" />
                  <div className="min-w-0">
                    <div className="truncate text-sm font-medium">{f.name}</div>
                    <div className="text-xs text-text-secondary">{f.itemCount} items</div>
                  </div>
                </button>
              ))}
            </div>
          )}

          {tiles.length > 0 && (
            <JustifiedPhotoGrid
              tiles={tiles}
              selectedIds={sel.selected}
              onToggleSelect={sel.toggle}
              onRangeSelect={sel.addRange}
              onSelectGroup={sel.toggleGroup}
              onOpen={(_, idx) => setLightboxIdx(idx)}
            />
          )}
        </div>
      )}

      {lightboxIdx !== null && (
        <PhotoLightbox
          server={server}
          itemIds={assets.map((a) => a.itemId)}
          initialIndex={lightboxIdx}
          onClose={() => setLightboxIdx(null)}
        />
      )}
    </div>
  );
}

function FolderGroup({
  title,
  icon,
  folders,
  server,
  onOpen,
}: {
  title: string;
  icon: "photos" | "homeVideos";
  folders: { libraryId: string; itemId: string; name: string; path: string; itemCount: number; coverThumbUrl: string }[];
  server: ServerEntry;
  onOpen: (f: { libraryId: string; itemId: string; name: string }) => void;
}) {
  return (
    <section className="flex flex-col gap-3">
      <div className="flex items-center gap-2">
        <Icon name={icon} size={18} className="text-accent-text" />
        <h2 className="type-headline font-semibold">{title}</h2>
      </div>
      {folders.length === 0 ? (
        <p className="text-xs text-text-secondary">No {title.toLowerCase()} libraries configured yet.</p>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {folders.map((f) => (
            <button
              key={f.libraryId}
              type="button"
              onClick={() => onOpen(f)}
              className="flex items-center gap-3 overflow-hidden rounded-2xl border border-border bg-surface-raised p-3 text-left transition hover:border-accent"
            >
              <div className="size-14 shrink-0 overflow-hidden rounded-xl bg-fill">
                {f.coverThumbUrl ? (
                  <img src={photoMediaUrl(server, f.coverThumbUrl)} alt={f.name} className="h-full w-full object-cover" />
                ) : (
                  <div className="flex h-full w-full items-center justify-center text-text-tertiary">
                    <Icon name={icon} size={22} />
                  </div>
                )}
              </div>
              <div className="min-w-0">
                <div className="truncate type-callout font-semibold">{f.name}</div>
                <div className="truncate text-[11px] text-text-tertiary">{f.path}</div>
                <div className="text-xs text-text-secondary">{f.itemCount} items</div>
              </div>
            </button>
          ))}
        </div>
      )}
    </section>
  );
}

type UtilTab = "duplicates" | "large" | "geolocate" | "workflows" | "stats" | "locked" | "trash";

export function PhotosUtilitiesScreen() {
  const { server, lockedToken, setLockedToken, userSettings } = usePhotoSpace();
  const [tab, setTab] = useState<UtilTab>("duplicates");
  const [pin, setPin] = useState("");
  const [pinError, setPinError] = useState<string | null>(null);
  const [lightbox, setLightbox] = useState<{ ids: string[]; previewUrls?: string[]; index: number; token?: string } | null>(null);

  // Per-duplicate-group checked keep IDs
  const [dupKeep, setDupKeep] = useState<Record<string, Set<string>>>({});

  // Geolocation bulk picker
  const geoSel = useSelection();
  const [geoPickerOpen, setGeoPickerOpen] = useState(false);

  // Locked & Trash selection
  const lockedSel = useSelection();
  const trashSel = useSelection();
  const [trashIdsByMonth, setTrashIdsByMonth] = useState<Record<number, string[]>>({});
  const reportTrashMonthIds = useCallback((month: number, ids: string[]) => {
    setTrashIdsByMonth((prev) => {
      const existing = prev[month];
      if (existing && existing.length === ids.length && existing.every((v, i) => v === ids[i])) return prev;
      return { ...prev, [month]: ids };
    });
  }, []);

  // Workflows creation state (G-12: 6 triggers, multi-step action builder, templates & raw JSON)
  const [wfName, setWfName] = useState("");
  const [wfDesc, setWfDesc] = useState("");
  const [wfTrigger, setWfTrigger] = useState("asset.upload");
  const [wfSteps, setWfSteps] = useState<{ type: string; value: string }[]>([{ type: "add_tag", value: "" }]);
  const [wfCityFilter, setWfCityFilter] = useState("");
  const [wfCameraFilter, setWfCameraFilter] = useState("");
  const [wfFilenameFilter, setWfFilenameFilter] = useState("");
  const [wfMediaTypeFilter, setWfMediaTypeFilter] = useState("");
  const [wfExtraFilters, setWfExtraFilters] = useState<Record<string, unknown>>({});
  const [wfRawMode, setWfRawMode] = useState(false);
  const [wfRawFilters, setWfRawFilters] = useState("{}");
  const [wfRawActions, setWfRawActions] = useState('[{"type":"add_tag","value":""}]');
  const [wfError, setWfError] = useState<string | null>(null);
  const [wfLogId, setWfLogId] = useState<string | undefined>(undefined);

  const duplicates = usePhotoDuplicates(server, tab === "duplicates");
  const largeAssets = usePhotoLargeAssets(server, { limit: 100 }, tab === "large");
  const missingGps = usePhotoSearch(server, { withoutLocation: true, limit: 150 }, tab === "geolocate");
  const workflows = usePhotoWorkflows(server, tab === "workflows");
  const workflowTemplates = usePhotoWorkflowTemplates(server, tab === "workflows");
  const workflowLogs = usePhotoWorkflowLogs(server, tab === "workflows" ? wfLogId : undefined);
  const stats = usePhotoStorageStats(server, tab === "stats");
  const lockedBuckets = usePhotoTimeBuckets(
    server,
    { visibility: PhotoVisibility.LOCKED, lockedToken },
    tab === "locked" && !!lockedToken,
  );
  const trashBuckets = usePhotoTimeBuckets(server, { trashed: true }, tab === "trash");
  const allTrashIds = (trashBuckets.data ?? []).flatMap((b) => trashIdsByMonth[b.month] ?? []);
  const actions = usePhotoActions(server);

  const missingGpsAssets = missingGps.data?.assets ?? [];
  const missingGpsTiles = useMemo(
    () => missingGpsAssets.map((a) => photoAssetToGridTile(server, a)),
    [missingGpsAssets, server],
  );

  if (!server) return null;

  const getKeepSet = (groupId: string, suggestedId: string): Set<string> => {
    if (dupKeep[groupId]) return dupKeep[groupId];
    return suggestedId ? new Set([suggestedId]) : new Set();
  };

  const toggleDupItem = (groupId: string, suggestedId: string, itemId: string) => {
    setDupKeep((prev) => {
      const base = prev[groupId] ? new Set(prev[groupId]) : suggestedId ? new Set([suggestedId]) : new Set<string>();
      if (base.has(itemId)) base.delete(itemId);
      else base.add(itemId);
      return { ...prev, [groupId]: base };
    });
  };

  return (
    <div className="flex flex-1 flex-col gap-6 px-margin pt-4 pb-20">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="type-title2 font-bold">{t("photos.utilities")}</h1>
        <div className="flex flex-wrap gap-2">
          {(
            [
              ["duplicates", t("photos.duplicates")],
              ["large", "Large Files"],
              ["geolocate", "Missing GPS"],
              ["workflows", "Workflows"],
              ["stats", "Storage Stats"],
              ["locked", t("photos.lockedFolder")],
              ["trash", t("photos.trash")],
            ] as const
          ).map(([k, label]) => (
            <button
              key={k}
              type="button"
              onClick={() => setTab(k)}
              className={`rounded-full px-3.5 py-1.5 text-xs font-medium ${
                tab === k ? "bg-accent text-white" : "bg-fill text-text-secondary hover:text-on-background"
              }`}
            >
              {label}
            </button>
          ))}
        </div>
      </header>

      {/* 1. Interactive Duplicates Resolver */}
      {tab === "duplicates" && (
        <section className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-text-secondary">
              Visually identical or near-duplicate photos grouped by perceptual hash. Keeping one merges albums, tags, favorites, and GPS.
            </p>
            <div className="flex flex-wrap gap-2">
              {(duplicates.data?.length ?? 0) > 0 && (
                <Button
                  onClick={() => {
                    const decisions = duplicates.data!
                      .filter((g) => g.suggestedKeepItemId)
                      .map((g) => ({
                        groupId: g.groupId,
                        keepItemIds: [g.suggestedKeepItemId],
                        trashItemIds: g.assets.map((a) => a.itemId).filter((id) => id !== g.suggestedKeepItemId),
                      }));
                    if (decisions.length > 0) actions.resolveDuplicates.mutate(decisions);
                  }}
                  disabled={actions.resolveDuplicates.isPending}
                >
                  Deduplicate All ({duplicates.data!.length})
                </Button>
              )}
              <Button variant="secondary" onClick={() => actions.rescanDuplicates.mutate()} disabled={actions.rescanDuplicates.isPending}>
                Rescan
              </Button>
            </div>
          </div>

          {(duplicates.data?.length ?? 0) === 0 ? (
            <div className="rounded-2xl border border-border bg-surface-raised p-8 text-center text-sm text-text-secondary">
              No duplicate groups found.
            </div>
          ) : (
            duplicates.data!.map((g) => {
              const kept = getKeepSet(g.groupId, g.suggestedKeepItemId);
              const keepIds = Array.from(kept);
              const trashIds = g.assets.map((a) => a.itemId).filter((id) => !kept.has(id));
              return (
                <div key={g.groupId} className="flex flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-4">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-xs font-semibold">
                      {g.assets.length} similar items · Keeping {keepIds.length}, Trashing {trashIds.length}
                    </span>
                    <div className="flex flex-wrap gap-1.5">
                      <Button
                        disabled={keepIds.length === 0 || trashIds.length === 0 || actions.resolveDuplicates.isPending}
                        onClick={() =>
                          actions.resolveDuplicates.mutate([
                            { groupId: g.groupId, keepItemIds: keepIds, trashItemIds: trashIds },
                          ])
                        }
                      >
                        Keep Selected ({keepIds.length})
                      </Button>
                      <Button
                        variant="secondary"
                        onClick={() => actions.createStack.mutate(g.assets.map((a) => a.itemId))}
                      >
                        Stack All
                      </Button>
                      <Button
                        variant="secondary"
                        onClick={() => actions.dismissDuplicateGroup.mutate(g.groupId)}
                      >
                        Keep All / Dismiss
                      </Button>
                    </div>
                  </div>
                  <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
                    {g.assets.map((a, idx) => {
                      const isSuggested = a.itemId === g.suggestedKeepItemId;
                      const isKept = kept.has(a.itemId);
                      const maxPixels = Math.max(...g.assets.map((x) => x.width * x.height), 1);
                      const maxBytes = g.assets.reduce((acc, x) => (x.fileSize > acc ? x.fileSize : acc), 0n);
                      const bestRes = a.width * a.height === maxPixels && g.assets.some((x) => x.width * x.height !== maxPixels);
                      const bestSize = a.fileSize === maxBytes && g.assets.some((x) => x.fileSize !== maxBytes);
                      return (
                        <div
                          key={a.itemId}
                          className={`relative flex flex-col overflow-hidden rounded-xl border ${
                            isKept ? "border-accent ring-1 ring-accent" : "border-border opacity-75"
                          } bg-background`}
                        >
                          <button
                            type="button"
                            onClick={() =>
                              setLightbox({
                                ids: g.assets.map((x) => x.itemId),
                                previewUrls: g.assets.map((x) => x.previewUrl || x.thumbUrl),
                                index: idx,
                              })
                            }
                            className="aspect-square w-full overflow-hidden"
                          >
                            <img
                              src={photoMediaUrl(server, a.thumbUrl)}
                              alt={a.originalFileName}
                              className="h-full w-full object-cover"
                            />
                          </button>
                          <label className="absolute top-2 left-2 flex cursor-pointer items-center gap-1 rounded-full bg-black/70 px-2 py-0.5 text-[11px] font-medium text-white">
                            <input
                              type="checkbox"
                              checked={isKept}
                              onChange={() => toggleDupItem(g.groupId, g.suggestedKeepItemId, a.itemId)}
                            />
                            <span>{isKept ? "Keep" : "Trash"}</span>
                          </label>
                          <div className="p-2 text-[11px]">
                            <div className="truncate font-medium">{a.originalFileName}</div>
                            <div className="flex flex-wrap items-center gap-1 text-text-secondary">
                              <span className={bestRes ? "font-semibold text-emerald-400" : ""}>
                                {a.width}×{a.height}
                              </span>
                              <span>·</span>
                              <span className={bestSize ? "font-semibold text-emerald-400" : ""}>
                                {formatPhotoBytes(a.fileSize)}
                              </span>
                            </div>
                            <div className="truncate text-[10px] text-text-tertiary">
                              {[a.exif?.model, a.exif?.city, a.takenAt ? new Date(Number(a.takenAt.seconds) * 1000).toLocaleDateString() : ""]
                                .filter(Boolean)
                                .join(" · ") || "No EXIF"}
                            </div>
                            <div className="mt-1 flex flex-wrap gap-1">
                              {isSuggested && (
                                <span className="rounded bg-accent/15 px-1.5 py-0.5 text-[10px] font-semibold text-accent-text">
                                  Recommended
                                </span>
                              )}
                              {bestRes && (
                                <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-400">
                                  Highest Res
                                </span>
                              )}
                              {bestSize && (
                                <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-400">
                                  Largest File
                                </span>
                              )}
                            </div>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                  {/* Side-by-side EXIF & metadata diff comparison table (G-15) */}
                  <div className="overflow-x-auto rounded-xl border border-border bg-background text-[11px]">
                    <table className="w-full text-left">
                      <thead className="border-b border-border text-text-secondary">
                        <tr>
                          <th className="px-2.5 py-1.5">File</th>
                          <th className="px-2.5 py-1.5">Resolution</th>
                          <th className="px-2.5 py-1.5">Size</th>
                          <th className="px-2.5 py-1.5">Camera / Lens</th>
                          <th className="px-2.5 py-1.5">Taken</th>
                          <th className="px-2.5 py-1.5">Location</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-border">
                        {g.assets.map((a) => {
                          const ref = g.assets.find((x) => x.itemId === g.suggestedKeepItemId) ?? g.assets[0];
                          const diffRes = ref && (a.width !== ref.width || a.height !== ref.height);
                          const diffSize = ref && a.fileSize !== ref.fileSize;
                          const diffCam = ref && (a.exif?.model ?? "") !== (ref.exif?.model ?? "");
                          return (
                            <tr key={a.itemId} className={kept.has(a.itemId) ? "bg-accent/5" : "opacity-70"}>
                              <td className="max-w-44 truncate px-2.5 py-1 font-medium">{a.originalFileName}</td>
                              <td className={`px-2.5 py-1 font-mono ${diffRes ? "text-amber-400" : ""}`}>
                                {a.width}×{a.height} ({((a.width * a.height) / 1e6).toFixed(1)} MP)
                              </td>
                              <td className={`px-2.5 py-1 font-mono ${diffSize ? "text-amber-400" : ""}`}>
                                {formatPhotoBytes(a.fileSize)}
                              </td>
                              <td className={`px-2.5 py-1 ${diffCam ? "text-amber-400" : "text-text-secondary"}`}>
                                {[a.exif?.model, a.exif?.lensModel].filter(Boolean).join(" / ") || "—"}
                              </td>
                              <td className="px-2.5 py-1 text-text-secondary">
                                {a.takenAt ? new Date(Number(a.takenAt.seconds) * 1000).toLocaleString() : "—"}
                              </td>
                              <td className="px-2.5 py-1 text-text-secondary">
                                {[a.exif?.city, a.exif?.country].filter(Boolean).join(", ") || "—"}
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                </div>
              );
            })
          )}
        </section>
      )}

      {/* 2. Large Files */}
      {tab === "large" && (
        <section className="flex flex-col gap-3">
          <p className="text-xs text-text-secondary">
            Largest photos and home videos in your library to help reclaim storage space.
          </p>
          {(largeAssets.data?.assets.length ?? 0) === 0 ? (
            <div className="rounded-2xl border border-border bg-surface-raised p-8 text-center text-sm text-text-secondary">
              No assets found.
            </div>
          ) : (
            <div className="flex flex-col divide-y divide-border overflow-hidden rounded-2xl border border-border bg-surface-raised">
              {largeAssets.data!.assets.map((a, idx) => (
                <div key={a.itemId} className="flex items-center gap-3 p-3 text-xs">
                  <button
                    type="button"
                    onClick={() =>
                      setLightbox({
                        ids: largeAssets.data!.assets.map((x) => x.itemId),
                        index: idx,
                      })
                    }
                    className="size-14 shrink-0 overflow-hidden rounded-xl bg-fill"
                  >
                    <img src={photoMediaUrl(server, a.thumbUrl)} alt={a.originalFileName} className="h-full w-full object-cover" />
                  </button>
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-semibold">{a.originalFileName}</div>
                    <div className="text-text-secondary">
                      {a.width}×{a.height} · {a.exif?.model || a.exif?.city || "media"}
                    </div>
                  </div>
                  <div className="shrink-0 font-mono text-sm font-semibold">{formatPhotoBytes(a.fileSize)}</div>
                  <Button
                    variant="secondary"
                    onClick={() => actions.trashAssets.mutate([a.itemId])}
                    disabled={actions.trashAssets.isPending}
                  >
                    <Icon name="trash" size={14} />
                  </Button>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {/* 3. Bulk Geolocation (Missing GPS) */}
      {tab === "geolocate" && (
        <section className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-text-secondary">
              Photos and videos without GPS coordinates ({missingGpsAssets.length} loaded). Select items and drop a pin on the map to geotag in bulk.
            </p>
            <Button
              disabled={geoSel.selectedList.length === 0}
              onClick={() => setGeoPickerOpen(true)}
            >
              <Icon name="map" size={14} />
              <span>Set Location ({geoSel.selectedList.length})</span>
            </Button>
          </div>
          <PhotoSelectionBar server={server} selectedIds={geoSel.selectedList} onClear={geoSel.clear} />
          {missingGpsTiles.length === 0 ? (
            <div className="rounded-2xl border border-border bg-surface-raised p-8 text-center text-sm text-text-secondary">
              Every photo already has a GPS location!
            </div>
          ) : (
            <JustifiedPhotoGrid
              tiles={missingGpsTiles}
              selectedIds={geoSel.selected}
              onToggleSelect={geoSel.toggle}
              onRangeSelect={geoSel.addRange}
              onSelectGroup={geoSel.toggleGroup}
              onOpen={(_, idx) =>
                setLightbox({
                  ids: missingGpsAssets.map((a) => a.itemId),
                  index: idx,
                })
              }
            />
          )}
          <LocationPickerDialog
            open={geoPickerOpen}
            server={server}
            onClose={() => setGeoPickerOpen(false)}
            onConfirm={(lat, lon) => {
              actions.updateAssets.mutate(
                { itemIds: geoSel.selectedList, setCoords: true, latitude: lat, longitude: lon },
                {
                  onSuccess: () => {
                    setGeoPickerOpen(false);
                    geoSel.clear();
                  },
                },
              );
            }}
          />
        </section>
      )}

      {/* 4. Workflows Automation (G-12: Templates, 6 Triggers, Multi-Step Builder, Raw JSON & Duplicate) */}
      {tab === "workflows" && (
        <section className="flex flex-col gap-5">
          {/* Curated Templates Strip */}
          {(workflowTemplates.data?.length ?? 0) > 0 && (
            <div className="flex flex-col gap-2 rounded-2xl border border-border bg-surface-raised p-4 text-xs">
              <div className="font-semibold">Quick Start Templates</div>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {workflowTemplates.data!.map((tpl) => (
                  <button
                    key={tpl.key}
                    type="button"
                    onClick={() => {
                      setWfError(null);
                      setWfName(tpl.name);
                      setWfDesc(tpl.description);
                      setWfTrigger(tpl.trigger || "asset.upload");
                      setWfRawFilters(tpl.filtersJson || "{}");
                      setWfRawActions(tpl.actionsJson || "[]");
                      try {
                        const parsedF = JSON.parse(tpl.filtersJson || "{}") as Record<string, unknown>;
                        const { city, model, filenameContains, mediaType, ...rest } = parsedF;
                        setWfCityFilter(typeof city === "string" ? city : "");
                        setWfCameraFilter(typeof model === "string" ? model : "");
                        setWfFilenameFilter(typeof filenameContains === "string" ? filenameContains : "");
                        setWfMediaTypeFilter(typeof mediaType === "string" ? mediaType : "");
                        setWfExtraFilters(rest);
                        const parsedA = JSON.parse(tpl.actionsJson || "[]") as { type: string; value?: string }[];
                        if (Array.isArray(parsedA) && parsedA.length > 0) {
                          setWfSteps(parsedA.map((s) => ({ type: s.type || "add_tag", value: s.value ?? "" })));
                        }
                      } catch {
                        setWfRawMode(true);
                      }
                    }}
                    className="flex flex-col gap-1 rounded-xl border border-border bg-background p-3 text-left transition hover:border-accent"
                  >
                    <div className="font-semibold">{tpl.name}</div>
                    <div className="text-[11px] text-text-secondary">{tpl.description}</div>
                    <span className="mt-1 w-fit rounded bg-fill px-1.5 py-0.5 text-[10px] font-mono text-text-tertiary">
                      {tpl.trigger}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          )}

          <form
            className="flex flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-4 text-xs"
            onSubmit={(e) => {
              e.preventDefault();
              if (!wfName.trim()) return;
              setWfError(null);
              let filtersJson = wfRawFilters;
              let actionsJson = wfRawActions;
              if (wfRawMode) {
                try {
                  JSON.parse(filtersJson || "{}");
                  JSON.parse(actionsJson || "[]");
                } catch (err) {
                  setWfError(`Invalid JSON: ${err instanceof Error ? err.message : String(err)}`);
                  return;
                }
              } else {
                // P1-04: Preserve all template/advanced filter keys in Visual Builder mode!
                const filters: Record<string, unknown> = { ...wfExtraFilters };
                if (wfCityFilter.trim()) filters.city = wfCityFilter.trim();
                if (wfCameraFilter.trim()) filters.model = wfCameraFilter.trim();
                if (wfFilenameFilter.trim()) filters.filenameContains = wfFilenameFilter.trim();
                if (wfMediaTypeFilter.trim()) filters.mediaType = wfMediaTypeFilter.trim();
                filtersJson = JSON.stringify(filters);
                actionsJson = JSON.stringify(
                  wfSteps
                    .filter((s) => s.type)
                    .map((s) => ({ type: s.type, value: s.value.trim() })),
                );
              }
              actions.createWorkflow.mutate(
                {
                  name: wfName.trim(),
                  description: wfDesc.trim(),
                  trigger: wfTrigger,
                  enabled: true,
                  filtersJson,
                  actionsJson,
                },
                {
                  onSuccess: () => {
                    setWfName("");
                    setWfDesc("");
                    setWfSteps([{ type: "add_tag", value: "" }]);
                    setWfCityFilter("");
                    setWfCameraFilter("");
                    setWfFilenameFilter("");
                    setWfMediaTypeFilter("");
                    setWfExtraFilters({});
                    setWfRawFilters("{}");
                    setWfRawActions('[{"type":"add_tag","value":""}]');
                  },
                },
              );
            }}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="type-headline font-semibold">Create Photo Workflow</h2>
                <p className="text-text-secondary">
                  Chain multiple actions on upload, scan, metadata edit, OCR extraction, tagging, or manual run.
                </p>
              </div>
              <button
                type="button"
                onClick={() => {
                  setWfError(null);
                  if (!wfRawMode) {
                    const filters: Record<string, unknown> = { ...wfExtraFilters };
                    if (wfCityFilter.trim()) filters.city = wfCityFilter.trim();
                    if (wfCameraFilter.trim()) filters.model = wfCameraFilter.trim();
                    if (wfFilenameFilter.trim()) filters.filenameContains = wfFilenameFilter.trim();
                    if (wfMediaTypeFilter.trim()) filters.mediaType = wfMediaTypeFilter.trim();
                    setWfRawFilters(JSON.stringify(filters, null, 2));
                    setWfRawActions(JSON.stringify(wfSteps, null, 2));
                    setWfRawMode(true);
                  } else {
                    // P1-04: Bidirectionally parse Raw JSON back into Visual Builder state.
                    try {
                      const parsedF = JSON.parse(wfRawFilters || "{}") as Record<string, unknown>;
                      const { city, model, filenameContains, mediaType, ...rest } = parsedF;
                      setWfCityFilter(typeof city === "string" ? city : "");
                      setWfCameraFilter(typeof model === "string" ? model : "");
                      setWfFilenameFilter(typeof filenameContains === "string" ? filenameContains : "");
                      setWfMediaTypeFilter(typeof mediaType === "string" ? mediaType : "");
                      setWfExtraFilters(rest);
                      const parsedA = JSON.parse(wfRawActions || "[]") as { type: string; value?: string }[];
                      if (Array.isArray(parsedA) && parsedA.length > 0) {
                        setWfSteps(parsedA.map((s) => ({ type: s.type || "add_tag", value: s.value ?? "" })));
                      }
                      setWfRawMode(false);
                    } catch (err) {
                      setWfError(`Fix JSON before switching back: ${err instanceof Error ? err.message : String(err)}`);
                    }
                  }
                }}
                className="rounded-lg bg-fill px-2.5 py-1 text-[11px] font-medium hover:bg-fill-strong"
              >
                {wfRawMode ? "Visual Builder" : "Raw JSON"}
              </button>
            </div>
            {wfError && <p className="text-danger">{wfError}</p>}
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <input
                type="text"
                value={wfName}
                onChange={(e) => setWfName(e.target.value)}
                placeholder="Workflow name (e.g. Auto-tag Tokyo trips)"
                className="rounded-xl border border-border bg-background px-3 py-2 outline-none focus:border-accent"
              />
              <input
                type="text"
                value={wfDesc}
                onChange={(e) => setWfDesc(e.target.value)}
                placeholder="Description (optional)"
                className="rounded-xl border border-border bg-background px-3 py-2 outline-none focus:border-accent"
              />
              <select
                value={wfTrigger}
                onChange={(e) => setWfTrigger(e.target.value)}
                className="rounded-xl border border-border bg-background px-3 py-2 outline-none"
              >
                <option value="asset.upload">Trigger: On Upload</option>
                <option value="asset.scan">Trigger: On Library Scan</option>
                <option value="asset.metadata">Trigger: On Metadata Update</option>
                <option value="asset.ocr">Trigger: On OCR Indexed</option>
                <option value="asset.tagged">Trigger: On Asset Tagged</option>
                <option value="manual">Trigger: Manual Only</option>
              </select>
            </div>

            {wfRawMode ? (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <label className="flex flex-col gap-1">
                  <span className="text-text-secondary">Filters JSON</span>
                  <textarea
                    rows={4}
                    value={wfRawFilters}
                    onChange={(e) => setWfRawFilters(e.target.value)}
                    className="rounded-xl border border-border bg-background p-2 font-mono text-[11px] outline-none focus:border-accent"
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-text-secondary">Actions JSON</span>
                  <textarea
                    rows={4}
                    value={wfRawActions}
                    onChange={(e) => setWfRawActions(e.target.value)}
                    className="rounded-xl border border-border bg-background p-2 font-mono text-[11px] outline-none focus:border-accent"
                  />
                </label>
              </div>
            ) : (
              <>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
                  <input
                    type="text"
                    value={wfCityFilter}
                    onChange={(e) => setWfCityFilter(e.target.value)}
                    placeholder="Filter: City contains (optional)"
                    className="rounded-xl border border-border bg-background px-3 py-2 outline-none"
                  />
                  <input
                    type="text"
                    value={wfCameraFilter}
                    onChange={(e) => setWfCameraFilter(e.target.value)}
                    placeholder="Filter: Camera model (optional)"
                    className="rounded-xl border border-border bg-background px-3 py-2 outline-none"
                  />
                  <input
                    type="text"
                    value={wfFilenameFilter}
                    onChange={(e) => setWfFilenameFilter(e.target.value)}
                    placeholder="Filter: Filename contains (e.g. Screenshot)"
                    className="rounded-xl border border-border bg-background px-3 py-2 outline-none"
                  />
                  <select
                    value={wfMediaTypeFilter}
                    onChange={(e) => setWfMediaTypeFilter(e.target.value)}
                    className="rounded-xl border border-border bg-background px-3 py-2 outline-none"
                  >
                    <option value="">Filter: All Media Types</option>
                    <option value="image">Photos Only</option>
                    <option value="video">Home Videos Only</option>
                  </select>
                </div>
                {Object.keys(wfExtraFilters).length > 0 && (
                  <div className="flex items-center justify-between rounded-lg bg-background px-3 py-1.5 text-[11px] text-text-secondary">
                    <span>Extra template filters preserved: {JSON.stringify(wfExtraFilters)}</span>
                    <button
                      type="button"
                      onClick={() => setWfExtraFilters({})}
                      className="text-danger hover:underline"
                    >
                      Clear
                    </button>
                  </div>
                )}
                <div className="flex flex-col gap-2">
                  <div className="flex items-center justify-between">
                    <span className="font-semibold text-text-secondary">Action Steps ({wfSteps.length})</span>
                    <button
                      type="button"
                      onClick={() => setWfSteps((s) => [...s, { type: "add_tag", value: "" }])}
                      className="rounded-lg bg-fill px-2 py-0.5 text-[11px] hover:bg-fill-strong"
                    >
                      + Add Step
                    </button>
                  </div>
                  {wfSteps.map((step, idx) => (
                    <div key={idx} className="flex flex-wrap items-center gap-2">
                      <span className="w-5 text-center font-mono text-text-tertiary">{idx + 1}.</span>
                      <select
                        value={step.type}
                        onChange={(e) =>
                          setWfSteps((prev) => prev.map((s, i) => (i === idx ? { ...s, type: e.target.value } : s)))
                        }
                        className="rounded-xl border border-border bg-background px-3 py-1.5 outline-none"
                      >
                        <option value="add_tag">Add Tag</option>
                        <option value="add_to_album">Add to Album (ID)</option>
                        <option value="set_favorite">Mark Favorite</option>
                        <option value="archive">Archive</option>
                      </select>
                      <input
                        type="text"
                        value={step.value}
                        onChange={(e) =>
                          setWfSteps((prev) => prev.map((s, i) => (i === idx ? { ...s, value: e.target.value } : s)))
                        }
                        placeholder="Tag value or Album ID (optional for favorite/archive)"
                        className="min-w-0 flex-1 rounded-xl border border-border bg-background px-3 py-1.5 outline-none"
                      />
                      {wfSteps.length > 1 && (
                        <button
                          type="button"
                          onClick={() => setWfSteps((prev) => prev.filter((_, i) => i !== idx))}
                          className="rounded-lg bg-danger/15 px-2 py-1 text-danger"
                        >
                          ×
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              </>
            )}
            <div>
              <Button type="submit" disabled={!wfName.trim() || actions.createWorkflow.isPending}>
                Save Workflow
              </Button>
            </div>
          </form>

          <div className="flex flex-col gap-2">
            {(workflows.data ?? []).length === 0 ? (
              <div className="rounded-2xl border border-border bg-surface-raised p-6 text-center text-xs text-text-secondary">
                No workflows configured yet.
              </div>
            ) : (
              workflows.data!.map((wf) => (
                <div
                  key={wf.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-border bg-surface-raised p-4 text-xs"
                >
                  <div>
                    <div className="font-semibold">{wf.name}</div>
                    <div className="text-text-secondary">
                      Trigger: {wf.trigger} · {wf.enabled ? "Enabled" : "Disabled"}
                      {wf.description ? ` · ${wf.description}` : ""}
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    <Button
                      variant="secondary"
                      onClick={() => actions.runWorkflow.mutate({ workflowId: wf.id })}
                      disabled={actions.runWorkflow.isPending}
                    >
                      Run Now
                    </Button>
                    <Button
                      variant="secondary"
                      onClick={() => actions.duplicateWorkflow.mutate(wf.id)}
                      disabled={actions.duplicateWorkflow.isPending}
                    >
                      Duplicate
                    </Button>
                    <Button
                      variant="secondary"
                      onClick={() => setWfLogId(wfLogId === wf.id ? undefined : wf.id)}
                    >
                      Logs
                    </Button>
                    <Button
                      variant="secondary"
                      onClick={() =>
                        actions.updateWorkflow.mutate({
                          workflowId: wf.id,
                          name: wf.name,
                          description: wf.description,
                          trigger: wf.trigger,
                          setEnabled: true,
                          enabled: !wf.enabled,
                          filtersJson: wf.filtersJson,
                          actionsJson: wf.actionsJson,
                        })
                      }
                    >
                      {wf.enabled ? "Disable" : "Enable"}
                    </Button>
                    <Button variant="secondary" onClick={() => actions.deleteWorkflow.mutate(wf.id)}>
                      <Icon name="trash" size={13} />
                    </Button>
                  </div>
                </div>
              ))
            )}
          </div>

          {(workflowLogs.data?.length ?? 0) > 0 && (
            <div className="rounded-2xl border border-border bg-surface-raised p-4 text-xs">
              <h3 className="mb-2 font-semibold">Recent Execution Logs</h3>
              <div className="flex flex-col gap-1.5">
                {workflowLogs.data!.slice(0, 20).map((log) => (
                  <div key={log.id} className="flex items-center justify-between rounded-lg bg-background px-3 py-1.5">
                    <span>
                      Asset {log.itemId.slice(0, 8)}… · {log.status} {log.message ? `— ${log.message}` : ""}
                    </span>
                    <span className="text-text-tertiary">
                      {log.createTime ? new Date(Number(log.createTime.seconds) * 1000).toLocaleString() : ""}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </section>
      )}

      {/* 5. Storage Stats */}
      {tab === "stats" && stats.data && (
        <section className="grid grid-cols-2 gap-4 sm:grid-cols-3">
          {[
            { label: t("photos.onlyPhotos"), value: String(stats.data.totalPhotos), sub: formatPhotoBytes(stats.data.photoBytes) },
            { label: t("photos.onlyVideos"), value: String(stats.data.totalVideos), sub: formatPhotoBytes(stats.data.videoBytes) },
            { label: t("photos.lockedFolder"), value: String(stats.data.lockedCount), sub: "PIN protected" },
            { label: t("photos.trash"), value: String(stats.data.trashedCount), sub: "Auto-purged after 30 days" },
            ...((userSettings?.quotaBytes ?? 0n) > 0n
              ? [
                  {
                    label: "Storage Quota",
                    value: `${Math.min(100, Math.round((Number(stats.data.photoBytes + stats.data.videoBytes) / Number(userSettings!.quotaBytes)) * 100))}%`,
                    sub: `${formatPhotoBytes(stats.data.photoBytes + stats.data.videoBytes)} / ${formatPhotoBytes(userSettings!.quotaBytes)}`,
                  },
                ]
              : []),
          ].map((card) => (
            <div key={card.label} className="rounded-2xl border border-border bg-surface-raised p-5">
              <div className="text-xs text-text-secondary">{card.label}</div>
              <div className="mt-1 type-title1 font-bold">{card.value}</div>
              <div className="mt-1 text-xs text-text-tertiary">{card.sub}</div>
            </div>
          ))}
        </section>
      )}

      {/* 6. PIN-Protected Locked Folder */}
      {tab === "locked" && (
        <section className="flex flex-col gap-4">
          {!lockedToken ? (
            <form
              className="mx-auto flex w-full max-w-sm flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-6"
              onSubmit={(e) => {
                e.preventDefault();
                setPinError(null);
                actions.unlockLockedFolder.mutate(pin, {
                  onSuccess: (res) => {
                    setLockedToken(
                      res.lockedToken,
                      res.expiresAt ? new Date(Number(res.expiresAt.seconds) * 1000) : undefined,
                    );
                    setPin("");
                  },
                  onError: (err) => setPinError(err instanceof Error ? err.message : String(err)),
                });
              }}
            >
              <Icon name="lock" size={28} className="text-accent-text" />
              <h2 className="type-headline font-semibold">{t("photos.lockedFolder")}</h2>
              <p className="text-xs text-text-secondary">{t("photos.unlockPrompt")}</p>
              <input
                type="password"
                value={pin}
                onChange={(e) => setPin(e.target.value)}
                placeholder="PIN or account password"
                className="rounded-xl border border-border bg-background px-3 py-2 text-sm outline-none focus:border-accent"
              />
              {pinError && <p className="text-xs text-danger">{pinError}</p>}
              <Button type="submit" disabled={!pin || actions.unlockLockedFolder.isPending}>
                Unlock
              </Button>
              <Link to="/photos/settings" className="text-center text-xs text-accent-text hover:underline">
                Manage Locked Folder PIN in Settings
              </Link>
            </form>
          ) : (
            <div className="flex flex-col gap-4">
              <div className="flex items-center justify-between">
                <span className="inline-flex items-center gap-2 text-xs text-emerald-400">
                  <Icon name="unlock" size={14} /> Unlocked (auto-locks in 15 min)
                </span>
                <Button variant="secondary" onClick={() => setLockedToken(undefined)}>
                  <Icon name="lock" size={14} /> Lock Now
                </Button>
              </div>
              <PhotoSelectionBar
                server={server}
                selectedIds={lockedSel.selectedList}
                onClear={lockedSel.clear}
                mode="locked"
              />
              {(lockedBuckets.data?.length ?? 0) === 0 ? (
                <div className="rounded-2xl border border-border bg-surface-raised p-8 text-center text-sm text-text-secondary">
                  Locked Folder is empty.
                </div>
              ) : (
                <div className="flex flex-col gap-6">
                  {lockedBuckets.data!.map((b) => (
                    <UtilityMonthGrid
                      key={b.month}
                      server={server}
                      month={b.month}
                      filter={{ visibility: PhotoVisibility.LOCKED, lockedToken }}
                      sel={lockedSel}
                      onOpen={(ids, previewUrls, idx) => setLightbox({ ids, previewUrls, index: idx, token: lockedToken })}
                    />
                  ))}
                </div>
              )}
            </div>
          )}
        </section>
      )}

      {/* 7. 30-day Soft-Delete Trash */}
      {tab === "trash" && (
        <section className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-text-secondary">
              Trashed items are automatically removed after 30 days.
            </p>
            {(trashBuckets.data?.length ?? 0) > 0 && (
              <div className="flex gap-2">
                <Button
                  variant="secondary"
                  disabled={actions.restoreAllTrash.isPending}
                  onClick={() => actions.restoreAllTrash.mutate()}
                >
                  {t("photos.restore")} All{allTrashIds.length > 0 ? ` (${allTrashIds.length}+)` : ""}
                </Button>
                <Button
                  variant="secondary"
                  onClick={() => {
                    const needConfirm = userSettings?.confirmPermanentDelete ?? true;
                    if (!needConfirm || confirm("Permanently empty all trashed photos and videos? This cannot be undone.")) {
                      actions.emptyTrash.mutate();
                    }
                  }}
                >
                  {t("photos.emptyTrash")}
                </Button>
              </div>
            )}
          </div>
          <PhotoSelectionBar
            server={server}
            selectedIds={trashSel.selectedList}
            onClear={trashSel.clear}
            mode="trash"
          />
          {(trashBuckets.data?.length ?? 0) === 0 ? (
            <div className="rounded-2xl border border-border bg-surface-raised p-8 text-center text-sm text-text-secondary">
              Trash is empty.
            </div>
          ) : (
            <div className="flex flex-col gap-6">
              {trashBuckets.data!.map((b) => (
                <UtilityMonthGrid
                  key={b.month}
                  server={server}
                  month={b.month}
                  filter={{ trashed: true }}
                  sel={trashSel}
                  isTrash
                  onRestore={(id) => actions.restoreAssets.mutate([id])}
                  onLoadedIds={reportTrashMonthIds}
                />
              ))}
            </div>
          )}
        </section>
      )}

      {lightbox && (
        <PhotoLightbox
          server={server}
          itemIds={lightbox.ids}
          previewUrls={lightbox.previewUrls}
          initialIndex={lightbox.index}
          lockedToken={lightbox.token}
          onClose={() => setLightbox(null)}
        />
      )}
    </div>
  );
}

function UtilityMonthGrid({
  server,
  month,
  filter,
  sel,
  isTrash,
  onOpen,
  onRestore,
  onLoadedIds,
}: {
  server: ServerEntry;
  month: number;
  filter: TimelineFilter;
  sel: ReturnType<typeof useSelection>;
  isTrash?: boolean;
  onOpen?: (ids: string[], previewUrls: string[], idx: number) => void;
  onRestore?: (id: string) => void;
  onLoadedIds?: (month: number, ids: string[]) => void;
}) {
  const bucket = usePhotoTimeBucket(server, month, filter, month > 0);
  const data = bucket.data;
  useEffect(() => {
    if (data && onLoadedIds) {
      onLoadedIds(month, data.itemIds);
    }
  }, [data, month, onLoadedIds]);

  const tiles = useMemo(() => {
    if (!data) return [];
    return data.itemIds.map((id, i) => ({
      id,
      aspectRatio: data.ratios[i] || 1.33,
      thumbUrl: photoMediaUrl(server, data.thumbUrls[i]),
      thumbhash: data.thumbhashes[i],
      takenUnix: Number(data.localTakenUnix[i] ?? 0),
      localOffsetMinutes: data.localOffsetMinutes[i] ?? 0,
      city: data.cities[i],
      durationMs: data.durationMs[i],
      isVideo: ((data.flags[i] ?? 0) & 1) !== 0,
      isFavorite: ((data.flags[i] ?? 0) & 2) !== 0,
    }));
  }, [data, server]);

  if (!data || data.itemIds.length === 0) return null;

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between">
        <h3 className="text-xs font-semibold text-text-secondary">
          {formatPhotoMonth(month)} ({data.itemIds.length})
        </h3>
        {isTrash && onRestore && (
          <button
            type="button"
            onClick={() => data.itemIds.forEach((id) => onRestore(id))}
            className="text-xs text-accent-text hover:underline"
          >
            Restore Month
          </button>
        )}
      </div>
      <JustifiedPhotoGrid
        tiles={tiles}
        selectedIds={sel.selected}
        onToggleSelect={sel.toggle}
        onRangeSelect={sel.addRange}
        onSelectGroup={sel.toggleGroup}
        groupByDay={false}
        onOpen={(_, idx) => {
          if (!isTrash) onOpen?.(data.itemIds, data.previewUrls, idx);
        }}
      />
    </div>
  );
}

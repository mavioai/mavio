// Photos & Home Videos Timeline (docs/photos.md §8–§9):
// - Memories story strip at top (On This Day, Birthdays, Smart Trips, Year in Review)
// - Media filter pills (All · Photos · Home Videos · Favorites · Partner)
// - Justified-row masonry grid per YYYYMM bucket with instant ThumbHash placeholders
// - Proportional draggable Scrubber Rail with floating date pill + G Jump-to-Date calendar
// - Shift+Click range select, Ctrl/⌘+A select all, full PhotoSelectionBar
// - Living-Room TV Photo Cinema home view
import {
  computeJustifiedRows,
  formatPhotoDuration,
  formatPhotoMonth,
  PHOTO_FLAG_FAVORITE,
  PHOTO_FLAG_HDR,
  PHOTO_FLAG_LIVE_PHOTO,
  PHOTO_FLAG_MOTION_PHOTO,
  PHOTO_FLAG_STACKED,
  PHOTO_FLAG_VIDEO,
  type PhotoAsset,
  PhotoMediaType,
  photoMediaUrl,
  type ServerEntry,
  thumbHashToDataURL,
  type TimelineFilter,
  usePhotoActions,
  usePhotoAlbums,
  usePhotoMemories,
  usePhotoTimeBucket,
  usePhotoTimeBuckets,
} from "@mavio/client-ts";
import { Link } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { CinemaSlideshow } from "../../photos/cinema-slideshow.tsx";
import { type GridTile, PhotoSelectionBar } from "../../photos/justified-grid.tsx";
import { PhotoLightbox } from "../../photos/lightbox.tsx";
import { JumpToDateDialog } from "../../photos/modals.tsx";
import { usePhotoSpace } from "../../photos/photo-context.tsx";
import { usePrefs } from "../../prefs.ts";
import { Button } from "../../ui.tsx";

export function PhotosTimelineScreen() {
  const { tv } = usePrefs();
  const { server, enqueueFiles } = usePhotoSpace();
  if (!server) {
    return (
      <div className="flex flex-1 items-center justify-center p-10 text-text-secondary">
        {t("photos.empty")}
      </div>
    );
  }
  if (tv) {
    return <TvPhotosHome server={server} />;
  }
  return <DesktopTimeline server={server} onDropFiles={enqueueFiles} />;
}

/** 10-foot Living-Room TV Photo Cinema home view (docs/photos.md §9). */
function TvPhotosHome({ server }: { server: ServerEntry }) {
  const memories = usePhotoMemories(server, true);
  const albums = usePhotoAlbums(server);
  const buckets = usePhotoTimeBuckets(server, { withPartners: true });
  const latestMonth = buckets.data?.[0]?.month ?? 0;
  const latestBucket = usePhotoTimeBucket(server, latestMonth, { withPartners: true }, latestMonth > 0);
  const [slideshow, setSlideshow] = useState<{ title: string; itemIds: string[]; assets?: PhotoAsset[] } | null>(null);

  return (
    <div className="flex flex-col gap-10 px-margin pb-16">
      <section className="flex items-center justify-between gap-4">
        <div>
          <h1 className="type-title1 font-bold">{t("photos.title")}</h1>
          <p className="mt-1 type-body text-text-secondary">{t("photos.memories")}</p>
        </div>
        {latestBucket.data && latestBucket.data.itemIds.length > 0 && (
          <Button
            onClick={() =>
              setSlideshow({
                title: formatPhotoMonth(latestMonth),
                itemIds: latestBucket.data!.itemIds,
              })
            }
          >
            <Icon name="play" size={18} />
            <span>{t("photos.slideshow")}</span>
          </Button>
        )}
      </section>

      {/* Memories Carousel */}
      {(memories.data?.length ?? 0) > 0 && (
        <section className="flex flex-col gap-4">
          <h2 className="type-title2 font-semibold">{t("photos.memories")}</h2>
          <div className="flex gap-5 overflow-x-auto pb-2">
            {memories.data!.map((m) => {
              const cover = m.assets[0];
              return (
                <button
                  key={m.id}
                  type="button"
                  onClick={() =>
                    setSlideshow({
                      title: m.title,
                      itemIds: m.assets.map((a) => a.itemId),
                      assets: m.assets,
                    })
                  }
                  className="group relative h-64 w-96 shrink-0 overflow-hidden rounded-3xl bg-surface-raised text-left ring-2 ring-transparent transition focus-visible:scale-[1.03] focus-visible:ring-accent"
                >
                  {cover && (
                    <img
                      src={photoMediaUrl(server, cover.previewUrl || cover.thumbUrl)}
                      alt={m.title}
                      className="h-full w-full object-cover transition duration-500 group-hover:scale-105"
                    />
                  )}
                  <div className="absolute inset-0 bg-gradient-to-t from-black/85 via-black/20 to-transparent" />
                  <div className="absolute inset-x-0 bottom-0 p-5 text-white">
                    <div className="type-title3 font-bold">{m.title}</div>
                    <div className="text-sm text-white/80">
                      {m.subtitle} · {m.assets.length}
                    </div>
                  </div>
                </button>
              );
            })}
          </div>
        </section>
      )}

      {/* Family Albums */}
      {(albums.data?.length ?? 0) > 0 && (
        <section className="flex flex-col gap-4">
          <h2 className="type-title2 font-semibold">{t("photos.albums")}</h2>
          <div className="grid grid-cols-2 gap-5 md:grid-cols-3 lg:grid-cols-4">
            {albums.data!.map((al) => (
              <Link
                key={al.id}
                to="/photos/albums/$albumId"
                params={{ albumId: al.id }}
                className="group relative aspect-[4/3] overflow-hidden rounded-2xl bg-surface-raised ring-2 ring-transparent transition focus-visible:scale-[1.03] focus-visible:ring-accent"
              >
                {al.coverThumbUrl && (
                  <img
                    src={photoMediaUrl(server, al.coverThumbUrl)}
                    alt={al.name}
                    className="h-full w-full object-cover transition duration-300 group-hover:scale-105"
                  />
                )}
                <div className="absolute inset-0 bg-gradient-to-t from-black/80 via-transparent to-transparent" />
                <div className="absolute inset-x-0 bottom-0 p-4 text-white">
                  <div className="truncate type-headline">{al.name}</div>
                  <div className="text-xs text-white/75">{al.assetCount} items</div>
                </div>
              </Link>
            ))}
          </div>
        </section>
      )}

      {slideshow && (
        <CinemaSlideshow
          server={server}
          title={slideshow.title}
          itemIds={slideshow.itemIds}
          assets={slideshow.assets}
          onClose={() => setSlideshow(null)}
        />
      )}
    </div>
  );
}

function DesktopTimeline({
  server,
  onDropFiles,
}: {
  server: ServerEntry;
  onDropFiles: (files: FileList | File[]) => void;
}) {
  const [mediaFilter, setMediaFilter] = useState<"all" | "photos" | "videos">("all");
  const [favoriteOnly, setFavoriteOnly] = useState(false);
  const [withPartners, setWithPartners] = useState(true);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const lastClickedRef = useRef<string | null>(null);
  const [loadedMonthIds, setLoadedMonthIds] = useState<Record<number, string[]>>({});
  const [loadedMonthTiles, setLoadedMonthTiles] = useState<Record<number, GridTile[]>>({});
  const [lightbox, setLightbox] = useState<{ ids: string[]; previewUrls?: string[]; index: number } | null>(null);
  const [slideshow, setSlideshow] = useState<{ title: string; itemIds: string[]; assets?: PhotoAsset[]; startIndex?: number } | null>(null);
  const [jumpOpen, setJumpOpen] = useState(false);
  const [scrubLabel, setScrubLabel] = useState<string | null>(null);
  const [scrubTopPct, setScrubTopPct] = useState<number>(0);
  const [focusedBucketIdx, setFocusedBucketIdx] = useState<number>(0);
  const deepLinkHandledRef = useRef(false);

  const fileInputRef = useRef<HTMLInputElement>(null);
  const containerRef = useRef<HTMLDivElement>(null);
  const railRef = useRef<HTMLDivElement>(null);
  const [containerWidth, setContainerWidth] = useState(960);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width;
      if (w && w > 120) setContainerWidth(Math.floor(w));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const filter = useMemo<TimelineFilter>(
    () => ({
      mediaType:
        mediaFilter === "photos"
          ? PhotoMediaType.IMAGE
          : mediaFilter === "videos"
            ? PhotoMediaType.VIDEO
            : PhotoMediaType.UNSPECIFIED,
      favoriteOnly,
      withPartners,
      withStacks: true,
    }),
    [favoriteOnly, mediaFilter, withPartners],
  );

  const { userSettings, openQuickSearch } = usePhotoSpace();
  const buckets = usePhotoTimeBuckets(server, filter);
  const memoriesEnabled = userSettings?.memoriesEnabled ?? true;
  const memories = usePhotoMemories(server, false, memoriesEnabled);
  const actions = usePhotoActions(server);

  const reportLoadedIds = useCallback((month: number, ids: string[], tiles: GridTile[]) => {
    setLoadedMonthIds((prev) => {
      const cur = prev[month];
      if (cur && cur.length === ids.length && cur.every((v, i) => v === ids[i])) return prev;
      return { ...prev, [month]: ids };
    });
    setLoadedMonthTiles((prev) => {
      const cur = prev[month];
      if (cur && cur.length === tiles.length && cur.every((v, i) => v.id === tiles[i]?.id && v.isVideo === tiles[i]?.isVideo && v.isLivePhoto === tiles[i]?.isLivePhoto)) {
        return prev;
      }
      return { ...prev, [month]: tiles };
    });
  }, []);

  const flatLoadedIds = useMemo(
    () => (buckets.data ?? []).flatMap((b) => loadedMonthIds[b.month] ?? []),
    [buckets.data, loadedMonthIds],
  );
  const flatLoadedTiles = useMemo(
    () => (buckets.data ?? []).flatMap((b) => loadedMonthTiles[b.month] ?? []),
    [buckets.data, loadedMonthTiles],
  );

  // G-05: Auto-open Lightbox when navigated with ?asset=<itemId>
  useEffect(() => {
    if (deepLinkHandledRef.current || lightbox) return;
    const params = new URLSearchParams(window.location.search);
    const assetParam = params.get("asset");
    if (!assetParam) return;
    deepLinkHandledRef.current = true;
    const idx = flatLoadedIds.indexOf(assetParam);
    if (idx >= 0) {
      setLightbox({ ids: flatLoadedIds, index: idx });
    } else {
      setLightbox({ ids: [assetParam], index: 0 });
    }
  }, [flatLoadedIds, lightbox]);

  const toggleSelect = useCallback(
    (id: string, shiftKey = false) => {
      if (shiftKey && lastClickedRef.current && flatLoadedIds.length > 0) {
        const a = flatLoadedIds.indexOf(lastClickedRef.current);
        const b = flatLoadedIds.indexOf(id);
        if (a !== -1 && b !== -1) {
          const lo = Math.min(a, b);
          const hi = Math.max(a, b);
          const range = flatLoadedIds.slice(lo, hi + 1);
          setSelected((prev) => {
            const next = new Set(prev);
            range.forEach((x) => next.add(x));
            return next;
          });
          lastClickedRef.current = id;
          return;
        }
      }
      lastClickedRef.current = id;
      setSelected((prev) => {
        const next = new Set(prev);
        if (next.has(id)) next.delete(id);
        else next.add(id);
        return next;
      });
    },
    [flatLoadedIds],
  );

  const toggleMonthSelect = useCallback((ids: string[]) => {
    setSelected((prev) => {
      const allSelected = ids.length > 0 && ids.every((id) => prev.has(id));
      const next = new Set(prev);
      for (const id of ids) {
        if (allSelected) next.delete(id);
        else next.add(id);
      }
      return next;
    });
  }, []);

  const selectedIds = Array.from(selected);
  const bucketList = buckets.data ?? [];
  const totalCount = useMemo(() => bucketList.reduce((acc, b) => acc + b.count, 0), [bucketList]);

  const scrollToMonth = useCallback((month: number) => {
    document.getElementById(`photo-month-${month}`)?.scrollIntoView({ behavior: "smooth", block: "start" });
  }, []);

  // Keyboard shortcuts: G = Jump to Date, d/m/y = step buckets/months/years (G-11),
  // Ctrl/⌘+A = Select All loaded, Escape = Clear selection.
  // P2-06: Suppress when any modal/dialog is open (JumpToDateDialog, QuickSearchModal, ShortcutsDialog).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (lightbox || slideshow || jumpOpen) return;
      if (document.querySelector('dialog[open], [role="dialog"]')) return;
      if (e.key === "g" || e.key === "G") {
        e.preventDefault();
        setJumpOpen(true);
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "a") {
        if (flatLoadedIds.length > 0) {
          e.preventDefault();
          setSelected(new Set(flatLoadedIds));
        }
      } else if (e.key === "Escape" && selected.size > 0) {
        setSelected(new Set());
      } else if (!e.metaKey && !e.ctrlKey && !e.altKey && bucketList.length > 0) {
        const lower = e.key.toLowerCase();
        const dir = e.shiftKey ? -1 : 1;
        if (lower === "m" || lower === "d") {
          e.preventDefault();
          const nextIdx = Math.max(0, Math.min(bucketList.length - 1, focusedBucketIdx + dir));
          setFocusedBucketIdx(nextIdx);
          const target = bucketList[nextIdx];
          if (target) scrollToMonth(target.month);
        } else if (lower === "y") {
          e.preventDefault();
          const curYear = Math.floor((bucketList[focusedBucketIdx]?.month ?? bucketList[0]!.month) / 100);
          let nextIdx = focusedBucketIdx;
          if (dir > 0) {
            const found = bucketList.findIndex((b, idx) => idx > focusedBucketIdx && Math.floor(b.month / 100) !== curYear);
            if (found >= 0) nextIdx = found;
          } else {
            for (let i = focusedBucketIdx - 1; i >= 0; i--) {
              if (Math.floor(bucketList[i]!.month / 100) !== curYear) {
                nextIdx = i;
                break;
              }
            }
          }
          setFocusedBucketIdx(nextIdx);
          const target = bucketList[nextIdx];
          if (target) scrollToMonth(target.month);
        }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [bucketList, flatLoadedIds, focusedBucketIdx, jumpOpen, lightbox, scrollToMonth, selected.size, slideshow]);

  const years = useMemo(() => {
    const seen = new Set<number>();
    const out: { year: number; firstMonth: number; offsetPct: number }[] = [];
    let running = 0;
    for (const b of bucketList) {
      const y = Math.floor(b.month / 100);
      if (!seen.has(y)) {
        seen.add(y);
        out.push({
          year: y,
          firstMonth: b.month,
          offsetPct: totalCount > 0 ? (running / totalCount) * 100 : 0,
        });
      }
      running += b.count;
    }
    return out;
  }, [bucketList, totalCount]);

  const scrubAtClientY = useCallback(
    (clientY: number, jump: boolean) => {
      const rail = railRef.current;
      if (!rail || bucketList.length === 0) return;
      const rect = rail.getBoundingClientRect();
      const ratio = Math.max(0, Math.min(1, (clientY - rect.top) / Math.max(1, rect.height)));
      setScrubTopPct(ratio * 100);
      let targetIdx = Math.min(bucketList.length - 1, Math.floor(ratio * bucketList.length));
      if (totalCount > 0) {
        const targetCount = ratio * totalCount;
        let acc = 0;
        for (let i = 0; i < bucketList.length; i++) {
          acc += bucketList[i]!.count;
          if (acc >= targetCount) {
            targetIdx = i;
            break;
          }
        }
      }
      const b = bucketList[targetIdx];
      if (!b) return;
      setScrubLabel(formatPhotoMonth(b.month));
      if (jump) {
        document.getElementById(`photo-month-${b.month}`)?.scrollIntoView({ behavior: "auto", block: "start" });
      }
    },
    [bucketList, totalCount],
  );

  return (
    <div className="relative flex min-h-0 flex-1 flex-col gap-5 px-margin pt-4 pb-20">
      {/* Hidden upload picker */}
      <input
        ref={fileInputRef}
        type="file"
        multiple
        accept="image/*,video/*,.heic,.heif,.dng,.cr2,.cr3,.arw,.nef,.raf"
        className="hidden"
        onChange={(e) => {
          if (e.target.files?.length) {
            onDropFiles(e.target.files);
            e.target.value = "";
          }
        }}
      />

      {/* Header bar + Filter pills */}
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="mr-2 type-title2 font-bold">{t("photos.title")}</h1>
          {(
            [
              ["all", t("photos.allMedia")],
              ["photos", t("photos.onlyPhotos")],
              ["videos", t("photos.onlyVideos")],
            ] as const
          ).map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setMediaFilter(key)}
              className={`rounded-full px-3.5 py-1.5 text-xs font-medium transition ${
                mediaFilter === key
                  ? "bg-accent text-white"
                  : "bg-fill text-text-secondary hover:bg-fill-secondary hover:text-on-background"
              }`}
            >
              {label}
            </button>
          ))}
          <button
            type="button"
            onClick={() => setFavoriteOnly((f) => !f)}
            aria-pressed={favoriteOnly}
            className={`inline-flex items-center gap-1 rounded-full px-3.5 py-1.5 text-xs font-medium transition ${
              favoriteOnly ? "bg-rose-500 text-white" : "bg-fill text-text-secondary hover:text-on-background"
            }`}
          >
            <Icon name="favorite" fill={favoriteOnly} size={13} />
            <span>{t("photos.favorites")}</span>
          </button>
          <button
            type="button"
            onClick={() => setWithPartners((p) => !p)}
            aria-pressed={withPartners}
            className={`inline-flex items-center gap-1 rounded-full px-3.5 py-1.5 text-xs font-medium transition ${
              withPartners ? "bg-fill-selected text-on-background" : "bg-fill text-text-secondary"
            }`}
          >
            <Icon name="users" size={13} />
            <span>{t("photos.partnerToggle")}</span>
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" onClick={openQuickSearch} title="Quick Search (⌘K)">
            <Icon name="search" size={15} />
            <span>Search (⌘K)</span>
          </Button>
          <Button variant="secondary" onClick={() => setJumpOpen(true)} title="Jump to date (G)">
            <Icon name="activity" size={15} />
            <span>Jump (G)</span>
          </Button>
          <Link
            to="/photos/memories"
            className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-fill px-3 text-xs font-medium hover:bg-fill-secondary"
          >
            <Icon name="sparkles" size={14} />
            <span>{t("photos.memories")}</span>
          </Link>
          <Button onClick={() => fileInputRef.current?.click()}>
            <Icon name="upload" size={16} />
            <span>{t("photos.upload")}</span>
          </Button>
        </div>
      </header>

      {/* Memories Story Strip (gated by userSettings.memoriesEnabled, P1-09) */}
      {memoriesEnabled && (memories.data?.length ?? 0) > 0 && (
        <section aria-label={t("photos.memories")} className="flex gap-3 overflow-x-auto pb-1">
          {memories.data!.map((m) => {
            const cover = m.assets[0];
            return (
              <button
                key={m.id}
                type="button"
                onClick={() => {
                  actions.updateMemory.mutate({ id: m.id, seen: true, saved: m.saved });
                  setSlideshow({
                    title: m.title,
                    itemIds: m.assets.map((a) => a.itemId),
                    assets: m.assets,
                  });
                }}
                className="group relative h-36 w-56 shrink-0 overflow-hidden rounded-2xl bg-surface-raised text-left shadow-level1"
              >
                {cover && (
                  <img
                    src={photoMediaUrl(server, cover.thumbUrl)}
                    alt={m.title}
                    className="h-full w-full object-cover transition duration-500 group-hover:scale-105"
                  />
                )}
                <div className="absolute inset-0 bg-gradient-to-t from-black/80 via-black/15 to-transparent" />
                <div className="absolute inset-x-0 bottom-0 p-3 text-white">
                  <div className="truncate type-callout font-semibold">{m.title}</div>
                  <div className="truncate text-[11px] text-white/75">{m.subtitle}</div>
                </div>
              </button>
            );
          })}
        </section>
      )}

      {/* Full Immich-grade Multi-select Action Bar (with G-02 Link/Unlink Live Photo) */}
      <PhotoSelectionBar
        server={server}
        selectedIds={selectedIds}
        tiles={flatLoadedTiles}
        onClear={() => setSelected(new Set())}
      />

      {/* Main Columnar Month Buckets + Proportional Draggable Scrubber Rail */}
      <div className="relative flex min-w-0 gap-4">
        <div ref={containerRef} className="flex min-w-0 flex-1 flex-col gap-7">
          {buckets.isSuccess && bucketList.length === 0 && (
            <div className="flex flex-col items-center justify-center gap-3 rounded-3xl border border-dashed border-border py-20 text-center">
              <Icon name="photos" size={40} className="text-text-tertiary" />
              <p className="max-w-md type-body text-text-secondary">{t("photos.empty")}</p>
              <Button onClick={() => fileInputRef.current?.click()}>
                <Icon name="upload" size={16} />
                <span>{t("photos.upload")}</span>
              </Button>
            </div>
          )}

          {bucketList.map((b, idx) => (
            <MonthBucketSection
              key={b.month}
              server={server}
              month={b.month}
              count={b.count}
              eager={idx < 2}
              filter={filter}
              containerWidth={containerWidth}
              selected={selected}
              onToggleSelect={toggleSelect}
              onToggleMonthSelect={toggleMonthSelect}
              onLoadedIds={reportLoadedIds}
              onOpenLightbox={(ids, previewUrls, itemIdx) => setLightbox({ ids, previewUrls, index: itemIdx })}
              onStartSlideshow={(title, ids) => setSlideshow({ title, itemIds: ids })}
            />
          ))}
        </div>

        {/* Proportional Draggable Scrubber Rail with Floating Date Pill */}
        {bucketList.length > 1 && (
          <div className="sticky top-16 hidden h-[calc(100vh-8rem)] w-12 shrink-0 select-none lg:flex lg:flex-col lg:items-end">
            <div
              ref={railRef}
              role="slider"
              aria-label="Timeline date scrubber"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.round(scrubTopPct)}
              tabIndex={0}
              onPointerDown={(e) => {
                e.currentTarget.setPointerCapture(e.pointerId);
                scrubAtClientY(e.clientY, true);
              }}
              onPointerMove={(e) => {
                scrubAtClientY(e.clientY, e.buttons === 1);
              }}
              onPointerLeave={() => setScrubLabel(null)}
              onPointerUp={() => setScrubLabel(null)}
              className="relative h-full w-10 cursor-ns-resize rounded-full bg-surface-raised/60 px-1 py-2 backdrop-blur-md"
            >
              {years.map((y) => (
                <button
                  key={y.year}
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    scrollToMonth(y.firstMonth);
                  }}
                  style={{ top: `${Math.min(94, Math.max(2, y.offsetPct))}%` }}
                  className="absolute right-1 -translate-y-1/2 rounded px-1 text-[10px] font-semibold text-text-secondary hover:bg-fill hover:text-on-background"
                >
                  {y.year}
                </button>
              ))}
              {scrubLabel && (
                <div
                  style={{ top: `${Math.min(95, Math.max(5, scrubTopPct))}%` }}
                  className="pointer-events-none absolute right-12 -translate-y-1/2 whitespace-nowrap rounded-full bg-accent px-3 py-1 text-xs font-semibold text-white shadow-level2"
                >
                  {scrubLabel}
                </div>
              )}
            </div>
          </div>
        )}
      </div>

      <JumpToDateDialog
        open={jumpOpen}
        server={server}
        onClose={() => setJumpOpen(false)}
        onJumpMonth={(month) => {
          setJumpOpen(false);
          scrollToMonth(month);
        }}
      />

      {lightbox && (
        <PhotoLightbox
          server={server}
          itemIds={lightbox.ids}
          previewUrls={lightbox.previewUrls}
          initialIndex={lightbox.index}
          onClose={() => setLightbox(null)}
          onLaunchSlideshow={(startIdx) => {
            setSlideshow({ title: t("photos.title"), itemIds: lightbox.ids, startIndex: startIdx });
            setLightbox(null);
          }}
        />
      )}

      {slideshow && (
        <CinemaSlideshow
          server={server}
          title={slideshow.title}
          itemIds={slideshow.itemIds}
          assets={slideshow.assets}
          initialIndex={slideshow.startIndex}
          onClose={() => setSlideshow(null)}
        />
      )}
    </div>
  );
}

function MonthBucketSection({
  server,
  month,
  count,
  eager,
  filter,
  containerWidth,
  selected,
  onToggleSelect,
  onToggleMonthSelect,
  onLoadedIds,
  onOpenLightbox,
  onStartSlideshow,
}: {
  server: ServerEntry;
  month: number;
  count: number;
  eager: boolean;
  filter: TimelineFilter;
  containerWidth: number;
  selected: Set<string>;
  onToggleSelect: (id: string, shiftKey?: boolean) => void;
  onToggleMonthSelect: (ids: string[]) => void;
  onLoadedIds: (month: number, ids: string[], tiles: GridTile[]) => void;
  onOpenLightbox: (ids: string[], previewUrls: string[], idx: number) => void;
  onStartSlideshow: (title: string, ids: string[]) => void;
}) {
  const sectionRef = useRef<HTMLElement>(null);
  const [visible, setVisible] = useState(eager);

  useEffect(() => {
    if (visible) return;
    const el = sectionRef.current;
    if (!el || typeof IntersectionObserver === "undefined") {
      setVisible(true);
      return;
    }
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setVisible(true);
          io.disconnect();
        }
      },
      { rootMargin: "600px 0px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [visible]);

  const bucket = usePhotoTimeBucket(server, month, filter, visible);
  const label = formatPhotoMonth(month);
  const data = bucket.data;

  useEffect(() => {
    if (data?.itemIds) {
      const monthTiles: GridTile[] = data.itemIds.map((id, i) => {
        const flags = data.flags[i] ?? 0;
        return {
          id,
          aspectRatio: data.ratios[i] || 1.33,
          thumbUrl: photoMediaUrl(server, data.thumbUrls[i]),
          isVideo: (flags & PHOTO_FLAG_VIDEO) !== 0,
          isFavorite: (flags & PHOTO_FLAG_FAVORITE) !== 0,
          isLivePhoto: (flags & PHOTO_FLAG_LIVE_PHOTO) !== 0,
          isMotionPhoto: (flags & PHOTO_FLAG_MOTION_PHOTO) !== 0,
          isHDR: (flags & PHOTO_FLAG_HDR) !== 0,
          durationMs: data.durationMs[i] ?? 0,
        };
      });
      onLoadedIds(month, data.itemIds, monthTiles);
    }
  }, [data, month, onLoadedIds, server]);

  const rows = useMemo(() => {
    if (!data) return [];
    const inputs = data.itemIds.map((id, i) => ({
      id,
      aspectRatio: data.ratios[i] || 1.33,
    }));
    return computeJustifiedRows(inputs, containerWidth, 210, 4);
  }, [containerWidth, data]);

  const allSelected = !!(data && data.itemIds.length > 0 && data.itemIds.every((id) => selected.has(id)));

  // Estimated height placeholder so the Scrubber & scrollbars stay accurate before load.
  const estCols = Math.max(2, Math.floor(containerWidth / 240));
  const estHeight = Math.max(180, Math.ceil(count / estCols) * 214);

  return (
    <section
      ref={sectionRef}
      id={`photo-month-${month}`}
      className="flex flex-col gap-2.5"
      style={!data ? { minHeight: estHeight } : undefined}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          {data && data.itemIds.length > 0 && (
            <button
              type="button"
              onClick={() => onToggleMonthSelect(data.itemIds)}
              aria-label={allSelected ? `Deselect ${label}` : `Select ${label}`}
              className={`flex size-5 items-center justify-center rounded-full border transition ${
                allSelected ? "border-accent bg-accent text-white" : "border-border bg-fill text-transparent hover:border-accent"
              }`}
            >
              <Icon name="check" size={11} />
            </button>
          )}
          <h2 className="type-headline font-semibold">{label}</h2>
          <span className="text-xs text-text-tertiary">{count}</span>
        </div>
        {data && data.itemIds.length > 0 && (
          <button
            type="button"
            onClick={() => onStartSlideshow(label, data.itemIds)}
            className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs text-text-secondary hover:bg-fill hover:text-on-background"
          >
            <Icon name="play" size={12} />
            <span>{t("photos.slideshow")}</span>
          </button>
        )}
      </div>

      {bucket.isLoading && (
        <div className="grid grid-cols-4 gap-1">
          {Array.from({ length: Math.min(count, 8) }).map((_, i) => (
            <div key={i} className="h-44 animate-pulse rounded-lg bg-fill" />
          ))}
        </div>
      )}

      {data && (
        <div className="flex flex-col gap-1">
          {rows.map((row, rIdx) => (
            <div key={rIdx} className="flex gap-1">
              {row.tiles.map((tile) => {
                const flags = data.flags[tile.index] ?? 0;
                const isVideo = (flags & PHOTO_FLAG_VIDEO) !== 0;
                const isFav = (flags & PHOTO_FLAG_FAVORITE) !== 0;
                const isLive = (flags & (PHOTO_FLAG_LIVE_PHOTO | PHOTO_FLAG_MOTION_PHOTO)) !== 0;
                const isHdr = (flags & PHOTO_FLAG_HDR) !== 0;
                const isStacked = (flags & PHOTO_FLAG_STACKED) !== 0;
                const stackCount = data.stackCounts[tile.index] ?? 0;
                const durationMs = data.durationMs[tile.index] ?? 0;
                const isChecked = selected.has(tile.id);
                const placeholder = thumbHashToDataURL(data.thumbhashes[tile.index]);
                const thumbUrl = photoMediaUrl(server, data.thumbUrls[tile.index]);

                return (
                  <div
                    key={tile.id}
                    style={{ width: tile.width, height: tile.height }}
                    className={`group relative shrink-0 overflow-hidden rounded-lg bg-surface-raised ${
                      isChecked ? "ring-2 ring-accent ring-offset-2 ring-offset-background" : ""
                    }`}
                  >
                    <button
                      type="button"
                      onClick={(e) => {
                        if (selected.size > 0 || e.shiftKey) onToggleSelect(tile.id, e.shiftKey);
                        else onOpenLightbox(data.itemIds, data.previewUrls, tile.index);
                      }}
                      className="block h-full w-full text-left"
                    >
                      <img
                        src={thumbUrl}
                        alt=""
                        loading="lazy"
                        decoding="async"
                        style={placeholder ? { backgroundImage: `url("${placeholder}")`, backgroundSize: "cover" } : undefined}
                        className={`h-full w-full object-cover transition duration-200 ${
                          isChecked ? "scale-95 rounded-md" : "group-hover:scale-[1.02]"
                        }`}
                      />
                    </button>

                    {/* Selection checkbox */}
                    <button
                      type="button"
                      aria-label={isChecked ? "Deselect" : "Select"}
                      onClick={(e) => {
                        e.stopPropagation();
                        onToggleSelect(tile.id, e.shiftKey);
                      }}
                      className={`absolute top-2 left-2 flex size-6 items-center justify-center rounded-full border transition ${
                        isChecked
                          ? "border-accent bg-accent text-white opacity-100"
                          : "border-white/70 bg-black/35 text-transparent opacity-0 group-hover:opacity-100"
                      }`}
                    >
                      <Icon name="check" size={13} />
                    </button>

                    {/* Top-right badges */}
                    <div className="pointer-events-none absolute top-2 right-2 flex items-center gap-1">
                      {isLive && (
                        <span className="rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-semibold text-white backdrop-blur-xs">
                          LIVE
                        </span>
                      )}
                      {isHdr && (
                        <span className="rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-semibold text-amber-300 backdrop-blur-xs">
                          HDR
                        </span>
                      )}
                      {isStacked && stackCount > 1 && (
                        <span className="inline-flex items-center gap-0.5 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                          <Icon name="collections" size={11} /> {stackCount}
                        </span>
                      )}
                    </div>

                    {/* Bottom badges: Favorite & Video duration */}
                    <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-center justify-between bg-gradient-to-t from-black/60 to-transparent px-2 py-1.5 text-[11px] text-white">
                      <span>{isFav && <Icon name="favorite" fill size={13} className="text-rose-400" />}</span>
                      {isVideo && (
                        <span className="inline-flex items-center gap-1 font-medium">
                          <Icon name="play" size={11} />
                          {durationMs > 0 ? formatPhotoDuration(durationMs) : "Video"}
                        </span>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

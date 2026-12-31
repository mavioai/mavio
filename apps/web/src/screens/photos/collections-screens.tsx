// Dedicated Immich-parity Photos screens:
// Map, Archive, Favorites, Recently Added, Tags, Places, People Directory &
// Management (hide/show, closest-people merge, cluster groups), Partner
// Timeline, and Memories Archive + Interactive Story Viewer.
import {
  PhotoMediaType,
  PhotoMemoryKind,
  photoMediaUrl,
  PhotoVisibility,
  type ServerEntry,
  useCurrentUser,
  usePhotoActions,
  usePhotoClosestPeople,
  usePhotoClusterGroups,
  usePhotoMemories,
  usePhotoPartners,
  usePhotoPeople,
  usePhotoPlaces,
  usePhotoSearch,
  usePhotoTags,
  usePhotoTimeBucket,
  usePhotoTimeBuckets,
  useUsers,
} from "@mavio/client-ts";
import { Link, useParams } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useState } from "react";

import { Icon } from "../../icon.tsx";
import { PhotoHlsVideo } from "../../photos/hls-video.tsx";
import { JustifiedPhotoGrid, photoAssetToGridTile, PhotoSelectionBar } from "../../photos/justified-grid.tsx";
import { PhotoLightbox } from "../../photos/lightbox.tsx";
import { PhotoMapView } from "../../photos/map-view.tsx";
import { BirthdayConfetti } from "../../photos/modals.tsx";
import { usePhotoSpace } from "../../photos/photo-context.tsx";
import { Button } from "../../ui.tsx";

function useGridSelection() {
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

// ============================================================================
// 1. /photos/map — Full-Page Interactive MapLibre GL Slippy Map
// ============================================================================

export function PhotosMapScreen() {
  const { server } = usePhotoSpace();
  const [lightbox, setLightbox] = useState<{ ids: string[]; idx: number } | null>(null);

  return (
    <div className="flex h-[calc(100vh-3.5rem)] flex-col gap-3 p-4">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="type-title2 font-bold">Photo Map</h1>
          <p className="text-xs text-text-secondary">Interactive world map with offline geocoding and cluster drawer</p>
        </div>
        <Link to="/photos/places" className="rounded-xl bg-fill px-3 py-1.5 text-xs font-medium hover:bg-fill-strong">
          Browse by Places
        </Link>
      </div>
      <PhotoMapView
        server={server}
        onOpenAsset={(id, list) => setLightbox({ ids: list, idx: Math.max(0, list.indexOf(id)) })}
      />
      {lightbox && server && (
        <PhotoLightbox
          server={server}
          itemIds={lightbox.ids}
          initialIndex={lightbox.idx}
          onClose={() => setLightbox(null)}
        />
      )}
    </div>
  );
}

// ============================================================================
// 2. /photos/archive — Archived Photos
// ============================================================================

export function PhotosArchiveScreen() {
  const sel = useGridSelection();
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);

  return (
    <VisibilityPhotoCollectionScreen
      visibility={PhotoVisibility.ARCHIVE}
      title="Archive"
      mode="archive"
      sel={sel}
      lightboxIdx={lightboxIdx}
      setLightboxIdx={setLightboxIdx}
    />
  );
}

function VisibilityPhotoCollectionScreen({
  visibility,
  title,
  mode,
  sel,
  lightboxIdx,
  setLightboxIdx,
}: {
  visibility: PhotoVisibility;
  title: string;
  mode: "archive" | "default";
  sel: ReturnType<typeof useGridSelection>;
  lightboxIdx: number | null;
  setLightboxIdx: (i: number | null) => void;
}) {
  const { server } = usePhotoSpace();
  const buckets = usePhotoTimeBuckets(server, { visibility }).data ?? [];
  const firstMonth = buckets[0]?.month ?? 0;
  const [activeMonth, setActiveMonth] = useState<number>(0);
  const month = activeMonth || firstMonth;
  const bucket = usePhotoTimeBucket(server, month, { visibility }, month > 0).data;

  const tiles = useMemo(() => {
    if (!bucket) return [];
    return bucket.itemIds.map((id, i) => ({
      id,
      aspectRatio: bucket.ratios[i] || 1.33,
      thumbUrl: photoMediaUrl(server, bucket.thumbUrls[i]),
      thumbhash: bucket.thumbhashes[i],
      takenUnix: Number(bucket.localTakenUnix[i] ?? 0),
      localOffsetMinutes: bucket.localOffsetMinutes[i] ?? 0,
      city: bucket.cities[i],
      durationMs: bucket.durationMs[i],
      isVideo: ((bucket.flags[i] ?? 0) & 1) !== 0,
      isFavorite: ((bucket.flags[i] ?? 0) & 2) !== 0,
    }));
  }, [bucket, server]);

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 p-4 sm:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="type-title2 font-bold">{title}</h1>
        {buckets.length > 1 && (
          <div className="flex flex-wrap gap-1.5">
            {buckets.map((b) => (
              <button
                key={b.month}
                type="button"
                onClick={() => setActiveMonth(b.month)}
                className={`rounded-lg px-2.5 py-1 text-xs font-medium ${
                  month === b.month ? "bg-accent text-white" : "bg-fill text-text-secondary"
                }`}
              >
                {Math.floor(b.month / 100)}-{String(b.month % 100).padStart(2, "0")} ({b.count})
              </button>
            ))}
          </div>
        )}
      </div>

      <PhotoSelectionBar server={server} selectedIds={sel.selectedList} onClear={sel.clear} mode={mode} />

      <JustifiedPhotoGrid
        tiles={tiles}
        selectedIds={sel.selected}
        onToggleSelect={sel.toggle}
        onRangeSelect={sel.addRange}
        onSelectGroup={sel.toggleGroup}
        groupByDay
        onOpen={(_, idx) => setLightboxIdx(idx)}
        emptyLabel={`No photos in ${title}`}
      />

      {lightboxIdx !== null && server && (
        <PhotoLightbox
          server={server}
          itemIds={tiles.map((t) => t.id)}
          initialIndex={lightboxIdx}
          onClose={() => setLightboxIdx(null)}
        />
      )}
    </div>
  );
}

// ============================================================================
// 3. /photos/favorites — Favorite Photos
// ============================================================================

export function PhotosFavoritesScreen() {
  const { server } = usePhotoSpace();
  const sel = useGridSelection();
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);
  const res = usePhotoSearch(server, { favoriteOnly: true, limit: 200 });
  const tiles = useMemo(
    () => (res.data?.assets ?? []).map((a) => photoAssetToGridTile(server, a)),
    [res.data?.assets, server],
  );

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 p-4 sm:p-6">
      <div className="flex items-center justify-between">
        <h1 className="type-title2 font-bold">Favorites ({res.data?.total ?? 0})</h1>
      </div>
      <PhotoSelectionBar server={server} selectedIds={sel.selectedList} onClear={sel.clear} />
      <JustifiedPhotoGrid
        tiles={tiles}
        selectedIds={sel.selected}
        onToggleSelect={sel.toggle}
        onRangeSelect={sel.addRange}
        onSelectGroup={sel.toggleGroup}
        groupByDay
        onOpen={(_, idx) => setLightboxIdx(idx)}
        emptyLabel="Star photos to collect your favorites here"
      />
      {lightboxIdx !== null && server && (
        <PhotoLightbox
          server={server}
          itemIds={tiles.map((t) => t.id)}
          initialIndex={lightboxIdx}
          onClose={() => setLightboxIdx(null)}
        />
      )}
    </div>
  );
}

// ============================================================================
// 4. /photos/recently-added — Recently Uploaded / Imported Photos
// ============================================================================

export function PhotosRecentlyAddedScreen() {
  const { server } = usePhotoSpace();
  const sel = useGridSelection();
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);
  const res = usePhotoSearch(server, { orderBy: "created_at", orderAsc: false, limit: 200 });
  const tiles = useMemo(
    () => (res.data?.assets ?? []).map((a) => photoAssetToGridTile(server, a)),
    [res.data?.assets, server],
  );

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 p-4 sm:p-6">
      <h1 className="type-title2 font-bold">Recently Added</h1>
      <PhotoSelectionBar server={server} selectedIds={sel.selectedList} onClear={sel.clear} />
      <JustifiedPhotoGrid
        tiles={tiles}
        selectedIds={sel.selected}
        onToggleSelect={sel.toggle}
        onRangeSelect={sel.addRange}
        onOpen={(_, idx) => setLightboxIdx(idx)}
        emptyLabel="No recent uploads yet"
      />
      {lightboxIdx !== null && server && (
        <PhotoLightbox
          server={server}
          itemIds={tiles.map((t) => t.id)}
          initialIndex={lightboxIdx}
          onClose={() => setLightboxIdx(null)}
        />
      )}
    </div>
  );
}

// ============================================================================
// 5. /photos/tags — Hierarchical Tag Tree & Tag Browser
// ============================================================================

export function PhotosTagsScreen() {
  const { server } = usePhotoSpace();
  const actions = usePhotoActions(server);
  const tags = usePhotoTags(server).data ?? [];
  const [selectedTagId, setSelectedTagId] = useState<string>("");
  const [newTag, setNewTag] = useState("");
  const [newColor, setNewColor] = useState("#3b82f6");
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameDraft, setRenameDraft] = useState("");
  const sel = useGridSelection();
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);

  const activeTagId = selectedTagId || tags[0]?.id || "";
  const activeTag = tags.find((t) => t.id === activeTagId);

  const taggedRes = usePhotoSearch(server, { tagId: activeTagId || undefined, limit: 200 }, !!activeTagId);
  const tiles = useMemo(
    () => (taggedRes.data?.assets ?? []).map((a) => photoAssetToGridTile(server, a)),
    [server, taggedRes.data?.assets],
  );

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 p-4 sm:p-6 md:flex-row">
      {/* Tag tree sidebar */}
      <aside className="flex w-full shrink-0 flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-4 md:w-72">
        <h1 className="type-title3 font-bold">Tags</h1>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!newTag.trim()) return;
            actions.createTag.mutate(
              { value: newTag.trim(), color: newColor },
              {
                onSuccess: (r) => {
                  setNewTag("");
                  if (r.tag?.id) setSelectedTagId(r.tag.id);
                },
              },
            );
          }}
          className="flex flex-col gap-2"
        >
          <input
            value={newTag}
            onChange={(e) => setNewTag(e.target.value)}
            placeholder="Travel/Japan/Tokyo"
            className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm"
          />
          <div className="flex items-center gap-2">
            <input type="color" value={newColor} onChange={(e) => setNewColor(e.target.value)} className="h-7 w-9 rounded" />
            <Button type="submit" disabled={actions.createTag.isPending}>
              Create Tag
            </Button>
          </div>
        </form>

        <div className="flex flex-col gap-1">
          {tags.length === 0 ? (
            <p className="py-4 text-xs text-text-secondary">Create hierarchical tags using slashes (e.g. Family/Kids).</p>
          ) : (
            tags.map((tg) => {
              const depth = tg.value.split("/").length - 1;
              return (
                <div
                  key={tg.id}
                  style={{ paddingLeft: `${depth * 14 + 8}px` }}
                  className={`group flex items-center justify-between gap-1 rounded-xl py-1.5 pr-2 text-sm ${
                    activeTagId === tg.id ? "bg-accent/15 font-semibold text-accent-text" : "hover:bg-fill"
                  }`}
                >
                  {renamingId === tg.id ? (
                    <form
                      onSubmit={(e) => {
                        e.preventDefault();
                        if (!renameDraft.trim()) return;
                        actions.updateTag.mutate(
                          { tagId: tg.id, value: renameDraft.trim(), setValue: true },
                          { onSuccess: () => setRenamingId(null) },
                        );
                      }}
                      className="flex flex-1 gap-1"
                    >
                      <input
                        value={renameDraft}
                        onChange={(e) => setRenameDraft(e.target.value)}
                        className="min-w-0 flex-1 rounded border border-border bg-surface px-1.5 py-0.5 text-xs"
                        autoFocus
                      />
                      <button type="submit" className="text-xs text-accent-text">
                        Save
                      </button>
                    </form>
                  ) : (
                    <button
                      type="button"
                      onClick={() => setSelectedTagId(tg.id)}
                      className="flex min-w-0 flex-1 items-center gap-2 text-left"
                    >
                      <span
                        className="size-2.5 shrink-0 rounded-full"
                        style={{ background: tg.color || "var(--mavio-accent)" }}
                      />
                      <span className="truncate">{tg.name}</span>
                      <span className="text-xs text-text-tertiary">{tg.assetCount}</span>
                    </button>
                  )}
                  <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100">
                    <button
                      type="button"
                      onClick={() => {
                        setRenamingId(tg.id);
                        setRenameDraft(tg.name);
                      }}
                      className="rounded px-1 text-xs text-text-secondary hover:bg-fill"
                    >
                      ✎
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        if (confirm(`Delete tag "${tg.value}" and its child tags?`)) {
                          actions.deleteTag.mutate(tg.id);
                        }
                      }}
                      className="rounded px-1 text-xs text-danger hover:bg-danger/10"
                    >
                      ×
                    </button>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </aside>

      {/* Assets under selected tag */}
      <div className="flex min-w-0 flex-1 flex-col gap-3">
        <div className="flex items-center justify-between">
          <h2 className="type-title3 font-semibold">
            {activeTag ? `#${activeTag.value}` : "Select a tag"}
          </h2>
          <span className="text-xs text-text-secondary">{tiles.length} photos</span>
        </div>
        <PhotoSelectionBar
          server={server}
          selectedIds={sel.selectedList}
          onClear={sel.clear}
          extraAction={
            activeTagId ? (
              <button
                type="button"
                onClick={() =>
                  actions.untagAssets.mutate({ tagId: activeTagId, itemIds: sel.selectedList }, { onSuccess: sel.clear })
                }
                className="rounded-lg bg-fill px-2.5 py-1.5 text-xs font-medium"
              >
                Untag
              </button>
            ) : null
          }
        />
        <JustifiedPhotoGrid
          tiles={tiles}
          selectedIds={sel.selected}
          onToggleSelect={sel.toggle}
          onRangeSelect={sel.addRange}
          onOpen={(_, idx) => setLightboxIdx(idx)}
          emptyLabel="No photos tagged here yet"
        />
        {lightboxIdx !== null && server && (
          <PhotoLightbox
            server={server}
            itemIds={tiles.map((t) => t.id)}
            initialIndex={lightboxIdx}
            onClose={() => setLightboxIdx(null)}
          />
        )}
      </div>
    </div>
  );
}

// ============================================================================
// 6. /photos/places — Places Gallery
// ============================================================================

export function PhotosPlacesScreen() {
  const { server } = usePhotoSpace();
  const places = usePhotoPlaces(server, true).data ?? [];
  const [selectedCity, setSelectedCity] = useState<{ city: string; country: string } | null>(null);
  const sel = useGridSelection();
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);

  const cityRes = usePhotoSearch(
    server,
    { city: selectedCity?.city, country: selectedCity?.country, limit: 200 },
    !!selectedCity,
  );
  const tiles = useMemo(
    () => (cityRes.data?.assets ?? []).map((a) => photoAssetToGridTile(server, a)),
    [cityRes.data?.assets, server],
  );

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-5 p-4 sm:p-6">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-3">
          {selectedCity && (
            <button
              type="button"
              onClick={() => {
                setSelectedCity(null);
                sel.clear();
              }}
              className="rounded-xl bg-fill px-3 py-1.5 text-xs font-medium hover:bg-fill-strong"
            >
              ← All Places
            </button>
          )}
          <h1 className="type-title2 font-bold">
            {selectedCity ? `${selectedCity.city}, ${selectedCity.country}` : `Places (${places.length})`}
          </h1>
        </div>
        <Link to="/photos/map" className="rounded-xl bg-accent px-3.5 py-1.5 text-xs font-medium text-white">
          Open World Map
        </Link>
      </div>

      {!selectedCity ? (
        places.length === 0 ? (
          <p className="py-12 text-center text-sm text-text-secondary">No geotagged places yet.</p>
        ) : (
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
            {places.map((pl) => (
              <button
                key={`${pl.country}-${pl.state}-${pl.city}`}
                type="button"
                onClick={() => setSelectedCity({ city: pl.city, country: pl.country })}
                className="group relative aspect-square overflow-hidden rounded-2xl border border-border bg-surface-raised text-left"
              >
                <img
                  src={photoMediaUrl(server, pl.coverThumbUrl)}
                  alt={pl.city}
                  loading="lazy"
                  className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105"
                />
                <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/80 via-black/40 to-transparent p-3 text-white">
                  <div className="truncate font-semibold">{pl.city}</div>
                  <div className="text-xs text-white/75">
                    {[pl.state, pl.country].filter(Boolean).join(", ")} · {pl.count}
                  </div>
                </div>
              </button>
            ))}
          </div>
        )
      ) : (
        <>
          <PhotoSelectionBar server={server} selectedIds={sel.selectedList} onClear={sel.clear} />
          <JustifiedPhotoGrid
            tiles={tiles}
            selectedIds={sel.selected}
            onToggleSelect={sel.toggle}
            onRangeSelect={sel.addRange}
            groupByDay
            onOpen={(_, idx) => setLightboxIdx(idx)}
          />
          {lightboxIdx !== null && server && (
            <PhotoLightbox
              server={server}
              itemIds={tiles.map((t) => t.id)}
              initialIndex={lightboxIdx}
              onClose={() => setLightboxIdx(null)}
            />
          )}
        </>
      )}
    </div>
  );
}

// ============================================================================
// 7. /photos/people & /photos/people/manage — People Directory & Management
// ============================================================================

export function PhotosPeopleScreen() {
  const { server } = usePhotoSpace();
  const [showHidden, setShowHidden] = useState(false);
  const [search, setSearch] = useState("");
  const people = usePhotoPeople(server, showHidden).data ?? [];

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return people;
    return people.filter((p) => (p.name || "unnamed").toLowerCase().includes(q));
  }, [people, search]);

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 p-4 sm:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="type-title2 font-bold">People & Pets ({people.length})</h1>
        <div className="flex items-center gap-2">
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter people..."
            className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm"
          />
          <button
            type="button"
            onClick={() => setShowHidden((v) => !v)}
            className={`rounded-xl px-3 py-1.5 text-xs font-medium ${showHidden ? "bg-accent text-white" : "bg-fill"}`}
          >
            {showHidden ? "Showing Hidden" : "Show Hidden"}
          </button>
          <Link
            to="/photos/people/manage"
            className="rounded-xl bg-accent px-3.5 py-1.5 text-xs font-medium text-white"
          >
            Manage & Merge
          </Link>
        </div>
      </div>

      {filtered.length === 0 ? (
        <p className="py-12 text-center text-sm text-text-secondary">
          No faces detected yet. Enable the Photo Analysis plugin or tag faces manually in the lightbox.
        </p>
      ) : (
        <div className="grid grid-cols-3 gap-4 sm:grid-cols-4 md:grid-cols-6 lg:grid-cols-8">
          {filtered.map((person) => (
            <Link
              key={person.id}
              to="/photos/people/$personId"
              params={{ personId: person.id }}
              className={`group flex flex-col items-center gap-1.5 text-center ${person.hidden ? "opacity-50" : ""}`}
            >
              <div className="relative aspect-square w-full overflow-hidden rounded-full border-2 border-border bg-surface-raised transition group-hover:border-accent">
                {person.coverThumbUrl ? (
                  <img
                    src={photoMediaUrl(server, person.coverThumbUrl)}
                    alt={person.name || "Person"}
                    loading="lazy"
                    className="h-full w-full object-cover"
                  />
                ) : (
                  <div className="flex h-full w-full items-center justify-center text-text-tertiary">
                    <Icon name="profile" size={28} />
                  </div>
                )}
                {person.favorite && (
                  <span className="absolute right-1.5 bottom-1.5 rounded-full bg-black/70 p-1 text-rose-400">
                    <Icon name="favorite" size={11} fill />
                  </span>
                )}
              </div>
              <div className="w-full truncate text-xs font-medium">{person.name || "Add name"}</div>
              <div className="text-[11px] text-text-tertiary">{person.assetCount} photos</div>
            </Link>
          ))}
        </div>
      )}
    </div>
  );
}

export function PhotosPeopleManageScreen() {
  const { server } = usePhotoSpace();
  if (!server) return null;
  return <PhotosPeopleManageBody server={server} />;
}

function PhotosPeopleManageBody({ server }: { server: ServerEntry }) {
  const actions = usePhotoActions(server);
  const people = usePhotoPeople(server, true).data ?? [];
  const groups = usePhotoClusterGroups(server).data ?? [];
  const currentUser = useCurrentUser(server).data;
  const allUsers = useUsers(server).data ?? [];
  const [targetId, setTargetId] = useState<string>("");
  const [mergeSources, setMergeSources] = useState<Set<string>>(() => new Set());
  const [selectedPeople, setSelectedPeople] = useState<Set<string>>(() => new Set());
  const [shareUserId, setShareUserId] = useState<string>("");
  const [shareMsg, setShareMsg] = useState<string>("");
  const [newGroupName, setNewGroupName] = useState("");
  const [inviteMemberIds, setInviteMemberIds] = useState<Set<string>>(() => new Set());

  const closest = usePhotoClosestPeople(server, targetId || undefined, 24);
  const orderedCandidates = useMemo(() => {
    if (closest.data?.people && closest.data.people.length > 0) {
      return closest.data.people.map((p, idx) => ({ person: p, score: closest.data!.scores[idx] }));
    }
    return people.filter((p) => p.id !== targetId).map((p) => ({ person: p, score: undefined as number | undefined }));
  }, [closest.data, people, targetId]);

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-6 p-4 sm:p-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="type-title2 font-bold">Manage & Merge People</h1>
          <p className="text-xs text-text-secondary">
            Bulk hide/show, merge duplicates sorted by face similarity, or create family face-clustering groups
          </p>
        </div>
        <Link to="/photos/people" className="rounded-xl bg-fill px-3 py-1.5 text-xs font-medium">
          ← Back to People
        </Link>
      </div>

      {/* Merge by Similarity */}
      <section className="rounded-2xl border border-border bg-surface-raised p-4">
        <h2 className="mb-2 type-headline font-semibold">Merge Duplicate People (Sorted by Similarity)</h2>
        <div className="mb-3 flex flex-wrap items-center gap-2">
          <select
            value={targetId}
            onChange={(e) => {
              setTargetId(e.target.value);
              setMergeSources(new Set());
            }}
            className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm"
          >
            <option value="">Select primary person to keep...</option>
            {people.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name || "Unnamed"} ({p.assetCount} photos)
              </option>
            ))}
          </select>
          {targetId && mergeSources.size > 0 && (
            <Button
              onClick={() =>
                actions.mergePeople.mutate(
                  { targetPersonId: targetId, sourcePersonIds: Array.from(mergeSources) },
                  { onSuccess: () => setMergeSources(new Set()) },
                )
              }
            >
              Merge {mergeSources.size} into Primary
            </Button>
          )}
        </div>
        {targetId && (
          <div className="grid grid-cols-3 gap-3 sm:grid-cols-5 md:grid-cols-7">
            {orderedCandidates.map(({ person, score }) => {
              const checked = mergeSources.has(person.id);
              return (
                <button
                  key={person.id}
                  type="button"
                  onClick={() =>
                    setMergeSources((prev) => {
                      const next = new Set(prev);
                      if (next.has(person.id)) next.delete(person.id);
                      else next.add(person.id);
                      return next;
                    })
                  }
                  className={`flex flex-col items-center gap-1 rounded-xl border p-2 text-center ${
                    checked ? "border-accent bg-accent/15" : "border-border bg-surface"
                  }`}
                >
                  <div className="size-16 overflow-hidden rounded-full bg-surface-raised">
                    {person.coverThumbUrl && (
                      <img src={photoMediaUrl(server, person.coverThumbUrl)} alt="" className="h-full w-full object-cover" />
                    )}
                  </div>
                  <div className="w-full truncate text-xs font-medium">{person.name || "Unnamed"}</div>
                  {score !== undefined && (
                    <span className="text-[10px] text-accent-text">{Math.round(score * 100)}% match</span>
                  )}
                </button>
              );
            })}
          </div>
        )}
      </section>

      {/* Bulk Hide / Show / Delete / Share People (G-06) */}
      <section className="rounded-2xl border border-border bg-surface-raised p-4">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h2 className="type-headline font-semibold">Visibility, Bulk Actions & Sharing</h2>
            <button
              type="button"
              onClick={() =>
                setSelectedPeople((prev) =>
                  prev.size === people.length ? new Set() : new Set(people.map((p) => p.id)),
                )
              }
              className="rounded-lg bg-fill px-2 py-0.5 text-[11px] font-medium hover:bg-fill-strong"
            >
              {selectedPeople.size === people.length && people.length > 0 ? "Deselect All" : "Select All"}
            </button>
          </div>
          {selectedPeople.size > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 text-xs">
              <span className="font-semibold text-accent-text">{selectedPeople.size} selected</span>
              <button
                type="button"
                onClick={() =>
                  actions.bulkUpdatePeople.mutate(
                    { personIds: Array.from(selectedPeople), setHidden: true, hidden: true },
                    { onSuccess: () => setSelectedPeople(new Set()) },
                  )
                }
                className="rounded-lg bg-fill px-2.5 py-1 hover:bg-fill-strong"
              >
                Bulk Hide
              </button>
              <button
                type="button"
                onClick={() =>
                  actions.bulkUpdatePeople.mutate(
                    { personIds: Array.from(selectedPeople), setHidden: true, hidden: false },
                    { onSuccess: () => setSelectedPeople(new Set()) },
                  )
                }
                className="rounded-lg bg-fill px-2.5 py-1 hover:bg-fill-strong"
              >
                Bulk Unhide
              </button>
              <button
                type="button"
                onClick={() => {
                  if (!confirm(`Delete ${selectedPeople.size} selected person(s)? Photos are not deleted.`)) return;
                  actions.deletePeople.mutate(Array.from(selectedPeople), {
                    onSuccess: () => setSelectedPeople(new Set()),
                  });
                }}
                className="rounded-lg bg-danger/15 px-2.5 py-1 text-danger hover:bg-danger/25"
              >
                Bulk Delete
              </button>
              {allUsers.filter((u) => u.id !== currentUser?.id).length > 0 && (
                <div className="flex items-center gap-1 border-l border-border pl-2">
                  <select
                    value={shareUserId}
                    onChange={(e) => setShareUserId(e.target.value)}
                    className="rounded-lg border border-border bg-surface px-2 py-1 text-xs"
                  >
                    <option value="">Share photos with…</option>
                    {allUsers
                      .filter((u) => u.id !== currentUser?.id)
                      .map((u) => (
                        <option key={u.id} value={u.id}>
                          {u.displayName || u.name}
                        </option>
                      ))}
                  </select>
                  <button
                    type="button"
                    disabled={!shareUserId || actions.bulkSharePeople.isPending}
                    onClick={() =>
                      actions.bulkSharePeople.mutate(
                        { personIds: Array.from(selectedPeople), userIds: [shareUserId] },
                        {
                          onSuccess: (r) => {
                            setShareMsg(`Shared ${r.updated} person link(s) with selected member.`);
                            setSelectedPeople(new Set());
                            setShareUserId("");
                          },
                        },
                      )
                    }
                    className="rounded-lg bg-accent px-2.5 py-1 font-medium text-white disabled:opacity-50"
                  >
                    Share
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
        {shareMsg && <div className="mb-2 text-xs text-emerald-400">{shareMsg}</div>}
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {people.map((person) => {
            const isChecked = selectedPeople.has(person.id);
            return (
              <div
                key={person.id}
                className={`flex items-center justify-between gap-2 rounded-xl border p-2 ${
                  isChecked ? "border-accent bg-accent/10" : "border-border bg-surface"
                }`}
              >
                <div className="flex min-w-0 items-center gap-2">
                  <input
                    type="checkbox"
                    checked={isChecked}
                    aria-label={`Select ${person.name || "Unnamed"}`}
                    onChange={() =>
                      setSelectedPeople((prev) => {
                        const next = new Set(prev);
                        if (next.has(person.id)) next.delete(person.id);
                        else next.add(person.id);
                        return next;
                      })
                    }
                    className="accent-accent"
                  />
                  <div className="size-10 shrink-0 overflow-hidden rounded-full bg-surface-raised">
                    {person.coverThumbUrl && (
                      <img src={photoMediaUrl(server, person.coverThumbUrl)} alt="" className="h-full w-full object-cover" />
                    )}
                  </div>
                  <div className="min-w-0">
                    <div className="truncate text-xs font-semibold">{person.name || "Unnamed"}</div>
                    <div className="text-[11px] text-text-tertiary">{person.assetCount} photos</div>
                  </div>
                </div>
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() =>
                      actions.updatePerson.mutate({ personId: person.id, setFavorite: true, favorite: !person.favorite })
                    }
                    className={`rounded-lg px-2 py-1 text-xs ${person.favorite ? "bg-rose-500/20 text-rose-400" : "bg-fill"}`}
                  >
                    ★
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      actions.updatePerson.mutate({ personId: person.id, setHidden: true, hidden: !person.hidden })
                    }
                    className="rounded-lg bg-fill px-2 py-1 text-xs"
                  >
                    {person.hidden ? "Unhide" : "Hide"}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      </section>

      {/* Family Shared Face Cluster Groups */}
      <section className="rounded-2xl border border-border bg-surface-raised p-4">
        <h2 className="mb-2 type-headline font-semibold">Family Face Cluster Groups</h2>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!newGroupName.trim()) return;
            actions.createClusterGroup.mutate(
              { name: newGroupName.trim(), memberUserIds: Array.from(inviteMemberIds) },
              {
                onSuccess: () => {
                  setNewGroupName("");
                  setInviteMemberIds(new Set());
                },
              },
            );
          }}
          className="mb-3 flex flex-col gap-2"
        >
          <div className="flex flex-wrap gap-2">
            <input
              value={newGroupName}
              onChange={(e) => setNewGroupName(e.target.value)}
              placeholder="e.g. Our Family"
              className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm"
            />
            <Button type="submit">Create Group</Button>
          </div>
          {allUsers.filter((u) => u.id !== currentUser?.id).length > 0 && (
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <span className="text-text-secondary">Invite members:</span>
              {allUsers
                .filter((u) => u.id !== currentUser?.id)
                .map((u) => {
                  const checked = inviteMemberIds.has(u.id);
                  return (
                    <label
                      key={u.id}
                      className={`flex cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 ${
                        checked ? "border-accent bg-accent/15 text-accent-text" : "border-border bg-surface"
                      }`}
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() =>
                          setInviteMemberIds((prev) => {
                            const next = new Set(prev);
                            if (next.has(u.id)) next.delete(u.id);
                            else next.add(u.id);
                            return next;
                          })
                        }
                        className="accent-accent"
                      />
                      <span>{u.name}</span>
                    </label>
                  );
                })}
            </div>
          )}
        </form>
        {groups.length === 0 ? (
          <p className="text-xs text-text-secondary">No family face cluster groups yet.</p>
        ) : (
          <div className="flex flex-col gap-2">
            {groups.map((g) => {
              const myMembership = g.members.find((m) => m.userId === currentUser?.id);
              const isInvited = myMembership?.status === "invited";
              return (
                <div key={g.id} className="flex items-center justify-between gap-2 rounded-xl border border-border bg-surface px-3 py-2 text-sm">
                  <div>
                    <div className="font-semibold">{g.name}</div>
                    <div className="text-xs text-text-secondary">
                      Members: {g.members.map((m) => `${m.userName} (${m.status})`).join(", ")}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    {isInvited && (
                      <Button
                        onClick={() => actions.joinClusterGroup.mutate(g.id)}
                        disabled={actions.joinClusterGroup.isPending}
                      >
                        Accept Invite
                      </Button>
                    )}
                    <button
                      type="button"
                      onClick={() => actions.leaveClusterGroup.mutate(g.id)}
                      className="rounded-lg bg-fill px-2.5 py-1 text-xs text-danger"
                    >
                      {isInvited ? "Decline" : "Leave"}
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
}

// ============================================================================
// 8. /photos/partners/$userId — Dedicated Partner Timeline View
// ============================================================================

export function PhotosPartnerTimelineScreen() {
  const { userId } = useParams({ strict: false }) as { userId?: string };
  const { server } = usePhotoSpace();
  const actions = usePhotoActions(server);
  const partners = usePhotoPartners(server).data ?? [];
  const partner = partners.find((p) => p.userId === userId && p.direction === "shared_with");
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);

  // P1-07: Query dedicated partnerUserId scope directly so it works even when
  // "Show in my main timeline" is toggled off and is never truncated by caller's photos.
  const searchRes = usePhotoSearch(server, { partnerUserId: userId, limit: 200 }, !!userId);
  const tiles = useMemo(
    () => (searchRes.data?.assets ?? []).map((a) => photoAssetToGridTile(server, a)),
    [searchRes.data?.assets, server],
  );

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 p-4 sm:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 className="type-title2 font-bold">{partner?.userName || "Partner"}&apos;s Shared Photos</h1>
          <p className="text-xs text-text-secondary">{tiles.length} shared timeline photos</p>
        </div>
        {partner && (
          <label className="flex items-center gap-2 rounded-xl border border-border bg-surface-raised px-3 py-1.5 text-xs font-medium">
            <input
              type="checkbox"
              checked={partner.inTimeline}
              onChange={(e) =>
                actions.updatePartner.mutate({ partnerUserId: partner.userId, inTimeline: e.target.checked })
              }
            />
            Show in my main timeline
          </label>
        )}
      </div>

      <JustifiedPhotoGrid
        tiles={tiles}
        selectable={false}
        groupByDay
        onOpen={(_, idx) => setLightboxIdx(idx)}
        emptyLabel="No shared photos from this partner yet"
      />
      {lightboxIdx !== null && server && (
        <PhotoLightbox
          server={server}
          itemIds={tiles.map((t) => t.id)}
          initialIndex={lightboxIdx}
          onClose={() => setLightboxIdx(null)}
        />
      )}
    </div>
  );
}

// ============================================================================
// 9. /photos/memories — Memories Archive + Interactive Story Viewer
// ============================================================================

export function PhotosMemoriesScreen() {
  const { server, userSettings } = usePhotoSpace();
  const actions = usePhotoActions(server);
  const memories = usePhotoMemories(server, true).data ?? [];
  // P2-02: Store activeMemId and derive activeMem from live query data so
  // "Remove Slide" updates the viewer immediately without stale snapshot state.
  const [activeMemId, setActiveMemId] = useState<string | null>(null);
  const activeMem = useMemo(
    () => (activeMemId ? memories.find((m) => m.id === activeMemId) ?? null : null),
    [activeMemId, memories],
  );
  const [slideIdx, setSlideIdx] = useState(0);
  const [paused, setPaused] = useState(false);

  useEffect(() => {
    if (!activeMem) return;
    if (activeMem.assets.length === 0) {
      setActiveMemId(null);
      return;
    }
    if (slideIdx >= activeMem.assets.length) {
      setSlideIdx(activeMem.assets.length - 1);
    }
  }, [activeMem, slideIdx]);

  const curSlide = activeMem?.assets[slideIdx];
  const curIsVideo = curSlide?.mediaType === PhotoMediaType.VIDEO;
  const slideMs = Math.max(1500, userSettings?.memorySlideMs || 5000);

  // Auto-advance interactive memory story slides using user's memorySlideMs setting (P1-09).
  useEffect(() => {
    if (!activeMem || paused || curIsVideo) return;
    const total = activeMem.assets.length;
    if (total <= 1) return;
    const id = window.setInterval(() => {
      setSlideIdx((i) => (i + 1) % total);
    }, slideMs);
    return () => window.clearInterval(id);
  }, [activeMem, curIsVideo, paused, slideMs]);

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 className="type-title2 font-bold">Memories</h1>
          <p className="text-xs text-text-secondary">On This Day, Birthdays, Trips and Year in Review stories</p>
        </div>
        <Button onClick={() => actions.generateMemories.mutate()} disabled={actions.generateMemories.isPending}>
          Generate Memories Now
        </Button>
      </div>

      {memories.length === 0 ? (
        <p className="py-12 text-center text-sm text-text-secondary">No memories yet. Click Generate Memories Now.</p>
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
          {memories.map((mem) => {
            const cover = mem.assets[0];
            return (
              <div
                key={mem.id}
                className="group relative overflow-hidden rounded-2xl border border-border bg-surface-raised"
              >
                <button
                  type="button"
                  onClick={() => {
                    setActiveMemId(mem.id);
                    setSlideIdx(0);
                    setPaused(false);
                    if (!mem.seen) actions.updateMemory.mutate({ id: mem.id, seen: true });
                  }}
                  className="relative aspect-[4/5] w-full overflow-hidden text-left"
                >
                  {cover && (
                    <img
                      src={photoMediaUrl(server, cover.previewUrl || cover.thumbUrl)}
                      alt={mem.title}
                      loading="lazy"
                      className="h-full w-full object-cover transition-transform duration-500 group-hover:scale-105"
                    />
                  )}
                  <div className="absolute inset-0 bg-gradient-to-t from-black/85 via-black/20 to-transparent p-4 flex flex-col justify-end text-white">
                    <span className="mb-1 inline-block w-fit rounded-full bg-white/20 px-2 py-0.5 text-[10px] font-semibold backdrop-blur-sm">
                      {mem.kind === PhotoMemoryKind.BIRTHDAY
                        ? "🎂 Birthday"
                        : mem.kind === PhotoMemoryKind.TRIP
                          ? "✈️ Trip"
                          : mem.kind === PhotoMemoryKind.YEAR_IN_REVIEW
                            ? "✨ Year in Review"
                            : "📅 On This Day"}
                    </span>
                    <div className="type-headline font-bold">{mem.title}</div>
                    <div className="text-xs text-white/75">{mem.subtitle} · {mem.assets.length} photos</div>
                  </div>
                </button>
                <div className="flex items-center justify-between border-t border-border px-3 py-2 text-xs">
                  <button
                    type="button"
                    onClick={() => actions.updateMemory.mutate({ id: mem.id, saved: !mem.saved })}
                    className={mem.saved ? "font-semibold text-accent-text" : "text-text-secondary hover:text-on-background"}
                  >
                    {mem.saved ? "★ Saved" : "☆ Save"}
                  </button>
                  <button
                    type="button"
                    onClick={() => actions.deleteMemory.mutate(mem.id)}
                    className="text-text-secondary hover:text-danger"
                  >
                    Delete
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {/* Fullscreen Interactive Story Viewer */}
      {activeMem && activeMem.assets[slideIdx] && (
        <div className="fixed inset-0 z-50 flex flex-col bg-black text-white">
          {activeMem.kind === PhotoMemoryKind.BIRTHDAY && <BirthdayConfetti />}
          {/* Segment progress bars */}
          <div className="flex gap-1 px-4 pt-3">
            {activeMem.assets.map((a, i) => (
              <button
                key={a.itemId}
                type="button"
                aria-label={`Slide ${i + 1}`}
                onClick={() => setSlideIdx(i)}
                className="h-1 flex-1 overflow-hidden rounded-full bg-white/25"
              >
                <div
                  className={`h-full bg-white transition-all ${i < slideIdx ? "w-full" : i === slideIdx ? "w-full" : "w-0"}`}
                />
              </button>
            ))}
          </div>

          <div className="flex items-center justify-between px-4 py-3">
            <div>
              <div className="type-headline font-bold">
                {activeMem.kind === PhotoMemoryKind.BIRTHDAY ? "🎉 " : ""}
                {activeMem.title}
              </div>
              <div className="text-xs text-white/70">{activeMem.subtitle}</div>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setPaused((v) => !v)}
                className="rounded-full bg-white/15 px-3 py-1 text-xs"
              >
                {paused ? "Resume" : "Pause"}
              </button>
              <button
                type="button"
                onClick={() => {
                  const curAsset = activeMem.assets[slideIdx];
                  if (!curAsset) return;
                  actions.updateMemoryAssets.mutate({
                    id: activeMem.id,
                    removeItemIds: [curAsset.itemId],
                  });
                }}
                className="rounded-full bg-white/15 px-3 py-1 text-xs text-rose-200"
              >
                Remove Slide
              </button>
              <button
                type="button"
                onClick={() => setActiveMemId(null)}
                className="rounded-full bg-white/15 p-1.5"
              >
                <Icon name="close" size={18} />
              </button>
            </div>
          </div>

          <div className="relative flex min-h-0 flex-1 items-center justify-center p-4">
            {curIsVideo && curSlide ? (
              <PhotoHlsVideo
                key={curSlide.itemId}
                server={server}
                src={photoMediaUrl(server, curSlide.streamUrl || curSlide.originalUrl)}
                fallbackUrl={photoMediaUrl(server, curSlide.originalUrl)}
                poster={photoMediaUrl(server, curSlide.previewUrl || curSlide.thumbUrl)}
                autoPlay
                controls
                playsInline
                onEnded={() => setSlideIdx((i) => (i + 1) % activeMem.assets.length)}
                className="max-h-full max-w-full rounded-xl object-contain"
              />
            ) : (
              <img
                src={photoMediaUrl(server, activeMem.assets[slideIdx]!.previewUrl || activeMem.assets[slideIdx]!.thumbUrl)}
                alt=""
                className="max-h-full max-w-full rounded-xl object-contain"
              />
            )}
            {slideIdx > 0 && (
              <button
                type="button"
                onClick={() => setSlideIdx((i) => Math.max(0, i - 1))}
                className="absolute left-4 rounded-full bg-black/50 p-3 hover:bg-black/80"
              >
                <Icon name="back" size={20} />
              </button>
            )}
            {slideIdx < activeMem.assets.length - 1 && (
              <button
                type="button"
                onClick={() => setSlideIdx((i) => Math.min(activeMem.assets.length - 1, i + 1))}
                className="absolute right-4 rounded-full bg-black/50 p-3 hover:bg-black/80"
              >
                <Icon name="forward" size={20} />
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

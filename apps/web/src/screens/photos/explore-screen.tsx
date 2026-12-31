// Photos Explore (docs/photos.md §8):
// - Unified Semantic + OCR + EXIF + People + Places search bar with filter chips
// - Quick browse shortcuts (Map, Places, People, Memories, Tags, Favorites, Recently Added, Archive)
// - People & Pets circular portrait wall (rename, birthday, merge, hide)
// - Interactive MapLibre GL map toggle
import {
  PhotoMediaType,
  photoMediaUrl,
  usePhotoActions,
  usePhotoAssetDetail,
  usePhotoClosestPeople,
  usePhotoPeople,
  usePhotoPersonStats,
  usePhotoSearch,
  usePhotoSearchFilters,
} from "@mavio/client-ts";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { JustifiedPhotoGrid, photoAssetToGridTile, PhotoSelectionBar } from "../../photos/justified-grid.tsx";
import { PhotoLightbox } from "../../photos/lightbox.tsx";
import { PhotoMapView } from "../../photos/map-view.tsx";
import { usePhotoSpace } from "../../photos/photo-context.tsx";
import { Button } from "../../ui.tsx";

export function PhotosExploreScreen() {
  const { server } = usePhotoSpace();
  const [query, setQuery] = useState(() => new URLSearchParams(window.location.search).get("q") ?? "");
  const [city, setCity] = useState("");
  const [country, setCountry] = useState("");
  const [cameraModel, setCameraModel] = useState("");
  const [onlyLive, setOnlyLive] = useState(false);
  const [onlyHdr, setOnlyHdr] = useState(false);
  const [onlyFav, setOnlyFav] = useState(false);
  const [onlyVideos, setOnlyVideos] = useState(false);
  const [notInAlbum, setNotInAlbum] = useState(false);
  const [showMap, setShowMap] = useState(false);
  const [editingPerson, setEditingPerson] = useState<{ id: string; name: string; birthday: string; isPet: boolean } | null>(null);
  const [mergeTargetId, setMergeTargetId] = useState("");
  const [lightbox, setLightbox] = useState<{ ids: string[]; idx: number } | null>(null);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());

  // Sync ?q= when navigated from QuickSearchModal (G-11)
  useEffect(() => {
    const sync = () => {
      const q = new URLSearchParams(window.location.search).get("q");
      if (q !== null) setQuery(q);
    };
    window.addEventListener("popstate", sync);
    return () => window.removeEventListener("popstate", sync);
  }, []);

  const filters = usePhotoSearchFilters(server, true);
  const people = usePhotoPeople(server, false);
  const actions = usePhotoActions(server);

  const hasActiveFilter = !!(query.trim() || city || country || cameraModel || onlyLive || onlyHdr || onlyFav || onlyVideos || notInAlbum);
  const search = usePhotoSearch(
    server,
    {
      query: query.trim() || undefined,
      city: city || undefined,
      country: country || undefined,
      model: cameraModel || undefined,
      livePhotoOnly: onlyLive || undefined,
      hdrOnly: onlyHdr || undefined,
      favoriteOnly: onlyFav || undefined,
      notInAlbum: notInAlbum || undefined,
      mediaType: onlyVideos ? PhotoMediaType.VIDEO : PhotoMediaType.UNSPECIFIED,
      withPartners: true,
      limit: 120,
    },
    hasActiveFilter,
  );

  const searchAssets = search.data?.assets ?? [];
  const searchTiles = useMemo(
    () => searchAssets.map((a) => photoAssetToGridTile(server, a)),
    [searchAssets, server],
  );

  const toggleSelect = useCallback((id: string) => {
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

  if (!server) return null;

  return (
    <div className="flex flex-1 flex-col gap-6 px-margin pt-4 pb-20">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="type-title2 font-bold">{t("photos.explore")}</h1>
        <div className="flex flex-wrap items-center gap-2">
          <Link
            to="/photos/map"
            className="inline-flex items-center gap-1.5 rounded-full bg-fill px-3.5 py-2 text-xs font-medium text-on-background hover:bg-fill-secondary"
          >
            <Icon name="map" size={15} />
            <span>Full Map</span>
          </Link>
          <button
            type="button"
            onClick={() => setShowMap((s) => !s)}
            className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-medium transition ${
              showMap ? "bg-accent text-white" : "bg-fill text-on-background hover:bg-fill-secondary"
            }`}
          >
            <span>{showMap ? "Hide Inline Map" : "Quick Map"}</span>
          </button>
        </div>
      </header>

      {/* Unified Semantic + OCR + EXIF Search Bar */}
      <div className="flex flex-col gap-3">
        <div className="flex items-center gap-2 rounded-2xl border border-border bg-surface-raised px-4 py-2.5 shadow-level1 focus-within:border-accent">
          <Icon name="search" size={18} className="text-text-secondary" />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("photos.searchPlaceholder")}
            className="w-full bg-transparent type-body text-on-background outline-none"
          />
          {search.data?.usedSemantic && (
            <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-accent/15 px-2.5 py-0.5 text-[11px] font-medium text-accent-text">
              <Icon name="sparkles" size={12} /> AI
            </span>
          )}
        </div>

        {/* Faceted filter chips */}
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <button
            type="button"
            onClick={() => setOnlyFav((v) => !v)}
            className={`rounded-full px-3 py-1 ${onlyFav ? "bg-rose-500 text-white" : "bg-fill text-text-secondary"}`}
          >
            {t("photos.favorites")}
          </button>
          <button
            type="button"
            onClick={() => setOnlyVideos((v) => !v)}
            className={`rounded-full px-3 py-1 ${onlyVideos ? "bg-accent text-white" : "bg-fill text-text-secondary"}`}
          >
            {t("photos.onlyVideos")}
          </button>
          <button
            type="button"
            onClick={() => setOnlyLive((v) => !v)}
            className={`rounded-full px-3 py-1 ${onlyLive ? "bg-accent text-white" : "bg-fill text-text-secondary"}`}
          >
            Live Photos
          </button>
          <button
            type="button"
            onClick={() => setOnlyHdr((v) => !v)}
            className={`rounded-full px-3 py-1 ${onlyHdr ? "bg-accent text-white" : "bg-fill text-text-secondary"}`}
          >
            HDR
          </button>
          <button
            type="button"
            onClick={() => setNotInAlbum((v) => !v)}
            className={`rounded-full px-3 py-1 ${notInAlbum ? "bg-accent text-white" : "bg-fill text-text-secondary"}`}
          >
            Not in any album
          </button>
          {(filters.data?.models.length ?? 0) > 0 && (
            <select
              value={cameraModel}
              onChange={(e) => setCameraModel(e.target.value)}
              className="rounded-full bg-fill px-3 py-1 text-on-background outline-none"
            >
              <option value="">All Cameras</option>
              {filters.data!.models.map((m) => (
                <option key={m} value={m}>
                  {m}
                </option>
              ))}
            </select>
          )}
          {(filters.data?.cities.length ?? 0) > 0 && (
            <select
              value={city}
              onChange={(e) => setCity(e.target.value)}
              className="rounded-full bg-fill px-3 py-1 text-on-background outline-none"
            >
              <option value="">All Cities</option>
              {filters.data!.cities.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </select>
          )}
          {hasActiveFilter && (
            <button
              type="button"
              onClick={() => {
                setQuery("");
                setCity("");
                setCountry("");
                setCameraModel("");
                setOnlyLive(false);
                setOnlyHdr(false);
                setOnlyFav(false);
                setOnlyVideos(false);
                setNotInAlbum(false);
              }}
              className="rounded-full px-2.5 py-1 text-accent-text hover:underline"
            >
              Reset
            </button>
          )}
        </div>
      </div>

      {/* Quick Browse Hub Cards */}
      {!hasActiveFilter && (
        <section className="grid grid-cols-2 gap-2.5 sm:grid-cols-4 lg:grid-cols-6">
          {(
            [
              { to: "/photos/places", icon: "map", label: "Places" },
              { to: "/photos/people", icon: "profile", label: "People & Pets" },
              { to: "/photos/memories", icon: "sparkles", label: "Memories" },
              { to: "/photos/tags", icon: "filter", label: "Tags" },
              { to: "/photos/favorites", icon: "favorite", label: "Favorites" },
              { to: "/photos/recently-added", icon: "activity", label: "Recently Added" },
            ] as const
          ).map((card) => (
            <Link
              key={card.to}
              to={card.to}
              className="flex items-center gap-2.5 rounded-2xl border border-border bg-surface-raised px-3.5 py-3 text-xs font-semibold transition hover:border-accent"
            >
              <Icon name={card.icon} size={18} className="text-accent-text" />
              <span>{card.label}</span>
            </Link>
          ))}
        </section>
      )}

      {/* Interactive MapLibre GL Map */}
      {showMap && (
        <section className="h-[52vh] overflow-hidden rounded-3xl border border-border bg-surface-raised">
          <PhotoMapView
            server={server}
            onOpenAsset={(id, list) => setLightbox({ ids: list, idx: Math.max(0, list.indexOf(id)) })}
          />
        </section>
      )}

      {/* Search Results Grid */}
      {hasActiveFilter && (
        <section className="flex flex-col gap-3">
          <h2 className="type-headline font-semibold">
            Results ({search.data?.total ?? searchAssets.length})
          </h2>
          <PhotoSelectionBar
            server={server}
            selectedIds={Array.from(selected)}
            tiles={searchTiles}
            onClear={() => setSelected(new Set())}
          />
          <JustifiedPhotoGrid
            tiles={searchTiles}
            selectedIds={selected}
            onToggleSelect={toggleSelect}
            onRangeSelect={addRange}
            onSelectGroup={toggleGroup}
            onOpen={(_, idx) => setLightbox({ ids: searchAssets.map((a) => a.itemId), idx })}
          />
        </section>
      )}

      {/* People & Pets Wall */}
      <section className="flex flex-col gap-3">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <h2 className="type-headline font-semibold">{t("photos.people")}</h2>
            <span className="text-xs text-text-secondary">{people.data?.length ?? 0}</span>
          </div>
          <div className="flex items-center gap-3 text-xs">
            <Link to="/photos/people" className="text-accent-text hover:underline">
              View All
            </Link>
            <Link to="/photos/people/manage" className="text-text-secondary hover:text-on-background hover:underline">
              Manage & Merge
            </Link>
          </div>
        </div>
        {(people.data?.length ?? 0) === 0 ? (
          <p className="rounded-2xl bg-surface-raised px-4 py-6 text-xs text-text-secondary">
            No people tagged yet. Enable the optional Photo Intelligence plugin or tag faces in any photo&apos;s Info drawer.
          </p>
        ) : (
          <div className="grid grid-cols-3 gap-4 sm:grid-cols-5 lg:grid-cols-8">
            {people.data!.slice(0, 16).map((person) => (
              <div key={person.id} className="flex flex-col items-center gap-1.5 text-center">
                <Link
                  to="/photos/people/$personId"
                  params={{ personId: person.id }}
                  className="relative size-20 overflow-hidden rounded-full bg-surface-raised ring-2 ring-border transition hover:ring-accent"
                >
                  {person.coverThumbUrl ? (
                    <img
                      src={photoMediaUrl(server, person.coverThumbUrl)}
                      alt={person.name}
                      className="h-full w-full object-cover"
                    />
                  ) : (
                    <div className="flex h-full w-full items-center justify-center text-text-tertiary">
                      <Icon name="profile" size={28} />
                    </div>
                  )}
                </Link>
                <div className="w-full truncate text-xs font-medium">{person.name || "Unnamed"}</div>
                <div className="flex items-center gap-1 text-[11px] text-text-tertiary">
                  <span>{person.assetCount}</span>
                  <button
                    type="button"
                    onClick={() =>
                      setEditingPerson({
                        id: person.id,
                        name: person.name,
                        birthday: person.birthDate
                          ? new Date(Number(person.birthDate.seconds) * 1000).toISOString().slice(0, 10)
                          : "",
                        isPet: person.isPet,
                      })
                    }
                    className="text-accent-text hover:underline"
                  >
                    Edit
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Inline Person Edit Bar */}
      {editingPerson && (
        <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-border bg-surface-raised p-4 text-xs">
          <input
            type="text"
            value={editingPerson.name}
            onChange={(e) => setEditingPerson({ ...editingPerson, name: e.target.value })}
            placeholder="Name"
            className="rounded-lg border border-border bg-background px-3 py-1.5"
          />
          <label className="flex items-center gap-1.5">
            <span>Birthday:</span>
            <input
              type="date"
              value={editingPerson.birthday}
              onChange={(e) => setEditingPerson({ ...editingPerson, birthday: e.target.value })}
              className="rounded-lg border border-border bg-background px-2 py-1"
            />
          </label>
          <label className="flex items-center gap-1.5">
            <input
              type="checkbox"
              checked={editingPerson.isPet}
              onChange={(e) => setEditingPerson({ ...editingPerson, isPet: e.target.checked })}
            />
            <span>Pet</span>
          </label>
          <Button
            onClick={() =>
              actions.updatePerson.mutate(
                {
                  personId: editingPerson.id,
                  setName: true,
                  name: editingPerson.name,
                  setBirthDate: true,
                  birthDate: editingPerson.birthday ? new Date(editingPerson.birthday + "T00:00:00Z") : undefined,
                  setIsPet: true,
                  isPet: editingPerson.isPet,
                },
                { onSuccess: () => setEditingPerson(null) },
              )
            }
          >
            Save
          </Button>
          <Button variant="secondary" onClick={() => setEditingPerson(null)}>
            Cancel
          </Button>
          {(people.data?.length ?? 0) > 1 && (
            <div className="flex items-center gap-2 border-l border-border pl-3">
              <select
                value={mergeTargetId}
                onChange={(e) => setMergeTargetId(e.target.value)}
                className="rounded-lg border border-border bg-background px-2 py-1"
              >
                <option value="">Merge into…</option>
                {people.data!
                  .filter((p) => p.id !== editingPerson.id)
                  .map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name || "Unnamed"} ({p.assetCount})
                    </option>
                  ))}
              </select>
              <Button
                variant="secondary"
                disabled={!mergeTargetId || actions.mergePeople.isPending}
                onClick={() =>
                  actions.mergePeople.mutate(
                    { targetPersonId: mergeTargetId, sourcePersonIds: [editingPerson.id] },
                    {
                      onSuccess: () => {
                        setMergeTargetId("");
                        setEditingPerson(null);
                      },
                    },
                  )
                }
              >
                Merge
              </Button>
            </div>
          )}
        </div>
      )}

      {/* Places Quick Pills */}
      {(filters.data?.cities.length ?? 0) > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <h2 className="type-headline font-semibold">Places</h2>
            <Link to="/photos/places" className="text-xs text-accent-text hover:underline">
              Browse All Places
            </Link>
          </div>
          <div className="flex flex-wrap gap-2">
            {filters.data!.cities.slice(0, 24).map((c) => (
              <button
                key={c}
                type="button"
                onClick={() => setCity(c)}
                className="inline-flex items-center gap-1.5 rounded-full bg-surface-raised px-3.5 py-1.5 text-xs font-medium ring-1 ring-border hover:ring-accent"
              >
                <Icon name="map" size={13} className="text-accent-text" />
                <span>{c}</span>
              </button>
            ))}
          </div>
        </section>
      )}

      {lightbox && (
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

/** Person Detail screen: shows every photo containing personId + closest merge candidates + G-06 Reassign/Unmerge/Stats/Delete/Feature Photo. */
export function PhotoPersonDetailScreen() {
  const { personId } = useParams({ strict: false }) as { personId: string };
  const { server } = usePhotoSpace();
  const navigate = useNavigate();
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [reassignOpen, setReassignOpen] = useState(false);
  const [reassignMode, setReassignMode] = useState<"detach" | "existing" | "new">("detach");
  const [reassignTargetId, setReassignTargetId] = useState("");
  const [reassignNewName, setReassignNewName] = useState("");

  const people = usePhotoPeople(server, true);
  const stats = usePhotoPersonStats(server, personId);
  const closest = usePhotoClosestPeople(server, personId, 12);
  const actions = usePhotoActions(server);
  const person = people.data?.find((p) => p.id === personId);
  const search = usePhotoSearch(server, { personIds: [personId], withPartners: true, limit: 200 }, !!personId);

  const assets = search.data?.assets ?? [];
  const tiles = useMemo(() => assets.map((a) => photoAssetToGridTile(server, a)), [assets, server]);
  const selectedIds = Array.from(selected);
  // P1-05: SearchPhotos returns summary assets without faces; fetch full detail
  // for a single selected photo so "Set Feature Photo" resolves the exact faceId.
  const singleSelectedId = selectedIds.length === 1 ? selectedIds[0] : undefined;
  const singleSelectedDetail = usePhotoAssetDetail(server, singleSelectedId);
  const singleSelectedFace = singleSelectedDetail.data?.asset?.faces.find((f) => f.personId === personId);

  const toggleSelect = useCallback((id: string) => {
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

  if (!server) return null;

  return (
    <div className="flex flex-1 flex-col gap-5 px-margin pt-4 pb-20">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-4">
          {person?.coverThumbUrl && (
            <img
              src={photoMediaUrl(server, person.coverThumbUrl)}
              alt={person.name}
              className="size-16 rounded-full object-cover ring-2 ring-border"
            />
          )}
          <div>
            <h1 className="type-title2 font-bold">{person?.name || "Unnamed"}</h1>
            <p className="text-xs text-text-secondary">
              {stats.data
                ? `${stats.data.photoCount} photos · ${stats.data.videoCount} videos`
                : `${assets.length} photos`}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Link to="/photos/people/manage" className="rounded-xl bg-fill px-3 py-1.5 text-xs font-medium hover:bg-fill-secondary">
            Manage People
          </Link>
          <button
            type="button"
            onClick={() => {
              if (!confirm(`Delete "${person?.name || "Unnamed"}"? Faces will become unassigned; photos are not deleted.`)) return;
              actions.deletePerson.mutate(personId, {
                onSuccess: () => void navigate({ to: "/photos/people" }),
              });
            }}
            className="rounded-xl bg-danger/15 px-3 py-1.5 text-xs font-medium text-danger hover:bg-danger/25"
          >
            Delete Person
          </button>
        </div>
      </div>

      {/* Closest People Merge Suggestions */}
      {(closest.data?.people.length ?? 0) > 0 && (
        <section className="flex flex-col gap-2 rounded-2xl border border-border bg-surface-raised p-4 text-xs">
          <div className="font-semibold">Same person? Merge suggested faces:</div>
          <div className="flex flex-wrap gap-3">
            {closest.data!.people.slice(0, 6).map((cand) => (
              <div key={cand.id} className="flex items-center gap-2 rounded-full bg-background py-1 pr-2.5 pl-1 ring-1 ring-border">
                {cand.coverThumbUrl && (
                  <img
                    src={photoMediaUrl(server, cand.coverThumbUrl)}
                    alt={cand.name}
                    className="size-7 rounded-full object-cover"
                  />
                )}
                <span>{cand.name || "Unnamed"} ({cand.assetCount})</span>
                <button
                  type="button"
                  onClick={() =>
                    actions.mergePeople.mutate({
                      targetPersonId: personId,
                      sourcePersonIds: [cand.id],
                    })
                  }
                  className="rounded-full bg-accent px-2 py-0.5 text-[11px] font-medium text-white"
                >
                  Merge
                </button>
              </div>
            ))}
          </div>
        </section>
      )}

      <PhotoSelectionBar
        server={server}
        selectedIds={selectedIds}
        tiles={tiles}
        onClear={() => setSelected(new Set())}
        extraAction={
          <div className="flex items-center gap-1.5">
            {singleSelectedFace && (
              <button
                type="button"
                onClick={() =>
                  actions.updatePerson.mutate(
                    { personId, coverFaceId: singleSelectedFace.id },
                    { onSuccess: () => setSelected(new Set()) },
                  )
                }
                className="rounded-lg bg-fill px-2.5 py-1.5 text-xs font-medium hover:bg-fill-strong"
              >
                Set Feature Photo
              </button>
            )}
            <button
              type="button"
              onClick={() => setReassignOpen(true)}
              className="rounded-lg bg-amber-500/20 px-2.5 py-1.5 text-xs font-medium text-amber-300 hover:bg-amber-500/30"
            >
              Not this person ({selectedIds.length})
            </button>
          </div>
        }
      />

      {reassignOpen && selectedIds.length > 0 && (
        <div
          role="dialog"
          aria-modal="true"
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4"
          onClick={() => setReassignOpen(false)}
        >
          <div
            className="flex w-full max-w-md flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-5 text-xs shadow-level3"
            onClick={(e) => e.stopPropagation()}
          >
            <h2 className="type-headline font-semibold">
              Reassign / Unmerge {selectedIds.length} photo(s) from {person?.name || "Unnamed"}
            </h2>
            <div className="flex flex-col gap-2">
              <label className="flex items-center gap-2">
                <input type="radio" checked={reassignMode === "detach"} onChange={() => setReassignMode("detach")} />
                <span>Detach faces (leave unassigned)</span>
              </label>
              <label className="flex items-center gap-2">
                <input type="radio" checked={reassignMode === "existing"} onChange={() => setReassignMode("existing")} />
                <span>Move to another existing person</span>
              </label>
              {reassignMode === "existing" && (
                <select
                  value={reassignTargetId}
                  onChange={(e) => setReassignTargetId(e.target.value)}
                  className="rounded-xl border border-border bg-background px-3 py-1.5"
                >
                  <option value="">Choose person…</option>
                  {(people.data ?? [])
                    .filter((p) => p.id !== personId)
                    .map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name || "Unnamed"} ({p.assetCount})
                      </option>
                    ))}
                </select>
              )}
              <label className="flex items-center gap-2">
                <input type="radio" checked={reassignMode === "new"} onChange={() => setReassignMode("new")} />
                <span>Split into a new person</span>
              </label>
              {reassignMode === "new" && (
                <input
                  type="text"
                  value={reassignNewName}
                  onChange={(e) => setReassignNewName(e.target.value)}
                  placeholder="New person name (optional)"
                  className="rounded-xl border border-border bg-background px-3 py-1.5"
                />
              )}
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <Button variant="secondary" onClick={() => setReassignOpen(false)}>
                Cancel
              </Button>
              <Button
                disabled={actions.reassignFaces.isPending || (reassignMode === "existing" && !reassignTargetId)}
                onClick={() =>
                  actions.reassignFaces.mutate(
                    {
                      sourcePersonId: personId,
                      itemIds: selectedIds,
                      detach: reassignMode === "detach",
                      targetPersonId: reassignMode === "existing" ? reassignTargetId : undefined,
                      newPersonName: reassignMode === "new" ? reassignNewName.trim() : undefined,
                    },
                    {
                      onSuccess: () => {
                        setReassignOpen(false);
                        setReassignNewName("");
                        setReassignTargetId("");
                        setSelected(new Set());
                      },
                    },
                  )
                }
              >
                Apply
              </Button>
            </div>
          </div>
        </div>
      )}

      <JustifiedPhotoGrid
        tiles={tiles}
        selectedIds={selected}
        onToggleSelect={toggleSelect}
        onRangeSelect={addRange}
        onSelectGroup={toggleGroup}
        onOpen={(_, idx) => setLightboxIdx(idx)}
      />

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

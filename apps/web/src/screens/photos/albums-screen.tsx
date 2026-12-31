// Photos Albums & Collaborative Album Detail (docs/photos.md §8):
// - Personal, Mavio Home auto-shared, and custom-shared albums
// - Member role management (Owner/Editor/Viewer), Leave Album, Contributions stats
// - JustifiedPhotoGrid + PhotoSelectionBar + Album Map view
// - Collaborative Comments & Likes activity drawer
// - Streaming ZIP download, SharedLinkDialog (+ QR), and Cinema Slideshow launch
import {
  downloadPhotosZip,
  PhotoActivityKind,
  PhotoAlbumRole,
  photoMediaUrl,
  type ServerEntry,
  useCurrentUser,
  usePhotoActions,
  usePhotoAlbumActivities,
  usePhotoAlbumDetail,
  usePhotoAlbums,
  usePhotoAlbumStats,
  useUsers,
} from "@mavio/client-ts";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useCallback, useMemo, useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { CinemaSlideshow } from "../../photos/cinema-slideshow.tsx";
import { JustifiedPhotoGrid, photoAssetToGridTile, PhotoSelectionBar } from "../../photos/justified-grid.tsx";
import { PhotoLightbox } from "../../photos/lightbox.tsx";
import { PhotoMapView } from "../../photos/map-view.tsx";
import { SharedLinkDialog } from "../../photos/modals.tsx";
import { usePhotoSpace } from "../../photos/photo-context.tsx";
import { Button } from "../../ui.tsx";

export function PhotosAlbumsScreen() {
  const { server } = usePhotoSpace();
  const [filterMode, setFilterMode] = useState<"all" | "owned" | "shared">("all");
  const [viewMode, setViewMode] = useState<"grid" | "table">("grid");
  const [sortBy, setSortBy] = useState<"recent" | "name" | "count" | "oldest">("recent");
  const [searchQuery, setSearchQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [desc, setDesc] = useState("");
  const [autoHome, setAutoHome] = useState(false);

  const currentUser = useCurrentUser(server).data;
  const albums = usePhotoAlbums(server, filterMode === "shared");
  const stats = usePhotoAlbumStats(server);
  const actions = usePhotoActions(server);
  const navigate = useNavigate();

  const visibleAlbums = useMemo(() => {
    let list = [...(albums.data ?? [])];
    if (filterMode === "owned" && currentUser) {
      list = list.filter((al) => al.ownerId === currentUser.id);
    }
    const q = searchQuery.trim().toLowerCase();
    if (q) {
      list = list.filter(
        (al) =>
          al.name.toLowerCase().includes(q) ||
          al.description.toLowerCase().includes(q) ||
          al.ownerName.toLowerCase().includes(q),
      );
    }
    list.sort((a, b) => {
      if (sortBy === "name") return a.name.localeCompare(b.name);
      if (sortBy === "count") return b.assetCount - a.assetCount;
      const aSec = Number(a.updateTime?.seconds ?? a.createTime?.seconds ?? 0n);
      const bSec = Number(b.updateTime?.seconds ?? b.createTime?.seconds ?? 0n);
      if (sortBy === "oldest") return aSec - bSec;
      return bSec - aSec;
    });
    return list;
  }, [albums.data, currentUser, filterMode, searchQuery, sortBy]);

  if (!server) return null;

  return (
    <div className="flex flex-1 flex-col gap-6 px-margin pt-4 pb-20">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="mr-2 type-title2 font-bold">{t("photos.albums")}</h1>
          {(
            [
              ["all", `All${stats.data ? ` (${stats.data.owned + stats.data.shared})` : ""}`],
              ["owned", `Owned${stats.data ? ` (${stats.data.owned})` : ""}`],
              ["shared", `Shared${stats.data ? ` (${stats.data.shared})` : ""}`],
            ] as const
          ).map(([k, lbl]) => (
            <button
              key={k}
              type="button"
              onClick={() => setFilterMode(k)}
              className={`rounded-full px-3.5 py-1.5 text-xs font-medium ${
                filterMode === k ? "bg-accent text-white" : "bg-fill text-text-secondary"
              }`}
            >
              {lbl}
            </button>
          ))}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="search"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="Search albums…"
            className="w-44 rounded-xl border border-border bg-surface px-3 py-1.5 text-xs outline-none focus:border-accent"
          />
          <select
            value={sortBy}
            onChange={(e) => setSortBy(e.target.value as typeof sortBy)}
            className="rounded-xl border border-border bg-surface px-2.5 py-1.5 text-xs outline-none"
          >
            <option value="recent">Sort: Most Recent</option>
            <option value="oldest">Sort: Oldest</option>
            <option value="name">Sort: Name (A–Z)</option>
            <option value="count">Sort: Most Items</option>
          </select>
          <div className="inline-flex overflow-hidden rounded-xl border border-border bg-surface text-xs">
            <button
              type="button"
              onClick={() => setViewMode("grid")}
              className={`px-2.5 py-1.5 ${viewMode === "grid" ? "bg-accent text-white" : "text-text-secondary"}`}
            >
              Grid
            </button>
            <button
              type="button"
              onClick={() => setViewMode("table")}
              className={`px-2.5 py-1.5 ${viewMode === "table" ? "bg-accent text-white" : "text-text-secondary"}`}
            >
              Table
            </button>
          </div>
          <Button onClick={() => setCreating((c) => !c)}>
            <Icon name="add" size={16} />
            <span>{t("photos.createAlbum")}</span>
          </Button>
        </div>
      </header>

      {creating && (
        <div className="flex flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-4">
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Album name (e.g. Summer in Hokkaido)"
            className="rounded-xl border border-border bg-background px-3 py-2 text-sm outline-none focus:border-accent"
          />
          <input
            type="text"
            value={desc}
            onChange={(e) => setDesc(e.target.value)}
            placeholder="Description (optional)"
            className="rounded-xl border border-border bg-background px-3 py-2 text-sm outline-none focus:border-accent"
          />
          <label className="flex items-center gap-2 text-xs text-text-secondary">
            <input type="checkbox" checked={autoHome} onChange={(e) => setAutoHome(e.target.checked)} />
            <span>{t("photos.shareWithHome")}</span>
          </label>
          <div className="flex gap-2">
            <Button
              disabled={!name.trim() || actions.createAlbum.isPending}
              onClick={() =>
                actions.createAlbum.mutate(
                  { name: name.trim(), description: desc.trim(), autoHome, activityEnabled: true },
                  {
                    onSuccess: (res) => {
                      setCreating(false);
                      setName("");
                      setDesc("");
                      if (res.album?.id) {
                        void navigate({ to: "/photos/albums/$albumId", params: { albumId: res.album.id } });
                      }
                    },
                  },
                )
              }
            >
              Create
            </Button>
            <Button variant="secondary" onClick={() => setCreating(false)}>
              Cancel
            </Button>
          </div>
        </div>
      )}

      {viewMode === "table" ? (
        <div className="overflow-x-auto rounded-2xl border border-border bg-surface-raised">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-border text-text-secondary">
              <tr>
                <th className="px-4 py-2.5">Album</th>
                <th className="px-4 py-2.5">Owner</th>
                <th className="px-4 py-2.5">Items</th>
                <th className="px-4 py-2.5">Sharing</th>
                <th className="px-4 py-2.5">Updated</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {visibleAlbums.map((al) => (
                <tr key={al.id} className="hover:bg-fill/50">
                  <td className="px-4 py-2.5">
                    <Link
                      to="/photos/albums/$albumId"
                      params={{ albumId: al.id }}
                      className="flex items-center gap-3 font-semibold hover:text-accent-text"
                    >
                      <div className="size-10 shrink-0 overflow-hidden rounded-lg bg-fill">
                        {al.coverThumbUrl && (
                          <img src={photoMediaUrl(server, al.coverThumbUrl)} alt="" className="h-full w-full object-cover" />
                        )}
                      </div>
                      <div className="min-w-0">
                        <div className="truncate">{al.name}</div>
                        {al.description && <div className="truncate text-[11px] font-normal text-text-secondary">{al.description}</div>}
                      </div>
                    </Link>
                  </td>
                  <td className="px-4 py-2.5 text-text-secondary">{al.ownerName}</td>
                  <td className="px-4 py-2.5 font-mono">{al.assetCount}</td>
                  <td className="px-4 py-2.5">
                    {al.autoHome ? "Home Shared" : al.members.length > 0 ? `${al.members.length} member(s)` : "Private"}
                  </td>
                  <td className="px-4 py-2.5 text-text-secondary">
                    {al.updateTime ? new Date(Number(al.updateTime.seconds) * 1000).toLocaleDateString() : "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4">
          {visibleAlbums.map((al) => (
            <Link
              key={al.id}
              to="/photos/albums/$albumId"
              params={{ albumId: al.id }}
              className="group flex flex-col overflow-hidden rounded-2xl border border-border bg-surface-raised transition hover:border-accent"
            >
              <div className="relative aspect-[4/3] w-full overflow-hidden bg-fill">
                {al.coverThumbUrl ? (
                  <img
                    src={photoMediaUrl(server, al.coverThumbUrl)}
                    alt={al.name}
                    loading="lazy"
                    className="h-full w-full object-cover transition duration-300 group-hover:scale-105"
                  />
                ) : (
                  <div className="flex h-full w-full items-center justify-center text-text-tertiary">
                    <Icon name="photos" size={32} />
                  </div>
                )}
                {al.autoHome && (
                  <span className="absolute top-2 right-2 rounded-full bg-black/65 px-2 py-0.5 text-[10px] font-medium text-white">
                    Home
                  </span>
                )}
              </div>
              <div className="p-3">
                <div className="truncate type-callout font-semibold">{al.name}</div>
                <div className="text-xs text-text-secondary">
                  {al.assetCount} items · {al.ownerName}
                </div>
              </div>
            </Link>
          ))}
        </div>
      )}
    </div>
  );
}

export function PhotoAlbumDetailScreen() {
  const { albumId } = useParams({ strict: false }) as { albumId: string };
  const { server } = usePhotoSpace();
  if (!server) return null;
  return <PhotoAlbumDetailBody server={server} albumId={albumId} />;
}

function PhotoAlbumDetailBody({ server, albumId }: { server: ServerEntry; albumId: string }) {
  const { userSettings } = usePhotoSpace();
  const detail = usePhotoAlbumDetail(server, albumId);
  const activities = usePhotoAlbumActivities(server, albumId);
  const actions = usePhotoActions(server);
  const navigate = useNavigate();

  const [comment, setComment] = useState("");
  const [editingMeta, setEditingMeta] = useState(false);
  const [editName, setEditName] = useState("");
  const [editDesc, setEditDesc] = useState("");
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);
  const [slideshow, setSlideshow] = useState(false);
  const [shareOpen, setShareOpen] = useState(false);
  const [showMap, setShowMap] = useState(false);
  const [memberUserId, setMemberUserId] = useState("");
  const [memberRole, setMemberRole] = useState<PhotoAlbumRole>(PhotoAlbumRole.EDITOR);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const users = useUsers(server);
  const currentUser = useCurrentUser(server).data;

  const album = detail.data?.album;
  const assets = detail.data?.assets ?? [];
  const tiles = useMemo(() => assets.map((a) => photoAssetToGridTile(server, a)), [assets, server]);

  // P2-05: Role-based button gating (Owner / Editor / Viewer).
  const isOwner = !!(album && currentUser && album.ownerId === currentUser.id);
  const myMember = album?.members.find((m) => currentUser && m.userId === currentUser.id);
  const canEdit = isOwner || myMember?.role === PhotoAlbumRole.EDITOR;
  const canLeave = !isOwner && !!myMember;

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

  return (
    <div className="flex flex-1 flex-col gap-6 px-margin pt-4 pb-20">
      {album && (
        <header className="flex flex-wrap items-start justify-between gap-4 border-b border-border pb-4">
          <div className="min-w-0 flex-1">
            {editingMeta && isOwner ? (
              <form
                className="flex max-w-lg flex-col gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (!editName.trim()) return;
                  actions.updateAlbum.mutate(
                    {
                      albumId: album.id,
                      name: editName.trim(),
                      description: editDesc.trim(),
                    },
                    { onSuccess: () => setEditingMeta(false) },
                  );
                }}
              >
                <input
                  value={editName}
                  onChange={(e) => setEditName(e.target.value)}
                  className="rounded-xl border border-border bg-surface px-3 py-1.5 type-title2 font-bold outline-none focus:border-accent"
                  autoFocus
                />
                <input
                  value={editDesc}
                  onChange={(e) => setEditDesc(e.target.value)}
                  placeholder="Add an album description…"
                  className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm outline-none focus:border-accent"
                />
                <div className="flex gap-2">
                  <Button type="submit" disabled={!editName.trim() || actions.updateAlbum.isPending}>
                    Save
                  </Button>
                  <Button variant="secondary" onClick={() => setEditingMeta(false)}>
                    Cancel
                  </Button>
                </div>
              </form>
            ) : (
              <div>
                <div className="flex items-center gap-2">
                  <h1
                    onClick={() => {
                      if (!isOwner) return;
                      setEditName(album.name);
                      setEditDesc(album.description);
                      setEditingMeta(true);
                    }}
                    className={`type-title1 font-bold ${isOwner ? "cursor-pointer hover:text-accent-text" : ""}`}
                    title={isOwner ? "Click to edit title and description" : undefined}
                  >
                    {album.name}
                  </h1>
                  {isOwner && (
                    <button
                      type="button"
                      onClick={() => {
                        setEditName(album.name);
                        setEditDesc(album.description);
                        setEditingMeta(true);
                      }}
                      className="rounded-lg bg-fill px-2 py-0.5 text-[11px] text-text-secondary hover:text-on-background"
                    >
                      Edit
                    </button>
                  )}
                </div>
                {album.description && <p className="mt-1 type-body text-text-secondary">{album.description}</p>}
              </div>
            )}
            <div className="mt-2 flex flex-wrap items-center gap-2 text-xs text-text-secondary">
              <span>{assets.length} items</span>
              <span>· Owner: {album.ownerName}</span>
              {album.autoHome && <span className="rounded-full bg-accent/15 px-2 py-0.5 text-accent-text">Home Shared</span>}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {assets.length > 0 && (
              <Button onClick={() => setSlideshow(true)}>
                <Icon name="play" size={15} />
                <span>{t("photos.slideshow")}</span>
              </Button>
            )}
            <Button variant="secondary" onClick={() => setShowMap((m) => !m)}>
              <Icon name="map" size={15} />
              <span>{showMap ? "Grid" : "Map"}</span>
            </Button>
            {isOwner && (
              <>
                <Button
                  variant="secondary"
                  onClick={() =>
                    actions.updateAlbum.mutate({
                      albumId: album.id,
                      setAutoHome: true,
                      autoHome: !album.autoHome,
                    })
                  }
                >
                  <Icon name="users" size={15} />
                  <span>{album.autoHome ? "Home: On" : t("photos.shareWithHome")}</span>
                </Button>
                <Button variant="secondary" onClick={() => setShareOpen(true)}>
                  <Icon name="share" size={15} />
                  <span>Share Link</span>
                </Button>
              </>
            )}
            <Button
              variant="secondary"
              onClick={() =>
                void downloadPhotosZip(server, {
                  albumId: album.id,
                  filename: `${album.name}.zip`,
                  includeMotion: userSettings?.includeMotionInDownload ?? true,
                  archiveSplitMb: userSettings?.archiveSplitMb,
                })
              }
            >
              <Icon name="downloads" size={15} />
              <span>{t("photos.downloadZip")}</span>
            </Button>
            {canLeave && (
              <Button
                variant="secondary"
                onClick={() =>
                  actions.leaveAlbum.mutate(album.id, {
                    onSuccess: () => void navigate({ to: "/photos/albums" }),
                  })
                }
              >
                <span>Leave</span>
              </Button>
            )}
            {isOwner && (
              <Button
                variant="secondary"
                onClick={() =>
                  actions.deleteAlbum.mutate(album.id, {
                    onSuccess: () => void navigate({ to: "/photos/albums" }),
                  })
                }
              >
                <Icon name="trash" size={15} />
              </Button>
            )}
          </div>
        </header>
      )}

      {/* Album Members Management (Owner/Editor/Viewer) */}
      {album && (
        <section className="flex flex-col gap-2.5 rounded-2xl border border-border bg-surface-raised p-4 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-semibold">Members ({album.members.length})</span>
            {isOwner && (users.data?.length ?? 0) > 0 && (
              <div className="flex flex-wrap items-center gap-2">
                <select
                  value={memberUserId}
                  onChange={(e) => setMemberUserId(e.target.value)}
                  className="rounded-lg border border-border bg-background px-2 py-1"
                >
                  <option value="">Add member…</option>
                  {users.data!
                    .filter((u) => u.id !== album.ownerId)
                    .map((u) => (
                      <option key={u.id} value={u.id}>
                        {u.displayName || u.name}
                      </option>
                    ))}
                </select>
                <select
                  value={memberRole}
                  onChange={(e) => setMemberRole(Number(e.target.value) as PhotoAlbumRole)}
                  className="rounded-lg border border-border bg-background px-2 py-1"
                >
                  <option value={PhotoAlbumRole.EDITOR}>Editor</option>
                  <option value={PhotoAlbumRole.VIEWER}>Viewer</option>
                </select>
                <Button
                  variant="secondary"
                  disabled={!memberUserId || actions.updateAlbumMembers.isPending}
                  onClick={() =>
                    actions.updateAlbumMembers.mutate(
                      { albumId: album.id, members: [{ userId: memberUserId, role: memberRole }] },
                      { onSuccess: () => setMemberUserId("") },
                    )
                  }
                >
                  Add
                </Button>
              </div>
            )}
          </div>
          {album.members.length > 0 && (
            <div className="flex flex-wrap gap-2">
              {album.members.map((m) => (
                <span
                  key={m.userId}
                  className="inline-flex items-center gap-1.5 rounded-full bg-background px-3 py-1 ring-1 ring-border"
                >
                  <span>{m.userName || m.userId}</span>
                  <span className="text-text-tertiary">
                    {m.role === PhotoAlbumRole.OWNER ? "Owner" : m.role === PhotoAlbumRole.EDITOR ? "Editor" : "Viewer"}
                  </span>
                  {isOwner && m.role !== PhotoAlbumRole.OWNER && (
                    <button
                      type="button"
                      onClick={() =>
                        actions.updateAlbumMembers.mutate({ albumId: album.id, removeUserIds: [m.userId] })
                      }
                      className="text-text-tertiary hover:text-danger"
                      title="Remove member"
                    >
                      <Icon name="close" size={11} />
                    </button>
                  )}
                </span>
              ))}
            </div>
          )}
        </section>
      )}

      <PhotoSelectionBar
        server={server}
        selectedIds={Array.from(selected)}
        tiles={tiles}
        onClear={() => setSelected(new Set())}
        extraAction={
          canEdit ? (
            <button
              type="button"
              onClick={() =>
                actions.removeAlbumAssets.mutate(
                  { albumId, itemIds: Array.from(selected) },
                  { onSuccess: () => setSelected(new Set()) },
                )
              }
              className="rounded-lg bg-fill px-2.5 py-1.5 text-xs font-medium text-danger hover:bg-fill-strong"
            >
              Remove from Album
            </button>
          ) : undefined
        }
      />

      {/* Album Map or Justified Photo Grid */}
      {showMap ? (
        <div className="h-[60vh] overflow-hidden rounded-2xl border border-border">
          <PhotoMapView
            server={server}
            albumId={albumId}
            onOpenAsset={(id) => {
              const idx = assets.findIndex((a) => a.itemId === id);
              setLightboxIdx(idx >= 0 ? idx : 0);
            }}
          />
        </div>
      ) : (
        <JustifiedPhotoGrid
          tiles={tiles}
          selectedIds={selected}
          onToggleSelect={toggleSelect}
          onRangeSelect={addRange}
          onSelectGroup={toggleGroup}
          onOpen={(_, idx) => setLightboxIdx(idx)}
        />
      )}

      {/* Collaborative Activity (Comments & Likes) */}
      {album?.activityEnabled && (
        <section className="flex flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-4">
          <div className="flex items-center justify-between">
            <h2 className="type-headline font-semibold">Activity & Comments</h2>
            <button
              type="button"
              onClick={() =>
                actions.addAlbumActivity.mutate({
                  albumId,
                  kind: PhotoActivityKind.LIKE,
                })
              }
              className="inline-flex items-center gap-1 rounded-full bg-fill px-3 py-1 text-xs hover:text-rose-400"
            >
              <Icon name="favorite" size={13} /> Like Album
            </button>
          </div>

          <div className="flex flex-col gap-2">
            {(activities.data ?? []).map((act) => (
              <div key={act.id} className="flex items-center justify-between rounded-xl bg-background px-3 py-2 text-xs">
                <div>
                  <span className="font-semibold">{act.userName}</span>{" "}
                  <span className="text-text-secondary">
                    {act.kind === PhotoActivityKind.LIKE ? "liked this album" : act.comment}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => actions.deleteAlbumActivity.mutate({ albumId, activityId: act.id })}
                  className="text-text-tertiary hover:text-danger"
                >
                  <Icon name="close" size={12} />
                </button>
              </div>
            ))}
          </div>

          <form
            className="flex gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (!comment.trim()) return;
              actions.addAlbumActivity.mutate(
                { albumId, kind: PhotoActivityKind.COMMENT, comment: comment.trim() },
                { onSuccess: () => setComment("") },
              );
            }}
          >
            <input
              type="text"
              value={comment}
              onChange={(e) => setComment(e.target.value)}
              placeholder="Write a comment for family members…"
              className="flex-1 rounded-xl border border-border bg-background px-3 py-2 text-xs outline-none focus:border-accent"
            />
            <Button type="submit" disabled={!comment.trim()}>
              Post
            </Button>
          </form>
        </section>
      )}

      {album && (
        <SharedLinkDialog
          open={shareOpen}
          server={server}
          albumId={album.id}
          onClose={() => setShareOpen(false)}
        />
      )}

      {lightboxIdx !== null && (
        <PhotoLightbox
          server={server}
          itemIds={assets.map((a) => a.itemId)}
          initialIndex={lightboxIdx}
          albumId={albumId}
          onClose={() => setLightboxIdx(null)}
        />
      )}

      {slideshow && album && (
        <CinemaSlideshow
          server={server}
          title={album.name}
          itemIds={assets.map((a) => a.itemId)}
          assets={assets}
          onClose={() => setSlideshow(false)}
        />
      )}
    </div>
  );
}

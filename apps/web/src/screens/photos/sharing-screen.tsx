// Photos Sharing (Partner Timeline & External Shared Links with Edit + QR Code)
// + Public Shared Link Gallery (/s/p/$slug, accessible anonymously or via password).
import {
  type PhotoAsset,
  PhotoMediaType,
  photoMediaUrl,
  type ServerEntry,
  SharedLinkKind,
  usePhotoActions,
  usePhotoAlbums,
  usePhotoPartners,
  usePhotoSearch,
  usePhotoSharedLinks,
  useUsers,
  verifyPublicSharedLink,
} from "@mavio/client-ts";
import { Link, useParams } from "@tanstack/react-router";
import { useEffect, useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { QrCodeDialog, SharedLinkDialog } from "../../photos/modals.tsx";
import { usePhotoSpace } from "../../photos/photo-context.tsx";
import { Button } from "../../ui.tsx";

export function PhotosSharingScreen() {
  const { server } = usePhotoSpace();
  if (!server) return null;
  return <PhotosSharingBody server={server} />;
}

function PhotosSharingBody({ server }: { server: ServerEntry }) {
  const partners = usePhotoPartners(server);
  const links = usePhotoSharedLinks(server);
  const albums = usePhotoAlbums(server);
  const users = useUsers(server);
  const actions = usePhotoActions(server);

  const [partnerUserId, setPartnerUserId] = useState("");
  const [selectedAlbumId, setSelectedAlbumId] = useState("");
  const [createOpen, setCreateOpen] = useState(false);
  const [editLink, setEditLink] = useState<{
    id: string;
    slug: string;
    title: string;
    description: string;
    allowDownload: boolean;
    showExif: boolean;
    allowUpload: boolean;
  } | null>(null);
  const [qrUrl, setQrUrl] = useState<{ url: string; title: string } | null>(null);
  const [manageLinkId, setManageLinkId] = useState<string | null>(null);
  const [assetPickerQuery, setAssetPickerQuery] = useState("");
  const pickerAssets = usePhotoSearch(
    server,
    { query: assetPickerQuery.trim() || undefined, limit: 60 },
    !!manageLinkId,
  );
  const activeManageLink = (links.data ?? []).find((l) => l.id === manageLinkId);

  return (
    <div className="flex flex-1 flex-col gap-8 px-margin pt-4 pb-20">
      <h1 className="type-title2 font-bold">{t("photos.sharing")}</h1>

      {/* Partner Sharing */}
      <section className="flex flex-col gap-4 rounded-2xl border border-border bg-surface-raised p-5">
        <div>
          <h2 className="type-headline font-semibold">{t("photos.partners")}</h2>
          <p className="text-xs text-text-secondary">
            Share your timeline with a spouse or family partner. Archived, hidden, locked and trashed photos stay strictly private.
          </p>
        </div>

        <div className="flex flex-wrap gap-2">
          <select
            value={partnerUserId}
            onChange={(e) => setPartnerUserId(e.target.value)}
            className="rounded-xl border border-border bg-background px-3 py-2 text-xs outline-none"
          >
            <option value="">Select household user…</option>
            {(users.data ?? []).map((u) => (
              <option key={u.id} value={u.id}>
                {u.displayName || u.name}
              </option>
            ))}
          </select>
          <Button
            disabled={!partnerUserId}
            onClick={() =>
              actions.addPartner.mutate(partnerUserId, { onSuccess: () => setPartnerUserId("") })
            }
          >
            Add Partner
          </Button>
        </div>

        <div className="flex flex-col gap-2">
          {(partners.data ?? []).map((pt) => (
            <div
              key={`${pt.direction}-${pt.userId}`}
              className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-background px-4 py-2.5 text-xs"
            >
              <div>
                {pt.direction === "shared_with" ? (
                  <Link
                    to="/photos/partners/$userId"
                    params={{ userId: pt.userId }}
                    className="font-semibold text-accent-text hover:underline"
                  >
                    {pt.userName || pt.userId}
                  </Link>
                ) : (
                  <span className="font-semibold">{pt.userName || pt.userId}</span>
                )}
                <span className="ml-2 text-text-secondary">
                  {pt.direction === "shared_by" ? "You share with them" : "Shares with you"}
                </span>
              </div>
              <div className="flex items-center gap-3">
                {pt.direction === "shared_with" && (
                  <>
                    <Link
                      to="/photos/partners/$userId"
                      params={{ userId: pt.userId }}
                      className="rounded-lg bg-fill px-2.5 py-1 hover:bg-fill-secondary"
                    >
                      View Timeline
                    </Link>
                    <label className="flex items-center gap-1.5">
                      <input
                        type="checkbox"
                        checked={pt.inTimeline}
                        onChange={(e) =>
                          actions.updatePartner.mutate({
                            partnerUserId: pt.userId,
                            inTimeline: e.target.checked,
                          })
                        }
                      />
                      <span>Show in timeline</span>
                    </label>
                  </>
                )}
                {pt.direction === "shared_by" && (
                  <button
                    type="button"
                    onClick={() => actions.removePartner.mutate(pt.userId)}
                    className="text-danger hover:underline"
                  >
                    Remove
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      </section>

      {/* External Shared Links */}
      <section className="flex flex-col gap-4 rounded-2xl border border-border bg-surface-raised p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="type-headline font-semibold">{t("photos.sharedLinks")}</h2>
            <p className="text-xs text-text-secondary">{t("photos.stripExifNotice")}</p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <select
              value={selectedAlbumId}
              onChange={(e) => setSelectedAlbumId(e.target.value)}
              className="rounded-xl border border-border bg-background px-3 py-2 text-xs"
            >
              <option value="">Choose album to share…</option>
              {(albums.data ?? []).map((al) => (
                <option key={al.id} value={al.id}>
                  {al.name} ({al.assetCount})
                </option>
              ))}
            </select>
            <Button disabled={!selectedAlbumId} onClick={() => setCreateOpen(true)}>
              <Icon name="share" size={14} />
              <span>Create Shared Link</span>
            </Button>
          </div>
        </div>

        <div className="flex flex-col gap-2">
          {(links.data ?? []).length === 0 ? (
            <p className="text-xs text-text-secondary">No active shared links yet.</p>
          ) : (
            links.data!.map((l) => {
              const url = `${window.location.origin}/s/p/${l.slug}`;
              return (
                <div
                  key={l.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-background px-4 py-3 text-xs"
                >
                  <div className="min-w-0">
                    <div className="font-semibold">{l.title || l.slug}</div>
                    <div className="truncate text-text-secondary">{url}</div>
                    <div className="mt-1 flex flex-wrap gap-2 text-[11px] text-text-tertiary">
                      {l.hasPassword && <span>Password protected</span>}
                      <span>{l.showExif ? "EXIF visible" : "EXIF stripped"}</span>
                      {l.allowDownload && <span>Downloadable</span>}
                      {l.allowUpload && <span>Guest upload</span>}
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Button variant="secondary" onClick={() => void navigator.clipboard?.writeText(url)}>
                      <Icon name="copy" size={13} />
                      <span>Copy</span>
                    </Button>
                    <Button variant="secondary" onClick={() => setQrUrl({ url, title: l.title || l.slug })}>
                      <span>QR</span>
                    </Button>
                    {l.kind === SharedLinkKind.SELECTION && (
                      <Button variant="secondary" onClick={() => setManageLinkId(l.id)}>
                        <span>Photos ({l.itemIds.length})</span>
                      </Button>
                    )}
                    <Button
                      variant="secondary"
                      onClick={() =>
                        setEditLink({
                          id: l.id,
                          slug: l.slug,
                          title: l.title,
                          description: l.description,
                          allowDownload: l.allowDownload,
                          showExif: l.showExif,
                          allowUpload: l.allowUpload,
                        })
                      }
                    >
                      <span>Edit</span>
                    </Button>
                    <Button variant="secondary" onClick={() => actions.deleteSharedLink.mutate(l.id)}>
                      <Icon name="trash" size={13} />
                    </Button>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </section>

      <SharedLinkDialog
        open={createOpen}
        server={server}
        albumId={selectedAlbumId}
        onClose={() => setCreateOpen(false)}
      />

      {editLink && (
        <SharedLinkDialog
          open={true}
          server={server}
          existing={editLink}
          onClose={() => setEditLink(null)}
        />
      )}

      <QrCodeDialog
        open={!!qrUrl}
        url={qrUrl?.url ?? ""}
        title={qrUrl?.title}
        onClose={() => setQrUrl(null)}
      />

      {/* G-07: Manage Selection Shared Link Assets Modal */}
      {activeManageLink && (
        <div
          role="dialog"
          aria-modal="true"
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4"
          onClick={() => setManageLinkId(null)}
        >
          <div
            className="flex max-h-[85vh] w-full max-w-3xl flex-col gap-4 overflow-hidden rounded-2xl border border-border bg-surface-raised p-5 text-xs shadow-level3"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <div>
                <h2 className="type-headline font-semibold">
                  Manage Shared Link Photos — {activeManageLink.title || activeManageLink.slug}
                </h2>
                <p className="text-text-secondary">
                  {activeManageLink.itemIds.length} photo(s) currently in this selection link.
                </p>
              </div>
              <button
                type="button"
                onClick={() => setManageLinkId(null)}
                className="rounded-lg bg-fill p-1.5 hover:bg-fill-strong"
              >
                <Icon name="close" size={16} />
              </button>
            </div>

            {activeManageLink.itemIds.length > 0 && (
              <div>
                <div className="mb-1.5 font-semibold">Currently Shared (click × to remove)</div>
                <div className="flex flex-wrap gap-2">
                  {activeManageLink.itemIds.map((itemId) => (
                    <div
                      key={itemId}
                      className="flex items-center gap-1.5 rounded-full border border-border bg-background px-2.5 py-1"
                    >
                      <span className="font-mono text-[11px]">{itemId.slice(0, 8)}…</span>
                      <button
                        type="button"
                        onClick={() =>
                          actions.removeSharedLinkAssets.mutate({
                            linkId: activeManageLink.id,
                            itemIds: [itemId],
                          })
                        }
                        className="text-danger hover:underline"
                        title="Remove from link"
                      >
                        ×
                      </button>
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div className="flex flex-1 flex-col gap-2 overflow-hidden">
              <div className="flex items-center gap-2">
                <input
                  type="search"
                  value={assetPickerQuery}
                  onChange={(e) => setAssetPickerQuery(e.target.value)}
                  placeholder="Search your library to add or remove photos…"
                  className="flex-1 rounded-xl border border-border bg-background px-3 py-1.5 outline-none focus:border-accent"
                />
              </div>
              <div className="grid flex-1 grid-cols-3 gap-2 overflow-y-auto sm:grid-cols-5">
                {(pickerAssets.data?.assets ?? []).map((a) => {
                  const included = activeManageLink.itemIds.includes(a.itemId);
                  return (
                    <button
                      key={a.itemId}
                      type="button"
                      onClick={() => {
                        if (included) {
                          actions.removeSharedLinkAssets.mutate({
                            linkId: activeManageLink.id,
                            itemIds: [a.itemId],
                          });
                        } else {
                          actions.addSharedLinkAssets.mutate({
                            linkId: activeManageLink.id,
                            itemIds: [a.itemId],
                          });
                        }
                      }}
                      className={`group relative aspect-square overflow-hidden rounded-xl border ${
                        included ? "border-accent ring-2 ring-accent" : "border-border"
                      }`}
                    >
                      <img
                        src={photoMediaUrl(server, a.thumbUrl)}
                        alt={a.originalFileName}
                        className="h-full w-full object-cover"
                      />
                      <span
                        className={`absolute top-1.5 right-1.5 rounded-full px-1.5 py-0.5 text-[10px] font-semibold ${
                          included ? "bg-accent text-white" : "bg-black/60 text-white"
                        }`}
                      >
                        {included ? "✓ Added" : "+ Add"}
                      </span>
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

/** Public standalone gallery at /s/p/$slug (works without signing in). */
export function PublicPhotoShareScreen() {
  const { slug } = useParams({ strict: false }) as { slug: string };
  const [password, setPassword] = useState("");
  const [needsPassword, setNeedsPassword] = useState(false);
  const [title, setTitle] = useState("");
  const [allowDownload, setAllowDownload] = useState(false);
  const [allowUpload, setAllowUpload] = useState(false);
  const [assets, setAssets] = useState<PhotoAsset[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [active, setActive] = useState<PhotoAsset | null>(null);
  const [uploadStatus, setUploadStatus] = useState<string | null>(null);

  const load = async (pw?: string) => {
    setError(null);
    try {
      const res = await verifyPublicSharedLink(window.location.origin, { slug, password: pw });
      setTitle(res.link?.title || slug);
      setAllowDownload(res.link?.allowDownload ?? false);
      setAllowUpload(res.link?.allowUpload ?? false);
      if (res.passwordRequired) {
        setNeedsPassword(true);
        setAssets([]);
      } else {
        setNeedsPassword(false);
        setAssets(res.assets);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [slug]);

  const handleGuestUpload = async (files: FileList | null) => {
    if (!files?.length) return;
    setUploadStatus(`Uploading ${files.length} file(s)…`);
    try {
      for (const file of Array.from(files)) {
        const res = await fetch(`/photos/public/${encodeURIComponent(slug)}/upload`, {
          method: "POST",
          headers: {
            "X-Mavio-Filename": file.name,
            ...(password ? { "X-Mavio-Share-Password": password } : {}),
          },
          body: file,
        });
        if (!res.ok) throw new Error(await res.text());
      }
      setUploadStatus("Uploaded! Refreshing gallery…");
      await load(password || undefined);
      setUploadStatus(null);
    } catch (err) {
      setUploadStatus(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <div className="min-h-screen bg-background px-6 py-8 text-on-background">
      <div className="mx-auto flex max-w-6xl flex-col gap-6">
        <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border pb-4">
          <div>
            <h1 className="type-title1 font-bold">{title || "Shared Photos"}</h1>
            <p className="text-xs text-text-secondary">Shared via Mavio Photos</p>
          </div>
          {allowUpload && !needsPassword && (
            <label className="inline-flex cursor-pointer items-center gap-2 rounded-full bg-accent px-4 py-2 text-xs font-medium text-white">
              <Icon name="upload" size={14} />
              <span>Upload Photos</span>
              <input
                type="file"
                multiple
                accept="image/*,video/*"
                className="hidden"
                onChange={(e) => void handleGuestUpload(e.target.files)}
              />
            </label>
          )}
        </header>

        {uploadStatus && <p className="text-xs text-accent-text">{uploadStatus}</p>}
        {error && <p className="rounded-xl bg-danger/10 p-3 text-sm text-danger">{error}</p>}

        {needsPassword ? (
          <form
            className="mx-auto flex w-full max-w-sm flex-col gap-3 rounded-2xl border border-border bg-surface-raised p-6"
            onSubmit={(e) => {
              e.preventDefault();
              void load(password);
            }}
          >
            <Icon name="lock" size={28} className="text-accent-text" />
            <h2 className="type-headline font-semibold">Password required</h2>
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Enter share password"
              className="rounded-xl border border-border bg-background px-3 py-2 text-sm outline-none focus:border-accent"
            />
            <Button type="submit">Unlock Gallery</Button>
          </form>
        ) : (
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
            {assets.map((a) => (
              <button
                key={a.itemId}
                type="button"
                onClick={() => setActive(a)}
                className="aspect-square overflow-hidden rounded-xl bg-surface-raised"
              >
                <img
                  src={photoMediaUrl(undefined, a.thumbUrl)}
                  alt={a.originalFileName}
                  loading="lazy"
                  className="h-full w-full object-cover"
                />
              </button>
            ))}
          </div>
        )}

        {active && (
          <div
            role="dialog"
            aria-modal="true"
            className="fixed inset-0 z-50 flex flex-col items-center justify-center bg-black/95 p-6 text-white"
            onClick={() => setActive(null)}
          >
            <div className="mb-3 flex w-full max-w-4xl items-center justify-between" onClick={(e) => e.stopPropagation()}>
              <span className="truncate text-sm">{active.originalFileName}</span>
              <div className="flex gap-2">
                {allowDownload && active.originalUrl && (
                  <a
                    href={active.originalUrl}
                    download={active.originalFileName}
                    className="rounded-full bg-white/15 px-3 py-1 text-xs hover:bg-white/25"
                  >
                    Download
                  </a>
                )}
                <button type="button" onClick={() => setActive(null)} className="rounded-full bg-white/15 p-1.5">
                  <Icon name="close" size={16} />
                </button>
              </div>
            </div>
            {active.mediaType === PhotoMediaType.VIDEO ? (
              <video
                src={active.streamUrl || active.originalUrl || active.previewUrl}
                poster={active.previewUrl || active.thumbUrl}
                controls
                autoPlay
                playsInline
                onClick={(e) => e.stopPropagation()}
                className="max-h-[82vh] max-w-full rounded-lg object-contain"
              />
            ) : (
              <img
                src={active.previewUrl || active.thumbUrl}
                alt={active.originalFileName}
                onClick={(e) => e.stopPropagation()}
                className="max-h-[82vh] max-w-full rounded-lg object-contain"
              />
            )}
          </div>
        )}
      </div>
    </div>
  );
}

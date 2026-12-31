// Accessible native <dialog> modals for Mavio Photos:
// - QrCodeDialog (SVG QR code rendered with uqr)
// - SharedLinkDialog (Create / Edit shared link + instant QR handoff)
// - ShortcutsDialog (? keyboard cheat sheet)
// - ShiftDateDialog (Relative time shift + IANA timezone picker)
// - JumpToDateDialog (G calendar heatmap jump-to-month)
import {
  type ServerEntry,
  SharedLinkKind,
  usePhotoActions,
  usePhotoCalendarHeatmap,
} from "@mavio/client-ts";
import { renderSVG } from "uqr";
import { useEffect, useMemo, useRef, useState } from "react";

import { Icon } from "../icon.tsx";

function useNativeDialog(ref: React.RefObject<HTMLDialogElement | null>, open: boolean) {
  useEffect(() => {
    const dlg = ref.current;
    if (!dlg) return;
    if (open && !dlg.open) dlg.showModal();
    if (!open && dlg.open) dlg.close();
  }, [open, ref]);
}

/** Crisp SVG QR code modal for sharing links with phones/guests. */
export function QrCodeDialog({
  open,
  url,
  title = "Share QR Code",
  onClose,
}: {
  open: boolean;
  url: string;
  title?: string;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);
  const [copied, setCopied] = useState(false);

  const svgMarkup = useMemo(() => {
    if (!url) return "";
    return renderSVG(url, { ecc: "M", border: 2 });
  }, [url]);

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="qr-dialog-title"
      className="m-auto w-[min(360px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-3 flex items-center justify-between">
        <h1 id="qr-dialog-title" className="type-title3 font-semibold">
          {title}
        </h1>
        <button type="button" onClick={onClose} aria-label="Close" className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      <div
        className="mx-auto mb-3 flex aspect-square w-56 items-center justify-center overflow-hidden rounded-xl bg-white p-3"
        dangerouslySetInnerHTML={{ __html: svgMarkup }}
      />
      <div className="mb-3 flex items-center gap-2 rounded-xl border border-border bg-surface px-2.5 py-2 text-xs">
        <span className="min-w-0 flex-1 truncate font-mono">{url}</span>
        <button
          type="button"
          onClick={() => {
            void navigator.clipboard.writeText(url);
            setCopied(true);
            setTimeout(() => setCopied(false), 1800);
          }}
          className="shrink-0 rounded-lg bg-accent px-2.5 py-1 font-medium text-white"
        >
          {copied ? "Copied" : "Copy"}
        </button>
      </div>
    </dialog>
  );
}

/** Create or edit an external SharedLink with full permission controls + QR handoff. */
export function SharedLinkDialog({
  open,
  server,
  albumId,
  itemIds,
  existing,
  onClose,
}: {
  open: boolean;
  server: ServerEntry | undefined;
  albumId?: string;
  itemIds?: string[];
  existing?: {
    id: string;
    slug: string;
    title: string;
    description: string;
    allowDownload: boolean;
    showExif: boolean;
    allowUpload: boolean;
  };
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);
  const actions = usePhotoActions(server);

  const [title, setTitle] = useState(existing?.title ?? "");
  const [description, setDescription] = useState(existing?.description ?? "");
  const [slug, setSlug] = useState(existing?.slug ?? "");
  const [password, setPassword] = useState("");
  const [clearPassword, setClearPassword] = useState(false);
  const [expiresDays, setExpiresDays] = useState("0");
  const [allowDownload, setAllowDownload] = useState(existing?.allowDownload ?? true);
  const [showExif, setShowExif] = useState(existing?.showExif ?? false);
  const [allowUpload, setAllowUpload] = useState(existing?.allowUpload ?? false);
  const [createdUrl, setCreatedUrl] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const days = Number(expiresDays);
    const expiresAt = days > 0 ? new Date(Date.now() + days * 86400_000) : undefined;
    if (existing) {
      await actions.updateSharedLink.mutateAsync({
        linkId: existing.id,
        title,
        description,
        password: password || undefined,
        clearPassword,
        expiresAt,
        setAllowDownload: true,
        allowDownload,
        setShowExif: true,
        showExif,
        setAllowUpload: true,
        allowUpload,
      });
      onClose();
      return;
    }
    const resp = await actions.createSharedLink.mutateAsync({
      kind: albumId ? SharedLinkKind.ALBUM : SharedLinkKind.SELECTION,
      albumId,
      itemIds,
      title,
      description,
      slug: slug.trim() || undefined,
      password: password || undefined,
      expiresAt,
      allowDownload,
      showExif,
      allowUpload,
    });
    const key = resp.link?.slug || resp.link?.token || "";
    setCreatedUrl(`${window.location.origin}/s/p/${key}`);
  };

  if (createdUrl) {
    return <QrCodeDialog open={open} url={createdUrl} title="Shared Link Ready" onClose={onClose} />;
  }

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="share-link-dialog-title"
      className="m-auto w-[min(460px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-4 flex items-center justify-between">
        <h1 id="share-link-dialog-title" className="type-title3 font-semibold">
          {existing ? "Edit Shared Link" : "Create Shared Link"}
        </h1>
        <button type="button" onClick={onClose} aria-label="Close" className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      <form onSubmit={(e) => void handleSubmit(e)} className="flex flex-col gap-3">
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Title
          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="e.g. Summer Trip 2026"
            className="rounded-lg border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
          />
        </label>
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Description
          <input
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            placeholder="Optional note for guests"
            className="rounded-lg border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
          />
        </label>
        {!existing && (
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            Custom URL Slug (optional)
            <input
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
              placeholder="e.g. kyoto-2026"
              className="rounded-lg border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
            />
          </label>
        )}
        <div className="grid grid-cols-2 gap-2">
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            Password (optional)
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={existing ? "Leave blank to keep" : "No password"}
              className="rounded-lg border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            Expires After
            <select
              value={expiresDays}
              onChange={(e) => setExpiresDays(e.target.value)}
              className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
            >
              <option value="0">Never</option>
              <option value="1">24 hours</option>
              <option value="7">7 days</option>
              <option value="30">30 days</option>
              <option value="90">90 days</option>
            </select>
          </label>
        </div>
        {existing && (
          <label className="flex items-center gap-2 text-xs">
            <input type="checkbox" checked={clearPassword} onChange={(e) => setClearPassword(e.target.checked)} />
            Remove existing password
          </label>
        )}
        <div className="flex flex-col gap-2 rounded-xl border border-border bg-surface p-3 text-sm">
          <label className="flex items-center justify-between">
            <span>Allow downloads</span>
            <input type="checkbox" checked={allowDownload} onChange={(e) => setAllowDownload(e.target.checked)} />
          </label>
          <label className="flex items-center justify-between">
            <span>Show EXIF & GPS location</span>
            <input type="checkbox" checked={showExif} onChange={(e) => setShowExif(e.target.checked)} />
          </label>
          <label className="flex items-center justify-between">
            <span>Allow guest uploads</span>
            <input type="checkbox" checked={allowUpload} onChange={(e) => setAllowUpload(e.target.checked)} />
          </label>
        </div>
        <div className="mt-1 flex justify-end gap-2">
          <button type="button" onClick={onClose} className="rounded-lg bg-fill px-3.5 py-1.5 text-sm font-medium">
            Cancel
          </button>
          <button
            type="submit"
            disabled={actions.createSharedLink.isPending || actions.updateSharedLink.isPending}
            className="rounded-lg bg-accent px-4 py-1.5 text-sm font-medium text-white hover:opacity-90"
          >
            {existing ? "Save Changes" : "Create & Show QR"}
          </button>
        </div>
      </form>
    </dialog>
  );
}

/** Keyboard shortcuts cheat sheet modal (`?`). */
export function ShortcutsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);

  const items: [string, string][] = [
    ["← / →", "Previous / Next photo in lightbox"],
    ["↑ / ↓", "Switch photo inside a stack"],
    ["Space", "Play / pause video or slideshow"],
    ["Z", "Toggle 2× zoom (wheel/pinch up to 8×)"],
    ["F", "Favorite / unfavorite"],
    ["I", "Toggle info & EXIF drawer"],
    ["E", "Open non-destructive crop & rotate editor"],
    ["[ / ]", "Rotate 90° left / right in editor"],
    ["⌘C / Ctrl+C", "Copy current photo to clipboard"],
    ["Shift + Click", "Select range of photos"],
    ["⌘A / Ctrl+A", "Select all visible photos"],
    ["G", "Jump to date (calendar heatmap)"],
    ["⌘V / Ctrl+V", "Paste image from clipboard to upload"],
    ["Delete", "Move photo to Trash"],
    ["?", "Open keyboard shortcuts"],
    ["Esc", "Close modal / clear selection"],
  ];

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="shortcuts-title"
      className="m-auto w-[min(480px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-3 flex items-center justify-between">
        <h1 id="shortcuts-title" className="type-title3 font-semibold">
          Keyboard Shortcuts
        </h1>
        <button type="button" onClick={onClose} aria-label="Close" className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      <div className="grid grid-cols-1 gap-1.5 text-sm">
        {items.map(([k, desc]) => (
          <div key={k} className="flex items-center justify-between rounded-lg bg-surface px-3 py-1.5">
            <span className="text-text-secondary">{desc}</span>
            <kbd className="rounded border border-border bg-surface-raised px-2 py-0.5 font-mono text-xs">{k}</kbd>
          </div>
        ))}
      </div>
    </dialog>
  );
}

const COMMON_TIMEZONES = [
  "",
  "UTC",
  "Asia/Shanghai",
  "Asia/Tokyo",
  "Asia/Seoul",
  "Asia/Singapore",
  "Asia/Hong_Kong",
  "Asia/Taipei",
  "America/Los_Angeles",
  "America/Denver",
  "America/Chicago",
  "America/New_York",
  "Europe/London",
  "Europe/Paris",
  "Europe/Berlin",
  "Australia/Sydney",
  "Pacific/Auckland",
];

/** Relative date/time shift + IANA timezone modal (Immich-grade camera clock fix). */
export function ShiftDateDialog({
  open,
  count,
  onClose,
  onSubmit,
}: {
  open: boolean;
  count: number;
  onClose: () => void;
  onSubmit: (deltaMinutes: number, timeZone: string) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);
  const [days, setDays] = useState(0);
  const [hours, setHours] = useState(0);
  const [minutes, setMinutes] = useState(0);
  const [tz, setTz] = useState("");

  const totalMinutes = days * 1440 + hours * 60 + minutes;

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="shift-date-title"
      className="m-auto w-[min(420px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-3 flex items-center justify-between">
        <h1 id="shift-date-title" className="type-title3 font-semibold">
          Shift Date & Timezone ({count})
        </h1>
        <button type="button" onClick={onClose} aria-label="Close" className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      <p className="mb-3 text-xs text-text-secondary">
        Fix camera clock drift or travel timezone offsets across all selected photos at once.
      </p>
      <div className="mb-3 grid grid-cols-3 gap-2">
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Days (±)
          <input
            type="number"
            value={days}
            onChange={(e) => setDays(Number(e.target.value))}
            className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
          />
        </label>
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Hours (±)
          <input
            type="number"
            value={hours}
            onChange={(e) => setHours(Number(e.target.value))}
            className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
          />
        </label>
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Minutes (±)
          <input
            type="number"
            value={minutes}
            onChange={(e) => setMinutes(Number(e.target.value))}
            className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
          />
        </label>
      </div>
      <label className="mb-4 flex flex-col gap-1 text-xs text-text-secondary">
        IANA Timezone (optional)
        <select
          value={tz}
          onChange={(e) => setTz(e.target.value)}
          className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
        >
          {COMMON_TIMEZONES.map((z) => (
            <option key={z || "keep"} value={z}>
              {z || "Keep existing timezone"}
            </option>
          ))}
        </select>
      </label>
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onClose} className="rounded-lg bg-fill px-3.5 py-1.5 text-sm font-medium">
          Cancel
        </button>
        <button
          type="button"
          onClick={() => onSubmit(totalMinutes, tz)}
          className="rounded-lg bg-accent px-4 py-1.5 text-sm font-medium text-white"
        >
          Apply Shift
        </button>
      </div>
    </dialog>
  );
}

/** Calendar Heatmap Jump-to-Date modal (`G` shortcut). */
export function JumpToDateDialog({
  open,
  server,
  onClose,
  onJumpMonth,
}: {
  open: boolean;
  server: ServerEntry | undefined;
  onClose: () => void;
  onJumpMonth: (yyyymm: number) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);
  const heatmap = usePhotoCalendarHeatmap(server, undefined, undefined, open).data ?? [];

  const byYearMonth = useMemo(() => {
    const map = new Map<number, Map<number, number>>();
    for (const d of heatmap) {
      const [ys, ms] = d.date.split("-");
      const y = Number(ys);
      const m = Number(ms);
      if (!y || !m) continue;
      let ym = map.get(y);
      if (!ym) {
        ym = new Map();
        map.set(y, ym);
      }
      ym.set(m, (ym.get(m) ?? 0) + d.count);
    }
    return Array.from(map.entries()).sort((a, b) => b[0] - a[0]);
  }, [heatmap]);

  const monthNames = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="jump-date-title"
      className="m-auto w-[min(560px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-3 flex items-center justify-between">
        <h1 id="jump-date-title" className="type-title3 font-semibold">
          Jump to Date
        </h1>
        <button type="button" onClick={onClose} aria-label="Close" className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      {byYearMonth.length === 0 ? (
        <p className="py-8 text-center text-sm text-text-secondary">No dated photos yet.</p>
      ) : (
        <div className="flex max-h-96 flex-col gap-3 overflow-y-auto pr-1">
          {byYearMonth.map(([year, months]) => (
            <div key={year}>
              <div className="mb-1.5 text-xs font-bold text-text-secondary">{year}</div>
              <div className="grid grid-cols-6 gap-1.5">
                {monthNames.map((label, idx) => {
                  const cnt = months.get(idx + 1) ?? 0;
                  const yyyymm = year * 100 + (idx + 1);
                  return (
                    <button
                      key={label}
                      type="button"
                      disabled={cnt === 0}
                      onClick={() => {
                        onJumpMonth(yyyymm);
                        onClose();
                      }}
                      className={`flex flex-col items-center rounded-lg border px-2 py-1.5 text-xs transition ${
                        cnt > 0
                          ? "border-accent/40 bg-accent/15 font-medium text-on-background hover:bg-accent hover:text-white"
                          : "border-transparent bg-surface text-text-tertiary opacity-40"
                      }`}
                    >
                      <span>{label}</span>
                      {cnt > 0 && <span className="text-[10px] opacity-75">{cnt}</span>}
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      )}
    </dialog>
  );
}

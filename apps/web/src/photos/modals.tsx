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
  usePhotoSearchStats,
  usePhotoSearchSuggestions,
} from "@mavio/client-ts";
import { useNavigate } from "@tanstack/react-router";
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
    ["⌘K / Ctrl+K", "Open quick search & autocomplete"],
    ["D / M / Y", "Step timeline by day / month / year"],
    ["G", "Jump to exact date or calendar heatmap"],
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
  const [exactDate, setExactDate] = useState("");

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
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!exactDate) return;
          const [y, m] = exactDate.split("-").map(Number);
          if (y && m) {
            onJumpMonth(y * 100 + m);
            onClose();
          }
        }}
        className="mb-3 flex items-center gap-2"
      >
        <input
          type="date"
          value={exactDate}
          onChange={(e) => setExactDate(e.target.value)}
          className="flex-1 rounded-xl border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
        />
        <button
          type="submit"
          disabled={!exactDate}
          className="rounded-xl bg-accent px-3 py-1.5 text-xs font-semibold text-white disabled:opacity-40"
        >
          Go
        </button>
      </form>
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

// ============================================================================
// Map Settings Modal (G-04)
// ============================================================================

export interface PhotoMapSettings {
  darkMode: boolean;
  favoriteOnly: boolean;
  includeArchived: boolean;
  withPartners: boolean;
  withSharedAlbums: boolean;
  showTimelinePanel: boolean;
  takenAfter: string;
  takenBefore: string;
}

export const DEFAULT_MAP_SETTINGS: PhotoMapSettings = {
  darkMode: true,
  favoriteOnly: false,
  includeArchived: false,
  withPartners: true,
  withSharedAlbums: true,
  showTimelinePanel: true,
  takenAfter: "",
  takenBefore: "",
};

export function MapSettingsModal({
  open,
  value,
  onClose,
  onApply,
}: {
  open: boolean;
  value: PhotoMapSettings;
  onClose: () => void;
  onApply: (next: PhotoMapSettings) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);
  const [draft, setDraft] = useState<PhotoMapSettings>(value);

  useEffect(() => {
    if (open) setDraft(value);
  }, [open, value]);

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="map-settings-title"
      className="m-auto w-[min(440px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-3 flex items-center justify-between">
        <h1 id="map-settings-title" className="type-title3 font-semibold">
          Map Settings
        </h1>
        <button type="button" onClick={onClose} aria-label="Close" className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      <div className="flex flex-col gap-2.5 text-sm">
        {(
          [
            ["darkMode", "Dark map tiles"],
            ["favoriteOnly", "Only favorites"],
            ["includeArchived", "Include archived assets"],
            ["withPartners", "Include partner shared photos"],
            ["withSharedAlbums", "Include shared albums"],
            ["showTimelinePanel", "Show viewport timeline side panel"],
          ] as const
        ).map(([k, label]) => (
          <label key={k} className="flex cursor-pointer items-center justify-between rounded-xl bg-surface px-3 py-2">
            <span>{label}</span>
            <input
              type="checkbox"
              checked={draft[k]}
              onChange={(e) => setDraft((d) => ({ ...d, [k]: e.target.checked }))}
              className="accent-accent"
            />
          </label>
        ))}
        <div className="grid grid-cols-2 gap-2 pt-1">
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            From Date
            <input
              type="date"
              value={draft.takenAfter}
              onChange={(e) => setDraft((d) => ({ ...d, takenAfter: e.target.value }))}
              className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            To Date
            <input
              type="date"
              value={draft.takenBefore}
              onChange={(e) => setDraft((d) => ({ ...d, takenBefore: e.target.value }))}
              className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
            />
          </label>
        </div>
      </div>
      <div className="mt-4 flex justify-end gap-2">
        <button
          type="button"
          onClick={() => setDraft(DEFAULT_MAP_SETTINGS)}
          className="rounded-xl bg-fill px-3 py-1.5 text-xs font-medium"
        >
          Reset
        </button>
        <button
          type="button"
          onClick={() => {
            onApply(draft);
            onClose();
          }}
          className="rounded-xl bg-accent px-4 py-1.5 text-xs font-semibold text-white"
        >
          Apply
        </button>
      </div>
    </dialog>
  );
}

// ============================================================================
// Global ⌘K Quick Search Modal with History, Autocomplete & Live Stats (G-11)
// ============================================================================

const SEARCH_HISTORY_KEY = "mavio_photos_search_history_v1";

function loadSearchHistory(): string[] {
  try {
    const raw = localStorage.getItem(SEARCH_HISTORY_KEY);
    if (!raw) return [];
    const arr = JSON.parse(raw);
    return Array.isArray(arr) ? arr.filter((x): x is string => typeof x === "string").slice(0, 10) : [];
  } catch {
    return [];
  }
}

function saveSearchHistory(term: string) {
  const clean = term.trim();
  if (!clean) return;
  const next = [clean, ...loadSearchHistory().filter((x) => x.toLowerCase() !== clean.toLowerCase())].slice(0, 10);
  try {
    localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(next));
  } catch {
    // ignore storage quota errors
  }
}

export function QuickSearchModal({
  open,
  server,
  onClose,
}: {
  open: boolean;
  server: ServerEntry | undefined;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const [history, setHistory] = useState<string[]>([]);
  const citySug = usePhotoSearchSuggestions(server, "city", query, true, open && query.trim().length > 0).data ?? [];
  const modelSug = usePhotoSearchSuggestions(server, "model", query, true, open && query.trim().length > 0).data ?? [];
  const stats = usePhotoSearchStats(server, { query: query.trim(), withPartners: true }, open && query.trim().length >= 2).data;

  useEffect(() => {
    if (open) {
      setHistory(loadSearchHistory());
    }
  }, [open]);

  const go = (q: string) => {
    const clean = q.trim();
    if (!clean) return;
    saveSearchHistory(clean);
    onClose();
    void navigate({ to: "/photos/explore", search: { q: clean } as never });
  };

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="quick-search-title"
      className="m-auto w-[min(560px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-4 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          go(query);
        }}
        className="flex items-center gap-2 border-b border-border pb-3"
      >
        <Icon name="search" size={18} className="text-text-secondary" />
        <input
          id="quick-search-title"
          autoFocus
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search photos by scene, OCR text, person, city, camera..."
          className="flex-1 bg-transparent text-sm outline-none"
        />
        {stats && query.trim().length >= 2 && (
          <span className="rounded-full bg-accent/15 px-2.5 py-0.5 text-[11px] font-medium text-accent-text">
            {stats.total} hits ({stats.photoCount}P / {stats.videoCount}V)
          </span>
        )}
        <button type="button" onClick={onClose} className="rounded-lg p-1 hover:bg-fill">
          <Icon name="close" size={16} />
        </button>
      </form>

      <div className="mt-3 flex max-h-72 flex-col gap-3 overflow-y-auto text-xs">
        {(citySug.length > 0 || modelSug.length > 0) && (
          <div>
            <div className="mb-1.5 font-semibold text-text-secondary">Suggestions</div>
            <div className="flex flex-wrap gap-1.5">
              {citySug.slice(0, 6).map((c) => (
                <button
                  key={`c-${c}`}
                  type="button"
                  onClick={() => go(c)}
                  className="rounded-full bg-fill px-2.5 py-1 hover:bg-accent/20"
                >
                  📍 {c}
                </button>
              ))}
              {modelSug.slice(0, 6).map((m) => (
                <button
                  key={`m-${m}`}
                  type="button"
                  onClick={() => go(m)}
                  className="rounded-full bg-fill px-2.5 py-1 hover:bg-accent/20"
                >
                  📷 {m}
                </button>
              ))}
            </div>
          </div>
        )}

        {history.length > 0 && (
          <div>
            <div className="mb-1.5 flex items-center justify-between">
              <span className="font-semibold text-text-secondary">Recent Searches</span>
              <button
                type="button"
                onClick={() => {
                  try {
                    localStorage.removeItem(SEARCH_HISTORY_KEY);
                  } catch {
                    // ignore
                  }
                  setHistory([]);
                }}
                className="text-[11px] text-text-tertiary hover:text-danger"
              >
                Clear
              </button>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {history.map((h) => (
                <button
                  key={h}
                  type="button"
                  onClick={() => go(h)}
                  className="rounded-full border border-border bg-surface px-2.5 py-1 hover:border-accent"
                >
                  {h}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>
    </dialog>
  );
}

// ============================================================================
// Slideshow Settings Modal (G-15)
// ============================================================================

export interface SlideshowSettings {
  order: "forward" | "reverse" | "shuffle";
  intervalMs: number;
  showMetadata: boolean;
  loop: boolean;
}

export function SlideshowSettingsModal({
  open,
  value,
  onClose,
  onChange,
}: {
  open: boolean;
  value: SlideshowSettings;
  onClose: () => void;
  onChange: (next: SlideshowSettings) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useNativeDialog(ref, open);

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="slideshow-settings-title"
      className="m-auto w-[min(380px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-3 flex items-center justify-between">
        <h1 id="slideshow-settings-title" className="type-title3 font-semibold">
          Slideshow Settings
        </h1>
        <button type="button" onClick={onClose} className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      <div className="flex flex-col gap-3 text-sm">
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Playback Order
          <select
            value={value.order}
            onChange={(e) => onChange({ ...value, order: e.target.value as SlideshowSettings["order"] })}
            className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
          >
            <option value="forward">Chronological (Forward)</option>
            <option value="reverse">Reverse</option>
            <option value="shuffle">Shuffle</option>
          </select>
        </label>
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Slide Duration: {(value.intervalMs / 1000).toFixed(1)}s
          <input
            type="range"
            min={2000}
            max={15000}
            step={500}
            value={value.intervalMs}
            onChange={(e) => onChange({ ...value, intervalMs: Number(e.target.value) })}
            className="accent-accent"
          />
        </label>
        <label className="flex cursor-pointer items-center justify-between rounded-xl bg-surface px-3 py-2">
          <span>Show date, place & age overlay</span>
          <input
            type="checkbox"
            checked={value.showMetadata}
            onChange={(e) => onChange({ ...value, showMetadata: e.target.checked })}
            className="accent-accent"
          />
        </label>
        <label className="flex cursor-pointer items-center justify-between rounded-xl bg-surface px-3 py-2">
          <span>Loop continuously</span>
          <input
            type="checkbox"
            checked={value.loop}
            onChange={(e) => onChange({ ...value, loop: e.target.checked })}
            className="accent-accent"
          />
        </label>
      </div>
    </dialog>
  );
}

// ============================================================================
// Birthday Confetti Celebration Canvas Overlay (G-15)
// ============================================================================

export function BirthdayConfetti() {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    const colors = ["#f43f5e", "#f59e0b", "#10b981", "#3b82f6", "#a855f7", "#ec4899"];
    const resize = () => {
      canvas.width = window.innerWidth;
      canvas.height = window.innerHeight;
    };
    resize();
    window.addEventListener("resize", resize);

    const particles = Array.from({ length: 70 }, () => ({
      x: Math.random() * canvas.width,
      y: -20 - Math.random() * canvas.height * 0.5,
      vx: (Math.random() - 0.5) * 2.5,
      vy: 2 + Math.random() * 3.5,
      size: 5 + Math.random() * 6,
      rot: Math.random() * Math.PI * 2,
      vrot: (Math.random() - 0.5) * 0.2,
      color: colors[Math.floor(Math.random() * colors.length)]!,
    }));

    let rafId = 0;
    let frames = 0;
    const tick = () => {
      frames++;
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      const alpha = frames > 180 ? Math.max(0, 1 - (frames - 180) / 90) : 1;
      ctx.globalAlpha = alpha;
      for (const p of particles) {
        p.x += p.vx;
        p.y += p.vy;
        p.rot += p.vrot;
        ctx.save();
        ctx.translate(p.x, p.y);
        ctx.rotate(p.rot);
        ctx.fillStyle = p.color;
        ctx.fillRect(-p.size / 2, -p.size / 3, p.size, p.size * 0.65);
        ctx.restore();
      }
      if (frames < 270) {
        rafId = requestAnimationFrame(tick);
      }
    };
    rafId = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(rafId);
      window.removeEventListener("resize", resize);
    };
  }, []);

  return <canvas ref={canvasRef} className="pointer-events-none fixed inset-0 z-40" />;
}

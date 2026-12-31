// Shared Photos space state: resolves the active photo server, holds the
// unlocked Locked Folder token in memory (auto-expires), runs a concurrent
// IETF resumable upload queue with Screen WakeLock, global drag-and-drop
// (with recursive folder traversal) and Ctrl/Cmd+V clipboard paste upload.
import {
  type PhotoSystemConfig,
  type PhotoUserSettings,
  type ServerEntry,
  uploadPhotoFile,
  useLibraries,
  usePhotoActions,
  usePhotoSystemConfig,
  usePhotoUserSettings,
  useServers,
} from "@mavio/client-ts";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { PhotoLightbox } from "./lightbox.tsx";
import { QuickSearchModal, ShortcutsDialog } from "./modals.tsx";

export interface UploadTask {
  id: string;
  filename: string;
  loaded: number;
  total: number;
  status: "queued" | "uploading" | "done" | "duplicate" | "error";
  error?: string;
}

interface PhotoContextValue {
  server: ServerEntry | undefined;
  hasPhotoLibraries: boolean;
  userSettings: PhotoUserSettings | undefined;
  systemConfig: PhotoSystemConfig | undefined;
  lockedToken: string | undefined;
  setLockedToken: (token: string | undefined, expiresAt?: Date) => void;
  uploads: UploadTask[];
  enqueueFiles: (files: FileList | File[], libraryId?: string) => void;
  clearCompletedUploads: () => void;
  openShortcuts: () => void;
  openQuickSearch: () => void;
}

const PhotoContext = createContext<PhotoContextValue | null>(null);

async function traverseEntry(entry: FileSystemEntry): Promise<File[]> {
  if (entry.isFile) {
    return new Promise<File[]>((resolve) => {
      (entry as FileSystemFileEntry).file(
        (file) => resolve([file]),
        () => resolve([]),
      );
    });
  }
  if (entry.isDirectory) {
    const reader = (entry as FileSystemDirectoryEntry).createReader();
    const all: File[] = [];
    const readChunk = (): Promise<FileSystemEntry[]> =>
      new Promise((resolve) => reader.readEntries(resolve, () => resolve([])));
    let entries = await readChunk();
    while (entries.length > 0) {
      for (const child of entries) {
        all.push(...(await traverseEntry(child)));
      }
      entries = await readChunk();
    }
    return all;
  }
  return [];
}

async function extractDroppedFiles(dt: DataTransfer): Promise<File[]> {
  const items = Array.from(dt.items ?? []);
  const hasEntries = items.some((it) => typeof it.webkitGetAsEntry === "function" && it.webkitGetAsEntry());
  if (hasEntries) {
    const out: File[] = [];
    for (const it of items) {
      const entry = it.webkitGetAsEntry?.();
      if (entry) out.push(...(await traverseEntry(entry)));
    }
    return out;
  }
  return Array.from(dt.files ?? []);
}

export function PhotoProvider({ children }: { children: ReactNode }) {
  const servers = useServers();
  const libraries = useLibraries();
  const [lockedState, setLockedState] = useState<{ token: string; expiresAt: number } | null>(null);
  const [uploads, setUploads] = useState<UploadTask[]>([]);
  const [dragging, setDragging] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [quickSearchOpen, setQuickSearchOpen] = useState(false);
  const [deepLinkAssetId, setDeepLinkAssetId] = useState<string | null>(null);
  const dragCounterRef = useRef(0);

  // P1-07: Support ?asset=<itemId> cold-start deep links on ANY /photos/* sub-route
  // (Timeline handles its own ?asset= with full bucket context; all other photo routes
  // fall back to this top-level Lightbox).
  useEffect(() => {
    if (typeof window === "undefined") return;
    const p = window.location.pathname;
    if (!p.startsWith("/photos") || p === "/photos" || p === "/photos/") return;
    const id = new URLSearchParams(window.location.search).get("asset");
    if (id) setDeepLinkAssetId(id);
  }, []);

  const photoServerEntry = useMemo(() => {
    const withPhotoLib = libraries.find((s) =>
      s.libraries.some((l) => l.kind === LibraryKind.PHOTOS || l.kind === LibraryKind.HOME_VIDEOS),
    );
    return withPhotoLib?.server ?? servers.find((s) => !!s.token);
  }, [libraries, servers]);

  const hasPhotoLibraries = useMemo(
    () =>
      libraries.some((s) =>
        s.libraries.some((l) => l.kind === LibraryKind.PHOTOS || l.kind === LibraryKind.HOME_VIDEOS),
      ),
    [libraries],
  );

  const actions = usePhotoActions(photoServerEntry);
  const userSettings = usePhotoUserSettings(photoServerEntry, !!photoServerEntry).data;
  const systemConfig = usePhotoSystemConfig(photoServerEntry, !!photoServerEntry).data;

  const lockedToken = useMemo(() => {
    if (!lockedState) return undefined;
    if (Date.now() >= lockedState.expiresAt) return undefined;
    return lockedState.token;
  }, [lockedState]);

  const setLockedToken = useCallback((token: string | undefined, expiresAt?: Date) => {
    if (!token) {
      setLockedState(null);
      return;
    }
    setLockedState({
      token,
      expiresAt: expiresAt ? expiresAt.getTime() : Date.now() + 14 * 60 * 1000,
    });
  }, []);

  const enqueueFiles = useCallback(
    (fileInput: FileList | File[], libraryId?: string) => {
      if (!photoServerEntry) return;
      const list = Array.from(fileInput).filter((f) => f.size > 0 && !f.name.startsWith("."));
      if (list.length === 0) return;

      const batch: { task: UploadTask; file: File }[] = list.map((file) => ({
        task: {
          id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
          filename: file.name,
          loaded: 0,
          total: file.size,
          status: "queued",
        },
        file,
      }));
      setUploads((prev) => [...batch.map((b) => b.task), ...prev].slice(0, 120));

      void (async () => {
        let wakeLock: { release: () => Promise<void> } | null = null;
        try {
          if ("wakeLock" in navigator) {
            wakeLock = await (navigator as unknown as { wakeLock: { request: (t: string) => Promise<{ release: () => Promise<void> }> } }).wakeLock.request("screen");
          }
        } catch {
          // WakeLock is optional progressive enhancement.
        }
        try {
          const concurrency = 3;
          let cursor = 0;
          const worker = async () => {
            while (cursor < batch.length) {
              const { task, file } = batch[cursor++]!;
              setUploads((prev) =>
                prev.map((u) => (u.id === task.id ? { ...u, status: "uploading" } : u)),
              );
              try {
                const res = await uploadPhotoFile(photoServerEntry, file, {
                  libraryId,
                  onProgress: (loaded, total) => {
                    setUploads((prev) =>
                      prev.map((u) => (u.id === task.id ? { ...u, loaded, total } : u)),
                    );
                  },
                });
                setUploads((prev) =>
                  prev.map((u) =>
                    u.id === task.id
                      ? {
                          ...u,
                          loaded: u.total,
                          status: res.status === "duplicate" ? "duplicate" : "done",
                        }
                      : u,
                  ),
                );
              } catch (err) {
                setUploads((prev) =>
                  prev.map((u) =>
                    u.id === task.id
                      ? { ...u, status: "error", error: err instanceof Error ? err.message : String(err) }
                      : u,
                  ),
                );
              }
            }
          };
          await Promise.all(Array.from({ length: Math.min(concurrency, batch.length) }, () => worker()));
        } finally {
          await wakeLock?.release().catch(() => {});
          actions.invalidateAll();
        }
      })();
    },
    [actions, photoServerEntry],
  );

  // Global drag-and-drop overlay, Ctrl/Cmd+V paste upload, and `?` shortcuts cheat sheet
  // whenever the user is inside the /photos space.
  useEffect(() => {
    const inPhotos = () => window.location.pathname.startsWith("/photos");
    const onDragEnter = (e: DragEvent) => {
      if (!inPhotos() || !e.dataTransfer?.types?.includes("Files")) return;
      e.preventDefault();
      dragCounterRef.current++;
      setDragging(true);
    };
    const onDragOver = (e: DragEvent) => {
      if (!inPhotos() || !e.dataTransfer?.types?.includes("Files")) return;
      e.preventDefault();
    };
    const onDragLeave = () => {
      if (dragCounterRef.current > 0) dragCounterRef.current--;
      if (dragCounterRef.current === 0) setDragging(false);
    };
    const onDrop = (e: DragEvent) => {
      if (!inPhotos() || !e.dataTransfer) return;
      e.preventDefault();
      dragCounterRef.current = 0;
      setDragging(false);
      void extractDroppedFiles(e.dataTransfer).then((files) => {
        if (files.length > 0) enqueueFiles(files);
      });
    };
    const onPaste = (e: ClipboardEvent) => {
      if (!inPhotos()) return;
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA") return;
      const files = Array.from(e.clipboardData?.files ?? []);
      if (files.length > 0) {
        e.preventDefault();
        enqueueFiles(files);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (!inPhotos()) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setQuickSearchOpen((v) => !v);
        return;
      }
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (e.key === "?") {
        e.preventDefault();
        setShortcutsOpen((v) => !v);
      }
    };
    window.addEventListener("dragenter", onDragEnter);
    window.addEventListener("dragover", onDragOver);
    window.addEventListener("dragleave", onDragLeave);
    window.addEventListener("drop", onDrop);
    window.addEventListener("paste", onPaste);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("dragenter", onDragEnter);
      window.removeEventListener("dragover", onDragOver);
      window.removeEventListener("dragleave", onDragLeave);
      window.removeEventListener("drop", onDrop);
      window.removeEventListener("paste", onPaste);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [enqueueFiles]);

  const clearCompletedUploads = useCallback(() => {
    setUploads((prev) => prev.filter((u) => u.status === "queued" || u.status === "uploading"));
  }, []);

  const openShortcuts = useCallback(() => setShortcutsOpen(true), []);
  const openQuickSearch = useCallback(() => setQuickSearchOpen(true), []);

  const value = useMemo(
    () => ({
      server: photoServerEntry,
      hasPhotoLibraries,
      userSettings,
      systemConfig,
      lockedToken,
      setLockedToken,
      uploads,
      enqueueFiles,
      clearCompletedUploads,
      openShortcuts,
      openQuickSearch,
    }),
    [clearCompletedUploads, enqueueFiles, hasPhotoLibraries, lockedToken, openQuickSearch, openShortcuts, photoServerEntry, setLockedToken, systemConfig, uploads, userSettings],
  );

  return (
    <PhotoContext.Provider value={value}>
      {children}
      {dragging && (
        <div className="pointer-events-none fixed inset-0 z-50 flex items-center justify-center bg-accent/15 backdrop-blur-sm">
          <div className="flex flex-col items-center gap-3 rounded-3xl border-2 border-dashed border-accent bg-surface-raised/95 px-10 py-8 shadow-level3">
            <Icon name="upload" size={40} className="text-accent-text" />
            <div className="type-title3 font-semibold">Drop photos, videos, or folders to upload</div>
            <div className="text-xs text-text-secondary">Automatic SHA-256 deduplication & resumable chunks</div>
          </div>
        </div>
      )}
      <UploadProgressTray uploads={uploads} onClear={clearCompletedUploads} />
      <ShortcutsDialog open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} />
      <QuickSearchModal open={quickSearchOpen} server={photoServerEntry} onClose={() => setQuickSearchOpen(false)} />
      {deepLinkAssetId && photoServerEntry && (
        <PhotoLightbox
          server={photoServerEntry}
          itemIds={[deepLinkAssetId]}
          initialIndex={0}
          onClose={() => setDeepLinkAssetId(null)}
        />
      )}
    </PhotoContext.Provider>
  );
}

export function usePhotoSpace(): PhotoContextValue {
  const ctx = useContext(PhotoContext);
  if (!ctx) throw new Error("usePhotoSpace must be used inside PhotoProvider");
  return ctx;
}

function UploadProgressTray({ uploads, onClear }: { uploads: UploadTask[]; onClear: () => void }) {
  const [minimized, setMinimized] = useState(false);
  if (uploads.length === 0) return null;
  const active = uploads.filter((u) => u.status === "queued" || u.status === "uploading").length;
  const done = uploads.filter((u) => u.status === "done" || u.status === "duplicate").length;
  return (
    <aside
      aria-label={t("photos.upload")}
      className="fixed right-4 bottom-4 z-40 w-80 max-w-[calc(100vw-2rem)] rounded-2xl border border-border bg-surface-raised/95 p-3 shadow-level3 backdrop-blur-xl"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 type-callout font-semibold">
          <Icon name="upload" size={16} className="text-accent-text" />
          <span>
            {active > 0
              ? t("photos.uploading", { done, total: uploads.length })
              : `${done}/${uploads.length} uploaded`}
          </span>
        </div>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => setMinimized((v) => !v)}
            aria-label={minimized ? "Expand upload queue" : "Minimize upload queue"}
            className="rounded-lg px-1.5 py-0.5 text-xs text-text-secondary hover:bg-fill"
          >
            {minimized ? "▲" : "▼"}
          </button>
          {active === 0 && (
            <button
              type="button"
              onClick={onClear}
              aria-label="Close"
              className="rounded-lg p-1 text-text-secondary hover:bg-fill"
            >
              <Icon name="close" size={14} />
            </button>
          )}
        </div>
      </div>
      {!minimized && (
        <div className="mt-2 flex max-h-48 flex-col gap-1.5 overflow-y-auto">
          {uploads.slice(0, 12).map((u) => {
            const pct = u.total > 0 ? Math.min(100, Math.round((u.loaded / u.total) * 100)) : 100;
            return (
              <div key={u.id} className="flex flex-col gap-0.5 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-on-background">{u.filename}</span>
                  <span className="shrink-0 text-text-secondary">
                    {u.status === "error"
                      ? "Error"
                      : u.status === "duplicate"
                        ? "Dedup"
                        : u.status === "done"
                          ? "Done"
                          : `${pct}%`}
                  </span>
                </div>
                <div className="h-1 overflow-hidden rounded-full bg-fill">
                  <div
                    className={`h-full transition-[width] ${u.status === "error" ? "bg-danger" : "bg-accent"}`}
                    style={{ width: `${pct}%` }}
                  />
                </div>
              </div>
            );
          })}
        </div>
      )}
    </aside>
  );
}

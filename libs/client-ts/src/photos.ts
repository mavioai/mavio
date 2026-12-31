// Photos & Home Videos client SDK (docs/photos.md): typed Connect v2 clients,
// TanStack Query hooks for all 10 photo services, pure-TS ThumbHash decoder,
// justified-row layout calculator, WebCrypto SHA-256 + IETF resumable uploader,
// streaming ZIP download and anonymous public share link verification.
import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import {
  type AlbumContribution,
  type AssetEdit,
  type CalendarHeatmapDay,
  PhotoAdminService,
  type PhotoAlbum,
  PhotoAlbumRole,
  PhotoAlbumService,
  PhotoAlbumSort,
  PhotoActivityKind,
  type PhotoAsset,
  type PhotoAssetFile,
  PhotoAssetService,
  type PhotoClusterGroup,
  PhotoEditAction,
  type PhotoFailedJob,
  type PhotoIntegrityReport,
  type PhotoJobQueueStat,
  type PhotoLibraryPathValidation,
  PhotoMediaType,
  type PhotoMemory,
  PhotoMemoryKind,
  PhotoMirrorAxis,
  PhotoPersonService,
  type PhotoPlace,
  type PhotoQueueStatus,
  PhotoSearchService,
  PhotoShareService,
  PhotoSyncService,
  type PhotoSystemConfig,
  type PhotoTag,
  PhotoTagService,
  type PhotoUserSettings,
  PhotoVisibility,
  type PhotoWorkflow,
  type PhotoWorkflowLog,
  type PhotoWorkflowTemplate,
  PhotoWorkflowService,
  SharedLinkKind,
  TimelineService,
} from "@mavio/proto/mavio/photos/v1/photos_pb";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { serverKey, useServersStore } from "./hooks.ts";
import type { ServerEntry } from "./servers.ts";

export {
  PhotoActivityKind,
  PhotoAlbumRole,
  PhotoAlbumSort,
  PhotoEditAction,
  PhotoMediaType,
  type PhotoMemory,
  PhotoMemoryKind,
  PhotoMirrorAxis,
  PhotoVisibility,
  SharedLinkKind,
};
export type {
  AlbumContribution,
  AssetEdit,
  CalendarHeatmapDay,
  PhotoAlbum,
  PhotoAsset,
  PhotoAssetFile,
  PhotoClusterGroup,
  PhotoFailedJob,
  PhotoIntegrityReport,
  PhotoJobQueueStat,
  PhotoLibraryPathValidation,
  PhotoPlace,
  PhotoQueueStatus,
  PhotoSystemConfig,
  PhotoTag,
  PhotoUserSettings,
  PhotoWorkflow,
  PhotoWorkflowLog,
  PhotoWorkflowTemplate,
};

// Bitmask constants matching libs/core/photos.go PhotoTimelineFlags.
export const PHOTO_FLAG_VIDEO = 1 << 0;
export const PHOTO_FLAG_FAVORITE = 1 << 1;
export const PHOTO_FLAG_LIVE_PHOTO = 1 << 2;
export const PHOTO_FLAG_MOTION_PHOTO = 1 << 3;
export const PHOTO_FLAG_HDR = 1 << 4;
export const PHOTO_FLAG_360 = 1 << 5;
export const PHOTO_FLAG_EDITED = 1 << 6;
export const PHOTO_FLAG_STACKED = 1 << 7;
export const PHOTO_FLAG_TRASHED = 1 << 8;

/** Resolves a server-relative photo media URL against server.url. */
export function photoMediaUrl(server: ServerEntry | undefined, path: string | undefined): string {
  if (!path) return "";
  if (path.startsWith("http://") || path.startsWith("https://") || path.startsWith("data:")) {
    return path;
  }
  const base = (server?.url ?? "").replace(/\/+$/, "");
  return `${base}${path.startsWith("/") ? "" : "/"}${path}`;
}

/** Formats milliseconds into m:ss or h:mm:ss for home video badges. */
export function formatPhotoDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "0:00";
  const sec = Math.round(ms / 1000);
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  const ss = s < 10 ? `0${s}` : String(s);
  if (h > 0) {
    return `${h}:${m < 10 ? `0${m}` : m}:${ss}`;
  }
  return `${m}:${ss}`;
}

/** Formats a YYYYMM integer bucket into a localized month heading. */
export function formatPhotoMonth(month: number, locale?: string): string {
  const y = Math.floor(month / 100);
  const m = (month % 100) - 1;
  if (y < 1900 || m < 0 || m > 11) return String(month);
  try {
    return new Intl.DateTimeFormat(locale || undefined, { year: "numeric", month: "long" }).format(
      new Date(Date.UTC(y, m, 1)),
    );
  } catch {
    return `${y}-${String(m + 1).padStart(2, "0")}`;
  }
}

/** Formats bytes into human-readable MB / GB strings for storage stats. */
export function formatPhotoBytes(bytes: bigint | number): string {
  const n = typeof bytes === "bigint" ? Number(bytes) : bytes;
  if (!Number.isFinite(n) || n <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let idx = 0;
  let val = n;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`;
}

// ============================================================================
// Pure-TS ThumbHash Decoder (Evan Wallace's compact 25-byte ThumbHash spec)
// ============================================================================

/** Decodes a compact ThumbHash byte array into RGBA pixels + dimensions. */
export function thumbHashToRGBA(hash: Uint8Array): { w: number; h: number; rgba: Uint8Array } | null {
  if (!hash || hash.length < 5) return null;
  const header24 = hash[0]! | (hash[1]! << 8) | (hash[2]! << 16);
  const header16 = hash[3]! | (hash[4]! << 8);
  const lDc = (header24 & 63) / 63;
  const pDc = ((header24 >> 6) & 63) / 31.5 - 1;
  const qDc = ((header24 >> 12) & 63) / 31.5 - 1;
  const lScale = ((header24 >> 18) & 31) / 31;
  const hasAlpha = (header24 >> 23) !== 0;
  const pScale = ((header16 >> 3) & 63) / 63;
  const qScale = ((header16 >> 9) & 63) / 63;
  const isLandscape = (header16 >> 15) !== 0;
  const lx = Math.max(3, isLandscape ? (hasAlpha ? 5 : 7) : header16 & 7);
  const ly = Math.max(3, isLandscape ? header16 & 7 : hasAlpha ? 5 : 7);
  const aDc = hasAlpha ? ((hash[5] ?? 0) & 15) / 15 : 1;
  const aScale = ((hash[5] ?? 0) >> 4) / 15;

  let acStart = hasAlpha ? 6 : 5;
  let acIndex = 0;
  const decodeChannel = (nx: number, ny: number, scale: number): number[] => {
    const ac: number[] = [];
    for (let cy = 0; cy < ny; cy++) {
      for (let cx = cy ? 0 : 1; cx * ny < nx * (ny - cy); cx++) {
        const byte = hash[acStart + (acIndex >> 1)] ?? 0;
        const nibble = (byte >> ((acIndex & 1) << 2)) & 15;
        ac.push((nibble / 7.5 - 1) * scale);
        acIndex++;
      }
    }
    return ac;
  };
  const lAc = decodeChannel(lx, ly, lScale);
  const pAc = decodeChannel(3, 3, pScale * 1.25);
  const qAc = decodeChannel(3, 3, qScale * 1.25);
  const aAc = hasAlpha ? decodeChannel(5, 5, aScale) : [];

  const ratio = lx / ly;
  const w = Math.max(1, Math.round(ratio > 1 ? 32 : 32 * ratio));
  const h = Math.max(1, Math.round(ratio > 1 ? 32 / ratio : 32));
  const rgba = new Uint8Array(w * h * 4);
  const fx: number[] = [];
  const fy: number[] = [];

  for (let y = 0, i = 0; y < h; y++) {
    for (let x = 0; x < w; x++, i += 4) {
      let l = lDc;
      let p = pDc;
      let q = qDc;
      let a = aDc;
      for (let cx = 0, n = Math.max(lx, hasAlpha ? 5 : 3); cx < n; cx++) {
        fx[cx] = Math.cos((Math.PI / w) * (x + 0.5) * cx);
      }
      for (let cy = 0, n = Math.max(ly, hasAlpha ? 5 : 3); cy < n; cy++) {
        fy[cy] = Math.cos((Math.PI / h) * (y + 0.5) * cy);
      }
      for (let cy = 0, j = 0; cy < ly; cy++) {
        const fy2 = fy[cy]! * 2;
        for (let cx = cy ? 0 : 1; cx * ly < lx * (ly - cy); cx++, j++) {
          l += (lAc[j] ?? 0) * fx[cx]! * fy2;
        }
      }
      for (let cy = 0, j = 0; cy < 3; cy++) {
        const fy2 = fy[cy]! * 2;
        for (let cx = cy ? 0 : 1; cx < 3 - cy; cx++, j++) {
          const f = fx[cx]! * fy2;
          p += (pAc[j] ?? 0) * f;
          q += (qAc[j] ?? 0) * f;
        }
      }
      if (hasAlpha) {
        for (let cy = 0, j = 0; cy < 5; cy++) {
          const fy2 = fy[cy]! * 2;
          for (let cx = cy ? 0 : 1; cx < 5 - cy; cx++, j++) {
            a += (aAc[j] ?? 0) * fx[cx]! * fy2;
          }
        }
      }
      const b = l - (2 / 3) * p;
      const r = (3 * l - b + q) / 2;
      const g = r - q;
      rgba[i] = Math.max(0, Math.min(255, Math.round(r * 255)));
      rgba[i + 1] = Math.max(0, Math.min(255, Math.round(g * 255)));
      rgba[i + 2] = Math.max(0, Math.min(255, Math.round(b * 255)));
      rgba[i + 3] = Math.max(0, Math.min(255, Math.round(a * 255)));
    }
  }
  return { w, h, rgba };
}

const thumbHashCache = new Map<string, string>();

/** Renders a ThumbHash to a tiny cached canvas data URL for instant placeholders. */
export function thumbHashToDataURL(hash: Uint8Array | undefined): string | undefined {
  if (!hash || hash.length < 5 || typeof document === "undefined") return undefined;
  let key = "";
  for (let i = 0; i < hash.length; i++) key += hash[i]!.toString(16).padStart(2, "0");
  const hit = thumbHashCache.get(key);
  if (hit) return hit;
  const decoded = thumbHashToRGBA(hash);
  if (!decoded) return undefined;
  const canvas = document.createElement("canvas");
  canvas.width = decoded.w;
  canvas.height = decoded.h;
  const ctx = canvas.getContext("2d");
  if (!ctx) return undefined;
  const imgData = ctx.createImageData(decoded.w, decoded.h);
  imgData.data.set(decoded.rgba);
  ctx.putImageData(imgData, 0, 0);
  const url = canvas.toDataURL("image/png");
  if (thumbHashCache.size > 2000) thumbHashCache.clear();
  thumbHashCache.set(key, url);
  return url;
}

// ============================================================================
// Justified-Row Layout Calculator (Google Photos / Immich-grade masonry)
// ============================================================================

export interface JustifiedTileInput {
  id: string;
  aspectRatio: number;
}

export interface JustifiedTileLayout {
  id: string;
  index: number;
  width: number;
  height: number;
}

export interface JustifiedRow {
  height: number;
  tiles: JustifiedTileLayout[];
}

/**
 * Packs photos into crisp justified rows matching targetRowHeight while keeping
 * original aspect ratios intact (clamped between 0.5 and 2.5 for panoramas).
 */
export function computeJustifiedRows(
  items: readonly JustifiedTileInput[],
  containerWidth: number,
  targetRowHeight = 210,
  gap = 4,
): JustifiedRow[] {
  if (containerWidth <= 0 || items.length === 0) return [];
  const rows: JustifiedRow[] = [];
  let rowItems: { id: string; index: number; ratio: number }[] = [];
  let ratioSum = 0;

  for (let i = 0; i < items.length; i++) {
    const item = items[i]!;
    const ratio = Math.max(0.5, Math.min(2.5, Number.isFinite(item.aspectRatio) && item.aspectRatio > 0 ? item.aspectRatio : 1));
    rowItems.push({ id: item.id, index: i, ratio });
    ratioSum += ratio;

    const gaps = (rowItems.length - 1) * gap;
    const naturalWidth = ratioSum * targetRowHeight + gaps;
    if (naturalWidth >= containerWidth) {
      const h = Math.max(100, Math.round((containerWidth - gaps) / ratioSum));
      rows.push({
        height: h,
        tiles: rowItems.map((t) => ({
          id: t.id,
          index: t.index,
          width: Math.max(40, Math.round(t.ratio * h)),
          height: h,
        })),
      });
      rowItems = [];
      ratioSum = 0;
    }
  }
  if (rowItems.length > 0) {
    const h = Math.round(targetRowHeight);
    rows.push({
      height: h,
      tiles: rowItems.map((t) => ({
        id: t.id,
        index: t.index,
        width: Math.max(40, Math.round(t.ratio * h)),
        height: h,
      })),
    });
  }
  return rows;
}

// ============================================================================
// WebCrypto SHA-256 + IETF Resumable Chunked Upload + ZIP Download
// ============================================================================

/** Computes lowercase hex SHA-256 of a browser File/Blob via SubtleCrypto. */
export async function sha256BlobHex(blob: Blob): Promise<string> {
  const buf = await blob.arrayBuffer();
  const digest = await crypto.subtle.digest("SHA-256", buf);
  const bytes = new Uint8Array(digest);
  let hex = "";
  for (let i = 0; i < bytes.length; i++) {
    hex += bytes[i]!.toString(16).padStart(2, "0");
  }
  return hex;
}

export interface PhotoUploadOptions {
  libraryId?: string;
  chunkSizeBytes?: number;
  signal?: AbortSignal;
  onProgress?: (loaded: number, total: number) => void;
}

export interface PhotoUploadResult {
  itemId: string;
  status: "created" | "duplicate";
}

/**
 * Uploads a File to Mavio Photos using SHA-256 pre-dedup and IETF Resumable
 * Uploads (POST /photos/upload -> PATCH /photos/upload/{upload_id}).
 */
export async function uploadPhotoFile(
  server: ServerEntry,
  file: File,
  opts: PhotoUploadOptions = {},
): Promise<PhotoUploadResult> {
  const base = server.url.replace(/\/+$/, "");
  const headersBase: Record<string, string> = {};
  if (server.token) headersBase["Authorization"] = `Bearer ${server.token}`;

  const sha256Hex = await sha256BlobHex(file);
  const chunkSize = opts.chunkSizeBytes ?? 8 * 1024 * 1024;
  const total = file.size;
  const takenAt = file.lastModified ? new Date(file.lastModified).toISOString() : new Date().toISOString();
  const offsetMinutes = -new Date().getTimezoneOffset();

  // Small files (< chunkSize) complete in a single atomic POST.
  if (total <= chunkSize) {
    const res = await fetch(`${base}/photos/upload`, {
      method: "POST",
      headers: {
        ...headersBase,
        "X-Mavio-Filename": file.name,
        "X-Mavio-Sha256": sha256Hex,
        "X-Mavio-Taken-At": takenAt,
        "X-Mavio-Local-Offset": String(offsetMinutes),
        ...(opts.libraryId ? { "X-Mavio-Library-Id": opts.libraryId } : {}),
        "Upload-Length": String(total),
        "Upload-Complete": "?1",
      },
      body: file,
      signal: opts.signal,
    });
    if (!res.ok) {
      throw new Error(`Upload failed (${res.status}): ${await res.text()}`);
    }
    opts.onProgress?.(total, total);
    return (await res.json()) as PhotoUploadResult;
  }

  // Multi-chunk IETF resumable upload.
  let offset = 0;
  const firstEnd = Math.min(chunkSize, total);
  const initRes = await fetch(`${base}/photos/upload`, {
    method: "POST",
    headers: {
      ...headersBase,
      "X-Mavio-Filename": file.name,
      "X-Mavio-Sha256": sha256Hex,
      "X-Mavio-Taken-At": takenAt,
      "X-Mavio-Local-Offset": String(offsetMinutes),
      ...(opts.libraryId ? { "X-Mavio-Library-Id": opts.libraryId } : {}),
      "Upload-Length": String(total),
      "Upload-Complete": "?0",
    },
    body: file.slice(0, firstEnd),
    signal: opts.signal,
  });
  if (!initRes.ok) {
    throw new Error(`Upload init failed (${initRes.status}): ${await initRes.text()}`);
  }
  if (initRes.status === 200) {
    opts.onProgress?.(total, total);
    return (await initRes.json()) as PhotoUploadResult;
  }
  const loc = initRes.headers.get("Location");
  if (!loc) throw new Error("Server did not return resumable upload Location");
  offset = firstEnd;
  opts.onProgress?.(offset, total);

  while (offset < total) {
    const end = Math.min(offset + chunkSize, total);
    const complete = end >= total;
    const patchRes = await fetch(`${base}${loc}`, {
      method: "PATCH",
      headers: {
        ...headersBase,
        "Upload-Offset": String(offset),
        "Upload-Complete": complete ? "?1" : "?0",
      },
      body: file.slice(offset, end),
      signal: opts.signal,
    });
    if (!patchRes.ok) {
      throw new Error(`Upload chunk failed (${patchRes.status}): ${await patchRes.text()}`);
    }
    offset = end;
    opts.onProgress?.(offset, total);
    if (complete) {
      return (await patchRes.json()) as PhotoUploadResult;
    }
  }
  throw new Error("Upload ended unexpectedly");
}

/** Downloads selected photos or a full album as a streaming ZIP archive (splitting into multi-part archives when archiveSplitMb is set). */
export async function downloadPhotosZip(
  server: ServerEntry,
  req: {
    itemIds?: string[];
    albumId?: string;
    filename?: string;
    edited?: boolean;
    includeMotion?: boolean;
    archiveSplitMb?: number;
  },
): Promise<void> {
  const base = server.url.replace(/\/+$/, "");
  const fetchPart = async (body: { itemIds?: string[]; albumId?: string }, outName: string) => {
    const res = await fetch(`${base}/photos/download/archive`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...(server.token ? { Authorization: `Bearer ${server.token}` } : {}),
      },
      body: JSON.stringify({
        itemIds: body.itemIds ?? [],
        albumId: body.albumId ?? "",
        edited: req.edited ?? false,
        includeMotion: req.includeMotion ?? false,
      }),
    });
    if (!res.ok) throw new Error(`ZIP download failed (${res.status})`);
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = outName;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  const baseName = req.filename ?? "mavio-photos.zip";
  if (req.archiveSplitMb && req.archiveSplitMb > 0) {
    try {
      const transport = createConnectTransport({
        baseUrl: base,
        interceptors: server.token
          ? [
              (next) => (r) => {
                r.header.set("Authorization", `Bearer ${server.token}`);
                return next(r);
              },
            ]
          : [],
      });
      const info = await createClient(PhotoAssetService, transport).getDownloadInfo({
        itemIds: req.itemIds ?? [],
        albumId: req.albumId ?? "",
        archiveSizeMb: req.archiveSplitMb,
      });
      if (info.archives.length > 1) {
        const stem = baseName.replace(/\.zip$/i, "");
        for (let i = 0; i < info.archives.length; i++) {
          const part = info.archives[i]!;
          await fetchPart({ itemIds: part.itemIds }, `${stem}-part-${i + 1}-of-${info.archives.length}.zip`);
        }
        return;
      }
    } catch {
      // Fallback to single streaming archive if download-info is unavailable.
    }
  }
  await fetchPart({ itemIds: req.itemIds, albumId: req.albumId }, baseName);
}

/** Verifies an external public share link anonymously (no auth required). */
export async function verifyPublicSharedLink(
  baseUrl: string,
  req: { slug?: string; token?: string; password?: string },
) {
  const transport = createConnectTransport({ baseUrl: baseUrl.replace(/\/+$/, "") });
  const client = createClient(PhotoShareService, transport);
  return client.verifySharedLink(req);
}

// ============================================================================
// TanStack Query Hooks for All 10 Photos Connect Services
// ============================================================================

export interface TimelineFilter {
  libraryIds?: string[];
  albumId?: string;
  personId?: string;
  partnerUserId?: string;
  mediaType?: PhotoMediaType;
  visibility?: PhotoVisibility;
  favoriteOnly?: boolean;
  trashed?: boolean;
  withPartners?: boolean;
  withStacks?: boolean;
  orderAsc?: boolean;
  lockedToken?: string;
}

export function usePhotoTimeBuckets(server: ServerEntry | undefined, filter: TimelineFilter = {}, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "buckets", filter) : ["photos", "buckets", "none"],
    queryFn: async () => (await servers.client(TimelineService, server!).getTimeBuckets(filter)).buckets,
    enabled: !!server?.token && enabled,
    staleTime: 15_000,
  });
}

export function usePhotoTimeBucket(
  server: ServerEntry | undefined,
  month: number,
  filter: TimelineFilter = {},
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "bucket", month, filter) : ["photos", "bucket", "none"],
    queryFn: async () => servers.client(TimelineService, server!).getTimeBucket({ month, ...filter }),
    enabled: !!server?.token && month > 0 && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoMapClusters(
  server: ServerEntry | undefined,
  bounds: {
    west: number;
    south: number;
    east: number;
    north: number;
    zoom: number;
    withPartners?: boolean;
    favoriteOnly?: boolean;
    includeArchived?: boolean;
    withSharedAlbums?: boolean;
    takenAfter?: Date;
    takenBefore?: Date;
  },
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "map", bounds) : ["photos", "map", "none"],
    queryFn: async () =>
      (
        await servers.client(TimelineService, server!).getMapClusters({
          ...bounds,
          takenAfter: bounds.takenAfter ? timestampFromDate(bounds.takenAfter) : undefined,
          takenBefore: bounds.takenBefore ? timestampFromDate(bounds.takenBefore) : undefined,
        })
      ).clusters,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoMemories(server: ServerEntry | undefined, includeAll = false, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "memories", includeAll) : ["photos", "memories", "none"],
    queryFn: async () => (await servers.client(TimelineService, server!).listMemories({ includeAll })).memories,
    enabled: !!server?.token && enabled,
    staleTime: 60_000,
  });
}

export function usePhotoAssetDetail(
  server: ServerEntry | undefined,
  itemId: string | undefined,
  lockedToken?: string,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "asset", itemId, lockedToken ?? "") : ["photos", "asset", "none"],
    queryFn: async () => servers.client(PhotoAssetService, server!).getAssetDetail({ itemId: itemId!, lockedToken }),
    enabled: !!server?.token && !!itemId,
    staleTime: 15_000,
  });
}

export function usePhotoAlbums(server: ServerEntry | undefined, sharedOnly = false, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "albums", sharedOnly) : ["photos", "albums", "none"],
    queryFn: async () => (await servers.client(PhotoAlbumService, server!).listAlbums({ sharedOnly })).albums,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoAlbumDetail(server: ServerEntry | undefined, albumId: string | undefined) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "album", albumId) : ["photos", "album", "none"],
    queryFn: async () => servers.client(PhotoAlbumService, server!).getAlbum({ albumId: albumId! }),
    enabled: !!server?.token && !!albumId,
    staleTime: 15_000,
  });
}

export function usePhotoAlbumActivities(
  server: ServerEntry | undefined,
  albumId: string | undefined,
  itemId?: string,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "photos", "album-activities", albumId, itemId ?? "")
      : ["photos", "album-activities", "none"],
    queryFn: async () =>
      (await servers.client(PhotoAlbumService, server!).listAlbumActivities({ albumId: albumId!, itemId })).activities,
    enabled: !!server?.token && !!albumId,
    staleTime: 10_000,
  });
}

export function usePhotoPeople(server: ServerEntry | undefined, includeHidden = false, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "people", includeHidden) : ["photos", "people", "none"],
    queryFn: async () => (await servers.client(PhotoPersonService, server!).listPeople({ includeHidden })).people,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoPartners(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "partners") : ["photos", "partners", "none"],
    queryFn: async () => (await servers.client(PhotoShareService, server!).listPartners({})).partners,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoSharedLinks(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "shared-links") : ["photos", "shared-links", "none"],
    queryFn: async () => (await servers.client(PhotoShareService, server!).listSharedLinks({})).links,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoDuplicates(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "duplicates") : ["photos", "duplicates", "none"],
    queryFn: async () => (await servers.client(PhotoAssetService, server!).listDuplicates({ rescan: false })).groups,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoStorageStats(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "stats") : ["photos", "stats", "none"],
    queryFn: async () => servers.client(PhotoAssetService, server!).getStorageStats({}),
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export interface PhotoSearchParams {
  query?: string;
  libraryIds?: string[];
  mediaType?: PhotoMediaType;
  personIds?: string[];
  albumId?: string;
  make?: string;
  model?: string;
  lensModel?: string;
  country?: string;
  state?: string;
  city?: string;
  geohashPrefix?: string;
  partnerUserId?: string;
  hasBbox?: boolean;
  west?: number;
  south?: number;
  east?: number;
  north?: number;
  includeArchived?: boolean;
  withSharedAlbums?: boolean;
  takenAfter?: Date;
  takenBefore?: Date;
  tag?: string;
  favoriteOnly?: boolean;
  hasLocationOnly?: boolean;
  livePhotoOnly?: boolean;
  motionPhotoOnly?: boolean;
  hdrOnly?: boolean;
  panoramaOnly?: boolean;
  minRating?: number;
  withPartners?: boolean;
  orderAsc?: boolean;
  orderBy?: string;
  tagId?: string;
  notInAlbum?: boolean;
  withoutLocation?: boolean;
  minFileSize?: bigint;
  offlineOnly?: boolean;
  limit?: number;
  offset?: number;
}

export function usePhotoSearch(server: ServerEntry | undefined, params: PhotoSearchParams, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "search", params) : ["photos", "search", "none"],
    queryFn: async () =>
      servers.client(PhotoSearchService, server!).searchPhotos({
        ...params,
        takenAfter: params.takenAfter ? timestampFromDate(params.takenAfter) : undefined,
        takenBefore: params.takenBefore ? timestampFromDate(params.takenBefore) : undefined,
      }),
    enabled: !!server?.token && enabled,
    staleTime: 15_000,
  });
}

export function usePhotoSearchSimilar(
  server: ServerEntry | undefined,
  itemId: string | undefined,
  limit = 24,
  withPartners = false,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "similar", itemId, limit, withPartners) : ["photos", "similar", "none"],
    queryFn: async () => servers.client(PhotoSearchService, server!).searchSimilar({ itemId: itemId!, limit, withPartners }),
    enabled: !!server?.token && !!itemId,
    staleTime: 60_000,
  });
}

export function usePhotoSearchFilters(server: ServerEntry | undefined, withPartners = true, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "search-filters", withPartners) : ["photos", "search-filters", "none"],
    queryFn: async () => servers.client(PhotoSearchService, server!).getSearchFilters({ withPartners }),
    enabled: !!server?.token && enabled,
    staleTime: 60_000,
  });
}

export function usePhotoFolders(
  server: ServerEntry | undefined,
  libraryId = "",
  parentId = "",
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "folders", libraryId, parentId) : ["photos", "folders", "none"],
    queryFn: async () => servers.client(PhotoSearchService, server!).listPhotoFolders({ libraryId, parentId }),
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoTags(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "tags") : ["photos", "tags", "none"],
    queryFn: async () => (await servers.client(PhotoTagService, server!).listTags({})).tags,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoPlaces(server: ServerEntry | undefined, withPartners = true, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "places", withPartners) : ["photos", "places", "none"],
    queryFn: async () => (await servers.client(PhotoSearchService, server!).listPlaces({ withPartners })).places,
    enabled: !!server?.token && enabled,
    staleTime: 60_000,
  });
}

export function usePhotoCalendarHeatmap(server: ServerEntry | undefined, after?: Date, before?: Date, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "photos", "heatmap", after?.toISOString() ?? "", before?.toISOString() ?? "")
      : ["photos", "heatmap", "none"],
    queryFn: async () =>
      (
        await servers.client(TimelineService, server!).getCalendarHeatmap({
          after: after ? timestampFromDate(after) : undefined,
          before: before ? timestampFromDate(before) : undefined,
        })
      ).days,
    enabled: !!server?.token && enabled,
    staleTime: 60_000,
  });
}

export function usePhotoLargeAssets(
  server: ServerEntry | undefined,
  opts: { minBytes?: bigint; mediaType?: PhotoMediaType; limit?: number; offset?: number } = {},
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "large", opts) : ["photos", "large", "none"],
    queryFn: async () => servers.client(PhotoSearchService, server!).listLargeAssets(opts),
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoRandom(server: ServerEntry | undefined, count = 24, favoriteOnly = false, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "random", count, favoriteOnly) : ["photos", "random", "none"],
    queryFn: async () => (await servers.client(PhotoSearchService, server!).getRandomPhotos({ count, favoriteOnly })).assets,
    enabled: !!server?.token && enabled,
    staleTime: 10_000,
  });
}

export function usePhotoUserSettings(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "user-settings") : ["photos", "user-settings", "none"],
    queryFn: async () => (await servers.client(PhotoAssetService, server!).getPhotoUserSettings({})).settings,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoClosestPeople(server: ServerEntry | undefined, personId: string | undefined, limit = 20) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "closest-people", personId, limit) : ["photos", "closest-people", "none"],
    queryFn: async () => servers.client(PhotoPersonService, server!).listClosestPeople({ personId: personId!, limit }),
    enabled: !!server?.token && !!personId,
    staleTime: 30_000,
  });
}

export function usePhotoClusterGroups(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "cluster-groups") : ["photos", "cluster-groups", "none"],
    queryFn: async () => (await servers.client(PhotoPersonService, server!).listClusterGroups({})).groups,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoAlbumStats(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "album-stats") : ["photos", "album-stats", "none"],
    queryFn: async () => servers.client(PhotoAlbumService, server!).getAlbumStats({}),
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoAlbumMapClusters(server: ServerEntry | undefined, albumId: string | undefined, zoom = 6) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "album-map", albumId, zoom) : ["photos", "album-map", "none"],
    queryFn: async () => (await servers.client(PhotoAlbumService, server!).getAlbumMapClusters({ albumId: albumId!, zoom })).clusters,
    enabled: !!server?.token && !!albumId,
    staleTime: 30_000,
  });
}

export function usePhotoAlbumContributions(server: ServerEntry | undefined, albumId: string | undefined) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "album-contrib", albumId) : ["photos", "album-contrib", "none"],
    queryFn: async () => (await servers.client(PhotoAlbumService, server!).getAlbumContributions({ albumId: albumId! })).contributions,
    enabled: !!server?.token && !!albumId,
    staleTime: 30_000,
  });
}

export function usePhotoAssetMetadata(server: ServerEntry | undefined, itemId: string | undefined) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "asset-meta", itemId) : ["photos", "asset-meta", "none"],
    queryFn: async () => (await servers.client(PhotoAssetService, server!).listAssetMetadata({ itemId: itemId! })).entries,
    enabled: !!server?.token && !!itemId,
    staleTime: 30_000,
  });
}

export function usePhotoWorkflows(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "workflows") : ["photos", "workflows", "none"],
    queryFn: async () => (await servers.client(PhotoWorkflowService, server!).listWorkflows({})).workflows,
    enabled: !!server?.token && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoWorkflowLogs(server: ServerEntry | undefined, workflowId: string | undefined, limit = 50) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "workflow-logs", workflowId, limit) : ["photos", "workflow-logs", "none"],
    queryFn: async () => (await servers.client(PhotoWorkflowService, server!).listWorkflowLogs({ workflowId: workflowId!, limit })).logs,
    enabled: !!server?.token && !!workflowId,
    staleTime: 10_000,
  });
}

export function usePhotoAssetFiles(
  server: ServerEntry | undefined,
  itemId: string | undefined,
  enabled = true,
  lockedToken?: string,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server
      ? serverKey(server.id, "photos", "asset-files", itemId, lockedToken ?? "")
      : ["photos", "asset-files", "none"],
    queryFn: async () =>
      (await servers.client(PhotoAssetService, server!).listAssetFiles({ itemId: itemId!, lockedToken: lockedToken ?? "" }))
        .files,
    enabled: !!server?.token && !!itemId && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoPersonStats(server: ServerEntry | undefined, personId: string | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "person-stats", personId) : ["photos", "person-stats", "none"],
    queryFn: async () => servers.client(PhotoPersonService, server!).getPersonStats({ personId: personId! }),
    enabled: !!server?.token && !!personId && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoSearchSuggestions(
  server: ServerEntry | undefined,
  field: string,
  prefix: string,
  withPartners = true,
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "suggestions", field, prefix, withPartners) : ["photos", "suggestions", "none"],
    queryFn: async () =>
      (await servers.client(PhotoSearchService, server!).getSearchSuggestions({ field, prefix, limit: 20, withPartners })).values,
    enabled: !!server?.token && !!field && enabled,
    staleTime: 30_000,
  });
}

export function usePhotoSearchStats(server: ServerEntry | undefined, filter: PhotoSearchParams, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "search-stats", filter) : ["photos", "search-stats", "none"],
    queryFn: async () =>
      servers.client(PhotoSearchService, server!).getSearchStats({
        filter: {
          ...filter,
          takenAfter: filter.takenAfter ? timestampFromDate(filter.takenAfter) : undefined,
          takenBefore: filter.takenBefore ? timestampFromDate(filter.takenBefore) : undefined,
        },
      }),
    enabled: !!server?.token && enabled,
    staleTime: 15_000,
  });
}

export function usePhotoWorkflowTemplates(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "workflow-templates") : ["photos", "workflow-templates", "none"],
    queryFn: async () => (await servers.client(PhotoWorkflowService, server!).listWorkflowTemplates({})).templates,
    enabled: !!server?.token && enabled,
    staleTime: 300_000,
  });
}

export function usePhotoSystemConfig(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "system-config") : ["photos", "system-config", "none"],
    queryFn: async () => (await servers.client(PhotoAdminService, server!).getPhotoSystemConfig({})).config,
    enabled: !!server?.token && enabled,
    staleTime: 60_000,
  });
}

export function usePhotoQueues(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "admin-queues") : ["photos", "admin-queues", "none"],
    queryFn: async () => (await servers.client(PhotoAdminService, server!).getPhotoQueues({})).queues,
    enabled: !!server?.token && enabled,
    staleTime: 5_000,
  });
}

export function usePhotoJobStats(server: ServerEntry | undefined, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "admin-jobs") : ["photos", "admin-jobs", "none"],
    queryFn: async () => (await servers.client(PhotoAdminService, server!).getPhotoJobStats({})).queues,
    enabled: !!server?.token && enabled,
    staleTime: 15_000,
  });
}

export function usePhotoIntegrityReports(
  server: ServerEntry | undefined,
  opts: { kind?: string; includeResolved?: boolean; limit?: number; offset?: number } = {},
  enabled = true,
) {
  const servers = useServersStore();
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "admin-integrity", opts) : ["photos", "admin-integrity", "none"],
    queryFn: async () => servers.client(PhotoAdminService, server!).listIntegrityReports(opts),
    enabled: !!server?.token && enabled,
    staleTime: 15_000,
  });
}

export function usePhotoReverseGeocode(
  server: ServerEntry | undefined,
  latitude: number | undefined,
  longitude: number | undefined,
  language = "en",
) {
  const servers = useServersStore();
  const valid = latitude !== undefined && longitude !== undefined && Number.isFinite(latitude) && Number.isFinite(longitude);
  return useQuery({
    queryKey: server ? serverKey(server.id, "photos", "revgeo", latitude, longitude, language) : ["photos", "revgeo", "none"],
    queryFn: async () =>
      servers.client(PhotoSearchService, server!).reverseGeocode({ latitude: latitude!, longitude: longitude!, language }),
    enabled: !!server?.token && valid,
    staleTime: 300_000,
  });
}

/** Collection of mutations invalidating the Photos query cache cleanly. */
export function usePhotoActions(server: ServerEntry | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const invalidateAll = () => {
    if (!server) return;
    void qc.invalidateQueries({ queryKey: serverKey(server.id, "photos") });
  };

  return {
    invalidateAll,
    updateAssets: useMutation({
      mutationFn: async (input: {
        itemIds: string[];
        takenAt?: Date;
        localOffsetMinutes?: number;
        description?: string;
        rating?: number;
        latitude?: number;
        longitude?: number;
        setCoords?: boolean;
        visibility?: PhotoVisibility;
        setFavorite?: boolean;
        favorite?: boolean;
        tags?: string[];
        setTags?: boolean;
        setLivePhotoVideoId?: boolean;
        livePhotoVideoId?: string;
        timeZone?: string;
        lockedToken?: string;
      }) =>
        servers.client(PhotoAssetService, server!).updateAssets({
          ...input,
          takenAt: input.takenAt ? timestampFromDate(input.takenAt) : undefined,
        }),
      onSuccess: invalidateAll,
    }),
    setAssetEdits: useMutation({
      mutationFn: async (input: { itemId: string; edits: Partial<AssetEdit>[] }) =>
        servers.client(PhotoAssetService, server!).setAssetEdits({
          itemId: input.itemId,
          edits: input.edits as AssetEdit[],
        }),
      onSuccess: invalidateAll,
    }),
    trashAssets: useMutation({
      mutationFn: async (itemIds: string[]) => servers.client(PhotoAssetService, server!).trashAssets({ itemIds }),
      onSuccess: invalidateAll,
    }),
    restoreAssets: useMutation({
      mutationFn: async (itemIds: string[]) => servers.client(PhotoAssetService, server!).restoreAssets({ itemIds }),
      onSuccess: invalidateAll,
    }),
    deletePermanently: useMutation({
      mutationFn: async (itemIds: string[]) =>
        servers.client(PhotoAssetService, server!).deleteAssetsPermanently({ itemIds }),
      onSuccess: invalidateAll,
    }),
    emptyTrash: useMutation({
      mutationFn: async () => servers.client(PhotoAssetService, server!).emptyTrash({}),
      onSuccess: invalidateAll,
    }),
    unlockLockedFolder: useMutation({
      mutationFn: async (pin: string) => servers.client(PhotoAssetService, server!).unlockLockedFolder({ pin }),
    }),
    createStack: useMutation({
      mutationFn: async (itemIds: string[]) => servers.client(PhotoAssetService, server!).createStack({ itemIds }),
      onSuccess: invalidateAll,
    }),
    updateStack: useMutation({
      mutationFn: async (input: { stackId: string; primaryItemId: string }) =>
        servers.client(PhotoAssetService, server!).updateStack(input),
      onSuccess: invalidateAll,
    }),
    unstack: useMutation({
      mutationFn: async (stackId: string) => servers.client(PhotoAssetService, server!).unstack({ stackId }),
      onSuccess: invalidateAll,
    }),
    rescanDuplicates: useMutation({
      mutationFn: async () => servers.client(PhotoAssetService, server!).listDuplicates({ rescan: true }),
      onSuccess: invalidateAll,
    }),
    resolveDuplicates: useMutation({
      mutationFn: async (resolutions: { groupId: string; keepItemIds: string[]; trashItemIds: string[] }[]) =>
        servers.client(PhotoAssetService, server!).resolveDuplicates({ resolutions }),
      onSuccess: invalidateAll,
    }),
    generateMemories: useMutation({
      mutationFn: async () => servers.client(TimelineService, server!).generateMemories({}),
      onSuccess: invalidateAll,
    }),
    updateMemory: useMutation({
      mutationFn: async (input: { id: string; seen?: boolean; saved?: boolean }) =>
        servers.client(TimelineService, server!).updateMemory(input),
      onSuccess: invalidateAll,
    }),
    createAlbum: useMutation({
      mutationFn: async (input: { name: string; description?: string; itemIds?: string[]; autoHome?: boolean; activityEnabled?: boolean }) =>
        servers.client(PhotoAlbumService, server!).createAlbum(input),
      onSuccess: invalidateAll,
    }),
    updateAlbum: useMutation({
      mutationFn: async (input: {
        albumId: string;
        name?: string;
        description?: string;
        coverItemId?: string;
        sortOrder?: PhotoAlbumSort;
        setPinned?: boolean;
        pinned?: boolean;
        setActivityEnabled?: boolean;
        activityEnabled?: boolean;
        setAutoHome?: boolean;
        autoHome?: boolean;
      }) => servers.client(PhotoAlbumService, server!).updateAlbum(input),
      onSuccess: invalidateAll,
    }),
    deleteAlbum: useMutation({
      mutationFn: async (albumId: string) => servers.client(PhotoAlbumService, server!).deleteAlbum({ albumId }),
      onSuccess: invalidateAll,
    }),
    addAlbumAssets: useMutation({
      mutationFn: async (input: { albumId: string; itemIds: string[] }) =>
        servers.client(PhotoAlbumService, server!).addAlbumAssets(input),
      onSuccess: invalidateAll,
    }),
    removeAlbumAssets: useMutation({
      mutationFn: async (input: { albumId: string; itemIds: string[] }) =>
        servers.client(PhotoAlbumService, server!).removeAlbumAssets(input),
      onSuccess: invalidateAll,
    }),
    updateAlbumMembers: useMutation({
      mutationFn: async (input: {
        albumId: string;
        members?: { userId: string; role: PhotoAlbumRole }[];
        removeUserIds?: string[];
      }) => servers.client(PhotoAlbumService, server!).updateAlbumMembers(input),
      onSuccess: invalidateAll,
    }),
    addAlbumActivity: useMutation({
      mutationFn: async (input: { albumId: string; itemId?: string; kind: PhotoActivityKind; comment?: string }) =>
        servers.client(PhotoAlbumService, server!).addAlbumActivity(input),
      onSuccess: invalidateAll,
    }),
    deleteAlbumActivity: useMutation({
      mutationFn: async (input: { albumId: string; activityId: string }) =>
        servers.client(PhotoAlbumService, server!).deleteAlbumActivity(input),
      onSuccess: invalidateAll,
    }),
    updatePerson: useMutation({
      mutationFn: async (input: {
        personId: string;
        name?: string;
        setName?: boolean;
        birthDate?: Date;
        setBirthDate?: boolean;
        coverFaceId?: string;
        linkedUserId?: string;
        hidden?: boolean;
        setHidden?: boolean;
        favorite?: boolean;
        setFavorite?: boolean;
        isPet?: boolean;
        setIsPet?: boolean;
      }) =>
        servers.client(PhotoPersonService, server!).updatePerson({
          ...input,
          birthDate: input.birthDate ? timestampFromDate(input.birthDate) : undefined,
        }),
      onSuccess: invalidateAll,
    }),
    mergePeople: useMutation({
      mutationFn: async (input: { targetPersonId: string; sourcePersonIds: string[] }) =>
        servers.client(PhotoPersonService, server!).mergePeople(input),
      onSuccess: invalidateAll,
    }),
    reassignFace: useMutation({
      mutationFn: async (input: { faceId: string; personId?: string; newPersonName?: string }) =>
        servers.client(PhotoPersonService, server!).reassignFace(input),
      onSuccess: invalidateAll,
    }),
    createManualFace: useMutation({
      mutationFn: async (input: {
        itemId: string;
        personId?: string;
        newPersonName?: string;
        x1: number;
        y1: number;
        x2: number;
        y2: number;
      }) => servers.client(PhotoPersonService, server!).createManualFace(input),
      onSuccess: invalidateAll,
    }),
    deleteFace: useMutation({
      mutationFn: async (faceId: string) =>
        servers.client(PhotoPersonService, server!).deleteFace({ faceId }),
      onSuccess: invalidateAll,
    }),
    addPartner: useMutation({
      mutationFn: async (partnerUserId: string) =>
        servers.client(PhotoShareService, server!).addPartner({ partnerUserId }),
      onSuccess: invalidateAll,
    }),
    updatePartner: useMutation({
      mutationFn: async (input: { partnerUserId: string; inTimeline: boolean }) =>
        servers.client(PhotoShareService, server!).updatePartner(input),
      onSuccess: invalidateAll,
    }),
    removePartner: useMutation({
      mutationFn: async (partnerUserId: string) =>
        servers.client(PhotoShareService, server!).removePartner({ partnerUserId }),
      onSuccess: invalidateAll,
    }),
    createSharedLink: useMutation({
      mutationFn: async (input: {
        kind: SharedLinkKind;
        albumId?: string;
        itemIds?: string[];
        title?: string;
        description?: string;
        slug?: string;
        password?: string;
        expiresAt?: Date;
        allowDownload?: boolean;
        showExif?: boolean;
        allowUpload?: boolean;
      }) =>
        servers.client(PhotoShareService, server!).createSharedLink({
          ...input,
          expiresAt: input.expiresAt ? timestampFromDate(input.expiresAt) : undefined,
        }),
      onSuccess: invalidateAll,
    }),
    deleteSharedLink: useMutation({
      mutationFn: async (linkId: string) => servers.client(PhotoShareService, server!).deleteSharedLink({ linkId }),
      onSuccess: invalidateAll,
    }),
    getSyncCursors: useMutation({
      mutationFn: async () => servers.client(PhotoSyncService, server!).getSyncCursors({}),
    }),
    // --- Extended v2 Mutations ---
    createTag: useMutation({
      mutationFn: async (input: { value: string; color?: string }) =>
        servers.client(PhotoTagService, server!).createTag(input),
      onSuccess: invalidateAll,
    }),
    updateTag: useMutation({
      mutationFn: async (input: { tagId: string; value?: string; setValue?: boolean; color?: string; setColor?: boolean }) =>
        servers.client(PhotoTagService, server!).updateTag(input),
      onSuccess: invalidateAll,
    }),
    deleteTag: useMutation({
      mutationFn: async (tagId: string) => servers.client(PhotoTagService, server!).deleteTag({ tagId }),
      onSuccess: invalidateAll,
    }),
    tagAssets: useMutation({
      mutationFn: async (input: { tagId: string; itemIds: string[] }) =>
        servers.client(PhotoTagService, server!).tagAssets(input),
      onSuccess: invalidateAll,
    }),
    untagAssets: useMutation({
      mutationFn: async (input: { tagId: string; itemIds: string[] }) =>
        servers.client(PhotoTagService, server!).untagAssets(input),
      onSuccess: invalidateAll,
    }),
    createMemory: useMutation({
      mutationFn: async (input: { kind?: PhotoMemoryKind; title: string; subtitle?: string; memoryDate?: Date; itemIds?: string[]; saved?: boolean }) =>
        servers.client(TimelineService, server!).createMemory({
          ...input,
          memoryDate: input.memoryDate ? timestampFromDate(input.memoryDate) : undefined,
        }),
      onSuccess: invalidateAll,
    }),
    deleteMemory: useMutation({
      mutationFn: async (id: string) => servers.client(TimelineService, server!).deleteMemory({ id }),
      onSuccess: invalidateAll,
    }),
    updateMemoryAssets: useMutation({
      mutationFn: async (input: { id: string; addItemIds?: string[]; removeItemIds?: string[] }) =>
        servers.client(TimelineService, server!).updateMemoryAssets(input),
      onSuccess: invalidateAll,
    }),
    shiftAssetsTakenAt: useMutation({
      mutationFn: async (input: { itemIds: string[]; deltaMinutes?: number; timeZone?: string }) =>
        servers.client(PhotoAssetService, server!).shiftAssetsTakenAt(input),
      onSuccess: invalidateAll,
    }),
    copyAssetMeta: useMutation({
      mutationFn: async (input: {
        sourceItemId: string;
        targetItemId: string;
        copyAlbums?: boolean;
        copyFavorite?: boolean;
        copySharedLinks?: boolean;
        copyStack?: boolean;
        copyTags?: boolean;
      }) => servers.client(PhotoAssetService, server!).copyAssetMeta(input),
      onSuccess: invalidateAll,
    }),
    runAssetJobs: useMutation({
      mutationFn: async (input: { itemIds: string[]; jobKind: string }) =>
        servers.client(PhotoAssetService, server!).runAssetJobs(input),
      onSuccess: invalidateAll,
    }),
    removeStackAsset: useMutation({
      mutationFn: async (input: { stackId: string; itemId: string }) =>
        servers.client(PhotoAssetService, server!).removeStackAsset(input),
      onSuccess: invalidateAll,
    }),
    bulkUnstack: useMutation({
      mutationFn: async (stackIds: string[]) =>
        servers.client(PhotoAssetService, server!).bulkUnstack({ stackIds }),
      onSuccess: invalidateAll,
    }),
    dismissDuplicateGroup: useMutation({
      mutationFn: async (groupId: string) =>
        servers.client(PhotoAssetService, server!).dismissDuplicateGroup({ groupId }),
      onSuccess: invalidateAll,
    }),
    getDownloadInfo: useMutation({
      mutationFn: async (input: { itemIds?: string[]; albumId?: string; archiveSizeMb?: number; includeMotion?: boolean }) =>
        servers.client(PhotoAssetService, server!).getDownloadInfo(input),
    }),
    setAssetMetadata: useMutation({
      mutationFn: async (input: { itemId: string; key: string; valueJson: string }) =>
        servers.client(PhotoAssetService, server!).setAssetMetadata(input),
      onSuccess: invalidateAll,
    }),
    deleteAssetMetadata: useMutation({
      mutationFn: async (input: { itemId: string; key: string }) =>
        servers.client(PhotoAssetService, server!).deleteAssetMetadata(input),
      onSuccess: invalidateAll,
    }),
    updateUserSettings: useMutation({
      mutationFn: async (input: {
        storageLabel?: string;
        setStorageLabel?: boolean;
        memoriesEnabled?: boolean;
        setMemoriesEnabled?: boolean;
        memorySlideMs?: number;
        archiveSplitMb?: number;
        includeMotionInDownload?: boolean;
        setIncludeMotionInDownload?: boolean;
        hoverPlayLive?: boolean;
        setHoverPlayLive?: boolean;
        showOriginalInLightbox?: boolean;
        setShowOriginalInLightbox?: boolean;
        confirmPermanentDelete?: boolean;
        setConfirmPermanentDelete?: boolean;
        peopleMinFaces?: number;
      }) => servers.client(PhotoAssetService, server!).updatePhotoUserSettings(input),
      onSuccess: invalidateAll,
    }),
    setLockedFolderPin: useMutation({
      mutationFn: async (input: { currentPassword?: string; newPin?: string; clearPin?: boolean }) =>
        servers.client(PhotoAssetService, server!).setLockedFolderPin(input),
      onSuccess: invalidateAll,
    }),
    leaveAlbum: useMutation({
      mutationFn: async (albumId: string) => servers.client(PhotoAlbumService, server!).leaveAlbum({ albumId }),
      onSuccess: invalidateAll,
    }),
    addAssetsToAlbums: useMutation({
      mutationFn: async (input: { albumIds: string[]; itemIds: string[] }) =>
        servers.client(PhotoAlbumService, server!).addAssetsToAlbums(input),
      onSuccess: invalidateAll,
    }),
    sharePerson: useMutation({
      mutationFn: async (input: { personId: string; userId: string }) =>
        servers.client(PhotoPersonService, server!).sharePerson(input),
      onSuccess: invalidateAll,
    }),
    unsharePerson: useMutation({
      mutationFn: async (input: { personId: string; userId: string }) =>
        servers.client(PhotoPersonService, server!).unsharePerson(input),
      onSuccess: invalidateAll,
    }),
    createClusterGroup: useMutation({
      mutationFn: async (input: { name: string; memberUserIds?: string[] }) =>
        servers.client(PhotoPersonService, server!).createClusterGroup(input),
      onSuccess: invalidateAll,
    }),
    joinClusterGroup: useMutation({
      mutationFn: async (groupId: string) =>
        servers.client(PhotoPersonService, server!).joinClusterGroup({ groupId }),
      onSuccess: invalidateAll,
    }),
    leaveClusterGroup: useMutation({
      mutationFn: async (groupId: string) =>
        servers.client(PhotoPersonService, server!).leaveClusterGroup({ groupId }),
      onSuccess: invalidateAll,
    }),
    updateSharedLink: useMutation({
      mutationFn: async (input: {
        linkId: string;
        title?: string;
        description?: string;
        password?: string;
        clearPassword?: boolean;
        expiresAt?: Date;
        setAllowDownload?: boolean;
        allowDownload?: boolean;
        setShowExif?: boolean;
        showExif?: boolean;
        setAllowUpload?: boolean;
        allowUpload?: boolean;
      }) =>
        servers.client(PhotoShareService, server!).updateSharedLink({
          ...input,
          expiresAt: input.expiresAt ? timestampFromDate(input.expiresAt) : undefined,
        }),
      onSuccess: invalidateAll,
    }),
    addSharedLinkAssets: useMutation({
      mutationFn: async (input: { linkId: string; itemIds: string[] }) =>
        servers.client(PhotoShareService, server!).addSharedLinkAssets(input),
      onSuccess: invalidateAll,
    }),
    removeSharedLinkAssets: useMutation({
      mutationFn: async (input: { linkId: string; itemIds: string[] }) =>
        servers.client(PhotoShareService, server!).removeSharedLinkAssets(input),
      onSuccess: invalidateAll,
    }),
    createWorkflow: useMutation({
      mutationFn: async (input: { name: string; description?: string; enabled?: boolean; trigger?: string; filtersJson?: string; actionsJson?: string }) =>
        servers.client(PhotoWorkflowService, server!).createWorkflow(input),
      onSuccess: invalidateAll,
    }),
    updateWorkflow: useMutation({
      mutationFn: async (input: {
        workflowId: string;
        name?: string;
        description?: string;
        enabled?: boolean;
        setEnabled?: boolean;
        trigger?: string;
        filtersJson?: string;
        actionsJson?: string;
      }) => servers.client(PhotoWorkflowService, server!).updateWorkflow(input),
      onSuccess: invalidateAll,
    }),
    deleteWorkflow: useMutation({
      mutationFn: async (workflowId: string) =>
        servers.client(PhotoWorkflowService, server!).deleteWorkflow({ workflowId }),
      onSuccess: invalidateAll,
    }),
    runWorkflow: useMutation({
      mutationFn: async (input: { workflowId: string; itemIds?: string[] }) =>
        servers.client(PhotoWorkflowService, server!).runWorkflow(input),
      onSuccess: invalidateAll,
    }),
    previewStorageTemplate: useMutation({
      mutationFn: async (input: { template: string; storageLabel?: string; albumName?: string }) =>
        servers.client(PhotoAdminService, server!).previewStorageTemplate(input),
    }),
    runStorageTemplateMigration: useMutation({
      mutationFn: async (input: { libraryId?: string; dryRun?: boolean }) =>
        servers.client(PhotoAdminService, server!).runStorageTemplateMigration(input),
      onSuccess: invalidateAll,
    }),
    runPhotoJob: useMutation({
      mutationFn: async (input: { jobKind: string; all?: boolean }) =>
        servers.client(PhotoAdminService, server!).runPhotoJob(input),
      onSuccess: invalidateAll,
    }),
    runIntegrityCheck: useMutation({
      mutationFn: async (input: { kind?: string; libraryId?: string }) =>
        servers.client(PhotoAdminService, server!).runIntegrityCheck(input),
      onSuccess: invalidateAll,
    }),
    resolveIntegrityReport: useMutation({
      mutationFn: async (input: { reportId: string; action: string }) =>
        servers.client(PhotoAdminService, server!).resolveIntegrityReport(input),
      onSuccess: invalidateAll,
    }),
    adminUpdateUserPhotoQuota: useMutation({
      mutationFn: async (input: { userId: string; quotaBytes: bigint; storageLabel?: string }) =>
        servers.client(PhotoAdminService, server!).adminUpdateUserPhotoQuota(input),
      onSuccess: invalidateAll,
    }),
    // --- Extended v3 Mutations (G-02..G-15) ---
    restoreAllTrash: useMutation({
      mutationFn: async () => servers.client(PhotoAssetService, server!).restoreAllTrash({}),
      onSuccess: invalidateAll,
    }),
    deleteAssetFile: useMutation({
      mutationFn: async (input: { itemId: string; kind: string; lockedToken?: string }) =>
        servers.client(PhotoAssetService, server!).deleteAssetFile({
          itemId: input.itemId,
          kind: input.kind,
          lockedToken: input.lockedToken ?? "",
        }),
      onSuccess: invalidateAll,
    }),
    deletePerson: useMutation({
      mutationFn: async (personId: string) => servers.client(PhotoPersonService, server!).deletePerson({ personId }),
      onSuccess: invalidateAll,
    }),
    deletePeople: useMutation({
      mutationFn: async (personIds: string[]) => servers.client(PhotoPersonService, server!).deletePeople({ personIds }),
      onSuccess: invalidateAll,
    }),
    bulkUpdatePeople: useMutation({
      mutationFn: async (input: {
        personIds: string[];
        setHidden?: boolean;
        hidden?: boolean;
        setFavorite?: boolean;
        favorite?: boolean;
      }) => servers.client(PhotoPersonService, server!).bulkUpdatePeople(input),
      onSuccess: invalidateAll,
    }),
    reassignFaces: useMutation({
      mutationFn: async (input: {
        faceIds?: string[];
        sourcePersonId?: string;
        itemIds?: string[];
        targetPersonId?: string;
        newPersonName?: string;
        detach?: boolean;
      }) => servers.client(PhotoPersonService, server!).reassignFaces(input),
      onSuccess: invalidateAll,
    }),
    bulkSharePeople: useMutation({
      mutationFn: async (input: { personIds: string[]; userIds: string[]; revoke?: boolean }) =>
        servers.client(PhotoPersonService, server!).bulkSharePeople(input),
      onSuccess: invalidateAll,
    }),
    duplicateWorkflow: useMutation({
      mutationFn: async (workflowId: string) =>
        servers.client(PhotoWorkflowService, server!).duplicateWorkflow({ workflowId }),
      onSuccess: invalidateAll,
    }),
    updatePhotoSystemConfig: useMutation({
      mutationFn: async (config: Partial<PhotoSystemConfig>) =>
        servers.client(PhotoAdminService, server!).updatePhotoSystemConfig({ config: config as PhotoSystemConfig }),
      onSuccess: invalidateAll,
    }),
    updatePhotoQueue: useMutation({
      mutationFn: async (input: { name: string; setPaused?: boolean; paused?: boolean; concurrency?: number }) =>
        servers.client(PhotoAdminService, server!).updatePhotoQueue(input),
      onSuccess: invalidateAll,
    }),
    emptyPhotoQueue: useMutation({
      mutationFn: async (name: string) => servers.client(PhotoAdminService, server!).emptyPhotoQueue({ name }),
      onSuccess: invalidateAll,
    }),
    validatePhotoLibraryPaths: useMutation({
      mutationFn: async (input: { paths: string[]; exclusionPatterns?: string[] }) =>
        servers.client(PhotoAdminService, server!).validatePhotoLibraryPaths(input),
    }),
  };
}

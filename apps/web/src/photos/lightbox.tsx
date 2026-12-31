// Full-featured Photo & Home Video Lightbox (docs/photos.md §8):
// - Smooth wheel/pinch zoom (up to 8x) + drag pan + Z toggle
// - Interactive draggable & 8-handle resizable crop box + presets + rule of thirds + [/] rotate
// - SVG face bounding boxes on image + interactive drag-to-draw manual face box
// - Bottom stack strip (ArrowUp/Down, set cover, remove from stack, unstack)
// - Live Photo / Motion Photo / Home Video (transcoded SDR streamUrl + hls.js)
// - 360° equirectangular panorama drag panner + OCR Live Text overlay
// - Collapsible Inspector Drawer (MiniMap, Date/TZ shift, Location picker, Tags, EXIF, Jobs)
// - Per-photo Likes & Comments drawer + Find Similar drawer + Copy to Clipboard (Cmd/Ctrl+C)
import {
  formatPhotoBytes,
  PhotoActivityKind,
  PhotoEditAction,
  PhotoMediaType,
  photoMediaUrl,
  PhotoMirrorAxis,
  PhotoVisibility,
  type ServerEntry,
  usePhotoActions,
  usePhotoAlbumActivities,
  usePhotoAssetDetail,
  usePhotoAssetFiles,
  usePhotoPeople,
  usePhotoSearchSimilar,
  usePhotoTags,
} from "@mavio/client-ts";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { Button } from "../ui.tsx";
import { attachPhotoVideoSource, downloadPhotoMedia, needsPhotoAuthHeaders, PhotoHlsVideo } from "./hls-video.tsx";
import { LocationPickerDialog, MiniMapWidget } from "./map-view.tsx";
import { SharedLinkDialog, ShiftDateDialog } from "./modals.tsx";
import { Panorama360Viewer } from "./panorama-viewer.tsx";
import { usePhotoSpace } from "./photo-context.tsx";

export interface LightboxProps {
  server: ServerEntry;
  itemIds: string[];
  previewUrls?: string[];
  initialIndex: number;
  albumId?: string;
  lockedToken?: string;
  onClose: () => void;
  onLaunchSlideshow?: (startIndex: number) => void;
}

type SidePanel = "none" | "info" | "activity" | "similar";
type CropPreset = "free" | "1:1" | "4:3" | "3:2" | "16:9" | "9:16";

export function PhotoLightbox({
  server,
  itemIds,
  previewUrls,
  initialIndex,
  albumId,
  lockedToken,
  onClose,
  onLaunchSlideshow,
}: LightboxProps) {
  const [index, setIndex] = useState(Math.max(0, Math.min(initialIndex, itemIds.length - 1)));
  const [overrideItemId, setOverrideItemId] = useState<string | null>(null);
  const [panel, setPanel] = useState<SidePanel>("none");
  const [showEditor, setShowEditor] = useState(false);
  const [showLiveText, setShowLiveText] = useState(false);
  const [showFaces, setShowFaces] = useState(false);
  const [drawingFace, setDrawingFace] = useState(false);
  const [faceDraftBox, setFaceDraftBox] = useState<{ x1: number; y1: number; x2: number; y2: number } | null>(null);
  const [playingMotion, setPlayingMotion] = useState(false);
  const [toast, setToast] = useState<string | null>(null);

  // Smooth zoom (1..8) + pan.
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState({ x: 0, y: 0 });
  const panDragRef = useRef<{ sx: number; sy: number; px: number; py: number } | null>(null);
  const [panoOffset, setPanoOffset] = useState({ x: 50, y: 50 });

  // Interactive crop state in normalized [0..1] over image.
  const [rotateAngle, setRotateAngle] = useState(0);
  const [mirrorH, setMirrorH] = useState(false);
  const [mirrorV, setMirrorV] = useState(false);
  const [cropPreset, setCropPreset] = useState<CropPreset>("free");
  const [cropBox, setCropBox] = useState<{ x: number; y: number; w: number; h: number }>({ x: 0, y: 0, w: 1, h: 1 });
  const [editorDirty, setEditorDirty] = useState(false);
  const cropDragRef = useRef<{
    mode: string;
    sx: number;
    sy: number;
    orig: { x: number; y: number; w: number; h: number };
    rect: DOMRect;
  } | null>(null);
  const imgRef = useRef<HTMLImageElement>(null);
  const cropStageRef = useRef<HTMLDivElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const [cropRect, setCropRect] = useState<{ left: number; top: number; width: number; height: number } | null>(null);
  const { userSettings } = usePhotoSpace();

  // Inspector & modal drafts.
  const [descDraft, setDescDraft] = useState("");
  const [ratingDraft, setRatingDraft] = useState(0);
  const [newTagValue, setNewTagValue] = useState("");
  const [newFaceName, setNewFaceName] = useState("");
  const [renamingFaceId, setRenamingFaceId] = useState<string | null>(null);
  const [renameFaceDraft, setRenameFaceDraft] = useState("");
  const [commentDraft, setCommentDraft] = useState("");
  const [showShiftDate, setShowShiftDate] = useState(false);
  const [showExactDate, setShowExactDate] = useState(false);
  const [exactDateDraft, setExactDateDraft] = useState("");
  const [exactTzDraft, setExactTzDraft] = useState("");
  const [videoSpeed, setVideoSpeed] = useState(1);
  const [showLocationPicker, setShowLocationPicker] = useState(false);
  const [showShareModal, setShowShareModal] = useState(false);

  const itemId = overrideItemId ?? itemIds[index];
  const detail = usePhotoAssetDetail(server, itemId, lockedToken);
  const asset = detail.data?.asset;
  const stackMembers = detail.data?.stackMembers ?? [];
  const actions = usePhotoActions(server);
  const allPeople = usePhotoPeople(server, false, showFaces || panel === "info").data ?? [];
  const allTags = usePhotoTags(server, panel === "info").data ?? [];
  const assetFiles = usePhotoAssetFiles(server, itemId, panel === "info", lockedToken).data ?? [];

  // G-05 & P1-07: Sync ?asset=<itemId> URL parameter for shareable deep links &
  // browser Back close, using a stable ref for onClose (so parent re-renders
  // never wipe ?asset=) and suppressing URL writes for Locked Folder assets.
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (typeof window === "undefined" || !itemId || lockedToken) return;
    const url = new URL(window.location.href);
    const hadAsset = url.searchParams.has("asset");
    url.searchParams.set("asset", itemId);
    if (!hadAsset) {
      window.history.pushState({ mavioLightbox: true }, "", url.toString());
    } else {
      window.history.replaceState({ mavioLightbox: true }, "", url.toString());
    }
  }, [itemId, lockedToken]);

  useEffect(() => {
    if (typeof window === "undefined" || lockedToken) return;
    const onPop = () => {
      const url = new URL(window.location.href);
      if (!url.searchParams.has("asset")) {
        onCloseRef.current();
      }
    };
    window.addEventListener("popstate", onPop);
    return () => {
      window.removeEventListener("popstate", onPop);
      const url = new URL(window.location.href);
      if (url.searchParams.has("asset")) {
        url.searchParams.delete("asset");
        window.history.replaceState(null, "", url.toString());
      }
    };
  }, [lockedToken]);

  const activeAlbumId = albumId || asset?.albumIds?.[0];
  const activities = usePhotoAlbumActivities(server, panel === "activity" ? activeAlbumId : undefined, itemId).data ?? [];
  const similar = usePhotoSearchSimilar(server, panel === "similar" ? itemId : undefined, 24);

  const notify = useCallback((msg: string) => {
    setToast(msg);
    setTimeout(() => setToast((cur) => (cur === msg ? null : cur)), 2000);
  }, []);

  useEffect(() => {
    setOverrideItemId(null);
  }, [index]);

  useEffect(() => {
    setPlayingMotion(false);
    setZoom(1);
    setPan({ x: 0, y: 0 });
    setShowEditor(false);
    setEditorDirty(false);
    setDrawingFace(false);
    setFaceDraftBox(null);
    setRenamingFaceId(null);
  }, [itemId]);

  useEffect(() => {
    if (!asset) return;
    setDescDraft(asset.exif?.description ?? "");
    setRatingDraft(asset.exif?.rating ?? 0);
    let rot = 0;
    let mh = false;
    let mv = false;
    let existingCrop: { x: number; y: number; w: number; h: number } | null = null;
    for (const e of asset.edits ?? []) {
      if (e.action === PhotoEditAction.ROTATE) rot = (rot + e.angle) % 360;
      if (e.action === PhotoEditAction.MIRROR && e.axis === PhotoMirrorAxis.HORIZONTAL) mh = !mh;
      if (e.action === PhotoEditAction.MIRROR && e.axis === PhotoMirrorAxis.VERTICAL) mv = !mv;
      if (e.action === PhotoEditAction.CROP && e.cropW > 0 && e.cropH > 0) {
        existingCrop = { x: e.cropX, y: e.cropY, w: e.cropW, h: e.cropH };
      }
    }
    setRotateAngle(rot);
    setMirrorH(mh);
    setMirrorV(mv);
    if (existingCrop) {
      const baseW = asset.originalWidth || asset.width || 1000;
      const baseH = asset.originalHeight || asset.height || 1000;
      const effW = rot === 90 || rot === 270 ? baseH : baseW;
      const effH = rot === 90 || rot === 270 ? baseW : baseH;
      const nx = Math.max(0, Math.min(0.92, existingCrop.x / effW));
      const ny = Math.max(0, Math.min(0.92, existingCrop.y / effH));
      const nw = Math.max(0.08, Math.min(1 - nx, existingCrop.w / effW));
      const nh = Math.max(0.08, Math.min(1 - ny, existingCrop.h / effH));
      setCropBox({ x: nx, y: ny, w: nw, h: nh });
    } else {
      setCropBox({ x: 0, y: 0, w: 1, h: 1 });
    }
    setEditorDirty(false);
  }, [asset]);

  // Attach hls.js automatically (with auth headers for Locked Folder / API Key, P1-01).
  const videoSrc = useMemo(() => {
    if (!asset || asset.mediaType !== PhotoMediaType.VIDEO) return "";
    return photoMediaUrl(server, asset.streamUrl || asset.originalUrl);
  }, [asset, server]);
  const videoFallbackUrl = useMemo(() => {
    if (!asset || asset.mediaType !== PhotoMediaType.VIDEO) return "";
    return photoMediaUrl(server, asset.originalUrl);
  }, [asset, server]);

  useEffect(() => {
    const el = videoRef.current;
    if (!el || !videoSrc) return;
    return attachPhotoVideoSource(el, videoSrc, {
      server,
      lockedToken,
      fallbackUrl: videoFallbackUrl,
    });
  }, [lockedToken, server, videoFallbackUrl, videoSrc]);

  // Preload adjacent signed preview URLs.
  useEffect(() => {
    if (!previewUrls || previewUrls.length === 0) return;
    for (const idx of [index - 1, index + 1]) {
      const u = previewUrls[idx];
      if (u) {
        const im = new Image();
        im.src = photoMediaUrl(server, u);
      }
    }
  }, [index, previewUrls, server]);

  const isVideo = asset?.mediaType === PhotoMediaType.VIDEO;
  const is360 = !!(asset?.exif?.projectionType && asset.exif.projectionType.length > 0);
  const hasMotion = !!(asset?.motionUrl && asset.motionUrl.length > 0);

  const imageSrc = useMemo(() => {
    if (!asset) return previewUrls?.[index] ? photoMediaUrl(server, previewUrls[index]) : "";
    if (showEditor) {
      return photoMediaUrl(server, asset.originalPreviewUrl || asset.previewUrl || asset.fullsizeUrl);
    }
    const tier = userSettings?.showOriginalInLightbox
      ? asset.fullsizeUrl || asset.originalUrl || asset.previewUrl
      : asset.previewUrl || asset.fullsizeUrl || asset.originalUrl;
    return photoMediaUrl(server, tier);
  }, [asset, index, previewUrls, server, showEditor, userSettings?.showOriginalInLightbox]);

  const measureCropRect = useCallback(() => {
    if (!showEditor || !imgRef.current || !cropStageRef.current) {
      setCropRect(null);
      return;
    }
    const imgB = imgRef.current.getBoundingClientRect();
    const stageB = cropStageRef.current.getBoundingClientRect();
    if (imgB.width <= 0 || imgB.height <= 0) return;
    setCropRect({
      left: imgB.left - stageB.left,
      top: imgB.top - stageB.top,
      width: imgB.width,
      height: imgB.height,
    });
  }, [showEditor]);

  useEffect(() => {
    if (!showEditor) {
      setCropRect(null);
      return;
    }
    const raf = requestAnimationFrame(measureCropRect);
    window.addEventListener("resize", measureCropRect);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", measureCropRect);
    };
  }, [showEditor, rotateAngle, mirrorH, mirrorV, imageSrc, measureCropRect]);

  const copyImageToClipboard = useCallback(async () => {
    if (!imageSrc || isVideo) return;
    try {
      const res = await fetch(imageSrc);
      const blob = await res.blob();
      // Convert WebP to PNG for broad clipboard compatibility.
      const bmp = await createImageBitmap(blob);
      const c = document.createElement("canvas");
      c.width = bmp.width;
      c.height = bmp.height;
      c.getContext("2d")?.drawImage(bmp, 0, 0);
      const pngBlob = await new Promise<Blob | null>((resolve) => c.toBlob(resolve, "image/png"));
      if (pngBlob && "ClipboardItem" in window) {
        await navigator.clipboard.write([new ClipboardItem({ "image/png": pngBlob })]);
        notify("Copied photo to clipboard");
      }
    } catch {
      notify("Clipboard copy unavailable");
    }
  }, [imageSrc, isVideo, notify]);

  const safeClose = useCallback(() => {
    if (showEditor && editorDirty && !confirm("Discard unsaved edits?")) return;
    onClose();
  }, [editorDirty, onClose, showEditor]);

  // Global lightbox keyboard navigation & shortcuts.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (e.key === "Escape") {
        e.preventDefault();
        if (drawingFace) {
          setDrawingFace(false);
          setFaceDraftBox(null);
        } else if (showEditor) {
          if (!editorDirty || confirm("Discard unsaved edits?")) setShowEditor(false);
        } else {
          safeClose();
        }
      } else if (e.key === "ArrowLeft") {
        e.preventDefault();
        setIndex((i) => Math.max(0, i - 1));
      } else if (e.key === "ArrowRight") {
        e.preventDefault();
        setIndex((i) => Math.min(itemIds.length - 1, i + 1));
      } else if ((e.key === "ArrowUp" || e.key === "ArrowDown") && stackMembers.length > 1) {
        e.preventDefault();
        const curPos = stackMembers.findIndex((m) => m.itemId === itemId);
        const nextPos =
          e.key === "ArrowDown"
            ? (curPos + 1) % stackMembers.length
            : (curPos - 1 + stackMembers.length) % stackMembers.length;
        const target = stackMembers[nextPos];
        if (target) setOverrideItemId(target.itemId);
      } else if (e.key === "i" || e.key === "I") {
        setPanel((p) => (p === "info" ? "none" : "info"));
      } else if (e.key === "f" || e.key === "F") {
        if (asset) {
          actions.updateAssets.mutate({ itemIds: [asset.itemId], setFavorite: true, favorite: !asset.favorite, lockedToken });
        }
      } else if (e.key === "z" || e.key === "Z") {
        setZoom((z) => {
          const next = z > 1 ? 1 : 2.5;
          if (next === 1) setPan({ x: 0, y: 0 });
          return next;
        });
      } else if (e.key === "e" || e.key === "E") {
        if (!isVideo) setShowEditor((v) => !v);
      } else if (showEditor && e.key === "[") {
        setRotateAngle((a) => (a + 270) % 360);
        setEditorDirty(true);
      } else if (showEditor && e.key === "]") {
        setRotateAngle((a) => (a + 90) % 360);
        setEditorDirty(true);
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "c") {
        void copyImageToClipboard();
      } else if ((e.key === "Delete" || e.key === "Backspace") && asset && !showEditor) {
        e.preventDefault();
        actions.trashAssets.mutate([asset.itemId], { onSuccess: safeClose });
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [actions, asset, copyImageToClipboard, drawingFace, editorDirty, isVideo, itemId, itemIds.length, safeClose, showEditor, stackMembers]);

  // Apply crop preset aspect ratio.
  const applyCropPreset = (preset: CropPreset) => {
    setCropPreset(preset);
    setEditorDirty(true);
    if (preset === "free") {
      setCropBox({ x: 0.05, y: 0.05, w: 0.9, h: 0.9 });
      return;
    }
    const [rw, rh] = preset.split(":").map(Number);
    const baseW = asset?.originalWidth || asset?.width || 4;
    const baseH = asset?.originalHeight || asset?.height || 3;
    const imgW = rotateAngle === 90 || rotateAngle === 270 ? baseH : baseW;
    const imgH = rotateAngle === 90 || rotateAngle === 270 ? baseW : baseH;
    const targetRatio = (rw! / rh!) / (imgW / imgH);
    let w = 0.85;
    let h = w / targetRatio;
    if (h > 0.85) {
      h = 0.85;
      w = h * targetRatio;
    }
    setCropBox({ x: (1 - w) / 2, y: (1 - h) / 2, w, h });
  };

  // Interactive crop box pointer handling (move + 8 handles).
  const startCropDrag = (mode: string, e: React.PointerEvent) => {
    e.stopPropagation();
    const rect = imgRef.current?.getBoundingClientRect();
    if (!rect) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    cropDragRef.current = { mode, sx: e.clientX, sy: e.clientY, orig: { ...cropBox }, rect };
  };

  const moveCropDrag = (e: React.PointerEvent) => {
    const d = cropDragRef.current;
    if (!d) return;
    const dx = (e.clientX - d.sx) / d.rect.width;
    const dy = (e.clientY - d.sy) / d.rect.height;
    const o = d.orig;
    let { x, y, w, h } = o;
    const minS = 0.08;
    if (d.mode === "move") {
      x = Math.max(0, Math.min(1 - o.w, o.x + dx));
      y = Math.max(0, Math.min(1 - o.h, o.y + dy));
    } else {
      if (d.mode.includes("w")) {
        const nx = Math.max(0, Math.min(o.x + o.w - minS, o.x + dx));
        w = o.w + (o.x - nx);
        x = nx;
      }
      if (d.mode.includes("e")) {
        w = Math.max(minS, Math.min(1 - o.x, o.w + dx));
      }
      if (d.mode.includes("n")) {
        const ny = Math.max(0, Math.min(o.y + o.h - minS, o.y + dy));
        h = o.h + (o.y - ny);
        y = ny;
      }
      if (d.mode.includes("s")) {
        h = Math.max(minS, Math.min(1 - o.y, o.h + dy));
      }
    }
    setCropBox({ x, y, w, h });
    setEditorDirty(true);
  };

  const endCropDrag = () => {
    cropDragRef.current = null;
  };

  const applyEdits = () => {
    if (!asset) return;
    const edits: {
      sequence: number;
      action: PhotoEditAction;
      cropX?: number;
      cropY?: number;
      cropW?: number;
      cropH?: number;
      angle?: number;
      axis?: PhotoMirrorAxis;
    }[] = [];
    let seq = 0;
    if (rotateAngle !== 0) {
      edits.push({ sequence: seq++, action: PhotoEditAction.ROTATE, angle: rotateAngle });
    }
    if (mirrorH) {
      edits.push({ sequence: seq++, action: PhotoEditAction.MIRROR, axis: PhotoMirrorAxis.HORIZONTAL });
    }
    if (mirrorV) {
      edits.push({ sequence: seq++, action: PhotoEditAction.MIRROR, axis: PhotoMirrorAxis.VERTICAL });
    }
    const baseW = asset.originalWidth || asset.width || 1000;
    const baseH = asset.originalHeight || asset.height || 1000;
    const effW = rotateAngle === 90 || rotateAngle === 270 ? baseH : baseW;
    const effH = rotateAngle === 90 || rotateAngle === 270 ? baseW : baseH;
    const cropped = cropBox.x > 0.005 || cropBox.y > 0.005 || cropBox.w < 0.995 || cropBox.h < 0.995;
    if (cropped) {
      edits.push({
        sequence: seq++,
        action: PhotoEditAction.CROP,
        cropX: Math.round(cropBox.x * effW),
        cropY: Math.round(cropBox.y * effH),
        cropW: Math.max(16, Math.round(cropBox.w * effW)),
        cropH: Math.max(16, Math.round(cropBox.h * effH)),
      });
    }
    actions.setAssetEdits.mutate(
      { itemId: asset.itemId, edits },
      {
        onSuccess: () => {
          setEditorDirty(false);
          setShowEditor(false);
          notify("Edits saved");
        },
      },
    );
  };

  // Interactive manual face box drawing on image.
  const faceDrawStartRef = useRef<{ x: number; y: number; rect: DOMRect } | null>(null);
  const onStagePointerDown = (e: React.PointerEvent) => {
    if (drawingFace && imgRef.current) {
      const rect = imgRef.current.getBoundingClientRect();
      const nx = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
      const ny = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
      faceDrawStartRef.current = { x: nx, y: ny, rect };
      setFaceDraftBox({ x1: nx, y1: ny, x2: nx, y2: ny });
      return;
    }
    if (zoom > 1 || is360) {
      panDragRef.current = {
        sx: e.clientX,
        sy: e.clientY,
        px: is360 ? panoOffset.x : pan.x,
        py: is360 ? panoOffset.y : pan.y,
      };
    }
  };
  const onStagePointerMove = (e: React.PointerEvent) => {
    if (faceDrawStartRef.current) {
      const { x, y, rect } = faceDrawStartRef.current;
      const nx = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
      const ny = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
      setFaceDraftBox({ x1: Math.min(x, nx), y1: Math.min(y, ny), x2: Math.max(x, nx), y2: Math.max(y, ny) });
      return;
    }
    if (!panDragRef.current) return;
    const dx = e.clientX - panDragRef.current.sx;
    const dy = e.clientY - panDragRef.current.sy;
    if (is360) {
      setPanoOffset({
        x: Math.max(0, Math.min(100, panDragRef.current.px - dx * 0.12)),
        y: Math.max(0, Math.min(100, panDragRef.current.py - dy * 0.12)),
      });
    } else if (zoom > 1) {
      setPan({ x: panDragRef.current.px + dx, y: panDragRef.current.py + dy });
    }
  };
  const onStagePointerUp = () => {
    faceDrawStartRef.current = null;
    panDragRef.current = null;
  };

  const onWheel = (e: React.WheelEvent) => {
    if (isVideo || showEditor) return;
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.18 : 0.85;
    setZoom((z) => {
      const next = Math.max(1, Math.min(8, z * factor));
      if (next === 1) setPan({ x: 0, y: 0 });
      return next;
    });
  };

  const saveInspectorMeta = () => {
    if (!asset) return;
    actions.updateAssets.mutate(
      { itemIds: [asset.itemId], description: descDraft, rating: ratingDraft, lockedToken },
      { onSuccess: () => notify("Metadata saved") },
    );
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Photo lightbox"
      className="fixed inset-0 z-50 flex flex-col bg-black/95 text-white select-none"
    >
      {/* Top Action Bar */}
      <header className="flex h-14 shrink-0 items-center justify-between gap-2 border-b border-white/10 px-3">
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={safeClose}
            aria-label="Close"
            className="flex size-9 items-center justify-center rounded-full hover:bg-white/10"
          >
            <Icon name="close" size={20} />
          </button>
          <span className="text-xs text-white/60">
            {index + 1} / {itemIds.length}
          </span>
          {asset?.originalFileName && (
            <span className="hidden max-w-xs truncate text-xs text-white/80 sm:inline">
              {asset.originalFileName}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1">
          {hasMotion && (
            <button
              type="button"
              onClick={() => setPlayingMotion((v) => !v)}
              className={`rounded-full px-2.5 py-1 text-xs font-semibold ${playingMotion ? "bg-accent text-white" : "bg-white/10 hover:bg-white/20"}`}
            >
              {playingMotion ? "Stop Live" : "LIVE"}
            </button>
          )}
          {!isVideo && (
            <>
              <button
                type="button"
                title="Zoom (Z)"
                onClick={() =>
                  setZoom((z) => {
                    const next = z > 1 ? 1 : 2.5;
                    if (next === 1) setPan({ x: 0, y: 0 });
                    return next;
                  })
                }
                className={`rounded-full px-2 py-1 text-xs ${zoom > 1 ? "bg-accent text-white" : "hover:bg-white/10"}`}
              >
                {zoom > 1 ? `${zoom.toFixed(1)}×` : "Zoom"}
              </button>
              <button
                type="button"
                title="Show / draw faces"
                onClick={() => setShowFaces((v) => !v)}
                className={`rounded-full px-2.5 py-1 text-xs ${showFaces ? "bg-accent text-white" : "hover:bg-white/10"}`}
              >
                Faces
              </button>
              {(asset?.ocrBoxes?.length ?? 0) > 0 && (
                <button
                  type="button"
                  onClick={() => setShowLiveText((v) => !v)}
                  className={`rounded-full px-2.5 py-1 text-xs ${showLiveText ? "bg-accent text-white" : "hover:bg-white/10"}`}
                >
                  Text
                </button>
              )}
              <button
                type="button"
                title="Copy to clipboard (⌘C)"
                onClick={() => void copyImageToClipboard()}
                className="rounded-full px-2.5 py-1 text-xs hover:bg-white/10"
              >
                Copy
              </button>
              <button
                type="button"
                title="Edit (E)"
                onClick={() => setShowEditor((v) => !v)}
                className={`rounded-full px-2.5 py-1 text-xs ${showEditor ? "bg-accent text-white" : "hover:bg-white/10"}`}
              >
                Edit
              </button>
            </>
          )}
          <button
            type="button"
            title="Find visually similar"
            onClick={() => setPanel((p) => (p === "similar" ? "none" : "similar"))}
            className={`rounded-full px-2.5 py-1 text-xs ${panel === "similar" ? "bg-accent text-white" : "hover:bg-white/10"}`}
          >
            Similar
          </button>
          {activeAlbumId && (
            <button
              type="button"
              title="Comments & Likes"
              onClick={() => setPanel((p) => (p === "activity" ? "none" : "activity"))}
              className={`rounded-full px-2.5 py-1 text-xs ${panel === "activity" ? "bg-accent text-white" : "hover:bg-white/10"}`}
            >
              Activity
            </button>
          )}
          {onLaunchSlideshow && (
            <button
              type="button"
              title="Slideshow"
              onClick={() => onLaunchSlideshow(index)}
              className="rounded-full px-2.5 py-1 text-xs hover:bg-white/10"
            >
              Play
            </button>
          )}
          {asset && (
            <button
              type="button"
              title="Favorite (F)"
              onClick={() =>
                actions.updateAssets.mutate({
                  itemIds: [asset.itemId],
                  setFavorite: true,
                  favorite: !asset.favorite,
                  lockedToken,
                })
              }
              className="flex size-9 items-center justify-center rounded-full hover:bg-white/10"
            >
              <Icon name="favorite" size={18} fill={asset.favorite} className={asset.favorite ? "text-rose-400" : ""} />
            </button>
          )}
          {asset && (
            <button
              type="button"
              title="Share"
              onClick={() => setShowShareModal(true)}
              className="flex size-9 items-center justify-center rounded-full hover:bg-white/10"
            >
              <Icon name="share" size={18} />
            </button>
          )}
          {asset && (
            <a
              href={photoMediaUrl(server, asset.originalUrl)}
              download={asset.originalFileName}
              title="Download original"
              onClick={(e) => {
                const url = photoMediaUrl(server, asset.originalUrl);
                if (needsPhotoAuthHeaders(url)) {
                  e.preventDefault();
                  void downloadPhotoMedia(url, asset.originalFileName, server, lockedToken).catch(() =>
                    notify("Download failed"),
                  );
                }
              }}
              className="flex size-9 items-center justify-center rounded-full hover:bg-white/10"
            >
              <Icon name="downloads" size={18} />
            </a>
          )}
          <button
            type="button"
            title="Info (I)"
            onClick={() => setPanel((p) => (p === "info" ? "none" : "info"))}
            className={`flex size-9 items-center justify-center rounded-full ${panel === "info" ? "bg-accent text-white" : "hover:bg-white/10"}`}
          >
            <Icon name="info" size={18} />
          </button>
          {asset && (
            <button
              type="button"
              title="Trash (Del)"
              onClick={() => actions.trashAssets.mutate([asset.itemId], { onSuccess: safeClose })}
              className="flex size-9 items-center justify-center rounded-full text-rose-300 hover:bg-rose-500/20"
            >
              <Icon name="trash" size={18} />
            </button>
          )}
        </div>
      </header>

      {/* Main Content Area */}
      <div className="relative flex min-h-0 flex-1 overflow-hidden">
        {/* Stage */}
        <div
          ref={cropStageRef}
          className="relative flex flex-1 items-center justify-center overflow-hidden"
          onWheel={onWheel}
          onPointerDown={onStagePointerDown}
          onPointerMove={onStagePointerMove}
          onPointerUp={onStagePointerUp}
        >
          {/* Prev / Next arrows */}
          {index > 0 && (
            <button
              type="button"
              onClick={() => setIndex((i) => Math.max(0, i - 1))}
              aria-label="Previous"
              className="absolute left-3 z-20 flex size-11 items-center justify-center rounded-full bg-black/50 hover:bg-black/80"
            >
              <Icon name="back" size={22} />
            </button>
          )}
          {index < itemIds.length - 1 && (
            <button
              type="button"
              onClick={() => setIndex((i) => Math.min(itemIds.length - 1, i + 1))}
              aria-label="Next"
              className="absolute right-3 z-20 flex size-11 items-center justify-center rounded-full bg-black/50 hover:bg-black/80"
            >
              <Icon name="forward" size={22} />
            </button>
          )}

          {isVideo && is360 ? (
            <Panorama360Viewer
              src={videoSrc}
              fallbackUrl={videoFallbackUrl}
              isVideo
              server={server}
              lockedToken={lockedToken}
              poster={asset ? photoMediaUrl(server, asset.previewUrl || asset.thumbUrl) : undefined}
            />
          ) : isVideo ? (
            <div className="relative flex max-h-full max-w-full flex-col items-center">
              <video
                ref={videoRef}
                controls
                autoPlay
                playsInline
                poster={asset ? photoMediaUrl(server, asset.previewUrl || asset.thumbUrl) : undefined}
                className="max-h-[calc(100vh-11rem)] max-w-full rounded-lg"
              />
              <div className="mt-2 flex items-center gap-1.5 rounded-full bg-black/70 px-3 py-1 text-[11px] text-white/80">
                <span>HLS Adaptive</span>
                <span>·</span>
                {[0.5, 1, 1.5, 2].map((spd) => (
                  <button
                    key={spd}
                    type="button"
                    onClick={() => {
                      setVideoSpeed(spd);
                      if (videoRef.current) videoRef.current.playbackRate = spd;
                    }}
                    className={`rounded-full px-1.5 py-0.5 ${videoSpeed === spd ? "bg-accent text-white" : "hover:bg-white/15"}`}
                  >
                    {spd}×
                  </button>
                ))}
              </div>
            </div>
          ) : playingMotion && asset?.motionUrl ? (
            <PhotoHlsVideo
              src={photoMediaUrl(server, asset.motionUrl)}
              server={server}
              lockedToken={lockedToken}
              autoPlay
              controls={false}
              loop
              playsInline
              className="max-h-full max-w-full rounded-lg"
            />
          ) : is360 ? (
            <Panorama360Viewer src={imageSrc} server={server} lockedToken={lockedToken} />
          ) : (
            <>
              <div
                className="relative inline-flex max-h-full max-w-full items-center justify-center"
                style={{
                  transform: showEditor
                    ? `scaleY(${mirrorH ? -1 : 1}) scaleX(${mirrorV ? -1 : 1}) rotate(${rotateAngle}deg)`
                    : `translate(${pan.x}px, ${pan.y}px) scale(${zoom})`,
                  transition: showEditor || panDragRef.current || cropDragRef.current ? "none" : "transform 160ms ease-out",
                  cursor: drawingFace ? "crosshair" : zoom > 1 ? "grab" : "default",
                }}
              >
                <img
                  ref={imgRef}
                  src={imageSrc}
                  alt={asset?.originalFileName ?? ""}
                  draggable={false}
                  onLoad={measureCropRect}
                  className="max-h-[calc(100vh-11rem)] max-w-[calc(100vw-4rem)] object-contain"
                />

                {/* SVG Face Bounding Boxes + Drawn Manual Face Box */}
                {(showFaces || drawingFace) && !showEditor && (
                  <div className="pointer-events-none absolute inset-0">
                    {(asset?.faces ?? []).map((f) => (
                      <div
                        key={f.id}
                        style={{
                          left: `${f.x1 * 100}%`,
                          top: `${f.y1 * 100}%`,
                          width: `${(f.x2 - f.x1) * 100}%`,
                          height: `${(f.y2 - f.y1) * 100}%`,
                        }}
                        className="pointer-events-auto absolute rounded-md border-2 border-accent shadow"
                      >
                        <span className="absolute -bottom-5 left-0 whitespace-nowrap rounded bg-black/80 px-1.5 py-0.5 text-[10px] font-medium text-white">
                          {f.personName || "Unknown"}
                          {f.ageLabel ? ` · ${f.ageLabel}` : ""}
                        </span>
                      </div>
                    ))}
                    {faceDraftBox && (
                      <div
                        style={{
                          left: `${faceDraftBox.x1 * 100}%`,
                          top: `${faceDraftBox.y1 * 100}%`,
                          width: `${(faceDraftBox.x2 - faceDraftBox.x1) * 100}%`,
                          height: `${(faceDraftBox.y2 - faceDraftBox.y1) * 100}%`,
                        }}
                        className="absolute rounded-md border-2 border-dashed border-amber-400 bg-amber-400/15"
                      />
                    )}
                  </div>
                )}

                {/* OCR Live Text Selectable Overlay */}
                {showLiveText && !showEditor && (
                  <div className="absolute inset-0">
                    {(asset?.ocrBoxes ?? []).map((o) => {
                      const left = Math.min(o.x1, o.x4) * 100;
                      const top = Math.min(o.y1, o.y2) * 100;
                      const width = (Math.max(o.x2, o.x3) - Math.min(o.x1, o.x4)) * 100;
                      const height = (Math.max(o.y3, o.y4) - Math.min(o.y1, o.y2)) * 100;
                      return (
                        <div
                          key={o.id}
                          style={{ left: `${left}%`, top: `${top}%`, width: `${width}%`, height: `${height}%` }}
                          onClick={() => {
                            void navigator.clipboard.writeText(o.text);
                            notify(`Copied "${o.text}"`);
                          }}
                          title="Click to copy text"
                          className="absolute flex cursor-text items-center justify-center rounded bg-amber-400/25 px-1 text-[11px] font-medium text-white ring-1 ring-amber-300/70 select-text"
                        >
                          {o.text}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>

              {/* Interactive Draggable 8-Handle Crop Box Overlay (outside CSS transform so post-rotation/mirror axes align 1:1 with backend) */}
              {showEditor && cropRect && (
                <div
                  className="pointer-events-none absolute z-10 overflow-hidden"
                  style={{
                    left: cropRect.left,
                    top: cropRect.top,
                    width: cropRect.width,
                    height: cropRect.height,
                  }}
                >
                  <div
                    onPointerDown={(e) => startCropDrag("move", e)}
                    onPointerMove={moveCropDrag}
                    onPointerUp={endCropDrag}
                    style={{
                      left: `${cropBox.x * 100}%`,
                      top: `${cropBox.y * 100}%`,
                      width: `${cropBox.w * 100}%`,
                      height: `${cropBox.h * 100}%`,
                      boxShadow: "0 0 0 9999px rgba(0,0,0,0.55)",
                    }}
                    className="pointer-events-auto absolute cursor-move border-2 border-white"
                  >
                    {/* Rule-of-thirds guides */}
                    <div className="pointer-events-none absolute inset-0 grid grid-cols-3 grid-rows-3">
                      {Array.from({ length: 9 }).map((_, idx) => (
                        <div key={idx} className="border border-white/25" />
                      ))}
                    </div>
                    {/* 8 resize handles */}
                    {(
                      [
                        ["nw", "-top-1.5 -left-1.5 cursor-nwse-resize"],
                        ["n", "-top-1.5 left-1/2 -translate-x-1/2 cursor-ns-resize"],
                        ["ne", "-top-1.5 -right-1.5 cursor-nesw-resize"],
                        ["e", "top-1/2 -right-1.5 -translate-y-1/2 cursor-ew-resize"],
                        ["se", "-bottom-1.5 -right-1.5 cursor-nwse-resize"],
                        ["s", "-bottom-1.5 left-1/2 -translate-x-1/2 cursor-ns-resize"],
                        ["sw", "-bottom-1.5 -left-1.5 cursor-nesw-resize"],
                        ["w", "top-1/2 -left-1.5 -translate-y-1/2 cursor-ew-resize"],
                      ] as const
                    ).map(([dir, cls]) => (
                      <div
                        key={dir}
                        onPointerDown={(e) => startCropDrag(dir, e)}
                        onPointerMove={moveCropDrag}
                        onPointerUp={endCropDrag}
                        className={`absolute size-3 rounded-sm border border-black/60 bg-white ${cls}`}
                      />
                    ))}
                  </div>
                </div>
              )}
            </>
          )}

          {/* Manual Face Drawing Action Pill */}
          {showFaces && !showEditor && asset && (
            <div className="absolute top-3 left-1/2 z-20 flex -translate-x-1/2 items-center gap-2 rounded-full border border-white/15 bg-zinc-900/90 px-3 py-1.5 text-xs backdrop-blur-md">
              <button
                type="button"
                onClick={() => {
                  setDrawingFace((v) => !v);
                  setFaceDraftBox(null);
                }}
                className={`rounded-full px-2.5 py-0.5 font-medium ${drawingFace ? "bg-amber-500 text-black" : "bg-white/10 hover:bg-white/20"}`}
              >
                {drawingFace ? "Drag on photo to draw box" : "+ Draw Face Box"}
              </button>
              {faceDraftBox && faceDraftBox.x2 - faceDraftBox.x1 > 0.02 && (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (!newFaceName.trim()) return;
                    actions.createManualFace.mutate(
                      {
                        itemId: asset.itemId,
                        newPersonName: newFaceName.trim(),
                        x1: faceDraftBox.x1,
                        y1: faceDraftBox.y1,
                        x2: faceDraftBox.x2,
                        y2: faceDraftBox.y2,
                      },
                      {
                        onSuccess: () => {
                          setNewFaceName("");
                          setFaceDraftBox(null);
                          setDrawingFace(false);
                          notify("Face tagged");
                        },
                      },
                    );
                  }}
                  className="flex items-center gap-1.5"
                >
                  <input
                    list="mavio-people-names"
                    value={newFaceName}
                    onChange={(e) => setNewFaceName(e.target.value)}
                    placeholder="Person name..."
                    className="w-36 rounded-full border border-white/20 bg-black/50 px-2.5 py-0.5 text-xs text-white outline-none"
                    autoFocus
                  />
                  <datalist id="mavio-people-names">
                    {allPeople.filter((p) => p.name).map((p) => (
                      <option key={p.id} value={p.name} />
                    ))}
                  </datalist>
                  <button type="submit" className="rounded-full bg-accent px-2.5 py-0.5 font-medium text-white">
                    Tag
                  </button>
                </form>
              )}
            </div>
          )}

          {/* Bottom Editor Toolbar */}
          {showEditor && asset && (
            <div className="absolute bottom-4 left-1/2 z-20 flex -translate-x-1/2 flex-wrap items-center gap-2 rounded-2xl border border-white/15 bg-zinc-900/95 px-4 py-2.5 text-xs shadow-level3 backdrop-blur-xl">
              <div className="flex items-center gap-1">
                {(["free", "1:1", "4:3", "3:2", "16:9", "9:16"] as CropPreset[]).map((pr) => (
                  <button
                    key={pr}
                    type="button"
                    onClick={() => applyCropPreset(pr)}
                    className={`rounded-lg px-2 py-1 ${cropPreset === pr ? "bg-accent text-white" : "bg-white/10 hover:bg-white/20"}`}
                  >
                    {pr}
                  </button>
                ))}
              </div>
              <div className="h-4 w-px bg-white/15" />
              <button
                type="button"
                onClick={() => {
                  setRotateAngle((a) => (a + 270) % 360);
                  setEditorDirty(true);
                }}
                className="rounded-lg bg-white/10 px-2 py-1 hover:bg-white/20"
              >
                ↺ 90°
              </button>
              <button
                type="button"
                onClick={() => {
                  setRotateAngle((a) => (a + 90) % 360);
                  setEditorDirty(true);
                }}
                className="rounded-lg bg-white/10 px-2 py-1 hover:bg-white/20"
              >
                ↻ 90°
              </button>
              <button
                type="button"
                onClick={() => {
                  setMirrorH((v) => !v);
                  setEditorDirty(true);
                }}
                className={`rounded-lg px-2 py-1 ${mirrorH ? "bg-accent text-white" : "bg-white/10"}`}
              >
                Flip H
              </button>
              <button
                type="button"
                onClick={() => {
                  setMirrorV((v) => !v);
                  setEditorDirty(true);
                }}
                className={`rounded-lg px-2 py-1 ${mirrorV ? "bg-accent text-white" : "bg-white/10"}`}
              >
                Flip V
              </button>
              <div className="h-4 w-px bg-white/15" />
              {asset.isEdited && (
                <button
                  type="button"
                  onClick={() =>
                    actions.setAssetEdits.mutate(
                      { itemId: asset.itemId, edits: [] },
                      {
                        onSuccess: () => {
                          setShowEditor(false);
                          setEditorDirty(false);
                          notify("Reverted to original");
                        },
                      },
                    )
                  }
                  className="rounded-lg bg-rose-500/20 px-2.5 py-1 text-rose-200 hover:bg-rose-500/30"
                >
                  Revert
                </button>
              )}
              <button
                type="button"
                onClick={applyEdits}
                disabled={actions.setAssetEdits.isPending}
                className="rounded-lg bg-accent px-3 py-1 font-semibold text-white hover:opacity-90"
              >
                Save Edits
              </button>
            </div>
          )}

          {/* Bottom Stack Filmstrip */}
          {!showEditor && stackMembers.length > 1 && asset?.stackId && (
            <div className="absolute bottom-3 left-1/2 z-20 flex -translate-x-1/2 items-center gap-2 rounded-2xl border border-white/15 bg-zinc-900/90 px-3 py-2 backdrop-blur-xl">
              <span className="text-[11px] font-semibold text-white/70">Stack ({stackMembers.length})</span>
              {stackMembers.map((m) => (
                <button
                  key={m.itemId}
                  type="button"
                  onClick={() => setOverrideItemId(m.itemId)}
                  className={`size-11 overflow-hidden rounded-lg ring-2 transition ${
                    m.itemId === asset.itemId ? "ring-accent scale-105" : "ring-transparent opacity-70 hover:opacity-100"
                  }`}
                >
                  <img src={photoMediaUrl(server, m.thumbUrl)} alt="" className="h-full w-full object-cover" />
                </button>
              ))}
              <button
                type="button"
                onClick={() =>
                  actions.updateStack.mutate(
                    { stackId: asset.stackId, primaryItemId: asset.itemId },
                    { onSuccess: () => notify("Set as stack cover") },
                  )
                }
                className="rounded-lg bg-white/10 px-2 py-1 text-[11px] hover:bg-white/20"
              >
                Make Cover
              </button>
              <button
                type="button"
                onClick={() =>
                  actions.removeStackAsset.mutate(
                    { stackId: asset.stackId, itemId: asset.itemId },
                    { onSuccess: () => notify("Removed from stack") },
                  )
                }
                className="rounded-lg bg-white/10 px-2 py-1 text-[11px] hover:bg-white/20"
              >
                Detach
              </button>
              <button
                type="button"
                onClick={() => actions.unstack.mutate(asset.stackId, { onSuccess: () => notify("Unstacked") })}
                className="rounded-lg bg-rose-500/20 px-2 py-1 text-[11px] text-rose-200 hover:bg-rose-500/30"
              >
                Unstack
              </button>
            </div>
          )}

          {toast && (
            <div className="pointer-events-none absolute top-4 right-4 z-30 rounded-xl bg-zinc-800/95 px-3 py-1.5 text-xs font-medium text-white shadow-lg">
              {toast}
            </div>
          )}
        </div>

        {/* Right Side Panel: Info / Activity / Similar */}
        {panel === "info" && asset && (
          <aside className="flex w-84 shrink-0 flex-col gap-4 overflow-y-auto border-l border-white/10 bg-zinc-950/95 p-4 text-sm">
            <div className="flex items-center justify-between">
              <h2 className="type-headline">{t("photos.info")}</h2>
              <button type="button" onClick={() => setPanel("none")} className="rounded-lg p-1 hover:bg-white/10">
                <Icon name="close" size={16} />
              </button>
            </div>

            {/* Description & Rating */}
            <div className="flex flex-col gap-2">
              <textarea
                value={descDraft}
                onChange={(e) => setDescDraft(e.target.value)}
                placeholder="Add a caption or description..."
                rows={2}
                className="w-full rounded-xl border border-white/15 bg-white/5 px-3 py-2 text-xs text-white outline-none focus:border-accent"
              />
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-0.5">
                  {[1, 2, 3, 4, 5].map((star) => (
                    <button
                      key={star}
                      type="button"
                      onClick={() => setRatingDraft(star === ratingDraft ? 0 : star)}
                      className="p-0.5"
                    >
                      <Icon
                        name="rating"
                        fill={star <= ratingDraft}
                        size={16}
                        className={star <= ratingDraft ? "text-amber-400" : "text-white/30"}
                      />
                    </button>
                  ))}
                </div>
                <Button variant="secondary" onClick={saveInspectorMeta} disabled={actions.updateAssets.isPending}>
                  Save
                </Button>
              </div>
            </div>

            {/* Hierarchical Tags */}
            <div className="flex flex-col gap-2 border-t border-white/10 pt-3 text-xs">
              <div className="font-semibold text-white">Tags</div>
              <div className="flex flex-wrap gap-1.5">
                {(asset.photoTags ?? []).map((tg) => (
                  <span
                    key={tg.id}
                    className="inline-flex items-center gap-1 rounded-full bg-white/10 px-2.5 py-0.5 text-[11px]"
                  >
                    <span>#{tg.value}</span>
                    <button
                      type="button"
                      onClick={() => actions.untagAssets.mutate({ tagId: tg.id, itemIds: [asset.itemId] })}
                      className="text-white/60 hover:text-white"
                    >
                      ×
                    </button>
                  </span>
                ))}
              </div>
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  const val = newTagValue.trim();
                  if (!val) return;
                  const created = await actions.createTag.mutateAsync({ value: val });
                  if (created.tag?.id) {
                    await actions.tagAssets.mutateAsync({ tagId: created.tag.id, itemIds: [asset.itemId] });
                  }
                  setNewTagValue("");
                }}
                className="flex gap-1.5"
              >
                <input
                  list="mavio-photo-tags"
                  value={newTagValue}
                  onChange={(e) => setNewTagValue(e.target.value)}
                  placeholder="Add tag (e.g. Travel/Japan)"
                  className="min-w-0 flex-1 rounded-lg border border-white/15 bg-white/5 px-2.5 py-1 text-xs text-white outline-none"
                />
                <datalist id="mavio-photo-tags">
                  {allTags.map((tg) => (
                    <option key={tg.id} value={tg.value} />
                  ))}
                </datalist>
                <button type="submit" className="rounded-lg bg-accent px-2.5 py-1 text-xs font-medium text-white">
                  Add
                </button>
              </form>
            </div>

            {/* Capture Time & File Details */}
            <div className="flex flex-col gap-1.5 border-t border-white/10 pt-3 text-xs text-white/80">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-white">Details</span>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      if (asset.takenAt) {
                        const d = new Date(Number(asset.takenAt.seconds) * 1000);
                        setExactDateDraft(d.toISOString().slice(0, 16));
                      }
                      setExactTzDraft(asset.exif?.timeZone ?? "");
                      setShowExactDate((v) => !v);
                    }}
                    className="text-accent-text hover:underline"
                  >
                    Set Date
                  </button>
                  <button
                    type="button"
                    onClick={() => setShowShiftDate(true)}
                    className="text-accent-text hover:underline"
                  >
                    Shift TZ
                  </button>
                </div>
              </div>
              {showExactDate && (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (!exactDateDraft) return;
                    actions.updateAssets.mutate(
                      {
                        itemIds: [asset.itemId],
                        takenAt: new Date(exactDateDraft),
                        timeZone: exactTzDraft || undefined,
                        lockedToken,
                      },
                      {
                        onSuccess: () => {
                          setShowExactDate(false);
                          notify("Date updated");
                        },
                      },
                    );
                  }}
                  className="my-1 flex flex-col gap-1.5 rounded-lg bg-white/10 p-2"
                >
                  <input
                    type="datetime-local"
                    value={exactDateDraft}
                    onChange={(e) => setExactDateDraft(e.target.value)}
                    className="rounded border border-white/15 bg-black/40 px-2 py-1 text-xs text-white"
                  />
                  <input
                    value={exactTzDraft}
                    onChange={(e) => setExactTzDraft(e.target.value)}
                    placeholder="IANA TZ (e.g. Asia/Shanghai)"
                    className="rounded border border-white/15 bg-black/40 px-2 py-1 text-xs text-white"
                  />
                  <div className="flex justify-end gap-1.5">
                    <button type="button" onClick={() => setShowExactDate(false)} className="rounded bg-white/10 px-2 py-0.5">
                      Cancel
                    </button>
                    <button type="submit" className="rounded bg-accent px-2 py-0.5 font-medium text-white">
                      Save
                    </button>
                  </div>
                </form>
              )}
              <div className="break-all">{asset.originalFileName}</div>
              <div>
                {asset.width} × {asset.height} · {formatPhotoBytes(asset.fileSize)}
              </div>
              {asset.takenAt && (
                <div>
                  {new Date(Number(asset.takenAt.seconds) * 1000).toLocaleString()}
                  {asset.exif?.timeZone ? ` (${asset.exif.timeZone})` : ""}
                </div>
              )}
              {asset.isOffline && <div className="text-amber-300">File offline on disk</div>}
            </div>

            {/* EXIF Camera Card */}
            {asset.exif && (asset.exif.make || asset.exif.model || asset.exif.lensModel) && (
              <div className="flex flex-col gap-1 border-t border-white/10 pt-3 text-xs text-white/80">
                <div className="font-semibold text-white">Camera & EXIF</div>
                <div>{[asset.exif.make, asset.exif.model].filter(Boolean).join(" ")}</div>
                {asset.exif.lensModel && <div className="text-white/60">{asset.exif.lensModel}</div>}
                <div className="flex flex-wrap gap-2 text-white/70">
                  {asset.exif.focalLength > 0 && <span>{asset.exif.focalLength.toFixed(0)} mm</span>}
                  {asset.exif.fNumber > 0 && <span>ƒ/{asset.exif.fNumber}</span>}
                  {asset.exif.exposureTime && <span>{asset.exif.exposureTime}s</span>}
                  {asset.exif.iso > 0 && <span>ISO {asset.exif.iso}</span>}
                  {asset.exif.fps > 0 && <span>{asset.exif.fps.toFixed(1)} fps</span>}
                  {asset.exif.bitsPerSample > 0 && <span>{asset.exif.bitsPerSample}-bit</span>}
                  {asset.exif.isHdr && <span className="rounded bg-amber-400/20 px-1 text-amber-300">HDR</span>}
                </div>
              </div>
            )}

            {/* Derived & Companion Files (G-15) */}
            {assetFiles.length > 0 && (
              <div className="flex flex-col gap-1.5 border-t border-white/10 pt-3 text-xs">
                <div className="font-semibold text-white">Derived Files ({assetFiles.length})</div>
                {assetFiles.map((f) => (
                  <div key={f.kind} className="flex items-center justify-between gap-2 rounded-lg bg-white/10 px-2.5 py-1.5">
                    <div className="min-w-0">
                      <div className="truncate font-medium text-white">{f.kind}</div>
                      <div className="text-[10px] text-white/60">{formatPhotoBytes(f.sizeBytes)}</div>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <a
                        href={photoMediaUrl(server, f.downloadUrl)}
                        download={f.filename}
                        onClick={(e) => {
                          const url = photoMediaUrl(server, f.downloadUrl);
                          if (needsPhotoAuthHeaders(url)) {
                            e.preventDefault();
                            void downloadPhotoMedia(url, f.filename, server, lockedToken).catch(() =>
                              notify(`Failed to download ${f.kind}`),
                            );
                          }
                        }}
                        className="rounded bg-white/15 px-2 py-0.5 text-[11px] hover:bg-white/25"
                      >
                        Get
                      </a>
                      <button
                        type="button"
                        onClick={() =>
                          actions.deleteAssetFile.mutate(
                            { itemId: asset.itemId, kind: f.kind, lockedToken },
                            { onSuccess: () => notify(`Deleted ${f.kind}`) },
                          )
                        }
                        className="rounded bg-rose-500/20 px-2 py-0.5 text-[11px] text-rose-300 hover:bg-rose-500/35"
                      >
                        Del
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}

            {/* Embedded MiniMap & Location Picker */}
            <div className="flex flex-col gap-2 border-t border-white/10 pt-3 text-xs text-white/80">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-white">Location</span>
                <button
                  type="button"
                  onClick={() => setShowLocationPicker(true)}
                  className="text-accent-text hover:underline"
                >
                  {asset.exif?.hasCoords ? "Edit on Map" : "+ Set Location"}
                </button>
              </div>
              {asset.exif?.hasCoords && (
                <>
                  <MiniMapWidget
                    latitude={asset.exif.latitude}
                    longitude={asset.exif.longitude}
                    onClick={() => setShowLocationPicker(true)}
                  />
                  <div>{[asset.exif.city, asset.exif.state, asset.exif.country].filter(Boolean).join(", ")}</div>
                  <div className="text-white/50">
                    {asset.exif.latitude.toFixed(5)}, {asset.exif.longitude.toFixed(5)}
                  </div>
                </>
              )}
            </div>

            {/* Faces */}
            <div className="flex flex-col gap-2 border-t border-white/10 pt-3 text-xs">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-white">{t("photos.people")} ({asset.faces.length})</span>
                <button
                  type="button"
                  onClick={() => {
                    setShowFaces(true);
                    setDrawingFace(true);
                  }}
                  className="text-accent-text hover:underline"
                >
                  + Draw Face
                </button>
              </div>
              {asset.faces.map((f) => (
                <div key={f.id} className="flex items-center justify-between gap-2 rounded-lg bg-white/10 px-2.5 py-1.5">
                  {renamingFaceId === f.id ? (
                    <form
                      className="flex flex-1 items-center gap-1"
                      onSubmit={(e) => {
                        e.preventDefault();
                        if (!renameFaceDraft.trim()) return;
                        actions.reassignFace.mutate(
                          { faceId: f.id, newPersonName: renameFaceDraft.trim() },
                          { onSuccess: () => setRenamingFaceId(null) },
                        );
                      }}
                    >
                      <input
                        value={renameFaceDraft}
                        onChange={(e) => setRenameFaceDraft(e.target.value)}
                        className="min-w-0 flex-1 rounded bg-black/50 px-1.5 py-0.5 text-xs text-white"
                        autoFocus
                      />
                      <button type="submit" className="text-accent-text">
                        Save
                      </button>
                    </form>
                  ) : (
                    <span className="truncate">
                      {f.personName || "Unknown"}
                      {f.ageLabel && <span className="ml-1 text-amber-300">· {f.ageLabel}</span>}
                    </span>
                  )}
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => {
                        setRenamingFaceId(f.id);
                        setRenameFaceDraft(f.personName || "");
                      }}
                      className="text-white/70 hover:text-white"
                    >
                      Edit
                    </button>
                    <button
                      type="button"
                      onClick={() => actions.deleteFace.mutate(f.id)}
                      className="text-rose-300 hover:text-rose-200"
                    >
                      ×
                    </button>
                  </div>
                </div>
              ))}
            </div>

            {/* Per-Asset Actions & Pipeline Jobs */}
            <div className="flex flex-col gap-1.5 border-t border-white/10 pt-3 text-xs">
              <div className="font-semibold text-white">Actions & Maintenance</div>
              <div className="grid grid-cols-2 gap-1.5">
                <button
                  type="button"
                  onClick={() =>
                    actions.updateAssets.mutate(
                      {
                        itemIds: [asset.itemId],
                        visibility:
                          asset.visibility === PhotoVisibility.ARCHIVE
                            ? PhotoVisibility.TIMELINE
                            : PhotoVisibility.ARCHIVE,
                        lockedToken,
                      },
                      { onSuccess: () => notify("Updated archive state") },
                    )
                  }
                  className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                >
                  {asset.visibility === PhotoVisibility.ARCHIVE ? "Unarchive" : "Archive"}
                </button>
                <button
                  type="button"
                  onClick={() =>
                    actions.updateAssets.mutate(
                      {
                        itemIds: [asset.itemId],
                        visibility:
                          asset.visibility === PhotoVisibility.LOCKED
                            ? PhotoVisibility.TIMELINE
                            : PhotoVisibility.LOCKED,
                        lockedToken,
                      },
                      {
                        onSuccess: () =>
                          notify(
                            asset.visibility === PhotoVisibility.LOCKED
                              ? "Moved out of Locked Vault"
                              : "Moved to Locked Vault",
                          ),
                      },
                    )
                  }
                  className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                >
                  {asset.visibility === PhotoVisibility.LOCKED ? "Move out of Vault" : "Move to Vault"}
                </button>
                {asset.isEdited && (
                  <a
                    href={photoMediaUrl(server, asset.fullsizeUrl || asset.previewUrl)}
                    download={`edited_${asset.originalFileName}.webp`}
                    onClick={(e) => {
                      const url = photoMediaUrl(server, asset.fullsizeUrl || asset.previewUrl);
                      if (needsPhotoAuthHeaders(url)) {
                        e.preventDefault();
                        void downloadPhotoMedia(
                          url,
                          `edited_${asset.originalFileName}.webp`,
                          server,
                          lockedToken,
                        ).catch(() => notify("Download failed"));
                      }
                    }}
                    className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                  >
                    Download Edited
                  </a>
                )}
                <button
                  type="button"
                  onClick={() =>
                    actions.runAssetJobs.mutate(
                      { itemIds: [asset.itemId], jobKind: "regenerate_thumbnail" },
                      { onSuccess: () => notify("Thumbnails regenerated") },
                    )
                  }
                  className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                >
                  Regen Thumbs
                </button>
                <button
                  type="button"
                  onClick={() =>
                    actions.runAssetJobs.mutate(
                      { itemIds: [asset.itemId], jobKind: "refresh_metadata" },
                      { onSuccess: () => notify("Metadata refreshed") },
                    )
                  }
                  className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                >
                  Refresh EXIF
                </button>
                {asset.livePhotoVideoId && (
                  <button
                    type="button"
                    onClick={() =>
                      actions.updateAssets.mutate(
                        { itemIds: [asset.itemId], setLivePhotoVideoId: true, livePhotoVideoId: "", lockedToken },
                        { onSuccess: () => notify("Live Photo unlinked") },
                      )
                    }
                    className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                  >
                    Unlink Live Photo
                  </button>
                )}
                <button
                  type="button"
                  onClick={() =>
                    actions.runAssetJobs.mutate(
                      { itemIds: [asset.itemId], jobKind: "write_sidecar" },
                      { onSuccess: () => notify("XMP sidecar written") },
                    )
                  }
                  className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                >
                  Write XMP
                </button>
                <button
                  type="button"
                  onClick={() =>
                    actions.runAssetJobs.mutate(
                      { itemIds: [asset.itemId], jobKind: "refresh_faces" },
                      { onSuccess: () => notify("Visual analysis complete") },
                    )
                  }
                  className="rounded-lg bg-white/10 px-2 py-1.5 text-left hover:bg-white/20"
                >
                  Re-run ML
                </button>
              </div>
            </div>
          </aside>
        )}

        {/* Per-Photo Likes & Comments Drawer */}
        {panel === "activity" && activeAlbumId && asset && (
          <aside className="flex w-80 shrink-0 flex-col border-l border-white/10 bg-zinc-950/95 p-4 text-sm">
            <div className="mb-3 flex items-center justify-between">
              <h2 className="type-headline">Likes & Comments</h2>
              <button type="button" onClick={() => setPanel("none")} className="rounded-lg p-1 hover:bg-white/10">
                <Icon name="close" size={16} />
              </button>
            </div>
            <button
              type="button"
              onClick={() =>
                actions.addAlbumActivity.mutate({
                  albumId: activeAlbumId,
                  itemId: asset.itemId,
                  kind: PhotoActivityKind.LIKE,
                })
              }
              className="mb-3 flex items-center justify-center gap-1.5 rounded-xl bg-rose-500/20 py-2 text-xs font-semibold text-rose-200 hover:bg-rose-500/30"
            >
              <Icon name="favorite" size={14} fill /> Like this photo ({activities.filter((a) => a.kind === PhotoActivityKind.LIKE).length})
            </button>
            <div className="min-h-0 flex-1 space-y-2 overflow-y-auto">
              {activities
                .filter((a) => a.kind === PhotoActivityKind.COMMENT)
                .map((act) => (
                  <div key={act.id} className="rounded-xl bg-white/10 p-2.5 text-xs">
                    <div className="mb-1 flex items-center justify-between text-white/60">
                      <span className="font-semibold text-white">{act.userName}</span>
                      <button
                        type="button"
                        onClick={() => actions.deleteAlbumActivity.mutate({ albumId: activeAlbumId, activityId: act.id })}
                        className="hover:text-rose-300"
                      >
                        ×
                      </button>
                    </div>
                    <p className="text-white/90">{act.comment}</p>
                  </div>
                ))}
            </div>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (!commentDraft.trim()) return;
                actions.addAlbumActivity.mutate(
                  {
                    albumId: activeAlbumId,
                    itemId: asset.itemId,
                    kind: PhotoActivityKind.COMMENT,
                    comment: commentDraft.trim(),
                  },
                  { onSuccess: () => setCommentDraft("") },
                );
              }}
              className="mt-3 flex gap-1.5"
            >
              <input
                value={commentDraft}
                onChange={(e) => setCommentDraft(e.target.value)}
                placeholder="Write a comment..."
                className="min-w-0 flex-1 rounded-xl border border-white/15 bg-white/5 px-3 py-1.5 text-xs text-white outline-none"
              />
              <button type="submit" className="rounded-xl bg-accent px-3 py-1.5 text-xs font-medium text-white">
                Send
              </button>
            </form>
          </aside>
        )}

        {/* Find Visually Similar Photos Drawer */}
        {panel === "similar" && (
          <aside className="flex w-80 shrink-0 flex-col border-l border-white/10 bg-zinc-950/95 p-4 text-sm">
            <div className="mb-3 flex items-center justify-between">
              <h2 className="type-headline">Visually Similar</h2>
              <button type="button" onClick={() => setPanel("none")} className="rounded-lg p-1 hover:bg-white/10">
                <Icon name="close" size={16} />
              </button>
            </div>
            {(similar.data?.assets?.length ?? 0) === 0 ? (
              <p className="text-xs text-white/60">
                {similar.isLoading
                  ? "Searching similar photos..."
                  : "Enable the Photo Analysis plugin to find visually similar photos."}
              </p>
            ) : (
              <div className="grid grid-cols-2 gap-2 overflow-y-auto">
                {similar.data!.assets.map((sa, idx) => (
                  <button
                    key={sa.itemId}
                    type="button"
                    onClick={() => setOverrideItemId(sa.itemId)}
                    className="group relative aspect-square overflow-hidden rounded-lg bg-white/5"
                  >
                    <img src={photoMediaUrl(server, sa.thumbUrl)} alt="" className="h-full w-full object-cover" />
                    {similar.data!.scores[idx] !== undefined && (
                      <span className="absolute right-1 bottom-1 rounded bg-black/70 px-1 text-[10px]">
                        {Math.round(similar.data!.scores[idx]! * 100)}%
                      </span>
                    )}
                  </button>
                ))}
              </div>
            )}
          </aside>
        )}
      </div>

      {/* Modals launched from Lightbox */}
      {showShiftDate && asset && (
        <ShiftDateDialog
          open={showShiftDate}
          count={1}
          onClose={() => setShowShiftDate(false)}
          onSubmit={(deltaMinutes, timeZone) => {
            actions.shiftAssetsTakenAt.mutate(
              { itemIds: [asset.itemId], deltaMinutes, timeZone },
              {
                onSuccess: () => {
                  setShowShiftDate(false);
                  notify("Date updated");
                },
              },
            );
          }}
        />
      )}
      {showLocationPicker && asset && (
        <LocationPickerDialog
          open={showLocationPicker}
          server={server}
          initialLat={asset.exif?.hasCoords ? asset.exif.latitude : 35.6762}
          initialLon={asset.exif?.hasCoords ? asset.exif.longitude : 139.6503}
          onClose={() => setShowLocationPicker(false)}
          onConfirm={(lat, lon) => {
            actions.updateAssets.mutate(
              { itemIds: [asset.itemId], setCoords: true, latitude: lat, longitude: lon, lockedToken },
              {
                onSuccess: () => {
                  setShowLocationPicker(false);
                  notify("Location saved");
                },
              },
            );
          }}
        />
      )}
      {showShareModal && asset && (
        <SharedLinkDialog
          open={showShareModal}
          server={server}
          itemIds={[asset.itemId]}
          onClose={() => setShowShareModal(false)}
        />
      )}
    </div>
  );
}

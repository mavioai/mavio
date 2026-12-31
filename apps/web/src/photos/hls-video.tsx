// Unified authenticated HLS + direct media attachment helpers for Mavio Photos
// (P1-01 & P1-08): handles signed URLs, non-Safari hls.js playback, and
// Bearer / X-Mavio-Locked-Token headers for Locked Folder & API Key sessions.
import type { ServerEntry } from "@mavio/client-ts";
import Hls from "hls.js";
import { useEffect, useRef } from "react";

export function needsPhotoAuthHeaders(url: string): boolean {
  if (!url) return false;
  if (url.startsWith("blob:") || url.startsWith("data:")) return false;
  return !url.includes("/signed/");
}

export function buildPhotoAuthHeaders(
  server: ServerEntry | undefined,
  lockedToken?: string,
): Record<string, string> {
  const headers: Record<string, string> = {};
  if (server?.token) headers.Authorization = `Bearer ${server.token}`;
  if (lockedToken) headers["X-Mavio-Locked-Token"] = lockedToken;
  return headers;
}

/**
 * Fetches an authenticated image/media URL into a local ObjectURL when the URL
 * is not pre-signed (/signed/...). Returns the resolved URL and a revoke fn.
 */
export async function resolvePhotoMediaObjectUrl(
  src: string,
  server: ServerEntry | undefined,
  lockedToken: string | undefined,
  signal?: AbortSignal,
): Promise<{ url: string; revoke: () => void }> {
  if (!needsPhotoAuthHeaders(src)) {
    return { url: src, revoke: () => {} };
  }
  const resp = await fetch(src, {
    headers: buildPhotoAuthHeaders(server, lockedToken),
    signal,
  });
  if (!resp.ok) {
    throw new Error(`HTTP ${resp.status}`);
  }
  const blob = await resp.blob();
  const objUrl = URL.createObjectURL(blob);
  return { url: objUrl, revoke: () => URL.revokeObjectURL(objUrl) };
}

/**
 * Downloads a photo or derived file cleanly: streams directly when the URL is
 * pre-signed (/signed/...), or fetches with Authorization + X-Mavio-Locked-Token
 * headers into a Blob URL for Locked Folder / API Key sessions (R2-P2-01).
 */
export async function downloadPhotoMedia(
  src: string,
  filename: string,
  server: ServerEntry | undefined,
  lockedToken?: string,
): Promise<void> {
  if (!src) return;
  const trigger = (href: string) => {
    const a = document.createElement("a");
    a.href = href;
    a.download = filename || "download";
    document.body.appendChild(a);
    a.click();
    a.remove();
  };
  if (!needsPhotoAuthHeaders(src)) {
    trigger(src);
    return;
  }
  const { url, revoke } = await resolvePhotoMediaObjectUrl(src, server, lockedToken);
  trigger(url);
  setTimeout(revoke, 1000);
}

/**
 * Attaches an HLS (.m3u8) or direct video URL to an HTMLVideoElement, injecting
 * Authorization and X-Mavio-Locked-Token headers via hls.js xhrSetup (or
 * authenticated Blob fallback when MSE is unavailable) for Locked Folder / API
 * Key sessions.
 */
export function attachPhotoVideoSource(
  el: HTMLVideoElement,
  src: string,
  opts: {
    server?: ServerEntry;
    lockedToken?: string;
    fallbackUrl?: string;
    onManifestParsed?: () => void;
    onError?: (msg: string) => void;
  } = {},
): () => void {
  if (!src) return () => {};
  const requireHeaders = needsPhotoAuthHeaders(src);
  const isHls = src.includes(".m3u8");

  if (isHls && Hls.isSupported()) {
    const hls = new Hls({
      xhrSetup: requireHeaders
        ? (xhr) => {
            if (opts.server?.token) {
              xhr.setRequestHeader("Authorization", `Bearer ${opts.server.token}`);
            }
            if (opts.lockedToken) {
              xhr.setRequestHeader("X-Mavio-Locked-Token", opts.lockedToken);
            }
          }
        : undefined,
    });
    hls.loadSource(src);
    hls.attachMedia(el);
    if (opts.onManifestParsed) {
      hls.on(Hls.Events.MANIFEST_PARSED, opts.onManifestParsed);
    }
    if (opts.onError) {
      hls.on(Hls.Events.ERROR, (_, data) => {
        if (data.fatal) opts.onError?.(data.details || "HLS playback failed");
      });
    }
    return () => {
      hls.destroy();
    };
  }

  if (requireHeaders) {
    const ac = new AbortController();
    let revoke: (() => void) | null = null;
    const target = isHls && opts.fallbackUrl ? opts.fallbackUrl : src;
    void resolvePhotoMediaObjectUrl(target, opts.server, opts.lockedToken, ac.signal)
      .then((res) => {
        if (ac.signal.aborted) {
          res.revoke();
          return;
        }
        revoke = res.revoke;
        el.src = res.url;
        opts.onManifestParsed?.();
      })
      .catch((err) => {
        if (!ac.signal.aborted) {
          opts.onError?.(err instanceof Error ? err.message : "Failed to load video");
        }
      });
    return () => {
      ac.abort();
      revoke?.();
      el.removeAttribute("src");
    };
  }

  el.src = src;
  opts.onManifestParsed?.();
  return () => {
    el.removeAttribute("src");
  };
}

/**
 * Reusable HLS-capable video element for Memories, Slideshow, and galleries
 * so non-Safari browsers (Chrome/Firefox/Edge) play .m3u8 home videos reliably.
 */
export function PhotoHlsVideo({
  src,
  fallbackUrl,
  poster,
  server,
  lockedToken,
  autoPlay = true,
  controls = true,
  playsInline = true,
  loop = false,
  muted = false,
  onEnded,
  className,
}: {
  src: string;
  fallbackUrl?: string;
  poster?: string;
  server?: ServerEntry;
  lockedToken?: string;
  autoPlay?: boolean;
  controls?: boolean;
  playsInline?: boolean;
  loop?: boolean;
  muted?: boolean;
  onEnded?: () => void;
  className?: string;
}) {
  const ref = useRef<HTMLVideoElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el || !src) return;
    return attachPhotoVideoSource(el, src, {
      server,
      lockedToken,
      fallbackUrl,
      onManifestParsed: autoPlay
        ? () => {
            void el.play().catch(() => {});
          }
        : undefined,
    });
  }, [autoPlay, fallbackUrl, lockedToken, server, src]);

  return (
    <video
      ref={ref}
      poster={poster}
      autoPlay={autoPlay}
      controls={controls}
      playsInline={playsInline}
      loop={loop}
      muted={muted}
      onEnded={onEnded}
      className={className}
    />
  );
}

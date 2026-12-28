// In-memory decoded image cache & preloader for music covers.
// Keeps decoded HTMLImageElement instances resident in a bounded LRU so
// switching tracks (next/prev/swipe) renders the full-res 800px artwork on
// Frame 1 without ever flashing a blank placeholder.

const MAX_CACHED_COVERS = 48;

const loadedUrls = new Set<string>();
const imageLru = new Map<string, HTMLImageElement>();

function touchLru(url: string, img: HTMLImageElement) {
  if (imageLru.has(url)) {
    imageLru.delete(url);
  } else if (imageLru.size >= MAX_CACHED_COVERS) {
    const oldest = imageLru.keys().next().value;
    if (oldest) {
      imageLru.delete(oldest);
      loadedUrls.delete(oldest);
    }
  }
  imageLru.set(url, img);
}

/** Synchronously reports whether `url` is already decoded and ready for Frame-1 paint. */
export function isCoverLoaded(url?: string): boolean {
  if (!url) return false;
  return loadedUrls.has(url);
}

/** Records that an `<img>` finished loading `url`. */
export function markCoverLoaded(url?: string) {
  if (!url) return;
  loadedUrls.add(url);
}

/**
 * Starts downloading and decoding `url` into the browser's image cache ahead
 * of time (idempotent and safe to call repeatedly on queue/index changes).
 */
export function preloadCover(url?: string) {
  if (!url || typeof window === "undefined") return;
  const existing = imageLru.get(url);
  if (existing) {
    touchLru(url, existing);
    return;
  }
  const img = new Image();
  img.decoding = "async";
  const onReady = () => {
    if (img.naturalWidth > 0) {
      loadedUrls.add(url);
      touchLru(url, img);
    }
  };
  img.onload = () => {
    if (typeof img.decode === "function") {
      img.decode().then(onReady, onReady);
    } else {
      onReady();
    }
  };
  img.onerror = () => {
    if (imageLru.get(url) === img) imageLru.delete(url);
  };
  touchLru(url, img);
  img.src = url;
  if (img.complete && img.naturalWidth > 0) {
    onReady();
  }
}

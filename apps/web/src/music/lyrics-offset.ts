import { useCallback, useEffect, useState } from "react";

const STORAGE_KEY = "mavio.music.lyricsOffsets";
const MAX_ENTRIES = 200;
const MAX_OFFSET_MS = 60_000;

function readOffsets(): Record<string, number> {
  if (typeof window === "undefined") return {};
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== "object") return {};
    const out: Record<string, number> = {};
    for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
      if (typeof v === "number" && Number.isFinite(v) && v !== 0) {
        out[k] = Math.max(-MAX_OFFSET_MS, Math.min(MAX_OFFSET_MS, Math.round(v)));
      }
    }
    return out;
  } catch {
    return {};
  }
}

function writeOffset(trackId: string, ms: number) {
  if (typeof window === "undefined" || !trackId) return;
  try {
    const map = readOffsets();
    delete map[trackId];
    const clamped = Math.max(-MAX_OFFSET_MS, Math.min(MAX_OFFSET_MS, Math.round(ms)));
    if (clamped !== 0) {
      map[trackId] = clamped;
    }
    const keys = Object.keys(map);
    if (keys.length > MAX_ENTRIES) {
      for (const k of keys.slice(0, keys.length - MAX_ENTRIES)) {
        delete map[k];
      }
    }
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(map));
  } catch {
    // Ignore storage quota / private-mode failures.
  }
}

/**
 * Per-track lyrics timing offset (in milliseconds, positive = lyrics appear earlier).
 * Persisted in localStorage so MV/live/alternate-master adjustments stick across sessions.
 */
export function useTrackLyricsOffset(trackId: string | undefined) {
  const [offsetMs, setOffsetMs] = useState<number>(() => (trackId ? (readOffsets()[trackId] ?? 0) : 0));

  useEffect(() => {
    setOffsetMs(trackId ? (readOffsets()[trackId] ?? 0) : 0);
  }, [trackId]);

  const adjustOffset = useCallback(
    (deltaMs: number) => {
      if (!trackId) return;
      setOffsetMs((prev) => {
        const next = Math.max(-MAX_OFFSET_MS, Math.min(MAX_OFFSET_MS, prev + deltaMs));
        writeOffset(trackId, next);
        return next;
      });
    },
    [trackId],
  );

  const resetOffset = useCallback(() => {
    if (!trackId) return;
    setOffsetMs(0);
    writeOffset(trackId, 0);
  }, [trackId]);

  return { offsetMs, adjustOffset, resetOffset };
}

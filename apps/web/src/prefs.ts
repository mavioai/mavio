// The settings of this browser (docs/clients.md §6.1, §6.3): appearance, TV
// mode, the sidebar and playback. They are kept in localStorage, which may
// be unavailable; the defaults apply then.
import { isLocalAddress } from "@mavio/client-ts";
import { breakpoints } from "@mavio/design/tokens";
import { useSyncExternalStore } from "react";

import type { Locale } from "@mavio/design/strings";

import { prefsKey, sharedLanguage, t } from "./i18n.ts";
import type { Look } from "./subtitle-appearance.ts";

/** The color theme: the system's, or one chosen. */
export type Appearance = "system" | "light" | "dark";

/** The highest bitrate streamed to this browser, by name. */
export type Quality = "original" | "auto" | "1080p" | "720p" | "480p";

/** The highest audio streaming quality for music playback on this device. */
export type AudioQuality = "original" | "high" | "medium" | "low";

/** Font size of synced music lyrics on this device. */
export type LyricsSize = "small" | "medium" | "large";

/** Artwork presentation style inside Now Playing. */
export type CoverStyle = "cover" | "vinyl" | "cassette";

/** Animated Stage lyrics visualizer style. */
export type StageStyle = "flow" | "steps" | "tilt";

/** Source routing priority when a track exists in both local/cloud and streaming. */
export type MusicSourcePriority = "local_first" | "quality_first" | "streaming_first";

/** Music playback, equalizer, lyrics and visual preferences stored on this device. */
export interface MusicPrefs {
  audioQuality: AudioQuality;
  sourcePriority: MusicSourcePriority;
  crossPlatformRescue: boolean;
  autoArchiveLiked: boolean;
  loudnessNorm: boolean;
  crossfadeSec: number;
  autoplayRadio: boolean;
  eqPreset: string;
  eqGains: number[];
  miniPlayerStyle: "bar" | "pill";
  karaokeHighlight: boolean;
  showTranslation: boolean;
  showRomanization: boolean;
  lyricsSize: LyricsSize;
  coverBackdrop: boolean;
  fogBackdrop: boolean;
  coverStyle: CoverStyle;
  stageStyle: StageStyle;
  stageSparks: boolean;
}

export const defaultMusicPrefs: MusicPrefs = {
  audioQuality: "original",
  sourcePriority: "local_first",
  crossPlatformRescue: true,
  autoArchiveLiked: false,
  loudnessNorm: true,
  crossfadeSec: 2,
  autoplayRadio: true,
  eqPreset: "flat",
  eqGains: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
  miniPlayerStyle: "bar",
  karaokeHighlight: true,
  showTranslation: true,
  showRomanization: true,
  lyricsSize: "medium",
  coverBackdrop: true,
  fogBackdrop: true,
  coverStyle: "cover",
  stageStyle: "flow",
  stageSparks: true,
};

/** Audio bitrate cap (bits/s) for a MusicPrefs.audioQuality selection. */
export function audioQualityBitrate(q: AudioQuality): number {
  switch (q) {
    case "high":
      return 320_000;
    case "medium":
      return 192_000;
    case "low":
      return 128_000;
    default:
      return 200_000_000;
  }
}

/** The bitrate each quality allows, in bits per second; Auto's from a server on the internet. */
export const qualityBitrates: Record<Quality, number> = {
  original: 200_000_000,
  auto: 40_000_000,
  "1080p": 10_000_000,
  "720p": 4_000_000,
  "480p": 1_500_000,
};

/** Auto's bitrate from a server on the local network, in bits per second. */
export const localAutoBitrate = 100_000_000;

/**
 * The bitrate a quality allows from the server at url, the address the
 * browser reaches it at — the page's own where the server serves the web
 * UI, the connection chosen on app.mavio.dev: Auto allows 100 Mbit/s from
 * one on the local network and 40 otherwise, as the apps do
 * (docs/clients.md §6.5).
 */
export function qualityBitrate(quality: Quality, url: string): number {
  return quality === "auto" && isLocalAddress(url) ? localAutoBitrate : qualityBitrates[quality];
}

/** The qualities in the order they are offered, with their names. */
export const qualities: { value: Quality; label: () => string }[] = [
  { value: "original", label: () => t("player.qualityOriginal") },
  { value: "auto", label: () => t("player.qualityAuto") },
  { value: "1080p", label: () => "1080p" },
  { value: "720p", label: () => "720p" },
  { value: "480p", label: () => "480p" },
];

export interface Prefs {
  appearance: Appearance;
  /** The UI's language, or the system's; read by i18n.ts as the page loads, and not kept on app.mavio.dev, whose cookie holds it. */
  language: Locale | "system";
  /** The television layout, for a computer connected to a TV. */
  tv: boolean;
  /** Whether the desktop layout's sidebar is expanded, where the window is wide enough. */
  sidebar: boolean;
  /** The width of the expanded sidebars, of the app and the settings, in pixels; undefined for the layout's. */
  sidebarWidth?: number;
  quality: Quality;
  autoplayNext: boolean;
  /** The player's volume, from 0 to 1, kept for the next videos. */
  volume: number;
  /** The device the player's sound plays to, where the browser lets it choose; undefined for the system's. */
  audioOutput?: string;
  /** The mode of the television search's on-screen keyboard: letters, or pinyin converted into Chinese. */
  tvKeyboard: "letters" | "chinese";
  /** The advanced tools pinned to the sidebar's Features group, in the order pinned. */
  pinned: string[];
  /** The subtitle style this browser keeps for itself, in place of the account's; undefined for the account's. */
  subtitleLook?: Look;
  /** Music playback, EQ, lyrics and display preferences for this device. */
  music: MusicPrefs;
}

const key = prefsKey;
const defaults: Prefs = { appearance: "system", language: "system", tv: false, sidebar: true, quality: "auto", autoplayNext: true, volume: 1, tvKeyboard: "letters", pinned: [], music: defaultMusicPrefs };

function read(): Prefs {
  try {
    const raw = JSON.parse(localStorage.getItem(key) ?? "{}") as Partial<Prefs>;
    return {
      ...defaults,
      ...raw,
      music: { ...defaultMusicPrefs, ...(raw.music ?? {}) },
    };
  } catch {
    return defaults;
  }
}

let current = read();
const listeners = new Set<() => void>();

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

/** This browser's settings. */
export function usePrefs(): Prefs {
  return useSyncExternalStore(subscribe, () => current);
}

/** The settings now, outside React. */
export function prefs(): Prefs {
  return current;
}

/** Changes some of this browser's settings. */
export function setPrefs(change: Partial<Prefs>) {
  current = { ...current, ...change };
  // On app.mavio.dev the language is kept in the shared cookie instead.
  const kept: Partial<Prefs> = { ...current };
  if (sharedLanguage) delete kept.language;
  try {
    localStorage.setItem(key, JSON.stringify(kept));
  } catch {
    // Kept for this page only.
  }
  applyTheme();
  for (const l of listeners) l();
}

/** Updates one or more music preferences for this device. */
export function setMusicPrefs(change: Partial<MusicPrefs>) {
  setPrefs({ music: { ...current.music, ...change } });
}

/** The narrowest and widest the sidebars are dragged to, in pixels. */
export const sidebarWidths = { min: 200, max: 320 };

/**
 * Sets the root element's data-theme and data-tv, which tokens.css and the
 * styles read: television starts dark unless a theme is chosen; and the
 * width of the sidebars chosen, --mavio-sidebar-width.
 */
export function applyTheme() {
  const root = document.documentElement;
  const theme = current.appearance === "system" ? (current.tv ? "dark" : undefined) : current.appearance;
  if (theme) root.dataset.theme = theme;
  else delete root.dataset.theme;
  if (current.tv) root.dataset.tv = "";
  else delete root.dataset.tv;
  if (current.sidebarWidth) root.style.setProperty("--mavio-sidebar-width", `${current.sidebarWidth}px`);
  else root.style.removeProperty("--mavio-sidebar-width");
}

/** The layout a window's width chooses (docs/clients.md §6.3). */
export type WidthClass = "compact" | "medium" | "expanded";

const queries =
  typeof matchMedia === "undefined"
    ? undefined
    : {
        medium: matchMedia(`(min-width: ${breakpoints.tablet}px)`),
        expanded: matchMedia(`(min-width: ${breakpoints.expanded}px)`),
      };

function widthClass(): WidthClass {
  if (!queries) return "expanded";
  return queries.expanded.matches ? "expanded" : queries.medium.matches ? "medium" : "compact";
}

function subscribeWidth(l: () => void) {
  queries?.medium.addEventListener("change", l);
  queries?.expanded.addEventListener("change", l);
  return () => {
    queries?.medium.removeEventListener("change", l);
    queries?.expanded.removeEventListener("change", l);
  };
}

/** The width class of the window, which follows its resizing. */
export function useWidthClass(): WidthClass {
  return useSyncExternalStore(subscribeWidth, widthClass);
}

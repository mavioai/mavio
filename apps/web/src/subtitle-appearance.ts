// How subtitles look (docs/clients.md §6.3.36): the style of this kind of
// device, saved to the user's account on every server signed in to, or one
// kept by this browser alone; the player's cues drawn in it, and the
// presets offered.
import { type ServerEntry, serverKey, useServersStore, useSignedIn } from "@mavio/client-ts";
import {
  AssOverride,
  DeviceKind,
  type PlaybackPreferences,
  type SubtitleAppearance,
  SubtitleEdge,
  SubtitleFont,
  UserService,
} from "@mavio/proto/mavio/user/v1/user_pb";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useSyncExternalStore } from "react";

import { t } from "./i18n.ts";
import { prefs, setPrefs, usePrefs } from "./prefs.ts";

/**
 * A subtitle style: the fields of SubtitleAppearance, colors as #RRGGBBAA;
 * originalSize and originalColor are the secondary subtitle's.
 */
export type Look = Omit<SubtitleAppearance, "$typeName" | "$unknown" | "bilingual">;

/** The share of the picture's height text of size 1 takes. */
export const sizeFraction = 1 / 18;

/** The style the kinds' defaults start from: the system's. */
const baseLook: Look = {
  followSystem: true,
  size: 1,
  font: SubtitleFont.UNSPECIFIED,
  bold: false,
  textColor: "#FFFFFFFF",
  edge: SubtitleEdge.UNSPECIFIED,
  edgeColor: "#000000FF",
  backgroundColor: "#00000000",
  bottomMargin: 0.06,
  originalSize: 0.75,
  originalColor: "#FFFFFFB8",
  assOverride: AssOverride.UNSPECIFIED,
};

/**
 * The style of a kind of device until the user chooses one, as the
 * server's: larger on a phone held close, smaller on a computer's screen,
 * and on a television's higher, inside the title-safe area, and outlined.
 */
export function defaultLook(kind: DeviceKind): Look {
  switch (kind) {
    case DeviceKind.PHONE:
      return { ...baseLook, size: 1.15, bottomMargin: 0.05, originalSize: 0.8 };
    case DeviceKind.TABLET:
      return { ...baseLook, size: 1.05 };
    case DeviceKind.TV:
      return { ...baseLook, bottomMargin: 0.08, edge: SubtitleEdge.OUTLINE, originalColor: "#FFFFFFCC" };
    default:
      return { ...baseLook, size: 0.9, bottomMargin: 0.07, originalSize: 0.7 };
  }
}

/** The kinds of device, smallest screen first. */
export const deviceKinds = [DeviceKind.PHONE, DeviceKind.TABLET, DeviceKind.COMPUTER, DeviceKind.TV];

/** A kind's name. */
export function kindName(kind: DeviceKind): string {
  switch (kind) {
    case DeviceKind.PHONE:
      return t("subtitleStyle.kindPhone");
    case DeviceKind.TABLET:
      return t("subtitleStyle.kindTablet");
    case DeviceKind.TV:
      return t("subtitleStyle.kindTv");
    default:
      return t("subtitleStyle.kindComputer");
  }
}

/**
 * The kind of device this browser is: a television in television mode, a
 * phone or a tablet by a touch screen's shorter side, a computer otherwise.
 */
export function deviceKind(tv: boolean): DeviceKind {
  if (tv) return DeviceKind.TV;
  if (typeof window === "undefined" || !window.matchMedia("(pointer: coarse) and (hover: none)").matches) return DeviceKind.COMPUTER;
  return Math.min(window.screen.width, window.screen.height) < 600 ? DeviceKind.PHONE : DeviceKind.TABLET;
}

/** The kind of device this browser is, as television mode changes. */
export function useDeviceKind(): DeviceKind {
  const { tv } = usePrefs();
  // The pointer of a computer with a touch screen changes as it is used.
  const coarse = useSyncExternalStore(
    (on) => {
      const q = window.matchMedia("(pointer: coarse) and (hover: none)");
      q.addEventListener("change", on);
      return () => q.removeEventListener("change", on);
    },
    () => window.matchMedia("(pointer: coarse) and (hover: none)").matches,
  );
  return useMemo(() => deviceKind(tv), [tv, coarse]);
}

/** The ASS overrides offered. */
export const assChoices: { value: AssOverride; label: () => string }[] = [
  { value: AssOverride.UNSPECIFIED, label: () => t("subtitleStyle.assKeep") },
  { value: AssOverride.SCALE, label: () => t("subtitleStyle.assScale") },
  { value: AssOverride.FORCE, label: () => t("subtitleStyle.assForce") },
];

/** The styles offered, as the Rust core's SubtitlePreset. */
export type Preset = "standard" | "large" | "highContrast" | "boxed";

export const presets: Preset[] = ["standard", "large", "highContrast", "boxed"];

/** look in a preset's style, keeping its position and ASS override. */
export function withPreset(look: Look, preset: Preset): Look {
  const base: Look = { ...baseLook, followSystem: false };
  const styles: Record<Preset, Partial<Look>> = {
    standard: {},
    large: { size: 1.35, edge: SubtitleEdge.OUTLINE },
    highContrast: { textColor: "#FFE600FF", bold: true, edge: SubtitleEdge.OUTLINE, originalColor: "#FFF599E6" },
    boxed: { edge: SubtitleEdge.NONE, backgroundColor: "#000000B3" },
  };
  return { ...base, ...styles[preset], bottomMargin: look.bottomMargin, assOverride: look.assOverride };
}

/** The preset look is in, if any. */
export function presetOf(look: Look): Preset | undefined {
  return look.followSystem ? undefined : presets.find((p) => sameLook(withPreset(look, p), look));
}

/** Whether two styles are the same. */
export function sameLook(a: Look, b: Look): boolean {
  return (Object.keys(baseLook) as (keyof Look)[]).every((k) =>
    typeof a[k] === "string" ? (a[k] as string).toUpperCase() === (b[k] as string).toUpperCase() : a[k] === b[k],
  );
}

/** A look from the server's message, with a kind's defaults where it lacks a field. */
export function lookOf(a: SubtitleAppearance | undefined, kind: DeviceKind): Look {
  const look = defaultLook(kind);
  if (!a) return look;
  for (const k of Object.keys(baseLook) as (keyof Look)[]) {
    const v = a[k];
    if (v !== undefined && v !== "") (look as Record<string, unknown>)[k] = v;
  }
  return look;
}

/** The parts of #RRGGBBAA. */
export function rgbaOf(c: string): [number, number, number, number] {
  const n = Number.parseInt(c.slice(1, 9), 16) >>> 0;
  return [(n >>> 24) & 255, (n >>> 16) & 255, (n >>> 8) & 255, n & 255];
}

/** #RRGGBBAA of a color's parts. */
export function hexOf(r: number, g: number, b: number, a: number): string {
  return `#${[r, g, b, a].map((x) => Math.round(x).toString(16).padStart(2, "0")).join("")}`.toUpperCase();
}

/** A #RRGGBBAA color in CSS. */
export function cssColor(c: string): string {
  const [r, g, b, a] = rgbaOf(c);
  return `rgb(${r} ${g} ${b} / ${+(a / 255).toFixed(3)})`;
}

/** The fonts in CSS, Chinese ones after the Latin. */
export const fontFamilies: Record<SubtitleFont, string | undefined> = {
  [SubtitleFont.UNSPECIFIED]: undefined,
  [SubtitleFont.SANS]: `"Helvetica Neue", Arial, "PingFang SC", "Noto Sans SC", "Microsoft YaHei", sans-serif`,
  [SubtitleFont.SERIF]: `Georgia, "Times New Roman", "Songti SC", "Noto Serif SC", SimSun, serif`,
  [SubtitleFont.ROUNDED]: `ui-rounded, "SF Pro Rounded", "Arial Rounded MT Bold", "Yuanti SC", "Hiragino Maru Gothic ProN", sans-serif`,
  [SubtitleFont.MONOSPACE]: `ui-monospace, Menlo, Consolas, "Sarasa Mono SC", monospace`,
};

/** The text-shadow that draws an edge of a color, in em. */
export function edgeShadow(edge: SubtitleEdge, color: string): string {
  const c = cssColor(color);
  switch (edge) {
    case SubtitleEdge.NONE:
      return "none";
    case SubtitleEdge.OUTLINE: {
      const d = 0.06;
      const steps = [0, 45, 90, 135, 180, 225, 270, 315].map((deg) => {
        const r = (deg * Math.PI) / 180;
        return `${(Math.cos(r) * d).toFixed(3)}em ${(Math.sin(r) * d).toFixed(3)}em 0 ${c}`;
      });
      return steps.join(", ");
    }
    case SubtitleEdge.DROP_SHADOW:
      return `0.07em 0.07em 0 ${c}`;
    case SubtitleEdge.RAISED:
      return `0.04em 0.04em 0 ${c}, -0.02em -0.02em 0 rgb(255 255 255 / 0.35)`;
    case SubtitleEdge.DEPRESSED:
      return `-0.04em -0.04em 0 ${c}, 0.02em 0.02em 0 rgb(255 255 255 / 0.35)`;
    default:
      return `0 0 0.12em ${c}, 0 0.03em 0.08em ${c}`;
  }
}

/**
 * The CSS of the cues of the videos selector matches in look. A browser's
 * cues are 5% of the video's height, where size 1 is 1/18; following the
 * system only their size is set, the browser's own style drawing them.
 */
export function cueCss(look: Look, selector = "video"): string {
  const size = `${((look.size * sizeFraction * 100 * 100) / 5).toFixed(2)}%`;
  const rules = [`font-size: ${size}`];
  if (!look.followSystem) {
    const family = fontFamilies[look.font];
    if (family) rules.push(`font-family: ${family}`);
    rules.push(
      `font-weight: ${look.bold ? 700 : 400}`,
      `color: ${cssColor(look.textColor)}`,
      `background-color: ${cssColor(look.backgroundColor)}`,
      `text-shadow: ${edgeShadow(look.edge, look.edgeColor)}`,
    );
  }
  const secondary = [`font-size: ${+(look.originalSize * 100).toFixed(1)}%`, `color: ${cssColor(look.originalColor)}`];
  return `${selector}::cue { ${rules.join("; ")} }\n${selector}::cue(.secondary) { ${secondary.join("; ")} }`;
}

// Whether the browser ends a cue at its line, as lineAlign "end" asks;
// Chrome has no lineAlign and starts the cue there.
const alignsEnd = typeof VTTCue !== "undefined" && "lineAlign" in VTTCue.prototype;

/** The height of a line of cues, as a share of their size's height. */
const lineHeight = 1.3;

/**
 * Places cue so that its last line ends at line, a percentage of the
 * video's height from the top: where the browser has no lineAlign, its
 * lines, the secondary subtitle's in their size, are counted above it.
 */
export function placeCue(cue: VTTCue, line: number, look: Look) {
  let at = line;
  if (!alignsEnd) {
    const [primary, secondary] = cue.text.split("<c.secondary>");
    const em = look.size * sizeFraction * 100 * lineHeight;
    const lines = (t: string | undefined) => (t ? t.split("\n").filter((l) => l.replace(/<[^>]*>/g, "").trim()).length : 0);
    at -= em * (lines(primary) + lines(secondary) * look.originalSize);
  }
  at = Math.max(at, 0);
  if (!cue.snapToLines && cue.line === at) return false;
  cue.snapToLines = false;
  cue.lineAlign = "end";
  cue.line = at;
  return true;
}

/** The style of a kind of device in the user's account, and whether they chose it. */
export type KindLook = { look: Look; chosen: boolean };

/** The styles of every kind of device in preferences, the defaults for those it lacks. */
export function kindLooks(p: PlaybackPreferences | undefined): Map<DeviceKind, KindLook> {
  const looks = new Map<DeviceKind, KindLook>(deviceKinds.map((k) => [k, { look: defaultLook(k), chosen: false }]));
  for (const a of p?.subtitleAppearances ?? []) {
    if (looks.has(a.deviceKind)) looks.set(a.deviceKind, { look: lookOf(a.appearance, a.deviceKind), chosen: a.chosen });
  }
  return looks;
}

/** The styles of every kind of device in the user's account on server. */
export function useAccountLooks(server: ServerEntry | undefined): { looks: Map<DeviceKind, KindLook>; loaded: boolean } {
  const servers = useServersStore();
  const me = useQuery({
    queryKey: serverKey(server?.id ?? "", "currentUser", server?.userId),
    queryFn: async () => (await servers.client(UserService, server!).getCurrentUser({})).user,
    enabled: !!server?.userId,
  });
  const p = me.data?.playbackPreferences;
  const looks = useMemo(() => kindLooks(p), [p]);
  return { looks, loaded: !!me.data };
}

/** The style subtitles are drawn in: this browser's own, else its kind's in the account on server. */
export function useLook(server: ServerEntry | undefined): Look {
  const { subtitleLook } = usePrefs();
  const kind = useDeviceKind();
  const account = useAccountLooks(subtitleLook ? undefined : server);
  return subtitleLook ?? account.looks.get(kind)!.look;
}

/**
 * Gives kinds of device a style in the user's account on every server
 * signed in to, or, with none, takes them back to their defaults.
 */
export function useSaveKindLook(): (kinds: DeviceKind[], look: Look | undefined) => Promise<void> {
  const servers = useServersStore();
  const signedIn = useSignedIn();
  const qc = useQueryClient();
  return async (kinds, look) => {
    await Promise.all(signedIn.map((s) => servers.client(UserService, s).updateSubtitleAppearance({ deviceKinds: kinds, appearance: look })));
    await qc.invalidateQueries({ predicate: (q) => q.queryKey.includes("currentUser") });
  };
}

/**
 * Changes the style subtitles are drawn in, where it is kept: this
 * browser's own, or its kind's in the account on every server signed in to.
 */
export function useChangeLook(): (look: Look) => Promise<void> {
  const kind = useDeviceKind();
  const save = useSaveKindLook();
  return async (look) => {
    if (prefs().subtitleLook) return setPrefs({ subtitleLook: look });
    await save([kind], look);
  };
}

/** A size a step smaller or larger, within 50% and 200%. */
export function stepSize(size: number, by: number): number {
  return Math.min(Math.max(Math.round((size + by * 0.1) * 20) / 20, 0.5), 2);
}

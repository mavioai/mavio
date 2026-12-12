// Styled ASS and SSA subtitles (docs/clients.md §4.1, §6.5): JASSUB,
// libass in WebAssembly, draws them over the video in a canvas of its own
// with their authored styles, positions and karaoke, as libass does in the
// Apple and Android apps. The fonts are those attached to the item; what
// they lack libass draws with the default font, JASSUB's Liberation Sans,
// or Noto Sans SC for a script with Chinese or Japanese text. The player
// imports this module only as such a track plays, so that JASSUB, its
// worker and its WebAssembly, and the fonts, load then; Vite emits them
// with the build, which serves them itself, with no CDN. The user's
// subtitle style scales their styles, or replaces them while the tags of
// their lines stay (docs/clients.md §6.3.36).
import notoSansSC from "@openfonts/noto-sans-sc_chinese-simplified/files/noto-sans-sc-chinese-simplified-400.woff2?url";
import JASSUB from "jassub";
import liberationSans from "jassub/dist/default.woff2?url";

import type { Attachment } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { AssOverride, SubtitleEdge } from "@mavio/proto/mavio/user/v1/user_pb";

import { type Look, rgbaOf, sizeFraction } from "../subtitle-appearance.ts";

/** A style of a script, as libass holds it. */
type AssStyle = Awaited<ReturnType<JASSUB["renderer"]["getStyles"]>>[number];

/** Text of the Chinese and Japanese scripts, and their punctuation. */
const cjk = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\u3000-\u303f\uff00-\uffef]/u;

// The family the regular weight of Noto Sans SC names itself in this
// file, as Google Fonts' instance of its variable font was named.
const noto = "noto sans sc thin";

/** The default font of a script: Noto Sans SC for one with Chinese or Japanese text, else Liberation Sans. */
export function defaultFont(script: string): string {
  return cjk.test(script) ? noto : "liberation sans";
}

/** Whether an attachment is a font, by its type or its file's extension. */
function isFont(a: Attachment): boolean {
  return /font|truetype|opentype/i.test(a.mimeType) || /\.(ttf|ttc|otf|otc|woff2?)$/i.test(a.fileName);
}

/** Styled subtitles drawn over a video. */
export interface StyledSubtitles {
  /** The canvas they are drawn in, beside the video, which moves with it. */
  canvas: HTMLCanvasElement;
  /** Shows them later by seconds, or earlier when negative. */
  setOffset(seconds: number): void;
  /** Draws them in the user's subtitle style, as its ASS override says. */
  setLook(look: Look): void;
  /** Stops drawing them and removes the canvas. */
  destroy(): void;
}

/**
 * Draws the ASS or SSA script at url over video, shown later by offset
 * seconds, with the fonts among the item's attachments, each with its
 * absolute URL, in look. It resolves once the script and libass are
 * loaded, and rejects when JASSUB cannot run.
 */
export async function styledSubtitles(
  video: HTMLVideoElement,
  url: string,
  attachments: { attachment: Attachment; url: string }[],
  offset: number,
  look: Look,
  signal: AbortSignal,
): Promise<StyledSubtitles> {
  const res = await fetch(url, { signal });
  if (!res.ok) throw new Error(`subtitles: ${res.status}`);
  const script = await res.text();
  const fonts = attachments.filter((a) => isFont(a.attachment)).map((a) => a.url);
  // Absolute, as the worker fetches them.
  const at = (path: string) => new URL(path, location.href).href;
  const canvas = document.createElement("canvas");
  canvas.className = "pointer-events-none absolute";
  video.after(canvas);
  let renderer: JASSUB;
  try {
    renderer = new JASSUB({
      video,
      canvas,
      subContent: script,
      fonts,
      // Loaded as libass first asks for them.
      availableFonts: { "liberation sans": at(liberationSans), [noto]: at(notoSansSC) },
      defaultFont: defaultFont(script),
      // No fonts of the computer's or Google's, which need permission or the internet.
      queryFonts: false,
      timeOffset: -offset,
    });
  } catch (err) {
    canvas.remove();
    throw err;
  }
  const destroy = () => void renderer.destroy().catch(() => undefined);
  try {
    await renderer.ready;
  } catch (err) {
    destroy();
    throw err;
  }
  if (signal.aborted) {
    destroy();
    throw signal.reason;
  }
  // A paused video draws no frames: the subtitles are drawn again at once.
  const redraw = () => void renderer.resize(true).catch(() => undefined);
  const authored = await renderer.renderer.getStyles();
  const height = playResY(script);
  const font = defaultFont(script);
  // Whether the styles are not the authored ones.
  let restyled = false;
  const setLook = async (l: Look) => {
    if (l.assOverride === AssOverride.UNSPECIFIED && !restyled) return;
    restyled = l.assOverride !== AssOverride.UNSPECIFIED;
    for (const [i, st] of authored.entries()) await renderer.renderer.setStyle(restyle(st, l, height, font), i);
    redraw();
  };
  await setLook(look);
  return {
    canvas,
    setOffset(seconds) {
      renderer.timeOffset = -seconds;
      redraw();
    },
    setLook(l) {
      void setLook(l).catch(() => undefined);
    },
    destroy,
  };
}

/** The height a script's positions and sizes are in: its PlayResY, else libass's 288. */
export function playResY(script: string): number {
  const m = /^\s*PlayResY\s*:\s*(\d+)/im.exec(script);
  const y = m ? Number(m[1]) : 0;
  return y > 0 ? y : 288;
}

/** A color of libass's: 0xRRGGBB and its transparency, of #RRGGBBAA. */
function assColor(c: string): number {
  const [r, g, b, a] = rgbaOf(c);
  return ((r << 24) | (g << 16) | (b << 8) | (255 - a)) >>> 0;
}

/**
 * An authored style in look: scaled by its size, or replaced by it, its
 * alignment and side margins kept, or itself.
 */
export function restyle(st: AssStyle, look: Look, height: number, font: string): AssStyle {
  switch (look.assOverride) {
    case AssOverride.SCALE:
      return { ...st, FontSize: st.FontSize * look.size, Outline: st.Outline * look.size, Shadow: st.Shadow * look.size };
    case AssOverride.FORCE: {
      const size = height * sizeFraction * look.size;
      const boxed = rgbaOf(look.backgroundColor)[3] !== 0;
      const [outline, shadow] = (() => {
        switch (look.edge) {
          case SubtitleEdge.NONE:
            return [0, 0];
          case SubtitleEdge.OUTLINE:
            return [size * 0.06, 0];
          case SubtitleEdge.DROP_SHADOW:
            return [0, size * 0.07];
          case SubtitleEdge.RAISED:
          case SubtitleEdge.DEPRESSED:
            return [size * 0.025, size * 0.04];
          default:
            return [size * 0.02, size * 0.05];
        }
      })();
      return {
        ...st,
        FontName: font,
        FontSize: size,
        Bold: look.bold ? -1 : 0,
        Italic: 0,
        ScaleX: 1,
        ScaleY: 1,
        Spacing: 0,
        Angle: 0,
        PrimaryColour: assColor(look.textColor),
        // A box takes the outline's color, as VSFilter draws it.
        OutlineColour: assColor(boxed ? look.backgroundColor : look.edgeColor),
        BackColour: assColor(look.edgeColor),
        BorderStyle: boxed ? 3 : 1,
        Outline: boxed ? size * 0.12 : outline,
        Shadow: boxed ? 0 : shadow,
        MarginV: Math.round(look.bottomMargin * height),
      };
    }
    default:
      return st;
  }
}

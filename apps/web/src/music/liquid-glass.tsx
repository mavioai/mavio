// Real Snell's law Liquid Glass SVG refraction filter for Chromium's
// `backdrop-filter: url(#...)`, modeled after Apple NSGlassEffectView and
// mygo/plugins/glass/effect.go (squircle bezel profile, refractive index 1.5).
// Non-Chromium browsers cleanly fall back to pure CSS translucent backdrop blur.
import { type CSSProperties, type RefObject, useEffect, useId, useState } from "react";

export type LiquidGlassVariant = "bar" | "drawer";

/** Apple squircle bezel Snell refraction curve (n = 1.5), matching glassLens in mygo/plugins/glass. */
function glassLens(t: number, bezel: number): number {
  if (bezel <= 0 || t >= bezel) return 0;
  const u = 1 - Math.max(t, 0) / bezel;
  const v = 1 - u * u * u * u;
  const a = Math.sqrt(v * Math.sqrt(v));
  const b = u * u * u;
  const n = Math.hypot(a, b);
  const s = b / n;
  const c = a / n;
  const st = s / 1.5;
  const ct = Math.sqrt(1 - st * st);
  return (s * ct - c * st) / (c * ct + s * st) / 1.118034;
}

/** Detect Chromium, which supports SVG filters inside CSS `backdrop-filter`. */
function supportsSvgBackdropFilter(): boolean {
  if (typeof navigator === "undefined") return false;
  return /Chrome|Chromium|Edg\//.test(navigator.userAgent) && !/Firefox/.test(navigator.userAgent);
}

/** Tracks whether the active theme is dark (via data-theme attribute or prefers-color-scheme). */
function useIsDarkTheme(): boolean {
  const read = () => {
    if (typeof document === "undefined") return true;
    const explicit = document.documentElement.getAttribute("data-theme");
    if (explicit === "dark") return true;
    if (explicit === "light") return false;
    return !window.matchMedia("(prefers-color-scheme: light)").matches;
  };
  const [dark, setDark] = useState(read);
  useEffect(() => {
    const update = () => setDark(read());
    const mq = window.matchMedia("(prefers-color-scheme: light)");
    mq.addEventListener("change", update);
    const mo = new MutationObserver(update);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    return () => {
      mq.removeEventListener("change", update);
      mo.disconnect();
    };
  }, []);
  return dark;
}

/**
 * Generates an RGBA displacement map data URL encoding inward Snell's law
 * refraction vectors in R (dx) and G (dy), neutral at 128.
 */
function buildDisplacementMap(
  width: number,
  height: number,
  variant: LiquidGlassVariant,
  bezel: number,
  radius: number,
): string {
  // Half-resolution canvas keeps generation <1 ms while remaining optically smooth.
  const cw = Math.max(2, Math.round(width * 0.5));
  const ch = Math.max(2, Math.round(height * 0.5));
  const canvas = document.createElement("canvas");
  canvas.width = cw;
  canvas.height = ch;
  const ctx = canvas.getContext("2d");
  if (!ctx) return "";

  const img = ctx.createImageData(cw, ch);
  const data = img.data;
  const scaleX = width / cw;
  const scaleY = height / ch;

  for (let py = 0; py < ch; py++) {
    const y = (py + 0.5) * scaleY;
    for (let px = 0; px < cw; px++) {
      const x = (px + 0.5) * scaleX;
      let dx = 0;
      let dy = 0;

      if (variant === "bar") {
        // Flush bottom bar: curved convex glass lip along the top edge.
        if (y < bezel) {
          const mag = glassLens(y, bezel);
          // Outward normal is (0, -1); bending inward samples +y.
          dy = mag;
        }
      } else {
        // Flush top/right drawer with rounded left corners:
        // curved bezel along the left edge, bottom edge, and both left corners.
        const r = Math.min(radius, height * 0.5, width * 0.5);
        const effR = Math.min(r * 1.5, width * 0.5, height * 0.5);
        let dist = bezel + 1;
        let nx = 0;
        let ny = 0;

        // Bottom-left rounded corner region.
        if (x < effR && y > height - effR) {
          const cx = effR;
          const cy = height - effR;
          const vx = x - cx;
          const vy = y - cy;
          const d = Math.hypot(vx, vy);
          if (d > 0.001) {
            dist = Math.max(0, effR - d);
            nx = vx / d;
            ny = vy / d;
          }
        } else if (x < effR && y < effR) {
          // Top-left rounded corner smoothly blending into the left bezel.
          const cx = effR;
          const cy = effR;
          const vx = x - cx;
          const vy = y - cy;
          const d = Math.hypot(vx, vy);
          if (d > 0.001) {
            dist = Math.max(0, effR - d);
            nx = vx / d;
            ny = vy / d;
          }
        } else {
          const distLeft = x;
          const distBottom = height - y;
          if (distLeft < distBottom) {
            dist = distLeft;
            nx = -1;
            ny = 0;
          } else {
            dist = distBottom;
            nx = 0;
            ny = 1;
          }
        }

        if (dist < bezel) {
          const mag = glassLens(dist, bezel);
          // Bend inward (-normal).
          dx = -nx * mag;
          dy = -ny * mag;
        }
      }

      const idx = (py * cw + px) * 4;
      data[idx] = Math.max(0, Math.min(255, Math.round(128 + dx * 127)));
      data[idx + 1] = Math.max(0, Math.min(255, Math.round(128 + dy * 127)));
      data[idx + 2] = 128;
      data[idx + 3] = 255;
    }
  }

  ctx.putImageData(img, 0, 0);
  return canvas.toDataURL("image/png");
}

/**
 * Attaches a live Snell's law Liquid Glass SVG refraction filter to `ref`.
 * Returns an SVG `<defs>` node to render alongside the element and an inline
 * `backdropStyle` that activates real optical refraction in Chromium while
 * preserving crisp CSS blur fallback elsewhere.
 */
export function useLiquidGlass(
  ref: RefObject<HTMLElement | null>,
  variant: LiquidGlassVariant,
  active: boolean,
  options?: { bezel?: number; refraction?: number; radius?: number; blur?: number },
): { filterNode: React.ReactNode; backdropStyle: CSSProperties | undefined } {
  const rawId = useId();
  const filterId = `mavio-lg-${rawId.replace(/[^a-zA-Z0-9_-]/g, "")}`;
  const bezel = options?.bezel ?? (variant === "bar" ? 30 : 32);
  const refraction = options?.refraction ?? (variant === "bar" ? 36 : 38);
  const radius = options?.radius ?? (variant === "drawer" ? 14 : 0);
  const blur = options?.blur ?? 6;
  const isDark = useIsDarkTheme();

  const [map, setMap] = useState<{ url: string; w: number; h: number } | null>(null);
  const supported = supportsSvgBackdropFilter();

  useEffect(() => {
    if (!active || !supported) {
      setMap(null);
      return;
    }
    const el = ref.current;
    if (!el) return;

    let lastW = 0;
    let lastH = 0;
    const rebuild = () => {
      const rect = el.getBoundingClientRect();
      const w = Math.round(rect.width);
      const h = Math.round(rect.height);
      if (w < 8 || h < 8) return;
      if (Math.abs(w - lastW) < 4 && Math.abs(h - lastH) < 4) return;
      lastW = w;
      lastH = h;
      const url = buildDisplacementMap(w, h, variant, bezel, radius);
      if (url) setMap({ url, w, h });
    };

    rebuild();
    const ro = new ResizeObserver(rebuild);
    ro.observe(el);
    return () => ro.disconnect();
  }, [active, supported, ref, variant, bezel, radius]);

  if (!active || !supported || !map) {
    return { filterNode: null, backdropStyle: undefined };
  }

  // Scale is 2× refraction because feDisplacementMap maps [0..255] -> [-0.5..+0.5].
  const scale = refraction * 2;
  const dispersion = 5;

  const filterNode = (
    <svg
      aria-hidden
      width={0}
      height={0}
      style={{ position: "fixed", pointerEvents: "none", width: 0, height: 0, overflow: "hidden" }}
    >
      <defs>
        <filter
          id={filterId}
          x="0%"
          y="0%"
          width="100%"
          height="100%"
          filterUnits="objectBoundingBox"
          primitiveUnits="userSpaceOnUse"
          colorInterpolationFilters="sRGB"
        >
          {/* Soften backdrop just enough for legibility while keeping shapes & colors alive */}
          <feGaussianBlur in="SourceGraphic" stdDeviation={blur} edgeMode="duplicate" result="soft" />
          <feImage
            href={map.url}
            x={0}
            y={0}
            width={map.w}
            height={map.h}
            preserveAspectRatio="none"
            result="disp"
          />
          {/* Subtle RGB chromatic dispersion along the curved bezel, like thick crystal glass */}
          <feDisplacementMap
            in="soft"
            in2="disp"
            scale={scale + dispersion}
            xChannelSelector="R"
            yChannelSelector="G"
            result="dispR"
          />
          <feColorMatrix
            in="dispR"
            type="matrix"
            values="1 0 0 0 0  0 0 0 0 0  0 0 0 0 0  0 0 0 1 0"
            result="onlyR"
          />
          <feDisplacementMap
            in="soft"
            in2="disp"
            scale={scale}
            xChannelSelector="R"
            yChannelSelector="G"
            result="dispG"
          />
          <feColorMatrix
            in="dispG"
            type="matrix"
            values="0 0 0 0 0  0 1 0 0 0  0 0 0 0 0  0 0 0 1 0"
            result="onlyG"
          />
          <feDisplacementMap
            in="soft"
            in2="disp"
            scale={scale - dispersion}
            xChannelSelector="R"
            yChannelSelector="G"
            result="dispB"
          />
          <feColorMatrix
            in="dispB"
            type="matrix"
            values="0 0 0 0 0  0 0 0 0 0  0 0 1 0 0  0 0 0 1 0"
            result="onlyB"
          />
          <feBlend in="onlyR" in2="onlyG" mode="screen" result="rg" />
          <feBlend in="rg" in2="onlyB" mode="screen" result="refracted" />
          {/* Boost color vibrancy then apply Apple NSGlassEffectView luminance compression
              so text stays crisp over both black and white artwork without milky fog. */}
          <feColorMatrix in="refracted" type="saturate" values="1.55" result="vibrant" />
          <feComponentTransfer in="vibrant">
            <feFuncR type="linear" slope={isDark ? 0.56 : 0.64} intercept={isDark ? 0.06 : 0.34} />
            <feFuncG type="linear" slope={isDark ? 0.56 : 0.64} intercept={isDark ? 0.06 : 0.34} />
            <feFuncB type="linear" slope={isDark ? 0.56 : 0.64} intercept={isDark ? 0.06 : 0.34} />
          </feComponentTransfer>
        </filter>
      </defs>
    </svg>
  );

  return {
    filterNode,
    backdropStyle: {
      backdropFilter: `url(#${filterId})`,
      WebkitBackdropFilter: `url(#${filterId})`,
    },
  };
}

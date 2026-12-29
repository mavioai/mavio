// Cover-driven ambient backdrop with WebGL billowing fog shader and bass-reactive dust specks,
// faithfully ported from mygo-music/internal/app/artwork.go (dominantColor) and backdrop.go.
import { useEffect, useRef, useState } from "react";

import type { MusicAudioEngine } from "./audio-engine.ts";

export interface RGB {
  r: number;
  g: number;
  b: number;
}

const DEFAULT_TINT: RGB = { r: 120, g: 98, b: 132 };

export function parseHexColor(hex: string | undefined): RGB | undefined {
  if (!hex) return undefined;
  const h = hex.trim().replace(/^#/, "");
  if (h.length !== 6) return undefined;
  const n = Number.parseInt(h, 16);
  if (!Number.isFinite(n)) return undefined;
  return { r: (n >> 16) & 255, g: (n >> 8) & 255, b: n & 255 };
}

function rgbToHsv({ r, g, b }: RGB): [number, number, number] {
  const rn = r / 255;
  const gn = g / 255;
  const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const min = Math.min(rn, gn, bn);
  const d = max - min;
  let h = 0;
  if (d > 1e-5) {
    if (max === rn) h = (((gn - bn) / d) % 6) * 60;
    else if (max === gn) h = ((bn - rn) / d + 2) * 60;
    else h = ((rn - gn) / d + 4) * 60;
    if (h < 0) h += 360;
  }
  const s = max === 0 ? 0 : d / max;
  return [h, s, max];
}

function hsvToRgb(h: number, s: number, v: number): RGB {
  const c = v * s;
  const x = c * (1 - Math.abs(((h / 60) % 2) - 1));
  let r = 0;
  let g = 0;
  let b = 0;
  if (h < 60) [r, g, b] = [c, x, 0];
  else if (h < 120) [r, g, b] = [x, c, 0];
  else if (h < 180) [r, g, b] = [0, c, x];
  else if (h < 240) [r, g, b] = [0, x, c];
  else if (h < 300) [r, g, b] = [x, 0, c];
  else [r, g, b] = [c, 0, x];
  const m = v - c;
  return {
    r: Math.round((r + m) * 255),
    g: Math.round((g + m) * 255),
    b: Math.round((b + m) * 255),
  };
}

export function mixRgb(a: RGB, b: RGB, t: number): RGB {
  return {
    r: Math.round(a.r + (b.r - a.r) * t),
    g: Math.round(a.g + (b.g - a.g) * t),
    b: Math.round(a.b + (b.b - a.b) * t),
  };
}

export function rgbCss(c: RGB, alpha = 1): string {
  return alpha >= 1 ? `rgb(${c.r}, ${c.g}, ${c.b})` : `rgba(${c.r}, ${c.g}, ${c.b}, ${alpha})`;
}

/** Exact port of mygo-music/internal/app/backdrop.go backdropColors. */
export function backdropColors(tint: RGB): { top: RGB; foot: RGB } {
  const [h, rawS] = rgbToHsv(tint);
  const s = rawS > 0.12 ? Math.min(Math.max(rawS * 1.3, 0.45), 0.66) : rawS;
  return {
    top: hsvToRgb(h, s, 0.35),
    foot: hsvToRgb(h, Math.min(s * 1.05, 0.7), 0.24),
  };
}

/** Exact port of mygo-music/internal/app/backdrop.go fogColors. */
export function fogColors(tint: RGB): { deep: RGB; fog: RGB } {
  const [h, rawS] = rgbToHsv(tint);
  const s = rawS > 0.12 ? Math.min(Math.max(rawS * 1.3, 0.6), 0.85) : rawS;
  return {
    deep: hsvToRgb(h, s, 0.3),
    fog: hsvToRgb(h, s * 0.6, 0.72),
  };
}

/** Luminous foreground accent derived from cover tint (matching mygo-music's tint.Mix(white, 0.45)). */
export function luminousAccent(tint: RGB): RGB {
  return mixRgb(tint, { r: 255, g: 255, b: 255 }, 0.45);
}

/**
 * Exact 18-hue-bucket dominantColor algorithm from mygo-music/internal/app/artwork.go:
 * finds the most vivid hue that covers much of the cover, weighted by s*s*v.
 */
function dominantColorFromPixels(data: Uint8ClampedArray): RGB {
  const buckets = 18;
  const weight = new Float64Array(buckets);
  const sumR = new Float64Array(buckets);
  const sumG = new Float64Array(buckets);
  const sumB = new Float64Array(buckets);
  let grayR = 0;
  let grayG = 0;
  let grayB = 0;

  for (let i = 0; i < data.length; i += 4) {
    const r = data[i]! / 255;
    const g = data[i + 1]! / 255;
    const b = data[i + 2]! / 255;
    grayR += r;
    grayG += g;
    grayB += b;
    const [h, s, v] = rgbToHsv({ r: data[i]!, g: data[i + 1]!, b: data[i + 2]! });
    if (s < 0.15 || v < 0.15) continue;
    const w = s * s * v;
    const k = Math.floor((h / 360) * buckets) % buckets;
    weight[k] = weight[k]! + w;
    sumR[k] = sumR[k]! + r * w;
    sumG[k] = sumG[k]! + g * w;
    sumB[k] = sumB[k]! + b * w;
  }

  let best = 0;
  for (let k = 1; k < buckets; k++) {
    if (weight[k]! > weight[best]!) best = k;
  }
  if (weight[best]! < 2) {
    const n = Math.max(1, data.length / 4);
    return {
      r: Math.round((grayR / n) * 255),
      g: Math.round((grayG / n) * 255),
      b: Math.round((grayB / n) * 255),
    };
  }
  const w = weight[best]!;
  return {
    r: Math.round((sumR[best]! / w) * 255),
    g: Math.round((sumG[best]! / w) * 255),
    b: Math.round((sumB[best]! / w) * 255),
  };
}

function isSameOriginUrl(raw: string): boolean {
  if (typeof window === "undefined") return false;
  try {
    return new URL(raw, window.location.href).origin === window.location.origin;
  } catch {
    return false;
  }
}

const tintCache = new Map<string, RGB>();

/**
 * Extracts the cover's real dominant color using mygo-music's 18-hue-bucket algorithm.
 * - Local/same-origin covers decode directly on a 24×24 offscreen canvas.
 * - Cross-origin online covers (QQ Music, NetEase, YouTube, Apple Music) query the
 *   server's cached `/music/cover-tint` endpoint so third-party CDN CORS headers never
 *   force a random fallback color.
 * - Keeps the previous tint while the next track's cover loads so backdrops crossfade smoothly.
 */
export function useCoverTint(
  serverUrl: string | undefined,
  coverUrl: string | undefined,
  dominantHex: string | undefined,
  serverToken?: string,
): RGB {
  const parsed = parseHexColor(dominantHex);
  const [tint, setTint] = useState<RGB>(
    () => parsed ?? (coverUrl ? tintCache.get(coverUrl) : undefined) ?? DEFAULT_TINT,
  );

  useEffect(() => {
    if (parsed) {
      setTint(parsed);
      return;
    }
    if (!coverUrl) return;
    const cached = tintCache.get(coverUrl);
    if (cached) {
      setTint(cached);
      return;
    }

    let cancelled = false;
    const controller = new AbortController();

    if (isSameOriginUrl(coverUrl)) {
      const img = new Image();
      img.crossOrigin = "anonymous";
      img.onload = () => {
        if (cancelled) return;
        try {
          const canvas = document.createElement("canvas");
          canvas.width = 24;
          canvas.height = 24;
          const ctx = canvas.getContext("2d", { willReadFrequently: true });
          if (!ctx) return;
          ctx.drawImage(img, 0, 0, 24, 24);
          const picked = dominantColorFromPixels(ctx.getImageData(0, 0, 24, 24).data);
          tintCache.set(coverUrl, picked);
          setTint(picked);
        } catch {
          // Keep current tint if canvas read fails.
        }
      };
      img.src = coverUrl;
    } else if (serverUrl) {
      const endpoint = `${serverUrl.replace(/\/$/, "")}/music/cover-tint?url=${encodeURIComponent(coverUrl)}`;
      const headers: HeadersInit | undefined = serverToken
        ? { Authorization: `Bearer ${serverToken}` }
        : undefined;
      void fetch(endpoint, { signal: controller.signal, headers })
        .then((res) => (res.ok ? (res.json() as Promise<RGB>) : null))
        .then((rgb) => {
          if (cancelled || !rgb || typeof rgb.r !== "number") return;
          const picked: RGB = {
            r: Math.max(0, Math.min(255, Math.round(rgb.r))),
            g: Math.max(0, Math.min(255, Math.round(rgb.g))),
            b: Math.max(0, Math.min(255, Math.round(rgb.b))),
          };
          tintCache.set(coverUrl, picked);
          setTint(picked);
        })
        .catch(() => {
          // Ignore aborted / offline requests; keep previous tint cleanly.
        });
    }

    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [serverUrl, coverUrl, parsed?.r, parsed?.g, parsed?.b, serverToken]);

  return tint ?? DEFAULT_TINT;
}

const VERT_SRC = `
attribute vec2 a_pos;
void main() {
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

// Exact WebGL port of mygo-music/internal/app/backdrop.go fogSource (5-octave fbm).
const FRAG_SRC = `
precision mediump float;
uniform vec2 u_res;
uniform float u_time;
uniform float u_bass;
uniform vec3 u_deep;
uniform vec3 u_fog;

float hash(vec2 p) {
  return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453);
}

float noise(vec2 p) {
  vec2 i = floor(p);
  vec2 f = fract(p);
  vec2 u = f * f * (3.0 - 2.0 * f);
  float a = hash(i);
  float b = hash(i + vec2(1.0, 0.0));
  float c = hash(i + vec2(0.0, 1.0));
  float d = hash(i + vec2(1.0, 1.0));
  return mix(mix(a, b, u.x), mix(c, d, u.x), u.y);
}

float fbm(vec2 p) {
  float v = 0.0;
  float amp = 0.5;
  for (int i = 0; i < 5; i++) {
    v += amp * noise(p);
    p = p * 2.03 + vec2(1.7, 9.2);
    amp *= 0.5;
  }
  return v;
}

void main() {
  vec2 pos = vec2(gl_FragCoord.x, u_res.y - gl_FragCoord.y);
  vec2 uv = pos / u_res;
  vec2 p = pos / max(u_res.y, 1.0) * 2.4;
  float t = u_time;
  vec2 rise = vec2(0.0, t * 0.1);
  vec2 q = vec2(
    fbm(p + rise + vec2(0.0, t * 0.04)),
    fbm(p + rise + vec2(5.2, 1.3) - vec2(t * 0.05, 0.0))
  );
  float f = fbm(p + rise + 0.9 * q);
  float bank = fbm(p * 0.45 + rise * 0.6 + vec2(3.7, 0.0));
  float cloud = smoothstep(0.3 - 0.06 * u_bass, 0.78, f) * (0.45 + 0.75 * smoothstep(0.3, 0.65, bank));
  float m = smoothstep(-0.1, 0.4, uv.y) * (1.0 - 0.5 * smoothstep(0.65, 1.0, uv.y));
  vec3 c = mix(u_deep, u_fog, min(cloud * m * (0.85 + 0.35 * u_bass), 1.0));

  float g = length((uv - vec2(0.5, 0.42)) * vec2(1.0, 1.25));
  c *= 1.08 - 0.45 * smoothstep(0.2, 0.85, g);

  float cell = max(u_res.y / 22.0, 16.0);
  vec2 sp = (pos + vec2(0.0, t * cell * 0.9)) / cell;
  vec2 id = floor(sp);
  float h = hash(id + vec2(3.1, 7.7));
  if (h > 0.93) {
    vec2 at = vec2(hash(id + vec2(1.3, 2.9)), hash(id + vec2(8.1, 4.3))) * 0.8 + 0.1;
    float d = length((fract(sp) - at) * cell) / max(cell * 0.05, 0.7);
    float glint = 0.5 + 0.5 * sin(t * (1.5 + 2.0 * h) + h * 40.0);
    c += vec3(0.75, 0.82, 1.0) * exp(-d * d) * glint * (0.25 + 0.3 * m);
  }
  gl_FragColor = vec4(c, 1.0);
}
`;

export function AmbientBackdrop({
  tint,
  coverUrl,
  playing,
  fog,
  engine,
}: {
  tint: RGB;
  coverUrl?: string;
  playing: boolean;
  fog: boolean;
  engine: MusicAudioEngine;
}) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [webglFailed, setWebglFailed] = useState(false);

  const targetRef = useRef({ tint, playing, fog });
  targetRef.current = { tint, playing, fog };

  useEffect(() => {
    if (!fog || webglFailed) return;
    const canvas = canvasRef.current;
    if (!canvas) return;
    const reduced = typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    const gl = canvas.getContext("webgl", { antialias: false, alpha: false, powerPreference: "low-power" });
    if (!gl) {
      setWebglFailed(true);
      return;
    }

    const compile = (type: number, src: string) => {
      const sh = gl.createShader(type);
      if (!sh) return null;
      gl.shaderSource(sh, src);
      gl.compileShader(sh);
      if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
        gl.deleteShader(sh);
        return null;
      }
      return sh;
    };
    const vs = compile(gl.VERTEX_SHADER, VERT_SRC);
    const fs = compile(gl.FRAGMENT_SHADER, FRAG_SRC);
    if (!vs || !fs) {
      setWebglFailed(true);
      return;
    }
    const prog = gl.createProgram()!;
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) {
      setWebglFailed(true);
      return;
    }
    gl.useProgram(prog);

    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const loc = gl.getAttribLocation(prog, "a_pos");
    gl.enableVertexAttribArray(loc);
    gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);

    const uRes = gl.getUniformLocation(prog, "u_res");
    const uTime = gl.getUniformLocation(prog, "u_time");
    const uBass = gl.getUniformLocation(prog, "u_bass");
    const uDeep = gl.getUniformLocation(prog, "u_deep");
    const uFog = gl.getUniformLocation(prog, "u_fog");

    const init = fogColors(targetRef.current.tint);
    let curDeep = [init.deep.r / 255, init.deep.g / 255, init.deep.b / 255];
    let curFog = [init.fog.r / 255, init.fog.g / 255, init.fog.b / 255];
    let drift = 1.5;
    let speed = targetRef.current.playing ? 1 : 0;
    let smoothBass = 0;
    let lastTs = performance.now();
    let lastPaint = 0;
    const bins = new Uint8Array(new ArrayBuffer(64));

    const resize = () => {
      // Exact div = 3 resolution from mygo-music/internal/app/backdrop.go.
      const w = Math.max(160, Math.round(window.innerWidth / 3));
      const h = Math.max(90, Math.round(window.innerHeight / 3));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
        gl.viewport(0, 0, w, h);
      }
    };
    resize();
    window.addEventListener("resize", resize);

    let raf = 0;
    const render = (now: number) => {
      raf = requestAnimationFrame(render);
      if (now - lastPaint < 31) return; // ~30fps cap matching backdropFrame
      lastPaint = now;
      const dt = Math.min(0.15, Math.max(0.001, (now - lastTs) / 1000));
      lastTs = now;

      const { tint: tRgb, playing: isPlaying } = targetRef.current;
      const wantSpeed = isPlaying && !reduced ? 1 : 0;
      speed += (wantSpeed - speed) * Math.min(1, 2.5 * dt);
      if (Math.abs(wantSpeed - speed) < 0.005) speed = wantSpeed;
      drift += speed * dt;

      let rawBass = 0;
      if (isPlaying && !reduced && engine.getFrequencyData(bins)) {
        for (let i = 0; i < 6; i++) rawBass += (bins[i] ?? 0) / 255;
        rawBass /= 6;
      }
      // Exact barState attack (18) / release (6) smoothing from ui_kit.go.
      const k = rawBass > smoothBass ? 18 : 6;
      smoothBass += (rawBass - smoothBass) * Math.min(1, k * dt);

      const want = fogColors(tRgb);
      // 700ms ease matching backdropFade.
      const ease = Math.min(1, dt * 4.2);
      curDeep = [
        curDeep[0]! + (want.deep.r / 255 - curDeep[0]!) * ease,
        curDeep[1]! + (want.deep.g / 255 - curDeep[1]!) * ease,
        curDeep[2]! + (want.deep.b / 255 - curDeep[2]!) * ease,
      ];
      curFog = [
        curFog[0]! + (want.fog.r / 255 - curFog[0]!) * ease,
        curFog[1]! + (want.fog.g / 255 - curFog[1]!) * ease,
        curFog[2]! + (want.fog.b / 255 - curFog[2]!) * ease,
      ];

      gl.uniform2f(uRes, canvas.width, canvas.height);
      gl.uniform1f(uTime, drift);
      gl.uniform1f(uBass, Math.min(1, smoothBass));
      gl.uniform3f(uDeep, curDeep[0]!, curDeep[1]!, curDeep[2]!);
      gl.uniform3f(uFog, curFog[0]!, curFog[1]!, curFog[2]!);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    };
    raf = requestAnimationFrame(render);

    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", resize);
      gl.deleteProgram(prog);
      gl.deleteShader(vs);
      gl.deleteShader(fs);
      gl.deleteBuffer(buf);
    };
  }, [engine, fog, webglFailed]);

  const { top, foot } = backdropColors(tint);

  return (
    <div aria-hidden className="pointer-events-none absolute inset-0 overflow-hidden bg-[#0b0b0d] [contain:strict]">
      {fog && !webglFailed ? (
        <canvas ref={canvasRef} className="size-full object-cover" />
      ) : (
        <>
          <div
            className="size-full transition-[background] duration-700"
            style={{
              background: `linear-gradient(180deg, ${rgbCss(top)} 0%, ${rgbCss(foot)} 100%)`,
            }}
          />
          {coverUrl && (
            <img
              src={coverUrl}
              alt=""
              className="absolute inset-0 size-full scale-125 object-cover opacity-10 blur-3xl saturate-150 transition-opacity duration-700"
            />
          )}
          {/* Matches drawBackdrop still-mode foot shading (0 at 0.55 -> 0.18 at 1.0) */}
          <div
            className="absolute inset-0"
            style={{
              background: "linear-gradient(180deg, rgba(0,0,0,0) 55%, rgba(0,0,0,0.18) 100%)",
            }}
          />
        </>
      )}
    </div>
  );
}

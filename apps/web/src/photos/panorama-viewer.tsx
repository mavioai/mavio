// True WebGL equirectangular 360° spherical panorama viewer for both 360°
// still photos and 360° home videos (G-03). Zero external dependencies, GPU
// ray-cast equirectangular projection, drag yaw/pitch, wheel FOV zoom, reset.
import type { ServerEntry } from "@mavio/client-ts";
import { useEffect, useRef, useState } from "react";

import { attachPhotoVideoSource, PhotoHlsVideo, resolvePhotoMediaObjectUrl } from "./hls-video.tsx";

interface Panorama360ViewerProps {
  src: string;
  fallbackUrl?: string;
  isVideo?: boolean;
  poster?: string;
  server?: ServerEntry;
  lockedToken?: string;
}

const VERT_SRC = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

const FRAG_SRC = `
precision highp float;
varying vec2 v_uv;
uniform sampler2D u_tex;
uniform float u_yaw;
uniform float u_pitch;
uniform float u_fov;
uniform float u_aspect;
const float PI = 3.14159265359;

void main() {
  float halfH = tan(u_fov * 0.5);
  float halfW = halfH * u_aspect;
  vec3 dir = normalize(vec3(v_uv.x * halfW, v_uv.y * halfH, 1.0));

  // Rotate by pitch (X) then yaw (Y).
  float cp = cos(u_pitch), sp = sin(u_pitch);
  vec3 d1 = vec3(dir.x, dir.y * cp - dir.z * sp, dir.y * sp + dir.z * cp);
  float cy = cos(u_yaw), sy = sin(u_yaw);
  vec3 d2 = vec3(d1.x * cy + d1.z * sy, d1.y, -d1.x * sy + d1.z * cy);

  float lon = atan(d2.x, d2.z);
  float lat = asin(clamp(d2.y, -1.0, 1.0));
  vec2 eq = vec2(0.5 + lon / (2.0 * PI), 0.5 - lat / PI);
  gl_FragColor = texture2D(u_tex, eq);
}
`;

export function Panorama360Viewer({
  src,
  fallbackUrl,
  isVideo = false,
  poster,
  server,
  lockedToken,
}: Panorama360ViewerProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const stateRef = useRef({ yaw: 0, pitch: 0, fov: (75 * Math.PI) / 180 });
  const dragRef = useRef<{ x: number; y: number; yaw: number; pitch: number } | null>(null);
  const [fallback2D, setFallback2D] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [paused, setPaused] = useState(false);

  useEffect(() => {
    setFallback2D(false);
    setLoadError(null);
    const canvas = canvasRef.current;
    if (!canvas || !src) return;
    const gl = canvas.getContext("webgl", { antialias: true, preserveDrawingBuffer: false });
    if (!gl) {
      setFallback2D(true);
      return;
    }

    const compile = (type: number, code: string) => {
      const sh = gl.createShader(type);
      if (!sh) return null;
      gl.shaderSource(sh, code);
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
      if (vs) gl.deleteShader(vs);
      if (fs) gl.deleteShader(fs);
      setFallback2D(true);
      return;
    }
    const prog = gl.createProgram()!;
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    gl.useProgram(prog);

    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const posLoc = gl.getAttribLocation(prog, "a_pos");
    gl.enableVertexAttribArray(posLoc);
    gl.vertexAttribPointer(posLoc, 2, gl.FLOAT, false, 0, 0);

    const uYaw = gl.getUniformLocation(prog, "u_yaw");
    const uPitch = gl.getUniformLocation(prog, "u_pitch");
    const uFov = gl.getUniformLocation(prog, "u_fov");
    const uAspect = gl.getUniformLocation(prog, "u_aspect");

    const tex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, tex);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);

    let ready = false;
    let rafId = 0;
    let detachVideo: (() => void) | null = null;
    let revokeImg: (() => void) | null = null;
    const ac = new AbortController();
    let vid: HTMLVideoElement | null = null;

    if (isVideo) {
      vid = document.createElement("video");
      vid.crossOrigin = "anonymous";
      vid.loop = true;
      vid.playsInline = true;
      vid.muted = false;
      if (poster) vid.poster = poster;
      videoRef.current = vid;
      const playNow = () => {
        void vid?.play().catch(() => {
          if (vid) {
            vid.muted = true;
            void vid.play().catch(() => {});
          }
        });
      };
      detachVideo = attachPhotoVideoSource(vid, src, {
        server,
        lockedToken,
        fallbackUrl,
        onManifestParsed: playNow,
        onError: (msg) => setLoadError(msg),
      });
      vid.addEventListener("loadeddata", () => {
        ready = true;
      });
      vid.addEventListener("error", () => {
        setLoadError("Unable to decode 360° video stream");
      });
    } else {
      void resolvePhotoMediaObjectUrl(src, server, lockedToken, ac.signal)
        .then(({ url, revoke }) => {
          if (ac.signal.aborted) {
            revoke();
            return;
          }
          revokeImg = revoke;
          const img = new Image();
          img.crossOrigin = "anonymous";
          img.onload = () => {
            if (ac.signal.aborted) return;
            gl.bindTexture(gl.TEXTURE_2D, tex);
            gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, img);
            ready = true;
          };
          img.onerror = () => {
            if (!ac.signal.aborted) {
              setLoadError("Unable to load 360° panorama texture");
              setFallback2D(true);
            }
          };
          img.src = url;
        })
        .catch((err) => {
          if (!ac.signal.aborted) {
            setLoadError(err instanceof Error ? err.message : "Failed to load 360° image");
          }
        });
    }

    const render = () => {
      rafId = requestAnimationFrame(render);
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const w = Math.max(1, Math.round(canvas.clientWidth * dpr));
      const h = Math.max(1, Math.round(canvas.clientHeight * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      if (!ready) return;
      if (isVideo && vid && vid.readyState >= 2) {
        gl.bindTexture(gl.TEXTURE_2D, tex);
        gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, vid);
      }
      gl.viewport(0, 0, canvas.width, canvas.height);
      gl.uniform1f(uYaw, stateRef.current.yaw);
      gl.uniform1f(uPitch, stateRef.current.pitch);
      gl.uniform1f(uFov, stateRef.current.fov);
      gl.uniform1f(uAspect, canvas.width / canvas.height);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    };
    rafId = requestAnimationFrame(render);

    return () => {
      ac.abort();
      cancelAnimationFrame(rafId);
      detachVideo?.();
      revokeImg?.();
      if (vid) {
        vid.pause();
        vid.removeAttribute("src");
        vid.load();
      }
      videoRef.current = null;
      gl.deleteTexture(tex);
      gl.deleteBuffer(buf);
      gl.deleteProgram(prog);
      gl.deleteShader(vs);
      gl.deleteShader(fs);
    };
  }, [fallbackUrl, isVideo, lockedToken, poster, server, src]);

  if (fallback2D) {
    return isVideo ? (
      <PhotoHlsVideo
        src={src}
        fallbackUrl={fallbackUrl}
        poster={poster}
        server={server}
        lockedToken={lockedToken}
        className="max-h-full max-w-full rounded-lg"
      />
    ) : (
      <img src={src} alt="360 Panorama" className="max-h-full max-w-full object-contain" />
    );
  }

  return (
    <div className="relative h-full w-full">
      {loadError && (
        <div className="pointer-events-auto absolute top-4 left-1/2 z-20 -translate-x-1/2 rounded-xl border border-rose-500/40 bg-black/80 px-3 py-1.5 text-xs text-rose-300">
          360° viewer error: {loadError}
        </div>
      )}
      <canvas
        ref={canvasRef}
        onPointerDown={(e) => {
          e.stopPropagation();
          (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
          dragRef.current = { x: e.clientX, y: e.clientY, yaw: stateRef.current.yaw, pitch: stateRef.current.pitch };
        }}
        onPointerMove={(e) => {
          e.stopPropagation();
          const d = dragRef.current;
          if (!d) return;
          const dx = e.clientX - d.x;
          const dy = e.clientY - d.y;
          stateRef.current.yaw = d.yaw - dx * 0.005;
          stateRef.current.pitch = Math.max(-1.45, Math.min(1.45, d.pitch + dy * 0.005));
        }}
        onPointerUp={(e) => {
          e.stopPropagation();
          dragRef.current = null;
        }}
        onWheel={(e) => {
          e.stopPropagation();
          e.preventDefault();
          const deg = (stateRef.current.fov * 180) / Math.PI + (e.deltaY > 0 ? 5 : -5);
          stateRef.current.fov = (Math.max(30, Math.min(110, deg)) * Math.PI) / 180;
        }}
        onDoubleClick={(e) => {
          e.stopPropagation();
          stateRef.current = { yaw: 0, pitch: 0, fov: (75 * Math.PI) / 180 };
        }}
        className="h-full w-full cursor-grab active:cursor-grabbing"
      />
      <div className="pointer-events-auto absolute bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-full border border-white/15 bg-black/70 px-3 py-1 text-xs text-white backdrop-blur-md">
        <span>360° Sphere · Drag to look · Scroll to zoom</span>
        {isVideo && (
          <button
            type="button"
            onClick={() => {
              const v = videoRef.current;
              if (!v) return;
              if (v.paused) {
                void v.play();
                setPaused(false);
              } else {
                v.pause();
                setPaused(true);
              }
            }}
            className="rounded-full bg-white/15 px-2 py-0.5 hover:bg-white/25"
          >
            {paused ? "Play" : "Pause"}
          </button>
        )}
        <button
          type="button"
          onClick={() => {
            stateRef.current = { yaw: 0, pitch: 0, fov: (75 * Math.PI) / 180 };
          }}
          className="rounded-full bg-white/15 px-2 py-0.5 hover:bg-white/25"
        >
          Reset View
        </button>
      </div>
    </div>
  );
}

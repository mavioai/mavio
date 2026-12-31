// Living-Room TV Cinema Slideshow (docs/photos.md §9):
// - Smooth Ken Burns pan/zoom over ambient extracted palette backdrop
// - Inline Live Photo & 4K Home Video playback
// - Capture Date, City/Country, and Face Age lower-third overlay
// - Seamless Mavio Music soundtrack integration with automatic Audio Ducking
//   whenever a Home Video or Live Photo audio track plays!
import {
  type PhotoAsset,
  PhotoMediaType,
  photoMediaUrl,
  type ServerEntry,
  usePhotoAssetDetail,
} from "@mavio/client-ts";
import Hls from "hls.js";
import { useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { useMusicPlayer } from "../music/music-context.tsx";

export interface CinemaSlideshowProps {
  server: ServerEntry;
  title: string;
  itemIds: string[];
  assets?: PhotoAsset[];
  initialIndex?: number;
  intervalMs?: number;
  lockedToken?: string;
  onClose: () => void;
}

export function CinemaSlideshow({
  server,
  title,
  itemIds,
  assets,
  initialIndex = 0,
  intervalMs = 6000,
  lockedToken,
  onClose,
}: CinemaSlideshowProps) {
  const [index, setIndex] = useState(Math.max(0, Math.min(initialIndex, itemIds.length - 1)));
  const [paused, setPaused] = useState(false);
  const [showHud, setShowHud] = useState(true);
  const [motionDone, setMotionDone] = useState(false);
  const videoRef = useRef<HTMLVideoElement>(null);
  const music = useMusicPlayer();
  const savedVolumeRef = useRef<number | null>(null);
  const setVolumeRef = useRef(music.setVolume);
  setVolumeRef.current = music.setVolume;
  const musicVolumeRef = useRef(music.volume);
  musicVolumeRef.current = music.volume;

  const itemId = itemIds[index];
  const preloaded = assets?.find((a) => a.itemId === itemId);
  const detail = usePhotoAssetDetail(server, itemId, lockedToken);
  const asset = detail.data?.asset ?? preloaded;

  const isVideo = asset?.mediaType === PhotoMediaType.VIDEO;
  const videoSrc = useMemo(() => {
    if (!asset || !isVideo) return "";
    return photoMediaUrl(server, asset.streamUrl || asset.originalUrl);
  }, [asset, isVideo, server]);

  useEffect(() => {
    const el = videoRef.current;
    if (!el || !videoSrc) return;
    if (videoSrc.includes(".m3u8") && Hls.isSupported()) {
      const hls = new Hls();
      hls.loadSource(videoSrc);
      hls.attachMedia(el);
      return () => hls.destroy();
    }
    el.src = videoSrc;
  }, [videoSrc]);
  const hasMotionVideo = !!(asset?.motionUrl && !isVideo);
  const playingInlineMotion = hasMotionVideo && !motionDone;

  useEffect(() => {
    setMotionDone(false);
  }, [itemId]);

  // Automatic Mavio Music Audio Ducking (P1-7): use stable refs so changing volume
  // never retriggers the unmount cleanup and never causes volume oscillation.
  const musicPlaying = music.playing;
  useEffect(() => {
    const shouldDuck = musicPlaying && (isVideo || playingInlineMotion);
    if (shouldDuck) {
      if (savedVolumeRef.current === null) {
        savedVolumeRef.current = musicVolumeRef.current;
      }
      setVolumeRef.current(Math.min(0.15, savedVolumeRef.current * 0.2));
    } else if (savedVolumeRef.current !== null) {
      setVolumeRef.current(savedVolumeRef.current);
      savedVolumeRef.current = null;
    }
  }, [playingInlineMotion, isVideo, musicPlaying]);

  useEffect(() => {
    return () => {
      if (savedVolumeRef.current !== null) {
        setVolumeRef.current(savedVolumeRef.current);
        savedVolumeRef.current = null;
      }
    };
  }, []);

  // Auto-advance timer for still photos (waits until inline Live Photo finishes).
  useEffect(() => {
    if (paused || isVideo || playingInlineMotion || itemIds.length <= 1) return;
    const timer = window.setTimeout(() => {
      setIndex((i) => (i + 1) % itemIds.length);
    }, intervalMs);
    return () => window.clearTimeout(timer);
  }, [index, intervalMs, isVideo, playingInlineMotion, itemIds.length, paused]);

  // Auto-hide HUD after 3.5s of inactivity for pure cinema immersion.
  useEffect(() => {
    if (!showHud) return;
    const timer = window.setTimeout(() => setShowHud(false), 3500);
    return () => window.clearTimeout(timer);
  }, [showHud, index]);

  // TV D-pad & keyboard navigation.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      setShowHud(true);
      if (e.key === "Escape" || e.key === "Backspace") {
        e.preventDefault();
        onClose();
      } else if (e.key === "ArrowRight") {
        e.preventDefault();
        setIndex((i) => (i + 1) % itemIds.length);
      } else if (e.key === "ArrowLeft") {
        e.preventDefault();
        setIndex((i) => (i - 1 + itemIds.length) % itemIds.length);
      } else if (e.key === " " || e.key === "Enter") {
        e.preventDefault();
        setPaused((p) => !p);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [itemIds.length, onClose]);

  const ambientBg = asset?.palette?.[0] ?? "#0c0d10";
  const accentGlow = asset?.palette?.[1] ?? "#1f2937";
  const captionDate = asset?.takenAt
    ? new Intl.DateTimeFormat(undefined, { year: "numeric", month: "long", day: "numeric" }).format(
        new Date(Number(asset.takenAt.seconds) * 1000),
      )
    : "";
  const captionLocation = [asset?.exif?.city, asset?.exif?.country].filter(Boolean).join(", ");
  const ageBadges = (asset?.faces ?? [])
    .filter((f) => f.personName && f.ageLabel)
    .map((f) => `${f.personName} (${f.ageLabel})`);

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onPointerMove={() => setShowHud(true)}
      className="fixed inset-0 z-50 flex items-center justify-center overflow-hidden bg-black text-white"
      style={{
        background: `radial-gradient(circle at 50% 45%, ${accentGlow}55 0%, ${ambientBg}cc 55%, #050608 100%)`,
      }}
    >
      {/* Progress bar across top */}
      <div className="pointer-events-none absolute inset-x-0 top-0 z-20 flex gap-1 px-6 pt-4">
        {itemIds.slice(0, 30).map((id, idx) => (
          <div key={id} className="h-1 flex-1 overflow-hidden rounded-full bg-white/20">
            <div
              className="h-full bg-white transition-all duration-300"
              style={{ width: idx < index ? "100%" : idx === index ? "100%" : "0%" }}
            />
          </div>
        ))}
      </div>

      {/* Top HUD */}
      <div
        className={`absolute inset-x-0 top-6 z-20 flex items-center justify-between px-8 py-4 transition-opacity duration-300 ${
          showHud ? "opacity-100" : "opacity-0 pointer-events-none"
        }`}
      >
        <div>
          <div className="type-title3 font-semibold drop-shadow">{title}</div>
          <div className="text-xs text-white/75">
            {index + 1} / {itemIds.length}
          </div>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => music.togglePlay()}
            className="flex items-center gap-2 rounded-full bg-black/50 px-4 py-2 text-xs font-medium backdrop-blur-md hover:bg-black/75"
          >
            <Icon name="music" size={16} />
            <span>{music.playing ? `${t("photos.soundtrack")} · Playing` : t("photos.soundtrack")}</span>
          </button>
          <button
            type="button"
            onClick={() => setPaused((p) => !p)}
            className="flex size-10 items-center justify-center rounded-full bg-black/50 backdrop-blur-md hover:bg-black/75"
          >
            <Icon name={paused ? "play" : "pause"} size={18} />
          </button>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="flex size-10 items-center justify-center rounded-full bg-black/50 backdrop-blur-md hover:bg-black/75"
          >
            <Icon name="close" size={18} />
          </button>
        </div>
      </div>

      {/* Cinema Frame: Web-safe H.264 SDR Home Video (with hls.js), inline Live/Motion Photo clip, or Ken Burns still (P2-02) */}
      {isVideo && videoSrc ? (
        <video
          key={asset.itemId}
          ref={videoRef}
          poster={asset.previewUrl ? photoMediaUrl(server, asset.previewUrl) : undefined}
          autoPlay
          playsInline
          onEnded={() => setIndex((i) => (i + 1) % itemIds.length)}
          className="max-h-full max-w-full object-contain shadow-2xl"
        />
      ) : playingInlineMotion && asset?.motionUrl ? (
        <video
          key={`motion-${asset.itemId}`}
          src={photoMediaUrl(server, asset.motionUrl)}
          poster={asset.previewUrl ? photoMediaUrl(server, asset.previewUrl) : undefined}
          autoPlay
          playsInline
          onEnded={() => setMotionDone(true)}
          onError={() => setMotionDone(true)}
          className="max-h-full max-w-full object-contain shadow-2xl"
        />
      ) : asset?.previewUrl || asset?.thumbUrl ? (
        <img
          key={itemId}
          src={photoMediaUrl(server, asset.previewUrl || asset.thumbUrl)}
          alt={asset.originalFileName ?? ""}
          className="max-h-full max-w-full object-contain shadow-2xl transition-transform duration-[6000ms] ease-linear"
          style={{ transform: paused ? "scale(1)" : "scale(1.06)" }}
        />
      ) : null}

      {/* Lower-third caption overlay (Date · Location · Age) */}
      <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-black/80 via-black/35 to-transparent px-10 pt-16 pb-8">
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div>
            {captionDate && <div className="type-title2 font-semibold drop-shadow">{captionDate}</div>}
            {(captionLocation || ageBadges.length > 0) && (
              <div className="mt-1 flex flex-wrap items-center gap-3 text-sm text-white/85">
                {captionLocation && (
                  <span className="inline-flex items-center gap-1">
                    <Icon name="map" size={15} /> {captionLocation}
                  </span>
                )}
                {ageBadges.map((b) => (
                  <span key={b} className="rounded-full bg-white/15 px-2.5 py-0.5 text-xs backdrop-blur-sm">
                    {b}
                  </span>
                ))}
              </div>
            )}
          </div>
          {asset?.exif?.description && (
            <p className="max-w-md text-right text-sm text-white/80 drop-shadow">{asset.exif.description}</p>
          )}
        </div>
      </div>
    </div>
  );
}

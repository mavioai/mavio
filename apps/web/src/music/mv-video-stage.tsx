// Embedded Music Video stage for FullPlayer (docs/music.md §6.1 / §7.2):
// Plays local/cloud KindMusicVideo items via PlaybackService (Direct / HLS)
// and streaming MVs via MusicDiscoverService.resolveOnlineMusicVideo
// (/music/video/<grant> progressive MP4, split-DASH remuxed fMP4, or HLS).
import { create } from "@bufbuild/protobuf";
import {
  capabilities,
  formatTrackTime,
  nativeHls,
  Playback,
  type ServerEntry,
  useServersStore,
} from "@mavio/client-ts";
import { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import {
  MusicDiscoverService,
  MusicStatsService,
  OnlineMusicTrackSchema,
  type OnlineMusicVideoQuality,
  type ResolveOnlineMusicVideoResponse,
} from "@mavio/proto/mavio/music/v1/music_pb";
import type Hls from "hls.js";
import { useCallback, useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";
import { MusicNextIcon, MusicPauseIcon, MusicPlayIcon, MusicPrevIcon } from "./music-icons.tsx";

export interface MvStageTarget {
  server: ServerEntry;
  localItemId?: string;
  pluginId?: string;
  mvId?: string;
  trackId?: string;
  localTrackId?: string;
  title: string;
  artist: string;
  audioDurationSec: number;
  initialAudioSec: number;
}

export interface MvPlaybackSnapshot {
  positionSec: number;
  durationSec: number;
  playing: boolean;
}

export function MusicVideoStage({
  target,
  volume,
  muted,
  onSnapshot,
  onEnded,
  onBackToAudio,
  onNext,
  onPrev,
}: {
  target: MvStageTarget;
  volume: number;
  muted: boolean;
  onSnapshot: (snap: MvPlaybackSnapshot) => void;
  onEnded: () => void;
  onBackToAudio: () => void;
  onNext: () => void;
  onPrev: () => void;
}) {
  const servers = useServersStore();
  const { current, onlineMeta } = useMusicPlayer();
  const videoRef = useRef<HTMLVideoElement>(null);
  const containerRef = useRef<HTMLDivElement>(null);

  const [maxHeight, setMaxHeight] = useState<number>(1080);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [resolved, setResolved] = useState<ResolveOnlineMusicVideoResponse | null>(null);
  const [qualities, setQualities] = useState<OnlineMusicVideoQuality[]>([]);
  const [activeLabel, setActiveLabel] = useState<string>("");
  const [sourceName, setSourceName] = useState<string>("");
  const [isPlaying, setIsPlaying] = useState(false);
  const [curSec, setCurSec] = useState(0);
  const [durSec, setDurSec] = useState(0);
  const [qualityOpen, setQualityOpen] = useState(false);

  const recordedRef = useRef(false);
  const appliedInitialSeekRef = useRef(false);

  // Sync volume & mute from MusicPlayerProvider into the video element.
  useEffect(() => {
    const el = videoRef.current;
    if (!el) return;
    el.volume = Math.max(0, Math.min(1, volume));
    el.muted = muted;
  }, [volume, muted]);

  // Resolve and attach either local PlaybackService or streaming /music/video/<grant>.
  useEffect(() => {
    let cancelled = false;
    let hls: Hls | undefined;
    let localPlayback: Playback | undefined;
    const el = videoRef.current;
    if (!el) return;

    setLoading(true);
    setError(null);
    setResolved(null);
    appliedInitialSeekRef.current = false;
    recordedRef.current = false;

    const attachStream = async (url: string, isHls: boolean) => {
      if (cancelled || !videoRef.current) return;
      const v = videoRef.current;
      v.pause();
      v.removeAttribute("src");
      v.load();

      if (isHls && !nativeHls()) {
        const { default: HlsJs } = await import("hls.js");
        if (cancelled || !videoRef.current) return;
        hls = new HlsJs({ enableWorker: true });
        hls.attachMedia(v);
        hls.on(HlsJs.Events.MEDIA_ATTACHED, () => {
          hls?.loadSource(url);
        });
        hls.on(HlsJs.Events.ERROR, (_, data) => {
          if (data.fatal && !cancelled) {
            setError(data.details || t("music.mvUnavailable"));
            setLoading(false);
          }
        });
      } else {
        v.src = url;
      }
      v.volume = Math.max(0, Math.min(1, volume));
      v.muted = muted;
      void v.play().catch(() => {});
    };

    const startLocalItem = async (itemId: string) => {
      const caps = capabilities();
      localPlayback = await Playback.start(
        servers,
        target.server,
        itemId,
        { capabilities: caps },
        () => ({
          positionMs: Math.round((videoRef.current?.currentTime ?? 0) * 1000),
          paused: videoRef.current?.paused ?? true,
        }),
      );
      if (cancelled) {
        await localPlayback.stop().catch(() => {});
        return;
      }
      setSourceName(t("music.sourceLocal"));
      setActiveLabel("");
      setQualities([]);
      await attachStream(localPlayback.url, localPlayback.hls);
    };

    void (async () => {
      try {
        if (target.localItemId) {
          await startLocalItem(target.localItemId);
          return;
        }
        const res = await servers.client(MusicDiscoverService, target.server).resolveOnlineMusicVideo({
          pluginId: target.pluginId ?? "",
          mvId: target.mvId ?? "",
          trackId: target.trackId ?? "",
          localTrackId: target.localTrackId ?? "",
          title: target.title,
          artist: target.artist,
          maxHeight,
          preferAudioOnly: false,
        });
        if (cancelled) return;
        setResolved(res);
        setQualities(res.qualities);
        setActiveLabel(res.resolutionLabel || (res.height > 0 ? `${res.height}p` : ""));
        setSourceName(res.sourceName || "");

        if (res.localItemId) {
          await startLocalItem(res.localItemId);
          return;
        }
        if (!res.streamPath) {
          setError(t("music.mvUnavailable"));
          setLoading(false);
          return;
        }
        const fullUrl = res.streamPath.startsWith("http")
          ? res.streamPath
          : `${target.server.url.replace(/\/$/, "")}${res.streamPath}`;
        const isHls = res.streamKind === "hls" || res.contentType.includes("mpegurl") || fullUrl.includes(".m3u8");
        await attachStream(fullUrl, isHls);
      } catch (e) {
        if (!cancelled) {
          setError(e instanceof Error ? e.message : t("music.mvUnavailable"));
          setLoading(false);
        }
      }
    })();

    return () => {
      cancelled = true;
      if (hls) {
        hls.destroy();
        hls = undefined;
      }
      if (localPlayback) {
        void localPlayback.stop().catch(() => {});
        localPlayback = undefined;
      }
      if (videoRef.current) {
        videoRef.current.pause();
        videoRef.current.removeAttribute("src");
        videoRef.current.load();
      }
    };
  }, [
    maxHeight,
    servers,
    target.artist,
    target.localItemId,
    target.localTrackId,
    target.mvId,
    target.pluginId,
    target.server,
    target.title,
    target.trackId,
  ]);

  const recordMvPlay = useCallback(
    (playedSec: number, totalSec: number, completed: boolean) => {
      if (recordedRef.current || playedSec < 15) return;
      recordedRef.current = true;
      const contentKind = totalSec >= 15 * 60 ? "concert" : "mv";
      const localId = target.localItemId || resolved?.localItemId || (!isOnlineTrackId(current?.id) ? current?.id : "");
      if (localId) {
        void servers
          .client(MusicStatsService, target.server)
          .recordPlayEvent({
            itemId: localId,
            durationPlayed: { seconds: BigInt(Math.round(playedSec)), nanos: 0 },
            completed,
            source: "mv",
            contentKind,
          })
          .catch(() => {});
        return;
      }
      const meta = current ? onlineMeta[current.id]?.track : undefined;
      const trackMsg = create(OnlineMusicTrackSchema, {
        pluginId: target.pluginId || meta?.pluginId || "",
        pluginName: meta?.pluginName || "",
        externalIdKey: meta?.externalIdKey || (target.pluginId || "").replace(/^dev\.mavio\.music-/, ""),
        externalId: target.mvId || target.trackId || meta?.externalId || "",
        title: target.title,
        artist: target.artist,
        album: meta?.album || "",
        coverUrl: meta?.coverUrl || "",
        durationMs: BigInt(Math.round(totalSec * 1000)),
        kind: "video",
        mvId: target.mvId || meta?.mvId || "",
        isVideo: true,
      });
      void servers
        .client(MusicStatsService, target.server)
        .recordOnlinePlayEvent({
          track: trackMsg,
          durationPlayed: { seconds: BigInt(Math.round(playedSec)), nanos: 0 },
          completed,
          source: "mv",
          contentKind,
        })
        .catch(() => {});
    },
    [current, onlineMeta, resolved?.localItemId, servers, target],
  );

  const togglePlay = useCallback(() => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) void v.play().catch(() => {});
    else v.pause();
  }, []);

  const toggleFullscreen = useCallback(() => {
    const el = containerRef.current;
    if (!el) return;
    if (document.fullscreenElement) {
      void document.exitFullscreen().catch(() => {});
    } else {
      void el.requestFullscreen?.().catch(() => {});
    }
  }, []);

  const handleLoadedMetadata = () => {
    const v = videoRef.current;
    if (!v) return;
    setLoading(false);
    const d = Number.isFinite(v.duration) && v.duration > 0 ? v.duration : Number(resolved?.durationMs ?? 0n) / 1000;
    setDurSec(d);
    // Smart handoff: if MV duration is within ±5s of studio audio, sync timestamp!
    if (!appliedInitialSeekRef.current && target.initialAudioSec > 0.5 && target.audioDurationSec > 0 && d > 0) {
      if (Math.abs(d - target.audioDurationSec) <= 5 && target.initialAudioSec < d - 1) {
        v.currentTime = target.initialAudioSec;
        setCurSec(target.initialAudioSec);
      }
      appliedInitialSeekRef.current = true;
    }
  };

  const handleTimeUpdate = () => {
    const v = videoRef.current;
    if (!v) return;
    const tSec = v.currentTime || 0;
    const dSec = Number.isFinite(v.duration) && v.duration > 0 ? v.duration : durSec;
    setCurSec(tSec);
    if (dSec > 0 && dSec !== durSec) setDurSec(dSec);
    onSnapshot({ positionSec: tSec, durationSec: dSec, playing: !v.paused });
    if (dSec > 0 && tSec >= Math.min(dSec * 0.5, 240)) {
      recordMvPlay(tSec, dSec, false);
    }
  };

  const handleEnded = () => {
    setIsPlaying(false);
    recordMvPlay(durSec || curSec, durSec || curSec, true);
    onEnded();
  };

  const pct = durSec > 0 ? Math.min(100, (curSec / durSec) * 100) : 0;

  return (
    <div
      ref={containerRef}
      className="relative z-10 mx-auto flex min-h-0 w-full max-w-[1280px] flex-1 flex-col items-center justify-center gap-4 px-6 pt-20 pb-6 sm:px-[72px]"
    >
      <div className="relative flex aspect-video w-full max-h-[68vh] items-center justify-center overflow-hidden rounded-2xl bg-black shadow-2xl ring-1 ring-white/12">
        <video
          ref={videoRef}
          playsInline
          onClick={togglePlay}
          onLoadedMetadata={handleLoadedMetadata}
          onCanPlay={() => setLoading(false)}
          onPlay={() => {
            setIsPlaying(true);
            setLoading(false);
          }}
          onPause={() => setIsPlaying(false)}
          onTimeUpdate={handleTimeUpdate}
          onEnded={handleEnded}
          onError={() => {
            setError(t("music.mvUnavailable"));
            setLoading(false);
          }}
          className="size-full cursor-pointer object-contain bg-black"
        />

        {loading && !error && (
          <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/55 backdrop-blur-xs">
            <div className="size-8 animate-spin rounded-full border-2 border-white/25 border-t-white" />
            <span className="text-sm font-medium text-white/85">{t("music.mvLoading")}</span>
          </div>
        )}

        {error && (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/75 p-6 text-center">
            <Icon name="movies" size={32} className="text-white/50" />
            <p className="max-w-md text-sm text-white/80">{error}</p>
            <button
              type="button"
              onClick={onBackToAudio}
              className="rounded-full bg-white/16 px-4 py-1.5 text-xs font-semibold text-white hover:bg-white/24"
            >
              {t("music.mvBackToAudio")}
            </button>
          </div>
        )}

        {/* Top-right resolution & source badge overlay */}
        {(sourceName || activeLabel) && !error && (
          <div className="pointer-events-none absolute top-3 right-3 flex items-center gap-1.5">
            {sourceName && (
              <span className="rounded-full bg-black/60 px-2.5 py-0.5 text-[11px] font-medium text-white/85 backdrop-blur-md">
                {sourceName}
              </span>
            )}
            {activeLabel && (
              <span className="rounded-full bg-white/18 px-2 py-0.5 text-[11px] font-semibold text-white backdrop-blur-md">
                {activeLabel}
              </span>
            )}
          </div>
        )}
      </div>

      {/* Unified MV transport & scrubber bar */}
      <div className="flex w-full max-w-[960px] flex-col gap-2.5">
        <div className="flex items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="truncate text-base font-semibold text-white">{target.title}</div>
            <div className="truncate text-xs text-white/65">{target.artist}</div>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            {qualities.length > 1 && (
              <div className="relative">
                <button
                  type="button"
                  onClick={() => setQualityOpen((v) => !v)}
                  className="rounded-full bg-white/12 px-3 py-1 text-xs font-semibold text-white/90 hover:bg-white/20"
                >
                  {activeLabel || t("music.mvQuality")}
                </button>
                {qualityOpen && (
                  <div className="absolute right-0 bottom-9 z-40 min-w-[110px] rounded-xl border border-white/12 bg-[#16161a]/95 p-1 shadow-xl backdrop-blur-xl">
                    {qualities.map((q) => (
                      <button
                        key={q.height}
                        type="button"
                        onClick={() => {
                          setMaxHeight(q.height);
                          setQualityOpen(false);
                        }}
                        className={`flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-xs ${
                          q.height === (resolved?.height || maxHeight)
                            ? "bg-white/16 font-semibold text-white"
                            : "text-white/75 hover:bg-white/10 hover:text-white"
                        }`}
                      >
                        <span>{q.label || `${q.height}p`}</span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}
            <button
              type="button"
              onClick={toggleFullscreen}
              aria-label="Fullscreen"
              className="flex size-8 items-center justify-center rounded-full bg-white/10 text-white/80 hover:bg-white/20 hover:text-white"
            >
              <Icon name="fullScreen" size={16} />
            </button>
          </div>
        </div>

        {/* Video scrubber */}
        <div className="flex items-center gap-3">
          <span className="w-11 text-right text-[11.5px] text-white/65 tabular-nums">
            {formatTrackTime(Math.round(curSec * 1000))}
          </span>
          <input
            type="range"
            min={0}
            max={Math.max(durSec, 1)}
            step={0.25}
            value={Math.min(curSec, Math.max(durSec, 1))}
            onChange={(e) => {
              const sec = Number(e.target.value);
              if (videoRef.current) videoRef.current.currentTime = sec;
              setCurSec(sec);
            }}
            aria-label="Seek video"
            style={{
              background: `linear-gradient(to right, rgba(255,255,255,0.92) ${pct}%, rgba(255,255,255,0.22) ${pct}%)`,
            }}
            className="h-1.5 flex-1 cursor-pointer appearance-none rounded-full accent-white"
          />
          <span className="w-11 text-[11.5px] text-white/65 tabular-nums">
            {formatTrackTime(Math.round(durSec * 1000))}
          </span>
        </div>

        {/* Play / Prev / Next controls */}
        <div className="flex items-center justify-center gap-6">
          <button
            type="button"
            onClick={onPrev}
            aria-label={t("player.previous")}
            className="flex size-10 items-center justify-center rounded-full text-white/80 transition hover:bg-white/10 hover:text-white"
          >
            <MusicPrevIcon size={20} />
          </button>
          <button
            type="button"
            onClick={togglePlay}
            aria-label={isPlaying ? t("player.pause") : t("player.play")}
            className="flex size-12 items-center justify-center rounded-full bg-white text-black shadow-lg transition hover:scale-105"
          >
            {isPlaying ? <MusicPauseIcon size={22} /> : <MusicPlayIcon size={22} />}
          </button>
          <button
            type="button"
            onClick={onNext}
            aria-label={t("player.next")}
            className="flex size-10 items-center justify-center rounded-full text-white/80 transition hover:bg-white/10 hover:text-white"
          >
            <MusicNextIcon size={20} />
          </button>
        </div>
      </div>
    </div>
  );
}

export function isConcertDurationMs(ms: number): boolean {
  return ms >= 15 * 60 * 1000;
}

export function isMusicVideoItem(kind: ItemKind | undefined): boolean {
  return kind === ItemKind.MUSIC_VIDEO;
}

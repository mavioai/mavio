// Persistent Music Video stage for FullPlayer & compact floating PiP
// (docs/music.md §6.1 / §6.4 / §7.2):
// Hosted inside MusicPlayerProvider so dismissing FullPlayer on >5s story MVs or
// standalone local KindMusicVideo items NEVER unmounts <video> or interrupts playback.
// Plays local/cloud KindMusicVideo items via PlaybackService (Direct / HLS) and
// streaming MVs via MusicDiscoverService.resolveOnlineMusicVideo.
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
import { useQueryClient } from "@tanstack/react-query";
import type Hls from "hls.js";
import { useCallback, useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { VolumePopoverButton } from "./comet-scrubber.tsx";
import { isOnlineTrackId, type MusicPlayMode, useMusicPlayer } from "./music-context.tsx";
import {
  MusicNextIcon,
  MusicPauseIcon,
  MusicPlayIcon,
  MusicPrevIcon,
  MusicRepeatIcon,
  MusicShuffleIcon,
} from "./music-icons.tsx";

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
  buffering?: boolean;
}

/** Imperative bridge registered into MusicPlayerProvider so Space, MediaSession,
 *  FullPlayer controls, MiniPlayer, and Jam sync drive <video> directly with zero Double-Play. */
export interface MvVideoController {
  play: () => Promise<void>;
  pause: () => void;
  seek: (sec: number) => void;
  setVolume: (vol: number) => void;
  setMuted: (muted: boolean) => void;
  getPositionMs: () => number;
  getDurationMs: () => number;
  isPaused: () => boolean;
  requestPiP: () => Promise<boolean>;
  exitPiP: () => Promise<void>;
}

export function MusicVideoStage({
  target,
  compact = false,
  hasPairedAudio = true,
  inJam = false,
  volume,
  muted,
  playMode,
  onRegisterController,
  onSnapshot,
  onEnded,
  onExpand,
  onBackToAudio,
  onJamStoryBlocked,
  onTogglePlay,
  onSeek,
  onNext,
  onPrev,
  onCyclePlayMode,
  onSetVolume,
  onToggleMute,
}: {
  target: MvStageTarget;
  compact?: boolean;
  hasPairedAudio?: boolean;
  inJam?: boolean;
  volume: number;
  muted: boolean;
  playMode: MusicPlayMode;
  onRegisterController: (ctrl: MvVideoController | null) => void;
  onSnapshot: (snap: MvPlaybackSnapshot) => void;
  onEnded: () => void;
  onExpand: () => void;
  onBackToAudio: () => void;
  onJamStoryBlocked?: () => void;
  onTogglePlay: () => void;
  onSeek: (ms: number) => void;
  onNext: () => void;
  onPrev: () => void;
  onCyclePlayMode: () => void;
  onSetVolume: (v: number) => void;
  onToggleMute: () => void;
}) {
  const servers = useServersStore();
  const qc = useQueryClient();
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

  const appliedInitialSeekRef = useRef(false);
  // For split-DASH piped streams (/music/video/{token}?start=<sec>), track the
  // server-side start offset and full known duration so ±5s audio->MV handoff
  // and arbitrary forward/backward seeking work cleanly (R2-4).
  const dashBaseUrlRef = useRef<string | null>(null);
  const streamOffsetSecRef = useRef<number>(0);
  const knownTotalDurSecRef = useRef<number>(0);
  const listenRef = useRef<{
    lastPosSec: number;
    watchedSec: number;
    durSec: number;
    reported: boolean;
  }>({ lastPosSec: 0, watchedSec: 0, durSec: 0, reported: false });

  const latestPropsRef = useRef({
    target,
    current,
    onlineMeta,
    resolved,
    volume,
    muted,
    inJam,
    hasPairedAudio,
    onSnapshot,
    onJamStoryBlocked,
  });
  latestPropsRef.current = {
    target,
    current,
    onlineMeta,
    resolved,
    volume,
    muted,
    inJam,
    hasPairedAudio,
    onSnapshot,
    onJamStoryBlocked,
  };

  // Register imperative controller bridge so MusicPlayerProvider routes all play/pause/seek/volume/MediaSession here.
  useEffect(() => {
    const ctrl: MvVideoController = {
      play: async () => {
        const v = videoRef.current;
        if (!v) return;
        await v.play();
      },
      pause: () => {
        videoRef.current?.pause();
      },
      seek: (sec: number) => {
        const v = videoRef.current;
        if (!v) return;
        const totalDur =
          knownTotalDurSecRef.current > 0
            ? knownTotalDurSecRef.current
            : Number.isFinite(v.duration) && v.duration > 0
              ? streamOffsetSecRef.current + v.duration
              : listenRef.current.durSec;
        const clamped = Math.max(0, totalDur > 0 ? Math.min(sec, totalDur) : sec);
        const dashBase = dashBaseUrlRef.current;
        if (dashBase) {
          const rel = clamped - streamOffsetSecRef.current;
          const bufferedEnd = v.buffered.length > 0 ? v.buffered.end(v.buffered.length - 1) : 0;
          if (rel >= 0 && rel <= bufferedEnd - 0.1) {
            v.currentTime = rel;
            setCurSec(clamped);
          } else {
            streamOffsetSecRef.current = clamped;
            listenRef.current.lastPosSec = clamped;
            setCurSec(clamped);
            setLoading(true);
            const sep = dashBase.includes("?") ? "&" : "?";
            v.src = clamped > 0.25 ? `${dashBase}${sep}start=${clamped.toFixed(3)}` : dashBase;
            v.volume = Math.max(0, Math.min(1, latestPropsRef.current.volume));
            v.muted = latestPropsRef.current.muted;
            void v.play().catch(() => {});
          }
        } else {
          v.currentTime = clamped;
          setCurSec(clamped);
        }
        latestPropsRef.current.onSnapshot({
          positionSec: clamped,
          durationSec: totalDur,
          playing: !v.paused,
          buffering: false,
        });
      },
      setVolume: (vol: number) => {
        const v = videoRef.current;
        if (v) v.volume = Math.max(0, Math.min(1, vol));
      },
      setMuted: (m: boolean) => {
        const v = videoRef.current;
        if (v) v.muted = m;
      },
      getPositionMs: () => Math.round((streamOffsetSecRef.current + (videoRef.current?.currentTime ?? 0)) * 1000),
      getDurationMs: () => {
        if (knownTotalDurSecRef.current > 0) return Math.round(knownTotalDurSecRef.current * 1000);
        const d = videoRef.current?.duration;
        if (d !== undefined && Number.isFinite(d) && d > 0) {
          return Math.round((streamOffsetSecRef.current + d) * 1000);
        }
        return Math.round(listenRef.current.durSec * 1000);
      },
      isPaused: () => videoRef.current?.paused ?? true,
      requestPiP: async () => {
        const v = videoRef.current as (HTMLVideoElement & { requestPictureInPicture?: () => Promise<unknown> }) | null;
        if (!v || !document.pictureInPictureEnabled || typeof v.requestPictureInPicture !== "function") return false;
        if (document.pictureInPictureElement === v) return true;
        try {
          await v.requestPictureInPicture();
          return true;
        } catch {
          return false;
        }
      },
      exitPiP: async () => {
        if (document.pictureInPictureElement && typeof document.exitPictureInPicture === "function") {
          try {
            await document.exitPictureInPicture();
          } catch {
            // ignore
          }
        }
      },
    };
    onRegisterController(ctrl);
    return () => {
      onRegisterController(null);
      if (document.pictureInPictureElement === videoRef.current && typeof document.exitPictureInPicture === "function") {
        void document.exitPictureInPicture().catch(() => {});
      }
    };
  }, [onRegisterController]);

  // Sync volume & mute from MusicPlayerProvider into the video element.
  useEffect(() => {
    const el = videoRef.current;
    if (!el) return;
    el.volume = Math.max(0, Math.min(1, volume));
    el.muted = muted;
  }, [volume, muted]);

  const flushMvPlay = useCallback(
    (reachedEnd: boolean) => {
      const st = listenRef.current;
      if (st.reported) return;
      const p = latestPropsRef.current;
      const totalSec = st.durSec > 0 ? st.durSec : Number(p.resolved?.durationMs ?? 0n) / 1000;
      let playedSec = st.watchedSec;
      if (reachedEnd) {
        playedSec = Math.max(playedSec, totalSec > 0 ? totalSec : st.lastPosSec);
      } else if (playedSec <= 0 && st.lastPosSec > 0) {
        playedSec = st.lastPosSec;
      }
      if (totalSec > 0 && playedSec > totalSec * 1.05) {
        playedSec = totalSec;
      }
      const scrobbleAtSec = totalSec > 0 ? Math.min(Math.max(totalSec * 0.5, Math.min(totalSec * 0.8, 15)), 240) : 30;
      const completed =
        (reachedEnd && (playedSec >= 5 || (totalSec > 0 && playedSec >= totalSec * 0.5))) || playedSec >= scrobbleAtSec;
      if (!completed && playedSec < 15) return;

      st.reported = true;
      const contentKind = totalSec >= 15 * 60 ? "concert" : "mv";
      const srv = p.target.server;
      const localId =
        p.target.localItemId || p.resolved?.localItemId || (!isOnlineTrackId(p.current?.id) ? p.current?.id : "");
      if (localId) {
        void servers
          .client(MusicStatsService, srv)
          .recordPlayEvent({
            itemId: localId,
            durationPlayed: { seconds: BigInt(Math.max(1, Math.round(playedSec))), nanos: 0 },
            completed,
            source: "mv",
            contentKind,
          })
          .then(() => qc.invalidateQueries({ queryKey: ["server", srv.id, "music", "stats"] }))
          .catch(() => {});
        return;
      }
      const meta = p.current ? p.onlineMeta[p.current.id]?.track : undefined;
      const trackMsg = create(OnlineMusicTrackSchema, {
        pluginId: p.target.pluginId || meta?.pluginId || "",
        pluginName: meta?.pluginName || "",
        externalIdKey: meta?.externalIdKey || (p.target.pluginId || "").replace(/^dev\.mavio\.music-/, ""),
        externalId: p.target.mvId || p.target.trackId || meta?.externalId || "",
        title: p.target.title,
        artist: p.target.artist,
        album: meta?.album || "",
        coverUrl: meta?.coverUrl || "",
        durationMs: BigInt(Math.max(0, Math.round(totalSec * 1000))),
        kind: "video",
        mvId: p.target.mvId || meta?.mvId || "",
        isVideo: true,
      });
      void servers
        .client(MusicStatsService, srv)
        .recordOnlinePlayEvent({
          track: trackMsg,
          durationPlayed: { seconds: BigInt(Math.max(1, Math.round(playedSec))), nanos: 0 },
          completed,
          source: "mv",
          contentKind,
        })
        .then(() => qc.invalidateQueries({ queryKey: ["server", srv.id, "music", "stats"] }))
        .catch(() => {});
    },
    [qc, servers],
  );

  // Flush MV stats on page unload as well.
  useEffect(() => {
    const onPageHide = () => flushMvPlay(false);
    window.addEventListener("pagehide", onPageHide);
    return () => window.removeEventListener("pagehide", onPageHide);
  }, [flushMvPlay]);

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
    setCurSec(0);
    setDurSec(0);
    appliedInitialSeekRef.current = false;
    dashBaseUrlRef.current = null;
    streamOffsetSecRef.current = 0;
    knownTotalDurSecRef.current = 0;
    listenRef.current = { lastPosSec: 0, watchedSec: 0, durSec: 0, reported: false };
    latestPropsRef.current.onSnapshot({ positionSec: 0, durationSec: 0, playing: false, buffering: true });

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
            latestPropsRef.current.onSnapshot({ positionSec: 0, durationSec: 0, playing: false, buffering: false });
          }
        });
      } else {
        v.src = url;
      }
      v.volume = Math.max(0, Math.min(1, latestPropsRef.current.volume));
      v.muted = latestPropsRef.current.muted;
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

        // Jam guard (P2-1): if we are in a synced Jam room on an audio track and
        // the resolved MV duration diverges by >5s from studio audio, reject
        // unilateral local video switch to prevent 3s host-clock snapback.
        const resDurSec = Number(res.durationMs ?? 0n) / 1000;
        if (
          latestPropsRef.current.inJam &&
          latestPropsRef.current.hasPairedAudio &&
          target.audioDurationSec > 0 &&
          resDurSec > 0 &&
          Math.abs(resDurSec - target.audioDurationSec) > 5
        ) {
          latestPropsRef.current.onJamStoryBlocked?.();
          return;
        }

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
        const isDashSeparate = res.streamKind === "dash_separate";
        if (resDurSec > 0) {
          knownTotalDurSecRef.current = resDurSec;
          listenRef.current.durSec = resDurSec;
          setDurSec(resDurSec);
        }
        let attachUrl = fullUrl;
        if (isDashSeparate) {
          dashBaseUrlRef.current = fullUrl;
          // Apply ±5s synced audio->MV handoff via server-side ?start=<sec>
          // so split-DASH streams land at the exact timestamp immediately (R2-4).
          if (
            target.initialAudioSec > 0.5 &&
            target.audioDurationSec > 0 &&
            resDurSec > 0 &&
            Math.abs(resDurSec - target.audioDurationSec) <= 5 &&
            target.initialAudioSec < resDurSec - 1
          ) {
            streamOffsetSecRef.current = target.initialAudioSec;
            listenRef.current.lastPosSec = target.initialAudioSec;
            appliedInitialSeekRef.current = true;
            setCurSec(target.initialAudioSec);
            const sep = fullUrl.includes("?") ? "&" : "?";
            attachUrl = `${fullUrl}${sep}start=${target.initialAudioSec.toFixed(3)}`;
          }
        }
        await attachStream(attachUrl, isHls);
      } catch (e) {
        if (!cancelled) {
          setError(e instanceof Error ? e.message : t("music.mvUnavailable"));
          setLoading(false);
          latestPropsRef.current.onSnapshot({ positionSec: 0, durationSec: 0, playing: false, buffering: false });
        }
      }
    })();

    return () => {
      cancelled = true;
      flushMvPlay(false);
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
    flushMvPlay,
    maxHeight,
    servers,
    target.artist,
    target.audioDurationSec,
    target.localItemId,
    target.localTrackId,
    target.mvId,
    target.pluginId,
    target.server,
    target.title,
    target.trackId,
  ]);

  const toggleFullscreen = useCallback(() => {
    const el = containerRef.current;
    if (!el) return;
    if (document.fullscreenElement) {
      void document.exitFullscreen().catch(() => {});
    } else {
      void el.requestFullscreen?.().catch(() => {});
    }
  }, []);

  const togglePiP = useCallback(() => {
    const v = videoRef.current as (HTMLVideoElement & { requestPictureInPicture?: () => Promise<unknown> }) | null;
    if (!v || !document.pictureInPictureEnabled) return;
    if (document.pictureInPictureElement === v) {
      void document.exitPictureInPicture?.().catch(() => {});
    } else {
      void v.requestPictureInPicture?.().catch(() => {});
    }
  }, []);

  const handleLoadedMetadata = () => {
    const v = videoRef.current;
    if (!v) return;
    setLoading(false);
    const offset = streamOffsetSecRef.current;
    const d =
      knownTotalDurSecRef.current > 0
        ? knownTotalDurSecRef.current
        : Number.isFinite(v.duration) && v.duration > 0
          ? offset + v.duration
          : Number(resolved?.durationMs ?? 0n) / 1000;
    setDurSec(d);
    listenRef.current.durSec = d;

    // Jam guard for local MVs whose duration only becomes known at loadedmetadata.
    if (
      latestPropsRef.current.inJam &&
      latestPropsRef.current.hasPairedAudio &&
      target.audioDurationSec > 0 &&
      d > 0 &&
      Math.abs(d - target.audioDurationSec) > 5
    ) {
      v.pause();
      latestPropsRef.current.onJamStoryBlocked?.();
      return;
    }

    // Smart handoff: if MV duration is within ±5s of studio audio, sync timestamp!
    if (
      !dashBaseUrlRef.current &&
      !appliedInitialSeekRef.current &&
      target.initialAudioSec > 0.5 &&
      target.audioDurationSec > 0 &&
      d > 0
    ) {
      if (Math.abs(d - target.audioDurationSec) <= 5 && target.initialAudioSec < d - 1) {
        v.currentTime = target.initialAudioSec;
        setCurSec(target.initialAudioSec);
        listenRef.current.lastPosSec = target.initialAudioSec;
      }
      appliedInitialSeekRef.current = true;
    }
    onSnapshot({ positionSec: offset + (v.currentTime || 0), durationSec: d, playing: !v.paused, buffering: false });
  };

  const handleTimeUpdate = () => {
    const v = videoRef.current;
    if (!v) return;
    const offset = streamOffsetSecRef.current;
    const tSec = offset + (v.currentTime || 0);
    const dSec =
      knownTotalDurSecRef.current > 0
        ? knownTotalDurSecRef.current
        : Number.isFinite(v.duration) && v.duration > 0
          ? offset + v.duration
          : durSec;
    const delta = tSec - listenRef.current.lastPosSec;
    if (delta > 0 && delta < 5) {
      listenRef.current.watchedSec += delta;
    }
    listenRef.current.lastPosSec = tSec;
    if (dSec > 0) {
      listenRef.current.durSec = dSec;
      if (dSec !== durSec) setDurSec(dSec);
    }
    setCurSec(tSec);
    onSnapshot({ positionSec: tSec, durationSec: dSec, playing: !v.paused, buffering: false });
  };

  const handleEnded = () => {
    setIsPlaying(false);
    const dSec = durSec || curSec;
    onSnapshot({ positionSec: dSec, durationSec: dSec, playing: false, buffering: false });
    flushMvPlay(true);
    onEnded();
  };

  const pct = durSec > 0 ? Math.min(100, (curSec / durSec) * 100) : 0;
  const supportsPiP = typeof document !== "undefined" && !!document.pictureInPictureEnabled;

  // Render a SINGLE persistent DOM tree so toggling between FullPlayer and
  // compact floating PiP NEVER unmounts or resets <video>!
  return (
    <div
      ref={containerRef}
      className={
        compact
          ? "fixed right-5 bottom-24 z-[55] flex w-72 flex-col overflow-hidden rounded-2xl border border-white/15 bg-[#111115]/95 shadow-2xl backdrop-blur-xl transition-all duration-200"
          : "fixed inset-x-0 top-20 bottom-0 z-[52] mx-auto flex w-full max-w-[1280px] flex-col items-center justify-center gap-4 px-6 pb-6 sm:px-[72px]"
      }
    >
      <div
        className={
          compact
            ? "group relative flex aspect-video w-full items-center justify-center overflow-hidden bg-black"
            : "relative flex aspect-video w-full max-h-[66vh] items-center justify-center overflow-hidden rounded-2xl bg-black shadow-2xl ring-1 ring-white/12"
        }
      >
        <video
          ref={videoRef}
          playsInline
          onClick={compact ? onExpand : onTogglePlay}
          onLoadedMetadata={handleLoadedMetadata}
          onWaiting={() => {
            setLoading(true);
            onSnapshot({ positionSec: curSec, durationSec: durSec, playing: isPlaying, buffering: true });
          }}
          onCanPlay={() => {
            setLoading(false);
            const pos = videoRef.current ? streamOffsetSecRef.current + (videoRef.current.currentTime || 0) : curSec;
            onSnapshot({
              positionSec: pos,
              durationSec: knownTotalDurSecRef.current || durSec,
              playing: !(videoRef.current?.paused ?? true),
              buffering: false,
            });
          }}
          onPlay={() => {
            setIsPlaying(true);
            setLoading(false);
            const pos = videoRef.current ? streamOffsetSecRef.current + (videoRef.current.currentTime || 0) : curSec;
            onSnapshot({
              positionSec: pos,
              durationSec: knownTotalDurSecRef.current || durSec,
              playing: true,
              buffering: false,
            });
          }}
          onPause={() => {
            setIsPlaying(false);
            const pos = videoRef.current ? streamOffsetSecRef.current + (videoRef.current.currentTime || 0) : curSec;
            onSnapshot({
              positionSec: pos,
              durationSec: knownTotalDurSecRef.current || durSec,
              playing: false,
              buffering: false,
            });
          }}
          onTimeUpdate={handleTimeUpdate}
          onEnded={handleEnded}
          onError={() => {
            setError(t("music.mvUnavailable"));
            setLoading(false);
            onSnapshot({ positionSec: curSec, durationSec: durSec, playing: false, buffering: false });
          }}
          className="size-full cursor-pointer bg-black object-contain"
        />

        {loading && !error && (
          <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/55 backdrop-blur-xs">
            <div className="size-7 animate-spin rounded-full border-2 border-white/25 border-t-white" />
            {!compact && <span className="text-sm font-medium text-white/85">{t("music.mvLoading")}</span>}
          </div>
        )}

        {error && (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/75 p-4 text-center">
            <Icon name="movies" size={compact ? 22 : 32} className="text-white/50" />
            <p className="max-w-md text-xs text-white/80 sm:text-sm">{error}</p>
            {hasPairedAudio && (
              <button
                type="button"
                onClick={onBackToAudio}
                className="rounded-full bg-white/16 px-3.5 py-1 text-xs font-semibold text-white hover:bg-white/24"
              >
                {t("music.mvBackToAudio")}
              </button>
            )}
          </div>
        )}

        {/* Compact PiP hover controls */}
        {compact && !error && (
          <div className="absolute inset-0 flex flex-col justify-between bg-gradient-to-t from-black/75 via-transparent to-black/50 p-2 opacity-0 transition-opacity group-hover:opacity-100">
            <div className="flex items-center justify-between gap-1">
              <button
                type="button"
                onClick={onExpand}
                title={t("music.modeMv")}
                className="rounded-full bg-black/60 px-2.5 py-0.5 text-[11px] font-semibold text-white hover:bg-black/80"
              >
                {t("music.modeMv")} ↗
              </button>
              <div className="flex items-center gap-1">
                {supportsPiP && (
                  <button
                    type="button"
                    onClick={togglePiP}
                    aria-label="Picture in Picture"
                    className="flex size-6 items-center justify-center rounded-full bg-black/60 text-white/90 hover:bg-black/80"
                  >
                    <Icon name="fullScreen" size={12} />
                  </button>
                )}
                {hasPairedAudio && (
                  <button
                    type="button"
                    onClick={onBackToAudio}
                    className="rounded-full bg-white/20 px-2 py-0.5 text-[10.5px] font-semibold text-white hover:bg-white/30"
                  >
                    {t("music.modeSong")}
                  </button>
                )}
              </div>
            </div>
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="truncate text-xs font-semibold text-white">{target.title}</div>
                <div className="truncate text-[10.5px] text-white/70">{target.artist}</div>
              </div>
              <button
                type="button"
                onClick={onTogglePlay}
                aria-label={isPlaying ? t("player.pause") : t("player.play")}
                className="flex size-7 shrink-0 items-center justify-center rounded-full bg-white text-black"
              >
                {isPlaying ? <MusicPauseIcon size={14} /> : <MusicPlayIcon size={14} />}
              </button>
            </div>
          </div>
        )}

        {/* Top-right resolution & source badge overlay (Full stage) */}
        {!compact && (sourceName || activeLabel) && !error && (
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

      {/* Unified MV transport & scrubber bar (Full stage only; compact mode shares MiniPlayer) */}
      {!compact && (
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
              {supportsPiP && (
                <button
                  type="button"
                  onClick={togglePiP}
                  aria-label="Picture in Picture"
                  title="Picture in Picture"
                  className="flex h-8 items-center justify-center rounded-full bg-white/10 px-2.5 text-[11px] font-semibold text-white/80 hover:bg-white/20 hover:text-white"
                >
                  PiP
                </button>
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

          {/* Video scrubber wired to unified MusicPlayerProvider.seek */}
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
                onSeek(Math.round(sec * 1000));
              }}
              aria-label="Seek video"
              style={{
                background: `linear-gradient(to right, rgba(255,255,255,0.92) ${pct}%, rgba(255,255,255,0.22) ${pct}%)`,
              }}
              className="h-1.5 flex-1 cursor-pointer appearance-none rounded-full accent-white"
            />
            <span className="w-11 text-right text-[11.5px] text-white/65 tabular-nums">
              {formatTrackTime(Math.round(durSec * 1000))}
            </span>
          </div>

          {/* Unified 5-control transport row matching FullPlayer (PlayMode | Prev | Play/Pause | Next | Volume) */}
          <div className="flex items-center justify-center gap-5">
            <button
              type="button"
              onClick={onCyclePlayMode}
              aria-label={
                playMode === "one"
                  ? t("music.playModeOne")
                  : playMode === "shuffle"
                    ? t("music.playModeShuffle")
                    : t("music.playModeOrder")
              }
              title={
                playMode === "one"
                  ? t("music.playModeOne")
                  : playMode === "shuffle"
                    ? t("music.playModeShuffle")
                    : t("music.playModeOrder")
              }
              className="flex size-9 items-center justify-center rounded-full text-white/65 transition hover:bg-white/10 hover:text-white"
            >
              {playMode === "shuffle" ? (
                <MusicShuffleIcon size={17} />
              ) : (
                <MusicRepeatIcon size={17} one={playMode === "one"} />
              )}
            </button>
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
              onClick={onTogglePlay}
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
            <VolumePopoverButton
              volume={volume}
              muted={muted}
              onVolumeChange={onSetVolume}
              onToggleMute={onToggleMute}
              tone="dark"
            />
          </div>
        </div>
      )}
    </div>
  );
}

export function isConcertDurationMs(ms: number): boolean {
  return ms >= 15 * 60 * 1000;
}

export function isMusicVideoItem(kind: ItemKind | undefined): boolean {
  return kind === ItemKind.MUSIC_VIDEO;
}

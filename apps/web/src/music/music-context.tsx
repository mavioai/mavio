// Persistent global Music Player state and controls (docs/music.md §6.1).
// Lives above <Content /> in Shell so music plays uninterrupted while navigating
// across libraries, settings, search, or discover.
import { create } from "@bufbuild/protobuf";
import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import {
  artwork,
  capabilities,
  isUnauthenticated,
  Playback,
  type ServerEntry,
  sizedMusicCover,
  useLinkedAccounts,
  useOnlineMusicHome,
  useServers,
  useServersStore,
  useTrackAnalysis,
} from "@mavio/client-ts";
import {
  type GetLyricsResponse,
  ImageKind,
  type Item,
  ItemKind,
  ItemSchema,
  ItemService,
} from "@mavio/proto/mavio/library/v1/item_pb";
import { UserDataService } from "@mavio/proto/mavio/user/v1/user_pb";
import {
  type JamSession,
  MusicDiscoverService,
  MusicJamService,
  MusicLibraryService,
  MusicStatsService,
  type OnlineMusicPlatform,
  type OnlineMusicTrack,
  type OnlineMusicVideo,
  OnlineMusicTrackSchema,
  type ResolveOnlineTrackResponse,
  type TrackAnalysis,
  type TrackSourceOption,
} from "@mavio/proto/mavio/music/v1/music_pb";
import { PlayQueueService, RepeatMode } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useLocation } from "@tanstack/react-router";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";

import { Sheet } from "../controls/dialog.tsx";
import { discoverLanguage, t } from "../i18n.ts";
import { audioQualityBitrate, type MusicSourcePriority, prefs, setMusicPrefs, usePrefs } from "../prefs.ts";
import { AccountLoginSheet } from "../screens/music-accounts.tsx";
import { EQ_PRESETS, MusicAudioEngine } from "./audio-engine.ts";
import { preloadCover } from "./cover-cache.ts";
import { FullPlayer } from "./full-player.tsx";
import { MiniPlayer } from "./mini-player.tsx";
import { MusicVideoStage, type MvPlaybackSnapshot, type MvVideoController } from "./mv-video-stage.tsx";
import { QueueDrawer } from "./queue-drawer.tsx";

export type PlayerViewMode = "bar" | "pill" | "full";
export type DrawerTab = "none" | "queue";
export type NowPlayingPane = "lyrics" | "stage" | "queue" | "wall" | "comments" | "similar";
export type MusicPlayMode = "order" | "one" | "shuffle";
export type MusicPlaybackMode = "audio" | "mv";

export interface VerifiedMvMatch {
  mvId?: string;
  pluginId?: string;
  localItemId?: string;
  durationMs?: number;
}

export interface OnlineTrackMeta {
  track: OnlineMusicTrack;
  lyrics?: GetLyricsResponse;
  sourceName?: string;
  quality?: string;
  bitrateKbps?: number;
  localItemId?: string;
  liked?: boolean;
  rescuedByPluginId?: string;
  rescuedByPluginName?: string;
}

export interface ActiveStation {
  pluginId: string;
  stationId: string;
  name: string;
}

const ONLINE_PREFIX = "online:";

export function isOnlineTrackId(id: string | undefined): boolean {
  return !!id && id.startsWith(ONLINE_PREFIX);
}

export function onlineTrackId(track: OnlineMusicTrack): string {
  const key = track.externalId || (track.mvId ? `mv:${track.mvId}` : "");
  return `${ONLINE_PREFIX}${track.pluginId}:${track.externalIdKey}:${key}`;
}

/** Reports whether a queue entry has a directly resolvable studio audio track
 *  (local Track, paired online Song, or YouTube/linked MV with a valid audio track ID). */
export function hasPairedAudioTrack(item: Item | undefined, meta: OnlineTrackMeta | undefined): boolean {
  if (!item || item.kind === ItemKind.MUSIC_VIDEO) return false;
  if (!isOnlineTrackId(item.id)) return true;
  const tr = meta?.track;
  if (!tr) return false;
  if (meta?.localItemId || tr.localItemId) return true;
  if (tr.isVideo || tr.kind === "video") {
    return tr.externalId !== "" && (tr.externalId !== tr.mvId || tr.pluginId === "dev.mavio.music-youtube");
  }
  return tr.externalId !== "";
}

export function onlineTrackToItem(track: OnlineMusicTrack): Item {
  return create(ItemSchema, {
    id: onlineTrackId(track),
    kind: ItemKind.TRACK,
    name: track.title || track.externalId,
    artists: track.artist ? [track.artist] : [],
    albumName: track.album || track.pluginName,
    runtime: track.durationMs > 0n ? durationFromMs(Number(track.durationMs)) : undefined,
  });
}

// Bridge so AssistantProvider (mounted above MusicPlayerProvider in Shell) can
// immediately trigger online music playback on ClientAction{Play:{onlineTracks}}.
type OnlineMusicPlayHandler = (srv: ServerEntry, tracks: OnlineMusicTrack[], startIndex?: number) => void;
let activeOnlineMusicPlayHandler: OnlineMusicPlayHandler | null = null;

export function dispatchOnlineMusicPlay(srv: ServerEntry, tracks: OnlineMusicTrack[], startIndex = 0): boolean {
  if (!activeOnlineMusicPlayHandler || tracks.length === 0) return false;
  activeOnlineMusicPlayHandler(srv, tracks, startIndex);
  return true;
}

export interface MusicPlayerValue {
  server: ServerEntry | undefined;
  queue: Item[];
  index: number;
  current: Item | undefined;
  analysis: TrackAnalysis | null | undefined;
  onlineMeta: Record<string, OnlineTrackMeta>;
  activeStation: ActiveStation | undefined;
  jam: JamSession | null;
  jamBusy: boolean;
  startJam: () => Promise<void>;
  joinJam: (code: string) => Promise<void>;
  leaveJam: () => Promise<void>;
  resolving: boolean;
  lyricsLoading: boolean;
  playing: boolean;
  shuffle: boolean;
  repeat: RepeatMode;
  playMode: MusicPlayMode;
  volume: number;
  muted: boolean;
  loudnessNorm: boolean;
  crossfadeSec: number;
  eqPreset: string;
  eqGains: number[];
  viewMode: PlayerViewMode;
  drawerTab: DrawerTab;
  nowPlayingPane: NowPlayingPane;
  playbackMode: MusicPlaybackMode;
  mvAudioHandoffSec: number;
  getMvSnapshot: () => MvPlaybackSnapshot;
  setVerifiedMv: (trackId: string, match: VerifiedMvMatch | null) => void;
  setPlaybackMode: (mode: MusicPlaybackMode, opts?: { mvPositionSec?: number; mvDurationSec?: number }) => void;
  dismissFullPlayer: () => void;
  playMusicVideo: (server: ServerEntry, video: OnlineMusicVideo) => void;
  error: string | undefined;
  engine: MusicAudioEngine;
  getLivePositionMs: () => number;
  platformOf: (pluginId: string | undefined) => OnlineMusicPlatform | undefined;
  promptPlatformSignIn: (srv: ServerEntry, pluginId: string) => void;
  coverUrlFor: (item: Item, size?: number) => string | undefined;
  playTracks: (
    server: ServerEntry,
    tracks: Item[],
    startIndex?: number,
    opts?: { startAtSec?: number; playbackMode?: MusicPlaybackMode },
  ) => Promise<void>;
  enqueue: (server: ServerEntry, tracks: Item[]) => void;
  playOnlineTracks: (server: ServerEntry, tracks: OnlineMusicTrack[], startIndex?: number) => void;
  playMixedTracks: (
    server: ServerEntry,
    entries: Array<{ item?: Item; onlineTrack?: OnlineMusicTrack }>,
    startIndex?: number,
    opts?: { startAtSec?: number; playbackMode?: MusicPlaybackMode },
  ) => Promise<void>;
  switchTrackSource: (source: TrackSourceOption) => Promise<void>;
  enqueueOnline: (server: ServerEntry, tracks: OnlineMusicTrack[]) => void;
  startOnlineStation: (server: ServerEntry, pluginId: string, stationId: string, name?: string) => Promise<void>;
  exitStation: () => void;
  toggleOnlineLike: (item?: Item) => Promise<void>;
  playNext: (server: ServerEntry, track: Item) => void;
  startSongRadio: (server: ServerEntry, seedTrack: Item) => Promise<void>;
  jumpTo: (index: number) => void;
  togglePlay: () => void;
  next: () => void;
  prev: () => void;
  seek: (ms: number) => void;
  toggleShuffle: () => void;
  cycleRepeat: () => void;
  cyclePlayMode: () => void;
  setVolume: (v: number) => void;
  toggleMute: () => void;
  setLoudnessNorm: (on: boolean) => void;
  setCrossfadeSec: (sec: number) => void;
  selectEqPreset: (preset: string) => void;
  setEqBand: (bandIndex: number, gainDb: number) => void;
  setViewMode: (m: PlayerViewMode) => void;
  setDrawerTab: (tab: DrawerTab) => void;
  setNowPlayingPane: (pane: NowPlayingPane) => void;
  openNowPlaying: (pane?: NowPlayingPane) => void;
  removeAt: (index: number) => void;
  moveItem: (from: number, to: number) => void;
  clearQueue: () => void;
  syncLocalFavorite: (itemId: string, favorite: boolean) => void;
}

export interface MusicClockState {
  positionMs: number;
  durationMs: number;
  bufferedRatio: number;
  buffering: boolean;
}

class MusicClockStore {
  private snap: MusicClockState = { positionMs: 0, durationMs: 0, bufferedRatio: 0, buffering: false };
  private listeners = new Set<() => void>();

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getSnapshot = (): MusicClockState => this.snap;

  update(patch: Partial<MusicClockState>): void {
    const next: MusicClockState = {
      positionMs: patch.positionMs ?? this.snap.positionMs,
      durationMs: patch.durationMs ?? this.snap.durationMs,
      bufferedRatio: patch.bufferedRatio ?? this.snap.bufferedRatio,
      buffering: patch.buffering ?? this.snap.buffering,
    };
    if (
      next.positionMs === this.snap.positionMs &&
      next.durationMs === this.snap.durationMs &&
      Math.abs(next.bufferedRatio - this.snap.bufferedRatio) < 0.001 &&
      next.buffering === this.snap.buffering
    ) {
      return;
    }
    this.snap = next;
    for (const l of this.listeners) l();
  }
}

const MusicPlayerContext = createContext<MusicPlayerValue | null>(null);
const MusicClockContext = createContext<MusicClockStore | null>(null);

export function useMusicPlayer(): MusicPlayerValue {
  const ctx = useContext(MusicPlayerContext);
  if (!ctx) throw new Error("useMusicPlayer must be used within MusicPlayerProvider");
  return ctx;
}

/** High-frequency playback clock & buffer state; isolated so progress ticks never re-render unrelated screens. */
export function useMusicClock(): MusicClockState {
  const store = useContext(MusicClockContext);
  if (!store) throw new Error("useMusicClock must be used within MusicPlayerProvider");
  return useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);
}

/** Boolean buffering flag only — avoids 10Hz progress re-renders on containers that don't display timestamps. */
export function useMusicBuffering(): boolean {
  const store = useContext(MusicClockContext);
  if (!store) throw new Error("useMusicBuffering must be used within MusicPlayerProvider");
  const getBuffering = useCallback(() => store.getSnapshot().buffering, [store]);
  return useSyncExternalStore(store.subscribe, getBuffering, getBuffering);
}

function populateJamEntryMap(map: Map<string, string[]>, sess: JamSession) {
  map.clear();
  for (const e of sess.queue) {
    const key = e.item?.id || e.itemId || (e.onlineTrack ? onlineTrackToItem(e.onlineTrack).id : "");
    if (!key) continue;
    const list = map.get(key);
    if (list) list.push(e.id);
    else map.set(key, [e.id]);
  }
}

export function MusicPlayerProvider({ children }: { children: ReactNode }) {
  const servers = useServersStore();
  const connectedServers = useServers();
  const qc = useQueryClient();
  const { pathname } = useLocation();
  const musicPrefs = usePrefs().music;
  const [server, setServer] = useState<ServerEntry>();
  const [queue, setQueue] = useState<Item[]>([]);
  const [index, setIndex] = useState(-1);
  const [playing, setPlaying] = useState(false);
  const clockStore = useMemo(() => new MusicClockStore(), []);
  const [shuffle, setShuffle] = useState(false);
  const [repeat, setRepeat] = useState<RepeatMode>(RepeatMode.ALL);
  const [volume, setVolumeState] = useState(0.9);
  const [muted, setMutedState] = useState(false);
  const [viewMode, setViewMode] = useState<PlayerViewMode>(() => prefs().music.miniPlayerStyle);
  const [fullOpaque, setFullOpaque] = useState(false);
  const [drawerTab, setDrawerTab] = useState<DrawerTab>("none");
  const [nowPlayingPane, setNowPlayingPane] = useState<NowPlayingPane>("lyrics");
  const [playbackMode, setPlaybackModeState] = useState<MusicPlaybackMode>("audio");
  const playbackModeRef = useRef<MusicPlaybackMode>("audio");
  playbackModeRef.current = playbackMode;
  const queuePlaybackModeRef = useRef<MusicPlaybackMode>("audio");
  // Gates mounting <MusicVideoStage> so cold-start/reload restoring a saved
  // playbackMode==="mv" queue shows a paused MiniPlayer without popping up an
  // unsolicited floating PiP video window or fetching video streams before user gesture (R2-3).
  const [mvSessionActive, setMvSessionActiveState] = useState(false);
  const mvSessionActiveRef = useRef(false);
  const setMvSessionActive = useCallback((active: boolean) => {
    mvSessionActiveRef.current = active;
    setMvSessionActiveState(active);
  }, []);
  const mvControllerRef = useRef<MvVideoController | null>(null);
  const mvSnapRef = useRef<MvPlaybackSnapshot>({ positionSec: 0, durationSec: 0, playing: false, buffering: false });
  const [verifiedMvMap, setVerifiedMvMap] = useState<Record<string, VerifiedMvMatch>>({});
  const verifiedMvRef = useRef<Record<string, VerifiedMvMatch>>({});
  const loadedAudioTrackIdRef = useRef<string>("");
  const [mvAudioHandoffSec, setMvAudioHandoffSec] = useState<number>(0);

  const registerMvController = useCallback((ctrl: MvVideoController | null) => {
    mvControllerRef.current = ctrl;
  }, []);

  const setVerifiedMv = useCallback((trackId: string, match: VerifiedMvMatch | null) => {
    if (!trackId) return;
    if (!match) {
      if (!(trackId in verifiedMvRef.current)) return;
      const copy = { ...verifiedMvRef.current };
      delete copy[trackId];
      verifiedMvRef.current = copy;
      setVerifiedMvMap(copy);
      return;
    }
    const prev = verifiedMvRef.current[trackId];
    if (
      prev &&
      prev.mvId === match.mvId &&
      prev.pluginId === match.pluginId &&
      prev.localItemId === match.localItemId &&
      prev.durationMs === match.durationMs
    ) {
      return;
    }
    const next = { ...verifiedMvRef.current, [trackId]: match };
    verifiedMvRef.current = next;
    setVerifiedMvMap(next);
  }, []);

  const getMvSnapshot = useCallback((): MvPlaybackSnapshot => mvSnapRef.current, []);

  const handleMvSnapshot = useCallback(
    (snap: MvPlaybackSnapshot) => {
      mvSnapRef.current = snap;
      if (playbackModeRef.current !== "mv") return;
      clockStore.update({
        positionMs: Math.max(0, Math.round(snap.positionSec * 1000)),
        ...(snap.durationSec > 0 ? { durationMs: Math.round(snap.durationSec * 1000) } : {}),
        buffering: !!snap.buffering,
      });
      setPlaying(snap.playing);
    },
    [clockStore],
  );
  const [error, setError] = useState<string>();
  const [resolving, setResolving] = useState(false);
  const [lyricsLoading, setLyricsLoading] = useState(false);
  const [onlineMeta, setOnlineMeta] = useState<Record<string, OnlineTrackMeta>>({});
  const onlineMetaRef = useRef<Record<string, OnlineTrackMeta>>({});
  const [activeStation, setActiveStation] = useState<ActiveStation>();
  const activeStationRef = useRef<ActiveStation | undefined>(undefined);
  activeStationRef.current = activeStation;
  const stationRefillKeyRef = useRef<string>("");
  const [signInPrompt, setSignInPrompt] = useState<{ server: ServerEntry; pluginId: string } | null>(null);

  const homeCapsQuery = useOnlineMusicHome(server, "", discoverLanguage, !!server);
  const platformMap = useMemo(() => {
    const m = new Map<string, OnlineMusicPlatform>();
    for (const p of homeCapsQuery.data?.platforms ?? []) {
      m.set(p.pluginId, p);
    }
    return m;
  }, [homeCapsQuery.data?.platforms]);

  const platformOf = useCallback(
    (pluginId: string | undefined): OnlineMusicPlatform | undefined => (pluginId ? platformMap.get(pluginId) : undefined),
    [platformMap],
  );

  const promptPlatformSignIn = useCallback((srv: ServerEntry, pluginId: string) => {
    setSignInPrompt({ server: srv, pluginId });
  }, []);

  const openNowPlaying = useCallback(
    (pane?: NowPlayingPane) => {
      if (pane) setNowPlayingPane(pane);
      setDrawerTab("none");
      if (playbackModeRef.current === "mv") setMvSessionActive(true);
      setViewMode("full");
    },
    [setMvSessionActive],
  );

  const exitStation = useCallback(() => {
    setActiveStation(undefined);
  }, []);

  const loudnessNorm = musicPrefs.loudnessNorm;
  const crossfadeSec = musicPrefs.crossfadeSec;
  const eqPreset = musicPrefs.eqPreset;
  const eqGains = musicPrefs.eqGains;

  const current = index >= 0 && index < queue.length ? queue[index] : undefined;
  const analysisQuery = useTrackAnalysis(server, current?.id, !!current && !isOnlineTrackId(current?.id));
  const analysis = analysisQuery.data;

  // Refs for latest state inside engine callbacks.
  const stateRef = useRef({ server, queue, index, shuffle, repeat, playing, crossfadeSec });
  stateRef.current = { server, queue, index, shuffle, repeat, playing, crossfadeSec };

  const playbackRef = useRef<Playback | null>(null);
  const listenTrackerRef = useRef<{
    recKey: string;
    server: ServerEntry;
    track: Item;
    lastPosMs: number;
    listenedMs: number;
    durationMs: number;
    flushed: boolean;
  } | null>(null);
  const loadSeqRef = useRef(0);
  const loadAbortRef = useRef<AbortController | null>(null);
  const prefetchAbortRef = useRef<AbortController | null>(null);
  const browserBufRef = useRef(0);
  const serverBufRef = useRef(0);
  const stopProgressPollRef = useRef<(() => void) | null>(null);
  const prefetchRef = useRef<{
    trackId: string;
    quality: string;
    sourcePriority: MusicSourcePriority;
    crossPlatformRescue: boolean;
    res: ResolveOnlineTrackResponse;
  } | null>(null);

  const stopProgressPoll = useCallback(() => {
    if (stopProgressPollRef.current) {
      stopProgressPollRef.current();
      stopProgressPollRef.current = null;
    }
  }, []);

  const startProgressPoll = useCallback(
    (streamUrl: string, seq: number) => {
      stopProgressPoll();
      if (typeof window === "undefined" || !streamUrl.includes("/music/stream/")) return;
      const ctrl = new AbortController();
      const progUrl = streamUrl.includes("?") ? `${streamUrl}&progress=1` : `${streamUrl}?progress=1`;
      let stopped = false;
      let timer: number | undefined;
      const stop = () => {
        if (stopped) return;
        stopped = true;
        ctrl.abort();
        if (timer !== undefined) window.clearInterval(timer);
      };
      const pollOnce = async () => {
        if (stopped || seq !== loadSeqRef.current) {
          stop();
          return;
        }
        try {
          const r = await fetch(progUrl, { signal: ctrl.signal });
          if (!r.ok) return;
          const data = (await r.json()) as { ratio?: number; done?: boolean; failed?: boolean };
          if (stopped || seq !== loadSeqRef.current) return;
          if (data.failed) {
            stop();
            return;
          }
          const ratio = typeof data.ratio === "number" ? Math.max(0, Math.min(1, data.ratio)) : 0;
          if (ratio > serverBufRef.current) {
            serverBufRef.current = ratio;
            clockStore.update({ bufferedRatio: Math.max(browserBufRef.current, serverBufRef.current) });
          }
          if (data.done || ratio >= 1) {
            serverBufRef.current = 1;
            clockStore.update({ bufferedRatio: 1 });
            stop();
          }
        } catch {
          // Ignore abort / transient fetch errors; next tick retries.
        }
      };
      stopProgressPollRef.current = stop;
      void pollOnce();
      timer = window.setInterval(() => void pollOnce(), 600);
    },
    [clockStore, stopProgressPoll],
  );

  const handleEndedRef = useRef<() => void>(() => {});

  const submitPlayEvent = useCallback(
    (srv: ServerEntry, track: Item, playedMs: number, completed: boolean) => {
      const srvId = srv.id;
      const secs = BigInt(Math.max(1, Math.floor(playedMs / 1000)));
      if (!isOnlineTrackId(track.id)) {
        void servers
          .client(MusicStatsService, srv)
          .recordPlayEvent({
            itemId: track.id,
            durationPlayed: { seconds: secs, nanos: 0 },
            completed,
            source: "web",
          })
          .then(() => qc.invalidateQueries({ queryKey: ["server", srvId, "music", "stats"] }))
          .catch(() => {});
      } else {
        const meta = onlineMetaRef.current[track.id];
        if (meta?.track) {
          void servers
            .client(MusicStatsService, srv)
            .recordOnlinePlayEvent({
              track: meta.track,
              durationPlayed: { seconds: secs, nanos: 0 },
              completed,
              source: "streaming",
            })
            .then(() => qc.invalidateQueries({ queryKey: ["server", srvId, "music", "stats"] }))
            .catch(() => {});
        }
      }
    },
    [qc, servers],
  );

  const flushListenTracker = useCallback(
    (reachedNaturalEnd: boolean) => {
      const tr = listenTrackerRef.current;
      if (!tr || tr.flushed) return;
      const snap = clockStore.getSnapshot();
      const dur = tr.durationMs > 0 ? tr.durationMs : snap.durationMs;
      let playedMs = tr.listenedMs;
      if (reachedNaturalEnd) {
        // When a track finishes naturally, credit the greater of accumulated
        // listen time or actual track duration (capped at duration) so
        // total listening duration is never truncated to the 50% threshold.
        playedMs = Math.max(playedMs, dur > 0 ? dur : snap.positionMs);
      } else if (playedMs <= 0 && snap.positionMs > 0) {
        playedMs = snap.positionMs;
      }
      if (dur > 0 && playedMs > dur * 1.05) {
        playedMs = dur;
      }
      const scrobbleAtMs = dur > 0 ? Math.min(Math.max(dur * 0.5, Math.min(dur * 0.8, 15_000)), 240_000) : 30_000;
      const completed =
        (reachedNaturalEnd && (playedMs >= 5_000 || (dur > 0 && playedMs >= dur * 0.5))) ||
        playedMs >= scrobbleAtMs;
      if (completed || playedMs >= 15_000) {
        tr.flushed = true;
        submitPlayEvent(tr.server, tr.track, playedMs, completed);
      }
      if (reachedNaturalEnd) {
        listenTrackerRef.current = null;
      }
    },
    [clockStore, submitPlayEvent],
  );

  const engine = useMemo(
    () =>
      new MusicAudioEngine({
        onTimeUpdate: (pos, dur) => {
          clockStore.update(dur > 0 ? { positionMs: pos, durationMs: dur } : { positionMs: pos });
          const st = stateRef.current;
          const track = st.queue[st.index];
          if (!track || !st.server) return;
          const recKey = `${st.index}:${track.id}`;
          const cur = listenTrackerRef.current;
          if (cur && cur.recKey === recKey && !cur.flushed) {
            const delta = pos - cur.lastPosMs;
            if (delta > 0 && delta < 5_000) {
              cur.listenedMs += delta;
            } else if (st.repeat === RepeatMode.ONE && cur.lastPosMs - pos > 5_000 && pos < 5_000) {
              // Native HTMLAudioElement.loop=true wraps to 0:00 without firing
              // ended; flush the completed loop iteration and reset the counter.
              const effDur = cur.durationMs > 0 ? cur.durationMs : dur;
              const loopScrobbleMs =
                effDur > 0 ? Math.min(Math.max(effDur * 0.5, Math.min(effDur * 0.8, 15_000)), 240_000) : 30_000;
              if (cur.listenedMs >= loopScrobbleMs) {
                submitPlayEvent(cur.server, cur.track, Math.max(cur.listenedMs, effDur), true);
                cur.listenedMs = 0;
              }
            }
            cur.lastPosMs = pos;
            if (dur > 0) cur.durationMs = dur;
          } else if (!cur || cur.recKey !== recKey) {
            listenTrackerRef.current = {
              recKey,
              server: st.server,
              track,
              lastPosMs: pos,
              listenedMs: 0,
              durationMs: dur > 0 ? dur : track.runtime ? durationMs(track.runtime) : 0,
              flushed: false,
            };
          }
        },
        onBufferUpdate: (bufferedRatio, buffering) => {
          browserBufRef.current = bufferedRatio;
          clockStore.update({ bufferedRatio: Math.max(bufferedRatio, serverBufRef.current), buffering });
        },
        onPlayState: (p) => setPlaying(p),
        onEnded: () => {
          flushListenTracker(true);
          handleEndedRef.current();
        },
        onError: (msg) => setError(msg),
      }),
    [clockStore, flushListenTracker],
  );

  useEffect(() => {
    const onPageHide = () => flushListenTracker(false);
    window.addEventListener("pagehide", onPageHide);
    return () => {
      window.removeEventListener("pagehide", onPageHide);
      flushListenTracker(false);
      loadAbortRef.current?.abort();
      prefetchAbortRef.current?.abort();
      stopProgressPoll();
      engine.dispose();
    };
  }, [engine, flushListenTracker, stopProgressPoll]);

  // Keep live AudioEngine synchronized with persisted MusicPrefs (changed in Settings or EQ drawer).
  useEffect(() => {
    engine.setLoudnessEnabled(musicPrefs.loudnessNorm);
  }, [engine, musicPrefs.loudnessNorm]);

  useEffect(() => {
    engine.setEqGains(musicPrefs.eqGains);
  }, [engine, musicPrefs.eqGains]);

  useEffect(() => {
    engine.setLoop(repeat === RepeatMode.ONE);
  }, [engine, repeat]);

  // Hydrate server-synced music routing preferences once a server is active.
  const syncedPrefsServerRef = useRef<string>("");
  useEffect(() => {
    const activeSrv = server ?? connectedServers.find((s) => !!s.token);
    if (!activeSrv?.token || syncedPrefsServerRef.current === activeSrv.id) return;
    syncedPrefsServerRef.current = activeSrv.id;
    void servers
      .client(MusicLibraryService, activeSrv)
      .getMusicPreferences({})
      .then((res) => {
        const sp = res.preferences;
        if (!sp) return;
        const nextPriority =
          sp.sourcePriority === "quality_first" || sp.sourcePriority === "streaming_first" || sp.sourcePriority === "local_first"
            ? (sp.sourcePriority as MusicSourcePriority)
            : undefined;
        setMusicPrefs({
          ...(nextPriority ? { sourcePriority: nextPriority } : {}),
          crossPlatformRescue: sp.crossPlatformRescue,
          autoArchiveLiked: sp.autoArchiveLiked,
        });
      })
      .catch(() => {});
  }, [connectedServers, server, servers]);

  // Restore last persisted mixed play queue (local + streaming) when booting
  // with an empty queue so refreshing the browser never loses streaming queues.
  const restoredQueueRef = useRef(false);
  useEffect(() => {
    if (restoredQueueRef.current || queue.length > 0) return;
    const activeSrv = server ?? connectedServers.find((s) => !!s.token);
    if (!activeSrv?.token) return;
    restoredQueueRef.current = true;
    void servers
      .client(MusicLibraryService, activeSrv)
      .getMixedPlayQueue({ deviceId: "web" })
      .then((res) => {
        const q = res.queue;
        if (!q || q.entries.length === 0 || stateRef.current.queue.length > 0) return;
        const items: Item[] = [];
        const metaPatch: Record<string, OnlineTrackMeta> = {};
        for (const e of q.entries) {
          if (e.item) {
            items.push(e.item);
          } else if (e.onlineTrack) {
            const hydratedTrack =
              e.mediaType === "video" || e.mvId
                ? create(OnlineMusicTrackSchema, {
                    ...e.onlineTrack,
                    kind: e.mediaType === "video" ? "video" : e.onlineTrack.kind,
                    isVideo: e.mediaType === "video" ? true : e.onlineTrack.isVideo,
                    mvId: e.mvId || e.onlineTrack.mvId,
                  })
                : e.onlineTrack;
            const it = onlineTrackToItem(hydratedTrack);
            items.push(it);
            metaPatch[it.id] = {
              track: hydratedTrack,
              liked: hydratedTrack.liked,
              localItemId: hydratedTrack.localItemId || undefined,
            };
          }
        }
        if (items.length === 0) return;
        if (Object.keys(metaPatch).length > 0) {
          onlineMetaRef.current = { ...onlineMetaRef.current, ...metaPatch };
          setOnlineMeta((prev) => ({ ...prev, ...metaPatch }));
        }
        const safeIdx = Math.max(0, Math.min(q.currentIndex, items.length - 1));
        const restoredMode: MusicPlaybackMode =
          q.playbackMode === "mv" || items[safeIdx]?.kind === ItemKind.MUSIC_VIDEO ? "mv" : "audio";
        queuePlaybackModeRef.current = restoredMode;
        playbackModeRef.current = restoredMode;
        setPlaybackModeState(restoredMode);
        // Cold-start queue restoration never auto-mounts <MusicVideoStage> or fetches
        // video streams before an explicit user playback gesture (R2-3).
        setMvSessionActive(false);
        setServer(activeSrv);
        setQueue(items);
        setIndex(safeIdx);
        setShuffle(q.shuffle);
        if (q.repeatMode === "one") setRepeat(RepeatMode.ONE);
        else if (q.repeatMode === "all") setRepeat(RepeatMode.ALL);
        else if (q.repeatMode === "") setRepeat(RepeatMode.OFF);
      })
      .catch(() => {});
  }, [connectedServers, queue.length, server, servers]);

  // Persist mixed (local + streaming) play queue to server when queue/index/mode changes.
  const persistQueue = useCallback(
    (srv: ServerEntry | undefined, items: Item[], idx: number, shuf: boolean, rep: RepeatMode, posMs = 0) => {
      if (!srv?.token) return;
      const repeatMode = rep === RepeatMode.ONE ? "one" : rep === RepeatMode.ALL ? "all" : "";
      if (items.length === 0) {
        // PlayQueueService.clearPlayQueue deletes the shared (user_id, device_id) row
        // read by GetMixedPlayQueue; avoid racing a concurrent saveMixedPlayQueue UPSERT.
        void servers.client(PlayQueueService, srv).clearPlayQueue({ deviceId: "web" }).catch(() => {});
        return;
      }
      const entries = items
        .slice(0, 200)
        .map((it) => {
          if (!isOnlineTrackId(it.id)) {
            return {
              itemId: it.id,
              mediaType: it.kind === ItemKind.MUSIC_VIDEO ? "video" : "audio",
              mvId: it.kind === ItemKind.MUSIC_VIDEO ? it.id : "",
            };
          }
          const meta = onlineMetaRef.current[it.id];
          if (!meta?.track) return null;
          const isVid = meta.track.isVideo || meta.track.kind === "video";
          return {
            itemId: "",
            onlineTrack: {
              ...meta.track,
              localItemId: meta.localItemId || meta.track.localItemId || "",
            },
            mediaType: isVid ? "video" : "audio",
            mvId: meta.track.mvId || "",
          };
        })
        .filter((x): x is NonNullable<typeof x> => x !== null);
      if (entries.length === 0) return;
      void servers
        .client(MusicLibraryService, srv)
        .saveMixedPlayQueue({
          deviceId: "web",
          entries,
          currentIndex: Math.max(0, Math.min(idx, entries.length - 1)),
          position: { seconds: BigInt(Math.floor(posMs / 1000)), nanos: 0 },
          shuffle: shuf,
          repeatMode,
          playbackMode: playbackModeRef.current,
        })
        .catch(() => {});
      // Keep legacy pure-local PlayQueueService in sync ONLY when the entire
      // queue is local (or with an accurately remapped local index so mixed
      // online+local queues never corrupt currentIndex on legacy clients).
      const localIds: string[] = [];
      let remappedLocalIdx = 0;
      for (let i = 0; i < items.length; i++) {
        const t = items[i]!;
        if (!isOnlineTrackId(t.id)) {
          if (i <= idx) remappedLocalIdx = localIds.length;
          localIds.push(t.id);
        }
      }
      if (localIds.length > 0 && localIds.length === items.length) {
        void servers
          .client(PlayQueueService, srv)
          .savePlayQueue({
            deviceId: "web",
            itemIds: localIds,
            currentIndex: Math.max(0, Math.min(remappedLocalIdx, localIds.length - 1)),
            position: { seconds: BigInt(Math.floor(posMs / 1000)), nanos: 0 },
            shuffle: shuf,
            repeatMode: rep,
          })
          .catch(() => {});
      }
    },
    [servers],
  );

  // Load and start playing the active track whenever (server, current.id, index) changes.
  const loadAndPlay = useCallback(
    async (
      srv: ServerEntry,
      track: Item,
      crossfade: number,
      opts?: { sourcePriorityOverride?: MusicSourcePriority; disableRescueOverride?: boolean; startAtSec?: number },
    ) => {
      const seq = ++loadSeqRef.current;
      flushListenTracker(false);
      listenTrackerRef.current = null;
      loadAbortRef.current?.abort();
      prefetchAbortRef.current?.abort();
      const ctrl = new AbortController();
      loadAbortRef.current = ctrl;
      stopProgressPoll();
      // Immediately freeze outgoing deck clock/buffer callbacks and silence old audio
      // (unless a natural end-of-track crossfade is requested) so 0:00 never snaps back
      // to the previous song's position while resolving/loading the new track.
      engine.prepareTrackSwitch(crossfade > 0.1);
      browserBufRef.current = 0;
      serverBufRef.current = 0;
      setError(undefined);
      clockStore.update({
        positionMs: 0,
        durationMs: track.runtime ? durationMs(track.runtime) : 0,
        bufferedRatio: 0,
        buffering: true,
      });

      if (playbackRef.current) {
        const old = playbackRef.current;
        playbackRef.current = null;
        void old.stop();
      }

      // Standalone local KindMusicVideo items always play in MV stage.
      if (track.kind === ItemKind.MUSIC_VIDEO) {
        loadedAudioTrackIdRef.current = "";
        setPlaybackModeState("mv");
        playbackModeRef.current = "mv";
        setMvSessionActive(true);
        setMvAudioHandoffSec(0);
        setResolving(false);
        clockStore.update({ buffering: false });
        return;
      }

      // Queue continuation in MV mode (P1-1):
      // - If the queue was launched as an MV queue (queuePlaybackMode === "mv") AND
      //   the track has an explicit/verified MV, keep MusicVideoStage active.
      // - If the user only toggled MV temporarily on a single song in a regular
      //   audio queue, advancing to the next track resets cleanly to "audio".
      if (playbackModeRef.current === "mv") {
        const meta = isOnlineTrackId(track.id) ? onlineMetaRef.current[track.id] : undefined;
        const verified = verifiedMvRef.current[track.id];
        const hasMv =
          !!meta?.track.mvId || !!meta?.track.localMvItemId || !!verified?.mvId || !!verified?.localItemId;
        if (queuePlaybackModeRef.current === "mv" && hasMv) {
          loadedAudioTrackIdRef.current = "";
          setMvSessionActive(true);
          setMvAudioHandoffSec(0);
          setResolving(false);
          clockStore.update({ buffering: false });
          return;
        }
        setMvSessionActive(false);
        setPlaybackModeState("audio");
        playbackModeRef.current = "audio";
      }
      loadedAudioTrackIdRef.current = track.id;

      if (isOnlineTrackId(track.id)) {
        const meta = onlineMetaRef.current[track.id];
        if (!meta) {
          setLyricsLoading(false);
          setError("Online track metadata missing");
          return;
        }
        if (meta.track.unavailable && !meta.localItemId && !meta.track.localItemId && !prefs().music.crossPlatformRescue) {
          const st = stateRef.current;
          if (st.queue.length > 1 && st.index + 1 < st.queue.length) {
            handleEndedRef.current();
            return;
          }
          setLyricsLoading(false);
          setError(t("music.unavailable"));
          return;
        }
        setResolving(true);
        setLyricsLoading(!meta.lyrics || meta.lyrics.lines.length === 0);
        try {
          const mpNow = prefs().music;
          const prefQual = mpNow.audioQuality;
          const effectivePriority = opts?.sourcePriorityOverride ?? mpNow.sourcePriority;
          const effectiveRescue = opts?.disableRescueOverride !== undefined ? !opts.disableRescueOverride : mpNow.crossPlatformRescue;
          const qualityParam = prefQual === "original" ? "lossless" : prefQual === "high" ? "high" : "standard";
          let res: ResolveOnlineTrackResponse;
          if (
            !opts?.sourcePriorityOverride &&
            opts?.disableRescueOverride === undefined &&
            prefetchRef.current?.trackId === track.id &&
            prefetchRef.current.quality === qualityParam &&
            prefetchRef.current.sourcePriority === effectivePriority &&
            prefetchRef.current.crossPlatformRescue === effectiveRescue
          ) {
            res = prefetchRef.current.res;
            prefetchRef.current = null;
          } else {
            res = await servers.client(MusicDiscoverService, srv).resolveOnlineTrack(
              {
                pluginId: meta.track.pluginId,
                externalIdKey: meta.track.externalIdKey,
                externalId: meta.track.externalId,
                title: meta.track.title,
                artist: meta.track.artist,
                quality: qualityParam,
                sourcePriority: effectivePriority,
                disableRescue: !effectiveRescue,
                durationMs: meta.track.durationMs,
              },
              { signal: ctrl.signal },
            );
          }
          if (ctrl.signal.aborted || seq !== loadSeqRef.current) return;
          const updated: OnlineTrackMeta = {
            ...meta,
            lyrics: res.lyrics ?? meta.lyrics,
            sourceName: res.sourceName || meta.sourceName,
            quality: res.quality || meta.quality,
            bitrateKbps: res.bitrateKbps || meta.bitrateKbps,
            localItemId: res.localItemId || meta.track.localItemId || meta.localItemId,
            rescuedByPluginId: res.rescuedByPluginId || undefined,
            rescuedByPluginName: res.rescuedByPluginName || undefined,
          };
          onlineMetaRef.current = { ...onlineMetaRef.current, [track.id]: updated };
          setOnlineMeta((prev) => ({ ...prev, [track.id]: updated }));

          const hydrateOnlineLyrics = (localItemId?: string) => {
            if (updated.lyrics && updated.lyrics.lines.length > 0) {
              if (seq === loadSeqRef.current) setLyricsLoading(false);
              return;
            }
            if (seq === loadSeqRef.current) setLyricsLoading(true);
            const fetchRemote = () =>
              servers
                .client(MusicDiscoverService, srv)
                .resolveOnlineTrack(
                  {
                    pluginId: meta.track.pluginId,
                    externalIdKey: meta.track.externalIdKey,
                    externalId: meta.track.externalId,
                    title: meta.track.title,
                    artist: meta.track.artist,
                    quality: qualityParam,
                    durationMs: meta.track.durationMs,
                  },
                  { headers: { "X-Mavio-Lyrics-Only": "1" }, signal: ctrl.signal },
                )
                .then((lyrRes) => lyrRes.lyrics)
                .catch(() => undefined);

            const task = localItemId
              ? servers
                  .client(ItemService, srv)
                  .getLyrics({ itemId: localItemId }, { signal: ctrl.signal })
                  .then((r) => (r.lines.length > 0 ? r : fetchRemote()))
                  .catch(() => fetchRemote())
              : fetchRemote();

            void task
              .then((lyrics) => {
                if (ctrl.signal.aborted || seq !== loadSeqRef.current) return;
                if (!lyrics || lyrics.lines.length === 0) return;
                const cur = onlineMetaRef.current[track.id] ?? updated;
                const hydrated: OnlineTrackMeta = { ...cur, lyrics };
                onlineMetaRef.current = { ...onlineMetaRef.current, [track.id]: hydrated };
                setOnlineMeta((prev) => ({ ...prev, [track.id]: hydrated }));
              })
              .catch(() => {})
              .finally(() => {
                if (seq === loadSeqRef.current) setLyricsLoading(false);
              });
          };

          if (updated.localItemId && !res.streamPath) {
            hydrateOnlineLyrics(updated.localItemId);
            const [itemRes, analysisRes] = await Promise.all([
              servers
                .client(ItemService, srv)
                .getItem({ id: updated.localItemId }, { signal: ctrl.signal })
                .catch(() => undefined),
              servers
                .client(MusicLibraryService, srv)
                .getTrackAnalysis({ itemId: updated.localItemId }, { signal: ctrl.signal })
                .catch(() => undefined),
            ]);
            if (ctrl.signal.aborted || seq !== loadSeqRef.current) return;
            const source = itemRes?.mediaSources?.[0];
            const cueStartSec = source?.cueStart ? durationMs(source.cueStart) / 1000 : 0;
            const cueEndSec = source?.cueEnd ? durationMs(source.cueEnd) / 1000 : 0;
            const lufs = analysisRes?.analysis?.loudnessLufs;
            const fadeInSec = analysisRes?.analysis?.fadeIn ? durationMs(analysisRes.analysis.fadeIn) / 1000 : 0;
            const fadeOutSec = analysisRes?.analysis?.fadeOut ? durationMs(analysisRes.analysis.fadeOut) / 1000 : 0;

            const pb = await Playback.start(
              servers,
              srv,
              updated.localItemId,
              { mediaSourceId: source?.id, capabilities: capabilities(undefined, audioQualityBitrate(prefs().music.audioQuality)) },
              () => ({ positionMs: clockStore.getSnapshot().positionMs, paused: !stateRef.current.playing }),
            );
            if (ctrl.signal.aborted || seq !== loadSeqRef.current) {
              void pb.stop();
              return;
            }
            playbackRef.current = pb;
            if (seq === loadSeqRef.current) setResolving(false);
            engine.setCrossfadeSec(prefs().music.crossfadeSec);
            await engine.loadTrack(pb.url, {
              loudnessLufs: lufs,
              cueStartSec,
              cueEndSec,
              fadeInSec,
              fadeOutSec,
              crossfadeSec: crossfade,
              startAtSec: opts?.startAtSec,
              autoplay: true,
            });
            return;
          }

          if (!res.streamPath) {
            throw new Error(t("music.unavailable"));
          }
          const base = srv.url.replace(/\/+$/, "");
          const streamUrl = res.streamPath.startsWith("http") ? res.streamPath : `${base}${res.streamPath}`;
          if (seq === loadSeqRef.current) setResolving(false);
          startProgressPoll(streamUrl, seq);
          hydrateOnlineLyrics();
          await engine.loadTrack(streamUrl, {
            crossfadeSec: crossfade,
            startAtSec: opts?.startAtSec,
            autoplay: true,
          });
        } catch (err) {
          if (ctrl.signal.aborted || seq !== loadSeqRef.current) return;
          clockStore.update({ buffering: false });
          setLyricsLoading(false);
          setPlaying(false);
          setError(err instanceof Error ? err.message : "Failed to resolve online track");
        } finally {
          if (seq === loadSeqRef.current) setResolving(false);
        }
        return;
      }

      setResolving(false);
      setLyricsLoading(false);
      try {
        // Fetch item details (for CUE start/end) and acoustic analysis (for LUFS) in parallel.
        const [itemRes, analysisRes] = await Promise.all([
          servers
            .client(ItemService, srv)
            .getItem({ id: track.id }, { signal: ctrl.signal })
            .catch(() => undefined),
          servers
            .client(MusicLibraryService, srv)
            .getTrackAnalysis({ itemId: track.id }, { signal: ctrl.signal })
            .catch(() => undefined),
        ]);
        if (ctrl.signal.aborted || seq !== loadSeqRef.current) return;

        const source = itemRes?.mediaSources?.[0];
        const cueStartSec = source?.cueStart ? durationMs(source.cueStart) / 1000 : 0;
        const cueEndSec = source?.cueEnd ? durationMs(source.cueEnd) / 1000 : 0;
        const lufs = analysisRes?.analysis?.loudnessLufs;
        const fadeInSec = analysisRes?.analysis?.fadeIn ? durationMs(analysisRes.analysis.fadeIn) / 1000 : 0;
        const fadeOutSec = analysisRes?.analysis?.fadeOut ? durationMs(analysisRes.analysis.fadeOut) / 1000 : 0;

        const pb = await Playback.start(
          servers,
          srv,
          track.id,
          { mediaSourceId: source?.id, capabilities: capabilities(undefined, audioQualityBitrate(prefs().music.audioQuality)) },
          () => ({ positionMs: clockStore.getSnapshot().positionMs, paused: !stateRef.current.playing }),
        );
        if (ctrl.signal.aborted || seq !== loadSeqRef.current) {
          void pb.stop();
          return;
        }
        playbackRef.current = pb;

        engine.setCrossfadeSec(prefs().music.crossfadeSec);
        await engine.loadTrack(pb.url, {
          loudnessLufs: lufs,
          cueStartSec,
          cueEndSec,
          fadeInSec,
          fadeOutSec,
          crossfadeSec: crossfade,
          startAtSec: opts?.startAtSec,
          autoplay: true,
        });
      } catch (err) {
        if (ctrl.signal.aborted || seq !== loadSeqRef.current) return;
        clockStore.update({ buffering: false });
        setPlaying(false);
        setError(err instanceof Error ? err.message : "Failed to start track");
      }
    },
    [clockStore, engine, servers, startProgressPoll, stopProgressPoll],
  );

  const jumpTo = useCallback(
    (targetIdx: number, crossfade = 0, opts?: { startAtSec?: number }): Promise<void> => {
      const st = stateRef.current;
      if (!st.server || targetIdx < 0 || targetIdx >= st.queue.length) return Promise.resolve();
      setIndex(targetIdx);
      const track = st.queue[targetIdx]!;
      persistQueue(st.server, st.queue, targetIdx, st.shuffle, st.repeat, Math.round((opts?.startAtSec ?? 0) * 1000));
      return loadAndPlay(st.server, track, crossfade, opts?.startAtSec ? { startAtSec: opts.startAtSec } : undefined);
    },
    [loadAndPlay, persistQueue],
  );

  const advance = useCallback(
    (naturalEnd: boolean) => {
      const st = stateRef.current;
      if (!st.server || st.queue.length === 0) return;
      if (naturalEnd && st.repeat === RepeatMode.ONE) {
        clockStore.update({ positionMs: 0 });
        if (playbackModeRef.current === "mv" && mvControllerRef.current) {
          mvControllerRef.current.seek(0);
          void mvControllerRef.current.play().catch(() => {});
          return;
        }
        void engine.replay().then((ok) => {
          const cur = stateRef.current;
          if (!ok && cur.server && cur.queue[cur.index]) {
            void loadAndPlay(cur.server, cur.queue[cur.index]!, 0);
          }
        });
        return;
      }
      let nextIdx = st.index + 1;
      if (st.shuffle && st.queue.length > 1) {
        nextIdx = Math.floor(Math.random() * st.queue.length);
        if (nextIdx === st.index) nextIdx = (st.index + 1) % st.queue.length;
      } else {
        // Auto-skip consecutive tracks marked unavailable (with no local lossless copy).
        while (nextIdx < st.queue.length) {
          const cand = st.queue[nextIdx]!;
          const meta = isOnlineTrackId(cand.id) ? onlineMetaRef.current[cand.id] : undefined;
          if (meta?.track.unavailable && !meta.localItemId && !meta.track.localItemId) {
            nextIdx++;
            continue;
          }
          break;
        }
      }
      const xfade = naturalEnd ? st.crossfadeSec : 0;
      if (nextIdx >= st.queue.length) {
        if (activeStationRef.current) {
          const station = activeStationRef.current;
          void servers
            .client(MusicDiscoverService, st.server)
            .getOnlineStationTracks({ pluginId: station.pluginId, stationId: station.stationId, language: "" })
            .then((resp) => {
              if (resp.tracks.length === 0) {
                engine.pause();
                return;
              }
              const items: Item[] = [];
              const metaPatch: Record<string, OnlineTrackMeta> = {};
              const seen = new Set(st.queue.map((t) => t.id));
              for (const tr of resp.tracks) {
                const item = onlineTrackToItem(tr);
                if (seen.has(item.id)) continue;
                items.push(item);
                metaPatch[item.id] = { track: tr, liked: tr.liked, localItemId: tr.localItemId };
              }
              if (items.length === 0) {
                engine.pause();
                return;
              }
              onlineMetaRef.current = { ...onlineMetaRef.current, ...metaPatch };
              setOnlineMeta((prev) => ({ ...prev, ...metaPatch }));
              const nextQueue = [...st.queue, ...items];
              const target = st.queue.length;
              setQueue(nextQueue);
              setIndex(target);
              persistQueue(st.server, nextQueue, target, st.shuffle, st.repeat, 0);
              void loadAndPlay(st.server!, nextQueue[target]!, xfade);
            })
            .catch(() => engine.pause());
          return;
        } else if (st.repeat === RepeatMode.ALL || st.repeat === RepeatMode.ONE) {
          nextIdx = 0;
        } else if (prefs().music.autoplayRadio && st.queue[st.index] && !isOnlineTrackId(st.queue[st.index]!.id)) {
          const seed = st.queue[st.index]!;
          void servers
            .client(MusicLibraryService, st.server)
            .getSongRadio({ seedItemId: seed.id, limit: 15 })
            .then((resp) => {
              const seen = new Set(st.queue.map((t) => t.id));
              const fresh = resp.tracks.filter((t) => !seen.has(t.id));
              if (fresh.length === 0) {
                engine.pause();
                return;
              }
              const nextQueue = [...st.queue, ...fresh];
              const target = st.queue.length;
              setQueue(nextQueue);
              setIndex(target);
              persistQueue(st.server, nextQueue, target, st.shuffle, st.repeat, 0);
              void loadAndPlay(st.server!, nextQueue[target]!, xfade);
            })
            .catch(() => engine.pause());
          return;
        } else {
          engine.pause();
          return;
        }
      }
      jumpTo(nextIdx, xfade);
    },
    [clockStore, engine, jumpTo, loadAndPlay, persistQueue, servers],
  );

  const next = useCallback(() => advance(false), [advance]);

  const prev = useCallback(() => {
    const st = stateRef.current;
    if (!st.server || st.queue.length === 0) return;
    const livePos =
      playbackModeRef.current === "mv" && mvControllerRef.current
        ? mvControllerRef.current.getPositionMs()
        : clockStore.getSnapshot().positionMs;
    if (livePos > 3000) {
      if (playbackModeRef.current === "mv" && mvControllerRef.current) {
        mvControllerRef.current.seek(0);
      } else {
        engine.seek(0);
      }
      clockStore.update({ positionMs: 0 });
      return;
    }
    const prevIdx = st.index > 0 ? st.index - 1 : st.repeat !== RepeatMode.OFF ? st.queue.length - 1 : 0;
    jumpTo(prevIdx, 0);
  }, [clockStore, engine, jumpTo]);

  handleEndedRef.current = () => advance(true);

  const playTracks = useCallback(
    (
      srv: ServerEntry,
      tracks: Item[],
      startIndex = 0,
      opts?: { startAtSec?: number; playbackMode?: MusicPlaybackMode },
    ): Promise<void> => {
      if (tracks.length === 0) return Promise.resolve();
      const clamped = Math.max(0, Math.min(tracks.length - 1, startIndex));
      const startTrack = tracks[clamped]!;
      const mode: MusicPlaybackMode =
        opts?.playbackMode ?? (startTrack.kind === ItemKind.MUSIC_VIDEO ? "mv" : "audio");
      queuePlaybackModeRef.current = mode;
      playbackModeRef.current = mode;
      setPlaybackModeState(mode);
      setMvSessionActive(mode === "mv");
      setServer(srv);
      setQueue(tracks);
      setIndex(clamped);
      if (mode === "mv") setViewMode("full");
      else if (viewMode === "pill") setViewMode("bar");
      persistQueue(srv, tracks, clamped, stateRef.current.shuffle, stateRef.current.repeat, Math.round((opts?.startAtSec ?? 0) * 1000));
      return loadAndPlay(srv, startTrack, 0, opts?.startAtSec ? { startAtSec: opts.startAtSec } : undefined);
    },
    [loadAndPlay, persistQueue, viewMode],
  );

  const enqueue = useCallback(
    (srv: ServerEntry, tracks: Item[]) => {
      if (tracks.length === 0) return;
      if (!stateRef.current.server || stateRef.current.queue.length === 0) {
        playTracks(srv, tracks, 0);
        return;
      }
      setQueue((q) => {
        const nextQ = [...q, ...tracks];
        persistQueue(srv, nextQ, stateRef.current.index, stateRef.current.shuffle, stateRef.current.repeat, clockStore.getSnapshot().positionMs);
        return nextQ;
      });
      if (jamRef.current && !applyingRemoteJamRef.current) {
        const code = jamRef.current.code;
        for (const t of tracks) {
          const meta = isOnlineTrackId(t.id) ? onlineMetaRef.current[t.id] : undefined;
          const entry = !isOnlineTrackId(t.id)
            ? {
                itemId: t.id,
                mediaType: t.kind === ItemKind.MUSIC_VIDEO ? "video" : "audio",
                mvId: t.kind === ItemKind.MUSIC_VIDEO ? t.id : "",
              }
            : meta?.track
              ? {
                  itemId: "",
                  onlineTrack: meta.track,
                  mediaType: meta.track.isVideo || meta.track.kind === "video" ? "video" : "audio",
                  mvId: meta.track.mvId || "",
                }
              : null;
          if (entry) {
            void servers
              .client(MusicJamService, srv)
              .addJamQueueTrack({ code, entry })
              .then((res) => {
                if (res.session) {
                  lastJamQueueSigRef.current = res.session.queue.map((e) => e.id).join(",");
                  lastJamStampRef.current = `${res.session.updatedAt?.seconds ?? 0n}:${res.session.updatedAt?.nanos ?? 0}`;
                  populateJamEntryMap(jamEntryIdByTrackIdRef.current, res.session);
                  setJam(res.session);
                }
              })
              .catch(() => {});
          }
        }
      }
    },
    [clockStore, persistQueue, playTracks, servers],
  );

  const playOnlineTracks = useCallback(
    (srv: ServerEntry, tracks: OnlineMusicTrack[], startIndex = 0) => {
      if (tracks.length === 0) return;
      setActiveStation(undefined);
      const items: Item[] = [];
      const metaPatch: Record<string, OnlineTrackMeta> = {};
      for (const tr of tracks) {
        const item = onlineTrackToItem(tr);
        items.push(item);
        const existing = onlineMetaRef.current[item.id];
        metaPatch[item.id] = {
          ...(existing ?? { track: tr }),
          track: tr,
          liked: existing?.liked ?? tr.liked,
          localItemId: tr.localItemId || existing?.localItemId,
        };
      }
      onlineMetaRef.current = { ...onlineMetaRef.current, ...metaPatch };
      setOnlineMeta((prev) => ({ ...prev, ...metaPatch }));
      playTracks(srv, items, startIndex);
    },
    [playTracks],
  );

  const playMixedTracks = useCallback(
    (
      srv: ServerEntry,
      entries: Array<{ item?: Item; onlineTrack?: OnlineMusicTrack }>,
      startIndex = 0,
      opts?: { startAtSec?: number; playbackMode?: MusicPlaybackMode },
    ): Promise<void> => {
      if (entries.length === 0) return Promise.resolve();
      setActiveStation(undefined);
      const items: Item[] = [];
      const metaPatch: Record<string, OnlineTrackMeta> = {};
      for (const e of entries) {
        if (e.item) {
          items.push(e.item);
        } else if (e.onlineTrack) {
          const item = onlineTrackToItem(e.onlineTrack);
          items.push(item);
          const existing = onlineMetaRef.current[item.id];
          metaPatch[item.id] = {
            ...(existing ?? { track: e.onlineTrack }),
            track: e.onlineTrack,
            liked: existing?.liked ?? e.onlineTrack.liked,
            localItemId: e.onlineTrack.localItemId || existing?.localItemId,
          };
        }
      }
      if (Object.keys(metaPatch).length > 0) {
        onlineMetaRef.current = { ...onlineMetaRef.current, ...metaPatch };
        setOnlineMeta((prev) => ({ ...prev, ...metaPatch }));
      }
      return playTracks(srv, items, startIndex, opts);
    },
    [playTracks],
  );

  const switchTrackSource = useCallback(
    async (opt: TrackSourceOption) => {
      const st = stateRef.current;
      if (!st.server || st.index < 0 || st.index >= st.queue.length) return;
      const srv = st.server;
      const posSec = Math.max(0, clockStore.getSnapshot().positionMs / 1000);
      prefetchRef.current = null;
      if ((opt.kind === "local" || opt.kind === "cloud") && opt.localItemId) {
        try {
          const res = await servers.client(ItemService, srv).getItem({ id: opt.localItemId });
          if (!res.item) return;
          const it = res.item;
          const nextQueue = [...st.queue];
          nextQueue[st.index] = it;
          stateRef.current = { ...stateRef.current, queue: nextQueue };
          setQueue(nextQueue);
          persistQueue(srv, nextQueue, st.index, st.shuffle, st.repeat, Math.round(posSec * 1000));
          await loadAndPlay(srv, it, 0, { startAtSec: posSec > 1 ? posSec : 0 });
        } catch (err) {
          setError(err instanceof Error ? err.message : "Failed to switch to local source");
        }
        return;
      }
      if (opt.pluginId && opt.externalId) {
        const cur = st.queue[st.index]!;
        const existingMeta = isOnlineTrackId(cur.id) ? onlineMetaRef.current[cur.id] : undefined;
        const samePlugin = existingMeta?.track.pluginId === opt.pluginId;
        const synthetic: OnlineMusicTrack = {
          ...(existingMeta?.track ?? ({} as OnlineMusicTrack)),
          $typeName: "mavio.music.v1.OnlineMusicTrack",
          pluginId: opt.pluginId,
          pluginName: opt.pluginName || opt.pluginId,
          externalIdKey: opt.externalIdKey || "track_id",
          externalId: opt.externalId,
          title: opt.title || cur.name,
          artist: opt.artist || cur.artists.join(", "),
          album: opt.album || cur.albumName || "",
          coverUrl: opt.coverUrl || existingMeta?.track.coverUrl || "",
          year: existingMeta?.track.year ?? 0,
          durationMs: opt.durationMs || BigInt(Math.round(clockStore.getSnapshot().durationMs)),
          kind: "track",
          artistId: opt.artistId || (samePlugin ? existingMeta?.track.artistId ?? "" : ""),
          albumId: opt.albumId || (samePlugin ? existingMeta?.track.albumId ?? "" : ""),
          liked: samePlugin ? (existingMeta?.liked ?? false) : false,
          localItemId: "",
          qualityHint: opt.qualityLabel || "",
          unavailable: false,
        };
        const item = onlineTrackToItem(synthetic);
        const nextMeta: OnlineTrackMeta = {
          track: synthetic,
          lyrics: existingMeta?.lyrics,
          liked: synthetic.liked,
          sourceName: opt.pluginName || opt.pluginId,
        };
        onlineMetaRef.current = { ...onlineMetaRef.current, [item.id]: nextMeta };
        setOnlineMeta((prev) => ({ ...prev, [item.id]: nextMeta }));
        const nextQueue = [...st.queue];
        nextQueue[st.index] = item;
        stateRef.current = { ...stateRef.current, queue: nextQueue };
        setQueue(nextQueue);
        persistQueue(srv, nextQueue, st.index, st.shuffle, st.repeat, Math.round(posSec * 1000));
        // Persist user's explicit source selection as a pinned TrackSourceMapping
        // so future plays, lyrics, and comments automatically align to this source.
        void servers
          .client(MusicDiscoverService, srv)
          .bindTrackSource({
            itemId: !isOnlineTrackId(cur.id) ? cur.id : existingMeta?.localItemId || "",
            pluginId: opt.pluginId,
            externalIdKey: opt.externalIdKey || "track_id",
            externalId: opt.externalId,
            title: cur.name || opt.title,
            artist: cur.artists.join(" / ") || opt.artist,
            album: cur.albumName || opt.album || "",
            coverUrl: opt.coverUrl || existingMeta?.track.coverUrl || "",
            durationMs: opt.durationMs || BigInt(Math.round(clockStore.getSnapshot().durationMs)),
            pinned: true,
          })
          .catch(() => {});
        await loadAndPlay(srv, item, 0, {
          sourcePriorityOverride: "streaming_first",
          disableRescueOverride: true,
          startAtSec: posSec > 1 ? posSec : 0,
        });
      }
    },
    [clockStore, loadAndPlay, persistQueue, servers],
  );

  const enqueueOnline = useCallback(
    (srv: ServerEntry, tracks: OnlineMusicTrack[]) => {
      if (tracks.length === 0) return;
      const items: Item[] = [];
      const metaPatch: Record<string, OnlineTrackMeta> = {};
      for (const tr of tracks) {
        const item = onlineTrackToItem(tr);
        items.push(item);
        const existing = onlineMetaRef.current[item.id];
        metaPatch[item.id] = {
          ...(existing ?? { track: tr }),
          track: tr,
          liked: existing?.liked ?? tr.liked,
          localItemId: tr.localItemId || existing?.localItemId,
        };
      }
      onlineMetaRef.current = { ...onlineMetaRef.current, ...metaPatch };
      setOnlineMeta((prev) => ({ ...prev, ...metaPatch }));
      enqueue(srv, items);
    },
    [enqueue],
  );

  const startOnlineStation = useCallback(
    async (srv: ServerEntry, pluginId: string, stationId: string, name = "") => {
      setError(undefined);
      try {
        const resp = await servers
          .client(MusicDiscoverService, srv)
          .getOnlineStationTracks({ pluginId, stationId, language: "" });
        if (resp.tracks.length === 0) {
          setError("No station tracks available");
          return;
        }
        const station: ActiveStation = {
          pluginId,
          stationId,
          name: name || resp.station?.name || stationId,
        };
        const items: Item[] = [];
        const metaPatch: Record<string, OnlineTrackMeta> = {};
        const seen = new Set<string>();
        for (const tr of resp.tracks) {
          const item = onlineTrackToItem(tr);
          if (seen.has(item.id)) continue;
          seen.add(item.id);
          items.push(item);
          metaPatch[item.id] = { track: tr, liked: tr.liked, localItemId: tr.localItemId };
        }
        onlineMetaRef.current = { ...onlineMetaRef.current, ...metaPatch };
        setOnlineMeta((prev) => ({ ...prev, ...metaPatch }));
        stationRefillKeyRef.current = "";
        setActiveStation(station);
        playTracks(srv, items, 0);
      } catch (err) {
        setError(err instanceof Error ? err.message : "Failed to start station");
      }
    },
    [playTracks, servers],
  );

  // Proactively replenish active online radio stations when <= 3 tracks remain
  // so endless FM playback never pauses at the end of a batch.
  useEffect(() => {
    if (!activeStation || !server || queue.length === 0) return;
    const remaining = queue.length - 1 - index;
    if (remaining > 3) return;
    const refillKey = `${activeStation.pluginId}:${activeStation.stationId}:${queue.length}`;
    if (stationRefillKeyRef.current === refillKey) return;
    stationRefillKeyRef.current = refillKey;

    const targetStation = activeStation;
    const targetServer = server;
    void servers
      .client(MusicDiscoverService, targetServer)
      .getOnlineStationTracks({
        pluginId: targetStation.pluginId,
        stationId: targetStation.stationId,
        language: "",
      })
      .then((resp) => {
        const cur = stateRef.current;
        const curStation = activeStationRef.current;
        if (
          !curStation ||
          curStation.pluginId !== targetStation.pluginId ||
          curStation.stationId !== targetStation.stationId ||
          cur.server?.id !== targetServer.id
        ) {
          return;
        }
        const seen = new Set(cur.queue.map((t) => t.id));
        const items: Item[] = [];
        const metaPatch: Record<string, OnlineTrackMeta> = {};
        for (const tr of resp.tracks) {
          const item = onlineTrackToItem(tr);
          if (seen.has(item.id)) continue;
          seen.add(item.id);
          items.push(item);
          metaPatch[item.id] = { track: tr, liked: tr.liked, localItemId: tr.localItemId };
        }
        if (items.length === 0) return;
        onlineMetaRef.current = { ...onlineMetaRef.current, ...metaPatch };
        setOnlineMeta((prev) => ({ ...prev, ...metaPatch }));
        const nextQueue = [...cur.queue, ...items];
        setQueue(nextQueue);
        persistQueue(
          targetServer,
          nextQueue,
          cur.index,
          cur.shuffle,
          cur.repeat,
          Math.max(0, Math.round(clockStore.getSnapshot().positionMs)),
        );
      })
      .catch(() => {
        // Allow retry on the next track transition if this refill failed.
        if (stationRefillKeyRef.current === refillKey) {
          stationRefillKeyRef.current = "";
        }
      });
  }, [activeStation, clockStore, index, persistQueue, queue.length, server, servers]);

  const toggleOnlineLike = useCallback(
    async (target?: Item) => {
      const st = stateRef.current;
      const item = target ?? st.queue[st.index];
      if (!st.server || !item) return;
      if (!isOnlineTrackId(item.id)) {
        const nextFav = !(item.userData?.favorite ?? false);
        setQueue((prev) =>
          prev.map((q) => (q.id === item.id ? { ...q, userData: { ...q.userData, favorite: nextFav } as Item["userData"] } : q)),
        );
        try {
          await servers.client(UserDataService, st.server).updateUserData({
            itemId: item.id,
            favorite: nextFav,
          });
          void qc.invalidateQueries({ queryKey: ["server", st.server.id, "music-liked-local"] });
        } catch {
          setQueue((prev) =>
            prev.map((q) => (q.id === item.id ? { ...q, userData: { ...q.userData, favorite: !nextFav } as Item["userData"] } : q)),
          );
        }
        return;
      }
      const meta = onlineMetaRef.current[item.id];
      if (!meta || !meta.track.externalId) return;
      const nextLiked = !(meta.liked ?? meta.track.liked);
      const optimistic: OnlineTrackMeta = { ...meta, liked: nextLiked };
      onlineMetaRef.current = { ...onlineMetaRef.current, [item.id]: optimistic };
      setOnlineMeta((prev) => ({ ...prev, [item.id]: optimistic }));
      try {
        await servers.client(MusicDiscoverService, st.server).setOnlineFavorite({
          pluginId: meta.track.pluginId,
          kind: "track",
          id: meta.track.externalId,
          favorite: nextLiked,
        });
        if (nextLiked && prefs().music.autoArchiveLiked && !meta.localItemId && !meta.track.localItemId) {
          void servers
            .client(MusicDiscoverService, st.server)
            .archiveOnlineMusic({
              kind: "track",
              tracks: [meta.track],
              title: meta.track.title,
              artist: meta.track.artist,
            })
            .catch(() => {});
        }
      } catch (err) {
        // Revert optimistic toggle if platform refused (e.g. not signed in).
        const reverted: OnlineTrackMeta = { ...meta, liked: !nextLiked };
        onlineMetaRef.current = { ...onlineMetaRef.current, [item.id]: reverted };
        setOnlineMeta((prev) => ({ ...prev, [item.id]: reverted }));
        if (isUnauthenticated(err)) {
          promptPlatformSignIn(st.server, meta.track.pluginId);
        } else {
          setError(err instanceof Error ? err.message : "Failed to sync favorite");
        }
      }
    },
    [promptPlatformSignIn, servers],
  );

  const coverUrlFor = useCallback(
    (item: Item, size = 160): string | undefined => {
      if (isOnlineTrackId(item.id)) {
        const url = onlineMeta[item.id]?.track.coverUrl;
        return sizedMusicCover(url, size);
      }
      return server ? artwork(server, item, ImageKind.PRIMARY, size)?.url : undefined;
    },
    [onlineMeta, server],
  );

  const playNext = useCallback(
    (srv: ServerEntry, track: Item) => {
      if (!stateRef.current.server || stateRef.current.queue.length === 0) {
        playTracks(srv, [track], 0);
        return;
      }
      setQueue((q) => {
        const at = Math.max(0, stateRef.current.index + 1);
        const nextQ = [...q.slice(0, at), track, ...q.slice(at)];
        persistQueue(srv, nextQ, stateRef.current.index, stateRef.current.shuffle, stateRef.current.repeat, clockStore.getSnapshot().positionMs);
        return nextQ;
      });
    },
    [persistQueue, playTracks],
  );

  const startSongRadio = useCallback(
    async (srv: ServerEntry, seedTrack: Item) => {
      try {
        const resp = await servers.client(MusicLibraryService, srv).getSongRadio({ seedItemId: seedTrack.id, limit: 25 });
        const tracks = resp.tracks.length > 0 ? resp.tracks : [seedTrack];
        playTracks(srv, tracks, 0);
      } catch (err) {
        setError(err instanceof Error ? err.message : "Failed to start Song Radio");
      }
    },
    [playTracks, servers],
  );

  const togglePlay = useCallback(() => {
    if (playbackModeRef.current === "mv") {
      if (!mvSessionActiveRef.current) {
        setMvSessionActive(true);
        return;
      }
      const mv = mvControllerRef.current;
      if (!mv) return;
      if (mv.isPaused()) void mv.play().catch(() => {});
      else mv.pause();
      return;
    }
    const st = stateRef.current;
    if (st.playing) {
      engine.pause();
      return;
    }
    const cur = st.queue[st.index];
    if (!engine.hasLoadedSource()) {
      if (st.server && cur) {
        const savedSec = clockStore.getSnapshot().positionMs / 1000;
        void loadAndPlay(st.server, cur, 0, savedSec > 1 ? { startAtSec: savedSec } : undefined);
      }
      return;
    }
    void engine.play().catch(() => {
      // Stream grant expired (e.g. after server restart) or audio element errored — re-resolve and play.
      const latest = stateRef.current;
      const track = latest.queue[latest.index];
      if (latest.server && track) {
        const savedSec = clockStore.getSnapshot().positionMs / 1000;
        void loadAndPlay(latest.server, track, 0, savedSec > 1 ? { startAtSec: savedSec } : undefined);
      }
    });
  }, [clockStore, engine, loadAndPlay]);

  const seek = useCallback(
    (ms: number) => {
      if (playbackModeRef.current === "mv") {
        mvControllerRef.current?.seek(ms / 1000);
        clockStore.update({ positionMs: ms });
        return;
      }
      engine.seek(ms / 1000);
      clockStore.update({ positionMs: ms });
    },
    [clockStore, engine],
  );

  const toggleShuffle = useCallback(() => {
    setShuffle((s) => {
      const nextS = !s;
      persistQueue(
        stateRef.current.server,
        stateRef.current.queue,
        stateRef.current.index,
        nextS,
        stateRef.current.repeat,
        clockStore.getSnapshot().positionMs,
      );
      return nextS;
    });
  }, [clockStore, persistQueue]);

  const cycleRepeat = useCallback(() => {
    setRepeat((r) => {
      const nextR = r === RepeatMode.OFF ? RepeatMode.ALL : r === RepeatMode.ALL ? RepeatMode.ONE : RepeatMode.OFF;
      persistQueue(
        stateRef.current.server,
        stateRef.current.queue,
        stateRef.current.index,
        stateRef.current.shuffle,
        nextR,
        clockStore.getSnapshot().positionMs,
      );
      return nextR;
    });
  }, [clockStore, persistQueue]);

  // Unified 3-state playback mode cycle: Sequential Loop -> Repeat One -> Shuffle -> Sequential Loop.
  const playMode: MusicPlayMode = shuffle ? "shuffle" : repeat === RepeatMode.ONE ? "one" : "order";

  const cyclePlayMode = useCallback(() => {
    const st = stateRef.current;
    const cur: MusicPlayMode = st.shuffle ? "shuffle" : st.repeat === RepeatMode.ONE ? "one" : "order";
    const nextShuffle = cur === "one";
    const nextRepeat = cur === "order" ? RepeatMode.ONE : RepeatMode.ALL;
    setShuffle(nextShuffle);
    setRepeat(nextRepeat);
    persistQueue(
      st.server,
      st.queue,
      st.index,
      nextShuffle,
      nextRepeat,
      clockStore.getSnapshot().positionMs,
    );
  }, [clockStore, persistQueue]);

  const setVolume = useCallback(
    (v: number) => {
      const clamped = Math.max(0, Math.min(1, v));
      setVolumeState(clamped);
      if (clamped > 0 && muted) {
        setMutedState(false);
        engine.setMuted(false);
        mvControllerRef.current?.setMuted(false);
      }
      engine.setVolume(clamped);
      mvControllerRef.current?.setVolume(clamped);
    },
    [engine, muted],
  );

  const toggleMute = useCallback(() => {
    setMutedState((m) => {
      const nextM = !m;
      engine.setMuted(nextM);
      mvControllerRef.current?.setMuted(nextM);
      return nextM;
    });
  }, [engine]);

  const setLoudnessNorm = useCallback(
    (on: boolean) => {
      setMusicPrefs({ loudnessNorm: on });
      engine.setLoudnessEnabled(on);
    },
    [engine],
  );

  const setCrossfadeSec = useCallback((sec: number) => {
    setMusicPrefs({ crossfadeSec: sec });
  }, []);

  const selectEqPreset = useCallback(
    (preset: string) => {
      const def = EQ_PRESETS[preset];
      if (!def) return;
      const gains = [...def.gains];
      setMusicPrefs({ eqPreset: preset, eqGains: gains });
      engine.setEqGains(gains);
    },
    [engine],
  );

  const setEqBand = useCallback(
    (bandIndex: number, gainDb: number) => {
      const next = [...prefs().music.eqGains];
      next[bandIndex] = gainDb;
      setMusicPrefs({ eqPreset: "custom", eqGains: next });
      engine.setEqGains(next);
    },
    [engine],
  );

  const removeAt = useCallback(
    (idx: number) => {
      const st = stateRef.current;
      if (idx < 0 || idx >= st.queue.length) return;
      const removedTrack = st.queue[idx];
      if (jamRef.current && st.server && !applyingRemoteJamRef.current && removedTrack) {
        const list = jamEntryIdByTrackIdRef.current.get(removedTrack.id);
        const entryId = list?.shift();
        if (list && list.length === 0) jamEntryIdByTrackIdRef.current.delete(removedTrack.id);
        if (entryId) {
          void servers
            .client(MusicJamService, st.server)
            .removeJamQueueTrack({ code: jamRef.current.code, entryId })
            .then((res) => {
              if (res.session) {
                lastJamQueueSigRef.current = res.session.queue.map((e) => e.id).join(",");
                lastJamStampRef.current = `${res.session.updatedAt?.seconds ?? 0n}:${res.session.updatedAt?.nanos ?? 0}`;
                populateJamEntryMap(jamEntryIdByTrackIdRef.current, res.session);
                setJam(res.session);
              }
            })
            .catch(() => {});
        }
      }
      const nextQ = [...st.queue.slice(0, idx), ...st.queue.slice(idx + 1)];
      if (nextQ.length === 0) {
        mvControllerRef.current?.pause();
        engine.stop();
        setMvSessionActive(false);
        queuePlaybackModeRef.current = "audio";
        playbackModeRef.current = "audio";
        setPlaybackModeState("audio");
        setQueue([]);
        setIndex(-1);
        persistQueue(st.server, [], 0, st.shuffle, st.repeat, 0);
        return;
      }
      let nextIdx = st.index;
      if (idx < st.index) {
        nextIdx = st.index - 1;
        setIndex(nextIdx);
      } else if (idx === st.index) {
        nextIdx = Math.min(idx, nextQ.length - 1);
        setIndex(nextIdx);
        if (st.server) void loadAndPlay(st.server, nextQ[nextIdx]!, 0);
      }
      setQueue(nextQ);
      persistQueue(st.server, nextQ, nextIdx, st.shuffle, st.repeat, idx === st.index ? 0 : clockStore.getSnapshot().positionMs);
    },
    [clockStore, engine, loadAndPlay, persistQueue],
  );

  const moveItem = useCallback(
    (from: number, to: number) => {
      const st = stateRef.current;
      if (from < 0 || from >= st.queue.length || to < 0 || to >= st.queue.length || from === to) return;
      const copy = [...st.queue];
      const [moved] = copy.splice(from, 1);
      copy.splice(to, 0, moved!);
      let nextIdx = st.index;
      if (st.index === from) nextIdx = to;
      else if (from < st.index && to >= st.index) nextIdx = st.index - 1;
      else if (from > st.index && to <= st.index) nextIdx = st.index + 1;
      setQueue(copy);
      setIndex(nextIdx);
      persistQueue(st.server, copy, nextIdx, st.shuffle, st.repeat, clockStore.getSnapshot().positionMs);
    },
    [clockStore, persistQueue],
  );

  const syncLocalFavorite = useCallback((itemId: string, favorite: boolean) => {
    setQueue((q) => {
      let changed = false;
      const next = q.map((it) => {
        if (it.id !== itemId) return it;
        changed = true;
        return {
          ...it,
          userData: it.userData ? { ...it.userData, favorite } : ({ favorite } as Item["userData"]),
        };
      });
      return changed ? next : q;
    });
  }, []);

  const clearQueue = useCallback(() => {
    flushListenTracker(false);
    listenTrackerRef.current = null;
    loadAbortRef.current?.abort();
    prefetchAbortRef.current?.abort();
    stopProgressPoll();
    browserBufRef.current = 0;
    serverBufRef.current = 0;
    mvControllerRef.current?.pause();
    engine.stop();
    if (playbackRef.current) {
      const old = playbackRef.current;
      playbackRef.current = null;
      void old.stop();
    }
    setMvSessionActive(false);
    queuePlaybackModeRef.current = "audio";
    playbackModeRef.current = "audio";
    setPlaybackModeState("audio");
    setQueue([]);
    setIndex(-1);
    setLyricsLoading(false);
    clockStore.update({ positionMs: 0, durationMs: 0, bufferedRatio: 0, buffering: false });
    setDrawerTab("none");
    setViewMode("bar");
    if (stateRef.current.server?.token) {
      persistQueue(stateRef.current.server, [], 0, stateRef.current.shuffle, stateRef.current.repeat, 0);
    }
  }, [clockStore, engine, flushListenTracker, persistQueue, stopProgressPoll]);

  // Prefetch the next track in the queue once the current track is playing
  // steadily (modeled on mygo-music/internal/player/ahead.go), so skipping or
  // advancing to the next track starts instantaneously from the warm buffer.
  // Strictly disabled during MV queue playback and for any MV entry (docs/music.md §6.4 / R2-5).
  useEffect(() => {
    if (!playing || resolving || !server || queue.length <= 1 || shuffle || repeat === RepeatMode.ONE) return;
    if (playbackMode === "mv" && queuePlaybackModeRef.current === "mv") return;
    let nextIdx = index + 1;
    while (nextIdx < queue.length) {
      const cand = queue[nextIdx]!;
      const m = isOnlineTrackId(cand.id) ? onlineMetaRef.current[cand.id] : undefined;
      if (m?.track.unavailable && !m.localItemId && !m.track.localItemId) {
        nextIdx++;
        continue;
      }
      break;
    }
    if (nextIdx >= queue.length) {
      if (repeat === RepeatMode.ALL && index !== 0) nextIdx = 0;
      else return;
    }
    const nextTrack = queue[nextIdx];
    if (!nextTrack || nextTrack.kind === ItemKind.MUSIC_VIDEO) return;
    if (!isOnlineTrackId(nextTrack.id)) {
      // Unified pre-buffering for local/cloud next tracks in mixed queues.
      const timer = window.setTimeout(() => {
        void servers.client(MusicLibraryService, server).prefetchLocalTrack({ itemId: nextTrack.id }).catch(() => {});
      }, 2500);
      return () => window.clearTimeout(timer);
    }
    const meta = onlineMetaRef.current[nextTrack.id];
    if (!meta || meta.track.isVideo || meta.track.kind === "video" || !meta.track.externalId) return;
    const prefQual = musicPrefs.audioQuality;
    const qualityParam = prefQual === "original" ? "lossless" : prefQual === "high" ? "high" : "standard";
    if (prefetchRef.current?.trackId === nextTrack.id && prefetchRef.current.quality === qualityParam) return;

    let cancelled = false;
    let started = false;
    let ctrl: AbortController | null = null;
    const triggerPrefetch = () => {
      if (cancelled || started) return;
      started = true;
      ctrl = new AbortController();
      prefetchAbortRef.current = ctrl;
      const mpNow = prefs().music;
      void servers
        .client(MusicDiscoverService, server)
        .resolveOnlineTrack(
          {
            pluginId: meta.track.pluginId,
            externalIdKey: meta.track.externalIdKey,
            externalId: meta.track.externalId,
            title: meta.track.title,
            artist: meta.track.artist,
            quality: qualityParam,
            sourcePriority: mpNow.sourcePriority,
            disableRescue: !mpNow.crossPlatformRescue,
            durationMs: meta.track.durationMs,
          },
          { headers: { "X-Mavio-Prefetch": "1" }, signal: ctrl.signal },
        )
        .then((res) => {
          if (cancelled || ctrl?.signal.aborted) return;
          prefetchRef.current = {
            trackId: nextTrack.id,
            quality: qualityParam,
            sourcePriority: mpNow.sourcePriority,
            crossPlatformRescue: mpNow.crossPlatformRescue,
            res,
          };
          if (res.streamPath) {
            const nextUrl = `${server.url.replace(/\/$/, "")}${res.streamPath}`;
            engine.setCrossfadeSec(prefs().music.crossfadeSec);
            engine.preloadNext(nextUrl);
          }
        })
        .catch(() => {});
    };

    // Wait until the current track is actively playing with a healthy buffer (>=60%)
    // or 10s have elapsed so prefetching never competes with the current track's startup.
    const isHealthy = () => {
      const snap = clockStore.getSnapshot();
      return !snap.buffering && snap.bufferedRatio >= 0.6;
    };
    const unsub = clockStore.subscribe(() => {
      if (isHealthy()) {
        unsub();
        triggerPrefetch();
      }
    });
    if (isHealthy()) {
      unsub();
      triggerPrefetch();
    }
    const timer = window.setTimeout(() => {
      unsub();
      if (!clockStore.getSnapshot().buffering) triggerPrefetch();
    }, 10_000);
    return () => {
      cancelled = true;
      ctrl?.abort();
      unsub();
      window.clearTimeout(timer);
    };
  }, [clockStore, index, musicPrefs.audioQuality, playbackMode, playing, queue, repeat, resolving, server, shuffle, servers]);

  // Preload covers for the current track and nearby queue neighbors (+3 / -2)
  // at both 160px (mini-player / tint / progressive preview) and 800px (full
  // player) so switching tracks renders artwork on Frame 1 with zero blank flash.
  useEffect(() => {
    if (!server || queue.length === 0 || index < 0) return;
    const offsets = [0, 1, 2, -1, 3, -2];
    const seen = new Set<number>();
    for (const off of offsets) {
      let idx = index + off;
      if (idx < 0 || idx >= queue.length) {
        if (repeat === RepeatMode.ALL && queue.length > 1) {
          idx = ((idx % queue.length) + queue.length) % queue.length;
        } else {
          continue;
        }
      }
      if (seen.has(idx)) continue;
      seen.add(idx);
      const item = queue[idx];
      if (!item) continue;
      preloadCover(coverUrlFor(item, 800));
      preloadCover(coverUrlFor(item, 160));
    }
  }, [coverUrlFor, index, queue, repeat, server]);

  // Pause background music & MV if the user enters the full video player screen (Movies / Concerts).
  useEffect(() => {
    if (pathname.includes("/play/")) {
      if (playbackModeRef.current === "mv") {
        mvControllerRef.current?.pause();
      }
      if (stateRef.current.playing) {
        engine.pause();
      }
    }
  }, [engine, pathname]);

  // Global music keyboard shortcuts (modeled on mygo-music/internal/app/ui_main.go):
  // Space toggles play/pause globally whenever no text input is focused and not in video player;
  // when Now Playing is open, Arrow keys seek/volume, Shift+Arrow skips, M mutes, L likes.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const isEditable = (el: EventTarget | null) => {
      if (!(el instanceof HTMLElement)) return false;
      const tag = el.tagName;
      return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (pathname.includes("/play/") || stateRef.current.queue.length === 0) return;
      if (isEditable(e.target)) return;
      if (e.key === " " && !e.metaKey && !e.ctrlKey && !e.altKey) {
        // Avoid hijacking Space when a button/link explicitly has keyboard focus.
        const active = document.activeElement;
        if (active instanceof HTMLButtonElement || active instanceof HTMLAnchorElement) return;
        e.preventDefault();
        togglePlay();
        return;
      }
      if (viewMode !== "full") return;
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === "ArrowRight") {
        e.preventDefault();
        if (e.shiftKey) next();
        else {
          const snap = clockStore.getSnapshot();
          seek(Math.min(snap.durationMs, snap.positionMs + 5000));
        }
      } else if (e.key === "ArrowLeft") {
        e.preventDefault();
        if (e.shiftKey) prev();
        else {
          const snap = clockStore.getSnapshot();
          seek(Math.max(0, snap.positionMs - 5000));
        }
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setVolume(Math.min(1, volume + 0.05));
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        setVolume(Math.max(0, volume - 0.05));
      } else if (e.key === "m" || e.key === "M") {
        e.preventDefault();
        toggleMute();
      } else if (e.key === "l" || e.key === "L") {
        e.preventDefault();
        void toggleOnlineLike();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [clockStore, next, pathname, prev, seek, setVolume, toggleMute, toggleOnlineLike, togglePlay, viewMode, volume]);

  // Media Session API integration (lock-screen / OS media keys).
  useEffect(() => {
    if (typeof navigator === "undefined" || !("mediaSession" in navigator) || !current || !server) return;
    const imgUrl = coverUrlFor(current, 512);
    navigator.mediaSession.metadata = new MediaMetadata({
      title: current.name,
      artist: (current.artists.length ? current.artists : current.albumArtists).join(", "),
      album: current.albumName,
      artwork: imgUrl ? [{ src: imgUrl, sizes: "512x512" }] : [],
    });
    navigator.mediaSession.setActionHandler("play", () => {
      if (playbackModeRef.current === "mv") {
        if (!mvSessionActiveRef.current) {
          setMvSessionActive(true);
          return;
        }
        void mvControllerRef.current?.play().catch(() => {});
      } else {
        void engine.play();
      }
    });
    navigator.mediaSession.setActionHandler("pause", () => {
      if (playbackModeRef.current === "mv") {
        mvControllerRef.current?.pause();
      } else {
        engine.pause();
      }
    });
    navigator.mediaSession.setActionHandler("previoustrack", () => prev());
    navigator.mediaSession.setActionHandler("nexttrack", () => next());
    navigator.mediaSession.setActionHandler("seekto", (d) => {
      if (d.seekTime !== undefined) seek(d.seekTime * 1000);
    });
  }, [coverUrlFor, current, engine, next, prev, seek, server]);

  const getLivePositionMs = useCallback((): number => {
    if (playbackModeRef.current === "mv" && mvControllerRef.current) {
      return mvControllerRef.current.getPositionMs();
    }
    const live = engine.getPositionMs();
    if (live !== null) return live;
    return clockStore.getSnapshot().positionMs;
  }, [clockStore, engine]);

  const [jam, setJam] = useState<JamSession | null>(null);
  const [jamBusy, setJamBusy] = useState(false);
  const jamRef = useRef<JamSession | null>(null);
  jamRef.current = jam;
  const lastJamStampRef = useRef<string>("");
  const lastJamQueueSigRef = useRef<string>("");
  const applyingRemoteJamRef = useRef<boolean>(false);
  const jamEntryIdByTrackIdRef = useRef<Map<string, string[]>>(new Map());

  const syncJamEntryMap = useCallback((sess: JamSession) => {
    populateJamEntryMap(jamEntryIdByTrackIdRef.current, sess);
  }, []);

  // Register online music play handler for AssistantProvider ClientActions.
  useEffect(() => {
    activeOnlineMusicPlayHandler = (srv, tracks, startIndex = 0) => {
      playOnlineTracks(srv, tracks, startIndex);
    };
    return () => {
      activeOnlineMusicPlayHandler = null;
    };
  }, [playOnlineTracks]);

  const hydrateJamQueue = useCallback(
    async (srv: ServerEntry, sess: JamSession) => {
      syncJamEntryMap(sess);
      const sig = sess.queue.map((e) => e.id).join(",");
      if (sess.queue.length === 0) {
        if (lastJamQueueSigRef.current !== "") {
          lastJamQueueSigRef.current = "";
          applyingRemoteJamRef.current = true;
          try {
            engine.stop();
            setQueue([]);
            setIndex(-1);
          } finally {
            queueMicrotask(() => {
              applyingRemoteJamRef.current = false;
            });
          }
        }
        return;
      }
      if (sig === lastJamQueueSigRef.current) return;
      lastJamQueueSigRef.current = sig;

      const resolved: Array<{ item?: Item; onlineTrack?: OnlineMusicTrack; isVideo?: boolean }> = [];
      for (const e of sess.queue) {
        const isVid = e.mediaType === "video";
        if (e.item) {
          resolved.push({ item: e.item, isVideo: isVid || e.item.kind === ItemKind.MUSIC_VIDEO });
          continue;
        }
        if (e.itemId) {
          try {
            const r = await servers.client(ItemService, srv).getItem({ id: e.itemId });
            if (r.item) {
              resolved.push({ item: r.item, isVideo: isVid || r.item.kind === ItemKind.MUSIC_VIDEO });
              continue;
            }
          } catch {
            // fall through to onlineTrack
          }
        }
        if (e.onlineTrack) {
          const ot =
            isVid || e.mvId
              ? create(OnlineMusicTrackSchema, {
                  ...e.onlineTrack,
                  kind: isVid ? "video" : e.onlineTrack.kind,
                  isVideo: isVid ? true : e.onlineTrack.isVideo,
                  mvId: e.mvId || e.onlineTrack.mvId,
                })
              : e.onlineTrack;
          resolved.push({ onlineTrack: ot, isVideo: isVid });
        }
      }
      if (resolved.length > 0) {
        applyingRemoteJamRef.current = true;
        try {
          const targetIdx = Math.min(Math.max(0, sess.currentIndex), resolved.length - 1);
          const startAtSec = sess.positionMs > 1500n ? Number(sess.positionMs) / 1000 : undefined;
          const activeIsVideo = !!resolved[targetIdx]?.isVideo;
          await playMixedTracks(srv, resolved, targetIdx, {
            startAtSec,
            playbackMode: activeIsVideo ? "mv" : "audio",
          });
          if (!sess.playing) {
            if (playbackModeRef.current === "mv") mvControllerRef.current?.pause();
            else engine.pause();
          }
        } finally {
          applyingRemoteJamRef.current = false;
        }
      }
    },
    [engine, playMixedTracks, servers, syncJamEntryMap],
  );

  const startJam = useCallback(async () => {
    const st = stateRef.current;
    const srv = st.server ?? connectedServers[0];
    if (!srv) return;
    setJamBusy(true);
    try {
      const initialQueue = st.queue
        .slice(0, 50)
        .map((it) => {
          if (!isOnlineTrackId(it.id)) {
            return {
              itemId: it.id,
              mediaType: it.kind === ItemKind.MUSIC_VIDEO ? "video" : "audio",
              mvId: it.kind === ItemKind.MUSIC_VIDEO ? it.id : "",
            };
          }
          const meta = onlineMetaRef.current[it.id];
          if (!meta?.track) return null;
          return {
            itemId: "",
            onlineTrack: meta.track,
            mediaType: meta.track.isVideo || meta.track.kind === "video" ? "video" : "audio",
            mvId: meta.track.mvId || "",
          };
        })
        .filter((x): x is NonNullable<typeof x> => x !== null);
      const res = await servers.client(MusicJamService, srv).createJamSession({
        name: "Music Jam",
        initialQueue,
      });
      if (res.session) {
        if (!st.server) setServer(srv);
        lastJamQueueSigRef.current = res.session.queue.map((e) => e.id).join(",");
        lastJamStampRef.current = `${res.session.updatedAt?.seconds ?? 0n}:${res.session.updatedAt?.nanos ?? 0}`;
        syncJamEntryMap(res.session);
        setJam(res.session);
        void servers
          .client(MusicJamService, srv)
          .updateJamPlayback({
            code: res.session.code,
            currentIndex: Math.max(0, st.index),
            playing: st.playing,
            positionMs: BigInt(Math.max(0, Math.round(getLivePositionMs()))),
          })
          .then((u) => {
            if (u.session) {
              lastJamStampRef.current = `${u.session.updatedAt?.seconds ?? 0n}:${u.session.updatedAt?.nanos ?? 0}`;
              setJam(u.session);
            }
          })
          .catch(() => {});
      }
    } catch {
      // ignore transient errors
    } finally {
      setJamBusy(false);
    }
  }, [connectedServers, getLivePositionMs, servers, syncJamEntryMap]);

  const joinJam = useCallback(
    async (rawCode: string) => {
      const srv = stateRef.current.server ?? connectedServers[0];
      const code = rawCode.trim().toUpperCase();
      if (!srv || !code) return;
      setJamBusy(true);
      try {
        const res = await servers.client(MusicJamService, srv).joinJamSession({ code });
        if (res.session) {
          if (!stateRef.current.server) setServer(srv);
          lastJamStampRef.current = `${res.session.updatedAt?.seconds ?? 0n}:${res.session.updatedAt?.nanos ?? 0}`;
          lastJamQueueSigRef.current = "";
          syncJamEntryMap(res.session);
          setJam(res.session);
          await hydrateJamQueue(srv, res.session);
        }
      } catch {
        // ignore invalid code
      } finally {
        setJamBusy(false);
      }
    },
    [connectedServers, hydrateJamQueue, servers, syncJamEntryMap],
  );

  const leaveJam = useCallback(async () => {
    const srv = stateRef.current.server ?? connectedServers[0];
    const curJam = jamRef.current;
    if (!srv || !curJam) return;
    setJamBusy(true);
    try {
      await servers.client(MusicJamService, srv).leaveJamSession({ code: curJam.code });
      lastJamQueueSigRef.current = "";
      jamEntryIdByTrackIdRef.current.clear();
      setJam(null);
    } finally {
      setJamBusy(false);
    }
  }, [connectedServers, servers]);

  // Broadcast local track / play-pause changes to the active Jam room (suppressed
  // while applying remote Jam updates to prevent ping-pong position=0 echo loops).
  useEffect(() => {
    if (!server || !jam || applyingRemoteJamRef.current) return;
    const posMs = BigInt(Math.max(0, Math.round(getLivePositionMs())));
    void servers
      .client(MusicJamService, server)
      .updateJamPlayback({
        code: jam.code,
        currentIndex: Math.max(0, index),
        playing,
        positionMs: posMs,
      })
      .then((r) => {
        if (r.session) {
          lastJamStampRef.current = `${r.session.updatedAt?.seconds ?? 0n}:${r.session.updatedAt?.nanos ?? 0}`;
          setJam(r.session);
        }
      })
      .catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [index, playing]);

  // Persistent 3s Jam poll living in MusicPlayerProvider (never dropped when opening FullPlayer).
  // Server keeps UpdatedAt anchored to the last real room mutation while extrapolating
  // live PositionMs, so normal ticks only apply gentle drift correction without locking local controls.
  useEffect(() => {
    const srv = server ?? connectedServers[0];
    if (!srv || !jam) return;
    const code = jam.code;
    const timer = window.setInterval(() => {
      void servers
        .client(MusicJamService, srv)
        .getJamSession({ code })
        .then(async (res) => {
          const s = res.session;
          if (!s) return;
          syncJamEntryMap(s);
          setJam(s);
          const stamp = `${s.updatedAt?.seconds ?? 0n}:${s.updatedAt?.nanos ?? 0}`;
          const st = stateRef.current;
          if (stamp === lastJamStampRef.current) {
            if (s.playing && st.playing && Math.abs(Number(s.positionMs) - getLivePositionMs()) > 4000) {
              seek(Number(s.positionMs));
            }
            return;
          }
          lastJamStampRef.current = stamp;
          const sig = s.queue.map((e) => e.id).join(",");
          if (sig !== lastJamQueueSigRef.current) {
            await hydrateJamQueue(srv, s);
            return;
          }
          applyingRemoteJamRef.current = true;
          try {
            const startAtSec = s.positionMs > 1500n ? Number(s.positionMs) / 1000 : undefined;
            if (s.currentIndex !== st.index && s.currentIndex >= 0 && s.currentIndex < st.queue.length) {
              await jumpTo(s.currentIndex, 0, { startAtSec });
              if (!s.playing) {
                if (playbackModeRef.current === "mv") mvControllerRef.current?.pause();
                else engine.pause();
              }
            } else {
              if (s.playing !== st.playing) {
                if (playbackModeRef.current === "mv") {
                  if (s.playing) void mvControllerRef.current?.play().catch(() => {});
                  else mvControllerRef.current?.pause();
                } else {
                  if (s.playing) void engine.play();
                  else engine.pause();
                }
              }
              const driftMs = Math.abs(Number(s.positionMs) - getLivePositionMs());
              if (driftMs > 4000) {
                seek(Number(s.positionMs));
              }
            }
          } finally {
            // Release on the next microtask so React state commits from the remote
            // update settle before local broadcast effect re-enables.
            queueMicrotask(() => {
              applyingRemoteJamRef.current = false;
            });
          }
        })
        .catch(() => {});
    }, 3000);
    return () => window.clearInterval(timer);
  }, [connectedServers, engine, getLivePositionMs, hydrateJamQueue, jam, jumpTo, seek, server, servers, syncJamEntryMap]);

  const setPlaybackMode = useCallback(
    (mode: MusicPlaybackMode, opts?: { mvPositionSec?: number; mvDurationSec?: number }) => {
      if (mode === playbackModeRef.current) return;
      const stCur = stateRef.current;
      const curItem = stCur.index >= 0 && stCur.index < stCur.queue.length ? stCur.queue[stCur.index] : undefined;
      const curMeta = curItem && isOnlineTrackId(curItem.id) ? onlineMetaRef.current[curItem.id] : undefined;
      if (mode === "audio" && !hasPairedAudioTrack(curItem, curMeta)) {
        // Standalone local or platform MV without a paired audio track cannot switch to studio audio.
        return;
      }
      if (mode === "mv") {
        const curSec = getLivePositionMs() / 1000;
        setMvAudioHandoffSec(curSec);
        engine.pause();
        setPlaying(false);
        setPlaybackModeState("mv");
        playbackModeRef.current = "mv";
        setMvSessionActive(true);
        setViewMode("full");
      } else {
        void mvControllerRef.current?.exitPiP();
        mvControllerRef.current?.pause();
        setMvSessionActive(false);
        setPlaybackModeState("audio");
        playbackModeRef.current = "audio";
        const audioDurSec = curItem?.runtime ? durationMs(curItem.runtime) / 1000 : clockStore.getSnapshot().durationMs / 1000;
        const mvPos = opts?.mvPositionSec ?? mvSnapRef.current.positionSec;
        const mvDur = opts?.mvDurationSec ?? mvSnapRef.current.durationSec;
        const syncStartSec =
          mvPos > 0.5 && mvDur > 0 && audioDurSec > 0 && Math.abs(mvDur - audioDurSec) <= 5 && mvPos < audioDurSec - 1
            ? mvPos
            : 0;
        if (stCur.server && curItem) {
          if (loadedAudioTrackIdRef.current === curItem.id) {
            engine.seek(syncStartSec);
            clockStore.update({ positionMs: Math.round(syncStartSec * 1000) });
            void engine.play().catch(() => {});
            setPlaying(true);
          } else {
            void loadAndPlay(stCur.server, curItem, 0, { startAtSec: syncStartSec });
          }
        }
      }
      const st = stateRef.current;
      if (st.server && st.queue.length > 0) {
        persistQueue(st.server, st.queue, st.index, st.shuffle, st.repeat, clockStore.getSnapshot().positionMs);
      }
    },
    [clockStore, engine, getLivePositionMs, loadAndPlay, persistQueue, setMvSessionActive],
  );

  // Smart FullPlayer collapse (docs/music.md §6.4 / P1-2 / R2-1):
  // - Paired ±5s synced MV switched from an audio track: hand back to AudioEngine seamlessly.
  // - Standalone MV (local KindMusicVideo or launched from /music/videos / MV shelf) OR
  //   >5s story MV cut: keep MV playing uninterrupted in compact floating PiP (+ native PiP)
  //   without ever comparing MV duration against itself or hijacking audio playback.
  const dismissFullPlayer = useCallback(() => {
    if (playbackModeRef.current === "mv") {
      const st = stateRef.current;
      const curItem = st.index >= 0 && st.index < st.queue.length ? st.queue[st.index] : undefined;
      const curMeta = curItem && isOnlineTrackId(curItem.id) ? onlineMetaRef.current[curItem.id] : undefined;
      const isStandaloneMv =
        queuePlaybackModeRef.current === "mv" ||
        !hasPairedAudioTrack(curItem, curMeta) ||
        !!curMeta?.track.isVideo ||
        curMeta?.track.kind === "video";
      const snap = mvSnapRef.current;
      const audioDurSec = curItem?.runtime ? durationMs(curItem.runtime) / 1000 : 0;
      const mvDurSec = snap.durationSec;
      if (!isStandaloneMv && mvDurSec > 0 && audioDurSec > 0 && Math.abs(mvDurSec - audioDurSec) <= 5) {
        setPlaybackMode("audio", { mvPositionSec: snap.positionSec, mvDurationSec: mvDurSec });
      } else {
        void mvControllerRef.current?.requestPiP().catch(() => {});
      }
    }
    setViewMode("bar");
  }, [setPlaybackMode]);

  const playMusicVideo = useCallback(
    (srv: ServerEntry, video: OnlineMusicVideo) => {
      if (video.localItemId && video.pluginId === "local") {
        const localItem = create(ItemSchema, {
          id: video.localItemId,
          kind: ItemKind.MUSIC_VIDEO,
          name: video.title,
          artists: video.artist ? [video.artist] : [],
          runtime: video.durationMs > 0n ? durationFromMs(Number(video.durationMs)) : undefined,
        });
        engine.pause();
        loadedAudioTrackIdRef.current = "";
        setPlaying(false);
        setServer(srv);
        setQueue([localItem]);
        setIndex(0);
        setMvAudioHandoffSec(0);
        queuePlaybackModeRef.current = "mv";
        setPlaybackModeState("mv");
        playbackModeRef.current = "mv";
        setMvSessionActive(true);
        setDrawerTab("none");
        setViewMode("full");
        persistQueue(srv, [localItem], 0, stateRef.current.shuffle, stateRef.current.repeat, 0);
        return;
      }
      // Never stuff QQ/NetEase MV IDs into audio externalId (different ID namespace; R2-1).
      // Only YouTube shares videoId == audio track ID when video.trackId is unset.
      const resolvedAudioId = video.trackId || (video.pluginId === "dev.mavio.music-youtube" ? video.mvId : "");
      const track = create(OnlineMusicTrackSchema, {
        pluginId: video.pluginId,
        pluginName: video.pluginName,
        externalIdKey: video.pluginId.replace(/^dev\.mavio\.music-/, ""),
        externalId: resolvedAudioId,
        title: video.title,
        artist: video.artist,
        coverUrl: video.coverUrl,
        durationMs: video.durationMs,
        kind: "video",
        mvId: video.mvId,
        isVideo: true,
        localMvItemId: video.localItemId,
      });
      const id = onlineTrackId(track);
      const item = onlineTrackToItem(track);
      setOnlineMeta((prev) => {
        const next = { ...prev, [id]: { ...prev[id], track } };
        onlineMetaRef.current = next;
        return next;
      });
      engine.pause();
      loadedAudioTrackIdRef.current = "";
      setPlaying(false);
      setServer(srv);
      setQueue([item]);
      setIndex(0);
      setMvAudioHandoffSec(0);
      queuePlaybackModeRef.current = "mv";
      setPlaybackModeState("mv");
      playbackModeRef.current = "mv";
      setMvSessionActive(true);
      setDrawerTab("none");
      setViewMode("full");
      persistQueue(srv, [item], 0, stateRef.current.shuffle, stateRef.current.repeat, 0);
    },
    [engine, persistQueue, setMvSessionActive],
  );

  const value = useMemo<MusicPlayerValue>(
    () => ({
      server,
      queue,
      index,
      current,
      analysis,
      onlineMeta,
      activeStation,
      jam,
      jamBusy,
      startJam,
      joinJam,
      leaveJam,
      resolving,
      lyricsLoading,
      playing,
      shuffle,
      repeat,
      playMode,
      volume,
      muted,
      loudnessNorm,
      crossfadeSec,
      eqPreset,
      eqGains,
      viewMode,
      drawerTab,
      nowPlayingPane,
      playbackMode,
      mvAudioHandoffSec,
      getMvSnapshot,
      setVerifiedMv,
      setPlaybackMode,
      dismissFullPlayer,
      playMusicVideo,
      error,
      engine,
      getLivePositionMs,
      platformOf,
      promptPlatformSignIn,
      coverUrlFor,
      playTracks,
      enqueue,
      playOnlineTracks,
      playMixedTracks,
      switchTrackSource,
      enqueueOnline,
      startOnlineStation,
      exitStation,
      toggleOnlineLike,
      playNext,
      startSongRadio,
      jumpTo,
      togglePlay,
      next,
      prev,
      seek,
      toggleShuffle,
      cycleRepeat,
      cyclePlayMode,
      setVolume,
      toggleMute,
      setLoudnessNorm,
      setCrossfadeSec,
      selectEqPreset,
      setEqBand,
      setViewMode,
      setDrawerTab,
      setNowPlayingPane,
      openNowPlaying,
      removeAt,
      moveItem,
      clearQueue,
      syncLocalFavorite,
    }),
    [
      server,
      queue,
      index,
      current,
      analysis,
      onlineMeta,
      activeStation,
      jam,
      jamBusy,
      startJam,
      joinJam,
      leaveJam,
      resolving,
      lyricsLoading,
      playing,
      shuffle,
      repeat,
      playMode,
      volume,
      muted,
      loudnessNorm,
      crossfadeSec,
      eqPreset,
      eqGains,
      viewMode,
      drawerTab,
      nowPlayingPane,
      playbackMode,
      mvAudioHandoffSec,
      getMvSnapshot,
      setVerifiedMv,
      setPlaybackMode,
      dismissFullPlayer,
      playMusicVideo,
      error,
      engine,
      getLivePositionMs,
      platformOf,
      promptPlatformSignIn,
      coverUrlFor,
      playTracks,
      enqueue,
      playOnlineTracks,
      playMixedTracks,
      switchTrackSource,
      enqueueOnline,
      startOnlineStation,
      exitStation,
      toggleOnlineLike,
      playNext,
      startSongRadio,
      jumpTo,
      togglePlay,
      next,
      prev,
      seek,
      toggleShuffle,
      cycleRepeat,
      cyclePlayMode,
      setVolume,
      toggleMute,
      setLoudnessNorm,
      setCrossfadeSec,
      selectEqPreset,
      setEqBand,
      setViewMode,
      setDrawerTab,
      setNowPlayingPane,
      openNowPlaying,
      removeAt,
      moveItem,
      clearQueue,
      syncLocalFavorite,
    ],
  );

  const hideOverlay = ["/sign-in", "/setup", "/auth/callback", "/invite"].includes(pathname) || pathname.includes("/play/");
  const maskUnderlying = !hideOverlay && !!current && !!server && viewMode === "full" && fullOpaque;
  const activeMvMeta = current && isOnlineTrackId(current.id) ? onlineMeta[current.id] : undefined;
  const activeVerifiedMv = current ? verifiedMvMap[current.id] : undefined;
  const activeMvArtists = current
    ? (current.artists.length ? current.artists : current.albumArtists).join(", ")
    : "";
  const activeAudioDurSec = current?.runtime ? durationMs(current.runtime) / 1000 : 0;

  return (
    <MusicClockContext.Provider value={clockStore}>
      <MusicPlayerContext.Provider value={value}>
        <div style={maskUnderlying ? { visibility: "hidden" } : undefined}>{children}</div>
        {!hideOverlay && current && server && (
          <>
            {viewMode === "full" ? <FullPlayer onOpaqueChange={setFullOpaque} /> : <MiniPlayer />}
            {playbackMode === "mv" && mvSessionActive && (
              <MusicVideoStage
                target={{
                  server,
                  localItemId:
                    current.kind === ItemKind.MUSIC_VIDEO
                      ? current.id
                      : activeMvMeta?.track.localMvItemId || activeVerifiedMv?.localItemId || undefined,
                  pluginId: activeMvMeta?.track.pluginId || activeVerifiedMv?.pluginId || undefined,
                  mvId: activeMvMeta?.track.mvId || activeVerifiedMv?.mvId || undefined,
                  trackId: activeMvMeta?.track.externalId || undefined,
                  localTrackId: !isOnlineTrackId(current.id) && current.kind === ItemKind.TRACK ? current.id : undefined,
                  title: current.name,
                  artist: activeMvArtists,
                  audioDurationSec: activeAudioDurSec,
                  initialAudioSec: mvAudioHandoffSec,
                }}
                compact={viewMode !== "full"}
                hasPairedAudio={hasPairedAudioTrack(current, activeMvMeta)}
                inJam={!!jam}
                volume={volume}
                muted={muted}
                playMode={playMode}
                onRegisterController={registerMvController}
                onSnapshot={handleMvSnapshot}
                onEnded={() => handleEndedRef.current()}
                onExpand={() => setViewMode("full")}
                onBackToAudio={() => setPlaybackMode("audio")}
                onJamStoryBlocked={() => {
                  setError(t("music.mvUnavailable"));
                  setPlaybackMode("audio");
                }}
                onTogglePlay={togglePlay}
                onSeek={seek}
                onNext={next}
                onPrev={prev}
                onCyclePlayMode={cyclePlayMode}
                onSetVolume={setVolume}
                onToggleMute={toggleMute}
              />
            )}
          </>
        )}
        {!hideOverlay && viewMode !== "full" && (current || drawerTab === "queue" || !!jam) && <QueueDrawer />}
        {signInPrompt && (
          <PlatformSignInOverlay
            server={signInPrompt.server}
            pluginId={signInPrompt.pluginId}
            onClose={() => setSignInPrompt(null)}
          />
        )}
      </MusicPlayerContext.Provider>
    </MusicClockContext.Provider>
  );
}

/** Inline sign-in sheet triggered automatically when a music platform returns Unauthenticated. */
function PlatformSignInOverlay({
  server,
  pluginId,
  onClose,
}: {
  server: ServerEntry;
  pluginId: string;
  onClose: () => void;
}) {
  const accounts = useLinkedAccounts(server, "music");
  const match = (accounts.data ?? []).find((a) => a.pluginId === pluginId && a.provider);
  if (match?.provider) {
    return (
      <AccountLoginSheet
        server={server}
        pluginId={match.pluginId}
        providerId={match.provider.id}
        providerName={match.provider.name}
        methods={match.provider.methods}
        shared={false}
        onClose={onClose}
      />
    );
  }
  const name = pluginId.replace(/^dev\.mavio\./, "");
  return (
    <Sheet title={t("music.signInRequiredTitle", { platform: name })} onClose={onClose}>
      <div className="flex flex-col gap-4">
        <p className="type-callout text-text-secondary">{t("music.signInRequiredDetail", { platform: name })}</p>
        {accounts.isPending ? (
          <p className="type-footnote text-text-tertiary">…</p>
        ) : (
          <Link
            to="/settings/$section"
            params={{ section: "music" }}
            search={{ server: server.id, music: "accounts" }}
            onClick={onClose}
            className="inline-flex h-10 items-center justify-center rounded-xl bg-accent px-4 type-callout font-semibold text-on-accent hover:opacity-90"
          >
            {t("settings.musicAccounts")}
          </Link>
        )}
      </div>
    </Sheet>
  );
}

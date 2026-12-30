// The player (docs/clients.md §4.1, §6.5): the server decides how the
// browser plays an item; hls.js plays HLS where Media Source Extensions
// exist, Safari plays it natively. Progress is reported every 10 seconds
// and on pause, seek and stop. As the Mac app's, the controls' row has a
// menu each of the speed, subtitles, audio and quality and of how the item
// plays; on the television a side panel has them. An episode's end starts
// the next; a queue's entry's end, as a playlist's, starts the queue's next,
// which, with its previous, the controls also go to.
// Other devices of the user control it remotely (§6.3.23), and it follows
// the SyncPlay group playing its item (§6.3.24). A track shows its lyrics
// (§6.3.27). The assistant controls it (docs/assistant.md §5.2).
// Administrators search the providers' subtitles from the subtitles' panel
// and play with the one downloaded (§6.3.21), and a track's lyrics from the
// lyrics providers (§6.3.27). ASS and SSA subtitles keep their styles,
// drawn by JASSUB (styled-subtitles.ts), which loads as one plays.
import {
  capabilities,
  errorMessage,
  isUnreachable,
  nativeHls,
  Playback,
  type PlayQueue,
  queueStep,
  type ServerEntry,
  urlOf,
  useAdminServers,
  useItem,
  useItemSubtitles,
  useLyrics,
  useNextEpisode,
  useServer,
  useServersStore,
} from "@mavio/client-ts";
import { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import { type MediaStream, StreamKind } from "@mavio/proto/mavio/library/v1/media_pb";
import { durationMs } from "@bufbuild/protobuf/wkt";
import { PlayMethod, SubtitleMethod, type SubtitleTrack } from "@mavio/proto/mavio/playback/v1/playback_pb";
import { PlayStateCommand } from "@mavio/proto/mavio/session/v1/session_pb";
import { useQueryClient } from "@tanstack/react-query";
import { getRouteApi, useRouter } from "@tanstack/react-router";
import type Hls from "hls.js";
import { type ReactNode, type RefObject, useCallback, useEffect, useRef, useState } from "react";

import { AssistantButton } from "../assistant/panel.tsx";
import { registerPlayer } from "../assistant/player.ts";
import { Slider, Tabs } from "../controls/inputs.tsx";
import { Menu, MenuChoice, MenuFact, MenuItem, MenuLabel, MenuOption, MenuSeparator } from "../controls/menu.tsx";
import { Tip } from "../controls/tooltip.tsx";
import { useServerEvents } from "../events.tsx";
import { locale, t } from "../i18n.ts";
import { rangeOf } from "./media-badges.ts";
import { Icon, type IconName } from "../icon.tsx";
import { prefs, type Quality, qualities, qualityBitrate, setPrefs, usePrefs } from "../prefs.ts";
import { playQueueAt, usePlayQueue } from "../queue.ts";
import { useGroupPlayer } from "../syncplay.tsx";
import { Spinner, StatusView } from "../ui.tsx";
import { headerTitle } from "./item-title.ts";
import { LyricsSearch, LyricsView } from "./lyrics.tsx";
import { SubtitleSearchResults, useItemSubtitleSearch } from "./item-subtitles.tsx";
import { Select } from "../controls/select.tsx";
import { PictureInPictureControls, usePictureInPicture } from "./pip.tsx";
import { joinedLabel, showSecondary } from "./secondary-cues.ts";
import { assChoices, cueCss, placeCue, stepSize, useChangeLook, useLook } from "../subtitle-appearance.ts";
import { AssOverride } from "@mavio/proto/mavio/user/v1/user_pb";
import type { StyledSubtitles } from "./styled-subtitles.ts";
import { type ChapterMark, clock, SeekBar } from "./seekbar.tsx";
import { HELD_SPEED, Resumed, screenshot, SideButton, TouchSurface, useTouch } from "./player-touch.tsx";
import { GroupChip } from "./syncplay.tsx";
import { type TvChoice, TvControls, type TvTab } from "./tv-player.tsx";

const route = getRouteApi("/s/$serverId/play/$itemId");

const speeds = [0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4, 5];

/** Whether the screen is touched rather than pointed at, as the player starts its timer. */
const coarsePointer = () => typeof matchMedia !== "undefined" && matchMedia("(pointer: coarse)").matches;

/** A speed as the speed button shows it, 1.5×. */
const speedText = (r: number) => `${r}×`;

/** The tabs of the panel the settings' button opens on a touch screen. */
const settingsTabs: TvTab[] = ["audio", "quality", "info"];

/** Whether the browser lets a video's sound go to a device it picks. */
const sinkable = typeof HTMLMediaElement !== "undefined" && "setSinkId" in HTMLMediaElement.prototype;

/**
 * Whether this browser runs JASSUB, which draws styled subtitles: workers,
 * WebAssembly and canvases drawn off the main thread.
 */
const styledSupported =
  typeof Worker !== "undefined" &&
  typeof WebAssembly !== "undefined" &&
  typeof OffscreenCanvas !== "undefined" &&
  typeof HTMLCanvasElement !== "undefined" &&
  "transferControlToOffscreen" in HTMLCanvasElement.prototype;

/** Whether a subtitle track is ASS or SSA, which JASSUB draws. */
const isStyled = (format: string) => /^(ass|ssa)$/i.test(format);

/** How long after a click a second one makes it a double click, in milliseconds. */
const doubleClickMs = 300;

/** An offset in seconds, as "+0.3 s". */
function offsetText(s: number): string {
  return s === 0 ? "0 s" : `${s > 0 ? "+" : "−"}${Math.abs(s).toFixed(1)} s`;
}

const languageNames = new Intl.DisplayNames([locale], { type: "language" });
const englishNames = new Intl.DisplayNames(["en"], { type: "language" });

function languageOf(code: string, names = languageNames): string {
  try {
    return code && code !== "und" ? (names.of(code) ?? code) : "";
  } catch {
    return code;
  }
}

/** A track's name, its language then its title, and its codec and flags. */
function trackLabel(s: MediaStream): [string, string] {
  const details = [
    s.codec.toUpperCase(),
    s.channels ? (s.channels === 6 ? "5.1" : s.channels === 8 ? "7.1" : `${s.channels} ch`) : "",
    s.forced ? t("subtitles.forced") : "",
    s.hearingImpaired ? t("subtitles.hearingImpaired") : "",
  ]
    .filter(Boolean)
    .join(" · ");
  const language = languageOf(s.language);
  // A title that only names the language, as "English", is left out.
  const title = [language, languageOf(s.language, englishNames)].some((l) => l.toLowerCase() === s.title.trim().toLowerCase()) ? "" : s.title.trim();
  return [[language, title].filter(Boolean).join(" · ") || `#${s.index}`, details];
}

/** A subtitle track's name and details, with its translator for a translation. */
function subtitleLabel(s: SubtitleTrack, stream: MediaStream | undefined): [string, string] {
  const [name, details] = stream ? trackLabel(stream) : [s.title || languageOf(s.language) || `#${s.streamIndex}`, s.format.toUpperCase()];
  return [name, [details, s.translator && t("player.translatedBy", { translator: s.translator })].filter(Boolean).join(" · ")];
}

export function PlayerScreen() {
  const { serverId, itemId } = route.useParams();
  const server = useServer(serverId);
  const queue = usePlayQueue(itemId);
  if (!server?.token) return <StatusView icon="error" title={t("auth.unreachable")} />;
  // A queue may hold the item more than once: each entry plays anew.
  return <Player key={`${itemId} ${queue?.index ?? ""}`} server={server} itemId={itemId} queue={queue} />;
}

/** The streams and quality the user picked, which restart playback when they change. */
interface Selection {
  audio?: number;
  subtitle?: number;
  quality: Quality;
}

/** A menu of the desktop's row. */
type RowMenu = "audio" | "subtitles" | "quality" | "info" | "speed";

function Player({ server, itemId, queue }: { server: ServerEntry; itemId: string; queue?: PlayQueue }) {
  const servers = useServersStore();
  const router = useRouter();
  const qc = useQueryClient();
  const search = route.useSearch();
  const item = useItem(server, itemId);
  const next = useNextEpisode(server, item.data?.item);
  const video = useRef<HTMLVideoElement>(null);
  const shell = useRef<HTMLDivElement>(null);
  const playback = useRef<Playback>(undefined);
  // The user's subtitle style, which the cues and styled tracks are drawn in.
  const look = useLook(server);
  const changeLook = useChangeLook();
  const margin = look.bottomMargin;
  const [info, setInfo] = useState<Playback>();
  const [error, setError] = useState<string>();
  const [selection, setSelection] = useState<Selection>(() => ({ quality: prefs().quality, audio: search.audio, subtitle: search.subtitle }));
  // Whether ASS and SSA are asked for as they are, for JASSUB; false once
  // it fails, which plays them as the server delivers them otherwise.
  const [styled, setStyled] = useState(styledSupported);
  // Where the next start begins, in milliseconds: the resume position, then where a track change happened.
  const startAt = useRef(search.start ?? 0);
  // The version playing, which a start for other streams keeps: the server
  // picks streams only within a version it is told.
  const sourceAt = useRef(search.source);
  // The secondary subtitle shown, drawn under the subtitle, which a start
  // for other streams keeps once the user chose it; -1 for none.
  const [secondary, setSecondary] = useState(-1);
  const secondaryAt = useRef<number>(undefined);
  // Where subtitles' last line ends, as a share of the video's height.
  const lineAt = useRef<number>(undefined);
  const [paused, setPaused] = useState(true);
  // Until the video plays, and while it waits for data.
  const [loading, setLoading] = useState(true);
  const [time, setTime] = useState(0);
  // The address keeps where the video is, to ten seconds, so that the page
  // reloaded plays on from there rather than from where it was opened, and
  // its report of the time does not take the resume position back.
  const tens = Math.floor(time / 10);
  useEffect(() => {
    if (tens > 0) void router.navigate({ to: ".", search: (s) => ({ ...s, start: tens * 10_000 }), replace: true, resetScroll: false });
  }, [router, tens]);
  // A seek: for a beat nothing changes, so that one within what is buffered
  // does not flash, and after it the old frame is hidden and the activity
  // indicator shown together until the video is at the new time. The
  // subtitles hide from the seek on, so that they never run ahead of the
  // frame shown.
  const [seek, setSeek] = useState<"pending" | "shown">();
  const seekTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(seekTimer.current), []);
  const seekFrame = useRef<number>(undefined);
  const landTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(landTimer.current), []);
  const landed = () => {
    clearTimeout(seekTimer.current);
    clearTimeout(landTimer.current);
    setSeek(undefined);
  };
  // The seek ends with the first frame shown at the new time, where the
  // browser reports frames shown; else when the video has the time's data,
  // and a second after that where no frame is reported, as in a window
  // the browser does not draw frames of.
  const framed = (v: HTMLVideoElement) => "requestVideoFrameCallback" in v;
  const awaitFrame = (v: HTMLVideoElement) => {
    if (seekFrame.current !== undefined) v.cancelVideoFrameCallback(seekFrame.current);
    const check = (_: number, frame: VideoFrameCallbackMetadata) => {
      seekFrame.current = undefined;
      if (!v.seeking && Math.abs(frame.mediaTime - v.currentTime) < 1) landed();
      else seekFrame.current = v.requestVideoFrameCallback(check);
    };
    seekFrame.current = v.requestVideoFrameCallback(check);
  };
  // The video has the new time's data: the seek ends, at once where no
  // frame is reported, else a second on unless a frame ended it.
  const landing = (v: HTMLVideoElement) => {
    if (v.seeking || v.readyState < HTMLMediaElement.HAVE_CURRENT_DATA) return;
    clearTimeout(landTimer.current);
    if (!framed(v)) landed();
    else landTimer.current = setTimeout(landed, 1000);
  };
  const [duration, setDuration] = useState(0);
  const [muted, setMuted] = useState(false);
  const [volume, setVolume] = useState(() => prefs().volume);
  // Seconds the subtitles show later, or earlier.
  const [subtitleOffset, setSubtitleOffset] = useState(0);
  const [sink, setSink] = useState(() => prefs().audioOutput ?? "");
  const [outputs, setOutputs] = useState<MediaDeviceInfo[]>([]);
  // The brief notice of the volume, the speed or a seek; its key starts it again.
  const [notice, setNotice] = useState<{ icon: IconName; text: string; level?: number; key: number }>();
  const [speed, setSpeed] = useState(1);
  const speedRef = useRef(1);
  const serverRef = useRef(server);
  serverRef.current = server;
  const applySpeed = useCallback((r: number) => {
    speedRef.current = r;
    setSpeed(r);
    if (video.current) {
      video.current.defaultPlaybackRate = r;
      video.current.playbackRate = r;
    }
  }, []);
  const [full, setFull] = useState(false);
  const [controls, setControls] = useState(true);
  const touch = useTouch();
  // Locked, a touch screen's touches only show the lock.
  const [locked, setLocked] = useState(false);
  // Where a sideways swipe seeks to, which the time shows as it moves.
  const [swipeTo, setSwipeTo] = useState<number>();
  // Where the playback resumed, said with Play from Beginning for a while.
  const [resumed, setResumed] = useState<number>();
  const offered = useRef(false);
  // Where it resumed, said once the video has loaded and plays.
  const resuming = useRef<number>(undefined);
  useEffect(() => {
    if (loading || resuming.current === undefined) return;
    setResumed(resuming.current);
    resuming.current = undefined;
  }, [loading]);
  useEffect(() => {
    if (resumed === undefined) return;
    const timer = setTimeout(() => setResumed(undefined), 8000);
    return () => clearTimeout(timer);
  }, [resumed]);
  // The television's tab open, whose panel shows (tv-player.tsx).
  const [panel, setPanel] = useState<TvTab>();
  // Set as the card of the next episode is dismissed: the end then leaves.
  const upNextDismissed = useRef(false);
  const [menu, setMenu] = useState<RowMenu>();
  const pip = usePictureInPicture(video);
  const lyrics = useLyrics(server, itemId, item.data?.item?.kind === ItemKind.TRACK);
  const [showLyrics, setShowLyrics] = useState(true);
  // Administrators search the providers' subtitles of a movie or episode in the subtitles' panel.
  const admin = useAdminServers().some((s) => s.id === server.id);
  const searchable = admin && (item.data?.item?.kind === ItemKind.MOVIE || item.data?.item?.kind === ItemKind.EPISODE);
  const [searching, setSearching] = useState(false);
  const [searchingLyrics, setSearchingLyrics] = useState(false);
  useEffect(() => {
    if (panel !== "subtitles") setSearching(false);
  }, [panel]);

  // Leaves for where the player was opened from, preserving an explicit return
  // path (such as /music/videos for Concerts) even after reload, else the item's page.
  const back = useCallback(() => {
    if (router.history.canGoBack()) {
      router.history.back();
      return;
    }
    if (search.from) {
      void router.navigate({ to: search.from as never, replace: true });
      return;
    }
    void router.navigate({ to: "/s/$serverId/item/$itemId", params: { serverId: server.id, itemId }, replace: true });
  }, [router, search.from, server.id, itemId]);

  // The SyncPlay group playing the item, which the controls ask instead of the video.
  const group = useGroupPlayer(server, itemId, video, back);
  const groupRef = useRef(group);
  useEffect(() => {
    groupRef.current = group;
  });

  // The local queue's entries after and before the one playing; a
  // SyncPlay group's queue takes the local one's place.
  const after = group ? undefined : queueStep(queue, 1);
  const before = group ? undefined : queueStep(queue, -1);
  const queued = !group && !!queue;
  const hasNext = queued ? !!after : !!next.data || (!!group && group.group.currentIndex < group.group.queue.length - 1);

  const playNext = useCallback(() => {
    if (group) return group.next(next.data ? [next.data.id] : []);
    if (queued) {
      if (after) void playQueueAt(router, server.id, after, {}, true);
      return;
    }
    if (!next.data) return;
    void router.navigate({
      to: "/s/$serverId/play/$itemId",
      params: { serverId: server.id, itemId: next.data.id },
      replace: true,
    });
  }, [router, server.id, next.data, group, queued, after]);

  // Starts playback, again whenever the user picks other streams.
  // Depends on server.id and server.url rather than the whole server object so
  // background token refreshes or store updates never tear down and reload
  // active playback.
  useEffect(() => {
    const v = video.current;
    if (!v) return;
    const srv = serverRef.current;
    setLoading(true);
    let hls: Hls | undefined;
    let onMediaError: (() => void) | undefined;
    let cancelled = false;
    const state = () => ({ positionMs: v.currentTime * 1000, paused: v.paused });
    // Started a tick later, so that an effect undone at once, as React's
    // development mode does, starts no playback on the server.
    const timer = setTimeout(async () => {
      try {
        const p = await Playback.start(
          servers,
          srv,
          itemId,
          {
            mediaSourceId: search.source ?? sourceAt.current,
            audioStreamIndex: selection.audio,
            subtitleStreamIndex: selection.subtitle,
            secondarySubtitleStreamIndex: secondaryAt.current,
            startMs: startAt.current,
            capabilities: capabilities(undefined, qualityBitrate(selection.quality, srv.url), styled),
          },
          state,
        );
        if (cancelled) {
          void p.stop();
          return;
        }
        playback.current = p;
        sourceAt.current = p.info.mediaSourceId || undefined;
        setInfo(p);
        setSecondary(p.info.secondarySubtitleStreamIndex);
        setError(undefined);
        const start = p.startMs / 1000;
        // Where the item's playback resumed is said once, as it starts; a
        // group's position is the group's.
        if (!offered.current) {
          offered.current = true;
          if (start >= 1 && !groupRef.current) resuming.current = start;
        }
        if (p.hls && !nativeHls()) {
          const { default: HlsJs } = await import("hls.js");
          if (cancelled) return;
          hls = new HlsJs({ startPosition: start });
          // A network error that hls.js gives up on, as when the computer's
          // network changes under it, is retried for about twenty seconds,
          // twice as long apart each time, before it is shown.
          const delays = [1000, 2000, 4000, 8000, 8000];
          let retries = 0;
          // A media error, as when the browser's hardware decoder fails on a
          // frame, rebuilds the media pipeline where the video is and plays
          // on; three times within ten seconds of the video are shown.
          let recoveries = 0;
          let recoveredAt = -Infinity;
          const recover = () => {
            if (v.currentTime - recoveredAt > 10) recoveries = 0;
            if (recoveries >= 3) return false;
            recoveries++;
            recoveredAt = v.currentTime;
            hls?.recoverMediaError();
            v.play().catch(() => setPaused(true));
            return true;
          };
          onMediaError = () => {
            if (cancelled || !v.error || v.error.code === MediaError.MEDIA_ERR_ABORTED) return;
            if (!recover()) setError(v.error.message || `media error ${v.error.code}`);
          };
          v.addEventListener("error", onMediaError);
          hls.on(HlsJs.Events.ERROR, (_, data) => {
            if (!data.fatal) return;
            if (data.type === HlsJs.ErrorTypes.NETWORK_ERROR && retries < delays.length) {
              setTimeout(() => !cancelled && hls?.startLoad(), delays[retries++]);
              return;
            }
            if (data.type === HlsJs.ErrorTypes.MEDIA_ERROR && recover()) return;
            setError(`${data.type}: ${data.details}`);
          });
          hls.on(HlsJs.Events.FRAG_LOADED, () => {
            retries = 0;
          });
          hls.on(HlsJs.Events.SUBTITLE_TRACKS_UPDATED, () => {
            if (!hls) return;
            hls.subtitleDisplay = p.info.subtitleStreamIndex >= 0;
            hls.subtitleTrack = p.info.subtitleStreamIndex >= 0 ? 0 : -1;
          });
          hls.loadSource(p.url);
          hls.attachMedia(v);
          if (!groupRef.current) {
            v.defaultPlaybackRate = speedRef.current;
            v.playbackRate = speedRef.current;
          }
        } else {
          v.src = p.url;
          v.addEventListener(
            "loadedmetadata",
            () => {
              if (start > 0) v.currentTime = start;
              if (!groupRef.current) {
                v.defaultPlaybackRate = speedRef.current;
                v.playbackRate = speedRef.current;
              }
            },
            { once: true },
          );
        }
        // A group's member waits for the group to play.
        if (groupRef.current) groupRef.current.restarted();
        else v.play().catch(() => setPaused(true));
      } catch (err) {
        if (!cancelled) setError(isUnreachable(err) ? t("auth.unreachable") : errorMessage(err));
      }
    });
    return () => {
      cancelled = true;
      clearTimeout(timer);
      startAt.current = v.currentTime > 0 ? Math.round(v.currentTime * 1000) : startAt.current;
      // Stopped before the video is torn down, which takes its position.
      const p = playback.current;
      playback.current = undefined;
      if (p) void p.stop().then(() => qc.invalidateQueries({ queryKey: ["mavio", srv.id] }));
      if (onMediaError) v.removeEventListener("error", onMediaError);
      hls?.destroy();
      v.pause();
      v.removeAttribute("src");
      v.load();
    };
  }, [servers, server.id, server.url, itemId, search.source, selection, styled, qc]);

  // The page going away ends the playback with a request that outlives it.
  useEffect(() => {
    const onHide = () => playback.current?.stopOnUnload();
    addEventListener("pagehide", onHide);
    return () => removeEventListener("pagehide", onHide);
  }, []);

  useEffect(() => {
    const onChange = () => setFull(!!document.fullscreenElement);
    document.addEventListener("fullscreenchange", onChange);
    return () => document.removeEventListener("fullscreenchange", onChange);
  }, []);

  const tell = useCallback((icon: IconName, text: string, level?: number) => setNotice({ icon, text, level, key: performance.now() }), []);
  const tellVolume = useCallback(() => {
    const v = video.current;
    if (!v) return;
    const level = v.muted ? 0 : v.volume;
    tell(level === 0 ? "mute" : "volume", `${Math.round(level * 100)}%`, level);
  }, [tell]);
  const changeVolume = useCallback(
    (by: number) => {
      const v = video.current;
      if (!v) return;
      v.volume = Math.min(Math.max((v.muted ? 0 : v.volume) + by, 0), 1);
      v.muted = false;
      tellVolume();
    },
    [tellVolume],
  );

  // The volume of the last video, and the sound's device as chosen.
  useEffect(() => {
    const v = video.current;
    if (!v) return;
    v.volume = prefs().volume;
    const id = prefs().audioOutput;
    if (sinkable && id) v.setSinkId(id).catch(() => (setPrefs({ audioOutput: undefined }), setSink("")));
  }, []);

  // The devices the sound can play to, as the audio's panel opens; the
  // browser names them only once the page may use a microphone.
  useEffect(() => {
    if (!sinkable || (panel !== "audio" && menu !== "audio")) return;
    void navigator.mediaDevices
      ?.enumerateDevices()
      .then((ds) => setOutputs(ds.filter((d) => d.kind === "audiooutput" && d.deviceId !== "default" && d.label)))
      .catch(() => setOutputs([]));
  }, [panel, menu]);
  const pickOutput = (id: string) => {
    void video.current
      ?.setSinkId(id)
      .then(() => {
        setSink(id);
        setPrefs({ audioOutput: id || undefined });
      })
      .catch(() => undefined);
  };

  // The subtitles' cues shifted by the offset from the times they came
  // with, which cues arriving later take as they come.
  const cueTimes = useRef(new WeakMap<TextTrackCue, [number, number]>());
  const shifted = useRef(false);
  useEffect(() => {
    const v = video.current;
    if (!v) return;
    const apply = () => {
      if (subtitleOffset === 0 && !shifted.current) return;
      for (const track of v.textTracks) {
        // The joined cues take their times from the shifted ones.
        if (track.label === joinedLabel) continue;
        for (const cue of track.cues ?? []) {
          let times = cueTimes.current.get(cue);
          if (!times) {
            times = [cue.startTime, cue.endTime];
            cueTimes.current.set(cue, times);
          }
          if (cue.startTime !== times[0] + subtitleOffset) {
            cue.startTime = Math.max(times[0] + subtitleOffset, 0);
            cue.endTime = Math.max(times[1] + subtitleOffset, 0);
          }
        }
      }
      shifted.current = subtitleOffset !== 0;
    };
    apply();
    v.addEventListener("timeupdate", apply);
    return () => v.removeEventListener("timeupdate", apply);
  }, [subtitleOffset]);

  // The styled track chosen, drawn by JASSUB over the video, wherever the
  // video is, from the track's start until another plays.
  const styledTrack = info?.info.subtitles.find(
    (s) => s.streamIndex === info.info.subtitleStreamIndex && s.method === SubtitleMethod.EXTERNAL && s.url && isStyled(s.format),
  );
  const styledUrl = styledTrack ? urlOf(server, styledTrack.url) : undefined;
  // The track chosen, which may hold two languages itself.
  const subtitleTrack = info?.info.subtitles.find((s) => s.streamIndex === info.info.subtitleStreamIndex);
  const styledSubs = useRef<StyledSubtitles>(undefined);
  const offsetNow = useRef(subtitleOffset);
  offsetNow.current = subtitleOffset;
  const lookNow = useRef(look);
  lookNow.current = look;
  useEffect(() => {
    const v = video.current;
    if (!v || !info || !styledUrl) return;
    const abort = new AbortController();
    const attachments = info.info.attachments.map((a) => ({ attachment: a, url: urlOf(server, a.url) }));
    import("./styled-subtitles.ts")
      .then((m) => m.styledSubtitles(v, styledUrl, attachments, offsetNow.current, lookNow.current, abort.signal))
      .then(
        (s) => {
          if (abort.signal.aborted) s.destroy();
          else styledSubs.current = s;
        },
        (err: unknown) => {
          if (abort.signal.aborted) return;
          // Played again without them, as the server delivers ASS to other browsers.
          console.warn("styled subtitles", err);
          setStyled(false);
        },
      );
    return () => {
      abort.abort();
      styledSubs.current?.destroy();
      styledSubs.current = undefined;
    };
  }, [server, info, styledUrl]);
  useEffect(() => styledSubs.current?.setOffset(subtitleOffset), [subtitleOffset]);
  useEffect(() => styledSubs.current?.setLook(look), [look]);
  // The canvas goes with the video into Picture in Picture's window and back.
  useEffect(() => {
    const c = styledSubs.current?.canvas;
    if (c && video.current && video.current.nextElementSibling !== c) video.current.after(c);
  }, [pip.host]);

  const offsetSubtitles = (s: number) => {
    const o = Math.round(s * 10) / 10;
    setSubtitleOffset(o);
    tell("subtitles", `${t("player.subtitleOffset")} ${offsetText(o)}`);
  };

  // The controls hide after 3 seconds without input while playing, 5 on a
  // touch screen, and stay while the video loads, a seek's included;
  // locked, the lock hides as well while paused.
  const hideTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const waiting = useRef(false);
  const lockedRef = useRef(false);
  lockedRef.current = locked;
  const poke = useCallback(() => {
    setControls(true);
    clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(
      () => {
        if (!waiting.current && (lockedRef.current || !video.current?.paused)) setControls(false);
      },
      coarsePointer() ? 5000 : 3000,
    );
  }, []);
  const hide = useCallback(() => {
    clearTimeout(hideTimer.current);
    setControls(false);
  }, []);
  useEffect(() => () => clearTimeout(hideTimer.current), []);
  // An open panel or menu keeps the controls up.
  const shown = controls || panel !== undefined || menu !== undefined;
  const tv = usePrefs().tv;
  const busy = ((loading && seek !== "pending") || seek === "shown") && !error;
  const controlsRef = useRef(controls);
  controlsRef.current = controls;
  useEffect(() => {
    waiting.current = busy;
    if (tv) return;
    if (busy) {
      clearTimeout(hideTimer.current);
      if (!lockedRef.current) setControls(true);
    } else if (controlsRef.current) poke();
  }, [busy, tv, poke]);

  // On the television (docs/tv.md §7), focus leaves the controls as they
  // hide, so that the arrows seek again.
  // The controls along the bottom, their padding the gradient above them.
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (tv && !shown && shell.current?.contains(document.activeElement)) (document.activeElement as HTMLElement).blur();
  }, [tv, shown]);

  // A touch screen's buttons open the panel on their tab, or close it when
  // it shows one of theirs; it opens at its chosen entry.
  const togglePanel = (tab: TvTab) => {
    const mine = (p?: TvTab) => (p && settingsTabs.includes(p) ? "settings" : p);
    setPanel(mine(panel) === mine(tab) ? undefined : tab);
    poke();
  };
  useEffect(() => {
    if (panel === undefined) return;
    const frame = requestAnimationFrame(() =>
      panelRef.current?.querySelector("[aria-checked=true], [aria-pressed=true]")?.scrollIntoView({ block: "center" }),
    );
    return () => cancelAnimationFrame(frame);
  }, [panel]);

  // Focus enters the panel as it opens, on its current choice, and returns
  // to the button that opened it as it closes.
  const opener = useRef<HTMLElement>(null);
  const panelRef = useRef<HTMLElement>(null);
  const open = panel !== undefined;
  useEffect(() => {
    if (open) {
      const p = panelRef.current;
      if (p && !p.contains(document.activeElement)) (p.querySelector<HTMLElement>("[aria-checked=true]") ?? p.querySelector<HTMLElement>("button"))?.focus();
    } else if (opener.current?.isConnected && (document.activeElement === document.body || !document.activeElement)) {
      opener.current.focus();
      opener.current = null;
    }
  }, [open]);

  // The subtitle file chosen shows and the others do not, whatever the
  // browser picks: it honors a track's default only as it is added, and
  // may show another in the system's language; switching keeps the
  // tracks, loading the new playback's files into them.
  const chosenSubtitle = info?.info.subtitleStreamIndex ?? -1;
  const playbackId = info?.info.playbackId;
  useEffect(() => {
    const v = video.current;
    if (!v) return;
    const enforce = () => {
      for (const el of v.querySelectorAll<HTMLTrackElement>("track[data-stream]")) {
        const mode = Number(el.dataset.stream) === chosenSubtitle ? "showing" : "disabled";
        if (el.track.mode !== mode && !(mode === "showing" && el.track.mode === "hidden")) el.track.mode = mode;
      }
    };
    enforce();
    v.textTracks.addEventListener("change", enforce);
    v.textTracks.addEventListener("addtrack", enforce);
    return () => {
      v.textTracks.removeEventListener("change", enforce);
      v.textTracks.removeEventListener("addtrack", enforce);
    };
  }, [chosenSubtitle, playbackId]);

  // The secondary subtitle, under the subtitle's cues.
  const secondaryTrack = info?.info.subtitles.find((s) => s.streamIndex === secondary && s.textUrl);
  const secondaryUrl = secondaryTrack ? urlOf(server, secondaryTrack.textUrl) : undefined;
  useEffect(() => {
    const v = video.current;
    return v && secondaryUrl ? showSecondary(v, secondaryUrl, (cue) => lineAt.current !== undefined && placeCue(cue, lineAt.current, lookNow.current)) : undefined;
  }, [secondaryUrl, playbackId]);

  // Subtitles stand the user's distance above the picture's bottom, and
  // rise above the controls while they show: their last line ends where
  // the controls start, as a share of the video's height.
  useEffect(() => {
    const v = video.current;
    if (!v) return;
    const tracks = v.textTracks;
    const lift = () => {
      const b = bar.current;
      const box = v.getBoundingClientRect();
      const top = b ? b.getBoundingClientRect().top + parseFloat(getComputedStyle(b).paddingTop) - 8 : box.bottom;
      const bottom = 100 - margin * 100;
      const line = shown ? Math.min(Math.max(((top - box.top) / box.height) * 100, 0), bottom) : bottom;
      lineAt.current = line;
      for (const track of tracks) {
        let moved = false;
        for (const cue of track.activeCues ?? []) {
          if (cue instanceof VTTCue && placeCue(cue, line, lookNow.current)) moved = true;
        }
        // A cue already showing moves only once its track is drawn again.
        if (moved && track.mode === "showing") {
          track.mode = "hidden";
          track.mode = "showing";
        }
      }
    };
    const watch = (e: TrackEvent) => e.track?.addEventListener("cuechange", lift);
    lift();
    for (const track of tracks) track.addEventListener("cuechange", lift);
    tracks.addEventListener("addtrack", watch);
    return () => {
      for (const track of tracks) track.removeEventListener("cuechange", lift);
      tracks.removeEventListener("addtrack", watch);
    };
  }, [shown, margin, look.size, look.originalSize]);

  const play = useCallback(() => (group ? group.unpause() : void video.current?.play()), [group]);
  const pause = useCallback(() => (group ? group.pause() : video.current?.pause()), [group]);
  const toggle = useCallback(() => (video.current?.paused ? play() : pause()), [play, pause]);
  const seekTo = useCallback(
    (s: number) => {
      const v = video.current;
      if (!v) return;
      const to = Math.max(0, Math.min(v.duration || Infinity, s));
      if (group) group.seek(to * 1000);
      else v.currentTime = to;
    },
    [group],
  );
  const seekBy = useCallback(
    (s: number) => {
      const v = video.current;
      if (!v) return;
      const to = Math.max(0, Math.min(v.duration || Infinity, v.currentTime + s));
      seekTo(to);
      tell(s < 0 ? "seekBack" : "seekForward", `${clock(to)} / ${clock(v.duration)}`, v.duration ? to / v.duration : undefined);
    },
    [seekTo, tell],
  );
  const fullScreen = useCallback(() => {
    if (document.fullscreenElement) void document.exitFullscreen();
    else void shell.current?.requestFullscreen();
  }, []);

  // Dragging the seek bar pauses, and releasing it plays on.
  const resumeAfterScrub = useRef(false);
  const scrubStart = () => {
    const v = video.current;
    resumeAfterScrub.current = !group && !!v && !v.paused;
    if (resumeAfterScrub.current) v?.pause();
  };
  const scrubEnd = (s: number) => {
    seekTo(s);
    if (resumeAfterScrub.current) play();
    resumeAfterScrub.current = false;
  };

  // The wheel and trackpad: sideways seeks, and over the seek bar up and
  // down too, which of them taken at a gesture's start; elsewhere up and
  // down is left to what scrolls, the menus and the panel. A seek pauses
  // until the gesture ends, then goes to where it points and plays on.
  const scroll = useRef<{ axis?: "seek" | "none"; last: number; target?: number; resume: boolean; timer?: ReturnType<typeof setTimeout> }>({ last: 0, resume: false });
  const wheelDeps = useRef({ seekTo, play, tell, group });
  wheelDeps.current = { seekTo, play, tell, group };
  useEffect(() => {
    const el = shell.current;
    if (!el || tv) return;
    const onWheel = (e: WheelEvent) => {
      const v = video.current;
      if (!v || (e.target instanceof Element && e.target.closest("aside, [role=menu]"))) return;
      const d = wheelDeps.current;
      const w = scroll.current;
      // Pixels, from lines or pages where the wheel gives those.
      const unit = e.deltaMode === 1 ? 40 : e.deltaMode === 2 ? 800 : 1;
      const right = e.deltaX * unit;
      const up = -e.deltaY * unit;
      if (right === 0 && up === 0) return;
      const overBar = e.target instanceof Element && !!e.target.closest("[data-seekbar]");
      const now = performance.now();
      // A gesture is the scrolls less than a fifth of a second apart.
      if (!w.axis || now - w.last > 200) w.axis = overBar || Math.abs(right) > Math.abs(up) ? "seek" : "none";
      w.last = now;
      if (w.axis === "none") return;
      e.preventDefault();
      const delta = overBar && Math.abs(up) > Math.abs(right) ? up : right;
      if (w.target === undefined) {
        w.resume = !d.group && !v.paused;
        if (w.resume) v.pause();
      }
      const total = v.duration || Infinity;
      const target = Math.min(Math.max((w.target ?? v.currentTime) + delta * 0.1, 0), total);
      w.target = target;
      d.tell(delta >= 0 ? "seekForward" : "seekBack", `${clock(target)} / ${clock(v.duration)}`, Number.isFinite(total) ? target / total : undefined);
      clearTimeout(w.timer);
      w.timer = setTimeout(() => {
        const to = w.target;
        w.target = undefined;
        w.axis = undefined;
        if (to !== undefined) wheelDeps.current.seekTo(to);
        if (w.resume) wheelDeps.current.play();
        w.resume = false;
      }, 300);
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => {
      el.removeEventListener("wheel", onWheel);
      clearTimeout(scroll.current.timer);
    };
  }, [tv]);

  // A click plays or pauses once it is not a double click, which goes to
  // full screen alone.
  const clickTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(clickTimer.current), []);

  // The queue's previous entry, else the start of the item.
  const playPrevious = () => {
    if (before) void playQueueAt(router, server.id, before, {}, true);
    else seekTo(0);
  };

  // The assistant's controls, which read the latest of what they call.
  const live = useRef({ play, pause, back, seekTo, fullScreen, playNext, playPrevious, hasNext: false, info, selection, group });
  live.current = { play, pause, back, seekTo, fullScreen, playNext, playPrevious, hasNext: queued ? !!after : !!next.data || !!group, info, selection, group };
  useEffect(
    () =>
      registerPlayer({
        state: () => {
          const v = video.current;
          const l = live.current;
          return {
            serverId: server.id,
            itemId,
            position: v?.currentTime ?? 0,
            duration: v?.duration || 0,
            paused: v?.paused ?? true,
            speed: v?.playbackRate ?? 1,
            volume: Math.round((v?.volume ?? 1) * 100),
            muted: v?.muted ?? false,
            audioStreamIndex: l.info?.info.audioStreamIndex ?? -1,
            subtitleStreamIndex: l.info?.info.subtitleStreamIndex ?? -1,
          };
        },
        pause: () => live.current.pause(),
        resume: () => live.current.play(),
        stop: () => live.current.back(),
        seek: (s) => live.current.seekTo(s),
        speed: (r) => !live.current.group && applySpeed(r),
        volume: (level) => {
          if (!video.current) return;
          video.current.volume = Math.min(Math.max(level, 0), 100) / 100;
          video.current.muted = false;
        },
        mute: (m) => video.current && (video.current.muted = m),
        fullScreen: () => live.current.fullScreen(),
        next: () => {
          if (!live.current.hasNext) return false;
          live.current.playNext();
          return true;
        },
        previous: () => live.current.playPrevious(),
        streams: (audio, subtitle) =>
          setSelection((s) => ({ ...s, ...(audio !== undefined ? { audio } : {}), ...(subtitle !== undefined ? { subtitle } : {}) })),
      }),
    [server.id, itemId],
  );

  // What other devices of the user ask of the playback.
  useServerEvents((s, e) => {
    const v = video.current;
    if (s.id !== server.id || e.kind.case !== "command" || !v) return;
    const c = e.kind.value.command?.kind;
    if (c?.case === "playState") {
      const commands: Partial<Record<PlayStateCommand, () => void>> = {
        [PlayStateCommand.PAUSE]: pause,
        [PlayStateCommand.UNPAUSE]: play,
        [PlayStateCommand.STOP]: back,
        [PlayStateCommand.NEXT]: playNext,
        [PlayStateCommand.PREVIOUS]: playPrevious,
      };
      commands[c.value.command]?.();
    } else if (c?.case === "seek" && c.value.position) {
      seekTo(durationMs(c.value.position) / 1000);
    } else if (c?.case === "volume") {
      if (c.value.level !== undefined) v.volume = c.value.level / 100;
      if (c.value.muted !== undefined) v.muted = c.value.muted;
    } else return;
    poke();
  });

  // Keyboard shortcuts: space and k, arrows and j/l, f, m; Escape closes
  // the panel, then leaves outside full screen. The television's controls take its keys.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target;
      if (target instanceof HTMLInputElement && target.type !== "range") return;
      // A dialog over the player, as the lyrics' search, takes its own keys.
      if (target instanceof Element && target.closest("[role=dialog]")) return;
      const v = video.current;
      if (!v || e.metaKey || e.ctrlKey || e.altKey) return;
      // The television's keys are its controls' (tv-player.tsx).
      if (tv) return;
      if (e.key === "Escape") {
        e.preventDefault();
        if (panel !== undefined) {
          setPanel(undefined);
          poke();
        } else if (!document.fullscreenElement) back();
        return;
      }
      const focused = shell.current?.contains(document.activeElement) ?? false;
      // A slider's own arrows.
      if (e.defaultPrevented || (target instanceof HTMLInputElement && e.key.startsWith("Arrow"))) return;
      if (panel !== undefined || menu !== undefined) return;
      // A focused button presses with space and Return.
      if (focused && target instanceof HTMLButtonElement && (e.key === " " || e.key === "Enter")) {
        poke();
        return;
      }
      const keys: Record<string, () => void> = {
        " ": toggle,
        k: toggle,
        ArrowLeft: () => seekBy(-10),
        j: () => seekBy(-10),
        ArrowRight: () => seekBy(10),
        l: () => seekBy(10),
        ArrowUp: () => changeVolume(0.05),
        ArrowDown: () => changeVolume(-0.05),
        f: fullScreen,
        m: () => ((v.muted = !v.muted), tellVolume()),
      };
      const f = keys[e.key];
      if (!f) return;
      e.preventDefault();
      f();
      poke();
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [toggle, seekBy, fullScreen, back, poke, panel, menu, tv, changeVolume, tellVolume]);

  const current = item.data?.item;
  const source = item.data?.mediaSources.find((m) => m.id === info?.info.mediaSourceId);
  const audioTracks = source?.streams.filter((s) => s.kind === StreamKind.AUDIO) ?? [];
  const subtitleTracks = info?.info.subtitles ?? [];
  const external = subtitleTracks.filter((s) => s.method === SubtitleMethod.EXTERNAL && s.url && !isStyled(s.format));
  const total = duration || (current?.runtime ? Number(current.runtime.seconds) : 0);
  const episode =
    current?.kind === ItemKind.EPISODE && current.indexNumber > 0
      ? t("item.episodeNumber", { season: current.parentIndexNumber, episode: current.indexNumber })
      : undefined;
  const subtitlesOn = (info?.info.subtitleStreamIndex ?? -1) >= 0;
  const chapters: ChapterMark[] = (source?.chapters ?? []).map((c) => ({ start: c.start ? durationMs(c.start) / 1000 : 0, title: c.title }));
  const pick = (s: Partial<Selection>) => setSelection({ ...selection, ...s });
  // The secondary subtitle's choices: the other text subtitles, chosen
  // without a restart.
  const secondaryTracks = subtitleTracks.filter((s) => s.textUrl && s.streamIndex !== info?.info.subtitleStreamIndex);
  const secondaryBilingual = (subtitleTrack?.languages.length ?? 0) > 1;
  const pickSecondary = (index: number) => {
    secondaryAt.current = index;
    setSecondary(index);
    void info?.selectSecondarySubtitle(index).catch((err: unknown) => setError(errorMessage(err)));
  };
  // The desktop's search opens the side panel on the subtitles.
  const searchSubtitles = () => {
    setSearching(true);
    setPanel("subtitles");
  };
  // A subtitle downloaded from the search plays once the item's streams
  // have it: playback starts again with it where the video is, which
  // reloads HLS's subtitle tracks.
  const playDownloaded = async (path: string) => {
    const r = await item.refetch();
    const playing = r.data?.mediaSources.find((m) => m.id === info?.info.mediaSourceId);
    const stream = playing?.streams.find((x) => x.kind === StreamKind.SUBTITLE && x.externalPath === path);
    setSearching(false);
    if (stream) setSelection((s) => ({ ...s, subtitle: stream.index }));
  };
  // A menu of the desktop's row, above its button, opening in the player
  // so that it shows in full screen.
  const rowMenu = (which: RowMenu, label: string, icon: ReactNode, items: ReactNode) => (
    <Menu
      side="top"
      align="center"
      width="w-72"
      label={label}
      container={shell}
      glass
      gutter
      onOpenChange={(o) => {
        setMenu((m) => (o ? which : m === which ? undefined : m));
        if (!o) poke();
      }}
      trigger={
        <Tip label={label}>
          <button type="button" aria-label={label} className={`${playerButton} ${menu === which ? "bg-[var(--player-selected-surface)]" : ""}`}>
            {icon}
          </button>
        </Tip>
      }
    >
      {items}
    </Menu>
  );

  const isHdr = Boolean(info && info.info.method !== PlayMethod.TRANSCODE && rangeOf(source));

  // Dark in either theme, as the Mac app's player, its menus with it.
  return (
    <div
      ref={shell}
      data-theme="dark"
      data-player=""
      data-player-hdr={isHdr ? "true" : undefined}
      data-tv-player={tv || undefined}
      className={`fixed inset-0 bg-black text-[var(--player-ink-primary)] select-none ${shown ? "" : "cursor-none"}`}
      // A touch screen's taps show and hide the controls, which a touch
      // while they show keeps up; its browser's mouse events are taps'.
      onMouseMove={touch ? undefined : poke}
      onPointerDown={touch ? () => controlsRef.current && poke() : poke}
    >
      <style>{cueCss(look)}</style>
      <video
        ref={video}
        className={`h-full w-full ${seek === "shown" ? "opacity-0" : ""}`}
        data-hide-cues={seek !== undefined || undefined}
        playsInline
        crossOrigin="anonymous"
        onClick={(e) => {
          clearTimeout(clickTimer.current);
          if (panel !== undefined) setPanel(undefined);
          else if (e.detail <= 1) clickTimer.current = setTimeout(toggle, doubleClickMs);
        }}
        onDoubleClick={() => {
          clearTimeout(clickTimer.current);
          fullScreen();
        }}
        // On the television playing hides the controls.
        onPlay={() => (setPaused(false), tv ? hide() : poke())}
        onPause={() => {
          setPaused(true);
          setControls(true);
          void playback.current?.report();
        }}
        onSeeking={(e) => {
          // The seek bar shows where the video goes at once.
          setTime(e.currentTarget.currentTime);
          // A seek while the old frame is hidden keeps it hidden.
          if (seek !== "shown") {
            clearTimeout(seekTimer.current);
            setSeek("pending");
            seekTimer.current = setTimeout(() => setSeek("shown"), 200);
          }
          clearTimeout(landTimer.current);
          if (framed(e.currentTarget)) awaitFrame(e.currentTarget);
        }}
        onSeeked={(e) => {
          landing(e.currentTarget);
          void playback.current?.report();
        }}
        onEmptied={landed}
        onWaiting={() => setLoading(true)}
        onPlaying={(e) => {
          setLoading(false);
          landing(e.currentTarget);
        }}
        // Paused with enough to play, as a group's member waiting for the group.
        onCanPlay={(e) => {
          if (e.currentTarget.paused) setLoading(false);
          landing(e.currentTarget);
        }}
        onTimeUpdate={(e) => setTime(e.currentTarget.currentTime)}
        onDurationChange={(e) => Number.isFinite(e.currentTarget.duration) && setDuration(e.currentTarget.duration)}
        onVolumeChange={(e) => {
          const v = e.currentTarget;
          setMuted(v.muted);
          setVolume(v.volume);
          if (v.volume !== prefs().volume) setPrefs({ volume: v.volume });
        }}
        onRateChange={(e) => {
          if (group) return;
          const r = e.currentTarget.playbackRate;
          speedRef.current = r;
          setSpeed(r);
        }}
        onEnded={() => (group ? group.ended() : queued ? (after ? playNext() : back()) : prefs().autoplayNext && next.data && !upNextDismissed.current ? playNext() : back())}
      >
        {external.map((s) => (
          <track
            key={s.streamIndex}
            kind="subtitles"
            src={urlOf(server, s.url)}
            label={s.title || s.language || `#${s.streamIndex}`}
            srcLang={s.language || undefined}
            default={s.streamIndex === info?.info.subtitleStreamIndex}
            data-stream={s.streamIndex}
          />
        ))}
      </video>

      {pip.host && (
        <>
          <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-3 text-[var(--player-ink-muted)]">
            <Icon name="pictureInPicture" size={48} />
            <span className="type-callout">{t("player.pictureInPicture")}</span>
          </div>
          <PictureInPictureControls
            host={pip.host}
            paused={paused}
            loading={((loading && seek !== "pending") || seek === "shown") && !error}
            time={time}
            total={total}
            onToggle={toggle}
            onClose={() => {
              // Closed once the pause is told: the video's events still
              // queued as it moves back are lost, and hls.js would play
              // it again.
              const v = video.current;
              if (!v || v.paused) return pip.close();
              v.addEventListener("pause", () => setTimeout(pip.close), { once: true });
              pause();
            }}
            onRestore={pip.close}
            onScrubStart={scrubStart}
            onScrubEnd={scrubEnd}
          />
        </>
      )}

      {touch && !tv && !pip.host && !(lyrics.data && showLyrics) && (
        <TouchSurface
          video={video}
          locked={locked}
          busy={panel !== undefined || menu !== undefined}
          canSpeed={!group}
          onTap={() => {
            if (panel !== undefined) setPanel(undefined);
            else if (controlsRef.current) hide();
            else poke();
          }}
          seekTo={seekTo}
          seekBy={seekBy}
          onSeekPreview={setSwipeTo}
        />
      )}

      {lyrics.data && showLyrics && (
        <LyricsView lyrics={lyrics.data} time={time} onSeek={seekTo} onBackground={() => (panel !== undefined ? setPanel(undefined) : toggle())} />
      )}

      {notice && !tv && (
        <div
          key={notice.key}
          role="status"
          className="pointer-events-none absolute top-20 left-5 flex animate-[notice_1.5s_ease-out_forwards] items-center gap-3 rounded-[10px] border border-[var(--player-glass-border)] bg-[var(--player-glass)] py-2 pr-4 pl-3.5"
        >
          <Icon name={notice.icon} fill size={18} />
          <span className="type-headline font-semibold tabular-nums">{notice.text}</span>
          {notice.level !== undefined && (
            <span className="h-1.5 w-[100px] overflow-hidden rounded-full bg-[var(--player-track-bg)]">
              <span className="block h-full bg-[var(--player-track-played)]" style={{ width: `${Math.min(Math.max(notice.level, 0), 1) * 100}%` }} />
            </span>
          )}
        </div>
      )}

      {((loading && seek !== "pending") || seek === "shown") && !error && !pip.host && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <Spinner size={48} className="text-[var(--player-ink-secondary)]!" />
        </div>
      )}

      {error && (
        <div className="absolute inset-0 flex items-center justify-center bg-black/70">
          <div className="max-w-md p-6 text-center">
            <Icon name="error" size={48} className="mx-auto mb-3 text-[var(--player-ink-secondary)]" />
            <p className="mb-4 type-body">{error}</p>
            <button type="button" onClick={back} className="rounded-[10px] bg-[var(--player-selected-surface)] px-4 py-2 type-headline hover:bg-[var(--player-tile-surface)]">
              {t("player.back")}
            </button>
          </div>
        </div>
      )}

      {tv ? (
        <TvControls
          server={server}
          item={current}
          source={source}
          trickplay={item.data?.trickplay ?? []}
          segments={item.data?.segments ?? []}
          video={video}
          bar={bar}
          time={time}
          total={total}
          speed={speed}
          shown={controls}
          ready={!loading && seek === undefined}
          panel={panel}
          setPanel={(tab) => {
            setPanel(tab);
            poke();
          }}
          notice={notice}
          poke={poke}
          hide={hide}
          play={play}
          pause={pause}
          seekTo={seekTo}
          back={back}
          tell={tell}
          groupChip={group && <GroupChip server={server} group={group.group} tv />}
          next={!group && !queued ? (next.data ?? undefined) : undefined}
          playNext={hasNext ? { label: queued ? t("player.next") : t("player.nextEpisode"), go: playNext } : undefined}
          playPrevious={before ? playPrevious : undefined}
          upNextDismissed={upNextDismissed}
          audio={audioTracks.map((s): TvChoice => ({ key: s.index, label: trackLabel(s), checked: s.index === info?.info.audioStreamIndex, onPick: () => pick({ audio: s.index }) }))}
          subtitles={subtitleTracks.map((s): TvChoice => {
            const stream = source?.streams.find((x) => x.index === s.streamIndex);
            return {
              key: s.streamIndex,
              label: subtitleLabel(s, stream),
              checked: s.streamIndex === info?.info.subtitleStreamIndex,
              onPick: () => pick({ subtitle: s.streamIndex }),
            };
          })}
          subtitlesOn={subtitlesOn}
          subtitlesOff={() => pick({ subtitle: -1 })}
          secondary={
            secondaryTracks.length > 0
              ? [
                  { key: -1, label: [t("player.secondaryNone"), ""], checked: secondary < 0, onPick: () => pickSecondary(-1) },
                  ...secondaryTracks.map((s): TvChoice => ({
                    key: s.streamIndex,
                    label: subtitleLabel(s, source?.streams.find((x) => x.index === s.streamIndex)),
                    checked: s.streamIndex === secondary,
                    onPick: () => pickSecondary(s.streamIndex),
                  })),
                ]
              : []
          }
          secondaryBilingual={secondaryBilingual}
          onSearchSubtitles={searchable ? () => setSearching(true) : undefined}
          searching={searching}
          subtitleSearch={
            <SubtitleSearchPanel server={server} itemId={itemId} container={shell} onBack={() => setSearching(false)} onDownloaded={(path) => void playDownloaded(path)} />
          }
          offset={{
            text: offsetText(subtitleOffset),
            zero: subtitleOffset === 0,
            earlier: () => offsetSubtitles(subtitleOffset - 0.1),
            later: () => offsetSubtitles(subtitleOffset + 0.1),
            reset: () => offsetSubtitles(0),
          }}
          quality={qualities.map((q): TvChoice => ({ key: q.value, label: [q.label(), ""], checked: q.value === selection.quality, onPick: () => pick({ quality: q.value }) }))}
          speeds={group ? undefined : speeds}
          setSpeed={(r) => applySpeed(r)}
          volume={{
            level: muted ? 0 : volume,
            muted: muted || volume === 0,
            toggle: () => {
              const v = video.current;
              if (!v) return;
              if (v.muted || v.volume === 0) {
                v.muted = false;
                if (v.volume === 0) v.volume = 0.5;
              } else v.muted = true;
              tellVolume();
            },
            change: changeVolume,
          }}
          outputs={sinkable ? outputs.map((d): TvChoice => ({ key: d.deviceId, label: [d.label, ""], checked: sink === d.deviceId, onPick: () => pickOutput(d.deviceId) })) : []}
          systemOutput={{ checked: sink === "", onPick: () => pickOutput("") }}
          link={info?.url}
          pip={pip.supported ? { active: pip.active, toggle: () => (pip.active ? pip.close() : void pip.open()) } : undefined}
          fullScreen={{ active: full, toggle: fullScreen }}
          lyrics={lyrics.data ? { shown: showLyrics, toggle: () => setShowLyrics(!showLyrics) } : undefined}
          onSearchLyrics={admin && current?.kind === ItemKind.TRACK ? () => setSearchingLyrics(true) : undefined}
          facts={
            admin && info
              ? [
                  [t("player.method"), methodText(info.info.method)],
                  ...(source ? [[t("player.source"), [source.name, source.container.toUpperCase()].filter(Boolean).join(" · ")] as [string, string]] : []),
                ]
              : undefined
          }
        />
      ) : (
      <div className={`pointer-events-none absolute inset-0 transition-opacity duration-300 ${shown && !locked ? "opacity-100" : `opacity-0 ${touch || locked ? "[&_*]:pointer-events-none!" : ""}`}`}>
        <div
          className="pointer-events-auto absolute inset-x-0 top-0 flex items-center gap-3 px-5 pt-4 pb-12"
          style={{ background: "linear-gradient(to bottom, var(--player-scrim-bottom), transparent)" }}
        >
          <PlayerButton label={t("player.back")} onClick={back}>
            <Icon name="back" />
          </PlayerButton>
          <div className="min-w-0 [text-shadow:var(--player-text-shadow)]" data-page-title={[current?.seriesName, current && headerTitle(current)].filter(Boolean).join(" · ") || undefined}>
            {current?.seriesName && (
              <div className="truncate type-footnote text-[var(--player-ink-secondary)]">
                {[current.seriesName, episode].filter(Boolean).join(" · ")}
              </div>
            )}
            <div className="truncate type-title3 font-semibold">{current ? headerTitle(current) : ""}</div>
          </div>
          {group && <GroupChip server={server} group={group.group} />}
        </div>

        <div
          ref={bar}
          className="pointer-events-auto absolute inset-x-0 bottom-0 px-5 pt-16 pb-4"
          style={{ background: "linear-gradient(to top, var(--player-scrim-bottom), var(--player-scrim-mid) 45%, transparent)" }}
        >
          {
            // The time played and the time left on either side of the bar, as the Mac app's.
            <div className="flex items-center gap-3 type-footnote text-[var(--player-ink-secondary)] tabular-nums [text-shadow:var(--player-text-shadow)]">
              <span>{clock(swipeTo ?? time)}</span>
              <div className="min-w-0 flex-1">
                <SeekBar
                  time={swipeTo ?? time}
                  total={total}
                  chapters={chapters}
                  trickplay={item.data?.trickplay ?? []}
                  sheetUrl={(path) => urlOf(server, path)}
                  onScrubStart={scrubStart}
                  onScrubEnd={scrubEnd}
                />
              </div>
              <span>-{clock(Math.max(total - (swipeTo ?? time), 0))}</span>
            </div>
          }
          {/* The desktop's row, as the Mac app's: playing and the sound on
              the leading side, the menus and the windows on the trailing one. */}
          <div className="mt-2 flex items-center gap-1">
            <PlayerButton label={paused ? t("player.play") : t("player.pause")} onClick={toggle} large>
              <Icon name={paused ? "play" : "pause"} fill size={30} />
            </PlayerButton>
            {/* The volume's own button and slider show its level: no notice. */}
            {!touch && (<>
            <PlayerButton
              label={muted || volume === 0 ? t("player.unmute") : t("player.mute")}
              onClick={() => {
                const v = video.current;
                if (!v) return;
                // Unmuting a silent video brings its sound back.
                if (v.muted || v.volume === 0) {
                  v.muted = false;
                  if (v.volume === 0) v.volume = 0.5;
                } else v.muted = true;
              }}
            >
              <Icon name={muted || volume === 0 ? "mute" : "volume"} />
            </PlayerButton>
            <Slider
              light
              min={0}
              max={1}
              step={0.01}
              value={muted ? 0 : volume}
              label={t("player.volume")}
              valueText={(x) => `${Math.round(x * 100)}%`}
              onChange={(x) => {
                const v = video.current;
                if (!v) return;
                v.volume = x;
                v.muted = false;
              }}
              className="w-20"
            />
            </>)}
            {before && (
              <PlayerButton label={t("player.previous")} onClick={playPrevious}>
                <Icon name="previous" fill />
              </PlayerButton>
            )}
            {hasNext && (
              <PlayerButton label={queued ? t("player.next") : t("player.nextEpisode")} onClick={playNext}>
                <Icon name="next" fill />
              </PlayerButton>
            )}
            <div className="ml-auto flex items-center gap-1">
              {lyrics.data && (
                <PlayerButton label={t("player.lyrics")} onClick={() => setShowLyrics(!showLyrics)} active={showLyrics}>
                  <Icon name="music" fill={showLyrics} />
                </PlayerButton>
              )}
              {admin && current?.kind === ItemKind.TRACK && (
                <PlayerButton label={t("lyrics.search")} onClick={() => setSearchingLyrics(true)} active={searchingLyrics}>
                  <Icon name="search" />
                </PlayerButton>
              )}
              <AssistantButton className="flex size-11 items-center justify-center rounded-full hover:bg-[var(--player-selected-surface)]" />
              {touch && (
                <>
                  {!group && (
                    <PlayerButton label={t("player.speed")} onClick={() => togglePanel("speed")} active={panel === "speed"}>
                      <span className="type-callout font-semibold tabular-nums">{speedText(speed)}</span>
                    </PlayerButton>
                  )}
                  {(subtitleTracks.length > 0 || searchable) && (
                    <PlayerButton label={t("player.subtitles")} onClick={() => togglePanel("subtitles")} active={panel === "subtitles"}>
                      <Icon name="subtitles" fill={subtitlesOn} />
                    </PlayerButton>
                  )}
                  <PlayerButton label={t("player.options")} onClick={() => togglePanel("audio")} active={panel !== undefined && settingsTabs.includes(panel)}>
                    <Icon name="settings" />
                  </PlayerButton>
                </>
              )}
              {!touch && (<>
              {rowMenu("speed", t("player.speed"), <span className="type-callout font-semibold tabular-nums">{speedText(speed)}</span>, (
                <>
                  <MenuLabel>{t("player.speed")}</MenuLabel>
                  <MenuChoice
                    value={String(speed)}
                    onChange={(r) => {
                      if (!video.current || group) return;
                      applySpeed(Number(r));
                      tell("speed", `${r}×`);
                    }}
                  >
                    {speeds.map((r) => (
                      <MenuOption key={r} value={String(r)}>
                        {speedText(r)}
                      </MenuOption>
                    ))}
                  </MenuChoice>
                </>
              ))}
              {(subtitleTracks.length > 0 || searchable) &&
                rowMenu("subtitles", t("player.subtitles"), <Icon name="subtitles" fill={subtitlesOn} />, (
                  <>
                    <MenuLabel>{t("player.subtitles")}</MenuLabel>
                    <MenuChoice value={String(info?.info.subtitleStreamIndex ?? -1)} onChange={(i) => pick({ subtitle: Number(i) })}>
                      <MenuOption value="-1">{t("player.subtitlesOff")}</MenuOption>
                      {subtitleTracks.map((s) => {
                        const stream = source?.streams.find((x) => x.index === s.streamIndex);
                        return (
                          <MenuOption key={s.streamIndex} value={String(s.streamIndex)}>
                            <TrackName
                              label={subtitleLabel(s, stream)}
                            />
                          </MenuOption>
                        );
                      })}
                    </MenuChoice>
                    {secondaryTracks.length > 0 && (
                      <>
                        <MenuSeparator />
                        <MenuLabel>{t("player.secondarySubtitle")}</MenuLabel>
                        {secondaryBilingual && <MenuLabel>{t("player.secondaryBilingual")}</MenuLabel>}
                        <MenuChoice value={String(secondary)} onChange={(i) => pickSecondary(Number(i))}>
                          <MenuOption value="-1">{t("player.secondaryNone")}</MenuOption>
                          {secondaryTracks.map((s) => (
                            <MenuOption key={s.streamIndex} value={String(s.streamIndex)}>
                              <TrackName label={subtitleLabel(s, source?.streams.find((x) => x.index === s.streamIndex))} />
                            </MenuOption>
                          ))}
                        </MenuChoice>
                      </>
                    )}
                    {searchable && (
                      <>
                        <MenuSeparator />
                        <MenuItem onClick={searchSubtitles}>{t("player.searchSubtitles")}</MenuItem>
                      </>
                    )}
                    {subtitlesOn && (
                      <>
                        <MenuSeparator />
                        <MenuLabel>
                          {t("player.subtitleOffset")}: {offsetText(subtitleOffset)}
                        </MenuLabel>
                        <MenuItem closeOnClick={false} onClick={() => offsetSubtitles(subtitleOffset - 0.1)}>
                          {t("player.offsetEarlier")}
                        </MenuItem>
                        <MenuItem closeOnClick={false} onClick={() => offsetSubtitles(subtitleOffset + 0.1)}>
                          {t("player.offsetLater")}
                        </MenuItem>
                        <MenuItem closeOnClick={false} disabled={subtitleOffset === 0} onClick={() => offsetSubtitles(0)}>
                          {t("player.offsetReset")}
                        </MenuItem>
                        <MenuSeparator />
                        <MenuLabel>
                          {t("subtitleStyle.size")}: {Math.round(look.size * 100)}%
                        </MenuLabel>
                        <MenuItem closeOnClick={false} disabled={look.size <= 0.5} onClick={() => void changeLook({ ...look, size: stepSize(look.size, -1) })}>
                          {t("subtitleStyle.smaller")}
                        </MenuItem>
                        <MenuItem closeOnClick={false} disabled={look.size >= 2} onClick={() => void changeLook({ ...look, size: stepSize(look.size, 1) })}>
                          {t("subtitleStyle.larger")}
                        </MenuItem>
                        {styledTrack && (
                          <>
                            <MenuSeparator />
                            <MenuLabel>{t("subtitleStyle.assOverride")}</MenuLabel>
                            <MenuChoice value={String(look.assOverride)} onChange={(v) => void changeLook({ ...look, assOverride: Number(v) as AssOverride })}>
                              {assChoices.map((c) => (
                                <MenuOption key={c.value} value={String(c.value)}>
                                  {c.label()}
                                </MenuOption>
                              ))}
                            </MenuChoice>
                          </>
                        )}
                      </>
                    )}
                  </>
                ))}
              {rowMenu("audio", t("player.audio"), <Icon name="audio" />, (
                <>
                  <MenuLabel>{t("player.audio")}</MenuLabel>
                  <MenuChoice value={String(info?.info.audioStreamIndex ?? -1)} onChange={(i) => pick({ audio: Number(i) })}>
                    {audioTracks.map((s) => (
                      <MenuOption key={s.index} value={String(s.index)}>
                        <TrackName label={trackLabel(s)} />
                      </MenuOption>
                    ))}
                  </MenuChoice>
                  {sinkable && outputs.length > 0 && (
                    <>
                      <MenuSeparator />
                      <MenuLabel>{t("player.audioDevice")}</MenuLabel>
                      <MenuChoice value={sink} onChange={pickOutput}>
                        <MenuOption value="">{t("player.audioDeviceSystem")}</MenuOption>
                        {outputs.map((d) => (
                          <MenuOption key={d.deviceId} value={d.deviceId}>
                            {d.label}
                          </MenuOption>
                        ))}
                      </MenuChoice>
                    </>
                  )}
                </>
              ))}
              {rowMenu("quality", t("player.quality"), <Icon name="quality" />, (
                <>
                  <MenuLabel>{t("player.quality")}</MenuLabel>
                  <MenuChoice value={selection.quality} onChange={(q) => pick({ quality: q })}>
                    {qualities.map((q) => (
                      <MenuOption key={q.value} value={q.value}>
                        {q.label()}
                      </MenuOption>
                    ))}
                  </MenuChoice>
                </>
              ))}
              {info &&
                rowMenu("info", t("player.info"), <Icon name="info" />, (
                  <>
                    <MenuLabel>{t("player.method")}</MenuLabel>
                    <MenuFact>{methodText(info.info.method)}</MenuFact>
                    {source && (
                      <>
                        <MenuLabel>{t("player.source")}</MenuLabel>
                        <MenuFact>{[source.name, source.container.toUpperCase()].filter(Boolean).join(" · ")}</MenuFact>
                      </>
                    )}
                    <MenuSeparator />
                    <MenuItem onClick={() => window.open(info.url, "_blank")}>
                      {t("player.openExternal")}
                    </MenuItem>
                    <MenuItem onClick={() => void navigator.clipboard?.writeText(info.url)}>
                      {t("player.copyLink")}
                    </MenuItem>
                  </>
                ))}
              </>)}
              {pip.supported && (
                <PlayerButton label={t("player.pictureInPicture")} onClick={() => (pip.active ? pip.close() : void pip.open())} active={pip.active}>
                  <Icon name="pictureInPicture" />
                </PlayerButton>
              )}
              <PlayerButton label={t("player.fullScreen")} onClick={fullScreen}>
                <Icon name={full ? "exitFullScreen" : "fullScreen"} />
              </PlayerButton>
            </div>
          </div>
        </div>
      </div>
      )}

      {touch && !tv && !pip.host && !error && controls && (
        <div className="pointer-events-none absolute inset-y-0 right-[max(16px,env(safe-area-inset-right))] left-[max(16px,env(safe-area-inset-left))] flex items-center justify-between">
          <SideButton
            icon={locked ? "lock" : "unlock"}
            fill={locked}
            label={locked ? t("player.unlock") : t("player.lock")}
            onClick={() => {
              setLocked(!locked);
              if (!locked) setPanel(undefined);
              poke();
            }}
          />
          {!locked && (
            <SideButton
              icon="screenshot"
              label={t("player.screenshot")}
              onClick={() => {
                poke();
                const v = video.current;
                if (!v) return;
                void screenshot(v, current ? headerTitle(current) : "Mavio").then((ok) =>
                  tell("screenshot", ok ? t("player.screenshotDownloaded") : t("player.screenshotFailed")),
                );
              }}
            />
          )}
        </div>
      )}

      {resumed !== undefined && !tv && (
        <Resumed
          at={resumed}
          className={shown && !locked ? "bottom-36" : "bottom-[max(24px,env(safe-area-inset-bottom))]"}
          onStart={() => {
            seekTo(0);
            setResumed(undefined);
            poke();
          }}
        />
      )}

      {searchingLyrics && current && (
        <LyricsSearch
          server={server}
          item={current}
          container={shell}
          onClose={() => setSearchingLyrics(false)}
          onDownloaded={() => {
            setShowLyrics(true);
            setSearchingLyrics(false);
          }}
        />
      )}
      {panel && !tv && (
        <aside
          ref={panelRef}
          data-focus-region
          aria-label={t("player.options")}
          className="absolute right-4 bottom-24 flex max-h-[calc(100%-7rem)] w-[min(360px,calc(100vw-32px))] flex-col overflow-hidden rounded-[18px] border border-[var(--player-glass-border)] bg-[var(--player-glass)] shadow-level3 backdrop-blur-2xl"
        >
          {settingsTabs.includes(panel) ? (
            <Tabs
              value={panel}
              label={t("player.options")}
              look="dark"
              className="m-3"
              tabs={[
                { value: "audio" as const, label: t("player.audio") },
                { value: "quality" as const, label: t("player.quality") },
                { value: "info" as const, label: t("player.info") },
              ]}
              onChange={setPanel}
            />
          ) : (
            <h2 className="px-4.5 pt-4 pb-2 type-headline font-semibold">{panel === "speed" ? t("player.speed") : t("player.subtitles")}</h2>
          )}
          <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-3">
            {panel === "audio" && (
              <>
                {audioTracks.map((s) => (
                  <Choice
                    key={s.index}
                    checked={s.index === info?.info.audioStreamIndex}
                    onClick={() => pick({ audio: s.index })}
                    label={trackLabel(s)}
                  />
                ))}
              </>
            )}
            {panel === "speed" && (
                <div className="flex flex-wrap gap-1.5 px-2.5 pt-1">
                  {speeds.map((r) => (
                    <button
                      key={r}
                      type="button"
                      aria-pressed={r === speed}
                      disabled={!!group}
                      onClick={() => {
                        if (!video.current) return;
                        applySpeed(r);
                        tell("speed", `${r}×`);
                      }}
                      className={`h-8 rounded-full px-3 type-footnote font-semibold tabular-nums disabled:opacity-40 ${r === speed ? "bg-[var(--player-selected-surface)] text-[var(--player-ink-primary)]" : "bg-[var(--player-tile-surface)] text-[var(--player-ink-secondary)] hover:bg-[var(--player-selected-surface)]"}`}
                    >
                      {speedText(r)}
                    </button>
                  ))}
                </div>
            )}
            {panel === "audio" && (
              <>
                {sinkable && outputs.length > 0 && (
                  <>
                    <Heading>{t("player.audioDevice")}</Heading>
                    <Choice checked={sink === ""} onClick={() => pickOutput("")} label={[t("player.audioDeviceSystem"), ""]} />
                    {outputs.map((d) => (
                      <Choice key={d.deviceId} checked={sink === d.deviceId} onClick={() => pickOutput(d.deviceId)} label={[d.label, ""]} />
                    ))}
                  </>
                )}
              </>
            )}
            {panel === "subtitles" && searching && (
              <SubtitleSearchPanel server={server} itemId={itemId} container={shell} onBack={() => setSearching(false)} onDownloaded={(path) => void playDownloaded(path)} />
            )}
            {panel === "subtitles" && !searching && (
              <>
                <Choice checked={!subtitlesOn} onClick={() => pick({ subtitle: -1 })} label={[t("player.subtitlesOff"), ""]} />
                {subtitleTracks.map((s) => {
                  const stream = source?.streams.find((x) => x.index === s.streamIndex);
                  return (
                    <Choice
                      key={s.streamIndex}
                      checked={s.streamIndex === info?.info.subtitleStreamIndex}
                      onClick={() => pick({ subtitle: s.streamIndex })}
                      label={subtitleLabel(s, stream)}
                    />
                  );
                })}
                {secondaryTracks.length > 0 && (
                  <>
                    <Heading>{t("player.secondarySubtitle")}</Heading>
                    {secondaryBilingual && <p className="px-2.5 pb-1 type-footnote text-[var(--player-ink-muted)]">{t("player.secondaryBilingual")}</p>}
                    <Choice checked={secondary < 0} onClick={() => pickSecondary(-1)} label={[t("player.secondaryNone"), ""]} />
                    {secondaryTracks.map((s) => (
                      <Choice
                        key={s.streamIndex}
                        checked={s.streamIndex === secondary}
                        onClick={() => pickSecondary(s.streamIndex)}
                        label={subtitleLabel(s, source?.streams.find((x) => x.index === s.streamIndex))}
                      />
                    ))}
                  </>
                )}
                {searchable && (
                  <button type="button" onClick={() => setSearching(true)} className="flex w-full items-center gap-3 rounded-[10px] px-2.5 py-2 text-left hover:bg-[var(--player-tile-surface)]">
                    <span className="w-4 shrink-0">
                      <Icon name="search" size={16} />
                    </span>
                    <span className="type-callout">{t("player.searchSubtitles")}</span>
                  </button>
                )}
                {subtitlesOn && (
                  <>
                    <Heading>{t("player.subtitleOffset")}</Heading>
                    <div className="flex items-center gap-1.5 px-2.5">
                      <OffsetButton onClick={() => offsetSubtitles(subtitleOffset - 0.1)}>{t("player.offsetEarlier")}</OffsetButton>
                      <span className="min-w-16 text-center type-callout tabular-nums">{offsetText(subtitleOffset)}</span>
                      <OffsetButton onClick={() => offsetSubtitles(subtitleOffset + 0.1)}>{t("player.offsetLater")}</OffsetButton>
                      <OffsetButton disabled={subtitleOffset === 0} onClick={() => offsetSubtitles(0)}>
                        {t("player.offsetReset")}
                      </OffsetButton>
                    </div>
                    <Heading>{t("subtitleStyle.size")}</Heading>
                    <div className="flex items-center gap-1.5 px-2.5">
                      <OffsetButton disabled={look.size <= 0.5} onClick={() => void changeLook({ ...look, size: stepSize(look.size, -1) })}>
                        {t("subtitleStyle.smaller")}
                      </OffsetButton>
                      <span className="min-w-16 text-center type-callout tabular-nums">{Math.round(look.size * 100)}%</span>
                      <OffsetButton disabled={look.size >= 2} onClick={() => void changeLook({ ...look, size: stepSize(look.size, 1) })}>
                        {t("subtitleStyle.larger")}
                      </OffsetButton>
                    </div>
                    {styledTrack && (
                      <>
                        <Heading>{t("subtitleStyle.assOverride")}</Heading>
                        {assChoices.map((c) => (
                          <Choice
                            key={c.value}
                            checked={look.assOverride === c.value}
                            onClick={() => void changeLook({ ...look, assOverride: c.value })}
                            label={[c.label(), ""]}
                          />
                        ))}
                      </>
                    )}
                  </>
                )}
              </>
            )}
            {panel === "quality" &&
              qualities.map((q) => (
                <Choice key={q.value} checked={q.value === selection.quality} onClick={() => pick({ quality: q.value })} label={[q.label(), ""]} />
              ))}
            {panel === "info" && info && (
              <div className="flex flex-col gap-4 px-2.5 pt-1">
                <Fact label={t("player.method")}>{methodText(info.info.method)}</Fact>
                {source && (
                  <Fact label={t("player.source")}>
                    {[source.name, source.container.toUpperCase()].filter(Boolean).join(" · ")}
                  </Fact>
                )}
                <div className="flex flex-col gap-1">
                  <PanelAction icon="external" onClick={() => window.open(info.url, "_blank")}>
                    {t("player.openExternal")}
                  </PanelAction>
                  <PanelAction onClick={() => void navigator.clipboard?.writeText(info.url)}>
                    {t("player.copyLink")}
                  </PanelAction>
                </div>
              </div>
            )}
          </div>
        </aside>
      )}
    </div>
  );
}

function methodText(m: PlayMethod): string {
  switch (m) {
    case PlayMethod.DIRECT_PLAY:
      return t("player.directPlay");
    case PlayMethod.DIRECT_STREAM:
      return t("player.directStream");
    default:
      return t("player.transcode");
  }
}

const playerButton = "flex h-11 w-11 items-center justify-center rounded-full hover:bg-[var(--player-selected-surface)]";

/** A track's name, and after it its codec and flags. */
function TrackName({ label: [name, details] }: { label: [string, string] }) {
  return (
    <span className="flex min-w-0 items-baseline gap-2">
      {/* The name keeps its width; long details, such as a translator's, are cut instead. */}
      <span className="max-w-[70%] shrink-0 truncate">{name}</span>
      {details && (
        <span className="min-w-0 truncate type-caption text-text-secondary" title={details}>
          {details}
        </span>
      )}
    </span>
  );
}

function PlayerButton({
  label,
  onClick,
  children,
  active,
  large,
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
  active?: boolean;
  large?: boolean;
}) {
  return (
    <Tip label={label}>
      <button
        type="button"
        aria-label={label}
        aria-pressed={active}
        onClick={onClick}
        className={`${large ? "flex h-12 w-12 items-center justify-center rounded-full hover:bg-[var(--player-selected-surface)]" : playerButton} ${active ? "bg-[var(--player-selected-surface)]" : ""}`}
      >
        {children}
      </button>
    </Tip>
  );
}

function OffsetButton({ onClick, disabled, children }: { onClick: () => void; disabled?: boolean; children: ReactNode }) {
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onClick}
      className="h-8 rounded-full bg-[var(--player-tile-surface)] px-3 type-footnote font-semibold hover:bg-[var(--player-selected-surface)] disabled:opacity-40"
    >
      {children}
    </button>
  );
}

/**
 * The providers' subtitles of the item playing, searched in the languages
 * its profile lacks or in a chosen one, with the details' search (§6.3.21).
 */
function SubtitleSearchPanel({
  server,
  itemId,
  container,
  onBack,
  onDownloaded,
}: {
  server: ServerEntry;
  itemId: string;
  container: RefObject<HTMLElement | null>;
  onBack: () => void;
  onDownloaded: (path: string) => void;
}) {
  const subs = useItemSubtitles(server, itemId);
  return (
    <>
      <button type="button" onClick={onBack} className="flex items-center gap-1.5 rounded-[10px] px-2.5 py-2 type-callout font-semibold hover:bg-[var(--player-tile-surface)]">
        <Icon name="back" size={16} />
        {t("player.subtitles")}
      </button>
      {subs.isError && <p className="px-2.5 py-2 type-footnote break-words text-danger">{errorMessage(subs.error)}</p>}
      {subs.isPending && <Spinner size={20} className="mx-auto my-4" />}
      {subs.data && <SubtitleSearch server={server} itemId={itemId} missing={subs.data.missing} container={container} onDownloaded={onDownloaded} />}
    </>
  );
}

function SubtitleSearch({
  server,
  itemId,
  missing,
  container,
  onDownloaded,
}: {
  server: ServerEntry;
  itemId: string;
  missing: Parameters<typeof useItemSubtitleSearch>[2];
  container: RefObject<HTMLElement | null>;
  onDownloaded: (path: string) => void;
}) {
  const { language, setLanguage, options, search } = useItemSubtitleSearch(server, itemId, missing);
  return (
    <>
      <div className="px-2.5 pb-2">
        <Select value={language} label={t("itemsubs.language")} options={options} container={container} onChange={setLanguage} />
      </div>
      <div className="divide-y divide-[var(--player-glass-border)] border-t border-[var(--player-glass-border)]">
        <SubtitleSearchResults server={server} itemId={itemId} search={search} inset="px-2.5" onDownloaded={onDownloaded} />
      </div>
    </>
  );
}

function Heading({ children }: { children: ReactNode }) {
  return <h3 className="px-2.5 pt-4 pb-2 type-footnote font-semibold text-[var(--player-ink-muted)]">{children}</h3>;
}

function Choice({ checked, onClick, label: [name, details] }: { checked?: boolean; onClick: () => void; label: [string, string] }) {
  return (
    <button
      type="button"
      role="menuitemradio"
      aria-checked={checked}
      onClick={onClick}
      className="flex w-full items-center gap-3 rounded-[10px] px-2.5 py-2 text-left hover:bg-[var(--player-tile-surface)]"
    >
      <span className="w-4 shrink-0 text-[var(--player-accent)]">{checked && <Icon name="check" size={16} />}</span>
      <span className="min-w-0 flex-1">
        <span className={`block truncate type-callout ${checked ? "text-[var(--player-ink-primary)]" : "text-[var(--player-ink-secondary)]"}`}>{name}</span>
        {details && <span className="block truncate type-caption text-[var(--player-ink-muted)]">{details}</span>}
      </span>
    </button>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <div className="type-footnote font-semibold text-[var(--player-ink-muted)]">{label}</div>
      <div className="mt-0.5 type-callout">{children}</div>
    </div>
  );
}

function PanelAction({ icon, onClick, children }: { icon?: IconName; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" onClick={onClick} className="-mx-2.5 flex items-center gap-3 rounded-[10px] px-2.5 py-2 text-left type-callout hover:bg-[var(--player-tile-surface)]">
      {icon ? <Icon name={icon} size={18} className="text-[var(--player-ink-secondary)]" /> : <span className="w-[18px]" />}
      {children}
    </button>
  );
}

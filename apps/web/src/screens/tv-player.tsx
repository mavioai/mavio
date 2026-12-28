// The television's player controls (docs/tv.md §7). Playing, nothing
// shows; any key brings up the bar along the bottom: the title and the
// source's badges, the time and when the item ends, a timeline with what
// is buffered and where chapters start, and a row of tabs. Down moves
// focus into the tabs, each opening its panel of choices above them as it
// takes focus. Left and right seek through the trickplay thumbnails, by
// longer steps as they repeat, landing a second after the last or at once
// with select; Back returns to where the seek began. At an episode's end
// the next one is offered in a card, and changes are told in a line at the
// bottom left. The arrows are the player's alone: focus moves within the
// tabs and the panel as they are laid out.
import { durationMs } from "@bufbuild/protobuf/wkt";
import { genresOf, type ServerEntry, imageUrl, thumbOf, urlOf, useEpisodes, useGenres } from "@mavio/client-ts";
import { type Item, ItemKind, type MediaSegment, SegmentKind, type Trickplay } from "@mavio/proto/mavio/library/v1/item_pb";
import type { MediaSource } from "@mavio/proto/mavio/library/v1/media_pb";
import { useRouter } from "@tanstack/react-router";
import { type ReactNode, type RefObject, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import { locale, t } from "../i18n.ts";
import { Icon, type IconName } from "../icon.tsx";
import { useAssistantPanel } from "../assistant/panel.tsx";
import { prefs, setPrefs, usePrefs } from "../prefs.ts";
import { focusable, nearest, openPopup, shake, visible } from "../shell/spatial.ts";
import { runtimeOf, yearOf } from "../ui.tsx";
import { headerTitle } from "./item-title.ts";
import { rangeOf, resolutionOf, surroundOf } from "./media-badges.ts";
import { chooseSheets, clock, thumbnailStyle } from "./seekbar.tsx";

/** The tabs of the television's controls, in their order. */
export type TvTab = "info" | "episodes" | "chapters" | "subtitles" | "audio" | "quality" | "speed" | "more";

/** A choice of a panel: a track, a quality. */
export interface TvChoice {
  key: string | number;
  /** Its name, and its details, which show quieter. */
  label: [string, string];
  checked: boolean;
  onPick: () => void;
}

/** Seconds a seek waits after the last press before it lands. */
const seekDelay = 1000;
/** Presses closer than this, in milliseconds, make one seek that speeds up. */
const streakGap = 700;
/** The seek's step, in seconds, by how many presses it has had. */
const stepOf = (presses: number) => (presses <= 3 ? 10 : presses <= 8 ? 30 : 60);
/** The width of the thumbnail sought to, and of those beside it, in CSS pixels. */
const frameWide = 384;
const frameNarrow = 240;
/** Seconds of the card of the next episode before it starts, where the credits are known. */
const upNextSeconds = 15;
/** Where the card shows without known credits, in seconds before the end. */
const upNextFallback = 25;

const timeOfDay = new Intl.DateTimeFormat([locale], { hour: "numeric", minute: "2-digit" });

export interface TvControlsProps {
  server: ServerEntry;
  item?: Item;
  source?: MediaSource;
  trickplay: readonly Trickplay[];
  segments: readonly MediaSegment[];
  video: RefObject<HTMLVideoElement | null>;
  /** The bottom block, whose top the subtitles rise above. */
  bar: RefObject<HTMLDivElement | null>;
  time: number;
  total: number;
  speed: number;
  /** Whether the bar shows. */
  shown: boolean;
  /** Whether the video plays at its start position, so that seeks go from there. */
  ready: boolean;
  panel?: TvTab;
  setPanel: (tab?: TvTab) => void;
  notice?: { icon: IconName; text: string; key: number };
  poke: () => void;
  hide: () => void;
  play: () => void;
  pause: () => void;
  seekTo: (s: number) => void;
  back: () => void;
  tell: (icon: IconName, text: string) => void;
  /** The SyncPlay group's chip, when the item plays in one. */
  groupChip?: ReactNode;
  /** The series' next episode, offered at the end, unless a queue or group plays. */
  next?: Item;
  /** The queue's or group's next entry, or the next episode. */
  playNext?: { label: string; go: () => void };
  playPrevious?: () => void;
  /** Set when the card of the next episode was dismissed, which the end then keeps to. */
  upNextDismissed: RefObject<boolean>;
  audio: TvChoice[];
  subtitles: TvChoice[];
  subtitlesOn: boolean;
  subtitlesOff: () => void;
  /** The secondary subtitle's choices, its None first; empty without other text subtitles. */
  secondary: TvChoice[];
  /** Set when the subtitle chosen is bilingual itself. */
  secondaryBilingual: boolean;
  /** Administrators search the providers' subtitles. */
  onSearchSubtitles?: () => void;
  searching: boolean;
  subtitleSearch: ReactNode;
  offset: { text: string; zero: boolean; earlier: () => void; later: () => void; reset: () => void };
  quality: TvChoice[];
  /** The speeds, unless a group sets it. */
  speeds?: number[];
  setSpeed: (r: number) => void;
  /** What administrators see of how the item plays. */
  facts?: [string, string][];
  volume: { level: number; muted: boolean; toggle: () => void; change: (by: number) => void };
  /** The devices the sound can play to, besides the system's. */
  outputs: TvChoice[];
  systemOutput: { checked: boolean; onPick: () => void };
  /** The stream's address, to open in another player or copy. */
  link?: string;
  pip?: { active: boolean; toggle: () => void };
  fullScreen: { active: boolean; toggle: () => void };
  lyrics?: { shown: boolean; toggle: () => void };
  onSearchLyrics?: () => void;
}

/** The television's controls over the video. */
export function TvControls(p: TvControlsProps) {
  const router = useRouter();
  const tabsRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const autoplay = usePrefs().autoplayNext;

  const episode = p.item?.kind === ItemKind.EPISODE ? p.item : undefined;
  const chapterMarks = (p.source?.chapters ?? []).map((c, i) => ({
    key: i,
    start: c.start ? durationMs(c.start) / 1000 : 0,
    title: c.title,
    image: c.hasImage && c.imageUrl ? imageUrl(p.server, c.imageUrl, 400) : undefined,
  }));

  const tabs: { value: TvTab; label: string }[] = [
    { value: "info" as const, label: t("player.info") },
    ...(episode?.seriesId ? [{ value: "episodes" as const, label: t("player.episodes") }] : []),
    ...(chapterMarks.length > 1 ? [{ value: "chapters" as const, label: t("player.chapters") }] : []),
    ...(p.subtitles.length > 0 || p.onSearchSubtitles ? [{ value: "subtitles" as const, label: t("player.subtitles") }] : []),
    { value: "audio" as const, label: t("player.audio") },
    { value: "quality" as const, label: t("player.quality") },
    ...(p.speeds ? [{ value: "speed" as const, label: t("player.speedShort") }] : []),
    { value: "more" as const, label: t("player.more") },
  ];

  // A seek through the thumbnails: where it goes, where it began, its step.
  const [scrub, setScrub] = useState<{ target: number; origin: number; step: number }>();
  const streak = useRef({ presses: 0, last: 0 });
  const commitTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(commitTimer.current), []);

  // The card of the next episode: from the credits, else shortly before
  // the end, until it starts the next or is dismissed.
  const [dismissed, setDismissed] = useState(false);
  const outro = p.segments.find((s) => s.kind === SegmentKind.OUTRO && s.start);
  const credits = outro?.start ? durationMs(outro.start) / 1000 : undefined;
  const upNextAt = credits !== undefined && credits < p.total ? credits : p.total > upNextFallback * 4 ? p.total - upNextFallback : Infinity;
  const startsAt = credits !== undefined ? Math.min(credits + upNextSeconds, p.total) : p.total;
  const upNext = !!p.next && autoplay && !dismissed && !scrub && p.time >= upNextAt && p.time < p.total;
  const nextGo = p.playNext?.go;
  useEffect(() => {
    if (upNext && startsAt < p.total && p.time >= startsAt) nextGo?.();
  }, [upNext, startsAt, p.total, p.time, nextGo]);

  // The latest of what the keys act on.
  const live = useRef({ p, tabs, scrub, upNext });
  live.current = { p, tabs, scrub, upNext };

  const focusTab = useCallback((tab: TvTab) => {
    live.current.p.setPanel(tab);
    tabsRef.current?.querySelector<HTMLElement>(`[data-tab="${tab}"]`)?.focus();
  }, []);

  // Focus enters the panel on its current choice, else its first.
  const enterPanel = useCallback(() => {
    const panel = panelRef.current;
    if (!panel) return;
    const all = [...panel.querySelectorAll<HTMLElement>(focusable)].filter(visible);
    const to = all.find((el) => el.getAttribute("aria-checked") === "true" || el.dataset.current !== undefined) ?? all[0];
    if (!to) return;
    to.focus({ preventScroll: true });
    reveal(to, panel, "instant");
  }, []);

  useEffect(() => {
    const commit = () => {
      clearTimeout(commitTimer.current);
      const s = live.current.scrub;
      if (s) live.current.p.seekTo(s.target);
      setScrub(undefined);
      streak.current.presses = 0;
    };
    const nudge = (dir: 1 | -1, repeat: boolean) => {
      const { p } = live.current;
      const v = p.video.current;
      // Until the video is at where it starts, a seek would go from its beginning.
      if (!v || (!live.current.scrub && (!p.ready || v.seeking || v.readyState < HTMLMediaElement.HAVE_CURRENT_DATA))) return void p.poke();
      const now = performance.now();
      const s = streak.current;
      s.presses = repeat || now - s.last < streakGap ? s.presses + 1 : 1;
      s.last = now;
      const step = stepOf(s.presses);
      const was = live.current.scrub;
      const total = p.total || v.duration || 0;
      const target = Math.min(Math.max((was?.target ?? v.currentTime) + dir * step, 0), Math.max(total - 1, 0));
      const next = { target, origin: was?.origin ?? v.currentTime, step };
      live.current.scrub = next;
      setScrub(next);
      clearTimeout(commitTimer.current);
      commitTimer.current = setTimeout(commit, seekDelay);
      p.poke();
    };

    const onKey = (e: KeyboardEvent) => {
      const target = e.target;
      if (target instanceof HTMLInputElement && target.type !== "range") return;
      if (target instanceof Element && target.closest("[role=dialog]")) return;
      if (e.metaKey || e.ctrlKey || e.altKey || openPopup()) return;
      const { p, tabs, scrub, upNext } = live.current;
      const key = e.key;
      const isBack = key === "Escape" || key === "Backspace";
      const select = key === "Enter" || key === " ";
      const arrow = key === "ArrowUp" || key === "ArrowDown" || key === "ArrowLeft" || key === "ArrowRight";
      if (!isBack && !select && !arrow) return;
      const active = document.activeElement instanceof HTMLElement ? document.activeElement : undefined;

      // A seek takes the arrows, select lands it, Back returns.
      if (scrub) {
        e.preventDefault();
        if (key === "ArrowLeft" || key === "ArrowRight") nudge(key === "ArrowLeft" ? -1 : 1, e.repeat);
        else if (isBack) {
          clearTimeout(commitTimer.current);
          setScrub(undefined);
          streak.current.presses = 0;
          p.poke();
        } else commit();
        return;
      }

      // In the panel, which sits above the tabs, the arrows move among its choices,
      // down out of it to its tab.
      if (active && panelRef.current?.contains(active)) {
        p.poke();
        if (isBack) {
          e.preventDefault();
          if (p.panel) focusTab(p.panel);
          return;
        }
        if (select) {
          // A card presses as a button does.
          if (!(active instanceof HTMLButtonElement)) {
            e.preventDefault();
            active.click();
          }
          return;
        }
        e.preventDefault();
        const all = [...panelRef.current.querySelectorAll<HTMLElement>(focusable)].filter(visible);
        const to = nearest(active.getBoundingClientRect(), key as Parameters<typeof nearest>[1], all.filter((el) => el !== active));
        if (to) {
          to.focus({ preventScroll: true });
          reveal(to, panelRef.current, "smooth");
        } else if (key === "ArrowDown" && p.panel) focusTab(p.panel);
        else shake(active);
        return;
      }

      // In the tabs, left and right open each tab's panel, up into it above them,
      // down and Back leave for the bar.
      if (active && tabsRef.current?.contains(active)) {
        e.preventDefault();
        p.poke();
        const at = tabs.findIndex((x) => x.value === p.panel);
        if (key === "ArrowLeft" || key === "ArrowRight") {
          const to = tabs[at + (key === "ArrowLeft" ? -1 : 1)];
          if (to) focusTab(to.value);
          else shake(active);
        } else if (key === "ArrowUp" || select) enterPanel();
        else {
          active.blur();
          p.setPanel(undefined);
        }
        return;
      }

      // The card of the next episode: select starts it, Back dismisses it.
      if (upNext && !p.shown && (select || isBack)) {
        e.preventDefault();
        if (select) p.playNext?.go();
        else {
          setDismissed(true);
          p.upNextDismissed.current = true;
        }
        return;
      }

      e.preventDefault();
      const v = p.video.current;
      if (isBack) {
        if (p.shown) p.hide();
        else p.back();
      } else if (key === "ArrowLeft" || key === "ArrowRight") nudge(key === "ArrowLeft" ? -1 : 1, e.repeat);
      else if (select) {
        if (v?.paused) {
          p.play();
          p.hide();
        } else {
          p.pause();
          p.poke();
        }
      } else if (key === "ArrowDown") {
        if (p.shown && tabs[0]) focusTab(tabs[0].value);
        else p.poke();
      } else if (key === "ArrowUp") {
        if (p.shown && !v?.paused) p.hide();
        else p.poke();
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [focusTab, enterPanel]);

  // The panel's tab gone, as subtitles found to be none, closes it.
  const panelTab = p.panel;
  const setPanel = p.setPanel;
  const tabIds = tabs.map((x) => x.value).join();
  useEffect(() => {
    if (panelTab && !tabIds.split(",").includes(panelTab)) setPanel(undefined);
  }, [panelTab, tabIds, setPanel]);

  // The bottom block's height, which the notice keeps above.
  const [barHeight, setBarHeight] = useState(0);
  useLayoutEffect(() => {
    const b = p.bar.current;
    if (!b) return;
    const o = new ResizeObserver(() => setBarHeight(b.offsetHeight - parseFloat(getComputedStyle(b).paddingTop)));
    o.observe(b);
    return () => o.disconnect();
  }, [p.bar]);

  const now = useClock();
  const layer2 = p.panel !== undefined;
  const shown = p.shown || layer2 || !!scrub;
  const at = scrub?.target ?? p.time;
  const remaining = Math.max(p.total - at, 0);
  const endsAt = p.total ? timeOfDay.format(new Date(now + (remaining / Math.max(p.speed, 0.1)) * 1000)) : undefined;
  const sheets = chooseSheets(p.trickplay, frameWide);
  const sheetUrl = (path: string) => urlOf(p.server, path);

  const title = episode ? episode.seriesName || headerTitle(episode) : p.item ? headerTitle(p.item) : "";
  const subtitle = episode
    ? [episode.indexNumber > 0 ? t("item.episodeNumber", { season: episode.parentIndexNumber, episode: episode.indexNumber }) : "", episode.seriesName ? episode.name : ""]
        .filter(Boolean)
        .join(" · ")
    : "";
  const badges = [resolutionOf(p.source), rangeOf(p.source), surroundOf(p.source)].filter((b): b is string => !!b);

  return (
    <>
      {shown && (
        <div
          className="pointer-events-none absolute inset-x-0 top-0 h-32 animate-[fade_200ms_ease-out]"
          style={{ background: "linear-gradient(to bottom, var(--player-scrim-top), transparent)" }}
        />
      )}

      {p.groupChip && <div className="absolute top-[5%] left-[5%]">{p.groupChip}</div>}

      {shown && (
        <div className="pointer-events-none absolute top-[4.5%] right-[5%] animate-[fade_200ms_ease-out] text-[28px] font-medium text-[var(--player-ink-secondary)] tabular-nums [text-shadow:var(--player-text-shadow)]">
          {timeOfDay.format(new Date(now))}
        </div>
      )}

      {p.notice && (
        <div
          key={p.notice.key}
          role="status"
          className="pointer-events-none absolute left-[5%] flex max-w-[60%] animate-[notice_2.5s_ease-out_forwards] items-center gap-3 rounded-full border border-[var(--player-glass-border)] bg-[var(--player-glass)] py-2.5 pr-6 pl-5 shadow-level3 backdrop-blur-2xl transition-[bottom] duration-300"
          style={{ bottom: shown ? barHeight + 20 : "5%" }}
        >
          <Icon name={p.notice.icon} fill size={22} className="shrink-0 text-[var(--player-ink-secondary)]" />
          <span className="truncate type-headline font-semibold text-[var(--player-ink-primary)] tabular-nums">{p.notice.text}</span>
        </div>
      )}

      {upNext && !p.shown && !layer2 && p.next && (
        <UpNextCard server={p.server} next={p.next} seconds={Math.max(Math.ceil(startsAt - p.time), 0)} />
      )}

      <div
        ref={p.bar}
        className={`absolute inset-x-0 bottom-0 px-[5%] pt-40 pb-[3.5%] transition-opacity duration-300 ${shown ? "opacity-100" : "pointer-events-none opacity-0"}`}
        style={{ background: "linear-gradient(to top, var(--player-scrim-bottom), var(--player-scrim-mid) 55%, transparent)" }}
      >
        {layer2 ? (
          <div
            ref={panelRef}
            data-focus-region
            aria-label={t("player.options")}
            className="mb-5 max-h-[58vh] overflow-y-auto rounded-[28px] border border-[var(--player-glass-border)] bg-[var(--player-glass)] p-7 shadow-level3 backdrop-blur-2xl [scrollbar-width:none]"
          >
            <Panel {...p} tab={p.panel!} chapters={chapterMarks} sheets={sheets} sheetUrl={sheetUrl} onPicked={(text, icon) => p.tell(icon, text)} />
          </div>
        ) : (
          <>
            {scrub && sheets && <Filmstrip sheets={sheets} target={scrub.target} step={scrub.step} total={p.total} sheetUrl={sheetUrl} />}
            <div className="flex items-end gap-8 [text-shadow:var(--player-text-shadow)]">
              <div className="min-w-0 flex-1">
                <div className="truncate text-[40px] leading-[48px] font-bold text-[var(--player-ink-primary)]" data-page-title={[title, subtitle].filter(Boolean).join(" · ") || undefined}>
                  {title}
                </div>
                <div className="mt-1 flex min-w-0 items-center gap-3">
                  {subtitle && <span className="truncate type-headline text-[var(--player-ink-secondary)]">{subtitle}</span>}
                  {badges.map((b) => (
                    <span
                      key={b}
                      className="shrink-0 rounded-[6px] border border-[var(--player-badge-border)] bg-[var(--player-badge-fill)] px-2 py-0.5 type-caption font-semibold tracking-wide text-[var(--player-ink-secondary)] [text-shadow:none]"
                    >
                      {b}
                    </span>
                  ))}
                </div>
              </div>
              <div className="shrink-0 text-right tabular-nums">
                <div className="text-[28px] leading-[34px]">
                  <span className="font-semibold text-[var(--player-ink-primary)]">{clock(at)}</span>
                  <span className="text-[var(--player-ink-muted)]"> / {clock(p.total)}</span>
                </div>
                {endsAt && <div className="mt-1 type-callout text-[var(--player-ink-muted)]">{t("item.endsAt", { time: endsAt })}</div>}
              </div>
            </div>
            <Timeline video={p.video} time={p.time} total={p.total} target={scrub?.target} chapters={chapterMarks.map((c) => c.start)} label={scrub && !sheets ? clock(scrub.target) : undefined} />
          </>
        )}
        <div className="mt-4 -ml-5 flex items-center">
          <div ref={tabsRef} role="tablist" aria-label={t("player.options")} className="flex min-w-0 items-center gap-2">
            {tabs.map((x) => (
              <button
                key={x.value}
                type="button"
                role="tab"
                data-tab={x.value}
                aria-selected={x.value === p.panel}
                tabIndex={-1}
                onClick={() => focusTab(x.value)}
                className={`h-12 shrink-0 rounded-full px-5 type-headline font-semibold transition-colors ${x.value === p.panel ? "bg-[var(--player-selected-surface)] text-[var(--player-ink-primary)]" : "text-[var(--player-ink-muted)] [text-shadow:var(--player-text-shadow)]"}`}
              >
                {x.label}
              </button>
            ))}
          </div>
        </div>
      </div>
    </>
  );
}

/** The time of day, to the minute. */
function useClock(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 10_000);
    return () => clearInterval(id);
  }, []);
  return now;
}

/**
 * The timeline: what has played, what is buffered beyond it, gaps where
 * chapters start, and while seeking where the seek goes.
 */
function Timeline({
  video,
  time,
  total,
  target,
  chapters,
  label,
}: {
  video: RefObject<HTMLVideoElement | null>;
  time: number;
  total: number;
  target?: number;
  chapters: number[];
  label?: string;
}) {
  const pct = (s: number) => `${total ? Math.min(Math.max(s / total, 0), 1) * 100 : 0}%`;
  const v = video.current;
  let buffered = time;
  if (v) {
    for (let i = 0; i < v.buffered.length; i++) {
      if (v.buffered.start(i) <= time + 0.5 && v.buffered.end(i) >= time) buffered = Math.max(buffered, v.buffered.end(i));
    }
  }
  const head = target ?? time;
  return (
    <div className={`relative h-6 transition-[margin] ${label ? "mt-16" : "mt-5"}`}>
      <div className="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 overflow-hidden rounded-full bg-[var(--player-track-bg)]">
        <div className="absolute inset-y-0 left-0 bg-[var(--player-track-buffered)]" style={{ width: pct(buffered) }} />
        <div className="absolute inset-y-0 left-0 bg-[var(--player-track-played)]" style={{ width: pct(time) }} />
        {target !== undefined && (
          <div className="absolute inset-y-0 bg-[var(--player-seek-accent)]" style={{ left: pct(Math.min(target, time)), width: `calc(${pct(Math.max(target, time))} - ${pct(Math.min(target, time))})` }} />
        )}
        {chapters
          .filter((c) => c > 0 && c < total)
          .map((c) => (
            <div key={c} className="absolute inset-y-0 w-[3px] -translate-x-1/2 bg-black/70" style={{ left: pct(c) }} />
          ))}
      </div>
      <div
        className={`absolute top-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[var(--player-thumb)] shadow-[0_0_0_2px_rgb(0_0_0/0.45)] transition-transform ${target !== undefined ? "scale-125" : ""}`}
        style={{ left: pct(head) }}
      />
      {label && (
        <div className="absolute bottom-7 -translate-x-1/2 rounded-full border border-[var(--player-glass-border)] bg-[var(--player-glass)] px-3 py-1 type-headline font-semibold text-[var(--player-ink-primary)] tabular-nums backdrop-blur-xl" style={{ left: pct(head) }}>
          {label}
        </div>
      )}
    </div>
  );
}

/** The thumbnails around where a seek goes, the one it goes to outlined, its time above. */
function Filmstrip({ sheets, target, step, total, sheetUrl }: { sheets: Trickplay; target: number; step: number; total: number; sheetUrl: (path: string) => string }) {
  return (
    <div className="mb-6 flex items-end justify-center gap-4">
      {[-2, -1, 0, 1, 2].map((k) => {
        const at = target + k * step;
        const width = k === 0 ? frameWide : frameNarrow;
        const style = at >= 0 && at <= total ? thumbnailStyle(sheets, at, width, sheetUrl) : undefined;
        return (
          <div key={k} className="flex flex-col items-center gap-2" style={{ width }}>
            {k === 0 && <span className="rounded-full border border-[var(--player-glass-border)] bg-[var(--player-glass)] px-3 py-1 type-title3 font-semibold text-[var(--player-ink-primary)] tabular-nums backdrop-blur-xl">{clock(target)}</span>}
            <div
              className={`rounded-[12px] bg-[var(--player-card-placeholder)] bg-no-repeat ${k === 0 ? "shadow-level3 outline-[2.5px] outline-offset-2 outline-[var(--player-focus-surface)]" : "opacity-55"}`}
              style={{ width, height: style?.height ?? Math.round((width * 9) / 16), ...style }}
            />
          </div>
        );
      })}
    </div>
  );
}

/** The card offering the next episode, as the credits play. */
function UpNextCard({ server, next, seconds }: { server: ServerEntry; next: Item; seconds: number }) {
  const art = thumbOf(server, next, 600);
  return (
    <div
      role="status"
      className="absolute right-[5%] bottom-[7%] flex w-[420px] animate-[fade_300ms_ease-out] flex-col overflow-hidden rounded-[24px] border border-[var(--player-glass-border)] bg-[var(--player-glass)] shadow-level3 backdrop-blur-2xl"
    >
      <div className="relative aspect-video bg-[var(--player-card-placeholder)]">
        {art && <img src={art.url} alt="" className="absolute inset-0 size-full object-cover" />}
        <div
          className="absolute inset-x-0 bottom-0 px-5 pt-10 pb-3"
          style={{ background: "linear-gradient(to top, var(--player-scrim-bottom), transparent)" }}
        >
          <div className="type-footnote font-semibold tracking-wide text-[var(--player-ink-muted)] uppercase">{t("player.upNext")}</div>
          <div className="truncate type-headline font-semibold text-[var(--player-ink-primary)]">
            {[next.indexNumber > 0 ? t("item.episodeNumber", { season: next.parentIndexNumber, episode: next.indexNumber }) : "", next.name].filter(Boolean).join(" · ")}
          </div>
        </div>
      </div>
      <div className="flex items-center gap-4 px-5 py-4">
        <span className="flex h-11 items-center gap-2 rounded-full bg-[var(--player-focus-surface)] px-5 type-callout font-semibold text-[var(--player-on-focus)]">
          <Icon name="play" fill size={18} />
          {t("player.playNow")}
        </span>
        <span className="type-callout text-[var(--player-ink-secondary)] tabular-nums">{t("player.upNextIn", { count: seconds })}</span>
      </div>
    </div>
  );
}

interface ChapterTile {
  key: number;
  start: number;
  title: string;
  image?: string;
}

/** A panel's choices, by its tab. */
function Panel(
  p: TvControlsProps & {
    tab: TvTab;
    chapters: ChapterTile[];
    sheets?: Trickplay;
    sheetUrl: (path: string) => string;
    onPicked: (text: string, icon: IconName) => void;
  },
) {
  switch (p.tab) {
    case "info":
      return <InfoPanel {...p} />;
    case "episodes":
      return p.item ? <EpisodesPanel server={p.server} item={p.item} /> : null;
    case "chapters": {
      const current = p.chapters.findLast((c) => c.start <= p.time + 0.5);
      return (
        <Row>
          {p.chapters.map((c) => {
            const style = !c.image && p.sheets ? thumbnailStyle(p.sheets, c.start, 300, p.sheetUrl) : undefined;
            return (
              <Card
                key={c.key}
                current={c === current}
                onClick={() => {
                  p.seekTo(c.start);
                  p.onPicked(c.title || clock(c.start), "seekForward");
                }}
                art={c.image ? <img src={c.image} alt="" className="size-full object-cover" /> : <div className="size-full bg-no-repeat" style={style} />}
                title={c.title || clock(c.start)}
                detail={clock(c.start)}
              />
            );
          })}
        </Row>
      );
    }
    case "subtitles":
      if (p.searching) return <div className="max-w-[720px]">{p.subtitleSearch}</div>;
      return (
        <div className="flex flex-col gap-6">
          <Row>
            <Tile checked={!p.subtitlesOn} label={[t("player.subtitlesOff"), ""]} onClick={() => (p.subtitlesOff(), p.onPicked(`${t("player.subtitles")} · ${t("player.subtitlesOff")}`, "subtitles"))} />
            {p.subtitles.map((s) => (
              <Tile key={s.key} checked={s.checked} label={s.label} onClick={() => (s.onPick(), p.onPicked(`${t("player.subtitles")} · ${s.label[0]}`, "subtitles"))} />
            ))}
            {p.onSearchSubtitles && <Tile icon="search" label={[t("player.findSubtitles"), ""]} onClick={p.onSearchSubtitles} />}
          </Row>
          {p.secondary.length > 1 && (
            <Group title={t("player.secondarySubtitle")}>
              {p.secondaryBilingual && <p className="mb-3 type-callout text-[var(--player-ink-muted)]">{t("player.secondaryBilingual")}</p>}
              <Row>
                {p.secondary.map((s) => (
                  <Tile key={s.key} checked={s.checked} label={s.label} onClick={() => (s.onPick(), p.onPicked(`${t("player.secondarySubtitle")} · ${s.label[0]}`, "subtitles"))} />
                ))}
              </Row>
            </Group>
          )}
          {p.subtitlesOn && (
            <Group title={t("player.subtitleOffset")}>
              <Row>
                <Tile label={[t("player.offsetEarlier"), ""]} onClick={p.offset.earlier} compact />
                <span className="flex min-w-28 items-center justify-center type-title3 font-semibold tabular-nums">{p.offset.text}</span>
                <Tile label={[t("player.offsetLater"), ""]} onClick={p.offset.later} compact />
                {!p.offset.zero && <Tile label={[t("player.offsetReset"), ""]} onClick={p.offset.reset} compact />}
              </Row>
            </Group>
          )}
        </div>
      );
    case "audio":
      return (
        <div className="flex flex-col gap-6">
          {p.audio.length > 0 && (
            <Row>
              {p.audio.map((a) => (
                <Tile key={a.key} checked={a.checked} label={a.label} onClick={() => (a.onPick(), p.onPicked(`${t("player.audio")} · ${a.label[0]}`, "audio"))} />
              ))}
            </Row>
          )}
          <Group title={t("player.volume")}>
            <Row>
              <Tile role="switch" checked={p.volume.muted} icon={p.volume.muted ? undefined : "mute"} label={[t("player.mute"), ""]} onClick={p.volume.toggle} compact />
              <Tile label={["−", ""]} aria={t("player.volumeDown")} onClick={() => p.volume.change(-0.1)} compact />
              <span className="flex min-w-28 items-center justify-center type-title3 font-semibold tabular-nums">{Math.round(p.volume.level * 100)}%</span>
              <Tile label={["+", ""]} aria={t("player.volumeUp")} onClick={() => p.volume.change(0.1)} compact />
            </Row>
          </Group>
          {p.outputs.length > 0 && (
            <Group title={t("player.audioDevice")}>
              <Row>
                <Tile checked={p.systemOutput.checked} label={[t("player.audioDeviceSystem"), ""]} onClick={p.systemOutput.onPick} compact />
                {p.outputs.map((o) => (
                  <Tile key={o.key} checked={o.checked} label={o.label} onClick={() => (o.onPick(), p.onPicked(`${t("player.audioDevice")} · ${o.label[0]}`, "audio"))} compact />
                ))}
              </Row>
            </Group>
          )}
        </div>
      );
    case "quality":
      return (
        <Row>
          {p.quality.map((q) => (
            <Tile key={q.key} checked={q.checked} label={q.label} onClick={() => (q.onPick(), p.onPicked(`${t("player.quality")} · ${q.label[0]}`, "quality"))} />
          ))}
        </Row>
      );
    case "speed":
      return (
        <Row>
          {(p.speeds ?? []).map((r) => (
            <Tile
              key={r}
              checked={r === p.speed}
              label={[`${r}×`, r === 1 ? t("player.speedNormal") : ""]}
              onClick={() => (p.setSpeed(r), p.onPicked(`${t("player.speed")} ${r}×`, "speed"))}
              compact
            />
          ))}
        </Row>
      );
    case "more":
      return <MorePanel {...p} />;
  }
}

function InfoPanel(p: TvControlsProps) {
  const router = useRouter();
  const item = p.item;
  const vocabulary = useGenres(p.server).data;
  if (!item) return null;
  const genres = genresOf(item, vocabulary)
    .slice(0, 3)
    .map((g) => g.name);
  const facts = [yearOf(item), runtimeOf(item), item.officialRating, ...genres].filter(Boolean);
  return (
    <div className="flex gap-10">
      <div className="min-w-0 flex-1">
        <div className="truncate type-title2 font-bold text-[var(--player-ink-primary)]">{headerTitle(item)}</div>
        <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 type-callout text-[var(--player-ink-muted)]">
          {item.communityRating > 0 && (
            <span className="flex items-center gap-1.5 font-semibold text-[var(--player-ink-primary)]">
              <Icon name="rating" fill size={18} className="text-[var(--player-rating-gold)]" />
              {item.communityRating.toFixed(1)}
            </span>
          )}
          {facts.map((f) => (
            <span key={String(f)}>{f}</span>
          ))}
        </div>
        {item.overview && <p className="mt-4 line-clamp-3 max-w-[70ch] type-body text-[var(--player-ink-secondary)]">{item.overview}</p>}
        <div className="mt-6">
          <Row>
            <Tile
              icon="info"
              label={[t("item.details"), ""]}
              compact
              onClick={() => void router.navigate({ to: "/s/$serverId/item/$itemId", params: { serverId: p.server.id, itemId: item.id } })}
            />
            {p.link && (
              <>
                <Tile icon="external" label={[t("player.openExternal"), ""]} compact onClick={() => window.open(p.link, "_blank")} />
                <Tile
                  icon="copy"
                  label={[t("player.copyLink"), ""]}
                  compact
                  onClick={() => void navigator.clipboard?.writeText(p.link!).then(() => p.tell("copy", t("users.copied")))}
                />
              </>
            )}
          </Row>
        </div>
      </div>
      {p.facts && p.facts.length > 0 && (
        <div className="flex w-[34%] shrink-0 flex-col gap-4 border-l border-[var(--player-glass-border)] pl-8">
          {p.facts.map(([label, value]) => (
            <div key={label}>
              <div className="type-footnote font-semibold text-[var(--player-ink-muted)]">{label}</div>
              <div className="mt-0.5 type-callout text-[var(--player-ink-primary)]">{value}</div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function MorePanel(p: TvControlsProps) {
  const autoplay = usePrefs().autoplayNext;
  const assistant = useAssistantPanel();
  const episode = p.item?.kind === ItemKind.EPISODE;
  return (
    <div className="flex flex-col gap-6">
      {(p.playPrevious || p.playNext || episode) && (
        <Group title={t("player.playback")}>
          <Row>
            {p.playPrevious && <Tile icon="previous" label={[t("player.previous"), ""]} onClick={p.playPrevious} compact />}
            {p.playNext && <Tile icon="next" label={[p.playNext.label, ""]} onClick={p.playNext.go} compact />}
            {episode && (
              <Tile
                role="switch"
                checked={autoplay}
                label={[t("settings.autoplayNext"), autoplay ? t("player.on") : t("player.off")]}
                onClick={() => setPrefs({ autoplayNext: !prefs().autoplayNext })}
                compact
              />
            )}
          </Row>
        </Group>
      )}
      <Group title={t("player.display")}>
        <Row>
          {p.lyrics && <Tile role="switch" icon={p.lyrics.shown ? undefined : "music"} checked={p.lyrics.shown} label={[t("player.lyrics"), ""]} onClick={p.lyrics.toggle} compact />}
          {p.onSearchLyrics && <Tile icon="search" label={[t("lyrics.search"), ""]} onClick={p.onSearchLyrics} compact />}
          {p.pip && <Tile role="switch" icon={p.pip.active ? undefined : "pictureInPicture"} checked={p.pip.active} label={[t("player.pictureInPicture"), ""]} onClick={p.pip.toggle} compact />}
          <Tile
            role="switch"
            icon={p.fullScreen.active ? undefined : "fullScreen"}
            checked={p.fullScreen.active}
            label={[t("player.fullScreen"), ""]}
            onClick={p.fullScreen.toggle}
            compact
          />
          {assistant?.server && (
            <Tile
              icon="microphone"
              label={[t("assistant.title"), ""]}
              onClick={() => (assistant.press(), assistant.release())}
              compact
            />
          )}
        </Row>
      </Group>
      {p.groupChip && (
        <Group title="SyncPlay">
          <Row>{p.groupChip}</Row>
        </Group>
      )}
    </div>
  );
}

/** A series' seasons, and the episodes of the one chosen, the one playing marked. */
function EpisodesPanel({ server, item }: { server: ServerEntry; item: Item }) {
  const router = useRouter();
  const episodes = useEpisodes(server, item.seriesId).data ?? [];
  const seasons = [...new Map(episodes.map((e) => [e.parentIndexNumber, e.seasonName || t("player.season", { number: e.parentIndexNumber })])).entries()];
  const [season, setSeason] = useState(item.parentIndexNumber);
  const shown = episodes.filter((e) => e.parentIndexNumber === season);
  return (
    <div className="flex flex-col gap-5">
      {seasons.length > 1 && (
        <Row>
          {seasons.map(([n, name]) => (
            <button
              key={n}
              type="button"
              onClick={() => setSeason(n)}
              onFocus={() => setSeason(n)}
              className={`h-11 shrink-0 rounded-full px-5 type-callout font-semibold ${n === season ? "bg-[var(--player-selected-surface)] text-[var(--player-ink-primary)]" : "bg-[var(--player-tile-surface)] text-[var(--player-ink-muted)]"}`}
            >
              {name}
            </button>
          ))}
        </Row>
      )}
      <Row>
        {shown.map((e) => {
          const art = thumbOf(server, e, 600);
          const playing = e.id === item.id;
          const pos = e.userData?.position ? durationMs(e.userData.position) : 0;
          const run = e.runtime ? durationMs(e.runtime) : 0;
          return (
            <Card
              key={e.id}
              current={playing}
              onClick={() => {
                if (playing) return;
                void router.navigate({
                  to: "/s/$serverId/play/$itemId",
                  params: { serverId: server.id, itemId: e.id },
                  search: pos > 0 && !e.userData?.played ? { start: Math.round(pos) } : {},
                  replace: true,
                });
              }}
              art={art ? <img src={art.url} alt="" className="size-full object-cover" /> : <Icon name="shows" size={40} className="m-auto text-[var(--player-ink-muted)]" />}
              progress={playing ? undefined : run > 0 && pos > 0 ? pos / run : e.userData?.played ? 1 : undefined}
              badge={playing ? t("player.playing") : undefined}
              title={`${e.indexNumber > 0 ? `${e.indexNumber}. ` : ""}${e.name}`}
              detail={runtimeOf(e)}
            />
          );
        })}
      </Row>
    </div>
  );
}

/** A row of a panel, scrolling sideways, with room for focus to grow. */
function Row({ children }: { children: ReactNode }) {
  return (
    <div data-tv-row className="-m-3 flex items-stretch gap-4 overflow-x-auto p-3 [scrollbar-width:none]">
      {children}
    </div>
  );
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-3 type-callout font-semibold text-[var(--player-ink-muted)]">{title}</h3>
      {children}
    </section>
  );
}

/**
 * A choice: softly highlighted with focus, the one chosen checked and crisp,
 * the others quieter.
 */
function Tile({
  label: [name, details],
  checked,
  icon,
  onClick,
  compact,
  role = "menuitemradio",
  aria,
}: {
  label: [string, string];
  checked?: boolean;
  icon?: IconName;
  onClick: () => void;
  compact?: boolean;
  role?: string;
  /** Its name, for a tile showing only its icon. */
  aria?: string;
}) {
  return (
    <button
      type="button"
      aria-label={aria}
      role={checked === undefined ? undefined : role}
      aria-checked={checked}
      data-tv-tile
      onClick={onClick}
      className={`flex shrink-0 items-center gap-3 rounded-[18px] text-left transition-transform ${compact ? "h-16 px-6" : "h-[88px] min-w-[220px] max-w-[420px] px-6"} ${checked ? "border border-[var(--player-selected-border)] bg-[var(--player-selected-surface)] text-[var(--player-ink-primary)]" : "bg-[var(--player-tile-surface)] text-[var(--player-ink-secondary)]"}`}
    >
      {checked && <Icon name="check" size={22} className="shrink-0" />}
      {icon && <Icon name={icon} size={22} className="shrink-0" />}
      {name && (
        <span className="min-w-0">
          <span className={`block truncate type-headline ${checked ? "font-bold" : "font-medium"}`}>{name}</span>
          {details && <span className="block truncate type-footnote opacity-65">{details}</span>}
        </span>
      )}
    </button>
  );
}

/** A card with a picture: an episode, a chapter. */
function Card({
  art,
  title,
  detail,
  current,
  progress,
  badge,
  onClick,
}: {
  art: ReactNode;
  title: string;
  detail?: string;
  current?: boolean;
  progress?: number;
  badge?: string;
  onClick: () => void;
}) {
  return (
    <div role="button" tabIndex={0} data-card data-tv-card data-current={current ? "" : undefined} onClick={onClick} className="w-[300px] shrink-0 cursor-pointer">
      <div data-art className="relative flex aspect-video overflow-hidden rounded-[14px] bg-[var(--player-card-placeholder)]">
        {art}
        {badge && (
          <span className="absolute top-2.5 left-2.5 flex items-center gap-1.5 rounded-full bg-[var(--player-accent)] px-3 py-1 type-caption font-semibold text-[var(--player-on-focus)]">
            <Icon name="play" fill size={12} />
            {badge}
          </span>
        )}
        {progress !== undefined && (
          <span className="absolute inset-x-3 bottom-2.5 h-1 overflow-hidden rounded-full bg-[var(--player-track-bg)]">
            <span className="block h-full bg-[var(--player-track-played)]" style={{ width: `${Math.min(progress, 1) * 100}%` }} />
          </span>
        )}
      </div>
      <div className={`mt-2.5 truncate type-callout font-semibold ${current ? "text-[var(--player-ink-primary)]" : "text-[var(--player-ink-secondary)]"}`}>{title}</div>
      {detail && <div className="truncate type-footnote text-[var(--player-ink-muted)]">{detail}</div>}
    </div>
  );
}

/** Room kept beside an element focus moves to, beyond the scale focus gives it, in CSS pixels. */
const revealRoom = 48;

/**
 * Scrolls the panel and the element's row so that it shows whole, with room
 * beside it; the first and last of a row, and the first and last region of
 * the panel, scroll to the edge, so that their padding shows too.
 */
function reveal(el: HTMLElement, panel: HTMLElement, behavior: ScrollBehavior) {
  const row = el.closest<HTMLElement>("[data-tv-row]");
  if (row && panel.contains(row)) {
    const items = [...row.querySelectorAll<HTMLElement>(focusable)].filter(visible);
    const i = items.indexOf(el);
    const r = el.getBoundingClientRect();
    const c = row.getBoundingClientRect();
    if (i === 0) row.scrollTo({ left: 0, behavior });
    else if (i === items.length - 1) row.scrollTo({ left: row.scrollWidth, behavior });
    else if (r.left < c.left + revealRoom) row.scrollBy({ left: r.left - c.left - revealRoom, behavior });
    else if (r.right > c.right - revealRoom) row.scrollBy({ left: r.right - c.right + revealRoom, behavior });
  }
  // Vertically, the region holding it shows whole, a group with its title.
  const region = el.closest<HTMLElement>("section") ?? row ?? el;
  const all = [...panel.querySelectorAll<HTMLElement>(focusable)].filter(visible);
  const r = region.getBoundingClientRect();
  const c = panel.getBoundingClientRect();
  const pad = parseFloat(getComputedStyle(panel).paddingTop);
  if (all[0] && region.contains(all[0])) panel.scrollTo({ top: 0, behavior });
  else if (all.at(-1) && region.contains(all.at(-1)!)) panel.scrollTo({ top: panel.scrollHeight, behavior });
  else if (r.top < c.top + pad) panel.scrollBy({ top: r.top - c.top - pad, behavior });
  else if (r.bottom > c.bottom - pad) panel.scrollBy({ top: r.bottom - c.bottom + pad, behavior });
}

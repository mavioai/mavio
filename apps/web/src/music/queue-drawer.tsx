// Slide-over drawer for Up Next queue, Live Lyrics, and 10-band EQ / Crossfade (docs/music.md §6.1).
import { durationMs } from "@bufbuild/protobuf/wkt";
import { formatTrackTime, lyricLineAt, lyricSungLength, useLyrics } from "@mavio/client-ts";
import { useEffect, useRef } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs } from "../prefs.ts";
import { Artwork } from "../ui.tsx";
import { EQ_BANDS, EQ_PRESETS } from "./audio-engine.ts";
import { isOnlineTrackId, useMusicClock, useMusicPlayer } from "./music-context.tsx";

export function QueueDrawer() {
  const {
    server,
    queue,
    index,
    current,
    drawerTab,
    loudnessNorm,
    crossfadeSec,
    eqPreset,
    eqGains,
    coverUrlFor,
    setDrawerTab,
    jumpTo,
    seek,
    removeAt,
    moveItem,
    clearQueue,
    setLoudnessNorm,
    setCrossfadeSec,
    selectEqPreset,
    setEqBand,
  } = useMusicPlayer();
  const { positionMs } = useMusicClock();

  if (!server || !current || drawerTab === "none") return null;

  return (
    <aside className="fixed top-0 right-0 bottom-[78px] z-40 flex w-96 max-w-full flex-col border-l border-border bg-surface-overlay/95 shadow-level3 backdrop-blur-xl">
      <div className="flex items-center justify-between border-b border-border px-4 py-3">
        <div className="flex gap-1 rounded-lg bg-fill p-0.5">
          {(["queue", "lyrics", "eq"] as const).map((tab) => (
            <button
              key={tab}
              type="button"
              onClick={() => setDrawerTab(tab)}
              className={`rounded-md px-3 py-1 type-footnote font-semibold transition-colors ${
                drawerTab === tab ? "bg-surface-overlay text-on-background shadow-level1" : "text-text-secondary hover:text-on-background"
              }`}
            >
              {tab === "queue" ? t("music.queue") : tab === "lyrics" ? t("music.lyrics") : "EQ"}
            </button>
          ))}
        </div>
        <button
          type="button"
          onClick={() => setDrawerTab("none")}
          aria-label={t("action.close")}
          className="flex size-8 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background"
        >
          <Icon name="close" size={16} />
        </button>
      </div>

      {drawerTab === "queue" && (
        <div className="flex min-h-0 flex-1 flex-col">
          <div className="flex items-center justify-between px-4 py-2 type-footnote text-text-secondary">
            <span>{queue.length} tracks</span>
            <button type="button" onClick={clearQueue} className="text-danger hover:underline">
              Clear
            </button>
          </div>
          <ol className="flex-1 overflow-y-auto px-2 pb-4">
            {queue.map((item, i) => {
              const active = i === index;
              const imgUrl = coverUrlFor(item, 80);
              return (
                <li
                  key={`${item.id}-${i}`}
                  className={`group flex items-center gap-2.5 rounded-lg px-2 py-1.5 ${
                    active ? "bg-fill-selected font-semibold text-accent-text" : "hover:bg-fill"
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => jumpTo(i)}
                    className="flex min-w-0 flex-1 items-center gap-2.5 text-left"
                  >
                    <Artwork src={imgUrl} alt={item.name} icon="music" className="size-9 shrink-0 rounded" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate type-callout">{item.name}</div>
                      <div className="truncate type-caption text-text-secondary">
                        {(item.artists.length ? item.artists : item.albumArtists).join(", ")}
                      </div>
                    </div>
                  </button>
                  <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100">
                    {i > 0 && (
                      <button
                        type="button"
                        onClick={() => moveItem(i, i - 1)}
                        aria-label="Move up"
                        className="rounded px-1.5 py-0.5 text-xs text-text-secondary hover:bg-fill-selected"
                      >
                        ↑
                      </button>
                    )}
                    {i < queue.length - 1 && (
                      <button
                        type="button"
                        onClick={() => moveItem(i, i + 1)}
                        aria-label="Move down"
                        className="rounded px-1.5 py-0.5 text-xs text-text-secondary hover:bg-fill-selected"
                      >
                        ↓
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => removeAt(i)}
                      aria-label="Remove"
                      className="rounded p-1 text-text-secondary hover:text-danger"
                    >
                      <Icon name="close" size={12} />
                    </button>
                  </div>
                  <span className="type-caption text-text-tertiary tabular-nums">
                    {item.runtime ? formatTrackTime(durationMs(item.runtime)) : ""}
                  </span>
                </li>
              );
            })}
          </ol>
        </div>
      )}

      {drawerTab === "lyrics" && <DrawerLyrics positionMs={positionMs} onSeek={seek} />}

      {drawerTab === "eq" && (
        <div className="flex flex-1 flex-col gap-5 overflow-y-auto p-4">
          <div className="flex flex-col gap-2">
            <label className="flex items-center justify-between type-callout">
              <span>{t("music.loudnessNorm")}</span>
              <input
                type="checkbox"
                checked={loudnessNorm}
                onChange={(e) => setLoudnessNorm(e.target.checked)}
                className="size-4 accent-accent"
              />
            </label>
            <label className="flex flex-col gap-1 type-callout">
              <div className="flex justify-between">
                <span>{t("music.crossfade")}</span>
                <span className="text-text-secondary tabular-nums">{crossfadeSec}s</span>
              </div>
              <input
                type="range"
                min={0}
                max={12}
                step={0.5}
                value={crossfadeSec}
                onChange={(e) => setCrossfadeSec(Number(e.target.value))}
                className="w-full accent-accent"
              />
            </label>
          </div>

          <div className="flex flex-col gap-2">
            <div className="type-footnote font-semibold text-text-secondary">Presets</div>
            <div className="flex flex-wrap gap-1.5">
              {Object.entries(EQ_PRESETS).map(([key, preset]) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => selectEqPreset(key)}
                  className={`rounded-full px-3 py-1 type-caption font-semibold transition-colors ${
                    eqPreset === key ? "bg-accent text-on-accent" : "bg-fill text-on-background hover:bg-fill-selected"
                  }`}
                >
                  {preset.label}
                </button>
              ))}
            </div>
          </div>

          <div className="flex flex-col gap-2">
            <div className="type-footnote font-semibold text-text-secondary">10-Band Equalizer (dB)</div>
            <div className="grid grid-cols-5 gap-3 pt-1">
              {EQ_BANDS.map((freq, idx) => (
                <div key={freq} className="flex flex-col items-center gap-1">
                  <span className="text-[10px] text-text-tertiary tabular-nums">
                    {(eqGains[idx] ?? 0) > 0 ? `+${eqGains[idx]}` : eqGains[idx]}
                  </span>
                  <input
                    type="range"
                    min={-12}
                    max={12}
                    step={0.5}
                    value={eqGains[idx] ?? 0}
                    onChange={(e) => setEqBand(idx, Number(e.target.value))}
                    aria-label={`${freq} Hz`}
                    className="h-20 cursor-pointer accent-accent [writing-mode:vertical-lr] [direction:rtl]"
                  />
                  <span className="text-[10px] text-text-secondary">
                    {freq >= 1000 ? `${freq / 1000}k` : freq}
                  </span>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </aside>
  );
}

export type LyricStageStyle = "flow" | "steps" | "tilt";

/** Shared live karaoke lyrics view (supports Flow / Steps / Tilt stage styles, word cues, translations, and romanization). */
export function DrawerLyrics({
  positionMs,
  onSeek,
  large = false,
  stageStyle = "flow",
}: {
  positionMs: number;
  onSeek: (ms: number) => void;
  large?: boolean;
  stageStyle?: LyricStageStyle;
}) {
  const { server, current, onlineMeta, resolving } = useMusicPlayer();
  const mp = usePrefs().music;
  const isOnline = isOnlineTrackId(current?.id);
  const q = useLyrics(server!, current?.id ?? "", !!server && !!current && !isOnline);
  const activeRef = useRef<HTMLButtonElement>(null);

  const lyricsData = isOnline && current ? onlineMeta[current.id]?.lyrics : q.data;
  const lines = lyricsData?.lines ?? [];
  const activeIdx = lyricsData?.synced ? lyricLineAt(lines, positionMs) : -1;

  useEffect(() => {
    activeRef.current?.scrollIntoView({ behavior: "smooth", block: "center" });
  }, [activeIdx]);

  if (isOnline ? resolving && !lyricsData : q.isPending) {
    return <div className="flex flex-1 items-center justify-center p-6 type-callout opacity-70">…</div>;
  }
  if (!lyricsData || lines.length === 0) {
    return <div className="flex flex-1 items-center justify-center p-6 text-center type-callout opacity-70">{t("music.noLyrics")}</div>;
  }

  const sizeClass = large
    ? mp.lyricsSize === "small"
      ? "text-base leading-snug"
      : mp.lyricsSize === "large"
        ? "text-2xl leading-snug"
        : "text-xl leading-snug"
    : mp.lyricsSize === "small"
      ? "type-footnote"
      : mp.lyricsSize === "large"
        ? "text-lg leading-snug"
        : "type-body";

  return (
    <div className={`flex-1 overflow-y-auto px-5 py-6 ${stageStyle === "tilt" ? "space-y-5" : "space-y-3"}`}>
      {lines.map((line, i) => {
        const isActive = i === activeIdx;
        const startMs = line.start ? durationMs(line.start) : undefined;
        const sungLen = isActive ? lyricSungLength(line, positionMs) : 0;
        const hasCues = mp.karaokeHighlight && isActive && line.cues.length > 0;
        const ext = line as { translation?: string; romanization?: string };
        const stageTransform =
          stageStyle === "steps"
            ? isActive
              ? "translate-x-2 scale-[1.03]"
              : i % 2 === 1
                ? "translate-x-4"
                : ""
            : stageStyle === "tilt"
              ? isActive
                ? "-rotate-1 scale-[1.06] tracking-tight"
                : "opacity-35"
              : isActive
                ? "scale-[1.01]"
                : "";
        return (
          <button
            key={i}
            ref={isActive ? activeRef : undefined}
            type="button"
            disabled={startMs === undefined}
            onClick={() => startMs !== undefined && onSeek(startMs)}
            className={`block w-full origin-left text-left transition-all duration-300 ${sizeClass} ${stageTransform} ${
              isActive
                ? "font-bold opacity-100"
                : i < activeIdx
                  ? "opacity-45 hover:opacity-80"
                  : "opacity-65 hover:opacity-95"
            }`}
          >
            <div>
              {hasCues ? (
                <>
                  <span className="opacity-100">{line.text.slice(0, sungLen)}</span>
                  <span className="opacity-45">{line.text.slice(sungLen)}</span>
                </>
              ) : (
                line.text || "♪"
              )}
            </div>
            {mp.showTranslation && ext.translation && (
              <div className={`${large ? "mt-1 text-sm" : "mt-0.5 text-xs"} font-normal opacity-75`}>
                {ext.translation}
              </div>
            )}
            {mp.showRomanization && ext.romanization && (
              <div className={`${large ? "text-xs" : "text-[11px]"} font-normal opacity-55`}>
                {ext.romanization}
              </div>
            )}
          </button>
        );
      })}
    </div>
  );
}

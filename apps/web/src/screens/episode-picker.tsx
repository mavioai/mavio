// Per-episode selector for series requests: supports 1000+ episode seasons
// (such as Detective Conan) via a 10-column chunked episode matrix, Shift+click
// and drag-to-select gestures, printer-style range syntax ("1-20, 345, 1200-"),
// title/overview keyword search, and one-click presets (Latest N, By Year).
import { type ServerEntry, useSeason } from "@mavio/client-ts";
import { MediaStatus, type SeasonEpisode } from "@mavio/proto/mavio/acquisition/v1/discover_pb";
import { useEffect, useMemo, useRef, useState } from "react";

import { Icon } from "../icon.tsx";
import { discoverLanguage, t } from "../i18n.ts";
import { Spinner } from "../ui.tsx";
import { input } from "../controls/styles.ts";

const CHUNK_SIZE = 100;

/** Formats sorted episode numbers into compact ranges, e.g. "E1–20, E345, E1266–1283". */
export function formatEpisodeRanges(episodes: Iterable<number>, maxSegments = 6): string {
  const nums = [...new Set(episodes)].filter((n) => n > 0).sort((a, b) => a - b);
  if (nums.length === 0) return "";
  const segs: string[] = [];
  let start = nums[0];
  let prev = nums[0];
  for (let i = 1; i < nums.length; i++) {
    const cur = nums[i];
    if (cur === prev + 1) {
      prev = cur;
    } else {
      segs.push(start === prev ? `E${start}` : `E${start}–${prev}`);
      start = cur;
      prev = cur;
    }
  }
  segs.push(start === prev ? `E${start}` : `E${start}–${prev}`);
  if (segs.length <= maxSegments) return segs.join(", ");
  return `${segs.slice(0, maxSegments).join(", ")} … (+${segs.length - maxSegments})`;
}

/**
 * Parses printer-style episode range expressions such as:
 * "1-20, 345, 1001-1050", "1200-", "E1~10 !5".
 * Returns null when the input is not a range expression (so callers treat it as text search).
 */
export function parseEpisodeRangeExpr(raw: string, maxEpisode: number, latestAired: number): { add: number[]; remove: number[] } | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  const tokens = trimmed.split(/[,，;\s]+/).filter(Boolean);
  if (tokens.length === 0) return null;
  const add = new Set<number>();
  const remove = new Set<number>();
  const upperDefault = latestAired > 0 ? latestAired : maxEpisode;
  for (const tok of tokens) {
    const m = /^(!)?[Ee]?(\d+)(?:[-–~][Ee]?(\d*))?$/.exec(tok);
    if (!m) return null;
    const neg = !!m[1];
    const start = Number(m[2]);
    const hasDash = tok.includes("-") || tok.includes("–") || tok.includes("~");
    const end = hasDash ? (m[3] ? Number(m[3]) : upperDefault) : start;
    if (start <= 0 || end <= 0 || start > maxEpisode) continue;
    const lo = Math.max(1, Math.min(start, end));
    const hi = Math.min(maxEpisode, Math.max(start, end));
    const target = neg ? remove : add;
    for (let n = lo; n <= hi; n++) target.add(n);
  }
  if (add.size === 0 && remove.size === 0) return null;
  for (const n of remove) add.delete(n);
  return { add: [...add].sort((a, b) => a - b), remove: [...remove].sort((a, b) => a - b) };
}

function todayISO(): string {
  const d = new Date();
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function isLockedStatus(status: MediaStatus): boolean {
  return status === MediaStatus.AVAILABLE || status === MediaStatus.WANTED || status === MediaStatus.REQUESTED;
}

export function EpisodePicker({
  server,
  tmdbId,
  seasonNumber,
  selected,
  editableEpisodes,
  onChange,
}: {
  server: ServerEntry;
  tmdbId: number;
  seasonNumber: number;
  selected: Set<number>;
  /** Episodes owned by a pending request being edited (remain toggleable even if marked REQUESTED). */
  editableEpisodes?: Set<number>;
  onChange: (next: Set<number>) => void;
}) {
  const q = useSeason(server, tmdbId, seasonNumber, discoverLanguage);
  const [query, setQuery] = useState("");
  const [view, setView] = useState<"grid" | "list">("grid");
  const [chunk, setChunk] = useState(0);
  const [hovered, setHovered] = useState<SeasonEpisode | null>(null);
  const lastClickedRef = useRef<number | null>(null);
  const dragModeRef = useRef<"add" | "remove" | null>(null);
  const selectedRef = useRef(selected);
  selectedRef.current = selected;

  useEffect(() => {
    const stop = () => {
      dragModeRef.current = null;
    };
    window.addEventListener("pointerup", stop);
    window.addEventListener("pointercancel", stop);
    return () => {
      window.removeEventListener("pointerup", stop);
      window.removeEventListener("pointercancel", stop);
    };
  }, []);

  const episodes = q.data ?? [];
  const today = useMemo(() => todayISO(), []);

  const { maxEpisode, latestAired, airedSelectable, allSelectable, lockedSet, unairedSet, years } = useMemo(() => {
    let maxEp = 0;
    let lastAired = 0;
    const aired: number[] = [];
    const all: number[] = [];
    const locked = new Set<number>();
    const unaired = new Set<number>();
    const yearMap = new Map<string, number[]>();

    for (const e of episodes) {
      if (e.episodeNumber > maxEp) maxEp = e.episodeNumber;
      const isUnaired = !e.airDate || e.airDate > today;
      if (isUnaired) unaired.add(e.episodeNumber);
      else if (e.episodeNumber > lastAired) lastAired = e.episodeNumber;

      const isLocked = isLockedStatus(e.status) && !editableEpisodes?.has(e.episodeNumber);
      if (isLocked) {
        locked.add(e.episodeNumber);
      } else {
        all.push(e.episodeNumber);
        if (!isUnaired) aired.push(e.episodeNumber);
      }
      if (e.airDate && e.airDate.length >= 4) {
        const y = e.airDate.slice(0, 4);
        let list = yearMap.get(y);
        if (!list) {
          list = [];
          yearMap.set(y, list);
        }
        list.push(e.episodeNumber);
      }
    }
    const sortedYears = [...yearMap.entries()].sort((a, b) => b[0].localeCompare(a[0]));
    return {
      maxEpisode: maxEp,
      latestAired: lastAired,
      airedSelectable: aired,
      allSelectable: all,
      lockedSet: locked,
      unairedSet: unaired,
      years: sortedYears,
    };
  }, [episodes, today, editableEpisodes]);

  const chunks = useMemo(() => {
    if (episodes.length <= CHUNK_SIZE) return [{ start: 0, end: episodes.length, label: "" }];
    const out: { start: number; end: number; label: string }[] = [];
    for (let i = 0; i < episodes.length; i += CHUNK_SIZE) {
      const slice = episodes.slice(i, i + CHUNK_SIZE);
      const first = slice[0]?.episodeNumber ?? i + 1;
      const last = slice.at(-1)?.episodeNumber ?? i + slice.length;
      out.push({ start: i, end: Math.min(i + CHUNK_SIZE, episodes.length), label: `${first}–${last}` });
    }
    return out;
  }, [episodes]);

  // Default to the last chunk for very long seasons (> 200 episodes) when nothing is selected yet,
  // or keep chunk in bounds when episodes change.
  const initializedChunk = useRef(false);
  useEffect(() => {
    if (episodes.length === 0) return;
    if (!initializedChunk.current) {
      initializedChunk.current = true;
      if (selected.size > 0) {
        const firstSel = Math.min(...selected);
        const idx = chunks.findIndex((c) => {
          const ep = episodes[c.start]?.episodeNumber ?? 0;
          const endEp = episodes[c.end - 1]?.episodeNumber ?? 0;
          return firstSel >= ep && firstSel <= endEp;
        });
        if (idx >= 0) setChunk(idx);
      } else if (episodes.length > 200) {
        setChunk(chunks.length - 1);
      }
    } else if (chunk >= chunks.length) {
      setChunk(Math.max(0, chunks.length - 1));
    }
  }, [episodes, chunks, chunk, selected]);

  const parsedRange = useMemo(() => parseEpisodeRangeExpr(query, maxEpisode, latestAired), [query, maxEpisode, latestAired]);
  const isTextSearch = query.trim().length > 0 && parsedRange === null;

  const filteredEpisodes = useMemo(() => {
    if (!isTextSearch) return episodes;
    const needle = query.trim().toLowerCase();
    return episodes.filter(
      (e) =>
        e.name.toLowerCase().includes(needle) ||
        e.overview.toLowerCase().includes(needle) ||
        String(e.episodeNumber).includes(needle),
    );
  }, [episodes, isTextSearch, query]);

  const activeView = isTextSearch ? "list" : view;

  const visibleEpisodes = useMemo(() => {
    if (isTextSearch) return filteredEpisodes.slice(0, 200);
    const cur = chunks[chunk] ?? chunks[0];
    if (!cur) return [];
    return episodes.slice(cur.start, cur.end);
  }, [isTextSearch, filteredEpisodes, chunks, chunk, episodes]);

  const applyRange = () => {
    if (!parsedRange) return;
    const next = new Set(selected);
    for (const n of parsedRange.add) {
      if (!lockedSet.has(n)) next.add(n);
    }
    for (const n of parsedRange.remove) next.delete(n);
    onChange(next);
    setQuery("");
  };

  const selectLatest = (count: number) => {
    const pool = airedSelectable.length > 0 ? airedSelectable : allSelectable;
    const next = new Set(selected);
    for (const n of pool.slice(-count)) next.add(n);
    onChange(next);
  };

  const selectFirst = (count: number) => {
    const next = new Set(selected);
    for (const n of allSelectable.slice(0, count)) next.add(n);
    onChange(next);
  };

  const selectYear = (year: string) => {
    const found = years.find(([y]) => y === year);
    if (!found) return;
    const next = new Set(selected);
    for (const n of found[1]) {
      if (!lockedSet.has(n)) next.add(n);
    }
    onChange(next);
  };

  const selectMatches = () => {
    const next = new Set(selected);
    for (const e of filteredEpisodes) {
      if (!lockedSet.has(e.episodeNumber)) next.add(e.episodeNumber);
    }
    onChange(next);
  };

  const toggleEpisode = (num: number, shiftKey: boolean) => {
    if (lockedSet.has(num)) return;
    const next = new Set(selected);
    const willAdd = !next.has(num);
    if (shiftKey && lastClickedRef.current !== null) {
      const lo = Math.min(lastClickedRef.current, num);
      const hi = Math.max(lastClickedRef.current, num);
      for (const e of episodes) {
        if (e.episodeNumber >= lo && e.episodeNumber <= hi && !lockedSet.has(e.episodeNumber)) {
          if (willAdd) next.add(e.episodeNumber);
          else next.delete(e.episodeNumber);
        }
      }
    } else if (willAdd) {
      next.add(num);
    } else {
      next.delete(num);
    }
    lastClickedRef.current = num;
    onChange(next);
  };

  const onCellPointerDown = (e: React.PointerEvent, num: number) => {
    if (lockedSet.has(num) || e.button !== 0) return;
    if (e.shiftKey) {
      e.preventDefault();
      toggleEpisode(num, true);
      return;
    }
    const willAdd = !selected.has(num);
    dragModeRef.current = willAdd ? "add" : "remove";
    lastClickedRef.current = num;
    const next = new Set(selected);
    if (willAdd) next.add(num);
    else next.delete(num);
    onChange(next);
  };

  const onCellPointerEnter = (num: number) => {
    if (!dragModeRef.current || lockedSet.has(num)) return;
    const cur = selectedRef.current;
    const has = cur.has(num);
    if (dragModeRef.current === "add" && !has) {
      const next = new Set(cur);
      next.add(num);
      onChange(next);
    } else if (dragModeRef.current === "remove" && has) {
      const next = new Set(cur);
      next.delete(num);
      onChange(next);
    }
  };

  if (q.isPending) {
    return (
      <div className="flex items-center justify-center py-12">
        <Spinner size={24} />
      </div>
    );
  }
  if (q.isError || episodes.length === 0) {
    return <p className="py-6 text-center type-callout text-text-secondary">{q.isError ? t("state.error") : t("discover.noEpisodes")}</p>;
  }

  const rangeAddCount = parsedRange ? parsedRange.add.filter((n) => !lockedSet.has(n)).length : 0;
  const matchSelectableCount = isTextSearch ? filteredEpisodes.filter((e) => !lockedSet.has(e.episodeNumber)).length : 0;
  const pill = "rounded-full border border-border bg-surface-raised px-2.5 py-1 type-footnote font-medium hover:bg-fill transition-colors";

  return (
    <div className="flex min-h-0 flex-col gap-3">
      {/* Omnibox: range syntax OR title/overview keyword search + view toggle */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative flex min-w-0 flex-1 items-center">
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && parsedRange) {
                e.preventDefault();
                applyRange();
              }
            }}
            placeholder={t("discover.episodeSearchPlaceholder")}
            className={`${input} w-full pr-24`}
          />
          {parsedRange && (
            <button
              type="button"
              onClick={applyRange}
              className="absolute right-1.5 rounded-md bg-accent px-2.5 py-1 type-caption font-semibold text-white hover:opacity-90"
            >
              {t("discover.applyRange", { count: rangeAddCount })}
            </button>
          )}
          {isTextSearch && matchSelectableCount > 0 && (
            <button
              type="button"
              onClick={selectMatches}
              className="absolute right-1.5 rounded-md bg-accent px-2.5 py-1 type-caption font-semibold text-white hover:opacity-90"
            >
              {t("discover.selectMatches", { count: matchSelectableCount })}
            </button>
          )}
        </div>
        {!isTextSearch && (
          <div className="inline-flex rounded-lg border border-border bg-surface p-0.5">
            <button
              type="button"
              onClick={() => setView("grid")}
              className={`rounded-md px-2.5 py-1 type-footnote font-medium ${activeView === "grid" ? "bg-surface-raised text-text shadow-sm" : "text-text-secondary"}`}
            >
              {t("discover.viewGrid")}
            </button>
            <button
              type="button"
              onClick={() => setView("list")}
              className={`rounded-md px-2.5 py-1 type-footnote font-medium ${activeView === "list" ? "bg-surface-raised text-text shadow-sm" : "text-text-secondary"}`}
            >
              {t("discover.viewList")}
            </button>
          </div>
        )}
      </div>

      {/* One-click intent presets */}
      <div className="flex flex-wrap items-center gap-1.5">
        {episodes.length >= 10 && (
          <button type="button" onClick={() => selectLatest(10)} className={pill}>
            {t("discover.presetLatest", { count: 10 })}
          </button>
        )}
        {episodes.length >= 25 && (
          <button type="button" onClick={() => selectLatest(20)} className={pill}>
            {t("discover.presetLatest", { count: 20 })}
          </button>
        )}
        {episodes.length >= 60 && (
          <button type="button" onClick={() => selectLatest(50)} className={pill}>
            {t("discover.presetLatest", { count: 50 })}
          </button>
        )}
        {episodes.length >= 30 && (
          <button type="button" onClick={() => selectFirst(20)} className={pill}>
            {t("discover.presetFirst", { count: 20 })}
          </button>
        )}
        {years.length >= 2 && (
          <select
            aria-label={t("discover.presetYear")}
            value=""
            onChange={(e) => {
              if (e.target.value) selectYear(e.target.value);
            }}
            className={`${pill} cursor-pointer pr-6`}
          >
            <option value="">{t("discover.presetYear")} ▾</option>
            {years.map(([y, list]) => (
              <option key={y} value={y}>
                {y} ({list.length})
              </option>
            ))}
          </select>
        )}
        {episodes.length <= 100 && airedSelectable.length > 0 && (
          <button type="button" onClick={() => onChange(new Set(airedSelectable))} className={pill}>
            {t("discover.presetAllAired")}
          </button>
        )}
        {selected.size > 0 && (
          <button type="button" onClick={() => onChange(new Set())} className={`${pill} text-danger`}>
            {t("discover.presetClear")}
          </button>
        )}
      </div>

      {/* Chunk jump bar for long seasons (> 100 episodes) */}
      {!isTextSearch && chunks.length > 1 && (
        <div className="flex gap-1 overflow-x-auto pb-1">
          {chunks.map((c, idx) => {
            let chunkSel = 0;
            for (let i = c.start; i < c.end; i++) {
              if (selected.has(episodes[i].episodeNumber)) chunkSel++;
            }
            const active = idx === chunk;
            return (
              <button
                key={c.label}
                type="button"
                onClick={() => setChunk(idx)}
                className={`shrink-0 rounded-lg px-2.5 py-1 type-caption font-medium transition-colors ${
                  active ? "bg-accent text-white" : "bg-fill/70 text-text-secondary hover:bg-fill hover:text-text"
                }`}
              >
                {c.label}
                {chunkSel > 0 && <span className={`ml-1 rounded-full px-1 text-[10px] ${active ? "bg-white/25 text-white" : "bg-accent/15 text-accent"}`}>{chunkSel}</span>}
              </button>
            );
          })}
        </div>
      )}

      {/* Main viewport: 10-column matrix OR detailed list */}
      {activeView === "grid" ? (
        <div className="flex min-h-0 flex-col gap-2">
          <div className="grid max-h-[300px] select-none grid-cols-5 gap-1.5 overflow-y-auto pr-1 sm:grid-cols-10">
            {visibleEpisodes.map((e) => {
              const num = e.episodeNumber;
              const isLocked = lockedSet.has(num);
              const isSel = selected.has(num);
              const isUnaired = unairedSet.has(num);
              let cls = "border-border bg-surface-raised text-text hover:border-accent/60 hover:bg-fill";
              if (e.status === MediaStatus.AVAILABLE) {
                cls = "border-emerald-500/30 bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 cursor-not-allowed";
              } else if (isLocked) {
                cls = "border-amber-500/30 bg-amber-500/15 text-amber-700 dark:text-amber-300 cursor-not-allowed";
              } else if (isSel) {
                cls = "border-accent bg-accent text-white font-semibold shadow-sm";
              } else if (isUnaired) {
                cls = "border-dashed border-border/80 bg-surface text-text-tertiary hover:border-accent/50";
              }
              return (
                <button
                  key={num}
                  type="button"
                  disabled={isLocked}
                  title={`E${num}${e.name ? ` · ${e.name}` : ""}${e.airDate ? ` (${e.airDate})` : ""}`}
                  onPointerDown={(ev) => onCellPointerDown(ev, num)}
                  onPointerEnter={() => {
                    setHovered(e);
                    onCellPointerEnter(num);
                  }}
                  onFocus={() => setHovered(e)}
                  className={`flex h-9 items-center justify-center rounded-lg border type-footnote tabular-nums transition-colors ${cls}`}
                >
                  {num}
                </button>
              );
            })}
          </div>

          {/* Fixed-height hover preview bar (zero layout shift) */}
          <div className="flex min-h-[44px] items-center justify-between gap-2 rounded-lg border border-border/60 bg-surface px-3 py-1.5">
            {hovered ? (
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="shrink-0 type-footnote font-semibold tabular-nums">E{hovered.episodeNumber}</span>
                  <span className="min-w-0 truncate type-footnote font-medium">{hovered.name || "—"}</span>
                  {hovered.airDate && <span className="shrink-0 type-caption text-text-tertiary">{hovered.airDate}</span>}
                </div>
                {hovered.overview && <p className="truncate type-caption text-text-secondary">{hovered.overview}</p>}
              </div>
            ) : (
              <span className="type-caption text-text-tertiary">{t("discover.shiftHint")}</span>
            )}
          </div>
        </div>
      ) : (
        <div className="max-h-[340px] divide-y divide-border overflow-y-auto rounded-lg border border-border">
          {visibleEpisodes.length === 0 ? (
            <p className="py-8 text-center type-callout text-text-secondary">{t("discover.noMatchingEpisodes")}</p>
          ) : (
            visibleEpisodes.map((e) => {
              const num = e.episodeNumber;
              const isLocked = lockedSet.has(num);
              const isSel = selected.has(num);
              return (
                <button
                  key={num}
                  type="button"
                  disabled={isLocked}
                  onClick={(ev) => toggleEpisode(num, ev.shiftKey)}
                  className={`flex w-full items-start gap-3 px-3 py-2.5 text-left transition-colors ${
                    isLocked ? "cursor-not-allowed opacity-60" : isSel ? "bg-accent/10" : "hover:bg-fill/60"
                  }`}
                >
                  <span
                    className={`mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded border ${
                      isSel ? "border-accent bg-accent text-white" : "border-border bg-surface"
                    }`}
                  >
                    {isSel && <Icon name="check" size={12} />}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                      <span className="type-footnote font-semibold tabular-nums">E{num}</span>
                      <span className="min-w-0 truncate type-callout font-medium">{e.name || "—"}</span>
                      {e.airDate && <span className="type-caption text-text-tertiary">{e.airDate}</span>}
                      {e.status === MediaStatus.AVAILABLE && (
                        <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 type-caption text-emerald-700 dark:text-emerald-300">
                          {t("discover.legendAvailable")}
                        </span>
                      )}
                      {isLocked && e.status !== MediaStatus.AVAILABLE && (
                        <span className="rounded-full bg-amber-500/15 px-2 py-0.5 type-caption text-amber-700 dark:text-amber-300">
                          {t("discover.legendRequested")}
                        </span>
                      )}
                    </div>
                    {e.overview && <p className="mt-0.5 line-clamp-1 type-caption text-text-secondary">{e.overview}</p>}
                  </div>
                </button>
              );
            })
          )}
        </div>
      )}

      {/* Legend + compact range summary */}
      <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
        <div className="flex flex-wrap items-center gap-3 type-caption text-text-secondary">
          <span className="inline-flex items-center gap-1">
            <span className="h-2.5 w-2.5 rounded-sm bg-emerald-500/40" />
            {t("discover.legendAvailable")}
          </span>
          <span className="inline-flex items-center gap-1">
            <span className="h-2.5 w-2.5 rounded-sm bg-amber-500/40" />
            {t("discover.legendRequested")}
          </span>
          <span className="inline-flex items-center gap-1">
            <span className="h-2.5 w-2.5 rounded-sm bg-accent" />
            {t("discover.legendSelected")}
          </span>
          <span className="inline-flex items-center gap-1">
            <span className="h-2.5 w-2.5 rounded-sm border border-dashed border-border" />
            {t("discover.legendUnaired")}
          </span>
        </div>
        {selected.size > 0 && (
          <span className="type-caption font-medium text-accent">
            {t("discover.selectedSummary", { count: selected.size, ranges: formatEpisodeRanges(selected) })}
          </span>
        )}
      </div>
    </div>
  );
}

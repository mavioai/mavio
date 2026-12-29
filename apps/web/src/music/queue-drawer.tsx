// Floating Liquid Glass Up Next / Queue panel anchored neatly above the bottom
// player bar with rounded corners and breathing room (no Lyrics or EQ tabs).
import { durationMs } from "@bufbuild/protobuf/wkt";
import { formatTrackTime, useServersStore } from "@mavio/client-ts";
import { type Item, ItemService } from "@mavio/proto/mavio/library/v1/item_pb";
import { type JamSession, MusicJamService, type OnlineMusicTrack } from "@mavio/proto/mavio/music/v1/music_pb";
import { useLocation } from "@tanstack/react-router";
import { useCallback, useEffect, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs, useWidthClass } from "../prefs.ts";
import { isTabPlace } from "../shell/places.ts";
import { Artwork } from "../ui.tsx";
import { isOnlineTrackId, useMusicPlayer } from "./music-context.tsx";

export function QueueDrawer() {
  const {
    server,
    queue,
    index,
    current,
    onlineMeta,
    activeStation,
    playing,
    viewMode,
    drawerTab,
    coverUrlFor,
    getLivePositionMs,
    playMixedTracks,
    setDrawerTab,
    jumpTo,
    togglePlay,
    seek,
    removeAt,
    moveItem,
    clearQueue,
  } = useMusicPlayer();
  const prefs = usePrefs();
  const servers = useServersStore();
  const width = useWidthClass();
  const { pathname } = useLocation();
  const panelRef = useRef<HTMLElement>(null);
  const activeRowRef = useRef<HTMLLIElement>(null);
  const [jamOpen, setJamOpen] = useState(false);
  const [jam, setJam] = useState<JamSession | null>(null);
  const [joinCode, setJoinCode] = useState("");
  const [jamBusy, setJamBusy] = useState(false);
  const lastJamStampRef = useRef<string>("");
  const lastJamQueueSigRef = useRef<string>("");

  const hydrateJamQueue = useCallback(
    async (sess: JamSession) => {
      if (!server || sess.queue.length === 0) return;
      const sig = sess.queue.map((e) => e.id).join(",");
      if (sig === lastJamQueueSigRef.current) return;
      lastJamQueueSigRef.current = sig;

      const resolved: Array<{ item?: Item; onlineTrack?: OnlineMusicTrack }> = [];
      for (const e of sess.queue) {
        if (e.itemId) {
          try {
            const r = await servers.client(ItemService, server).getItem({ id: e.itemId });
            if (r.item) {
              resolved.push({ item: r.item });
              continue;
            }
          } catch {
            // fall through to onlineTrack if present
          }
        }
        if (e.onlineTrack) {
          resolved.push({ onlineTrack: e.onlineTrack });
        }
      }
      if (resolved.length > 0) {
        const targetIdx = Math.min(Math.max(0, sess.currentIndex), resolved.length - 1);
        playMixedTracks(server, resolved, targetIdx);
        if (sess.positionMs > 1500n) {
          window.setTimeout(() => seek(Number(sess.positionMs)), 400);
        }
      }
    },
    [playMixedTracks, seek, server, servers],
  );

  const startJam = async () => {
    if (!server) return;
    setJamBusy(true);
    try {
      const initialQueue = queue
        .slice(0, 50)
        .map((it) => {
          if (!isOnlineTrackId(it.id)) return { itemId: it.id };
          const meta = onlineMeta[it.id];
          return meta?.track ? { itemId: "", onlineTrack: meta.track } : null;
        })
        .filter((x): x is NonNullable<typeof x> => x !== null);
      const res = await servers.client(MusicJamService, server).createJamSession({
        name: "Music Jam",
        initialQueue,
      });
      if (res.session) {
        lastJamQueueSigRef.current = res.session.queue.map((e) => e.id).join(",");
        lastJamStampRef.current = `${res.session.updatedAt?.seconds ?? 0n}:${res.session.updatedAt?.nanos ?? 0}`;
        setJam(res.session);
        void servers
          .client(MusicJamService, server)
          .updateJamPlayback({
            code: res.session.code,
            currentIndex: Math.max(0, index),
            playing,
            positionMs: BigInt(Math.max(0, Math.round(getLivePositionMs()))),
          })
          .catch(() => {});
      }
    } catch {
      // ignore transient errors
    } finally {
      setJamBusy(false);
    }
  };

  const joinJam = async () => {
    const code = joinCode.trim().toUpperCase();
    if (!server || !code) return;
    setJamBusy(true);
    try {
      const res = await servers.client(MusicJamService, server).joinJamSession({ code });
      if (res.session) {
        lastJamStampRef.current = `${res.session.updatedAt?.seconds ?? 0n}:${res.session.updatedAt?.nanos ?? 0}`;
        lastJamQueueSigRef.current = "";
        setJam(res.session);
        setJoinCode("");
        await hydrateJamQueue(res.session);
      }
    } catch {
      // ignore invalid code
    } finally {
      setJamBusy(false);
    }
  };

  const leaveJam = async () => {
    if (!server || !jam) return;
    setJamBusy(true);
    try {
      await servers.client(MusicJamService, server).leaveJamSession({ code: jam.code });
      lastJamQueueSigRef.current = "";
      setJam(null);
    } finally {
      setJamBusy(false);
    }
  };

  // Broadcast local track / play-pause changes to the active Jam room.
  useEffect(() => {
    if (!server || !jam) return;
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

  // Poll active Jam session every 3s to synchronize remote peer queue & playback updates.
  useEffect(() => {
    if (!server || !jam) return;
    const code = jam.code;
    const timer = window.setInterval(() => {
      void servers
        .client(MusicJamService, server)
        .getJamSession({ code })
        .then((res) => {
          const s = res.session;
          if (!s) return;
          const stamp = `${s.updatedAt?.seconds ?? 0n}:${s.updatedAt?.nanos ?? 0}`;
          setJam(s);
          if (stamp === lastJamStampRef.current) return;
          lastJamStampRef.current = stamp;
          const sig = s.queue.map((e) => e.id).join(",");
          if (sig !== lastJamQueueSigRef.current) {
            void hydrateJamQueue(s);
            return;
          }
          if (s.currentIndex !== index && s.currentIndex >= 0 && s.currentIndex < queue.length) {
            jumpTo(s.currentIndex);
          }
          if (s.playing !== playing) {
            togglePlay();
          }
          const driftMs = Math.abs(Number(s.positionMs) - getLivePositionMs());
          if (driftMs > 4000) {
            seek(Number(s.positionMs));
          }
        })
        .catch(() => {});
    }, 3000);
    return () => window.clearInterval(timer);
  }, [getLivePositionMs, hydrateJamQueue, index, jam, jumpTo, playing, queue.length, seek, server, servers, togglePlay]);

  const open = !!server && !!current && drawerTab === "queue";
  const [rendered, setRendered] = useState(open);

  useEffect(() => {
    if (open) {
      setRendered(true);
      return;
    }
    if (!rendered) return;
    // Safety fallback in case animationend doesn't fire (e.g. tab backgrounded).
    const timer = window.setTimeout(() => setRendered(false), 280);
    return () => window.clearTimeout(timer);
  }, [open, rendered]);

  // Light-dismiss on Escape or outside clicks (ignoring the bottom player bar so
  // users can play/pause/skip/adjust volume while browsing the queue).
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        setDrawerTab("none");
      }
    };
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as Element | null;
      if (!target) return;
      if (panelRef.current?.contains(target)) return;
      if (target.closest("[data-music-bar]")) return;
      setDrawerTab("none");
    };
    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("pointerdown", onPointerDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("pointerdown", onPointerDown);
    };
  }, [open, setDrawerTab]);

  // Keep the currently playing track centered/visible when opening the queue.
  useEffect(() => {
    if (!open) return;
    const id = requestAnimationFrame(() => {
      activeRowRef.current?.scrollIntoView({ block: "nearest" });
    });
    return () => cancelAnimationFrame(id);
  }, [open, index]);

  if (!rendered || !current) return null;

  const compact = width === "compact";
  const hasPhoneTabs = compact && !prefs.tv && isTabPlace(pathname);

  // Flush to top and right edges, leaving a crisp 12px gap above the 76px bottom bar.
  const bottomOffset =
    viewMode === "pill"
      ? "calc(72px + max(14px, env(safe-area-inset-bottom)))"
      : hasPhoneTabs
        ? "calc(160px + max(12px, env(safe-area-inset-bottom)))"
        : "calc(88px + env(safe-area-inset-bottom))";

  return (
    <aside
      id="music-queue-drawer"
      ref={panelRef}
      role="dialog"
      aria-label={t("music.queue")}
      aria-hidden={!open || undefined}
      data-state={open ? "open" : "closed"}
      onAnimationEnd={(e) => {
        if (e.target === e.currentTarget && !open) setRendered(false);
      }}
      style={{ bottom: bottomOffset }}
      className={`music-liquid-glass-drawer music-queue-panel fixed top-0 right-0 z-40 flex w-[372px] max-w-[calc(100vw-16px)] flex-col overflow-hidden rounded-l-[14px] rounded-r-none ${
        open ? "" : "pointer-events-none"
      }`}
    >
      {/* Refined header: Title + count pill on left, Clear + close on right */}
        <header className="relative z-10 flex shrink-0 items-center justify-between gap-3 px-4 pt-[max(16px,env(safe-area-inset-top))] pb-2">
          <div className="flex min-w-0 items-center gap-2">
            <h2 className="truncate text-[15px] font-semibold tracking-[-0.015em] text-on-background">
              {t("music.queue")}
            </h2>
            <span className="rounded-full bg-[var(--music-glass-pill)] px-2 py-0.5 text-[11px] font-medium text-text-secondary tabular-nums">
              {queue.length}
            </span>
            {activeStation && (
              <span className="rounded-full bg-accent/14 px-2 py-0.5 text-[10px] font-bold text-accent-text">
                FM
              </span>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-1">
            <button
              type="button"
              onClick={() => setJamOpen((v) => !v)}
              className={`rounded-full px-2.5 py-1 text-[11px] font-semibold transition-colors active:scale-95 ${
                jam
                  ? "bg-accent/18 text-accent-text"
                  : "text-text-secondary hover:bg-[var(--music-glass-pill)] hover:text-on-background"
              }`}
              title="Music Jam"
            >
              {jam ? `Jam · ${jam.code}` : "Jam"}
            </button>
            {queue.length > 0 && (
              <button
                type="button"
                onClick={clearQueue}
                className="rounded-full px-2.5 py-1 text-[12px] font-medium text-text-secondary transition-colors hover:bg-[var(--music-glass-pill)] hover:text-danger active:scale-95"
              >
                {t("search.clear")}
              </button>
            )}
            <button
              type="button"
              onClick={() => setDrawerTab("none")}
              aria-label={t("action.close")}
              className="flex size-7 items-center justify-center rounded-full bg-[var(--music-glass-pill)] text-text-secondary transition-colors hover:text-on-background active:scale-95"
            >
              <Icon name="close" size={14} />
            </button>
          </div>
        </header>

        {jamOpen && (
          <div className="relative z-10 mx-3 mb-1.5 rounded-xl bg-[var(--music-glass-pill)] px-3 py-2 text-[12px]">
            {jam ? (
              <div className="flex items-center justify-between gap-2">
                <div className="min-w-0">
                  <div className="font-semibold text-on-background">
                    Jam · <span className="font-mono tracking-wider text-accent-text">{jam.code}</span>
                  </div>
                  <div className="truncate text-[11px] text-text-secondary">
                    {jam.participants.map((p) => p.userName).join(" · ")}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={jamBusy}
                  onClick={() => void leaveJam()}
                  className="shrink-0 rounded-full px-2.5 py-1 text-[11px] font-medium text-danger hover:bg-danger/10"
                >
                  {t("action.close")}
                </button>
              </div>
            ) : (
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  disabled={jamBusy}
                  onClick={() => void startJam()}
                  className="shrink-0 rounded-full bg-accent px-2.5 py-1 text-[11px] font-semibold text-on-accent"
                >
                  Start Jam
                </button>
                <input
                  type="text"
                  value={joinCode}
                  onChange={(e) => setJoinCode(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void joinJam();
                  }}
                  placeholder="Code..."
                  maxLength={8}
                  className="min-w-0 flex-1 rounded-full bg-background/40 px-2.5 py-1 text-[11px] text-on-background uppercase placeholder:normal-case focus:outline-none"
                />
                <button
                  type="button"
                  disabled={jamBusy || !joinCode.trim()}
                  onClick={() => void joinJam()}
                  className="shrink-0 rounded-full px-2.5 py-1 text-[11px] font-medium text-on-background hover:bg-background/40 disabled:opacity-40"
                >
                  Join
                </button>
              </div>
            )}
          </div>
        )}

        {/* Continuous playlist with the currently playing track highlighted naturally in place */}
        <ol className="music-queue-scroll relative z-10 min-h-0 flex-1 space-y-0.5 overflow-y-auto px-2.5 py-2.5">
          {queue.map((item, i) => {
            const isCurrent = i === index;
            return (
              <QueueRow
                key={`${item.id}-${i}`}
                item={item}
                isCurrent={isCurrent}
                playing={playing}
                coverUrl={coverUrlFor(item, 96)}
                rowRef={isCurrent ? activeRowRef : undefined}
                onJump={() => jumpTo(i)}
                onMoveUp={i > 0 ? () => moveItem(i, i - 1) : undefined}
                onMoveDown={i < queue.length - 1 ? () => moveItem(i, i + 1) : undefined}
                onRemove={() => removeAt(i)}
              />
            );
          })}
        </ol>
      </aside>
  );
}

function QueueRow({
  item,
  isCurrent,
  playing,
  coverUrl,
  rowRef,
  onJump,
  onMoveUp,
  onMoveDown,
  onRemove,
}: {
  item: Item;
  isCurrent: boolean;
  playing: boolean;
  coverUrl?: string;
  rowRef?: React.RefObject<HTMLLIElement | null>;
  onJump: () => void;
  onMoveUp?: () => void;
  onMoveDown?: () => void;
  onRemove: () => void;
}) {
  const artists = (item.artists.length ? item.artists : item.albumArtists).join(", ");
  const runtime = item.runtime ? formatTrackTime(durationMs(item.runtime)) : "";

  return (
    <li ref={rowRef} className="list-none">
      <div
        className={`music-queue-row group relative flex items-center gap-2.5 rounded-[11px] px-2 py-1.5 transition-colors ${
          isCurrent ? "bg-[var(--music-glass-active)]" : "hover:bg-[var(--music-glass-pill)]"
        }`}
      >
        <button
          type="button"
          onClick={onJump}
          className="flex min-w-0 flex-1 items-center gap-2.5 text-left"
        >
          <div className="relative size-10 shrink-0 overflow-hidden rounded-[8px] bg-fill shadow-[0_2px_6px_rgba(0,0,0,0.22)]">
            <Artwork src={coverUrl} alt={item.name} icon="music" className="size-10 rounded-[8px]" />
            {isCurrent && (
              <span
                aria-hidden
                className="absolute inset-0 flex items-center justify-center bg-black/42 text-white"
              >
                <span className="music-eq-bars" data-playing={playing ? "true" : "false"}>
                  <i />
                  <i />
                  <i />
                </span>
              </span>
            )}
          </div>

          <div className="min-w-0 flex-1">
            <div
              className={`truncate text-[13px] leading-snug ${
                isCurrent ? "font-semibold text-accent-text" : "font-medium text-on-background"
              }`}
            >
              {item.name}
            </div>
            {artists && (
              <div className="mt-0.5 truncate text-[11.5px] leading-snug text-text-secondary">
                {artists}
              </div>
            )}
          </div>
        </button>

        {/* Right slot: duration by default, swaps smoothly with hover/focus-within controls */}
        <div className="relative flex shrink-0 items-center justify-end">
          {runtime && (
            <span className="pr-1 text-[11px] text-text-tertiary tabular-nums transition-opacity duration-150 group-focus-within:opacity-0 group-hover:opacity-0">
              {runtime}
            </span>
          )}
          <div className="music-queue-row-actions absolute right-0 flex items-center gap-0.5 rounded-full bg-surface-overlay/85 px-1 py-0.5 shadow-level1 backdrop-blur-md">
            {onMoveUp && (
              <button
                type="button"
                onClick={onMoveUp}
                aria-label="Move up"
                className="flex size-6 items-center justify-center rounded-full text-[11px] text-text-secondary transition-colors hover:bg-[var(--music-glass-pill)] hover:text-on-background"
              >
                ↑
              </button>
            )}
            {onMoveDown && (
              <button
                type="button"
                onClick={onMoveDown}
                aria-label="Move down"
                className="flex size-6 items-center justify-center rounded-full text-[11px] text-text-secondary transition-colors hover:bg-[var(--music-glass-pill)] hover:text-on-background"
              >
                ↓
              </button>
            )}
            <button
              type="button"
              onClick={onRemove}
              aria-label={t("action.delete")}
              className="flex size-6 items-center justify-center rounded-full text-text-secondary transition-colors hover:bg-danger/15 hover:text-danger"
            >
              <Icon name="close" size={11} />
            </button>
          </div>
        </div>
      </div>
    </li>
  );
}

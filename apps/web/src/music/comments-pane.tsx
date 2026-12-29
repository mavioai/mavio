// QQ Music macOS–aligned virtualized comments pane powered by @tanstack/react-virtual:
// - 3 sections matching QQ Music App: 近期热评 (Recent Hot), 精彩热评 (Featured Hot), 全部评论 (All/Latest)
// - "更多近期热评" and "更多精彩热评" click-to-expand buttons (only shown when more exist)
// - Infinite auto-loading at the bottom of "全部评论"
// - Real posting via signed QQ Music API (newly posted comment appears immediately at top of 近期热评)
// - Real liking with optimistic update + error feedback banner on failure
import {
  isUnauthenticated,
  type ServerEntry,
  sizedMusicCover,
  useLikeOnlineComment,
  usePostOnlineComment,
  useServersStore,
} from "@mavio/client-ts";
import {
  type GetOnlineTrackCommentsResponse,
  MusicDiscoverService,
  type OnlineTrackComment,
} from "@mavio/proto/mavio/music/v1/music_pb";
import { useVirtualizer } from "@tanstack/react-virtual";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { t } from "../i18n.ts";
import { Artwork } from "../ui.tsx";
import { OverlayScrollArea } from "./overlay-scroll.tsx";

function formatShortCount(n: number): string {
  if (n <= 0) return "";
  if (n >= 100_000_000) return `${(n / 100_000_000).toFixed(1)}亿`;
  if (n >= 10_000) return `${(n / 10_000).toFixed(1)}万`;
  return String(n);
}

function formatCommentDate(ms: number): string {
  const diffSec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diffSec < 60) return "刚刚";
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`;
  const d = new Date(ms);
  const pad = (v: number) => String(v).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function ThumbUpIcon({ filled = false, size = 14 }: { filled?: boolean; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 20 20" fill={filled ? "currentColor" : "none"} aria-hidden>
      <path
        d="M6.2 9.1 9.1 3.3a1.45 1.45 0 0 1 2.7.95l-.65 2.85h4.25a1.8 1.8 0 0 1 1.76 2.18l-1.15 5.4a2.2 2.2 0 0 1-2.15 1.72H6.2m0-7.3H3.8A1.3 1.3 0 0 0 2.5 10.4v4.7a1.3 1.3 0 0 0 1.3 1.3h2.4m0-7.3v7.3"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

type VirtualRow =
  | { kind: "section"; key: string; title: string; count?: number; spaced?: boolean }
  | { kind: "comment"; key: string; comment: OnlineTrackComment; isLastInSection: boolean }
  | { kind: "more"; key: string; section: "recent_hot" | "hot"; label: string; loading: boolean }
  | { kind: "footer"; key: string; loading: boolean; hasMore: boolean };

function dedupeAppend(prev: OnlineTrackComment[], incoming: OnlineTrackComment[]): OnlineTrackComment[] {
  if (incoming.length === 0) return prev;
  const seen = new Set(prev.map((c) => c.id));
  const next = [...prev];
  for (const cm of incoming) {
    if (!cm.id || seen.has(cm.id)) continue;
    seen.add(cm.id);
    next.push(cm);
  }
  return next;
}

export function MusicCommentsPane({
  server,
  pluginId,
  trackId,
  initialData,
  initialLoading,
  canPostComment,
  canLikeComment,
  onRequireSignIn,
}: {
  server: ServerEntry;
  pluginId: string;
  trackId: string;
  initialData?: GetOnlineTrackCommentsResponse;
  initialLoading: boolean;
  canPostComment: boolean;
  canLikeComment: boolean;
  onRequireSignIn: () => void;
}) {
  const servers = useServersStore();
  const postComment = usePostOnlineComment(server);
  const likeComment = useLikeOnlineComment(server);

  const scrollRef = useRef<HTMLDivElement>(null);
  const [recentHot, setRecentHot] = useState<OnlineTrackComment[]>([]);
  const [hot, setHot] = useState<OnlineTrackComment[]>([]);
  const [latest, setLatest] = useState<OnlineTrackComment[]>([]);
  const [total, setTotal] = useState(0);

  const [hasMoreRecentHot, setHasMoreRecentHot] = useState(false);
  const [hasMoreHot, setHasMoreHot] = useState(false);
  const [hasMoreLatest, setHasMoreLatest] = useState(false);

  const [recentHotCursor, setRecentHotCursor] = useState("");
  const [hotCursor, setHotCursor] = useState("");
  const [latestCursor, setLatestCursor] = useState("");
  const [recentHotPage, setRecentHotPage] = useState(1);
  const [hotPage, setHotPage] = useState(1);
  const [latestPage, setLatestPage] = useState(1);

  const [loadingRecentHot, setLoadingRecentHot] = useState(false);
  const [loadingHot, setLoadingHot] = useState(false);
  const [loadingLatest, setLoadingLatest] = useState(false);

  const [likedOverrides, setLikedOverrides] = useState<Record<string, boolean>>({});
  const [commentText, setCommentText] = useState("");
  const [feedbackErr, setFeedbackErr] = useState<string | null>(null);
  const trackKeyRef = useRef("");
  const seededTrackKeyRef = useRef("");
  const errTimerRef = useRef<number | null>(null);

  const showError = useCallback((msg: string) => {
    setFeedbackErr(msg);
    if (errTimerRef.current) window.clearTimeout(errTimerRef.current);
    errTimerRef.current = window.setTimeout(() => setFeedbackErr(null), 4000);
  }, []);

  useEffect(() => {
    return () => {
      if (errTimerRef.current) window.clearTimeout(errTimerRef.current);
    };
  }, []);

  const currentTrackKey = `${pluginId}:${trackId}`;
  // For local/cloud tracks loaded via pluginId="auto", paginate against the actual
  // platform & track ID returned by the server on the initial fetch.
  const effectivePluginId = initialData?.resolvedPluginId || pluginId;
  const effectiveTrackId = initialData?.resolvedTrackId || trackId;

  // Reset all paginated section states whenever the track changes.
  useEffect(() => {
    trackKeyRef.current = currentTrackKey;
    seededTrackKeyRef.current = "";
    setRecentHot([]);
    setHot([]);
    setLatest([]);
    setTotal(0);
    setHasMoreRecentHot(false);
    setHasMoreHot(false);
    setHasMoreLatest(false);
    setRecentHotCursor("");
    setHotCursor("");
    setLatestCursor("");
    setRecentHotPage(1);
    setHotPage(1);
    setLatestPage(1);
    setLoadingRecentHot(false);
    setLoadingHot(false);
    setLoadingLatest(false);
    setLikedOverrides({});
    setFeedbackErr(null);
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
  }, [currentTrackKey]);

  // Seed the 3 sections once initial overview arrives for the current track.
  useEffect(() => {
    if (!initialData || seededTrackKeyRef.current === currentTrackKey) return;
    seededTrackKeyRef.current = currentTrackKey;

    const hasExplicitBuckets =
      initialData.recentHotComments.length > 0 || initialData.hotComments.length > 0;
    if (hasExplicitBuckets) {
      setRecentHot(initialData.recentHotComments);
      setHot(initialData.hotComments);
      setLatest(initialData.comments);
      setHasMoreRecentHot(initialData.hasMoreRecentHot);
      setHasMoreHot(initialData.hasMoreHot);
      setHasMoreLatest(initialData.hasMore);
      setRecentHotCursor(initialData.nextRecentHotCursor);
      setHotCursor(initialData.nextHotCursor);
      setLatestCursor(initialData.nextCursor);
    } else {
      // Backwards-compatible fallback for plugins returning a flat list with `hot` flag.
      setRecentHot([]);
      setHot(initialData.comments.filter((c) => c.hot));
      setLatest(initialData.comments.filter((c) => !c.hot));
      setHasMoreRecentHot(false);
      setHasMoreHot(false);
      setHasMoreLatest(initialData.hasMore);
      setRecentHotCursor("");
      setHotCursor("");
      setLatestCursor(initialData.nextCursor);
    }
    setTotal(initialData.total);
  }, [currentTrackKey, initialData]);

  const loadMoreSection = useCallback(
    async (section: "recent_hot" | "hot" | "latest") => {
      const key = currentTrackKey;
      if (section === "recent_hot") {
        if (loadingRecentHot || !hasMoreRecentHot) return;
        setLoadingRecentHot(true);
        try {
          const resp = await servers.client(MusicDiscoverService, server).getOnlineTrackComments({
            pluginId: effectivePluginId,
            trackId: effectiveTrackId,
            section: "recent_hot",
            offset: recentHotPage * 15,
            limit: 15,
            cursor: recentHotCursor,
          });
          if (trackKeyRef.current !== key) return;
          setRecentHot((prev) => dedupeAppend(prev, resp.comments));
          setHasMoreRecentHot(resp.hasMore && resp.comments.length > 0);
          if (resp.nextCursor) setRecentHotCursor(resp.nextCursor);
          setRecentHotPage((p) => p + 1);
        } catch {
          if (trackKeyRef.current === key) setHasMoreRecentHot(false);
        } finally {
          if (trackKeyRef.current === key) setLoadingRecentHot(false);
        }
        return;
      }

      if (section === "hot") {
        if (loadingHot || !hasMoreHot) return;
        setLoadingHot(true);
        try {
          const resp = await servers.client(MusicDiscoverService, server).getOnlineTrackComments({
            pluginId: effectivePluginId,
            trackId: effectiveTrackId,
            section: "hot",
            offset: hotPage * 15,
            limit: 15,
            cursor: hotCursor,
          });
          if (trackKeyRef.current !== key) return;
          setHot((prev) => dedupeAppend(prev, resp.comments));
          setHasMoreHot(resp.hasMore && resp.comments.length > 0);
          if (resp.nextCursor) setHotCursor(resp.nextCursor);
          setHotPage((p) => p + 1);
        } catch {
          if (trackKeyRef.current === key) setHasMoreHot(false);
        } finally {
          if (trackKeyRef.current === key) setLoadingHot(false);
        }
        return;
      }

      if (loadingLatest || !hasMoreLatest) return;
      setLoadingLatest(true);
      try {
        const resp = await servers.client(MusicDiscoverService, server).getOnlineTrackComments({
          pluginId: effectivePluginId,
          trackId: effectiveTrackId,
          section: "latest",
          offset: latestPage * 20,
          limit: 20,
          cursor: latestCursor,
        });
        if (trackKeyRef.current !== key) return;
        setLatest((prev) => dedupeAppend(prev, resp.comments));
        setHasMoreLatest(resp.hasMore && resp.comments.length > 0);
        if (resp.nextCursor) setLatestCursor(resp.nextCursor);
        setLatestPage((p) => p + 1);
      } catch {
        if (trackKeyRef.current === key) setHasMoreLatest(false);
      } finally {
        if (trackKeyRef.current === key) setLoadingLatest(false);
      }
    },
    [
      currentTrackKey,
      effectivePluginId,
      effectiveTrackId,
      hasMoreHot,
      hasMoreLatest,
      hasMoreRecentHot,
      hotCursor,
      hotPage,
      latestCursor,
      latestPage,
      loadingHot,
      loadingLatest,
      loadingRecentHot,
      recentHotCursor,
      recentHotPage,
      server,
      servers,
    ],
  );

  // Flatten the 3 sections + expand buttons + auto-load footer into virtualized rows.
  const rows = useMemo<VirtualRow[]>(() => {
    const list: VirtualRow[] = [];
    if (recentHot.length > 0) {
      list.push({ kind: "section", key: "sec:recent_hot", title: "近期热评" });
      recentHot.forEach((cm, i) => {
        list.push({
          kind: "comment",
          key: `rh:${cm.id}`,
          comment: cm,
          isLastInSection: i === recentHot.length - 1,
        });
      });
      if (hasMoreRecentHot) {
        list.push({
          kind: "more",
          key: "more:recent_hot",
          section: "recent_hot",
          label: "更多近期热评",
          loading: loadingRecentHot,
        });
      }
    }

    if (hot.length > 0) {
      list.push({
        kind: "section",
        key: "sec:hot",
        title: "精彩评论",
        spaced: list.length > 0,
      });
      hot.forEach((cm, i) => {
        list.push({
          kind: "comment",
          key: `hot:${cm.id}`,
          comment: cm,
          isLastInSection: i === hot.length - 1,
        });
      });
      if (hasMoreHot) {
        list.push({
          kind: "more",
          key: "more:hot",
          section: "hot",
          label: "更多精彩热评",
          loading: loadingHot,
        });
      }
    }

    if (latest.length > 0) {
      list.push({
        kind: "section",
        key: "sec:latest",
        title: "全部评论",
        count: total > 0 ? total : undefined,
        spaced: list.length > 0,
      });
      latest.forEach((cm, i) => {
        list.push({
          kind: "comment",
          key: `all:${cm.id}`,
          comment: cm,
          isLastInSection: i === latest.length - 1,
        });
      });
      list.push({
        kind: "footer",
        key: "footer:latest",
        loading: loadingLatest,
        hasMore: hasMoreLatest,
      });
    }
    return list;
  }, [hasMoreHot, hasMoreLatest, hasMoreRecentHot, hot, latest, loadingHot, loadingLatest, loadingRecentHot, recentHot, total]);

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    getItemKey: (i) => rows[i]?.key ?? i,
    estimateSize: (i) => {
      const row = rows[i];
      if (!row) return 100;
      if (row.kind === "section") return row.spaced ? 48 : 34;
      if (row.kind === "more" || row.kind === "footer") return 46;
      const lines = Math.max(1, Math.ceil(row.comment.text.length / 32) + (row.comment.text.match(/\n/g)?.length ?? 0));
      return 86 + lines * 24;
    },
    overscan: 8,
  });

  const virtualItems = virtualizer.getVirtualItems();

  // Auto-load next page of "全部评论" when scrolling near the end of the virtual list.
  useEffect(() => {
    if (virtualItems.length === 0 || !hasMoreLatest || loadingLatest) return;
    const lastVisible = virtualItems[virtualItems.length - 1];
    if (lastVisible && lastVisible.index >= rows.length - 5) {
      void loadMoreSection("latest");
    }
  }, [hasMoreLatest, loadMoreSection, loadingLatest, rows.length, virtualItems]);

  const handleToggleLike = (cm: OnlineTrackComment) => {
    if (!canLikeComment) return;
    const currentLiked = likedOverrides[cm.id] ?? cm.liked;
    const nextLiked = !currentLiked;
    setLikedOverrides((prev) => ({ ...prev, [cm.id]: nextLiked }));
    likeComment.mutate(
      { pluginId: effectivePluginId, trackId: effectiveTrackId, commentId: cm.id, like: nextLiked },
      {
        onError: (err) => {
          setLikedOverrides((prev) => ({ ...prev, [cm.id]: currentLiked }));
          if (isUnauthenticated(err)) {
            onRequireSignIn();
          } else {
            showError(err instanceof Error ? err.message : "点赞失败");
          }
        },
      },
    );
  };

  const handlePost = (e: React.FormEvent) => {
    e.preventDefault();
    const text = commentText.trim();
    if (!text || postComment.isPending) return;
    setFeedbackErr(null);
    postComment.mutate(
      { pluginId: effectivePluginId, trackId: effectiveTrackId, text },
      {
        onSuccess: (resp) => {
          setCommentText("");
          if (resp.comment) {
            // Matching QQ Music App: newly posted comment appears immediately at top of 近期热评.
            setRecentHot((prev) => [resp.comment!, ...prev.filter((c) => c.id !== resp.comment!.id)]);
            setTotal((n) => n + 1);
            scrollRef.current?.scrollTo({ top: 0, behavior: "smooth" });
          }
        },
        onError: (err) => {
          if (isUnauthenticated(err)) {
            onRequireSignIn();
          } else {
            showError(err instanceof Error ? err.message : "发送评论失败");
          }
        },
      },
    );
  };

  const isEmpty = !initialLoading && rows.length === 0;

  return (
    <div className="flex min-h-0 flex-1 flex-col pt-[8.5vh]">
      {/* Top title bar matching QQ Music App */}
      <div className="mb-1 flex shrink-0 items-baseline gap-2 border-b border-white/[0.08] pr-4 pb-2.5">
        <span className="text-[16px] font-bold text-white">{t("music.comments")}</span>
        {total > 0 && (
          <span className="text-[13px] font-medium text-white/48 tabular-nums">{total.toLocaleString()}</span>
        )}
      </div>

      <OverlayScrollArea
        scrollRef={scrollRef}
        trackInsetTop={12}
        trackInsetBottom={24}
        className="pr-4 pb-8"
        style={{
          maskImage: "linear-gradient(180deg, black 0%, black 93%, transparent 100%)",
          WebkitMaskImage: "linear-gradient(180deg, black 0%, black 93%, transparent 100%)",
        }}
      >
        {initialLoading && rows.length === 0 && (
          <div className="space-y-5 py-4">
            {[78, 92, 64, 86, 70].map((w, idx) => (
              <div key={idx} className="flex gap-3">
                <div className="size-[34px] shrink-0 animate-pulse rounded-full bg-white/10" />
                <div className="flex-1 space-y-2 pt-0.5">
                  <div className="h-3 w-24 animate-pulse rounded bg-white/10" />
                  <div className="h-2.5 w-32 animate-pulse rounded bg-white/8" />
                  <div className="h-4 animate-pulse rounded bg-white/10" style={{ width: `${w}%` }} />
                </div>
              </div>
            ))}
          </div>
        )}

        {isEmpty && (
          <p className="p-10 text-center text-base font-semibold text-white/45">{t("music.noComments")}</p>
        )}

        {rows.length > 0 && (
          <div style={{ height: `${virtualizer.getTotalSize()}px`, position: "relative", width: "100%" }}>
            {virtualItems.map((vItem) => {
              const row = rows[vItem.index]!;
              return (
                <div
                  key={vItem.key}
                  data-index={vItem.index}
                  ref={virtualizer.measureElement}
                  style={{
                    position: "absolute",
                    top: 0,
                    left: 0,
                    width: "100%",
                    transform: `translate3d(0, ${vItem.start}px, 0)`,
                  }}
                >
                  {row.kind === "section" && (
                    <div className={`flex items-baseline gap-2 ${row.spaced ? "pt-6" : "pt-2.5"} pb-1`}>
                      <h3 className="text-[13.5px] font-bold tracking-wide text-white/85">{row.title}</h3>
                      {row.count !== undefined && (
                        <span className="text-[12px] font-medium text-white/42 tabular-nums">
                          {row.count.toLocaleString()}
                        </span>
                      )}
                    </div>
                  )}

                  {row.kind === "comment" && (() => {
                    const cm = row.comment;
                    const cmLiked = likedOverrides[cm.id] ?? cm.liked;
                    const delta = cmLiked === cm.liked ? 0 : cmLiked ? 1 : -1;
                    const likeCount = Math.max(0, cm.likes + delta);
                    return (
                      <div
                        className={`flex gap-3 py-3.5 ${row.isLastInSection ? "" : "border-b border-white/[0.07]"}`}
                      >
                        <Artwork
                          src={sizedMusicCover(cm.avatarUrl, 80)}
                          alt={cm.author}
                          icon="profile"
                          className="mt-0.5 size-[34px] shrink-0 rounded-full"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[13.5px] leading-snug font-semibold text-white/75">
                            {cm.author}
                          </div>
                          {(cm.timeMs > 0n || cm.location) && (
                            <div className="mt-0.5 flex items-center gap-2 text-[11.5px] text-white/40 tabular-nums">
                              {cm.timeMs > 0n && <span>{formatCommentDate(Number(cm.timeMs))}</span>}
                              {cm.location && <span>来自{cm.location}</span>}
                            </div>
                          )}
                          <p className="mt-2 text-[14.5px] leading-[1.65] break-words whitespace-pre-wrap text-white/92">
                            {cm.text}
                          </p>
                          <div className="mt-2.5 flex items-center gap-4">
                            {canLikeComment ? (
                              <button
                                type="button"
                                onClick={() => handleToggleLike(cm)}
                                className={`inline-flex items-center gap-1.5 rounded-full py-0.5 text-[12.5px] tabular-nums transition-colors ${
                                  cmLiked ? "text-[#ff5c77]" : "text-white/48 hover:text-white/85"
                                }`}
                              >
                                <ThumbUpIcon filled={cmLiked} size={14} />
                                {likeCount > 0 && <span>{formatShortCount(likeCount)}</span>}
                              </button>
                            ) : (
                              likeCount > 0 && (
                                <span className="inline-flex items-center gap-1.5 text-[12.5px] text-white/48 tabular-nums">
                                  <ThumbUpIcon size={14} />
                                  <span>{formatShortCount(likeCount)}</span>
                                </span>
                              )
                            )}
                          </div>
                        </div>
                      </div>
                    );
                  })()}

                  {row.kind === "more" && (
                    <div className="flex justify-center pt-1 pb-2">
                      <button
                        type="button"
                        disabled={row.loading}
                        onClick={() => void loadMoreSection(row.section)}
                        className="inline-flex items-center gap-1 rounded-full bg-white/[0.08] px-4 py-1.5 text-[12.5px] font-medium text-white/72 transition hover:bg-white/[0.14] hover:text-white disabled:opacity-45"
                      >
                        <span>{row.loading ? "加载中…" : row.label}</span>
                        {!row.loading && (
                          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
                            <path
                              d="M6 3.5 10.5 8 6 12.5"
                              stroke="currentColor"
                              strokeWidth="1.6"
                              strokeLinecap="round"
                              strokeLinejoin="round"
                            />
                          </svg>
                        )}
                      </button>
                    </div>
                  )}

                  {row.kind === "footer" && (
                    <div className="py-4 text-center text-[12px] text-white/40">
                      {row.loading ? "正在加载更多评论…" : row.hasMore ? "" : "没有更多评论了"}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </OverlayScrollArea>

      {/* Inline error toast (e.g. like/post rejected by platform) */}
      {feedbackErr && (
        <div className="mr-4 mb-2 rounded-xl bg-[#ff5c77]/18 px-3.5 py-2 text-[12.5px] text-[#ffd4dc] backdrop-blur-md">
          {feedbackErr}
        </div>
      )}

      {/* Bottom sticky composer (QQ Music style) */}
      {canPostComment && (
        <form onSubmit={handlePost} className="flex shrink-0 items-center gap-2.5 border-t border-white/10 py-3 pr-4">
          <input
            type="text"
            maxLength={300}
            value={commentText}
            onChange={(e) => setCommentText(e.target.value)}
            placeholder="期待你的神评论"
            className="h-9 min-w-0 flex-1 rounded-full bg-white/10 px-4 text-[13.5px] text-white outline-none placeholder:text-white/42 focus:bg-white/16"
          />
          <button
            type="submit"
            disabled={!commentText.trim() || postComment.isPending}
            className="h-9 shrink-0 rounded-full bg-white/20 px-4 text-[13px] font-semibold text-white transition hover:bg-white/30 disabled:opacity-35"
          >
            {postComment.isPending ? "发布中…" : "发布"}
          </button>
        </form>
      )}
    </div>
  );
}

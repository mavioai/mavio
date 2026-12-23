// Requests of movies and seasons of series (docs/clients.md §6.3.2): the
// user's own, or everyone's for administrators, page by page; approving,
// declining, retrying, changing the seasons of and deleting them; the
// user's quotas; and the blocklisted titles.
import { type BlockedTitleSource, RequestService, type RequestStatus } from "@mavio/proto/mavio/acquisition/v1/request_pb";
import type { MediaKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { serverKey, useServersStore } from "./hooks.ts";
import type { ServerEntry } from "./servers.ts";

const pageSize = 30;

/** The requests in any of the statuses, all when none, newest first, page by page. */
export function useRequests(server: ServerEntry | undefined, statuses: RequestStatus[]) {
  const servers = useServersStore();
  return useInfiniteQuery({
    queryKey: serverKey(server?.id ?? "", "requests", "list", statuses),
    queryFn: async ({ pageParam }) => {
      const r = await servers.client(RequestService, server!).listRequests({ statuses, limit: pageSize, offset: pageParam });
      return { requests: r.requests, total: r.total, next: pageParam + r.requests.length < r.total ? pageParam + r.requests.length : undefined };
    },
    initialPageParam: 0,
    getNextPageParam: (last) => last.next,
    enabled: !!server,
  });
}

/** How much of their quotas the user has used, or, for administrators, another user. */
export function useQuota(server: ServerEntry | undefined, userId = "") {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "requests", "quota", userId),
    queryFn: () => servers.client(RequestService, server!).getQuota({ userId: userId || undefined }),
    enabled: !!server,
  });
}

/** The blocklisted titles whose names match search, all when empty, of a source or any, newest first, page by page. Administrators only. */
export function useBlockedTitles(server: ServerEntry, search: string, source: BlockedTitleSource) {
  const servers = useServersStore();
  return useInfiniteQuery({
    queryKey: serverKey(server.id, "requests", "blocklist", search, source),
    queryFn: async ({ pageParam }) => {
      const r = await servers.client(RequestService, server).listBlockedTitles({ search, source, limit: pageSize, offset: pageParam });
      const n = pageParam + r.blockedTitles.length;
      return { titles: r.blockedTitles, total: r.total, next: r.blockedTitles.length > 0 && n < r.total ? n : undefined };
    },
    initialPageParam: 0,
    getNextPageParam: (last) => last.next,
  });
}

/** What can be done to a request or the blocklist, each refreshing the requests and what discovery shows. */
export function useRequestActions(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(RequestService, server);
  const onSuccess = () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: serverKey(server.id, "requests") }),
      qc.invalidateQueries({ queryKey: serverKey(server.id, "discover") }),
    ]);
  return {
    approve: useMutation({ mutationFn: (id: string) => c().approveRequest({ id }), onSuccess }),
    decline: useMutation({ mutationFn: (id: string) => c().declineRequest({ id }), onSuccess }),
    retry: useMutation({ mutationFn: (id: string) => c().retryRequest({ id }), onSuccess }),
    update: useMutation({
      mutationFn: (v: { id: string; seasons: number[]; seasonSelections?: { seasonNumber: number; episodes?: number[] }[] }) =>
        c().updateRequest({
          id: v.id,
          seasons: v.seasons,
          seasonSelections: v.seasonSelections?.map((s) => ({ seasonNumber: s.seasonNumber, episodes: s.episodes ?? [] })) ?? [],
        }),
      onSuccess,
    }),
    remove: useMutation({ mutationFn: (id: string) => c().deleteRequest({ id }), onSuccess }),
    // A title by its TMDB ID, or a JAV work by its code.
    blockTitle: useMutation({ mutationFn: (v: { mediaKind: MediaKind; tmdbId: number } | { code: string }) => c().blockTitle(v), onSuccess }),
    unblockTitle: useMutation({ mutationFn: (v: { mediaKind: MediaKind; tmdbId: number } | { code: string }) => c().unblockTitle(v), onSuccess }),
    blockCollection: useMutation({ mutationFn: (tmdbCollectionId: number) => c().blockCollection({ tmdbCollectionId }), onSuccess }),
    unblockCollection: useMutation({ mutationFn: (tmdbCollectionId: number) => c().unblockCollection({ tmdbCollectionId }), onSuccess }),
  };
}

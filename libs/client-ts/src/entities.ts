// Studios, genres, follows and import lists, and the metadata review queue
// (docs/clients.md §6.3.19, §6.3.32, §6.3.33): a studio's page with its works, the
// names of genres in the client's language, following a person, studio or
// collection through the import lists of the plugins' list sources, and
// administrators' review of what refreshes could not settle.
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { type ImportList, type ImportListEntry, ImportListMonitor, type ImportListSchema, ImportListService } from "@mavio/proto/mavio/acquisition/v1/import_list_pb";
import { type AdultPlacement, GetStateResponseSchema, JAVService } from "@mavio/proto/mavio/jav/v1/jav_pb";
import { type Genre, GenreService } from "@mavio/proto/mavio/library/v1/genre_pb";
import { ItemKind, ItemService, SortField } from "@mavio/proto/mavio/library/v1/item_pb";
import { CandidateStatus, MetadataReviewService } from "@mavio/proto/mavio/library/v1/review_pb";
import { StudioService } from "@mavio/proto/mavio/library/v1/studio_pb";
import { ListSubject } from "@mavio/proto/mavio/plugin/v1/list_pb";
import { MediaKind } from "@mavio/proto/mavio/plugin/v1/metadata_pb";
import { type QueryKey, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { showsLibrary } from "./events.ts";
import { libraryStaleTime, serverKey, useServersStore } from "./hooks.ts";
import type { ServerEntry } from "./servers.ts";

/**
 * Whether JAV is available on the server, a plugin providing its metadata,
 * whether the user may see adult content, where they see it, whether this
 * device hides it and whether, all taken, they see it here; none of it on
 * a server without JAV (docs/jav.md §5, §10.3).
 */
export function useJavState(server: ServerEntry | undefined) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "jav", "state", server?.userId),
    queryFn: async () => {
      try {
        return await servers.client(JAVService, server!).getState({});
      } catch {
        return create(GetStateResponseSchema);
      }
    },
    enabled: !!server,
    staleTime: 60_000,
  });
}

/**
 * Of a server's query keys, which a change of where adult content shows
 * refreshes: whether the user sees it, what shows the libraries' items —
 * the libraries, Home and its hubs, search — and the devices, which mark
 * those hiding it (docs/clients.md §6.3.35).
 */
export function adultRefreshes(key: QueryKey): boolean {
  return showsLibrary(key) || key[2] === "sessions";
}

/**
 * Sets where adult content shows for the user, and hides or shows it on a
 * device — this one when no session is named; showing it again is an
 * administrator's (docs/jav.md §10.3). Either refreshes what it changes.
 */
export function useAdultSettings(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(JAVService, server);
  const onSuccess = () => qc.invalidateQueries({ queryKey: serverKey(server.id), predicate: (q) => adultRefreshes(q.queryKey) });
  return {
    placement: useMutation({ mutationFn: async (placement: AdultPlacement) => c().setAdultPlacement({ placement }), onSuccess }),
    deviceHidden: useMutation({
      mutationFn: async (v: { sessionId?: string; hidden: boolean }) => c().setDeviceHidden(v),
      onSuccess,
    }),
  };
}

/** A studio with its logo and how many items it is credited on. */
export function useStudio(server: ServerEntry, studioId: string) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "studio", studioId),
    queryFn: async () => (await servers.client(StudioService, server).getStudio({ id: studioId })).studio ?? null,
    staleTime: libraryStaleTime,
  });
}

/** The movies, series and JAV works crediting a studio, newest first. */
export function useStudioItems(server: ServerEntry, studioId: string) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "studio", studioId, "items"),
    queryFn: async () =>
      (
        await servers.client(ItemService, server).listItems({
          studioIds: [studioId],
          kinds: [ItemKind.MOVIE, ItemKind.SERIES, ItemKind.JAV],
          sort: [{ field: SortField.PREMIERE_DATE, descending: true }],
        })
      ).items,
    staleTime: libraryStaleTime,
  });
}

/**
 * The server's genres by key, each named in the client's language; the
 * server names them in the language the request accepts.
 */
export function useGenres(server: ServerEntry | undefined) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "genres"),
    queryFn: async () => new Map((await servers.client(GenreService, server!).listGenres({})).genres.map((g) => [g.key, g])),
    enabled: !!server,
    staleTime: libraryStaleTime,
  });
}

/**
 * An item's genres as the client shows them: its genres' names in the
 * client's language where the vocabulary has its keys, then the scraped
 * genres none of them covers;
 * each with the scraped name its library filters by, which is the name
 * itself when the item has none of the genre's names.
 */
export function genresOf(item: { genres: string[]; genreKeys: string[] }, genres: Map<string, Genre> | undefined): { name: string; value: string }[] {
  const named = item.genreKeys.flatMap((k) => {
    const g = genres?.get(k);
    if (!g?.name) return [];
    const known = new Set([...Object.values(g.names), ...g.aliases].map((n) => n.toLowerCase()));
    return [{ name: g.name, value: item.genres.find((r) => known.has(r.toLowerCase())) ?? g.name }];
  });
  // Scraped genres no key names stay as they are.
  const rest = item.genres.filter((r) => !named.some((n) => n.value === r)).map((g) => ({ name: g, value: g }));
  return [...named, ...rest];
}

/** The list sources of the server's plugins, for administrators. */
export function useImportListSources(server: ServerEntry | undefined) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "acquisition", "listSources"),
    queryFn: async () => (await servers.client(ImportListService, server!).listImportListSources({})).sources,
    enabled: !!server,
    staleTime: 5 * 60_000,
  });
}

/** An entry of a list fetched live, with what the server has of it. */
export type ListedEntry = ImportListEntry;

/**
 * A plugin's list fetched live, page by page, as discovery shows it
 * (docs/jav.md §3.3); adding to the wanted and blocking refetch it.
 */
export function useListPages(server: ServerEntry | undefined, pluginId: string, source: string, params: Record<string, string> = {}) {
  const servers = useServersStore();
  return useInfiniteQuery({
    queryKey: serverKey(server?.id ?? "", "discover", "list", pluginId, source, params),
    queryFn: ({ pageParam }) => servers.client(ImportListService, server!).fetchImportListPage({ pluginId, source, paramsJson: params, page: pageParam }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextPage || undefined,
    enabled: !!server && !!pluginId,
    staleTime: 10 * 60_000,
  });
}

/** The import lists, or a subject's follows. */
export function useImportLists(server: ServerEntry | undefined, subjectId?: string) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "acquisition", "importLists", subjectId ?? ""),
    queryFn: async () => (await servers.client(ImportListService, server!).listImportLists(subjectId ? { subjectId } : {})).importLists,
    enabled: !!server,
  });
}

/** Creating, changing, deleting and syncing import lists. */
export function useImportListActions(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(ImportListService, server);
  const onSuccess = () => qc.invalidateQueries({ queryKey: serverKey(server.id, "acquisition") });
  return {
    create: useMutation({ mutationFn: async (l: MessageInitShape<typeof ImportListSchema>) => (await c().createImportList({ importList: l })).importList, onSuccess }),
    update: useMutation({ mutationFn: async (l: ImportList) => (await c().updateImportList({ importList: l })).importList, onSuccess }),
    remove: useMutation({ mutationFn: async (id: string) => c().deleteImportList({ id }), onSuccess }),
    sync: useMutation({
      mutationFn: async (id: string) => (await c().syncImportList({ id })).added,
      onSuccess: () => Promise.all([onSuccess(), qc.invalidateQueries({ queryKey: serverKey(server.id, "items") })]),
    }),
  };
}

/** The subjects the list sources follow, by the pages that offer following. */
export const followSubjects = { person: ListSubject.PERSON, studio: ListSubject.STUDIO, collection: ListSubject.COLLECTION } as const;

/** The item kind of a list source's titles: series when it lists only series. */
export function listKind(kinds: MediaKind[]): ItemKind {
  if (kinds.length > 0 && kinds.every((k) => k === MediaKind.JAV)) return ItemKind.JAV;
  return kinds.length > 0 && kinds.every((k) => k === MediaKind.SERIES) ? ItemKind.SERIES : ItemKind.MOVIE;
}

/**
 * The import list following a subject through a source: the subject's
 * external ID of the source's provider as its "id" parameter, monitoring
 * what it adds as wanted.
 */
export function followList(
  source: { pluginId: string; source?: { id: string; name: string; kinds: MediaKind[] } },
  subject: { id: string; name: string; externalId: string },
  target: { libraryId: string; qualityProfileId: string; search: boolean },
): MessageInitShape<typeof ImportListSchema> {
  return {
    kind: listKind(source.source?.kinds ?? []),
    name: `${subject.name} · ${source.source?.name ?? ""}`,
    pluginId: source.pluginId,
    source: source.source?.id ?? "",
    paramsJson: { id: JSON.stringify(subject.externalId) },
    subjectId: subject.id,
    libraryId: target.libraryId,
    qualityProfileId: target.qualityProfileId,
    monitor: ImportListMonitor.WANTED,
    searchOnAdd: target.search,
    enabled: true,
  };
}

/** The metadata candidates of a status, or of an item. */
export function useCandidates(server: ServerEntry | undefined, status: CandidateStatus, itemId?: string) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "review", status, itemId ?? ""),
    queryFn: async () => servers.client(MetadataReviewService, server!).listCandidates(itemId ? { status, itemId } : { status }),
    enabled: !!server,
  });
}

/** Accepting or rejecting a metadata candidate. */
export function useReviewCandidate(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (v: { id: string; accept: boolean; matchId?: string }) =>
      (await servers.client(MetadataReviewService, server).reviewCandidate(v.matchId ? v : { id: v.id, accept: v.accept })).candidate,
    onSuccess: () =>
      Promise.all([qc.invalidateQueries({ queryKey: serverKey(server.id, "review") }), qc.invalidateQueries({ queryKey: serverKey(server.id, "items") })]),
  });
}

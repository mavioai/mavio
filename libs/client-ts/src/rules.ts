// The rules of Chinese releases and metadata (docs/chinese.md): title
// rules, which rewrite releases' titles before they are parsed, and
// library rules, which choose where an added movie or series goes.
import { LibraryRuleService, type LibraryRule } from "@mavio/proto/mavio/acquisition/v1/library_rule_pb";
import { type TestTitleRulesRequestSchema, TitleRuleService, type TitleRule } from "@mavio/proto/mavio/acquisition/v1/title_rule_pb";
import type { MessageInitShape } from "@bufbuild/protobuf";
import type { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { serverKey, useServersStore } from "./hooks.ts";
import { useEntries } from "./profiles.ts";
import type { ServerEntry } from "./servers.ts";

/** The title rules of every title, in order, or of one title when itemId is set. */
export function useTitleRules(server: ServerEntry, itemId = "") {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(TitleRuleService, server);
  const name = itemId ? `titleRules:${itemId}` : "titleRules";
  // Unset, not empty, for the global rules: the field has presence, and an
  // empty ID is no UUID.
  const scope = itemId || undefined;
  const entries = useEntries(
    server,
    name,
    async () => (await c().listTitleRules({ itemId: scope })).rules,
    (rule: TitleRule) => c().createTitleRule({ rule }),
    (rule: TitleRule) => c().updateTitleRule({ rule }),
    (id: string) => c().deleteTitleRule({ id }),
  );
  return {
    ...entries,
    reorder: useMutation({
      mutationFn: (ids: string[]) => c().reorderTitleRules({ itemId: scope, ids }),
      onSuccess: (r) => qc.setQueryData(serverKey(server.id, "acquisition", name), r.rules),
    }),
  };
}

/** Tests a release's title against the title rules, or against lines not yet saved. */
export function useTestTitleRules(server: ServerEntry) {
  const servers = useServersStore();
  return useMutation({
    mutationFn: (req: MessageInitShape<typeof TestTitleRulesRequestSchema>) =>
      servers.client(TitleRuleService, server).testTitleRules(req),
  });
}

/** The library rules, by kind and position, and the presets to create rules from. */
export function useLibraryRules(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(LibraryRuleService, server);
  const queryKey = serverKey(server.id, "acquisition", "libraryRules");
  const onSettled = () => qc.invalidateQueries({ queryKey });
  return {
    list: useQuery({ queryKey, queryFn: () => c().listLibraryRules({}) }),
    create: useMutation({ mutationFn: (rule: LibraryRule) => c().createLibraryRule({ rule }), onSettled }),
    update: useMutation({ mutationFn: (rule: LibraryRule) => c().updateLibraryRule({ rule }), onSettled }),
    remove: useMutation({ mutationFn: (id: string) => c().deleteLibraryRule({ id }), onSettled }),
    reorder: useMutation({ mutationFn: ({ kind, ids }: { kind: ItemKind; ids: string[] }) => c().reorderLibraryRules({ kind, ids }), onSettled }),
  };
}

/** Where a title would go when added: the library and profile of the first library rule that holds, else of the request settings. */
export function useLibraryRuleMatch(server: ServerEntry, kind: ItemKind, tmdbId: number, enabled = true) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "acquisition", "libraryRuleMatch", kind, tmdbId),
    queryFn: () => servers.client(LibraryRuleService, server).matchLibraryRule({ kind, tmdbId }),
    enabled: enabled && tmdbId > 0,
  });
}

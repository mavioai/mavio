// External account linking for plugins declaring CAPABILITY_ACCOUNT_LINK
// (docs/plugins.md §8.18): per-user and family shared external service logins
// (QR code, Device Code, OAuth URL, SMS, Token and Cookie import).
import {
  AccountLinkService,
  type LinkedAccount,
  type LinkedAccountLoginState,
} from "@mavio/proto/mavio/user/v1/account_link_pb";
import { AccountLoginStepStatus } from "@mavio/proto/mavio/plugin/v1/account_link_pb";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { serverKey, useServersStore } from "./hooks.ts";
import type { ServerEntry } from "./servers.ts";

/** Linkable external accounts on server, optionally filtered by category (e.g. "music"). */
export function useLinkedAccounts(server: ServerEntry | undefined, category = "") {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "linkedAccounts", server?.userId, category),
    queryFn: async (): Promise<LinkedAccount[]> =>
      (await servers.client(AccountLinkService, server!).listLinkedAccounts({ category })).accounts,
    enabled: !!server,
    staleTime: 30_000,
  });
}

/** Mutations for starting/answering/canceling logins, verifying, disconnecting, and toggling shared fallback. */
export function useLinkedAccountActions(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(AccountLinkService, server);
  const invalidate = () => qc.invalidateQueries({ queryKey: serverKey(server.id, "linkedAccounts") });
  return {
    startLogin: useMutation({
      mutationFn: (v: { pluginId: string; provider: string; method: string; shared?: boolean }) =>
        c().startLinkedAccountLogin({
          pluginId: v.pluginId,
          provider: v.provider,
          method: v.method,
          shared: !!v.shared,
        }),
      onSuccess: invalidate,
    }),
    answerLogin: useMutation({
      mutationFn: (v: { loginId: string; promptId: string; value: string }) => c().answerLinkedAccountLogin(v),
      onSuccess: invalidate,
    }),
    cancelLogin: useMutation({
      mutationFn: (loginId: string) => c().cancelLinkedAccountLogin({ loginId }),
    }),
    disconnect: useMutation({
      mutationFn: (v: { pluginId: string; provider: string; shared?: boolean }) =>
        c().disconnectLinkedAccount({ pluginId: v.pluginId, provider: v.provider, shared: !!v.shared }),
      onSuccess: invalidate,
    }),
    verify: useMutation({
      mutationFn: async (v: { pluginId: string; provider: string; shared?: boolean }) =>
        (await c().verifyLinkedAccount({ pluginId: v.pluginId, provider: v.provider, shared: !!v.shared })).account,
      onSuccess: invalidate,
    }),
    setSharedFallback: useMutation({
      mutationFn: (v: { pluginId: string; provider: string; allowSharedFallback: boolean }) =>
        c().setSharedAccountFallback(v),
      onSuccess: invalidate,
    }),
  };
}

/** Streams sanitized login state updates for loginId until it reaches a terminal state or unmounts. */
export function useLinkedAccountLogin(
  server: ServerEntry,
  loginId: string | undefined,
  initial?: LinkedAccountLoginState,
) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const [state, setState] = useState<{ login?: LinkedAccountLoginState; error?: unknown }>({ login: initial });

  useEffect(() => {
    setState({ login: initial });
    if (!loginId) return;
    const abort = new AbortController();
    void (async () => {
      try {
        for await (const msg of servers
          .client(AccountLinkService, server)
          .watchLinkedAccountLogin({ loginId }, { signal: abort.signal })) {
          if (msg.state) {
            setState({ login: msg.state });
            if (msg.state.status === AccountLoginStepStatus.SUCCEEDED) {
              void qc.invalidateQueries({ queryKey: serverKey(server.id, "linkedAccounts") });
            }
          }
        }
      } catch (error) {
        if (!abort.signal.aborted) setState((s) => ({ ...s, error }));
      }
      if (!abort.signal.aborted) {
        void qc.invalidateQueries({ queryKey: serverKey(server.id, "linkedAccounts") });
      }
    })();
    return () => abort.abort();
  }, [servers, server.id, loginId, qc]);

  return state;
}

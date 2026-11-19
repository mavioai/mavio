// The AI gateway of a server (docs/clients.md §6.3.13): its providers,
// their credentials — API keys, and OAuth logins followed as they run —
// and their models; and the users' conversations with the models
// (§6.3.26), each user's own, their answers streamed as the model writes
// them, with who may keep them.
import { Code, ConnectError } from "@connectrpc/connect";
import { AiConversationService, AiProviderService, type WatchAiLoginResponse } from "@mavio/proto/mavio/system/v1/ai_pb";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";

import { serverKey, useServersStore } from "./hooks.ts";
import type { ServerEntry } from "./servers.ts";

/** Whether an error says that no AI gateway plugin runs. */
export function isNoAiGateway(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.FailedPrecondition;
}

/** The AI providers, with how they authenticate and whether they can be used. */
export function useAiProviders(server: ServerEntry) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "ai", "providers"),
    queryFn: async () => (await servers.client(AiProviderService, server).listAiProviders({})).providers,
    retry: (count, err) => !isNoAiGateway(err) && count < 3,
  });
}

/**
 * The models of the AI providers, or of one; with available, only those
 * of providers that can be used. None when no AI gateway plugin runs.
 */
export function useAiModels(server: ServerEntry, available: boolean, provider = "") {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "ai", "models", available, provider),
    queryFn: async () => {
      try {
        return (await servers.client(AiProviderService, server).listAiModels({ available, provider })).models;
      } catch (e) {
        if (isNoAiGateway(e)) return [];
        throw e;
      }
    },
  });
}

/** What can be done to the providers' credentials, each refreshing the providers and models when done. */
export function useAiActions(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(AiProviderService, server);
  const onSuccess = () => qc.invalidateQueries({ queryKey: serverKey(server.id, "ai") });
  return {
    setApiKey: useMutation({ mutationFn: (v: { provider: string; key: string }) => c().setAiApiKey(v), onSuccess }),
    logout: useMutation({ mutationFn: (provider: string) => c().logoutAi({ provider }), onSuccess }),
    startLogin: useMutation({ mutationFn: async (provider: string) => (await c().startAiLogin({ provider })).loginId }),
    answer: useMutation({ mutationFn: (v: { loginId: string; promptId: string; value: string }) => c().answerAiLogin(v) }),
    cancel: useMutation({ mutationFn: (loginId: string) => c().cancelAiLogin({ loginId }) }),
  };
}

/**
 * A login's state as it runs, followed until it ends or the component
 * unmounts; the providers and models are refreshed when it ends.
 */
export function useAiLogin(server: ServerEntry, loginId: string | undefined) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const [state, setState] = useState<{ login?: WatchAiLoginResponse; error?: unknown }>({});
  useEffect(() => {
    setState({});
    if (!loginId) return;
    const abort = new AbortController();
    void (async () => {
      try {
        for await (const login of servers.client(AiProviderService, server).watchAiLogin({ loginId }, { signal: abort.signal })) setState({ login });
      } catch (error) {
        if (!abort.signal.aborted) setState((s) => ({ ...s, error }));
      }
      if (!abort.signal.aborted) void qc.invalidateQueries({ queryKey: serverKey(server.id, "ai") });
    })();
    return () => abort.abort();
    // The stream restarts only for another login or server.
  }, [servers, server.id, loginId, qc]);
  return state;
}

/**
 * Who may keep conversations with the models, and whether the user may;
 * not asked when disabled.
 */
export function useAiConversationSettings(server: ServerEntry | undefined) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server?.id ?? "", "ai", "conversationSettings", server?.userId),
    queryFn: async () => servers.client(AiConversationService, server!).getAiConversationSettings({}),
    enabled: !!server,
    staleTime: 60_000,
    // A server without the conversations' settings allows none.
    retry: false,
  });
}

/** Changing who may keep conversations and the model given adult content, an administrator's: the whole settings. */
export function useUpdateAiConversationSettings(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (settings: { allUsers: boolean; adultModel: string }) =>
      servers.client(AiConversationService, server).updateAiConversationSettings({ settings }),
    onSuccess: () => qc.invalidateQueries({ queryKey: serverKey(server.id, "ai", "conversationSettings") }),
  });
}

/**
 * The models a conversation can be started with, those of the providers
 * that can be used, with the providers' names; none when no AI gateway
 * plugin runs.
 */
export function useAiConversationModels(server: ServerEntry) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "ai", "models", "conversations"),
    queryFn: async () => {
      try {
        return await servers.client(AiConversationService, server).listAiConversationModels({});
      } catch (e) {
        if (isNoAiGateway(e)) return { models: [], providerNames: {} as Record<string, string> };
        throw e;
      }
    },
  });
}

/** The conversations with the models the user sees, newest first: an administrator's everyone's, another user's their own. */
export function useAiConversations(server: ServerEntry) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "ai", "conversations", "list"),
    queryFn: async () => (await servers.client(AiConversationService, server).listAiConversations({})).conversations,
    retry: (count, err) => !isNoAiGateway(err) && count < 3,
  });
}

/** A conversation with its messages. */
export function useAiConversation(server: ServerEntry, id: string) {
  const servers = useServersStore();
  return useQuery({
    queryKey: serverKey(server.id, "ai", "conversations", "one", id),
    queryFn: async () => servers.client(AiConversationService, server).getAiConversation({ id }),
  });
}

/** Starting and deleting conversations, each refreshing them. */
export function useAiConversationActions(server: ServerEntry) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const c = () => servers.client(AiConversationService, server);
  const list = () => qc.invalidateQueries({ queryKey: serverKey(server.id, "ai", "conversations", "list") });
  return {
    create: useMutation({
      mutationFn: async (v: { provider: string; model: string; instructions: string; title: string }) => (await c().createAiConversation(v)).conversation!,
      onSuccess: list,
    }),
    // The deleted conversation goes from the cache rather than being fetched again.
    remove: useMutation({
      mutationFn: (id: string) => c().deleteAiConversation({ id }),
      onSuccess: (_, id) => {
        qc.removeQueries({ queryKey: serverKey(server.id, "ai", "conversations", "one", id) });
        return list();
      },
    }),
  };
}

/** A message being answered: its text and the answer so far. */
export interface AiExchange {
  text: string;
  answer: string;
  error?: unknown;
}

/**
 * Sends messages to a conversation, with the one being answered and its
 * answer as the model writes it; the conversation is refreshed with both
 * once answered, or with what was kept of them once failed. A failed
 * message keeps its error until it is sent again, as a new message, or
 * another is sent.
 */
export function useAiSend(server: ServerEntry, id: string) {
  const servers = useServersStore();
  const qc = useQueryClient();
  const [exchange, setExchange] = useState<AiExchange>();
  const current = useRef("");
  const send = useCallback(
    async (text: string) => {
      const requestId = crypto.randomUUID();
      current.current = requestId;
      const mine = () => current.current === requestId;
      const refresh = () => qc.invalidateQueries({ queryKey: serverKey(server.id, "ai", "conversations") });
      setExchange({ text, answer: "" });
      try {
        for await (const m of servers.client(AiConversationService, server).sendAiMessage({ conversationId: id, text, requestId }))
          if (m.event.case === "text" && mine()) setExchange({ text, answer: m.event.value });
        await refresh();
        if (mine()) setExchange(undefined);
      } catch (error) {
        await refresh();
        if (mine()) setExchange({ text, answer: "", error });
      }
    },
    [servers, server, id, qc],
  );
  const retry = useCallback(() => exchange && send(exchange.text), [send, exchange]);
  return { exchange, send, retry, sending: !!exchange && exchange.error === undefined };
}

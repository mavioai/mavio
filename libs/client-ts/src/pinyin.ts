// Pinyin on the television's on-screen keyboard (docs/tv.md §6.4): the
// letters typed in its Chinese mode are converted by a server into Chinese
// candidates, its own library's titles first.
import { ItemService, type PinyinCandidate } from "@mavio/proto/mavio/library/v1/item_pb";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { serverKey, useServersStore } from "./hooks.ts";
import type { ServerEntry } from "./servers.ts";

/** How long the pinyin rests before it is converted, in milliseconds. */
export const pinyinDelay = 100;

/** The most pinyin a server converts at once. */
export const pinyinMaxLength = 64;

/** A server's candidates for some pinyin. */
export interface PinyinAnswer {
  input: string;
  candidates: PinyinCandidate[];
}

/**
 * The candidates of an answer that convert the start of input: all of them
 * when it answered input or a start of it, as the pinyin is typed on; when
 * it answered a longer input that input starts, as letters are deleted,
 * those that consume no more than input has; none otherwise.
 */
export function pinyinCandidatesFor(input: string, answer: PinyinAnswer | undefined): PinyinCandidate[] {
  if (!answer || input === "") return [];
  const asked = answer.input;
  if (input.startsWith(asked)) return answer.candidates;
  if (asked.startsWith(input)) return answer.candidates.filter((c) => c.consumed > 0 && c.consumed <= input.length);
  return [];
}

/**
 * The candidates a server converts pinyin into, best first, asked once it
 * rests for pinyinDelay, the latest answer winning; none while there is
 * no server, nothing to convert, or the server fails.
 */
export function usePinyinCandidates(server: ServerEntry | undefined, pinyin: string): PinyinCandidate[] {
  const servers = useServersStore();
  const input = pinyin.slice(0, pinyinMaxLength);
  const [asked, setAsked] = useState(input);
  useEffect(() => {
    const h = setTimeout(() => setAsked(input), pinyinDelay);
    return () => clearTimeout(h);
  }, [input]);
  const answer = useQuery({
    queryKey: serverKey(server?.id ?? "", "pinyin", asked),
    queryFn: async (): Promise<PinyinAnswer> => ({
      input: asked,
      candidates: (await servers.client(ItemService, server!).convertPinyin({ input: asked })).candidates,
    }),
    enabled: server !== undefined && /^[a-z']+$/.test(asked),
    staleTime: 5 * 60_000,
    placeholderData: keepPreviousData,
    retry: false,
  });
  return answer.isError ? [] : pinyinCandidatesFor(input, answer.data);
}

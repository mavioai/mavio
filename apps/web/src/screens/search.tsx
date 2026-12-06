// Search asks every server at once and lists the results by server
// (docs/clients.md §5.4), and the server that discovers for titles to
// request (§6.3.28). A search runs when it is confirmed; on the
// television it runs as the on-screen keyboard types, beside the results
// in rows by kind, which show the servers' popular searches while nothing
// is typed (docs/tv.md §6.4); in its Chinese mode the keyboard's letters
// are pinyin, which a server converts into candidates to pick. Opening a result records its search on its server.
import {
  artwork,
  type SearchResults,
  type ServerEntry,
  titlesOf,
  useDiscovery,
  useHome,
  usePinyinCandidates,
  usePopularSearches,
  useRecordSearch,
  useSearch,
  useSearchAgain,
  useSearchTitles,
  useSignedIn,
} from "@mavio/client-ts";
import type { DiscoveredTitle } from "@mavio/proto/mavio/acquisition/v1/discover_pb";
import { CreditKind, ImageKind, ItemKind, type PersonCount, type PinyinCandidate } from "@mavio/proto/mavio/library/v1/item_pb";
import { getRouteApi, useNavigate } from "@tanstack/react-router";
import { type CSSProperties, type KeyboardEvent, type MouseEvent, useEffect, useRef, useState } from "react";

import { discoverLanguage, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { setPrefs, usePrefs, useWidthClass } from "../prefs.ts";
import { ItemCard, Loading, Shelf, StatusView } from "../ui.tsx";
import { PersonTile } from "./credits.tsx";
import { tmdbOf, TitleCard } from "./discover.tsx";
import { SectionView } from "./home.tsx";

const route = getRouteApi("/search");

export function SearchScreen() {
  const { tv } = usePrefs();
  return tv ? <TvSearch /> : <StandardSearch />;
}

/** The search of the phone and desktop layouts: a field, confirmed with Return. */
function StandardSearch() {
  const { q = "" } = route.useSearch();
  const navigate = useNavigate();
  const [text, setText] = useState(q);
  useEffect(() => setText(q), [q]);
  const { sidebar } = usePrefs();
  // The expanded sidebar has the field already.
  const field = !(useWidthClass() === "expanded" && sidebar);
  const results = useSearch(q);
  const again = useSearchAgain();
  // Opened with nothing to search, focus goes to the sidebar's field where it stands for the page's.
  useEffect(() => {
    if (!field && q === "") document.querySelector<HTMLInputElement>("[data-search-box]")?.focus();
  }, [field, q]);
  return (
    <div className="pt-4 pb-6" data-page-title={t("nav.search")}>
      {field && (
        <form
          role="search"
          className="px-margin pb-2"
          onSubmit={(e) => {
            e.preventDefault();
            // Results are kept, coming back to them; confirming the query again searches again.
            if (text.trim() === q && q !== "") again(q);
            else void navigate({ to: "/search", search: { q: text.trim() || undefined } });
          }}
        >
          <label className="flex min-h-12 items-center gap-3 rounded-lg bg-surface-raised px-4">
            <Icon name="search" className="text-text-secondary" />
            <input
              type="search"
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder={t("search.placeholder")}
              aria-label={t("nav.search")}
              autoFocus={q === ""}
              enterKeyHint="search"
              className="w-full bg-transparent type-body outline-none placeholder:text-text-tertiary"
            />
          </label>
        </form>
      )}
      {q === "" && !field ? (
        <StatusView icon="search" title={t("search.placeholder")} />
      ) : (
        <Results q={q} results={results} tv={false} />
      )}
    </div>
  );
}

const keys = [..."abcdefghijklmnopqrstuvwxyz1234567890"];

/** The key focus starts on: the middle of the letters' middle row, "o". */
const middleKey = keys.indexOf("o");

/** Whether a key press is the remote's Back (back.ts). */
function isBack(e: KeyboardEvent): boolean {
  return (e.key === "Escape" || e.key === "Backspace") && !e.metaKey && !e.ctrlKey && !e.altKey;
}

/**
 * The television's search: on the left the query, space, delete, clear
 * and the mode, and a keyboard of letters and digits; in the Chinese mode,
 * the letters typed are pinyin, pending, and the candidates it converts
 * into show above the keys, to pick; on the right, the popular
 * searches while the query is empty, or Home's rows where there are none,
 * and the results as it is typed.
 */
function TvSearch() {
  const { q = "" } = route.useSearch();
  const navigate = useNavigate();
  const [text, setText] = useState(q);
  // While an input method composes, the marked text from where it began
  // shows underlined, and nothing is searched.
  const [marked, setMarked] = useState<number>();
  // In the Chinese mode, the pinyin typed and not yet converted, which
  // shows underlined after the query.
  const { tvKeyboard } = usePrefs();
  const chinese = tvKeyboard === "chinese";
  const [pinyin, setPinyin] = useState("");
  const candidates = usePinyinCandidates(useSignedIn()[0], pinyin);
  // The URL follows the query after a pause, so that results are linkable,
  // and the query follows the URL when it changes otherwise, going back.
  const pushed = useRef(q);
  useEffect(() => {
    if (q !== pushed.current) {
      setText(q);
      setPinyin("");
    }
    pushed.current = q;
  }, [q]);
  useEffect(() => {
    if (marked !== undefined || pinyin !== "") return;
    const h = setTimeout(() => {
      if (text.trim() === q) return;
      pushed.current = text.trim();
      void navigate({ to: "/search", search: { q: text.trim() || undefined }, replace: true });
    }, 300);
    return () => clearTimeout(h);
  }, [text, q, navigate, marked, pinyin]);
  const results = useSearch(q);
  const keyboard = useRef<HTMLDivElement>(null);
  const right = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLInputElement>(null);
  const candidateRow = useRef<HTMLDivElement>(null);
  // The key focused last, which focus returns to from the right.
  const lastKey = useRef<HTMLElement>(null);
  const toKeyboard = () => {
    const keys = keyboard.current?.querySelectorAll<HTMLElement>("[data-key]");
    const el = lastKey.current?.isConnected ? lastKey.current : keys?.[middleKey];
    el?.focus({ preventScroll: true });
  };
  // New results show from the top and their rows from their start.
  useEffect(() => {
    if (right.current?.contains(document.activeElement)) return;
    window.scrollTo({ top: 0 });
  }, [q]);
  // A popular search runs at once, and focus goes to the keyboard, as its
  // button gives way to the results.
  const pick = (query: string) => {
    setText(query);
    setPinyin("");
    pushed.current = query;
    void navigate({ to: "/search", search: { q: query }, replace: true });
    toKeyboard();
  };
  // Focus goes to the first candidate of the pinyin left once they show.
  const toCandidates = useRef(false);
  // The pending pinyin goes into the query as typed: switching to
  // letters, typing a digit, or typing on a computer's keyboard.
  const commitPinyin = () => {
    if (pinyin === "") return;
    setText((s) => s + pinyin);
    setPinyin("");
  };
  const type = (c: string) => {
    toCandidates.current = false;
    if (chinese && c >= "a" && c <= "z") {
      setPinyin((s) => s + c);
      return;
    }
    commitPinyin();
    setText((s) => s + c);
  };
  const erase = () => {
    toCandidates.current = false;
    if (pinyin !== "") setPinyin((s) => s.slice(0, -1));
    else setText((s) => [...s].slice(0, -1).join(""));
  };
  // A candidate goes into the query in place of the pinyin it consumes.
  const choose = (c: PinyinCandidate, fromRow: boolean) => {
    const rest = pinyin.slice(Math.min(Math.max(c.consumed, 1), pinyin.length)).replace(/^'/, "");
    setText((s) => s + c.text);
    setPinyin(rest);
    if (!fromRow) return;
    toKeyboard();
    toCandidates.current = rest !== "";
  };
  useEffect(() => {
    const row = candidateRow.current;
    if (!row) return;
    if (!row.contains(document.activeElement)) row.scrollLeft = 0;
    if (!toCandidates.current) return;
    toCandidates.current = false;
    if (document.activeElement === lastKey.current || document.activeElement === document.body) {
      row.querySelector<HTMLElement>("button")?.focus({ preventScroll: true });
    }
  }, [candidates]);
  const toggleMode = () => {
    commitPinyin();
    setPrefs({ tvKeyboard: chinese ? "letters" : "chinese" });
  };
  // OK on the query opens the system's virtual keyboard, which focus alone
  // leaves closed on a television; its own Enter (Search) closes it and
  // searches at once.
  const onFieldKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== "Enter" || e.nativeEvent.isComposing || e.metaKey || e.ctrlKey || e.altKey) return;
    e.preventDefault();
    e.stopPropagation();
    commitPinyin();
    if (virtualKeyboardShown()) {
      hideVirtualKeyboard(e.currentTarget);
      pushed.current = text.trim();
      void navigate({ to: "/search", search: { q: text.trim() || undefined }, replace: true });
    } else {
      showVirtualKeyboard(e.currentTarget);
    }
  };
  const focusField = () => {
    const el = field.current;
    if (!el) return;
    el.focus({ preventScroll: true });
    el.setSelectionRange(el.value.length, el.value.length);
  };
  // Back never deletes: it leaves the page, the query kept (back.ts). A
  // computer's keyboard types into the query, which takes its input
  // methods' composing as well: a key pressed on the keyboard's keys moves
  // focus to it, which the character then goes to, after the pending pinyin.
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing || e.key === "Process" || (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey)) commitPinyin();
    if (e.nativeEvent.isComposing || e.key === "Process") {
      // The input method's own keys, as its arrows and Escape, never move focus or go back.
      e.stopPropagation();
      if (e.target !== field.current) focusField();
      return;
    }
    if (e.metaKey || e.ctrlKey || e.altKey || e.target === field.current) return;
    if (e.key.length === 1) focusField();
  };
  // Back from the right returns to the keyboard.
  const onRightKeyDown = (e: KeyboardEvent) => {
    if (!isBack(e) || e.defaultPrevented) return;
    e.preventDefault();
    e.stopPropagation();
    toKeyboard();
  };
  const key = "tv-pill flex items-center justify-center rounded-lg bg-fill type-headline";
  return (
    <div className="flex items-start gap-gutter overflow-x-clip pl-margin">
      <div
        ref={keyboard}
        role="search"
        data-focus-region
        onKeyDown={onKeyDown}
        onFocus={(e) => {
          if (e.target instanceof HTMLElement && e.target.matches("[data-key], [data-control]")) lastKey.current = e.target;
        }}
        className="sticky top-12 flex w-[clamp(300px,30vw,480px)] shrink-0 flex-col gap-4"
      >
        <div aria-live="polite" className="relative flex min-h-16 items-center gap-3 rounded-lg bg-surface-raised px-5 has-[input:focus]:shadow-[0_0_0_3px_#fff]">
          <Icon name="search" className="shrink-0 text-text-secondary" />
          {/* The caret shows where the keyboard types, wherever focus is. */}
          <span aria-hidden className="flex min-w-0 flex-1 items-center type-title3">
            <span className="truncate whitespace-pre">
              {marked === undefined ? (
                text
              ) : (
                <>
                  {text.slice(0, marked)}
                  <span className="underline">{text.slice(marked)}</span>
                </>
              )}
              {pinyin && <span className="underline">{pinyin}</span>}
            </span>
            <span className="caret mx-px h-[1.1em] w-0.5 shrink-0 rounded-full bg-accent" />
            {!text && !pinyin && <span className="truncate text-text-tertiary">{t("search.placeholder")}</span>}
          </span>
          {/* What a computer's keyboard and its input methods type into, over the query it shows; its caret stays at the end. */}
          <input
            ref={field}
            type="text"
            data-tv-direct
            {...{ virtualkeyboardpolicy: "manual" }}
            onKeyDown={onFieldKeyDown}
            onClick={(e) => showVirtualKeyboard(e.currentTarget)}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onCompositionStart={(e) => setMarked(e.currentTarget.selectionStart ?? e.currentTarget.value.length)}
            onCompositionEnd={(e) => {
              setMarked(undefined);
              setText(e.currentTarget.value);
            }}
            onSelect={(e) => {
              const el = e.currentTarget;
              if (marked === undefined && el.selectionStart !== el.value.length) el.setSelectionRange(el.value.length, el.value.length);
            }}
            aria-label={t("nav.search")}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            enterKeyHint="search"
            className="absolute inset-0 size-full cursor-default rounded-lg opacity-0"
          />
        </div>
        {/* The candidates of the pending pinyin, best first, in a row that scrolls as focus moves along it. */}
        {pinyin !== "" && candidates.length > 0 && (
          <div
            ref={candidateRow}
            role="group"
            aria-label={t("search.candidates")}
            className="scroll-row flex snap-none gap-2 overflow-x-auto"
          >
            {candidates.map((c, i) => (
              <button
                key={`${i}/${c.text}`}
                type="button"
                onClick={() => choose(c, true)}
                className="tv-pill flex h-12 shrink-0 items-center rounded-full bg-fill px-4 type-headline"
              >
                {c.text}
              </button>
            ))}
          </div>
        )}
        <div className="grid grid-cols-4 gap-2">
          <button
            type="button"
            data-control
            onClick={() => {
              if (pinyin === "") type(" ");
              else if (candidates.length > 0) choose(candidates[0], false);
              else commitPinyin();
            }}
            className={`${key} h-14`}
          >
            {t("search.space")}
          </button>
          <button type="button" data-control onClick={erase} className={`${key} h-14`}>
            {t("search.backspace")}
          </button>
          <button
            type="button"
            data-control
            onClick={() => {
              setText("");
              setPinyin("");
            }}
            className={`${key} h-14`}
          >
            {t("search.clear")}
          </button>
          <button type="button" data-control onClick={toggleMode} className={`${key} h-14`}>
            {chinese ? t("search.chineseMode") : t("search.letterMode")}
          </button>
        </div>
        <div className="grid grid-cols-6 gap-2">
          {/* The page has no tabs, so focus starts on the keyboard, in its middle. */}
          {keys.map((c, i) => (
            <button
              key={c}
              type="button"
              data-key
              autoFocus={i === middleKey}
              data-tv-initial={i === middleKey ? "" : undefined}
              onClick={() => type(c)}
              className={`${key} aspect-square uppercase`}
            >
              {c}
            </button>
          ))}
        </div>
      </div>
      {/* Its rows keep only a little room for a focused card to grow,
          scroll to it by focus without snapping, and are clipped at the
          keyboard's side, never covering it nor covered by it. */}
      <div
        ref={right}
        data-focus-region
        onKeyDown={onRightKeyDown}
        className="min-w-0 flex-1 overflow-x-clip pb-32 [&_.scroll-row]:snap-none"
        style={{ "--mavio-layout-margin": "24px" } as CSSProperties}
      >
        {q === "" ? <Suggestions onPick={pick} /> : <Results key={q} q={q} results={results} tv />}
      </div>
    </div>
  );
}

/**
 * What the television shows while nothing is searched: the servers'
 * popular searches, or Home's rows while they have none.
 */
function Suggestions({ onPick }: { onPick: (query: string) => void }) {
  const popular = usePopularSearches();
  if (popular.pending) return null;
  if (popular.queries.length === 0) return <HomeRows />;
  return (
    <section className="px-margin py-3">
      <h2 className="mb-3 type-title3">{t("search.popular")}</h2>
      <div className="flex flex-wrap gap-3">
        {popular.queries.map((query) => (
          <button
            key={query}
            type="button"
            onClick={() => onPick(query)}
            className="tv-pill flex h-14 max-w-full items-center gap-2 rounded-full bg-fill px-5 type-headline"
          >
            <Icon name="search" size={20} className="shrink-0 text-text-secondary" />
            <span className="truncate">{query}</span>
          </button>
        ))}
      </div>
    </section>
  );
}

/** Home's rows. */
function HomeRows() {
  const sections = useHome();
  const several = useSignedIn().length > 1;
  return sections.map((s) => <SectionView key={s.id} section={s} several={several} />);
}

/** The rows the television shows a server's items in, by kind, and the shape of each row's cards. */
const kindRows = [
  { title: "search.movies", shape: "poster" },
  { title: "search.series", shape: "poster" },
  { title: "search.episodes", shape: "thumb" },
  { title: "search.more", shape: "poster" },
] as const;

/** The row of kindRows an item's kind goes in: movies, series, episodes, or more. */
function rowOf(kind: ItemKind): number {
  switch (kind) {
    case ItemKind.MOVIE:
    case ItemKind.JAV:
      return 0;
    case ItemKind.SERIES:
      return 1;
    case ItemKind.EPISODE:
      return 2;
    default:
      return 3;
  }
}

/** Whether Discover's title is one to show on the television: with a poster, and rated by enough people or popular enough. */
function notable(title: DiscoveredTitle): boolean {
  return title.posterUrl !== "" && (title.voteCount >= 5 || title.popularity >= 3);
}

/**
 * The results of each server, its people after its items: on the
 * television in rows by kind, else in a row each; then Discover's.
 */
function Results({ q, results, tv }: { q: string; results: SearchResults[]; tv: boolean }) {
  const several = useSignedIn().length > 1;
  // The titles the first server that discovers finds, to request.
  const discovery = useDiscovery(discoverLanguage);
  const found = useSearchTitles(discovery.catalogs.length > 0 ? discovery.server : undefined, q, discoverLanguage);
  const all = titlesOf(found.data?.pages);
  const titles = tv ? all.filter(notable) : all;
  const record = useRecordSearch();
  // Opening one of a server's results records the search there.
  const opened = (server: ServerEntry) => (e: MouseEvent) => {
    if (e.target instanceof Element && e.target.closest("a[href]")) record(server, q);
  };
  if (q === "") return null;
  const searching = results.some((r) => r.pending) || discovery.pending || found.isLoading;
  const shown = results.some((r) => !r.pending && (r.items.length > 0 || r.people.length > 0 || r.error)) || titles.length > 0;
  // One spinner while nothing is drawn yet, and No Results once all answered with nothing.
  if (!shown) return searching ? <Loading /> : <StatusView icon="search" title={t("search.noResults")} />;
  return (
    <>
      {results.map(({ server, items, people, pending, error }) => {
        const title = several ? server.name : t("search.server");
        // A server's row shows once it answers with results, never while it searches.
        if (pending) return null;
        if (error) {
          return (
            <p key={server.id} className="flex items-center gap-2 px-margin py-3 type-callout text-text-tertiary">
              <Icon name="offline" size={18} />
              {t("home.serverUnreachable", { server: server.name })}
            </p>
          );
        }
        if (items.length === 0 && people.length === 0) return null;
        const peopleTitle = several ? t("search.peopleOn", { server: server.name }) : t("search.people");
        const peopleRow = people.length > 0 && (
          <Shelf title={peopleTitle}>
            {people.map((p) => (
              <SearchPerson key={p.person!.id} server={server} found={p} className="w-28 shrink-0 snap-start [[data-tv]_&]:w-40" />
            ))}
          </Shelf>
        );
        if (tv) {
          const rows = kindRows.map(() => [] as typeof items);
          for (const item of items) rows[rowOf(item.kind)].push(item);
          return (
            <div key={server.id} className="contents" onClickCapture={opened(server)}>
              {kindRows.map(({ title: kind, shape }, i) =>
                rows[i].length === 0 ? null : (
                  <Shelf key={kind} title={several ? t("search.kindOn", { kind: t(kind), server: server.name }) : t(kind)}>
                    {rows[i].map((item) => (
                      <ItemCard key={item.id} server={server} serverId={server.id} item={item} shape={shape} />
                    ))}
                  </Shelf>
                ),
              )}
              {peopleRow}
            </div>
          );
        }
        return (
          <div key={server.id} className="contents" onClickCapture={opened(server)}>
            {items.length > 0 && (
              <Shelf title={title}>
                {items.map((item) => (
                  <ItemCard key={item.id} server={server} serverId={server.id} item={item} />
                ))}
              </Shelf>
            )}
            {peopleRow}
          </div>
        );
      })}
      {discovery.server && titles.length > 0 && (
        <Shelf title={t("search.discover")}>
          {titles.map((title) => (
            <TitleCard key={`${title.mediaKind}/${tmdbOf(title)}`} serverId={discovery.server!.id} title={title} />
          ))}
        </Shelf>
      )}
    </>
  );
}

/** A person a search finds by name, with the number of the server's items they are credited on. */
function SearchPerson({ server, found, className }: { server: ServerEntry; found: PersonCount; className?: string }) {
  const person = found.person!;
  const credit = {
    name: person.name,
    photo: artwork(server, person, ImageKind.PRIMARY, 240)?.url,
    kind: CreditKind.UNSPECIFIED,
    role: "",
    order: 0,
    personId: person.id,
  };
  return <PersonTile serverId={server.id} credit={credit} label={t("library.itemCount", { count: found.itemCount })} className={className} />;
}

/** The Virtual Keyboard API, where the browser has it (Chromium). */
type VirtualKeyboard = { show(): void; hide(): void; boundingRect: DOMRect };

function virtualKeyboard(): VirtualKeyboard | undefined {
  return (navigator as Navigator & { virtualKeyboard?: VirtualKeyboard }).virtualKeyboard;
}

/** Whether the system's virtual keyboard shows: it reports its room, or takes it from the page. */
function virtualKeyboardShown(): boolean {
  if ((virtualKeyboard()?.boundingRect.height ?? 0) > 0) return true;
  const view = window.visualViewport;
  return view !== null && view.height < window.innerHeight - 120;
}

/** Opens the system's virtual keyboard for a focused field, within the key's user activation. */
function showVirtualKeyboard(el: HTMLInputElement) {
  const vk = virtualKeyboard();
  if (vk) {
    vk.show();
    return;
  }
  // Without the API, focusing again within a user's gesture opens it.
  el.blur();
  el.focus({ preventScroll: true });
}

/** Closes the system's virtual keyboard, leaving focus on the field. */
function hideVirtualKeyboard(el: HTMLInputElement) {
  const vk = virtualKeyboard();
  if (vk) {
    vk.hide();
    return;
  }
  el.blur();
  el.focus({ preventScroll: true });
}

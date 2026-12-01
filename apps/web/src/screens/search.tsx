// Search asks every server at once and lists the results by server
// (docs/clients.md §5.4), and the server that discovers for titles to
// request (§6.3.28). A search runs when it is confirmed; on the
// television it runs as the on-screen keyboard types, beside the results,
// which show the servers' popular searches while nothing is typed
// (docs/tv.md §6.4). Opening a result records its search on its server.
import {
  artwork,
  type SearchResults,
  type ServerEntry,
  titlesOf,
  useDiscovery,
  useHome,
  usePopularSearches,
  useRecordSearch,
  useSearch,
  useSearchAgain,
  useSearchTitles,
  useSignedIn,
} from "@mavio/client-ts";
import { CreditKind, ImageKind, type PersonCount } from "@mavio/proto/mavio/library/v1/item_pb";
import { getRouteApi, useNavigate } from "@tanstack/react-router";
import { type CSSProperties, type KeyboardEvent, type MouseEvent, useEffect, useRef, useState } from "react";

import { discoverLanguage, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs, useWidthClass } from "../prefs.ts";
import { Grid, ItemCard, Loading, Shelf, StatusView } from "../ui.tsx";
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
        <Results q={q} results={results} grid={false} />
      )}
    </div>
  );
}

const keys = [..."abcdefghijklmnopqrstuvwxyz1234567890"];

/**
 * The television's search: on the left the query, space, delete and
 * clear, and a keyboard of letters and digits; on the right, the popular
 * searches while the query is empty, or Home's rows where there are none,
 * and the results as it is typed.
 */
function TvSearch() {
  const { q = "" } = route.useSearch();
  const navigate = useNavigate();
  const [text, setText] = useState(q);
  // The URL follows the query after a pause, so that results are linkable,
  // and the query follows the URL when it changes otherwise, going back.
  const pushed = useRef(q);
  useEffect(() => {
    if (q !== pushed.current) setText(q);
    pushed.current = q;
  }, [q]);
  useEffect(() => {
    const h = setTimeout(() => {
      if (text.trim() === q) return;
      pushed.current = text.trim();
      void navigate({ to: "/search", search: { q: text.trim() || undefined }, replace: true });
    }, 300);
    return () => clearTimeout(h);
  }, [text, q, navigate]);
  const results = useSearch(q);
  const keyboard = useRef<HTMLDivElement>(null);
  // A popular search runs at once, and focus goes to the keyboard, as its
  // button gives way to the results.
  const pick = (query: string) => {
    setText(query);
    pushed.current = query;
    void navigate({ to: "/search", search: { q: query }, replace: true });
    keyboard.current?.querySelector<HTMLElement>("button")?.focus();
  };
  const type = (c: string) => setText((s) => s + c);
  const erase = () => setText((s) => [...s].slice(0, -1).join(""));
  // Within the keyboard back deletes a character, and goes back only once
  // there is none; a keyboard types as well.
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === "Backspace" || e.key === "Escape") {
      if (text === "") return;
      erase();
    } else if (e.key.length === 1) type(e.key);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  const key = "tv-pill flex items-center justify-center rounded-lg bg-fill type-headline";
  return (
    <div className="flex items-start gap-gutter pl-margin">
      <div ref={keyboard} role="search" data-focus-region onKeyDown={onKeyDown} className="sticky top-12 flex w-[clamp(300px,30vw,480px)] shrink-0 flex-col gap-4">
        <div aria-live="polite" className="flex min-h-16 items-center gap-3 rounded-lg bg-surface-raised px-5">
          <Icon name="search" className="shrink-0 text-text-secondary" />
          {/* The caret shows where the keyboard types, wherever focus is. */}
          <span className="flex min-w-0 flex-1 items-center type-title3">
            <span className="truncate whitespace-pre">{text}</span>
            <span aria-hidden className="caret mx-px h-[1.1em] w-0.5 shrink-0 rounded-full bg-accent" />
            {!text && <span className="truncate text-text-tertiary">{t("search.placeholder")}</span>}
          </span>
        </div>
        <div className="grid grid-cols-3 gap-2">
          <button type="button" onClick={() => type(" ")} className={`${key} h-14`}>
            {t("search.space")}
          </button>
          <button type="button" onClick={erase} className={`${key} h-14`}>
            {t("search.backspace")}
          </button>
          <button type="button" onClick={() => setText("")} className={`${key} h-14`}>
            {t("search.clear")}
          </button>
        </div>
        <div className="grid grid-cols-6 gap-2">
          {/* The page has no tabs, so focus starts on the keyboard. */}
          {keys.map((c, i) => (
            <button key={c} type="button" autoFocus={i === 0} onClick={() => type(c)} className={`${key} aspect-square uppercase`}>
              {c}
            </button>
          ))}
        </div>
      </div>
      {/* Its rows and grids keep only a little room for a focused card to grow. */}
      <div data-focus-region className="min-w-0 flex-1" style={{ "--mavio-layout-margin": "24px" } as CSSProperties}>
        {q === "" ? <Suggestions onPick={pick} /> : <Results q={q} results={results} grid />}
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

/** The results of each server, in a row each, or a grid on the television, its people after its items. */
function Results({ q, results, grid }: { q: string; results: SearchResults[]; grid: boolean }) {
  const several = useSignedIn().length > 1;
  // The titles the first server that discovers finds, to request.
  const discovery = useDiscovery(discoverLanguage);
  const found = useSearchTitles(discovery.catalogs.length > 0 ? discovery.server : undefined, q, discoverLanguage);
  const titles = titlesOf(found.data?.pages);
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
        if (grid) {
          return (
            <div key={server.id} className="contents" onClickCapture={opened(server)}>
              {items.length > 0 && (
                <section className="py-3">
                  {several && <h2 className="mb-2 px-margin type-title3">{server.name}</h2>}
                  <Grid>
                    {items.map((item) => (
                      <ItemCard key={item.id} server={server} serverId={server.id} item={item} fluid />
                    ))}
                  </Grid>
                </section>
              )}
              {people.length > 0 && (
                <section className="py-3">
                  <h2 className="mb-3 px-margin type-title3">{peopleTitle}</h2>
                  <div className="grid grid-cols-[repeat(auto-fill,minmax(10rem,1fr))] gap-x-4 gap-y-6 px-margin">
                    {people.map((p) => (
                      <SearchPerson key={p.person!.id} server={server} found={p} />
                    ))}
                  </div>
                </section>
              )}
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
            {people.length > 0 && (
              <Shelf title={peopleTitle}>
                {people.map((p) => (
                  <SearchPerson key={p.person!.id} server={server} found={p} className="w-28 shrink-0 snap-start" />
                ))}
              </Shelf>
            )}
          </div>
        );
      })}
      {discovery.server && titles.length > 0 &&
        (grid ? (
          <section className="py-3">
            <h2 className="mb-2 px-margin type-title3">{t("search.discover")}</h2>
            <Grid>
              {titles.map((title) => (
                <TitleCard key={`${title.mediaKind}/${tmdbOf(title)}`} serverId={discovery.server!.id} title={title} fluid />
              ))}
            </Grid>
          </section>
        ) : (
          <Shelf title={t("search.discover")}>
            {titles.map((title) => (
              <TitleCard key={`${title.mediaKind}/${tmdbOf(title)}`} serverId={discovery.server!.id} title={title} />
            ))}
          </Shelf>
        ))}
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

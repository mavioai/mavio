// Discover (docs/clients.md §6.3.2): the catalogs of the first server that
// discovers, a catalog's titles, and a title with its seasons, to watch
// when a library has it and to request when none does.
import {
  type CatalogFilters,
  type CatalogRow,
  errorMessage,
  filterCount,
  isNotThere,
  rowsOf,
  type ServerEntry,
  titlesOf,
  useAdminServers,
  useCatalog,
  useDiscovery,
  useIssues,
  useItem,
  useQueue,
  useQuota,
  type RequestOptions,
  type SeasonSelectionInput,
  useRequestActions,
  useRequestTitle,
  useSeason,
  useServer,
  useTitle,
  useUsers,
  userName,
} from "@mavio/client-ts";
import { type DiscoveredTitle, MediaStatus, type SeasonStatus, type Title } from "@mavio/proto/mavio/acquisition/v1/discover_pb";
import { DownloadState } from "@mavio/proto/mavio/acquisition/v1/download_pb";
import { IssueStatus } from "@mavio/proto/mavio/acquisition/v1/issue_pb";
import { MediaKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { RequestStatus, type SeasonRequest } from "@mavio/proto/mavio/acquisition/v1/request_pb";
import { CatalogKind } from "@mavio/proto/mavio/plugin/v1/discovery_pb";
import { getRouteApi, Link } from "@tanstack/react-router";
import { Fragment, type ReactNode, useState } from "react";

import { discoverLanguage, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { usePrefs, useWidthClass } from "../prefs.ts";
import { FiltersDialog, parseFilters } from "./discover-filters.tsx";
import { Artwork, Button, CardPlaceholder, Grid, Group, Loading, LoadMore, minutesText, NotFoundView, Row, ScreenTitle, Shelf, Spinner, StatusView } from "../ui.tsx";
import { CastShelf, isCast, titleCredits } from "./credits.tsx";
import { GenreLinks, TitleOverview } from "./discover-overview.tsx";
import { EpisodePicker, formatEpisodeRanges } from "./episode-picker.tsx";
import { dayText } from "./facts.tsx";
import { Modal } from "../controls/dialog.tsx";
import { Checkbox, Switch } from "../controls/inputs.tsx";
import { Select } from "../controls/select.tsx";
import { QueueRow } from "./admin/downloads.tsx";
import { IssueDialog, IssueRow, ReportDialog, useMayReport } from "./issues.tsx";
import { quotaText, RequestRow } from "./requests.tsx";
import { AddWantedDialog } from "./discover-wanted.tsx";

/** A title's kind in addresses. */
export type KindParam = "movie" | "series";

export function kindParam(kind: MediaKind): KindParam {
  return kind === MediaKind.SERIES ? "series" : "movie";
}

function mediaKindOf(p: KindParam | undefined): MediaKind {
  return p === "series" ? MediaKind.SERIES : p === "movie" ? MediaKind.MOVIE : MediaKind.UNSPECIFIED;
}

/** The same TMDB image at a width, rather than its original size. */
export function sized(url: string, width: number): string | undefined {
  if (!url) return undefined;
  return url.replace(/(image\.tmdb\.org\/t\/p\/)original\//, `$1w${width}/`);
}

/** The name of a row of Discover, by its catalog's kind and its kind of title. */
function rowTitle({ catalog, mediaKind }: CatalogRow): string {
  const series = mediaKind === MediaKind.SERIES;
  switch (catalog.kind) {
    case CatalogKind.TRENDING:
      return mediaKind === MediaKind.UNSPECIFIED ? t("discover.trending") : catalog.name;
    case CatalogKind.POPULAR:
      return series ? t("discover.popularSeries") : t("discover.popularMovies");
    case CatalogKind.UPCOMING:
      return series ? t("discover.upcomingSeries") : t("discover.upcomingMovies");
    case CatalogKind.TOP_RATED:
      return series ? t("discover.topRatedSeries") : t("discover.topRatedMovies");
    default:
      return catalog.name;
  }
}

/** A title's TMDB ID. */
export function tmdbOf(title: DiscoveredTitle): number {
  return Number(title.externalIds.tmdb ?? 0);
}

/** The status a title's card and header show, if any. */
export function statusLabel(status: MediaStatus): string | undefined {
  switch (status) {
    case MediaStatus.AVAILABLE:
      return t("discover.available");
    case MediaStatus.PARTIALLY_AVAILABLE:
      return t("discover.partiallyAvailable");
    case MediaStatus.REQUESTED:
      return t("discover.requested");
    case MediaStatus.WANTED:
      return t("discover.processing");
    case MediaStatus.BLOCKLISTED:
      return t("discover.blocklisted");
    default:
      return undefined;
  }
}

/** The mark of a card's status: a check once available, a clock while requested or processing. */
function StatusMark({ status }: { status: MediaStatus }) {
  const available = status === MediaStatus.AVAILABLE || status === MediaStatus.PARTIALLY_AVAILABLE;
  const waiting = status === MediaStatus.REQUESTED || status === MediaStatus.WANTED;
  if (!available && !waiting) return null;
  return (
    <span
      role="img"
      aria-label={statusLabel(status)}
      className={`absolute top-1.5 right-1.5 flex rounded-full p-0.5 text-white ${available ? "bg-success" : "bg-scrim"} ${
        status === MediaStatus.PARTIALLY_AVAILABLE ? "opacity-70" : ""
      }`}
    >
      <Icon name={available ? "check" : "pending"} size={16} />
    </span>
  );
}

/** The card of a discovered title, which opens it; under its year and kind, a person's role in it. */
export function TitleCard({ serverId, title, fluid = false, role }: { serverId: string; title: DiscoveredTitle; fluid?: boolean; role?: string }) {
  const kind = title.mediaKind === MediaKind.SERIES ? t("discover.series") : t("discover.movie");
  return (
    <Link
      to="/s/$serverId/title/$kind/$tmdbId"
      params={{ serverId, kind: kindParam(title.mediaKind), tmdbId: String(tmdbOf(title)) }}
      data-card
      className={`group block shrink-0 snap-start ${fluid ? "w-full" : "w-poster"}`}
    >
      <div className="relative">
        <Artwork src={sized(title.posterUrl, 342)} alt={title.name} icon={title.mediaKind === MediaKind.SERIES ? "shows" : "movies"} className="aspect-[2/3] rounded-md transition group-active:opacity-80" />
        <StatusMark status={title.status} />
      </div>
      <div className="mt-2 truncate type-headline">{title.name}</div>
      <div className="truncate type-footnote text-text-secondary">{[title.year || undefined, kind].filter(Boolean).join(" · ")}</div>
      {role && <div className="truncate type-footnote text-text-secondary">{role}</div>}
    </Link>
  );
}

/** Discover: a row of each catalog of the first server that discovers. */
export function DiscoverScreen() {
  const { server, catalogs, pending } = useDiscovery(discoverLanguage);
  const { tv } = usePrefs();
  if (pending) return <Loading />;
  if (!server) return <StatusView icon="discover" title={t("discover.notSetUp")} message={t("discover.notSetUpMessage")} />;
  return (
    <div className={tv ? "pb-6" : "pt-2 pb-6"}>
      <div className="flex items-end justify-between gap-3 pr-margin">
        {!tv && <ScreenTitle>{t("nav.discover")}</ScreenTitle>}
        <Link
          to="/s/$serverId/requests"
          params={{ serverId: server.id }}
          search={{}}
          // On the television, focus comes to it only up from the first row.
          data-focus-aside
          className={`inline-flex min-h-9 shrink-0 cursor-default items-center gap-1.5 rounded-full bg-fill px-4 type-callout font-semibold hover:bg-fill-selected ${tv ? "mt-4 ml-auto" : "mb-2 ml-auto"}`}
        >
          <Icon name="pending" size={16} />
          {t("requests.title")}
        </Link>
      </div>
      {rowsOf(catalogs).map((row) => (
        <CatalogShelf key={`${row.catalog.id}/${row.mediaKind}`} server={server} row={row} title={rowTitle(row)} />
      ))}
    </div>
  );
}

/**
 * A row of a catalog's first page, with See All: at its title, or on the
 * television as the row's last card, where focus moving along the row
 * reaches it.
 */
export function CatalogShelf({
  server,
  row,
  title,
  tmdbId = 0,
  filters,
  more,
}: {
  server: ServerEntry;
  row: CatalogRow;
  title: string;
  tmdbId?: number;
  /** Filters of the row, which then has no See All. */
  filters?: CatalogFilters;
  /** A link of the row's own, in place of See All. */
  more?: ReactNode;
}) {
  const { tv } = usePrefs();
  const q = useCatalog(server, row.catalog.id, row.mediaKind, discoverLanguage, tmdbId, filters);
  const titles = (q.data?.pages[0]?.titles ?? []).filter((title) => tmdbOf(title) > 0);
  if (q.isError || (q.isSuccess && titles.length === 0)) return null;
  const kind = row.mediaKind === MediaKind.UNSPECIFIED ? undefined : kindParam(row.mediaKind);
  const all = (className?: string, children: ReactNode = t("home.more")) =>
    q.data?.pages[0]?.next && !filters ? (
      <Link
        to="/s/$serverId/discover/$catalog"
        params={{ serverId: server.id, catalog: row.catalog.id }}
        search={{ kind, tmdb: tmdbId || undefined }}
        data-card={tv || undefined}
        className={className}
      >
        {children}
      </Link>
    ) : undefined;
  return (
    <Shelf title={title} more={tv ? undefined : (more ?? all())}>
      {q.isPending
        ? Array.from({ length: 8 }, (_, i) => <CardPlaceholder key={i} />)
        : titles.map((title) => <TitleCard key={`${title.mediaKind}/${tmdbOf(title)}`} serverId={server.id} title={title} />)}
      {tv &&
        all(
          "block w-poster shrink-0 snap-start",
          <div data-art className="flex aspect-[2/3] flex-col items-center justify-center gap-3 rounded-md bg-fill type-headline">
            <Icon name="forward" size={40} />
            {t("home.more")}
          </div>,
        )}
    </Shelf>
  );
}

const catalogRoute = getRouteApi("/s/$serverId/discover/$catalog");

/** All the titles of a catalog, page by page. */
export function CatalogScreen() {
  const { serverId, catalog } = catalogRoute.useParams();
  const { kind, tmdb, f = noFilters } = catalogRoute.useSearch();
  const navigate = catalogRoute.useNavigate();
  const server = useServer(serverId);
  const { catalogs } = useDiscovery(discoverLanguage);
  const [filtering, setFiltering] = useState(false);
  const q = useCatalog(server?.token ? server : undefined, catalog, mediaKindOf(kind), discoverLanguage, tmdb ?? 0, f);
  if (!server?.token) return <StatusView icon="error" title={t("auth.unreachable")} />;
  const found = catalogs.find((c) => c.id === catalog);
  const title = found ? (tmdb ? found.name : rowTitle({ catalog: found, mediaKind: mediaKindOf(kind) })) : "";
  // Recommendations and similar titles take no filters.
  const filterable = !!found && !tmdb && (found.filters.length > 0 || found.sorts.length > 0);
  const n = filterCount(f);
  const titles = q.isSuccess ? titlesOf(q.data.pages) : [];
  return (
    <div className="pb-10">
      <div className="flex items-end justify-between gap-3 pe-margin">
        <ScreenTitle>{title || " "}</ScreenTitle>
        {filterable && (
          <Button variant={n > 0 || f.sort ? "primary" : "secondary"} onClick={() => setFiltering(true)} className="mb-2 shrink-0">
            <Icon name="filter" size={16} />
            {n > 0 ? `${t("discover.filters")} (${n})` : t("discover.filters")}
          </Button>
        )}
      </div>
      {filtering && found && (
        <FiltersDialog
          server={server}
          catalog={found}
          mediaKind={mediaKindOf(kind)}
          value={f}
          onClose={() => setFiltering(false)}
          onApply={(next) => {
            setFiltering(false);
            void navigate({ search: (cur) => ({ ...cur, f: parseFilters(next) }), replace: true });
          }}
        />
      )}
      {q.isPending ? (
        <Loading />
      ) : q.isError ? (
        <StatusView icon="error" title={t("state.error")} action={{ label: t("action.retry"), onClick: () => void q.refetch() }} />
      ) : titles.length === 0 && (n > 0 || !!f.sort) ? (
        <StatusView
          icon="search"
          title={t("discover.noMatches")}
          action={{ label: t("discover.reset"), onClick: () => void navigate({ search: (cur) => ({ ...cur, f: undefined }), replace: true }) }}
        />
      ) : (
        // On the television focus starts on the first title, as the page has no tabs.
        <div data-tv-initial className="pt-2">
          <Grid>
            {titles.map((title) => (
              <TitleCard key={`${title.mediaKind}/${tmdbOf(title)}`} serverId={server.id} title={title} fluid />
            ))}
          </Grid>
          <LoadMore active={q.hasNextPage && !q.isFetchingNextPage} onVisible={() => void q.fetchNextPage()} />
        </div>
      )}
    </div>
  );
}

const noFilters: CatalogFilters = {};

const titleRoute = getRouteApi("/s/$serverId/title/$kind/$tmdbId");

/** A discovered title. */
export function TitleScreen() {
  const { serverId, kind, tmdbId } = titleRoute.useParams();
  const server = useServer(serverId);
  const q = useTitle(server?.token ? server : undefined, mediaKindOf(kind as KindParam), Number(tmdbId), discoverLanguage);
  if (!server?.token) return <StatusView icon="error" title={t("auth.unreachable")} />;
  if (q.isPending) return <Loading />;
  if ((q.isError && isNotThere(q.error)) || (q.isSuccess && !q.data)) return <NotFoundView />;
  if (q.isError || !q.data) {
    return <StatusView icon="error" title={t("state.error")} message={q.error ? errorMessage(q.error) : undefined} />;
  }
  return <TitleDetails key={`${kind}/${tmdbId}`} server={server} title={q.data} />;
}

function TitleDetails({ server, title }: { server: ServerEntry; title: Title }) {
  const { tv } = usePrefs();
  const phone = useWidthClass() === "compact" && !tv;
  const { catalogs } = useDiscovery(discoverLanguage);
  const [asking, setAsking] = useState(false);
  const request = useRequestTitle(server);
  const admin = useAdminServers().some((s) => s.id === server.id);
  const actions = useRequestActions(server);
  const [dialog, setDialog] = useState<"manage" | "report" | "wanted">();
  // An issue is reported of what a library has, as on Seerr once available.
  const available = title.status === MediaStatus.AVAILABLE || title.status === MediaStatus.PARTIALLY_AVAILABLE;
  const mayReport = useMayReport(server);
  const item = useItem(available && title.itemId && mayReport ? server : undefined, title.itemId);
  const pending = title.requests.filter((r) => r.status === RequestStatus.PENDING);
  const series = title.mediaKind === MediaKind.SERIES;
  // A series with seasons requested or available already requests more.
  const some = title.seasons.some((s) => s.status !== MediaStatus.UNSPECIFIED && s.status !== MediaStatus.DELETED);
  // As Seerr's: the year, then rating, runtime and genres.
  const facts: ReactNode[] = [
    title.year || undefined,
    series ? t("discover.series") : t("discover.movie"),
    title.officialRating || undefined,
    title.runtimeMinutes > 0 ? minutesText(title.runtimeMinutes) : undefined,
  ].filter(Boolean);
  if (title.genres.length > 0) facts.push(<GenreLinks key="genres" server={server} title={title} />);
  const status = statusLabel(title.status);
  // Administrators choose whom a movie is requested for, and the quota, in the dialog too.
  const onRequest = () => (series || admin ? setAsking(true) : request.mutate({ mediaKind: title.mediaKind, tmdbId: title.tmdbId }));
  const primary = `inline-flex cursor-default items-center justify-center gap-2 rounded-[10px] font-semibold type-headline ${
    tv ? "h-16 bg-white/20 px-10 text-white backdrop-blur-xl" : phone ? "h-12 bg-white px-5 text-black" : "h-11 bg-white px-6 text-black hover:bg-white/90"
  }`;
  const secondary = `inline-flex cursor-default items-center justify-center gap-2 rounded-[10px] bg-white/20 font-semibold text-white backdrop-blur-xl type-headline hover:bg-white/30 ${
    tv ? "h-16 px-10" : phone ? "h-12 px-5" : "h-11 px-6"
  }`;
  return (
    <div className="pb-6">
      <header
        data-hero
        className={`relative overflow-hidden bg-surface ${
          tv ? "h-[86vh]" : phone ? "-mt-[calc(3.25rem+env(safe-area-inset-top))] h-[calc(100vw+3.25rem+env(safe-area-inset-top))]" : "h-[clamp(520px,70vh,700px)]"
        }`}
      >
        {title.backdropUrl ? (
          <img src={sized(title.backdropUrl, 1280)} alt="" className="absolute inset-0 h-full w-full animate-[fade_600ms_ease-out] object-cover" />
        ) : (
          title.posterUrl && (
            <img src={sized(title.posterUrl, 342)} alt="" className="absolute inset-0 h-full w-full scale-125 object-cover opacity-70 blur-3xl" />
          )
        )}
        <div
          className={`absolute inset-0 ${
            phone
              ? "bg-gradient-to-t from-black via-black/50 to-transparent"
              : "bg-[linear-gradient(90deg,rgb(0_0_0/0.82)_0%,rgb(0_0_0/0.45)_45%,transparent_75%),linear-gradient(0deg,rgb(0_0_0/0.75)_0%,transparent_55%)]"
          }`}
        />
        <div className={`absolute inset-x-0 bottom-0 flex items-end gap-10 ${phone ? "px-margin pb-6" : tv ? "px-margin pb-[10vh]" : "p-10"}`}>
          {title.posterUrl && !phone && (
            <img src={sized(title.posterUrl, 500)} alt="" className={`shrink-0 rounded-lg shadow-level3 ${tv ? "w-[300px]" : "w-[200px]"}`} />
          )}
          <div className={`flex min-w-0 flex-col gap-3 text-white ${tv ? "max-w-[960px]" : "max-w-[640px]"}`}>
            <h1 className={`font-bold leading-[1.05] text-balance break-words ${tv ? "text-[72px]" : phone ? "text-[34px]" : "text-[52px]"}`}>{title.name}</h1>
            {/* On the television the genres, the actions and the overview below
                are each a region of their own, one above the other (docs/tv.md §4). */}
            <div data-focus-region data-focus-flow className="flex flex-wrap items-center gap-x-3 gap-y-1.5 type-callout text-white/80">
              {facts.length > 0 && (
                <span>
                  {facts.map((f, i) => (
                    <Fragment key={i}>
                      {i > 0 && " · "}
                      {f}
                    </Fragment>
                  ))}
                </span>
              )}
              {status && <span className="rounded-[4px] bg-white/20 px-1.5 type-caption font-semibold text-white">{status}</span>}
              {admin && title.itemId && <DownloadBadge server={server} itemId={title.itemId} />}
            </div>
            {/* The overview is below on Seerr's page, as here but on the television. */}
            {tv && title.overview && <p className="line-clamp-2 type-body text-white/85">{title.overview}</p>}
            {/* On a phone the actions fill their rows, as many on each as their names fit; on the
                television focus starts on the first, as on an item's details. */}
            <div data-tv-initial data-focus-region data-focus-flow className={`mt-2 flex flex-wrap gap-3 [&>*]:whitespace-nowrap ${phone ? "[&>*]:grow" : ""}`}>
              {/* Watched where it has files; else opened in its library, as a wanted title. */}
              {title.itemId && (
                <Link to="/s/$serverId/item/$itemId" params={{ serverId: server.id, itemId: title.itemId }} data-tv-button className={available ? primary : secondary}>
                  {available && <Icon name="play" fill size={tv ? 28 : 20} />}
                  {available ? t("discover.watch") : t("discover.openItem")}
                </Link>
              )}
              {/* A television opens no web pages. */}
              {title.trailerUrls[0] && !tv && (
                <a href={title.trailerUrls[0]} target="_blank" rel="noreferrer" data-tv-button className={secondary}>
                  <Icon name="movies" size={tv ? 28 : 20} />
                  {t("item.trailer")}
                </a>
              )}
              {title.requestable && (
                <button
                  type="button"
                  disabled={request.isPending}
                  onClick={onRequest}
                  className={title.itemId ? secondary : primary}
                >
                  {request.isPending ? <Spinner size={tv ? 28 : 20} className="text-current" /> : <Icon name="add" size={tv ? 28 : 20} />}
                  {series && some ? t("discover.requestMore") : t("discover.request")}
                </button>
              )}
              {admin && pending.length > 0 && (
                <>
                  <button
                    type="button"
                    disabled={actions.approve.isPending || actions.decline.isPending}
                    onClick={() => pending.forEach((r) => actions.approve.mutate(r.id))}
                    className={secondary}
                  >
                    <Icon name="check" size={tv ? 28 : 20} />
                    {t("requests.approve")}
                  </button>
                  <button
                    type="button"
                    disabled={actions.approve.isPending || actions.decline.isPending}
                    onClick={() => pending.forEach((r) => actions.decline.mutate(r.id))}
                    className={secondary}
                  >
                    <Icon name="close" size={tv ? 28 : 20} />
                    {t("requests.decline")}
                  </button>
                </>
              )}
              {item.data?.item && (
                <button type="button" onClick={() => setDialog("report")} className={secondary}>
                  <Icon name="error" size={tv ? 28 : 20} />
                  {t("discover.reportIssue")}
                </button>
              )}
              {/* A title the server has, in a library or wanted, shows that by its status and Watch instead. */}
              {admin && !title.itemId && (
                <button type="button" onClick={() => setDialog("wanted")} className={secondary}>
                  <Icon name="downloads" size={tv ? 28 : 20} />
                  {t("discover.addWanted")}
                </button>
              )}
              {admin && (
                <button type="button" onClick={() => setDialog("manage")} className={secondary}>
                  <Icon name="settings" size={tv ? 28 : 20} />
                  {t("discover.manage")}
                </button>
              )}
            </div>
            {request.isError && <p className="type-callout text-white">{t("discover.requestFailed", { reason: errorMessage(request.error) })}</p>}
            {title.requests
              .filter((r) => r.status === RequestStatus.FAILED)
              .map((r) => (
                <div key={r.id} className="flex flex-wrap items-center gap-2 type-callout text-white/90">
                  <span>{t("discover.requestFailed", { reason: r.message || t("state.error") })}</span>
                  {admin && (
                    <button
                      type="button"
                      disabled={actions.retry.isPending}
                      onClick={() => actions.retry.mutate(r.id)}
                      className="rounded-md bg-white/20 px-2.5 py-0.5 type-footnote font-semibold text-white hover:bg-white/30"
                    >
                      {t("requests.retry")}
                    </button>
                  )}
                </div>
              ))}
            {[actions.approve, actions.decline, actions.retry].map(
              (m, k) => m.isError && <p key={k} className="type-callout break-words text-white">{errorMessage(m.error)}</p>,
            )}
          </div>
        </div>
      </header>
      <TitleOverview server={server} title={title} />
      {series && title.seasons.length > 0 && <Seasons server={server} tmdbId={title.tmdbId} seasons={title.seasons} />}
      <CastShelf
        serverId={server.id}
        credits={titleCredits(title.credits)
          .filter(isCast)
          .toSorted((a, b) => a.order - b.order)
          .slice(0, 20)}
        all={(className, children, card) => (
          <Link
            to="/s/$serverId/title/$kind/$tmdbId/credits"
            params={{ serverId: server.id, kind: kindParam(title.mediaKind), tmdbId: String(title.tmdbId) }}
            data-card={card || undefined}
            className={className}
          >
            {children}
          </Link>
        )}
      />
      {catalogs
        .filter((c) => (c.kind === CatalogKind.RECOMMENDATIONS || c.kind === CatalogKind.SIMILAR) && c.mediaKinds.includes(title.mediaKind))
        .map((c) => (
          <CatalogShelf
            key={c.id}
            server={server}
            row={{ catalog: c, mediaKind: title.mediaKind }}
            tmdbId={title.tmdbId}
            title={c.kind === CatalogKind.RECOMMENDATIONS ? t("discover.recommendations") : t("discover.similar")}
          />
        ))}
      {dialog === "report" && item.data?.item && <ReportDialog server={server} item={item.data.item} onClose={() => setDialog(undefined)} />}
      {dialog === "wanted" && <AddWantedDialog server={server} title={title} onClose={() => setDialog(undefined)} />}
      {dialog === "manage" && <ManageDialog server={server} title={title} onClose={() => setDialog(undefined)} />}
      {asking && (
        <RequestDialog
          server={server}
          title={title}
          admin={admin ? server : undefined}
          busy={request.isPending}
          onCancel={() => setAsking(false)}
          onRequest={(seasons, options, seasonSelections) =>
            request.mutate({ mediaKind: title.mediaKind, tmdbId: title.tmdbId, seasons, seasonSelections, ...options }, { onSettled: () => setAsking(false) })
          }
        />
      )}
    </div>
  );
}

/** How far the title's downloads have come, for administrators, as Seerr's status badge. */
export function DownloadBadge({ server, itemId }: { server: ServerEntry; itemId: string }) {
  const queue = useQueue(server, itemId);
  const downloading = (queue.data?.pages.flatMap((p) => p.items) ?? []).filter((d) => d.state === DownloadState.DOWNLOADING && Number(d.size) > 0);
  if (downloading.length === 0) return null;
  const size = downloading.reduce((n, d) => n + Number(d.size), 0);
  const left = downloading.reduce((n, d) => n + Number(d.remainingSize), 0);
  const percent = Math.round(Math.max(0, Math.min(1, 1 - left / size)) * 100);
  return <span className="rounded-[4px] bg-scrim px-1.5 type-caption font-semibold text-white">{t("discover.downloading", { percent })}</span>;
}

/**
 * What an administrator manages of a title, as Seerr's manage panel: its
 * requests, downloads and open issues, and the blocklist.
 */
function ManageDialog({ server, title, onClose }: { server: ServerEntry; title: Title; onClose: () => void }) {
  const actions = useRequestActions(server);
  const users = useUsers(server, true);
  const target = { mediaKind: title.mediaKind, tmdbId: title.tmdbId };
  const blocked = title.status === MediaStatus.BLOCKLISTED;
  const blockable = title.status === MediaStatus.UNSPECIFIED && title.requests.length === 0;
  const error = [actions.blockTitle, actions.unblockTitle].find((m) => m.isError)?.error;
  return (
    <Modal title={t("discover.manageTitle", { name: title.name })} wide onClose={onClose}>
      <div className="-mx-6 flex min-h-0 flex-col gap-6 overflow-y-auto px-6 pb-1">
        <Group title={t("requests.title")}>
          {title.requests.length === 0 ? (
            <p className="px-4 py-3 type-callout text-text-secondary">{t("discover.noRequests")}</p>
          ) : (
            title.requests.map((r) => (
              <RequestRow key={r.id} server={server} request={r} admin userName={userName(users.data?.find((u) => u.id === r.requestedBy))} />
            ))
          )}
        </Group>
        {title.itemId && <ManageDownloads server={server} itemId={title.itemId} />}
        {title.itemId && <ManageIssues server={server} itemId={title.itemId} />}
        {title.itemId && (
          <Link
            to="/s/$serverId/item/$itemId"
            params={{ serverId: server.id, itemId: title.itemId }}
            onClick={onClose}
            className="type-callout font-semibold text-accent hover:underline"
          >
            {t("discover.openItem")}
          </Link>
        )}
        {(blocked || blockable) && (
          <Group footer={blocked ? undefined : t("discover.blockFooter")}>
            <div className="flex flex-wrap items-center gap-3 px-4 py-3">
              {blocked ? (
                <Button variant="secondary" disabled={actions.unblockTitle.isPending} onClick={() => actions.unblockTitle.mutate(target)}>
                  {t("collection.unblock")}
                </Button>
              ) : (
                <Button variant="secondary" className="text-danger" disabled={actions.blockTitle.isPending} onClick={() => actions.blockTitle.mutate(target)}>
                  {t("collection.block")}
                </Button>
              )}
            </div>
            {error != null && <p className="px-4 pb-3 type-footnote break-words text-danger">{errorMessage(error)}</p>}
          </Group>
        )}
      </div>
    </Modal>
  );
}

function ManageDownloads({ server, itemId }: { server: ServerEntry; itemId: string }) {
  const queue = useQueue(server, itemId);
  const downloads = queue.data?.pages.flatMap((p) => p.items) ?? [];
  if (downloads.length === 0) return null;
  return (
    <Group title={t("downloads.queue")}>
      {downloads.map((d) => (
        <QueueRow key={d.id} server={server} item={d} />
      ))}
    </Group>
  );
}

function ManageIssues({ server, itemId }: { server: ServerEntry; itemId: string }) {
  const list = useIssues(server, [IssueStatus.OPEN], itemId);
  const [open, setOpen] = useState<string>();
  const issues = list.data?.pages.flatMap((p) => p.issues) ?? [];
  if (issues.length === 0) return null;
  return (
    <Group title={t("issues.itemTitle")}>
      {issues.map((i) => (
        <IssueRow key={i.id} server={server} issue={i} item={false} onOpen={() => setOpen(i.id)} />
      ))}
      {open && <IssueDialog server={server} id={open} onClose={() => setOpen(undefined)} />}
    </Group>
  );
}

function seasonName(s: SeasonStatus): string {
  return s.seasonNumber === 0 ? t("discover.specials") : t("discover.season", { number: s.seasonNumber });
}

/**
 * A series' seasons with what the server has of each, as Seerr lists them:
 * the latest first, specials last, each expanding to its episodes.
 */
function Seasons({ server, tmdbId, seasons }: { server: ServerEntry; tmdbId: number; seasons: SeasonStatus[] }) {
  const ordered = seasons.toSorted((a, b) => Number(a.seasonNumber === 0) - Number(b.seasonNumber === 0) || b.seasonNumber - a.seasonNumber);
  return (
    // A block of its own: down from it, focus lands on the cast's first.
    <section data-focus-block="seasons" className="px-margin py-3">
      <h2 className="mb-2 type-title3">{t("item.seasons")}</h2>
      <div className="flex flex-col gap-2">
        {ordered.map((s) => (
          <Season key={s.seasonNumber} server={server} tmdbId={tmdbId} season={s} />
        ))}
      </div>
    </section>
  );
}

function Season({ server, tmdbId, season: s }: { server: ServerEntry; tmdbId: number; season: SeasonStatus }) {
  const [open, setOpen] = useState(false);
  const status = statusLabel(s.status);
  return (
    <div data-tv-box className="overflow-hidden rounded-[10px] border border-border bg-surface-raised">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="flex min-h-12 w-full items-center gap-3 px-4 py-2 text-left">
        <span className="min-w-0 flex-1 truncate type-headline">{seasonName(s)}</span>
        {s.episodeCount > 0 && <span className="type-callout text-text-secondary">{t("item.episodeCount", { count: s.episodeCount })}</span>}
        {status && <span className="rounded-full bg-fill px-2.5 py-0.5 type-footnote font-semibold">{status}</span>}
        <Icon name="expand" size={16} className={`text-text-secondary transition-transform ${open ? "rotate-180" : ""}`} />
      </button>
      {open && <SeasonEpisodes server={server} tmdbId={tmdbId} seasonNumber={s.seasonNumber} />}
    </div>
  );
}

/** The episodes of an expanded season, the latest first, as Seerr's. */
function SeasonEpisodes({ server, tmdbId, seasonNumber }: { server: ServerEntry; tmdbId: number; seasonNumber: number }) {
  const q = useSeason(server, tmdbId, seasonNumber, discoverLanguage);
  if (q.isPending) return <div className="px-4 pb-4"><Spinner size={20} /></div>;
  if (q.isError || q.data.length === 0) {
    return <p className="px-4 pb-4 type-callout text-text-secondary">{q.isError ? t("state.error") : t("discover.noEpisodes")}</p>;
  }
  return (
    <ul className="mx-4 divide-y divide-border border-t border-border">
      {q.data.toReversed().map((e) => (
        <li key={e.episodeNumber} className="flex flex-col gap-3 py-4 sm:flex-row sm:items-start">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <h3 className="type-headline">{t("discover.episodeTitle", { number: e.episodeNumber, name: e.name })}</h3>
              {e.airDate && <span className="rounded-full bg-fill px-2.5 py-0.5 type-footnote">{dayText(e.airDate)}</span>}
            </div>
            {e.overview && <p className="mt-1 type-callout text-text-secondary">{e.overview}</p>}
          </div>
          {e.stillUrl && <img src={sized(e.stillUrl, 300)} alt="" loading="lazy" className="aspect-video w-full shrink-0 rounded-lg object-cover sm:w-56" />}
        </li>
      ))}
    </ul>
  );
}

/**
 * The dialog choosing the seasons of a series to request: all those not
 * requested yet, or some; or, given a pending request's seasons, changing
 * them. For administrators, as Seerr's advanced options, a movie or series
 * is requested for another user too, with what is left of their quotas,
 * and outside their quota.
 */
const LONG_SEASON_THRESHOLD = 50;

export function RequestDialog({
  server,
  title,
  requested,
  requestedSeasons,
  admin,
  busy,
  onCancel,
  onRequest,
}: {
  server: ServerEntry;
  title: Title;
  requested?: number[];
  requestedSeasons?: SeasonRequest[];
  /** The server an administrator requests on. */
  admin?: ServerEntry;
  busy: boolean;
  onCancel: () => void;
  onRequest: (seasons?: number[], options?: RequestOptions, seasonSelections?: SeasonSelectionInput[]) => void;
}) {
  const series = title.mediaKind === MediaKind.SERIES;
  const editing = !!(requested || requestedSeasons);
  const existingSeasonNums = requestedSeasons ? requestedSeasons.map((s) => s.seasonNumber) : requested;
  const choosable = (s: SeasonStatus) => s.requestable || !!existingSeasonNums?.includes(s.seasonNumber);
  const open = title.seasons.filter(choosable);
  const autoPickSingleLong = series && !editing && open.length === 1 && open[0].episodeCount > LONG_SEASON_THRESHOLD;

  const [chosenWhole, setChosenWhole] = useState<Set<number>>(() => {
    if (requestedSeasons) {
      return new Set(requestedSeasons.filter((s) => s.episodes.length === 0).map((s) => s.seasonNumber));
    }
    if (requested) return new Set(requested);
    if (autoPickSingleLong) return new Set();
    return new Set(open.map((s) => s.seasonNumber));
  });
  const [chosenEpisodes, setChosenEpisodes] = useState<Map<number, Set<number>>>(() => {
    const m = new Map<number, Set<number>>();
    if (requestedSeasons) {
      for (const s of requestedSeasons) {
        if (s.episodes.length > 0) m.set(s.seasonNumber, new Set(s.episodes));
      }
    }
    return m;
  });
  const [pickingSeason, setPickingSeason] = useState<number | null>(() => {
    if (autoPickSingleLong) return open[0].seasonNumber;
    if (requestedSeasons?.length === 1 && requestedSeasons[0].episodes.length > 0) {
      return requestedSeasons[0].seasonNumber;
    }
    return null;
  });
  const [options, setOptions] = useState<RequestOptions>({});

  const editableBySeason = new Map<number, Set<number>>();
  if (requestedSeasons) {
    for (const s of requestedSeasons) {
      if (s.episodes.length > 0) editableBySeason.set(s.seasonNumber, new Set(s.episodes));
    }
  }

  const allWhole = open.length > 0 && chosenWhole.size === open.length && chosenEpisodes.size === 0;
  const toggleWhole = (n: number) => {
    setChosenWhole((c) => {
      const next = new Set(c);
      if (next.has(n)) next.delete(n);
      else next.add(n);
      return next;
    });
    setChosenEpisodes((m) => {
      if (!m.has(n)) return m;
      const next = new Map(m);
      next.delete(n);
      return next;
    });
  };
  const setSeasonEpisodes = (n: number, eps: Set<number>) => {
    setChosenEpisodes((m) => {
      const next = new Map(m);
      if (eps.size === 0) next.delete(n);
      else next.set(n, eps);
      return next;
    });
    if (eps.size > 0) {
      setChosenWhole((c) => {
        if (!c.has(n)) return c;
        const next = new Set(c);
        next.delete(n);
        return next;
      });
    }
  };

  // Build final selections for submission.
  const selections: SeasonSelectionInput[] = [];
  let totalSpecificEpisodes = 0;
  for (const s of title.seasons) {
    if (chosenWhole.has(s.seasonNumber)) {
      selections.push({ seasonNumber: s.seasonNumber });
    } else {
      const eps = chosenEpisodes.get(s.seasonNumber);
      if (eps && eps.size > 0) {
        const sorted = [...eps].sort((a, b) => a - b);
        selections.push({ seasonNumber: s.seasonNumber, episodes: sorted });
        totalSpecificEpisodes += sorted.length;
      }
    }
  }
  const hasEpisodeSelections = chosenEpisodes.size > 0;
  const onlyEpisodeSelections = chosenWhole.size === 0 && totalSpecificEpisodes > 0;
  const pickingStatus = pickingSeason !== null ? title.seasons.find((s) => s.seasonNumber === pickingSeason) : undefined;

  const submitSeries = () => {
    const seasonNums = selections.map((s) => s.seasonNumber);
    if (!hasEpisodeSelections) {
      onRequest(allWhole && !editing ? undefined : seasonNums, options, undefined);
    } else {
      onRequest(seasonNums, options, selections);
    }
  };

  const submitLabel = busy
    ? "…"
    : editing
      ? t("action.save")
      : onlyEpisodeSelections
        ? t("discover.requestEpisodes", { count: totalSpecificEpisodes })
        : t("discover.requestSeasons", { count: selections.length });

  const row = "min-h-12 rounded-lg px-3 hover:bg-fill";
  return (
    <Modal
      width={pickingSeason !== null ? "wide" : undefined}
      title={editing ? t("requests.editTitle", { name: title.name }) : t("discover.requestTitle", { name: title.name })}
      onClose={onCancel}
    >
      {series && pickingSeason !== null && pickingStatus ? (
        <div className="flex min-h-0 flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              {title.seasons.length > 1 && (
                <Button variant="plain" onClick={() => setPickingSeason(null)} className="-ml-2">
                  ← {t("discover.backToSeasons")}
                </Button>
              )}
              <span className="type-headline">{seasonName(pickingStatus)}</span>
              {pickingStatus.episodeCount > 0 && (
                <span className="type-callout text-text-secondary">{t("item.episodeCount", { count: pickingStatus.episodeCount })}</span>
              )}
            </div>
            <Checkbox
              checked={chosenWhole.has(pickingSeason)}
              onChange={() => toggleWhole(pickingSeason)}
              className="rounded-lg px-2 py-1 hover:bg-fill"
            >
              <span className="type-footnote">{t("discover.allSeasons")}</span>
            </Checkbox>
          </div>
          {pickingStatus.episodeCount > LONG_SEASON_THRESHOLD && (
            <p className="rounded-lg bg-fill/60 px-3 py-2 type-footnote text-text-secondary">
              {t("discover.longSeasonHint", { count: pickingStatus.episodeCount })}
            </p>
          )}
          {!chosenWhole.has(pickingSeason) && (
            <EpisodePicker
              server={server}
              tmdbId={title.tmdbId}
              seasonNumber={pickingSeason}
              selected={chosenEpisodes.get(pickingSeason) ?? new Set()}
              editableEpisodes={editableBySeason.get(pickingSeason)}
              onChange={(next) => setSeasonEpisodes(pickingSeason, next)}
            />
          )}
        </div>
      ) : series ? (
        <div className="-mx-3 flex min-h-0 flex-col overflow-y-auto">
          <Checkbox
            checked={allWhole}
            onChange={(on) => {
              setChosenWhole(on ? new Set(open.map((s) => s.seasonNumber)) : new Set());
              if (on) setChosenEpisodes(new Map());
            }}
            className={row}
          >
            <span className="type-headline">{t("discover.allSeasons")}</span>
          </Checkbox>
          {title.seasons.map((s) => {
            const status = statusLabel(s.status);
            const epSet = chosenEpisodes.get(s.seasonNumber);
            const epCount = epSet?.size ?? 0;
            const canPick = choosable(s) && s.episodeCount > 0;
            return (
              <div key={s.seasonNumber} className="flex items-center gap-1 rounded-lg pr-2 hover:bg-fill">
                <Checkbox
                  checked={chosenWhole.has(s.seasonNumber)}
                  disabled={!choosable(s)}
                  onChange={() => toggleWhole(s.seasonNumber)}
                  className="min-h-12 min-w-0 flex-1 rounded-lg px-3"
                >
                  <span className="min-w-0 flex-1 truncate">{seasonName(s)}</span>
                  {epCount > 0 ? (
                    <span className="rounded-full bg-accent/15 px-2 py-0.5 type-caption font-medium text-accent">
                      {t("discover.selectedEpisodesCount", { count: epCount })} ({formatEpisodeRanges(epSet!, 2)})
                    </span>
                  ) : (
                    s.episodeCount > 0 && <span className="type-callout text-text-secondary">{t("item.episodeCount", { count: s.episodeCount })}</span>
                  )}
                  {status && <span className="type-footnote text-text-secondary">{status}</span>}
                </Checkbox>
                {canPick && (
                  <button
                    type="button"
                    onClick={() => setPickingSeason(s.seasonNumber)}
                    className="shrink-0 rounded-md px-2 py-1 type-footnote font-medium text-accent hover:bg-accent/10"
                  >
                    {t("discover.pickEpisodes")} ›
                  </button>
                )}
              </div>
            );
          })}
        </div>
      ) : null}
      {admin && !editing && <RequestOptionsGroup server={admin} series={series} value={options} onChange={setOptions} />}
      <div className="flex justify-end gap-2 pt-2">
        <Button variant="secondary" onClick={onCancel}>
          {t("action.cancel")}
        </Button>
        {series ? (
          <Button disabled={busy || selections.length === 0} onClick={submitSeries}>
            {submitLabel}
          </Button>
        ) : (
          <Button disabled={busy} onClick={() => onRequest(undefined, options)}>
            {busy ? "…" : t("discover.request")}
          </Button>
        )}
      </div>
    </Modal>
  );
}

/** Whom an administrator requests for, with what is left of their quota of the kind, and whether outside it. */
function RequestOptionsGroup({
  server,
  series,
  value,
  onChange,
}: {
  server: ServerEntry;
  series: boolean;
  value: RequestOptions;
  onChange: (v: RequestOptions) => void;
}) {
  const users = useUsers(server);
  const quota = useQuota(server, value.userId ?? "");
  const me = users.data?.find((u) => u.id === server.userId);
  const others = (users.data ?? []).filter((u) => u.id !== server.userId).toSorted((a, b) => userName(a).localeCompare(userName(b)));
  const limited = quotaText(series ? quota.data?.series : quota.data?.movie, !series);
  return (
    <Group footer={quota.isSuccess ? (limited ?? t("requests.unlimited")) : undefined}>
      <Row label={t("requests.requestFor")}>
        <Select
          value={value.userId ?? ""}
          label={t("requests.requestFor")}
          className="w-56"
          options={[{ value: "", label: t("requests.forSelf", { name: me ? userName(me) : server.userName }) }, ...others.map((u) => ({ value: u.id, label: userName(u) }))]}
          onChange={(userId) => onChange({ ...value, userId: userId || undefined, ignoreQuota: undefined })}
        />
      </Row>
      {limited && (
        <Row label={t("requests.ignoreQuota")} detail={t("requests.ignoreQuotaDetail")} wrap>
          <Switch on={!!value.ignoreQuota} label={t("requests.ignoreQuota")} onChange={(ignoreQuota) => onChange({ ...value, ignoreQuota })} />
        </Row>
      )}
    </Group>
  );
}

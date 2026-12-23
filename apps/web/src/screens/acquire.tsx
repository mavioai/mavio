// An item's acquisition on its details, for administrators (docs/clients.md
// §6.3.18): whether a movie, series, season or episode is monitored, a
// movie's or series' quality profile and its other wanted settings — tags,
// a movie's minimum availability, a series' monitoring choice, new seasons,
// type and season folders — its own title rules, an automatic search, the releases the indexers
// have of it to grab, and its downloads and history.
import { clone } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  errorMessage,
  parseTags,
  releaseFromLink,
  type ServerEntry,
  useAdminServers,
  useDownloadClients,
  useGrab,
  useHistory,
  useQualityProfiles,
  useQueue,
  useReleases,
  useSeriesEpisodes,
  useTitle,
  useUsers,
  useWanted,
  useWantedActions,
  useWantedSearch,
  userName,
} from "@mavio/client-ts";
import { MediaKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { DownloadProtocol, type Release } from "@mavio/proto/mavio/acquisition/v1/release_pb";
import { MinimumAvailability, NewItemMonitor, SeriesMonitor, type Wanted, WantedSchema } from "@mavio/proto/mavio/acquisition/v1/wanted_pb";
import { type Item, ItemKind, SeriesType } from "@mavio/proto/mavio/library/v1/item_pb";
import { useMemo, useState } from "react";

import { discoverLanguage, t } from "../i18n.ts";
import { releaseLanguageList } from "../release-languages.ts";
import { Button, Group, Row } from "../ui.tsx";
import { Modal, UntitledModal } from "../controls/dialog.tsx";
import { Switch } from "../controls/inputs.tsx";
import { Select } from "../controls/select.tsx";
import { ItemTitleRules } from "./admin/chinese.tsx";
import { fromNow, sizeOf } from "./admin/common.tsx";
import { HistoryRow, QueueRow } from "./admin/downloads.tsx";
import { hasPeers } from "./indexer-search.tsx";
import { AvailabilityRow, ChoiceRow, NewItemsRow, SeasonFolderRow, seriesMonitorOptions, SeriesTypeRow, TagsRow } from "./discover-wanted.tsx";
import { headerTitle } from "./item-title.ts";
import { RequestRow } from "./requests.tsx";

const acquirable = new Set([ItemKind.MOVIE, ItemKind.SERIES, ItemKind.SEASON, ItemKind.EPISODE, ItemKind.JAV]);

/** The item's acquisition, when the user administers its server and it can be acquired. */
export function Acquisition({ server, item }: { server: ServerEntry; item: Item }) {
  const admin = useAdminServers().some((s) => s.id === server.id);
  if (!admin || !acquirable.has(item.kind)) return null;
  return <AcquisitionPanel server={server} item={item} />;
}

/** The requests of a movie or series, to approve or decline, as on its discovered title's manage panel. */
function TitleRequests({ server, item }: { server: ServerEntry; item: Item }) {
  const kind = item.kind === ItemKind.MOVIE ? MediaKind.MOVIE : MediaKind.SERIES;
  const tmdbId = Number(item.externalIds.tmdb) || 0;
  const requests = useTitle(tmdbId > 0 ? server : undefined, kind, tmdbId, discoverLanguage).data?.requests ?? [];
  const users = useUsers(server, requests.length > 0);
  if (requests.length === 0) return null;
  return (
    <Group title={t("requests.title")}>
      {requests.map((r) => (
        <RequestRow key={r.id} server={server} request={r} admin userName={userName(users.data?.find((u) => u.id === r.requestedBy))} />
      ))}
    </Group>
  );
}

function AcquisitionPanel({ server, item }: { server: ServerEntry; item: Item }) {
  // A movie, series or JAV work is wanted itself, seasons and episodes through their series.
  const whole = item.kind === ItemKind.MOVIE || item.kind === ItemKind.SERIES || item.kind === ItemKind.JAV;
  const wanted = useWanted(server, item.id, whole);
  // A season's or episode's search is recorded on its series.
  const seriesWanted = useWanted(server, item.seriesId, !whole);
  const search = useWantedSearch(server, (whole ? wanted.data : seriesWanted.data)?.lastSearchTime);
  const actions = useWantedActions(server);
  const queue = useQueue(server, item.id, false);
  const history = useHistory(server, item.id);
  const [releases, setReleases] = useState(false);
  const [editing, setEditing] = useState(false);
  const downloads = queue.data?.pages.flatMap((p) => p.items) ?? [];
  const events = history.data?.pages[0]?.events.slice(0, 10) ?? [];
  const monitored = whole ? !!wanted.data?.monitored : item.monitored;
  const notWanted = whole && wanted.isSuccess && !wanted.data;
  const setMonitored = (on: boolean) =>
    whole ? actions.setWantedMonitored.mutate({ itemId: item.id, monitored: on }) : actions.setMonitored.mutate({ itemIds: [item.id], monitored: on });
  const error = [actions.setWantedMonitored, actions.setMonitored, actions.update].find((m) => m.isError)?.error ?? search.error;
  return (
    <section className="flex flex-col gap-4 px-margin pt-8">
      <h2 className="type-title3">{t("acquire.title")}</h2>
      <div className="flex max-w-3xl flex-col gap-6">
        {notWanted ? (
          <Group footer={t("acquire.notWantedFooter")}>
            <div className="flex flex-wrap items-center gap-3 px-4 py-2.5">
              <p className="min-w-0 flex-1 type-body text-text-secondary">{t("acquire.notWanted")}</p>
              {/* A release can be grabbed for a movie or JAV work not wanted, not for a series. */}
              {item.kind !== ItemKind.SERIES && (
                <Button variant="secondary" onClick={() => setReleases(true)}>
                  {t("acquire.interactive")}
                </Button>
              )}
            </div>
          </Group>
        ) : (
          <Group>
            <div className="flex min-h-12 items-center justify-between gap-3 px-4 py-2">
              <span className="type-body">{t("acquire.monitored")}</span>
              <Switch on={monitored} onChange={setMonitored} label={t("acquire.monitored")} />
            </div>
            {whole && wanted.data && <ProfileRow server={server} wanted={wanted.data} kind={item.kind === ItemKind.SERIES ? MediaKind.SERIES : item.kind === ItemKind.JAV ? MediaKind.JAV : MediaKind.MOVIE} />}
            {whole && wanted.data && wanted.data.tags.length > 0 && (
              <Row label={t("rules.tags")}>
                <span className="type-callout text-text-secondary">{wanted.data.tags.join(", ")}</span>
              </Row>
            )}
            {whole && wanted.data?.lastSearchTime && (
              <div className="flex min-h-12 items-center justify-between gap-3 px-4 py-2">
                <span className="type-body">{t("acquire.lastSearch")}</span>
                <span className="type-callout text-text-secondary">{fromNow(timestampDate(wanted.data.lastSearchTime))}</span>
              </div>
            )}
            <div className="flex flex-wrap gap-2 px-4 py-3">
              <Button
                variant="secondary"
                disabled={search.searching}
                onClick={() => search.search([item.id])}
              >
                {search.searching ? t("wanted.searching") : t("acquire.search")}
              </Button>
              <Button variant="secondary" onClick={() => setReleases(true)}>
                {t("acquire.interactive")}
              </Button>
              {whole && wanted.data && (
                <Button variant="secondary" onClick={() => setEditing(true)}>
                  {t("acquire.edit")}
                </Button>
              )}
            </div>
            {error && <p className="px-4 py-3 type-callout break-words text-danger">{errorMessage(error)}</p>}
            {wanted.isError && <p className="px-4 py-3 type-callout break-words text-danger">{errorMessage(wanted.error)}</p>}
          </Group>
        )}
        {/* A wanted movie's or series' own title rules; JAV is named by its code. */}
        {whole && wanted.data && item.kind !== ItemKind.JAV && <ItemTitleRules server={server} itemId={item.id} />}
        {/* JAV is not requested. */}
        {whole && item.kind !== ItemKind.JAV && <TitleRequests server={server} item={item} />}
        {downloads.length > 0 && (
          <Group title={t("downloads.queue")}>
            {downloads.map((d) => (
              <QueueRow key={d.id} server={server} item={d} />
            ))}
          </Group>
        )}
        {events.length > 0 && (
          <Group title={t("downloads.history")}>
            {events.map((e) => (
              <HistoryRow key={e.id} server={server} event={e} />
            ))}
          </Group>
        )}
      </div>
      {releases && <ReleasesDialog server={server} item={item} onClose={() => setReleases(false)} />}
      {editing && wanted.data && <WantedDialog server={server} item={item} wanted={wanted.data} onClose={() => setEditing(false)} />}
    </section>
  );
}

function ProfileRow({ server, wanted, kind }: { server: ServerEntry; wanted: Wanted; kind: MediaKind }) {
  const profiles = useQualityProfiles(server).list.data?.filter((p) => p.kind === kind) ?? [];
  const { update } = useWantedActions(server);
  const choose = (id: string) => {
    const next = clone(WantedSchema, wanted);
    next.qualityProfileId = id;
    update.mutate(next);
  };
  return (
    <div className="flex min-h-12 items-center justify-between gap-3 px-4 py-2">
      <span className="type-body">{t("acquire.profile")}</span>
      <Select value={wanted.qualityProfileId} label={t("acquire.profile")} options={profiles.map((p) => ({ value: p.id, label: p.name }))} onChange={choose} />
    </div>
  );
}

/**
 * A movie's or series' wanted settings, as Radarr's and Sonarr's editors:
 * its tags, a movie's minimum availability, and a series' monitoring of new
 * seasons, type and season folders, with a monitoring choice applied to its
 * episodes as Sonarr's season pass, left as they are unless one is chosen.
 */
function WantedDialog({ server, item, wanted, onClose }: { server: ServerEntry; item: Item; wanted: Wanted; onClose: () => void }) {
  const { save } = useWantedActions(server);
  const series = item.kind === ItemKind.SERIES;
  const [tags, setTags] = useState(wanted.tags.join(", "));
  const [availability, setAvailability] = useState<MinimumAvailability>(wanted.minimumAvailability || MinimumAvailability.RELEASED);
  const [monitor, setMonitor] = useState<SeriesMonitor>(SeriesMonitor.UNSPECIFIED);
  const [newItems, setNewItems] = useState<NewItemMonitor>(wanted.monitorNewItems || NewItemMonitor.ALL);
  const [type, setType] = useState<SeriesType>(wanted.seriesType || SeriesType.STANDARD);
  const [seasonFolder, setSeasonFolder] = useState(wanted.seasonFolder);
  const submit = () => {
    const next = clone(WantedSchema, wanted);
    next.tags = parseTags(tags);
    if (series) {
      next.monitorNewItems = newItems;
      next.seriesType = type;
      next.seasonFolder = seasonFolder;
    } else {
      next.minimumAvailability = availability;
    }
    save.mutate({ wanted: next, monitor: series ? monitor : undefined }, { onSuccess: onClose });
  };
  return (
    <Modal title={t("acquire.editTitle", { name: headerTitle(item) })} onClose={onClose}>
      <div className="-mx-6 flex min-h-0 flex-col gap-4 overflow-y-auto px-6 pb-1">
        <Group footer={series ? t("acquire.editSeriesFooter") : undefined}>
          {series ? (
            <>
              <ChoiceRow
                label={t("acquire.monitorEpisodes")}
                value={monitor}
                options={[[SeriesMonitor.UNSPECIFIED, t("acquire.monitorKeep")], ...seriesMonitorOptions(true)]}
                onChange={setMonitor}
              />
              <NewItemsRow value={newItems} onChange={setNewItems} />
              <SeriesTypeRow value={type} onChange={setType} />
              <SeasonFolderRow on={seasonFolder} onChange={setSeasonFolder} />
            </>
          ) : (
            // A JAV work is released when it is listed, so has no minimum availability.
            item.kind !== ItemKind.JAV && <AvailabilityRow value={availability} onChange={setAvailability} />
          )}
          <TagsRow value={tags} onChange={setTags} />
        </Group>
        {save.isError && <p className="type-callout break-words text-danger">{errorMessage(save.error)}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            {t("action.cancel")}
          </Button>
          <Button disabled={save.isPending} onClick={submit}>
            {save.isPending ? "…" : t("action.save")}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

/** The releases the indexers have of the item, each grabbed in place. */
function ReleasesDialog({ server, item, onClose }: { server: ServerEntry; item: Item; onClose: () => void }) {
  const isSeries = item.kind === ItemKind.SERIES;
  const isSeason = item.kind === ItemKind.SEASON;
  const seriesId = isSeries ? item.id : isSeason ? item.seriesId : undefined;
  const allEpisodes = useSeriesEpisodes(server, seriesId).data;

  const seasons = useMemo(() => {
    if (!allEpisodes || allEpisodes.length === 0) return [];
    const byNum = new Map<number, { id: string; number: number; episodes: Item[] }>();
    for (const ep of allEpisodes) {
      let entry = byNum.get(ep.parentIndexNumber);
      if (!entry) {
        entry = { id: ep.parentId, number: ep.parentIndexNumber, episodes: [] };
        byNum.set(ep.parentIndexNumber, entry);
      }
      entry.episodes.push(ep);
    }
    return [...byNum.values()].sort((a, b) => (a.number === 0 ? 1 : b.number === 0 ? -1 : a.number - b.number));
  }, [allEpisodes]);

  const [selectedSeasonId, setSelectedSeasonId] = useState("");
  const [selectedEpisodeId, setSelectedEpisodeId] = useState("");
  const [jumpInput, setJumpInput] = useState("");

  const activeSeasonEpisodes = useMemo(() => {
    if (isSeason) {
      return (allEpisodes ?? []).filter((e) => e.parentId === item.id || e.parentIndexNumber === item.indexNumber);
    }
    if (isSeries && selectedSeasonId) {
      return seasons.find((s) => s.id === selectedSeasonId)?.episodes ?? [];
    }
    return [];
  }, [isSeason, isSeries, allEpisodes, item.id, item.indexNumber, selectedSeasonId, seasons]);

  const targetItemId = selectedEpisodeId || selectedSeasonId || item.id;
  const releases = useReleases(server, targetItemId, true);
  const list = releases.data?.releases ?? [];
  const failures = releases.data?.failures ?? [];

  const handleJump = (raw: string) => {
    setJumpInput(raw);
    const trimmed = raw.trim();
    if (!trimmed) {
      setSelectedEpisodeId("");
      return;
    }
    const n = Number(trimmed);
    if (Number.isInteger(n) && n > 0) {
      const found = activeSeasonEpisodes.find((e) => e.indexNumber === n);
      if (found) setSelectedEpisodeId(found.id);
    }
  };

  return (
    <UntitledModal label={t("acquire.releasesTitle", { name: headerTitle(item) })} width="full" onClose={onClose}>
      <div className="flex max-h-[85vh] min-h-0 flex-col gap-3 p-6">
        <div className="flex items-center gap-3">
          <h2 className="min-w-0 flex-1 type-title2">
            {t("acquire.releasesTitle", { name: headerTitle(item) })}
          </h2>
          <Button variant="secondary" disabled={releases.isFetching} onClick={() => void releases.refetch()}>
            {releases.isFetching ? "…" : t("logs.refresh")}
          </Button>
          <Button variant="plain" onClick={onClose}>
            {t("keys.done")}
          </Button>
        </div>
        {(isSeries || isSeason) && (seasons.length > 0 || activeSeasonEpisodes.length > 0) && (
          <div className="flex flex-wrap items-center gap-2">
            {isSeries && seasons.length > 0 && (
              <Select
                value={selectedSeasonId}
                label={t("acquire.filterSeason")}
                options={[
                  { value: "", label: t("acquire.allSeasons") },
                  ...seasons.map((s) => ({
                    value: s.id,
                    label: `${s.number === 0 ? t("discover.specials") : t("discover.season", { number: s.number })} (${s.episodes.length})`,
                  })),
                ]}
                onChange={(v) => {
                  setSelectedSeasonId(v);
                  setSelectedEpisodeId("");
                  setJumpInput("");
                }}
              />
            )}
            {activeSeasonEpisodes.length > 0 && (
              <>
                {activeSeasonEpisodes.length > 20 && (
                  <input
                    type="text"
                    inputMode="numeric"
                    value={jumpInput}
                    onChange={(e) => handleJump(e.target.value)}
                    placeholder={t("acquire.jumpEpisode")}
                    aria-label={t("acquire.jumpEpisode")}
                    className="min-h-9 w-40 rounded-md border border-border bg-surface px-3 type-callout text-on-background placeholder:text-text-tertiary focus:border-focus focus:outline-none desk:min-h-7"
                  />
                )}
                <Select
                  value={selectedEpisodeId}
                  label={t("acquire.filterEpisode")}
                  className="max-w-72"
                  options={[
                    { value: "", label: t("acquire.allEpisodes") },
                    ...activeSeasonEpisodes.map((e) => ({
                      value: e.id,
                      label: e.name ? `E${e.indexNumber} · ${e.name}` : `E${e.indexNumber}`,
                    })),
                  ]}
                  onChange={(v) => {
                    setSelectedEpisodeId(v);
                    const ep = activeSeasonEpisodes.find((e) => e.id === v);
                    setJumpInput(ep ? String(ep.indexNumber) : "");
                  }}
                />
              </>
            )}
          </div>
        )}
        <LinkGrab server={server} itemId={targetItemId} />
        {failures.map((f) => (
          <p key={`${f.pluginId}/${f.indexerId}`} className="type-footnote break-words text-danger">
            {t("acquire.indexerFailed", { indexer: f.indexerId, message: f.message })}
          </p>
        ))}
        <div className="-mx-6 min-h-0 flex-1 divide-y divide-border overflow-y-auto border-t border-border">
          {releases.isFetching && list.length === 0 && <p className="px-6 py-4 type-callout text-text-secondary">{t("acquire.searchingIndexers")}</p>}
          {releases.isSuccess && !releases.isFetching && list.length === 0 && <p className="px-6 py-4 type-callout text-text-secondary">{t("acquire.noReleases")}</p>}
          {releases.isError && <p className="px-6 py-4 type-callout break-words text-danger">{errorMessage(releases.error)}</p>}
          {list.map((r) => (
            <ReleaseRow key={`${r.indexerId}/${r.guid}`} server={server} itemId={targetItemId} release={r} />
          ))}
          {list.length > 0 && !!releases.data?.waiting && (
            <p className="px-6 py-3 type-footnote text-text-secondary">{t("indexers.waiting", { count: releases.data.waiting })}</p>
          )}
        </div>
      </div>
    </UntitledModal>
  );
}

/**
 * Grabbing a link an administrator pasted, an eD2k file link or a magnet
 * link, for the item as a release found: to the client chosen, else to
 * the one the server chooses.
 */
function LinkGrab({ server, itemId }: { server: ServerEntry; itemId: string }) {
  const grab = useGrab(server);
  const clients = useDownloadClients(server);
  const [link, setLink] = useState("");
  const [client, setClient] = useState("");
  const release = releaseFromLink(link);
  const takers = (clients.data?.clients ?? []).filter(
    (c) => c.enabled && release && (c.protocol === release.protocol || c.additionalProtocols.includes(release.protocol)),
  );
  const chosen = takers.find((c) => `${c.pluginId}/${c.id}` === client);
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    if (release) {
      grab.mutate({ itemId, release, clientPluginId: chosen?.pluginId, clientId: chosen?.id });
    }
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-3">
        <input
          type="text"
          value={link}
          onChange={(e) => (setLink(e.target.value), grab.reset())}
          placeholder={t("acquire.link")}
          aria-label={t("acquire.link")}
          spellCheck={false}
          className="min-h-9 min-w-0 flex-1 basis-72 rounded-md border border-border bg-surface px-3 type-body text-on-background placeholder:text-text-tertiary focus:border-focus focus:outline-none desk:min-h-7 desk:type-callout"
        />
        <Select
          value={chosen ? client : ""}
          label={t("acquire.linkClient")}
          disabled={!release}
          options={[{ value: "", label: t("acquire.anyClient") }, ...takers.map((c) => ({ value: `${c.pluginId}/${c.id}`, label: c.name }))]}
          onChange={setClient}
        />
        <Button type="submit" disabled={!release || grab.isPending || grab.isSuccess}>
          {grab.isSuccess ? t("downloads.grabbed") : grab.isPending ? "…" : t("acquire.grab")}
        </Button>
      </div>
      {release && <p className="type-footnote break-all text-text-secondary">{[release.title, release.size > 0n && sizeOf(release.size)].filter(Boolean).join(" · ")}</p>}
      {link.trim() && !release && <p className="type-footnote text-danger">{t("acquire.linkInvalid")}</p>}
      {grab.isError && <p className="type-footnote break-words text-danger">{errorMessage(grab.error)}</p>}
    </form>
  );
}

function ReleaseRow({ server, itemId, release: r }: { server: ServerEntry; itemId: string; release: Release }) {
  const grab = useGrab(server);
  const torrent = r.protocol === DownloadProtocol.TORRENT;
  const detail = [
    r.parsed?.quality?.name,
    releaseLanguageList(r.parsed?.languages ?? []),
    r.size > 0n && sizeOf(r.size),
    r.publishDate && fromNow(timestampDate(r.publishDate)),
    r.protocol === DownloadProtocol.ED2K ? t("acquisition.edonkey") : !torrent && t("acquire.usenet"),
    hasPeers(r) && t("acquire.peers", { seeders: r.seeders, peers: r.peers }),
    r.indexerName,
  ].filter(Boolean);
  const formats = [...r.customFormats, r.customFormats.length > 0 || r.customFormatScore !== 0 ? t("acquire.score", { score: r.customFormatScore }) : ""].filter(Boolean);
  const rejected = r.rejections.length > 0;
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-6 py-3">
      <div className="flex min-w-0 flex-1 basis-80 flex-col gap-0.5">
        <p className={`type-callout break-all ${rejected ? "text-text-secondary" : ""}`}>{r.title}</p>
        <p className="type-footnote text-text-secondary">{detail.join(" · ")}</p>
        {formats.length > 0 && <p className="type-footnote text-text-secondary">{formats.join(" · ")}</p>}
        {r.rejections.map((x, i) => (
          <p key={i} className="type-footnote break-words text-danger">
            {x.message || x.reason}
          </p>
        ))}
        {grab.isError && <p className="type-footnote break-words text-danger">{errorMessage(grab.error)}</p>}
      </div>
      <Button variant={rejected ? "secondary" : "primary"} disabled={grab.isPending || grab.isSuccess} onClick={() => grab.mutate({ itemId, release: r })}>
        {grab.isSuccess ? t("downloads.grabbed") : grab.isPending ? "…" : t("acquire.grab")}
      </Button>
    </div>
  );
}

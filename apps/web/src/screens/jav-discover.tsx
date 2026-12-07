// JAV discovery and adding works by code (docs/jav.md §3.3, §13), for the
// server's administrators: the pages of a JAV list plugin's best sellers
// and new releases, fetched live, each work marked when a library has it,
// it is wanted or blocklisted, with Add and Not This One; and the dialog
// adding a work to a JAV library's wanted by its code.
import {
  errorMessage,
  type ListedEntry,
  parseTags,
  type ServerEntry,
  useAddWanted,
  useImportListSources,
  useListPages,
  useQualityProfiles,
  useRequestActions,
  useServer,
  useServerLibraries,
} from "@mavio/client-ts";
import { MediaKind as ProfileKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { MediaKind } from "@mavio/proto/mavio/plugin/v1/metadata_pb";
import { getRouteApi, Link } from "@tanstack/react-router";
import { useState } from "react";

import { t } from "../i18n.ts";
import { Artwork, Button, Grid, Group, LoadMore, Loading, Row, ScreenTitle, StatusView } from "../ui.tsx";
import { Modal } from "../controls/dialog.tsx";
import { Switch } from "../controls/inputs.tsx";
import { Select } from "../controls/select.tsx";
import { input } from "../controls/styles.ts";
import { TagsRow } from "./discover-wanted.tsx";

const route = getRouteApi("/s/$serverId/library/$libraryId/discover");

/** The JAV lists the page shows, by the ID of their source. */
export type JAVList = "ranking" | "new";

const lists: [JAVList, () => string][] = [
  ["ranking", () => t("jav.bestSellers")],
  ["new", () => t("jav.newReleases")],
];

/** The discovery page of a JAV library. */
export function JAVDiscoverScreen() {
  const { serverId, libraryId } = route.useParams();
  const { list = "ranking" } = route.useSearch();
  const server = useServer(serverId);
  if (!server?.token) return <StatusView icon="error" title={t("auth.unreachable")} />;
  return <JAVDiscover server={server} libraryId={libraryId} list={list} />;
}

function JAVDiscover({ server, libraryId, list }: { server: ServerEntry; libraryId: string; list: JAVList }) {
  const sources = useImportListSources(server);
  const source = sources.data?.find((s) => s.source?.id === list && s.source.kinds.includes(MediaKind.JAV));
  const q = useListPages(source ? server : undefined, source?.pluginId ?? "", list);
  const [adding, setAdding] = useState<string>();
  const entries = q.isSuccess ? q.data.pages.flatMap((p) => p.entries) : [];
  return (
    <div className="pb-10">
      <div className="flex flex-wrap items-end justify-between gap-3 pe-margin">
        <ScreenTitle>{t("jav.discover")}</ScreenTitle>
        <div role="tablist" className="mb-2 flex rounded-[9px] bg-fill p-0.5">
          {lists.map(([id, name]) => (
            <Link
              key={id}
              role="tab"
              from="/s/$serverId/library/$libraryId/discover"
              search={{ list: id === "ranking" ? undefined : id }}
              replace
              aria-selected={id === list}
              data-active={id === list}
              className="rounded-[7px] px-4 py-1 type-callout font-semibold text-text-secondary hover:text-on-background data-[active=true]:bg-surface-overlay data-[active=true]:text-on-background data-[active=true]:shadow-level1"
            >
              {name()}
            </Link>
          ))}
        </div>
      </div>
      {sources.isPending || (source && q.isPending) ? (
        <Loading />
      ) : sources.isError || q.isError ? (
        <StatusView icon="error" title={t("state.error")} message={errorMessage(sources.error ?? q.error)} action={{ label: t("action.retry"), onClick: () => void q.refetch() }} />
      ) : !source ? (
        <StatusView icon="search" title={t("jav.noLists")} />
      ) : (
        <div className="pt-2">
          <Grid shape="thumb">
            {entries.map((e) => (
              <WorkCard key={e.entry?.externalIds.code} server={server} entry={e} onAdd={setAdding} />
            ))}
          </Grid>
          <LoadMore active={q.hasNextPage && !q.isFetchingNextPage} onVisible={() => void q.fetchNextPage()} />
        </div>
      )}
      {adding !== undefined && <AddJAVDialog server={server} libraryId={libraryId} code={adding} onClose={() => setAdding(undefined)} />}
    </div>
  );
}

/**
 * A work of a list, or one a search's code finds: its cover, code, title
 * and date, what the server has of it, and Add or Not This One for those
 * who may add it.
 */
export function WorkCard({
  server,
  entry: e,
  onAdd,
  canAdd = true,
  className = "min-w-0",
}: {
  server: ServerEntry;
  entry: ListedEntry;
  onAdd: (code: string) => void;
  canAdd?: boolean;
  className?: string;
}) {
  const { blockTitle, unblockTitle } = useRequestActions(server);
  const code = e.entry?.externalIds.code ?? "";
  const status = e.blocked ? t("discover.blocklisted") : e.wanted ? t("discover.processing") : e.itemId ? t("discover.available") : undefined;
  const cover = (
    <div className="relative">
      <Artwork src={e.entry?.imageUrl || undefined} alt={e.entry?.name ?? code} icon="movies" className="aspect-[3/2] rounded-md" />
      {status && <span className="absolute top-1.5 right-1.5 rounded-full bg-scrim px-2 py-0.5 type-caption1 text-white">{status}</span>}
    </div>
  );
  return (
    <div data-card className={className}>
      {e.itemId ? (
        <Link to="/s/$serverId/item/$itemId" params={{ serverId: server.id, itemId: e.itemId }} className="block transition active:opacity-80">
          {cover}
        </Link>
      ) : (
        cover
      )}
      <div className="mt-2 flex items-center gap-2">
        <span className="shrink-0 rounded bg-fill px-1.5 py-0.5 font-mono type-caption1">{code}</span>
        <span className="truncate type-footnote text-text-secondary">{e.entry?.releaseDate}</span>
      </div>
      <div className="mt-1 line-clamp-2 type-callout">{e.entry?.originalName}</div>
      {!e.itemId && canAdd && (
        <div className="mt-2 flex flex-wrap gap-2">
          {e.blocked ? (
            <Button variant="secondary" disabled={unblockTitle.isPending} onClick={() => unblockTitle.mutate({ code })}>
              {t("collection.unblock")}
            </Button>
          ) : (
            <>
              <Button onClick={() => onAdd(code)}>{t("discover.addWantedAdd")}</Button>
              <Button variant="secondary" disabled={blockTitle.isPending} onClick={() => blockTitle.mutate({ code })}>
                {t("jav.notThis")}
              </Button>
            </>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * Adding a JAV work to a JAV library's wanted by its code, with a movie
 * quality profile, its tags and whether to search for it at once; code
 * "" asks for the code, and libraryId "" starts with the first JAV library.
 */
export function AddJAVDialog({ server, libraryId, code: given, onClose }: { server: ServerEntry; libraryId: string; code: string; onClose: () => void }) {
  const libraries = useServerLibraries(server);
  const profiles = useQualityProfiles(server).list;
  const add = useAddWanted(server).jav;
  const [code, setCode] = useState(given);
  const [library, setLibrary] = useState(libraryId);
  const [profile, setProfile] = useState<string>();
  const [tags, setTags] = useState("");
  const [search, setSearch] = useState(true);
  const libraryOptions = (libraries.data ?? []).filter((l) => l.kind === LibraryKind.JAV).map((l) => ({ value: l.id, label: l.name }));
  const profileOptions = (profiles.data ?? []).filter((p) => p.kind === ProfileKind.MOVIE).map((p) => ({ value: p.id, label: p.name }));
  const qualityProfileId = profile ?? profileOptions[0]?.value ?? "";
  const libraryChosen = library || (libraryOptions[0]?.value ?? "");
  const submit = () => add.mutate({ libraryId: libraryChosen, code: code.trim(), qualityProfileId, tags: parseTags(tags), search }, { onSuccess: onClose });
  return (
    <Modal title={given ? t("discover.addWantedTitle", { name: given }) : t("jav.addByCode")} onClose={onClose}>
      {!libraries.isSuccess || !profiles.isSuccess ? (
        libraries.isError || profiles.isError ? (
          <p className="type-callout break-words text-danger">{errorMessage(libraries.error ?? profiles.error)}</p>
        ) : (
          <Loading />
        )
      ) : (
        <div className="-mx-6 flex min-h-0 flex-col gap-4 overflow-y-auto px-6 pb-1">
          {profileOptions.length === 0 ? (
            <p className="type-callout text-text-secondary">{t("discover.addWantedNoProfile")}</p>
          ) : (
            <Group footer={t("jav.addFooter")}>
              {!given && (
                <Row label={t("item.code")}>
                  <input value={code} onChange={(ev) => setCode(ev.target.value)} placeholder="SSIS-001" aria-label={t("item.code")} className={`${input} w-56 font-mono`} autoFocus />
                </Row>
              )}
              <Row label={t("requestsettings.library")}>
                <Select value={libraryChosen} label={t("requestsettings.library")} className="w-56" options={libraryOptions} onChange={setLibrary} />
              </Row>
              <Row label={t("requestsettings.profile")}>
                <Select value={qualityProfileId} label={t("requestsettings.profile")} className="w-56" options={profileOptions} onChange={setProfile} />
              </Row>
              <TagsRow value={tags} onChange={setTags} />
              <Row label={t("discover.searchNow")} detail={t("jav.searchNowDetail")} wrap>
                <Switch on={search} label={t("discover.searchNow")} onChange={setSearch} />
              </Row>
            </Group>
          )}
          {add.isError && <p className="type-callout break-words text-danger">{t("discover.addWantedFailed", { reason: errorMessage(add.error) })}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              {t("action.cancel")}
            </Button>
            <Button disabled={!code.trim() || !libraryChosen || !qualityProfileId || add.isPending} onClick={submit}>
              {add.isPending ? "…" : t("discover.addWantedAdd")}
            </Button>
          </div>
        </div>
      )}
    </Modal>
  );
}


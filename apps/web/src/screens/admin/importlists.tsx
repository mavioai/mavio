// The Acquisition settings' import lists (docs/clients.md §6.3.11), as
// Radarr's and Sonarr's Lists: the follows and the other lists, each with
// its source, library and when it last synced or why it failed, turned on
// or off, synced now or deleted in place; a list is added from a source of
// the plugins with its parameters, library, quality profile and monitoring.
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  errorMessage,
  listKind,
  parseTags,
  type ServerEntry,
  useImportListActions,
  useImportLists,
  useImportListSources,
  useQualityProfiles,
  useServerLibraries,
} from "@mavio/client-ts";
import { type ImportList, ImportListMonitor, type ImportListSource } from "@mavio/proto/mavio/acquisition/v1/import_list_pb";
import { MediaKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { ListSubject } from "@mavio/proto/mavio/plugin/v1/list_pb";
import { type SettingField, SettingFieldType } from "@mavio/proto/mavio/plugin/v1/settings_pb";
import { useState } from "react";

import { t } from "../../i18n.ts";
import { Button, Group, Loading, Row } from "../../ui.tsx";
import { Confirm, Modal } from "../../controls/dialog.tsx";
import { Switch } from "../../controls/inputs.tsx";
import { Select } from "../../controls/select.tsx";
import { input } from "../../controls/styles.ts";
import { TagsRow } from "../discover-wanted.tsx";
import { AddRow, BackLink, fromNow, Page } from "./common.tsx";

/** The page of the import lists. */
export function ImportListsPage({ server }: { server: ServerEntry }) {
  const lists = useImportLists(server);
  const sources = useImportListSources(server);
  const [adding, setAdding] = useState(false);
  const all = lists.data ?? [];
  const follows = all.filter((l) => l.subjectId);
  const others = all.filter((l) => !l.subjectId);
  const sourceName = (l: ImportList) => sources.data?.find((s) => s.pluginId === l.pluginId && s.source?.id === l.source);
  return (
    <Page title={t("importlists.title")} message={t("importlists.message")} back={<BackLink section="acquisition" label={t("settings.acquisition")} />}>
      {lists.isError && <p className="type-callout break-words text-danger">{errorMessage(lists.error)}</p>}
      {lists.isPending && <Loading />}
      {lists.isSuccess && (
        <>
          <Group title={t("importlists.lists")}>
            {others.map((l) => (
              <ListRow key={l.id} server={server} list={l} source={sourceName(l)} />
            ))}
            {others.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("importlists.none")}</p>}
            <AddRow label={t("importlists.add")} onClick={() => setAdding(true)} />
          </Group>
          <Group title={t("importlists.follows")} footer={t("importlists.followsFooter")}>
            {follows.map((l) => (
              <ListRow key={l.id} server={server} list={l} source={sourceName(l)} />
            ))}
            {follows.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("importlists.noFollows")}</p>}
          </Group>
        </>
      )}
      {adding && <AddListDialog server={server} sources={sources.data ?? []} onClose={() => setAdding(false)} />}
    </Page>
  );
}

/** An import list: its name, source and last sync, turned on or off, synced or deleted. */
function ListRow({ server, list: l, source }: { server: ServerEntry; list: ImportList; source?: ImportListSource }) {
  const actions = useImportListActions(server);
  const [deleting, setDeleting] = useState(false);
  const [added, setAdded] = useState<number>();
  const synced = l.lastSyncTime && timestampDate(l.lastSyncTime);
  const detail = [
    l.kind === ItemKind.SERIES ? t("acquisition.series") : l.kind === ItemKind.JAV ? t("libraries.kindJav") : t("acquisition.movies"),
    source ? `${source.source?.name} · ${source.pluginName}` : l.pluginId,
    synced ? t("importlists.synced", { time: fromNow(synced) }) : t("importlists.neverSynced"),
    added !== undefined && t("importlists.added", { count: added }),
  ].filter(Boolean);
  const error = [actions.update, actions.sync, actions.remove].find((m) => m.isError)?.error;
  return (
    <div className="flex min-h-13 flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5">
      <div className="min-w-0 flex-1">
        <div className="type-body break-words">{l.name}</div>
        <div className="type-footnote break-words text-text-secondary">{detail.join(" · ")}</div>
        {l.lastError && <div className="type-footnote break-words text-danger">{l.lastError}</div>}
        {error !== undefined && <div className="type-footnote break-words text-danger">{errorMessage(error)}</div>}
      </div>
      <Switch on={l.enabled} label={t("importlists.enabled")} onChange={(enabled) => actions.update.mutate({ ...l, enabled })} />
      <Button variant="secondary" disabled={actions.sync.isPending} onClick={() => actions.sync.mutate(l.id, { onSuccess: setAdded })}>
        {actions.sync.isPending ? "…" : t("importlists.sync")}
      </Button>
      <Button variant="plain" className="text-danger" onClick={() => setDeleting(true)}>
        {t("action.delete")}
      </Button>
      {deleting && (
        <Confirm
          title={t("importlists.deleteTitle", { name: l.name })}
          message={t("importlists.deleteMessage")}
          action={t("action.delete")}
          busy={actions.remove.isPending}
          onCancel={() => setDeleting(false)}
          onConfirm={() => actions.remove.mutate(l.id, { onSettled: () => setDeleting(false) })}
        />
      )}
    </div>
  );
}

/** The JSON value of a parameter as its field takes it, from what was entered. */
function paramJson(f: SettingField, v: string | boolean): string {
  switch (f.type) {
    case SettingFieldType.NUMBER:
      return String(Number(v) || 0);
    case SettingFieldType.CHECKBOX:
      return JSON.stringify(!!v);
    case SettingFieldType.SELECT:
      return String(v);
    case SettingFieldType.TAG:
    case SettingFieldType.MULTI_SELECT:
      return JSON.stringify(parseTags(String(v)));
    default:
      return JSON.stringify(String(v));
  }
}

/** A parameter of a list source, entered as its type asks. */
function ParamRow({ field: f, value, onChange }: { field: SettingField; value: string | boolean; onChange: (v: string | boolean) => void }) {
  if (f.type === SettingFieldType.INFO) return null;
  return (
    <Row label={f.label || f.name} detail={f.helpText || undefined} wrap>
      {f.type === SettingFieldType.CHECKBOX ? (
        <Switch on={!!value} label={f.label || f.name} onChange={onChange} />
      ) : f.type === SettingFieldType.SELECT ? (
        <Select value={String(value)} label={f.label || f.name} className="w-56" options={f.options.map((o) => ({ value: o.valueJson, label: o.label }))} onChange={onChange} />
      ) : (
        <input
          className={`${input} w-56`}
          aria-label={f.label || f.name}
          inputMode={f.type === SettingFieldType.NUMBER ? "numeric" : undefined}
          value={String(value)}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </Row>
  );
}

/** The first value of a parameter: its default as entered. */
function initial(f: SettingField): string | boolean {
  if (!f.defaultJson) return f.type === SettingFieldType.SELECT ? (f.options[0]?.valueJson ?? "") : f.type === SettingFieldType.CHECKBOX ? false : "";
  if (f.type === SettingFieldType.SELECT) return f.defaultJson;
  try {
    const v: unknown = JSON.parse(f.defaultJson);
    return typeof v === "boolean" ? v : Array.isArray(v) ? v.join(", ") : String(v);
  } catch {
    return "";
  }
}

function AddListDialog({ server, sources, onClose }: { server: ServerEntry; sources: ImportListSource[]; onClose: () => void }) {
  const libraries = useServerLibraries(server);
  const profiles = useQualityProfiles(server).list;
  const { create } = useImportListActions(server);
  const [at, setAt] = useState(0);
  const source = sources[at];
  const kind = listKind(source?.source?.kinds ?? []);
  const series = kind === ItemKind.SERIES;
  const libraryOptions = (libraries.data ?? []).filter((l) => l.kind === (series ? LibraryKind.SHOWS : kind === ItemKind.JAV ? LibraryKind.JAV : LibraryKind.MOVIES)).map((l) => ({ value: l.id, label: l.name }));
  const profileOptions = (profiles.data ?? []).filter((p) => p.kind === (series ? MediaKind.SERIES : kind === ItemKind.JAV ? MediaKind.JAV : MediaKind.MOVIE)).map((p) => ({ value: p.id, label: p.name }));
  const [name, setName] = useState("");
  const [params, setParams] = useState<Record<string, string | boolean>>({});
  const [libraryId, setLibraryId] = useState<string>();
  const [profileId, setProfileId] = useState<string>();
  const [monitor, setMonitor] = useState(true);
  const [search, setSearch] = useState(false);
  const [tags, setTags] = useState("");
  const [after, setAfter] = useState("");
  const fields = (source?.source?.params ?? []).filter((f) => f.type !== SettingFieldType.INFO);
  const value = (f: SettingField) => params[f.name] ?? initial(f);
  const library = libraryId ?? libraryOptions[0]?.value ?? "";
  const profile = profileId ?? profileOptions[0]?.value ?? "";
  const choose = (i: number) => (setAt(i), setParams({}), setLibraryId(undefined), setProfileId(undefined));
  const submit = () =>
    create.mutate(
      {
        kind,
        name: name.trim() || source?.source?.name || "",
        pluginId: source?.pluginId ?? "",
        source: source?.source?.id ?? "",
        paramsJson: Object.fromEntries(fields.map((f) => [f.name, paramJson(f, value(f))])),
        libraryId: library,
        qualityProfileId: profile,
        tags: parseTags(tags),
        monitor: monitor ? ImportListMonitor.WANTED : ImportListMonitor.NONE,
        searchOnAdd: monitor && search,
        after: after ? { seconds: BigInt(Math.floor(new Date(after).getTime() / 1000)) } : undefined,
        enabled: true,
      },
      { onSuccess: onClose },
    );
  return (
    <Modal title={t("importlists.add")} onClose={onClose}>
      {sources.length === 0 ? (
        <p className="type-callout text-text-secondary">{t("importlists.noSources")}</p>
      ) : !libraries.isSuccess || !profiles.isSuccess ? (
        <Loading />
      ) : (
        <div className="-mx-6 flex min-h-0 flex-col gap-4 overflow-y-auto px-6 pb-1">
          <Group>
            <Row label={t("importlists.source")} detail={source?.source?.description || undefined} wrap>
              <Select
                value={String(at)}
                label={t("importlists.source")}
                className="w-56"
                options={sources.map((s, i) => ({ value: String(i), label: `${s.source?.name} · ${s.pluginName}` }))}
                onChange={(v) => choose(Number(v))}
              />
            </Row>
            <Row label={t("importlists.name")} wrap>
              <input className={`${input} w-56`} aria-label={t("importlists.name")} placeholder={source?.source?.name} value={name} onChange={(e) => setName(e.target.value)} />
            </Row>
            {fields.map((f) => (
              <ParamRow key={`${at}/${f.name}`} field={f} value={value(f)} onChange={(v) => setParams((p) => ({ ...p, [f.name]: v }))} />
            ))}
          </Group>
          {source?.source?.subject !== undefined && source.source.subject !== ListSubject.NONE && source.source.subject !== ListSubject.UNSPECIFIED && (
            <p className="type-footnote text-text-secondary">{t("importlists.subjectHint")}</p>
          )}
          <Group>
            <Row label={t("requestsettings.library")}>
              {libraryOptions.length > 0 ? (
                <Select value={library} label={t("requestsettings.library")} className="w-56" options={libraryOptions} onChange={setLibraryId} />
              ) : (
                <span className="type-callout text-text-secondary">{t("discover.addWantedNoLibrary")}</span>
              )}
            </Row>
            <Row label={t("requestsettings.profile")}>
              {profileOptions.length > 0 ? (
                <Select value={profile} label={t("requestsettings.profile")} className="w-56" options={profileOptions} onChange={setProfileId} />
              ) : (
                <span className="type-callout text-text-secondary">{t("discover.addWantedNoProfile")}</span>
              )}
            </Row>
            <Row label={t("importlists.monitor")} detail={t("importlists.monitorDetail")} wrap>
              <Switch on={monitor} label={t("importlists.monitor")} onChange={setMonitor} />
            </Row>
            {monitor && (
              <Row label={t("follow.search")} detail={t("follow.searchDetail")} wrap>
                <Switch on={search} label={t("follow.search")} onChange={setSearch} />
              </Row>
            )}
            <Row label={t("importlists.after")} detail={t("importlists.afterDetail")} wrap>
              <input type="date" className={`${input} w-56`} aria-label={t("importlists.after")} value={after} onChange={(e) => setAfter(e.target.value)} />
            </Row>
            <TagsRow value={tags} onChange={setTags} />
          </Group>
          {create.isError && <p className="type-callout break-words text-danger">{errorMessage(create.error)}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              {t("action.cancel")}
            </Button>
            <Button disabled={!library || !profile || create.isPending} onClick={submit}>
              {create.isPending ? "…" : t("importlists.addAction")}
            </Button>
          </div>
        </div>
      )}
    </Modal>
  );
}

// Following a person, studio or collection (docs/clients.md §6.3.32), for
// the server's administrators: an import list of each list source of the
// subject whose external ID it has, adding the subject's new titles to a
// library as wanted; Following unfollows after confirmation.
import {
  errorMessage,
  followList,
  listKind,
  type ServerEntry,
  useAdminServers,
  useImportListActions,
  useImportLists,
  useImportListSources,
  useQualityProfiles,
  useServerLibraries,
} from "@mavio/client-ts";
import type { ImportListSource } from "@mavio/proto/mavio/acquisition/v1/import_list_pb";
import { MediaKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import type { ListSubject } from "@mavio/proto/mavio/plugin/v1/list_pb";
import { useState } from "react";

import { t } from "../i18n.ts";
import { Button, Group, Loading, Row } from "../ui.tsx";
import { Confirm, Modal } from "../controls/dialog.tsx";
import { Checkbox, Switch } from "../controls/inputs.tsx";
import { Select } from "../controls/select.tsx";

/** What is followed: a person, studio or collection of the server, with its external IDs. */
export interface Subject {
  kind: ListSubject;
  id: string;
  name: string;
  externalIds: Record<string, string>;
}

/** The list sources that can follow a subject: of its kind, by an external ID it has. */
function sourcesOf(sources: ImportListSource[], subject: Subject): ImportListSource[] {
  return sources.filter((s) => s.source?.subject === subject.kind && !!subject.externalIds[s.source.subjectProvider]);
}

/** Follow, or Following, for the administrators of a server with list sources for the subject. */
export function FollowButton({ server, subject }: { server: ServerEntry; subject: Subject }) {
  const admin = useAdminServers().some((s) => s.id === server.id);
  const sources = useImportListSources(admin ? server : undefined);
  const follows = useImportLists(admin ? server : undefined, subject.id);
  const actions = useImportListActions(server);
  const [open, setOpen] = useState<"follow" | "unfollow">();
  const usable = sourcesOf(sources.data ?? [], subject);
  if (!admin || !follows.isSuccess || (usable.length === 0 && follows.data.length === 0)) return null;
  const following = follows.data.length > 0;
  const unfollow = () =>
    void Promise.all(follows.data.map((l) => actions.remove.mutateAsync(l.id)))
      .then(() => setOpen(undefined))
      .catch(() => {});
  return (
    <>
      <Button variant={following ? "secondary" : "primary"} onClick={() => setOpen(following ? "unfollow" : "follow")}>
        {following ? t("follow.following") : t("follow.follow")}
      </Button>
      {open === "follow" && <FollowDialog server={server} subject={subject} sources={usable} onClose={() => setOpen(undefined)} />}
      {open === "unfollow" && (
        <Confirm
          title={t("follow.unfollowTitle", { name: subject.name })}
          message={actions.remove.isError ? errorMessage(actions.remove.error) : t("follow.unfollowMessage")}
          action={t("follow.unfollow")}
          busy={actions.remove.isPending}
          onCancel={() => setOpen(undefined)}
          onConfirm={unfollow}
        />
      )}
    </>
  );
}

function FollowDialog({ server, subject, sources, onClose }: { server: ServerEntry; subject: Subject; sources: ImportListSource[]; onClose: () => void }) {
  const libraries = useServerLibraries(server);
  const profiles = useQualityProfiles(server).list;
  const actions = useImportListActions(server);
  const [chosen, setChosen] = useState(() => new Set(sources.map((_, i) => i)));
  const [targets, setTargets] = useState<Partial<Record<ItemKind, { libraryId?: string; qualityProfileId?: string }>>>({});
  const [search, setSearch] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const kinds = [...new Set(sources.filter((_, i) => chosen.has(i)).map((s) => listKind(s.source?.kinds ?? [])))];
  // JAV works go to JAV libraries with movie profiles.
  const libraryKind = (kind: ItemKind) => (kind === ItemKind.SERIES ? LibraryKind.SHOWS : kind === ItemKind.JAV ? LibraryKind.JAV : LibraryKind.MOVIES);
  const options = (kind: ItemKind) => ({
    libraries: (libraries.data ?? []).filter((l) => l.kind === libraryKind(kind)).map((l) => ({ value: l.id, label: l.name })),
    profiles: (profiles.data ?? []).filter((p) => p.kind === (kind === ItemKind.SERIES ? MediaKind.SERIES : kind === ItemKind.JAV ? MediaKind.JAV : MediaKind.MOVIE)).map((p) => ({ value: p.id, label: p.name })),
  });
  const target = (kind: ItemKind) => {
    const o = options(kind);
    return { libraryId: targets[kind]?.libraryId ?? o.libraries[0]?.value ?? "", qualityProfileId: targets[kind]?.qualityProfileId ?? o.profiles[0]?.value ?? "" };
  };
  const ready = kinds.length > 0 && kinds.every((k) => target(k).libraryId && target(k).qualityProfileId);
  const submit = async () => {
    setBusy(true);
    setError(undefined);
    try {
      for (const [i, s] of sources.entries()) {
        if (!chosen.has(i)) continue;
        const externalId = subject.externalIds[s.source?.subjectProvider ?? ""] ?? "";
        await actions.create.mutateAsync(followList(s, { id: subject.id, name: subject.name, externalId }, { ...target(listKind(s.source?.kinds ?? [])), search }));
      }
      onClose();
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal title={t("follow.title", { name: subject.name })} onClose={onClose}>
      {!libraries.isSuccess || !profiles.isSuccess ? (
        libraries.isError || profiles.isError ? (
          <p className="type-callout break-words text-danger">{errorMessage(libraries.error ?? profiles.error)}</p>
        ) : (
          <Loading />
        )
      ) : (
        <div className="-mx-6 flex min-h-0 flex-col gap-4 overflow-y-auto px-6 pb-1">
          <Group title={t("follow.lists")} footer={t("follow.footer")}>
            {sources.map((s, i) => (
              <Row key={`${s.pluginId}/${s.source?.id}`} label={s.source?.name ?? ""} detail={[s.source?.description, s.pluginName].filter(Boolean).join(" · ")}>
                <Checkbox
                  checked={chosen.has(i)}
                  label={s.source?.name ?? ""}
                  onChange={(on) =>
                    setChosen((c) => {
                      const n = new Set(c);
                      if (on) n.add(i);
                      else n.delete(i);
                      return n;
                    })
                  }
                />
              </Row>
            ))}
          </Group>
          {kinds.map((kind) => {
            const o = options(kind);
            const cur = target(kind);
            const set = (v: { libraryId?: string; qualityProfileId?: string }) => setTargets((x) => ({ ...x, [kind]: { ...cur, ...v } }));
            return (
              <Group key={kind} title={kind === ItemKind.SERIES ? t("acquisition.series") : kind === ItemKind.JAV ? t("libraries.kindJav") : t("acquisition.movies")}>
                <Row label={t("requestsettings.library")}>
                  {o.libraries.length > 0 ? (
                    <Select value={cur.libraryId} label={t("requestsettings.library")} className="w-56" options={o.libraries} onChange={(libraryId) => set({ libraryId })} />
                  ) : (
                    <span className="type-callout text-text-secondary">{t("discover.addWantedNoLibrary")}</span>
                  )}
                </Row>
                <Row label={t("requestsettings.profile")}>
                  {o.profiles.length > 0 ? (
                    <Select
                      value={cur.qualityProfileId}
                      label={t("requestsettings.profile")}
                      className="w-56"
                      options={o.profiles}
                      onChange={(qualityProfileId) => set({ qualityProfileId })}
                    />
                  ) : (
                    <span className="type-callout text-text-secondary">{t("discover.addWantedNoProfile")}</span>
                  )}
                </Row>
              </Group>
            );
          })}
          <Group>
            <Row label={t("follow.search")} detail={t("follow.searchDetail")} wrap>
              <Switch on={search} label={t("follow.search")} onChange={setSearch} />
            </Row>
          </Group>
          {error !== undefined && <p className="type-callout break-words text-danger">{errorMessage(error)}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              {t("action.cancel")}
            </Button>
            <Button disabled={!ready || busy} onClick={() => void submit()}>
              {busy ? "…" : t("follow.follow")}
            </Button>
          </div>
        </div>
      )}
    </Modal>
  );
}

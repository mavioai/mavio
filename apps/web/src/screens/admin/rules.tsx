// Acquisition's rules (docs/clients.md §6.3.11): delay profiles, which
// hold releases back for better ones, in order; and release profiles,
// which require or ignore terms in releases' titles.
import { create } from "@bufbuild/protobuf";
import { type Duration, durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import { errorMessage, type ServerEntry, useDelayProfiles, useIndexers, useReleaseProfiles } from "@mavio/client-ts";
import {
  type DelayProfile,
  DelayProfileSchema,
  type ReleaseProfile,
  ReleaseProfileSchema,
} from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { DownloadProtocol, IndexerRefSchema } from "@mavio/proto/mavio/acquisition/v1/release_pb";
import { type ReactNode, useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { Group, Row } from "../../ui.tsx";
import { Switch } from "../../controls/inputs.tsx";
import { Select } from "../../controls/select.tsx";
import { AddRow, BackLink, Page, patched } from "./common.tsx";
import { Confirm, FormFoot, Modal, Sheet } from "../../controls/dialog.tsx";
import { input } from "../../controls/styles.ts";
import { NumberInput } from "./quality.tsx";

const back = () => <BackLink section="acquisition" label={t("settings.acquisition")} />;

export const splitList = (s: string, by: RegExp) =>
  s
    .split(by)
    .map((x) => x.trim())
    .filter(Boolean);

/** A row of a list that opens its entry's dialog or sheet. */
export function EntryRow({ label, detail, disabled, onClick, trailing }: { label: ReactNode; detail?: ReactNode; disabled?: boolean; onClick: () => void; trailing?: ReactNode }) {
  return (
    <div className="flex min-h-13 items-center gap-1 pr-2">
      <button type="button" disabled={disabled} onClick={onClick} className="min-w-0 flex-1 px-4 py-2.5 text-left enabled:hover:tint">
        <div className="truncate type-body">{label}</div>
        {detail && <div className="type-footnote break-words text-text-secondary">{detail}</div>}
      </button>
      {trailing}
    </div>
  );
}

/**
 * The dialog, or with sheet the sheet, editing one entry of a list: its
 * rows in a group, saved by the foot's action or Return, deleted, when
 * onRemove allows it, after an alert confirms it.
 */
export function EditSurface({
  sheet = false,
  title,
  changed,
  valid,
  busy,
  error,
  onSave,
  onCancel,
  onRemove,
  children,
}: {
  sheet?: boolean;
  title: ReactNode;
  changed: boolean;
  valid: boolean;
  busy: boolean;
  error?: unknown;
  onSave: () => void;
  onCancel: () => void;
  onRemove?: () => void;
  children: ReactNode;
}) {
  const [removing, setRemoving] = useState(false);
  const Surface = sheet ? Sheet : Modal;
  return (
    <Surface title={title} changed={changed} onClose={onCancel}>
      {removing && onRemove && (
        <Confirm
          title={t("rules.removeTitle")}
          message={error != null ? errorMessage(error) : undefined}
          action={t("rules.remove")}
          busy={busy}
          onCancel={() => setRemoving(false)}
          onConfirm={onRemove}
        />
      )}
      <form
        className="flex flex-1 flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (valid && !busy) onSave();
        }}
      >
        <Group>{children}</Group>
        <FormFoot
          action={t("action.save")}
          busy={busy}
          disabled={!valid}
          error={error != null && !removing ? errorMessage(error) : undefined}
          onCancel={onCancel}
          remove={onRemove && { label: t("rules.remove"), onClick: () => setRemoving(true) }}
        />
      </form>
    </Surface>
  );
}

/** Whether a form's draft differs from what it started as. */
export const differs = (a: object, b: object) => JSON.stringify(a) !== JSON.stringify(b);

const minutes = (d?: Duration) => (d ? Math.round(durationMs(d) / 60_000) : 0);

/** Acquisition's page of the delay profiles. */
export function DelayProfilesPage({ server }: { server: ServerEntry }) {
  const delays = useDelayProfiles(server);
  // The profile edited, by ID; "new" for one to add.
  const [editing, setEditing] = useState<string>();
  const list = delays.list.data ?? [];
  const ordered = list.filter((p) => !p.default);
  const move = (i: number, by: number) => {
    const ids = ordered.map((p) => p.id);
    const [id] = ids.splice(i, 1);
    ids.splice(i + by, 0, id);
    delays.reorder.mutate(ids);
  };
  const summary = (p: DelayProfile) => {
    const protocols = [p.enableUsenet && t("acquisition.usenet"), p.enableTorrent && t("acquisition.torrent"), p.enableEd2k && t("acquisition.edonkey")]
      .filter(Boolean)
      .join(" + ");
    return [
      protocols,
      t("rules.prefers", { protocol: protocolName(p.preferredProtocol) }),
      p.enableUsenet && t("rules.usenetDelayOf", { minutes: minutes(p.usenetDelay) }),
      p.enableTorrent && t("rules.torrentDelayOf", { minutes: minutes(p.torrentDelay) }),
      p.enableEd2k && t("rules.edonkeyDelayOf", { minutes: minutes(p.ed2kDelay) }),
    ]
      .filter(Boolean)
      .join(" · ");
  };
  const close = () => setEditing(undefined);
  const reset = () => (delays.create.reset(), delays.update.reset(), delays.remove.reset());
  return (
    <Page title={t("acquisition.delays")} message={t("rules.delaysMessage")} back={back()}>
      <Group title={t("rules.delaysInOrder")} footer={t("rules.delaysFooter")}>
        {list.map((p) => (
            <EntryRow
              key={p.id}
              label={p.default ? t("rules.defaultDelay") : p.tags.join(", ")}
              detail={summary(p)}
              onClick={() => (reset(), setEditing(p.id))}
              trailing={
                !p.default && (
                  <>
                    <button type="button" aria-label={t("acquisition.moveUp")} disabled={p.order === ordered[0]?.order || delays.reorder.isPending} onClick={() => move(ordered.indexOf(p), -1)} className="rounded-md p-1.5 text-text-secondary hover:bg-fill disabled:opacity-30">
                      <Icon name="back" size={16} className="rotate-90" />
                    </button>
                    <button type="button" aria-label={t("acquisition.moveDown")} disabled={p === ordered.at(-1) || delays.reorder.isPending} onClick={() => move(ordered.indexOf(p), 1)} className="rounded-md p-1.5 text-text-secondary hover:bg-fill disabled:opacity-30">
                      <Icon name="back" size={16} className="-rotate-90" />
                    </button>
                  </>
                )
              }
            />
        ))}
        {delays.list.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(delays.list.error)}</p>}
        {delays.reorder.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(delays.reorder.error)}</p>}
        {delays.list.isSuccess && <AddRow label={t("rules.addDelay")} onClick={() => (reset(), setEditing("new"))} />}
      </Group>
      {editing === "new" && (
        <DelayForm
          profile={create(DelayProfileSchema, { enableUsenet: true, enableTorrent: true, enableEd2k: true, preferredProtocol: DownloadProtocol.USENET })}
          busy={delays.create.isPending}
          error={delays.create.error}
          onCancel={close}
          onSave={(x) => delays.create.mutate(x, { onSuccess: close })}
        />
      )}
      {list
        .filter((p) => p.id === editing)
        .map((p) => (
          <DelayForm
            key={p.id}
            profile={p}
            busy={delays.update.isPending || delays.remove.isPending}
            error={delays.update.error ?? delays.remove.error}
            onCancel={close}
            onSave={(x) => delays.update.mutate(x, { onSuccess: close })}
            onRemove={p.default ? undefined : () => delays.remove.mutate(p.id, { onSuccess: close })}
          />
        ))}
    </Page>
  );
}

/** The name of a download protocol. */
function protocolName(p: DownloadProtocol): string {
  switch (p) {
    case DownloadProtocol.TORRENT:
      return t("acquisition.torrent");
    case DownloadProtocol.ED2K:
      return t("acquisition.edonkey");
  }
  return t("acquisition.usenet");
}

function DelayForm({
  profile,
  busy,
  error,
  onCancel,
  onSave,
  onRemove,
}: {
  profile: DelayProfile;
  busy: boolean;
  error?: unknown;
  onCancel: () => void;
  onSave: (p: DelayProfile) => void;
  onRemove?: () => void;
}) {
  const [initial] = useState(() => ({
    usenet: profile.enableUsenet,
    torrent: profile.enableTorrent,
    ed2k: profile.enableEd2k,
    preferred: (profile.preferredProtocol || DownloadProtocol.USENET) as DownloadProtocol,
    usenetDelay: minutes(profile.usenetDelay),
    torrentDelay: minutes(profile.torrentDelay),
    ed2kDelay: minutes(profile.ed2kDelay),
    bypassQuality: profile.bypassIfHighestQuality,
    bypassScore: profile.bypassIfAboveCustomFormatScore,
    minScore: profile.minimumCustomFormatScore,
    tags: profile.tags.join(", "),
  }));
  const [d, setD] = useState(initial);
  const set = (patch: Partial<typeof d>) => setD((x) => ({ ...x, ...patch }));
  const tags = splitList(d.tags, /,/);
  const enabled = [d.usenet && DownloadProtocol.USENET, d.torrent && DownloadProtocol.TORRENT, d.ed2k && DownloadProtocol.ED2K].filter(
    (p): p is DownloadProtocol => p !== false,
  );
  const preferred = enabled.includes(d.preferred) ? d.preferred : (enabled[0] ?? DownloadProtocol.USENET);
  const valid = enabled.length > 0 && (profile.default || tags.length > 0);
  const toggle = (key: "usenet" | "torrent" | "ed2k" | "bypassQuality" | "bypassScore", label: string, detail?: string) => (
    <Row label={label} detail={detail} wrap>
      <Switch on={d[key]} label={label} onChange={(on) => set({ [key]: on })} />
    </Row>
  );
  return (
    <EditSurface
      title={!profile.id ? t("rules.newDelay") : t("rules.editDelay")}
      changed={differs(d, initial)}
      valid={valid}
      busy={busy}
      error={error}
      onCancel={onCancel}
      onRemove={onRemove}
      onSave={() =>
        onSave(
          patched(DelayProfileSchema, profile, {
            enableUsenet: d.usenet,
            enableTorrent: d.torrent,
            enableEd2k: d.ed2k,
            preferredProtocol: preferred,
            usenetDelay: durationFromMs(d.usenetDelay * 60_000),
            torrentDelay: durationFromMs(d.torrentDelay * 60_000),
            ed2kDelay: durationFromMs(d.ed2kDelay * 60_000),
            bypassIfHighestQuality: d.bypassQuality,
            bypassIfAboveCustomFormatScore: d.bypassScore,
            minimumCustomFormatScore: d.minScore,
            tags: profile.default ? [] : tags,
          }),
        )
      }
    >
      {!profile.default && (
        <Row label={t("rules.tags")} detail={t("rules.delayTagsDetail")} wrap>
          <input autoFocus className={`${input} sm:w-56`} aria-label={t("rules.tags")} value={d.tags} onChange={(e) => set({ tags: e.target.value })} />
        </Row>
      )}
      {toggle("usenet", t("acquisition.usenet"))}
      {toggle("torrent", t("acquisition.torrent"))}
      {toggle("ed2k", t("acquisition.edonkey"))}
      {enabled.length > 1 && (
        <Row label={t("rules.preferred")}>
          <Select
            value={String(preferred)}
            label={t("rules.preferred")}
            options={enabled.map((p) => ({ value: String(p), label: protocolName(p) }))}
            onChange={(v) => set({ preferred: Number(v) as DownloadProtocol })}
          />
        </Row>
      )}
      {d.usenet && (
        <Row label={t("rules.usenetDelay")} detail={t("rules.minutes")} wrap>
          <NumberInput value={d.usenetDelay} max={525600} label={t("rules.usenetDelay")} onChange={(v) => set({ usenetDelay: Math.trunc(v) })} />
        </Row>
      )}
      {d.torrent && (
        <Row label={t("rules.torrentDelay")} detail={t("rules.minutes")} wrap>
          <NumberInput value={d.torrentDelay} max={525600} label={t("rules.torrentDelay")} onChange={(v) => set({ torrentDelay: Math.trunc(v) })} />
        </Row>
      )}
      {d.ed2k && (
        <Row label={t("rules.edonkeyDelay")} detail={t("rules.minutes")} wrap>
          <NumberInput value={d.ed2kDelay} max={525600} label={t("rules.edonkeyDelay")} onChange={(v) => set({ ed2kDelay: Math.trunc(v) })} />
        </Row>
      )}
      {toggle("bypassQuality", t("rules.bypassQuality"), t("rules.bypassQualityDetail"))}
      {toggle("bypassScore", t("rules.bypassScore"))}
      {d.bypassScore && (
        <Row label={t("rules.minScore")}>
          <NumberInput value={d.minScore} min={-100000} max={100000} label={t("rules.minScore")} onChange={(v) => set({ minScore: Math.trunc(v) })} />
        </Row>
      )}
    </EditSurface>
  );
}

/** Acquisition's page of the release profiles. */
export function ReleaseProfilesPage({ server }: { server: ServerEntry }) {
  const releases = useReleaseProfiles(server);
  const indexers = useIndexers(server);
  const [editing, setEditing] = useState<string>();
  const list = releases.list.data ?? [];
  const close = () => setEditing(undefined);
  const reset = () => (releases.create.reset(), releases.update.reset(), releases.remove.reset());
  const indexerName = (p: ReleaseProfile) =>
    p.indexer && (indexers.data?.indexers.find((x) => x.pluginId === p.indexer?.pluginId && x.id === p.indexer?.indexerId)?.name ?? p.indexer.indexerId);
  const form = (p: ReleaseProfile, isNew: boolean) => (
    <ReleaseForm
      key={p.id || "new"}
      profile={p}
      indexers={indexers.data?.indexers ?? []}
      busy={releases.create.isPending || releases.update.isPending || releases.remove.isPending}
      error={releases.create.error ?? releases.update.error ?? releases.remove.error}
      onCancel={close}
      onSave={(x) => (isNew ? releases.create : releases.update).mutate(x, { onSuccess: close })}
      onRemove={isNew ? undefined : () => releases.remove.mutate(p.id, { onSuccess: close })}
    />
  );
  return (
    <Page title={t("acquisition.releases")} message={t("rules.releasesMessage")} back={back()}>
      <Group title={t("acquisition.releases")} footer={t("rules.releasesFooter")}>
        {list.map((p) => (
            <EntryRow
              key={p.id}
              label={p.name || t("rules.unnamed")}
              detail={[
                !p.enabled && t("acquisition.off"),
                p.required.length > 0 && t("rules.requiredCount", { count: p.required.length }),
                p.ignored.length > 0 && t("rules.ignoredCount", { count: p.ignored.length }),
                indexerName(p),
                p.tags.join(", "),
              ]
                .filter(Boolean)
                .join(" · ")}
              onClick={() => (reset(), setEditing(p.id))}
            />
        ))}
        {releases.list.isSuccess && list.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("rules.noReleases")}</p>}
        {releases.list.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(releases.list.error)}</p>}
        {releases.list.isSuccess && <AddRow label={t("rules.addRelease")} onClick={() => (reset(), setEditing("new"))} />}
      </Group>
      {editing === "new" && form(create(ReleaseProfileSchema, { enabled: true }), true)}
      {list.filter((p) => p.id === editing).map((p) => form(p, false))}
    </Page>
  );
}

function ReleaseForm({
  profile,
  indexers,
  busy,
  error,
  onCancel,
  onSave,
  onRemove,
}: {
  profile: ReleaseProfile;
  indexers: { pluginId: string; id: string; name: string }[];
  busy: boolean;
  error?: unknown;
  onCancel: () => void;
  onSave: (p: ReleaseProfile) => void;
  onRemove?: () => void;
}) {
  const [initial] = useState(() => ({
    name: profile.name,
    enabled: profile.enabled,
    required: profile.required.join("\n"),
    ignored: profile.ignored.join("\n"),
    indexer: profile.indexer ? `${profile.indexer.pluginId}/${profile.indexer.indexerId}` : "",
    tags: profile.tags.join(", "),
  }));
  const [d, setD] = useState(initial);
  const set = (patch: Partial<typeof d>) => setD((x) => ({ ...x, ...patch }));
  const required = splitList(d.required, /\n/);
  const ignored = splitList(d.ignored, /\n/);
  const terms = (key: "required" | "ignored", label: string, detail: string) => (
    <div className="flex flex-col gap-1.5 px-4 py-2.5">
      <div className="type-body">{label}</div>
      <div className="type-footnote text-text-secondary">{detail}</div>
      <textarea rows={3} className={`${input} py-2 font-mono`} aria-label={label} value={d[key]} onChange={(e) => set({ [key]: e.target.value })} />
    </div>
  );
  const [plugin, id] = d.indexer.split("/");
  return (
    <EditSurface
      sheet
      title={profile.id ? t("rules.editRelease") : t("rules.newRelease")}
      changed={differs(d, initial)}
      valid={required.length + ignored.length > 0}
      busy={busy}
      error={error}
      onCancel={onCancel}
      onRemove={onRemove}
      onSave={() =>
        onSave(
          create(ReleaseProfileSchema, {
            id: profile.id,
            name: d.name.trim(),
            enabled: d.enabled,
            required,
            ignored,
            indexer: d.indexer ? create(IndexerRefSchema, { pluginId: plugin, indexerId: id }) : undefined,
            tags: splitList(d.tags, /,/),
          }),
        )
      }
    >
      <Row label={t("rules.name")}>
        <input autoFocus className={`${input} sm:w-72`} aria-label={t("rules.name")} value={d.name} onChange={(e) => set({ name: e.target.value })} />
      </Row>
      <Row label={t("rules.enabled")}>
        <Switch on={d.enabled} label={t("rules.enabled")} onChange={(enabled) => set({ enabled })} />
      </Row>
      {terms("required", t("rules.required"), t("rules.requiredDetail"))}
      {terms("ignored", t("rules.ignored"), t("rules.ignoredDetail"))}
      <Row label={t("rules.indexer")}>
        <Select
          value={d.indexer}
          label={t("rules.indexer")}
          className="w-48"
          options={[
            { value: "", label: t("rules.allIndexers") },
            ...indexers.map((x) => ({ value: `${x.pluginId}/${x.id}`, label: x.name })),
            ...(d.indexer && !indexers.some((x) => `${x.pluginId}/${x.id}` === d.indexer) ? [{ value: d.indexer, label: id ?? d.indexer }] : []),
          ]}
          onChange={(indexer) => set({ indexer })}
        />
      </Row>
      <Row label={t("rules.tags")} detail={t("rules.releaseTagsDetail")} wrap>
        <input className={`${input} sm:w-72`} aria-label={t("rules.tags")} value={d.tags} onChange={(e) => set({ tags: e.target.value })} />
      </Row>
    </EditSurface>
  );
}

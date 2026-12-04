// Acquisition's rules of Chinese releases and metadata (docs/chinese.md):
// title rules, MoviePilot's 识别词, which block or rewrite releases'
// titles before they are parsed, with a test of a title against them; and
// library rules, MoviePilot's categories, which choose the library and
// quality profile of a movie or series added by a request or by hand.
import { create } from "@bufbuild/protobuf";
import { errorMessage, type ServerEntry, useLibraryRules, useQualityProfiles, useServerLibraries, useTestTitleRules, useTitleRules } from "@mavio/client-ts";
import { type LibraryRule, type LibraryRulePreset, LibraryRuleSchema } from "@mavio/proto/mavio/acquisition/v1/library_rule_pb";
import { MediaKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { type TestTitleRulesResponse, type TitleRule, TitleRuleKind, TitleRuleSchema } from "@mavio/proto/mavio/acquisition/v1/title_rule_pb";
import { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { Button, Group, Row } from "../../ui.tsx";
import { Switch } from "../../controls/inputs.tsx";
import { Select } from "../../controls/select.tsx";
import { input } from "../../controls/styles.ts";
import { BackLink, Page } from "./common.tsx";
import { NumberInput } from "./quality.tsx";
import { EntryRow, FormButtons, splitList } from "./rules.tsx";

const back = () => <BackLink section="acquisition" label={t("settings.acquisition")} />;

/** Buttons moving an entry up and down its list. */
function MoveButtons({ first, last, busy, onMove }: { first: boolean; last: boolean; busy: boolean; onMove: (by: number) => void }) {
  return (
    <>
      <button type="button" aria-label={t("acquisition.moveUp")} disabled={first || busy} onClick={() => onMove(-1)} className="rounded-md p-1.5 text-text-secondary hover:bg-fill disabled:opacity-30">
        <Icon name="back" size={16} className="rotate-90" />
      </button>
      <button type="button" aria-label={t("acquisition.moveDown")} disabled={last || busy} onClick={() => onMove(1)} className="rounded-md p-1.5 text-text-secondary hover:bg-fill disabled:opacity-30">
        <Icon name="back" size={16} className="-rotate-90" />
      </button>
    </>
  );
}

/** The IDs of a list with the one at i moved by places. */
const moved = (ids: string[], i: number, by: number) => {
  const out = [...ids];
  const [id] = out.splice(i, 1);
  out.splice(i + by, 0, id);
  return out;
};

const ruleKinds: Record<TitleRuleKind, () => string> = {
  [TitleRuleKind.UNSPECIFIED]: () => "",
  [TitleRuleKind.BLOCK]: () => t("titlerules.block"),
  [TitleRuleKind.REPLACE]: () => t("titlerules.replace"),
  [TitleRuleKind.OFFSET]: () => t("titlerules.offset"),
  [TitleRuleKind.REPLACE_OFFSET]: () => t("titlerules.replaceOffset"),
};

/** Acquisition's page of the title rules, every title's, in order. */
export function TitleRulesPage({ server }: { server: ServerEntry }) {
  return (
    <Page title={t("titlerules.title")} message={t("titlerules.message")} back={back()}>
      <TitleRulesList server={server} />
      <TitleRulesTest server={server} />
    </Page>
  );
}

/**
 * The title rules of a wanted movie or series, applied to its releases and
 * files after every title's (docs/chinese.md §4), with a test of a title
 * against both.
 */
export function ItemTitleRules({ server, itemId }: { server: ServerEntry; itemId: string }) {
  return (
    <>
      <TitleRulesList server={server} itemId={itemId} />
      <TitleRulesTest server={server} itemId={itemId} />
    </>
  );
}

/** The title rules, every title's or an item's, in order, to add, edit and move. */
function TitleRulesList({ server, itemId = "" }: { server: ServerEntry; itemId?: string }) {
  const rules = useTitleRules(server, itemId);
  const [editing, setEditing] = useState<string>();
  const list = rules.list.data ?? [];
  const close = () => setEditing(undefined);
  const reset = () => (rules.create.reset(), rules.update.reset(), rules.remove.reset());
  const form = (r: TitleRule, isNew: boolean) => (
    <TitleRuleForm
      key={r.id || "new"}
      server={server}
      rule={r}
      busy={rules.create.isPending || rules.update.isPending || rules.remove.isPending}
      error={rules.create.error ?? rules.update.error ?? rules.remove.error}
      onCancel={close}
      onSave={(x) => (isNew ? rules.create : rules.update).mutate(x, { onSuccess: close })}
      onRemove={isNew ? undefined : () => rules.remove.mutate(r.id, { onSuccess: close })}
    />
  );
  return (
    <Group
      title={
        <span className="flex items-center justify-between gap-3">
          {itemId ? t("titlerules.ofTitle") : t("titlerules.inOrder")}
          {editing === undefined && (
            <Button variant="plain" onClick={() => (reset(), setEditing("new"))}>
              {t("rules.add")}
            </Button>
          )}
        </span>
      }
      footer={itemId ? t("titlerules.ofTitleFooter") : t("titlerules.footer")}
    >
      {list.map((r, i) =>
        editing === r.id ? (
          form(r, false)
        ) : (
          <EntryRow
            key={r.id}
            label={<span className="font-mono">{r.line}</span>}
            detail={[!r.enabled && t("acquisition.off"), ruleKinds[r.kind](), r.comment].filter(Boolean).join(" · ")}
            disabled={editing !== undefined}
            onClick={() => (reset(), setEditing(r.id))}
            trailing={
              <MoveButtons
                first={i === 0}
                last={i === list.length - 1}
                busy={rules.reorder.isPending}
                onMove={(by) => rules.reorder.mutate(moved(list.map((x) => x.id), i, by))}
              />
            }
          />
        ),
      )}
      {editing === "new" && form(create(TitleRuleSchema, { enabled: true, itemId: itemId || undefined }), true)}
      {rules.list.isSuccess && list.length === 0 && editing === undefined && <p className="px-4 py-3 type-callout text-text-secondary">{t("titlerules.none")}</p>}
      {rules.list.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(rules.list.error)}</p>}
      {rules.reorder.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(rules.reorder.error)}</p>}
    </Group>
  );
}

function TitleRuleForm({
  server,
  rule,
  busy,
  error,
  onCancel,
  onSave,
  onRemove,
}: {
  server: ServerEntry;
  rule: TitleRule;
  busy: boolean;
  error?: unknown;
  onCancel: () => void;
  onSave: (r: TitleRule) => void;
  onRemove?: () => void;
}) {
  const [d, setD] = useState(() => ({ line: rule.line, enabled: rule.enabled, comment: rule.comment }));
  const set = (patch: Partial<typeof d>) => setD((x) => ({ ...x, ...patch }));
  const check = useTestTitleRules(server);
  const line = d.line.trim();
  return (
    <div className="flex flex-col divide-y divide-border bg-background/40">
      <div className="flex flex-col gap-1.5 px-4 py-2.5">
        <div className="type-body">{t("titlerules.line")}</div>
        <div className="type-footnote text-text-secondary">{t("titlerules.lineDetail")}</div>
        <input className={`${input} font-mono`} aria-label={t("titlerules.line")} value={d.line} onChange={(e) => (set({ line: e.target.value }), check.reset())} />
        {check.data?.invalid.map((x) => (
          <span key={x.line} className="type-footnote break-words text-danger">
            {x.message}
          </span>
        ))}
      </div>
      <Row label={t("rules.enabled")}>
        <Switch on={d.enabled} label={t("rules.enabled")} onChange={(enabled) => set({ enabled })} />
      </Row>
      <Row label={t("titlerules.comment")}>
        <input className={`${input} sm:w-72`} aria-label={t("titlerules.comment")} value={d.comment} onChange={(e) => set({ comment: e.target.value })} />
      </Row>
      <FormButtons
        valid={line !== ""}
        busy={busy}
        error={error}
        onCancel={onCancel}
        onRemove={onRemove}
        onSave={() =>
          // A line that does not parse is shown, not saved.
          check.mutate(
            { title: "-", lines: [line] },
            { onSuccess: (r) => r.invalid.length === 0 && onSave(create(TitleRuleSchema, { id: rule.id, line, enabled: d.enabled, comment: d.comment.trim(), itemId: rule.itemId || undefined })) },
          )
        }
      />
    </div>
  );
}

/** Tests a release's title against the saved title rules, every title's and, with itemId, the item's. */
function TitleRulesTest({ server, itemId = "" }: { server: ServerEntry; itemId?: string }) {
  const check = useTestTitleRules(server);
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const run = () => title.trim() && check.mutate({ title: title.trim(), description: description.trim(), itemId: itemId || undefined });
  return (
    <Group title={t("titlerules.test")} footer={t("titlerules.testFooter")}>
      <div className="flex flex-col gap-2 px-4 py-2.5">
        <input className={`${input} font-mono`} aria-label={t("titlerules.testTitle")} placeholder={t("titlerules.testTitle")} value={title} onChange={(e) => setTitle(e.target.value)} onKeyDown={(e) => e.key === "Enter" && run()} />
        <input className={input} aria-label={t("titlerules.testDescription")} placeholder={t("titlerules.testDescription")} value={description} onChange={(e) => setDescription(e.target.value)} onKeyDown={(e) => e.key === "Enter" && run()} />
        <div className="flex items-center gap-3">
          <Button disabled={!title.trim() || check.isPending} onClick={run}>
            {check.isPending ? "…" : t("titlerules.run")}
          </Button>
          {check.isError && <span className="type-callout break-words text-danger">{errorMessage(check.error)}</span>}
        </div>
      </div>
      {check.data && <TestResult result={check.data} />}
    </Group>
  );
}

function TestResult({ result: r }: { result: TestTitleRulesResponse }) {
  const p = r.parsed;
  const row = (label: string, value: string | undefined) =>
    value ? (
      <div className="flex gap-3 px-4 py-1.5 type-callout">
        <span className="w-28 shrink-0 text-text-secondary">{label}</span>
        <span className="min-w-0 break-words">{value}</span>
      </div>
    ) : null;
  const episodes = p ? (p.episodes.length > 0 ? p.episodes.join(", ") : p.absoluteEpisodes.join(", ")) : "";
  return (
    <div className="flex flex-col py-1.5">
      {row(t("titlerules.result"), r.title)}
      {row(t("titlerules.testDescription"), r.description)}
      {row(t("titlerules.applied"), r.applied.length > 0 ? r.applied.join("\n") : t("titlerules.noneApplied"))}
      {p && (
        <>
          {row(t("titlerules.parsedTitles"), p.titles.join(" / "))}
          {row(t("titlerules.year"), p.year ? String(p.year) : "")}
          {row(t("titlerules.season"), p.season || p.fullSeason ? String(p.season) : "")}
          {row(t("titlerules.episodes"), episodes)}
          {row(t("titlerules.quality"), p.quality?.name)}
          {row(t("titlerules.group"), p.releaseGroup)}
        </>
      )}
      {row(
        t("titlerules.ids"),
        Object.entries(r.explicitIds)
          .map(([k, v]) => `${k}: ${v}`)
          .join(", "),
      )}
    </div>
  );
}

const ruleKindsOf = [
  { kind: ItemKind.MOVIE, library: LibraryKind.MOVIES, profile: MediaKind.MOVIE, title: () => t("acquisition.movies") },
  { kind: ItemKind.SERIES, library: LibraryKind.SHOWS, profile: MediaKind.SERIES, title: () => t("acquisition.series") },
];

/** Acquisition's page of the library rules, of movies and of series, in order. */
export function LibraryRulesPage({ server }: { server: ServerEntry }) {
  const rules = useLibraryRules(server);
  const libraries = useServerLibraries(server).data ?? [];
  const profiles = useQualityProfiles(server).list.data ?? [];
  // The rule edited, by ID; "new-<kind>" for one to add.
  const [editing, setEditing] = useState<string>();
  const [preset, setPreset] = useState<LibraryRulePreset>();
  const list = rules.list.data?.rules ?? [];
  const presets = rules.list.data?.presets ?? [];
  const close = () => (setEditing(undefined), setPreset(undefined));
  const reset = () => (rules.create.reset(), rules.update.reset(), rules.remove.reset());
  const libraryName = (id: string) => libraries.find((l) => l.id === id)?.name ?? id;
  return (
    <Page title={t("libraryrules.title")} message={t("libraryrules.message")} back={back()}>
      {ruleKindsOf.map(({ kind, library, profile, title }) => {
        const ofKind = list.filter((r) => r.kind === kind);
        const form = (r: LibraryRule, isNew: boolean) => (
          <LibraryRuleForm
            key={r.id || "new"}
            rule={r}
            libraries={libraries.filter((l) => l.kind === library).map((l) => ({ value: l.id, label: l.name }))}
            profiles={profiles.filter((p) => p.kind === profile).map((p) => ({ value: p.id, label: p.name }))}
            busy={rules.create.isPending || rules.update.isPending || rules.remove.isPending}
            error={rules.create.error ?? rules.update.error ?? rules.remove.error}
            onCancel={close}
            onSave={(x) => (isNew ? rules.create : rules.update).mutate(x, { onSuccess: close })}
            onRemove={isNew ? undefined : () => rules.remove.mutate(r.id, { onSuccess: close })}
          />
        );
        const kindPresets = presets.filter((p) => p.kind === kind);
        return (
          <Group
            key={kind}
            title={
              <span className="flex items-center justify-between gap-3">
                {t("libraryrules.of", { kind: title() })}
                {editing === undefined && (
                  <span className="flex items-center gap-2">
                    {kindPresets.length > 0 && (
                      <Select
                        value=""
                        label={t("libraryrules.fromPreset")}
                        className="w-44"
                        options={[{ value: "", label: t("libraryrules.fromPreset") }, ...kindPresets.map((p) => ({ value: p.name, label: p.name }))]}
                        onChange={(name) => {
                          const p = kindPresets.find((x) => x.name === name);
                          if (p) (reset(), setPreset(p), setEditing(`new-${kind}`));
                        }}
                      />
                    )}
                    <Button variant="plain" onClick={() => (reset(), setPreset(undefined), setEditing(`new-${kind}`))}>
                      {t("rules.add")}
                    </Button>
                  </span>
                )}
              </span>
            }
            footer={t("libraryrules.footer")}
          >
            {ofKind.map((r, i) =>
              editing === r.id ? (
                form(r, false)
              ) : (
                <EntryRow
                  key={r.id}
                  label={r.name}
                  detail={[!r.enabled && t("acquisition.off"), libraryName(r.libraryId), conditionSummary(r)].filter(Boolean).join(" · ")}
                  disabled={editing !== undefined}
                  onClick={() => (reset(), setEditing(r.id))}
                  trailing={
                    <MoveButtons
                      first={i === 0}
                      last={i === ofKind.length - 1}
                      busy={rules.reorder.isPending}
                      onMove={(by) => rules.reorder.mutate({ kind, ids: moved(ofKind.map((x) => x.id), i, by) })}
                    />
                  }
                />
              ),
            )}
            {editing === `new-${kind}` &&
              form(
                create(LibraryRuleSchema, {
                  kind,
                  enabled: true,
                  name: preset?.name ?? "",
                  languages: preset?.languages ?? [],
                  countries: preset?.countries ?? [],
                  genres: preset?.genres ?? [],
                }),
                true,
              )}
            {rules.list.isSuccess && ofKind.length === 0 && editing !== `new-${kind}` && <p className="px-4 py-3 type-callout text-text-secondary">{t("libraryrules.none")}</p>}
          </Group>
        );
      })}
      {rules.list.isError && <p className="type-callout text-danger">{errorMessage(rules.list.error)}</p>}
      {rules.reorder.isError && <p className="type-callout text-danger">{errorMessage(rules.reorder.error)}</p>}
    </Page>
  );
}

/** A rule's conditions, short. */
function conditionSummary(r: LibraryRule) {
  const years = r.yearFrom || r.yearTo ? `${r.yearFrom || "…"}–${r.yearTo || "…"}` : "";
  return [r.languages.join(","), r.countries.join(","), r.genres.join(","), years].filter(Boolean).join(" · ") || t("libraryrules.always");
}

function LibraryRuleForm({
  rule,
  libraries,
  profiles,
  busy,
  error,
  onCancel,
  onSave,
  onRemove,
}: {
  rule: LibraryRule;
  libraries: { value: string; label: string }[];
  profiles: { value: string; label: string }[];
  busy: boolean;
  error?: unknown;
  onCancel: () => void;
  onSave: (r: LibraryRule) => void;
  onRemove?: () => void;
}) {
  const [d, setD] = useState(() => ({
    name: rule.name,
    enabled: rule.enabled,
    languages: rule.languages.join(", "),
    countries: rule.countries.join(", "),
    genres: rule.genres.join(", "),
    yearFrom: rule.yearFrom,
    yearTo: rule.yearTo,
    libraryId: rule.libraryId,
    profileId: rule.qualityProfileId,
  }));
  const set = (patch: Partial<typeof d>) => setD((x) => ({ ...x, ...patch }));
  const list = (key: "languages" | "countries" | "genres", label: string, detail: string) => (
    <Row label={label} detail={detail}>
      <input className={`${input} font-mono sm:w-72`} aria-label={label} value={d[key]} onChange={(e) => set({ [key]: e.target.value })} />
    </Row>
  );
  // A choice no longer offered, such as a deleted library, stays shown until changed.
  const withCurrent = (options: { value: string; label: string }[], value: string) =>
    value !== "" && !options.some((o) => o.value === value) ? [...options, { value, label: value }] : options;
  const valid = d.name.trim() !== "" && d.libraryId !== "" && (d.yearFrom === 0 || d.yearTo === 0 || d.yearFrom <= d.yearTo);
  return (
    <div className="flex flex-col divide-y divide-border bg-background/40">
      <Row label={t("rules.name")}>
        <input className={`${input} sm:w-72`} aria-label={t("rules.name")} value={d.name} onChange={(e) => set({ name: e.target.value })} />
      </Row>
      <Row label={t("rules.enabled")}>
        <Switch on={d.enabled} label={t("rules.enabled")} onChange={(enabled) => set({ enabled })} />
      </Row>
      {list("languages", t("libraryrules.languages"), t("libraryrules.languagesDetail"))}
      {list("countries", t("libraryrules.countries"), t("libraryrules.countriesDetail"))}
      {list("genres", t("libraryrules.genres"), t("libraryrules.genresDetail"))}
      <Row label={t("libraryrules.years")} detail={t("libraryrules.yearsDetail")}>
        <span className="flex items-center gap-2">
          <NumberInput value={d.yearFrom} max={9999} label={t("libraryrules.yearFrom")} onChange={(v) => set({ yearFrom: Math.trunc(v) })} />
          –
          <NumberInput value={d.yearTo} max={9999} label={t("libraryrules.yearTo")} onChange={(v) => set({ yearTo: Math.trunc(v) })} />
        </span>
      </Row>
      <Row label={t("requestsettings.library")}>
        <Select value={d.libraryId} label={t("requestsettings.library")} className="w-60" options={[{ value: "", label: t("requestsettings.none") }, ...withCurrent(libraries, d.libraryId)]} onChange={(libraryId) => set({ libraryId })} />
      </Row>
      <Row label={t("requestsettings.profile")} detail={t("libraryrules.profileDetail")}>
        <Select value={d.profileId} label={t("requestsettings.profile")} className="w-60" options={[{ value: "", label: t("libraryrules.settingsProfile") }, ...withCurrent(profiles, d.profileId)]} onChange={(profileId) => set({ profileId })} />
      </Row>
      <FormButtons
        valid={valid}
        busy={busy}
        error={error}
        onCancel={onCancel}
        onRemove={onRemove}
        onSave={() =>
          onSave(
            create(LibraryRuleSchema, {
              id: rule.id,
              kind: rule.kind,
              name: d.name.trim(),
              enabled: d.enabled,
              languages: splitList(d.languages, /[,，\s]+/),
              countries: splitList(d.countries, /[,，\s]+/).map((c) => c.toUpperCase()),
              genres: splitList(d.genres, /[,，\s]+/),
              yearFrom: d.yearFrom,
              yearTo: d.yearTo,
              libraryId: d.libraryId,
              qualityProfileId: d.profileId || undefined,
            }),
          )
        }
      />
    </div>
  );
}

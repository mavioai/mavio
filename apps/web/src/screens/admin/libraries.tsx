// The settings' Libraries (docs/clients.md §6.3.4): the libraries of the
// server chosen, to scan, and a library's page to add, change and delete
// it: how far each library's scan has come, its name, kind and folders, chosen from the server's file system,
// with their storage classes, the language of its metadata, its providers
// in order, how often it is scanned, what scans and refreshes make, and its
// rows on Home and on its Recommended tab in order.
import { create } from "@bufbuild/protobuf";
import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import {
  type Choice,
  choicesOf,
  errorMessage,
  moved,
  orderOf,
  type ServerEntry,
  toggled,
  useDirectory,
  useJavState,
  useRemoteFolders,
  useRemotes,
  useStorageStatus,
  useLibraryActions,
  useLocalization,
  usePlugins,
  useServerLibraries,
} from "@mavio/client-ts";
import {
  HubKind,
  HubListSchema,
  type Library,
  LibraryHubsSchema,
  LibraryKind,
  LibrarySpecSchema,
  type ProviderList,
  ProviderListSchema,
  ProviderOrderSchema,
  ScanPhase,
  type ScanProgress,
  StorageClass,
  VirtualEpisodesSchema,
} from "@mavio/proto/mavio/library/v1/library_pb";
import { MediaKind } from "@mavio/proto/mavio/plugin/v1/metadata_pb";
import { Capability } from "@mavio/proto/mavio/plugin/v1/plugin_pb";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { type ReactNode, useState } from "react";

import { useServerEvents } from "../../events.tsx";

import { locale, t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { Button, Group, libraryIcon, Row } from "../../ui.tsx";
import { NumberField, Switch } from "../../controls/inputs.tsx";
import { Select } from "../../controls/select.tsx";
import type { SettingsSearch } from "../settings.tsx";
import { AddRow, BackLink, ColorTile, countryOptions, languageOptions, Page, PageLink } from "./common.tsx";
import { MetadataReviewPage } from "./review.tsx";
import { input } from "../../controls/styles.ts";
import { Confirm } from "../../controls/dialog.tsx";
import { useUnsavedGuard } from "../../controls/unsaved.tsx";

const kinds: { kind: LibraryKind; title: () => string; color: string }[] = [
  { kind: LibraryKind.MOVIES, title: () => t("libraries.kindMovies"), color: "#FF9500" },
  { kind: LibraryKind.SHOWS, title: () => t("libraries.kindShows"), color: "#007AFF" },
  { kind: LibraryKind.MUSIC, title: () => t("libraries.kindMusic"), color: "#FF2D55" },
  { kind: LibraryKind.MUSIC_VIDEOS, title: () => t("libraries.kindMusicVideos"), color: "#AF52DE" },
  { kind: LibraryKind.HOME_VIDEOS, title: () => t("libraries.kindHomeVideos"), color: "#34C759" },
  { kind: LibraryKind.BOOKS, title: () => t("libraries.kindBooks"), color: "#A2845E" },
  { kind: LibraryKind.PHOTOS, title: () => t("libraries.kindPhotos"), color: "#32ADE6" },
  { kind: LibraryKind.JAV, title: () => t("libraries.kindJav"), color: "#FF3B30" },
  { kind: LibraryKind.MIXED, title: () => t("libraries.kindMixed"), color: "#8E8E93" },
];

const kindOf = (k: LibraryKind) => kinds.find((x) => x.kind === k) ?? kinds[kinds.length - 1];

const video = new Set([LibraryKind.MOVIES, LibraryKind.SHOWS, LibraryKind.MUSIC_VIDEOS, LibraryKind.HOME_VIDEOS, LibraryKind.JAV, LibraryKind.MIXED]);
const music = new Set([LibraryKind.MUSIC, LibraryKind.MIXED]);
const movies = new Set([LibraryKind.MOVIES, LibraryKind.MIXED]);
const shows = new Set([LibraryKind.SHOWS, LibraryKind.MIXED]);

const libraryMediaKinds: Partial<Record<LibraryKind, MediaKind[]>> = {
  [LibraryKind.MOVIES]: [MediaKind.MOVIE],
  [LibraryKind.SHOWS]: [MediaKind.SERIES, MediaKind.SEASON, MediaKind.EPISODE],
  [LibraryKind.MUSIC]: [MediaKind.MUSIC_ARTIST, MediaKind.MUSIC_ALBUM, MediaKind.TRACK],
  [LibraryKind.MUSIC_VIDEOS]: [MediaKind.MUSIC_VIDEO],
  [LibraryKind.HOME_VIDEOS]: [MediaKind.VIDEO],
  [LibraryKind.BOOKS]: [MediaKind.BOOK, MediaKind.AUDIOBOOK],
  [LibraryKind.PHOTOS]: [MediaKind.PHOTO_ALBUM, MediaKind.PHOTO],
  [LibraryKind.JAV]: [MediaKind.JAV],
};

/** The libraries administrators manage: not those of collections and playlists. */
const managed = (l: Library) => l.kind !== LibraryKind.COLLECTIONS && l.kind !== LibraryKind.PLAYLISTS;

const hour = 3_600_000;
const intervals: { ms: number; title: () => string }[] = [
  { ms: 0, title: () => t("libraries.scanNever") },
  { ms: hour, title: () => t("libraries.scanHourly") },
  { ms: 6 * hour, title: () => t("libraries.scanEveryHours", { hours: 6 }) },
  { ms: 12 * hour, title: () => t("libraries.scanEveryHours", { hours: 12 }) },
  { ms: 24 * hour, title: () => t("libraries.scanDaily") },
  { ms: 7 * 24 * hour, title: () => t("libraries.scanWeekly") },
];

const storageClasses: { value: StorageClass; title: () => string }[] = [
  { value: StorageClass.LOCAL, title: () => t("libraries.storageLocal") },
  { value: StorageClass.NETWORK, title: () => t("libraries.storageNetwork") },
  { value: StorageClass.CLOUD, title: () => t("libraries.storageCloud") },
];

/** The providers of a library the page orders, by the capability of their plugins and the kinds of library using them. */
const providerKinds: { key: ProviderKey; capability: Capability; title: () => string; kinds?: Set<LibraryKind> }[] = [
  { key: "metadata", capability: Capability.METADATA_PROVIDER, title: () => t("libraries.providersMetadata") },
  { key: "images", capability: Capability.IMAGE_PROVIDER, title: () => t("libraries.providersImages") },
  { key: "episodes", capability: Capability.EPISODE_LIST_PROVIDER, title: () => t("libraries.providersEpisodes"), kinds: shows },
  { key: "lyrics", capability: Capability.LYRICS_PROVIDER, title: () => t("libraries.providersLyrics"), kinds: music },
  { key: "segments", capability: Capability.SEGMENT_PROVIDER, title: () => t("libraries.providersSegments"), kinds: video },
];

/** The lists of ProviderOrder the page shows; the subtitles' follow the subtitle profiles. */
type ProviderKey = "metadata" | "images" | "episodes" | "lyrics" | "segments";

/** The names of the hubs a library offers. */
const hubTitles: Partial<Record<HubKind, () => string>> = {
  [HubKind.CONTINUE_WATCHING]: () => t("libraries.hubContinueWatching"),
  [HubKind.RECENTLY_ADDED]: () => t("libraries.hubRecentlyAdded"),
  [HubKind.RECENTLY_RELEASED]: () => t("libraries.hubRecentlyReleased"),
  [HubKind.RECENTLY_AIRED]: () => t("libraries.hubRecentlyAired"),
  [HubKind.TOP_RATED]: () => t("libraries.hubTopRated"),
  [HubKind.TOP_UNPLAYED]: () => t("libraries.hubTopUnplayed"),
  [HubKind.START_WATCHING]: () => t("libraries.hubStartWatching"),
  [HubKind.REDISCOVER]: () => t("libraries.hubRediscover"),
  [HubKind.BECAUSE_YOU_WATCHED]: () => t("libraries.hubBecauseYouWatched"),
  [HubKind.BECAUSE_YOU_LIKE]: () => t("libraries.hubBecauseYouLike"),
  [HubKind.MORE_IN_GENRE]: () => t("libraries.hubMoreInGenre"),
  [HubKind.STARRING]: () => t("libraries.hubStarring"),
  [HubKind.DIRECTED_BY]: () => t("libraries.hubDirectedBy"),
};

const hubTitle = (k: HubKind) => hubTitles[k]?.() ?? HubKind[k];

/** The section of the server chosen in the settings. */
export function LibrariesSection({ server }: { server: ServerEntry }) {
  const search = useSearch({ strict: false }) as SettingsSearch;
  if (search.library === "review") return <MetadataReviewPage server={server} />;
  if (search.library) return <LibraryPage key={search.library} server={server} id={search.library} />;
  return <LibraryList server={server} />;
}

/** How far a library's scan has come, or that it finished since the page opened. */
type Scan = ScanProgress | "done";

function LibraryList({ server }: { server: ServerEntry }) {
  const libraries = useServerLibraries(server);
  // The server's events carry on the progress the listing starts from.
  const [scans, setScans] = useState<Record<string, Scan | undefined>>({});
  useServerEvents((s, e) => {
    if (s.id !== server.id || e.kind.case !== "scanProgressChanged") return;
    const { libraryId, progress } = e.kind.value;
    setScans((m) => ({ ...m, [libraryId]: progress ?? "done" }));
  });
  const list = (libraries.data ?? []).filter(managed).sort((a, b) => a.name.localeCompare(b.name, locale));
  return (
    <Page
      title={t("settings.libraries")}
      message={t("libraries.message")}
    >
      {libraries.isError && <p className="type-callout text-danger">{errorMessage(libraries.error)}</p>}
      {libraries.isSuccess && (
        <Group>
          {list.map((l) => (
            <LibraryRow
              key={l.id}
              server={server}
              library={l}
              scan={l.id in scans ? scans[l.id] : l.scanProgress}
              onScan={() => setScans((m) => ({ ...m, [l.id]: undefined }))}
            />
          ))}
          {list.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("libraries.none")}</p>}
          <AddRow label={t("libraries.add")} search={{ library: "new" }} />
        </Group>
      )}
      <Group>
        <PageLink search={{ library: "review" }} icon="check" color="#FF9500" label={t("review.title")} detail={t("review.detail")} />
      </Group>
    </Page>
  );
}

/**
 * A library's row: its kind and folders, or while it is scanned what the
 * scan does and a bar of how far it has come, then Scan finished.
 */
function LibraryRow({ server, library: l, scan, onScan }: { server: ServerEntry; library: Library; scan?: Scan; onScan: () => void }) {
  const cur = useSearch({ strict: false }) as SettingsSearch;
  const actions = useLibraryActions(server);
  const [scanned, setScanned] = useState<string>();
  const k = kindOf(l.kind);
  const scanning = actions.scan.isPending && actions.scan.variables === l.id;
  return (
    <div className="flex min-h-13 items-center gap-3 px-4 py-2.5">
      <Link
        to="/settings/$section"
        params={{ section: "libraries" }}
        search={{ server: cur.server, library: l.id }}
        className="flex min-w-0 flex-1 items-center gap-3"
      >
        <ColorTile icon={libraryIcon(l.kind)} color={k.color} />
        <div className="min-w-0 flex-1">
          <div className="truncate type-body">{l.name}</div>
          <div className="truncate type-footnote text-text-secondary">
            {scan === "done"
              ? t("libraries.scanDone")
              : scan
                ? scan.phase === ScanPhase.ITEMS
                  ? t("libraries.scanItems", { done: scan.itemsDone, total: scan.itemsTotal })
                  : t("libraries.scanFolders", { done: scan.foldersDone, total: scan.foldersTotal })
                : (scanned ?? [k.title(), t("libraries.folderCount", { count: l.paths.length })].join(" · "))}
          </div>
          {scan && scan !== "done" && (
            <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-fill">
              <div className="h-full rounded-full bg-accent transition-[width]" style={{ width: `${Math.min(1, Math.max(0, scan.fraction)) * 100}%` }} />
            </div>
          )}
        </div>
      </Link>
      <Button
        variant="secondary"
        disabled={scanning}
        onClick={() => {
          onScan();
          actions.scan.mutate(l.id, {
            onSuccess: (r) => setScanned(r.enqueued ? t("libraries.scanQueued") : t("libraries.scanPending")),
            onError: (e) => setScanned(errorMessage(e)),
          });
        }}
      >
        {scanning ? "…" : t("libraries.scan")}
      </Button>
    </div>
  );
}

/** A library as edited: the fields of LibrarySpec the page shows. */
interface Draft {
  name: string;
  kind: LibraryKind;
  paths: string[];
  storageClasses: Record<string, StorageClass>;
  scanMs: number;
  language: string;
  country: string;
  saveLocalMetadata: boolean;
  autoCollections: boolean;
  extractTrickplay: boolean;
  extractChapterImages: boolean;
  analyzeLoudness: boolean;
  downloadLyrics: boolean;
  managedUpload: boolean;
  storageTemplate: string;
  missing: boolean;
  unaired: boolean;
  specials: boolean;
  graceDays: number;
  /** The providers of each list in order; null while the library uses every provider. */
  providers: Record<ProviderKey, string[] | null>;
  /** The hubs on Home and on the Recommended tab in order; null while they are the kind's defaults. */
  homeHubs: HubKind[] | null;
  recommendedHubs: HubKind[] | null;
}

const idsOf = (l?: ProviderList) => (l ? [...l.pluginIds] : null);

function draftOf(l?: Library): Draft {
  return {
    name: l?.name ?? "",
    kind: l?.kind ?? LibraryKind.MOVIES,
    paths: l?.paths ?? [],
    storageClasses: { ...l?.storageClasses },
    scanMs: l ? (l.scanInterval ? durationMs(l.scanInterval) : 0) : 12 * hour,
    language: l?.preferredLanguage ?? "",
    country: l?.metadataCountry ?? "",
    saveLocalMetadata: l?.saveLocalMetadata ?? false,
    autoCollections: l?.autoCollections ?? false,
    extractTrickplay: l?.extractTrickplay ?? false,
    extractChapterImages: l?.extractChapterImages ?? false,
    analyzeLoudness: l?.analyzeLoudness ?? false,
    downloadLyrics: l?.downloadLyrics ?? false,
    managedUpload: l?.managedUpload ?? false,
    storageTemplate: l?.storageTemplate ?? "",
    missing: l?.virtualEpisodes?.missing ?? false,
    unaired: l?.virtualEpisodes?.unaired ?? false,
    specials: l?.virtualEpisodes?.specials ?? false,
    graceDays: l?.virtualEpisodes?.graceDays ?? 0,
    providers: {
      metadata: idsOf(l?.providerOrder?.metadata),
      images: idsOf(l?.providerOrder?.images),
      episodes: idsOf(l?.providerOrder?.episodes),
      lyrics: idsOf(l?.providerOrder?.lyrics),
      segments: idsOf(l?.providerOrder?.segments),
    },
    homeHubs: l?.hubs?.home ? [...l.hubs.home.kinds] : null,
    recommendedHubs: l?.hubs?.recommended ? [...l.hubs.recommended.kinds] : null,
  };
}

/**
 * The spec of a draft, keeping what the page does not show of the library;
 * a library whose kind changes takes the hubs of its new kind.
 */
function specOf(d: Draft, l?: Library) {
  const list = (ids: string[] | null) => (ids ? create(ProviderListSchema, { pluginIds: ids }) : undefined);
  const hubs = (kinds: HubKind[] | null) => (kinds ? create(HubListSchema, { kinds }) : undefined);
  const classes = Object.fromEntries(Object.entries(d.storageClasses).filter(([p, c]) => d.paths.includes(p) && c !== StorageClass.UNSPECIFIED));
  return create(LibrarySpecSchema, {
    name: d.name.trim(),
    kind: d.kind,
    paths: d.paths,
    scanInterval: d.scanMs > 0 ? durationFromMs(d.scanMs) : undefined,
    preferredLanguage: d.language,
    metadataCountry: d.country,
    saveLocalMetadata: d.saveLocalMetadata,
    autoCollections: d.autoCollections,
    extractTrickplay: d.extractTrickplay,
    extractChapterImages: d.extractChapterImages,
    analyzeLoudness: d.analyzeLoudness,
    downloadLyrics: d.downloadLyrics,
    managedUpload: d.managedUpload,
    storageTemplate: d.storageTemplate.trim(),
    providerOrder: create(ProviderOrderSchema, {
      metadata: list(d.providers.metadata),
      images: list(d.providers.images),
      subtitles: l?.providerOrder?.subtitles,
      lyrics: list(d.providers.lyrics),
      segments: list(d.providers.segments),
      episodes: list(d.providers.episodes),
    }),
    virtualEpisodes: create(VirtualEpisodesSchema, { missing: d.missing, unaired: d.unaired, specials: d.specials, graceDays: d.graceDays }),
    hubs: l && l.kind !== d.kind ? undefined : create(LibraryHubsSchema, { home: hubs(d.homeHubs), recommended: hubs(d.recommendedHubs) }),
    storageClasses: classes,
  });
}

/** A library's page, or that of a new one when id is "new". */
function LibraryPage({ server, id }: { server: ServerEntry; id: string }) {
  const libraries = useServerLibraries(server);
  const library = libraries.data?.find((l) => l.id === id);
  if (id !== "new" && !library) {
    return (
      <div className="flex flex-col gap-7">
        <BackLink section="libraries" label={t("settings.libraries")} />
        {libraries.isSuccess && <p className="type-body text-text-secondary">{t("libraries.notFound")}</p>}
        {libraries.isError && <p className="type-callout text-danger">{errorMessage(libraries.error)}</p>}
      </div>
    );
  }
  return <LibraryForm server={server} library={library} />;
}

function LibraryForm({ server, library }: { server: ServerEntry; library?: Library }) {
  const jav = useJavState(server).data?.available ?? false;
  const cur = useSearch({ strict: false }) as SettingsSearch;
  const navigate = useNavigate();
  const actions = useLibraryActions(server);
  const plugins = usePlugins(server);
  const { languages, countries } = useLocalization(server);
  const [draft, setDraft] = useState(() => draftOf(library));
  const [picking, setPicking] = useState(library === undefined);
  const [typed, setTyped] = useState("");
  const [confirming, setConfirming] = useState(false);
  const [notice, setNotice] = useState<string>();
  const set = (patch: Partial<Draft>) => (setDraft((d) => ({ ...d, ...patch })), setNotice(undefined));
  const changed = JSON.stringify(draft) !== JSON.stringify(draftOf(library));
  const guard = useUnsavedGuard(changed);
  const valid = draft.name.trim() !== "" && draft.paths.length > 0;
  const saving = actions.create.isPending || actions.update.isPending;
  const failure = [actions.create, actions.update, actions.remove, actions.scan].find((x) => x.isError)?.error;
  const addPath = (p: string) => {
    const path = p.trim().replace(/(.)\/+$/, "$1");
    if (path && !draft.paths.includes(path)) set({ paths: [...draft.paths, path] });
  };
  const save = () => {
    if (!library) {
      actions.create.mutate(specOf(draft), {
        onSuccess: (l) =>
          l && (guard.leave(), void navigate({ replace: true, to: "/settings/$section", params: { section: "libraries" }, search: { server: cur.server, library: l.id } })),
      });
      return;
    }
    actions.update.mutate({ id: library.id, spec: specOf(draft, library) }, { onSuccess: () => setNotice(t("libraries.saved")) });
  };
  const toggle = (key: keyof Draft, label: string, detail?: string) => (
    <Row key={key} label={label} detail={detail}>
      <Switch on={draft[key] as boolean} label={label} onChange={(on) => set({ [key]: on })} />
    </Row>
  );
  const k = kindOf(draft.kind);
  // Metadata and image providers serve the kinds their manifest lists, or
  // with none every kind but JAV, as the server asks them.
  const targetKinds = libraryMediaKinds[draft.kind];
  const javLibrary = draft.kind === LibraryKind.JAV;
  const servesKind = (kinds: MediaKind[]) => {
    if (javLibrary) return kinds.includes(MediaKind.JAV);
    if (kinds.length === 0) return true;
    if (targetKinds) return kinds.some((mk) => targetKinds.includes(mk));
    return kinds.some((mk) => mk !== MediaKind.JAV);
  };
  const providersOf = (c: Capability) =>
    (plugins.data ?? [])
      .filter(
        (p) =>
          p.manifest?.capabilities.includes(c) &&
          ((c !== Capability.METADATA_PROVIDER && c !== Capability.IMAGE_PROVIDER) || servesKind(p.manifest.metadataKinds)),
      )
      .map((p) => ({ id: p.manifest?.id ?? "", name: p.manifest?.name || p.manifest?.id || "" }))
      .sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
  const offered = library?.offeredHubs?.kinds ?? [];
  const hubsShown = library !== undefined && library.kind === draft.kind && library.offeredHubs !== undefined;
  return (
    <Page
      back={<BackLink section="libraries" label={t("settings.libraries")} />}
      title={
        <span className="flex items-center gap-3">
      {guard.dialog}
          <ColorTile icon={libraryIcon(draft.kind)} color={k.color} size={40} />
          {library ? library.name : t("libraries.add")}
        </span>
      }
    >
      {confirming && library && (
        <Confirm
          title={t("libraries.deleteTitle", { name: library.name })}
          message={t("libraries.deleteMessage")}
          action={t("action.delete")}
          busy={actions.remove.isPending}
          onCancel={() => setConfirming(false)}
          onConfirm={() =>
            actions.remove.mutate(library.id, {
              onSuccess: () => (guard.leave(), void navigate({ replace: true, to: "/settings/$section", params: { section: "libraries" }, search: { server: cur.server } })),
              onSettled: () => setConfirming(false),
            })
          }
        />
      )}
      <Group>
        <Row label={t("libraries.name")}>
          <input
            className={`${input} sm:w-72`}
            aria-label={t("libraries.name")}
            value={draft.name}
            onChange={(e) => set({ name: e.target.value })}
          />
        </Row>
        <Row label={t("libraries.kind")}>
          <Select
            value={String(draft.kind)}
            label={t("libraries.kind")}
            // The JAV kind is offered while a plugin provides JAV metadata, or to the library having it (docs/jav.md §5).
            options={kinds
              .filter((x) => x.kind !== LibraryKind.JAV || jav || library?.kind === LibraryKind.JAV)
              .map((x) => ({ value: String(x.kind), label: x.title() }))}
            onChange={(v) => set({ kind: Number(v) as LibraryKind })}
          />
        </Row>
      </Group>
      <Group title={t("libraries.folders")} footer={t("libraries.foldersFooter")}>
        {draft.paths.map((p) => {
          const effective = library?.effectiveStorageClasses[p];
          const auto = storageClasses.find((c) => c.value === effective);
          return (
            <Row key={p} label={<span className="break-all">{p}</span>}>
              <Select
                value={String(draft.storageClasses[p] ?? StorageClass.UNSPECIFIED)}
                label={t("libraries.storageClass")}
                options={[
                  {
                    value: String(StorageClass.UNSPECIFIED),
                    label: auto ? t("libraries.storageAutoIs", { storage: auto.title() }) : t("libraries.storageAuto"),
                  },
                  ...storageClasses.map((c) => ({ value: String(c.value), label: c.title() })),
                ]}
                onChange={(v) => set({ storageClasses: { ...draft.storageClasses, [p]: Number(v) as StorageClass } })}
              />
              <button
                type="button"
                aria-label={t("libraries.removeFolder")}
                title={t("libraries.removeFolder")}
                onClick={() => set({ paths: draft.paths.filter((o) => o !== p) })}
                className="flex size-8 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-danger"
              >
                <Icon name="close" size={16} />
              </button>
            </Row>
          );
        })}
        <form
          className="flex min-h-13 flex-wrap items-center gap-3 px-4 py-2.5"
          onSubmit={(e) => (e.preventDefault(), addPath(typed), setTyped(""))}
        >
          <input
            className={`${input} flex-1 basis-56`}
            aria-label={t("libraries.folderPath")}
            placeholder={t("libraries.folderPath")}
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
          />
          <Button type="submit" variant="secondary" disabled={!typed.trim()}>
            {t("libraries.addFolder")}
          </Button>
          <Button variant="plain" aria-pressed={picking} className={picking ? "bg-fill-selected" : undefined} onClick={() => setPicking(!picking)}>
            <Icon name="folder" size={18} />
            {t("libraries.browse")}
          </Button>
        </form>
        {picking && <FolderPicker server={server} chosen={draft.paths} onChoose={(p) => addPath(p)} />}
      </Group>
      <Group title={t("libraries.metadata")}>
        <Row label={t("libraries.language")}>
          <Select
            value={draft.language}
            label={t("libraries.language")}
            className="w-48"
            options={[{ value: "", label: t("libraries.serverDefault") }, ...languageOptions(languages)]}
            onChange={(language) => set({ language })}
          />
        </Row>
        <Row label={t("libraries.country")}>
          <Select
            value={draft.country}
            label={t("libraries.country")}
            className="w-48"
            options={[{ value: "", label: t("libraries.serverDefault") }, ...countryOptions(countries)]}
            onChange={(country) => set({ country })}
          />
        </Row>
        {toggle("saveLocalMetadata", t("libraries.saveLocalMetadata"), t("libraries.saveLocalMetadataDetail"))}
        {movies.has(draft.kind) && toggle("autoCollections", t("libraries.autoCollections"), t("libraries.autoCollectionsDetail"))}
        {music.has(draft.kind) && toggle("downloadLyrics", t("libraries.downloadLyrics"))}
      </Group>
      {plugins.isSuccess &&
        providerKinds
          .filter((p) => !p.kinds || p.kinds.has(draft.kind))
          .map((p, i) => {
            const available = providersOf(p.capability);
            const names = new Map(available.map((a) => [a.id, a.name]));
            const order = draft.providers[p.key];
            return (
              <Group key={p.key} title={p.title()} footer={i === 0 ? t("libraries.providersFooter") : undefined}>
                {available.length === 0 && !order?.length ? (
                  <p className="px-4 py-3 type-callout text-text-secondary">{t("libraries.noProviders")}</p>
                ) : (
                  <OrderedChoices
                    choices={choicesOf(
                      available.map((a) => a.id),
                      order ?? undefined,
                    )}
                    label={(id) => names.get(id) ?? id}
                    detail={(id) => (names.has(id) ? undefined : t("libraries.providerMissing"))}
                    onChange={(choices) => set({ providers: { ...draft.providers, [p.key]: orderOf(choices) } })}
                  />
                )}
              </Group>
            );
          })}
      {plugins.isError && <p className="type-callout text-danger">{errorMessage(plugins.error)}</p>}
      <Group title={t("libraries.scanning")}>
        <Row label={t("libraries.scanInterval")}>
          <Select
            value={String(draft.scanMs)}
            label={t("libraries.scanInterval")}
            options={[
              ...intervals.map((i) => ({ value: String(i.ms), label: i.title() })),
              ...(intervals.some((i) => i.ms === draft.scanMs) ? [] : [{ value: String(draft.scanMs), label: t("libraries.scanEveryHours", { hours: draft.scanMs / hour }) }]),
            ]}
            onChange={(v) => set({ scanMs: Number(v) })}
          />
        </Row>
        {video.has(draft.kind) && toggle("extractTrickplay", t("libraries.trickplay"), t("libraries.trickplayDetail"))}
        {video.has(draft.kind) && toggle("extractChapterImages", t("libraries.chapterImages"))}
        {music.has(draft.kind) && toggle("analyzeLoudness", t("libraries.loudness"), t("libraries.loudnessDetail"))}
        {(draft.kind === LibraryKind.PHOTOS || draft.kind === LibraryKind.HOME_VIDEOS) &&
          toggle("managedUpload", "Managed Upload & Mobile Auto-Backup", "Allow web & mobile clients to upload photos/home videos into this library.")}
        {(draft.kind === LibraryKind.PHOTOS || draft.kind === LibraryKind.HOME_VIDEOS) && draft.managedUpload && (
          <Row label="Storage Template" detail="Human-readable folder structure, e.g. {{y}}/{{y}}-{{MM}}/{{filename}}">
            <input
              className={`${input} w-64`}
              value={draft.storageTemplate}
              placeholder="{{y}}/{{y}}-{{MM}}/{{filename}}"
              onChange={(e) => set({ storageTemplate: e.target.value })}
            />
          </Row>
        )}
      </Group>
      {shows.has(draft.kind) && (
        <Group title={t("libraries.missingEpisodes")} footer={t("libraries.missingEpisodesFooter")}>
          {toggle("missing", t("libraries.missingAired"))}
          {toggle("unaired", t("libraries.missingUnaired"))}
          {toggle("specials", t("libraries.missingSpecials"))}
          {!draft.missing && (
            <Row label={t("libraries.graceDays")} detail={t("libraries.graceDaysDetail")}>
              <NumberField
                min={0}
                max={3650}
                className="w-32"
                label={t("libraries.graceDays")}
                value={draft.graceDays}
                onChange={(v) => set({ graceDays: v ?? 0 })}
              />
            </Row>
          )}
        </Group>
      )}
      {hubsShown && (
        <>
          <Group title={t("libraries.homeHubs")} footer={t("libraries.homeHubsFooter")}>
            <OrderedChoices
              choices={choicesOf(
                offered.filter((h) => h !== HubKind.CONTINUE_WATCHING),
                draft.homeHubs ?? library.effectiveHubs?.home?.kinds,
              )}
              label={hubTitle}
              onChange={(choices) => set({ homeHubs: orderOf(choices) })}
            />
          </Group>
          <Group title={t("libraries.recommendedHubs")} footer={t("libraries.recommendedHubsFooter")}>
            <OrderedChoices
              choices={choicesOf(offered, draft.recommendedHubs ?? library.effectiveHubs?.recommended?.kinds)}
              label={hubTitle}
              onChange={(choices) => set({ recommendedHubs: orderOf(choices) })}
            />
          </Group>
        </>
      )}
      {library && library.kind !== draft.kind && (
        <Group title={t("libraries.homeHubs")}>
          <p className="px-4 py-3 type-callout text-text-secondary">{t("libraries.hubsAfterKind")}</p>
        </Group>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Button disabled={!changed || !valid || saving} onClick={save}>
          {saving ? "…" : library ? t("action.save") : t("libraries.create")}
        </Button>
        {library && (
          <Button
            variant="secondary"
            disabled={actions.scan.isPending}
            onClick={() => actions.scan.mutate(library.id, { onSuccess: (r) => setNotice(r.enqueued ? t("libraries.scanQueued") : t("libraries.scanPending")) })}
          >
            {t("libraries.scan")}
          </Button>
        )}
        {notice && !changed && <span className="type-callout text-text-secondary">{notice}</span>}
        {failure && <span className="type-callout text-danger">{errorMessage(failure)}</span>}
      </div>
      {library && (
        <div>
          <Button variant="secondary" className="text-danger" onClick={() => setConfirming(true)}>
            {t("action.delete")}
          </Button>
        </div>
      )}
    </Page>
  );
}

/** A list of choices, each turned on or off with a switch and moved up or down. */
function OrderedChoices<T extends string | number>({
  choices,
  label,
  detail,
  onChange,
}: {
  choices: Choice<T>[];
  label: (value: T) => string;
  detail?: (value: T) => string | undefined;
  onChange: (choices: Choice<T>[]) => void;
}) {
  return choices.map((c, i) => (
    <div key={c.value} className="flex min-h-11 items-center gap-3 px-4 py-1.5">
      <Switch on={c.on} label={label(c.value)} onChange={() => onChange(toggled(choices, i))} />
      <div className="min-w-0 flex-1">
        <div className={`truncate type-body ${c.on ? "" : "text-text-secondary"}`}>{label(c.value)}</div>
        {detail?.(c.value) && <div className="truncate type-footnote text-text-secondary">{detail(c.value)}</div>}
      </div>
      <button
        type="button"
        aria-label={t("acquisition.moveUp")}
        title={t("acquisition.moveUp")}
        disabled={i === 0}
        onClick={() => onChange(moved(choices, i, -1))}
        className="rounded-md p-1.5 text-text-secondary hover:bg-fill disabled:opacity-30"
      >
        <Icon name="back" size={16} className="rotate-90" />
      </button>
      <button
        type="button"
        aria-label={t("acquisition.moveDown")}
        title={t("acquisition.moveDown")}
        disabled={i === choices.length - 1}
        onClick={() => onChange(moved(choices, i, 1))}
        className="rounded-md p-1.5 text-text-secondary hover:bg-fill disabled:opacity-30"
      >
        <Icon name="back" size={16} className="-rotate-90" />
      </button>
    </div>
  ));
}

/** The folders of the server's file system and of its rclone remotes, to walk and choose from. */
export function FolderPicker({
  server,
  chosen,
  onChoose,
  label = t("libraries.chooseFolder"),
}: {
  server: ServerEntry;
  chosen: string[];
  onChoose: (path: string) => void;
  /** The button choosing the folder shown. */
  label?: string;
}) {
  const [path, setPath] = useState("");
  const remote = path.startsWith("remote:");
  const dir = useDirectory(server, path, !remote);
  const storage = useStorageStatus(server);
  const remotes = useRemotes(server, path === "" && (storage.data?.available ?? false));
  const remoteFolders = useRemoteFolders(server, path, remote);
  const listing = remote ? remoteFolders : dir;
  const folders = remote
    ? (remoteFolders.data ?? []).map((f) => ({ path: f, name: f.slice(f.lastIndexOf(f.includes("/") ? "/" : ":") + 1) }))
    : [
        ...(dir.data?.entries ?? []).filter((e) => e.isDir),
        ...(path === "" ? (remotes.data ?? []).map((r) => ({ path: `remote:${r.name}:`, name: `remote:${r.name}:` })) : []),
      ];
  const here = remote ? path : (dir.data?.path ?? path);
  const parent = remote ? (/^remote:[^:]*:$/.test(path) ? "" : path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : path.slice(0, path.indexOf(":", 7) + 1)) : (dir.data?.parent ?? "");
  const row = (key: string, label: ReactNode, onClick: () => void, icon: "back" | "folder") => (
    <button key={key} type="button" onClick={onClick} className="flex min-h-11 w-full items-center gap-3 px-4 text-left hover:tint">
      <Icon name={icon} size={18} className="shrink-0 text-text-secondary" />
      <span className="min-w-0 flex-1 truncate type-body">{label}</span>
    </button>
  );
  return (
    <div className="flex flex-col bg-background/40">
      <div className="flex min-h-13 flex-wrap items-center gap-3 px-4 py-2.5">
        <span className="min-w-0 flex-1 break-all type-callout text-text-secondary">{here || t("libraries.roots")}</span>
        <Button variant="secondary" disabled={!here || chosen.includes(here)} onClick={() => onChoose(here)}>
          {label}
        </Button>
      </div>
      <div className="max-h-80 divide-y divide-border overflow-y-auto border-t border-border">
        {here && row("..", t("libraries.parentFolder"), () => setPath(parent), "back")}
        {folders.map((f) => row(f.path, f.name, () => setPath(f.path), "folder"))}
        {listing.isSuccess && folders.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("libraries.noFolders")}</p>}
        {listing.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(listing.error)}</p>}
      </div>
    </div>
  );
}

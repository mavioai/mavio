// Unified Music Settings (docs/clients.md §6.3.37):
// Overview with quick switches (Default Library View, Loudness Normalization,
// Smart Crossfade, Autoplay Song Radio) and layered sub-pages (?music=...)
// for External Accounts, Audio Quality & Equalizer, Lyrics & Display,
// Discovery & Taste, Listening History & Import, and Admin Server Management
// (Music Plugins & Containers, Library Management & Tag Writing).
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  errorMessage,
  type ServerEntry,
  useContainers,
  useLibraries,
  useLinkedAccounts,
  useMusicLibraryActions,
  useMusicPreferences,
  useMusicStatsActions,
  useMyMusicLibrary,
  usePlugins,
  useServersStore,
  useTasteProfile,
  useUpdateMusicPreferences,
} from "@mavio/client-ts";
import { ItemKind, ItemService, SortField } from "@mavio/proto/mavio/library/v1/item_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { MusicLibraryScope } from "@mavio/proto/mavio/music/v1/music_pb";
import { AccountStatus } from "@mavio/proto/mavio/plugin/v1/account_link_pb";
import { ContainerState } from "@mavio/proto/mavio/plugin/v1/container_pb";
import { MediaKind } from "@mavio/proto/mavio/plugin/v1/metadata_pb";
import { Category } from "@mavio/proto/mavio/plugin/v1/plugin_pb";
import { PluginState } from "@mavio/proto/mavio/system/v1/plugin_pb";
import { useQuery } from "@tanstack/react-query";
import { Navigate, useSearch } from "@tanstack/react-router";
import { useMemo, useRef, useState } from "react";

import { Switch } from "../controls/inputs.tsx";
import { Select } from "../controls/select.tsx";
import { input } from "../controls/styles.ts";
import { t } from "../i18n.ts";
import { EQ_BANDS, EQ_PRESETS } from "../music/audio-engine.ts";
import { type AudioQuality, type LyricsSize, type MusicSourcePriority, setMusicPrefs, usePrefs } from "../prefs.ts";
import type { SettingsSearch } from "../search-params.ts";
import { Button, Group, Row } from "../ui.tsx";
import { BackLink, Page, PageLink } from "./admin/common.tsx";
import { ArchiveQueuePanel } from "./music/archive-queue.tsx";
import { MusicAccountsSection } from "./music-accounts.tsx";

/** Music settings section (/settings/music) with layered sub-pages (?music=...). */
export function MusicSettingsSection({ server, admin }: { server: ServerEntry; admin: boolean }) {
  const { music: page, server: chosen } = useSearch({ strict: false }) as SettingsSearch;
  const back = <BackLink section="music" label={t("settings.music")} />;

  switch (page) {
    case undefined:
      return <MusicOverview server={server} admin={admin} />;
    case "accounts":
      return <MusicAccountsSection server={server} admin={admin} back={back} />;
    case "audio":
      return <AudioEqualizerPage back={back} />;
    case "lyrics":
      return <LyricsDisplayPage back={back} />;
    case "taste":
      return <TastePage server={server} back={back} />;
    case "history":
      return <HistoryImportPage server={server} back={back} />;
    case "plugins":
      return admin ? (
        <MusicPluginsPage server={server} back={back} />
      ) : (
        <Navigate to="/settings/$section" params={{ section: "music" }} search={{ server: chosen }} replace />
      );
    case "manage":
      return admin ? (
        <LibraryManagePage server={server} back={back} />
      ) : (
        <Navigate to="/settings/$section" params={{ section: "music" }} search={{ server: chosen }} replace />
      );
    default:
      return <Navigate to="/settings/$section" params={{ section: "music" }} search={{ server: chosen }} replace />;
  }
}

function qualityLabel(q: AudioQuality): string {
  switch (q) {
    case "high":
      return t("musicSettings.qualityHigh");
    case "medium":
      return t("musicSettings.qualityMedium");
    case "low":
      return t("musicSettings.qualityLow");
    default:
      return t("musicSettings.qualityOriginal");
  }
}

function lyricsSizeLabel(s: LyricsSize): string {
  switch (s) {
    case "small":
      return t("musicSettings.sizeSmall");
    case "large":
      return t("musicSettings.sizeLarge");
    default:
      return t("musicSettings.sizeMedium");
  }
}

function MusicOverview({ server, admin }: { server: ServerEntry; admin: boolean }) {
  const mp = usePrefs().music;
  const myLib = useMyMusicLibrary(server);
  const libActions = useMusicLibraryActions(server);
  const accounts = useLinkedAccounts(server, "music");
  const taste = useTasteProfile(server);
  const serverPrefs = useMusicPreferences(server);
  const updateServerPrefs = useUpdateMusicPreferences(server);
  const allLibs = useLibraries();
  const musicLibs = useMemo(
    () => (allLibs.find((s) => s.server.id === server.id)?.libraries ?? []).filter((l) => l.kind === LibraryKind.MUSIC),
    [allLibs, server.id],
  );
  const archiveLibId = serverPrefs.data?.archiveLibraryId ?? "";
  const syncMusicPrefs = (patch: {
    sourcePriority?: MusicSourcePriority;
    crossPlatformRescue?: boolean;
    autoArchiveLiked?: boolean;
    archiveLibraryId?: string;
  }) => {
    if (patch.sourcePriority !== undefined || patch.crossPlatformRescue !== undefined || patch.autoArchiveLiked !== undefined) {
      setMusicPrefs({
        ...(patch.sourcePriority !== undefined ? { sourcePriority: patch.sourcePriority } : {}),
        ...(patch.crossPlatformRescue !== undefined ? { crossPlatformRescue: patch.crossPlatformRescue } : {}),
        ...(patch.autoArchiveLiked !== undefined ? { autoArchiveLiked: patch.autoArchiveLiked } : {}),
      });
    }
    updateServerPrefs.mutate({
      sourcePriority: patch.sourcePriority ?? mp.sourcePriority,
      crossPlatformRescue: patch.crossPlatformRescue ?? mp.crossPlatformRescue,
      autoArchiveLiked: patch.autoArchiveLiked ?? mp.autoArchiveLiked,
      archiveLibraryId: patch.archiveLibraryId ?? archiveLibId,
    });
  };
  const plugins = usePlugins(admin ? server : undefined);

  const scope = myLib.data?.scope ?? MusicLibraryScope.SERVER;
  const acctList = accounts.data ?? [];
  const connectedNames = acctList
    .filter((a) => a.status === AccountStatus.CONNECTED || a.status === AccountStatus.EXPIRING || a.usingSharedFallback)
    .map((a) => a.provider?.name)
    .filter(Boolean);
  const expiredCount = acctList.filter((a) => a.status === AccountStatus.EXPIRED || a.status === AccountStatus.ERROR).length;

  const accountsDetail =
    acctList.length === 0
      ? t("musicAccounts.empty")
      : expiredCount > 0
        ? `${connectedNames.length}/${acctList.length} · ${t("musicAccounts.expired")}`
        : connectedNames.length > 0
          ? `${connectedNames.length}/${acctList.length} · ${connectedNames.join("、")}`
          : `${0}/${acctList.length} · ${t("musicAccounts.anonymous")}`;

  const eqLabel = EQ_PRESETS[mp.eqPreset]?.label ?? "Custom";
  const audioDetail = [
    qualityLabel(mp.audioQuality),
    `EQ: ${eqLabel}`,
    mp.crossfadeSec > 0 ? `${mp.crossfadeSec}s` : t("musicSettings.crossfadeOff"),
  ].join(" · ");

  const lyricsDetail = [
    mp.karaokeHighlight ? t("musicSettings.karaoke") : undefined,
    mp.showTranslation ? t("musicSettings.showTranslation") : undefined,
    lyricsSizeLabel(mp.lyricsSize),
  ]
    .filter(Boolean)
    .join(" · ");

  const tasteDetail = [
    scope === MusicLibraryScope.PERSONAL ? t("musicSettings.scopePersonal") : t("musicSettings.scopeServer"),
    taste.data ? `${taste.data.groups.length} ${t("musicSettings.soundGroups")}` : undefined,
  ]
    .filter(Boolean)
    .join(" · ");

  const musicPlugins = useMemo(
    () =>
      (plugins.data ?? []).filter(
        (p) =>
          p.manifest?.category === Category.MUSIC ||
          p.manifest?.metadataKinds.some(
            (k) => k === MediaKind.MUSIC_ARTIST || k === MediaKind.MUSIC_ALBUM || k === MediaKind.TRACK,
          ),
      ),
    [plugins.data],
  );
  const readyPlugins = musicPlugins.filter((p) => p.state === PluginState.READY).length;

  return (
    <Page title={t("settings.music")} message={t("settings.musicMessage")}>
      <Group title={t("musicSettings.quickGroup")}>
        <Row label={t("musicSettings.libraryScope")} detail={t("musicSettings.libraryScopeDetail")}>
          <Select
            label={t("musicSettings.libraryScope")}
            value={String(scope)}
            options={[
              { value: String(MusicLibraryScope.SERVER), label: t("musicSettings.scopeServer") },
              { value: String(MusicLibraryScope.PERSONAL), label: t("musicSettings.scopePersonal") },
            ]}
            onChange={(v) => libActions.setScope.mutate(Number(v) as MusicLibraryScope)}
          />
        </Row>
        <Row label={t("musicSettings.loudness")} detail={t("musicSettings.loudnessDetail")}>
          <Switch
            on={mp.loudnessNorm}
            label={t("musicSettings.loudness")}
            onChange={(loudnessNorm) => setMusicPrefs({ loudnessNorm })}
          />
        </Row>
        <Row label={t("musicSettings.crossfade")}>
          <Select
            label={t("musicSettings.crossfade")}
            value={String(mp.crossfadeSec)}
            options={[
              { value: "0", label: t("musicSettings.crossfadeOff") },
              { value: "2", label: "2 s" },
              { value: "4", label: "4 s" },
              { value: "6", label: "6 s" },
              { value: "8", label: "8 s" },
              { value: "12", label: "12 s" },
            ]}
            onChange={(v) => setMusicPrefs({ crossfadeSec: Number(v) })}
          />
        </Row>
        <Row label={t("musicSettings.autoplayRadio")} detail={t("musicSettings.autoplayRadioDetail")}>
          <Switch
            on={mp.autoplayRadio}
            label={t("musicSettings.autoplayRadio")}
            onChange={(autoplayRadio) => setMusicPrefs({ autoplayRadio })}
          />
        </Row>
        <Row label={t("musicSettings.sourcePriority")} detail={t("musicSettings.sourcePriorityDetail")}>
          <Select
            label={t("musicSettings.sourcePriority")}
            value={mp.sourcePriority}
            options={[
              { value: "local_first", label: t("musicSettings.priorityLocalFirst") },
              { value: "quality_first", label: t("musicSettings.priorityQualityFirst") },
              { value: "streaming_first", label: t("musicSettings.priorityStreamingFirst") },
            ]}
            onChange={(v) => syncMusicPrefs({ sourcePriority: v as MusicSourcePriority })}
          />
        </Row>
        <Row label={t("musicSettings.crossPlatformRescue")} detail={t("musicSettings.crossPlatformRescueDetail")}>
          <Switch
            on={mp.crossPlatformRescue}
            label={t("musicSettings.crossPlatformRescue")}
            onChange={(crossPlatformRescue) => syncMusicPrefs({ crossPlatformRescue })}
          />
        </Row>
        <Row label={t("musicSettings.autoArchiveLiked")} detail={t("musicSettings.autoArchiveLikedDetail")}>
          <Switch
            on={mp.autoArchiveLiked}
            label={t("musicSettings.autoArchiveLiked")}
            onChange={(autoArchiveLiked) => syncMusicPrefs({ autoArchiveLiked })}
          />
        </Row>
        {musicLibs.length > 0 && (
          <Row label={t("musicSettings.archiveLibrary")} detail={t("musicSettings.archiveLibraryDetail")}>
            <Select
              label={t("musicSettings.archiveLibrary")}
              value={archiveLibId}
              options={[
                { value: "", label: t("musicSettings.archiveLibraryAuto") },
                ...musicLibs.map((l) => ({ value: l.id, label: l.name })),
              ]}
              onChange={(archiveLibraryId) => syncMusicPrefs({ archiveLibraryId })}
            />
          </Row>
        )}
      </Group>

      <ArchiveQueuePanel server={server} />

      <Group title={t("musicSettings.personalGroup")}>
        <PageLink
          search={{ music: "accounts" }}
          icon="profile"
          color="#FA2D48"
          label={t("settings.musicAccounts")}
          detail={accountsDetail}
        />
        <PageLink
          search={{ music: "audio" }}
          icon="quality"
          color="#5E5CE6"
          label={t("musicSettings.audioTitle")}
          detail={audioDetail}
        />
        <PageLink
          search={{ music: "lyrics" }}
          icon="subtitles"
          color="#FF9500"
          label={t("musicSettings.lyricsTitle")}
          detail={lyricsDetail}
        />
        <PageLink
          search={{ music: "taste" }}
          icon="music"
          color="#34C759"
          label={t("musicSettings.tasteTitle")}
          detail={tasteDetail}
        />
        <PageLink
          search={{ music: "history" }}
          icon="activity"
          color="#32ADE6"
          label={t("musicSettings.historyTitle")}
          detail="Spotify / ListenBrainz / CSV"
        />
      </Group>

      {admin && (
        <Group title={t("musicSettings.serverGroup")}>
          <PageLink
            search={{ music: "plugins" }}
            icon="plugins"
            color="#AF52DE"
            label={t("musicSettings.pluginsTitle")}
            detail={musicPlugins.length > 0 ? `${readyPlugins}/${musicPlugins.length} ${t("plugins.stateReady")}` : undefined}
          />
          <PageLink
            search={{ music: "manage" }}
            icon="folder"
            color="#007AFF"
            label={t("musicSettings.manageTitle")}
            detail={t("music.managePreview")}
          />
          <PageLink
            section="acquisition"
            search={{}}
            icon="downloads"
            color="#30D158"
            label={t("settings.acquisition")}
          />
        </Group>
      )}
    </Page>
  );
}

function AudioEqualizerPage({ back }: { back: React.ReactNode }) {
  const mp = usePrefs().music;

  const setPreset = (preset: string) => {
    const def = EQ_PRESETS[preset];
    if (!def) return;
    setMusicPrefs({ eqPreset: preset, eqGains: [...def.gains] });
  };

  const setBand = (idx: number, gain: number) => {
    const next = [...mp.eqGains];
    next[idx] = gain;
    setMusicPrefs({ eqPreset: "custom", eqGains: next });
  };

  return (
    <Page title={t("musicSettings.audioTitle")} message={t("musicSettings.audioMessage")} back={back}>
      <Group>
        <Row label={t("musicSettings.audioQuality")}>
          <Select
            label={t("musicSettings.audioQuality")}
            value={mp.audioQuality}
            options={[
              { value: "original", label: t("musicSettings.qualityOriginal") },
              { value: "high", label: t("musicSettings.qualityHigh") },
              { value: "medium", label: t("musicSettings.qualityMedium") },
              { value: "low", label: t("musicSettings.qualityLow") },
            ]}
            onChange={(v) => setMusicPrefs({ audioQuality: v as AudioQuality })}
          />
        </Row>
        <Row label={t("musicSettings.loudness")} detail={t("musicSettings.loudnessDetail")}>
          <Switch
            on={mp.loudnessNorm}
            label={t("musicSettings.loudness")}
            onChange={(loudnessNorm) => setMusicPrefs({ loudnessNorm })}
          />
        </Row>
        <Row label={t("musicSettings.crossfade")}>
          <div className="flex items-center gap-3">
            <input
              type="range"
              min={0}
              max={12}
              step={0.5}
              value={mp.crossfadeSec}
              onChange={(e) => setMusicPrefs({ crossfadeSec: Number(e.target.value) })}
              className="w-36 accent-accent"
            />
            <span className="w-12 text-right type-footnote tabular-nums text-text-secondary">
              {mp.crossfadeSec > 0 ? `${mp.crossfadeSec}s` : t("musicSettings.crossfadeOff")}
            </span>
          </div>
        </Row>
        <Row label={t("musicSettings.autoplayRadio")} detail={t("musicSettings.autoplayRadioDetail")}>
          <Switch
            on={mp.autoplayRadio}
            label={t("musicSettings.autoplayRadio")}
            onChange={(autoplayRadio) => setMusicPrefs({ autoplayRadio })}
          />
        </Row>
        <Row label={t("musicSettings.miniPlayerStyle")}>
          <Select
            label={t("musicSettings.miniPlayerStyle")}
            value={mp.miniPlayerStyle}
            options={[
              { value: "bar", label: t("musicSettings.miniPlayerBar") },
              { value: "pill", label: t("musicSettings.miniPlayerPill") },
            ]}
            onChange={(v) => setMusicPrefs({ miniPlayerStyle: v as "bar" | "pill" })}
          />
        </Row>
      </Group>

      <Group title={t("musicSettings.eqGroup")}>
        <div className="flex flex-col gap-4 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap gap-1.5">
              {Object.entries(EQ_PRESETS).map(([key, preset]) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => setPreset(key)}
                  className={`rounded-full px-3 py-1 type-caption font-semibold transition-colors ${
                    mp.eqPreset === key ? "bg-accent text-on-accent" : "bg-fill text-on-background hover:bg-fill-selected"
                  }`}
                >
                  {preset.label}
                </button>
              ))}
            </div>
            <Button variant="secondary" onClick={() => setPreset("flat")}>
              {t("musicSettings.eqReset")}
            </Button>
          </div>

          <div className="grid grid-cols-5 gap-3 pt-2 sm:grid-cols-10">
            {EQ_BANDS.map((freq, idx) => (
              <div key={freq} className="flex flex-col items-center gap-1">
                <span className="text-[11px] text-text-tertiary tabular-nums">
                  {(mp.eqGains[idx] ?? 0) > 0 ? `+${mp.eqGains[idx]}` : (mp.eqGains[idx] ?? 0)}
                </span>
                <input
                  type="range"
                  min={-12}
                  max={12}
                  step={0.5}
                  value={mp.eqGains[idx] ?? 0}
                  onChange={(e) => setBand(idx, Number(e.target.value))}
                  aria-label={`${freq} Hz`}
                  className="h-24 cursor-pointer accent-accent [writing-mode:vertical-lr] [direction:rtl]"
                />
                <span className="text-[11px] text-text-secondary">
                  {freq >= 1000 ? `${freq / 1000}k` : freq}
                </span>
              </div>
            ))}
          </div>
        </div>
      </Group>
    </Page>
  );
}

function LyricsDisplayPage({ back }: { back: React.ReactNode }) {
  const mp = usePrefs().music;
  return (
    <Page title={t("musicSettings.lyricsTitle")} message={t("musicSettings.lyricsMessage")} back={back}>
      <Group>
        <Row label={t("musicSettings.karaoke")} detail={t("musicSettings.karaokeDetail")}>
          <Switch
            on={mp.karaokeHighlight}
            label={t("musicSettings.karaoke")}
            onChange={(karaokeHighlight) => setMusicPrefs({ karaokeHighlight })}
          />
        </Row>
        <Row label={t("musicSettings.showTranslation")}>
          <Switch
            on={mp.showTranslation}
            label={t("musicSettings.showTranslation")}
            onChange={(showTranslation) => setMusicPrefs({ showTranslation })}
          />
        </Row>
        <Row label={t("musicSettings.showRomanization")}>
          <Switch
            on={mp.showRomanization}
            label={t("musicSettings.showRomanization")}
            onChange={(showRomanization) => setMusicPrefs({ showRomanization })}
          />
        </Row>
        <Row label={t("musicSettings.lyricsSize")}>
          <Select
            label={t("musicSettings.lyricsSize")}
            value={mp.lyricsSize}
            options={[
              { value: "small", label: t("musicSettings.sizeSmall") },
              { value: "medium", label: t("musicSettings.sizeMedium") },
              { value: "large", label: t("musicSettings.sizeLarge") },
            ]}
            onChange={(v) => setMusicPrefs({ lyricsSize: v as LyricsSize })}
          />
        </Row>
        <Row label={t("musicSettings.coverBackdrop")} detail={t("musicSettings.coverBackdropDetail")}>
          <Switch
            on={mp.coverBackdrop}
            label={t("musicSettings.coverBackdrop")}
            onChange={(coverBackdrop) => setMusicPrefs({ coverBackdrop })}
          />
        </Row>
      </Group>
    </Page>
  );
}

function TastePage({ server, back }: { server: ServerEntry; back: React.ReactNode }) {
  const myLib = useMyMusicLibrary(server);
  const libActions = useMusicLibraryActions(server);
  const taste = useTasteProfile(server);
  const statsActions = useMusicStatsActions(server);
  const scope = myLib.data?.scope ?? MusicLibraryScope.SERVER;
  const computed = taste.data?.computedAt ? timestampDate(taste.data.computedAt) : undefined;

  return (
    <Page
      title={t("musicSettings.tasteTitle")}
      message={t("musicSettings.tasteMessage")}
      back={back}
      actions={
        <Button
          variant="secondary"
          disabled={statsActions.rebuildTaste.isPending}
          onClick={() => statsActions.rebuildTaste.mutate()}
        >
          {statsActions.rebuildTaste.isPending ? "…" : t("musicSettings.rebuildTaste")}
        </Button>
      }
    >
      <Group>
        <Row label={t("musicSettings.libraryScope")} detail={t("musicSettings.libraryScopeDetail")}>
          <Select
            label={t("musicSettings.libraryScope")}
            value={String(scope)}
            options={[
              { value: String(MusicLibraryScope.SERVER), label: t("musicSettings.scopeServer") },
              { value: String(MusicLibraryScope.PERSONAL), label: t("musicSettings.scopePersonal") },
            ]}
            onChange={(v) => libActions.setScope.mutate(Number(v) as MusicLibraryScope)}
          />
        </Row>
      </Group>

      <Group title={t("musicSettings.topGenres")} footer={computed ? `Updated ${computed.toLocaleString()}` : undefined}>
        {(taste.data?.topGenres.length ?? 0) === 0 ? (
          <p className="px-4 py-3 type-callout text-text-secondary">{t("state.empty")}</p>
        ) : (
          <div className="flex flex-wrap gap-2 p-4">
            {taste.data!.topGenres.map((g) => (
              <span key={g} className="rounded-full bg-fill px-3 py-1 type-footnote font-medium">
                {g}
              </span>
            ))}
          </div>
        )}
      </Group>

      <Group title={t("musicSettings.soundGroups")}>
        {(taste.data?.groups.length ?? 0) === 0 ? (
          <p className="px-4 py-3 type-callout text-text-secondary">{t("state.empty")}</p>
        ) : (
          taste.data!.groups.map((g) => (
            <Row
              key={g.id}
              label={g.name}
              detail={[g.description, g.meanBpm > 0 ? `${Math.round(g.meanBpm)} BPM` : undefined, g.seedTags.join(", ")]
                .filter(Boolean)
                .join(" · ")}
            >
              <span className="type-footnote text-text-secondary">{g.tracks.length}</span>
            </Row>
          ))
        )}
      </Group>
    </Page>
  );
}

function HistoryImportPage({ server, back }: { server: ServerEntry; back: React.ReactNode }) {
  const statsActions = useMusicStatsActions(server);
  const [format, setFormat] = useState("spotify_json");
  const [payloadText, setPayloadText] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);

  const loadFile = (file: File | undefined) => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") setPayloadText(reader.result);
    };
    reader.readAsText(file);
  };

  return (
    <Page title={t("musicSettings.historyTitle")} message={t("musicSettings.historyMessage")} back={back}>
      <Group footer={t("musicSettings.scrobbleHint")}>
        <PageLink
          search={{ music: "accounts" }}
          icon="profile"
          color="#FA2D48"
          label={t("settings.musicAccounts")}
          detail="ListenBrainz · Last.fm"
        />
      </Group>

      <Group title={t("music.importHistory")}>
        <Row label={t("musicSettings.historyFormat")}>
          <Select
            label={t("musicSettings.historyFormat")}
            value={format}
            options={[
              { value: "spotify_json", label: "Spotify StreamingHistory JSON" },
              { value: "listenbrainz_json", label: "ListenBrainz Export JSON" },
              { value: "csv", label: "CSV (artist,track,played_at,ms_played)" },
            ]}
            onChange={setFormat}
          />
        </Row>
        <div className="flex flex-col gap-3 p-4">
          <div>
            <input
              ref={fileRef}
              type="file"
              accept=".json,.csv,.txt"
              className="hidden"
              onChange={(e) => loadFile(e.target.files?.[0])}
            />
            <Button variant="secondary" onClick={() => fileRef.current?.click()}>
              {t("musicAccounts.uploadFile")}
            </Button>
          </div>
          <textarea
            rows={8}
            className={`${input} w-full font-mono text-xs`}
            placeholder={
              format === "csv"
                ? "artist,track,played_at,ms_played\nArtist,Song,2026-01-01T12:00:00Z,180000"
                : '[{"artistName":"Artist","trackName":"Song","endTime":"2026-01-01 12:00","msPlayed":180000}]'
            }
            value={payloadText}
            onChange={(e) => setPayloadText(e.target.value)}
          />
          <div className="flex flex-wrap items-center gap-3">
            <Button
              disabled={!payloadText.trim() || statsActions.importHistory.isPending}
              onClick={() =>
                statsActions.importHistory.mutate(
                  { format, payload: new TextEncoder().encode(payloadText) },
                  { onSuccess: () => setPayloadText("") },
                )
              }
            >
              {statsActions.importHistory.isPending ? "…" : t("music.importHistory")}
            </Button>
            {statsActions.importHistory.data && (
              <span className="type-callout text-success">
                {t("musicSettings.historyImportSuccess", {
                  imported: statsActions.importHistory.data.importedCount,
                  unmatched: statsActions.importHistory.data.unmatchedCount,
                })}
              </span>
            )}
            {statsActions.importHistory.isError && (
              <span className="type-callout text-danger">{errorMessage(statsActions.importHistory.error)}</span>
            )}
          </div>
        </div>
      </Group>
    </Page>
  );
}

const pluginStateLabel: Record<PluginState, () => string> = {
  [PluginState.UNSPECIFIED]: () => "",
  [PluginState.READY]: () => t("plugins.stateReady"),
  [PluginState.UNCONFIGURED]: () => t("plugins.stateUnconfigured"),
  [PluginState.FAILED]: () => t("plugins.stateFailed"),
  [PluginState.DISABLED]: () => t("plugins.stateDisabled"),
};

function MusicPluginsPage({ server, back }: { server: ServerEntry; back: React.ReactNode }) {
  const plugins = usePlugins(server);
  const containers = useContainers(server);

  const musicPlugins = useMemo(
    () =>
      (plugins.data ?? []).filter(
        (p) =>
          p.manifest?.category === Category.MUSIC ||
          p.manifest?.metadataKinds.some(
            (k) => k === MediaKind.MUSIC_ARTIST || k === MediaKind.MUSIC_ALBUM || k === MediaKind.TRACK,
          ),
      ),
    [plugins.data],
  );
  const musicPluginIds = useMemo(() => new Set(musicPlugins.map((p) => p.manifest?.id ?? "")), [musicPlugins]);
  const musicContainers = useMemo(
    () => (containers.data ?? []).filter((c) => musicPluginIds.has(c.pluginId)),
    [containers.data, musicPluginIds],
  );

  return (
    <Page title={t("musicSettings.pluginsTitle")} message={t("musicSettings.pluginsMessage")} back={back}>
      <Group title={t("settings.plugins")}>
        {musicPlugins.length === 0 ? (
          <p className="px-4 py-3 type-callout text-text-secondary">{t("musicAccounts.empty")}</p>
        ) : (
          musicPlugins.map((p) => {
            const id = p.manifest?.id ?? "";
            const stateText = pluginStateLabel[p.state]?.() ?? "";
            return (
              <PageLink
                key={id}
                section="plugins"
                search={{ plugin: id }}
                icon="plugins"
                color={p.state === PluginState.READY ? "#34C759" : p.state === PluginState.FAILED ? "#FF3B30" : "#8E8E93"}
                label={p.manifest?.name || id}
                detail={[stateText, p.manifest?.version ? `v${p.manifest.version}` : undefined, p.error || undefined]
                  .filter(Boolean)
                  .join(" · ")}
              />
            );
          })
        )}
        <PageLink
          section="plugins"
          search={{ category: Category.MUSIC }}
          icon="music"
          color="#AF52DE"
          label={t("musicSettings.openPlugins")}
        />
      </Group>

      {musicContainers.length > 0 && (
        <Group title={t("musicSettings.containersGroup")}>
          {musicContainers.map((c) => {
            const ready = c.status?.state === ContainerState.READY;
            return (
              <PageLink
                key={`${c.pluginId}:${c.dependency?.name ?? ""}`}
                section="plugins"
                search={{ plugin: c.pluginId }}
                icon="server"
                color={ready ? "#34C759" : "#FF9500"}
                label={c.dependency?.name || c.pluginId}
                detail={[c.dependency?.description, c.status?.error || (ready ? t("plugins.stateReady") : "Stopped")]
                  .filter(Boolean)
                  .join(" · ")}
              />
            );
          })}
        </Group>
      )}
    </Page>
  );
}

function LibraryManagePage({ server, back }: { server: ServerEntry; back: React.ReactNode }) {
  const servers = useServersStore();
  const allLibraries = useLibraries();
  const libraryIds = useMemo(() => {
    const entry = allLibraries.find((e) => e.server.id === server.id);
    return (entry?.libraries ?? [])
      .filter((l) => l.kind === LibraryKind.MUSIC || l.kind === LibraryKind.MUSIC_VIDEOS)
      .map((l) => l.id);
  }, [allLibraries, server.id]);

  const tracksQuery = useQuery({
    queryKey: ["music-manage-tracks", server.id, libraryIds.join(",")],
    queryFn: async () => {
      if (libraryIds.length === 0) return [];
      const res = await servers.client(ItemService, server).listItems({
        libraryIds,
        kinds: [ItemKind.TRACK, ItemKind.MUSIC_VIDEO],
        recursive: true,
        sort: [{ field: SortField.NAME }],
        limit: 200,
      });
      return res.items;
    },
    enabled: libraryIds.length > 0,
  });

  const tracks = tracksQuery.data ?? [];
  const libActions = useMusicLibraryActions(server);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [writeTags, setWriteTags] = useState(true);
  const [organizeFiles, setOrganizeFiles] = useState(false);
  const [lastUndoId, setLastUndoId] = useState<string>();

  const toggle = (id: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  return (
    <Page title={t("musicSettings.manageTitle")} message={t("musicSettings.manageMessage")} back={back}>
      <Group>
        <div className="flex flex-col gap-3 p-4">
          <div className="flex flex-wrap gap-4 type-callout">
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={writeTags} onChange={(e) => setWriteTags(e.target.checked)} />
              Write audio tags
            </label>
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={organizeFiles} onChange={(e) => setOrganizeFiles(e.target.checked)} />
              Organize file paths
            </label>
          </div>

          {tracks.length === 0 ? (
            <p className="type-callout text-text-secondary">{t("state.empty")}</p>
          ) : (
            <div className="max-h-72 overflow-y-auto rounded-lg border border-border">
              {tracks.map((tr) => (
                <label key={tr.id} className="flex cursor-pointer items-center gap-2.5 px-3 py-1.5 hover:bg-fill">
                  <input type="checkbox" checked={selected.has(tr.id)} onChange={() => toggle(tr.id)} />
                  <span className="truncate type-callout">{tr.name}</span>
                  <span className="ms-auto truncate type-caption text-text-secondary">{tr.artists[0] ?? ""}</span>
                </label>
              ))}
            </div>
          )}

          <div className="flex flex-wrap gap-2">
            <Button
              disabled={selected.size === 0 || libActions.previewManage.isPending}
              onClick={() =>
                libActions.previewManage.mutate({
                  itemIds: [...selected],
                  writeTags,
                  organizeFiles,
                })
              }
            >
              {t("music.managePreview")} ({selected.size})
            </Button>
            {libActions.previewManage.data?.planId && (
              <Button
                variant="secondary"
                disabled={libActions.applyManage.isPending}
                onClick={() =>
                  libActions.applyManage.mutate(libActions.previewManage.data!.planId, {
                    onSuccess: (res) => setLastUndoId(res.undoId),
                  })
                }
              >
                {t("music.manageApply")}
              </Button>
            )}
            {lastUndoId && (
              <Button
                variant="secondary"
                className="text-danger"
                disabled={libActions.undoManage.isPending}
                onClick={() => libActions.undoManage.mutate(lastUndoId, { onSuccess: () => setLastUndoId(undefined) })}
              >
                {t("music.manageUndo")}
              </Button>
            )}
          </div>

          {libActions.previewManage.data && (
            <div className="flex flex-col gap-2 rounded-lg bg-fill/50 p-3 type-footnote">
              <div className="font-semibold">
                Dry-run Preview ({libActions.previewManage.data.diffs.length} items)
              </div>
              {libActions.previewManage.data.diffs.map((d) => (
                <div key={d.itemId} className="rounded bg-surface p-2">
                  <div className="font-mono text-xs text-text-secondary">{d.path}</div>
                  {d.newPath && d.newPath !== d.path && (
                    <div className="font-mono text-xs text-accent-text">→ {d.newPath}</div>
                  )}
                  {d.tagDiffs.map((td, idx) => (
                    <div key={idx} className="text-xs">
                      <strong>{td.field}</strong>: {td.before || "(empty)"} → {td.after}
                    </div>
                  ))}
                </div>
              ))}
            </div>
          )}
        </div>
      </Group>
    </Page>
  );
}

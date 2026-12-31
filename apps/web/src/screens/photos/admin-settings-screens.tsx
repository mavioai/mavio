// Per-User Photo Preferences, Locked Folder PIN Management, and Admin Photo
// Console (Job Queues, Storage Template Builder & Migration, Integrity &
// Orphan Repair + CSV Export, Per-User Storage Quota).
import {
  formatPhotoBytes,
  type PhotoLibraryPathValidation,
  type ServerEntry,
  useAdminServers,
  useLibraries,
  useLibraryActions,
  usePhotoActions,
  usePhotoIntegrityReports,
  usePhotoJobStats,
  usePhotoQueues,
  usePhotoSystemConfig,
  usePhotoUserSettings,
  useUsers,
} from "@mavio/client-ts";
import { create } from "@bufbuild/protobuf";
import { LibraryKind, LibrarySpecSchema } from "@mavio/proto/mavio/library/v1/library_pb";
import { useEffect, useMemo, useState } from "react";

import { usePhotoSpace } from "../../photos/photo-context.tsx";
import { Button } from "../../ui.tsx";

const TEMPLATE_TOKENS = [
  "{{y}}",
  "{{MM}}",
  "{{dd}}",
  "{{HH}}",
  "{{mm}}",
  "{{SSS}}",
  "{{filename}}",
  "{{ext}}",
  "{{storageLabel}}",
  "{{album}}",
  "{{album-startDate-y}}",
];

export function PhotosSettingsScreen() {
  const { server } = usePhotoSpace();
  if (!server) return null;
  return <PhotosSettingsBody server={server} />;
}

function PhotosSettingsBody({ server }: { server: ServerEntry }) {
  const actions = usePhotoActions(server);
  const adminServers = useAdminServers();
  const isAdmin = adminServers.some((s) => s.id === server.id);

  const settingsQuery = usePhotoUserSettings(server);
  const settings = settingsQuery.data;

  // User settings form
  const [storageLabel, setStorageLabel] = useState("");
  const [memoriesEnabled, setMemoriesEnabled] = useState(true);
  const [slideMs, setSlideMs] = useState(5000);
  const [splitMb, setSplitMb] = useState(4096);
  const [includeMotion, setIncludeMotion] = useState(true);
  const [hoverPlay, setHoverPlay] = useState(true);
  const [showOrig, setShowOrig] = useState(false);
  const [confirmDel, setConfirmDel] = useState(true);
  const [minFaces, setMinFaces] = useState(3);

  // Locked Folder PIN form
  const [curPw, setCurPw] = useState("");
  const [newPin, setNewPin] = useState("");
  const [pinMsg, setPinMsg] = useState("");

  // Admin Console state
  const [selectedLibId, setSelectedLibId] = useState("");
  const [templateDraft, setTemplateDraft] = useState("{{y}}/{{y}}-{{MM}}/{{filename}}");
  const [previewPath, setPreviewPath] = useState<string>("");
  const [previewErr, setPreviewErr] = useState<string>("");
  const [migResult, setMigResult] = useState<string>("");
  const [csvBusy, setCsvBusy] = useState(false);
  const [integrityKind, setIntegrityKind] = useState<string>("");
  const [quotaDrafts, setQuotaDrafts] = useState<Record<string, string>>({});

  // G-08: Admin PhotoSystemConfig state
  const sysConfigQuery = usePhotoSystemConfig(server, isAdmin);
  const [sysCfg, setSysCfg] = useState({
    thumbnailSize: 320,
    previewSize: 1600,
    fullsizeSize: 0,
    imageQuality: 82,
    extractRawEmbed: true,
    videoCodec: "h264",
    videoCrf: 23,
    videoMaxResolution: 1080,
    videoHwaccel: true,
    videoToneMapping: "hable",
    mlClipModel: "siglip2-base",
    mlFaceModel: "buffalo_l",
    mlOcrModel: "pp-ocrv5-mobile",
    mlMinFaceScore: 0.7,
    mlMaxFaceDistance: 0.5,
    mlDefaultMinFaces: 3,
    mlClipMinScore: 0.22,
    mlOcrMaxResolution: 1280,
    mlModelTtlSeconds: 300,
    mlPreferHardwareEp: true,
    trashRetentionDays: 30,
    defaultStorageTemplate: "{{y}}/{{y}}-{{MM}}/{{filename}}",
    mapLightTileUrl: "",
    mapDarkTileUrl: "",
  });
  const [sysCfgMsg, setSysCfgMsg] = useState("");

  // G-09: Queue concurrency drafts & expanded failures
  const [queueConcDraft, setQueueConcDraft] = useState<Record<string, number>>({});
  const [expandedQueue, setExpandedQueue] = useState<string | null>(null);

  // G-10: Library exclusion patterns & path validation
  const [exclLibId, setExclLibId] = useState("");
  const [exclDraft, setExclDraft] = useState("");
  const [exclMsg, setExclMsg] = useState("");
  const [pathResults, setPathResults] = useState<{ results: PhotoLibraryPathValidation[]; invalidPatterns: string[] } | null>(null);

  const allServerLibs = useLibraries();
  const allPhotoLibs = useMemo(() => {
    const entry = allServerLibs.find((s) => s.server.id === server.id);
    return (entry?.libraries ?? []).filter(
      (l) => l.kind === LibraryKind.PHOTOS || l.kind === LibraryKind.HOME_VIDEOS,
    );
  }, [allServerLibs, server.id]);
  const managedPhotoLibs = useMemo(
    () => allPhotoLibs.filter((l) => l.managedUpload),
    [allPhotoLibs],
  );
  const activeManagedLib = useMemo(
    () => managedPhotoLibs.find((l) => l.id === selectedLibId) ?? managedPhotoLibs[0],
    [managedPhotoLibs, selectedLibId],
  );
  const activeExclLib = useMemo(
    () => allPhotoLibs.find((l) => l.id === exclLibId) ?? allPhotoLibs[0],
    [allPhotoLibs, exclLibId],
  );
  const libActions = useLibraryActions(server);

  useEffect(() => {
    if (activeManagedLib && !selectedLibId) {
      setSelectedLibId(activeManagedLib.id);
      if (activeManagedLib.storageTemplate) setTemplateDraft(activeManagedLib.storageTemplate);
    }
  }, [activeManagedLib, selectedLibId]);

  useEffect(() => {
    if (activeExclLib && !exclLibId) {
      setExclLibId(activeExclLib.id);
      setExclDraft((activeExclLib.exclusionPatterns ?? []).join("\n"));
    }
  }, [activeExclLib, exclLibId]);

  useEffect(() => {
    const c = sysConfigQuery.data;
    if (!c) return;
    setSysCfg({
      thumbnailSize: c.thumbnailSize || 320,
      previewSize: c.previewSize || 1600,
      fullsizeSize: c.fullsizeSize ?? 0,
      imageQuality: c.imageQuality || 82,
      extractRawEmbed: c.extractRawEmbed,
      videoCodec: c.videoCodec || "h264",
      videoCrf: c.videoCrf || 23,
      videoMaxResolution: c.videoMaxResolution || 1080,
      videoHwaccel: c.videoHwaccel,
      videoToneMapping: c.videoToneMapping || "hable",
      mlClipModel: c.mlClipModel || "siglip2-base",
      mlFaceModel: c.mlFaceModel || "buffalo_l",
      mlOcrModel: c.mlOcrModel || "pp-ocrv5-mobile",
      mlMinFaceScore: c.mlMinFaceScore || 0.7,
      mlMaxFaceDistance: c.mlMaxFaceDistance || 0.5,
      mlDefaultMinFaces: c.mlDefaultMinFaces || 3,
      mlClipMinScore: c.mlClipMinScore || 0.22,
      mlOcrMaxResolution: c.mlOcrMaxResolution || 1280,
      mlModelTtlSeconds: c.mlModelTtlSeconds ?? 300,
      mlPreferHardwareEp: c.mlPreferHardwareEp,
      trashRetentionDays: c.trashRetentionDays || 30,
      defaultStorageTemplate: c.defaultStorageTemplate || "{{y}}/{{y}}-{{MM}}/{{filename}}",
      mapLightTileUrl: c.mapLightTileUrl || "",
      mapDarkTileUrl: c.mapDarkTileUrl || "",
    });
  }, [sysConfigQuery.data]);

  const downloadIntegrityCsv = async () => {
    if (csvBusy) return;
    setCsvBusy(true);
    try {
      const base = server.url.replace(/\/+$/, "");
      const qs = integrityKind ? `?kind=${encodeURIComponent(integrityKind)}` : "";
      const res = await fetch(`${base}/photos/admin/integrity/csv${qs}`, {
        headers: server.token ? { Authorization: `Bearer ${server.token}` } : {},
      });
      if (!res.ok) throw new Error(`CSV export failed (${res.status})`);
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = "mavio-photo-integrity.csv";
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } finally {
      setCsvBusy(false);
    }
  };

  const jobStats = usePhotoJobStats(server, isAdmin).data ?? [];
  const queues = usePhotoQueues(server, isAdmin).data ?? [];
  const queueByName = useMemo(() => new Map(queues.map((q) => [q.name, q])), [queues]);
  const jobStatsByName = useMemo(() => new Map(jobStats.map((q) => [q.name, q])), [jobStats]);
  const mergedQueueNames = useMemo(() => {
    const names = new Set<string>();
    for (const q of queues) names.add(q.name);
    for (const q of jobStats) names.add(q.name);
    return Array.from(names);
  }, [jobStats, queues]);
  const integrityQuery = usePhotoIntegrityReports(server, { kind: integrityKind, limit: 100 }, isAdmin);
  const usersQuery = useUsers(server);
  const users = usersQuery.data ?? [];

  useEffect(() => {
    if (!settings) return;
    setStorageLabel(settings.storageLabel);
    setMemoriesEnabled(settings.memoriesEnabled);
    setSlideMs(settings.memorySlideMs || 5000);
    setSplitMb(settings.archiveSplitMb || 4096);
    setIncludeMotion(settings.includeMotionInDownload);
    setHoverPlay(settings.hoverPlayLive);
    setShowOrig(settings.showOriginalInLightbox);
    setConfirmDel(settings.confirmPermanentDelete);
    setMinFaces(settings.peopleMinFaces || 3);
  }, [settings]);

  const usedBytes = Number(settings?.usedBytes ?? 0n);
  const quotaBytes = Number(settings?.quotaBytes ?? 0n);
  const quotaPct = quotaBytes > 0 ? Math.min(100, Math.round((usedBytes / quotaBytes) * 100)) : 0;

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6 p-4 sm:p-6">
      <h1 className="type-title2 font-bold">Photo Settings & Maintenance</h1>

      {/* 1. User Preferences & Quota */}
      <section className="rounded-2xl border border-border bg-surface-raised p-5">
        <h2 className="mb-3 type-headline font-semibold">My Photo Preferences</h2>
        <div className="mb-4 rounded-xl border border-border bg-surface p-3 text-sm">
          <div className="mb-1 flex items-center justify-between text-xs">
            <span>Storage Usage</span>
            <span className="font-semibold">
              {formatPhotoBytes(usedBytes)} {quotaBytes > 0 ? `/ ${formatPhotoBytes(quotaBytes)} (${quotaPct}%)` : "(Unlimited)"}
            </span>
          </div>
          {quotaBytes > 0 && (
            <div className="h-2 overflow-hidden rounded-full bg-fill">
              <div className={`h-full ${quotaPct > 90 ? "bg-danger" : "bg-accent"}`} style={{ width: `${quotaPct}%` }} />
            </div>
          )}
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            Storage Label (used in {`{{storageLabel}}`})
            <input
              value={storageLabel}
              onChange={(e) => setStorageLabel(e.target.value)}
              placeholder="e.g. alice"
              className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            ZIP Download Split Size (MB)
            <input
              type="number"
              min={256}
              max={65536}
              value={splitMb}
              onChange={(e) => setSplitMb(Number(e.target.value))}
              className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            Memories Slide Duration (ms)
            <input
              type="number"
              min={1500}
              max={30000}
              step={500}
              value={slideMs}
              onChange={(e) => setSlideMs(Number(e.target.value))}
              className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs text-text-secondary">
            Minimum Faces to Form a Person
            <input
              type="number"
              min={1}
              max={20}
              value={minFaces}
              onChange={(e) => setMinFaces(Number(e.target.value))}
              className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm text-on-background"
            />
          </label>
        </div>

        <div className="mt-4 grid grid-cols-1 gap-2 text-sm sm:grid-cols-2">
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={memoriesEnabled} onChange={(e) => setMemoriesEnabled(e.target.checked)} />
            Show Memories bar above timeline
          </label>
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={hoverPlay} onChange={(e) => setHoverPlay(e.target.checked)} />
            Play Live Photos & videos on hover
          </label>
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={includeMotion} onChange={(e) => setIncludeMotion(e.target.checked)} />
            Include Live Photo video in ZIP downloads
          </label>
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={showOrig} onChange={(e) => setShowOrig(e.target.checked)} />
            Prefer original resolution in Lightbox
          </label>
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={confirmDel} onChange={(e) => setConfirmDel(e.target.checked)} />
            Confirm permanent deletion
          </label>
        </div>

        <div className="mt-4">
          <Button
            onClick={() =>
              actions.updateUserSettings.mutate({
                storageLabel,
                setStorageLabel: true,
                memoriesEnabled,
                setMemoriesEnabled: true,
                memorySlideMs: slideMs,
                archiveSplitMb: splitMb,
                includeMotionInDownload: includeMotion,
                setIncludeMotionInDownload: true,
                hoverPlayLive: hoverPlay,
                setHoverPlayLive: true,
                showOriginalInLightbox: showOrig,
                setShowOriginalInLightbox: true,
                confirmPermanentDelete: confirmDel,
                setConfirmPermanentDelete: true,
                peopleMinFaces: minFaces,
              })
            }
            disabled={actions.updateUserSettings.isPending}
          >
            Save Preferences
          </Button>
        </div>
      </section>

      {/* 2. Locked Folder PIN Management */}
      <section className="rounded-2xl border border-border bg-surface-raised p-5">
        <div className="mb-2 flex items-center justify-between">
          <h2 className="type-headline font-semibold">Locked Folder PIN</h2>
          <span className="rounded-full bg-fill px-2.5 py-0.5 text-xs">
            {settings?.hasPin ? "PIN Configured" : "Using Account Password"}
          </span>
        </div>
        <p className="mb-3 text-xs text-text-secondary">
          Set a dedicated PIN (4-32 characters) for your Private Locked Folder. Confirm with your account password.
        </p>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <input
            type="password"
            value={curPw}
            onChange={(e) => setCurPw(e.target.value)}
            placeholder="Current account password"
            className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm"
          />
          <input
            type="password"
            value={newPin}
            onChange={(e) => setNewPin(e.target.value)}
            placeholder="New Locked Folder PIN (4+ chars)"
            className="rounded-xl border border-border bg-surface px-3 py-1.5 text-sm"
          />
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button
            onClick={() =>
              actions.setLockedFolderPin.mutate(
                { currentPassword: curPw, newPin, clearPin: false },
                {
                  onSuccess: () => {
                    setCurPw("");
                    setNewPin("");
                    setPinMsg("Locked Folder PIN saved.");
                  },
                  onError: (err) => setPinMsg(err instanceof Error ? err.message : String(err)),
                },
              )
            }
            disabled={newPin.length < 4 || actions.setLockedFolderPin.isPending}
          >
            {settings?.hasPin ? "Change PIN" : "Create PIN"}
          </Button>
          {settings?.hasPin && (
            <Button
              variant="secondary"
              onClick={() =>
                actions.setLockedFolderPin.mutate(
                  { currentPassword: curPw, clearPin: true },
                  {
                    onSuccess: () => {
                      setCurPw("");
                      setPinMsg("PIN removed.");
                    },
                    onError: (err) => setPinMsg(err instanceof Error ? err.message : String(err)),
                  },
                )
              }
            >
              Remove PIN
            </Button>
          )}
          {pinMsg && <span className="text-xs text-text-secondary">{pinMsg}</span>}
        </div>
      </section>

      {/* 3. Admin Photo Console */}
      {isAdmin && (
        <>
          {/* G-09: Enhanced Photo Job Queue Manager (Pause/Resume, Concurrency, Failures) */}
          <section className="rounded-2xl border border-border bg-surface-raised p-5">
            <h2 className="mb-3 type-headline font-semibold">Admin: Photo Job Queues</h2>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              {mergedQueueNames.map((name) => {
                const stat = jobStatsByName.get(name);
                const live = queueByName.get(name);
                const conc = queueConcDraft[name] ?? live?.concurrency ?? 2;
                const failures = live?.recentFailures ?? [];
                const isExpanded = expandedQueue === name;
                return (
                  <div
                    key={name}
                    className={`flex flex-col justify-between gap-2.5 rounded-xl border p-3 ${
                      live?.paused ? "border-amber-500/50 bg-amber-500/5" : "border-border bg-surface"
                    }`}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div>
                        <div className="flex items-center gap-2 text-sm font-semibold capitalize">
                          <span>{name.replaceAll("_", " ")}</span>
                          {live?.paused && (
                            <span className="rounded bg-amber-500/20 px-1.5 py-0.5 text-[10px] font-semibold text-amber-300">
                              PAUSED
                            </span>
                          )}
                        </div>
                        <div className="mt-0.5 flex flex-wrap gap-x-2 text-[11px] text-text-secondary">
                          {stat && <span>Missing: {stat.missingCount}/{stat.totalAssets}</span>}
                          {live && (
                            <>
                              <span>Wait: {live.waiting}</span>
                              <span>Active: {live.active}</span>
                              <span>Done: {live.completed}</span>
                              <span className={live.failed > 0 ? "font-semibold text-danger" : ""}>
                                Failed: {live.failed}
                              </span>
                            </>
                          )}
                        </div>
                      </div>
                      <div className="flex items-center gap-1 text-[11px]">
                        <span className="text-text-tertiary">Conc:</span>
                        <input
                          type="number"
                          min={1}
                          max={16}
                          value={conc}
                          onChange={(e) =>
                            setQueueConcDraft((p) => ({
                              ...p,
                              [name]: Math.max(1, Math.min(16, Number(e.target.value) || 1)),
                            }))
                          }
                          onBlur={() =>
                            actions.updatePhotoQueue.mutate({
                              name,
                              concurrency: conc,
                            })
                          }
                          className="w-12 rounded-lg border border-border bg-background px-1.5 py-0.5 text-center font-mono"
                        />
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5">
                      <button
                        type="button"
                        disabled={live?.paused}
                        onClick={() => actions.runPhotoJob.mutate({ jobKind: name, all: false })}
                        className="rounded-lg bg-accent px-2.5 py-1 text-xs font-medium text-white disabled:opacity-40"
                      >
                        Run Missing
                      </button>
                      <button
                        type="button"
                        disabled={live?.paused}
                        onClick={() => actions.runPhotoJob.mutate({ jobKind: name, all: true })}
                        className="rounded-lg bg-fill px-2.5 py-1 text-xs font-medium disabled:opacity-40"
                      >
                        Run All
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          actions.updatePhotoQueue.mutate({
                            name,
                            setPaused: true,
                            paused: !(live?.paused ?? false),
                          })
                        }
                        className="rounded-lg bg-fill px-2.5 py-1 text-xs font-medium"
                      >
                        {live?.paused ? "Resume" : "Pause"}
                      </button>
                      {(live?.failed ?? 0) > 0 && (
                        <>
                          <button
                            type="button"
                            onClick={() => setExpandedQueue(isExpanded ? null : name)}
                            className="rounded-lg bg-danger/15 px-2 py-1 text-xs text-danger"
                          >
                            {isExpanded ? "Hide Errors" : `Errors (${failures.length})`}
                          </button>
                          <button
                            type="button"
                            onClick={() => actions.emptyPhotoQueue.mutate(name)}
                            className="rounded-lg bg-fill px-2 py-1 text-xs text-text-secondary"
                          >
                            Clear Failed
                          </button>
                        </>
                      )}
                    </div>

                    {isExpanded && failures.length > 0 && (
                      <div className="max-h-32 overflow-y-auto rounded-lg border border-border bg-background p-2 text-[11px]">
                        {failures.map((f) => (
                          <div key={f.id} className="border-b border-border/50 py-1 last:border-0">
                            <span className="font-mono text-text-tertiary">{f.itemId ? f.itemId.slice(0, 8) : "job"}</span>{" "}
                            <span className="text-danger">{f.errorMessage}</span>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          </section>

          {/* G-08: System Configuration (Image, Video Transcoding, ML Models, Retention & Map Tiles) */}
          <section className="rounded-2xl border border-border bg-surface-raised p-5">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="type-headline font-semibold">Admin: Photo System Configuration</h2>
                <p className="text-xs text-text-secondary">
                  Server-wide image derivation, adaptive HLS video transcoding, ML model selection & thresholds, trash retention, and map tile URLs.
                </p>
              </div>
              <Button
                disabled={actions.updatePhotoSystemConfig.isPending}
                onClick={() =>
                  actions.updatePhotoSystemConfig.mutate(sysCfg, {
                    onSuccess: () => setSysCfgMsg("System configuration saved and synced to ML plugin."),
                    onError: (err) => setSysCfgMsg(err instanceof Error ? err.message : String(err)),
                  })
                }
              >
                Save System Config
              </Button>
            </div>
            {sysCfgMsg && <div className="mb-3 text-xs text-emerald-400">{sysCfgMsg}</div>}

            <div className="grid grid-cols-1 gap-4 text-xs md:grid-cols-2">
              {/* Image Processing */}
              <div className="flex flex-col gap-2 rounded-xl border border-border bg-surface p-3.5">
                <div className="font-semibold">Image Derivation & RAW</div>
                <div className="grid grid-cols-2 gap-2">
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Thumbnail Size (px)
                    <input
                      type="number"
                      min={128}
                      max={1024}
                      value={sysCfg.thumbnailSize}
                      onChange={(e) => setSysCfg((c) => ({ ...c, thumbnailSize: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Preview Size (px)
                    <input
                      type="number"
                      min={640}
                      max={4096}
                      value={sysCfg.previewSize}
                      onChange={(e) => setSysCfg((c) => ({ ...c, previewSize: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Fullsize Max Size (0 = uncapped)
                    <input
                      type="number"
                      min={0}
                      max={8192}
                      value={sysCfg.fullsizeSize}
                      onChange={(e) => setSysCfg((c) => ({ ...c, fullsizeSize: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    JPEG/WebP Quality (1–100)
                    <input
                      type="number"
                      min={50}
                      max={100}
                      value={sysCfg.imageQuality}
                      onChange={(e) => setSysCfg((c) => ({ ...c, imageQuality: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Trash Retention (days)
                    <input
                      type="number"
                      min={1}
                      max={365}
                      value={sysCfg.trashRetentionDays}
                      onChange={(e) => setSysCfg((c) => ({ ...c, trashRetentionDays: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                </div>
                <label className="mt-1 flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={sysCfg.extractRawEmbed}
                    onChange={(e) => setSysCfg((c) => ({ ...c, extractRawEmbed: e.target.checked }))}
                  />
                  <span>Extract embedded JPEG previews from Camera RAW files</span>
                </label>
              </div>

              {/* Video Transcoding (G-01 HLS) */}
              <div className="flex flex-col gap-2 rounded-xl border border-border bg-surface p-3.5">
                <div className="font-semibold">Video Transcoding (Adaptive HLS)</div>
                <div className="grid grid-cols-2 gap-2">
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Codec
                    <select
                      value={sysCfg.videoCodec}
                      onChange={(e) => setSysCfg((c) => ({ ...c, videoCodec: e.target.value }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    >
                      <option value="h264">H.264 (Maximum Compatibility)</option>
                      <option value="hevc">HEVC / H.265</option>
                    </select>
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Max Resolution (p)
                    <select
                      value={sysCfg.videoMaxResolution}
                      onChange={(e) => setSysCfg((c) => ({ ...c, videoMaxResolution: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    >
                      <option value={720}>720p</option>
                      <option value={1080}>1080p</option>
                      <option value={2160}>4K (2160p)</option>
                    </select>
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    CRF Quality (16–32)
                    <input
                      type="number"
                      min={16}
                      max={32}
                      value={sysCfg.videoCrf}
                      onChange={(e) => setSysCfg((c) => ({ ...c, videoCrf: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    HDR Tone Mapping
                    <select
                      value={sysCfg.videoToneMapping === "disabled" ? "none" : sysCfg.videoToneMapping}
                      onChange={(e) => setSysCfg((c) => ({ ...c, videoToneMapping: e.target.value }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    >
                      <option value="hable">Hable</option>
                      <option value="mobius">Mobius</option>
                      <option value="reinhard">Reinhard</option>
                      <option value="none">Disabled</option>
                    </select>
                  </label>
                </div>
                <label className="mt-1 flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={sysCfg.videoHwaccel}
                    onChange={(e) => setSysCfg((c) => ({ ...c, videoHwaccel: e.target.checked }))}
                  />
                  <span>Enable Hardware Acceleration (VideoToolbox / VAAPI / NVENC)</span>
                </label>
              </div>

              {/* Machine Learning (G-13) */}
              <div className="flex flex-col gap-2 rounded-xl border border-border bg-surface p-3.5">
                <div className="font-semibold">Machine Learning (photo-analysis plugin)</div>
                <div className="grid grid-cols-2 gap-2">
                  <label className="flex flex-col gap-1 text-text-secondary">
                    CLIP / SigLIP Model
                    <select
                      value={sysCfg.mlClipModel}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlClipModel: e.target.value }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    >
                      <option value="siglip2-base">ViT-B-16-SigLIP2-256 (Fast, Multilingual)</option>
                      <option value="ViT-SO400M-16-SigLIP2-384">ViT-SO400M-16-SigLIP2-384 (High Accuracy)</option>
                      <option value="XLM-Roberta-Large-Vit-B-16Plus">XLM-Roberta-Large-Vit-B-16Plus</option>
                      <option value="nllb-clip-base-siglip">nllb-clip-base-siglip (200 Languages)</option>
                    </select>
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Face Recognition Model
                    <select
                      value={sysCfg.mlFaceModel}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlFaceModel: e.target.value }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    >
                      <option value="buffalo_l">InsightFace buffalo_l</option>
                      <option value="buffalo_s">InsightFace buffalo_s (Lightweight)</option>
                      <option value="antelopev2">InsightFace antelopev2 (High Precision)</option>
                    </select>
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    OCR Model
                    <select
                      value={sysCfg.mlOcrModel}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlOcrModel: e.target.value }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    >
                      <option value="pp-ocrv5-mobile">PP-OCRv5 Mobile (Fast)</option>
                      <option value="pp-ocrv5-server">PP-OCRv5 Server (High Accuracy)</option>
                    </select>
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Min Face Score ({sysCfg.mlMinFaceScore})
                    <input
                      type="number"
                      step={0.05}
                      min={0.3}
                      max={0.99}
                      value={sysCfg.mlMinFaceScore}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlMinFaceScore: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Max Face Distance ({sysCfg.mlMaxFaceDistance})
                    <input
                      type="number"
                      step={0.05}
                      min={0.1}
                      max={1.0}
                      value={sysCfg.mlMaxFaceDistance}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlMaxFaceDistance: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Default Min Faces ({sysCfg.mlDefaultMinFaces})
                    <input
                      type="number"
                      step={1}
                      min={1}
                      max={50}
                      value={sysCfg.mlDefaultMinFaces}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlDefaultMinFaces: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    CLIP Min Score ({sysCfg.mlClipMinScore})
                    <input
                      type="number"
                      step={0.01}
                      min={0.05}
                      max={0.95}
                      value={sysCfg.mlClipMinScore}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlClipMinScore: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    Model Unload TTL (sec, 0 = keep loaded)
                    <input
                      type="number"
                      min={0}
                      max={86400}
                      value={sysCfg.mlModelTtlSeconds}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlModelTtlSeconds: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-text-secondary">
                    OCR Max Resolution (px)
                    <input
                      type="number"
                      min={320}
                      max={4096}
                      value={sysCfg.mlOcrMaxResolution}
                      onChange={(e) => setSysCfg((c) => ({ ...c, mlOcrMaxResolution: Number(e.target.value) }))}
                      className="rounded-lg border border-border bg-background px-2 py-1 text-on-background"
                    />
                  </label>
                </div>
                <label className="mt-1 flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={sysCfg.mlPreferHardwareEp}
                    onChange={(e) => setSysCfg((c) => ({ ...c, mlPreferHardwareEp: e.target.checked }))}
                  />
                  <span>Prefer Hardware ONNX Execution Provider (CoreML / CUDA / OpenVINO)</span>
                </label>
              </div>

              {/* Map Tiles & Default Storage Template */}
              <div className="flex flex-col gap-2 rounded-xl border border-border bg-surface p-3.5">
                <div className="font-semibold">Map Tiles & Default Template</div>
                <label className="flex flex-col gap-1 text-text-secondary">
                  Map Light Tile URL (leave blank for built-in CARTO Positron)
                  <input
                    type="url"
                    value={sysCfg.mapLightTileUrl}
                    onChange={(e) => setSysCfg((c) => ({ ...c, mapLightTileUrl: e.target.value }))}
                    placeholder="https://tiles.example.com/light/{z}/{x}/{y}.png"
                    className="rounded-lg border border-border bg-background px-2 py-1 font-mono text-on-background"
                  />
                </label>
                <label className="flex flex-col gap-1 text-text-secondary">
                  Map Dark Tile URL (leave blank for built-in CARTO Dark Matter)
                  <input
                    type="url"
                    value={sysCfg.mapDarkTileUrl}
                    onChange={(e) => setSysCfg((c) => ({ ...c, mapDarkTileUrl: e.target.value }))}
                    placeholder="https://tiles.example.com/dark/{z}/{x}/{y}.png"
                    className="rounded-lg border border-border bg-background px-2 py-1 font-mono text-on-background"
                  />
                </label>
                <label className="flex flex-col gap-1 text-text-secondary">
                  Default Storage Template
                  <input
                    type="text"
                    value={sysCfg.defaultStorageTemplate}
                    onChange={(e) => setSysCfg((c) => ({ ...c, defaultStorageTemplate: e.target.value }))}
                    className="rounded-lg border border-border bg-background px-2 py-1 font-mono text-on-background"
                  />
                </label>
              </div>
            </div>
          </section>

          {/* G-10: Library Exclusion Patterns & Path Validation */}
          {allPhotoLibs.length > 0 && (
            <section className="rounded-2xl border border-border bg-surface-raised p-5">
              <h2 className="mb-2 type-headline font-semibold">Admin: Library Exclusion Patterns & Path Validation</h2>
              <p className="mb-3 text-xs text-text-secondary">
                Ignore Synology <code>@eaDir</code>, <code>#recycle</code>, RAW sidecars, or custom glob patterns during reconciliation scans (one pattern per line).
              </p>
              <div className="mb-3 flex flex-wrap items-center gap-2 text-xs">
                <span className="text-text-secondary">Library:</span>
                <select
                  value={activeExclLib?.id ?? ""}
                  onChange={(e) => {
                    const id = e.target.value;
                    setExclLibId(id);
                    const lib = allPhotoLibs.find((l) => l.id === id);
                    setExclDraft((lib?.exclusionPatterns ?? []).join("\n"));
                    setPathResults(null);
                    setExclMsg("");
                  }}
                  className="rounded-xl border border-border bg-surface px-2.5 py-1.5"
                >
                  {allPhotoLibs.map((l) => (
                    <option key={l.id} value={l.id}>
                      {l.name} ({l.paths.join(", ")})
                    </option>
                  ))}
                </select>
              </div>
              <textarea
                rows={4}
                value={exclDraft}
                onChange={(e) => setExclDraft(e.target.value)}
                placeholder={"**/@eaDir/**\n**/#recycle/**\n**/*.tmp"}
                className="w-full rounded-xl border border-border bg-surface p-3 font-mono text-xs outline-none focus:border-accent"
              />
              <div className="mt-3 flex flex-wrap items-center gap-2">
                {activeExclLib && (
                  <>
                    <Button
                      variant="secondary"
                      disabled={actions.validatePhotoLibraryPaths.isPending}
                      onClick={() => {
                        const patterns = exclDraft
                          .split(/[\n,]/)
                          .map((s) => s.trim())
                          .filter(Boolean);
                        actions.validatePhotoLibraryPaths.mutate(
                          { paths: activeExclLib.paths, exclusionPatterns: patterns },
                          {
                            onSuccess: (r) =>
                              setPathResults({ results: r.results, invalidPatterns: r.invalidPatterns }),
                          },
                        );
                      }}
                    >
                      Validate Paths & Patterns
                    </Button>
                    <Button
                      disabled={libActions.update.isPending}
                      onClick={() => {
                        const patterns = exclDraft
                          .split(/[\n,]/)
                          .map((s) => s.trim())
                          .filter(Boolean);
                        // P2-01: Saving an empty box passes [""] sentinel to explicitly disable default ignores.
                        const toSave = patterns.length > 0 ? patterns : [""];
                        libActions.update.mutate(
                          {
                            id: activeExclLib.id,
                            spec: create(LibrarySpecSchema, {
                              name: activeExclLib.name,
                              kind: activeExclLib.kind,
                              paths: activeExclLib.paths,
                              managedUpload: activeExclLib.managedUpload,
                              ownerUserId: activeExclLib.ownerUserId,
                              storageTemplate: activeExclLib.storageTemplate,
                              exclusionPatterns: toSave,
                            }),
                          },
                          {
                            onSuccess: () =>
                              setExclMsg(
                                patterns.length > 0
                                  ? `Saved ${patterns.length} exclusion pattern(s) to "${activeExclLib.name}".`
                                  : `Cleared all exclusion patterns (including defaults) on "${activeExclLib.name}".`,
                              ),
                          },
                        );
                      }}
                    >
                      Save Exclusion Patterns
                    </Button>
                  </>
                )}
                {exclMsg && <span className="text-xs text-emerald-400">{exclMsg}</span>}
              </div>
              {pathResults && (
                <div className="mt-3 flex flex-col gap-1.5 rounded-xl border border-border bg-surface p-3 text-xs">
                  {pathResults.results.map((r) => (
                    <div key={r.path} className="flex items-center justify-between gap-2">
                      <span className="font-mono">{r.path}</span>
                      <span className={r.valid ? "text-emerald-400" : "text-danger"}>
                        {r.valid ? `OK (${r.sampleFiles} sample file(s))` : r.message}
                      </span>
                    </div>
                  ))}
                  {pathResults.invalidPatterns.length > 0 && (
                    <div className="text-danger">
                      Invalid patterns: {pathResults.invalidPatterns.join(", ")}
                    </div>
                  )}
                </div>
              )}
            </section>
          )}

          {/* Storage Template Builder & Migration (P1-05) */}
          <section className="rounded-2xl border border-border bg-surface-raised p-5">
            <h2 className="mb-2 type-headline font-semibold">Admin: Storage Template Builder & Migration</h2>
            {managedPhotoLibs.length > 0 && (
              <div className="mb-3 flex flex-wrap items-center gap-2 text-xs">
                <span className="text-text-secondary">Target managed library:</span>
                <select
                  value={activeManagedLib?.id ?? ""}
                  onChange={(e) => {
                    const id = e.target.value;
                    setSelectedLibId(id);
                    const lib = managedPhotoLibs.find((l) => l.id === id);
                    if (lib?.storageTemplate) setTemplateDraft(lib.storageTemplate);
                  }}
                  className="rounded-xl border border-border bg-surface px-2.5 py-1.5"
                >
                  {managedPhotoLibs.map((l) => (
                    <option key={l.id} value={l.id}>
                      {l.name} ({l.storageTemplate || "default"})
                    </option>
                  ))}
                </select>
              </div>
            )}
            <div className="mb-2 flex flex-wrap gap-1.5">
              {TEMPLATE_TOKENS.map((tok) => (
                <button
                  key={tok}
                  type="button"
                  onClick={() => setTemplateDraft((cur) => `${cur}${cur.endsWith("/") ? "" : "/"}${tok}`)}
                  className="rounded-lg border border-border bg-surface px-2 py-0.5 font-mono text-xs hover:border-accent"
                >
                  {tok}
                </button>
              ))}
            </div>
            <div className="flex flex-wrap gap-2">
              <input
                value={templateDraft}
                onChange={(e) => setTemplateDraft(e.target.value)}
                className="min-w-0 flex-1 rounded-xl border border-border bg-surface px-3 py-1.5 font-mono text-sm"
              />
              <Button
                variant="secondary"
                onClick={() =>
                  actions.previewStorageTemplate.mutate(
                    { template: templateDraft, storageLabel: storageLabel || "alice", albumName: "Japan 2026" },
                    {
                      onSuccess: (r) => {
                        setPreviewPath(r.valid ? r.renderedPath : "");
                        setPreviewErr(r.valid ? "" : r.errorMessage);
                      },
                    },
                  )
                }
              >
                Preview
              </Button>
              {activeManagedLib && (
                <Button
                  variant="secondary"
                  disabled={libActions.update.isPending}
                  onClick={() =>
                    libActions.update.mutate(
                      {
                        id: activeManagedLib.id,
                        spec: create(LibrarySpecSchema, {
                          name: activeManagedLib.name,
                          kind: activeManagedLib.kind,
                          paths: activeManagedLib.paths,
                          managedUpload: activeManagedLib.managedUpload,
                          ownerUserId: activeManagedLib.ownerUserId,
                          storageTemplate: templateDraft.trim(),
                          exclusionPatterns: activeManagedLib.exclusionPatterns,
                        }),
                      },
                      { onSuccess: () => setMigResult(`Saved template "${templateDraft.trim()}" to ${activeManagedLib.name}`) },
                    )
                  }
                >
                  Save Template
                </Button>
              )}
              <Button
                variant="secondary"
                onClick={() =>
                  actions.runStorageTemplateMigration.mutate(
                    { libraryId: activeManagedLib?.id, dryRun: true },
                    { onSuccess: (r) => setMigResult(`Dry run: ${r.scanned} scanned, ${r.moved} would move, ${r.failed} errors`) },
                  )
                }
              >
                Dry Run Migration
              </Button>
              <Button
                onClick={() =>
                  actions.runStorageTemplateMigration.mutate(
                    { libraryId: activeManagedLib?.id, dryRun: false },
                    { onSuccess: (r) => setMigResult(`Migrated ${r.moved}/${r.scanned} assets (${r.failed} failed)`) },
                  )
                }
              >
                Run Migration
              </Button>
            </div>
            {previewPath && (
              <div className="mt-2 rounded-lg bg-surface px-3 py-1.5 font-mono text-xs text-emerald-400">
                Preview: {previewPath}
              </div>
            )}
            {previewErr && <div className="mt-2 text-xs text-danger">{previewErr}</div>}
            {migResult && <div className="mt-2 text-xs text-text-secondary">{migResult}</div>}
          </section>

          {/* Storage Integrity & Orphan Repair */}
          <section className="rounded-2xl border border-border bg-surface-raised p-5">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="type-headline font-semibold">Admin: Storage Integrity & Repair</h2>
                <p className="text-xs text-text-secondary">
                  Untracked: {integrityQuery.data?.untrackedTotal ?? 0} · Missing: {integrityQuery.data?.missingTotal ?? 0} · Checksum Mismatch: {integrityQuery.data?.mismatchTotal ?? 0}
                </p>
              </div>
              <div className="flex flex-wrap gap-2">
                <Button
                  onClick={() => actions.runIntegrityCheck.mutate({ kind: "all" })}
                  disabled={actions.runIntegrityCheck.isPending}
                >
                  Scan Now
                </Button>
                <Button
                  variant="secondary"
                  disabled={csvBusy}
                  onClick={() => void downloadIntegrityCsv()}
                >
                  {csvBusy ? "Exporting…" : "Export CSV"}
                </Button>
              </div>
            </div>
            <div className="mb-3 flex gap-1.5">
              {[
                ["", "All"],
                ["untracked", "Untracked"],
                ["missing", "Missing"],
                ["checksum_mismatch", "Checksum Mismatch"],
              ].map(([k, lbl]) => (
                <button
                  key={k || "all"}
                  type="button"
                  onClick={() => setIntegrityKind(k!)}
                  className={`rounded-lg px-2.5 py-1 text-xs font-medium ${integrityKind === k ? "bg-accent text-white" : "bg-fill"}`}
                >
                  {lbl}
                </button>
              ))}
            </div>
            {(integrityQuery.data?.reports?.length ?? 0) === 0 ? (
              <p className="text-xs text-text-secondary">No unresolved integrity issues.</p>
            ) : (
              <div className="flex max-h-72 flex-col gap-1.5 overflow-y-auto">
                {integrityQuery.data!.reports.map((rep) => (
                  <div
                    key={rep.id}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-surface px-3 py-2 text-xs"
                  >
                    <div className="min-w-0 flex-1">
                      <span className="mr-2 rounded bg-amber-500/20 px-1.5 py-0.5 font-semibold text-amber-300">
                        {rep.kind}
                      </span>
                      <span className="break-all font-mono">{rep.path}</span>
                    </div>
                    <div className="flex gap-1.5">
                      {rep.kind === "untracked" && (
                        <button
                          type="button"
                          onClick={() => actions.resolveIntegrityReport.mutate({ reportId: rep.id, action: "delete_file" })}
                          className="rounded-lg bg-danger/20 px-2 py-1 text-danger"
                        >
                          Delete File
                        </button>
                      )}
                      {rep.itemId && (
                        <button
                          type="button"
                          onClick={() => actions.resolveIntegrityReport.mutate({ reportId: rep.id, action: "trash_asset" })}
                          className="rounded-lg bg-danger/20 px-2 py-1 text-danger"
                        >
                          Trash Asset
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => actions.resolveIntegrityReport.mutate({ reportId: rep.id, action: "ignore" })}
                        className="rounded-lg bg-fill px-2 py-1"
                      >
                        Ignore
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>

          {/* Per-User Quotas */}
          <section className="rounded-2xl border border-border bg-surface-raised p-5">
            <h2 className="mb-3 type-headline font-semibold">Admin: Per-User Photo Quotas</h2>
            <div className="flex flex-col gap-2">
              {users.map((u) => (
                <div key={u.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-surface px-3 py-2 text-sm">
                  <span className="font-medium">{u.displayName || u.name}</span>
                  <div className="flex items-center gap-2">
                    <input
                      type="number"
                      min={0}
                      placeholder="GB (0 = unlimited)"
                      value={quotaDrafts[u.id] ?? ""}
                      onChange={(e) => setQuotaDrafts((prev) => ({ ...prev, [u.id]: e.target.value }))}
                      className="w-36 rounded-lg border border-border bg-surface-raised px-2 py-1 text-xs"
                    />
                    <button
                      type="button"
                      onClick={() => {
                        const gb = Number(quotaDrafts[u.id] ?? 0);
                        actions.adminUpdateUserPhotoQuota.mutate({
                          userId: u.id,
                          quotaBytes: BigInt(Math.max(0, Math.round(gb * 1024 * 1024 * 1024))),
                        });
                      }}
                      className="rounded-lg bg-accent px-2.5 py-1 text-xs font-medium text-white"
                    >
                      Set Quota
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </section>
        </>
      )}
    </div>
  );
}

// Per-User Photo Preferences, Locked Folder PIN Management, and Admin Photo
// Console (Job Queues, Storage Template Builder & Migration, Integrity &
// Orphan Repair + CSV Export, Per-User Storage Quota).
import {
  formatPhotoBytes,
  type ServerEntry,
  useAdminServers,
  useLibraries,
  useLibraryActions,
  usePhotoActions,
  usePhotoIntegrityReports,
  usePhotoJobStats,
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

  const allServerLibs = useLibraries();
  const managedPhotoLibs = useMemo(() => {
    const entry = allServerLibs.find((s) => s.server.id === server.id);
    return (entry?.libraries ?? []).filter(
      (l) => l.managedUpload && (l.kind === LibraryKind.PHOTOS || l.kind === LibraryKind.HOME_VIDEOS),
    );
  }, [allServerLibs, server.id]);
  const activeManagedLib = useMemo(
    () => managedPhotoLibs.find((l) => l.id === selectedLibId) ?? managedPhotoLibs[0],
    [managedPhotoLibs, selectedLibId],
  );
  const libActions = useLibraryActions(server);

  useEffect(() => {
    if (activeManagedLib && !selectedLibId) {
      setSelectedLibId(activeManagedLib.id);
      if (activeManagedLib.storageTemplate) setTemplateDraft(activeManagedLib.storageTemplate);
    }
  }, [activeManagedLib, selectedLibId]);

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
          {/* Job Queues */}
          <section className="rounded-2xl border border-border bg-surface-raised p-5">
            <h2 className="mb-3 type-headline font-semibold">Admin: Photo Job Queues</h2>
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
              {jobStats.map((q) => (
                <div key={q.name} className="flex flex-col justify-between gap-2 rounded-xl border border-border bg-surface p-3">
                  <div>
                    <div className="text-sm font-semibold capitalize">{q.name.replaceAll("_", " ")}</div>
                    <div className="text-xs text-text-secondary">
                      Total: {q.totalAssets} · Pending: {q.missingCount}
                    </div>
                  </div>
                  <div className="flex gap-1.5">
                    <button
                      type="button"
                      onClick={() => actions.runPhotoJob.mutate({ jobKind: q.name, all: false })}
                      className="rounded-lg bg-accent px-2.5 py-1 text-xs font-medium text-white"
                    >
                      Run Missing
                    </button>
                    <button
                      type="button"
                      onClick={() => actions.runPhotoJob.mutate({ jobKind: q.name, all: true })}
                      className="rounded-lg bg-fill px-2.5 py-1 text-xs font-medium"
                    >
                      Run All
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </section>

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

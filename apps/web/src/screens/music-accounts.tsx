// Per-user and family shared external music account linking
// (docs/plugins.md §8.18, docs/music.md §2.1): QR code, Device Code,
// OAuth URL, SMS, Token and Cookie / cookies.txt sign-in flows.
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  errorMessage,
  type ServerEntry,
  useLinkedAccountActions,
  useLinkedAccountLogin,
  useLinkedAccounts,
} from "@mavio/client-ts";
import {
  type AccountDiagnostic,
  type AccountLoginMethod,
  AccountLoginStepStatus,
  AccountStatus,
} from "@mavio/proto/mavio/plugin/v1/account_link_pb";
import type { LinkedAccount, LinkedAccountLoginState } from "@mavio/proto/mavio/user/v1/account_link_pb";
import { Link } from "@tanstack/react-router";
import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";

import { Confirm, Sheet } from "../controls/dialog.tsx";
import { Switch } from "../controls/inputs.tsx";
import { input } from "../controls/styles.ts";
import { locale, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { QRCodeOf } from "../qr.tsx";
import { Avatar, Button, Group, Row } from "../ui.tsx";
import { Page } from "./admin/common.tsx";

const providerBrand: Record<string, { bg: string; badge: string }> = {
  netease: { bg: "#E60026", badge: "云" },
  qq: { bg: "#31C27C", badge: "QQ" },
  youtube: { bg: "#FF0000", badge: "YT" },
  tidal: { bg: "#111111", badge: "TD" },
  spotify: { bg: "#1DB954", badge: "SP" },
  listenbrainz: { bg: "#EB743B", badge: "LB" },
};

/** External music accounts sub-page (visible to all signed-in users). */
export function MusicAccountsSection({
  server,
  admin,
  back,
}: {
  server: ServerEntry;
  admin: boolean;
  back?: ReactNode;
}) {
  const accounts = useLinkedAccounts(server, "music");
  const list = accounts.data ?? [];
  const platforms = list.filter((a) => a.provider?.supportsShared);
  const scrobblers = list.filter((a) => !a.provider?.supportsShared);

  return (
    <Page title={t("settings.musicAccounts")} message={t("settings.musicAccountsMessage")} back={back}>
      {accounts.isError && <p className="type-callout text-danger">{errorMessage(accounts.error)}</p>}
      {accounts.isSuccess && list.length === 0 && (
        <Group>
          <p className="px-4 py-4 type-callout text-text-secondary">{t("musicAccounts.empty")}</p>
        </Group>
      )}

      {platforms.length > 0 && (
        <div className="flex flex-col gap-5">
          <h3 className="px-1 type-footnote font-semibold tracking-wide text-text-secondary uppercase">
            {t("musicAccounts.platformsGroup")}
          </h3>
          {platforms.map((acct) => (
            <AccountCard
              key={`${acct.pluginId}:${acct.provider?.id ?? ""}`}
              server={server}
              account={acct}
              admin={admin}
            />
          ))}
        </div>
      )}

      {scrobblers.length > 0 && (
        <div className="flex flex-col gap-5">
          <h3 className="px-1 type-footnote font-semibold tracking-wide text-text-secondary uppercase">
            {t("musicAccounts.scrobblersGroup")}
          </h3>
          {scrobblers.map((acct) => (
            <AccountCard
              key={`${acct.pluginId}:${acct.provider?.id ?? ""}`}
              server={server}
              account={acct}
              admin={admin}
            />
          ))}
        </div>
      )}
    </Page>
  );
}

function statusMeta(acct: LinkedAccount): { label: string; tone: string } {
  switch (acct.status) {
    case AccountStatus.CONNECTED:
      return { label: t("musicAccounts.connected"), tone: "text-success" };
    case AccountStatus.EXPIRING:
      return { label: t("musicAccounts.connected"), tone: "text-warning" };
    case AccountStatus.EXPIRED:
      return { label: t("musicAccounts.expired"), tone: "text-danger" };
    case AccountStatus.ERROR:
      return { label: acct.statusMessage || t("musicAccounts.expired"), tone: "text-danger" };
    default:
      if (acct.usingSharedFallback) {
        return { label: t("musicAccounts.usingShared"), tone: "text-accent-text" };
      }
      return { label: t("musicAccounts.anonymous"), tone: "text-text-secondary" };
  }
}

function ProviderBadge({ providerId, name, avatarUrl }: { providerId: string; name: string; avatarUrl?: string }) {
  if (avatarUrl) {
    return (
      <img
        src={avatarUrl}
        alt={name}
        className="size-10 shrink-0 rounded-full object-cover bg-fill"
      />
    );
  }
  const brand = providerBrand[providerId];
  if (brand) {
    return (
      <span
        className="flex size-10 shrink-0 items-center justify-center rounded-xl text-xs font-bold tracking-tight text-white shadow-level1"
        style={{ background: brand.bg }}
      >
        {brand.badge}
      </span>
    );
  }
  return <Avatar name={name} size={40} />;
}

function AccountCard({
  server,
  account,
  admin,
}: {
  server: ServerEntry;
  account: LinkedAccount;
  admin: boolean;
}) {
  const actions = useLinkedAccountActions(server);
  const [loginTarget, setLoginTarget] = useState<{ shared: boolean } | null>(null);
  const [confirmDisconnect, setConfirmDisconnect] = useState<{ shared: boolean } | null>(null);
  const [diagnostics, setDiagnostics] = useState<AccountDiagnostic[]>(account.diagnostics);
  const [verifyMsg, setVerifyMsg] = useState<string>("");

  const provider = account.provider;
  if (!provider) return null;

  const isConnected = account.status === AccountStatus.CONNECTED || account.status === AccountStatus.EXPIRING;
  const hasPersonal = account.status !== AccountStatus.DISCONNECTED && account.status !== AccountStatus.UNSPECIFIED;
  const hasShared =
    account.sharedStatus !== AccountStatus.DISCONNECTED && account.sharedStatus !== AccountStatus.UNSPECIFIED;
  const meta = statusMeta(account);
  const profile = account.profile;
  const expDate = account.expiresAt ? timestampDate(account.expiresAt) : undefined;
  const hasEnvDiagnostics = provider.id === "youtube";
  const showVerifyBtn = hasPersonal || hasEnvDiagnostics;

  const subtitleParts = [
    profile?.subtitle,
    expDate
      ? locale.startsWith("zh")
        ? `有效期至 ${expDate.toLocaleDateString(locale)}`
        : `Expires ${expDate.toLocaleDateString(locale)}`
      : undefined,
    verifyMsg || account.statusMessage,
  ].filter(Boolean);
  const subtitle =
    subtitleParts.length > 0
      ? subtitleParts.join(" · ")
      : provider.description || (account.pluginName !== provider.name ? account.pluginName : "");

  const runVerify = (shared: boolean) => {
    setVerifyMsg("");
    actions.verify.mutate(
      { pluginId: account.pluginId, provider: provider.id, shared },
      {
        onSuccess: (updated) => {
          if (updated) {
            setDiagnostics(updated.diagnostics);
            setVerifyMsg(updated.statusMessage || "");
          }
        },
      },
    );
  };

  return (
    <Group>
      <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
        <div className="flex min-w-0 flex-1 items-center gap-3.5">
          <ProviderBadge
            providerId={provider.id}
            name={profile?.displayName || provider.name}
            avatarUrl={profile?.avatarUrl}
          />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="truncate type-headline">
                {profile?.displayName
                  ? `${provider.name} · ${profile.displayName}`
                  : account.usingSharedFallback && account.sharedProfile?.displayName
                    ? `${provider.name} · ${account.sharedProfile.displayName}`
                    : provider.name}
              </span>
              {profile?.tier && (
                <span className="rounded-full bg-accent/15 px-2 py-0.5 type-caption2 font-semibold text-accent-text">
                  {profile.tier}
                </span>
              )}
              <span className={`type-caption1 font-medium ${meta.tone}`}>{meta.label}</span>
            </div>
            {subtitle && <p className="mt-0.5 type-footnote text-text-secondary">{subtitle}</p>}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant={isConnected ? "secondary" : "primary"} onClick={() => setLoginTarget({ shared: false })}>
            {hasPersonal ? t("musicAccounts.reconnect") : t("musicAccounts.connect")}
          </Button>
          {showVerifyBtn && (
            <Button
              variant="secondary"
              disabled={actions.verify.isPending}
              onClick={() => runVerify(false)}
            >
              {actions.verify.isPending
                ? "…"
                : hasPersonal
                  ? t("musicAccounts.verify")
                  : t("musicAccounts.diagnostics")}
            </Button>
          )}
          {hasPersonal && (
            <Button
              variant="plain"
              className="text-danger"
              onClick={() => setConfirmDisconnect({ shared: false })}
            >
              {t("musicAccounts.disconnect")}
            </Button>
          )}
        </div>
      </div>

      {actions.verify.isError && (
        <p className="px-4 py-2 type-callout text-danger">{errorMessage(actions.verify.error)}</p>
      )}

      {diagnostics.length > 0 && (
        <div className="px-4 py-3 bg-surface-raised/40">
          <div className="mb-2 flex items-center justify-between gap-2">
            <p className="type-caption1 font-semibold text-text-secondary">{t("musicAccounts.diagnostics")}</p>
            {admin && (
              <Link
                to="/settings/$section"
                params={{ section: "plugins" }}
                search={{ server: server.id, plugin: account.pluginId }}
                className="type-caption1 font-medium text-accent-text hover:underline"
              >
                {t("musicAccounts.configurePlugin")} →
              </Link>
            )}
          </div>
          <div className="grid gap-1.5 sm:grid-cols-2">
            {diagnostics.map((d) => (
              <div key={d.key} className="flex items-center justify-between gap-2 rounded-lg bg-surface px-3 py-1.5 type-footnote">
                <span className="shrink-0 text-text-secondary">{d.label}</span>
                <span className={`truncate font-medium ${d.ok ? "text-success" : "text-warning"}`} title={d.value}>
                  {d.value}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}

      {admin && provider.supportsShared && (
        <>
          {hasShared ? (
            <>
              <Row
                label={t("musicAccounts.sharedFallback")}
                detail={`${account.sharedProfile?.displayName || t("musicAccounts.connected")}${account.sharedProfile?.tier ? ` (${account.sharedProfile.tier})` : ""} · ${t("musicAccounts.sharedFallbackDetail")}`}
              >
                <Switch
                  on={account.allowSharedFallback}
                  disabled={actions.setSharedFallback.isPending}
                  label={t("musicAccounts.sharedFallback")}
                  onChange={(allowSharedFallback) =>
                    actions.setSharedFallback.mutate({
                      pluginId: account.pluginId,
                      provider: provider.id,
                      allowSharedFallback,
                    })
                  }
                />
              </Row>
              <div className="flex flex-wrap items-center justify-end gap-2 px-4 py-2">
                <Button variant="secondary" onClick={() => setLoginTarget({ shared: true })}>
                  {t("musicAccounts.reconnect")}
                </Button>
                <Button
                  variant="plain"
                  className="text-danger"
                  onClick={() => setConfirmDisconnect({ shared: true })}
                >
                  {t("musicAccounts.disconnectShared")}
                </Button>
              </div>
            </>
          ) : (
            <div className="flex items-center justify-between gap-4 px-4 py-2.5">
              <span className="min-w-0 flex-1 type-footnote text-text-secondary">
                {t("musicAccounts.sharedTitle")} · {t("musicAccounts.sharedFallbackDetail")}
              </span>
              <Button variant="secondary" className="shrink-0" onClick={() => setLoginTarget({ shared: true })}>
                {t("musicAccounts.connectShared")}
              </Button>
            </div>
          )}
        </>
      )}

      {loginTarget && (
        <AccountLoginSheet
          server={server}
          pluginId={account.pluginId}
          providerId={provider.id}
          providerName={provider.name}
          methods={provider.methods}
          shared={loginTarget.shared}
          admin={admin}
          onClose={() => setLoginTarget(null)}
        />
      )}

      {confirmDisconnect && (
        <Confirm
          title={confirmDisconnect.shared ? t("musicAccounts.disconnectShared") : t("musicAccounts.disconnect")}
          message={provider.name}
          action={t("musicAccounts.disconnect")}
          busy={actions.disconnect.isPending}
          onCancel={() => setConfirmDisconnect(null)}
          onConfirm={() =>
            actions.disconnect.mutate(
              { pluginId: account.pluginId, provider: provider.id, shared: confirmDisconnect.shared },
              { onSuccess: () => setConfirmDisconnect(null) },
            )
          }
        />
      )}
    </Group>
  );
}

const browserChoices: { id: string; label: string; accent: string }[] = [
  { id: "chrome", label: "Chrome", accent: "#4285F4" },
  { id: "safari", label: "Safari", accent: "#0FB5EE" },
  { id: "edge", label: "Edge", accent: "#0078D4" },
  { id: "brave", label: "Brave", accent: "#FB542B" },
  { id: "firefox", label: "Firefox", accent: "#FF7139" },
  { id: "vivaldi", label: "Vivaldi", accent: "#EF3939" },
];

/** Interactive sign-in modal supporting QR code, Device Code, OAuth URL, SMS, Token and Cookie import. */
export function AccountLoginSheet({
  server,
  pluginId,
  providerId,
  providerName,
  methods,
  shared,
  admin,
  onClose,
}: {
  server: ServerEntry;
  pluginId: string;
  providerId: string;
  providerName: string;
  methods: AccountLoginMethod[];
  shared: boolean;
  admin?: boolean;
  onClose: () => void;
}) {
  const actions = useLinkedAccountActions(server);
  const primaryMethods = useMemo(() => methods.filter((m) => !m.advanced), [methods]);
  const advancedMethods = useMemo(() => methods.filter((m) => m.advanced), [methods]);
  const defaultMethod = primaryMethods[0] ?? methods[0];

  const [activeMethod, setActiveMethod] = useState<string>(defaultMethod?.id ?? "");
  const [session, setSession] = useState<{ loginId: string; initial?: LinkedAccountLoginState }>();
  const [promptVal, setPromptVal] = useState("");
  const [importingBrowser, setImportingBrowser] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const { login, error: streamError } = useLinkedAccountLogin(server, session?.loginId, session?.initial);
  const current = login ?? session?.initial;
  const status = current?.status;
  const starting = actions.startLogin.isPending;
  const running =
    starting ||
    (!!session?.loginId &&
      status !== AccountLoginStepStatus.SUCCEEDED &&
      status !== AccountLoginStepStatus.FAILED &&
      status !== AccountLoginStepStatus.EXPIRED &&
      !streamError);

  const startMethod = (methodId: string) => {
    if (session?.loginId && !starting) {
      actions.cancelLogin.mutate(session.loginId);
    }
    setActiveMethod(methodId);
    setPromptVal("");
    setImportingBrowser(null);
    setSession(undefined);
    actions.startLogin.reset();
    actions.answerLogin.reset();
    actions.startLogin.mutate(
      { pluginId, provider: providerId, method: methodId, shared },
      {
        onSuccess: (res) => {
          setSession({ loginId: res.loginId, initial: res.state });
        },
      },
    );
  };

  useEffect(() => {
    if (defaultMethod?.id) {
      startMethod(defaultMethod.id);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const close = () => {
    if (session?.loginId && running) {
      actions.cancelLogin.mutate(session.loginId);
    }
    onClose();
  };

  const pngDataUrl = useMemo(() => {
    const bytes = current?.qr?.imagePng;
    if (!bytes || bytes.length === 0) return "";
    let bin = "";
    for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]!);
    return `data:image/png;base64,${btoa(bin)}`;
  }, [current?.qr?.imagePng]);

  const submitPromptValue = (value: string, browserId?: string) => {
    if (!session?.loginId || !current?.prompt) return;
    setImportingBrowser(browserId ?? null);
    actions.answerLogin.mutate(
      { loginId: session.loginId, promptId: current.prompt.id, value },
      {
        onSuccess: (res) => {
          setPromptVal("");
          setImportingBrowser(null);
          if (res.state) {
            setSession({ loginId: session.loginId, initial: res.state });
          }
        },
        onError: () => {
          setImportingBrowser(null);
        },
      },
    );
  };

  const submitPrompt = () => submitPromptValue(promptVal);

  const loadFile = (file: File | undefined) => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") setPromptVal(reader.result);
    };
    reader.readAsText(file);
  };

  const title = shared ? `${providerName} · ${t("musicAccounts.sharedTitle")}` : providerName;
  const hasError = status === AccountLoginStepStatus.FAILED || !!actions.startLogin.error || !!streamError;

  return (
    <Sheet title={title} onClose={close}>
      <div className="flex flex-col gap-4">
        {primaryMethods.length > 1 && (
          <div className="flex flex-wrap gap-1.5 rounded-[10px] bg-fill p-1">
            {primaryMethods.map((m) => (
              <button
                key={m.id}
                type="button"
                onClick={() => startMethod(m.id)}
                className={`flex-1 rounded-[8px] px-3 py-1.5 type-callout font-semibold transition-colors ${
                  activeMethod === m.id
                    ? "bg-surface-overlay text-on-background shadow-level1"
                    : "text-text-secondary hover:text-on-background"
                }`}
              >
                {m.name}
              </button>
            ))}
          </div>
        )}

        <div className="flex flex-col divide-y divide-border overflow-hidden rounded-[14px] bg-surface">
          {starting && (
            <div className="flex flex-col items-center gap-2 px-4 py-10 text-center">
              <div className="size-6 animate-spin rounded-full border-2 border-accent border-t-transparent" />
              <p className="type-callout text-text-secondary">{t("musicAccounts.loadingLogin")}</p>
            </div>
          )}

          {/* QR Code View */}
          {!starting && current?.qr && status !== AccountLoginStepStatus.SUCCEEDED && (
            <div className="flex flex-col items-center gap-3 px-4 py-5 text-center">
              <div className="relative rounded-[16px] bg-white p-3 shadow-level1">
                {pngDataUrl ? (
                  <img src={pngDataUrl} alt="QR Code" className="block size-48 object-contain" />
                ) : current.qr.content ? (
                  <QRCodeOf text={current.qr.content} className="block size-48" />
                ) : null}
                {status === AccountLoginStepStatus.EXPIRED && (
                  <div className="absolute inset-0 flex items-center justify-center rounded-[16px] bg-black/70">
                    <Button onClick={() => startMethod(activeMethod)}>{t("musicAccounts.refreshQr")}</Button>
                  </div>
                )}
              </div>

              {status === AccountLoginStepStatus.SCANNED && (
                <div className="flex items-center gap-2 rounded-full bg-accent/15 px-3 py-1.5">
                  {current.scannedProfile?.avatarUrl && (
                    <img
                      src={current.scannedProfile.avatarUrl}
                      alt=""
                      className="size-6 rounded-full object-cover"
                    />
                  )}
                  <span className="type-callout font-medium text-accent-text">
                    {current.scannedProfile?.displayName
                      ? `${current.scannedProfile.displayName} · ${t("musicAccounts.scannedConfirm")}`
                      : t("musicAccounts.scannedConfirm")}
                  </span>
                </div>
              )}

              {current.qr.hint && <p className="type-callout text-text-secondary">{current.qr.hint}</p>}
            </div>
          )}

          {/* Device Code View (YouTube TV OAuth) */}
          {!starting && current?.deviceCode && status !== AccountLoginStepStatus.SUCCEEDED && (
            <div className="flex flex-col items-center gap-3 px-4 py-5 text-center">
              <p className="type-callout text-text-secondary">{t("ai.enterCode")}</p>
              <div className="flex items-center gap-2">
                <code className="rounded-lg bg-surface-raised px-4 py-2 font-mono type-title2 tracking-widest select-all">
                  {current.deviceCode.userCode}
                </code>
                <Button
                  variant="secondary"
                  onClick={() => {
                    void navigator.clipboard?.writeText(current.deviceCode?.userCode ?? "").then(
                      () => setCopied(true),
                      () => {},
                    );
                  }}
                >
                  <Icon name={copied ? "check" : "copy"} size={16} />
                </Button>
              </div>
              {current.deviceCode.qrContent && (
                <div className="rounded-[14px] bg-white p-2.5 shadow-level1">
                  <QRCodeOf text={current.deviceCode.qrContent} className="block size-36" />
                </div>
              )}
              <a
                href={current.deviceCode.verificationUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-9 items-center rounded-md bg-accent px-4 type-headline text-white transition hover:opacity-90"
              >
                {t("ai.openPage")}
              </a>
              <span className="type-footnote text-text-secondary">{current.deviceCode.verificationUrl}</span>
            </div>
          )}

          {/* External Link View (ListenBrainz settings / OAuth) */}
          {!starting && current?.url && status !== AccountLoginStepStatus.SUCCEEDED && (
            <div className="flex flex-col gap-2.5 px-4 py-4">
              {current.url.instructions && <p className="type-callout text-text-secondary">{current.url.instructions}</p>}
              <div className="flex flex-wrap items-center gap-2">
                <a
                  href={current.url.url}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex min-h-8 items-center rounded-md bg-fill px-3.5 type-callout font-semibold text-accent-text transition hover:bg-fill-selected"
                >
                  {t("ai.openPage")} ↗
                </a>
                {admin && (providerId === "youtube" || providerId === "tidal" || providerId === "spotify") && (
                  <Link
                    to="/settings/$section"
                    params={{ section: "plugins" }}
                    search={{ server: server.id, plugin: pluginId }}
                    onClick={close}
                    className="inline-flex min-h-8 items-center rounded-md bg-fill px-3.5 type-callout font-medium text-text-secondary transition hover:bg-fill-selected hover:text-on-background"
                  >
                    {t("musicAccounts.configurePlugin")}
                  </Link>
                )}
              </div>
            </div>
          )}

          {/* Prompt View (Browser One-Click, SMS, Token, Cookie, cookies.txt) */}
          {!starting && current?.prompt && status === AccountLoginStepStatus.PROMPT && (
            <div className="flex flex-col gap-3 px-4 py-4">
              <p className="type-headline">{current.prompt.message}</p>
              {current.prompt.help && <p className="type-footnote text-text-secondary">{current.prompt.help}</p>}

              {current.prompt.id === "browser" ? (
                <>
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                    {browserChoices.map((b) => {
                      const busy = actions.answerLogin.isPending && importingBrowser === b.id;
                      return (
                        <button
                          key={b.id}
                          type="button"
                          disabled={actions.answerLogin.isPending}
                          onClick={() => submitPromptValue(b.id, b.id)}
                          className="flex min-h-11 items-center gap-2.5 rounded-[10px] bg-fill px-3 py-2 text-left transition hover:bg-fill-selected disabled:opacity-60"
                        >
                          <span
                            className="flex size-6 shrink-0 items-center justify-center rounded-full text-[11px] font-bold text-white"
                            style={{ backgroundColor: b.accent }}
                          >
                            {busy ? (
                              <span className="size-3.5 animate-spin rounded-full border-2 border-white border-t-transparent" />
                            ) : (
                              b.label.slice(0, 1)
                            )}
                          </span>
                          <span className="type-callout font-semibold text-on-background">{b.label}</span>
                        </button>
                      );
                    })}
                  </div>
                  <details className="rounded-[10px] bg-fill/60 px-3 py-2">
                    <summary className="cursor-pointer type-caption1 font-medium text-text-secondary">
                      {current.prompt.placeholder || "chrome:Profile 1"}
                    </summary>
                    <div className="mt-2 flex gap-2">
                      <input
                        type="text"
                        autoComplete="off"
                        value={promptVal}
                        placeholder={current.prompt.placeholder}
                        onChange={(e) => setPromptVal(e.target.value)}
                        onKeyDown={(e) => e.key === "Enter" && submitPrompt()}
                        className={`${input} flex-1`}
                      />
                      <Button disabled={actions.answerLogin.isPending || !promptVal.trim()} onClick={submitPrompt}>
                        {actions.answerLogin.isPending && !importingBrowser ? "…" : t("action.save")}
                      </Button>
                    </div>
                  </details>
                </>
              ) : (
                <>
                  {current.prompt.acceptFile && (
                    <div>
                      <input
                        ref={fileInputRef}
                        type="file"
                        accept={current.prompt.acceptFile}
                        className="hidden"
                        onChange={(e) => loadFile(e.target.files?.[0])}
                      />
                      <Button variant="secondary" onClick={() => fileInputRef.current?.click()}>
                        {t("musicAccounts.uploadFile")}
                      </Button>
                    </div>
                  )}
                  {current.prompt.multiline ? (
                    <textarea
                      rows={5}
                      value={promptVal}
                      placeholder={current.prompt.placeholder}
                      onChange={(e) => setPromptVal(e.target.value)}
                      className={`${input} w-full font-mono text-xs`}
                    />
                  ) : (
                    <input
                      type={current.prompt.secret ? "password" : "text"}
                      autoComplete="off"
                      value={promptVal}
                      placeholder={current.prompt.placeholder}
                      onChange={(e) => setPromptVal(e.target.value)}
                      onKeyDown={(e) => e.key === "Enter" && submitPrompt()}
                      className={`${input} w-full`}
                    />
                  )}
                  <div className="flex justify-end">
                    <Button disabled={actions.answerLogin.isPending} onClick={submitPrompt}>
                      {actions.answerLogin.isPending ? "…" : t("action.save")}
                    </Button>
                  </div>
                </>
              )}
            </div>
          )}

          {/* Status Message */}
          {!starting && current?.message && status !== AccountLoginStepStatus.FAILED && status !== AccountLoginStepStatus.SUCCEEDED && (
            <p className="px-4 py-3 text-center type-footnote text-text-secondary">{current.message}</p>
          )}

          {/* Success State */}
          {status === AccountLoginStepStatus.SUCCEEDED && (
            <div className="flex items-center gap-3 px-4 py-4">
              <ProviderBadge
                providerId={providerId}
                name={current?.connectedProfile?.displayName || providerName}
                avatarUrl={current?.connectedProfile?.avatarUrl}
              />
              <div>
                <p className="type-headline text-success">
                  {current?.connectedProfile?.displayName || t("musicAccounts.connected")}
                </p>
                <p className="type-footnote text-text-secondary">
                  {[current?.connectedProfile?.tier, current?.message].filter(Boolean).join(" · ") ||
                    t("musicAccounts.connected")}
                </p>
              </div>
            </div>
          )}

          {/* Error + Retry */}
          {hasError && (
            <div className="flex flex-col gap-3 px-4 py-4">
              <p className="type-callout break-words text-danger">
                {current?.error ||
                  (actions.startLogin.error ? errorMessage(actions.startLogin.error) : undefined) ||
                  (streamError ? errorMessage(streamError) : undefined) ||
                  t("ai.loginFailed")}
              </p>
              <div className="flex flex-wrap items-center gap-2">
                <Button variant="secondary" onClick={() => startMethod(activeMethod)}>
                  {t("musicAccounts.retry")}
                </Button>
                {activeMethod === "browser_import" &&
                  methods.some((m) => m.id === "cookies_txt") && (
                    <Button variant="secondary" onClick={() => startMethod("cookies_txt")}>
                      {methods.find((m) => m.id === "cookies_txt")?.name}
                    </Button>
                  )}
                {admin && (
                  <Link
                    to="/settings/$section"
                    params={{ section: "plugins" }}
                    search={{ server: server.id, plugin: pluginId }}
                    onClick={close}
                    className="inline-flex min-h-8 items-center rounded-md bg-fill px-3 type-callout font-medium text-accent-text hover:bg-fill-selected"
                  >
                    {t("musicAccounts.configurePlugin")}
                  </Link>
                )}
              </div>
            </div>
          )}

          {actions.answerLogin.error != null && (
            <p className="px-4 py-3 type-callout break-words text-danger">
              {errorMessage(actions.answerLogin.error)}
            </p>
          )}
        </div>

        {/* Collapsed Advanced / Manual Fallback Methods */}
        {advancedMethods.length > 0 && status !== AccountLoginStepStatus.SUCCEEDED && (
          <details className="rounded-[12px] bg-surface px-4 py-2.5">
            <summary className="cursor-pointer type-footnote font-medium text-text-secondary">
              {t("musicAccounts.advancedMethods")}
            </summary>
            <div className="mt-2.5 flex flex-wrap gap-2">
              {advancedMethods.map((m) => (
                <Button
                  key={m.id}
                  variant={activeMethod === m.id ? "primary" : "secondary"}
                  onClick={() => startMethod(m.id)}
                >
                  {m.name}
                </Button>
              ))}
            </div>
          </details>
        )}
      </div>

      <div data-form-foot className="sticky bottom-0 -mx-6 mt-auto flex justify-end gap-2 bg-surface-overlay px-6 pt-3 pb-6">
        {running ? (
          <Button variant="secondary" onClick={close}>
            {t("action.cancel")}
          </Button>
        ) : (
          <Button autoFocus onClick={onClose}>
            {t("keys.done")}
          </Button>
        )}
      </div>
    </Sheet>
  );
}

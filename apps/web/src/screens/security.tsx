// The account settings of one standalone server's sign-in: switching to
// another of its users (docs/accounts.md §4.4), and the signed-in user's
// password, passkeys, authenticator app and PIN.
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { errorMessage, type ServerEntry, serverKey, useServersStore } from "@mavio/client-ts";
import type { SwitchableUser } from "@mavio/proto/mavio/auth/v1/auth_pb";
import { UserService } from "@mavio/proto/mavio/user/v1/user_pb";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { FormFoot, Modal } from "../controls/dialog.tsx";
import { t } from "../i18n.ts";
import { input } from "../controls/styles.ts";
import { Button, Field, Group, Row } from "../ui.tsx";
import { passkeysHere } from "./sign-in.tsx";

/** The users the server's session may switch to; nothing for sessions that may not. */
export function SwitchUser({ server }: { server: ServerEntry }) {
  const servers = useServersStore();
  const queryClient = useQueryClient();
  const users = useQuery({
    queryKey: serverKey(server.id, "switchable", server.userId),
    queryFn: () => servers.switchableUsers(server),
    retry: false,
  });
  const [asking, setAsking] = useState<SwitchableUser>();
  const [pin, setPin] = useState("");
  const [error, setError] = useState<string>();
  const switchTo = useMutation({
    mutationFn: ({ user, pin }: { user: SwitchableUser; pin?: string }) => servers.switchUser(server, user.id, pin),
    onSuccess: () => {
      setAsking(undefined);
      setPin("");
      setError(undefined);
      // Everything the server answered was the previous user's.
      queryClient.removeQueries({ queryKey: serverKey(server.id) });
    },
    onError: (err) => setError(errorMessage(err)),
  });
  if (!users.data || users.data.length < 2) return null;
  return (
    <div className="flex flex-col gap-3 rounded-lg bg-surface p-4">
      <h3 className="type-headline">{t("auth.switchUser")}</h3>
      <div className="flex flex-wrap gap-2">
        {users.data.map((u) => (
          <Button
            key={u.id}
            variant={u.current ? "primary" : "secondary"}
            disabled={u.current || switchTo.isPending}
            onClick={() => {
              setError(undefined);
              if (u.hasPin) setAsking(u);
              else switchTo.mutate({ user: u });
            }}
          >
            {u.name}
            {u.current && ` · ${t("auth.current")}`}
          </Button>
        ))}
      </div>
      {asking && (
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            switchTo.mutate({ user: asking, pin });
          }}
        >
          <div className="w-40">
            <Field
              label={t("auth.enterPin", { name: asking.name })}
              type="password"
              value={pin}
              onChange={(e) => setPin(e.target.value.replace(/\D/g, "").slice(0, 4))}
              inputMode="numeric"
              autoComplete="off"
              autoFocus
            />
          </div>
          <Button type="submit" disabled={pin.length !== 4 || switchTo.isPending}>
            {t("auth.switchUser")}
          </Button>
          <Button variant="plain" onClick={() => (setAsking(undefined), setPin(""))}>
            {t("action.cancel")}
          </Button>
        </form>
      )}
      {error && <p className="type-callout text-danger">{error}</p>}
    </div>
  );
}

/** The signed-in user's password, passkeys, authenticator app and PIN on a standalone server. */
export function Security({ server }: { server: ServerEntry }) {
  const servers = useServersStore();
  const queryClient = useQueryClient();
  const key = serverKey(server.id, "currentUser", server.userId);
  const me = useQuery({
    queryKey: key,
    queryFn: async () => (await servers.client(UserService, server).getCurrentUser({})).user,
  });
  const [error, setError] = useState<string>();
  const users = servers.client(UserService, server);
  const change = useMutation({
    mutationFn: (f: () => Promise<unknown>) => f(),
    onSuccess: () => (setError(undefined), queryClient.invalidateQueries({ queryKey: key })),
    onError: (err) => setError(errorMessage(err)),
  });
  const saved = () => queryClient.invalidateQueries({ queryKey: key });
  const user = me.data;
  // Managed users have no credentials of their own.
  if (!user || user.managed) return null;

  const addPasskey = () =>
    change.mutate(async () => {
      const start = await users.startPasskeyRegistration({});
      const publicKey = PublicKeyCredential.parseCreationOptionsFromJSON(JSON.parse(start.optionsJson));
      const credential = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null;
      if (!credential) return;
      await users.finishPasskeyRegistration({
        ceremonyId: start.ceremonyId,
        name: browserName(),
        credentialJson: JSON.stringify(credential.toJSON()),
      });
    });

  return (
    <div className="flex flex-col divide-y divide-border rounded-lg bg-surface">
      {!user.authProvider && (
        <Password
          busy={change.isPending}
          save={(current, next) => users.setPassword({ userId: user.id, currentPassword: current, newPassword: next }).then(saved)}
        />
      )}
      <div className="flex flex-col gap-2 p-4">
        <div className="flex items-center">
          <h3 className="type-headline">{t("auth.passkeys")}</h3>
          {passkeysHere(server.url) && (
            <Button variant="plain" className="ml-auto text-accent-text" disabled={change.isPending} onClick={addPasskey}>
              {t("auth.addPasskey")}
            </Button>
          )}
        </div>
        {user.passkeys.length === 0 && <p className="type-callout text-text-secondary">{t("auth.noPasskeys")}</p>}
        {user.passkeys.map((p) => (
          <div key={p.id} className="flex items-center gap-3">
            <div className="min-w-0 flex-1">
              <div className="type-body">{p.name}</div>
              <div className="type-footnote text-text-secondary">
                {t("auth.passkeyHost", { host: p.rpId })}
                {p.createTime && ` · ${timestampDate(p.createTime).toLocaleDateString()}`}
              </div>
            </div>
            <Button
              variant="plain"
              className="text-danger"
              disabled={change.isPending}
              onClick={() => change.mutate(() => users.deletePasskey({ userId: user.id, id: p.id }))}
            >
              {t("action.delete")}
            </Button>
          </div>
        ))}
        {!passkeysHere(server.url) && new URL(server.url).origin === location.origin && (
          <p className="type-footnote text-text-tertiary">{t("auth.passkeysUnavailable")}</p>
        )}
      </div>
      <Totp
        on={user.hasTotp}
        busy={change.isPending}
        start={() => change.mutateAsync(() => users.startTotp({})) as Promise<{ secret: string; uri: string }>}
        confirm={(code) => users.confirmTotp({ code }).then(saved)}
        turnOff={() => change.mutate(() => users.deleteTotp({ userId: user.id }))}
      />
      <Pin
        on={user.hasPin}
        busy={change.isPending}
        save={(pin) => users.setPin({ userId: user.id, pin }).then(saved)}
        remove={() => change.mutate(() => users.setPin({ userId: user.id, pin: "" }))}
      />
      {error && <p className="p-4 type-callout text-danger">{error}</p>}
    </div>
  );
}

/**
 * Runs one of a dialog's saves: its error shows in the dialog, which
 * stays open, and done closes it once the save is through.
 */
function useDialogSave<T extends unknown[]>(save: (...args: T) => Promise<unknown>, done: () => void) {
  const m = useMutation({ mutationFn: (args: T) => save(...args), onSuccess: done });
  return { run: (...args: T) => m.mutate(args), busy: m.isPending, error: m.error ? errorMessage(m.error) : undefined };
}

/** Changing the user's own password, with the current one; the server signs the user out elsewhere. */
function Password({ busy, save }: { busy: boolean; save: (current: string, next: string) => Promise<unknown> }) {
  const [editing, setEditing] = useState(false);
  const [done, setDone] = useState(false);
  return (
    <div className="flex items-center gap-3 p-4">
      <div className="min-w-0 flex-1">
        <h3 className="type-headline">{t("auth.password")}</h3>
        <div className="type-footnote text-text-secondary">{done ? t("auth.passwordChanged") : t("auth.passwordMessage")}</div>
      </div>
      <Button variant="plain" className="text-accent-text" disabled={busy} onClick={() => (setDone(false), setEditing(true))}>
        {t("auth.changePassword")}
      </Button>
      {editing && <PasswordDialog save={save} onClose={() => setEditing(false)} onDone={() => (setEditing(false), setDone(true))} />}
    </div>
  );
}

function PasswordDialog({ save, onClose, onDone }: { save: (current: string, next: string) => Promise<unknown>; onClose: () => void; onDone: () => void }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const saving = useDialogSave(save, onDone);
  return (
    <Modal title={t("auth.changePassword")} changed={!!current || !!next} onClose={onClose}>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          saving.run(current, next);
        }}
      >
        <Group footer={t("auth.passwordMessage")}>
          <Row label={t("auth.currentPassword")}>
            <input
              className={`${input} sm:w-52`}
              aria-label={t("auth.currentPassword")}
              type="password"
              value={current}
              onChange={(e) => setCurrent(e.target.value)}
              autoComplete="current-password"
              autoFocus
            />
          </Row>
          <Row label={t("auth.newPassword")}>
            <input className={`${input} sm:w-52`} aria-label={t("auth.newPassword")} type="password" value={next} onChange={(e) => setNext(e.target.value)} autoComplete="new-password" />
          </Row>
        </Group>
        <FormFoot action={t("action.save")} busy={saving.busy} disabled={!current || !next} error={saving.error} onCancel={onClose} />
      </form>
    </Modal>
  );
}

function Totp({
  on,
  busy,
  start,
  confirm,
  turnOff,
}: {
  on: boolean;
  busy: boolean;
  start: () => Promise<{ secret: string; uri: string }>;
  confirm: (code: string) => Promise<unknown>;
  turnOff: () => void;
}) {
  const [setup, setSetup] = useState<{ secret: string; uri: string }>();
  return (
    <div className="flex items-center gap-3 p-4">
      <div className="min-w-0 flex-1">
        <h3 className="type-headline">{t("auth.totp")}</h3>
        <div className="type-footnote text-text-secondary">{on ? t("auth.totpOn") : t("auth.totpOff")}</div>
      </div>
      {on ? (
        <Button variant="plain" className="text-danger" disabled={busy} onClick={turnOff}>
          {t("auth.turnOff")}
        </Button>
      ) : (
        <Button variant="plain" className="text-accent-text" disabled={busy} onClick={() => void start().then(setSetup, () => {})}>
          {t("auth.setUpTotp")}
        </Button>
      )}
      {setup && !on && <TotpDialog setup={setup} confirm={confirm} onClose={() => setSetup(undefined)} />}
    </div>
  );
}

function TotpDialog({ setup, confirm, onClose }: { setup: { secret: string; uri: string }; confirm: (code: string) => Promise<unknown>; onClose: () => void }) {
  const [code, setCode] = useState("");
  const saving = useDialogSave(confirm, onClose);
  return (
    <Modal title={t("auth.setUpTotp")} changed={!!code} onClose={onClose}>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          saving.run(code);
        }}
      >
        <p className="type-callout break-all text-text-secondary">{t("auth.totpSecret", { secret: setup.secret })}</p>
        <a href={setup.uri} className="type-callout text-accent-text hover:underline">
          {t("auth.openAuthenticator")}
        </a>
        <Group>
          <Row label={t("auth.totpCode")}>
            <input
              className={`${input} sm:w-32`}
              aria-label={t("auth.totpCode")}
              placeholder="000000"
              value={code}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
              inputMode="numeric"
              autoComplete="one-time-code"
              autoFocus
            />
          </Row>
        </Group>
        <FormFoot action={t("action.save")} busy={saving.busy} disabled={code.length !== 6} error={saving.error} onCancel={onClose} />
      </form>
    </Modal>
  );
}

function Pin({ on, busy, save, remove }: { on: boolean; busy: boolean; save: (pin: string) => Promise<unknown>; remove: () => void }) {
  const [editing, setEditing] = useState(false);
  return (
    <div className="flex items-center gap-3 p-4">
      <div className="min-w-0 flex-1">
        <h3 className="type-headline">{t("auth.pin")}</h3>
        <div className="type-footnote text-text-secondary">
          {on ? t("auth.pinOn") : t("auth.totpOff")} · {t("auth.pinMessage")}
        </div>
      </div>
      {on && (
        <Button variant="plain" className="text-danger" disabled={busy} onClick={remove}>
          {t("auth.removePin")}
        </Button>
      )}
      <Button variant="plain" className="text-accent-text" disabled={busy} onClick={() => setEditing(true)}>
        {t("auth.setPin")}
      </Button>
      {editing && <PinDialog save={save} onClose={() => setEditing(false)} />}
    </div>
  );
}

function PinDialog({ save, onClose }: { save: (pin: string) => Promise<unknown>; onClose: () => void }) {
  const [pin, setPin] = useState("");
  const saving = useDialogSave(save, onClose);
  return (
    <Modal title={t("auth.setPin")} changed={!!pin} onClose={onClose}>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          saving.run(pin);
        }}
      >
        <Group footer={t("auth.pinMessage")}>
          <Row label={t("auth.pin")}>
            <input
              className={`${input} sm:w-32`}
              aria-label={t("auth.pin")}
              placeholder="••••"
              type="password"
              value={pin}
              onChange={(e) => setPin(e.target.value.replace(/\D/g, "").slice(0, 4))}
              inputMode="numeric"
              autoComplete="new-password"
              autoFocus
            />
          </Row>
        </Group>
        <FormFoot action={t("action.save")} busy={saving.busy} disabled={pin.length !== 4} error={saving.error} onCancel={onClose} />
      </form>
    </Modal>
  );
}

/** What a new passkey is called: the browser it was made in. */
function browserName(): string {
  const ua = navigator.userAgent;
  if (/Firefox\//.test(ua)) return "Firefox";
  if (/Edg\//.test(ua)) return "Edge";
  if (/Chrome\//.test(ua)) return "Chrome";
  if (/Safari\//.test(ua)) return "Safari";
  return "Browser";
}

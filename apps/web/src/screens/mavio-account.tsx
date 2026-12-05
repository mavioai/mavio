// The Mavio account's matters inside the web UI (docs/clients.md §4.2,
// docs/accounts.md §3): its Mavio Pass, PIN and invitations to servers in
// Account, and the sections of its Home, its friends and the sharing of
// its servers, called with the device's session at mavio.dev. The
// password, passkeys and two-step verification stay on mavio.dev's pages.
import { create, isFieldSet } from "@bufbuild/protobuf";
import { type Access, AccessSchema, AccountKind, type Library } from "@mavio/proto/mavio/cloud/v1/cloud_pb";
import type { Server } from "@mavio/proto/mavio/cloud/v1/account_pb";
import { Friend_State, type Home, type HomeInvitation, type HomeMember, ServerAccessSchema } from "@mavio/proto/mavio/cloud/v1/home_pb";
import { RestrictionProfile } from "@mavio/proto/mavio/user/v1/user_pb";
import {
  errorMessage,
  serversByRole,
  useAccessRecords,
  useAccountAction,
  useFriends,
  useMavioAccount,
  useMavioHome,
  useMavioServers,
  useServerInvitations,
  useServersStore,
  useSignIn,
} from "@mavio/client-ts";
import { type FormEvent, type ReactNode, useState } from "react";

import { Confirm, FormFoot, Modal, Sheet } from "../controls/dialog.tsx";
import { Checkbox, Switch } from "../controls/inputs.tsx";
import { input } from "../controls/styles.ts";
import { Select } from "../controls/select.tsx";
import { type MessageKey } from "@mavio/design/strings";
import { locale, t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { Avatar, Button, Field, Group, Row } from "../ui.tsx";

const nameOf = (a?: { displayName: string; userName: string }) => a?.displayName || a?.userName || "";

const restrictions: [RestrictionProfile, MessageKey][] = [
  [RestrictionProfile.UNSPECIFIED, "site.restriction.none"],
  [RestrictionProfile.YOUNGER_CHILD, "site.restriction.youngerChild"],
  [RestrictionProfile.OLDER_CHILD, "site.restriction.olderChild"],
  [RestrictionProfile.TEEN, "site.restriction.teen"],
];

/** Whether a Mavio account is signed in, whose matters these sections are. */
export function useHasMavioAccount(): boolean {
  return useSignIn()?.kind === "mavioDev";
}

/** Whether the Mavio account signed in is a managed account, which has no friends and does not leave its Home. */
export function useManagedAccount(): boolean {
  return useMavioAccount().data?.account?.kind === AccountKind.MANAGED;
}

function Failed({ error }: { error: unknown }) {
  return error ? <p className="type-callout text-danger">{errorMessage(error)}</p> : null;
}

/** A group's footer telling the error, if any: a footer is a paragraph already. */
function failure(error: unknown): ReactNode {
  return error ? <span className="type-callout text-danger">{errorMessage(error)}</span> : undefined;
}

/** A group's content padded as its rows, such as a form. */
function Block({ children }: { children: ReactNode }) {
  return <div className="flex flex-col gap-3 p-4">{children}</div>;
}

/** A form whose fields are read on submit. */
function Form({ onSubmit, className, children }: { onSubmit: (f: FormData, form: HTMLFormElement) => void; className?: string; children: ReactNode }) {
  return (
    <form
      className={className ?? "flex flex-col gap-4"}
      onSubmit={(e: FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        onSubmit(new FormData(e.currentTarget), e.currentTarget);
      }}
    >
      {children}
    </form>
  );
}

/** A destructive action asked about first. */
function useConfirm() {
  const [asking, setAsking] = useState<{ title: string; message?: string; action: string; run: () => Promise<unknown> }>();
  const [busy, setBusy] = useState(false);
  const dialog = asking && (
    <Confirm
      title={asking.title}
      message={asking.message}
      action={asking.action}
      busy={busy}
      onCancel={() => setAsking(undefined)}
      onConfirm={() => {
        setBusy(true);
        void asking.run().finally(() => (setBusy(false), setAsking(undefined)));
      }}
    />
  );
  return { ask: setAsking, dialog };
}

/** The Account section's groups of a Mavio account: Mavio Pass, the PIN and the invitations to servers. */
export function MavioAccountGroups() {
  const account = useMavioAccount();
  const site = useServersStore().mavioDevSite();
  const [pinOpen, setPinOpen] = useState(false);
  const a = account.data;
  if (!a) return <Failed error={account.error} />;
  const expires = a.passExpireTime && new Date(Number(a.passExpireTime.seconds) * 1000);
  return (
    <>
      <Group title={t("site.pass.title")}>
        <Row
          leading={<Icon name="key" size={22} className={expires || a.effectivePass ? "text-accent" : "text-text-tertiary"} />}
          label={expires ? t("site.pass.until", { date: expires.toLocaleDateString(locale, { dateStyle: "long" }) }) : a.effectivePass ? t("site.pass.shared") : t("site.pass.none")}
          wrap
        >
          {site && (
            <a href={`${site}/pass`} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1.5 type-body text-accent-text">
              {t("site.nav.pass")}
              <Icon name="external" size={16} />
            </a>
          )}
        </Row>
      </Group>
      <Group>
        <Row label={t("site.field.pin")} detail={t(a.hasPin ? "site.account.pinSet" : "site.account.pinNone")} wrap>
          <Button variant="secondary" onClick={() => setPinOpen(true)}>
            {t("site.action.set")}
          </Button>
        </Row>
        {pinOpen && a.account && <Pin accountId={a.account.id} has={a.hasPin} onDone={() => setPinOpen(false)} />}
      </Group>
      <ServerInvitations />
    </>
  );
}

/** The dialog setting the account's PIN, or removing it. */
function Pin({ accountId, has, onDone }: { accountId: string; has: boolean; onDone: () => void }) {
  const set = useAccountAction("setPin");
  const [pin, setPin] = useState("");
  const label = t(has ? "site.field.newPin" : "site.field.pin");
  return (
    <Modal title={t("site.account.pinTitle")} changed={pin !== ""} onClose={onDone}>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (pin.length === 4) set.mutate({ accountId, pin }, { onSuccess: onDone });
        }}
      >
        <Group footer={t("site.account.pinNone")}>
          <Row label={label}>
            <PinInput label={label} value={pin} onChange={setPin} autoFocus />
          </Row>
        </Group>
        <FormFoot
          action={t("site.action.set")}
          busy={set.isPending}
          disabled={pin.length !== 4}
          error={set.error ? errorMessage(set.error) : undefined}
          onCancel={onDone}
          remove={has ? { label: t("site.home.removePin"), onClick: () => set.mutate({ accountId, pin: "" }, { onSuccess: onDone }) } : undefined}
        />
      </form>
    </Modal>
  );
}

/** A field for a 4-digit PIN in a dialog's row: digits only, hidden as typed. */
function PinInput({ label, value, onChange, disabled, autoFocus }: { label: string; value: string; onChange: (pin: string) => void; disabled?: boolean; autoFocus?: boolean }) {
  return (
    <input
      type="password"
      inputMode="numeric"
      autoComplete="new-password"
      className={`${input} sm:w-32`}
      aria-label={label}
      placeholder="••••"
      disabled={disabled}
      autoFocus={autoFocus}
      value={value}
      onChange={(e) => onChange(e.target.value.replace(/\D/g, "").slice(0, 4))}
    />
  );
}

/** The invitations to servers the account has not answered. */
function ServerInvitations() {
  const invitations = useServerInvitations();
  const accept = useAccountAction("acceptInvitation");
  const decline = useAccountAction("declineInvitation");
  if (!invitations.data?.length) return null;
  return (
    <Group title={t("site.invitations.title")} footer={failure(accept.error ?? decline.error)}>
      {invitations.data.map((i) => (
        <Row key={i.serverId} leading={<Icon name="server" size={22} className="text-accent" />} label={t("site.invitations.server", { name: nameOf(i.administrator), server: i.serverName || i.serverId })} wrap>
          <Button disabled={accept.isPending} onClick={() => accept.mutate(i.serverId)}>
            {t("site.action.accept")}
          </Button>
          <Button variant="secondary" disabled={decline.isPending} onClick={() => decline.mutate(i.serverId)}>
            {t("site.action.decline")}
          </Button>
        </Row>
      ))}
    </Group>
  );
}

/** The account's friends: adding one, the requests received and sent, and removing one. */
export function FriendsGroups() {
  const friends = useFriends();
  const add = useAccountAction("addFriend");
  const accept = useAccountAction("acceptFriend");
  const remove = useAccountAction("removeFriend");
  const { ask, dialog } = useConfirm();
  const state = {
    [Friend_State.FRIEND]: t("site.friends.friend"),
    [Friend_State.RECEIVED]: t("site.friends.received"),
    [Friend_State.SENT]: t("site.friends.sent"),
    [Friend_State.UNSPECIFIED]: "",
  };
  return (
    <>
      <Group title={t("site.friends.add")} footer={t("site.friends.addHint")}>
        <Block>
          <Form className="flex flex-wrap items-end gap-3" onSubmit={(f, form) => add.mutate(String(f.get("name")).trim(), { onSuccess: () => form.reset() })}>
            <div className="min-w-56 flex-1">
              <Field label={t("site.friends.addField")} name="name" autoCapitalize="none" spellCheck={false} required />
            </div>
            <Button type="submit" disabled={add.isPending}>
              {t("site.friends.send")}
            </Button>
          </Form>
          <Failed error={add.error} />
        </Block>
      </Group>
      <Group title={t("site.nav.friends")} footer={failure(friends.error ?? accept.error ?? remove.error)}>
        {friends.data?.length === 0 && (
          <Block>
            <p className="type-callout text-text-secondary">{t("site.friends.empty")}</p>
          </Block>
        )}
        {friends.data?.map((f) => {
          const a = f.account!;
          return (
            <Row key={a.id} leading={<Avatar name={nameOf(a) || "?"} size={36} />} label={nameOf(a)} detail={`@${a.userName} · ${state[f.state]}`}>
              {f.state === Friend_State.RECEIVED && (
                <Button disabled={accept.isPending} onClick={() => accept.mutate(a.id)}>
                  {t("site.action.accept")}
                </Button>
              )}
              <Button
                variant="secondary"
                className={f.state === Friend_State.FRIEND ? "text-danger" : undefined}
                onClick={() =>
                  f.state === Friend_State.FRIEND
                    ? ask({ title: t("friends.removeConfirm", { name: nameOf(a) }), message: t("friends.removeBody"), action: t("site.action.remove"), run: () => remove.mutateAsync(a.id) })
                    : remove.mutate(a.id)
                }
              >
                {t(f.state === Friend_State.RECEIVED ? "site.action.decline" : f.state === Friend_State.SENT ? "site.action.withdraw" : "site.action.remove")}
              </Button>
            </Row>
          );
        })}
      </Group>
      {dialog}
    </>
  );
}

/** The account's Home: the invitations to Homes, creating one, its members, managed accounts and invitations, and leaving it. */
export function HomeGroups() {
  const home = useMavioHome();
  const me = useSignIn()?.account?.id ?? "";
  if (!home.data) return <Failed error={home.error} />;
  const { home: h, invitations } = home.data;
  return (
    <>
      {invitations.length > 0 && (
        <Group title={t("site.invitations.title")}>
          {invitations.map((i) => (
            <HomeInvitationRow key={i.homeId} invitation={i} />
          ))}
        </Group>
      )}
      {h ? <Members home={h} me={me} /> : <CreateHome />}
    </>
  );
}

function HomeInvitationRow({ invitation: i }: { invitation: HomeInvitation }) {
  const accept = useAccountAction("acceptHomeInvitation");
  const decline = useAccountAction("declineHomeInvitation");
  const servers = i.offers.map((o) => o.serverName || o.serverId).join(", ");
  return (
    <div>
      <Row
        leading={<Icon name="home" size={22} className="text-accent" />}
        label={t("site.home.invitation", { name: nameOf(i.administrator), home: i.homeName })}
        detail={[servers && t("site.home.invitationServers", { servers }), t("site.home.joinLeaves")].filter(Boolean).join(" ")}
        wrap
      >
        <Button disabled={accept.isPending} onClick={() => accept.mutate(i.homeId)}>
          {t("site.home.join")}
        </Button>
        <Button variant="secondary" disabled={decline.isPending} onClick={() => decline.mutate(i.homeId)}>
          {t("site.action.decline")}
        </Button>
      </Row>
      <div className="px-4 empty:hidden">
        <Failed error={accept.error ?? decline.error} />
      </div>
    </div>
  );
}

function CreateHome() {
  const createHome = useAccountAction("createHome");
  return (
    <Group title={t("site.home.create")} footer={t("site.home.createBody")}>
      <Block>
        <Form className="flex flex-wrap items-end gap-3" onSubmit={(f) => createHome.mutate(String(f.get("name")).trim())}>
          <div className="min-w-56 flex-1">
            <Field label={t("site.field.name")} name="name" defaultValue={t("site.home.defaultName")} required maxLength={64} />
          </div>
          <Button type="submit" disabled={createHome.isPending}>
            {t("site.action.create")}
          </Button>
        </Form>
        <Failed error={createHome.error} />
      </Block>
    </Group>
  );
}

function Members({ home, me }: { home: Home; me: string }) {
  const admin = home.administrator?.id === me;
  const managed = home.members.some((m) => m.account?.id === me && m.account.kind === AccountKind.MANAGED);
  const dissolve = useAccountAction("dissolveHome");
  const leave = useAccountAction("leaveHome");
  const { ask, dialog } = useConfirm();
  return (
    <>
      {home.frozen && (
        <p className="flex items-start gap-2.5 rounded-[14px] bg-fill px-4 py-3 type-callout text-text-secondary">
          <Icon name="info" size={20} className="mt-px shrink-0" />
          {t(admin ? "site.home.frozenMine" : "site.home.frozenTheirs")}
        </p>
      )}
      <Group title={t("site.home.members")}>
        {home.members.map((m) => (
          <Member key={m.account?.id} member={m} me={me} admin={admin} administrator={m.account?.id === home.administrator?.id} />
        ))}
      </Group>
      {admin && <CreateManaged />}
      {admin && <Invite home={home} />}
      {/* A managed account belongs to its Home, which its administrator dissolves. */}
      {!managed && (
        <Group footer={t(admin ? "site.home.dissolveBody" : "site.home.leaveBody")}>
          <Row label={t(admin ? "site.home.dissolve" : "site.home.leave")}>
            <Button
              variant="secondary"
              className="text-danger"
              onClick={() =>
                ask({
                  title: t(admin ? "site.home.dissolveConfirm" : "site.home.leaveConfirm", { home: home.name }),
                  message: t(admin ? "site.home.dissolveBody" : "site.home.leaveBody"),
                  action: t(admin ? "site.home.dissolve" : "site.home.leave"),
                  run: () => (admin ? dissolve.mutateAsync() : leave.mutateAsync()),
                })
              }
            >
              {t(admin ? "site.home.dissolve" : "site.home.leave")}
            </Button>
          </Row>
          <div className="px-4 empty:hidden">
            <Failed error={dissolve.error ?? leave.error} />
          </div>
        </Group>
      )}
      {dialog}
    </>
  );
}

function Member({ member: m, me, admin, administrator }: { member: HomeMember; me: string; admin: boolean; administrator: boolean }) {
  const account = m.account!;
  const managed = account.kind === AccountKind.MANAGED;
  const remove = useAccountAction("removeMember");
  const { ask, dialog } = useConfirm();
  const [editing, setEditing] = useState(false);
  const restriction = restrictions.find(([r]) => r === account.restriction)?.[1];
  const tags = [
    `@${account.userName}`,
    account.id === me && t("site.home.you"),
    administrator && t("site.home.administrator"),
    managed && t("site.home.managed"),
    managed && restriction && t(restriction),
    m.hasPin && t("site.field.pin"),
  ].filter(Boolean);
  return (
    <div>
      <Row leading={<Avatar name={nameOf(account) || "?"} size={36} />} label={nameOf(account)} detail={tags.join(" · ")} wrap>
        {admin && managed && (
          <Button variant="secondary" onClick={() => setEditing(true)}>
            {t("site.action.edit")}
          </Button>
        )}
        {admin && account.id !== me && (
          <Button
            variant="secondary"
            className="text-danger"
            onClick={() =>
              ask(
                managed
                  ? { title: t("site.home.removeManagedConfirm", { name: nameOf(account) }), message: t("site.home.removeManagedBody"), action: t("site.action.delete"), run: () => remove.mutateAsync(account.id) }
                  : { title: t("site.home.removeMemberConfirm", { name: nameOf(account) }), message: t("site.home.removeMemberBody"), action: t("site.action.remove"), run: () => remove.mutateAsync(account.id) },
              )
            }
          >
            {t("site.action.remove")}
          </Button>
        )}
      </Row>
      {editing && <EditManaged member={m} onDone={() => setEditing(false)} />}
      <div className="px-4 empty:hidden">
        <Failed error={remove.error} />
      </div>
      {dialog}
    </div>
  );
}

function RestrictionSelect({ value, onChange }: { value: RestrictionProfile; onChange: (r: RestrictionProfile) => void }) {
  return (
    <label className="flex flex-col gap-1.5">
      <span className="type-callout text-text-secondary">{t("site.field.restriction")}</span>
      <Select
        label={t("site.field.restriction")}
        value={String(value)}
        options={restrictions.map(([r, key]) => ({ value: String(r), label: t(key) }))}
        onChange={(v) => onChange(Number(v) as RestrictionProfile)}
        className="min-h-11"
      />
    </label>
  );
}

/** The dialog editing a managed account: its name, restriction and PIN; it may become a full account from here. */
function EditManaged({ member: m, onDone }: { member: HomeMember; onDone: () => void }) {
  const account = m.account!;
  const save = useAccountAction("updateManagedAccount");
  const [name, setName] = useState(account.displayName);
  const [restriction, setRestriction] = useState(account.restriction);
  const [pin, setPin] = useState("");
  const [clearPin, setClearPin] = useState(false);
  const [converting, setConverting] = useState(false);
  const changed = name !== account.displayName || restriction !== account.restriction || pin !== "" || clearPin;
  const valid = name.trim() !== "" && (pin === "" || pin.length === 4);
  const pinLabel = m.hasPin ? t("site.field.newPin") : t("site.field.pin");
  return (
    <Modal title={t("site.home.editManagedTitle", { name: nameOf(account) })} changed={changed} onClose={onDone}>
      {converting && <Convert accountId={account.id} name={nameOf(account)} onCancel={() => setConverting(false)} onDone={onDone} />}
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (changed && valid) save.mutate({ accountId: account.id, displayName: name.trim(), restriction, pin: clearPin ? "" : pin || undefined }, { onSuccess: onDone });
        }}
      >
        <Group>
          <Row label={t("site.field.displayName")}>
            <input className={`${input} sm:w-56`} aria-label={t("site.field.displayName")} value={name} onChange={(e) => setName(e.target.value)} maxLength={64} autoFocus />
          </Row>
          <Row label={t("site.field.restriction")}>
            <Select
              label={t("site.field.restriction")}
              value={String(restriction)}
              options={restrictions.map(([r, key]) => ({ value: String(r), label: t(key) }))}
              onChange={(v) => setRestriction(Number(v) as RestrictionProfile)}
            />
          </Row>
          <Row label={pinLabel}>
            <PinInput label={pinLabel} value={clearPin ? "" : pin} onChange={setPin} disabled={clearPin} />
          </Row>
          {m.hasPin && (
            <Row label={t("site.home.removePin")}>
              <Switch on={clearPin} label={t("site.home.removePin")} onChange={setClearPin} />
            </Row>
          )}
        </Group>
        <Group>
          <Row label={t("site.home.makeFull")} detail={t("site.home.convertBody")} wrap>
            <Button variant="secondary" onClick={() => setConverting(true)}>
              {t("action.continue")}
            </Button>
          </Row>
        </Group>
        <FormFoot action={t("action.save")} busy={save.isPending} disabled={!changed || !valid} error={save.error ? errorMessage(save.error) : undefined} onCancel={onDone} />
      </form>
    </Modal>
  );
}

/** The dialog turning a managed account into a full one, with its own email and password. */
function Convert({ accountId, name, onCancel, onDone }: { accountId: string; name: string; onCancel: () => void; onDone: () => void }) {
  const convert = useAccountAction("convertManagedAccount");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const valid = /^[^@\s]+@[^@\s]+$/.test(email.trim()) && password.length >= 8;
  return (
    <Modal title={t("site.home.convertTitle", { name })} changed={email !== "" || password !== ""} onClose={onCancel}>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (valid) convert.mutate({ accountId, email: email.trim(), password }, { onSuccess: onDone });
        }}
      >
        <Group footer={t("site.home.convertBody")}>
          <Row label={t("site.field.email")}>
            <input type="email" autoComplete="off" className={`${input} sm:w-48`} aria-label={t("site.field.email")} value={email} onChange={(e) => setEmail(e.target.value)} autoFocus />
          </Row>
          <Row label={t("site.field.password")}>
            <input
              type="password"
              autoComplete="new-password"
              className={`${input} sm:w-48`}
              aria-label={t("site.field.password")}
              placeholder={t("site.field.passwordHint")}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Row>
        </Group>
        <FormFoot action={t("site.home.makeFull")} busy={convert.isPending} disabled={!valid} error={convert.error ? errorMessage(convert.error) : undefined} onCancel={onCancel} />
      </form>
    </Modal>
  );
}

function CreateManaged() {
  const add = useAccountAction("createManagedAccount");
  const [restriction, setRestriction] = useState(RestrictionProfile.OLDER_CHILD);
  return (
    <Group title={t("site.home.addManaged")} footer={t("site.home.addManagedBody")}>
      <Block>
        <Form
          onSubmit={(f, form) =>
            add.mutate(
              { userName: String(f.get("userName")).trim(), displayName: String(f.get("displayName")).trim(), restriction, pin: String(f.get("pin")) || undefined },
              { onSuccess: () => form.reset() },
            )
          }
        >
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("site.field.displayName")} name="displayName" required maxLength={64} />
            <Field label={t("site.field.userName")} name="userName" autoCapitalize="none" spellCheck={false} required minLength={3} maxLength={32} pattern="[A-Za-z0-9_.]+" />
            <RestrictionSelect value={restriction} onChange={setRestriction} />
            <Field label={t("site.field.pinOptional")} name="pin" type="password" inputMode="numeric" pattern="[0-9]{4}" maxLength={4} />
          </div>
          <Failed error={add.error} />
          <div className="flex gap-2">
            <Button type="submit" disabled={add.isPending}>
              {t("site.action.add")}
            </Button>
          </div>
        </Form>
      </Block>
    </Group>
  );
}

function Invite({ home }: { home: Home }) {
  const servers = useMavioServers();
  const invite = useAccountAction("inviteToHome");
  const cancel = useAccountAction("cancelHomeInvitation");
  const mine = servers.data?.filter((s) => s.administrator?.id === home.administrator?.id) ?? [];
  const [offered, setOffered] = useState<Set<string>>();
  const chosen = offered ?? new Set(mine.map((s) => s.id));
  return (
    <Group title={t("site.home.invite")} footer={t("site.home.inviteBody")}>
      <Block>
        <Form
          onSubmit={(f, form) =>
            invite.mutate(
              { userName: String(f.get("userName")).trim(), offers: [...chosen].map((serverId) => create(ServerAccessSchema, { serverId, access: create(AccessSchema, { allLibraries: true }) })) },
              { onSuccess: () => (form.reset(), setOffered(undefined)) },
            )
          }
        >
          <Field label={t("site.field.userName")} name="userName" autoCapitalize="none" spellCheck={false} required />
          {mine.map((s) => (
            <Checkbox
              key={s.id}
              checked={chosen.has(s.id)}
              onChange={(on) => {
                const next = new Set(chosen);
                if (on) next.add(s.id);
                else next.delete(s.id);
                setOffered(next);
              }}
            >
              {t("site.home.inviteServer", { server: s.name || s.id })}
            </Checkbox>
          ))}
          <Failed error={invite.error ?? cancel.error} />
          <div className="flex gap-2">
            <Button type="submit" disabled={home.frozen || invite.isPending}>
              {t("site.action.invite")}
            </Button>
          </div>
        </Form>
      </Block>
      {home.invitations.map((i) => (
        <Row key={i.account?.id} leading={<Avatar name={i.account?.userName || "?"} />} label={`@${i.account?.userName}`} detail={t("site.home.invited")}>
          <Button variant="secondary" disabled={cancel.isPending} onClick={() => cancel.mutate(i.account!.id)}>
            {t("site.action.withdraw")}
          </Button>
        </Row>
      ))}
    </Group>
  );
}

/** Who reaches the servers the account administers, and the servers shared with it, which it may leave. */
export function SharingGroups() {
  const servers = useMavioServers();
  const me = useSignIn()?.account?.id ?? "";
  if (!servers.data) return <Failed error={servers.error} />;
  const { administered, shared } = serversByRole(servers.data, me);
  if (administered.length === 0 && shared.length === 0) {
    return <p className="type-callout text-text-secondary">{t("sharing.nothing")}</p>;
  }
  return (
    <>
      {administered.map((s) => (
        <AccessRecords key={s.id} server={s} />
      ))}
      {shared.length > 0 && <SharedWithYou servers={shared} />}
    </>
  );
}

function accessLine(a: Access | undefined, libraries: Library[]): string {
  if (!a) return "";
  const parts = [
    a.allLibraries ? t("site.server.everyLibrary") : libraries.filter((l) => a.libraryIds.includes(l.id)).map((l) => l.name).join(", "),
    a.allowDownload && t("sharing.downloads"),
    a.allowAdult && t("sharing.adult"),
  ];
  return parts.filter(Boolean).join(" · ");
}

function AccessRecords({ server }: { server: Server }) {
  const records = useAccessRecords(server.id);
  const revoke = useAccountAction("revokeAccess");
  const { ask, dialog } = useConfirm();
  const [editing, setEditing] = useState<{ userName: string; access?: Access }>();
  const name = server.name || server.id;
  return (
    <Group title={name} footer={failure(records.error ?? revoke.error)}>
      {records.data?.length === 0 && (
        <Block>
          <p className="type-callout text-text-secondary">{t("site.server.noAccess")}</p>
        </Block>
      )}
      {records.data?.map((r) => {
        const a = r.account!;
        return (
          <div key={a.id}>
            <Row
              leading={<Avatar name={nameOf(a) || "?"} size={36} />}
              label={nameOf(a)}
              detail={[`@${a.userName}`, r.invitation && t("site.server.invited"), accessLine(r.access, server.libraries)].filter(Boolean).join(" · ")}
              wrap
            >
              <Button variant="secondary" onClick={() => setEditing({ userName: a.userName, access: r.access })}>
                {t("site.action.edit")}
              </Button>
              <Button
                variant="secondary"
                className="text-danger"
                onClick={() =>
                  r.invitation
                    ? revoke.mutate({ serverId: server.id, accountId: a.id })
                    : ask({
                        title: t("sharing.revokeConfirm", { name: nameOf(a), server: name }),
                        message: t("sharing.revokeBody"),
                        action: t("site.server.revoke"),
                        run: () => revoke.mutateAsync({ serverId: server.id, accountId: a.id }),
                      })
                }
              >
                {t(r.invitation ? "site.action.withdraw" : "site.server.revoke")}
              </Button>
            </Row>
          </div>
        );
      })}
      <Row label={t("sharing.grant")} leading={<Icon name="add" size={20} className="text-accent" />}>
        <Button variant="secondary" onClick={() => setEditing({ userName: "" })}>
          {t("site.action.invite")}
        </Button>
      </Row>
      {editing && <Grant server={server} initial={editing} onDone={() => setEditing(undefined)} />}
      {dialog}
    </Group>
  );
}

/** The sheet giving an account access to a server's libraries, or changing it. */
function Grant({ server, initial, onDone }: { server: Server; initial: { userName: string; access?: Access }; onDone: () => void }) {
  const grant = useAccountAction("grantAccess");
  const a = initial.access;
  const editing = initial.userName !== "";
  const [all, setAll] = useState(a ? a.allLibraries : true);
  const [libraries, setLibraries] = useState(new Set(a?.libraryIds ?? []));
  const [blockUnrated, setBlockUnrated] = useState(a?.blockUnrated ?? false);
  const [allowDownload, setAllowDownload] = useState(a?.allowDownload ?? false);
  const [allowAdult, setAllowAdult] = useState(a?.allowAdult ?? false);
  // Typed fields mark the form changed; the ticks are compared.
  const [typed, setTyped] = useState(false);
  const changed =
    typed ||
    all !== (a ? a.allLibraries : true) ||
    libraries.size !== (a?.libraryIds.length ?? 0) ||
    blockUnrated !== (a?.blockUnrated ?? false) ||
    allowDownload !== (a?.allowDownload ?? false) ||
    allowAdult !== (a?.allowAdult ?? false);
  const labels = (f: FormData, name: string) =>
    String(f.get(name))
      .split(",")
      .map((l) => l.trim())
      .filter(Boolean);
  return (
    <Sheet
      title={editing ? t("sharing.editTitle", { name: initial.userName }) : t("sharing.grantTitle", { server: server.name || server.id })}
      changed={changed}
      onClose={onDone}
    >
      <form
        className="flex flex-1 flex-col gap-4"
        onInput={() => setTyped(true)}
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          const rating = String(f.get("rating"));
          grant.mutate(
            {
              serverId: server.id,
              userName: String(f.get("userName")).trim(),
              access: create(AccessSchema, {
                allLibraries: all,
                libraryIds: all ? [] : [...libraries],
                maxParentalRating: rating === "" ? undefined : Number(rating),
                blockUnrated,
                allowedLabels: labels(f, "allowedLabels"),
                blockedLabels: labels(f, "blockedLabels"),
                allowDownload,
                allowAdult,
              }),
            },
            { onSuccess: onDone },
          );
        }}
      >
        <Field label={t("site.field.userName")} name="userName" defaultValue={initial.userName} readOnly={editing} autoCapitalize="none" spellCheck={false} required autoFocus={!editing} />
        <div className="flex flex-col gap-2">
          <Checkbox checked={all} onChange={setAll}>
            {t("site.server.everyLibrary")}
          </Checkbox>
          {!all &&
            server.libraries.map((l) => (
              <Checkbox
                key={l.id}
                className="ps-7"
                checked={libraries.has(l.id)}
                onChange={(on) => {
                  const next = new Set(libraries);
                  if (on) next.add(l.id);
                  else next.delete(l.id);
                  setLibraries(next);
                }}
              >
                {l.name}
              </Checkbox>
            ))}
        </div>
        <Field label={t("site.server.rating")} name="rating" type="number" min={0} placeholder={t("site.server.ratingHint")} defaultValue={a && isFieldSet(a, AccessSchema.field.maxParentalRating) ? a.maxParentalRating : undefined} />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t("site.server.allowedLabels")} name="allowedLabels" placeholder={t("site.server.labelsHint")} defaultValue={a?.allowedLabels.join(", ")} />
          <Field label={t("site.server.blockedLabels")} name="blockedLabels" placeholder={t("site.server.labelsHint")} defaultValue={a?.blockedLabels.join(", ")} />
        </div>
        <Checkbox checked={blockUnrated} onChange={setBlockUnrated}>
          {t("site.server.blockUnrated")}
        </Checkbox>
        <Checkbox checked={allowDownload} onChange={setAllowDownload}>
          {t("site.server.allowDownload")}
        </Checkbox>
        {/* Adult libraries are shared only when ticked apart (docs/jav.md §10). */}
        <Checkbox checked={allowAdult} onChange={setAllowAdult}>
          {t("site.server.allowAdult")}
        </Checkbox>
        <FormFoot
          action={editing ? t("action.save") : t("site.action.invite")}
          busy={grant.isPending}
          error={grant.error ? errorMessage(grant.error) : undefined}
          onCancel={onDone}
        />
      </form>
    </Sheet>
  );
}

/** The servers others share with the account, each of which it may leave. */
function SharedWithYou({ servers }: { servers: Server[] }) {
  const leave = useAccountAction("leaveServer");
  const { ask, dialog } = useConfirm();
  return (
    <Group title={t("sharing.sharedWithYou")} footer={failure(leave.error)}>
      {servers.map((s) => {
        const name = s.name || s.id;
        return (
          <Row
            key={s.id}
            leading={<Icon name="server" size={22} className="text-text-secondary" />}
            label={name}
            detail={[t("site.servers.administeredBy", { name: nameOf(s.administrator) }), accessLine(s.access, s.libraries)].filter(Boolean).join(" · ")}
            wrap
          >
            <Button
              variant="secondary"
              className="text-danger"
              onClick={() => ask({ title: t("site.server.leaveConfirm", { name }), message: t("site.server.leaveBody"), action: t("site.action.leave"), run: () => leave.mutateAsync(s.id) })}
            >
              {t("site.server.leave")}
            </Button>
          </Row>
        );
      })}
      {dialog}
    </Group>
  );
}

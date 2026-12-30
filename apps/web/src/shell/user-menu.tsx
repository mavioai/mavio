// The user signed in and the menu it opens (docs/clients.md §6.3):
// switching to another user of the server or member of the Home, the settings, the account at
// mavio.dev or the servers, and signing out.
import {
  errorMessage,
  homeSwitchRefusal,
  type ServerEntry,
  serverKey,
  type SignIn,
  useMavioHome,
  useServersStore,
  useSignIn,
} from "@mavio/client-ts";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { useCallback, useEffect, useState } from "react";

import { UntitledModal } from "../controls/dialog.tsx";
import { Menu, MenuChoice, MenuExternal, MenuIconOption, MenuItem, MenuLabel, MenuLink, MenuSeparator } from "../controls/menu.tsx";
import { Tip } from "../controls/tooltip.tsx";
import { toggleFullScreen, useFullScreen } from "../fullscreen.ts";
import { t } from "../i18n.ts";
import { Icon, type IconName } from "../icon.tsx";
import { shortcutLabel, useShortcutsShown } from "../keys.ts";
import { type Appearance, prefs, setPrefs, usePrefs } from "../prefs.ts";
import { Avatar, Button } from "../ui.tsx";

/** The sign-in as the user menu presents it. */
export function useAccount(): { shown?: SignIn; name: string; line: string } {
  const shown = useSignIn();
  if (!shown) return { name: "", line: "" };
  return {
    shown,
    name: shown.name,
    line:
      shown.kind === "mavioDev"
        ? t("menu.serverCount", { count: shown.servers.length })
        : (shown.servers[0]?.name ?? ""),
  };
}

/** The address of the Mavio account's page at mavio.dev. */
export function useMavioDevAccountUrl(): string | undefined {
  const servers = useServersStore();
  const site = useSignIn()?.kind === "mavioDev" ? servers.mavioDevSite() : undefined;
  return site ? `${site}/account` : undefined;
}

/** A user the sign-in may switch to: a user of a standalone server or a member of the Mavio account's Home. */
export interface Switchable {
  id: string;
  name: string;
  current: boolean;
  hasPin: boolean;
}

/** How switching to a user is proven: its PIN, or its password once mavio.dev asks for it. */
type Proof = { pin?: string; password?: string };

/**
 * The users the sign-in may switch to (docs/accounts.md §3.6, §4.4): the
 * shown standalone server's, or the members of the Mavio account's Home;
 * and switching to one.
 */
export function useSwitchUsers(server?: ServerEntry) {
  const servers = useServersStore();
  const signIn = useSignIn();
  const me = signIn?.kind === "mavioDev" ? signIn.account?.id : undefined;
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const standalone = useQuery({
    queryKey: serverKey(server?.id ?? "", "switchable", server?.userId),
    queryFn: () => servers.switchableUsers(server!),
    enabled: !me && !!server && server.mode !== "mavioDev",
    retry: false,
  });
  const home = useMavioHome();
  const switchTo = useMutation({
    mutationFn: async ({ user, pin, password }: { user: Switchable } & Proof) => {
      if (me) await servers.switchHomeMember(user.id, { pin, password });
      else await servers.switchUser(server!, user.id, pin);
    },
    // Everything answered was the previous user's; the member's servers are others.
    onSuccess: () => {
      if (!me) return queryClient.removeQueries({ queryKey: serverKey(server!.id) });
      queryClient.removeQueries();
      void navigate({ to: "/" });
    },
  });
  const users: Switchable[] = me
    ? (home.data?.home?.members ?? []).flatMap((m) =>
        m.account ? [{ id: m.account.id, name: m.account.displayName || m.account.userName, current: m.account.id === me, hasPin: m.hasPin }] : [],
      )
    : (standalone.data ?? []);
  return { users: users.length > 1 ? users : [], switchTo };
}

/**
 * Asks for the PIN of the user being switched to, or its password once
 * mavio.dev asks for it after too many wrong PINs, and switches.
 */
export function SwitchAsk({
  user,
  switchTo,
  onDone,
}: {
  user: Switchable;
  switchTo: ReturnType<typeof useSwitchUsers>["switchTo"];
  onDone: () => void;
}) {
  const refusal = homeSwitchRefusal(switchTo.error);
  const [password, setPassword] = useState(false);
  useEffect(() => {
    if (refusal === "password") setPassword(true);
  }, [refusal]);
  const error =
    !switchTo.error || refusal === "password" ? undefined
    : refusal === "pin" ? t("auth.wrongPin")
    : refusal === "wait" ? t("auth.tooManyPins")
    : errorMessage(switchTo.error);
  const cancel = () => (onDone(), switchTo.reset());
  const done = { onSuccess: onDone };
  if (!password) return <PinPad name={user.name} busy={switchTo.isPending} error={error} onCancel={cancel} onPin={(pin) => switchTo.mutate({ user, pin }, done)} />;
  return (
    <UntitledModal label={t("auth.enterPassword", { name: user.name })} width="pin" className="p-6 text-center" onClose={cancel}>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          switchTo.mutate({ user, password: String(new FormData(e.currentTarget).get("password")) }, done);
        }}
      >
        <Avatar name={user.name} size={56} className="mx-auto" />
        <h2 className="type-title3">{t("auth.enterPassword", { name: user.name })}</h2>
        <p className="type-footnote text-text-secondary">{t("auth.tooManyPinsPassword")}</p>
        <input name="password" type="password" required autoFocus aria-label={t("auth.password")} autoComplete="off" className="min-h-11 rounded-md border border-border bg-surface px-3 type-body text-on-background focus:border-focus focus:outline-none" />
        {error && <p className="type-footnote text-danger">{error}</p>}
        <div className="flex gap-3">
          <Button variant="secondary" className="flex-1" onClick={cancel}>
            {t("action.cancel")}
          </Button>
          <Button type="submit" className="flex-1" disabled={switchTo.isPending}>
            {t("auth.switchUser")}
          </Button>
        </div>
      </form>
    </UntitledModal>
  );
}

/**
 * The button with the user's avatar and name, which opens the user menu;
 * on the television, three dots beside the tabs instead.
 */
export function UserButton({
  compact = false,
  dots = false,
  placement = "above",
  musicServerId,
}: {
  compact?: boolean;
  dots?: boolean;
  placement?: "above" | "below";
  musicServerId?: string;
}) {
  const servers = useServersStore();
  const account = useAccount();
  const [open, setOpen] = useState(false);
  const { pathname } = useLocation();
  const inMusic = pathname === "/music" || pathname.startsWith("/music/");
  useEffect(() => setOpen(false), [pathname]);
  const { tv } = usePrefs();
  const full = useFullScreen();
  // Shortcuts are shown only where a keyboard can press them.
  const keys = useShortcutsShown();
  const shown = account.shown;
  const server = shown?.kind === "standalone" ? shown.servers[0] : undefined;
  const { users, switchTo } = useSwitchUsers(server);
  const [asking, setAsking] = useState<Switchable>();
  const manage = useMavioDevAccountUrl();
  if (!shown) return null;
  const trigger = (
    <button
      type="button"
      data-tv-dots={dots || undefined}
      aria-label={t("nav.userMenu", { name: account.name })}
      className={
        dots
          ? "tv-pill flex size-12 items-center justify-center rounded-full bg-surface-raised/60 text-text-secondary backdrop-blur-xl"
          : `flex items-center gap-2.5 rounded-[10px] text-left hover:bg-fill data-popup-open:bg-fill ${compact ? "size-9 justify-center" : "w-full p-2"}`
      }
    >
      {dots ? <Icon name="moreVertical" size={26} /> : <Avatar name={account.name} size={compact ? 28 : 32} />}
      {!compact && !dots && (
        <>
          <span className="min-w-0 flex-1">
            <span className="block truncate type-callout font-semibold">{account.name}</span>
            <span className="block truncate type-caption text-text-secondary">{account.line}</span>
          </span>
          <Icon name="selector" size={16} className="text-text-tertiary" />
        </>
      )}
    </button>
  );
  return (
    <>
      <Menu
        trigger={compact || dots ? <Tip label={account.name} side={compact ? "right" : "top"}>{trigger}</Tip> : trigger}
        side={placement === "above" ? "top" : "bottom"}
        align={placement === "above" ? "start" : "end"}
        width={tv ? "w-[400px]" : "w-[300px]"}
        label={t("nav.userMenu", { name: account.name })}
        open={open}
        onOpenChange={setOpen}
        start="[data-menu-start]"
      >
        <div className="flex items-center gap-3 px-2.5 py-2">
          <Avatar name={account.name} size={36} />
          <div className="min-w-0 flex-1">
            <div className="truncate type-headline">{account.name}</div>
            <div className="truncate type-footnote text-text-secondary">
              {shown.kind === "mavioDev" ? t("auth.mavioAccount") : t("auth.standaloneUser", { server: account.line })}
            </div>
          </div>
          <ThemeSwitch />
        </div>
        {users.length > 0 && (
          <>
            <MenuSeparator />
            <MenuLabel>{t("auth.switchUser")}</MenuLabel>
            {users.map((u) => (
              <MenuItem
                key={u.id}
                disabled={u.current || switchTo.isPending}
                closeOnClick={false}
                onClick={() => (u.hasPin ? (setOpen(false), setAsking(u)) : switchTo.mutate({ user: u }, { onSuccess: () => setOpen(false) }))}
                end={u.current ? <Icon name="check" size={16} className="text-accent-text" /> : u.hasPin && <Icon name="lock" size={14} className="text-text-tertiary" />}
              >
                <span className="flex items-center gap-2.5">
                  <Avatar name={u.name} size={24} />
                  <span className="min-w-0 flex-1 truncate">{u.name}</span>
                </span>
              </MenuItem>
            ))}
          </>
        )}
        <MenuSeparator />
        {inMusic ? (
          <MenuLink
            start
            icon="settings"
            to="/settings/$section"
            params={{ section: "music" }}
            search={musicServerId ? { server: musicServerId } : {}}
            shortcut={keys ? shortcutLabel("settings") : undefined}
          >
            {t("nav.settings")}
          </MenuLink>
        ) : (
          <MenuLink start icon="settings" to="/settings" shortcut={keys ? shortcutLabel("settings") : undefined}>
            {t("nav.settings")}
          </MenuLink>
        )}
        <MenuItem icon={tv ? "sidebar" : "television"} shortcut={keys ? shortcutLabel("tvMode") : undefined} onClick={() => setPrefs({ tv: !tv })}>
          {tv ? t("menu.standardMode") : t("menu.tvMode")}
        </MenuItem>
        {tv && (
          <MenuItem icon={full ? "exitFullScreen" : "fullScreen"} shortcut={keys ? shortcutLabel("fullScreen") : undefined} onClick={toggleFullScreen}>
            {full ? t("menu.exitFullScreen") : t("menu.fullScreen")}
          </MenuItem>
        )}
        {shown.kind === "mavioDev" ? (
          manage && (
            <MenuExternal icon="external" href={manage}>
              {t("menu.manageAccount")}
            </MenuExternal>
          )
        ) : (
          <MenuLink icon="server" to="/settings/$section" params={{ section: "account" }}>
            {t("menu.manageServers")}
          </MenuLink>
        )}
        <MenuSeparator />
        <MenuItem icon="signOut" onClick={() => void servers.signOut()}>
          {t("auth.signOut")}
        </MenuItem>
      </Menu>
      {asking && <SwitchAsk user={asking} switchTo={switchTo} onDone={() => setAsking(undefined)} />}
    </>
  );
}

const themes: { value: Appearance; icon: IconName; label: () => string }[] = [
  { value: "system", icon: "appearance", label: () => t("settings.system") },
  { value: "light", icon: "lightMode", label: () => t("settings.light") },
  { value: "dark", icon: "darkMode", label: () => t("settings.dark") },
];

/** The appearance, chosen beside the account's name: the system's, light or dark. */
function ThemeSwitch() {
  const { appearance } = usePrefs();
  return (
    <MenuChoice
      value={appearance}
      onChange={(v) => setPrefs({ appearance: v })}
      label={t("settings.appearance")}
      horizontal
      className="flex shrink-0 gap-0.5 rounded-full bg-fill p-0.5"
    >
      {themes.map((th) => (
        <MenuIconOption key={th.value} value={th.value} icon={th.icon} label={th.label()} />
      ))}
    </MenuChoice>
  );
}

/** The dialog asking for a user's four-digit PIN, with a keypad and the keyboard. */
export function PinPad({
  name,
  busy,
  error,
  onPin,
  onCancel,
}: {
  name: string;
  busy: boolean;
  error?: string;
  onPin: (pin: string) => void;
  onCancel: () => void;
}) {
  const [pin, setPin] = useState("");
  const press = useCallback(
    (k: string) => {
      if (busy) return;
      const next = k === "⌫" ? pin.slice(0, -1) : (pin + k).slice(0, 4);
      setPin(next);
      if (next.length === 4 && pin.length < 4) onPin(next);
    },
    [busy, pin, onPin],
  );
  // A wrong PIN clears the dots for another try.
  useEffect(() => {
    if (error) setPin("");
  }, [error]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (/^\d$/.test(e.key)) press(e.key);
      // On the television Back with no digit entered leaves, as Escape.
      else if (e.key === "Backspace" && pin === "" && prefs().tv) onCancel();
      else if (e.key === "Backspace") press("⌫");
      else return;
      e.preventDefault();
      e.stopImmediatePropagation();
    };
    document.addEventListener("keydown", key, true);
    return () => document.removeEventListener("keydown", key, true);
  }, [press, pin, onCancel]);
  return (
    <UntitledModal label={t("auth.enterPin", { name })} width="pin" className="p-6 text-center" onClose={onCancel}>
      <Avatar name={name} size={56} className="mx-auto" />
      <h2 className="mt-3 type-title3">{t("auth.enterPin", { name })}</h2>
      <div className="my-5 flex justify-center gap-4" aria-live="polite">
        {[0, 1, 2, 3].map((i) => (
          <span key={i} className={`h-3 w-3 rounded-full border-2 border-on-background ${i < pin.length ? "bg-on-background" : ""}`} />
        ))}
      </div>
      {error && <p className="-mt-2 mb-3 type-footnote text-danger">{error}</p>}
      <div className="grid grid-cols-3 gap-3">
        {["1", "2", "3", "4", "5", "6", "7", "8", "9", "", "0", "⌫"].map((k) =>
          // Cancel takes the keypad's empty corner, as on a phone's.
          k === "" ? (
            <button
              key="cancel"
              type="button"
              onClick={onCancel}
              className="mx-auto flex h-16 w-16 items-center justify-center rounded-full bg-fill type-callout hover:bg-fill-selected active:opacity-70"
            >
              {t("action.cancel")}
            </button>
          ) : (
            <button
              key={k}
              type="button"
              aria-label={k === "⌫" ? t("action.delete") : k}
              onClick={() => press(k)}
              className="mx-auto flex h-16 w-16 items-center justify-center rounded-full bg-fill type-title2 hover:bg-fill-selected active:opacity-70"
            >
              {k === "⌫" ? <Icon name="backspace" /> : k}
            </button>
          ),
        )}
      </div>
    </UntitledModal>
  );
}

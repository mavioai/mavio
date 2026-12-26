// The settings (docs/clients.md §6.3): the advanced tools, for
// administrators, each pinned to the app's sidebar; those of this browser, its
// appearance, TV mode, playback and the assistant; the account, on its own page under the
// user's card, with its credentials and the servers in their order; and
// those of a server, chosen above them with a Mavio account, the
// devices signed in to it as the user, adult content where the server has
// it and allows it the user and, for its administrators, its
// overview, general settings and users, the menus of media and of
// acquisition and downloads, AI, plugins, proxies, and the menu of
// monitoring and maintenance; and, for the other users the server allows,
// their own conversations with the AI models in AI's place. Wide windows show them beside their own sidebar, the menus
// opening in place; phones and televisions list them first, a menu as a
// list of its own.
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  errorMessage,
  type ServerEntry,
  serverKey,
  shareableUrl,
  useAdminServers,
  useAdultSettings,
  useAiConversationSettings,
  useJavState,
  useServers,
  useRevokeSession,
  useServersStore,
  useSessions,
  useSignedIn,
  useSignIn,
  useLocalization,
} from "@mavio/client-ts";
import { locales } from "@mavio/design/strings";
import { AdultPlacement } from "@mavio/proto/mavio/jav/v1/jav_pb";
import type { Session } from "@mavio/proto/mavio/session/v1/session_pb";
import { SubtitleMode, UserService } from "@mavio/proto/mavio/user/v1/user_pb";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Link, Navigate, useNavigate, useParams, useSearch } from "@tanstack/react-router";
import { type ReactNode, useState } from "react";

import { Tip } from "../controls/tooltip.tsx";
import { keepLanguage, locale, sharedLanguage, t } from "../i18n.ts";
import { Icon, type IconName } from "../icon.tsx";
import { SidebarResizer, sidebarWidth } from "../shell/sidebar.tsx";
import { type Appearance, qualities, setPrefs, usePrefs, useWidthClass } from "../prefs.ts";
import type { SettingsSearch } from "../search-params.ts";
import { SwitchAsk, useAccount, useMavioDevAccountUrl, useSwitchUsers } from "../shell/user-menu.tsx";
import { Avatar, Button, Field, Group, Row } from "../ui.tsx";
import { Pictures, Switch } from "../controls/inputs.tsx";
import { MultiSelect, Select } from "../controls/select.tsx";
import { GeneralSection } from "./admin/general.tsx";
import { IssuesSection } from "./issues.tsx";
import { LibrariesSection } from "./admin/libraries.tsx";
import { ActivitySection } from "./admin/activity.tsx";
import { OverviewSection } from "./admin/overview.tsx";
import { Page, SectionTrail, TitleAccessory, Trail } from "./admin/common.tsx";
import { TasksSection } from "./admin/tasks.tsx";
import { AcquisitionSection } from "./admin/acquisition.tsx";
import { StorageSection } from "./admin/storage.tsx";
import { SubtitlesSection } from "./admin/subtitles.tsx";
import { AiSection } from "./admin/ai.tsx";
import { ConversationsSection } from "./conversations.tsx";
import { AssistantPrefs } from "./assistant-settings.tsx";
import { AboutSection } from "./about.tsx";
import { SubtitleStyleGroups } from "./subtitle-style.tsx";
import { DownloadsSection } from "./admin/downloads.tsx";
import { WantedSection } from "./admin/wanted.tsx";
import { ApiKeysSection, BackupsSection, LogsSection } from "./admin/backups.tsx";
import { ProxiesSection } from "./admin/proxies.tsx";
import { TranscodingSection } from "./admin/transcoding.tsx";
import { UsersSection } from "./admin/users.tsx";
import { PluginsSection } from "./plugins.tsx";
import { MusicAccountsSection } from "./music-accounts.tsx";
import { RemoteDialog } from "./remote.tsx";
import { Security, SwitchUser } from "./security.tsx";
import { isMenu, isTool, type MenuId, menuOf, menuSections, toolLooks, tools } from "./settings-menus.ts";
import { IndexerSearch, PinButton } from "./indexer-search.tsx";
import { FriendsGroups, HomeGroups, MavioAccountGroups, SharingGroups, useHasMavioAccount, useManagedAccount } from "./mavio-account.tsx";

/** Where the settings are, which the pages of the sections read. */
export type { SettingsSearch } from "../search-params.ts";

type SectionId = "appearance" | "playback" | "assistant" | "account" | "home" | "friends" | "sharing" | "overview" | "activity" | "general" | "devices" | "music-accounts" | "adult" | "issues" | "libraries" | "users" | "transcoding" | "storage" | "acquisition" | "wanted" | "downloads" | "subtitles" | "ai" | "conversations" | "plugins" | "tasks" | "backups" | "logs" | "api-keys" | "proxies" | "indexer-search" | "about";

const sections: Record<SectionId, { icon: IconName; color: string; title: () => string; admin?: boolean; mavio?: boolean; full?: boolean; conversations?: boolean; adult?: boolean }> = {
  appearance: { icon: "appearance", color: "#5E5CE6", title: () => t("settings.appearance") },
  playback: { icon: "play", color: "#FF3B30", title: () => t("settings.playback") },
  assistant: { icon: "microphone", color: "#FF2D55", title: () => t("assistant.title") },
  account: { icon: "profile", color: "#FF9500", title: () => t("settings.account") },
  home: { icon: "home", color: "#FF9500", title: () => t("site.nav.home"), mavio: true },
  friends: { icon: "users", color: "#34C759", title: () => t("site.nav.friends"), mavio: true, full: true },
  sharing: { icon: "network", color: "#007AFF", title: () => t("settings.sharing"), mavio: true },
  overview: { icon: "server", color: "#8E8E93", title: () => t("settings.overview"), admin: true },
  activity: { icon: "activity", color: "#FF2D55", title: () => t("settings.activity"), admin: true },
  general: { icon: "settings", color: "#8E8E93", title: () => t("settings.general"), admin: true },
  devices: { icon: "devices", color: "#32ADE6", title: () => t("settings.devices") },
  "music-accounts": { icon: "music", color: "#FA2D48", title: () => t("settings.musicAccounts") },
  // Where the server has JAV and allows the user adult content.
  adult: { icon: "lock", color: "#FF3B30", title: () => t("settings.adult"), adult: true },
  issues: { icon: "error", color: "#FF9500", title: () => t("settings.issues") },
  libraries: { icon: "folder", color: "#007AFF", title: () => t("settings.libraries"), admin: true },
  users: { icon: "users", color: "#FF9500", title: () => t("settings.users"), admin: true },
  transcoding: { icon: "quality", color: "#FF2D55", title: () => t("settings.transcoding"), admin: true },
  storage: { icon: "server", color: "#30B0C7", title: () => t("settings.storage"), admin: true },
  acquisition: { icon: "downloads", color: "#34C759", title: () => t("settings.acquisition"), admin: true },
  wanted: { icon: "pending", color: "#FF3B30", title: () => t("settings.wanted"), admin: true },
  downloads: { icon: "downloads", color: "#34C759", title: () => t("settings.downloads"), admin: true },
  subtitles: { icon: "subtitles", color: "#FF9500", title: () => t("settings.subtitles"), admin: true },
  ai: { icon: "key", color: "#BF5AF2", title: () => t("settings.ai"), admin: true },
  // A user's own conversations, where they do not administer the server; its administrators have them in AI.
  conversations: { icon: "send", color: "#BF5AF2", title: () => t("settings.conversations"), conversations: true },
  backups: { icon: "folder", color: "#5856D6", title: () => t("settings.backups"), admin: true },
  logs: { icon: "info", color: "#8E8E93", title: () => t("settings.logs"), admin: true },
  "api-keys": { icon: "lock", color: "#636366", title: () => t("settings.apiKeys"), admin: true },
  proxies: { icon: "network", color: "#30B0C7", title: () => t("settings.proxies"), admin: true },
  plugins: { icon: "plugins", color: "#AF52DE", title: () => t("settings.plugins"), admin: true },
  tasks: { icon: "pending", color: "#5856D6", title: () => t("settings.tasks"), admin: true },
  "indexer-search": toolLooks["indexer-search"],
  about: { icon: "info", color: "#8E8E93", title: () => t("settings.about") },
};

const menus: Record<MenuId, { icon: IconName; color: string; title: () => string }> = {
  media: { icon: "movies", color: "#FF9F0A", title: () => t("settings.mediaMenu") },
  acquiring: { icon: "cloud", color: "#30D158", title: () => t("settings.acquisitionMenu") },
  maintenance: { icon: "admin", color: "#8E8E93", title: () => t("settings.maintenanceMenu") },
};

/** An entry of a group: a section, or a menu of sections. */
type Entry = SectionId | MenuId;

function lookOf(e: Entry) {
  return isMenu(e) ? menus[e] : sections[e];
}

/** The sections not of the server chosen: this device's, and the tools, which choose their servers themselves. */
const deviceSections: SectionId[] = ["appearance", "playback", "assistant", "account", "home", "friends", "sharing", "about", ...tools];

/**
 * The groups: the advanced tools, for administrators; this device's sections; and the server's, in
 * the order a server is set up and kept: the server and who reaches it, the
 * menus of its media and of acquiring media, what extends it and how it
 * reaches out, and the menu of watching over and maintaining it; then
 * About, in an About group, as the apps end their settings.
 */
const allGroups: { title?: () => string; entries: Entry[]; server?: boolean; tools?: boolean }[] = [
  { title: () => t("settings.advancedGroup"), entries: [...tools], tools: true },
  { title: () => t("settings.thisDevice"), entries: ["appearance", "playback", "assistant"] },
  // The Mavio account's, at mavio.dev.
  { title: () => t("settings.accountGroup"), entries: ["home", "friends", "sharing"] },
  { title: () => t("settings.serverGroup"), entries: ["overview", "general", "users", "devices", "music-accounts", "adult", "media", "acquiring", "ai", "conversations", "plugins", "proxies", "maintenance"], server: true },
  { title: () => t("settings.about"), entries: ["about"] },
];

/**
 * The server whose settings are shown, whether the user administers it, and whether that is known yet;
 * whether the user, not administering it, keeps conversations with the AI models there; and
 * whether it has JAV and allows the user adult content.
 */
export interface Chosen {
  server: ServerEntry;
  admin: boolean;
  known: boolean;
  conversations: boolean;
  adult: boolean;
}

/** The server chosen, else the one serving the web UI, else the first signed in to. */
function useChosen(): Chosen | undefined {
  const servers = useServersStore();
  const signedIn = useSignedIn();
  const admins = useAdminServers();
  const { server: id } = useSearch({ strict: false }) as SettingsSearch;
  const home = servers.homeServer();
  const server = signedIn.find((s) => s.id === id) ?? signedIn.find((s) => s.id === home?.id) ?? signedIn[0];
  // The user as useAdminServers asks for it, shared through the cache.
  const me = useQuery({
    queryKey: serverKey(server?.id ?? "", "currentUser", server?.userId),
    queryFn: async () => (await servers.client(UserService, server!).getCurrentUser({})).user ?? null,
    enabled: !!server,
    staleTime: 5 * 60_000,
    retry: false,
  });
  const ai = useAiConversationSettings(server);
  const jav = useJavState(server);
  const admin = !!server && admins.some((a) => a.id === server.id);
  return (
    server && {
      server,
      admin,
      known: me.isFetched && ai.isFetched && jav.isFetched,
      conversations: !admin && !!ai.data?.allowed,
      adult: !!jav.data?.available && !!jav.data.allowed,
    }
  );
}

/**
 * The groups, a server's administration only for its administrators; a
 * menu left with one section is that section, and one left with none is
 * not shown.
 */
function useGroups(chosen: Chosen | undefined) {
  const mavio = useHasMavioAccount();
  const managed = useManagedAccount();
  const shown = (id: SectionId) =>
    (!sections[id].admin || !!chosen?.admin) &&
    (!sections[id].mavio || mavio) &&
    (!sections[id].full || !managed) &&
    (!sections[id].conversations || !!chosen?.conversations) &&
    (!sections[id].adult || !!chosen?.adult);
  const administers = useAdminServers().length > 0;
  return allGroups
    .filter((g) => (!g.server || chosen) && (!g.tools || administers))
    .filter((g) => g.entries.some((e) => isMenu(e) || shown(e)))
    .map((g) => ({
      ...g,
      entries: g.entries.flatMap((e): Entry[] => {
        if (!isMenu(e)) return shown(e) ? [e] : [];
        const ids = menuItems(e, chosen);
        return ids.length > 1 ? [e] : ids;
      }),
    }));
}

/** A menu's sections shown to the user. */
function menuItems(menu: MenuId, chosen: Chosen | undefined): SectionId[] {
  return (menuSections[menu] as SectionId[]).filter((id) => !sections[id].admin || !!chosen?.admin);
}

type Groups = ReturnType<typeof useGroups>;

/** The menu a section is shown in, if it is in one. */
function shownMenuOf(groups: Groups, id: SectionId): MenuId | undefined {
  const menu = menuOf(id);
  return menu && groups.some((g) => g.entries.includes(menu)) ? menu : undefined;
}

function isSection(s: string | undefined): s is SectionId {
  return s !== undefined && Object.hasOwn(sections, s);
}

export function SettingsScreen() {
  const { section } = useParams({ strict: false }) as { section?: string };
  const search = useSearch({ strict: false }) as SettingsSearch;
  const width = useWidthClass();
  const prefs = usePrefs();
  const chosen = useChosen();
  const admins = useAdminServers();
  const groups = useGroups(chosen);
  // The servers moved to the account's page.
  if (section === "servers") return <Navigate to="/settings/$section" params={{ section: "account" }} replace />;
  // Subtitles and audio, and the subtitle style, were pages of their own.
  if (section === "subtitles-audio" || section === "subtitle-style") return <Navigate to="/settings/$section" params={{ section: "playback" }} replace />;
  if (section !== undefined && !isSection(section) && !isMenu(section)) return <Navigate to="/settings" replace />;
  // A server the user does not administer has no administration; wait
  // until the servers administered are known.
  if (isSection(section) && sections[section].admin && chosen && !chosen.admin && admins.length > 0) {
    return <Navigate to="/settings/$section" params={{ section: "devices" }} search={{ server: search.server }} replace />;
  }
  // An administrator's conversations are in AI; a user the server does not
  // allow them has none.
  if (section === "conversations" && chosen?.known && !chosen.conversations) {
    const to = chosen.admin ? "ai" : "devices";
    return <Navigate to="/settings/$section" params={{ section: to }} search={{ server: search.server, conversation: chosen.admin ? search.conversation : undefined }} replace />;
  }
  // Adult content shows only where the server has JAV and allows it the user.
  if (section === "adult" && chosen?.known && !chosen.adult) {
    return <Navigate to="/settings/$section" params={{ section: "devices" }} search={{ server: search.server }} replace />;
  }
  const compact = width === "compact" || prefs.tv;
  if (isMenu(section)) {
    // A menu is a list of its own on a phone and a television; a wide
    // window, opening menus in its sidebar, shows the menu's first section,
    // as does a menu left with one.
    if (!chosen?.known) return null;
    const ids = menuItems(section, chosen);
    if (compact && ids.length > 1) return <MenuList menu={section} ids={ids} chosen={chosen} />;
    return ids[0] ? (
      <Navigate to="/settings/$section" params={{ section: ids[0] }} search={{ server: search.server }} replace />
    ) : (
      <Navigate to="/settings" search={{ server: search.server }} replace />
    );
  }
  // A wide window shows a section beside the sidebar, Appearance where the
  // address names none, which the address names, for the section to stay
  // as the window narrows to the phone's layout.
  if (!compact && section === undefined) {
    return <Navigate to="/settings/$section" params={{ section: "appearance" }} search={search} replace />;
  }
  // A phone and a television show the list of sections, then a section in
  // its place; the television without a sidebar (docs/tv.md §6.6).
  if (compact && section === undefined) return <ProfileList groups={groups} />;
  const id = section ?? "appearance";
  const tv = prefs.tv;
  // The section stays where it is in the tree in both layouts, keeping
  // what it holds as the window crosses between them: the sidebar comes
  // and goes beside it, and where none shows, the section's page shows the
  // trail up and its title names the server chosen, as the sidebar would.
  const choice = compact && chosen && !deviceSections.includes(id) ? <ServerChoice chosen={chosen} section={id} place="title" /> : null;
  return (
    <div
      className={
        compact
          ? `mx-auto flex flex-col gap-4 px-margin pb-12 ${tv ? "max-w-3xl pt-16" : "max-w-xl pt-[calc(env(safe-area-inset-top)+12px)]"}`
          : "flex min-h-screen"
      }
    >
      {!compact && (
        <aside className="sticky top-0 h-screen shrink-0" style={{ width: sidebarWidth }}>
          <div className="flex h-full flex-col gap-4 overflow-y-auto border-r border-border bg-sidebar px-4 py-5">
            {/* Home, as on a phone: the settings' own pages lie between. */}
            <Link to="/" className="inline-flex items-center gap-1 self-start type-body text-accent-text">
              <Icon name="back" size={18} />
              {t("nav.home")}
            </Link>
            {/* The section's own title names the page, once it shows. */}
            <h1 data-title-later className="px-1 type-title1">{t("nav.settings")}</h1>
            <AccountCard active={id === "account"} />
            {groups.map((g, i) => (
              <nav key={i} aria-label={g.title?.()} className="flex flex-col gap-0.5">
                {g.title && <div className="px-2 pb-1 type-caption font-semibold text-text-tertiary">{g.title()}</div>}
                {g.server && chosen && <ServerChoice chosen={chosen} section={id} />}
                {g.entries.map((e) =>
                  isMenu(e) ? (
                    <SidebarMenu key={e} menu={e} ids={menuItems(e, chosen)} current={id} />
                  ) : (
                    <SidebarLink key={e} id={e} current={id} />
                  ),
                )}
              </nav>
            ))}
          </div>
          <SidebarResizer />
        </aside>
      )}
      <main className={compact ? "contents" : "min-w-0 flex-1 px-14 py-10"}>
        <div className={compact ? "contents" : "mx-auto max-w-[900px]"}>
          {/* The section's page shows the trail up, unless it names its own. */}
          <SectionTrail value={compact && !tv ? <Trail menu={shownMenuOf(groups, id)} /> : null}>
            <TitleAccessory value={choice}>
              <SectionView id={id} chosen={chosen} />
            </TitleAccessory>
          </SectionTrail>
        </div>
      </main>
    </div>
  );
}

/**
 * The choice of the server whose settings are shown, with a Mavio account
 * alone: a standalone server's user is signed in to one server. The server
 * serving the web UI is marked. In the sidebar; in a group, on a phone,
 * padded as the group's rows; or at the end of a section's title line
 * where no sidebar shows.
 */
function ServerChoice({ chosen, section, place = "sidebar" }: { chosen: Chosen; section?: SectionId; place?: "sidebar" | "group" | "title" }) {
  const servers = useServersStore();
  const signIn = useSignIn();
  const signedIn = useSignedIn();
  const navigate = useNavigate();
  if (signIn?.kind !== "mavioDev") return null;
  const home = servers.homeServer();
  return (
    <div className={place === "title" ? "flex max-w-[50%] shrink-0" : `flex flex-col ${place === "group" ? "px-4 py-2.5" : "pb-1.5"}`}>
      <Select
        // In the sidebar as wide and tall as its rows.
        className={place === "sidebar" ? "min-h-10 w-full rounded-[10px]!" : place === "group" ? "min-h-10 w-full" : undefined}
        quiet={place === "title"}
        value={chosen.server.id}
        label={t("settings.serverChoice")}
        options={signedIn.map((s) => ({ value: s.id, label: s.id === home?.id ? t("settings.thisServer", { name: s.name }) : s.name }))}
        // Another server's settings take the place of these, as a choice of the page.
        onChange={(server) =>
          void navigate(
            section
              ? { to: "/settings/$section", params: { section }, search: { server }, replace: true }
              : { to: "/settings", search: { server }, replace: true },
          )
        }
      />
    </div>
  );
}

/** A section's link in the sidebar; a tool's with its pin, shown while pinned or pointed at. */
function SidebarLink({ id, current }: { id: SectionId; current: SectionId }) {
  const search = useSearch({ strict: false }) as SettingsSearch;
  const pinned = usePrefs().pinned.includes(id);
  const link = (
    <Link
      to="/settings/$section"
      params={{ section: id }}
      search={{ server: search.server }}
      data-status={id === current ? "active" : undefined}
      aria-current={id === current ? "page" : undefined}
      className="flex min-h-10 cursor-default items-center gap-3 rounded-[10px] px-2 type-body hover:bg-fill data-[status=active]:bg-fill-selected"
    >
      <Tile id={id} />
      <span className="min-w-0 flex-1 truncate">{sections[id].title()}</span>
    </Link>
  );
  if (!isTool(id)) return link;
  return (
    <div className="group relative flex flex-col [&>a]:pe-8">
      {link}
      <PinButton id={id} className={`absolute end-2.5 top-1/2 -translate-y-1/2 ${pinned ? "" : "opacity-0 group-hover:opacity-100 focus-visible:opacity-100"}`} />
    </div>
  );
}

/**
 * A menu in the sidebar, opening in place to its sections: open while it
 * holds the section shown, until closed, and marked while closed over it.
 */
function SidebarMenu({ menu, ids, current }: { menu: MenuId; ids: SectionId[]; current: SectionId }) {
  const within = ids.includes(current);
  const [open, setOpen] = useState(within);
  // A section of the menu opened from elsewhere, as from a link, opens it.
  const [shown, setShown] = useState(current);
  if (shown !== current) {
    setShown(current);
    if (within && !open) setOpen(true);
  }
  return (
    <div className="flex flex-col gap-0.5">
      <button
        type="button"
        aria-expanded={open}
        data-status={within && !open ? "active" : undefined}
        onClick={() => setOpen(!open)}
        className="flex min-h-10 items-center gap-3 rounded-[10px] px-2 text-left type-body hover:bg-fill data-[status=active]:bg-fill-selected"
      >
        <Tile id={menu} />
        <span className="flex-1">{menus[menu].title()}</span>
        <Icon name="expand" size={16} className={`text-text-tertiary transition-transform ${open ? "" : "-rotate-90"}`} />
      </button>
      {open && (
        <div role="group" aria-label={menus[menu].title()} className="flex flex-col gap-0.5 pl-6">
          {ids.map((s) => (
            <SidebarLink key={s} id={s} current={current} />
          ))}
        </div>
      )}
    </div>
  );
}

/** An entry's icon on its colored tile. */
function Tile({ id }: { id: Entry }) {
  const look = lookOf(id);
  return (
    <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[7px] text-white" style={{ background: look.color }}>
      <Icon name={look.icon} fill size={17} />
    </span>
  );
}

/** An entry's row in a list, opening it. */
function EntryRow({ id }: { id: Entry }) {
  const search = useSearch({ strict: false }) as SettingsSearch;
  return (
    <Link to="/settings/$section" params={{ section: id }} search={{ server: search.server }} className="hover:tint">
      <Row label={lookOf(id).title()} leading={<Tile id={id} />}>
        <Icon name="forward" size={16} className="text-text-tertiary" />
      </Row>
    </Link>
  );
}

/** The user signed in. */
/** The user's card, opening the account's page. */
function AccountCard({ active = false }: { active?: boolean }) {
  const account = useAccount();
  return (
    <Link
      to="/settings/$section"
      params={{ section: "account" }}
      aria-current={active ? "page" : undefined}
      className={`flex cursor-default items-center gap-3 rounded-[14px] p-3 hover:tint ${active ? "bg-fill-selected" : "bg-surface"}`}
    >
      <Avatar name={account.name} size={44} />
      <div className="min-w-0">
        <div className="truncate type-headline">{account.name}</div>
        <div className="truncate type-footnote text-text-secondary">
          {account.shown?.kind === "mavioDev" ? t("auth.mavioAccount") : account.line}
        </div>
      </div>
    </Link>
  );
}

/** The phone's settings: the account, the users to switch to, the sections and signing out. */
function ProfileList({ groups }: { groups: Groups }) {
  const servers = useServersStore();
  const account = useAccount();
  const shown = account.shown;
  const chosen = useChosen();
  const tv = usePrefs().tv;
  return (
    <div className={`mx-auto flex min-h-screen flex-col gap-6 px-margin pb-12 ${tv ? "max-w-3xl pt-16" : "max-w-xl pt-[calc(env(safe-area-inset-top)+12px)]"}`}>
      {/* The remote's Back leaves the settings on the television. */}
      {!tv && (
        <Link to="/" className="inline-flex items-center gap-1 self-start type-body text-accent-text">
          <Icon name="back" size={18} />
          {t("nav.home")}
        </Link>
      )}
      <h1 className="type-display">{t("nav.settings")}</h1>
      <AccountCard />
      <Members server={shown?.kind === "standalone" ? shown.servers[0] : undefined} />
      {groups.map((g, i) => (
        <Group key={i} title={g.title?.()}>
          {g.server && chosen && <ServerChoice chosen={chosen} place="group" />}
          {g.entries.map((e) => (
            <EntryRow key={e} id={e} />
          ))}
        </Group>
      ))}
      {shown && (
        <Button variant="secondary" className="text-danger" onClick={() => void servers.signOut()}>
          {t("auth.signOut")}
        </Button>
      )}
    </div>
  );
}

/** The server's users, or the Home's members, as avatars, to switch to with their PIN. */
function Members({ server }: { server?: ServerEntry }) {
  const { users, switchTo } = useSwitchUsers(server);
  const [asking, setAsking] = useState<(typeof users)[number]>();
  if (users.length === 0) return null;
  return (
    <Group title={t("auth.switchUser")}>
      <div className="scroll-row flex gap-5 overflow-x-auto p-4">
        {users.map((u) => (
          <button
            key={u.id}
            type="button"
            disabled={u.current || switchTo.isPending}
            onClick={() => (u.hasPin ? setAsking(u) : switchTo.mutate({ user: u }))}
            className="flex w-16 shrink-0 flex-col items-center gap-1.5"
          >
            <span className={`relative rounded-full ${u.current ? "ring-2 ring-accent ring-offset-2 ring-offset-surface" : ""}`}>
              <Avatar name={u.name} size={56} />
              {u.hasPin && (
                <span className="absolute -right-0.5 -bottom-0.5 rounded-full bg-surface-overlay p-1">
                  <Icon name="lock" fill size={12} />
                </span>
              )}
            </span>
            <span className="w-full truncate text-center type-footnote">{u.name}</span>
          </button>
        ))}
      </div>
      {asking && <SwitchAsk user={asking} switchTo={switchTo} onDone={() => setAsking(undefined)} />}
    </Group>
  );
}

/**
 * A menu on a phone and a television: its sections, below a link back to
 * the list on a phone; the television's Back returns to the list.
 */
function MenuList({ menu, ids, chosen }: { menu: MenuId; ids: SectionId[]; chosen: Chosen }) {
  const tv = usePrefs().tv;
  return (
    <div className={`mx-auto flex min-h-screen flex-col gap-6 px-margin pb-12 ${tv ? "max-w-3xl pt-16" : "max-w-xl pt-[calc(env(safe-area-inset-top)+12px)]"}`}>
      {!tv && <Trail />}
      {/* The menus are the server's: their title names the server chosen. */}
      <div className="flex items-center gap-4">
        <h1 className="min-w-0 flex-1 type-display">{menus[menu].title()}</h1>
        <ServerChoice chosen={chosen} place="title" />
      </div>
      <Group>
        {ids.map((s) => (
          <EntryRow key={s} id={s} />
        ))}
      </Group>
    </div>
  );
}

function SectionView({ id, chosen }: { id: SectionId; chosen: Chosen | undefined }) {
  switch (id) {
    case "appearance":
      return <AppearanceSection />;
    case "playback":
      return <PlaybackSection />;
    case "assistant":
      return (
        <Section title={t("assistant.title")} message={t("assistant.settingsMessage")}>
          <AssistantPrefs key={chosen?.server.id} server={chosen?.server} />
        </Section>
      );
    case "home":
      return (
        <Section title={t("site.nav.home")} message={t("settings.homeMessage")}>
          <HomeGroups />
        </Section>
      );
    case "friends":
      return (
        <Section title={t("site.nav.friends")} message={t("settings.friendsMessage")}>
          <FriendsGroups />
        </Section>
      );
    case "sharing":
      return (
        <Section title={t("settings.sharing")} message={t("settings.sharingMessage")}>
          <SharingGroups />
        </Section>
      );
    case "account":
      return <AccountSection />;
    case "about":
      return <AboutSection />;
    case "overview":
      return chosen?.admin && <OverviewSection key={chosen.server.id} server={chosen.server} />;
    case "activity":
      return chosen?.admin && <ActivitySection key={chosen.server.id} server={chosen.server} />;
    case "general":
      return chosen?.admin && <GeneralSection key={chosen.server.id} server={chosen.server} />;
    case "acquisition":
      return chosen?.admin && <AcquisitionSection key={chosen.server.id} server={chosen.server} />;
    case "wanted":
      return chosen?.admin && <WantedSection key={chosen.server.id} server={chosen.server} />;
    case "downloads":
      return chosen?.admin && <DownloadsSection key={chosen.server.id} server={chosen.server} />;
    case "subtitles":
      return chosen?.admin && <SubtitlesSection key={chosen.server.id} server={chosen.server} />;
    case "ai":
      return chosen?.admin && <AiSection key={chosen.server.id} server={chosen.server} />;
    case "conversations":
      return chosen?.conversations && <ConversationsSection key={chosen.server.id} server={chosen.server} />;
    case "backups":
      return chosen?.admin && <BackupsSection key={chosen.server.id} server={chosen.server} />;
    case "logs":
      return chosen?.admin && <LogsSection key={chosen.server.id} server={chosen.server} />;
    case "api-keys":
      return chosen?.admin && <ApiKeysSection key={chosen.server.id} server={chosen.server} />;
    case "proxies":
      return chosen?.admin && <ProxiesSection key={chosen.server.id} server={chosen.server} />;
    case "storage":
      return chosen?.admin && <StorageSection key={chosen.server.id} server={chosen.server} />;
    case "transcoding":
      return chosen?.admin && <TranscodingSection key={chosen.server.id} server={chosen.server} />;
    case "tasks":
      return chosen?.admin && <TasksSection key={chosen.server.id} server={chosen.server} />;
    case "devices":
      return chosen && <DevicesSection key={chosen.server.id} server={chosen.server} admin={chosen.admin} />;
    case "music-accounts":
      return chosen && <MusicAccountsSection key={chosen.server.id} server={chosen.server} admin={chosen.admin} />;
    case "adult":
      return chosen?.adult && <AdultSection key={chosen.server.id} server={chosen.server} admin={chosen.admin} />;
    case "issues":
      return chosen && <IssuesSection key={chosen.server.id} server={chosen.server} />;
    case "libraries":
      return chosen?.admin && <LibrariesSection key={chosen.server.id} server={chosen.server} />;
    case "users":
      return chosen?.admin && <UsersSection key={chosen.server.id} server={chosen.server} />;
    case "plugins":
      return chosen?.admin && <PluginsSection key={chosen.server.id} server={chosen.server} />;
    case "indexer-search":
      return <IndexerSearch />;
  }
}

/** A section's title, the line under it and its groups. */
function Section({ title, message, children }: { title: string; message?: ReactNode; children: ReactNode }) {
  return (
    <Page title={title} message={message}>
      {children}
    </Page>
  );
}

const themes: { value: Appearance; label: () => string }[] = [
  { value: "system", label: () => t("settings.system") },
  { value: "light", label: () => t("settings.light") },
  { value: "dark", label: () => t("settings.dark") },
];

function AppearanceSection() {
  const prefs = usePrefs();
  return (
    <Section title={t("settings.appearance")} message={t("settings.appearanceMessage")}>
      <Pictures
        value={prefs.appearance}
        label={t("settings.appearance")}
        options={themes.map((th) => th.value)}
        onChange={(appearance) => setPrefs({ appearance })}
        className="grid grid-cols-3 gap-4"
        draw={(theme, on) => (
          <>
            <ThemePreview theme={theme} on={on} />
            <span className={`type-callout ${on ? "font-semibold" : "text-text-secondary"}`}>{themes.find((th) => th.value === theme)?.label()}</span>
          </>
        )}
      />
      <Group footer={t("settings.languageNote")}>
        <Row label={t("settings.language")}>
          <Select
            value={sharedLanguage ?? prefs.language}
            label={t("settings.language")}
            options={[
              { value: "system" as const, label: t("settings.systemLanguage") },
              ...locales.map((l) => ({ value: l, label: new Intl.DisplayNames([l], { type: "language" }).of(l) ?? l })),
            ]}
            onChange={(language) => {
              // The strings and formats are chosen as the page loads.
              if (sharedLanguage) keepLanguage(language);
              else setPrefs({ language });
              location.reload();
            }}
          />
        </Row>
      </Group>
      <Group footer={t("settings.tvModeNote")}>
        <Row label={t("settings.tvMode")} detail={t("settings.tvModeMessage")}>
          <Switch on={prefs.tv} label={t("settings.tvMode")} onChange={(tv) => setPrefs({ tv })} />
        </Row>
      </Group>
    </Section>
  );
}

/** A small window in a theme; System shows both halves. */
function ThemePreview({ theme, on }: { theme: Appearance; on: boolean }) {
  const pane = (dark: boolean) => (
    <div className={`flex h-full flex-1 gap-1.5 p-2 ${dark ? "bg-[#1C1C1E]" : "bg-[#F2F2F7]"}`}>
      <div className={`w-1/4 rounded-[4px] ${dark ? "bg-[#2C2C2E]" : "bg-white"}`} />
      <div className="flex flex-1 flex-col gap-1.5">
        <div className="h-1/2 rounded-[4px] bg-gradient-to-br from-[#FFD34E] via-[#FF9A2E] to-[#F0412F]" />
        <div className={`h-1.5 w-2/3 rounded-full ${dark ? "bg-[#3A3A3C]" : "bg-[#D1D1D6]"}`} />
      </div>
    </div>
  );
  return (
    <div
      className={`flex aspect-[16/10] w-full overflow-hidden rounded-[12px] border ${on ? "border-accent ring-2 ring-accent" : "border-border"}`}
    >
      {theme === "system" ? (
        <>
          {pane(false)}
          {pane(true)}
        </>
      ) : (
        pane(theme === "dark")
      )}
    </div>
  );
}

/** A part of a page under its own heading. */
/**
 * Playback: this device's quality and autoplay, then the account's
 * languages and when subtitles show, then how subtitles look.
 */
function PlaybackSection() {
  const prefs = usePrefs();
  const signedIn = useSignedIn();
  return (
    <Section title={t("settings.playback")} message={t("settings.playbackMessage")}>
      <Group>
        <Row label={t("settings.maxQuality")}>
          <Select
            value={prefs.quality}
            label={t("settings.maxQuality")}
            options={qualities.map((q) => ({ value: q.value, label: q.label() }))}
            onChange={(quality) => setPrefs({ quality })}
          />
        </Row>
        <Row label={t("settings.autoplayNext")}>
          <Switch on={prefs.autoplayNext} label={t("settings.autoplayNext")} onChange={(autoplayNext) => setPrefs({ autoplayNext })} />
        </Row>
      </Group>
      {signedIn.length > 0 && (
        <>
          <LanguagesGroup />
          <SubtitleStyleGroups />
        </>
      )}
    </Section>
  );
}

const subtitleModes: { value: SubtitleMode; label: () => string }[] = [
  { value: SubtitleMode.UNSPECIFIED, label: () => t("settings.subtitleModeDefault") },
  { value: SubtitleMode.ALWAYS, label: () => t("settings.subtitleModeAlways") },
  { value: SubtitleMode.FOREIGN, label: () => t("settings.subtitleModeForeign") },
  { value: SubtitleMode.SMART, label: () => t("settings.subtitleModeSmart") },
  { value: SubtitleMode.FORCED, label: () => t("settings.subtitleModeForced") },
  { value: SubtitleMode.NONE, label: () => t("settings.subtitleModeNone") },
];

/** Names languages in the UI's language. */
const languageNames = new Intl.DisplayNames([locale], { type: "language", fallback: "code" });

/**
 * The user's languages and when subtitles show, read from the first
 * server signed in to and saved to each of them as they change.
 */
function LanguagesGroup() {
  const servers = useServersStore();
  const signedIn = useSignedIn();
  const first = signedIn[0];
  const me = useQuery({
    queryKey: serverKey(first?.id ?? "", "currentUser", first?.userId),
    queryFn: async () => (await servers.client(UserService, first!).getCurrentUser({})).user,
    enabled: !!first,
  });
  const { languages } = useLocalization(first!);
  const prefs = me.data?.playbackPreferences;
  const saving = useMutation({
    mutationFn: async (p: { audioLanguages?: string[]; subtitleLanguages?: string[]; secondarySubtitleLanguages?: string[]; subtitleMode?: SubtitleMode }) => {
      const next = {
        audioLanguages: prefs?.audioLanguages ?? [],
        subtitleLanguages: prefs?.subtitleLanguages ?? [],
        secondarySubtitleLanguages: prefs?.secondarySubtitleLanguages ?? [],
        subtitleMode: prefs?.subtitleMode ?? SubtitleMode.UNSPECIFIED,
        playDefaultAudioTrack: prefs?.playDefaultAudioTrack ?? true,
        ...p,
      };
      await Promise.all(signedIn.map((s) => servers.client(UserService, s).updatePlaybackPreferences({ playbackPreferences: next })));
      await me.refetch();
    },
  });
  if (!me.data) return null;
  // The languages offered by their ISO 639-2 codes, as streams carry them.
  const options = languages
    .filter((l) => l.threeLetterCode)
    .map((l) => {
      let label = l.name;
      try {
        label = languageNames.of(l.code) || l.name;
      } catch {
        // A code Intl does not take keeps the server's name.
      }
      return { value: l.threeLetterCode, label };
    })
    // Codes of one language, as a macrolanguage's, are offered once.
    .filter((o, i, all) => all.findIndex((x) => x.label === o.label || x.value === o.value) === i)
    .sort((a, b) => a.label.localeCompare(b.label, locale));
  const picker = (label: string, value: string[], none: string, save: (v: string[]) => void) => (
    <Row label={label}>
      <MultiSelect value={value} options={options} none={none} label={label} disabled={saving.isPending} onChange={save} className="max-w-64" />
    </Row>
  );
  return (
    <Group
      title={t("settings.languagesSubtitles")}
      footer={saving.error ? <span className="text-danger">{errorMessage(saving.error)}</span> : t("settings.languagesOrderHint")}
    >
      {picker(t("settings.audioLanguages"), prefs?.audioLanguages ?? [], t("settings.audioLanguagesDefault"), (audioLanguages) => saving.mutate({ audioLanguages }))}
      {picker(t("settings.subtitleLanguages"), prefs?.subtitleLanguages ?? [], t("settings.subtitleLanguagesApp"), (subtitleLanguages) => saving.mutate({ subtitleLanguages }))}
      {picker(t("settings.secondarySubtitleLanguages"), prefs?.secondarySubtitleLanguages ?? [], t("settings.secondaryNone"), (secondarySubtitleLanguages) =>
        saving.mutate({ secondarySubtitleLanguages }),
      )}
      <Row label={t("settings.subtitleMode")}>
        <Select
          value={String(prefs?.subtitleMode ?? SubtitleMode.UNSPECIFIED)}
          label={t("settings.subtitleMode")}
          options={subtitleModes.map((m) => ({ value: String(m.value), label: m.label() }))}
          onChange={(v) => saving.mutate({ subtitleMode: Number(v) as SubtitleMode })}
        />
      </Row>
    </Group>
  );
}

/** The servers in the user's order, each with its address, moved up and down. */
function ServersGroup() {
  const servers = useServersStore();
  const list = useServers();
  const account = useAccount();
  const [copied, setCopied] = useState<string>();
  const move = (i: number, by: number) => {
    const ids = list.map((s) => s.id);
    [ids[i], ids[i + by]] = [ids[i + by], ids[i]];
    servers.order(ids);
  };
  return (
    <Group title={t("auth.servers")} footer={account.shown?.kind === "mavioDev" ? t("settings.serversMavioMessage") : t("settings.serversMessage")}>
      {list.map((s, i) => {
        const shared = shareableUrl(s);
        return (
          <Row
            key={s.id}
            label={s.name}
            leading={
              <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[9px] bg-fill type-headline">
                {[...s.name][0]?.toUpperCase()}
              </span>
            }
            wrap
            detail={
              s.token ? (
                <>
                  {t("auth.signedInAs", { name: s.userName })} · <span className="break-all">{shared}</span>
                  {s.url !== shared && <span className="block break-all">{t("settings.reachedAt", { url: s.url })}</span>}
                </>
              ) : (
                t("auth.unreachable")
              )
            }
          >
            <div className="flex items-center gap-0.5">
              {list.length > 1 && (
                <>
                  <IconButton icon="expand" className="rotate-180" label={t("auth.moveUp")} disabled={i === 0} onClick={() => move(i, -1)} />
                  <IconButton icon="expand" label={t("auth.moveDown")} disabled={i === list.length - 1} onClick={() => move(i, 1)} />
                </>
              )}
              {shared && (
                <IconButton
                  icon={copied === s.id ? "check" : "copy"}
                  label={t("settings.copyAddress")}
                  onClick={() => void navigator.clipboard?.writeText(shared).then(() => setCopied(s.id))}
                />
              )}
            </div>
          </Row>
        );
      })}
    </Group>
  );
}

function IconButton({
  icon,
  label,
  className,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & { icon: IconName; label: string }) {
  return (
    <Tip label={label}>
      <button
        type="button"
        aria-label={label}
        {...props}
        className="flex h-9 w-9 items-center justify-center rounded-lg text-text-secondary hover:bg-fill hover:text-on-background disabled:opacity-30 disabled:hover:bg-transparent"
      >
        <Icon name={icon} size={18} className={className} />
      </button>
    </Tip>
  );
}

function AccountSection() {
  const account = useAccount();
  const shown = account.shown;
  const manage = useMavioDevAccountUrl();
  if (!shown) return null;
  if (shown.kind === "mavioDev") {
    return (
      <Section title={t("settings.account")} message={t("settings.mavioAccountWebMessage")}>
        <Group>
          <Row label={account.name} detail={account.line} leading={<Avatar name={account.name} size={44} />}>
            {manage && (
              <a href={manage} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1.5 type-body text-accent-text">
                {t("settings.manageAtMavio")}
                <Icon name="external" size={16} />
              </a>
            )}
          </Row>
        </Group>
        <MavioAccountGroups />
        <ServersGroup />
      </Section>
    );
  }
  const server = shown.servers[0];
  return (
    <Section title={t("settings.account")} message={t("settings.standaloneAccountMessage", { name: server.userName, server: server.name })}>
      <SwitchUser server={server} />
      <Security server={server} />
      <AuthorizeDevice server={server} />
      <ServersGroup />
    </Section>
  );
}

/** Signs in another device showing a Quick Connect code, as the user of a standalone server. */
function AuthorizeDevice({ server }: { server: ServerEntry }) {
  const servers = useServersStore();
  const [code, setCode] = useState("");
  const [state, setState] = useState<{ ok?: boolean; error?: string }>({});
  return (
    <Group title={t("auth.authorizeDevice")}>
      <form
        className="flex flex-wrap items-end gap-3 p-4"
        onSubmit={(e) => {
          e.preventDefault();
          setState({});
          servers
            .authorizeQuickConnect(server, code)
            .then(() => (setState({ ok: true }), setCode("")))
            .catch((err: unknown) => setState({ error: errorMessage(err) }));
        }}
      >
        <div className="w-40">
          <Field
            label={t("auth.quickConnect")}
            value={code}
            onChange={(e) => setCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
            inputMode="numeric"
            placeholder="000000"
            className="font-mono"
          />
        </div>
        <Button type="submit" disabled={code.length < 6}>
          {t("auth.authorize")}
        </Button>
        {state.ok && <p className="w-full type-callout text-text-secondary">{t("auth.authorized")}</p>}
        {state.error && <p className="w-full type-callout text-danger">{state.error}</p>}
      </form>
    </Group>
  );
}

const when = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });

/**
 * The sessions of the user on the server chosen, to sign one out or control one online (§6.3.23),
 * those hiding adult content marked; an administrator hides or shows it on each (§6.3.35).
 */
function DevicesSection({ server, admin }: { server: ServerEntry; admin: boolean }) {
  const sessions = useSessions(server);
  const revoke = useRevokeSession(server);
  const jav = useJavState(server);
  const adult = useAdultSettings(server).deviceHidden;
  const [controlling, setControlling] = useState<string>();
  const detailOf = (s: Session) => {
    const playing = s.nowPlaying?.item;
    return [
      s.client,
      playing ? t("remote.playing", { name: playing.name }) : s.online ? t("remote.online") : s.lastSeenTime && when.format(timestampDate(s.lastSeenTime)),
      s.hideAdult && t("settings.deviceHidesAdult"),
    ]
      .filter(Boolean)
      .join(" · ");
  };
  return (
    <Section title={t("settings.devices")} message={t("settings.devicesMessage")}>
      <Group>
        {(sessions.data ?? []).map((s) => (
          <Row
            key={s.id}
            label={s.deviceName || s.client || "—"}
            leading={
              <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[9px] bg-fill">
                <Icon name="devices" size={20} />
              </span>
            }
            detail={detailOf(s)}
          >
            {admin && jav.data?.available && (
              <Button
                variant="plain"
                disabled={adult.isPending}
                onClick={() => adult.mutate({ sessionId: s.id, hidden: !s.hideAdult })}
              >
                {s.hideAdult ? t("settings.deviceShowAdult") : t("settings.deviceHideAdult")}
              </Button>
            )}
            {s.current ? (
              <span className="type-callout text-text-secondary">{t("settings.thisBrowser")}</span>
            ) : (
              <>
                {s.online && (
                  <Button variant="plain" onClick={() => setControlling(s.id)}>
                    {t("remote.control")}
                  </Button>
                )}
                <Button variant="plain" className="text-danger" disabled={revoke.isPending} onClick={() => revoke.mutate(s.id)}>
                  {t("auth.signOut")}
                </Button>
              </>
            )}
          </Row>
        ))}
      </Group>
      {controlling && <RemoteDialog server={server} sessionId={controlling} onClose={() => setControlling(undefined)} />}
      {(sessions.error || revoke.error || adult.error) && (
        <p className="type-callout text-danger">{errorMessage(sessions.error ?? revoke.error ?? adult.error)}</p>
      )}
    </Section>
  );
}

const placements: { value: AdultPlacement; label: () => string; detail?: () => string }[] = [
  { value: AdultPlacement.HIDDEN, label: () => t("settings.adultHidden") },
  { value: AdultPlacement.UNSPECIFIED, label: () => t("settings.adultSeparate"), detail: () => t("settings.adultSeparateDetail") },
  { value: AdultPlacement.MIXED, label: () => t("settings.adultMixed"), detail: () => t("settings.adultMixedDetail") },
];

/**
 * Where adult content shows for the user on the server chosen, saved as it
 * is chosen, and whether this device hides it from whoever uses it: a user
 * not administering the server turns that on alone (§6.3.35). While the
 * device hides it, the placement shows but is not chosen.
 */
function AdultSection({ server, admin }: { server: ServerEntry; admin: boolean }) {
  const jav = useJavState(server);
  const { placement, deviceHidden } = useAdultSettings(server);
  const state = jav.data;
  if (!state) return null;
  const hidden = deviceHidden.isPending ? deviceHidden.variables.hidden : state.deviceHidden;
  const chosen = placement.isPending ? placement.variables : state.placement;
  const locked = hidden && !admin;
  const error = placement.error ?? deviceHidden.error;
  return (
    <Section title={t("settings.adult")} message={t("settings.adultMessage")}>
      <Group title={t("settings.adultPlacement")} footer={hidden ? t("settings.adultHiddenOnDevice") : undefined}>
        {placements.map((p) => (
          <button
            key={p.value}
            type="button"
            aria-pressed={chosen === p.value}
            disabled={hidden || placement.isPending}
            className="text-start enabled:hover:tint disabled:opacity-50"
            onClick={() => chosen !== p.value && placement.mutate(p.value)}
          >
            <Row label={p.label()} detail={p.detail?.()}>
              <span className="w-5 shrink-0 text-accent">{chosen === p.value && <Icon name="check" size={20} />}</span>
            </Row>
          </button>
        ))}
      </Group>
      <Group>
        <Row
          label={t("settings.hideAdultOnDevice")}
          detail={admin ? t("settings.hideAdultOnDeviceAdminDetail") : t("settings.hideAdultOnDeviceDetail")}
          wrap
        >
          <Switch
            on={hidden}
            label={t("settings.hideAdultOnDevice")}
            disabled={locked || deviceHidden.isPending}
            onChange={(on) => deviceHidden.mutate({ hidden: on })}
          />
        </Row>
      </Group>
      {error && <p className="type-callout text-danger">{errorMessage(error)}</p>}
    </Section>
  );
}

// The shell of the web UI (docs/clients.md §6.3), chosen by the window's
// width: a tab bar below 600 px, a rail with the sidebar over the content
// up to 840 px, and the sidebar beside the content from there, collapsible
// to the rail. TV mode replaces them with the television layout. Sign-in,
// setup, the player and the settings bring their own.
import { useDiscovery, useEvents, useLibraries, useMusicDiscovery, useServersStore, useSignIn } from "@mavio/client-ts";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { Link, Navigate, Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";

import { AssistantButton, AssistantProvider } from "../assistant/panel.tsx";
import { MusicPlayerProvider } from "../music/music-context.tsx";
import { useEventHub } from "../events.tsx";
import { discoverLanguage, t } from "../i18n.ts";
import { toggleFullScreen } from "../fullscreen.ts";
import { Icon, type IconName } from "../icon.tsx";
import { shortcutOf } from "../keys.ts";
import { Wordmark } from "../logo.tsx";
import { setPrefs, usePrefs, useWidthClass } from "../prefs.ts";
import { RemoteCommands } from "../screens/remote.tsx";
import { GroupIndicator } from "../screens/syncplay.tsx";
import { SyncPlayProvider } from "../syncplay.tsx";
import { BackButton, PhoneBack } from "./back-button.tsx";
import { SidebarPanel, SidebarResizer, sidebarWidth } from "./sidebar.tsx";
import { useTvBack } from "./back.ts";
import { useTvFocus } from "./focus.ts";
import { PageTitle } from "./page-title.tsx";
import { isTabPlace, usePlace, usePlaceLink, usePlaces } from "./places.ts";
import { useUpScroll } from "./up.ts";
import { useSpatialNavigation } from "./spatial.ts";
import { TvShell } from "./tv.tsx";
import { TvKeyboard } from "./tv-keyboard.tsx";
import { useAccount } from "./user-menu.tsx";

export function Shell() {
  const { tv } = usePrefs();
  return (
    <SyncPlayProvider>
      <AssistantProvider>
        <MusicPlayerProvider>
          {/* The television's focus is kept by its own rules (focus.ts). */}
          <PageTitle moveFocus={!tv} />
          <Content />
          <RemoteCommands />
          {/* The television's is in its navigation bar (tv.tsx). */}
          {!tv && <GroupIndicator />}
          {tv && <TvKeyboard />}
        </MusicPlayerProvider>
      </AssistantProvider>
    </SyncPlayProvider>
  );
}

function Content() {
  const servers = useServersStore();
  const signIn = useSignIn();
  const { pathname, href } = useLocation();
  const prefs = usePrefs();
  const width = useWidthClass();
  // A tab playing keeps the session's events from a tab coming to the front.
  useEvents(useEventHub().emit, () => location.pathname.includes("/play/"));
  useShortcuts(prefs.tv);
  const bare = ["/sign-in", "/setup", "/auth/callback", "/invite"].includes(pathname);
  // On the television, focus moves with the arrows on every page, and Back
  // goes up a level on every page but signing in's, the settings' and the
  // player's included.
  useSpatialNavigation(prefs.tv);
  useTvFocus(prefs.tv);
  useUpScroll();
  usePlaces(width === "compact");
  useTvBack(prefs.tv && !bare);

  // A Mavio account follows the servers it reaches, as it opens.
  const account = signIn?.account?.id;
  useEffect(() => {
    if (account) servers.sync().catch(() => {});
  }, [servers, account]);

  // Signing in replaces the page asked for, and opens it after.
  if (!signIn && !bare) return <Navigate to="/sign-in" search={{ redirect: href === "/" ? undefined : href }} replace />;
  if (bare || pathname.includes("/play/")) return <Outlet />;
  if (pathname.startsWith("/settings")) return <Outlet />;
  if (prefs.tv) return <TvShell />;
  return <NormalShell width={width} />;
}

/**
 * The shortcuts of keys.ts: search, the settings, TV mode, and full screen
 * with the browser's own keys, which the page takes so that its menus
 * know it is in full screen.
 */
function useShortcuts(tv: boolean) {
  const navigate = useNavigate();
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const s = shortcutOf(e);
      if (s === "search") {
        // The sidebar's field where it shows, else the Search page.
        const box = document.querySelector<HTMLInputElement>("[data-search-box]");
        if (box) box.focus();
        else void navigate({ to: "/search" });
      }
      else if (s === "settings") void navigate({ to: "/settings" });
      else if (s === "tvMode") setPrefs({ tv: !tv });
      else if (s === "fullScreen") toggleFullScreen();
      else return;
      e.preventDefault();
    };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [navigate, tv]);
}

/**
 * The phone's layout or the wider one around the page, which stays as the
 * window crosses from one to the other: the page keeps what it holds.
 */
function NormalShell({ width }: { width: ReturnType<typeof useWidthClass> }) {
  const compact = width === "compact";
  // The tab bar shows on the places alone; a page opened from one has Back.
  const tabs = compact && isTabPlace(useLocation().pathname);
  return (
    <div
      className={
        tabs
          ? "flex min-h-screen flex-col pb-[calc(88px+env(safe-area-inset-bottom))]"
          : compact
            ? "flex min-h-screen flex-col pb-[env(safe-area-inset-bottom)]"
            : "flex min-h-screen"
      }
    >
      {compact ? <CompactHeader /> : <Sidebar overlay={width === "medium"} />}
      {/* A column filling the window's height, which a page loading centers its indicator in. */}
      <main className={compact ? "flex flex-1 flex-col" : "flex min-w-0 flex-1 flex-col"}>
        {!compact && <BackButton />}
        <Outlet />
      </main>
      {tabs && <TabBar />}
    </div>
  );
}

/**
 * The sidebar beside the content. Up to 840 px the sidebar is a rail whose
 * toggle lays the full sidebar over the content; wider, the toggle
 * collapses it to the rail and is remembered.
 */
function Sidebar({ overlay }: { overlay: boolean }) {
  const prefs = usePrefs();
  const [over, setOver] = useState(false);
  const { pathname } = useLocation();
  useEffect(() => setOver(false), [pathname, overlay]);
  const rail = overlay || !prefs.sidebar;
  return (
    <>
      <aside
        className="sticky top-0 h-screen shrink-0"
        style={{ width: rail ? "var(--mavio-layout-rail)" : sidebarWidth }}
      >
        <SidebarPanel rail={rail} onToggle={() => (overlay ? setOver(true) : setPrefs({ sidebar: !prefs.sidebar }))} />
        {!rail && <SidebarResizer />}
      </aside>
      {over && (
        <div className="fixed inset-0 z-40 bg-scrim" onPointerDown={(e) => e.target === e.currentTarget && setOver(false)}>
          <aside className="h-full shadow-level3" style={{ width: sidebarWidth }}>
            <SidebarPanel rail={false} onToggle={() => setOver(false)} />
          </aside>
        </div>
      )}
    </>
  );
}

const allTabs: { to: "/" | "/libraries" | "/music" | "/discover"; icon: IconName; label: () => string }[] = [
  { to: "/", icon: "home", label: () => t("nav.home") },
  { to: "/libraries", icon: "movies", label: () => t("nav.libraries") },
  { to: "/music", icon: "music", label: () => t("music.title") },
  { to: "/discover", icon: "discover", label: () => t("nav.discover") },
];

/**
 * The phone's top, clear as iOS's: the wordmark, or Back on a page opened
 * from another, the assistant bare and, on the places alone, as the tab bar,
 * search bare and the user's avatar on a circle of the tab bar's glass,
 * opening the settings. Over a hero reaching
 * up under it they are white; once the page scrolls under it, glass that
 * fades out downward keeps them readable.
 */
function CompactHeader() {
  const account = useAccount();
  const link = usePlaceLink();
  const { scrolled, overHero } = useHeaderBackdrop();
  // Search and the avatar are the places' alone, as the tab bar.
  const place = isTabPlace(useLocation().pathname);
  return (
    <header className={`sticky top-0 z-20 flex h-13 items-center justify-between px-margin pt-[env(safe-area-inset-top)] ${overHero ? "text-white" : ""}`}>
      <div
        aria-hidden
        className={`pointer-events-none absolute inset-x-0 top-0 -bottom-5 -z-10 bg-gradient-to-b from-background/90 via-background/70 to-transparent backdrop-blur-md backdrop-saturate-[1.8] transition-opacity duration-200 [mask-image:linear-gradient(to_bottom,black_60%,transparent)] ${scrolled && !overHero ? "opacity-100" : "opacity-0"}`}
      />
      <PhoneBack fallback={<Wordmark height={20} />} />
      <div className="flex items-center gap-1">
        {place && (
          <Link to="/search" {...link("/search")} aria-label={t("nav.search")} className={`flex size-9 items-center justify-center rounded-full hover:bg-fill ${overHero ? "" : "data-[status=active]:text-accent-text data-place:text-accent-text"}`}>
            {({ isActive }) => <Icon name="search" fill={isActive || link("/search")["data-place"]} size={22} />}
          </Link>
        )}
        <AssistantButton className="flex size-9 items-center justify-center rounded-full hover:bg-fill" />
        {place && (
          <Link
            to="/settings"
            aria-label={t("nav.settings")}
            className="ml-1 flex size-9 items-center justify-center rounded-full bg-[var(--tabbar-glass)] type-headline text-on-background shadow-[var(--tabbar-shadow)] backdrop-blur-[var(--tabbar-blur)] backdrop-saturate-[1.8]"
          >
            {[...account.name][0]?.toUpperCase()}
          </Link>
        )}
      </div>
    </header>
  );
}

/**
 * What lies under the phone's header: whether the page is scrolled from its
 * top, and whether a hero reaching up under it still shows there.
 */
function useHeaderBackdrop() {
  const [state, setState] = useState({ scrolled: false, overHero: false });
  const { pathname } = useLocation();
  useEffect(() => {
    const on = () => {
      const hero = document.querySelector("[data-hero]");
      const overHero = !!hero && hero.getBoundingClientRect().bottom > 52;
      const scrolled = scrollY > 0;
      setState((s) => (s.scrolled === scrolled && s.overHero === overHero ? s : { scrolled, overHero }));
    };
    on();
    // The hero comes once Home's sections do.
    const seen = new MutationObserver(on);
    seen.observe(document.body, { childList: true, subtree: true });
    addEventListener("scroll", on, { passive: true });
    return () => {
      seen.disconnect();
      removeEventListener("scroll", on);
    };
  }, [pathname]);
  return state;
}

/** The phone's tabs, below: a pill of glass floating over the page. */
function TabBar() {
  // Discover is a tab where a server discovers; Music where a server has music libraries or online music plugins.
  const discovers = !!useDiscovery(discoverLanguage).server;
  const libraries = useLibraries();
  const hasOnlineMusic = useMusicDiscovery(discoverLanguage).available;
  const hasMusic = hasOnlineMusic || libraries.some((s) => s.libraries.some((l) => l.kind === LibraryKind.MUSIC));
  const tabs = allTabs.filter((d) => (d.to !== "/discover" || discovers) && (d.to !== "/music" || hasMusic));
  // Each tab keeps the pages opened from it.
  const link = usePlaceLink();
  const place = usePlace();
  return (
    <nav
      aria-label={t("nav.navigation")}
      className="fixed inset-x-margin bottom-[max(12px,env(safe-area-inset-bottom))] z-20 mx-auto flex max-w-md gap-1 rounded-full border border-[var(--tabbar-edge)] bg-[var(--tabbar-glass)] p-1 shadow-[var(--tabbar-shadow)] backdrop-blur-[var(--tabbar-blur)] backdrop-saturate-[1.8]"
    >
      {tabs.map((d) => (
        <Link
          key={d.to}
          to={d.to}
          activeOptions={{ exact: d.to === "/" }}
          {...link(d.to)}
          className="flex min-h-13 flex-1 flex-col items-center justify-center gap-0.5 rounded-full type-caption text-on-background transition-colors data-[status=active]:bg-fill-selected data-[status=active]:font-semibold data-[status=active]:text-accent-text data-place:bg-fill-selected data-place:font-semibold data-place:text-accent-text"
        >
          {({ isActive }) => (
            <>
              <Icon name={d.icon} fill={isActive || place === d.to} size={22} />
              {d.label()}
            </>
          )}
        </Link>
      ))}
    </nav>
  );
}

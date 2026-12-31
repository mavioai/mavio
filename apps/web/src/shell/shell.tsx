// The shell of the web UI (docs/clients.md §6.3), chosen by the window's
// width: a tab bar below 600 px, a rail with the sidebar over the content
// up to 840 px, and the sidebar beside the content from there, collapsible
// to the rail. TV mode replaces them with the television layout. Sign-in,
// setup, the player and the settings bring their own.
import { useAdminServers, useDiscovery, useEvents, useLibraries, useMusicDiscovery, useServersStore, useSignIn } from "@mavio/client-ts";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { Link, Navigate, Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";

import { AssistantButton, AssistantProvider } from "../assistant/panel.tsx";
import { MusicPlayerProvider } from "../music/music-context.tsx";
import { PhotoProvider } from "../photos/photo-context.tsx";
import { useEventHub } from "../events.tsx";
import { discoverLanguage, t } from "../i18n.ts";
import { toggleFullScreen } from "../fullscreen.ts";
import { Icon, type IconName } from "../icon.tsx";
import { shortcutOf } from "../keys.ts";
import { Mark } from "../logo.tsx";
import { setPrefs, usePrefs, useWidthClass } from "../prefs.ts";
import { RemoteCommands } from "../screens/remote.tsx";
import { GroupIndicator } from "../screens/syncplay.tsx";
import { SyncPlayProvider } from "../syncplay.tsx";
import { BackButton, PhoneBack } from "./back-button.tsx";
import { isMusicPathname, isPhotosPathname, ModeSwitchButton, SidebarPanel, SidebarResizer, sidebarWidth } from "./sidebar.tsx";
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
          <PhotoProvider>
            {/* The television's focus is kept by its own rules (focus.ts). */}
            <PageTitle moveFocus={!tv} />
            <Content />
            <RemoteCommands />
            {/* The television's is in its navigation bar (tv.tsx). */}
            {!tv && <GroupIndicator />}
            {tv && <TvKeyboard />}
          </PhotoProvider>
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
  const bare = ["/sign-in", "/setup", "/auth/callback", "/invite"].includes(pathname) || pathname.startsWith("/s/p/");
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

const videoTabs: { to: "/" | "/libraries" | "/discover"; icon: IconName; label: () => string }[] = [
  { to: "/", icon: "home", label: () => t("nav.home") },
  { to: "/libraries", icon: "movies", label: () => t("nav.libraries") },
  { to: "/discover", icon: "discover", label: () => t("nav.discover") },
];

const musicTabs: { to: "/music" | "/music/charts" | "/music/liked" | "/music/library"; icon: IconName; label: () => string }[] = [
  { to: "/music", icon: "discover", label: () => t("music.tabExplore") },
  { to: "/music/charts", icon: "music", label: () => t("music.chartsHeading") },
  { to: "/music/liked", icon: "favorite", label: () => t("music.likedSongs") },
  { to: "/music/library", icon: "playlists", label: () => t("music.myLibrary") },
];

const photosTabs: { to: "/photos" | "/photos/explore" | "/photos/albums" | "/photos/sharing"; icon: IconName; label: () => string }[] = [
  { to: "/photos", icon: "photos", label: () => t("photos.timeline") },
  { to: "/photos/explore", icon: "search", label: () => t("photos.explore") },
  { to: "/photos/albums", icon: "collections", label: () => t("photos.albums") },
  { to: "/photos/sharing", icon: "share", label: () => t("photos.sharing") },
];

/**
 * The phone's top, clear as iOS's: the M mark, or Back on a page opened
 * from another, the Video/Music switch, assistant, search and avatar.
 */
function CompactHeader() {
  const account = useAccount();
  const link = usePlaceLink();
  const { scrolled, overHero } = useHeaderBackdrop();
  const { pathname } = useLocation();
  const inMusic = isMusicPathname(pathname);
  const inPhotos = isPhotosPathname(pathname);
  const libraries = useLibraries();
  const hasMusic =
    useMusicDiscovery(discoverLanguage).available ||
    libraries.some((s) => s.libraries.some((l) => l.kind === LibraryKind.MUSIC || l.kind === LibraryKind.MUSIC_VIDEOS));
  const showPhotos =
    libraries.some((s) => s.libraries.some((l) => l.kind === LibraryKind.PHOTOS || l.kind === LibraryKind.HOME_VIDEOS)) ||
    useAdminServers().length > 0;
  const place = isTabPlace(pathname);
  const searchTo = inMusic ? "/music/search" : inPhotos ? "/photos/explore" : "/search";
  return (
    <header className={`sticky top-0 z-20 flex h-13 items-center justify-between px-margin pt-[env(safe-area-inset-top)] ${overHero ? "text-white" : ""}`}>
      <div
        aria-hidden
        className={`pointer-events-none absolute inset-x-0 top-0 -bottom-5 -z-10 bg-gradient-to-b from-background/90 via-background/70 to-transparent backdrop-blur-md backdrop-saturate-[1.8] transition-opacity duration-200 [mask-image:linear-gradient(to_bottom,black_60%,transparent)] ${scrolled && !overHero ? "opacity-100" : "opacity-0"}`}
      />
      <PhoneBack fallback={<Mark size={24} />} />
      <div className="flex items-center gap-1">
        {place && (
          <Link
            to={searchTo}
            {...link(searchTo)}
            aria-label={t("nav.search")}
            className={`flex size-9 items-center justify-center rounded-full hover:bg-fill ${overHero ? "" : "data-[status=active]:text-accent-text data-place:text-accent-text"}`}
          >
            {({ isActive }) => <Icon name="search" fill={isActive || link(searchTo)["data-place"]} size={22} />}
          </Link>
        )}
        <ModeSwitchButton tip="bottom" showMusic={hasMusic} showPhotos={showPhotos} className="flex size-9 items-center justify-center rounded-full hover:bg-fill" />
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
  const { pathname } = useLocation();
  const inMusic = isMusicPathname(pathname);
  const inPhotos = isPhotosPathname(pathname);
  const discovers = !!useDiscovery(discoverLanguage).server;
  const [moreOpen, setMoreOpen] = useState(false);
  useEffect(() => setMoreOpen(false), [pathname]);
  const tabs = inMusic
    ? musicTabs
    : inPhotos
      ? photosTabs
      : videoTabs.filter((d) => d.to !== "/discover" || discovers);
  const link = usePlaceLink();
  const place = usePlace();
  return (
    <>
      {inPhotos && moreOpen && (
        <div
          className="fixed inset-0 z-30 flex items-end bg-black/55 backdrop-blur-xs"
          onClick={() => setMoreOpen(false)}
        >
          <div
            className="w-full rounded-t-3xl border-t border-border bg-surface-raised px-5 pt-4 pb-[calc(88px+env(safe-area-inset-bottom))] shadow-level3"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-3 flex items-center justify-between">
              <span className="type-headline font-semibold">More in Photos</span>
              <button type="button" onClick={() => setMoreOpen(false)} className="rounded-lg p-1.5 hover:bg-fill">
                <Icon name="close" size={18} />
              </button>
            </div>
            <div className="grid grid-cols-3 gap-2 text-xs">
              {(
                [
                  ["/photos/map", "map", "Map"],
                  ["/photos/places", "discover", "Places"],
                  ["/photos/people", "profile", "People"],
                  ["/photos/memories", "sparkles", "Memories"],
                  ["/photos/favorites", "favorite", "Favorites"],
                  ["/photos/recently-added", "activity", "Recent"],
                  ["/photos/tags", "filter", "Tags"],
                  ["/photos/archive", "disk", "Archive"],
                  ["/photos/folders", "folder", "Folders"],
                  ["/photos/utilities", "sparkles", "Utilities"],
                  ["/photos/settings", "settings", "Settings"],
                ] as const
              ).map(([to, icon, label]) => (
                <Link
                  key={to}
                  to={to}
                  className="flex flex-col items-center gap-1.5 rounded-2xl bg-fill/70 py-3 font-medium hover:bg-fill"
                >
                  <Icon name={icon} size={20} className="text-accent-text" />
                  <span>{label}</span>
                </Link>
              ))}
            </div>
          </div>
        </div>
      )}
      <nav
        aria-label={t("nav.navigation")}
        className="fixed inset-x-margin bottom-[max(12px,env(safe-area-inset-bottom))] z-20 mx-auto flex max-w-md gap-1 rounded-full border border-[var(--tabbar-edge)] bg-[var(--tabbar-glass)] p-1 shadow-[var(--tabbar-shadow)] backdrop-blur-[var(--tabbar-blur)] backdrop-saturate-[1.8]"
      >
        {tabs.map((d) => (
          <Link
            key={d.to}
            to={d.to}
            activeOptions={{ exact: d.to === "/" || d.to === "/music" || d.to === "/photos" }}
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
        {inPhotos && (
          <button
            type="button"
            onClick={() => setMoreOpen((v) => !v)}
            className={`flex min-h-13 flex-1 flex-col items-center justify-center gap-0.5 rounded-full type-caption transition-colors ${
              moreOpen ? "bg-fill-selected font-semibold text-accent-text" : "text-on-background"
            }`}
          >
            <Icon name="more" size={22} />
            More
          </button>
        )}
      </nav>
    </>
  );
}

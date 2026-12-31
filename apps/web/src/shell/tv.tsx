// The television layout (docs/tv.md), the same as on tvOS and
// Android TV: tabs in a pill at the top, the SyncPlay group, the assistant
// and the user menu's dots at the right, and focus moved with the arrow keys.
import { useAdminServers, useDiscovery, useLibraries } from "@mavio/client-ts";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { Link, Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useSyncExternalStore } from "react";

import { AssistantButton } from "../assistant/panel.tsx";
import { discoverLanguage, t } from "../i18n.ts";
import { GroupIndicator } from "../screens/syncplay.tsx";
import { UserButton } from "./user-menu.tsx";

const allTabs: { to: "/" | "/libraries" | "/photos" | "/discover" | "/search"; label: () => string }[] = [
  { to: "/", label: () => t("nav.home") },
  { to: "/libraries", label: () => t("nav.libraries") },
  { to: "/photos", label: () => t("nav.spacePhotos") },
  { to: "/discover", label: () => t("nav.discover") },
  { to: "/search", label: () => t("nav.search") },
];

export function TvShell() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  // Discover is a tab where a server discovers; Photos is gated on photo libraries or admin.
  const discovers = !!useDiscovery(discoverLanguage).server;
  const libraries = useLibraries();
  const showPhotos =
    libraries.some((s) => s.libraries.some((l) => l.kind === LibraryKind.PHOTOS || l.kind === LibraryKind.HOME_VIDEOS)) ||
    useAdminServers().length > 0;
  const tabs = allTabs.filter((d) => (d.to !== "/discover" || discovers) && (d.to !== "/photos" || showPhotos));
  // On a tab's own page, as on tvOS, focusing another tab opens it in its
  // place, so that Back never steps through the tabs; deeper pages leave the
  // tabs to select, so that moving up does not leave them.
  // Search opens only when selected everywhere, since its page hides the tabs.
  const onTab = tabs.some((d) => d.to === pathname);
  const search = pathname === "/search";
  // A title's details and a library fill the screen without the tabs, the
  // library under its name, as do a discovered title and a catalog; back
  // leaves them.
  const details = pathname.includes("/item/") || pathname.includes("/title/");
  const library = pathname.includes("/library/") || pathname.includes("/discover/");
  // Home's hero reaches the top of the screen, behind the tabs.
  const behind = pathname === "/";
  const scrolled = useScrolled();
  return (
    <div className="flex min-h-screen flex-col">
      {!search && !details && !library && (
        <header className="pointer-events-none fixed inset-x-0 top-0 z-30 flex items-center justify-center px-margin pt-8 pb-6">
          {/* Scrolled content passes under the tabs, never through them. */}
          <div
            aria-hidden
            className={`absolute inset-0 bg-background transition-opacity duration-200 ${scrolled ? "opacity-100" : "opacity-0"}`}
          />
          <div data-focus-region="tabs" className="relative flex w-full items-center justify-center">
            <nav data-tv-tabs aria-label={t("nav.navigation")} className="pointer-events-auto flex gap-1 rounded-full bg-surface-raised/60 p-1.5 backdrop-blur-xl">
              {tabs.map((d) => (
                <Link
                  key={d.to}
                  to={d.to}
                  activeOptions={{ exact: d.to === "/" }}
                  onFocus={() => onTab && d.to !== pathname && d.to !== "/search" && void navigate({ to: d.to, replace: true })}
                  className="tv-pill rounded-full px-7 py-2.5 type-headline text-text-secondary data-[status=active]:bg-fill-selected data-[status=active]:text-on-background"
                >
                  {d.label()}
                </Link>
              ))}
            </nav>
            {/* The SyncPlay group while in one, the assistant and the user menu's dots, at the screen's right, centered on the tabs. */}
            <div className="pointer-events-auto absolute right-0 flex items-center gap-2">
              <GroupIndicator tv />
              <AssistantButton size={26} className="tv-pill flex size-12 items-center justify-center rounded-full bg-surface-raised/60 text-text-secondary backdrop-blur-xl" />
              <UserButton dots placement="below" />
            </div>
          </div>
        </header>
      )}
      {/* Pages keep their own spacing below, to which the television adds its overscan's; a page loading centers its indicator on the screen. */}
      <main className={`flex flex-1 flex-col pb-6 has-[>[data-loading]]:p-0 ${behind || details ? "" : search || library ? "pt-12" : "pt-32"}`}>
        <Outlet />
      </main>
    </div>
  );
}

function subscribeScroll(l: () => void) {
  window.addEventListener("scroll", l, { passive: true });
  return () => window.removeEventListener("scroll", l);
}

/** Whether the page has scrolled from its top. */
function useScrolled(): boolean {
  return useSyncExternalStore(subscribeScroll, () => window.scrollY > 0);
}

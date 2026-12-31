// The sidebar of the desktop layout (docs/clients.md §6.3): compact Mavio M
// mark, Video/Music mode switcher, voice assistant, search, mode-specific
// navigation (Video libraries vs dedicated Music space with synced playlists),
// and the user button at its foot. Collapsed, it becomes a rail of icons.
import {
  formatPhotoBytes,
  isUnauthenticated,
  type ServerEntry,
  sizedMusicCover,
  useAdminServers,
  useDiscovery,
  useLibraries,
  useManageOnlinePlaylist,
  useMusicDiscovery,
  useOnlineMusicHome,
  useOnlineUserLibrary,
  usePhotoStorageStats,
  usePhotoUserSettings,
  usePlaylists,
  useServersStore,
} from "@mavio/client-ts";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { PlaylistService } from "@mavio/proto/mavio/library/v1/playlist_pb";
import type { OnlineMusicPlaylist } from "@mavio/proto/mavio/music/v1/music_pb";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useLocation, useNavigate } from "@tanstack/react-router";
import { type ReactNode, useEffect, useRef, useState } from "react";

import { AssistantButton } from "../assistant/panel.tsx";
import { Sheet } from "../controls/dialog.tsx";
import { Menu, MenuChoice, MenuOption } from "../controls/menu.tsx";
import { input } from "../controls/styles.ts";
import { Tip } from "../controls/tooltip.tsx";
import { discoverLanguage, t } from "../i18n.ts";
import { Icon, type IconName } from "../icon.tsx";
import { shortcutLabel, useShortcutsShown } from "../keys.ts";
import { Mark } from "../logo.tsx";
import { useMusicPlayer } from "../music/music-context.tsx";
import { usePhotoSpace } from "../photos/photo-context.tsx";
import { prefs, setPrefs, sidebarWidths, usePrefs } from "../prefs.ts";
import { isTool, toolLooks } from "../screens/settings-menus.ts";
import { Artwork, Button, libraryIcon, libraryName } from "../ui.tsx";
import { usePlaceLink } from "./places.ts";
import { UserButton } from "./user-menu.tsx";

// Remember the last visited route in each top-level space so switching
// Video / Music / Photos returns cleanly to where the user was.
let lastVideoHref = "/";
let lastMusicHref = "/music";
let lastPhotosHref = "/photos";

export type SpaceKind = "video" | "music" | "photos";

export function isMusicPathname(pathname: string): boolean {
  return pathname === "/music" || pathname.startsWith("/music/");
}

export function isPhotosPathname(pathname: string): boolean {
  return pathname === "/photos" || pathname.startsWith("/photos/");
}

export function spaceOfPathname(pathname: string): SpaceKind {
  if (isMusicPathname(pathname)) return "music";
  if (isPhotosPathname(pathname)) return "photos";
  return "video";
}

/**
 * Top-left 3-way popover menu switching between Video, Music, and Photos
 * spaces (docs/clients.md §6.3, docs/photos.md §8).
 */
export function ModeSwitchButton({
  tip = "bottom",
  className,
  showMusic = true,
  showPhotos = true,
}: {
  tip?: "bottom" | "right";
  className?: string;
  showMusic?: boolean;
  showPhotos?: boolean;
}) {
  const navigate = useNavigate();
  const { pathname, href } = useLocation();
  const current = spaceOfPathname(pathname);

  useEffect(() => {
    if (pathname.startsWith("/settings") || pathname.includes("/play/") || pathname.startsWith("/s/p/")) return;
    if (current === "music") lastMusicHref = href;
    else if (current === "photos") lastPhotosHref = href;
    else lastVideoHref = href;
  }, [current, href, pathname]);

  const currentIcon: IconName = current === "music" ? "music" : current === "photos" ? "photos" : "movies";
  const onSelectSpace = (next: SpaceKind) => {
    if (next === current) return;
    const dest = next === "music" ? lastMusicHref : next === "photos" ? lastPhotosHref : lastVideoHref;
    void navigate({ to: dest });
  };

  return (
    <Menu
      gutter
      side={tip === "right" ? "bottom" : "bottom"}
      align="start"
      width="w-48"
      label={t("nav.switchSpace")}
      trigger={
        <button
          type="button"
          aria-label={t("nav.switchSpace")}
          title={t("nav.switchSpace")}
          data-mode-switch
          className={className ?? headerButton}
        >
          <Icon name={currentIcon} size={18} />
        </button>
      }
    >
      <MenuChoice<SpaceKind> value={current} onChange={onSelectSpace} label={t("nav.switchSpace")}>
        <MenuOption value="video">
          <span className="flex items-center gap-2">
            <Icon name="movies" size={16} className="text-text-secondary" />
            <span>{t("nav.spaceVideo")}</span>
          </span>
        </MenuOption>
        {showMusic && (
          <MenuOption value="music">
            <span className="flex items-center gap-2">
              <Icon name="music" size={16} className="text-text-secondary" />
              <span>{t("nav.spaceMusic")}</span>
            </span>
          </MenuOption>
        )}
        {showPhotos && (
          <MenuOption value="photos">
            <span className="flex items-center gap-2">
              <Icon name="photos" size={16} className="text-text-secondary" />
              <span>{t("nav.spacePhotos")}</span>
            </span>
          </MenuOption>
        )}
      </MenuChoice>
    </Menu>
  );
}

/** The sidebar's panel, expanded or as a rail; onToggle expands or collapses it. */
export function SidebarPanel({ rail, onToggle }: { rail: boolean; onToggle: () => void }) {
  const { pathname } = useLocation();
  const inMusic = isMusicPathname(pathname);
  const inPhotos = isPhotosPathname(pathname);
  const libraries = useLibraries();
  const onlineMusic = useMusicDiscovery(discoverLanguage);
  const hasLocalMusic = libraries.some((s) =>
    s.libraries.some((l) => l.kind === LibraryKind.MUSIC || l.kind === LibraryKind.MUSIC_VIDEOS),
  );
  const hasLocalMusicVideos = libraries.some((s) => s.libraries.some((l) => l.kind === LibraryKind.MUSIC_VIDEOS));
  const hasMusic = onlineMusic.available || hasLocalMusic;
  const hasPhotoLibraries = libraries.some((s) =>
    s.libraries.some((l) => l.kind === LibraryKind.PHOTOS || l.kind === LibraryKind.HOME_VIDEOS),
  );
  const several = libraries.length > 1;
  const discovers = !!useDiscovery(discoverLanguage).server;
  const shortcuts = useShortcutsShown();
  const administers = useAdminServers().length > 0;
  const showPhotos = hasPhotoLibraries || administers;
  const tools = usePrefs().pinned.filter(isTool);
  const pinned = administers ? tools : [];
  const link = usePlaceLink();

  const musicServer =
    onlineMusic.server ??
    libraries.find((s) => s.libraries.some((l) => l.kind === LibraryKind.MUSIC || l.kind === LibraryKind.MUSIC_VIDEOS))?.server;
  const userLib = useOnlineUserLibrary(musicServer, "", discoverLanguage, inMusic && !!musicServer);
  const myPlaylists = userLib.data?.myPlaylists ?? [];
  const savedPlaylists = userLib.data?.savedPlaylists ?? [];

  return (
    <nav
      aria-label={t("nav.navigation")}
      className="flex h-full flex-col border-r border-border bg-sidebar"
    >
      <div className={`flex h-14 shrink-0 items-center ${rail ? "justify-center" : "justify-between pr-2.5 pl-4"}`}>
        {!rail && (
          <Link
            to={inMusic ? "/music" : inPhotos ? "/photos" : "/"}
            aria-label="Mavio"
            className="flex items-center gap-2 rounded-lg p-1 transition-opacity hover:opacity-85"
          >
            <Mark size={24} />
          </Link>
        )}
        <div className="flex items-center gap-0.5">
          {!rail && <ModeSwitchButton tip="bottom" showMusic={hasMusic} showPhotos={showPhotos} className={headerButton} />}
          {!rail && <AssistantButton size={20} tip="bottom" className={headerButton} />}
          <Tip label={rail ? t("nav.expandSidebar") : t("nav.collapseSidebar")} side={rail ? "right" : "bottom"}>
            <button
              type="button"
              onClick={onToggle}
              aria-label={rail ? t("nav.expandSidebar") : t("nav.collapseSidebar")}
              className={headerButton}
            >
              <Icon name="sidebar" size={18} />
            </button>
          </Tip>
        </div>
      </div>

      {inMusic ? (
        <MusicSidebarBody
          rail={rail}
          shortcut={shortcuts ? shortcutLabel("search") : undefined}
          link={link}
          hasMusic={hasMusic}
          hasLocalMusicVideos={hasLocalMusicVideos}
          musicServer={musicServer}
          myPlaylists={myPlaylists}
          savedPlaylists={savedPlaylists}
        />
      ) : inPhotos ? (
        <PhotosSidebarBody rail={rail} link={link} hasMusic={hasMusic} showPhotos={showPhotos} />
      ) : (
        <div className={`flex min-h-0 flex-1 flex-col overflow-y-auto pb-2 *:shrink-0 ${rail ? "items-center gap-2 px-2" : "gap-0.5 px-2.5"}`}>
          {rail ? (
            <>
              <ModeSwitchButton tip="right" showMusic={hasMusic} showPhotos={showPhotos} className={itemClass(true)} />
              <NavItem rail to="/search" icon="search" label={t("nav.search")} link={link} />
              <AssistantButton size={20} tip="right" className={itemClass(true)} />
            </>
          ) : (
            <SearchBox shortcut={shortcuts ? shortcutLabel("search") : undefined} />
          )}
          <NavItem rail={rail} to="/" icon="home" label={t("nav.home")} exact link={link} />
          {discovers && <NavItem rail={rail} to="/discover" icon="discover" label={t("nav.discover")} link={link} />}
          {pinned.length > 0 &&
            (rail ? (
              <div className="my-1 h-px w-8 bg-border" />
            ) : (
              <div className="px-2.5 pt-4 pb-1 type-caption font-semibold text-text-tertiary">{t("nav.features")}</div>
            ))}
          {pinned.map((id) => (
            <Tip key={id} label={toolLooks[id].title()} side="right" disabled={!rail}>
              <Link to="/tools/$tool" params={{ tool: id }} {...link(`/tools/${id}`)} aria-label={rail ? toolLooks[id].title() : undefined} className={itemClass(rail)}>
                <span className="flex size-6 shrink-0 items-center justify-center rounded-md text-white" style={{ background: toolLooks[id].color }}>
                  <Icon name={toolLooks[id].icon} fill size={15} />
                </span>
                {!rail && <span className="truncate">{toolLooks[id].title()}</span>}
              </Link>
            </Tip>
          ))}
          {rail ? (
            <div className="my-1 h-px w-8 bg-border" />
          ) : (
            <div className="px-2.5 pt-4 pb-1 type-caption font-semibold text-text-tertiary">{t("nav.libraries")}</div>
          )}
          {libraries.map(({ server, libraries: list }) => (
            <div key={server.id} className={`flex flex-col ${rail ? "items-center gap-2" : "gap-0.5"}`}>
              {several && list.length > 0 && !rail && (
                <div className="truncate px-2.5 pt-2 pb-0.5 type-caption text-text-tertiary">{server.name}</div>
              )}
              {list
                .filter(
                  (l) =>
                    l.kind !== LibraryKind.MUSIC &&
                    l.kind !== LibraryKind.MUSIC_VIDEOS &&
                    l.kind !== LibraryKind.PHOTOS &&
                    l.kind !== LibraryKind.HOME_VIDEOS,
                )
                .map((l) => (
                  <Tip key={l.id} label={several ? `${libraryName(l)} · ${server.name}` : libraryName(l)} side="right" disabled={!rail}>
                    <Link
                      to="/s/$serverId/library/$libraryId"
                      params={{ serverId: server.id, libraryId: l.id }}
                      {...link(`/s/${server.id}/library/${l.id}`)}
                      aria-label={rail ? libraryName(l) : undefined}
                      className={itemClass(rail)}
                    >
                      <Icon name={libraryIcon(l.kind)} size={20} className="shrink-0" />
                      {!rail && <span className="truncate">{libraryName(l)}</span>}
                    </Link>
                  </Tip>
                ))}
            </div>
          ))}
        </div>
      )}

      <div className={`shrink-0 ${rail ? "flex justify-center py-2" : "p-1.5"}`}>
        <UserButton compact={rail} musicServerId={musicServer?.id} />
      </div>
    </nav>
  );
}

/** Dedicated Music space sidebar with music search, primary sections, and synced playlists. */
function MusicSidebarBody({
  rail,
  shortcut,
  link,
  hasMusic,
  hasLocalMusicVideos,
  musicServer,
  myPlaylists,
  savedPlaylists,
}: {
  rail: boolean;
  shortcut?: string;
  link: ReturnType<typeof usePlaceLink>;
  hasMusic: boolean;
  hasLocalMusicVideos: boolean;
  musicServer?: ServerEntry;
  myPlaylists: OnlineMusicPlaylist[];
  savedPlaylists: OnlineMusicPlaylist[];
}) {
  const navigate = useNavigate();
  const player = useMusicPlayer();
  const servers = useServersStore();
  const qc = useQueryClient();
  const [mavioOpen, setMavioOpen] = useState(true);
  const [mineOpen, setMineOpen] = useState(true);
  const [savedOpen, setSavedOpen] = useState(true);
  const [creating, setCreating] = useState(false);
  const [creatingMavio, setCreatingMavio] = useState(false);
  const [newName, setNewName] = useState("");
  const [mavioName, setMavioName] = useState("");
  const [mavioBusy, setMavioBusy] = useState(false);
  const [targetPlugin, setTargetPlugin] = useState("");
  const homeQuery = useOnlineMusicHome(musicServer, "", discoverLanguage, !rail && !!musicServer);
  const mavioPlaylists = usePlaylists(!rail ? musicServer : undefined);
  const manageablePlatforms = (homeQuery.data?.platforms ?? []).filter((p) => p.supportsManagePlaylists);
  const managePlaylist = useManageOnlinePlaylist(musicServer);
  const chosenPlugin = targetPlugin || manageablePlatforms[0]?.pluginId || "";

  return (
    <div className={`flex min-h-0 flex-1 flex-col overflow-y-auto pb-2 *:shrink-0 ${rail ? "items-center gap-2 px-2" : "gap-0.5 px-2.5"}`}>
      {rail ? (
        <>
          {hasMusic && <ModeSwitchButton tip="right" className={itemClass(true)} />}
          <NavItem rail to="/music/search" icon="search" label={t("nav.search")} link={link} />
          <AssistantButton size={20} tip="right" className={itemClass(true)} />
        </>
      ) : (
        <MusicSearchBox shortcut={shortcut} />
      )}

      <NavItem rail={rail} to="/music" icon="discover" label={t("music.tabExplore")} exact link={link} />
      <NavItem rail={rail} to="/music/charts" icon="music" label={t("music.chartsHeading")} link={link} />
      {(hasLocalMusicVideos || (homeQuery.data?.platforms ?? []).some((p) => p.supportsMusicVideo)) && (
        <NavItem rail={rail} to="/music/videos" icon="movies" label={t("music.videos")} link={link} />
      )}
      <NavItem rail={rail} to="/music/liked" icon="favorite" label={t("music.likedSongs")} link={link} />
      <NavItem rail={rail} to="/music/library" icon="playlists" label={t("music.myLibrary")} link={link} />

      {!rail && musicServer && (
        <div className="mt-3 flex flex-col gap-0.5">
          <div className="flex items-center gap-0.5 px-1">
            <button
              type="button"
              aria-expanded={mavioOpen}
              onClick={() => setMavioOpen((v) => !v)}
              className="flex h-[26px] min-w-0 flex-1 items-center justify-between gap-1.5 rounded-[6px] px-1.5 text-left type-caption font-semibold text-text-tertiary transition-colors hover:bg-fill hover:text-text-secondary"
            >
              <span className="truncate">{t("music.mavioPlaylists")}</span>
              <Icon
                name="expand"
                size={13}
                className={`shrink-0 transition-transform duration-150 ${mavioOpen ? "" : "-rotate-90"}`}
              />
            </button>
            <Tip label={t("music.createMavioPlaylist")} side="right">
              <button
                type="button"
                onClick={() => {
                  setMavioName("");
                  setCreatingMavio(true);
                }}
                aria-label={t("music.createMavioPlaylist")}
                className="flex size-[26px] shrink-0 items-center justify-center rounded-[6px] text-text-tertiary transition-colors hover:bg-fill hover:text-on-background"
              >
                <Icon name="add" size={14} />
              </button>
            </Tip>
          </div>
          {mavioOpen &&
            (mavioPlaylists.data ?? []).slice(0, 14).map((pl) => (
              <Link
                key={pl.id}
                to="/music/mavio-playlist/$playlistId"
                params={{ playlistId: pl.id }}
                className="flex min-h-8 items-center gap-2 rounded-[9px] px-2 type-footnote text-on-background hover:bg-fill data-[status=active]:bg-fill-selected data-[status=active]:font-semibold"
              >
                <span className="flex size-6 shrink-0 items-center justify-center rounded bg-accent/15 text-accent-text">
                  <Icon name="playlists" size={13} />
                </span>
                <span className="min-w-0 flex-1 truncate">{pl.name}</span>
              </Link>
            ))}
        </div>
      )}

      {!rail && (myPlaylists.length > 0 || manageablePlatforms.length > 0) && (
        <div className="mt-3 flex flex-col gap-0.5">
          <div className="flex items-center gap-0.5 px-1">
            <button
              type="button"
              aria-expanded={mineOpen}
              onClick={() => setMineOpen((v) => !v)}
              className="flex h-[26px] min-w-0 flex-1 items-center justify-between gap-1.5 rounded-[6px] px-1.5 text-left type-caption font-semibold text-text-tertiary transition-colors hover:bg-fill hover:text-text-secondary"
            >
              <span className="truncate">{t("music.myPlaylists")}</span>
              <Icon
                name="expand"
                size={13}
                className={`shrink-0 transition-transform duration-150 ${mineOpen ? "" : "-rotate-90"}`}
              />
            </button>
            {manageablePlatforms.length > 0 && musicServer && (
              <Tip label={t("music.createPlaylist")} side="right">
                <button
                  type="button"
                  onClick={() => {
                    setNewName("");
                    setCreating(true);
                  }}
                  aria-label={t("music.createPlaylist")}
                  className="flex size-[26px] shrink-0 items-center justify-center rounded-[6px] text-text-tertiary transition-colors hover:bg-fill hover:text-on-background"
                >
                  <Icon name="add" size={14} />
                </button>
              </Tip>
            )}
          </div>
          {mineOpen &&
            myPlaylists.slice(0, 14).map((pl) => (
              <SidebarPlaylistLink key={`${pl.pluginId}:${pl.id}`} playlist={pl} />
            ))}
        </div>
      )}

      {!rail && savedPlaylists.length > 0 && (
        <div className="mt-3 flex flex-col gap-0.5">
          <div className="flex items-center gap-0.5 px-1">
            <button
              type="button"
              aria-expanded={savedOpen}
              onClick={() => setSavedOpen((v) => !v)}
              className="flex h-[26px] min-w-0 flex-1 items-center justify-between gap-1.5 rounded-[6px] px-1.5 text-left type-caption font-semibold text-text-tertiary transition-colors hover:bg-fill hover:text-text-secondary"
            >
              <span className="truncate">{t("music.savedPlaylists")}</span>
              <Icon
                name="expand"
                size={13}
                className={`shrink-0 transition-transform duration-150 ${savedOpen ? "" : "-rotate-90"}`}
              />
            </button>
          </div>
          {savedOpen &&
            savedPlaylists.slice(0, 12).map((pl) => (
              <SidebarPlaylistLink key={`${pl.pluginId}:${pl.id}`} playlist={pl} />
            ))}
        </div>
      )}

      {creatingMavio && musicServer && (
        <Sheet title={t("music.createMavioPlaylist")} onClose={() => setCreatingMavio(false)}>
          <form
            className="flex flex-col gap-4"
            onSubmit={async (e) => {
              e.preventDefault();
              const name = mavioName.trim();
              if (!name || mavioBusy) return;
              setMavioBusy(true);
              try {
                const res = await servers.client(PlaylistService, musicServer).createPlaylist({ name });
                void qc.invalidateQueries({ queryKey: ["server", musicServer.id, "playlists"] });
                setCreatingMavio(false);
                if (res.playlist?.id) {
                  void navigate({
                    to: "/music/mavio-playlist/$playlistId",
                    params: { playlistId: res.playlist.id },
                  });
                }
              } finally {
                setMavioBusy(false);
              }
            }}
          >
            <p className="type-footnote text-text-secondary">{t("music.mixedPlaylistHint")}</p>
            <input
              type="text"
              value={mavioName}
              onChange={(e) => setMavioName(e.target.value)}
              placeholder={t("music.playlistNamePlaceholder")}
              className={input}
              autoFocus
            />
            <div className="flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => setCreatingMavio(false)}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={!mavioName.trim() || mavioBusy}>
                {t("music.createMavioPlaylist")}
              </Button>
            </div>
          </form>
        </Sheet>
      )}

      {creating && musicServer && (
        <Sheet title={t("music.createPlaylist")} onClose={() => setCreating(false)}>
          <form
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              const name = newName.trim();
              if (!name || !chosenPlugin || managePlaylist.isPending) return;
              managePlaylist.mutate(
                { pluginId: chosenPlugin, action: "create", name },
                {
                  onSuccess: (res) => {
                    setCreating(false);
                    const id = res.playlist?.id;
                    if (id && id !== "0") {
                      void navigate({
                        to: "/music/playlist/$pluginId/$playlistId",
                        params: { pluginId: chosenPlugin, playlistId: id },
                      });
                    }
                  },
                  onError: (err) => {
                    if (isUnauthenticated(err)) {
                      setCreating(false);
                      player.promptPlatformSignIn(musicServer, chosenPlugin);
                    }
                  },
                },
              );
            }}
          >
            {manageablePlatforms.length > 1 && (
              <div className="flex flex-wrap gap-1.5">
                {manageablePlatforms.map((p) => (
                  <button
                    key={p.pluginId}
                    type="button"
                    onClick={() => setTargetPlugin(p.pluginId)}
                    className={`rounded-full px-3 py-1 type-caption font-semibold ${
                      chosenPlugin === p.pluginId ? "bg-accent text-on-accent" : "bg-fill text-text-secondary"
                    }`}
                  >
                    {p.name}
                  </button>
                ))}
              </div>
            )}
            <input
              type="text"
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
              placeholder={t("music.playlistNamePlaceholder")}
              className={input}
              autoFocus
            />
            <div className="flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => setCreating(false)}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={!newName.trim() || managePlaylist.isPending}>
                {t("music.createPlaylist")}
              </Button>
            </div>
          </form>
        </Sheet>
      )}
    </div>
  );
}

function SidebarPlaylistLink({ playlist }: { playlist: OnlineMusicPlaylist }) {
  return (
    <Link
      to="/music/playlist/$pluginId/$playlistId"
      params={{ pluginId: playlist.pluginId, playlistId: playlist.id }}
      className="flex min-h-8 items-center gap-2 rounded-[9px] px-2 type-footnote text-on-background hover:bg-fill data-[status=active]:bg-fill-selected data-[status=active]:font-semibold"
    >
      <Artwork src={sizedMusicCover(playlist.imageUrl, 64)} alt={playlist.name} icon="music" className="size-6 shrink-0 rounded" />
      <span className="min-w-0 flex-1 truncate">{playlist.name}</span>
    </Link>
  );
}

/** Search field in Music mode: submits directly to /music/search. */
function MusicSearchBox({ shortcut }: { shortcut?: string }) {
  const navigate = useNavigate();
  const location = useLocation();
  const q = location.pathname === "/music/search" ? ((location.search as { q?: string }).q ?? "") : "";
  const [text, setText] = useState(q);
  useEffect(() => setText(q), [q]);
  return (
    <form
      role="search"
      onSubmit={(e) => {
        e.preventDefault();
        if (text.trim()) void navigate({ to: "/music/search", search: { q: text.trim() } });
      }}
      className="mb-2 flex h-9 items-center gap-2 rounded-[10px] bg-fill px-2.5 type-callout text-text-tertiary"
    >
      <Icon name="search" size={16} />
      <input
        data-search-box
        type="search"
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={t("nav.search")}
        aria-label={t("music.searchPlaceholder")}
        enterKeyHint="search"
        className="min-w-0 flex-1 bg-transparent text-on-background outline-none placeholder:text-text-tertiary"
      />
      {shortcut && !text && <kbd className="font-sans type-caption">{shortcut}</kbd>}
    </form>
  );
}

/** The sidebar's search field, whose search runs on the Search page when it is confirmed. */
function SearchBox({ shortcut }: { shortcut?: string }) {
  const navigate = useNavigate();
  const location = useLocation();
  const q = location.pathname === "/search" ? ((location.search as { q?: string }).q ?? "") : "";
  const [text, setText] = useState(q);
  useEffect(() => setText(q), [q]);
  return (
    <form
      role="search"
      onSubmit={(e) => {
        e.preventDefault();
        if (text.trim()) void navigate({ to: "/search", search: { q: text.trim() } });
      }}
      className="mb-2 flex h-9 items-center gap-2 rounded-[10px] bg-fill px-2.5 type-callout text-text-tertiary"
    >
      <Icon name="search" size={16} />
      <input
        data-search-box
        type="search"
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={t("nav.search")}
        aria-label={t("nav.search")}
        enterKeyHint="search"
        className="min-w-0 flex-1 bg-transparent text-on-background outline-none placeholder:text-text-tertiary"
      />
      {shortcut && !text && <kbd className="font-sans type-caption">{shortcut}</kbd>}
    </form>
  );
}

const headerButton = "flex h-9 w-9 items-center justify-center rounded-[10px] text-text-secondary hover:bg-fill hover:text-on-background";

function itemClass(rail: boolean) {
  return `flex cursor-default items-center gap-2.5 rounded-[10px] type-callout text-on-background hover:bg-fill data-[status=active]:bg-fill-selected data-[status=active]:font-semibold data-place:bg-fill-selected data-place:font-semibold ${
    rail ? "h-9 w-9 justify-center" : "min-h-9 px-2.5"
  }`;
}

type NavTarget =
  | "/"
  | "/discover"
  | "/search"
  | "/music"
  | "/music/charts"
  | "/music/videos"
  | "/music/liked"
  | "/music/library"
  | "/music/search"
  | "/photos"
  | "/photos/explore"
  | "/photos/map"
  | "/photos/places"
  | "/photos/people"
  | "/photos/memories"
  | "/photos/albums"
  | "/photos/sharing"
  | "/photos/favorites"
  | "/photos/recently-added"
  | "/photos/tags"
  | "/photos/archive"
  | "/photos/folders"
  | "/photos/utilities"
  | "/photos/settings";

function NavItem({
  rail,
  to,
  icon,
  label,
  exact = false,
  link,
}: {
  rail: boolean;
  to: NavTarget;
  icon: IconName;
  label: string;
  exact?: boolean;
  link: ReturnType<typeof usePlaceLink>;
}): ReactNode {
  const props = link(to);
  return (
    <Tip label={label} side="right" disabled={!rail}>
      <Link to={to} activeOptions={{ exact }} {...props} aria-label={rail ? label : undefined} className={itemClass(rail)}>
        {({ isActive }) => (
          <>
            <Icon name={icon} fill={isActive || !!props["data-place"]} size={20} className="shrink-0" />
            {!rail && label}
          </>
        )}
      </Link>
    </Tip>
  );
}

/** The width of an expanded sidebar: the one chosen by dragging its edge, else the layout's. */
export const sidebarWidth = "var(--mavio-sidebar-width, var(--mavio-layout-sidebar))";

/** Dedicated Photos & Home Videos space sidebar (docs/photos.md §8). */
function PhotosSidebarBody({
  rail,
  link,
  hasMusic,
  showPhotos,
}: {
  rail: boolean;
  link: ReturnType<typeof usePlaceLink>;
  hasMusic: boolean;
  showPhotos: boolean;
}) {
  const { server, enqueueFiles } = usePhotoSpace();
  const stats = usePhotoStorageStats(server, !rail && !!server);
  const userSettings = usePhotoUserSettings(server, !rail && !!server);
  const fileRef = useRef<HTMLInputElement>(null);
  const usedBytes = (stats.data?.photoBytes ?? 0n) + (stats.data?.videoBytes ?? 0n);
  const quotaBytes = userSettings.data?.quotaBytes ?? 0n;
  const quotaPct = quotaBytes > 0n ? Math.min(100, Math.round((Number(usedBytes) / Number(quotaBytes)) * 100)) : 0;

  return (
    <div className={`flex min-h-0 flex-1 flex-col overflow-y-auto pb-2 *:shrink-0 ${rail ? "items-center gap-2 px-2" : "gap-0.5 px-2.5"}`}>
      <input
        ref={fileRef}
        type="file"
        multiple
        accept="image/*,video/*,.heic,.heif,.dng,.cr2,.cr3,.arw,.nef,.raf"
        className="hidden"
        onChange={(e) => {
          if (e.target.files?.length) {
            enqueueFiles(e.target.files);
            e.target.value = "";
          }
        }}
      />
      {rail && (
        <>
          <ModeSwitchButton tip="right" showMusic={hasMusic} showPhotos={showPhotos} className={itemClass(true)} />
          <AssistantButton size={20} tip="right" className={itemClass(true)} />
        </>
      )}

      <NavItem rail={rail} to="/photos" icon="photos" label={t("photos.timeline")} exact link={link} />
      <NavItem rail={rail} to="/photos/explore" icon="search" label={t("photos.explore")} link={link} />
      <NavItem rail={rail} to="/photos/map" icon="map" label={t("photos.map")} link={link} />
      <NavItem rail={rail} to="/photos/places" icon="discover" label="Places" link={link} />
      <NavItem rail={rail} to="/photos/people" icon="profile" label={t("photos.people")} link={link} />
      <NavItem rail={rail} to="/photos/memories" icon="sparkles" label={t("photos.memories")} link={link} />

      {rail ? (
        <div className="my-1 h-px w-8 bg-border" />
      ) : (
        <div className="px-2.5 pt-3 pb-1 type-caption font-semibold text-text-tertiary">Library</div>
      )}
      <NavItem rail={rail} to="/photos/albums" icon="collections" label={t("photos.albums")} link={link} />
      <NavItem rail={rail} to="/photos/sharing" icon="share" label={t("photos.sharing")} link={link} />
      <NavItem rail={rail} to="/photos/favorites" icon="favorite" label={t("photos.favorites")} link={link} />
      <NavItem rail={rail} to="/photos/recently-added" icon="activity" label="Recently Added" link={link} />
      <NavItem rail={rail} to="/photos/tags" icon="filter" label="Tags" link={link} />
      <NavItem rail={rail} to="/photos/archive" icon="disk" label="Archive" link={link} />
      <NavItem rail={rail} to="/photos/folders" icon="folder" label={t("photos.folders")} link={link} />
      <NavItem rail={rail} to="/photos/utilities" icon="sparkles" label={t("photos.utilities")} link={link} />
      <NavItem rail={rail} to="/photos/settings" icon="settings" label="Photo Settings" link={link} />

      {rail ? (
        <div className="my-1 h-px w-8 bg-border" />
      ) : (
        <div className="px-2.5 pt-3 pb-1 type-caption font-semibold text-text-tertiary">{t("photos.upload")}</div>
      )}
      <Tip label={t("photos.upload")} side="right" disabled={!rail}>
        <button
          type="button"
          onClick={() => fileRef.current?.click()}
          aria-label={rail ? t("photos.upload") : undefined}
          className={itemClass(rail)}
        >
          <Icon name="upload" size={20} className="shrink-0" />
          {!rail && <span className="truncate">{t("photos.upload")}</span>}
        </button>
      </Tip>

      {!rail && stats.data && (
        <div className="mt-3 rounded-xl bg-fill/60 px-2.5 py-2 text-[11px] text-text-secondary">
          <div className="flex items-center justify-between font-medium">
            <span>Storage</span>
            <span>{formatPhotoBytes(usedBytes)}</span>
          </div>
          {quotaBytes > 0n && (
            <>
              <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-border">
                <div
                  className={`h-full rounded-full ${quotaPct > 90 ? "bg-danger" : "bg-accent"}`}
                  style={{ width: `${quotaPct}%` }}
                />
              </div>
              <div className="mt-1 text-[10px] text-text-tertiary">
                {quotaPct}% of {formatPhotoBytes(quotaBytes)}
              </div>
            </>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * The right edge of an expanded sidebar, dragged or moved with the arrow
 * keys to widen or narrow it within sidebarWidths, and double-clicked to
 * return it to the layout's width. The width is remembered, and shared by
 * the app's sidebar and the settings'.
 */
export function SidebarResizer() {
  const ref = useRef<HTMLDivElement>(null);
  const [dragging, setDragging] = useState(false);
  const current = () => ref.current?.parentElement?.getBoundingClientRect().width ?? 0;
  const resize = (width: number) => setPrefs({ sidebarWidth: Math.round(Math.min(sidebarWidths.max, Math.max(sidebarWidths.min, width))) });
  return (
    <div
      ref={ref}
      role="separator"
      aria-orientation="vertical"
      aria-label={t("nav.resizeSidebar")}
      aria-valuemin={sidebarWidths.min}
      aria-valuemax={sidebarWidths.max}
      aria-valuenow={Math.round(prefs().sidebarWidth ?? current())}
      tabIndex={0}
      className={`absolute inset-y-0 -right-1 z-10 w-2 cursor-col-resize outline-none after:absolute after:inset-y-0 after:left-[3px] after:w-0.5 after:transition-colors hover:after:bg-accent focus-visible:after:bg-accent ${
        dragging ? "after:bg-accent" : ""
      }`}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        const from = e.clientX - current();
        setDragging(true);
        const el = e.currentTarget;
        const move = (m: PointerEvent) => resize(m.clientX - from);
        const up = () => {
          setDragging(false);
          el.removeEventListener("pointermove", move);
          el.removeEventListener("pointerup", up);
          el.removeEventListener("pointercancel", up);
        };
        el.addEventListener("pointermove", move);
        el.addEventListener("pointerup", up);
        el.addEventListener("pointercancel", up);
      }}
      onDoubleClick={() => setPrefs({ sidebarWidth: undefined })}
      onKeyDown={(e) => {
        const step = e.key === "ArrowLeft" ? -10 : e.key === "ArrowRight" ? 10 : 0;
        if (step === 0) return;
        e.preventDefault();
        resize(current() + step);
      }}
    />
  );
}

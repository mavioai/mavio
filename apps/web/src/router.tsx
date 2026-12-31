import { createRootRoute, createRoute, createRouter, lazyRouteComponent, notFound, redirect } from "@tanstack/react-router";
import type { CatalogFilters, Filter, Sort } from "@mavio/client-ts";

import { CreditsScreen, ItemCrewScreen, TitleCreditsScreen, TitleCrewScreen } from "./screens/credits.tsx";
import { Details } from "./screens/details.tsx";
import { CatalogScreen, DiscoverScreen, TitleScreen } from "./screens/discover.tsx";
import { CollectionScreen } from "./screens/discover-collection.tsx";
import { parseFilters } from "./screens/discover-filters.tsx";
import { DiscoveredPersonScreen } from "./screens/discover-person.tsx";
import { HomeScreen } from "./screens/home.tsx";
import { HubScreen } from "./screens/hub.tsx";
import { type JAVList, JAVDiscoverScreen } from "./screens/jav-discover.tsx";
import { LibrariesScreen } from "./screens/libraries.tsx";
import { LibraryScreen } from "./screens/library.tsx";
import { PersonScreen } from "./screens/person.tsx";
import { StudioScreen } from "./screens/studio.tsx";
import { type RequestFilter, requestFilters, RequestsScreen } from "./screens/requests.tsx";
import { SearchScreen } from "./screens/search.tsx";
import {
  CallbackScreen,
  InviteScreen,
  type SetupSearch,
  SetupScreen,
  setupSteps,
  type SignInSearch,
  SignInScreen,
  redirectOf,
  signInSteps,
} from "./screens/sign-in.tsx";
import { namesNoPage } from "./screens/settings-menus.ts";
import { searchText, settingsSearch } from "./search-params.ts";
import { Loading, NotFoundView } from "./ui.tsx";

// The settings and the player load as they are first opened, or pointed at.
const SettingsScreen = lazyRouteComponent(() => import("./screens/settings.tsx"), "SettingsScreen");
const PlayerScreen = lazyRouteComponent(() => import("./screens/player.tsx"), "PlayerScreen");
const ToolScreen = lazyRouteComponent(() => import("./screens/indexer-search.tsx"), "ToolScreen");
const MusicDiscoverScreen = lazyRouteComponent(() => import("./screens/music/discover-screens.tsx"), "MusicDiscoverScreen");
const MusicChartsScreen = lazyRouteComponent(() => import("./screens/music/discover-screens.tsx"), "MusicChartsScreen");
const MusicVideosScreen = lazyRouteComponent(() => import("./screens/music/videos-screen.tsx"), "MusicVideosScreen");
const MusicSearchScreen = lazyRouteComponent(() => import("./screens/music/search-screen.tsx"), "MusicSearchScreen");
const MusicLikedScreen = lazyRouteComponent(() => import("./screens/music/detail-screens.tsx"), "MusicLikedScreen");
const MusicAlbumScreen = lazyRouteComponent(() => import("./screens/music/detail-screens.tsx"), "MusicAlbumScreen");
const MusicArtistScreen = lazyRouteComponent(() => import("./screens/music/detail-screens.tsx"), "MusicArtistScreen");
const MusicPlaylistScreen = lazyRouteComponent(() => import("./screens/music/detail-screens.tsx"), "MusicPlaylistScreen");
const MavioMixedPlaylistScreen = lazyRouteComponent(() => import("./screens/music/detail-screens.tsx"), "MavioMixedPlaylistScreen");
const MusicBrowseScreen = lazyRouteComponent(() => import("./screens/music/discover-screens.tsx"), "MusicBrowseScreen");
const MusicLocalLibraryScreen = lazyRouteComponent(() => import("./screens/music.tsx"), "MusicScreen");
const PhotosTimelineScreen = lazyRouteComponent(() => import("./screens/photos/timeline-screen.tsx"), "PhotosTimelineScreen");
const PhotosExploreScreen = lazyRouteComponent(() => import("./screens/photos/explore-screen.tsx"), "PhotosExploreScreen");
const PhotoPersonDetailScreen = lazyRouteComponent(() => import("./screens/photos/explore-screen.tsx"), "PhotoPersonDetailScreen");
const PhotosAlbumsScreen = lazyRouteComponent(() => import("./screens/photos/albums-screen.tsx"), "PhotosAlbumsScreen");
const PhotoAlbumDetailScreen = lazyRouteComponent(() => import("./screens/photos/albums-screen.tsx"), "PhotoAlbumDetailScreen");
const PhotosSharingScreen = lazyRouteComponent(() => import("./screens/photos/sharing-screen.tsx"), "PhotosSharingScreen");
const PublicPhotoShareScreen = lazyRouteComponent(() => import("./screens/photos/sharing-screen.tsx"), "PublicPhotoShareScreen");
const PhotosFoldersScreen = lazyRouteComponent(() => import("./screens/photos/folders-utilities-screen.tsx"), "PhotosFoldersScreen");
const PhotosUtilitiesScreen = lazyRouteComponent(() => import("./screens/photos/folders-utilities-screen.tsx"), "PhotosUtilitiesScreen");
const PhotosMapScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosMapScreen");
const PhotosArchiveScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosArchiveScreen");
const PhotosFavoritesScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosFavoritesScreen");
const PhotosRecentlyAddedScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosRecentlyAddedScreen");
const PhotosTagsScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosTagsScreen");
const PhotosPlacesScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosPlacesScreen");
const PhotosPeopleScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosPeopleScreen");
const PhotosPeopleManageScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosPeopleManageScreen");
const PhotosPartnerTimelineScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosPartnerTimelineScreen");
const PhotosMemoriesScreen = lazyRouteComponent(() => import("./screens/photos/collections-screens.tsx"), "PhotosMemoriesScreen");
const PhotosSettingsScreen = lazyRouteComponent(() => import("./screens/photos/admin-settings-screens.tsx"), "PhotosSettingsScreen");
import { Shell } from "./shell/shell.tsx";

const root = createRootRoute({ component: Shell });

const home = createRoute({ getParentRoute: () => root, path: "/", component: HomeScreen });

const signIn = createRoute({
  getParentRoute: () => root,
  path: "/sign-in",
  validateSearch: (s: Record<string, unknown>): SignInSearch => ({
    step: signInSteps.find((x) => x === s.step),
    redirect: redirectOf(s.redirect),
  }),
  component: SignInScreen,
});

const setup = createRoute({
  getParentRoute: () => root,
  path: "/setup",
  validateSearch: (s: Record<string, unknown>): SetupSearch => ({
    step: setupSteps.find((x) => x === s.step),
  }),
  component: SetupScreen,
});

// Where mavio.dev comes back to (docs/accounts.md §6).
const callback = createRoute({ getParentRoute: () => root, path: "/auth/callback", component: CallbackScreen });

// An invitation link, its token in the fragment (docs/accounts.md §4.3).
const invite = createRoute({ getParentRoute: () => root, path: "/invite", component: InviteScreen });

const libraries = createRoute({ getParentRoute: () => root, path: "/libraries", component: LibrariesScreen });

const search = createRoute({
  getParentRoute: () => root,
  path: "/search",
  validateSearch: (s: Record<string, unknown>): { q?: string } => ({
    q: searchText(s.q),
  }),
  component: SearchScreen,
});

const settings = createRoute({ getParentRoute: () => root, path: "/settings", validateSearch: settingsSearch, component: SettingsScreen });

const settingsSection = createRoute({
  getParentRoute: () => root,
  path: "/settings/$section",
  validateSearch: settingsSearch,
  // A page of Acquisition or Subtitles that does not exist is their list.
  beforeLoad: ({ params, search }) => {
    if (namesNoPage(params.section, search)) throw redirect({ to: "/settings/$section", params, search: { server: search.server }, replace: true });
  },
  component: SettingsScreen,
});

// The profile became the settings.
// An advanced tool pinned to the sidebar.
const tool = createRoute({ getParentRoute: () => root, path: "/tools/$tool", component: ToolScreen });

const profile = createRoute({
  getParentRoute: () => root,
  path: "/profile",
  beforeLoad: () => {
    throw redirect({ to: "/settings" });
  },
});

const sorts: Sort[] = ["name", "dateAdded", "released", "rating", "lastPlayed", "random"];
const filters: Filter[] = ["all", "unplayed", "played", "favorites"];

const library = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/library/$libraryId",
  validateSearch: (
    s: Record<string, unknown>,
  ): { tab?: "all"; sort?: Sort; filter?: Filter; genre?: string; tag?: string; studio?: string } => ({
    tab: s.tab === "all" ? "all" : undefined,
    sort: sorts.includes(s.sort as Sort) ? (s.sort as Sort) : undefined,
    filter: filters.includes(s.filter as Filter) && s.filter !== "all" ? (s.filter as Filter) : undefined,
    // The genre, keyword or studio whose items the grid shows, one at most.
    genre: searchText(s.genre),
    tag: searchText(s.genre) ? undefined : searchText(s.tag),
    studio: searchText(s.genre) || searchText(s.tag) ? undefined : searchText(s.studio),
  }),
  component: LibraryScreen,
});

const javDiscover = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/library/$libraryId/discover",
  validateSearch: (s: Record<string, unknown>): { list?: JAVList } => ({ list: s.list === "new" ? "new" : undefined }),
  component: JAVDiscoverScreen,
});

const discover = createRoute({ getParentRoute: () => root, path: "/discover", component: DiscoverScreen });
const music = createRoute({ getParentRoute: () => root, path: "/music", component: MusicDiscoverScreen });
const musicCharts = createRoute({ getParentRoute: () => root, path: "/music/charts", component: MusicChartsScreen });
const musicVideos = createRoute({ getParentRoute: () => root, path: "/music/videos", component: MusicVideosScreen });
const musicSearch = createRoute({
  getParentRoute: () => root,
  path: "/music/search",
  validateSearch: (s: Record<string, unknown>): { q?: string; kind?: string; plugin?: string } => ({
    q: searchText(s.q),
    kind: typeof s.kind === "string" ? s.kind : undefined,
    plugin: typeof s.plugin === "string" ? s.plugin : undefined,
  }),
  component: MusicSearchScreen,
});
const musicLiked = createRoute({ getParentRoute: () => root, path: "/music/liked", component: MusicLikedScreen });
const musicLibrary = createRoute({ getParentRoute: () => root, path: "/music/library", component: MusicLocalLibraryScreen });
const musicAlbum = createRoute({ getParentRoute: () => root, path: "/music/album/$pluginId/$albumId", component: MusicAlbumScreen });
const musicArtist = createRoute({ getParentRoute: () => root, path: "/music/artist/$pluginId/$artistId", component: MusicArtistScreen });
const musicPlaylist = createRoute({ getParentRoute: () => root, path: "/music/playlist/$pluginId/$playlistId", component: MusicPlaylistScreen });
const musicMavioPlaylist = createRoute({ getParentRoute: () => root, path: "/music/mavio-playlist/$playlistId", component: MavioMixedPlaylistScreen });
const musicBrowse = createRoute({ getParentRoute: () => root, path: "/music/browse/$pluginId/$page", component: MusicBrowseScreen });
const photos = createRoute({ getParentRoute: () => root, path: "/photos", component: PhotosTimelineScreen });
const photosExplore = createRoute({ getParentRoute: () => root, path: "/photos/explore", component: PhotosExploreScreen });
const photosPerson = createRoute({ getParentRoute: () => root, path: "/photos/people/$personId", component: PhotoPersonDetailScreen });
const photosAlbums = createRoute({ getParentRoute: () => root, path: "/photos/albums", component: PhotosAlbumsScreen });
const photosAlbumDetail = createRoute({ getParentRoute: () => root, path: "/photos/albums/$albumId", component: PhotoAlbumDetailScreen });
const photosSharing = createRoute({ getParentRoute: () => root, path: "/photos/sharing", component: PhotosSharingScreen });
const photosFolders = createRoute({ getParentRoute: () => root, path: "/photos/folders", component: PhotosFoldersScreen });
const photosUtilities = createRoute({ getParentRoute: () => root, path: "/photos/utilities", component: PhotosUtilitiesScreen });
const photosMap = createRoute({ getParentRoute: () => root, path: "/photos/map", component: PhotosMapScreen });
const photosArchive = createRoute({ getParentRoute: () => root, path: "/photos/archive", component: PhotosArchiveScreen });
const photosFavorites = createRoute({ getParentRoute: () => root, path: "/photos/favorites", component: PhotosFavoritesScreen });
const photosRecentlyAdded = createRoute({ getParentRoute: () => root, path: "/photos/recently-added", component: PhotosRecentlyAddedScreen });
const photosTags = createRoute({ getParentRoute: () => root, path: "/photos/tags", component: PhotosTagsScreen });
const photosPlaces = createRoute({ getParentRoute: () => root, path: "/photos/places", component: PhotosPlacesScreen });
const photosPeople = createRoute({ getParentRoute: () => root, path: "/photos/people", component: PhotosPeopleScreen });
const photosPeopleManage = createRoute({ getParentRoute: () => root, path: "/photos/people/manage", component: PhotosPeopleManageScreen });
const photosPartnerTimeline = createRoute({ getParentRoute: () => root, path: "/photos/partners/$userId", component: PhotosPartnerTimelineScreen });
const photosMemories = createRoute({ getParentRoute: () => root, path: "/photos/memories", component: PhotosMemoriesScreen });
const photosSettings = createRoute({ getParentRoute: () => root, path: "/photos/settings", component: PhotosSettingsScreen });
const publicPhotoShare = createRoute({ getParentRoute: () => root, path: "/s/p/$slug", component: PublicPhotoShareScreen });

const catalog = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/discover/$catalog",
  validateSearch: (s: Record<string, unknown>): { kind?: "movie" | "series"; tmdb?: number; f?: CatalogFilters } => ({
    kind: s.kind === "movie" || s.kind === "series" ? s.kind : undefined,
    tmdb: Number(s.tmdb) > 0 ? Number(s.tmdb) : undefined,
    f: parseFilters(s.f),
  }),
  component: CatalogScreen,
});

const requests = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/requests",
  validateSearch: (s: Record<string, unknown>): { status?: RequestFilter } => ({
    status: typeof s.status === "string" && s.status in requestFilters ? (s.status as RequestFilter) : undefined,
  }),
  component: RequestsScreen,
});

/** An address of a discovered title, person or collection that names none is not found. */
function checkTitle(params: { kind?: string; tmdbId: string }) {
  const kindOk = params.kind === undefined || params.kind === "movie" || params.kind === "series";
  if (!kindOk || !/^[1-9]\d*$/.test(params.tmdbId)) throw notFound();
}

const title = createRoute({ getParentRoute: () => root, path: "/s/$serverId/title/$kind/$tmdbId", beforeLoad: ({ params }) => checkTitle(params), component: TitleScreen });

const hub = createRoute({ getParentRoute: () => root, path: "/s/$serverId/hub/$hubId", component: HubScreen });

const details = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/item/$itemId",
  // The season whose episodes show, and the version chosen to play.
  validateSearch: (s: Record<string, unknown>): { season?: string; source?: string } => ({
    season: searchText(s.season),
    source: searchText(s.source),
  }),
  component: Details,
});

const credits = createRoute({ getParentRoute: () => root, path: "/s/$serverId/item/$itemId/credits", component: CreditsScreen });
const crew = createRoute({ getParentRoute: () => root, path: "/s/$serverId/item/$itemId/crew", component: ItemCrewScreen });
const titleCredits = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/title/$kind/$tmdbId/credits",
  beforeLoad: ({ params }) => checkTitle(params),
  component: TitleCreditsScreen,
});
const titleCrew = createRoute({ getParentRoute: () => root, path: "/s/$serverId/title/$kind/$tmdbId/crew", beforeLoad: ({ params }) => checkTitle(params), component: TitleCrewScreen });

const person = createRoute({ getParentRoute: () => root, path: "/s/$serverId/person/$personId", component: PersonScreen });
const studio = createRoute({ getParentRoute: () => root, path: "/s/$serverId/studio/$studioId", component: StudioScreen });
const discoveredPerson = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/discover/person/$tmdbId",
  beforeLoad: ({ params }) => checkTitle(params),
  // The kind of titles shown, all when none.
  validateSearch: (s: Record<string, unknown>): { kind?: "movie" | "series" } => ({
    kind: s.kind === "movie" || s.kind === "series" ? s.kind : undefined,
  }),
  component: DiscoveredPersonScreen,
});
const collection = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/discover/collection/$tmdbId",
  beforeLoad: ({ params }) => checkTitle(params),
  component: CollectionScreen,
});

const player = createRoute({
  getParentRoute: () => root,
  path: "/s/$serverId/play/$itemId",
  // Where to start, in milliseconds, the version, the streams to play
  // by their index in the media (-1 for no subtitles), and an optional
  // relative return path (e.g. /music/videos when launching a local Concert).
  validateSearch: (
    s: Record<string, unknown>,
  ): { start?: number; source?: string; audio?: number; subtitle?: number; from?: string } => {
    const rawFrom = typeof s.from === "string" ? s.from.trim() : "";
    const from = rawFrom.startsWith("/") && !rawFrom.startsWith("//") ? rawFrom : undefined;
    return {
      start: Number(s.start) > 0 ? Number(s.start) : undefined,
      source: searchText(s.source),
      audio: Number.isInteger(s.audio) && Number(s.audio) >= 0 ? Number(s.audio) : undefined,
      subtitle: Number.isInteger(s.subtitle) && Number(s.subtitle) >= -1 ? Number(s.subtitle) : undefined,
      from,
    };
  },
  component: PlayerScreen,
});

export const router = createRouter({
  routeTree: root.addChildren([
    home,
    signIn,
    setup,
    callback,
    invite,
    libraries,
    search,
    music,
    musicCharts,
    musicVideos,
    musicSearch,
    musicLiked,
    musicLibrary,
    musicAlbum,
    musicArtist,
    musicPlaylist,
    musicMavioPlaylist,
    musicBrowse,
    photos,
    photosExplore,
    photosPerson,
    photosAlbums,
    photosAlbumDetail,
    photosSharing,
    photosFolders,
    photosUtilities,
    photosMap,
    photosArchive,
    photosFavorites,
    photosRecentlyAdded,
    photosTags,
    photosPlaces,
    photosPeople,
    photosPeopleManage,
    photosPartnerTimeline,
    photosMemories,
    photosSettings,
    publicPhotoShare,
    discover,
    catalog,
    title,
    requests,
    settings,
    settingsSection,
    tool,
    profile,
    library,
    javDiscover,
    hub,
    details,
    credits,
    crew,
    titleCredits,
    titleCrew,
    person,
    studio,
    discoveredPerson,
    collection,
    player,
  ]),
  scrollRestoration: true,
  defaultNotFoundComponent: NotFoundView,
  defaultPendingComponent: Loading,
  defaultPreload: "intent",
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}

// Dedicated Music Space screens (docs/music.md §7.2), modularized under ./music/
// so route chunks stay focused and tree-shakeable.
export {
  MusicAlbumScreen,
  MusicArtistScreen,
  MusicLikedScreen,
  MusicPlaylistScreen,
  MavioMixedPlaylistScreen,
} from "./music/detail-screens.tsx";
export {
  MusicBrowseScreen,
  MusicChartsScreen,
  MusicDiscoverScreen,
} from "./music/discover-screens.tsx";
export { MusicSearchScreen } from "./music/search-screen.tsx";
export { MusicVideoCard, MusicVideoGrid, MusicVideosScreen } from "./music/videos-screen.tsx";
export { AlbumCard, PlaylistCard } from "./music/shared.tsx";
export { LocalMusicTrackList, MusicTrackTable } from "./music/track-tables.tsx";

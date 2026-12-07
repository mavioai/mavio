import { create } from "@bufbuild/protobuf";
import { MediaKind } from "@mavio/proto/mavio/acquisition/v1/profile_pb";
import { RequestSettingsSchema } from "@mavio/proto/mavio/acquisition/v1/request_pb";
import { LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { expect, test } from "vitest";

import { DownloadProtocol } from "@mavio/proto/mavio/acquisition/v1/release_pb";

import { parseTags, releaseFromLink, seasonsOf, wantedTarget } from "./acquisition.ts";

const libraries = [
  { id: "movies", kind: LibraryKind.MOVIES },
  { id: "films", kind: LibraryKind.MOVIES },
  { id: "shows", kind: LibraryKind.SHOWS },
  { id: "anime", kind: LibraryKind.SHOWS },
];
const profiles = [
  { id: "hd", kind: MediaKind.MOVIE },
  { id: "uhd", kind: MediaKind.MOVIE },
  { id: "web", kind: MediaKind.SERIES },
  { id: "bd", kind: MediaKind.SERIES },
];

test.each([
  { name: "the first of the kind without settings", kind: MediaKind.MOVIE, anime: false, settings: {}, want: { libraryId: "movies", qualityProfileId: "hd" } },
  {
    name: "the movies' settings",
    kind: MediaKind.MOVIE,
    anime: false,
    settings: { movieLibraryId: "films", movieQualityProfileId: "uhd", seriesLibraryId: "shows" },
    want: { libraryId: "films", qualityProfileId: "uhd" },
  },
  {
    name: "a deleted library's setting falls back to the first",
    kind: MediaKind.MOVIE,
    anime: false,
    settings: { movieLibraryId: "gone", movieQualityProfileId: "uhd" },
    want: { libraryId: "movies", qualityProfileId: "uhd" },
  },
  {
    name: "a series' settings",
    kind: MediaKind.SERIES,
    anime: false,
    settings: { seriesLibraryId: "anime", seriesQualityProfileId: "bd", animeLibraryId: "shows" },
    want: { libraryId: "anime", qualityProfileId: "bd" },
  },
  {
    name: "anime's own settings",
    kind: MediaKind.SERIES,
    anime: true,
    settings: { seriesLibraryId: "shows", seriesQualityProfileId: "web", animeLibraryId: "anime" },
    want: { libraryId: "anime", qualityProfileId: "web" },
  },
])("wantedTarget: $name", ({ kind, anime, settings, want }) => {
  const got = wantedTarget(kind, anime, create(RequestSettingsSchema, settings), libraries, profiles);
  expect(got).toEqual(want);
});

test("wantedTarget: nothing of the kind", () => {
  expect(wantedTarget(MediaKind.SERIES, false, undefined, libraries.slice(0, 2), profiles.slice(0, 2))).toEqual({ libraryId: "", qualityProfileId: "" });
});

test.each([
  { typed: "", want: [] },
  { typed: " 4k , anime,, ", want: ["4k", "anime"] },
  { typed: "anime, anime,kids", want: ["anime", "kids"] },
])("parseTags($typed)", ({ typed, want }) => {
  expect(parseTags(typed)).toEqual(want);
});

test("seasonsOf puts the seasons in order, specials last", () => {
  const episodes = [2, 0, 1, 2, 1, 10].map((parentIndexNumber) => ({ parentIndexNumber }));
  expect(seasonsOf(episodes)).toEqual([1, 2, 10, 0]);
});

test("releaseFromLink", () => {
  const ed2k = releaseFromLink(" ed2k://|file|ATID-555%20UC.mp4|6191164332|8abc19a73b2f85a8984eaf270e055bb0|h=X|/ ");
  expect(ed2k && { title: ed2k.title, size: ed2k.size, hash: ed2k.infoHash, protocol: ed2k.protocol, url: ed2k.downloadUrl.startsWith("ed2k://") }).toEqual({
    title: "ATID-555 UC.mp4",
    size: 6191164332n,
    hash: "8ABC19A73B2F85A8984EAF270E055BB0",
    protocol: DownloadProtocol.ED2K,
    url: true,
  });
  const magnet = releaseFromLink("magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=ATID-555-C&xl=1024");
  expect(magnet && { title: magnet.title, size: magnet.size, hash: magnet.infoHash, protocol: magnet.protocol }).toEqual({
    title: "ATID-555-C",
    size: 1024n,
    hash: "0123456789ABCDEF0123456789ABCDEF01234567",
    protocol: DownloadProtocol.TORRENT,
  });
  expect(releaseFromLink("magnet:?xt=urn:btih:ABCDEFGHIJKLMNOPQRSTUVWXYZ234567")?.infoHash).toBe("");
  expect(releaseFromLink("ed2k://|server|1.2.3.4|4661|/")).toBeUndefined();
  expect(releaseFromLink("https://example.com/a.torrent")).toBeUndefined();
});

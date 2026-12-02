import { create } from "@bufbuild/protobuf";
import { ImportListMonitor } from "@mavio/proto/mavio/acquisition/v1/import_list_pb";
import { GenreSchema } from "@mavio/proto/mavio/library/v1/genre_pb";
import { ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import { MediaKind } from "@mavio/proto/mavio/plugin/v1/metadata_pb";
import { expect, test } from "vitest";

import { adultRefreshes, followList, genresOf, listKind } from "./entities.ts";

const action = create(GenreSchema, { key: "tmdb:28", name: "动作", names: { en: "Action", "zh-Hans": "动作" } });

test.each([
  { name: "no vocabulary", genres: ["Action"], keys: ["tmdb:28"], vocabulary: undefined, want: [{ name: "Action", value: "Action" }] },
  {
    name: "named, then the rest as scraped",
    genres: ["action", "Science Fiction"],
    keys: ["tmdb:28"],
    vocabulary: new Map([["tmdb:28", action]]),
    want: [
      { name: "动作", value: "action" },
      { name: "Science Fiction", value: "Science Fiction" },
    ],
  },
  { name: "a key without a scraped name", genres: [], keys: ["tmdb:28"], vocabulary: new Map([["tmdb:28", action]]), want: [{ name: "动作", value: "动作" }] },
  { name: "an unknown key", genres: ["Drama"], keys: ["tmdb:18"], vocabulary: new Map([["tmdb:28", action]]), want: [{ name: "Drama", value: "Drama" }] },
])("genresOf: $name", ({ genres, keys, vocabulary, want }) => {
  expect(genresOf({ genres, genreKeys: keys }, vocabulary)).toEqual(want);
});

test("followList follows a subject by its external ID", () => {
  const l = followList(
    { pluginId: "scraper-tmdb", source: { id: "network_series", name: "Network's series", kinds: [MediaKind.SERIES] } },
    { id: "s1", name: "HBO", externalId: "49" },
    { libraryId: "l1", qualityProfileId: "p1", search: false },
  );
  expect(l).toMatchObject({
    kind: ItemKind.SERIES,
    name: "HBO · Network's series",
    source: "network_series",
    paramsJson: { id: '"49"' },
    subjectId: "s1",
    monitor: ImportListMonitor.WANTED,
    searchOnAdd: false,
    enabled: true,
  });
});

test.each([
  { kinds: [MediaKind.MOVIE], want: ItemKind.MOVIE },
  { kinds: [MediaKind.SERIES], want: ItemKind.SERIES },
  { kinds: [MediaKind.JAV], want: ItemKind.JAV },
  { kinds: [MediaKind.MOVIE, MediaKind.SERIES], want: ItemKind.MOVIE },
  { kinds: [], want: ItemKind.MOVIE },
])("listKind($kinds)", ({ kinds, want }) => {
  expect(listKind(kinds)).toBe(want);
});

test.each([
  { key: ["mavio", "s", "jav", "state", "u"], want: true },
  { key: ["mavio", "s", "libraries"], want: true },
  { key: ["mavio", "s", "home", "hubs"], want: true },
  { key: ["mavio", "s", "hub", "latest"], want: true },
  { key: ["mavio", "s", "search", "ssis-001"], want: true },
  { key: ["mavio", "s", "sessions", "remote"], want: true },
  { key: ["mavio", "s", "discover", "ratings", 1], want: false },
  { key: ["mavio", "s", "plugins"], want: false },
  { key: ["mavio", "s", "users"], want: false },
])("adultRefreshes($key)", ({ key, want }) => {
  expect(adultRefreshes(key)).toBe(want);
});

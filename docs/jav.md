# JAV in Mavio

> English | [简体中文](jav.zh-CN.md)

> JAV is a media type alongside movies and series: Japanese censored, amateur, uncensored and FC2 works and Korean MIB, identified by their codes (番号). Its rules and flows live in the server, and it appears only once a plugin providing metadata for JAV, `plugins/scraper-jav`, is installed; adult content is isolated from every user by default. The kind descriptors, the Studio and genre entities, the extensions of people, import lists and follows, metadata review with field strategies and the variants of media sources added for it are general capabilities that movies and series use too. Related: [Architecture](architecture.md) · [Domain](domain.md) · [Plugins](plugins.md) · [Accounts](accounts.md) · [Clients](clients.md) · [Roadmap](roadmap.md)

---

## 0. Summary

1. **`jav` is a library kind alongside `movies` and `shows`**, and its items are of kind `jav` too (one work each). The code is in the main repository, but **it appears only once a plugin providing metadata for `MEDIA_KIND_JAV` (`scraper-jav`) is installed and enabled** (below, "the JAV capability"): the library kind, the pages, the API and the clients' entry points all follow that condition. The kind's own traits are gathered in one table of kind descriptors (§3.8), and the rest of the server never tests `kind == jav`.
2. **The code is a work's identity**, as the TMDB ID is a movie's. The rules of codes are gathered in the pure library `libs/jav`, ported from Peach with its tests.
3. **General capabilities** land before or with JAV:
   - A general **`Studio` entity**: movies' production companies, series' networks, JAV's makers and labels (レーベル), with a hierarchy, aliases, external IDs and logos. JAV's series are the collections movies already have (§3.6).
   - **Extensions of people**: aliases, gender, disambiguation, merge redirects.
   - **Import lists and follows**: the titles of external lists added to the wanted list periodically; a "follow" is an import list bound to a person or a Studio.
   - **Metadata review and field strategies**: the evidence of each field's source and its candidate values kept, with a field-by-field review screen; each provider set to overwrite, fill or ignore each group of fields.
   - **A genre entity**: genres with canonical keys, names in each language, aliases and a hierarchy, kept in the server.
   - **Kind descriptors**: each library kind's identity scheme, adult attribute, required plugin and more, in one table.
4. **Metadata comes from one aggregating plugin, `scraper-jav`**: source chains chosen by system, fields settled across sites, cooldowns and caches inside the plugin.
5. **Acquisition reuses the same engine**: a package `acquire/jav` alongside `movie` and `series`, matching by code. Preferred variants (Chinese subtitles, uncensored) are expressed by the general variant attributes and custom formats.
6. **Adult content is isolated**:
   - JAV libraries are always adult libraries, and their works always rated adult.
   - Users' access records have an `AllowAdult` switch, off by default.
   - Everything across libraries (Home, global search, the assistant, DLNA, sharing, notifications) leaves adult content out.
   - AI uses only models an administrator chose for adult content; with none chosen, nothing adult is sent to any model.
7. **Scope**: Japanese censored, amateur, uncensored and FC2 works, and Korean MIB. Files without a code (Western, Chinese and others) are not JAV, and `jav` libraries do not scrape them.

---

## 1. Scope and Terms

| Term | Meaning |
| :--- | :--- |
| Code (番号) | The number a publisher gives a work: `SSIS-001`, `300MIUM-1239`, `FC2-PPV-1234567`, `092415_001`, `HEYZO-1380`, `n1234` |
| Code key | The normalized key of a code, compared to deduplicate and match |
| System | The publishing system a code belongs to, deciding which sources are asked: `censored`, `amateur`, `uncensored`, `fc2`, `mib`, `unsure` (shaped like a code, with too little evidence) |
| Work | The release one code stands for, one `jav` item |
| Version | One of a work's files: another resolution, Chinese hard subtitles, an uncensored leak or crack, a restored copy; one `MediaSource` |
| Part | One of the files one version is split into (CD1/CD2, A/B), in `MediaSource.Parts` |
| Maker / label | The two JAV kinds of `Studio`, メーカー and レーベル in Japanese |
| Series | Works released one after another under one project, シリーズ in Japanese; a collection |
| Actress | A performer, a `Person` |

**Content without a code is out of scope**: Western scene productions, Chinese productions, hentai, gravure. A `jav` library's scan ignores files whose code it cannot recognize: no item, nothing shown, nothing scraped, only a count of ignored files in the scan's result, for troubleshooting. A misread file name is fixed by renaming the file, and the next scan takes it in. Peach's rules catching Chinese marks and the ways Western sites write names are still ported, for one purpose: to keep such file names from being misread as codes.

---

## 2. Why a Type of Its Own, and What It Draws On

| Aspect | Movies | JAV |
| :--- | :--- | :--- |
| Identity | TMDB ID | Code |
| Grouping files | One folder per movie | A code's files may be anywhere, grouped by code |
| Metadata | One authority, TMDB | A dozen sites, routed by system, settled across sites |
| Organization | Directors, genres, collections | Actresses, makers, labels, series, genres |
| People | Stable identities | Frequent renames, different people with one name, actors to hide |
| Acquisition | Searched by TMDB ID, matched by title | Searched by code as text, written every way in release titles |
| Visibility | Ordinary content | Adult content, isolated by default |

The three projects drawn on; their upstream commits are recorded in §16:

- **Peach**: the rules of codes, grouping versions and parts, the source chains of each system, settling fields, actresses' identities and headshots, feeds, cooldowns. The main source of ports.
- **Whisparr-Eros**: adult content sharing one acquisition engine with movies; performers and studios as entities to monitor (implemented here by import lists); the After Date filter; exclusions. Its primary key is the StashDB ID and JAV is only a few regular expressions in its parser; that is not followed.
- **stash**:
  - The parent hierarchy of studios.
  - Tags with aliases, each under several parents (a tag graph).
  - A strategy of ignore, merge or overwrite for each field of each source when scraping (`identify`).
  - A dialog reviewing old and new values field by field (`ScrapeDialog`).
  - Merging makes the source entity's names aliases of the target.
  - Matching entities by external ID, then name, then alias, accepting only a unique match.

---

## 3. General Capabilities (Not Only for JAV)

### 3.1 The Studio Entity

The strings in `Item.Studios` become references to entities.

| Field | Description |
| :--- | :--- |
| `ID`, `Kind` (`StudioKind`: `studio`, `network`, `maker`, `label`), `Name`, `OriginalName`, `SortName` | |
| `Aliases` | Names with their source and language; merging makes the merged studio's names aliases of the target |
| `ParentID` | The hierarchy: label → maker, subsidiary → parent. Several levels, no cycles |
| `ExternalIDs` | `tmdb_company`, `tmdb_network`, `dmm_maker`, `dmm_label`, `javdb_maker` and others |
| `Website`, `Images` (`logo`, `primary`), `Overview` | |
| `MergedInto` | The single redirect a merge leaves |

- `Item.StudioIDs` are a work's studios, in order. A JAV work's maker and label are both in that list, told apart by their kinds.
- Matching: external ID, then canonical name, then a unique alias. With several candidates nothing is guessed; it is left to review (§3.4).
- Movies gain too: Studio pages (logo, works, subsidiaries), and studios to follow (§3.3).

### 3.2 Extensions of People

- `Aliases []PersonAlias{Name, Kind (former stage name / reading / romanization / translation), Language, Source}`.
- `Gender`: `female`, `male`, `other` or empty. JAV pages hide actors by default; scraping rules may keep only some genders (as stash's `performerGenders`).
- `Disambiguation`: tells apart different people with one name (from stash).
- `Profile`: optional structured details, such as the reading, height, measurements and cup, blood type, birthplace, debut and retirement years, agency. Shown only on the person pages of the types it concerns.
- `MergedInto`: a merge moves aliases, external IDs, credits, follows and images to the target person and leaves a single redirect.
- `ExternalIDs` may hold several IDs of one provider (an actress who changed her name often has two pages on JavDB).
- Matching: external ID, then canonical name, then a unique alias. Names of a single word take no part in matching by name (Peach's `is_short_single_name`, stash's `skipSingleNamePerformers`).

### 3.3 Import Lists and Follows

One mechanism, after Radarr's and Sonarr's import lists.

**`ImportList`**:

| Field | Description |
| :--- | :--- |
| `Kind` | `movie`, `series`, `jav` |
| `Source` | A structured source: `Plugin` (the plugin's ID), `List` (the kind of list), `Params` (validated against the schema the plugin's `ListSources` gives). For example the TMDB plugin's `person{id=525}` and `company{id=41077}`, a Trakt plugin's `watchlist{user=…}`, `scraper-jav`'s `person{dmm_actress=…}`, `studio{dmm_maker=…}` and `ranking{term=weekly}`. A list whose plugin is unavailable pauses and says why; parameters no longer valid are reported, never silently skipped |
| `Subject` | Optional, the `PersonID`, `StudioID` or collection ID it is bound to. A list with one is a "follow". Its parameters are made by the server from the subject's external IDs at every sync, so a follow follows a merged person (`MergedInto`) or a new ID |
| `LibraryID`, `QualityProfileID`, `Tags` | The library the titles added go to, their quality profile and tags |
| `Monitor` | `none`: listed as unmonitored virtual items, recorded but not acquired; `wanted`: monitored, and searched at once if `SearchOnAdd` |
| `MinimumAvailability` | When a title can be acquired: `announced` (on preorder) or `released` |
| `After` | Only titles released after this date; a follow sets the day it was made |
| `Filters` | Filters the list's source declares. JAV's: exclude compilations of several performers, exclude best-of edits, exclude VR, exclude compilations of one performer |
| `Interval` | How often it syncs, 6 hours by default; the lists' phases are spread |
| `OnRemoved` | When a title leaves the list: `keep` it or `unmonitor` it; nothing is deleted |

**Syncing** (the `lists.sync` job):
1. Pages are fetched from the plugin's `ListProviderService.FetchList`. Each entry gives an identity (TMDB ID, TVDB ID or code) and basic details (title, date, cover, cast).
2. Titles already in the library, already wanted or on the blocklist are skipped.
3. The rest become **virtual items** with `Wanted` (`AddedBy` recording the list), their first metadata the list's basic details. Full scraping waits until one is monitored, opened or its file arrives, so that following an actress with two thousand works does not set off two thousand scrapes.
4. The entries each list was last seen with are recorded, for `OnRemoved` and to show what is new.

**Follow** is the screens' word: Follow on a person's or a Studio's page creates an import list bound to it. It works for movies as well, following Nolan or A24. The "new from follows" page is a query: items added by lists with a `Subject`, recently.

**The blocklist**: Seerr's `BlockedTitle` (never to be requested) and Radarr's import exclusions (never to be added by a list) are one concept, keyed by `(Kind, Provider, ExternalID)`, the kind's identity scheme (§3.8): `tmdb` for movies, `tvdb` for series, the code key (provider `code`) for JAV. A blocked title can be neither requested nor added by a list. Not This One on a list's page writes it to the blocklist.

**Discovery** stays live, as for movies: the plugin is asked each time, cached briefly and never stored. What is followed for long is an import list.

### 3.4 Metadata Review

A general mechanism that JAV uses first. Movies' TMDB conflicts are rare; they reuse it as is when they need it.

- **`FieldProvenance`**, kept on the item: the source of each field's value (`provider:<plugin>/<source>`, `nfo`, `user`), whether two independent sources agreed on it, and when it was written.
- **`MetadataCandidate`**: `ItemID`, `Field`, `Value`, `Sources`, `Status` (`pending`, `accepted`, `rejected`), `Reason` (such as "sources conflict", "only one source", "identity not unique").
- **Settlement rules come from the plugin**; the server does two things:
  - It protects fields: those a user set or a review accepted (`user:`, `review:`) are never overwritten by automatic flows.
  - `FieldProvenance` replaces today's `LockedFields`: a lock is a group of fields whose source is `user`, so there are not two mechanisms. It keeps the granularity of `MetadataField`'s groups; the migration writes the locked groups as sourced from `user`.
  - It queues candidates for review.
- **Field strategies** (after stash's `identify`): a library's `ProviderOrder` gains a strategy for each metadata provider and group of fields: `overwrite` (the default), `fill` (only empty fields), `ignore`. A refresh asks the providers in order, merges by their strategies and respects protected fields as always. Third-party plugins can so add fields to movies or JAV (only headshots, only Chinese titles) without overwriting what `scraper-jav` settled; `scraper-jav`'s own settlement across sites is unaffected.
- **The review screen**, after stash's `ScrapeDialog`:
  - A row for each field, the current value on the left and the candidates on the right, with their sources and agreement, chosen field by field.
  - Related entities (people, studios, genres) are linked to existing ones or created.
  - Fields are handled in bulk, such as accepting every title two sources agree on.
- **Rules**:
  - Clearing a field, unprotecting it and restoring the source's value are three distinct actions.
  - A restore needs a traceable source value.
  - Accepting a candidate deletes no evidence of sources.
  - Values that lost are kept in `MetadataCandidate`, traceable.

### 3.5 Variants

`MediaSource` gains a general `Variant`:

| Field | Description |
| :--- | :--- |
| `Edition` | Free text: director's cut, extended… (where movies' parsed editions go) |
| `HardSubLanguage` | The language of hard subtitles (`zh-Hans`). JAV's `-C` goes here, as do movies with Korean hard subtitles |
| `Flags` | A set of flags from a vocabulary registered in `libs/core`: `uncensored` (an uncensored studio's work), `uncensored_leak`, `uncensored_crack` (decensored, by AI included), `restored`, `upscaled`, `remastered`, `imax`, `3d`, `vr` and others |

Flags are a vocabulary, not a column of an enumeration each: a new trait of versions needs only a flag registered with its parsing rule, with no change to the storage or the contracts. Each flag has a stable key and names in each language; flags not recognized (from a newer plugin) are kept as they are and shown by key.

Custom formats gain a specification kind `variant`, matching any of these. Users express preferences by scores, such as "prefer Chinese subtitles", "prefer leaks", "refuse AI decensoring".

### 3.6 Collections: Movies' Series and JAV's Series

JAV's series (シリーズ) and movies' series (such as "Harry Potter") are one concept: a group of related works. Both are Mavio's existing collections.

- **Into collections**: the plugin gives a collection's name and ID in the metadata (`tmdb_collection` for movies, `dmm_series`, `javdb_series` and others for JAV). With a library's `AutoCollections` on, a refresh puts the work into the collection by ID (by name without one), creating it if missing. JAV libraries have it on by default.
- **Collection pages**: show the collection's works; JAV collections also show the makers and labels of their works (from the members; a collection has no parent).
- **Follow**: Follow on a collection's page creates an import list whose source is that collection (`scraper-tmdb/collection?id=…`, `scraper-jav/series?dmm_series=…`), the same mechanism as following people and studios.
- **Adult collections**: collections are in the shared `collections` library, so the isolation rules (§10) cover them. Collections gain a derived attribute `Adult`: a collection created by an adult library's `AutoCollections`, or whose members all come from adult libraries, is adult. Adult collections follow the rules of JAV items: rated adult, hidden without the JAV capability, invisible to users without `AllowAdult`. In a mixed collection a user made by hand, JAV items are filtered for those without access as usual, and the collection stays visible.

### 3.7 The Genre Entity

Today's `Item.Genres` are strings, named in the language they were scraped in, and P32 has no genre names in several languages yet. They become references to entities:

| Field | Description |
| :--- | :--- |
| `Key` | A stable canonical key, such as `tmdb:878` or `jav:creampie`; items' `GenreKeys` reference it |
| `Names` | Display names in each language |
| `Aliases` | Raw words and aliases: the raw words scraped match canonical keys by alias |
| `ParentKeys` | Several parents (a genre graph, after stash's tags) |
| `MediaKinds` | The kinds it applies to, so that filters list only the relevant genres |
| `Content` | Whether it is a content genre; words that are not content (4K, 単体作品, セール) are registered as such and dropped when scraping |

- **The vocabulary comes from plugins and is kept in the server**: plugins reference canonical keys in metadata and give their vocabulary (names, aliases, hierarchy) through `GenreDefinitions`. The server keeps a copy, so genres still display with the plugin disabled; upgrading a plugin merges its vocabulary by key, never overwriting names and aliases an administrator changed.
- **Unmapped raw words** go to the review queue (§3.4), where an administrator assigns them to an existing genre or a new one; the decision is kept as that genre's alias.
- Movies and series gain too: TMDB's genres become canonical keys by ID with TMDB's names in each language, closing P32's missing genre names.

### 3.8 Kind Descriptors

Each library kind's traits are gathered in one table in `libs/core` (`KindSpec`). The server, scanning, acquisition and the isolation rules consult it, instead of testing for particular kinds here and there:

| Field | Description | `movies` | `jav` |
| :--- | :--- | :--- | :--- |
| `ItemKinds` | The kinds of items in the library | `movie` | `jav` |
| `Identity` | The identity scheme: the external ID or derived key that is an item's identity, used to group, match, block and deduplicate lists | `tmdb` | `code` (the code key) |
| `Adult` | Whether it is an adult library (§10) | No | Yes (fixed) |
| `RequiresProvider` | The media kind a metadata provider must serve for the library kind to appear; empty when always available | Empty | `MEDIA_KIND_JAV` |
| `Acquire` | Its package in the acquisition engine | `movie` | `jav` |
| `AutoCollections` | The default of automatic collections | Off | On |

A kind added later needs only a row in the table, with its resolver, acquisition package and plugin; isolation, the switch, the blocklist and import lists then apply by themselves.

---

## 4. The JAV Domain Model (`libs/core`)

### 4.1 Enumerations

| Type | Added |
| :--- | :--- |
| `LibraryKind` | `jav` |
| `ItemKind` | `jav`: a top-level item, `HasMedia` true |
| `JAVSystem` | `censored`, `amateur`, `uncensored`, `fc2`, `mib`, `unsure` |
| `StudioKind` | `maker`, `label` (besides the general `studio` and `network`) |
| `Provider` | Only `code`: the identity scheme of code keys. The sites' IDs (`dmm` (cid), `r18dev`, `javdb`, `javbus`, `avbase`, `mgstage`, `fc2`, `kmib`; people's `dmm_actress`, `javdb_actor`, `minnano`; studios' `dmm_maker`, `dmm_label`; series' `dmm_series`, `javdb_series`) are declared by `scraper-jav` with plugins' existing `ExternalIdKind`, not hard-coded in `libs/core`, so sites come and go without changing the server |
| `MediaKind` (plugin contract) | `MEDIA_KIND_JAV`. No new plugin capability: providing metadata for this media kind is the JAV capability (§5) |

The existing `ExtraKind` (`trailer`, `sample`), `ImageKind` (`primary`, `backdrop`, `screenshot`, `logo`) and `CreditKind` (`actor`, `director`) suffice unchanged.

### 4.2 The Item's JAV Field Group

| Field | Description |
| :--- | :--- |
| `Code` | The canonical display form. Unique by `CodeKey` within a library (when not empty). Grouping scans, matching acquisitions and deduplicating lists rely on it |
| `CodeKey` | Computed by `libs/jav` and written with `CodeRules` (the version of the rules that computed it, §4.6); the store only keeps it unique and never computes it (`store` does not depend on `jav`) |
| `JAVSystem` | Inferred from the code's shape and local evidence; an administrator may change it, and once locked it is no longer inferred |

Everything else uses the general fields:
- Titles: `Name`, `OriginalTitle` (the Japanese title).
- Dates: `PremiereDate` (release), `DigitalReleaseDate` (streaming release).
- Organization: `StudioIDs` (maker, label), `CollectionName` and `ExternalIDs["dmm_series"]` (series, §3.6), `GenreKeys` (§3.7), `Tags`.
- Others: `RemoteTrailers`, `ExternalIDs`, `FieldProvenance`.

**Rules**:
- `jav` items are only in `jav` libraries.
- `Code` must parse with `libs/jav`.
- Every `jav` item has a `Code`: files without a code never become items (§1).

### 4.3 Always Rated Adult

The `ParentalRating` of an item in an adult library (`KindSpec.Adult`, §3.8) is derived as 1000 (adult) by the store on every write and accepts no value from callers, as `InheritedRating` does. Restricted and children's profiles, and users with a `MaxParentalRating`, never see JAV.

### 4.4 Versions and Parts

- **Grouping**: files with one code belong to one work. Each version is a `MediaSource`, its `Variant` from the file name's hints parsed by `libs/jav`, its resolution from probing.
- **Duplicates**: two files with one version signature (`Variant` and resolution) and similar durations (differing by at most max(15 seconds, 10%)) are duplicate copies. They stay two `MediaSource`s, marked duplicate on the screens.
- **Parts** (Peach's `part_marker`, ported):
  - Markers: `cd|part|pt|disc|vol` followed by a number or `a–h`, circled numbers, FC2's `sp`/`gift`/`特典`.
  - An unmarked file followed by `-2`, `-3` is taken as part 1 only when the durations are similar.
  - Conflicting markers are not grouped.

### 4.5 Storage Ports

- `StudioRepository`, `ImportListRepository`, `MetadataCandidateRepository`.
- `ItemRepository.ByCode(libraryID, codeKey)`.
- `ItemQuery` gains `StudioIDs`, `Code` and `AddedByList` conditions.

Every repository test passes on SQLite and PostgreSQL.

### 4.6 Upgrading the Rules of Codes

`CodeKey` is derived and uniquely indexed, so any change to the rules of codes (`libs/jav`) may make stored keys stale: two items become one code, or an item's key changes. The rules are therefore versioned:

- `libs/jav.RulesVersion` is an integer, incremented by any change that alters a `Key`; a test fails when the goldens' diff changes a `Key` with the version unchanged.
- A server starting with items whose `CodeRules` is below the current version queues a `jav.rekey` job, which computes their keys again from each item's stored `Code` and its versions' file names.
  - An unchanged key: only the version is updated.
  - A changed key without conflict: the key is updated.
  - A conflict with another item: merged into the older item, moving versions, play state, favorites, source evidence and candidates, leaving a redirect and an entry in the review queue for an administrator to check.
  - File names in which no code is recognized any more: the item stays, marked for review, never deleted.
- The code keys of the wanted list, the blocklist and import lists are computed again by the same job.
- The genre vocabulary (§3.7) and the variant flags (§3.5) are versioned the same way; upgrading a plugin merges them by key and never deletes a key in use.

---

## 5. The Plugin Switch: No JAV by Default

- **The switch**: the server checks the kind descriptor's `RequiresProvider` (§3.8): whether an **installed and enabled** plugin provides metadata for `MEDIA_KIND_JAV`. What counts is installation and enablement, not whether the plugin is ready this moment: while it crashes or restarts, libraries stay visible and refreshes and syncs retry as for any plugin's failure, so that a restart never makes libraries vanish and reappear.
- **When it does not hold**:
  - Creating a library offers no `jav` kind.
  - Existing `jav` libraries are hidden from everyone (not deleted), and their scans, list syncs and acquisitions pause.
  - The RPCs of `mavio.jav.v1` all return `FailedPrecondition`.
  - The server tells clients that JAV is unavailable, and clients show no entry point.
  - Once the plugin is installed again, everything returns as it was.
- **The plugin catalog**: `scraper-jav` is marked `adult: true` in the first-party catalog, under an "Adult content" category. Installing it asks an administrator to confirm once, explaining what follows (a new library kind; no user sees it by default). The catalog does not collapse the category, but neither recommends nor preinstalls it.
- **Why the rules stay in the main repository**: the rules of codes, grouping in scans, matching acquisitions and the storage are the server's state and flows, equal to those of movies and series; moving them into a plugin would only split the server. The plugin is the switch itself, and provides every network capability (metadata, lists, discovery). This agrees with the existing principle of state in the server, network in plugins.

---

## 6. The Code Library `libs/jav`

A pure library depending only on `core`, added to depguard's list of libraries depending only on `core`.

```go
type Code struct {
    Display string         // SSIS-001, 300MIUM-1239, FC2-PPV-1234567, 092415_001, n1234
    Key     string         // the code key
    Prefix  string         // the letters (amateur codes' three-digit prefixes included)
    Number  string
    System  core.JAVSystem // a first guess from the shape alone
}

func FromFilename(name string) (Code, Hints, bool) // file names
func FromRelease(title string) (Code, Hints, bool) // release titles, scanned token by token
func FromProduct(id string) (Code, bool)           // sites' product IDs, such as DMM's cid
func Classify(c Code, ev Evidence) core.JAVSystem  // the system, from paths and known makers
func Same(a, b Code) bool
func QueryVariants(c Code) []string                // the forms searched for
func Variant(h Hints) core.MediaVariant            // -C, -UC, -U, leaks, cracks, restorations
func Part(h Hints) (part string, ok bool)
```

The rules ported (from Peach's `catalog_rules.py`, `metadata_routes.classify`, `catalog_versions.py` and `jav_editions.py`):

- **Padding and widths**:
  - Padded to 3 digits by default.
  - `SERIAL_WIDTHS` sets the exceptions, such as 4 digits for HEYZO.
  - Prefixes in `SHORT_SERIAL_PREFIXES` are not padded: `MCDV-24` and `MCDV-024` are two different works.
- **Prefixes**:
  - Amateur codes' three-digit prefixes (`300MIUM`).
  - A table of prefix aliases: cases verified to be one work with and without a prefix.
  - `h_` and shop prefixes stripped.
- **FC2**: every form normalized to `FC2-PPV-<number>`.
- **Date codes**:
  - The separator of `MMDDYY_NNN` and `MMDDYY-NNN` is part of the identity (1pondo uses `_`, Caribbeancom `-`) and is never rewritten.
  - The month and day must be valid, or it is not a code.
- **Tokyo-Hot**: `n####`, `k####`, `red-###`, always lowercase.
- **Other shapes**: HEYZO, labels with digits (`T28`, `S2MCR`), a table of kept suffixes (such as the `z` of `IBW-xxxz`).
- **Version tails**: Chinese subtitles, uncensored, `-U`, `-UC`, leaks, cracks, `-LTX`, `4K`, `FHD`.
- **Noise**: reposting sites' tags, promotional domains, UUIDs, stop words.
- **DMM's special editions**: a cid's trailing `v` (bonus edition) joins the main work; Blu-ray codes map to the digital codes.
- **Guarding against misreading**:
  - A table of MIB prefixes. `BF-` is a Japanese maker, never MIB.
  - Chinese marks and Western forms make a file name yield no code.
  - Creators' file names are not read as codes (`scrapes_as_jav`).

Tests: §16.2.

---

## 7. Scanning and Grouping (`libs/library`)

- **The resolver**: a `jav` library's resolver (`jav.go`) looks at files only, not folders. Each video file yields one result: the code, the variant, the part, a first guess of the system. `trailer`/`sample` suffixes and `extras` folders follow the existing rules. The directory names of the path are evidence for the system.
- **Grouping** is part of reconciliation, since it spans folders:
  1. The item is found by `(LibraryID, CodeKey)`. A virtual item found (a wanted work) becomes a physical one, keeping its ID and metadata.
  2. Files with one code become versions of one item; the parts of one version join into `Parts`.
  3. Files whose code is not recognized are ignored, only counted among the scan result's ignored files.
  4. The item's `Path` is the folder of its first version, used only to read and write local NFOs and images. Moving files does not change a work's identity.
  5. A file that disappears removes only its version; when the last one disappears, the existing `MissingSince` rules apply.
- **Local metadata**:
  - Kodi movie NFOs are read and written, compatible with MDCx's, Javinizer's and Peach's: `<num>`, `<studio>`, `<label>`, `<set>`, `<actor>`, `<premiered>`, `<genre>`.
  - Images: `poster.jpg`/`folder.jpg` is the portrait poster, `fanart.jpg` the landscape cover, `extrafanart/` the sample images.

---

## 8. Metadata: `plugins/scraper-jav`

### 8.1 Why One Aggregating Plugin

Today's refresh asks providers one after another in order, later ones overwriting earlier ones. It has nothing JAV needs: routing by system, settling field by field, accepting a value only when two sources agree, stopping once the required fields are complete, cooldowns per source, remembering that a source already said it has nothing. In the server, the general refresh would carry JAV's own logic; split into a plugin per site, plugins would call one another, which is not allowed, and cooldowns and settlement would have no home.

So it is **one Go process plugin**, declaring for `MEDIA_KIND_JAV` the capabilities `METADATA_PROVIDER`, `IMAGE_PROVIDER`, `DISCOVERY_PROVIDER` and `LIST_PROVIDER`, and the sites' IDs with `ExternalIdKind`. It is a process plugin because it needs long-lived connections, persistent cooldown state, a snapshot cache, and the challenge solving of P31.

### 8.2 Inside

```text
plugins/scraper-jav/
  sources/   a parser per site: r18dev, dmm (GraphQL), javbus, javdb, avbase, mgstage, makers (29 makers' sites),
             prestige, faleno, dahlia, onepondo (the 1pondo family), fc2, fc2cmadb, fc2ppvdb, javten, javarchive, avsox, kmib,
             sougouwiki, av_neme, minnano, avwikidb, javdatabase
  routes/    system → source chain (Peach's metadata_routes.ROUTES); an administrator may replace a whole chain (errors are reported, never silently ignored)
  settle/    settling fields: source tiers, source order per field, two sources agreeing, filling only empty fields, losing values returned as candidates
  access/    an interval between requests per site; on a 403 or a challenge page an exponential cooldown (15 minutes, doubling, at most 6 hours); 429's Retry-After;
             "said it has nothing" remembered for 7 days; a snapshot cache of 7 days (in the plugin's data directory)
  genres/    genres' canonical keys and localizations
  people/    actresses' details, aliases, headshot candidates
  lists/     import lists and discovery: actresses' works (DMM GraphQL by actress ID, JavDB's actor pages), studios' works, rankings, new releases, preorders;
             telling compilations apart (compilation_kind)
```

- **Source chains** (initially Peach's, changeable in the plugin's settings):
  - Censored: makers' sites (when local evidence recognizes one) → r18.dev → DMM → AVBase → JavBus → JavDB
  - Amateur: MGStage → the amateur wiki (素人系総合 Wiki) → av_neme → AVBase → JavBus → JavDB → r18.dev
  - Uncensored: the 1pondo family (when evidence points to it) → AVBase → JavBus → JavDB → avsox
  - FC2: JavDB → FC2 → fc2cmadb → fc2ppv-db → JAVten → JavArchive
  - MIB: k-mib.com only
  - Unsure: AVBase → JavBus → JavDB, each once
- **When to stop**:
  - Official sources are asked one by one, stopping once the required fields (title, cast, maker, release date) are complete.
  - Index sources are asked together as a tier, to get samples where two sources agree.
  - When only genres or the cover are missing, the first source giving them ends it.
  - Amateur works missing their cast go on to the wikis that identify performers.
- **Settlement**:
  - Source tiers: NFO > official > JavDB > other community sites > JavBus.
  - Per-field overrides: the cast trusts the identifying wikis and FC2's databases first.
  - A value two sources agree on is accepted; on a conflict the tiers decide, and the losing values are returned as candidates.
- **Network**: every request goes through the proxies the server configures (per site if chosen). Cloudflare challenges go to the challenge solvers. Sites needing cookies use credentials from the plugin's settings.

### 8.3 Contract Changes (`mavio.plugin.v1`, fields added only, numbers never reused)

- `MediaKind` gains `MEDIA_KIND_JAV`.
- `Lookup` gains `code`, `jav_system` and `path_hints`.
- `Metadata`:
  - gains `studios` (a list of `Reference`: name, original name, kind, external IDs, parent reference);
  - gains `field_evidence` (each field's sources and whether they agreed);
  - gains `candidates` (losing values, and people and studios whose identity is not unique);
  - gains `genre_keys`; a new method, `GenreDefinitions`, returns the plugin's genre vocabulary (§3.7);
  - sample images are `images` of kind `screenshot`.
- `PersonCredit` gains `gender`, `aliases` and `external_ids`.
- People's `Metadata` gains `profile`.
- A new service, `ListProviderService`:
  - `ListSources`: the kinds of lists available, with the schemas of their parameters and filters.
  - `FetchList`: a list's entries by page, each an identity with basic details.
- `DiscoveryProviderService` gains `GetStudio`, symmetric with `GetPerson`, returning the logo, website and hierarchy.

### 8.4 Images

- **Covers**: DMM's `pl` image is the full landscape cover, kept as `backdrop`; the portrait `primary` poster is its right half, cropped by `libs/imaging`. When a source gives a portrait image itself (MGStage, FC2), it is used. Face-aware cropping is a later improvement, its model run as WASM on wazero, keeping CGO out.
- **Sample images** are kept as `screenshot`.
- **Actresses' headshots**:
  - Come from a separate WASM plugin, `scraper-gfriends`, which reads Gfriends' `Filetree.json` and picks images by the priority of their source directories, at least 300 px.
  - It too takes effect only when the JAV capability is present.
  - Verifying headshots by face is a later improvement.

### 8.5 Genres

- JAV's genres are the genre entities of §3.7 whose keys begin with `jav:`, named in ja, zh-Hans, zh-Hant and en, their vocabulary released with the plugin and handed to the server by `GenreDefinitions`. The data comes from Peach's `CONTENT_GENRES`, `CONTENT_ALIASES` and `NON_CONTENT_GENRES`, turned from Chinese words into canonical keys.
- Words that are not content (4K, 単体作品, セール) are registered as such and dropped when scraping.
- Unmapped words go to the review queue for an administrator to classify; the decisions are kept as genres' aliases (as Peach's `genre_decision`).
- Display names follow the client's language.

### 8.6 Languages and AI

- **Titles**: `ja` is the original title; `zh` prefers JavDB's Chinese title; `en` is r18.dev's English title; without one, the original title. `OriginalTitle` is always the Japanese title.
- **AI settings** gain `AdultModels`, one for each use: translating titles and overviews, translating subtitles, the assistant. Each is `ai/<provider>/<model>`, a cloud service allowing adult content or a local model.
- **When none is chosen**: adult content is sent to no model, whether as the assistant's context, for subtitle translation or for metadata translation.
- **The criterion** is §10's `IsAdult` predicate.

---

## 9. Acquisition (`libs/acquire/jav`)

Alongside `movie` and `series`, sharing quality definitions, profiles, custom formats, delay profiles, the queue, history, the blocklist and importing.

- **Wanted**:
  - Added by code by hand, from the discovery page, or by an import list. Each becomes a virtual `jav` item with `Wanted`.
  - Search cadence (Peach's ADR-0090): daily within 90 days of release, every 7 days after; after 3 searches in a row with nothing, it is deferred, and RSS still matches it.
- **Search**:
  - `t=search&q=<the code's forms>`, in Newznab's XXX tree (without 6060, image sets).
  - sukebei and JAV sites are reached through Cardigann definitions in `plugins/indexers`.
  - The sites of Peach's `magnet_chain` are ported as indexer definitions, not into the acquisition engine.
- **Parsing and matching**:
  - `libs/jav.FromRelease` scans for the code token by token; `libs/release` gives the quality as usual.
  - Only `jav.Same` true is a match.
  - Trailers, samples and compilations of several codes are rejected.
- **Decisions**: all of Radarr's specifications, plus §3.5's `variant` custom formats.
- **Profiles**: of three kinds, `movie`, `series` and `jav`; JAV uses movies' quality definitions.
- **Downloads**: download clients gain a `jav` category; cloud offline downloads (115, PikPak) work as well.
- **Importing**: matched by code once more, checked with ffprobe, placed by the naming template, then only the target folder scanned.
- **Naming tokens**: `{Code}`, `{Title}`, `{Original Title}`, `{Maker}`, `{Label}`, `{Series}`, `{Actresses}` (optionally only the first N), `{Release Date}`, `{Release Year}`, `{Variant}` (`-C`, `-UC`), `{Quality Title}`, `{Part}`. The default folder is `{Maker}/{Code}`, the default file name `{Code}{Variant}`.
- **Requests**: not offered in the first version. When needed, a `RequestJAV` permission with quotas of its own.

---

## 10. Isolating Adult Content

One predicate, `core.IsAdult(library | item)`: the item's library has `KindSpec.Adult` (§3.8), or it is an adult collection (§3.6).

**Filtering is implemented once**: `AllowAdult` joins the existing `ContentLimits` and, like `MaxParentalRating`, goes down to the store in `ItemQuery.Limits`, which the store applies to every item query. A new API, hub or plugin interface that passes `Limits` as usual obeys it by itself; a test goes through every RPC returning items as a user without access and checks that none is adult. The rules below for areas across libraries are exclusions on top of it.

Applied everywhere below:

| Area | Rule |
| :--- | :--- |
| Availability | Without a plugin with the JAV capability, nothing appears (§5) |
| Rating | Always rated adult (§4.3); adult collections too (§3.6) |
| Library access | `LibraryAccess.AllowAdult`, off by default. Off, adult libraries are invisible whether or not `Libraries` is "all"; on, adult libraries follow `Libraries`' usual rules. Administrators are not restricted. Users with restricted profiles cannot turn it on |
| Home and hubs | Hubs across libraries (continue watching, popular, available requests) leave adult libraries out; an adult library's hubs appear only if the user pins it to Home |
| Global search | Excluded by default; included when searching within a JAV library |
| Assistant and AI | Only `AdultModels` (§8.6) |
| Discovery, requests, import lists | JAV has a discovery page of its own; movies' and series' requests and lists do not touch JAV |
| DLNA, casting, Watch Together | DLNA exposes no adult library by default (it can be enabled in the plugin's settings); Watch Together shows no title or cover to participants without access |
| mavio.dev and sharing with friends | Adult libraries are not listed when sharing by default and need confirming separately; data pushed to mavio.dev (Homes, notifications) contains no adult item's title or image |
| Notifications and the activity log | Outgoing notifications read "1 JAV work is ready" by default, with no title or cover; configurable |
| Clients | Entry points appear only when the server says the current user can see adult libraries; previews on the lock screen and in recent apps are blurred |

**App stores**: the clients carry no adult content; all of it comes from the user's own server, as for Plex and Infuse. The code paths are the same on every platform, with nothing removed for a store. Demo servers for app review never install the JAV plugin. The policy risk is confirmed separately before release.

---

## 11. Storage (`libs/store`)

Changes to the ent schema, with a migration for each of SQLite and PostgreSQL:

- **`studios` and its tables**: `studio_aliases`, `studio_external_ids` (unique `(provider, external_id)`), `item_studios` (ordered). They replace the strings of `Item.Studios`.
- **Migrating studios**: an appended migration makes studio entities from the existing strings of `Item.Studios` by name and writes `item_studios`; later refreshes add external IDs and logos; different entities with one name go to review. Genres migrate the same way: existing strings become genres without provider keys by name, merged by the providers' keys at the next refresh.
- **Genres**: `genres`, `genre_names`, `genre_aliases`, `genre_parents`, `item_genres`, replacing the strings of `Item.Genres`.
- **Collections**: collection items gain a derived column `adult`.
- **`items`**: gains `code`, `code_key`, `code_rules`, `jav_system` and `field_provenance` (JSON, replacing `locked_fields`), with a partial unique index `(library_id, code_key) WHERE code_key <> ''`.
- **`media_sources`**: gains `edition`, `hard_sub_language` and `variant_flags` (a list).
- **People**: `people` gains `gender`, `disambiguation`, `profile` and `merged_into`; a new `person_aliases`; `person_external_ids` allows several IDs of one provider.
- **Import lists**: `import_lists`, `import_list_items` (the entries each list was last seen with).
- **The blocklist**: `blocked_titles` generalized to `(kind, provider, external_id)`.
- **Review**: `metadata_candidates`.
- **Field strategies**: libraries' provider orders gain strategies per group of fields.
- **Access**: library access records gain `allow_adult`.

---

## 12. API

- **General**:
  - The `Item` message gains the JAV field group and `studio_ids`; `ItemQuery` gains `studio_ids` and `code`.
  - `StudioService`: listing, details, editing, merging.
  - `PersonService`: gains merging and editing aliases.
  - `ImportListService`: adding, editing, deleting, syncing now, listing the kinds of sources.
  - `MetadataReviewService`: listing candidates, accepting or rejecting field by field, bulk actions, classifying genres.
  - `BlocklistService`: the generalized blocklist.
  - `GenreService`: listing genres, editing names and aliases, merging, the hierarchy.
- **JAV** (`mavio.jav.v1`): `JAVService`, giving the capability's state, adding a wanted work by code, looking up by code, and diagnostics of systems and routes.
- The kinds of `WantedService` and `ProfileService` gain `jav`.
- Read-only RPCs are annotated `NO_SIDE_EFFECTS`; requests are validated with protovalidate.

---

## 13. Clients

- **The web first**:
  - Library page: a poster wall, filtered by actress, maker, label, series, genre, system, variant and release year.
  - Work details: code, original title, the cast with headshots, studio links, genres, a gallery of sample images, trailers, versions and parts, markers of fields' sources.
  - Actress page: details, aliases, works, a Follow button.
  - Studio page: logo, hierarchy, works, a Follow button.
  - Other pages: new from follows, discovery, managing import lists, the review queue, the wanted list.
- **The Apple, Android and TV apps** follow in the order of [Clients](clients.md). The TV apps only browse and play.
- **The design system**: codes as monospaced tags; variants as small badges (Chinese subtitles, uncensored, leak, 4K, VR).

---

## 14. Dependency Direction

```text
apps/server ──▶ library ──▶ jav ──▶ core
     ├──────▶ acquire ──▶ jav / release ──▶ core
plugins/scraper-jav ──▶ plugin ──▶ proto
                   └──▶ jav (first-party plugins may use pure libraries)
```

depguard's rules enforce it ([Architecture §3.2](architecture.md#32-dependency-direction)).

---

## 15. Phases

| Phase | Contents | Done when |
| :--- | :--- | :--- |
| **P33 General foundation** | Kind descriptors (`KindSpec`); the Studio entity (replacing the strings; `scraper-tmdb` giving companies' and networks' IDs and logos); the genre entity (TMDB genres' keys and names in each language); extensions of people; variants, the flag vocabulary and `variant` custom formats; field strategies and `FieldProvenance` replacing `LockedFields`; import lists and follows (first `scraper-tmdb`'s people, companies, collections, keywords and popular lists); the generalized blocklist; metadata review's domain model and API | After following a director, their new film appears as a wanted item; Studio pages can be browsed; movies' custom formats score by variant; a Chinese client sees genres' Chinese names |
| **P34 JAV library and metadata** | `libs/jav` (every Peach case passing); JAV's enumerations and field group; the plugin switch; forced rating and `AllowAdult`; scanning and grouping; NFOs; `scraper-jav`'s source chains, settlement, cooldowns, caches, proxies and challenge solving; the genre graph; poster cropping; `scraper-gfriends`; the review screen; the web's library page, details, actress pages and Studio pages | Accepted against Peach's replay snapshots and a list of real file names; on a sample of 500 codes, each system's hit rate and accuracy at least Peach's; users without access see JAV in none of §10's areas |
| **P35 JAV acquisition and follows** | `acquire/jav`; JAV's indexer definitions; the download category; naming; `scraper-jav`'s list providers (actresses' works, studios' works, rankings, new releases) and discovery page; compilation filters | Following an actress → a new work appears → searched automatically → downloaded → imported → grouped into an existing work, end to end |
| **P36 JAV clients** | Browsing and playback on Apple, Android and TV, with privacy blurring | Each platform passes [Clients](clients.md)' acceptance |

P33 is worth having for movies and series on its own, and may ship before JAV. The phases' progress is in the [Roadmap](roadmap.md).

---

## 16. Upstreams and Ported Tests

### 16.1 Recording Upstream Commits

The upstream commits are written in one file, `tools/testport/upstreams.toml`: the export scripts read it, the documents cite it.

| Upstream | Repository | Commit ported from | Used for |
| :--- | :--- | :--- | :--- |
| Peach | `github.com/peach-mitao/peach` | `9ecef3d4ec4694218efabf03551eb40a48d559a4` (2026-11-17) | Rules of codes, sources and parsers, settlement, genres, identities, feeds, cooldowns; tests and replay snapshots |
| Whisparr-Eros | `github.com/Whisparr/Whisparr-Eros` | `3881db749d6edbd14599eabab34c4dd2c594df77` | Positive and negative release titles with codes, XXX categories, the monitoring model |
| stash | `github.com/stashapp/stash` | `4de2351e7cc990d7ccd7cb6c84c275cd53bf6e55` | Studio hierarchy, the tag graph, per-field strategies, the interactions of review and merging |

- Every ported file names its origin at the top by a GitHub permalink with the commit, never a local path: `// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py (normalise_code_key, …)`.
- **Following upstream changes**:
  1. Change the commit in `upstreams.toml`.
  2. Export the golden files again (§16.2).
  3. Read the goldens' diff, then upstream's `git log <old>..<new>` on the files concerned.
  4. Port the code by the diff, updating the commit and the goldens in the same commit.

### 16.2 Ported Tests: Goldens Run at the Upstream Commit

Peach's tests are Python unittest with their cases in code, which cannot be copied. Instead, **Peach is the oracle**:

1. `tools/testport` gains a Peach source whose exporter is a Python script, run with `uv run` on a checkout of Peach at that commit.
2. The inputs have three parts: the string arguments of the functions under test, collected from Peach's test files by AST; the real file names in Peach's tests; a corpus of our own.
3. Peach's own functions compute the outputs, written as JSONL `{id, fn, input, output, origin}`, where `origin` is a GitHub permalink with the commit to the line of the upstream test, with no local path. They go by purpose into `libs/jav/testdata/code/`, `testdata/variant/`, `testdata/part/` and `testdata/system/`. No directory is named after an upstream, and goldens are never edited by hand.
4. Go tests read the goldens table-driven. Cases not to be matched are skipped by ID with a reason; silently dropping cases is not allowed.

| Peach test or data | Ported to | How |
| :--- | :--- | :--- |
| `test_jav_code_domain.py` (115 tests), `test_clear_camera_filename_codes.py`, `test_code_creators.py` | `libs/jav` | Goldens |
| `test_metadata_routes.py` (deciding systems) | `libs/jav` (Classify) | Goldens |
| The tests of `catalog_versions` and parts | `libs/jav` (Variant, Part) | Goldens |
| `test_metadata_routes.py` (source chains and stopping rules), `test_metadata_policy.py` | `scraper-jav/routes`, `settle` | Rewritten case by case as table-driven Go tests, keeping the case IDs |
| `test_genre_taxonomy.py` | `scraper-jav/genres` | Goldens |
| `test_scraping_access.py` | `scraper-jav/access` | Rewritten with `testing/synctest` |
| `test_metadata_dmm.py`, `test_metadata_r18dev.py`, `test_metadata_fc2.py`, `test_metadata_kmib.py`, `test_metadata_seesaa*.py`, `test_javdb_public.py`, `test_minnano_av.py` | `scraper-jav/sources` | Each parser's input pages with expected outputs, as goldens |
| `tests/fixtures/source-replay/{avbase,dmm,javbus,r18dev}` | `plugins/scraper-jav/testdata/replay/` | Copied as is, their origin recorded |
| `test_feeds.py` (telling compilations apart, deduplication) | `scraper-jav/lists` | Goldens |
| The code matching and variant parts of `test_magnet_chain.py` and `test_downloads_resource_search.py` | `libs/jav.FromRelease` | Goldens |
| Whisparr's `ParseMovieTitleFixture.cs` L164–196 (JAV's positive and negative cases) | `libs/jav.FromRelease` | The existing testport flow |

Peach's tests of its web pages, review and merging are bound too closely to its database to port; they serve only as references for behavior.

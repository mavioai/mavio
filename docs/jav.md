# JAV in Mavio

> English | [简体中文](jav.zh-CN.md)

> JAV is a media type alongside movies and series: Japanese censored, amateur, uncensored and FC2 works and Korean MIB, identified by their codes (番号). Its rules and flows live in the server, and it appears only once a plugin providing metadata for JAV, `plugins/scraper-jav`, is installed; adult content is isolated from every user by default. The Studio and genre entities, people's aliases and merging, import lists and follows, metadata review and the variants of media sources added for it are general capabilities that movies and series use too. Related: [Architecture](architecture.md) · [Domain](domain.md) · [Plugins](plugins.md) · [Accounts](accounts.md) · [Clients](clients.md) · [Roadmap](roadmap.md)

---

## 0. Summary

1. **`jav` is a library kind alongside `movies` and `shows`**, and its items are of kind `jav` too (one work each). The code is in the main repository, but **it appears only once a plugin providing metadata for `MEDIA_KIND_JAV` (`scraper-jav`) is installed and enabled** (below, "the JAV capability"): the library kind, the pages, the API and the clients' entry points all follow that condition.
2. **The code is a work's identity**, as the TMDB ID is a movie's. The rules of codes are gathered in the pure library `libs/jav`, ported from Peach with its tests.
3. **General capabilities** land before or with JAV:
   - **A `Studio` entity**: movies' production companies, series' networks, JAV's makers and labels (レーベル), with aliases, external IDs and logos. JAV's series are the collections movies already have (§3.6).
   - **A genre entity**: canonical keys, names in each language and aliases (§3.7).
   - **People's aliases, gender and merging.**
   - **Import lists and follows**: the titles of external lists added to the wanted list periodically; a "follow" is an import list bound to a person, a Studio or a collection.
   - **Metadata review**: losing candidate values kept and reviewed field by field.
4. **Metadata comes from one aggregating plugin, `scraper-jav`**: source chains chosen by system, fields settled across sites, cooldowns and caches inside the plugin.
5. **Acquisition reuses the same engine**: JAV's decisions beside movies' in `libs/acquire`, matching by code. Preferred variants (Chinese subtitles, uncensored) are expressed by the general variant attributes and custom formats.
6. **Adult content is isolated**:
   - JAV libraries are always adult libraries, and their works always rated adult.
   - Users' access records have an `AllowAdult` switch, off by default.
   - A user allowed adult content chooses where it appears: hidden, apart in its own libraries (the default), or mixed with the rest; a device can hide it from whoever uses it.
   - What leaves the user's own view (DLNA, sharing, mavio.dev, notifications) leaves adult content out whatever the user chose.
   - AI uses only the model an administrator chose for adult content; with none chosen, nothing adult is sent to any model.
7. **Scope**: Japanese censored, amateur, uncensored and FC2 works, and Korean MIB. Files without a code (Western, Chinese and others) are not JAV, and `jav` libraries ignore them.

---

## 1. Scope and Terms

| Term | Meaning |
| :--- | :--- |
| Code (番号) | The number a publisher gives a work: `SSIS-001`, `300MIUM-1239`, `FC2-PPV-1234567`, `092415_001`, `HEYZO-1380`, `n1234` |
| Code key | The normalized key of a code, compared to deduplicate and match |
| System | The publishing system a code belongs to, deciding which sources are asked: `censored`, `amateur`, `uncensored`, `fc2`, `mib`, `unsure` (shaped like a code, with too little evidence) |
| Work | The release one code stands for, one `jav` item |
| Version | One of a work's files: another resolution, Chinese hard subtitles, an uncensored leak or crack; one `MediaSource` |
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
| People | Stable identities | Frequent renames, actors to hide |
| Acquisition | Searched by TMDB ID, matched by title | Searched by code as text, written every way in release titles |
| Visibility | Ordinary content | Adult content, isolated by default |

The three projects drawn on; their upstream commits are recorded in §16:

- **Peach**: the rules of codes, grouping versions and parts, the source chains of each system, settling fields, actresses' identities and headshots, feeds, cooldowns. The main source of ports.
- **Whisparr-Eros**: adult content sharing one acquisition engine with movies; performers and studios as entities to monitor (implemented here by import lists); the After Date filter; exclusions.
- **stash**: genres with aliases; a dialog reviewing old and new values field by field (`ScrapeDialog`); merging makes the source entity's names aliases of the target; matching entities by external ID, then name, then alias, accepting only a unique match.

---

## 3. General Capabilities (Not Only for JAV)

### 3.1 The Studio Entity

The strings in `Item.Studios` are matched to entities.

| Field | Description |
| :--- | :--- |
| `ID`, `Kind` (`StudioKind`: `studio`, `network`, `maker`, `label`), `Name`, `OriginalName` | |
| `Aliases` | Aliases; merging makes the merged studio's names aliases of the target |
| `ExternalIDs` | `tmdb_company`, `tmdb_network`, `dmm_maker`, `dmm_label` and others |
| `Images` | `logo` |

- `Item.StudioIDs` are a work's studios, in order. A JAV work's maker and label are both in that list, told apart by their kinds.
- Matching: external ID, then name, then a unique alias. With several candidates nothing is guessed; they are left to review as candidates (§3.4).
- Merging points works and follows to the target, adds the merged studio's names and external IDs to it, and deletes the merged studio.
- Movies gain too: Studio pages (logo, works), and studios to follow (§3.3).

### 3.2 People's Aliases, Gender and Merging

- `Aliases []PersonAlias{Name, Language}`: former stage names, readings, romanizations and translations are all aliases.
- `Gender`: `female`, `male` or empty. JAV pages hide actors by default.
- **Merging** moves aliases, external IDs, credits, follows and images to the target person, then deletes the merged person. An actress who changed her name and has two pages on a site is handled by merging.
- Matching: external ID, then name, then a unique alias. Names of a single word take no part in matching by name (Peach's `is_short_single_name`).
- Height, measurements, debut year and such go into the person's overview, with no structured fields.

### 3.3 Import Lists and Follows

One mechanism, after Radarr's and Sonarr's import lists.

**`ImportList`**:

| Field | Description |
| :--- | :--- |
| `Kind` | `movie`, `series`, `jav` |
| `Plugin`, `List`, `Params` | The source: the plugin's ID, the kind of list, and parameters validated against the schema the plugin's `ListSources` gives. For example the TMDB plugin's `person{id=525}` and `company{id=41077}`, `scraper-jav`'s `actress{id=…}`, `maker{id=…}`, `label{id=…}`, `ranking` and `new` |
| `Subject` | Optional, the `PersonID`, `StudioID` or collection ID it is bound to. A list with one is a "follow" |
| `LibraryID`, `QualityProfileID`, `Tags` | The library the titles added go to, their quality profile and tags |
| `Monitor` | `none`: listed as unmonitored virtual items; `wanted`: monitored, and searched at once if `SearchOnAdd` |
| `After` | Only titles released after this date; a follow sets the day it was made |
| `Filters` | Filters the list's source declares. JAV's: exclude compilations, exclude VR |

**Syncing** (the `acquisition.import_lists` job, every 6 hours and once when a list is created):
1. Pages are fetched from the plugin's `ListProviderService.FetchList`. Each entry gives an identity (TMDB ID, TVDB ID or code) and basic details (title, date, cover, cast).
2. Titles already in the library, already wanted or on the blocklist are skipped.
3. The rest become **virtual items** with `Wanted` (`AddedBy` recording the list), their first metadata the list's basic details. Full scraping waits until one is monitored, opened or its file arrives, so that following an actress with two thousand works does not set off two thousand scrapes.
4. Nothing is done when a title leaves the list. A list whose plugin is unavailable pauses and says why.

**Follow** is the screens' word: Follow on a person's, a Studio's or a collection's page creates an import list bound to it. It works for movies as well, following Nolan or A24. The "new from follows" page is a query: items recently added by lists with a `Subject`.

**The blocklist**: Seerr's `BlockedTitle` (never to be requested) serves also as the import exclusions (never to be added by a list). Keyed today by TMDB ID, it becomes keyed by `(Kind, Provider, ExternalID)`, JAV by its code key (provider `code`). Not This One on a list's page writes it to the blocklist.

**Discovery** stays live, as for movies: the plugin is asked each time and nothing is stored. JAV's discovery page shows the pages of `scraper-jav`'s best sellers and new releases, fetched through `ImportListService.FetchImportListPage`, each work marked when a library has it, it is wanted or blocklisted, with Add and Not This One. What is followed for long is an import list.

### 3.4 Metadata Review

A general mechanism that JAV uses first.

- **`MetadataCandidate`**: `ItemID`, `Field` (a group of `MetadataField`), `Value`, `Sources`, `Status` (`pending`, `accepted`, `rejected`), `Reason` (such as "sources conflict", "identity not unique").
- **Settlement rules come from the plugin**: it returns the settled values, with the losing values and the people and studios whose identity is not unique as candidates. The server only keeps the candidates in the review queue.
- **Accepting a candidate** writes it to the field and locks the field's group (the existing `LockedFields`), so that later refreshes leave it.
- **The review screen**, after stash's `ScrapeDialog`: a row for each field, the current value on the left and the candidates with their sources on the right, accepted or rejected field by field; related entities (people, studios) are linked to existing ones or created.

### 3.5 Variants

`MediaSource` gains a general `Variant`:

| Field | Description |
| :--- | :--- |
| `Edition` | Free text: director's cut, extended… (where movies' parsed editions go) |
| `HardSubLanguage` | The language of hard subtitles (`zh-Hans`). JAV's `-C` goes here |
| `Uncensored` | `none`, `leak`, `crack` (decensored, by AI included) |

Custom formats gain a specification kind `variant`, matching any of these. Users express preferences by scores, such as "prefer Chinese subtitles", "prefer leaks", "refuse AI decensoring".

### 3.6 Collections: JAV's Series

JAV's series (シリーズ) and movies' series (such as "Harry Potter") are one concept, both Mavio's existing collections.

- **Into collections**: the plugin gives a collection's name and ID in the metadata (`tmdb_collection` for movies, `dmm_series` for JAV). With a library's `AutoCollections` on, a refresh puts the work into the collection by ID, creating it if missing. JAV libraries have it on by default.
- **Follow**: Follow on a collection's page creates an import list whose source is that collection, the same mechanism as following people and studios.
- **Adult collections**: collections are in the shared `collections` library, so the isolation rules (§10) cover them. Collections created by a JAV library's `AutoCollections` are marked `Adult` and follow the rules of JAV items. In a collection a user made by hand, JAV items are filtered for those without access as usual, and the collection stays visible.

### 3.7 The Genre Entity

Today's `Item.Genres` are strings, named in the language they were scraped in. JAV's genres come from a dozen sites in several languages and must be unified before they can filter, so they become references to entities:

| Field | Description |
| :--- | :--- |
| `Key` | A stable canonical key, such as `tmdb:878` or `jav:creampie`; items' `GenreKeys` reference it |
| `Names` | Display names in each language |
| `Aliases` | The raw words scraped match canonical keys by alias |

- **The vocabulary comes from plugins and is kept in the server**: plugins reference canonical keys in metadata and give their vocabulary through `GenreProviderService.ListGenres`. The server keeps a copy, merged by key when a plugin is upgraded.
- **Unmapped raw words** go to the review queue, where an administrator assigns them to an existing genre or a new one; the decision is kept as that genre's alias.
- Movies and series gain too: TMDB's genres become canonical keys by ID, with TMDB's names in each language.

---

## 4. The JAV Domain Model (`libs/core`)

### 4.1 Enumerations

| Type | Added |
| :--- | :--- |
| `LibraryKind` | `jav`; `LibraryKind.Adult()` is true for it |
| `ItemKind` | `jav`: a top-level item, `HasMedia` true |
| `JAVSystem` | `censored`, `amateur`, `uncensored`, `fc2`, `mib`, `unsure` |
| `StudioKind` | `maker`, `label` (besides the general `studio` and `network`) |
| `Provider` | `code`: the identity scheme of code keys. The sites' IDs (`dmm`, `javdb`, `javbus`, `dmm_actress`, `dmm_maker`, `dmm_series` and others) are declared by `scraper-jav` with plugins' existing `ExternalIdKind`, not hard-coded in `libs/core` |
| `MediaKind` (plugin contract) | `MEDIA_KIND_JAV`. No new plugin capability: providing metadata for this media kind is the JAV capability (§5) |

The existing `ExtraKind` (`trailer`, `sample`), `ImageKind` (`primary`, `backdrop`, `screenshot`) and `CreditKind` (`actor`) suffice.

### 4.2 The Item's JAV Field Group

| Field | Description |
| :--- | :--- |
| `Code` | The canonical display form |
| `CodeKey` | Computed by `libs/jav` and written; unique within a library (when not empty). Grouping scans, matching acquisitions and deduplicating lists rely on it. The store only keeps it unique and never computes it (`store` does not depend on `jav`) |
| `JAVSystem` | Inferred from the code's shape and local evidence; an administrator may change it |

Everything else uses the general fields:
- Titles: `Name`, `OriginalTitle` (the Japanese title).
- Dates: `PremiereDate` (release).
- Organization: `StudioIDs` (maker, label), `CollectionName` and `ExternalIDs["dmm_series"]` (series), `GenreKeys`, `Tags`.
- Others: `RemoteTrailers`, `ExternalIDs`.

**Rules**: `jav` items are only in `jav` libraries; every `jav` item has a `Code` that parses with `libs/jav`.

### 4.3 Always Rated Adult

The `ParentalRating` of an item in an adult library is derived as 1000 (adult) by the store on every write and accepts no value from callers, as `InheritedRating` does. Restricted and children's profiles, and users with a `MaxParentalRating`, never see JAV.

### 4.4 Versions and Parts

- **Grouping**: files with one code belong to one work. Each version is a `MediaSource`, its `Variant` from the file name's hints parsed by `libs/jav`, its resolution from probing.
- **Parts** (Peach's `part_marker`, ported):
  - Markers: `cd|part|pt|disc|vol` followed by a number or `a–h`, circled numbers, FC2's `sp`/`gift`/`特典`.
  - An unmarked file followed by `-2`, `-3` is taken as part 1 only when its duration lies within 1.5 times of the marked parts' (neither below the shortest divided by 1.5 nor above the longest times 1.5).
  - Conflicting markers are not grouped.

### 4.5 Storage Ports

- `StudioRepository`, `GenreRepository`, `ImportListRepository`, `MetadataCandidateRepository`.
- `ItemRepository.ByCode(libraryID, codeKey)`.
- `ItemQuery` gains `StudioIDs` and `Code` conditions.

Every repository test passes on SQLite and PostgreSQL.

---

## 5. The Plugin Switch: No JAV by Default

- **The switch**: whether an **installed and enabled** plugin provides metadata for `MEDIA_KIND_JAV`. What counts is installation and enablement, not whether the plugin is ready this moment: while it restarts, libraries stay visible and refreshes retry as for any plugin's failure.
- **When it does not hold**:
  - Creating a library offers no `jav` kind.
  - Existing `jav` libraries are hidden from everyone (not deleted), and their scans, list syncs and acquisitions pause.
  - The RPCs of `mavio.jav.v1` all return `FailedPrecondition`.
  - Clients show no entry point.
  - Once the plugin is enabled again, everything returns as it was.
- **Telling the clients**: when installing, uninstalling, enabling or disabling a plugin turns the switch, the devices of the users who may see the `jav` libraries are sent `LibraryChanged` for them, and fetch the libraries they show again.
- **The plugin catalog**: `scraper-jav`'s category is Adult content (`CATEGORY_ADULT`), in its manifest and the first-party catalog. Installing a plugin of this category asks an administrator to confirm once, explaining that a new library kind appears and no user sees it by default. It is neither recommended nor preinstalled.
- **Why the rules stay in the main repository**: the rules of codes, grouping in scans, matching acquisitions and the storage are the server's state and flows, equal to those of movies and series. The plugin is the switch itself, and provides every network capability (metadata, lists, discovery). This agrees with the existing principle of state in the server, network in plugins.

---

## 6. The Code Library `libs/jav`

A pure library depending only on `core`, added to depguard's list of libraries depending only on `core`.

```go
type Code struct {
    Display string         // SSIS-001, 300MIUM-1239, FC2-PPV-1234567, 092415_001, n1234
    Key     string         // the code key
    System  core.JAVSystem // a first guess from the shape alone
}

func FromFilename(name string) (Code, Hints, bool) // file names
func FromRelease(title string) (Code, Hints, bool) // release titles, scanned token by token
func FromProduct(id string) (Code, bool)           // sites' product IDs, such as DMM's cid
func Classify(c Code, ev Evidence) core.JAVSystem  // the system, from paths and known makers
func QueryVariants(c Code) []string                // the forms searched for
```

`Hints` carry the variant and the part; two codes are the same when their `Key`s are.

The rules ported (from Peach's `catalog_rules.py`, `metadata_routes.classify`, `catalog_versions.py` and `jav_editions.py`):

- **Padding and widths**: padded to 3 digits by default; `SERIAL_WIDTHS` sets the exceptions (4 digits for HEYZO); prefixes in `SHORT_SERIAL_PREFIXES` are not padded (`MCDV-24` and `MCDV-024` are two works).
- **Prefixes**: amateur codes' three-digit prefixes (`300MIUM`); verified prefix aliases; `h_` and shop prefixes stripped.
- **FC2**: every form normalized to `FC2-PPV-<number>`.
- **Date codes**: the separator of `MMDDYY_NNN` and `MMDDYY-NNN` is part of the identity (1pondo uses `_`, Caribbeancom `-`) and is never rewritten; the month and day must be valid.
- **Tokyo-Hot**: `n####`, `k####`, `red-###`, always lowercase.
- **Other shapes**: HEYZO, labels with digits (`T28`, `S2MCR`), kept suffixes (such as the `z` of `IBW-xxxz`).
- **Version tails**: Chinese subtitles, uncensored, `-U`, `-UC`, leaks, cracks, `4K`, `FHD`.
- **Noise**: reposting sites' tags, promotional domains, UUIDs, stop words.
- **DMM's special editions**: a cid's trailing `v` joins the main work; Blu-ray codes map to the digital codes.
- **Guarding against misreading**: a table of MIB prefixes (`BF-` is a Japanese maker); Chinese marks and Western forms make a file name yield no code; creators' file names are not read as codes.

Tests: §16.2.

---

## 7. Scanning and Grouping (`libs/library`)

- **The resolver**: a `jav` library's resolver looks at files only, not folders. Each video file yields the code, the variant, the part and a first guess of the system. `trailer`/`sample` suffixes and `extras` folders follow the existing rules. The directory names of the path are evidence for the system.
- **Grouping** is part of reconciliation, since it spans folders:
  1. The item is found by `(LibraryID, CodeKey)`. A virtual item found (a wanted work) becomes a physical one, keeping its ID and metadata.
  2. Files with one code become versions of one item; the parts of one version join into `Parts`.
  3. Files whose code is not recognized are ignored, only counted among the ignored files.
  4. The item's `Path` is the folder of its first version, used only to read and write local NFOs and images.
  5. A file that disappears removes only its version, which the scan of the folder it left removes even when the item's other folders are unchanged; when the last one disappears, the existing `MissingSince` rules apply.
- **Upgraded rules**: every scan computes codes from file names again. After `libs/jav`'s rules change, the files of existing versions find their item by path and its `CodeKey` is updated; an update colliding with another item's key is not merged automatically but recorded as a review candidate for an administrator.
- **Local metadata**: Kodi movie NFOs are read and written, compatible with MDCx's, Javinizer's and Peach's (`<num>`, `<studio>`, `<label>`, `<set>`, `<actor>`, `<premiered>`, `<genre>`); `poster.jpg` is the portrait poster, `fanart.jpg` the landscape cover, `extrafanart/` the sample images.

---

## 8. Metadata: `plugins/scraper-jav`

### 8.1 Why One Aggregating Plugin

Today's refresh asks providers one after another in order, later ones overwriting earlier ones. It has nothing JAV needs: routing by system, settling field by field, accepting a value only when two sources agree, stopping once the required fields are complete, cooldowns per source, remembering that a source already said it has nothing. In the server, the general refresh would carry JAV's own logic; split into a plugin per site, plugins would call one another, which is not allowed, and cooldowns and settlement would have no home.

So it is **one Go process plugin**, declaring for `MEDIA_KIND_JAV` the capabilities `METADATA_PROVIDER`, `IMAGE_PROVIDER`, `GENRE_PROVIDER` and `LIST_PROVIDER`, and the sites' IDs with `ExternalIdKind`. It is a process plugin because it needs persistent cooldown state, a snapshot cache, and the challenge solving of P31.

### 8.2 Inside

```text
plugins/scraper-jav/internal/
  source/    what a site is, and the session reaching it: the chosen proxy, the challenge solvers, the cookies of the settings
  site/      a parser per site: r18dev, dmm (GraphQL), avbase, javbus, javdb, onepondo (the 1pondo family), fc2, fc2cmadb,
             fc2ppvdb, javten, javarchive, seesaa (the amateur wiki 素人系総合 Wiki and av_neme), kmib, minnano
  routes/    system → site chain (Peach's metadata_routes.ROUTES)
  settle/    settling fields: site tiers, two sites agreeing, filling only empty fields, losing values returned as candidates
  access/    an interval between requests per site; on a 403 or a challenge page an exponential cooldown (15 minutes, doubling, at most 6 hours); 429's Retry-After;
             the sites' answers and "said it has nothing" remembered for 7 days (in the plugin's data directory)
  genres/    the genre vocabulary
  gfriends/  actresses' headshots (Gfriends' Filetree.json)
  replay/    tests replaying Peach's recordings of the sites
```

- **Site chains** (Peach's):
  - Censored: r18.dev → DMM → AVBase → JavBus → JavDB
  - Amateur: the amateur wiki (素人系総合 Wiki) → av_neme → AVBase → JavBus → JavDB → r18.dev
  - Uncensored: the 1pondo family → AVBase → JavBus → JavDB
  - FC2: JavDB → FC2 → fc2cmadb → fc2ppv-db → JAVten → the JAV archive
  - MIB: k-mib.com only
  - Unsure: AVBase → JavBus → JavDB, each once
- **When to stop**: official sites are asked one by one, stopping once the required fields (title, cast, maker, release date; FC2's works have no maker) are complete; the community indexes are asked together as one stage, so that two can agree; amateur works missing their cast go on to the wikis that identify performers, and FC2's to the archives with a cast.
- **Settlement**: source tiers NFO > official > JavDB > other community sites > JavBus; the cast trusts the identifying wikis and FC2's databases first; a value two sources agree on is accepted, on a conflict the tiers decide, and the losing values are returned as candidates.
- **Network**: every request goes through the proxies the server configures. Cloudflare challenges go to the challenge solvers. Sites needing cookies use credentials from the plugin's settings.

### 8.3 Contract Changes (`mavio.plugin.v1`, fields added only, numbers never reused)

- `MediaKind` gains `MEDIA_KIND_JAV`; `Manifest` gains `metadata_kinds`, the media kinds a plugin's metadata serves, without which it serves every kind but `MEDIA_KIND_JAV`.
- `Lookup` gains `code` and `jav_system`.
- `Metadata` gains `studio_credits` (name, original name, kind, external IDs, logo), `genre_keys` and `candidates` (values the sources disagree on and words that map to no genre); sample images are `images` of kind `screenshot`. Whether a person or studio's identity is unique is the server's to decide, when matching.
- `RemoteImage` gains `crop`: `IMAGE_CROP_SLEEVE_FRONT` asks the host to keep only a sleeve's front: for an image whose aspect ratio lies between 1.2 and 1.65, the right part as wide as 0.704 of its height; other images are kept whole.
- `PersonCredit` gains `gender` and `aliases`.
- A new service, `GenreProviderService` (capability `GENRE_PROVIDER`): `ListGenres` returns the plugin's genre vocabulary.
- A new service, `ListProviderService` (capability `LIST_PROVIDER`): `ListSources` returns the kinds of lists, what each is of (a person, a studio, a collection or nothing) and the settings of their parameters; `FetchList` returns a list's entries by page, each an identity with basic details.

### 8.4 Images

- **Covers**: DMM's `pl` image is the full landscape cover, kept as `backdrop`; the portrait `primary` poster is the same image with `crop` set to the sleeve's front, which the server cuts with `libs/imaging` when it downloads the image. When a site gives a portrait image itself (such as FC2), it is used.
- **Sample images** are kept as `screenshot`.
- **Images DMM no longer has**: DMM answers the address of an image it no longer has, such as an old work's samples, with a redirect to its "now printing" placeholder. Before settling, the plugin asks DMM's image hosts for each cover and each record's first sample without following redirects: covers answering so are left out, and so are a record's samples, for another record's to be taken.
- **Actresses' headshots**: read from Gfriends' `Filetree.json`, downloaded once a day into the plugin's data directory, by the actress's name, Chinese name or aliases, picked by the priority of their source directories (hand uploads, then studios' and agencies' pictures, then the large databases); without one, the site's picture.

### 8.5 Genres

- JAV's genres are the genres of §3.7 whose keys begin with `jav:`, named in ja, zh-Hans, zh-Hant and en. The data comes from Peach's `CONTENT_GENRES`, `CONTENT_ALIASES` and `NON_CONTENT_GENRES`, turned from Chinese words into canonical keys.
- Words that are not content (4K, 単体作品, セール) are dropped by the plugin.
- Unmapped words are returned as candidates and go to the review queue.

### 8.6 Languages and AI

- **Titles**: `ja` is the original title; `zh` prefers JavDB's Chinese title; `en` is r18.dev's English title; without one, the original title. `OriginalTitle` is always the Japanese title.
- **AI settings** gain one `AdultModel` (`ai/<provider>/<model>`), a cloud service allowing adult content or a local model, chosen beside who may keep conversations. The assistant's tools show adult content only while the assistant's model is this one; with any other, the model's calls run as a user without adult content. Subtitles of adult items are translated by it first when a translation names no translator ([Architecture §14.5](architecture.md#145-translation-and-transcription)).
- **When none is chosen**: adult content is sent to no model.

---

## 9. Acquisition (`libs/acquire`)

Beside movies and series, in the root package with movies' decisions (`DecideJAV`) and in `organize` (`JAVFolder`, `JAVFileName`), with quality definitions and profiles of their own kind, sharing custom formats, delay profiles, the queue, history, the blocklist and importing.

- **Wanted**: added by code by hand, from the discovery page, or by an import list, each a virtual `jav` item with `Wanted`. Searching follows movies' RSS matching and missing searches.
- **Search**: `t=search&q=<the code's forms>`, in Newznab's XXX tree. sukebei and JAV sites are reached through Cardigann definitions in `plugins/indexers`.
- **Parsing and matching**: `libs/jav.FromRelease` scans for the code token by token, else reads the title as a file name when the code stands apart from other letters and digits (`SSIS-338-4K-LTX`), and `libs/release` gives the quality as usual, except one only a file extension gives (`SSIS-338C.mp4` as SDTV), which is Unknown; only equal code keys match; trailers, samples and compilations of several codes are rejected.
- **Decisions**: all of Radarr's specifications, plus §3.5's `variant` custom formats, ranked by the JAV quality profile a work is wanted with and sized by JAV's quality definitions. JAV's default profiles are movies' that also allow Unknown, as JAV releases often name no quality; a server that ranked JAV works with movie profiles gets copies of its movie profiles and definitions, its JAV works and JAV import lists moving to the copies.
- **Downloads**: download clients gain a `jav` category; cloud offline downloads work as well.
- **Importing**: matched by code once more, placed by the naming template, then only the target folder scanned.
- **Naming tokens**: `{Code}`, `{Title}`, `{Original Title}`, `{Maker}`, `{Label}`, `{Series}`, `{Actresses}`, `{Release Date}`, `{Release Year}`, `{Variant}` (`-C` for Chinese subtitles, then `-leak` or `-U` for a crack, as `libs/jav` reads them back), `{Quality Title}`, `{Part}` (`-cd2`). The folder is `{Maker}/{Code}`, the file name `{Code}{Variant}{Part}`.
- **Requests**: not offered.

### 9.1 Subtitles

Subtitle acquisition ([Architecture §14](architecture.md#14-subtitle-acquisition-libsacquiresubtitles)) treats a JAV work as a movie titled by its code: its subtitle profile, its library's or its own, wants languages; it is listed, searched and translated with the movies; and its details show administrators its subtitles as a movie's (Clients §6.3.21).

- **Query**: the title is the code, the work's names follow as alternative titles, and `SubtitleVideo.jav_code` tells the provider plugin it is a JAV work. Subtitle Cat searches the code alone, without the year, and takes only the releases naming it, never another code's in their place.
- **Matching**: a release name naming the code (`libs/jav.MatchesRelease`, so `[Thz.la]ure-088` and `URE-088-C` name URE-088) matches the title and year, as a movie's title and year identify it, and a name without the code matches neither; a subtitle for the code is thus taken at the default minimum score.

---

## 10. Isolating Adult Content

An item is adult when its library's `LibraryKind.Adult()` is true, or it is an adult collection (§3.6).

### 10.1 Who Sees It, and Where

Four layers decide, each only narrowing the one before:

| Layer | Decided by | Rule |
| :--- | :--- | :--- |
| Availability | The server | Without the JAV capability, nothing appears (§5) |
| Permission | The administrator | `LibraryAccess.AllowAdult`, off by default. Off, adult libraries are invisible whether or not `Libraries` is "all"; on, `Libraries`' usual rules apply. Administrators are always allowed. Users with restricted profiles never are, and cannot be given it |
| Placement | The user | `User.AdultPlacement`, the user's own choice where adult content they may see appears: `hidden`, nowhere, as without permission; `separate`, the default, only where the user goes to it — its libraries, the hubs of an adult library pinned to Home, people's and Studio pages, and a global search for a code; `mixed`, also everywhere across libraries, as any other content |
| Device | Anyone using the device | `AuthSession.HideAdult`: the device hides adult content from whoever uses it, such as a television in a living room. Any user signed in on it turns it on; only an administrator turns it off, on the device or from the server's devices. It stays when the device signs in again or switches users |

**Filtering is implemented once**: the layers give the user's effective access record two derived values. `ContentLimits.HideAdult` hides adult items entirely; like `MaxParentalRating` it goes down to the store in `ItemQuery.Limits`, which the store applies to every item query, so a new API or hub that passes `Limits` as usual obeys it by itself. `LibraryAccess.MixAdult` lets adult items into the places across libraries. A request that names no library hides adult items unless `MixAdult` is set or it is a search for a code. A test goes through every RPC returning items as a user without access and checks that none is adult.

### 10.2 The Areas

| Area | Rule |
| :--- | :--- |
| Rating | Always rated adult (§4.3) |
| Home and hubs | `separate`: hubs across libraries (continue watching, latest, popular) leave adult libraries out, and an adult library's hubs appear only if the user pins it to Home. `mixed`: hubs across libraries include adult items |
| Search | A search whose text is a code (`jav.Parse`) also finds the works with that code, in any library or across them. Across libraries, `separate` includes adult works only in a search for a code, and `mixed` in every search. Within a JAV library, every search includes them. A search for a code also finds the work through the plugin giving JAV's metadata when no library has it (`DiscoverService.FindJAV`), for a user who sees adult content: a card of the work, marked as discovery's are, with Add and Not This One for administrators |
| People's and Studio pages | List adult works to users who see adult content, since these pages are reached from the works |
| Assistant and AI | The assistant's tools see what the user sees, placement included, and only with `AdultModel` (§8.6) |
| DLNA, Watch Together | DLNA exposes no adult library; Watch Together shows no title or cover to participants without access |
| mavio.dev and sharing with friends | Adult libraries are not listed when sharing by default and must be ticked separately; data pushed to mavio.dev contains no adult item's title or image |
| Notifications | Outgoing notifications read "1 JAV work is ready", with no title or cover |
| Clients | Entry points appear only while the server says the current user sees adult content on this device; the user's placement and the device's switch are in the settings ([Clients §6.3.35](clients.md#6335-adult-content)); previews in recent apps are blurred |

DLNA, sharing, mavio.dev and notifications reach beyond the user's own view, so the placement does not change them.

### 10.3 The API

`JAVService.GetState` tells the client whether JAV is available, whether the caller is allowed adult content, its placement, whether its device hides adult content, and whether, all layers taken, the caller sees it here. `SetAdultPlacement` sets the caller's placement; `SetDeviceHidden` hides or shows adult content on a device — the caller's own when none is named — turning it on for the device's own user or an administrator, off for an administrator alone. The sessions the devices settings list carry their `hide_adult`. Changing either sends `LibraryChanged` for the adult libraries to the affected devices, which fetch what they show again.

**App stores**: the clients carry no adult content; all of it comes from the user's own server, as for Plex and Infuse. Demo servers for app review have no JAV plugin. The policy risk is confirmed separately before release.

---

## 11. Storage (`libs/store`)

Changes to the ent schema, with a migration for each of SQLite and PostgreSQL:

- **`studios`**: aliases and external IDs as JSON, with `studio_names` (names and aliases in clean form, for matching); `images` gains `studio_id` for logos. An item's studios are `item_values` of kind `studio_id` (ordered), beside the names in `Item.Studios`, which stay for display and filtering. Nothing is migrated: refreshes match the names to entities, creating them, and add external IDs and logos.
- **Genres**: `genres` (keys and names in each language) and `genre_aliases` (aliases and names in clean form); an item's genres are `item_values` of kind `genre_key`, beside the names in `Item.Genres`, filled by refreshes the same way.
- **Review**: `metadata_candidates`, deleted with their item.
- **`items`**: gains `code`, `code_key` and `jav_system`, with a partial unique index `(library_id, code_key) WHERE code_key <> ''`.
- **`media_sources`**: gains `edition`, `hard_sub_language` and `uncensored`.
- **People**: `people` gains `gender`; a new `person_aliases`.
- **Import lists**: `import_lists`, deleted with their library; `wanted` gains `added_by`.
- **The blocklist**: `blocked_titles` keyed by `(kind, provider, external_id)`.
- **Collections**: gain `adult`.
- **Access**: library access records gain `allow_adult`.

---

## 12. API

- **General**:
  - The `Item` message gains the JAV field group, `studio_ids` and `genre_keys`; `ItemQuery` gains `studio_ids` and `code`.
  - `StudioService`: listing, details, editing, merging.
  - `PersonService`: gains merging and editing aliases.
  - `GenreService`: listing, editing names and aliases.
  - `ImportListService`: adding, editing, deleting, syncing now, listing the kinds of sources, fetching a page of a list live.
  - `MetadataReviewService`: listing candidates, accepting or rejecting field by field.
  - The blocklist: `RequestService`'s `BlockTitle` and `UnblockTitle` take a JAV work's code, keying it by code; `ImportListService` takes lists of kind `jav`.
- **JAV** (`mavio.jav.v1`): `JAVService`, giving the capability's state.
- `WantedService` gains `AddJAV`, adding a wanted work to a JAV library by code with a JAV quality profile; its wanted lists and searches take JAV works as movies.
- `DiscoverService` gains `FindJAV`, finding the work a search's code names through the plugin giving JAV's metadata, marked as a list's entries are.
- Read-only RPCs are annotated `NO_SIDE_EFFECTS`; requests are validated with protovalidate.

---

## 13. Clients

- **The web first**:
  - Library page: a poster wall, filtered by actress, maker, label, series, genre, variant and release year.
  - Work details: code, original title, the cast with headshots, studio links, genres, a gallery of sample images, trailers, versions and parts.
  - Actress and Studio pages: details, works, a Follow button.
  - Other pages: new from follows, discovery, import lists, the review queue, the wanted list.
- **The Apple, Android and TV apps** follow in the order of [Clients](clients.md). The TV apps only browse and play. A work's card is subtitled with its code, its details show the code among the facts and its sample images as a shelf opening them full screen, and while a server shows the user a JAV library the preview in recent apps is blurred (iPhone, iPad and Apple TV) or left out (Android, from Android 13; before it the window is secure).
- **The design system**: codes as monospaced tags; variants as small badges (Chinese subtitles, uncensored, leak).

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
| **P33 General foundation** | The Studio entity (`scraper-tmdb` giving companies' and networks' IDs and logos); the genre entity (TMDB genres' keys and names in each language); people's aliases, gender and merging; variants and `variant` custom formats; import lists and follows (first `scraper-tmdb`'s people, company and collection lists); the generalized blocklist; review's domain model and API | After following a director, their new film appears as a wanted item; Studio pages can be browsed; movies' custom formats score by variant; a Chinese client sees genres' Chinese names |
| **P34 JAV library and metadata** | `libs/jav` (every Peach case passing); JAV's enumerations and field group; the plugin switch; forced rating and `AllowAdult`; scanning and grouping; NFOs; `scraper-jav`'s source chains, settlement, cooldowns, caches and headshots; poster cropping; the review screen; the web's library page, details, actress pages and Studio pages | Accepted against Peach's replay snapshots and a list of real file names; on a sample of 500 codes, each system's hit rate and accuracy at least Peach's; users without access see JAV in none of §10's areas |
| **P35 JAV acquisition and follows** | JAV in `libs/acquire`; JAV's indexer definitions; the download category; naming; `scraper-jav`'s list providers and discovery page | Following an actress → a new work appears → searched automatically → downloaded → imported → grouped into an existing work, end to end |
| **P36 JAV clients** | Browsing and playback on Apple, Android and TV, with privacy blurring | Each platform passes [Clients](clients.md)' acceptance |

P33 is worth having for movies and series on its own, and may ship before JAV. The phases' progress is in the [Roadmap](roadmap.md).

---

## 16. Upstreams and Ported Tests

### 16.1 Recording Upstream Commits

The upstream commits are written in `tools/testport/upstreams.toml`: the export scripts read it, the documents cite it.

| Upstream | Repository | Commit ported from | Used for |
| :--- | :--- | :--- | :--- |
| Peach | `github.com/peach-mitao/peach` | `9ecef3d4ec4694218efabf03551eb40a48d559a4` (2026-11-17) | Rules of codes, sources and parsers, settlement, genres, feeds, cooldowns; tests and replay snapshots |
| Whisparr-Eros | `github.com/Whisparr/Whisparr-Eros` | `3881db749d6edbd14599eabab34c4dd2c594df77` | Positive and negative release titles with codes, XXX categories |
| stash | `github.com/stashapp/stash` | `4de2351e7cc990d7ccd7cb6c84c275cd53bf6e55` | The interactions of review and merging |

- Every ported file names its origin at the top by a GitHub permalink with the commit, never a local path: `// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py (normalise_code_key, …)`.
- **Following upstream changes**: change the commit in `upstreams.toml` → export the goldens again → read the goldens' diff and upstream's `git log <old>..<new>` on the files concerned → port the code, updating the commit and the goldens in the same commit.

### 16.2 Ported Tests: Goldens Run at the Upstream Commit

Peach's tests are Python unittest with their cases in code, which cannot be copied. Instead, **Peach is the oracle**:

1. `tools/testport` gains a Peach source whose exporter is a Python script, run with `uv run` on a checkout of Peach at that commit.
2. The inputs: the string arguments of the functions under test, collected from Peach's test files by AST, and the real file names in Peach's tests.
3. Peach's own functions compute the outputs, written as JSONL `{id, fn, input, output, origin}`, where `origin` is a GitHub permalink to the line of the upstream test. They go by purpose into `libs/jav/testdata/code/`, `testdata/variant/`, `testdata/part/` and `testdata/system/`. No directory is named after an upstream, and goldens are never edited by hand.
4. Go tests read the goldens table-driven. Cases not to be matched are skipped by ID with a reason; silently dropping cases is not allowed.

| Peach test or data | Ported to | How |
| :--- | :--- | :--- |
| `test_jav_code_domain.py`, `test_clear_camera_filename_codes.py`, `test_code_creators.py` | `libs/jav` | Goldens |
| `test_metadata_routes.py` (deciding systems) | `libs/jav` (Classify) | Goldens |
| The tests of `catalog_versions` and parts | `libs/jav` (Hints) | Goldens |
| `test_metadata_routes.py` (source chains and stopping rules), `test_metadata_policy.py` | `scraper-jav/routes`, `settle` | Rewritten case by case as table-driven Go tests, keeping the case IDs |
| `test_scraping_access.py` | `scraper-jav/access` | Rewritten with `testing/synctest` |
| The source parsers' tests (`test_metadata_dmm.py`, `test_metadata_r18dev.py`, `test_metadata_fc2.py`, `test_metadata_kmib.py`, `test_javdb_public.py` and others) | `scraper-jav/sources` | Input pages with expected outputs, as goldens |
| `tests/fixtures/source-replay/{avbase,dmm,javbus,r18dev}` | `plugins/scraper-jav/testdata/replay/` | Copied as is, their origin recorded |
| The code matching parts of `test_magnet_chain.py` and `test_downloads_resource_search.py` | `libs/jav.FromRelease` | Goldens |
| Whisparr's `ParseMovieTitleFixture.cs` L164–196 (JAV's positive and negative cases) | `libs/jav.FromRelease` | The existing testport flow |

Peach's tests of its web pages, review and merging are bound too closely to its database to port; they serve only as references for behavior.

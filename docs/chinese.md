# Chinese Releases and Metadata in Mavio

> English | [简体中文](chinese.zh-CN.md)

> How Mavio recognizes, acquires and describes movies and series released in Chinese: release names written in Chinese, the descriptions of Chinese sites, their release groups, the title rules users write to correct recognition, Douban and Bangumi as metadata sources, and the general capabilities they bring, selecting the files of a pack and choosing a library by metadata. Much of it is ported from MoviePilot, followed as an upstream (§9). The work is phase P37 of the [Roadmap](roadmap.md). Related: [Architecture](architecture.md) · [Domain](domain.md) · [Plugins](plugins.md) · [JAV](jav.md)

---

## 0. Summary

1. **Release names written in Chinese are parsed** by `libs/release`: seasons and episodes written `第二季`, `第05集`, `第05-08集`, `全36集`, `EP128` and in Chinese numerals, titles in brackets, and a release's Chinese and English titles kept apart as alternatives (§3).
2. **The descriptions of Chinese sites are read**: the subtitle a site gives a torrent (`时光代理人 / Link Click III 第三季 | 第06集`) supplies the Chinese title, season and episodes its name lacks (§3.3).
3. **Release groups of Chinese sites** are recognized from a table ported from MoviePilot, and a group at the end of a name wins over a title in brackets at its start (§3.4).
4. **Title rules** (识别词) correct what parsing gets wrong: words blocked, text replaced, episode numbers offset, globally or for one movie or series, before every parse of a release name or a file name (§4). Explicit IDs in folder and file names settle a title without parsing (§4.5).
5. **The files of a pack are selected**: a season pack holding some of the episodes wanted is grabbed with only their files downloaded (§5).
6. **Library rules** choose the library a wanted movie or series goes to by its language, countries, genres and year (§6).
7. **Douban** gives Chinese titles, aliases, overviews, ratings, discovery lists and import lists through `plugins/scraper-douban`, over the API Douban's Android app uses, as MoviePilot reaches it (§7). **Bangumi** gives anime's Chinese titles season by season through `plugins/scraper-bangumi`, over its public API (§8).
8. **Mavio's own model stays**: series numbered as TVDB numbers them, with scene mappings and XEM (Architecture §13.2); wanted items, decisions, profiles and imports as Radarr and Sonarr have them. What is ported from MoviePilot feeds that model; MoviePilot's subscriptions, rule groups and transfer chain are not adopted.

---

## 1. Scope and Terms

| Term | Meaning |
| :--- | :--- |
| Release name | The title an indexer gives a release, parsed by `libs/release` |
| Description | The second line a Chinese site gives a torrent (副标题), usually its Chinese title, season and episodes; the `description` of an indexer's `Release` |
| Title rule | A rule rewriting a release name or a file name before it is parsed (识别词) |
| Episode offset | A title rule's change of the episode numbers between two anchors (集数偏移) |
| Explicit ID | A provider's ID written in a folder or file name, settling its title |
| Pack | A release holding several episodes: a season, a range, several seasons |
| Library rule | A rule choosing the library a wanted title is added to |
| Subject | A title on Douban or Bangumi (条目); a series' seasons are separate subjects on both |

**In scope**: movies and series whose releases or files are named in Chinese, from Chinese private trackers, public sites and fansub groups; the Chinese titles and metadata of any movie or series. **Out of scope**: music and books on Douban; JAV ([JAV](jav.md)).

---

## 2. What It Draws On

MoviePilot (`github.com/jxxghp/MoviePilot`, GPL-3.0) automates the acquisition of movies and series around an external media server, and is built for Chinese sites. Mavio ports from it (the commit and the files followed are in §9):

| From MoviePilot | Into Mavio |
| :--- | :--- |
| `MetaVideo` and `MetaAnime`'s parsing of Chinese names, `MetaBase.init_subtitle`'s parsing of descriptions | `libs/release` (§3) |
| `ReleaseGroupsMatcher`'s table of sites' groups | `libs/release` (§3.4) |
| `WordsMatcher`'s custom words, `calculate_episode_offset` | Title rules (§4) |
| `find_metainfo`'s explicit IDs | Imports and scans (§4.5) |
| `batch_download`'s selection of files in packs, its qBittorrent and Transmission file priorities | `libs/acquire`, `plugins/download-clients` (§5) |
| `category.yaml`'s classification | Library rules (§6) |
| `DoubanApi`'s Frodo client, its signing and its matching rules | `plugins/scraper-douban` (§7) |
| `BangumiApi`, `projection/bangumi.py` | `plugins/scraper-bangumi` (§8) |
| `tests/fixtures/recognition`, `tests/domain/recognition` | Goldens (§9.3) |

---

## 3. Chinese Release Names (`libs/release`)

### 3.1 Seasons and Episodes Written in Chinese

Before Sonarr's and Radarr's expressions run, pre-substitutions (`seriesregex.go`'s `rr`, as Sonarr's `PreSubstitutionRegex`) rewrite Chinese numbering into the forms they read:

| Written | Read as |
| :--- | :--- |
| `第二季`, `第2季`, `S2` beside a Chinese title | season 2 |
| `第05集`, `第5话`, `第05話`, `EP05`, `E05` | episode 5 |
| `第05-08集`, `第5至8集`, `EP05-EP08` | episodes 5 to 8 |
| `全36集`, `全集`, `36集全`, `完结`, `完結` with no episode | the whole season |
| `第一季至第三季`, `S01-S03` | seasons 1 to 3 |
| Chinese numerals (`十二`, `二十三`) in seasons and episodes | Arabic numbers |
| `[片名][2023][4K]`, `【片名】` | the title and year in brackets |
| `[第05集]`, `[05][1080p]` after a fansub group | an episode |

### 3.2 Titles in Two Languages

A name carrying a Chinese and a Latin title (`流浪地球2.The.Wandering.Earth.II.2023`, `庆余年 第二季 / Joy of Life S02`) gives both as alternatives, not one joined string: `ParsedMovieInfo.MovieTitles` lists the Chinese title and the Latin one, and `ParsedEpisodeInfo.SeriesTitleInfo.AllTitles` the same for series, which `series.Parsing` already tries one by one. A Chinese title is a run of names holding CJK characters, split from the Latin title where the script changes or at `/`, `|`, `·` and `_`; pinyin titles stay Latin titles.

Matching needs the titles' Chinese names on Mavio's side too: a movie's `TranslatedTitles` and a series' titles include its `zh-CN`, `zh-TW` and `zh-HK` names from TMDB and its Douban aliases (§7.3), cleaned as Radarr and Sonarr clean titles, with Traditional characters folded to Simplified.

### 3.3 Descriptions

Chinese sites put the Chinese title and the numbering in a torrent's description: `时光代理人 / Link Click III 第三季 | 第06集`. `libs/release` parses the description as MoviePilot's `init_subtitle` does: seasons, episodes and the whole season in the forms of §3.1, and the Chinese title before the first `/`, `|` or numbering. They fill only what the release name lacks: a name with `S03E06` keeps its numbers, and a description's title is one more alternative. Indexers already give the description (`Release.description` of `plugins/indexers`); the parse takes it with the name.

### 3.4 Release Groups

The groups of Chinese private trackers and fansub groups are ported from MoviePilot's table (`releasegroup.py`), each site's patterns (`CHD(?:Bits|PAD|(?:|HK)TV|WEB|)`, `HDS(?:ky|TV|Pad|WEB|)`, `MTeam(?:TV|)`, `HHWEB`, …), and administrators may add patterns in the acquisition settings. A group at the end of a name (`-HHWEB`) or matching the table wins over the first bracket, which on Chinese sites is often the title (`[庆余年 第二季]`); a fansub group in the first bracket (`[喵萌奶茶屋&LoliHouse]`) stays the group.

### 3.5 File Names in Libraries

Scans of `shows` libraries read the numbering of §3.1 in file and folder names (`庆余年 第二季 第05集.mkv`, `Season 2` folders named `第二季`), through `libs/naming`'s episode expressions, so files named in Chinese are found without renaming.

---

## 4. Title Rules (识别词)

### 4.1 Kinds

A title rule is a line in MoviePilot's syntax, which Chinese users already write:

| Kind | Syntax | Example |
| :--- | :--- | :--- |
| Block | `<pattern>` | `国语中字` |
| Replace | `<pattern> => <replacement>` | `凡人修仙传 => A Mortal's Journey` |
| Offset | `<before> <> <after> >> <expression>` | `第 <> 集 >> EP-46` |
| Replace and offset | `<pattern> => <replacement> && <before> <> <after> >> <expression>` | `庆余年 第二季 => Joy of Life S02 && E <> \s >> EP-46` |

Patterns are regular expressions run by `dlclark/regexp2` with a match timeout of 100 ms; replacements take its group references. An offset rewrites the numbers (Arabic or Chinese) between `before` and `after`; its expression uses `EP` for the episode number and `+`, `-`, `*`, `/` with integers (`EP-46`, `EP+12`, `2*EP-1`), evaluated by a parser of that grammar only. A replace-and-offset rule offsets only when its replacement matched. Lines starting with `#` are comments.

### 4.2 Scope and Order

Rules are global, in the order administrators give them, or belong to one wanted movie or series, after the global rules. A rule of a title applies when the release or file is already known to concern that title (a search for it, an import of its download, a manual import choosing it); during an RSS sync it is tried on every release, and its rewrite is kept only when the rewritten release matches its title. Each parse records the rules it applied, shown with decisions and in history.

### 4.3 Where They Apply

Every parse of a release name or a downloaded file's name: decisions (`libs/acquire/moviedecide.go`, `libs/acquire/series/decide.go`), finding series (`series.Parsing`), imports (`import.go`, `episodeimport.go`, `manualimport.go` in `apps/server/internal/acquisition`) and the release parse of `ReleaseService`. Library scans read file names through `libs/naming` and do not apply them.

### 4.4 Domain and API

A `TitleRule` has an `ID`, the `Line`, its `Kind` as parsed, `Enabled`, `Position`, an optional `ItemID` (the movie or series it belongs to) and a `Comment`; a line that does not parse is `ErrInvalid`. `TitleRuleService` lists, creates, updates, reorders and deletes rules, and `TestTitleRules` takes a release name, an optional description and item, and returns the rewritten name, the rules applied and the parse of `libs/release`, as `ReleaseService`'s parse returns it. The web UI has a page of global rules with that test, and a section of rules in a wanted movie's or series' settings.

### 4.5 Explicit IDs

A folder or file name carrying a provider's ID is the title it names, without parsing its title: `{tmdb-123}`, `[tmdbid-123]`, `[tmdbid=123]`, `(tmdbid=123)`, `{tvdb-123}`, `[tvdbid=123]`, `{imdb-tt123}`, `[doubanid=123]`, `[bangumiid=123]`, and MoviePilot's form `{[tmdbid=123;type=tv;s=2;e=1-10]}`, whose `s` and `e` give the season and episodes of the files below. A manual import of a movie takes the wanted movie whose TMDB, IMDb or Douban ID a file's, its folder's or the download's name carries, whatever the name's year, before matching titles; IDs of `type=tv` settle no movie. The files of a series' download are numbered by the `s` and `e` of their own names, else of their folder's: a season sets the season of the episodes a file's name gives, and a season with episodes numbers a file whose name gives none; a range of seasons numbers nothing. Explicit IDs are taken out of names before they are parsed. Library scans read the Jellyfin forms in folder names as before, and `doubanid` and `bangumiid` too.

---

## 5. Selecting the Files of Packs

A pack holding some of the episodes a series wants is grabbed with only their files downloaded, instead of being refused or downloaded whole:

1. **Files**: a torrent's file list is read from its torrent file, which grabs already fetch from the indexer (`releaseFile` in `apps/server/internal/acquisition/grab.go`), by a bencode reader in `libs/acquire`; each video file is parsed (§3, with title rules) and mapped to episodes. A magnet link without a torrent file is not selected from.
2. **Decision**: with the acquisition setting `SelectPackFiles` on and a download client able to select files, a pack covering at least one wanted episode passes the specifications that refuse packs for episodes not wanted; it is ranked among the other releases as the release of the episodes it covers, a release covering more of them first. For upgrades only the episodes the pack improves are selected.
3. **Download**: `AddDownloadRequest` lists the files to download (`selected_files`, by index in the torrent); clients declare `supports_file_selection`. qBittorrent adds the torrent stopped, sets the other files' priority to 0 and starts it; Transmission adds it with `files-unwanted`; Deluge with `file_priorities`.
4. **Import**: the download's episodes are those selected; files not selected are not imported and do not block the import.

---

## 6. Library Rules

A `LibraryRule` chooses the library a movie or series goes to when an approved request or an administrator adds it: for movies or for series, conditions on the original language, the production countries (ISO 3166-1 alpha-2), the genres (genre keys of TMDB's genres, such as `tmdb:16`) and a range of years, each a list of values that may be negated with `!`, all of which must hold; and the `LibraryID` and optionally the quality profile it gives. Rules are tried in order and the first that holds wins; with none holding, the request settings' library and profile apply, those of anime for anime series. A rule whose profile is gone takes the request settings' profile. `LibraryRuleService` keeps the rules, and its `MatchLibraryRule` looks a title up and returns where it would go, which the web UI offers as the default library when adding a title by hand. Import lists keep the library each names. Library rules choose where titles go when added; they do not move titles already in a library.

`ListLibraryRules` gives MoviePilot's default categories of `category.yaml` as presets to create rules from, each given a library by the administrator: animated movies, Chinese-language movies and the other movies; Chinese animation (China, Taiwan, Hong Kong), Japanese animation, documentaries, children's, variety shows, Chinese series, Western series, Japanese and Korean series and the other series.

---

## 7. Douban (`plugins/scraper-douban`)

### 7.1 Access

Douban has no public API. The plugin calls the API of Douban's Android app (Frodo), as MoviePilot's `DoubanApi` does (`app/modules/douban/apiv2.py`):

- **Requests** go to `https://frodo.douban.com/api/v2` with the query parameters `apiKey`, `os_rom=android`, `_ts` (the date as `yyyyMMdd`) and `_sig`, the Base64 HMAC-SHA1, keyed by the app's secret, of `<METHOD>&<URL-encoded path>&<_ts>`; with the User-Agent of a version of the Android app, chosen per request among those MoviePilot lists.
- **IMDb lookups** post `apikey` to `https://api.douban.com/v2/movie/imdb/<IMDb ID>`, with a desktop browser's User-Agent.
- **The app's key and secret** are constants of the plugin, ported with their origin; when Douban changes them, the plugin is upgraded from the catalog without a server release.
- **Limits**: Douban answers `subject_ip_rate_limit` or `search_access_rate_limit` when asked too often; the plugin then cools down with exponential backoff, and keeps subjects for a day and searches for an hour. Each request may go through one of the server's proxies (Architecture §17).
- **Permissions**: the plugin's HTTP hosts are `frodo.douban.com` and `api.douban.com`, and Douban's image hosts (`*.doubanio.com`).
- **Images**: Douban's image hosts refuse requests without Douban's referrer; the server's image fetcher sends `Referer: https://movie.douban.com/` to `doubanio.com` and its subdomains.

### 7.2 Capabilities

| Capability | What it gives |
| :--- | :--- |
| `METADATA_PROVIDER` | Movies, series and seasons: the Chinese title, original title, aliases, overview, genres, countries, year, cast and crew, posters; external IDs `douban` and `imdb` |
| `RATINGS_PROVIDER` | Douban's rating and the number of votes, as the rating source `RATING_SOURCE_DOUBAN` (0–10), looked up by IMDb ID, else by title and year |
| `DISCOVERY_PROVIDER` | Douban's collections as catalogs: in cinemas, coming soon, hot movies, Top 250, hot series, Chinese, American, Japanese, Korean and animated series, variety shows, weekly charts |
| `LIST_PROVIDER` | The same collections as import lists |

A series' seasons are separate subjects on Douban: the series item carries the subject of its first season, and each season item its own (`douban` on the season, a virtual season's too, refreshed when it is made), found by the series' title, which the host gives a season's lookup as `Lookup.series_name`, with `第N季` and the season's year.

Douban's collections and lists give no TMDB IDs. An entry of an import list or a discovery catalog without one is found on TMDB through the server's other metadata providers' Search, by its name, its year (within one year) and its IMDb ID when Douban gives one; an entry found nowhere is left out. Douban seldom gives IMDb IDs, so matching by name and year is the rule.

### 7.3 Matching

A title is found on Douban by its IMDb ID first, then by searching its Chinese title, its original title and its English title with its year, as MoviePilot's `match_doubaninfo`; Douban's search results carry no English names, so for the English title the details of the first three candidates are read: a subject is accepted only when its type (movie or series) is the title's, its name, parsed as a release name is, equals the name searched, its season is the season sought (1 for a series as a whole), and its year is the title's or the season's. The aliases of the accepted subject are added to the title's alternative titles for matching releases (§3.2).

### 7.4 Douban IDs of Releases

Chinese private trackers give releases' Douban IDs, which `plugins/indexers` already reads (`doubanid`). A release whose Douban ID is the `douban` ID of a wanted movie, series or season matches it by that ID, as releases match by IMDb or TVDB ID, before its name is parsed; a series is found by the Douban IDs of the series and of its seasons. When a grabbed release matched by its name carries a Douban ID the title lacks, the ID is kept: on the movie, or on the season when every episode grabbed is of one season.

---

## 8. Bangumi (`plugins/scraper-bangumi`)

Bangumi (`bgm.tv`) has a public API (`https://api.bgm.tv/v0`), asked with Mavio's User-Agent and, when an administrator sets one, their access token (the plugin's `access_token` setting). As on AniDB and AniList, each season of an anime is a subject. The plugin is a `METADATA_PROVIDER` of anime series and their seasons: the Chinese title (`name_cn`), the original title, aliases from its infobox, the overview, the air date and the poster, under the external ID `bangumi` on the season only; matched by the season's Japanese or Chinese title and year, as MoviePilot's `_match_by_meta`. A season named only by its number (`Season 2`) is searched for by its series' name, `Lookup.series_name`, and the subject of that season chosen by its number and year. Its episode count is not taken: a season's episodes are those its episode listers give (Domain Model §4.8), numbered as TVDB or TMDB number them, which Bangumi's cours may not match. The aliases become alternative titles for matching releases, which fansub groups name by Bangumi's Chinese titles.

---

## 9. Upstream: MoviePilot

### 9.1 The Recorded Commit

MoviePilot is recorded in `tools/testport/upstreams.toml` with the branch followed, the commit ported from and the paths ported from:

| Upstream | Repository | Branch | Commit ported from | Used for |
| :--- | :--- | :--- | :--- | :--- |
| MoviePilot | `github.com/jxxghp/MoviePilot` | `v3` | `39e6617a975078f17c1ab649cc6afdd6235f9e72` (v3.3.0, 2026-12-03) | Chinese release names, release groups, title rules, explicit IDs, selecting files of packs, library rules, Douban's Frodo API, Bangumi; tests as goldens |

Every ported file names its origin at the top by a GitHub permalink with the commit: `// Ported from https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/domain/meta/words.py (WordsMatcher, calculate_episode_offset)`.

### 9.2 What Is Followed

| MoviePilot | Mavio |
| :--- | :--- |
| `app/domain/meta/metavideo.py`, `metaanime.py`, `metabase.py` | `libs/release` (§3.1–§3.3) |
| `app/domain/meta/releasegroup.py`, `customization.py`, `streamingplatform.py` | `libs/release` (§3.4) |
| `app/domain/meta/words.py`, `app/domain/metainfo.py` | Title rules and explicit IDs (§4) |
| `app/application/torrent/download.py`, `app/chain/download/batch.py`, `selection.py` | `libs/acquire` (§5) |
| `app/modules/qbittorrent/__init__.py`, `app/modules/transmission/__init__.py` | `plugins/download-clients` (§5) |
| `config/category.yaml`, `app/domain/classification/` | Library rules (§6) |
| `app/modules/douban/`, `app/domain/projection/douban.py` | `plugins/scraper-douban` (§7) |
| `app/modules/bangumi/`, `app/domain/projection/bangumi.py` | `plugins/scraper-bangumi` (§8) |
| `tests/fixtures/recognition/`, `tests/domain/recognition/` | Goldens (§9.3) |

### 9.3 Goldens

MoviePilot keeps its cases in Python fixtures and tests (`tests/fixtures/recognition/titles.py`, `releasegroups.py`, `bluray.py`; `test_metainfo.py`, `test_metainfo_custom_words.py`, `test_release_group.py`), so MoviePilot is the oracle, as Peach is for JAV ([JAV §16.2](jav.md#162-ported-tests-goldens-run-at-the-upstream-commit)):

1. `tools/testport/moviepilot/export.py` runs with MoviePilot's environment on its checkout at the recorded commit, and refuses another.
2. It collects the titles, descriptions, paths and custom words of those fixtures and tests, runs MoviePilot's `MetaInfo`, `MetaInfoPath`, `WordsMatcher` and `ReleaseGroupsMatcher` on them with its Rust accelerator off, and writes JSONL lines `{id, fn, input, output, origin}`, `origin` a GitHub permalink to the case.
3. They go by purpose into `libs/release/testdata/chinese/{names,descriptions,groups,rules,ids}/`; goldens are never edited by hand.
4. Go tests read them table-driven and compare what both models have: the type, the Chinese and Latin titles, the year, seasons, episodes, the release group, the IDs and the rewritten name. Cases Mavio does not match are skipped by ID with a reason.

Douban's and Bangumi's parsers are tested on responses the plugins record (`plugins/scraper-douban/testdata/replay/`, `plugins/scraper-bangumi/testdata/replay/`), each with the request it answered. With `MAVIO_DOUBAN_LIVE` set, scraper-douban's live tests ask Douban for every recorded request, check that its answers still carry the fields the recorded responses give, and match titles on Douban as the plugin does; `MAVIO_DOUBAN_LIVE_DIR` names a folder for its answers. They call Douban and are not part of CI.

### 9.4 Following Changes

```bash
# in the repository root; $MAVIO_MOVIEPILOT may name the checkout instead
mise exec -- python tools/testport/upstreams.py changes moviepilot --checkout ~/src/MoviePilot --fetch --stat
```

lists the commits of `v3` since the recorded commit that touch the paths of §9.2. At each MoviePilot release, and before work on any part of §9.2: read those commits; when one concerns Mavio, change the commit in `upstreams.toml`, export the goldens again, read their diff, and port the change, in one commit with the new commit and goldens. Changes to the paths followed are added to `upstreams.toml` and §9.2 together.

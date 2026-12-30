# Music in Mavio

> English | [简体中文](music.zh-CN.md)

> Related: [Architecture](architecture.md) · [Domain Model](domain.md) · [Plugins](plugins.md) · [Clients](clients.md) · [Television](tv.md) · [Assistant](assistant.md) · [mavio.dev](mavio-dev.md) · [Roadmap](roadmap.md)

> Music is a first-class media domain alongside movies, series and JAV: an **entity-first, source-agnostic** hybrid platform uniting local and cloud (`rclone`) lossless libraries with third-party streaming platforms (`music-qq`, `music-netease`, `music-youtube`, `music-discover`). Streaming powers discovery, long-tail playback and community comments while local and cloud storage hold permanent lossless assets — bridged by canonical track resolution, smart source routing with cross-platform rescue, unified listening history, multi-source acquisition with verification, in-core Rust WASM audio DSP and optional neural acoustic analysis, a dedicated cross-platform audio engine, and deep native integration across every existing Mavio app (including persistent Mini Player, full-screen Listening Mode, CarPlay, Android Auto and TV Listening Room). The design combines Roon's canonical entity model, Music Assistant's multi-source routing, Apple Music's unified library experience, Aurral's discovery polish and DroppedNeedle's rigorous library engineering, landing across phases P38 to P41 of the [Roadmap](roadmap.md).

---

## 1. Principles and Positioning

* **Entity-first, source-agnostic.** Users browse, search, favorite and queue *music* (tracks, albums, artists, playlists), never separate "local" vs. "online" silos. Canonical track identity is decoupled from playable sources: streaming platforms provide instant discovery, social comments and long-tail coverage, while local disks and `rclone` remotes provide permanent lossless ownership — with automatic source routing, cross-platform rescue for unavailable tracks and one-click archival from streaming into the permanent library.
* **One foundation, zero redundant modules.** Music extends Mavio's existing `Item` hierarchy, `core.Storage` (local disk and `rclone` remotes), `libs/naming`, `libs/release`, `libs/metadata`, `libs/media/dsp`, `libs/imaging/imgdsp`, `libs/acquire` engine, `ImportList` follows, `MetadataCandidate` review, `RequestService` approvals and quotas, `libs/plugin` dual runtimes, `mavio.dev` friends and relay, and `libs/client-rust` shared core — without spawning a parallel server stack or duplicate top-level libraries.
* **Lightweight, zero-CGO core with Rust WASM SIMD128 acceleration.** The server and all first-party plugins stay `CGO_ENABLED=0` Go binaries. Hot audio/image DSP and lossless multi-format tag parsing run inside `wazero` as Rust WASM modules (`libs/media/dsp`, `libs/imaging/imgdsp`, `libs/metadata/tagwasm`), while external sites, optional neural inference and ecosystem integrations (mirror metadata, open lyrics, ListenBrainz/Last.fm discovery & scrobbling, dedicated YouTube Music / NetEase Cloud Music / QQ Music platform plugins, slskd/deemix/Tidarr sources, `purego` ONNX MusiCNN analysis, OpenSubsonic gateway) live in cohesive Go plugins and optional container dependencies.
* **Read-only by default.** Music scanning reads embedded tags, folder structure, artwork, lyrics and `.cue` sheets without touching files. Picard-style tag and file management with dry-run previews and undo is off until an administrator enables it.
* **Streaming polish with rigorous verification.** Daily mixes, weekly picks, charts, rotating Flows and optional instant previews remove friction, while candidate scoring, review holds, quarantine blocklisting and AcoustID fingerprinting protect library integrity.
* **Deeply integrated in every existing app.** Music lives inside Mavio's existing multi-platform apps — no separate music app binaries or standalone web host to maintain — while offering a distraction-free Music space, a persistent Mini Player, full-screen Listening Mode, CarPlay / Android Auto / Live Activity / menu bar & tray controls, and a TV Listening Room.
* **Store compliance and privacy by default.** Following [Clients](clients.md) and [Architecture](architecture.md): no telemetry, friend listening presence is opt-in, and store-distributed apps omit downloaders, indexers and proxy management.

---

## 2. Architecture and Module Boundaries

Music extends Mavio's existing layers directly and respects the depguard dependency rules in `.golangci.yml`:

```mermaid
flowchart TB
    subgraph Clients["Integrated Multi-Platform Clients (Shared Core)"]
        MainApps["Web · iOS (CarPlay/Live Activity) · tvOS · macOS · Android (Android Auto) · Android TV · Desktop"]
        SharedCore["libs/design (music tokens) · libs/client-rust (Queue / Offline / Pre-cache / Lyrics / Jam) · libs/client-ts"]
        MainApps --> SharedCore
    end

    subgraph Server["Mavio Server (apps/server, CGO_ENABLED=0)"]
        RPC["Connect API: playback/v1 (Queue, Jam) · library/v1 (Smart Playlists) · music/v1 (Flows, Stats, Taste) · hub/v1 · acquisition/v1"]
        HTTP["HTTP Media: Range Direct Play · Live Audio Transcode · Artwork · Plugin Routes"]
        Core["libs/core · libs/store(SQLite+PG) · libs/library · libs/naming · libs/release"]
        DSP["libs/metadata (CUE, TTML, lofty WASM) · libs/media/dsp (dsp.wasm) · libs/imaging/imgdsp (imgdsp.wasm) · libs/acquire/music"]
        RPC & HTTP --> Core --> DSP
    end

    subgraph Plugins["First-Party Music Plugins (WASM-First / Go Process / Container Dependencies)"]
        P_MB["Existing WASM Scrapers (music metadataKinds)<br/>scraper-musicbrainz (Mirror Pool) · scraper-theaudiodb · scraper-fanart (IMAGE_PROVIDER)"]
        P_WASM["WASM Plugins (CATEGORY_MUSIC, Zero Idle Processes)<br/>lyrics (LRCLIB) · music-discover (ListenBrainz / Last.fm / Apple Music RSS / Scrobble)<br/>music-netease · music-qq (ACCOUNT_LINK QR/SMS/Cookie · Metadata · Discovery · Lists · Lyrics)"]
        P_Proc["Go Process Plugins (CATEGORY_MUSIC, Only Where Streaming / Arbitrary Hosts / purego Require It)<br/>music-youtube (Pure-Go InnerTube · ACCOUNT_LINK Device Code/Cookies · optional yt-dlp & bgutil-pot containers)<br/>music-sources (slskd[container] / deemix / Tidarr) · audio-analysis (purego ONNX) · subsonic"]
    end

    subgraph Cloud["mavio.dev"]
        Friend["FriendService: Listening Presence · Blends"]
        Relay["apps/relay: Remote Relay"]
    end

    SharedCore -->|"Connect / HTTP"| RPC & HTTP
    Core <-->|"libs/plugin"| Plugins
    Server <-->|"JWT / WS"| Cloud
```

### 2.1 Extended Libraries, Contracts and Cohesive Plugins

| Module | Kind | Responsibility |
| :--- | :--- | :--- |
| `libs/naming` | Extended pure Go library (`libs/core` only) | Extend `audio.go` for multi-disc album folders, artist/album/track path parsing and release folder layouts |
| `libs/release` | Extended pure Go library (`libs/core` only) | Add `music.go` for music release-title parsing (format, bit depth, sample rate, release type, edition, disc/catalog tags), reusing existing language and release-group rules |
| `libs/metadata` | Extended library (+ Rust WASM `lofty`) | Multi-encoding `.cue` sheet parsing; extend [lyrics.go](../libs/metadata/lyrics.go) with TTML word-level lyrics, singer/background vocal cues and translation tracks; cross-format audio tag reading and lossless-preserving guarded writing (FLAC, ID3v2.4, MP4, Opus, APE, DSF) via `libs/metadata/tagwasm` (`wazero` Rust `lofty`) |
| `libs/media` & `libs/media/dsp` | Extended media pipeline (+ Rust WASM SIMD128) | Extend `dsp.wasm` for EBU R128 loudness + fade-in/fade-out edges (`LoudnessEdges`), BPM/beats/energy/key, Chromaprint (AcoustID) fingerprinting and waveform peaks; audio-only direct play and live Opus/AAC/FLAC transcode decisions and planning |
| `libs/imaging` & `libs/imaging/imgdsp` | Extended imaging pipeline (+ Rust WASM SIMD128) | Extract cover-driven dominant palettes and WCAG AA-safe foreground colors inside `imgdsp.wasm` during artwork resizing and cache them for every client |
| `libs/acquire/music` | Extended acquisition engine | Album and track candidate scoring, audio quality profiles and upgrades, review holds, quarantine, Drop Imports and music file organization |
| `libs/proto/mavio/{playback,library,music}/v1/` | Protobuf contracts (`edition = "2023"`) | Persistent `PlayQueueService` and `MusicJam` in `playback/v1`; `SmartPlaylistService` in `library/v1`; music-specific `FlowService`, `MusicStatsService` and `MusicLibraryService` in `music/v1`; `CATEGORY_MUSIC` in `plugin/v1` |
| `plugins/scraper-musicbrainz` | Upgraded WASM plugin (`CATEGORY_METADATA`, music `metadataKinds`) | Default to a public read-only mirror pool, switchable to official MusicBrainz, self-hosted mirrors or static catalogs, with a server-wide request budget |
| `plugins/lyrics` | New WASM plugin (`CATEGORY_MUSIC`, `LYRICS_PROVIDER`) | Open, login-free synced/word-timed lyrics (LRCLIB and other public lyrics sources), saving `.lrc` / `.elrc` beside tracks per library settings |
| `plugins/music-discover` | New WASM plugin (`CATEGORY_MUSIC`, `DISCOVERY_PROVIDER`, `LIST_PROVIDER`, `GENRE_PROVIDER`, `EVENT_CONSUMER`, `ACCOUNT_LINK`) | International open discovery and scrobbling: ListenBrainz (token link with live validation) & Last.fm (OAuth/session link) for similar artists, track popularity, weekly picks, fresh releases, history bootstrap and per-user `track.played` scrobbling, Apple Music RSS / iTunes charts and optional live-show listings |
| `plugins/music-netease` | Optional WASM plugin (`CATEGORY_MUSIC`, `METADATA_PROVIDER`, `DISCOVERY_PROVIDER`, `LIST_PROVIDER`, `LYRICS_PROVIDER`, `ACCOUNT_LINK`, optional `MEDIA_SOURCE_PROVIDER`) | Standalone NetEase Cloud Music platform plugin (zero resident process, fixed `http_hosts` + host proxy): anonymous guest mode by default; native `ACCOUNT_LINK` login supporting real **QR code scan** (live waiting/scanned/avatar/nickname/confirmed status), **SMS verification** and collapsed manual `MUSIC_U` Cookie import, with server-encrypted per-user storage and optional family shared fallback; Chinese metadata/aliases, charts, playlist sync, native `yrc` word-timed + `tlyric` translated + `romalrc` romanized lyrics and direct preview URLs |
| `plugins/music-qq` | Optional WASM plugin (`CATEGORY_MUSIC`, `METADATA_PROVIDER`, `DISCOVERY_PROVIDER`, `LIST_PROVIDER`, `LYRICS_PROVIDER`, `ACCOUNT_LINK`, optional `MEDIA_SOURCE_PROVIDER`) | Standalone QQ Music platform plugin (zero resident process, fixed `http_hosts` + host proxy): login-free public endpoints by default; native `ACCOUNT_LINK` login supporting **QQ QR & WeChat QR** dual-mode scan, background credential auto-refresh and smart Cookie header paste fallback, with server-encrypted per-user storage and optional family shared fallback; Chinese metadata/aliases, charts, playlist sync, `.lrc`/`qrc` lyrics and direct preview URLs |
| `plugins/music-youtube` | Optional Go process plugin (`CATEGORY_MUSIC`, `DISCOVERY_PROVIDER`, `LIST_PROVIDER`, `LYRICS_PROVIDER`, `MEDIA_SOURCE_PROVIDER`, `ACCOUNT_LINK`, `MUSIC_PLATFORM`) | Standalone YouTube Music platform plugin: login-free InnerTube charts, search, related radio and public playlists; lyrics; pure-Go multi-client InnerTube direct audio streaming (authenticated OAuth/Cookie clients + VISIONOS / ANDROID_VR / IOS fallback) with zero host binaries; native `ACCOUNT_LINK` supporting **Paste cURL / Cookie** and **YouTube TV Device Code OAuth** (with automatic `refresh_token` renewal), plus two optional container dependencies (`yt-dlp` + Deno HTTP resolver container for anti-bot fallback, and `bgutil-pot` PO Token provider container shared by both InnerTube and `yt-dlp`) and live diagnostics |
| `plugins/music-sources` | New Go process plugin (`CATEGORY_MUSIC`, `INDEXER_PROVIDER`, `DOWNLOAD_CLIENT_PROVIDER`, `MEDIA_SOURCE_PROVIDER`) | Music-dedicated acquisition and official clip previews (process runtime required for administrator-configured arbitrary service addresses): `slskd` (optional `libs/containers` managed dependency), `deemix` (with 30-second Deezer/iTunes official clips), `Tidarr` and adapters for user-hosted external music downloaders |
| `plugins/audio-analysis` | Optional Go process plugin (`CATEGORY_MUSIC`, `EVENT_CONSUMER`, `TASK_RUNNER` + Host API) | `CGO_ENABLED=0` Go process plugin (process runtime required for `purego` ONNX Runtime loading, matching `plugins/speech/ort.go`) running local MusiCNN neural embeddings for Song Radio, Bridge Two Songs, By Ear and Smart Repeat |
| `plugins/subsonic` | Optional Go process plugin (`CATEGORY_MUSIC`, `HTTP_HANDLER` + Host API) | Expose an OpenSubsonic-compatible API for third-party music clients and automotive ecosystems (process runtime required to stream full lossless audio beyond WASM's 16 MiB HTTP buffer, parallel to `plugins/dlna`) |

> **WASM-first runtime rule**: every music plugin defaults to `RUNTIME_WASM` (zero resident processes) unless it specifically needs an external binary / audio stream proxying (`music-youtube`), arbitrary user-configured host addresses (`music-sources`), `purego` native library loading (`audio-analysis`), or >16 MiB streaming HTTP responses (`subsonic`). Single-source metadata/artwork scrapers keep the `scraper-<source>` prefix (`scraper-musicbrainz`, `scraper-theaudiodb`, `scraper-fanart`) with explicit music `metadataKinds`; standalone platform plugins follow `music-<platform>` (`music-netease`, `music-qq`, `music-youtube`); general capability plugins use cohesive domain nouns (`lyrics`, `music-discover`, `music-sources`, `audio-analysis`, `subsonic`).

---

## 3. Domain Model and Storage (`libs/core` & `libs/store`)

All schema changes originate in `libs/store/internal/ent/schema`, generate both SQLite and PostgreSQL migrations, and pass dual-dialect conformance tests.

### 3.1 Reused Domain Entities
* **Library and hierarchy**: `LibraryKind.Music` with `music_artist → music_album → track` (`ParentIndexNumber` = disc number, `IndexNumber` = track number); `music_video` as related items under artists or tracks.
* **Labels and credits**: record labels reuse `Studio` (`StudioKind = label`); primary artists, album artists, composers, lyricists, conductors, performers and producers reuse `Person` and `Credit`.
* **External IDs**: existing `musicbrainz_artist`, `musicbrainz_album_artist`, `musicbrainz_album`, `musicbrainz_release_group`, `musicbrainz_track`, plus `isrc`, `acoustid`, `discogs_release`, `deezer_id`, `spotify_id`.

### 3.2 Incremental Entities and Fields

| Entity / Extension | Fields and Semantics |
| :--- | :--- |
| **`Item` (music fields)** | `ReleaseType` (`album`, `ep`, `single`, `live`, `compilation`, `soundtrack`, `remix`), `ReleaseEdition` (e.g., `Standard`, `Deluxe`, `Remastered`), `CatalogNumber`, `DiscSubtitle`, `ISRC`, `AudioFingerprint` (Chromaprint), `Popularity` (ListenBrainz listener count and relative standout score for album track flames), `Temporary` (marks tracks living in a Flow's rotating folder) |
| **`MediaSource` (CUE splitting)** | `CueStart`, `CueEnd` (optional time bounds): a single physical disc image (`.flac` + `.cue`) maps to multiple logical `track` `MediaSource`s without duplicating audio bytes |
| **`AudioAnalysis`** | Attached to `Item`: `Loudness` (LUFS), `TruePeak` (dBTP), `FadeInAt`, `FadeOutAt` (smart crossfade boundaries), `BPM`, `Energy`, `MusicalKey`, `WaveformPeaks` (compact amplitude peaks for seek bars), `Beats` (optional beat map summary) — computed in-core by `libs/media/dsp` (`dsp.wasm`) — plus `Embedding` (fixed-length `float32` acoustic vector) populated by optional `plugins/audio-analysis`, and `AnalyzedAt` |
| **`TrackSourceMapping` & `TrackRef`** | Decouples canonical track identity (matched first by `ISRC`, falling back to normalized `(primary artist aliases, title, album, duration ±3s)` with CJK simplified/traditional normalization) from its ordered set of playable sources across local disk (`local:<itemId>`), cloud remotes (`cloud:<itemId>`) and streaming plugins (`plugin:<pluginId>:<externalId>`). A `TrackRef` carries both `localItemId` (when owned) and external source bindings so queues, playlists, search results and player states operate uniformly across all origins |
| **`UserLibraryEntry`** | `(UserID, ItemID, Kind[track/album], Source, AddedAt)` paired with `User.MusicLibraryScope` (`server` whole library / `personal` user's own shelf): one file copy on disk while each listener curates their own shelf. Track-level saves/hearts are tracked distinctly from full-album saves so favoriting a single song never pollutes the Albums view with incomplete 1-track albums |
| **`PlayEvent`** | `(ID, UserID, ItemID?, ExternalTrackKey?, CanonicalMeta, PlayedAt, DurationPlayed, Completed, Source, ExcludeFromTaste)`: unified append-only listening history covering **both local/cloud and streaming playback**, powering cross-source Recently Played, 30-day top plays, On Repeat, time-of-day mixes, Year in Review, Flows, taste exclusions and scrobble delivery |
| **`Playlist` & `PlaylistEntry` extensions** | `PlaylistMode`: `static` (Mavio-managed manual/imported playlist), `smart` (rule-driven dynamic playlist importing Navidrome `.nsp` files), `flow` (scheduled rotating discovery playlist). `PlaylistEntry` stores a source-agnostic `TrackRef`, allowing Mavio-owned playlists to mix local FLAC, cloud tracks and tracks from QQ Music, NetEase and YouTube Music freely in one list; upstream platform playlists stay owned by their source platform with explicit origin badges and direct pass-through edits (avoiding brittle multi-platform merge conflicts) |
| **`FlowConfig`** | Attached to a `flow` playlist: per-source track quotas (discover / library / charts / artists & tags / new releases), include/exclude tags, release year range, deeper cuts toggle, refresh schedule (days & hour), auto-download toggle, temporary library visibility and taste-profile exclusion |
| **`PlayQueue`** | `(UserID, DeviceID, Entries[TrackRef], CurrentIndex, PositionMs, Shuffle, RepeatMode[off/all/one/smart], Revision, UpdatedAt)`: persistent server-side hybrid queue enabling seamless cross-device handoff (Pick up / Move playback) across mixed local/cloud/streaming tracks and OpenSubsonic queue sync |
| **`MusicTasteProfile`** | Per user: recommendation blocklist (artists / genres), imported external listening history summaries (Spotify / YouTube Music / ListenBrainz), editable Taste Groups and discovery depth control |

---

## 4. Metadata, Scanning and Library Management

### 4.1 Metadata and Rate Budgets
* **Mirror-first MusicBrainz lookups**: `plugins/scraper-musicbrainz` defaults to a public read-only mirror pool and lets administrators switch to official `musicbrainz.org`, a self-hosted mirror or a compatible static metadata endpoint. Background metadata and discovery calls observe a server-wide daily budget scaled by 7-day active users, while interactive searches always take priority.
* **Zero-config app keys by default**: application/project-level API keys (`MAVIO_FANART_KEY`, `MAVIO_THEAUDIODB_KEY`, `MAVIO_ACOUSTID_KEY`, `MAVIO_LASTFM_KEY` / `MAVIO_LASTFM_SECRET`) follow the same release-build injection pattern as `MAVIO_TMDB_KEY` ([Development §7](development.md#7-releases-and-versioning)) — never committed to Git, injected when building official releases so users need no developer keys out of the box, while keeping optional user overrides in plugin settings.
* **Coordinated multi-plugin enrichment**:
  1. `scraper-musicbrainz` (`METADATA_PROVIDER`, `metadataKinds: [MUSIC_ARTIST, MUSIC_ALBUM, TRACK]`) supplies authoritative tracklists, release groups, editions, labels, ISRCs and Cover Art Archive art;
  2. `scraper-theaudiodb` (`METADATA_PROVIDER`, `metadataKinds: [MUSIC_ARTIST, MUSIC_ALBUM]`) enriches artist biographies and album reviews, while `scraper-fanart` (`IMAGE_PROVIDER`, `metadataKinds` including `MUSIC_ARTIST` and `MUSIC_ALBUM`) supplies backdrops, logos and disc art by MBID — all automatically isolated from video/book/JAV libraries by `metadataKinds`;
  3. Optional platform plugins `music-netease` and `music-qq` complement Chinese/East-Asian metadata, artist aliases, track popularity and native word-timed bilingual lyrics (`yrc`/`tlyric`/`romalrc`, `qrc`), while `music-youtube` adds YouTube Music charts, related radio, lyrics and previews — each sharing one optional proxy and unified `CAPABILITY_ACCOUNT_LINK` login ([Plugins §8.18](plugins.md#818-external-account-linking-capability_account_link)) across all of its capabilities, managed by every user inside the dedicated Music Settings screen (`/settings/music`, [Clients §6.3.37](clients.md#6337-music)) alongside audio quality, EQ, lyrics, taste, history import and administrator plugin/library controls;
  4. `music-discover` adds ListenBrainz / Last.fm popularity, similar artists, new-release radar, Apple Music RSS / iTunes charts, nearby shows and per-user scrobbling;
  5. `lyrics` fetches login-free synced/word-timed lyrics from LRCLIB and writes `.lrc` / `.elrc` beside tracks per library settings (alongside lyrics providers from installed platform plugins in library provider order); when lyrics translation is enabled, the existing `SUBTITLE_TRANSLATOR` / `AI_GATEWAY` (`plugins/ai`) pipeline generates bilingual translation lines.

### 4.2 Scanning, CUE and Cloud Storage Awareness
* **Non-destructive read-only scanning**: the scanner uses `libs/library`'s reconciliation scan and directory mtime pruning to read embedded tags, folder layouts, sidecar artwork (`cover.*`, `folder.*`), lyrics (`.ttml`, `.elrc`, `.lrc`, `.txt`) and `.cue` sheets without modifying files.
* **Single-file CUE parsing**: `libs/metadata` detects UTF-8 / GBK / Shift-JIS encodings on `.cue` files and creates logical `track` items with `CueStart` / `CueEnd` offsets referencing the shared audio file.
* **Storage-class-aware I/O (`StorageClass`)**:
  * `local`: full tag scan, scheduled in-core DSP (`media.loudness` with `LoudnessEdges`, BPM, Chromaprint, waveform peaks) and optional neural acoustic analysis;
  * `network` and `cloud` (`rclone`): header-only Range reads for tags and stream info, never downloading whole lossless files during scans; loudness and acoustic analysis run opportunistically on first playback or under low-concurrency quiet-gate throttling.

### 4.3 Canonical Track Resolution, Smart Source Routing and Library Management
* **Library Management (off by default)**: administrators can opt into Picard-style file organization and tag writing, backed by `libs/metadata/tagwasm` (`wazero` Rust `lofty`) for lossless cross-format tag preservation. Every batch runs behind a full dry-run diff preview, explicit confirmation and an undo log; files whose frames cannot be written losslessly are refused with a clear reason.
* **Zero plugin-to-plugin coupling & server-side entity resolution**: following [Plugins §8.12](plugins.md#812-acquisition-providers), music plugins never call one another — the server aggregates every capability slot (`METADATA_PROVIDER`, `IMAGE_PROVIDER`, `LYRICS_PROVIDER`, `DISCOVERY_PROVIDER`, `LIST_PROVIDER`, `MEDIA_SOURCE_PROVIDER`, `INDEXER_PROVIDER`, `DOWNLOAD_CLIENT_PROVIDER`). A unified canonical track-resolution layer aligns tracks across local/cloud libraries, streaming platforms (`music-netease`, `music-qq`, `music-youtube`, `music-discover`) and acquisition sources (`music-sources`, `indexers`) — matching first by **ISRC**, then by normalized `(primary artist aliases, track title, album, duration ±3s)` with CJK simplified/traditional normalization — preventing duplicates and linking every version of a work.
* **Smart Source Router & configurable priority policy**: playback resolves a `TrackRef` dynamically at play time according to the user's source priority policy (configured in `/settings/music`), defaulting to **`Local lossless → Cloud lossless → Linked high-quality streaming → Fallback streaming → Local lossy → 30s official preview`** (switchable to Local-first, Quality-first or Platform-first). Users can inspect and switch among all available **Versions / Sources** of a track from its menu or Now Playing view.
* **Cross-platform rescue & complementary enrichment**:
  * **Unavailable-track rescue**: when a track in a streaming playlist or chart is region-locked, unavailable, or fails stream resolution, the router automatically resolves an alternative playable source from the local/cloud library or another enabled streaming plugin so playback continues uninterrupted (noting the rescue source subtly in the UI);
  * **Bidirectional metadata/lyrics/comments enrichment**: streaming tracks matched to a local/cloud file automatically play from lossless local storage when preferred, while local and cloud tracks seamlessly pull bilingual word-timed lyrics (`qrc`/`yrc`/LRCLIB/AI translation) and community hot comments from linked streaming plugins on demand.
* **Namesake artist governance**: conflicting MBIDs under one name or tag-spelling splits surface as `MetadataCandidate` entries in metadata review, letting administrators merge artists (reusing P33 person merging) or mark them distinct.

---

## 5. Discovery, Flows and Music Acquisition

### 5.1 Personalized Discovery and Flows
* **Discover home (For You)**:
  * **From your library**: time-of-day and sonic Daily Mixes, On Repeat, Rediscover, Unplayed, library gaps for collected artists and friend Blends;
  * **Weekly Set**: up to eight recommended albums per week with explicit reasons, a Later pile and taste feedback;
  * **Charts and new releases**: country/global top songs and albums, 90-day past and upcoming releases from followed artists (with release-day pre-adds), genre/decade exploration and nearby shows for the user's chosen cities;
  * **History bootstrap**: import Spotify (Account data / Extended history JSON), YouTube Music (Google Takeout JSON) and ListenBrainz history to warm up recommendations immediately without polluting local play statistics.
* **Flows (scheduled rotating discovery playlists)**:
  * Rebuilt on schedule from templates (Discover Weekly, Release Radar, Trending Mix, Library Blend, Listening History) or custom source mixes;
  * Auto-downloaded Flow tracks land under `_flows/<flow-id>/` marked `Temporary = true` and rotate out on each refresh;
  * Favoriting a track or choosing "Add to library" atomically promotes it into the permanent library; any Flow can also be snapshotted as a static playlist.
* **External playlist import and sync**: import M3U, CSV, Navidrome `.nsp` smart playlists and Spotify / YouTube Music / NetEase Cloud Music / QQ Music / Deezer / ListenBrainz links (public playlists login-free; personal/private playlists via each platform plugin's per-user login); missing tracks stay listed as unlinked entries for preview or one-click acquisition, with optional scheduled one-way sync.

### 5.2 Music Acquisition Engine (`libs/acquire/music`)
Music shares `libs/acquire`'s workflow, approvals and quotas with movies, series and JAV:

```mermaid
flowchart LR
    Trigger["Triggers<br/>User Request · Artist Follow (ImportList) ·<br/>Flow Refresh · Playlist Sync · Drop Import"] --> Search["Search Sources in Priority Order<br/>Separate Track & Album Priorities"]
    Search --> Score["libs/acquire/music Candidate Scoring<br/>Artist / Album / Track Count / Duration / Edition / Quality"]
    Score -->|"Confident"| Fetch["Download Client<br/>slskd · deemix · Tidarr · Prowlarr (Usenet/BT) · Opt-in music-youtube"]
    Score -->|"Uncertain"| Park["Parked for Review"]
    Fetch --> Verify["Verification<br/>ffprobe + Duration Match + In-Core AcoustID"]
    Verify -->|"Clean"| Commit["Hardlink / Move + Tag & Cover + Fetch .lrc"]
    Verify -->|"Unsure"| Hold["Held for Confirmation"]
    Verify -->|"Corrupt / Transcode Fake / Wrong"| Quar["Quarantine & Blocklist<br/>Skipped on Future Searches"]
```

* **Artist Follow = `ImportList`**: following an artist creates an `ImportList` bound to `Subject = ArtistID` with simple presets (new releases only / past year / full back catalog, release types, Standard vs. Deluxe editions, optional top tracks).
* **Audio quality profiles (`QualityProfile`)**: ordered tiers (`FLAC Hi-Res 24-bit` → `FLAC/ALAC 16-bit` → `MP3/AAC/Opus 320` → `256` → `192` → `128`) with upgrade cutoffs so fast lossy copies can upgrade silently to lossless in the background.
* **Sources, per-kind priority and previews**:
  * `plugins/music-sources` connects `slskd` (optional `libs/containers` managed container, album-folder-first matching and polite pacing), `deemix` (Deezer), `Tidarr` (Tidal) and adapters for user-hosted external music downloaders, and provides login-free 30-second official Deezer / iTunes preview clips via `MEDIA_SOURCE_PROVIDER`;
  * Reuses `plugins/indexers` and `plugins/download-clients` for Prowlarr / Newznab / Torznab (audio category `3000`, including private trackers with lossless FLAC/CUE), SABnzbd, NZBGet, qBittorrent (full seeding with selective track import) and rclone offline downloads;
  * Optional `plugins/music-youtube` provides memory-buffered, zero-disk full-track previews via `yt-dlp` (`MEDIA_SOURCE_PROVIDER`, with unified proxy / Cookie / PO Token settings) and an opt-in lowest-priority fallback download source for rare covers, live recordings and indie singles; optional `plugins/music-netease` and `plugins/music-qq` may likewise provide previews under their own session credentials;
  * Administrators can configure separate priority orders for **single tracks** vs. **full albums**; adding any previewed track offers "Play when ready" or "Queue when ready".
* **Streaming → permanent ownership bridge**:
  * **One-click archive to local/cloud library**: any online track, album or playlist exposes an **"Archive to Library"** action that submits directly into `libs/acquire/music` (searching configured sources → verifying with `ffprobe` + AcoustID → filing into the target local or `rclone` music library);
  * **Automated ownership rules**: users can opt into background archival rules for **Liked Songs**, **Followed Artists** (`ImportList`) or selected **synced playlists** — discovering casually on streaming platforms while Mavio quietly acquires verified lossless copies in the background and automatically promotes playback to the local lossless source once ready.
* **Drop Imports**: drag purchased `.zip` archives or loose files onto the web/desktop UI (or drop them into a watched import folder) for automatic identification, verification, tagging and filing.

---

## 6. Audio Analysis, Playback Pipeline and Sonic Intelligence

### 6.1 Server Delivery and In-Core Audio DSP (`libs/media/dsp`)
* **Direct play and adaptive audio transcoding**: clients declare directly playable codecs (FLAC, ALAC, MP3, AAC, Opus, WAV, OGG, etc.) served via signed URLs and HTTP Range. Under bandwidth limits or cellular caps, `libs/media/decision` and `planner` transcode on the fly to Opus or AAC, and slice single-file CUE tracks cleanly at `CueStart`/`CueEnd`.
* **Unified next-track pre-buffering**: local HTTP Range reads, `rclone` `BlockCache` warmups, and online stream pre-resolution + server ring buffers share one next-track prefetch pipeline so mixed queues (e.g., cloud FLAC → QQ lossless → YouTube Music) transition instantaneously without stutter.
* **In-core Rust WASM DSP (`libs/media/dsp`)**: extends the existing SIMD128 `dsp.wasm` module (`wazero`, zero CGO) to compute EBU R128 loudness + fade-in/fade-out boundaries (`FadeInAt` / `FadeOutAt`), BPM/beats/energy/key, Chromaprint (AcoustID) fingerprints and seek-bar waveform peaks in a single decoded PCM pass — available out of the box without installing external analysis plugins.

### 6.2 Neural Acoustic Analysis (`plugins/audio-analysis`)
An optional `CGO_ENABLED=0` Go process plugin loads ONNX Runtime on demand through `purego` (reusing the same zero-CGO pattern as `plugins/speech/ort.go`) and downloads the local MusiCNN ONNX model via its `TASK_RUNNER` task, running behind the quiet gate to populate `AudioAnalysis.Embedding` and power:
1. **Song Radio & Autoplay**: endless stations seeded from any track and sonic queue continuation;
2. **Bridge Two Songs**: pick a start track, end track and length (5–20 tracks) to compute a smooth acoustic and tempo bridge through the library;
3. **By Ear discovery and sonic mixes**: cross-artist mood/sound clusters even for unplayed tracks;
4. **Smart Repeat (optional)**: seamless beat-matched looping inside a single track.

### 6.3 Cross-Platform Audio Engine (`AudioEngine`)
Each client platform exposes a dedicated `AudioEngine` (decoupled from video rendering for low-power background operation and OS media controls) inside the existing app:

| Platform | Implementation | Capabilities |
| :--- | :--- | :--- |
| **Apple (`libs/apple/MavioPlayer`)** | `AVAudioEngine` dual-buffer streaming pipeline (AetherEngine audio fallback for exotic codecs) | True gapless, smart crossfade, EBU R128 loudness leveling, 10-band EQ, AirPlay 2, CarPlay, Dynamic Island / Live Activity, `MPNowPlayingInfoCenter` |
| **Android (`libs/android/player`)** | Media3 `ExoPlayer` audio mode + custom `AudioProcessor` + `MediaSessionService` | True gapless, smart crossfade, loudness leveling, 10-band EQ, Android Auto, lock-screen/Bluetooth metadata and lyrics |
| **Desktop (`apps/desktop`)** | `libmpv` audio mode (`--vid=no`, `--gapless-audio=yes`, filter EQ) | True gapless, 10-band EQ, optional exclusive output (CoreAudio / WASAPI / PipeWire), tray mini controls, Now Playing / SMTC / MPRIS |
| **Web (`apps/web`)** | Web Audio API dual-deck graph + `GainNode` + 10-band `BiquadFilterNode` | Gapless transitions, smart crossfade, loudness leveling, 10-band EQ, Media Session API, full-screen visualizers |

* **Smart pre-caching and offline downloads (`libs/client-rust`)**: alongside explicit offline downloads for albums, playlists and Flows, clients automatically pre-cache the next 3–5 tracks in the queue plus heavy-rotation tracks so track switches are instantaneous on cellular networks or cloud storage; offline `PlayEvent`s sync back when the server is reachable.

---

## 7. Integrated Multi-Platform Client Experience

Music lives seamlessly inside Mavio's existing apps, backed by one shared music state machine (`libs/client-rust` and `libs/client-ts`) and unified design tokens (`libs/design`).

### 7.1 Design System Extensions (`libs/design`)
* **Cover-driven immersive palette**: dominant colors and WCAG AA-safe foreground tokens are extracted once server-side inside `libs/imaging/imgdsp` (`imgdsp.wasm`) when caching artwork and delivered with item metadata, so every client renders identical fluid backdrops for Now Playing, album pages and full-screen Listening Mode with zero cold-start computation.
* **Shared music components**:
  * **Mini Player**: persistent artwork, title/artist, play/pause, next and progress bar; swipe left/right to skip and swipe up to expand on touch devices;
  * **Now Playing & full-screen Listening Mode**: artwork view (with codec/bit-depth/sample-rate badge, waveform seek bar, loudness, EQ, device handoff and Jam controls), **karaoke word-timed lyrics** (ELRC/TTML word highlights, lead/backing vocal alignment, bilingual translations, tap-to-seek) and drag-to-reorder queue;
  * **High-density track tables**: desktop multi-select (Cmd/Ctrl, Shift) with context menus, disc headers, ListenBrainz standout flames and source indicators (local / cloud / preview / friend);
  * **Flow editor & Bridge builder**: visual mix sliders, live preview and one-click save.

### 7.2 Dedicated Music Space Inside Every Platform App
Every Mavio app provides a compact square **M** mark in the top-left of its navigation chrome and a **Video ↔ Music mode switcher** directly to the left of the voice assistant button (showing the music icon while in Video mode, and the film icon while in Music mode). Switching to Music mode transforms the sidebar (and mobile tab bar) into a dedicated music space without launching a second app, while keeping the Video home screen and sidebar focused on movies and shows:

* **Unified Music Search (`⌘K` / `/music/search`)**: searches local/cloud music libraries and all enabled streaming plugins in parallel across Songs, Artists, Albums and Playlists. Top source pills filter between **All / Local & Cloud / QQ Music / NetEase / YouTube Music**, deduplicating matched tracks under one canonical entry with a **Local** lossless badge when owned.
* **Discover (`/music`) & Generic Browse Channels (`/music/browse/$pluginId/$page`)**: aggregates structured discovery sections via `CAPABILITY_MUSIC_PLATFORM` (`MusicPlatformService`) alongside unified listening history — a cover-tinted **Daily Picks** vinyl hero card, cross-source **Recently Played** (combining local/cloud and streaming `PlayEvent`s), **Featured Playlists**, **New Albums**, **Explore Channels** (`links` / `more_page` navigating to arbitrary plugin-defined browse pages without client changes), **Radio & Personal FM** (`StationNext` endless playback) and rotating **Flows**. Cover URLs support `{size}` templates resolved per UI slot (with `y.gtimg.cn` bucket snapping to `150/300/500/800`).
* **Charts & Radio (`/music/charts`)**: visual charts across enabled platforms, Personal FM / genre stations and acoustic **Song Radio**.
* **Unified My Library (`/music/library`)**: organized by music entity rather than storage origin — **Songs**, **Albums**, **Artists** and **Sonic Bridge** (Bridge Two Songs, Find Similar By Ear) — with a single top source scope (**All / Local & Cloud / Saved Streaming**, plus "My Library" vs. "Whole Server" for multi-user servers). Track-level likes stay cleanly separated from full-album saves so favoriting individual songs never clutters the Albums grid.
* **Unified Liked Songs (`/music/liked`) & Sidebar Playlists**:
  * **Liked Songs** merges local/cloud hearts and synced streaming likes in one filterable view with batch liked state (`CheckOnlineLiked`) and one-click archival to permanent local/cloud storage;
  * **Sidebar playlists** organize cleanly into three collapsible groups: **Mavio Playlists** (cross-source mixed playlists, smart playlists / `.nsp` import and rotating Flows), **My Playlists** (platform-owned editable playlists with source badges, synced directly back to their owning platform via Create / Rename / Delete / Add & Remove Tracks) and **Saved Playlists** (followed upstream playlists). Any upstream action returning `Unauthenticated` opens that platform's inline sign-in sheet automatically; matched local copies show a **Local** badge and play via the Smart Source Router, while unavailable tracks trigger cross-platform rescue before falling back to auto-skip.
* **Web (`apps/web`)**: content-scoped borderless Liquid Glass **Player Bar** (isolated static GPU glass plate preventing scroll bleed-through) featuring a hover-chevron cover opener, a symmetrical 5-button center transport — unified 3-state **Play Mode** button (`Sequential Loop / Repeat One / Shuffle`, neutral at rest) on the left, `Prev / Play-Pause / Next` in the center, and a pure toggle **Volume Popover** button on the right — above a bass-reactive **Comet Scrubber** (glowing playhead and rising smoke wisps), plus **Lyrics** and a borderless Liquid Glass slide-out **Playlist Drawer** on the far right; expands into a slide-up / drag-to-dismiss **Now Playing** overlay with a cover-tinted WebGL **Ambient Fog** backdrop, tactile **Cover / Vinyl Turntable / Cassette Deck** artwork presentation (3D tilt, specular glare, breathing pause scale and horizontal drag-to-skip), matching unified center transport (with integrated dark-frosted Volume Popover), borderless oversized **Lyrics** (word-timed karaoke, translations and romanization), a full-viewport **Stage** (**Flow / Steps / Tilt** + luminous Sparks + 3-dot Interlude), an interactive **Cover Wall**, **Up Next** queue and borderless **Track Comments** with posting and liking. Starting video playback pauses audio automatically.
* **macOS (`apps/macos`) & Desktop (`apps/desktop`)**: persistent floating Mini Player, slide-over queue/lyrics panel, full-screen Listening Mode, menu bar / system-tray mini-player popover, global media hotkeys, floating 10-band EQ and CoreAudio / WASAPI / PipeWire exclusive output.
* **iOS / iPadOS (`apps/ios`) & Android (`apps/android`)**: header Video/Music switcher swaps the tab bar cleanly between Video and Music destinations; active audio docks a floating glass Mini Player above the tab bar that expands smoothly into Now Playing; native **CarPlay** and **Android Auto**, Dynamic Island / lock-screen Live Activity, Home Screen widgets and immersive media notifications are built directly into the main mobile apps.
* **Television (`apps/tvos`, `apps/android-tv` and TV mode)**: D-pad-friendly large-cover shelves and a **Living-Room Full-Screen Player (Listening Room)** with fluid cover art, 10-foot word-timed lyrics, optional visualizer screensaver and a remote-controlled queue overlay while keeping the screen awake.

---

## 8. Social, Assistant and Open Ecosystem

* **Music Jam**: extends `internal/syncplay` (`mavio.playback.v1`) into collaborative audio rooms where server members and 6-digit guest-code visitors queue tracks, reorder upcoming songs (when permitted) and listen in sync.
* **Friends and Blends (`mavio.dev`)**: reuses `apps/website`'s `FriendService` and `NoticeHub` for opt-in listening presence, 30-day top plays, automatic **Blend** playlists built from overlapping library artists, and cross-server playback or one-click request/copy from authorized friend libraries.
* **Mavio Assistant (`libs/intent`, `plugins/speech` & `plugins/ai`)**:
  * **Fast path & voice**: extends `libs/intent` grammars (used both on-device and with `plugins/speech` voice sessions) for offline, zero-latency commands ("play [artist/album/playlist]", "start radio from this song", "next track", "favorite this song", "add to [playlist]", "shuffle / repeat", "request [artist]'s new album");
  * **AI path (`plugins/ai`)**: exposes `search_music`, `create_smart_playlist`, `create_flow`, `bridge_tracks` and `get_listening_stats` tools so listeners can compose playlists and Flows in natural language.
* **OpenSubsonic and Scrobbling**:
  * Optional `plugins/subsonic` exposes OpenSubsonic over `HTTP_HANDLER` (including `sonicSimilarity`, word-timed `getLyricsBySongId`, synced `savePlayQueue`/`getPlayQueue` and read-only smart playlists) for Symfonium, Feishin, Amperfy and Music Assistant;
  * `plugins/music-discover` consumes `track.played` and submits per-user scrobbles to ListenBrainz and Last.fm alongside its discovery and chart services.

---

## 9. Phased Delivery

Music lands bottom-up across four phases in the [Roadmap](roadmap.md):

| Phase | Theme | Scope |
| :--- | :--- | :--- |
| **P38** | Music domain, scanning and core playback | Extend `libs/naming`, `libs/release`, `libs/metadata` (CUE splitting, TTML/ELRC lyrics, `wazero` Rust `lofty` lossless tags); domain and dual-dialect migrations; `CATEGORY_MUSIC`; `scraper-musicbrainz` mirror pool upgrade; `plugins/lyrics`; in-core `libs/media/dsp` (loudness, `LoudnessEdges`, BPM, Chromaprint, waveform peaks); `libs/imaging/imgdsp` cover palettes; `playback.v1` queue RPCs, `library.v1` smart playlists, `mavio.music.v1`; direct play and adaptive audio transcoding |
| **P39** | Discovery, Flows, scrobbling and acquisition | `plugins/music-discover` (ListenBrainz, Last.fm, Apple Music RSS / iTunes charts, shows & scrobbling), optional platform plugins (`plugins/music-youtube`, `plugins/music-netease`, `plugins/music-qq` — unified proxy & QR/Cookie login per platform for discovery, playlists, Chinese metadata, word-timed bilingual lyrics and previews), `libs/acquire/music` (audio quality profiles, scoring/review/quarantine, Drop Imports, artist follows), `plugins/music-sources` (managed slskd / deemix / Tidarr / Prowlarr audio & official clip previews), Flows and smart playlists (`.nsp`/M3U/platform import) |
| **P40** | Integrated music across all clients | `libs/client-rust` and `libs/client-ts` music core (persistent queue, pre-caching, offline, lyrics), `libs/design` music tokens consuming server cover palettes, cross-platform `AudioEngine` (gapless, smart crossfade, loudness, 10-band EQ), integrated music workspace, persistent Mini Player, full-screen Listening Mode, CarPlay / Android Auto / Live Activity / widgets / tray controls, and TV Listening Room |
| **P41** | Sonic intelligence, social and open ecosystem | Optional `plugins/audio-analysis` (`CGO_ENABLED=0` Go + `purego` ONNX MusiCNN: Song Radio, Bridge Two Songs, By Ear, optional Smart Repeat), `Music Jam`, `mavio.dev` listening presence and Blends, `libs/intent`, `plugins/speech` and `plugins/ai` music tools, and optional `plugins/subsonic` |

### 9.1 Hybrid Library & Streaming Convergence Milestones

Unifying local/cloud libraries and streaming platforms under the entity-first model rolls out in three incremental stages on top of P38–P41:

| Stage | Focus | Deliverables |
| :--- | :--- | :--- |
| **Stage A** | Unified UX & listening memory | Parallel local + streaming `/music/search` with deduplication; unified `/music/liked` merging local hearts and streaming likes; sidebar **Mavio Playlists** (mixed/smart/Flows) alongside platform playlists; unified `PlayEvent` history & cross-source Recently Played; automatic cross-platform rescue for unavailable tracks |
| **Stage B** | Source routing & hybrid playlists | Configurable source priority policy in `/settings/music` (`Local lossless → Cloud → Streaming`); `TrackRef`-backed Mavio cross-source mixed playlists; unified Artist/Album aggregation with **Versions / Sources** switcher; automatic streaming lyrics & hot comments enrichment for local/cloud playback |
| **Stage C** | Streaming → permanent ownership loop | One-click **"Archive to Library"** on any online track, album or playlist wired to `libs/acquire/music`; optional automated lossless archival rules for Liked Songs, Followed Artists and synced playlists; unified next-track pre-buffering across local, `rclone` and streaming queues |

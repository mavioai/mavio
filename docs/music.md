# Music in Mavio

> English | [简体中文](music.zh-CN.md)

> Related: [Architecture](architecture.md) · [Domain Model](domain.md) · [Plugins](plugins.md) · [Clients](clients.md) · [Television](tv.md) · [Assistant](assistant.md) · [mavio.dev](mavio-dev.md) · [Roadmap](roadmap.md)

> Music is a first-class media domain alongside movies, series and JAV: local and cloud library scanning, single-file CUE albums, MusicBrainz metadata and word-timed lyrics, personalized discovery and rotating Flows, multi-source acquisition with verification, audio analysis, a dedicated audio playback engine, and dual-surface clients — integrated seamlessly into every existing Mavio app while also offering a dedicated music UI (**Mavio Music**). The design combines Aurral's streaming-grade discovery experience with DroppedNeedle's rigorous library engineering and lands across phases P38 to P42 of the [Roadmap](roadmap.md).

---

## 1. Principles and Positioning

* **One foundation, two-way integration.** Music builds directly on Mavio's existing `Item` hierarchy, `core.Storage` (local disk and `rclone` remotes), `libs/acquire` engine, `ImportList` follows, `MetadataCandidate` review, `RequestService` approvals and quotas, `libs/plugin` dual runtimes, `mavio.dev` friends and relay, and `libs/client-rust` shared core — without spawning a parallel server stack.
* **Lightweight, zero-CGO core with Rust WASM SIMD128 acceleration.** The server and all first-party plugins stay `CGO_ENABLED=0` Go binaries. Hot audio/image DSP and lossless multi-format tag parsing run inside `wazero` as Rust WASM modules (`libs/media/dsp`, `libs/imaging/imgdsp`, `lofty`), while external sites, optional neural inference and ecosystem integrations (mirror metadata, multi-source lyrics, slskd/deemix/Tidarr sources, yt-dlp previews, `purego` ONNX MusiCNN analysis, OpenSubsonic gateway, Last.fm/ListenBrainz scrobbling) live in Go plugins and optional container dependencies.
* **Read-only by default.** Music scanning reads embedded tags, folder structure, artwork, lyrics and `.cue` sheets without touching files. Picard-style tag and file management with dry-run previews and undo is off until an administrator enables it.
* **Streaming polish with rigorous verification.** Daily mixes, weekly picks, charts, rotating Flows and optional instant previews remove friction, while candidate scoring, review holds, quarantine blocklisting and AcoustID fingerprinting protect library integrity.
* **Integrated in main apps + dedicated music UI.** Existing multi-platform apps gain native music browsing, a persistent mini player and a living-room full-screen player; the same shared core and platform music UI modules also power **Mavio Music**, a focused standalone experience (Web `/music` PWA and thin native app shells).
* **Store compliance and privacy by default.** Following [Clients](clients.md) and [Architecture](architecture.md): no telemetry, friend listening presence is opt-in, and store-distributed apps and standalone mobile music apps omit downloaders, indexers and proxy management.

---

## 2. Architecture and Module Boundaries

Music slots into Mavio's existing layers and respects the depguard dependency rules in `.golangci.yml`:

```mermaid
flowchart TB
    subgraph Clients["Dual-Surface Clients (Shared Core + Shared Music UI)"]
        MainApps["Existing Multi-Platform Apps<br/>Web · iOS · tvOS · macOS · Android · Android TV · Desktop"]
        MusicApps["Dedicated Music UI (Mavio Music)<br/>Web /music PWA · ios-music · macos-music · android-music · desktop-music"]
        SharedUI["Shared Music Presentation Layer<br/>libs/design(music tokens) · music-ui-web · MavioMusic* · android/music-ui"]
        SharedCore["libs/client-rust (Queue / Offline / Pre-cache / Lyrics / Jam) & libs/client-ts"]
        MainApps --> SharedUI
        MusicApps --> SharedUI
        SharedUI --> SharedCore
    end

    subgraph Server["Mavio Server (apps/server, CGO_ENABLED=0)"]
        RPC["Connect API: music/v1 · playback/v1 · library/v1 · hub/v1 · acquisition/v1"]
        HTTP["HTTP Media: Range Direct Play · Live Audio Transcode · Artwork · Plugin Routes"]
        Core["libs/core · libs/store(SQLite+PG) · libs/library · libs/media(dsp.wasm) · libs/imaging(imgdsp.wasm) · libs/acquire"]
        MusicLib["libs/music (Pure Functions: Release Parsing / Track Scoring / CUE Splitting)"]
        RPC & HTTP --> Core --> MusicLib
    end

    subgraph Plugins["First-Party Music Plugins (Go WASM / Go Process / Container Dependencies)"]
        P_MB["scraper-musicbrainz (Mirror Pool)<br/>scraper-theaudiodb · scraper-fanart (IMAGE_PROVIDER)"]
        P_Disc["music-discover (WASM: ListenBrainz / Charts / Shows)<br/>lyrics (WASM: LRCLIB & Multi-Source Lyrics)"]
        P_Src["music-sources (Process: slskd[container] / deemix / Tidarr)<br/>music-preview (Optional Process: yt-dlp / Deezer Previews)"]
        P_Audio["audio-analysis (Optional Go Process: purego ONNX MusiCNN)<br/>subsonic (Process: OpenSubsonic Gateway)<br/>scrobbler (WASM: ListenBrainz / Last.fm)"]
    end

    subgraph Cloud["mavio.dev"]
        Friend["FriendService: Listening Presence · Blends"]
        Relay["apps/relay: Remote Relay"]
    end

    SharedCore -->|"Connect / HTTP"| RPC & HTTP
    Core <-->|"libs/plugin"| Plugins
    Server <-->|"JWT / WS"| Cloud
```

### 2.1 New and Extended Modules

| Module | Kind | Responsibility |
| :--- | :--- | :--- |
| `libs/music` | Pure Go library (`libs/core` only) | Music release/folder parsing, album and track candidate scoring, `.cue` sheet parsing (with charset detection), release type and edition normalization |
| `libs/proto/mavio/music/v1/` | Protobuf contract (`edition = "2023"`) | `MusicService`, `PlayQueueService`, `FlowService`, `SmartPlaylistService`, `MusicJamService`, `MusicStatsService` |
| `libs/metadata` | Extended library (+ Rust WASM `lofty`) | Extend [lyrics.go](../libs/metadata/lyrics.go) with TTML word-level lyrics, singer/background vocal cues and translation tracks; cross-format audio tag reading and lossless-preserving guarded writing (FLAC, ID3v2.4, MP4, Opus, APE, DSF) via a `wazero` Rust `lofty` WASM module |
| `libs/media` & `libs/media/dsp` | Extended media pipeline (+ Rust WASM SIMD128) | Extend `dsp.wasm` for EBU R128 loudness + fade-in/fade-out edges (`LoudnessEdges`), BPM/beats/energy/key, Chromaprint (AcoustID) fingerprinting and waveform peaks; audio-only direct play and live Opus/AAC/FLAC transcode decisions and planning |
| `libs/imaging` & `libs/imaging/imgdsp` | Extended imaging pipeline (+ Rust WASM SIMD128) | Extract cover-driven dominant palettes and WCAG AA-safe foreground colors inside `imgdsp.wasm` during artwork resizing and cache them for every client |
| `libs/acquire/music` | Extended acquisition engine | Album and track decisions, candidate scoring, quality upgrades, review holds, quarantine, Drop Imports and music file organization |
| `plugins/scraper-musicbrainz` | Upgraded WASM plugin (`CATEGORY_METADATA`, music `metadataKinds`) | Default to a public read-only mirror pool, switchable to official MusicBrainz, self-hosted mirrors or static catalogs, with a server-wide request budget |
| `plugins/lyrics` | New WASM plugin (`CATEGORY_MUSIC`, `LYRICS_PROVIDER`) | Multi-source synced/word-timed lyrics aggregator (shipping with LRCLIB first and extensible to additional lyrics sources), saving `.lrc` / `.elrc` beside tracks per library settings |
| `plugins/music-discover` | New WASM plugin (`CATEGORY_MUSIC`, `DISCOVERY_PROVIDER`, `LIST_PROVIDER`, `GENRE_PROVIDER`) | Aggregate ListenBrainz (similar artists, track popularity, weekly picks, fresh releases), Apple Music RSS / iTunes charts and optional live-show listings |
| `plugins/music-sources` | New Go process plugin (`CATEGORY_MUSIC`, `INDEXER_PROVIDER`, `DOWNLOAD_CLIENT_PROVIDER`) | Integrate `slskd` (with an optional `libs/containers` managed dependency), `deemix` and `Tidarr` |
| `plugins/music-preview` | Optional Go process plugin (`CATEGORY_MUSIC`, `MEDIA_SOURCE_PROVIDER`) | Stream zero-disk full-track previews (`yt-dlp` proxy) with 30-second clip fallback (Deezer / iTunes); strictly preview-only, never downloading to disk |
| `plugins/audio-analysis` | Optional Go process plugin (`CATEGORY_MUSIC`, `EVENT_CONSUMER`, `TASK_RUNNER` + Host API) | `CGO_ENABLED=0` Go process plugin loading ONNX Runtime on demand via `purego` (matching `plugins/speech/ort.go`) to run local MusiCNN neural embeddings for Song Radio, Bridge Two Songs, By Ear and Smart Repeat |
| `plugins/subsonic` | New Go process plugin (`CATEGORY_MUSIC`, `HTTP_HANDLER` + Host API) | Expose an OpenSubsonic-compatible API for third-party music clients and automotive ecosystems |
| `plugins/scrobbler` | New WASM plugin (`CATEGORY_MUSIC`, `EVENT_CONSUMER`) | Subscribe to `track.played` and submit scrobbles per user to ListenBrainz, Last.fm or webhooks |

> P38 introduces `CATEGORY_MUSIC` in `libs/proto/mavio/plugin/v1/plugin.proto` so clients group music-specific plugins cleanly apart from general metadata scrapers. Single-source metadata/artwork providers keep the `scraper-<source>` prefix (`scraper-musicbrainz`, `scraper-theaudiodb`, `scraper-fanart`) with explicit music `metadataKinds`, while multi-source or capability-scoped plugins use domain nouns (`lyrics`, `music-discover`, `music-sources`, `music-preview`, `audio-analysis`, `subsonic`, `scrobbler`).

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
| **`UserLibraryEntry`** | `(UserID, ItemID, Source, AddedAt)` paired with `User.MusicLibraryScope` (`server` whole library / `personal` user's own shelf): one file copy on disk, while each listener can view only albums they saved or requested and add existing server albums in one tap without re-downloading |
| **`PlayEvent`** | `(ID, UserID, ItemID, PlayedAt, DurationPlayed, Completed, Source, ExcludeFromTaste)`: append-only listening history powering 30-day top plays, On Repeat, time-of-day mixes, Year in Review, taste exclusions and scrobble delivery |
| **`Playlist` extensions** | `PlaylistMode`: `static` (manual/imported), `smart` (rule-driven dynamic playlist whose rule tree imports Navidrome `.nsp` files), `flow` (scheduled rotating discovery playlist) |
| **`FlowConfig`** | Attached to a `flow` playlist: per-source track quotas (discover / library / charts / artists & tags / new releases), include/exclude tags, release year range, deeper cuts toggle, refresh schedule (days & hour), auto-download toggle, temporary library visibility and taste-profile exclusion |
| **`PlayQueue`** | `(UserID, DeviceID, Entries[], CurrentIndex, PositionMs, Shuffle, RepeatMode[off/all/one/smart], Revision, UpdatedAt)`: persistent server-side queue enabling cross-device handoff (Pick up / Move playback) and OpenSubsonic queue sync |
| **`MusicTasteProfile`** | Per user: recommendation blocklist (artists / genres), imported external listening history summaries (Spotify / YouTube Music / ListenBrainz), editable Taste Groups and discovery depth control |

---

## 4. Metadata, Scanning and Library Management

### 4.1 Metadata and Rate Budgets
* **Mirror-first MusicBrainz lookups**: `plugins/scraper-musicbrainz` defaults to a public read-only mirror pool and lets administrators switch to official `musicbrainz.org`, a self-hosted mirror or a compatible static metadata endpoint. Background metadata and discovery calls observe a server-wide daily budget scaled by 7-day active users, while interactive searches always take priority.
* **Coordinated multi-plugin enrichment**:
  1. `scraper-musicbrainz` (`METADATA_PROVIDER`, `metadataKinds: [MUSIC_ARTIST, MUSIC_ALBUM, TRACK]`) supplies authoritative tracklists, release groups, editions, labels, ISRCs and Cover Art Archive art;
  2. `scraper-theaudiodb` (`METADATA_PROVIDER`, `metadataKinds: [MUSIC_ARTIST, MUSIC_ALBUM]`) enriches artist biographies and album reviews, while `scraper-fanart` (`IMAGE_PROVIDER`, `metadataKinds` including `MUSIC_ARTIST` and `MUSIC_ALBUM`) supplies backdrops, logos and disc art by MBID — all automatically isolated from video/book/JAV libraries by `metadataKinds`;
  3. `music-discover` adds ListenBrainz popularity, similar artists, new-release radar, regional/global charts and nearby shows;
  4. `lyrics` fetches synced/word-timed lyrics (starting with LRCLIB) and writes `.lrc` / `.elrc` beside tracks per library settings; when lyrics translation is enabled, the existing `SUBTITLE_TRANSLATOR` / `AI_GATEWAY` (`plugins/ai`) pipeline generates bilingual translation lines.

### 4.2 Scanning, CUE and Cloud Storage Awareness
* **Non-destructive read-only scanning**: the scanner uses `libs/library`'s reconciliation scan and directory mtime pruning to read embedded tags, folder layouts, sidecar artwork (`cover.*`, `folder.*`), lyrics (`.ttml`, `.elrc`, `.lrc`, `.txt`) and `.cue` sheets without modifying files.
* **Single-file CUE parsing**: `libs/music` detects UTF-8 / GBK / Shift-JIS encodings on `.cue` files and creates logical `track` items with `CueStart` / `CueEnd` offsets referencing the shared audio file.
* **Storage-class-aware I/O (`StorageClass`)**:
  * `local`: full tag scan, scheduled `media.loudness` (with `LoudnessEdges`) and optional acoustic/fingerprint analysis;
  * `network` and `cloud` (`rclone`): header-only Range reads for tags and stream info, never downloading whole lossless files during scans; loudness and acoustic analysis run opportunistically on first playback or under low-concurrency quiet-gate throttling.

### 4.3 Optional Library Management and Artist Disambiguation
* **Library Management (off by default)**: administrators can opt into Picard-style file organization and tag writing, backed by `libs/metadata`'s `wazero` Rust `lofty` module for lossless cross-format tag preservation. Every batch runs behind a full dry-run diff preview, explicit confirmation and an undo log; files whose frames cannot be written losslessly are refused with a clear reason.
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
* **External playlist import and sync**: import M3U, CSV, Navidrome `.nsp` smart playlists and Spotify / YouTube Music / Deezer / ListenBrainz links; missing tracks stay listed as unlinked entries for preview or one-click acquisition, with optional scheduled one-way sync.

### 5.2 Music Acquisition Engine (`libs/acquire/music`)
Music shares `libs/acquire`'s workflow, approvals and quotas with movies, series and JAV:

```mermaid
flowchart LR
    Trigger["Triggers<br/>User Request · Artist Follow (ImportList) ·<br/>Flow Refresh · Playlist Sync · Drop Import"] --> Search["Search Sources in Priority Order<br/>Separate Track & Album Priorities"]
    Search --> Score["libs/music Candidate Scoring<br/>Artist / Album / Track Count / Duration / Edition / Quality"]
    Score -->|"Confident"| Fetch["Download Client<br/>slskd · deemix · Tidarr · Prowlarr (Usenet/BT)"]
    Score -->|"Uncertain"| Park["Parked for Review"]
    Fetch --> Verify["Verification<br/>ffprobe + Duration Match + Optional AcoustID"]
    Verify -->|"Clean"| Commit["Hardlink / Move + Tag & Cover + Fetch .lrc"]
    Verify -->|"Unsure"| Hold["Held for Confirmation"]
    Verify -->|"Corrupt / Transcode Fake / Wrong"| Quar["Quarantine & Blocklist<br/>Skipped on Future Searches"]
```

* **Artist Follow = `ImportList`**: following an artist creates an `ImportList` bound to `Subject = ArtistID` with simple presets (new releases only / past year / full back catalog, release types, Standard vs. Deluxe editions, optional top tracks).
* **Audio quality profiles (`QualityProfile`)**: ordered tiers (`FLAC Hi-Res 24-bit` → `FLAC/ALAC 16-bit` → `MP3/AAC/Opus 320` → `256` → `192` → `128`) with upgrade cutoffs so fast lossy copies can upgrade silently to lossless in the background.
* **Sources and per-kind priority**:
  * `plugins/music-sources` connects `slskd` (optional `libs/containers` managed container, album-folder-first matching and polite pacing), `deemix` and `Tidarr`;
  * Reuses `plugins/indexers` and `plugins/download-clients` for Prowlarr / Newznab / Torznab (audio category `3000`), SABnzbd, NZBGet, qBittorrent (private-tracker full seeding with selective track import) and rclone offline downloads;
  * Administrators can configure separate priority orders for **single tracks** vs. **full albums**.
* **Drop Imports**: drag purchased `.zip` archives or loose files onto the web/desktop UI (or drop them into a watched import folder) for automatic identification, verification, tagging and filing.
* **Optional instant previews (`plugins/music-preview`)**: streams full unowned tracks via `yt-dlp` (memory-buffered, never written to disk) with Deezer/iTunes clip fallback, strictly as `MEDIA_SOURCE_PROVIDER` without downloading files; adding a track to the library routes through `plugins/music-sources` or `plugins/indexers` and offers "Play when ready" or "Queue when ready".

---

## 6. Audio Analysis, Playback Pipeline and Sonic Intelligence

### 6.1 Server Delivery and In-Core Audio DSP (`libs/media/dsp`)
* **Direct play and adaptive audio transcoding**: clients declare directly playable codecs (FLAC, ALAC, MP3, AAC, Opus, WAV, OGG, etc.) served via signed URLs and HTTP Range. Under bandwidth limits or cellular caps, `libs/media/decision` and `planner` transcode on the fly to Opus or AAC, and slice single-file CUE tracks cleanly at `CueStart`/`CueEnd`.
* **Cloud prefetching**: for tracks on `rclone` remotes, playing a track triggers `BlockCache` prefetching for the next track in the queue.
* **In-core Rust WASM DSP (`libs/media/dsp`)**: extends the existing SIMD128 `dsp.wasm` module (`wazero`, zero CGO) to compute EBU R128 loudness + fade-in/fade-out boundaries (`FadeInAt` / `FadeOutAt`), BPM/beats/energy/key, Chromaprint (AcoustID) fingerprints and seek-bar waveform peaks in a single decoded PCM pass — available out of the box without installing external analysis plugins.

### 6.2 Neural Acoustic Analysis (`plugins/audio-analysis`)
An optional `CGO_ENABLED=0` Go process plugin loads ONNX Runtime on demand through `purego` (reusing the same zero-CGO pattern as `plugins/speech/ort.go`) and downloads the local MusiCNN ONNX model via its `TASK_RUNNER` task, running behind the quiet gate to populate `AudioAnalysis.Embedding` and power:
1. **Song Radio & Autoplay**: endless stations seeded from any track and sonic queue continuation;
2. **Bridge Two Songs**: pick a start track, end track and length (5–20 tracks) to compute a smooth acoustic and tempo bridge through the library;
3. **By Ear discovery and sonic mixes**: cross-artist mood/sound clusters even for unplayed tracks;
4. **Smart Repeat (optional)**: seamless beat-matched looping inside a single track.

### 6.3 Cross-Platform Audio Engine (`AudioEngine`)
Each client platform exposes a dedicated `AudioEngine` (decoupled from video rendering for low-power background operation and OS media controls), shared by both the main app and Mavio Music:

| Platform | Implementation | Capabilities |
| :--- | :--- | :--- |
| **Apple (`libs/apple/MavioPlayer`)** | `AVAudioEngine` dual-buffer streaming pipeline (AetherEngine audio fallback for exotic codecs) | True gapless, smart crossfade, EBU R128 loudness leveling, 10-band EQ, AirPlay 2, CarPlay, `MPNowPlayingInfoCenter` |
| **Android (`libs/android/player`)** | Media3 `ExoPlayer` audio mode + custom `AudioProcessor` + `MediaSessionService` | True gapless, smart crossfade, loudness leveling, 10-band EQ, Android Auto, lock-screen/Bluetooth metadata and lyrics |
| **Desktop (`apps/desktop`)** | `libmpv` audio mode (`--vid=no`, `--gapless-audio=yes`, filter EQ) | True gapless, 10-band EQ, optional exclusive output (CoreAudio / WASAPI / PipeWire), Now Playing / SMTC / MPRIS |
| **Web (`apps/web`)** | Web Audio API dual-deck graph + `GainNode` + 10-band `BiquadFilterNode` | Gapless transitions, smart crossfade, loudness leveling, 10-band EQ, Media Session API, full-screen visualizers |

* **Smart pre-caching and offline downloads (`libs/client-rust`)**: alongside explicit offline downloads for albums, playlists and Flows, clients automatically pre-cache the next 3–5 tracks in the queue plus heavy-rotation tracks so track switches are instantaneous on cellular networks or cloud storage; offline `PlayEvent`s sync back when the server is reachable.

---

## 7. Dual-Surface Clients: Main Apps + Dedicated Music UI (Mavio Music)

Clients follow a **"one core, shared music UI layer, two app shells"** architecture: queue state, offline pre-caching, word-timed lyrics parsing and playback reporting are implemented once in `libs/client-rust` and `libs/client-ts`, rendered by shared per-platform music component libraries inside both the existing apps and Mavio Music.

### 7.1 Design System Extensions (`libs/design`)
* **Cover-driven immersive palette**: dominant colors and WCAG AA-safe foreground tokens are extracted once server-side inside `libs/imaging/imgdsp` (`imgdsp.wasm`) when caching artwork and delivered with item metadata, so every client renders identical fluid backdrops for Now Playing, album pages and Mavio Music shells with zero cold-start computation.
* **Shared music components**:
  * **Mini Player**: persistent artwork, title/artist, play/pause, next and progress bar; swipe left/right to skip and swipe up to expand on touch devices;
  * **Now Playing & word-timed lyrics**: artwork view (with codec/bit-depth/sample-rate badge, loudness, EQ, device handoff and Jam controls), **karaoke word-timed lyrics** (ELRC/TTML word highlights, lead/backing vocal alignment, bilingual translations, tap-to-seek) and drag-to-reorder queue;
  * **High-density track tables**: desktop multi-select (Cmd/Ctrl, Shift) with context menus, disc headers, ListenBrainz standout flames and source indicators (local / cloud / preview / friend);
  * **Flow editor & Bridge builder**: visual mix sliders, live preview and one-click save.

### 7.2 Surface 1: Integrated in Existing Multi-Platform Apps
* **Web, macOS and Desktop (`apps/web`, `apps/macos`, `apps/desktop`)**: music libraries appear in the sidebar and open dedicated music views (For You, Library, Playlists & Flows, Discover & Charts). A collapsible **Mini Player** persists across movies, series and settings, paired with a slide-over side panel (Now / Queue / Lyrics / Friends). Starting video playback pauses audio automatically; a header action jumps straight into **Mavio Music**.
* **Mobile (`apps/ios`, `apps/android`)**: music libraries open from the library destination; active audio docks a floating glass Mini Player above the tab bar that expands smoothly into Now Playing.
* **Television (`apps/tvos`, `apps/android-tv` and TV mode)**: D-pad-friendly large-cover shelves and a **Living-Room Full-Screen Player (Listening Room)** with fluid cover art, 10-foot word-timed lyrics, optional visualizer screensaver and a remote-controlled queue overlay while keeping the screen awake.

### 7.3 Surface 2: Dedicated Music UI (**Mavio Music**)
Built exclusively for listening — zero movies, series or server-administration clutter.

#### Unified Information Architecture (4 Primary Destinations)
1. **For You**: continue listening, Daily Mixes, Weekly Set, new releases, Friends & Blends, trending charts;
2. **Library**: instant switch between "My Library" and "Whole Server", browsing by Albums, Artists, Tracks, Labels, Genres and Folders (including cloud remotes and CUE), with lossless/format filters and shuffle all;
3. **Playlists & Flows**: personal playlists, rotating Flows, smart playlists, shared friend playlists and synced external playlists;
4. **Search & Explore**: unified local + catalog search (preview or request inline), genres, decades, By Ear exploration, Bridge Two Songs and nearby shows.

#### Per-Platform Shared Modules and Thin Shells

| Platform | Shared Music UI Module | Dedicated Music Shell | Exclusive Capabilities |
| :--- | :--- | :--- | :--- |
| **Web** | `libs/music-ui-web` (or `apps/web/src/music`) | Dedicated `/music` route and `music.mavio.dev` host with its own PWA manifest and music icon (sharing IndexedDB device keys and sessions with main Web) | Installable standalone desktop/mobile PWA, three-column listening layout, full-screen visualizers |
| **iOS / iPadOS** | `libs/apple`: `MavioMusicUI`, `MavioMusicScreens` | Thin target `apps/ios-music` (omits video AetherEngine and libass) | **CarPlay**, Dynamic Island / lock-screen Live Activity, Home Screen widgets, ultra-fast cold start |
| **macOS** | `libs/apple`: `MavioMacMusic` (AppKit) | Thin app `apps/macos-music` | Menu bar mini-player popover, global media hotkeys, CoreAudio sample-rate matching |
| **Android** | `libs/android`: `music-ui` | Thin app `apps/android-music` (omits video libmpv and video FFmpeg extensions) | **Android Auto**, immersive media notifications, lightweight APK |
| **Desktop (MyGo)** | `apps/desktop/internal/music` | Dedicated target `apps/desktop-music` | System-tray mini player, global shortcuts, floating 10-band EQ, exclusive audio output |

---

## 8. Social, Assistant and Open Ecosystem

* **Music Jam**: extends `internal/syncplay` into collaborative audio rooms where server members and 6-digit guest-code visitors queue tracks, reorder upcoming songs (when permitted) and listen in sync.
* **Friends and Blends (`mavio.dev`)**: reuses `apps/website`'s `FriendService` and `NoticeHub` for opt-in listening presence, 30-day top plays, automatic **Blend** playlists built from overlapping library artists, and cross-server playback or one-click request/copy from authorized friend libraries.
* **Mavio Assistant (`libs/intent`, `plugins/speech` & `plugins/ai`)**:
  * **Fast path & voice**: extends `libs/intent` grammars (used both on-device and with `plugins/speech` voice sessions) for offline, zero-latency commands ("play [artist/album/playlist]", "start radio from this song", "next track", "favorite this song", "add to [playlist]", "shuffle / repeat", "request [artist]'s new album");
  * **AI path (`plugins/ai`)**: exposes `search_music`, `create_smart_playlist`, `create_flow`, `bridge_tracks` and `get_listening_stats` tools so listeners can compose playlists and Flows in natural language.
* **OpenSubsonic and Scrobbling**:
  * `plugins/subsonic` exposes OpenSubsonic over `HTTP_HANDLER` (including `sonicSimilarity`, word-timed `getLyricsBySongId`, synced `savePlayQueue`/`getPlayQueue` and read-only smart playlists) for Symfonium, Feishin, Amperfy and Music Assistant;
  * `plugins/scrobbler` consumes `track.played` and submits per-user scrobbles to ListenBrainz and Last.fm.

---

## 9. Phased Delivery

Music lands bottom-up across five phases in the [Roadmap](roadmap.md):

| Phase | Theme | Scope |
| :--- | :--- | :--- |
| **P38** | Music domain, scanning and core playback | `libs/music`, domain and dual-dialect migrations, `CATEGORY_MUSIC`, CUE splitting, TTML/ELRC lyrics and Rust WASM `lofty` tags in `libs/metadata`, `scraper-musicbrainz` mirror pool upgrade, `plugins/lyrics`, in-core `libs/media/dsp` (loudness, `LoudnessEdges`, BPM, Chromaprint, waveform peaks), `libs/imaging/imgdsp` cover palettes, `mavio.music.v1` queue and play-event RPCs, direct play and adaptive audio transcoding |
| **P39** | Discovery, Flows and music acquisition | `plugins/music-discover`, `libs/acquire/music` (audio quality profiles, scoring/review/quarantine, Drop Imports, artist follows), `plugins/music-sources` (managed slskd / deemix / Tidarr / Prowlarr audio), optional `plugins/music-preview` (preview-only), Flows and smart playlists (`.nsp`/M3U/Spotify import) |
| **P40** | Music in existing multi-platform apps | `libs/client-rust` and `libs/client-ts` music core (persistent queue, pre-caching, offline, lyrics), `libs/design` music tokens consuming server cover palettes, cross-platform `AudioEngine` (gapless, smart crossfade, loudness, 10-band EQ), main-app music views, Mini Player and living-room full-screen lyrics |
| **P41** | Dedicated music UI (Mavio Music) | Web `/music` standalone PWA (and `music.mavio.dev`), thin native shells `apps/ios-music` (CarPlay / Live Activity), `apps/android-music` (Android Auto), `apps/macos-music` (menu bar mini player) and `apps/desktop-music` (tray mini player) |
| **P42** | Sonic intelligence, social and open ecosystem | `plugins/audio-analysis` (`CGO_ENABLED=0` Go + `purego` ONNX MusiCNN: Song Radio, Bridge Two Songs, By Ear, optional Smart Repeat), `Music Jam`, `mavio.dev` listening presence and Blends, `libs/intent`, `plugins/speech` and `plugins/ai` music tools, `plugins/subsonic` and `plugins/scrobbler` |

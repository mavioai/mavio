# Mavio Roadmap

> English | [简体中文](roadmap.zh-CN.md)

> Related: [Architecture](architecture.md) · [Domain Model](domain.md) · [Development](development.md) · [Testing](testing.md) · [Optimization](optimization.md) · [AGENTS.md](../AGENTS.md)

---

## 1. Principles

* **Bottom-up**: build the low-level libraries with no business dependencies first, then assemble layer by layer; each layer depends only on completed layers below it.
* **Definition of done**: a phase is complete when its libraries pass their tests, including all ported test cases (or cases explicitly marked skip with a reason), see [Testing §2](testing.md#2-porting-test-cases).
* **Server first**: P7 to P12 complete the server, by comparing it with Jellyfin's server (its API controllers and providers); P13 and P14 bring plugins level with Jellyfin's and add DLNA; P15 to P20 add acquisition, what Seerr, Radarr, Sonarr and Prowlarr do beside Jellyfin ([Architecture §13](architecture.md#13-acquisition-libsacquire)); the clients follow in P21, whose foundation is built alongside P19 and P20 on the browsing and playback API already finished; P22 verifies playback end to end on real devices; P23 packages and publishes the releases.
* **Integration smoke tests**: starting from P1, the end of each phase adds an integration test in `apps/server/internal/smoke` that wires the completed libraries together. It is not an MVP; it only exposes interface drift early, reducing the bottom-up approach's risk of "discovering problems only at final integration".

---

## 2. Phase Overview

```mermaid
flowchart TD
    P0["P0 Engineering foundation<br/>Nx / go.work / buf / mise / CI / test media generation / testport"]
    P1["P1 Contracts, storage and plugin runtimes<br/>libs/proto, libs/core, libs/store, libs/plugin"]
    P2["P2 Pure computation libraries<br/>libs/naming, libs/subtitle, libs/metadata, libs/imaging"]
    P3["P3 Media pipeline<br/>libs/media: probe, keyframes, hwaccel, decision, planner, supervisor"]
    P4["P4 Scanning and first plugin<br/>libs/library, plugins/scraper-tmdb"]
    P5["P5 Streaming and API<br/>libs/streaming, Connect services"]
    P6["P6 Server assembly and distribution<br/>apps/server, single binary + jellyfin-ffmpeg, container images"]
    P7["P7 Browsing<br/>views, latest, next up, value lists, collections and playlists, collages"]
    P8["P8 Live events and sessions<br/>event stream, sessions across devices, remote control, SyncPlay, Quick Connect"]
    P9["P9 Storage and performance optimization<br/>device detection, anti-thrashing, quiet gate, prefetching, subtitle scoring, DV P7"]
    P10["P10 Metadata management<br/>editing, identification, images, NFO writing, more providers"]
    P11["P11 Administration and operations<br/>server settings, jobs, plugin hot plugging and catalog, backup, networking"]
    P12["P12 Media extras<br/>trickplay, chapter images, media segments, lyrics, fonts, normalization, offline downloads"]
    P13["P13 Plugin platform<br/>host API, events, HTTP routes, tasks, remote devices, more provider types"]
    P14["P14 DLNA<br/>plugins/dlna: media server, Play To, device profiles"]
    P15["P15 Acquisition foundation<br/>wanted items, display orders, series types, libs/release"]
    P16["P16 Acquisition data sources<br/>plugins/scraper-servarr, discovery in scraper-tmdb"]
    P17["P17 Indexers<br/>plugins/indexers, ReleaseService"]
    P18["P18 Movie acquisition<br/>libs/acquire, plugins/download-clients"]
    P19["P19 Series acquisition<br/>season packs, anime, daily series, scene mappings"]
    P20["P20 Discovery and requests<br/>DiscoverService, RequestService"]
    P21["P21 Clients and ecosystem<br/>apps/web, Apple, Android and desktop apps, libs/client-rust, Jellyfin shim decision"]
    P22["P22 Real-device acceptance<br/>end-to-end playback on real televisions and clients"]
    P23["P23 Packaging and release<br/>libs/proto and libs/plugin tags, server binaries and container images"]
    P24["P24 Storage I/O efficiency<br/>storage classes, container indexes, keyframe trickplay, subtitle caching"]
    P25["P25 Storage backends and rclone<br/>storage port, libs/rclone, rcd, offline downloads"]
    P26["P26 Subtitle acquisition<br/>libs/acquire/subtitles, plugins/subtitles, porting Bazarr"]
    P27["P27 AI gateway and subtitle translation<br/>plugins/ai, porting Lingarr"]
    P29["P29 Assistant<br/>libs/intent, AssistantService, plugins/speech, remote tools and memory"]
    P30["P30 Container dependencies<br/>libs/containers, engine detection, managed and external dependencies of plugins"]
    P31["P31 Proxies and challenge solving<br/>the server's proxies, CHALLENGE_SOLVER, plugins/solvers with FlareSolverr"]
    P32["P32 Metadata in several languages<br/>names and overviews per language fetched on demand, following clients' languages"]
    P33["P33 General foundation<br/>Studio and genre entities, people's aliases and merging, variants, import lists and follows, the blocklist, metadata review"]
    P34["P34 JAV library and metadata<br/>libs/jav, the plugin switch, adult isolation, plugins/scraper-jav, the review screen"]
    P35["P35 JAV acquisition and follows<br/>JAV in libs/acquire, indexer definitions, naming, list providers and discovery"]
    P36["P36 JAV clients<br/>browsing and playback on Apple, Android and TV, privacy blurring"]
    P37["P37 Chinese releases and metadata<br/>Chinese release names, title rules, selecting files of packs, library rules, Douban and Bangumi"]
    P38["P38 Music domain, scanning and core playback<br/>naming/release/metadata(CUE, lofty WASM), media/dsp, imaging/imgdsp, mirror MusicBrainz, plugins/lyrics, queues and play events"]
    P39["P39 Music discovery, Flows, scrobbling and acquisition<br/>music-discover, music-{youtube,netease,qq}, libs/acquire/music, music-sources, Flows and smart playlists"]
    P40["P40 Integrated music across all clients<br/>music core, AudioEngine (gapless/crossfade/EQ), main-app music views, Mini Player, CarPlay/Android Auto and TV full-screen lyrics"]
    P41["P41 Sonic intelligence, social and open ecosystem<br/>audio-analysis (purego ONNX MusiCNN), Music Jam, mavio.dev Blends, assistant music tools and OpenSubsonic"]
    P42["P42 Photos domain, modern formats, scanning and fast timeline<br/>libs/geodata, HEIC/AVIF/JXL/RAW WASM decoding, Live/Motion Photo pairing, columnar buckets, Memories and Web Photos space"]
    P43["P43 Photo uploads, incremental sync, family sharing and organization<br/>resumable uploads, storage templates, collaborative albums, partners, shared links, Locked folder, Trash, pHash dedup and delta sync"]
    P44["P44 Native photo apps, mobile auto-backup and TV photo cinema<br/>iOS/Android background auto-backup, merged local+cloud timeline, Free Up Space, macOS/Desktop and TV slideshow with Mavio Music"]
    P45["P45 Visual intelligence and assistant integration<br/>plugins/photo-analysis (purego ONNX faces/SigLIP2/OCR), quantized in-process vector index, optional GPU container and voice/AI tools"]
    P28["P28 Accounts<br/>mavio.dev and standalone modes, library access, managed users, user switching, Homes, friends, device-bound tokens; mavio.dev, relay, DNS and certificates"]

    P0 --> P1
    P1 --> P2
    P1 --> P3
    P2 --> P4
    P3 --> P5
    P4 --> P5
    P5 --> P6
    P6 --> P7
    P7 --> P8
    P8 --> P9
    P8 --> P10
    P8 --> P11
    P8 --> P12
    P9 --> P13
    P10 --> P13
    P10 --> P32
    P11 --> P13
    P12 --> P13
    P13 --> P14
    P14 --> P15
    P15 --> P16
    P15 --> P17
    P16 --> P18
    P17 --> P18
    P18 --> P19
    P19 --> P20
    P20 --> P21
    P14 --> P22
    P21 --> P22
    P22 --> P23
    P9 --> P24
    P12 --> P24
    P24 --> P25
    P18 --> P25
    P19 --> P26
    P24 --> P26
    P13 --> P27
    P26 --> P27
    P21 --> P28
    P21 --> P29
    P27 --> P29
    P13 --> P30
    P29 --> P30
    P17 --> P31
    P26 --> P31
    P30 --> P31
    P10 --> P33
    P18 --> P33
    P33 --> P34
    P31 --> P34
    P32 --> P34
    P34 --> P35
    P19 --> P35
    P34 --> P36
    P21 --> P36
    P19 --> P37
    P20 --> P37
    P31 --> P37
    P33 --> P37
    P12 --> P38
    P25 --> P38
    P33 --> P38
    P38 --> P39
    P18 --> P39
    P30 --> P39
    P38 --> P40
    P21 --> P40
    P39 --> P41
    P40 --> P41
    P28 --> P41
    P29 --> P41
    P25 --> P42
    P21 --> P42
    P42 --> P43
    P28 --> P43
    P43 --> P44
    P40 --> P44
    P43 --> P45
    P29 --> P45
    P30 --> P45
```

| Phase | Theme | Status |
| :--- | :--- | :--- |
| P0 | Engineering foundation | ✅ Done |
| P1 | Contracts, storage and plugin runtimes | ✅ Done |
| P2 | Pure computation libraries | ✅ Done |
| P3 | Media pipeline | ✅ Done |
| P4 | Scanning and first plugin | ✅ Done |
| P5 | Streaming and API | ✅ Done |
| P6 | Server assembly and distribution | In progress |
| P7 | Browsing | ✅ Done |
| P8 | Live events and sessions | ✅ Done |
| P9 | Storage and performance optimization | ✅ Done |
| P10 | Metadata management | ✅ Done |
| P11 | Administration and operations | ✅ Done |
| P12 | Media extras | ✅ Done |
| P13 | Plugin platform | ✅ Done |
| P14 | DLNA | ✅ Done |
| P15 | Acquisition foundation | ✅ Done |
| P16 | Acquisition data sources | In progress |
| P17 | Indexers | ✅ Done |
| P18 | Movie acquisition | ✅ Done |
| P19 | Series acquisition | ✅ Done |
| P20 | Discovery and requests | ✅ Done |
| P21 | Clients and ecosystem | In progress |
| P22 | Real-device acceptance | Not started |
| P23 | Packaging and release | ✅ Done |
| P24 | Storage I/O efficiency | ✅ Done |
| P25 | Storage backends and rclone | In progress |
| P26 | Subtitle acquisition | ✅ Done |
| P27 | AI gateway and subtitle translation | In progress |
| P28 | Accounts | In progress |
| P29 | Assistant | In progress |
| P30 | Container dependencies | In progress |
| P31 | Proxies and challenge solving | In progress |
| P32 | Metadata in several languages | In progress |
| P33 | General foundation | In progress |
| P34 | JAV library and metadata | In progress |
| P35 | JAV acquisition and follows | In progress |
| P36 | JAV clients | In progress |
| P37 | Chinese releases and metadata | ✅ Done |
| P38 | Music domain, scanning and core playback | Done |
| P39 | Music discovery, Flows, scrobbling and acquisition | Done |
| P40 | Integrated music across all clients | In progress (Web done; Apple/Android/Desktop deferred) |
| P41 | Sonic intelligence, social and open ecosystem | In progress (audio-analysis, sonic radio/bridge & OpenSubsonic done) |
| P42 | Photos domain, modern formats, scanning and fast timeline | Done |
| P43 | Photo uploads, incremental sync, family sharing and organization | Done |
| P44 | Native photo apps, mobile auto-backup and TV photo cinema | In progress |
| P45 | Visual intelligence and assistant integration | Done |

---

## 3. Phase Details

### P0 Engineering Foundation
**Scope**: repository skeleton, mise, Nx, go.work, buf, golangci-lint + depguard; CI matrix (linux amd64/arm64, macOS, Windows); `tools/fixtures`, `tools/testport`.

**Done when**: `nx affected` works; `tidy-check` (`GOWORK=off`) passes.

**Progress**:
- [x] Go module skeleton and `go.work`; Nx with the local plugin `tools/nx-go` (infers projects and the dependency graph)
- [x] Toolchain versions pinned with mise
- [x] buf and the first contract `mavio.system.v1.SystemService`; `apps/server` serves a Connect health check
- [x] golangci-lint and depguard dependency-direction rules
- [x] CI workflow: affected-project checks, generated-code check, `buf breaking`, multi-platform test matrix
- [x] `tools/fixtures`: test media generation
- [x] `tools/testport`: Jellyfin test case extraction

### P1 Contracts, Storage and Plugin Runtimes
**Scope**: first version of the `proto` contracts; `core` domain model; `store` (ent + Atlas + sqlc, both dialects) and the job queue; `plugin` with both runtimes and the handshake.

**Done when**: repository conformance tests pass on both SQLite and PostgreSQL; a crashing plugin does not affect the host and is restarted automatically.

**Progress**:
- [x] `libs/core`: domain model and repository ports ([Domain Model](domain.md))
- [x] `libs/proto`: first version of the contracts (library, user, system, plugin)
- [x] `libs/store`: SQLite and PostgreSQL implementation of the ports, including the job queue
- [x] `libs/plugin`: WASM and child-process runtimes
- [x] Smoke test `apps/server/internal/smoke`: a queued metadata refresh fetched from a plugin (both runtimes), stored with its credits and found by search

### P2 Pure Computation Libraries
**Scope**: `naming`, `subtitle`, `metadata` (NFO), `imaging`.

**Done when**: all corresponding ported cases pass.

**Progress**:
- [x] `libs/naming`: Jellyfin's naming rules for movies, episodes, seasons, series, stacks, versions, extras, music, audiobooks, books and external files; all ported cases pass or are skipped with a reason
- [x] `libs/subtitle`: SRT / SSA / ASS / WebVTT parsing, conversion to SRT / SSA / ASS / WebVTT / TTML / JSON, time-window filtering and character set detection
- [x] `libs/metadata`: NFO reading for movies, videos, music videos, series, seasons, episodes (including multi-episode files), albums and artists; provider IDs in URLs; movie NFO locations. Writing NFO files is left to the phase that saves metadata.
- [x] `libs/imaging`: Jellyfin's size rules, resizing with sharpening on downscale, image formats and SVG safety checks. WebP encoding and placeholders (blurhash / thumbhash) come with the image API in P5, collages with browsing in P7.
- [x] Smoke test `apps/server/internal/smoke`: an episode's files are named, read from NFO, stored with their credits and found again; its subtitle is converted to WebVTT and its poster resized

### P3 Media Pipeline
**Scope**: `probe`, `keyframes`, `hwaccel`, `decision`, `planner`, `supervisor`.

**Done when**: all ported StreamBuilder and EncodingHelper cases pass; real transcode smoke tests pass on the hardware available: the maintainers' own machines and the GitHub-hosted CI runners. Vendor paths without such hardware are covered by the ported argument-derivation cases only.

**Progress**:
- [x] `probe`: ffprobe output normalized as Jellyfin does, including Dolby Vision, HDR10+ and range types; all ported cases pass
- [x] `keyframes`: keyframe times from ffprobe packet flags
- [x] `hwaccel`: version checks, codec, filter and option listings, VideoToolbox trial encodes, VA-API driver checks
- [x] `decision`: StreamBuilder with `ClientCapabilities` in place of `DeviceProfile`, and stream selection; all 307 StreamBuilder cases pass
- [x] `planner`: filter graph IR, CMAF HLS and progressive commands; software and VideoToolbox strategies; all ported EncodingHelper cases pass
- [x] `supervisor`: lifecycle, idle reaping, throttling, progress, served segments
- [x] Smoke test `apps/server/internal/smoke`: an HDR10 HEVC file is probed, direct played by a capable client and transcoded to H.264 HLS from a seek position for a web client, under supervision
- [x] Real transcodes on the GitHub-hosted runners (CI job `media`, Linux and macOS)

### P4 Scanning and First Plugin
**Scope**: `library` scanner (full reconciliation, see [Architecture §9](architecture.md#9-library-scanning-and-change-detection-libslibrary)), resolver chain, job scheduling; `plugins/scraper-tmdb` (WASM).

**Done when**: ported library resolver cases pass; scan results are identical on both databases; reconciliation converges to the correct state for additions / deletions / renames / content changes / temporarily unavailable mount points.

**Progress**:
- [x] Resolver chain, one folder at a time: movies, shows, music, books, home videos and photos, extras, `.ignore` files; ported resolver cases pass
- [x] Scanner: scan generations, missing items kept and purged after a grace period, folders pruned by modification time and file ID, unreadable folders keep their items
- [x] Jobs: scans, probes and metadata refreshes on the job queue, with leases and scheduled scans
- [x] `plugins/scraper-tmdb`: movies, series, seasons and episodes from TMDB; ported `TmdbUtils` cases pass, missing-episode cases skipped until virtual episodes are in the domain model
- [x] Adapters in `apps/server`: metadata plugins as providers, ffprobe as prober
- [x] Smoke test `apps/server/internal/smoke`: a film and a shows library are scanned as jobs with a WASM plugin as provider; additions, deletions, renames, rewritten files and an unavailable library folder converge to the same state on SQLite and PostgreSQL

### P5 Streaming and API
**Scope**: `streaming` (CMAF HLS, on-demand segmenting, seeking, segment cache); Connect services (library, playback, user, system).

**Done when**: ported HLS cases pass; playback verified on real hls.js and AVFoundation clients. Media3 is verified in P21, with the Android client.

**Progress**:
- [x] `libs/streaming`: playlists of the whole media source, RFC 6381 codec strings, segments generated on demand with restarts on seek, segments of copied video joined from one file per group of pictures; ported HLS cases pass
- [x] Authentication: first administrator, sign-in per device with hashed access tokens, argon2id passwords, `mavio.auth.v1.AuthService`, bearer-token and request-validation interceptors
- [x] Playback: `mavio.playback.v1.PlaybackService` and media endpoints for direct play and HLS remuxes and transcodes, remembered and preferred streams, resume positions and played state; verified end to end with real ffmpeg
- [x] Subtitle delivery: text subtitles as converted files, from external files or extracted with ffmpeg, and as HLS renditions
- [x] Library, item and user Connect services; the server runs the library jobs
- [x] Image endpoint: local and provider artwork, resized with Jellyfin's size rules and cached
- [x] WebP encoding (`gen2brain/vpx`) negotiated with clients; blurhash / thumbhash placeholders computed in the library jobs
- [x] Playback verified with the development player on hls.js in Chromium: direct stream, transcodes, seeking with restarts, an HLS subtitle rendition in sync, progress and stop
- [x] Playback verified with the development player on Safari's native HLS, which is AVFoundation's: direct stream, transcodes, seeking with restarts, an HLS subtitle rendition in sync. HLS subtitle renditions are WebVTT segmented along the video without `X-TIMESTAMP-MAP`; if a player misplaces them, add one derived from the video's timestamps

### P6 Server Assembly and Distribution
**Scope**: `apps/server` assembly; `CGO_ENABLED=0` cross-compilation; container images bundling jellyfin-ffmpeg's portable build, the one `mise.toml` pins. Publishing them is part of P23.

**Done when**: end-to-end smoke test: scan → scrape → playback decision → HLS playback.

**Progress**:
- [x] Assembly in `apps/server/internal/server`, which `cmd/mavio` runs with its flags
- [x] Plugins started from the plugin folder (`--plugin-dir`); their configurations stored, validated against the manifest's schema and applied through `SystemService` without a restart; metadata plugins take part in library refreshes once ready
- [x] End-to-end test of the assembled server through its API with real ffmpeg and a WASM metadata plugin: an administrator configures the plugin, a library is scanned, its film scraped and played as an HLS direct stream
- [x] `CGO_ENABLED=0` cross-compilation to Linux, macOS and Windows on amd64 and arm64 (`server:dist`), checked in CI
- [x] Container images for linux/amd64 and linux/arm64 bundling jellyfin-ffmpeg's portable build, built and run in CI
- [x] A Compose deployment: the server with PostgreSQL and the first-party plugins' container dependencies, moved into from SQLite by a backup restored across databases (`mavio admin backup`, `--restore`)
- [x] No leftover processes ([Architecture §11](architecture.md)): process plugins stop at the end of their stdin, which the server holds; the server records itself and its children (plugins, rclone, ffmpeg) under `<home>/run`, ends a server still running in its home before it listens and the children one left behind before it starts anything; reconciliation stops the containers of plugins not running
- [ ] On Windows, the children in a Job Object with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, so that they end with the server even when they ignore their stdin, as `Pdeathsig` does on Linux

### P7 Browsing
**Scope**: what a client lists and opens.

- The user's library views; latest items per library; continue watching and next up for series
- Series, seasons and episodes; albums and artists
- Genres, studios, people and years with item counts, which `libs/store` already queries
- Collections and playlists: create, edit, reorder and delete; the domain model already has both
- Library and collection collages
- Display preferences per user and client, kept by the server so they follow the user across devices
- Inherited parental ratings

**Done when**: an end-to-end test through the API browses a scanned film and shows library through the views, latest items, next up and genres, builds a playlist, and does not show the episodes of a series rated above the user's limit.

**Progress**:
- [x] Inherited parental ratings: an unrated item takes its nearest rated ancestor's score, derived by the store on every write and backfilled for existing databases; rating filters and access checks use it
- [x] Rating scores: metadata refreshes map content ratings to scores with Jellyfin's rating systems (`metadata.RatingScore`, its ported cases pass); unrated is nil rather than zero, in items and in policies' maximum ratings
- [x] Genres, tags, studios, artists, years and people with item counts (`ItemService.ListValues`, `ListPeople`), limited to the items the user may access
- [x] Latest items (`ListLatestItems`) grouped into series, seasons and albums as in Jellyfin, and next up (`ListNextUp`) with specials in aired order; item responses name an episode's series and season and a track's album. Continue watching is `ListItems` with `resumable`, sorted by last played
- [x] Collections (`CollectionService`, administrators) and playlists (`PlaylistService`, each user their own, with entries that can repeat items and move) in curated libraries the server creates; their items listed through `ListItems` with them as parent
- [x] Display preferences per user, client and view (`DisplayPreferencesService`), with names and values the client chooses
- [x] Collages of libraries, collections and playlists (`/images/collages/{id}`, `imaging.Collage`), drawn without text
- [x] Scans refresh the metadata of new items without media (series, seasons, albums), which only media files' probes did before
- [x] End-to-end test of the assembled server through its API (`internal/server`, `TestBrowsing`): films and shows scanned with their NFO files and browsed through the views, latest items, next up and genres; a user limited to PG builds a playlist and sees no episode of a TV-14 series

### P8 Live Events and Sessions
**Scope**: what a client learns without asking, and what one device does to another.

- Events: a stream per signed-in device carrying library changes, played state and progress from the user's other devices, job progress and plugin states
- Sessions: what is playing on each device; remote control of one device from another (play, pause, seek, stop, messages)
- Synchronized playback (SyncPlay): groups sharing one play state, waiting for members that buffer
- Signing in a new device from a signed-in one (Quick Connect)

**Done when**: an end-to-end test through the API: a device receives a library change after a scan and another device's progress, and controls that device's playback; two devices in a SyncPlay group stay at the same position. Timing logic is tested with `testing/synctest`.

**Progress**:
- [x] Event streams (`EventService`): library changes, item states, sessions, commands, scans and plugins, each device getting what its user may see; the store is observed so that writes reach the streams once committed
- [x] Sessions (`SessionService`): devices online while streaming, what each plays, remote commands
- [x] Quick Connect (`AuthService`): a new device signed in by entering its code on a signed-in one
- [x] SyncPlay (`SyncPlayService`): groups of devices playing one queue at one position, waiting for buffering members, as in Jellyfin; timing tested with `testing/synctest`
- [x] End-to-end test of the assembled server through its API (`internal/server`, `TestLiveEvents`): a TV learns of the film a scan found and of a phone's playback and state, pauses the phone, and both are told to start a SyncPlay group at the same time and position

### P9 Storage and Performance Optimization
**Scope**: end-to-end I/O latency mitigation and speculative warming ([Optimization](optimization.md)); language/dialect-aware subtitle scoring; high-fidelity video pipeline enhancements; zero-fuzz release verification.

- Multi-dimensional storage medium and protocol identification: native detection of local SSDs, rotational HDDs, remote network shares (SMB/NFS), and cloud mounts across Linux, Windows, and macOS
- Anti-thrashing physical drive serialization (`VolumeLedger`): single-flight queues for rotational media, eliminating head contention during scans and probes
- Foreground streaming quiet gate (`QuietGate`): automatic yielding and throttling of background library scans and disk maintenance while client playback sessions are active
- In-progress write detection (`GrowthPolicy`): write-window and size-stability checks to avoid scanning partially downloaded or actively growing files
- Speculative index and metadata prefetching (`PrefetchHeadTail`): targeted warming of container headers and index atoms via `posix_fadvise` and sequential fallback
- Subtitle scoring and dialect normalization: language scoring matrix, Chinese variant normalization (Traditional/Simplified/regional dialects), and hearing-impaired downranking
- High-fidelity video pipeline adaptations: Dolby Vision Profile 7 EL extraction and fallback tone-mapping; black border detection (`cropdetect`)
- Security and release invariants: pinned dependency verification and fail-closed privacy checks

**Done when**: cross-platform unit and integration tests pass for storage detection, concurrency serialization, quiet gates, and prefetching on Linux, Windows, and macOS; rotational disks remain sequential during scans; playback startup cleanly interrupts background I/O; subtitle scoring correctly matches Chinese regional dialects.

**Progress**:
- [x] Multi-dimensional device and protocol identification: `libs/library/storage` with native Linux (`sysfs`/`st_dev`), macOS (`statfs`/`fsid`), and Windows (`GetDriveType`/`IOCTL_STORAGE_QUERY_PROPERTY`) implementations
- [x] Anti-thrashing volume serialization: `VolumeLedger`, one first-come-first-served slot per volume
- [x] Foreground streaming quiet gate: `QuietGate`, a quiet deadline that foreground activity extends and background reads wait out
- [x] In-progress write detection: `GrowthPolicy` leaves out files with download suffixes or modified within the write window and defers them; `Scanner.RunDeferred` rescans a library once its deferred files settle or go away
- [x] Speculative prefetch scheduler: `PrefetchHeadTail` with `posix_fadvise(WILLNEED)` on Linux and sequential chunk warming fallback
- [x] Integration of `libs/library/storage` into the scanner and probes: devices detected once per folder (`storage.Detector`); only drives with a seek penalty and remote or cloud volumes are serialized, the walker reading one folder at a time on them and each folder listing and probe holding the device; a probe of several versions on one disk no longer waits for itself
- [x] `QuietGate` and prefetching in playback: starting a playback and every media request extend the quiet window, as khuaplayer's foreground storage gate does, instead of holding background I/O for whole playbacks
- [x] Subtitle scoring and Chinese alias normalization: sidecar subtitle files attached to their videos by scans, with languages from their names (Chinese variants included) and ordered by the scoring model; playback selection matches preferred languages by the normalized aliases
- [x] Dolby Vision Profile 7: separate enhancement-layer tracks, recognized only from their configuration, are never chosen as the video; HDR10 clients get the Base Layer without Dolby Vision metadata
- [x] Black border cropping: borders found by sampling frames (`libs/media/borders`, job `media.borders`), kept on the video stream and cropped by the planner when it re-encodes
- [x] Pinned dependencies: jellyfin-ffmpeg's SHA-256 per platform in `mise.toml`, checked against the Dockerfile's by a test
- [x] Keeping volumes awake: uncached heartbeat reads (`VolumeHeartbeat`) by `storage.Keeper` for the volumes of playbacks in progress and of present users' continue-watching media (`internal/warming`), and a wake when a client opens an item
- [x] Resume latency: playback starts at the keyframe or segment start up to 5 seconds before the requested position (`StartPlaybackResponse.start_position`), HLS starts ffmpeg there when the playback starts, and the media around it is read ahead
- [x] Implementation index of every storage mechanism, with its departures from Jellyfin ([Optimization §1.9](optimization.md))

### P10 Metadata Management
**Scope**: correcting and completing what the library scans find.

- Edit an item and lock its fields; identify an item again against the providers; refresh one item
- List a provider's images; choose, upload and delete images
- Write NFO files and images next to the media (`libs/metadata` only reads NFO files today)
- Providers as plugins: music and books (MusicBrainz, TheAudioDB), more artwork (fanart.tv), subtitle downloads
- Movie collections created from the providers' collections

**Done when**: an end-to-end test through the API: an administrator identifies a misidentified film again and edits it, the locked fields survive a refresh, and the chosen poster is written next to the file and read back by a new scan.

**Progress**:
- [x] `MetadataService`: edit items with an update mask, locks included; refresh one item, optionally replacing its metadata; search the providers and identify an item again
- [x] Images: list the providers' images; choose one by URL or upload it; delete images with their files; chosen artwork beside the media or in the metadata folder (`--metadata-dir`)
- [x] Local metadata: `metadata.WriteNFO`, which `ParseNFO` reads back; libraries saving local metadata write NFO files and save provider images under Jellyfin's local image names
- [x] Provider plugins: `scraper-musicbrainz` (artists, albums, tracks, Cover Art Archive), `scraper-theaudiodb`, `scraper-openlibrary` (books and audiobooks), `scraper-fanart`; subtitle provider contract (`SubtitleProviderService`) with `subtitles-opensubtitles`, downloads saved beside the video
- [x] Automatic movie collections from the providers' collections (`AutoCollections`)
- [x] End-to-end test (`apps/server/internal/server/metadata_test.go`)

### P11 Administration and Operations
**Scope**: running a server without restarting it or editing its flags.

- Server settings stored in the database and set through `SystemService`, taking over from the command-line flags what an administrator changes at run time; first the transcoding settings (hardware acceleration chosen by the administrator, encoder presets, tone mapping, transcode folder)
- Browsing the server's folders to choose library paths
- Jobs: list the scheduled jobs with their last runs, run one now
- Plugin hot plugging: installing, upgrading and uninstalling plugins without restarting the server, as [Architecture §7.3](architecture.md#73-child-process-runtime) states. Today the plugin folder is read at startup only, and only configuration changes apply without a restart
- A plugin catalog to install and upgrade from; authentication and notification plugins, whose contracts (`AuthProvider`, `Notifier`) already exist, used by the server
- API keys for integrations, activity log, server logs, backup and restore, localization data (countries, languages, rating systems)
- Networking: HTTPS with configured certificates, a base URL behind reverse proxies, discovery of servers on the local network

**Done when**: an end-to-end test through the API: an administrator changes a transcoding setting and the next transcode uses it; a plugin is installed from a catalog, upgraded and uninstalled while the server keeps serving; a backup is restored into a new server.

**Progress**:
- [x] Server settings in the database, applied at once and rolled back when a part rejects them: transcoding (hardware acceleration, encoder preset and quality, tone mapping, deinterlacing, downmix, cropping, transcode folder), network, plugin catalogs
- [x] Folder browsing; tasks with their last and next runs, run now; the job queue; daily cleanup of finished jobs
- [x] Plugin hot plugging from catalogs: install, upgrade with rollback, uninstall; authentication and notification plugins used by the server
- [x] API keys; activity log sent to notification plugins; recent server logs
- [x] Backup and restore (`store.Dump` and `store.Restore` on both databases, artwork and plugins)
- [x] Localization data: countries, languages, rating systems; the ported Jellyfin localization cases pass, translations excepted
- [x] Networking: base URL, HTTPS with configured certificates, local discovery
- [x] End-to-end test (`apps/server/internal/server/admin_test.go`)
- [x] The load of the server's computer (CPU, memory, disks, network) sampled while administrators watch it, on Overview
- [ ] The load's GPU (its use and memory, as the hardware transcodes), temperatures and, for servers on laptops, battery: no portable way without CGO; vendors' tools (`nvidia-smi`) or per-platform readings to evaluate

### P12 Media Extras
**Scope**: media features beyond playing a stream.

- Trickplay thumbnail sheets ([Architecture §6.1](architecture.md#61-requirements-and-implementation)) and chapter images
- Media segments (intros, credits) from segment provider plugins
- Lyrics; attached fonts for ASS subtitles rendered by clients; audio normalization
- Progressive transcoding and offline downloads (§4)

**Done when**: tests with real ffmpeg produce trickplay sheets and chapter images, and a progressive transcode is downloaded and played; ported cases pass where Jellyfin has them.

**Progress**:
- [x] Trickplay sheets and chapter images (`libs/media/thumbnails`, jobs `media.trickplay` and `media.chapters`), cropped by the borders found, with a failure circuit breaker; served from the metadata folder
- [x] Media segments from segment provider plugins (`MediaSegmentProviderService`, job `media.segments`)
- [x] Lyrics (`metadata.ParseLyrics`; Jellyfin's ELRC case passes) through `ItemService.GetLyrics`; font attachments served to clients; loudness of tracks and albums (`media.loudness`) as normalization gains
- [x] Progressive remuxes and transcodes; downloads, the file itself or a progressive transcode
- [x] End-to-end test with real ffmpeg (`apps/server/internal/server/extras_test.go`)

### P13 Plugin Platform
**Scope**: what Jellyfin's plugins can do, apart from channels and live TV, for Mavio's plugins in both runtimes ([Plugins](plugins.md)): the host API with scopes and acting as users; events to consumers and every activity to notifiers; HTTP routes; tasks and a data folder; remote devices; image, lyrics, local metadata, saver, processor, resolver, intro, image generator, media source and password reset providers; external ID declarations; provider order per library.

**Done when**: the test plugin, built for both runtimes, exercises every capability through an assembled server in an end-to-end test; the contracts and SDK are documented.

**Progress**:
- [x] Host API: scopes, acting as users, transport for both runtimes
- [x] Data folder; tasks
- [x] Events: the event types of [Plugins §4](plugins.md#4-events), event consumers, notifiers
- [x] HTTP routes
- [x] Remote devices; acting as devices
- [x] Image, lyrics, local metadata, saver and processor providers; external IDs
- [x] Resolvers, intro providers, image generators, media source providers, password reset
- [x] Provider order per library
- [x] End-to-end test (`apps/server/internal/server/capabilities_test.go` with real ffmpeg, `plugins_test.go`), in both runtimes
- [x] Developing plugins ([Plugins §13](plugins.md#13-developing-plugins)): projects run in place by `--plugin-dev`, restarted when their folder changes and by `RestartPlugin`; `dev` targets rebuilding on source changes; each plugin's logs on its screen
- [ ] Debugging plugins under development (a debugger attached to a process plugin, launch configurations for editors): decided once Mavio's CLI exists

### P14 DLNA
**Scope**: `plugins/dlna`, a first-party process plugin ([Plugins §10](plugins.md#10-dlna-pluginsdlna)): media server (SSDP, ContentDirectory, ConnectionManager, media with DLNA headers), Play To (renderer discovery, AVTransport and RenderingControl), device profiles; built for every server platform, packaged for a catalog and bundled in the container image.

**Done when**: an end-to-end test with a simulated control point and renderer on the loopback interface discovers the server, browses a library, plays a file with range requests, and drives a renderer through play, pause, seek and stop with progress reported. Playback on a real television is verified in P22.

**Progress**:
- [x] SSDP and device description
- [x] ContentDirectory and ConnectionManager
- [x] Media with DLNA headers and device profiles
- [x] Play To
- [x] Builds, catalog packages and container image (seeded plugin folder)
- [x] End-to-end test (`apps/server/internal/server/dlna_test.go`)

### P15 Acquisition Foundation
**Scope**: what the server needs before it can want media it does not have ([Architecture §13](architecture.md#13-acquisition-libsacquire)).

- Wanted items: movies and episodes known from metadata but without files, kept apart from the missing items of §4.7 of the [Domain Model](domain.md); monitored state per movie, series, season and episode
- Series: TVDB ID, series type (standard, daily, anime) and display order, Jellyfin's `DisplayOrder` with TMDB episode groups
- `libs/release`: release title parsing (title, year, season and episode, absolute and daily numbers, quality, source, resolution, codecs, languages, edition, release group), with Radarr's and Sonarr's parser rules in their .NET syntax on `regexp2`
- `tools/testport` reads NUnit test cases, so that Radarr's and Sonarr's parser cases are ported as Jellyfin's are

**Done when**: the ported parser cases pass or are skipped with a reason; the missing-episode cases of `scraper-tmdb` skipped in P4 pass; a series' episodes are listed in its display order.

**Progress**:
- [x] Virtual and monitored items ([Domain Model §4.8](domain.md#48-virtual-items)); episode list providers (`EPISODE_LIST_PROVIDER`, [Plugins §8.12](plugins.md#812-acquisition-providers)); the missing-episode cases pass in `libs/library`
- [x] Series types, display orders and absolute numbers; `scraper-tmdb` numbers seasons and episodes by the series' TMDB episode group
- [x] `libs/release` with Radarr's and Sonarr's parser cases
- [x] `tools/testport` reads NUnit test cases
- [x] Monitoring a series or changing its display order refreshes it at once; end-to-end test (`apps/server/internal/server/episodes_test.go`)

### P16 Acquisition Data Sources
**Scope**: the metadata acquisition needs, without keys by default.

- `plugins/scraper-servarr` (WASM): Radarr's movie metadata and lists, Sonarr's SkyHook series and episodes in TVDB order, scene mappings, daily series, XEM
- `scraper-tmdb`: Radarr's TMDB read access token unless an administrator sets a key, and Mavio's own key when TMDB rejects the token; `DISCOVERY_PROVIDER` (trending, popular, upcoming, by genre, studio, network, keyword and watch provider, recommendations and similar titles); episode groups

**Done when**: with no key configured, a movie and a series are identified and refreshed, also when TMDB rejects Radarr's token, the series' wanted episodes are numbered as TVDB numbers them, and TMDB's episode metadata is attached to them by their TVDB IDs, also where TMDB numbers them otherwise.

**Progress**:
- [x] `scraper-tmdb` without a key: Radarr's token, Mavio's key once TMDB rejects it (built in from `MAVIO_TMDB_KEY`)
- [ ] Mavio's own TMDB API key registered and set as `MAVIO_TMDB_KEY` in release builds (needs the project's TMDB account)
- [x] `DISCOVERY_PROVIDER` in `scraper-tmdb`
- [x] `plugins/scraper-servarr`: Radarr's movie metadata and lists, SkyHook's series and episodes, scene mappings, daily series, XEM
- [x] End-to-end test (`apps/server/internal/server/sources_test.go`)

### P17 Indexers
**Scope**: `plugins/indexers`, a first-party process plugin porting Prowlarr: Newznab, Torznab, the Cardigann engine with the definitions of `indexers.prowlarr.com`, every site Prowlarr implements in code, categories and capabilities, rate limits and backoff, indexer proxies (HTTP, SOCKS, FlareSolverr; the server's proxies and challenge solvers since P31). The capability `INDEXER_PROVIDER`; `ReleaseService` searches the configured indexers and parses what they return with `libs/release`.

**Done when**: Prowlarr's ported cases pass; recorded responses of Newznab, Torznab, Cardigann definitions and the sites implemented in code are searched and parsed into releases through the assembled server.

**Progress**:
- [x] The `INDEXER_PROVIDER` contract (`mavio/plugin/v1/indexer.proto`) and its host client
- [x] Prowlarr's cases and recorded responses ported into `plugins/indexers/testdata`
- [x] Number, size and date parsing (`internal/parse`)
- [x] Categories, capabilities and search criteria (`internal/indexer`)
- [x] Newznab and Torznab (`internal/sites/newznab`, `internal/sites/torznab`)
  - [x] The age and size limits of searches (`minage`, `maxage`, `minsize`, `maxsize`): queries carry them, Newznab and Torznab send them, and the plugin drops releases outside them; the interactive `SearchReleases` takes them, as Prowlarr's searches do
  - [x] Capabilities kept across restarts in the plugin's data folder, read again only when the indexer's URL or API key changes or after a week
- [x] The Cardigann engine (`internal/sites/cardigann`): definitions read from a directory and its `Custom` directory, templates, filters, HTML, XML and JSON selectors, logins, searches and downloads
  - [x] Fetching and updating the definitions of `indexers.prowlarr.com`, which the plugin's wiring does
  - [ ] Captchas solved by hand: an image captcha fails automatic logins, as no UI shows it yet
  - [x] Cookies of the `cookie` setting replace those responses set, as Prowlarr's GetCookies does
- [x] The sites Prowlarr implements in code, but those it marks obsolete
  - [x] Gazelle (`internal/sites/gazelle`): AlphaRatio, BrokenStones, DesiGaane, DICMusic, GreatPosterWall, Secret Cinema; with an API key, Orpheus and Redacted
  - [x] AvistaZ (`internal/sites/avistaz`): AnimeZ, AvistaZ, CinemaZ, ExoticaZ, PrivateHD
  - [x] SpeedApp (`internal/sites/speedapp`): RetroFlix, SpeedApp.io
  - [x] BroadcasTheNet (`internal/sites/broadcasthenet`), with the API's 150 calls an hour as its definition's default limits
    - [x] The origin, source, container, codec and resolution of its releases, as Prowlarr's TorrentInfo keeps them
  - [x] FileList (`internal/sites/filelist`)
  - [x] HDBits (`internal/sites/hdbits`)
  - [x] PassThePopcorn (`internal/sites/passthepopcorn`)
  - [x] GazelleGames (`internal/sites/gazellegames`), asking for the passkey on testing or on the first download
    - [x] Its size limits (`sizesmall`, `sizeslarge`), sent from the queries' `minsize` and `maxsize`
  - [x] IPTorrents (`internal/sites/iptorrents`), scraping its pages with the cookie and User-Agent of a browser
  - [x] BitHDTV, HD-Torrents, ImmortalSeed, Libble, NorBits and PiXELHD (`internal/sites/<name>`), scraping their pages
  - [x] Headphones, Knaben, NzbIndex, RuTracker, TorrentPotato and TorrentsCSV (`internal/sites/<name>`)
    - [x] Downloaded NZBs checked before they are sent on, as Prowlarr's NzbValidationService does, for every Usenet indexer
    - [ ] RuTracker's login captcha, which fails automatic logins as no UI shows it yet
  - [x] BeyondHD, M-Team TP, MyAnonamouse, Nebulance, Shazbat and TorrentDay (`internal/sites/<name>`)
    - [x] MyAnonamouse's size limits (`tor[minSize]`, `tor[maxSize]`), sent from the queries' `minsize` and `maxsize`
    - [x] MyAnonamouse's cookies cleared before a test, as Prowlarr does
  - [x] PreToMe, RevolutionTT, SceneHD, SpeedCD, TorrentBytes, TorrentSyndikat, Uniotaku and XSpeeds (`internal/sites/<name>`)
  - [x] AnimeBytes, Anidex, Anidub, BakaBT, SubsPlease and Toloka.to (`internal/sites/<name>`)
    - [x] AnimeBytes' results kept for three minutes, as Prowlarr caches them
    - [x] Anidub's resolution, read from each torrent's quality block (Prowlarr reads it from the wrong element and finds none)
  - [x] The API tokens of AvistaZ and SpeedApp sites kept across restarts in the plugin's data folder, as Prowlarr keeps them in the settings
  - [x] The seeding settings of torrent indexers: the minimum seeders the decisions check, and the seed ratio, seed time and season pack seed time download clients are given with grabs, as Radarr's and Sonarr's SeedConfigProvider
- [x] Rate limits, backoff and indexer proxies (HTTP, SOCKS, FlareSolverr), replaced by the server's proxies and challenge solvers in P31
- [x] `ReleaseService` (`mavio/acquisition/v1/release.proto`, `apps/server/internal/releases`): lists the indexers of every ready provider; searches them for a movie, season or episode of the library tier by tier as Radarr's and Sonarr's FetchReleases do (the IDs each indexer takes, then its titles), or for text; parses the releases with `libs/release`
  - [x] Seasons of anime searched episode by episode, each aired episode by its absolute number, as Sonarr's SearchAnimeSeason
  - [x] Newznab's `title` parameter, sent with the raw titles to indexers taking it, as Sonarr does
  - [x] Scene titles and mappings (XEM) of series searched besides their titles, with P19
  - [x] Indexers and their capabilities kept by the server for an hour, until their plugin restarts or is configured again, so that searches need not list the indexers first
- [x] End-to-end test (`apps/server/internal/server/releases_test.go`): Newznab, Torznab, a Cardigann definition fetched as `indexers.prowlarr.com` serves them and NzbIndex, searched through the assembled server

### P18 Movie Acquisition
**Scope**: `libs/acquire` with its `movie` package, porting Radarr; `plugins/download-clients`, a first-party process plugin with every download client Radarr and Sonarr support.

- Quality definitions and profiles, a profile per monitored movie, series and season; custom formats, delay and release profiles
- Decisions: the specifications of Radarr's decision engine; ranking
- RSS sync and searches as jobs; the queue of tracked downloads; remote path mappings
- Import: completed downloads verified with ffprobe, hard linked or moved into the library under a naming template, a scan of their folder; upgrades until the cutoff, replaced files to a recycle folder, blocklist and a new search when a download fails
- History

**Done when**: an end-to-end test with a simulated indexer and download client on the loopback interface: a wanted movie is found, sent, tracked, imported and played, then upgraded by a better release; a failed download is blocklisted and replaced.

**Progress**:
- [x] The `DOWNLOAD_CLIENT_PROVIDER` contract (`mavio/plugin/v1/download_client.proto`) and its host client
- [x] `plugins/download-clients`: the download clients of Radarr and Sonarr, with their cases ported (`internal/clients/<name>`: Aria2, Torrent and Usenet Blackhole, Deluge, Download Station, Flood, Freebox, Hadouken, NZBGet, NzbVortex, Pneumatic, qBittorrent, rqbit, rTorrent, SABnzbd, Transmission, uTorrent, Vuze)
  - [x] Seed limits given with grabs kept in the plugin's data folder (`seeds.json`) across restarts, as Radarr keeps its seed configuration
  - [x] Download client tags (`tags`), so that a movie or series only uses the clients that share one of its tags, else those without tags
  - [x] Flood's additional tags (title slug, quality, languages, release group, year, indexer, studio or network, collection), from the details grabs carry
  - [x] Sonarr's refusal of full seasons by Pneumatic, which grabs tell
  - [x] Torrents whose hash the release did not give refused when their hash is blocklisted, for indexers set to reject them and releases not from an interactive search, as Radarr's TorrentClientBase.EnsureReleaseIsNotBlocklisted; the hash the client learnt is recorded with the grab
  - [x] Helpers the clients share instead of each keeping its own: remote path joining, .NET version parsing, JSON-RPC and XML-RPC, URL base validation, a free-form tag field, "release rejected" and "release blocked" errors, warnings from tests, NZB validity checks, a configurable history limit (`history_limit`), IDs kept in the case clients give them, and `::1` counted as localhost
- [x] `libs/acquire`: qualities and their definitions, quality profiles, custom formats, delay profiles, release profiles
- [x] Decisions: the specifications of Radarr's decision engine and its ranking, with its cases ported (`libs/acquire`)
  - [x] Indexers found by name when their ID finds none, as Radarr's AggregateLanguages
  - [x] Unknown and any languages kept apart (`release.Any`), as Radarr's Language.Unknown and Language.Any: profiles wanting any language accept every release, those wanting Unknown only releases of an unknown language
  - [x] Tags of indexers, which the indexer tag specification checks
- [x] Domain and storage: profiles, custom formats, the queue of tracked downloads, history, the blocklist, remote path mappings, naming (`libs/core/acquisition.go`, `libs/store`)
  - [x] The format scores of quality profiles checked against the custom formats that exist, as Radarr's QualityProfileController: no score of a missing format or two of one, a minimum score that can be reached; deleting the last format resets the profiles' format scores, as Radarr's QualityProfileService
  - [x] The default quality profiles of movies, as Radarr's, and of series, as Sonarr's (Any, SD, HD-720p, HD-1080p, Ultra-HD, HD - 720p/1080p), added at start when there are none of the kind (`Runtime.AddDefaultProfiles`)
- [x] Adding a wanted movie to a library by its TMDB ID, with a quality profile and minimum availability (`WantedService`, `apps/server/internal/acquisition`)
  - [x] Digital and physical release dates of movies (from TMDB's release dates, or Radarr's metadata), which minimum availability uses as Radarr's Movie.IsAvailable; a movie without them is released 90 days after its premiere
  - [x] The original language of movies, which profiles wanting "Original" take and releases without languages are in; profiles accept any language for movies whose original language is unknown
  - [x] A movie whose identification fails is kept under its placeholder name ("TMDB <id>") and refreshed by the daily refresh of wanted movies, which refreshes those due for it as Radarr's RefreshMovieService and ShouldRefreshMovie: never refreshed, refreshed more than 180 days ago, or at least 12 hours ago and not yet released or physically released in the last 30 days
- [x] Movie searches and RSS sync as jobs; grabs through `DownloadService`; decisions in `SearchReleases`
  - [x] Releases matched to movies by their alternative titles, translations and secondary years, as Radarr's MovieService.FindByTitle and TryGetMovieBySearchCriteria
  - [x] Tags, required flags, minimum seeders and MULTi languages of indexers, which the indexer plugin reports from its configuration
  - [x] Download client tags and round robin among the clients of the first priority, as Radarr's DownloadClientProvider.GetDownloadClient
  - [x] An indexer's own download client (`download_client_id`), which its releases are always sent to, as Radarr's IndexerDefinition.DownloadClientId; a release whose indexer's client is missing waits pending
  - [x] When every client of a protocol is left out after failing, a grab still tries one, as Radarr's DownloadClientProvider; only releases kept pending until a client is back wait for one
  - [x] Failed releases grabbed from an interactive search searched for again only with `AutoRedownloadFailedFromInteractiveSearch`, as Radarr's RedownloadFailedDownloadService
  - [x] An RSS sync asked for while another is running runs again after it, rather than being dropped (one asked for while another is pending is answered by that one): the job queue deduplicates only pending jobs and never leases two jobs of one unique key at once
- [x] The queue: tracked downloads polled from the clients
  - [x] The downloads of a client that fails to answer, or is left out after failing, keep their last state rather than being flagged
- [x] Import, upgrades and the recycle folder
  - [x] Qualities of imported files aggregated from their names, their download folder's, the release's and their media info, whose video size decides the resolution, as Radarr's AggregateQuality; the MediaInfo tokens of file names written from the file read at import
  - [x] Subtitles imported with a movie named by their language, tags and copy number, matched by the video's name, the movie's title and year, or taken when the video is the download's only one, as Radarr's SubtitleService; the extras of a file an upgrade replaces recycled with it
    - [x] Extra files tracked in the database (`core.ExtraFile`, `extra_files`), as Radarr's and Sonarr's SubtitleFile and OtherExtraFile tables, for movies and episodes: imports record them with their language and tags, and upgrades recycle those recorded rather than those found by name beside the old file
  - [x] Manual import of the files of a tracked movie download (`ListManualImport`, `ManualImport` of `DownloadService`): its video files listed with the quality an import gives them and the rejections, and the chosen one imported with the chosen quality whatever they are, as Radarr's ManualImportService
    - [x] Manual import of folders and files that are not tracked downloads, their files matched to wanted movies by name or rejected as "Unknown Movie", of files for another movie than the download's, and with chosen languages, release group and import mode (move or copy), as Radarr's ManualImportService and ImportMode
  - [x] Free space checked on the volume of the movie folder an import writes to, or of its nearest existing parent, rather than the library folder, as Radarr's FreeSpaceSpecification
  - [x] Download folders an import moved the movie out of deleted when only samples and small RAR files are left, as Radarr's DownloadedMovieImportService.ShouldDeleteFolder; folders of libraries and remote path mappings are kept
  - [x] A scan of the folder a movie was imported to only (`library.scan_folder`), rather than of its library
- [x] Failed downloads: the blocklist and a new search
- [x] The acquisition jobs (RSS sync, the queue check, the recycle bin cleanup) listed and run on demand among the tasks of `TaskService`
- [x] End-to-end test (`apps/server/internal/server/acquisition_test.go`): a Newznab indexer and SABnzbd simulated on the loopback interface, through the indexer and download client plugins; a wanted movie is searched, grabbed, tracked, imported under Radarr's naming and played, upgraded by a release found by RSS sync with the old file in the recycle bin, and a failed download is blocklisted and replaced by a new search
  - [x] A torrent client (`torrent_acquisition_test.go`): a Torznab indexer and qBittorrent simulated on the loopback interface; the magnet link sent with the indexer's seeding limits, the seeding download imported by a hard link and an upgrade, with hard links off, by a copy, and a torrent removed with its files once paused at its limits
  - [x] Remote path mappings in the end-to-end test: qBittorrent's folders of another machine mapped to the server's

### P19 Series Acquisition
**Scope**: `libs/acquire/series`, porting Sonarr: episode, season and series searches, season packs, multi-episode files, anime with absolute numbers, daily series by air date, scene mappings and XEM, monitoring of new seasons and episodes.

**Done when**: the end-to-end test of P18 for a series: wanted episodes are found singly and as a season pack, an anime and a daily series are matched through their numbering, and each episode becomes playable once imported.

**Progress**:
- [x] Decisions: the specifications of Sonarr's decision engine and its ranking, with its cases ported (`libs/acquire/series`)
  - [x] Indexers found by name when their ID finds none, as Sonarr's AggregateLanguages
- [x] Episode file names, series and season folders named as Sonarr names them (`libs/acquire/organize`)
- [x] Wanted series and episodes: series added by TVDB ID, with a quality profile, monitoring of new seasons and episodes (`WantedService.AddSeries`, `apps/server/internal/acquisition`)
  - [x] Seasons and episodes scans find on disk monitored as Sonarr's GetMonitoredStatus: an episode as its season, but not an episode 0 outside season 1; a season as the series' new seasons, but not the specials
  - [x] Sonarr's `AutoUnmonitorPreviouslyDownloadedEpisodes`: episodes of wanted series whose files a scan finds missing are unmonitored, and RSS syncs skip them until then
  - [x] Each episode's own last search time (`EpisodeState.LastSearchedAt`), set when an indexer was searched for it and ordering the bulk searches of missing episodes
- [x] Episode, season and series searches and RSS sync as jobs; releases matched to episodes through scene mappings, XEM, absolute numbers and air dates (`libs/acquire/series`, job `acquisition.episode_search`, scene mappings refreshed by `acquisition.scene_mappings`)
  - [x] Scene numbering kept on episodes (`EpisodeState`), extrapolated and marked unverified as Sonarr's `XemService` does, refreshed when a series is added and with the scene mappings
  - [x] Anime searched by season and episode, and anime season packs by season, of indexers set to (`anime_standard_format_search`, Sonarr's `AnimeStandardFormatSearch`); scene mappings searched by both IDs and title
  - [x] Interactive searches of a whole series: each season but the specials searched as Sonarr's series search does, anime episode by episode, and the releases decided on as by RSS
  - [x] The series and movie engines log with the server's logger rather than the default one
- [x] Import of episodes, season packs and multi-episode files; upgrades
  - [x] Series naming settings: whether episodes are renamed, the episode file formats, the series, season and specials folder formats and the multi-episode style, with Sonarr's defaults when empty
  - [x] Sonarr's import specifications for episode titles (with the `EpisodeTitleRequired` setting), unpacking, unverified scene numbering, absolute numbers and matching folders, and its scene name calculation
    - [x] The download client working folders as a setting (`DownloadClientWorkingFolders`), with Sonarr's default `_UNPACK_|_FAILED_`
  - [x] The qualities of episode files aggregated as Sonarr's AggregateQuality: from the names of the file, the download's folder, the download and the grabbed release, and the frame size of the file's video
    - [x] The source the title tag of a file's container tells, as Sonarr's AugmentQualityFromMediaInfo reads it: probes keep that tag apart from those of the streams (`ContainerTitle`), which movie imports read too, as Radarr's
  - [x] Episode imports as movie imports where Sonarr behaves as Radarr: free space checked for each file on the volume of the series folder, as Sonarr's FreeSpaceSpecification; subtitles named by their language, tags and copy number and matched by the video's name or the season and episodes theirs hold, as Sonarr's SubtitleService; the extras of replaced files recycled; download folders emptied by moves deleted, as Sonarr's ShouldDeleteFolder; a scan of the series folder only
  - [x] The history of the episodes a multi-episode file covers kept by the file's item, on import and on scans
- [x] End-to-end test (`apps/server/internal/server/series_acquisition_test.go`): a season pack and a single episode of a standard series, an anime release named by a scene mapping title and an absolute number, and a daily series' release named by air date are found, imported under Sonarr's naming and played
  - [x] RSS syncs of series, multi-episode files and upgrades of episodes in the end-to-end test (`series_flows_test.go`): a release of two episodes grabbed by an RSS sync and imported as one file, upgraded by another
  - [x] XEM's scene numbering in the end-to-end test (`series_flows_test.go`): the indexer searched by the scene's numbers, and the release named by them imported as TVDB numbers the episode
  - [x] Failed episode downloads, the blocklist and the searches replacing them in the end-to-end test (`series_flows_test.go`)
  - [x] `RunTask` answers with the queued job when it does not queue another

### P20 Discovery and Requests
**Scope**: porting Seerr. `DiscoverService` lists what the discovery providers offer, marked as available, wanted or requested; `RequestService`: requests of movies and seasons, approval by administrators or automatic, quotas per user, users' limits on ratings applied to what they may request, notifications of the requester; reporting problems with an item.

**Done when**: an end-to-end test: a user limited to PG finds a film and a series through discovery, cannot request one rated above the limit, requests the others; an administrator approves; they are acquired and the user is notified that they are available.

**Progress**:
- [x] Domain and storage: requests with their seasons, issues and their comments, users' request permissions and quotas, the server's request settings (`libs/core/request.go`, `libs/store`)
- [x] `DiscoverService`: the catalogs of the discovery providers, their titles marked as available, wanted or requested, and the user's rating limit applied (`apps/server/internal/requests`)
  - [x] Text search in discovery (`DiscoverService.SearchTitles`), through the `SearchTitles` of discovery providers; scraper-tmdb searches as Seerr does, with its `tmdb:`, `imdb:`, `tvdb:` and `year:` prefixes
  - [x] Totals of pages that leave titles out: `hidden_results` counts the titles left out of a page, `total_results` is the provider's total less them, exact on a single page and otherwise an upper bound
  - [x] Unrated titles kept by certification filters unless the user's policy blocks them: certifications go to the provider only when the caller asks for some or blocks unrated titles; otherwise the server rates the titles itself
  - [x] Details of a title with the status of each of its seasons (`DiscoverService.GetTitle`), as Seerr's movie and series details
- [x] `RequestService`: requests of movies and seasons checked as Seerr checks them (permissions, rating limit, quotas, duplicates), approved automatically or by an administrator, acquired through `WantedService`, completed when their items become available (`requests.availability`)
  - [x] A quality profile and library of their own for anime requested (`RequestSettings.AnimeQualityProfileID`, `AnimeLibraryID`), added as anime series, as Seerr's anime settings
  - [x] Seerr's blocklisted and deleted statuses of titles: the blocklist (`BlockTitle`, `UnblockTitle`, `ListBlockedTitles`, `core.BlockedTitle`) refuses requests of its titles; a title whose completed request's files are gone is deleted and may be requested again
    - [x] Seerr's blocklisted tags, blocklisting the titles of keywords automatically (`BlocklistedTags`, `BlocklistedTagsLimit`, the weekly `requests.blocklisted_tags` job, titles tagged with `BlockedTitle.Tags`), and blocklisting a collection (`BlockCollection`, `UnblockCollection`, through collection catalogs of discovery providers, which `scraper-tmdb` gives)
  - [x] The country and language of a server-wide metadata setting (`ServerSettings.Metadata`) for ratings and names, rather than the destination library's
  - [x] The availability job listed among the tasks (`TaskService`, "Sync request availability")
- [x] `IssueService`: problems with an item reported, commented on, resolved and reopened
- [x] Notifications: activities of the user concerned, read through `ActivityService.ListMyActivities` and delivered by notifier plugins
  - [x] An event pushed to the sessions of the user concerned, and of administrators for the requests and issues awaiting them (`NotificationReceived`)
- [x] End-to-end test (`apps/server/internal/server/requests_test.go`): a user limited to PG discovers a film and a series through scraper-tmdb, is refused an R-rated film, requests the others; an administrator approves; they are grabbed, imported and played, and the user is notified that they are available; an issue the user reports is resolved
  - [x] Declined requests, exhausted quotas and retried failed requests in the end-to-end test (`request_flows_test.go`)
  - [x] Changed seasons of pending requests and requests of every season in the end-to-end test (`request_flows_test.go`)
  - [x] Unrated titles hidden from users whose policy blocks them in the end-to-end test (`request_flows_test.go`): left out of catalogs, refused by `GetTitle` and requests, and asked of TMDB by certification

### P21 Clients and Ecosystem
**Scope**: the [clients](clients.md), built on the finished server API: the web UI embedded in the server (`apps/web`, served at `/`), the Apple apps for iPhone and iPad, Apple TV and the Mac (`apps/ios`, `apps/tvos`, `apps/macos`), the Android apps for phones and tablets and for Android TV (`apps/android`, `apps/android-tv`), the desktop app on MyGo for macOS, Windows and Linux (`apps/desktop`), and the libraries they share (`libs/client-ts`, `libs/client-rust`, `libs/apple`, `libs/android`, `libs/design`); the decision on a Jellyfin API compatibility shim ([evaluation](jellyfin-compat.md)). Its foundation does not wait for P20: the toolchains and build targets, the TypeScript and Rust code generated from `libs/proto`, `libs/design`, the prototypes the open items of §4 name for clients, and the skeletons of the apps and libraries. Only the discovery and request screens wait for P20. The foundation ends with a slice of every app, which proves the shared core, the design system and the platform's players together before any client is completed: it signs in to two servers, shows the merged Home, opens an item's details, and plays a source directly and one the server sends as HLS, its progress reported and resumed. The web UI and the iPhone and iPad app went past their slices. Which client is completed first is then chosen; the others follow it.

**Done when**: every client signs in to two servers at once and shows one Home merging their hubs, with a title both servers have shown once; browses a library, searches both servers, opens an item and plays it — direct play, and a transcode where the client needs one — with audio and subtitle selection, its progress reported and resumed on another client; requests a title from Trending, which is approved, acquired and then shown as available; the native apps start offline on cached content, and those with downloads play a downloaded item offline. Each client's screens pass their snapshot tests, and `libs/design/parity.md` has no feature left planned.

**Progress**:
- [x] Toolchains and build targets: Rust in `libs/client-rust` with `tools/nx-cargo`; Go, Node.js and pnpm updated
- [x] TypeScript and Rust generated from `libs/proto` (`@mavio/proto`, `mavio-api`)
- [x] `libs/design`: tokens, icons, strings, component specifications and the feature parity table, compiled for every client
- [x] Server: `HubService` with the hubs of Home and of the library tabs (`apps/server/internal/hub`), chosen per library by `Library.Hubs`
  - [x] The user's Home layout, pinned libraries in their order and hidden hubs, typed in `User.Home` and set with `UpdateHomeLayout`
  - [ ] The web UI's editing of the Home layout: pinning and ordering libraries, hiding hubs
  - [ ] A hub of the collections an administrator promoted to Home
  - [ ] Several seeds per seeded hub kind, as Plex shows several Because You Watched rows
- [x] Server: `ItemService.ListSimilarItems`, scored by `ItemQuery.SimilarTo` (`libs/store/items.go`)
  - [ ] The discovery providers' similar titles that the libraries have, after the local ones, as Jellyfin's remote similar items providers add them
- [x] Server: an item's extras by `ListItems` with `owner_id` (`ItemQuery.OwnerID`), shown on its details with its trailer among the actions
- [x] Web details as rich as Seerr's: extras, the collection's banner, the discovery providers' recommendations, ratings, keywords, more crew and genres, keywords and studios opening the library's items of them
  - [x] Seerr's facts: original language and digital and physical release dates from the items, networks as a series' studios, and budget and revenue, a series' next air date and the streaming services in the server's country from the metadata providers through `GetTitle`, also on a discovered title
  - [x] A page of the whole cast and crew, as Seerr's View Full Crew, opened from the cast
  - [x] A discovered title as rich as an item's details, in the client's language: cast and crew with their page, trailer, collection, tagline, keywords and crew facts; an item without a trailer among its extras opens its trailer on the web
  - [x] A discovered series' seasons expanding to their episodes (`DiscoverService.GetSeason`), as Seerr's, episode lists kept for six hours
  - [x] A person's page as Seerr's (`DiscoverService.GetPerson`, the discovery providers' `GetPerson`), opened from the cast and crew of a discovered title
  - [x] A collection's page as Seerr's (`DiscoverService.GetCollection`, the discovery providers' `GetCollection`): requesting its movies, and blocklisting them for administrators
  - [x] A title's administration as Seerr's: approving and declining its pending requests in place, its download progress by its status, a Manage panel of its requests, downloads, open issues and the blocklist, and reporting an issue with what the library has
  - [x] A discovered title laid out as Seerr's page: overview and leading crew beside the collection, TMDB score and facts, genres, keywords, languages, studios and networks opening the popular titles of them (`CatalogFilters.networks`)
  - [x] Rotten Tomatoes and IMDb ratings beside the TMDB score of a discovered title, as Seerr's (`DiscoverService.GetRatings`, the `RATINGS_PROVIDER` capability, `plugins/ratings`)
- [x] Server: cross-origin requests on every route (`apps/server/internal/httpserver/cors.go`)
- [x] Server: the server's ID, name and version in `AuthService.GetAuthInfo` and the discovery reply, by which clients recognize a server at any address
- [x] Server: `ListItems` by external IDs (`ItemQuery.ExternalIDs`), by which clients find a title's versions on their other servers
- [x] Server: the caller's user data on the items listed for them (`Item.user_data`), the progress, played marks and last activity by which clients draw items and merge Continue Watching across servers
- [ ] Prototypes:
  - [x] Rust on tvOS: on `nightly-2026-10-10` with `-Zbuild-std`, `mavio-api` and its `events` example build for `aarch64-apple-tvos` and `aarch64-apple-tvos-sim`, the example runs in the tvOS simulator, and TLS (rustls with aws-lc-rs) builds
  - [x] connect-rust streams with `EventService`: `libs/client-rust/api/examples/events.rs` signs in and prints the device's events, on macOS and in the tvOS simulator
  - [x] AetherEngine 7.34.0 on macOS, iOS and tvOS: on the Mac an HDR10 Matroska source plays on AVPlayer through the engine's remux, decoded by VideoToolbox, and raises the display's EDR headroom; Picture in Picture starts on its `AVPlayerLayer` and, for VP9, AV1 and MPEG-2 on its software path, on its `AVSampleBufferDisplayLayer`; an ASS track arrives as raw event lines with its script header. The iPad and Apple TV simulators play the same sources on the software path, and the iPad one enters Picture in Picture on the sample buffer display layer when the app goes to the background
    - [ ] On the user's devices: the picture inside Picture in Picture on an iPad (checked on an iPhone), HDR10 and display criteria on an Apple TV, and a Dolby Vision source
  - [x] AetherEngine 7.39.0 from the branch `v7.39.0-mavio` of the fork `mavioai/AetherEngine`: libdovi linked into the core, which exports its C API to the engine's header-only `Dovi` module, so the apps link one Rust standard library; `MavioPlayer`'s tests and the iPhone app link with no LibDovi
    - [ ] TrueHD Atmos object audio (the trait `TrueHDObjectAudio`), with LibTrueHD's `truehd-atmos-ffi` linked into the core the same way from the fork `mavioai/LibTrueHD`, once its patent licensing is settled
  - [x] MyGo's video element on macOS: `Window.NewVideoView` and `ui.NativeVideo` on the branch `v0.10.0-mavio` of MyGo's fork `mavioai/mygo`, with MyGo's unit and end-to-end tests; libmpv for macOS from mavio-deps (`mpv-macos-0.41.0.g88eb9f2-1`) with Mavio's patch embedding it in the view `wid` names. A prototype loading libmpv with purego plays SDR H.264 and HDR10 HEVC in a MyGo window, decoded by VideoToolbox with `gpu-next` on MoltenVK, the HDR10 one output as PQ, and MyGo's controls over the video take the clicks; mpv opens no window of its own
    - [ ] Resizing the window and moving it to another screen during playback, and HDR10 on an HDR display
    - [ ] The video element contributed to MyGo upstream, and the mpv patch offered to mpv, so that the fork and the patch can go
  - [ ] MyGo's video element on Windows with HDR10, when a Windows machine is available, before the desktop app ships there
  - [x] The core on Android: in an instrumented test of `libs/android/core` (`ClientTest`, given the server and account as runner arguments), the Kotlin binding signs in, goes online on the event stream, receives events and delivers Home, in an Android 17 emulator with 16 KB pages, the 64-bit libraries being 16 KB aligned. Reaching a server on the local network needs the runtime permission `ACCESS_LOCAL_NETWORK`
  - [x] Media3 playing the server's fMP4 HLS: Media3 1.11.1 rejects the negative `tfdt` that audio starting before zero was written with, so the server now shifts such audio to zero. In an instrumented test of `libs/android/player` (`HlsTest`, given a playback's master playlist as a runner argument), ExoPlayer plays a remux with transcoded AAC audio across segments, seeks to where the server restarts the transcode and plays to the end. Media3 refuses cleartext HTTP unless the app allows it
  - [x] Media3's FFmpeg decoder extension, which has no published artifact for the current Media3: `android-lib:ffmpeg` builds FFmpeg's audio decoders as LGPL and links Media3's JNI layer with them, at the Media3 version of the version catalog, in about four minutes (cached in CI). In an instrumented test of `libs/android/player` (`FfmpegAudioTest`, given files as a runner argument), ExoPlayer decodes DTS and TrueHD with it on the emulator
  - [x] libmpv on Android: built from source with mpv-android's build scripts and JNI layer at pinned versions (`android-lib:mpv`, about an hour for the three ABIs, cached in CI), FFmpeg and mpv as GPL-3.0. In an instrumented test of `libs/android/player` (`MpvPlayerTest`, given a Matroska file as a runner argument), `MpvPlayer`, a Media3 `SimpleBasePlayer`, renders into a `SurfaceView` with OpenGL ES and, behind a `MediaSession`, the controller starts it at an offset, sees it ready and playing, pauses, seeks and reaches the end; releasing it is safe. On the emulator MediaCodec stalls libmpv, so the test decodes in software
    - [ ] On the user's devices: MediaCodec decoding (`mediacodec`, with `mediacodec-copy` as the fallback) and styled ASS subtitles drawn over the picture
    - [ ] HTTPS sources: libmpv's TLS (mbedtls) needs a CA file, as mpv-android ships one (`tls-ca-file`)
  - [x] libass on Apple platforms: `apple:ass` builds libass 0.17.5 with FreeType, FriBidi and HarfBuzz as a static XCFramework for macOS, iOS and tvOS and their simulators, with Core Text as the font provider, in about four minutes (cached in CI); the apps link it. `ASSRenderer` in `MavioPlayer` takes the script header, fonts as memory fonts and the event lines of AetherEngine's cues, and renders a frame's subtitles into a `CGImage`; its tests render an event in its style and the lines of a cue on the Mac
  - [x] The Go binding on macOS: `mavio-capi` exports the C ABI (`mavio_open`, `mavio_call`, `mavio_close`) with the messages of `mavio.capi.v1` for opening the core, its version, probing, signing in, the event streams and the servers, and the Go module `libs/client-rust/capi` loads it with purego without cgo. Its tests (`capi:test`, `CGO_ENABLED=0`) receive answers and errors through the one callback on the core's threads, 200 calls at once among them, and, given a server and account in the environment, sign in, receive the token to keep and follow the event stream to Connected
    - [ ] Linux and Windows: the same tests on their runners (`syscall` on Windows), unverified until CI runs them
  - [x] Snapshot testing on every platform: the screens and their fixed data in `libs/design/snapshots/screens.json`; Playwright 1.63 on the web with the browser in its container image, drawing sign-in and Home at the phone, tablet and desktop sizes; swift-snapshot-testing 1.19 on the iOS simulator, drawing Home with `MavioUI` on the iPhone and iPad; Roborazzi 1.76 with Robolectric 4.17 on the JVM, drawing the wordmark on a phone and a TV; `design:gallery` placing them side by side, and the CI jobs comparing them
    - [ ] The desktop app's snapshot tests with MyGo's tester, with its skeleton
    - [ ] The snapshot tests back in CI's runs on pushes and pull requests, once the clients' UI settles and the references are recorded; until then the Snapshots workflow runs them by hand
    - [ ] The Android apps' screens, with their slice
    - [ ] References recorded again on the CI runners if their drawing differs from the Mac's (the Android tests run on linux amd64)
- [ ] Skeletons of the apps and libraries
  - [x] `libs/client-rust`: `mavio-core`, and `mavio-uniffi`, whose `uniffi-bindgen` generates the Swift module `MavioCore` and the Kotlin package `dev.mavio.core`; the C ABI and its messages (`capi`, `proto`) with the calls of the Go binding prototype; the rest comes with the desktop app, their only user
  - [x] Web: `apps/web` (React, Vite, TanStack Router and Query, Tailwind CSS on the design tokens) and `libs/client-ts`; the server embeds the build (`apps/server/internal/webui`) and serves it at `/`, its container image building it first
  - [x] Apple: `libs/apple` (`MavioKit` over the core's XCFramework, `MavioPlayer` with AetherEngine, `MavioUI` over `MavioDesign`, the Swift package of `libs/design`) and the apps `apps/ios`, `apps/tvos` and `apps/macos`, each showing the core's version on the simulator and the Mac
  - [x] Android: `libs/android` (`core` with the core's Kotlin API and libraries, `player` with Media3, `ui` with the design tokens, icons and strings) and the apps `apps/android` and `apps/android-tv`, which build and pass Android lint
  - [ ] Desktop: `apps/desktop` with the core's C ABI (`capi`, `proto`), on macOS first, after MyGo's video element there; libmpv for macOS pinned in `tools/deps`, the app bundle finding MoltenVK beside it (`@executable_path/../Frameworks`); libmpv for Windows and Linux built in mavio-deps
  - [x] Prebuilt dependencies: libass, libmpv and Media3's FFmpeg extension downloaded from mavio-deps' releases (`libass-0.17.5-2`, `mpv-0.41.0.g88eb9f2-1`, `media3-ffmpeg-1.11.1-1`) and verified by their checksums instead of built (`tools/deps`)
- [x] `libs/client-rust`: servers, their discovery and sign-in (password, first user, Quick Connect), the event streams with backoff, the offline store, playback reporting with offline replay, downloads, screen state, the merging of several servers (Home, Search, items' copies on other servers); the Swift and Kotlin bindings
  - [ ] The rest of the core's calls in the C ABI and the Go binding (`capi`, `proto`): Quick Connect, Home, libraries, details, search, playback and downloads, with the desktop app
  - [x] SyncPlay over the event stream: the device's session and its groups' updates through a listener of their own (`SyncPlayListener`), with the Android player that follows the group
  - [ ] Remote control commands over the event stream, with the players of the apps that take them
  - [x] The items' trickplay sheets and their sources' chapters in the core's models, which the Apple and Android apps' seek bars draw on ([Clients §6.5](clients.md)); the web UI reads them from `GetItem` itself
  - [x] The same in the core's C ABI (`Source.chapters`, `Details.trickplay`), for the desktop app's seek bar
- [x] Web UI (`apps/web`, `libs/client-ts`): sign-in (password, first user, Quick Connect), several servers and their order, the merged Home, libraries with their Recommended and All tabs, hubs, search across servers, details with versions and copies on other servers, the player (direct play and HLS, audio and subtitle tracks, external players), authorizing devices; refreshed by the event streams
  - [x] Discovery and request screens, with P20
  - [x] Administration screens: libraries, users, devices, plugins, tasks, settings
  - [x] Collections and playlists (`apps/web/src/screens/lists.tsx`, `libs/client-ts/src/lists.ts`)
    - [x] Playing a playlist or collection in order, or shuffled, from its details' Play and Shuffle or from an entry, the player going on to the next entry and back to the previous one (`apps/web/src/queue.ts`, `libs/client-ts/src/queue.ts`, §6.5)
  - [x] Playing the next episode at the end of one
  - [x] Styled ASS subtitles with JASSUB: `capabilities(…, styled)` asks for ASS and SSA files as they are, which `apps/web/src/screens/styled-subtitles.ts` draws with JASSUB over the video, with the item's font attachments and Liberation Sans or Noto Sans SC, loaded lazily from the build, and falls back to the server's delivery when JASSUB fails
  - [x] The query cache kept offline: Home's, the libraries' and items' details' queries in IndexedDB, one entry per sign-in, dropped by another version and on signing out (`libs/client-ts/src/persist.ts` with `@tanstack/query-persist-client-core` and idb-keyval, restored before the first draw in `apps/web/src/main.tsx`)
  - [x] Storybook of the components (`apps/web/.storybook`, `nx run web:storybook`, `web:build-storybook`): the core components and the controls in the dark and light themes and at the form factors of the snapshot tests, the TV's in TV mode, built with the UI's Vite configuration
  - [x] Snapshot tests of the screens beyond sign-in and Home (`apps/web/snapshots`): a library's grid, a movie's and a series' details, the player's controls, search, the settings and Watch Together's queue, drawn from the fixed data of `libs/design/snapshots/screens.json` by a fake server that parses each request and answers the services they call
  - [x] The player's seek bar as [Clients §6.5](clients.md): chapter marks, and over the time the pointer is on the trickplay sheets' thumbnail with the chapter's name, below the bar where it does not fit above; dragging pauses and releasing plays on
  - [x] The player's volume beside mute, and a brief notice of the volume, the speed and a seek, shown at once and gone after a second; the wheel and trackpad seeking sideways and setting the volume up and down, the axis taken at the gesture's start
  - [x] The subtitle offset in the player's panel ([Clients §6.5](clients.md)), and the audio's output device where the browser offers `setSinkId`
  - [x] A click on the video playing or pausing only after the double-click interval, so that a double click goes to full screen alone, as the Mac app's
- [x] iPhone and iPad app (`apps/ios`, `libs/apple`): sign-in (password, first user, Quick Connect, servers found nearby, a Mavio account in the browser or with a link code, signed out from the profile), several servers with tokens in the Keychain, the merged Home, libraries with their Recommended and Library tabs, sorting and filters, hubs, search across servers, details with versions and copies on other servers, the player (AVPlayer and AetherEngine chosen by the capabilities the app declares, HLS from the server, audio and subtitle tracks, playback speed, AirPlay, Picture in Picture on AVPlayer), downloads with a background `URLSession` and offline playback with replayed progress, authorizing devices; a tab bar at the bottom on the iPhone, and on the iPad the system's at the top, with search at its end, both hidden on a page opened from a tab; the settings, holding the downloads, from the avatar at the top bar's right on both
  - [ ] Discovery and request screens, with P20
  - [x] Picture in Picture while AetherEngine plays: around the native path's `AVPlayerLayer`, or the software path's `AVSampleBufferDisplayLayer` with the transport its `SoftwarePiPSource` answers; the engine is told while the window is open, which keeps its pipeline alive in the background and draws the subtitles into the window
  - [ ] Now Playing tried on a device: the simulator does not show it on its Lock Screen; Picture in Picture is checked on an iPhone
  - [x] Styled ASS subtitles with libass: AetherEngine keeps the event lines of ASS tracks, embedded or external, which `ASSRenderer` draws over the picture at each frame the display shows, in the script's styles and with the fonts the file attaches; other tracks keep the plain overlay
  - [x] Now Playing and the remote commands (`MPNowPlayingInfoCenter`, `MPRemoteCommandCenter`) for both engines: the title, the series and episode, the artwork, the position and speed; play, pause, skips of 10 seconds, a new position, and the next episode
  - [x] Playing the next episode at the end of one
  - [x] Gestures: a press held plays at double speed with a 2× pill while held, and vertical swipes set the brightness on the left half and the volume on the right (through a hidden `MPVolumeView`, which also keeps the system's volume HUD away), with the level shown at the top
  - [x] External subtitle files while the server sends HLS: such a playback goes to AetherEngine, which plays the HLS and draws the file, ASS in its styles
  - [x] A redrawn frame when AetherEngine seeks while paused, and scrub thumbnails: the software path's still of the new position is drawn over the picture until it plays, and the scrubber shows a picture over its time, AetherEngine's from what it has read and AVAssetImageGenerator's for a file AVPlayer plays directly
  - [x] Scrub thumbnails from the server's trickplay sheets, for HLS on AVPlayer, HLS on AetherEngine's native path and positions not yet read: the core hands the sheets over, the iPhone's and the Mac's players set `Player.trickplay`, and `Player.thumbnail(at:)` takes them first
  - [x] Chapter gaps on the scrubber, a seek track of its own (`SeekTrack` in MavioUI) as the web UI's and the Mac's, with the chapter's name over its time; the subtitles above the controls while they show; seeks that hide the old frame and the subtitles until the new frame shows, and a pipeline rebuilt after a decoding failure, in the shared `Player` ([Clients §6.5](clients.md))
  - [ ] The subtitle offset ([Clients §6.5](clients.md))
  - [ ] Live Text on a paused picture (VisionKit's `ImageAnalysisInteraction`), out of the controls' way and cleared as the picture changes size; on the iPad a trackpad's scroll seeking
  - [ ] The multicast entitlement, so that servers on the network are found on a device and not only in the simulator
  - [ ] Snapshot tests of the screens beyond Home
- [ ] The navigation of [Clients §6.3](clients.md) in every client, the web UI first: the three layouts chosen by window width, the desktop layout's sidebar with its user menu, the television layout's top navigation and remote focus, and the sign-in screens of the two modes; the Apple and Android apps also take the primary button filled with `color.button` and the accent only on progress, selection, links and switches
  - [x] The web UI: the three layouts, the sidebar and rail with the user menu, television mode with focus moved by the arrow keys, settings in sections, sign-in by steps, Home's hero, the library's header, details as `libs/design/components.md` specifies them (the episode to watch next, seasons and episodes, the version menu, cast and crew, the facts and media), and the player's side panel with quality and the next episode
  - [x] The iPhone and iPad app's buttons (`MavioButtonStyle`): the primary filled with `color.button`, the others filled with `color.fill`, round icon buttons on the details, and toolbar buttons, rows and fields in the label's color; the accent stays on progress, selection, links, switches and the tab bar
  - [x] The iPhone and iPad app's details as `libs/design/components.md` specifies them: the header over the backdrop with the series' logo, the logo or title, the facts and badges, Play or Resume of the episode to watch next with Play from Beginning, the trailer, favorite, played, the version menu with the copies on other servers, and the download; the time left and when it would end, a series' seasons and episodes, a season's episodes, an episode's season, cast and crew with their own screen, extras, the collection, items like it, and the facts and media; artwork by Nuke's `LazyImage`
  - [x] The iPhone and iPad app's details with what the server that discovers tells of a movie or series, as the web UI's: its recommendations, the ratings with their logos, the release dates and status the library lacks, the next air date, budget and revenue, the countries with their flags, the streaming services and the logos linking it elsewhere, through the shared core's details now carrying the item's IDs on other sites
  - [x] The iPhone and iPad app's issues on the details, as the web UI's: the More menu reporting a problem with a movie, series, season or episode for the users allowed to and administrators, the issue opening once reported, and the item's open issues after its facts, each opening
  - [ ] The rest of the iPhone and iPad app's details: Request More, the administrators' acquisition and subtitles
  - [x] The iPhone and iPad app's person page from the cast and crew of an item's details, as the web UI's (their photo, dates, biography and links, and the movies, series and episodes crediting them), and genres, keywords and studios opening the library's grid narrowed to them, through the shared core's new calls
  - [x] The iPhone and iPad app's Discover, as the web UI's, a tab after Libraries where a signed-in server discovers: its catalogs as rows with See All, a catalog's pages, a discovered title (the header, facts with the ratings' logos, budget and revenue, the air dates, the streaming services and the external links, the crew, keywords, seasons and their episodes, the cast with its own screen, the collection, and titles like it), a discovered person and a collection; a library's title the server does not have opens as discovered
  - [x] The catalogs' filters and sorts in the iPhone and iPad app, as the web UI's: a sheet with the order, genres, studios, keywords, streaming services by country, original language, years, runtime, rating and votes a catalog takes (`ListFilterValues`), checked on the iPhone simulator
  - [ ] The rest of the iPhone and iPad app's Discover: requests, left out for now (the title page's lower sections, the person and collection pages were checked on the iPhone simulator, and Home, the libraries, details, Discover and its filters on the iPad simulator)
  - [x] The iPhone and iPad app's Home hero, as the web UI's: up to five films and shows with backdrops from Home's rows other than Continue Watching, the row's title above the logo or title, the year, runtime, two genres and the rating, the overview on the iPad, Play and Details, swiped through in pages with dots and advancing every 9 seconds; on the iPhone about half the screen below the bars and from iOS 26 reaching the top under them, under a clear navigation bar whose title appears past it
  - [x] The iPhone and iPad app's library header, as the web UI's: the Recommended and Library tabs under the name, and over the grid the genre it is narrowed to with its clear, the filters as pills (All, Unplayed, Played, Favorites), the order's menu named by the order, and the count
  - [x] The iPhone and iPad app's player as the web UI's: the series, season and episode over the title, the side panel over the lower right in glass with its tabs of audio and speed, subtitles, quality (kept, restarting playback at the bitrate chosen) and the playback's method and source with opening it externally and copying its link, closed by a tap; and Next Episode, also played at the end of one, across seasons
  - [x] The iPhone and iPad app's settings as the web UI's on a phone: the user's card opening the account (the Mavio account with its page at mavio.dev, or the server's user; the servers in the user's order; authorizing a device), This Device with Appearance (the theme as three pictures, and the language in the system's Settings) and Playback (the highest quality, which the player's panel also sets, and playing the next episode), the version, and signing out
  - [x] Subtitles & Audio in the iPhone and iPad app, read from the first server signed in to and saved to each, and switching users with their PIN on a standalone server, through the shared core's new calls
  - [x] Sign-In and Security in the iPhone and iPad app on a standalone server (the password, the passkeys, the authenticator app and the PIN) and the Server group's Devices, the user's devices signed in with signing the others out, through the shared core's new calls; progress kept offline is reported before switching users
  - [x] Controlling a device online from Devices in the iPhone and iPad app, as the web UI's remote: what it plays with its position, the playback's buttons, the volume and a message to show, through the shared core's new calls
  - [x] The Apple apps' Watch Together, as the web UI's: the More menu's sheet (on the Mac a dialog) creating, joining and leaving a group and playing the item in it; the group's indicator floating at the bottom right on iPhone and iPad and in the Mac's places, in the navigation bar before the assistant's button on Apple TV and in the Mac's television mode; the player brought to the group's entry when the group waits for the device, and the player following the group, shared in `MavioCommon`, its controls asking the group, its speed fixed and its chip naming the group, first in the controller's row on Apple TV
  - [x] The Apple apps' metadata editing for administrators, from the details' More menu: editing an item's metadata and locks, identifying it from the providers' results, refreshing it, and choosing its images from the providers' or uploading one (from Photos on iPhone and iPad, a file on the Mac, left out on Apple TV); the screens shared in `MavioAdmin`, the Mac's dialogs in `MavioMacMedia`
  - [ ] The Apple apps' Watch Together checked with a server and another device in a group, playing, pausing, seeking and leaving; their metadata editing checked against a server, identifying and the providers' images with a provider's key
  - [ ] The rest of the iPhone and iPad app's settings: of the Server group's sections for its administrators but those the App Store does not accept ([Clients §4.2](clients.md)), Overview, General, Users, API keys, Libraries, Storage, Transcoding, Activity, Issues, Tasks, Logs and Backups are done, which are all of them; and adding a passkey, which iOS allows only at the domains the app is associated with, left until mavio.dev is deployed
  - [x] The desktop type scale (body 13, [Clients §6.1](clients.md)) in the Mac app (`MavioTypography.desktop`); the web UI takes it with the desktop layout, and the desktop app (`design.DesktopTypography`) has it, with macOS's control sizes and a window of at least 1024 × 680, since it has the desktop layout alone
  - [x] The desktop app's television mode: the TV layout of [Television](tv.md) — the navigation bar at the top with its tabs, Libraries and the user menu's dots, the menu in frosted glass, focus moved by the arrow keys by rows with back going up a level, the television's background, type scale and focused cards, Home's hero, the details on a backdrop of 86% of the screen with the logo and focus on Play, the details' header, actions, seasons and episodes, recommendations and About as the web UI's, focus through the seasons, episodes, cast, crew, extras and the collection, and through About's columns as the web UI's flow regions (`data-focus-flow`, `beside`, `end`, `block`), Discover's title page with its genres, actions and overview beside the facts as regions of the flow, its seasons as boxes white and raised with focus, down from them landing on the cast's first, and the cast's See All opening the whole cast and crew (§6.3), links turning white with focus without moving what is around them, rows scrolling with focus and without scrollbars, keeping the page's margin beside the focused card, a library's pill of Recommended and Library and its filters, a row's See All card, the settings as a list with back going up a level past pages beside the one it leaves, the keyboard for fields, Return and Backspace leaving a field until a keyboard types into it, focus moved by position through every control and dialog (MyGo's spatial focus), a page opening with focus on its first control and returning with it where it was left, an element shaking where focus cannot move, Search with its keyboard beside Home's rows or the results, back deleting before it leaves for where Search was opened from (§6.4), selects opening their options below them only as they are pressed, up and down moving on from them and from fields with suggestions while closed (§4), and videos playing in the app's window rather than the player's
  - [x] More of the desktop app's television mode: a library's order as a menu of the app's own, opening with focus on the current order and closing back to its button (§5, §6.3); a computer's keyboard typing into the keyboard for fields (§4); and the player's controller with its timeline and a row of the next episode, the subtitles and the audio that down moves focus into, the remote's keys seeking, pausing and playing on, back closing the panel, then hiding the controller, then leaving, and the panel opening with focus on its current choice and keeping it within (§7)
  - [x] MyGo's own controls in the desktop app's television mode, as the appearance's choices and the settings' buttons and selects, turning white with black content with focus rather than taking the accent's ring, and a field's ring of 3 pt white (§4), by the theme's focus fill of the MyGo fork's
  - [x] The rest of the desktop app's television mode ([Television](tv.md)): the assistant's button, at the navigation bar's end and in the player's row
  - [x] The hand over the desktop app's segmented choices and tabs, as the web UI's: the app builds its segments on MyGo's `SegmentedBase`, each with the pointing hand (`segmented` in `widgets.go`)
  - [x] The desktop app's Search as the web UI's ([Clients §5.4](clients.md)): the field in the expanded sidebar, in place of Search's row, which searches on the Search page as Return is pressed, typing alone not leaving the page, and which ⌘K (Ctrl+K) focuses; the Search page's own field where no expanded sidebar shows one, with the placeholder Search movies, shows and more, through MyGo's `SearchField` passing its placeholder and focus to its text; and each server searched on its own, through the core's C ABI's `SearchServer`, its row shown as it answers; the query searched in the Search page's address, as the web UI's, each search an entry of the history that Back returns to, the fields following it, emptied leaving Search and Search chosen again returning to it; confirming the query searched searches again, confirming none clears the page's and leaves the sidebar's alone, and the page's field focused only with no query; and in the TV mode the address following the query typed after a pause, in place of the page's own
  - [x] The desktop app caught up with the web UI: the settings' menus listed flat as groups of the sidebar, a page's trail up as a breadcrumb, the tasks' status and results, the sidebar's icons in the text's color and its rail of icons alone, buttons over artwork 44 high with corners of 10, the accent kept from statuses, the speed chosen as a tint, the television's dots always in glass, the assistant's messages in bubbles with their bar, and Home's hero with the row's title, the logo, the overview and the rating, pausing under the pointer (the C ABI's `Card` carries the backdrop, logo, overview, genres and rating)
  - [x] The desktop app's administration caught up with the web UI's: Overview's load of the server's computer, its container engine and the plugins' containers; Issues and Backups in Monitoring & Maintenance; the Plugins section with its list by category, a plugin's page (installing, updating, enabling, restarting and uninstalling it, its information, logs, versions and proxy), its catalogs, the form of its configuration's schema and its container dependencies
  - [x] The desktop app's AI section, as the web UI's: the assistant's server settings with its speech, the providers with a searchable add, a provider's API key, OAuth sign-in and models, and the model picker with the providers' logos; and its conversations: started with a model, instructions and a first message, the answers streamed, an assistant's context line parted from what was said; and the Assistant's settings under This Device, with the memories added and forgotten from a menu of three dots, and the user's conversations with their messages
  - [x] The desktop app's Advanced group, as the web UI's, for administrators: the indexer search of every server administered or one, by type, category and indexer, each server's releases a table sorted by its columns, 50 to a page, a release sent to a download client, its magnet link copied and its page opened; pinned to the sidebar's Features, a place of its own
  - [ ] The desktop app's backups downloaded, which needs GET requests through the core's C ABI, which makes only Connect calls; and the configuration form's choice of a source's options filtered by their tags and showing them as badges, as the web UI's picker
  - [x] The web UI's navigation: the settings keep the section shown as the window crosses between the phone's layout and the wider one, and the pages of Acquisition and Subtitles in the address are only those that exist (`apps/web/src/screens/settings.tsx`, `sectionPages` and `namesNoPage` in `settings-menus.ts`, the `beforeLoad` of `/settings/$section` in `router.tsx`): the section at one place in the tree in both layouts, the sidebar beside it, a wide window's Appearance named in the address, and an unknown page redirected to its section's list
  - [ ] The web UI's administration: the servers the user manages in settings, with their libraries, users and tasks
    - [x] Plugins (`apps/web/src/screens/plugins.tsx`, `libs/client-ts/src/plugins.ts`): the installed plugins with their state, enabled and disabled (`PluginManagementService.SetPluginEnabled`), updated and uninstalled; those the catalogs offer, to install; as cards under Available and Installed tabs, filtered by category, each opening a page of its details and versions; and a Catalogs page to add and remove catalogs; under the Server group of the settings, which in mavio.dev mode chooses the server
    - [x] A plugin's configuration, from its manifest's schema or its own page (`GetPluginConfig`, `SetPluginConfig`)
    - [x] The Plugins section among the web UI's snapshot tests: its Available and Installed tabs, with a catalog's plugins installed, to update, needing configuration and disabled
    - [x] Overview (`apps/web/src/screens/admin/overview.tsx`): the server's version and health, who is playing and the recent activity (`GetSystemInfo`, `GetHealth`, `SessionService.ListSessions`, `ListActivities`)
    - [x] General (`apps/web/src/screens/admin/general.tsx`): the server's name, the metadata's language and country and the other general settings (`UpdateGeneralSettings`, `LocalizationService`)
    - [x] Transcoding (`apps/web/src/screens/admin/transcoding.tsx`): hardware acceleration, the encoder, tone mapping, deinterlacing, the downmix and the transcode folder (`TranscodingSettings`)
    - [x] Libraries (`apps/web/src/screens/admin/libraries.tsx`, `libs/client-ts/src/admin.ts`): adding, editing, removing and scanning libraries, with a folder picker (`LibraryService`, `ListDirectory`)
    - [x] Each library's scan progress in Libraries on the desktop (`apps/desktop/internal/app/libraries.go`), from the core's `ScanProgressChanged` event of its C ABI and the libraries' `scan_progress`
    - [x] Each library's scan progress in Libraries as on iOS ([Clients §6.3.4](clients.md)) in the web UI (`apps/web/src/screens/admin/libraries.tsx`): the `ScanProgressChanged` event and the libraries' `scan_progress`, in place of the notice that a scan started
    - [x] The same on the Android phone (`apps/android/src/main/kotlin/dev/mavio/app/MediaSettings.kt`), from the core's `ScanProgressChanged` event kept by `AppModel` and the libraries' `scan_progress`
      - [ ] Checked on a phone during a scan
    - [x] Auto quality on the desktop as on iOS ([Clients §6.5](clients.md)), by the `local` the core's C ABI gives each `ServerRecord` from `is_local_address`
    - [x] Auto quality on Android's phone and television as on iOS ([Clients §6.5](clients.md)), by the core's `is_local_address` of the server's address
    - [x] Auto quality as on iOS ([Clients §6.5](clients.md)) in the web UI: 100 Mbit/s from a server on the local network, 40 otherwise, by `isLocalAddress` (`libs/client-ts/src/server.ts`, the core's `is_local_address` in TypeScript) of the address the browser reaches the server at, the page's own or app.mavio.dev's connection (`qualityBitrate` in `apps/web/src/prefs.ts`)
    - [x] A library's providers and its hubs on Home and Recommended (`apps/web/src/screens/admin/libraries.tsx`, `libs/client-ts/src/order.ts`): the installed plugins of each list of its `ProviderOrder` turned on, off and reordered, and the hubs its kind offers, from `Library.offered_hubs` and `Library.effective_hubs`, into its `LibraryHubs`, which `UpdateLibrary` now saves
    - [x] Storage (`apps/web/src/screens/admin/storage.tsx`, `libs/client-ts/src/storage.ts`): rclone remotes with their authorization steps, and the offline clients (`StorageService`); walking the folders of rclone remotes in the folder picker
    - [x] Users (`apps/web/src/screens/admin/users.tsx`, `InviteScreen` in `sign-in.tsx`): adding, editing and removing users, their sign-ins, invitation links and the invitation screen at `/invite`, their libraries and parental ratings (`UserService`, `ListRatings`, `AuthService.GetInvitation`, `AcceptInvitation`)
    - [x] Acquisition (`apps/web/src/screens/admin/{acquisition,quality,formats,rules}.tsx`, `libs/client-ts/src/profiles.ts`): quality definitions and profiles, custom formats, delay and release profiles, remote path mappings, and the indexers and download clients (`ProfileService`, `ListIndexers`, `ListDownloadClients`)
      - [x] Grouping qualities in a profile and ungrouping them (`apps/web/src/screens/admin/quality.tsx`, `groupQualities`, `ungroupQualities`, `removeFromGroup`, `renameGroup` and `moveInGroup` in `libs/client-ts/src/profiles.ts`): qualities or groups chosen to merge into a named group at the place of the best of them, a group renamed, parted, and its qualities reordered or taken out, the cutoff following them
    - [x] Acquisition's Options (`apps/web/src/screens/admin/options.tsx`): naming, importing, download clients, releases and the recycle bin (`ProfileService.UpdateAcquisitionSettings`)
    - [x] Acquisition's Requests (`apps/web/src/screens/admin/requestsettings.tsx`), as Seerr's: where approved movies, series and anime go, new users' permissions and quotas, and blocklisted tags (`RequestService.UpdateRequestSettings`)
    - [x] The settings RPCs per domain (`GetGeneralSettings`, `GetTranscodingSettings`, `GetPluginCatalogs`, `GetOutboundProxies`, `GetAcquisitionSettings`, `GetRequestSettings`), which replaced `GetServerSettings` and `UpdateServerSettings`, used by the Apple apps (`MavioAdmin`, `MavioMac*`) and the Android apps (`libs/android/admin`)
    - [x] A remote's offline downloads on its page (`GetOfflineDownloads`, `UpdateOfflineDownloads`, one per remote with its download folder), which replaced the offline download clients (`ListOfflineClients`, `SetOfflineClients`), and remotes' folders written `remote:<remote>:<path>` rather than `rclone:`, in the Apple apps and the Android apps
    - [x] A download client's page with its folders (`GetDownloadClientPaths`, `UpdateDownloadClientPaths`), which replaced the remote path mappings of `ProfileService`, in the Mac app
    - [x] Subtitles (`apps/web/src/screens/admin/{subtitles,subtitle-settings}.tsx`, `libs/client-ts/src/subtitles.ts`): subtitle profiles and the libraries they apply to, the providers and translators, and the settings of searching and saving, synchronization and translation (`SubtitleService`, `ListSubtitleProfileAssignments`)
      - [x] A movie's or series' own subtitle profile, assigned from its details (`ProfileRow` in `apps/web/src/screens/item-subtitles.tsx`, `useItemSubtitleProfile` and `itemSubtitleProfile` in `libs/client-ts/src/subtitles.ts`): its own or its library's, with the one its tags give it instead (`AssignSubtitleProfile`, `ListSubtitleProfileAssignments` of the item and its library)
    - [x] AI (`apps/web/src/screens/admin/ai.tsx`, `libs/client-ts/src/ai.ts`): the AI gateway plugin's providers with their credentials, API keys, sign-ins followed with their questions answered in place, signing out, and the models (`AiProviderService`)
    - [x] Tasks (`apps/web/src/screens/admin/tasks.tsx`): the scheduled tasks, running one, and the jobs (`TaskService`)
    - [x] Backups and logs (`apps/web/src/screens/admin/backups.tsx`, `libs/client-ts/src/backups.ts`): making, downloading and deleting backups, and the recent log records by level, period and words (`BackupService`, `ListLogs`)
    - [x] API keys (`ApiKeysSection` in `apps/web/src/screens/admin/backups.tsx`): a section of the Server group, since keys are the server's and reach it in either mode; making a key with its token shown once, and revoking one (`CreateApiKey`, `ListApiKeys`, `RevokeApiKey`)
  - [ ] The web UI: switching between the members of a Home on a server in mavio.dev mode, which now happens on mavio.dev
  - [x] The web UI's details: trailers and other extras
  - [x] The web UI's person page (`apps/web/src/screens/person.tsx`, `libs/client-ts/src/people.ts`), opened from the cast's cards: the person and the titles crediting them
  - [x] The web UI's Discover (`apps/web/src/screens/discover.tsx`, `libs/client-ts/src/discover.ts`): the catalogs of the first server that discovers in rows, each catalog's grid, a title with its seasons, Watch, and requests of a movie or of seasons of a series; Home's Trending opens a title no server has
    - [x] The catalogs' filters and sorts (`apps/web/src/screens/discover-filters.tsx`): the order, genres, studios, keywords, streaming services by country, original language, years, runtime, rating and votes a catalog takes, kept in the page's address (`ListFilterValues`); and the titles the server that discovers finds among Search's results (`SearchTitles`)
    - [x] The networks and certifications filters (`apps/web/src/screens/discover-filters.tsx`, `useCertifications` in `libs/client-ts/src/discover.ts`): scraper-tmdb's best known networks with their logos (`plugins/scraper-tmdb/networks.go`), found by name among them or any by its TMDB ID, as TMDB searches none, filtering series by `with_networks`; and the content ratings of a country's rating system from TMDB's certification lists, the server's metadata country by default, less those above the user's rating limit (`ListFilterValues`'s `CERTIFICATION` and `region`, `DiscoverRequest.certification_country`)
    - [x] Requests (`apps/web/src/screens/requests.tsx`, `libs/client-ts/src/requests.ts`): the user's requests with their state and quotas, or everyone's for administrators, by status; approving, declining, retrying, changing the seasons of and deleting them (`RequestService`)
    - [x] The blocklist: blocking a title or a collection from its page, and the blocked titles to unblock in Acquisition's Blocklisted Titles (`apps/web/src/screens/admin/blocklist.tsx`, `useBlockedTitles` in `libs/client-ts/src/requests.ts`), found by name and by how they were blocklisted (`BlockTitle`, `ListBlockedTitles`, `UnblockTitle`, `BlockCollection`)
    - [x] Administrators requesting for another user or outside their quota (`CreateRequest`'s `user_id` and `ignore_quota`): Request For and Ignore Quota in the request dialog (`RequestDialog` in `apps/web/src/screens/discover.tsx`), a movie's too, with what is left of the chosen user's quota (`GetQuota`'s `user_id`)
    - [x] Discover's screens among the web UI's snapshot tests: the catalogs' rows, a catalog filtered by a genre, its filters, a title's page with its recommendations, and Requests with their states and quotas
  - [x] The web UI's acquisition: the wanted movies and series, added and monitored by season or episode, searched and synced by RSS (`WantedService`); a title's releases from the indexers, with their quality, custom formats and rejections, to grab (`SearchReleases`, `GrabRelease`); and the downloads' queue, history, blocklist and manual import (`DownloadService`)
    - [x] Wanted and Downloads in the settings (`apps/web/src/screens/admin/wanted.tsx`, `apps/web/src/screens/admin/downloads.tsx`, `libs/client-ts/src/acquisition.ts`): the missing and cutoff unmet movies and episodes, searched, unmonitored and synced by RSS; the queue, history, blocklist and a folder's manual import
    - [x] An item's acquisition on its details (`apps/web/src/screens/acquire.tsx`): monitoring, the quality profile, automatic and interactive searches with grabbing, and the item's downloads and history
    - [x] The indexer search (`apps/web/src/screens/indexer-search.tsx`, §6.3.31): the indexers searched by text on every server administered or one, releases sent to a download client without an item (`GrabRelease` without `item_id`), and pinned to the sidebar's Features group
    - [ ] The indexer search in the Apple, Android and desktop apps
    - [x] A movie's or series' other wanted settings (`WantedDialog` in `apps/web/src/screens/acquire.tsx`, `useWantedActions().save` and `parseTags` in `libs/client-ts/src/acquisition.ts`), opened by Edit on its acquisition with the rows of `apps/web/src/screens/discover-wanted.tsx`: tags, a movie's minimum availability, a series' new seasons, type (`Wanted.series_type`) and season folders (`UpdateWanted`), and the episodes to monitor by Sonarr's choices, specials included, applied when chosen (`SetMonitored` with `series`); Discover's Add takes tags too
    - [x] Manual import of files no wanted movie matches, choosing their movie or episodes (`apps/web/src/screens/admin/manual-import.tsx`, `useImportTargets` and `useSeriesEpisodes` in `libs/client-ts/src/acquisition.ts`): a movie found by name, or a folder's file for a wanted series' episodes, those its names hold chosen at first (`ListManualImportRequest.series_id`, `ManualImportFile.episode_ids`, `ManualImportRequest.series_id` and `episode_ids`), imported into the series' folder as Sonarr's manual import
    - [x] Adding movies and series to the wanted from Discover's titles (`apps/web/src/screens/discover-wanted.tsx`, `useAddWanted` and `wantedTarget` in `libs/client-ts/src/acquisition.ts`), for administrators of the server that discovers, as Radarr's and Sonarr's Add New: the library and quality profile, by default those approved requests go to, a movie's minimum availability, a series' monitoring, new seasons, type and season folders, and searching at once (`AddMovie`, `AddSeries`); a title the server has shows its status and Watch instead
  - [x] The web UI's items for administrators: editing the metadata, identifying, refreshing and choosing images (`MetadataService`, §6.3.22)
  - [x] The web UI's playback and library: playlists and collections (`PlaylistService`, `CollectionService`); subtitles searched, downloaded, uploaded, extracted, synced and translated from details and the player (`SubtitleService`); and the lyrics of music (`GetLyrics`)
    - [x] Playlists and collections from an item's More menu, a playlist's entries and a collection's members (§6.3.20)
    - [x] An item's subtitles on its details: searched, downloaded, uploaded, extracted, synced, modified, translated and deleted (§6.3.21)
    - [x] Subtitles searched and downloaded from the player's subtitle panel (`SubtitleSearchPanel` in `apps/web/src/screens/player.tsx`, with `useItemSubtitleSearch` and `SubtitleSearchResults` of `apps/web/src/screens/item-subtitles.tsx`): Search… in the subtitles' menu and side panel for administrators, the subtitle downloaded played once the item's streams have it (`SearchItemSubtitles`, `DownloadItemSubtitle`)
    - [x] A track's lyrics in the player, synced ones following the song word by word (§6.3.27)
    - [x] Lyrics searched and downloaded by administrators (`LyricsSearch` in `apps/web/src/screens/lyrics.tsx`, `useRemoteLyrics`, `useRemoteLyricsPreview` and `useDownloadLyrics` in `libs/client-ts/src/lyrics.ts`): Search Lyrics in the player of a track, the providers' lyrics synced or plain with their provider and match, previewed (`GetRemoteLyrics`, `Lyrics.Preview` in `libs/library`) and downloaded, the lyrics shown read again (`SearchRemoteLyrics`, `DownloadRemoteLyrics`)
  - [x] The web UI together: SyncPlay groups (`SyncPlayService`), controlling the other sessions (`SessionService.SendCommand`), and issues reported on a title and handled by administrators (`IssueService`)
    - [x] Controlling the user's other devices: Play On from an item's More menu and the control from the Devices settings; the browser carries out the commands sent to it (§6.3.23)
    - [x] A Play command's items after the one it starts with, queued in the player, whose next and previous commands move through the queue (`apps/web/src/screens/remote.tsx`, `apps/web/src/queue.ts`)
    - [x] SyncPlay groups: created, joined and left from Watch Together, the player following the group with its clock kept in step (§6.3.24)
    - [x] Editing a SyncPlay group's queue: Watch Together's queue, whose entries are played, moved and removed, and an item added next or last, also from the More menu's Add to Watch Together Queue (`SyncPlayService.AddToQueue`, `RemoveFromQueue`, `MoveQueueEntry`, `SetCurrentEntry`; `apps/web/src/screens/syncplay.tsx`, §6.3.24)
    - [x] Issues: reported from an item's More menu, an item's open issues on its details, and the settings' Issues with an issue's comments, resolving, reopening and deleting (§6.3.25)
  - [x] The web UI's AI agent sessions (`AgentSessionService`): the settings' AI Conversations for administrators, the answers streamed (§6.3.26)
    - [x] Conversations for users other than administrators, each user's own: every conversation owned by the user who started it, the server listing the plugin's sessions by owner and checking a session's owner before reading, continuing or deleting it, refusing another's as not found (`apps/server/internal/rpc/ai.go`); the AI settings' Allow Conversations for All Users, off by default (`AISettings` in `ServerSettings`, `Get`/`UpdateAiConversationSettings`), and the models of the usable providers for them (`ListAiConversationModels`); administrators keep seeing everyone's, those without an owner from before among them; the settings' AI Conversations section in AI's place for the users allowed (`apps/web/src/screens/conversations.tsx`); tested in `ai_test.go` and the plugin's `bun test`
  - [ ] The Apple and Android apps, whose shelves also take the spacing of [the shelf](../libs/design/components.md#shelf) and, on the Mac, the arrows at the end of its title
- [x] Slices: the Android phone and tablet app, the Apple TV and Android TV apps, and the Mac app
- [ ] Android phone and tablet app (`apps/android`, `libs/android`)
  - [x] Sign-in as the web UI's, over the wall of posters: Sign In with Mavio in an Auth Tab, which mavio.dev sends back to the app's own scheme `dev.mavio.app:/callback`, a link code renewed as it expires, a server's address with the servers found nearby, a name and password, Quick Connect and a new server's first user; asking for `ACCESS_LOCAL_NETWORK` at launch. Debug builds take mavio.dev's API from the Gradle property `mavio.devApi` and trust a development CA put in the app's files (`dev-ca.pem`, through `MAVIO_EXTRA_CA_CERTS`)
  - [x] Home as the web UI's phone layout: the header with search and the avatar, the floating tab bar, both of glass (Haze) over the page, the hero at 4:5 of the screen's width right below the header, its artwork's top going on up behind the header, logos, facts and the rating, the shelves, and pull to refresh; settings with the account, the servers and signing out; a stack of screens for each tab (Navigation 3)
  - [x] Details as the web UI's phone layout: the artwork in a square as wide as the screen right below the header, its top going on up behind it, with a series' logo, the logo or title, the facts and the badges over it, Play or the episode to watch next, Play from Beginning, the trailer, favorite, played and the version menu with the copies on other servers, the progress and when it would end, the overview with More, a series' seasons and episodes, a season's episodes, an episode's season, the cast, the extras, the collection, More Like This, and the details with the crew, the links, the ratings, the facts and the version's media
  - [x] The player as the web UI's: the video across the screen in landscape, and the controls a tap shows (Back, the title, the timeline, play and pause, seeking by ten seconds); Media3 with its FFmpeg extension plays what it can and the server's HLS, libmpv the other sources directly and in Media3's place when Media3 fails on a source; the progress reported and resumed; Play on Home's hero
  - [x] Libraries as the web UI's: every server's libraries, and a library's Recommended shelves and its grid of all items with the filters, the order and the count, loading page by page
  - [x] Search as the web UI's phone layout: the field, confirmed with the keyboard's search key, and a shelf of results for each server
  - [x] The player's panel as the web UI's: the audio streams and the speed, the subtitles (embedded, and files of their own added beside the media) or none; a stream picked asks the server again from the same position; Media3's subtitles drawn by its `SubtitleView`, libmpv's by libmpv; the quality, kept for the device, and the information with opening the stream in another app and copying its link; Next Episode, and the next episode at the end; picture in picture, from its button and by itself when the user leaves the app; a media session for the system's controls
  - [x] Settings as the web UI's on a phone, opened from the header's avatar without the tab bar: the account's card, This Device (Appearance with the theme as three pictures and the app's language in the system's settings, Playback with the maximum quality and playing the next episode, Subtitles and Audio saved with the user on every server), About with the app's name, the client's and the core's versions as the server's are ([Development §7](development.md#7-releases-and-versioning)), the license and the device's name, ID, manufacturer, model, system and architecture, and signing out; the account with Manage at mavio.dev, the servers in the user's order with moving, copying the address, signing out of one and adding one, and authorizing a device with Quick Connect
  - [x] The settings' Server group as the web UI's on a phone: the server to show when signed in to several, Overview for its administrators with what the server runs on and the cards of the load sampled every two seconds, Devices with signing out each but this one, General, Transcoding (in the Media menu) and API keys made, shown once, copied and revoked
  - [x] Discover as the web UI's on a phone, its requests left out as the App Store's are ([Clients §4.2](clients.md)): a tab after Libraries where a signed-in server discovers, the catalogs' rows with See All, a catalog's pages with its filters and sorts (a long list of streaming services scrolling in a box of its own), a discovered title (the header, the leading crew, keywords, the collection, seasons and their episodes, the cast, recommendations and similar titles, the ratings, facts, streaming services and links, and its whole cast and crew), a discovered person and a collection, its genres, keywords, studios, networks and language opening the popular titles alike; and Search's titles from Discover
  - [x] The settings' Maintenance menu as the web UI's on a phone: Activity with what plays now and the recent activity by severity, Issues by status with an issue's comments, commenting, resolving, reopening and deleting it, Logs by level, period and words, Backups made, saved to the device's files and deleted, and API keys; Tasks left out, as its tasks and jobs could not be shown whole without those of acquiring media and of plugins
  - [x] The settings' Libraries and Storage in the Media menu as the web UI's on a phone: the libraries with scanning them, a library's name, kind, folders with their storage class, browsing the server's and rclone remotes' folders, metadata and scanning settings, adding and deleting it; the server's disks with their usage, rclone's status, and its remotes with whether they are reached and their usage, adding a remote with its kind's settings and its configuration's questions, a QR code to scan among them, changing, configuring again, walking its folders and deleting it; cloud drives' offline downloads, which feed acquisition, left out
  - [x] Each library's scan progress in Libraries ([Clients §6.3.4](clients.md)): reading folders or analyzing media with how many of how many and a bar, from the server's `ScanProgressChanged` events, then Scan finished
  - [x] Auto quality allowing 100 Mbit/s from a server on the local network and 40 otherwise ([Clients §6.5](clients.md)), by the core's `is_local_address`
  - [x] The settings' Users as the web UI's on a phone: the users with their badges and last sign-in, a user's name, state, restriction profile, the libraries, ratings and labels it may see, downloading, transcoding, bitrate and sessions, reporting issues, its password, PIN, authenticator and passkeys, a link converting a managed user into a member, and deleting it; adding a member or a managed user, and the server's invitation links made, copied and revoked; mavio.dev's accounts shown as mavio.dev keeps them; what a user may request left out
  - [x] Controlling another of the user's devices from Devices, as the web UI's remote: what it plays with its position to drag, the playback's buttons, its volume, and a message shown on it
  - [x] On a server keeping its own accounts, switching users by their avatars with a PIN pad, and the account page's Sign-In and Security: changing the password, an authenticator app, the PIN and the passkeys
  - [x] The details' whole cast and crew, a person's page with the server's items crediting them, and the genres, keywords and studios opening their items in the library
  - [x] The details' More menu: playing on another device, adding to a playlist or collection, reporting a problem, refreshing metadata, and renaming or deleting a playlist or collection
  - [x] A playlist's entries in the details, each played, moved up or down, or removed, and a collection's members, which administrators remove after tapping Edit
  - [x] An item's open issues at the end of its details, each opening its page
  - [x] The wide layout from 600 dp, as the web UI's: a sidebar with Search, Home, Discover, the servers' libraries and the user opening its menu (the appearance, switching users with their PIN, the settings, the account at mavio.dev or the servers, and signing out), collapsed to a rail by its toggle; the settings with a sidebar of their own (Home, the account, This Device and the Server group, whose menus open in place) and the section beside it, at most 900 dp wide; the details' hero across the content at 70% of the window's height, 520 to 700 dp but no taller than the window, with the poster when there is no backdrop, the text, the overview and the actions at its lower left; Home's hero 470 dp high but no taller than the window, shaded from the left, with the overview and the buttons at its lower left; Discover's title and collection heroes likewise, with the poster beside the text and the title's actions in its hero, a title's facts beside its overview from 1024 dp, and the person pages' photo beside the rest from 640 dp; and up to 840 dp a rail whose toggle lays the sidebar over the content; each place keeps its own screens, and a page opened from another has Back above it, the screens keeping their state when the window changes between the layouts; checked on a phone in landscape and, at a lower density, at the medium width and from 1024 dp
  - [x] From the More menu, for administrators: editing an item's metadata and locks, identifying it from the providers' search results, and choosing its images from the providers' or uploading one; identifying and the providers' images not yet checked against a server with a provider's key
  - [x] Watch Together, as the web UI's: the More menu's sheet creating, joining and leaving a group and playing the item in it, the screens' indicator, the player brought to the group's entry when the group waits for the device, and the player following the group, its controls and the system's asking the group, its speed fixed and its chip naming the group; checked with the phone and the web UI in a group, either one playing, pausing, seeking and leaving
  - [ ] Checking Users' adding, invitations and sign-ins on a server keeping its own accounts, and the remote's playback controls with another device playing, switching users and sign-in security; in the details, the acquisition and subtitles sections; in the player, ASS subtitles' full styling in Media3
  - [x] The app's icon, the mark on black as an adaptive icon with a themed layer, and the television's banner with the mark and the wordmark; the banner not yet seen on a television
  - [ ] Blur on the emulator: its GPU takes seconds to draw a blurred frame, so the glass there is its tint alone and the wall of posters is sharp
  - [ ] The references of `android-lib:snapshot` recorded again (the wordmark and the shelf's title changed)
  - [x] The player's seek bar with chapter marks and, while it is dragged, the trickplay sheets' thumbnail over the chapter's name and the time; the subtitle offset under the subtitles' choices, on Media3's text renderers and libmpv's `sub-delay`; the touch gestures of [Clients §6.5](clients.md) as iOS's: double tap to seek, vertical swipes for the brightness and the volume with the level shown, a long press for double speed
  - [ ] The seek bar's trickplay thumbnail seen on a device, with an item whose sheets the server has made
- [ ] Apple TV and Android TV apps
  - [x] Android TV (`apps/android-tv`): a canvas 1920 points wide whatever the screen's density, with the `tv` tokens, starting dark; signing in with a link code over the wall of posters; the navigation bar's pill, the current tab filled, over a band of the background once the page scrolls; Home with its hero 78 % of the screen's height behind the bar, paused while it has focus, and its rows; focus as [Television §4](tv.md#4-focus): cards grown with the accent border and the shadow, buttons and tabs white, the page keeping focus 200 points below its top and 120 above its bottom and rows keeping it inside their margins, back moving from a page to its tab with the page and its rows back at their starts, and from a tab to Home's; checked on a 32-bit television with Android 9
  - [x] Android TV: the details as [Television §6.2](tv.md#62-details), the backdrop 86 % of the screen's height with focus starting on the primary action, a series' season pills that choose on focus and their episodes, an episode's season, the cast, the extras and items like it; the player as [Television §7](tv.md#7-player), Media3 or libmpv as on the phone (their choice and the streams picked now in `libs/android/player`), with the remote's keys seeking, pausing and showing the controller, its row of the next episode, the subtitles and the audio, the panel of the audio and the speed, the subtitles, the quality and the information as the web UI's, above the timeline, and the next episode at the end; back returning to the page and the element that opened a page
  - [x] Android TV's Libraries as the web UI's TV mode: a tab after Home with every server's libraries, and a library's page with its name beside the pill of Recommended and All, chosen on focus; Recommended's rows, and All's filters, the order's button and menu, the count and the grid loading page by page; back returning to the card that opened a page
  - [x] Android TV's Search as the web UI's TV mode: Search after the tabs, opening when selected and back returning to it; the page without the tabs, with the query and its blinking caret, space, delete and clear, and a keyboard of letters and digits on the left, where focus starts; Home's rows on the right while nothing is typed, and each server's results in a grid as the query is typed, after a pause; back deleting a character within the keyboard, and leaving the page once there is none
  - [x] Android TV's Discover as the web UI's TV mode, its requests left out as on the phone: a tab after Libraries while a server discovers, a row of each catalog ending in a See All card, which opens the catalog's grid loading page by page; a discovered title laid out as an item's details, its backdrop 86 % of the screen's height with the poster, the name, the facts, the genres, two lines of overview and Watch, where focus starts, else on the first genre; the overview, the leading crew and the keywords beside the box of facts, the genres and keywords opening the popular titles of each; a series' seasons as boxes expanding to their episodes, the cast, recommendations and similar titles
  - [x] Android TV's menu button and settings as the web UI's TV mode: the user menu in glass under the user's avatar and name, with the users to switch to, a PIN pad asking for a PIN, Settings, where focus starts, and signing out; the settings as a list in a centered column — the account, the users to switch to, Playback and Subtitles & Audio, About and signing out — with a section in its place, back returning to the list with focus on its entry, and from the list to the menu button; rows white with black content with focus, a choice opening its menu below its row, a switch turning as its row is selected, and a field opening the keyboard of [Television §4](tv.md#4-focus), which types into it as keys are pressed; the rows and this device's sections shared with the phone in `libs/android/ui`, and the player taking the maximum quality and playing the next episode from them
  - [x] Android TV's details as the web UI's TV mode below the header: the cast followed by the creators, directors and writers, ending in a See All card that opens the whole cast and crew as a grid by job; and their details, the tagline, overview, leading crew with View Full Crew and tags beside the ratings, the facts and the version's media, as columns of a region in the page's flow, the facts shared with the phone in `libs/android/ui`
  - [x] The Android phone's header clear as the web UI's and iOS's: the wordmark or Back, search, and the user's initial on a circle of the tab bar's glass, white over a hero; once the page scrolls under it with no hero there, an edge of the page blurred under the background fading in; Home's carousel, an item's details, a discovered title and a collection start at the screen's top, taller by the header
  - [x] Android TV: the focused element shaking sideways for 320 ms where focus cannot move, as the web UI's, by translation so that a card keeps its scale; the player's media session for the remote's media keys and the system's controls
  - [x] Android TV: the details' versions menu, the server's versions and the copies on the user's other servers, opening above the actions at their end; and the More menu above its circle: playing on another device, adding to a playlist or collection, reporting a problem, refreshing metadata, and renaming or deleting a playlist or collection, in dialogs whose focus stays within them; their calls shared with the phone in the core
  - [x] Android TV: Search's titles from Discover, in a grid under the servers' results, each opening the discovered title
  - [x] Android TV: a discovered person, as the web UI's, their links to the web left out: the photo, dates, other names, the biography with More, the kinds of titles chosen as focus moves along them, and the titles they play in and work on with their roles; a discovered collection, its requests left out: the hero over 70 % of the screen and its movies; the cast, the leading crew and a movie's collection opening them
  - [x] Android TV: a discovered title's whole cast and crew from the See All card ending its cast, and its crew alone from View Full Crew, which down reaches from the last row's last person; each person opening their page; a title's recommendations and similar titles named in the UI's language
  - [x] Android TV: Discover's filters, as the web UI's dialog, from the Filters button beside a catalog's name, their sections shared with the phone's sheet in libs/android/ui, a long list of values showing its first 30 until Show More
  - [x] Android TV: the settings' Server group as the web UI's TV mode, for its administrators but the sections the stores do not accept ([Clients §4.2](clients.md)) — Overview, General, Users, Devices, Libraries, Storage, Transcoding, Activity, Issues, Logs, Backups and API keys — their screens shared with the phone in the new module `libs/android/admin`; on the television rows, links and choices white with black content with focus, fields opening the keyboard, menus and the folder browser as dialogs, and back returning to the page and the element that opened a page; checked on a television, the phone only compiled after the move
  - [x] Android TV: the account's servers, as the web UI's, each with a menu to move it, sign in to it and sign out of it, a server added by its address, a nearby one found, with Quick Connect or a password, and authorizing a device with Quick Connect
  - [x] Android TV: Watch Together as the web UI's TV mode, from the More menu: the server's groups to join, creating one, a group's state and members, playing the item in it, returning to its playback and leaving it; the group's indicator in the navigation bar and its chip in the controller's row; the player following the group as the phone's, which it now shares in `libs/android/player`, and opened on the group's entry when the group waits for the television; checked with a group of the television alone, playing, pausing and ending
  - [x] Android TV: editing an item's metadata and its locks, identifying it from the providers' results and choosing its images from the providers', in the More menu for administrators, with the screens shared with the phone in libs/android/admin; the multi-line keyboard for the overview; uploading an image is left out on the television
  - [ ] Android TV: a version of several to play checked on a server with such an item; signing in to a server by its address, with Quick Connect or a password, checked on a television signed out; switching users and its PIN pad checked on a television signed in to a standalone server
  - [x] Release builds of both Android apps shrunk by R8, with the keep rules of `core` and `player`, and the `release` target CI runs; baseline profiles of their start and Home, generated on the phone and on an Android TV emulator: on the Mi TV the release build starts in 4.0 s uncompiled, 3.75 s with the profile and 3.5 s compiled whole, where a debug build took 8.6 s; the phone starts in 0.35 s either way
  - [x] Apple TV (`apps/tvos`): the `tv` tokens on a canvas of points, signing in with a link code, a server's address or the servers found nearby, Quick Connect or a name and password; the navigation bar's pill, Home with its hero and rows, Libraries, Search with its keyboard, the details as [Television §6.2](tv.md#62-details) with the season pills, the cast with See All and items like it, a person's page, and the player as [Television §7](tv.md#7-player) on AVPlayer or AetherEngine; leaving out what the App Store does not accept, as iOS ([Clients §4.2](clients.md)), and opening nothing in a browser
  - [x] Apple TV: Discover without requests, its catalogs' rows with See All, a catalog's pages, a discovered title, its whole cast and crew, a discovered person and a collection; the settings as a list in a centered column — the account with its servers' menus and adding one, the users to switch to with a PIN pad, Playback, Subtitles & Audio, the Server group, the versions and signing out
  - [x] The settings' Server group and its sections shared by the three Apple apps in `MavioAdmin`, the Apple TV leaving out saving backups; the details' trailer, version menu with the copies on other servers, and reporting an issue from More
  - [x] Apple TV: About at the end of the settings; an item's open issues on its details; a catalog's filters in a dialog; the assistant's button beside the menu button, with the orb and cards
  - [x] Apple TV: the Top Shelf, Continue Watching that the app writes into its app group's container ([Television §8](tv.md#8-platforms))
  - [ ] Apple TV: the Top Shelf seen on a home screen; the remote's checks of the Server group's sections, a discovered title's lower rows, a version of several, the filters, the open issues and the assistant's cards
  - [x] Android TV: chapter marks on the timeline, and as the remote seeks the trickplay thumbnail of the position it goes to with the chapter's name and the time; the subtitle offset in the side panel
  - [ ] Android TV: the timeline's thumbnail and the subtitle offset checked on the television
  - [x] Android phone and TV, after the web player: chapter gaps cut out of one rounded track, inset by half the knob on the phone; a seek showing where it goes at once, its subtitles hidden and, after 200 ms, the frame from before it behind the activity indicator until the first frame at the new time; a decoder error rebuilding the pipeline once, and Media3 falling back to another decoder; the player dark in either theme; the subtitles above the controls by their height while they show; in picture in picture the activity indicator, and restoring it playing on; checked on the phone
  - [ ] Android: a seek long enough to hide the frame, a decoder error's rebuild and closing picture in picture checked on the phone; all of these on the television
  - [x] Apple TV: chapter gaps on the timeline, and the subtitles above the controls while they show
  - [ ] Apple TV: trickplay thumbnails on the timeline as the remote scrubs, and the subtitle offset
- [ ] Mac app
  - [x] Mac app (`apps/macos`): an AppKit app without SwiftUI, its pages view controllers in the `MavioMac*` targets over `MavioAppKit`; sign-in as the web UI's desktop layout, a card centered on the wall of posters; the sidebar with Search, Home, Discover, Downloads and the libraries by server, the user's menu at its foot, each place keeping the pages opened from it; the menu bar, with the settings on ⌘, and Search on ⌘F; videos playing in the player's window in place of what played, or with Play Each Video in a Window of Its Own in a window each, as the desktop app's, with space, the arrows, J, L, F and Escape
  - [x] Mac app: the settings beside their own sidebar as the web UI's desktop layout, flat, with the Advanced group; the features iOS leaves out for the App Store, which the Mac, distributed outside it, keeps: acquisition, Wanted, downloads, subtitles, AI and the AI conversations, plugins, proxies and the indexer search, and Discover's requests
  - [x] Mac app: the sidebar as the desktop app's, with the search field, whose Return searches on Search, and its width kept; television mode on ⌃⌘T, in full screen, with its focus movement, bar and keyboard
  - [ ] Mac app: the Features group and the assistant, whose voice buffers the microphone's audio from capture until the session's socket is open; television mode's menus in glass, its sheets reachable by focus, reporting an issue and the microphone's button; unsaved changes warned of on leaving a settings page; manual import from a title's Manage
  - [x] Mac app: the AI conversations at the end of the AI section, as the web UI's, no longer in the Advanced group
  - [x] Mac app and desktop app: the sidebars dragged between 200 and 320 px, as the web UI's, the settings' sidebar of the Mac from 200 too
  - [x] Mac app: the player's seek bar with chapter marks and, over the time the pointer is on, a thumbnail with the chapter's name, from the trickplay sheets once the core hands them over and else `Player.thumbnail(at:)` for files AVPlayer plays directly; below the bar where it does not fit above; dragging pauses and releasing plays on
  - [x] Mac app: the wheel and trackpad in the player, sideways seeking and up and down setting the volume, the axis taken at the gesture's start, momentum only after a real end, and over the seek bar always seeking; a trackpad's seek pausing until it ends
  - [x] Mac app: the player's volume, and a notice of the volume, the speed and a seek at the top leading corner, shown at once and faded out after a second, with a haptic as the volume reaches 100 %
  - [x] Mac app: the player's window locked to the video's aspect (`contentAspectRatio`), sized to the video when it opens, at one pixel a pixel (`convertFromBacking`) within the screen's visible frame, keeping its area for the next entry; a pinch resizing it about its center, and in full screen entering or leaving it
  - [x] Mac app: the controls staying while the pointer is over them and hiding at once as it leaves the window, the pointer hidden again after a click, and the time's timer running only while the controls show
  - [x] Mac app: Live Text on a paused picture (VisionKit's `ImageAnalyzer` and `ImageAnalysisOverlayView`, the frame from `AVPlayerItemVideoOutput` or AetherEngine's layer), out of the controls' way; a screenshot copied or saved
  - [x] Mac app: the subtitle and audio offsets, the speed among the controls, and the audio's output device (`AVPlayer.audioOutputDeviceUniqueID`)
  - [x] Mac app: the player's window floating on top, a pin among the controls, kept for the next windows
  - [x] Mac app: the controller's buttons lit under the pointer, their tips and menus above them; Quality and Info menus as the web UI's tabs, the quality kept for the playback; Picture in Picture on AetherEngine as on AVPlayer
  - [ ] Mac app: a mini player for music
  - [ ] Mac app: full screen as a state machine that reverts each step that fails, and changes of the screens compared before they are acted on, since EDR's brightness ramps send many
- [ ] Desktop app (macOS, Windows and Linux)
  - [x] On macOS: sign-in as the web UI does (a link code with its QR code, and TV mode), Home, libraries, details and search, and the player: libmpv loaded with purego into MyGo's video element, direct play and HLS as the server decides from the app's capabilities, audio, subtitles and their offset, speed and quality, the keyboard shortcuts, progress reported and resumed, and the season's next episodes played in turn; tested with a fake core and a fake video, and libmpv's binding with a fixture
  - [x] The player's chapters marked on the timeline, and over the time under the pointer its trickplay thumbnail cut from its sheet, its chapter and the time; the next episode beyond the season, looked up as the web UI does (the series' episodes in order); the pointer hidden with the controls
  - [x] The player's window as the Mac app's where MyGo allows: fitted to the video's aspect as it loads, keeping its area and center; the wheel and trackpad seeking across and setting the volume up and down, the axis held for a gesture that ends as the turns pause (MyGo tells no phases); the volume's slider beside mute, kept for the next videos; a notice of the volume, the speed and where the wheel seeks; the keys of the Mac app (up and down the volume, `[`, `]` and `\` the speed, S a screenshot into Pictures through mpv's `screenshot-to-file`); mpv's `audio-device` and `audio-delay` in the audio tab, kept for the next videos
  - [x] The player as the web UI's since it followed the Mac app (clients §6.5): chapters cut out of one rounded track, inset by half the knob; a seek showing its time at once, the old frame hidden behind the spinner after a beat until mpv starts again (`playback-restart`); a video that fails loaded once more where it was, decoded in software; the row without seeking buttons, the elapsed and remaining times beside the timeline, and the speed, subtitles, audio, quality and info as menus above their buttons in dark frosted glass, their text lined up after the column of the checks; the subtitles lifted above the controls by their height (`sub-pos`); a device mpv lists for each of its audio outputs offered once
  - [ ] The player's window locked to the video's aspect as it is resized, a pinch resizing it, Picture in Picture, Now Playing and the media keys, and ⇧S copying a screenshot: MyGo has no aspect lock, magnify events, AVPictureInPicture, MPNowPlayingInfoCenter or remote commands, nor images on the clipboard
  - [ ] Development builds signed ad hoc ask for the keychain after every rebuild; sign them with a stable development identity
  - [x] Television mode beyond sign-in: the top navigation, remote focus and the television's screens ([Television](tv.md))
  - [x] The screens the core does not model call the server's API through the core (`CallServer`) with `libs/proto`'s Connect clients: person pages, the whole cast and crew and the crew alone, and on the details the cast and crew by job, the extras, the collection's banner, and the details' facts, ratings, keywords, links and media
  - [x] The details' recommendations and what the discovery providers tell of a title (budget, takings, next episode, the services streaming it), its acquisition, subtitles and issues for administrators, and genres, studios and keywords opening their items in the library
  - [x] The settings in a layout of their own, as the web UI's, and the user menu: appearance, language and TV mode; the maximum quality and playing the next episode; the user's languages and when subtitles show, saved to every server; the account, its servers in order and Quick Connect; and the devices signed in, signed out
  - [x] The server's administration in the settings, for administrators: the overview of its state, the users, the libraries scanned, the activity with who is playing, the tasks run and the jobs, and the logs filtered
  - [x] Adding and editing users, as the web UI's: members and managed users, their access, ratings and labels, playback, requests and quotas, their passwords, PINs, authenticators and passkeys, and invitation links; and adding and editing libraries: their folders browsed on the server and its rclone remotes with their storage, metadata, scans and missing episodes
  - [x] The server's general settings, API keys and transcoding, as the web UI's: its name, metadata language and country, how long devices stay signed in, the password reset plugin and the network; keys made, their token shown once, and revoked; and the hardware acceleration, encoder, tone mapping, deinterlacing, downmix and transcode folder
  - [x] The server's proxies, as the web UI's: the system proxy, proxies added, edited, tested with their exit address and country, and deleted, and the proxies of the server's own requests
  - [x] The server's storage, as the web UI's: the disks with their usage, rclone, remotes added, configured with the questions they ask, edited, their folders walked and deleted, and the download clients of offline downloads
  - [x] The server's acquisition settings, as the web UI's: its indexers and download clients with why they are left out, the quality profiles of movies and series added, edited and deleted, the qualities' sizes, custom formats and their conditions, delay profiles in order, release profiles and remote path mappings; and the wanted movies and episodes, searched for, all at once or each, and unmonitored, and an RSS sync; and the downloads: the queue with its progress, downloads removed, blocklisted and searched for again, and imported by hand, the history with grabs marked failed, the blocklist, and a folder's files imported; and the subtitles: their providers and translators, the subtitle profiles added, edited and deleted and assigned to libraries, and the pages of searching and saving, synchronization and translation
  - [ ] The rest of the server's administration: the overview's load and containers, plugins with the subtitle providers and translators opening theirs, backups and issues; the account's security and the assistant's settings; a guard against leaving unsaved changes; and the server's new name shown in the list of servers, which the core keeps from sign-in and cannot change yet
  - [x] Discover and requests, as the web UI's: the catalogs' rows and pages, a title with its seasons and episodes, cast, recommendations and similar titles, requesting a movie or seasons of a series, and the requests by status, approved, declined, retried, changed and removed
  - [x] Discover's filters and sorts, discovered people and collections (requested and blocklisted), and on a title its leading crew and whole crew, keywords, collection, ratings, facts and links, its keywords, studios and language opening the popular titles alike
  - [ ] The services' logos beside the ratings and links; downloads
  - [x] The details' More menu, as the web UI's: Play On with the device's remote control, which the Devices settings open too; adding the item to a playlist or collection, and renaming or deleting one; and for administrators editing the metadata, identifying the item, refreshing it and choosing its images, from the providers or a file
  - [x] The details' download badge, genres, studios and keywords opening their items in the library, Request More for a series, and for administrators the acquisition section: monitoring, the quality profile, automatic and interactive searches grabbing a release, and the item's requests, downloads and history
  - [x] Issues, as the web UI's: the More menu and a discovered title reporting a problem, the issue opening once reported; the item's open issues on its details, each opening with its comments, commented on, resolved, reopened and deleted; and a discovered title's Manage panel of its requests, downloads and open issues, opening its item, and the blocklist
  - [x] Switching users on a standalone server, as the web UI's: the user menu's users, those with a PIN locked, and on the television the settings' users as avatars; a PIN pad of four digits, typed or pressed, sent once entered, through the core's new call
  - [x] The assistant, as the web UI's ([Assistant](assistant.md)): its button in the sidebar, the player and the television's navigation bar, and its panel of typed requests with examples, what was heard, the tools run, results to choose by their number, confirmations and the answer streamed; the fast path through the grammar linked into the core (the C ABI's `RunIntent`), the AI path through the core's new `CallServerStream`, and the client actions: playing, controlling the player, its volume, streams and subtitle offset, and navigating
  - [ ] The details' rest, in every layout: Watch Together and carrying out what other devices send, which need the core's C ABI to pass on SyncPlay's updates and the devices' commands, with the player following a group; and the More menu's dialogs checked on the television
  - [ ] Tried on Windows and Linux; signed and notarized on macOS; the app's icon
- [ ] The web UI on the first hls.js release after 1.7.3 that keeps the subtitles after attaching again, without `patches/hls.js@1.7.3.patch` ([Development §1](development.md))
- [ ] The decision on a Jellyfin API compatibility shim

### P22 Real-Device Acceptance
**Scope**: end-to-end playback on real devices, after the clients exist: DLNA media server and Play To on real televisions, with the profiles adjusted to what they do.

**Done when**: a real television browses and plays a library through the media server, and is driven through Play To with progress reported.

**Progress**:
- [ ] DLNA on a real television

### P23 Packaging and Release
**Scope**: the first releases ([Development §7](development.md#7-releases-and-versioning)): `libs/proto` and `libs/plugin` tagged in that order; the server's release binaries and container images published; the official plugin catalog published with the DLNA plugin.

**Done when**: a plugin outside the repository builds against the tagged `libs/proto` and `libs/plugin` with `GOWORK=off` and no `replace`; the release binaries and images of a version are published and the images start.

**Progress**:
- [x] Tag `libs/proto` and `libs/plugin` releases: `libs/proto/v0.1.0`, then `libs/plugin/v0.1.0` requiring it
- [x] Publish the server's release binaries and container images: the Release workflow on a `v*` tag, first v0.1.0, with the image at `ghcr.io/mavioai/mavio`
- [x] The client's and the core's versions as the server's ([Development §7](development.md#7-releases-and-versioning)) in the web UI and the desktop app, which the Android apps, the Apple apps and the core already follow, and About in the settings of the web UI and the desktop app as the Android apps'
- [x] The Apple apps' versions as the server's, set in their built `Info.plist` by the projects' Version phase, and About in their settings as the Android apps': the iPhone and iPad app's in an About group after the Server group, as Apple TV's and the Mac's — the app's name as the servers know it, its version and build, the core's version and the license, and the device's name and ID, maker, model, system and architecture
- [x] Package the first-party plugins and their catalog (`tools/plugindist`); `plugin-catalog` defaults to the `catalog.json` of mavioai/plugins' latest release
- [x] Publish the official plugin catalog: the mavioai/plugins repository, whose Release workflow, run by hand, takes the source of a Mavio release, runs `plugindist:dist` and publishes the packages and `catalog.json` as a release, first v0.1.0

### P24 Storage I/O Efficiency
**Scope**: what the server reads of media on its own, by the cost of reading it ([Optimization §2](optimization.md#2-storage-access-by-storage-class)): storage classes of library paths, keyframes from container indexes, trickplay from keyframes, embedded subtitles cached once on local storage and read while playing on cloud storage.

**Done when**: on a library classed cloud, scans, probes, keyframes, trickplay and playback with embedded subtitles read only a small fraction of each file, asserted by byte counts in tests; on local storage, embedded text subtitles are extracted once per file for every playback after.

**Progress**:
- [x] Storage classes: `core.StorageClass` set per library path or detected from the device, returned with the effective classes by `LibraryService`
- [x] Detection: FUSE mounts by their subtype on Linux, loopback NFS and SMB and macFUSE on macOS, WinFsp volumes on Windows
- [x] Storage policy: whole-file reads, samples, speculative reads and folder pruning by class (`library.PolicyOf`)
- [x] Setting storage classes in the web UI, with its library administration
- [x] Keyframes from Matroska Cues and MP4 sample tables, `mfra` and `sidx`, extracted with the probe; ffprobe only without an index and off cloud storage
- [x] Trickplay from keyframes: Matroska and MP4 sampled through their index, on every storage class; other files decode only their keyframes, falling back to every frame, off cloud storage; ffmpeg on one thread at a low priority
- [x] Chapter images and black borders from keyframes: a keyframe a chapter or point through the same index, in one ffmpeg run, on every storage class; files without an index seek to each, off cloud storage
- [x] Embedded text subtitles extracted once into a persistent cache on local storage; on cloud storage, delivered by the stream that plays the video and never extracted whole
- [x] Subtitle search and download, which writes sidecar subtitles beside the video

### P25 Storage Backends and rclone
**Scope**: libraries on storage the server reaches through a storage port rather than the file system: the local implementation over `os.Root`, and rclone's remotes through an `rclone rcd` the server runs or reaches ([Architecture §9](architecture.md)).

**Done when**: a library on an rclone remote scans, probes, plays and imports downloads through `rclone rcd`, tested against rclone's memory backend; remotes are configured through the API; offline downloads of cloud drives act as a download client.

**Progress**:
- [x] `core.Storage` port and its local implementation; scanning, local metadata, sidecars, writes, playback and imports through it
- [x] `libs/rclone`: rc client and storage over `rclone rcd`, media bytes through a loopback proxy
- [x] Managed and external `rclone rcd`; remote configuration API (`mavio.storage.v1`)
- [x] Offline downloads as a built-in download client, with their jobs recorded in the database
- [x] Distribution of the mavioai/rclone binary: release builds for Linux, macOS and Windows on amd64 and arm64 by the fork's CI, pinned in `mise.toml`, bundled into the container image and packaged beside the server's binaries (`server:dist`), whose default `rclone` is the one beside it
- [x] Hard links within remotes: the fork's `operations/hardlink` (local folders, and SFTP servers with OpenSSH's hardlink extension), used by imports from a remote's download folder into a library path on the same remote, and shown on a download client's folders
- [x] Hard links on SMB shares: the fork's `smb` backend links within a share through mavioai/go-smb2's `Share.Link` (a submodule of the fork), from v1.75.2-mavio.2
- [x] Web UI: remotes in the server settings, rclone folders in the library form's folder picker (`StorageService.ListFolders`), and the offline download clients in the download client settings
- [ ] Manual imports from folders on remotes in the web UI's folder picker
- [ ] Reads of rclone remotes ([Optimization §3](optimization.md#3-reading-remote-storage-through-rclone)), in this order:
  - [x] Every backend, through the rcd and Mavio: in mavioai/rclone, the object cache with its version checks, the storage's statuses and seeking through `--rc-serve`, stream limits set by options, and the fixes of webdav and http (ranges answered with 200) and crypt (the nonce); in Mavio, one `Fs` per remote, the version pinned on every read and the block cache in `libs/rclone` with read-ahead by intent
  - [x] The block cache: read-ahead from the source's keyframes when a playback starts or seeks, and through the next segments' byte ranges for HLS; eviction of the ranges of open items furthest behind their readers
  - [x] The object cache: invalidation by the `ChangeNotify` of the remotes in it, and `If-Match` with the storage's ETag in `Object.Open` of the backends that read by path (s3, webdav, azureblob, swift, oracleobjectstorage and qingstor; googlecloudstorage and b2 already read one version)
  - [x] The backends of §3.2: `FindByListing`, link caches with lifetimes estimated where the storage states none, default stream limits estimated for the drives that throttle downloads, and the fixes of single backends (filelu's ranges, shade's first request and the "Also" column)
  - [ ] Measurements of the fork's drives and the common consumer drives (§3.6), replacing the estimated link lifetimes and stream limits and finding the remotes to read sequentially; a link cache for protondrive once its SDK can read from a kept link
  - [ ] Playback before background reads in the fork's account limits, should the measurements find drives whose accounts take fewer streams than a playback seeking and a background reader hold at once: background reads now take at most one or two streams of a remote, as the library worker runs one job at a time and pauses while clients stream (§1.4), and an open waits for a slot rather than failing
- [ ] Later: remote plugins (plugin processes on other machines), direct links of cloud drives, incremental scans by change notification

### P26 Subtitle Acquisition
**Scope**: porting Bazarr ([Architecture §14](architecture.md#14-subtitle-acquisition-libsacquiresubtitles)): the subtitles movies and episodes lack in the languages of their subtitle profiles are searched, scored, downloaded, processed and upgraded; `plugins/subtitles`, a first-party process plugin with the providers Bazarr's settings offer.

- Subtitle profiles (Bazarr's language profiles), assigned to libraries, movies and series and by tag; subtitle history, blocklist and failed attempts
- `libs/acquire/subtitles`: Bazarr's wanted subtitles, scores, choice of the best subtitle, upgrades and adaptive searching
- Searches of wanted subtitles and upgrades as jobs, a search when a file is imported or found; manual search, download, upload and deletion; sidecars named as Bazarr names them
- `SUBTITLE_PROVIDER` extended; `plugins/subtitles` with Bazarr's providers, their throttling and the anti-captcha services; `subtitles-opensubtitles` merged into it
- Subzero's mods, encodings and language detection in `libs/subtitle`; synchronization as ffsubsync does it
- Storage classes respected ([Architecture §14.3](architecture.md#143-storage-classes)): embedded subtitles never extracted and audio never read on cloud storage

**Done when**: Bazarr's ported cases pass or are skipped with a reason; an end-to-end test with subtitle providers simulated on the loopback interface: an imported movie and episode get the subtitles their profiles want, one is upgraded by a better subtitle, one failing to decode is blocklisted and replaced, and one out of sync is synchronized.

**Progress**:
- [x] Domain and storage: subtitle profiles and their assignment, subtitle history, blocklist and failed attempts, the subtitle settings (`libs/core`, `libs/store`)
- [x] `tools/testport` reads pytest cases; Bazarr's score, mod and provider cases ported
- [x] `libs/acquire/subtitles`: wanted subtitles, scores, choice, upgrades, adaptive searching, language equivalences, ban lists and profiles by tag, as pure functions; release names guessed by `libs/release` and matched as subliminal's `guess_matches`
  - [x] The fields guessit gives Bazarr's scores that `libs/release` lacked, added to it with guessit's patterns: streaming service, audio and video codecs (editions come from Radarr's rules); the same values as guessit for all but 4 of the 940 release names of the ported cases
- [x] `SUBTITLE_PROVIDER` extended: provider listing, video descriptions and several languages in queries, matched properties in results, kinds of failures
- [x] `plugins/subtitles`: the plugin, archives (zip, RAR, 7z), throttling, proxies and FlareSolverr, anti-captcha services (Anti-Captcha, CaptchaAI, DeathByCaptcha); OpenSubtitles.com moved in, `subtitles-opensubtitles` removed
  - [x] The plugin: provider settings, searches of every enabled provider at once, Bazarr's throttling by kind of failure kept in its data folder, OpenSubtitles.com ported from Bazarr's provider (titles found by name without an IMDb ID, forced and translated subtitles filtered, its retries and failures); `subtitles-opensubtitles` removed
  - [x] Archives: zip, RAR and 7z, and subtitle files served bare, told apart by their content; the subtitle picked as Bazarr's `get_subtitle_from_archive`, by episode title (difflib's ratio), number (read as guessit reads file names) or the first for a movie; Bazarr's archive cases ported
  - [x] Network: one proxy for every provider (HTTP, SOCKS4, SOCKS5; one of the server's proxies since P31) with Bazarr's list of hosts reached directly; Cloudflare's challenges solved with FlareSolverr (through the challenge solvers since P31), whose cookies and user agent are reused per host; captchas solved by Anti-Captcha, CaptchaAI or DeathByCaptcha (reCAPTCHA v2 and images), as Bazarr's pitchers
  - [x] JSON APIs with accounts: SubDL, SubSource, Jimaku, Assrt, BetaSeries, Titlovi, LegendasNet, SubX, Subs.ro, HDBits, Ktuvit, SubsDump, Subsarr
  - [x] JSON APIs without accounts and other protocols: Gestdown, AnimeTosho (both), Tsukihime, Subtis, RegieLive, Bayflix, Vladoonmooo, Subsynchro, Wizdom, BSPlayer, NapiProjekt, Napisy24; AniDB and the anime lists for anime IDs
  - [x] Sites scraped without accounts: AnimeKalesi, AnimeSubInfo, GreekSubs, GreekSubtitles, Hosszupuska, Nekur, PrijevodiOnline, SousTitres.eu, SubClub, Subf2m, Subs4Free, SubsCenter, SubsSabbz, SubsUnacs, SubtitleCat, Subtitrari Noi, Subtitriid, SubtitulamosTV, SuperSubtitles, Titrari, TVSubtitles, YavkaNet, YIFY Subtitles
  - [x] Sites with logins, cookies or captchas: Addic7ed, AvistaZ, CinemaZ, Karagarga, LegendasDivx, Pipocas, Subs4Series, Titulky, TurkceAltyazi.org, XSubs, Zimuku
  - [x] Provider caches (title and show IDs, search results, sessions) kept in the data folder across restarts by `internal/cache`, as Bazarr's region cache on its file backend; the archives of downloads stay in memory
  - [x] Jimaku's AniList IDs and AniDB episode offsets through `internal/anidb`, as Bazarr's refiners give them
  - [x] Release names read by `libs/release` where providers need guessit's properties other than season, episode, year and title (Tsukihime's streaming service, telling its releases apart); the seasons and episodes of names, as of files in archives, keep the guessit readings of `scrape` and `archivemix`
  - [x] The name sanitizing and release group helpers of the providers merged into `scrape`, with tests of `sitekit`
  - [x] Random user agents from Bazarr's list where Bazarr picks them; GreekSubtitles' files decoded as Windows-1253
- [x] `SubtitleService` and the jobs: subtitle profiles, their assignments and the subtitle settings, wanted subtitles, wanted searches, upgrades, a search at import and scan, manual search, download, upload, deletion, history, blocklist; `subtitle.downloaded` activities; synchronization after downloads under the settings' score thresholds and by hand, against the audio on local and network storage and against another subtitle file on every storage class
  - [x] `apps/server/internal/subtitles` and `SubtitleService`: profiles, assignments and settings, wanted subtitles found from the profiles and the streams, wanted searches and upgrades as recurring jobs, a search once a new or changed file is probed and its item refreshed, imports included, manual search, download, upload, deletion, mods and blocklisting by hand, history and blocklist; unusable subtitles blocklisted, failures to save not; `subtitle.*` activities; synchronization against the audio after downloads under the thresholds and by hand, on local and network storage only, and by hand against another subtitle file of the video on any storage; the NapiProjekt hash of local and network files; subtitles saved beside their videos, in a folder of the video's folder or in the item's folder within the metadata folder, where scans find them too
  - [x] Wanted subtitles kept in a table, updated by searches, manual changes and scans, and refreshed at startup and when profiles, assignments or settings change
  - [x] Items' folders in the metadata folder, with their artwork and subtitles, removed once the items no longer exist, by the daily `jobs.cleanup`
- [x] OpenSubtitles hashes kept per file until it changes: on its media source, which scans replace when the file changes
- [x] Embedded subtitles: counted as present where the settings say so; extracted to sidecars by hand on local and network storage from the playback cache, never on cloud storage
  - [x] Counted as present where the settings say so, PGS, VobSub and ASS ignored as they say
  - [x] Extracted to sidecars by hand on local and network storage from the playback cache
- [x] Subzero's mods (common, tags, HI removal, OCR fixes with its dictionaries, colors, emoji, RTL, upper case, offsets, frame rates, two-point fit) and UTF-8 in `libs/subtitle`; hearing-impaired detection from text; language detection of sidecars without a language, Chinese scripts told apart
  - [x] Subzero's mods (`Subtitle.ApplyMods`): every mod by its Bazarr identifier, in Subzero's order and with its rules (exclusive mods, merged offsets, mods per language, the upper-case check, cues dropped when empty), Subzero's expressions run by regexp2; the OCR fix dictionaries, emoji, public suffixes, guess_language's models and the CC-CEDICT character sets generated by `internal/cmd/subzerogen`; results the same as Bazarr's own code on 25 scenarios (`testdata/mods/golden.py`)
  - [x] UTF-8: `ToUTF8` converts subtitles in legacy character sets
  - [x] Hearing-impaired detection from text (`DetectHearingImpaired`), as Bazarr's `parse_for_hi_regex`
  - [x] Language detection (`DetectLanguage`), as guess_language without spelling dictionaries; Chinese told apart by the character sets of hanzidentifier (`zh-Hans`, `zh-Hant`, `zh` when only shared characters appear; `DetectChineseScript`)
  - [x] Applied to downloads by the settings' mods and to sidecars by hand (`ModifySubtitle`); mods the settings name are checked
  - [x] ftfy's text fixes, which Bazarr applies to every subtitle it saves (mojibake, HTML entities, control characters): `subtitle.FixText`, a port of ftfy 6.3.1 compared with it
  - [x] Styles and comments of ASS and SSA files kept through the mods, which work on the cues: the script as read, with only the changed cues rewritten
- [x] Silero VAD (`libs/media/vad`): the 16 kHz model's inference in Go, its weights read from Silero's ONNX file by `internal/cmd/silerogen` and embedded, probabilities within 1e-5 of onnxruntime's on generated noise and on Silero's test recording (the `speech.wav` fixture); a minute of audio takes 0.16 s on ten cores of an M1 Max, 0.5 s on one
- [x] Synchronization (`libs/media/subsync`, ffsubsync's algorithm over Silero's speech): the speech of cues and of audio read by ffmpeg, alignment by FFT cross-correlation with the frame rate ratios, the golden-section search and the inferred ratio, ffsubsync's quality gate; offsets, ratios and scores the same as ffsubsync's on generated subtitle pairs (`testdata/golden.py`); two hours of subtitles aligned in 0.25 s
- [x] End-to-end tests (`apps/server/internal/server/subtitles_test.go`, `subtitle_flows_test.go`)
  - [x] A scanned film gets the French subtitles its library's profile wants from the subtitles plugin against a fake Subsarr on the loopback interface; deletion, upload, mods by hand and the settings' checks through `SubtitleService`
  - [x] A film and an episode grabbed from a fake Newznab indexer through a fake SABnzbd and imported get their French subtitles at once; the film's best subtitle, failing to decode, is blocklisted and replaced by the next, 2.5 s late on the speech recording that is the film's audio and synchronized against it; the upgrade task replaces the episode's with a better one once Subsarr has it
  - [x] The episode's French subtitles translated to Spanish by hand with a fake Lingarr, credited; Whisper, a fake whisper-asr-webservice, detects the film's audio is French from its first 30 seconds and translates it all to English, the plugin reading the audio through the host API
- [x] Translation and transcription, as in Bazarr ([Architecture §14.5](architecture.md#145-translation-and-transcription)): by hand only, through `SUBTITLE_TRANSLATOR`; Whisper transcribing to the audio's language or translating to English only, as a provider
  - [x] `SUBTITLE_TRANSLATOR` and `SubtitleService.TranslateSubtitle` and `ListSubtitleTranslators`: external files and, on local and network storage, embedded text streams translated as `subtitles.translate` jobs, in the translators' batches, with or without SubRip's markup, the format kept or SubRip, credited, recorded as `translated` at the settings' default score
  - [x] Google Translate (its free page for phones, as deep_translator), Gemini (key rotation and rest, batches split, right-to-left lines embedded) and Lingarr in `plugins/subtitles`
  - [x] Whisper as a provider of `plugins/subtitles`: the audio streamed from the host API (`/subtitles/audio/{token}`, 16 kHz PCM aligned with the video, only on local and network storage), the language from the streams' tags or detected, Bazarr's mappings and ambiguous codes

### P27 AI Gateway and Subtitle Translation
**Scope**: porting Lingarr: subtitles translated by AI models through `plugins/ai` ([Plugins §8.15](plugins.md#815-ai-gateway-and-agent-sessions)), which holds every AI credential and conversation, and by the translation services Lingarr supports; Lingarr's prompts, context lines, batches, retries, line splitting, automation and statistics in the server; the translators of P26 (Google, Gemini, Lingarr) replaced.

- `AI_GATEWAY` and `AGENT_SESSION`; process plugins reached over loopback TCP where Unix sockets are missing; the TypeScript SDK of process plugins (`libs/plugin/ts`)
- `plugins/ai` on pi-ai and pi-durable: providers with API keys and OAuth logins, subscriptions included, providers added by configuration, durable sessions
- The server's AI administration: providers, models, keys and logins relayed to clients
- Lingarr's translation in the server: its prompts and context lines, batches answered as JSON, the fallback chain, retries, line splitting, overlap fixing, automation by library, proofreading and statistics, the AI's through the gateway
- The translation services in `plugins/subtitles`: DeepL, LibreTranslate, Google, Bing, Microsoft and Yandex

**Done when**: Lingarr's ported cases pass or are skipped with a reason; an end-to-end test translates an episode's subtitles with a model served by a fake OpenAI-compatible API on the loopback interface through the built `plugins/ai`, retrying a rate-limited batch, and with a fake translation service.

**Progress**:
- [x] Process plugins over loopback TCP where Unix sockets are missing (Windows)
- [x] `AiGatewayService` and `AgentSessionService` in `libs/proto`
- [x] The TypeScript SDK of process plugins (`libs/plugin/ts`): handshake, token checks, HTTP routes, the host's transport
- [x] `plugins/ai`: every provider of pi-ai, API keys and OAuth logins relayed as events and prompts, credentials in its data folder, custom OpenAI-compatible providers, completions with output schemas, sessions in SQLite surviving restarts; built by Bun for every platform and seeded in the container image
- [x] The server's AI administration (`AiProviderService`, `AiConversationService`): providers, models, keys and logins forwarded to the AI gateway plugin; an end-to-end test with the plugin built by Bun and a provider served by a fake OpenAI-compatible API
- [x] Lingarr's translation in the server: AI models (`ai/<provider>/<model>`) through the gateway, a cue at a time with context or in batches answered as JSON, and plugin translators, chained by language match with fallbacks; retries, line splitting, overlap fixing, validation, proofreading (`ProofreadSubtitle`), automation (`subtitles.translate_wanted`) and statistics (`GetSubtitleTranslationStatistics`) from the translations' records; the end-to-end test translates an episode's subtitles through the built `plugins/ai` with a fake OpenAI-compatible API, retrying a rate-limited request, then proofreads it
- [x] The translation services in `plugins/subtitles` (DeepL, LibreTranslate, Google, Bing, Microsoft, Yandex) with their languages; the translators of P26 (Google Translate's phone page, Gemini, Lingarr) removed
- [x] Lingarr's test cases ported by `tools/testport` (translation, language matching, the automation, SSA): vector drawings left out of the text translated, a region's sibling no longer matching a language (pt-PT for pt-BR), empty answers not given as context, malformed batches retried, sources for the hearing impaired after others, dialogue lines without a layer read
- [x] The end-to-end test also translating the episode's subtitles with LibreTranslate through `plugins/subtitles`, its server a fake on the loopback interface; the unofficial endpoints of Google, Bing, Microsoft and Yandex checked against the real services by hand (2026-10-14)
- [x] Proofreading cues whose timing changed since the translation, paired with their sources by order, exact timing or overlap; logins (`WatchAiLogin`), completions (`StreamAi`) and agent answers (`StreamAgentMessage`) streamed; the conversations of deleted sessions purged from pi-durable's database when the plugin next starts
- [ ] Later: the clients' warning of the risk of subscription logins, left to the administrator to accept; the plugin verified on Windows
### P28 Accounts
**Scope**: the account design of [Accounts](accounts.md): the choice of mode on first start; device keys and short-lived access tokens refreshed by signed nonces, signed media URLs, API keys; in standalone mode, the administrator, members and managed users, library access records, PINs and switching on the administrator's devices, invitation links, Quick Connect and recovery from the command line; in mavio.dev mode, claiming, sign-in assertions, access records synchronized from mavio.dev with revocations, code sign-in for televisions, Homes with managed accounts and switching, friends and Mavio Pass; [mavio.dev](mavio-dev.md) itself (`apps/website`) with its push to servers, the relay (`apps/relay`), the name servers of `s.mavio.fyi` (`apps/dns`) and servers' certificates.

**Done when**: an end-to-end test through the API: a standalone server signs in its administrator and a member with a password and a passkey, refreshes a session with the device key and refuses a replayed nonce, creates a member from an invitation link, hides a library and a rating the member's access record excludes, and switches from the administrator to a managed user with its PIN; a server claimed by a simulated mavio.dev signs in an account with an assertion only once its access is accepted, ends its sessions when the access is revoked while keeping its watch history, deletes a managed account's data when it is removed from its Home, and keeps refreshing open sessions with mavio.dev stopped.

**Progress**:
- [x] Choice of mode on first start: the account settings, the mode in `GetAuthInfo`, and standalone setup through `CreateFirstUser`; setting up in mavio.dev mode comes with claiming
- [x] Sessions and device keys; access tokens refreshed by signed nonces; API keys stored as hashes: sessions bound to the device's Ed25519 key, hour-long access tokens authenticated with a key derived from the server's identity key in `identity.key`, `StartRefresh` and `RefreshSession`, `SessionIdleDays` with the daily cleanup, and the device keys and refreshes of the web UI, the dev player and the shared Rust core
- [x] Signed media URLs: `signed/{token}/{path}` for one session and the first segments of a path, under a key derived from the identity key; playbacks' URLs expire with the playback and images' after 12 to 24 hours; the URLs of images, collages, trickplay sheets and chapter images in responses, used by the web UI, the dev player and the shared Rust core; the unsigned paths take bearer tokens and plugins
- [x] Standalone users: the administrator, members, managed users, PINs, restriction profiles, sign-in throttling: user kinds with one administrator, credentials in a table of their own, `UserService.SetPin`, managed users made members by a password, and failed sign-ins throttled per name and address
- [x] Passkeys and TOTP for standalone sign-in: discoverable passkeys at the host of the request's origin, TOTP as the second factor of passwords with sealed secrets, and a software authenticator for tests
- [x] Library access records and their enforcement: `LibraryAccess` apart from the user's policy, with allowed and blocked labels matched against the tags items inherit from their ancestors, in queries and single-item checks alike
- [x] Invitation links, Quick Connect and switching on the administrator's devices: invitations stored as token hashes, creating members with a password or passkey or converting a managed user, their uses counted atomically and expired ones purged daily; switching that moves the session to the target after its PIN, throttled per user
- [x] Recovery of the administrator from the command line: `mavio admin reset-password`, which sets a new password, turns off TOTP and ends the administrator's sessions in a standalone server's database
- [x] Server identity keys, claiming, reclaiming and the server's connection to mavio.dev: the server's ID from its identity key, `AuthService.ClaimServer` and `claim-token`, `mavio admin unclaim`, JWT-signed calls to `mavio.cloud.v1.ServerService`, and the link that holds the WebSocket and applies changes after its cursor, tested against a simulated mavio.dev; the kinds of changes come with access records
- [x] Sign-in assertions, access records and revocations on the server: `AuthService.SignInWithAssertion` against mavio.dev's cached key set, the kinds of changes applied to users and sessions, `PublishLibraries`, and the RPCs of the server's own credentials and users refused in mavio.dev mode
- [x] mavio.dev: accounts, sign-in assertions, code sign-in for televisions, access records, invitations and revocations: `apps/website` on TanStack Start and better-auth with passwords, passkeys, TOTP and device codes, `ServerService` and `AccountService` over PostgreSQL with their changes, and pages for claiming, servers, access records, invitations and the account; tested against PGlite, and end to end with a server claiming and signing in through the Worker in workerd (the server fetches changes once the push exists)
- [x] mavio.dev's e-mail through Cloudflare Email Service and rate limits: verifying addresses before signing in, resetting passwords, which ends the account's sessions, and the `credentials`, `mail` and `codes` buckets per client address
- [x] Telling accounts of invitations, friend requests and Home invitations by e-mail
- [x] Suspending accounts by mavio.dev's staff, which sends the suspension to the account's servers: the `staff` role on better-auth's admin plugin, `/staff` finding, suspending and restoring accounts and setting their Pass
- [ ] Deploying `apps/website` from CI: the Hyperdrive configuration, the secret and the migrations
- [x] mavio.dev's pages drawn as the web UI, in English and Simplified Chinese: the `website` platform's strings in `libs/design/strings`, the language of `Accept-Language`, the sign-in card on a wall of posters and the account's pages in groups of rows
- [x] mavio.dev's landing page, privacy policy and terms of service, and its documentation at `/docs` on fumadocs with its ZBSearch search
- [ ] Writing mavio.dev's documentation: installing a server, adding libraries, the apps, accounts, Homes and Mavio Pass; its pages are placeholders
- [x] Receiving mail at `support@mavio.dev` through Cloudflare Email Routing
- [x] Checking servers' published addresses from mavio.dev with Workers' outbound TCP connections, after `PublishConnections` and when listing finds them six hours old, given to clients as `Server.connection_checks`
- [ ] Running PostgreSQL on VMs with a streaming replica and its WAL archived to R2, reached through Hyperdrive
- [x] mavio.dev: friends, Homes, managed accounts and their conversion, switching, Mavio Pass and frozen Homes: `FriendService` and `HomeService`, switching with PINs through Mavio's better-auth plugin, managed accounts' restriction profiles applied by servers, and the pages of the Home and friends
- [x] Buying and renewing Mavio Pass: Stripe Checkout, the customer portal and the webhooks extending the Pass by each paid period, and `/pass`
- [ ] Setting up Stripe for Mavio Pass: the product and its two prices, the webhook endpoint, the customer portal, taxes, and the Worker's Stripe variables and secrets
- [x] mavio.dev: the push to servers through Durable Objects, with changes fetched after a cursor: `NoticeHub` holding each server's hibernating WebSocket, notified after the requests that record changes; tested end to end with a server in workerd
- [x] `apps/dns` and servers' certificates through ACME DNS-01 challenges: the zone computed from names with `miekg/dns`; `ServerService.SetAcmeChallenge`, `ClearAcmeChallenge` and `CreateAcmeBinding` over Cloudflare's DNS API and Google's Public CA API; the server's `internal/certs`, which obtains and renews `*.<ID>.s.mavio.fyi` from Let's Encrypt or Google Trust Services with ACME Renewal Information and serves it over HTTPS; tested against an ACME CA simulated in `certstest`
- [ ] Running `apps/dns` on two name servers, delegating `s.mavio.fyi` to them from `mavio.fyi` with NS records, and adding `s.mavio.fyi` to the Public Suffix List
- [x] `apps/relay` and relay tickets: the relay splicing clients' connections by the ClientHello's name to servers' connections back, servers authenticated by their identity keys; `AccountService.CreateRelayTicket`, `ServerService.ListRelays` and `SetRelayRegion`; the server's `internal/relay`, which keeps a connection to the nearest relay and serves TLS on the connections it relays; tested on each side against the other's protocol, with the tickets checked against a shared vector
- [ ] Running `apps/relay` on VMs in Europe, the United States and Singapore, with the relays' A and AAAA records in `apps/dns`'s configuration and `RELAYS` and `RELAY_TICKET_SECRET` in the Worker's
- [x] The web UI: `/setup` choosing the mode on a new server, opened by the server on first start, where the first Mavio account to sign in claims the server through the authorization request the server pushes to mavio.dev (`AuthService.StartSignIn`, `/authorize?request_uri=…`); one sign-in, a Mavio account's through mavio.dev's authorization code flow with PKCE (`/authorize`, `/auth/callback`, `/api/oauth/token`) into a session of the device key, restricted to the administrator on a server's own web UI and pointing everyone else to app.mavio.dev, or a standalone server's; every server of the account at the first of its published URLs that answers; link codes on televisions; signing out of every session; switching a standalone server's users with PINs; signing in with passkeys and TOTP codes, and managing passkeys, TOTP and PINs
- [x] A QR code of the server's address on a new server's television setup, and of mavio.dev/link beside a television's link code, in the web UI and the Apple and Android apps; the desktop app shows one beside its link code
- [ ] Signing televisions in from the iPhone and Android apps: Sign In a TV scanning the QR code or taking the code typed, links to mavio.dev/link opened as Universal Links and App Links, the association files on mavio.dev, and `link_code_in`, `check_link` and `answer_link` in `libs/client-rust`; the Android app's release signing fingerprint in `ANDROID_CERT_FINGERPRINTS`, and the links tried on devices against mavio.dev
- [x] Reaching a Mavio account's servers through the relay when none of their published URLs answers, those found closed tried last, and renewing the relay's ticket before it expires, in `libs/client-ts` and the shared Rust core
- [x] Managing the account, its Homes, friends and access records inside the web UI rather than on mavio.dev's pages: Mavio Pass, the PIN and invitations under Account, and the Home, Friends and Sharing sections, over `libs/client-ts`'s queries and actions at mavio.dev
- [x] Deploying app.mavio.dev: the web UI built with `VITE_MAVIO_DEV_URL` on Cloudflare at that address
- [x] The apps (Apple, Android and desktop) and the shared Rust core: the same as the web UI, Mavio accounts signing in with mavio.dev sessions of their own (bearer sessions and television codes)
  - [x] The core (`account.rs`): link codes (the device code grant), the browser's sign-in to a loopback address with PKCE, the session of the device key renewed by its signature, the account's servers signed in to with assertions and kept in step with its list, and signing out of every session; in the C ABI, and the desktop app's sign-in
  - [x] The account's calls in the UniFFI bindings, and the Apple and Android apps' sign-in

### P29 Assistant
**Scope**: the assistant of [Assistant](assistant.md): the grammar of `libs/intent` on its hosts; `AssistantService` with the tools, slot resolution, confirmation and client actions; remote tools, code mode, rolling conversations and memory in `AGENT_SESSION`; voice sessions in `plugins/speech`, a Python process plugin on Pipecat providing `VOICE_SESSION` and, for subtitles, `SPEECH_TO_TEXT`, relayed by the server with session tokens, steered and aborted; the clients, the web UI first.

- The fast path: `libs/intent`, its grammars, cases and WASM build, run by the native clients and the server
- `AssistantService`, the tools and the client actions; the assistant settings
- The AI path: remote tools, code mode, conversations and memory in `plugins/ai`
- Python plugins: the uv workspace, `tools/nx-uv`, `libs/proto/gen/python`, the Python SDK `libs/plugin/python`, packaging with python-build-standalone in `tools/plugindist` and the container image
- Voice: `plugins/speech` with its pipeline, services and models, `StartVoiceSession`, the relay and session tokens, `SteerAsk` and `AbortAsk` with held effects, steering and aborting in `AGENT_SESSION`, kept speech; subtitle transcription by its transcribers
- The clients' assistant: the web UI, then the Apple, Android and desktop apps

**Done when**: an end-to-end test through the API: with no AI gateway plugin, requests in Chinese and English pause, seek and switch the subtitles of a fake device, play a title named by a homophone of its name, and a request requiring confirmation is confirmed and another canceled by voice; with the built `plugins/ai` and a model served by a fake OpenAI-compatible API on the loopback interface, a request the grammar does not match runs tools as the user through code mode, a tool call interrupted by restarting the plugin is run once, and a memory learned in one conversation is used in the next; a voice session through the built `plugins/speech`, with fake recognition and synthesis services on the loopback interface, takes a recording paused mid-sentence as one steered request, is interrupted by barge-in with its run aborted, and keeps the answer's speech; its faster-whisper transcriber, on the tiny model, transcribes an episode's subtitles; in the web UI, a spoken request plays a title.

**Progress**:
- [x] `mavio.intent.v1` (`Intent`, `ParseIntentRequest`) and `mavio.assistant.v1` (`AssistantService`) in `libs/proto`
- [x] `libs/intent`: the grammar format, normalization, the grammars of Chinese (Simplified and Traditional), English, Japanese, Korean, German, French and Spanish with their replies and examples, the dialog state and their cases; the WASM build (`intent:wasm`), run by the server on wazero and by `libs/client-ts`, each against the cases
- [x] `AssistantService` and the tools in `apps/server`: slot resolution with pinyin, client actions, other devices through `SendCommand`, the activity log; the assistant settings in the server settings and who may use the AI path ([Domain Model](domain.md))
- [x] Remote tools in `AGENT_SESSION` and `plugins/ai`: declarations, `WatchAgentToolCalls`, `SubmitAgentToolResult`, the server's record of calls by ID, `AddAgentMessages`
- [x] Code mode in `plugins/ai`, tested under `bun test`
- [x] Code mode's QuickJS sandbox checked in the built Bun executable on macOS (arm64), by `TestAssistantAI`
- [ ] The same on Linux and Windows
- [x] Rolling conversations and memory: idle time and days, retention, `EndAgentSession` and consolidation, the memory RPCs and `recall`
- [x] The first speech path, replaced by `plugins/speech` below: `SPEECH_TO_TEXT` and `TEXT_TO_SPEECH`, `plugins/voice` with whisper-asr-webservice and the OpenAI-compatible APIs, `StartListening` with Silero VAD ending utterances, `/assistant/speech` and `GetAssistantHints`, and the web UI's `SpeechRecognition`, `speechSynthesis` and server voices
- [x] Subtitle transcription as the server's source over the recognizers: `audio_url` and `audio_streams` of `SubtitleVideo` reserved, `/subtitles/audio` replaced by `/speech/audio`, and P26's end-to-end test moved to it
- [x] The web UI: the panel, capture by `AudioWorklet`, the Assistant settings and the assistant's part of the AI settings
- [x] The end-to-end test of **Done when** through the API: `TestAssistant` (the fast path, listening and transcription) and `TestAssistantAI` (code mode, a call interrupted by a restart, memory)
- [ ] The web UI's part of **Done when**: a spoken request plays a title
- [x] `read_subtitles`, the tool reading an item's subtitle up to the position the user has reached
- [ ] Deciding which tools require confirmation beyond `request_title`
- [ ] A prototype of `plugins/speech` before the rest: one pipeline over the server's relay with faster-whisper, Kokoro and an OpenAI-compatible service, Smart Turn on Chinese and English recordings, steer and barge-in, the web UI's echo cancellation in Chrome, Safari and Firefox, and the package's size and wheels on each platform
- [x] The uv workspace, the Python messages of `libs/proto` and the Python SDK: `serve` on Hypercorn, `host_client`
- [ ] `tools/nx-uv` in place of the Python projects' `project.json`, and `internal/testplugin` ported to the Python SDK
- [x] `VOICE_SESSION` and `SPEECH_TO_TEXT` in `libs/proto` in place of the first speech path's contracts; `plugins/voice` and its whisper dependency deleted
- [x] `plugins/speech`: the pipeline, the protocol's serializer, the Mavio assistant service, the bundled services and their settings, model downloads, the transcription worker
- [x] The server: `StartVoiceSession`, the relay and session tokens (`Mavio-Voice-Session`, `Ask` alone until `SteerAsk` and `AbortAsk` exist)
- [x] The server: `SteerAsk` and `AbortAsk` with held effects, kept speech from the relay
- [x] The session's turn settings (longest pause, commit delay, idle time) in the assistant settings, in place of the server's constants; the session ending after the idle time, and the modes `push_to_talk` and `dictation`, in the pipeline; the recognizer and voice of the language and the user's hints taken by the pipeline
- [x] Steering and aborting in `AGENT_SESSION` and `plugins/ai`, on pi-durable's steer queue and conversation aborts
- [x] Packaging `plugins/speech` in `tools/plugindist` for the platforms its wheels cover, and seeding it in the container image
- [ ] The end-to-end voice test of **Done when**, through the built `plugins/speech` with fake services: a steered recording, barge-in aborting the run and the answer's speech kept; its Whisper transcriber on an episode with a fake speaches, in place of the transcription coverage the server's tests lost with `plugins/voice`; and a test of the AI path dropping the held calls of a steered run
- [x] Whisper on speaches, the container dependency `speaches` with its CPU and CUDA images, in place of faster-whisper in the plugin; the container engine's GPU given by CDI or the NVIDIA runtime
- [x] Packages slimmed: resampy, numba and sympy excluded from the uv workspace, pip and CPython's tests left out (265–340 MB per platform)
- [x] Barge-in once two words are recognized rather than at the start of speech, each Chinese or Japanese character a word, so that a cough does not abort the answer
- [x] More of Pipecat's services bundled: AssemblyAI, Soniox, Speechmatics and Google Cloud recognizing, Piper, Soniox and Google Cloud speaking; the users' hints passed to Cartesia's ink-2 models (ElevenLabs takes none). Azure's SDK, under Microsoft's licence, and MLX Whisper, needing PyTorch, are not bundled
- [x] The progress of `download-models` shown as a task's: `HostService.ReportTaskProgress`, by model and Kokoro's bytes
- [x] The package of `plugins/speech` for Windows x64, with a Go launcher; none for macOS on Intel, which ONNX Runtime has no wheels for, or Windows on Arm, which loudness, sentencex and soxr have none for
- [ ] The Windows package run on Windows
- [ ] Later: SmallWebRTC as a transport beside the WebSocket, for weak networks, with TURN on mavio.dev for servers reached through the relay and UDP ports in the container image
- [ ] Later: Opus for the answer's speech on the WebSocket
- [x] The web player: queues of several items, which the assistant's play actions ask for, the player's next and previous moving through them (`apps/web/src/assistant/panel.tsx`, `apps/web/src/queue.ts`)
- [ ] The web player: the assistant's subtitle offset handed to the player's own; V listed with the player's shortcuts
- [ ] Services Pipecat lacks for Chinese, Volcengine and Alibaba Cloud, as services of `plugins/speech`
- [x] The Mac, iPhone and iPad apps: the orb and cards, the assistant button in the header or sidebar, the television bar and the player's controls, the Mac's key held to talk, voice sessions with `AVAudioEngine`'s voice processing, and the client actions on their screens and players
- [x] Apple TV: the assistant button starting a voice session with a microphone connected to the Apple TV, an iPhone's, an iPad's or a headset's, else opening the system's keyboard for the Siri Remote's dictation; the orb and cards over the pages and the player, Back dismissing them; the client actions on its screens and player
- [x] The iPhone and iPad and Apple TV apps' Assistant settings, as the web UI's and the Mac's, in This Device, for the server chosen: the memories, each forgotten from its menu (on Apple TV the one its row opens), a new one remembered, all forgotten after confirming; the conversations, each read with its messages copied (not on Apple TV) and their kept speech played, or deleted; the model and the kept speech shared in `MavioCommon`
- [ ] The Apple apps' rest: the App Shortcut Talk to Mavio and App Intents; on Apple TV, the Continuity device picker connecting an iPhone or iPad as the microphone, and a voice session and the dictation checked on an Apple TV; the Assistant settings checked against a server on an iPhone and an Apple TV, and their choice of microphone, which the web UI and the Mac have
- [x] The Android apps: voice sessions with `VOICE_COMMUNICATION` and its echo canceler, the audio captured from the start kept until the session's WebSocket opens and then sent in order, as the web UI's; the orb and cards; the assistant button in the header, the TV's navigation bar and the players; push to talk on Android TV with the remote's search and assistant keys; the launcher shortcut, the Quick Settings tile, and the voice search's intents
- [x] The Android apps' Assistant settings, as the web UI's, on the phone and the television: the memories, each forgotten from a menu of three dots, a new one remembered, all forgotten after confirming; the conversations, each read with its messages copied and their kept speech played, or deleted; checked on a phone
- [ ] The Android apps' rest: a voice session checked by speaking on a phone (the television's was); `MediaSession`'s play-from-search; the Assistant settings' choice of microphone, which the web UI and the Mac have
- [x] The desktop app on macOS: voice sessions captured by the voice processing I/O unit of AudioToolbox through purego, its echo cancelled, or by a HAL unit for a microphone chosen in the Assistant settings; the audio captured from the start kept until the session's WebSocket opens; the orb drawn by a Kage shader and the cards as the web UI's, the answer's words lit as they are spoken; the assistant button in the header, the television bar and the player's controls tapped or held, the orb likewise, and V tapped
- [ ] The desktop app's rest: a voice session checked by speaking on the Mac; capture on Windows and Linux, which keep the typed panel; V held to talk, which needs MyGo to give a key's release to a shortcut; the cards rising as they come; the dictation of the AI conversations' message field and the playing of an assistant's answer kept as spoken; a message sent there with Enter as the web UI's, rather than ⌘↩, which needs MyGo's multi-line field to submit
- [ ] More languages in the grammar
- [ ] Later: converting speech in the server's process, through pure-Go bindings of FFmpeg's libraries loaded with purego, rather than an ffmpeg child process

### P30 Container Dependencies
**Scope**: the container dependencies of [Architecture §16](architecture.md#16-container-dependencies-libscontainers) and [Plugins §11](plugins.md#11-container-dependencies): `libs/containers` with engine detection and the Engine API client; the manifest's `containers`, `PluginContainer` and the management and host RPCs; managed dependencies on Linux, the server on the host first, then in a container; external dependencies with their commands; the first dependency declared; the web UI.

- `libs/containers`: endpoints, checks, the client over Unix sockets, named pipes and loopback TCP
- The manifest's `containers` in `mavio.plugin.v1`, `PluginContainer` in `libs/core` and `libs/store`, `GetContainerRuntime`, `ListPluginContainers`, `SetPluginContainer`, `HostService.ListContainers`
- Managed dependencies: pulls as jobs, names and labels, the `mavio` network, health checks and restarts, reconciliation, removal on uninstall
- External dependencies: health checks, the `docker run` and Compose commands with their GPU variants
- The first dependency declared, and the web UI's dependencies in the plugin's page

**Done when**: an end-to-end test on Linux with Docker (skipped without it): a test plugin declaring a small HTTP image gets a managed dependency ready at the address its `ListContainers` returns, from a server on the host and from a server in a container with the socket mounted; the container is replaced when the declared digest changes, restarted after it is killed, and removed with its volume when the plugin is uninstalled; with no engine, the same dependency made external at the address of a container started by its generated `docker run` command becomes ready.

**Progress**:
- [x] `libs/containers`: endpoints, detection, API version negotiation, the client over Unix sockets, named pipes and loopback TCP; tested against a fake engine and, when one is found, a real one (`TestEngine`, run on Docker 29 through OrbStack on macOS)
- [x] Contracts, domain and storage: the manifest's `containers` and their validation, `PluginContainer` in `libs/core` and `libs/store`, `GetContainerRuntime`, `ListPluginContainers`, `SetPluginContainer` and `HostService.ListContainers`, the `container-endpoint` setting; external dependencies are kept and health-checked, and choosing managed answers `UNIMPLEMENTED` until the next step
- [x] Managed dependencies, the server on the host: `containers.Supervisor` creates the `mavio` network, pulls missing images, replaces a container whose `dev.mavio.spec` differs, publishes its port on loopback, waits for its health check and restarts it with backoff after three failed checks; managed dependencies start and stop with their plugins, are removed with their volumes on uninstall and reconciled at startup; the `container-prefix` setting; tested against an in-memory engine (`containerstest`) and on Docker 29 through OrbStack (`TestEngineSupervisor`)
  - [x] Pulls as `plugin.container_pull` jobs on a worker of their own, their progress in `TaskService.ListJobs` and in the dependency's status, both shown in the web UI
- [x] Managed dependencies, the server in a container: the server's container joins the `mavio` network and dependencies are reached by name without published ports; tested against the in-memory engine
- [x] External dependencies and commands, and dependencies' addresses in WASM plugins' `http_hosts`: `containers.RunCommands` builds the `docker run` command and the Compose file, with and without a GPU, returned as `PluginContainer.commands` and `gpu_commands`; a WASM plugin may fetch the hosts of its dependencies' addresses
- [x] The first dependency and the web UI: `plugins/voice` declared whisper-asr-webservice, deleted with that plugin in P29, `plugins/solvers` FlareSolverr since; the plugin's page in the web UI sets how each dependency runs and shows its state and commands
- [x] Download clients in containers: declared folders bind-mounted from the server's folders an administrator chose, through the server's own mounts when it runs in a container, a published peer port, an entrypoint, and `${peer_port}`, `${uid}` and `${gid}`; `plugins/download-clients` declares qBittorrent, Transmission and SABnzbd set up for Mavio and adds them as clients once ready, whose folders acquisition reads where the server mounted them; the web UI's folders and peer port of a managed dependency and its read-only folders of such a client
  - [ ] The desktop and Mac apps' folders and peer port of a managed dependency
- [ ] The end-to-end test of **Done when**
- [ ] Docker Desktop on macOS and Windows, and Podman, checked by hand

### P31 Proxies and Challenge Solving
**Scope**: the proxies and challenge solvers of [Architecture §17](architecture.md#17-proxies-and-challenge-solving) and [Plugins §12](plugins.md#12-proxies-and-pluginssolvers): `Proxy` in `libs/core` and `libs/store`, the system proxy, `ProxyService`, the `proxies` options source and `HostService.ListProxies`; the `CHALLENGE_SOLVER` capability and `HostService.SolveChallenge`; `libs/plugin/proxy` and `libs/plugin/challenge`; container dependencies reaching the host (`host_access`); `plugins/solvers` with FlareSolverr as a container dependency, following Byparr's ways; `plugins/indexers` and `plugins/subtitles` moved to them, their own proxies and FlareSolverr removed; the web UI's proxies page.

**Done when**: an administrator adds proxies in the web UI, a duplicate refused; an indexer and the subtitle providers configured with one reach sites through it; a challenge met by an indexer is solved by `plugins/solvers` through the indexer's proxy, with a recorded FlareSolverr in the tests and a live one when `MAVIO_FLARESOLVERR_URL` is set.

**Progress**:
- [x] Domain, storage and contracts: `Proxy`, `ProxyRepository` with its migrations, `ProxyService`, `ChallengeSolverService`, `HostService.ListProxies` and `SolveChallenge`
- [x] Plugin SDK: `libs/plugin/proxy`, `libs/plugin/challenge`, the `proxies` options source, the `CHALLENGE_SOLVER` client
- [x] Server: proxies and their tests, the options source, plugins configured again when proxies change, challenges routed to solver plugins
- [x] The system proxy: from the environment, macOS's network settings or Windows's Internet Options, with the hosts it reaches directly, read every 30 seconds; container dependencies reaching the host (`host_access`)
- [x] `plugins/solvers`: FlareSolverr as a container dependency, sessions per proxy, coalescing, concurrency, POST
- [x] `plugins/indexers` and `plugins/subtitles` moved to the server's proxies and to `HostService.SolveChallenge`
- [x] The web UI's proxies page: the system proxy, adding, editing, testing and deleting proxies; the proxy picker of plugins' settings
- [ ] Solvers without published images, each needing an image of Mavio's own built in mavio-deps: Zendriver, Camoufox, invisible_playwright (Byparr's); with them the container declaration's shared memory and tmpfs, which browsers need
- [x] The server's own requests through proxies chosen in the settings, one for each of plugin catalogs, images, mavio.dev and ACME, the system proxy by default
- [x] WASM plugins' HTTP requests through the proxy chosen for each plugin, the system proxy by default; this machine and the local network reached directly
- [x] The proxy gateway: process plugins and managed containers through the proxy chosen for each, by `HTTP_PROXY` and `HTTPS_PROXY`; direct choices bypass it, and a change between direct and proxied restarts the plugin or recreates the container after the web UI asks
- [x] The overview's containers: every plugin's container dependencies with their plugins, states and `docker run` commands
- [ ] Proxying what the environment's variables do not reach: process plugins whose HTTP clients ignore `HTTP_PROXY`, and traffic other than HTTP (BitTorrent, Usenet), which would need a SOCKS5 gateway

### P32 Metadata in Several Languages
**Scope**: an item's name, overview and tagline kept in every language its clients read, fetched from the providers when a client first reads one, so that a client in another language needs no refresh; and the server's metadata language following each client's language, the default.

- Following clients: with no metadata language of the server's, libraries and items without a language of their own present their metadata in the language of each client's UI, which clients send in `Accept-Language`. Their refreshes ask the providers in English, the providers' fullest, which the items keep and English clients read. A language set for the server, a library or an item fixes it as before; seasons and episodes take their series'.
- `ItemLocalization` in `libs/core` and `libs/store`: an item's name, overview and tagline in one language, with when they were fetched.
- On demand: an item read in a language it lacks shows its English and queues an `item.localize` job, which asks the library's metadata providers in that language and keeps the fields they give; the item changes and clients read it again. A refresh fetches again the languages the item has.
- Locks hold in every language: a locked field is fetched in none. Editing an item that follows clients edits its name, overview and tagline in the editing client's language.
- Search finds items by their names in every language.

**Done when**: an end-to-end test through the API: on a server following clients, a client in Chinese reads a movie and, after the job, its Chinese name and overview; a client in English reads the English ones with no job queued; a refresh keeps both; a locked name stays in both languages; and the web UI's general settings offer following clients first.

**Progress**:
- [x] Domain and storage: `MetadataSettings` following clients, `ItemLocalization` with its repository and migrations
- [x] Refreshes: English for items following clients, the languages an item has fetched again, `item.localize` jobs, seasons and episodes taking their series' language
- [x] API: items presented in the client's language, missing languages queued, edits in the client's language, search by the names in every language
- [x] Web UI: Follow Client Language, the default, first among the general settings' metadata languages
- [x] End-to-end test
- [ ] Not yet: images in the client's language (posters with titles on them), genres' names, people's roles, people's biographies (kept in the language last asked for), and sorting by the names in the client's language


### P33 General Foundation
**Scope**: the general capabilities of [JAV §3](jav.md#3-general-capabilities-not-only-for-jav), which movies and series use before JAV: the `Studio` entity replacing `Item.Studios`' strings, `scraper-tmdb` giving companies' and networks' IDs and logos; the genre entity, TMDB's genres keyed by ID with their names in each language, migrated from strings; people's aliases, gender and merging; `MediaSource.Variant` and the `variant` custom format specification; `ImportList`, the `acquisition.import_lists` job and `ListProviderService`, with `scraper-tmdb`'s people, company and collection lists as the first sources; follows on person, Studio and collection pages; the blocklist keyed by `(Kind, Provider, ExternalID)`; metadata review's `MetadataCandidate` with `MetadataReviewService`.

**Done when**: after following a director, their new film appears as a wanted item; Studio pages can be browsed with their logos and works; movies' custom formats score by variant; a Chinese client sees genres' Chinese names.

**Progress**:
- [x] Domain and storage: `Studio`, genres, people's aliases, `Variant`, `ImportList`, the generalized blocklist, `MetadataCandidate`, with their migrations
- [x] Contracts: `StudioService`, `PersonService` merging, `ImportListService`, `MetadataReviewService`; the plugin contract's `studios` and `ListProviderService`
- [x] `scraper-tmdb`: companies' and networks' IDs and logos, its list sources
- [x] Server: matching studios and people, `acquisition.import_lists`, follows, the `variant` custom format
- [x] Web UI: Studio pages, Follow buttons, import lists, metadata review
- [ ] Acceptance: following a director end to end, waiting on Mavio's TMDB key (P16)

### P34 JAV Library and Metadata
**Scope**: [JAV §4–§8, §10–§12](jav.md): `libs/jav` with Peach's goldens; JAV's enumerations and field group in `libs/core`; the plugin switch; forced adult rating and `AllowAdult`; the `jav` resolver, grouping by code and NFOs; `plugins/scraper-jav` with its source chains, settlement, cooldowns, caches, proxies and challenge solving; the genre vocabulary; headshots; poster cropping; `AdultModel`; the review screen; the web UI's JAV library page, details, actress pages and Studio pages.

**Done when**: accepted against Peach's replay snapshots and a list of real file names; on a sample of 500 codes, each system's hit rate and accuracy at least Peach's; users without access see JAV in none of [JAV §10](jav.md#10-isolating-adult-content)'s areas.

**Progress**:
- [x] `tools/testport/upstreams.toml` and the Peach exporter; `libs/jav` with its goldens
- [x] Domain, storage and contracts: JAV's enumerations, field group, forced rating, `AllowAdult`, `mavio.jav.v1`
- [x] The plugin switch and the isolation of adult content
- [x] Scanning: the `jav` resolver, grouping by code, versions and parts, NFOs
- [x] `plugins/scraper-jav`: sources, routes, settlement, access, genres, people
- [x] Headshots and poster cropping; `AdultModel`
- [x] Web UI: the JAV library, details, actress and Studio pages, the review screen
- [ ] Acceptance: a sample of 500 codes and a list of real file names

### P35 JAV Acquisition and Follows
**Scope**: [JAV §9](jav.md#9-acquisition-libsacquire): JAV in `libs/acquire`; JAV's indexer definitions in `plugins/indexers`; the download clients' `jav` category; naming; `scraper-jav`'s list providers (actresses' works, studios' works, rankings, new releases) and the JAV discovery page; compilation filters.

**Done when**: following an actress → a new work appears → searched automatically → downloaded → imported → grouped into an existing work, end to end.

**Progress**:
- [x] JAV in `libs/acquire`: wanted works, search cadence, matching by code, decisions, importing, naming
- [x] Indexer definitions and the download category
- [x] `scraper-jav`'s list providers and discovery; the blocklist keyed by code
- [x] Web UI: discovery, follows, the wanted list
- [ ] Acceptance: following an actress end to end, through real indexers and a download client

### P36 JAV Clients
**Scope**: browsing and playing JAV in the Apple, Android and TV apps, in the order of [Clients](clients.md), with privacy blurring; the TV apps only browse and play.

**Done when**: each platform passes [Clients](clients.md)' acceptance.

**Progress**:
- [x] Apple apps
- [x] Android apps
- [x] TV apps
- [ ] Acceptance on each platform, against a server with `scraper-jav`

### P37 Chinese Releases and Metadata
**Scope**: [Chinese Releases and Metadata](chinese.md): release names written in Chinese, sites' descriptions and release groups in `libs/release`; title rules and explicit IDs; selecting the files of packs; library rules; `plugins/scraper-douban` over Douban's Frodo API and `plugins/scraper-bangumi`; MoviePilot as an upstream with its goldens.

**Done when**: an end-to-end test through the API: a wanted Chinese series finds and imports `庆余年 第二季 第05集 2160p WEB-DL-HHWEB` from an RSS sync by its Chinese title from Douban; with the rule `第 <> 集 >> EP-46`, a release numbered `第47集` imports as S02E01; a season pack of 36 episodes is grabbed with only the 4 wanted episodes selected in a fake qBittorrent and imported; a requested Chinese series is added to the library its rule chooses; and the goldens exported from MoviePilot pass or are skipped with reasons.

**Progress**:
- [x] `tools/testport/moviepilot/export.py` and the goldens in `libs/release/testdata/chinese/`
- [x] `libs/release`: Chinese numbering, titles in two languages, descriptions, release groups of Chinese sites; `libs/naming`: Chinese numbering in file names; Chinese names of titles for matching
- [x] Title rules: domain, storage, `TitleRuleService` with `TestTitleRules`, applied in decisions and imports; explicit IDs in imports and scans
- [x] Selecting the files of packs: the bencode reader, decisions, `selected_files` and `supports_file_selection`, qBittorrent, Transmission and Deluge, imports
- [x] Library rules: domain, storage, `LibraryRuleService` with `MatchLibraryRule` and presets, applied to requests and as the default of adding by hand
- [x] `plugins/scraper-douban`: the Frodo client, metadata, ratings, discovery and lists, matching; Douban IDs of releases
- [x] `plugins/scraper-bangumi`
- [x] Web UI: title rules with their test, rules of a wanted title, library rules, the pack selection setting
- [x] End-to-end test
- [x] eD2k file links ([Architecture §13.1](architecture.md#131-parts)): the protocol `ed2k` in decisions, delay profiles, blocklisting and the history; ed2k links of torrent indexers, Cardigann's among them, and those of release pages, found when grabbing; the cloud drives' offline downloads taking them; the clients' delay profiles
- [x] aMule ([Architecture §13.5](architecture.md#135-download-clients-pluginsdownload-clients)): a download client over aMule's External Connections protocol written in Go, with `ngosang/amule` as a container dependency publishing its peer port on TCP and UDP; and aMule's search of the eD2k servers and Kad as an indexer

### P38 Music Domain, Scanning and Core Playback
**Scope**: [Music §2–§4, §6.1](music.md): extend existing libraries without adding a redundant top-level module — `libs/naming` (music folders/files), `libs/release` (music release/edition/quality parsing), `libs/metadata` (`.cue` sheet parsing, TTML/ELRC word-timed lyrics and `wazero` Rust `lofty` lossless tag reading/writing); music domain extensions (`ReleaseType`, `CueStart`/`CueEnd`, `AudioAnalysis` with `WaveformPeaks`, `UserLibraryEntry`, `PlayEvent`, `PlayQueue`, `PlaylistMode`), `CATEGORY_MUSIC` and dual-dialect migrations; `plugins/scraper-musicbrainz` mirror-pool upgrade with rate budgets; `plugins/lyrics` (multi-source lyrics, starting with LRCLIB); in-core `libs/media/dsp` SIMD128 audio DSP (EBU R128 loudness, `LoudnessEdges`, BPM/beats/key, Chromaprint, waveform peaks); `libs/imaging/imgdsp` server-side cover palette extraction; persistent queue RPCs in `mavio.playback.v1`, smart playlists in `mavio.library.v1`, and music-specific RPCs in `mavio.music.v1`; direct audio play and adaptive Opus/AAC transcoding.

**Done when**: an end-to-end test scans a local and a cloud library containing standard albums and a single-file FLAC+CUE album, fetches metadata and word-timed lyrics, extracts loudness edges, BPM, Chromaprint and cover palettes in-core via WASM, persists a cross-device play queue and play events, and serves both direct play and bitrate-capped Opus transcoding on SQLite and PostgreSQL.

**Progress**:
- [x] `libs/naming`, `libs/release` & `libs/metadata`: music path/release parsing, multi-encoding `.cue` parser, TTML word-timed lyrics with vocal/translation cues, and `wazero` Rust `lofty` lossless audio tag reading/writing
- [x] Domain, storage and contracts: music fields on `Item`/`MediaSource`, `AudioAnalysis`, `UserLibraryEntry`, `PlayEvent`, `PlayQueue`, `CATEGORY_MUSIC`, `playback.v1` queue RPCs, `library.v1` smart playlists, `mavio.music.v1`
- [x] `plugins/scraper-musicbrainz` mirror pool & budget; `plugins/lyrics` (multi-source, LRCLIB first)
- [x] `libs/media/dsp`, `libs/imaging/imgdsp` & `libs/library`: in-core loudness/`LoudnessEdges`/BPM/Chromaprint/waveform peaks, cover palette extraction, CUE virtual tracks, audio-only direct play and Opus/AAC transcoding, optional Library Management with dry-run & undo

### P39 Music Discovery, Flows, Scrobbling and Acquisition
**Scope**: [Music §5](music.md): `plugins/music-discover` (WASM: ListenBrainz, Last.fm, Apple Music RSS / iTunes charts, optional shows, and per-user `track.played` scrobbling); optional standalone platform plugins — `plugins/music-netease` and `plugins/music-qq` (WASM, zero resident processes, anonymous/public access by default + built-in QR/Cookie login in `config_page` for Chinese metadata, charts, playlist sync, word-timed bilingual lyrics and direct preview URLs) and `plugins/music-youtube` (Go process: InnerTube discovery/radio/playlists, lyrics, zero-disk `yt-dlp` previews and opt-in fallback downloads with unified proxy/Cookie/PO Token); server-side cross-platform track identity resolution (ISRC + normalized artist/title/album/duration); `libs/acquire/music` (audio quality profiles, candidate scoring/review/quarantine state machine, Drop Imports, artist follows via `ImportList`); `plugins/music-sources` (`slskd` with optional container dependency, `deemix` with official 30s clips, `Tidarr` and external downloader adapters) plus Prowlarr audio category `3000`; `Flows` rotating discovery playlists (`_flows/`), smart playlists (including `.nsp` import) and external playlist/history imports.

**Done when**: following an artist or running a Flow discovers releases, scores candidates, verifies downloaded files, promotes favorited Flow tracks into the permanent library, upgrades a lossy track to FLAC automatically, and submits scrobbles on completed plays.

**Progress**:
- [x] `plugins/music-discover` (WASM): ListenBrainz, Last.fm, Apple Music RSS / iTunes charts, new releases, optional live shows and `track.played` scrobbling
- [x] Standalone platform plugins: `plugins/music-netease` & `plugins/music-qq` (WASM, QR/Cookie `config_page`) and `plugins/music-youtube` (Go process, unified proxy/Cookie/PO Token); server-side ISRC/normalized track resolution
- [x] `libs/acquire/music`: audio quality profiles, candidate scoring, review/quarantine, Drop Imports, artist follows
- [x] `plugins/music-sources`: `slskd` container, `deemix` (with official clip previews), `Tidarr` and external downloader adapters
- [x] Flows (`_flows/` rotation and promotion), smart playlists (`.nsp` import) and external playlist/history imports

### P40 Integrated Music Across All Clients
**Scope**: [Music §6.3, §7](music.md): music core in `libs/client-rust` and `libs/client-ts` (persistent queue sync, smart pre-caching, offline downloads, ELRC/TTML lyrics); `libs/design` music tokens consuming server-computed cover palettes; cross-platform `AudioEngine` (true gapless, smart crossfade, EBU R128 loudness leveling, 10-band EQ); integrated music library views, persistent Mini Player, full-screen Listening Mode, CarPlay / Android Auto / Live Activity / widgets / menu bar & tray controls, and TV Listening Room full-screen lyrics across Web, Apple, Android and Desktop apps.

**Done when**: all existing clients play gapless music across pages with Mini Player persistence, synced queues, word-timed lyrics, offline playback and automotive/OS media controls, and pause automatically when video starts.

**Progress**:
- [x] `libs/client-ts` & `libs/design`: music hooks, server queue sync, loudness/waveform helpers, music i18n strings (`libs/client-rust` deferred with native clients)
- [x] Web `AudioEngine` (Web Audio API dual-deck gapless/smart crossfade, EBU R128 loudness leveling, 10-band EQ, spectrum visualizer, CUE slice playback)
- [x] Web UI integrated Music Workspace (`/music`), persistent collapsible Mini Player, Full-Screen Listening Mode with live karaoke lyrics, Queue/EQ drawer, Smart Playlist & Flow managers, Bridge Two Songs, Find Similar By Ear, and Admin Library Management
- [ ] Native clients (`libs/client-rust`, Apple, Android, Desktop, CarPlay / Android Auto, TV Listening Room — deferred until Web trial completes)

### P41 Sonic Intelligence, Social and Open Ecosystem
**Scope**: [Music §6.2, §8](music.md): optional `plugins/audio-analysis` (`CGO_ENABLED=0` Go process plugin with on-demand `purego` ONNX Runtime for MusiCNN neural embeddings: Song Radio, Bridge Two Songs, By Ear, optional Smart Repeat); `Music Jam` collaborative rooms on `internal/syncplay`; `mavio.dev` opt-in listening presence and Blends; music commands and AI tools in `libs/intent`, `plugins/speech` and `plugins/ai`; optional `plugins/subsonic` (OpenSubsonic API with `sonicSimilarity`, word-timed lyrics and shared queues).

**Done when**: local neural acoustic analysis powers Song Radio and Bridge Two Songs, a Music Jam plays in sync with a guest code, voice/AI requests build playlists and Flows, and Symfonium/Feishin stream and sync queues through `plugins/subsonic`.

**Progress**:
- [x] `plugins/audio-analysis`: zero-CGO ONNX MusiCNN task runner & similarity API; server-side Song Radio, Bridge Two Songs, By Ear and Sound Groups taste clustering
- [ ] `Music Jam` collaborative audio rooms
- [ ] `mavio.dev` friend listening presence and Blend playlists
- [ ] `libs/intent`, `plugins/speech` & `plugins/ai`: music fast-path grammars, voice commands and AI tools
- [x] `plugins/subsonic` (OpenSubsonic gateway)

### P42 Photos Domain, Modern Formats, Scanning and Fast Timeline
**Scope**: [Photos §2–§4, §7.1–§7.2](photos.md): retain `LibraryKind.Photos` and `LibraryKind.HomeVideos` as naturally distinct library kinds while surfacing them in the top-level Photos space; add `PhotoAsset`, `AssetExif`, `AssetEdit`, `PhotoStack` and `PhotoMemory` in `libs/core` and `libs/store` with SQLite and PostgreSQL migrations; extend `libs/imaging` + `imgdsp.wasm` with `wazero` HEIC/AVIF/JXL decoding, RAW embedded JPEG preview extraction, full EXIF/XMP parsing with auto-orientation, single-decode `ThumbHash`/`Thumbnail`/`Preview`/`Fullsize` generation and 64-bit `pHash`; add `libs/geodata` for offline reverse geocoding; refactor `libs/library/other.go` so Live Photos are never dropped as video artwork, pairing Apple Live Photos, detecting Android Motion Photo byte ranges, auto-stacking RAW+JPEG and bursts, and obeying `StorageClass` / `QuietGate` / `VolumeLedger`; add `mavio.photos.v1` (`TimelineService`, `PhotoAssetService`) with columnar SoA time buckets, map clusters, Memories and non-destructive editing; upgrade the Web top-left mode switcher to a three-way popover menu (`Video` · `Music` · `Photos`) and ship the Web Photos workspace (justified timeline, scrubber, lightbox with Live/Motion/HDR video/360°/editor, Memories and physical Folders view).

**Done when**: an end-to-end test scans mixed photo and home-video libraries containing HEIC, RAW, Apple Live Photos, Android Motion Photos and 4K HDR videos identically on SQLite and PostgreSQL, resolves offline cities, preserves local capture timezones, and renders the columnar timeline and non-destructive edits in the Web Photos space.

**Progress**:
- [x] `libs/core` & `libs/store`: photo entities, `Library` upload/template fields, dual-dialect migrations and conformance tests
- [x] `libs/imaging` & `imgdsp.wasm`: HEIC/AVIF/JXL decoding fallback, RAW embedded previews, EXIF/XMP reader, auto-orientation, multi-tier caching, `pHash` and non-destructive edit rendering
- [x] `libs/geodata`: offline reverse geocoding and Geohash map clustering
- [x] `libs/library`: `other.go` refactor, Live Photo / Motion Photo / RAW+JPEG / burst stacking and `StorageClass` throttling
- [x] `mavio.photos.v1` (`TimelineService`, `PhotoAssetService`) & Web UI: three-way popover mode switcher, Photos space, justified timeline, scrubber, lightbox, Memories and Folders

### P43 Photo Uploads, Incremental Sync, Family Sharing and Organization
**Scope**: [Photos §6.2–§6.3, §8](photos.md): IETF resumable uploads (`POST`/`PATCH /photos/upload`) with streaming SHA-256 verification, `CheckAssetsBulk` deduplication, atomic iOS Live Photo upload pairing and human-readable `StorageTemplate` filing; `PhotoAlbumService` (virtual albums, Home collaboration, per-photo likes and comments), `PhotoPartner` (timeline sharing), `SharedLink` (password, expiry, default EXIF/GPS stripping and guest uploads at `/s/p/{slug}`), PIN-gated Locked folder, 30-day soft-delete Trash, `pHash` Duplicate Resolver with metadata/album merging and streaming ZIP downloads; `PhotoSyncService` monotonic `update_seq` delta stream with tombstones and `libs/client-rust` local SQLite sync state machine.

**Done when**: end-to-end tests on SQLite and PostgreSQL cover resumable chunked uploads, duplicate skip, Partner timeline merging, collaborative album comments, EXIF-stripped public links with guest uploads, Locked folder PIN gating, duplicate resolution with metadata merge and resumed delta sync.

**Progress**:
- [x] Resumable `/photos/upload`, `CheckAssetsBulk`, `VerifyBackedUpAssets` and `StorageTemplate` filing
- [x] `PhotoAlbumService` (virtual albums, Home sharing, likes and comments) and `PhotoPartner`
- [x] `SharedLink` (`/s/p/{slug}` with password, expiry, EXIF stripping and guest uploads), Locked folder and 30-day Trash
- [x] `pHash` Duplicate Resolver with metadata/album merge and streaming ZIP archive download
- [x] `PhotoSyncService` delta stream, tombstones and `libs/client-rust` local SQLite sync engine

### P44 Native Photo Apps, Mobile Auto-Backup and TV Photo Cinema
**Scope**: [Photos §6.1–§6.2, §7](photos.md): upgrade native clients to the three-way popover mode switcher (`Video` · `Music` · `Photos`); build native iOS (`PHPhotoLibrary` + `BGAppRefreshTask`/`BGProcessingTask` + `URLSessionConfiguration.background`) and Android (`WorkManager` + `ContentUriTrigger` + large-video Foreground Service) automatic background backup with per-album selection, Wi-Fi/charging/debounce rules, seamless LAN / `mavio.dev` `apps/relay` roaming, merged local+cloud timelines and server-verified Free Up Space; ship macOS and Desktop Photos workspaces; deliver `tvOS`, `Android TV` and TV mode living-room galleries and Ken Burns cinema slideshows with inline Live Photo & 4K HDR home video playback, Mavio Music background soundtracks with audio ducking and phone casting.

**Done when**: real-device verification confirms reliable iOS/Android background backup (preserving Live Photos and 4K HDR videos across LAN and relay), safe Free Up Space, and living-room TV slideshows with Mavio Music audio ducking.

**Progress**:
- [ ] Three-way mode popover and Photos workspace across Apple (`iOS`/`iPadOS`/`macOS`), Android and Desktop apps
- [ ] iOS & Android automatic background backup, merged local+cloud timeline and verified Free Up Space (shared Rust core sync/upload queue complete; native OS platform hooks next)
- [x] Web TV mode living-room gallery, Ken Burns slideshow, Mavio Music soundtrack ducking and phone Cast (`tvOS` & `Android TV` native shells next)

### P45 Visual Intelligence and Assistant Integration
**Scope**: [Photos §5.2–§5.3](photos.md): optional `plugins/photo-analysis` (`CGO_ENABLED=0` Go process plugin loading ONNX Runtime on demand via `purego`, with per-capability model downloads into `--plugin-data-dir`, idle TTL model unloading and optional `libs/containers` GPU container offload) providing InsightFace face detection and DBSCAN clustering (`buffalo_l`/`buffalo_s`, `PhotoPerson` management, birthdays and pet clusters), multilingual SigLIP2 semantic search (`ViT-B-16-SigLIP2-256` / `nllb-clip-base-siglip`), PP-OCRv5 text indexing (`PP-OCRv5_mobile`/`server`) with in-viewer text selection, an in-process `int8` quantized vector index running identically on SQLite and PostgreSQL, and visual similarity deduplication; extend `libs/intent`, `plugins/speech` and `plugins/ai` with photo search, album creation and TV slideshow voice commands.

**Done when**: on SQLite without external database extensions, `plugins/photo-analysis` clusters faces, answers multilingual natural-language photo queries in < 10 ms over quantized vectors, highlights selectable OCR text in the viewer, yields cleanly to active playback via `QuietGate`, and responds to voice/AI slideshow and search commands.

**Progress**:
- [x] `plugins/photo-analysis`: `purego` ONNX Runtime loader, per-capability model downloader (with mirror/offline support), idle TTL unloader and optional GPU container offload
- [x] Face detection, recognition and clustering (`PhotoPersonService`), multilingual SigLIP2 semantic search, PP-OCRv5 with viewer overlay and in-process `int8` vector index
- [x] Assistant AI photo search, memories, album creation and TV slideshow casting tools

---

## 4. Risks and Open Items

| Item | Description | When |
| :--- | :--- | :--- |
| Platforms on the wazero interpreter | SQLite and WASM codec performance degrades on armv7 / riscv64 | Measure in P1; enable pure-Go fallback build tags for those platforms if needed |
| Cost of dual-dialect sqlc | Hot queries need two copies of the SQL | Keep the ≤ 30-query budget; rely on conformance tests |
| Image resizing performance | Large images may resize too slowly in pure Go | Resolved: `libs/imaging/imgdsp` runs `fast_image_resize` + SIMD128 sharpen in Rust WASM (`wazero`), >3× faster on 4K downscales ([Architecture §6.2](architecture.md#62-performance-strategy)) |
| SVG rasterization | Pure-Go options are incomplete | Decided in P2: SVGs are checked and served as-is, not rasterized |
| Hardware test coverage | Only the maintainers' machines and GitHub-hosted runners are available; other vendors' encoders are untested on real hardware | Real transcode tests run where the hardware exists and skip elsewhere; other vendor paths rely on the ported EncodingHelper cases |
| Go modules split too finely | Friction in dependency upgrades and tidying | Keep watching; merge modules when needed |
| Image subtitles | PGS and VobSub are only burned in, which forces a video transcode | When a client renders PGS itself (P21); then serve the stream as `.sup` |
| Servarr's services | Acquisition uses the services Radarr, Sonarr and Prowlarr use, and Radarr's TMDB token, without keys of its own; their operators may change or withdraw them | Requests carry the User-Agent of the application whose service it is; an administrator can set their own TMDB key, Mavio's own key stands in when Radarr's token is rejected, and `scraper-servarr` follows the services in its releases |
| Series numbering | Releases and files follow TVDB's numbering, TMDB's metadata may number the same episodes otherwise, anime in particular | Display orders with TMDB episode groups and episode TVDB IDs in P15 and P16; scene mappings and XEM in P19 |
| Indexer churn | Sites change their pages and APIs | Cardigann definitions are fetched at run time; the indexers plugin is upgraded from the catalog without a server release |
| Subtitle site churn | Most of Bazarr's providers scrape sites that change their pages, block bots or close | The providers are in `plugins/subtitles`, upgraded from the catalog without a server release; recorded responses keep their parsers tested |
| Speech detection for synchronization | Silero VAD and FFT correlation for 2-hour films are CPU-intensive | Resolved: `libs/media/dsp` accelerates Silero VAD Conv1d and `realfft` cross-correlation with Rust WASM SIMD128 (`wazero`), running as a low-priority job yielding to playback |
| Passkeys in the native apps | A passkey belongs to the host name of a web origin; the web UI uses it, but the Apple and Android apps can use passkeys only of domains that list them (associated domains, Digital Asset Links), which a self-hosted server's own host name cannot do for an app from a store | Decide with the clients' sign-in in P27: for example, signing in with a passkey through the server's web UI in the system browser |
| Live TV, DVR and channels | Large parts of Jellyfin that Mavio has neither adopted nor ruled out; the plugin platform leaves out their provider types, and library access records have no field for them | Decide before P21 |
| Client licensing and app stores | The clients would be GPL-3.0 like the rest of the repository, whose terms conflict with the App Store's; LGPL builds of FFmpeg (AetherEngine's frameworks on Apple platforms) also oblige letting users relink them, and the Android apps' libmpv, built as GPL-3.0, binds them to GPL-3.0 | Decide before the first App Store release: a separate license for the clients, a contributor agreement, or no App Store distribution |
| AetherEngine | The second engine of the Apple apps is a young package, mostly by one maintainer, releasing often in 7.x | Prototype first in P21: EDR output of an HDR10 Matroska source, Dolby Vision, styled ASS subtitles and Picture in Picture on macOS, iOS and tvOS; use it from a fork whose branch carries one change, rebased onto each release followed |
| libmpv on Android | libmpv is the second engine of the Android apps; its OpenGL ES rendering may be slow on the weak GPUs of Android TV devices, many of them 32-bit, and it outputs no HDR | Measure on low-end Android TV devices in P21; where libmpv cannot keep up, the app leaves it out of its capabilities and the server processes the source |
| connect-rust before 1.0 | `libs/client-rust` uses connect-rust, which is still in 0.x and may change its API | Pin the version; follow its releases |
| HDR on Linux | The Linux app draws video with OpenGL in a GTK 3 `GtkGLArea`, which presents SDR only, so HDR is tone mapped | Revisit when MyGo's Linux backend can present HDR surfaces |
| MyGo | `apps/desktop` builds on MyGo, started in September 2026 and still in 0.x, mostly by one maintainer. Its release has no element that places a native surface drawn by another renderer under its native UI, which the player needs for mpv's video (a view on macOS, a child window on Windows, a `GtkGLArea` on Linux) | The video element, done on macOS in the fork `mavioai/mygo` (branch `v0.10.0-mavio`), pinned to a commit and rebased on MyGo's releases; contribute it upstream; Windows with HDR10 next |
| mpv on macOS | mpv's macOS output cannot embed in a host's view; Mavio's patch in mavio-deps makes it, and must follow mpv's changes to that code | Rebase the patch with each mpv pin; offer it to mpv |
| Code mode sandbox portability | Code mode runs scripts in QuickJS WASM on every target platform | Resolved: `plugins/ai` migrated to Go (`PiG`) with embedded QuickJS WASM on `wazero` (`CGO_ENABLED=0`), removing the Bun executable (~32 MB binary, verified by `TestAssistantAI`) |
| Microphones in browsers | `getUserMedia` works only on secure pages, so a standalone server reached over plain HTTP on the local network cannot record in the web UI | Servers' HTTPS addresses (P28); typed requests elsewhere |
| Recognizing titles | Recognizers misspell titles and names, Chinese ones as homophones | Hints to recognizers that take them; pinyin and tolerant matching in slot resolution (P29) |
| The size of `plugins/speech` | Previously weighed 330–430 MB per platform with Python + Pipecat + ONNX Runtime wheels | Resolved: migrated to a ~26 MB `CGO_ENABLED=0` Go binary on `Pipego` (embedded Rust WASM Silero VAD & SmartTurn v3.2; local Whisper/Kokoro/Piper on `speaches`; on-demand zero-CGO `purego` ONNX Runtime for forced alignment & vocal separation) |
| Echo cancellation in browsers | Browsers cancel the echo of what a page plays through Web Audio unevenly, Firefox the least surely | Checked by the prototype (P29); push to talk where it falls short |
| The container engine's socket | Access to Docker's socket is root on the host, so a server that has it, and any flaw in what it lets plugins declare, is as powerful | The server is given the socket only by an administrator; declarations are fixed in the manifest and approved on installation; no privileged mode, host namespaces, devices or bind mounts; external dependencies need no socket (P30) |
| Container engines differ | Docker, rootless Docker, Docker Desktop and Podman differ in their sockets, networks and GPU support | Engine API 1.41 at least; the tests run on Docker on Linux, the others checked by hand (P30) |
| The Siri Remote's microphone | tvOS gives apps no recording from the Siri Remote | Dictation in the assistant's field; App Intents |
| Challenge solvers falling behind | Cloudflare changes its challenges, and FlareSolverr, maintained by few, may stop passing them for a while | Solvers are in `plugins/solvers`, upgraded from the catalog without a server release, tried in turn; solvers on other browsers (Zendriver, Camoufox) when their images exist (P31) |
| Adult content in app stores | App stores restrict apps that show adult content, even content from the user's own server | The clients carry none and keep one code path; demo servers for review have no JAV plugin; the policy risk confirmed before release (P36) |
| JAV site churn | JAV sites change their pages, block bots and close | The sources are in `plugins/scraper-jav`, upgraded from the catalog without a server release; Peach's replay snapshots keep the parsers tested; cooldowns and challenge solvers (P34) |
| AI providers' policies on adult content | A provider allowing adult content may stop allowing it | Nothing adult goes to a model unless an administrator chose one as `AdultModel` (P34) |
| Douban's app API | Douban has no public API; `scraper-douban` uses the key, secret and signing of Douban's Android app, which Douban may change, rate limit or block | The plugin is upgraded from the catalog without a server release; cooldowns, caches and the server's proxies; MoviePilot's changes to its Douban client are followed ([Chinese §9.4](chinese.md#94-following-changes)) (P37) |

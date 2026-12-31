# Photos and Home Videos in Mavio

> English | [简体中文](photos.zh-CN.md)

> Related: [Architecture](architecture.md) · [Domain Model](domain.md) · [Plugins](plugins.md) · [Clients](clients.md) · [Television](tv.md) · [Accounts](accounts.md) · [Assistant](assistant.md) · [Music](music.md) · [mavio.dev](mavio-dev.md) · [Roadmap](roadmap.md)

> Photos is a top-level media space alongside Video and Music inside every Mavio app. It brings together Mavio's two naturally distinct library kinds — `LibraryKind.Photos` (still photography, Live Photos, Motion Photos, panoramas, RAW) and `LibraryKind.HomeVideos` (personal and family video recordings) — under a fast chronological timeline, album and family collaboration workflows, offline reverse geocoding and map exploration, non-destructive editing, resumable mobile background backup with zero-config remote access via `mavio.dev` and `apps/relay`, a living-room TV cinema slideshow integrated with Mavio Music, and optional local visual intelligence (`plugins/photo-analysis`) for face clustering, multilingual semantic search and OCR. Everything stays `CGO_ENABLED=0` and runs identically on SQLite and PostgreSQL, landing across phases P42 to P45 of the [Roadmap](roadmap.md).

---

## 1. Principles and Positioning

* **Top-level Photos space alongside Video and Music.** Clients replace the two-way toggle in the top-left chrome with a **three-way popover mode menu (`Video` · `Music` · `Photos`)** whenever the server has libraries or enabled plugins for more than one space. Entering Photos transforms the sidebar (and mobile tab bar) into a dedicated photo and family-video workspace, while Video Home, Continue Watching, Video Hero, Video Search and Apple TV Top Shelf exclude `LibraryKind.Photos` and `LibraryKind.HomeVideos` once the client supports Photos mode.
* **Naturally distinct photo and home-video libraries.** `LibraryKind.Photos` and `LibraryKind.HomeVideos` remain distinct library kinds reflecting the natural separation between photography and home video collections. Within the Photos space, users browse them together on a unified chronological timeline or filter cleanly by kind, library, folder or curated album.
* **Read-only external libraries plus human-readable upload libraries.** Existing local and `rclone` photo/home-video libraries are strictly read-only by default — Mavio never moves, renames or modifies original files. Users and households can additionally designate managed upload libraries whose incoming files land on disk under human-readable storage templates (such as `{{y}}/{{y}}-{{MM}}/{{filename}}`) so archives remain browsable outside Mavio.
* **Single-binary zero-CGO core, identical on SQLite and PostgreSQL.** Core timelines, EXIF/XMP extraction, modern format decoding (HEIC/AVIF/JXL/RAW), Live/Motion Photo pairing, offline reverse geocoding, map clustering, perceptual deduplication, Memories and delta sync require zero external databases, zero PostgreSQL extensions and zero resident ML containers.
* **Personal privacy with effortless family sharing.** Mobile auto-backup defaults to each member's private timeline, while Home collaborative albums, Partner timeline sharing, privacy-aware public/guest-upload links, PIN-protected Locked folders and a 30-day Trash balance privacy with multi-generational family sharing.
* **Reuse every proven Mavio foundation.** Home videos inherit `libs/media` hardware transcoding, Dolby Vision/HDR tone mapping and CMAF HLS; storage access obeys `StorageClass`, `VolumeLedger` and `QuietGate`; remote mobile backup works seamlessly through `mavio.dev` and `apps/relay`; optional visual ML follows the `purego` ONNX Runtime pattern proven by `plugins/audio-analysis`.

---

## 2. Architecture and Module Boundaries

Photos extends Mavio's existing layers directly while honoring the depguard dependency rules in `.golangci.yml`:

```mermaid
flowchart TB
    subgraph Clients["Integrated Multi-Platform Clients (Video · Music · Photos)"]
        WebDesktop["Web (apps/web) · macOS · Desktop"]
        Mobile["iOS · Android\nBackground Auto-Backup · Merged Local+Cloud Timeline · Free Up Space"]
        TV["tvOS · Android TV · TV Mode\nLiving-Room Photo Frame · Ken Burns · Mavio Music Soundtrack"]
        SharedCore["libs/client-rust (Delta Sync SQLite · Resumable Upload Queue · Hashing)\nlibs/client-ts · libs/design (Photos Components and Tokens)"]
        WebDesktop & Mobile & TV --> SharedCore
    end

    subgraph Server["Mavio Server (apps/server, CGO_ENABLED=0)"]
        RPC["Connect RPC: mavio.photos.v1\nTimeline · Asset · Album · Person · Share · Sync · Search"]
        HTTP["Plain HTTP (Signed URL + Range)\n/photos/upload (Resumable) · /photos/media (Thumb/Preview/Motion)\n/photos/download/archive (Streaming ZIP) · /s/p/{slug} (Public Links)"]
        Core["libs/core · libs/store (SQLite + PG)\nlibs/library (Scanner · Live/Motion Pairing · QuietGate · VolumeLedger)"]
        Media["libs/imaging (imgdsp.wasm + HEIC/AVIF/JXL/RAW + EXIF + pHash)\nlibs/media (jellyfin-ffmpeg HDR Tone Mapping / HLS / Keyframes)\nlibs/geodata (Offline Reverse Geocoding)"]
        RPC & HTTP --> Core --> Media
    end

    subgraph Plugins["Optional Visual Intelligence and Assistant"]
        PA["plugins/photo-analysis (Go Process · purego ONNX)\nFace Clustering · Multilingual SigLIP2 · PP-OCRv5\nIn-Process Quantized Vector Index + Optional GPU Container"]
        AI["libs/intent · plugins/speech · plugins/ai\nVoice Slideshow Casting · Natural-Language Photo Search"]
    end

    subgraph Cloud["mavio.dev + apps/relay"]
        Relay["Home Membership Sync · Zero-Config SNI Relay for Remote Backup"]
    end

    SharedCore -->|"Connect / HTTP"| RPC & HTTP
    Core <-->|"libs/plugin"| Plugins
    Server <-->|"JWT / Relay"| Cloud
```

### 2.1 Extended Libraries, Contracts and Optional Plugin

| Module | Kind | Responsibility |
| :--- | :--- | :--- |
| `libs/core` | Extended pure Go library (stdlib only) | Domain entities (`PhotoAsset`, `AssetExif`, `AssetEdit`, `PhotoStack`, `PhotoAlbum`, `PhotoAlbumAsset`, `PhotoAlbumMember`, `PhotoActivity`, `PhotoPartner`, `SharedLink`, `PhotoPerson`, `PhotoFace`, `AssetOcr`, `PhotoMemory`, `PhotoSyncCursor`, `PhotoTombstone`) and repository ports |
| `libs/store` | Extended storage layer (`ent` + `sqlc` + Atlas) | `internal/ent/schema/photos.go` and dual SQLite/PostgreSQL migrations; columnar time-bucket queries, Geohash map aggregation, monotonic `update_seq` delta feeds and dual-dialect conformance tests |
| `libs/imaging` & `imgdsp` | Extended imaging pipeline (zero-CGO) | Zero-CGO `imgdsp.wasm` SIMD128 resize/palette + `vpx`/WebP encoding, RAW/DNG embedded JPEG preview extraction, `ffmpeg` fallback decoding for HEIC/HEIF/AVIF/JXL/RAW (including `StripExif` for privacy-preserving public shares), full EXIF/XMP/QuickTime reader (orientation, capture time + offset, GPS, camera, Live Photo CID, Motion Photo offset, burst ID), 64-bit `pHash`, non-destructive edit rendering (crop/rotate/mirror) and single-decode multi-tier output (`ThumbHash`, `Thumbnail`, `Preview`, `Fullsize`) |
| `libs/geodata` | New lightweight pure Go library (`core` only) | Offline reverse geocoding from a compact GeoNames `cities500` + multilingual admin/Chinese alias dataset with an in-memory spatial grid/KD-tree, returning localized `country` / `state` / `city` without outbound network calls |
| `libs/library` | Extended scanner & resolver | Refactor `other.go` so `LibraryPhotos` and `LibraryHomeVideos` never drop Live Photo images beside sibling videos; pair Apple Live Photos, detect Android Motion Photo byte ranges, auto-stack RAW+JPEG and bursts, read `.xmp` sidecars and throttle work by `StorageClass` |
| `libs/proto/mavio/photos/v1/` | New contracts (`edition = "2023"`) | 10 Connect v2 services (`TimelineService`, `PhotoAssetService`, `PhotoAlbumService`, `PhotoPersonService`, `PhotoShareService`, `PhotoSyncService`, `PhotoSearchService`, `PhotoTagService`, `PhotoWorkflowService`, `PhotoAdminService`) with `google.api.http` bindings, plus `CATEGORY_PHOTOS` and `CAPABILITY_VISION_PROVIDER` in `plugin/v1` |
| `plugins/photo-analysis` | Optional Go process plugin (`CATEGORY_PHOTOS`) | `CGO_ENABLED=0` Go process plugin loading ONNX Runtime on demand via `purego` (matching `plugins/audio-analysis/ort.go`), with optional `libs/containers` GPU offload, per-capability model downloads into `--plugin-data-dir`, idle TTL model unloading and an in-process quantized vector index |
| `libs/client-rust` & `libs/client-ts` | Extended shared client cores | Local SQLite photo cache, delta sync consumer, streaming SHA-256 hasher, resumable upload state machine and mobile backup orchestrator |

---

## 3. Domain Model and Dual-Dialect Storage (`libs/core` & `libs/store`)

All schemas live in `libs/store/internal/ent/schema`, generate migrations for both SQLite and PostgreSQL, and pass the dual-dialect conformance suite. Rather than relying on PostgreSQL-specific triggers, `ll_to_earth` or `pgvector`, Mavio assigns monotonic `update_seq` values and records `PhotoTombstone` rows inside `Store.InTx`, indexes coordinates with `geohash` prefixes, and reuses `search_key` / `pinyin_key` for multilingual and Chinese pinyin matching.

```mermaid
erDiagram
    Library ||--o{ Item : contains
    Item ||--o| PhotoAsset : extends
    PhotoAsset ||--o| AssetExif : has
    PhotoAsset ||--o{ AssetEdit : "non-destructive edits"
    PhotoAsset ||--o{ PhotoFace : detects
    PhotoAsset ||--o{ AssetOcr : extracts
    PhotoStack ||--o{ PhotoAsset : groups
    PhotoPerson ||--o{ PhotoFace : clusters
    User ||--o{ PhotoAlbum : owns
    PhotoAlbum ||--o{ PhotoAlbumAsset : includes
    PhotoAlbum ||--o{ PhotoAlbumMember : shares
    PhotoAlbum ||--o{ PhotoActivity : "likes and comments"
    User ||--o{ PhotoPartner : "partner sharing"
    User ||--o{ SharedLink : creates
    User ||--o{ PhotoMemory : generates
```

### 3.1 Reused Entities and Extensions
* **`Library`**: retains distinct `LibraryKind.Photos` and `LibraryKind.HomeVideos` kinds, extended with `ManagedUpload` (writable upload library vs. read-only external library), optional `OwnerUserID` (per-user personal backup library) and `StorageTemplate` (empty defaults to `{{y}}/{{y}}-{{MM}}/{{filename}}`; set `"flat"` or `"{{filename}}"` for flat root filing).
* **`Item`, `MediaSource`, `Image`, `UserData`**: photos stay `KindPhoto`, home videos stay `KindVideo` (carrying full `MediaSource`/`MediaStream`/`Trickplay` metadata for hardware playback), physical directories stay `KindPhotoAlbum` / `KindFolder`, artwork placeholders reuse `Image` (`Thumbhash`, `Blurhash`, `Palette`), and favorites reuse `UserData`.
* **Isolation of `PhotoPerson`**: photo people live in `PhotoPerson` rather than the media `Person` table so family members and friends never mix with film/music credits or external scrapers. A `PhotoPerson` may carry an optional `LinkedUserID` referencing a Mavio user account.

### 3.2 Incremental Photo Entities

| Entity | Key Fields and Semantics |
| :--- | :--- |
| **`PhotoAsset`** | 1:1 extension of `Item` (`item_id` PK): `owner_id`, `media_type` (`image \| video`), `taken_at` (UTC), `local_offset_minutes` (photographer's UTC offset, e.g. `+480`), `local_taken_date` (`YYYYMMDD` integer for local-day grouping), `taken_month` (`YYYYMM` integer for time-bucket indexing), `width`, `height`, `aspect_ratio`, `duration_ms`, `content_hash` (32-byte SHA-256, unique per owner/library for upload deduplication), `phash` (`uint64` perceptual hash), `visibility` (`timeline \| archive \| hidden \| locked`), `live_photo_video_id` (nullable FK to companion hidden video), `motion_offset` & `motion_length` (byte range of embedded Android Motion Photo MP4), `stack_id`, `duplicate_group_id`, `device_id` & `device_asset_id`, `trashed_at`, `update_seq` |
| **`AssetExif`** | 1:1 with `PhotoAsset`: `make`, `model`, `lens_model`, `focal_length`, `f_number`, `exposure_time`, `iso`, `orientation`, `colorspace`, `is_hdr`, `projection_type` (`"" \| equirectangular \| cylindrical`), `latitude`, `longitude`, `geohash`, `country`, `state`, `city`, `live_photo_cid` (indexed for pairing), `auto_stack_id` (camera burst UUID), `description`, `rating` (0–5), `locked_fields` (protects user edits from rescans) |
| **`AssetEdit`** | Ordered non-destructive edit stack per asset (`sequence`, `action`: `crop \| rotate \| mirror`, `params_json`); originals are never modified on disk |
| **`PhotoStack`** | Groups burst shots, RAW+JPEG pairs or manually stacked variants under one `primary_item_id` (`kind`: `manual \| burst \| raw_jpeg`) |
| **`PhotoAlbum` / `PhotoAlbumAsset` / `PhotoAlbumMember` / `PhotoActivity`** | Virtual multi-membership albums decoupled from disk folders: title, description, `cover_item_id`, `sort_order` (`taken_desc \| taken_asc \| custom`), `pinned`, `activity_enabled`, optional `is_smart` + `smart_rule_json`, cached `start_date`/`end_date`/`asset_count`; member roles (`owner \| editor \| viewer`) plus `auto_home` one-click sharing with all Home members; per-album and per-asset `like` and `comment` activity stream |
| **`PhotoPartner`** | `(shared_by_id, shared_with_id)` with `in_timeline` toggle so spouses/family members can merge shared timelines seamlessly |
| **`SharedLink`** | Public or password-protected link (`token_hash`, optional `slug`, `kind`: `album \| selection`, `password_hash`, `expires_at`, `allow_download`, `show_exif` default `false` to protect home GPS privacy, `allow_upload` for guest contributions into a target album) |
| **`PhotoPerson` / `PhotoFace`** | `PhotoPerson`: `owner_id`, `name`, `birth_date` (powers baby/child age tags and birthday memories), `cover_face_id`, `linked_user_id`, `hidden`, `favorite`, `is_pet`. `PhotoFace`: normalized bounding box `(x1, y1, x2, y2)`, `source` (`ml \| manual`), `score`, `hidden`, compact embedding bytes |
| **`AssetOcr`** | Normalized 4-point quad coordinates, recognized text and confidence per text region, paired with FTS/pinyin indexing for screenshot search and in-viewer text selection |
| **`PhotoMemory`** | Scheduled curated stories (`on_this_day \| birthday \| trip \| year_in_review \| custom`) with `show_at`/`hide_at`, `seen`/`saved` flags and ordered `item_ids` |
| **`PhotoSyncCursor` / `PhotoTombstone`** | Per-session sync checkpoints by entity type (`last_seq`) and 90-day deletion tombstones enabling fast incremental client sync on both SQLite and PostgreSQL |

---

## 4. Scanning, Formats, Imaging Pipeline and Geodata

### 4.1 Scanning, Live Photos, Motion Photos and Auto-Stacking
* **Fixing `libs/library/other.go` for photography**: inside `LibraryPhotos` and `LibraryHomeVideos`, image files sharing a filename prefix with a sibling video are no longer discarded as video artwork. Only top-level folder cover names (`folder.jpg`, `cover.jpg`) lacking camera EXIF tags are treated as album artwork.
* **EXIF capture-time and local-timezone fidelity**: capture dates are extracted via an ordered priority chain (`SubSecDateTimeOriginal` → `SubSecCreateDate` → `DateTimeOriginal` → `CreationDate` → `CreateDate` → `MediaCreateDate` → `GPSDateTime` → filename pattern → file mtime). Both the UTC instant (`taken_at`) and photographer's local offset (`local_offset_minutes`) are persisted so timeline days and months always reflect the photographer's local wall-clock time regardless of the viewer's timezone.
* **Apple Live Photo pairing**:
  1. Primary match by EXIF/QuickTime `ContentIdentifier` / `MediaGroupUUID` within the same library/folder;
  2. Fallback match when stripped by export tools: same directory, same basename (`.heic`/`.jpg` + `.mov`), video duration ≤ 6 s and capture-time delta ≤ 3 s.
  The still image is the visible timeline asset (`live_photo_video_id` pointing to the `.mov`); the companion `.mov` is stored with `visibility = hidden` and follows the still image on deletion, trashing or sharing.
* **Android Motion Photo zero-copy playback**: JPEG/HEIC files carrying `GCamera:MotionPhoto`, `MicroVideoOffset` or XMP `Container:Directory` record `motion_offset` and `motion_length` on `PhotoAsset` without duplicating files on disk. `GET /photos/media/{id}/motion` serves the embedded MP4 byte slice directly over HTTP Range.
* **Automatic stacking & `.xmp` sidecars**: matching RAW (`.dng`, `.cr3`, `.arw`, `.nef`, `.raf`, `.orf`, `.rw2`) + JPEG/HEIC pairs and camera burst groups (`auto_stack_id`) auto-stack under one timeline tile; existing `.xmp` sidecars (`photo.jpg.xmp` / `photo.xmp`) merge ratings, descriptions, tags and dates during scans.

### 4.2 Zero-CGO Imaging Pipeline (`libs/imaging` & `imgdsp.wasm`)
* **Format decoding**: standard Go / `vpx` decoders handle JPEG, PNG, GIF, BMP and WebP with `CGO_ENABLED=0`; RAW/DNG files first extract their embedded high-resolution JPEG preview (`JpgFromRaw` / `PreviewImage`) for instant thumbnailing; HEIC/HEIF/AVIF/JXL/RAW full decoding (including EXIF-stripped public share downloads via `imaging.StripExif`) and home-video frame extraction / HDR tone mapping delegate cleanly to `jellyfin-ffmpeg` via `FallbackDecoder` without CGO.
* **Single-decode multi-tier generation**: each image is decoded once, auto-rotated by EXIF orientation (and transformed by any `AssetEdit` stack), and processed concurrently through `imgdsp.wasm` SIMD128 to emit:
  1. **ThumbHash** (~28 bytes stored in DB for instant zero-flicker placeholders);
  2. **Thumbnail** (~320 px WebP for timeline grids);
  3. **Preview** (~1440 px WebP for lightbox viewing and `plugins/photo-analysis` inference);
  4. **Fullsize** (generated only when the original is not natively browser-renderable, such as HEIC/RAW, or when non-destructive edits exist);
  5. **Perceptual hash (`pHash`)** and dominant color palette.
* **Storage-class awareness (`StorageClass`)**: `local` libraries pre-generate thumbnails asynchronously behind `QuietGate` and `VolumeLedger`; `network` and `cloud` (`rclone`) libraries read only file headers/EXIF via Range reads during scans and generate previews on demand with local disk caching to avoid bandwidth storms.

### 4.3 Offline Reverse Geocoding (`libs/geodata`) and Columnar Timelines
* **Offline geodata**: `libs/geodata` indexes a bundled/updatable compact GeoNames `cities500` + multilingual/Chinese alias dataset (~8–12 MB compressed, < 20 MB RAM) to resolve GPS coordinates into localized `country`, `state` and `city` entirely offline. Map views query `geohash` prefix clusters bounded by viewport `bbox` and zoom level.
* **Two-stage columnar timeline (`TimelineService`)**:
  1. `GetTimeBuckets` returns monthly counts (`repeated TimeBucketSummary { int32 month; int32 count; }`), sizing the entire virtual scrollbar and scrubber in a few kilobytes;
  2. `GetTimeBucket` returns compact Structure-of-Arrays (SoA) Protobuf repeated fields (`item_ids`, `ratios`, `thumbhashes`, `local_taken_unix`, `local_offset_minutes`, packed `flags` bitmask, `duration_ms`, `stack_counts`, `cities`) per visible month for instant justified-grid layout with zero layout shift.

---

## 5. Tiered Visual Intelligence (`plugins/photo-analysis`)

### 5.1 Tier 0: Built-In Core Intelligence (Zero ML Dependencies)
* **Structured & pinyin search**: filter by date range, location (multilingual + pinyin), camera make/model/lens, exposure/ISO, media kind (photo / home video / Live Photo / 360° / RAW / screenshot), favorites and star rating.
* **Memories (`PhotoMemory` scheduled job)**:
  * **On This Day**: curated flashback across past years (±1 day), deduplicated and prioritizing faces, favorites and diverse moments (up to 25 assets);
  * **Smart Trips**: spatiotemporal clustering of assets captured > 80 km from the user's home city for ≥ 1 day into one-click savable Trip albums;
  * **Growth & Birthday Memories**: when `PhotoPerson.birth_date` is set, builds annual birthday reels and computes exact age badges ("2 years, 4 months") on asset details.
* **Perceptual deduplication**: 64-bit `pHash` Hamming distance flags visually near-identical copies (e.g. re-saved messenger images vs. originals), suggesting the highest-quality keeper and merging albums, tags, favorites, ratings, GPS and descriptions from trashed duplicates.

### 5.2 Tier 1: Optional `plugins/photo-analysis` (`CGO_ENABLED=0` Go + `purego` ONNX)
`plugins/photo-analysis` is a first-party optional Go process plugin mirroring `plugins/audio-analysis/ort.go`:
* **On-demand runtime & model downloads**: the plugin binary ships lean (~15–20 MB) with no bundled weights. On first enable (or via its `TASK_RUNNER` download task), it fetches platform `libonnxruntime` (~15–30 MB) and **only the ONNX models for enabled capabilities** into `--plugin-data-dir`, supporting custom HuggingFace mirrors and administrator-managed offline model directories.
* **Hardware acceleration & idle unloading**: loads CPU, macOS CoreML, Windows DirectML or Linux CUDA/OpenVINO execution providers through `purego` ONNX Runtime, and optionally offloads inference to a `libs/containers` managed GPU container (NVIDIA CUDA, Intel OpenVINO, AMD ROCm, Rockchip RKNN). Sessions automatically unload after an idle TTL (default 5 minutes) to keep resident memory near zero between batches, and background indexing yields to active playback via `QuietGate`.

| Capability | Default Model (ONNX) | Optional Tiers | Disk Size (Default / Tiers) | Notes |
| :--- | :--- | :--- | :--- | :--- |
| **Face Detection & Recognition** | `buffalo_l` (InsightFace `det_10g` + `w600k_r50`) | `buffalo_s` (lightweight) | **~325 MB** (`buffalo_s`: ~160 MB) | Incremental centroid matching + periodic DBSCAN clustering; supports merge, split, manual face boxes, hide, and pet clusters |
| **Multilingual Semantic Search** | `ViT-B-16-SigLIP2-256` or `nllb-clip-base-siglip` (FP16/INT8 quantized dual encoders) | `ViT-SO400M-14-SigLIP2-384` (high accuracy) | **~500–750 MB** (high tier: ~1.5–2.2 GB) | Native Chinese/English/Japanese natural-language search ("sunset at the beach", "雪地里的狗") and high-precision visual duplicate detection |
| **Image OCR** | `PP-OCRv5_mobile` (det + rec + cls) | `PP-OCRv5_server` | **~25–35 MB** (server tier: ~130–160 MB) | Indexes screenshot/receipt/sign text in `AssetOcr` and powers in-viewer select-to-copy text overlays |

* **Dual-database vector search without mandatory extensions**: embeddings are persisted compactly in the database as binary `BLOB`s (`int8` scalar-quantized vectors + scale: 516 bytes per 512-d vector, ~51 MB RAM for 100,000 photos). `plugins/photo-analysis` maintains an in-process quantized HNSW/SIMD index returning semantic and face-similarity queries in < 10 ms identically on SQLite and PostgreSQL.

### 5.3 Tier 2: Mavio Assistant Integration (`libs/intent`, `plugins/speech`, `plugins/ai`)
* **Fast path (`libs/intent`)**: offline voice/text intents for opening Photos, viewing recent memories, filtering by person/year and casting an album slideshow to a named TV.
* **AI path (`plugins/ai`)**: `search_photos` (combining semantic vectors, OCR, people, location, date and EXIF), `create_photo_album` and `cast_photo_slideshow` tools for complex household requests.

---

## 6. Mobile Auto-Backup, Incremental Sync and Family Sharing

### 6.1 Mobile Auto-Backup Features and Policies
* **Per-album selection**: users choose which device albums to back up (Camera Roll, Favorites, specific messaging/camera folders) and which to exclude (e.g. Screenshots), and may optionally mirror selected local albums into Mavio virtual albums.
* **Network, power and debounce policies**: configurable Wi-Fi-only (or photos on cellular, videos on Wi-Fi), charging-only, minimum battery percentage and a capture debounce delay (default 5–10 s) so immediately deleted shots are not uploaded.
* **Seamless LAN / WAN routing**: clients prefer direct LAN connections for full Wi-Fi speed at home and automatically roam through `mavio.dev` and `apps/relay` while traveling, with zero port forwarding or reverse-proxy setup.
* **Fidelity & iCloud handling**: preserves Live Photos, Android Motion Photos, RAW and 4K Dolby Vision HDR videos bit-for-bit; on iOS, supports fetching iCloud-optimized originals on demand or skipping cloud-only local stubs; supports uploading edited versions or stacking originals alongside edits.
* **Merged local + cloud timeline & "Free Up Space"**: mobile timelines seamlessly merge on-device and server assets (deduplicated by `device_asset_id` and `content_hash`) with subtle sync badges. One-tap **Free Up Space** re-verifies every candidate's `item_id` and `content_hash` against the server before invoking OS-recoverable trash APIs (`PHPhotoLibrary` delete / Android `MediaStore.createTrashRequest`), keeping full cloud timeline browsing intact via cached `ThumbHash` and thumbnails.

### 6.2 Native Backup and Sync Mechanism (`libs/client-rust` + iOS / Android)

Platform-specific photo library access, background scheduling and OS-managed upload sessions live in native Swift (`apps/ios`) and Kotlin (`apps/android`); local SQLite state, streaming SHA-256 hashing, bulk dedup pre-checks, resumable upload framing and delta sync live once in `libs/client-rust`:

```mermaid
sequenceDiagram
    participant App as Mobile App (Swift/Kotlin + libs/client-rust)
    participant OS as OS Background Daemon (URLSession / WorkManager)
    participant Relay as LAN Direct / mavio.dev Relay
    participant Server as Mavio Server

    Note over App: Photo library change or Wi-Fi + Charging trigger
    App->>App: Scan selected albums, hash changed files (SHA-256)
    App->>Relay: PhotoAssetService.CheckAssetsBulk(hashes, device_asset_ids)
    Relay->>Server: Forward bulk pre-check
    Server-->>App: Status per asset (NEW / DUPLICATE / PARTIAL + offset)
    App->>OS: Hand off NEW/PARTIAL uploads (iOS Live Photo: .MOV first, then .HEIC)
    OS->>Server: POST/PATCH /photos/upload (Upload-Offset, Upload-Complete)
    Server-->>OS: 201 Created (item_id, update_seq)
    OS-->>App: Background completion callback
    App->>Server: PhotoSyncService.StreamDelta(cursors)
    Server-->>App: Stream changed assets, EXIF, albums, people, memories, tombstones
    App->>App: Apply delta to local SQLite; update merged timeline
```

* **iOS background execution**: foreground `PHPhotoLibraryChangeObserver` for instant capture sync; `BGAppRefreshTask` (20–30 s budget) runs local scan, remote delta sync, hashing and upload enqueueing concurrently; `BGProcessingTask` handles larger overnight charging batches; all actual file transfers are handed to **`URLSessionConfiguration.background`** (`nsurlsessiond`) so uploads finish reliably even after iOS suspends the app.
* **Android background execution**: `WorkManager` with `ContentUriTrigger` on `MediaStore.Images` and `MediaStore.Video` (with debounce delay and Wi-Fi/charging constraints) plus periodic fallback; batches containing large videos (> 200 MB) or active foreground runs promote automatically to a `dataSync` Foreground Service with progress notification so Doze never interrupts 4K video uploads.
* **Resumable upload & atomic Live Photo pairing**: `/photos/upload` implements IETF resumable uploads (`Upload-Length`, `Upload-Offset`, `Upload-Complete`), streams into `.part` files with on-the-fly SHA-256 verification and atomically moves completed files into the target library's rendered `StorageTemplate`. For iOS Live Photos, the client uploads the paired `.MOV` first (`is_live_photo_motion = true`) to obtain `live_photo_video_id`, then uploads the `.HEIC` referencing it so pairing commits atomically.

### 6.3 Family Sharing, Privacy and Retention
* **Partner Sharing (`PhotoPartner`)**: one-way or mutual sharing between household members with an optional `in_timeline` toggle to interleave a partner's timeline directly into your own.
* **Collaborative Family Albums (`PhotoAlbum`)**: role-based sharing (`owner` / `editor` / `viewer`), one-click **Share with Home** (automatically tracking Home membership from [Accounts](accounts.md)), and an inline `PhotoActivity` feed for likes and comments on individual photos.
* **External Share Links (`SharedLink`)**: clean public web view at `/s/p/{slug}` supporting optional passwords, expiration dates, download toggles, **EXIF/GPS stripping (`show_exif = false` by default)** and **guest uploads (`allow_upload`)** to collect wedding or trip photos from relatives without accounts.
* **Locked Folder & 30-Day Trash**: PIN/biometric-guarded vault (reusing Mavio's user PIN and elevated session verification) strictly hidden from timelines, search, Memories, widgets and TVs; soft-deleted items remain recoverable in Trash for 30 days before permanent cleanup.

---

## 7. Integrated Multi-Platform Client Experience

### 7.1 Three-Way Space Switcher and Photos Navigation
The top-left navigation chrome upgrades its mode button into a **three-way popover menu (`Video` · `Music` · `Photos`)**, displaying only the spaces available on the connected server. Selecting **Photos** switches the sidebar (and mobile tab bar) into the dedicated Photos space:

* **Timeline (`/photos`)**: horizontal Memories story strip above a justified-row timeline combining photos and home videos chronologically, with quick filter pills (**All / Photos / Home Videos / Favorites / Partner**), proportional draggable date scrubber with floating date pill, `G` calendar heatmap jump-to-date, `Shift+Click` / `Ctrl/⌘+A` multi-selection and full bulk action bar (favorite, archive, hierarchical tags, album, stack, date/GPS, relative date/timezone shift, share link + QR, ZIP download, lock, trash).
* **Explore (`/photos/explore`), Map (`/photos/map`), Places (`/photos/places`), People (`/photos/people`, `/photos/people/manage`) & Memories (`/photos/memories`)**: unified semantic/OCR/metadata/tag/album-membership search bar, interactive MapLibre GL slippy map with dark/light Carto tiles and cluster drawer, country/state/city Places directory, cropped face-portrait People & Pets wall with closest-people merge suggestions, hide/show toggle and face cluster groups, plus a full Memories archive with fullscreen interactive story viewer.
* **Collections & Library**: **Albums (`/photos/albums`)** with album map view, member roles, leave album and per-photo likes/comments; **Sharing (`/photos/sharing`, `/photos/partners/$userId`)** with shared-link create/edit dialogs, SVG QR codes and dedicated partner timelines; **Favorites (`/photos/favorites`)**, **Recently Added (`/photos/recently-added`)**, **Hierarchical Tags (`/photos/tags`)**, **Archive (`/photos/archive`)** and **Folders (`/photos/folders`)** preserving physical directory trees per `LibraryKind.Photos` and `LibraryKind.HomeVideos`.
* **Utilities (`/photos/utilities`) & Settings (`/photos/settings`)**: interactive Duplicate Resolver (per-item keep checkboxes, Keep Selected / Keep All / Stack / Dismiss / Deduplicate All), Large Files finder, Bulk Geolocation (missing-GPS filter + MapLibre location picker), rule-based Photo Workflows builder with manual runs and execution logs, Storage Stats, PIN-protected Locked Folder, 30-day Trash, per-user Photo Settings & Locked Folder PIN management, and the **Admin Photo Console** (job queues, Storage Template builder/preview/disk migration, Storage Integrity & orphan repair + CSV export, per-user storage quotas).

### 7.2 Viewer, Editing and Desktop/Web Polish
* **Justified grid, global upload & zero-flicker placeholders**: preserves natural aspect ratios with day headings, ThumbHash placeholders, hover Live Photo/video preview, global drag-and-drop (including recursive folder traversal), `Ctrl/⌘+V` clipboard paste upload, 3× concurrent upload workers with Screen WakeLock, and keyboard shortcuts (`?` cheat sheet, `G`, `Space`, `F`, `I`, `Z`, `[`/`]`, `⌘C`, `Delete`, arrow keys).
* **Immersive Lightbox**: preloads adjacent previews, smooth wheel/pinch zoom up to 8× with pan, interactive 8-handle draggable crop box with aspect presets and rule-of-thirds overlay, SVG face bounding boxes with drag-to-draw manual face tagging, bottom stack strip (`ArrowUp`/`ArrowDown`), inline Live Photo/Motion Photo and `hls.js` / web-safe H.264 SDR video playback, Find Similar & per-photo Comments drawers, toggleable OCR text-selection overlay, and a collapsible inspector drawer (click-to-edit date/timezone/location with MapLibre mini-map, hierarchical tags, XMP sidecar writeback, EXIF + histogram, and per-asset maintenance jobs).

### 7.3 Living-Room TV Cinema and Ambient Photo Frame (`tvOS`, `Android TV`, TV Mode)
* **10-foot family gallery**: D-pad/remote-friendly shelves for Memories, Trips, Family Albums and People; Locked folders and hidden people are strictly excluded on TVs.
* **Cinema Slideshow & Screensaver**: smooth Ken Burns pan/zoom over cover-tinted ambient backdrops (`imgdsp.wasm` palettes), automatic inline playback of Live Photos and 4K HDR home videos (through `PlaybackService`), optional unobtrusive date/city/age corner overlay, **direct background soundtrack integration with Mavio Music** (with automatic audio ducking whenever a home video or Live Photo plays its own audio), and one-tap **Cast to TV** from phones or voice assistant (`SessionService`).

---

## 8. API Contracts (`mavio.photos.v1` and HTTP)

### 8.1 Connect Services (`libs/proto/mavio/photos/v1/`)
* **`TimelineService`**: `GetTimeBuckets`, `GetTimeBucket` (columnar SoA with signed `thumb_urls` & `preview_urls`), `GetMapClusters`, `GetCalendarHeatmap`, `ListMemories`, `CreateMemory`, `UpdateMemory`, `DeleteMemory`, `UpdateMemoryAssets`, `GenerateMemories` (including Year in Review).
* **`PhotoAssetService`**: `GetAssetDetail`, `UpdateAssets`, `ShiftAssetsTakenAt`, `CopyAssetMeta`, `SetAssetEdits`, `RunAssetJobs`, `TrashAssets`, `RestoreAssets`, `DeleteAssetsPermanently`, `EmptyTrash`, `UnlockLockedFolder`, `SetLockedFolderPin`, `CheckAssetsBulk`, `VerifyBackedUpAssets`, `ListStacks`, `GetStack`, `CreateStack`, `UpdateStack`, `RemoveStackAsset`, `Unstack`, `BulkUnstack`, `ListDuplicates`, `ResolveDuplicates`, `DismissDuplicateGroup`, `GetDownloadInfo`, `ListAssetMetadata`, `SetAssetMetadata`, `DeleteAssetMetadata`, `GetPhotoUserSettings`, `UpdatePhotoUserSettings`, `GetStorageStats`.
* **`PhotoAlbumService`**: `ListAlbums`, `GetAlbum`, `CreateAlbum`, `UpdateAlbum`, `DeleteAlbum`, `LeaveAlbum`, `AddAlbumAssets`, `AddAssetsToAlbums`, `RemoveAlbumAssets`, `ReorderAlbumAssets`, `UpdateAlbumMembers`, `ListAlbumActivities`, `AddAlbumActivity`, `DeleteAlbumActivity`, `GetAlbumMapClusters`, `GetAlbumStats`, `GetAlbumContributions`.
* **`PhotoPersonService`**: `ListPeople`, `GetPerson`, `UpdatePerson`, `MergePeople`, `ListClosestPeople`, `ReassignFace`, `CreateManualFace`, `DeleteFace`, `SharePerson`, `UnsharePerson`, `ListClusterGroups`, `CreateClusterGroup`, `JoinClusterGroup`, `LeaveClusterGroup`.
* **`PhotoShareService`**: `ListPartners`, `AddPartner`, `UpdatePartner`, `RemovePartner`, `ListSharedLinks`, `CreateSharedLink`, `UpdateSharedLink`, `DeleteSharedLink`, `AddSharedLinkAssets`, `RemoveSharedLinkAssets`, `VerifySharedLink`.
* **`PhotoSyncService`**: `StreamDelta` (14 entities including tags, stacks, activities, album links/members and user settings), `GetSyncCursors`, `AckSyncCursors`.
* **`PhotoSearchService`**: `SearchPhotos` (semantic + structured filter intersection, tag/album/GPS/size/offline filters, sort order), `SearchSimilar`, `GetRandomPhotos`, `ListLargeAssets`, `ListPlaces`, `ReverseGeocode`, `GetSearchFilters`, `ListPhotoFolders`.
* **`PhotoTagService`**: `ListTags`, `CreateTag`, `UpdateTag` (cascading hierarchical prefix rename), `DeleteTag`, `TagAssets`, `UntagAssets`.
* **`PhotoWorkflowService`**: `ListWorkflows`, `CreateWorkflow`, `UpdateWorkflow`, `DeleteWorkflow`, `RunWorkflow`, `ListWorkflowLogs`.
* **`PhotoAdminService`**: `PreviewStorageTemplate`, `RunStorageTemplateMigration`, `GetPhotoJobStats`, `RunPhotoJob`, `RunIntegrityCheck`, `ListIntegrityReports`, `ResolveIntegrityReport`, `AdminUpdateUserPhotoQuota`.

### 8.2 Plain HTTP Endpoints and CLI
* `OPTIONS`/`POST`/`HEAD`/`GET`/`PATCH`/`DELETE /photos/upload[/{upload_id}]` & `PUT /photos/upload/{upload_id}/sidecar`: DB-persisted IETF resumable uploads with streaming SHA-256 verification, XMP sidecar upload and per-user quota enforcement (`413`).
* `GET /photos/media/{id}/{thumb|preview|fullsize|original|video}` & `GET /photos/media/faces/{face_id}/thumb`: ETag caching, WebP negotiation, cached web-safe H.264 SDR video transcode, cropped 250×250 face portraits, signed short-lived URLs and optional EXIF stripping.
* `GET /photos/media/{id}/motion`: zero-copy HTTP Range streaming of embedded Android Motion Photo MP4 slices.
* `POST /photos/download/archive[?edited=1]`: streaming ZIP download of selected assets or whole albums (with optional edited renders and paired Live Photo motion clips).
* `GET /photos/admin/integrity/csv`: admin CSV export of untracked, missing and checksum-mismatched storage findings.
* `GET /s/p/{slug}`: anonymous or password-gated public web viewer and optional guest upload page.
* `mavio photos upload`: built-in bulk-import CLI with recursive directory scanning, SHA-256 pre-check deduplication, album creation, sidecar upload and concurrency control.

---

## 9. Phased Delivery

Photos lands bottom-up across four phases in the [Roadmap](roadmap.md):

| Phase | Theme | Scope |
| :--- | :--- | :--- |
| **P42** | Photos domain, modern formats, scanning and fast timeline | `libs/core` & `libs/store` photo schemas and dual-dialect migrations; `libs/imaging` zero-CGO `imgdsp.wasm` + RAW embedded preview + `ffmpeg` HEIC/AVIF/JXL fallback (`StripExif`), EXIF/XMP parsing, auto-orientation, multi-tier caching and `pHash`; `libs/geodata` offline reverse geocoding; `libs/library/other.go` Live Photo / Motion Photo / auto-stacking refactor; `TimelineService` columnar buckets, map clusters, Memories, non-destructive edits; `HubService` `exclude_photos` capability flag; Web three-way mode popover, Photos workspace, virtualized justified timeline, scrubber, lightbox and Folders view |
| **P43** | Uploads, incremental sync, family sharing and organization | IETF resumable `/photos/upload`, `CheckAssetsBulk` deduplication + partial resume offset and `StorageTemplate` filing; `PhotoAlbumService` (virtual albums, smart albums, Home collaboration, likes/comments), `PhotoPartner`, `SharedLink` (HMAC share grant, password/expiry/EXIF stripping/guest upload), PIN-gated Locked Folder, 30-day Trash with managed cleanup & external hide, Multi-Index Hashing `pHash` Duplicate Resolver with metadata merging, streaming ZIP download; `PhotoSyncService` delta stream and `libs/client-rust` SQLite sync engine |
| **P44** | Native clients, mobile auto-backup and TV photo cinema | Web TV mode living-room gallery, Ken Burns slideshow, inline 4K HDR video & Live Photo playback and Mavio Music soundtrack with audio ducking (shipped); native iOS (`PHPhotoLibrary` + `BGTaskScheduler` + `URLSessionConfiguration.background`), Android (`WorkManager` + `ContentUriTrigger` + large-video Foreground Service), macOS/Desktop and `tvOS`/`Android TV` shells with UniFFI bindings over `libs/client-rust` (scheduled next; `exclude_photos` keeps existing native clients backward-compatible until upgraded) |
| **P45** | Visual intelligence (`plugins/photo-analysis`) and assistant | Optional `plugins/photo-analysis` (`CGO_ENABLED=0` Go + `purego` ONNX Runtime, per-capability model downloads, ref-counted idle TTL unload, optional GPU container offload): InsightFace SCRFD+ArcFace clustering (`buffalo_l`/`buffalo_s`), multilingual SigLIP2 `tokenizer.json` + `textual.onnx`/`visual.onnx` semantic search, PP-OCRv5 DBNet+CTC with in-viewer text selection, owner-scoped in-process `int8` quantized vector index (SQLite & PostgreSQL); server `assistant` photo search/album tools (`libs/intent` offline voice grammar scheduled with P44 native shells) |

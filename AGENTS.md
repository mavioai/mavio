# AGENTS.md

> English | [简体中文](AGENTS.zh-CN.md)

This is the repository working guide for AI coding agents (and new developers). It summarizes the rules; the details live in the documents below. When this file conflicts with them, the documents win and this file must be corrected accordingly.

| Document | Contents |
| :--- | :--- |
| [docs/architecture.md](docs/architecture.md) | System design: technology choices, repository structure, dependency direction, storage, imaging, plugins, media pipeline, library scanning |
| [docs/domain.md](docs/domain.md) | Domain model: entities, enumerations, hierarchies, rules, repository ports |
| [docs/development.md](docs/development.md) | Toolchain, Nx, Go module conventions, code generation, code quality, CI, releases |
| [docs/testing.md](docs/testing.md) | Test layers, porting tests from Jellyfin, test media |
| [docs/roadmap.md](docs/roadmap.md) | Phases, completion criteria, current status, risks |
| [docs/optimization.md](docs/optimization.md) | Optimization topics, each with an implementation index: storage I/O latency mitigation and speculative warming, storage access by storage class, reading remote storage through rclone |
| [docs/tv.md](docs/tv.md) | Television layout: screen, navigation bar, focus, menus, screens, player, per platform |
| [docs/plugins.md](docs/plugins.md) | Plugin platform: host API, events, HTTP routes, tasks, remote devices, provider types; the DLNA plugin |
| [docs/clients.md](docs/clients.md) | Clients: the embedded web UI, the Apple, Android and desktop apps, the shared Rust core, the design system |
| [docs/accounts.md](docs/accounts.md) | Accounts: mavio.dev and standalone modes, library access, managed users and switching, Homes, friends, tokens |
| [docs/mavio-dev.md](docs/mavio-dev.md) | mavio.dev: website and API, push to servers, certificates and subdomains, relay, deployment |
| [docs/assistant.md](docs/assistant.md) | Assistant: the fast path's grammar, tools and client actions, the AI path with remote tools and code mode, conversations and memory, speech, the clients |
| [docs/jav.md](docs/jav.md) | JAV: codes, scanning and grouping, the scraper-jav plugin, acquisition, adult isolation, and the general Studio, import list, review and variant capabilities it brings |
| [docs/chinese.md](docs/chinese.md) | Chinese releases and metadata: Chinese release names, sites' descriptions and release groups, title rules, selecting the files of packs, library rules, Douban and Bangumi, MoviePilot as an upstream |
| [docs/music.md](docs/music.md) | Music: domain, scanning and CUE, metadata and lyrics, discovery and Flows, acquisition, audio analysis and playback engine, integrated multi-platform clients, social and OpenSubsonic |
| [docs/photos.md](docs/photos.md) | Photos and home videos: domain, modern formats and Live/Motion Photos, offline geodata, columnar timeline, mobile auto-backup and delta sync, family sharing, TV photo cinema and optional visual intelligence |
| [docs/jellyfin-compat.md](docs/jellyfin-compat.md) | Evaluation of a Jellyfin API compatibility shim (not adopted) |

## Project Overview

Mavio is a self-hosted media server with a Go server at its core. It draws on Jellyfin's domain knowledge and test assets but is not compatible with the Jellyfin ecosystem. It is licensed under **GPL-3.0**.

Current phases: **P6 server assembly and distribution**, **P16 acquisition data sources** (waiting only on Mavio's own TMDB key), **P21 clients and ecosystem**, **P25 storage backends and rclone**, **P27 AI gateway and subtitle translation**, **P28 accounts**, **P29 assistant**, **P30 container dependencies**, **P31 proxies and challenge solving**, **P32 metadata in several languages**, **P33 general foundation** (acceptance waiting on the same key), **P34 JAV library and metadata**, **P35 JAV acquisition and follows** and **P36 JAV clients** (see [docs/roadmap.md](docs/roadmap.md)). The clients of [docs/clients.md](docs/clients.md) are built in the order the roadmap gives; create a client's directory (`apps/web`, `apps/ios`, `apps/tvos`, `apps/macos`, `apps/android`, `apps/android-tv`, `apps/desktop`, `libs/client-ts`, `libs/client-rust`, `libs/apple`, `libs/android`, `libs/design`) only when its step starts.

## Directory Structure

```text
apps/server/          Go server: cmd/mavio, wiring, Connect service implementations (internal/)
libs/proto/           Contracts: *.proto, buf config, gen/go (generated code, committed)
libs/plugin/          Plugin SDK and host runtimes (published); TypeScript SDK in ts/, Python SDK in python/
libs/core/            Domain model and port interfaces; standard library only
libs/store/           ent + sqlc + Atlas, SQLite and PostgreSQL
libs/naming/          File name parsing (pure functions)
libs/metadata/        NFO, external IDs, rating systems, metadata merging, CUE sheets, TTML/YRC/QRC lyrics, and lossless audio tag read/write (Rust WASM lofty in tagwasm/)
libs/subtitle/        Subtitle parsing and conversion (pure functions)
libs/imaging/         Image processing (no CGO; Rust WASM SIMD128 resize/sharpen and cover palette extraction in imgdsp/)
libs/media/           probe / keyframes / hwaccel / decision / planner / supervisor (Rust WASM SIMD128 Silero VAD, FFT subsync, and music DSP in dsp/)
libs/library/         Scanner, resolver chain, job scheduling
libs/streaming/       HLS (fMP4/CMAF)
libs/release/         Release title parsing (from P15, pure functions)
libs/acquire/         Acquisition engine: profiles, decisions, searches, queue, import (from P18)
libs/rclone/          rclone rcd: rc client, storage on remotes, media proxy, rcd supervision (from P25)
libs/containers/      Container engines: detection, Engine API client, plugins' container dependencies (from P30)
libs/jav/             JAV codes: parsing, normalization, systems, variants, parts (from P34, pure functions)
libs/ime/             Pinyin input: Chinese candidates for the on-screen keyboard from AOSP PinyinIME's embedded dictionary (pure functions)
libs/geodata/         Offline reverse geocoding from compact GeoNames cities and multilingual aliases (from P42)
plugins/<name>/       Plugins (built as wasip1 WASM by default)
plugins/ai/           AI gateway and agent sessions: a Go process plugin built on PiG (AI providers, durable sessions, QuickJS WASM code mode)
plugins/speech/       Voice sessions on Pipego (embedded Rust WASM Silero VAD & SmartTurn v3.2) and subtitle transcription on speaches + zero-CGO ONNX: a Go process plugin (from P29)
plugins/solvers/      Challenge solvers, FlareSolverr as a container dependency: a Go process plugin (from P31)
plugins/scraper-jav/  JAV metadata, lists and discovery across sites, providing the JAV capability: a Go process plugin (from P34)
plugins/lyrics/       Multi-source synced lyrics (LRCLIB): a WASM plugin (from P38)
plugins/music-deezer/      Deezer login-free global charts, editorial playlists, related artists and catalog discovery (cross-source playback): a WASM plugin (from P39)
plugins/music-apple/       Apple Music & iTunes charts, new albums, songs and catalog discovery (cross-source playback): a WASM plugin (from P39)
plugins/music-spotify/     Spotify Web API playlists, personal library, new releases and catalog discovery (cross-source playback): a WASM plugin (from P39)
plugins/music-listenbrainz/  ListenBrainz personal listening engine (Weekly Jams/Exploration, Music Neighbors, two-way scrobble & love feedback, MBID Mapper): a WASM plugin (from P39)
plugins/music-tidal/       TIDAL device-code OAuth, playlists, favorites and direct Hi-Res/FLAC streaming: a WASM plugin (from P39)
plugins/music-netease/   NetEase Cloud Music metadata, charts, playlists, word-timed lyrics and per-user Cookie config: a WASM plugin (from P39)
plugins/music-qq/        QQ Music metadata, charts, playlists, word-timed lyrics and per-user Cookie config: a WASM plugin (from P39)
plugins/music-youtube/   YouTube Music pure-Go InnerTube discovery & streaming, plus optional yt-dlp and bgutil-pot container dependencies: a Go process plugin (from P39)
plugins/music-sources/   Music acquisition sources (slskd container, Tidarr, official 30s previews): a Go process plugin (from P39)
plugins/audio-analysis/  Optional MusiCNN neural acoustic embeddings and similarity search: a Go process plugin (from P41)
plugins/photo-analysis/  Optional local visual intelligence (InsightFace clustering, multilingual SigLIP2 search, PP-OCRv5) via purego ONNX Runtime: a Go process plugin (from P45)
plugins/subsonic/        Optional OpenSubsonic API gateway (/rest/*.view): a Go process plugin (from P41)
libs/intent/          The assistant's grammar in Rust: linked by libs/client-rust, built as WASM (intent:wasm) for the server (from P29)
apps/web/             Web UI (React + Vite), built into apps/server/internal/webui/dist and embedded by the server
apps/website/         mavio.dev: accounts, access records, Homes, push to servers (TanStack Start on Cloudflare Workers, from P28)
apps/relay/           Relay for servers that cannot be reached directly: TLS passthrough by SNI (from P28)
apps/dns/             Name servers of s.mavio.fyi: names computed from addresses, ACME challenges (from P28)
libs/client-ts/       The web UI's Connect client and TanStack Query hooks
apps/{ios,tvos,macos}/  Apple apps (SwiftUI on iPhone, iPad and Apple TV, AppKit on the Mac); their Xcode projects are generated by libs/apple/scripts/gen-project.py
libs/apple/           Swift packages the Apple apps share: MavioKit, MavioPlayer, MavioCommon, MavioUI, MavioScreens, MavioAdmin, the Mac's MavioAppKit and MavioMac* targets, and the core's XCFramework
apps/android{,-tv}/   Android apps (Compose, Compose for TV), Gradle builds that include libs/android
libs/android/         Gradle modules the Android apps share: core, player, ui, admin
libs/client-rust/     Shared Rust core of the clients (Cargo workspace; api = generated messages and clients; capi = C ABI and its Go binding)
libs/design/          Design system of the clients: tokens, icons, the logo, the AI providers' logos, the sign-in sky's stickers, strings, component specifications; gen/ for every client
tools/nx-go/          Local Nx plugin: infers an Nx project from every go.mod and builds the dependency graph
tools/nx-cargo/       Local Nx plugin: infers an Nx project from every Cargo workspace
tools/nx-uv/          Local Nx plugin: infers an Nx project from every member of the uv workspace (root pyproject.toml)
tools/{fixtures,testport}/  Test media generation, test case porting
tools/plugindist/     Packaging of the first-party plugins and their catalog
tools/deps/           The pins of the clients' prebuilt native libraries from mavio-deps, and their download
deploy/compose/       Docker Compose deployment: the server, PostgreSQL, the plugins' container dependencies; a deployment's .env lives here, ignored
```

Libraries under `libs/` are named by domain; a single library can be both a Go module and an npm package.

## Environment and Common Commands

Tool versions are pinned in `mise.toml` (go, node, pnpm, bun, python, uv, buf, golangci-lint, sqlc, java, gradle, jellyfin-ffmpeg).

```bash
mise install            # Install the pinned toolchain
pnpm install            # Install Nx
```

```bash
pnpm nx run-many -t build test lint tidy-check     # Check everything
pnpm nx affected -t build test lint tidy-check     # Check affected projects only
pnpm nx run proto:generate                         # Regenerate libs/proto/gen
pnpm nx run proto:buf-lint                         # buf lint + format check
pnpm nx run <project>:bench                        # Run a project's benchmarks
pnpm nx show projects                              # List projects (name = directory name)
```

`pnpm nx` runs Nx under `mise exec`, so targets use the pinned tools even in a shell that does not activate mise. Every Go module also works without Nx, run under mise the same way: `cd libs/naming && mise exec -- go test ./...`.

Every Go project has these inferred Nx targets: `build` (`CGO_ENABLED=0`), `test`, `bench`, `lint`, `tidy-check` (`GOWORK=off go mod tidy -diff`). `libs/proto` additionally has `generate` and `buf-lint`; it generates Go, TypeScript (`gen/ts`, the npm package `@mavio/proto`), Rust (`gen/rust`, included by `libs/client-rust/api`) and Python (`gen/python`, the uv package `mavio-proto`). `capi` (`libs/client-rust/capi`, the Go binding of the core's C ABI) has them too, for the C ABI's messages in `libs/client-rust/proto`, and its `test` runs after `client-rust:build`. Every Cargo workspace has `build`, `test`, `bench` and `lint` (`cargo fmt --check` + clippy with `-D warnings`); `libs/intent`, `libs/media/dsp` (`dsp`) and `libs/imaging/imgdsp` (`imgdsp`) also have `wasm` (building committed WASM modules for the server and Go libraries). `libs/proto`, `libs/design`, `libs/plugin`, `libs/client-ts` and `apps/web` have `typecheck` (TypeScript), `libs/client-ts` has `test` (Vitest), `libs/plugin` has `test-ts` (Vitest, run before its Go `test`), every member of the uv workspace (`libs/plugin/python`) has `test` (pytest), `lint` (ruff and pyright) and `tidy-check` (`uv lock --check`), `tools/plugindist` has `dist` (every first-party plugin for every platform, and their catalog, in `tools/plugindist/dist`) and `catalog` (for this platform, into `plugins/catalog.json` for a development server), every plugin has `dev` (builds it into its `dist/dev` again whenever its sources change, for a server run with `--plugin-dev`), `apps/web` has `build` (Vite), on which the server's `build` and `dist` depend, the server has `dev` (the development server on port 18686, with the checkout's plugin catalog; every port used in development is in the 18xxx range, listed in [docs/development.md](docs/development.md) §2.4) and `compose` (builds the server for Linux and runs it in the Compose deployment in place of its image's, `deploy/compose/dev-server.sh`), and `libs/design` has `generate` (`pnpm nx run design:generate`, whose `gen/` is committed) and `gallery`. `apps/web` has `snapshot` (Playwright in its container image, with Docker), `storybook` and `build-storybook` (the components' Storybook, into `dist/storybook/web`); every client's `snapshot-record` records the references of its snapshot tests ([docs/clients.md](docs/clients.md) §6.8). The Apple projects (tag `platform:apple`) build only on macOS: `libs/apple` has `core` (builds the shared core into `build/MavioCoreFFI.xcframework`), `ass` (fetches libass from mavio-deps into `build/Libass.xcframework`), `generate` (the Swift messages of `libs/proto` into `gen/MavioProto`, committed), `build` and `test` (SwiftPM), `lint` (`swift format`) and `snapshot` (the snapshot tests on the iOS simulator); `apps/ios`, `apps/tvos` and `apps/macos` have `build` (unsigned `xcodebuild`, the iPhone app's signed ad hoc for the simulator's Keychain), `lint` and `generate` (their committed Xcode projects). The Android projects (tag `platform:android`, with `ANDROID_HOME` set) run Gradle: `libs/android` (Nx name `android-lib`) has `core` (builds the shared core for Android into `core/build/rust`), `mpv` (fetches libmpv from mavio-deps into `player/build/mpv`), `ffmpeg` (fetches Media3's FFmpeg extension from mavio-deps into `player/build/ffmpeg`), `build`, `test` (unit tests), `snapshot` (compares the snapshots of `ui`) and `lint` (Android lint); `apps/android` and `apps/android-tv` have `build`, `release` (an R8-shrunk release build, with the baseline profile their `baselineprofile` module generates) and `lint`. See [docs/development.md](docs/development.md) §2.

## Go Conventions

### Modules and Dependencies
- Every Go project in `apps/*`, `libs/*` and `plugins/*` is an independent Go module with module path `github.com/mavioai/mavio/<dir>`; the `go` directive is `1.27.5` everywhere.
- Dependencies between in-repo modules are declared **both** in `go.work` and in each `go.mod` as `require` + relative-path `replace` (see `apps/server/go.mod`). This keeps `go mod tidy` and builds working with `GOWORK=off`. To add an internal dependency:
  ```bash
  go mod edit -require=github.com/mavioai/mavio/libs/core@v0.0.0 -replace=github.com/mavioai/mavio/libs/core=../core
  GOWORK=off go mod tidy
  ```
- New module: create the directory → `go mod init github.com/mavioai/mavio/<dir>` → change the `go` directive to `1.27.5` → add it to `use` in `go.work`. Nx picks it up automatically with no `project.json`; add one only to override default targets (see `plugins/scraper-tmdb/project.json`).
- `libs/proto` and `libs/plugin` are imported by third-party plugins and are tagged independently (e.g. `libs/proto/v0.1.0`); before releasing `libs/plugin`, release the `libs/proto` version it depends on and update its `require`. Other modules promise no stable external API.
- The dependency direction is enforced by the depguard rules in `.golangci.yml` (architecture document §3.2): `core` and `ime` depend only on the standard library; `naming`, `subtitle`, `release`, `jav`, `geodata`, `rclone` and `containers` depend only on `core`; `media`, `imaging`, `metadata` and `store` do not depend on `library`, `streaming` or `plugin`; `library`, `streaming` and `acquire` access storage only through ports in `core`; `plugin` depends only on `proto`; no lib depends on `apps/*` or `plugins/*`. **Only `apps/server` does wiring.** To change the dependency direction, update the architecture document first.

### Third-party Dependency Guidelines
- **No CGO**: the server is built with `CGO_ENABLED=0`. When native capabilities are needed, prefer an ffmpeg child process or a WASM module running on wazero.
- The SQLite driver is `ncruces/go-sqlite3`; library change detection is done with full reconciliation scans (architecture document §9).
- Licenses must be compatible with GPL-3.0: MIT, BSD, ISC, Apache-2.0, MPL-2.0, LGPL and GPL-3.0 are fine; **GPL-2.0-only is not allowed**.
- Do not add a third-party library for anything the standard library or `golang.org/x/*` can do (e.g. use `errgroup.SetLimit` for concurrency).
- File name rules ported from Jellyfin keep their .NET regular expression syntax and run on `dlclark/regexp2`; do not rewrite them for `regexp`.

### Code Style
- Formatting: gofumpt + goimports (this repository's imports in their own group), checked by golangci-lint.
- Always log with `log/slog`, using the `*Context` variants when a context is available; never use `fmt.Print*` for logging.
- `context.Context` is the first parameter; every potentially blocking operation must honor cancellation.
- Wrap errors with `fmt.Errorf("...: %w", err)` and inspect them with `errors.Is` / `errors.As`; never swallow errors.
- No mutable package-level global state; inject dependencies explicitly through constructors.
- Use `os.Root` to confine file system access to the library root when touching media libraries.
- Paths the server records or compares are slash-separated (`filepath.ToSlash`) and handled with `path`; convert with `filepath.FromSlash` only at the operating system's boundary, and build test paths from `filepath.ToSlash(t.TempDir())` (development guide §5.1).
- Prefer modern standard library features: `iter.Seq` pipelines, `slices`/`maps`, `net/http` routing patterns, `http.Protocols` (h2c).
- Every package has a package comment (`doc.go`); every exported identifier has a doc comment.

## Python Conventions
- Python is used only for the Python plugin SDK (`libs/plugin/python`) and third-party process plugins that need its ecosystem; the server, libraries and first-party plugins stay Go. Python and uv are pinned in `mise.toml`, and every Python project is a member of the uv workspace of the root `pyproject.toml`, locked in `uv.lock`.
- Add dependencies with `uv add` in the project; they must install as wheels on every platform the plugin ships for (`--only-binary`), except pure-Python packages without wheels, which the project lists in `[tool.mavio] sdists`, and have GPL-3.0-compatible licenses.
- ruff formats and lints, pyright checks types in strict mode; asyncio throughout, with nothing blocking the event loop (CPU-bound work in a worker process or thread).
- Use the messages and connect-python stubs of `libs/proto/gen/python`; never hand-write them.

## Protobuf / Connect Conventions
- Contract sources live in `libs/proto/mavio/<domain>/v1/` and use `edition = "2023"`; the package name is `mavio.<domain>.v1`.
- Go code is generated with the Opaque API (`default_api_level=API_OPAQUE`, fields accessed through getters/setters) and **Connect v2** (`connectrpc.com/connect/v2`, unwrapped message signatures, `connect.NewServer` + `Register*ServiceHandler` + `connecthttp.Mount`).
- Every unary public server RPC and `mavio.cloud.v1` RPC must carry a `google.api.http` binding (`/v1/...`, `/v1/cloud/...`), enforced by `libs/proto/api_test.go`. The server exposes the REST surface under `/v1/` via **Vanguard** (`connectrpc.com/vanguard`) directly over the Connect v2 server using Protobuf's canonical `lowerCamelCase` JSON field names.
- After changing a `.proto`, run `pnpm nx run proto:generate` and **commit the generated `gen/` and `openapi/gen/` code**, and on macOS `pnpm nx run apple:generate` for the Swift messages; CI checks that generated code is up to date. Never edit files under `gen/` or `openapi/gen/` by hand.
- `buf lint` (STANDARD) and `buf breaking` (FILE) must pass. Published field numbers must never be reused; breaking changes go into a new `v2` package.
- Read-only RPCs are annotated with `option idempotency_level = NO_SIDE_EFFECTS;`.
- Validate requests with protovalidate annotations; rules apply only to set fields, so mark mandatory fields `(buf.validate.field).required = true`.
- Media byte streams (direct play, HLS, images) go over plain HTTP, not Connect.

## Storage Conventions (libs/store)
- The ent schema (`libs/store/internal/ent/schema`) is the **single source of truth** for the database schema. After changing it, run `pnpm nx run store:generate`, then `go run ./internal/cmd/migrategen -dialect sqlite -name <name>` and the same with `-dialect postgres` (needs Docker) in `libs/store`, and review both migrations. **Merged migration files must never be modified**; only append new migrations.
- ent handles CRUD, relationships and dynamic item queries; sqlc is used only for dialect-specific SQL such as the job queue, written once per dialect (total budget ≤ 30 queries).
- Use `Store.InTx` for multi-step writes; it binds ent and sqlc to one `*sql.Tx`.
- Every repository test must pass on both SQLite and PostgreSQL.
- Only the repository interfaces defined in `libs/core` are exposed upward; ent / sqlc types must not leak out of `libs/store`.

## Testing Conventions
- Prefer table-driven tests; failure messages use the `got = …, want = …` format.
- Unit tests do not touch the network or depend on a real ffmpeg or hardware; tests that need those are integration tests and call `t.Skip` with a reason when the prerequisites are missing.
- Test media is generated by `pnpm nx run fixtures:media` into `.fixtures/`; binary media files are never committed. Tests obtain fixtures with `fixtures.Require(t, name)`, which skips when a fixture is missing.
- Concurrency logic involving timeouts, timers or idle reaping is tested deterministically with `testing/synctest`.
- Benchmarks, when written, use `b.Loop()`; they are not part of CI.
- **Test cases and test data ported from Jellyfin** go under the corresponding library's `testdata/`, in subdirectories named by purpose (e.g. `testdata/nfo/`, `testdata/probe/`); **never create a directory named after Jellyfin**. They are generated by `tools/testport`, record their origin, and are never edited by hand; skip cases in the Go test by case ID with a reason — silently dropping cases is not allowed. See [docs/testing.md](docs/testing.md) §2 for the porting rules.

## Documentation
- Every document exists in English and Simplified Chinese with section-by-section correspondence: English is `<name>.md`, Chinese is `<name>.zh-CN.md` (e.g. `docs/architecture.md` and `docs/architecture.zh-CN.md`, `AGENTS.md` and `AGENTS.zh-CN.md`). The two files link to each other at the top.
- When changing either language version, update the other in the same commit.
- Documents describe only the approaches that were adopted; options that were evaluated and not adopted are not written into documents.

## Commits and PRs
- Use Conventional Commits with the Nx project name as scope: `feat(naming): parse absolute episode numbers`, `build(nx): …`, `docs: …`.
- Keep each commit to a single purpose; make sure `pnpm nx affected -t build test lint tidy-check` passes before committing.
- Snapshot tests (`snapshot`, `snapshot-record`) are turned off for now: no references are committed, and they are neither recorded nor compared before pushing, unless asked ([docs/clients.md](docs/clients.md) §6.8).
- Changes to the architecture, dependency direction or technology choices must update the relevant documents and this file (both language versions).
- Changes to the domain model in `libs/core` must update [docs/domain.md](docs/domain.md) (both language versions) in the same commit.

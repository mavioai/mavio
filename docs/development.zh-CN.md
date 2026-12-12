# Mavio 开发指南

> [English](development.md) | 简体中文

> 相关文档：[架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [路线图](roadmap.zh-CN.md) · [测试策略](testing.zh-CN.md) · [AGENTS.zh-CN.md](../AGENTS.zh-CN.md)

---

## 1. 工具链与环境

工具版本由 `mise.toml` 锁定：

| 工具 | 用途 |
| :--- | :--- |
| go | 服务端、库、插件 |
| node + pnpm | Nx、`protoc-gen-es`，以及后续的 TS 应用 |
| buf | Protobuf 的 lint、格式化、破坏性变更检查与代码生成 |
| protoc | 其内置的 Python 生成器，由 `buf generate` 为 `libs/proto/gen/python` 运行 |
| golangci-lint | Go 代码检查与格式检查 |
| sqlc | 生成 `libs/store` 中的方言专属查询代码 |
| protoc-gen-buffa、protoc-gen-buffa-packaging、protoc-gen-connect-rust | `libs/proto` 的 Rust 代码生成，取自其发布构建 |
| python + uv | Python 子进程插件（`plugins/pipecat`）与 Python SDK（`libs/plugin/python`），位于根目录 `pyproject.toml` 的 uv workspace 中；uv 也获取与它们一起打包的 python-build-standalone 构建 |
| java（Temurin）+ gradle | Android 各应用与 `libs/android` |
| jellyfin-ffmpeg | 媒体管线、测试媒体生成与集成测试（`PATH` 上的 `ffmpeg` / `ffprobe`） |
| rclone（mavioai/rclone） | rclone 远端上的媒体库及其集成测试（`PATH` 上的 `rclone`），取自 fork 的发布构建 |

```bash
mise install            # 安装锁定版本的工具链
pnpm install            # 安装 Nx
```

`pnpm nx` 在 `mise exec` 下运行 Nx（`package.json` 的 `nx` 脚本），因此无论 shell 是否激活了 mise，每个目标都使用锁定版本的工具，`PATH` 上的同名工具（如上游 rclone）不会被使用。在 Nx 之外运行的命令，如在模块中运行 `go test`，同样经由 `mise exec --` 运行，或在激活了 mise 的 shell 中运行。

Rust 由 `libs/client-rust/rust-toolchain.toml` 固定，rustup 在该目录首次运行 `cargo` 时安装它；只需安装 rustup 本身。

客户端的所有目标都在该工具链上构建，包括 tvOS 目标 `aarch64-apple-tvos` 与 `aarch64-apple-tvos-sim`，其标准库与其他目标一样由 rustup 安装（`rustup target add aarch64-apple-tvos`）。

迁移由 `libs/store/internal/cmd/migrategen` 生成，它以库的形式使用 Atlas，不需要 Atlas CLI。生成 PostgreSQL 迁移和运行 PostgreSQL 一致性测试需要 Docker。`libs/store/pgtest` 依次在 `DOCKER_HOST`、Docker CLI 当前上下文（`docker context use`）的引擎、Docker Desktop / OrbStack / Colima / Rancher Desktop / Podman 的常见 socket 中找到的第一个引擎上启动容器，无需额外配置。

需要某个修复而其发布版本尚未包含的 npm 包，用 `pnpm patch` / `pnpm patch-commit` 打补丁：补丁位于 `patches/`，列在 `pnpm-workspace.yaml` 的 `patchedDependencies` 下，由 `pnpm install` 应用。每个补丁只带上游已经做出的修复，一旦某个发布版本包含它就移除：升级该包，再删除补丁及其条目（`pnpm patch-remove`）。

| 补丁 | 修复 | 何时移除 |
| :--- | :--- | :--- |
| `hls.js@1.7.3.patch` | hls.js 重新附着到视频（`recoverMediaError`，如视频移入画中画窗口或网络变化时）后字幕停止：`SubtitleStreamController.onSubtitleFragProcessed` 按需取得轨道的已缓冲范围（`tracksBuffered[frag.level] ||= []`），与 hls.js 的 `master` 相同 | 1.7.3 之后第一个含该行的 hls.js 发布版本 |

---

## 2. Monorepo 与 Nx

### 2.1 为什么用 Nx
Go 是服务端主语言；未来还会加入以 TypeScript（Web UI）、Swift、Kotlin、Go（桌面应用）与 Rust（它们的共享核心）编写的[客户端](clients.zh-CN.md)，并使用由 `libs/proto` 生成的客户端代码。这是一个跨语言的 monorepo，需要统一的依赖图、受影响分析与任务缓存：
* Nx 对 Vite / React 有官方插件；Cargo、Gradle 与 `xcodebuild` 通过各自的目标运行；
* Go 项目由仓库内的本地 Nx 插件 `tools/nx-go` 推断：每个 `go.mod` 自动成为一个项目，并根据 `go.mod` 中的仓库内 `require` 生成依赖图；
* Cargo workspace 由本地 Nx 插件 `tools/nx-cargo` 推断：每个含 `[workspace]` 表的 `Cargo.toml` 成为一个项目，依赖其 `[workspace.metadata.nx]` 的 `implicitDependencies` 所列的项目（`libs/client-rust` 列出 `proto`，它包含后者生成的 Rust 代码）；
* Python 项目由本地 Nx 插件 `tools/nx-uv` 推断：uv workspace 的每个成员成为一个项目，依赖其 `pyproject.toml` 所需的 workspace 成员，以及提供其所导入生成的 Python 代码的 `proto`；
* 用 tags 表达边界：`type:app|lib|plugin`、`lang:go|ts|rust|python|swift|kotlin`、`scope:server|client|shared`。TS 侧由 `@nx/enforce-module-boundaries` 约束，Go 侧由 depguard 约束（§5）。

Nx 只做编排与缓存：每个 Go 模块仍然可以独立地 `go build` / `go test`。

### 2.2 推断出的目标
`tools/nx-go` 为每个 Go 项目生成以下目标（项目名 = 目录名）：

| 目标 | 命令 | 缓存 |
| :--- | :--- | :--- |
| `build` | `go build ./...`，`CGO_ENABLED=0` | 是 |
| `test` | `go test ./...` | 是 |
| `bench` | `go test -run=NONE -bench=. -benchmem ./...` | 否 |
| `lint` | `golangci-lint run --allow-parallel-runners ./...`（Nx 会并行运行多个项目） | 是 |
| `tidy-check` | `go mod tidy -diff`，`GOWORK=off` | 是 |
| `generate` | `buf generate`（仅限含 `buf.yaml` 的项目） | 否 |
| `buf-lint` | `buf lint && buf format --diff --exit-code`（仅限含 `buf.yaml` 的项目） | 是 |

需要覆盖默认目标时，在 `go.mod` 旁放一个 `project.json`；例如 `plugins/scraper-tmdb/project.json` 把构建改为 `wasip1` WASM 模块。

`tools/nx-cargo` 为每个 Cargo workspace 生成 `build`（`cargo build --locked --all-targets`）、`test`（`cargo test --locked`）、`bench`（`cargo bench --locked`，不缓存）与 `lint`（`cargo fmt --check` 与 `cargo clippy --locked --all-targets -- -D warnings`）。`libs/intent` 另有 `wasm`：把语法构建为 `wasm32-unknown-unknown`，并把模块复制到 `libs/intent/dist`（npm 包 `@mavio/intent`，由 `libs/client-ts` 的测试加载）与 `apps/server/internal/assistant/intent/dist`（由服务端嵌入）；两份都不提交入库，因此服务端的 `build` 以及 `libs/client-ts` 的 `test` 依赖它。

`package.json` 的脚本同样是目标：`libs/proto` 与 `libs/design` 有 `typecheck`（`tsc -p tsconfig.json`，TypeScript 7），`libs/design` 还有 `generate`（§4.4）。同时含 `go.mod` 与 `package.json` 的目录（如 `libs/design`）是一个项目，具有两者的目标。`libs/plugin` 也是如此：其 TypeScript SDK `@mavio/plugin` 有 `typecheck` 与 `test-ts`（Vitest），其 Go 的 `test` 依赖后者，因为名为 `test` 的脚本会取代推断出的目标。

`plugins/agent` 是由 Bun（`mise.toml` 锁定的版本）运行的 TypeScript 子进程插件：它有 `typecheck`、`test`（`bun test`）、`build`（`bun build --compile`：为本平台生成一个可执行文件，与其清单一起放在 `dist/plugin` 中，即服务端可以启动的插件目录；`bun scripts/build.ts linux/arm64 <目录>` 构建其他平台的，放入另一个目录）。可执行文件自带 Bun 运行时，因此服务端无需为它安装任何东西；Bun 原样运行 `node:http2`、`node:sqlite` 与 npm 包。其依赖与 Web UI 的一样来自 pnpm workspace；没有任何东西需要其安装脚本的包在 `pnpm-workspace.yaml` 的 `allowBuilds` 中被拒绝。

`tools/nx-uv` 为 uv workspace 的每个成员生成 `test`（`uv run --frozen pytest`）、`lint`（`ruff check`、`ruff format --check` 与 `pyright`）与 `tidy-check`（`uv lock --check`）；`plugins/pipecat` 另有 `build`，它在 `dist/plugin` 中为本平台组装插件目录——其清单、本地化文件、一个 python-build-standalone 的 CPython、由 `uv pip install --target` 按锁文件安装的依赖及其启动器——由 `tools/plugindist` 构建（`go run ./cmd/plugindist -python ../../plugins/pipecat [-platform linux/arm64] [-folder <目录>]`），也可为其他平台构建，因为 uv 能安装任何平台的 wheel（`--python-platform`，除项目在 `[tool.mavio] sdists` 中列出的无 wheel 纯 Python 包外，其余包均 `--only-binary`）；它为每个依赖都有 wheel 的平台打包，即 amd64 与 arm64 上的 Linux 和 arm64 上的 macOS，其他平台跳过（[架构 §12](architecture.zh-CN.md#12-分发)）。

`libs/client-rust/capi` 既是 Cargo workspace 的 crate，又是 Go 模块，即 C ABI 的 Go 绑定；作为位于 Cargo workspace 目录中的 Go 项目，它是 Nx 项目 `capi`，Nx 把其中的文件算作它自己的，因此 `client-rust` 的 Cargo 目标在输入中列出它的 Rust 源码（`libs/client-rust/project.json`）。其 `test` 在 `client-rust:build` 之后以 `CGO_ENABLED=0` 运行（与应用的构建方式一致），从 `target/debug` 加载该库；`generate` 为 `libs/client-rust/proto` 中 C ABI 的消息运行 `buf generate`，把 Go 写入 `gen/`、Rust 写入 `src/gen/`（均提交入库），`buf-lint` 检查这些消息。

`libs/client-ts` 与 `apps/web` 同样有 `typecheck`，`libs/client-ts` 有 `test`（Vitest），`apps/web` 有 `build`（Vite），它把 Web UI 写入 `apps/server/internal/webui/dist`。服务端的 `build` 与 `dist` 依赖它（`apps/server/project.json`），使二进制内嵌该 UI；直接 `go build` 则内嵌该目录现有的内容，目录中只有 `.gitkeep` 时，服务端提供一个说明未随 UI 构建的页面。`apps/web` 还有 `snapshot` 与 `snapshot-record`（`snapshots/run.sh`）：用 Docker 启动 Playwright 的容器镜像，针对其中的浏览器运行快照测试，与参考图比对或录制参考图。`apps/web` 有 `storybook`，在 18006 端口提供组件的 Storybook，随 story 的改动更新；还有 `build-storybook`，把它构建到 `dist/storybook/web`；两者都不在 CI 中运行。`libs/design` 有 `gallery`，把各客户端的参考图汇集到 `dist/snapshots/gallery`（[客户端 §6.8](clients.zh-CN.md#68-组件画廊与视觉评审)）。开发时 UI 与服务端分开运行：`pnpm --filter @mavio/web dev` 用 Vite 提供 UI，就地热更新改动，并把其 API 调用发往 `MAVIO_SERVER` 处的服务端，默认是 8686 端口上的服务端，例如 `MAVIO_SERVER=http://127.0.0.1:8688 pnpm --filter @mavio/web dev`。`VITE_MAVIO_DEV_URL`（mavio.dev API 的基础 URL）使它成为 mavio.dev 的应用（app.mavio.dev），只登录 Mavio 账户。`pnpm --filter @mavio/web deploy`（`cf deploy --mode app`）以 Vite 的 `app` 模式构建它（其 `.env.app` 把 `VITE_MAVIO_DEV_URL` 设为 `https://mavio.dev/api`），输出到 `.cloudflare/output` 而非服务端的目录，并部署为 `apps/web/cloudflare.config.ts` 中的 Worker：在 app.mavio.dev 提供静态资源，路由回退到 `index.html`；只有该模式加入 Cloudflare 的 Vite 插件。要从网络中的其他设备访问它（其浏览器只在安全上下文中登录），`DEV_TLS_CERT` 与 `DEV_TLS_KEY`（为本机地址签发、那些设备信任的 PEM 证书与密钥，例如由 mkcert 生成）让它在所有网络接口上以 HTTPS 提供服务；它随后经其服务器登录，服务器的 `--mavio-dev-url` 是以同样方式在网络上提供的 mavio.dev（[mavio.dev §2](mavio-dev.zh-CN.md)）。在桌面会话之外运行时，服务端使用 `--open-browser=false`，使新服务器不在浏览器中打开其设置页。

原生应用在 mavio.dev 登录 Mavio 账户；开发时改在 18174 端口上的网站登录：Apple 应用的 Debug 配置把 `MAVIO_DEV_API` 设为 `http://localhost:18174/api`，`desktop:app` 运行桌面应用时把 `MAVIO_DEV_URL` 设为同一地址，Android 应用则从 Gradle 属性 `mavio.devApi` 读取。原生应用的共享核心只信任 Mozilla 根证书。`MAVIO_EXTRA_CA_CERTS` 指向一个含更多证书颁发机构的 PEM 文件，如同 Node.js 的 `NODE_EXTRA_CA_CERTS`，使其信任以 mkcert 证书在网络上提供的 mavio.dev（`$(mkcert -CAROOT)/rootCA.pem`）；iOS 模拟器在 `xcrun simctl launch` 时以 `SIMCTL_CHILD_MAVIO_EXTRA_CA_CERTS` 将其传给应用；真机上 iPhone 与 iPad 应用的调试版本以及 Android 应用的调试版本则从其文件中的 `dev-ca.pem` 读取，以 `xcrun devicectl device copy to --domain-type appDataContainer --domain-identifier dev.mavio.app --destination Documents/dev-ca.pem` 放入，或以 `adb push` 推到 `/data/local/tmp` 后由 `adb shell run-as dev.mavio.app` 复制进去。网络上的设备在网络上提供的网站（18175 端口，其 `DEV_ORIGIN` 为本机地址）登录：应用以该地址构建（在 `xcodebuild` 命令行上给出 `MAVIO_DEV_API=https://<地址>:18175/api`，Gradle 则用 `-Pmavio.devApi=https://<地址>:18175/api`），服务器也以同一个 `--mavio-dev-url` 运行，因为服务器只接受其 mavio.dev 签发的登录断言，而断言写明签发它的地址；于是每台设备，包括开发机的浏览器，都使用这一个地址。

`apps/website`（Nx 名称 `website`，即 mavio.dev）有 `typecheck`、`build`（`cf build`，即 Cloudflare 的命令行，运行带 Cloudflare 插件的 Vite，把 Worker 构建到 `.cloudflare/output`）和 `test`（Vitest，针对进程内的 PostgreSQL 即 PGlite，Connect 服务与 better-auth 位于 Worker 自己的请求处理器之后）；`generate-auth-schema` 和 `generate-migration` 重新生成其模式和迁移（[mavio.dev §2](mavio-dev.zh-CN.md#2-网站与-apiappswebsite)）。其文档（mavio.dev/docs）的页面是 `apps/website/content/docs` 中的 MDX，每种语言一个文件。

Apple 各项目需要 Xcode，只在 macOS 上构建；它们带有标签 `platform:apple`，Linux 与 Windows 的 CI 任务将其排除。`libs/apple` 有 `core`，运行 `scripts/build-core.sh`：以 feature `dovi`（libdovi，AetherEngine 的 fork 调用其 C API）为每个 Apple 目标构建 `mavio-uniffi`，把每个共享库包装为动态 framework，写出 `build/MavioCoreFFI.xcframework`，以及 UniFFI 生成的 Swift API（`build/MavioCore`）；采用 framework 而非静态库，是因为应用中其他 Rust 代码的静态库会各自带有 Rust 标准库，其符号会冲突。其 `ass` 目标从 mavio-deps（见下文）获取 libass 到 `build/Libass.xcframework`：包含 FreeType、FriBidi 与 HarfBuzz 的 libass，每个平台一个静态库，macOS 的为通用二进制。其 `generate` 运行 `scripts/gen-proto.sh`：用包所依赖的 swift-protobuf 构建 protoc-gen-swift，使消息与其运行时一致，并把 `libs/proto` 的 Swift 消息生成到 `gen/MavioProto`，提交入库、不手工编辑，由 CI 的 Apple 任务检查是否最新。其 `build` 在 `core` 与 `ass` 之后运行 `swift build`，`test` 在 `build` 之后运行 `swift test`，复用其 `.build`，`lint` 以仓库的 `.swift-format` 运行 `swift format lint --strict`；`snapshot` 运行 `scripts/snapshot.sh`，即在最新 iOS 版本的 iPhone 模拟器上运行快照测试，`snapshot-record` 录制其参考图。`apps/ios`、`apps/tvos` 与 `apps/macos` 有 `build`（不签名的 `xcodebuild`，iPhone 与 Apple TV 面向模拟器，iPhone 应用以临时签名构建，使模拟器的钥匙串保存其机密；只构建 arm64，与 AetherEngine 的模拟器库一致）、`lint`，以及 `generate`：它用 `libs/apple/scripts/gen-project.py` 写出应用的 `Mavio.xcodeproj`，该工程提交入库、不手工编辑，其源码是同步文件夹 `Mavio/`，添加文件无须改动工程。

Android 各项目需要 Android SDK（通过 `ANDROID_HOME` 找到），运行 `mise.toml` 锁定的 Gradle 与 JDK；每个 Gradle 构建的 `gradle/wrapper/gradle-wrapper.properties` 为 Android Studio 指明同一 Gradle 版本，不带 wrapper 脚本。它们带有标签 `platform:android`。`libs/android`（Nx 名称 `android-lib`）是由模块 `core`、`player`、`ui` 与 `admin` 组成的 Gradle 构建，带有一份版本目录（`gradle/libs.versions.toml`），各应用的 settings 也读取它；其 `core` 目标运行 `scripts/build-core.sh`：用锁定的 NDK（缺失时以 `sdkmanager` 安装）为 `arm64-v8a`、`armeabi-v7a` 与 `x86_64` 构建 `mavio-uniffi`，把各个库、UniFFI 生成的 Kotlin API，以及为本机构建、由单元测试通过 JNA 加载的核心写入 `core/build/rust`。其 `mpv` 目标从 mavio-deps（见下文）获取 libmpv 到 `player/build/mpv`：以 mpv-android 的构建脚本为同样的 ABI 构建的 libmpv、FFmpeg、其依赖库与 mpv-android 的 JNI 层，以及 mpv-android 访问该 JNI 层的 Kotlin API。其 `ffmpeg` 目标从 mavio-deps（见下文）获取 Media3 的 FFmpeg 解码扩展到 `player/build/ffmpeg`：各 ABI 的 `libffmpegJNI.so`（扩展的 JNI 层，与按 LGPL 构建的 FFmpeg 音频解码器链接），以及其音频渲染器的 Java 源码；它针对一个 Media3 版本构建，版本目录指定其他版本时 `player` 的构建失败。其 `build`、`test` 与 `lint` 运行 `assembleDebug`、`testDebugUnitTest` 与 `lintDebug`；`snapshot` 把 `ui` 的快照与参考图比对（`verifyRoborazziDebug`），`snapshot-record` 录制参考图。`apps/android` 与 `apps/android-tv` 是引入 `libs/android` 的 Gradle 构建，按坐标（`dev.mavio.android:core`）依赖其模块；它们有 `build` 与 `lint`，以及 CI 也运行的 `release`（`assembleRelease`）：以 R8 缩减的发布构建，`core`（JNA 与核心的 UniFFI API、protobuf-lite 消息）与 `player`（libmpv 与 FFmpeg 扩展的 JNI 类）的保留规则在各自的 `consumer-rules.pro` 中；它以 Gradle 属性 `mavio.signing.storeFile`、`.storePassword`、`.keyAlias` 与 `.keyPassword` 指定的密钥签名，未指定时以调试密钥签名，从而能覆盖设备上的调试构建安装并保留其数据。每个应用的 `baselineprofile` 模块生成其启动与首页的基准配置文件（baseline profile），写入 `src/release/generated/baselineProfiles` 并提交，由 profileinstaller 安装：以 `ANDROID_SERIAL` 指定一台已连接、API 33 及以上或已 root、且应用已登录服务器的设备，运行 `gradle :generateReleaseBaselineProfile`；`gradle :baselineprofile:connectedBenchmarkReleaseAndroidTest` 测量未编译与带配置文件时的冷启动。手机的配置文件在手机上生成，电视的在 Android TV 模拟器上生成。各应用的构建共享该 included build，因此 Gradle 目标逐个运行。

客户端中构建耗时的原生库从 [mavio-deps](https://github.com/mavioai/mavio-deps) 预构建获取：它按锁定的版本从源码构建这些库，每个库以 tag `<library>-<version>-<revision>` 发布，附带二进制、其源码、manifest 与校验和。`tools/deps/deps.txt` 锁定每个库的 tag 及其二进制资产的 SHA-256；上述目标运行的 `tools/deps/fetch.sh <library>` 把资产下载到 `dist/deps`，摘要不符时失败，然后解压；已按锁定版本解压的库保持不动。CI 把 `dist/deps` 存入缓存，以 `deps.txt` 为键，使其运行对每个锁定版本只下载一次。升级一个库，就是在 mavio-deps 发布新版本，并在此更新锁定。

`libs/apple` 与 `libs/android` 的 `core` 目标对每个工具链只运行一次 Cargo 构建，覆盖其全部目标，使各目标并行编译，使用 `release` profile；设置 `MAVIO_CORE_PROFILE=dev` 则不做优化地构建，耗时只是其一小部分，CI 即如此。macOS 的核心与应用是通用二进制，包含 `arm64` 与 `x86_64`；设置 `MAVIO_MACOS_ARCHS=arm64` 则它们都只为 Apple 芯片构建，CI 即如此。Apple 平台的核心覆盖 iOS、iOS 模拟器、tvOS、tvOS 模拟器与 macOS；`MAVIO_APPLE_PLATFORMS` 列出要构建的平台，取值为 `ios`、`ios-sim`、`tvos`、`tvos-sim` 与 `macos`，CI 的每个 apple 任务只构建其构建与测试所运行的平台，即 `macos`、`ios-sim` 或 `tvos-sim`。

### 2.3 常用命令
```bash
pnpm nx run-many -t build test lint tidy-check     # 全量检查
pnpm nx affected -t build test lint tidy-check     # 仅检查受影响项目
pnpm nx run proto:generate                         # 重新生成 libs/proto/gen
pnpm nx run proto:buf-lint                         # buf lint + format 检查
pnpm nx run <project>:bench                        # 运行某个项目的基准测试
pnpm nx show projects                              # 列出项目
pnpm nx graph                                      # 查看项目依赖图
```

`go test ./...` 不会跨模块执行；跨模块运行请使用 `nx run-many` / `nx affected`。


### 2.4 本地开发端口
开发时运行的一切都在 18xxx 段监听各自固定的端口，每次相同（`strictPort`：端口被占用时报错而不换端口），既不会漂移，也不会和其他项目的常用端口冲突。服务端发布时的端口 8686、HTTPS 的 8920 与发现的 7359/udp 仍是发布版服务端的端口；开发时发现也保持 7359，因为客户端在该端口上询问。

| 端口 | 用途 | 启动方式 |
| :--- | :--- | :--- |
| 18686 | 开发服务端（`--addr :18686`，主目录 `.dev/server`，检出的插件目录；`-- --dev-library ../../.fixtures/dev-library` 加入示例媒体库） | `pnpm nx run server:dev` |
| 18173 | 网页端的 Vite，除非设置了 `MAVIO_SERVER`，否则把 API 代理到 18686 | `pnpm --filter @mavio/web dev` |
| 18006 | 网页端的 Storybook | `pnpm nx run web:storybook` |
| 18790 | 网页端快照测试的 Playwright 浏览器服务 | `pnpm nx run web:snapshot` |
| 18174 | mavio.dev（`apps/website`），即其开发时的 `BASE_URL`；网络上的 HTTPS 地址用 18175 | `pnpm --filter @mavio/website dev` |
| 15432 | mavio.dev 的数据库 `mavio_dev`，位于 Compose 部署的 PostgreSQL 中 | 在 `deploy/compose` 中 `docker compose up -d`，并加入 `compose.mavio-dev.yaml` |
| 18443 | Compose 部署的服务端的 HTTPS 地址，使用 mavio.dev 的本机地址证书，供局域网上的浏览器访问（`https://<address>:18443`） | 在 `deploy/compose` 中 `docker compose up -d`，并加入 `compose.mavio-dev.yaml` |

改动在 Compose 部署（`deploy/compose`，[架构 §12](architecture.zh-CN.md#12-分发)）上试，而不是在它旁边再跑一个开发服务端，后者会再启动一套插件的容器依赖。只改网页时，用把请求代理到该部署的 Vite 试：`MAVIO_SERVER=http://localhost:8686 pnpm --filter @mavio/web dev`。改服务端时不必构建镜像：`pnpm nx run server:compose` 先构建服务端内嵌的网页与助手语法，再以 `CGO_ENABLED=0` 为 Docker 引擎的 Linux 与架构构建服务端到 `deploy/compose/bin/mavio`（被 Git 忽略），然后在部署的 `COMPOSE_FILE` 中加入 `compose.server-dev.yaml` 重建服务端容器，该文件把这个二进制挂载到镜像里的服务端之上；之后普通的 `docker compose up -d` 回到镜像里的服务端。设置 `MAVIO_RCLONE_SRC` 为 mavioai/rclone 的检出目录时，它还把该 rclone 构建到 `deploy/compose/bin/rclone`，标记为服务端所要求的版本（`rclone.Version`），并用 `compose.rclone-dev.yaml` 挂载到镜像里的 rclone 之上，使 fork 的改动在发布之前就能试。插件仍是镜像里的。部署尚未执行过其迁移的服务端会立即迁移数据库，所以先备份数据库（`docker compose exec postgres pg_dump`）。改插件、Dockerfile 或镜像捆绑的内容时，构建镜像来试：`docker compose build mavio && docker compose up -d`。

---

## 3. Go 模块

### 3.1 约定
* 每个 Go 库、应用、插件各有自己的 `go.mod`；模块路径为 `github.com/mavioai/mavio/<dir>`，例如 `github.com/mavioai/mavio/libs/media`。`go` 指令统一为 `1.27.3`。
* 仓库内模块之间的依赖同时写在 `go.work` 和各自 `go.mod` 的 `require` + 相对路径 `replace` 中：`go.work` 服务于 gopls 和跨模块开发，`replace` 保证 `GOWORK=off` 时 `go mod tidy` 和构建也能工作（`go mod tidy` 不读取 `go.work`）。`tidy-check` 目标据此校验每个模块的 `go.mod`。
* 二进制工具由 mise 锁定版本；代码生成插件（`protoc-gen-go`、`protoc-gen-connect-go`，以及后续的 `sqlc`、`ent`）通过所在模块 go.mod 的 `tool` 指令锁定版本。
* 若后续发现某些模块总是同步修改，应合并模块，避免过度拆分。

### 3.2 新增模块
1. 创建目录，运行 `go mod init github.com/mavioai/mavio/<dir>`。
2. 把 `go` 指令改为 `1.27.3`。
3. 把目录加入 `go.work` 的 `use`。
4. 添加带包注释的 `doc.go`。

Nx 会自动识别新模块，无需 `project.json`。

### 3.3 新增仓库内依赖
```bash
go mod edit -require=github.com/mavioai/mavio/libs/core@v0.0.0 -replace=github.com/mavioai/mavio/libs/core=../core
GOWORK=off go mod tidy
```
新的依赖必须符合[架构 §3.2](architecture.zh-CN.md#32-依赖方向) 的依赖方向；违反时会被 depguard 拦截（§5）。

---

## 4. 代码生成

### 4.1 Protobuf 与 Connect
* 契约源文件在 `libs/proto/mavio/<domain>/v1/`，使用 `edition = "2023"`；包名为 `mavio.<domain>.v1`。
* `buf generate`（配置见 `libs/proto/buf.gen.yaml`）以 `default_api_level=API_OPAQUE` 运行 `protoc-gen-go`（通过 Getter/Setter 访问字段），以 `simple` 运行 `protoc-gen-connect-go`（handler 直接收发消息）。managed 模式把 `go_package` 设置在 `github.com/mavioai/mavio/libs/proto/gen/go` 之下。
* 同一次运行还生成 `libs/proto/openapi/gen/mavio.openapi.json`，即服务端所提供服务的 OpenAPI 文档，由 `protoc-gen-connect-openapi` 合并 `openapi/base.yaml`（说明、Bearer 认证、普通 HTTP 媒体路由）。它通过 `go run` 以 `buf.gen.yaml` 中固定的版本运行，使其依赖不进入第三方插件所导入的 go.mod；`openapi` 包嵌入该文档，文档与 `gen/` 一样提交。
* 同一次运行还用 `protoc-gen-es` 把 TypeScript 生成到 `gen/ts`（protobuf-es 消息，以及 connect-es 使用的服务描述；`libs/proto` 同时是导出它们的 npm 包 `@mavio/proto`），用 `protoc-gen-buffa`（消息，在 `gen/rust/proto`）与 `protoc-gen-connect-rust`（客户端，在 `gen/rust/connect`）把 Rust 生成到 `gen/rust`，每棵树的 `mod.rs` 由 `protoc-gen-buffa-packaging` 生成。`libs/client-rust` 的 crate `mavio-api` 包含这两棵 Rust 树。
* 同一次运行还用 protoc 内置的 `python` 与 `pyi` 生成器（protoc 由 mise 固定在 `mavio-proto` 所需 protobuf 运行时的版本）以及 `protoc-gen-connect-python`（由 `uv run` 从 `mavio-proto` 的开发依赖组运行，版本与其 connect-python 一致）把 Python 生成到 `gen/python`，即 uv workspace 的包 `mavio-proto`，由 Python SDK 与插件导入。
* 修改 `.proto` 后运行 `pnpm nx run proto:generate`，并**提交生成的 `gen/` 代码**。不要手动编辑 `gen/` 下的文件。
* `buf lint` 使用 STANDARD 规则，`buf breaking` 使用 FILE 规则。已发布的字段编号不得复用；破坏性变更放入新的 `v2` 包。
* 只读 RPC 标注 `option idempotency_level = NO_SIDE_EFFECTS;`。
* 请求校验使用 protovalidate 注解（`buf.validate`）。edition 2023 下每个字段都跟踪是否设置，规则只对已设置的字段生效，因此**必填字段必须标注 `(buf.validate.field).required = true`**。`libs/proto/validate_test.go` 检查这些规则。

### 4.2 数据库 Schema 与查询
流水线见[架构 §5.2](architecture.zh-CN.md#52-生成流水线)。修改 `libs/store/internal/ent/schema` 中的 ent schema 之后：

```bash
pnpm nx run store:generate                                   # 生成 ent 客户端与 sqlc 代码
# 在 libs/store 下
go run ./internal/cmd/migrategen -dialect sqlite -name <名称>
go run ./internal/cmd/migrategen -dialect postgres -name <名称>  # 会启动 PostgreSQL 容器，需要 Docker
```

审核两份迁移，并与 schema 修改一起提交。已合并的迁移文件不得修改，只能追加新迁移。方言专属查询放在 `libs/store/queries/<dialect>/` 中，由 `sqlc`（版本锁定在 `mise.toml`）在 `store:generate` 中生成。

### 4.3 插件
插件用 `guest.Handle` 注册 Connect handler，并在构建时选择运行时（见[架构 §7.4](architecture.zh-CN.md#74-插件-sdk-结构)）：

```bash
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin.wasm .   # WASM 运行时
go build -o plugin .                                                     # 子进程运行时
```

Python 子进程插件使用 Python SDK（`mavio-plugin`），由其 `build` 目标构建（§2.2）。

插件目录包含 `manifest.json`、`plugin.wasm` 或 `plugin`（Windows 上为 `plugin.exe`；Python 插件则为其启动器，旁边是在 `site-packages` 中包含其依赖的 `python/`），以及可选的 `locales/<BCP 47 标签>.json`，即以英文为键的清单与列表来源字符串译文（[架构 §7.5](architecture.zh-CN.md#75-服务端中的插件)）。

### 4.4 设计系统
`pnpm nx run design:generate` 运行 `libs/design/build/build.js`，把设计系统（[客户端 §6](clients.zh-CN.md#6-设计系统)）的源文件编译到 `libs/design/gen`：

| 源文件 | 内容 |
| :--- | :--- |
| `tokens/*.json` | DTCG 格式的设计 tokens，由 Style Dictionary 解析；每个主题（`color.dark`、`color.light`）、字号体系（`typography.default`、`typography.tv`）与设备形态（`layout.*`）各一个文件 |
| `icons/icons.json` | 语义图标名到 Phosphor 名称的映射；Regular 与 Fill 两种 SVG 取自固定版本的 `@phosphor-icons/core`，复制到 `icons/svg` |
| `strings/<locale>.json` | ICU MessageFormat 字符串，带说明及其限定的平台；英文（`en.json`）为源语言 |

| 输出 | 用于 |
| :--- | :--- |
| `gen/ts` | Web UI：`tokens.ts`、`tokens.css`（CSS 自定义属性，浅色主题位于 `prefers-color-scheme` 下）、`icons.ts`（路径数据）、`strings.ts`；由 npm 包 `@mavio/design` 导出 |
| `gen/swift` | Apple 平台：`MavioTokens.swift`（SwiftUI）、`Icons.xcassets`、`Localizable.xcstrings` |
| `gen/kotlin` | Android：`dev/mavio/design/MavioTokens.kt`（Compose）、`res/drawable`（矢量图）、`res/values*/strings.xml` |
| `gen/go` | 桌面应用：Go 包 `design`（模块 `github.com/mavioai/mavio/libs/design`），含 tokens、图标路径数据、字符串及其格式化函数 |

* 任一主题中有文字与背景组合低于 WCAG AA 对比度（4.5:1）、某条消息的复数缺少其语言的 CLDR 类别、或某条译文的参数与源语言不同时，生成器报错。
* 消息限于每个平台的格式都能表达的 ICU 子集：文本、`{arg}`，以及覆盖整条消息、各形式只含计数（`#`）与文本的一个复数。
* `gen/` 与其源文件一起提交，不得手工修改。

---

## 5. 代码质量

Python 遵循根目录 `pyproject.toml` 中 ruff 与 pyright 的设置：Python 3.14（所有依赖在每个平台上都有其 wheel 的最新版本），ruff 的格式化器及其 `E`、`F`、`I`、`B`、`UP`、`ASYNC` 与 `RUF` 规则，strict 模式的 pyright，全程使用 asyncio 且不在事件循环上做阻塞调用，使用 `libs/proto/gen/python` 的消息与存根，而非手写的。

`.golangci.yml`（golangci-lint v2）作用于所有 Go 模块：
* **检查器**：`standard` 集合，外加 `depguard`、`errorlint`、`misspell`、`nolintlint`、`unconvert`、`usestdlibvars`；生成代码不参与检查。
* **格式化**：`gofumpt` 与 `goimports`，`github.com/mavioai/mavio` 的导入单独分组。
* **depguard**：把[架构 §3.2](architecture.zh-CN.md#32-依赖方向) 的依赖方向写成规则（`core` 只依赖标准库、纯函数库只依赖 `core`、插件 SDK 只依赖 `libs/proto`、任何 lib 都不导入 `apps/*` 或 `plugins/*` 等）。调整依赖方向时，先修改架构文档，再修改规则。

### 5.1 跨平台路径

服务端运行于 Linux、macOS 与 Windows，CI 在三者上都运行测试（§6），因此只在 `/` 作分隔符时才成立的路径处理只会在 Windows 上失败。规则如下：
* **记录的路径用 `/` 分隔。** 库文件夹、条目与媒体源的路径、`ExternalPath`、图片路径以及服务端记录或比较的其他一切，本地路径以 `filepath.ToSlash(filepath.Clean(p))` 的形式保存，远程路径（`core.RemoteScheme`）原样保存。处理它们用 `path`，不用 `path/filepath`。存储（`core.Storage`、`fs.FS`）中的名称按 `io/fs` 的要求，是以 `/` 分隔的相对名称。
* **只在操作系统的边界转换。** 来自操作系统的路径（`t.TempDir`、`os.Executable`、`filepath.WalkDir`、配置文件、命令行参数）在记录或比较之前经过 `filepath.ToSlash`；记录的路径在传给需要原生形式的 API（如 `os.OpenRoot`、子进程的参数）之前经过 `filepath.FromSlash`。在 Windows 上 `os` 的函数同样接受 `/`。
* **用 core 的辅助函数关联路径。** `core.StorageName` 求文件在库文件夹中的名称，`/` 与 `\` 视为相同；`core.StoragePath` 由名称还原记录的路径。判断绝对路径用 `filepath.IsAbs`（或 `core` 对 Windows 路径的判断），因为 `path.IsAbs("C:/x")` 为假。
* **不要把记录的路径与 `filepath.Join` 的结果比较**：在 Windows 上二者的分隔符不同。只比较记录的形式。
* **测试像扫描器一样记录路径**：`root := filepath.ToSlash(t.TempDir())`，其下的路径用 `path.Join` 拼接。把 `filepath.Join(t.TempDir(), …)` 存为条目或媒体源路径的测试，在 Linux 与 macOS 上通过，在 Windows 上失败。
* **不要靠把文件夹设为只读来让写入失败**：Windows 忽略文件夹的权限位。需要写入失败的测试，在必须创建文件夹的位置放一个文件，这在所有平台上都会失败。

---

## 6. 持续集成

`.github/workflows/ci.yml` 在推送到 `main` 和提交 PR 时运行，也可在 Actions 页面手动运行。**plan** 找出改动影响的范围后，所有任务同时开始，改动未影响其项目的任务被跳过；对 `.github` 或 `mise.toml` 的改动影响所有项目，手动运行同样如此：
* **plan**（Linux）：列出受影响的 Apple 与 Android 项目，并判断服务端或构成它的库是否受影响。
* **check**（Linux）：`nx affected -t buf-lint lint tidy-check typecheck build test`；重新生成代码，有任何差异即失败；PR 上对照目标分支运行 `buf breaking`。
* **test**：在 linux arm64、macOS、Windows 上运行 `nx run-many -t typecheck test build`；PR 上改为运行 `nx affected`。
* **apple**（macOS 与 Xcode 27，即 runner 的 `xcode-27` 镜像，因为 `Package.resolved` 文件以 Xcode 27 生成），每个平台一个任务，使各自的构建不争用同一 runner 的 CPU：**Apple (macOS)** 负责 `libs/apple` 与 `apps/macos`，**Apple (iOS)** 负责 `apps/ios`，**Apple (tvOS)** 负责 `apps/tvos`，各自在 **plan** 发现其任一项目受影响时运行。每个任务对其受影响的项目运行 `nx run-many -t lint build test`，核心以 `dev` profile 只为其平台构建，生成的 Xcode 工程与 `generate` 写出的不一致时失败。
* **android**（Linux），在 **plan** 发现 Android 项目受影响时运行：对这些项目运行 `nx run-many -t lint build test`，核心以 `dev` profile 构建。
* **media**（Linux、macOS），在服务端受影响时运行：安装 jellyfin-ffmpeg 与 rclone，生成测试媒体，不使用 Nx 缓存运行 `media`、`streaming`、`rclone` 与 `server` 的测试，使 ffmpeg 与 rclone 的集成测试与冒烟测试在 runner 的硬件上执行。
* **dist**（Linux），在服务端受影响时运行：`nx run server:dist`，确保服务端能交叉编译到所有受支持的平台，并与锁定版本的 rclone 一起打包；各平台并行构建，每次两个（`MAVIO_DIST_JOBS`），因为更多平台同时从头构建会耗尽 runner 的内存。
* **image**（Linux），在服务端受影响时运行：为 linux/amd64 与 linux/arm64 构建容器镜像（不推送），再运行 amd64 镜像直到健康检查通过，并用它运行 Compose 部署（`deploy/compose/ci/smoke.sh`）；`deploy` 下的改动也会触发它。

`.github/workflows/snapshots.yml` 运行各客户端的快照测试（[客户端](clients.zh-CN.md) §6.8），由人在 Actions 页面手动触发（`workflow_dispatch`），而不是每次推送都运行；快照测试暂时关闭、不提交参考图期间，不运行它：**Web**（linux arm64，因为参考图在 Apple silicon 上录制）运行 `nx run web:snapshot`，然后运行 `design:gallery`，上传画廊与比对结果；**iOS**（`xcode-27` 镜像，因为参考图以 Xcode 27 生成）以 `dev` profile 为 iOS 模拟器构建的核心，在模拟器上运行 `apple:snapshot`，并上传不一致的快照；**Android**（Linux）运行 `android-lib:snapshot`，并上传不一致快照的图片。其任务恢复 **ci.yml** 的缓存，不保存缓存。

CI 中的工具链同样来自 `mise.toml`（`jdx/mise-action`）；**media** 以外的任务不安装 jellyfin-ffmpeg 与 rclone，**android** 以外的任务不安装 Java 与 Gradle（`MISE_DISABLE_TOOLS`）。Rust 来自 `rust-toolchain.toml`，由 runner 上的 rustup 安装；**check**、**test**、**apple** 与 **android** 缓存 Cargo 的构建（`Swatinem/rust-cache`），**apple** 与 **android** 以其核心的 profile 作为缓存键的一部分，**apple** 还加上其平台。**apple** 缓存 SwiftPM 与 `xcodebuild` 共用的 Swift 包克隆（`~/Library/Caches/org.swift.swiftpm`），以 `Package.resolved` 文件作为缓存键；**android** 缓存 Gradle 的用户目录，包括其依赖与构建缓存（`gradle/actions/setup-gradle`）。**check**、**test**、**media** 与 **dist** 缓存 Go 的构建与模块，**check** 另缓存 golangci-lint 的结果（`.github/actions/go-cache`）：缓存只在推送到 `main` 时保存，PR 恢复其中最新的一份。**media** 以 `-count=1` 运行 Go 的测试，避免重放缓存的测试结果。缓存只在推送到 `main` 时保存；这类推送的任务结束后，**caches** 删除 `main` 上已被更新缓存取代的缓存，即为较早提交或较早工具链保存的缓存；`.github/workflows/pr-caches.yml` 在 PR 关闭后删除其缓存。

---

## 7. 发布与版本

`libs/proto` 与 `libs/plugin` 会被第三方插件引用，使用带路径前缀的 tag 独立发布（如 `libs/proto/v0.1.0`、`libs/plugin/v0.1.0`）。它们的 `replace` 对使用方不生效，因此：
1. 先发布 `libs/proto`。
2. 把 `libs/plugin` 的 `require` 更新到该版本，再发布 `libs/plugin`。

其余模块只在仓库内使用，不承诺对外 API 稳定。

服务端的发布二进制用 `VERSION=v0.1.0 pnpm nx run server:dist` 构建；镜像在仓库根目录用 `docker buildx build -f apps/server/Dockerfile --build-arg VERSION=v0.1.0 --platform linux/amd64,linux/arm64 .` 构建。Dockerfile 锁定与 `mise.toml` 相同的 jellyfin-ffmpeg 版本，并记录其两个 Linux 便携版的 SHA-256 摘要；升级 jellyfin-ffmpeg 时需同时修改这两个文件，两处锁定不一致时一个测试（`apps/server/internal/buildinfo`）会失败。镜像在 `/usr/local/bin/rclone` 内置 `mise.toml` 锁定的 mavioai/rclone 发布版本的 Linux 构建，并按相同的 SHA-256 摘要校验，同一测试比对两处锁定。fork 的发布版本是其 `mavio` 分支上的标签 `v<rclone 版本>-mavio`，该分支在 rclone 发布版本之上只有一个提交；推送标签会运行 fork 的 `mavio release` 工作流，它不启用 cgo，为 Linux、macOS 与 Windows 的 amd64 和 arm64 交叉编译 rclone，并把 zip 与 `SHA256SUMS.txt` 附加到该标签的发布中。升级时需同时修改两个文件中的版本与摘要。镜像还会构建 DLNA、索引器、下载客户端、字幕与智能体插件，并将它们放在插件种子目录 `/usr/lib/mavio/plugins` 中；智能体插件用 `mise.toml` 锁定的 Bun 版本编译，同一测试比较二者。

发布一个版本即向 `main` 的提交推送其标签 `v<x.y.z>`（预发布版本为 `v<x.y.z>-<预发布>`）：Release 工作流（`.github/workflows/release.yml`）以该版本构建 `server:dist`，把其压缩包与 `SHA256SUMS.txt` 发布为该标签的 GitHub 发布版本，并把 linux/amd64 与 linux/arm64 的镜像推送到 `ghcr.io/mavioai/mavio`，标签为去掉 `v` 的版本，非预发布版本另加 `latest`。

客户端的版本与服务端一致：构建时设置了 `MAVIO_VERSION`（`v0.1.0` 或 `0.1.0`）即为该发布版本，否则为 `0.0.0-` 加构建时所在提交的前 12 个字符，再否则为 `dev`。核心的 `build.rs` 设置核心的版本（`mavio_core::VERSION`），应用在自己的版本旁显示它；Android 应用的构建以同样方式设置其 `versionName`，`versionCode` 则由发布版本的 x.y.z 计算为 x×10000 + y×100 + z，否则为提交数。Apple 应用与 Top Shelf 扩展在其 Xcode 工程的 Version 构建阶段（`libs/apple/scripts/version.sh`）以同样方式处理：把构建出的 `Info.plist` 中 `MavioVersion` 设为该版本，`CFBundleVersion` 设为同样的数字，`CFBundleShortVersionString` 按 App Store 的要求设为发布版本的 x.y.z，否则为 0.0.0。Web UI 的 Vite 构建以同样方式定义其版本（`import.meta.env.MAVIO_VERSION`），桌面应用的版本则以 `-X main.version=$MAVIO_VERSION` 链接，否则取自 Go 构建信息记录的提交，`mygo build` 与 `mygo dev` 所用的 `go build` 会记录它。`MAVIO_VERSION` 是构建它们的 Nx 目标的输入，使发布版本不会取自缓存；Release 工作流为 `server:dist` 在 `VERSION` 旁设置它，Dockerfile 则由其 `VERSION` 参数为内嵌的 Web UI 设置它。

第一方插件由 `tools/plugindist` 依据其清单打包：`plugins/` 中的每个插件按清单中的版本打成包含其 `manifest.json`、译文与可执行文件的目录 zip 包，进程插件每个服务端平台一个（Python 插件为其完整目录，含 python-build-standalone 的 CPython 及其依赖，限其依赖有 wheel 的平台，不含 pip、CPython 的测试、头文件与 Tk，也不含根 `pyproject.toml` 排除的包（`exclude-dependencies`：resampy、numba 与 sympy，Pipecat 依赖它们但内置服务从不导入）；在 Windows 上带 `plugin.exe`，即 plugindist 为每个插件构建的 Go 启动器，它以目录中的 Python 运行插件的控制台脚本），WASM 插件所有平台共用一个；并生成列出它们及其名称、简介及其译文、作者、主页、分类与 SHA-256 摘要的 `catalog.json`；缺少分类的插件使其失败。第一方插件翻译为客户端字符串所用的语言：`tools/plugindist` 的测试检查其配置 schema 的每个属性都有标题，且其 `locales/zh-Hans.json` 翻译了清单中的每个字符串。`pnpm nx run plugindist:dist` 把全部插件构建到 `tools/plugindist/dist/`，URL 相对于目录，与发布的形式一致；`-platforms` 限定平台。

官方插件目录是 mavioai/plugins 仓库最新发布版本的 `catalog.json`，也是服务端 `plugin-catalog` 设置的默认值；其发布版本包含 `plugindist:dist` 从 Mavio 某个发布版本的源码构建的包，在该版本发布后由 mavioai/plugins 的 Release 工作流发布，该工作流手动运行，参数为 Mavio 发布版本的标签（为空时取最新发布版本）。开发用服务端则用 `pnpm nx run plugindist:catalog` 为本平台把插件构建到各插件的 `dist/`，并写入 `plugins/catalog.json`（Git 忽略），其中的包是 file URL；以 `--plugin-catalog ../../plugins/catalog.json` 启动的服务端从中安装插件。

开发插件时，`pnpm nx run <plugin>:dev` 为本平台把插件构建到其 `dist/dev`，并在其源码或其所依赖的仓库内模块的源码变化时再次构建；以 `--plugin-dev <plugins/<name> 的绝对路径>`（多个时按 `PATH` 的方式分隔）启动的服务端从这里运行它，取代已安装的同一插件，并在文件夹变化后重启它；Web UI 中它的页面有重启按钮并显示其日志（[插件平台 §13](plugins.zh-CN.md#13-开发插件)）。

`scraper-tmdb` 的发布构建把 `MAVIO_TMDB_KEY` 设为 Mavio 自己的 TMDB API 密钥，`pnpm nx run scraper-tmdb:build` 把它编入插件，作为 TMDB 拒绝 Radarr 令牌后使用的密钥（[架构 §13.2](architecture.zh-CN.md#132-数据源与编号)）；该密钥从不提交。

---

## 8. 提交与文档

* 使用 Conventional Commits，scope 为 Nx 项目名：`feat(naming): parse absolute episode numbers`、`build(nx): …`、`docs: …`。每个提交保持单一目的；提交前确保 `pnpm nx affected -t build test lint tidy-check` 通过。
* 所有文档都提供英文（`<name>.md`）与简体中文（`<name>.zh-CN.md`）两个版本，内容逐节对应；两个文件顶部互相链接，并在同一个提交中同步修改。
* 文档只描述采用的方案。

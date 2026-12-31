# AGENTS.md

> [English](AGENTS.md) | 简体中文

本文件是给 AI 编码代理（以及新加入的开发者）的仓库工作指南。本文件汇总必须遵守的规则，细节见下列文档；与这些文档冲突时以文档为准，并同步修正本文件。

| 文档 | 内容 |
| :--- | :--- |
| [docs/architecture.zh-CN.md](docs/architecture.zh-CN.md) | 系统设计：技术选型、仓库结构、依赖方向、存储、图像、插件、媒体管线、媒体库扫描 |
| [docs/domain.zh-CN.md](docs/domain.zh-CN.md) | 领域模型：实体、枚举、层级、规则、仓储端口 |
| [docs/development.zh-CN.md](docs/development.zh-CN.md) | 工具链、Nx、Go 模块约定、代码生成、代码质量、CI、发布 |
| [docs/testing.zh-CN.md](docs/testing.zh-CN.md) | 测试分层、从 Jellyfin 移植测试、测试媒体 |
| [docs/roadmap.zh-CN.md](docs/roadmap.zh-CN.md) | 阶段划分、完成标准、当前进度、风险 |
| [docs/optimization.zh-CN.md](docs/optimization.zh-CN.md) | 优化主题，每个附落地对照索引：存储 I/O 延迟缓解与推测式预热、按存储类别访问存储、通过 rclone 读取远端存储 |
| [docs/tv.zh-CN.md](docs/tv.zh-CN.md) | 电视布局：屏幕、导航栏、焦点、菜单、页面、播放器、各平台实现 |
| [docs/plugins.zh-CN.md](docs/plugins.zh-CN.md) | 插件平台：宿主 API、事件、HTTP 路由、任务、远程设备、提供者类型；DLNA 插件 |
| [docs/clients.zh-CN.md](docs/clients.zh-CN.md) | 客户端：内嵌 Web UI，Apple、Android 与桌面应用，共享 Rust 核心，设计系统 |
| [docs/accounts.zh-CN.md](docs/accounts.zh-CN.md) | 账户：mavio.dev 模式与独立模式、媒体库访问、托管用户与切换、Home、好友、令牌 |
| [docs/mavio-dev.zh-CN.md](docs/mavio-dev.zh-CN.md) | mavio.dev：网站与 API、向服务端推送、证书与子域名、中转、部署 |
| [docs/assistant.zh-CN.md](docs/assistant.zh-CN.md) | 助手：快速路径的语法、工具与客户端动作、带远程工具与代码模式的 AI 路径、会话与记忆、语音、各客户端 |
| [docs/jav.zh-CN.md](docs/jav.zh-CN.md) | JAV：番号、扫描与归组、scraper-jav 插件、获取、成人内容隔离，以及随之引入的 Studio、导入列表、复核与版本属性等通用能力 |
| [docs/chinese.zh-CN.md](docs/chinese.zh-CN.md) | 中文资源与元数据：中文发布名、站点副标题与发布组、识别词、整包中选择文件、媒体库规则、豆瓣与 Bangumi、作为上游的 MoviePilot |
| [docs/music.zh-CN.md](docs/music.zh-CN.md) | 音乐：领域与存储、扫描与 CUE、元数据与逐字歌词、发现与 Flows、音乐获取、声学分析与音频引擎、全端主应用融合、社交与 OpenSubsonic |
| [docs/photos.zh-CN.md](docs/photos.zh-CN.md) | 相册（照片与家庭视频）：领域与存储、现代格式与实况/动态照片、离线地理编码、列式时间轴、手机自动备份与增量同步、家庭共享、客厅 TV 影院相册与可选视觉智能 |
| [docs/jellyfin-compat.zh-CN.md](docs/jellyfin-compat.zh-CN.md) | Jellyfin API 兼容垫片评估（未采用） |

## 项目概览

Mavio 是以 Go 为服务端核心的自托管媒体服务器，借鉴 Jellyfin 的领域知识与测试资产，但不兼容 Jellyfin 生态。许可证为 **GPL-3.0**。

当前阶段：**P6 服务端装配与分发**、**P16 资源获取数据源**（只差 Mavio 自己的 TMDB key）、**P21 客户端与生态**、**P25 存储后端与 rclone**、**P27 AI 网关与字幕翻译**、**P28 账户**、**P29 助手**、**P30 容器依赖**、**P31 代理与质询求解**、**P32 多语言元数据**、**P33 通用基础**（验收等待同一个 key）、**P34 JAV 库与元数据**、**P35 JAV 获取与关注**和 **P36 JAV 客户端**（见 [docs/roadmap.zh-CN.md](docs/roadmap.zh-CN.md)）。[docs/clients.zh-CN.md](docs/clients.zh-CN.md) 中的客户端按路线图给出的顺序构建；客户端的目录（`apps/web`、`apps/ios`、`apps/tvos`、`apps/macos`、`apps/android`、`apps/android-tv`、`apps/desktop`、`libs/client-ts`、`libs/client-rust`、`libs/apple`、`libs/android`、`libs/design`）在其步骤开始时才创建。

## 目录结构

```text
apps/server/          Go 服务端：cmd/mavio、装配、Connect 服务实现（internal/）
libs/proto/           契约：*.proto、buf 配置、gen/go（生成代码，已提交）
libs/plugin/          插件 SDK 与宿主运行时（对外发布）；TypeScript SDK 在 ts/，Python SDK 在 python/
libs/core/            领域模型与端口接口，只依赖标准库
libs/store/           ent + sqlc + Atlas，SQLite 与 PostgreSQL
libs/naming/          文件名解析（纯函数）
libs/metadata/        NFO、外部 ID、分级体系、元数据合并、CUE 整轨、TTML/YRC/QRC 歌词及无损音频标签读写（tagwasm/ 中为 Rust WASM lofty）
libs/subtitle/        字幕解析与转换（纯函数）
libs/imaging/         图片处理（无 CGO；imgdsp/ 中包含 Rust WASM SIMD128 缩放、锐化与封面取色）
libs/media/           probe / keyframes / hwaccel / decision / planner / supervisor（dsp/ 中包含 Rust WASM SIMD128 Silero VAD、FFT 字幕同步与音乐声学 DSP）
libs/library/         扫描器、解析器链、任务调度
libs/streaming/       HLS (fMP4/CMAF)
libs/release/         release 标题解析（P15 起，纯函数）
libs/acquire/         资源获取引擎：档案、决策、搜索、队列、入库（P18 起）
libs/rclone/          rclone rcd：rc 客户端、远端上的存储、媒体代理、rcd 托管（P25 起）
libs/containers/      容器引擎：检测、Engine API 客户端、插件的容器依赖（P30 起）
libs/jav/             JAV 番号：解析、归一化、体系、版本属性、分段（P34 起，纯函数）
libs/ime/             拼音输入：基于嵌入的 AOSP PinyinIME 词库为屏幕键盘给出中文候选（纯函数）
libs/geodata/         离线逆地理编码：基于精简 GeoNames 城市与多语言别名库（P42 起）
plugins/<name>/       插件（默认编译为 wasip1 WASM）
plugins/ai/           AI 网关与智能体会话：基于 PiG 的 Go 子进程插件（AI 提供商、持久化会话、QuickJS WASM 代码模式）
plugins/speech/       基于 Pipego（内嵌 Rust WASM Silero VAD 与 SmartTurn v3.2）的语音会话，以及在 speaches 容器与零 CGO ONNX 上的字幕转写：Go 子进程插件（P29 起）
plugins/solvers/      质询求解器，以容器依赖运行 FlareSolverr：Go 子进程插件（P31 起）
plugins/scraper-jav/  跨站点的 JAV 元数据、列表与发现，提供 JAV 能力：Go 子进程插件（P34 起）
plugins/lyrics/       多源逐字/同步歌词（LRCLIB）：WASM 插件（P38 起）
plugins/music-deezer/      Deezer 免登全球榜单、编辑精选歌单、相似艺人与曲库发现（跨源播放路由）：WASM 插件（P39 起）
plugins/music-apple/       Apple Music / iTunes 榜单、新碟与曲库发现（跨源播放路由）：WASM 插件（P39 起）
plugins/music-spotify/     Spotify Web API 歌单、个人曲库、新碟与曲库发现（跨源播放路由）：WASM 插件（P39 起）
plugins/music-listenbrainz/  ListenBrainz 个人听歌引擎（Weekly Jams/Exploration、音乐邻居、播放与红心双向同步、MBID Mapper）：WASM 插件（P39 起）
plugins/music-tidal/       TIDAL 设备码 OAuth 登录、歌单收藏与 Hi-Res/FLAC 无损直连播放：WASM 插件（P39 起）
plugins/music-netease/   网易云音乐元数据、榜单、歌单、逐字歌词与用户级 Cookie 登录：WASM 插件（P39 起）
plugins/music-qq/        QQ 音乐元数据、榜单、歌单、逐字歌词与用户级 Cookie 登录：WASM 插件（P39 起）
plugins/music-youtube/   YouTube Music 纯 Go InnerTube 发现与音频直出，以及可选的 yt-dlp / bgutil-pot 容器依赖：Go 子进程插件（P39 起）
plugins/music-sources/   音乐获取源（slskd 容器依赖、Tidarr、官方 30s 试听片段）：Go 子进程插件（P39 起）
plugins/audio-analysis/  可选 MusiCNN 神经声学嵌入与相似度检索：Go 子进程插件（P41 起）
plugins/photo-analysis/  可选本地视觉智能（InsightFace 人脸聚类、多语言 SigLIP2 语义搜图、PP-OCRv5），经 purego ONNX Runtime 运行：Go 子进程插件（P45 起）
plugins/subsonic/        可选 OpenSubsonic 兼容网关（/rest/*.view）：Go 子进程插件（P41 起）
libs/intent/          助手的 Rust 语法：由 libs/client-rust 链接，并构建为 WASM（intent:wasm）供服务端使用（P29 起）
apps/web/             Web UI（React + Vite），构建到 apps/server/internal/webui/dist，由服务端内嵌
apps/website/         mavio.dev：账户、访问记录、Home、向服务端推送（Cloudflare Workers 上的 TanStack Start，自 P28 起）
apps/relay/           供无法直接访问的服务端使用的中转：按 SNI 透传 TLS（自 P28 起）
apps/dns/             s.mavio.fyi 的名称服务器：由地址计算的名称、ACME 质询（自 P28 起）
libs/client-ts/       Web UI 的 Connect 客户端与 TanStack Query hooks
apps/{ios,tvos,macos}/  Apple 各应用（iPhone、iPad 与 Apple TV 用 SwiftUI，Mac 用 AppKit）；其 Xcode 工程由 libs/apple/scripts/gen-project.py 生成
libs/apple/           Apple 各应用共享的 Swift 包：MavioKit、MavioPlayer、MavioCommon、MavioUI、MavioScreens、MavioAdmin，Mac 的 MavioAppKit 与 MavioMac* 各 target，以及核心的 XCFramework
apps/android{,-tv}/   Android 各应用（Compose、Compose for TV），引入 libs/android 的 Gradle 构建
libs/android/         Android 各应用共享的 Gradle 模块：core、player、ui、admin
libs/client-rust/     客户端的 Rust 共享核心（Cargo workspace；api 为生成的消息与客户端；capi 为 C ABI 及其 Go 绑定）
libs/design/          客户端的设计系统：tokens、图标、标志、AI 提供商图标、登录页天空的贴纸、字符串、组件规范；gen/ 为每个客户端生成
tools/nx-go/          本地 Nx 插件：把每个 go.mod 推断为 Nx 项目并生成依赖图
tools/nx-cargo/       本地 Nx 插件：把每个 Cargo workspace 推断为 Nx 项目
tools/nx-uv/          本地 Nx 插件：把 uv workspace（根目录 pyproject.toml）的每个成员推断为 Nx 项目
tools/{fixtures,testport}/  测试媒体生成、测试用例移植
tools/plugindist/     第一方插件及其目录的打包
tools/deps/           客户端预构建原生库（来自 mavio-deps）的锁定及其下载
deploy/compose/       Docker Compose 部署：服务端、PostgreSQL、插件的容器依赖；部署的 .env 放在这里，被 Git 忽略
```

`libs/` 下的库按领域命名；一个库可以同时是 Go 模块和 npm 包。

## 环境与常用命令

工具版本由 `mise.toml` 锁定（go、node、pnpm、bun、python、uv、buf、golangci-lint、sqlc、java、gradle、jellyfin-ffmpeg）。

```bash
mise install            # 安装锁定版本的工具链
pnpm install            # 安装 Nx
```

```bash
pnpm nx run-many -t build test lint tidy-check     # 全量检查
pnpm nx affected -t build test lint tidy-check     # 仅检查受影响项目
pnpm nx run proto:generate                         # 重新生成 libs/proto/gen
pnpm nx run proto:buf-lint                         # buf lint + format 检查
pnpm nx run <project>:bench                        # 运行某个项目的基准测试
pnpm nx show projects                              # 列出项目（名称 = 目录名）
```

`pnpm nx` 在 `mise exec` 下运行 Nx，因此即使 shell 没有激活 mise，各目标也使用锁定版本的工具。每个 Go 模块也能脱离 Nx 直接使用，同样经由 mise 运行：`cd libs/naming && mise exec -- go test ./...`。

每个 Go 项目都有这些推断出来的 Nx 目标：`build`（`CGO_ENABLED=0`）、`test`、`bench`、`lint`、`tidy-check`（`GOWORK=off go mod tidy -diff`）。`libs/proto` 另有 `generate` 和 `buf-lint`；它生成 Go、TypeScript（`gen/ts`，即 npm 包 `@mavio/proto`）、Rust（`gen/rust`，由 `libs/client-rust/api` 包含）与 Python（`gen/python`，即 uv 包 `mavio-proto`）。`capi`（`libs/client-rust/capi`，核心 C ABI 的 Go 绑定）同样有这两个目标，用于 `libs/client-rust/proto` 中 C ABI 的消息，其 `test` 在 `client-rust:build` 之后运行。每个 Cargo workspace 有 `build`、`test`、`bench` 与 `lint`（`cargo fmt --check` 加上 `-D warnings` 的 clippy）；`libs/intent`、`libs/media/dsp`（`dsp`）与 `libs/imaging/imgdsp`（`imgdsp`）另有 `wasm`（为服务端与 Go 库构建提交入库的 WASM 模块）。`libs/proto`、`libs/design`、`libs/plugin`、`libs/client-ts` 与 `apps/web` 有 `typecheck`（TypeScript），`libs/client-ts` 有 `test`（Vitest），`libs/plugin` 有 `test-ts`（Vitest，在其 Go `test` 之前运行），uv workspace 的每个成员（`libs/plugin/python`）有 `test`（pytest）、`lint`（ruff 与 pyright）与 `tidy-check`（`uv lock --check`），`tools/plugindist` 有 `dist`（为所有平台构建全部第一方插件及其目录到 `tools/plugindist/dist`）与 `catalog`（为本平台构建，写入供开发用服务端使用的 `plugins/catalog.json`），每个插件都有 `dev`（每当其源码变化时把它重新构建到 `dist/dev`，供以 `--plugin-dev` 运行的服务端使用），`apps/web` 有 `build`（Vite），服务端的 `build` 与 `dist` 依赖它，服务端有 `dev`（端口 18686 上的开发服务端，使用检出的插件目录；开发时用到的端口都在 18xxx 段，列于 [docs/development.zh-CN.md](docs/development.zh-CN.md) §2.4）与 `compose`（为 Linux 构建服务端，并在 Compose 部署中替代镜像里的服务端运行，见 `deploy/compose/dev-server.sh`），`libs/design` 还有 `generate`（`pnpm nx run design:generate`，其 `gen/` 提交入库）与 `gallery`。`apps/web` 有 `snapshot`（Playwright 运行在其容器镜像中，需要 Docker）、`storybook` 与 `build-storybook`（组件的 Storybook，构建到 `dist/storybook/web`）；每个客户端的 `snapshot-record` 录制其快照测试的参考图（[docs/clients.zh-CN.md](docs/clients.zh-CN.md) §6.8）。Apple 各项目（标签 `platform:apple`）只在 macOS 上构建：`libs/apple` 有 `core`（把共享核心构建为 `build/MavioCoreFFI.xcframework`）、`ass`（从 mavio-deps 获取 libass 到 `build/Libass.xcframework`）、`generate`（把 `libs/proto` 的 Swift 消息生成到 `gen/MavioProto`，提交入库）、`build` 与 `test`（SwiftPM）、`lint`（`swift format`）以及 `snapshot`（在 iOS 模拟器上运行快照测试）；`apps/ios`、`apps/tvos` 与 `apps/macos` 有 `build`（不签名的 `xcodebuild`，iPhone 应用为模拟器的钥匙串以临时签名构建）、`lint` 与 `generate`（其提交入库的 Xcode 工程）。Android 各项目（标签 `platform:android`，需设置 `ANDROID_HOME`）运行 Gradle：`libs/android`（Nx 名称 `android-lib`）有 `core`（把共享核心构建到 `core/build/rust`）、`mpv`（从 mavio-deps 获取 libmpv 到 `player/build/mpv`）、`ffmpeg`（从 mavio-deps 获取 Media3 的 FFmpeg 扩展到 `player/build/ffmpeg`）、`build`、`test`（单元测试）、`snapshot`（比对 `ui` 的快照）与 `lint`（Android lint）；`apps/android` 与 `apps/android-tv` 有 `build`、`release`（以 R8 缩减的发布构建，带有其 `baselineprofile` 模块生成的基准配置文件）与 `lint`。详见 [docs/development.zh-CN.md](docs/development.zh-CN.md) §2。

## Go 约定

### 模块与依赖
- `apps/*`、`libs/*`、`plugins/*` 中的每个 Go 项目都是一个独立 Go 模块，模块路径为 `github.com/mavioai/mavio/<dir>`；`go` 指令统一为 `1.27.5`。
- 仓库内模块之间的依赖**同时**写进 `go.work` 和各自 `go.mod` 的 `require` + 相对路径 `replace`（例如 `apps/server/go.mod`）。这样 `GOWORK=off` 时 `go mod tidy` 和构建也能工作。新增内部依赖的命令：
  ```bash
  go mod edit -require=github.com/mavioai/mavio/libs/core@v0.0.0 -replace=github.com/mavioai/mavio/libs/core=../core
  GOWORK=off go mod tidy
  ```
- 新增模块：创建目录 → `go mod init github.com/mavioai/mavio/<dir>` → 把 `go` 指令改为 `1.27.5` → 加入 `go.work` 的 `use`。Nx 会自动识别，无需 `project.json`；只有需要覆盖默认目标时才添加（参考 `plugins/scraper-tmdb/project.json`）。
- `libs/proto` 和 `libs/plugin` 会被第三方插件引用，需要独立打 tag（如 `libs/proto/v0.1.0`）；发布 `libs/plugin` 前先发布它依赖的 `libs/proto` 版本，并更新 `require`。其余模块不承诺对外 API 稳定。
- 依赖方向由 `.golangci.yml` 中的 depguard 规则强制（架构文档 §3.2）：`core`、`ime` 只依赖标准库；`naming`、`subtitle`、`release`、`jav`、`geodata`、`rclone`、`containers` 只依赖 `core`；`media`、`imaging`、`metadata`、`store` 不依赖 `library`、`streaming`、`plugin`；`library`、`streaming`、`acquire` 只通过 `core` 中的端口访问存储；`plugin` 只依赖 `proto`；任何 lib 都不依赖 `apps/*` 或 `plugins/*`。**只有 `apps/server` 负责装配。** 需要调整依赖方向时，先修改架构文档。

### 第三方依赖准则
- **禁止 CGO**：服务端以 `CGO_ENABLED=0` 构建。需要原生能力时，优先选择 ffmpeg 子进程或 wazero 运行的 WASM 模块。
- SQLite 驱动使用 `ncruces/go-sqlite3`；媒体库变更检测通过全量对账扫描实现（架构文档 §9）。
- 许可证必须兼容 GPL-3.0：MIT、BSD、ISC、Apache-2.0、MPL-2.0、LGPL、GPL-3.0 可用；**禁止 GPL-2.0-only**。
- 能用标准库或 `golang.org/x/*` 解决的，不引入第三方库（例如并发用 `errgroup.SetLimit`）。
- 从 Jellyfin 移植的文件名规则保留 .NET 正则语法，基于 `dlclark/regexp2` 执行；不要改写为 `regexp`。

### 代码风格
- 格式化：gofumpt + goimports（本仓库导入单独分组）。由 golangci-lint 检查。
- 日志一律用 `log/slog`，带上下文时用 `*Context` 版本；不用 `fmt.Print*` 输出日志。
- 第一个参数是 `context.Context`；可能阻塞的操作都必须响应取消。
- 错误用 `fmt.Errorf("...: %w", err)` 包装，用 `errors.Is` / `errors.As` 判断；不要吞掉错误。
- 不使用包级可变全局状态；依赖通过构造函数显式注入。
- 文件系统访问媒体库时使用 `os.Root` 限定在库根目录内。
- 服务端记录或比较的路径以 `/` 分隔（`filepath.ToSlash`），用 `path` 处理；只在操作系统的边界用 `filepath.FromSlash` 转换，测试路径由 `filepath.ToSlash(t.TempDir())` 构造（开发指南 §5.1）。
- 优先使用现代标准库特性：`iter.Seq` 流水线、`slices`/`maps`、`net/http` 路由模式、`http.Protocols`（h2c）。
- 每个包都有包注释（`doc.go`）；导出标识符都要有文档注释。

## Python 约定
- Python 只用于 Python 插件 SDK（`libs/plugin/python`）以及需要其生态的第三方子进程插件；服务端、各库与第一方插件均使用 Go。Python 与 uv 由 `mise.toml` 锁定，每个 Python 项目都是根目录 `pyproject.toml` 的 uv workspace 成员，锁定在 `uv.lock` 中。
- 在项目中用 `uv add` 添加依赖；依赖必须在插件发布的每个平台上都能以 wheel 安装（`--only-binary`），无 wheel 的纯 Python 包除外，项目将其列在 `[tool.mavio] sdists` 中；且许可证与 GPL-3.0 兼容。
- ruff 负责格式化与检查，pyright 以 strict 模式检查类型；全程使用 asyncio，不阻塞事件循环（CPU 密集的工作放在工作进程或线程中）。
- 使用 `libs/proto/gen/python` 的消息与 connect-python 存根；不要手写它们。

## Protobuf / Connect 约定
- 契约源文件在 `libs/proto/mavio/<domain>/v1/`，使用 `edition = "2023"`；包名为 `mavio.<domain>.v1`。
- Go 代码生成使用 Opaque API（`default_api_level=API_OPAQUE`，通过 Getter/Setter 访问字段）与 **Connect v2**（`connectrpc.com/connect/v2`，原生直传消息签名，`connect.NewServer` + `Register*ServiceHandler` + `connecthttp.Mount`）。
- 所有公开服务端一元 RPC 与 `mavio.cloud.v1` 一元 RPC 必须声明 `google.api.http` 绑定（`/v1/...`、`/v1/cloud/...`），由 `libs/proto/api_test.go` 强制校验。服务端通过 **Vanguard**（`connectrpc.com/vanguard`）在 `/v1/` 下直接对 Connect v2 服务提供 REST JSON 接口，与 Connect 统一采用 Protobuf 默认的 `lowerCamelCase` 字段命名。
- 修改 `.proto` 后运行 `pnpm nx run proto:generate`，并**提交生成的 `gen/` 与 `openapi/gen/` 代码**，在 macOS 上还要运行 `pnpm nx run apple:generate` 生成 Swift 消息；CI 会检查生成代码是否最新。不要手动编辑 `gen/` 或 `openapi/gen/` 下的文件。
- 必须通过 `buf lint`（STANDARD）和 `buf breaking`（FILE）。已发布的字段编号不得复用；需要破坏性变更时新增 `v2` 包。
- 只读 RPC 标注 `option idempotency_level = NO_SIDE_EFFECTS;`。
- 用 protovalidate 注解校验请求；规则只对已设置的字段生效，因此必填字段要标注 `(buf.validate.field).required = true`。
- 媒体字节流（直放、HLS、图片）走普通 HTTP，不走 Connect。

## 存储约定（libs/store）
- ent schema（`libs/store/internal/ent/schema`）是表结构的**唯一来源**。修改后运行 `pnpm nx run store:generate`，再在 `libs/store` 下运行 `go run ./internal/cmd/migrategen -dialect sqlite -name <名称>` 以及 `-dialect postgres` 的同样命令（需要 Docker），并审核两份迁移。**已合并的迁移文件不得修改**，只能追加新迁移。
- ent 负责 CRUD、关系与动态条目查询；sqlc 只用于任务队列这类方言专属 SQL，按方言各写一份（总数预算 ≤ 30 条）。
- 多步写入使用 `Store.InTx`，它把 ent 与 sqlc 绑定到同一个 `*sql.Tx`。
- 所有仓储测试必须同时在 SQLite 和 PostgreSQL 上通过。
- 对上层只暴露 `libs/core` 中定义的仓储接口，ent / sqlc 类型不得泄漏出 `libs/store`。

## 测试约定
- 测试优先写成表驱动测试；断言失败信息使用 `got = …, want = …` 格式。
- 单元测试不访问网络、不依赖真实 ffmpeg 或硬件；需要这些的测试放在集成测试中，条件不满足时 `t.Skip` 并写明原因。
- 测试媒体由 `pnpm nx run fixtures:media` 生成到 `.fixtures/`，不提交二进制媒体文件。测试通过 `fixtures.Require(t, name)` 获取样本，样本缺失时自动跳过。
- 涉及超时、定时器、空闲回收的并发逻辑，用 `testing/synctest` 写成确定性测试。
- 编写基准测试时使用 `b.Loop()`；基准测试不纳入 CI。
- **从 Jellyfin 移植的测试用例与测试数据**放在对应库的 `testdata/` 下，按用途命名子目录（如 `testdata/nfo/`、`testdata/probe/`），**不得创建以 Jellyfin 命名的目录**。这些文件由 `tools/testport` 生成并记录来源，不得手工修改；需要跳过的用例在 Go 测试中按用例 ID 跳过并写明原因，不允许静默丢弃。移植规则见 [docs/testing.zh-CN.md](docs/testing.zh-CN.md) §2。

## 文档
- 所有文档都提供英文与简体中文两个版本，内容逐节对应：英文为 `<name>.md`，中文为 `<name>.zh-CN.md`（如 `docs/architecture.md` 与 `docs/architecture.zh-CN.md`、`AGENTS.md` 与 `AGENTS.zh-CN.md`）。两个文件顶部互相链接。
- 修改任一语言版本时，必须在同一个提交中同步修改另一个版本。
- 文档只描述采用的方案；评估后未采用的方案不写入文档。

## 提交与 PR
- 使用 Conventional Commits，scope 为 Nx 项目名：`feat(naming): parse absolute episode numbers`、`build(nx): …`、`docs: …`。
- 每个提交保持单一目的；提交前确保 `pnpm nx affected -t build test lint tidy-check` 通过。
- 快照测试（`snapshot`、`snapshot-record`）暂时关闭：不提交参考图，推送之前也不录制、不比对，除非另有要求（[docs/clients.zh-CN.md](docs/clients.zh-CN.md) §6.8）。
- 架构、依赖方向、技术选型的变更必须同步更新相关文档和本文件（中英文两个版本）。
- 修改 `libs/core` 中的领域模型时，必须在同一个提交中更新 [docs/domain.zh-CN.md](docs/domain.zh-CN.md)（中英文两个版本）。

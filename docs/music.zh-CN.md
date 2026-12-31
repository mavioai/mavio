# Mavio 的音乐

> [English](music.md) | 简体中文

> 相关文档：[架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [插件平台](plugins.zh-CN.md) · [客户端](clients.zh-CN.md) · [电视端](tv.zh-CN.md) · [助手](assistant.zh-CN.md) · [mavio.dev](mavio-dev.zh-CN.md) · [路线图](roadmap.zh-CN.md)

> 音乐是与电影、剧集、JAV 并列的一等媒体领域：采用**以“音乐作品”为中心、以“数据源”为管道（Entity-First, Source-Agnostic）**的融合架构，将本地与 `rclone` 网盘无损曲库、本地音乐视频（MV）库和第三方流媒体平台（`music-qq`、`music-netease`、`music-youtube`、`music-tidal`、`music-deezer`、`music-apple`、`music-spotify`、`music-listenbrainz`）统一为一体。流媒体负责发现、长尾音频/MV/Hi-Res 播放与社区热评，MusicBrainz 提供权威实体图谱与多语言别名，ListenBrainz 承担个人听歌同步与个性化发现，本地与网盘承载永久无损音频与高清音乐视频资产——由跨源作品归并（同一作品的「音频 ↔ 视频」双形态呈现）、智能音源路由与灰歌换源、统一听歌历史、多源音乐获取与验货入库、核心内嵌 Rust WASM 音频 DSP 与可选神经声学分析、专业跨平台音频播放引擎，以及深度融入现有全部 Mavio 客户端的原生听歌体验（常驻 Mini Player、支持无缝「歌曲 ↔ MV」切换的全屏沉浸听歌模式、CarPlay、Android Auto 与电视客厅全屏逐字歌词）完整串联。本设计融合了 Roon 的统一实体模型、Music Assistant 的多源路由、Apple Music 的云端/本地融合体验、Aurral 的发现质感与 DroppedNeedle 的严谨曲库工程，在 [路线图](roadmap.zh-CN.md) 的 P38 至 P41 阶段落地。

---

## 1. 原则与定位

* **以作品为中心，数据源无关，音画一体。** 用户始终围绕*音乐本身*（曲目、专辑、艺人、歌单以及音乐视频 / 演唱会）进行搜索、收藏、编排与播放，而不是在“本地”和“在线”两套孤岛之间切换，也不把音乐视频割裂遗留在影视模式中。音乐作品的规范身份与可播放音源、媒体形态彻底解耦：音频与 MV 是同一作品的双形态呈现；流媒体提供即时发现、MV、热评与长尾覆盖，本地磁盘与 `rclone` 网盘提供永久无损音频与高清/4K MV 所有权，并通过自动音源路由、灰歌跨平台救活与一键归档入库形成闭环。
* **一套底座，零重复模块。** 音乐直接扩展 Mavio 既有的 `Item` 树、`core.Storage`（本地磁盘与 `rclone` 云盘）、`libs/naming`、`libs/release`、`libs/metadata`、`libs/media/dsp`、`libs/imaging/imgdsp`、`libs/acquire` 获取引擎、`ImportList` 关注机制、`MetadataCandidate` 复核、`RequestService` 审批与配额、`libs/plugin` 双运行时、`mavio.dev` 好友与中继，以及 `libs/client-rust` 全端共享核心，不另起平行服务端，也不新建职责重叠的顶层库。
* **轻量零 CGO 核心 + Rust WASM SIMD128 加速。** 服务端与全部第一方插件均保持 `CGO_ENABLED=0` 的纯 Go 二进制交付。音视频/图像 DSP 热路径与跨格式无损音频标签解析以 Rust WASM 模块运行在 `wazero` 中（`libs/media/dsp`、`libs/imaging/imgdsp`、`libs/metadata/tagwasm`）；外部站点、可选神经网络推理与第三方生态（MusicBrainz 实体图谱与别名、开放歌词、ListenBrainz 个人听歌引擎与 Scrobble、Deezer/Apple/Spotify 全球发现、YouTube Music / TIDAL / 网易云音乐 / QQ 音乐独立平台插件、slskd/deemix/Tidarr 音源、`purego` 零 CGO ONNX MusiCNN 声学嵌入、OpenSubsonic 兼容网关）通过高内聚的 Go 插件与可选容器依赖交付。
* **默认不改动用户文件。** 音乐库扫描以只读方式识别内嵌标签、目录结构、封面、歌词与 `.cue` 分轨；带预览和撤销的 Picard 风格标签与命名整理默认关闭，仅由管理员显式开启。
* **流媒体级发现 + 严谨入库验货。** 用每日混音、每周精选、榜单、Flows 自动轮换歌单与可选无缝试听降低使用门槛；同时用候选打分、人工复核、坏源隔离与 AcoustID 声纹保证曲库质量。
* **深度融入现有全端主应用。** 不另建独立音乐 App 或独立托管域名，所有音乐能力（专属音乐空间、常驻 Mini Player、全屏沉浸听歌模式、CarPlay / Android Auto / Live Activity / 菜单栏与托盘控制、电视客厅听歌模式）均在现有各端主应用中一体交付。
* **商店合规与默认隐私。** 遵循[客户端](clients.zh-CN.md)与[架构](architecture.zh-CN.md)原则：无遥测、好友在听默认关闭；商店版客户端不包含下载器、索引器与代理等管理界面。

---

## 2. 总体架构与模块边界

音乐能力直接扩展现有分层，严格遵守 `.golangci.yml` 的 depguard 规则：

```mermaid
flowchart TB
    subgraph Clients["融合形态全端主应用（共享核心）"]
        MainApps["Web · iOS（CarPlay/Live Activity） · tvOS · macOS · Android（Android Auto） · Android TV · Desktop"]
        SharedCore["libs/design（音乐 tokens） · libs/client-rust（队列/离线/预缓存/歌词/Jam） · libs/client-ts"]
        MainApps --> SharedCore
    end

    subgraph Server["Mavio 服务端（apps/server，CGO_ENABLED=0）"]
        RPC["Connect API: playback/v1（队列） · library/v1（智能歌单） · music/v1（混合队列/Jam/Flows/统计/MV） · hub/v1 · acquisition/v1"]
        HTTP["HTTP 媒体流: Range 直放 · 实时音频转码 · 音乐视频代理 (/music/video: Progressive / HLS / Split DASH) · 封面 · 插件路由"]
        Core["libs/core · libs/store(SQLite+PG) · libs/library · libs/naming · libs/release"]
        DSP["libs/metadata（CUE/TTML/lofty WASM） · libs/media/dsp（dsp.wasm） · libs/imaging/imgdsp（imgdsp.wasm） · libs/acquire/music"]
        RPC & HTTP --> Core --> DSP
    end

    subgraph Plugins["第一方音乐插件（WASM 优先 / 必要时 Go 进程 / 容器依赖）"]
        P_MB["已有 WASM 刮削器（音乐 metadataKinds）<br/>scraper-musicbrainz（权威图谱：aliases/url-rels/release-groups/credits） · scraper-theaudiodb（艺人/专辑/MV） · scraper-fanart（IMAGE_PROVIDER）"]
        P_WASM["WASM 插件（CATEGORY_MUSIC，零常驻进程）<br/>lyrics（LRCLIB） · music-deezer · music-apple · music-spotify（全球榜单/编辑歌单发现 · 跨源播放路由）<br/>music-listenbrainz（个人引擎：Weekly Jams/Exploration · 音乐邻居 · 红心/播放双向同步 · MBID Mapper · 支持 Koito 兼容地址）<br/>music-tidal（设备码 OAuth · Hi-Res/FLAC 直连播放 · 歌单与收藏）<br/>music-netease · music-qq（ACCOUNT_LINK 扫码/短信/Cookie · 元数据 · 发现 · 歌单 · 歌词 · MV）"]
        P_Proc["Go 进程插件（CATEGORY_MUSIC，仅流式/任意地址/purego 刚需）<br/>music-youtube（纯 Go InnerTube · ACCOUNT_LINK 设备码/Cookies · 可选 yt-dlp [音频/MV] 与 bgutil-pot 容器）<br/>music-sources（slskd[容器] / deemix / Tidarr） · audio-analysis（purego ONNX） · subsonic"]
    end

    subgraph Cloud["mavio.dev"]
        Friend["FriendService：好友在听 · Blend 歌单"]
        Relay["apps/relay：远程中转"]
    end

    SharedCore -->|"Connect / HTTP"| RPC & HTTP
    Core <-->|"libs/plugin"| Plugins
    Server <-->|"JWT / WS"| Cloud
```

### 2.1 扩展的库、契约与高内聚插件

| 模块 | 类型 | 职责 |
| :--- | :--- | :--- |
| `libs/naming` | 扩展现有纯 Go 库（仅依赖 `libs/core`） | 扩展 `music.go`，支持多碟专辑目录、艺人/专辑/曲目路径、发行目录解析，以及音乐视频路径与文件名解析（`ParseMusicVideoPath`：同时支持 `Artist/Title (Official MV) [4K].mkv` 与 `Artist - Title (Official Music Video) [4K].mkv`、`(Live)`、`(Lyric Video)`、`(Concert)` → 艺人、标题、版本类型与年份） |
| `libs/release` | 扩展现有纯 Go 库（仅依赖 `libs/core`） | 新增 `music.go`，解析音乐发布名（编码格式、位深、采样率、发行类型、版本、碟号与厂牌编号），复用既有语言与发布组规则 |
| `libs/metadata` | 扩展现有库（+ Rust WASM `lofty`） | 多编码 `.cue` 整轨解析；扩展 [lyrics.go](../libs/metadata/lyrics.go) 支持 TTML 逐字歌词、领唱/和声标记与翻译行；通过 `libs/metadata/tagwasm`（`wazero` Rust `lofty`）实现跨格式（FLAC、ID3v2.4、MP4、Opus、APE、DSF）音频标签读取与无损保真写回 |
| `libs/media` 与 `libs/media/dsp` | 扩展媒体管线（+ Rust WASM SIMD128） | 扩展已有 `dsp.wasm` 一次遍历完成 EBU R128 响度 + 淡入淡出边界（`LoudnessEdges`）、BPM/节拍/能量/调性、Chromaprint（AcoustID）声纹与波形峰值提取；纯音频直放与 Opus/AAC/FLAC 实时转码决策与规划 |
| `libs/imaging` 与 `libs/imaging/imgdsp` | 扩展图像管线（+ Rust WASM SIMD128） | 在 `imgdsp.wasm` 缩放封面图时同步提取封面主色与 WCAG AA 安全前景色板并缓存，供全端直接消费 |
| `libs/acquire/music` | 扩展现有获取引擎 | 专辑与单曲候选匹配打分、音频质量配置与自动升级、挂起复核、坏源隔离、Drop Imports 与音乐文件命名归档 |
| `libs/proto/mavio/{playback,library,music,plugin}/v1/` | Protobuf 契约（`edition = "2023"`） | 音频 `PlayQueueService` 归入 `playback/v1`；智能歌单 `SmartPlaylistService` 归入 `library/v1`；`FlowService`、`MusicStatsService`、`MusicLibraryService`（含 `MixedPlayQueue`）、`MusicJamService` 与 `MusicDiscoverService`（含面向客户端的 `OnlineMusicVideo`、`ListOnlineMusicVideos`、`ResolveOnlineMusicVideo` 及 `"music_videos"` 发现页区块）归入 `music/v1`；`plugin/v1` 新增 `CATEGORY_MUSIC` 及 `MusicPlatformService` 增量 MV 字段与 RPC（`music_video`、`mv_id` / `is_video`、`GetMusicVideos`、`GetMusicVideoStream` 支持 Progressive / HLS / Split DASH） |
| `plugins/scraper-musicbrainz` | 升级现有 WASM 插件（`CATEGORY_METADATA`，音乐 `metadataKinds`） | 权威音乐实体图谱与跨平台身份中枢：默认接入公共只读镜像池（支持切换官方服务或自建镜像），单次请求拉取多语言别名（`aliases`）、跨平台外链（`url-rels`：Deezer/TIDAL/Spotify/Apple/YouTube）、完整唱片目录（`release-groups`）、演职员与乐队关系（`artist-rels`/`work-rels`）及规范流派标签，支持 Release Group 封面兜底与全局限速预算 |
| `plugins/scraper-theaudiodb` | 升级现有 WASM 插件（`CATEGORY_METADATA`，`MUSIC_ARTIST`、`MUSIC_ALBUM`、`MUSIC_VIDEO`） | 补齐艺人简介、专辑评论以及本地音乐视频的元数据与封面图（依赖 `libs/naming/music.go` 预填的 `Lookup.Artists` 与清洗后曲名） |
| `plugins/lyrics` | 新增 WASM 插件（`CATEGORY_MUSIC`，`LYRICS_PROVIDER`） | 开放、免登录同步/逐字歌词源（LRCLIB 及其他公开歌词源），按媒体库设置自动落盘 `.lrc` / `.elrc` |
| `plugins/music-deezer` | 新增 WASM 插件（`CATEGORY_MUSIC`，`DISCOVERY_PROVIDER`、`MUSIC_PLATFORM`，`stream=false`） | 基于 `api.deezer.com` 官方公开免登接口：全球热歌榜、热门专辑榜、编辑精选歌单、艺人热门单曲、相似艺人、全套高清封面与目录检索（播放由 Mavio 跨源路由器无缝接管，不做加密流破解） |
| `plugins/music-apple` | 新增 WASM 插件（`CATEGORY_MUSIC`，`DISCOVERY_PROVIDER`、`MUSIC_PLATFORM`，`stream=false`） | Apple Music RSS / iTunes 热门专辑榜、单曲榜与曲库搜索（播放自动路由至本地无损或其它可用音源） |
| `plugins/music-spotify` | 新增 WASM 插件（`CATEGORY_MUSIC`，`DISCOVERY_PROVIDER`、`MUSIC_PLATFORM`，`stream=false`、`ACCOUNT_LINK`） | Spotify Web API（OAuth PKCE 与 Client Credentials）：同步个人歌单、红心歌曲、收藏专辑、新碟与曲库搜索（播放自动路由至 Mavio 跨源引擎） |
| `plugins/music-listenbrainz` | 升级 WASM 插件（`CATEGORY_MUSIC`，`MUSIC_PLATFORM`[个人化]、`LIST_PROVIDER`、`EVENT_CONSUMER`、`ACCOUNT_LINK`） | 个人听歌画像与同步引擎（不展示噪音大的公共冷门新发行，支持自定义兼容 `baseUrl` 如 Koito/Maloja）：Token 实时校验登录；`playing_now` + 完播 Scrobble（携带完整 MBIDs）+ 红心回写（`/1/feedback/recording-feedback`）；个人每周专属歌单（**Weekly Jams** / **Weekly Exploration**）与用户歌单同步；**音乐邻居（Music Neighbors）**（`/similar-users` + 对方近月常听去重）；个人 Top Artists 推荐种子；以及免登录 **MBID Mapper**（`/1/metadata/lookup/`）与相似艺人查询 |
| `plugins/music-tidal` | 新增 WASM 插件（`CATEGORY_MUSIC`，`DISCOVERY_PROVIDER`、`LIST_PROVIDER`、`ACCOUNT_LINK`、`MEDIA_SOURCE_PROVIDER`、`MUSIC_PLATFORM`） | TIDAL 独立 Hi-Res 播放平台插件：原生 `ACCOUNT_LINK` 设备码 OAuth 登录（含 `refresh_token` 自动续期）；支持全库搜索、榜单、新碟、个人收藏歌曲/专辑与自建/收藏歌单同步；通过 `playbackinfopostpaywall` 直接流式播放 **16-bit FLAC 与 24-bit/192kHz Hi-Res FLAC**（支持单流直链与 DASH 分段流代理），与 QQ/网易云/YouTube Music 形成高音质互补 |
| `plugins/music-netease` | 可选 WASM 插件（`CATEGORY_MUSIC`，`METADATA_PROVIDER`、`DISCOVERY_PROVIDER`、`LIST_PROVIDER`、`LYRICS_PROVIDER`、`ACCOUNT_LINK`，可选 `MEDIA_SOURCE_PROVIDER`、`MUSIC_PLATFORM`） | 网易云音乐独立平台插件（零常驻进程，固定 `http_hosts` + 宿主代理）：默认自动游客态免登；原生 `ACCOUNT_LINK` 登录支持真实**二维码扫码**（实时展示待扫码/已扫码头像昵称/确认完成）、**短信验证码登录**与折叠的手动 `MUSIC_U` Cookie 导入，凭据由服务端按用户加密托管并支持家庭共享兜底；一站式提供中文元数据/别名、榜单、歌单同步、原生 `yrc` 逐字 + `tlyric` 翻译 + `romalrc` 罗马音歌词、原生 `mvid` MV 发现/播放流与试听直链 |
| `plugins/music-qq` | 可选 WASM 插件（`CATEGORY_MUSIC`，`METADATA_PROVIDER`、`DISCOVERY_PROVIDER`、`LIST_PROVIDER`、`LYRICS_PROVIDER`、`ACCOUNT_LINK`，可选 `MEDIA_SOURCE_PROVIDER`、`MUSIC_PLATFORM`） | QQ 音乐独立平台插件（零常驻进程，固定 `http_hosts` + 宿主代理）：默认公开接口免登；原生 `ACCOUNT_LINK` 登录支持 **QQ 扫码 / 微信扫码**双通道、后台凭据自动续期与智能 Cookie 粘贴回退，凭据由服务端按用户加密托管并支持家庭共享兜底；一站式提供中文元数据/别名、榜单、歌单同步、`.lrc`/`qrc` 逐字翻译歌词、原生 `vid` MV 发现/播放流与试听直链 |
| `plugins/music-youtube` | 可选 Go 进程插件（`CATEGORY_MUSIC`，`DISCOVERY_PROVIDER`、`LIST_PROVIDER`、`LYRICS_PROVIDER`、`MEDIA_SOURCE_PROVIDER`、`ACCOUNT_LINK`、`MUSIC_PLATFORM`） | YouTube Music 独立平台插件：InnerTube 榜单、搜索、单曲关联电台与公开歌单默认免登；提供歌词、纯 Go 多客户端 InnerTube 音频直出（支持 OAuth/Cookie 认证客户端与 VISIONOS / ANDROID_VR / IOS 降级链）与基础 InnerTube HLS MV 播放（零宿主机二进制依赖）；原生 `ACCOUNT_LINK` 支持 **粘贴 cURL / Cookie** 与 **YouTube TV 设备码 OAuth**（含 `refresh_token` 自动续期），并提供两个可选容器依赖（解锁 1080p/4K 音画分离 DASH MV 流与抗风控音频兜底的 `yt-dlp` + Deno 容器，以及同时为 InnerTube 与 `yt-dlp` 自动注入 PO Token 的 `bgutil-pot` 容器）及实时健康诊断 |
| `plugins/music-sources` | 新增 Go 进程插件（`CATEGORY_MUSIC`，`INDEXER_PROVIDER`、`DOWNLOAD_CLIENT_PROVIDER`、`MEDIA_SOURCE_PROVIDER`） | 音乐专有下载与官方片段试听（因需连接管理员自定义的任意服务地址而采用进程运行时）：对接 `slskd`（支持 `libs/containers` 托管容器）、`deemix`（含免登 30 秒 Deezer/iTunes 官方片段）、`Tidarr` 及用户自托管外部音乐下载服务适配 |
| `plugins/audio-analysis` | 可选 Go 进程插件（`CATEGORY_MUSIC`，`EVENT_CONSUMER`、`TASK_RUNNER` + 宿主 API） | `CGO_ENABLED=0` Go 子进程插件（因需 `purego` 加载 ONNX Runtime 而采用进程运行时，复用 `plugins/speech/ort.go` 模式），运行本地 MusiCNN 声学嵌入模型，驱动 Song Radio、Bridge Two Songs、By Ear 与 Smart Repeat |
| `plugins/subsonic` | 可选 Go 进程插件（`CATEGORY_MUSIC`，`HTTP_HANDLER` + 宿主 API） | 提供 OpenSubsonic 兼容 API（因需流式转发超过 WASM 16 MiB 缓冲上限的无损音频而采用进程运行时，与 `plugins/dlna` 对称） |

> **WASM 优先原则**：凡是只依赖固定外部域名与 JSON/扫码页的音乐插件一律采用 `RUNTIME_WASM`（零常驻子进程）；仅在必须调用外部进程/流式音频代理（`music-youtube`）、连接管理员自定义任意主机地址（`music-sources`）、通过 `purego` 加载原生共享库（`audio-analysis`）或突破 WASM 16 MiB 流式响应限制（`subsonic`）时才使用进程插件。命名上，单源元数据/图片刮削器沿用 `scraper-<source>`，独立音乐平台与服务插件采用 `music-<platform>`（`music-netease`、`music-qq`、`music-youtube`、`music-tidal`、`music-deezer`、`music-apple`、`music-spotify`、`music-listenbrainz`），通用能力插件采用领域名词（`lyrics`、`music-sources`、`audio-analysis`、`subsonic`）。已彻底移除 Last.fm 集成以消除开发者 API Key 门槛与冗余维护成本。

---

## 3. 领域模型与存储扩展（`libs/core` & `libs/store`）

所有存储变更均以 `libs/store/internal/ent/schema` 为单一事实来源，生成 SQLite 与 PostgreSQL 双迁移并通过双方言一致性测试。

### 3.1 复用现有领域模型
* **媒体库与层级**：沿用 `LibraryKind.Music` 与 `music_artist → music_album → track` 层级（`ParentIndexNumber` 为碟号，`IndexNumber` 为曲号）；`LibraryKind.MusicVideos` 与 `KindMusicVideo` 直接归属音乐领域——复用现有 `Item` 表、`<musicvideo>` NFO（`<artist>`、`<album>`、`<director>`、`<premiered>`）、本地海报与外挂字幕，零平行 MV 建表——既作为艺人或曲目的音画伴生形态，也承载独立的 MV / 现场 / 演唱会作品。
* **厂牌与署名**：唱片厂牌复用 `Studio` 实体（`StudioKind = label`）；主艺人、专辑艺人、作曲、作词、指挥、演奏、制作人复用 `Person` 与 `Credit`。
* **外部 ID**：沿用 `musicbrainz_artist`、`musicbrainz_album_artist`、`musicbrainz_album`、`musicbrainz_release_group`、`musicbrainz_track`，新增 `isrc`、`acoustid`、`discogs_release`、`deezer_id`、`tidal_id`、`spotify_id`。

### 3.2 增量实体与字段

| 实体 / 扩展点 | 字段与语义 |
| :--- | :--- |
| **`Item`（音乐字段）** | `ReleaseType`（`album`、`ep`、`single`、`live`、`compilation`、`soundtrack`、`remix`）、`ReleaseEdition`（如 `Standard`、`Deluxe`、`Remastered`）、`CatalogNumber`、`DiscSubtitle`、`ISRC`、`AudioFingerprint`（Chromaprint）、`Popularity`（ListenBrainz 听众数与相对热度，用于标出专辑热门曲目火焰）、`Temporary`（标记属于 Flow 临时区的曲目） |
| **`MediaSource`（整轨分轨）** | `CueStart`、`CueEnd`（可选起止偏移）：同一物理整轨文件（如 `.flac` + `.cue`）映射为多个逻辑 `track` 的 `MediaSource`，互不重复存储音频字节 |
| **`AudioAnalysis`** | 关联 `Item`：`Loudness`（LUFS）、`TruePeak`（dBTP）、`FadeInAt`、`FadeOutAt`（智能淡入淡出边界）、`BPM`、`Energy`、`MusicalKey`、`WaveformPeaks`（进度条波形峰值数组）、`Beats`（可选节拍点摘要）——均由核心内嵌 `libs/media/dsp`（`dsp.wasm`）计算；以及由可选 `plugins/audio-analysis` 填充的 `Embedding`（定长 `float32` 声学向量）与 `AnalyzedAt` |
| **`TrackSourceMapping` 与 `TrackRef`** | 将曲目的规范身份（优先按 `ISRC` 精确对齐，其次按规范化 `(主艺人别名集, 规范曲名, 专辑名, 时长 ±3s)` 与繁简归一匹配）与其全部可播放音源解耦，以结构化列 `(user_scope, canonical_key, media_type, plugin_id, external_id)` 存储并建立**五元组唯一索引**（`media_type: "audio" \| "video"`，默认 `"audio"`）。`item_id` 恒指代源端音频 `KindTrack`（如已拥有）；本地/网盘 `KindMusicVideo` 绑定统一约定内置保留标识 `plugin_id = "local"`、`external_id = "<mv_item_id>"`（随 `item.removed` 自动清理），平台 MV 则存其插件 ID 与 `vid`/`mvid`/视频 ID——彻底避免 YouTube 同一 `videoId` 同时承担音频与 MV 时的覆盖碰撞。所有查询（`UnpinForPlugin`、`resolveStreamURL`、`resolveLyrics`、`ListTrackSources`）均强制按 `media_type` 严格分区，防止置顶剧情版 MV 串扰纯音频换源或歌词拉取；所有本地 MV 命中均先执行 `user.CanAccess(&mvItem)`（媒体库 ACL 与 `ContentLimits` 分级校验）再暴露。统一的 `TrackRef` 同时携带本地 `localItemId`（如已拥有）与外部音源映射，使播放队列、歌单、搜索结果与播放状态全源统一 |
| **`UserLibraryEntry`** | `(UserID, ItemID, Kind[music_artist/music_album/track/music_video], Source, AddedAt)`，配合 `User.MusicLibraryScope`（`server` 全服曲库 / `personal` 仅个人曲库）：底层仅存一份媒体文件，同时每位听众独立维护个人书架（含独立本地 MV 与演唱会）。严格区分**单曲级收藏/红心**与**完整专辑收藏**，收藏单曲不会把残缺的 1 首单曲专辑塞进“我的专辑”视图 |
| **`PlayEvent`** | `(ID, UserID, ItemID?, ExternalTrackKey?, ContentKind[track/mv/concert], CanonicalMeta, PlayedAt, DurationPlayed, Completed, Source, ExcludeFromTaste)`：**同时覆盖本地/网盘与流媒体播放**（含音频与 MV）的统一听歌流水表，驱动跨源最近播放、近 30 天常听、On Repeat、时段混音、年度总结（Year in Review）、Flows、排味开关与 Scrobble 投递。长篇 `concert`（>15 分钟演唱会）计入音乐模式最近播放，但不参与单曲 ListenBrainz Scrobble、年度听歌时长统计与 BPM 声学品味聚类 |
| **`Playlist` 与 `PlaylistEntry` 扩展** | 新增 `PlaylistMode`：`static`（Mavio 托管的手动/导入歌单）、`smart`（规则驱动的动态智能歌单，兼容导入 Navidrome `.nsp`）、`flow`（按周期自动刷新轮换的发现歌单）。`PlaylistEntry`（`MixedPlaylistEntry`）存储数据源无关的 `TrackRef` 并携带可选 `media_type`（`audio \| video`）与 `mv_id`，使 Mavio 原生歌单支持**本地 FLAC、网盘、独立 MV 与 QQ / 网易云 / YouTube Music 跨源混编**；第三方平台歌单保持原平台归属、标注清晰来源角标并直接透传编辑（避免脆弱的多平台双向合并冲突） |
| **`FlowConfig`** | 关联 `flow` 歌单：各来源曲目配比（推荐 / 曲库 / 榜单 / 艺人标签 / 新发行）、包含与排除标签、发行年份范围、Deeper Cuts 开关、刷新计划（星期与小时）、是否自动下载、是否在曲库中临时可见、是否排除出品味画像 |
| **`PlayQueue`** | `(UserID, DeviceID, Entries[QueueEntry{TrackRef, MediaType, MvID}], PlaybackMode[audio/mv], CurrentIndex, PositionMs, Shuffle, RepeatMode[off/all/one/smart], Revision, UpdatedAt)`：持久化服务端混合队列，支持本地/网盘/流媒体音频与 MV 混播队列的跨设备无缝接力（Pick up / Move playback，完整保留队列来自 MV 频道/列表还是普通音频队列的上下文）与 OpenSubsonic 队列同步 |
| **`MusicTasteProfile`** | 每用户一份：推荐屏蔽列表（艺人 / 流派）、导入的外部听歌历史摘要（Spotify / YouTube Music / ListenBrainz）、可编辑的品味分组（Taste Groups）与发现深度滑块 |

---

## 4. 元数据、扫描与曲库管理

### 4.1 元数据、MusicBrainz 实体图谱与四层数据源分工
* **MusicBrainz 权威实体图谱（严格异步 + 长周期缓存 + 快慢分层）**：
  * **严禁前台同步阻塞**：MusicBrainz 官方 API 存在 1 req/s 限速，`plugins/scraper-musicbrainz` 仅在后台作业队列运行并持久化缓存结果（默认连接公共只读镜像池，可切官方或自建镜像，受服务端每日预算约束）；
  * **快慢分层补齐 MBID**：为本地曲目或高频在线曲目补齐 `recording_mbid` 时，优先走免登录、无 1 req/s 瓶颈的 **ListenBrainz MBID Mapper**（`GET /1/metadata/lookup/`），未命中或需要完整关系图谱时再回退 `scraper-musicbrainz`；
  * **单次请求拉全图谱字段**：刮削艺人、专辑与单曲时附带 `inc=aliases+url-rels+artist-rels+tags+release-groups`，一次拿齐**多语言官方别名**（`周杰伦` ↔ `Jay Chou`、`米津玄師` ↔ `Kenshi Yonezu`，直接赋能跨平台搜索与 `LibraryMatcher`）、**跨平台官方外链 ID**（Deezer / TIDAL / Spotify / Apple Music / YouTube，艺人页免搜索直连全网内容）、**完整唱片目录（Discography）**（区分 Studio Album / EP / Single / Live / Compilation，驱动艺人页完整年表与缺专采集）、**演职员/乐队关系**与**规范流派标签**；
  * **Release Group 逻辑归并与封面兜底**：以 `musicbrainz_release_group` 归并同专辑多版本（港版/日版/Deluxe/Remaster），当具体 Release 在 Cover Art Archive 缺失封面时自动回退 `release-group/{rgid}/front`。
* **应用级密钥默认免配置**：应用/项目级 API Key（`MAVIO_FANART_KEY`、`MAVIO_THEAUDIODB_KEY`、`MAVIO_ACOUSTID_KEY`）沿用与 `MAVIO_TMDB_KEY` 相同的发布期注入机制（[开发指南 §7](development.zh-CN.md#7-发布与版本管理)）——源码不提交密钥，在官方发布构建时注入，使用户开箱即用无需申请开发者密钥，同时在插件设置中保留可选覆盖项。
* **四层数据源清晰分工**：
  1. **权威实体骨架（`scraper-musicbrainz` + `scraper-theaudiodb` + `scraper-fanart`）**：MusicBrainz 提供 MBID、多语言别名、完整 Discography、发行类型、演职员关系、跨平台 `url-rels`、ISRC 与标准流派；TheAudioDB 补齐艺人简介、专辑评论及本地 MV 元数据；Fanart 依据 MBID 补齐背景图、Logo 与光盘图；
  2. **个人听歌引擎（`music-listenbrainz`）**：聚焦登录用户的双向同步（`playing_now`、完播 Scrobble、红心回写 `recording-feedback`）、每周专属歌单（**Weekly Jams** / **Weekly Exploration**）、**音乐邻居（Music Neighbors）**、个人 Top Artists 推荐种子与免登录 MBID Mapper / 相似艺人查询（并支持自托管 Koito / Maloja 兼容地址）；
  3. **全球免登发现与歌单生态（`music-deezer` + `music-apple` + `music-spotify`）**：`music-deezer`（免登官方 API）提供全球热歌榜、编辑精选歌单、新碟、高清封面与相似艺人；`music-apple` 提供 Apple Music / iTunes 榜单与检索；`music-spotify` 同步个人歌单与曲库——三者均聚焦发现与编排，播放由 Mavio 跨源路由引擎无缝接管；
  4. **完整曲库与直连播放（`music-qq` + `music-netease` + `music-youtube` + `music-tidal` + `lyrics`）**：`music-netease` 与 `music-qq` 提供华语主力曲库、原生逐字双语歌词（`yrc`/`tlyric`/`romalrc`、`qrc`）、热评、原生 MV 与音频流；`music-youtube` 提供全球泛覆盖音频与 MV（纯 Go InnerTube + 可选 `yt-dlp` / `bgutil-pot` 容器）；`music-tidal` 提供设备码 OAuth 登录与 **16-bit FLAC / 24-bit Hi-Res FLAC** 无损直连播放；`lyrics`（LRCLIB）提供开放免登歌词兜底并配合 AI 翻译与时长防错配保护。各平台统一在专属「设置 → 音乐」（`/settings/music`）中管理。

### 4.2 扫描、CUE 与云盘优化
* **只读扫描与非破坏识别**：扫描器遵循 `libs/library` 全量对账 + 目录 mtime 剪枝机制，读取内嵌标签、目录层级、同目录图片（`cover.*`、`folder.*`）、歌词文件（`.ttml`、`.elrc`、`.lrc`、`.txt`）与 `.cue` 分轨表，绝不擅自修改文件名或音频标签。
* **整轨 CUE 解析**：`libs/metadata` 识别 `.cue` 与关联音轨文件，自动探测 UTF-8 / GBK / Shift-JIS 等编码，为每个音轨生成带 `CueStart` / `CueEnd` 的 `track` 条目与 `MediaSource`。
* **音乐视频扫描、文件名解析与艺人关系图谱**：`LibraryKind.MusicVideos` 在 `libs/library` 中开启名称与艺人父目录解析，由 `libs/naming/music.go`（`ParseMusicVideoPath`）统一支持 `Artist/Title (Official MV) [4K].mkv` 目录组织与 `Artist - Title (Official Music Video) [4K].mkv`、`(Live)`、`(Lyric Video)`、`(Concert)` 文件名解析，同时读取 `<musicvideo>` NFO、同目录海报与外挂字幕。无论来自 `<musicvideo>` NFO `<artist>` 还是文件名解析出的每位艺人，均同步注册为 `core.CreditArtist` 的 `metadata.Person`，经 `replaceCredits` 自动归并到与音乐曲目相同的 `Person` 实体节点，使艺人页按 `PersonID` 即可直接查出本地 MV。
* **按存储类别分级读取（`StorageClass`）**：
  * `local` 存储：完整读取标签，按媒体库配置排入核心内嵌 DSP 作业（响度、`LoudnessEdges`、BPM、Chromaprint、波形峰值）与可选神经声学分析任务；
  * `network` 与 `cloud`（`rclone`）存储：仅通过头部 Range 读取标签与流信息，避免为声纹或响度下载整张无损专辑；响度与声学分析改为播放时顺便计算并缓存，或在静默闸门下低并发执行；针对位于 `network` 或 `cloud` 存储的 `LibraryKind.MusicVideos`，默认禁用后台 Trickplay 缩略图拼图生成与章节抽帧，避免对 4K MV 与几十 GB 演唱会原盘造成云盘流量风暴。

### 4.3 跨源曲目归并、智能音源路由与曲库整理
* **Library Management（默认关闭）**：管理员可在媒体库设置中启用 Picard 风格整理，由 `libs/metadata/tagwasm`（`wazero` Rust `lofty`）保障跨格式无损音频标签写回。任何重命名、目录归档或标签写回操作均先生成完整的 Dry-Run 差异预览并要求确认，保留可撤销日志；对包含无法无损保真的特殊帧的文件自动拒绝写入并说明原因。针对 `LibraryKind.MusicVideos`，整理功能仅支持 Dry-Run 目录/文件重命名与侧车 `.nfo` 维护，绝不对 `.mkv` / `.m2ts` / `.ts` 视频容器执行 `tagwasm` 标签写回。
* **插件零互调与服务端跨平台曲目归并**：遵循[插件平台 §8.12](plugins.zh-CN.md#812-资源获取提供者)，各音乐插件彼此不直接调用，均由服务端按能力槽位（`METADATA_PROVIDER`、`IMAGE_PROVIDER`、`LYRICS_PROVIDER`、`DISCOVERY_PROVIDER`、`LIST_PROVIDER`、`MEDIA_SOURCE_PROVIDER`、`INDEXER_PROVIDER`、`DOWNLOAD_CLIENT_PROVIDER`）编排聚合。统一的曲目归并层将本地/网盘曲库、流媒体平台（`music-netease`、`music-qq`、`music-youtube`、`music-tidal`、`music-deezer`、`music-apple`、`music-spotify`）与下载源（`music-sources`、`indexers`）中的同一作品对齐——优先按 **`recording_mbid` / `ISRC`** 精确匹配，无 MBID/ISRC 时按规范化 **`(主艺人别名集[含 MusicBrainz aliases], 规范曲名, 专辑名, 时长 ±3s)`**（含繁简归一）对齐，防止重复并关联同一作品的全部版本。`LibraryMatcher` 同时维护独立的 `KindMusicVideo` 倒排索引（`MatchLocalMusicVideos`），与 `TrackSourceMapping`（`media_type = "video"`，匹配标题时自动剔除 MV/分辨率后缀）协同供 `FullPlayer` 与曲目列表 O(1) 探测本地高清伴生 MV；每次本地 MV 命中均强制经过 `user.CanAccess(&mvItem)` 校验以严防越过媒体库 ACL 或家长分级 `ContentLimits`，同时支持用户手动绑定与纠偏。
* **智能音源路由与可配置优先级策略**：播放时由服务端根据用户在「设置 → 音乐」（`/settings/music`）中设定的音源策略动态解析 `TrackRef`，默认优先级链为 **`本地无损 → 网盘无损 → 已登录高音质流媒体 → 备选流媒体 → 本地有损 → 30 秒官方试听`**（支持切换本地优先 / 音质优先 / 指定平台优先）；用户可在曲目菜单或播放页查看并手动切换同一首歌的全部**可用音源版本（Versions / Sources）**。
* **灰歌跨平台救活与附属资产双向互补**：
  * **灰歌自动换源**：当流媒体歌单或榜单中的曲目因版权置灰、地区限制或解析失败无法播放时，音源路由器自动在本地/网盘曲库或其他已启用流媒体插件中匹配可用音源无缝接管播放（界面低调提示补源平台）；
  * **元数据、歌词与热评双向互补**：在线曲目命中本地/网盘文件时按策略优先播放本地无损；本地与网盘曲目播放时同样可按需拉取已绑定流媒体平台的逐字双语歌词（`qrc`/`yrc`/LRCLIB/AI 翻译）与歌曲热评。
* **同名艺人合并与拆分**：扫描或刷新发现“同名但外部 ID 冲突”或“标签拼写差异导致的疑似同一艺人”时，写入 `MetadataCandidate` 队列，由管理员在元数据复核页对比证据后执行合并（沿用 P33 人物合并机制）或标记为不同艺人。

---

## 5. 发现、Flows 与音乐获取

### 5.1 个性化发现与 Flows
* **发现首页（For You）**：
  * **来自曲库**：按听歌时段与听感生成的每日混音（Daily Mixes）、On Repeat、久未重温（Rediscover）、未听新盘（Unplayed）、缺盘补漏（Gaps in your artists）与好友 Blend；
  * **每周精选（Weekly Set）**：基于品味分组与听歌历史挑选 8 张推荐专辑并附带推荐理由；支持“稍后听（Later）”暂存与“不再推荐”反馈；
  * **趋势与新发**：按国家/全球刷新的热门单曲与专辑榜单、关注艺人近 90 天及未来 90 天的新专辑/EP 预告（支持提前预约，发售日自动抓取）、按流派与年代探索，以及基于用户设定城市的附近演出列表；
  * **历史冷启动**：支持导入 Spotify（Account data / Extended history JSON）、YouTube Music（Google Takeout JSON）与 ListenBrainz 听歌记录，立即生成个性化推荐而不污染本地播放统计。
* **Flows（定时轮换发现歌单）**：
  * 复用定时任务引擎按用户设定的星期与时间自动重建（内置 Discover Weekly、Release Radar、Trending Mix、Library Blend、Listening History 等模板）；
  * 若启用自动下载，抓到的临时文件存放在媒体库 `_flows/<flow-id>/` 下并标记 `Temporary = true`，下次刷新时自动清理轮换出的旧文件；
  * 用户对其中任意曲目点红心或选“加入曲库”时，服务端将其原子移入永久曲库并清除 `Temporary` 标记；整张 Flow 亦可一键另存为永久静态歌单。
* **外部歌单导入与同步**：支持导入 M3U、CSV、Navidrome `.nsp` 智能歌单，以及 Spotify / YouTube Music / 网易云音乐 / QQ 音乐 / Deezer / ListenBrainz 歌单链接（公开歌单免登读取，个人/私密歌单经各平台插件的每用户登录同步）；库中缺失的曲目以未链接条目保留，支持一键试听或批量请求补齐，并可开启定时单向同步。

### 5.2 音乐获取引擎（`libs/acquire/music`）
音乐获取与电影、剧集、JAV 共用同一套 `libs/acquire` 框架与审批/配额机制：

```mermaid
flowchart LR
    Trigger["触发来源<br/>用户请求 · 关注艺人(ImportList) ·<br/>Flow 轮换 · 歌单同步 · Drop Import"] --> Search["按优先级搜索音源<br/>单曲与整专独立优先级"]
    Search --> Score["libs/acquire/music 候选打分<br/>艺人/专辑/曲目数/时长/版本/音质"]
    Score -->|"高置信度"| Fetch["下载客户端抓取<br/>slskd · deemix · Tidarr · Prowlarr(Usenet/BT) · 可选 music-youtube"]
    Score -->|"存疑"| Park["挂起人工复核"]
    Fetch --> Verify["入库验货<br/>ffprobe 校验 + 时长匹配 + 核心 AcoustID"]
    Verify -->|"通过"| Commit["硬链接/移动入库 + 补全标签与封面 + 拉取 .lrc"]
    Verify -->|"不确定"| Hold["暂存待确认"]
    Verify -->|"损坏/假无损/错曲"| Quar["隔离并写入 Blocklist<br/>后续自动排除"]
```

* **关注艺人 = `ImportList`**：在艺人页点击“关注”即创建一个绑定该艺人的 `ImportList`（`Subject = ArtistID`），提供简明抓取策略（仅追未来新发 / 近一年 / 全部历史；发行类型勾选；Standard 或 Deluxe 版本；可选自动抓热门单曲）。
* **音频质量配置（`QualityProfile`）**：内置音频质量阶梯（`FLAC Hi-Res 24-bit` → `FLAC/ALAC 16-bit` → `MP3/AAC/Opus 320` → `256` → `192` → `128`），支持设定升级截止线与自动音质升级（例如先通过快速源拿到有损立即播放，后台由无损源自动替换升级）。
* **音源、优先级与在线试听**：
  * `plugins/music-sources` 接入 `slskd`（Soulseek，支持 `libs/containers` 托管一键启动、专辑文件夹优先匹配与礼貌限流）、`deemix`（Deezer）、`Tidarr`（Tidal）及用户自托管外部音乐下载服务适配，并通过 `MEDIA_SOURCE_PROVIDER` 提供免登的 Deezer / iTunes 30 秒官方片段试听；
  * 复用既有 `plugins/indexers` 与 `plugins/download-clients` 的 Prowlarr / Newznab / Torznab（音频分类 `3000`，含华语/国际无损 FLAC/CUE 私有 Tracker）、SABnzbd、NZBGet、qBittorrent（整包保种并按需导入）与 rclone 云盘离线下载；
  * 可选 `plugins/music-youtube` 提供纯 Go 多客户端 InnerTube 直连音频流（`MEDIA_SOURCE_PROVIDER` / `MUSIC_PLATFORM`，零宿主机二进制依赖），并提供两个可选容器依赖（用于抗风控音频兜底与 MV 视频流的 `yt-dlp` + Deno 容器，以及自动注入 PO Token 的 `bgutil-pot` 容器）；可选 `plugins/music-netease` 与 `plugins/music-qq` 同样可在各自登录态下提供音频与 MV 流；
  * 管理员可分别设定**单曲**与**整专**的下载源优先级顺序；试听任意未入库曲目并点击“加入曲库”时提供“下完立即切播”或“下完插队下一首”。
* **流媒体 → 永久本地资产闭环**：
  * **一键归档到本地/网盘曲库**：任意在线歌曲、专辑或歌单均提供**「归档到本地曲库」**操作，直接进入 `libs/acquire/music` 抓取管道（按优先级搜索音源 → `ffprobe` + AcoustID 验货 → 落盘到本地或 `rclone` 音乐库）；
  * **自动化无损归档规则**：用户可按需开启**红心歌曲**、**关注艺人**（`ImportList`）或指定**同步歌单**的后台自动入库规则——日常在流媒体轻松发现与点红心，Mavio 在后台结合 `QualityProfile` 静默抓取校验通过的无损拷贝并永久留存，就绪后后续播放自动升级切换至本地无损源。
* **Drop Imports**：支持在 Web 端与桌面端直接拖入本地购买的 `.zip` 或散装音频文件（或配置服务端监控导入文件夹），自动走匹配、验货、打标与入库流程。

---

## 6. 音频分析、播放管线与声学智能

### 6.1 服务端音频传输与核心内嵌 DSP（`libs/media/dsp`）
* **直放与按带宽实时转码**：客户端声明可直放格式（FLAC、ALAC、MP3、AAC、Opus、WAV、OGG 等），服务端优先通过签名 URL + HTTP Range 直放；移动弱网或客户端设置带宽上限时，由 `libs/media/decision` 与 `planner` 实时转码为 Opus 或 AAC，整轨 CUE 曲目按 `CueStart`/`CueEnd` 精确切片输出。
* **全源统一预缓冲管线**：将本地 HTTP Range 预读、`rclone` `BlockCache` 预热与流媒体 URL 预解析及服务端环形缓冲收口为同一套下一首预取引擎，保证本地/云盘/多流媒体混播队列切歌零卡顿。
* **核心内嵌 Rust WASM DSP（`libs/media/dsp`）**：扩展已有 SIMD128 `dsp.wasm` 模块（`wazero`，零 CGO），在一次解码 PCM 遍历中同步计算 EBU R128 积分响度与真实峰值、淡入淡出边界（`FadeInAt` / `FadeOutAt`）、BPM / 节拍 / 能量 / 调性、Chromaprint（AcoustID）声纹与进度条波形峰值——无需安装外部插件即可开箱即用。

### 6.2 神经声学分析（`plugins/audio-analysis`）
可选的 `CGO_ENABLED=0` Go 子进程插件复用 `plugins/speech/ort.go` 的 `purego` 零 CGO ONNX Runtime 加载模式，通过 `TASK_RUNNER` 任务按需下载本地 MusiCNN ONNX 模型，在静默闸门下分析曲库并填充 `AudioAnalysis.Embedding`，赋能四项能力：
1. **Song Radio & Autoplay**：以任意曲目为种子构建无限电台，或在队列播完后按声学特征平滑自动续播；
2. **Bridge Two Songs**：指定首尾两首歌及目标曲数（5–20 首），在声学向量与 BPM 空间中搜索平滑过渡路径生成歌单；
3. **By Ear 探索与声学混音**：按听感相似发现跨艺人的风格聚类歌单；
4. **Smart Repeat（可选）**：基于曲内节拍相似点实现单曲无缝无限循环跳转。

### 6.3 全端统一音频引擎（`AudioEngine`）
各端在现有主应用的播放器模块中独立抽象 `AudioEngine`（与视频渲染管线解耦，支持低功耗后台常驻与系统媒体控制）：

| 平台 | 音频核心实现 | 核心特性 |
| :--- | :--- | :--- |
| **Apple（`libs/apple/MavioPlayer`）** | `AVAudioEngine` 双缓冲流式管线（特殊格式回退 AetherEngine 音频解码） | 真 Gapless、智能 Crossfade、EBU R128 响度归一化、10 段 EQ、AirPlay 2、CarPlay、灵动岛 / Live Activity、`MPNowPlayingInfoCenter` |
| **Android（`libs/android/player`）** | Media3 `ExoPlayer` 音频模式 + 自定义 `AudioProcessor` + `MediaSessionService` | 真 Gapless、智能 Crossfade、响度归一化、10 段 EQ、Android Auto、锁屏/蓝牙歌词与控制 |
| **Desktop（`apps/desktop`）** | `libmpv` 纯音频模式（`--vid=no`、`--gapless-audio=yes`、滤镜链 EQ） | 真 Gapless、10 段 EQ、可选独占音频输出（CoreAudio / WASAPI / PipeWire）、托盘迷你控制、Now Playing / SMTC / MPRIS |
| **Web（`apps/web`）** | Web Audio API 双通道交替管线 + `GainNode` + 10 段 `BiquadFilterNode` | Gapless 衔接、智能 Crossfade、响度归一化、10 段 EQ、Media Session API、全屏音频可视化 |

* **智能预缓存与离线下载（`libs/client-rust`）**：除手动下载专辑、歌单与 Flows 离线收听外，客户端在后台自动预缓存播放队列后续 3–5 首及近期高频曲目，弱网、通勤或读取云盘时切歌零等待；离线产生的 `PlayEvent` 在服务端恢复连接后自动补报。

### 6.4 音乐视频传输与「歌曲 ↔ MV」一体播放
音乐视频沿用既有的音乐平台契约与媒体管线，不另建平行的视频系统：

* **插件侧契约（`mavio.plugin.v1.MusicPlatformService`）与请求头规则**：
  * `MusicPlatformCapabilities.music_video` 按平台声明是否支持 MV 能力；`MusicHeaderRule.kinds` 在 `"audio"` 与 `"image"` 之外正式纳入 `"video"`，使 QQ 音乐（`*.tc.qq.com`、`*.vod2.myqcloud.com`、`ugcbsy.qq.com`）与网易云（`*.vod.126.net`）MV CDN 的 Referer/Origin 防盗链头生效（同时在对应 WASM 插件 `manifest.json` 的 `permissions.http_hosts` 声明所需 API 域名）；
  * `MusicTrack` / `OnlineMusicTrack` 新增可选 `mv_id` 与 `is_video` 字段（`music-qq` 原生 `vid`、`music-netease` 原生 `mvid`、`music-youtube` 原生视频条目）；
  * 新增两个可选 RPC 统一承载平台 MV：`GetMusicVideos(artist_id | track_id | browse_kind)` 返回 `MusicVideoRef`（含 `id`、`title`、`artists`、`cover`、`duration`、清晰度标签及 `kind: mv | live | concert`）；`GetMusicVideoStream(mv_id, max_height)` 返回清晰度档位（`2160p / 1080p / 720p`）、请求头及三种显式交付形态之一：
    1. **`STREAM_KIND_PROGRESSIVE`**：音画合一单直链，走 `/music/video/<grant>` HTTP Range 零落盘直通（适用于 `music-qq` `video.VideoDataServer`、`music-netease` `/api/song/enhance/play/mv/url` 的 MP4 直链）；
    2. **`STREAM_KIND_HLS`**：服务端 `/music/video/<grant>/index.m3u8` 动态改写 Master / Media Playlist 中的子清单与分片 URI，使全部分片继续经由同一 grant 与插件出口代理转发，避免 CORS 拦截与 IP 绑定 403（亦作为 `music-youtube` 未部署 `yt-dlp` 容器时的纯 Go InnerTube `IOS` / `VISIONOS` 基础 MV 播放链路）；
    3. **`STREAM_KIND_DASH_SEPARATE`**：返回分离的 `video_url` + `audio_url`（含编码/容器参数），用于启用可选 `yt-dlp` + Deno 容器后的 YouTube 1080p/4K VP9/AV1 音画分离流；服务端生成指向两个子 grant 的轻量本地 HLS/DASH 清单供 Web MSE、AVPlayer、ExoPlayer 与 libmpv 免转码同步播放（客户端需要单渐进流时按需走 `ffmpeg -c copy` 流式封装）。
* **客户端侧契约（`mavio.music.v1.MusicDiscoverService`）**：
  * 全端客户端只消费 `mavio.music.v1`（不直连 `plugin/v1`）：扩展 `OnlineMusicPlatform.supports_music_video`、`OnlineMusicTrack.{mv_id, is_video, local_mv_item_id}`、`OnlineMusicVideo` 消息、`SearchOnlineMusicRichResponse` 与 `GetOnlineArtistResponse` 的 `videos` 列表，在 `MusicSection.kind`、`OnlineMusicSection.kind` 及发现首页 `kindOrder` 白名单加入 `"music_videos"`，并新增 `ListOnlineMusicVideos` 与 `ResolveOnlineMusicVideo`（结合音源优先级与 `user.CanAccess(&mvItem)` 校验：命中已授权的本地高清 MV 时优先返回 `local_item_id` 走 `PlaybackService`，否则签发 `/music/video/<grant>`）。
* **服务端视频代理（`/music/video/<grant>`）与资源防护**：
  * 复用 `/music/stream/<grant>` 的签名授权、SSRF 防护、插件代理路由与跨主机敏感头剥离，但**严禁**写入音频磁盘缓存、**严禁**启动 `musicStreamBuffer` 整文件预下载、**严禁**执行下一首 MV 视频预取；
  * 采用绑定 `r.Context()` 的纯流式背压转发（客户端关闭连接或切回音频时立即断开上游 TCP），并限制每个 `(user_id, device_id)` 至多 2–3 条活跃视频代理连接（签发新 MV 自动吊销上一支 MV 的活跃上游流）。本地 `KindMusicVideo` 条目直接走 `PlaybackService`（直放或 HLS）。
* **播放页内无缝「歌曲 ↔ MV」切换与统一媒体协调器**：
  * **标准 MV（2–10 分钟）**：在 `FullPlayer` 顶部提供 `歌曲 | MV` 切换开关（当前曲目存在可访问的关联本地或平台 MV 时显示），无需离开音乐模式，保留当前播放队列、红心与热评；
  * **单点 `MusicPlaybackCoordinator`**：在 iOS（`MPNowPlayingInfoCenter` / `AVAudioSession`）与 Android（`MediaSessionService`）上由统一协调器单点持有系统媒体会话，避免切入 MV 暂停 `AudioEngine` 时锁屏卡片、灵动岛与蓝牙控制闪断，且未开画中画时按下锁屏键自动无感保持后台音频续播；
  * **智能进度衔接与收起策略**：音频与 MV 互切时，若 `|音频时长 - MV 时长| <= 5s` 则自动同步当前播放进度，否则从 `0:00` 起播以防跳过剧情前奏。收起 `FullPlayer` 回到 Mini Player 时，同步版 MV（`<= 5s`）平滑切回音频；剧情版 MV（`> 5s`）收起则默认进入小窗画中画 PiP（或保持当前 MV 音轨后台续播）而不重置进度，仅在用户显式点击顶部 `歌曲` 开关时才切回录音室音频 `0:00`；
  * **队列续播**：当 `PlayQueue.PlaybackMode == "mv"`（从 MV 频道或 MV 列表发起）时自动连播下一首 MV，而在普通歌曲队列中切至下一首自动回到音频模式。
* **长篇演唱会与 Live 蓝光（>15 分钟）**：直接挂载主应用成熟的影视播放器内核（Web 端 `PlaybackService` + `JASSUB` ASS 字幕渲染，Native 端 `AetherEngine` / `libmpv` + `libass`）承载多音轨、ASS/SRT 字幕、画质、章节跳转与断点续播，仅将路由与返回栈保留在 `/music/*` 空间内，不在 `FullPlayer` 中重复实现第二套字幕与音轨管线。

---

## 7. 全端主应用音乐融合体验

音乐直接融入现有各端主应用，由统一的共享音乐状态机（`libs/client-rust` 与 `libs/client-ts`）与设计系统（`libs/design`）驱动，无需维护第二套 App。

### 7.1 设计系统扩展（`libs/design`）
* **封面驱动沉浸主题（Cover-Driven Palette）**：封面主色与满足 WCAG AA 对比度的前景色板在服务端缓存封面时由 `libs/imaging/imgdsp`（`imgdsp.wasm`）一次性提取并随条目元数据下发，全端播放页、专辑页与全屏沉浸听歌模式渲染效果完全一致且冷启动零开销。
* **统一音乐组件规范**：
  * **全局迷你播放条（Mini Player）**：封面、曲名/艺人、播放/暂停、下一首与细进度条；触屏支持左右滑动切歌、上滑展开全屏播放页；
  * **正在播放与全屏沉浸听歌模式（Listening Mode）**：封面主视觉（含采样率/位深/编码徽标、波形进度条、响度、EQ、设备接力、Jam 入口）、**逐字卡拉 OK 歌词**（支持 ELRC/TTML 逐字推进、领唱/和声对齐、双语翻译行、点句跳转）与可拖拽排序的播放队列；
  * **高密度曲目表**：桌面支持多选（Cmd/Ctrl、Shift）与右键批处理、分碟标题、ListenBrainz 热度火焰、来源标记（本地 / 云盘 / 试听 / 好友）；
  * **Flows 编辑器与 Bridge 构建器**：滑块调节配比、实时预览与一键保存。

### 7.2 各端主应用中的独立音乐空间
每个 Mavio 主应用均在导航栏左上角采用紧凑方形 **M** 图标，并在语音助手左侧提供 **模式切换弹出菜单按钮（`影视` · `音乐` · `相册`）**（点开三选一菜单切换当前服务端可用的媒体空间；[相册 §7.1](photos.zh-CN.md#71-三选一空间弹出菜单与相册导航)）。只要服务端存在音乐库（`LibraryKind.MUSIC`）、音乐视频库（`LibraryKind.MUSIC_VIDEOS`）或任意已启用的音乐流媒体插件，音乐入口即解锁可用。切入音乐模式后，侧边栏（及手机端底部标签栏）完整切换为独立音乐空间，无需维护第二套 App；与此同时，影视模式的侧边栏、首页推荐行、全局 `HubContinueWatching`、影视 `Hero` 巨幕轮播、影视搜索与 Apple TV `Top Shelf` 统一排除 `LibraryKind.MUSIC` 与 `LibraryKind.MUSIC_VIDEOS`（分阶段迁移期间按客户端能力位渐进启用，确保尚未升级的原生端不丢失本地 MV 入口），将未看完的演唱会与 MV 断点续播收口至音乐模式的 `/music/videos` 与 `/music` 最近播放行：

* **全源统一音乐搜索（`⌘K` / `/music/search`）**：并行检索本地/网盘音乐与 MV 曲库及全部已启用流媒体插件，覆盖单曲、艺人、专辑、歌单与音乐视频五维结果；顶部来源胶囊可在 **全部 / 本地与网盘 / QQ 音乐 / 网易云 / YouTube Music** 间切换，同一曲目自动去重聚合，已入库曲目标注**本地**无损徽章，存在伴生视频时标注 **MV** 徽章。
* **发现首页（`/music`）与通用频道浏览（`/music/browse/$pluginId/$page`）**：经由 `CAPABILITY_MUSIC_PLATFORM`（`MusicPlatformService`）聚合流媒体发现与统一听歌历史——涵盖封面动态取色的**每日推荐黑胶 Hero 大卡**、全源**最近播放**（合并本地/网盘与流媒体 `PlayEvent`）、**推荐歌单**、**新碟上架**、16:9 **热门 MV 与新发视频**货架（点击直接进入 MV 模式播放）、**精选频道**（通过 `links` 与 `more_page` 承载插件自定义频道页，无需改动客户端路由）、**电台与私人 FM**（支持 `StationNext` 无限连播）与轮换 **Flows**。封面 URL 支持 `{size}` 动态尺寸模板，客户端按卡片/列表/全屏尺寸按需填充（对 `y.gtimg.cn` 自动吸附到 `150/300/500/800` 合法档位）。
* **榜单与电台（`/music/charts`）**：聚合各平台热门榜单、私人 FM / 风格电台及声学 **Song Radio**。
* **音乐视频（`/music/videos`）**：当存在本地 `LibraryKind.MUSIC_VIDEOS` 媒体库或任意支持 MV 能力的流媒体插件时，在音乐侧边栏呈现；聚合本地 MV 与演唱会（标注**本地**徽章）以及平台 MV 榜单与精选视频，以 16:9 网格展示并标注清晰度与类型标签（`MV` / `Live` / `演唱会`）。
* **融合式「我的曲库」（`/music/library`）**：回归音乐本身的一级维度——**歌曲**、**专辑**、**艺人**、**MV**、**文件夹**与**声学桥接**（双曲桥接、按听感找相似）——顶部通过单一来源范围切换 **全部 / 本地与网盘 / 已收藏流媒体**（多用户服务器同时支持“我的曲库 / 全服曲库”视角）；单曲级收藏与完整专辑收藏严格分离，零散红心单曲不污染“专辑”网格；艺人页自动聚合本地 MV（带**本地**徽章）与平台在线 MV 为统一的 MV 货架。
* **统一「我喜欢的音乐」（`/music/liked`）与侧边栏歌单分组**：
  * **我喜欢的音乐**合并本地/网盘红心与各流媒体平台喜欢，支持来源筛选、批量红心回显（`CheckOnlineLiked`）与一键归档到本地无损；
  * **侧边栏歌单**清晰划分为三组可折叠分组：**Mavio 歌单**（支持跨源混编的原生歌单、智能歌单 / `.nsp` 导入与轮换 Flows）、**我的歌单**（各平台同步的自建歌单，带来源角标并直接写回原平台的新建 / 重命名 / 删除 / 增删曲目）与**收藏的歌单**（各平台收藏的他人歌单）。任意上游写操作返回 `Unauthenticated` 时就地弹出该平台扫码/账号登录面板；匹配到本地无损的曲目优先由智能音源路由器播放本地文件，无音源曲目先尝试跨平台自动换源救活，无法救活时再置灰跳过。
* **Web（`apps/web`）**：内容区专属的无边框 Liquid Glass **底部播放条**（采用独立静态 GPU 玻璃底板防止滚动透闪），涵盖封面悬停上滑箭头入口、对称 5 键居中播控——左侧为三态合一**播放模式**按钮（`顺序播放（顺序循环） / 单曲循环 / 随机播放`，静默态不高亮）、中间为 `上一首 / 播放暂停 / 下一首`、右侧为纯弹出式**音量浮窗**按钮——下嵌低音联动**彗星烟雾进度条**，最右侧精简为**歌词**与无边框 Liquid Glass 侧滑**播放列表浮窗**入口；展开进入支持上滑弹出与顶部下拉关闭的**正在播放**全屏层——内含封面主色驱动的 WebGL **流光雾境**动态背景、顶部内联 **`歌曲 | MV`** 切换（不离队列直接内嵌播放本地/在线 MV 并支持可选画中画 PiP）、可切换的**封面 / 黑胶唱机 / 磁带机**拟态展示（3D 倾斜反光、暂停呼吸缩放、横向拖拽切歌）、一致的居中 5 键播控（含深色磨砂音量浮窗）、无边框大字**歌词**（逐字卡拉 OK、双语翻译与罗马音）、全屏**舞台**（**流光 / 云阶 / 倾诉**三种动效 + 星火粒子 + 间奏三点呼吸）、沉浸**封面墙**、**待播队列**与无边框**歌曲热评**（支持发评与点赞）。在音乐模式之外启动视频播放时自动暂停音频。
* **macOS（`apps/macos`）与 Desktop（`apps/desktop`）**：悬浮 Mini Player、侧滑队列/歌词面板、支持内联「歌曲 ↔ MV」切换与画中画的全屏沉浸听歌模式（Desktop 在 `FullPlayer` 切入 MV 时局部关闭 WebGL 流光雾境背景遮罩以露出 `ui.NativeVideo`，并与纯音频 `libmpv` 互斥；macOS 在 `FullPlayer` 内嵌 `AVPlayerView` / `AetherEngine` 图层而非弹出独立影视窗口），同时内置菜单栏 / 系统托盘迷你播放弹窗、全局媒体快捷键、10 段 EQ 浮窗与 CoreAudio / WASAPI / PipeWire 独占音频输出。
* **iOS / iPadOS（`apps/ios`）与 Android（`apps/android`）**：顶栏影视/音乐切换按钮使底部标签栏在影视与音乐两套目的地间切换；播放音频后，悬浮玻璃 Mini Player 贴合在标签栏上方，上滑无缝展开全屏播放 Sheet（支持内联「歌曲 ↔ MV」切换、画中画及 `MusicPlaybackCoordinator` 单点锁屏保活），与影视播放器互斥；原生 **CarPlay**、**Android Auto**、灵动岛 / 锁屏 Live Activity、桌面小组件与沉浸媒体通知直接集成在现有移动主应用中。出于行车安全规范，**CarPlay** 与 **Android Auto** 严格禁止视频画面播放，点选 MV 条目时按确定性降级链输出纯音频：优先播关联录音室单曲；若为无关联单曲的本地/网盘 `KindMusicVideo` 演唱会或现场，走服务端实时 Opus/AAC 纯音频转码（绝不在车载蜂窝网拉取 4K 原视频再端侧丢帧）；若为无关联单曲的在线平台 MV，`music-youtube` 直调 `GetMusicStream(video_id)`，而 `music-qq`（`vid`）与 `music-netease`（`mvid`）经 `/music/stream/<grant>` 流式解复用（`ffmpeg -vn -c:a copy`）或触发跨平台音频换源（均不可用时置灰跳过）。
* **电视端（`apps/tvos`、`apps/android-tv` 及各端 TV 模式）**：遥控器焦点优化为大封面与 16:9 MV 横向货架；播放进入**客厅全屏听歌模式（Listening Room）**——同时支持动态封面流体背景 + 3 米可读大号逐字歌词以及全屏 MV 连续播放、可选音频律动可视化与底部队列浮层，播放期间保持屏幕常亮。进入全屏 MV 模式时默认隐藏全屏流体歌词以防遮挡 MV 内嵌字幕，按遥控器下键可在底部轻量播控栏一键开关单行字幕式歌词或切回纯听歌模式。

---

## 8. 社交、助手与开放生态

* **Music Jam（多人协作点歌房）**：基于 `mavio.music.v1.MusicJamService` 提供音频协作房间。房主发起 Jam 后，服务器成员或持 6 位访客码的外部嘉宾可共同向队列点歌、投票/重排并在各自设备同步收听。在 Jam 房间内，主时间轴（`current_index`、`position_ms`）严格锚定队列条目的固有媒体形态：曲目条目仅在伴生 MV 与音频时长差 `<= 5s` 时允许成员各自本地切画面，时长不等的剧情版 MV 或演唱会须作为独立 MV 条目入队同步。
* **好友在听与 Blend（`mavio.dev`）**：复用 `apps/website` 的 `FriendService` 与 `NoticeHub`，提供默认关闭的“共享正在听”开关；互为好友的用户可查看彼此在听状态、近 30 天常听，自动生成基于本地曲库交集的 **Blend 双人歌单**，并对好友已授权共享的音乐库支持跨服播放或一键请求入库。
* **Mavio 助手（`libs/intent`、`plugins/speech` & `plugins/ai`）**：
  * **快速路径与语音**：扩展 `libs/intent` 多语言语法（端侧与 `plugins/speech` 语音会话共用），无需 AI 即可响应“播放某歌手/专辑/歌单”“开启这首歌的电台”“下一首”“收藏这首歌”“加到某歌单”“单曲循环/随机播放”“请求某歌手的新专辑”；
  * **AI 路径（`plugins/ai`）**：新增服务端音乐工具 `search_music`、`create_smart_playlist`、`create_flow`、`bridge_tracks`、`get_listening_stats`，支持自然语言编排歌单与 Flows。
* **OpenSubsonic 与 Scrobble**：
  * 可选 `plugins/subsonic` 通过 `HTTP_HANDLER` 暴露 OpenSubsonic API（含 `sonicSimilarity` 声学相似、`getLyricsBySongId` 逐字歌词、`savePlayQueue`/`getPlayQueue` 跨设备队列与智能歌单），兼容 Symfonium、Feishin、Amperfy、Music Assistant 等成熟生态；
  * `plugins/music-listenbrainz` 订阅播放事件与红心反馈，按用户凭据（支持自定义兼容 `baseUrl`）异步投递 ListenBrainz `playing_now`、完播 Scrobble 与 `recording-feedback`。

---

## 9. 分阶段落地计划

音乐功能按 [路线图](roadmap.zh-CN.md) 拆分为 4 个增量阶段，自底向上推进：

| 阶段 | 主题 | 核心范围 |
| :--- | :--- | :--- |
| **P38** | 音乐领域、扫描与基础播放 | 扩展 `libs/naming`、`libs/release`、`libs/metadata`（CUE 整轨、TTML/ELRC 歌词、`wazero` Rust `lofty` 无损标签读写）；领域与双数据库迁移；`CATEGORY_MUSIC`；`scraper-musicbrainz` 镜像池升级；`plugins/lyrics`；核心内嵌 `libs/media/dsp`（响度/`LoudnessEdges`/BPM/Chromaprint/波形峰值）；`libs/imaging/imgdsp` 封面取色；`playback.v1` 持久队列、`library.v1` 智能歌单、`mavio.music.v1`；音频直放与实时转码 |
| **P39** | 发现、Flows、Scrobble 与获取 | `plugins/music-deezer`、`plugins/music-apple`、`plugins/music-spotify`（Deezer 免登全球榜单/编辑歌单、Apple Music / iTunes 榜单、Spotify 歌单与曲库发现，跨源路由播放）、`plugins/music-listenbrainz`（个人听歌引擎：Weekly Jams / Exploration、音乐邻居、红心/播放双向同步与 MBID Mapper）、独立播放平台插件（`plugins/music-tidal` Hi-Res FLAC 直连播放、`plugins/music-youtube`、`plugins/music-netease`、`plugins/music-qq`——每平台统一代理与扫码/设备码/Cookie 登录，覆盖发现、歌单、中文元数据、逐字双语歌词、MV 与播放流）、`scraper-musicbrainz` 图谱深化（aliases / url-rels / release-groups / credits）、`libs/acquire/music`（音质配置、打分/复核/隔离、Drop Imports、关注艺人）、`plugins/music-sources`（slskd 容器 / deemix / Tidarr / Prowlarr 与官方片段试听）、Flows 与智能歌单（`.nsp`/M3U/多平台导入） |
| **P40** | 全端主应用音乐融合 | `libs/client-rust` & `libs/client-ts` 音乐核心（持久队列、预缓存、离线、歌词）、`libs/design` 音乐 tokens（直接消费服务端封面色板）、全端 `AudioEngine`（Gapless/智能 Crossfade/响度/10 段 EQ）、主应用音乐空间、常驻 Mini Player、全屏沉浸听歌模式、CarPlay / Android Auto / Live Activity / 小组件 / 托盘控制与电视客厅全屏歌词 |
| **P41** | 声学智能、社交与开放生态 | 可选 `plugins/audio-analysis`（`CGO_ENABLED=0` Go + `purego` ONNX MusiCNN：Song Radio、Bridge Two Songs、By Ear、可选 Smart Repeat）、`Music Jam`、`mavio.dev` 好友在听与 Blend、`libs/intent`、`plugins/speech` & `plugins/ai` 音乐工具、可选 `plugins/subsonic` |

### 9.1 本地曲库与流媒体融合演进阶段

在 P38–P41 基础上，以“作品为中心”的本地/网盘与流媒体深度融合按三个增量阶段落地：

| 阶段 | 核心目标 | 关键交付 |
| :--- | :--- | :--- |
| **阶段 A** | 体验层统一与全源听歌记忆 | `/music/search` 本地 + 流媒体并行搜索与同曲去重；`/music/liked` 合并本地红心与流媒体喜欢；侧边栏新增 **Mavio 歌单**分组（混编/智能/Flows）与平台歌单并列；全源统一 `PlayEvent` 记录与跨源最近播放；不可播放曲目自动跨源换源救活 |
| **阶段 B** | 智能音源路由与跨源混合歌单 | `/settings/music` 音源优先级策略配置（`本地无损 → 网盘 → 流媒体`）；基于 `TrackRef` 的 Mavio 跨源混合歌单；统一艺人/专辑聚合视图与**可用音源版本**切换；本地/网盘播放自动按需补齐流媒体逐字双语歌词与热评 |
| **阶段 C** | 流媒体 → 永久本地资产闭环 | 任意在线歌曲、专辑与歌单接入 `libs/acquire/music` 的**一键归档到本地**；可选的红心歌曲 / 关注艺人 / 同步歌单自动无损入库规则；本地、网盘与流媒体统一的下一首预缓冲管线 |

### 9.2 音乐视频融合演进阶段

将本地 `LibraryKind.MusicVideos` 媒体库与在线平台 MV 统一收口进音乐领域，按三个增量阶段平稳推进，确保未升级客户端零功能断档：

| 阶段 | 核心目标 | 关键交付 |
| :--- | :--- | :--- |
| **第一阶段** | 核心契约锁定、本地 MV 扫描与 Web 融合 | 一次性定稿跨阶段核心表结构与契约：`TrackSourceMapping` 五元组唯一索引（含 `media_type` 与 `plugin_id = "local"`）、`UserLibraryEntry` 支持 `KindMusicVideo`、`PlayEvent.content_kind`、`PlayQueue`/`QueueEntry` 播放形态字段及 `mavio.music.v1` 全套 MV 消息（`OnlineMusicVideo`、`ListOnlineMusicVideos`、`ResolveOnlineMusicVideo`、`"music_videos"` 首页区块）；在 `libs/naming/music.go` 新增 `ParseMusicVideoPath`、开启 `LibraryKind.MusicVideos` 名称与艺人父目录解析、从 NFO/文件名生成 `CreditArtist` `Person` 边、在 `LibraryMatcher` 建 `KindMusicVideo` 倒排索引并接入 `user.CanAccess` 权限校验、云盘 MV 库默认关闭后台 Trickplay/章节抽帧、在 `plugins/scraper-theaudiodb` 声明 `MEDIA_KIND_MUSIC_VIDEO`；Web 端将 `LibraryKind.MUSIC_VIDEOS` 迁入音乐模式（服务端全局影视 `HubContinueWatching` / `Hero` 按客户端能力位渐进过滤，避免未升级原生端丢失入口），在 Web `FullPlayer` 内嵌本地 MV「歌曲 ↔ MV」播放并在 `/music/*` 挂载影视播放器内核承载 >15 分钟演唱会；同步更新配套规范文档（`docs/domain*.md`、`docs/clients*.md`、`docs/plugins*.md`、`docs/tv*.md`） |
| **第二阶段** | 流媒体 MV 契约与全源聚合 | 扩展 `MusicPlatformService`（`music_video` 能力、`MusicHeaderRule.kinds` 纳入 `"video"`、`mv_id` / `is_video`、`GetMusicVideos`、`GetMusicVideoStream` 支持 Progressive / HLS / Split DASH 三形态）；实现 `/music/video/<grant>` 服务端流式代理（禁音频磁盘缓存、禁 `musicStreamBuffer`、禁视频预取、HLS 清单改写、Split DASH 本地清单/`-c copy` 封装、单设备并发流配额）；打通 `plugins/music-youtube`（纯 Go InnerTube HLS 基础链路 + `yt-dlp` 容器 1080p/4K 分离流）、`plugins/music-qq`（`vid` / `video.VideoDataServer`）与 `plugins/music-netease`（`mvid` / MV 直链接口）；在艺人页、`/music/videos`、发现页与全局搜索中聚合本地与在线 MV |
| **第三阶段** | 全端原生 MV、TV 与车载安全兜底 | 在 `libs/client-rust` 及 Apple / Android / Desktop 客户端对齐 MV 播放状态、「歌曲 ↔ MV」衔接、`MusicPlaybackCoordinator` 锁屏保活与混合队列（Desktop `FullPlayer` `ui.NativeVideo` 局部打孔、macOS 内联 `AVPlayerView`/`AetherEngine`），同步在这些客户端的影视侧边栏与 Apple TV `Top Shelf` 排除 `MUSIC_VIDEOS`；补齐电视端客厅全屏 MV 连播（默认隐藏大字歌词，底部栏可切单行歌词）；在 CarPlay 与 Android Auto 强制落实行车安全纯音频降级链（录音室单曲 → 服务端纯音频转码 / `ffmpeg -vn -c:a copy` / 跨平台音频换源） |

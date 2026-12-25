# Mavio 的音乐

> [English](music.md) | 简体中文

> 相关文档：[架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [插件平台](plugins.zh-CN.md) · [客户端](clients.zh-CN.md) · [电视端](tv.zh-CN.md) · [助手](assistant.zh-CN.md) · [mavio.dev](mavio-dev.zh-CN.md) · [路线图](roadmap.zh-CN.md)

> 音乐是与电影、剧集、JAV 并列的一等媒体领域：涵盖本地与云盘曲库扫描、整轨 CUE、MusicBrainz 元数据与逐字歌词、个性化发现与 Flows 轮换歌单、多源音乐获取与验货入库、声学分析、专业音频播放引擎，以及覆盖全平台的双形态客户端——既自然融入现有各端主应用，又提供面向纯粹听歌体验的独立音乐 UI（**Mavio Music**）。本设计综合借鉴了 Aurral 的流媒体发现体验与 DroppedNeedle 的严谨曲库工程，在 [路线图](roadmap.zh-CN.md) 的 P38 至 P42 阶段落地。

---

## 1. 原则与定位

* **一套底座，双向融合。** 音乐复用 Mavio 既有的 `Item` 树、`core.Storage`（本地磁盘与 `rclone` 云盘）、`libs/acquire` 获取引擎、`ImportList` 关注机制、`MetadataCandidate` 复核、`RequestService` 审批与配额、`libs/plugin` 双运行时、`mavio.dev` 好友与中继，以及 `libs/client-rust` 全端共享核心，不另起平行服务端。
* **轻量零 CGO 核心 + Rust WASM SIMD128 加速。** 服务端与全部第一方插件均保持 `CGO_ENABLED=0` 的纯 Go 二进制交付。音视频/图像 DSP 热路径与跨格式无损音频标签解析以 Rust WASM 模块运行在 `wazero` 中（`libs/media/dsp`、`libs/imaging/imgdsp`、`lofty`）；外部站点、可选神经网络推理与第三方生态（镜像元数据、多源歌词、slskd/deemix/Tidarr 音源、yt-dlp 试听、`purego` 零 CGO ONNX MusiCNN 声学嵌入、OpenSubsonic 兼容网关、Last.fm/ListenBrainz Scrobbler）通过 Go 插件与可选容器依赖交付。
* **默认不改动用户文件。** 音乐库扫描以只读方式识别内嵌标签、目录结构、封面、歌词与 `.cue` 分轨；带预览和撤销的 Picard 风格标签与命名整理默认关闭，仅由管理员显式开启。
* **流媒体级发现 + 严谨入库验货。** 用每日混音、每周精选、榜单、Flows 自动轮换歌单与可选无缝试听降低使用门槛；同时用候选打分、人工复核、坏源隔离与 AcoustID 声纹保证曲库质量。
* **主应用融合 + 独立音乐 UI。** 现有全端主应用内无缝支持音乐浏览、后台迷你播放条与客厅全屏听歌；同时基于同一份共享核心与平台共享音乐组件，提供独立、纯粹的 **Mavio Music** 体验（Web `/music` 独立 PWA 及各平台独立薄壳 App）。
* **商店合规与默认隐私。** 遵循[客户端](clients.zh-CN.md)与[架构](architecture.zh-CN.md)原则：无遥测、好友在听默认关闭；商店版客户端及独立移动音乐 App 不包含下载器、索引器与代理等管理界面。

---

## 2. 总体架构与模块边界

音乐能力在现有分层中按依赖方向展开，遵守 `.golangci.yml` 的 depguard 规则：

```mermaid
flowchart TB
    subgraph Clients["双形态客户端（共享核心 + 共享音乐组件）"]
        MainApps["现有全端主应用<br/>Web · iOS · tvOS · macOS · Android · Android TV · Desktop"]
        MusicApps["独立音乐 UI（Mavio Music）<br/>Web /music PWA · ios-music · macos-music · android-music · desktop-music"]
        SharedUI["共享音乐表现层<br/>libs/design(music tokens) · music-ui-web · MavioMusic* · android/music-ui"]
        SharedCore["libs/client-rust（队列/离线/预缓存/歌词/Jam） & libs/client-ts"]
        MainApps --> SharedUI
        MusicApps --> SharedUI
        SharedUI --> SharedCore
    end

    subgraph Server["Mavio 服务端（apps/server，CGO_ENABLED=0）"]
        RPC["Connect API: music/v1 · playback/v1 · library/v1 · hub/v1 · acquisition/v1"]
        HTTP["HTTP 媒体流: Range 直放 · 实时音频转码 · 封面 · 插件路由"]
        Core["libs/core · libs/store(SQLite+PG) · libs/library · libs/media(dsp.wasm) · libs/imaging(imgdsp.wasm) · libs/acquire"]
        MusicLib["libs/music（纯函数：发布名解析/曲目打分/CUE 分轨）"]
        RPC & HTTP --> Core --> MusicLib
    end

    subgraph Plugins["第一方音乐插件（Go WASM / Go 进程 / 容器依赖）"]
        P_MB["scraper-musicbrainz（镜像池）<br/>scraper-theaudiodb · scraper-fanart（IMAGE_PROVIDER）"]
        P_Disc["music-discover（WASM：ListenBrainz/榜单/演出）<br/>lyrics（WASM：LRCLIB 及多源歌词）"]
        P_Src["music-sources（进程：slskd[容器]/deemix/Tidarr）<br/>music-preview（可选进程：yt-dlp/Deezer 试听）"]
        P_Audio["audio-analysis（可选 Go 进程：purego ONNX MusiCNN）<br/>subsonic（进程：OpenSubsonic 兼容网关）<br/>scrobbler（WASM：ListenBrainz/Last.fm）"]
    end

    subgraph Cloud["mavio.dev"]
        Friend["FriendService：好友在听 · Blend 歌单"]
        Relay["apps/relay：远程中转"]
    end

    SharedCore -->|"Connect / HTTP"| RPC & HTTP
    Core <-->|"libs/plugin"| Plugins
    Server <-->|"JWT / WS"| Cloud
```

### 2.1 新增与扩展的仓库模块

| 模块 | 类型 | 职责 |
| :--- | :--- | :--- |
| `libs/music` | Go 纯函数库（仅依赖 `libs/core`） | 音乐发布名与目录解析、专辑/曲目候选匹配打分、`.cue` 整轨解析（含多编码探测）、发行类型与版本识别 |
| `libs/proto/mavio/music/v1/` | Protobuf 契约（`edition = "2023"`） | `MusicService`、`PlayQueueService`、`FlowService`、`SmartPlaylistService`、`MusicJamService`、`MusicStatsService` |
| `libs/metadata` | 扩展现有库（+ Rust WASM `lofty`） | 扩展 [lyrics.go](../libs/metadata/lyrics.go) 支持 TTML 逐字歌词、领唱/和声标记与翻译行；通过 `wazero` 运行 Rust `lofty` WASM 模块实现跨格式（FLAC、ID3v2.4、MP4、Opus、APE、DSF）音频标签读取与无损保真写回 |
| `libs/media` 与 `libs/media/dsp` | 扩展媒体管线（+ Rust WASM SIMD128） | 扩展已有 `dsp.wasm` 一次遍历完成 EBU R128 响度 + 淡入淡出边界（`LoudnessEdges`）、BPM/节拍/能量/调性、Chromaprint（AcoustID）声纹与波形峰值提取；纯音频直放与 Opus/AAC/FLAC 实时转码决策与规划 |
| `libs/imaging` 与 `libs/imaging/imgdsp` | 扩展图像管线（+ Rust WASM SIMD128） | 在 `imgdsp.wasm` 缩放封面图时同步提取封面主色与 WCAG AA 安全前景色板并缓存，供全端直接消费 |
| `libs/acquire/music` | 扩展现有获取引擎 | 专辑与单曲的决策、候选打分、音质升级、挂起复核、坏源隔离、Drop Imports 与音乐文件命名归档 |
| `plugins/scraper-musicbrainz` | 升级现有 WASM 插件（`CATEGORY_METADATA`，音乐 `metadataKinds`） | 默认接入公共只读镜像池，支持切换官方服务、自建镜像或自定义静态目录，内置全局请求预算控制 |
| `plugins/lyrics` | 新增 WASM 插件（`CATEGORY_MUSIC`，`LYRICS_PROVIDER`） | 多源同步/逐字歌词聚合插件（首发内置 LRCLIB，后续平滑扩展更多歌词源），按媒体库设置自动落盘 `.lrc` / `.elrc` |
| `plugins/music-discover` | 新增 WASM 插件（`CATEGORY_MUSIC`，`DISCOVERY_PROVIDER`、`LIST_PROVIDER`、`GENRE_PROVIDER`） | 聚合 ListenBrainz（相似艺人、曲目热度、每周精选、新发行）、Apple Music RSS / iTunes 榜单及可选演出信息 |
| `plugins/music-sources` | 新增 Go 进程插件（`CATEGORY_MUSIC`，`INDEXER_PROVIDER`、`DOWNLOAD_CLIENT_PROVIDER`） | 对接 `slskd`（支持声明为 `libs/containers` 托管容器）、`deemix` 与 `Tidarr` |
| `plugins/music-preview` | 可选 Go 进程插件（`CATEGORY_MUSIC`，`MEDIA_SOURCE_PROVIDER`） | 为未入库曲目提供零落盘完整试听（`yt-dlp` 代理）与 30 秒片段回退（Deezer / iTunes）；仅负责试听，不承担下载 |
| `plugins/audio-analysis` | 可选 Go 进程插件（`CATEGORY_MUSIC`，`EVENT_CONSUMER`、`TASK_RUNNER` + 宿主 API） | `CGO_ENABLED=0` Go 子进程插件，复用 `plugins/speech/ort.go` 模式通过 `purego` 按需加载 ONNX Runtime 运行本地 MusiCNN 声学嵌入模型，驱动 Song Radio、Bridge Two Songs、By Ear 与 Smart Repeat |
| `plugins/subsonic` | 新增 Go 进程插件（`CATEGORY_MUSIC`，`HTTP_HANDLER` + 宿主 API） | 提供 OpenSubsonic 兼容 API，支持第三方音乐客户端与车载生态 |
| `plugins/scrobbler` | 新增 WASM 插件（`CATEGORY_MUSIC`，`EVENT_CONSUMER`） | 订阅 `track.played` 事件，按用户凭据投递至 ListenBrainz、Last.fm 或 Webhook |

> P38 在 `libs/proto/mavio/plugin/v1/plugin.proto` 中新增 `CATEGORY_MUSIC`，使各客户端将音乐专有插件与通用元数据刮削器清晰分组。单源元数据/图片插件沿用 `scraper-<source>` 前缀（`scraper-musicbrainz`、`scraper-theaudiodb`、`scraper-fanart`）并声明精确的音乐 `metadataKinds`；多源聚合或领域能力插件统一使用领域名词（`lyrics`、`music-discover`、`music-sources`、`music-preview`、`audio-analysis`、`subsonic`、`scrobbler`）。

---

## 3. 领域模型与存储扩展（`libs/core` & `libs/store`）

所有存储变更均以 `libs/store/internal/ent/schema` 为单一事实来源，生成 SQLite 与 PostgreSQL 双迁移并通过双方言一致性测试。

### 3.1 复用现有领域模型
* **媒体库与层级**：沿用 `LibraryKind.Music` 与 `music_artist → music_album → track` 层级（`ParentIndexNumber` 为碟号，`IndexNumber` 为曲号）；`music_video` 作为艺人或曲目的关联条目。
* **厂牌与署名**：唱片厂牌复用 `Studio` 实体（`StudioKind = label`）；主艺人、专辑艺人、作曲、作词、指挥、演奏、制作人复用 `Person` 与 `Credit`。
* **外部 ID**：沿用 `musicbrainz_artist`、`musicbrainz_album_artist`、`musicbrainz_album`、`musicbrainz_release_group`、`musicbrainz_track`，新增 `isrc`、`acoustid`、`discogs_release`、`deezer_id`、`spotify_id`。

### 3.2 增量实体与字段

| 实体 / 扩展点 | 字段与语义 |
| :--- | :--- |
| **`Item`（音乐字段）** | `ReleaseType`（`album`、`ep`、`single`、`live`、`compilation`、`soundtrack`、`remix`）、`ReleaseEdition`（如 `Standard`、`Deluxe`、`Remastered`）、`CatalogNumber`、`DiscSubtitle`、`ISRC`、`AudioFingerprint`（Chromaprint）、`Popularity`（ListenBrainz 听众数与相对热度，用于标出专辑热门曲目火焰）、`Temporary`（标记属于 Flow 临时区的曲目） |
| **`MediaSource`（整轨分轨）** | `CueStart`、`CueEnd`（可选起止偏移）：同一物理整轨文件（如 `.flac` + `.cue`）映射为多个逻辑 `track` 的 `MediaSource`，互不重复存储音频字节 |
| **`AudioAnalysis`** | 关联 `Item`：`Loudness`（LUFS）、`TruePeak`（dBTP）、`FadeInAt`、`FadeOutAt`（智能淡入淡出边界）、`BPM`、`Energy`、`MusicalKey`、`WaveformPeaks`（进度条波形峰值数组）、`Beats`（可选节拍点摘要）——均由核心内嵌 `libs/media/dsp`（`dsp.wasm`）计算；以及由可选 `plugins/audio-analysis` 填充的 `Embedding`（定长 `float32` 声学向量）与 `AnalyzedAt` |
| **`UserLibraryEntry`** | `(UserID, ItemID, Source, AddedAt)`，配合 `User.MusicLibraryScope`（`server` 全服曲库 / `personal` 仅个人曲库）：底层仅存一份音频文件，用户可在“我的曲库”视角下只浏览自己收藏或请求的专辑；一键加入服务器已有专辑无需重复下载 |
| **`PlayEvent`** | `(ID, UserID, ItemID, PlayedAt, DurationPlayed, Completed, Source, ExcludeFromTaste)`：独立听歌流水表，驱动近 30 天常听、On Repeat、时段混音、年度总结（Year in Review）、排味开关与 Scrobble 投递 |
| **`Playlist` 扩展** | 新增 `PlaylistMode`：`static`（手工/导入静态歌单）、`smart`（规则驱动的动态智能歌单，规则树兼容导入 Navidrome `.nsp`）、`flow`（按周期自动刷新轮换的发现歌单） |
| **`FlowConfig`** | 关联 `flow` 歌单：各来源曲目配比（推荐 / 曲库 / 榜单 / 艺人标签 / 新发行）、包含与排除标签、发行年份范围、Deeper Cuts 开关、刷新计划（星期与小时）、是否自动下载、是否在曲库中临时可见、是否排除出品味画像 |
| **`PlayQueue`** | `(UserID, DeviceID, Entries[], CurrentIndex, PositionMs, Shuffle, RepeatMode[off/all/one/smart], Revision, UpdatedAt)`：持久化服务端队列，驱动跨设备接力（Pick up / Move playback）与 OpenSubsonic 队列同步 |
| **`MusicTasteProfile`** | 每用户一份：推荐屏蔽列表（艺人 / 流派）、导入的外部听歌历史摘要（Spotify / YouTube Music / ListenBrainz）、可编辑的品味分组（Taste Groups）与发现深度滑块 |

---

## 4. 元数据、扫描与曲库管理

### 4.1 元数据与限流预算
* **镜像优先的 MusicBrainz 查询**：`plugins/scraper-musicbrainz` 默认连接公共只读镜像池，并允许管理员切换为官方 `musicbrainz.org`、自建 MusicBrainz 镜像或兼容的静态元数据服务。服务端对后台元数据和发现请求实施每日预算（随近 7 天活跃用户数动态封顶），交互式用户搜索始终优先于后台同步。
* **多插件协同补齐**：
  1. `scraper-musicbrainz`（`METADATA_PROVIDER`，`metadataKinds: [MUSIC_ARTIST, MUSIC_ALBUM, TRACK]`）负责权威曲目表、发行组、版本、厂牌、ISRC 与 Cover Art Archive 封面；
  2. `scraper-theaudiodb`（`METADATA_PROVIDER`，`metadataKinds: [MUSIC_ARTIST, MUSIC_ALBUM]`）补齐艺人简介与专辑评论，`scraper-fanart`（`IMAGE_PROVIDER`，`metadataKinds` 含 `MUSIC_ARTIST` 与 `MUSIC_ALBUM`）依据 MBID 补齐背景图、Logo 与光盘图——三者均通过 `metadataKinds` 与影视/图书/JAV 库自动隔离；
  3. `music-discover` 补充 ListenBrainz 曲目热度、相似艺人、新专雷达、全球/分国榜单及附近巡演；
  4. `lyrics` 自动检索同步/逐字歌词（首发内置 LRCLIB），按媒体库设置写回 `.lrc` / `.elrc`；当用户开启歌词翻译时，复用服务端的 `SUBTITLE_TRANSLATOR` / `AI_GATEWAY`（`plugins/ai`）为外语歌词生成双语翻译行。

### 4.2 扫描、CUE 与云盘优化
* **只读扫描与非破坏识别**：扫描器遵循 `libs/library` 全量对账 + 目录 mtime 剪枝机制，读取内嵌标签、目录层级、同目录图片（`cover.*`、`folder.*`）、歌词文件（`.ttml`、`.elrc`、`.lrc`、`.txt`）与 `.cue` 分轨表，绝不擅自修改文件名或音频标签。
* **整轨 CUE 解析**：`libs/music` 识别 `.cue` 与关联音轨文件，自动探测 UTF-8 / GBK / Shift-JIS 等编码，为每个音轨生成带 `CueStart` / `CueEnd` 的 `track` 条目与 `MediaSource`。
* **按存储类别分级读取（`StorageClass`）**：
  * `local` 存储：完整读取标签，按媒体库配置排入 `media.loudness`（含 `LoudnessEdges`）与可选声学/声纹分析任务；
  * `network` 与 `cloud`（`rclone`）存储：仅通过头部 Range 读取标签与流信息，避免为声纹或响度下载整张无损专辑；响度与声学分析改为播放时顺便计算并缓存，或在静默闸门下低并发执行。

### 4.3 可选曲库整理与同名艺人治理
* **Library Management（默认关闭）**：管理员可在媒体库设置中启用 Picard 风格整理，由 `libs/metadata` 内嵌的 `wazero` Rust `lofty` 模块保障跨格式无损标签写回。任何重命名、目录归档或标签写回操作均先生成完整的 Dry-Run 差异预览并要求确认，保留可撤销日志；对包含无法无损保真的特殊帧的文件自动拒绝写入并说明原因。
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
* **外部歌单导入与同步**：支持导入 M3U、CSV、Navidrome `.nsp` 智能歌单，以及 Spotify / YouTube Music / Deezer / ListenBrainz 公开歌单链接；库中缺失的曲目以未链接条目保留，支持一键试听或批量请求补齐，并可开启定时单向同步。

### 5.2 音乐获取引擎（`libs/acquire/music`）
音乐获取与电影、剧集、JAV 共用同一套 `libs/acquire` 框架与审批/配额机制：

```mermaid
flowchart LR
    Trigger["触发来源<br/>用户请求 · 关注艺人(ImportList) ·<br/>Flow 轮换 · 歌单同步 · Drop Import"] --> Search["按优先级搜索音源<br/>单曲与整专独立优先级"]
    Search --> Score["libs/music 候选打分<br/>艺人/专辑/曲目数/时长/版本/音质"]
    Score -->|"高置信度"| Fetch["下载客户端抓取<br/>slskd · deemix · Tidarr · Prowlarr(Usenet/BT)"]
    Score -->|"存疑"| Park["挂起人工复核"]
    Fetch --> Verify["入库验货<br/>ffprobe 校验 + 时长匹配 + 可选 AcoustID"]
    Verify -->|"通过"| Commit["硬链接/移动入库 + 补全标签与封面 + 拉取 .lrc"]
    Verify -->|"不确定"| Hold["暂存待确认"]
    Verify -->|"损坏/假无损/错曲"| Quar["隔离并写入 Blocklist<br/>后续自动排除"]
```

* **关注艺人 = `ImportList`**：在艺人页点击“关注”即创建一个绑定该艺人的 `ImportList`（`Subject = ArtistID`），提供简明抓取策略（仅追未来新发 / 近一年 / 全部历史；发行类型勾选；Standard 或 Deluxe 版本；可选自动抓热门单曲）。
* **音频质量配置（`QualityProfile`）**：内置音频质量阶梯（`FLAC Hi-Res 24-bit` → `FLAC/ALAC 16-bit` → `MP3/AAC/Opus 320` → `256` → `192` → `128`），支持设定升级截止线与自动音质升级（例如先通过快速源拿到有损立即播放，后台由无损源自动替换升级）。
* **音源与优先级**：
  * `plugins/music-sources` 接入 `slskd`（Soulseek，支持 `libs/containers` 托管一键启动、专辑文件夹优先匹配与礼貌限流）、`deemix`（Deezer）与 `Tidarr`（Tidal）；
  * 复用既有 `plugins/indexers` 与 `plugins/download-clients` 的 Prowlarr / Newznab / Torznab（音频分类 `3000`）、SABnzbd、NZBGet、qBittorrent（私有 Tracker 整包保种并按需导入）与 rclone 云盘离线下载；
  * 管理员可分别设定**单曲**与**整专**的下载源优先级顺序。
* **Drop Imports**：支持在 Web 端与桌面端直接拖入本地购买的 `.zip` 或散装音频文件（或配置服务端监控导入文件夹），自动走匹配、验货、打标与入库流程。
* **可选无缝试听（`plugins/music-preview`）**：启用该插件后，未入库歌曲在发现页、搜索页与歌单中可直接试听（优先经 `yt-dlp` 代理转发完整音频流，仅内存小块缓冲不落盘，禁用或失败时回退 Deezer / iTunes 片段），严格限定为 `MEDIA_SOURCE_PROVIDER`、不承担下载落盘；点击“加入曲库”时走 `plugins/music-sources` 或 `plugins/indexers` 下载，并提供“下完立即切播”或“下完插队下一首”。

---

## 6. 音频分析、播放管线与声学智能

### 6.1 服务端音频传输与核心内嵌 DSP（`libs/media/dsp`）
* **直放与按带宽实时转码**：客户端声明可直放格式（FLAC、ALAC、MP3、AAC、Opus、WAV、OGG 等），服务端优先通过签名 URL + HTTP Range 直放；移动弱网或客户端设置带宽上限时，由 `libs/media/decision` 与 `planner` 实时转码为 Opus 或 AAC，整轨 CUE 曲目按 `CueStart`/`CueEnd` 精确切片输出。
* **云盘低延迟预取**：对位于 `rclone` 远端的队列曲目，服务端在播放当前曲目时主动向 `BlockCache` 预取下一首的头部数据与索引。
* **核心内嵌 Rust WASM DSP（`libs/media/dsp`）**：扩展已有 SIMD128 `dsp.wasm` 模块（`wazero`，零 CGO），在一次解码 PCM 遍历中同步计算 EBU R128 积分响度与真实峰值、淡入淡出边界（`FadeInAt` / `FadeOutAt`）、BPM / 节拍 / 能量 / 调性、Chromaprint（AcoustID）声纹与进度条波形峰值——无需安装外部插件即可开箱即用。

### 6.2 神经声学分析（`plugins/audio-analysis`）
可选的 `CGO_ENABLED=0` Go 子进程插件复用 `plugins/speech/ort.go` 的 `purego` 零 CGO ONNX Runtime 加载模式，通过 `TASK_RUNNER` 任务按需下载本地 MusiCNN ONNX 模型，在静默闸门下分析曲库并填充 `AudioAnalysis.Embedding`，赋能四项能力：
1. **Song Radio & Autoplay**：以任意曲目为种子构建无限电台，或在队列播完后按声学特征平滑自动续播；
2. **Bridge Two Songs**：指定首尾两首歌及目标曲数（5–20 首），在声学向量与 BPM 空间中搜索平滑过渡路径生成歌单；
3. **By Ear 探索与声学混音**：按听感相似发现跨艺人的风格聚类歌单；
4. **Smart Repeat（可选）**：基于曲内节拍相似点实现单曲无缝无限循环跳转。

### 6.3 全端统一音频引擎（`AudioEngine`）
各端在现有播放器模块中独立抽象 `AudioEngine`（与视频渲染管线解耦，支持低功耗后台常驻与系统媒体控制），由主应用与独立音乐 UI 共同使用：

| 平台 | 音频核心实现 | 核心特性 |
| :--- | :--- | :--- |
| **Apple（`libs/apple/MavioPlayer`）** | `AVAudioEngine` 双缓冲流式管线（特殊格式回退 AetherEngine 音频解码） | 真 Gapless、智能 Crossfade、EBU R128 响度归一化、10 段 EQ、AirPlay 2、CarPlay、`MPNowPlayingInfoCenter` |
| **Android（`libs/android/player`）** | Media3 `ExoPlayer` 音频模式 + 自定义 `AudioProcessor` + `MediaSessionService` | 真 Gapless、智能 Crossfade、响度归一化、10 段 EQ、Android Auto、锁屏/蓝牙歌词与控制 |
| **Desktop（`apps/desktop`）** | `libmpv` 纯音频模式（`--vid=no`、`--gapless-audio=yes`、滤镜链 EQ） | 真 Gapless、10 段 EQ、可选独占音频输出（CoreAudio / WASAPI / PipeWire）、Now Playing / SMTC / MPRIS |
| **Web（`apps/web`）** | Web Audio API 双通道交替管线 + `GainNode` + 10 段 `BiquadFilterNode` | Gapless 衔接、智能 Crossfade、响度归一化、10 段 EQ、Media Session API、全屏音频可视化 |

* **智能预缓存与离线下载（`libs/client-rust`）**：除手动下载专辑、歌单与 Flows 离线收听外，客户端在后台自动预缓存播放队列后续 3–5 首及近期高频曲目，弱网、通勤或读取云盘时切歌零等待；离线产生的 `PlayEvent` 在服务端恢复连接后自动补报。

---

## 7. 双形态客户端：主应用融合 + 独立音乐 UI（Mavio Music）

音乐客户端采用 **“逻辑全共享、组件层共享、双壳体交付”** 策略：所有状态机、队列同步、离线缓存、逐字歌词解析与播放上报均在 `libs/client-rust` 与 `libs/client-ts` 中实现一次；各平台抽取独立的共享音乐组件层，同时装配进原有主应用与独立音乐 UI。

### 7.1 设计系统扩展（`libs/design`）
* **封面驱动沉浸主题（Cover-Driven Palette）**：封面主色与满足 WCAG AA 对比度的前景色板在服务端缓存封面时由 `libs/imaging/imgdsp`（`imgdsp.wasm`）一次性提取并随条目元数据下发，全端播放页、专辑页与独立音乐 UI 渲染效果完全一致且冷启动零开销。
* **共享音乐组件规范**：
  * **全局迷你播放条（Mini Player）**：封面、曲名/艺人、播放/暂停、下一首与细进度条；触屏支持左右滑动切歌、上滑展开全屏播放页；
  * **全屏播放与逐字歌词（Now Playing）**：封面主视觉（含采样率/位深/编码徽标、响度、EQ、设备接力、Jam 入口）、**逐字卡拉 OK 歌词**（支持 ELRC/TTML 逐字推进、领唱/和声对齐、双语翻译行、点句跳转）与可拖拽排序的播放队列；
  * **高密度曲目表**：桌面支持多选（Cmd/Ctrl、Shift）与右键批处理、分碟标题、ListenBrainz 热度火焰、来源标记（本地 / 云盘 / 试听 / 好友）；
  * **Flows 编辑器与 Bridge 构建器**：滑块调节配比、实时预览与一键保存。

### 7.2 形态一：现有各端主应用中的音乐融合
* **桌面端与 Web（`apps/web`、`apps/macos`、`apps/desktop`）**：侧边栏照常列出用户的音乐媒体库；进入后呈现音乐专属视图（为你推荐、曲库、歌单与 Flows、发现与榜单）。窗口底部常驻可折叠 **Mini Player**，切换至电影、剧集或设置页仍后台续播；右侧提供滑出式面板（正在播放 / 队列 / 歌词 / 好友在听）。启动视频播放时自动暂停音频；音乐页顶栏提供“在 Mavio Music 中打开”快捷入口。
* **移动端（`apps/ios`、`apps/android`）**：音乐库出现在媒体库入口中；播放音频后，悬浮玻璃 Mini Player 贴合在标签栏上方，上滑无缝展开全屏播放 Sheet，与视频播放器互斥。
* **电视端（`apps/tvos`、`apps/android-tv` 及各端 TV 模式）**：遥控器焦点优化为大封面横向货架；播放进入**客厅全屏听歌模式（Listening Room）**——动态封面流体背景、3 米可读的大号逐字歌词、可选音频律动可视化与底部队列浮层，播放期间保持屏幕常亮。

### 7.3 形态二：独立音乐 UI（**Mavio Music**）
面向纯粹听歌场景，彻底移除电影、剧集与服务器运维入口，打开即进入听歌状态。

#### 统一信息架构（4 个一级目的地）
1. **为你推荐（For You）**：继续播放、每日混音、本周精选（Weekly Set）、新发行雷达、好友在听与 Blend、热门榜单；
2. **曲库（Library）**：支持“我的曲库 / 全服曲库”一键切换，提供专辑、艺人、曲目、厂牌、流派与文件夹（含云盘与 CUE）视图，支持格式/无损筛选与全部随机；
3. **歌单与 Flows（Playlists）**：个人歌单、Flows 轮换歌单、智能歌单、好友共享歌单及外部同步歌单；
4. **搜索与探索（Search & Explore）**：曲库与外部目录统一搜索（支持直接试听与请求入库）、年代/流派/By Ear 听感浏览、Bridge Two Songs 与附近演出。

#### 各平台共享与薄壳交付结构

| 平台 | 共享音乐组件模块 | 独立音乐 UI 交付形态 | 独享场景能力 |
| :--- | :--- | :--- | :--- |
| **Web** | `libs/music-ui-web`（或 `apps/web/src/music`） | 独立入口 `/music` 及独立托管域 `music.mavio.dev`，配备独立 PWA Manifest 与音乐图标（与主 Web 共享会话与 IndexedDB 设备密钥） | 一键安装为独立桌面/移动 PWA、三栏沉浸听歌布局、全屏可视化器 |
| **iOS / iPadOS** | `libs/apple`：`MavioMusicUI`、`MavioMusicScreens` | 独立薄壳 Target `apps/ios-music`（不打包视频 AetherEngine 与 libass） | **CarPlay**、灵动岛 / 锁屏 Live Activity、桌面小组件、极速冷启动 |
| **macOS** | `libs/apple`：`MavioMacMusic`（AppKit） | 独立薄壳 App `apps/macos-music` | 菜单栏迷你播放弹窗（Menu Bar Popover）、全局媒体快捷键、CoreAudio 采样率自适应 |
| **Android** | `libs/android`：`music-ui` | 独立薄壳 App `apps/android-music`（不打包视频 libmpv 与视频 FFmpeg 扩展） | **Android Auto**、沉浸式媒体通知与锁屏控件、轻量安装包 |
| **Desktop（MyGo）** | `apps/desktop/internal/music` | 独立构建目标 `apps/desktop-music` | 系统托盘迷你播放器、全局快捷键、10 段 EQ 浮窗、独占音频输出 |

---

## 8. 社交、助手与开放生态

* **Music Jam（多人协作点歌房）**：基于现有 `internal/syncplay` 扩展音频协作房间。房主发起 Jam 后，服务器成员或持 6 位访客码的外部嘉宾可共同向队列点歌、投票/重排并在各自设备同步收听。
* **好友在听与 Blend（`mavio.dev`）**：复用 `apps/website` 的 `FriendService` 与 `NoticeHub`，提供默认关闭的“共享正在听”开关；互为好友的用户可查看彼此在听状态、近 30 天常听，自动生成基于本地曲库交集的 **Blend 双人歌单**，并对好友已授权共享的音乐库支持跨服播放或一键请求入库。
* **Mavio 助手（`libs/intent`、`plugins/speech` & `plugins/ai`）**：
  * **快速路径与语音**：扩展 `libs/intent` 多语言语法（端侧与 `plugins/speech` 语音会话共用），无需 AI 即可响应“播放某歌手/专辑/歌单”“开启这首歌的电台”“下一首”“收藏这首歌”“加到某歌单”“单曲循环/随机播放”“请求某歌手的新专辑”；
  * **AI 路径（`plugins/ai`）**：新增服务端音乐工具 `search_music`、`create_smart_playlist`、`create_flow`、`bridge_tracks`、`get_listening_stats`，支持自然语言编排歌单与 Flows。
* **OpenSubsonic 与 Scrobble**：
  * `plugins/subsonic` 通过 `HTTP_HANDLER` 暴露 OpenSubsonic API（含 `sonicSimilarity` 声学相似、`getLyricsBySongId` 逐字歌词、`savePlayQueue`/`getPlayQueue` 跨设备队列与智能歌单），兼容 Symfonium、Feishin、Amperfy、Music Assistant 等成熟生态；
  * `plugins/scrobbler` 订阅 `track.played` 事件，按每用户凭据异步投递至 ListenBrainz 与 Last.fm。

---

## 9. 分阶段落地计划

音乐功能按 [路线图](roadmap.zh-CN.md) 拆分为 5 个增量阶段，自底向上推进：

| 阶段 | 主题 | 核心范围 |
| :--- | :--- | :--- |
| **P38** | 音乐领域、扫描与基础播放 | `libs/music`、领域与双数据库迁移、`CATEGORY_MUSIC`、CUE 整轨、`libs/metadata` 中的 TTML/ELRC 歌词与 Rust WASM `lofty` 标签、`scraper-musicbrainz` 镜像池升级、`plugins/lyrics`、核心内嵌 `libs/media/dsp`（响度/`LoudnessEdges`/BPM/Chromaprint/波形峰值）、`libs/imaging/imgdsp` 封面取色、`mavio.music.v1` 队列与流水 RPC、音频直放与实时转码 |
| **P39** | 发现、Flows 与音乐获取 | `plugins/music-discover`、`libs/acquire/music`（音质配置、打分/复核/隔离、Drop Imports、关注艺人）、`plugins/music-sources`（slskd 容器/deemix/Tidarr/Prowlarr）、可选 `plugins/music-preview`（仅试听）、Flows 与智能歌单（`.nsp`/M3U/Spotify 导入） |
| **P40** | 原有各端 App 音乐融合 | `libs/client-rust` & `libs/client-ts` 音乐核心（持久队列、预缓存、离线、歌词）、`libs/design` 音乐 tokens（直接消费服务端封面色板）、全端 `AudioEngine`（Gapless/智能 Crossfade/响度/10 段 EQ）、主应用音乐视图、Mini Player 与客厅全屏歌词 |
| **P41** | 独立音乐 UI（Mavio Music） | Web `/music` 独立 PWA（及 `music.mavio.dev`）、各端独立薄壳应用 `apps/ios-music`（CarPlay/Live Activity）、`apps/android-music`（Android Auto）、`apps/macos-music`（菜单栏迷你窗）与 `apps/desktop-music`（托盘迷你窗） |
| **P42** | 声学智能、社交与开放生态 | `plugins/audio-analysis`（`CGO_ENABLED=0` Go + `purego` ONNX MusiCNN：Song Radio、Bridge Two Songs、By Ear、可选 Smart Repeat）、`Music Jam`、`mavio.dev` 好友在听与 Blend、`libs/intent`、`plugins/speech` & `plugins/ai` 音乐工具、`plugins/subsonic` 与 `plugins/scrobbler` |

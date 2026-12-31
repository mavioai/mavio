# Mavio 中的相册（照片与家庭视频）

> [English](photos.md) | 简体中文

> 相关文档：[架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [插件](plugins.zh-CN.md) · [客户端](clients.zh-CN.md) · [电视端](tv.zh-CN.md) · [账户](accounts.zh-CN.md) · [助手](assistant.zh-CN.md) · [音乐](music.zh-CN.md) · [mavio.dev](mavio-dev.zh-CN.md) · [路线图](roadmap.zh-CN.md)

> 相册（Photos）是各端 Mavio 应用中与影视（Video）、音乐（Music）平级的一级媒体空间。它保留并统筹 Mavio 中天然分离的两种媒体库类型——`LibraryKind.Photos`（静态照片、Live Photo、Motion Photo、全景图与 RAW）与 `LibraryKind.HomeVideos`（个人与家庭视频录制）——提供毫秒级列式时间轴、虚拟相册与家庭协作、离线逆地理编码与足迹地图、非破坏性编辑、借助 `mavio.dev` 与 `apps/relay` 实现外网免配置的手机后台自动备份、联动 Mavio Music 配乐的客厅 TV 影院幻灯片，以及可选的本地视觉智能插件（`plugins/photo-analysis`：人脸聚类、多语言语义搜图与 OCR 划词）。全栈保持 `CGO_ENABLED=0` 并在 SQLite 与 PostgreSQL 上行为完全一致，按[路线图](roadmap.zh-CN.md)的 P42 至 P45 四个阶段落地。

---

## 1. 原则与定位

* **与影视、音乐平级的一级相册空间。** 客户端左上角的模式切换入口升级为 **三选一弹出菜单（`影视` · `音乐` · `相册`）**，在服务端具备多个空间的媒体库或插件时显示。切入相册空间后，侧边栏（及手机端底部标签栏）完整切换为专注照片与家庭视频的界面；客户端支持相册模式后，影视首页、继续观看、影视 Hero、影视搜索与 Apple TV Top Shelf 统一排除 `LibraryKind.Photos` 与 `LibraryKind.HomeVideos`，保持影院界面纯粹。
* **天然区分照片库与家庭视频库。** 底层保留 `LibraryKind.Photos` 与 `LibraryKind.HomeVideos` 两种枚举，自然地区分照片与家庭视频两类内容。在相册空间中，用户既可以在一条时间轴中按拍摄时间混排重温完整回忆，也可以一键按类型（仅照片 / 仅视频）、媒体库、物理目录或虚拟相册精细浏览。
* **只读外部库 + 人类可读的托管上传库双轨制。** 存量本地与 `rclone` 照片/家庭视频库默认严格只读，Mavio 绝不擅自移动、重命名或改写原始文件。用户与家庭可额外指定托管上传库，手机与 Web 上传的新文件按可读路径模板（默认 `{{y}}/{{y}}-{{MM}}/{{filename}}`）落盘，脱离 Mavio 也能用文件管理器直接浏览。
* **单二进制零 CGO 核心，SQLite 与 PostgreSQL 一致。** 时间轴、EXIF/XMP 提取、现代手机格式解码（HEIC/AVIF/JXL/RAW）、实况/动态照片配对、离线逆地理编码、地图聚合、感知哈希去重、回忆故事与增量同步全部内置于核心，不依赖外部数据库扩展或常驻 ML 容器。
* **个人隐私边界与无缝家庭共享兼得。** 手机自动备份默认落入用户个人私密时间轴；同时提供 Home 协作相册、伴侣时间轴共享、支持 EXIF 脱敏与访客供图的外部链接、PIN 保护的私密保险箱与 30 天回收站，覆盖多代家庭成员的协作与隐私诉求。
* **全面复用 Mavio 现有基础设施。** 家庭视频直接复用 `libs/media` 硬件转码、杜比视界/HDR 色调映射与 CMAF HLS；存储访问严格遵循 `StorageClass`、`VolumeLedger` 与 `QuietGate`；外网备份自动经由 `mavio.dev` 与 `apps/relay` 穿透；可选视觉智能沿用 `plugins/audio-analysis` 已验证的 `purego` ONNX Runtime 零 CGO 方案。

---

## 2. 架构与模块边界

相册直接扩展 Mavio 既有分层，严格遵守 `.golangci.yml` 中的 depguard 依赖方向规则：

```mermaid
flowchart TB
    subgraph Clients["多端一体化客户端 (影视 · 音乐 · 相册 三选一弹出菜单)"]
        WebDesktop["Web (apps/web) · macOS · Desktop"]
        Mobile["iOS · Android\n后台自动备份 · 本地与云端融合时间轴 · 释放空间"]
        TV["tvOS · Android TV · 电视模式\n客厅家庭影院相框 · Ken Burns · Mavio Music 联动配乐"]
        SharedCore["libs/client-rust (增量同步 SQLite · 断点续传队列 · 哈希引擎)\nlibs/client-ts · libs/design (相册组件与设计令牌)"]
        WebDesktop & Mobile & TV --> SharedCore
    end

    subgraph Server["Mavio Server (apps/server, CGO_ENABLED=0)"]
        RPC["Connect RPC: mavio.photos.v1\nTimeline · Asset · Album · Person · Share · Sync · Search"]
        HTTP["Plain HTTP (签名 URL + Range)\n/photos/upload (断点续传) · /photos/media (缩略图/预览/动态切片)\n/photos/download/archive (流式 ZIP) · /s/p/{slug} (公开外链)"]
        Core["libs/core · libs/store (SQLite + PG)\nlibs/library (扫描重构 · Live/Motion 配对 · QuietGate · VolumeLedger)"]
        Media["libs/imaging (imgdsp.wasm + HEIC/AVIF/JXL/RAW + EXIF + pHash)\nlibs/media (jellyfin-ffmpeg HDR 色调映射 / HLS / 视频首帧)\nlibs/geodata (离线逆地理编码)"]
        RPC & HTTP --> Core --> Media
    end

    subgraph Plugins["可选视觉智能与助手"]
        PA["plugins/photo-analysis (Go 进程插件 · purego ONNX)\n人脸聚类 · 多语言 SigLIP2 · PP-OCRv5\n进程内量化向量索引 + 可选 GPU 容器加速"]
        AI["libs/intent · plugins/speech · plugins/ai\n语音投屏电视幻灯片 · 自然语言复合搜图"]
    end

    subgraph Cloud["mavio.dev + apps/relay"]
        Relay["Home 家庭成员同步 · 零配置 SNI 中继支持外网备份"]
    end

    SharedCore -->|"Connect / HTTP"| RPC & HTTP
    Core <-->|"libs/plugin"| Plugins
    Server <-->|"JWT / Relay"| Cloud
```

### 2.1 扩展库、契约与可选插件

| 模块 | 类型 | 职责 |
| :--- | :--- | :--- |
| `libs/core` | 扩展纯 Go 核心库（仅标准库） | 定义相册领域实体（`PhotoAsset`、`AssetExif`、`AssetEdit`、`PhotoStack`、`PhotoAlbum`、`PhotoAlbumAsset`、`PhotoAlbumMember`、`PhotoActivity`、`PhotoPartner`、`SharedLink`、`PhotoPerson`、`PhotoFace`、`AssetOcr`、`PhotoMemory`、`PhotoSyncCursor`、`PhotoTombstone`）及仓储端口 |
| `libs/store` | 扩展存储层（`ent` + `sqlc` + Atlas） | 新增 `internal/ent/schema/photos.go` 及 SQLite/PostgreSQL 双方言迁移；实现列式时间桶查询、Geohash 地图聚合、单调 `update_seq` 增量流与双方言一致性测试 |
| `libs/imaging` 与 `imgdsp` | 扩展图像管线（零 CGO） | 零 CGO `imgdsp.wasm` SIMD128 缩放/取色与 `vpx`/WebP 编码、RAW/DNG 内嵌 JPEG 预览抽取、`ffmpeg` 子进程回退解码 HEIC/HEIF/AVIF/JXL/RAW（含公开外链 `StripExif` 脱敏）、完整 EXIF/XMP/QuickTime 读取（方向、拍摄时间与时区偏移、GPS、相机参数、Live Photo CID、Motion Photo 偏移、连拍组 ID）、64 位 `pHash`、非破坏性编辑渲染（裁剪/旋转/镜像）及单次解码多级产出（`ThumbHash`、`Thumbnail`、`Preview`、`Fullsize`） |
| `libs/geodata` | 新增轻量纯 Go 库（仅依赖 `core`） | 离线逆地理编码：基于精简 GeoNames `cities500` 与多语言/中文地名别名库构建内存空间网格/KD-Tree，零外网请求返回本地化 `country` / `state` / `city` |
| `libs/library` | 扩展扫描器与解析器 | 重构 `other.go`，消除 `LibraryPhotos` / `LibraryHomeVideos` 中同名前缀实况照片被误判为视频海报而丢弃的问题；实现 Apple Live Photo 配对、Android Motion Photo 字节区间探测、RAW+JPEG 与连拍自动堆叠、`.xmp` 边车读取及按 `StorageClass` 限流 |
| `libs/proto/mavio/photos/v1/` | 新增契约（`edition = "2023"`） | 定义全部 10 个 Connect v2 服务（`TimelineService`、`PhotoAssetService`、`PhotoAlbumService`、`PhotoPersonService`、`PhotoShareService`、`PhotoSyncService`、`PhotoSearchService`、`PhotoTagService`、`PhotoWorkflowService`、`PhotoAdminService`）及 `google.api.http` 映射，并在 `plugin/v1` 中增加 `CATEGORY_PHOTOS` 与 `CAPABILITY_VISION_PROVIDER` |
| `plugins/photo-analysis` | 新增可选 Go 进程插件（`CATEGORY_PHOTOS`） | 沿用 `plugins/audio-analysis/ort.go` 模式的 `CGO_ENABLED=0` Go 子进程插件：按需通过 `purego` 加载 ONNX Runtime，支持可选 `libs/containers` GPU 容器加速、按子能力独立下载模型至 `--plugin-data-dir`、闲置 TTL 自动卸载模型与进程内量化向量索引 |
| `libs/client-rust` 与 `libs/client-ts` | 扩展客户端共享核心 | 客户端本地 SQLite 相册缓存、增量同步消费器、流式 SHA-256 哈希器、可断点续传上传状态机与手机备份调度核心 |

---

## 3. 领域模型与双方言存储（`libs/core` 与 `libs/store`）

所有表结构均以 `libs/store/internal/ent/schema` 为单一事实源，同时生成 SQLite 与 PostgreSQL 迁移并通过双方言一致性测试。为彻底摆脱 PostgreSQL 专属触发器、`ll_to_earth` 或 `pgvector` 依赖，Mavio 在 `Store.InTx` 事务内统一分配单调 `update_seq` 并写入 `PhotoTombstone` 墓碑表，用 `geohash` 前缀索引做地图聚类，并复用现有的 `search_key` 与 `pinyin_key` 实现多语言及中文拼音检索。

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

### 3.1 复用与扩展
* **`Library`**：保留 `LibraryKind.Photos` 与 `LibraryKind.HomeVideos` 两种独立类型，新增 `ManagedUpload`（区分托管上传库与只读外部扫描库）、可选 `OwnerUserID`（用户专属个人备份库）与 `StorageTemplate`（留空默认 `{{y}}/{{y}}-{{MM}}/{{filename}}`；设为 `"flat"` 或 `"{{filename}}"` 可扁平落盘至库根目录）。
* **`Item`、`MediaSource`、`Image`、`UserData`**：照片沿用 `KindPhoto`，家庭视频沿用 `KindVideo`（天然携带 `MediaSource`/`MediaStream`/`Trickplay` 以支持硬件播放与转码），物理目录沿用 `KindPhotoAlbum` / `KindFolder`，占位符与取色复用 `Image`（`Thumbhash`、`Blurhash`、`Palette`），收藏复用 `UserData`。
* **`PhotoPerson` 与影视/音乐 `Person` 严格隔离**：相册人物独立建模为 `PhotoPerson`，避免家人与朋友混入影视演职员目录或被外部刮削器污染；`PhotoPerson` 可附带可选 `LinkedUserID` 绑定至某个 Mavio 家庭成员账号。

### 3.2 新增核心实体

| 实体 | 核心字段与语义 |
| :--- | :--- |
| **`PhotoAsset`** | 与 `Item` 1:1 扩展（`item_id` 主键）：`owner_id`、`media_type`（`image \| video`）、`taken_at`（UTC 时间戳）、`local_offset_minutes`（拍摄地相对 UTC 分钟偏移，如 `+480`）、`local_taken_date`（`YYYYMMDD` 整型，用于本地日分组）、`taken_month`（`YYYYMM` 整型，时间桶联合索引键）、`width`、`height`、`aspect_ratio`、`duration_ms`、`content_hash`（32 字节 SHA-256，按用户/库唯一索引实现秒传去重）、`phash`（64 位感知哈希）、`visibility`（`timeline \| archive \| hidden \| locked`）、`live_photo_video_id`（指向隐藏的 Live Photo 配套视频）、`motion_offset` 与 `motion_length`（Android Motion Photo 内嵌 MP4 字节区间）、`stack_id`、`duplicate_group_id`、`device_id` 与 `device_asset_id`、`trashed_at`、`update_seq` |
| **`AssetExif`** | 与 `PhotoAsset` 1:1：`make`、`model`、`lens_model`、`focal_length`、`f_number`、`exposure_time`、`iso`、`orientation`、`colorspace`、`is_hdr`、`projection_type`（`"" \| equirectangular \| cylindrical`）、`latitude`、`longitude`、`geohash`、`country`、`state`、`city`、`live_photo_cid`（建索引加速配对）、`auto_stack_id`（相机连拍 UUID）、`description`、`rating`（0–5）、`locked_fields`（保护手工修改不被重扫覆盖） |
| **`AssetEdit`** | 按序记录非破坏性编辑动作（`sequence`、`action`：`crop \| rotate \| mirror`、`params_json`），磁盘原图永不改写 |
| **`PhotoStack`** | 将连拍、RAW+JPEG 或手动归组的多个版本折叠为单张时间轴卡片，指定 `primary_item_id`（`kind`：`manual \| burst \| raw_jpeg`） |
| **`PhotoAlbum` / `PhotoAlbumAsset` / `PhotoAlbumMember` / `PhotoActivity`** | 与物理目录解耦的多归属虚拟相册：名称、描述、`cover_item_id`、`sort_order`（`taken_desc \| taken_asc \| custom`）、`pinned`、`activity_enabled`、可选 `is_smart` + `smart_rule_json`、维护聚合 `start_date`/`end_date`/`asset_count`；成员角色（`owner \| editor \| viewer`）及 `auto_home` 一键共享给全体 Home 成员；相册级与单图级 `like` / `comment` 互动流 |
| **`PhotoPartner`** | `(shared_by_id, shared_with_id)` 及 `in_timeline` 开关，支持伴侣间单向或双向共享，并可选择直接混排进个人主时间轴 |
| **`SharedLink`** | 外部公开或加密链接（`token_hash`、可选短链 `slug`、`kind`：`album \| selection`、`password_hash`、`expires_at`、`allow_download`、`show_exif` 默认关闭以隐藏家庭 GPS 位置、`allow_upload` 支持亲友免登供图到指定相册） |
| **`PhotoPerson` / `PhotoFace`** | `PhotoPerson`：`owner_id`、`name`、`birth_date`（驱动宝宝年龄标签与生日回忆）、`cover_face_id`、`linked_user_id`、`hidden`、`favorite`、`is_pet`。`PhotoFace`：归一化人脸框 `(x1, y1, x2, y2)`、`source`（`ml \| manual`）、`score`、`hidden`、紧凑特征向量字节 |
| **`AssetOcr`** | 归一化四点框坐标、识别文本与置信度，配合全文/拼音索引实现截图搜字与查看器原图划词复制 |
| **`PhotoMemory`** | 定时生成的精选回忆（`on_this_day \| birthday \| trip \| year_in_review \| custom`），含 `show_at`/`hide_at`、`seen`/`saved` 与有序 `item_ids` |
| **`PhotoSyncCursor` / `PhotoTombstone`** | 按设备会话与实体类型记录增量同步位点（`last_seq`）及 90 天删除墓碑，在 SQLite 与 PostgreSQL 上提供一致的离线增量同步 |

---

## 4. 扫描、格式解码、图像管线与地理索引

### 4.1 扫描重构、实况/动态照片与自动堆叠
* **修复 `libs/library/other.go`**：在 `LibraryPhotos` 与 `LibraryHomeVideos` 中，不再把与同目录视频同名前缀的图片当作视频海报过滤，从而避免误丢 iPhone Live Photo（`IMG_1234.HEIC` + `IMG_1234.MOV`）。仅当目录顶层的 `folder.jpg`、`cover.jpg` 等不含相机拍摄 EXIF 时才视为封面图。
* **拍摄地本地时间保真**：按优先级链提取拍摄时间（`SubSecDateTimeOriginal` → `SubSecCreateDate` → `DateTimeOriginal` → `CreationDate` → `CreateDate` → `MediaCreateDate` → `GPSDateTime` → 文件名日期 → 文件修改时间），同时存储 UTC 时间与 `local_offset_minutes`，确保时间轴按拍摄地墙钟日期分组，跨时区浏览不串天。
* **Apple Live Photo 两级配对**：
  1. 优先按同库/同目录内相同的 EXIF/QuickTime `ContentIdentifier` / `MediaGroupUUID` 精确配对；
  2. 若导出工具剥离了 CID，则在同目录、同基名（`.heic`/`.jpg` + `.mov`）、视频时长 ≤ 6 秒且拍摄时间差 ≤ 3 秒时兜底配对。
  静态照片作为主时间轴资产（`live_photo_video_id` 指向配套 `.mov`），配套视频标记为 `visibility = hidden`，删除、移入回收站或分享时联动处理。
* **Android Motion Photo 零拷贝播放**：探测 JPEG/HEIC 中的 `GCamera:MotionPhoto`、`MicroVideoOffset` 或 XMP `Container:Directory`，仅记录 `motion_offset` 与 `motion_length` 而不复制提取新文件；播放时由 `GET /photos/media/{id}/motion` 直接按字节区间提供 HTTP Range MP4 流。
* **自动堆叠与 `.xmp` 边车**：同目录同名 RAW（`.dng`、`.cr3`、`.arw`、`.nef`、`.raf`、`.orf`、`.rw2`）+ JPEG/HEIC 及携带相同 `auto_stack_id` 的连拍照片自动归入 `PhotoStack`；扫描时同步读取 `.xmp` 边车（`photo.jpg.xmp` / `photo.xmp`）合并评分、描述、标签与拍摄时间。

### 4.2 零 CGO 图像管线（`libs/imaging` 与 `imgdsp.wasm`）
* **现代格式解码**：Go 标准库与 `vpx` 在 `CGO_ENABLED=0` 下原生处理 JPEG / PNG / GIF / BMP / WebP；RAW/DNG 优先抽取内嵌高分辨率 JPEG 预览（`JpgFromRaw` / `PreviewImage`）加速建图；HEIC/HEIF/AVIF/JXL/RAW 全解码（含公开分享脱敏 `imaging.StripExif`）以及家庭视频取帧与 HDR 色调映射通过零 CGO `FallbackDecoder` 交由 `jellyfin-ffmpeg` 子进程完成。
* **单次解码多路产出**：原图解码一次、执行 EXIF 方向校正及 `AssetEdit` 变换后，经 `imgdsp.wasm` SIMD128 并发产出：
  1. **ThumbHash**（约 28 字节存库，网格滚动零白屏瞬显）；
  2. **Thumbnail**（约 320 px WebP，供时间轴网格极速加载）；
  3. **Preview**（约 1440 px WebP，供大图查看器与 `plugins/photo-analysis` 推理）；
  4. **Fullsize**（仅对浏览器无法原生显示的 HEIC/RAW 或存在非破坏性编辑的资产按需生成）；
  5. **感知哈希（`pHash`）**与主色调色板。
* **存储类别感知（`StorageClass`）**：`local` 盘受 `QuietGate` 与 `VolumeLedger` 调度在后台预生成缩略图；`network` 与 `cloud`（`rclone`）盘扫描时仅用 Range 读取文件头/EXIF，大图预览按需生成并缓存在本地磁盘，防止网盘流量风暴。

### 4.3 离线逆地理编码（`libs/geodata`）与列式时间轴
* **离线地理编码**：`libs/geodata` 加载内置/可更新的精简 GeoNames `cities500` 及多语言/中文地名别名表（压缩约 8–12 MB，内存 < 20 MB），完全离线将 GPS 坐标解析为本地化 `country` / `state` / `city`，不向第三方泄露家庭轨迹。地图视图基于视口 `bbox` 与缩放级别按 `geohash` 前缀直接聚合。
* **两段式列式时间轴（`TimelineService`）**：
  1. `GetTimeBuckets` 返回按月计数的轻量摘要（`repeated TimeBucketSummary { int32 month; int32 count; }`），数 KB 即可撑起整条虚拟滚动条与年份滑块；
  2. `GetTimeBucket` 以紧凑的列式数组（SoA）Protobuf 打包返回单月数据（`item_ids`、`ratios`、`thumbhashes`、`local_taken_unix`、`local_offset_minutes`、打包位掩码 `flags`、`duration_ms`、`stack_counts`、`cities`），实现零布局抖动的 Justified 网格渲染。

---

## 5. 分层视觉智能（`plugins/photo-analysis`）

### 5.1 Tier 0：核心内置智能（零 ML 依赖）
* **结构化与拼音检索**：支持按时间范围、地点（中英文与拼音）、相机/镜头/光圈/ISO、媒体类型（照片 / 家庭视频 / 实况 / 360° 全景 / RAW / 截图）、收藏与星级组合筛选。
* **回忆引擎（`PhotoMemory` 定时任务）**：
  * **往年今日**：每日生成历史上今天前后 ±1 天的精选故事（优先人脸、收藏与多样场景，上限 25 张）；
  * **自动旅程**：基于距常驻城市 > 80 km 且连续停留 ≥ 1 天的时空聚类，自动生成可一键存为相册的旅程回忆；
  * **宝宝成长与生日回忆**：为人物设置 `birth_date` 后，自动生成历年生日集锦，并在看图详情页展示精确拍摄年龄（如“2 岁 4 个月”）。
* **感知哈希去重**：基于 64 位 `pHash` 汉明距离识别视觉近似重复图（如微信转发图与原图），推荐保留最高画质原片并自动合并被删副本的相册、标签、收藏、评分、GPS 与描述。

### 5.2 Tier 1：可选视觉插件 `plugins/photo-analysis`（`CGO_ENABLED=0` Go + `purego` ONNX）
`plugins/photo-analysis` 作为第一方可选 Go 子进程插件，沿用 `plugins/audio-analysis/ort.go` 架构：
* **运行时与模型按需下载**：插件二进制本身保持精简（约 15–20 MB），不内置模型权重。首次启用（或通过 `TASK_RUNNER` 任务）时按需下载对应平台的 `libonnxruntime`（约 15–30 MB）以及**仅对应已开启子功能的 ONNX 模型**至 `--plugin-data-dir`，支持自定义 HuggingFace 镜像源与管理员离线模型目录。
* **硬件加速与闲置释放**：通过 `purego` ONNX Runtime 支持 CPU、macOS CoreML、Windows DirectML 与 Linux CUDA/OpenVINO，亦可选择挂载 `libs/containers` 托管 GPU 容器（NVIDIA CUDA / Intel OpenVINO / AMD ROCm / Rockchip RKNN）。推理会话在闲置 TTL（默认 5 分钟）后自动卸载释放内存，且后台批处理严格遵循 `QuietGate` 为前台观影让路。

| 能力模块 | 默认推荐模型（ONNX） | 可选档位 | 磁盘占用（默认 / 可选） | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| **人脸检测与识别** | `buffalo_l`（InsightFace `det_10g` + `w600k_r50`） | `buffalo_s`（轻量档） | **约 325 MB**（轻量约 160 MB） | 增量质心匹配 + 定期 DBSCAN 聚类；支持人物合并/拆分、手动框选、隐藏路人与宠物分组 |
| **多语言语义搜图** | `ViT-B-16-SigLIP2-256` 或 `nllb-clip-base-siglip`（FP16/INT8 量化双塔） | `ViT-SO400M-14-SigLIP2-384`（高精度档） | **约 500–750 MB**（高精度约 1.5–2.2 GB） | 原生支持中文/英文/日文自然语言搜图（如“海边日落”“雪地里的狗”）与高精度视觉去重 |
| **图像文字 OCR** | `PP-OCRv5_mobile`（检测 + 识别 + 方向） | `PP-OCRv5_server`（高精度档） | **约 25–35 MB**（高精度约 130–160 MB） | 索引截图/票据/路牌文字入 `AssetOcr`，并支持看图器内悬停划词复制 |

* **无需数据库扩展的双库向量检索**：特征向量经 `int8` 标量量化后以二进制 `BLOB` 持久化存库（512 维单条仅 516 字节，10 万张照片全量索引约 51 MB 内存）。`plugins/photo-analysis` 在进程内维护量化 HNSW/SIMD 检索索引，无论底层是 SQLite 还是 PostgreSQL，10 万图语义与人脸相似检索耗时均 < 10 ms。

### 5.3 Tier 2：与 Mavio 助手融合（`libs/intent`、`plugins/speech`、`plugins/ai`）
* **离线快速路径（`libs/intent`）**：无需 AI 模型即可语音或打字打开相册、查看往年回忆、按人物/年份筛选，或指令将指定相册投屏到客厅电视播放幻灯片。
* **AI 路径（`plugins/ai`）**：开放 `search_photos`（融合语义向量、OCR、人物、地点、时间与 EXIF）、`create_photo_album` 与 `cast_photo_slideshow` 工具，支持自然语言复合搜图与整理。

---

## 6. 手机自动备份、增量同步与家庭共享

### 6.1 手机自动备份功能与策略
* **按系统相册精细勾选**：自由选择要备份的本地相册（相机胶卷、收藏、指定社交/相机目录）与排除项（如屏幕截图），可选将选定本地相册结构同步映射为服务端虚拟相册。
* **网络、电量与防抖策略**：支持仅 Wi-Fi（或照片走蜂窝、视频仅 Wi-Fi）、仅充电、最低电量阈值及拍摄后防抖延迟（默认 5–10 秒，避免刚拍即删的废片被上传）。
* **局域网直连与外网中继无感切换**：在家优先直连局域网跑满千兆 Wi-Fi，离家出行自动通过 `mavio.dev` 与 `apps/relay` SNI 中继安全备份回家，家人全程零网络配置。
* **原片保真与 iCloud 兼容**：原样保真备份 Live Photo、Android Motion Photo、RAW 与 4K 杜比视界 HDR 视频；iOS 端支持对 iCloud“优化存储空间”资产按需拉取原片或跳过；支持仅传编辑成片或原片与编辑版自动堆叠。
* **本地 + 云端融合时间轴与“释放手机空间”**：手机端无缝合并展示本地与云端资产（按 `device_asset_id` 与 `content_hash` 去重），用轻量角标标示同步状态。点击**释放手机空间**前先向服务端二次核验每一项的 `item_id` 与 `content_hash` 确已安全落盘，再调用系统可恢复删除接口（iOS `PHPhotoLibrary` 删除 / Android `MediaStore.createTrashRequest` 移入系统最近删除），清理后仍保留完整云端时间轴与本地 `ThumbHash` 缓存。

### 6.2 原生备份与增量同步机制（`libs/client-rust` + iOS / Android）

平台专属的系统相册访问、后台任务调度与系统级后台传输会话由原生 Swift（`apps/ios`）和 Kotlin（`apps/android`）承担；跨平台的本地 SQLite 状态库、流式 SHA-256 哈希、批量去重预检、断点续传协议封装与增量同步消费器沉淀在 `libs/client-rust`：

```mermaid
sequenceDiagram
    participant App as 手机应用 (Swift/Kotlin + libs/client-rust)
    participant OS as 系统后台传输守护 (URLSession / WorkManager)
    participant Relay as 局域网直连 / mavio.dev Relay
    participant Server as Mavio Server

    Note over App: 监听系统相册变更或 Wi-Fi + 充电触发后台任务
    App->>App: 扫描选定本地相册，对变更文件流式计算 SHA-256
    App->>Relay: PhotoAssetService.CheckAssetsBulk(hashes, device_asset_ids)
    Relay->>Server: 转发批量去重预检
    Server-->>App: 返回每项状态 (NEW / DUPLICATE / PARTIAL + offset)
    App->>OS: 移交 NEW/PARTIAL 上传任务 (iOS Live Photo 先传 .MOV 再传 .HEIC)
    OS->>Server: POST/PATCH /photos/upload (Upload-Offset, Upload-Complete)
    Server-->>OS: 201 Created (item_id, update_seq)
    OS-->>App: 后台传输完成回调，落库同步状态
    App->>Server: PhotoSyncService.StreamDelta(cursors)
    Server-->>App: 流式下发增量变更 (资产/EXIF/相册/人物/回忆/墓碑)
    App->>App: 写入本地 SQLite，刷新本地+云端融合时间轴
```

* **iOS 后台机制**：前台通过 `PHPhotoLibraryChangeObserver` 即时响应新拍照片；`BGAppRefreshTask`（20–30 秒预算）并发执行本地扫描、远端增量同步、哈希计算与上传入队；`BGProcessingTask` 利用夜间插电窗口消化大批次积压；所有实际文件上传均移交 **`URLSessionConfiguration.background`**（由系统 `nsurlsessiond` 接管），即使 App 被系统挂起也能完整传完并回调落库。
* **Android 后台机制**：基于 `WorkManager` 对 `MediaStore.Images` 与 `MediaStore.Video` 注册带防抖延迟与网络/充电约束的 `ContentUriTrigger`，辅以周期兜底任务；队列含大视频（> 200 MB）或前台大批次传输时自动升格为带常驻进度通知的 `dataSync` 前台服务，防止 Doze 中断 4K 视频上传。
* **可断点续传与 Live Photo 原子配对**：`/photos/upload` 实现 IETF 可恢复上传协议（`Upload-Length`、`Upload-Offset`、`Upload-Complete`），服务端流式写入 `.part` 临时文件并同步校验 SHA-256，校验通过后按 `StorageTemplate` 原子重命名落盘。上传 iOS Live Photo 时先传配套 `.MOV`（`is_live_photo_motion = true`）取得 `live_photo_video_id`，再上传主 `.HEIC` 附带该 ID 在同一事务内完成配对。

### 6.3 家庭共享、隐私与留存
* **伴侣共享（`PhotoPartner`）**：家庭成员间单向或双向共享时间轴，接收方可随时切换 `in_timeline` 决定是否直接混排进个人主时间轴。
* **家庭协作相册（`PhotoAlbum`）**：支持 `owner` / `editor` / `viewer` 角色、一键**共享给 Home 全家**（自动跟随[账户](accounts.zh-CN.md)中的 Home 成员变更），以及相册内单张照片的点赞与家庭评论动态流（`PhotoActivity`）。
* **外部亲友链接（`SharedLink`）**：通过 `/s/p/{slug}` 提供清爽的外部网页浏览，支持密码保护、有效期、下载开关、**默认剥离 EXIF/GPS 隐私（`show_exif = false`）**以及**访客供图（`allow_upload`）**，方便婚礼或聚会收图。
* **私密保险箱与 30 天回收站**：复用用户 4 位 PIN 与生物识别验证保护私密保险箱，严格屏蔽于主时间轴、搜索、回忆、小组件与电视端；软删除内容在回收站保留 30 天后才彻底清理。

---

## 7. 全端一体化客户端体验

### 7.1 三选一空间弹出菜单与相册导航
各端导航栏左上角的模式切换入口升级为 **三选一弹出菜单（`影视` · `音乐` · `相册`）**，仅展示当前服务器已启用的空间。选择**相册**后，侧边栏（及手机端底部标签栏）切换为独立相册工作区：

* **时间轴（`/photos`）**：顶部横向「回忆故事卡片」+ 照片与家庭视频按拍摄时间混排的 Justified 网格，顶部提供快速筛选胶囊（**全部 / 照片 / 家庭视频 / 收藏 / 伴侣**），右侧常驻等比例可拖拽日期定位滑块与悬浮日期胶囊，支持 `G` 键日历热力图直跳月份、`Shift+点击` 区间连选、`Ctrl/⌘+A` 全选及完整批量操作栏（收藏、归档、层级标签、相册、堆叠、日期/GPS、相对时间与时区偏移、外链与二维码、ZIP 打包、加锁、移入回收站）。
* **探索（`/photos/explore`）、足迹地图（`/photos/map`）、地点（`/photos/places`）、人物（`/photos/people`、`/photos/people/manage`）与回忆（`/photos/memories`）**：自然语言语义/OCR/元数据/标签搜索框、基于 MapLibre GL（暗/亮双主题 Carto 瓦片）的可交互聚类地图与侧边抽屉、国家/省州/城市三级地点浏览、带 250×250 裁切人脸头像与相似人物合并建议/隐藏管理/人脸共享群组的人物墙，以及支持全屏故事播放器的回忆归档页。
* **整理与共享**：**相册（`/photos/albums`）**（含相册地图视图、成员角色管理、退出相册与单图点赞评论）、**共享（`/photos/sharing`、`/photos/partners/$userId`）**（外链创建/编辑对话框、SVG 二维码与专属伴侣时间轴）、**收藏（`/photos/favorites`）**、**最近添加（`/photos/recently-added`）**、**层级标签（`/photos/tags`）**、**归档（`/photos/archive`）**与**物理文件夹（`/photos/folders`）**（按 `LibraryKind.Photos` 与 `LibraryKind.HomeVideos` 自然分库）。
* **工具箱（`/photos/utilities`）与相册设置（`/photos/settings`）**：交互式重复照片清理（逐项勾选保留、保留所选/全部保留/堆叠/忽略/一键去重）、大文件清理、缺失 GPS 批量地图标点、可视化自动工作流规则与执行日志、存储统计、PIN 保护私密保险箱与 30 天回收站；个人相册偏好、私密保险箱 PIN 设置/修改/清除，以及**管理员相册控制台**（后台任务队列、存储模板构建/预览/磁盘迁移、存储完整性巡检与孤儿修复/CSV 导出、每用户存储配额）。

### 7.2 网格与沉浸式看图器体验
* **Justified 等高行布局、全局上传与零闪烁占位**：按日分组保留原始构图与 ThumbHash 占位，支持悬停预览 Live Photo/视频、全局拖拽上传（含递归遍历目录）、`Ctrl/⌘+V` 剪贴板粘贴上传、3 路并发上传与 Screen WakeLock 防休眠，以及全套快捷键（`?` 快捷键面板、`G`、`Space`、`F`、`I`、`Z`、`[`/`]`、`⌘C`、`Delete`、方向键）。
* **影院级查看器（Lightbox）**：预加载相邻 `Preview` 图，支持滚轮/双指高达 8× 缩放与平移、8 手柄交互式拖拽裁剪框（含纵横比预设与三分线辅助）、SVG 人脸框与拖拽手绘标注人脸、底部堆叠胶片条（`↑`/`↓` 切换）、Live Photo/Motion Photo 与 `hls.js` / 浏览器兼容 H.264 SDR 视频播放、相似图查找与单图评论抽屉、可切换 OCR 文本划词复制，以及可折叠详情抽屉（点击修改日期/时区/MapLibre 迷你地图选点、层级标签、XMP Sidecar 写回、EXIF 参数与单图维护任务）。

### 7.3 客厅大屏影院相册与屏保相框（`tvOS`、`Android TV`、电视模式）
* **10 英尺大屏家庭画廊**：面向遥控器设计的回忆精选、旅程、家庭协作相册与人物卡片墙；私密保险箱与隐藏人物严禁在电视端展示。
* **影院级幻灯片与屏保**：以 `imgdsp.wasm` 提取的主色调暗光为底，配合平滑 Ken Burns 缓动运镜，播至 Live Photo 与 4K HDR 家庭视频时经 `PlaybackService` 无缝原位播放，角标优雅呈现拍摄日期、城市与宝宝年龄；**直接联动 Mavio Music 歌单作为背景配乐**，并在家庭视频或实况照片播放原声时自动压低背景音乐音量（Audio Ducking）；支持手机端一键投屏与语音助手唤醒（`SessionService`）。

---

## 8. API 契约（`mavio.photos.v1` 与 HTTP）

### 8.1 Connect 服务（`libs/proto/mavio/photos/v1/`）
* **`TimelineService`**：`GetTimeBuckets`、`GetTimeBucket`（列式 SoA，含签名 `thumb_urls` 与 `preview_urls`）、`GetMapClusters`、`GetCalendarHeatmap`、`ListMemories`、`CreateMemory`、`UpdateMemory`、`DeleteMemory`、`UpdateMemoryAssets`、`GenerateMemories`（含年度回顾）。
* **`PhotoAssetService`**：`GetAssetDetail`、`UpdateAssets`、`ShiftAssetsTakenAt`、`CopyAssetMeta`、`SetAssetEdits`、`RunAssetJobs`、`TrashAssets`、`RestoreAssets`、`DeleteAssetsPermanently`、`EmptyTrash`、`UnlockLockedFolder`、`SetLockedFolderPin`、`CheckAssetsBulk`、`VerifyBackedUpAssets`、`ListStacks`、`GetStack`、`CreateStack`、`UpdateStack`、`RemoveStackAsset`、`Unstack`、`BulkUnstack`、`ListDuplicates`、`ResolveDuplicates`、`DismissDuplicateGroup`、`GetDownloadInfo`、`ListAssetMetadata`、`SetAssetMetadata`、`DeleteAssetMetadata`、`GetPhotoUserSettings`、`UpdatePhotoUserSettings`、`GetStorageStats`。
* **`PhotoAlbumService`**：`ListAlbums`、`GetAlbum`、`CreateAlbum`、`UpdateAlbum`、`DeleteAlbum`、`LeaveAlbum`、`AddAlbumAssets`、`AddAssetsToAlbums`、`RemoveAlbumAssets`、`ReorderAlbumAssets`、`UpdateAlbumMembers`、`ListAlbumActivities`、`AddAlbumActivity`、`DeleteAlbumActivity`、`GetAlbumMapClusters`、`GetAlbumStats`、`GetAlbumContributions`。
* **`PhotoPersonService`**：`ListPeople`、`GetPerson`、`UpdatePerson`、`MergePeople`、`ListClosestPeople`、`ReassignFace`、`CreateManualFace`、`DeleteFace`、`SharePerson`、`UnsharePerson`、`ListClusterGroups`、`CreateClusterGroup`、`JoinClusterGroup`、`LeaveClusterGroup`。
* **`PhotoShareService`**：`ListPartners`、`AddPartner`、`UpdatePartner`、`RemovePartner`、`ListSharedLinks`、`CreateSharedLink`、`UpdateSharedLink`、`DeleteSharedLink`、`AddSharedLinkAssets`、`RemoveSharedLinkAssets`、`VerifySharedLink`。
* **`PhotoSyncService`**：`StreamDelta`（覆盖资产、EXIF、相册、相册关联/成员、互动、标签、堆叠、人物、回忆、用户设置与墓碑共 14 类实体）、`GetSyncCursors`、`AckSyncCursors`。
* **`PhotoSearchService`**：`SearchPhotos`（语义与结构化条件交集过滤，支持标签/相册归属/缺失 GPS/体积/离线过滤与排序）、`SearchSimilar`、`GetRandomPhotos`、`ListLargeAssets`、`ListPlaces`、`ReverseGeocode`、`GetSearchFilters`、`ListPhotoFolders`。
* **`PhotoTagService`**：`ListTags`、`CreateTag`、`UpdateTag`（级联层级前缀重命名）、`DeleteTag`、`TagAssets`、`UntagAssets`。
* **`PhotoWorkflowService`**：`ListWorkflows`、`CreateWorkflow`、`UpdateWorkflow`、`DeleteWorkflow`、`RunWorkflow`、`ListWorkflowLogs`。
* **`PhotoAdminService`**：`PreviewStorageTemplate`、`RunStorageTemplateMigration`、`GetPhotoJobStats`、`RunPhotoJob`、`RunIntegrityCheck`、`ListIntegrityReports`、`ResolveIntegrityReport`、`AdminUpdateUserPhotoQuota`。

### 8.2 Plain HTTP 端点与 CLI
* `OPTIONS`/`POST`/`HEAD`/`GET`/`PATCH`/`DELETE /photos/upload[/{upload_id}]` 与 `PUT /photos/upload/{upload_id}/sidecar`：数据库持久化 IETF 可恢复断点续传接口，支持边写边校验 SHA-256、XMP Sidecar 伴随上传及用户配额拦截（`413`）。
* `GET /photos/media/{id}/{thumb|preview|fullsize|original|video}` 与 `GET /photos/media/faces/{face_id}/thumb`：支持 ETag 缓存、WebP 协商、Web 兼容 H.264 SDR 家庭视频缓存流、250×250 人脸裁切头像、短时效签名 URL 与 EXIF 脱敏。
* `GET /photos/media/{id}/motion`：Android Motion Photo 内嵌 MP4 字节区间的零拷贝 HTTP Range 串流。
* `POST /photos/download/archive[?edited=1]`：选定照片或整本相册的流式 ZIP 打包下载（支持导出编辑后成片及附带 Live Photo 动态视频）。
* `GET /photos/admin/integrity/csv`：管理员存储完整性（未追踪/丢失/校验失败）报告 CSV 导出。
* `GET /s/p/{slug}`：面向外部亲友的匿名或加密网页查看与可选访客供图入口。
* `mavio photos upload`：内置批量导入 CLI 子命令，支持递归扫描目录、SHA-256 秒传去重、自动创建相册、伴随 XMP Sidecar 上传与并发控制。

---

## 9. 分阶段交付

相册按自底向上原则在[路线图](roadmap.zh-CN.md)中分为四个阶段落地：

| 阶段 | 主题 | 范围 |
| :--- | :--- | :--- |
| **P42** | 相册领域、现代格式解码、扫描重构与极速时间轴 | `libs/core` 与 `libs/store` 相册表模型及 SQLite/PG 双方言迁移；`libs/imaging` 零 CGO `imgdsp.wasm` + RAW 内嵌预览 + `ffmpeg` HEIC/AVIF/JXL 回退解码（含 `StripExif`）、EXIF/XMP 解析、方向自动校正、多级缓存与 `pHash`；`libs/geodata` 离线逆地理编码；重构 `libs/library/other.go` 支持 Live Photo / Motion Photo 与自动堆叠；`TimelineService` 列式时间桶、地图聚合、回忆与非破坏性编辑；`HubService` `exclude_photos` 客户端能力位；Web 端三选一弹出菜单、相册空间、虚拟化 Justified 时间轴、年份滑块、沉浸式看图器与物理文件夹视图 |
| **P43** | 上传备份、增量同步、家庭共享与整理工具 | IETF 可恢复 `/photos/upload`、`CheckAssetsBulk` 秒传去重与断点续传偏移及 `StorageTemplate` 规范落盘；`PhotoAlbumService`（虚拟相册、智能相册、Home 协作、点赞评论）、`PhotoPartner`、`SharedLink`（HMAC 短时效授权、密码/过期/EXIF 脱敏/访客供图）、PIN 私密保险箱、30 天回收站（托管清理与外部库防复活隐藏）、多段哈希 `pHash` 重复照片对比合并与流式 ZIP 下载；`PhotoSyncService` 增量同步流与 `libs/client-rust` 本地 SQLite 同步引擎 |
| **P44** | 全端原生体验、手机后台自动备份与客厅 TV 影院 | Web 电视模式客厅画廊、Ken Burns 幻灯片、4K HDR 视频与实况照片混播及 Mavio Music 配乐闪避（已落地）；iOS（`PHPhotoLibrary` + `BGTaskScheduler` + `URLSessionConfiguration.background`）、Android（`WorkManager` + `ContentUriTrigger` + 大视频前台服务）、macOS/Desktop 及 `tvOS`/`Android TV` 原生外壳与 `libs/client-rust` UniFFI 绑定（下一阶段落地，期间通过 `exclude_photos` 保证现有原生端零断档） |
| **P45** | 可选视觉智能（`plugins/photo-analysis`）与助手融合 | 可选 `plugins/photo-analysis`（`CGO_ENABLED=0` Go + `purego` ONNX Runtime，按子能力下载模型、引用计数闲置 TTL 卸载、可选 GPU 容器加速）：InsightFace SCRFD+ArcFace 人脸聚类（`buffalo_l`/`buffalo_s`）、多语言 SigLIP2 `tokenizer.json` + `textual.onnx`/`visual.onnx` 语义搜图、PP-OCRv5 DBNet+CTC 与看图器划词复制、租户隔离进程内 `int8` 量化向量索引（SQLite 与 PostgreSQL 一致）；服务端 `assistant` 相册搜索/相册工具（`libs/intent` 离线语音语法随 P44 原生端同步落地） |

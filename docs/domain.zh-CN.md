# Mavio 领域模型

> [English](domain.md) | 简体中文

> 相关文档：[架构](architecture.zh-CN.md) · [开发指南](development.zh-CN.md) · [测试策略](testing.zh-CN.md) · [路线图](roadmap.zh-CN.md)

领域模型定义在 `libs/core`（Go 包 `core`）中，只依赖标准库；存储、媒体管线、扫描器和 API 都基于这些类型以及 §9 的仓储端口工作。

---

## 1. 概览

```mermaid
erDiagram
    Library ||--o{ Item : contains
    Item ||--o{ Item : "parent of"
    Item ||--o{ Item : "owns extras"
    Item ||--o{ MediaSource : "has versions"
    MediaSource ||--o{ MediaStream : contains
    MediaSource ||--o{ Chapter : contains
    Item ||--o{ Image : has
    Person ||--o{ Image : has
    Item ||--o{ Credit : credits
    Person ||--o{ Credit : "credited in"
    User ||--o{ UserData : has
    Item ||--o{ UserData : "state of"
```

| 实体 | 含义 |
| :--- | :--- |
| `Library` | 媒体库：作为一个整体扫描的一组根目录 |
| `Item` | 媒体库中的节点：可播放条目、容器（剧集、专辑等）或用户整理的合集/播放列表 |
| `MediaSource` | 条目的一个可播放版本：一个文件及其容器信息、流与章节 |
| `MediaStream` | 一条基本流（视频、音频、字幕等），或一个外挂字幕文件 |
| `Image` | 条目或人员的图片 |
| `Person` / `Credit` | 在条目中署名的人员，以及带角色与署名顺序的关联 |
| `Studio` | 条目署名的公司：制片公司、电视网、JAV 的片商或厂牌 |
| `Genre` | 规范类别：稳定的键、各语言名称，以及映射到它的原始词 |
| `ImportList` | 定期把标题加入媒体库的外部列表；绑定到人物、Studio 或合集的列表即关注 |
| `MetadataCandidate` | 刷新未采用、留待复核的值 |
| `User` / `LibraryAccess` / `UserPolicy` / `PlaybackPreferences` / `HomeLayout` | 账户、其媒体库访问记录、其他权限、播放偏好及首页布局 |
| `UserData` | 某个用户对某个条目的状态：是否已播放、续播位置、收藏等 |
| `Job` | 持久化的后台任务 |
| `PluginConfig` | 管理员为某个插件设置的配置 |
| `PluginContainer` | 插件的某个容器依赖如何访问：由服务端运行，或在管理员给出的地址上 |
| `ServerSettings` | 管理员在服务端运行时修改的设置：转码、网络、插件目录、密码重置插件、会话闲置多久后结束 |
| `AccountSettings` | 服务端如何登录用户：安装时选择的模式，以及 mavio.dev 模式下的认领 |
| `APIKey` | 集成调用 API 所用的令牌，以创建它的管理员身份行事 |
| `Activity` | 服务端上发生的事情，记录在活动日志中 |
| `Proxy` | 插件访问站点所经由的 HTTP、SOCKS4 或 SOCKS5 代理 |
| `QualityDefinition`、`QualityProfile`、`CustomFormat`、`DelayProfile`、`ReleaseProfile` | 想要哪些发布及其排序（§13） |
| `TitleRule` | 在解析前改写发布名和文件名（§13.1） |
| `LibraryRule` | 决定电影或剧集加入哪个媒体库、用哪个质量档案（§13.1） |
| `Wanted` | 被监控的电影或剧集如何获取：其质量档案、最低可用状态、新条目监控、季文件夹标志与标签 |
| `EpisodeState` | 获取按季号与集号为剧集的单集保存的内容：其 scene 编号与上次搜索时间 |
| `Download` / `HistoryEvent` / `BlocklistEntry` / `PendingRelease` | 被跟踪的下载、获取事件、不再抓取的发布、留待以后抓取的发布 |
| `ExtraFile` | 与电影或单集文件一同入库的字幕或其他附加文件 |
| `DownloadPathMapping` | 服务端在哪里读取下载客户端报告的文件夹 |
| `Request` / `SeasonRequest` | 用户对一部电影或一部剧集若干季的请求（§13.6） |
| `Issue` / `IssueComment` | 用户就某个条目报告的问题及其讨论（§13.7） |
| `SubtitleProfile` / `SubtitleProfileAssignment` | 电影与单集想要的字幕，以及它被指派到的媒体库、电影与剧集（§14） |
| `SubtitleHistoryEvent` / `SubtitleBlocklistEntry` / `SubtitleSearchAttempt` | 字幕发生的事情、不再下载的字幕、某种语言的失败搜索（§14） |
| `SubtitleWanted` | 电影、JAV 作品或单集缺少的字幕，为缺字幕列表保存（§14） |
| `DisplayPreferences` | 用户对某个客户端如何显示某个视图的设置 |

---

## 2. 标识符

* 所有实体都用 `core.ID` 标识，即 **UUIDv7**（RFC 9562）。ID 按创建时间排序，使数据库索引以追加为主；同一进程生成的 ID 严格递增，即使在同一毫秒内也是如此。
* 文本形式为标准的 `xxxxxxxx-xxxx-7xxx-xxxx-xxxxxxxxxxxx`；`ID` 实现了 `encoding.TextMarshaler`，在 JSON 中表现为字符串。
* 零值 `NilID` 表示"无"（例如顶层条目的 `ParentID`）。

---

## 3. 枚举

所有枚举都是字符串类型，取值为稳定的小写字符串（`DisplayOrder` 保留 Jellyfin 的驼峰写法），在数据库和 JSON 中原样使用。每个枚举都提供全部取值的列表和 `Valid()` 方法。

| 类型 | 取值 |
| :--- | :--- |
| `LibraryKind` | `movies`、`shows`、`music`、`music_videos`、`home_videos`、`books`、`photos`、`mixed`、`jav`（总是成人内容，`LibraryKind.Adult`）、`collections`、`playlists` |
| `StorageClass` | `""`（自动）、`local`、`network`、`cloud` |
| `ItemKind` | `movie`、`series`、`season`、`episode`、`video`、`music_artist`、`music_album`、`track`、`music_video`、`audiobook`、`book`、`photo_album`、`photo`、`folder`、`collection`、`playlist`、`jav`（JAV 作品，`jav` 媒体库中的顶层条目） |
| `ExtraKind` | `trailer`、`clip`、`behind_the_scenes`、`deleted_scene`、`interview`、`scene`、`sample`、`featurette`、`short`、`theme_song`、`theme_video`、`other` |
| `StreamKind` | `video`、`audio`、`subtitle`、`attachment`、`image`、`data` |
| `VideoRange` | `sdr`、`hdr` |
| `VideoRangeType` | `sdr`、`hdr10`、`hdr10plus`、`hlg`、`dovi`、`dovi_hdr10`、`dovi_hlg`、`dovi_sdr`、`dovi_el`、`dovi_hdr10plus`、`dovi_el_hdr10plus`、`dovi_invalid` |
| `AudioSpatialFormat` | `""`（无）、`dolby_atmos`、`dtsx` |
| `ImageKind` | `primary`、`backdrop`、`logo`、`thumb`、`banner`、`art`、`disc`、`screenshot` |
| `ImageCrop` | `""`（整张图）、`sleeve_front` |
| `CreditKind` | `actor`、`guest_star`、`director`、`writer`、`producer`、`creator`、`composer`、`conductor`、`lyricist`、`artist`、`author`、`narrator`、`other` |
| `SeriesStatus` | `continuing`、`ended`、`unreleased` |
| `SeriesType` | `""`（标准：按季号和集号）、`daily`（按播出日期）、`anime`（按绝对集号），即 Sonarr 的剧集类型 |
| `DisplayOrder` | `""`（播出顺序）、`originalAirDate`、`absolute`、`dvd`、`digital`、`storyArc`、`production`、`tv`：取 Jellyfin 的值，除播出顺序外都是 TMDB 剧集组（episode group）的类型；`ParseDisplayOrder` 不区分大小写地读取它们，也接受 Kodi 的 `aired` |
| `Video3DFormat` | `half_sbs`、`full_sbs`、`half_tab`、`full_tab`、`mvc` |
| `MetadataField` | `cast`、`genres`、`production_locations`、`studios`、`tags`、`name`、`overview`、`runtime`、`official_rating` |
| `SubtitleMode` | `""`（遵循流标记）、`always`、`foreign`、`forced`、`none`、`smart` |
| `SortField` | `name`、`date_added`、`premiere_date`、`production_year`、`community_rating`、`runtime`、`index`、`random`、`last_played`、`play_count`、`list_order` |
| `JobState` | `pending`、`running`、`succeeded`、`failed` |
| `Protocol` | `usenet`、`torrent`、`ed2k` |
| `CustomFormatSpecKind` | `release_title`、`edition`、`language`、`indexer_flag`、`source`、`resolution`、`quality_modifier`、`size`、`release_group`、`year`、`release_type`、`variant` |
| `MovieAvailability` | `announced`、`in_cinemas`、`released` |
| `DownloadState` | `downloading`、`import_blocked`、`import_pending`、`importing`、`imported`、`failed_pending`、`failed`、`ignored` |
| `HistoryEventType` | `grabbed`、`imported`、`download_failed`、`file_deleted`、`file_renamed`、`ignored` |
| `PendingReason` | `delay`、`client_unavailable`、`fallback` |
| `ProperDownload` | `prefer_and_upgrade`、`do_not_upgrade`、`do_not_prefer` |
| `ColonReplacement` | `delete`、`dash`、`space_dash`、`space_dash_space`、`smart` |
| `MultiEpisodeStyle` | `extend`、`duplicate`、`repeat`、`scene`、`range`、`prefixed_range` |
| `EpisodeTitleRequired` | `always`、`bulk_season_releases`、`never` |
| `Provider` | `tmdb`、`tmdb_collection`、`imdb`、`tvdb`、`tvmaze`、`anidb`、`anilist`、`anisearch`（动画数据库，每季一个条目）、`douban`（剧集每季一个条目）、`bangumi`（动画每季一个条目）、`musicbrainz_artist`、`musicbrainz_album_artist`、`musicbrainz_album`、`musicbrainz_release_group`、`musicbrainz_track`、`code`（JAV 番号键）（常用取值；插件可使用其他名称） |

---

## 4. 媒体库与条目

### 4.1 媒体库
* `Kind` 决定扫描器如何解读目录；`Paths` 是根目录：服务器文件系统的绝对路径，或 rclone 远端根目录之下的目录 `remote:<remote>:<path>`（`core.RemoteScheme`）。媒体库路径之下的条目与媒体文件的路径，是媒体库路径加斜杠再加文件在其中以斜杠分隔的名称（`core.StoragePath`、`core.StorageName`）；路径与媒体库路径匹配时，`/` 与 `\` 视为同一分隔符（`core.InFolder`、`core.StorageName`），因为 Windows 的媒体库路径之后接的是以斜杠分隔的名称。一个路径最多属于一个媒体库：媒体库的路径不能与其他媒体库的路径相同、包含或被包含（`ErrConflict`）。整理类种类（`LibraryKind.Curated`），即 `collections` 与 `playlists`，存放用户整理的合集与播放列表而非扫描的目录：它们没有路径，从不扫描，每种至多一个媒体库（`ErrConflict`），由服务端在首次需要时创建。
* `StorageClasses` 按路径为部分路径设定 `StorageClass`，用于服务端会判错的存储；每个键必须是 `Paths` 之一，每个值不能是自动（`ErrInvalid`）。其余路径为自动：按所在设备分类。存储类别说明读取文件的代价：`local`（服务器自己的磁盘）、`network`（局域网共享）或 `cloud`（云盘，读取计入配额和限流），并决定服务端自行读取多少媒体（[优化 §2](optimization.zh-CN.md)）。`Library.StorageClassOf` 返回包含某文件或目录的最长路径所设定的类别。
* `ScanInterval` 是定时对账扫描的周期（为零则不定时扫描）；`PreferredLanguage`（ISO 639-1）与 `MetadataCountry`（ISO 3166-1 alpha-2）影响元数据提供者的取数，优先于服务端的设置，次于条目自身的设置。
* `SaveLocalMetadata` 把每个条目的 NFO 文件以及为它选择或下载的图片写到媒体旁边，扫描时再读回；`AutoCollections` 把电影放入以提供者的合集（电影系列）命名的合集，先按 `tmdb_collection` ID 查找，否则按名称，首次需要时创建。
* `ExtractTrickplay` 与 `ExtractChapterImages` 为视频生成缩略图拼图与各章节的图片；`AnalyzeLoudness` 测量音轨的响度。
* `Providers`（`ProviderOrder`）按能力（元数据、图片、字幕、歌词、片段、集列表）以插件 ID 列出媒体库使用的提供者及其顺序：nil 列表按默认顺序使用所有提供者，空列表不使用任何提供者；列表中重复的提供者或空 ID 为 `ErrInvalid`。`DownloadLyrics` 让刷新为没有歌词文件的音轨从媒体库的歌词提供者下载歌词。
* `VirtualEpisodes` 选择刷新以虚拟条目加入剧集的集（§4.8）：`Missing` 为已播出的集，`Unaired` 为今天及以后播出的集，`Specials` 还包括第 0 季的集；`Missing` 关闭时，`GraceDays`（不能为负）让虚拟集在播出后保留这么多天，等待文件到来。
* `Hubs`（`LibraryHubs`）是媒体库在首页与其"推荐"标签页显示的推荐行（每行是一排条目，各是一个观看的理由），以 `HubKind` 列表按顺序给出；nil 列表沿用媒体库种类的默认值，空列表不显示任何推荐行。`LibraryKind.HubKinds` 列出媒体库提供的种类，即其标签页的默认顺序：电影提供继续观看、最近添加、最近上映、评分最高、未看的高分作品、因为你看过、因为你喜欢、同类型更多、主演、导演与重温；剧集相同，但以最近播出与开始观看代替最近上映与未看的高分作品，且没有导演；音乐视频、家庭视频与混合媒体库提供继续观看、最近添加、最近上映与评分最高；音乐、图书与照片提供最近添加与最近上映。首页默认显示电影的最近添加、因为你看过与未看的高分作品，剧集的最近添加与开始观看，以及其他媒体库的最近添加（客户端具备音乐 MV 视图能力后，音乐与音乐视频统一收口至音乐模式，不出现在影视首页、继续观看、影视 Hero 与 Apple TV Top Shelf 中；[音乐 §7.2](music.zh-CN.md#72-各端主应用中的独立音乐空间)；客户端具备相册模式后，照片与家庭视频同样收口至相册模式；[相册 §1](photos.zh-CN.md#1-原则与定位)）。媒体库不提供的种类、重复的种类，或首页推荐行中的继续观看（首页上它跨越所有媒体库），为 `ErrInvalid`。已可观看的请求与热门跨越所有媒体库（`HubKind.Global`），不属于任何媒体库。

### 4.2 条目
所有种类共用一个 `Item` 类型，由 `Kind` 决定哪些字段有意义。这直接对应存储层的一张条目表，避免类型继承体系。

| 字段分组 | 字段 |
| :--- | :--- |
| 标识与层级 | `ID`、`LibraryID`、`ParentID`、`Kind`、`Path`、`UserID`（播放列表所属的用户）、`Virtual`（§4.8） |
| 标题与文本 | `Name`、`SortName`、`OriginalTitle`、`Overview`、`Tagline` |
| 编号 | `IndexNumber`、`ParentIndexNumber`、`IndexNumberEnd`、`AbsoluteNumber`（单集跨季的编号，动画发布即按它编号） |
| 日期与评分 | `ProductionYear`、`PremiereDate`、`EndDate`、`Runtime`、`OfficialRating`、`CustomRating`、`ParentalRating`、`InheritedRating`、`CommunityRating`（0–10）、`CriticRating`（0–100） |
| 分类 | `Genres` 及 `GenreKeys`（它们映射到的规范类别，§6）、`Tags`、`Studios` 及 `StudioIDs`（按顺序匹配到的 `Studio` 实体，§6）、`ExternalIDs`（按 `Provider`）、`ProductionLocations`（制片国家）、`RemoteTrailers`（预告片 URL） |
| 电影与视频 | `CollectionName`（电影系列）、`AspectRatio`、`Video3DFormat`；供获取使用的 `OriginalLanguage`（ISO 639-1，要求 `Original` 的档案取它；剧集也有）、`DigitalReleaseDate` 与 `PhysicalReleaseDate`（最低可用性在 `PremiereDate`（院线上映）之外使用它们）、`AlternativeTitles` 与 `TranslatedTitles`（据此把发布匹配到电影或剧集，包括其中文名）以及 `SecondaryYear`（据此把发布匹配到电影） |
| 音乐 | `Artists`、`AlbumArtists`、`Album` |
| 剧集 | `SeriesStatus`、`AirDays`、`AirTime`、`DisplayOrder`、`SeriesType` |
| 单集 | `AirsBeforeSeasonNumber`、`AirsAfterSeasonNumber`、`AirsBeforeEpisodeNumber`（特别篇的插播位置） |
| 附加内容 | `Extra`（`ExtraKind`）、`OwnerID` |
| 元数据控制 | `MetadataLanguage`、`MetadataCountry`（覆盖媒体库的设置）、`Locked`、`LockedFields`（`MetadataField`） |
| 音频 | `Loudness`：音轨的积分响度，或专辑各音轨按时长加权合并后的响度，单位 LUFS（EBU R128）；`NormalizationGain` 是调整到 −18 LUFS 所需的增益 |
| 获取 | `Monitored`：电影、剧集、季或单集是想要的，文件缺失时要获取，并要升级 |
| 记账字段 | `DateAdded`、`FileModified`、`MetadataRefreshedAt`、`ScanGeneration`（最后看到该条目的扫描）、`MissingSince`（见 §4.7） |

模型以 Jellyfin 为参照，并随路线图演进：某个阶段需要时才加入相应字段。`SortName` 是用户指定的排序名（即 Jellyfin 的 `ForcedSortName`），计算出的排序形式是存储层的键。单集所属的剧集和季是它的祖先条目，不复制名称。锁定的条目或被锁定的字段分组不会被元数据提供者修改；条目自己的 NFO 文件（其中记录了锁定）仍然生效。管理员的编辑直接设置字段，无论是否锁定。

### 4.3 层级
层级通过 `ParentID` 表达；编号使用 `IndexNumber` / `ParentIndexNumber`：

| 媒体库种类 | 层级 | 编号 |
| :--- | :--- | :--- |
| `shows` | `series` → `season` → `episode` | 季：`IndexNumber` 为季号；集：`ParentIndexNumber` 为季号，`IndexNumber` 为集号，多集文件的最后一集记在 `IndexNumberEnd` |
| `music` | `music_artist` → `music_album` → `track` | 音轨：`ParentIndexNumber` 为碟号，`IndexNumber` 为曲号 |
| `movies`、`music_videos`、`home_videos`、`books` | 顶层条目，可放在 `folder` 条目中 | — |
| `jav` | 顶层 `jav` 条目，每个番号一个，其文件为其版本 | — |
| `photos` | `photo_album` → `photo` | — |

剧集只包含季，单集都在季中，与 Jellyfin 的 `SeriesMetadataService` 为剧集单集的每个季号建一个季相同。扫描把在季文件夹外找到的单集（在剧集文件夹中，或在其中不是季的文件夹中）放入剧集中同季号的季，单集没有季号时放入 `Season Unknown`；剧集没有这样的季时，扫描新建一个没有 `Path` 的季，即无文件夹的季。有单集文件进入的虚拟季变为有文件的季；之后发现的季文件夹接管同季号的无文件夹季，保留其 ID、元数据与用户数据。扫描标记完消失的条目之后，单集全部消失的无文件夹季随之标记为缺失，单集全为虚拟的变为虚拟，没有单集的则被删除。

`collection` 和 `playlist` 条目（`ItemKind.IsCurated`）是用户整理的容器，没有 `Path`，位于 `collections` 与 `playlists` 媒体库中。它们没有子条目：条目以有序条目项链接进来（`Link`：条目项 `ID`、`ContainerID` 与 `ItemID`），因此一个条目可以属于多个合集与播放列表，一个播放列表也可以多次包含同一条目。合集是共享的；播放列表属于其 `UserID`，只有播放列表有此字段且必须有。删除条目会删除它的条目项；删除用户会删除其播放列表。

* `ItemKind.IsContainer()` 对用于归组其他条目的种类返回 true（剧集、季、艺人、专辑、相册、文件夹、合集、播放列表）。
* `ItemKind.HasMedia()` 对有可播放文件的种类返回 true（电影、单集、视频、音轨、音乐视频、有声书、JAV 作品）；这些条目拥有媒体源。
* JAV 作品（`jav`）有显示形式的 `Code`、规范化的 `CodeKey`（同一媒体库内唯一：`ErrConflict`，由媒体库计算，存储只保证唯一）以及 `JAVSystem`：`censored`、`amateur`、`uncensored`、`fc2`、`mib` 或 `unsure`。只有 `jav` 条目有番号，且每个都有。`Adult` 标记成人内容：存储在每次写入时推导，成人媒体库的每个条目都为 true，并将其 `ParentalRating` 设为 `AdultRating`（1000）；合集的值取自调用方，因此 JAV 媒体库创建的合集是成人的。

### 4.4 附加内容
预告片、花絮、主题曲等附加内容是普通条目：设置 `Extra`，并用 `OwnerID` 指向所属条目。查询默认排除附加内容，除非设置 `ItemQuery.IncludeExtras`；`ItemQuery.OwnerID` 列出某个条目的附加内容。

### 4.5 规则（`Item.Validate`）
* 必须有 `ID`、`LibraryID`、合法的 `Kind` 和非空的 `Name`；条目不能是自己的父级。
* 设置了 `Extra` 的条目必须使用合法的 `ExtraKind`，并有 `OwnerID`。
* `CommunityRating` 在 0–10 之间，`CriticRating` 在 0–100 之间，`ParentalRating` 不能为负。
* `Video3DFormat`、`DisplayOrder`、`SeriesType` 与 `LockedFields` 必须是已知取值；`AirDays` 必须是星期几。
* 只有电影、剧集、季、单集和 JAV 作品可以是 `Virtual`；虚拟条目没有 `Path`，也不能是附加内容。

### 4.6 分级
`OfficialRating` 是公布的内容分级（如 "PG-13"）；用户设置的 `CustomRating` 优先于它；`ParentalRating` 是分级（自定义分级，否则官方分级）在条目元数据国家（否则取媒体库的，再否则取美国）分级体系中的分数：它所代表的最低年龄，适合所有年龄的内容为零，成人内容为 1000 及以上；未分级内容以及任何分级体系都不认识的分级为 nil。元数据刷新时用 `metadata.RatingScore` 计算它，即 Jellyfin 在其各分级体系上的查找：先查该国体系，再查美国体系与其他体系；去掉 "Rated" 与国家前缀（"DE:"、"IT-"）；纯年龄（"16"、"18+"、"-12"）按原值采用；以 "/" 分隔的列表取第一个能解析的条目。Jellyfin 的子分数（如 "TV-PG" 与 "TV-PG-V" 的区别）不保留。`InheritedRating` 是分级过滤比较的分数：条目自身的 `ParentalRating`；条目未分级时取最近一个有分级的祖先的分数。因此，与 Jellyfin 一样，分级高于用户上限的剧集中未分级的单集会随剧集一起被隐藏。存储层在每次写入时推导它，被写入条目的后代也一并更新；传给 `Upsert` 的值被忽略。分级限制（`ContentLimits.MaxParentalRating`）比较的是这些分数。同理，`InheritedTags` 是条目及其祖先的标签，去掉首尾空白并转为小写（`LabelKey`），供访问记录的标签匹配，因此给剧集加上标签即给其各集加上了标签；存储层同样在每次写入时推导它。

---

### 4.7 缺失条目
每次媒体库扫描都有一个世代，比上一次多一。扫描为看到的条目记下自己的世代；完整扫描没有看到的、有路径的条目被标记为缺失（`MissingSince`）而不是删除，因此暂时不可用的挂载点不会丢失任何东西。扫描无法读取的文件夹，其条目保持原状：存在的仍存在，缺失的仍缺失。缺失条目在查询中隐藏（除非设置 `ItemQuery.IncludeMissing`），文件重新出现时恢复，超过宽限期后被清除。`MarkMissing` 返回它标记的条目，以便取消监控文件丢失的想要剧集的单集（§13.2）。

### 4.8 虚拟条目
虚拟条目是从元数据得知、但媒体库没有其文件或文件夹的电影、剧集、季、单集或 JAV 作品，与 Jellyfin 的虚拟条目相同（虚拟剧集是为获取而添加的剧集，§13.2）；与缺失条目（§4.7）不同，媒体库从未有过它。虚拟条目在查询中隐藏，除非设置 `ItemQuery.IncludeVirtual` 或 `OnlyVirtual`。

* 刷新剧集时按顺序询问媒体库的集列表提供者（`ProviderOrder.Episodes`），第一个认识该剧集的提供者按剧集的 `DisplayOrder` 编号列出它的季和集。随后刷新像 Jellyfin 的 TMDB 缺失集提供者那样：为每个列出的、剧集中没有单集占据且媒体库的 `VirtualEpisodes` 想要的集，在其季中创建虚拟集，剧集没有该编号的季时创建虚拟季，并像扫描到的季一样经媒体库的元数据提供者刷新一次，使把每一季作为独立作品的提供者（豆瓣）在任何文件到来之前就给出它的 ID；更新之前创建的虚拟集，把它们移到编号所在的季，并在单集文件占据它们、超过 `GraceDays`、或不再想要时删除它们。变空的虚拟季被删除。
* 虚拟条目属于其外部 ID 中有该提供者 ID 的集列表提供者；其他提供者的虚拟条目不受影响。
* 被监控（monitored）的剧集列出全部集，无论是否已播出，并一直保留；其特别篇按 `Specials` 处理。监控剧集或更改其显示顺序会立即排队刷新它。
* 扫描按编号找到虚拟季或虚拟集的文件时，把该条目变为实体条目，保留其 ID、元数据和用户数据；多集文件会删除它所包含的其他虚拟集。多集文件的条目以其各集标题用 ` / ` 连接命名，与 Jellyfin 的 NFO 解析器和单集提供者相同，从而没有自己条目的各集的标题仍然可知，供再次给该文件命名。

## 5. 媒体源、流与章节

* `MediaSource` 是条目的一个可播放版本；一个条目可以有多个版本（如 4K 和 1080p），以 `Name` 及其 `Variant` 区分：`Edition`（版本名称）、`HardSubLanguage`（烧进画面的字幕语言）与 `Uncensored`（`leak` 为流出的无码母带，`crack` 为对有码视频去码，含 AI 去码；两者皆非时为空）。它记录 `Path`（设置 `Disc` 时为 DVD 或蓝光文件夹）及其后续的分段文件 `Parts`、`Container`（ffprobe 的格式名，Matroska 记为 `mkv`，MPEG-TS 记为 `ts`）、`Size` 与 `Modified`（扫描据此判断文件是否变化）、`Duration`、`Bitrate`、`Streams` 与 `Chapters`、用于切分 HLS 分片的视频 `Keyframes`（提取前为 nil，文件没有关键帧时为空列表）、`ProbedAt`，以及文件的 OpenSubtitles 哈希 `FileHash`：首次为该文件搜索字幕时计算，此后文件不变便不再读取。
* `MediaStream` 是一条基本流；外挂字幕文件也表示为流，此时设置 `ExternalPath`，`Index` 为排在内嵌流之后的合成序号。编解码器名称沿用 ffprobe（`hevc`、`eac3`、`subrip` 等）；`CodecTag` 保留容器标签（如 `hvc1` 与 `hev1`），这对直放判断很重要；`Language` 使用 ISO 639-2/B；外挂文件名给出文字或地区时，使用带文字或地区的标签（`zh-Hans`、`zh-Hant`、`pt-BR`）。
* 视频流带有 `Crop`，即通过采样帧找出的黑边（未检测时为 nil，没有黑边时为零值）。`IsDolbyVisionEnhancement` 识别独立的杜比视界增强层轨道：其配置有增强层而没有基础层；它依赖于基础层，从不被选为要播放的视频。
* 所有流都记录编解码器、profile、level、码率（未知时为零）、语言、标题、注释、时基，以及默认、强制、听障、原始音轨标记。
* 视频流记录尺寸、平均帧率 `FrameRate` 与 `RealFrameRate`（`Rational`，如 24000/1001）、像素格式与位深、色彩描述（范围、原色、传递特性、色彩空间）、杜比视界配置记录（`DolbyVision`：版本、profile、level、基础层兼容 ID、RPU / EL / BL 是否存在）、HDR10+ 标记、隔行、旋转、采样与显示宽高比、是否变形像素、参考帧数，以及 H.264 是否为长度前缀格式（`AVC`、`NALLengthSize`）。
* 与 Jellyfin 一样由字段推导：`VideoRange()` 与 `VideoRangeType()` 由传递特性、杜比视界记录、编码标签与 HDR10+ 标记得出；`SpatialFormat()`（Dolby Atmos、DTS:X）由音频 profile 得出；`IsTextSubtitle()`、`IsPGSSubtitle()`、`IsVobSubSubtitle()` 由字幕编码得出（位图字幕只能烧录）。
* 音频流记录声道数、声道布局、采样率与位深。
* `Chapter` 是带名称的起始位置，可附带提取出的图片（`ImagePath`）。
* 附加在容器中的文件（如 ASS 字幕所用的字体）是类型为 `attachment` 的流，`Title` 为其文件名，并记录 `MimeType`。
* `ItemLocalization` 以另一种 `Language`（ISO 639-1）保存电影、剧集、季或单集的 `Name`、`Overview` 与 `Tagline`，并记录取得时间 `FetchedAt`；每个条目每种语言至多一份，`Apply` 将其非空字段覆盖到条目上，排序名不变。元数据语言跟随客户端的条目（见 MetadataSettings）以 `FallbackMetadataLanguage`（`en`）刷新，另外保存客户端读取的各语言。
* `Trickplay` 描述条目在某一宽度下的缩略图拼图：每隔 `Interval` 截取一张 `Width` × `Height` 的缩略图，每张拼图横排 `TileWidth`、竖排 `TileHeight` 张，共 `ThumbnailCount` 张（`Sheets` 张拼图），以及播放时占用的 `Bandwidth`。每个条目在每种宽度下至多一份。
* `MediaSegment` 是客户端可提供跳过的一段：从 `Start` 到 `End` 的 `intro`、`outro`、`recap`、`preview` 或 `commercial`，并记录找到它的片段提供者。
* 规则：媒体源必须有 `ID`、`ItemID` 和 `Path`，大小、时长和码率不能为负；每条流必须有合法的 `Kind`，序号、尺寸和声道数不能为负。

---

## 6. 图片、人员与署名

* `Image` 属于某个条目、人员或 Studio（`OwnerID`），并有 `Kind`；同一种类的多张图片按 `Index` 排序（如多张背景图）。它记录本地 `Path` 和/或来源 `RemoteURL`、尺寸，以及 `Blurhash` / `Thumbhash` 占位图。图片至少要有本地路径或远程地址之一。远程图片的 `Crop` 是下载时保留的部分：`sleeve_front` 保留封套的正面，即「封底、书脊、正面」并排的 JAV 封面中的竖版海报。
* `Person` 记录姓名、简介、生卒信息、`Gender`（`female`、`male` 或空）、`Aliases`（`PersonAlias`：曾用名、读音、罗马字与译名，各带可选的 `Language`）、`ExternalIDs`，以及 `DetailsFetchedAt`：上次向探索提供者询问其简介的时间，此前为 nil。
* 人物**匹配**依次按外部 ID、名称、别名，不区分大小写；只有一个拉丁词的名称（`SingleWordName`）只按外部 ID 匹配。把一个人物**合并**到另一个时，把其别名、外部 ID、署名（目标在同一条目上已有同类署名的丢弃）、图片（目标没有图片时）与关注移到目标，把其名称加为别名，然后删除它。
* `Studio` 是条目署名的公司，属于一种 `StudioKind`：`studio`（制片公司）、`network`（电视网），以及 JAV 的 `maker`（片商）与 `label`（厂牌）。它有 `Name`、`OriginalName`、`Aliases`、`ExternalIDs`（两个 Studio 不能共用一个：`ErrConflict`）和 Logo（种类为 `logo` 的图片）。Studio 依次按外部 ID（不限种类）、名称或原名、别名匹配，名称与别名只匹配同种类的 Studio。合并时把被合并 Studio 的名称与外部 ID 加到目标，把其条目与关注指向目标，目标没有 Logo 时移来其 Logo，然后删除它；删除 Studio 会把它从条目中移除。条目在 `Studios` 中保存其 Studio 的名称，在 `StudioIDs` 中保存实体；刷新两者都写。
* `Genre` 是规范类别：形如 `<namespace>:<name>` 的 `Key`（`tmdb:878`、`jav:creampie`）、按语言的 `Names`，以及映射到它的原始词 `Aliases`。词表由插件提供；`GenreRepository.Merge` 按键并入一份词表。`NameIn` 给出某种语言的名称，依次回退到去掉地区或书写系统的语言、英语、任意一种。条目在 `Genres` 中保存类别的显示名，在 `GenreKeys` 中保存规范类别。
* `MetadataCandidate` 是刷新未采用的、某条目某字段组（`MetadataField`）的值：来源意见不一的值（`sources conflict`）、身份不唯一的人物或 Studio（`identity not unique`，可能对应的实体在 `Matches` 中）、映射不到任何类别的类别词（`genre not mapped`），或与另一条目冲突的番号。它记录 `Value`、`Sources`、`Status`（`pending`、`accepted`、`rejected`）与 `Reason`。刷新替换条目的待复核候选，且不再加入同一字段已被拒绝的值；接受一个候选会把它写入字段并锁定该字段组。
* `Credit` 把人员关联到条目，包含 `CreditKind`、可选的 `Role`（饰演的角色或更具体的职务）以及署名顺序 `Order`。

---

## 7. 用户

* `User` 的 `Name` 唯一且不区分大小写，`Kind`（[账户 §4.1](accounts.zh-CN.md#41-用户)）为 `administrator`（每台服务器恰有一个，由唯一索引保证；`IsAdmin` 判断）、`member`，或 `managed`——没有凭据、只能通过切换进入的用户。用户用自己的凭据登录，或通过 `AuthProvider` 指定的插件认证；托管用户没有 `AuthProvider`。在 mavio.dev 模式下，`AccountID` 是用户的 Mavio 账户，唯一，且不与 `AuthProvider` 同时出现；`DisplayName` 是该账户的显示名，设置时客户端以它代替 `Name` 显示。`Disabled` 禁止用户登录。
* 托管用户可以有 `RestrictionProfile`，其他用户不可以：`younger_child`、`older_child` 或 `teen`，分别允许分级分数不超过 6、12 和 16（G 与 TV-G；PG 与 TV-PG；PG-13 与 TV-14），且不允许未分级条目。`User.EffectiveAccess` 给出生效的访问记录：在 `Access` 上应用档案的限制（较低时），并设置 `BlockUnrated`；除管理员外，`AllowAdult` 关闭或用户有限制档案时设置 `HideAdult`；`AdultPlacement` 为 `hidden` 的用户也设置；用户有 `NoAdult` 时也设置，包括管理员，该字段由服务器在没有插件提供 JAV 元数据或设备的会话隐藏成人内容时设置，从不存储；成人内容未被隐藏且位置为 `mixed` 时设置 `MixAdult`。
* `AdultPlacement`（`User.AdultPlacement`）是用户自己对其可见的成人内容出现在哪里的选择（[JAV §10](jav.zh-CN.md#10-成人内容隔离)）：`hidden`、`separate`（默认，即空值）或 `mixed`。
* `Credential` 是独立模式下用户登录或切换所用的凭据，与用户分开存放，带有 `CreatedAt` 与 `LastUsedAt`。其 `Data` 对 `password` 和四位数字的 `pin` 是 PHC 格式的哈希（如 `$argon2id$…`），对 `totp` 是密封的秘密，对 `passkey` 是公钥凭据；通行密钥还有 `Name`。除通行密钥外，每个用户每种凭据至多一个（`CredentialKind.Single`）；删除用户时一并删除其凭据。PIN 用于保护切换到该用户，从不用于登录。
* `LibraryAccess` 是用户的媒体库访问记录（[账户 §3.3](accounts.zh-CN.md#33-媒体库访问)）：
  * `Libraries` 把访问限制在列出的媒体库内（nil 表示全部）；由 `CanAccessLibrary` 判断。
  * 其 `ContentLimits`：`MaxParentalRating` 是允许的最高分级分数（"PG-13" 这类内容分级按国家分级体系映射为分数；nil 表示不限制，为零表示只允许适合所有年龄的内容）；设置了上限时，`BlockUnrated` 会隐藏没有分级的条目；`AllowedLabels` 非空时只显示带有其中之一的条目，`BlockedLabels` 隐藏带有其中任何一个的条目，均与 `InheritedTags` 匹配（各至多 100 个）。
  * `AllowDownload`。
  * `AllowAdult` 让用户看到成人内容，默认关闭；`ContentLimits.HideAdult` 由此推导、从不存储，用于隐藏成人内容；`MixAdult` 同样推导、从不存储，让成人内容进入跨库的地方。`CanSeeLibrary` 在 `CanAccessLibrary` 允许且该库不是被隐藏的成人媒体库时允许该库。
* `UserPolicy` 是用户的其他权限：`AllowTranscoding`、`MaxStreamingBitrate`（比特每秒，为零表示不限）与 `MaxSessions`（为零表示不限）。
  * `Requests`（`RequestPermissions`）：用户能否请求电影与剧集、其各类请求是否自动通过，以及能否报告问题；`MovieQuota` 与 `SeriesQuota` 是用户自己的配额（§13.6），nil 表示使用服务端的配额。管理员可以做所有这些事，且不受配额限制。
* `LibraryAccess.CanAccess` 在条目所属媒体库被允许、且其 `ContentLimits` 允许（`Allows`）时允许访问：设置了最高分级时，其分级分数（`ParentalRating`，没有时取 `InheritedRating`）不超过该值，未分级条目除非设置了 `BlockUnrated` 否则放行；在 `HideAdult` 下不是成人内容；其标签也须通过，与条目查询的限制一致。`User.CanAccess` 允许用户访问自己的播放列表、不允许访问他人的播放列表，与媒体库访问无关；对其他条目则应用 `User.EffectiveAccess`。
* `PlaybackPreferences`：按偏好顺序排列的音频与字幕语言（ISO 639-2/B；没有字幕语言时跟随客户端的语言）、显示在主字幕之下的次字幕的语言 `SecondarySubtitleLanguages`（初始为无）、`SubtitleMode`、是否优先选择默认音轨而非偏好语言，以及 `SubtitleAppearances`，即字幕在每种 `DeviceKind`——手机、平板、电脑与电视——上的样子（[客户端 §6.3.36](clients.zh-CN.md#6336-字幕外观)），各为一个 `SubtitleAppearance`：是否跟随系统字幕样式，大小、字体、粗细，文字、边缘与背景的颜色（`#RRGGBBAA`），边缘，距画面底部的边距，次字幕的字号与颜色，以及 SSA 与 ASS 样式让步的程度。用户未选择的类型为 `DefaultSubtitleAppearance(kind)`，按该类设备的观看距离设定大小与位置；`SubtitleAppearance(kind)` 给出其一及是否为用户所选。更新偏好时保留这些样子；`UpdateSubtitleAppearance` 为若干类型设定样子（未设置的字段取各类型原有的），或恢复为默认。
* `HomeLayout`（`User.Home`）是用户的首页在每个客户端上的显示方式：`Pinned` 时只显示 `Libraries` 所列的媒体库并按其顺序，否则显示用户可访问的每个媒体库；ID 在 `HiddenHubs` 中的推荐行不显示。
* `UserData` 是某个用户对某个条目的状态：`Played`、`PlayCount`、续播位置 `Position`、上次选择的音频/字幕流（字幕为 `-1` 表示关闭）与次字幕流 `SecondarySubtitleStream`（`-1` 表示无）、`Favorite`、可选的 0–10 分 `Rating` 以及时间戳。没有记录表示"从未交互"。
* 播放条目时按 Jellyfin 的规则更新其 `UserData`（`RecordPosition`）：位于时长前 5% 的位置不保留；超过 90% 或距结尾不足一秒时标记为已播放并清除位置；短于五分钟的条目越过前 5% 即标记为已播放。有声书改用距开头与距结尾各五分钟。没有时长的条目任何一次播放都算播完。只有视频、有声书与书籍保留续播位置；音乐曲目只标记已播放；其他类型两者都不支持。每次播放到结束，`PlayCount` 加一。
* **下一集**（`NextEpisode`），与 Jellyfin 相同：剧集的下一集是按季号与集号排在最后一个已播放单集之后的第一个未播放的常规单集（位于更后的季，或同一季中更后的位置即算在其后）；一集都没有播放过时是第一集。特别篇（第 0 季）不参与，除非用 `AirsBeforeSeasonNumber` 或 `AirsAfterSeasonNumber` 标明了位置；这些特别篇按播出顺序插入其间，播放后即被跳过。有续播位置的单集除非明确要求，否则不提供：它属于继续观看。
* **播出顺序**（`CompareAiredOrder`），即 Jellyfin 的规则：常规单集按季号与集号排序，再按首播日期；特别篇按它在哪一季之前或之后播出以及在哪一集之前播出（`AirsBeforeEpisodeNumber`）排位，给出了集号时排在该集之前，否则排在该季之前；特别篇之间按这一位置及其自身编号排序；其他条目排在单集之后。
* `AuthSession` 是一个已登录的客户端：用户某一台设备（`DeviceID`、`DeviceName`、`Client`、`ClientVersion`）的会话，绑定该设备 32 字节的 Ed25519 公钥（`DeviceKey`），带有 `CreatedAt` 与 `LastSeenAt`。其访问令牌不保存。从同一设备再次登录会替换该设备的会话；删除用户会删除其会话。`HideAdult` 对使用设备的任何人隐藏成人内容：它对一个 `DeviceID` 的所有会话一起设置和清除，在设备上新建的会话从该设备的其他会话继承它。`SwitcherID` 是把会话切换到当前用户的管理员；会话的用户是管理员或 `SwitcherID` 已设置时，`CanSwitch` 允许它切换用户（[账户 §4.4](accounts.zh-CN.md#44-用户切换)）。
* `Invitation` 是邀请链接（[账户 §4.3](accounts.zh-CN.md#43-加入与登录)）：其令牌的 SHA-256 散列 `TokenHash`、它创建的成员的访问记录 `Access`、`MaxUses`（1 到 100）与 `Uses`、`ExpiresAt` 与 `CreatedAt`。带 `UserID` 时它改为把该托管用户转为成员，只能使用一次；删除该用户会删除它。`Usable` 表示它是否仍可接受。

---

## 8. 后台任务

`Job` 是保存在数据库中的持久化后台任务（扫描、元数据刷新、图片提取等）。

* `Kind` 标识任务类型（如 `library.scan`）；`Payload` 是该类型的参数，通常为 JSON。
* `UniqueKey` 用于去重：若已有相同 key 的待执行任务，再次入队不做任何事（如 `library.scan:<媒体库 ID>`）。执行中的同 key 任务则不会阻止入队：新任务排入队列，待执行中的任务结束（或其过期租约被接管并结束）后才被租用，从而在任务读取输入之后才请求的工作不会丢失，且同一 key 的两个任务永不同时执行。
* 工作者按优先级（其次按 `RunAt`）**租用**到期的任务；租约在 `LeaseExpiresAt` 到期且未续租时，任务重新变为可用，因此工作者崩溃也不会丢失任务。`Attempts` 统计的是租用次数，因此因崩溃中断的尝试也会计入。
* `Extend`、`Complete` 与 `Fail` 要求调用者持有租约；租约已过期并被接管的工作者会得到 `ErrConflict`。
* `Complete` 保存任务的 `Result`，即其所做之事的摘要（如插件任务下载了哪些模型），随已结束的任务显示；处理器以 `library.SetResult` 设置它，无可报告时为空。
* 一次尝试失败后，在 `RetryDelay(attempts)` 之后重试——30 秒，此后翻倍（1 分钟、2 分钟……），最长一小时——若其错误说明的需等待时间更长，则在其之后（`RetryAfter`，例如限制调用的存储所说明的），直到达到 `MaxAttempts`，此时任务变为 `failed`。若在其执行期间已有同 key 的任务入队，则由后者代替重试，该任务立即变为 `failed`；错误被标记为 `Final`（重试也无济于事，例如被取消）的任务同样立即变为 `failed`。
* 状态流转：`pending` → `running` → `succeeded` / 重试时回到 `pending` / `failed`。
* `JobQuery` 按 ID、类型与状态列出任务，最近创建的在前；已结束的任务在一周后由每日运行的 `jobs.cleanup` 任务清除，该任务还会删除空闲的会话、过期的邀请与旧的搜索记录（§9.2），以及元数据目录中已不存在的条目的目录（在其最后一次改动一天之后）。

---

## 9. 仓储端口

`core.Store` 是访问存储的唯一入口；`libs/store` 为 SQLite 与 PostgreSQL 实现它。其他模块只依赖这些接口。

| 端口 | 职责 |
| :--- | :--- |
| `LibraryRepository` | 增删改查；删除媒体库会删除其全部条目 |
| `ItemRepository` | `Get`、`GetByPath`、`GetByCode`（按番号键取媒体库的 JAV 作品，含虚拟条目）、`Query`（分页）、`Walk`（按 ID 顺序以 `iter.Seq2` 流式返回全部匹配项）、按 ID 批量 `Upsert`（同一媒体库内路径唯一：`ErrConflict`）、`Delete`（级联删除后代、附加内容、媒体源、图片、署名与用户数据）、供扫描使用的 `MarkSeen`、`Touch`、`MarkMissing` 与 `PurgeMissing`（见 §4.7）、`Values`（去重后的流派、标签、工作室、艺人或出品年份及其条目数，见 §9.2） |
| `MediaSourceRepository` | 列出并 `Replace` 条目的媒体源 |
| `ImageRepository` | `Get` 单张图片；列出一个所有者的图片，或一次列出多个所有者的图片（`ListForOwners`），并 `Replace` 它们 |
| `PersonRepository` | `Get`、不区分大小写的 `FindByName`、批量 `Upsert`、`Search`（有署名的人员及其条目数，见 §9.2）、列出并 `Replace` 条目的署名、`Match`（依次按外部 ID、名称、别名，§6）、`Merge` |
| `UserRepository` | 增删改查、不区分大小写的 `GetByName` 与 `GetByAccountID` |
| `CredentialRepository` | 用户的凭据：`List`（按创建先后）、按单一种类 `Get`、`Put`（添加凭据，或更新同 ID 的凭据；单一种类的凭据替换该用户原有的那个）、按种类 `Delete`、`Remove` 单个凭据 |
| `UserDataRepository` | `Get`（不存在时返回 `ErrNotFound`）、按一组条目 `GetMany`、`Put` |
| `AuthSessionRepository` | `Create`（替换该用户在同一设备上的会话）、`Get`、`ListForUser`（按最近活动排序）、`Touch`、`Switch`（把会话转给另一个用户并记录切换者）、`SetHideAdult`（对一台设备的所有会话）、`Delete`、`PurgeIdle`（某一时间之前最后活动的会话） |
| `InvitationRepository` | `Create`、`GetByTokenHash`、`List`（最新的在前）、`Use`（原子地计入一次使用；未知、已用完或已过期时返回 `ErrNotFound`）、`Delete`、`PurgeExpired`（某一时间之前过期的邀请） |
| `JobQueue` | `Enqueue`（报告是否入队）、`Lease`、`Extend`、`Release`（不消耗重试次数将已租约任务归还为待执行）、`Complete`、`Fail`、`Cancel`（立即结束待执行任务）、`List`（分页，见 §8）、`Purge` 清除某时间之前结束的任务 |
| `ScanRepository` | 媒体库扫描的 `NextGeneration`；每个已扫描文件夹的 `FolderState`（`ModTime`、`FileID`、`Entries`），由 `PutFolders` 记录，文件夹消失后由 `DeleteFolders` 移除 |
| `ItemRepository`（整理类） | `Links` 按顺序列出合集或播放列表的条目项；`ReplaceLinks` 设置它们，保留给定的 ID，并为没有 ID 的条目项分配新 ID |
| `PluginConfigRepository` | `Get` 某个插件的配置（从未配置时返回 `ErrNotFound`），`Put` 写入并替换之前的配置，`Delete` 删除 |
| `PluginContainerRepository` | `List` 某个插件的容器依赖，`Put` 写入一个并替换之前的，`Delete` 删除一个或某插件的全部 |
| `StorageJobRepository` | 按类型与键 `Get` 存储任务（未保存时返回 `ErrNotFound`），`List` 某一类型的任务（最早在前），`Put`（替换类型与键相同的任务，保留其创建时间），`Delete` |
| `DisplayPreferencesRepository` | `Get` 用户对某个客户端视图的偏好（从未设置时返回 `ErrNotFound`），`Put` 写入并替换之前的偏好 |
| `SettingsRepository` | `Get` 服务端设置（保存之前为默认值），经 `Validate` 后 `Put` 写入，只写与已保存内容不同的分组；`Accounts`（保存之前为零值）与 `PutAccounts` 读写账户设置 |
| `APIKeyRepository` | `Create`、`GetByTokenHash`、`List`（最新的在前）、`Touch`、`Delete`；删除用户时一并删除其密钥 |
| `ActivityRepository` | `Add`、`List`（分页，最新的在前，可按时间、用户、类型与最低严重程度筛选）、`Purge` 清除某时间之前的活动 |
| `ProxyRepository` | `List`（按名称排序）、`Get`、`Put`（按 ID 插入或替换；名称或地址相同时返回 `ErrConflict` 并指出该代理）、`Delete` |
| `LocalizationRepository` | `Get` 取得条目在某语言下的本地化、`GetMany` 取得多个条目在某语言下的、`Languages` 列出条目已有的语言、`Put` 写入（替换之前的；搜索会匹配其名称） |
| `TrickplayRepository` | `Put` 某条目在某宽度下的拼图（替换之前的）、`List` 某条目的拼图（最窄的在前）、`Delete` 删除 |
| `MediaSegmentRepository` | `List` 某条目的片段（按开始时间）、`Replace` 替换 |
| `QualityDefinitionRepository` | `List` 某类型的定义（保存之前为空）、`Replace` 替换 |
| `QualityProfileRepository`、`CustomFormatRepository`、`DelayProfileRepository`、`ReleaseProfileRepository` | `Get`、`List`、`Put`（按 ID 插入或替换）、`Delete`；约束见 §13 |
| `TitleRuleRepository` | `Get`、`List`（先是按位置排列的全局规则，再是各条目的规则）、`ListForItem`、`Put`、`Delete`；删除条目会删除其规则 |
| `LibraryRuleRepository` | `Get`、`List`（按种类与位置排列）、`Put`、`Delete`；删除媒体库会删除其规则 |
| `WantedRepository` | `Get`（从未想要时为 `ErrNotFound`）、`List` 某些条目或全部、`Put`、`Delete`；删除条目时一并删除 |
| `EpisodeStateRepository` | `List` 某剧集按季与集排序的状态、`PutSceneNumbering`（替换某剧集各集的 scene 编号，保留其搜索时间）、`Searched`（记录单集被搜索的时间）；删除剧集时一并删除 |
| `DownloadRepository` | `Get`、`GetByDownloadID`（按插件、客户端与客户端的 ID）、`List`（分页，按条目与状态，最近抓取的在前）、`Put`、`Delete` |
| `HistoryRepository` | `Add`、`List`（分页，最新的在前，按条目或其剧集、类型、下载 ID 与时间）、`Purge` 清除某时间之前的事件、`MoveItems`（把条目的事件交给取代它们的条目） |
| `BlocklistRepository` | `Add`、`List`（分页，最新的在前，某条目的或全部）、`Delete` |
| `PendingReleaseRepository` | `List` 某条目的或全部（最早的在前）、`Add`、`Delete` |
| `ExtraFileRepository` | `List` 某条目的（按路径）、`Put`（插入或替换）、`Delete` |
| `DownloadPathMappingRepository` | `List`、`ReplaceClient` |
| `RequestRepository` | `Get`、`List`（分页，可按用户、状态、类型、TMDB ID 与条目筛选，最新创建或最近修改的在前）、`Put`（按 ID 插入或替换）、`Delete`、`QuotaUsed`（见 §13.6）；删除用户会删除其请求 |
| `IssueRepository` | `Get` 与 `List`（分页，带评论）、`Put`、`AddComment`、`Delete`；删除条目或用户会删除其问题 |
| `SubtitleProfileRepository` | `Get`、`List`（按名称）、`Put`（按 ID 插入或替换；名称唯一：`ErrConflict`）、`Delete`（同时删除其指派） |
| `SubtitleProfileAssignmentRepository` | `Get` 某个目标的指派（没有时为 `ErrNotFound`）、`List` 一些目标的或全部、`Put`（替换该目标的指派；目标或档案不存在时为 `ErrNotFound`）、`Delete`；删除媒体库或条目会删除它 |
| `SubtitleHistoryRepository` | `Add`、`List`（分页，最新在前，可按条目或其剧集、动作与时间筛选）、`SetTranslation`（事件的翻译记录）、`Purge` 某时间之前的事件 |
| `SubtitleBlocklistRepository` | `Add`、`List`（分页，最新在前，某条目的或全部）、`Delete`、`Clear` |
| `SubtitleSearchAttemptRepository` | 按语言 `List` 某条目的记录、`Record` 一次失败搜索（保留首次时间，替换最近时间） |
| `SubtitleWantedRepository` | `Put` 某条目的行（无缺少时删除）、`Delete`、按媒体库与路径 `List` 现存条目中所要类型的行 |
| `SearchRepository` | `Record` 一次搜索（替换该投票者对该搜索词的记录）、`List` 某时间以来的记录（最新在前）、`Prune` 删除某时间之前的记录及最新若干条以外的记录；见 §9.2 |
| `StudioRepository` | `Get`、`GetMany`、`List`（分页，按名称排序，可限种类，按名称与别名搜索）、`Create` 与 `Update`（外部 ID 已被占用时返回 `ErrConflict`）、`Delete`、`Match`、`Merge`（见 §6） |
| `GenreRepository` | 按键 `Get`、按键前缀 `List`、`Merge`（给出的名称替换同语言的名称，别名追加）、`Replace`、`Delete`（同时从条目中移除）、`MatchAlias`（一个词按别名或名称映射到的键） |
| `ImportListRepository` | `Get`、`List`（按名称排序，可按主体、是否为关注、是否启用筛选）、`Create`、`Update`、`Delete`、`SetSubject`（合并人物与 Studio 时对关注所做的事）；删除媒体库会删除其列表 |
| `MetadataCandidateRepository` | `Get`、`List`（分页，最新在前，可按条目与状态筛选）、`ReplacePending`、`SetStatus`；删除条目会删除其候选 |
| `BlockedTitleRepository` | 按 `TitleKey` `Get`、`List`（分页，最新在前，按标题搜索，可只列手动或按标签阻止的作品）、`Add`（已在阻止列表时返回 `ErrConflict`）、`Delete`、`DeleteTagged`（删除按标签阻止的作品）；删除阻止作品的用户不会删除其条目 |

* **事务**：`Store.InTx` 用一个绑定到同一事务的 `Store` 执行函数；函数返回错误时回滚。
* **Replace 语义**：`Replace*` 方法设置某个所有者的完整集合，删除不在新集合中的内容——扫描与元数据刷新总是整组写入。
* **错误**：实现包装 `ErrNotFound`、`ErrConflict`（唯一键或状态冲突）与 `ErrInvalid`（违反领域规则），调用方用 `errors.Is` 判断。需要让人以自己的语言读到的错误由 `Explain` 包上一个 `Text`：`libs/design` 中某个字符串的键及其按名称的参数（`Fill` 把参数填入其英文；`ExplainedError`，用 `TextOf` 取得；`TextError` 由字符串的英文直接生成一个）；它的 `Error` 仍是被包装错误的英文，供日志使用，服务器按调用方的语言格式化这段文本。
* **存储**：`core.Storage` 存放一个媒体库路径的文件，名称以斜杠分隔并相对于该路径：`Stat`、`ReadDir`、`Open`（返回可按偏移读取的 `core.File`）、`WriteFile`（小文件；能原子重命名的存储先写在旁边再换入）、`Create`（大文件，已存在时为 `fs.ErrExist`）、`MkdirAll`、`Rename`、`Copy` 与 `Link`（存储做不到时为 `ErrUnsupported`）、`Remove`、`Chtimes`、`MediaURL`（ffmpeg 与 ffprobe 读取的输入：`file:` URL 或 HTTP URL）以及 `Capabilities`（`core.StorageCapabilities`：本地、服务端复制、硬链接、原子重命名、目录修改时间、包含 stat 所告知信息的列目录结果）。`core.StorageTransfers` 从同一后端的其他路径移动、复制和硬链接文件；`core.FileIDer` 给出文件跨重命名不变的标识；`core.StorageFS` 把存储适配为 `fs.FS`。`core.ReadIntent` 随 `Open` 与 `MediaURL` 的 context 传递（`core.WithReadIntent`、`core.ReadIntentOf`），告诉经网络读取的存储文件为何而读，以便相应地预读：`ReadProbe`（像 ffprobe 那样读取文件头与文件尾）、`ReadPlayback`（领先播放器读取，已知时按媒体的 `Bitrate`）、`ReadBackground`（后台任务，不预读）或 `ReadAny`。`core.WithFileInfo` 携带此前打开某文件时得到的信息，stat 代价高的存储在下一次 `Open` 该文件时以它代替 stat（`core.FileInfoOf`）。保存所读数据的存储，其 `core.File` 实现 `core.Prefetcher`：`Prefetch` 让一段范围在不等待的情况下被取回，并标记文件的读取位置，使位于其后的数据先被淘汰。`libs/library` 基于 `os.Root` 为本地目录实现它，`libs/rclone` 为 rclone 远端上的目录实现它。`core.StorageJob` 是服务端跟踪的存储后端长操作，保存下来以便服务端或后端重启后再次找到：rcd 在其远端内部运行的传输（`StorageJobTransfer`，以方法、源与目标为键，并记录 rcd 运行的 `ExecuteID` 与其中的 `JobID`，因为 rcd 重启后会从 1 重新为任务编号），或云盘运行的离线下载（`StorageJobOffline`，以下载客户端与 info hash 为键）。`Remote` 是它所在的 rclone 远端，`Data` 是其所有者保存的信息，如离线下载的任务 ID、标题、分类与最近一次看到的状态。

### 9.1 条目查询
`ItemQuery` 中零值字段表示"不过滤"：

* 范围：`LibraryIDs`（调用方在此应用用户的媒体库权限）、`ParentID` 及可选的 `Recursive`（全部后代）、`MemberOf`（链接进合集或播放列表的条目，每个一次）或 `TopLevel`（没有父级的条目）、`OwnerID`（某个条目的附加内容）、`Kinds`、`IncludeExtras`、`IncludeMissing`、`IncludeVirtual` 或 `OnlyVirtual`（§4.8）。
* 内容：`Search`（见 §9.2）；`Monitored`（nil 表示不限）；`IndexNumber` 与 `ParentIndexNumber`（如某季的某一集）；`Genres`、`Tags`、`Studios`（匹配任意一个，按清洗形式比较，见 §9.2）；`StudioIDs`（匹配这些 Studio 实体中的任意一个）；`CodeKey`（某番号的 JAV 作品）；`PersonID`；`ExternalIDs`（匹配任意一个，即另一个服务端上的同一作品）；`YearFrom`–`YearTo`；`Limits`（`ContentLimits`），即媒体库访问记录的分级与标签限制，不作用于 `UserID` 自己的播放列表。
* 名称按排序名以 Jellyfin 的方式排序：不区分大小写和重音，忽略开头、中间和结尾的冠词（"the"、"a"、"an"），去掉标点 `,&-{}'` 并把 `.+%` 视为空格，数字按数值排序（"Rocky 2" 在 "Rocky 10" 之前），非拉丁文字转写为拉丁字母（中文按拼音排序）。按首映日期排序时无日期的条目排在最后，按最近播放排序时从未播放的条目排在最后。设置了 `SortLanguage`（ISO 639-1）时，有该语言本地化（`ItemLocalization`，§5）的条目按本地化名称排序，与该语言的调用方看到的一致，其余条目按自身的排序名排序。
* 按用户（需要 `UserID`）：`Played`、`Favorite`、`Resumable`、`Started`（用户是否播放过该条目）、`PlayedAfter` 与 `PlayedBefore`（最后播放时间在该范围内，两端均不含），以及 `last_played` / `play_count` 排序。对于 `Started`、`PlayedAfter` 与 `PlayedBefore`，剧集与季按其各集的播放计算。设置了 `UserID` 时，其他用户的播放列表不在结果中。
* 相似度：`SimilarTo` 保留与某条目共有类型、标签、工作室或人物的条目（该条目本身除外），并在排序规格之前按相似度排序，评分方式同 Jellyfin 的相似电影：每个共有类型计 10 分，每个标签与每个工作室计 5 分，两者共同署名的每个人物，若该条目将其列为导演计 50 分、列为演员或客串演员计 15 分。
* `list_order` 按在 `MemberOf` 所指合集或播放列表中的位置排序，出现两次的条目按其第一个条目项排序。
* 排序：`SortSpec` 列表；结果总是以 ID 作为最后的排序键，保证分页稳定。
* 分页：`Limit`（为零表示上限 `MaxPageSize` = 1000）与 `Offset`；`Page.Total` 为所有页的总数。
* `Validate` 拒绝不一致的查询：超出范围的 limit、负的 offset、没有父级的 `Recursive`、在父级或合集内的 `TopLevel`、空的年份区间、未知的种类或排序字段、不是 ISO 639-1 的排序语言，以及没有用户的用户过滤或排序。

### 9.2 搜索
条目搜索（`ItemQuery.Search`）、人员搜索（`PersonRepository.Search`，按姓名）和值列表（`ItemRepository.Values` 与 `ValueQuery`）遵循 Jellyfin 内置搜索提供者的规则：

* **清洗形式**：名称与关键词以清洗形式比较：去除变音符号、转小写、把非字母非数字的字符都替换为空格、合并空白（因此 "Spider-Man" 即 "spider man"）。全角字符也会转为半角。清洗后为空的关键词不做过滤。
* **匹配**：满足以下任一条件即匹配：清洗后的名称包含清洗后的关键词；原始标题（仅条目；转小写、去变音符号）与去掉首尾空白的关键词按模式匹配，其中 `%` 匹配任意长度字符、`_` 匹配单个字符；或排序名（§9.1）与关键词的排序形式按同样的模式匹配。排序形式使 "spiderman" 能找到 "Spider-Man"，"hanks tom" 能找到排序名为 "Hanks, Tom" 的人员，拼音能找到中文标题。至少两个字母或数字、且含字母的关键词，还匹配条目名称（名称、原始标题与本地化名称）或人名中汉字连写的拼音（"bawangbie" 能找到霸王别姬），或其拼音首字母的开头（"yyss" 能找到银翼杀手）；不含汉字的名称没有拼音。只有一个字符的关键词只匹配名称、原始标题或排序名的开头。
* **相关度**：拼音首字母等于关键词的结果最先，其次是首字母以关键词开头的结果；然后结果先按清洗后名称的相关度排列，再应用其他排序：完全匹配最先，其次是以关键词开头的名称，然后是包含"关键词加空格"的名称，最后是其余结果。相关度相同时，条目按 `Sort` 再按排序名，人员按排序名，值列表按值的排序名排序。
* **值列表**：`ValueQuery` 列出其 `ItemFilter` 选中的条目上某个 `ValueKind`（`genre`、`tag`、`studio`、包含专辑艺人的 `artist`，或 `year`：十进制的出品年份，从早到晚，不可搜索）的去重值。被选中的是存在且不是附加内容的条目，可限定媒体库与条目类型，并限定内容（`Limits`，与条目查询相同）。每个值附带拥有它的条目数（`ValueCount`）。清洗形式相同的值视为同一个值，以按码点排序最靠前的写法显示，`Genres`、`Tags`、`Studios` 过滤也是如此。
* **人员列表**：`PersonQuery` 列出在其 `ItemFilter` 选中的条目上有署名的人员，可只限某些 `CreditKinds`，每人附带这些条目的数量（`PersonCount`）；没有这类署名的人员不列出。
* **分页**：值列表与人员列表接受 `Limit` 与 `Offset`。

---

## 10. 插件配置

`PluginConfig` 是管理员为某个插件设置的配置：一个符合插件清单中配置 schema 的 JSON 文档（`JSON`），附带 `UpdatedAt`。

* 按 `PluginID`（清单中的 ID）保存，而不是跟随已安装的文件，因此插件升级后配置仍在；卸载插件时删除。
* `Validate` 要求有插件 ID 且 JSON 格式正确；是否符合 schema 由了解清单的服务端在保存配置之前检查。

`PluginContainer` 是服务端为插件清单声明的某个容器依赖（[插件 §11](plugins.zh-CN.md#11-容器依赖)）保存的内容，按 `PluginID` 与 `Name` 保存：其 `Mode`（`unset`、`managed`、`external`）、管理员为外部依赖给出的 `Address`、按键为它生成的 `Secrets`、托管依赖是否可以使用 GPU（`UseGPU`）、托管依赖访问站点所经的 `Proxy`（代理的 ID，默认 `system`，为空表示不使用代理），按声明的文件夹名挂载到托管依赖中的服务端 `Folders`（绝对路径、互不相同，设为托管前须全部选择），其 `PeerPort`（0 表示不发布），以及 `UpdatedAt`。

* `Validate` 要求有插件 ID、名称、已知的模式，`external` 时还要求绝对的 `http` 或 `https` URL；托管或未设置的依赖没有地址。
* 插件升级后保留；卸载插件时删除该插件的全部记录，清单不再声明的依赖在插件启动时删除。

---

## 11. 显示偏好

`DisplayPreferences` 是用户对某个客户端应用（`Client`，如 "mavio-web"）如何显示某个视图（`View`，如某个媒体库 ID）的设置：一组 `Values`，其名称与内容由客户端决定，例如排序方式或首页显示的栏目，并记录 `UpdatedAt`。服务端保存它们，因此会随用户跨设备。

* 按用户、客户端与视图保存；再次写入会替换全部值。删除用户时一并删除。
* `Validate` 要求有用户、不超过 200 字节的客户端名与视图名，至多 200 个值，名称非空且不超过 200 字节，值不超过 8 KiB。

---

## 12. 管理

### 12.1 服务端设置
`ServerSettings` 是管理员在服务端运行时修改的设置；命令行参数只提供其中一些的初始值。只保存一组设置，其各分组——`Transcoding`、`Network`、`PluginCatalogs`、`PasswordResetPlugin`、`DisabledPlugins`、`PluginProxies`、`SessionIdleDays`、`Acquisition`、`Requests`、`Metadata`、`Subtitles`、`Assistant` 与 `AI`——分开保存，读取时以默认值（`DefaultServerSettings`）补全未保存的分组与后来新增的设置。各分组由其所属方修改：字幕设置由字幕服务修改，助手设置由助手服务修改，AI 设置由 AI 对话服务修改，停用的插件由启用与停用插件修改，插件的代理由设置插件的代理修改，其余各分组由其所属领域服务上各自的设置 RPC 修改；修改作用于当前设置，而不是用先前读取的副本替换它。

* `Transcoding`：`HardwareAcceleration`（`auto` 使用服务端 ffmpeg 与硬件所支持的加速，`none`，或 `videotoolbox`）、是否允许硬件编码器、软件编码器的 `EncoderPreset`（为空时按片源选择）、`H264CRF` 与 `H265CRF`（0–51）、`Threads`、色调映射（`TonemapAlgorithm`、`TonemapRange`、`TonemapDesat`、`TonemapPeak`）、去隔行（`yadif` 或 `bwdif`，可选倍帧率）、立体声 `DownmixBoost`（0.5–3）、`CropBlackBorders`，以及 `TranscodeDir`（绝对路径；为空时沿用服务端启动时的目录）。
* `Network`：向客户端显示的 `ServerName`（为空时为主机名）、反向代理下服务端所在的 `BaseURL`（规整的路径，如 `/mavio`）、`HTTPSPort`（默认 8920）及其 PEM 格式的 `CertificatePath` 与 `KeyPath`（两者都设置或都不设置；都不设置时，mavio.dev 模式的服务端使用其 `s.mavio.fyi` 证书）、`LocalDiscovery`，以及 `Relay`：客户端能否经 mavio.dev 的中转访问 mavio.dev 模式的服务端（默认开启），以及服务端自身 HTTP 请求按访问对象使用的代理 `Proxies`（`OutboundProxies`）——`PluginCatalogs`、`Images`、`MavioDev` 与 `ACME`——每项为代理的 ID、`SystemProxyID`（`system`，默认）或空（不使用代理）。
* `PluginCatalogs`：安装插件所用插件目录的 http、https 或 file URL；新服务端以其配置中的官方插件目录开始。
* `PasswordResetPlugin`：投递用于重置遗忘密码的 PIN 的插件 ID；为空时用户无法重置密码。
* `DisabledPlugins`：管理员停用的已安装插件的 ID，服务端不启动它们；通过启用与停用插件更改，而不随其他设置更改。
* `PluginProxies`：WASM 插件的 HTTP 请求所经由的代理，按插件 ID，取值同 `OutboundProxies`；未列出的插件使用系统代理。通过设置插件的代理更改，插件卸载时删除。
* `SessionIdleDays`：会话闲置多少天后结束，1–3650，默认 90。
* `Acquisition`：如何选择、下载与入库发布（§13.4）。
* `Requests`：新用户获得的权限、默认配额，以及通过的请求去向（§13.6）。
* `Metadata`（`MetadataSettings`）：服务端元数据的 `PreferredLanguage`（ISO 639-1）与 `Country`（ISO 3166-1），如 Jellyfin 的 `PreferredMetadataLanguage` 与 `MetadataCountryCode`；未设置自身语言与国家的媒体库与条目按它们取元数据，请求与发现以该语言命名作品，按该国家分级。`PreferredLanguage` 为空（默认，`FollowsClients`）时跟随各客户端的语言：这样的条目以英语刷新，并另外保存客户端读取的各语言（`ItemLocalization`）。默认国家为 `US`。
* `Subtitles`：如何搜索、选择、保存与同步字幕（§14.3）。
* `Assistant`（`AssistantSettings`）：助手是否开启；AI 路径的 `Model`（`ai/<提供商>/<模型>`，为空时只有快速路径）、是否使用 `CodeMode`，以及谁可以使用它（`AIAccess`：`all`、`administrators`，或 `selected` 时 `AIUsers` 中的用户，由 `AllowsAI` 判断）；请求开始新对话前对话可闲置的 `IdleTime`（一分钟到一天，30 分钟）与对话保留的 `RetentionDays`（1–3650，30）；`Memory` 是否开启；语音会话按语言的 `Recognizers` 与 `Voices`（`<插件>/<识别器>`、`<插件>/<语音>`，某语言未设置时为第一个就绪的），是否把用户的 `Hints` 交给识别器，一个轮次最长的 `Pause`（0.5–10 秒，3）、延迟执行的效果之前的 `CommitDelay`（0–3 秒，0.7）以及会话的 `SessionIdle` 时间（3–60 秒，8）（[助手 §10](assistant.zh-CN.md#10-设置与隐私)）。
* `AI`（`AISettings`）：管理员以外的用户是否可以与 AI 模型对话（`ConversationsForAll`，默认关闭），每位用户只能看到自己的对话；管理员总是可以（`AllowsConversations`）（[客户端 §6.3.26](clients.zh-CN.md#6326-ai-对话)）；以及 `AdultModel`，唯一可以接触成人内容的模型（`ai/<provider>/<model>`），为空时没有（`AllowsAdult`，[JAV §8.6](jav.zh-CN.md#86-多语言与-ai)）。
* `Validate` 检查已知取值与范围。

`AccountSettings` 与它们分开保存，位于设置键 `accounts` 下：服务端登录用户的 `Mode`，即 `standalone` 或 `mavio.dev`（[账户 §2](accounts.zh-CN.md#2-服务端模式)），在服务端的安装向导选择之前为空。在 mavio.dev 模式下，`Administrator` 是认领该服务端的 Mavio 账户，未认领时为空（由 `Claimed` 判断），`Cursor` 是服务端已应用的来自 mavio.dev 的最后一项变更；其他模式的服务端两者皆无。

### 12.2 API 密钥
`APIKey` 让集成无需登录即可调用 API：它的令牌只显示一次，以创建它的管理员身份行事，前提是该用户仍是已启用的管理员。只保存令牌的 SHA-256 哈希（`TokenHash`），以及 `Name`、`CreatedAt` 与至多每分钟记录一次的 `LastUsedAt`。

### 12.3 活动日志
`Activity` 是发生过的一件事：点分的 `Type`、`Severity`（`info`、`warning`、`error`）、`Title` 与 `Message`、相关的 `UserID` 与 `ItemID`，以及因类型而异的 `Attributes`。日志记录登录（`user.login`）与失败的登录（`user.login_failed`，警告）、API 密钥的创建与吊销（`apikey.created`、`apikey.revoked`）、请求与问题（§13.6、§13.7）、账户变更（`user.created`、`user.updated`、`user.deleted`、`user.password_changed`）、插件的安装、更新、配置、卸载与启动失败（`plugin.installed`、`plugin.updated`、`plugin.configured`、`plugin.proxy_changed`、`plugin.uninstalled`、`plugin.failed`）、设置的修改（`settings.updated`）、AI 凭据的变更与登录的开始（`ai.credential_changed`、`ai.login_started`）、备份（`backup.created`）、播放的开始与停止（`playback.started`、`playback.stopped`），以及失败的任务运行与字幕下载（`task.failed`、`subtitle.download_failed`）。活动其标题为英文，其属性 `titleKey`、`titleArg.<name>` 与 `titleArgKey.<name>` 指明客户端中它的字符串，由各客户端以自己的语言显示（[客户端 §6.6](clients.zh-CN.md#66-文案与本地化)）。日志保留 90 天，用户可列出与自己相关的活动，即其通知；活动并作为事件发送给通知插件；消费事件的插件还会收到不进入日志的事件（见[插件平台 §4](plugins.zh-CN.md#4-事件)）。

### 12.4 代理
`Proxy` 是服务端的一个代理（[架构 §17.1](architecture.zh-CN.md#171-代理)）：其 `ID`、唯一的 `Name`、`Kind`（`http`、`socks4`、`socks5`）、`Host`（名称或 IP 地址，不带方括号）、`Port`（1–65535）以及可选的 `Username` 与 `Password`；SOCKS4 不接受密码。`Validate` 检查这些值。其 `Key`——不含种类，主机转为小写或 IP 地址规范化，加上端口与用户名——用于判断重复；`URL` 写作 `kind://user:password@host:port`。插件按 ID 引用代理；删除代理后，引用它的配置在修改之前会一直失败，服务端设置（§12.1）正在使用的代理不能删除。`SystemProxyID`（`system`）是系统代理的 ID，系统代理不保存。

---

## 13. 资源获取

服务端保存 `libs/acquire` 做决策所依据的内容，以及它所抓取的发布后续的经过。质量使用 Radarr 的质量 ID，剧集也是如此；语言使用 `libs/release` 给出的名称（"English"、"Portuguese (Brazil)"）；标签是自由格式的标记，由电影、剧集以及适用于它们的档案共用；索引器以 `<插件 ID>/<索引器 ID>` 命名。

### 13.1 档案与格式
* `QualityDefinition` 限定某个质量的大小，分电影、剧集与 JAV 作品，以每分钟时长的兆字节计（`MinSize`、`MaxSize`、`PreferredSize`，0 表示不限）。在服务端保存 `libs/acquire` 的默认值之前不存在任何定义。
* `QualityProfile` 分电影、剧集与 JAV 作品，对其 `Items`（质量以及质量组，组 ID 从 1000 起）从低到高排序，并允许其中一部分；`Cutoff` 指出升级停止的质量或组，`UpgradeAllowed` 决定是否升级。`FormatScores` 为 custom format 打分；发布须达到 `MinFormatScore`，升级在 `CutoffFormatScore` 处停止，且每次至少提高 `MinUpgradeFormatScore`。分数所属的格式必须存在，每个格式至多一个分数；没有分数的格式计 0 分，且 `MinFormatScore` 必须可以达到。`Language` 是电影发布须具备的语言：语言名称、`Original`、`Unknown`（语言未知的发布），或为空（`Any`）表示任意。名称在同一类型内唯一；被想要的条目使用中的档案不能删除。
* `CustomFormat` 是一组具名的 `Specifications`，每项匹配一类事实（发布标题、版本、语言、索引器标志、来源、分辨率、质量修饰、大小、发布组、年份、发布类型，以及媒体源的变体：`hard_sub` 可带语言，`uncensored` 可带 `leak` 或 `crack`），可取反或设为必需。名称唯一；删除格式时从各档案中移除其分数，删除最后一个格式时重置各档案的格式分数（最低分与 cutoff 为 0，最低升级分为 1）。
* `DelayProfile` 为与其某个 `Tags` 相同的条目启用协议（usenet、torrent、ed2k）、在所启用的协议中指定偏好的一个，并按协议延迟发布，除非发布已是档案中的最佳质量或分数足够高；`Default` 档案没有标签，排在最后且不能删除。
* `ReleaseProfile` 要求或忽略发布标题中的词（普通词或 `/regex/flags`），适用于与其某个标签相同的条目（无标签时为全部），以及某个索引器的发布（未指定时为全部）。
* `TitleRule`（识别词）在解析前以 MoviePilot 的语法改写发布名和文件名（[chinese.zh-CN.md](chinese.zh-CN.md) §4）：其 `Line` 屏蔽词、替换词、偏移集数，或替换并偏移，`Kind` 为该行解析出的种类。没有 `ItemID` 的规则是全局规则；电影或剧集的规则在全局规则之后作用于它的名字，每个范围内按 `Position` 排序。一条规则只有一行，不能为空，也不能是注释；停用的规则保留但不应用。
* `LibraryRule` 按 MoviePilot 的 `category.yaml` 决定获批请求或管理员添加的电影或剧集的去向（[chinese.zh-CN.md](chinese.zh-CN.md) §6）：对其 `Kind`，条件有原始语言（`Languages`，ISO 639-1）、出品国家（`Countries`，ISO 3166-1 alpha-2）、类型（`Genres`，如 `tmdb:16` 的类型键）和年份（`YearFrom`、`YearTo`，为 0 时该侧不限）。每项条件的值可用 `!` 取反；作品具有其某个普通值、或该条件没有普通值，且不具有任何取反值时，该条件成立，全部条件成立才算命中。该种类中按 `Position` 排列的第一条启用规则给出其 `LibraryID`（一个该种类的媒体库），以及设置了的 `QualityProfileID`。规则需要名称和媒体库。

### 13.2 想要的条目
被监控的电影或剧集（`Item.Monitored`）按其 `Wanted` 获取：`QualityProfileID`、电影的 `MinimumAvailability`（`announced`、`in_cinemas`、`released`）、剧集的 `MonitorNewItems`（`all`，为空时的默认值，或 `none`：刷新或扫描新增的季和集是否被监控，与 Sonarr 的 `NewItemMonitorTypes` 相同；新单集随其季被监控，但第 1 季以外的第 0 集不被监控，新的特别篇季也不被监控）与 `SeasonFolder`（其单集是否导入到季文件夹中）、`Tags`、`AddedAt`、`AddedBy`（添加它的导入列表，以其他方式添加时为零）与 `LastSearchedAt`。没有文件的想要的电影、或没有文件夹的想要的剧集是虚拟条目（§4.8）。

`ImportList` 指明插件的一个列表（`Plugin`、`List`、`Params`），以及其标题加入时所用的 `LibraryID`、`QualityProfileID`（必需）与 `Tags`；`Monitor`（`wanted` 或 `none`）决定加入时是否被监控，`SearchOnAdd` 决定是否立即搜索，`After` 排除在其之前发行的标题。其 `Kind` 为电影、剧集或 JAV。同步会加入媒体库没有、黑名单也未列出的同类标题，`AddedBy` 设为该列表，并记录 `LastSyncedAt` 与 `LastError`。

`EpisodeState` 在单集条目（扫描可能替换它）之外，按 TVDB 季号与集号（`EpisodeNumber`）保存 Sonarr 保存在其 `Episode` 上的内容：scene 如何为该集编号（`SceneSeason`、`SceneEpisode`、`SceneAbsolute`，与 TVDB 相同时为 nil；编号由其他单集的编号推算而非确认时设置 `UnverifiedSceneNumbering`），以及上次搜索它的时间（`LastSearchedAt`）。两者皆无的单集没有状态。

### 13.3 下载、历史与黑名单
* `Download` 是被抓取的发布，从抓取起被跟踪，直到入库、失败或被忽略：其下载客户端（`PluginID`、`ClientID`）与客户端的 `DownloadID`、其条目与剧集、标题、索引器、协议、质量、语言与大小，以及 `State`（`downloading`、`import_blocked`、`import_pending`、`importing`、`imported`、`failed_pending`、`failed`、`ignored`）与 `Messages`。客户端的同一个下载只跟踪一次。
* `HistoryEvent` 记录电影或单集（其剧集为 `ParentID`）的一次抓取、从下载目录入库、下载失败或被忽略、文件被删除或改名：发布的 `SourceTitle`、质量与语言、`DownloadID` 以及与类型相关的 `Data`。多集文件的条目（入库或扫描发现时）取代其涵盖的各集的条目时，也接管它们的事件。
* `BlocklistEntry` 是某条目不再抓取的发布：其标题、质量、语言、大小、协议、索引器与标志、发布日期、种子哈希以及被拉黑的原因。
* `PendingRelease` 是留待以后抓取的发布：被 delay profile 延迟、等待下载客户端，或作为更好的发布失败时的后备。`Release` 是 `libs/acquire` 编码后的发布。
* `ExtraFile` 是与电影或单集文件一同入库的文件，如 Radarr 与 Sonarr 的附加文件表：电影，或持有单集文件的单集（`ItemID`）、其 `Kind`（`subtitle`，如 Radarr 的 SubtitleFile，或 `other`，如其 OtherExtraFile）、绝对路径 `Path`、`Extension`、字幕的 `Language` 与 `LanguageTags`，以及 `Added` 与 `LastUpdated` 时间。升级回收被替换文件所记录的附加文件；未记录的文件保留。
* 删除条目时一并删除其想要状态、单集状态、下载、历史、黑名单条目、待定发布与附加文件。

### 13.4 设置
`AcquisitionSettings` 属于服务器设置，沿用 Radarr 的设置：如何对待 proper 与 repack（`prefer_and_upgrade`、`do_not_upgrade`、`do_not_prefer`）、是否偏好索引器标志、已完成下载的处理与失败后重新搜索（交互式搜索抓取的发布须另行允许）、发布的最大大小、Usenet 发布的最小时长与保留期、允许或白名单中的硬字幕、入库后须保留的空闲空间、电影视为可用的延迟、RSS 同步间隔（10–120 分钟，0 表示停用）与下载检查间隔、回收目录及其清理、硬链接、附加文件与空目录，以及 `Naming`：是否重命名电影文件、替换非法字符、替换冒号（`delete`、`dash`、`space_dash`、`space_dash_space`、`smart`），以及电影目录与文件的模板。此外还有 Sonarr 的设置：是否取消监控文件丢失的想要剧集的单集、以显示标题的名称入库的单集何时必须有标题（`EpisodeTitleRequired`）、其中文件不予入库的下载客户端工作目录（`DownloadClientWorkingFolders`，以 `|` 分隔的前缀，为空时为 `_UNPACK_|_FAILED_`），以及 `Naming` 中是否重命名单集文件、标准、日更与动画单集文件以及剧集、季与特别篇目录的模板，和 `MultiEpisodeStyle`；模板或样式为空时使用 Sonarr 的默认值。`SelectPackFiles` 使以种子文件从可选择文件的客户端抓取的季包只下载想要的单集的文件（[chinese.zh-CN.md](chinese.zh-CN.md) §5）。

### 13.5 下载路径映射
`DownloadPathMapping` 把下载客户端（`PluginID`、`ClientID`）报告的目录（`RemotePath`）映射到服务端读取它的位置（`LocalPath`）：服务端文件系统的绝对路径，或远端的文件夹（`remote:<remote>:<path>`）。同一客户端的同一目录只映射一次，一个客户端的映射整体替换。

### 13.6 请求
* `Request` 是用户按 TMDB ID 对一部电影或一部剧集的请求（`Kind`、`TmdbID`，剧集在得知后还有 `TvdbID`），带有 `Title` 与 `Year`、它使之成为想要的条目的 `ItemID`、`RequestedBy` 与 `ModifiedBy` 用户、`IgnoreQuota`、`Message`（失败的原因）及其时间。剧集请求列出其 `Seasons`（`SeasonRequest`：季号，至少一个，各不重复，状态，以及可选的 `Episodes`，将请求限定在该季内的指定集号）；电影请求没有季。
* `RequestStatus`：`pending`（等待管理员）、`approved`（其标题已成为想要的条目）、`declined`、`failed`（设为想要失败；可以重试）与 `completed`（已可用）。待审批、已通过与失败的请求是活动的：它们会阻止对同一标题、同一整季或同一批已请求单集的其他请求。整季请求在其已播出的单集全部有文件时完成，指定集请求在其所请求的全部单集有文件时完成；剧集请求在其所有季都完成时完成。
* `Quota` 允许在最近 `Days` 天内（为 0 时不限时间）请求 `Limit` 部电影或剧集的 `Limit` 季；限额为 0 表示不限。`QuotaUsed` 统计用户自某时间起某类型的请求数，剧集按季计，不计被拒绝的请求与忽略配额的请求，与 Seerr 的 `User.getQuota` 一致。
* `RequestSettings` 是服务端设置的一部分：新用户获得的 `DefaultPermissions`、默认的 `MovieQuota` 与 `SeriesQuota`、通过的电影请求加入的电影媒体库、质量档案与最低可用性、通过的剧集请求的剧集媒体库、质量档案、是否按季分目录与新条目的监控方式，通过的动漫剧集改用的 `AnimeLibraryID` 与 `AnimeQualityProfileID`（未设置时使用剧集的；动漫剧集总以 `anime` 类型添加），能否请求特别篇（第 0 季），以及 Seerr 的 `BlocklistedTags`（发现提供者的关键词，形如 `<plugin>/<keyword>`）与 `BlocklistedTagsLimit`，即阻止标签任务读取关键词作品时每种排序的页数（0–250，0 表示 50）。
* `BlockedTitle` 是管理员禁止请求的电影或剧集（如 Seerr 的阻止列表），或任何导入列表都不得加入的 JAV 作品：其 `TitleKey`：`Kind`（电影、剧集或 JAV）、`Provider` 与该提供者的 `ExternalID`（`TmdbTitle` 生成 TMDB 的键，`JAVTitle` 以番号键生成 JAV 作品的键，提供者为 `code`，JAV 作品只用它），各只一次，阻止时的 `Title`、管理员的 `UserID`、阻止标签任务据以阻止它的 `Tags`（手动阻止时为空，任务从不为其加标签）及其 `CreatedAt`。

### 13.7 问题
`Issue` 是用户就某个条目报告的问题：`Type`（`video`、`audio`、`subtitles`、`other`）、`Status`（`open`、`resolved`）、可选的 `SeasonNumber` 与 `EpisodeNumber`、`CreatedBy`、`ModifiedBy` 及其时间。其 `Comments`（`IssueComment`：用户、消息与时间）是讨论串，最早的在前；第一条即报告的内容。

## 14. 字幕获取

服务端保存 `libs/acquire/subtitles` 决策所需的数据以及它所下载字幕的经历，如同 Bazarr 保存其语言档案、历史、黑名单与失败尝试。字幕语言是 BCP 47 标签（`en`、`pt-BR`、`zh-Hant`）；`SubtitleLanguage` 是一个标签加上字幕是否为 `Forced`（强制）或 `HearingImpaired`（听障），二者不能同时成立，写法同 Bazarr（`en`、`en:forced`、`en:hi`）。提供者命名为 `<插件 ID>/<提供者>`。

### 14.1 档案
* `SubtitleProfile` 即 Bazarr 的语言档案：唯一的 `Name`；`Items`，即它想要的语言，每项有在档案内唯一的 `ID`（从 1 开始）、是否想要 `Forced` 字幕、听障模式 `HI`（`""`：普通字幕，可用听障字幕代替；`required`；`excluded`），以及音频流已有该语言时是否不想要（`AudioExclude`）或仅在此时才想要（`AudioOnlyInclude`）。`Cutoff` 是其字幕一经获得便停止搜索其余语言的项，`SubtitleCutoffAny`（65535）表示任一项，0 表示没有。`MustContain` 与 `MustNotContain` 是字幕发布名必须包含与不得包含的词；`OriginalFormat` 保留提供者给出的字幕格式而不转换为 SubRip；`Tag` 在设置允许时把档案指派给带该标签的电影与剧集。同一语言与种类出现两次、强制且听障的项，或 cutoff 不指向任何项，均为 `ErrInvalid`。
* `SubtitleProfileAssignment` 把档案指派给一个媒体库、一部电影或一部剧集（`TargetID`）；`ProfileID` 为零表示指派“无档案”，即什么都不想要。电影或剧集的档案依次为：在设置允许像 Bazarr 的同步那样由标签指派档案时，带有设置中某个 `NoProfileTags` 标签则为无，否则为按名称排序、标签为它所带标签之一的第一个档案；然后为它自己的指派；最后为其媒体库的指派。删除档案会删除其指派；删除媒体库、电影或剧集会删除其指派。

### 14.2 历史、黑名单与失败尝试
* `SubtitleHistoryEvent` 记录电影或单集（单集以其剧集为 `ParentID`）的某个字幕被 `deleted`、`downloaded`、从 `manual` 手动搜索下载、`upgraded`、`uploaded`、`synced`、`extracted` 或 `translated`，对应 Bazarr 的历史动作：其语言、`Provider` 与提供者的 `SubtitleID`、`Score` 与满分 `MaxScore`（未评分时为 0）、字幕与视频的路径 `Path` 和 `VideoPath`、描述 `Description`、它匹配（`Matched`）与未匹配（`NotMatched`）的视频属性，升级时所替换下载的事件（`UpgradedFrom`），以及翻译的 `Translation` 记录：翻译所依据的字幕文件或内嵌流及其语言、翻译它的翻译器（第一个，然后是用到的后备翻译器）及第一个翻译器的署名 `Credit`（它对自己的称呼，播放器随字幕显示）、字幕条数与字符数、AI 模型的令牌数与费用、因译文有误而再次请求 AI 模型翻译的字幕条数（`Retranslated`）及其中保留原文的条数（`Kept`）、名字的术语表 `Glossary`（`SubtitleGlossaryTerm`）与到结尾为止的剧情摘要 `Summary`（剧集的后续各集沿用它们），以及是否校对过、修改了多少条。
* `SubtitleBlocklistEntry` 是某部电影或某一集不再下载的字幕：其提供者、字幕 ID、语言与被列入黑名单的原因。
* `SubtitleSearchAttempt` 为某部电影或某一集的某种语言保存首次（`First`）与最近（`Last`）失败的搜索，对应 Bazarr 的 `failedAttempts`，供自适应搜索使用。
* `SubtitleWanted` 保存某部电影、某部 JAV 作品或某一集缺少的字幕（`Missing`），以及其类型、媒体库、所属剧集（`ParentID`）、视频路径与求出时间（`Updated`），对应 Bazarr 的 `missing_subtitles` 列；删除条目时一并删除。
* 删除条目会删除其字幕历史、黑名单条目与失败尝试。

### 14.3 设置
`SubtitleSettings` 是服务端设置的一部分，即 Bazarr 的通用设置与同步设置，默认值同 Bazarr（`DefaultSubtitleSettings`）：单集与电影字幕的最低分（满分的百分比，90 与 70）；是否用文件来源的发布名描述视频；内嵌字幕流是否算作已有（被忽略时 PGS、VobSub 或 ASS 不算）；UTF-8 转换；下载后应用的 `Mods`；听障后缀（`hi`、`cc` 或 `sdh`）；不带语言的文件名（`SingleLanguage`）；字幕保存的 `Folder`（`current`，视频旁；`relative`，视频所在目录下的某个目录，以单个目录名指定；`metadata`，服务器元数据目录中该条目的目录）以及 `relative` 的 `CustomFolder`；升级（是否升级、每隔 `UpgradeInterval`、针对最近 `UpgradeDays`（0–30）天的字幕、是否包括手动下载的）；自适应搜索（首次失败后 `AdaptiveDelay`，之后每 `AdaptiveDelta` 一次；三周与一周）；单集与电影想要字幕的搜索间隔（至少一小时，0 为从不）；没有语言的音频流与内嵌字幕流的语言；是否跳过哈希；`LanguageEquals`（某语言的字幕算作另一语言）；电影与剧集是否按标签取得档案以及 `NoProfileTags`；以及 `Sync`：是否同步下载的字幕、仅在低于单集与电影阈值时还是总是同步、即使有其他字幕可作参照也对照音频、对照原始语言的音频流、排除的提供者与语言、最大偏移（60 秒）、帧率修正、黄金分割搜索，以及修正帧率时应用的质量界限（最低分、最大偏移 30 秒、缩放偏差 0.1）；以及 `Translation`，即 Lingarr 的设置，默认值同 Lingarr：翻译未指定翻译器时使用的 `Translator`（`<插件>/<翻译器>` 或 AI 模型 `ai/<提供商>/<模型>`，为空时用第一个已启用的插件翻译器）与依次尝试的 `FallbackTranslators`；译文记录时的 `DefaultScore`（满分的百分比，50）；AI 的系统与用户提示 `Prompt`、`UserPrompt` 及校对的提示（`ProofreadPrompt`、`ProofreadUserPrompt`），含 `{sourceLanguage}`、`{lineToTranslate}` 等占位符；字幕条前后的上下文条数（`ContextBefore`、`ContextAfter`，0–50，各 2）及其是否附带译文（`TranslatedContext`）；AI 模型是否一次翻译一批（`Batch`，开启）字幕条，至多 `MaxBatchSize` 条（50；0 为整个字幕），并按 `Concurrency` 段并发执行（1–4，默认 4）；语言是否以代码而非英文名称表示（`LanguageCodes`）；被限速或不可用的请求的最大重试次数 `MaxRetries`（5），间隔 `RetryDelay`（1 秒）每次乘以 `RetryMultiplier`（2）；请求超时 `RequestTimeout`（5 分钟）；`StripFormatting`、`PreserveLineBreaks`、`FixOverlaps`；译文的 `Validation`（是否校验、最大文件大小 1 MiB、字幕条长度 2–500 字符与时长 500 毫秒–10 秒）；以及 `Automation`（是否启用，每隔至少一小时的 `Interval`（24 小时），从 `SourceLanguages` 中语言的字幕为至多 `MaxPerRun`（10）部电影与单集翻译缺少的字幕，仅限文件早于 `MovieAge` 与 `EpisodeAge` 的）。

## 15. 音乐

音乐涵盖音频曲库（`LibraryKind.Music`：`music_artist → music_album → track`）与音乐视频库（`LibraryKind.MusicVideos`：`music_video`），在现有 `Item`、`MediaSource` 与 `User` 上扩展音乐属性（`Item` 上增加 `ReleaseType`、`CatalogNumber`、`RecordLabel`、`ISRC`、`Explicit`、`Palette` / `CoverPalette`、`PlaylistMode`、`SmartRules`；`MediaSource` 上增加 `CueStart`/`CueEnd`；`User` 上增加 `MusicLibraryScope`），并引入专用音乐实体与仓储端口（[音乐 §2](music.zh-CN.md)）：

* `AudioAnalysis`：按 `ItemID` 索引的单曲声学画像——ITU-R BS.1770-4 `LoudnessLUFS` 与 `TruePeakDBTP`、`FadeIn`/`FadeOut` 淡入淡出点、`BPM`/`BPMConfidence`、`MusicalKey`/`KeyConfidence`、`Energy`/`Danceability`/`Valence`/`Acousticness`、128 点 `WaveformPeaks`、声学指纹 `Fingerprint` 与可选神经嵌入 `Embedding`（`EmbeddingModel`）。
* `TrackSourceMapping`：以五元组 `(UserScope, CanonicalKey, MediaType, PluginID, ExternalID)`（`MediaType` 为 `"audio" | "video"`）唯一索引的跨源持久化映射，将规范曲目（`ItemID`、`ISRC`、`MusicBrainzID` 或规范化键）绑定至本地/网盘 MV（`PluginID = "local"`、`ExternalID = "<mv_item_id>"`）及流媒体平台音频/MV 条目，支持按用户置顶与严格 `MediaType` 隔离。
* `UserLibraryEntry`：按用户隔离的个人音乐书架（“我的曲库”），绑定 `(UserID, ItemID)`，覆盖 `music_artist`、`music_album`、`track` 与 `music_video`，含 `Pinned`/`AddedAt`。
* `PlayEvent`：不可变听歌与 MV 播放流水，按 `(UserID, ItemID? / ExternalKey?, PlayedAt)` 记录 `ContentKind`（`track` / `mv` / `concert`）、`DurationPlayed`、`Completed` 与 `Source`，支撑统计、On Repeat 与 Scrobble（长篇 `concert` 排除出单曲 Scrobble 与声学品味聚类）。
* `MixedPlaylistEntry`：跨源 Mavio 歌单条目，引用本地/网盘 `ItemID` 及/或流媒体曲目/MV（`MediaType`、`MvID`）。
* `PlayQueue`：服务端持久化的跨设备混合播放队列，按 `(UserID, DeviceID)` 存储有序 `Entries`（`QueueEntry` 携带 `MediaType` 与可选 `MvID`）、`PlaybackMode`（`audio` / `mv`）、`CurrentIndex`、`Position`、`Shuffle` 与 `RepeatMode`（`off`、`all`、`one`）。
* `FlowConfig`：按用户配置的轮换发现漫游（Flow），包含 `SeedKind`、`SeedValue`、`TargetCount`、`RotateEveryHours`、`DownloadBudgetMB`、`PlaylistID`、`Enabled`、`LastRotatedAt`、`NextRotateAt`。
* `MusicTasteProfile`：按用户计算的声学口味画像（`TopGenres` 与多个 `TasteGroup` 听感分组，含 `MeanBPM`/`MeanEnergy`/`MeanValence` 与代表曲目 `TrackIDs`）。

## 16. 相册（照片与家庭视频）

相册保留 `LibraryKind.Photos`（`photo_album → photo`）与 `LibraryKind.HomeVideos`（`folder → video`）作为天然分离的两种媒体库类型，在客户端一级相册空间中统筹呈现（[相册](photos.zh-CN.md)）。`Library` 扩展可选托管上传属性（`ManagedUpload`、`OwnerUserID`、`StorageTemplate`），并引入在 SQLite 与 PostgreSQL 上行为一致的相册专用实体：

* `PhotoAsset`：与 `Item` 1:1 扩展（主键 `ItemID`）——`OwnerID`、`MediaType`（`image` / `video`）、`TakenAt`（UTC）及拍摄地偏移 `LocalOffsetMinutes`、`LocalTakenDate`（`YYYYMMDD`）、`TakenMonth`（`YYYYMM`）、宽高与 `AspectRatio`、`DurationMs`、`ContentHash`（SHA-256）、`PHash`、`Visibility`（`timeline` / `archive` / `hidden` / `locked`）、`LivePhotoVideoID`、Android Motion Photo 的 `MotionOffset`/`MotionLength`、`StackID`、`DuplicateGroupID`、`DeviceID`/`DeviceAssetID`、`TrashedAt` 与单调递增 `UpdateSeq`。
* `AssetExif`：相机/镜头/曝光参数、`Orientation`、`Colorspace`、`IsHDR`、`ProjectionType`、GPS 坐标与 `Geohash`、离线逆地理编码的 `Country`/`State`/`City`、`LivePhotoCID`、`AutoStackID`、`Description`、`Rating` 与 `LockedFields`。
* `AssetEdit` 与 `PhotoStack`：按序记录的非破坏性编辑动作（`crop`、`rotate`、`mirror`），不改写磁盘原图；堆叠将连拍、RAW+JPEG 或手动组合折叠至 `PrimaryItemID` 之下。
* `PhotoAlbum`、`PhotoAlbumAsset`、`PhotoAlbumMember` 与 `PhotoActivity`：与物理目录解耦的多归属虚拟相册，支持自定义封面与排序、智能规则、角色权限（`owner` / `editor` / `viewer`）、一键 Home 共享（`AutoHome`）以及相册与单图级点赞评论流。
* `PhotoPartner` 与 `SharedLink`：伴侣时间轴共享（`InTimeline`），以及支持密码、有效期、下载开关、默认剥离 EXIF/GPS（`ShowExif = false`）与可选访客供图（`AllowUpload`）的公开外链（`/s/p/{slug}`）。
* `PhotoPerson`、`PhotoFace` 与 `AssetOcr`：与影视/音乐演职员 `Person` 严格隔离的相册人物（含可选 `LinkedUserID`、`BirthDate` 与 `IsPet`）、归一化人脸框/特征向量及归一化 OCR 四点文字区域。
* `PhotoMemory`、`PhotoSyncCursor` 与 `PhotoTombstone`：精选回忆（`on_this_day`、`birthday`、`trip`、`year_in_review`、`custom`）、按设备会话记录的增量同步位点及删除墓碑。

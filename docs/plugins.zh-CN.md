# 插件平台

> [English](plugins.md) | 简体中文

> 相关文档：[系统架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [路线图](roadmap.zh-CN.md) · [AGENTS.zh-CN.md](../AGENTS.zh-CN.md)

> [架构 §7](architecture.zh-CN.md#7-插件系统libsplugin) 描述两种插件运行时，以及服务端如何调用插件。本文档描述插件如何获得 Jellyfin 插件所能获得的能力（频道与直播电视除外）：服务端 API、事件、HTTP 路由、任务、数据目录、远程设备以及其余提供者类型。本文档还描述 DLNA：Mavio 把它作为基于这些能力构建的第一方插件发布；以及资源获取新增的提供者类型，和插件可以声明的容器依赖。相应工作是[路线图](roadmap.zh-CN.md)的 P13（平台）与 P14（DLNA）阶段，资源获取提供者在 P15 至 P18。

---

## 1. 原则

* **契约，而非内部实现。** Jellyfin 插件运行在服务端进程内，通过依赖注入获取任意内部服务。Mavio 插件保持隔离：只通过服务端公开的 Connect API 与 `libs/proto/mavio/plugin/v1` 的契约接触服务端。插件能做什么由其 manifest 声明，由宿主授予。
* **一份契约，两种运行时。** 每种能力对 WASM 插件与进程插件的工作方式相同，WASM 沙箱做不到的除外（§9）。
* **只做增量。** 新能力、manifest 字段与宿主服务都追加到 `mavio.plugin.v1`；已发布的内容不改变含义。

## 2. Jellyfin 扩展点及其对应

| Jellyfin | Mavio | § |
| :--- | :--- | :--- |
| 依赖注入服务端服务（`IPluginServiceRegistrator`、`ILibraryManager`、`IUserDataManager`、`ISessionManager` 等） | 宿主 API：按作用域调用服务端的 Connect 服务，可代表某个用户 | §3 |
| `IEventConsumer<T>`、媒体库与会话事件 | `EVENT_CONSUMER`：按类型接收领域事件与活动事件 | §4 |
| 从插件程序集加载的 Controller（`AddApplicationPart`）、`IHasWebPages` | `HTTP_HANDLER`：插件自己在 `/plugins/{id}/` 下的路由 | §5 |
| `IScheduledTask` | `TASK_RUNNER`：在 manifest 中声明、由服务端调度的任务 | §6 |
| 插件数据目录（`DataFolderPath`） | 每个插件一个可写的数据目录 | §6 |
| `ISessionController` | `DEVICE_CONTROLLER`：插件注册并控制的远程设备 | §7 |
| `IRemoteMetadataProvider`、`IRemoteSearchProvider` | `METADATA_PROVIDER`（已有） | — |
| `IRemoteImageProvider` | `IMAGE_PROVIDER` | §8.1 |
| `IExternalId`、`IExternalUrlProvider` | manifest 中的外部 ID 声明 | §8.2 |
| `ILocalMetadataProvider` | `LOCAL_METADATA`：读取宿主传入的旁挂文件 | §8.3 |
| `IMetadataSaver` | `METADATA_SAVER`：返回由宿主写入的文件 | §8.3 |
| `ICustomMetadataProvider`、`IPreRefreshProvider` | `METADATA_PROCESSOR`：在刷新中修改条目的元数据 | §8.4 |
| `ILyricProvider` | `LYRICS_PROVIDER` | §8.5 |
| `ISubtitleProvider` | `SUBTITLE_PROVIDER`（已有） | — |
| `IMediaSegmentProvider` | `SEGMENT_PROVIDER`（已有） | — |
| `IItemResolver`、`IMultiItemResolver`、`IResolverIgnoreRule` | `RESOLVER`：忽略规则，以及由插件解析的文件夹 | §8.6 |
| `ILibraryPostScanTask` | `library.scanned` 的 `EVENT_CONSUMER` 配合宿主 API | §4 |
| `IIntroProvider` | `INTRO_PROVIDER` | §8.7 |
| `IDynamicImageProvider` | `IMAGE_GENERATOR` | §8.8 |
| `IMediaSourceProvider` | `MEDIA_SOURCE_PROVIDER` | §8.9 |
| `IAuthenticationProvider` | `AUTH_PROVIDER`（已有） | — |
| `IPasswordResetProvider` | `PASSWORD_RESET_PROVIDER` | §8.10 |
| 通知服务（webhook、邮件） | `NOTIFIER`（已有），现在接收 §4 的全部活动 | §4 |
| 按媒体库类型的提供者顺序（`MetadataFetcherOrder`、`ImageFetcherOrder` 等） | 按媒体库的提供者顺序与开关 | §8.11 |
| 插件仓库 | 目录（catalog，已有）；第一方插件的目录是 mavioai/plugins 的最新发布版本（[架构 §7.5](architecture.zh-CN.md#75-服务端中的插件)） | — |
| 插件在其仓库中的分类 | 清单与目录中的 `category`：元数据、字幕、下载、身份验证、通知、设备、AI、语音或成人内容，客户端据此对插件分组 | — |
| `IChannel`、`ILiveTvService`、`ITunerHost`、`IListingsProvider` | 不采用 | — |

## 3. 宿主 API

### 3.1 作用域
manifest 在 `permissions.api` 中列出插件可以调用的服务：`<package>.<Service>` 表示全部方法，`<package>.<Service>:read` 表示标注了 `NO_SIDE_EFFECTS` 的方法，例如 `mavio.library.v1.ItemService:read`。其他调用返回 `permission_denied`。

### 3.2 插件以谁的身份行事
* 默认情况下插件以自身身份行事：在其作用域内是管理员，但没有自己的用户，因此涉及调用者自身状态的方法（用户数据、播放）返回 `failed_precondition`。
* 声明 `permissions.act_as_users` 后，请求可以在 `Mavio-User` 头中指定一个用户；此时请求以该用户身份、在该用户的策略下执行，如同该用户亲自发出。被禁用或不存在的用户返回 `unauthenticated`。
* 代表用户行事的设备控制器（§7）还可以在 `Mavio-Device` 中指定自己的某个设备，使其开启的播放归属于该设备的会话。指定它未列出的设备，或指定设备却未指定用户，返回 `failed_precondition`。

### 3.3 传输
插件通过 `guest.HostClient()` 返回的客户端，以基础 URL `http://mavio.host` 访问 API；该客户端既承载 Connect 调用，也承载普通 HTTP 媒体路由：
* **WASM**：经 `http_fetch` 发往 `mavio.host` 的请求在进程内由服务端的处理器树处理，不经过网络。
* **进程**：宿主在插件的私有 socket 目录中的第二个 socket 上提供其处理器树，路径由 `MAVIO_HOST_SOCKET` 给出。

请求到达的通道即标识了插件：宿主会丢弃请求携带的任何凭据（`Authorization`、cookie），因此插件无法借用用户的会话。进程插件的宿主 API socket 要求与插件自身 socket 相同的、每次启动生成的 token。

### 3.4 限制
* WASM 插件调用宿主 API 时，它自身的调用正占用着它的一个实例；如果宿主调用需要同一个插件，会等待另一个空闲实例，直到调用超时仍无空闲实例则失败。
* WASM 插件一次性收到完整的宿主 API 响应，上限 64 MiB，因此 `EventService.Subscribe` 这类服务端流只供进程插件使用。

## 4. 事件

### 4.1 事件类型
事件是 `mavio.plugin.v1.Event`：ID、类型、时间、标题、消息、条目、用户与附加属性。位置以毫秒计。

| 类型 | 时机 | 活动日志 |
| :--- | :--- | :--- |
| `user.login`、`user.login_failed` | 登录 | 是 |
| `user.created`、`user.updated`、`user.deleted`、`user.password_changed` | 账户变更；事件的用户是该账户，附加属性 `by` 是做出变更的用户 | 是 |
| `apikey.created`、`apikey.revoked` | API 密钥 | 是 |
| `settings.updated`、`backup.created` | 管理操作 | 是 |
| `ai.credential_changed`、`ai.login_started` | AI 提供者的凭据（§8.15）；`provider` 属性 | 是 |
| `plugin.installed`、`plugin.updated`、`plugin.configured`、`plugin.uninstalled`、`plugin.failed` | 插件；插件启动失败时为 `plugin.failed` | 是 |
| `task.completed`、`task.failed` | 任务的一次运行结束；附加属性 `task`（任务在 `TaskService` 中的 ID），插件任务另有 `plugin`，其消息即该次运行的消息 | 仅失败 |
| `playback.started`、`playback.stopped` | 播放开始或停止，包括过期或登录结束时；附加属性 `playback`、`session` 与 `position`，停止时另有 `played` | 是 |
| `subtitle.downloaded`、`subtitle.download_failed` | 字幕下载；附加属性 `provider` 与 `subtitle` | 仅失败 |
| `item.added`、`item.updated`、`item.removed` | 媒体库变更，在其事务提交后；附加属性 `library`。仅在有插件消费时才计算 | 否 |
| `library.scanned` | 一次媒体库扫描结束；附加属性 `library` 与 `succeeded` | 否 |
| `userdata.changed` | 用户的条目状态变化：`played`、`favorite`、`position` | 否 |

### 4.2 投递
* `NOTIFIER` 插件像以前一样接收活动日志事件。
* `EVENT_CONSUMER` 插件通过 `EventConsumerService.Consume` 接收类型与 `permissions.events` 中模式（`item.added`、`item.*` 或 `*`）匹配的事件，每批最多 100 个，聚集一秒后发送。
* 每个插件有自己的队列，最多 10,000 个事件；失败的批次以退避方式重试三次，超出队列容量或用尽重试的事件被丢弃并记录警告。对每个插件按顺序投递，至多一次。

## 5. HTTP 路由
* 声明 `HTTP_HANDLER` 的插件在 `/plugins/{id}/` 下处理所有方法，在根路径与基础 URL 下均可访问，等待配置期间也是如此。宿主去掉前缀，把请求交给插件以 `guest.HandleHTTP` 注册的处理器，并以 `X-Forwarded-For`、`X-Forwarded-Host` 与 `X-Forwarded-Proto` 描述客户端的请求。在插件内部，路由位于一个保留路径下，与其 Connect 服务分开。
* 认证由插件负责：路由无需令牌即可访问，因为 DLNA 渲染器与 OAuth 回调需要如此。请求携带有效的 Bearer 令牌时，宿主去掉令牌并添加 `Mavio-User-Id`、`Mavio-User-Name` 与 `Mavio-User-Admin`；不带令牌的请求中的这些头会被去掉。其他 `Authorization` 头原样到达插件。
* 每个响应都带有 `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups`，使插件提供的页面运行在不透明源中，无法读取服务端源的存储。
* manifest 可以把其路由中的一个页面指定为 `config_page`，即相对于 `/plugins/{id}/` 的路径，例如 `settings`，客户端把它与配置 schema 描述的表单并列打开。
* **运行时**：进程插件通过其 socket 上的流式反向代理访问，代理在 `Mavio-Plugin-Token` 中出示插件的令牌，使请求保留自己的 `Authorization`。WASM 请求会被缓冲并受调用超时限制，每个方向至多 16 MiB；ABI 请求信封在请求体之后携带方法与查询字符串，旧的 guest 会忽略它们。

## 6. 任务与数据目录
* **任务**：`TASK_RUNNER` 插件的 manifest 列出任务（ID、名称、说明、至少一分钟的间隔、超时）。它们以 `plugin:{plugin}:{task}` 出现在 `TaskService` 中，并带有插件 ID；它们作为 `plugin.task` 作业在单独的 worker 上运行，调用 `TaskRunnerService.RunTask`：自插件启动起按间隔运行，每次运行排入下一次；也可按需运行。任务的超时（至多六小时，未设置时为一小时）在该次调用中取代 WASM 的调用超时。插件未就绪时跳过定时运行；已不存在的任务的运行被丢弃。一次运行以 `HostService.ReportTaskProgress` 报告进度（0 到 1 的比例，以及其正在做什么的状态，如正在下载的文件；未在运行的任务的报告被忽略），成为其作业的进度与状态以及 `TaskService` 中任务的 `progress` 与 `status`，在任务页面上显示为百分比与状态；Python SDK 的 `report_task_progress` 调用它。`RunTaskResponse` 的 `message` 是这次运行的摘要（不翻译），保存为其作业的 `result` 并显示在任务下方。插件以 `HostService.StartTask`（Python SDK 的 `start_task`）请求运行自己的任务，使其自行开始的工作（如配置之后）出现在任务中：调用立即返回，主机在插件就绪后以管理员运行的方式排入一次运行，已有等待中的运行时并入其中，未声明的任务为 `NotFound`。
* **数据目录**：每个插件有一个可写目录 `<home>/plugin-data/<id>`（`--plugin-data-dir`），升级时保留，纳入备份，卸载时删除。两种运行时都通过 `MAVIO_PLUGIN_DATA` 告知插件其路径（`guest.DataDir()`）；WASM 插件在 `/data` 看到它。
* **宿主操作系统**：两种运行时都通过 `MAVIO_HOST_OS`（`guest.HostOS()`）告知宿主的操作系统及其版本，按 Servarr 应用在 User-Agent 中的写法小写，如 `ubuntu 22.04`：Linux 上取自 `/etc/*release` 的 `ID` 与 `VERSION_ID`，macOS 上取自系统版本属性列表，Windows 上取自 `RtlGetVersion`。
* **设备 ID**：两种运行时都通过 `MAVIO_DEVICE_ID`（`guest.DeviceID()`，TypeScript 中为 `deviceId()`）给插件一个 UUID，代表本机面向那些区分安装的服务——如 OpenAI 的 agent host ID，agent 插件用 ChatGPT 登录时会发送它。它是由本机硬件 ID（Linux 的 `machine-id`、macOS 的 `IOPlatformUUID`、Windows 的 `MachineGuid`）推导出的第 5 版 UUID；在容器中或本机没有硬件 ID 时，改由服务器的 ID（首次启动时随 `$MAVIO_HOME` 生成）推导。这样它在重启、升级和重装之间保持不变，又不泄露硬件 ID。

## 7. 远程设备
* `DEVICE_CONTROLLER` 插件（还需要 `permissions.act_as_users`）通过 `HostService.SetDevices` 保持其设备列表为最新：ID、名称、产品，以及每个设备接受的命令种类。任何插件都可以不经作用域调用 `mavio.plugin.v1.HostService`；其他调用者返回 `permission_denied`。其 `GetServerInfo` 给出服务端的名称、版本、HTTP 与 HTTPS 端口以及基础 URL，供插件生成交给局域网设备的 URL。
* 服务端把每个设备列为 `SessionService.ListSessions` 中的一个会话，带插件 ID、没有用户；插件列出它期间为在线，并且是共享的——每个已登录用户都能看到它、向它发送命令，并获知它的变化。再次列出的设备保留原会话；插件不再列出的设备，或已停止插件的设备，连同其播放一并消失。
* 命令可以把条目作为队列播放、暂停、继续、停止、在队列中前后切换、跳转、显示消息，或设置音量与静音。向设备 `SendCommand` 时，服务端在 30 秒内调用 `DeviceControllerService.SendCommand`，传入命令、设备及其会话，以及发送它的用户；设备不接受的命令返回 `failed_precondition`，插件的错误原样返回给发送者。插件以该用户和该设备的身份执行命令（§3.2）：带着设备的能力通过 `PlaybackService` 开启并上报播放，于是设备的会话显示它正在播放的内容。

## 8. 提供者能力

清单的 `metadata_kinds` 列出插件的元数据和图片服务的媒体类型；没有时，插件服务除 `MEDIA_KIND_JAV` 外的所有类型，其他类型的查找不会到达它。已安装并启用、为 `MEDIA_KIND_JAV` 提供 `METADATA_PROVIDER` 的插件就是 JAV 能力（[jav.zh-CN.md](jav.zh-CN.md) §5）。

### 8.1 图片提供者
`ImageProviderService.GetImages` 针对一次查找返回远程图片（类型、URL、尺寸、语言、评分）。`MetadataService.ListRemoteImages` 把它们与元数据提供者的图片一起列出；刷新时按提供者顺序从中取得条目缺少的图片类型。`scraper-fanart` 为电影、剧集、季、音乐艺人与专辑提供该能力，`scraper-jav` 为 JAV 作品提供该能力。

### 8.2 外部 ID
manifest 在 `external_id_kinds` 中声明外部 ID 类型：键、显示名称、携带它的媒体类型（包括人物），以及可选的 URL 模板，例如 `https://trakt.tv/movies/{id}`。内置类型涵盖 TMDB、IMDb、TheTVDB、TVmaze、AniDB、AniList、aniSearch 与 MusicBrainz；已启动插件的类型排在其后，已列出的键不会被重新定义。`MetadataService.ListExternalIdKinds` 列出它们，可只列某一条目类型的；`ItemService.GetItem` 与 `GetPerson` 返回 `external_urls`，即条目或人物各 ID 的页面，ID 按路径段转义。

### 8.3 本地元数据与保存器
* `LOCAL_METADATA` 插件在 manifest 的 `local_metadata_files` 中声明文件名模式，例如 `*.yaml`。刷新条目时，宿主读取条目文件夹（剧集等文件夹类条目即其自身）中匹配的文件，至多 16 个、每个至多 1 MiB，把文件名与内容连同条目媒体的名称传给 `LocalMetadataService.ReadMetadata`，后者像提供者一样返回元数据。本地元数据的优先级仅次于 NFO，高于提供者；替换元数据的刷新与忽略 NFO 一样忽略它。
* `METADATA_SAVER` 插件在 `MetadataSaverService.SaveMetadata` 中收到条目保存后的元数据（含演职人员与远程图片），返回文件（相对条目文件夹的名称与内容）；在保存本地元数据的媒体库中，宿主把它们与 NFO 文件一起写到该文件夹，除非其中有文件超出该文件夹、会替换媒体本身或超出上述限制。

### 8.4 元数据处理器
`MetadataProcessorService.ProcessMetadata` 在刷新结束、保存之前收到条目合并后的元数据（含最可信来源的演职人员），返回要覆盖其上的元数据：已设置的字段替换条目的字段（已锁定的除外），人员在演员表未锁定时替换其演职人员。处理器依次运行，每个都能看到之前处理器的结果；某个失败时不做任何改动。

### 8.5 歌词提供者
`LyricsProviderService.SearchLyrics`（曲目名、艺人、专辑、时长、外部 ID）返回歌词及其 ID，`DownloadLyrics` 返回歌词：同步歌词为 LRC，否则为纯文本，至多 1 MiB。`MetadataService.SearchRemoteLyrics` 与 `DownloadRemoteLyrics` 仅供管理员使用，向每个歌词提供者搜索，并把选中的歌词以 `.lrc` 或 `.txt` 保存到曲目旁边，替换其其他歌词文件；`GetRemoteLyrics` 以 `GetLyrics` 读取歌词的形式返回选中的歌词而不保存，用于预览；无法解析的歌词或没有时间的同步歌词会被拒绝。在启用了歌词提供者的媒体库中，刷新时为没有歌词的曲目下载歌词（§8.11）。

### 8.6 解析器
`ResolverService.Ignore` 返回文件夹中哪些条目应被忽略；`ResolverService.Resolve` 可以认领一个文件夹并返回其中的条目，像内置解析器那样，且先于内置解析器执行。解析器在扫描的每个文件夹上运行，因此只能是 WASM 插件。

请求携带文件夹信息（媒体库类型、媒体库文件夹、路径、上级文件夹解析成了什么、所属季的编号）及其条目名称。先按插件顺序运行每个解析器的 `Ignore`；然后由第一个认领该文件夹的解析器解析它，没有解析器认领的文件夹交给内置解析器。被认领的文件夹本身可以是一个条目（`folder_item`：剧集、季、专辑、相册），并包含由其文件构成的条目，每个条目带有名称、年份、序号、外部 ID 以及分段视频的后续文件；还包含接下来要扫描的子文件夹及该文件夹对它们而言是什么。条目必须是扫描会产生的类型，且必须对应已存在的条目；附加内容和多版本仍由内置解析器处理。解析器失败或返回无效结果时，该文件夹按不可读处理：扫描保留其下已存储的条目。

### 8.7 片头提供者
`IntroProviderService.GetIntros`（条目 ID、类型与名称，用户 ID）返回某用户播放某条目之前要播放的条目 ID，例如其本地预告片或片前广告，插件通过宿主 API 查找这些条目。`PlaybackService.ListIntros` 按提供者顺序返回它们，每个条目只出现一次，至多 20 个，并排除条目本身、不存在的条目、不能播放的条目以及用户无权访问的条目；某个提供者失败时保留其他提供者的结果。

### 8.8 图片生成器
`ImageGeneratorService.GenerateImages`（条目 ID、类型与名称，以及它缺少的图片类型）返回其中部分类型的图片，格式为 JPEG、PNG 或 WebP，每张至多 8 MiB。刷新结束时，按顺序向生成器请求所有来源都未提供的图片类型，每种类型只生成一次；生成的图片保存在元数据目录（`<id[:2]>/<id>/generated/<kind>.<ext>`），排在其他所有来源之后。之后的刷新保留它们而不再请求，替换式刷新会重新生成，一旦其他来源提供了该类型，生成的图片即被删除。未请求类型的图片或不是图片的内容会被拒绝。

### 8.9 媒体源提供者
`MediaSourceProviderService.GetMediaSources` 返回条目额外的媒体源，每个包含 ID、名称和一个 http(s) URL。播放开始时，服务端询问每个媒体源提供者，用 ffprobe 探测每个 URL（探测结果复用一小时，失败结果复用五分钟），并由插件、条目和插件给出的 ID 派生出稳定的媒体源 ID。播放决策在条目的文件之后考虑它们：服务端通过重定向到该 URL 直放它们，或由 ffmpeg 读取该 URL 进行转封装或转码；它们的码率不像本地文件那样受限。条目详情只列出条目的文件；`PlaybackService.ListMediaSources` 先列出这些文件，再列出媒体源提供者给出的媒体源（标记为 `remote`），供客户端选择播放。

### 8.10 密码重置
`AuthService.ForgotPassword` 为使用密码登录的用户生成一个八位一次性 PIN，连同用户 ID、用户名与过期时间交给服务端设置中选定插件（`password_reset_plugin`）的 `PasswordResetService.StartReset`，由插件以自己的方式（邮件、聊天）投递。无论用户是否存在，它的应答都相同，投递在后台进行。服务端只在内存中保存 PIN 的哈希 30 分钟；新的 PIN 替换该用户之前的 PIN，输错五次即作废。`AuthService.ResetPassword` 凭 PIN 设置新密码，并结束该用户的所有会话。未选定插件时，`ForgotPassword` 以 `FAILED_PRECONDITION` 失败。

### 8.11 按媒体库的提供者顺序
媒体库按能力（元数据、图片、字幕、歌词、片段、集列表）以插件 ID 保存使用哪些提供者以及顺序（`LibrarySpec.provider_order`）。未设置的列表表示按插件 ID 顺序使用所有就绪的提供者；空列表表示不使用任何提供者；未运行插件的 ID 被跳过。刷新、元数据与图片搜索、字幕与歌词的搜索和下载，以及媒体片段作业，都只按媒体库的顺序询问它的提供者。

设置 `download_lyrics` 后，刷新一个旁边没有歌词文件的音轨时，会搜索媒体库的歌词提供者，并保存第一个能下载的歌词，与管理员手动下载相同。

文件包含多集的单集，其查询以 `episode_number_end` 带上最后一集的集号；元数据提供者随后把这些单集作为一个条目描述，名称与简介以 ` / ` 连接，与 Jellyfin 的 TmdbEpisodeProvider 相同。`scraper-tmdb` 和 `scraper-servarr` 都这样做。

季或单集的查询除剧集的外部 ID 外，还以 `series_name` 带上剧集名称，使把每一季作为独立作品的提供者能找到只以序号命名的季：`scraper-douban` 和 `scraper-bangumi` 按它搜索（[中文 §7–§8](chinese.zh-CN.md#7-豆瓣pluginsscraper-douban)）。

在条目保存的内容之外，元数据提供者还给出作品页显示的信息，与 Seerr 相同：电影的预算与票房及其院线上映日期、剧集下一集的播出日期、作品的制作与播出状态（`production_status`）、以代码表示的制片国家、评分所计的票数、按发现筛选所用 ID 给出的类型、关键词与制片厂（`genre_refs`、`keyword_refs`、`studio_refs`），以及在查询所在国家以订阅方式播放该作品的流媒体服务。作品页以 `all_credits` 查询作品，取得其全部演职人员，每项职务都列出；媒体库只保存导演、编剧与制片人。主机不保存这些信息，由 `DiscoverService.GetTitle` 返回。`scraper-tmdb` 从 TMDB 的详情与观看提供方中取得它们。它还在 `remote_trailers` 中给出作品在 YouTube 上的预告片，由条目保存，取自 TMDB 中查询语言与英语的视频。

`GENRE_PROVIDER` 给出插件元数据所映射到的规范类别（`Metadata.genre_keys`）：`GenreProviderService.ListGenres` 返回每个类别的键（`<namespace>:<name>`）、按语言的名称，以及映射到它的原始词。服务端每次启动插件时按键合并词表，使客户端以自己的语言显示类别（[领域模型 §6](domain.zh-CN.md#6-图片人员与署名)）；`scraper-tmdb` 以 `tmdb:<id>` 给出 TMDB 的电影与剧集类别，并以十一种语言命名。元数据提供者还在 `studio_credits` 中返回其署名的公司，附带种类、外部 ID 与 Logo，刷新时匹配到服务端的 Studio；未能确定的值放在 `candidates` 中，进入复核。

### 8.12 资源获取提供者
资源获取（[架构 §13](architecture.zh-CN.md#13-资源获取libsacquire)）新增五种提供者类型，都由服务端汇集，彼此之间从不互相调用：
* `EPISODE_LIST_PROVIDER`：`EpisodeListProviderService.ListEpisodes` 按查询的 `display_order` 编号列出剧集的季与单集，附带绝对集数、元数据，以及标识它们的外部 ID（`provider`）；刷新剧集时，从媒体库中第一个认识该剧集的集列表提供者取得列表，把剧集缺少的单集建为虚拟条目（[领域模型 §4.8](domain.zh-CN.md#48-虚拟条目)）。`scraper-tmdb` 提供它：按播出顺序，或按该显示顺序类型的第一个 TMDB episode group，以其分组作为季。`scraper-servarr` 根据 Sonarr 的 SkyHook 提供它，无论显示顺序如何都按 TVDB 编号，与 Sonarr 给 release 和文件编号的方式一致；`scraper-tmdb` 按带有 TVDB ID 的单集的该 ID 查找它，从而无论这类单集如何编号都能给它们 TMDB 的元数据。
* `LIST_PROVIDER`：`ListProviderService` 为导入列表列出外部列表的作品。`ListSources` 列出提供者给出的列表种类，各带所列作品的种类、它的主体（人物、Studio、合集，或无，如排行榜）、标识主体的外部 ID，以及参数的设置项；`FetchList` 分页返回列表的条目，每项是作品的种类、名称、年份、上映日期、外部 ID、图片与角色。服务端用它同步导入列表，添加自己没有的作品（[领域模型 §6](domain.zh-CN.md#6-图片人员与署名)）。`scraper-tmdb` 提供人物的电影与剧集（其全部署名，或某一部门的署名）、公司的电影、电视网的剧集与合集的电影；`scraper-jav` 提供 FANZA 上某位女优、某个片商或某个厂牌的作品（最新的在前）、畅销作品与新作，每部作品以番号标识，除非要求，否则略去总集篇与 VR 作品；`scraper-douban` 提供豆瓣的片单与榜单。没有 TMDB ID 的条目（如豆瓣的）在添加前，通过其他元数据提供者的搜索按名称、年份与 IMDb ID 在 TMDB 上查找（[中文 §7.2](chinese.zh-CN.md#72-能力)）。
* `DISCOVERY_PROVIDER`：`DiscoveryProviderService` 列出可供发现的电影与剧集。`ListCatalogs` 声明提供者的目录，每个目录有其种类（趋势、热门、即将上映、高分、某作品的推荐或相似作品、别处整理的列表如榜单，或某个合集的电影），针对电影、剧集或两者，并给出它接受的过滤条件与排序；`Discover` 返回目录中一页作品，附带外部 ID、日期、类型、图片与评分，可按类型、制片公司、电视网、关键词、观看平台、原始语言、上映日期、片长、评分、投票数与内容分级过滤；`ListFilterValues` 列出某个过滤条件的取值，或与查询匹配的取值，以及某个国家分级体系中的内容分级；`SearchTitles` 按名称逐页查找电影与剧集，不支持搜索的提供者返回 UNIMPLEMENTED；`GetPerson` 按外部 ID 给出一位人物的简介、生卒日期及其出演与参与制作的电影和剧集，每部作品一次、角色合并，按投票数从多到少排列，不了解人物的提供者返回 UNIMPLEMENTED；`GetCollection` 按外部 ID 给出一个电影合集的简介、图片及按上映顺序排列的电影，不了解合集的提供者返回 UNIMPLEMENTED。`DiscoverService` 标明服务端已有、想要或已被请求的作品。`scraper-tmdb` 按 Seerr 使用 TMDB 的方式提供它：当日趋势、通过 TMDB discover 接口的热门与即将上映作品、高分作品、推荐与相似作品，以及某个合集的电影（合集种类的目录，接受 `tmdb_collection` 外部 ID），由于 TMDB 不能搜索电视网，列出最知名的电视网并按名称匹配，或按 ID 给出某个电视网，依据 TMDB 的分级列表给出内容分级，并按 Seerr 的方式搜索，支持 `tmdb:`、`imdb:`、`tvdb:` 与 `year:` 前缀，依据 TMDB 的人物详情与合并作品表给出人物，简介无译文时使用英文，并依据 TMDB 的合集给出合集。`scraper-servarr` 提供 Radarr 的电影列表：TMDB 的趋势与热门电影、IMDb Top 250 与热门电影、按评分的 StevenLu 列表，以及某部电影的推荐；它不支持搜索，也不了解人物与合集。`scraper-douban` 提供豆瓣的电影与剧集片单；其中的作品不带 TMDB ID，像导入列表的条目一样在 TMDB 上查找。
* `RATINGS_PROVIDER`：`RatingsProviderService` 给出电影或剧集在 TMDB 之外的评分：`GetRatings` 接受其类型、外部 ID、英文名称与年份，返回每项评分的来源（烂番茄的影评人或观众评分、IMDb 评分）、分数、票数、页面以及烂番茄是否认证新鲜；不认识该作品时不返回评分。`DiscoverService.GetRatings` 询问每个评分提供者，如 Seerr 在作品 TMDB 评分旁显示的评分。`plugins/ratings` 如 Seerr 一样无需密钥地提供它：经烂番茄网站所用的搜索得到电影与剧集的烂番茄评分，按 Seerr 的打分匹配名称与年份；按 IMDb ID 从 Radarr 的元数据服务得到电影的 IMDb 评分。`scraper-douban` 以来源 `RATING_SOURCE_DOUBAN` 给出豆瓣用户评分（满分 10）。
* `SCENE_MAPPING_PROVIDER`：`SceneMappingProviderService` 说明 release 以不同于集列表的方式命名和编号剧集的情况，用于把 release 匹配到剧集与单集：`ListSceneMappings` 列出 release 对剧集或其部分季使用的标题，附带其编号的季、用于搜索索引器的标题，以及 release 必须匹配的正则表达式，每条映射来自提供者的某个来源，来源新列出的映射取代它之前列出的；`ListDailySeries` 列出 release 按播出日期命名的剧集；`GetSceneNumbering` 列出 release 对剧集单集的编号与其集列表不同之处。`scraper-servarr` 根据 Sonarr 的服务（scene 映射与日播剧）与 XEM（按 TVDB 的标题与编号）提供它，二者作为两个来源；其中一个不可用时只列出另一个的映射。
* `INDEXER_PROVIDER`：`IndexerProviderService` 搜索索引器。`ListDefinitions` 列出提供者实现的索引器种类（站点，或 Newznab 等协议）及每种所需的设置，并标明其中的机密；插件配置列出据此配置的索引器，`ListIndexers` 列出它们及其能力（Newznab 的搜索参数与分类）、是否因失败而暂被排除，以及服务器的决策与抓取所用的设置（标签、MULTi 发布的语言，torrent 索引器还有必需标志、最少做种数、分享率、做种时间、整季包做种时间，以及抓取时是否拒绝哈希已被拉黑的种子），以及总是接收该索引器 release 的下载客户端；`TestIndexer` 检查索引器的设置；`SearchReleases` 按 ID、标题、季与集在 Newznab 分类中、在时间与大小限制内搜索电影、剧集或文本，无任何搜索条件时读取最近的 release，返回 release（索引器提供时附带来源组、片源、容器、编码与分辨率）与失败的索引器；`GetReleaseFile` 获取 release 的种子文件或 NZB，或其下载链接指向的磁力链接或 ed2k 链接，并拒绝无效的 NZB；`ReleaseService` 搜索每个就绪的索引器提供者，并保存其索引器一小时，直到插件重启或重新配置。`plugins/indexers` 把站点给出的内容（Cookie、Newznab 能力、API 令牌）与每个索引器的状态一起保存在其数据目录中，跨重启保留。由 `plugins/indexers` 提供。
* `DOWNLOAD_CLIENT_PROVIDER`：`DownloadClientProviderService` 把 release 发送给下载客户端。`ListDownloadClientDefinitions` 如索引器定义那样列出提供者实现的客户端种类及每种所需的设置；插件配置列出据此配置的客户端，每个客户端有电影、剧集与 JAV 作品各自的分类（JAV 留空时用电影的），`ListDownloadClients` 列出它们的协议及其接收的其他协议（`additional_protocols`）、优先级、标签、主机（服务端据此建议在哪里读取客户端的文件夹）、是否偏好种子文件而非磁力链接，以及是否因失败而暂被排除；`TestDownloadClient` 检查客户端的设置，对不妨碍其工作的问题（缺少分类、开发版本）返回警告；`AddDownload` 把电影或剧集的种子文件、磁力链接、ed2k 链接或 NZB 发送给客户端，并标明是否为近期发行、附带其索引器要求的做种条件、是否为整季（Pneumatic 拒绝整季）、release 及其电影或剧集的信息（质量、语言、发布组、索引器、年份、合集、制片公司、标题 slug，Flood 将其添加为标签），以及为其拉黑的种子哈希（release 未给出哈希的种子，若其哈希在其中则被拒绝），返回下载的 ID；客户端不接受磁力链接时以 unimplemented 失败，由服务端改发种子文件，客户端拒绝该 release 时以 failed precondition 失败；`ListDownloads` 列出客户端分类中的下载及其状态、大小、分享率与输出路径，以及各客户端自身的信息（输出目录、是否自行删除已完成的下载、其整理方式）；`GetDownload` 在入库前重新读取下载；`RemoveDownload` 删除下载，按需连同其文件；`MarkDownloadImported` 把已入库的下载移到客户端的已入库分类。`DownloadService` 如同 Radarr 的 DownloadClientProvider，把每个 release 发送给接收其协议的客户端：与电影或剧集共享某个标签的客户端，否则为无标签的客户端；索引器指定了下载客户端时即用它；否则在其中未因失败而暂被排除者里（若全被排除，则为全部，除非该 release 因等待客户端恢复而处于待定），优先级最高的那些轮流使用。由 `plugins/download-clients` 提供；它把抓取给出的各种子的做种限制保存在数据目录中（`seeds.json`），使其在重启后保留，并按 `history_limit` 列出 Usenet 客户端的历史条数。其清单把 qBittorrent、Transmission 与 SABnzbd（LinuxServer 的镜像）以及 aMule（`ngosang/amule` 3.2，其 External Connections 密码是生成的密钥，其 eD2k 端口由在镜像入口之前运行的 shell 脚本设为对等端口）声明为可选的容器依赖，每个都有位于 `/downloads` 的文件夹 `downloads`，其凭据作为密钥生成：qBittorrent 与 SABnzbd 由在镜像的 init 之前运行的 Python 脚本设置（网页界面的用户与密码；SABnzbd 的 API 密钥、主机白名单、文件夹以及分类 `movies-mavio` 与 `tv-mavio`），Transmission 由其环境变量设置；qBittorrent、Transmission 与 aMule 发布对等端口（6881、51413 与 4662）。它还声明 `INDEXER_PROVIDER`：搜索其网络的客户端（设置了 `search` 的 aMule）是同 ID 的索引器，不设 `download_client_id`：eD2k 链接任何 eD2k 客户端都能接收，例如网盘的离线下载。其 `container_clients` 列出它们，每个只在其容器设置好后才能启用；每个都可像客户端一样设置其定义中不由容器填写的设置（容器填写地址、凭据与文件夹，下载按容器的默认放在 `/downloads` 中，Transmission 的放在 `/downloads/complete/<分类>` 中），例如分类（来源为 `container-download-clients` 的 `x-mavio-options`，由 `ListDownloadClientDefinitions` 在请求容器时列出）；容器就绪者成为客户端 `container-<name>`，名为“<定义> (container)”，使用这些设置（覆盖该定义的默认设置）、容器的地址及其密钥。服务端在它挂载的位置读取这类客户端的文件夹（`DownloadClientPath.container`），这类客户端（以 `DownloadClient.container` 标明）不接受自己的映射（[架构 §16.3](architecture.zh-CN.md#163-托管依赖)）。

配置的每个索引器与下载客户端都有一个由服务器生成的 ID（架构 §7.5）和一个由管理员给定的名称——默认取其定义的名称——在插件的索引器或下载客户端中唯一（不区分大小写）；与 Prowlarr 一样，同一定义可以配置多次。配置 schema 把定义、以及索引器的下载客户端作为选项提供。

两个面向网络的提供者都是进程插件：索引器与下载客户端的地址由管理员配置，WASM 清单的 `http_hosts` 无法列出它们，而且索引器需要长期会话。

### 8.13 字幕提供者
`SUBTITLE_PROVIDER` 为字幕获取（[架构 §14](architecture.zh-CN.md#14-字幕获取libsacquiresubtitles)）服务，如 Bazarr 的提供者为其服务。`SubtitleProviderService.ListSubtitleProviders` 列出插件实现的提供者及各自的设置（标出机密项）、是否启用、是否被限流及限流到何时；`SearchSubtitles` 接受视频的描述（名称、别名、ID、季、集与绝对集数、年份、release 名称及其来源、发布组、分辨率、编码、版本与流媒体服务、帧率、文件名、大小与 OpenSubtitles 哈希）与多种语言及其 forced 与听障要求，返回带提供者、release 名称、语言、标记以及提供者判定匹配的属性的候选，由服务端评分；`DownloadSubtitle` 返回其中之一，已从压缩包中取出。失败带有类型（请求过多、下载额度、服务不可用、认证、配置、应阻止的字幕），插件据此限流该提供者。`plugins/subtitles` 以进程插件提供它：其站点位于登录、cookie、Cloudflare 与验证码之后，有的自托管在管理员给出的地址，且它在数据目录中保存会话、限流状态与验证码服务的账号。

字幕提供者不读取音频：从视频音频转写的字幕来自服务端的转写来源，使用 `SPEECH_TO_TEXT` 插件的转写器（§8.16，[架构 §14.5](architecture.zh-CN.md#145-翻译与转写)）。

### 8.14 字幕翻译器
`SUBTITLE_TRANSLATOR` 如 Lingarr 一样以翻译服务翻译字幕（[架构 §14.5](architecture.zh-CN.md#145-翻译与转写)）。`SubtitleTranslatorService.ListSubtitleTranslators` 列出插件实现的翻译器及其设置、是否启用、每次接受多少字幕条、是否保留 SubRip 标记以及可翻译的源语言与目标语言（BCP 47，为空表示任意），服务端据此排列翻译器链；`TranslateSubtitleLines` 接受翻译器、源语言与目标语言、字幕条的文字（纯文本，或对保留标记的翻译器为 SubRip 中的形式）以及电影或剧集的描述，返回同样数量的译文（空译文保留原字幕条）及署名。服务端解析字幕、分批发送字幕条并写出译文。`plugins/subtitles` 实现了 Lingarr 的翻译服务：DeepL（以账户密钥调用其 API，每次请求五十条，以 `:fx` 结尾的密钥使用免费 API）与 LibreTranslate（服务器 URL 及可选密钥，每次请求 25 条），二者的语言由服务列出并保留一天；以及如 Lingarr 所用的 GTranslate 库那样无需密钥访问的 Google 翻译（其浏览器扩展的端点，带请求令牌）、Bing Translator（其页面的端点，使用页面的凭据，每小时重新读取）、Microsoft Translator（其 Android 应用的 API，请求按该应用的方式签名）与 Yandex.Translate（其 Android 应用的 API），每次请求一条、同时四条、每批二十条，语言为 Lingarr 为它们列出的语言。语言按 BCP 47 匹配到服务的代码（`zh` 为 `zh-Hans`，`pt` 为 `pt-BR`）。限速与服务不可用如实报告，由服务端重试；被拒的密钥、用尽的配额与服务缺少的语言不重试，任何一条失败则其所在批次失败。

### 8.15 AI 网关与智能体会话
`AI_GATEWAY` 代表服务端访问 AI 模型提供商，使服务端的任何功能都不持有凭据。`AiGatewayService.ListAiProviders` 列出提供商及其认证方式（API key、OAuth 登录、登录是否为订阅登录，如 Claude Pro 或 ChatGPT Plus）、已保存的凭据与是否可用；`ListAiModels` 列出其模型，以及上下文窗口、推理、图片输入与价格。`SetAiApiKey` 保存或删除 key，`LogoutAi` 删除凭据。OAuth 登录在插件中运行：`StartAiLogin` 开始登录，同一时间只运行一个——新的登录会取消仍在运行的登录，因为有些登录（如 ChatGPT 的）监听固定的本地端口——`GetAiLogin` 返回登录展示的内容（登录页面、设备码、进度）、它询问的内容以及是否结束，`WatchAiLogin` 在每次变化时以流式传送同样的内容，直到登录结束，`AnswerAiLogin` 作答，例如在提供商的重定向无法到达插件时提交浏览器被重定向到的地址；客户端经由服务端跟随登录。`CompleteAi` 请求模型给出一个回答，请求给出 schema 时回答为符合它的 JSON，并返回用量与费用；`StreamAi` 随生成以流式传送回答的文本与推理，最后给出同样的响应。失败带有 Connect 错误码：值得重试的失败（限流、过载、网络）为 unavailable，没有可用凭据为 unauthenticated，提供商或模型未知为 not found，上下文溢出为 invalid argument。

`AGENT_SESSION` 持久地保存与模型的会话（`AgentSessionService`）：以模型与指令创建，可列出、连同消息读取、以 `SendAgentMessage` 继续（其请求 ID 使重试成为同一条消息）或以 `StreamAgentMessage` 继续（随回答增长以流式传送目前为止的回答，最后给出回答），以及删除。回答进行中以引导（steer）方式发送的消息被放在回答的下一个边界——其工具调用之后、再次询问模型之前——而不是等回答结束；`AbortAgentMessage` 中止正在进行的回答，该回答以取消结束，已完成的工具调用保留。一个回答由其每次模型调用所说的话组成，各占一段：模型在调用工具前写下的文本位于下一次调用的文本之前，在流、回答与读取的消息中都是如此。每条消息与回答都在返回之前保存。会话以宿主所命名的所有者创建，所有者在重启后保留并随会话返回，`ListAgentSessions` 可以按所有者只列出其会话；服务端以用户的 ID 命名用户，并且除管理员外，只向每位用户显示其拥有的会话（[架构 §11](architecture.zh-CN.md#11-api-与认证appsserver)）。

助手的会话（[助手 §6](assistant.zh-CN.md#6-ai-路径)）还具有：
* **远程工具**：会话创建时附上服务端工具的声明——名称、描述，以及参数与结果的 JSON Schema——由模型调用、服务端运行。`WatchAgentToolCalls` 向服务端以流式传送正在等待的调用，再传送每个新调用，带有其 ID、会话、所有者、工具与参数，无论调用来自模型还是代码模式脚本；`SubmitAgentToolResult` 以给模型的文本、结构化结果与是否失败回答一个调用。调用持久地等待，直到被回答或其会话被删除；插件重启后同一个调用以同一个 ID 再次列出，服务端根据它运行过的调用的记录回答，不再运行。
* **代码模式**（会话创建时开启）：模型还拥有 pi-durable 的 `codemode` 工具，其 JavaScript 在 QuickJS 沙箱中调用会话的工具，每次调用都是一次嵌套调用，和普通调用一样到达服务端。
* **不经回答而添加的消息**：`AddAgentMessages` 添加一条用户消息及其回答（由助手的快速路径产生），不询问模型。
* **记忆**：以记忆键（服务端的用户 ID）创建的会话拥有插件的 `remember`、`forget` 与 `recall` 工具，其指令在预算内包含该键的记忆；`EndAgentSession` 结束会话，并启动一个后台任务把会话整理进该键的记忆。`ListAgentMemories`、`UpdateAgentMemory`、`DeleteAgentMemory` 与 `DeleteAgentMemories`（删除一个键的全部记忆）供服务端显示与管理它们。

`plugins/ai` 以基于 [PiG](https://github.com/Pi-in-Go/PiG)（`ai`、`durable`、`codemode`）的 `CGO_ENABLED=0` Go 子进程插件提供这两项能力：PiG 支持的所有提供商，带 API key、OAuth 登录（包括订阅登录；客户端提示风险并交由管理员决定）以及其配置添加的、由 OpenAI 兼容 API（如 Ollama 的）提供的提供商；凭据保存在其数据目录中（`credentials.json`，只有服务端的用户可读），会话保存在那里的纯 Go SQLite 数据库中，因此进行中的回答在重启后继续。PiG durable 永久保留对话的条目：插件记录已删除的会话（`deleted-sessions.json`），在下次启动、打开数据库之前删除它们的对话，连同它们拥有的对话及其文档。按 schema 的回答经由模型调用的工具给出，提供商支持时使用约束采样。远程工具是声明为可安全重放的 durable 工具，它们把调用交给服务端并等待结果；代码模式是 PiG 的代码模式扩展及其运行在 `wazero` 上的内嵌 QuickJS WASM 沙箱；记忆是以记忆键为键的 durable 文档族，`recall` 用 Okapi BM25 检索它们，删除一个键的记忆会连同其会话的文档一起清除。

### 8.16 语音会话与转写
`VOICE_SESSION` 运行助手的语音会话（[助手 §8](assistant.zh-CN.md#8-语音)）。`VoiceSessionService.ListVoiceServices` 列出插件实现的识别与合成服务，每个都有名称、显示名称与设置，以及由它们配置出的识别器与语音，每个都有 ID、管理员给它的名称、所属服务、是否启用、语言（BCP 47）、是否接受提示以及是否就绪（对本地服务而言即其模型已下载）。`OpenVoiceSession` 准备一个会话——其 ID、用户的语言、模式、识别器与语音、提示、轮次设置以及会话令牌——并返回其 WebSocket 在插件 socket 上的路径，服务端连接该路径，转接客户端的 WebSocket（[助手 §8.6](assistant.zh-CN.md#86-协议)）；`CloseVoiceSession` 结束会话。该 WebSocket 位于插件 socket 上 `/plugins/{id}/` 不路由的保留路径之下（§5），因此只有服务端能访问它。会话令牌放在 `Mavio-Voice-Session` 头中，让插件可以在宿主 API 上以会话用户的身份、在其设备上调用 `AssistantService.Ask`、`SteerAsk` 与 `AbortAsk`，仅限该会话，直到会话结束，与插件的权限范围无关；插件无需 `act_as_users`。

`SPEECH_TO_TEXT` 转写字幕（[架构 §14.5](architecture.zh-CN.md#145-翻译与转写)）。`SpeechToTextService.ListTranscribers` 列出插件实现的转写服务及其设置，以及由它们配置出的转写器及其 ID、名称、所属服务、是否启用与就绪、语言、模型的好坏（`quality`，从 1 起，0 为未知）、可接受的最长音频以及是否翻译为英语。`TranscribeSpeech` 把从宿主 API 的 URL（`/speech/audio/{token}`，与视频开头对齐的 16 kHz 单声道 16 位 PCM；参数 `stream` 选择音频流，`seconds` 只取开头若干秒）读取的音频转写为带时间的分段；可指定语言或检测语言，可转写或翻译为英语；可附带提示词——名字——由转写器作为前文交给 Whisper；去掉 Whisper 自己也存疑或很可能编造的分段，并在对齐模型下载后（翻译时除外）用强制对齐按词给每段计时、拆成句子。`DetectSpeechLanguage` 检测前 30 秒的语言。失败带有 Connect 错误码，与 AI 网关相同。

`plugins/speech` 以基于 [Pipego](https://github.com/greatacademy/pipego) 的 `CGO_ENABLED=0` Go 子进程插件提供这两项能力，用 Go SDK 构建（[架构 §7.4](architecture.zh-CN.md#74-插件-sdk-结构)）：
* **设置**：`recognizers`、`voices` 与 `transcribers`，每个都有服务端生成的 ID、从插件实现的服务中选取的服务（来源为 `voice-recognizers`、`voice-synthesizers` 与 `transcription-services` 的 `x-mavio-options`，列出这些服务）、管理员给它的名称、是否启用，以及其服务的设置——Mavio 对它的需要，如 key（机密项）、模型、音色、区域或地址——因此同一种服务可以配置多次，服务端以插件的 ID 加上各自的 ID 来命名它们。
* **语音管线与服务**：Silero VAD（`pipego/dsp`）与 Smart Turn v3.2（`pipego/smartturn`）通过内嵌 Rust WASM（`wazero`）与纯 Go ONNX 零依赖运行；云端 STT 与 TTS 使用 Pipego 的原生 Go 提供商（`openai`、`deepgram`、`cartesia`、`elevenlabs`、`assemblyai`、`soniox`、`speechmatics`、`google`）（[助手 §8.7](assistant.zh-CN.md#87-识别与合成服务)）。
* **speaches 上的本地语音**：Whisper STT、Kokoro TTS（`speaches-ai/Kokoro-82M-v1.0-ONNX`）与 Piper TTS（`speaches-ai/piper-<voice>`）运行在插件的容器依赖 `speaches`（§11）上：使用其 CPU 镜像，或在容器引擎经 CDI 或 NVIDIA runtime 提供 NVIDIA GPU 时使用其 CUDA 镜像；其模型保存在容器的卷中，以 int8 量化运行；插件被配置时以及模型下载完成后，已启用 Whisper 识别器的模型会被加载进其内存，使会话的第一句话无需等待加载。其模型包括只转写日语的 kotoba-whisper。每个转写器都有设置 `languages`，即它所转写语言的 BCP 47 标签，为空表示任何语言或其模型的语言（kotoba-whisper 为日语）；`ListTranscribers` 报告它们，使服务端为每种语言选用其转写器。
* **转写与强制对齐**：转写服务直接调用 speaches 与 OpenAI 兼容的转写 API（请求 `verbose_json`），一次一个视频，带蒸馏模型 VAD 分批与轻声语音补采。可选 MDX-Net 人声分离（`Kim_Vocal_2.onnx`）与 MMS 强制对齐（`onnx-community/mms-300m-1130-forced-aligner-ONNX`，int8，317 MB）通过无 CGO 的 `purego` ONNX Runtime 加载器（`ort.go`）运行。
* **模型**：本地服务的模型由插件的 `download-models` 任务下载——Whisper、Kokoro 与 Piper 经由 speaches 的模型 API，而在启用了转写器时，MMS 强制对齐模型（以及宿主机未安装时按需拉取对应平台的 ONNX Runtime 共享库）经由管理员为插件指定的代理（§12.1）下载到数据目录（`models/`），并报告进度与正在下载的文件（§6）；缺少模型的配置会启动该任务（`StartTask`）；Whisper 模型在下载期间未就绪。

### 8.17 质询求解器
`CHALLENGE_SOLVER` 解答位于 Cloudflare 或 DDoS-Guard 之后的站点的质询（[架构 §17.2](architecture.zh-CN.md#172-质询求解器)）。`ChallengeSolverService.Solve` 接受 URL、方法（GET，或带表单正文及其内容类型的 POST）、求解时经由的代理与超时，返回通过质询的 cookie（名称、值、域、路径）、取得它们时的 user agent 以及解答它的求解器。其他插件从不直接调用它：它们以代理的 ID 调用 `HostService.SolveChallenge`，由服务端解析代理后依次交给就绪的求解插件；没有时答复 unavailable。由 `plugins/solvers` 以 FlareSolverr 提供（§12）。

### 8.18 外部账号关联（`CAPABILITY_ACCOUNT_LINK`）
`ACCOUNT_LINK` 让任意插件都能提供结构化、交互式的外部服务登录流程（二维码扫码、OAuth 设备码、OAuth 网页授权、短信/验证码提示、API Token 或 Cookie / `cookies.txt` 导入），不再依赖难以携带用户身份的独立 HTML `config_page`，在 Web、桌面、移动端与 TV 端拥有完全一致的原生体验。

* **无状态一元插件契约（`mavio.plugin.v1.AccountLinkService`）**：同时适配多实例 WASM 插件与进程插件。
  * `ListAccountProviders` 声明插件提供的账号槽位（如 `netease`、`qq`、`youtube`、`lastfm`、`listenbrainz`）、显示名、支持的登录方式以及是否支持家庭共享兜底。
  * `StartAccountLogin`、`PollAccountLogin` 与 `AnswerAccountLogin` 构成由不透明 `state` 驱动的步骤机，返回二维码（URL 文本或 PNG 图片字节）、设备码、授权链接、交互输入框、已扫码预览资料（头像与昵称）、建议轮询间隔，并在成功时返回 `AccountCredentialResult`（`credential_json`、`profile`、`expires_at`）。
  * `VerifyAccount` 校验已存凭据、返回最新资料/会员状态及结构化诊断信息（可顺带返回续期后的凭据）；`RefreshAccount` 主动续期可刷新凭据（如 OAuth `refresh_token` 或 QQ 音乐会话密钥）。
* **服务端统一加密存储与家庭共享兜底（`mavio.user.v1.AccountLinkService`）**：
  * 服务端驱动轮询并通过 `WatchLinkedAccountLogin`（及 `GetLinkedAccountLogin`）向客户端实时推送登录状态；收到最终凭据后剥离原始机密，使用由服务端身份密钥派生的 AES-GCM 密钥（以 `(plugin_id, provider, user_id)` 绑定 AAD）加密存入 `libs/store` 的 `plugin_account_credentials` 表，随服务端备份自动纳入并在卸载插件时自动清理。
  * 每位已登录用户均可自主关联自己的外部账号；管理员还可额外绑定**家庭共享账号**（`user_id = NULL`）并控制 `allow_shared_fallback` 开关。未绑定个人账号的家庭成员在共享兜底开启时自动使用共享账号；一旦成员绑定了个人账号，其歌单、发现、试听与 Scrobble 始终优先使用个人账号。
* **透明按用户透传凭据**：服务端调用任何声明了 `CAPABILITY_ACCOUNT_LINK` 的插件能力 RPC 时，自动按调用用户解析有效凭据（个人账号 > 开启的共享兜底 > 匿名态），通过 Connect 请求头（`Mavio-Account-User-Id` 与 Base64 编码的 JSON 映射 `Mavio-Account-Credentials`）注入；插件内调用 `guest.AccountCredential(ctx, provider)` 与 `guest.AccountUserID(ctx)` 即可无状态读取，WASM 实例内存中不滞留任何用户机密。

### 8.19 音乐流媒体平台（`CAPABILITY_MUSIC_PLATFORM`）
`MUSIC_PLATFORM`（`mavio.plugin.v1.MusicPlatformService`）让任意音乐插件都能完整融入 Mavio 的独立音乐空间，服务端与客户端均不硬编码插件 ID：

* **细粒度能力自声明（`GetMusicCapabilities`）**：插件按方法粒度声明自身支持的能力（`daily_picks`、`browse`、`search_kinds`、`album`、`artist`、`playlist`、`user_library`、`stations`、`comments`、`like_track`、`save_album`、`follow_artist`、`save_playlist`、`manage_playlists`、`post_comment`、`like_comment`、`stream`、`music_video`），服务端与各客户端据此动态展示或隐藏对应入口、标签页与写操作。
* **声明式防盗链与请求头规则（`request_headers`）**：插件在 `GetMusicCapabilities` 中声明按域名匹配的请求头规则（`hosts` 支持精确域名与 `*.suffix` 通配、`kinds` 涵盖 `"audio"`、`"video"` 与 `"image"`、`headers`）。服务端 `/music/stream/{token}` 与 `/music/video/{token}` 代理按规则对音频与 MV 上游请求附加请求头，并在跨主机重定向时自动剥离 `Cookie`、`Authorization` 与 `Referer`。
* **结构化发现与通用 `Browse` 频道协议（`GetMusicHome`、`GetMusicBrowse`）**：区块支持 `tracks`、`albums`、`artists`、`playlists`、`stations`、`videos`、`links`（`MusicLink`）、`more_page` 与 `empty_message`，插件无需改动协议或客户端路由即可发布任意自定义频道页（统一渲染于 `/music/browse/$pluginId/$page`）。封面与头像 URL 可携带 `{size}` 模板占位符，由客户端按槽位尺寸动态解析。
* **检索、个人曲库、播放、MV 与写操作**：涵盖 `SearchMusicPlatform`、`GetMusicAlbum`、`GetMusicArtist`、`GetMusicPlaylist`、`GetMusicUserLibrary`、`GetMusicStationTracks`、`GetMusicTrackComments`、`GetMusicStream`、可选 `GetMusicVideos` 与 `GetMusicVideoStream`（支持 Progressive、HLS 与 Split DASH 三种交付形态，见[音乐 §6.4](music.zh-CN.md#64-音乐视频传输与歌曲--mv一体播放)）、批量红心回显 `CheckMusicLiked`、`SetMusicFavorite`、`ManageMusicPlaylist`（`create` / `rename` / `delete` / `add_tracks` / `remove_tracks`）、`PostMusicComment` 与 `LikeMusicComment`。当插件返回 `CodeUnauthenticated` 时，客户端自动在当前页面弹出该插件的 `ACCOUNT_LINK` 登录面板。（`scraper-theaudiodb` 另在 `METADATA_PROVIDER` 中声明 `MEDIA_KIND_MUSIC_VIDEO` 以负责本地 MV 元数据刮削。）

## 9. 运行时差异
| | WASM | 进程 |
| :--- | :--- | :--- |
| 宿主 API | 经 `http_fetch` | 经宿主 socket |
| HTTP 路由 | 缓冲，16 MiB | 流式 |
| 网络 | 仅 `http_hosts` | 操作系统的全部网络，包括 UDP |
| 解析器 | 可以 | 不可以 |
| 长任务 | 至多任务超时 | 不限 |
| 容器依赖 | 支持；其地址加入 `http_hosts` | 支持 |
| 服务端结束时 | 随之结束 | 读到 stdin 结尾时停止（`MAVIO_PLUGIN_LIFELINE=stdin`），Go、TypeScript 与 Python SDK 均如此 |

## 10. DLNA（`plugins/dlna`）
DLNA 是第一方进程插件：它需要 UDP 组播（WASM 没有 socket）和长期运行的监听。它为服务端支持的每个平台构建，并打包进容器镜像（§10.6）。

### 10.1 能力
`HTTP_HANDLER`（设备描述、控制与事件 URL、媒体）、`DEVICE_CONTROLLER`（推送播放）、`EVENT_CONSUMER`（`item.*`，用于内容更新），以及带 `act_as_users` 和 `LibraryService:read`、`ItemService:read`、`PlaybackService` 作用域的宿主 API。

### 10.2 媒体服务器
* **发现**：在每个网络接口的 239.255.255.250:1900 上运行 SSDP：发送 `NOTIFY` alive 与 byebye，并应答针对根设备、`MediaServer:1`、`ContentDirectory:1`、`ConnectionManager:1` 与 `X_MS_MediaReceiverRegistrar:1` 的 `M-SEARCH`。描述 URL 使用请求到达的网络接口上的服务端地址，以及 `HostService.GetServerInfo` 给出的 HTTP 端口与基础 URL。
* **内容**：以配置的用户身份执行 `ContentDirectory` 的 `Browse` 与 `Search`，覆盖该用户的媒体库、文件夹、剧集、季、专辑、艺人、播放列表与合集，以 DIDL-Lite 输出；`SystemUpdateID` 随媒体库事件变化，并通过 GENA 通告。
* **媒体**：每个 `res` URL 都是插件路由 `media/{item}/{file}`，profile 由 `?profile=` 指定或按请求头匹配。请求会通过 `PlaybackService` 按渲染器的 profile 开启一次播放（直放，或渐进式转封装、转码，因为多数渲染器不支持 HLS）；同一用户、条目、profile 与起点的请求共用一次播放，空闲四分钟后释放。宿主的媒体路由以支持 Range 的方式代理，并带上渲染器期望的 DLNA 头（`contentFeatures.dlna.org`，其 `DLNA.ORG_OP` 在直放时为 01、按时间跳转时为 10；以及 `transferMode.dlna.org`）；`TimeSeekRange.dlna.org` 让转码从给定时间重新开始。profile 接受时，字幕以指向 `subtitles/{item}/{file}`（SRT）的 `res` 或 `CaptionInfo.sec` 提供，否则烧录。图片经由 `images/{id}?size=` 以 JPEG 缩略图或大图提供。

### 10.3 推送播放（Play To）
* 插件每五分钟搜索一次 `MediaRenderer:1` 设备并跟随其通告，读取其描述，并以匹配的 profile 把每个设备注册为设备（§7）。配置中列出的渲染器（例如位于其他子网的渲染器）从其描述 URL 读取。
* 命令映射到 `AVTransport` 与 `RenderingControl`：播放（以路由 `play/{playback}/stream.{ext}` 及其 DIDL-Lite 调用 `SetAVTransportURI`，再 `Play`）、暂停、继续、停止、跳转（直放用 `REL_TIME`；转码从该位置重新开始）、在插件维护的队列中切换下一项和上一项、音量与静音。插件每秒轮询一次传输状态，至多每五秒上报一次进度；渲染器在结束前十秒内停止即视为播完，并开始下一项。渲染器改放其他 URI，或连续三次轮询失败，其播放被停止。

### 10.4 设备 profile
内置 profile 覆盖三星、LG、索尼与松下电视以及 Kodi、VLC，其余设备使用通用 profile。profile 包含 `name`；`match` 规则，即对 `friendly_name`、`manufacturer`、`model_name`、`model_number` 与请求 `headers` 的正则表达式，所设字段须全部匹配；以 JSON 形式的 `ClientCapabilities` 描述其接受内容的 `capabilities`；以及其特殊行为：`time_seek`、`caption_info`、`subtitle_res`，和替换容器 MIME 类型的 `mime_types`。配置中的 profile 替换同名的内置 profile，并先于其他 profile 尝试。

### 10.5 配置
提供其媒体库的 `user`（必填）、显示的 `server_name`、`media_server` 与 `play_to`（默认开启）、使用的 `interfaces`（默认为所有已启用、支持组播且有 IPv4 地址的接口）、`announce_interval_minutes`（默认 30）、`ssdp_port`（供测试）、`renderers`（额外的描述 URL）与 `profiles`。

### 10.6 打包
`tools/plugindist` 与其他第一方插件一起，为 Linux、macOS 与 Windows 的 amd64 和 arm64 构建插件，并把每个平台打成包含 `manifest.json`、其译文与可执行文件的目录 zip 包（[开发指南 §7](development.zh-CN.md#7-发布与版本)）。容器镜像在其插件种子目录中附带该插件（架构文档 §12）；SSDP 组播只能到达使用宿主网络的容器。

## 11. 容器依赖
插件可以依赖以容器镜像运行的服务，例如 FlareSolverr。插件在清单中声明该服务；由服务端在容器引擎上运行它，或由管理员运行它并给出地址（[架构 §16](architecture.zh-CN.md#16-容器依赖libscontainers)）。插件只看到地址，因此两种方式下插件的行为相同；没有容器引擎的管理员也可以让插件指向以其他方式运行的服务。

### 11.1 声明
清单的 `containers` 列出依赖，每个依赖包含：
* `name`：在插件内唯一，由小写字母、数字与连字符组成；容器名为 `mavio-<plugin>-<name>`，其中 `<plugin>` 是插件 ID 的最后一段。
* `description`：用途，向管理员显示。
* `image`：带 digest 的引用（`repository:tag@sha256:…`）；没有 digest 的镜像被拒绝。
* `port`：服务在容器内监听的端口；`health_path`：服务就绪时返回 2xx 的 HTTP 路径，未设置时以端口可连接为准。
* `command`、`env`：参数与环境变量。值 `${secret:<key>}` 是服务端为该依赖生成一次的随机密钥；`${address}` 是其他容器访问该依赖自己时的地址 `http://mavio-<plugin>-<name>:<port>`；`${peer_port}` 是其对等端口；`${uid}` 与 `${gid}` 是服务端运行所用的用户与组（没有时为 1000），供以它们的身份写入共享文件夹的镜像使用。
* `entrypoint`：替换镜像的入口点，用于在运行镜像自己的入口点之前设置服务的命令，例如 `/bin/sh`。
* `volumes`：按卷名给出的挂载路径，例如 `{"cache": "/root/.cache"}`。
* `folders`：挂载到托管容器中的服务端文件夹，每个包含 `name`、容器中的 `path`（绝对路径，不是卷的路径）与 `description`；服务端运行它之前，由管理员为每个文件夹选择服务端的文件夹，缺失时服务端创建它。
* `peer_port`：服务接受对等方连接的端口，例如 BitTorrent 客户端的端口，以相同的端口号在宿主机的所有接口上发布 TCP 与 UDP；管理员可以修改，为 0 时不发布。
* `gpu`：不设置表示不用，或 `GPU_SUPPORT_OPTIONAL`、`GPU_SUPPORT_REQUIRED`（NVIDIA），以及 `gpu_image`：使用 GPU 时若为另一个镜像，则为该镜像，同样带 digest；服务端按引擎提供的方式为它提供 GPU，经 NVIDIA 运行时或 CDI 设备（架构文档 §16），因此为两者发布的同一个镜像（如 CUDA 镜像）只需声明一次；`memory_mib` 与 `cpus`：托管容器的限制。
* `host_access`：服务是否以名称 `host.docker.internal` 访问服务器宿主机上的服务：Docker 把它映射到宿主机（`host-gateway`），Docker Desktop 与 Podman 自行提供该名称。在 Linux 上，宿主机上的服务须监听回环接口之外的接口才能被访问。
* `direct`：托管容器是否只直连访问站点，用于每个请求都带有代理的服务，例如 FlareSolverr：服务器不为它提供代理选择，也不给其容器设置代理（§12.1）。
* `no_proxy_ipv4_only`：托管容器的 `NO_PROXY` 是否只列出 IPv4 网段，用于 HTTP 库处理不了 IPv6 网段的服务，例如遇到 `fc00::/7` 的 Python httpx；`::1` 这样的单个地址保留。
* `required`：插件是否离不开它。可选依赖在管理员选择之前保持 `unset`。

安装或升级插件时显示其依赖及镜像，管理员随插件一并批准；升级带来新的镜像 digest 时，插件启动时替换托管容器。

### 11.2 地址
* `HostService.ListContainers` 返回插件的依赖及其模式（`unset`、`managed`、`external`）、地址、生成的密钥（供插件以它们登录服务）与状态（`pulling`、`starting`、`ready`、`unhealthy`、`unavailable`），拉取时还有已下载的比例，或拉取是否在等待其他拉取。与 `HostService` 的其他方法一样，任何插件都可调用（§7）。
* 地址变化时，服务端用已保存的配置再次调用 `Configure`，因此插件在被配置时读取地址。
* 依赖未就绪时插件照常工作，并报告需要该依赖的操作的失败，如同面对一个无法访问的服务。

### 11.3 管理
* `PluginManagementService.GetContainerRuntime` 说明是否有可用的容器引擎，以及它是否为容器提供 NVIDIA GPU，客户端只在提供时才给出 GPU 选项，`ListPluginContainers` 列出插件的依赖及运行它们的命令，`SetPluginContainer` 把某个依赖设为托管并给出其文件夹与对等端口，或设为外部并给出地址。
* 客户端标明每个依赖是必需还是可选，在托管依赖运行前询问其文件夹；有引擎时提供托管；否则提供命令（`docker run` 与一个 Compose 服务），并预填它们对应的地址（[架构 §16.4](architecture.zh-CN.md#164-外部依赖)）。

## 12. 代理与 `plugins/solvers`

### 12.1 代理
服务端的代理（[架构 §17.1](architecture.zh-CN.md#171-代理)）通过配置交给插件：带 `"x-mavio-options": {"source": "proxies"}` 的字符串属性取代理的 ID，由 `ListPluginConfigOptions` 列出，选项名称为代理名称，描述为 `kind://host:port`，标签为其种类。系统代理（`system`，[架构 §17.1](architecture.zh-CN.md#171-代理)）排在最前，标签为 `system`，系统未设置代理时没有描述。`HostService.ListProxies` 按 ID 返回插件请求的代理（未指定时返回全部），含种类、主机、端口、用户名与密码，系统代理还带其直连的主机，未设置代理时种类为未指定；只有 schema 中带此类属性的插件才能调用。这些插件在代理变更或删除时会被再次配置，而使用已不存在的代理的请求会失败。`libs/plugin/proxy` 由代理构建 `http.Transport`，直连代理列表与插件列表中的主机，系统未设置代理时完全直连；`proxy.SystemID` 是系统代理的 ID，`proxy.Local` 判断本机与局域网的地址。WASM 插件的 HTTP 请求由宿主代为发出，经管理员为该插件选择的代理（`PluginManagementService.SetPluginProxy`，显示为 `Plugin.proxy`；默认系统代理），并直连本机与局域网；宿主的 `FetchClient` 以 `wasm.FetchingPlugin` 得知请求所属的插件。进程插件与托管的容器依赖以同样方式选择代理，其 HTTP 与 HTTPS 请求按环境中的 `HTTP_PROXY` 与 `HTTPS_PROXY` 经服务端的代理网关发出，直连时则完全不经网关（[架构 §17.1](architecture.zh-CN.md#171-代理)）。

### 12.2 `plugins/solvers`
以 FlareSolverr 提供 `CHALLENGE_SOLVER` 的第一方进程插件，FlareSolverr 声明为可选的容器依赖 `flaresolverr`（按摘要引用的镜像，端口 8191，`/health`，`direct`——只经每个请求的代理求解——`host_access`，以便经 `host.docker.internal` 访问宿主机回环接口上的代理）。其配置列出依次尝试的求解器，各带是否启用（其容器依赖设置后才能启用，由 `x-mavio-requires-container` 表示）、超时与 `disable_media`，以及插件的 `session_ttl_minutes` 与 `max_concurrent`。它为每个代理保持一个 FlareSolverr 会话，在 `session_ttl_minutes` 后轮换，闲置 10 分钟后销毁，每个会话同时只处理一个请求，并让同一主机与代理的并发请求共享一次解答（[架构 §17.3](architecture.zh-CN.md#173-pluginssolvers)）。

### 12.3 索引器与字幕提供者
`plugins/indexers` 的每个索引器有一个 `proxy`，取服务端的一个代理，默认为系统代理，为空则不用代理，本机与局域网的地址不经代理，与 Prowlarr 相同；代理已不存在的索引器会带着该错误被排除。`plugins/subtitles` 的所有提供者共用一个 `proxy`，默认为系统代理，并有直连的主机（`exclude`，默认 `localhost` 与 `127.0.0.1`）；代理已不存在时其配置失败。两者都以所用代理调用 `HostService.SolveChallenge` 解答质询，并按主机保留 cookie 与 user agent；没有求解插件时质询保持原样，索引器或提供者以被 Cloudflare 拦截而失败。

## 13. 开发插件

### 13.1 原地运行
`--plugin-dev`（`MAVIO_PLUGIN_DEV`，或 config.toml 中的 `plugin-dev`，其中的路径必须是绝对路径）列出插件项目，分隔方式与 `PATH` 相同，服务端在其原处运行它们：不打包、不复制、不检查版本。文件夹中有 `manifest.json` 却没有 `plugin`、`plugin.exe` 或 `plugin.wasm` 的项目从其 `dist/dev` 运行，插件的 Nx `dev` 目标把插件构建到这里；其他文件夹按原样运行。开发中的插件先于插件目录中的插件启动，插件目录中同 ID 的插件保持原样、不被启动；开发中的插件不能安装、升级或卸载（`FailedPrecondition`），`Plugin.dev_folder` 给出其文件夹，客户端据此将其显示为开发中。

### 13.2 重启
服务端每 500 ms 查看一次每个开发文件夹，变化在一次查看间保持不变后即重启插件，重新读取清单的 ID、配置与能力；无法启动的文件夹使插件处于失败状态，下次变化时再次启动。`PluginManagementService.RestartPlugin` 按管理员的要求重启任何未禁用的插件，包括失败的插件；启动失败时返回处于失败状态的插件及其错误。

### 13.3 构建
`pnpm nx run <plugin>:dev`（`plugindist -dev`，持续运行且从不缓存）为本平台把插件构建到临时文件夹，完成后整体替换 `dist/dev`，此后每当其源码变化时再次构建：项目自身的源码，以及它所依赖的仓库内模块与包的源码（Go 模块的相对 `replace`、Bun 插件的 `workspace:` 包、uv 工作区的成员）。构建失败时 `dist/dev` 保持原样。Python 插件的 `dist/dev` 包含其清单和一个运行 uv 工作区环境的启动脚本，构建时写入的构建时间使其源码的变化成为该文件夹的变化；Windows 没有 Python 启动脚本。`-once` 只构建一次。

### 13.4 日志
服务端的日志环形缓冲为插件写下的每条记录（其进程的 stderr 记为 info，stdout 记为 debug，以及 WASM 插件的日志）保存插件 ID；`ListLogsRequest.plugin_id` 只列出这些记录。Web UI 中插件的页面显示其最新记录，每三秒刷新一次；有插件处于开发中时，每两秒刷新一次插件列表。

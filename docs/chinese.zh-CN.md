# Mavio 的中文资源与元数据

> [English](chinese.md) | 简体中文

> Mavio 如何识别、获取和描述以中文发布的电影与剧集：中文写法的发布名、中文站点的副标题与发布组、用户为纠正识别而写的识别词、作为元数据来源的豆瓣与 Bangumi，以及随之引入的通用能力：整包中选择文件、按元数据选择媒体库。其中大部分移植自 MoviePilot，并把它作为上游跟踪（§9）。这项工作是[路线图](roadmap.zh-CN.md)的 P37 阶段。相关文档：[架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [插件](plugins.zh-CN.md) · [JAV](jav.zh-CN.md)

---

## 0. 概要

1. **解析中文写法的发布名**：由 `libs/release` 解析 `第二季`、`第05集`、`第05-08集`、`全36集`、`EP128` 与中文数字写的季和集，方括号里的片名，并把发布名中的中文名与英文名分开，作为互为别名的候选（§3）。
2. **读取中文站点的副标题**：站点给种子的副标题（`时光代理人 / Link Click III 第三季 | 第06集`）补上发布名缺少的中文名、季与集（§3.3）。
3. **识别中文站点的发布组**：依据移植自 MoviePilot 的发布组表；名称末尾的发布组优先于开头方括号里的片名（§3.4）。
4. **识别词**纠正解析出错的地方：屏蔽、替换、集数偏移，可全局生效，也可只属于某部电影或剧集，在每次解析发布名或文件名之前应用（§4）。文件夹和文件名中的显式 ID 直接确定作品，不经解析（§4.5）。
5. **整包中选择文件**：一个整季包只含部分想要的集时，抓取它但只下载这几集的文件（§5）。
6. **媒体库规则**按语言、国家、类型和年份，决定想要的电影或剧集加入哪个媒体库（§6）。
7. **豆瓣**通过 `plugins/scraper-douban`，借豆瓣安卓 App 所用的接口（与 MoviePilot 的访问方式相同）提供中文名、别名、简介、评分、发现列表与导入列表（§7）。**Bangumi** 通过 `plugins/scraper-bangumi`，借其公开 API 按季提供动画的中文名（§8）。
8. **保持 Mavio 自己的模型**：剧集按 TVDB 编号，借场景映射与 XEM 换算（架构 §13.2）；想要的项目、决策、档案与导入沿用 Radarr 和 Sonarr 的做法。移植自 MoviePilot 的部分服务于这个模型；不采用 MoviePilot 的订阅、规则组与整理链路。

---

## 1. 范围与术语

| 术语 | 含义 |
| :--- | :--- |
| 发布名 | 索引器给发布的标题，由 `libs/release` 解析 |
| 副标题 | 中文站点给种子的第二行文字，通常是中文名、季和集；即索引器 `Release` 的 `description` |
| 识别词 | 在解析之前改写发布名或文件名的规则 |
| 集数偏移 | 识别词对两个定位词之间集数的改动 |
| 显式 ID | 写在文件夹或文件名中的某个提供方 ID，用以确定作品 |
| 整包 | 含多集的发布：一整季、一段集数、多季 |
| 媒体库规则 | 决定想要的作品加入哪个媒体库的规则 |
| 条目 | 豆瓣或 Bangumi 上的一部作品；两者都把剧集的每一季作为单独条目 |

**范围内**：发布名或文件名为中文的电影与剧集，来自国内 PT 站、公开站点与字幕组；任何电影与剧集的中文名和元数据。**范围外**：豆瓣上的音乐与图书；JAV（[JAV](jav.zh-CN.md)）。

---

## 2. 借鉴的来源

MoviePilot（`github.com/jxxghp/MoviePilot`，GPL-3.0）围绕外部媒体服务器自动获取电影与剧集，面向中文站点构建。Mavio 从它移植以下部分（移植所依据的 commit 与跟踪的文件见 §9）：

| 来自 MoviePilot | 进入 Mavio |
| :--- | :--- |
| `MetaVideo` 与 `MetaAnime` 对中文名称的解析，`MetaBase.init_subtitle` 对副标题的解析 | `libs/release`（§3） |
| `ReleaseGroupsMatcher` 的站点发布组表 | `libs/release`（§3.4） |
| `WordsMatcher` 的自定义识别词，`calculate_episode_offset` | 识别词（§4） |
| `find_metainfo` 的显式 ID | 导入与扫描（§4.5） |
| `batch_download` 在整包中选择文件，及其 qBittorrent 与 Transmission 文件优先级 | `libs/acquire`、`plugins/download-clients`（§5） |
| `category.yaml` 的分类 | 媒体库规则（§6） |
| `DoubanApi` 的 Frodo 客户端、签名与匹配规则 | `plugins/scraper-douban`（§7） |
| `BangumiApi`、`projection/bangumi.py` | `plugins/scraper-bangumi`（§8） |
| `tests/fixtures/recognition`、`tests/domain/recognition` | golden（§9.3） |

---

## 3. 中文发布名（`libs/release`）

### 3.1 中文写法的季与集

在 Sonarr 和 Radarr 的表达式运行之前，由预替换（`seriesregex.go` 的 `rr`，对应 Sonarr 的 `PreSubstitutionRegex`）把中文编号改写成它们能读的形式：

| 写法 | 读作 |
| :--- | :--- |
| `第二季`、`第2季`、中文名旁的 `S2` | 第 2 季 |
| `第05集`、`第5话`、`第05話`、`EP05`、`E05` | 第 5 集 |
| `第05-08集`、`第5至8集`、`EP05-EP08` | 第 5 至 8 集 |
| 没有集数时的 `全36集`、`全集`、`36集全`、`完结`、`完結` | 整季 |
| `第一季至第三季`、`S01-S03` | 第 1 至 3 季 |
| 季与集中的中文数字（`十二`、`二十三`） | 阿拉伯数字 |
| `[片名][2023][4K]`、`【片名】` | 方括号中的片名与年份 |
| 字幕组之后的 `[第05集]`、`[05][1080p]` | 一集 |

### 3.2 两种语言的片名

同时带中文片名和拉丁字母片名的名称（`流浪地球2.The.Wandering.Earth.II.2023`、`庆余年 第二季 / Joy of Life S02`）把两者都作为候选给出，而不是拼成一个字符串：`ParsedMovieInfo.MovieTitles` 列出中文片名和拉丁字母片名，剧集则同样写入 `ParsedEpisodeInfo.SeriesTitleInfo.AllTitles`，`series.Parsing` 本来就会逐个尝试。中文片名是一段含 CJK 字符的名称，在文字种类切换处，或在 `/`、`|`、`·`、`_` 处与拉丁字母片名分开；拼音片名仍算拉丁字母片名。

匹配时 Mavio 这边的作品也要有中文名：电影的 `TranslatedTitles` 与剧集的名称包括它在 TMDB 上的 `zh-CN`、`zh-TW`、`zh-HK` 名称以及豆瓣别名（§7.3），按 Radarr 和 Sonarr 清理片名的方式清理，并把繁体字转为简体。

### 3.3 副标题

中文站点把中文名和编号写在种子的副标题里：`时光代理人 / Link Click III 第三季 | 第06集`。`libs/release` 按 MoviePilot 的 `init_subtitle` 解析副标题：季、集和整季按 §3.1 的写法读取，中文名取第一个 `/`、`|` 或编号之前的部分。它们只补发布名缺少的信息：带 `S03E06` 的名称保留自己的编号，副标题里的片名只是多一个候选。索引器已经给出副标题（`plugins/indexers` 的 `Release.description`），解析时与发布名一起传入。

### 3.4 发布组

国内 PT 站与字幕组的发布组移植自 MoviePilot 的表（`releasegroup.py`），按站点列出正则（`CHD(?:Bits|PAD|(?:|HK)TV|WEB|)`、`HDS(?:ky|TV|Pad|WEB|)`、`MTeam(?:TV|)`、`HHWEB` 等），管理员也可在获取设置中添加正则。名称末尾的发布组（`-HHWEB`）或表中能匹配的发布组，优先于第一个方括号；中文站点的第一个方括号常常是片名（`[庆余年 第二季]`）。第一个方括号里的字幕组（`[喵萌奶茶屋&LoliHouse]`）仍是发布组。

### 3.5 媒体库中的文件名

`shows` 媒体库扫描时，通过 `libs/naming` 的集数表达式读取文件名和文件夹名中 §3.1 的编号（`庆余年 第二季 第05集.mkv`、名为 `第二季` 的季文件夹），中文命名的文件无需改名即可识别。

---

## 4. 识别词

### 4.1 种类

一条识别词就是 MoviePilot 语法的一行，国内用户已经习惯这种写法：

| 种类 | 语法 | 示例 |
| :--- | :--- | :--- |
| 屏蔽 | `<正则>` | `国语中字` |
| 替换 | `<正则> => <替换>` | `凡人修仙传 => A Mortal's Journey` |
| 偏移 | `<前定位词> <> <后定位词> >> <表达式>` | `第 <> 集 >> EP-46` |
| 替换并偏移 | `<正则> => <替换> && <前定位词> <> <后定位词> >> <表达式>` | `庆余年 第二季 => Joy of Life S02 && E <> \s >> EP-46` |

正则由 `dlclark/regexp2` 执行，匹配超时 100 毫秒；替换可引用分组。偏移改写 `前定位词` 与 `后定位词` 之间的数字（阿拉伯数字或中文数字）；表达式用 `EP` 代表集数，只允许整数和 `+`、`-`、`*`、`/`（`EP-46`、`EP+12`、`2*EP-1`），由只认这套语法的解析器求值。替换并偏移只在替换命中时才偏移。以 `#` 开头的行是注释。

### 4.2 范围与顺序

识别词要么是全局的，按管理员给的顺序；要么属于某部想要的电影或剧集，排在全局识别词之后。属于某部作品的识别词，在已知发布或文件与它相关时应用（为它搜索、导入它的下载、手动导入时选了它）；RSS 同步时则对每个发布都试一遍，只有改写后的发布匹配到它所属的作品时才保留改写。每次解析都记下应用了哪些识别词，在决策与历史中展示。

### 4.3 应用位置

每一次解析发布名或下载文件名的地方：决策（`libs/acquire/moviedecide.go`、`libs/acquire/series/decide.go`）、查找剧集（`series.Parsing`）、导入（`apps/server/internal/acquisition` 中的 `import.go`、`episodeimport.go`、`manualimport.go`），以及 `ReleaseService` 的发布名解析。媒体库扫描通过 `libs/naming` 读取文件名，不应用识别词。

### 4.4 领域模型与 API

一条 `TitleRule` 有 `ID`、`Line`（原文）、解析得到的 `Kind`、`Enabled`、`Position`、可选的 `ItemID`（所属的电影或剧集）和 `Comment`；无法解析的行为 `ErrInvalid`。`TitleRuleService` 负责列出、创建、更新、重新排序和删除识别词；`TestTitleRules` 接收一个发布名、可选的副标题和作品，返回改写后的名称、应用的识别词，以及 `libs/release` 的解析结果（与 `ReleaseService` 的解析结果形式相同）。Web 界面有一个全局识别词页面并带这项测试，想要的电影或剧集的设置里也有一个识别词区块。

### 4.5 显式 ID

文件夹或文件名中带有提供方 ID 时，就是该 ID 指向的作品，不再解析片名：`{tmdb-123}`、`[tmdbid-123]`、`[tmdbid=123]`、`(tmdbid=123)`、`{tvdb-123}`、`[tvdbid=123]`、`{imdb-tt123}`、`[doubanid=123]`、`[bangumiid=123]`，以及 MoviePilot 的写法 `{[tmdbid=123;type=tv;s=2;e=1-10]}`，其中 `s` 和 `e` 给出其下文件的季与集。手动导入电影时，若文件名、其文件夹名或下载名带有某部想要的电影的 TMDB、IMDb 或豆瓣 ID，就不论名称中的年份直接取这部电影，先于片名匹配；`type=tv` 的 ID 不确定电影。剧集下载中的文件按自身名称中的 `s` 与 `e` 编号，没有时按其文件夹名中的：只有季时，设为文件名所给各集的季；季与集都有时，为名称中没有集号的文件编号；季的范围不编号。显式 ID 在解析名称前被去掉。媒体库扫描仍读取文件夹名中 Jellyfin 的写法，也读取 `doubanid` 与 `bangumiid`。

---

## 5. 整包中选择文件

一个整包只含剧集想要的部分集时，抓取它但只下载这些集的文件，而不是拒绝它或整包下载：

1. **文件**：种子的文件列表从种子文件中读取（抓取时本来就会从索引器取得种子文件，见 `apps/server/internal/acquisition/grab.go` 的 `releaseFile`），由 `libs/acquire` 中的 bencode 读取器完成；每个视频文件按 §3（含识别词）解析并对应到集。没有种子文件的磁力链接不做选择。
2. **决策**：获取设置 `SelectPackFiles` 打开且下载客户端支持选择文件时，覆盖至少一集想要的集的整包，可以通过那些因含不想要的集而拒绝整包的规格；它作为所覆盖那些集的发布参与排序，覆盖得越多越靠前。升级时只选这个整包能提升质量的那几集。
3. **下载**：`AddDownloadRequest` 列出要下载的文件（`selected_files`，按种子中的序号）；客户端声明 `supports_file_selection`。qBittorrent 以停止状态添加种子，把其余文件的优先级设为 0 后开始；Transmission 添加时带 `files-unwanted`；Deluge 带 `file_priorities`。
4. **导入**：下载对应的集就是选中的集；未选中的文件不导入，也不阻碍导入。

---

## 6. 媒体库规则

一条 `LibraryRule` 决定获批请求或管理员添加的电影或剧集进入哪个媒体库：适用于电影或剧集，条件有原始语言、出品国家（ISO 3166-1 alpha-2）、类型（TMDB 类型的类型键，如 `tmdb:16`）和年份范围，每项是一组可用 `!` 取反的值，全部满足才算命中；命中后给出 `LibraryID`，以及可选的质量档案。规则按顺序尝试，第一个命中的生效；都不命中时使用请求设置中的媒体库与档案，动画剧集使用动画的设置。档案已被删除的规则使用请求设置中的档案。`LibraryRuleService` 保存这些规则，其 `MatchLibraryRule` 查询作品并返回其去向，Web 界面在手动添加作品时以此作为默认媒体库。导入列表沿用各自指定的媒体库。媒体库规则只决定作品加入时的去向，不移动已在媒体库中的作品。

`ListLibraryRules` 以预设形式给出 MoviePilot `category.yaml` 的默认分类，管理员为其指定媒体库后即可建成规则：动画电影、华语电影与其他电影；国漫（中国大陆、台湾、香港）、日番、纪录片、儿童、综艺、国产剧、欧美剧、日韩剧与其他剧集。

---

## 7. 豆瓣（`plugins/scraper-douban`）

### 7.1 访问方式

豆瓣没有公开 API。插件像 MoviePilot 的 `DoubanApi`（`app/modules/douban/apiv2.py`）一样，调用豆瓣安卓 App（Frodo）所用的 API：

- **请求**发往 `https://frodo.douban.com/api/v2`，查询参数为 `apiKey`、`os_rom=android`、`_ts`（`yyyyMMdd` 格式的日期）和 `_sig`；`_sig` 是以 App 的 secret 为密钥、对 `<方法>&<URL 编码的路径>&<_ts>` 计算的 HMAC-SHA1，再做 Base64。User-Agent 是某个安卓 App 版本的，每次请求从 MoviePilot 列出的几个中挑选。
- **按 IMDb 查询**：以表单提交 `apikey` 到 `https://api.douban.com/v2/movie/imdb/<IMDb ID>`，User-Agent 用桌面浏览器的。
- **App 的 key 与 secret** 是插件中的常量，随出处一起移植；豆瓣更换它们时，插件从目录升级，无需发布服务器。
- **限流**：请求过于频繁时豆瓣会返回 `subject_ip_rate_limit` 或 `search_access_rate_limit`；插件随即以指数退避冷却，条目缓存一天，搜索缓存一小时。每个请求都可以走服务器的某个代理（架构 §17）。
- **权限**：插件的 HTTP 主机为 `frodo.douban.com`、`api.douban.com` 以及豆瓣的图片主机（`*.doubanio.com`）。
- **图片**：豆瓣的图片主机拒绝不带豆瓣来源页的请求；服务器的图片抓取对 `doubanio.com` 及其子域名发送 `Referer: https://movie.douban.com/`。

### 7.2 能力

| 能力 | 提供的内容 |
| :--- | :--- |
| `METADATA_PROVIDER` | 电影、剧集与季：中文名、原名、别名、简介、类型、国家、年份、演职员、海报；外部 ID `douban` 与 `imdb` |
| `RATINGS_PROVIDER` | 豆瓣评分与评分人数，作为评分来源 `RATING_SOURCE_DOUBAN`（0–10），先按 IMDb ID 查询，再按片名与年份 |
| `DISCOVERY_PROVIDER` | 豆瓣的片单作为发现目录：正在上映、即将上映、热门电影、Top 250、热门剧集，以及国产剧、美剧、日剧、韩剧、动画、综艺和每周口碑榜 |
| `LIST_PROVIDER` | 同样的片单作为导入列表 |

豆瓣把剧集的每一季作为单独条目：剧集条目带第一季的条目 ID，每个季条目带自己的（季上的 `douban`；虚拟季在创建时刷新，同样带上），按剧集片名（服务器在查询季时以 `Lookup.series_name` 提供）加 `第N季` 与该季的年份查找。

豆瓣的片单和列表不给 TMDB ID。导入列表或发现目录中没有 TMDB ID 的条目，通过服务器上其他元数据提供者的 Search 在 TMDB 上查找：按名称、年份（相差一年以内），以及豆瓣给出时的 IMDb ID；哪里都找不到的条目被略过。豆瓣很少给 IMDb ID，所以通常按名称与年份匹配。

### 7.3 匹配

在豆瓣上查找一部作品时，先用 IMDb ID，再用中文名、原名和英文名加年份搜索，规则同 MoviePilot 的 `match_doubaninfo`；豆瓣的搜索结果不含英文名，因此按英文名搜索时读取前三个候选的详情：只有当条目的类型（电影或剧集）与作品一致、条目名按发布名同样的方式解析后与搜索名相同、季与要找的季一致（整部剧集按第 1 季）、年份与作品或该季的年份一致时，才接受该条目。接受的条目的别名会加入作品的别名，用于匹配发布（§3.2）。

### 7.4 发布上的豆瓣 ID

国内 PT 站会给出发布的豆瓣 ID，`plugins/indexers` 已经能读取（`doubanid`）。发布的豆瓣 ID 等于某部想要的电影、剧集或季的 `douban` ID 时，就按这个 ID 匹配（如同按 IMDb 或 TVDB ID 匹配），在解析发布名之前完成；剧集按剧集及其各季的豆瓣 ID 查找。按名称匹配并被抓取的发布若带有作品尚无的豆瓣 ID，就保留这个 ID：记到电影上，或在抓取的各集都属于同一季时记到该季上。

---

## 8. Bangumi（`plugins/scraper-bangumi`）

Bangumi（`bgm.tv`）有公开 API（`https://api.bgm.tv/v0`），请求时带 Mavio 的 User-Agent，管理员设置了访问令牌（插件设置 `access_token`）时一并带上。与 AniDB 和 AniList 一样，动画的每一季是一个条目。插件为动画剧集及其各季提供 `METADATA_PROVIDER`：中文名（`name_cn`）、原名、信息框中的别名、简介、首播日期和海报，外部 ID `bangumi` 只记在季上；按该季的日文或中文名与年份匹配，规则同 MoviePilot 的 `_match_by_meta`。只以序号命名的季（`Season 2`）按剧集名 `Lookup.series_name` 搜索，再按季序号与年份选出该季的条目。不采用它的集数：季的单集来自集列表提供者（领域模型 §4.8），按 TVDB 或 TMDB 编号，Bangumi 按分季播出（cour）的划分未必与之一致。别名成为匹配发布用的候选片名，因为字幕组正是按 Bangumi 的中文名命名发布的。

---

## 9. 上游：MoviePilot

### 9.1 登记的上游 commit

MoviePilot 记在 `tools/testport/upstreams.toml` 中，包括跟踪的分支、移植所依据的 commit 和移植来源的路径：

| 上游 | 仓库 | 分支 | 移植所依据的 commit | 用途 |
| :--- | :--- | :--- | :--- | :--- |
| MoviePilot | `github.com/jxxghp/MoviePilot` | `v3` | `39e6617a975078f17c1ab649cc6afdd6235f9e72`（v3.3.0，2026-12-03） | 中文发布名、发布组、识别词、显式 ID、整包中选择文件、媒体库规则、豆瓣 Frodo API、Bangumi；测试作为 golden |

每个移植的文件在开头用带 commit 的 GitHub 永久链接注明出处：`// Ported from https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/domain/meta/words.py (WordsMatcher, calculate_episode_offset)`。

### 9.2 跟踪的内容

| MoviePilot | Mavio |
| :--- | :--- |
| `app/domain/meta/metavideo.py`、`metaanime.py`、`metabase.py` | `libs/release`（§3.1–§3.3） |
| `app/domain/meta/releasegroup.py`、`customization.py`、`streamingplatform.py` | `libs/release`（§3.4） |
| `app/domain/meta/words.py`、`app/domain/metainfo.py` | 识别词与显式 ID（§4） |
| `app/application/torrent/download.py`、`app/chain/download/batch.py`、`selection.py` | `libs/acquire`（§5） |
| `app/modules/qbittorrent/__init__.py`、`app/modules/transmission/__init__.py` | `plugins/download-clients`（§5） |
| `config/category.yaml`、`app/domain/classification/` | 媒体库规则（§6） |
| `app/modules/douban/`、`app/domain/projection/douban.py` | `plugins/scraper-douban`（§7） |
| `app/modules/bangumi/`、`app/domain/projection/bangumi.py` | `plugins/scraper-bangumi`（§8） |
| `tests/fixtures/recognition/`、`tests/domain/recognition/` | golden（§9.3） |

### 9.3 golden

MoviePilot 的用例写在 Python 的夹具和测试里（`tests/fixtures/recognition/titles.py`、`releasegroups.py`、`bluray.py`；`test_metainfo.py`、`test_metainfo_custom_words.py`、`test_release_group.py`），因此以 MoviePilot 为参照实现，做法与 JAV 以 Peach 为参照相同（[JAV §16.2](jav.zh-CN.md#162-测试移植在上游-commit-上跑出-golden)）：

1. `tools/testport/moviepilot/export.py` 在 MoviePilot 的环境中、对处于登记 commit 的检出运行，检出在其他 commit 时拒绝运行。
2. 它收集这些夹具和测试中的标题、副标题、路径和识别词，关闭 Rust 加速，用 MoviePilot 的 `MetaInfo`、`MetaInfoPath`、`WordsMatcher` 和 `ReleaseGroupsMatcher` 计算结果，写成 JSONL 行 `{id, fn, input, output, origin}`，`origin` 是指向该用例的 GitHub 永久链接。
3. 按用途放入 `libs/release/testdata/chinese/{names,descriptions,groups,rules,ids}/`；golden 从不手工编辑。
4. Go 测试以表驱动方式读取它们，比较两种模型都有的部分：类型、中文名与拉丁字母名、年份、季、集、发布组、ID 和改写后的名称。Mavio 不打算一致的用例按 ID 跳过并写明原因。

豆瓣与 Bangumi 的解析器用插件录制的响应测试（`plugins/scraper-douban/testdata/replay/`、`plugins/scraper-bangumi/testdata/replay/`），每个响应附带它所应答的请求。设置 `MAVIO_DOUBAN_LIVE` 时，scraper-douban 的在线测试向豆瓣重放每个录制的请求，检查其应答仍带有录制响应里的字段，并像插件一样在豆瓣匹配标题；`MAVIO_DOUBAN_LIVE_DIR` 指定保存应答的目录。它们访问豆瓣，不属于 CI。

### 9.4 跟踪变化

```bash
# 在仓库根目录；也可用 $MAVIO_MOVIEPILOT 指定检出
mise exec -- python tools/testport/upstreams.py changes moviepilot --checkout ~/src/MoviePilot --fetch --stat
```

列出 `v3` 分支上自登记 commit 以来、触及 §9.2 路径的 commit。在 MoviePilot 每次发布时，以及开始 §9.2 中任何部分的工作之前：阅读这些 commit；与 Mavio 相关时，修改 `upstreams.toml` 中的 commit，重新导出 golden，阅读其差异，再移植这项变化，新 commit、golden 与代码放在同一次提交中。跟踪的路径有变化时，`upstreams.toml` 与 §9.2 一起修改。

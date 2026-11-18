# Mavio 的 JAV

> [English](jav.md) | 简体中文

> JAV 是与电影、剧集并列的一种媒体类型：日本有码、素人、无码、FC2 与韩国 MIB 作品，以番号为身份。规则与流程在服务端，只有安装了为 JAV 提供元数据的插件（`plugins/scraper-jav`）后才出现；成人内容默认对所有用户隔离。为它新增的媒体类型描述、Studio 与类别实体、人物扩展、导入列表与关注、元数据复核与字段策略、版本属性都是通用能力，电影与剧集同样使用。相关文档：[架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [插件](plugins.zh-CN.md) · [账户](accounts.zh-CN.md) · [客户端](clients.zh-CN.md) · [路线图](roadmap.zh-CN.md)

---

## 0. 概要

1. **`jav` 是与 `movies`、`shows` 并列的一种库类型**，条目类型也叫 `jav`（一部作品）。代码在主仓库，但**只有安装并启用了为 `MEDIA_KIND_JAV` 提供元数据的插件（`scraper-jav`）后才出现**（下文称"JAV 能力"）：库类型、页面、API、客户端入口都按这个条件开关。类型自身的特性集中写在一张媒体类型描述表里（§3.8），服务端其余部分不判断 `kind == jav`。
2. **番号是作品的身份**，相当于电影的 TMDB ID。番号规则集中在纯函数库 `libs/jav`，移植 Peach 的规则和测试。
3. **通用能力**，在 JAV 之前或同时落地：
   - 通用 **`Studio` 实体**：电影的制作公司、剧集的电视网、JAV 的制作商与レーベル，带层级、别名、外部 ID 和 Logo。JAV 的系列用电影已有的合集表示（§3.6）。
   - **人物扩展**：别名、性别、消歧说明、合并重定向。
   - **导入列表与关注**：定期把外部列表中的作品加入想要清单；"关注"就是绑定某个人物或 Studio 的导入列表。
   - **元数据复核与字段策略**：保存字段的来源证据和候选值，提供逐字段复核界面；每个 provider 对每类字段可设覆盖、只填空或忽略。
   - **类别实体**：类别有规范键、各语言名称、别名与层级，保存在服务端。
   - **媒体类型描述**：每种库类型的身份方案、成人属性、所需插件等写在一张表里。
4. **元数据由聚合插件 `scraper-jav` 提供**：按体系选择来源链，跨站结算字段，冷却和缓存都在插件内部。
5. **获取复用同一个引擎**：新增 `acquire/jav` 包，与 `movie`、`series` 并列，按番号匹配。版本偏好（中字、无码）用通用的版本属性和自定义格式表达。
6. **成人内容隔离**：
   - JAV 库一律是成人库，作品一律强制为成人分级。
   - 用户访问记录有 `AllowAdult` 开关，默认关闭。
   - 跨库的地方（Home、全局搜索、助手、DLNA、共享、通知）一律排除成人内容。
   - AI 只使用管理员为成人内容专门指定的模型；没有指定，就不把成人内容发给任何模型。
7. **范围**：日本有码、素人、无码、FC2，以及韩国 MIB。没有番号的文件（欧美、国产等）不是 JAV，`jav` 库不刮削它们。

---

## 1. 范围与术语

| 术语 | 含义 |
| :--- | :--- |
| 番号（code） | 发行方给作品的编号：`SSIS-001`、`300MIUM-1239`、`FC2-PPV-1234567`、`092415_001`、`HEYZO-1380`、`n1234` |
| 规范键（code key） | 番号归一化后的比较键，用于去重和匹配 |
| 体系（system） | 番号属于哪个发行体系，决定向哪些来源查询：`censored`（有码）、`amateur`（素人）、`uncensored`（无码）、`fc2`、`mib`、`unsure`（形似番号，但证据不足） |
| 作品 | 一个番号对应的一部发行物，即一个 `jav` 条目 |
| 版本 | 同一作品的不同文件：分辨率不同、带中文硬字幕、无码流出或破解、修复版等，对应一个 `MediaSource` |
| 分段 | 同一版本被切成的多个文件（CD1/CD2、A/B），对应 `MediaSource.Parts` |
| 制作商 / レーベル | `Studio` 的两种 JAV 类别，原文分别是 メーカー / レーベル |
| 系列 | 同一企划下连续发行的一批作品，原文 シリーズ；用合集（collection）表示 |
| 女优 | 出演者，即 `Person` |

**没有番号的内容不在范围内**：欧美的场景制作品、国产作品、里番、写真。`jav` 库扫描时直接忽略认不出番号的文件：不建条目、不显示、不刮削，扫描结果里只记一个"已忽略的文件数"，供排查。文件名读错了，就改文件名，下一次扫描自然收录。Peach 用来拦截国产标记、欧美片站写法的规则仍然要移植，目的只有一个：防止把这类文件名误读成番号。

---

## 2. 为什么是独立类型，以及参考了谁

| 维度 | 电影 | JAV |
| :--- | :--- | :--- |
| 身份 | TMDB ID | 番号 |
| 文件归组 | 一个文件夹对应一部电影 | 同一番号的文件可能散在各处，按番号归组 |
| 元数据 | TMDB 一家权威 | 十几个站点，按体系路由，跨站结算 |
| 组织维度 | 导演、类型、合集 | 女优、制作商、レーベル、系列、类别 |
| 人物 | 身份稳定 | 频繁改名、同名不同人、需要隐藏男优 |
| 获取 | 按 TMDB ID 搜索，用标题匹配 | 按番号做文本搜索，标题里的番号写法五花八门 |
| 可见性 | 普通内容 | 成人内容，默认隔离 |

参考的三个项目，它们的上游 commit 统一登记在 §16：

- **Peach**：番号规则、版本与分段的归并、各体系的来源链、字段结算、女优身份与头像、Feed、冷却。是主要的移植来源。
- **Whisparr-Eros**：成人内容与电影共用一套获取引擎；把演员、厂牌做成可以监控的实体（本设计用导入列表实现）；After Date 过滤；排除列表。它的主键是 StashDB ID，JAV 在它那里只是解析器里的几条正则，这一点不照搬。
- **stash**：
  - Studio 的父子层级。
  - 类别带别名，并可以挂在多个父类别下（类别图）。
  - 刮削时按来源逐字段设定"忽略 / 合并 / 覆盖"策略（`identify`）。
  - 逐字段的新旧值对比复核对话框（`ScrapeDialog`）。
  - 合并时把源实体的名字变成目标实体的别名。
  - 匹配实体的顺序：外部 ID → 名字 → 别名，只认唯一命中。

---

## 3. 通用能力（不只为 JAV）

### 3.1 Studio 实体

把现在 `Item.Studios` 里的字符串换成实体引用。

| 字段 | 说明 |
| :--- | :--- |
| `ID`、`Kind`（`StudioKind`：`studio`、`network`、`maker`、`label`）、`Name`、`OriginalName`、`SortName` | |
| `Aliases` | 名字、来源和语言；合并时，被合并一方的名字成为目标的别名 |
| `ParentID` | 层级：レーベル → 制作商，子公司 → 母公司。允许多层，不允许成环 |
| `ExternalIDs` | `tmdb_company`、`tmdb_network`、`dmm_maker`、`dmm_label`、`javdb_maker` 等 |
| `Website`、`Images`（`logo`、`primary`）、`Overview` | |
| `MergedInto` | 合并后留下的单跳重定向 |

- `Item.StudioIDs` 是作品的制作公司（有序）。JAV 作品的制作商和レーベル都放在这个列表里，按 Kind 区分。
- 匹配顺序：外部 ID → 规范名 → 唯一别名。多个候选时不猜，留给复核（§3.4）。
- 电影也受益：有 Studio 页面（Logo、作品、子公司），也可以关注 Studio（§3.3）。

### 3.2 人物扩展

- `Aliases []PersonAlias{Name, Kind（旧艺名 / 读音 / 罗马字 / 译名）, Language, Source}`。
- `Gender`：`female`、`male`、`other` 或空。JAV 页面默认隐藏男优；刮削规则可以只收某些性别（借鉴 stash 的 `performerGenders`）。
- `Disambiguation`：区分同名不同人（借鉴 stash）。
- `Profile`：可选的结构化资料，有读音、身高、三围与罩杯、血型、出生地、出道年、引退年、所属事务所等。只在相关类型的人物页显示。
- `MergedInto`：合并时把别名、外部 ID、出演记录、关注和图片都搬到目标人物，留下单跳重定向。
- `ExternalIDs` 允许同一个 provider 有多个 ID（女优改名后，JavDB 上常有两页）。
- 匹配顺序：外部 ID → 规范名 → 唯一别名。只有一个字的名字不参与名字匹配（Peach 的 `is_short_single_name`，stash 的 `skipSingleNamePerformers`）。

### 3.3 导入列表与关注

借鉴 Radarr/Sonarr 的导入列表，做成一套机制。

**`ImportList`**：

| 字段 | 说明 |
| :--- | :--- |
| `Kind` | `movie`、`series`、`jav` |
| `Source` | 结构化的来源：`Plugin`（插件 ID）、`List`（列表种类）、`Params`（按插件 `ListSources` 给出的 schema 校验）。例如 TMDB 插件的 `person{id=525}`、`company{id=41077}`，Trakt 插件的 `watchlist{user=…}`，`scraper-jav` 的 `person{dmm_actress=…}`、`studio{dmm_maker=…}`、`ranking{term=weekly}`。插件不可用时列表暂停并显示原因，参数不再合法时报错，不静默跳过 |
| `Subject` | 可选，绑定的 `PersonID`、`StudioID` 或合集 ID。有这个字段的列表就是"关注"。参数由服务端在每次同步时从 Subject 的外部 ID 生成，所以人物合并（`MergedInto`）或补上新 ID 后，关注自动跟随 |
| `LibraryID`、`QualityProfileID`、`Tags` | 加进来的作品放到哪个库、用哪个质量配置、打哪些标签 |
| `Monitor` | `none`：作为未监控的虚拟条目列出，只记录不获取；`wanted`：监控，并按 `SearchOnAdd` 决定是否立即搜索 |
| `MinimumAvailability` | 什么时候算可以获取：`announced`（预售即可）或 `released`（发售后） |
| `After` | 只要这个日期之后发售或上映的作品；关注时默认填关注当天 |
| `Filters` | 由列表来源声明的过滤项。JAV 有：排除多人合集、排除剪辑精选、排除 VR、排除单人合集 |
| `Interval` | 同步间隔，默认 6 小时；每个列表分散相位 |
| `OnRemoved` | 作品从列表里消失时：`keep` 保留，或 `unmonitor` 取消监控；不提供删除 |

**同步**（任务 `lists.sync`）：
1. 向插件的 `ListProviderService.FetchList` 分页拉取。每项给出身份（TMDB ID、TVDB ID 或番号）和基本资料（标题、日期、封面、出演）。
2. 跳过已经在库里、已经想要或在阻止名单里的作品。
3. 其余的建成**虚拟条目**，带上 `Wanted`（记录 `AddedBy` 为这个列表），初始元数据直接用列表给的基本资料。完整刮削推迟到它被监控、被打开或文件到达时。这样，关注一位有两千部作品的女优，也不会触发两千次刮削。
4. 记录每个列表最后一次看到的条目，供 `OnRemoved` 判断，也用于在界面上显示"新出现"。

**关注**是界面上的说法：在人物页或 Studio 页点"关注"，就创建一个绑定它的导入列表。这对电影同样有效，比如关注诺兰或 A24。"关注中的新作"页面就是一个查询：由带 `Subject` 的列表加入、并且是最近加入的条目。

**阻止名单**：Seerr 的 `BlockedTitle`（禁止被请求）和 Radarr 的导入排除（禁止被列表自动加入）合并成一个概念，键为 `(Kind, Provider, ExternalID)`，与该类型的身份方案（§3.8）一致：电影是 `tmdb`，剧集是 `tvdb`，JAV 是番号规范键（provider `code`）。被阻止的作品既不能被请求，也不会被列表加入。在列表页点"不要这部"，就是写入阻止名单。

**发现**和电影一样保持实时：每次向插件查询，只做短时缓存，不落库。需要长期跟踪的东西用导入列表。

### 3.4 元数据复核

通用机制，JAV 先用。电影的 TMDB 冲突很少，以后需要时可以直接复用。

- **`FieldProvenance`**：保存在条目上，记录每个字段当前值的来源（`provider:<plugin>/<source>`、`nfo`、`user`）、是否由两个独立来源印证、写入时间。
- **`MetadataCandidate`**：`ItemID`、`Field`、`Value`、`Sources`、`Status`（`pending`、`accepted`、`rejected`）、`Reason`（例如"来源冲突""只有一家给出""身份不唯一"）。
- **结算规则由插件给出**，服务端只管两件事：
  - 写入受保护字段：用户设定或复核采用过的字段（`user:`、`review:`），自动流程永远不覆盖。
  - `FieldProvenance` 取代现有的 `LockedFields`：锁定就是来源为 `user` 的字段组，不再有两套机制。粒度沿用 `MetadataField` 的字段组，迁移时把已锁定的字段组写成 `user` 来源。
  - 候选值进入复核队列。
- **字段策略**（借鉴 stash 的 `identify`）：库的 `ProviderOrder` 为每个元数据 provider 增加按字段组的策略：`overwrite`（覆盖，默认）、`fill`（只填空字段）、`ignore`（不采用）。刷新按顺序询问 provider，按策略合并，并照常尊重受保护字段。这样第三方插件可以为电影或 JAV 补充字段（例如只补头像或只补中文标题），而不会覆盖 `scraper-jav` 已结算的结果；`scraper-jav` 内部的跨站结算不受影响。
- **复核界面**参考 stash 的 `ScrapeDialog`：
  - 每个字段一行，左边是当前值，右边是候选值，旁边列出来源和印证情况，逐字段选择。
  - 关联对象（人物、Studio、类别）可以选择"链接到已有"或"新建"。
  - 支持按字段批量处理，例如一次性采用所有"两家一致"的标题。
- **规则**：
  - 清空字段、解除保护、恢复为来源值是三个不同的操作。
  - 恢复必须有可追溯的来源值。
  - 采用候选值不会删除来源证据。
  - 落败的值保存在 `MetadataCandidate` 里，可以追溯。

### 3.5 版本属性

`MediaSource` 增加通用的 `Variant`：

| 字段 | 说明 |
| :--- | :--- |
| `Edition` | 自由文本：导演剪辑版、加长版……（电影已有的解析结果放在这里） |
| `HardSubLanguage` | 硬字幕语言（`zh-Hans`）。JAV 的 `-C` 写在这里，韩国硬字幕的电影也一样 |
| `Flags` | 一组标记，取自 `libs/core` 中登记的词表：`uncensored`（无码片商的作品）、`uncensored_leak`（流出）、`uncensored_crack`（破解 / AI 去码）、`restored`（修复）、`upscaled`（超分）、`remastered`、`imax`、`3d`、`vr` 等 |

标记是词表而不是一列一个枚举：新增一种版本特征只需登记一个标记和它的解析规则，不改存储结构，也不改契约。每个标记有稳定的键与各语言名称；不认识的标记（来自较新的插件）原样保存并显示键。

自定义格式新增规格种类 `variant`，可以匹配上面任意一项。用户用分数表达偏好，比如"优先中字""优先流出""拒绝 AI 去码"。

### 3.6 合集：电影的系列与 JAV 的系列

JAV 的系列（シリーズ）和电影的系列（如"哈利·波特"）是同一个概念：一组相关作品。两者都用 Mavio 已有的合集表示。

- **归入合集**：插件在元数据里给出合集名和合集 ID（电影是 `tmdb_collection`，JAV 是 `dmm_series`、`javdb_series` 等）。库开启 `AutoCollections` 时，刷新按 ID（没有 ID 时按名字）把作品放进对应的合集，合集不存在就创建。JAV 库默认开启。
- **合集页**：显示合集里的作品；JAV 合集额外显示作品的制作商与レーベル（取自成员作品，合集本身没有父级）。
- **关注**：在合集页点"关注"，就是创建一个来源为该合集的导入列表（`scraper-tmdb/collection?id=…`、`scraper-jav/series?dmm_series=…`），与关注人物、Studio 是同一个机制。
- **成人合集**：合集位于共享的 `collections` 库，所以要纳入隔离规则（§10）。合集增加派生属性 `Adult`：由成人库的 `AutoCollections` 创建的合集，以及成员全部来自成人库的合集，都是成人合集。成人合集遵守和 JAV 条目一样的规则：强制成人分级、没有 JAV 能力时隐藏、没有 `AllowAdult` 的用户看不到。用户手工建的混合合集里，JAV 条目对没有权限的人照常被过滤，合集本身仍可见。

### 3.7 类别实体

现在的 `Item.Genres` 是字符串，名称跟着刮削语言走，P32 也还没有类别名的多语言。改成实体引用：

| 字段 | 说明 |
| :--- | :--- |
| `Key` | 稳定的规范键，如 `tmdb:878`、`jav:creampie`；条目的 `GenreKeys` 引用它 |
| `Names` | 各语言的显示名称 |
| `Aliases` | 原词与别名：刮削得到的原词按别名匹配到规范键 |
| `ParentKeys` | 可以挂在多个父类别下（类别图，借鉴 stash 的标签） |
| `MediaKinds` | 适用的类型，筛选时只列出相关类别 |
| `Content` | 是否是内容类别；非内容词（4K、単体作品、セール）登记为非内容，刮削时丢弃 |

- **词表来自插件，保存在服务端**：插件在元数据里引用规范键，并通过 `GenreDefinitions` 提供词表（名称、别名、层级）。服务端保存一份，插件停用后显示照常；升级插件时按键合并词表，管理员改过的名称和别名不被覆盖。
- **没有映射的原词**进入复核队列（§3.4），管理员把它归到已有类别或新建类别，决定保存为该类别的别名。
- 电影与剧集同样受益：TMDB 的类别按 ID 成为规范键，各语言名称由 TMDB 给出，补上 P32 尚缺的类别名多语言。

### 3.8 媒体类型描述

每种库类型的特性集中写在 `libs/core` 的一张表（`KindSpec`）里。服务端、扫描、获取和隔离规则都查这张表，不在各处判断具体类型：

| 字段 | 说明 | `movies` | `jav` |
| :--- | :--- | :--- | :--- |
| `ItemKinds` | 库里的条目类型 | `movie` | `jav` |
| `Identity` | 身份方案：哪个外部 ID 或派生键是条目的身份；归组、匹配、阻止名单、导入列表去重都用它 | `tmdb` | `code`（番号规范键） |
| `Adult` | 是否是成人库（§10） | 否 | 是（固定） |
| `RequiresProvider` | 库类型出现所需的元数据 provider 媒体类型；为空表示总是可用 | 空 | `MEDIA_KIND_JAV` |
| `Acquire` | 获取引擎中的包 | `movie` | `jav` |
| `AutoCollections` | 自动合集的默认值 | 关 | 开 |

以后新增一种类型，只需在表里加一行，再提供解析器、获取包和插件；隔离、开关、阻止名单与导入列表自动适用。

---

## 4. JAV 领域模型（`libs/core`）

### 4.1 枚举

| 类型 | 新增 |
| :--- | :--- |
| `LibraryKind` | `jav` |
| `ItemKind` | `jav`：顶层条目，`HasMedia` 为真 |
| `JAVSystem` | `censored`、`amateur`、`uncensored`、`fc2`、`mib`、`unsure` |
| `StudioKind` | `maker`、`label`（另有通用的 `studio`、`network`） |
| `Provider` | 只增加 `code`：番号规范键这一身份方案。站点的 ID（`dmm`（cid）、`r18dev`、`javdb`、`javbus`、`avbase`、`mgstage`、`fc2`、`kmib`，人物的 `dmm_actress`、`javdb_actor`、`minnano`，Studio 的 `dmm_maker`、`dmm_label`，系列的 `dmm_series`、`javdb_series`）由 `scraper-jav` 用插件已有的 `ExternalIdKind` 声明，`libs/core` 不硬编码，站点增减不需要改服务端 |
| `MediaKind`（插件契约） | `MEDIA_KIND_JAV`。不新增插件能力：为这个媒体类型提供元数据，就是 JAV 能力（§5） |

已有的 `ExtraKind`（`trailer`、`sample`）、`ImageKind`（`primary`、`backdrop`、`screenshot`、`logo`）和 `CreditKind`（`actor`、`director`）都够用，不需要扩展。

### 4.2 Item 的 JAV 字段组

| 字段 | 说明 |
| :--- | :--- |
| `Code` | 规范的显示写法。同一个库内按 `CodeKey` 唯一（非空时）。扫描归组、获取匹配、列表去重都靠它 |
| `CodeKey` | 由 `libs/jav` 计算，和 `CodeRules`（计算它的规则版本，§4.6）一起写入；存储层只保证唯一，不自己计算（`store` 不依赖 `jav`） |
| `JAVSystem` | 由番号形状和本地证据推断；管理员可以改，锁定后不再推断 |

其余都用通用字段：
- 标题：`Name`、`OriginalTitle`（日文原题）。
- 日期：`PremiereDate`（发售日）、`DigitalReleaseDate`（配信日）。
- 组织：`StudioIDs`（制作商、レーベル）、`CollectionName` 与 `ExternalIDs["dmm_series"]`（系列，§3.6）、`GenreKeys`（§3.7）、`Tags`。
- 其他：`RemoteTrailers`、`ExternalIDs`、`FieldProvenance`。

**规则**：
- `jav` 条目只能在 `jav` 库里。
- `Code` 必须能被 `libs/jav` 解析。
- 每个 `jav` 条目都有 `Code`：没有番号的文件不会成为条目（§1）。

### 4.3 强制成人分级

成人库（`KindSpec.Adult`，§3.8）中条目的 `ParentalRating` 由存储层在每次写入时派生为 1000（成人），不接受调用方写入，和 `InheritedRating` 一样。受限档、儿童档、设置了 `MaxParentalRating` 的用户，都天然看不到 JAV。

### 4.4 版本与分段

- **归组**：番号相同的文件属于同一作品。每个版本是一个 `MediaSource`，`Variant` 来自 `libs/jav` 解析出的文件名线索，分辨率来自探测结果。
- **重复副本**：版本签名（`Variant` + 分辨率）相同、时长相近（相差不超过 max(15 秒, 10%)）的两个文件视为重复副本。两者仍是两个 `MediaSource`，界面上标出"重复"。
- **分段**（移植 Peach 的 `part_marker`）：
  - 标记：`cd|part|pt|disc|vol` 后接数字或 `a–h`、圈号数字、FC2 的 `sp`/`gift`/`特典`。
  - 无标记的文件后面跟着 `-2`、`-3` 时，只有时长相近才把它当第 1 段。
  - 标记冲突时不归并。

### 4.5 存储端口

- `StudioRepository`、`ImportListRepository`、`MetadataCandidateRepository`。
- `ItemRepository.ByCode(libraryID, codeKey)`。
- `ItemQuery` 增加 `StudioIDs`、`Code`、`AddedByList` 条件。

所有仓储测试都要在 SQLite 和 PostgreSQL 上通过。

### 4.6 番号规则的升级

`CodeKey` 是派生值，又有唯一索引，所以番号规则（`libs/jav`）的每次修改都可能让已存的键过时：两个条目变成同一番号，或一个条目的键变了。规则因此带版本：

- `libs/jav.RulesVersion` 是一个整数，任何会改变 `Key` 的修改都要加一；golden 的 diff 中出现 `Key` 变化而版本未变时，测试失败。
- 服务端启动时发现有条目的 `CodeRules` 低于当前版本，就排入 `jav.rekey` 作业：从条目保存的 `Code` 和各版本的文件名重新计算键。
  - 键没变：只更新版本。
  - 键变了且不冲突：更新键。
  - 与另一条目冲突：合并到较早的条目，搬移版本、观看记录、收藏、来源证据与候选值，留下重定向，并在复核队列中记一条，供管理员核对。
  - 文件名已经认不出番号：条目保留，标记为需要复核，不删除。
- 想要清单、阻止名单和导入列表中的番号键随同一作业重算。
- 类别词表（§3.7）和版本标记（§3.5）同样带版本，升级插件时按键合并，不删除已被引用的键。

---

## 5. 插件开关：默认没有 JAV

- **开关**：服务端按媒体类型描述的 `RequiresProvider`（§3.8）判断：是否有**已安装并启用**的插件为 `MEDIA_KIND_JAV` 提供元数据。看的是安装与启用，不是插件此刻是否就绪：插件崩溃或重启时，库照常可见，刷新与同步像其他插件故障一样重试，不会因为一次重启让库消失又出现。
- **条件不成立时**：
  - 创建库时不提供 `jav` 类型。
  - 已有的 `jav` 库对所有人隐藏（不删除），扫描、列表同步、获取都暂停。
  - `mavio.jav.v1` 的 RPC 一律返回 `FailedPrecondition`。
  - 服务端告诉客户端"JAV 不可用"，客户端不显示任何入口。
  - 插件重新装回后，一切按原样恢复。
- **插件目录**：`scraper-jav` 在第一方目录中标记 `adult: true`，归在"成人内容"分类下。安装时需要管理员确认一次，说明安装后会发生什么（出现新的库类型、默认没有任何用户能看到）。目录默认不折叠这一类，但不推荐、不预装。
- **为什么规则代码还放在主仓库**：番号规则、扫描归组、获取匹配、存储结构都是服务端的状态和流程，与电影、剧集同等地位；放进插件只会把服务端拆碎。插件就是开关本身，同时提供全部的网络能力（元数据、列表、发现）。这与"状态在服务端，网络在插件"的现有原则一致。

---

## 6. 番号库 `libs/jav`

纯函数库，只依赖 `core`，加入 depguard 的"只依赖 core"名单。

```go
type Code struct {
    Display string         // SSIS-001、300MIUM-1239、FC2-PPV-1234567、092415_001、n1234
    Key     string         // 规范键
    Prefix  string         // 字母段（含素人的三位数字前缀）
    Number  string
    System  core.JAVSystem // 仅凭形状的初判
}

func FromFilename(name string) (Code, Hints, bool) // 文件名
func FromRelease(title string) (Code, Hints, bool) // 发布标题，逐个词元扫描
func FromProduct(id string) (Code, bool)           // 站点商品号，如 DMM 的 cid
func Classify(c Code, ev Evidence) core.JAVSystem  // 结合路径和已知制作商判定体系
func Same(a, b Code) bool
func QueryVariants(c Code) []string                // 搜索时用的几种写法
func Variant(h Hints) core.MediaVariant            // -C、-UC、-U、流出、破解、修复
func Part(h Hints) (part string, ok bool)
```

要移植的规则（来自 Peach 的 `catalog_rules.py`、`metadata_routes.classify`、`catalog_versions.py`、`jav_editions.py`）：

- **补零与位宽**：
  - 默认补到 3 位。
  - `SERIAL_WIDTHS` 规定特例，如 HEYZO 是 4 位。
  - `SHORT_SERIAL_PREFIXES` 里的前缀不补零：`MCDV-24` 和 `MCDV-024` 是两部不同的作品。
- **前缀**：
  - 素人的三位数字前缀（`300MIUM`）。
  - 前缀别名表：已核实带前缀和不带前缀是同一部的情况。
  - 剥掉 `h_` 和商店前缀。
- **FC2**：任何写法都规范为 `FC2-PPV-<数字>`。
- **日期式番号**：
  - `MMDDYY_NNN` 和 `MMDDYY-NNN` 的分隔符是身份的一部分（一本道用 `_`，加勒比用 `-`），永不改写。
  - 月日必须合法，否则不是番号。
- **Tokyo-Hot**：`n####`、`k####`、`red-###`，一律小写。
- **其他番号形态**：HEYZO、带数字的レーベル（`T28`、`S2MCR`）、保留后缀表（如 `IBW-xxxz` 的 `z`）。
- **版本尾巴**：中字、无码、`-U`、`-UC`、流出、破解、`-LTX`、`4K`、`FHD`。
- **噪声**：转载站标签、推广域名、UUID、停用词。
- **DMM 特殊版本**：cid 末尾的 `v`（特典版）并入正片；蓝光番号映射到数字版番号。
- **防误读**：
  - MIB 前缀表。`BF-` 是日本制作商，不能误判为 MIB。
  - 国产标记和欧美写法让文件名不产出番号。
  - 创作者的文件名不要被读成番号（`scrapes_as_jav`）。

测试见 §16.2。

---

## 7. 扫描与归组（`libs/library`）

- **解析器**：`jav` 库的解析器（`jav.go`）只看文件，不看文件夹。每个视频文件产出一个结果：番号、版本属性、分段、体系初判。`trailer`/`sample` 后缀和 `extras` 文件夹沿用现有规则。所在路径的目录名作为体系判定的证据。
- **归组**放在对账阶段，因为跨文件夹：
  1. 按 `(LibraryID, CodeKey)` 找条目。找到的如果是虚拟条目（想要的作品），就转成实体条目，保留 ID 和元数据。
  2. 同一番号的文件成为同一条目的版本；同一版本的分段拼成 `Parts`。
  3. 认不出番号的文件直接忽略，只计入扫描结果里的"已忽略的文件数"。
  4. 条目的 `Path` 取第一个版本所在的文件夹，只用于读写本地 NFO 和图片。移动文件不改变作品身份。
  5. 某个文件消失，只移除对应的版本；最后一个文件也消失时，按现有的 `MissingSince` 规则处理。
- **本地元数据**：
  - 读写 Kodi movie NFO，兼容 MDCx、Javinizer 和 Peach 的写法：`<num>`、`<studio>`、`<label>`、`<set>`、`<actor>`、`<premiered>`、`<genre>`。
  - 图片：`poster.jpg`/`folder.jpg` 是竖版海报，`fanart.jpg` 是横版封面，`extrafanart/` 是样张。

---

## 8. 元数据：`plugins/scraper-jav`

### 8.1 为什么做成一个聚合插件

现有刷新流程是按 provider 顺序逐个询问、后面的覆盖前面的。JAV 需要的东西它都没有：按体系路由、按字段结算、两家一致才采用、凑齐必填字段就停止、按来源冷却、记住"已经说过没有"。如果放进服务端，通用刷新流程会背上 JAV 专属逻辑；如果拆成每站一个插件，又违反"插件之间不互相调用"，冷却和结算也无处安放。

所以做成**一个 Go 进程插件**，为 `MEDIA_KIND_JAV` 声明这些能力：`METADATA_PROVIDER`、`IMAGE_PROVIDER`、`DISCOVERY_PROVIDER`、`LIST_PROVIDER`，并用 `ExternalIdKind` 声明各站点的 ID。之所以是进程插件，是因为它需要长连接、持久的冷却状态、快照缓存，还要调用 P31 的质询求解。

### 8.2 内部结构

```text
plugins/scraper-jav/
  sources/   每站一个解析器：r18dev、dmm(GraphQL)、javbus、javdb、avbase、mgstage、makers(29 家片商官网)、
             prestige、faleno、dahlia、onepondo(一本道族)、fc2、fc2cmadb、fc2ppvdb、javten、javarchive、avsox、kmib、
             sougouwiki、av_neme、minnano、avwikidb、javdatabase
  routes/    体系 → 来源链（Peach 的 metadata_routes.ROUTES）；管理员可以整条替换（写错就报错，不静默忽略）
  settle/    字段结算：来源分层、按字段的来源顺序、两家一致、只填空字段、落败值输出为候选
  access/    每站请求间隔；遇到 403 或验证页按指数冷却（15 分钟起，翻倍，上限 6 小时）；429 读 Retry-After；
             记住"说过没有" 7 天；快照缓存 7 天（放在插件数据目录）
  genres/    类别的规范键与本地化表
  people/    女优资料、别名、头像候选
  lists/     导入列表与发现：女优片单（DMM GraphQL 按 actress id、JavDB 演员页）、Studio 片单、排行、新作、预售；
             合集判定（compilation_kind）
```

- **来源链**（初始值取 Peach，作为插件配置可以修改）：
  - 有码：片商官网（本地证据认得时）→ r18.dev → DMM → AVBase → JavBus → JavDB
  - 素人：MGStage → 素人系総合 Wiki → av_neme → AVBase → JavBus → JavDB → r18.dev
  - 无码：一本道族（证据指向时）→ AVBase → JavBus → JavDB → avsox
  - FC2：JavDB → FC2 → fc2cmadb → fc2ppv-db → JAVten → JavArchive
  - MIB：只问 k-mib.com
  - 体系不确定（unsure）：AVBase → JavBus → JavDB，各问一遍
- **何时停止**：
  - 官方档逐家询问，凑齐必填字段（标题、出演、制作商、发售日）就停。
  - 综合索引档整档一起询问，以便得到"两家一致"的样本。
  - 只缺类别或封面时，第一家给出就停。
  - 素人片缺演员时，继续问认人 Wiki。
- **结算**：
  - 来源分层：NFO > 官方 > JavDB > 其他社区 > JavBus。
  - 按字段覆盖：出演优先听认人 Wiki 和 FC2 的库。
  - 两家一致就直接采用；冲突时按分层取值，落败的值作为候选返回。
- **网络**：所有请求都经过服务器配置的代理（可以按站点指定）。Cloudflare 验证交给质询求解器。需要 Cookie 的站点使用插件配置里的凭据。

### 8.3 契约改动（`mavio.plugin.v1`，只增加字段，不复用编号）

- `MediaKind` 增加 `MEDIA_KIND_JAV`。
- `Lookup` 增加 `code`、`jav_system`、`path_hints`。
- `Metadata`：
  - 增加 `studios`（`Reference` 列表：名字、原名、Kind、外部 ID、父级引用）。
  - 增加 `field_evidence`（每个字段的来源和是否经过印证）。
  - 增加 `candidates`（落败值，以及身份不唯一的人物和 Studio）。
  - 增加 `genre_keys`；新服务方法 `GenreDefinitions` 返回插件的类别词表（§3.7）。
  - 样张作为 `images`，kind 为 `screenshot`。
- `PersonCredit` 增加 `gender`、`aliases`、`external_ids`。
- 人物的 `Metadata` 增加 `profile`。
- 新服务 `ListProviderService`：
  - `ListSources`：可用的列表种类、参数和过滤项的 schema。
  - `FetchList`：分页返回列表项，每项是身份加基本资料。
- `DiscoveryProviderService` 增加 `GetStudio`，与 `GetPerson` 对称，返回 Logo、官网、层级。

### 8.4 图片

- **封面**：DMM 的 `pl` 图是横版全封面，存为 `backdrop`；竖版海报 `primary` 由 `libs/imaging` 裁出右半边。来源直接给竖版图（MGStage、FC2）时就用来源的图。人脸感知裁剪是后续优化，模型用 WASM 跑在 wazero 上，保持不用 CGO。
- **样张**存为 `screenshot`。
- **女优头像**：
  - 由独立的 WASM 插件 `scraper-gfriends` 提供，读取 Gfriends 的 `Filetree.json`，按来源目录的优先级选图，尺寸门槛 300px。
  - 它也只在 JAV 能力存在时生效。
  - 用人脸核验头像是后续优化。

### 8.5 类别

- JAV 的类别是 §3.7 类别实体中键以 `jav:` 开头的一组，带 ja、zh-Hans、zh-Hant、en 四种名称，词表随插件发布，由 `GenreDefinitions` 交给服务端。数据来自 Peach 的 `CONTENT_GENRES`、`CONTENT_ALIASES`、`NON_CONTENT_GENRES`，从中文词改成规范键。
- 非内容词（4K、単体作品、セール）登记为非内容类别，刮削时丢弃。
- 没有映射的原词进入复核队列，由管理员归类，决定保存为类别的别名（相当于 Peach 的 `genre_decision`）。
- 显示名称按客户端的语言选取。

### 8.6 多语言与 AI

- **标题**：`ja` 用原题；`zh` 优先用 JavDB 的中文标题；`en` 用 r18.dev 的英文标题；都没有时用原题。`OriginalTitle` 永远是日文原题。
- **AI 设置**增加 `AdultModels`，按用途分别指定：标题与简介翻译、字幕翻译、助手。每项是 `ai/<provider>/<model>`，可以是允许成人内容的云端服务，也可以是本地模型。
- **未指定时**：成人内容不会发送给任何模型，包括助手的上下文、字幕翻译、元数据翻译。
- **判断依据**是 §10 的 `IsAdult` 谓词。

---

## 9. 获取（`libs/acquire/jav`）

与 `movie`、`series` 并列，共享质量定义、配置档、自定义格式、延迟配置、队列、历史、阻止列表和导入。

- **想要**：
  - 加入途径：按番号手动加入、从发现页加入、由导入列表加入。都建成虚拟 `jav` 条目加 `Wanted`。
  - 搜索节奏（Peach ADR-0090）：发售 90 天内每天搜一次，之后每 7 天一次；连续 3 次没有结果就标记"暂缓"，RSS 仍然继续匹配。
- **搜索**：
  - `t=search&q=<番号的各种写法>`，分类为 Newznab 的 XXX 树（去掉 6060 图集）。
  - sukebei 和 JAV 专门站点通过 `plugins/indexers` 的 Cardigann 定义接入。
  - Peach `magnet_chain` 里的站点作为索引器定义移植，不写进获取引擎。
- **解析与匹配**：
  - `libs/jav.FromRelease` 逐个词元扫描番号，`libs/release` 照常给出质量。
  - 只有 `jav.Same` 为真才算匹配。
  - 预告片、样片、多番号合集一律拒收。
- **决策**：沿用 Radarr 的全部规格，再加上 §3.5 的 `variant` 自定义格式。
- **配置档**：分三类，`movie`、`series`、`jav`；JAV 使用电影的质量定义。
- **下载**：下载客户端增加 `jav` 分类；云盘离线下载（115、PikPak）同样可用。
- **导入**：再按番号匹配一次，用 ffprobe 校验，按命名模板落盘，然后只扫描目标文件夹。
- **命名令牌**：`{Code}`、`{Title}`、`{Original Title}`、`{Maker}`、`{Label}`、`{Series}`、`{Actresses}`（可以只写前 N 位）、`{Release Date}`、`{Release Year}`、`{Variant}`（`-C`、`-UC`）、`{Quality Title}`、`{Part}`。默认文件夹是 `{Maker}/{Code}`，文件名是 `{Code}{Variant}`。
- **请求**：第一版不开放。以后需要时再加 `RequestJAV` 权限，配额独立。

---

## 10. 成人内容隔离

用一个谓词 `core.IsAdult(library | item)` 判断，即条目所在库的 `KindSpec.Adult`（§3.8）为真，或者是成人合集（§3.6）。

**过滤只在一处实现**：`AllowAdult` 放进现有的 `ContentLimits`，和 `MaxParentalRating` 一样随 `ItemQuery.Limits` 下到存储层，由存储层在每个条目查询中统一施加。新增的 API、Hub 或插件接口只要照常传 `Limits`，就自动遵守；一项测试遍历所有返回条目的 RPC，用未授权用户确认没有成人条目。下表中跨库面的规则，都是在这之上的额外排除。

在下列地方统一生效：

| 面 | 规则 |
| :--- | :--- |
| 可用性 | 没有 JAV 能力的插件时，一切都不出现（§5） |
| 分级 | 强制成人分级（§4.3）；成人合集同样适用（§3.6） |
| 库访问 | `LibraryAccess.AllowAdult`，默认关闭。关闭时，无论 `Libraries` 是不是"全部"，成人库都不可见；打开后，成人库按 `Libraries` 的正常规则参与。管理员不受限。受限档的用户不能打开这个开关 |
| Home 与 Hub | 跨库的 Hub（继续观看、热门、可用请求）排除成人库；成人库的 Hub 只在用户把它固定到 Home 时出现 |
| 全局搜索 | 默认排除；在 JAV 库内搜索时才包含 |
| 助手与 AI | 只使用 `AdultModels`（§8.6） |
| 发现、请求、导入列表 | JAV 有独立的发现页；电影、剧集的请求和列表不涉及 JAV |
| DLNA、投屏、Watch Together | DLNA 默认不暴露成人库（插件配置里可以打开）；Watch Together 不向未授权的参与者展示标题和封面 |
| mavio.dev 与好友共享 | 共享时成人库默认不列出，需要单独确认；推送到 mavio.dev 的数据（Homes、通知）不包含成人条目的标题和图片 |
| 通知与活动日志 | 外发通知默认写成"1 部 JAV 作品已就绪"，不带标题和封面，可以配置 |
| 客户端 | 只有服务端声明当前用户可见成人库时才显示入口；锁屏和最近任务的预览加模糊遮罩 |

**应用商店**：客户端不内置任何成人内容，内容全部来自用户自己的服务器，与 Plex、Infuse 的处境相同。各平台的代码路径保持一致，不做商店专用的删减。审核用的演示服务器不能装 JAV 插件。发布前单独确认一次政策风险。

---

## 11. 存储（`libs/store`）

ent schema 的改动，SQLite 和 PostgreSQL 各写一份迁移：

- **`studios` 及其附表**：`studio_aliases`、`studio_external_ids`（`(provider, external_id)` 唯一）、`item_studios`（有序）。替换掉 `Item.Studios` 字符串。
- **Studio 的迁移**：一次追加的迁移把现有 `Item.Studios` 字符串按名字建成 `studio` 实体并写入 `item_studios`，之后的刷新补上外部 ID 与 Logo；同名不同实体的情况交给复核。类别同样迁移：现有字符串按名字建成没有外部键的类别，下一次刷新按 provider 的键合并。
- **类别**：`genres`、`genre_names`、`genre_aliases`、`genre_parents`、`item_genres`；替换掉 `Item.Genres` 字符串。
- **合集**：合集条目增加派生列 `adult`。
- **`items`**：增加 `code`、`code_key`、`code_rules`、`jav_system`、`field_provenance`（JSON，取代 `locked_fields`）；增加部分唯一索引 `(library_id, code_key) WHERE code_key <> ''`。
- **`media_sources`**：增加 `edition`、`hard_sub_language`、`variant_flags`（列表）。
- **人物**：`people` 增加 `gender`、`disambiguation`、`profile`、`merged_into`；新增 `person_aliases`；`person_external_ids` 允许同一 provider 有多个 ID。
- **导入列表**：`import_lists`、`import_list_items`（每个列表最后看到的条目）。
- **阻止名单**：`blocked_titles` 泛化为 `(kind, provider, external_id)`。
- **复核**：`metadata_candidates`。
- **字段策略**：库的 provider 顺序增加按字段组的策略。
- **访问**：库访问记录增加 `allow_adult`。

---

## 12. API

- **通用部分**：
  - `Item` 消息增加 JAV 字段组和 `studio_ids`；`ItemQuery` 增加 `studio_ids`、`code`。
  - `StudioService`：列表、详情、编辑、合并。
  - `PersonService`：增加合并和别名编辑。
  - `ImportListService`：增删改、立即同步、列出来源种类。
  - `MetadataReviewService`：候选列表、逐字段采用或拒绝、批量操作、类别归类。
  - `BlocklistService`：泛化后的阻止名单。
  - `GenreService`：类别列表、名称与别名编辑、合并、层级。
- **JAV 部分**（`mavio.jav.v1`）：`JAVService`，提供能力状态、按番号加入想要、按番号查询、体系与路由的诊断信息。
- `WantedService` 和 `ProfileService` 的 kind 增加 `jav`。
- 只读 RPC 标注 `NO_SIDE_EFFECTS`；请求用 protovalidate 校验。

---

## 13. 客户端

- **Web 先行**：
  - 库页：海报墙，可以按女优、制作商、レーベル、系列、类别、体系、版本属性、发售年筛选。
  - 作品详情：番号、原题、带头像的出演者、Studio 链接、类别、样张画廊、预告片、各版本与分段、字段来源标记。
  - 女优页：资料、别名、作品、关注按钮。
  - Studio 页：Logo、层级、作品、关注按钮。
  - 其他页面：关注中的新作、发现、导入列表管理、复核队列、想要列表。
- **Apple、Android 和 TV 端**按[客户端](clients.zh-CN.md)的顺序跟进。TV 端只做浏览和播放。
- **设计系统**：番号用等宽字体的标签样式；版本属性用小徽章（中字、无码、流出、4K、VR）。

---

## 14. 依赖方向

```text
apps/server ──▶ library ──▶ jav ──▶ core
     ├──────▶ acquire ──▶ jav / release ──▶ core
plugins/scraper-jav ──▶ plugin ──▶ proto
                   └──▶ jav（第一方插件可以使用纯函数库）
```

depguard 规则据此执行（[架构 §3.2](architecture.zh-CN.md#32-依赖方向)）。

---

## 15. 分期

| 阶段 | 内容 | 完成标准 |
| :--- | :--- | :--- |
| **P33 通用基础** | 媒体类型描述 `KindSpec`；Studio 实体（替换字符串，`scraper-tmdb` 提供公司和电视网的 ID 与 Logo）；类别实体（TMDB 类别的键与各语言名称）；人物扩展；版本属性、标记词表和 `variant` 自定义格式；字段策略与取代 `LockedFields` 的 `FieldProvenance`；导入列表与关注（先接 `scraper-tmdb` 的人物、公司、合集、关键词、热门列表）；阻止名单泛化；元数据复核的领域模型与 API | 关注一位导演后，他的新片作为想要条目出现；Studio 页可以浏览；电影的自定义格式能按版本属性打分；中文客户端看到中文类别名 |
| **P34 JAV 库与元数据** | `libs/jav`（Peach 用例全部通过）；JAV 枚举与字段组；插件开关；强制分级与 `AllowAdult`；扫描与归组；NFO；`scraper-jav` 的来源链、结算、冷却、缓存、代理和质询求解；类别图；海报裁剪；`scraper-gfriends`；复核界面；Web 的库页、详情、女优页、Studio 页 | 用 Peach 的回放快照和一份真实文件名清单验收；抽样 500 个番号，各体系的命中率和正确率不低于 Peach；未授权用户在 §10 的任何一面都看不到 JAV |
| **P35 JAV 获取与关注** | `acquire/jav`；JAV 的索引器定义；下载分类；命名；`scraper-jav` 的列表提供（女优片单、Studio 片单、排行、新作）与发现页；合集过滤 | 关注一位女优 → 新作出现 → 自动搜索 → 下载 → 导入 → 归组到已有作品，端到端跑通 |
| **P36 JAV 客户端** | Apple、Android、TV 的浏览与播放，加隐私遮罩 | 各平台通过[客户端](clients.zh-CN.md)的验收 |

P33 对电影和剧集本身就有价值，可以先于 JAV 交付。各阶段的进度见[路线图](roadmap.zh-CN.md)。

---

## 16. 上游参考与测试移植

### 16.1 登记上游 commit

把上游 commit 写进一个文件 `tools/testport/upstreams.toml`：导出脚本读它，文档引用它。

| 上游 | 仓库 | 移植时的 commit | 用途 |
| :--- | :--- | :--- | :--- |
| Peach | `github.com/peach-mitao/peach` | `9ecef3d4ec4694218efabf03551eb40a48d559a4`（2026-11-17） | 番号规则、来源与解析器、结算、类别、身份、Feed、冷却；测试与回放快照 |
| Whisparr-Eros | `github.com/Whisparr/Whisparr-Eros` | `3881db749d6edbd14599eabab34c4dd2c594df77` | 番号的发布标题正反例、XXX 分类、监控模型 |
| stash | `github.com/stashapp/stash` | `4de2351e7cc990d7ccd7cb6c84c275cd53bf6e55` | Studio 层级、类别图、逐字段策略、复核与合并的交互 |

- 每个移植来的文件，开头用带 commit 的 GitHub 永久链接注明出处，不写本地路径：`// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py (normalise_code_key, …)`。
- **跟踪上游更新**：
  1. 在 `upstreams.toml` 里把 commit 改成新的。
  2. 重新导出 golden 文件（§16.2）。
  3. 看 golden 的 diff，再看上游在相应文件上的 `git log <旧>..<新>`。
  4. 按 diff 移植代码，在同一个提交里更新 commit 和 golden。

### 16.2 测试移植：在上游 commit 上跑出 golden

Peach 的测试是 Python unittest，用例写在代码里，没法直接复制。办法是**把 Peach 当作判定标准**：

1. `tools/testport` 增加一个 Peach 来源，导出器是 Python 脚本，在 Peach 仓库那个 commit 的检出上用 `uv run` 执行。
2. 输入集合有三部分：从 Peach 测试文件里用 AST 收集被测函数的字符串参数；Peach 测试里的真实文件名样本；我们自己补充的语料。
3. 用 Peach 自己的函数算出输出，写成 JSONL：`{id, fn, input, output, origin}`，`origin` 是指向上游测试所在行的 GitHub 永久链接（带 commit），不含任何本地路径。按用途放进 `libs/jav/testdata/code/`、`testdata/variant/`、`testdata/part/`、`testdata/system/`。不建以上游命名的目录，不手改 golden。
4. Go 测试按表驱动读取 golden。不打算对齐的用例按 ID 跳过并写明原因，不允许静默丢弃。

| Peach 测试或数据 | 移植到 | 方式 |
| :--- | :--- | :--- |
| `test_jav_code_domain.py`（115 个测试）、`test_clear_camera_filename_codes.py`、`test_code_creators.py` | `libs/jav` | golden |
| `test_metadata_routes.py`（体系判定部分） | `libs/jav`（Classify） | golden |
| `catalog_versions` 和分段相关的测试 | `libs/jav`（Variant、Part） | golden |
| `test_metadata_routes.py`（来源链与停止规则）、`test_metadata_policy.py` | `scraper-jav/routes`、`settle` | 按用例改写成 Go 表驱动测试，保留用例 ID |
| `test_genre_taxonomy.py` | `scraper-jav/genres` | golden |
| `test_scraping_access.py` | `scraper-jav/access` | 用 `testing/synctest` 改写 |
| `test_metadata_dmm.py`、`test_metadata_r18dev.py`、`test_metadata_fc2.py`、`test_metadata_kmib.py`、`test_metadata_seesaa*.py`、`test_javdb_public.py`、`test_minnano_av.py` | `scraper-jav/sources` | 各解析器的输入页面加期望输出，作为 golden |
| `tests/fixtures/source-replay/{avbase,dmm,javbus,r18dev}` | `plugins/scraper-jav/testdata/replay/` | 原样复制，记录来源 |
| `test_feeds.py`（合集判定、去重） | `scraper-jav/lists` | golden |
| `test_magnet_chain.py`、`test_downloads_resource_search.py` 中番号匹配和版本识别的部分 | `libs/jav.FromRelease` | golden |
| Whisparr `ParseMovieTitleFixture.cs` L164–196（JAV 正反例） | `libs/jav.FromRelease` | 现有的 testport 流程 |

Peach 的 Web、复核、合并等测试和它的数据库结构耦合太深，不移植，只作为行为参考。

# Mavio 的 JAV

> [English](jav.md) | 简体中文

> JAV 是与电影、剧集并列的一种媒体类型：日本有码、素人、无码、FC2 与韩国 MIB 作品，以番号为身份。规则与流程在服务端，只有安装了为 JAV 提供元数据的插件（`plugins/scraper-jav`）后才出现；成人内容默认对所有用户隔离。为它新增的 Studio 与类别实体、人物别名与合并、导入列表与关注、元数据复核、版本属性都是通用能力，电影与剧集同样使用。相关文档：[架构](architecture.zh-CN.md) · [领域模型](domain.zh-CN.md) · [插件](plugins.zh-CN.md) · [账户](accounts.zh-CN.md) · [客户端](clients.zh-CN.md) · [路线图](roadmap.zh-CN.md)

---

## 0. 概要

1. **`jav` 是与 `movies`、`shows` 并列的一种库类型**，条目类型也叫 `jav`（一部作品）。代码在主仓库，但**只有安装并启用了为 `MEDIA_KIND_JAV` 提供元数据的插件（`scraper-jav`）后才出现**（下文称"JAV 能力"）：库类型、页面、API、客户端入口都按这个条件开关。
2. **番号是作品的身份**，相当于电影的 TMDB ID。番号规则集中在纯函数库 `libs/jav`，移植 Peach 的规则和测试。
3. **通用能力**，在 JAV 之前或同时落地：
   - **`Studio` 实体**：电影的制作公司、剧集的电视网、JAV 的制作商与レーベル，带别名、外部 ID 和 Logo。JAV 的系列用电影已有的合集表示（§3.6）。
   - **类别实体**：规范键、各语言名称与别名（§3.7）。
   - **人物别名、性别与合并**。
   - **导入列表与关注**：定期把外部列表中的作品加入想要清单；"关注"就是绑定某个人物、Studio 或合集的导入列表。
   - **元数据复核**：保存落败的候选值，逐字段复核。
4. **元数据由聚合插件 `scraper-jav` 提供**：按体系选择来源链，跨站结算字段，冷却和缓存都在插件内部。
5. **获取复用同一个引擎**：JAV 的决策与电影的决策并列在 `libs/acquire` 中，按番号匹配。版本偏好（中字、无码）用通用的版本属性和自定义格式表达。
6. **成人内容隔离**：
   - JAV 库一律是成人库，作品一律强制为成人分级。
   - 用户访问记录有 `AllowAdult` 开关，默认关闭。
   - 获准看成人内容的用户自己选择它出现在哪里：隐藏、单独放在它自己的库里（默认），或与其他内容混在一起；一台设备可以对使用它的人隐藏成人内容。
   - 离开用户本人视野的地方（DLNA、共享、mavio.dev、通知）一律排除成人内容，不论用户如何选择。
   - AI 只使用管理员为成人内容指定的模型；没有指定，就不把成人内容发给任何模型。
7. **范围**：日本有码、素人、无码、FC2，以及韩国 MIB。没有番号的文件（欧美、国产等）不是 JAV，`jav` 库直接忽略它们。

---

## 1. 范围与术语

| 术语 | 含义 |
| :--- | :--- |
| 番号（code） | 发行方给作品的编号：`SSIS-001`、`300MIUM-1239`、`FC2-PPV-1234567`、`092415_001`、`HEYZO-1380`、`n1234` |
| 规范键（code key） | 番号归一化后的比较键，用于去重和匹配 |
| 体系（system） | 番号属于哪个发行体系，决定向哪些来源查询：`censored`（有码）、`amateur`（素人）、`uncensored`（无码）、`fc2`、`mib`、`unsure`（形似番号，但证据不足） |
| 作品 | 一个番号对应的一部发行物，即一个 `jav` 条目 |
| 版本 | 同一作品的不同文件：分辨率不同、带中文硬字幕、无码流出或破解等，对应一个 `MediaSource` |
| 分段 | 同一版本被切成的多个文件（CD1/CD2、A/B），对应 `MediaSource.Parts` |
| 制作商 / レーベル | `Studio` 的两种 JAV 类别，原文分别是 メーカー / レーベル |
| 系列 | 同一企划下连续发行的一批作品，原文 シリーズ；用合集表示 |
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
| 人物 | 身份稳定 | 频繁改名、需要隐藏男优 |
| 获取 | 按 TMDB ID 搜索，用标题匹配 | 按番号做文本搜索，标题里的番号写法五花八门 |
| 可见性 | 普通内容 | 成人内容，默认隔离 |

参考的三个项目，它们的上游 commit 登记在 §16：

- **Peach**：番号规则、版本与分段的归并、各体系的来源链、字段结算、女优身份与头像、Feed、冷却。是主要的移植来源。
- **Whisparr-Eros**：成人内容与电影共用一套获取引擎；把演员、厂牌做成可以监控的实体（本设计用导入列表实现）；After Date 过滤；排除列表。
- **stash**：类别带别名；逐字段的新旧值对比复核对话框（`ScrapeDialog`）；合并时把源实体的名字变成目标实体的别名；匹配实体的顺序是外部 ID → 名字 → 别名，只认唯一命中。

---

## 3. 通用能力（不只为 JAV）

### 3.1 Studio 实体

把现在 `Item.Studios` 里的字符串匹配到实体。

| 字段 | 说明 |
| :--- | :--- |
| `ID`、`Kind`（`StudioKind`：`studio`、`network`、`maker`、`label`）、`Name`、`OriginalName` | |
| `Aliases` | 别名；合并时，被合并一方的名字成为目标的别名 |
| `ExternalIDs` | `tmdb_company`、`tmdb_network`、`dmm_maker`、`dmm_label` 等 |
| `Images` | `logo` |

- `Item.StudioIDs` 是作品的制作公司（有序）。JAV 作品的制作商和レーベル都放在这个列表里，按 Kind 区分。
- 匹配顺序：外部 ID → 名字 → 唯一别名。多个候选时不猜，作为候选值留给复核（§3.4）。
- 合并：把作品和关注改指向目标，被合并一方的名字和外部 ID 并入目标后删除。
- 电影也受益：有 Studio 页面（Logo、作品），也可以关注 Studio（§3.3）。

### 3.2 人物别名、性别与合并

- `Aliases []PersonAlias{Name, Language}`：旧艺名、读音、罗马字、译名都是别名。
- `Gender`：`female`、`male` 或空。JAV 页面默认隐藏男优。
- **合并**：把别名、外部 ID、出演记录、关注和图片都搬到目标人物，然后删除被合并的人物。女优改名后在站点上出现两个页面，就靠合并处理。
- 匹配顺序：外部 ID → 名字 → 唯一别名。只有一个词的名字不参与名字匹配（Peach 的 `is_short_single_name`）。
- 身高、三围、出道年等资料写进人物简介，不建结构化字段。

### 3.3 导入列表与关注

借鉴 Radarr/Sonarr 的导入列表，做成一套机制。

**`ImportList`**：

| 字段 | 说明 |
| :--- | :--- |
| `Kind` | `movie`、`series`、`jav` |
| `Plugin`、`List`、`Params` | 来源：插件 ID、列表种类、参数，参数按插件 `ListSources` 给出的 schema 校验。例如 TMDB 插件的 `person{id=525}`、`company{id=41077}`，`scraper-jav` 的 `actress{id=…}`、`maker{id=…}`、`label{id=…}`、`ranking`、`new` |
| `Subject` | 可选，绑定的 `PersonID`、`StudioID` 或合集 ID。有这个字段的列表就是"关注" |
| `LibraryID`、`QualityProfileID`、`Tags` | 加进来的作品放到哪个库、用哪个质量配置、打哪些标签 |
| `Monitor` | `none`：作为未监控的虚拟条目列出；`wanted`：监控，并按 `SearchOnAdd` 决定是否立即搜索 |
| `After` | 只要这个日期之后发售或上映的作品；关注时默认填关注当天 |
| `Filters` | 由列表来源声明的过滤项。JAV 有：排除合集、排除 VR |

**同步**（任务 `acquisition.import_lists`，每 6 小时一次，新建列表时也立即运行一次）：
1. 向插件的 `ListProviderService.FetchList` 分页拉取。每项给出身份（TMDB ID、TVDB ID 或番号）和基本资料（标题、日期、封面、出演）。
2. 跳过已经在库里、已经想要或在阻止名单里的作品。
3. 其余的建成**虚拟条目**，带上 `Wanted`（`AddedBy` 记为这个列表），初始元数据直接用列表给的基本资料。完整刮削推迟到它被监控、被打开或文件到达时。这样，关注一位有两千部作品的女优，也不会触发两千次刮削。
4. 作品从列表里消失时不做任何处理。插件不可用时，列表暂停并显示原因。

**关注**是界面上的说法：在人物页、Studio 页或合集页点"关注"，就创建一个绑定它的导入列表。这对电影同样有效，比如关注诺兰或 A24。"关注中的新作"页面就是一个查询：由带 `Subject` 的列表最近加入的条目。

**阻止名单**：Seerr 的 `BlockedTitle`（禁止被请求）同时用作导入排除（禁止被列表加入）。现在它以 TMDB ID 为键，改为以 `(Kind, Provider, ExternalID)` 为键，JAV 用番号规范键（provider `code`）。在列表页点"不要这部"，就是写入阻止名单。

**发现**和电影一样保持实时：每次向插件查询，不落库。JAV 的发现页展示 `scraper-jav` 畅销作品与新作的分页，经 `ImportListService.FetchImportListPage` 取得，每部作品标明媒体库是否已有、是否想要、是否被阻止，并提供添加与“不是这部”。需要长期跟踪的东西用导入列表。

### 3.4 元数据复核

通用机制，JAV 先用。

- **`MetadataCandidate`**：`ItemID`、`Field`（`MetadataField` 的字段组）、`Value`、`Sources`、`Status`（`pending`、`accepted`、`rejected`）、`Reason`（例如"来源冲突""身份不唯一"）。
- **结算规则由插件给出**：插件返回结算后的值，落败的值和身份不唯一的人物、Studio 作为候选值一并返回。服务端只把候选值存进复核队列。
- **采用候选值**就是用它改写字段，并锁定该字段组（现有的 `LockedFields`），之后刷新不再覆盖。
- **复核界面**参考 stash 的 `ScrapeDialog`：每个字段一行，左边是当前值，右边是候选值和来源，逐字段采用或拒绝；关联对象（人物、Studio）可以选择"链接到已有"或"新建"。

### 3.5 版本属性

`MediaSource` 增加通用的 `Variant`：

| 字段 | 说明 |
| :--- | :--- |
| `Edition` | 自由文本：导演剪辑版、加长版……（电影已有的解析结果放在这里） |
| `HardSubLanguage` | 硬字幕语言（`zh-Hans`）。JAV 的 `-C` 写在这里 |
| `Uncensored` | `none`、`leak`（流出）、`crack`（破解 / AI 去码） |

自定义格式新增规格种类 `variant`，可以匹配上面任意一项。用户用分数表达偏好，比如"优先中字""优先流出""拒绝 AI 去码"。

### 3.6 合集：JAV 的系列

JAV 的系列（シリーズ）和电影的系列（如"哈利·波特"）是同一个概念，都用 Mavio 已有的合集表示。

- **归入合集**：插件在元数据里给出合集名和合集 ID（电影是 `tmdb_collection`，JAV 是 `dmm_series`）。库开启 `AutoCollections` 时，刷新按 ID 把作品放进对应的合集，合集不存在就创建。JAV 库默认开启。
- **关注**：在合集页点"关注"，就是创建一个来源为该合集的导入列表，与关注人物、Studio 是同一个机制。
- **成人合集**：合集位于共享的 `collections` 库，所以要纳入隔离规则（§10）。由 JAV 库的 `AutoCollections` 创建的合集带 `Adult` 标记，遵守和 JAV 条目一样的规则。用户手工建的合集里，JAV 条目对没有权限的人照常被过滤，合集本身仍可见。

### 3.7 类别实体

现在的 `Item.Genres` 是字符串，名称跟着刮削语言走。JAV 的类别来自十几个站点、几种语言，必须先归一才能筛选，所以改成实体引用：

| 字段 | 说明 |
| :--- | :--- |
| `Key` | 稳定的规范键，如 `tmdb:878`、`jav:creampie`；条目的 `GenreKeys` 引用它 |
| `Names` | 各语言的显示名称 |
| `Aliases` | 刮削得到的原词按别名匹配到规范键 |

- **词表来自插件，保存在服务端**：插件在元数据里引用规范键，并通过 `GenreProviderService.ListGenres` 提供词表。服务端保存一份，升级插件时按键合并。
- **没有映射的原词**进入复核队列，管理员把它归到已有类别或新建类别，决定保存为该类别的别名。
- 电影与剧集同样受益：TMDB 的类别按 ID 成为规范键，各语言名称由 TMDB 给出。

---

## 4. JAV 领域模型（`libs/core`）

### 4.1 枚举

| 类型 | 新增 |
| :--- | :--- |
| `LibraryKind` | `jav`；`LibraryKind.Adult()` 对它为真 |
| `ItemKind` | `jav`：顶层条目，`HasMedia` 为真 |
| `JAVSystem` | `censored`、`amateur`、`uncensored`、`fc2`、`mib`、`unsure` |
| `StudioKind` | `maker`、`label`（另有通用的 `studio`、`network`） |
| `Provider` | `code`：番号规范键这一身份方案。站点的 ID（`dmm`、`javdb`、`javbus`、`dmm_actress`、`dmm_maker`、`dmm_series` 等）由 `scraper-jav` 用插件已有的 `ExternalIdKind` 声明，`libs/core` 不硬编码 |
| `MediaKind`（插件契约） | `MEDIA_KIND_JAV`。不新增插件能力：为这个媒体类型提供元数据，就是 JAV 能力（§5） |

已有的 `ExtraKind`（`trailer`、`sample`）、`ImageKind`（`primary`、`backdrop`、`screenshot`）和 `CreditKind`（`actor`）都够用。

### 4.2 Item 的 JAV 字段组

| 字段 | 说明 |
| :--- | :--- |
| `Code` | 规范的显示写法 |
| `CodeKey` | 由 `libs/jav` 计算后写入；同一个库内唯一（非空时）。扫描归组、获取匹配、列表去重都靠它。存储层只保证唯一，不自己计算（`store` 不依赖 `jav`） |
| `JAVSystem` | 由番号形状和本地证据推断；管理员可以改 |

其余都用通用字段：
- 标题：`Name`、`OriginalTitle`（日文原题）。
- 日期：`PremiereDate`（发售日）。
- 组织：`StudioIDs`（制作商、レーベル）、`CollectionName` 与 `ExternalIDs["dmm_series"]`（系列）、`GenreKeys`、`Tags`。
- 其他：`RemoteTrailers`、`ExternalIDs`。

**规则**：`jav` 条目只能在 `jav` 库里；每个 `jav` 条目都有能被 `libs/jav` 解析的 `Code`。

### 4.3 强制成人分级

成人库中条目的 `ParentalRating` 由存储层在每次写入时派生为 1000（成人），不接受调用方写入，和 `InheritedRating` 一样。受限档、儿童档、设置了 `MaxParentalRating` 的用户，都天然看不到 JAV。

### 4.4 版本与分段

- **归组**：番号相同的文件属于同一作品。每个版本是一个 `MediaSource`，`Variant` 来自 `libs/jav` 解析出的文件名线索，分辨率来自探测结果。
- **分段**（移植 Peach 的 `part_marker`）：
  - 标记：`cd|part|pt|disc|vol` 后接数字或 `a–h`、圈号数字、FC2 的 `sp`/`gift`/`特典`。
  - 无标记的文件后面跟着 `-2`、`-3` 时，只有其时长在已标记分段的 1.5 倍范围内（不低于最短者除以 1.5，不高于最长者乘以 1.5）才把它当第 1 段。
  - 标记冲突时不归并。

### 4.5 存储端口

- `StudioRepository`、`GenreRepository`、`ImportListRepository`、`MetadataCandidateRepository`。
- `ItemRepository.ByCode(libraryID, codeKey)`。
- `ItemQuery` 增加 `StudioIDs`、`Code` 条件。

所有仓储测试都要在 SQLite 和 PostgreSQL 上通过。

---

## 5. 插件开关：默认没有 JAV

- **开关**：是否有**已安装并启用**的插件为 `MEDIA_KIND_JAV` 提供元数据。看的是安装与启用，不是插件此刻是否就绪：插件重启时库照常可见，刷新像其他插件故障一样重试。
- **条件不成立时**：
  - 创建库时不提供 `jav` 类型。
  - 已有的 `jav` 库对所有人隐藏（不删除），扫描、列表同步、获取都暂停。
  - `mavio.jav.v1` 的 RPC 一律返回 `FailedPrecondition`。
  - 客户端不显示任何入口。
  - 插件重新启用后，一切按原样恢复。
- **通知客户端**：安装、卸载、启用或停用插件使开关改变时，向可以看到 `jav` 库的用户的设备发送这些库的 `LibraryChanged`，设备随即重新获取它们显示的库。
- **插件目录**：`scraper-jav` 的分类为“成人内容”（`CATEGORY_ADULT`），清单与第一方目录中均如此。安装这一分类的插件时需要管理员确认一次，说明安装后会出现新的库类型、默认没有任何用户能看到。不推荐、不预装。
- **为什么规则代码还放在主仓库**：番号规则、扫描归组、获取匹配、存储结构都是服务端的状态和流程，与电影、剧集同等地位。插件就是开关本身，同时提供全部的网络能力（元数据、列表、发现）。这与"状态在服务端，网络在插件"的现有原则一致。

---

## 6. 番号库 `libs/jav`

纯函数库，只依赖 `core`，加入 depguard 的"只依赖 core"名单。

```go
type Code struct {
    Display string         // SSIS-001、300MIUM-1239、FC2-PPV-1234567、092415_001、n1234
    Key     string         // 规范键
    System  core.JAVSystem // 仅凭形状的初判
}

func FromFilename(name string) (Code, Hints, bool) // 文件名
func FromRelease(title string) (Code, Hints, bool) // 发布标题，逐个词元扫描
func FromProduct(id string) (Code, bool)           // 站点商品号，如 DMM 的 cid
func Classify(c Code, ev Evidence) core.JAVSystem  // 结合路径和已知制作商判定体系
func QueryVariants(c Code) []string                // 搜索时用的几种写法
```

`Hints` 带出版本属性和分段；两个番号是否相同就是比较 `Key`。

要移植的规则（来自 Peach 的 `catalog_rules.py`、`metadata_routes.classify`、`catalog_versions.py`、`jav_editions.py`）：

- **补零与位宽**：默认补到 3 位；`SERIAL_WIDTHS` 规定特例（HEYZO 是 4 位）；`SHORT_SERIAL_PREFIXES` 里的前缀不补零（`MCDV-24` 和 `MCDV-024` 是两部作品）。
- **前缀**：素人的三位数字前缀（`300MIUM`）；已核实的前缀别名；剥掉 `h_` 和商店前缀。
- **FC2**：任何写法都规范为 `FC2-PPV-<数字>`。
- **日期式番号**：`MMDDYY_NNN` 和 `MMDDYY-NNN` 的分隔符是身份的一部分（一本道用 `_`，加勒比用 `-`），永不改写；月日必须合法。
- **Tokyo-Hot**：`n####`、`k####`、`red-###`，一律小写。
- **其他形态**：HEYZO、带数字的レーベル（`T28`、`S2MCR`）、保留后缀（如 `IBW-xxxz` 的 `z`）。
- **版本尾巴**：中字、无码、`-U`、`-UC`、流出、破解、`4K`、`FHD`。
- **噪声**：转载站标签、推广域名、UUID、停用词。
- **DMM 特殊版本**：cid 末尾的 `v` 并入正片；蓝光番号映射到数字版番号。
- **防误读**：MIB 前缀表（`BF-` 是日本制作商）；国产标记和欧美写法让文件名不产出番号；创作者的文件名不读成番号。

测试见 §16.2。

---

## 7. 扫描与归组（`libs/library`）

- **解析器**：`jav` 库的解析器只看文件，不看文件夹。每个视频文件产出番号、版本属性、分段、体系初判。`trailer`/`sample` 后缀和 `extras` 文件夹沿用现有规则。所在路径的目录名作为体系判定的证据。
- **归组**放在对账阶段，因为跨文件夹：
  1. 按 `(LibraryID, CodeKey)` 找条目。找到的如果是虚拟条目（想要的作品），就转成实体条目，保留 ID 和元数据。
  2. 同一番号的文件成为同一条目的版本；同一版本的分段拼成 `Parts`。
  3. 认不出番号的文件直接忽略，只计入"已忽略的文件数"。
  4. 条目的 `Path` 取第一个版本所在的文件夹，只用于读写本地 NFO 和图片。
  5. 某个文件消失，只移除对应的版本，即使条目其他文件夹未变，也由它离开的那个文件夹的扫描移除；最后一个文件也消失时，按现有的 `MissingSince` 规则处理。
- **规则升级**：每次扫描都从文件名重新计算番号。`libs/jav` 的规则改了之后，已有版本的文件按路径找到原条目，条目的 `CodeKey` 随之更新；更新后与另一条目同键时不自动合并，记一条复核候选，由管理员处理。
- **本地元数据**：读写 Kodi movie NFO，兼容 MDCx、Javinizer 和 Peach 的写法（`<num>`、`<studio>`、`<label>`、`<set>`、`<actor>`、`<premiered>`、`<genre>`）；`poster.jpg` 是竖版海报，`fanart.jpg` 是横版封面，`extrafanart/` 是样张。

---

## 8. 元数据：`plugins/scraper-jav`

### 8.1 为什么做成一个聚合插件

现有刷新流程是按 provider 顺序逐个询问、后面的覆盖前面的。JAV 需要的东西它都没有：按体系路由、按字段结算、两家一致才采用、凑齐必填字段就停止、按来源冷却、记住"已经说过没有"。如果放进服务端，通用刷新流程会背上 JAV 专属逻辑；如果拆成每站一个插件，又违反"插件之间不互相调用"，冷却和结算也无处安放。

所以做成**一个 Go 进程插件**，为 `MEDIA_KIND_JAV` 声明 `METADATA_PROVIDER`、`IMAGE_PROVIDER`、`GENRE_PROVIDER`、`LIST_PROVIDER`，并用 `ExternalIdKind` 声明各站点的 ID。之所以是进程插件，是因为它需要持久的冷却状态、快照缓存，还要调用 P31 的质询求解。

### 8.2 内部结构

```text
plugins/scraper-jav/internal/
  source/    站点是什么，以及访问站点的会话：所选代理、质询求解器、设置里的 Cookie
  site/      每站一个解析器：r18dev、dmm(GraphQL)、avbase、javbus、javdb、onepondo(一本道族)、fc2、fc2cmadb、
             fc2ppvdb、javten、javarchive、seesaa(素人系総合 Wiki 与 av_neme)、kmib、minnano
  routes/    体系 → 站点链（Peach 的 metadata_routes.ROUTES）
  settle/    字段结算：站点分层、两家一致、只填空字段、落败值输出为候选
  access/    每站请求间隔；遇到 403 或验证页按指数冷却（15 分钟起，翻倍，上限 6 小时）；429 读 Retry-After；
             站点的回答和"说过没有"记住 7 天（放在插件数据目录）
  genres/    类别词表
  gfriends/  女优头像（Gfriends 的 Filetree.json）
  replay/    重放 Peach 站点录制的测试
```

- **站点链**（取 Peach）：
  - 有码：r18.dev → DMM → AVBase → JavBus → JavDB
  - 素人：素人系総合 Wiki → av_neme → AVBase → JavBus → JavDB → r18.dev
  - 无码：一本道族 → AVBase → JavBus → JavDB
  - FC2：JavDB → FC2 → fc2cmadb → fc2ppv-db → JAVten → JAV 存档站
  - MIB：只问 k-mib.com
  - 体系不确定（unsure）：AVBase → JavBus → JavDB，各问一遍
- **何时停止**：官方站点逐家询问，凑齐必填字段（标题、出演、制作商、发售日；FC2 作品没有制作商）就停；社区索引作为一档一起询问，以便两家能够一致；素人片缺演员时，继续问认人 Wiki，FC2 作品则继续问带出演的存档站。
- **结算**：来源分层为 NFO > 官方 > JavDB > 其他社区 > JavBus；出演优先听认人 Wiki 和 FC2 的库；两家一致就直接采用，冲突时按分层取值，落败的值作为候选返回。
- **网络**：所有请求都经过服务器配置的代理。Cloudflare 验证交给质询求解器。需要 Cookie 的站点使用插件配置里的凭据。

### 8.3 契约改动（`mavio.plugin.v1`，只增加字段，不复用编号）

- `MediaKind` 增加 `MEDIA_KIND_JAV`；`Manifest` 增加 `metadata_kinds`，即插件的元数据服务的媒体类型，没有时服务除 `MEDIA_KIND_JAV` 外的所有类型。
- `Lookup` 增加 `code`、`jav_system`。
- `Metadata` 增加 `studio_credits`（名字、原名、Kind、外部 ID、Logo）、`genre_keys`、`candidates`（来源不一致的值，以及映射不到类别的词）；样张作为 `images`，kind 为 `screenshot`。人物和 Studio 的身份是否唯一由服务端在匹配时判断。
- `RemoteImage` 增加 `crop`：`IMAGE_CROP_SLEEVE_FRONT` 让服务端只保留封套的正面：宽高比在 1.2 到 1.65 之间的图，从右缘取宽为高 0.704 倍的一块；其他形状的图保持原样。
- `PersonCredit` 增加 `gender`、`aliases`。
- 新服务 `GenreProviderService`（能力 `GENRE_PROVIDER`）：`ListGenres` 返回插件的类别词表。
- 新服务 `ListProviderService`（能力 `LIST_PROVIDER`）：`ListSources` 返回列表种类、各自的主体（人物、Studio、合集或无）及参数的设置项；`FetchList` 分页返回列表项，每项是身份加基本资料。

### 8.4 图片

- **封面**：DMM 的 `pl` 图是横版全封面，存为 `backdrop`；竖版海报 `primary` 是同一张图、`crop` 设为封套正面，服务端下载图片时用 `libs/imaging` 裁出。站点直接给竖版图（如 FC2）时就用站点的图。
- **样张**存为 `screenshot`。
- **DMM 已没有的图片**：DMM 对已没有的图片（例如老作品的样张）的地址，以重定向到其 "now printing" 占位图作答。综合字段前，插件不跟随重定向地向 DMM 的图片主机询问每张封面和每条记录的第一张样张：如此作答的封面被排除，该记录的样张也被排除，改用其他记录的样张。
- **女优头像**：读取 Gfriends 的 `Filetree.json`（每天下载一次，放在插件数据目录），按女优的名字、中文名或别名查找，按来源目录的优先级选图（手动上传，其次片商与经纪公司的图，再次大型资料库）；找不到时用站点的图。

### 8.5 类别

- JAV 的类别是 §3.7 中键以 `jav:` 开头的一组，带 ja、zh-Hans、zh-Hant、en 四种名称。数据来自 Peach 的 `CONTENT_GENRES`、`CONTENT_ALIASES`、`NON_CONTENT_GENRES`，从中文词改成规范键。
- 非内容词（4K、単体作品、セール）由插件直接丢弃。
- 没有映射的原词作为候选返回，进入复核队列。

### 8.6 多语言与 AI

- **标题**：`ja` 用原题；`zh` 优先用 JavDB 的中文标题；`en` 用 r18.dev 的英文标题；都没有时用原题。`OriginalTitle` 永远是日文原题。
- **AI 设置**增加一项 `AdultModel`（`ai/<provider>/<model>`），可以是允许成人内容的云端服务，也可以是本地模型，与谁可以使用对话一同设置。只有助手的模型就是它时，助手的工具才返回成人内容；换成其他模型，模型的调用都以看不到成人内容的用户身份执行。翻译未指定翻译器时，成人条目的字幕先由它翻译（[架构 §14.5](architecture.zh-CN.md#145-翻译与转写)）。
- **未指定时**：成人内容不会发送给任何模型。

---

## 9. 获取（`libs/acquire`）

与电影、剧集并列，位于根包中电影的决策旁（`DecideJAV`）和 `organize` 中（`JAVFolder`、`JAVFileName`），有自己这一类的质量定义和质量配置，共享自定义格式、延迟配置、队列、历史、阻止列表和导入。

- **想要**：按番号手动加入、从发现页加入、由导入列表加入，都建成虚拟 `jav` 条目加 `Wanted`。搜索沿用电影的 RSS 匹配与缺失搜索。
- **搜索**：`t=search&q=<番号的各种写法>`，分类为 Newznab 的 XXX 树。sukebei 和 JAV 专门站点通过 `plugins/indexers` 的 Cardigann 定义接入。
- **解析与匹配**：`libs/jav.FromRelease` 逐个词元扫描番号，扫不出时按文件名读，但番号前后不能紧挨其他字母或数字（`SSIS-338-4K-LTX`）；`libs/release` 照常给出质量，但仅由文件扩展名得出的质量（`SSIS-338C.mp4` 读成 SDTV）算作 Unknown；只有规范键相同才算匹配；预告片、样片、多番号合集一律拒收。
- **决策**：沿用 Radarr 的全部规格，再加上 §3.5 的 `variant` 自定义格式；按作品想要时所用的 JAV 质量配置排序，按 JAV 的质量定义检查大小。JAV 的默认质量配置即电影的那几个，另外允许 Unknown，因为 JAV 发布常常不写质量；此前用电影质量配置给 JAV 作品排序的服务器，会得到其电影质量配置和质量定义的副本，其 JAV 作品和 JAV 导入列表改用这些副本。
- **下载**：下载客户端增加 `jav` 分类；云盘离线下载同样可用。
- **导入**：再按番号匹配一次，按命名模板落盘，然后只扫描目标文件夹。
- **命名令牌**：`{Code}`、`{Title}`、`{Original Title}`、`{Maker}`、`{Label}`、`{Series}`、`{Actresses}`、`{Release Date}`、`{Release Year}`、`{Variant}`（中文字幕写 `-C`，其后流出写 `-leak`、破解写 `-U`，`libs/jav` 能原样读回）、`{Quality Title}`、`{Part}`（`-cd2`）。文件夹是 `{Maker}/{Code}`，文件名是 `{Code}{Variant}{Part}`。
- **请求**：不开放。

### 9.1 字幕

字幕获取（[架构 §14](architecture.zh-CN.md#14-字幕获取libsacquiresubtitles)）把 JAV 作品当作以番号为标题的电影：它的字幕配置（媒体库的或它自己的）要求若干语言；它与电影一起被列出、搜索和翻译；它的详情页像电影一样向管理员显示字幕（客户端 §6.3.21）。

- **查询**：标题是番号，作品的各个名称作为别名，`SubtitleVideo.jav_code` 告诉字幕提供者插件这是 JAV 作品。Subtitle Cat 只按番号搜索，不带年份，只取提到该番号的 release，绝不拿别的番号的代替。
- **匹配**：提到该番号的 release 名称（`libs/jav.MatchesRelease`，因此 `[Thz.la]ure-088` 和 `URE-088-C` 都指 URE-088）匹配标题和年份，就像电影由标题和年份确定一样；不含番号的名称两者都不匹配。因此该番号的字幕在默认最低分下就会被采用。

---

## 10. 成人内容隔离

条目所在库的 `LibraryKind.Adult()` 为真，或者是成人合集（§3.6），就是成人内容。

### 10.1 谁能看到，在哪里看到

由四层决定，每一层只会在前一层的基础上收紧：

| 层 | 由谁决定 | 规则 |
| :--- | :--- | :--- |
| 可用性 | 服务器 | 没有 JAV 能力时，一切都不出现（§5） |
| 权限 | 管理员 | `LibraryAccess.AllowAdult`，默认关闭。关闭时，无论 `Libraries` 是不是"全部"，成人库都不可见；打开后按 `Libraries` 的正常规则。管理员始终获准。受限档的用户永远不获准，也不能被授予 |
| 位置 | 用户 | `User.AdultPlacement`，用户自己选择其可见的成人内容出现在哪里：`hidden`，哪里都不出现，如同没有权限；`separate`，默认，只出现在用户主动前往的地方——它的库、固定到 Home 的成人库的 Hub、人物页与 Studio 页，以及按番号的全局搜索；`mixed`，还像其他内容一样出现在一切跨库的地方 |
| 设备 | 使用设备的任何人 | `AuthSession.HideAdult`：设备对使用它的任何人隐藏成人内容，比如客厅里的电视。在它上面登录的任何用户都可以打开；只有管理员能关闭，在这台设备上或在服务器的设备列表中。设备重新登录或切换用户时保持不变 |

**过滤只在一处实现**：这几层给出用户有效访问记录上的两个派生值。`ContentLimits.HideAdult` 完全隐藏成人条目；它和 `MaxParentalRating` 一样随 `ItemQuery.Limits` 下到存储层，由存储层在每个条目查询中统一施加，新增的 API 或 Hub 照常传 `Limits` 就自动遵守。`LibraryAccess.MixAdult` 让成人条目进入跨库的地方。不指定库的请求会隐藏成人条目，除非设置了 `MixAdult`，或者它是按番号的搜索。一项测试遍历所有返回条目的 RPC，用未授权用户确认没有成人条目。

### 10.2 各个面

| 面 | 规则 |
| :--- | :--- |
| 分级 | 强制成人分级（§4.3） |
| Home 与 Hub | `separate`：跨库的 Hub（继续观看、最近添加、热门）排除成人库，成人库的 Hub 只在用户把它固定到 Home 时出现。`mixed`：跨库的 Hub 包含成人条目 |
| 搜索 | 文本是番号（`jav.Parse`）的搜索，也会找到具有该番号的作品，无论在哪个库内或跨库。跨库时，`separate` 只在按番号搜索时包含成人作品，`mixed` 在每次搜索中都包含。在 JAV 库内，每次搜索都包含。媒体库中没有该番号的作品时，按番号搜索还会经提供 JAV 元数据的插件找到这部作品（`DiscoverService.FindJAV`），仅对能看到成人内容的用户：显示该作品的卡片，标注方式与发现页相同，管理员可添加或选择“不是这部” |
| 人物页、Studio 页 | 对能看到成人内容的用户列出成人作品，这些页面本就从作品进入 |
| 助手与 AI | 助手的工具看到的就是用户看到的，包括位置设置，且只使用 `AdultModel`（§8.6） |
| DLNA、Watch Together | DLNA 不暴露成人库；Watch Together 不向未授权的参与者展示标题和封面 |
| mavio.dev 与好友共享 | 共享时成人库默认不列出，需要单独勾选；推送到 mavio.dev 的数据不包含成人条目的标题和图片 |
| 通知 | 外发通知写成"1 部 JAV 作品已就绪"，不带标题和封面 |
| 客户端 | 只有服务端声明当前用户在这台设备上看得到成人内容时才显示入口；用户的位置与设备的开关在设置中（[客户端 §6.3.35](clients.zh-CN.md#6335-成人内容)）；最近任务的预览加模糊遮罩 |

DLNA、共享、mavio.dev 和通知超出用户本人的视野，所以位置设置不改变它们。

### 10.3 API

`JAVService.GetState` 告诉客户端：JAV 是否可用、调用者是否获准看成人内容、其位置设置、其设备是否隐藏成人内容，以及综合所有层后调用者在这里是否看得到。`SetAdultPlacement` 设置调用者的位置；`SetDeviceHidden` 在一台设备上隐藏或显示成人内容——不指定时是调用者自己的设备——打开限于设备自己的用户或管理员，关闭只限管理员。设备设置列出的会话带有其 `hide_adult`。改变其中任何一项，都会向受影响的设备发送成人库的 `LibraryChanged`，设备重新获取它们显示的内容。

**应用商店**：客户端不内置任何成人内容，内容全部来自用户自己的服务器，与 Plex、Infuse 的处境相同。审核用的演示服务器不装 JAV 插件。发布前单独确认一次政策风险。

---

## 11. 存储（`libs/store`）

ent schema 的改动，SQLite 和 PostgreSQL 各写一份迁移：

- **`studios`**：别名与外部 ID 存为 JSON，另有 `studio_names`（清洗后的名称与别名，供匹配）；`images` 增加 `studio_id` 存 Logo。条目的 Studio 是种类为 `studio_id` 的 `item_values`（有序），与 `Item.Studios` 中的名称并存，名称保留用于显示和过滤。不做数据迁移：刷新把名称匹配到实体（必要时创建），并补上外部 ID 与 Logo。
- **类别**：`genres`（键与各语言名称）与 `genre_aliases`（清洗后的别名与名称）；条目的类别是种类为 `genre_key` 的 `item_values`，与 `Item.Genres` 中的名称并存，同样由刷新填写。
- **复核**：`metadata_candidates`，随条目删除。
- **`items`**：增加 `code`、`code_key`、`jav_system`；增加部分唯一索引 `(library_id, code_key) WHERE code_key <> ''`。
- **`media_sources`**：增加 `edition`、`hard_sub_language`、`uncensored`。
- **人物**：`people` 增加 `gender`；新增 `person_aliases`。
- **导入列表**：`import_lists`，随媒体库删除；`wanted` 增加 `added_by`。
- **阻止名单**：`blocked_titles` 的键改为 `(kind, provider, external_id)`。
- **合集**：增加 `adult`。
- **访问**：库访问记录增加 `allow_adult`。

---

## 12. API

- **通用部分**：
  - `Item` 消息增加 JAV 字段组、`studio_ids`、`genre_keys`；`ItemQuery` 增加 `studio_ids`、`code`。
  - `StudioService`：列表、详情、编辑、合并。
  - `PersonService`：增加合并和别名编辑。
  - `GenreService`：列表、名称与别名编辑。
  - `ImportListService`：增删改、立即同步、列出来源种类、实时获取列表的一页。
  - `MetadataReviewService`：候选列表、逐字段采用或拒绝。
  - 阻止名单：`RequestService` 的 `BlockTitle` 和 `UnblockTitle` 接受 JAV 作品的番号，以番号为键；`ImportListService` 接受 `jav` 类的列表。
- **JAV 部分**（`mavio.jav.v1`）：`JAVService`，提供能力状态。
- `WantedService` 增加 `AddJAV`，按番号以 JAV 质量配置把想要的作品加入 JAV 媒体库；其想要列表和搜索把 JAV 作品当电影处理。
- `DiscoverService` 增加 `FindJAV`，经提供 JAV 元数据的插件找到搜索的番号所指的作品，标注方式与列表条目相同。
- 只读 RPC 标注 `NO_SIDE_EFFECTS`；请求用 protovalidate 校验。

---

## 13. 客户端

- **Web 先行**：
  - 库页：海报墙，可以按女优、制作商、レーベル、系列、类别、版本属性、发售年筛选。
  - 作品详情：番号、原题、带头像的出演者、Studio 链接、类别、样张画廊、预告片、各版本与分段。
  - 女优页、Studio 页：资料、作品、关注按钮。
  - 其他页面：关注中的新作、发现、导入列表、复核队列、想要列表。
- **Apple、Android 和 TV 端**按[客户端](clients.zh-CN.md)的顺序跟进。TV 端只做浏览和播放。作品卡片的副标题是番号，详情在事实中显示番号，并以一排样张展示样图、点开全屏浏览；当某台服务器向用户显示 JAV 媒体库时，最近应用中的预览会被模糊（iPhone、iPad 与 Apple TV）或不显示（Android 13 起；更早的版本把窗口设为安全窗口）。
- **设计系统**：番号用等宽字体的标签样式；版本属性用小徽章（中字、无码、流出）。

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
| **P33 通用基础** | Studio 实体（`scraper-tmdb` 提供公司和电视网的 ID 与 Logo）；类别实体（TMDB 类别的键与各语言名称）；人物别名、性别与合并；版本属性和 `variant` 自定义格式；导入列表与关注（先接 `scraper-tmdb` 的人物、公司、合集列表）；阻止名单泛化；复核的领域模型与 API | 关注一位导演后，他的新片作为想要条目出现；Studio 页可以浏览；电影的自定义格式能按版本属性打分；中文客户端看到中文类别名 |
| **P34 JAV 库与元数据** | `libs/jav`（Peach 用例全部通过）；JAV 枚举与字段组；插件开关；强制分级与 `AllowAdult`；扫描与归组；NFO；`scraper-jav` 的来源链、结算、冷却、缓存与头像；海报裁剪；复核界面；Web 的库页、详情、女优页、Studio 页 | 用 Peach 的回放快照和一份真实文件名清单验收；抽样 500 个番号，各体系的命中率和正确率不低于 Peach；未授权用户在 §10 的任何一面都看不到 JAV |
| **P35 JAV 获取与关注** | `libs/acquire` 中的 JAV；JAV 的索引器定义；下载分类；命名；`scraper-jav` 的列表提供与发现页 | 关注一位女优 → 新作出现 → 自动搜索 → 下载 → 导入 → 归组到已有作品，端到端跑通 |
| **P36 JAV 客户端** | Apple、Android、TV 的浏览与播放，加隐私遮罩 | 各平台通过[客户端](clients.zh-CN.md)的验收 |

P33 对电影和剧集本身就有价值，可以先于 JAV 交付。各阶段的进度见[路线图](roadmap.zh-CN.md)。

---

## 16. 上游参考与测试移植

### 16.1 登记上游 commit

把上游 commit 写进 `tools/testport/upstreams.toml`：导出脚本读它，文档引用它。

| 上游 | 仓库 | 移植时的 commit | 用途 |
| :--- | :--- | :--- | :--- |
| Peach | `github.com/peach-mitao/peach` | `9ecef3d4ec4694218efabf03551eb40a48d559a4`（2026-11-17） | 番号规则、来源与解析器、结算、类别、Feed、冷却；测试与回放快照 |
| Whisparr-Eros | `github.com/Whisparr/Whisparr-Eros` | `3881db749d6edbd14599eabab34c4dd2c594df77` | 番号的发布标题正反例、XXX 分类 |
| stash | `github.com/stashapp/stash` | `4de2351e7cc990d7ccd7cb6c84c275cd53bf6e55` | 复核与合并的交互 |

- 每个移植来的文件，开头用带 commit 的 GitHub 永久链接注明出处，不写本地路径：`// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py (normalise_code_key, …)`。
- **跟踪上游更新**：在 `upstreams.toml` 里改 commit → 重新导出 golden → 看 golden 的 diff 和上游相应文件的 `git log <旧>..<新>` → 移植代码，在同一个提交里更新 commit 和 golden。

### 16.2 测试移植：在上游 commit 上跑出 golden

Peach 的测试是 Python unittest，用例写在代码里，没法直接复制。办法是**把 Peach 当作判定标准**：

1. `tools/testport` 增加一个 Peach 来源，导出器是 Python 脚本，在 Peach 仓库那个 commit 的检出上用 `uv run` 执行。
2. 输入集合：从 Peach 测试文件里用 AST 收集被测函数的字符串参数，加上 Peach 测试里的真实文件名样本。
3. 用 Peach 自己的函数算出输出，写成 JSONL：`{id, fn, input, output, origin}`，`origin` 是指向上游测试所在行的 GitHub 永久链接。按用途放进 `libs/jav/testdata/code/`、`testdata/variant/`、`testdata/part/`、`testdata/system/`。不建以上游命名的目录，不手改 golden。
4. Go 测试按表驱动读取 golden。不打算对齐的用例按 ID 跳过并写明原因，不允许静默丢弃。

| Peach 测试或数据 | 移植到 | 方式 |
| :--- | :--- | :--- |
| `test_jav_code_domain.py`、`test_clear_camera_filename_codes.py`、`test_code_creators.py` | `libs/jav` | golden |
| `test_metadata_routes.py`（体系判定部分） | `libs/jav`（Classify） | golden |
| `catalog_versions` 和分段相关的测试 | `libs/jav`（Hints） | golden |
| `test_metadata_routes.py`（来源链与停止规则）、`test_metadata_policy.py` | `scraper-jav/routes`、`settle` | 按用例改写成 Go 表驱动测试，保留用例 ID |
| `test_scraping_access.py` | `scraper-jav/access` | 用 `testing/synctest` 改写 |
| 各来源解析器的测试（`test_metadata_dmm.py`、`test_metadata_r18dev.py`、`test_metadata_fc2.py`、`test_metadata_kmib.py`、`test_javdb_public.py` 等） | `scraper-jav/sources` | 输入页面加期望输出，作为 golden |
| `tests/fixtures/source-replay/{avbase,dmm,javbus,r18dev}` | `plugins/scraper-jav/testdata/replay/` | 原样复制，记录来源 |
| `test_magnet_chain.py`、`test_downloads_resource_search.py` 中番号匹配的部分 | `libs/jav.FromRelease` | golden |
| Whisparr `ParseMovieTitleFixture.cs` L164–196（JAV 正反例） | `libs/jav.FromRelease` | 现有的 testport 流程 |

Peach 的 Web、复核、合并等测试和它的数据库结构耦合太深，不移植，只作为行为参考。

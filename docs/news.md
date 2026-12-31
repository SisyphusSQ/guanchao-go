# 个股新闻、财经快讯、政策及节目目录

运行 `CGO_ENABLED=0 go run ./examples/news`。[自编示例](../examples/news/main.go)从两条同秒发布的快讯开始，每页保存并恢复一次续点。下一份快照包含撤回和一条较早发布的补发记录，最后用完整查询核对四个独立版本。

在线订阅可用[美联储理事会新闻稿](sources/fed.md)。一次读取总订阅当前窗口，在同一份完整结果内按发布时间和 GUID 续读，不取摘要或正文。

## 资料边界

[news.Read](../news/archive.go) 只接收用户自有或确认获准在本地处理的索引元数据。标题和永久入口都可省略。任何字段都不应混入正文、摘要正文、文字稿、视频、签名、凭据或个人身份。出现未声明的结构字段及重复 JSON 成员会被拒绝。字段校验无法识别伪装成标题的受限内容，资料持有人须先核实使用条件。

此包不联网，不取正文或媒体，不推断推送时延，不存档输入文件。读入和查询在内存进行，使用者需单独判断显示、缓存、持久化及转发权限。公开可见不证明可批量读取或提供直达链接。内置的[个股索引](sources/access.md#x-search)、[全球资讯](sources/access.md#x-news)、[财联社](sources/access.md#s12)、[华尔街见闻](sources/access.md#s24)和[央视节目](sources/access.md#s25)仍按各自准入状态处理。

## 如何准备和筛选

`news.Read(source, reader, directory)` 读入一个由 `[]news.Archive` 编码的 JSON 数组，返回只读索引。source 是自有文件的公开标识，区别于具体栏目所属的 `Feed.Source`。只有不存在证券关联时才可省略[证券目录](directory.md)。

| 种类与用途 | 注册和客户端端点 | 必要信息 |
| --- | --- | --- |
| `news.Stock` 个股新闻 | `idx.RegisterStock`、`news.StockEndpoint()` | 至少一条 `Links`，逐项填沪深北股票的规范 Instrument 和代码对应的 Day |
| `news.Flash` 财经快讯 | `idx.RegisterFlash`、`news.FlashEndpoint()` | 按全球资讯频道筛选，可附已确认的内地股票关联 |
| `news.Policy` [境内政策及监管文件](policy.md) | `idx.RegisterPolicy`、`news.PolicyEndpoint()` | 逐版填发文机关、类别和已知文号。落款、公开、施行与废止前版分开保存 |
| `news.Program` 节目目录 | `idx.RegisterProgram`、`news.ProgramEndpoint()` | 必填播出日 `BroadcastDay`，另记目录版本的上线时间 |

`RegisterStockFor`、`RegisterFlashFor`、`RegisterPolicyFor` 分别声明自备个股新闻、快讯、政策文件的可用环境。原方法及节目目录仍只限本机。比如示例使用 `WithEnvironment(Server | Scheduled | Offline)`，仅为获准定时离线使用的快讯调用 `idx.RegisterFlashFor(client, env)`。同一类资料的不同频道若权限不一致，须先拆成独立索引。登记不授权正文、转发或目录外的网络访问。直接调用 `Lookup`、`Changes` 不经过客户端，使用者须自行核对用途和续点留存权限。

- `Feed` 的 Kind、Source、Channel、Language 共同定位一个栏目，查询时精确匹配。档案的 `Times` 按各版本公开时点取左闭右开区间。`Through` 是能确认补发及所有版本均已收齐的截止时刻，须有原始依据。
- `Rows` 每行表示一次发布。[content.Origin](../content/origin.go) 保留发布者、可选公开入口、渠道内版本身份与本版发布时间。ID.Namespace 须等于 Feed.Source。同一栏目、同一完整 ID 的重复推送只取一次，内容不同则报 `guanchao.ErrKeyConflict`。同标题、同秒、不同编号或版本分别保留。
- 首发用 `release`。后续 `update`、`correction`、`withdrawal` 都须使用独立身份，`Previous` 引用上版，原文首发时间有据时可在后续版另填 `FirstPublished`。父版本可能位于窗口外。已收录版本不能循环引用或先于所引用的版本公布。撤回保留为事件，不静默删除历史。
- 已知补发须填写渠道实际补入本索引的 `BackfilledAt`。使用原来的发布时间参与排序，补入前不可见。无此证据只能按本版公开时间判断，不能从后来的快照推断早期是否已收录，也不能以抓取时间代替发布日期。
- `idx.Lookup(ctx, q)` 返回整批。使用 [news.Query](../news/query.go) 传入 Feed、Times 和 AsOf，选择截至当时公开的版本。可按稳定证券身份 `Security` 过滤。返回的 `Securities` 与 Links 顺序相同，空项表示名录无法确认，结果另报缺口。节目可额外指定播出日闭区间 `BroadcastDates`，不可用播出日替代上线时间。
- 精确时刻按原始偏移比较。仅有日期和时区的版本必须等到下一当地自然日才可确认。时间缺失、截止点落在该日内或筛选区间切断该日时报告 `model.ErrTimeUncertain`。结果按公开时间的可能下界从晚到早排列，同一边界按 `Item.Key()` 升序，日内实际顺序不据此推断。

## 完整性及续取

`Archive.Status` 是来源给出的覆盖情况。保留各窗口的起止时间，缺少中间时间段会报告覆盖缺口。`Total` 可另填原报唯一版本数，去重后不足按缺页处理，超过则拒收。

| Status | 可得结论 |
| --- | --- |
| `complete` | 仅在能证明全部覆盖时声明，必须有 Through。明确空频道写 `Rows: []`。AsOf 超出 Through 后不能据此认定无更新 |
| `denied` | 无访问权限，不提供行，返回 `model.ErrUnauthorized` |
| `interrupted` | 读取中断，返回 `model.ErrTransport`，可保留已取得的行 |
| `truncated` | 已知截断，返回 `guanchao.ErrTruncated` 和 `model.ErrNotCovered` |
| `partial` | 只有摘录或其他未证实的覆盖，返回 `model.ErrNotCovered` |

读取中断且本窗口取得的唯一版本数少于 `Total` 时，`Failures` 分别保留中断和缺页。用 `errors.Is` 可同时识别 `model.ErrTransport` 和 `guanchao.ErrTruncated`。相邻窗口共同收录的版本在各窗口核对总数时各计一次，查询结果只返回一次。

**固定快照分页**。用文件标识和 `model.MethodFile` 选择客户端来源。`PageSize` 为零取整批，正数指定单页上限。用 `guanchao.Query` 自动取完，或按 `guanchao.QueryPage` 返回的 `Page.Next` 继续同一请求。非末页的完整性只描述本页，整批缺口随末页报告。中断后恢复同一快照也可用 [Stream](pagination.md) 和 `news.Item.Key`。

**跨快照增量**。从零值 `news.Checkpoint` 开始，用 [idx.Changes](../news/changes.go) 每次取一页新增版本。调用方成功消费后才将数据变更与 `page.Checkpoint` 一起提交。可用 `MarshalBinary`、`news.ParseCheckpoint` 保存和恢复私有续点。校验和只识别意外损坏，续点不含标题或链接，仍应保存在可信位置。

1. `More` 为真时固定本次文件、目录和时点。取完后可更换为下一份覆盖原窗口的完整快照，时间区间起点、来源和筛选条件不变，终点和 AsOf 可向后延伸。缩短窗口、换频道或改规则时重新建立基线。
2. 每次重新计算当前窗口，与已消费版本的键和值摘要核对。旧版消失报 `guanchao.ErrSnapshotChanged`，静默改写报 `guanchao.ErrKeyConflict`。更正、撤回和补发均独立交付。只有完整对账成功且 `page.Result.Empty()` 才代表本次无新增版本。
3. 有错误时不推进续点，需要查看当前能取得的行时另用 Lookup。未完成分页不能合并不同快照。文件读取与重算成本取决于档案和筛选窗口，续点空间随已消费版本数增长。按授权和留存周期选择回放窗口。

## 分层核验

[增量对账](../news/news_test.go) 逐页保存续点，将同秒发布、跨日、补发、更正、撤回六个版本与完整快照逐值比对。[目录回归](../news/feed_test.go) 另核相邻页重叠、改换目录、时间精度、节目播出与上线跨日、拒权、中断、空频道和未知正文结构。公开测试和示例均使用自编数据。

外部独立消费模块按以下单项事实手工构造两个局部索引，不保留原文。时区分别取伦敦与卢森堡作为回放假设。前晚、当日、次日可见数均为 0、0、1，始终报告部分覆盖。只核对日期、来源、栏目和入口，不证明具体发布时间、推送时延或批量索引许可。

- 个股关联采用英国驻广州总领馆的 [2020-11-13 世界新闻入口](https://www.gov.uk/government/news/new-uk-ambassador-promotes-ambitious-climate-change-collaboration-in-guangdong)，按[比亚迪公开资料](https://www.bydglobal.com/cn/about)手工关联深市证券，名录为自编。仅使用政府发布元数据，排除第三方文字、图片和商标。Contains public sector information licensed under the [Open Government Licence v3.0](https://www.nationalarchives.gov.uk/doc/open-government-licence/version/3/).
- 财经快报的来源为 Eurostat，[Euro area annual inflation up to 2.0%](https://ec.europa.eu/eurostat/en/web/products-euro-indicators/w/2-01072025-ap)，发布于 2025-07-01，访问于 2026-12-29。见[引用格式与欧盟自有编辑内容的 CC BY 4.0 说明](https://ec.europa.eu/eurostat/help/copyright-notice)。仅手工映射索引字段，不转载指标数据或第三方内容。
- 节目仅对照 [NASA TV 官方直播说明](https://www.nasa.gov/blogs/spacestation/2023/02/23/nasa-tv-is-live-as-uncrewed-replacement-soyuz-prepares-to-launch/)中的频道与日期事实，未使用视频或文字稿，也未把该页作为中国节目输入。国内节目、国内新闻和快讯原渠道未获准实测。取得权限后可另用本地入口对照真实播出日、上线时间、补发版本与页尾。

### 深交所新闻中的证券关联

人工核对深圳证券交易所三篇新闻的页面时间栏与正文。时间只到当地日期，按上海时区回放。正文直接列出股票简称、代码和实际上市日，再逐只对照上市交易公告的简称、代码和预定上市日。五组均相符。下表第一列链接到新闻，第二列链接到各自的上市交易公告。

| 新闻日期及原站页面标识 | 证券关联 |
| --- | --- |
| 2025-09-10 [t20250910_616031](https://www.szse.cn/aboutus/trends/news/t20250910_616031.html) | [301575 艾芬达](https://www.szse.cn/disclosure/notice/company/t20250909_615986.html) |
| 2025-09-25 [t20250925_616282](https://www.szse.cn/aboutus/trends/news/t20250925_616282.html) | [301584 建发致新](https://www.szse.cn/disclosure/notice/company/t20250924_616246.html)、[301656 联合动力](https://www.szse.cn/disclosure/notice/company/t20250924_616245.html) |
| 2025-09-30 [t20250930_616400](https://www.szse.cn/aboutus/trends/news/t20250930_616400.html) | [001285 瑞立科密](https://www.szse.cn/disclosure/notice/company/t20250929_616379.html)、[301563 云汉芯城](https://www.szse.cn/disclosure/notice/t20250929_616378.html) |

手录的 `news.Stock` 档案以页面标识为 `Origin.ID.Value`，每稿只有一个键，关联证券各占一个 `Link`。栏目、版本标记和本地证券身份是受控输入。页面标识不能证明供应商新闻编号、修订版本或早期已收录。未录入标题、新闻正文或交易数据。

2026-12-31 在个人服务器用 [69f9ff0b6df6](https://github.com/SisyphusSQ/guanchao-go/tree/69f9ff0b6df628fa6f7e516958b57510c295dbcc) 的独立模块禁网回放，Go 1.27.5、Darwin/arm64、关闭 CGO、无替换，使用 `Server | Scheduled | Offline`。三个日期各核零点前一纳秒、零点、当天最后一纳秒和次日零点。前三次均无可见行，日内两次及切开当日的检索均报告时间不确定。次日分别可见一篇。同一稿从各只关联证券回查仍是同一键，按单篇分页跨日共取三篇。

另在每篇双券新闻中轮流去掉一只证券的名录映射。按另一只查仍交付原稿，缺失位置留空并报错。按缺映射的身份查无可确认的行。35 次文件查询均为部分覆盖，三个日期的增量均未推进。另用自编标题核实，缺少显式关联的个股档案拒收，未关联快讯仍可单独读取。以上仅核对[公开事实](sources/access.md#s15)和本地检索，未取得账户产品的真实响应或平台自动化权限。

**同日多个档案的缺口。** 旧版会跨窗口复用缺失的映射，只报首次涉及的时段。修复后，同一档案内重复遇到同一证券和代码日只报一次，各档案分别报告与查询范围相交的时段。[受控回归](../news/feed_test.go)用上午两篇、下午一篇验证两个时段各有一个缺口，另一只证券的三篇稿件全部保留。

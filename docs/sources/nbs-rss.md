# 国家统计局发布索引、经济指标和自备日程

<a id="nbs-rss"></a>
## 订阅范围

**引自国家统计局网站 [www.stats.gov.cn](https://www.stats.gov.cn/)**。2026-12-30（上海）核对[订阅说明](https://www.stats.gov.cn/wzgl/rss/)、[服务条款](https://www.stats.gov.cn/wzgl/202302/t20230217_1912857.html)与[逐路径用途](m2-access.csv)。仅使用「数据发布」[官方 RSS](https://www.stats.gov.cn/sj/zxfb/rss.xml)，不会读取条目链接、解读栏目、统计数据库或外部站点。

相对 v0.1.0 新增 `nbs.NewClient` 和 `nbs.ReleaseEndpoint()`。使用 `Source=nbs-rss`、`CN / macro.releases / event / online`、`admission.PersonalResearch`，限本人有权开展的非商业研究，可在本机或个人服务器低频订阅。未核得官方数字配额。客户端单并发、两次发送至少相隔一分钟、一次请求默认总时限 30 秒、最多读取 8 MiB，不自动重试或翻页。该限制保护本客户端，不保证有可用额度。按发布节奏安排，多客户端共用出口时协调请求，勿频繁轮询或建库。程序不会安装调度器。仅在内存处理原报，保留来源与指标定义，禁止借此授权转载、转发或替他人开通。长期留存、对外展示及第三方资料另核。

[公开示例](../../examples/nbs/main.go)默认只检查用途、能力及显示区。确认本人满足条件后可执行一次在线读取。

```sh
go run ./examples/nbs -online -zone America/New_York
```

### 如何读结果

- `ReleaseQuery.Zone` 是显示用的 IANA 时区。查询对象是**当前订阅中的特定类别发布索引**，没有按日期回查旧快照或预测未来计划的参数。`Meta.Coverage.Market` 为 CN，`Meta.Collected` 是取得当前订阅的时间。时延未知，不把采集时刻当作发布时间。
- `Report.ID` 保留原站 `docId`，并核对该栏目下同号的链接。按发布日期、编号排序，顺序不表示同日内先后。仅识别国家统计局网站该栏目中的固定官方报告标题。`source` 为空时按栏目和报告标识识别，原报另列其他机构则标为未覆盖，不返回新闻原文。
- `Kind` 区分 CPI、工业生产者出厂价格、采购经理指数通报、GDP 季度初核、年度最终核实及修订公告。`Period` 是标题中的主要统计期。例如「二季度和上半年」以二季度定位这份报告，不由此断言报告内每个值都属于二季度。PMI 可以在统计期末之前公布，参见 [2025 年 1 月原报](https://www.stats.gov.cn/sj/zxfb/202501/t20250127_1958493.html)及[调查时间](https://www.stats.gov.cn/zs/tjws/zytjzbqs/cgzlzs/202411/t20241128_1957610.html)。
- `PubDate`、`PubTime` 是时间原文。订阅中 2026-12-29 编号 1966198 显示 `03:00` 时段，同号[网站公告](https://www.stats.gov.cn/zwfwck/sjfb/202612/t20261229_1966198.html)显示 `15:00`。该条只作为时间格式核对，不属四类输出。**不解析为可用的日内时刻**。`Published` 仅保留两者一致的上海日期。`LocalDates` 列出整日投影至显示区的可能日期。`Published.VisibleAt` 在发布地当天返回 `model.ErrTimeUncertain`，故不能用来认定盘前已知。它也不能证明当前条目的全部内容在当时就已存在。
- `Complete` 仅指本次完整解析当前订阅中的匹配项。存在其他条目但无匹配报告时允许空集。无任何订阅条目为 `ErrNotCovered`。不能从没有匹配推断未发布、撤稿、缺报原因或完整历史。同号同属性合并，不同属性冲突时隔离该键并保留 `guanchao.ErrKeyConflict`。条目错误按 `item.N` 定位，可用项与 `model.ErrPartial` 同时返回。结构错误、响应过大、拒权和限流分别检查 `ErrParse` 或 `ErrProtocol`、`guanchao.ErrHTTPResponseTooLarge`、`ErrUnauthorized`、`ErrRateLimited`。拒权即停，核清该栏目权限后再试。
- 发布索引没有实际统计值、计量单位或完整版本链。不按日期猜测公告是某次计划的兑现。以已核验的通知、版本、指标和统计期关联实际结果，详见[经济日历](../macro-calendar.md)。

<a id="news"></a>
### 数据发布栏目新闻索引

相对 v0.1.0 新增 `nbs.NewsEndpoint()`，从国家统计局网站的同一份订阅取得统计新闻。使用 `CN / news.statistical_releases / event / online` 和 `admission.PersonalResearch`。仅供本人非商业低频研究。与指标、日历共用同一个客户端限频。列明其他来源的转载不在范围内，只订阅当前栏目，不跟随条目链接、不返回摘要、正文和附件。标题与链接用于本人查证，不据此取得转发、建库或对外展示权限。

[独立示例](../../examples/nbs/news/main.go)默认只核查准入。下例只访问一次订阅源，在内存里每页处理 25 条。其他进程也在使用该栏目时请协调频率。

```sh
go run ./examples/nbs/news -online
```

- `Bulletin` 给出 `Channel`、`ID`、`Title` 和原站 `Link`，核对栏目、域名、路径和编号。`Source` 是原报来源字段，空值保持为空；`Meta.Source` 固定为 `nbs-rss`。`Meta.Collected` 记录本次实际取得时间。`PubDate`、`PubTime` 仍为原文；`Published` 只标上海发布日期，未知更新时间、首发时分、交易时段和延迟。无证券、价格及单位含义。日期相同按编号字符串排序。顺序不代表盘中先后。
- `NewsQuery{}` 限本次订阅窗口，不承诺历史全量或增量无遗漏。订阅没有总量、服务器分页及版本链。`Complete` 仅证明完整解析本次输入。栏目空报为 `model.ErrNotCovered`，全为第三方转载时得到范围内完整空集。坏链接、无效日期、同号不同属性、栏目错误、拒权与限流处理同发布索引。若有部分失败，先看原查询的有效记录和 `Failures`，不能推进续点。
- `NewsChanges(ctx, result, after, limit)` 按完整原始查询结果在本地分页，`limit` 必须为正数。首次使用零值 `NewsCheckpoint`。每页成功处理后才以 `MarshalBinary` 保存候选续点，用 `ParseNewsCheckpoint` 从可信的本地私有存储恢复。续点含当前窗口已处理的编号、日期、属性摘要、窗口首日和采集时间，不含标题、链接或正文。损坏或完成后采集时间倒退报 `guanchao.ErrCursor`。`More` 为真时必须保持同一份结果，采集时间或内容变化报 `guanchao.ErrSnapshotChanged`。无法恢复该快照时应回到上次完整处理的窗口续点，按编号防止重放。
- 最后一页之后可对账下次低频订阅。无新增返回完整空集，同日补报仍按独立编号返回。同号属性变化报 `guanchao.ErrKeyConflict`。允许早于新窗口首日的旧项自然滚出。窗口无交叠、首日倒退或交叠区已有条目消失（包括首日只剩部分条目）报 `guanchao.ErrTruncated`。错误均保留原续点。先核实缺口，必要时凭有权档案补齐后重新建立基线。没有依据时不能当作更正、撤稿或自动从头开始。

2026-12-31 上海时间 00:21 结构核对、00:28 单次 SDK 开发读取。Go 1.25.0、Darwin arm64、`GOWORK=off`、`CGO_ENABLED=0`，独立工程本地替换。500 条原报中 2 条明确其他来源，剩余 498 条横跨 2024-07-31 至 2026-12-30 的 242 天。80 组同日，1 组原报时钟文本相同。按一条一页恢复 498 次，独立核对同次原报的编号、栏目、来源、标题、链接、时间原文和上海日期，差异为零。再次对账无新增。此项仅证实本地分页与当前统计新闻索引。真实跨时段持续更新、盘中财经快讯和全市场新闻仍须另有获权来源、逐次新增与异常证据。

<a id="release-overlap"></a>
#### 两次快照完整，续点为何不能前移

2026-12-31 上海时间，独立模块使用[开发提交 1c63f66208bd](https://github.com/SisyphusSQ/guanchao-go/commit/1c63f66208bde5b9f466cd65d01bc4b9b3754b70)，本机 Darwin arm64、Go 1.27.5、关闭 CGO、无本地替换。按 `Server | Scheduled` 对上述栏目分两次各读取一次。两次都是 500 项，其中各有 498 项属于本次范围，各含 80 个同日组和 1 个原报时钟文本相同的组。按同一响应独立解析 XML，逐项核对编号、来源、标题、链接、栏目和两个时间原文，均相符。

| 采集时刻 | 已核发布日期 | 处理结果 |
| --- | --- | --- |
| 06:26:04 | 2024-07-31 至 2026-12-30，共 242 日 | 逐条分页，498 次恢复，重读无新增 |
| 09:55:05 | 2024-08-09 至 2026-12-31，共 241 日 | 有 495 个编号与前次相同。另有 3 个新编号，同时少了 3 个旧编号 |

仅见于前一次的 3 项中，两项早于新窗口首日，另有一项落在交叠日期内。`NewsChanges` 报 `guanchao.ErrTruncated`，消费者拒绝提交新续点。没有该条消失原因的证据。取得可信档案后须先核对交叠区，再决定能否重建基线。不能把 3 个新增编号直接当作一次完整的增量。

[发布日程](https://www.stats.gov.cn/sj/fbrc/ljxxfb/202512/t20251224_1962137.html)列出的 12 月采购经理指数月报计划时间为 09:30。有一个新增编号的日期和标题匹配该期月报。09:55 是实际观察时刻，只能证明此时看到了这条索引，无法从两次观察还原首发时刻。这次也没有核对指标值。

<a id="indicators"></a>
### 全国经济指标

相对 v0.1.0 新增 `nbs.IndicatorEndpoint()`，同一客户端、用途和限频，精确路径为 `CN / macro.indicators / event / online`。`event` 指来源的公告，各序列的统计频率另见下表。一次请求只订阅一次，在内存按 `IndicatorQuery.Points` 的顺序读取独立的序列与自然期末，日期和重复键在联网前校验。

| `Series` | 统计口径与来源 | 数值和单位 |
| --- | --- | --- |
| `CPIYoY`、`CPIMoM` | 全国当月居民消费价格，分别与上年同月、上月比较。[2025 年 1 月](https://www.stats.gov.cn/sj/zxfb/202502/t20250209_1958646.html)、[2026 年 11 月](https://www.stats.gov.cn/sj/zxfb/202612/t20261209_1966050.html) | 百分值 |
| `PPIYoY`、`PPIMoM` | 全国当月工业生产者出厂价格，比较期同上。[合报](https://www.stats.gov.cn/sj/zxfb/202502/t20250209_1958645.html)、[由降转涨](https://www.stats.gov.cn/sj/zxfb/202604/t20260410_1963263.html)、[与购进价格分别报告](https://www.stats.gov.cn/sj/zxfb/202612/t20261209_1966049.html) | 百分值 |
| `ManufacturingPMI`、`NonManufacturingPMI` | 制造业采购经理指数、非制造业商务活动指数，月频，经季调。[2025 年 1 月](https://www.stats.gov.cn/sj/zxfb/202501/t20250127_1958493.html)、[2026 年 11 月](https://www.stats.gov.cn/sj/zxfb/202611/t20261130_1965955.html) | 百分值形式的指数水平，临界点 50% |
| `GDPCurrent`、`GDPYoY` | 年初至季末累计，分别为现价总量、按不变价格计算的同比增速。[前三季度](https://www.stats.gov.cn/sj/zxfb/202610/t20261019_1965618.html)、[全年初核](https://www.stats.gov.cn/sj/zxfb/202601/t20260119_1962330.html)、[最终核实](https://www.stats.gov.cn/sj/zxfbhjd/202612/t20261228_1966164.html) | 人民币亿元、百分值 |

`Definition` 标明系列、指标、频率、当期或累计、比较方式、季调及 `Base`。价格指数编制基期按[2020 年基期](https://www.stats.gov.cn/zs/tjws/zytjzbqs/gyscz/202411/t20241127_1957590.html)和[2025 年轮换说明](https://www.stats.gov.cn/sj/zxfbhjd/202602/t20260211_1962589.html)区分 2021–2025 和 2026–2030 两轮。不能据此自动换基或跨口径相减。CPI、PPI 和累计 GDP 的季调标记为未说明。`0.6` 表示 0.6%，下降取负，明示持平为零。不会以涨跌幅的变化、上月值、购进价格或修订幅度代替当期率。

`Period` 区分当月和累计。GDP 初值按国民经济运行新闻稿明文取数，年度核实与修订按独立公告取数。RSS 中季度初核结果表可能丢失列分隔，不拼拆数字，也不把年末累计当作第四季度单季值。`Selected` 是本期最新可见公告，`Earlier` 为同一统计期可见的旧公告。每版保留来源编号、类别、上海发布日期和带单位数值。`Meta.Coverage.Dates` 按请求期末标记，`Collected` 是本次采集时间。

[指标示例](../../examples/nbs/indicators/main.go)默认离线检查。选择 `Latest: true` 或指定 `AsOf`，两者互斥。下例按 2026-12-20 截点查看 2025 年 GDP，排除 12 月 28 日最终核实。去掉 `-asof` 查看当前版本。两次在线调用之间至少间隔一分钟。

```sh
go run ./examples/nbs/indicators -online -asof 2026-12-20T12:00:00+08:00
```

- `AsOf` 只按本次订阅中仍保留的各版公告发布日期筛选。发布日内返回 `model.ErrTimeUncertain`。不能证明首次精确可知时间、历史订阅快照或同一编号从未改稿。历史截点早于已知首发时返回 `macro.ErrUnpublished`。
- `macro.ErrPeriod` 表示当前订阅缺该期，`macro.ErrArchive` 表示仅有后版 GDP、缺首发，后版明确的数值仍可随部分失败返回。`macro.ErrMissingValue` 表示缺少所选数值或不支持对应表述。`guanchao.ErrKeyConflict` 标记同号异文，`model.ErrVersionConflict` 标记无法排序的同日版本或冲突首发。未知序列和非法期末分别检查 `macro.ErrUnknownSeries`、`macro.ErrFrequency`。
- 每项 `Failure.Object` 是序列名，`Coverage.Dates` 给出期末。请求中存在任何缺口均不声明完整。格式变更时须复核原报和样本；已滚出订阅的历史需要另有授权的逐版档案。传输错误与拒权处理同发布索引。不会切换到数据库、转载页或账户产品。

### 自备日程

`macro.ReadICalendar` 只读取调用方有权处理的一份 [RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html) 日程，可参见[独立示例和回放测试](../../macro/ical_test.go)。文件上限 8 MiB，UTF-8，仅一份 `VERSION:2.0`、非重复 `VEVENT` 的日历，方法省略或 `PUBLISH`。支持折行、原始 `UID`、`SEQUENCE`、`STATUS:CONFIRMED`（或省略）、`STATUS:CANCELLED` 及下列开始时间。

| 输入 | 时间含义 |
| --- | --- |
| `DTSTART;VALUE=DATE:20240307` | 发布地自然日，只有日期 |
| `DTSTART:20240307T140000Z` | 明确的 UTC 时间 |
| `DTSTART;TZID=America/New_York:20240307T090000` | 时区须与传入的发布地一致。回拨重叠小时请提供 UTC 证据，春季跳过的本地时刻拒绝 |

不展开重复规则、嵌套组件或自定义时区，不处理无时区的浮动时间、暂定状态或会议邀请。重复 UID 或不能解析的计划使该快照失败，不将空白文件或消失的条目认作取消。

调用方应为每个快照传入可证明的 `known`，不能直接拿 `DTSTAMP` 或预定时刻代替。以相同 UID 比对各版 `Plan.Sequence` 与 `Planned`，排除倒退和冲突，将有效的 `Plan.Notice` 按可见顺序装入同一 `macro.Event.Notices`。有新日期时按新计划呈现，只有来源明确通知延期才标 `macro.Delayed`。取消且无日期须有旧计划。明确指定 `Key` 和期末 `End`，由 `macro.NewCalendar` 连接同一序列的实发和修订。尚未公布时没有实际记录，真实零值则有带单位的零，不能相互替代。

### 开发核对和缺口

2026-12-30 上海时间，Darwin arm64、Go 1.25.0、`GOWORK=off`、`CGO_ENABLED=0`。本机独立工程以本地替换接入开发树，结论限开发验证。

- 22:43–22:46 三次低频订阅检查。首读在 2 MiB 主动截断，不作完整证据。后续完整 XML 为 4,512,018 字节、500 项。22:50 单次 SDK 取数发现 2025 年 1 月 PMI 早于月末的真实反例。分开处理统计期和发布日后，22:51:31 再次订阅一次，四类共 99 项，发布日期 2024-07-31 至 2026-12-28。CPI、PPI、PMI 各 29 项，GDP 季度初核 9 项、年度最终核实 2 项、修订 1 项。对照同次 XML 的编号、两个时间原文、上海日期以及投影到纽约是否跨日，99 项均相符。没有独立全市场分母。当天 5 次请求间隔都超过一分钟。
- 22:41 对美国劳工统计局[官方日历](https://www.bls.gov/help/hlpiCAL.htm)单次匿名请求收到 HTTP 403 即停，同站 RSS 未试。自动日程和实时报表未验。须先重新核实该产品的访问条件，或以合法自备日历独立核对。离线协议测试不能代表已接入该供应商。
- 真实个人服务器多日期持续消费、无本地替换的独立模块、真实未来日程及连续修订证据另验。仅限明确列出的四类报告标题，变更后须重新核对取样。
- 全国指标于 23:13、23:16 两次读取结构，23:25、23:27 各一次 SDK 独立工程本地替换开发验证。后一次从 500 项中核对 195 个请求点，其中 193 个有值，另外返回 4 个旧版值。2024-07 至 2026-11 六个月频序列各 29 期，GDP 两条序列各 9 季，另有 [2023 年修订](https://www.stats.gov.cn/sj/zxfb/202412/t20241227_1957915.html)现价总量。2024 和 2025 年各含初核及最终核实。对照上列公报及 [2024 年初核](https://www.stats.gov.cn/sj/zxfb/202501/t20250117_1958332.html)、[2024 年最终核实](https://www.stats.gov.cn/sj/zxfb/202512/t20251226_1962144.html)的 23 个数值相符。三个缺口分别为 2023 年 GDP 缺初值、修订公告未给同比和 2010 年 1 月 CPI 不在订阅。首项同时有后版值。历史截点边界另用受控输入核验，未据此声称已取得完整历次版本或个人服务器验收。

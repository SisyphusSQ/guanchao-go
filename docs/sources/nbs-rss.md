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

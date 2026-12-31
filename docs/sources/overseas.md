# 港美股票及指数日期级报价

## <a id="ashareapi"></a>AShareAPI 匿名单票

相对 v0.1.0 新增 [OverseasEndpoint](../../ashareapi/overseas.go)。本人接受[条款](https://ashareapi.com/terms/)和[免费档](https://ashareapi.com/pricing/)条件后，显式选择 `ashareapi.OverseasQuote` 与 `admission.PersonalResearch`。仅限本人非商业研究，允许本地、个人服务器和后台低频自用，不得转发、商业使用或向第三方展示。未核长期留存，示例不保存响应。不能从本产品推导其他渠道、收费档或任意境外标的的权限。

| 来源代码 | SDK 常量 | 产品及原价口径 | 日历与时区 |
| --- | --- | --- | --- |
| hk00700 | Tencent | 腾讯控股，港元/股 | HK、XHKG、Asia/Hong_Kong |
| usAAPL | Apple | 苹果，美元/股 | US、XNAS、America/New_York |
| usDJI | DowJones | 道琼斯工业平均指数，点 | US、US_INDEX、America/New_York |
| usIXIC | NasdaqComposite | 纳斯达克综合指数，点 | 同上 |
| usINX | SP500 | 标普 500 指数，点 | 同上 |

[产品清单和字段](https://ashareapi.com/docs/endpoints/quote/)明确三个指数代码，未将 `usSPX` 作为别名。腾讯按[港交所双柜台安排](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/SEHK/2023/ce_SEHK_CT_071_2023.pdf)区分 00700 和 80700。[苹果投资者关系页](https://investor.apple.com/stock-price/)可核对 Nasdaq 的 AAPL。指数的 `Venue` 与币种均为空，`US_INDEX` 只在传入的自备日历里使用。未承诺其他主要市场指数。

匿名脚本不传 Key，每个请求只查一票，接口说明与通用 FAQ 的多票表述不同，取更窄范围。按每分钟 2 次、每次 30 行、每日每 IP 2,000 次及 2,000 行两种上限共同控制。客户端的各产品共享串行发送、至少 35 秒间隔及 24 小时预算。调用方另行统筹同一出口与不同客户端的总量。拒权或限流停止，按 `model.ErrUnauthorized`、`model.ErrRateLimited`、`model.ErrQuota` 处理，先核实权限、额度或等待时间。没有自动提额、续费、重试、换源或批量抓取。

[示例](../../examples/ashareapi/overseas/main.go)默认只做离线检查。已确认用途和可用额度时，`-online` 发出一个请求。`-calendar` 可选，传入获权的日历 JSON，顶层 `Info` 与 `Days` 分别是 `calendar.Info` 和 `[]calendar.Day`。日历需覆盖查询日及回溯经过的各个当地自然日，包括休市和临时变更。不能从报价是否存在推定开市。

```sh
go run ./examples/ashareapi/overseas -symbol usINX
go run ./examples/ashareapi/overseas -symbol usAAPL -online -calendar ./my-xnas.json
```

### 结果与时效

每行保留来源 `date` 和 `last`。同一批按日期倒序排列，完整只指本次有限响应中的行。`Meta.Collected` 和 `Received` 是本次获取时刻。`Echoed=false` 表示响应未回显标的，只能按单票请求关联。`Upstream=multi` 没有说明原始交易场所数据链。未核实境外品种量额单位、复权与特定时段归属，不套用沪深乘数或从前一行构造昨收。

匿名产品按约五分钟刷新。`Delivery=delayed`，`Meta.Delay` 未知。`RefreshInterval` 不是实测行情年龄。`ServiceAge` 从供应商上次取数成功起算。须同时检查 `ServiceStale`、`Degraded`、`Reason` 与 `RetryAfter`，原因只展示公开类别。即使数据行完整，也不能据此认定数据新鲜。服务明确返回 `rate_limited` 或 `upstream_rate_limited` 时，保留可用的缓存行及 `model.ErrRateLimited`，停止继续请求。没有实际成交时刻或独立盘前、盘后和夜盘价格。

空响应不能当成已证实休市。指定日期缺值、非法金额、重复日期，分别以 `model.ErrNotCovered`、数据或格式错误、`guanchao.ErrKeyConflict` 标识。按 `Failures` 查看品种和日期，同批有效行仍可用，部分成功返回 `model.ErrPartial`。错票、结构异常或传输不完整时不能按完整数据使用。

### 上海晨报截止时刻

[LatestRegular](../../ashareapi/overseas_hours.go)接收同次查询结果、日历和绝对截止时刻。在目标市场时区确定截止时已结束的最近常规交易日 `Expected`，并列出常规结束边界 `End`。只看 `calendar.Continuous` 和 `calendar.ClosingAuction` 的最后一个结束边界。午休、开盘前、盘后及跨午夜的延长时段单独标记，不能把延长交易也标成常规连续交易。香港随机收市未获实际结束时刻时，用最晚边界。

- [港交所证券时段](https://www.hkex.com.hk/Services/Trading-hours-and-Severe-Weather-Arrangements/Trading-Hours/Securities-Market?sc_lang=en)与 [2026 年节日前夕通告](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/HKSCC/2026/ce_HKSCC_CLR_047_2026.pdf)表明，12 月 24、31 日没有下午场。适用收市竞价时，半日市保守边界为 12:10，全日为 16:10，不能当作精确成交时刻。
- [Nasdaq 交易日历](https://www.nasdaq.com/market-activity/stock-market-holiday-schedule)常规交易美东 09:30–16:00，2026 年 12 月 24 日提前至 13:00 结束。[延长时段调整](https://www.nasdaqtrader.com/TraderNews.aspx?id=ETA2026-77)于 2026 年 12 月 6 日生效。夜盘可能从交易日前一自然日开始，按日历归属，不能按上海日期拼接。美东常规 16:00 在夏令时和冬令时分别是次日上海 04:00 和 05:00。
- 对三个指数，`US_INDEX` 表示用美股常规时段定位日期。指数发布与后续修正单独处理。例如[纳斯达克综合指数方法](https://indexes.nasdaqomx.com/docs/methodology_comp.pdf#page=3)保留收市后的修正窗口，不能把常规市场结束时点当作指数定稿时间。

日历必须是当时可知的版本。缺日、尚未公布或缺场次时返回对应日历错误，不跳过缺口。获取时刻晚于截止时刻返回 `model.ErrTimeUncertain`。若供应商给出缓存年龄，还要检查上次取数是否已到结束边界。来源标旧、降级或未取得预期日期的有效记录时返回 `model.ErrNotCovered`，并在有证据时保留对应或旧日 `Price` 和原始日期。不要把盘中取得的快照在收市后改称收盘。即使日期一致且无已知异常，`Price` 仍是日期级延迟原报。

### 开发核对

上海时间 2026-12-30 23:57:52 至 12-31 00:00:17，个人服务器脚本单票请求 5 次，相邻间隔均超过 35 秒。HTTP 200，均未带缓存标旧和降级标记，各 30 行。港股窗口 11 月 18 日至 12 月 30 日，其余四票 11 月 17 日至 12 月 30 日。12 月 25 日均缺，11 月 26 日港股有记录、美股四票没有。五票最新日期均为 12 月 30 日，取数时美股仍在盘中。仅核实来源日期窗口及字段形态，不以此代替主线独立消费或证明完整交易日历。

### 晨报前按已结束时段选取

以下采用上海时间、本人服务器非交互运行、Darwin arm64、关闭 CGO、独立 Go 模块、无本地替换。每次按单票取 `hk00700`、`usAAPL`、`usINX`、`usDJI`、`usIXIC` 五种产品中的一项。仅记录核对结果，不提供原始价格。

2026-12-31 00:20:17–00:22:42，[开发提交 244e77d585c7](https://github.com/SisyphusSQ/guanchao-go/tree/244e77d585c725cb364d297971fd5cba10454d4c)，Go 1.25.0。150 行日期和价格与原报相符，五次将截止点放在取得前均遭拒。五票最新行都写 12-30，香港最近结束为当日 16:10 的计划上界。纽约尚在常规时段，美股和三指数均选当地 12-29，结束边界为上海 12-30 05:00。

五票均有 12-24、无 12-25，11-26 只有港股有行，与[香港证券市场假期](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/SEHK/2025/ce_SEHK_CT_075_2025.pdf)和[美股日历](https://www.nasdaq.com/market-activity/stock-market-holiday-schedule)相符。无行的其他日期仍须查日历。

### 美股常规收盘后的复查

同日另用 [1c63f66208bd](https://github.com/SisyphusSQ/guanchao-go/tree/1c63f66208bde5b9f466cd65d01bc4b9b3754b70) 和 Go 1.27.5。在 05:05 的股票、05:20 的指数及 06:45 的港美晨报核对中，每组首票（`usAAPL`、`usINX`、`usAAPL`）都在约 60 秒后以 `transport` 结束。后两次记录显示域名解析和建立连接成功，TLS 握手未完成。三次均未收到 HTTP 状态，每组余票停止。不能把它们记作空集、限流、拒权或行情停更。

截至上海 06:46，07:30 晨报仍缺少纽约 12-30 常规结束后取得的实报。00:20 的盘中行不能事后升为完整收盘行。恢复后须以实际取得时刻另选截止点，仍按交易所时区和已核日历检查，不补写较早晨报的可见范围。

### 半日、夏令时和停更

下列是独立的离线日历复算，未在这些时刻实发。用上述开发提交和 Go 1.27.5，分别给定常规结束前一秒、恰到结束、过早取得、缓存过早、降级、截止早于采集六种情形。四个美国产品各七日，共 168 项，均按预期返回日期或缺口。日历及 `LatestRegular` 的实现与后续工作台取数版本一致。两版在线解码存在变化，实际请求按各自版本记账。

| 当地日期 | 上海常规结束边界 | 核对依据 |
| --- | --- | --- |
| 纽约 2026-03-06、11-02、12-28 | 次日 05:00 | [美国标准时间和夏令时规则](https://www.nist.gov/pml/time-and-frequency-division/popular-links/daylight-saving-time-dst) |
| 纽约 03-09、10-30 | 次日 04:00 | 从当地时区换算，不能固定减 13 小时 |
| 纽约 11-27、12-24 | 次日 02:00 | 美股提前至当地 13:00 结束 |
| 香港 12-24、12-31 | 当日 12:10 | 按[半日市公告](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/HKSCC/2026/ce_HKSCC_CLR_047_2026.pdf)及收市竞价时段取最晚界限，圣诞节次晨回看前一交易日及 31 日午间各核一项 |

夏令时、香港半日和缓存过早按日历及受控数据检验。停更时须保留原报日期和失效原因。不能由日期匹配推断分钟时效、夜盘成交、香港实际随机结束时间或三个指数的定稿时间。

## <a id="tickflow"></a>TickFlow 港美股票日线收盘价

[免注册服务](https://docs.tickflow.org/zh-Hans/quickstart)提供历史日线。[市场与代码](https://docs.tickflow.org/zh-Hans/sdk/python-quickstart)及[使用授权与时间标签](https://docs.tickflow.org/zh-Hans/faq)限定本次接入范围。本人非商业研究可在本人设备或个人服务器按共享出口每分钟 60 次的上限调用。使用可信、无凭据、单跳的传输，显式指定 `admission.PersonalResearch`，支持 Local、Server、Scheduled。同一客户端串行且至少间隔一秒，不重试。跨进程另行统筹，遇拒权、限流即停。个人留存限本人控制的设备，不对外转发原始资料。

| `Market` / `Venue` / `Code` | 来源代码 | 当地日历 | 每股原价 |
| --- | --- | --- | --- |
| HK / XHKG / 00700 | `00700.HK` | Asia/Hong_Kong | 港元，不含 80700 人民币柜台 |
| US / XNAS / AAPL | `AAPL.US` | America/New_York | 美元 |

`tickflow.NewOverseasHistoryClient` 仍只登记上表两只股票。自选请用 [`tickflow.NewOverseasWatchlistClient(config, confirmed, options...)`](../../tickflow/overseas_history.go)，传入非空的 `map[model.InstrumentID]model.Currency`。新客户端只使用创建时的名单，不附加默认股票。

- 香港限 `HK:XHKG:stock` 港元普通股，五位数字代码保留前导零，排除 8 字头人民币柜台。
- 美国限 `US:XNAS:stock` 或 `US:XNYS:stock` 美元普通股，本地代码只接受大写英文字母。两所都使用 `.US`，同一代码在一份名单内只能登记一个场所。日历按各自场所提供，时区均为 `America/New_York`。

调用方须独立核实查询期间的证券身份、场所、币种和代码有效期。来源的 `.HK`、`.US` 后缀不证明这些信息。名单为空、标识或币种超出上述范围、跨场所重码时，构造函数返回 `model.ErrInvalidRequest`。两种客户端共用 [overseas.ReportedCloseEndpoint](../../overseas/close.go)。每次按一个完整证券标识发一次[日线查询](https://docs.tickflow.org/zh-hans/api-reference/k线数据/批量查询-k线数据)，显式 `period=1d`、`adjust=none`。不含指数、实时、盘前或盘后独立报价。

1. [示例](../../examples/tickflow/overseas/main.go)默认使用自编日历离线检查。换成与所选证券场所、时区相符的已核日历 JSON（同上方 `Info`、`Days` 结构）并确认额度后才加 `-online`。
2. `overseas.LatestRegular(cal, at)` 按当时可知的日历定位最近已结束常规时段的日期和结束边界。与 AShareAPI 共用上面的连续交易、收市竞价及延长时段区分规则。上海冬季 07:30 是纽约前一日 18:30，常规时段已结束，日线可能仍缺。香港半日市应列出适用的收市竞价，不能只用中午连续交易结束时刻。
3. 把选中日期传入 `overseas.CloseRequest{ID: id, Days: []model.Date{day.Date}, Calendar: cal}`。也可传严格递增的多个当地交易日。请求前核对每个指定日，休市或常规时段未结束报 `model.ErrNotCovered`，缺日、未公开或场次不明保留相应日历错误。按当地首日零点至末日次日零点前一毫秒查询，用自然日数加一检查截断，上限 10,000。只核对指定日期，跳过中间未选日期。
4. 分别检查 `Records`、`Failures` 和错误。空数据对象表示未覆盖，证券键下缺指定日或收盘列该日为空时保留 `overseas.ErrMissingClose`，不沿用旧价。重复日不选其一，触顶保留 `guanchao.ErrTruncated`。有部分有效行时仍可逐日核对。

```sh
go run ./examples/tickflow/overseas -symbol AAPL.US
go run ./examples/tickflow/overseas -id US:XNYS:stock:KO -currency USD
go run ./examples/tickflow/overseas -id HK:XHKG:stock:09988 -currency HKD
go run ./examples/tickflow/overseas -symbol 00700.HK -calendar ./my-xhkg.json -online
```

`TimestampMS` 必须是来源交易日的当地零点。`RegularEnd` 是日历边界，实收时按可见安排再核。`Received` 与 `Meta.Collected` 是本次取得时刻，晚于晨报截止的行不得补到该期。价格取 `Close`，仅标未复权和 `stock.Provisional`，没有首发时刻、实测延迟、定稿保证或独立的延长时段成交范围。AShareAPI 的 `last` 另留原报，复权与成交范围不明时不能按数值差宣称报价错误。两个客户端不自动互换，后来的日线不能恢复早先缺失的报价。

上海 2026-12-31 10:34，独立于 SDK 的匿名同批字段核对取得港股 6 行、美股 5 行，七列各自等长。10 月 30 日和 11 月 2 日的纽约零点偏移分别为 −04:00 和 −05:00，香港均为 +08:00。共用请求上界在纽约 11 月 5 日零点前一毫秒，已包含香港 11 月 5 日零点。两地行数差不能据此判作缺报。[受控用例](../../tickflow/overseas_history_test.go)另核跨夏令时、纽约当日收市、香港半日和缺价。这次只核接口字段。

同日上海时间 10:49:29–10:49:37，在个人服务器以[开发提交 2356ccde104e](https://github.com/SisyphusSQ/guanchao-go/tree/2356ccde104e4d606dd4f39708a2dbbba915a073) 非交互查询。独立 Go 模块无本地替换，使用 Go 1.27.5、Darwin/arm64，关闭 CGO。分别查询腾讯港元柜台和苹果，每只发一次请求，各取得当地交易日 2026-10-30 和 11-02 的两行。四行的当地零点标签和收盘价均与同一响应的独立解析相符，分别按港元、美元保留未复权暂定值。

按输入日历，香港两日的收市竞价最晚结束时间均为上海当日 16:10。纽约常规时段结束换算为上海次日 04:00、05:00，跨越夏令时切换。此次是历史回查，不能证明晨报截止前已取得这些价格，也不能回填当天 07:30 的晨报。

# 股票周线、月线与分钟线

[`stock.QueryBars` 和 `stock.Aggregate`](../stock/bar_query.go)分别查询原生数据和显式合成结果。可用于调用方有权在本机处理的未复权股票记录。[TickFlow](tickflow.md) 可免注册查沪深人民币 A 股未复权历史日线和完整周月线。**分钟线支持自备数据和本地合成，尚无获准的内置分钟源。**

## 免注册核对一个月

[示例](../examples/publicbars/main.go)默认不联网。确认满足 [TickFlow 个人研究条件](sources/access.md#tickflow)并核实示例证券后，执行 `go run ./examples/publicbars -research`。从本机匿名请求一次原生月线、一次同源日线。两次请求分别受正常配额和超时限制，不自动换源。

2026-12-30 实查 000001.SZ 的 2024 年 2 月。按[深交所春节通知](https://www.szse.cn/disclosure/notice/general/t20240201_605828.html)核对 2 月 9 至 17 日休市，2 月 4、18 日均为周末休市，2 月 19 日复市。剔除其他周末后，开市日为 1–2、5–8、19–23 和 26–29 日，与[当月市场总貌](https://docs.static.szse.cn/www/market/periodical/month/W020240312338258371497.html)的 15 日相符。代码里的日期只适用于本月。日历核对时刻按运行时记录，不声称提前知道未来停牌或修订。

实查返回一条原生月线和 15 个日线输入。两侧末端均为 2 月 29 日，四价、归一后的股数及人民币金额完全相同，分别保留 `raw` 和 `derived`，均为 `provisional`。另见[沪深首周、深圳整月和未成功的四周窗口](tickflow.md#真实验证范围)。同一来源的两种周期一致不能证明另一家也一致。

## 自备分钟记录的运行方法

使用[自备分钟 CSV](minute-csv.md)可直接映射中英文表头或无表头八列输入，逐段核对一个已结束交易日。该页另列 AKShare 分钟接口的字段差异、权限限制和公开教材的量额差异。

使用自编数据时，工具链与模块缓存已准备好后，在源码目录运行以下命令。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go run ./examples/bars
go test -v ./stock
```

[示例](../examples/bars/main.go)使用自编的分钟记录、周线和日历。两场各 2 分钟，跨午休，第二场推迟到 13:07。首两行是 5 分钟窗口的右端点、参与条数、是否短尾、状态、股数和元。后两行为原生周线与分钟合成周线，依次列出出处、条数、开高低收、股数和成交额。

```text
11:30 2 true final 200 2450.00
13:09 2 true final 200 2400.00
raw 1 12.00 12.50 11.80 12.20 400 4850.00
derived 4 12.00 12.50 11.80 12.20 400 4850.00
```

四个分钟各 100 股，价格为 12、12.50、11.80、12.20 元。两段合计 400 股、4,850 元。单独手写的周线采用相同合成事实，不能据此确认外部来源的时间标签或单位。

## 周期、历史深度与来源

下表中 `BarSeries` 的覆盖取自持有人独立核实的交易日闭区间。SDK 不提供固定年限。以 `src.Depth(id, period)` 读取单证券、单周期的声明，不按首末行反推。实际完整性还要核对缺页、日历、停牌和缺行。各个原生周期分别注册，不把有 1 分钟数据等同于有原生 5 分钟数据。

| 请求周期 | 原生标签 | `Aggregate` 可用输入 | 可选长桥文档列出的 A 股历史起点 |
| --- | --- | --- | --- |
| `Minute1` / `1m` | 分钟区间起点或终点 | 无更细的受支持周期 | 2022-08 |
| `Minute5` / `5m` | 同上 | 1 分钟 | 2022-08 |
| `Minute15` / `15m` | 同上 | 1、5 分钟 | 2022-08 |
| `Minute30` / `30m` | 同上 | 1、5、15 分钟 | 2022-08 |
| `Minute60` / `60m` | 同上 | 1、5、15、30 分钟 | 2022-08 |
| `Week` / `week` | 该周首个或截至查询时末个应报交易日 | 日线或以上任一完整场次分钟序列 | 1999-11 |
| `Month` / `month` | 该月首个或截至查询时末个应报交易日 | 日线或以上任一完整场次分钟序列 | 1999-11 |

外部候选项仅作资料索引。2026-12-29 核对的 Longbridge [周期表](https://open.longbridge.com/zh-CN/docs/quote/objects)列出这些分钟周期、周和月。[历史范围与限制](https://open.longbridge.com/zh-CN/docs/quote/pull/history-candlestick)按 A 股市场给出分钟和长周期的起点，并按账户总资产档位限制最近 3 或 8 个自然年内的分钟历史，另受个股可用历史和账户权限限制。双端日期查询至多返回靠近结束日的 1000 条。文档只将 `timestamp` 描述为周期时间戳，未据此确定沪深个股的起止方向、分场方式或完成标记。上述范围不能外推至任何指定账户、单一标的、北交所或其他来源。[已有适配](longbridge.md)仅覆盖待准入的日线，不能用日线授权推定其他周期已获准。

## 使用自己的记录

1. 将每条记录映射为 [`stock.BarInput`](../stock/bar.go)。`DailyInput` 只复用[未复权量价契约](stock-daily.md)，并不把输入认作日线。保留实际证券、场所交易日、版本、币种、原单位、每手股数依据与 `Final` 或 `Provisional` 状态。`Period` 必须与快照周期一致。
2. 每条输入显式给出 `StartLabel` 或 `EndLabel`。分钟线以 `model.ParseInstant` 解析带偏移的 `At`，必须与实际区间端点相同。右端点可以等于收场时刻。周月线 `At` 留空，使用 `Date` 标记相应交易日。自然周末、日历月末不能替代实际首末交易日。来源只提供未知方向时停止，不从相邻价格猜方向。
3. 用 `stock.NewBarSource(name, series...)` 为每个 `ID` 和 `Period` 提供一个 `BarSeries`。构造时复制快照，`Register(client)` 绑定 `stock.bars`、`MethodCustom`。自有日线另经 `stock.NewDailySource` 注册 `stock.daily`。其他获权 Provider 可通过 `stock.BarEndpoint()` 返回原生页，每页标明出处和覆盖，短页、截断和中断遵守[分页契约](pagination.md)。不能注册内置来源标识或借自定义路径绕过[准入检查](sources/admission.md)。
4. `BarRequest` 指定 `ID`、`Dates`、`Period`、同场所[交易日历](calendar.md)及 `AsOf`。日期闭区间按交易日选取，终点不晚于截止时刻在场所的当地日期。`AsOf` 决定日历版本和已过时间，不能证明上游资料何时公开。回放时须提供当时可见的输入。`Halted` 仅填已确认该证券整日不应有记录的日期及依据编号，见[停复牌](halts.md)。盘中缺报不能据此推断全天停牌。
5. 用 `stock.QueryBars(ctx, client, selection, q)` 查原生值。`stock.Aggregate(ctx, client, selection, q, stock.Minute1)` 明确以 1 分钟为输入，`q.Period` 为目标。日线合成周月时最后一项传 `stock.Day`。不自动选择来源、回退到其他周期、用日线推导分钟路径或把周线拆成跨月数据。

### 时间边界

- 用 MoneyTree、TickFlow 或 SH1 的日线合成周月时，日线自身没有盘中截止时刻。要求上海时区，`AsOf` 不在未来，输入区间末日早于截止时刻的本地日期。把截止当天的完整历史日线用于当天回放会在取数前返回 `model.ErrNotCovered` 和 `ErrBarBoundary`。该限制不会为输入补出历史修订版本。

- 周一至周日为一周，月按公历划分。日历声明范围必须包含首尾完整自然周期，以便识别被截掉的应报日。整周休市不造行，场所开市与个股停牌分别处理。首尾日以外的日期如果均为已知休市或尚未开始的交易日，不算已发生的缺报。
- 每个 `calendar.Session.Period` 左闭右开，从场次实际开始时刻重新划分分钟段。即使两个场次相接也不跨场拼接。非整段的尾部以该场次结束时刻截短，`Window.Short` 为真。按时结束的短段可以定稿。应按来源已确认的竞价、盘后和连续交易口径提供场次，不隐式将集合竞价计入第一分钟或合并跨场数据。
- 分钟标签按绝对时间核对并保留来源偏移。合成结果使用 `EndLabel`，`At` 是计划区间的终点，尚未结束时可晚于 `AsOf`，不能作为最新报价时刻。`Window.Dates` 是所属交易日或自然周月闭区间，`Window.Times` 仅分钟线有值。周月合成的 `Date` 为窗口内截至查询时末个应报交易日，实际参与的末行日期查 `Inputs`。
- 当日没有已知场次时，不能仅凭自然日已开始认定收盘。已开始但尚无值的输入段列在 `Pending`。已结束却缺行的段进入 `Gaps`。来源将尚未结束的区间标为 `Final` 时拒绝这一行，避免把后来的收盘价当作当时可见。仍有未来交易安排的周月、包含临时输入或已知缺口的结果标为 `Provisional`。

### 量价及异常

- 原生结果保留 `OriginRaw`。本地合成结果标为 `stock.aggregate / MethodCompute / OriginDerived`。输入批次出处在 `BarResult.Input`，逐条出处在 `Bar.Inputs`，未单独指定时继承输入批次。`Count` 是不同有效输入行数，原生为 1。只对同一证券、未复权、同币种和同版本的数据聚合。按时间升序取首开、最高、最低和末收，成交量统一为股，成交额统一为原币主单位，十进制精确加总。合成值的 `Source` 和 `Normalized` 均为本地结果。原始手数和换算依据仍保存在参与行。换手率不累加。
- 先看 `error` 和 `Result.Completeness`，再使用可用部分。`Incomplete` 是已知缺口或范围不完整标记，不同于未收盘。参与数为零时不发布价格。已知缺口下的合成值只代表有效子集。使用 `errors.Is` 检查 `ErrBarGap`、`ErrBarAlignment`、`ErrBarConflict`、`ErrBarTerms`、`ErrPriceBasis` 和 `model.ErrPartial`。检查 `Gaps` 的输入周期、时间窗和字段，`errors.As` 可提取 `*stock.BarError`。缺页或日历异常另保留原始 `Result.Failures`。
- `Duplicates` 保留完全重复的多余记录，同段不同记录放入 `Conflicts`，不选其中一条。`ErrBarBoundary` 表示周月请求裁掉了已经发生的应报日。无法将原生周月值逆向裁切，合成值则可保留带缺口标记的部分。日历声明不足返回 `calendar.ErrOutside`，开市日缺场次时分钟查询报告 `calendar.ErrSessions`。取不到所选周期或试图拆大周期时为 `model.ErrUnsupported`，超出来源历史范围为 `model.ErrNotCovered`。

## 验证记录和恢复条件

[手算测试](../stock/bar_test.go)对照五种原生分钟线与更细输入，分别核验 11:27–11:30 和 13:07–13:12 的开高低收、股数和成交额。合成日期覆盖周末、长假、1 月 31 日与 2 月 1 日同周异月及闰年 2 月末。另测公告修订后的场次、未收盘、缺中间分钟、续页中断、错误复权、版本冲突、乱序与同段冲突。合成周线和月线的预期数值来自单独手写的对照表。

## 不同来源的量额差异

在接入前用公开研究接口的单标的结果作独立分析。000001.SZ 在 2024 年 1 月的 22 个交易日，MoneyTree 与 TickFlow 逐日四价和金额均相符，成交股数逐日均不相等。前者减后者为 −42 至 +47 股，累计相差 +161 股。按天取最接近的整手可以重现样本差异，直接舍尾仅能解释 13 天。这个现象不能视作固定换算规则。SDK 不做这样的取整，也不混用两家的日线合成周期。单标的接口没有回传证券代码，正式适配器使用带代码的批量接口，每次指定一个标的。

## 外部周月线对照

2026-12-29，独立 Go 1.23.0 消费端在断网、CGO 关闭条件下使用开发提交 `dbb7381`。手工核查 [FinMind 教程](https://finmind.github.io/tutor/TaiwanMarket/Technical/)公开的台积电 2330 周、月输出和臺灣證券交易所的[四月](https://www.twse.com.tw/exchangeReport/STOCK_DAY?date=20200401&response=html&stockNo=2330)、[五月](https://www.twse.com.tw/exchangeReport/STOCK_DAY?date=20200531&response=html&stockNo=2330)同一窗口日线。采用 `TW / XTAI`、`Asia/Taipei`、新台币、股和原价，不拼接调整价。独立复算首开、最高、最低、末收并加总成交股数和金额。

| 窗口 | `QueryBars` 读取来源周期 | `Aggregate` 由日线合成 | 两份数据逐项比较 |
| --- | --- | --- | --- |
| 2020 年第 15 周 | 1 条，起始交易日 4 月 6 日，6 项原值均保留 | 4 月 6 至 10 日，5 条参与，6 项均与独立复算一致 | 四价相符，股数和金额均为日累计的 2 倍 |
| 2020 年 5 月 | 1 条，首个交易日 5 月 4 日，6 项原值均保留 | 5 月 4 至 29 日，20 条参与，6 项均与独立复算一致 | 四价相符，股数和金额均有差异，比例与周例不同 |

- 教程月键 5 月 1 日为休市日。把它直接作为交易日标签会得到 `ErrBarAlignment`。保留原键，在消费端按月份和完整日历映射至首个应报交易日。原生和合成须按 `Window.Dates` 对齐，不能要求起点标签与末日标签相等。
- 教程同页五个日值与周例也存在上述差异。用未进入 SDK 量额字段的成交笔数另作旁证。逐日合计的两倍减去教程值，股数、金额、笔数三列的周差额均为零，月差额均与 5 月 20 日单日相同。该关系不能确定原因，不能据此改单位或扣除某一日。两次跨源核对均为 **4/6**。
- [周线](https://finmind.github.io/DataQuality/TaiwanStockWeekPrice/)与[月线](https://finmind.github.io/DataQuality/TaiwanStockMonthPrice/)口径说明均含零股、盘后定价及巨额交易。此处 `raw` 表示来源直接给出的周期，发布方也可由日线汇总。按[教材使用说明](https://finmind.github.io/PrivacyPolicy/)仅核对公开示例，未使用会员接口。不能据此判定当前接口有同样差异。

日线资料由金融監督管理委員會證券期貨局／臺灣證券交易所提供，2020 年[盤後資訊・個股日成交資訊](https://data.gov.tw/dataset/11549)，依[政府資料開放授權條款第 1 版](https://data.gov.tw/license)提供。只核对开放字段的事实，未自动下载历史报告或转载行情行。[交易所网站使用条款](https://www.twse.com.tw/zh/terms/use.html)另行适用。

## 尚缺的分钟证据

[TickFlow 免费通道](https://docs.tickflow.org/zh-Hans/quickstart)不提供分钟线。[AlphaKit 免费数据说明](https://alphakit.cn/help/sdk/free-data.html)列出 000001.SZ 和 600519.SH 的样本范围，须注册和确认使用规则。[五分钟示例](https://alphakit.cn/help/research/intraday-monitoring.html)的结束标签不能外推到其他周期。本次未注册或调用这些受限数据。

[码力十足的 1 分钟展示](https://www.maliquant.com/data-share-db_a_stock_1m)列出 000001.SZ 下午收盘前的记录，无法确认复权口径、时间标签方向及量额单位。[准数据网盘举例](https://docs.zhundata.cn/hist-data-cloud.html)中的相邻两分钟也缺少这些证据。不能从另一版本的接口默认值、首末时刻或相邻两条的间距推定。两个片段均未用于正式核对。

有权使用的沪深北未复权分钟原始样本须能核查标的、价格单位、股手倍率、金额、时间戳起止方向及覆盖日期。优先核一组跨午休的完整场次，用 1 分钟输入手算及合成 5、15、30、60 分钟，逐窗口对照量额。另列实际取得的原生周期和历史深度。不得根据周月线反推分钟、以台股样例替代沪深北实证或把合成周期计入原生覆盖。

# 股票周线、月线与分钟线

[`stock.QueryBars` 和 `stock.Aggregate`](../stock/bar_query.go)分别查询原生数据和显式合成结果。仅使用调用方有权在相应环境处理的未复权股票记录。[TickFlow](tickflow.md) 可免注册查沪深人民币 A 股未复权历史日线和完整周月线。[ashareminute](ashareminute.md) 供个人研究免注册读取沪深北公开历史快照的原生 1 分钟记录，在本机合成 5、15、30、60 分钟。

[自编周期示例](../examples/bars/main.go)用 `BarSource.RegisterFor` 明确声明允许在本人服务器定时离线使用。自备日线另用 `DailySource.RegisterFor`。二者都只开放有依据的日期、场所及原生周期，不互相授权。原 `Register` 仍只允许本机。见[使用环境](stock-quotes.md#自备资料的使用环境)。

## 自备周期资料的取得时刻

运行 `go run ./examples/bars`。示例假设自编的四条分钟线和一条周线在 14:30 同批取得，按 15:00 的日历进度处理两个场次。用 `stock.NewCollectedBarSource(name, collected, series...)` 保留这份采集证据，再以 [reconcile.BarPairs](reconciliation.md#history) 核对原生周线与分钟合成周线的四价和量额。两边同源，六项相符不能证明来源独立。

- `collected` 是该批资料实际取得的 `model.Instant`。不知道取得时间时用 `stock.NewBarSource`，不会自动填入公告日、日历截止时刻 `AsOf` 或运行时间。各行取得时间不同应分批处理，或由适配器提供行级 `Meta`。行级出处存在时不借用批次时间。合成结果在 `Input` 及参与行保留依据。
- 原生周、月窗口按日历已结束时，判断取件是否早于最后一个应报日。这个日期会排除休市和有依据的整日停牌。例如周四、周五休市且周三整日停牌，周二是最后应报日。即使来源用周一作日期标签，周一取得的行也会保留为 `Incomplete` 和 `Provisional`，查询错误匹配 `model.ErrPartial` 和 `model.ErrTimeUncertain`。可从 `Inputs` 取原报，`Gaps` 的字段为 `collected`。对账跳过该窗口。
- 日历给出适用场次时，实收还须不早于末场结束。原生周、月取末个应报日的末场，日线合成时核对每个应报日自身的末场。例如当天提前到 13:20 结束，13:20 整满足时间下界，上午收市时收到的值仍不完整。没有场次明细时只核日期，不假设固定收盘时刻。使用前要核对场次是否适用于该证券和来源，尤其是盘后交易。
- 满足时间下界不证明来源已经定稿或在历史截止点可见。进行中的周期继续看 `InProgress`。分钟对账按各输入窗口的结束时刻检查，日线另见[自备日线](stock-daily.md#自备资料的取得时刻)。

## 免注册核对一个月

[示例](../examples/publicbars/main.go)默认不联网。确认满足 [TickFlow 个人研究条件](sources/access.md#tickflow)并核实示例证券后，执行 `go run ./examples/publicbars -research`。从本机匿名请求一次日线、一次同源原生月线。两次请求分别受正常配额和超时限制，不自动换源。另见[个人服务器、跨年周、春节短周与未完周期](stock-periods.md)。

2026-12-30 实查 000001.SZ 的 2024 年 2 月。按[深交所春节通知](https://www.szse.cn/disclosure/notice/general/t20240201_605828.html)核对 2 月 9 至 17 日休市，2 月 4、18 日均为周末休市，2 月 19 日复市。剔除其他周末后，开市日为 1–2、5–8、19–23 和 26–29 日，与[当月市场总貌](https://docs.static.szse.cn/www/market/periodical/month/W020240312338258371497.html)的 15 日相符。示例使用 [cn.Plan](cn-calendar.md) 按截止时刻取当时可见的场所计划，不声称提前知道未来停牌或修订。

实查返回一条原生月线和 15 个日线输入。两侧末端均为 2 月 29 日，四价、归一后的股数及人民币金额完全相同，分别保留 `raw` 和 `derived`，均为 `provisional`。另见[沪深首周、深圳整月和未成功的四周窗口](tickflow.md#真实验证范围)。同一来源的两种周期一致不能证明另一家也一致。

另见[沪市跨周停复牌实测](reconciliation.md#halt-window)。首周开市的 5 天该股全部停牌，原生与合成均无周线。复牌周用 4 个日值，国庆休市前后两周各用 2 个日值。核对窗口时按实际应报日计数。

## 公开快照的分钟核对

[最新单场查询与复核](minute-sessions.md)使用三地日历，进一步定位北市 819 个分钟缺口和同码日线差异。以下保留首次核对记录。

2026-12-30 用 Go 1.23.0、`CGO_ENABLED=0` 在本机核对 neigezhu 的 [China A-Share Equities 1-Minute OHLCV](https://huggingface.co/datasets/neigezhu/china-a-share-1min-ohlcv/blob/main/README.md)（2026）。[固定版本](https://huggingface.co/datasets/neigezhu/china-a-share-1min-ohlcv/commit/ba589a11534825044fe5a6b84838f50ba8d8d188)总体从 2010-01-04 至 2026-08-07 盘中，适配器最晚选到 8 月 6 日。各股覆盖不同。仅核下表三个单股文件在指定时段的分钟值，沪市文件经内存回放核对，深市和北市通过开发中的适配器直接读取。整合后用 Go 1.27.5、关闭 CGO 实查沪市同一窗口，未传摘要，由 SDK 从首跳核对版本与文件身份。得到相同的 5,280 根常规分钟和 22 条单列，四档逐段六项复算均符。该次不增加独立文件数。只记录核对统计，不附行情。

确认[本人用途、证券、日历和文件核对方式](ashareminute.md)后，在源码根目录运行下例。每次只选择一个标的。省略 `-research` 时不请求行情。

```sh
GOWORK=off CGO_ENABLED=0 go run ./examples/publicminutes -research -symbol 600519.SH
```

| 证券及身份依据 | 核对区间和场所休市安排 | 应报日 | 09:30 单列 | 常规 1 分钟 | 常规缺口 | 5 / 15 / 30 / 60 分钟合成条数 |
| --- | --- | ---: | ---: | ---: | ---: | --- |
| [600519.SH 贵州茅台](https://www.sse.com.cn/disclosure/listedinfo/announcement/c/600519_20010726_2.pdf#page=1) | [2024-01-02 至 01-31](https://www.sse.com.cn/disclosure/dealinstruc/closed/c/c_20231226_5733941.shtml) | 22 | 22 | 5,280 | 0 | 1,056 / 352 / 176 / 88 |
| [000001.SZ 平安银行](https://static.cninfo.com.cn/finalpage/2024-08-16/1220882692.PDF#page=2) | [2024-01-02 至 01-31](https://www.szse.cn/disclosure/notice/t20231226_605108.html) | 22 | 22 | 5,280 | 0 | 1,056 / 352 / 176 / 88 |
| [920002.BJ 万达轴承](https://www.bse.cn/disclosure/2025/2025-08-25/2c1361261fee4c459dfe6a2922e537f5.pdf#page=6) | [2025-07-01 至 07-31](https://www.bse.cn/important_news/200024437.html) | 23 | 19 | 4,701 | 819 | 941 / 314 / 157 / 79，四档各含 1 个不完整窗口 |

### 时间和复算方法

- 按[沪市](https://www.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20180806_4607055.shtml)、[深市](https://www.szse.cn/www/investor/knowledge/stock/deal/t20191204_572383.html)、[北市](https://www.bse.cn/uploads/6/file/public/202111/20211119182131_imqohh30d0.pdf#page=5)交易安排和快照声明的常规时段核对。无时区微秒时间戳按来源指定的 Asia/Singapore 解释，与上海同为 UTC+8。完整日实际有 241 行。其中 09:31–11:30、13:01–15:00 恰好各 120 个整分，均含收场时刻，午后无 13:00。适配器据此将两段映射为右标签，保留全部时刻。发布者没有逐笔界定分钟端点或单列 09:30 的成交范围。
- `Snapshot.At0930` 单独保留这条同日观察。`Missing0930` 报告未见该标签的应报日。沪深在 09:30 四价相同的天数各为 18 和 0，不能一概当作开盘集合竞价或并入 09:31。收盘阶段也需保留原值。按沪、深、北顺序，14:58 有量记录为 5、0、2 条，14:59 均无正量。不能由分钟标签反推出实际成交发生在哪一秒。
- 全部 15,261 根常规原生分钟和 63 条单列观察逐行与文件核对时刻及开、高、低、收、股数、金额，六项均保留，常规分钟无重复和冲突。每个完整交易日独立按右标签分组，例如午前最后一个 5 分钟窗口取 11:26–11:30，午后第一个取 13:01–13:05。首开、最高、最低、末收分别取值，股数和元用有理数加总。合成结果与文件独立复算逐窗 **6/6** 相符的完整窗口依次为 3,052、1,017、508、254 个。仅 1 分钟为来源直接发布的 `raw`，其余四档均为 `derived`。全部是 `provisional`。
- 北交所样本 19 个完整日。7 月 3、4、7 日整日无记录，7 月 8 日缺 09:30 且只见 141 根常规分钟。按未指定全天停牌的日历，缺口为 3 × 240 + 99 = 819。结果为 `Partial`，逐项检查 `stock.ErrBarGap`。四档完整窗口为 940、313、156、78 个。午休前后的完整窗口数，5 和 15 分钟各为 20 / 20，30 和 60 分钟各为 19 / 20。其余每档一个窗口只有部分输入，不计入完整复算。未确定缺口成因，未用日线或其他股票补齐。

### 与同日原价日线对账

另用 [MoneyTree](moneytree.md) 和 [TickFlow](tickflow.md) 分别查沪深两股相同的 22 日。先按 241 条全量取首开、最高、最低、末收并合计股数和元，再用排除 09:30 的常规分钟重算。表中六项为原精度下完全相等的天数，差值为含 09:30 的分钟汇总减对方日线。此项独立核验不包含在上面的单股示例中。

| 样本与日线 | 含 09:30 的开 / 高 / 低 / 收 / 量 / 额 | 不含 09:30 的六项 | 股数差 | 金额差（元） |
| --- | --- | --- | --- | --- |
| 600519.SH × MoneyTree | 10 / 5 / 6 / 13 / 22 / 1 | 2 / 4 / 6 / 13 / 0 / 0 | 0 | −16 至 +30 |
| 600519.SH × TickFlow | 10 / 5 / 6 / 13 / 0 / 1 | 2 / 4 / 6 / 13 / 0 / 0 | −45 至 +44 | −16 至 +30 |
| 000001.SZ × MoneyTree | 0 / 0 / 1 / 2 / 22 / 0 | 0 / 0 / 1 / 2 / 0 / 0 | 0 | −1.50 至 +8.25 |
| 000001.SZ × TickFlow | 0 / 0 / 1 / 2 / 0 / 0 | 0 / 0 / 1 / 2 / 0 / 0 | −42 至 +47 | −1.50 至 +8.25 |

两股均无一天六项与外部日线全部精确相等。含单列观察时，两股与 MoneyTree 的日股数各 22 天相等。两者四价按分显示各有 88/88 项相符，将 MoneyTree 的四价转为 `float32` 后再扩为 `float64` 也各有 88/88 项与快照日汇总相等。三只样本文件在核对日期内的每项价格都可无损往返 `float32`。这只说明样本的精度特征，无法确认底层处理方式。模块保留文件 `float64` 的最短可往返十进制表示，不自动修正价格或量额。

按沪、深、北顺序，成交额为整元的行数分别是 5,302、5,074、756，深市另有 54 行金额不能表示为整数分。零量、零额且四价相同的记录各 39、44、65 行。有量且金额落在“最低价 × 股数”至“最高价 × 股数”以外的记录各 54、107、229 行。其中 09:30 各 13、0、12 行，14:58 各 3、0、0 行，15:00 各 18、20、7 行，其他时刻各 20、87、210 行。保留这些差异，不能用同文件复算一致证明源端成交准确、全市场无缺口或历史已经定稿。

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
- `Halted` 只排除开市日中有整日停牌依据的日期。若所选版本明确休市却列有该股整日停牌，`QueryBars` 和 `Aggregate` 在 `Result.Failures` 按日记录 `calendar.halt`，错误匹配 `calendar.ErrConflict`。休市日不生成分钟线，其他交易日仍可用。包含冲突日的周月线若有记录则标为 `Incomplete` 和 `Provisional`，[周期对账](reconciliation.md#history)跳过该窗口。日历缺报或尚未公布时保留原有缺口，不推断休市。
- 每个 `calendar.Session.Period` 左闭右开，从场次实际开始时刻重新划分分钟段。即使两个场次相接也不跨场拼接。非整段的尾部以该场次结束时刻截短，`Window.Short` 为真。按时结束的短段可以定稿。应按来源已确认的竞价、盘后和连续交易口径提供场次，不隐式将集合竞价计入第一分钟或合并跨场数据。
- 分钟标签按绝对时间核对并保留来源偏移。合成结果使用 `EndLabel`，`At` 是计划区间的终点，尚未结束时可晚于 `AsOf`，不能作为最新报价时刻。`Window.Dates` 是所属交易日或自然周月闭区间，`Window.Times` 仅分钟线有值。周月合成的 `Date` 为窗口内截至查询时末个应报交易日，实际参与的末行日期查 `Inputs`。
- 当日没有已知场次时，不能仅凭自然日已开始认定收盘。已开始但尚无值的输入段列在 `Pending`。已结束却缺行的段进入 `Gaps`。来源将尚未结束的区间标为 `Final` 时拒绝这一行，避免把后来的收盘价当作当时可见。按日历尚未结束的区间标为 `InProgress`。这类区间、包含临时输入或已知缺口的结果均标为 `Provisional`。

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

## 其他分钟候选及证据限制

[TickFlow 免费通道](https://docs.tickflow.org/zh-Hans/quickstart)不提供分钟线。[AlphaKit 免费数据说明](https://alphakit.cn/help/sdk/free-data.html)列出 000001.SZ 和 600519.SH 的样本范围，须注册和确认使用规则。[五分钟示例](https://alphakit.cn/help/research/intraday-monitoring.html)的结束标签不能外推到其他周期。本次未注册或调用这些受限数据。

[码力十足的 1 分钟展示](https://www.maliquant.com/data-share-db_a_stock_1m)列出 000001.SZ 下午收盘前的记录，无法确认复权口径、时间标签方向及量额单位。[准数据网盘举例](https://docs.zhundata.cn/hist-data-cloud.html)中的相邻两分钟也缺少这些证据。不能从另一版本的接口默认值、首末时刻或相邻两条的间距推定。两个片段均未用于正式核对。

[咕咕数据分钟接口](https://www.gugudata.com/api/details/stockcnperminute)有[免鉴权演示入口](https://doc.gugudata.com/operations/get_stockcnperminute_demo)。2026-12-30 仅用公开演示核过一次返回结构。单股 20 条、13:25–15:00，六项非空，无法独立核实真值或跨午休场次。未用作原生 5 分钟实证。其他原生 5、15、30、60 分钟输入仍需自备获权记录。

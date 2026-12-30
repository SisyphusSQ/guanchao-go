# 股票盘口、逐笔与分笔

适用沪深北股票。`stock.NewBookSource`、`stock.NewTradeSource` 和 `stock.NewTradeDetailSource` 只读取调用方有权处理的输入，注册为 `model.MethodCustom`。四个端点独立声明。没有自动选源、推送、委托簿还原或模拟成交。内置来源的联网和真实行情权限见[来源审查](sources/access.md)与[准入清单](sources/admission.md)。

| 入口 | 能力与粒度 | 必须有的来源证据 |
| --- | --- | --- |
| `QueryBook` · `BookEndpoint` | `stock.book` · `snapshot` | 盘口报价时刻、披露深度、买卖侧原始档号与价量 |
| `QueryTrades` · `TickEndpoint` | `stock.ticks` · `tick` | 每条为独立实际成交，来源明确的业务时刻与唯一序号 |
| `QueryTrades` · `TradeEndpoint` | `stock.trades` · `trade` | 来源直接报告的时间片分笔或非定时聚合，随记录保存实际粒度 |
| `QueryTradeDetails` · `TradeDetailEndpoint` | `stock.trade_details` · `trade_detail` | 来源标的、交易日、原始时刻和披露字段。无源序号、明确聚合口径或同窗汇总也可读 |

[盘口和成交](../examples/intraday/main.go)与[分笔](../examples/tradedetails/main.go)分别用 `EventSource.RegisterFor` 在个人服务器离线回放自编记录。它只声明当前实例所对应的一个端点。盘口、逐笔、分笔和对照日线需各自确认用途。旧 `Register` 仍只允许本机。见[具体声明](stock-quotes.md#自备资料的使用环境)。

## 按源返回分笔

沪市历史逐笔可用 [SH2 本地文件](sh2.md#sh2)。单日、单证券、单通道读取旧版竞价、盘后固定价或合并消息中的实际成交。量额、通道和交易阶段的证据要求独立于下述教学样本。

先看[四行合成文件](../examples/tradedetails/main.go)。运行 `go run ./examples/tradedetails`，两条时间和数值相同的记录都保留，另一条手数为零，最后一条手数为空。结果缺成交量 1 行，缺成交额 4 行。

### 读取自备文件

1. 确认本人对单证券、单日原件有读取权。调用 [`tradecsv.ReadDetails`](../stock/tradecsv/details.go)，在 `DetailOptions` 填已核实的证券、上海交易日、来源版本及编码。时间支持带偏移的 RFC 3339、上海日期时间或当日时分秒。文件声明的市场、证券、日期和时间必须与请求相符。格式错误返回错误，不交付截断的前半份。
2. `Details.Header` 保留列序，`Rows` 保留行序。逐行访问 `Fields` 读取原文，包括价格变动、五档、未解释的方向等。必须有时刻和可识别的明细字段。仅有周期 OHLC 和统计的表不能用作成交明细。调用方仍需核对文件含义。
3. 按需调用 `stock.NewTradeDetailSource(name, series, file.Rows)` 并注册为 `model.MethodCustom`。按上海时间左闭右开筛选行时刻，`EventSeries.Window` 表示可查询边界，`Gaps` 记录已知断层。对于同一时间的多行、逆序和整行重复，`stock.QueryTradeDetails` 保持来源顺序。

| 字段 | 如何解释 |
| --- | --- |
| `Sequence`、`Count` | 只读取明确披露的源序号、成交笔数或合并笔数。空缺为 `nil`，实报 0 保留。翻页位置、行号、时刻和累计数不能补作源序号。 |
| `Grain`、`Direction` | 零值粒度表示未知。只有有依据时才填粒度。`RawDirection` 保留原始方向，`DirectionUnknown` 表示未确认方向含义，不从价格推主动方。 |
| `Price`、`Volume`、`Amount` | 未映射列为 `nil`，空单元格为 `model.MissingEmpty`，实报零有非空 `Number`。价格是每股货币主单位，最新价不代表每笔成交价。手数列直接按手，其他量额列须指定源单位，价格或金额须指定币种。不自动换算。 |
| `Missing`、`Total`、`Replays` | `Missing` 统计返回行中未知或缺少各字段的行数。总数只采用来源分页声明，未知为 `nil`。只统计有源序号的同值重放，保留重放行。同序号冲突、已知缺页和声明总数明显不符会同时报告错误，检查 `Result.Failures`。 |
| `CoverageVerified`、`SummaryChecked` | 这两个标记在按源读取时均为 `false`。`Complete` 只描述读取过程，即使已读完所有页也不能推断全市场、全天或原始流水齐全。严格确认和同窗独立核对另走下文的 `QueryTrades` 与 `CompareTradeWindow`。 |

### 本机直连一只股票

[公开教学文件](sources/access.md#ddbsample)只覆盖 **2013-01-04**。本人确认适用非商业学习条件、证券身份和代码后，才可运行 [publictrades](../examples/publictrades/main.go)。无参数时不联网。示例可选 `000001.SZ` 或 `600519.SH`，仅打印范围、计数和未核实项。

```sh
go run ./examples/publictrades -research -symbol 000001.SZ
```

```go
client, err := ddbsample.NewClient()
if err != nil {
    return err
}
sel := guanchao.Selection{
    Source: ddbsample.Source, Method: model.MethodOnline,
    Use: admission.PersonalResearch,
}
out, err := stock.QueryTradeDetails(ctx, client, sel, ddbsample.Window(id))
```

[`stock/ddbsample`](../stock/ddbsample/client.go) 只注册沪深人民币 A 股候选代码段的明细路径。单证券单日，缩小 `Times` 只筛选返回行。一次取数在内存读 ZIP 目录、目标文件头及目标成员，检查分段响应、固定目录 SHA-256、解压长度和 CRC。目录摘要为 `eba85651eb178f22a7588666041c371352e4160fbc270ef97a8148b1e78b861f`。同一客户端串行，相邻请求至少间隔一秒，一次下载含排队最多 90 秒。不得并发创建客户端绕过限频。未授权、限流、成员缺失和版本内容异常分别报告权限、限流、未覆盖和协议错误。无重定向、全包回退、落盘或转发。实测见[样本核查](#dolphindb-教学样本核查)。

## 离线示例

```sh
go run ./examples/intraday
```

[可运行示例](../examples/intraday/main.go) 构造一个只开市一分钟的合成市场。五档买盘、卖侧明确为空。两笔成交发生在同一秒，按来源序号倒序分页，读取后分别返回第 21 和第 22 笔。第一笔没有方向证据，第二笔明确为主动卖出。独立编写的日线为 200 股、2000 元，核对两项差异都为零。

```go
q := stock.TradeRequest{
    EventWindow: window,
    Grain: stock.TradeGrain{Kind: stock.TimeSlice, Interval: 3 * time.Second},
}
r, err := stock.QueryTrades(ctx, client, selected, q)
for _, row := range r.Result.Records {
    v := row.Value
    fmt.Println(v.Sequence, v.At, v.Grain, v.Direction, v.Volume.Normalized.Number)
}
for _, f := range r.Result.Failures {
    fmt.Println(f.Object, f.Coverage.Times, f.Err.Kind)
}
if err != nil {
    return err
}
```

## 本地分笔 CSV

此节说明**严格分笔**。只需按源读取时请用上面的 `ReadDetails`。

[分笔示例](../examples/tradecsv/main.go)用两条合成记录演示文件导入、查询和同一时间窗内的独立核对。执行 `go run ./examples/tradecsv`，同秒发生的两条非定时分笔按来源序号 41、52 返回，各合并 2 笔和 3 笔。合计股数与独立汇总一致，成交额少 1 元。示例和导入器都不访问网络。

将有权使用的**来源原生分笔**按下表整理为 CSV，一份文件只含同一标的、交易日、序号空间和真实粒度。表头按列名匹配，顺序不限。不要加入其他列或合计行。默认 UTF-8，允许 BOM，可用 `Options.Encoding` 选择 `table.GBK` 或 `table.GB18030`。

| 列名 | 规则 |
| --- | --- |
| 交易所、证券代码 | 必填。`XSHG`、`XSHE` 或 `BJSE`，代码保留前导零，两者均须与窗口声明一致 |
| 源序号、时间 | 必填。源端唯一正整数和带时区的 RFC 3339 业务时刻，保留小数秒。不能补编序号 |
| 成交价、成交量 | 必填。未复权的每股价格和本条实际成交量。价格用货币主单位，成交量单位选股、万股或手。按手报告时另填每手股数 |
| 成交额 | 可省略。有列时用 `AmountUnit` 声明单位，保留空值，不用价格乘成交量回填 |
| 方向 | 可省略。接受 `buyer_initiated`、`seller_initiated`、`up`、`down`、`neutral`、`unknown`，空值按未知处理。不能直接把涨跌、买卖盘性质或未经说明的 B/S 解释为主动方向 |
| 合并笔数 | `Grouped` 必填，须为至少 2 的实报笔数。`TimeSlice` 可留空或填来源报告的正整数。零笔的报价不能作为成交 |
| 区间结束 | 仅用于 `TimeSlice`。来源明示固定时长时可省略。若有值，须为左端时刻加 `Grain.Interval` |

`tradecsv.Read(r, opts)` 接受 `io.Reader`，不关闭输入。用 `Source` 标记出处，`Series` 声明核实的范围、版本、时间精度、缺口和页大小。显式指定 `Grain`、`Basis`、`Currency`、`VolumeUnit` 及适用的倍率和金额单位。表头、行宽或字段解析失败时不注册文件前半段。将返回的来源用 `Register` 注册后，选 `model.MethodCustom` 并调用 `stock.QueryTrades` 核对价量、方向、乱序、重放、冲突和覆盖。解析成功不表示来源完整。

## 来源和时间口径

`EventSeries` 对应一个标的、交易日和版本。每个来源名在同一客户端的同一场所和能力路径只能注册一次。需同时注册不同标的或不同分笔间隔时，使用独立来源名，或在调用方适配器内按请求精确分派。`PageSize` 为正的每页记录数。`Window.Times` 是外部可查询范围，`Gaps` 写其中已知未覆盖的时间段，均按左闭右开处理。窗口不得跨上海时区的自然日。要包含落在收盘时刻的记录，窗口右端必须晚于该记录。

`Event.At` 必须是来源业务时刻，保留原始偏移和小数秒。`Precision` 是来源实际时间精度，可注明 `model.PrecisionUnknown`。仅有日期无法查询日内事件。`Collected` 和 `Delay` 分别保留已知采集时刻和来源声明的延迟，未知时留空。每条记录的 `Meta` 保留实际出处。不能从采集时间推算成交或报价时刻。

下列序号、换算和粒度约束适用于盘口与严格成交。按源读取不套用这些条件。

- `Basis` 仅接受明确未复权的原价。价格和金额归一至货币主单位，成交量和挂单量归一至股。原始为手时由 `Lot` 明确每手股数，万股按 10000 股换算。`model.Conversion` 保留来源值、单位、币种和实际采用的换算依据。
- `Version` 是这一序号空间的公开版本名。多帧盘口和成交必须有来源提供的唯一正整数 `Sequence`，不能使用到达顺序、时刻、行号或排序后的名次代填。仅一帧盘口没有序号时可留零。多个频道或日内重置的序号分别核对，不能混入同一窗口。
- `Tick` 的 `Count` 只能为 1 或未提供的 0。`TimeSlice` 的 `Interval` 必须为正，`At` 是分笔区间的左端点。时间片被请求边界截断、在采集时尚未结束或彼此重叠时返回 `ErrSliceBoundary`，不能按秒数分摊。`Grouped` 是非定时合并，必须提供至少两笔的实际 `Count`。汇总价格不用于推导成交额或还原内部逐笔。只有分钟线、报价或分笔时查询逐笔会失败。
- `BuyerInitiated`、`SellerInitiated` 仅用于有明确主动方依据的报告。`Uptick`、`Downtick`、`Neutral` 保留涨跌或中性标签，缺乏方向依据时为 `DirectionUnknown`。禁止根据买卖档、价差、相邻成交或持仓判断主动方。

## 盘口档位

`BookRequest.Depth` 指本次要求的最少档数，`Book.Depth` 是来源声明的实际披露深度，均为 1 至 5。适配超过五档的获权来源时只映射其头五档。`Bids.Levels[0]` 是买一，`Asks.Levels[0]` 是卖一，后续档位按原序号存放。`Available` 只计有有效价量的档数。

| `Level.State` | 含义 |
| --- | --- |
| `LevelQuoted` | 有正的价格和数量，检查 `Price` 与 `Quantity` 的原始及归一值 |
| `LevelEmpty` | 来源明确该档无挂单，填写 `LevelInput{Rank: n, Empty: true}` |
| `LevelMissing` | 深度内未报告或该档异常，价量留空，后面档位不向前补 |
| `LevelUnavailable` | 超出该来源的披露深度，不能认定没有挂单 |

要求的档位缺报或深度不足会返回部分错误，其他有效档位仍可读取。`errors.As` 提取 `*stock.EventError` 能定位序号、字段、买卖侧及档号。档号重复、混用币种、买侧价格不递减或卖侧不递增均有错误。单侧未提供不等于该侧明确为空。即使上下限价格明确，一次盘口最多证明该时刻的订单状态，不能据两帧快照断言盘中开板次数、首末封板时间或间隔内封单金额。

## 翻页和缺口

- [公共查询](pagination.md) 检查游标、页间快照变更、截断及已声明的总数下界。外部适配器需设置上下文截止时间和 `guanchao.WithPageLimit(n)`。末页触及未知上限、缺页或只返回最近若干条时，应报告 `Truncated` 或 `model.Partial` 及失败范围。不能用末行时刻证明请求已完整覆盖。
- `QueryWithTotal` 仅在完整读完且来源声明唯一业务键总数时附带该值。`QueryBook` 和 `QueryTrades` 按同一序号空间复核重放后的唯一条数。少于声明返回 `guanchao.ErrTruncated`，多于声明返回 `model.ErrProtocol`，保留可读行并标为部分结果。同秒不同序号仍分别计数。未声明时不补造总数。
- `QueryBook` 和 `QueryTrades` 按源序号排列，输入乱序记为 `OutOfOrder`。同秒不同序号分别保留，同序号等值重放只计一次并记录在 `Duplicates`。同序号不同内容放入 `Conflicts`，不选胜者。按序号整理后时间倒退返回 `ErrEventOrder`。
- 只有已知在本次筛选后仍连续编号时才填 `Expected` 的首尾闭区间。`SequenceGaps` 标记缺少可用唯一值的区间，包含缺号和冲突导致的不可用位置。未填 `Expected` 表示没有检查连续性。[深交所 STEP 规范第 31 页](https://www.szse.cn/marketServices/technicalservice/interface/P020211013598707245917.pdf#page=31)中同频道委托和成交共享编号。只选成交或单只股票后不可直接套用频道连续性。
- `EventSeries.Gaps` 与请求重叠的部分按实际交集进入 `Failures`，可匹配 `ErrEventGap`。午休、停牌、没有成交或仅仅时间间隔较长均不能证明数据丢失。`Complete` 只表示声明范围内没有发现上报与核验错误，不能证明每一秒都发生过成交或盘口变化。

## 核对同一时间窗

`stock.CompareTradeWindow` 接收 `QueryTrades` 的完整结果和单独取得的 `stock.TradeSummary`。适用于只核对某个时间段的分笔或逐笔。两侧证券、交易日、时间范围、实际粒度和币种须一致。汇总须已完成、未复权，使用股和货币主单位。用 `Reference` 填写可追查的公开依据编号。独立确认交易类型、时段、单边计数与统计口径相同，不能把一段成交与全天汇总比较。

1. 有来源保证的连续编号时，在查询中提供 `Expected` 首尾。否则在汇总中填独立的 `Total`。分笔只数分笔条数，上述合成文件的独立条数为 2，合并笔数之和为 5。禁止以本次行数替代独立条数。两项都提供时须同时相符。
2. 结果保留独立条数或序号范围以及实际去重后的 `Records`。检查 `Volume.Difference` 和 `Amount.Difference`，均为明细之和减汇总值。零错误只表示能够核对，差值可能非零。不要用某一时段的核对结果推断整日完整。
3. 任一明细缺额，或汇总的 `Amount` 写明单位、币种和缺失原因时，仍返回股数差和可匹配 `stock.ErrMissingAmount`、`model.ErrPartial` 的错误。`Amount` 为空，`MissingAmounts` 表示缺额的明细条数，`SummaryAmountMissing` 表示汇总缺额原因。此时金额未核。

## 核对已完成日线

`stock.CompareTradeDay` 接收 `QueryTrades` 和[单日 QueryDaily](stock-daily.md) 的完整结果，以及 `TradeDayTerms`。须独立核实全天统计时段、竞价和盘后交易的纳入规则、单边计数、金额口径和币种。`Reference` 记录公开的口径依据编号，`FullDay` 必须与请求范围一致。已确认连续序号时核首尾及缺号，否则须以 `Total` 提供独立的去重记录数。对分笔核的是分笔条数。不得把本次返回行数代作独立总数。

两侧同一证券、同一交易日、未复权，日线必须为 `Final`。拒绝空成交集、来源截断、冲突、覆盖不足和临时日线。分别计算成交汇总减日线的股数、金额差，不吞掉小额差异。只要有一条缺成交额，`Amount` 即为空，`MissingAmounts` 记录缺额条数，返回股数对账及 `ErrMissingAmount`。不得用成交价乘数量补齐。

## 上交所历史样本核对

2026-12-29 使用独立 Go 模块、Go 1.23.6、CGO 关闭，断网核对中国投资信息有限公司（CIIS）官网“历史数据 → 样本数据”中的上交所历史行情样本。产品介绍注明数据由上交所提供，2020 年的历史数据产品通知限定内部使用并禁止转售和再分发。这里只做公开样本的本地兼容性核对。仓库不附原件，未开通订阅、在线查询或新的内置来源。使用其他文件前须分别确认处理权限。

### 盘口

- 2023-06-01，上海时间。按 CIIS《历史数据产品手册》第 10 至 12 页读取 SH1 Snapshot 的业务时刻 `DateTime`、消息序号 `MsgSeqNum` 及买卖各五档。取 688418 在 09:31:13 和 09:31:16 的两帧，以及 688593 在 09:31:15 的一帧。每页一帧，`QueryBook` 返回的时刻、源序号、30 个档位的档号、价格和挂单股数均与文件一致。
- 2020-08-13，旧版样本页的 601398 一级快照使用 `QuotTime` 和 `MsgSeqNum`。只选 `TradingPhaseCode=T111`，每页 101 帧。5,405 帧、54,050 个档位逐一相符。这些帧在工作簿中有 5,398 个不同报价时刻，七组同刻双帧均按原序号保留。时间字段以科学计数法保存，按原值解析，精度记为未知。午休期间也有快照，不能据状态码或快照存在推定发生成交。

### 科创板盘后固定价格成交

2023-06-01 只查[盘后固定价格交易时段](https://edu.sse.com.cn/tib/qa/c/4761956.shtml)，上海时间 15:05 至 15:30，查询右界置于结束时刻之后一纳秒。按手册第 18 至 21 页将 SH2 FpTradeTick 的 `TradeChannel` 纳入版本，`TradeIndex` 作序号，`TradeBSFlag` 只按原标记解释。16 位时间字段格式可表达百分之一秒，工作簿中末位全零，无法确认保存前的实际精度。保留原时刻，`Precision` 用 `model.PrecisionUnknown`。

1. 通道 103 的样本包含 44 只股票共 111 笔，按股票筛选后不填 `Expected`。每页两笔，`QueryTrades` 按 `Tick` 返回的序号、业务时刻、成交价、股数、金额和方向均与源行相符。主动买 61 笔、主动卖 46 笔、未知 4 笔。同股同秒多笔共 11 组，最多 6 笔。
2. 逐股对照同日 SH2 FpTradeSnap 的 `ENDPT` 终态。44 只的笔数和股数全部一致。再与 SH1 Day 的盘后专列（手册第 14 页）`fp_Volume`、`fp_Amount` 对照，股数全部相符。两个汇总文件来自同一发布方。
3. 成交额按原始十进制 `TradeMoney` 求和。与上述两份汇总相比，40 只金额完全一致，4 只存在尾差，最大绝对差为 0.00000000006 元。另将每条金额和对照值按手册三位小数精度分别舍入再汇总，44 只相符。第二种比较仅用于说明显示精度，SDK 保留原始差异。
4. 盘后专列核对由消费端完成。将盘后成交结果与全天日线送入对账，并指定全天范围，`CompareTradeDay` 对 44 只均返回 `ErrTradeDayTerms`。只有时间窗、交易类型、独立完整性依据与日线全都可比时才做全天对账。

### 其他材料及限制

| 材料 | 可确认及未确认项 |
| --- | --- |
| [上证所信息网络 Level-2](https://www.sseinfo.com/services/assortment/level2/) | 产品说明列出买卖十档和逐笔明细，展示与非展示许可分开。技术时延不代表成交时刻的精度。上述盘后样本不证明其他产品的权限或常规交易逐笔覆盖 |
| [深交所终端手册](https://www.szse.cn/marketServices/technicalservice/notice/P020200308436672182531.pdf#page=20)及上述 STEP 规范 | 可核对双侧五档与编号规则。示意界面和规范不能当成授权原始盘口或完整流水 |
| [Longbridge 盘口](https://open.longbridge.com/zh-CN/docs/api/get_depth)和[成交明细](https://open.longbridge.com/zh-CN/docs/api/list_trades) | 可核档号、挂单量与成交方向字段。涨跌标签不证明主动买卖。美港市场套餐说明不能证明沪深北价格深度、时间精度、唯一序号或全天覆盖 |
| [s01](sources/access.md#s01)、[s02](sources/access.md#s02)、[s22](sources/access.md#s22) | 原网页、历史接口和北交所候选均未证明本用途的程序化权限、准确时间粒度和成交序列覆盖。没有可用内置直连或自动补源 |

[合成验证](../stock/intraday_test.go)覆盖五档、单侧、缺档、同刻多帧、同秒多笔、乱序、重放、冲突、序号缺口、时间段中断、分页上限、分笔边界、分钟线隔离及金额尾差。交易所实样限于上述盘口和盘后固定价格成交。常规竞价全天逐笔、其他场所的逐笔和实时权限未核。盘后累计快照不能作为逐笔或原生分笔。另有[沪深单日明细](#dolphindb-教学样本核查)核对按源读取。

[金数源分笔说明](https://www.jinshuyuan.net/pdt/32)中，周期有过变化且无成交时可能不出记录，不能由间隔推定边界。未取得带源端序号的获权样本，见[使用条件](https://www.jinshuyuan.net/news/13)。[富途 A 股行情说明](https://support.futunn.com/topic67?from_platform=1&lang=zh-cn)提及三秒聚合，但[接口权限](https://openapi.futunn.com/futu-api-doc/intro/authority.html)仍涉及登录和协议确认，也未核实[成交接口](https://openapi.futunn.com/futu-api-doc/quote/get-ticker.html)在该市场返回的粒度及区间。未注册或订阅。

[证监会公开通报](https://www.csrc.gov.cn/csrc/c100200/c1000619/content.shtml)可核对个别成交时刻和股价，未提供该时刻全市场逐档数量、源端成交序号或完整流水。复核新来源时请在仓库外抽核原始字段、时间精度、分页边界和日内总计。仅记录可公开的来源、版本、口径、缺口和差异结论，不发布真实样本。

## AKShare 分笔核查

2026-12-30 对照 [AKShare 的日内数据说明](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/docs/data/stock/stock_quote.md#L2075-L2240)与同一提交的实现。下表列出返回值能证明的范围。只读公开文档和代码，没有向三个来源请求行情，也没有启用内置在线通道。

这三个实现都不以源端唯一序号或同窗量额核对为返回前提。对有权使用的导出文件，`ReadDetails` 识别东财“手数”、腾讯“成交金额”和新浪 `ticktime` 等表头。新浪 `kind`、买卖盘性质等保留原文。大单子集只代表其筛选范围。网络访问条件仍按各来源分别核对。

| 接口 | 来源记录及局限 |
| --- | --- |
| [stock_intraday_em](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_intraday_em.py#L30-L71) | 东财事件流读取首个事件后即停止，第四列未解释，结果只有时间、价格、手数和买卖盘性质。不能用事件到达顺序充当成交序号，也没有独立金额与明确时间片。见[东财声明](https://about.eastmoney.com/home/legal) |
| [stock_intraday_sina](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_intraday_sina.py#L17-L64) | 新浪先查总条数，再按每页 60 条、成交时间排序。[文档](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/docs/data/stock/stock_quote.md#L2128-L2155)说明仅涵盖至少 400 手的大单。按时刻排序没有提供同秒不同记录的唯一序号或合并口径。见[新浪协议](https://finance.sina.com.cn/roll/2021-05-12/doc-ikmxzfmm2033220.shtml) |
| [stock_zh_a_tick_tx](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_zh_a_tick_tx.py#L19-L85) | 腾讯当日明细按页读取，返回前去掉首列。结果虽含金额，但未保留可核对的来源序号，没有明示窗口或实报合并笔数。不能认定被去掉的列就是序号，也不能凭接口名认定逐笔。见[腾讯来源边界](sources/access.md#s01) |

[旧版历史接口](https://github.com/akfamily/akshare/blob/c898e483fef7b28a8898912a515d601405aa4928/akshare/stock/stock_zh_a_tick_tx_163.py#L17-L187)曾将取数请求按五分钟拆段。请求的分段、翻页大小及返回间隔都不能证明每条成交如何合并。旧实现不能证明当前还有同等权限和历史深度。

另查腾讯 `getMingxiV2` 的[第三方核查记录](https://sourceforge.net/projects/a-stock-data.mirror/files/v3.10.5/)。作者观察到同日不同副本拆分不同，分页可能缺漏，即使合计金额一致也无法证明序号可跨副本使用。该记录未明确区间边界或每条实际合并笔数，也不能证明网页使用了同一接口。未请求该路径，未采用本地重排编号。

复核[腾讯自选股成交明细](https://gu.qq.com/sz300494/gp/detail)，公开页面可按页查看成交时间、价格、变动、成交量（手）、金额（元）和性质，未见源端逐行编号、每条合并笔数或时间片边界。页脚[网站服务条款](https://h5.news.qq.com/static/contract.shtml)第 4.4、4.5 条限制未经授权的第三方软件取数。保留人工查看和 SDK 调用的区别，[腾讯分笔直连暂停](sources/access.md#s01)。

[上交所历史数据接口说明书 3.2.2.5 节](https://www.sseinfo.com/services/assortment/market/hqywwd/wdzsjk/c/10800481/files/43b75567ae224148bd576acf11d30bd3.pdf#page=18)中，`StockTick.csv` 将新增委托、撤单、产品状态和成交收录到同一文件。`TickIndex` 按通道编号。文件名中的“逐笔合并”不能证明一行含多笔成交。

[通达信量化平台的分笔文档](https://help.tdx.com.cn/quant/docs/markdown/mindoc-1hjbgqpdhv114/mindoc-1hjbidnohpjn4.html)列明 `startxh` 为起始分笔序号，属于取数参数。返回的 `TotalNum` 是总数，可选返回买卖方向，未列出逐条序号、合并笔数、明确时间片或成交额。不能用查询偏移和数组下标补齐。

[希施玛数据字段说明第 7.3.1 节](https://docs.dolphindb.com/zh/tutorials/csmardata.html)的深市快照列出分笔期间笔数、量和额，但未提供本条分笔的独立序号。不能借用逐笔表的记录号或把累计笔数当作本条记录的序号。

下面只讨论需要额外证明聚合粒度、序列或独立汇总的严格查询。若来源明确给出固定时间片，可用 `TimeSlice`，不要求同时有合并笔数。非定时合并用 `Grouped` 和实报笔数。两种都要保留源端序号。连续编号和独立记录总数是核对完整性的两种途径。金额缺失时如实报告缺额，只能证实股数核对结果。

## 如何确认一份真实分笔样本

**以下材料用于验证严格分笔及独立汇总，按源读取无需补齐这些材料。** 只要能核对**一只沪深北股票、一个交易日中的一段完整窗口**，就能按实际范围验证。可以使用发布方明确允许本人研究的公开文件或自备原件。文件不必预先改成观潮 CSV。先看原件、字段说明及以下配套证据，避免整理过程改变粒度。

1. 明确证券、交易所、日期、上海时间、起止边界、来源版本及**逐条来源序号**。保留实际价格、每条成交量、股手换算及已提供的金额。没有方向证据时使用未知。
2. 时间片分笔需给出声明的固定区间和时间标签方向。非定时合并需给出每条实际合并的笔数。不能从时间差或价格变动推定。
3. 需要同窗另行公布的记录总数，或确有连续保证的首尾源序号。用同一口径的独立汇总核对股数及可比金额。汇总可来自同一发布方的另一张表。不能将明细自己求和作为对照。金额缺失须说明原因，只有股数可以通过核对。
4. 读取前核实本人使用条件。可交接公开入口或获权文件的本机位置，不向仓库或问题跟踪系统提交原始行情、账号或签发链接。

### 其他分笔候选复核

2026-12-30 核对下列资料。仅用于理解字段和识别缺项，未据此启用商业终端或受限接口。

| 资料 | 能确认的范围 | 仍缺的依据 |
| --- | --- | --- |
| [大智慧分时成交](https://help123.gw.com.cn/help123/index.php?_url=%2Findex%2Fsingle&post_id=10950&tree_path=0-1323-1336-10949)及[下载说明](https://help335.dzh.com.cn/help123/index.php?_url=%2Findex%2Fsingle&post_id=10087&tree_path=0-11) | 传统分时按三秒展示区间量和最后一笔价格。终端下载说明限当天 | 未见免注册提供的同窗明细、逐条编号与独立总数。该三秒说明不能套到其他站点 |
| [PTrade 分时成交示例](https://ptrade.hxquant.com/ptrade/help/api.html)和[字段说明](https://ptradeai.cn/e/ptrade/ptrade-get-tick-direction-data-format-guide) | `get_tick_direction` 有实报成交笔数的示例 | `start_index` 和 `end_index` 指关联逐笔且尚未支持，固定为零。缺分笔自身序号和同窗条数 |
| [沪市十档样本](https://github.com/quant-stock-data/a-share-level2-mcp/blob/main/docs/SAMPLES.md)及[列定义](https://github.com/quant-stock-data/a-share-level2-mcp/blob/main/docs/FIELDS.md) | 600519.SH 当日快照总数与三行节选。快照当段量额和成交笔数独立于累计值 | 66 列中未列逐条快照序号。公开节选不覆盖所列总数，也没有节选同窗独立汇总 |
| [另一份五档资料](https://huggingface.co/datasets/cooronxon/AShareTickData/blob/main/README.md) | L1 示例有 `source_seq`、时间和五档 | 未列同条区间成交量及合并笔数。不能按时间对齐后借给别的来源 |
| [方正深圳新快照](https://datacube.foundersc.com/document/2?doc_id=10796)及 [XTP 常见问题 2.2.20](https://xtp.zts.com.cn/docs/xtppro-api/API%E5%B8%B8%E8%A7%81%E9%97%AE%E9%A2%98/API%E5%B8%B8%E8%A7%81%E9%97%AE%E9%A2%98.html) | 前者列出 `MsgSeqNum` 但变更说明明确其为空，后者明确 `qty` 与 `turnover` 为当日总数 | 不能通过空序号或累计快照差分补齐分笔 |
| [北交所交易支持平台规范第 22–23 页](https://www.neeq.com.cn/uploads/1/file/public/202510/20251010191538_y9lvircvnr.pdf#page=22) | `NQHQ.DBF` 的 `HQCJBS` 为预留列，首条特殊记录借此存放时间 | 字段名不能证明实报合并笔数 |

## DolphinDB 教学样本核查

2026-12-30 上海时间 14:35，用 Go 1.23.0、`CGO_ENABLED=0` 按范围读取 [DolphinDB 教材](https://github.com/dolphindb/Tutorials_CN/blob/7be8d643a571f92b66d43a0b3f07aded1b9ed56f/stockdata_csv_import_demo.md#L32-L70)所附旧格式 `2013.zip`，只解出 `SZ000001_20130104.csv` 并校验 CRC。原表和日线只在内存中处理。早期探针发现以下差异。

- 按 GBK 解码，表头共 28 列。价格列实为“最新价”，教材示例写作“最新”。交易日 2013-01-04，3,434 行均为同一标的。时间无倒退，但只有 3,389 个不同时刻，重复时刻多出 45 行。3,433 个相邻间隔中仅 1,000 个恰为三秒。没有源序号和明示区间，无法用时间作唯一键，也不能据此设三秒时间片。
- 教材把“成交笔数”映射为 `TickCount`。实报 0 笔、1 笔、至少 2 笔分别有 2、1,119、2,313 行。成交量为零的 6 行中有 4 行笔数为正。全表有 3 行成交额为零。原表同时含五档，尚不能确认每一行都是独立分笔。未将方向字母推定为主动方，未把成交笔数当作行序号。`tradecsv.Read` 对该原表返回 `table.ErrHeader`。
- 教材注明旧格式直接给出非累计量额，成交量乘 100，成交额原值映射。按此规则假设单位为股、元，用十进制精确累加所有行。独立读取 [MoneyTree 不复权日线](https://money-tree.eyunzhu.com/data-sources)的 `000001.SZ` 文件，按同日筛得 1 条。样本成交量较低、成交额较高，原因未定。未按差异修正倍率或删除零量记录。日线为 `Provisional`，样本也缺少同范围独立记录数及完整性证据，未用于 `CompareTradeDay` 或 `CompareTradeWindow`。

2026-12-30 上海时间 16:07 至 16:08，Go 1.25.0、`CGO_ENABLED=0`，进程使用 `Pacific/Auckland` 时区。上面的新客户端按每只股票三次 HTTPS 分段读取，两组均为 206。在内存中另用 DEFLATE、GBK 与 CSV 解码直接对照每一格，核原始行序、列名、上海业务时刻、笔数、方向原文、原报量额及价格的十进制数值。未保存或分发原件。

| 证券 | 记录 / 不同时刻 | 逐格一致 | 实报零行数（笔数 / 量 / 额） | 解压后 CSV 的 SHA-256 |
| --- | ---: | ---: | ---: | --- |
| 000001.SZ | 3,434 / 3,389 | 96,152 | 2 / 6 / 3 | `43b1ebedf7606e8a99e4e135f96f6291da2d8edb3f8107be04c5366f8b1700a0` |
| 600519.SH | 3,569 / 3,569 | 99,932 | 12 / 30 / 12 | `7b8f4d6f162952ddcbf6909454825d666c014f8ae5b096ff134b1aa4035fe2ee` |

两组各 28 列。按教材旧格式将成交量标为手、金额标为人民币元，保留原数值，不乘 100。合计 7,003 行全部缺源序号、粒度和方向含义，实际笔数、价、量、额均有值。同秒多出的 45 行全部保留。两次 `Total` 均未知，市场覆盖未证实、汇总未核对。仅验证按源返回，不推定单条为交易所逐笔或固定时间片，不保证其他成员或连续交易日可用。

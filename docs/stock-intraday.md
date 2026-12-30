# 股票盘口、逐笔与分笔

适用沪深北股票。`stock.NewBookSource` 和 `stock.NewTradeSource` 只读取调用方有权处理的输入，注册为 `model.MethodCustom`。三个端点独立声明。没有自动选源、推送、委托簿还原或模拟成交。内置来源的联网和真实行情权限见[来源审查](sources/access.md)与[准入清单](sources/admission.md)。

| 入口 | 能力与粒度 | 必须有的来源证据 |
| --- | --- | --- |
| `QueryBook` · `BookEndpoint` | `stock.book` · `snapshot` | 盘口报价时刻、披露深度、买卖侧原始档号与价量 |
| `QueryTrades` · `TickEndpoint` | `stock.ticks` · `tick` | 每条为独立实际成交，来源明确的业务时刻与唯一序号 |
| `QueryTrades` · `TradeEndpoint` | `stock.trades` · `trade` | 来源直接报告的时间片分笔或非定时聚合，随记录保存实际粒度 |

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

## 来源和时间口径

`EventSeries` 对应一个标的、交易日、版本和实际粒度。每个来源名在同一客户端的同一场所和能力路径只能注册一次。需同时注册不同标的或不同分笔间隔时，使用独立来源名，或在调用方适配器内按请求精确分派。`PageSize` 为正的每页记录数。`Window.Times` 是已核实的外部范围，`Gaps` 写其中已知未覆盖的时间段，均按左闭右开处理。窗口不得跨上海时区的自然日。要包含落在收盘时刻的记录，窗口右端必须晚于该记录。

`Event.At` 必须是来源业务时刻，保留原始偏移和小数秒。`Precision` 是来源实际时间精度，可注明 `model.PrecisionUnknown`。仅有日期无法查询日内事件。`Collected` 和 `Delay` 分别保留已知采集时刻和来源声明的延迟，未知时留空。每条记录的 `Meta` 保留实际出处。不能从采集时间推算成交或报价时刻。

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
- 结果按源序号排列，输入乱序记为 `OutOfOrder`。同秒不同序号分别保留，同序号等值重放只计一次并记录在 `Duplicates`。同序号不同内容放入 `Conflicts`，不选胜者。按序号整理后时间倒退返回 `ErrEventOrder`。
- 只有已知在本次筛选后仍连续编号时才填 `Expected` 的首尾闭区间。`SequenceGaps` 标记缺少可用唯一值的区间，包含缺号和冲突导致的不可用位置。未填 `Expected` 表示没有检查连续性。[深交所 STEP 规范第 31 页](https://www.szse.cn/marketServices/technicalservice/interface/P020211013598707245917.pdf#page=31)中同频道委托和成交共享编号。只选成交或单只股票后不可直接套用频道连续性。
- `EventSeries.Gaps` 与请求重叠的部分按实际交集进入 `Failures`，可匹配 `ErrEventGap`。午休、停牌、没有成交或仅仅时间间隔较长均不能证明数据丢失。`Complete` 只表示声明范围内没有发现上报与核验错误，不能证明每一秒都发生过成交或盘口变化。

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

[合成验证](../stock/intraday_test.go)覆盖五档、单侧、缺档、同刻多帧、同秒多笔、乱序、重放、冲突、序号缺口、时间段中断、分页上限、分笔边界、分钟线隔离及金额尾差。**真实核对限于上述盘口及盘后固定价格成交。** 常规竞价全天逐笔、原生分笔、其他场所和实时权限未核。盘后快照是累计报告，不能作为逐笔或原生分笔。对原生分笔须另取有权使用的来源、记录序号、区间定义或实际合并笔数，在同一统计范围内核对独立记录数和量额。

[金数源分笔说明](https://www.jinshuyuan.net/pdt/32)中，周期有过变化且无成交时可能不出记录，不能由间隔推定边界。未取得带源端序号的获权样本，见[使用条件](https://www.jinshuyuan.net/news/13)。[富途 A 股行情说明](https://support.futunn.com/topic67?from_platform=1&lang=zh-cn)提及三秒聚合，但[接口权限](https://openapi.futunn.com/futu-api-doc/intro/authority.html)仍涉及登录和协议确认，也未核实[成交接口](https://openapi.futunn.com/futu-api-doc/quote/get-ticker.html)在该市场返回的粒度及区间。未注册或订阅。

[证监会公开通报](https://www.csrc.gov.cn/csrc/c100200/c1000619/content.shtml)可核对个别成交时刻和股价，未提供该时刻全市场逐档数量、源端成交序号或完整流水。复核新来源时请在仓库外抽核原始字段、时间精度、分页边界和日内总计。仅记录可公开的来源、版本、口径、缺口和差异结论，不发布真实样本。

## AKShare 分笔核查

2026-12-30 对照 [AKShare 的日内数据说明](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/docs/data/stock/stock_quote.md#L2075-L2240)与同一提交的实现。下表列出返回值能证明的范围。只读公开文档和代码，没有向三个来源请求行情，也没有启用内置在线通道。

| 接口 | 来源记录及局限 |
| --- | --- |
| [stock_intraday_em](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_intraday_em.py#L30-L71) | 东财事件流读取首个事件后即停止，第四列未解释，结果只有时间、价格、手数和买卖盘性质。不能用事件到达顺序充当成交序号，也没有独立金额与明确时间片。见[东财声明](https://about.eastmoney.com/home/legal) |
| [stock_intraday_sina](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_intraday_sina.py#L17-L64) | 新浪先查总条数，再按每页 60 条、成交时间排序。[文档](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/docs/data/stock/stock_quote.md#L2128-L2155)说明仅涵盖至少 400 手的大单。按时刻排序没有提供同秒不同记录的唯一序号或合并口径。见[新浪协议](https://finance.sina.com.cn/roll/2021-05-12/doc-ikmxzfmm2033220.shtml) |
| [stock_zh_a_tick_tx](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_zh_a_tick_tx.py#L19-L85) | 腾讯当日明细按页读取，返回前去掉首列。结果虽含金额，但未保留可核对的来源序号，没有明示窗口或实报合并笔数。不能认定被去掉的列就是序号，也不能凭接口名认定逐笔。见[腾讯来源边界](sources/access.md#s01) |

[旧版历史接口](https://github.com/akfamily/akshare/blob/c898e483fef7b28a8898912a515d601405aa4928/akshare/stock/stock_zh_a_tick_tx_163.py#L17-L187)曾将取数请求按五分钟拆段。请求的分段、翻页大小及返回间隔都不能证明每条成交如何合并。旧实现不能证明当前还有同等权限和历史深度。

[DolphinDB 教材](https://github.com/dolphindb/Tutorials_CN/blob/7be8d643a571f92b66d43a0b3f07aded1b9ed56f/stockdata_csv_import_demo.md#L32-L70)区分旧表非累计量额和新表的日内累计量额。旧表六条示例含成交笔数、时间和五档，没有可复核的源端记录序号及同窗独立总数，未用其运行成交对账。不能把行号当序号，不能用两帧累计值相减还原分笔。

若来源明确给出固定时间片，可用 `TimeSlice`，不要求同时有合并笔数。非定时合并用 `Grouped` 和实报笔数。两种都要保留源端序号。连续编号和独立记录总数是核对完整性的两种途径。金额缺失时如实报告缺额，只能证实股数核对结果。

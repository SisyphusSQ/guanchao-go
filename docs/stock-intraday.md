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

## 官方材料与真实验收边界

| 材料 | 可确认及未确认项 |
| --- | --- |
| [上证所信息网络 Level-2](https://www.sseinfo.com/services/assortment/level2/) | 产品说明列出买卖十档和逐笔明细，展示与非展示许可分开。技术时延不代表成交时刻的精度。尚未确认可处理的本地样本、时段和字段分辨率 |
| [深交所终端手册](https://www.szse.cn/marketServices/technicalservice/notice/P020200308436672182531.pdf#page=20)及上述 STEP 规范 | 可核对双侧五档与编号规则。示意界面和规范不能当成授权原始盘口或完整流水 |
| [Longbridge 盘口](https://open.longbridge.com/zh-CN/docs/api/get_depth)和[成交明细](https://open.longbridge.com/zh-CN/docs/api/list_trades) | 可核档号、挂单量与成交方向字段。涨跌标签不证明主动买卖。美港市场套餐说明不能证明沪深北价格深度、时间精度、唯一序号或全天覆盖 |
| [s01](sources/access.md#s01)、[s02](sources/access.md#s02)、[s22](sources/access.md#s22) | 原网页、历史接口和北交所候选均未证明本用途的程序化权限、准确时间粒度和成交序列覆盖。没有可用内置直连或自动补源 |

[合成验证](../stock/intraday_test.go) 包含五档和单侧报价往返、缺档、同秒独立成交、乱序、重放、冲突、序号缺口、时间段中断、分页上限、分笔边界、分钟线隔离和量额差异。**真实盘口、完整流水及日内汇总尚未验收。** [证监会公开通报](https://www.csrc.gov.cn/csrc/c100200/c1000619/content.shtml)可核对个别成交时刻和股价，但账户申报与成交数量没有给出该时刻全市场逐档总量、源端成交序号及完整流水，不能代作这一步的实样。

恢复时先确认用户有权在本地核对该市场和产品的非展示数据，取得同一日的双侧盘口、带序号与粒度的全段成交、独立完整记录数或连续范围，以及可比口径的终稿日线。在仓库外用同一程序入口抽核原始档号、价量、时间精度、分页边界和日内总计。仅记录可公开的来源、版本、口径、缺口和差异结论，不发布真实样本。

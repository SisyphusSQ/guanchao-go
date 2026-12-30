# 用自有 K 线离线计算技术指标

[`indicator`](../indicator/series.go) 接收有权在本地处理的 `[]stock.Bar`，按输入顺序返回同长度的统计序列。九个计算函数不创建客户端、不访问网络、不读取账户，也不产生买卖建议。示例中的价格、成交量和日历为自编样本。

## 从 v0.1.0 迁移

开发版已移除 `indicator.CYQ`、`CYQInput`、`CYQParams`、`CYQDay`、`CYQResult`、`CYQEstimate`、`CostBand`、`CostInterval` 与三个 `ErrCYQ*` 错误。SDK 不再估算持仓成本，也没有等价替代。需要复现[原模型](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/cyq.md)时可固定 `v0.1.0`。只读取基础数据的调用方可继续使用成交量、[股本](shares.md)及[复权序列](adjustments.md)，九项指标的输入与缺失规则不变。

## 运行与读数

已准备好 Go 1.25.0 或更高版本及模块缓存时，在源码根目录执行以下命令。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go run ./examples/indicators
go test -count=1 -v ./indicator
```

[完整示例](../examples/indicators/main.go)先用五根日线计算八个价格指标，再从内存中的 `stock.QueryBars` 取九根 1 分钟线计算量比。日线收盘价依次为 10、12、11、15、14 元，高低价各比收盘价高、低 1 元。以下输出保留四位小数。

```text
MA warmup 11.0000 11.5000 13.0000 14.5000
EMA warmup 11.0000 11.0000 13.6667 13.8889
RSI warmup warmup 66.6667 90.9091 66.6667
ATR warmup 2.5000 2.2500 3.6250 2.8125
DIF warmup warmup 0.0000 0.6667 0.3889
DEA warmup warmup warmup 0.3333 0.3704
柱 warmup warmup warmup 0.3333 0.0185
K warmup 62.5000 47.9167 65.6250 49.4792
D warmup 56.2500 52.0833 58.8542 54.1667
J warmup 75.0000 39.5833 79.1667 40.1042
上轨 warmup 13.0000 12.5000 17.0000 15.5000
中轨 warmup 11.0000 11.5000 13.0000 14.5000
下轨 warmup 9.0000 10.5000 9.0000 13.5000
年化波动率 warmup warmup 3.0233 4.4582 4.2559
量比 warmup warmup warmup warmup warmup warmup 0.0000 1.0000 1.5000
```

每条 `Line` 保留输入频率 `Period`、单位 `Unit` 和适用的币种 `Currency`。先检查函数返回的错误，再读 `line.Values[i]`。点位对应第 i 根**结束**时的计算值，开盘时不能提前使用。日期、区间、证券和输入出处由同一索引的原始记录提供。复现时同时保留输入快照、参数、算法版本及交易日历版本。

| `Value` | 含义 |
| --- | --- |
| `Number != nil` | 可读 `*Number`，包括真实的 0。示例的第 3 根 DIF 已经有效，DEA 仍在预热 |
| `Missing == indicator.Warmup` | 首次预热、缺口后重新积累或量比尚未经过足够天数 |
| `Missing == indicator.Gap` | 当前样本缺失、不完整、未定稿或不符合该指标取样条件 |
| `Missing == indicator.NoBaseline` | 经过了足够的开市日，历史同进度累计成交量仍不完整 |
| `Missing == indicator.ZeroDenominator` | 必需的分母为零，详见各项公式 |

缺失时 `Number == nil`，JSON 中 `number` 为 `null`。有效参数配空序列得到空输出。窗口大于输入长度时有同样多的位置用于表示预热或缺口，不分配与超大参数等长的缓冲区。

## 输入频率与口径

- 使用[归一后的日线](stock-daily.md)可直接包装为 `stock.Bar{DailyBar: row.Value, Period: stock.Day}`。每个交易日最多一行。使用[原生或合成 K 线](stock-bars.md)时，取 `stock.QueryBars` 或 `stock.Aggregate` 的 `Result.Records[i].Value`。先核对查询错误、完整性、冲突和缺口。保留定稿时刻与可见性证据，指标函数不会恢复当时尚不可知的版本。
- 价格指标支持一种固定的 `stock.Day`、`Week`、`Month` 或 `Minute1/5/15/30/60`。周月用不重叠的 `Window.Dates`，其中须包含行的交易日。分钟使用绝对时间 `Window.Times` 左闭右开区间，按实际时段升序，允许一个场次的尾段短于名义周期并标 `Window.Short`。价格指标将短尾视作缺口，量比可使用对齐到收场的短尾。日线和分钟线如填 `Window.Dates` 须与交易日相同。
- 同一批只允许相同的股票 `ID` 和价格口径 `Basis`。原价用 `stock.Unadjusted`。自行准备的复权价用 `stock.Adjusted`，须在每行的 `Version` 写相同的非空口径标识，涵盖方向、锚点、因子版本与价格精度。可从[固定锚点的复权结果](adjustments.md)另建计算行，将非空 `Adjusted` 的对应价格填入归一字段。不要改写原始行情或用原价补复权空值。SDK 能比对声明，无法从数值推断因子或锚点。更换基准、事后修订、改动历史价格会影响复算结果。追加数据时固定原锚点和旧输入才能保证前缀不变。
- 价格指标取 `Close.Normalized`，KDJ 和 ATR 同时取 `High.Normalized`、`Low.Normalized`。已给出的价格须为同币种的正数，单位 `model.UnitCurrency`，每股货币主单位，满足低价 ≤ 收盘价 ≤ 高价。只提供价格也能算。若同时提供了成交股数，明确的 0 股视为无成交，该根价格不用于计算。需要排除的停牌占位行请显式标记缺口。
- 价格指标按给定的**连续有效观测**计数。缺少必需价格、`Incomplete`、`Provisional`、无成交或短尾使当前点缺失，后续从头预热。缺漏的应报行须按时间保留 `Incomplete` 占位或将序列分段。未给出的行无法仅从日期差判定为缺报。已确认的休市、午休不补行。相邻有效收盘之间的隔夜、跨周或跨场跳变会计入收益、波幅和动量。
- 用 `errors.Is` 判断 `model.ErrInvalidRequest`（参数越界、年化与频率冲突、量比输入非分钟线等）和 `model.ErrData`（输入行错误，附从 0 开始的索引）。可进一步识别 `stock.ErrBarAlignment`（混频、重复、逆序、重叠或时长不符）、`stock.ErrBarTerms`（证券、复权或币种不一致）、`stock.ErrPriceBasis`、`model.ErrInvalidInstrumentID` 和 `model.ErrInvalidValue`。量比还会返回本地日历或上下文错误。

## 公式与首个有效位置

所有窗口和权重参数显式传入。下表按连续有效样本从第 1 根计数，C、H、L 分别是收盘、最高和最低价。未特别说明的周期数均为正整数。没有预读历史，也没有在入参起点前隐式补零。

| 调用 | 计算和初值 | 最早可读 | 输出单位 |
| --- | --- | --- | --- |
| [`MA(bars, n)`](../indicator/trend.go) | 最近 n 个 C 的算术平均 | n | 原币每股 |
| `EMA(bars, n)` | 第 n 根取 MA，随后按 `E ← E + 2/(n+1) × (C−E)` 更新 | n | 原币每股 |
| `MACD(bars, fast, slow, signal)` | `fast < slow`。DIF 为快 EMA 减慢 EMA，各自独立起算。DEA 为 DIF 的 signal 期 EMA，以首 signal 个有效 DIF 的平均值起步。柱值 `Histogram = DIF−DEA`，需双倍柱时由调用者乘 2 | DIF 在 slow，DEA 与柱在 slow + signal − 1 | 原币每股 |
| [`RSI(bars, n)`](../indicator/momentum.go) | 收盘变化 Δ 分成涨额 `max(Δ,0)` 和跌额 `max(−Δ,0)`。各取前 n 次均值 G、D，随后各自按 Wilder 法更新。结果 `100 × G/(G+D)`。单边上涨为 100，单边下跌为 0，两项均为零时缺失 | n + 1 | 百分值 |
| `KDJ(bars, n, k, d)` | 取最近 n 根最高价 HH 和最低价 LL。`RSV=100 × (C−LL)/(HH−LL)`。K、D 的上期初值均为 50，依次算 `K ← K + (RSV−K)/k`、`D ← D + (K−D)/d`、`J=3K−2D`。HH 与 LL 相等时三项缺失，下一次有效 RSV 从 50 重新平滑 | n，不另等 k、d 根 | 百分值，J 不截断 |
| [`BOLL(bars, n, multiplier)`](../indicator/volatility.go) | 中轨 `Middle = MA`。上下轨 `Upper, Lower = MA ± multiplier × σ`。σ 是同窗 C 的**总体**标准差，方差除以 n。倍数须为有限正数，超出浮点表示范围报错。全平时三轨重合 | n | 原币每股 |
| `ATR(bars, n)` | 首根真实波幅 TR 取 H−L，随后取 H−L、H 与前收差的绝对值、L 与前收差的绝对值中的最大值。首 n 个 TR 求均值，再用 Wilder 法更新。全平时为 0 | n | 原币每股 |
| `HistoricalVolatility(bars, n, annual)` | 对 `r = ln(C/前收)` 取最近 n 个收益，`n ≥ 2`。用**样本**标准差，方差除以 n−1。结果 `sqrt(Σ(r−均值)²/(n−1) × A)`。全平时为 0 | n + 1 | 小数比率 |
| [`VolumeRatio(ctx, bars, days, cal, asOf)`](../indicator/volume.go) | 当日截至本根结束的累计股数，除以前 days 个开市日同一交易进度的累计股数均值。仅用归一的 `Volume`，详见下节 | 第 days + 1 个开市日对应进度 | 倍数，1 表示等于基准 |

Wilder 法每次更新 `M ← M + (本次观测−M)/n`。2 期 RSI 手算中，前两笔变化为 +2、−1，G = 1、D = 0.5，首值为 200/3。下一笔 +4 使 G = 2.5、D = 0.25，RSI 为 1000/11。示例的 TR 依次为 2、3、2、5、2，其中第 4 根最高价 16 与前收 11 相差 5。

历史波动率用 `indicator.Annualization{Period: stock.Day, PeriodsPerYear: 252}` 表达每年假设 252 次日收益。A 即正整数 `PeriodsPerYear`。周、月可按研究约定分别取 52、12。分钟须用该周期每年预期的观测数，如假设 252 个交易日且每天 48 个完整 5 分钟段，A 可取 12096，`Period` 填 `stock.Minute5`。SDK 不从数据猜测年化频率，也无法判断自行声明的同频年观测数是否适合该市场。结果 0.2 表示 20%。示例的前两笔收益为 `ln(12/10)` 与 `ln(11/12)`，2 期年化值为 `sqrt(126) × ln(144/110)`。

## 日内量比

使用同市场、同场所的[本地交易日历](calendar.md)。`asOf` 指定可见的场次版本和已结束区间，须在同一输入版本下比较。每个交易日从第一场开始累计实际交易时长，跨午休不计停场时间。按各场起点对齐分钟线，不能跨场、插值或挪用更早一根。历史比较使用区间末端相同的**累计交易时长**，可处理临时推迟开场，场次口径应由调用方事先核实。

- 以股为单位，`Volume.Normalized.Unit` 为 `model.UnitShare`。每根给该区间独立成交量，不能重复累加累计快照。负值或错误单位报错。明确的 0 股可参加求和。历史均量大于 0、当日累计 0 股时量比为 0。历史均量为 0 时分母不可用。
- 只看本次输入首个交易日及以后。此前连续 days 个**场所开市日**都必须有同进度有效样本。休市日跳过，整日无记录或停牌缺资料仍占一个开市日，不能拿更老一天替补。历史半日市没有下午对应进度时只影响无法对齐的位置。日历缺页、未知开休市等错误原样返回。
- 当日少了应有分钟、成交量缺失、区间未定稿、尚未结束或已知不完整时，从该段起到当日结束的累计量均不可用。先前完整的前缀仍可作历史基准。一个交易日略去整根输入时，不为该位置新增输出行。
- 示例每天上午两分钟，下午一分钟。三天每段股数依次为 `[10,20,30]`、`[20,20,40]`、`[0,35,70]`。前两天末段累计 60、80 股。第三天三个时点的量比分别是 `0/15 = 0`、`35/35 = 1`、`105/70 = 1.5`。

## 精度与复核

读取 [`model.Value`](values.md) 已归一的十进制值。相邻涨跌额、最高最低价比较、真实波幅和量比用有理数求差、比较或累计。MACD 递推每根收盘与均线的差，避免两条价格均线先舍入为同一值。滑动方差按中心矩合并，平滑、对数、开方及最终输出使用 Go `float64`，没有中间十进制定点舍入。绝对价位及均线、布林带受约 15 至 16 位有效数字限制，过于接近的值可能显示为同一数字。统计结果不用于货币结算。

[短序列和输入边界](../indicator/indicator_test.go)覆盖逐项手算、预热、平盘、不同复权口径、非正价格、缺失与真实零、追加和重复计算。连续价格只相差 10⁻¹⁸ 时另验涨跌方向和零分母。[独立长序列](../indicator/reference_test.go)对 2,048 根自编日线逐点展开平滑权重、扫描窗口并重算两种方差。14 条价格指标线共 28,415 个有效值，在 Go 1.23.6、Darwin/arm64、关闭 CGO 且进程禁止出站 IP 的环境中，最大绝对误差约为 4.69 × 10⁻¹³。[量比测试](../indicator/volume_test.go)另从 501 个合成交易日的原始分钟股数重算 1,503 个位置，覆盖休市、延迟开场、整日漏报、缺段、短尾和零基准。比较标准为 `绝对误差 ≤ 10⁻¹¹ × max(1, |参考值|)`，缺失原因逐点一致，追加后的历史前缀须完全一致。以上证据只覆盖自有输入的离线公式，未核对外部行情或任何平台的完整指标输出。

公式依据可分别查阅 StockCharts 的[均线](https://chartschool.stockcharts.com/table-of-contents/technical-indicators-and-overlays/technical-overlays/moving-averages-simple-and-exponential)、[MACD](https://chartschool.stockcharts.com/table-of-contents/technical-indicators-and-overlays/technical-indicators/macd-moving-average-convergence-divergence-oscillator)、[RSI](https://chartschool.stockcharts.com/table-of-contents/technical-indicators-and-overlays/technical-indicators/relative-strength-index-rsi) 和 [ATR](https://chartschool.stockcharts.com/table-of-contents/technical-indicators-and-overlays/technical-indicators/average-true-range-atr)，富途的 [KDJ 递推](https://www.futuhk.com/support/topic1_149/)、[moomoo 初值说明](https://www.moomoo.com/au/learn/what-is-the-kdj?lang=en-us)及 [John Bollinger 的布林带说明](https://www.bollingerbands.com/_files/ugd/58be43_b120ddf0184540608baf19e2c0ae2019.pdf#page=2)。对数收益和年化参考 [CME 的历史波动率说明](https://www.cmegroup.com/content/dam/cmegroup/education/files/Volatility_Update_0710.pdf#page=1)，这里使用样本分母 n−1，CME 文中示例使用 n。量比参考 [TradingView 同时点累计量](https://www.tradingview.com/support/solutions/43000705489-relative-volume-at-time/)，本包按实际交易时长对齐，缺少对应点时保留缺失。

# ETF、股指和商品期权链

用有权使用的结构化记录建立 `derivative.NewCatalog` 和 `derivative.NewOptions`，在指定交易日和信息截止时刻查合约、T 型报价或独立系列汇总。两个对象保存输入副本，来源分别记录。此入口不请求交易所数据，不推算隐含波动率、Greeks 或行权结果。

行情或日表随附的风险字段分别保存在 `Quote.Reported` 和 `Daily.Reported`。未附带风险信息时该指针为空。每份 `ReportedRisk` 保留来源披露的模型名、理论价、IV、Delta、Gamma、Theta 和 Vega，时点和出处沿用对应报价或日表。每个 `ReportedMeasure.Number` 都可以缺失，实报零保留，`Unit` 为空时单位未知。不跨版本补齐，也不从数值大小推断百分数或年化口径。

**从 v0.1.0 迁移**　开发版移除了 `derivative.EvaluateOption` 和配套的本地模型、反解及求解错误。只读取来源值时，使用 `Options.Contract` 返回的 `OptionLeg` 或 `Options.Chain` 返回的对应一侧。原报值不能替代指定参数的复算。需要原算法时由调用方自行实现，或[固定到 v0.1.0](release.md#安装正式版本)并查阅[当时的算法和限制](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/option-pricing.md)。

运行 `CGO_ENABLED=0 go run ./examples/options` 可查看[自制股指样本](../examples/options/main.go)。示例先用 `index.Read` 和 `Directory.Resolve` 取得标的，再将目录和报价绑定，最后通过 `Client` 查询整条链。输出为指数点，三列报价依次是买一、卖一和另行披露的日结算。

```text
partial 看涨（买一 / 卖一 / 结算） | 行权价 | 看跌（买一 / 卖一 / 结算）
70 / 71 / 72 | 4000 | 60 / 61 / 62
45 / 46 / 47 | 4050 | 缺合约
看涨原报 IV 21%，报价时刻 2024-06-17T14:22:31.002+08:00
缺侧 2024-06-21 4050 put
仅含自备摘录
```

## 合约、交割物和历史调整

用[合约目录](contracts.md)记录 `model.AssetOption`、`derivative.Listed`、场所代码、品种、完整挂牌月份、上市日、最后交易日及到期日。唯一合约编码存入 `ID.Code`。如果交易代码会随调整变化，按生效期存入 `Rule.Option.TradingCode`，不能将某一时期的简称永久绑定为别名。

`Rule.Option.Target` 对应一种标的。查链时以 `OptionTarget.Equal` 比较完整值。指针指向不同对象也可相等。

| 标的 | 传入身份 | 需要调用方确认的对应关系 |
| --- | --- | --- |
| 沪深 ETF | `ETFReference.Share` 是 `fund.ShareKey`，`Instrument` 是场内 ETF 的 `model.InstrumentID` | 对同一份额使用 `fund.Candidate.Key()` 和 `Instrument(venue)`。交易场所需与期权一致 |
| 中金所股指 | `index.Key` | 市场、编制方、代码、方法版本、价格或收益口径及币种均须一致。保留前导零 |
| 商品期货 | `derivative.Key` | 同一交易所的具体期货，含品种和完整月份。不能以主连、现货或默认近月替代 |

来源资料须证明标的和交割物身份。SDK 校验结构及场所，无法仅凭代码证明两份资料的历史对应。旧目录若声明了 `Contract.Underlying`，ETF 与期货按完整交易标识检查，指数则检查资产、市场和编制方代码。别名与编制方代码不同的指数由指数目录解析，直接使用返回的 `Key`，省略该简写字段。旧版无 `Rule.Option` 的记录仍能列入一般目录，查询期权明细时会报 `ErrRuleMissing`。

每个有效期的 `Rule` 独立给出 `Version`、`Reference`、`Published`、闭区间 `Valid`、单价单位、最小价位、乘数、乘数单位和交收方式。境内期权用人民币。`OptionTerms` 记录标的、方向 `Call` 或 `Put`、行权方式 `European` 或 `American`、行权价 `Strike` 及调整系列。标准系列显式写 `StandardSeries`。调整标志不足以唯一标识批次时，`Adjustment` 应使用有出处的完整批次标识。交割物、行权价、交易代码或乘数变更时切换规则版本，保存原版本，不按当前规格倒改历史。

## 查询与配对

| 查询对象 | 直接调用 | 注册及查询端点 |
| --- | --- | --- |
| 交易日可知的合约清单 | `catalog.Contracts(ctx, ContractQuery{...})` | `catalog.RegisterContracts`、`ContractEndpoint()` |
| 单张合约 | `book.Contract(ctx, OptionQuery{...})` | `book.RegisterContracts`、`OptionContractEndpoint()` |
| T 型报价 | `book.Chain(ctx, OptionChainQuery{...})` | `book.RegisterChains`、`OptionChainEndpoint()` |
| 独立系列汇总 | `book.Summary(ctx, OptionSummaryQuery{...})` | `book.RegisterSummaries`、`OptionSummaryEndpoint()` |

以上类型和函数属于 `derivative` 包。客户端选择 `model.MethodCustom` 和对应对象的自有来源名。期权报价和日表分别按实际输入提供，已知只摘取了部分资料时设 `OptionData.Excerpt = true`，成功记录随 `ErrReportExcerpt` 一并返回。完整性限于声明的本地集合，不能由一张完整配对证明全市场覆盖。

1. `Date` 是交易日，`AsOf` 是可用信息的绝对截止时刻。先检查目录和规则当时是否已经公开以及合约当日是否可交易。已过最后交易日不能查成存续合约。可以在到期后查询此前交易日的历史。
2. `OptionQuery.Key` 必须是具体合约的完整键。查链提供 `Venue`、`Product`、`Target` 和实际到期日所在的 `ExpiryMonth`，可再精确指定 `Expiry` 或 `Adjustment`。商品期权的挂牌月 `Month` 和标的期货交割月可能都在实际到期月之后。
3. 在相同标的、品种、场所下，按实际到期日、挂牌月、调整批次和行权价的精确数值分组。`2.4350` 与 `2.435` 可配对。左右侧 `Spec.Rule.Option.Strike` 保留各自刻度，可用 `Scale()` 取小数位数。`OptionRow.Strike` 用于排序和展示，按数值比较用 `Cmp`。行先按到期日，再按数值行权价、挂牌月、调整批次升序排列。
4. 同一侧多份候选报 `model.ErrVersionConflict`，保留无歧义的另一侧。两侧行权方式、交收方式、最后交易日、价格单位、币种或乘数不一致时报 `ErrOptionTerms`，该档不配对。可独立查单张验证规格和原始出处。

## 盘口、日表和系列统计

`OptionLeg` 给出目录来源、行情来源、合约规格、查询交易日、截止时刻及下列可用证据。行情与日表各自通过 `OptionReference` 关联完整键、交易日、规则版本、价格单位和公开可用的记录编号。版本或单位错配时保留独立正确的另一部分。

- `Quote.At` 保留报价原始时刻、偏移和小数位。`Available` 是这版实际可用的时刻。仅在已可用记录中取最新报价时刻，同一时刻有更正时取最新可用版本。同一对时刻出现矛盾，报告冲突。夜盘按 `Catalog.Session` 核对场次和交易日，`TradingTime` 与 `CalendarVersion` 保留判定结果。单合约元数据记录报价精度和发布延迟。链按交易日组织，每一侧的时间和延迟独立，不能把两侧当作同步快照。
- `Bids` 和 `Asks` 保存来源的档号、价格和可选数量，按原档号从小到大排列。`Depth` 指每侧要求的价格档数，零按一档。超出要求的已给档位仍保留，直到最大已给档位间的空档也会标记。没有价格的档记入 `Gaps`，没有数量时数量保持空。最新成交价 `Last` 缺失不从买卖价推导。显式数值零和缺失分别表达。
- `Daily.Published` 独立决定日表可见性。日级公开时间只在整个发布日过去后可确认。若有日历，检查开市状态和已知的收市边界。日表单独报告 `Close` 和 `Settlement`，不借用盘中成交价。默认返回已有日表，需证明日结算时设置 `RequireSettlement`。修订按整版选择，缺项不从旧版补入。
- `Quote.Totals`、`Daily.Totals` 和 `OptionSummary.Totals` 分别表示盘中合约统计、日终合约统计和系列统计。成交量和持仓用 `model.UnitContract` 或 `UnitLot`，金额携带人民币单位，保留元或万元等来源口径。`VolumeBasis` 说明成交量额的单边或双边口径，`PositionBasis` 单独说明持仓。统计有实值但口径缺失时报 `ErrCountingMissing`。合约持仓口径与规则抵触时报 `model.ErrUnitMismatch`。
- 系列用 `spec.OptionSeries()` 或来源明确给出的 `OptionSeries`。仅有系列统计时可以独立查询，须给出完整系列键、公开时间和出处。系列统计不填入单张，单张也不反推系列。品种合计、多月合计及仅覆盖认购的合计不能直接作为整系列的汇总输入。

`errors.Is(err, model.ErrPartial)` 时读取 `Records` 和 `Failures`。缺少一侧合约是 `ErrOptionSide`，对应的 `Call` 或 `Put` 为空。已有合约但缺整张快照是 `ErrOptionQuote`，仍能读规格及已有日表。盘口缺价是 `ErrOptionDepth`，`DepthGap` 按买卖方向给出包含首尾的档号区间。要求结算但未披露时为 `ErrSettlementMissing`。对每个 `Failure.Err` 用 `errors.As` 取 `*derivative.OptionError`，可取得交易日、系列、行权价、方向及缺口。已有合约时还能取 `*derivative.ContractError` 核对具体键。

## 合约条款与权利金单位核对

以下合约规格取自交易所公开条款。三组权利金单价均为自编数据，仅用于核算最小变动价位的整数倍数和每张或每手金额。[单位对照用例](../derivative/option_quote_test.go)中的 `TestOptionPremiumUnits` 通过公开查询接口读取本地构造的合约规格，先做十进制精确除法，再按乘数复算金额。合约代码、行权价和日期均为测试设定，不能据此推断实际挂牌、到期日、报价或成交。

| 类别 | 合约与精度依据 | 自编权利金单价与手算结果 |
| --- | --- | --- |
| 上交所 50ETF | [挂牌条款](https://www.sse.com.cn/lawandrules/sselawsrules2025/option/c/c_20250611_10781552.shtml)规定标准合约每张 10,000 份，欧式，通常实物交割，到期日通常为到期月第四个星期三。[交易规则第五十九条](https://www.sse.com.cn/lawandrules/sselawsrules2025/option/c/c_20250610_10781448.shtml)规定 ETF 期权最小变动为 0.0001 元/份 | 0.0473 元/份，0.0473 ÷ 0.0001 = 473，标准一张 0.0473 × 10,000 = 473 元。调整后按有效乘数重算 |
| 中金所沪深 300 股指期权 | [中金所合约表（银河期货投资者教育基地存档，表内日期 2024-06-03）](https://edu.yhqh.com.cn/upload/cn/file/2024-07/col83/1720490008416.pdf#page=1)列明每点 100 元，最小变动 0.2 点，欧式，现金交割，到期日通常为到期月第三个星期五 | 64.8 点，64.8 ÷ 0.2 = 324，一手 64.8 × 100 = 6,480 元 |
| 上期所沪铜 | [初始合约](https://www.shfe.com.cn/content/2018_copper_option/index.html)为欧式，最小变动 1 元/吨。[修订合约与实施说明](https://www.shfe.com.cn/products/option/nonferrousmetal/cu_o/standard_cu_o/202401/t20240103_331328.html)载明一手对应一手铜期货（5 吨），2020-09-02 起最小变动 2 元/吨，2021-11-16 新挂 `CU2211` 及以后月份适用美式。该版最后交易日通常是标的交割月前一月倒数第五个交易日 | 按修订合约取 726 元/吨，726 ÷ 2 = 363，一手 726 × 5 = 3,630 元。交易单位和行权后对应的具体期货按版本另记 |

[上交所 2025-12-16 调整公告](https://www.sse.com.cn/assortment/options/disclo/update/c/c_20251216_10801845.shtml)涉及标的 `510050`。12 月 17 日原系列交易代码第 12 位由 M 改 A，其中一个行权价由 2.5 元改为 2.435 元，合约单位由 10,000 份变为 10,265 份，并另挂标准系列。调整行权价精度与盘口最小变动价位不可混用。[深交所 159919 提示公告](https://www.szse.cn/option/notice/notify/t20251121_617381.html)说明 2025-12-08 同时调整原合约并新挂标准合约，不能将沪市的数值、批次和代码位置直接套到深市。

[配对用例](../derivative/option_chain_test.go)另造了 6 月日期、A/B 两个调整系列、同码 7 月合约、同月多到期日以及不连续档位，核对 `2.435 < 10`、过期拒绝和缺侧定位。[时点用例](../derivative/option_quote_test.go)独立检查过期规则版本、报价更正、隔日结算修订和跨周末夜盘。合成代码和场次仅用于验证行为，不代表对应真实挂牌记录、全量报价或真实交易日。

## 各市场接入边界

本页只支持调用方有权使用的规范化记录。以下均无内置在线期权行情、完整交易所代码表或获准的真实逐档报价、合约日结算回放。公开规则可供核对，不能授予使用交易数据的权利。

| 场所 | 已核对与待核部分 |
| --- | --- |
| [XSHG](sources/access.md#s14) | 核对上述 50ETF 条款、调整与自编单价换算。休市安排的使用条件不覆盖盘口、日表或批量交易信息 |
| [XSHE](sources/access.md#s15) | 核对调整通知。自备身份可表达深市 ETF，实际合约参数、精度和深市期权行情使用条件须按品种另核 |
| [CFFEX](sources/access.md#s32) | 核对沪深 300 合约规格及自编单价换算。股指本身的历史版本和行情使用权与期权日表、档位分别审查 |
| [SHFE](sources/access.md#s29) | 核对沪铜历史合约参数与自编单价换算。未推及其他品种或最新全部规则，延时费用条件不能代替历史或非展示许可 |
| [INE](sources/access.md#s30) | 可标识具体期货。期权品种、价位精度、盘后字段、地区和使用条件未验 |
| [CZCE](sources/access.md#s31) | 可用完整年份和月份消歧。期权日表定义、精度及使用权未验 |
| [GFEX](sources/access.md#s33) | 可标识具体期货。未验品种精度、结算字段或历史留存权 |
| [DCE](futures.md) | 大商所无内置来源登记。这里只能传入独立获权的自有结构化记录，未验交易所期权文件、精度及许可 |

# 机构评级、盈利预测与一致预期

运行 `CGO_ENABLED=0 go run ./examples/forecasts`。[离线示例](../examples/forecasts/main.go)用两家虚构机构演示同一份研报的两个财年和一次上调。甲的下财年 EPS 是 1.90。本财年按当时可见版本复算，6 月 2 日为 `(1.20 + 2.00) / 2 = 1.60`，6 月 4 日为 `(1.60 + 2.00) / 2 = 1.80`。供应商另报中位数 1.75，样本数未披露。

| 要回答的问题 | 入口 | 结果口径 |
| --- | --- | --- |
| 这家机构当时如何评级、预测哪几个财年？ | [NewForecasts 和 Forecasts.Lookup](../research/forecast.go) | 用户自备的逐版原报，`research.forecast` |
| 供应商当时发布了什么汇总？ | [NewConsensusIndex 和 ConsensusIndex.Lookup](../research/consensus.go) | 用户自备的供应商原报，`research.consensus` |
| 在自选窗口里按机构等权，能算出多少？ | [Forecasts.MeanEPS](../research/mean.go) | 本地计算，附每家选中版本和分母 |
| 实际披露了什么业绩？ | [finance.Index.Lookup](filings.md) 和 [finance.Disclosures.Lookup](earnings.md) | 用正式报表版本及 `finance.Formal` 单独核对，不作为预测样本 |

## 录入原始字段

先用 [research.Read](research.md) 建立获权研报目录。`NewForecasts(source, index, rows)` 的 `source` 是调用方自备数据的公开标识，`Forecast.Report` 则是对应个股 `Item.Ref()`。按同一版本、同一股票提供一行，报告列出多只股票时分别录入。`Stock` 必须与研报原载市场、场所、股票类别和代码一致。完全重复的行只收一次，同一身份的冲突可用 `errors.Is(err, guanchao.ErrKeyConflict)` 判断。

| 字段 | 含义和缺值约定 |
| --- | --- |
| `Metadata` | 按 `Index.Resolve` 取回发布者、`Origin.ID` 及版本、`Previous`、公开时间、研究机构 `Institution`、研究员 `Analysts` 和允许保留的链接。发布渠道与研究机构分别记录 |
| `Rating.System` | 来源评级词典的标识和版本。区分比较基准、观察期和档位定义。没有依据留空，不能把两个不同机构的同名评级默认视作同一体系 |
| `Rating.Label`、`Rating.Change` | 分别是原始评级词与评级调整方向。示例的“中性”“增持”属于同一虚构体系，“首次”“上调”来自原报。缺项留空，不把“未评级”改写成“中性”，不根据评级词推算调整方向 |
| `TargetPrice`、`TargetHorizon`、`TargetChange` | 目标价、原期限与调整方向。目标价可为 `nil`，有值时币种独立，期限不套用 EPS 财年 |
| `Estimates` | 同一研报内每个财年、EPS 口径、币种各一项。没有预测可留空。`Estimate.Change` 仅保留该项的原始调整方向 |
| `FiscalYear` | 目标财年实际首尾日闭区间，可跨自然年。按来源财务日历填写，不从发表日、FY 标签中的数字或目标价期限推导。调用方须确认输入为年度预测 |
| `Basis` | 逐项标识基本或稀释、会计准则、报表范围、调整项、每股基准等需要隔离的口径。不可比的记录使用不同标识。未知可留空，仅查原报 |
| `EPS` | 和目标价一样，按每股一个货币主单位用 `model.Value` 表达，单位 `model.UnitCurrency`。给出实际币种，不自动换汇。数值未知但已知口径时用 `model.MissingEmpty` 或 `model.MissingPlaceholder`，与零和亏损分开 |

[财报、预告、快报](earnings.md)和研报的输入类型各自独立。请只把报告中标明为预测的栏位放入 `Estimates`。历史对照栏、已公布的实际 EPS、其他供应商的汇总不能当作机构预测录入。SDK 不解析研报原件，也无法识别调用方误标的数字。

## 回放和选择版本

`ForecastQuery.Reports` 要求 `Catalog.Kind = research.Stock`、稳定 `Security`、发布日闭区间 `Dates` 和非零 `AsOf`。可按机构、研究员、`Type` 和指定来源版本 `ID` 取交集。`PageSize` 为零，一次返回全部命中的原版与修订版。`FiscalYear` 留 `nil` 可查仅有评级的记录，填入首尾日时只返回该年度的预测。实际证券身份按报告日及截止时点解析，报告还提及的其他股票缺映射时不影响已确认的本行。

- 精确发布时间包含该时刻。仅有日期和时区时，当地当日内返回 `model.ErrTimeUncertain`，从次日开始可确认。没有时间证据时也报告不确定。原报回查保留输入顺序，不按版本字符串大小或数组位置推定最新。
- `Lookup` 成功只说明提交的数据中确有可见记录。无命中返回 `model.ErrNotCovered`，不能据此断定市场上没有预测。存在可见记录和无法核实的行时同时返回记录、`Failures` 和 `model.ErrPartial`。研报目录的整体覆盖另查 `Index.Search`，不能据研报数量推断预测资料的完整性。
- 两个原报索引可各自 `Register(client)`。使用 [ForecastEndpoint 和 ConsensusEndpoint](../research/forecast_client.go)、`guanchao.Selection{Source: source, Method: model.MethodCustom}` 经 `guanchao.Query` 查询。两者均保留 `model.OriginRaw`。覆盖区间分别是报告发布日和供应商原报的目标财年。

## 本地复算

1. 在同一渠道、市场、稳定证券和报告发布日闭区间内，按 `AsOf` 裁剪。目标财年、`Basis`、币种和 `RatingSystem` 必须明确且精确相同。缺评级词但已知体系的有效 EPS 可以参与。资料缺口导致无法判断候选时，复算返回错误。
2. 以该渠道可核实的 `Institution.ID` 为单位。更换研究员或同一团队有多名作者均只算一家。缺机构编号的候选会令复算返回 `model.ErrNotCovered`，原报仍可单查。不同编号的同名机构分别计算。
3. 从每家同口径候选沿原报的 `Previous` 逐版回查。只有在发布日窗口内、截至 `AsOf` 已确认公开且机构编号和稳定证券一致的版本才能证明替换关系。中间版可以只涉及其他财年或口径。缺版、公开时间不确定或身份无法核实时停止追溯。去掉已确认被替换的候选后，按真实公开先后选最近的一版。仍无法判断先后时，日期重叠返回 `model.ErrTimeUncertain`，相同精确时刻返回 `model.ErrVersionConflict`。
4. `Selected` 按机构编号保留每家选中的一行及唯一匹配的预测，含缺数行。只把其中有数值的 EPS 相加，除以有效机构数 `Count`。修订后缺值不回退。用有理数累加，在最终一步按 `Scale` 和 `Rounding` 舍入，默认 `model.RoundExact`，无法精确表示时返回 `model.ErrInexact`。
5. 所选版本全部缺值时 `Count = 0`、`EPS = nil`。只有一家时仍可看均值，但只代表单家判断。`LocalMean` 保留完整查询和 `model.MethodCompute`、`model.OriginDerived`，不会进入供应商原报索引。

例如同日连续修订三版，第一版只列 2025 年，第二版只列 2026 年，第三版只修订 2025 年。三版明确逐次引用且均可见时，2025 年选第三版，2026 年仍选第二版。其他年份或口径的行不表示撤回当前预测。原报明确撤回该项数值时，应提交对应财年和口径的缺值行。

## 供应商原报

`Consensus` 以 `Origin` 标识发布者、原始编号、版次和本版实际公开时间。`Market` 与 `Security` 由调用方按同一套已核实的证券目录填写。`ConsensusQuery` 只取给定证券与目标财年在 `AsOf` 可见的记录，可加 `ID` 回查指定版本。不同渠道、版本、币种、EPS 口径和 `Statistic` 各自保留，不再求平均。

`Snapshot` 记录统计截面日，`Window` 记录原报披露的样本窗口。二者不能代替公开时间。`SampleSize` 用指针区分已知数与未知，`SampleUnit` 保留分析师、机构或报告等原始计数单位。`Participants` 仅记录来源明示的参与者。方法、样本或构成未披露时留空，不根据覆盖机构名单、原报数量或本地均值样本数补齐。

## 核验与权限范围

[合成回归](../research/forecast_test.go)以 2025 财年为例。初版为 `(1.10 + 0 − 0.30 + 2.40) / 4 = 0.80`，重发后甲改为 1.50、另一家改为缺数，得到 `(1.50 + 0 − 0.30) / 3 = 0.40`。同一行另列的 USD、稀释口径、下一财年和另一评级体系的高值均不进入该均值。另测精确时点、同日修订、缺机构编号、跨股票映射、原报样本数未知和客户端查询。

仓库外的独立 Go 模块按分为单位手算跨自然年财年。四批倒序、重复输入的合计分值与有效家数依次为 434 / 6、158 / 5、77 / 6、600 / 6，保留两位小数得到 0.72、0.32、0.13、1.00 元。每批的发布当日都报告时间不确定。随后在同证券同财年独立读取正式利润表版本和正式 EPS 8.88，本地研报均值仍为 1.00。

- 按 [Zenodo 元数据政策](https://about.zenodo.org/policies/)限定到 [ITC Hotels 研究条目](https://zenodo.org/records/21307805)中公开的书目事实，手工核对作者、原始评级词、目标价与币种。证券关联参考 [ITC Hotels 上市资料](https://www.itchotels.com/in/en/corporate/investor-relations/share-capital-listing-information)，目录、日期和时区沿用[研报示例的回放假设](research.md#分层核验)。独立模块回查一致，未填机构、评级体系和 EPS。未读取报告 PDF，未核实实际首次可见时刻。
- 单独对照 [SEC 在 Iconix 案的公开文件](https://www.sec.gov/files/litigation/complaints/2019/comp-pr2019-251-iconix.pdf#page=18)第 27、34、70 段及[公司披露的年度范围](https://www.sec.gov/Archives/edgar/data/857737/000119312515069929/d879929dex991.htm)，核对非 GAAP 稀释口径、分析师预期、公司当时披露值和文件中另列的调整测算各自含义。该材料是事后引用，不用其日期还原当年的供应商发布时间，也不推断参与者或当年样本量。

仅使用调用方获准处理的字段。[东方财富研报和预测](sources/access.md#s06)、[新浪研报目录](sources/access.md#s10)、[同花顺一致预期](sources/access.md#s11)仍未接通。上述核对未使用真实商业账户，未验证商业供应商原始历史截面、评级词典或样本总体。取得相应授权后，须以同一证券、财年、口径与截止点逐项对照原始版本、公开时间和样本说明。

# 分档资金流和沪深港通披露

```sh
go run ./examples/flow
```

[合成示例](../examples/flow/main.go)在同一客户端注册两条获权本地路径。ETF 两个交易日单档净额分别为 25 万元、零元，合计 25 万元。深股通一条卖出金额为零，下一观察日该字段停止公开。检查 `Result.Records` 和 `Gaps` 可以区分这两种结果。

## 先核资料

- `flow.NewSecurityFlowSource(name, pageSize, rows...)` 用于沪深北个股和有交易身份的场内 ETF。`flow.NewConnectSource` 用于分通道披露或另有权使用的独立记录。将来源注册到 `client`，以 `guanchao.Selection{Source: name, Method: model.MethodCustom}` 查询。只处理已有权限的自备资料。`SecurityFlowEndpoint()` 和 `ConnectEndpoint()` 提供自定义适配器注册与原始分页。**原始端点没有执行历史选版、披露机制判断或缺口核对**。外部来源宜同时设上下文截止时间与 `guanchao.WithPageLimit`。
- `FlowEvidence` 必须包含 `Publisher`、资料编号 `Reference`、版本 `Version` 和本版可知时间 `Published`。更正用 `Replaces` 指向同观察点被替代的版本。时间用确切时刻，或已知的公布日期和发布地时区。独立获权记录用实际可知时间。只有统计日期时不能承诺历史可见。采集时间、预定公布时间和推测发布时间不能代替证据。
- `AsOf` 是信息截止时刻，包含有证据的发布时间本身。只知日期时在发布地当天返回 `model.ErrTimeUncertain`，次日才确认可见。按观察点选取可见的最新版本，完全重放只计一次。后页可能有更正，分页未完成时保留失败状态，不用首批页计算或断言已选定版本。
- `Observation` 表示另有使用依据的独立原始观测，`Estimate` 表示供应商估算，`Official` 用于互联互通的正式披露。转存正式披露不改变其 `Official` 属性。供应商估算即使公开可读，仍按 `Estimate` 处理。`Result.Meta.Origin=raw` 表示来源原样提供该项，具体是否估算看 `Kind`。`Window.Meta` 标明本地计算，估算的合计仍保留估算属性。历史数据均不声称是实时账户余额。

## 个股和 ETF

按[证券目录](../security)和[基金份额目录](../fund)还原当时的交易身份。`flow.QuerySecurityFlows(ctx, client, selection, query)` 要求完整 `ID`、闭区间 `Dates`、分档名 `Band`、原生 `Frequency` 和 `AsOf`。一次查一档。ETF 填场内交易代码和 `AssetETF`，不能用净申购、份额增减或资产净值替代二级市场订单。

| 字段 | 口径 |
| --- | --- |
| `OrderDefinition` | `Band` 为来源原档名，`Criteria` 记录按委托、成交金额或股数判断、阈值及开闭边界，`Direction` 记录买卖或主被动归类。`Method` 标明算法和版本。`Currency` 是原币种，`Kind` 选独立观测或估算 |
| `OrderFlow.Amounts` | `Buy`、`Sell` 分别是按同一算法归类的非负流入、流出金额。`ReportedNet` 是带符号的来源净额，可单独提供 |
| `SecurityFlow.Money` | `Source` 保留原单位，`Normalized` 归一到原币主单位。`Money.Net` 仅用齐全的两侧相减。`SecurityFlow.Net` 优先采用实报，两者矛盾时留空并报 `ErrFlowConflict`。不推断缺失方向 |
| `Turnover` | 同一统计区间、同一证券的**全部成交额**，不按档位重复累计。全窗口无缺项时才合计。金额不跨币种换算 |

分档名称相同也要核实方法。[同花顺量化帮助](https://quant.10jqka.com.cn/view/help/4?from=ifind)列举不同板块、股数与金额的判别条件。[另一项五分钟产品说明](https://quant.10jqka.com.cn/view/dataplatform/detail/574)还区分主被动。不能把某一产品的阈值或一个历史阶段的板块定义套给其他资料，更不能将五分钟记录均摊到每分钟。未知算法可保留来源原值，缺判定条件、方向或方法时不给窗口合计。重叠档位如“主力”和已计入主力的“大单”不能再相加。

### 日值的收市时点

`Daily` 按 `AsOf` 选取已可见的最新版本和当时可知的日历。若日历给出实际场次且本版有精确发布时间，发布时间不得早于当日最后一场结束。提前发布的日值仍在 `Result.Records` 中，`Gaps` 报 `model.ErrInvalidTime`，整段不生成 `Window`。例如已公告延时至 15:30 收市，15:00 发布的日值仍有时间缺口，15:30 发布的更正版才可参与汇总。只有发布日期时沿用日期级可见性，日历未列场次时只核对开市日，均不推测收市时刻。分钟增量、日内快照与互联互通披露各用自身的时间口径。

### 校验 120 个交易日

1. 用 `dates, err := flow.TradingWindow(cal, end, 120, asOf)` 从[已发布日历](../calendar)向前取 120 个开市日，开市的截止日计入，休市截止日退至前一个开市日。日历无覆盖、缺日或当时未发布均报错，不改用 120 个自然日或 120 行数据。将 `dates` 用于 `SecurityFlowRequest.Dates`，在 `SecurityFlowQuery.Calendar` 传入同场所日历。
2. `Daily` 逐开市日核查。`PerMinute` 逐实际场次核一分钟增量，`FlowPoint.At` 为带时区的分钟起点。可给 `Times` 限定左闭右开的区间，日期范围须覆盖相同当地日期。已知午休不计缺口，整日停牌也不会被当成全市场休市。分钟资料要有对应场次。`Snapshot` 只保留实际日内累计快照的截止时刻，不对其求和或推断相邻增量。
3. `Expected` 是可证明的预期观察点数，`ScheduleKnown` 指示日历或时段能否完整确定。`Result.Records` 为实际可见记录。`Gaps` 列出日期、时刻和缺报或不一致原因。缺日历时可以查看已知原始记录，不能声称窗口完整。只有全窗口可比时才返回 `Window`。来源定义变化报 `ErrFlowMethod`，不会按早期方法倒推新数据。
4. [合成测试](../flow/security_flow_test.go)用 123 个自然日中明确给定的 120 个开市日验证完整窗口、缺头三日、漏日历、同名不同分档、重叠页和分页截断。**这仅证明自有输入能处理 120 个交易日**。[参考表第 30 项](capabilities/references.csv)的[东财历史路径](sources/access.md#s04)尚未准入，真实历史上限未核。其他日频备选即使有重叠数据也不能证明达标或填补分钟和历史缺口。

### 原报净额与历史可见时间

2026 年 12 月 31 日核对 [369 个股资金手册](https://www.369.top/docs/a/stock_flow)的 `em` 样例。页面当时列出 `sh600519` 在 12 月 24、25、28 日的主力、超大单、大单、中单和小单净额，单位为人民币元。逐日用整数和 `model.Decimal` 复算，三天的主力净额都与超大单加大单相符，四档合计却只有一天为零。不能强行配平，也不能从净额反推买卖双方金额。

独立 Go 工程使用 `69f9ff0b6df6`、Go 1.27.5、darwin/arm64、CGO 关闭，在 `Local | Offline` 下把这 15 项作为手录的供应商估算。原始端点可以逐档读取。资料缺少对应版本和确切披露依据，保留未知后，`QuerySecurityFlows` 每项均报告 `model.ErrTimeUncertain`，没有可见记录或合计。同日第二次查阅时，页面展示的是 12 月 25、28、29 日。沿用同一方法，两个重叠日期的四档合计一致，新增一天的四档合计也不为零。两次页面取样不能证明产品的历史覆盖，查阅日不能替代资料发布日。

此次只核对文档样例和本地处理。没有调用 369 的个股产品，也没有据此设定 [QuantSonar 个股分档](sources/quantsonar.md#证券资金流向)的阈值、单位或算法。两者的原字段和产品权限需分别核实。

### 导入带符号的卖出额

`flow.Amounts.Sell` 需要非负流出额。先核原产品的符号约定，再做单位转换。2026 年 12 月 31 日查阅 [AShareAPI 个股主力榜字段表](https://ashareapi.com/docs/endpoints/bigorder-rank/)，该产品以元计，`main_sell` 是负数。独立工程用 `603629` 的手册示例核算，`main_buy + main_sell` 与 `main_net` 相等，直接相减则不等。只有确认该约定后，才可将卖出列取反填入 `Sell`。不能对未知口径统一取绝对值。

页面标注的 2026 年 10 月 20 日是取样日，示例行没有交易日。这里只检查三列算术，不推断当日排名、覆盖范围或历史版本，也没有调用机构版接口。

## 互联互通

[分通道制度与互联互通原报](connect-reports.md)说明个人服务器自有档案的显式注册、资金原数和持仓截面的查询边界。

`flow.QueryConnect(ctx, client, selection, query)` 一次查询 `ConnectSeries` 的一个通道、字段、原生频率与证据类型。`ID` 留空查询通道整体，个券只传目标市场的完整身份。`Observation` 和 `Estimate` 必须明确 `Method`，应有可回查的独立使用和计算依据。公开披露缺失不会改查另两类，通道之间也不补数。

按[沪港通启动记录](https://www.locpg.gov.cn/jsdt/2020-11/18/c_1210891801.htm)、[深港通启动记录](https://commerce.sz.gov.cn/tzsz/yshjjc/content/post_13099420.html)和[港交所 ETF 纳入说明](https://www.hkex.com.hk/-/media/HKEX-Market/Mutual-Market/Stock-Connect/Reference-Materials/Resources/HKEX-Connect-Story.pdf#page=8)，业务起点见下表。ETF 另须不早于 2022 年 7 月 4 日，实际名单与调入调出仍需核对。**业务起点不能证明任何字段的可查历史深度**。

| 通道 | 起点与目标场所 | 2024 年 8 月 19 日起的盘后交易统计 | 个券持有数量 |
| --- | --- | --- | --- |
| `ShanghaiNorth` 沪股通 | 2014-11-17，CN:XSHG | 成交总额、总笔数、ETF 成交总额、活跃前十证券及其成交总额 | 上季末投资者合计持有量，下一季第 5 个沪股通交易日公布 |
| `ShenzhenNorth` 深股通 | 2016-12-05，CN:XSHE | 与沪股通同类，独立统计 | 上季末投资者合计持有量，下一季第 5 个深股通交易日公布 |
| `ShanghaiSouth` 港股通（沪） | 2014-11-17，HK:XHKG | 买卖金额及笔数、成交总额及总笔数、ETF 成交总额、活跃前十证券及其买卖和成交总额 | 每个对应港股通交易日收市后 |
| `ShenzhenSouth` 港股通（深） | 2016-12-05，HK:XHKG | 与港股通（沪）同类，独立统计 | 每个对应港股通交易日收市后 |

上述交易统计按日收市后公布，另有月度和年度汇总，详见[上交所通知](https://www.sse.com.cn/lawandrules/sselawsrules2025/global/hkexsc/c/c_20250613_10781806.shtml)与[深交所通知](https://www.szse.cn/szhk/hkbussiness/news/t20240726_608353.html)。本地按实际资料的 `Daily`、`Monthly`、`Yearly` 分开查询，月、季、年使用相应自然期末作统计标签，`Published` 另记真实发布时间。正式披露的个券成交额须提供原榜 `Rank`（1 到 10），不能把前十名当作全部标的。

- 材料须分阶段核查。[港交所实施通告](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/HKSCC/2024/cc_HKSCC_NOM_217_2024.pdf#page=1)确认北向盘中成交信息及额度调整于 2024 年 5 月 13 日实施，余下调整自 8 月 19 日实施。前一界线前的北向公开盘中记录仅按有日期和实际时刻的买卖或成交总额 `Snapshot` 处理，不能当作原生一分钟增量。后一界线前的日级方向、持仓等同样须有当期披露资料，不能据表中业务起点推定连续可用。
- `ConnectBuy`、`ConnectSell`、`ConnectTurnover`、`ConnectETFTurnover` 为金额。`ConnectTrades`、`ConnectBuyTrades`、`ConnectSellTrades` 填非负整数 `Count`。`ConnectNet` 只保留显式提供的净额。调整后正式交易统计不把总额拆成方向，也不另造直接披露的净额。币种按原表核实，南向港元成交额和人民币额度不能相减。
- 按[交易所问答](https://www.szse.cn/aboutus/trends/news/t20240412_606836.html)，调整后当日额度余额达到或超过 30% 时显示额度充足，低于 30% 时公布余额。`ConnectQuota` 按盘中快照单列。仅有状态就填 `QuotaSufficient=true`，无金额时既不填零也不按上限估算。额度使用不等于成交。
- `ConnectHolding` 按股或基金份额归一。北向季末持仓用 `Quarterly`。提供 `NorthCalendar` 时必须是对应通道的交易日历，用于排除早于下一季第 5 个通道交易日的错误发布日期。没有日历时只排除不足 5 个自然日的明显矛盾，不能据此确定第 5 个交易日。程序不会从日历生成发布时间。`ConnectHoldingChange` 仅供另有依据的独立观测或估算，须保留 `Previous` 比较日。不能据持仓差、结算日、额度或成交总额推算北向实时净买入。
- 用 `ConnectQuery.Expected` 提供该通道、字段与频率的预期统计点。以真实通道安排为准，不能拿 A 股或港股日历单独替代。单个日、月、季或年末查询默认检查该点。多日和盘中查询未声明预期点时，`ScheduleKnown=false`，仅列实际收录记录。`ErrConnectField` 表示本实现核对的公开机制不提供该字段或频率，`ErrFlowPending` 表示尚未公布，预期观察点缺报或整条通道无数据匹配 `model.ErrNotCovered`。部分覆盖匹配 `model.ErrPartial`，仍可查可见点。金额或笔数为零须有明确数值。

当某个观察点有记录但数值为空或来源占位符时，`QueryConnect` 在 `Records` 保留原行及 `MissingEmpty` 或 `MissingPlaceholder`，同时在 `Gaps` 标出该点。结果匹配 `model.ErrPartial` 和 `model.ErrNotCovered`。明确的零金额、零笔数和只披露额度充足的合法状态不记作缺口。

## 验证边界

独立消费模块对公开材料中的个别事实人工核对。可知日期取所用报道的发布日期，不外推交易所或供应商原始发布时间。未保留原表或接入行情接口。

- 个股选[2013 年 7 月 9 日报道](https://www.jjckb.cn/2013-07/09/content_454700.htm)中隆平高科 7 月 8 日的盘后大单净流入，用[定期报告](https://static.cninfo.com.cn/finalpage/2013-08-28/63010645.PDF#page=30)核对当时的证券身份。ETF 选[华泰柏瑞沪深 300 ETF 案例](https://www.cifangquant.com/docs/posts/etf-creation-vs-main-flow)中 2026 年 11 月 25 日的场内主力净流出，用[基金资料](https://static.cninfo.com.cn/finalpage/2025-03-25/1222884785.PDF#page=1)核对交易代码。两项均按估算处理，核对金额单位和方向。未取得完整分档阈值与配套正式日历，未将申赎变化作为分档成交，也未给出多日合计。
- 按[人民网刊载的沪港通开通首日报道](https://finance.people.com.cn/stock/n/2014/1118/c67815-26045079.html)核对沪股通卖出零值和港股通（沪）买入港元金额。按[经济参考网刊载的深港通首日报道](https://www.jjckb.cn/2016-12/06/c_135883481.htm)核对深股通买入人民币金额和港股通（深）买入港元金额。只核对报道转述的交易所单项事实，未拿额度替代成交。
- [合成通道测试](../flow/connect_test.go)另验机制切换、个券市场、季末持有数量、发布日期、变更前后的真零与缺口、独立观测和供应商估算隔离。无合法原生分钟样本和整段供应商 120 日历史，未验证这两类在线覆盖。[同花顺北向路径](sources/access.md#s08)及其他未准入来源仍保持关闭。

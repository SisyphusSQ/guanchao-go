# 融资融券明细与市场对账

```sh
go run ./examples/margin
```

[离线示例](../examples/margin/main.go)中，当前标的的融资余额为 2 万元，合成总表含已调出标的，融资余额为 23,000 元。两个范围相减得到 3,000 元，但不能据此判断报错或认定差额全由某一只证券产生。当日融资买入额可比，差额为零。个股有融券余量 500 股，未披露余额金额。

## 从单日原报进入对账

| 产品 | 构造与端点 | 原始口径 |
| --- | --- | --- |
| [QuantSonar](sources/quantsonar.md#quantsonar) 的 PRO 两融明细 | `quantsonar.Margins`，`flow.ReportedMarginEndpoint()` | 单票元、股 |
| [智元星火](sources/sparkdata.md#sparkdata) 的个股两融 | `sparkdata.NewMarginDetailClient`，同一明细端点 | 单票元、股 |
| 智元星火两融市场交易统计 | `sparkdata.NewMarginMarketClient`，`sparkdata.MarginMarketEndpoint()` | 市场总表原数，倍率另证 |

智元星火的明细和总表只在当次任务中临时对照，按[使用期限和清理](sources/sparkdata.md#使用期限和清理)处理。下文的自有资料和历史版本须另有授权，不能将在线结果转成离线明细库或可还原原数的差异表。

[单产品调用示例](../examples/marginreports/main.go)默认不联网。确认有对应账户、权益、运行许可、历史身份和剩余额度后，配置 `QUANTSONAR_API_KEY` 或 `SPARKDATA_API_KEY`，再给所选的一条命令加 `-online`。例中使用 2025-09-19 和沪市 600000，汇总的市场参数必须填已核实的字典编码。程序不试用、不自动换源，只输出状态与计数，部分结果也返回非零。

```sh
go run ./examples/marginreports
go run ./examples/marginreports -product spark-detail -server
go run ./examples/marginreports -product spark-market -server -market-code "$SPARKDATA_SHANGHAI_CODE"
```

使用 `flow.TradingDayQuery{ID: id, Day: day, ConfirmedCNY: true}` 获取单日单股原报。取每条记录的 `Fields` 对照下表。缺列无键，空数值带 `MissingEmpty`，实报零保留数字。未核实当日标的范围、正式披露时间和版本时，`flow.ErrMarginCoverage` 与可用记录并存。空响应是未覆盖，不能据此认定无资格、暂停披露或余额为零。

本人另有原始依据时，才能把历史身份、`Published`、`Scope`、`Membership`、`BalanceScope` 和已知修订等写入不带数值的 `flow.MarginInput`，调用 `reported.WithDisclosure(input)` 关联明细。未确认的纳入状态留空。当前名单、抓取或服务生成时间不能代用。市场汇总要先独立核实场所、币种、量纲、统计范围和版本，按明示单位用原数构建无 ID 的总表。组合市场或混合股与份的总数不得归给单个交易所。不同来源分别建档，不把一个来源的明细混入另一来源的总表。

## 怎么查

- 按[交易日历](../calendar)核实交易日期，按[证券目录](../security)还原当时的证券身份，并根据当时生效的两融标的范围判断纳入状态。不得用当前名单回填历史，停牌也不等于已被调出。每个场所的每个交易日对应一个 `flow.MarginSeries`，包括原始明细 `Details` 与来源实报总表 `Totals`。禁止将本地明细加总后填入总表。
- 将有权处理的资料交给 `flow.NewMarginSource(name, pageSize, series...)`，查询前用 `source.Register(client)` 注册，选择 `model.MethodCustom`。在本人已获准的服务器使用 `source.RegisterFor(client, guanchao.Server|guanchao.Scheduled)`。拒权、额度耗尽、限流或取消后停止其余请求，已取部分与错误一起返回，未查总表时 `Official` 为空。`DetailsComplete`、`TotalsComplete` 只对各自当日披露范围生效。局部摘录保留 false，缺整表或缺日期时不从其他日期、市场或来源补数。
- `flow.QueryMargin(ctx, client, selection, q)` 要求 `Date` 和 `AsOf`。省略 `Venue` 和 `ID` 时分别核沪深北。指定场所只对该场所做明细和总表对账。指定完整证券标识 `ID` 时只查该标的明细。`MarginDetailEndpoint()` 和 `MarginTotalEndpoint()` 提供自定义适配器注册与原始分页，后者要求 `MarginRequest.Total` 为真。原始页未经截止时点筛选。使用外部 Provider 时应设上下文截止时间及 `guanchao.WithPageLimit`。
- 先检查返回错误和 `MarginReport.Completeness`，再检查 `Markets` 中各场所的明细与总表。`Partial` 仍保留可见记录。缺报、续页中断和未覆盖不按零处理。`Complete` 表示请求的披露范围完整，不能保证每个字段都披露或可以直接作等式核对。

## 字段表

`Fields` 只录直接披露项，未披露的键不填写。空字段、来源占位符用 `model.Value.Missing`，实际零有数值。`MarginRow.Raw` 保留原始输入，`Values[field].Source` 和 `Normalized` 分列原单位与归一单位。金额按声明币种折合主单位，支持元、万元、亿元等数量级，不换汇。股票的股、万股归一为股，ETF 和基金的份、万份归一为份。无明确统一计量依据的混合数量不能按股或份填入。

| 字段 | 业务含义 | 核对时点或窗口 |
| --- | --- | --- |
| `FinancingBalance` | 融资余额金额 | 期末存量 |
| `FinancingBought` | 融资买入额 | 当日发生额 |
| `FinancingRepaid` | 融资偿还额 | 当日发生额 |
| `LendingRemaining` | 融券余量，股或份 | 期末存量 |
| `LendingSold` | 融券卖出量，股或份 | 当日发生量 |
| `LendingRepaid` | 融券偿还量，股或份 | 当日发生量 |
| `LendingBalance` | 融券余额金额，也称融券余量金额 | 期末存量 |
| `MarginBalance` | 融资融券余额金额 | 期末存量 |

保留来源偿还字段的调整口径。不能由相邻余额之差推导当天买入、卖出或偿还，不能由融券数量和最新价格补算缺失金额。若来源只公布融资融券余额合计，不反解它的分项。余额、发生额和数量不能混加。

## 披露、回补与比较

明细和总表均先判断版本是否已可见，再将首次披露换算到上海日期。只有发布地日期时保留整个自然日的可能范围。最晚一天仍早于交易日报 `model.ErrInvalidTime`，范围跨过交易日零点且包含前一日报 `model.ErrTimeUncertain`。有问题的证券不参与合计，其余已知数据仍可单独查看。

1. `MarginInput.Published` 填首次公开时刻或日期及时区，`Revised` 填更正公开依据。修订应提供完整版本，不从旧版沿用缺列。`Version` 是公开标识，`Backfill` 标明来源回补。有权使用的原始来源、媒体摘录及不同版本资料要保留各自的依据。不同来源不混用同一个来源名。
2. 同一场所同日内，按 `MarginScope.Code`、币种和证券身份选择截止时点已公开的最新版本。总表 `ID` 留空。完全重放见 `Duplicates`，旧版本见 `Previous`。同一时刻存在不同版本、或日期级披露无法判定先后时保留冲突，不按取页顺序决断。仅知发布日期时，当天报 `model.ErrTimeUncertain`，次日才确认可见。未来记录不提前返回，只有部分证券已公开时不能声称整表完整。
3. `MarginMembership` 明示历史明细归属。`MarginActive` 纳入当前标的。`MarginRemoved` 为已调出，`MarginExcluded` 为范围外，未知留空。`Audits` 分别列出 `Active`、`Removed`、`Excluded`、`Unknown` 与 `Backfilled`。总表还可用 `OmittedAssets` 标记未覆盖的其他品种，例如债券。该实现只解析股票、ETF 和基金的明细，其他计量体系须单列缺口。
4. `BalanceScope` 按各自原表声明。`CurrentBalances` 限当前标的，`IncludingRemoved` 含已调出标的未结存量。明细版本之间应声明相同范围。在明确含已调出存量时，其余额和余量才参与存量合计，当日发生额仍只统计当前标的。存量范围未知、矛盾或两表不同时，余额与余量不能完整比较。
5. `Comparisons` 按字段、单位分列。`Participating` 为有数值的参与数，`Detail.Known` 为该部分的合计，`Detail.Missing` 为已纳入但缺数的行数。`Reported` 单列来源总表。`Difference` 为同口径编号、币种、字段和单位下的总表减可加部分。没有共同项时差额为空。口径编号或币种不匹配时分组且返回 `ErrMarginScope`。
6. 只有双侧披露覆盖完整、无缺项和范围外品种、单位一致且统计范围相符时，`Comparable` 才为真。即使差额为零，也须先检查该标志。混合股与份的数量分别保留，不判作完整同单位总数。部分覆盖的差额仅定位未覆盖部分，无法据此确定每个缺失标的的数值。

## 市场与历史范围

- [沪深试点启动公告](https://www.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20150912_3988381.shtml)与[深交所通知](https://www.szse.cn/disclosure/notice/general/t20100330_500401.html)给出的起点为 2010 年 3 月 31 日。[北交所公告](https://www.bse.cn/important_news/200015060.html)给出的起点为 2023 年 2 月 13 日。业务起点不能证明某日某证券在标的范围内，也不代表历史接口的可用深度。来源只覆盖实际提供的历史交易日。
- [上交所明细](https://www.sse.com.cn/market/othersdata/margin/detail/)区分证券种类及其数量单位，[汇总说明](https://www.sse.com.cn/market/othersdata/margin/sum/)区分融券余量和对应金额。汇总还可含被调出证券的存量。[北交所信息说明](https://www.bse.cn/disclosure/rzrq_trans_list.html)也区分当前标的与调出后的存量。不要默认当日明细可还原所有总表数字。
- [深交所投资者问答](https://investor.szse.cn/knowledge/stock/margin/t20190724_568897.html)说明了前一交易日标的和市场信息的披露安排。使用实际资料的公开依据，不根据“开市前”填造精确时刻，不把一种市场的字段、偿还口径或单位套到其他市场。

## 验证记录

选择沪深试点首日，在独立消费模块分两份材料人工抽查。依据[经济观察网 2010 年 4 月 1 日报道](https://www.eeo.com.cn/finance/other/2010/04/01/166561.shtml)，核对沪市中国联通、深市深发展 A 各自融券卖出量和本市汇总量，分场所复算局部差额。依据[央视财经 2010 年 4 月 2 日刊载的首日明细报道](https://jingji.cntv.cn/20100402/100885.shtml)，核对沪市个股的卖出、偿还及余量，深市个股的融资余额，两市各自的融资买入额和融券余额金额。按报道披露精度及各自发布日期核对，分别验证万元换算、缺少个股余额金额时留空、单票和市场路径、日期级可见性。两份材料均按摘录处理，未由首日样本外推历史覆盖。

北交所另选 2023 年 2 月 13 日业务首日。按[次日刊载的公开报道](https://www.36kr.com/p/2131236645432321)与[智新电子 2023 年报摘要](https://static.cninfo.com.cn/finalpage/2024-04-26/1219889785.PDF#page=1)确认当时标识，核对单券以元计的融资买入额与本市以万元计的融资买入额，以[中国投资者网投教资料第 10 页](https://www.investor.org.cn/xxzx/tjzl/tjnrgmjytx/bk/kj/jyxl_3786/202311/P020231121542928342775.pdf#page=10)核对市场总额。独立消费模块得到预期的局部差额，未标为完整可比。报道的融资余额前后数字不一致，未采纳该字段和以此推算的偿还额。

[合成用例](../flow/margin_test.go)另核对调出范围一致与不一致、回补与修订、万股与万份分列、万元与亿元、缺报、缺列和分页中断。以上均为少量公开事实人工核对，未保存原表，不代表已验收交易所全量数据或供应商账户。交易所直连仍按[来源准入](sources/access.md)关闭。

另以 2023 年 2 月 13 日北交所为例，对照[融资买入成交额前三只股票](https://www.ccnew.com/main/a/20230214/1905730.shtml)、[全场所报道](https://www.cs.com.cn/xwzx/hg/202302/t20230214_6323196.html)和[当期证券代码](https://static.cninfo.com.cn/finalpage/2023-03-30/1216287065.PDF#page=45)。三只的合计为 203.43 万元，较市场合计少 168.88 万元。只把 2 月 14 日当作所取报道的日期级公开依据，不能认作交易所的精确发布时间。五个沪深北个股摘录在所用报道日内均未提前展示，次日的摘录仍为部分覆盖。融券卖出金额不能换作股数。未使用付费产品验证这组历史事实。

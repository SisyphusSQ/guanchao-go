# 退市、更名和换码股票的原价日线

用稳定的 `security.ID` 查历史。今天的目录可能删掉已退市证券，也可能把同一代码分配给另一只证券。[示例](../examples/historicaldaily/main.go)按沪市 688086 的[实际公告](history.md#复核结果与范围)区分整理期最后交易日、已结束交易待摘牌和已终止上市。

```sh
go run ./examples/historicaldaily
go run ./examples/historicaldaily -personal-research
```

第一条仅在本机核对身份。第二条要求已确认本人有权使用、证券及适用日期无误、额度充足，按 2023-06-30 取一次原价文件。仅在本人的获准服务器上定时使用时加 `-scheduled`。

## 先核身份，再查行情

1. 按[历史证券资料](stock-history.md)建立 `security.History` 和 `security.Directory`，使用同一套稳定键、场所和资产。按披露版本填写 `Published`、`Revised` 和证据编号，按实际生效区间填写 `Dates`。分别记录更名、旧代码失效及新代码生效。公告计划、今天的名称、文件首尾记录均不足以单独确认历史身份。
2. 只核一只股票用 `history.StockAt(ctx, directory, security.HistoryQuery{...})`。同一快照内同日同一身份或同一场所规范标识不得重复。明确的个股条目可单独确认，不能据此设置整份目录完整。核全场范围用 `history.StockPool`。
3. `stock.QueryHistoricalDaily(ctx, client, selection, history, directory, request)` 接收沪深北股票的 `Scope`、稳定 `ID`、严格递增的 `Days` 和 `AsOf`。先核完全部指定日期，再以[同一来源的日线批次](daily-batch.md)查询。只合并相同规范标识的连续自然日，缺一天即拆段。需要跨周或跨假期时先估算各段请求数。不会滚动下载全部证券。
4. 选择已确认的生命周期边界日，以及结合[场所日历](cn-calendar.md)和个股停复牌、来源口径确认应有记录的日子。上市阶段本身不能证明发生交易。日期必须早于 `AsOf` 在上海的当地日，不能用整根日线回看当日盘中。截止点控制的是身份与阶段，取得的行情可能包含后来的修订。保留 `Meta.Collected`、`Version` 和 `Status`，不得倒推历史当时已经取得。

| 所见依据 | 查询行为 |
| --- | --- |
| 尚未上市、暂停上市、交易结束待摘牌或已退市 | 保留已知阶段，不请求该日行情。待摘牌仍可能在上市范围内 |
| 上市或退市整理期，且当日身份已核 | 用该日场所及有效代码查未复权行情，名称缺失或冲突单报 |
| 身份或阶段缺失、版本冲突、发布日期精度不足 | 未核实的日子不发请求，检查 `model.ErrNotCovered`、`security.ErrHistoryConflict`、`model.ErrVersionConflict` 或 `model.ErrTimeUncertain` |
| 代码和阶段有效，来源缺文件、缺日或历史太短 | 保留身份及失败区间，区分下载未覆盖、`stock.ErrMissingDay` 和请求前未覆盖，不能据此判断已经退市 |

`States` 按输入日期对齐，含历史、名录及对应版本信息。按 `Quotes[i].Request.Dates` 关联已规划的行情段。没有适用日期时行情段数为零。每段承载唯一行、重复、冲突和应报缺日，四价为每股货币主单位，成交量为股，成交额为同币种主单位，另保留原值、单位和换算依据。拒权、限流、额度耗尽或取消时检查 `Skipped`，不会自动切源。存在错误时先检查各项结果再决定是否使用。跳过或分派前被拒的零值结果不能作为有效的 `model.Result` 编码。

<a id="moneytree"></a>
## MoneyTree

2026-12-30 核对[产品说明](https://money-tree.eyunzhu.com/api)和[日线准入条件](daily-batch.md#moneytree)。只在本人控制的设备上做获权的个人非商业研究。按出口 IP 共享每分钟 5 次、每小时 50 次、每日 200 次的匿名签发额度，缓存命中仍计数。多进程和不同客户端由应用统筹，拒权即停，禁止扫库或转发。

普通 `moneytree.NewClient` 的范围不变。独立的 `moneytree.NewHistoricalClient` 使用 `[]moneytree.HistoricalCNY`，不能混填 `Config.ConfirmedCNY`。每条包含已核实的人民币 A 股 `ID`、有效区间 `Dates` 和公开证据编号 `Reference`。每段行情请求须完全落入同一条确认区间。默认只查个股原价文件，`ByDate: true` 只查指定日截面。两种文件不会自动轮换，也不改写代码。适配器不会替用户审核公告或根据代码猜测币种。

- 沪深采用[既有候选代码范围](daily-batch.md#moneytree)，由调用方逐券核实。
- 北市原代码按[对照表](https://www.bse.cn/code_mapping/200025792.html)核实，候选前缀为 43、83、87。历史入口限定在[北交所开市](https://www.bse.cn/company/introduce.html)至[存量代码切换](https://www.bse.cn/important_news/200026735.html)之前，即 2021-11-15 至 2025-10-08。实际适用日期另看各券证据。原精选层挂牌日不替代北交所上市日。
- 存量转换的 920 代码最早从 2025-10-09 起核实。只有确认为原生发行的 920 才设置 `Original920: true`。本入口对此类股票核实的最早边界为 2024-05-30，不能据此推及其他股票。
- [TickFlow](daily-batch.md#tickflow) 的沪深日线仍沿用 2024 年以来的已核范围，不接北市。明确选择该来源时不会回补更早日期。

## 本机核对与缺口

2026-12-30 上海时间，Darwin arm64、Go 1.25.0、CGO 关闭，独立开发工程通过本地替换调用。本次 MoneyTree 共发 7 次签发及对应文件请求，包含目录、5 次个股文件和一次独立的日期截面调查。目录 5,903 条，仍缺独立总数。TickFlow 实际发出 1 次请求。核对 8 条未复权日线的四价、量、额，48 项原值与独立有理数换算全部一致，均保留未定稿状态。没有保存或转发来源原件。

| 证券 | 样本和证据 |
| --- | --- |
| 002711.SZ | [更名前后及暂停上市](history.md#复核结果与范围)。个股文件覆盖 2014-01-27 至 2021-07-14，核 2015-08-17、18 两日。上市前和暂停上市日没有请求。TickFlow 对这两天在发送前报未覆盖 |
| 688086.SH | [整理期及终止](history.md#复核结果与范围)。文件覆盖 2020-02-26 至 2023-06-30，核末两日。2023-07-06 已结束交易，次日终止上市，均未取价 |
| 832000.BJ → 920000.BJ | [普通股依据](https://www.bse.cn/disclosure/2023/2023-10-30/89156197723e4f79be727f302a0439ca.pdf#page=1)、[上市日](https://www.bse.cn/disclosure/2026/2026-04-21/00b09b603c6f4560b79b71e972a04284.pdf#page=6)和对照表第 214 项。2025-09-30 旧码个股文件返回 404。另核该日截面 5,423 行，只见换码后的代码，旧码明确缺日。新码只核 2025-10-09，不借用其回填历史 |
| 920002.BJ | [首日](https://www.bse.cn/issue_report_meeting/200021986.html)及[人民币普通股依据](https://www.bse.cn/disclosure/2024/2024-12-16/95191d41dd8c455c9c9e9476de314786.pdf#page=1)，核 2024-05-30 首日 |
| 000001.SZ | [正常在市证券](https://static.cninfo.com.cn/finalpage/2025-10-25/1224735526.PDF#page=1)，核 TickFlow 2025-09-29、30 两日 |

与 v0.1.0 相比新增单券历史身份和日线组合入口，既有调用无须更改。没有证实北市旧码日线可得。恢复时需获得对应场所、期间及代码有独立依据的原价资料，再核单位、复权和换码前后边界。仍需在个人服务器用无本地替换的独立工程按额度复验，不能用本机分派测试替代。

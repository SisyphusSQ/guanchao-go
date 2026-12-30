# 猫爪证券原报

<a id="meoz"></a>

查单只境内股票当次的上市资料、曾用名、日级风险标记、停复牌和新股申购。各项原报均不能替代[已核准的证券沿革](../stock-history.md)。接入条件核对日为 2026-12-31，上海时间。

## 使用条件

先查[账户边界](m2-accounts.md#meoz)、[接口说明](https://meoz.cn/docs/query)与[套餐规则](https://meoz.cn/pricing)。本人须分别核实指定产品、服务中心、证券与日期范围、个人研究、服务器非交互与自动调用权、共享预算。SDK 不开通服务，不推定允许留存、展示或转发。无权、失权、收到等待信号均先停。无账户时仅做本地预检，不能确认上游可用性。

- `meoz.NewIntradayClient` 显式选择 `Products` 和 `Center`。`meoz.Shenzhen` 与 `meoz.Shanghai` 分别对应 `sz`、`sh` 中心。请求固定发往所选中心的 HTTPS 6688 端口 `/api`，用 POST JSON 体的 `apikey` 鉴权。中心与挂牌场所是两个维度。不给其他中心、交易监管或历史库授权。使用可信单跳传输，禁止记录请求体、密钥、上游响应或原始错误。
- 客户端共享单并发，每秒最多两次、间隔至少半秒。按套餐有单接口每日百次限制的可能，日内客户端保守限制为滚动 24 小时合计一百次。账户的日内、历史、其他进程及跨站总额由本人协调。可用 `Windows` 加严。本地限额不代表有权使用这些次数。每次查询只发一次，无自动重试、切换中心或后台任务。
- 显式指定 `model.InstrumentID`。沪深限[已核 A 股候选段](../tdx.md)，北市允许已核身份的六位新码或旧码。需另凭当时场所、币种、代码有效期与账户产品范围核实身份，不会自动转换旧码。三个场所的准入均不证明上游有该证券的资料。

[示例程序](../../examples/meoz/stocks/main.go)默认不联网。以下命令只核对客户端、产品和查询范围。

```sh
go run ./examples/meoz/stocks -center sz -product namechange -venue XSHE -code 002711 -start 2015-08-01 -end 2015-08-31
go run ./examples/meoz/stocks -center sh -product stockbasic -venue XSHG -code 688086 -status D
go run ./examples/meoz/stocks -center sz -product stockbasic -venue BJSE -code 832317 -status D
```

仅在逐项满足条件后，由本人安全传入 `MEOZ_API_KEY`，在所选命令追加 `-online`。示例以 `Server | Scheduled` 发一次请求，只显示条数、完整性、缺口数和错误分类。部分结果也会非零退出。业务代码通过 `guanchao.Query` 分开检查 `Records`、`Failures` 与错误。日期按 `Asia/Shanghai` 解释。获取时间见 `Meta.Collected`，不能据此推定上游发布日期。

## stockbasic

[基本信息 v1.0.52](https://meoz.cn/docs/query/stock/basic) 对应 `meoz.StockBasics` 和 `meoz.ListingEndpoint()`。用 `ListingQuery` 明示状态 L、D、P，分别表示上市、退市和暂停上市。P 不能说明当日停复牌。参数传一只股票的六位 `symbols`、`exchange`（SSE、SZSE 或 BSE）和 `list_status`，不接受空状态，不在无结果时改查其他状态。

`ReportedListing` 保留完整代码、名称、全名、交易所、货币、所报状态、上市和退市日期。重复身份不选取其一。所报代码、后缀、非空交易所及状态必须匹配，非人民币另行处理。日期未报留空，其他可空字段保留 nil。已退市却缺退市日等情况返回部分记录。完整仅表示本次过滤下的单券必要字段可读，不能证明历次暂停上市、恢复、退市过渡期或计划日期已执行。

## namechange

[曾用名 v1.0.59](https://meoz.cn/docs/query/stock/namechange) 对应 `meoz.NameChanges` 和 `meoz.NameChangeEndpoint()`。用 `NameChangeQuery.Announcements` 传**公告日闭区间**，底层为 `ann_startdate` 与 `ann_enddate`。返回七列沿用[单页名称段](../stock-history.md#读取获权的名称段响应)。生效日可以晚于查询结束日。公告日缺报不推定已公开，空结束日不保证至今有效。用六位数字请求，按照响应的完整证券代码逐条核对。

`Limit` 默认 500，最多 2,000，`Offset` 从零起。非空满页或非首段保留 `meoz.ErrPageBoundary` 和 `guanchao.ErrTruncated`，无法断定已读完整。只有在另证同一版本和范围后才能继续使用原始行偏移，不能按成功行数递增。来源列明有 321 个标准代码缺历史，另有一个特殊代码不支持。短页同样不能证明历史完整，有记录时通过 `meoz.ErrStockHistory` 明示缺口。无记录返回未覆盖。不能把空页解释为未发生改名。

## 交易日与裸码

`meoz.StockDayQuery` 只查本人已核对的单券和一个交易日。按协议只传六位 `symbols` 和 `enddate`。响应没有场所，需要独立核实该日唯一有效身份、交易场所、币种及范围。回报的 `ID` 来自核实过的请求，`Symbol` 来自原始行。不能证明该日唯一对应时不得使用。拒绝跨日、跨代码行，不自动切换证券或换码。

北市候选沿用[历史日线的日期依据](../historical-daily.md)。43、83、87 开头的旧码仅接受 2021-11-15 至 2025-10-08。存量转换的 920 从 2025-10-09 起可查。只有确认原生 920 才可设 `Original920`（示例 `-original920`），仍不早于 2024-05-30。日期边界不能替代单券公告。

## st

[日级标记 v1.0.52](https://meoz.cn/docs/query/stock/st) 对应 `meoz.STFlags`、`meoz.STEndpoint()` 和 `ReportedST`。例如 `go run ./examples/meoz/stocks -product st -venue XSHG -code 600696 -day 2026-03-12` 仅预检请求。取得权益后，按[警示事件记录](../risk-history.md)分别核对实施前、实施后、撤销及多事项并存的日期。

保留原报交易日、裸码、名称、类型和类型说明。类型只能取原报的 ST、*ST 或 nil。名称与类型分别保留，不能从简称推断警示类别。即使当天有多条也不自动合并。缺少正式实施日、独立原因、公告可见时间、撤销与修订链。有记录时返回部分结果及 `meoz.ErrStockHistory`，没有标记时为未覆盖，均不能据此认定当日可交易。

## suspend

[停复牌 v1.0.52](https://meoz.cn/docs/query/stock/suspend) 对应 `meoz.Suspensions`、`meoz.SuspensionEndpoint()` 和 `ReportedSuspension`。用 `go run ./examples/meoz/stocks -product suspend -venue XSHE -code 000959 -day 2026-03-12` 预检单券单日请求。它与日级 ST 标记分开授权，均须符合[交易日与裸码](#交易日与裸码)条件。

逐行保留六位原码、交易日、S 或 R 与来源原文时段。同日多次临停如实列出。类型不明不推断，时段空缺不推断全天。类型 R 和时段终点均不能证明交易已实际恢复，不能据此补齐停牌原因、预计复牌、准确复牌时刻或修订信息。没有记录时未覆盖，有记录时保留 `meoz.ErrStockHistory`。使用[停复牌核对流程](../stock-suspensions.md)另以公告和场所日历核准开市、临时调整、复牌后再停牌与当天缺行情。真实服务仍需逐场所核对同日多行、预告、实际复牌及正常交易样本。

## new_share

使用历史库 `meoz.NewHistoryClient` 单独选择 `meoz.NewShares`。按[新股发行 v1.0.52](https://meoz.cn/docs/query/history/stock/new-share)向 `https://hist.meoz.cn:6688/api` 发送单次 HTTPS POST，JSON 体以 `apikey` 鉴权。无日内中心切换，不向 VIP 节点发请求。历史库客户端共享每秒两次和滚动 24 小时十万次，须用 `Windows` 另核更低的账户与产品限额，跨客户端、站点和其他进程仍需自行预留。原站的北京时间 15:35 至次日 08:05、每半小时一次是供应商受日历及就绪状态约束的采集安排，不能保证发布或回报时点。

`meoz.NewShareEndpoint()` 用 `NewShareQuery.ID` 的完整股票代码及 SH、SZ 或 BJ 请求单券，`Subscriptions` 是申购日闭区间，另传 `ListedDay` 时按上市日取交集。按申购日检查覆盖。每次一页，`Limit` 默认 200、最多 6000。非空且满页或非首段时检查 `meoz.ErrPageBoundary` 和 `guanchao.ErrTruncated`。日期、代码越界单独报错。不能用成功行数量计算原始偏移。

`ReportedNewShare` 包含[离线默认十三列及单位说明](../ipo-history.md#从猫爪数据核对一页历史)，另有中签结果公布日 `DeclarationDate` 和缴款日 `PaymentDate`。两者均不能代替发行日、首次披露日或确认实施的时点。只查已核人民币普通股。无回报为未覆盖，有记录保留 `meoz.ErrStockHistory`。日程版本、变更、暂缓、取消及实际上市要另凭发行人和交易所资料核实。

[单券示例](../../examples/meoz/ipo/main.go)默认仅检查请求。运行 `go run ./examples/meoz/ipo -listed 2020-07-16` 核对沪市股票代码 688981 的申购区间和所报上市日交集。另可用 `-venue BJSE -code 920191 -start 2026-04-09 -end 2026-04-09` 核对北市。仅在本人获权后按前述方式传入密钥并追加 `-online`，仅汇总条数和缺口。无账户实测，仍须与[发行公告及事后材料](../ipo-history.md#公开材料核对范围)逐市场交叉核对。

## 错误与实证

HTTP 401、403 及同义业务码按拒权，429 按限流。业务码 1002 表示结果尚未准备好。拒权、限流和过期不继续取数。错证券或越界的记录不用于当前查询，其他可读记录仍然保留。空结果不能证明状态不存在。

受控响应仅核对请求、响应映射与停止条件。缺少已核准账户，未向产品发起实测。完整验收需在个人服务器的无本地替换独立工程逐项核实真实响应、可用市场与日期、套餐及保留条件。用[更名和退出样本](../stock-history.md#来源核对与未验范围)对比正式公告、原码和当时有效身份，分别保留首次可见日、变更生效日与资料修订依据。

# 猫爪证券原报

<a id="meoz"></a>

查单只境内股票当次的上市资料和曾用名。两种产品均不能替代[已核准的证券沿革](../stock-history.md)。接入条件核对日为 2026-12-31，上海时间。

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

## 错误与实证

HTTP 401、403 及同义业务码按拒权，429 按限流。业务码 1002 表示结果尚未准备好。拒权、限流和过期不继续取数。错证券或越界的记录不用于当前查询，其他可读记录仍然保留。空结果不能证明状态不存在。

受控响应仅核对请求、响应映射与停止条件。缺少已核准账户，未向产品发起实测。完整验收需在个人服务器的无本地替换独立工程逐项核实真实响应、可用市场与日期、套餐及保留条件。用[更名和退出样本](../stock-history.md#来源核对与未验范围)对比正式公告、原码和当时有效身份，分别保留首次可见日、变更生效日与资料修订依据。

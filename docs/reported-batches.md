# 逐批查询多券报价

`stock.QueryReportedBatch` 在一次调用中读取指定的沪、深、北证券。沿用[单券原报](reported-quote.md)的日期、时刻、时区、单位和字段缺口。相对 v0.1.0 新增这一入口，原有 `stock.QuerySnapshot` 的未复权输入和对账方法不变。

## 输入与返回

[全市场快照](reported-snapshot.md)另行核实沪深北名单及时间窗口。一次指定一个客户端、一个来源和一份非空的完整证券标识列表。场所和资产不符时分派前拒绝。按首次出现的顺序去重，`Items[i].Positions` 列出该券在原始列表中的全部位置，从零起算。逐组串行，不混用不同来源。全部上报也不代表实时或跨批同步，检查每条的 `Date`、`At`、`Received`、`Delivery` 和 `FreshnessAt`。

- 有可用原报时读 `Quote` 及其 `Meta`，同时检查 `Err` 和 `Failures`。日期级报告没有行情时刻，未知单位保留原数，缺列、空值和零分开。无权、限流、停牌、零成交和没有报价不可互相推定。
- `reported` 表示收到原报，可能有字段缺口。`missing` 表示预期出现但返回中没有该券。`not_covered` 表示不在客户端或产品已核范围内，或来源明确未覆盖。`failed` 表示读取或解析失败。来源未明示无报价时不推断 `no_quote`。
- 等值重复保留在 `Repeats`，只忽略接收时间差异，并报告 `stock.ErrDuplicateQuote`。同券不同内容为 `conflict`，`Quote` 留空，所有不同值存入 `Conflicts`，报告 `guanchao.ErrKeyConflict`。不同输入位置请求同一证券不会造成重复错误。
- `Chunks` 的 `First` 和 `Count` 定位去重后的连续范围。`SourceState` 描述来源读取，空值表示未取得来源结果。`Rows` 计交给对账器的记录，含重复行。`Failures` 保留无法归属单券的缺口。单独查看每组的 `Err` 和逐券结果。错误字段供 Go 进程内判断，输出摘要时应自行提取需要的分类。
- 内置两种路径均无翻页参数，不根据返回条数推测还有下一页。`Total` 只在来源明示且读取成功时提供。其他已注册的单券来源按 [QueryWithTotal](pagination.md) 读到游标终点，再核对去重数量。来源截断、总数不足、游标或快照异常、超时、取消、拒权、限流或额度不足时停止。报价本身明确限流或要求等待时，即使有缓存行也不继续分派。成功响应上的 HTTP 等待头另按下文处理。
- `Skipped` 表示该范围在停止之后没有分派，`Err` 记录停止原因。分派也可能在本地就被拒绝。保留已读记录和中断组，分别查看 `Completeness` 和 `errors.Is(err, model.ErrPartial)`。核实授权和预算恢复后，只重新提交需要的标的。重读为新快照，不能拼作同一时刻。

## AShareAPI 匿名单券组合

即使原报因回显代码不符等错误被拒绝，也要检查同一响应的停止信号。`reason` 为 `rate_limited`、`upstream_rate_limited` 或要求正等待时间时，`errors.Is` 可同时匹配原错误和 `model.ErrRateLimited`，余券标为 `Skipped`。例如错券时还会匹配 `model.ErrProtocol`，错券的价格不会交付。普通降级本身不表示限流。ETF、板块、指数、外围和商品的匿名原报被拒绝时同样保留这两类信息。

成功响应只有有效且尚未届满的 HTTP `Retry-After` 时，[传输层](transport.md)按服务端要求和最短发送间隔中较晚的时刻安排下一次发送。如果发前已知预算不足以等到该时刻，检查 `HTTPWait`、`Attempts == 0` 和 `RetryAfter`。其他进程和客户端不共享这一限制的运行状态，同一出口仍需统一协调。

匿名客户端进入 `DoHTTP` 后，每次 HTTP 请求的总时限为 65 秒。等待 35 秒最短间隔、服务端退避和网络读写均消耗这段预算。此前的客户端串行排队不计入 65 秒。调用方上下文约束整个操作，建议同时核算整批所需的时间和行数。若自定义 `RoundTrip` 还需等待其他进程让出额度，即便 `Attempts == 1`，也可能仍未发到上游。见[实际超时和保留部分结果的例子](workbench.md#stock-session)。

[示例](../examples/reportedbatch/main.go)默认不联网。本人接受条款且核实证券和出口预算后，可在个人服务器非交互运行以下命令。按匿名脚本限制，沪 600000 和深 000001 各至多一次，间隔至少 35 秒。北 920000 在本地报告未覆盖，末项重复沪票复用首项。只显示时效及缺口。属于延迟参照，不能用于盘中真实时延验收。

```sh
go run ./examples/reportedbatch -personal-research -scheduled
```

<a id="tickflow"></a>
## TickFlow 账号 REST

限已获对应市场和标的实时报价权益的本人账号，在受控设备或个人服务器作个人非商业研究。禁止第三方展示、转发或存档。不读环境变量，不自动购买或升级。核实[账号条件](sources/m2-accounts.md#tickflow)、[实时查询说明](https://docs.tickflow.org/zh-hans/api-reference/实时行情/查询实时行情)和[协议](https://docs.tickflow.org/zh-Hans/api-reference/openapi.json)。注册 Free 每分钟 10 次，单批至多 5 只，账号下所有客户端合计。使用 `x-api-key` 请求 `GET /v1/quotes?symbols=...`，客户端最短间隔六秒。此路径未使用标的池、推送或历史接口。

```go
// ids 中可有未确认标的。confirmed 仅列使用者已核实的人民币股票及本人权益。
c, err := tickflow.NewQuoteClient(tickflow.QuoteConfig{
    Token: token, Transport: tr, ConfirmedCNY: confirmed,
}, guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled))
if err != nil {
    return err
}
sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
r, err := stock.QueryReportedBatch(ctx, c, sel, ids)
```

未列入 `ConfirmedCNY` 的标的不发请求。按原报代码和场所对应，乱序不改变关联。不因单券坏行丢掉其他可确认的记录。量额单位无依据时留空，只有核实 REST 产品单位后才能显式设置。实际接收时刻与来源毫秒行情时刻分开。

## 证据与限制

受控用例核对六只沪深北股票拆为五只和一只、重复输入、乱序、缺报、冲突、局部坏行、拒权和限流。单券组合另核对分页末端、取消和截断。不将构造响应当作实盘。还需无替换独立工程在本人服务器持续核实交易时段、真实不可用证券、时效和故障恢复。账号路径缺对应权益，匿名产品不能替代。

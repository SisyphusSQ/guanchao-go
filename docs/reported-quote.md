# 单只股票的报价时间和缺口

`stock.ReportedQuoteEndpoint()` 接收一只完整的沪深北股票标识，返回 `model.Result[stock.ReportedQuote]`。来源各自声明获准的场所。多券请用[批量对账](reported-batches.md)。与 v0.1.0 相比新增这个原报入口，已有 `stock.QueryQuote` 的未复权口径不变。当前两个在线产品均未证明可将报价作为未复权日线使用。

- 通过 `Date` 取交易日期，`Zone` 为上海时区，`At` 为来源实际行情时刻，`Received` 和 `Meta.Collected` 记录本次收到响应的时刻。使用 `v.AgeAt(v.Received.Time())` 计算收到时的报价年龄。只有日期时返回 `model.ErrTimeUncertain`，不能把接收时间、缓存年龄、刷新周期或本地开收盘时间当行情时间。
- `AgeAt` 只算时差。用 `v.FreshnessAt(observed, maxAge)` 判断观察时是否已收到并满足窗口。接收时刻缺失、晚于观察时刻，或行情时刻晚于接收、换算成上海日期后与业务日不符时，均为 `FreshnessUnknown`。例如 09:30 的报价 10:00 才收到，09:31 回放可算出一分钟时差，不能据此判定当时已有报价。
- 已收到且时间证据相符时，前日、来源标旧或超过年龄上限为 `Stale`。当日只有日期且未标旧时仍为 `FreshnessUnknown`。同日有行情时刻、最新价有效、未降级且年龄在上限以内（含上限）才为 `InWindow`，不能据此推定正在交易。
- `Fields` 保留原报。缺列为 nil，空值保留 `Missing`，真实零仍是零。正价格、零成交、停牌和闭市可分别出现。检查 `Session` 的实际标记，缺失时结合[场所日历](cn-calendar.md)和已获权的停复牌依据判断。不得用零成交量或无数据推断停牌。
- 来源不提供时间、昨收等字段或量额单位未知时，核实 `Failures` 和 `model.ErrPartial` 后仍可分析其余字段。原始价格为每股人民币元。按手转股调用 `v.Fields.Volume.Convert(model.UnitShare, v.Lot)`，须先检查字段及单位依据。单笔报告不可用于推断全市场覆盖。
- 只用本人获权的受控设备或个人服务器进行非商业研究，不转发或对外展示，不自动留存。拒权、限流或配额耗尽即停止，不更换来源。多客户端、多进程按同一账号或出口合计。SDK 不启动轮询。

<a id="ashareapi"></a>
## AShareAPI 匿名单票

本人已自行接受[条款](https://ashareapi.com/terms/)并核实用途及所选证券后，可运行[公开示例](../examples/reportedquote/main.go)。默认只显示参数。实际请求一次深市 000001，在本人服务器非交互运行时另加 `-scheduled`。

```sh
go run ./examples/reportedquote -personal-research
```

使用 `ashareapi.NewClient` 并指定 `Products: []ashareapi.Product{ashareapi.MainlandQuote}` 和已确认的 `ConfirmedCNY`。不读凭据。按[报价端点](https://ashareapi.com/docs/endpoints/quote/)和[限制](https://ashareapi.com/pricing/)中较严的匿名脚本口径，每 IP 每分钟 2 次，每次一只、至多 30 条，每日条数和次数均不超过 2,000。客户端串行，最短间隔 35 秒，在滚动 24 小时预算内预留 30 行后才发请求。应用需统筹同一出口的其他客户端、重启和其他流量。

同一客户端启用的匿名产品共用预算。已发请求未收到有效响应、空报或无法确认行数时保留 30 行预扣。合格的非空数组按实收行数计，[涨跌分布](market-breadth.md#ashareapi)另计分组表各行。因错券或无效字段被拒绝的行也计入预算。超过 30 行的响应不交付，已确认的超额行也计入预算。例如累计已用 1,971 行时，不足以再预留 30 行，客户端会在发送前返回 `model.ErrQuota`。

`GET /v1/quote?code=sz000001` 取数组首行，其他行不补昨收。检查响应产品、层级、最新日期及可见的代码。未回显代码时 `Echoed=false`，身份仅依据单票请求关联。上游标识 `multi` 不能证明数据血缘、长期稳定或独立来源。量为手，每手 100 股，额为元，`turnover` 为百分数。

匿名档盘中约五分钟刷新，使用 `Delayed` 及 `RefreshInterval`，实际延迟未知。服务缓存过期与上次成功取数年龄分别记在 `ServiceStale`、`ServiceAge`。上游降级、原因类别和建议等待见 `Degraded`、`Reason`、`RetryAfter`，未知原因仅记 other。按[错误码](https://ashareapi.com/docs/errors/)处理 HTTP 200 且 `ok=false` 或空数组为未覆盖，无数据不能证明当日无报价。空结果要求等待时同时匹配 `model.ErrRateLimited` 和 `model.ErrNotCovered`，后续批次不再分派。明确的限流原因返回限流错误，空结果也遵守服务提供的等待窗口。HTTP 429 既可能为频率限制也可能为日额不足，停止并核查额度。

若收到可用的股票或 ETF 缓存报价，同时报告明确限流或正等待时间，仍可读取已交付行。此时 `Failures` 按证券和原报日期保留 `availability`，查询错误匹配 `model.ErrRateLimited`。仅有普通降级不足以认定限流。其他匿名产品也要检查未交付任何记录时的等待信号。指数、板块和商品日线返回空数组且 `range_capped` 明示裁剪时，同时检查 `guanchao.ErrTruncated` 和 `model.ErrNotCovered`。

匿名查询未交付任何记录时，用 `wait := ashareapi.RetryAfter(err)` 从当次进程内错误提取业务响应明确给出的正 `retry_after_s`，类型为 `time.Duration`。返回零仅表示该错误没有等待时长，不代表允许恢复。批量查询逐项检查实际发出的请求，有记录时读取记录的 `RetryAfter`。应用应按收到各信号的时间计算等待截止时刻，与 HTTP 诊断中的 `RetryAfter`、同一出口已有的等待要求取最晚时刻。SDK 不跨客户端协调，也不会到时自动重试。

<a id="tickflow"></a>
## TickFlow 账号 REST

[本人账号](sources/m2-accounts.md#tickflow)须有相应市场、产品和证券的实时报价权限。注册 Free 档每分钟 10 次，每次最多 5 只。此入口一次一只，按最短六秒间隔串行访问 `GET /v1/quotes?symbols=...`，用 `x-api-key` 头认证。免注册历史服务不提供实时报价，REST 不继承推送或深度权益。真实账号、真实行情和故障恢复未验。

```go
// token 为应用提供的 guanchao.TokenSource，tr 为可信单跳传输。
c, err := tickflow.NewQuoteClient(tickflow.QuoteConfig{
    Transport: tr, Token: token, ConfirmedCNY: []model.InstrumentID{id},
}, guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled))
if err != nil {
    return err
}
selection := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
r, err := guanchao.Query(ctx, c, stock.ReportedQuoteEndpoint(), selection, id)
```

按[查询说明](https://docs.tickflow.org/zh-hans/api-reference/实时行情/查询实时行情)和[官方 OpenAPI](https://docs.tickflow.org/zh-Hans/api-reference/openapi.json)核对地区、证券代码和毫秒时间戳。昨收直接取 `prev_close`。`session` 可为 `pre_market`、`regular`、`after_hours`、`closed`、`halted` 或 `lunch_break`，缺失时留空。报价时刻晚于接收时刻会被拒绝。量为整数，额为数值，接口没有明示单位。只按已核实的账号产品设置 `VolumeUnit` 和 `AmountUnit`，否则原数保留，换算报 `model.ErrUnitMismatch`。不套用日线或推送单位，不宣称零延迟。

## 核对记录

2026-12-30 上海时间 23:51:25，匿名观察深市 000001 一次。次日 00:02:10 和 00:02:49，Darwin arm64 个人服务器上独立 Go 1.25.0 模块以开发树替换，关闭 CGO，按 `Server | Scheduled` 各查沪市 600000 和深市 000001 一次。每次返回 30 行。两份最新行共 14 个字段的原数及独立有理数换算相符。两者均为 12 月 30 日的旧报价，没有行情时刻、昨收、代码回显及停牌标识，服务未标旧，SDK 按跨日标记过期并报告两项缺口。

仅有盘后证据。还要用无本地替换的独立工程，在获权服务器上分时段核对连续交易、收市、真实停牌、零成交、更新与异常恢复。若始终只有日期级报告，仍需有报价时刻的获权来源才能核实真实时延。

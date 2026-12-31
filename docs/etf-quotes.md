# 沪深 ETF 场内报价和分时

上海 2026-12-31 核对。先用[基金资料](fund-reference.md)确认上市份额、场所、交易代码和币种。只支持本人已确认的人民币 ETF。传入 `etf.QuoteRequest{ID: id, Currency: model.CurrencyCNY}`，`ID.Asset` 为 `model.AssetETF`。沪市 5 开头、深市 15、16、18 开头仅筛选候选代码段，不能从号码判定 ETF。场外同名份额、联接基金、指数和股票不自动替代。

## 调用与份额核对

[示例](../examples/etfquotes/main.go)在本地执行 `go run ./examples/etfquotes -product delayed`。选择 `-sz` 取深圳 159915，默认上海 510300。默认只检查参数和注册，不读凭据。本人确认产品、用途、设备、流量和预算后，加 `-online` 只发一次。运行在本人服务器上还要传 `-server`。有缺口时示例列明数量并以非零状态退出。

| 示例产品 | 入口和能力 | 使用限制 |
| --- | --- | --- |
| `delayed` | `ashareapi.NewClient` 选择 `ETFQuote`，查 `etf.ReportedQuoteEndpoint()`，能力 `etf.reported_quote` | 已接受条款的匿名延迟参照，无 Key |
| `tickflow` | `tickflow.NewETFQuoteClient` 列出 `ConfirmedCNY`，查同一单只报价能力 | 本人有权使用对应市场和交易工具的实时 REST 产品，示例使用 `TICKFLOW_API_KEY` |
| `minute` | `ashareapi.NewAccountClient` 选择 `ETFMinute`，查 `ashareapi.ETFMinuteEndpoint()`，能力 `etf.reported_minute` | 本人标准或以上分时账户，单次可扣除多次额度，示例使用 `ASHAREAPI_KEY` |

三项都要求 `admission.PersonalResearch`、受信单跳传输和确实获准的 Local、Server 或 Scheduled 运行环境。仅本人非商业研究。账户由调用方在本机提供，不代开通、轮换密钥、提额或自动换源。跨应用、进程和多个客户端的额度由调用方合计。收到认证、权限、限流或额度错误即停。持有阅读权限不能推导第三方显示、共享和留存权限。

`etf.ReportedQuote` 复用[单券报价原报](reported-quote.md)的字段。用 `row.Value.ResolveListing(ctx, directory, asOf)` 按报价业务日反查产品和份额，再正查交易渠道、存续期与交易币种。缺失币种、币种冲突、同号多解、目录覆盖不全或截止时尚未收到该次响应，都不会建立绑定。分时只有在来源给出实际业务日后才能用 `etf.ResolveListing` 在该日反查。

报价有三种不同的时间证据。业务日只限定日期，`At` 是来源的报价时刻，`Received` 是收到响应的时刻。交易阶段取来源原报，未给时保持为空。交易时段应按[交易日历](calendar.md)和当时已知的场所安排核实，不能由时间标签给产品追加停牌或定稿结论。快照和分时都没有独立的逐笔成交时刻字段。若需要最新一笔的交易时刻，仍须另外取得逐笔资料。

- `Session == "halted"` 才表示来源明示停牌。成交量为零只说明来源报零，不能等同停牌。无末价、无记录、上游失败分别看具体字段、覆盖状态和错误。缺最新价时不会从正式净值、IOPV、前收或上一行补值。
- `FreshnessAt` 与[股票原报](reported-quote.md)共用时效规则。观察时尚未收到或行情时刻与上海业务日矛盾时，时效未知。通过时间窗口不说明该时刻发生了成交。价量成交口径及复权依据未确认时不能直接用作[折溢价](etf.md)输入。量为手时保留原报单位，按已核的基金份额规格折算，不套用股票每手股数。

## <a id="ashareapi"></a>AShareAPI

[代码说明](https://ashareapi.com/wiki/code-format/)、[快照](https://ashareapi.com/docs/endpoints/quote/)与[分时](https://ashareapi.com/docs/endpoints/minute/)分别核对。使用小写场所前缀，逐只查询。匿名与付费路径分开，不从付费端点回落到匿名。

- 匿名 `GET /v1/quote` 每 IP 脚本每分钟两次，每次至多 30 行，每日合计 2000 行。客户端单并发，至少间隔 35 秒，共用匿名窗口。不使用挑战提额。每次取首行，首行有问题不以后续旧日补位。日期按上海时区。默认约五分钟刷新，未给实际行情时刻和昨收，保留 `model.ErrTimeUncertain`、`stock.ErrMissingQuote`。上游降级、缓存、等待时间各自保留，服务缓存年龄不能代替行情年龄。
- 账户 `GET /v1/minute` 由 `ETFMinuteQuery` 指定当日 `Days: 1` 或近五个交易日 `Days: 5`，不接受 2 到 4。体验版不可用。按两行扣一次，约 241 行可能扣约 121 次，另须核对当日余额及个人权限。与同一账户实例其他产品共用每分钟 120 次请求上限，可叠加更紧窗口，预算不自动包含按条计费。按来源回显检查代码、HHMM 和可得业务日。重复、未来时刻、非法数值按行或字段报告，保留其余有效数据。
- `ETFPoint` 价格为人民币每份，`RawCumulativeVolume` 保留累计成交量。`RawAmount` 保留金额原数。[分时文档](https://ashareapi.com/docs/endpoints/minute/)仅明确 15:30 末点的成交额是当日累计值，其他分钟不推断是增量还是累计。单位待逐产品核对。保留 `minute_coverage` 和 `quantity_units` 缺口。只有时分没有日期时，`MinuteLabel` 返回 `model.ErrTimeUncertain`。近五日缺日期的行不进入序列。不外推完整分钟网格，不拿服务可能返回的盘后点代替常规收盘。
- 迁移时将 M2 开发版 `ETFPoint.RawCumulativeAmount` 改为 `ETFPoint.RawAmount`。若有权保留的旧 JSON，需将同名键改为 `RawAmount` 后再读，数值不变。去掉对一般分钟金额的累计假定，不据此做差分。

### 匿名快照的手数与份额

按 [AShareAPI 单位说明](https://ashareapi.com/wiki/units/)，`/v1/quote` 的成交量为手，成交额为人民币元，换手率为百分数。[上交所 ETF 常见问题](https://star.sse.com.cn/assortment/fund/etf/question/)和[深交所场内基金交易指南第 4 问](https://investor.szse.cn/warning/activities/fundIntroduction/t20210104_584079.html)均明确 ETF 二级市场每手 100 份。该快照的 `Lot` 因此采用 `model.UnitFundShare`，不再因缺每手份数报告 `model.ErrUnitMismatch`。

对返回的有效记录 `row`，可按需折算，原报手数保持不变。查询的时效与其他缺口仍需单独处理。

```go
v := row.Value
if volume := v.Fields.Volume; volume != nil && volume.Number != nil {
    converted, err := volume.Convert(model.UnitFundShare, v.Lot)
    if err != nil {
        return err
    }
    fmt.Printf("原报 %s 手，折合 %s 份\n", converted.Source.Number, converted.Normalized.Number)
}
```

折算无法恢复来源可能舍去的零散份额，也不推定分时或其他来源采用同一口径。

## <a id="tickflow"></a>TickFlow

[产品目录](https://docs.tickflow.org/zh-Hans)列沪深 ETF，[REST 查询](https://docs.tickflow.org/zh-hans/api-reference/实时行情/查询实时行情)和 [OpenAPI](https://docs.tickflow.org/zh-Hans/api-reference/openapi.json)说明毫秒时刻、量额及交易阶段。[账户条件](sources/m2-accounts.md#tickflow)须按本人套餐单独核实 ETF 范围，不能从股票、推送或免注册历史权益推定。

按单券 `GET /v1/quotes?symbols=...` 取一次，令牌仅通过 `X-API-Key`，单客户端间隔至少六秒，至多每分钟十次。可按账户叠加更紧窗口。核对 CN、场所后缀和完整交易代码。只接受实际报送时间不晚于接收时刻的记录，真实延迟未知。成交量为整数，按已核权限填 `VolumeUnit` 份或手，金额填 `AmountUnit` 元、千元或万元。未知留空并检查 `model.ErrUnitMismatch`。不推断复权方式、每手份数或实时授权档位。

## 核对记录与缺口

[上海产品资料](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2026-11-24/510300_20261124_2XJH.pdf)与[深圳产品资料](https://disc.static.szse.cn/download/disc/disk03/finalpage/2026-08-11/52fd60bf-a827-4ebb-a46e-c7249227855e.PDF)分别确认 510300、159915 的交易所和人民币币种。上海时间 2026-12-31 01:25 和 01:26 在本人服务器对 AShareAPI 匿名快照各请求一次，均返回 11 月 19 日至 12 月 30 日共 30 行。两者都没有代码回显、时分或交易状态。按金额除以原报量，60 行平均价均落在当日价格区间外。把分母乘以 100 后，60 行全部落在区间内。这一结果与每手 100 份的规格相符，仍缺逐笔成交或独立成交量对照来核实来源舍入方式。

[匿名及付费协议测试](../ashareapi/etf_test.go)、[TickFlow 受控测试](../tickflow/etf_quote_test.go)和[目录核对](../etf/reported_test.go)涵盖错场所、未成交、停牌、同名场外份额及缺时刻。真实账户、盘中报价、分时、停牌和故障恢复仍待在获权的个人服务器以无本地替换的独立工程连续验证。匿名日期级响应单独不满足实时报价验收。

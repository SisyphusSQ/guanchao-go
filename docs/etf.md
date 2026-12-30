# ETF 行情、份额与折溢价

`etf` 处理调用方获权的沪深 ETF 资料。先用[基金目录](funds.md)定位份额，再关联日线、带观察时刻的盘中成交价、已披露份额、[正式净值](fund-nav.md)或基金份额参考净值（IOPV）。账户报价和分时参见[ETF 原报](etf-quotes.md)。基金申赎清单另见 [PCF](pcf.md)。

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/etf`。在[合成示例](../examples/etf/main.go)中，12.34 万份还原为 123400 份。收盘价相对当日正式净值溢价 5%，盘中成交价相对 IOPV 折价 1%。将可接受的最早观察时刻向后移，报价仍有效，但 IOPV 过期，结果保留两侧原始值，比率为空。

## 对齐输入

`etf.New(source, directory, etf.Data{...})` 构建只读资料集。source 是自有资料集的公开标识。每条输入保留独立 Stamp，包含稳定份额键、场内工具、日期、来源 Source、来源版本 Version、该版实际公开时间 Published 及 LatestOnly。资料集和来源标识都不要填 URL 或凭据。

- `etf.Listing` 同时给 `fund.ShareKey` 和 `model.InstrumentID`。工具应使用 `model.AssetETF`，场所选 XSHG 或 XSHE。按业务日与 AsOf 正查份额的场内标识，并以场所和交易代码反查唯一的同一份额。场外份额、联接基金、其他市场与同名代码不自动替代。
- Day 来自资料明示的交易日或份额统计日。盘中记录同时给 At（实际观察时刻）和精确 Published，保留 UTC 偏移。按上海时区核对当地日期。公开时间不能早于观察时刻。日线和份额披露的 At 留空，只有公告日期时按日期加发布地时区填 Published。日内先后无法证明时，查询报告时间不确定。
- 日线、盘中行情、份额、IOPV 分属四组序列，同一标的每组限定一个来源。同日同观察时刻的修订按公开时间整行选择，完全重复行去重，同刻冲突不靠输入顺序挑选。盘中取截至 AsOf 已公开的最新观察，晚发布的旧报价不能挤掉更新的观察。
- 来源只提供最新值时必须填 `LatestOnly: true`，同组只能有一个业务日和一个观察时刻。任何来源都只在输入明确提供的日期返回数据。没有历史不会根据当前值、成交额或其他基金推算。

| Data 字段 | 必要口径 |
| --- | --- |
| Quotes，Kind 为 Daily | Basis 用 `stock.Unadjusted`。Price 为收盘价，另给 Open、High、Low、Volume 和 Amount。沿用 `stock.Final` 和 `stock.Provisional` 标记定稿与临时值。开收须位于已知高低之间，缺列时保留已知收盘并报告日线不完整 |
| Quotes，Kind 为 Snapshot | Price 为该时点的未复权每份成交价，Status 留空。支持另给当日开高低及累计量额。时点与数据权利由提供方确认 |
| Shares | Quantity 只用 `model.UnitFundShare` 份或 `model.UnitTenThousandFundShares` 万份。Frequency 写来源披露频率，如 daily、quarterly 或 unknown。不能把季度末总份额当作任意日的流通份额 |
| References | 每条 ReferenceInput 给出对应时刻的每份参考净值 Value。缺失时不以正式净值、过往 IOPV 或已公布的折溢价率反推 |

所有价格和金额要有币种，折溢价按每份、同币种的货币主单位计算。成交量可填份、万份或手。手数必须带实际的 `Lot`，即 `QuantitySpec{Per: UnitLot, Unit: UnitFundShare, Multiplier: ...}`。不使用股票的每手股数，万份与万股也不可互转。详见[数值单位](values.md)。读出时 `Source` 保留原精度与单位，`Normalized` 为精确换算值。

## 查询

```go
q := etf.Query{Listing: listing, Days: days, AsOf: cutoff}
bars, err := book.Quote(ctx, etf.QuoteQuery{Query: q, Kind: etf.Daily})
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, row := range bars.Records {
    fmt.Println(row.Value.Day, row.Value.Price.Normalized, row.Value.Published)
}
```

按实际应有日期严格递增提交 Days。用 `book.Shares(ctx, q)` 取份额披露。查询行情和份额的日期可以不同，需逐项核对结果中的 Day 和 Published。未知日不会补零或复制前值。SDK 校验日期和精确时刻的一致性，不代替交易日历或交易时段认证。

| 直接调用 | 客户端注册与端点 | 方式及粒度 |
| --- | --- | --- |
| Book.Quote | RegisterQuote 与 QuoteEndpoint()，etf.quote | MethodCustom，day 或 snapshot |
| Book.Shares | RegisterShares 与 SharesEndpoint()，etf.shares | MethodCustom，day |
| Book.Premium | RegisterPremium 与 PremiumEndpoint()，etf.premium | MethodCompute，day 或 snapshot |

客户端使用资料集标识作为 Selection.Source，方法使用 model 对应常量。注册表示资料集允许该类调用，具体日期和标的仍须有独立证据。

## 两种折溢价

`book.Premium(ctx, etf.PremiumQuery{...})` 要求明确指定 Listing、PriceDay、ReferenceDay、Basis 和 AsOf。两种计算均用 `成交价格 / 每份基准值 − 1`，正为溢价，负为折价。按有理数计算后保留 12 位小数比率，恰好一半时取偶。严格要求同份额、同交易日、同币种和两侧正值。

- **CloseToNAV**。以定稿日线的收盘价对比同日正式单位净值。NAV 必须使用构建资料集时的同一个基金目录实例，独立构建的相同内容目录也会被拒绝，避免本地键重名。正式净值按指定日及截止时间查询，未公布时不能使用。可在公布后历史回看，不能解释为当日实时比率。核对价格与净值只需有效定稿收盘，不要求成交额等其他日线字段齐全。
- **PriceToIOPV**。以盘中成交价对比 IOPV。FreshSince 是调用方依据资料有效期明确给出的最早可接受时刻，不能晚于 AsOf。要求在上海当地同一日且 `FreshSince ≤ 参考值观察时刻 ≤ 成交价观察时刻 ≤ AsOf`，两项资料都已公开。过期、跨午夜或参考值晚于成交价时不计算。保留原始时间供复核。通过时点检查不等于证明行情具有实时授权或没有延迟。

有可读的一侧但无法计算时，结果包含 `model.ErrPartial`，检查 Failures、原始字段和 `Ratio == nil`。常见原因有 `etf.DifferentDay`、`DifferentCurrency`、`Stale`、`InvalidReference`、`InvalidPrice`、`Unfinished`、`fund.NotPublished`。完全无覆盖可用 `model.ErrNotCovered` 判断，最新截面越界另可匹配 `etf.OnlyLatest`。错误时先检查记录数量，不能直接读取首条。日线缺量额等字段时 `etf.PartialBar` 提示行情不完整。

## 验证与局限

- **合成回放**。运行 `CGO_ENABLED=0 GOWORK=off go test ./etf ./model ./fund`。见[ETF 用例](../etf/etf_test.go)。覆盖沪深场所、手与万份、原价和未定稿、同日冲突、跨时区和跨午夜、最新快照越界、零值、错币种、正式净值发布时间、过期 IOPV 和客户端。
- **同日公开单项事实**。2026 年 12 月 29 日用仓库外独立模块人工核对易方达纳斯达克 100 ETF（159696）在 2024 年 12 月 31 日的资料。[基金管理人风险提示公告](https://static.cninfo.com.cn/finalpage/2025-01-02/1222188697.PDF#page=1)核收盘价，[四季报第 2 页](https://static.cninfo.com.cn/finalpage/2025-01-21/1222380816.PDF#page=2)核代码与期末总份额，[同报告第 4 页](https://static.cninfo.com.cn/finalpage/2025-01-21/1222380816.PDF#page=4)核正式净值，[年报第 5 页](https://static.cninfo.com.cn/finalpage/2025-03-31/1222961604.PDF#page=5)核场所。截止点选在这些材料均已披露之后。三项客户端查询核对通过，按原始份数及整数分数独立复算正式收盘折溢价一致。风险提示公告披露的是相对 IOPV 的溢价率，基准不同，不直接比对两项比率。
- **真实覆盖**。公告没有全套 OHLC 及成交量额，日线按部分结果保留收盘。未取得同秒报价和 IOPV 原值、沪市真实样本或连续份额历史。公开报告仅证实该报告的披露时间，不能证明首次可用时间。自备资料不自动开通[上交所](sources/access.md#s14)、[深交所](sources/access.md#s15)或行情商内置访问，不发布第三方原件。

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
| References | 每条 ReferenceInput 给出对应时刻的每份参考净值 Value。缺失时不能从申赎清单（PCF）、正式净值、过往 IOPV 或已公布的折溢价率反推 |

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

按实际应有日期严格递增提交 Days。用 `book.Shares(ctx, q)` 取份额披露。查询行情和份额的日期可以不同，需逐项核对结果中的 Day 和 Published。未知日不会补零或复制前值。行情和 IOPV 使用资料明示的实际交易日，另按[场所日历](calendar.md)、该份额的交易安排及实际状态核对。SDK 校验上海日期与精确时刻的一致性，无法仅凭一条记录证明开市、交易时段有效或该份额可交易。

## 按用途注册自备资料

四个端点分别注册。原有 `RegisterQuote`、`RegisterShares`、`RegisterReference` 和 `RegisterPremium` 均只声明 `guanchao.Local`。下表使用的 `For` 方法接受客户端和已获准的用途组合，单个端点的两种注册方式任选其一。`Selection.Source` 填资料集标识。

| 直接调用 | 显式注册与端点 | 方式及粒度 |
| --- | --- | --- |
| Book.Quote | RegisterQuoteFor 与 QuoteEndpoint()，etf.quote | MethodCustom，day 或 snapshot |
| Book.Shares | RegisterSharesFor 与 SharesEndpoint()，etf.shares | MethodCustom，day |
| Book.Reference | RegisterReferenceFor 与 ReferenceEndpoint()，etf.iopv | MethodCustom，snapshot |
| Book.Premium | RegisterPremiumFor 与 PremiumEndpoint()，etf.premium | MethodCompute，day 或 snapshot |

例如本人服务器已获准定时读取一组 IOPV 时，可以单独注册该端点。

```go
env := guanchao.Server | guanchao.Scheduled
client := guanchao.NewClient(guanchao.WithEnvironment(env))
if err := book.RegisterReferenceFor(client, env); err != nil {
    return err
}
sel := guanchao.Selection{Source: source, Method: model.MethodCustom}
refs, err := guanchao.Query(ctx, client, etf.ReferenceEndpoint(), sel, q)
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, row := range refs.Records {
    fmt.Println(row.Value.Day, row.Value.At, row.Value.Value.Normalized)
}
return err
```

- `CGO_ENABLED=0 GOWORK=off go run ./examples/etf -server` 以四项均有权使用的合成资料演示同一流程。示例只运行一轮，在内存中查询记录，不启动定时任务或访问行情服务。仅声明本机、仅服务器或仅定时均无法满足两项同时要求的客户端。
- 注册限于本资料集已有的场所和粒度。缺少某类输入时，注册相应原始端点会返回 `model.ErrUnsupported`。有行情即可注册折溢价计算，基准缺失时保留可读价格和缺口。计算结果会包含可读输入原数，须先确认每项输入（含目录及传入的正式净值）均允许在该环境处理、返回。注册计算不会自动开放原始端点。若同一端点内不同场所、标的或粒度的许可不同，应按许可分别构建资料集。
- 用途声明不授予账户、存储或再分发权限。自备报价和份额分别与[行情原报](etf-quotes.md)、[规模原报](fund-size.md)独立。具体日期、交易代码与可知时刻仍以逐条资料为准。

## 两种折溢价

`book.Premium(ctx, etf.PremiumQuery{...})` 要求明确指定 Listing、PriceDay、ReferenceDay、Basis 和 AsOf。两种计算均用 `成交价格 / 每份基准值 − 1`，正为溢价，负为折价。按有理数计算后保留 12 位小数比率，恰好一半时取偶。严格要求同份额、同交易日、同币种和两侧正值。

- **CloseToNAV**。以定稿日线的收盘价对比同日正式单位净值。NAV 必须使用构建资料集时的同一个基金目录实例，独立构建的相同内容目录也会被拒绝，避免本地键重名。正式净值按指定日及截止时间查询，未公布时不能使用。可在公布后历史回看，不能解释为当日实时比率。核对价格与净值只需有效定稿收盘，不要求成交额等其他日线字段齐全。
- **PriceToIOPV**。以盘中成交价对比 IOPV。FreshSince 是调用方依据资料有效期明确给出的最早可接受时刻，不能晚于 AsOf。要求在上海当地同一日且 `FreshSince ≤ 参考值观察时刻 ≤ 成交价观察时刻 ≤ AsOf`，两项资料都已公开。过期、跨午夜或参考值晚于成交价时不计算。保留原始时间供复核。通过时点检查不等于证明行情具有实时授权或没有延迟。

跨日请求盘中比率时，报价与 IOPV 各自按所属交易日反查份额。未核实的映射报告 `etf.WrongListing`，该侧不返回原数。另一侧可确认时仍保留，并报告 `etf.DifferentDay`，不计算比率。即使缺少报价，仍会单独核对 IOPV 和目录的币种。

有可读的一侧但无法计算时，结果包含 `model.ErrPartial`，检查 Failures、原始字段和 `Ratio == nil`。常见原因有 `etf.DifferentDay`、`DifferentCurrency`、`Stale`、`InvalidReference`、`InvalidPrice`、`Unfinished`、`fund.NotPublished`。完全无覆盖可用 `model.ErrNotCovered` 判断，最新截面越界另可匹配 `etf.OnlyLatest`。错误时先检查记录数量，不能直接读取首条。日线缺量额等字段时 `etf.PartialBar` 提示行情不完整。

## 验证与局限

- **合成回放**。运行 `CGO_ENABLED=0 GOWORK=off go test ./etf ./model ./fund`。见[ETF 用例](../etf/etf_test.go)。覆盖沪深场所、手与万份、原价和未定稿、同日冲突、跨时区和跨午夜、最新快照越界、零值、错币种、正式净值发布时间、过期 IOPV 和客户端。
- **同日公开单项事实**。2026 年 12 月 29 日用仓库外独立模块人工核对易方达纳斯达克 100 ETF（159696）在 2024 年 12 月 31 日的资料。[基金管理人风险提示公告](https://static.cninfo.com.cn/finalpage/2025-01-02/1222188697.PDF#page=1)核收盘价，[四季报第 2 页](https://static.cninfo.com.cn/finalpage/2025-01-21/1222380816.PDF#page=2)核代码与期末总份额，[同报告第 4 页](https://static.cninfo.com.cn/finalpage/2025-01-21/1222380816.PDF#page=4)核正式净值，[年报第 5 页](https://static.cninfo.com.cn/finalpage/2025-03-31/1222961604.PDF#page=5)核场所。截止点选在这些材料均已披露之后。三项客户端查询核对通过，按原始份数及整数分数独立复算正式收盘折溢价一致。风险提示公告披露的是相对 IOPV 的溢价率，基准不同，不直接比对两项比率。
- **真实覆盖**。公告没有全套 OHLC 及成交量额，日线按部分结果保留收盘。未取得同秒报价和 IOPV 原值、沪市真实样本或连续份额历史。公开报告仅证实该报告的披露时间，不能证明首次可用时间。自备资料不自动开通[上交所](sources/access.md#s14)、[深交所](sources/access.md#s15)或行情商内置访问，不发布第三方原件。

## <a id="tickflow"></a>TickFlow 历史收盘

2026-12-31（上海）核对 [服务概览](https://docs.tickflow.org/zh-Hans)、[免注册研究模式](https://docs.tickflow.org/zh-Hans/quickstart)、[产品问答](https://docs.tickflow.org/zh-Hans/faq)与[既有使用条件](sources/m2-free.md#market)。限本人已确认的个人研究，在本人设备或个人服务器非交互调用。匿名出口所有进程共用每分钟 60 次的上限。单客户端单并发，间隔至少一秒，不自动重试。只在本人控制的本地设备做个人研究留存，不转发原始行情。限流和拒权即停，不换 Key 或切源。

[示例](../examples/etfquotes/main.go)以 `go run ./examples/etfquotes -product close -sz` 离线检查。已核实 159915 对应的市场、人民币币种、历史身份、用途和共享额度后，按实际环境追加 `-online -server` 取一个已结束交易日。沪市示例不加 `-sz`，使用 510300。与实时账户产品或[匿名延迟快照](etf-quotes.md)不共用请求。

- 向 `tickflow.NewETFHistoryClient` 提供可信单跳传输和逐证券核实的人民币上市有效期。以 `admission.PersonalResearch` 查询 `etf.ReportedCloseEndpoint()`，对应 `etf.reported_close`。用 `etf.CloseRequest{ID: id, Days: days}` 显式给出递增的业务日。仅限沪深 ETF、2024 年起、早于上海今天且在有效期内的日期。
- 请求 `GET /v1/klines/batch`，单标的、`1d`、`adjust=none`。按上海自然日闭区间多留一行判断截断。逐条核对上海零点的日期标签，原报未回显复权标志时只能说明请求口径。上游未提供逐日定稿依据，`ReportedClose.Status` 为 `stock.Provisional`，`Close` 按人民币元每份，`Received` 是本次实际接收时间。不要把午夜标签用作交易时刻，或把已结束周期等同已定稿。
- 空对象只记未覆盖。错标识、错列长、陌生显式单位暂停该批。同日冲突、缺日、空收盘和坏价格保留定位错误，其他有效日期仍可用。查看 `guanchao.ErrKeyConflict`、`etf.MissingClose`、`etf.InvalidPrice`、`guanchao.ErrTruncated`。仅取收盘，不从股票数据套用手数或成交额口径。

## 估值、接收与原报复核

1. 获权记录中的 `ReferenceInput.At` 必须指本次每份 IOPV 的估值时刻。缺少估值时刻时，不能用行情包抵达时间、昨日参考净值、最新正式净值或来源溢价率补写。可以只给 `Data.References`，用 `book.Reference(ctx, q)` 单独取历史原数，也可 `book.RegisterReference(c)` 后查 `ReferenceEndpoint()`，能力 `etf.iopv`，方法 `model.MethodCustom`，粒度 `snapshot`。单独读取不作实时性承诺。`RegisterReference` 只注册本机环境。产品另有个人服务器、定时或离线使用许可时，可直接用 `book.Reference` 查询，或自行以 `guanchao.RegisterFor` 声明已获权的环境与市场。同一路径不能重复注册。
2. 若要回放本人实际收到的材料，用 `etf.NewCaptured(source, directory, data, acquired)`。回调在构造时对每个 `Stamp` 给出该版本本人取得的确切时刻，缺依据时返回错误。早于已知精确发布时间的接收时刻无效。查询通过 `Records[i].Meta.Collected` 返回单条资料的接收时刻。在查询截止时间后才收到的资料不参与版本选择，可能返回 `etf.NotReceived`。原来的 `New` 仍只筛公开时间。这两种方法都不替独立基金目录和正式 NAV 追加个人取件证据。
3. `p.ObservationGap()` 是报价观察时刻减去估值时刻，日线或缺任一时点返回 `ok=false`。负数表示参考值晚于价格。即使有可读时差，也要先确认 `p.Ratio` 非空。过期、不等币种或无效分母不会得到复算值。
4. 用 `p.Difference(raw)` 核对独立来源 `ReportedPremium`。盘中原报的 `Stamp.At` 和 `ValuedAt` 依次是报价和估值时刻，两者都须与复算输入相同。收盘口径两者留空。按同份额、同日、同币种、同基准以及输入版本与原报的先后核对。原报需注明自身公开时刻、获取时刻及版本。结果是复算小数比率减去原报比率，原报可以是小数、百分数或基点，正为溢价。保留舍入差异，不自动换算为交易建议。

[深市实时参考产品](https://tushare.pro/document/2?doc_id=454)须单独获权，仅列交易时刻，见[第三方客户端限制](sources/m2-accounts.md#tushare)。[中泰行情接口说明](https://xtp.zts.com.cn/docs/xtp-api/%E5%B8%B8%E8%A7%81%E9%97%AE%E9%A2%98/API%E5%B8%B8%E8%A7%81%E9%97%AE%E9%A2%98.html)区分沪市 ETF 独立 IOPV 回调和快照，昨日净值另列。尚未核实本人账户、该部署方式、逐场所额度及留存许可。上述两种产品均未注册在线路径，当前只接本人已获权且明示估值基准和公开时间的原报。没有购买、代开通或实时 IOPV 供应商实测。

## 收盘和正式净值样本

本机分别取 [510050 年末两期净值](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2026-03-31/510050_20260331_O8IB.pdf#page=5)、[159915 的 2025 年末净值](https://static.cninfo.com.cn/finalpage/2026-01-22/1224943991.PDF#page=9)与上文 159696 的 2024 年末净值，和 TickFlow 四个历史收盘独立复算，得到两项正差和两项负差。另查 510050 在 2026 年元旦的返回为空对象。五次均为本人本机研究请求，只保留核对摘要。

以[510050](https://www.gjdrb.com/guojiadui/etf/510050)和[159915](https://www.gjdrb.com/guojiadui/etf/159915)的 2025 年末收盘表以及上文 159696 公告单项事实，在独立工程按定稿条件复算，并核对未定稿时拒绝计算。月末表只作数值对照，不证明交易所正式定稿或独立上游。159696 的公告另以 IOPV 衡量，不能和同日正式净值直接比较。

离线用例只证明计算和时点规则。历史收盘还需按主线版本在无替换独立工程回读。盘中须另行取得许可，在同一已核份额、币种和估值基准下记录报价、IOPV、发布时间、接收时间及失效窗口，再覆盖沪深折价、溢价与缺报。

# 上金所现货与延期历史行情

`derivative.ReadMetals` 读取调用方有权处理的自备表格。可按原合约和交易日查询黄金、白银、铂金的整日、日盘或夜盘记录。查询结果保留原始价格、数量、币种和历史规则。每克价格和成交克数另列，未换汇、未复权，不推算结算价、实物交割、库存或费用。

[上海黄金交易所行情产品服务](https://www.sge.com.cn/sjzx/rzxxs/1000000010)明确交易信息的使用、经营及传播需要许可。内置来源 `s34` 的[现货和延期路径](sources/access.md#s34)均暂停。SDK 未开放直连，不能用该标识注册自有文件。本次仅核对官方合约参数和通知，没有取得、收录或分发受限行情。真实历史成交、原厂文件格式和全品种历史覆盖均未验证。

## 从两个白银合约开始

执行 `CGO_ENABLED=0 go run ./examples/metals`。这个[完整示例](../examples/metals/main.go)建立本地目录，打开一份自制夜盘 CSV，通过客户端分别查询白银现货即期和延期。两行都是 2 手，分别折合 30,000 克和 2,000 克。二者都用 15 千克银锭交割，不能把交割锭重量直接当成每手数量。

```go
book, err := derivative.ReadMetals(ctx, "own-files", catalog, files...)
if err != nil {
    return err
}
q := derivative.MetalQuery{
    Code: "Ag99.99", Kind: derivative.Spot, Session: derivative.MetalNight,
    Dates: model.DateRange{Start: "2024-06-17", End: "2024-06-17"}, AsOf: asOf,
}
result, err := book.History(ctx, q)
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, row := range result.Records {
    bar := row.Value
    if bar.Quote != nil && bar.Quote.Prices.Close != nil {
        fmt.Println(bar.Spec.ID.Code, bar.Date, bar.Quote.Prices.Close, bar.Spec.Rule.PriceUnit)
    }
}
for _, failure := range result.Failures {
    fmt.Println(failure.Coverage.Dates, failure.Err)
}
```

`book.RegisterHistory(client)` 仅限本机 `Local`。核实[资料用途](contracts.md#自备目录和交易时段的使用环境)后，可用 `book.RegisterHistoryFor(client, env)` 显式登记环境。两者均使用 `derivative.MetalHistoryEndpoint()`，选择相同标识和 `model.MethodFile`。每次登记该来源已有的场次类型，权限不同时分开载入并选用不同来源标识。[金属示例](../examples/metals/main.go)只有夜场文件，查询日表或缺少任一要求用途均返回 `model.ErrUnsupported`。日历确认的非交易日可返回 `Quote == nil`，访问价格前应先看状态。

## 品种和历史规格

在[合约目录](contracts.md)中使用 `MarketCN`、`VenueSGE`、`AssetMetal`，具体身份由 `Key` 完整确定，不填月份。`Contract.Aliases` 只登记已核实的等价写法。例如自备资料可将 `Au9999`、`Ag9999`、`Pt9995` 分别登记到对应带小数点的原码，将 `Au（T+D）`、`Ag（T+D）` 登记为半角括号原码的别名。程序不统一大小写、不去除标点、不按相似程度选码。`mAu(T+D)` 是独立合约，不可并入 `Au(T+D)`。

`Rule.Metal` 为贵金属历史查询提供以下口径，已有其他品种无需填写。

- `Metal` 取 `Gold`、`Silver` 或 `Platinum`。`Trade` 为 `PhysicalSpot` 或 `PromptSpot` 时，`Key.Kind` 使用 `Spot`。`DeferredDelivery` 对应 `Deferred`。
- `MinPurity` 填百分数原值，如 `99.99`。`Delivery` 列出可交割锭的重、单位及成色下限，替代锭用 `Alternative` 标示。至少有一个与基准成色相符的非替代品。`Rule.Settlement` 记录交割方式和时间。
- `Rule.Currency` 取 `CNY`，`PriceUnit` 取 `元/克` 或 `元/千克`。`Tick` 以报价单位表示。`Multiplier` 搭配 `克/手` 或 `千克/手` 记录交易单位。合约、规格与交割锭都按来源当时的版本录入，不能用今天的参数回填旧表。

下表为官方合约参数的人工核对及据此手算的一手最小价位变动金额，按人民币计。只用于核对规格，不是成交记录。适用日期仍以各版本及通知为准。

| 合约与依据 | 类型及报价 | 交易单位 | 交割标准与时间 | 一手变动金额 |
| --- | --- | --- | --- | --- |
| [Au99.99](https://sge.com.cn/cpfw/Au9999) | 黄金实盘，元/克 | 10 克/手 | 1 千克、至少 99.99%，T+0 | 0.01 × 10 = 0.10 元 |
| [Au(T+D)](https://www.sge.com.cn/cpfw/Au%28T%2BD%29) | 黄金延期，元/克 | 1 千克/手 | 基准为 3 千克、至少 99.95%，可替代为 1 千克、至少 99.99%，交收申报配对当日 | 0.01 × 1,000 = 10 元 |
| [Ag99.99](https://www.sge.com.cn/h5_cpfw/Ag9999H5) | 白银即期，元/千克 | 15 千克/手 | 15 千克、至少 99.99%，T+2 | 1 × 15 = 15 元 |
| [Ag(T+D)](https://www.sge.com.cn/h5_cpfw/Ag%28T%2BD%29H5) | 白银延期，元/千克 | 1 千克/手 | 15 千克、至少 99.99%，交收申报配对当日 | 1 × 1 = 1 元 |
| [Pt99.95](https://www.sge.com.cn/h5_cpfw/Pt9995H5) | 铂金实盘，元/克 | 1 千克/手 | 至少 99.95%，可选 0.5 千克及 1 至 6 千克的整千克锭，T+0 | 0.01 × 1,000 = 10 元 |

[2013 年 12 月 5 日交易单位公告](https://www.sge.com.cn/jjsnotice/505263)规定 Au99.99 从 2014 年 1 月 2 日起由每手 100 克调整为 10 克。[元旦休市公告](https://www.sge.com.cn/jjsnotice/505269)确认 1 月 1 日休市，次日开市。[历史规则用例](../derivative/metal_history_test.go)以这两个时点建立相邻规则，再自制开收盘和金额。12 月 31 日的 2 手对应 200 克，元旦返回停市，1 月 2 日的 2 手对应 20 克。原报价单位均为元/克，合成收盘从 400 变为 402 时仍只相差 2 元/克。

## 文件字段和时间

每个 `MetalFile` 对应一个交易日、一种场次的一版整表，可包含多个合约。`MetalReport.Date` 使用原表明确的交易日，`Session` 取 `MetalDaily`、`MetalDay` 或 `MetalNight`。`Published` 表达此版本的实际公开或可用时间，`Version` 和 `Reference` 填可公开编号。整表的成交量、额口径用 `VolumeBasis` 明示 `SingleSided` 或 `DoubleSided`。摘录需置 `Excerpt` 为真。`Options.Columns` 留空，`Reader` 由调用方关闭。使用公共 `table` 包支持的 CSV、XLS、XLSX 等容器，需预先整理为以下固定列名。

```text
合约代码,场次时刻,状态,币种,报价重量,开盘价,最高价,最低价,收盘价,结算价,成交量,成交单位,成交额(元)
```

| 字段 | 要求与可复核项 |
| --- | --- |
| 合约代码 | 原码或已登记别名，保留 `RawCode` 和源行 `Row`。查询须选定现货或延期，原码也必须能独立定位到该合约。 |
| 场次时刻 | 日盘或夜盘的成交行填场内原始时刻，带秒和明确 UTC 偏移。全日行、无成交行可留空。停市行留空。表格发布时间不填在这里。 |
| 状态 | `成交`、`无成交`、`停市`。无成交或停市时不填成交价格，量额可空或为零，不自动填昨收。 |
| 币种、报价重量 | 分别为 `CNY` 和 `克` 或 `千克`，与当日规则逐项核对。 |
| 开高低收、结算 | 使用原报价重量。空白、`-`、`--` 留空。结算仅保留明确提供的值，延期合约也不会拿收盘或均价代填。 |
| 成交量、成交单位、成交额(元) | 数量单位可为 `克`、`千克`、`手`。手数必须为整数。量额按原统计口径读取，金额为人民币元，不能从收盘反推。 |

发布版本按交易日和场次分组，同组只选择截至 `AsOf` 最新可知的整版，不跨版补缺。只有发布日期时到发布地次日才能确认可见。整日表应在最后场次结束后可用，分场表应在对应场次结束后可用。交易时刻须在日历的左闭右开区间内。日盘使用 `calendar.Continuous`，夜盘使用 `derivative.Night`。整日、日盘和夜盘各自独立，程序不会从分场记录拼出日表。

[上金所交易时段](https://en.sge.com.cn/h5_trading_ProductsIntroduce)说明周一交易日夜盘可以从上周五开始。示例中的 `2024-06-14T16:01:00Z` 和 `2024-06-15T00:01:00+08:00` 是同一时刻，上海自然日为周六，示例日历的交易日为 6 月 17 日。以通知为准补充停夜盘和临时调整，例如[2025 年国庆休市安排](https://sge.com.cn/jjsnotice/10006951)明确 9 月 30 日晚不交易。缺少夜盘资料不能推定为停市。

## 换算与异常

- `Quote.Prices`、`Volume` 和 `Amount` 保留精确十进制原值。`PerGram` 将每千克价格除以 1,000。`GramsPerLot` 按当日交易规则换算。`Grams` 对手数乘以每手克数，对千克乘以 1,000，对克保持原值。保留原单边或双边口径，不对折。无法精确表达时报告错误，不静默舍入。
- `bar.CloseDifference(earlier)` 只比较同一合约、同一场次类型、同一币种、原报价重量、成色和交割口径的原始收盘。跨品种或现货与延期混用会返回 `ErrMetalBasis`。每手克数变化不改变每克报价的含义。
- 缺品种返回 `model.ErrCodeNotFound`，别名跨日变成其他合约返回 `model.ErrAmbiguousCode`。明确休市的日期返回 `MetalClosed`，仅凭日历确认时 `Quote` 为空、记录标为 `OriginDerived`。来源明确无成交时返回 `MetalNoTrades`。开市缺表或缺行情行返回 `ErrMetalQuote`。
- 成交行缺开高低收、量额、统计口径或仅为摘录，保留可用记录并分别报告 `ErrMetalQuote`、`ErrMetalTurnover`、`ErrCountingMissing` 或 `ErrReportExcerpt`。未知重量单位为 `ErrMetalWeight`，已知单位与规则矛盾为 `model.ErrUnitMismatch`。用 `Failures` 核对失败日期，必要时以 `errors.As` 提取 `*MetalError` 的版本、行列和 `*ContractError` 的合约身份。

## 本地验证

[贵金属用例](../derivative/metal_history_test.go)用合成行情覆盖五个合约、交割替代品、历史交易单位、原始时刻、版本修订、无成交、别名歧义和错误单位。开发期在 Darwin/arm64 按[本地验证说明](local-verification.md)通过 Go 1.23.6、1.27.2 的 `pure` 和 Go 1.27.2 的 `race`。示例在 Go 1.23.6 关闭 CGO 后运行，两个原报价每千克 7,500 和 7,520 元分别换算为每克 7.500 和 7.520 元。Linux/amd64 仅交叉编译。

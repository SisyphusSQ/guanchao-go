# 股票单票、涨跌停价格与市场快照

`stock.QueryQuote` 和 `stock.QuerySnapshot` 共用同一套字段核验和对账。范围为沪、深、北交易所股票。`stock.NewQuoteSource` 只读调用方有权在声明环境处理的一份截面，注册方式固定为 `model.MethodCustom`。内置网页及交易所在线行情仍按 [准入清单](sources/admission.md) 暂停。没有推送、自动换源或实时权益承诺。不得用自定义名绕开已有来源限制。

## 自备资料的使用环境

[单券与快照示例](../examples/quotes/main.go)使用自编的同版截面。通过 `guanchao.WithEnvironment` 指定客户端的实际用途，另用 `RegisterFor` 声明材料允许的范围。二者分别设置，客户端所需的每一项都须获准。旧 `Register` 仅限 `Local`。从 `v0.1.0` 升级后，只有核清资料的实际使用条件才改调用，回退时恢复本机入口。

```go
const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
c := guanchao.NewClient(guanchao.WithEnvironment(env))
if err := source.RegisterFor(c, env); err != nil {
    return err
}
```

- `QuoteSource.RegisterFor` 一次注册单券和快照，两条路径须共同获准，在客户端初始化阶段串行注册。不能只凭单券权益注册整份快照，不能在同一客户端与旧注册重复叠加。若仅能处理一路，应仅对获准端点和场所使用[外部适配器注册](client.md)，并限制实际交给它的输入。
- `DailySource`、`BarSource`、`EventSource` 和 `adjust.FactorBook` 都要各自注册。例中资料由调用方准备，定时回放旧记录不会赋予它们新的时效。不支持的环境返回 `model.ErrUnsupported`，使用无效声明返回 `model.ErrInvalidRequest`。
- `Offline` 不替代网络隔离。`Scheduled` 不创建任务。这些入口不改变任何内置产品、文件或线上取数的准入条件。

## 读取

运行 [合成示例](../examples/quotes/main.go) 用同一版本查单票和跨市场名单。它按每页一只股票读取深市两条记录，其中一只明示当日无报价，北交所未提供行情。`errors.Is(err, model.ErrPartial)` 和 `errors.Is(err, model.ErrUnsupported)` 均成立，已取得的记录仍可检查。

```sh
go run ./examples/quotes
```

指定一个 `stock.QuoteWindow`。`Day` 为场所业务日，`Version` 是有依据的公开截面版本，`AsOf` 是当天的观察时点，均按上海时区核日。`FreshSince` 是可选的有效报价下界。构造每个场所的 `QuoteSet`，传给 `NewQuoteSource(name, day, version, pageSize, sets...)`。同一份数据按 ID 索引，构造和返回记录均复制输入。空表表示该场所响应无记录，不传该场所表示未声明覆盖。不同版本分别使用自己的来源名或客户端。查询条件不能证明历史资料当时已可获取，调用方需独立确认可见性。

| 目标 | 入口 | 分母 |
| --- | --- | --- |
| 单票及来源实报限制价 | `QueryQuote(ctx, c, sel, id, w)` | 指定证券 |
| 跨市场自选批量 | `QuerySnapshot(ctx, c, sel, stock.SnapshotRequest{QuoteWindow: w, IDs: ids})` | 按完整证券身份去重，仅限所选范围 |
| 全市场 | `QuerySnapshot(ctx, c, sel, stock.SnapshotRequest{QuoteWindow: w, Universe: pool})` | 按 `Day` 和 `AsOf` 查 [历史股票池](universe.md) 的已上市证券，含停牌股 |

全市场需传入 `*security.Universe`，不能同时传名单，也不能根据行情本身反推上市范围。固定逐场所检查 XSHG、XSHE、BJSE。上市身份用 `Listed`，不以 `Tradable` 过滤。`Trading` 来自股票池在 `AsOf` 时刻的独立[停复牌证据](halts.md)，场次外可能为 `OutsideSession`。单票和自选名单没有独立停牌材料，返回 `TradingUnknown`。没有行情也不能推断停牌。

```go
s, err := stock.QuerySnapshot(ctx, c, sel, stock.SnapshotRequest{
    QuoteWindow: w, Universe: pool,
})
for _, venue := range s.Venues {
    fmt.Println(venue.Venue, venue.DenominatorKnown, venue.Expected, venue.Quoted)
    for _, row := range venue.Items {
        fmt.Println(row.ID.Code, row.Trading, row.Status)
        if row.Status == stock.QuoteReported {
            fmt.Println(row.Quote.Date, row.Quote.At, row.Quote.Freshness, row.Quote.Delivery)
        }
    }
    for _, f := range venue.Failures {
        fmt.Println(f.Instrument, f.Object, f.Err.Kind)
    }
}
if err != nil {
    return err
}
```

## 如何解释结果

对同一 `MethodOnline` 快照来源按沪、深、北顺序查询。某场所拒权、限流或额度不足后，保留已收记录，后续场所不再请求。仍按原名单计算应有数量，未发送场所的证券计入 `Failed`，不计为缺报或无报价。按 `errors.Is(f.Err, guanchao.ErrBatchStopped)` 识别未发送的场所，另查停止分类。实际 HTTP 状态及等待提示只在已发请求中检查。限制解除后重新选择需要的范围和快照时点。单个场所未覆盖不会阻止其他场所查询，自备资料仍逐场所核对。

`Snapshot` 和每个 `VenueQuotes` 各有一份统计。`Expected = Quoted + Absent + Missing + Failed + Uncovered`。`DenominatorKnown` 为假时只统计已核实的部分，零不代表确认没有上市股票。逐场所 `Universe` 保留股票池原结果，`Unmatched` 保留已返回却无法与该范围匹配的有效行。二者都不能拿来凑成功数。

| 行情状态 | 含义及处理 |
| --- | --- |
| `QuoteReported` | 有唯一有效报价。`Quoted` 包括过期和延迟，`Stale` 和 `Delayed` 两个计数可重叠 |
| `QuoteAbsent` | 来源明确声明当天无报价，仍可提供昨收或限制价。计入 `Absent` |
| `QuoteMissing` | 取完来源后未找到预期 ID，也没有无报价声明。可匹配 `stock.ErrMissingQuote` |
| `QuoteFailed` | 有字段错误、请求失败，或中断后无法确认剩余标的。核对 `Failures` 和 `errors.As` 提取的 `*stock.QuoteFieldError` |
| `QuoteConflict` | 同 ID 出现不同值，计入 `Failed`，`Quote` 为空。`Conflicts` 保留双方，错误匹配 `guanchao.ErrKeyConflict` |
| `QuoteUncovered` | 未声明该场所、该路径停用或该版本不在覆盖内。看场所级 `Failures` 区分具体原因 |

重复等值记录只计一次，额外行在 `Repeats`。仅采集时刻改变仍按重复处理。出现重复即保留 `stock.ErrDuplicateQuote`，不能宣称完整。只有 `Completeness == model.Complete` 且 `AllMarkets` 为真才表示三个场所的上市范围上报已核对完成。即使这样仍可能存在延迟或明示无报价。

## 报价、采集和来源延迟

- `Quote.Date`、`Quote.At` 和 `Quote.Meta.Precision` 按实际来源填写。旧交易日或早于 `FreshSince` 的报价为 `Stale`。当日且落在闭区间内为 `InWindow`。缺时刻或未指定下界时为 `FreshnessUnknown`，不猜收盘时刻。晚于 `AsOf` 或已知采集时刻的报价报错。
- `Quote.Meta.Collected` 只记录实际采集时刻。跨页、跨场所用 `QuoteTimes` 与 `CollectionTimes` 分别给出最早、最晚及有效时刻数。`Count == 0` 表示该范围无已知时刻。统计包含名单内保留的重复和冲突证据，不含池外行。
- `Quote.Meta.Delay` 留空、指向零或正时长分别对应 `DelayUnknown`、`NoDelay`、`Delayed`。延迟只能依据来源明确的说明。`NoDelay` 也不能证明使用者拥有实时权限、各行同时成交或历史值始终有效。

## 字段与单位

`Quote.Fields` 各列均为可选的 `*model.Conversion`。`nil` 表示没有该列，`Source.Missing` 可区分空字段与占位符，真实零的 `Normalized.Number` 为指向零的非空指针。`Source` 保留原始精度、单位和币种。

| 列 | 归一口径 |
| --- | --- |
| `Last`、`PreviousClose`、`Open`、`High`、`Low`、`Change`、`UpperLimit`、`LowerLimit` | 未复权每股货币主单位，全部同币种。保留来源昨收或参考价，不自行推限价或前收 |
| `Volume`、`Amount` | 该股累计成交股数及同币种主单位金额。万股按 10000 换算。原始为手时必须提供实际的 `Lot`，见 `Volume.Spec` |
| `ChangeRate`、`Turnover` | 小数比率，百分值除以 100、基点除以 10000。换手率按来源分母，不重算 |
| `PETTM`、`PB` | 来源明确提供的滚动市盈率和市净率，倍数只接受 `model.UnitRatio` 原值。百分数和基点会报 `model.ErrUnitMismatch`。不从估计利润或其他市盈率口径代填 |

正常报告必须有正的最新价。限价列保留实际零，不能据此单独认定无限制。涨跌和估值可为负。其他可选字段缺失时不填零。数量不假定每手 100 股。

## 自定义适配和核验范围

自有适配器注册 `QuoteEndpoint()` 和 `SnapshotEndpoint()`。`QuoteRequest.IDs` 在单票路径仅一项，批量路径留空 `nil` 表示请求该场所全量。范围按 `CN`、场所、`stock`、`snapshot` 和请求日匹配。逐行必须确认 `QuoteInput.Version`，原始出处由记录或批次提供。`PageInfo.Snapshot` 可另用私有的一致性标识，不放入公开版本。来源主动截断时填 `Truncated` 或显式返回 `Partial` 和失败范围。请为外部请求设置截止时间。

外部来源可能持续换游标重放。建议在构造客户端时根据预计页数配置 [`guanchao.WithPageLimit(n)`](pagination.md)，上限按每个场所的查询单独计算，默认不设上限。达到预算仍需续取时可匹配 `guanchao.ErrPageLimit`。已经收到的记录仍按完整身份核对，不能把尚未取得的范围当作确定缺报。

[本地用例](../stock/quote_test.go) 使用自编截面、股票池、交易时段和停牌证据。覆盖分市场分母、北交所缺席与未知名单、跨页时间差、真实零与缺列、报价过期、重复冲突、分页中断及单位异常。

另按[中国证监会公开通报](https://www.csrc.gov.cn/csrc/c100200/c1000619/content.shtml)“案情介绍”的两处独立市场事实，结合[发行人 2010 半年度报告第 4 页](https://static.sse.com.cn/cs/zhs/scfw/gg/ssgs/2010-08-11/600546_2010_z.pdf#page=4)核实场所与股票身份。人工按 2010-06-01 14:58:39、14:58:57 两个交易时点建立两份独立本地输入，对照市场成交价、涨停价、人民币元单位与秒精度。单票和指定名单返回一致，未给出采集时间、来源延迟、跌停价和市场累计量额的字段均保持未知。账户成交量不代表市场量，区间涨幅不替代相对昨收的涨跌幅。遵循[证监会法律声明](https://www.csrc.gov.cn/csrc/c100227/c1362477/content.shtml)，仓库不附原文或真实行情值。

上述核验仅限个别公开事实。尚无获准的在线快照账号、原始响应、三市全量授权和真实分市场枚举证据。后续需先核对使用与存储权限、实际延迟和字段口径，再用获准的同版本单票、批量及完整分场所分页结果，对独立当日股票池核实覆盖及缺报。

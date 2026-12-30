# 基金定期披露与跨市场持仓

在仓库根目录运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/holdings`。[合成示例](../examples/holdings/main.go)用两个份额查同一产品。期末尚无可见报告，只有日期的披露在当天仍不能确定公开时刻，次日可见已录入的两条持仓。即使两个原码相同，市场和规范标识仍可区分。

`fund.NewHoldings(source, reports)` 接收[用户有权处理的资料](sources/access.md#s36)，以自有来源标识构建只读索引。输入为按版本整理的定期披露，不联网下载或自动解析报告，也不从已披露部分推测其他持仓。

## 按报告和份额定位

从[基金目录](funds.md)取得稳定键 `fund.ShareKey{Market, Product, Share}`。查询时给出基金所属市场、稳定产品键、报告种类、起止日期、信息截止时刻和层级。报告市场与被持有证券的市场分别管理。

| 输入 | 取值与约定 |
| --- | --- |
| `HoldingReport.Kind`、`Period` | 季度、中期和年度分别用 `Quarterly`、`Interim`、`Annual`。按报告期闭区间精确选择，同一截止日的不同报告不混用 |
| `Effective` | 披露的持仓所属日，须在报告期内。未另行提供时取报告期末 |
| `Published`、`Revised` | 首次实际公开时间和本次修订公开时间。日期级披露需填发布时区，不能用报告期末或下载时间代替 |
| `Version`、`Reference` | 同一份报告每版给出不同的版本标识，可附可公开的依据编号。更正时保留原 `Published`，另填 `Revised` 并提供整版记录。旧版一并保留 |
| `Share`、`Covers` | 产品层报告留空 `Share`，在 `Covers` 中列出经核实适用的份额键。确有单独的份额级组合时填写 `Share` 并留空 `Covers` |

调用 `index.Lookup(ctx, fund.HoldingQuery{Market: market, Product: product, Shares: ids, Level: fund.ProductLevel, Period: period, Kind: fund.Quarterly, AsOf: cutoff})`。也可以 `index.Register(client)` 后用 `fund.HoldingsEndpoint()` 查询 `fund.holdings`。选择 `model.MethodCustom`，资产为 `model.AssetFund`，粒度与报告种类一致。详见[客户端接入](client.md)。

`Register` 默认仅限本机。以下写法用于已获准在个人服务器定时处理的自备持仓。注册同一份内存索引，查询时仍检查报告期、版本可见性与缺口。[完整示例](../examples/holdings/main.go)只执行一轮，无需联网或创建定时任务。

```go
env := guanchao.Server | guanchao.Scheduled
client := guanchao.NewClient(guanchao.WithEnvironment(env))
if err := index.RegisterFor(client, env); err != nil {
    return err
}
sel := guanchao.Selection{Source: source, Method: model.MethodCustom}
result, err := guanchao.Query(ctx, client, fund.HoldingsEndpoint(), sel, query)
```

`source` 与创建索引时的来源一致。注册的环境须覆盖客户端声明的全部用途，否则查询返回 `model.ErrUnsupported`。同一客户端的同一路径只能注册一次。目录、净值和排行需分别声明允许的环境。持有人仍须逐项核实采集、保存及后台使用权限，注册不会改变内置来源准入。

- `ProductLevel` 每个产品只取一次。可不限定份额，或使用 `Shares` 核对该版报告覆盖了哪些份额。只在至少一项命中时返回组合，未命中的份额另报缺口。若多份额入口取得同一份报告，仅当除了适用份额以外的资料完全一致，才合并适用份额。
- `ShareLevel` 按所列份额分别查独立披露，至少给出一项，同一份额重复指定只查一次。两层级之间不回填、不相加。调用方合并多次查询结果时，也应按产品、报告期、种类和版本识别同一产品组合。
- 按 `AsOf` 选取已公开且可排序的最新版。查询不到可见报告返回 `model.ErrNotCovered`，不能解释为清仓。日期精度不足时保留 `model.ErrTimeUncertain`。同一版本内容冲突、同一报告存在多个不一致的首次披露依据或披露时刻冲突时返回 `model.ErrVersionConflict`。详见[披露时间](time.md)。

## 字段、映射与范围

`Holding` 的 `Rank` 是披露原始名次，`Positions` 保留输入顺序，不按金额重排。用 `Raw` 保存市场标签与原码。已确认身份可直接填 `Instrument`，或用 `report.WithMappings(map[fund.HoldingCode]model.InstrumentID{...})` 生成副本。该表须适用于本版、在当时可知。市场和原码同时精确命中才映射，已有不同标识时不覆盖。缺少市场、缺少原码或不能解析时保留原行，不补零、不猜场所。若报告未列场所，需另有可核依据才填写对应市场，并记录依据。

- `Quantity` 保留披露的数量，股票用 `UnitShare`，基金份额或其他按份、张计量的证券分别用 `UnitFundShare`、`UnitPiece`。
- `MarketValue` 保存报告中的市值或公允价值，明确币种及 `UnitCurrency`、`UnitCent` 或 `UnitTenThousand`。港股或美股市值也可能按人民币列示。不能按上市市场猜测报告币种，不折算汇率或跨币种求和。
- `Weight` 指占基金资产净值的比率。使用 `UnitPercent` 时 2.5 表示 2.5%，用 `UnitRatio` 则写 0.025。数量、金额、占比均用 [model.Value](values.md)，空白或占位符保留缺失原因。

`Scope` 表示报告披露范围，`RowsComplete` 仅表示该范围是否录入完毕。`TopTen` 与 `OtherDisclosure` 永远只表示已披露部分，后者要求在 `Description` 说明范围。仅有某类资产明细时也要限定范围。只有来源明确披露完整组合时才设 `FullPortfolio`。前十大已全部录入仍返回 `model.ErrPartial`。未出现的证券不能按零仓位处理。

遇到部分成功，保留 `Records`，同时检查 [Failures](results.md)。`Object` 使用从 1 开始的位置，例如 `request.2.share` 是第二项适用份额未核实，`request.2.report` 是第二项独立报告缺失或不可选，`report.1.scope.top_ten` 是第一份报告仅披露前十大，`report.1.rows` 表示录入不全。`report.1.row.2.mapping` 是返回的第一份报告第二行没有规范映射。其他行级后缀包括 `market`、`code`、`quantity`、`value` 和 `weight`。行号与原始排名分开。

## 验收边界

**公开合成测试**。运行 `CGO_ENABLED=0 GOWORK=off go test ./fund`。[测试](../fund/holdings_test.go)核对三地同码、人民币与港币和美元、报告期末与修订时刻、份额重复入口、披露范围和缺失项定位。更正前后的版本、独立份额组合和完整组合仅用自制样本核验。

**实际单项核对**。2026-12-29，仓库外独立 Go 模块通过客户端核对华夏信兴回报混合 [2025 年四季报的份额与期间](https://www.chinaamc.com/upload/resources/file/2026/01/22/84de4cd24d454468b5cc5f53df222d45.pdf#page=3)、[报告日期](https://www.chinaamc.com/upload/resources/file/2026/01/22/84de4cd24d454468b5cc5f53df222d45.pdf#page=1)和[两项股票披露](https://www.chinaamc.com/upload/resources/file/2026/01/22/84de4cd24d454468b5cc5f53df222d45.pdf#page=11)。市场身份另据[境内发行人资料](https://www.catl.com/uploads/1/file/public/202507/20250730224225_i0xf0ohx8r.pdf#page=2)和[香港发行人披露](https://www.hkexnews.hk/listedco/listconews/sehk/2026/0107/2026010700519_c.pdf#page=1)核对。

期末无可见记录。按日期级公开证据，披露日内不能证明具体公开时刻，次日两个份额对应一份产品组合。分别按股、分和基点核对两行的六个字段，名次和市场标识分别比对。结果同时保留前十大与录入不全两项限制。仅手工核对公开单项事实，未取得批量下载、保存原件或分发的许可。报告、第三方数据表与本机核对材料不随 SDK 发布。

## 单次原报查询

[示例](../examples/reportedholdings/main.go)默认离线检查准入和参数。运行 `go run ./examples/reportedholdings -product fund` 或 `-product etf`。已确认本人账户产品、用途、个人服务器和共用额度后，按产品从私有环境提供 `LIXINGER_TOKEN` 或 `QUANTSONAR_API_KEY`，在示例中填入本人已核实的代码和对应日期，再加 `-server -online`。每次只调用一个产品一次，只印计数和错误类别。部分结果也会非零退出。未取得的留存、展示和分发许可仍需单独核实。

### <a id="lixinger"></a>理杏仁公募基金持股

2026-12-31（上海）核对[基金持仓接口](https://www.lixinger.com/api/open-api/html-doc/cn/fund/shareholdings)。按[个人账户条件](sources/lixinger.md#lixinger)显式选择 `lixinger.FundHoldings`，沿用单并发和本人账户配置的滑动窗口。

- `FundHoldingEndpoint()` 对应 `fund.reported_holdings`。输入 `FundHoldingQuery{Code, Day, Limit}`，POST 的起止日期均为该上海持仓日。单次限额为正数，达到上限报告 `guanchao.ErrTruncated`，不自动续取。
- `Code` 来自请求，响应的 `stockCode` 是所持证券。用 `Stock.Market` 和 `Stock.Code` 保留地区与原码。地区不能替代交易场所。主代码与多个子代码可返回相同持股，按产品核对后只计一次。
- `Holdings`、`MarketCap`、`NetValueRatio` 依次是数量、市值和占基金净值比原数。没有核准币种、数量及金额倍率、比例倍率之前不作单位换算。持仓日不能替代公告日。

### <a id="quantsonar"></a>QuantSonar ETF 持仓明细

同日核对[产品目录](https://quantsonar.com/capabilities)的 PRO `portfolio` 与[接口说明](https://quantsonar.com/docs)。按[账户额度和使用条件](sources/quantsonar.md#quantsonar)显式选择 `quantsonar.ETFPortfolios`。仅 PRO 时按每分钟 200 次控制间隔，混选 FREE 时全客户端受每分钟 30 次和滚动 24 小时 100 次约束，可继续收紧。

- `ETFPortfolioEndpoint()` 对应 `etf.reported_holdings`。输入 `ETFPortfolioQuery{ID, Currency, Announced}`，只接本人核对过的沪深人民币计价 ETF。单次 GET `/v1/etf/portfolio` 只传带后缀的 `symbol` 和明确公告日 `ann_date`。未用口径未明的起止日期推断报告期。达到 6000 行按可能截断报告。
- `Announced` 为请求和回显的公告日，`PeriodEnd` 为所持证券对应报告期末，`Constituent` 为其来源代码。一个公告日可能有多个报告期。数量按股，市值按人民币元，`StockValueRatio` 与 `FloatRatio` 的分母为股票市值和流通股本。两者的百分倍率均待核，均不得填进 `Holding.Weight`。

### 原报与正式披露的边界

两个产品都只承诺单次按日查询，`Meta.Coverage.Dates` 分别对应持仓日和公告日，`Meta.Collected` 为本次响应采集时间。结果中的 `Zone` 为上海时区。空数组只记未覆盖。单行身份或日期不符时保留其他行。按报告期与持仓原码核对重复项，重复项保留并报告 `model.ErrVersionConflict`。缺数、负数分别标记 `position.N.missing` 和 `position.N.negative`，N 是保留记录中的序号。拒权或限流即停，不换源。

来源未保证报告种类、适用份额、排名、修订版本、首次公开时刻及整份披露范围。即使收到有效行，也有 `disclosure.scope` 和 `disclosure.units` 缺口，结果为 `model.Partial`。按原件核实以上依据、证券映射和单位，再向 `fund.NewHoldings` 提供整版记录。持仓是定期披露的截面，不用作当日申赎清单、实时仓位或个人持仓结论。

### 同一期季报和年报

招商中证白酒的[两类份额](https://static.cmfchina.com/fundarticle/20250121/20020060633866.pdf#page=3)共用同一组合。2025 年末的[四季报第 5.3.1 节](https://static.cmfchina.com/fundarticle/20250121/20020060633866.pdf#page=9)只列指数投资前十名，[年报第 8.3.1 节](https://static.cmfchina.com/fundarticle/20260331/20021320893072.pdf#page=55)列全部指数投资股票。该节仍仅覆盖一个资产类别。按两份报告所列送出日作日期级回放，先查到季报，年报可见后才额外核对第 11 名。回查季报时仍只使用季报范围。按[两类净资产之和](https://static.cmfchina.com/fundarticle/20260331/20021320893072.pdf#page=7)复算年报三项占比，四舍五入至小数点后两位与披露一致。

本次只核对个别公开事实及本地录入，未确认首次公开的精确时刻。本人账户尚未获权，接口仍需在无本地替换的独立工程核对两市、多产品、多个日期、数量及比例倍率、错期、截断、缺报和拒权限流。

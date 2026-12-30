# 公募基金产品、份额与场内外标识

在仓库根目录运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/funds`。[合成示例](../examples/funds/main.go)先按名称片段找到两家管理人的三个候选，再按产品代码和类别定位 A 类。例中的份额代码为 `000077`，场内交易代码为 `100077`。用交易所和场内代码反查，得到同一份额键。场外 C 类和另一只跨境 ETF 分开返回。

`fund.NewDirectory(source, snapshots)` 接收调用方[有权使用的基金资料](sources/access.md#s36)。来源使用自有的公开标识。目录构造时复制资料，支持并发只读查询。目录构造不访问网络。已获权的账户可另行读取[基金信息、基金概况与场内 ETF 原报](fund-reference.md)。SDK 不自动开通数据源，不执行交易或申赎。

## 先确定身份层级

| 层级 | 识别依据 | 适用范围 |
| --- | --- | --- |
| 产品 | 市场和 `fund.ProductID` | `Product` 保存基金主代码、名称、管理人和多个分类。产品级披露只归属一份组合，不能按下属份额重复累计 |
| 份额 | `fund.ShareKey{Market, Product, Share}` | `ShareID` 仅在所属产品内唯一。`Share` 保存份额代码、名称、类别、币种和渠道。A、C 等类别分别保留，费率、净值与收益不能跨份额拼接 |
| 交易渠道 | `fund.Route{Channel, Venue, Code}` | 同一份额可含多个渠道。场外选 `OffExchange`，只给场外代码，`Venue` 留空。场内选 `Exchange`，给出实际场所和交易代码。未核实渠道时不填，不从基金简称或代码推断 |

稳定键由资料提供者分配，跨目录须核实身份体系一致。主代码和某一份额的代码即使相同，查询含义仍然不同。分类标签可并存，例如 `Index`、`ETF` 和 `QDII`。还可使用 `MoneyMarket`、`LOF`、`FOF`、`Feeder` 或来源自有标签。联接基金与目标 ETF 单独建产品，联接本身使用 `Feeder`，不要把目标的 `ETF` 标签复制过来。份额的 `Class` 保留来源值。只有已核实不分级才填 `fund.SingleClass`，未知类别留空。

## 查询和反查

- `directory.Lookup(ctx, fund.Query{Market: market, Day: day, AsOf: cutoff})` 列出当期可见的候选。可组合 `ProductCode`、`ShareCode`、`TradingCode`、`Name` 等精确条件，以及 `Class`、`Category`、`Channel`、`Venue` 等筛选条件。`TradingCode`、场所和渠道须同时落在同一条 `Route`。原码保留前导零和大小写。来源别名用 `Source` 和 `Alias` 一起查，产品与份额各自保存 `[]fund.Alias`。
- `Contains` 在产品名、份额名和各类代码中按子串检索。即使只有一个候选也要再以精确条件定位。`Resolve(ctx, q)` 只在完整覆盖下返回唯一的精确匹配。份额内部编号 `Share` 要与 `Product` 一起给出。只有类别、场所等筛选条件时请使用 `Lookup`。
- `candidate.Key()` 取稳定份额键。`candidate.Instrument(venue)` 取该候选的一个场内 `model.InstrumentID`。明确标为 `ETF` 的场内工具使用 `model.AssetETF`，其余已分类的场内基金工具使用 `model.AssetFund`。场所可省略，多个工具返回 `model.ErrAmbiguousCode`。只有场外资料、缺少产品分类或没有合适的场内标识时返回 `model.ErrNotCovered`。反查时给出 `Market`、`Venue` 和 `TradingCode`，并核对返回工具的资产类别。
- 也可先 `directory.Register(client)`，用 `fund.DirectoryEndpoint()` 和 `guanchao.Selection{Source: source, Method: model.MethodCustom}` 走[统一客户端](client.md)。能力为 `fund.directory`，目录层统一使用 `model.AssetFund` 和 `snapshot` 粒度，涵盖 ETF 产品。注册会声明市场级查询与资料中出现的交易场所，日期及版本在实际查询时核实。
- `Register` 默认限本机。自备目录允许在其他环境使用时改用 `directory.RegisterFor(client, env)`。例如个人服务器定时查询须在客户端和目录声明中同时包含 `guanchao.Server | guanchao.Scheduled`。仅开放目录查询，不会同时开放[净值、排行](fund-nav.md)或[定期持仓](fund-holdings.md)。

## 历史资料与覆盖

1. 每份 `fund.Snapshot` 包含一个市场、业务日闭区间 `Dates`、本版公开时间 `Published` 和一组 `Entry{Product, Shares}`。只在确认请求范围内的产品、份额和渠道标识齐全时填 `Complete: true`。仅有当前资料时，只声明实际核实的日期。自行整理的历史表若没有当年可知证据，应使用整理后可用的时刻。
2. 查询先确定覆盖 `Day` 的快照，再按 `AsOf` 选可知的最新版。新版是整个范围的完整替换，不叠加旧版。只有日期的披露在当地当天无法确定公开先后，返回 `model.ErrTimeUncertain`。同一确切公开时刻的版本冲突可用 `model.ErrVersionConflict` 识别。详见[时间约定](time.md)。
3. 产品和份额的 `Dates` 分别继承快照和产品的有效期，也可缩小到其中的闭区间。同一稳定键在一版中不能同时对应两条有效记录。产品变更时拆分产品行，份额名称、代码、类别或渠道变化时拆分份额行。不覆盖旧行。产品与份额的 `Life` 独立记录发行、成立和终止事实，未知日期留空。有效期按该行资料的适用范围单独确定，不能拿成立日、终止日代替披露时间。
4. 在变更后的记录上设置 `Life.Change`，填写生效日、类型和可公开的依据编号。生效日不能晚于本行起始日。`Transformed`、`Merged`、`ShareChanged`、`Liquidated` 分别标记转型、合并、份额调整和清盘。前身可用 `From` 列出同一市场的一个或多个产品或份额。独立新身份分配新键，系统不会自动跳转。保留终止前的合法历史，清算期只有产品信息时可单列一行，不延续旧交易渠道。查到历史标识不表示当前还能交易。

### 处理候选和缺口

`Lookup` 以产品及其当期份额为单位，多个渠道不会重复输出同一份额。产品可定位但没有适用份额时可返回 `Share == nil` 的候选。缺少类别时即使指定了目标类别，仍保留无法排除的候选，不能按已确认命中处理。

遇到 `model.ErrPartial` 时同时处理 [Records 和 Failures](results.md)。`Object` 为 `directory`、`share`、`share.class` 或 `product.category`，分别表示名录不完整、份额缺失、份额类别未知、所筛产品分类未知。候选上的 `Key` 与 `Instrument` 只解释该行，不证明整个市场唯一。指定日没有可知快照返回 `model.ErrNotCovered`。完整范围内确无匹配时 `Resolve` 返回 `model.ErrCodeNotFound`，多解时可用 `errors.Is(err, model.ErrAmbiguousCode)` 判断。

## 验收与限制

**合成回放**。运行 `CGO_ENABLED=0 GOWORK=off go test ./fund`。[公开测试](../fund/directory_test.go)核对 A/C、同码异所、同名异产品、来源别名、场内外条件和份额键的作用域。另按日期回放转型、两产品合并、份额变更、清盘和原码复用，并核对修订公告前后与历史范围外的结果。

**公开身份单项核对**。2026-12-29，用仓库外的独立 Go 模块本地替换 SDK，手工整理四个产品的局部资料。经公开客户端核对八个份额的代码与稳定键往返，另核对一个上海 ETF 和一个深圳 LOF 的场内标识。所有实际样本都保留部分覆盖。

- 依据[华夏联接基金年报](https://www.chinaamc.com/upload/resources/file/2026/03/31/bc0b5d50fa1b430495056ba8e340acb0.pdf#page=4)和[目标 ETF 年报](https://www.chinaamc.com/upload/resources/file/2026/03/31/9ed4244b508840848509b3596db973e1.pdf#page=4)，分别核对同一产品的三项份额和独立 ETF 的上市标识。
- 依据[招商基金产品概要](https://static.cmfchina.com/fundarticle/20250321/20014384508286.pdf#page=1)、[增设份额公告](https://www.cmfchina.com/upload/20210518/202105181621299091328.pdf#page=1)、[年报](https://static.cmfchina.com/fundarticle/20260331/20021320893072.pdf#page=5)和[招募说明书](https://static.cmfchina.com/fundarticle/20260526/20023108540498.pdf#page=26)，核对转型、份额增设与实际存续时间及两个类别适用的场内外渠道。
- 依据[华夏清算报告](https://www.chinaamc.com/upload/resources/file/2026/01/21/f5fb47323ac44b5cb06702bbca0bf8e4.pdf#page=3)，核对最后运作日的两项历史份额及次日开始的清算。未将回溯整理时间提前到当时。

以上抽样没有证明全市场名录、连续历史、其他产品的分类、实时业务状态或公告日内最早可知时刻。多产品合并仅用合成案例核对。第三方原件和私有验收资料不随 SDK 提供。

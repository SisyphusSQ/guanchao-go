# 三地涨跌分布和来源榜单

[示例](../examples/breadth/main.go)默认离线。第一条命令核对三只合成股票，第二、三条只做产品与环境检查。仅当已确认权限、用途、口径、剩余额度及共享出口的等待要求，才可在来源模式追加 `-online` 发一次请求。本人服务器另加 `-server`。SDK 内不含定时器、持久化或次日晋级信号。

```sh
go run ./examples/breadth
go run ./examples/breadth -mode changedist
go run ./examples/breadth -mode limit -kind Z -day 2026-02-27
```

## 用同一份三地名单逐只核对

调用 `signal.AnalyzeBreadth(ctx, q)`，输入 `q.Snapshot` 为 [stock.QueryReportedSnapshot](reported-snapshot.md) 的实际结果，含沪深北三地名单与原报。用上海日期和 `MembershipAt` 确定名单。以同日 `AsOf` 再验报价时刻、收包时刻、实际行覆盖范围、采集时刻和 `MaxAge`。原快照的跨度限制仍有效。逐地及合计均要看 `DenominatorKnown` 与 `WithinWindow`。缺失场所的零计数只表示已核实的条目数。遇到未知分母、跨窗或部分成功，须保留原快照、失败明细和未读范围。

每地及合计的 `Expected` 等于下列七项之和。

| 字段 | 定义 |
| --- | --- |
| Up、Down、Flat | 已成交，有正现价和正昨收，按同币种原报精确比较 |
| NoBase | 有正现价及成交，但昨收未报或为零 |
| Halted | 股票池证实名单时刻停牌，含当时生效的临时停牌。即使来源沿用旧价也不算平盘 |
| NoTrade | 同日明确报告零量，不能据此判停牌 |
| Missing | 未读、缺报、矛盾、过期、无实际报价时刻、无法确认成交或价格等 |

`Halted` 仅说明 `MembershipAt` 的状态，不能推断全天或此后仍停牌。只有日内停牌区间摘要时，也不能反推当前停牌。若要了解复牌后的情况，必须按新时点刷新名单和原报。即使批内各券都返回了行情，仍须检查整批错误。拒权、限额、限流、截断等可经 `errors.Is` 识别，不再追加查询。

按 `PercentCuts` 对涨跌平三组合计分桶。边界是百分值，精确计算 `(现价 / 昨收 - 1) × 100`，区间左闭右开。例如 `[-10, 0, 10]` 产生四段，恰好上涨 10% 进入末段。未提供边界时不分桶。

限价独立检查。逐只传入 `BreadthBasis` 和 [适用规则](price-limits.md)，证据必须在截止点可见，覆盖当日证券、原报版本、未复权口径、交易状态、上市阶段、实际板块和风险警示。板块标识与 `LimitBoard` 同名时会核对冲突，其他自由文本需事先独立核实。场外时点须另证日内状态。参考价由 `Base` 单独给出，不自动用昨收填充。保留原报与规则推算上下限，能核对的原报优先。未提供参考价时可以核实原报上下限，不臆算除权参考价。规则、状态或价档不足时限价未知，仍可保留独立核实的方向。

- `Limited`、`Unrestricted`、`LimitUnknown` 加名单时刻停牌为全部已纳入证券。不限幅、临停状态未决、当时停牌均不强判封板。
- `AtUpper/AtLower` 看当前价。触及看截至报价的高低价或当前已在限价，`TouchedUpper/TouchedLower` 的可核分母分别为 `UpperObserved/LowerObserved`。逐证券的 `nil` 表示未知。
- `ClosedUpper/ClosedLower` 只在 `FinalCount` 内统计。另传对应场所日历及 `Final` 同日未复权定稿日线，检查收盘场次结束、原报采集与截止点、量价及盘中极值。收盘恰好在限价不能证明委托簿封住。未传定稿时这组统计没有样本，即使返回成功也不代表收盘没有涨跌停。

<a id="moneytree"></a>
## MoneyTree 盘后按日对照

[按日示例](../examples/dailyreference/main.go)用同一份未复权文件，按场所核算本人名单的涨跌平。以下命令仅预检。先逐券核实当日的人民币 A 股身份和有效期，确认[个人非商业研究权限与共享出口额度](daily-batch.md#moneytree)，才可在证券参数前加 `-personal-research`。本人服务器定时使用另加 `-server`。

```sh
go run ./examples/dailyreference -day 2025-10-09 CN:XSHG:stock:600000 CN:XSHE:stock:000001 CN:BJSE:stock:920000
```

`moneytree.NewClient` 仅在 `ByDate: true` 时注册 `moneytree.DailyReferenceEndpoint()`。以一个上海日期 `model.Date` 调用 `guanchao.Query`。按 `ConfirmedCNY` 首见顺序，每券至多一条。北市 920 代码在 2025-10-09 以前报未覆盖。与同一客户端的[按日日线](moneytree.md)共用最近一次成功取得的日期文件、签发预算及原采集时刻 `Meta.Collected`。日期列只精确到日，采集时刻不能充作交易、首发或定稿时刻。

按 [MoneyTree 字段口径](https://money-tree.eyunzhu.com/data-sources)，`Close` 和 `PreClose` 为人民币元每股，`Volume` 为手，不含盘后成交，均保留十进制精度。**`pre_close` 是当日涨跌参考价**，除权除息时可能与上一交易日原始收盘价不同。不能用邻日收盘补齐，也不能与上文按昨收计算的分布直接合并。

- 先单列明确零量，不推断停牌。正量须有正收盘价。参考价空白（`Number == nil`）或原报零均单列无基准。其余用 `Close.Number.Cmp(*PreClose.Number)` 分涨、跌、平。
- 同券三列原文完全相同只计一次，有差异报 `stock.ErrConflict`，不选任一行。缺行报 `stock.ErrMissingDay`。缺量、数字无效及越界等单列其他失败。按 `Failures` 逐券核查，部分成功仍可使用其余行。成交额不参与该查询，空金额仍可对照方向。
- 每地上述八项之和只覆盖此次去重名单。`Complete` 不能证明全市场分母、实时同步、最终定稿或收盘封板。整份文件未取得时不生成分布。

<a id="ashareapi"></a>
## AShareAPI 当期汇总

2026-12-31 核对[产品文档](https://ashareapi.com/docs/endpoints/changedist/)、[匿名脚本条件](sources/m2-free.md#market)和[条款](https://ashareapi.com/terms/)。仅限本人控制的设备或个人服务器作非商业研究，调用方需同意条款并核实后台使用权。显式注册 `ashareapi.MarketBreadth`，用 `BreadthEndpoint()` 与 `BreadthQuery{}` 请求 `stock.reported_breadth`。匿名单次 `GET /v1/changedist`，不传密钥或证券。脚本每分钟最多两次，客户端至少间隔 35 秒，每次最多 30 行，每 IP 每日按 2,000 行及次两种上限从严统筹。不同进程和客户端须共用预算，不自动提额。

仅按顶层 `structured` 的七个具名列读取上涨、下跌、平盘、停牌、涨停、跌停家数及带百分号的上涨占比。明确的零与缺报分开。跨行重复指标报 `ErrKeyConflict`，缺列、坏列可与其余有效指标并存。不从 Markdown、分组表或前一日概览补齐摘要。来源的涨跌停家数按收盘触价统计，包含 ST 及收盘触价但未封住的证券，不与封板池或本地触及数直接对账。

`ReportedBreadth.Buckets` 另列顶层 `tables` 中的涨跌幅分组。`Table` 和 `Row` 是从 1 开始的表号和行号，`Range` 保留来源的“区间”标签，`Count` 是原报“家数”，可为零。保留原顺序和同名区间，不猜端点开闭，不将分组总数视作在市分母。没有给出区间表时切片为空，不能据此认定各区间家数为零。带上述列但缺值或数值无效的行按 `breadth.tables.表号.行号` 报告，保留其余可用行。

多张表与摘要在[匿名预算](reported-quote.md)中分别计行。来源没有说明重叠行如何扣费，本地保守计入全部已报行。表结构损坏或摘要为空时保留整页预扣。摘要显式给出空数组但有可读区间时，仍以部分结果交付区间。新增的切片使开发版 `ReportedBreadth` 不能直接用 `==` 比较或用作映射键。调用方应按用途选取可比较的身份或字段。

接收时间见 `Meta.Collected`。服务降级、陈旧、缓存年龄及响应体等待时间保留在行内，缓存年龄不代表行情延迟。有效汇总仍报 `Partial`，同时保留 `ErrBreadthCoverage` 与 `model.ErrTimeUncertain`，不能据此认定实际交易日、盘中时效、名单、全量或分场所家数。

<a id="quantsonar"></a>
## QuantSonar 指定日来源榜

按[使用范围](sources/quantsonar.md)、[能力清单](https://quantsonar.com/capabilities)和 [OpenAPI](https://quantsonar.com/openapi.json) 核对 `limit_list`。须本人持有 PRO 或以上的整榜、服务器及个人研究权限，确认人民币股票计量条件后设置 `ConfirmedCNY`。显式注册 `quantsonar.LimitLists`，用 `LimitListEndpoint()` 请求 `stock.reported_limit_list`。示例只在联网模式从 `QUANTSONAR_TOKEN` 取 Key，使用 `X-API-Key`。单次 `GET /v1/market/limit-list` 指定一个交易日及一种来源榜，U 涨停、D 跌停、Z 炸板。仅 PRO 的客户端按每分钟 200 次控制间隔，混用 FREE 或更紧账户窗口时从严。

按上海交易日和完整证券身份读取，核对榜别和日期，保留首末封板时间原文及打开次数。收盘价为人民币，涨跌幅和换手率为百分值，成交额、板上成交额和封单金额为千元，流通及总市值为万元。缺列不补零。重复身份保留并报冲突，不用重复数填总数。保留缺收盘价的来源成员并报缺口。来源无分母、独立版本或完整性证明，非空有效结果仍携带 `ErrLimitCoverage`，达到单次 6,000 条另报截断。不可按接收时刻或榜单标签构造逐笔路径、实际封单或历史可见版本。

## 使用边界及复核

三个来源均须选择 `admission.PersonalResearch` 并按实际环境声明。空报按未覆盖处理，不认定完整空集。先查看错误和 `Completeness` 再用有效记录，示例对带缺口的结果以非零状态退出。401、403、429 及配额耗尽立即停，尊重等待指令。拒权后须由本人核对并恢复既有授权，不换源、不代注册购买。不共享、转发、对外展示或长期保存原始数据。

[三地用例](../signal/breadth_test.go)核对六只合成股票、警示与不限幅、收盘前的无效日线及缺口。各来源的受控测试仅证明请求和解析契约。AShareAPI 匿名初次观察已确认返回顶层数组，实际字段和不同市场时段仍需独立消费复核。尚缺获权的全市场同步截面、当时有效的完整三地名单与状态、独立收盘证据及 PRO 榜单。恢复后需在本人服务器用无替换工程持续核对分母、交易时点、量价及失败恢复，分别记录口径差异。

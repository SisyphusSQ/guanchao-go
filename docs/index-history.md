# 按交易日核对指数点位和估值

[当前场所名录](index-directory.md)可用于确认当前代码。历史行情需要核对代码在目标时段的含义。[自有文件](index-series.md)另按编制方、方法版、收益类型、币种和已披露版本查询。两个入口独立，均保留各自的缺口。

在仓库运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/indexhistory`，默认按上海市场 2024 年国庆安排列出 9 月 30 日至 10 月 9 日的三个应有交易日。示例不读环境凭据，不写原件。

- 确认本人研究用途、标识及有效日期后，附加 `-personal-research` 可对上证指数发出一次匿名查询，显示日线条数、采集时刻和待核项。
- `-file 自备文件路径 -method 方法版 -capital 股本口径` 逐日解析文件中的场所别名并查估值。加 `-pe` 改查原报 PE。文件需要事先核对和映射，方法、股本口径均须精确匹配。示例只输出覆盖情况。见[可运行代码](../examples/indexhistory/main.go)。

<a id="tickflow"></a>
## TickFlow 匿名指数日线

2026-12-31（上海）核对[研究模式](https://docs.tickflow.org/zh-Hans/quickstart)、[产品问答](https://docs.tickflow.org/zh-Hans/faq)和[批量 K 线](https://docs.tickflow.org/zh-hans/api-reference/k线数据/批量查询-k线数据)。本机、本人控制的个人服务器及其非交互任务仅供本人非商业研究。研究资料限本人本地留存，不对第三方提供原始数据或查询服务，不转售。云端长期留存或对外展示另核。不需要账号、密钥或收费服务。

`tickflow.NewIndexHistoryClient(config, confirmed)` 接受与目录相同的可信匿名单跳 `tickflow.IndexConfig`。用 `map[model.InstrumentID]model.DateRange` 明确每个指数标识已独立核实的连续有效范围。跨变码或不连续时拆分，不把当前代码倒填历史。日线响应键不含资产类型，调用方须先排除同码股票，例如 `000001.SZ`。客户端只注册选中的沪、深、北市场。传入 `guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled)` 可声明个人服务器定时调用。

- 选择 `tickflow.Source`、`model.MethodOnline`、`admission.PersonalResearch`，用 `guanchao.Query` 查询 `index.ReportedDailyEndpoint()`。请求 `index.ReportedDailyRequest` 的 `ID` 是含场所和资产类型的完整指数标识。`Days` 按严格升序列出应有交易日，可由适用的[交易日历](cn-calendar.md)生成。全部休市时正常流程跳过调用。
- 固定向 `free-api.tickflow.org/v1/klines/batch` 每次发一只，`period=1d`、`adjust=none`。按上海首日零点至末日次日零点前一毫秒查询，计数为自然日数加一。仅查 2024 年起、上海本日之前的日期，不承诺任一标的上市以来均可回查。单客户端单并发、间隔至少一秒、不重试。共享出口的全部进程和客户端合计每分钟不超过 60 次。遇拒权、限流或条款变化立即停止受影响路径。
- `index.ReportedDay` 返回原始标识、带后缀代码、时区、协议版本和业务日。上海零点只标识业务日。时间精度为日，`Meta.Collected` 是本次实际取得时刻。无首发时间、方法版本、历史修订链或同步时刻证据。四价以点计，十进制保留原精度。点位不当作金额、股票价格或总回报。
- 来源给出 `volume` 或 `amount` 时，`RawVolume`、`RawAmount` 保留原数并按日报告 `index.ErrUnverifiedTurnover`。公开说明和样本不能确认这几只指数的成交单位、是否按样本汇总及交易阶段。正常七列也返回 `model.Partial`。只取点位时应逐条检查其他错误后再使用记录。不能照搬 A 股每手股数、乘法换算或直接与交易所总额比较。

| 情况 | 处理 |
| --- | --- |
| 只有收盘、缺列、单元为空 | 按日、字段报告 `index.ErrMissingField` 并保留可读值。量额真实零与空值分开。四价关系矛盾时整组点位置空，独立可读的量额仍保留 |
| `data={}` | `model.NotCovered`，不推断为完整空集、休市或指数不存在 |
| 带代码、时间列可读但缺某个应有日 | `index.ErrMissingDay`。只检查 `Days`，区间内未选的其他交易日不返回 |
| 同一应有日多条、达到计数上限 | 分别报告 `guanchao.ErrKeyConflict` 与 `guanchao.ErrTruncated`。冲突日不选版，其他可核日仍可读取 |
| 错代码、列错位、时间越界或非零点 | `model.ErrProtocol`，不让其他行错配到请求日 |

<a id="quantsonar"></a>
## QuantSonar 账户指数日线

2026-12-31（上海）对照[产品目录](https://quantsonar.com/capabilities)、[接口说明](https://quantsonar.com/docs)、[协议](https://quantsonar.com/openapi.json)和[条款](https://quantsonar.com/terms)。`index_daily` 属于 FREE，仍需本人账户 Key、本人非商业研究及对应运行环境权限。按[账户规则](sources/quantsonar.md#quantsonar)共享每分钟 30 次、滚动 24 小时 100 次额度，即使同时选择 PRO 产品也遵守 FREE 上限。不领取试用，不对外展示或转发原报，长期留存另核。

选用 `quantsonar.NewClient` 和产品 `quantsonar.IndexDaily`，以 `quantsonar.IndexQuery{ID: id, Day: day}` 查询 `quantsonar.IndexDailyEndpoint()`。对已核实代码和日期的沪深北场所指数，显式发送一次 `GET /v1/indices/daily`，带 `symbol` 和 `trade_date`。不会用默认上证综指、取临近日期或自动改查另一来源。空数组表示未覆盖。错代码、错日逐行报错，同一日多条匹配时报 `guanchao.ErrKeyConflict`，不择一。触及常规上限 6,000 行时另报截断。

- `quantsonar.IndexBar` 保留原始标识、带场所后缀的代码、上海业务日和时区。采集时刻见 `Meta.Collected`。当次回查不能证明盘中时点、首发时刻、修订关系或当时已知。
- 开高低收、前收 `Previous` 和涨跌 `Change` 以点计，`ChangePercent` 按百分数保留。价格区间自相矛盾时四价一起置空，其余项目独立保留。缺项为 nil 并报告 `index.ErrMissingField`。仅有收盘也保留，不推算缺失值。
- `VolumeLots` 为手，`AmountThousands` 为千元。任一可读时返回 `model.Partial` 和 `index.ErrUnverifiedTurnover`。未确认每手数量、币种或统计对象，不能按股票交易单位换算，也不能和其他来源直接合计。此接口没有 PE、PB 或股息率。
- 运行 [`go run ./examples/indexdaily`](../examples/indexdaily/main.go) 默认只检查本地请求。本人已核实权限和代码后，从本人服务器设置 `QUANTSONAR_API_KEY`，再加 `-online -server -id CN:XSHG:index:000300 -day 2026-11-30`。示例只打印覆盖情况，部分结果仍以失败退出。遇拒权、限流立即停。

本次只有协议与受控传输验证，未持有账户。获权后须在独立工程以对应版本核对跨场所、跨日期、休市、截断及拒权样本，并从来源另核成交定义。不能以 TickFlow 实测代替。

## 估值文件和迁移

原有 `index.Read`、`Directory.Valuations` 和 `index.ValuationEndpoint()` 沿用获权文件口径，`Fields` 为空仍检查 `PETTM`、`PB`、`DividendYield`。需要静态市盈率或原报未说明期间的 PE 时，将原数写到 `Ratios.PE`，明确 `Basis.Method` 后显式请求 `index.PE`。未说明期间的单张不能当作滚动市盈率。同一披露可分别给出两个数。股本未知用 `index.UnknownCapital`，只查单日。空列不从同日其他口径、旧版或别日补齐。资料仅标月份时不要猜测交易日。

相对于 v0.1.0，在线日线为新增端点，不要求伪造文件的编制方与披露日期。已有按字段名构造的 `index.Ratios` 无需改写。按位置构造者改用字段名，避免新增可选字段影响编译。旧版本严格文件读取器不接受新增的 `PE` 键，回退时请分开保留原报值。

## 证据和限制

2026-12-31，Darwin arm64、Go 1.25.0、关闭 CGO。

1. **匿名协议探测**。同一出口向免费端点发出四次 GET。上证指数 `000001.SH`、深证成指 `399001.SZ`、北证 50 `899050.BJ` 在 2024-09-30、10-08、10-09 各返回三条，字段对齐、日期和四价关系检查通过。按两位小数，与[中国证券报 10 月 8 日三条收盘](https://epaper.cs.com.cn/zgzqb/html/2024-10/09/nw.D110000zgzqb_20241009_3-A04.htm)及[澎湃新闻 10 月 9 日沪深两条收盘](https://m.thepaper.cn/detail/28972939)核对，五条一致。仅查上海 10 月 1 日返回空对象。新闻报道只能作为收盘旁证。仍需发布方同日行情和指数成交统计定义，另做合入版本的无替换独立消费者验证。
2. **公开单项事实**。在禁网独立 Go 工程用本地开发版读取人工核对的资料，在内存映射为文件结构。[上交所 2008 年 10 月 24 日联合说明](https://www.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20150912_3988252.shtml)给出前一交易日上证指数、深证成指及沪深 300 的静态与滚动市盈率，六项相符。PB 和股息率缺失。[沪深 300](https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/indices/detail/files/zh_CN/000300factsheet.pdf#page=1)和[中证 500](https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/indices/detail/files/zh_CN/000905factsheet.pdf#page=1)在 2026 年 11 月 30 日的单张按个股计算用股本披露，滚动市盈率、市净率和股息率六项相符，两项股息率由独立有理数换算比率后吻合。单张持续更新，只将本地摘录的实际观察时间作为摘录版本的可知时间。五个截面分别隔离，改日期、方法或提前截止均未取到记录。
3. **仍待补齐**。手工事实核对不证明整份历史文件可导入或指数商允许在线批量使用。中证和国证的数据授权、期间、服务额度、留存和展示范围按[来源准入](sources/access.md#s20)逐产品复核。具备合法资料或接口后，再按相同身份和估值版本跨日实测，覆盖缺报、延迟修订、拒权及限流。仓库不附行情原件或付费资料。

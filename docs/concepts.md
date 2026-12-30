# 概念板块和成分股

板块用来源、分类体系、原码和业务日核对。名称相同的两行可能指不同板块。一个股票也能同时属于多个板块。仅在同一产品和交易日下将成分与板块原码关联，当日股票身份应由[证券资料](directory.md)独立核实。

<a id="quantsonar"></a>
## QuantSonar 日度截面

按 2026-12-30 核对的[接口定义](https://quantsonar.com/openapi.json)、[产品清单](https://quantsonar.com/capabilities)、[通用约定](https://quantsonar.com/docs)和[服务条款](https://quantsonar.com/terms)，以下两项各需本人 PRO 或更高档位和运行环境使用权。未订阅时不请求。限个人非商业研究，留存、展示和转发另行核权。[凭据及共享额度](sources/quantsonar.md#quantsonar)按全账户统筹。仅 PRO 的客户端按每分钟 200 次控制发送间隔。与 FREE 混用时按更紧限制执行。拒权、限流即停，不试用、不换源。

| 产品及端点 | 单日查询 | 结果 |
| --- | --- | --- |
| `quantsonar.Concepts`、`ConceptEndpoint()`，GET `/v1/market/concepts` | `ConceptQuery{Day: day}`，可选 `Code`、`Name`、`Type` 精确筛选 | `Code` 是板块原码 symbol，`Name` 是板块名，`Type`、`Level` 保留 idx_type、level 的原始标签。层级数值保留文本，不从前缀或层级推导父子关系 |
| `quantsonar.ConceptMembers`、`ConceptMemberEndpoint()`，GET `/v1/market/concept-members` | `ConceptMemberQuery{Day: day, Code: code}` 按板块取股票，改填 `ID` 可反查一股多概念，两者同填取交集 | `Code` 对应板块 symbol，`Symbol` 是成分股 con_symbol，`Name` 是股票简称。沪深股票按已核代码段校验，北市身份和换码边界另核 |

- 都按上海市场日历传 trade_date，格式 YYYYMMDD。只保留指定的一天，`Meta.Precision` 为日，`Meta.Collected` 是取得时间。来源没有本次分类的发布时刻、版本、首次纳入日或撤销日，无法确认当日盘中何时可见。不能前推到当天开盘或跨日沿用。
- 名称和标签缺失时保留空串。错交易日、身份或条件、重复列等按行定位。同日同板块多次出现，或同日同板块重复报一只股票，相关行全部隔离。对其余记录和 `Failures` 分别处理，不按名称去重。
- 按原码查单个板块，或按原码和股票查唯一归属，可由一条匹配记录确认该项。其他非空列表缺应有总数，返回 `model.ErrPartial` 和 `quantsonar.ErrUnverifiedConcepts`。达到常规 6000 行上限另报 `guanchao.ErrTruncated`，无翻页。空数组为未覆盖。前日有记录、次日未取到也不能推断调出。
- [公开示例](../examples/concepts/main.go)默认离线。已获权并安全注入 `QUANTSONAR_API_KEY` 后，用 `go run ./examples/concepts -online -day 2024-06-21 -id CN:XSHG:stock:600000` 按股票查当日归属。改用 `-board` 加实际板块代码反查成分，或 `-list` 查名录。个人服务器另加 `-server`。只打印计数、时间和状态，部分成功也会以非零状态退出。

日度涨跌和换手原数见[板块指标](sector-prices.md#quantsonar)，单次查询即可同时读取板块标签。

## 区分明确调出、缺席和未知

持有可核对的分类档案时，用 [sector.Members 或 History](sectors.md) 指定业务日和信息截止点。分类体系、版本和来源各自独立。档案不完整时设置 `Complete: false`，仅单日截面时设置 `Snapshot: true`。没有发布时间或历史版本依据时保留原始截面，不套用自备档案的历史语义。

- 查询日恰是已公开的概念调出日时，`View.Withdrawals` 按稳定证券身份和直接板块代码保留原始归属及双方日期依据。按上级反查时仍列出直接分类。已公告但未生效的退出只在当前 `Path.Leave` 中可见，尚未公开的退出不提前暴露。日期精度不足以排序时提示时点不确定。
- 只有当日覆盖完整、无成员且无明确调出时，才能说该查询范围当日未在列。调出仅指明当天的事件，同日重新纳入的有效路径仍见 `Members`。不能从两次缺席或两次连续在列推定其间关系。旧文件无需调整，构造 `sector.View` 时使用具名字段。
- 部分档案、未知板块、缺身份、区间外或不明调整均保留缺口。运行 `go run ./examples/concepts` 可见同一示例证券从两条路径变成一条，并有一条明确调出。

协议和受控样例不能证明实盘返回或历史覆盖。待取得本人两个产品的权限后，以无本地替换的独立模块在获权服务器核对沪深北多标的、不同日期、同名不同码、缺报和截断，并与有明确披露依据的同源档案交叉核对调出。若来源不提供调出证据，该项继续保留为未知。[其他来源](sources/m2-accounts.md#tushare)须独立确认权限，不能据标签相同替换。

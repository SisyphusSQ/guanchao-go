# QuantSonar 个人研究直连

<a id="quantsonar"></a>
## 准入与凭据

2026-12-30 核对[服务条款第六条](https://quantsonar.com/terms)、[REST 数据约定](https://quantsonar.com/docs)、[产品清单](https://quantsonar.com/capabilities)和 [OpenAPI](https://quantsonar.com/openapi.json)。本人持有对应产品权益时，可按条款使用个人研究工具。请核对实际订购范围、场所和运行环境。团队使用、商业交付、共享 Key、转售和对外分发均不在这个入口内。接口不替用户注册、试用或变更套餐。未经确认的留存、展示及再分发权不随读取权限取得。

- 在可信单跳传输上使用 `quantsonar.NewClient`。显式列出本人有权使用的 `Products`。用 [TokenSource](../transport.md) 在出站前设置 `X-API-Key`，固定直连 `https://quantsonar.com`，不记录凭据、明文响应和请求地址。没有凭据时直接拒绝。调用程序负责关闭空闲 HTTP 连接。
- 选用 `admission.PersonalResearch` 并按真实环境声明 Local、Server 或 Server 与 Scheduled。本人服务器也要逐产品核实。单客户端单并发。仅 PRO 产品按每分钟 200 次控制间隔。含 [FREE 申万行业](../industry.md)时整个客户端按每分钟 30 次、滚动 24 小时 100 次控制。所有进程共用同一账户额度，可在 `Config.Windows` 中叠加更紧的[窗口](../quota.md)。已有内置或配置窗口时重复传入 `WithHTTPQuota` 将拒绝请求。不要轮换密钥或借试用配额。到达 401、403、429 或账户撤权立即停止。422 保留参数错误。不会自动换源。
- 当前按协议和受控传输验证。没有实测 FREE 或 PRO 权限、线上空值及截断样本、实时报价或个人服务器证据。以 [D04 产品条件](m2-accounts.md#quantsonar)和实际账户核对。可分别禁用目录中的来源、场所和能力。
- `quantsonar` 成为保留来源名。历史上若使用同名自有来源，应改为独立自定义标识并保留旧缓存来源映射。回退时先停用直连，再按原版本读取自有资料。

## 概念板块和成分股

[两类日度产品](../concepts.md#quantsonar)分别注册板块名录和成分，均须核实本人 PRO 权益。

## 分红送股

此产品要求本人持有 PRO 或更高权益。

只注册 `quantsonar.Dividends` 时，调用 [分红示例](../../examples/dividends/main.go)中的 `DividendEndpoint`，使用 `GET /v1/shareholders/dividend`。按所查时期独立确认人民币 A 股的代码、场所、发行人及类别后指定 `ConfirmedCNY`。沪深使用已核对的代码段，北市要单独核对换码及有效期。不会从当前身份反推旧代码，产品声称支持的交易所后缀也不能证明具体标的实际有记录。

`DividendQuery` 限单一证券，支持不加筛选或指定一个登记日、除权除息日、实施公告日。没有用含义不明的范围参数推断是哪类日期。空数组视为未覆盖。单行的身份、日期、重复字段、列类型异常与可用记录分开，按返回行号报告。允许来源增列，不会把同名列的最后一个值当真。该端点无分页，未说明属于哪一类行数上限，达到通用较低的 6000 行时按可能截断处理。请按明确日期缩小范围。

| 输出 | 解释 |
| --- | --- |
| `PeriodEnd`、`Proposal`、`ImplementationNotice`、`Progress` | 分红报告期、预案与实施公告日、来源进度原文。日精度不能证明当日某时已可知 |
| `Cash`、`CashAfterTax` | 按该产品文档分别对应 `cash_div` 税前、`cash_div_tax` 税后，单位人民币元每股。核对原公告后再使用，不套用其他产品的列名习惯 |
| `Stock`、`Bonus`、`Capitalization` | 每股送转合计、送股和转增。三项不能相加。缺项不从其余字段反推 |
| `RecordDate`、`ExDate`、`PayDate`、`ListingDate` | 登记日、除权除息日、派息日及红股上市日。派息日不是个人实际到账凭据 |
| `Absent`、`Missing`、`Meta.Collected` | 未给出的数值列名、空值原因及实际取得时刻。真实零有独立数值，未知日期留空 |

默认运行 `go run ./examples/dividends` 只做离线回放。已有产品权益、核对账户和环境并安全注入 `QUANTSONAR_API_KEY` 后，才可显式加 `-online`，在本人服务器另加 `-server`。只请求 601398.SH 的 2024-07-16 除息记录，核对公开登记日和含税金额，仅打印计数。若差异存在请保留两处口径和原始单位，不自动修平。用独立模块复验时锁定提交、不使用 replace，记录架构、版本和时间范围。

接口提供的是当前可查询原报，不能回填历史修订、股东大会审议、实际到账、配股和增发。用[独立公告及版本链](../actions.md)核对这些事实，并将尚未核实的业务日留空。

<a id="disclosure-dates"></a>
## 财报披露日历

`quantsonar.DisclosureDates` 对应 PRO 的 `GET /v1/financials/disclosure-date`。在已获权环境中从安全配置提供 `QUANTSONAR_API_KEY`，运行 [go run ./examples/editions -online](../../examples/editions/main.go)，本人非交互服务器再加 `-server`。只请求一只确认过身份的证券，可选按 `Actual` 筛选实际披露日。日期按上海时区解释。缺失保留空日期，不能把预定日期替代为实际披露日。

原报 `end_date` 是报告期末，`ann_date`、`pre_date`、`actual_date`、`modify_date` 依次为首次公告、预约、实际披露和更正日期。更正日期不能单独证明财务数字重述。没有公告标识、范围和修订链时，不构造[正式报告版本](../filings.md)。按单次财务类 20,000 条上限检查潜在截断，未提供分页。响应为空按未覆盖，错证券或错筛选保留行级失败。仅经受控验证，尚无真实授权数据。

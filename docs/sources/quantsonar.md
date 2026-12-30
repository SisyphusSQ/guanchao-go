# QuantSonar 个人研究直连

<a id="quantsonar"></a>
## 准入与凭据

2026-12-30 核对[服务条款第六条](https://quantsonar.com/terms)、[REST 数据约定](https://quantsonar.com/docs)、[产品清单](https://quantsonar.com/capabilities)和 [OpenAPI](https://quantsonar.com/openapi.json)。本人持有对应产品权益时，可按条款使用个人研究工具。请核对实际订购范围、场所和运行环境。团队使用、商业交付、共享 Key、转售和对外分发均不在这个入口内。接口不替用户注册、试用或变更套餐。未经确认的留存、展示及再分发权不随读取权限取得。

- 在可信单跳传输上使用 `quantsonar.NewClient`。显式列出本人有权使用的 `Products`。用 [TokenSource](../transport.md) 在出站前设置 `X-API-Key`，固定直连 `https://quantsonar.com`，不记录凭据、明文响应和请求地址。没有凭据时直接拒绝。调用程序负责关闭空闲 HTTP 连接。
- 选用 `admission.PersonalResearch` 并按真实环境声明 Local、Server 或 Server 与 Scheduled。本人服务器也要逐产品核实。单客户端单并发。仅 PRO 产品按每分钟 200 次控制间隔。含 FREE 股票资料、[申万行业](../industry.md)、[指数日线](../index-history.md#quantsonar)或[ETF 基础信息](../fund-reference.md#quantsonar)时整个客户端按每分钟 30 次、滚动 24 小时 100 次控制。所有进程共用同一账户额度，可在 `Config.Windows` 中叠加更紧的[窗口](../quota.md)。已有内置或配置窗口时重复传入 `WithHTTPQuota` 将拒绝请求。不要轮换密钥或借试用配额。到达 401、403、429 或账户撤权立即停止。422 保留参数错误。不会自动换源。
- 当前按协议和受控传输验证。没有实测 FREE 或 PRO 权限、线上空值及截断样本、实时报价或个人服务器证据。以 [D04 产品条件](m2-accounts.md#quantsonar)和实际账户核对。可分别禁用目录中的来源、场所和能力。
- `quantsonar` 成为保留来源名。历史上若使用同名自有来源，应改为独立自定义标识并保留旧缓存来源映射。回退时先停用直连，再按原版本读取自有资料。

## 指数

[指数日线](../index-history.md#quantsonar)须获 FREE 的 `index_daily` 权限，按指数和日期读取原报点位，保留手、千元及成交统计范围缺口。

[单日成分和权重](../index-members.md#quantsonar)须获 PRO 的 `index_weight` 权限，保留来源日及百分数。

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

<a id="company"></a>
## 公司资料与主营业务

[公司资料示例](../../examples/company/main.go)默认离线，分别用 `-product stocks` 或 `-product main_business` 选择单项本人已获权产品。通过安全配置提供 `QUANTSONAR_API_KEY`。确认后台权限后可加 `-server`。2026-12-31 复核上述 OpenAPI 与产品清单，均按人民币 A 股代码显式查询，未获本人密钥时只核验受控协议。

| 产品 | 公开端点与限制 |
| --- | --- |
| FREE `Stocks` | `StockReferenceEndpoint()` 请求 `GET /v1/reference/stocks` 的单个 symbol。保留当前全称、简称、地区、分类标签、上市及退市日、原报状态 L、D 或 P。缺日期留空，缺交易所名称或币种不猜测。重名或重复不能合并为同一实体。当前快照无更新日，采集时间只证明取得时点 |
| PRO `MainBusiness` | `BusinessEndpoint()` 按 symbol 和 period 请求 `GET /v1/financials/main-business`。每行保留项目、币种、主营收入、成本、利润，按货币主单位读取。数字缺失保留 Missing，不能推算，币种未知或报告期不符列为失败。不同拆分角度可能重叠，不直接加总，不反推实际公告日 |

股票资料按 6,000 行、财务构成按 20,000 行检查可能截断。无独立报告或历史关系证据时不能自动转成[发行主体档案](../company.md)，不从行业名称推断主营业务。北市证券先确认有效代码、交易所字段及产品权限。实际报告覆盖、单位、场所和代码变更仍需获权实证。

<a id="statements"></a>
## 财务报表

2026-12-31 按 [OpenAPI 定义](https://quantsonar.com/openapi.json)核对。各表为单独的 PRO 产品，仅限本人已确认的研究权限。查询为单只股票、一个期末及一种范围，`report_type=1` 合并或 `6` 母公司。默认不取其他范围。无分页，达到 20000 行标记可能截断。有行不表示供应商提供了完整的会计报表或所有历史版本。示例不打印正文或 Key。

| 显式产品 | 请求路径 | 入口 |
| --- | --- | --- |
| `income` | `/v1/financials/income` | `IncomeStatementEndpoint()` |
| `cash_flow` | `/v1/financials/cash-flow` | `CashFlowStatementEndpoint()` |
| `balance_sheet` | `/v1/financials/balance-sheet` | `BalanceSheetEndpoint()` |

在项目根目录运行 `go run ./examples/financials` 只用示例。本人已核实服务器权益时，从本地安全环境提供 `QUANTSONAR_API_KEY`，运行 `go run ./examples/financials -server -product balance_sheet -id CN:XSHE:stock:300022 -end 2025-12-31`。母公司另加 `-parent`。未实测 PRO，不宣称具备持续服务证据。旧版自有报表可独立使用，回退时取消新产品注册。

`Report` 逐行保留公司类型、证券、报告期、公告日、实际公告日、原更新标识，以及协议列明的数字文本和十进制值。缺字段与 null 不相同。未给出倍率、币种、准则、重述版本或可知时刻时，不从证券或抓取时间猜测。只有实际核实正式版本后，才传入 `finance.Edition` 和金额单位来[构造当期列](../financial-statements.md)。同日多公告须按原文确认。不能只用 `update_flag` 排序或以公告预定日补实际公告。资产负债表的股东权益（含少数）对应总权益，不含少数的仅在合并口径映射归母权益。票据、商誉等无通用科目的字段保留在原报。

<a id="earnings"></a>
## 预告与快报

2026-12-31 核对 [OpenAPI](https://quantsonar.com/openapi.json) 的 `/v1/financials/forecast`、`/v1/financials/express`。获本人相应 PRO 权益后，在[独立示例](../../examples/financials/main.go)分别指定 `-product forecast` 或 `-product express`、完整证券 `-id` 和报告期末 `-end`。使用本人服务器时按授权增加 `-server`。不传 `-parent`。两个端点都没有合并或母公司范围参数，也没有原文许可。只返回原报指标，不提供摘要或原因全文。

一次仅请求单只、单期。不分页，达到 20000 行保留可能截断。按行隔离错标的、错期和颠倒区间。不对同日披露排序选版，不自动补全缺少的公告来源或更正历史。请按[披露版本和撤回](../earnings.md)处理。无 PRO 账户实测，旧版可停用产品并继续用自有披露。

## 财务指标与每日估值

`Indicators` 与 `Fundamentals` 为不同 PRO 产品，需分别核实权益和个人服务环境。按 [OpenAPI](https://quantsonar.com/openapi.json) 的 `/v1/financials/indicators` 与 `/v1/market/fundamentals` 读取单股单期末或单日。没有账户时不发请求。两种原报分别以上限 20000 和 6000 行判可能截断，未提供连续覆盖保证。详见[指标和估值的范围](../valuation.md#reported-metrics)。

## 股东户数

`HolderCounts` 仅用于本人已获 PRO 及以上股东户数产品及运行环境权限。[单股单日查询](../flow-holders.md#个人账户的股东原报)使用 `/v1/market/shareholders`。区分统计截止日和公告日，空数组保留未覆盖，6000 行起标可能截断，不推断持股榜单或账户合并方式。当前无账户实测。

### 重要股东增减持

`HolderTrades` 对应 PRO `GET /v1/market/holder-trade`，按指定证券和日期区间核对 `ann_date`。接口未单列起止筛选依据，公告日不落在请求区间时不接入该行。首末日覆盖和单位均须另核。`G/P/C` 为高管、个人和公司，其他主体原码保留。按普通产品 6000 行截断线处理，不将空数组推断为无事件。见[账户示例和口径](../ownership.md#reported)。无实户证据。

## 证券资金流向

2026-12-31（上海）对照[产品清单](https://quantsonar.com/capabilities)的 `moneyflow` 和 [OpenAPI](https://quantsonar.com/openapi.json) 的 `GET /v1/flows/moneyflow`。本人须获得 PRO 或以上对应权益并核实运行环境。按上文限制调用，只在内存中核对，未核实批量存储或展示权限。可单独移除 `MoneyFlows` 回退，不影响旧的自有资料查询。

- `MoneyFlowQuery` 只取本人核实身份、币种与当期代码的一只沪深北股票。传 `symbol` 和单个 `trade_date`，不混用起止日期。按上海交易日读取，不保证北市实际覆盖、更新时段或定稿。`Meta.Collected` 记录本次获得时间，不能倒填为当日可见时间。
- `MoneyFlowEndpoint()` 对应 `flow.reported_security`。`Bands` 按 `sm / md / lg / elg`（小、中、大、特大）保留买卖双方。`BuyLots / SellLots` 为手，`BuyAmount / SellAmount` 为人民币万元。`NetLots / NetAmount` 是供应商单列的净流入手数与万元。按 `flow.Estimate` 处理。不能从字段名推断主动方向、分档阈值、总净额算法，不能与 ETF 申赎、实时报价或交易所逐笔成交混用。
- 各档买卖差额只在两边都已提供时复算。缺列为 nil，显式 null 标出 `MissingEmpty`，负净流入与真实零值保留。协议列只给释义，按 JSON 数字或 null 读取，未实测其他编码。错代码、错日和类型异常按行报告。负的单边量额不参与计算。空表未覆盖，多行同日保留并报告冲突，不据返回顺序选版。按通用较低上限 6,000 行提示可能截断。
- [示例](../../examples/securityflow/main.go)默认只回放自编资料。`go run ./examples/securityflow -server` 演示已核准自有资料的 `RegisterFor`、交易日历与两个截止点，旧 `Register` 仍仅限本机。只有已有个人服务器权益、账户环境变量 `QUANTSONAR_API_KEY` 和一次预算时才可另加 `-online`。该模式不留存实际数值。
- 恢复实际核验时用独立工程跨券、跨日重复观察，按实际取得时刻、分类定义、单位和版本登记。先核来源给出的阈值及方向证据，再调用 [QuerySecurityFlows](../flow-connect.md) 做历史比较。定义发生变化或缺少时间证据时分开展示，不能把本次查询结果填成历史版本。

## 股票两融明细

按 [PRO 产品清单](https://quantsonar.com/capabilities)与 [OpenAPI](https://quantsonar.com/openapi.json)，显式选 `quantsonar.Margins` 和 `flow.ReportedMarginEndpoint()`，使用 `flow.TradingDayQuery` 对一个股票代码和一个交易日查询 `/v1/market/margin`。按人民币元读取 `rzye`、`rzmre`、`rzche`、`rqye`、`rzrqye`，分别对应融资余额、融资买入、融资偿还、融券余额和两融余额。按股读取 `rqyl`、`rqmcl`、`rqchl`，对应融券余量、卖出量和偿还量。无正式披露版本或当日归属证明，即使取得记录也有 `flow.ErrMarginCoverage`。详见[对账与使用边界](../flow-margin.md)。

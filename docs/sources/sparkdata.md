# 智元星火增发、两融与停复牌原报

<a id="sparkdata"></a>

## 使用期限和清理

2026-12-31（上海）逐项核对[股票增发](https://spark-data.cn/data/operations/StockShareIssuance)、[个股两融](https://spark-data.cn/data/operations/StockSecuritiesMargin)、[市场交易统计](https://spark-data.cn/data/operations/MarginTradeStats)和[停复牌](https://spark-data.cn/data/operations/StockHaltResume)。产品的模块、范围和历史跨度各异，四页均未列出允许长期留存的例外。标准在线订阅须遵守[用户协议 v2.0 第 5、10 条](https://spark-data.cn/legal/terms)和[套餐说明](https://spark-data.cn/plans)，还须满足单项产品和原始来源的限制。

- 先核对本人有效账户、产品、设备和用途，仅在本人独占控制的设备上做个人非商业研究。一次任务所需的原报只能短暂存于内存或临时计算缓存。**任务结束与单条数据取得满 24 小时，先到即清除**。调用方负责清理结果、缓存和临时对象。
- 不得把原报写入日志、文件、数据库或备份。改名、换格式、拼表或生成可还原原数、可替代在线查询的衍生资料，同受限制。禁止扫库、公开展示、对外共享或把接口与缓存交给第三方间接调用。
- 订阅到期、降级失权或账户终止时，立即停止使用受影响的数据，在 24 小时内彻底清除各设备、云盘和备份中的残留。清理期限不延长使用权。账户风险复核冻结时，立即停用全部受控原报。接口临时限流只暂停受影响的查询，恢复前核实权益与窗口。

基础行情的[停复牌日期与事由](spark-halts.md)使用单独的账户入口。

## 增发准入与约束

按[增发产品](https://spark-data.cn/data/operations/StockShareIssuance)及[通用操作协议](https://spark-data.cn/api-reference?operation=queryDataOperation)接入。须已获财务与基本面模块、所查证券及运行环境权益。本人电脑和个人服务器的非交互运行需逐项获准。不得共享密钥。尚无本人可用账户，未实测产品覆盖、扣费、更新和回溯天数。

- `sparkdata.NewClient` 仅声明 `equity.reported_issuances`。通过 `Config.Token` 提供本人的令牌，`Transport` 必须是可信单跳传输，禁止跟随重定向、重试或记录原始报文。固定向产品地址提交带 Bearer 凭据的 JSON 请求，不会触发试用、开通、购买或换源。
- 仅传一只本人已核实身份、代码生效期和人民币计价的沪、深、北股票。沪深用六位代码加 `.SH` 或 `.SZ`，北市仅支持已核实的 `920` 代码加 `.BJ`。要求回报为相同完整代码或相同六位代码。不能据此证明所有场所均已开通。
- `Page` 从 1 起。`Size` 为 1 至 2,000，每次只读一页。无按日过滤、游标或稳定版本保证。客户端单并发，每分钟至多 20 次，叠加使用者提供的剩余 `Windows`。这些限制只在同一客户端生效，须自行核清租户跨程序配额、实际费用及持权期。一次至多 8 MiB。拒权、限流、参数错误及上游失败即停。

## 核对字段

调用 `guanchao.Query` 时用 `sparkdata.IssuanceEndpoint()`、`sparkdata.Source`、`admission.PersonalResearch` 和 `model.MethodOnline`。版本及生成时间沿用可见的 `schema_version` 和 `generated_at`，生成时刻不能晚于获取时间 `Meta.Collected`。日期按上海市场业务日读取，缺报留空。查询返回的当前进度不等于某个历史时点已可见的事实。

| 字段 | 含义与边界 |
| --- | --- |
| `Type / Progress / Method` | 增发类别、方案进度、发行方式。保留停止实施等原文，不能用价格或计划日期证明已发行 |
| `Proposal / Meeting / Approval / Intent` | 首次预案、最新股东会决议、获批、意向书公告日 |
| `IssueOnline / ApplyOffline / Record / Priority` | 上网发行、网下申购开始、原股东登记及优先认购日 |
| `ResultAnnounced / Listed / ExDate` | 按产品释义 `listannouncedate` 为发行结果公告日，`newsharelistdate` 才是上市日。除权另看 `exrightdate` 和 `ExRightFlag` |
| `Price / PriceFloor / PriceCeiling` | 发行价格和预案价区间。价格不在预案区间内不能直接认定为数据错误，先核实版本 |
| `Volume / PrivateVolume / OnlineVolume / OfflineVolume` | 发行数量、定向配售及网上、网下数量。老股东每十股的优先配售比例在 `PriorityPerTen` |
| `Gross / Costs / Net` | 募集总额、费用和实际净额，均保留原报。未核实倍率、税费和版本前不能直接勾稽 |

金额和数量按原始十进制读取，缺失为 nil，零单独保留。以 `Currency`、`Units` 或只读的 `FieldUnits` 核对币种和倍率，后者供返回逐字段单位的网关使用。产品仅声明 `per_operation_schema` 或省略单位时，先向来源核准再换算。不得假定为股、元或万元。

## 失败与回退

产品页的 `data.rows` 和网关的 `data.provider_data.raw` 分开解析。两套行并存、操作名错配、业务失败或结构不符报协议错误。空表为未覆盖，坏行按页内行号和字段定位，有效行照常返回。产品说明允许聚合多返，按返回顺序仅处理请求大小以内的行。达到或超过页上限均提示 `guanchao.ErrTruncated`。无稳定方案、修订和披露时间序列，即使短页也有 `sparkdata.ErrCoverage`，调用者需同步检查 `model.ErrPartial`、记录和失败范围。

[示例](../../examples/issuance/main.go)默认离线。仅在具备上述授权并已在本人环境配置 `SPARKDATA_API_KEY` 时才可运行第二行。示例只统计与[发行人确认](../actions.md)所载 301162 上市日相符的行数。存在匹配也不证明股数、价格、状态和历史版本一致，未匹配不证明没有发行。

```sh
go run ./examples/issuance
go run ./examples/issuance -online -server
```

恢复时抽取获准的多个市场、日期及取消或修订方案。每次任务内用发行人原件核对阶段、时间、数量、币种与单位，验证不同页和同一页复查结果。任务结束后不留原报供下次重放。可以另记本人独立撰写、不含原数且无法还原原报的文字判断。回退时移除新增调用，可用另有授权的资料独立使用 `equity` 的方案版本查询。

## 两融明细与市场汇总

[个股两融](https://spark-data.cn/data/operations/StockSecuritiesMargin)与[市场交易统计](https://spark-data.cn/data/operations/MarginTradeStats)需要本人**资金与交易**模块相应权益。分别创建 `NewMarginDetailClient`、`NewMarginMarketClient`，固定操作独立认证。仅在本人已确认自用环境、市场、身份与额度后运行。每个客户端单并发、每分钟最多 20 次，再受配置窗口约束。租户和多客户端预算由持有人统筹，拒权、额度耗尽或限流时停止。旧增发客户端不会获授新能力。回退可移除相应客户端。

- 明细用 `flow.TradingDayQuery`。按当日实际证券身份提交带 SH、SZ 或 BJ 后缀的一只股票，核对 `stockcode` 的完整代码或六位原码和 `tradingday`。不能把内部标识 `stockobject` 当作交易代码。只映射[对账字段](../flow-margin.md)，不把净买入额、融资余量或融券卖出额混为余额和数量。条目按产品字段表读取文本，个股金额为元、数量为股。明确的单位或币种冲突拒绝该行。
- 汇总用 `MarginMarketQuery`。`MarketCode` 从已获权的产品字典取得，`ReportedName` 按已核原名填沪市、深市、京市、沪深两市或沪深京市，`Venue` 只在单一场所填写。手册示例为 `ALL`，不能拿来代指沪市，也不从证券后缀生成市场参数。核对 `secumarketcode`、`enddate` 后保留原值、币种、单位与生成时间。市场表没有说明逐项倍率或数量品种时，禁止按明细表的单位换算。
- 两者均取单日第 1 页，明细分页参数为数字，汇总为文本，页大小 5。可能多返，最多处理前 5 行，满页标记 `guanchao.ErrTruncated`。同一日同一身份多条记录保留冲突，不擅取其中之一。受控验证之外尚未取得真实 Key、逐市场字典、延期披露或修订样本。

| 对账字段 | 个股明细 | 市场统计 |
| --- | --- | --- |
| 融资余额 | `financevalue` | `financebalance` |
| 融资买入额 | `financebuyvalue` | `financebuyvalue` |
| 融资偿还额 | `financerefundvalue` | `financerepaymentvalue` |
| 融券余量 | `securityvolume` | `securitylendingmargin` |
| 融券卖出量 | `securitysellvolume` | `securitylendingsellvolume` |
| 融券偿还量 | `securityrefundvolume` | 未列出 |
| 融券余额 | `securityvalue` | `securitylendingbalance` |
| 两融余额 | `tradingvalue` | `margintradingbalance` |

按[单产品示例](../../examples/marginreports/main.go)恢复时，先用单一交易所字典与对应股票在同一业务日核对原报，再分别查当时的标的范围、未结余额范围、正式公开版本和当时可见时刻。没有依据的字段继续留空。

# 智元星火股票增发原报

<a id="sparkdata"></a>
## 准入与约束

2026-12-31（上海）查阅[增发产品](https://spark-data.cn/data/operations/StockShareIssuance)、[通用操作协议](https://spark-data.cn/api-reference?operation=queryDataOperation)、[套餐](https://spark-data.cn/pricing)和[用户协议](https://spark-data.cn/legal/terms)。接入仅供本人已获财务与基本面模块、所查证券及运行环境权益的个人研究。可在获准的本人电脑和个人服务器上非交互使用。留存限本人自用的私有环境，以实际合同为准。不得对外展示、转发、提供数据代理或共享密钥。尚无本人可用账户，未实测产品覆盖、扣费、更新和回溯天数。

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

恢复时分别抽取多个市场、日期及取消或修订方案，用发行人原件核对阶段、时间、数量、币种与单位，验证不同页和同一页复查结果。无法继续使用时停用该来源，保留已获准的离线证据。回退时移除新增调用，可继续独立使用 `equity` 的方案版本查询。

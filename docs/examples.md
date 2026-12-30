# 公开示例和升级核对

下列路径以模块根目录为起点。使用[快速开始](../README.md#快速开始)中的工具链和环境变量。下面的命令默认只用合成数据、显示用法或执行准入检查，无须真实账户。传输和附件示例会启动临时 TLS 回环服务，分页示例会在临时目录保存进度并清理。自备输入须先确认适用的使用条件。

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/tickflowpush`](../examples/tickflowpush/main.go) | [逐证券推送](tickflow-push.md)。默认只显示用途，须另有账号推送权益。 |
| [`go run ./examples/subscription`](../examples/subscription/main.go) | [原生推送生命周期](subscription.md)。受控回执和快照，退出后释放，不访问供应商。 |
| [`go run ./examples/consumer`](../examples/consumer/main.go) | 证券前导零、结果序列化和失败原因。检查 `unauthorized`、`not_covered`、`canceled` 与 `timeout`。 |
| [`go run ./examples/markets`](../examples/markets/main.go) | 内存 CSV 的 `001234` 有两个场所和币种。交易日来自资料，场所自然日另由时区换算。没有推断秒级报价权限或兑换汇率。 |
| [`go run ./examples/directory`](../examples/directory/main.go) | 同码有多个候选，限定范围后按来源原码反查。 |
| [`go run ./examples/history`](../examples/history/main.go) | 在已知交易日按历史信息查询上市阶段、名称与风险警示。 |
| [`go run ./examples/actions`](../examples/actions/main.go) | [公司行为回放](actions.md)。核对按披露时点可见的方案、同日送股与派息，以及计划和已确认的到账日期。 |
| [`go run ./examples/daily`](../examples/daily/main.go) | 两份日线逐日核对，保留重复项，检查分、元与手、股之间的换算依据。 |
| [`go run ./examples/provider`](../examples/provider/main.go) | 注册一个自有端点，取得带来源和币种的收盘价。 |
| [`go run ./examples/customdaily`](../examples/customdaily/) | 注册自定义日线，区分有效记录、缺值、完整空集、未支持和取消。 |
| [`go test -v ./examples/providercontract`](../examples/providercontract/contract_test.go) | 外部合成适配器与反例。未提供真实验证条件时返回 `providertest.ErrNotRun`。 |
| [`go run ./examples/transport`](../examples/transport/main.go) | 本机 TLS 单跳查询，输出完成阶段与记录数。禁止回环的环境请单独记录未执行。 |
| [`go test -v ./examples/quota`](../examples/quota/quota_test.go) | 受控时钟下核对限流、拒权、截止时间和恢复，不访问真实上游。 |
| [`go run ./examples/diagnostics`](../examples/diagnostics/main.go) | [公开诊断](results.md#生成公开诊断)。查看未定稿、延迟、缺报和截断，不输出原始记录。 |
| [`go run ./examples/pagination`](../examples/pagination/main.go) | 应用在临时目录保存记录和续点、中断恢复并处理批量拒权，示例结束后清理。 |
| [`go run ./examples/fallback`](../examples/fallback/main.go) | [显式选择与多源核对](fallback.md)。主源超时后保留失败证据，比较备用源和独立对照组的单位与缺行。 |

## 历史资料与本地计算

### 交易日、行情和证券状态

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/halts`](../examples/halts/main.go) | [停复牌](halts.md)逐日回放。第五天缺少正式状态，保留未知和缺报。 |
| [`go run ./examples/universe`](../examples/universe/main.go) | [发行日历与股票池](universe.md)区分上市日期变更、实际上市和可交易条件。 |
| [`go run ./examples/bars`](../examples/bars/main.go) | [周、月与分钟线](stock-bars.md)在午休两侧分别聚合，按四条输入复核日成交量 400 股、成交额 4850 元。 |
| [`go run ./examples/minutebars`](../examples/minutebars/main.go) | 默认显示提示。确认[单日分钟 CSV 口径](minute-csv.md)后，从标准输入读取自备记录，分别核对午休两侧的 48、16、8、4 根合成线。 |
| [`go run ./examples/publicminutes`](../examples/publicminutes/main.go) | 默认不联网。显式同意[研究条件](ashareminute.md)后，以 `-research -symbol 600519.SH` 获取固定历史档案，单列 09:30，核对常规分钟、缺口及四种合成粒度。 |
| [`go run ./examples/quotes`](../examples/quotes/main.go) | [自有行情截面](stock-quotes.md)同时保留延迟、过期、未报价、未覆盖市场和缺失跌停价。 |
| [`go run ./examples/intraday`](../examples/intraday/main.go) | [盘口与成交](stock-intraday.md)处理单侧五档、同秒两笔和未知方向，核对合成日线量额。 |
| [`go run ./examples/tradedetails`](../examples/tradedetails/main.go) | [按源分笔](stock-intraday.md#按源返回分笔) 用四行自编数据区分同秒重复、零与缺失。无源序号和独立汇总。 |
| [`go run ./examples/publictrades`](../examples/publictrades/main.go) | 默认不联网。核实[教学用途](sources/access.md#ddbsample)后用 `-research -symbol 000001.SZ` 读取单日明细，输出缺字段和未核对项。 |
| [`go run ./examples/tradecsv`](../examples/tradecsv/main.go) | [自备分笔 CSV](stock-intraday.md#本地分笔-csv) 演示同秒两条合并记录，按来源序号分页，同窗股数相同、成交额少 1 元。全部使用合成输入。 |

### 财务报表、股本和估值

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/filings`](../examples/filings/main.go) | [财报版本](filings.md)在 15 时选中初版，17 时选中更正版。 |
| [`go run ./examples/statements`](../examples/statements/main.go) | [三表摘要](financial-statements.md)保留万元与元、现金净流出的符号及出处。 |
| [`go run ./examples/periods`](../examples/periods/main.go) | [单季与滚动指标](periods.md)从六份累计表核对跨年计算。 |
| [`go run ./examples/earnings`](../examples/earnings/main.go) | [业绩披露](earnings.md)展示单侧预告、修订、快报和正式值，再用正式利润表复算净利率。 |
| [`go run ./examples/shares`](../examples/shares/main.go) | [股本与解禁](shares.md)分开初始、变更后及实际流通日期，区分解禁量与流通股数净变化。 |
| [`go run ./examples/adjust`](../examples/adjust/main.go) | [复权](adjustments.md)保留原价 100 与 60。前复权首日为 57.4286，后复权次日为 104.4776。 |
| [`go run ./examples/valuation`](../examples/valuation/main.go) | [市值与估值](valuation.md)按原始收盘价复算总市值 120 万元、流通市值 72 万元、市盈率 12 倍等七项。另见[历史时点回放](historical-replay.md)。 |
| [`go run ./examples/ownership`](../examples/ownership/main.go) | [回购、股东变动与质押](ownership.md)核对方案进度和合同余额。 |

### 公告、新闻和研究资料

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/disclosure`](../examples/disclosure/main.go) | [公告与 F10 提示](disclosure.md)按身份核对跨源条目、更正和资料提示。 |
| [`go run ./examples/interaction`](../examples/interaction/main.go) | [问答和机构调研](interaction.md)区分可见答复、原报机构合计和明细。 |
| [`go run ./examples/news`](../examples/news/main.go) | [新闻、快讯与节目](news.md)按发布时间回放更正和增量。 |
| [`go run ./examples/research`](../examples/research/main.go) | [研报索引](research.md)按机构和股票筛选可见版本。仅查询本地元数据。 |
| [`go run ./examples/forecasts`](../examples/forecasts/main.go) | [评级、预测与一致预期](forecasts.md)用同一财年核对机构修订和供应商原报。 |
| [`go run ./examples/content`](../examples/content/main.go) | [链接与附件](content.md)分别读取链接、自有文件及回环测试资源。 |

### 指数、行业和基金

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/index`](../examples/index/main.go) | [指数目录、日线和估值](index-series.md)区分全收益指数、缺日线、估值快照不覆盖与缺市净率。 |
| [`go run ./examples/indexmembers`](../examples/indexmembers/main.go) | [指数调样与权重](index-members.md)对照公告日、调样生效日与独立权重日。 |
| [`go run ./examples/sectors`](../examples/sectors/main.go) | [行业、概念与地域](sectors.md)按分类版本和有效时间查成员。 |
| [`go run ./examples/rankings`](../examples/rankings/main.go) | [板块行情和资金排名](sector-rankings.md)用当日成分区分汇总和来源原值。 |
| [`go run ./examples/funds`](../examples/funds/main.go) | [基金目录](funds.md)从近似名称定位具体份额，核对场内外两个不同代码。 |
| [`go run ./examples/holdings`](../examples/holdings/main.go) | [跨市场持仓](fund-holdings.md)在报告期末、披露日和次日分别返回未覆盖、时点不确定、部分可用。 |
| [`go run ./examples/fundnav`](../examples/fundnav/main.go) | [份额净值和排行](fund-nav.md)比较含分红收益、并列名次及申赎限制。 |
| [`go run ./examples/etf`](../examples/etf/main.go) | [ETF 行情与折溢价](etf.md)区分盘中参考值与已公布的正式净值。 |

### 交易披露与资金流

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/seats`](../examples/seats/main.go) | [龙虎榜](flow-seats.md)按上榜事件与席位核对多原因披露。 |
| [`go run ./examples/blocks`](../examples/blocks/main.go) | [大宗交易](flow-blocks.md)保留同价的多笔成交并核对折溢价。 |
| [`go run ./examples/margin`](../examples/margin/main.go) | [融资融券](flow-margin.md)按场所和统计口径核对明细与汇总。 |
| [`go run ./examples/holders`](../examples/holders/main.go) | [股东与机构持仓](flow-holders.md)对照报告修订前后及上季范围。 |
| [`go run ./examples/flow`](../examples/flow/main.go) | [分档资金流与互联互通](flow-connect.md)核对实际披露频率和缺项。 |

### 宏观、利率与债券

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/macro`](../examples/macro/main.go) | [宏观序列](macro.md)按截止时点查初值、修订及缺期。 |
| [`go run ./examples/credit`](../examples/credit/main.go) | [社融与货币供应](credit.md)查两次发布，拒绝对不完整分项求和。 |
| [`go run ./examples/events`](../examples/events/main.go) | [经济日历](macro-calendar.md)按时区重放延期和实际公布。 |
| [`go run ./examples/rates`](../examples/rates/main.go) | [人民币年化报价](rates.md)把已发布的回购定盘换算成基点，单列未覆盖期限。 |
| [`go run ./examples/fx`](../examples/fx/main.go) | [外汇报价](fx.md)交换基准币，核对反向买卖两侧。 |
| [`go run ./examples/bonds`](../examples/bonds/main.go) | [债券和支付安排](bonds.md)按发行身份查询计息、付款和净价口径。 |
| [`go run ./examples/curves`](../examples/curves/main.go) | [国债与信用曲线](curves.md)核对同日利差和次日过期节点。 |
| [`go run ./examples/convertibles`](../examples/convertibles/main.go) | [转债历史](convertibles.md)在调价两侧重算[每张转股价值与溢价率](conversion-value.md)。 |

### 期货、期权和贵金属

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/contracts`](../examples/contracts/main.go) | [合约与夜盘](contracts.md)定位周末跨午夜的场次和适用规则。 |
| [`go run ./examples/futures`](../examples/futures/main.go) | [期货快照、日行情和会员排名](futures.md)核对场次、原码、收盘、结算和缺榜。 |
| [`go run ./examples/metals`](../examples/metals/main.go) | [贵金属](metals.md)区分现货与延期，核对成交重量与计价单位。 |
| [`go run ./examples/options`](../examples/options/main.go) | [期权链与两侧报价](options.md)按调整系列和精确行权价配对，查看缺少的一侧及看涨报价附带的 IV 和时刻。 |

### 技术指标

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/indicators`](../examples/indicators/main.go) | [九项技术指标](indicators.md)按窗口预热并在相同交易进度比较成交量。 |

### 市场信号和规则

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/moves`](../examples/moves/main.go) | [异常波动与监控](moves.md)复算三日偏离 20 个百分点，对照渠道去重与原报，并单独回看公告解除。 |
| [`go run ./examples/price-limits`](../examples/price-limits/main.go) | [涨跌停与连板](price-limits.md)核对一次开板和回封。次日只有收盘，路径未知。 |
| [`go run ./examples/heat`](../examples/heat/main.go) | [市场热度与题材](heat.md)对照同源排名，保留并列、新进、退出以及原报标签的署名。 |

## 文件和正式来源的准备条件

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/szse`](../examples/szse/main.go) | [深市日历文件](szse.md)。无参数只解析合成闰月。可另传正式通知及独立交易日数核对已结束月份。 |
| [`go run ./examples/publicdaily`](../examples/publicdaily/main.go) | 默认仅提示用法。符合[使用条件](reconciliation.md)后加 `-research` 匿名直连，可再用 `-sh1` 传入自备 XLSX 对账。 |
| [`go run ./examples/publicbars`](../examples/publicbars/main.go) | 默认不联网。符合 [TickFlow 使用条件](tickflow.md)后加 `-research`，检查春节月的原生月线和 15 条日线的同源合成结果。 |
| [`go run ./examples/longbridge`](../examples/longbridge/main.go) | [可选长桥日线](longbridge.md)仅预检，显示待准入，不取凭据或行情。 |
| [`go run ./examples/tdx -id CN:XSHE:stock:000008`](../examples/tdx/main.go) | [可选通达信文件](tdx.md)当前预期非零退出，提示未打开文件。标识仅用于准入检查。 |
| [`go run ./examples/reconcile`](../examples/reconcile/) | [长桥与通达信扩展演示](reconciliation.md#可选扩展)默认只用合成输入，五项相等，一项成交额可由存储精度解释。加 `-live` 后当前预期非零退出，该组合的实样对账未执行。 |
| [`go run ./examples/pcf`](../examples/pcf/main.go) | [ETF 申购赎回清单](pcf.md)按交易日区分预估现金和前日现金差额，第二份异常输入报告第 15 行替代标记未知。也可[明确研究用途、场所和业务日](pcf.md#免注册核对交易所公告)，从标准输入核对沪深交易所公告 XML。另加 [`-online`](pcf.md#直读单份公开公告) 才请求所选交易所的单份文件，只输出汇总。用 [`-online -efunds-url`](pcf.md#易方达深证-100-历史档案) 可改选用户确认的易方达 159901 单份历史档案。 |

## 在已有消费模块使用

将选中示例目录内的全部 Go 文件复制到自己模块的独立子目录，不混合不同示例的 `package main`。消费模块先引用已核验的 SDK 版本。复制示例后在消费模块运行 `GOWORK=off go mod tidy`，记入相应子包的间接依赖。在该子目录执行 `GOWORK=off CGO_ENABLED=0 go run .`，保留表内对应的命令行参数。纯测试示例执行 `go test -v .`。示例源码与依赖应取自同一版本。源码开发者可在仓库根目录运行以下测试，使用临时独立工程验证本地替换。首次在源码开发环境中使用时，先执行 `./scripts/verify-local.sh prepare` 缓存完整模块列表。

```sh
GOWORK=off CGO_ENABLED=0 go test -v -run '^(TestExternalConsumer|TestExternalDailyProvider|TestExternalClientWorkflow|TestExternalPublicDaily|TestExternalPublicMinutes|TestExternalTradeDetails|TestExternalReconciliation)$' .
```

## 读结果

1. 用 [`guanchao.Check`](client.md) 判断能否分派。优先确认来源、接入方式、市场、资产、粒度和日期范围。检查通过不证明某一证券实际有数据。
2. 把 [`model.InstrumentID`](instrument-id.md)、[交易日、披露与修订](time.md) 和[原单位、币种、缺失原因](values.md) 一起保留。没有独立依据时，不把采集时间当成公告时间，不把金额挪到其他币种。
3. 先查看 [`model.Result`](results.md) 的可用记录、逐行出处和失败项。用 `errors.Is` 检查 `model.ErrPartial` 及具体原因。只有 `Empty()` 才是已完成但没有数据。未覆盖、拒权、限流和解析失败分别处理。超时或取消时，先记录已确认的范围，再由调用方决定是否续取。

## 更换 SDK 或上游版本

记录使用的 Go 版本、模块版本或源码提交。升级前对照能力矩阵中该路径的 API、证据、数据规格和所需权限。重新编译应用的调用代码，在开发环境用自有样本核对日期边界、空值、源端单位、错误分类与公开字段。上游接口或条款变化时重新核准。[自定义适配器测试](provider-contract.md) 可离线执行，线上样本另行记录。从 v0.1.0 升级请先查阅[迁移清单](migration.md)。

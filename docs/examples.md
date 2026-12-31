# 公开示例和升级核对

下列路径以模块根目录为起点。使用[快速开始](../README.md#快速开始)中的工具链和环境变量。下面的命令默认仅使用本地示例资料、显示用法或执行准入检查，无须真实账户。传输和附件示例会启动临时 TLS 回环服务，分页示例会在临时目录保存进度并清理。自备输入须先确认适用的使用条件。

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
| [`go test -v ./examples/reliability`](../examples/reliability) | 受控环境下验证取消、凭据失效、协议变化、断线、资源释放及恢复。不能证明上游服务可用或已取得权限。 |
| [`go test -v ./examples/quota`](../examples/quota/quota_test.go) | 受控时钟下核对限流、拒权、截止时间和恢复，不访问真实上游。 |
| [`go run ./examples/diagnostics`](../examples/diagnostics/main.go) | [公开诊断](results.md#生成公开诊断)。查看未定稿、延迟、缺报和截断，不输出原始记录。 |
| [`go run ./examples/pagination`](../examples/pagination/main.go) | 应用在临时目录保存记录和续点、中断恢复并处理批量拒权，示例结束后清理。 |
| [`go run ./examples/fallback`](../examples/fallback/main.go) | [显式选择与多源核对](fallback.md)。主源超时后保留失败证据，比较备用源和独立对照组的单位与缺行。 |

## 按产品或资料选择示例

从同一开发提交运行下列命令。默认不访问上游。显示用法、校验配置和合成回放都不能证明实际账户可用。需要真实数据时，先对照[验收矩阵](capabilities/m2-coverage.md)和[产品及权限](capabilities/m2-admission.md)，再按[独立工程说明](m2-verification.md)准备环境。

### 证券、场次和公司沿革

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/tradecalendar`](../examples/tradecalendar/main.go) | [开市日历](cn-calendar.md) | 显示参数，可选择实际来源 |
| [`go run ./examples/cncalendar`](../examples/cncalendar/main.go) | [跨年日历](cn-calendar.md) | 读沪市场所计划和跨年开市日 |
| [`go run ./examples/tradinghours`](../examples/tradinghours/main.go) | [交易时段](trading-hours.md) | 只说明所需授权 |
| [`go run ./examples/stockdirectory`](../examples/stockdirectory/main.go) | [证券名录](stock-directory.md) | 显示用法，不推断同码证券身份 |
| [`go run ./examples/stockhistory`](../examples/stockhistory/main.go) | [上市状态](stock-history.md) | 展示历史时点的部分覆盖与缺口 |
| [`go run ./examples/warnings`](../examples/warnings/main.go) | [风险警示](risk-history.md) | 分别核对并存的警示及解除依据 |
| [`go run ./examples/suspensions`](../examples/suspensions/main.go) | [停复牌](stock-suspensions.md) | 保留日内停牌区间和动作 |
| [`go run ./examples/iposchedule`](../examples/iposchedule/main.go) | [新股日程](ipo-history.md) | 申购与上市事件分开，缺项返回部分结果 |
| [`go run ./examples/meoz/stocks`](../examples/meoz/stocks/main.go) | [猫爪证券资料](sources/meoz-stocks.md) | 核对曾用名请求。基础资料、风险标记及停复牌须分别选用 |
| [`go run ./examples/meoz/ipo`](../examples/meoz/ipo/main.go) | [猫爪新股申购](sources/meoz-stocks.md) | 限定单券和申购区间，上市日期另核 |
| [`go run ./examples/rqdata`](../examples/rqdata/main.go) | [米筐证券变更](sources/ricequant.md) | 核对沪深上市变动区间，警示变更另需单券全历史权限 |
| [`go run ./examples/sparkhalts`](../examples/sparkhalts/main.go) | [SparkData 停复牌](sources/spark-halts.md) | 核对单券、区间和单页请求 |

### 盘中行情、成交和市场状态

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/reportedquote`](../examples/reportedquote/main.go) | [单券报价](reported-quote.md) | 显示请求参数 |
| [`go run ./examples/reportedbatch`](../examples/reportedbatch/main.go) | [多券报价](reported-batches.md) | 显示批次用法 |
| [`go run ./examples/reportedsnapshot`](../examples/reportedsnapshot/main.go) | [同屏快照](reported-snapshot.md) | 比较行情与接收时间跨度 |
| [`go run ./examples/reportedbook`](../examples/reportedbook/main.go) | [五档](reported-book.md) | 核对 TickFlow 请求 |
| [`go run ./examples/reportedtrades`](../examples/reportedtrades/main.go) | [逐笔成交](reported-trades.md) | 检查成交请求，须另核产品权益 |
| [`go run ./examples/meoz/level2`](../examples/meoz/level2/main.go) | [猫爪历史逐笔](sources/meoz-level2.md) | 检查单券、交易日、分页和授权产品 |
| [`go run ./examples/sh2`](../examples/sh2/main.go) | [沪市成交](sh2.md) | 解析合成成交文件与坏行 |
| [`go run ./examples/auction`](../examples/auction/main.go) | [开盘竞价](opening-auction.md) | 检查股票竞价范围 |
| [`go run ./examples/breadth`](../examples/breadth/main.go) | [市场涨跌](market-breadth.md) | 按给定名单核对分母、平盘及缺报 |
| [`go run ./examples/meoz/monitor`](../examples/meoz/monitor/main.go) | [盘中异动](moves.md) | 仅核对查询配置 |

### 历史行情和复权

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/historicaldaily`](../examples/historicaldaily/main.go) | [历史日线](historical-daily.md) | 保留证券在当日的上市阶段 |
| [`go run ./examples/minutehistory`](../examples/minutehistory/main.go) | [历史分钟线](minute-history.md) | 核对单券单日五分钟请求，不猜测时间戳代表起点还是终点 |
| [`go run ./examples/dailybatch`](../examples/dailybatch/main.go) | [日线批次](daily-batch.md) | 显示代码、日期与来源参数 |
| [`go run ./examples/dailycomparison`](../examples/dailycomparison/main.go) | [日线对账](reconciliation.md) | 说明原生与合成周期的比较范围 |
| [`go run ./examples/beijingbars`](../examples/beijingbars/main.go) | [北市行情](beijing-bars.md) | 合成样本演示北市周线与覆盖 |
| [`go run ./examples/stockminutes`](../examples/stockminutes/main.go) | [分时](stock-minutes.md) | 只检查分时请求，不推断历史分钟权限 |
| [`go run ./examples/factors`](../examples/factors/main.go) | [复权因子](adjustments.md) | 说明原价和累计因子试算范围 |

### 公司、财务和估值

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/company`](../examples/company/main.go) | [公司资料](company.md) | 读取示例公司的主营业务 |
| [`go run ./examples/sharecapital`](../examples/sharecapital/main.go) | [股本](shares.md) | 核对股本变动请求 |
| [`go run ./examples/issuance`](../examples/issuance/main.go) | [增发](sources/sparkdata.md) | 说明增发首页和上市日对照范围 |
| [`go run ./examples/buybackreports`](../examples/buybackreports/main.go) | [回购](sources/moomoo.md) | 显示证券代码、每页上限和首页范围 |
| [`go run ./examples/dividends`](../examples/dividends/main.go) | [分红](sources/quantsonar.md) | 保留税前每股原数 |
| [`go run ./examples/financials`](../examples/financials/main.go) | [三张报表](financial-statements.md) | 用合成输入展示勾稽差额 |
| [`go run ./examples/editions`](../examples/editions/main.go) | [报表版本](filings.md) | 选择指定日期可见的报表 |
| [`go run ./examples/marketmetrics`](../examples/marketmetrics/main.go) | [估值](valuation.md) | 检查指标及日期范围 |

### 公告、新闻、调研和研报

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/ashareapi/notices`](../examples/ashareapi/notices/main.go) | [公告目录](sources/ashare-information.md) | 检查沪市单券请求 |
| [`go run ./examples/ashareapi/noticechanges`](../examples/ashareapi/noticechanges/main.go) | [两轮单券目录变化](sources/ashare-notice-changes.md) | 只核对请求。比较须提供获准留存的上轮目录 |
| [`go run ./examples/ashareapi/noticedetail`](../examples/ashareapi/noticedetail/main.go) | [公告详情](sources/ashare-information.md) | 单独确认详情的使用条件 |
| [`go run ./examples/meoz/announcements`](../examples/meoz/announcements/main.go) | [历史公告](sources/meoz-information.md) | 回放历史记录与缺口 |
| [`go run ./examples/hscloud`](../examples/hscloud/main.go) | [恒生 896 沪深公告](sources/hscloud.md) | 以自编目录、正文与本机 TLS 文件站演示逐项授权。实际版次和附件对应关系须由获权资料确认 |
| [`go run ./examples/disclosure/changes`](../examples/disclosure/changes/main.go) | [公告更正](disclosure.md) | 核对更正动作和关联证券 |
| [`go run ./examples/meoz/questions`](../examples/meoz/questions/main.go) | [互动问答](sources/meoz-information.md) | 按原报版本核对覆盖 |
| [`go run ./examples/ashareapi/news`](../examples/ashareapi/news/main.go) | [个股新闻](sources/ashare-information.md) | 检查用途和参数 |
| [`go run ./examples/ashareapi/flash`](../examples/ashareapi/flash/main.go) | [全市场快讯](sources/ashare-flash.md) | 检查快讯请求，不能沿用个股新闻权限 |
| [`go run ./examples/sfc`](../examples/sfc/main.go) | [香港证监会通函](sources/sfc.md) | 提示本人核实条款，不请求真实订阅 |
| [`go run ./examples/lawstar`](../examples/lawstar/main.go) | [法规订阅增量](sources/lawstar.md) | 解析合成批次，按目录版本对照施行日期 |
| [`go run ./examples/asharehub`](../examples/asharehub/main.go) | [调研活动](sources/asharehub.md) | 说明如何按接待日查活动或选择参与记录 |
| [`go run ./examples/ashareapi/reports`](../examples/ashareapi/reports/main.go) | [研报](sources/ashare-information.md) | 说明如何选择目录或逐篇获权文字，不下载附件 |
| [`go run ./examples/reportedforecasts`](../examples/reportedforecasts/main.go) | [盈利预期](forecasts.md) | 说明可选择机构原报或供应商一致预期 |
| [`go run ./examples/policy`](../examples/policy/main.go) | [监管文件](policy.md) | 区分施行与废止前版的日期 |

### 指数、板块和行业

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/indexdirectory`](../examples/indexdirectory/main.go) | [指数名录](index-directory.md) | 显示查询参数 |
| [`go run ./examples/indexquotes`](../examples/indexquotes/main.go) | [指数行情](index-quotes.md) | 检查报价配置，不与同码股票混用 |
| [`go run ./examples/indexdaily`](../examples/indexdaily/main.go) | [QuantSonar 指数日线](index-history.md#quantsonar) | 核对账户产品的单次请求 |
| [`go run ./examples/indexhistory`](../examples/indexhistory/main.go) | [TickFlow 指数日线](index-history.md#tickflow) | 按场所交易日检查日期，确认个人研究用途后可匿名查上证指数 |
| [`go run ./examples/indexweights`](../examples/indexweights/main.go) | [成分权重](index-members.md) | 检查历史日期请求 |
| [`go run ./examples/industry`](../examples/industry/main.go) | [行业分类](industry.md) | 显示查询参数 |
| [`go run ./examples/concepts`](../examples/concepts/main.go) | [概念归属](concepts.md) | 核对当日所属和明确调出 |
| [`go run ./examples/sectorboard`](../examples/sectorboard/main.go) | [板块榜单](sector-board.md) | 核对榜单配置 |
| [`go run ./examples/sectorprices`](../examples/sectorprices/main.go) | [板块行情](sector-prices.md) | 仅检查请求 |
| [`go run ./examples/sectorflow`](../examples/sectorflow/main.go) | [板块资金流](sources/top369.md) | 核对板块体系、代码和日期 |
| [`go run ./examples/sectorpositions`](../examples/sectorpositions/main.go) | [板块名次](sources/top369.md) | 分开原始行号和各口径名次 |

### 基金和申赎

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/fundreference`](../examples/fundreference/main.go) | [基金资料](fund-reference.md) | 核对产品与查询参数。加 `-product listing` 检查 [TickFlow 匿名 ETF 单券](fund-reference.md#tickflow) |
| [`go run ./examples/fundmanagers`](../examples/fundmanagers/main.go) | [基金经理](fund-managers.md) | 按指定时点回放任职记录 |
| [`go run ./examples/reportednav`](../examples/reportednav/main.go) | [基金净值](reported-nav.md) | 核对净值产品及请求 |
| [`go run ./examples/fundsize`](../examples/fundsize/main.go) | [基金规模](fund-size.md) | 核对产品与日期 |
| [`go run ./examples/reportedholdings`](../examples/reportedholdings/main.go) | [基金持仓](fund-holdings.md) | 检查披露产品与参数 |
| [`go run ./examples/etfquotes`](../examples/etfquotes/main.go) | [场内报价](etf-quotes.md) | 单独核对 ETF 行情产品 |
| [`go run ./examples/pcfhistory`](../examples/pcfhistory/main.go) | [申赎清单](pcf-history.md) | 核对版本、上期日期与申赎单位 |

### 交易披露和资金流

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/securityflow`](../examples/securityflow/main.go) | [个股资金流](sources/quantsonar.md) | 按可见版本计算所选档位的差额 |
| [`go run ./examples/disclosedleaders`](../examples/disclosedleaders/main.go) | [营业部与席位](flow-seats.md) | 离线检查配置 |
| [`go run ./examples/marginreports`](../examples/marginreports/main.go) | [融资融券](flow-margin.md) | 核对来源和查询范围 |
| [`go run ./examples/connectreports`](../examples/connectreports/main.go) | [互联互通](connect-reports.md) | 区分披露频率和通道交易日 |
| [`go run ./examples/ownerreports`](../examples/ownerreports/main.go) | [股东与持有人](ownership.md) | 显示股东类别和日期范围 |
| [`go run ./examples/reportedholders`](../examples/reportedholders/main.go) | [持有人披露](flow-holders.md) | 显示产品、证券和日期范围 |

### 宏观、利率、汇率和跨市场资料

| 命令 | 说明 | 默认行为 |
| --- | --- | --- |
| [`go run ./examples/nbs`](../examples/nbs/main.go) | [统计局订阅](sources/nbs-rss.md) | 核对准入和时区 |
| [`go run ./examples/nbs/news`](../examples/nbs/news/main.go) | [统计局发布](sources/nbs-rss.md) | 核对数据发布栏目 |
| [`go run ./examples/nbs/indicators`](../examples/nbs/indicators/main.go) | [统计指标](sources/nbs-rss.md) | 核对用途与统计期 |
| [`go run ./examples/nsdp`](../examples/nsdp/main.go) | [国家主要数据页](sources/nsdp.md) | 核对两期货币余额、单季 GDP 与价格指数的选列和用途 |
| [`go run ./examples/nbs/credit`](../examples/nbs/credit/main.go) | [公报信贷](sources/nbs-credit.md) | 核对公报项目 |
| [`go run ./examples/lixingercredit`](../examples/lixingercredit/main.go) | [理杏仁货币与信贷](sources/lixinger.md) | 检查货币供应量，社融和人民币贷款另选 |
| [`go run ./examples/lixingerrates`](../examples/lixingerrates/main.go) | [理杏仁利率](sources/lixinger.md) | 检查利率请求，国债期限另选 |
| [`go run ./examples/treasury`](../examples/treasury/main.go) | [美国国债](sources/treasury.md) | 核对曲线请求 |
| [`go run ./examples/beaschedule`](../examples/beaschedule/main.go) | [美国经济分析局发布日程](sources/bea.md) | 核对准入和显示时区，不读取日历 |
| [`go run ./examples/bearevisions`](../examples/bearevisions/main.go) | [美国 GDP 发布与修订](sources/bea.md) | 按公告日期离线回放十个截点，区分延期、取消与实际发布 |
| [`go run ./examples/ecb`](../examples/ecb/main.go) | [欧元参考汇率](sources/ecb.md) | 核对参考汇率请求 |
| [`go run ./examples/rqfixing`](../examples/rqfixing/main.go) | [人民币中间价](sources/rq-fixing.md) | 核对百日元对人民币的即期中间价请求，账户和基准数据使用权各自确认 |
| [`go run ./examples/tickflow/overseas`](../examples/tickflow/overseas/main.go) | [腾讯和苹果日收盘价](sources/overseas.md#tickflow) | 用自编日历离线检查。联网须另给已核当地日历 |
| [`go run ./examples/ashareapi/overseas`](../examples/ashareapi/overseas/main.go) | [港美股及美股指数延迟报价](sources/overseas.md#ashareapi) | 核对标的参数和准入 |
| [`go run ./examples/ashareapi/commodities`](../examples/ashareapi/commodities/main.go) | [商品报价](sources/commodities.md) | 单品种请求 |
| [`go run ./examples/massive`](../examples/massive/main.go) | [美国商品期货](sources/massive.md) | 仅提示供应商和交易所的两层授权，不自行选主力合约 |
| [`go run ./examples/taifex`](../examples/taifex/main.go) | [黄金和布兰特原油](sources/taifex.md) | 默认提示使用条件，确认后按明确的交割月份读取一次 |
| [`go run ./examples/nbu`](../examples/nbu/main.go) | [乌克兰央行](sources/commodities.md) | 核对参数及用途 |
| [`go run ./examples/usgs`](../examples/usgs/main.go) | [矿产品](sources/usgs.md) | 分开目录与原件 |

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
| [`go run ./examples/chinadata`](../examples/chinadata/main.go) | 用[合成月度资料](sources/chinadata.md)核对负的新增贷款和缺值。只读文件，不发网络请求。 |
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

## 在个人服务器使用自备资料

先核实资料能否用于所选环境，再把环境同时传给 `WithEnvironment` 和对应的注册方法。即使不需要联网，运行位置和调度方式也可能受资料许可限制。下面的程序都可以用随附输入在本地观察结果。

| 资料 | 消费者示例 | 所选环境和授权范围 |
| --- | --- | --- |
| 上市历史与风险警示 | [history](../examples/history/main.go) | `Server` 与 `Scheduled`。两种查询分别注册，不能据此推断整市名录完整 |
| 财报与股本 | [financials](../examples/financials/main.go)、[shares](../examples/shares/main.go) | 前者不选在线产品时只注册合成单表，默认为 `Local` 和 `Offline`，加 `-server` 后声明 `Server`、`Scheduled` 和 `Offline`。后者以 `Server` 和 `Scheduled` 分别注册股本和解禁 |
| 持仓 | [holdings](../examples/holdings/main.go) | `Server` 与 `Scheduled`。披露日和首次可用时刻分开 |
| 股票快照、逐笔和盘口 | [quotes](../examples/quotes/main.go)、[intraday](../examples/intraday/main.go) | `Server`、`Scheduled` 与 `Offline`。读取盘中档案不代表具备原生推送权限 |
| 指数与板块 | [index](../examples/index/main.go)、[indexmembers](../examples/indexmembers/main.go)、[sectors](../examples/sectors/main.go) | `Server`、`Scheduled` 与 `Offline`。区分目录、价格和成分。调样生效日期不能代替披露时点 |
| 警示事项和股东资料 | [warnings](../examples/warnings/main.go)、[holders](../examples/holders/main.go) | 加 `-server` 选择 `Server` 和 `Scheduled`。`warnings` 登记警示明细，综合风险状态见 `history`。户数和持仓各按原表查询 |
| 公告、快讯与调研 | [disclosure](../examples/disclosure/main.go)、[news](../examples/news/main.go)、[interaction](../examples/interaction/main.go) | `Server`、`Scheduled` 与 `Offline`。按公告、快讯、问答及接待记录分别登记。目录访问不包含正文权限 |
| 经济日历 | [events](../examples/events/main.go)、[bearevisions](../examples/bearevisions/main.go) | `Server`、`Scheduled` 与 `Offline`。按信息截点回看计划、取消与修订，未发布的值保留为空 |
| 货币、利率与外汇 | [credit](../examples/credit/main.go)、[rates](../examples/rates/main.go)、[curves](../examples/curves/main.go)、[fx](../examples/fx/main.go) | 加 `-server` 选择 `Server` 和 `Scheduled`。统计期间、利率期限、曲线观测日、货币对与每份数量按各表核对 |
| 合约与贵金属 | [contracts](../examples/contracts/main.go)、[futures](../examples/futures/main.go)、[metals](../examples/metals/main.go) | 使用 `Server`、`Scheduled` 和 `Offline`。按资产分开目录和场次。日表、快照和金属历史分别登记，不会取得期权或会员榜权限 |
| 研报、预测和一致预期 | [research](../examples/research/main.go)、[forecasts](../examples/forecasts/main.go) | `Server`、`Scheduled` 和 `Offline` 同时声明。目录、机构预测和供应商原报各自注册，不授予全文权限 |

产品示例中的 `-server` 参数也可能只选择 `Server`，例如[单笔盘口查询](../examples/reportedbook/main.go)。迁移时看各程序的 `WithEnvironment`，用 `Discover` 读取登记结果，再以 `Check` 检查所选请求。若使用条件还包含定时或离线要求，调用方与登记方都要显式声明这些用途。不能只改启动参数就将一次服务器查询放进定时任务。

注册只决定允许分派的用途。`Scheduled` 不会安装定时任务，`Offline` 也不能代替操作系统的网络隔离。每个具体产品的取数、留存和展示条件仍按[来源要求](sources/m2-server.md)确认。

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

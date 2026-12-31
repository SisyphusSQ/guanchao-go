# 变更记录

### Unreleased

- feature
  - 按证券、交易场所和历史时点查[证券名录](docs/stock-directory.md)、[交易日](docs/cn-calendar.md)和[上市状态](docs/stock-history.md)。保留停复牌、风险警示和公告修订的依据。
  - 分开[单券与批量报价](docs/reported-batches.md)、[同屏快照](docs/reported-snapshot.md)、[原生推送](docs/subscription.md)和[历史日线批次](docs/daily-batch.md)。区分申报时间、行情时间、接收时间和覆盖缺口。
  - 新增[报表版本](docs/filings.md)、[指数成分](docs/index-members.md)、[基金持仓](docs/fund-holdings.md)、[交易披露](docs/flow-margin.md)、[资讯](docs/sources/ashare-information.md)及[宏观数据](docs/sources/nbs-rss.md)等产品入口。按[产品清单](docs/capabilities/m2-admission.md)核实费用、使用环境、留存及展示条件。
  - 增加[恒生沪深公告](docs/sources/hscloud.md)、[人民币中间价](docs/sources/rq-fixing.md)及[黄金与布兰特原油日表](docs/sources/taifex.md)入口。账户、来源条款和可用环境按产品确认。
- optimization
  - [自备资料](docs/examples.md#在个人服务器使用自备资料)按端点和使用环境登记。旧注册方法保留本机范围，定时查询须单独声明。
  - [历史估值](docs/valuation.md)允许单独核对当日总股本和同类股数。缺少流通明细时保留总市值，流通市值明确报缺。
  - 为独立消费者补充按来源隔离的配额、取消、恢复与连接释放验证。见[公开示例](docs/examples.md)和[独立模块验收](docs/m2-verification.md)。
- bugFix
  - [个股新闻](docs/news.md)按档案分别报告缺少证券映射的时间段。另一只证券的关联仍然有效。
  - [股票周期行情](docs/stock-bars.md#时间边界)遇到整日停牌与场所休市矛盾时报告冲突，原生和合成周月线不再把该窗口当作完整记录参与对账。
  - [报价时效](docs/reported-quote.md)按实际接收时刻判断当时能否看到报价。[周月线与日线合成](docs/stock-bars.md)在有场次记录时核对最后应报场次的结束时刻。
  - [批量查询](docs/pagination.md)遇同一在线来源拒权、限流或额度不足后停止分派。用 `ErrBatchStopped` 识别因前项限制而跳过的请求。
  - [账户分时](docs/stock-minutes.md#ashareapi)遇异常格式或跨日超限时保留同一响应中的限流信号，批量查询停止后续请求。
  - [跨市场快照](docs/stock-quotes.md)遇同一在线来源拒权、限流或额度不足后保留名单及已收报价，并标记未发送场所。
  - [新股安排](docs/ipo-history.md)和[实际复牌](docs/stock-suspensions.md)按披露版本核对执行日期，避免把计划当成已经发生的结果。
  - [匿名报价](docs/reported-batches.md)收到错券等异常响应时保留同一次限流或等待信号，批量查询跳过其余证券。有效缓存报价仍可读取。
  - [匿名客户端](docs/reported-quote.md#ashareapi)将已确认的超额行计入共享预算。日线空页保留上游明示的截断。
  - [AShareAPI 账户](docs/sources/ashare-information.md)收到异常响应时保留已确认的限流和等待提示，避免批量查询继续请求下一只证券。
  - [USGS 年报](docs/sources/usgs.md)在启用原件读取时将默认响应上限调至 20 MiB，支持完整读取 2026 年第 1.3 版。只查目录的客户端默认仍为 16 MiB。
  - [HTTP 传输](docs/transport.md)在读响应时取消或到期，仍保留已收到的拒权、限流及 429 的剩余等待时间。
  - [板块排名](docs/sector-rankings.md)的在线资金源在续页拒权、限流或额度不足时停止后续查询，保留已核结果并标明未发送的证券和日期。
  - [龙虎榜](docs/flow-seats.md)读取后续页遇到在线来源限制时保留先前事件，后续场所标明未发送。
  - [风险警示](docs/risk-history.md)同版重复取件保留最早取得时间，避免被误判为公告版本冲突。
- note
  - **含破坏性变化。** 移除期权理论定价与隐含波动率求解、期货连续合约生成、筹码分布模型、昨日涨停池及晋级统计、自然语言研报检索。保留原报风险字段、具体期货合约、基础指标、当日状态和普通检索。请核对[逐项迁移与回退](docs/migration.md)及[公开 API 差异](docs/api-changes.md)。
  - 模块路径不变，已发行的 `v0.1.0` 继续按原版本使用。开发版的[验收矩阵](docs/capabilities/m2-coverage.md)标明各项实测、所需权益与待补证据。新增入口不保证所有环境或市场可用。

### v0.1.0(20261230)

- feature
  - [单股分钟直读](docs/ashareminute.md)支持在本机免注册读取沪深北固定历史快照，核对版本与文件摘要。单列 09:30 的记录，按两场合成 5、15、30、60 分钟，输出部分区间和缺口。
  - [易方达深证 100 历史清单](docs/pcf.md#易方达深证-100-历史档案)支持直读单份管理人档案或离线解析 `[ETF100]` 八列文本，保留原始替代标记、空白市场和申赎两个方向的金额。
  - [分页查询](docs/pagination.md)新增 `QueryWithTotal`。盘口和成交按来源序号检查重放后的唯一条数。上游查询失败时，全天核对不再误报为仅缺金额。
  - [按源读取分笔](docs/stock-intraday.md#按源返回分笔)新增 `stock.QueryTradeDetails`、`tradecsv.ReadDetails` 和 `stock/ddbsample`。支持自备文件、定制来源和个人直连一只沪深股票的单日历史教材。缺少源序号、粒度或独立汇总仍可读，保留同秒多行、零值、缺失统计及未核对标记。
  - [分笔成交](docs/stock-intraday.md#本地分笔-csv)支持通过 `stock/tradecsv` 离线读入时间片和非定时合并记录。`stock.CompareTradeWindow` 比较同一时间段的独立条数或已核连续编号、股数与成交额。金额缺失时只返回可比结果和缺失原因。
  - [ETF 清单直读](docs/pcf.md#直读单份公开公告)支持在本机按代码和业务日获取单份沪深交易所 XML。命令行需同时指定 `-online` 和 `-research`。日期不符、无文件或拒权均不会自动换日或换源。
  - [准入清单](docs/sources/admission.md)按用户直连方式分别审查单份沪深 ETF 公告和单只股票的历史分钟快照。可按场所停用在线路径，保留独立文件入口。
  - [股票分钟 CSV](docs/minute-csv.md)支持离线读取中文、英文表头和无表头文件。用单日 1 分钟输入逐段核对 5、15、30、60 分钟的开高低收和成交量额，保留原始单位与额外字段。
  - [TickFlow 研究模式](docs/tickflow.md)支持免注册查沪深人民币 A 股 2024 年起的历史日线和完整周月线。可[直接核对春节月](docs/stock-bars.md#免注册核对一个月)的原生与合成量价。
  - [免注册日线](docs/reconciliation.md)支持从本机直连 MoneyTree，断网读取自备的 CIIS SH1 日终文件，逐日核对未复权价格、成交量和金额。保留未定稿状态、精确差额及可复现的 XLSX 价格尾数。
  - [ETF 申赎清单](docs/pcf.md)可按来源离线核对沪深交易所公告 XML，命令行示例按业务日统计四类替代规则。读取沪市管理人 `ETFDefinition` 文件时，保留替代规则与申赎限额，过滤投资者账户和交易单元。
  - [深市交易日历](docs/szse.md)可用正式休市通知和独立月交易日数核对历史月份。明示日期与事后核实的日期分别记录可知时间。
  - 支持按证券所属市场、交易场所、资产类别和原始代码查询自有资料。区分交易日、实际时刻、业务生效与首次可知时间，保留币种、单位、精度和缺失原因。
  - 提供自定义数据源、文件读取、逐页处理、批量查询、断点续取与显式换源。局部失败可与有效记录同时返回，详见[错误字典](docs/results.md)。
  - 支持从自有资料还原历史股票池、公司行为、股本和已披露财报，复算复权价格及历史估值。可查询资金披露、指数成分、基金净值及持仓。
  - 支持按可见版本检索公告、问答、新闻和研报，回放宏观指标、利率、汇率、债券和衍生品，离线计算技术指标、行情信号、连续合约和期权模型值。
- bugFix
  - 直读单股分钟档案时，即使已指定文件摘要，也会拒绝与首跳直返文件的 `ETag` 冲突的声明。
  - 用内置研究日线合成周月线时，禁止把截止当天的盘后数据提前带入当日回放。
  - 收到已核实标的和日期的异常日线时，保留字段错误，避免把该日重复列为未收到。未读页仍报告缺口。
  - 日线快照的重复行在版本或状态上相互矛盾时，对账摘要不再采信首行的对应字段。
  - 深市元旦休市从前一年延续到当年时，按两端写明的年份校验日期和星期，只导入所选月份。
  - 同一首发时刻用不同时区偏移书写时能正确匹配。资金流日值与连续合约收盘会核对已公布的场次修订。
  - 席位、大宗、两融和股东披露按境内业务日核实异地发布的日期区间。时间依据不足时不计算折溢价或持仓变化。
  - 相邻两期回购披露会检查每种可比金额口径。发生累计倒退时保留原报并暂停差分。
  - 同页存在可读记录、拒权和来源截断时，分页与批量结果会保留两种失败原因。
  - 未知空 XML 扩展字段的错误不再显示私有标签，保留行号与成分序号。分页示例在创建临时目录或读取存档失败时省略本机路径。
- note
  - [验收记录](docs/acceptance.md)补充深市日历、指数日线和估值、沪市五档及盘后固定价格逐笔、沪深北历史分钟及 ETF 禁止替代行的实样范围。[沪深单日明细](docs/stock-intraday.md#dolphindb-教学样本核查)对照 7,003 行原始字段。
  - [跨领域验收记录](docs/acceptance.md)补充 Go 1.25.0 在独立工程安装、运行示例的结果和[严格分笔的可选同窗对照](docs/stock-intraday.md#如何确认一份真实分笔样本)。
  - 因[单股档案的压缩依赖](docs/file-dependencies.md#分钟档案)，最低工具链从 Go 1.23.0 提升至 1.25.0。仍为单模块，支持 `CGO_ENABLED=0`。没有前一正式版可作升级对照。
  - 匿名日线限已确认有权的个人非商业研究。长桥和通达信是待核的可选扩展。SDK 不分发行情、受限原件或凭据。使用前核对[能力矩阵](docs/capabilities/matrix.md)和[来源条件](docs/sources/admission.md)。已有使用者请阅读[兼容与升级说明](docs/release.md)。
- script
  - 提供[本地构建与验证](docs/local-verification.md)、[公开材料审查](docs/public-materials.md)和[公开 API 对照](scripts/api-baseline.sh)入口。

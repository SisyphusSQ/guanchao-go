# 观潮金融数据能力矩阵

当前开发版先查 [M2 数据能力与实证范围](m2-coverage.md)和[来源产品及准入](m2-admission.md)。核对证据对应的提交，再按[示例索引](../examples.md)选入口。

## 历史任务与迁移

M2 精简后，原表保留 119 个用户任务、22 个支撑项和 6 个归档。升级时先读[逐项迁移说明](../migration.md)。[M2 来源盘点](../sources/m2-inventory.md)单列新需求、旧实现与待取证范围。新版的[独立工程](../m2-verification.md)及[服务器条件](../sources/m2-server.md)按产品和实际版本核对，不能由下方历史任务表的支持状态推断当前权益。

[原生订阅接口](../subscription.md)提供独立的声明、回执和退出机制。[TickFlow 逐证券报价及五档](../tickflow-push.md)已通过受控回环。实际产品、权益与服务器持续消费尚未核验。

先查 [用户任务表](tasks.csv) 的 `goal` 和 `scope`，再按 `id` 查 [参考入口表](references.csv) 的 `task` 和 `related`。反向查找时从入口的 `task` 找到唯一主责卡和验收条件。两个 CSV 都是 UTF-8，首行为列名，多值字段用 `|` 分隔。

[跨领域验收记录](../acceptance.md)分别列出[基线任务表](https://github.com/SisyphusSQ/guanchao-go/blob/c6d5e17ffedfb4614703c15e086a3a5aa2fee5f9/docs/capabilities/tasks.csv)的开发验证、后续补验和[用户直连的独立消费结果](../acceptance.md#用户直连整合后的独立消费)。读取 `version` 和 `evidence` 时，按每一行的提交、用途和样本区间判断。基线结果不自动覆盖后续修订。

**按路径核对支持范围。** `supported=yes` 的具体范围见任务表的 `scope` 列。公共类型使用合成输入验证，构建结果区分原生执行与交叉编译。任何工程能力通过都不能作为金融数据真实验收的证据。

先按[客户端环境与用途](../custom-daily.md#取数前查环境和权限)检查注册路径。能力发现通过仅表示声明与准入匹配，仍需单独验证运行环境、[账号及授权](../transport.md#到期撤销和权限不足)和在线覆盖。遇到部分成功时查[诊断与逐项缺口](../results.md#生成公开诊断)，分别处理[来源额度](../quota.md)和[续点](../pagination.md)。跨来源对照时核对[证券身份](../instrument-id.md)、[来源可用时点](../time.md)与[原始单位和换算](../values.md)。

从参考入口的来源编号查[审查记录](../sources/access.md)，再按来源、市场、场所、资产、能力、粒度和接入方式核对[内置准入](../sources/admission.md)。例如深市普通日历文件在规定用途下可通过准入，同源直连仍待核，历史行情命令已暂停。文件的准入、能否正确解析该版本和覆盖区间是否足够要分别确认。

[用户直连](../sources/access.md#用户直连准入)按公开范围、实际用途与访问影响单独判定。沪深 ETF 公告、沪深北一分钟历史快照和[沪深单日分笔教材](../sources/access.md#ddbsample)有条件准入。分笔按原始字段交付，明确序号、粒度、方向含义和覆盖能否核实。下表按任务记录实现与验收，准入条件的变化不会自动提升支持等级。

[免注册主路径](../sources/daily.md)使用 MoneyTree 查询沪深人民币 A 股日线，另从本地读取独立取得的沪市 SH1 Day 文件。[双源对账](../reconciliation.md)已核同一交易日的 904 只股票。可显式选择 [TickFlow](../tickflow.md) 查询历史日、周、月线。各路径只适用于使用者有权进行的个人非商业研究，不会自动换源。

表内 `approved` 仅适用于 `scope` 列列明的来源、输入和用途。验证使用自建样本或获准的单项核对，详见各行证据。SDK 不附完整名录、行情、公告或交易日表。各供应商接口仍逐路径判断，准入清单中的待核路径不会因此开放。

- [深市交易日历](../szse.md)限合法自备的个人非商业核对。正式休市通知须配合独立的月交易日数才能核齐示例月份，事后确认日期不能倒填。网页日历 JSON 未核。
- [通达信文件](../tdx.md)和 [Longbridge 日线](../longbridge.md)是可选扩展。前者缺外部读档依据和原件，后者缺实际账号与对应权限。这两项单列 `blocked`，均未用于主路径验收。
- [公司行为](../actions.md)、[财报与指标](../earnings.md)和[基金组合](../fund-holdings.md)要求调用方提供可用的结构化资料。部分披露、不确定时点和计算失败的处理随各份证据列明。
- [周月线和分钟线](../stock-bars.md)分开核对。沪深已核原生周线，深市另核整月和春节月。`provider.tickflow` 单列通过的范围。[沪深北公开快照](../ashareminute.md)实核单股历史文件各一份，共 15,261 根常规 1 分钟和 63 条单列观察，5、15、30、60 分钟采用本地合成。另有[自备分钟 CSV](../minute-csv.md)。北市缺口和跨来源差异见[逐窗核对](../stock-bars.md#公开快照的分钟核对)。台股个别周月示例与日线复算存在量额差异。[盘口和逐笔](../stock-intraday.md)已核沪市五档与科创板盘后固定价格交易。
- [按源分笔](../stock-intraday.md#按源返回分笔)实核沪深各一份 2013-01-04 教材，7,003 行逐格一致。源序号、粒度、方向含义未知，未证明当日完整或同窗独立量额相符。参考入口中的腾讯路径仍暂停。[严格分笔与同窗核对](../stock-intraday.md#本地分笔-csv)另用自编输入验证有来源序号的时间片与非定时合并成交。
- [股本与解禁](../shares.md)、[复权](../adjustments.md)与[估值](../valuation.md)保留不同的日期。参见[历史回放](../historical-replay.md)中可核对的单项与时点缺口。
- [指数目录、日线与估值](../index-series.md)限已获权的离线输入。按指数类型和统计范围核实四价、量额及独立估值截面。[ETF 申赎清单](../pcf.md)支持单份公告直读与自备文件。已核 10 份 XML 及 1 份[易方达历史文本](../pcf.md#禁止现金替代实测)，共 1,398 行。四类替代规则均有实样。各产品、版式和日期单独列示。
- [龙虎榜](../flow-seats.md)、[大宗交易](../flow-blocks.md)和[两融](../flow-margin.md)按自有披露范围抽查。选列、遗漏品种及单场所数据不代表全市场。按[基金排行](../fund-nav.md)和[ETF 折溢价](../etf.md)核对时还需同份额、同币种和完整的比较窗口。
- [统计局 PMI](../macro.md)只接受符合 s19 用途的本局资料。其他[信贷与货币表](../credit.md)、[经济事件](../macro-calendar.md)及[夜盘](../contracts.md)使用自有输入。获准处理某一类资料不改变另一产品的准入状态。
- [公告索引](../disclosure.md)、[互动与调研](../interaction.md)默认只读元数据。自有文字仅在确认授权后使用专用入口。[股东持仓](../flow-holders.md)以同口径名单和稳定主体为比较条件。
- [人民币利率](../rates.md)按产品、期限和各版实际可用区间查询。[外汇报价](../fx.md)将原始价格和指定数量的推导值分别返回。公开报价核对不证明历史逐笔覆盖。
- [五所期货日表和会员排名](../futures.md)使用约定的自备列和长表。单项核对不代表交易所原版格式或完整榜单，缺少正式结算时不作补齐。
- [分档与互联互通](../flow-connect.md)和[板块排行](../sector-rankings.md)只在自有记录、已知交易日及可比样本内复算。合成窗口不证明线上保留深度。
- [新闻](../news.md)、[研报](../research.md)、[机构预测](../forecasts.md)均按独立版本查询。[附件](../content.md)需要逐件核权。`content.remote` 核对了显式授权和一件公开测试 PDF，不能据此读取实际研报。
- [债券条款](../bonds.md)与[转债档案](../convertibles.md)按生效日与披露日选择。复算[利差](../curves.md)或[转股价值](../conversion-value.md)均需当日、同口径的可用原值。
- [期货快照与日线](../futures.md)只读取有依据的具体合约，供应商连续代码和 A50 不等于可得报价。[期权链](../options.md)和[贵金属](../metals.md)的自备记录均独立于交易所直连。自备期权快照与日表的风险字段按各自时点和原单位读取，本地定价已归档。
- [技术指标](../indicators.md)按明确的输入与窗口离线计算。指标可复算不代表输入行情已经获得准入。
- [涨跌停与连板](../price-limits.md)使用调用方提供的资料，开板次数需要可核对的完整逐笔。当日收盘分类与有完整高低价记录的统计分别列出。发行人公告只核对到收盘与停复牌，未据此核验盘口。
- [异常波动](../moves.md)的规则命中不等同于监管公告。正式监控和[热度标签](../heat.md)只查询有权使用的自备资料。未开通商业榜单、名单或实时推送。

## 从问题找到主责卡

| 查询目标 | 原表行与来源 | 主责与独立核对方法 |
| --- | --- | --- |
| 多源未复权日线 | 第 2、8、107 行对应 `s01`、`s35`、`s14`，都指向 `stock.daily`。第 3 行 `s23` 仍指向待核的可选 `file.tdx`。 | `TOO-847` 管查询契约，`TOO-849` 管自备文件。`TOO-831` 单独选正式渠道，新候选不占原表编号。由 `TOO-853` 核同日同证券的原价、成交量和成交额。 |
| 个股和行业研报 | 第 10、11 行共用 `s06`，第 15 行 `s10` 也归 `research.search`。 | `TOO-887` 对照筛选条件和研报标识。第 14 行专用检索已归档，见[迁移说明](../research.md#从-v010-迁移)。第 12 行附件由 `TOO-890` 单独核权，索引命中不能触发下载。 |
| 异动事件与统计 | 第 55 行 `x-moves` 对应入口 53 和 54，分别归 `signal.moves` 和 `signal.count`。 | `TOO-907` 对照事件身份、规则和触发时间，从含重复项的明细独立分组计数。本地规则命中另列 `signal.rules`。 |
| 停用行情 | 第 9 行 `s02` 记录上游行情失效。[原行说明](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/README.md#L170) | `TOO-829` 保留 `legacy.mootdx` 处置记录。文件与其他行情路径逐项核对。第 39、40 行的财务与资料提示分别审查。 |

## 计数与来源

对照 [a-stock-data v3.11.3 能力清单](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/README.md#L149-L372) 和 [来源表](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/README.md#L489-L529)，固定提交 `2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f`。README 原始文件的 SHA-256 为 `351ab95d195f863078feea34067e932c9bba3e2a51cdc498feefb7536ac8f0c4`。只保留检索所需的入口名和定位，来源许可与验收独立核定。

1. 按上游各表数据行连续编 `row`，排除表头和说明。共 107 行。第 11 行复用第 10 行，北向历史第 18 行仅本地留存，两者 `entry` 留空。第 55 行拆出 `list` 和 `count`，故 CSV 有 108 条记录。
2. 对有 `entry` 的记录计数，107 − 1 − 1 + 1 = **106**。原表前 95 行折算为 94 个主入口，末 12 行均为备用。保留停用入口的历史编号。备用及同源市场路由不增加用户任务数。
3. 以 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/capabilities/tasks.csv) 为统计基线。106 个入口按主责 `task` 去重得到 85 个条目，其中 83 个用户任务、1 个文件支撑项、1 个停用归档。合并协作项并补入历史还原、跨市场模型和离线计算等独立需求后，当时共 124 个用户任务、22 个支撑项及 1 个归档。开发版已移除的能力在[任务表](tasks.csv)中按原 ID 归档，文末离线检查的 `TestTasks` 输出当前分类计数。统计用户任务只数 `kind=task` 的唯一 `id`。统计已验证支持范围时再限定 `supported=yes`。
4. `s01` 到 `s37` 与上游来源序号逐一对应。按编号查[来源审查记录](../sources/access.md)的同名锚点，例如 `#s23` 查通达信盘后文件。`local` 表示本地资料或计算，不占来源编号。原表的主备关系仅作追踪，不决定观潮的准入和切换顺序。

东财部分产品无法仅凭 37 个名称定位，按固定版本公开说明中的产品标识另记。下列扩展编号不增加基线来源数量，审查时不得沿用同一主体其他产品的许可。

| 审查编号 | 产品范围 | 上游定位 |
| --- | --- | --- |
| `x-search` | 个股新闻搜索 | [L4143](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L4143) |
| `x-news` | 全球资讯列表 | [L4241](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L4241) |
| `x-pools` | 涨跌停等池 | [L5025](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L5025) |
| `x-watch` | 重点监控 | [L5177](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L5177) |
| `x-moves` | 异动明细及统计 | [L5227](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L5227) |
| `x-heat` | 人气与概念 | [L5485–5517](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L5485-L5517) |
| `x-notice` | 沪市公告备选 | [L8836](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L8836) |

## 字段与更新

### 参考入口表

| 字段 | 读写约定 |
| --- | --- |
| `row`、`line`、`entry`、`name` | 原表行序、固定 README 物理行号、按上述规则编的入口序号和检索名。 |
| `role`、`sources` | `primary` 主用、`backup` 备用、`alias` 共用、`local` 本地历史。来源可多选，表示参考归属，不能据此推定已有授权。 |
| `task`、`related` | 主责条目必须唯一，沿该 ID 查任务表的领域与执行卡。协作项可为空或多项，只用于查找相关工作。 |
| `decision`、`rationale` | `review` 路径待审、`metadata` 仅核元数据、`file` 限自备材料、`calculate` 本地复算、`disabled` 停用。处置原因记录关键限制与替代条件。 |

### 用户任务表

| 字段 | 读写约定 |
| --- | --- |
| `id`、`kind`、`goal`、`scope` | 稳定 ID、类别、用户要完成的事与目标范围。`task` 代表用户任务，`support` 代表工程或接入支撑，`archive` 只保留历史。实际支持范围按验收结果单列。 |
| `master`、`execution` | 所属领域及唯一执行卡。以本表的范围、证据和验收方法为公开说明。新增独立任务可不挂参考入口。 |
| `plan` | `sdk` SDK 基础能力、`file` 自备文件、`online` 直连、`index` 元数据、`compute` 本地计算、`data` 待选获准渠道或合法文件、`disabled` 停用。 |
| `review` | `pending` 待核、`approved` 仅适用证据覆盖的路径、`disabled` 禁用、`local` 纯计算或工程能力。后者不授予输入数据权限。 |
| `implementation`、`verification` | 实现分 `planned`、`partial`、`implemented`。验收分 `unrun`、`blocked`、`failed`、`verified`。归档两列均为 `excluded`。 |
| `api`、`version`、`evidence`、`acceptance` | 公开入口、提交或版本、可复核的脱敏证据链接、独立验收办法。尚无实现时可留空前三项，已有选型依据也可提前引用，失败或阻塞仍要附记录。 |
| `supported` | 默认 `no`。仅在范围内所有路径已有准入依据或属于纯本地能力，且完整实现并实测通过时写 `yes`。这是对外声明，不控制运行时开关。 |

1. 新增用户任务时先查相同目标，已有任务复用 ID。新增渠道走 `TOO-830` 审查和 `TOO-832` 准入声明。冻结的上游表不追加观潮自选渠道。
2. 实施卡更新对应任务的 API、版本和证据。证据逐路径列明来源、市场、时间区间、授权前提、样本依据、预期、实测、差异和限制。在线按来源选择免注册直连或获准账号，文件用合法自备样本，计算用可独立复算的输入。缺账号、缺样本及待确认的结果单列，部分成功不提升整项声明。版本或依据变化时撤回受影响的声明并重新验收。
3. `TOO-913` 按候选提交回读每项证据并与公开说明核对。升级对照版本时单独复核原行和主责，再同批更新来源索引、本文计数及 [离线校验](catalog_test.go)。

在仓库根目录执行以下命令，检查编号、引用、主责、基线分布和支持声明的必要条件。[公开入口检查](api_test.go)还会读取本地源码，核对当前平台下表中列出的类型、方法、函数和脚本是否存在。调用签名与行为另由[独立消费示例](../examples.md)验证。离线检查无法判定账户权限、证据真实性或来源数据质量。

```sh
GOWORK=off CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none go test -mod=readonly -v ./docs/capabilities
```

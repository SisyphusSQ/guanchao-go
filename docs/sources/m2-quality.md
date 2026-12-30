# 数据源的覆盖、时效与可比性

2026-12-31（上海）更新 · TOO-942、TOO-1038 · [逐路径质量表](m2-quality.csv) · [准入及恢复条件](m2-access.csv) · [任务与目标等级](m2-data.csv)

**早期 v0.1.0 对照中，2024 年 1 月沪深两股共 44 个交易日样本，MoneyTree 和 TickFlow 的未复权四价、成交额逐项相等，股数每天都不同。** 做依赖成交量的分析须固定来源、保留原始单位及实际差额。样本不能证明任一家更准确。两者均未提供可据以确认本次结果已定稿的字段。

## 当前实测和历史证据

[质量表](m2-quality.csv)按 `path` 保留早期调查的 `observations` 和原编号。原表的“未测”指初查未测。更新看 `validation`、`observed_on`、`observed_at`、`observed_commit`、`go_version` 和 `observed_scope`。`source_notes` 从本表所在目录解析。表内多个版本按观察范围分别理解，不表示同一提交取得全部结果。按 `demand` 关联[需求记录](m2-data.csv)与[主线变更和独立模块](../capabilities/m2-receipts.csv)。下文保留各批取数时间，不能随本页更新日期推移样本时间。

- 真实在线、真实文件、本机研究与受控回放分列。需账户的直连未取得本人相应服务实测，只有个人已获权时才可单独复核。来源未运行或拒权时不按空集处理。
- [日线五券同窗](../reconciliation.md)在本人服务器按同一提交核 1505 对日线。四价共 6020 项相同，沪深成交量有 1188 日不同，成交额有 287 日不同，北市量额单位仍待核。与早期两股的观察窗口分列。
- [市场分布](../market-breadth.md)在 01:51 仅核协议。04:45:01 以无替换独立工程实取匿名汇总 1 行，7 项匹配。SDK 保留 2 项缺口，不能据此确定统计日、行情时刻和分母，也无法验证分场所收盘名单。
- [历史回查](../workbench.md)以四个证券身份和公告可知日期约束取价。另组四股的 2024-12-31 历史日线在 2026-12-31 04:54 取得，两侧 48 个字段按原报核对，四价和金额相符，股数全部不同。只能事后回查，不能认作投资者当时可见。
- [公告更正与附件](../disclosure.md)采用手录的两组公开事实，在 `c5583496a3eb` 离线回放。火星人的通知和替代附件分别核对同一后继，另核 000803 同日更正，12 次均为部分覆盖，未推进续点。披露前收回无法证明正式发布后曾撤回。
- [美国地质调查局矿业年报](usgs.md)先在 `f751ee7505d0` 核 2025 年版，再于上海 06:52 在 `1a7f8727ed56` 查 USGS `10.3133/mcs2026` 第 1.3 版。原件超过当时 16 MiB 上限，拒绝交付。`e8227f659686` 复查目录，拒件回调零发送并保留目录。逐件许可后于 07:04:08 读完 17,646,709 字节并关闭。两年各一份当前原件，未核历史原件或证券研报。
- [统计发布栏目](nbs-rss.md#news)的两次独立读取分别在上海 00:36、06:26，均由 500 项筛出 498 项，逐项核对及本地分页恢复。第二次单独开始建立续点。80 组同日与一组钟面文本相同不证明同一发布时刻，未据此验证交易市场资讯。
- [BEA 订阅](bea.md)的 170 项是公开计划，其中 47 项仍在未来。取消、改期和公布按正式公告另做十个历史截点回放。另将[四份提前公告与六份正式稿](#bea-reports)逐项对照，含同日同时多项和已公布的 0.0%。05:07 和 05:12 两次独立订阅未收到 HTTP 状态。07:25 另一次订阅读到 170 条计划，其中六个 UID 各自对应一份正式发布稿。未取得同一事件连续修订的订阅原件。
- [07:30 晨报](../workbench.md)另用 `1c63f66208bd`。国家统计局数据发布订阅 500 条中，99 条已发布记录的日期和时钟字段与原报全部相符。距截止仍有约 147 秒未观察。美国财政部名义收益率曲线和 ECB 参考汇率各请求一次，均未收到 HTTP 状态。
- [基金持仓](../fund-holdings.md)分两次验证。沪深各一只 ETF 的季报和年报离线核六表 485 行，25 项季报与年报明细相符。159915 年报资产组合表股票金额比 118 行股票明细合计少 184,061.59 元。成本加公允价值变动、估值分层和总资产分项复算都与组合表相符，行业分类合计与明细相符。差额原因待核。同一批公开报告可辅助核对年末份额增减和单位净值，目录完整性、份额类别和完整经理任期均未获证。后台、定时和离线注册以自编资料验证，未使用基金产品账户。
- 指数名录跨上海自然日取得，名录业务时点未知。发布方、基日与更名按[发行资料](../index-directory.md)独立核对。三地目录与历史别名属于不同输入。
- [境外报价](overseas.md)早期五票的 150 行中，11 月 26 日仅港股有行，12 月 24 日均有，12 月 25 日均无。以[港交所假期](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/SEHK/2025/ce_SEHK_CT_075_2025.pdf)及[Nasdaq 交易日历](https://www.nasdaq.com/market-activity/stock-market-holiday-schedule)独立确认休市，不从缺行反推。按[NIST 夏令时分界](https://www.nist.gov/pml/time-and-frequency-division/popular-links/daylight-saving-time-dst)核常规时段，2026 年 3 月 6 日与 9 日的上海结束边界分别在次日 05:00 与 04:00，10 月 30 日与 11 月 2 日相反。时区、降级与半日市对照属离线验证。早期真实报价最早 11 月 17 日，未含夏令时。另在美国常规时段结束后，上海 05:05 的 `usAAPL`、05:20 的 `usINX` 和 06:45 的 `usAAPL` 各尝试一次后因传输错误停止，未收到 HTTP 状态或报价。

## 如何读表

以 `path` 一对一联查两份 CSV，覆盖 [161 条产品路径](m2-server.md)。先查用途和程序是否允许，之后才看价格和样本。相关任务按 `related_demand` 对应 `m2-data.csv` 的 `id`。例如 H01 先定位 `mt-history` 与 `tf-history`，H03 另查 `minute-file` 的窗口和覆盖缺口。

| 字段 | 证据和用法 |
| --- | --- |
| `m2-access.csv` | 逐行记录 `review_date`、产品、访问方式、市场、个人服务器等用途、`baseline_implementation`、`baseline_validation`、原审依据及恢复条件。准入判断不自动修改[实际开关](admission.md) |
| `declared_coverage`、`declared_timing` | 按对应行 `evidence` 所引[免注册](m2-free.md)、[注册与付费](m2-accounts.md)或[原有审查](access.md)记录厂商声明和未核范围。时效为说明中的时间或频率，起点不保证没有缺报 |
| `comparison_rule` | 对照时必须匹配或分开的字段。能查到资料并不代表能在其他场景取数 |
| `observations` | 本轮实取、访问限制、旧样本、仅合成或未测，`#` 后是本页证据锚点，多项用竖线分隔。未测表示该产品路径没有本表可引用的实取对照，不代表无数据或 SDK 禁用。除明确列出的观测，响应时间、真实覆盖、跨源一致性均未知 |

<a id="paired"></a>
## 本轮实取的沪深原价日线

本机个人非商业研究，两条路径各自显式选择并匿名直连，限已核实的沪深人民币 A 股。依据 [MoneyTree 接口](https://money-tree.eyunzhu.com/api)、[TickFlow 说明](https://docs.tickflow.org/zh-Hans/faq)与[两条用途记录](m2-free.md#market)。使用公开 [v0.1.0（7a1dfebe0389）](https://github.com/SisyphusSQ/guanchao-go/tree/7a1dfebe0389d1f6e607c4869a4620f4dc11cbd8) 的独立 Go 1.25.0 工程，darwin/arm64，`GOWORK=off`、`CGO_ENABLED=0`，无 `replace`。这是 **Local 真实在线样本**，仅作版本起点对照。未覆盖新适配器、Linux 后台、盘中和异常实测，不能抵扣 H01 的 M2 L4 验收。

| 项目 | MoneyTree · `mt-history` | TickFlow · `tf-history` |
| --- | --- | --- |
| 版本与访问 | `moneytree-v1.origin`，每股签发一次，下载一个单股原价历史表，再按日期筛选 | `tickflow-v1.none`，每股调用一次批量 K 线接口，指定 `1d` 和 `adjust=none` |
| 时点与时效 | CSV 交易日，按日归档，未核实际发布时间 | 上海零点为日期标签，日线盘后更新，未核实际发布时间 |
| 源单位 | 四价人民币元/股，量为手，额为千元 | 四价人民币元/股，量为手，额为元 |
| 成交口径 | 量额不含盘后。未公开逐行上游 | 2024 年起沪深日线含开收盘集合、连续竞价和大宗，不含盘后固定价格交易。提示部分零股可能舍弃 |

**应报集合**取 [600519.SH 与 000001.SZ 的身份、场所及日历依据](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/stock-bars.md#公开快照的分钟核对)。每股 2024 年 1 月 2–5、8–12、15–19、22–26、29–31 日共 22 个交易日。独立列明日期后才查询。下表时间均为 2026-12-30 上海时间。取得时刻为返回记录的 `Meta.Collected`，耗时为单次 `QueryDaily` 从发起至返回的单调时钟毫秒数，含网络、下载、解码与核对。

| 产品 | 标的 | 发起 | 取得 | 耗时（毫秒） | 唯一行 / 应报 | 缺日 / 重复 / 冲突 / 失败 |
| --- | --- | --- | --- | ---: | ---: | --- |
| MoneyTree | 600519.SH | 22:29:13.793 | 22:29:18.600 | 4815 | 22/22 | 0 / 0 / 0 / 0 |
| TickFlow | 600519.SH | 22:29:18.609 | 22:29:23.101 | 4493 | 22/22 | 0 / 0 / 0 / 0 |
| MoneyTree | 000001.SZ | 22:29:23.104 | 22:29:25.826 | 2748 | 22/22 | 0 / 0 / 0 / 0 |
| TickFlow | 000001.SZ | 22:29:25.853 | 22:29:29.813 | 3960 | 22/22 | 0 / 0 / 0 / 0 |

6 次 HTTP GET 均为 200。四次查询均为 `complete`，88 条均为 `provisional`。样本量和请求内容不足以比较服务可用率或速度。历史记录没有盘中报价时刻，无法用查询耗时估计从成交到发布的延迟。

| 标的 | 四价相等 | 金额相等 | 股数相等 | 股数差范围 | 正 / 负天数 | 股数差累计 | 六项全等 |
| --- | ---: | ---: | ---: | --- | ---: | ---: | ---: |
| 600519.SH | 88/88 | 22/22 | 0/22 | −45 至 +44 | 12 / 10 | +35 | 0/22 |
| 000001.SZ | 88/88 | 22/22 | 0/22 | −42 至 +47 | 13 / 9 | +161 | 0/22 |

**差值统一为 MoneyTree 减 TickFlow。** 两只股票合计 264 个配对字段，220 项精确相等，44 项股数有差。差异正负都有，不能归结为固定方向的舍尾。缺少足以逐日解释两家统计范围、底层上游及尾数处理的证据。没有改倍率、取整或混合来源。

### 复核方法

1. 先核本人权限、共用出口的[限额](m2-free.md#market)及上列身份。参照 [MoneyTree](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/examples/publicdaily/main.go) 与 [TickFlow](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/tickflow.md) 分别构造客户端，传入 `ConfirmedCNY` 和单跳 HTTPS 传输。此次未使用代理、连接复用、重试或缓存回放。
2. 对每股、每个已选来源串行调用 `stock.QueryDaily`，每次上下文 45 秒。`Selection` 使用各自的 `Source`、`model.MethodOnline` 与 `admission.PersonalResearch`。`DailyRequest.Dates` 为 2024-01-02 至 2024-01-31 闭区间，`Expected` 为上列日期。记录实际取得的每一版。拒权、额度或范围受限即停止对应请求，不能自动换源。
3. 检查 `ExpectedChecked`、完整状态、缺日、重复、冲突和失败，核相同完整证券身份、日期、币种、价格基础、成交范围以及两端版本。只比较双方均可用且唯一的行，另报未配对原因。若不是同一统计对象，保留双方结果和差异说明，不计算数值差。
4. 将每项 `Conversion.Source.Number.String()` 独立解析为 `math/big.Rat`。两边手数乘 100 得股，MoneyTree 千元乘 1,000 得元，其他金额及四价保持原值。复核 `Normalized` 的单位、币种和数值，本次 528/528 相符。此处核的是 SDK 所保留源字段的换算，不证明原始字节解析或上游生产正确。随后按日精确相减，统计零差、正负、极值和累计，无容差。只公开汇总，不存响应、签名或请求明细。

## 旧样本能回答什么

以下取 [v0.1.0 任务表](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/capabilities/tasks.csv)与同版分领域记录，原开发版本列在各段。证据提交日、样本所属日和实际采集日分开。未记取得时刻的原件不补时刻。各项限原许可内个人单件或离线核对，本轮未再次请求。

<a id="intersection"></a>
### 按日截面与单日文件

[ad1cada 对账记录](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/reconciliation.md)，2026-12-30，独立 Go 1.23.0，CGO 关闭。`mt-day` 的 `moneytree-v1.date` 查 000001.SZ 在 2024-01-02、03 两片，原报与独立换算共 12/12 相符。未核因子。

沪市 2023-06-01 日终另以 `ciis-sample` 的 `sh1-day-xlsx-15-20230601` 单日文件核对。工作簿 1,474 行中 904 只主板 A 股与按日线上对应代码段 1,682 行配对，线上另外 778 行不参与。量额统一到股、元，文件盘后专列不累加。904 只均有唯一行，640 只六项全等，264 只有价格表示差。5,424 项中 4,981 项精确相等、443 项可按该版 XLSX 的 binary64 与三位小数规则重现。没有未解释实差。这项例外不适用于 CSV、股数或金额。双方均为临时值，仅证明该交集，不能证明上游相互独立。

<a id="period"></a>
### 同源周期与跨源分钟

- [ad1cada 的 TickFlow 周月核对](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/tickflow.md)及[补充月份](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/stock-bars.md)，2026-12-30。000001.SZ 的 2024 年 1、2 月分别有 22、15 个日线输入，沪市 600000 与深市 000001 的首周各 4 日。原生周期对照同源日线合成，每组四价与量额 6/6 相等。另查深圳 1 月 1–28 日，四条原生周线已得，两次日线请求在响应前中断，整组未配对。
- [e48bde3 的分钟快照](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/stock-bars.md#公开快照的分钟核对)，2026-12-30。`minute-file` 固定 `ba589a11534825044fe5a6b84838f50ba8d8d188`。上表沪深两股相同日期各 5,280/5,280 根常规分钟，北市 920002 在 2025 年 7 月仅 4,701/5,520，缺三整天和另 99 根，原因未定。三个样本另有 63 条 09:30 观察，交易范围不明确。仅一分钟为原生，其他档为逐窗合成。
- 沪深各将 09:30 单列纳入观察后，与 MoneyTree 日量各 22/22 相等，与 TickFlow 各 0/22 相等。分钟额合计减任一家日额，沪市 −16 至 +30 元，深市 −1.50 至 +8.25 元。四价按分显示相符不能代替原精度比较。没有一天六项全等。未将 09:30 认作集合竞价，也未把缺失分钟作零。

<a id="detail"></a>
### 历史分笔教材

[a0b4771 教材核对](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/stock-intraday.md#dolphindb-教学样本核查)，2026-12-30 上海时间 16:07–16:08，Go 1.25.0，CGO 关闭。`ddb-file` 仅分段读 `2013.zip` 中 2013-01-04 的 000001.SZ 和 600519.SH。分别 3,434 和 3,569 行，每行 28 列独立解码相符，深市同秒多出 45 行保留。教材按手和人民币元记录，源序号、合并粒度及全天应有行数未知。更早探针按假设换算时深市量偏低、额偏高，不能确认同范围，故不算差值、不作逐笔质量结论。

<a id="pcf"></a>
### 申赎清单按原件去重

[43cf8b8 逐份记录](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/pcf.md)于 2026-12-30 收录。仅计有独立逐行核对的清单，同基金、同业务日、同内容按一件统计。下列业务日不代表文件下载日。

| 范围 | 样本与取得方式 | 件 / 行 |
| --- | --- | ---: |
| `sse-pcf` | 2026-12-30 四份自备交易所 XML，536 行。另直读 551500、511180，共 335 行 | 6 / 871 |
| `szse-pcf` | 159649（2026-12-25）、159949（12-29）与华安相同日期的 XML 摘要分别相同，共 76 行，仅计在深市。另直读 159919（12-30），301 行 | 3 / 377 |
| 管理人独有 XML | 华安 588470（2026-12-18），自备 `ETFDefinition` 源文件 | 1 / 50 |
| `ef-pcf` | 易方达 159901（2006-05-26）历史文本，直读和离线核对同件。84 行禁止、10 行允许、6 行必须替代 | 1 / 100 |

十份 XML 共 1,298 行。加一份文本共 1,398 行。[U07](../pcf-history.md)复核了其中九份交易所 XML 与一份文本，合计 1,348 行，差额为管理人独有的 50 行。两处统计不能相加。交易所直读的三份 XML 于 Go 1.23.0、CGO 关闭下逐件核对共 636 行。另一次直读 159919（2024-08-23）未做独立解码，不计。替代标志须按当期规则、挂牌市场和证券类型解释，不能据此推定持仓、净值历史、发布日期精度或 `manager` 项下的其他数据已验。

<a id="calendar"></a>
### 日期和统计文件

- [2789913 深市日历](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/szse.md)，2026-12-29 本机断网核 `szse-calendar`。2024 年 1 月用深证会〔2023〕409 号与交易日数核出 22 日，2026 年 4–6 月用深证会〔2025〕481 号与独立日数核出 60 日。只读通知时，5 月仅明示 7 天，另 24 天不能当作休市。沪市 `sse-calendar` 仅按[休市、交易规则与年鉴](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/reconciliation.md)交叉核 2023 年 242 个交易日及上文单日，未验证专用机器接口。
- [dbb7381 统计文件](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/macro.md#公开发布资料抽查)，证据提交于 2026-12-29，取得时间未记。`nbs-file` 用[国家统计局 2026 年 1 月发布资料](https://www.stats.gov.cn/sj/zxfbhjd/202601/t20260131_1962416.html)核制造业、三种企业规模和非制造业商务活动五项原始百分值。仅原页与自备文件映射核对，未验证 RSS、修订历史和其他月份。

<a id="blocked"></a>
## 未测和复核入口

[ad1cada 长桥扩展](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/longbridge.md)仅有合成响应，未确认账号、区域、量额规格及实测样本。还需按[注册产品条件](m2-accounts.md#longbridge)取得本人所需权益，不能进上述一致率。其他需权、待核和暂停路径分别按[逐行恢复条件](m2-access.csv)核凭据及额度、适用条款或原限制的解除证据。获得权限仍须核实际实现和环境。

对照新版本时按同一场所与时间范围重新记录服务说明、实际模块、环境、样本、原始单位、分母、到达时间、有效值及失败范围。区分已确认的完整空集、未覆盖、缺报、截断、无权和限流。定时任务还要核首次可见和修订时间，推送按频道验收重连与缺口。不得用查询速度代替行情新鲜度，或把本机样本算成个人服务器通过。

<a id="stock-list"></a>
## 沪深北股票目录与单券详情

2026-12-30 上海 22:51，在 Darwin arm64 用独立 Go 1.25.0 工程、`GOWORK=off`、`CGO_ENABLED=0` 解析 [67b53ed](https://github.com/SisyphusSQ/guanchao-go/tree/67b53ed33996488b77c8b3e036583c9c8dbd97f6)，无本地替换。按[目录用法](../stock-directory.md)分别匿名直连，作为本机 L3 证据。对照键为市场、场所、资产、代码，不用名称关联。

- MoneyTree 一次签发及一次文件下载得到 5903 行，观察日分别为 5 月 24 日（318）及 12 月 30 日（5585）。没有独立总数，结果为部分覆盖。
- TickFlow 三次场所请求符合各自声明的条数，沪 2471、深 3103、北 360，共 5934。未报状态和币种，3 条缺上市日。场所页不能证明原子截面。
- 两边都有的 5899 个身份中，名称差 361 项，其中按 MoneyTree 状态分为 314 项退市和 47 项上市。上市日期差 2 项。只有 MoneyTree 列出的 4 项为北市退市，只有 TickFlow 列出的沪 16 项、深 19 项。差异原因未核，不补写另一来源。
- TickFlow 另查四只。600000.XSHG、000001.XSHE、920000.BJSE 与其目录一致。832317.BJSE 在另一份目录标为退市，本次详情返回空数组，标记未覆盖。

后续本人后台的对照另见 `mt-list` 和 `tf-list`。仍须核独立市场分母，股票实证不延伸到其他证券类别。

<a id="rss-check"></a>
<a id="bea-reports"></a>
## 同一时刻公布的美国经济指标

来源 U.S. Bureau of Economic Analysis。开发提交 [bfa9c6e5c28f](https://github.com/SisyphusSQ/guanchao-go/tree/bfa9c6e5c28fc4bf6f23263170752667bbcf8aa9) 的独立工程用 `macro.NewCalendar` 和 `macro.Vintages` 核对正式公告和原报。计划通知只精确到纽约日期，各次按通知日前、当日和次日分开查。原报明确到美东 08:30，按前一纳秒和正点核对版本是否可见。GDP 取当季实际环比折年率，DPI 取原表实际可支配个人收入的月度环比。季度和全年不能互代。

| 提前公告 | 预计与实发上海时刻 | 正式发布及统计期 | 当版数值 |
| --- | --- | --- | --- |
| [11月24日](https://www.bea.gov/news/blog/2025-11-24/economic-release-schedule-updates-0) | 2025-12-23 21:30 | [25-48](https://www.bea.gov/news/2025/gross-domestic-product-3rd-quarter-2025-initial-estimate-and-corporate-profits) · 2025 年第三季度 GDP | 4.3% |
| [12月10日](https://www.bea.gov/news/blog/2025-12-10/economic-release-schedule-updates) | 2026-01-22 21:30 | [26-04](https://www.bea.gov/news/2026/gross-domestic-product-3rd-quarter-2025-updated-estimate-gdp-industry-and-corporate) · 同一季度的更新 | 4.4% |
| [1月7日](https://www.bea.gov/news/blog/2026-01-07/economic-release-schedule-updates-gdp-personal-income-and-outlays) | 2026-02-20 21:30 | [26-11](https://www.bea.gov/news/2026/gdp-advance-estimate-4th-quarter-and-year-2025) · 2025 年第四季度 GDP ｜ [26-12](https://www.bea.gov/news/2026/personal-income-and-outlays-december-2025) · 2025 年 12 月 DPI | 1.4% 与 0.0% |
| [1月15日](https://www.bea.gov/news/blog/2026-01-15/economic-release-schedule-updates-gdp-personal-income-and-outlays) | 2026-03-13 20:30 | [26-15](https://www.bea.gov/news/2026/gdp-second-estimate-4th-quarter-and-year-2025) · 第四季度 GDP 第二次估计 ｜ [26-16](https://www.bea.gov/news/2026/personal-income-and-outlays-january-2026) · 2026 年 1 月 DPI | 均为 0.7% |

六个安排按报告标题、统计对象、期间、发布时刻及版本逐一对应，18 个通知日期边界和 12 个数值发布时点均符合。2 月 20 日公布的 0.0% 是原表显示值。3 月 13 日的两项时刻和数值都相同，只有 GDP 是对上版的修订。公告和公布值使用正式稿逐项离线回放。[07:25 的订阅](bea.md)来自 `bfa9c6e5c28f`，仅用于取得计划。按发布方、完整标题、期间及绝对时刻匹配六个不同 UID，不把当前日程倒填为历史通知。

## 发布日历与订阅探测

2026-12-30 上海，本机匿名核实[公开订阅条件](m2-free.md#public)。BLS 发布日历 iCal 在 22:41 单次 HTTP 403 即停，未试同站 RSS。待核准可行入口或使用者提供合法日历再核，该处不判断独立统计产品的可用性。

国家统计局数据发布 RSS 返回 500 个订阅条目。发布时刻存在上下午歧义，保留原报并只按可证日期使用，不能据此判断盘中首次可知时间。订阅窗口不保证全量历史或未来发布安排。接口探测与业务消费验收分开。后续实际业务对照按 `nbs-rss`、`nbs-indicators`、`nbs-credit` 及 `nbs-news` 分列。

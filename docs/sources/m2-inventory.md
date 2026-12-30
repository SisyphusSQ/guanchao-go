# 从 v0.1.0 查找 M2 的数据缺口

2026-12-30（上海） · TOO-938 · 盘点基线 [v0.1.0 / 7a1dfebe0389](https://github.com/SisyphusSQ/guanchao-go/tree/7a1dfebe0389d1f6e607c4869a4620f4dc11cbd8) · [逐项清单](m2-data.csv)

**需要数据时先看目标场景和证据。** 例如 H01 在旧版已有免费沪深日线、文件和自备行情。它仍缺北市及三地多日核对。Q04 提到了旧分钟档案，仅用来说明缺口，不能拿历史文件充当今天的分时。没有旧入口的 R02 必须另接原生推送协议。

[清单](m2-data.csv)的 `m2_*` 列另列本轮进度。本页其余内容固定开发起点，供升级对照。使用当前代码前另查[内置准入](admission.md)、[能力矩阵](../capabilities/matrix.md)和各路径的新证据。候选、许可、实现与验收分别判断。旧版受限用途仍然有效，本盘点不会启用任何产品。

## 逐产品查证

按 [免注册](m2-free.md)、[注册和付费](m2-accounts.md) 找入口，按 [用途表](m2-access.csv) 和 [服务器条件](m2-server.md) 决定能否调用。再核对 [质量与实测](m2-quality.md) 以及 [暂停和恢复](m2-recovery.md)。旧版盘点列保持原样，后续实测另带日期和代码版本。

## 如何回查

1. 在 [m2-data.csv](m2-data.csv) 按 `id` 或 `execution` 查询，或筛选 `scenario`。多值列用竖线分隔。场景对应 TOO-1040 的晨报、竞价、开盘、同屏、盘中、午休、收盘、盘后、晚间、历史、持仓和跨日。一个场景可涉及多条数据，时点按市场当地交易日与实际披露时间核实。
2. `m1_task` 是已发行任务或邻近入口的稳定 ID，`m1_version` 按相同次序记录该行的证据版本。两列为空表示没有相应专用入口。用每个 ID 回查 [v0.1.0 任务表](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/capabilities/tasks.csv) 的 `execution`、`api`、`scope`，分别读 `review`（指定用途）、`implementation`（实现）、`verification`（该范围核验）、`evidence`（版本化依据）。反查 [v0.1.0 参考入口](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/capabilities/references.csv) 的 `task` 和 `related`，按 `sources` 到[产品与条件](access.md)核对。新增产品不占旧表编号。
3. `m1_path` 是整行可利用的路径类型集合。内置指当时可按条件直连，文件指读取调用者有权提供的文件，自备指自己构造结构化输入或适配器，自定义指只能显式指定已授权的自有来源，受限指待核扩展，计算和契约只提供本地能力。缺失表示所需的专用能力仍缺，同行可以列出其他可复用部分。
4. `candidate` 是待调查产品或资料线索，可能仅覆盖某一字段或市场，也可能因许可或接口不符而停用。按 `gap` 检查差额，优先选择本人可在服务器使用的合适产品，再比较费用。拒权即停，不能把下一条线索当成自动备用。补齐适用条款、必要凭据、样本和目标平台后，按对应执行卡从独立模块复核。
5. 旧证据提交日期（上海）为 2026-12-29 的 `dbb7381`、`0748893`、`2789913`、`a1db803`、`c0ee289` 以及 2026-12-30 的 `ad1cada`、`43cf8b8`、`8615614`、`e48bde3`、`ba55e81`、`a0b4771`。这是证据所在版本的日期。实际取样时间、数据所属期间、标的、是否合成或沿用历史核验见[原版分领域记录](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/acceptance.md)及其逐行链接。没有记录实际取数时刻的项目保持未知。

## 目标与起点

逐项清单覆盖 B、Q、R、H、I、F、N、L、U、G 十个领域的 78 项。下表是 `required` 的**在线目标**，未列通过数。离线和计算另核真实原件与独立复算。R01 的接口可用受控协议核验，实际持续消费另按 R05 核验。

| 优先级 | 数据任务 | 最低核验 | 条数 |
| --- | --- | --- | ---: |
| P0 | Q01–10、R01–05、F02–04、F11、N01–04 | L5 个人服务器持续消费、时效、完整性及故障恢复 | 23 |
| P0 | B01–06、H01–07、I01–07、其余财务、N05–07 | L4 多标的或序列、多日、异常和覆盖边界 | 30 |
| P1 | L01–07、U01–07、G01–07 | 各执行卡要求 L4 | 21 |
| P1 | N08–11 | L3 真实在线及业务边界 | 4 |

旧版 147 个条目里，143 个仅在各自声明的范围通过。3 个未验、1 个归档。按用途审查的 317 条[原版准入记录](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/sources/admission.md)中，16 条在线、6 条文件和 6 条计算有条件准入，161 条待核、128 条暂停。一个产品的不同市场可对应多条记录，不能将条数当产品数，也不能把既有手动核验算成 Linux 非交互消费。

| 旧路径 | 获准范围及实际记录 | 尚缺与恢复入口 |
| --- | --- | --- |
| [MoneyTree](access.md#moneytree)、[TickFlow](access.md#tickflow) | 显式个人非商业研究，免费沪深原价日线。后者另有 2024 年起已结束的周月线 | [日线](daily.md)与[周期](../stock-bars.md)逐项核历史窗口、场所及单位。补北市和个人服务器条件 |
| [CIIS](access.md#sh1)、[休市材料](../szse.md)、[统计局](access.md#s19) | 本人获权文件。沪市主板单日 SH1、深市指定月份通知和月日数、本局 PMI 文件各自核验 | 核文件版本、字段和完整范围，来源直连需独立评估 |
| [分钟快照](access.md#ashareminute)、[明细教材](access.md#ddbsample) | 本人主动选择的单股研究资料。沪深北各一份历史分钟、沪深 2013-01-04 两份明细 | 补实时或跨日产品、独立汇总及原生周期证明，不遍历档案 |
| [申赎清单](../pcf.md) | 沪深交易所及易方达 159901 单份公告。共 11 件、1,398 行，含四类替代 | 沪市当前、深市按日、管理人指定链接，需另核批次、历史版本及留存 |
| [附件](../content.md) | 由使用者指定并逐件确认，旧在线测试仅为 W3C 公开测试 PDF | 依次查目录、正文、附件和下载授权。不能沿用测试件资格 |
| [长桥](../longbridge.md)、[通达信文件](../tdx.md) | 前者缺实际地区及账户权益、量额和配对样本，后者缺外部读档条件及合法原件。均待核 | 补对应材料、日期与单位，重新作准入及实样核验 |
| [旧行情命令](access.md#s02) | `legacy.mootdx` 已归档，协议限制及命令失效均有记录 | 保持停用。技术恢复也需另核工具和数据授权 |

## 差异需要原样保留

- [未复权日线与周月](../stock-bars.md#不同来源的量额差异)中，000001.SZ 的 2024 年 1 月 22 个交易日四价和金额一致，MoneyTree 减 TickFlow 累计多 161 股。没有固定取整依据。台股教材周、月量额差异也没有确切原因。
- [沪深北分钟](../stock-bars.md#公开快照的分钟核对)有 15,261 根常规记录，另列 63 条 09:30 观察。920002.BJ 在 2025 年 7 月有 819 个常规分钟缺口。三市场均有量额不落在对应价格区间的记录。按正式停复牌与同窗独立来源重查，禁止直接补线。
- [沪深分笔](../stock-intraday.md#dolphindb-教学样本核查)有 7,003 行，粒度和完整性未知。深圳样本相对暂定日线成交量较低、金额较高，缺少同范围独立证明。保留同秒多条，不反推合并笔数。
- [同日双源](../reconciliation.md)覆盖 2023-06-01 沪市主板 904 只股票，另有部分分析来自同份输入复算。前者不能证明上游血缘独立，后者不能计为第二个来源。

## 旧入口去向

数据清单关联 107 个旧 ID。其余 40 个按下表查找。工程和迁移规则同时适用于多项数据。D01–06 负责来源选择与核对，E01–08 负责平台与工程验收，V01–07 负责综合出口，均不计作新增数据产品。

| 用途 | 旧任务 ID | 本次处理 |
| --- | --- | --- |
| 客户端 | `client.select`、`provider.custom`、`client.auth`、`client.cancel`、`client.compare`、`client.contract` | C01–04、C06–07。独立自定义接入、认证、配额、分页和显式切换。分页入口另见 Q02 |
| 公共模型 | `identity.asset`、`time.business`、`time.known`、`units.value`、`units.quantity`、`result.coverage` | C05、C07。保留身份、时间精度、原始单位和范围 |
| 运行 | `sdk.install`、`sdk.platform`、`file.read` | E01–02、V03。旧 Linux 交叉编译不能证明原生运行 |
| 精简 | `option.model`、`future.roll`、`indicator.cyq`、`limit.next`、`research.nl` | 分别由 S01–05 精简。最后一项旧服务未获实测，不续列为待接入目标。S06 另清理 N11 旧预测中的自算均值，保留来源预测与共识 |
| 保留边界 | `option.chain`、`option.quotes`、`option.daily`、`option.greeks`、`indicator.trend`、`indicator.momentum`、`indicator.volatility`、`indicator.volume` | S01、S03、S06 核对原报与基础指标，不能因精简删除 |
| 其他旧版入口 | `bond.spread`、`bond.terms`、`convertible.terms`、`convertible.quote`、`convertible.premium`、`content.transcript`、`news.program`、`fund.rank`、`future.members`、`signal.heat`、`signal.theme` | V01–02 核对兼容与范围，没有独立新增的在线产品承诺 |
| 历史 | `legacy.mootdx` | 沿用归档说明 |

# 内置来源的准入与暂停

完整范围见[当前版本的准入和环境](../capabilities/m2-admission.md)。早期快照和下列典型路径可用于升级对照。按[逐项明细](../capabilities/m2-admission.csv)查产品、证据、日期和修订号。

`admission` 负责联网或读文件之前的离线判断。以下版本号按原登记口径列举。清单原有条目沿用 `2026-12-29.2`，MoneyTree 与 SH1 版本为 `2026-12-30.1`，TickFlow 为 `2026-12-30.2`，沪深 ETF 申赎文件为 `2026-12-30.3`，[用户直连](access.md#用户直连准入)为 `2026-12-30.4`，腾讯、东财与新浪分笔及相关分钟路径的复核为 `2026-12-30.5`，易方达历史清单为 `2026-12-30.6`，DolphinDB 教学明细为 `2026-12-30.7`，对应 [来源审查](access.md) 与 [日线选型](daily.md)，随源码生效，不发起请求，也不更改用户账户。

## 当前范围

[参考入口表](../capabilities/references.csv) 的一项入口可以涉及多个来源、场所和访问方式。[精简基线](https://github.com/SisyphusSQ/guanchao-go/tree/b87b99471b941fedd739c640a55051c3d1c1a908)展开后共 310 条，25 条有条件准入、157 条待核、128 条暂停。新路径按 [当前声明](../../admission/builtin.go) 逐项核对。可用 `admission.Builtin().Entries()` 列出实际版本的路径、状态、用途、审查日期和证据。[问财](access.md#s05)的历史路径已移除，来源标识 `s05` 仍保留，外部适配器不得占用。[腾讯分笔](access.md#s01)补核网站服务条款后由待核改为暂停。每条获准在线路径都要求使用者主动选择并确认个人非商业研究用途。清单只控制能否进入下一步，不安装客户端，也不宣称覆盖全部市场或时段。实现及实测范围另查[能力矩阵](../capabilities/matrix.md)。

| 来源与场所 | 能力及粒度 | 准入条件 | 限制 |
| --- | --- | --- | --- |
| [AShareAPI](../reported-quote.md#ashareapi) · XSHG、XSHE | `stock.reported_quote` · snapshot | Online，PersonalResearch | 个人设备按匿名脚本额度查单只沪深 A 股。仅日期级延迟参照，不展示或转发。 |
| [TickFlow](../reported-quote.md#tickflow) · XSHG、XSHE、BJSE | `stock.reported_quote` · snapshot | Online，PersonalResearch | 本人有权访问的 REST 单票报价。账号与市场权限单独核实，量额单位无依据时不换算。 |
| [TickFlow](../reported-batches.md#tickflow) · 仅限已核实的沪深北股票 | `stock.reported_batch` · snapshot | Online，PersonalResearch | 本人账号 REST 按代码请求，单批至多五只。无全市场标的池权益。 |
| [TickFlow](../reported-snapshot.md#tickflow) · 沪深北 A 股 | `stock.reported_market` · snapshot | Online，PersonalResearch | 持有整池 REST 查询权限的本人账号读取 CN_Equity_A。未实测整池名单和时效。 |
| [QuantSonar](quantsonar.md#quantsonar) · XSHG、XSHE、BJSE | `equity.dividends` · event | Online，PersonalResearch | 本人已获分红产品及使用环境权益，逐只人民币 A 股查询。仅受控协议，实际账号待验。 |
| [QuantSonar](quantsonar.md#quantsonar) · XSHG、XSHE、BJSE | `finance.disclosure_dates` · event | Online，PersonalResearch | 本人已获财报披露日历产品及使用环境权益，逐只A 股查询。仅受控协议，实际账号待验。 |
| [MoneyTree](../adjustments.md#moneytree) · XSHG、XSHE、BJSE | `stock.factor_snapshot` · day | Online，PersonalResearch | 本机或本人服务器按匿名额度查单股当前因子文件，按日期核对。北市限 2025-10-09 起已核实的 920 代码。仅非商业学习研究，不扫库、不转发。 |
| [MoneyTree](../daily-batch.md#moneytree) · XSHG、XSHE、BJSE | `stock.daily` · day | Online，PersonalResearch | 本机及本人服务器可按匿名额度取获权的人民币 A 股原价日线，北市默认限 2025-10-09 起有效的 920 代码，[历史入口](../historical-daily.md#moneytree)另按逐券核实的适用日期取个股文件或指定日期截面。仅个人非商业研究，禁止转发。 |
| [TickFlow](../daily-batch.md#tickflow) · XSHG、XSHE | `stock.daily` · day，`stock.bars` · week / month | Online，PersonalResearch | 本人有权非商业研究的人民币 A 股，2024 年起已结束的原价日线和[完整自然周月线](../stock-periods.md#tickflow)可在本机及本人服务器查询。禁止对外提供行情。 |
| [TickFlow 港美日线](overseas.md#tickflow) · XHKG、XNAS、XNYS | `overseas.reported_close` · day | Online，PersonalResearch | 版本 2026-12-31.142，本人设备或个人服务器按共享 IP 额度查已结束常规时段的日线原价。限自行核实场所和币种的港元、美元普通股。仅非商业研究，不转发。 |
| [TickFlow 北市](../beijing-bars.md#tickflow) · BJSE | `stock.reported_bars` · day / week / month，另有须提供量额依据的 `stock.daily` · day 和 `stock.bars` · week / month | Online，PersonalResearch | 仅 2025-10-09 起逐券核实的北市 920 人民币 A 股。本人非商业研究可在本机或本人服务器查询已结束的日线和完整自然周月线。禁止转发。 |
| [ashareminute](access.md#ashareminute) · XSHG、XSHE、BJSE | `stock.bars` · 1m | Online，PersonalResearch | 固定公开历史快照，按已核版本和文件摘要下载单只股票，在本机核对。仅限本人有权研究的未复权输入，不开放实时行情或全库访问。 |
| [ddbsample](access.md#ddbsample) · XSHG、XSHE | `stock.trade_details` · trade_detail | Online，PersonalResearch | 本人确认非商业学习权限后读取公开教材中 2013-01-04 的一只 A 股，保留原始字段与缺失标记。无逐笔、独立对账或全量声明。 |
| [沪深北股票目录](../stock-directory.md) · MoneyTree、TickFlow | `security.stock_list`、TickFlow 的 `security.stock_detail` · snapshot | Online，PersonalResearch | 版本 2026-12-30.8，匿名研究入口，按共享出口限额，不能视为历史截面。 |
| [香港证监会繁体通函](sfc.md#sfc) · HK | `news.regulatory_circulars` · event | Online，PersonalResearch | 版本 2026-12-31.130，确认条款后限本人私人阅览当期索引，复制本保留版权通知，无正文、转发或商业使用。 |
| [中国国家主要数据页](nsdp.md#nbs-nsdp) | `macro.nsdp` · snapshot | Online，PersonalResearch | 版本 2026-12-31.136，本人低频取主表最近两期指定指标，不读外链、数据库或转载。 |
| [国家统计局发布索引](nbs-rss.md) | `macro.releases` · event | Online，PersonalResearch | 版本 2026-12-30.9，仅订阅当前四类发布索引，无全文存档。 |
| [TickFlow 逐证券推送](../tickflow-push.md) · XSHG、XSHE、BJSE | `subscription.quotes`、`subscription.depth` · event | Online，PersonalResearch | 版本 2026-12-30.12，仅本人已有按市场授权的推送，盘口另需深度授权，不自动开通。 |
| [SH1 Day](access.md#sh1) · XSHG | `stock.daily` · day | File，PersonalResearch | 合法自备的沪市主板 A 股日终文件，本人非商业学习研究，不自动下载。 |
| [SH2 成交](../sh2.md#sh2) · XSHG | `stock.trade_details` · trade_detail，`stock.ticks` · tick | File，PersonalResearch | 本机核对获权的沪市人民币 A 股成交表，限单日单通道。单位未证仅原列，盘后与竞价分开。无自动下载或再分发。 |
| [s14 上交所](access.md#s14) · XSHG | `calendar.sessions` · day | File，PersonalCalendar | 本人依法手动取得的普通休市通知，非商业自用，无额外限制。不能推定已覆盖整月。 |
| [s15 深交所](access.md#s15) · XSHE | `calendar.sessions` · day | File，PersonalCalendar | 同样条件下的普通交易日历、休市安排，或用[正式通知和独立日数](../szse.md)复核已结束月份的交易日。不能自动下载、提取行情或分发原件。 |
| [TickFlow 免费标的](../fund-reference.md#tickflow) · XSHG、XSHE | `etf.reported_listing` · snapshot | Online，PersonalResearch | 本人设备或个人服务器按 IP 共享免费额度，查询单场所 ETF 目录或单券标识。仅限个人非商业研究，不转发原始资料，产品和份额另核。 |
| [s14 上交所](access.md#s14) · XSHG、[s15 深交所](access.md#s15) · XSHE | `etf.basket` · day | File，PersonalResearch | 手动取得的[交易所公告 XML](../pcf.md#免注册核对交易所公告)，仅限本人有权进行的非商业研究。不下载、转发或开通 ETF 份额统计。 |
| [s14 上交所](access.md#s14) · XSHG、[s15 深交所](access.md#s15) · XSHE | `etf.basket` · day | Online，PersonalResearch | 本人按代码和业务日取单份公开申赎公告 XML。沪市只取当前文件，深市按日取件，拒绝日期不匹配。文件与在线可分别暂停。 |
| [efunds100](access.md#efunds100) · XSHE | `etf.basket` · day | Online，PersonalResearch | 限本人选定的易方达深证 100 场内申赎档案，校验管理人公开文本链接、产品和日期，不遍历历史。 |
| [s19 统计局](access.md#s19) · CN | `macro.pmi` · month | File，PublishedStatistics | 按栏目规则取得本局发布文件，在本地分析并保留来源与指标解释。第三方序列和数据库调用单独审查。 |
| [local](#local) · XSHG、XSHE、BJSE | `indicator.trend` · day | Compute，OwnInputs | 只使用自有且有权计算的股票日线输入。 |

[ChinaData](chinadata.md#chinadata) 的 M1 同比首次匿名请求收到 403，同一服务其余四项未发。五条在线路径均为 `Candidate`、`Suspended`。只可从本人已获权的内存资料读取，网络访问条件须重新核实。

[Longbridge](access.md#longbridge) 与通达信为可选扩展。长桥仅为获权沪深 A 股未复权日线的开发候选。其 `stock.daily` 在线路径仍待核用户权益、量额单位和配对样本。持有令牌不改变该状态。[通达信盘后包](access.md#s23) 的 `file.tdx` 及相应日线文件路径待核外部读档权，自动取得路径暂停。[历史行情命令](access.md#s02) 保持暂停。其余限制按路径查 `Catalog.Entries()` 返回的 `Reason` 和 `Evidence`。未登记的组合一律拒绝。

<a id="local"></a>
### 本地计算依据

[趋势指标](../capabilities/tasks.csv) 只涉及本地数值操作。用户自行提供并确认有权处理输入，计算不附带数据获取、保存或转发授权。北向历史记录涉及原始发布来源，仍需核对日期与使用依据，不能仅凭存放在本地就通过。

## 调用约定

`admission.Builtin()` 返回只读快照，零值 `Catalog` 全拒。按 `Path` 逐字段精确匹配。来源沿用审查锚点，能力沿用任务 ID，市场、交易场所与资产类别使用 [model](../../model/instrument.go)。场所级日历没有单一资产，宏观统计没有证券场所或资产，留空只匹配相同空值。粒度与方式分别指定，不能将月度换为日度或将文件换为直连。主用、备用、候选是清单角色，不触发自动选择。

下例使用 `github.com/SisyphusSQ/guanchao-go/v2/admission` 和 `github.com/SisyphusSQ/guanchao-go/v2/model`。完整可执行示例见 [ExampleCatalog_Check](../../admission/admission_test.go)。

```go
policy := admission.Builtin()
path := admission.Path{
    Source: "s15", Market: model.MarketCN, Venue: model.VenueXSHE,
    Capability: "calendar.sessions", Granularity: "day", Mode: admission.File,
}
// 仅在调用方确认文件来源和个人非商业用途后传入 PersonalCalendar。
entry, err := policy.Check(path, admission.PersonalCalendar)
if err != nil {
    return err
}
// 此时仍须检查适配器是否支持具体文件格式和目标月份。
fmt.Println(entry.Revision, entry.Evidence)
```

- `Use` 表达调用方已核对的用途。它不核验法律权属、账号权益或原始材料。不能直接把 `RequiredUse` 当成用户已确认的事实。
- 以 `Check` 返回的 `err == nil` 判断通过。错误可以用 `errors.Is` 区分。未注册或范围不符返回 `ErrUnregistered`，待核或证据不足返回 `ErrPending`，暂停与撤销返回 `ErrSuspended` 和 `ErrRevoked`，未确认相应用途返回 `ErrConditions`。登记过的路径同时返回声明供定位原因。
- 接入 Client 时，应从内置注册项和真实请求参数构造键，先核使用条件和适配器能力，再交给读取或传输层。每个新路径独立检查，拒权时不能改走备用源。用户自定义 Provider 的权限由调用者管理，须与内置注册项分开，不能靠同名注册、修改声明副本或自报支持提升内置权限。

## 关闭与恢复

1. 若现场需要暂停已准入路径，调用 `next, err := policy.Disable(path, "local-2", "文件条款变化待核")`。仅在成功时使用新快照。旧快照及已发出的请求不受影响。记录新版本、脱敏原因和原有依据。停用本地副本不会修改其他实例。
2. 若依据到期、撤回或改变，维护者按 [复核规则](access.md#开关复核与公开材料) 在 [准入声明](../../admission/builtin.go) 与 [限制清单](../../admission/restrictions.go) 间调整对应路径。保留原结论和变更原因，逐路径填新版本、核对日期、证据及用途。将取消批准的路径设为 Revoked 或移除。移除后只能得到未登记错误。
3. 恢复时先核对发布客户端和用户调用的独立依据，再核市场、文件版本或账号、使用范围和资料留存。获准后以新清单重新检查并沿用其他仍生效的本地暂停。更新 [来源表](access.md)、能力矩阵和本文，不提供任意开启内置访问的配置。
4. 本地运行 `GOWORK=off CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none go test -v ./admission`。检查参考来源映射、证据定位、跨市场拒绝和合成请求计数。合成清单的暂停、移除、撤销与恢复仅验证这层逻辑。真实客户端、文件与联网验收由对应执行卡单独完成。

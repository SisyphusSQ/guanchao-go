# 沪深北停复牌历史与公告核对

[停复牌查询](halts.md)可以合并场所日历、上市状态和正式记录。新增 [猫爪日内文件读取](../meoz/suspend.go)仅提供交叉核对线索。没有已获准的全市场停复牌自动查询，不能据此判断任何时间都可交易。

## 使用顺序

若已核实单券在目标交易日的唯一身份，并且本人有权在个人服务器使用该产品，可选择[日内库单日原报](sources/meoz-stocks.md#suspend)替代第 1 步的离线读取。使用 `ReportedSuspension.Suspension` 取得同样四列，`ID` 来自查询。仍需按下述步骤核对当时可见的正式记录与适用场次。

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/suspensions`。[示例](../examples/suspensions/main.go)使用合成文件和一份单独核实的公告，展示有交易状态却没有行情的情况。既有 `security.NewHalts` 和 `HaltEndpoint` 调用无需迁移。

1. 用本地已获权的文件调用 `meoz.ReadSuspensions(reader, meoz.Page{HTTPStatus: status, Collected: collected})`。保留 `Symbol` 六位原码、上海时区交易日 `Day`、`Type` 和 `Timing`。来源为 `meoz.suspend`，方法为 `model.MethodFile`，采集时间由实际取得该文件的调用方提供。每一行单独保留，同日可以出现多次事件。
2. 按交易日和截止时刻在[当期证券名录](directory.md)用 `Directory.Resolve` 核实市场、场所、股票和稳定键。裸码只在完整、唯一的适用范围内才可关联。缺页、重码或证券身份不明时停在原始记录，不能按前缀或现行代码反推。
3. 另从有权使用的历史公告核实原因、起止和精度，按 [Period 版本](halts.md#事件和版本)提供 `HaltTimeline`。每次修订保留首次公布、最新披露及参考号，个人已知范围还需限制在截止时刻实际可用的版本内。将 `Expected` 与 `Actual` 分开。时段终点、类型 R 或日线恢复上报均不能单独证明某个精确时刻已经复牌。日级实际复牌须有该日或以后披露的确认版本，按场所时区比较。若把预计复牌日提前写入初版的 `Actual.Day`，即使事后重放也会冲突。若多份来源仅在事后组成，使用组合资料可确认的知悉时刻，不能倒填为公告发布时间。
4. 按[所属场所及临时调整](cn-calendar.md)准备日历，分别用日期范围和单日时刻查 `Halts.Lookup`。休市先于个股判断。已确认复牌后再发生临停，日摘要为 `IntradayHalt`。精确复牌时刻落入另一个停牌区间时，日摘要现返回 `TradingUnknown`、`security.ErrHistoryConflict` 和原始事件。点查只解释所问时刻。行情缺报单列在 `Reports`。

## 原始响应与使用限制

2026-12-30（上海）核对以下产品，未获取凭据或发送付费请求。

- [猫爪 suspend 文档 v1.0.52](https://meoz.cn/docs/query/stock/suspend)说明按日期、代码及类型查询，使用本人 Key 通过 HTTPS POST 请求 `/api`。仅对已有授权且允许在本地处理的响应，解析四列 `symbol,tradedate,suspend_type,suspend_timing`。列序随 `data.fields`，行来自 `data.items`。文档未列分页，`Limit` 和 `Offset` 均留零，SDK 单文件上限 8 MiB。未列明完整覆盖期、市场及个股完整性，也无停牌原因、首次披露、修订或明确实际恢复标志。按[账户限制](sources/m2-accounts.md#meoz)另核套餐、额度、第三方接入、后台、保存及展示。
- [Tushare suspend_d](https://tushare.pro/document/2?doc_id=214)按证券或交易日取历史记录。[第三方接入暂停](sources/m2-accounts.md#tushare-pro)，有 Token 或达到积分门槛也不直接启用。另有[付费当日清单](https://ashareapi.com/docs/endpoints/suspension/) `GET /v1/suspension?market=hs`，当日原因不能替代沪深北历史版本。两者均未接入。
- [沪](sources/access.md#s14)、[深](sources/access.md#s15)、[北](sources/access.md#s22)交易所和发行人披露仅核实少量公开事实。此处不提供批量抓取、站点查询接口或原文归档。待正式产品明确允许本人服务器自动处理及必要留存，再按身份、交易日、修订、盘中边界和缺报用无本地替换的独立模块核对。

类型 S 表示来源报停牌，R 表示来源报复牌。两者均按来源原文保留时段。类型或时段未给时保留 nil 和该日缺口，不能当作全天。空表返回 `model.ErrNotCovered`。缺列或重复列按协议错误处理。错误行保留 `row.N`（从 1 开始），其他有效行可继续使用。HTTP 或业务码 401、403 表示拒权，429 表示限流，1002 表示尚未就绪。读取器不重试、不联网。完整仅指该文件所有应有字段均可读取，不证明市场全量或从未停牌。

## 单独核实日期和事由

持有本人基础行情产品及相应权限时，可用[智元星火单券原报](sources/spark-halts.md)交叉核对停牌和复牌日期、自然日与交易日天数及事由。没有独立公告依据时，所报复牌日不能当成准确复牌时刻。内码、证券原码和当时有效的稳定身份分别核实，来源之间不自动补值或切换。

智元星火的历史查询只用于当次对照，须遵守[使用期限和清理](sources/sparkdata.md#使用期限和清理)，不得将原报作为长期保存的停牌档案。

## 公开事实与验证范围

2026-12-30 在 Darwin arm64 使用 Go 1.25.0 独立工程，本地替换开发树、禁外网、关闭 CGO。按人工核阅后的时刻分别构造三个场所的资料，结合 `cn.Plan` 对照五只股票、六组记录、22 个日期或时刻。

| 历史身份与正式依据 | 核对结果 |
| --- | --- |
| 沪市 688981 [复牌安排](https://star.sse.com.cn/disclosure/listedinfo/announcement/c/new/2025-09-09/688981_20250909_2BQ9.pdf#page=2)及[后续进展](https://star.sse.com.cn/disclosure/listedinfo/announcement/c/new/2025-12-06/688981_20251206_D128.pdf#page=2) | 2025-09-01、05、08 停牌，06、07 场所休市，09 日复牌。只使用日级依据，09 日 09:30 保留未知 |
| 北市 839680 [预告](https://www.bse.cn/disclosure/2025/2025-06-13/4cb8c684c10241cca8e3c5fa618989ec.pdf#page=2)及[事后确认](https://www.bse.cn/disclosure/2025/2025-06-18/fbcf113268ca4f11ae157fc6ebee4459.pdf#page=1) | 2025-06-16 停牌，17 日复牌。同样没有断定 09:30 的精确状态。按当期原码核对 |
| 深市 301557 [上市记录](https://www.szse.cn/aboutus/trends/news/t20250304_612164.html)及[临停公告](https://www.szse.cn/disclosure/notice/temp/t20250304_612168.html) | 2025-03-04 日内临停，09:55:02 开始，10:05:02 仍停，10:05:03 复牌。单事件证据未覆盖开始前一秒，午间 12:05:03 场外 |
| 深市 002168 [风险警示调整](https://disc.static.szse.cn/download/disc/disk03/finalpage/2025-09-09/b5f17cf7-93a8-45ed-80e4-965d7fd0c464.PDF#page=1) | 2025-09-09 公告明确不停牌，日摘要及 10:15 均按该依据显示正常。该项不证明有成交 |
| 深市 002309 [6 月变更](https://disc.static.szse.cn/disc/disk03/finalpage/2025-06-03/464717f9-a5a0-4ea4-accc-5963720b57dd.pdf#page=1)、[7 月变更](https://static.cninfo.com.cn/finalpage/2025-07-08/1224091523.PDF#page=1)及深交所 [6 月](https://docs.static.szse.cn/www/market/periodical/month/W020250704340863755711.html)、[7 月](https://docs.static.szse.cn/www/market/periodical/month/W020250805527892740980.html)记录 | 2025-06-03 和 07-08 的 09:30 停牌，各自次日 09:30 复牌 |

三处未知均保留部分结果。另对四组跨日事件仅保留预计复牌，均未给出实际复牌结论。对明确不停牌与未知时点另行模拟行情缺报，结论不变。以上只核事实与计算，不代表猫爪真实响应、连续历史、个人服务器或全市场在线验收。

### 后续独立复核

2026-12-30 在 Go 1.25.0 独立工程按主线 `c5385d28079d` 的无替换模块调用 `Lookup`，同一组手录事实的 22 个判断与表中一致。组合资料按 23:27:52.605864（上海）取得的范围核对，不能据此认定历史当日已知。

2026-12-31 在主线 `6481e6adede8` 的无替换模块用合成数据发现，过了预计复牌日，再查同一份错误填入实际日期的旧版，可能直接返回已复牌。修复时用 Go 1.27.5、Darwin arm64、关闭 CGO、本地替换开发树，通过 `RegisterFor` 和 `Server | Scheduled` 的统一客户端离线核对。上述 22 个判断和四次仅有预告的结果保持一致。另用合成版本核对初版早报、跨时区日期、后续确认和准确时刻错日，详见[版本规则](halts.md#事件和版本)。两轮均未请求停复牌产品。

另用同一份 839680 停复牌依据[核对复牌日和继续实施的退市风险警示](risk-history.md#北市换码前后的警示和摘牌)。复牌和警示可以同日并存，不能从一项推断另一项。

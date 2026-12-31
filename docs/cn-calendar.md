# 沪深北 A 股计划日历

[calendar/cn](../calendar/cn) 根据各场所的年度通知与交易规则计算 2024-01-01 至 2027-12-31 的计划。按 `XSHG`、`XSHE`、`BJSE` 分开查询，业务时区为 `Asia/Shanghai`。日期级计划用于安排查询窗口和复核缺日。**计划有交易不证明实际开市、某只股票可交易或某个行情源当日应报。** 实际停复牌、紧急调整、板块例外和来源覆盖要分别核对。

## 查询和跨年

在独立 Go 工程中引入 `github.com/SisyphusSQ/guanchao-go/v2/calendar/cn`、`github.com/SisyphusSQ/guanchao-go/v2/model` 与标准库 `fmt`、`time`。以下按上海时间 2026-12-30 08:00 已公开的安排查询。完整的[离线消费示例](../examples/cncalendar/main.go)也演示如何注册到 [calendar.Endpoint](calendar.md)，分别打印三个场所的场次。

```go
plan, err := cn.Plan(model.VenueXSHE)
if err != nil {
    return err
}
cutoff := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
next, err := plan.Next("2026-12-31", false, cutoff)
if err != nil {
    return err
}
// 下个计划开市日为 2027-01-04。按上海当地时刻核对午休。
at := time.Date(2027, 1, 4, 4, 0, 0, 0, time.UTC)
session, active, err := next.SessionAt(at)
if err != nil {
    return err
}
fmt.Println(next.Date, active, session.Kind) // 2027-01-04 false
```

- `Next`、`Previous` 可跨月、跨年，第二个参数指定是否包含起点。`TradingDays` 只返回计划开市日。需要查明休市原因时用 `Lookup` 读取 `Status`，或用公开客户端按日查询整段安排。
- 其他场所返回 `model.ErrUnsupported`。区间外返回 `calendar.ErrOutside`。下年通知尚未公布时返回 `calendar.ErrUnpublished`，仅知道日期的公布当日返回 `model.ErrTimeUncertain`。不能跳过缺口找个工作日代替。客户端的域外请求也可用 `model.ErrNotCovered` 识别。
- `Meta.Source` 为 `cn-stock-plan`，方式为 `compute`，来源类型为 `derived`。逐日 `Version` 保留通知页编号，开市日后缀标注适用交易规则年份。没有在线采集时刻或实时延迟。用 `plan.RegisterFor(client, env)` 按场所[声明使用环境](calendar.md#为已有日历声明使用环境)，SDK 不联网或创建任务。

## 年度通知和交易时段

2026-12-30（上海）分别查阅下列 12 份官方资料。各所逐条核对后，所列四年的公告日期、节假日休市区间和复市日均一致。代码保留各自的页面编号，共用核对相符的日期事实。按交易规则确定通常的交易周，再排除公告中的休市日。调休上班的周末仍按所方安排休市。跨年通知只覆盖声明区间内的日期。表中天数是每所按当前已知安排计算的全年计划开市日数。

| 年度 | 发布日 | 上海 | 深圳 | 北京 | 天数 |
| --- | --- | --- | --- | --- | ---: |
| 2024 | 2023-12-26 | [5733939](https://www.sse.com.cn/disclosure/announcement/general/c/c_20231226_5733939.shtml) | [605108](https://www.szse.cn/disclosure/notice/t20231226_605108.html) | [200020259](https://www.bse.cn/Rest_arrangement/200020259.html) | 242 |
| 2025 | 2024-12-23 | [10767108](https://www.sse.com.cn/disclosure/announcement/general/c/c_20241223_10767108.shtml) | [611283](https://www.szse.cn/disclosure/notice/general/t20241223_611283.html) | [200024437](https://www.bse.cn/important_news/200024437.html) | 243 |
| 2026 | 2025-12-22 | [10802510](https://www.sse.com.cn/disclosure/dealinstruc/closed/c/c_20251222_10802510.shtml) | [618087](https://www.szse.cn/disclosure/notice/t20251222_618087.html) | [200027428](https://www.bse.cn/important_news/200027428.html) | 242 |
| 2027 | 2026-12-23 | [10841920](https://www.sse.com.cn/disclosure/announcement/general/c/c_20261223_10841920.shtml) | [624535](https://www.szse.cn/disclosure/notice/general/t20261223_624535.html) | [200030305](https://www.bse.cn/important_news/200030305.html) | 243 |

`SessionAt` 按绝对时间判断，所有区间左闭右开。11:30 至 13:00 是午休，09:25 至 09:30 也没有列入竞价时段，查询这些间隔得到 `active == false` 且无错误。交易阶段边界不能替代收盘成交回报、申报或撤单规则。

| 场次 | 计划时段 | 范围 |
| --- | --- | --- |
| `OpeningAuction` | 09:15–09:25 | 三所开盘集合竞价 |
| `Continuous` | 09:30–11:30、13:00–14:57 | 三所连续竞价，上午和下午单列 |
| `ClosingAuction` | 14:57–15:00 | 三所收盘集合竞价 |
| `AfterHours` | 15:05–15:30 | 2026-07-06 起沪深 A 股盘后固定价格交易。北市尚无已核生效依据，不列入 |

三所于 2026-04-24 发布修订，适用日期从 2026-07-06 起。对当年受影响的计划，保留年度通知的 `Published`，以规则发布日期记 `Revised`。按更早时点查询不会提前套用新规。2027 年通知晚于规则发布，直接采用当时规则。此前只对部分板块开放的盘后时段不作为全场所共同时段，科创板或创业板专项查询须另核。大宗成交确认、其他资产和跨境通道不在这里的交易时段内。

- 上海按[2023 年版](https://www.sse.com.cn/lawandrules/sselawsrules2025/repeal/rules/c/c_20250612_10824490.shtml)、[2026 年版第 2.4 节](https://www.sse.com.cn/lawandrules/sselawsrules2025/stocks/exchange/c/c_20260424_10816482.shtml)和[盘后适用品种说明](https://www.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20260424_10816474.shtml)核对。
- 深圳按[2023 年主板交易机制](https://investor.szse.cn/institute/rules/t20230629_601434.html)、[修订通知](https://www.szse.cn/lawrules/rule/trade/current/t20260424_620190.html)及[新规则第 2.3、3.6 节](https://docs.static.szse.cn/www/lawrules/rule/trade/current/W020260424690713155663.pdf#page=7)核对。
- 北京按[试行规则第 2.3 节](https://www.bse.cn/jygl_list/200010919.html)和[北证公告〔2026〕17 号](https://www.bse.cn/jygl_list/200028217.html)核对。后者明确第 3.7.1 至 3.7.10 条另行通知施行。仅有条文中的时刻不足以视为已经开放。

## 临时变更

已核实临时安排时，用原计划 `Lookup` 的结果构造另一版 `calendar.Day`，保留首次发布依据，填写新 `Version`、`Revised` 和 `Reason`，通过 `cn.Plan(venue, change)` 重新构造快照。多次调整可一并传入，仍按可知时间选版。新快照不修改旧快照。传入的版本应与目标场所和当天适用规则一致，不能用上一日或另一市场的时段。参见[修订演练](../calendar/cn/plan_test.go)。

* 临时全天休市使用 `calendar.TemporaryClosure` 并清空 `Sessions`。调整交易时间时，填写完整的当日场次，不能仅补一段再继承其余时段。
* 明确开市却缺少场次明细时，保留 `calendar.Open` 并清空 `Sessions`，此时 `SessionAt` 返回 `calendar.ErrSessions`，同时匹配 `model.ErrNotCovered`。来源不明、修订关系冲突或日期精度不足时保留错误。
* 2026 年 4 月 24 日常规规则公布前已公布的专项调整，不会因常规规则更新而撤销。全天休市、半日交易和场次未定的安排都需要另有针对该日的明确修订才能恢复。若两份公告的公开时间范围重叠且无法选定最新版本，查询保留冲突。
* 规则更新须先核对各所公告、可知时点和生效日，再更新年度事实与适用时段。未纳入的年度不自动沿用上年安排。

## 核对范围及外部缺口

```sh
GOWORK=off CGO_ENABLED=0 go run ./examples/cncalendar
GOWORK=off CGO_ENABLED=0 go test ./calendar/...
```

2026-12-30 在 Darwin arm64 用独立 Go 1.25.0 工程、本地模块替换、关闭 CGO 和模块代理、限制进程外网，宿主时区设为洛杉矶。按三所逐年通知分别提取 81 组休市和复市日期，另用 Python 公历和时区库按规则复算，核对 4,383 个场所日、2,910 个计划开市日及 12,372 段计划时段，日期、状态、版本依据、时段和偏移均相符。独立工程另用 `Server | Scheduled | Offline` 验证分派，公开示例仅指定 `Offline`。临时变更用例为合成。另查[沪市统计年鉴](https://www.sse.com.cn/aboutus/publication/yearly/documents/c/10840350/files/df13c56c39b14f8f8c3f89b6cadd7f13.pdf#page=30)和深市[2024](https://docs.static.szse.cn/www/market/periodical/month/W020250106352902485975.html)、[2025](https://docs.static.szse.cn/www/market/periodical/month/W020260107516671268509.html) 年度交易日数，沪深这两年的总数与复算一致，未核北市同口径年度统计。总数相同无法逐日证明实际开市。

**三所各自的在线日历、临时变更订阅和交易时段 L4 仍待验。** 按[用途调查](sources/m2-server.md)，沪深普通休市文件仅有本人非商业手动取得依据，北市程序入口未核。[TickFlow 免费说明](https://docs.tickflow.org/zh-Hans/quickstart)列出交易所查询，但[交易所列表](https://docs.tickflow.org/zh-hans/api-reference/交易所/获取交易所列表)只有交易所、地区和标的数，[标的接口](https://docs.tickflow.org/zh-hans/api-reference/交易所/获取交易所的标的列表)能识别三所也不能证明有逐日开休市、时段和修订。其他候选的资格或市场限制见[权限表](sources/m2-access.csv)。取得相应场所允许本人后台取数的正式接口及必要凭据后，须按获权的粒度、交易周、节假日、跨年、临时调整和未覆盖情形，从无本地替换的独立工程重新核对。

<a id="ashareapi"></a>
## AShareAPI 统一日历对照

[匿名交易日历](https://ashareapi.com/docs/endpoints/trade-calendar/)提供 A 股统一的日期级开休市原报。它没有交易所、时段、公告日期、历史版本或修订链。用它交叉核对三所已公布范围内的日期。不能据此更新上述场所计划、推断盘中阶段、证明当时已知或确认未来实际开市。逐场所时段仍应按当年已公开的通知和生效规则判断，未公布年度、临时变更和来源缺日分别处理。

本人自行接受[条款](https://ashareapi.com/terms/)且核实剩余额度后，才可用本人设备或个人服务器进行非商业研究。不向第三方展示、转发或建库。匿名脚本无需 Key。遵守[文档和限制](https://ashareapi.com/docs/)与[共享客户端](reported-quote.md#ashareapi)的较严口径，同一出口每分钟最多 2 次，单次最多 30 行，每日次数与条数都不超过 2,000。单客户端串行、至少间隔 35 秒，滚动 24 小时先预留 30 行。合格的非空数组按实收行计，空报或未知失败保留预扣，已确认的超额行也计入预算。多进程、跨重启和其他流量另行统筹。遇拒权或限流停止，不挑战提额、不换源。

[调用示例](../examples/tradecalendar/main.go)默认仅显示帮助。下例显式选择 Server，每次运行发一次请求，无自动续查。Local 省略 `-server`。已有本人后台使用权的外部任务也可自行设置 `Server | Scheduled`，SDK 不创建任务。

```sh
go run ./examples/tradecalendar -personal-research -server -start 2026-12-23 -end 2027-01-08
```

用 `ashareapi.NewClient` 选择 `ashareapi.TradeCalendar`，用途 `admission.PersonalResearch`。调用 `ashareapi.TradeCalendarEndpoint()` 传入 `model.DateRange`，两端都包含，最多 30 个上海公历日。请求为 `GET /v1/trade-calendar`，传 `start`、`end`，按请求天数指定 `limit`。不用只返回交易日的筛选。端点 `calendar.trade_dates` 和场所时段 `calendar.sessions` 相互独立。

- 只用 `structured` 对象数组的“日期”“是否交易日”两列，后者只接受“是”或“否”。按日排序，保留已报休市日。未读取周、月、季、年末标记。报价等产品仍读各自约定的 `data` 数组。
- `TradeDate` 保留日期、开休市、上海时区和上游标识。实际接收时刻为 `Meta.Collected`。服务缓存标旧、降级、缓存年龄和建议等待见 `ServiceStale`、`Degraded`、`ServiceAge`、`RetryAfter`。服务降级或标旧时同时报 `calendar.availability`。按服务退避要求暂停共享客户端的后续取数。
- 完整返回每个公历日才确认日期覆盖，完整的 30 行也可成功。空数组或来源无数据为未覆盖。错值、越界和重复分别检查 `calendar.status`、`calendar.row.*`、`calendar.conflict`。连续缺报合并为 `calendar.gap` 闭区间，可匹配 `calendar.ErrGap`。已到请求行数仍缺日期时另报可能截断 `guanchao.ErrTruncated`。短页不能断言缺失原因。部分成功保留有效记录和 `Failures`，示例返回非零退出状态。

### 本人服务器对照记录

2026-12-30（上海）在本人 Mac 的无本地替换独立 Go 1.25.0 工程中，用 `b3caed47958f`、Darwin arm64、关闭 CGO，按 `Server | Scheduled | Offline` 取得三所计划。另由独立 Go 程序非交互直连统一日历，未通过新的 SDK 在线端点。三次请求合计 48/56 个日期，逐个已收到日期与当时已公布的沪深北安排核对，144 个场所日全部一致。没有重复、非法状态或区间外日期。计数只涵盖已回的日期，不证明未来或具体证券实际开市。

| 上海请求时刻 | 请求日期 | 已回 / 应回 | 标记开市 |
| --- | --- | ---: | ---: |
| 23:55:53 | 2024-12-23 至 2025-01-08 | 17 / 17 | 12 |
| 23:56:30 | 2026-09-21 至 2026-10-12 | 22 / 22 | 10 |
| 23:57:07 | 2026-12-23 至 2027-01-08 | 9 / 17 | 7 |

首轮只记录缺口数量。2026-12-31 00:11:17 单独复查最后一段，仍回 9 天，本次明确缺 2027-01-01 至 01-08。即便 2027 年三所计划已经公布，统一来源此处仍未覆盖。保留两项证据各自的范围。线上 SDK 端点须在合入后，用无本地替换独立工程另核授权、筛选和缺日行为，不用独立直连证据代替。

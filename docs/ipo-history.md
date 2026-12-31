# 按公告回放新股发行、申购和上市

[发行日历示例](../examples/iposchedule/main.go)用合成资料演示暂缓、改期和上市确认。可在仓库运行 `go run ./examples/iposchedule`。接入自己的资料时应先逐项核实公告和覆盖范围，再按[截止时间查询](universe.md#按字段回放发行进度)。日历接收调用方获权提供的事实，不联网拉取交易所公告。

## 一项安排，两个问题

一轮发行用稳定的 `ID` 和 `Offering` 标识。按场所、发行轮次和字段分别回答“当时怎样安排”和“当时已经证实什么”。`IssueDate`、`Subscription`、`Allotment`、`Payment`、`ListingDate` 都用业务日期，不能直接用定价日推算发行日。沪深北用 `Asia/Shanghai`。

| 已知情况 | 写入该字段的版本 |
| --- | --- |
| 预定日期已公布 | `IPOPlan`，`Day` 为所报日期 |
| 暂缓或延期但新日未定 | `IPOPostponed`，保留受影响的原定日期 |
| 中止、取消 | 分别用 `IPOSuspended`、`IPOCanceled`，保留受影响的日期。中止不推定取消 |
| 明确改期或恢复安排 | 再写 `IPOPlan`，`Day` 为新日期。能核实初版且日期改变时返回 `OriginalDay` |
| 有确切执行依据 | 另写 `IPOActual`，独立记录结果公开时间，原计划链仍可查询 |

修订沿用该链的首次 `Published`，在 `Revised` 记录本版公开时间。只有一条暂缓决定时可从该决定开始，不能编造原版公开时间。一次变更影响多项安排时逐项记入，遗漏的安排不能由另一字段自动撤回。没有可定位的业务日时保留资料缺口，不以公告日补齐。未取得完整公告历史须将 `IPOCoverage.Complete` 留为假。日精度公告在同一当地日内的可见性不确定。

`IssueCode`、`SubscriptionCode`、`Instrument` 只记录该版已核实的发行代码、网上申购标识及含场所的拟上市股票。三者可不同，未来才披露的代码不能回填旧版。可用 `Reference` 保留文号。`Collected` 是本人取到该版资料的时间，随记录返回。重复取得完全相同的版本时保留最早已知取得时间。查询按公开时间回放，不能据此主张本人在历史截止点已经持有该资料。

原使用 `security.IPOEvent` 的调用方请用字段名构造，新增的身份与取得时间均可省略。处理日程时显式检查 `Kind`，只将 `IPOPlan` 当成仍在安排中的日期，避免把暂缓和取消列为待申购。

## 确认实际执行的日期

先选出截止点可见的版本，再检查该版证据。实际业务日晚于场所当地查询截止日时仍报告 `security.ErrHistoryConflict`。已过业务日也要检查以下各项。

- 发行、申购、摇号或配售、缴款、上市的执行记录，以及中签率和首日表现，须有当天或后来的结果披露。首版看 `Published`，更正看所选版的 `Revised`。披露明确早于业务日，返回 `security.ErrHistoryConflict`，不把该条作为结果。较晚的 `AsOf` 和 `Collected` 都不能弥补缺少执行依据。
- 按 `IPOCoverage.Zone` 核对业务日期。只有发布地日期时，取完整自然日对应的场所日期范围。比如 UTC 3 月 3 日可能落在上海 3 月 3 日或 4 日，无法证实 4 日的执行结果，返回 `model.ErrTimeUncertain`。场所同日的合法披露可以作为当日依据，日内仍按[披露精度](time.md)判断可见性。
- 发行价和发行市盈率可以提前公布，不套用上述执行日限制。计划、暂缓、中止与取消也不要求等到预定日才可见。

原有调用方式不变。若旧资料把安排标作已执行，应改为 `IPOPlan`，另用独立的结果披露填写 `IPOActual`。未证实的实际项不会遮住已核实的计划或其他字段。遇到 `model.ErrPartial` 时逐条看 `Failures`，场所覆盖不足与结果证据冲突可以同时存在。

示例中 3 月 14 日只有日期级上市确认。当天查询仍列出改期后的计划和已证实的申购结果，提示披露时点不明。15 日查询才同时显示上市计划和实际上市记录。

## 从猫爪数据核对一页历史

2026-12-31 在上海时区复核[新股发行文档 v1.0.52](https://meoz.cn/docs/query/history/stock/new-share)。本人已核准历史库产品、单券、服务器与额度时，可用[在线单券查询](sources/meoz-stocks.md#new_share)读取十五列原报。起止区间按申购日期，另传上市日期时取交集。日内库与其他历史产品不提供此权限。

将已取得的默认 13 列响应交给 `meoz.ReadNewShares(reader, meoz.Page{HTTPStatus: status, Collected: at, Limit: limit, Offset: offset})`。列顺序跟随响应，额外选取中签结果公布日、缴款日的变体不在此协议内。按字段定义要求 `.SH`、`.SZ`、`.BJ` 完整代码及一致的市场。网页示例中的裸码和市场占位文本不能作真实返回依据。

- 记录来源 `meoz.new_share`，按申购日标记覆盖。日期按 `YYYYMMDD` 解析。限已核人民币普通股，发行价格以元计，申购上限和发行量为股，中签率为百分数。两列市盈率仅保留原数，缺失值保留缺因，不填零。
- `listed_date` 为空时保留该行并报告缺口，不能判断未上市、已取消或漏报。静态页无每次变更和首次公开时间，不能自动生成发行日历的计划或实际结果。
- 限量默认 200，最多 6000。非空页达到限量或偏移非零会带 `meoz.ErrPageBoundary`。空页为未覆盖，业务码 1002 表示 `meoz.ErrNotReady`。坏行与有效行可并存，应同时读取 `Records`、`Failures` 和错误。401、403 停止访问，429 报限流，不换源。

### 开发版迁移

猫爪 v1.0.52 未确认 `pe`、`industry_pe` 的数值尺度和单位。此前开发版把它们标为可转换的小数比率，可能导致错误换算。`meoz.NewShare.PE` 和 `IndustryPE` 现为 `meoz.RawPE`，仍有 `Number` 与 `Missing`。改用这两个字段读原数或缺因，去掉依赖 `model.Value` 的 `Unit`、`Currency` 和 `Convert` 调用。JSON 不再输出这两项的 `unit`，不能按旧字段解释或与其他来源直接比较。已发行的 v0.1.0 不含此入口。

## 公开材料核对范围

2026-12-30 逐份抽核下列材料，仅将明确记载的日期及状态用于人工核对。以披露前一日、当日、次日作为查询边界。后续披露可以证明历史事件，不能反推最早可知时点。

| 场所与项目 | 对照依据和边界 |
| --- | --- |
| 沪市中芯国际 | [2020 年 7 月 6 日发行材料](https://star.sse.com.cn/disclosure/listedinfo/bulletin/star/c/688981_20200706_2.pdf#page=34)区分 688981 与网上申购代码 787981，申购计划在 7 日。[7 月 15 日上市安排](https://www.sse.com.cn/disclosure/announcement/listing/c/c_20200713_5152912.shtml)指向 16 日，[后续披露](https://static.sse.com.cn/stock/disclosure/announcement/c/202602/688981_20260225_J877.pdf#page=8)确认上市日期 |
| 沪市蚂蚁集团 | [2020 年 11 月 3 日暂缓决定](https://www.sse.com.cn/disclosure/announcement/general/c/c_20201103_5253315.shtml)涉及原定 5 日上市。只确认暂缓 |
| 深市 301557 | [2025 年 2 月 19 日披露](https://static.cninfo.com.cn/finalpage/2025-02-19/1222570411.PDF#page=1)确认前一日发行和申购。[3 月 3 日安排](https://www.szse.cn/disclosure/notice/company/t20250303_612129.html)和[次日上市说明](https://www.szse.cn/aboutus/trends/news/t20250304_612164.html)分别核对 4 日的计划与结果 |
| 北市瑞尔竞达 | [2026 年 4 月 7 日发行公告](https://www.bse.cn/disclosure/2026/2026-04-07/1775558905_118199.pdf#page=1)核对 920191 和 9 日申购安排，[4 月 20 日说明](https://www.bse.cn/issue_report_meeting/200028171.html)核对实际上市 |

2026-12-30 上海时间 23:40，Darwin arm64、Go 1.25.0、关闭 CGO，独立模块未使用本地替换，直接引用[提交 af97388931c6](https://github.com/SisyphusSQ/guanchao-go/commit/af97388931c6efdc0edcfc0e29ba21117e7842ff)。当时用四个项目的十条手录资料回放三十个披露边界。这次核对早于执行日校验的改动，其中一条的披露日已更正。

2026-12-31 用 Go 1.27.5、本地替换开发版、关闭 CGO 和外连，按 `Server | Scheduled` 注册同一份手录资料，同样受这一手录日期影响。另用合成记录核对执行依据早于业务日、跨日时区、同日公告顺序不明、后续正式更正和提前定价，详见[回归测试](../security/ipo_test.go)。这些资料不证明本人在历史当日已经取得原公告。

### 更正中芯国际上市安排的披露日期

[上证公告（股票）〔2020〕85 号](https://www.sse.com.cn/disclosure/announcement/listing/c/c_20200713_5152912.shtml)的页面日期和落款均为 2020 年 7 月 15 日。地址中的 `20200713` 不能作为披露日。此前按 7 月 13 日手录的三个边界作废，包括在工作台联查中复用的这一项。上市安排仍为 7 月 16 日。仅有公告日时，不能把上市计划提前两天提供给调用方，也不能由计划确认实际上市。

2026-12-31 上海时间 08:05，在 [69f9ff0b6df6](https://github.com/SisyphusSQ/guanchao-go/tree/69f9ff0b6df628fa6f7e516958b57510c295dbcc) 的无替换独立工程以 Go 1.27.5、Darwin/arm64、关闭 CGO 和外连、`Server | Scheduled` 回放更正后的十条记录。三十个常规边界符合预期。另针对这份公告核对以下六个上海时点，均保留目录不完整的提示。

| 查询截止 | 可见的上市计划 | 可见的实际上市 | 时间判断 |
| --- | ---: | ---: | --- |
| 7 月 13 日零时、13 日及 14 日各自最后一纳秒 | 0 | 0 | 早于所选公告 |
| 7 月 15 日零时及最后一纳秒 | 0 | 0 | 仅有披露日，`ErrTimeUncertain` |
| 7 月 16 日零时 | 1 | 0 | 计划可见，实际结果另据后续材料 |

这里按所选公告核对可见性，不能据此断言没有更早的其他材料。使用旧手录样本的调用方应更正该条 `Published.Day` 并重算受影响的历史查询。

[上交所](sources/access.md#s14)、[深交所](sources/access.md#s15)和[北交所](sources/access.md#s22)的公开材料不能证明获得了后台批量调用或再分发权。[猫爪](sources/m2-accounts.md#meoz)仍需逐产品确认套餐、本人密钥、额度、后台自动调用、留存及展示权。[Tushare 新股资料](https://tushare.pro/document/2?doc_id=123)还受[第三方客户端限制](sources/m2-accounts.md#tushare)。当前无已核准的完整在线历史。获权后仍需无本地替换的独立工程在个人服务器非交互核对三市多轮发行、改期、取消及未上市样本，逐项与实际公告比对。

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
| 沪市中芯国际 | [2020 年 7 月 6 日发行材料](https://star.sse.com.cn/disclosure/listedinfo/bulletin/star/c/688981_20200706_2.pdf#page=34)区分 688981 与网上申购代码 787981，申购计划在 7 日。[7 月 13 日上市安排](https://www.sse.com.cn/disclosure/announcement/listing/c/c_20200713_5152912.shtml)指向 16 日，[后续披露](https://static.sse.com.cn/stock/disclosure/announcement/c/202602/688981_20260225_J877.pdf#page=8)确认上市日期 |
| 沪市蚂蚁集团 | [2020 年 11 月 3 日暂缓决定](https://www.sse.com.cn/disclosure/announcement/general/c/c_20201103_5253315.shtml)涉及原定 5 日上市。只确认暂缓 |
| 深市 301557 | [2025 年 2 月 19 日披露](https://static.cninfo.com.cn/finalpage/2025-02-19/1222570411.PDF#page=1)确认前一日发行和申购。[3 月 3 日安排](https://www.szse.cn/disclosure/notice/company/t20250303_612129.html)和[次日上市说明](https://www.szse.cn/aboutus/trends/news/t20250304_612164.html)分别核对 4 日的计划与结果 |
| 北市瑞尔竞达 | [2026 年 4 月 7 日发行公告](https://www.bse.cn/disclosure/2026/2026-04-07/1775558905_118199.pdf#page=1)核对 920191 和 9 日申购安排，[4 月 20 日说明](https://www.bse.cn/issue_report_meeting/200028171.html)核对实际上市 |

[上交所](sources/access.md#s14)、[深交所](sources/access.md#s15)和[北交所](sources/access.md#s22)的公开材料不能证明获得了后台批量调用或再分发权。[猫爪](sources/m2-accounts.md#meoz)仍需逐产品确认套餐、本人密钥、额度、后台自动调用、留存及展示权。[Tushare 新股资料](https://tushare.pro/document/2?doc_id=123)还受[第三方客户端限制](sources/m2-accounts.md#tushare)。当前无已核准的完整在线历史。获权后仍需无本地替换的独立工程在个人服务器非交互核对三市多轮发行、改期、取消及未上市样本，逐项与实际公告比对。

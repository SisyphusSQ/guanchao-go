# <a id="bea"></a>美国经济分析局发布日程

**来源 U.S. Bureau of Economic Analysis（BEA）**。2026-12-31 核对[电子日历订阅说明](https://www.bea.gov/news/schedule/icalendar)、[公开资料使用说明](https://www.bea.gov/help/faq/145)和[下一年度发布表](https://www.bea.gov/news/schedule/next-year)。本接口只读 BEA 自行发布的[日程 ICS](https://www.bea.gov/news/schedule/ics/online-calendar-subscription.ics)。该局说明，除另有标注，其网站资料属于公有领域，并建议注明出处。日程订阅公开、无须账户，未见单列订阅费用或明确请求配额。这里没有使用另有条件的数据 API，也不取得公告正文、附件、实际统计值或第三方内容。

## 个人后台

`bea.NewClient` 使用调用方提供的可信单跳 HTTP 传输。显式选择 `bea.Source`、`model.MethodOnline` 和 `admission.PersonalResearch`，可在本机、本人服务器或本人定时任务中查询 `ScheduleEndpoint`。单实例只允许一条并发请求，间隔至少一分钟，跨实例和进程由调用方统筹。该间隔是客户端限制，建议按需要低频订阅。收到拒权或限流立即停止，不换入口。若访问条件或许可变化，先停用并重新确认。

[示例](../../examples/beaschedule/main.go)默认只检查参数及准入。`go run ./examples/beaschedule -online -server -zone Asia/Shanghai` 仅取一次当前计划，列出下一项有明确时刻的安排。SDK 不保存原件，不调度任务。多个时区可从一次取得的 `Planned` 在本地换算。

## 计划和发布分开使用

- `ScheduleQuery.Zone` 指定展示时区。`Event.Reference` 是原始 UID。`Summary` 为日程标题，`Sequence` 为原始序号。同刻多项按 UID 分开。只承诺读取当前文件所列日程，不能凭订阅中没有某一天断言当日无发布。
- `ReleaseZone` 为 `America/New_York`。`Planned` 保留源计划，精确时刻映射到 `LocalTime` 和 `LocalDates`。仅有日期时保留整个发布地自然日在目标时区可能覆盖的日期，不补零点。明确取消且未给时间时，两项均空。源内标明相反时区、重复 UID 或无法解释的循环计划时拒绝整份。非取消事件没有标题时列为未覆盖，保留其他有效事件。空日历也报未覆盖。
- `Known` 取本次实际收到日程的时刻，与 `Meta.Collected` 对应。只能证明当时已取得这版计划，不能从 `DTSTAMP`、`SEQUENCE` 或预定时刻推断首次可知时间。日程即使已过期，仍是计划。实际公布与修订须另有发布物。
- 使用者若已留存有权处理的完整快照，可将它们按采集先后交给 `bea.History(ctx, uid, asOf, snapshots...)`。只看不晚于截止时刻的快照。`Event == nil` 仅表示该次未列出该 UID。只有来源明确指示取消时才标记 `macro.Canceled`。`TimeChanged` 对照同一 UID 的两次明确计划，单独序号变化和同一天从日期细化到时刻均不能证明改期。没有新计划时间的延期须另获通知，不能从消失推断。仅有当前文件时无法重建历次调整。
- 对已取得完整的口径、发布时间和统计版本证据的事件，可按[已有经济日历模型](../../macro/calendar.go)分别关联原始通知与实际值。当前美国日程与[国内统计局 RSS](nbs-rss.md)是两个独立产品。不能用美国计划补国内排期，不能用统计局发布索引倒推计划。

## 实测范围

2026-12-31 上海时间 04:15:37 至 04:15:38，本人服务器以 Go 1.27.5、关闭 CGO 非交互读取一次开发版。以同次响应独立解析核对 170 个 UID 的 UTC 时刻、上海时间和序号，差异为零。按纽约日期，2025、2026、2027 年各 56、67、47 项。采集时 47 项尚在未来，115 项处于纽约夏令时，1 项转为上海次日。与官方下一年度发布表核对，2027-01-28 和 2027-07-29 纽约 08:30 各两项，分别对应上海 21:30 和 20:30。没有保存日程正文。这是本地替换开发验证。

这次文件有 32 个非零序号，没有明确取消。改期、消失、明确取消、日期级和历史截止的组合另以受控输入验证。真实版本变动仍需在有独立发布依据的不同采集时点，按同一 UID 核对前后安排和真实披露。

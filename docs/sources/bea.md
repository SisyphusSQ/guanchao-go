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

## 用正式公告回放改期、取消和公布

执行 `go run ./examples/bearevisions` 可[离线回看](../../examples/bearevisions/main.go)美国 2025 年第三、四季度实际 GDP 的十个历史截点。来源为 U.S. Bureau of Economic Analysis。只摘录该局自有公告和发布稿中的日期、时间和初期估计，未访问数据 API。`GDP` 沿用公告中的简称，事件 ID 和版本名由示例定义，和在线日程的 UID 无对应关系。统计口径为当季实际 GDP 经季节调整的环比折年率，单位为百分值。这里只追踪到 2026-02-20 当天发布的版本，不能用作今天的终值。

### 逐项依据

| 美国东部日期 | 公告或原报 | 处理 |
| --- | --- | --- |
| 2025-09-25 | [二季度第三次估计的下次发布安排](https://www.bea.gov/news/2025/gross-domestic-product-2nd-quarter-2025-third-estimate-gdp-industry-corporate-profits) | 计划在 10 月 30 日 08:30 发布三季度预估 |
| 2025-11-20 | [三季度第二次估计延期](https://www.bea.gov/news/blog/2025-11-20/economic-release-schedule-updates-gdp-and-personal-income-and-outlays) | 保留原日期 11 月 26 日，没有新日期 |
| 2025-11-24 | [取消预估](https://www.bea.gov/news/blog/2025-11-24/economic-release-schedule-updates)、[另发初值](https://www.bea.gov/news/blog/2025-11-24/economic-release-schedule-updates-0) | 原预估报告取消。初值定在 12 月 23 日 08:30，接替原第二次估计 |
| 2025-12-10 | [三季度更新和四季度预估安排](https://www.bea.gov/news/blog/2025-12-10/economic-release-schedule-updates) | 四季度预估原定次年 1 月 29 日，延期未定 |
| 2025-12-23 | [三季度初值](https://www.bea.gov/news/2025/gross-domestic-product-3rd-quarter-2025-initial-estimate-and-corporate-profits) | 08:30 公布 4.3%，该报告代替原预估及第二次估计 |
| 2026-01-07 | [四季度重新排期](https://www.bea.gov/news/blog/2026-01-07/economic-release-schedule-updates-gdp-personal-income-and-outlays) | 四季度预估改到 2 月 20 日 08:30 |
| 2026-01-22 | [三季度更新](https://bea.gov/news/2026/gross-domestic-product-3rd-quarter-2025-updated-estimate-gdp-industry-and-corporate) | 08:30 更新为 4.4%，与 4.3% 同属一个观察期 |
| 2026-02-20 | [四季度预估](https://bea.gov/news/2026/gdp-advance-estimate-4th-quarter-and-year-2025) | 08:30 公布当季 1.4%，未取全年值 |

`Known` 使用各调整公告的美国东部日期，`Planned` 使用该公告明确给出的精度。原报使用发布方标明的正式发布时刻，不证明当时客户端已经收到。回放按原报披露计算，不能据此推断网页上传或本人首次获知的时刻。

### 十个上海时间截点

| 观察对象 | 上海截止时间 | 应看到的结果 |
| --- | --- | --- |
| 三季度预估报告 | 2025-09-26 09:00 | 10 月 30 日 20:30 预定，纽约当时仍用夏令时 |
| 同上 | 2025-11-25 01:00 | 美东仍在 11 月 24 日，取消通知只有日期，返回 `ErrTimeUncertain` |
| 同上 | 2025-12-24 09:00 | 原报告仍为取消。初值只进 `OtherReleases` |
| 三季度实际数据 | 2025-11-22 09:00 | 延期，原美东日期对应上海 11 月 26 至 27 日两个可能日期 |
| 同上 | 2025-12-23 21:29 和 21:31 | 先只有 21:30 计划，之后可见初值 4.3% |
| 同上 | 2026-01-22 21:31 | 初值和更新值 4.4% 同时可查。事件仍定位在首次公布日 |
| 四季度实际数据 | 2025-12-12 09:00 | 延期，原美东日期对应上海 2026 年 1 月 29 至 30 日 |
| 同上 | 2026-02-20 21:29 和 21:31 | 先只有 21:30 计划，之后可见预估 1.4% |

这里用同一目录分别查询某份报告和某季数据，避免把取消的原预估错误标为已公布。日期区间表示时刻未知，并非两次发布。示例只核对离线资料，不填补同一 UID 多次在线采集的证据缺口。

### 同一时刻的两份发布如何识别

下表采用 U.S. Bureau of Economic Analysis 正式发布稿中的当次数字。实际 GDP 为季环比折年变化率，实际可支配个人收入（DPI）为月环比变化率。按统计对象、期间、频率和估计版本核实，不能用数值或时刻作为唯一键。下列发布时间取各份原报的美国东部时间 08:30，换算为上海时间。

| 原报 | 统计期 | 发布日 | 上海时刻 | 公布值 | 对照 |
| --- | --- | --- | --- | --- | --- |
| [25-48](https://www.bea.gov/news/2025/gross-domestic-product-3rd-quarter-2025-initial-estimate-and-corporate-profits) | GDP 2025Q3 | 2025-12-23 | 21:30 | 4.3% | 初值，接替被取消的预估与第二次估计 |
| [26-04](https://www.bea.gov/news/2026/gross-domestic-product-3rd-quarter-2025-updated-estimate-gdp-industry-and-corporate) | GDP 2025Q3 | 2026-01-22 | 21:30 | 4.4% | 更新，接替第三次估计 |
| [26-11](https://www.bea.gov/news/2026/gdp-advance-estimate-4th-quarter-and-year-2025) | GDP 2025Q4 | 2026-02-20 | 21:30 | 1.4% | 预估，未取全年值 |
| [26-12](https://www.bea.gov/news/2026/personal-income-and-outlays-december-2025) | 实际 DPI 2025-12 | 2026-02-20 | 21:30 | 0.0% | 当月值，与 26-11 同刻 |
| [26-15](https://www.bea.gov/news/2026/gdp-second-estimate-4th-quarter-and-year-2025) | GDP 2025Q4 | 2026-03-13 | 20:30 | 0.7% | 第二次估计，修订 26-11 |
| [26-16](https://www.bea.gov/news/2026/personal-income-and-outlays-january-2026) | 实际 DPI 2026-01 | 2026-03-13 | 20:30 | 0.7% | 新月份的首报，不能凭相同时刻、相同数值与 26-15 合并 |

四份报告分属两个同刻时段。2 月 20 日的 DPI 公布值是 0.0%，不能据此推断舍入前恰为零，发布前没有该项数值。3 月 13 日两份稿件都列出 0.7%，前者修订既有季度，后者报告新的月份。`26-15` 不能作为 `26-12` 的修订。

2026-12-31 上海 07:25:01 至 07:25:04，在本人服务器用 [bfa9c6e5c28f](https://github.com/SisyphusSQ/guanchao-go/tree/bfa9c6e5c28fc4bf6f23263170752667bbcf8aa9) 的独立工程，Go 1.27.5、Darwin/arm64、关闭 CGO、无本地替换，按 `Server | Scheduled` 匿名订阅一次。此前 05:07 和 05:12 两次传输未收到 HTTP 状态，后一次在 TLS 握手中断。晨报窗口单次返回 170 项，47 项在将来，115 项处于美国东部夏令时，转到上海后有一项跨日。与同一响应的独立解析核对，标题、绝对时刻和序号均相符。

- 先按每项的 UID 区分日程，再按美国发布方、完整标题中的期间与估计次序、绝对时间关联上表原报。六份报告分别匹配六个不同的 UID。只有日期、同刻多项无法区分或缺具体版本时应保留未决。不要把订阅序号当成 GDP 的修订版号。
- 把[当前发布日历](https://www.bea.gov/news/schedule/full)与历史依据分开。同一工程另按[11 月 24 日](https://www.bea.gov/news/blog/2025-11-24/economic-release-schedule-updates-0)、[12 月 10 日](https://www.bea.gov/news/blog/2025-12-10/economic-release-schedule-updates)、[1 月 7 日](https://www.bea.gov/news/blog/2026-01-07/economic-release-schedule-updates-gdp-personal-income-and-outlays)及[1 月 15 日](https://www.bea.gov/news/blog/2026-01-15/economic-release-schedule-updates-gdp-personal-income-and-outlays)四份调整通知和相应原报复核。在离线回放中，对六项安排各核公告日期前、当日及之后，共 18 处。晨报工程另以公布前 1 纳秒及公布时共 12 处核查原值是否可见。两次 GDP 更新分别保留首次发布依据。
- 当前订阅只能从实际收到的时刻起使用。以上没有取得同一 UID 在历次改期前后的订阅原件，不能将这次订阅当作当时的快照。数值取自所列正式发布稿，日程接口不返回实际指标值。

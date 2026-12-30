# 按当地日期回放经济事件

运行 `CGO_ENABLED=0 go run ./examples/events`。这个[自编示例](../examples/events/main.go)模拟纽约一场发布延期。原计划在上海时间 3 月 9 日 05:00，改期后为 3 月 12 日 04:00，实际 04:05 才公布。04:01 查询仍是延期状态，不返回实际值。计划跨过美国夏令时切换日，两次通知中的纽约 16:00 相差一个小时的时区偏移。

## 个人服务器上的自备日历

`Calendar.RegisterFor(client, env)` 只登记经济事件入口。`examples/events` 和[美国经济分析局历史通知回放](../examples/bearevisions/main.go)都使用 `Server | Scheduled | Offline`，从客户端按明确来源查询。使用自己的资料时，日历返回的计划、实际发布、预期和前值须全部允许该用途。权限不同应拆分日历和输入，不能借用序列查询权。若还需独立查询序列，另用 `Catalog.RegisterFor` 登记。两个旧方法仍限本人本机。直接使用 `Lookup` 时由使用者核对权限。这些方法均不执行调度或联网。

## 从目录关联到事件

1. 在[宏观目录](macro.md)中用 `macro.NewCatalog` 定义各经济体的序列，明确 `Market`、`Region`、指标、频率、口径、单位、发布者和发布地时区。跨国自备资料应为各序列保留各自出处。可声明未来已知计划所针对的观察期，暂时不填实际发布行。
2. `macro.NewCalendar(catalog, events)` 接收与目录一一对应的 `Event.Key` 和 `End`。`ID` 在日历内唯一。同指标的同一观察期只登记一次，跨时区、延期与更正保持同一 ID。重复的相同行忽略，身份冲突报错。随历史版本回放的目录必须是 `Vintages`，只有终值时返回 `ErrArchive`。
3. `Calendar.Lookup(ctx, q)` 按用户时区 `Zone`、日期闭区间 `Dates` 和可知时刻 `AsOf` 查询。可用 `Market`、`Region`、`Indicator` 缩小范围。也可用 `Calendar.Register` 登记 `macro.CalendarEndpoint()`，来源与目录相同，方式为 `model.MethodCustom`。`GLOBAL`、`event` 表示跨经济体事件查询，范围限已经载入的事件。空结果只表示这些资料没有可见匹配项。

### 通知、前值、预期和实际值

| 字段 | 规则 |
| --- | --- |
| `Event.Notices` | 通知按实际可知时间递增录入。`Known` 是该通知已有依据的时间，`Reference` 是出处，`Planned` 是预定发布时点或日期。先收到预告才在日历中显示。没有预告的事件从可确认的首版发布开始显示 |
| `Scheduled`、`Delayed`、`Canceled` | 允许延期后暂时无新日期或取消，仍以最后已知计划定位。只有取消通知时可填原定日期。过了预告时点不会自动生成数据、延期或取消。跨市场节假日以发布者实际通知为准，不用查询者休市日倒推 |
| `Expectations`、`Previous` | 两者都是 `Indication` 列表，各行带来源、依据、发布时间、所属观察期和带单位的值。预期须指向本期，前值须早于本期。按各自的发布时间过滤，保留输入顺序，不计算一致预期，不从目录终值回填历史前值 |
| `Releases` | 实际公布和修订只取对应的目录版本。第一项为初次公布，后续按替换链排列。`Released` 和 `Revised` 分别表示已可确认初版和已有更正。按第一次实际公布的日期定位，修订不重复创建事件 |
| `OtherReleases` | 单独报告取消后，所属观察期数据仍可能在其他报告中出现。要有先取消后披露的时间证据。事件保留 `Canceled` 和原计划，实际材料单列，不会把原计划变回一次真实发布 |

`CalendarEntry.Period` 是被统计的期间。`Publisher` 和 `ReleaseZone` 指明发布者和发布地。`Anchor` 保留用于定位的原始时刻或日期，`LocalTime` 和 `LocalDates` 是用户时区下的表示。`AsOf` 与筛选日期相互独立，查某个月的事件可以选择当时的版本或更晚的可见版本。

## 只有日期时

- 时间戳必须带实际偏移。遇到秋季回拨产生的两个同名小时，通过不同 UTC 偏移区分。使用 IANA 时区名称，不接受隐含的 `Local`。
- `model.Publication.DatesIn` 将发布地完整自然日换为当地可能涉及的日期范围，按相邻当地日界计算，兼容 23 或 25 小时的日期。只知道日期时 `LocalTime` 为空，绝不输出臆定的零点。
- 可能日期与请求范围有交集时只返回一行。若只覆盖其中一部分，`BoundaryUncertain` 为真。按相邻日期分批查询时用 `ID` 去重。排序先按最早可能的日期，同日内精确时间在前，只有日期的记录按 ID 排在后面，这个展示顺序不代表确切先后。
- 若 `AsOf` 落在日期级发布当天，无法确定该项是否已知，返回 `model.ErrTimeUncertain`。保留已能确认的通知和数据，歧义项不输出。出现 `model.ErrPartial` 时需同时检查失败项，不能据此认定当前的最后一项就是当时的终值。

## 核对记录

独立消费程序使用美国劳工统计局（BLS）的公开日历、历史新闻稿及自建输入，依据其[资料使用说明](https://www.bls.gov/bls/linksite.htm)。只使用公告列明的时间，08:30 以分钟边界表示，不表示测量过网站上线延迟。

| 资料 | 纽约公布时间 | UTC | 上海 | 奥克兰 |
| --- | --- | --- | --- | --- |
| [3 月日程](https://www.bls.gov/schedule/2024/03_sched.htm)和[2 月就业结果](https://www.bls.gov/news.release/archives/empsit_03082024.htm) | 2024-03-08 08:30 | 03-08 13:30 | 03-08 21:30 | 03-09 02:30 |
| [4 月日程](https://www.bls.gov/schedule/2024/04_sched.htm)和[3 月就业结果](https://www.bls.gov/news.release/archives/empsit_04052024.htm) | 2024-04-05 08:30 | 04-05 12:30 | 04-05 20:30 | 04-06 01:30 |

[2 月 2 日公告](https://www.bls.gov/news.release/archives/empsit_02022024.htm)预告 3 月 8 日的发布。按这三版公告回放，2 月非农就业变化首次公布为增加 275000 人，4 月 5 日更正为增加 270000 人。3 月的初值独立列为增加 303000 人。三个值均只在各自可见时出现。

另按[调整表](https://www.bls.gov/bls/2025-lapse-revised-release-dates.htm)及[11 月 20 日公告](https://www.bls.gov/news.release/archives/empsit_11202025.htm)核对 2025 年 10 月单独报告取消。用该公告日期作为取消信息已有依据的日期，未推测最早通知时刻。原计划只保留 11 月 7 日。12 月 16 日[后续报告](https://www.bls.gov/news.release/archives/empsit_12162025.htm)中的 10 月联邦政府就业变化单独关联，不把这份材料当作已取消的报告。

[事件测试](../macro/calendar_test.go)和[时间测试](../model/time_test.go)还覆盖无预期、预期晚到、通知错序、资料冲突、日期级不确定及夏令时边界。自备日历不联网，不发送提醒，不保证全部经济体或预测机构的覆盖。

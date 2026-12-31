# 美国财政部固定期限收益率曲线

<a id="treasury"></a>
## 数据来源与使用条件

2026-12-30（上海）核对美国财政部[官方 XML 参数](https://home.treasury.gov/treasury-daily-interest-rate-xml-feed)、[利率统计](https://home.treasury.gov/policy-issues/financing-the-government/interest-rate-statistics)和[期限定义](https://home.treasury.gov/resource-center/data-chart-center/interest-rates/TextView?type=daily_treasury_yield_curve)。匿名 HTTPS GET 仅访问按月的两种平价曲线。`treasury.NewClient` 限有权自用的个人研究，以 `treasury`、`model.MethodOnline`、`admission.PersonalResearch` 明确选取。本机、本人控制的服务器和本人定时任务可用，保留来源、产品、期限和单位。原报仅在内存处理。长期留存、公开展示、转发和第三方资料须另核。

官方说明未给数字配额。建议按每日发布节奏低频查询，合并同产品同月所需日期和期限。SDK 不常驻、不安排调度。单客户端两个端点共用单并发，发送间隔至少一秒，每次查询只发一次请求。默认总时限 30 秒，响应上限 1 MiB，不自动重试、跟随重定向、抓取其他月份或调用全历史接口。多个客户端须自行协调出口。限流按服务端要求等待，拒权即停，重新核清允许的访问条件后恢复。

| 端点与准入键 | 原始产品 | 可请求的期限 |
| --- | --- | --- |
| `treasury.NominalEndpoint()`，`US / rate.treasury_par / day` | `daily_treasury_yield_curve`，美元名义平价曲线（CMT） | `1M`、`1.5M`、`2M`、`3M`、`4M`、`6M`、`1Y`、`2Y`、`3Y`、`5Y`、`7Y`、`10Y`、`20Y`、`30Y` |
| `treasury.RealEndpoint()`，`US / rate.treasury_real_par / day` | `daily_treasury_real_yield_curve`，通胀保值国债实际平价曲线（TIPS，R-CMT） | `5Y`、`7Y`、`10Y`、`20Y`、`30Y` |

两条曲线均由财政部根据市场报价构建。固定期限读数可能来自发布者插值，保留来源原报，不把它当作具体券成交收益率，SDK 不自行补点。参见[构建方法与时刻](https://home.treasury.gov/policy-issues/financing-the-government/interest-rate-statistics/treasury-yield-curve-methodology)和[收益率口径](https://home.treasury.gov/policy-issues/financing-the-government/interest-rate-statistics/interest-rates-frequently-asked-questions)。名义 CMT 按债券等价收益率解释，不含复利折算。美国东部时间通常约 15:30 取市场参考报价，通常至 18:00 可见，存在延迟。2021-12-06 起更换拟合方法，跨期比较应保留此变更。

### 调用和错误

相对 v0.1.0 新增两个入口。[示例](../../examples/treasury/main.go)默认只核对用途、月份与期限，不联网。满足个人用途后可任选一条执行。

```sh
go run ./examples/treasury -online 2025-02-18 2025-02-19
go run ./examples/treasury -online -real 2021-12-01 2021-12-06
```

- `treasury.Query.Dates` 指明同一自然月的美国日期，`Tenors` 使用 `rate.Tenor`。日期和期限都须明确且无重复。每个组合只读对应的原始期限字段。`BC_1_5MONTH` 表示一个半月，不能换成固定天数。`BC_30YEARDISPLAY` 不能填补 `BC_30YEAR`。
- `Observation.Curve`、`Field`、`Tenor` 保留原始产品和期限。`Currency=USD` 是标的币种，`Yield` 是 `model.UnitPercent`，`Raw` 保留原始小数位和负号。调用 `Yield.Convert(model.UnitRatio, nil)` 或 `Yield.Convert(model.UnitBasisPoint, nil)` 换算。4.41% 对应 0.0441 或 441 个基点，这是水平。较前一日变化多少个基点属于另一计算，须核对同一产品、口径和期限后再作差。
- `Date` 取 `NEW_DATE` 的日期部分，时区 `America/New_York`。XML 零点是日期载体。`FeedUpdated`、`EntryUpdated` 保留文档与条目更新时间，`Result.Meta.Collected` 是取数时刻。均不作为首次公布、定盘或单独生效时间。没有完整修订历史，不按该 XML 回放历史时点可知版本。
- `Record.Meta.Coverage.Dates` 与失败范围均按单日定位。无日期记录或显式空值为 `rate.ErrGap`，该日无期限字段为 `rate.ErrTenor`，均匹配 `model.ErrNotCovered`。不据此断定节假日或发布计划，真实零值保留。日期冲突匹配 `guanchao.ErrKeyConflict`，数值解析失败匹配 `ErrParse`。错误产品、月份或结构不能充当有效报价。意外出现下一页保留 `guanchao.ErrTruncated`。可用行与缺口同时返回时匹配 `ErrPartial`。拒权和限流分别匹配 `ErrUnauthorized` 和 `ErrRateLimited`。

### 开发核对与待验范围

2026-12-30（上海），Darwin arm64、Go 1.25.0、`GOWORK=off`、`CGO_ENABLED=0`。23:05:41、23:06:44 各按指定月核对一次 XML 结构。23:10:13、23:11:15 以独立工程本地替换接入开发树，每种曲线各取一次，逐令牌解析同一文件核对原值，另以有理数复算比率及基点。

| 产品、日期和对照项 | 观察 |
| --- | --- |
| [名义曲线 2025 年 2 月](https://home.treasury.gov/resource-center/data-chart-center/interest-rates/TextView?field_tdr_date_value_month=202502&type=daily_treasury_yield_curve)，14、17、18、19 日各查 1.5M、10Y、30Y | 文件有 19 个日期。14 日无 1.5M，17 日整日无记录。按官方说明 18 日才启用 1.5M，当日为 4.41%。8 条有效，4 处缺口 |
| [实际曲线 2021 年 12 月](https://home.treasury.gov/resource-center/data-chart-center/interest-rates/TextView?field_tdr_date_value_month=202112&type=daily_treasury_real_yield_curve)，1、6 日各查 5Y、10Y、30Y | 文件有 22 个日期。6 条均有效，1 日 5Y 原值 −1.55%，6 日 −1.58%。保留实际负数。两日分别位于拟合方法变更前与生效日 |

共 14 个原值和 28 次单位换算，未见差异。两份文件的 Atom 更新时间在 2026 年 11 月，明显晚于报价日。开发结果不代替无本地替换的真实个人服务器验收。

本人服务器随后用无替换独立模块 [59eab175313e](https://github.com/SisyphusSQ/guanchao-go/tree/59eab175313edcfcd59757207652af20a26527a7)、Go 1.25.0、Darwin arm64、关闭 CGO，2026 年 12 月 30 日上海 23:21–23:22 各取一次上述两表。名义曲线 12 项中 8 项可核，保留 4 项缺失。实际曲线 6 项可核。原数和两种换算均无差异。另见[次日开盘前的四项名义曲线复核](../workbench.md#preopen)，两次样本各自保留获取时间。

[人民币 LPR、Shibor 和回购定盘](../rates.md)继续由获权使用者提供资料。[中国货币网](access.md#s28)电子采集暂停，[中债曲线](access.md#s27)的产品、期限、后台自动化和存储权限待核。取得各自书面许可、发布日程及合规样本后，再按期限验证公告、适用日、变更、节假日及拒权场景。美国国债曲线不能补齐这些缺口。

# 交易时间与历史可见性

同一笔记录可以在周一夜间成交、归入周二的交易日，在周三才由用户采集。还原周二能知道什么，需要独立的公开时间证据。以下类型均来自 `github.com/SisyphusSQ/guanchao-go/v2/model`。

| 类型或字段 | 含义 | 约束 |
|---|---|---|
| `Date` | 公历业务日 | 用 `ParseDate` 或 `Validate` 核对 YYYY-MM-DD。合法值可直接排序。按日加减不跳过休市日。 |
| `Instant` | 来源报告的绝对时刻 | RFC 3339 带秒及已知偏移。文本与 JSON 保留原偏移及 0 至 9 位小数。拒绝未知偏移 -00:00 和超出纳秒的精度。用 `Time().Equal` 比较瞬间。 |
| `TradingTime` | 原始时刻、交易场所时区、交易日 | `LocalDate` 只换算当地自然日。夜盘归属由实际交易场次提供。 |
| `DateRange` | 业务日期闭区间 | 包含起止日，首尾相等表示单日。 |
| `TimeRange` | 绝对时间左闭右开区间 | 首尾相等为空。连续场次不重复边界。两种区间使用前均应 `Validate`，缺失和反向区间无效。 |
| `VersionTimes.Effective` | 业务事实生效日 | 先按问题选择业务日和事实键，可提前公告，也可事后披露。 |
| `Published` / `Revised` | 首次公开 / 本版本更正公开 | 以明确时刻 `At` 或披露日期 `Day` 加 IANA 时区 `Zone` 表达。首次版本的 `Revised` 为 nil。 |
| `Collected` | 采集时刻 | 可缺失。不参与公开先后比较，不作为发布日期补值。 |

使用显式 IANA 时区，例如 `Asia/Shanghai`。不接受空时区或 `Local`。同一时刻在纽约与上海可能落在不同日期。时钟回拨时重叠的本地时刻依靠原始偏移区分。Go 自带的时区数据作为缺少系统时区库时的后备。

## 核对首次公开时间

用 `original.Published.SameEvidence(revision.Published)` 判断修订记录和原版的首次公开时间依据是否一致。

- 两个确切时刻按绝对时间比较。`2025-04-18T18:00:00.000+08:00` 与 `2025-04-18T10:00:00Z` 一致，原始偏移和小数位数仍分别保留。
- 两个日期级记录须有相同的 `Day` 和 `Zone`。不同地区即使当天 UTC 偏移相同，也不能替换。日期与当天零点的确切时刻属于不同粒度。
- 任一方证据缺失、无效或粒度不同都返回 `false`。时间依据相同只证明这一项吻合。核对版本身份、原始字段和冲突时仍须按业务规则单独判断。

## 独立选择版本

下例使用合成时间。原版在 4 月 1 日收盘后公开，4 月 3 日收盘后更正。当天 14 点的视图仍只能读取原版。

```go
first, err := model.ParseInstant("2024-04-01T16:30:00+08:00")
if err != nil { return err }
fixed, err := model.ParseInstant("2024-04-03T17:00:00+08:00")
if err != nil { return err }

original := model.VersionTimes{
    Effective: "2023-12-31",
    Published: model.Publication{At: &first},
}
revision := original
revision.Revised = &model.Publication{At: &fixed}
cutoff := time.Date(2024, 4, 3, 6, 0, 0, 0, time.UTC)
i, err := model.LatestKnown([]model.VersionTimes{original, revision}, cutoff)
if err != nil { return err }
fmt.Println(i) // 0
```

调用前按证券、报表期间、合并范围等业务键分组并消除完全重复的版本。截止点包含实际发布时刻。`LatestKnown` 返回原切片下标，全部尚未公开时返回 `-1, nil`。两个不同版本在最新时刻并列，返回 `ErrVersionConflict`。业务生效与历史可见性分别筛选。

## 只有日期的披露

`model.Publication{Day: "2024-11-03", Zone: "America/New_York"}` 只表示该自然日内曾披露。该日有夏令时回拨，持续 25 小时。以 UTC 为截止点查询时结果如下。

| 截止点 | 严格结果 |
|---|---|
| 11 月 3 日 03:59:59 | 尚不可见 |
| 11 月 3 日 04:00:00 至 11 月 4 日 05:00:00 之前 | `ErrTimeUncertain` |
| 11 月 4 日 05:00:00 起 | 确认可见 |

无法区分同一天内哪个版本更晚时也返回 `ErrTimeUncertain`。不能凭遍历顺序选择，也不能在不确定时静默返回旧版。没有精确时间和有效的日期证据时保留缺口。涉及整日跳过等无法确认日界的情形也按证据不足处理。

[本地用例](../model/time_test.go)覆盖跨午夜、跨市场、夏令时、区间端点、当日更正及日期精度。可分别设置 `TZ=UTC` 与 `TZ=America/Los_Angeles` 在独立进程运行 `CGO_ENABLED=0 go test -count=1 ./model` 复核。

## 按来源判断可用时间

`v.VisibleAt(asOf)` 只核对公开版本。要回放某一来源在截止点能提供的资料，用 `v.AvailableAt(asOf, firstAvailable)`。第二个参数是来源首次提供**这一版**的时间证据，类型为 `model.Publication`。改版后须重新取证，不能沿用初版的上架时间。此判断不读取账户，不证明本人有权限或当时已经取得记录。

[跨市场示例](../examples/markets/main.go)中，同一只股票于北京时间 09:45:00 产生报价，09:45:01 公开。两家来源分别在 09:45:02、09:45:03 提供这一版。在 09:45:02 查询，只有第一家可用。即使本人到 10:00 才实际采集，也只把取得时刻填在 `Collected`，不改写两条来源记录。

- 两份证据都是确切时刻时，从较晚的时刻起可用，包含该时刻。资料提前送达也不能突破公开时间。
- 只知道日期时，分别按各自时区的整日范围判断。能确认任一事件尚未发生时返回 `false, nil`。两者均可确认时返回 `true, nil`。其余情况返回 `ErrTimeUncertain`，不补造当天零点。
- 缺少公开时间或来源可用时间，保留 `ErrTimeUncertain`。时区无效、时间形式冲突或更正明确早于首次公开时返回 `ErrInvalidTime`。没有渠道证据时仍可按独立的公开口径查询 `VisibleAt`，结果不能当作该渠道可用。

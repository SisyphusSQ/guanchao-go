# 场所交易日历

`calendar` 适用于用户合法取得的场所日历和场次。输入应说明适用市场、场所、IANA 时区、日期范围、获取方式和来源。交易日历确定市场开休市，个股停牌和行情缺报要用各自的证据。

## 选择交易日

以下为合成的跨年案例，使用 `github.com/SisyphusSQ/guanchao-go/v2/calendar` 与 `github.com/SisyphusSQ/guanchao-go/v2/model`，以及标准库的 `time`。给定 1 月 1 日休市安排，向后查询会得到 1 月 2 日。

```go
info := calendar.Info{
    Market: "CN", Venue: "XSHE", Zone: "Asia/Shanghai",
    Source: "my-schedule", Method: model.MethodCustom, Origin: model.OriginRaw,
    Dates: model.DateRange{Start: "2024-12-31", End: "2025-01-02"},
}
notice := model.Publication{Day: "2024-12-01", Zone: info.Zone}
cal, err := calendar.New(info, []calendar.Day{
    {Date: "2024-12-31", Status: calendar.Open, Published: notice, Version: "v1"},
    {Date: "2025-01-01", Status: calendar.Holiday, Published: notice, Version: "v1"},
    {Date: "2025-01-02", Status: calendar.Open, Published: notice, Version: "v1"},
})
if err != nil {
    return err
}
asOf := time.Date(2024, 12, 30, 10, 0, 0, 0, time.UTC)
day, err := cal.Next("2024-12-31", false, asOf)
if err != nil {
    return err
}
fmt.Println(day.Date) // 2025-01-02
```

- `Lookup(date, asOf)` 返回指定日截至查询时刻可见的安排。`Previous` 和 `Next` 的第二项为真时先看当天，否则从相邻自然日开始。查找遇到未知状态立即返回 [DayError](../calendar/calendar.go)，通过 `errors.As` 取出日期。
- `TradingDays(ctx, dates, asOf)` 只返回开市日，包含区间两端，按日期升序排列。调用 `cal.Register(client)` 后也可用 `guanchao.Query(ctx, client, calendar.Endpoint(), selection, request)` 查询包含已知休市日在内的逐日安排。选择的来源、方式与请求的市场、场所、时区必须匹配。自有日历使用自有标识，不能占用[内置来源](sources/admission.md)。
- `Published` 表示这份安排首次公开的时点。临时变更保留首次公开时间，补充 `Revised`、版本与依据。仅知道日期的披露在当天返回 `model.ErrTimeUncertain`。未来的调整不更改先前可知结果。没有修订关系的两份冲突安排不能根据输入次序或发布日期强行覆盖。
- 未发布标记不参与版本竞争。相同记录重复提供只计一次。日历保存构造时的副本，调用者可以独立使用和修改返回的日期、场次与披露记录。

## 为已有日历声明使用环境

`cal.Register(client)` 沿用本机 `Local`。当资料允许个人服务器、定时和离线使用时，可以直接登记原场所和日期范围，无须自行构造 `guanchao.Scope`。

```go
const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
client := guanchao.NewClient(guanchao.WithEnvironment(env))
if err := cal.RegisterFor(client, env); err != nil {
    return err
}
```

每份日历只登记其原有的场所、来源、获取方式和日期范围。[沪深北示例](../examples/cncalendar/main.go)对三所逐一登记。客户端要求的用途必须全部获准，缺少用途时查询返回 `model.ErrUnsupported`。越过日历声明范围时返回 `model.ErrNotCovered`，范围内缺日仍按下表判断。声明用途不授权下载，也不会启动定时任务。深交所原发文件继续使用 `calendar/szse` 的 `Result.Register` 和原准入条件。

## 缺口和场次

| 记录或错误 | 业务含义 |
| --- | --- |
| `Open` | 已确认当日安排交易，可单独缺失场次明细 |
| `Weekend`、`Holiday`、`Closed` | 来源明确标示的周末、节假日或其他休市，不根据星期自动生成 |
| `TemporaryClosure` | 有依据的临时全天休市。盘中临时调整应提供更新后的实际场次 |
| `ErrUnpublished` | 明确未发布，或查询时刻早于安排的公开时间 |
| `ErrGap`、`ErrOutside` | 声明范围内缺少日期、请求超出声明范围。可用 `model.ErrNotCovered` 一并识别 |
| `ErrConflict` | 场次重叠或可见安排矛盾，需要回到版本及来源核对 |
| `ErrSessions`、`ErrOutsideSession` | 开市但缺场次明细、给定时刻不在已知交易场次内 |

整个请求区间须落在日历声明范围内。区间内缺日时，结果保留其他已知安排并给出失败范围，连续缺日合并成一个闭区间。序列化后仍可从失败项的 `Object` 识别 `calendar.gap`（缺日）、`calendar.unpublished`（未发布）、`calendar.conflict`（安排矛盾）和 `calendar.publication`（公开时间不确定）。见[完整性处理](results.md)。所有日期都确知休市时，`TradingDays` 才能把该区间表示为完整空集。

场次 `Session.Period` 使用左闭右开的绝对时间区间。把开盘、连续交易、收盘、盘后和夜盘按实际起止分列，午休留空。先调用 `Day.SessionAt(at)` 判断某一时刻是否在场次内。需要保留来源偏移时，使用 `Calendar.TradingTime(date, instant, asOf)` 核对所属业务日，再调用结果的 `LocalDate()` 换算当地自然日。跨午夜、周末和节假日以实际场次归属为准。

## 对照范围

[本地契约测试](../calendar/calendar_test.go)覆盖跨年、临时休市、历史修订、日期精度不足、月内缺日、场次间休息、跨午夜和外部客户端选择。运行 `GOWORK=off CGO_ENABLED=0 go test ./calendar` 即可使用合成输入复核。

开发时另用独立消费模块手工整理深市 2026 年秋季安排。依据[交易规则第 2.3 节](https://docs.static.szse.cn/www/lawrules/rule/trade/current/W020260424690713155663.pdf#page=6)、[年度通知](https://www.szse.cn/disclosure/notice/t20251222_618087.html)和[节前公告](https://www.szse.cn/www/disclosure/notice/general/t20260917_622911.html)，按场所适用规则核对 10 月逐日状态、休市前后、午休和收盘边界。三个月开市日计数与[9 月](https://docs.static.szse.cn/www/market/periodical/month/W020261013583847054231.html)、[10 月](https://docs.static.szse.cn/www/market/periodical/month/W020261103554316222775.html)、[11 月](https://docs.static.szse.cn/www/market/periodical/month/W020261203327709758264.html)的事后月度统计分别相符。没有将该时段的规则固化到其他市场或日期。此对照只覆盖人工整理的输入。交易所原件解析、自动下载和其他场所的真实覆盖须独立核验。

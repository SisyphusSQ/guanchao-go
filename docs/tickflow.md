# TickFlow 沪深 A 股历史日线、周线和月线

[`tickflow`](../tickflow) 供有权使用数据的个人直连 [TickFlow 免费服务](https://docs.tickflow.org/zh-Hans/quickstart)，用于非商业研究。无需注册、开户、API Key 或付费。沪深日线及[完整历史周月线](stock-periods.md#tickflow)可在本机或本人控制的个人服务器定时查询。调用方须先确认用途、使用权限与[日线批次范围](daily-batch.md#tickflow)。服务商的[使用授权和数据口径](https://docs.tickflow.org/zh-Hans/faq)允许本人本机研究和发布统计汇总，禁止对外提供原始行情查询、分发或转售原始行情。

## 查询前核对

- 独立核实证券在查询期内的身份、上市范围和人民币普通股币种，再加入 `Config.ConfirmedCNY`。支持沪深 [A 股候选代码段](tdx.md)内的股票。六位代码保留前导零，不能仅凭后缀确定币种。`NewClient` 不接受北交所股票、基金、指数和其他品种。另见[北市股票原报](beijing-bars.md#tickflow)与[指数日线](index-history.md#tickflow)。
- 查询 2024 年元旦起、上海本地今天之前的历史记录。TickFlow 对沪深 A 股日线的成交范围说明从 2024 年起适用。官网给出的上市以来日线历史不能证明某只股票在任一日期都有记录。
- 原生周线按周一到周日，月线按自然月。请求起止日期必须覆盖完整的自然周期，包含两端的休市日期。使用同一交易所、`Asia/Shanghai` 时区且覆盖所选周期的[日历](calendar.md)。`AsOf` 不能在未来，所选周期应早于其上海本地日期。截止时刻用于判断窗口和选取日历版本，不证明当年能取得今天读取的同一版本行情。
- 只有确认整日不应有该证券的记录时才设置 `BarRequest.Halted`。开市、停牌、上市和缺报须分别核查，不能从缺行倒推休市或停牌。

| 调用 | 服务商周期 | 时间与可核实深度 |
|---|---|---|
| `stock.QueryDaily` | `1d` | 交易日。可传 `Expected` 核实所有应报日，未传时只知道上游实际返回的日期 |
| `stock.QueryBars` + `stock.Week` | `1w` | 样本标签为周期最后交易日，按 `EndLabel` 校验。上游未分别承诺每只股票的周线起点 |
| `stock.QueryBars` + `stock.Month` | `1M` | 样本标签为月内最后交易日，按 `EndLabel` 校验。上游未分别承诺每只股票的月线起点 |
| `stock.Aggregate(..., stock.Day)` | `1d` | 以日历核对参与记录，在调用方合成所选周线或月线 |
| 1、5、15、30、60 分钟 | 无 | 免费服务不含分钟数据，返回 `model.ErrUnsupported` |

## 使用示例

可直接运行[二月示例](stock-bars.md#免注册核对一个月)。下方另以一月说明调用方式。

假设 `cal` 为已独立核实的深交所日历，区间覆盖 2024 年 1 月 1 日至 31 日，1 日为元旦休市。以下片段需要导入 `context`、`net/http`、`time`、`github.com/SisyphusSQ/guanchao-go/v2` 及其中的 `admission`、`calendar`、`model`、`stock`、`tickflow` 包。两个调用各消耗一次匿名请求。

```go
func compare(ctx context.Context, cal *calendar.Calendar) (stock.BarResult, stock.BarResult, error) {
    id := model.InstrumentID{
        Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001",
    }
    tr := &http.Transport{}
    defer tr.CloseIdleConnections()
    c, err := tickflow.NewClient(tickflow.Config{
        Transport: tr, ConfirmedCNY: []model.InstrumentID{id},
    })
    if err != nil {
        return stock.BarResult{}, stock.BarResult{}, err
    }
    src := guanchao.Selection{
        Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch,
    }
    q := stock.BarRequest{
        ID: id, Calendar: cal, Period: stock.Month, AsOf: time.Now(),
        Dates: model.DateRange{Start: "2024-01-01", End: "2024-01-31"},
    }
    native, err := stock.QueryBars(ctx, c, src, q)
    if err != nil {
        return native, stock.BarResult{}, err
    }
    derived, err := stock.Aggregate(ctx, c, src, q, stock.Day)
    return native, derived, err
}
```

先检查错误及 `Result.Completeness`，再查 `Gaps`、`Pending`、`Conflicts`、`Duplicates` 和 `Result.Failures`。即使合成结果可用，也应逐条核对 `Inputs`、`Count`、`InProgress` 与 `Incomplete`。服务商直出标为 `tickflow / online / raw`，本机合成为 `stock.aggregate / compute / derived`，其 `Input` 记录日线出处。[周期查询说明](stock-bars.md)列出缺口、冲突和临时值的处理方法。

## 请求、边界和单位

- 固定向 `https://free-api.tickflow.org/v1/klines/batch` 发起单跳 GET。按[批量接口文档](https://docs.tickflow.org/zh-hans/api-reference/k线数据/批量查询-k线数据)每次仅传一只 `symbols`，校验响应只含同一代码。显式 `adjust=none`，明确选择未复权。起止毫秒分别为上海首日零点与末日次日零点减一毫秒。
- 按自然日、周、月数量加一设置 `count`，为完整区间多留一行以识别异常截断。服务商单次上限为 10000，无续页。请求超限或响应触顶会报告 `stock.ErrSourceLimit`。返回较少时仍需按实际交易日历查漏。
- 日线或原生周月线返回正好达到 `count` 时，保留可核实的有效行并报告 `guanchao.ErrTruncated`，不会因丢弃坏行而误认末页。空 `data` 对象未给出所选证券，返回 `model.NotCovered`。完整空表须有对应证券键及长度为零的全部七列。
- 按出口 IP 每分钟最多 60 次。同一客户端所有粒度共享单并发、至少一秒间隔，不自动重试。多个客户端、进程与同出口其他使用者须共同控制用量。注入的传输应可信、只做单跳、不添加凭据、不记录响应正文。
- 收到的时间标签须为上海零点。上游对周月按自有日线生成，SDK 以其直接提供的周期作为原生输入。标签必须落在日历和已确认停牌所确定的最后应报日，日期不匹配报告对齐错误或缺口。没有上游明确的定稿字段，统一返回 `stock.Provisional`。
- 开高低收为人民币元，成交量为手，每手折算 100 股，成交额为元。十进制直接解析，保留来源精度。服务商列明 2024 年以来日线含开、收盘集合竞价、连续竞价及大宗交易，不含盘后固定价格交易。服务商提示部分零股可能舍弃，金额精度为 0.01 元。跨来源核对保留实际差异，不将另一来源的量强行取整。
- 拒权、限流、超时或传输中断由公共 HTTP 层分类。响应非预期、错误证券、缺列、数组错位或不可定位时间戳时整批拒收。可定位的坏行保留日期、字段和错误，其他有效行可用。已收到但不可用的日线以 `stock.ErrInvalidDailyRow` 与缺日区分。不得把错误原文、网址参数或原始行情作为公开诊断。
- 列结构异常的 `Failure.Object` 从 `response` 细分为 `response.open`、`response.timestamp` 等。处理端须兼容 `response` 整体和 `response.` 前缀。单行错误仍用原列名。证券内无关增列可忽略。当前七列协议未协商单位覆盖，若新增非空 `volume_unit`、`amount_unit` 或 `price_unit` 声明，先暂停整批并[核实口径](stability.md#drift)。不根据量级猜测新倍率。

## 真实验证范围

新样本见[跨年、春节短周、跨月及未完周期](stock-periods.md#真实样本和缺口)。下表保留原有记录。

2026-12-30，外部 Pure Go 1.23.0 工程、关闭 CGO。通过公开 SDK 在线入口分别调用原生周期和日线合成。对响应原始数字在内存按精确有理数独立复算首开、最高、最低、末收、股数与金额，核对原生映射保真、日线合成算法和同源两种结果。每项分母 6 均为这六个量价字段，不对差值使用容差。

| 标的 | 周期 | 末端交易日 | 日线行数 | 原生保真 | 合成与独立复算 | 同源原生与合成 |
|---|---|---|---:|---:|---:|---:|
| 平安银行 000001.SZ | 2024 年 1 月 | 1 月 31 日 | 22 | 6/6 | 6/6 | 6/6 |
| 平安银行 000001.SZ | 1 月 1 至 7 日 | 1 月 5 日 | 4 | 6/6 | 6/6 | 6/6 |
| 浦发银行 600000.SH | 1 月 1 至 7 日 | 1 月 5 日 | 4 | 6/6 | 6/6 | 6/6 |

三组均无缺口和冲突，保留临时状态。另查 000001.SZ 的 1 月 1 至 28 日，原生周线返回四行。对同一窗口的两次独立日线请求均在收到 HTTP 响应前中断，第二次定位为 `EOF`，未完成这组批量接口配对。没有调用分钟接口。样本结论不保证其他期间、标的、服务可用率或不同供应商之间的一致性。

日期采用[深交所](https://www.szse.cn/disclosure/notice/t20231226_605108.html)和[上交所](https://www.sse.com.cn/disclosure/dealinstruc/closed/c/c_20231226_5733941.shtml)的 2024 休市安排。证券身份、上市与币种依据见[平安银行年报](https://static.cninfo.com.cn/finalpage/2015-03-13/1200694563.PDF#page=111)、[浦发银行半年报](https://static.cninfo.com.cn/finalpage/2024-08-20/1220912087.PDF#page=1)和[浦发银行上市说明](https://static.cninfo.com.cn/finalpage/2019-03-26/1205938654.PDF#page=117)。[包内测试](../tickflow/contract_test.go)使用自编数据和内存传输，执行 `go test ./tickflow` 不查询行情服务。

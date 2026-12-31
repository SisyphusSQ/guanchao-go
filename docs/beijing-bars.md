# 北交所 A 股原生日线、周线和月线

<a id="tickflow"></a>

## TickFlow

使用 [免费历史行情](https://docs.tickflow.org/zh-Hans/quickstart) 前核对[使用授权与数据口径](https://docs.tickflow.org/zh-Hans/faq)。仅供已获权的本人非商业研究。本人设备和个人服务器可单跳直连，允许按同一用途定时采集。按出口 IP 合计每分钟至多 60 次。客户端单并发、发送间隔至少一秒、不重试。其他客户端与进程共用出口时，由调用方统一分配额度。只发布允许的统计汇总，禁止转发或转售原始行情。示例只在内存中读取，不授权集中留存或再分发。

`tickflow.NewClient` 沿用沪深范围。`tickflow.NewBeijingClient` 用空的 `Config.ConfirmedCNY` 和独立的 `[]tickflow.BeijingSeries` 声明每只北市股票。

- 逐券核实人民币普通股、[场所代码与实际生效时间](historical-daily.md#moneytree)。只接受 2025-10-09 起有效的六位 920 代码。不能把切换日当所有新股的上市日，不能代入旧码或拼接切换前数据。以 `Reference` 标明本次核对依据。
- 同一证券分别声明 `stock.Day`、`stock.Week` 和 `stock.Month` 中需要的周期。每个周期的不同有效区间不得重叠，查询须落在其中一个区间内。日期范围只声明身份与口径的适用期，不能据此推断有行情。
- `Reference`、`UnitReference` 只填公开依据编号，1 至 40 位，以英文字母或数字开头，还可包含下划线、点和连字符。依据原文由调用方自行核实与管理。

## 读取原数

调用 `guanchao.Query(ctx, c, tickflow.BeijingBarsEndpoint(), selection, q)`。使用 `tickflow.Source`、`model.MethodOnline`、`admission.PersonalResearch` 和 `stock.BarRequest`，按 `1d`、`1w` 或 `1M` 读取未复权原价。每次只查一只股票和一个周期。上海时区，日期闭区间，必须早于 `AsOf` 所在的本地日期。`AsOf` 不得在未来，只选用当时可见的交易日历。原报是当前回查的版本，未证当时已发布，均标记 `Provisional`。采集时刻见 `Meta.Collected`。

- 完整自然周从周一到周日，完整自然月从一号到月底。用北市日历及调用方有依据的全天停牌 `Halted` 核对应报日。`Window` 保留自然区间，`Date` 是末个应报交易日，来源标签须为该日上海零点。不能用盘中临停排除整天。
- 若 `Halted` 与已公布的休市日矛盾，`BeijingBarsEndpoint` 排除该日或包含它的原生周、月，仍返回其他可用窗口。检查 `Failures` 中 `calendar.halt` 的日期及 `calendar.ErrConflict`。缺少日历证据时保留日历错误。标准化后的[股票周期查询](stock-bars.md#时间边界)可借助 `Incomplete` 保留受影响的记录。
- 逐日或逐周期检查 `stock.ErrBarGap`、`stock.ErrBarAlignment` 和 `stock.ErrBarConflict`。冲突标签不选行。字段损坏定位到原标签日期，其余有效期间仍可读取。查询加一个计数位检查来源触顶，遇 `guanchao.ErrTruncated` 不推断完整。无续页，须先核实失败原因再主动缩短区间。拒权或限流即停。
- 确认代码且七列均为空，只在没有应报日时构成完整空集。来源只给空对象为 `model.ErrNotCovered`。其他代码、列数不齐或越界时间均不能安全对齐，整次响应无效。
- 四价为人民币元每股。未证量额单位时仍保留 `Volume.Number` 和 `Amount.Number`，`Unit` 留空，`Lot` 为 nil。出现可用行时结果为 `model.Partial`，`errors.Is(err, model.ErrUnitMismatch)` 为真，另须逐项看 `Failures`。不得将原数直接代入以股和元计的行情。

## 已取得独立单位依据时

按证券、有效区间及周期分别提供 `UnitReference` 和以下各项。单位依据变化时须分段并变更编号。SDK 不从其他周期或其他股票继承。

| 字段 | 允许值 |
| --- | --- |
| `VolumeUnit` | `model.UnitShare` 时 `SharesPerLot` 为零，`model.UnitLot` 时须给出已核实的正整数每手股数 |
| `AmountUnit` | `model.UnitCurrency`、`model.UnitThousand`、`model.UnitTenThousand`，分别为元、千元、万元 |

这样方可用对应证券的 `stock.QueryDaily`、`stock.QueryBars` 标准化。版本在 `tickflow.Version` 后加 `.bj.` 和单位依据编号。日线合成使用 `stock.Aggregate(..., stock.Day)`，仅要求日线单位有证，未完窗口和输入缺口按[周期规则](stock-periods.md)处理。原生周月线不能代替日线做裁切。即使量额单位已证，跨来源比较仍须核对统计范围与修订时刻。

## 示例与核对范围

[示例](../examples/beijingbars/main.go)默认离线显示计划开市天数。确认本人权限、出口额度和[示例身份](historical-daily.md#moneytree)后，第二条命令才发送一次请求。可将 `week` 改成 `day` 或 `month`。

```shell
go run ./examples/beijingbars
go run ./examples/beijingbars -personal-research -period week
```

2026-12-31 在本人 Darwin arm64 服务器用独立 Go 1.25.0 工程、关闭 CGO、使用开发中本地模块，按 `Server | Scheduled` 非交互查询 `920000.BJ`，共三次匿名 GET。2025-11-01 至 2026-11-30 得 262 日、13 个月，完整自然周取 2025-11-03 至 2026-11-29 得 55 周。原生四价与量额同独立 JSON 解码逐项一致，共 1,980 项。按交易日排序，在内存按首开、最高、最低、末收和量额求和独立复算，68 个周月窗口的 408 项与同源原生值相符。三种周期均报告单位未证。

另用同一证券同一期间的 MoneyTree 标准量额核对。周成交股数与 TickFlow 原报量之比约 99.9942 至 100.0041，月比约 99.9981 至 100.0019。68 个窗口中，原报量乘 100、原报额按元直接比较，分别均无一精确相等。不能由比值指定每手数量，也不能据此认定两方统计范围一致。仍须取得北市量额定义、有效日期和统计范围依据。

上海时间 2026-12-31 00:55，在同一台个人服务器用独立远程模块 [2a04ad306a12](https://github.com/SisyphusSQ/guanchao-go/tree/2a04ad306a1212e4cabaafaad8ac2dd35a7b6084)、Go 1.25.0、CGO 关闭、无本地替换，按 `Server | Scheduled` 另查同一标的和区间。TickFlow 三次请求各取得 HTTP 200，原数 1,980 项和[同源周月复算](stock-periods.md#个人服务器无替换复核) 408 项均相符。三个周期仍全部返回部分结果，未发现截断或日历缺口。本次没有重新比较 MoneyTree 的量额。

### 第二只北市股票

上海 2026-12-31 09:25:08 至 09:25:14，个人服务器以 Go 1.27.5、Darwin arm64、CGO 关闭、无替换模块 [c020306e1b07](https://github.com/SisyphusSQ/guanchao-go/tree/c020306e1b07a17976fcbaa4832121667be0d2e1)，按 `Server | Scheduled` 非交互查询[万达轴承](historical-daily.md) `920002.BJ`。同一出口三次串行匿名 GET，HTTP 200，无退避。四价均为人民币未复权原价。六列核对开高低收和原报量额，日线复算采用首开、最高、最低、末收及量额分别求和。

| TickFlow 原生周期 | 自然区间 | 行数 | 独立解码相符项 | 由同源日线复算相符项 |
| --- | --- | ---: | ---: | ---: |
| 日 | 2025-11-01 至 2026-11-30 | 262 | 1,572 | 不适用 |
| 周 | 2025-11-03 至 2026-11-29 | 55 | 330 | 330 |
| 月 | 2025-11-01 至 2026-11-30 | 13 | 78 | 78 |

56 个自然周中，2026-02-16 至 22 日整周休市，无周线。其余包含 9 个短周和 10 个跨月周，二者可重叠。跨年周的末个应报日为 2025-12-31，春节后首周为 4 个交易日。未发现缺日、错位或触顶。三个周期均仅因单位未证返回 `Partial`。两只股票分属不同模块版本，同源原数重算相符不证明标准化量额、跨源一致或历史时点的定稿版本。

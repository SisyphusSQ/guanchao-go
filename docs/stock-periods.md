# 历史周月线与未完周期

`stock.QueryBars` 读取来源直接报告的周期，`stock.Aggregate(..., stock.Day)` 用同一来源的未复权日线合成。分别请求，不会在原生线未覆盖时改查日线。原生表示来源直接发布这条记录，服务商也可能依据自己的日线计算。

## 按交易日核对窗口

[示例](../examples/publicbars/main.go)默认不联网。以下命令均假设使用者已核对来源条件、000001.SZ 当期身份和人民币币种，并有权进行个人研究。前三项各请求一次日线和一次原生线，最后一项只查日线。在本人控制的服务器定时任务中另加 `-scheduled`。程序只执行一次。

```sh
go run ./examples/publicbars -research -sample month
go run ./examples/publicbars -research -sample year-end
go run ./examples/publicbars -research -sample spring
go run ./examples/publicbars -research -sample running
```

- `month` 默认核对 [2024 年 2 月](stock-bars.md#免注册核对一个月)的 15 个交易日。`year-end` 核对 2024-12-30 至 2025-01-05，元旦休市，共 4 日。`spring` 核对 2025-01-27 至 02-02，只有 01-27 应报。
- `running` 取 2025-01-08 上海时间 08:00 已结束的两天。请求区间为 01-06 至 01-07，`Window.Dates` 仍是 01-06 至 01-12。只回算当前可取的历史版本，不能证明当时已经取得这些修订值。
- 示例使用 [cn.Plan](cn-calendar.md)。自然周从周一到周日，月按公历。日历必须覆盖首尾完整周期，按 `AsOf` 选择可见版本。只将有证据的整日停牌填入 `Halted`，不从个股缺报推定休市。临时调整、上市范围和历史证券身份须独立核实。

| 检查 | 含义 |
| --- | --- |
| `Result.Meta`、`From`、`Input` | 原生为来源名、`raw` 和原周期。合成为 `stock.aggregate`、`derived`，`From=stock.Day`，原日线出处与实际采集时间在 `Input` 或逐行元数据 |
| `Bar.Window`、`Date`、`Inputs`、`Count` | 名义周期、日期标签、实际输入及参与数。合成首开、最高、最低、末收，逐行换为股和元再精确加总。缺末日时日期标签不能证明该日有值，须查参与行 |
| `InProgress` | 按日历、已知整日停牌与截止时刻，仍有场次未结束。未开始的日期不算缺报。日历失败时不能凭此字段判断收市 |
| `Incomplete` | 已知有缺口、截断或失败范围。与进行中可以同时为真。只保留有效输入，不能作为整周、整月数值 |
| `Status` | 进行中、输入有缺口或来源没有明确最终值时均为 `Provisional`。已收市且取数完整也不保证定稿 |

已开始但被裁掉的应报日导致 `stock.ErrBarBoundary`，已结束却缺日导致 `stock.ErrBarGap`。合成可保留部分值，核对 `model.ErrPartial`、`Failures`、`Gaps`、`Pending`、`Conflicts` 和 `Duplicates`。整周休市不补零。内置历史日线没有盘中截止点，输入末日必须早于 `AsOf` 的上海当地日期，不能取当日盘后值回填。更多细节见[周期查询](stock-bars.md)。

从 v0.1.0 升级时，`stock.Bar` 新增 `InProgress`，非具名结构字面量应改成具名字段。JSON 在该字段为真时才写出，旧快照没有记录进度，不能据此推断已经收盘。

<a id="tickflow"></a>
## TickFlow 原生与合成

2026-12-30 按[免费接口说明](https://docs.tickflow.org/zh-Hans/quickstart)、[批量请求](https://docs.tickflow.org/zh-hans/api-reference/k线数据/批量查询-k线数据)、[数据使用授权](https://docs.tickflow.org/zh-Hans/faq)和[后台准入](sources/m2-access.csv)核对，周月路径审查版本为 `2026-12-30.16`。仅本人非商业研究，声明 `admission.PersonalResearch`，支持 `Local`、本人控制的 `Server` 及 `Scheduled`，无离线联网、代查、再分发或转售。个人研究库存储限本人控制的本地设备，不推定其他云端留存权。按共享出口 IP 每分钟最多 60 次，拒权、配额和限流应停止调用。

沪深人民币 A 股自 2024-01-01 起。原生 `1w`、`1M` 只接收早于截止日的完整自然周期，日线 `1d` 可合成未完窗口。使用 `adjust=none`，原生标签须为末个应报交易日的上海零点。按手和元对照沪深日线，一手按 100 股。日线口径与期间精度限制见 [TickFlow](tickflow.md)。不同周期的金额及零股处理可能有差异，不修平。

[北市原生周期](beijing-bars.md#tickflow)需使用独立客户端。未证单位时只提供原数，不能直接参与标准化合成。原生日、周、月的单位须分别确认，周月口径不从日线继承。

从 v0.1.0 升级时，空 `data` 对象未给出证券身份，返回 `model.NotCovered`。完整空集须有对应证券的七个空列且日历无应报日。恰到 `count` 的响应保留可验证的原生行并报告 `stock.ErrSourceLimit`、`guanchao.ErrTruncated`。超出上限或列错位按协议错误处理。

## MoneyTree 日线合成

[日线范围与额度](daily-batch.md#moneytree)适用于本机及本人控制的个人服务器，按标的读取原价文件，使用 `ByDate=false`。北市仅限 2025-10-09 起已确认在各自代码有效期内的 920 证券。手、千元分别按 100 股、1,000 元换算。没有从该路径取得原生周月线，不与 TickFlow 混合。

## 真实样本和缺口

2026-12-30 上海时间，在 Darwin arm64 以独立 Go 1.25.0 工程、本地替换、关闭 CGO 调用。按内存中原始 JSON 或 CSV 的十进制数字，以有理数独立核对每个窗口的四价、股数、金额。仅记录统计。全部返回的价格记录均未明确最终定稿。

| 来源和标的 | 样本及结果 |
| --- | --- |
| TickFlow 600000.SH、000001.SZ | 各 6 周覆盖 2024-12-30 至 2025-02-09，参与日数依次为 4、5、5、5、1、3。各 3 月覆盖 2024 年 12 月至 2025 年 2 月，分别为 22、18、18 日。18 个原生窗口与原始响应、18 个合成窗口与独立复算、同源两种周期互比各 108/108 相符 |
| TickFlow 边界 | 沪市截至 2025-01-08 盘前的周线有 2 日，深市截至 01-27 盘前的月线有 17 日，均在进行中。沪市从 2024-12-31 起截掉周一保留 3 日并报告部分结果。这三窗 18/18 相符。深市 2026-02-16 至 22 日整周休市，原生响应空对象，未覆盖 |
| MoneyTree 920000.BJ | 2025-12-29 至 2026-03-01 共九个自然周，春节整周休市无记录，余下八周有值。2025 年 12 月至 2026 年 2 月三个月各 23、20、14 日。另核 2026-01-14 盘前未完周和月，分别有 2 日和 7 日。合计 13 窗，78/78 相符 |

以上仅为本机样本。拒权、触顶、缺日和当日回放另见[离线测试](../tickflow/periods_test.go)与[缺口测试](../tickflow/contract_test.go)。尚需无本地替换的独立工程在个人服务器逐路径核对。北市原生周月、未提供的修订历史和其他标的停牌区间没有由这些样本证明。

### 个人服务器无替换复核

2026-12-30 夜间用独立工程 [342f333c782b](https://github.com/SisyphusSQ/guanchao-go/tree/342f333c782be90ce3f3709c612ac295bd1e46cb) 复核上表范围，TickFlow 的 234 项、MoneyTree 的 78 项与原报或独立复算相符。截首日的沪市周线仍为部分结果，深市整周休市的空对象仍为未覆盖。未完窗口使用回查时取得的版本裁剪，不证明当时可见。

2026-12-31 凌晨另以 [2a04ad306a12](https://github.com/SisyphusSQ/guanchao-go/tree/2a04ad306a1212e4cabaafaad8ac2dd35a7b6084) 对照[北市原报](beijing-bars.md)。日、周、月合计 1,980 项与独立解码相符，68 个周月窗口的 408 项与同源日线复算相符。三种周期均因量额单位未证而保留部分结果。当天 08:38 另核[沪市单券停复牌](reconciliation.md#halt-window)期间的 12 根原生周线、3 根原生月线及同源日线合成结果。

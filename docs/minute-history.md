# 按历史交易日读取股票分钟线

选择 [历史分钟示例](../examples/minutehistory/main.go)的 `stock.MinuteHistoryEndpoint()`，能力为 `stock.reported_minute_history`。它取指定上海日期的一只人民币股票、一个周期，区别于[最新交易日分时](stock-minutes.md)、[逐笔成交](reported-trades.md)和[固定档案及本地合成](minute-sessions.md)。三个入口没有自动替换关系。

<a id="tickflow"></a>
## TickFlow 账户产品

2026-12-31 核对[批量 K 线](https://docs.tickflow.org/zh-hans/api-reference/k线数据/批量查询-k线数据)、[周期说明](https://docs.tickflow.org/zh-Hans/faq)、[接口授权](https://docs.tickflow.org/zh-Hans/api-reference/introduction)和[账户边界](sources/m2-accounts.md#tickflow)。匿名服务没有分钟权限。请持有人核实 Pro 或相应加购产品，特别是沪、深、北具体证券、历史深度、实际可用周期、后台权限、留存及剩余额度。套餐调查中的一年不能保证覆盖所选日期，也不能推定北市所有股票均有数据。未获权时只运行离线检查。

- `tickflow.NewMinuteHistoryClient` 把 `Confirmed` 中的每个 `stock.MinuteHistoryRequest` 绑定到一个确切请求。仅选已确认在市身份和币种的交易日。上海当日及以后不查询。`guanchao.Check` 只核对公共请求和准入，实际取数前另核对允许清单，不在清单内不会传输。
- 使用 `admission.PersonalResearch`、`model.MethodOnline` 和来源 `tickflow`。仅本人非商业研究的本机或本人服务器，可按账户许可显式指定 `Server | Scheduled`。只在本次内存中使用原数，未确认其他留存、展示、分发或转售权。不得代查、共享或将凭据交给第三方。
- 每次 GET `https://api.tickflow.org/v1/klines/batch`，凭据只进 `X-API-Key`，单券 `symbols`，`adjust=none`。上海日期首毫秒至次日零点前一毫秒，`count` 取当日总分钟数再加一，最多一次，无自动续取。单客户端单并发、至少六秒间隔。账户总限额、历史档位与跨客户端配额由调用方按实际较严条件管理。拒权、失效、限流或额度不足时暂停该路径，核对产品和等待条件后再手动恢复。

## 选择周期

| 请求周期 | 来源提供的算法口径 | SDK 行为 |
| --- | --- | --- |
| `1m` | 基础一分钟 | 读取原报，`From == Period` |
| `5m`、`15m`、`30m`、`60m` | 供应商按一分钟聚合 | 直接请求对应周期。`From == stock.Minute1` 与 `Period` 分列，不在 SDK 重算 |

`OriginRaw` 表示直接接收该产品的行。它与供应商是否计算过该行是两件事。按时间戳与开高低收、成交量、成交额七个紧凑列核对。账户原报结构仍待实证，不能据此断言起止标签、覆盖时段、量额单位或最终版本。未复权是请求值，响应明确冲突时拒绝。不要把日线的手和元套用到分钟线。

## 复核与异常

`ReportedMinuteBar` 内含请求身份、证券原码、上海日期、周期、来源结构版本、毫秒标签 `At` 及实际接收 `Received`。开高低收与量额按十进制保留，真实零量不当缺报。缺单位和端点依据时同时给出有效记录与 `ErrPartial`、`ErrUnitMismatch`、`ErrTimeUncertain`。没有最终值或历史首次可知时间的证明，不能据此重放历史发布。

- 空 `data` 对象报 `ErrNotCovered`。只有所选证券键下七列全为空数组，才报告该请求返回完整空表。这不证明停牌、休市或上市状态。证券、明示周期或复权冲突、列不等长、单位声明变化拒绝整批。数量触顶另报 `ErrTruncated`，超出请求上限按协议错误处理。
- 混入别日、不在整分钟、量价非法的行独立失败。同标签冲突行全部隔离，保留其余行和原顺序。按 `Result.Failures` 查看行与失败范围，不用零填空或据此判定停牌。
- 获得来源标签方向和覆盖证据后，用 `stock.AlignMinuteHistory` 按场所日历复核。限连续交易与紧接的收盘竞价构成同一分桶的口径。常规日的小时线分为 09:30–10:30、10:30–11:30、13:00–14:00、14:00–15:00。不能整分的场次报 `ErrBarAlignment`。右标签的独立 09:30 行单列，左标签的 09:30 归第一根。午休、盘后和偏移行留在 `Unplaced`。每个 `Rows` 下标对应原记录，`-1` 表示没有唯一有效行。对齐后仍保留原始错误。

## 独立调用

```sh
go run ./examples/minutehistory
go run ./examples/minutehistory -period 60m -date 2026-07-01
```

默认离线，使用沪市 600000。核实当日权益和用途后才在本人环境提供 `TICKFLOW_API_KEY`，加 `-online -server` 发一次请求。只有已独立核实标签方向及上述连续分桶时才给出 `-label start` 或 `-label end` 及 `-reference` 公开依据编号。示例保留未覆盖时的非零退出，输出仅含统计。

当前只完成受控协议与场次核对。恢复真实验收需要本人已授权的账户、实际日期区间、五个周期与各场所样本，逐项比对时标、量额、午休、收盘竞价和缺报。此前[北市 819 个缺口与量额复查](minute-sessions.md)属于另一独立档案，仍须解释。

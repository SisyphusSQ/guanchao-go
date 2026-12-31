# 股票当日分时

需要指定历史日期与周期时，另查[历史分钟账户产品](minute-history.md)。

`stock.IntradayEndpoint()` 的能力名为 `stock.reported_intraday`，一次查询一只本人已核实上市身份和人民币币种的沪深北股票。两个在线产品分别要求用户已有账户和产品权限。SDK 不代为注册、试用、购买或续费。没有权限或预算时只做离线检查。

## 独立调用

[示例](../examples/stockminutes/main.go)默认用沪市 600000。前两条命令只核请求，第三条只有在本人已持对应权益、获准在本人服务器使用且剩余额度足够时才能运行。示例在线时才从环境读取所选产品的 Key。不要将 Key 写入命令行、查询参数或日志。

```sh
go run ./examples/stockminutes
go run ./examples/stockminutes -source ashareapi -days 5
go run ./examples/stockminutes -source tickflow -server -online
```

使用 `guanchao.Query`，显式选择来源、`model.MethodOnline` 和 `admission.PersonalResearch`。只在本人设备或本人控制的服务器作非商业研究，可显式选择 `Server | Scheduled`，共同遵守[账户条件](sources/m2-accounts.md)、[产品边界](sources/m2-access.csv)与总额度。只做当次内存处理，未授权长期建库、共享或转发。拒权、限额、失效或权限变化即停，不切换到另一产品或[历史分钟档案](minute-sessions.md)。

<a id="tickflow"></a>
## TickFlow

`tickflow.NewIntradayClient` 使用 `StockAccountConfig`，只向 `ConfirmedCNY` 允许的股票和对应的单券分时地址发送请求。需要本人 Pro 或对应日内分时权益。示例读取 `TICKFLOW_API_KEY`，用 `X-API-Key` 头。每次一只、单并发、间隔至少六秒，仍须按实际套餐在调用方统筹本人账户全部请求。

- [接口清单](https://docs.tickflow.org/llms.txt)及[OpenAPI](https://docs.tickflow.org/zh-Hans/api-reference/openapi.json)的 `/v1/klines/intraday` 返回最新交易日的紧凑列。仅允许 `Days=1`，固定 `period=1m`，不传日期和数量。早盘或非交易日可能仍是前一交易日。用上海当地日期核实，日期落后时仍保留原报及时间缺口。
- `MinuteClose` 表示 `Price` 取该分钟 K 线的收盘列。另留开、高、低、毫秒标签、整数成交量和十进制金额。未声明证券回显时 `Echoed=false`。列长不一、混入不同日期或明确错码时拒绝整批，单行坏值和未来标签按行报告。
- 协议未在该响应中逐项确认时间标签位置、复权口径、盘中更新方式、量额单位、累计规则、均价、完整场次和传输延迟。不能沿用匿名日线的手数与元金额，也不能用分钟收盘价代替最新一笔或均价。账户报价、盘口和推送权限分别确认。

<a id="ashareapi"></a>
## AShareAPI

`ashareapi.NewAccountClient` 仅显式选择产品 `StockMinute` 时可用。本人标准或以上账户须获该市场的分时权限。示例读取 `ASHAREAPI_KEY`，通过 Bearer 头发送。单客户端每分钟最多 120 次，可加严。按[分时说明](https://ashareapi.com/docs/endpoints/minute/)核实返回条数计费，一只 241 条约计 121 次，五日档可能更多，请求数不代表可用余额。单券代码限[已核实沪深股票范围](tdx.md)和本人确认的北市 920 代码，不能用代码段推定在市状态。

- `Days=1` 可只有 `HHMM`，此时保留原始 `Clock`、空 `Date`、空 `At` 和时间缺口。需要交易日可独立选择 `Days=5`。五日档中无日期的记录隔离，其他日期或条数没有完整性承诺。不会自动发第二次请求。
- `PointPrice` 表示每分钟点价。成交量是累计原数，金额只有来源明示的 15:30 末点按当日累计处理，其余留空口径。北市不取金额。日间 15:00 与盘后 15:30 的点分别保留，不从两点相减推导每分钟成交。量额单位和均价未证。按[时效调查](sources/m2-quality.csv)视为延迟产品，具体延迟未知。缓存陈旧、降级和等待提示独立保留。
- 股票、指数、ETF 和板块的账户分时共用这项规则。若 `data` 为对象或返回天数超出请求，先用 `errors.Is(err, model.ErrProtocol)` 核对协议错误。若同一响应还明确限流或要求等待，错误同时匹配 `model.ErrRateLimited`，`QueryBatch` 将其余请求标为 `guanchao.ErrBatchStopped`。普通格式错误本身不会触发限流。

## 按接收日核实场次

先读取 `Records` 和 `Failures`。两个产品的 `minute_coverage` 和 `quantity_units` 均为尚未证实的缺口，故即使有报告也应处理 `model.ErrPartial` 与 `model.ErrUnitMismatch`。完整空集不能由空对象或空响应推定。无凭据、拒权、等待和来源未覆盖各按返回错误处理。公开示例保留部分错误并非零退出。

独立确认标签位置和场次后，向 `stock.AlignIntraday` 传入该次响应、[交易所日历](cn-calendar.md)与 `MinuteTerms`。示例可通过 `-label start` 或 `-label end` 以及 `-reference` 的公开依据编号核对连续交易与收盘竞价。开盘竞价、盘后等其他时段须另核产品和证券资格，再显式加入 `Sessions`。场所日历不能证明个股实际成交，临停日也不能用零价或上一点前填。

- 取 `Received` 当时可见的日历版本。日期不明、过往日期及无法归位的记录分别见原报、`Earlier` 和 `Unplaced`。保留实际午休断点。结束标签下 09:30 单列不会塞入 09:31 第一根，也不自动归为开盘竞价。
- `Slots` 只描述已开始的预期分钟。用每项 `Period` 跨次对齐，`Row` 指回对应响应的原始记录。负一下标表示无唯一可用价格，不能画成零。重复标签不选胜者。只把已结束的缺点计入 `Missing`，`InProgress` 标记尚未结束的末点。相同标签在新响应可更新，两份数据按接收时刻各自保留。
- 相较 v0.1.0 增加独立入口，既有历史、盘口和分笔入口不变。已用受控响应核对三地代码、时段、日期缺失、错列和账户隔离。尚无本人账户实盘证据。恢复时应先确认账户许可、单位、标签位置和按条预算，再以无替换独立工程在个人服务器对同券上午、下午和盘后逐次留存允许的核对摘要，核时效与动态末点，检查拒权后停发及获权恢复。

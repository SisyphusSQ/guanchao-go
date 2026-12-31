# 单股五档盘口

`stock.ReportedBookEndpoint()` 的能力名是 `stock.reported_book`，一次请求只读一只本人已核实身份和人民币币种的股票。与 v0.1.0 的 [盘口窗口](stock-intraday.md) 分开，旧入口保留不变。本页不提供逐笔委托、排队顺序或从连续推送重建订单簿。

[示例](../examples/reportedbook/main.go)默认用沪市 600000。前两行仅检查请求。第三行只有已持产品及市场权限、明确可在本人服务器使用、剩余额度足够时才能执行。仅在线时从环境读所选 Key。

```sh
go run ./examples/reportedbook
go run ./examples/reportedbook -source ashareapi
go run ./examples/reportedbook -source tickflow -server -online
```

使用 `guanchao.Query`，选择 `model.MethodOnline` 和 `admission.PersonalResearch`。本人设备或本人控制的服务器可按实情声明 `Server | Scheduled`，遵守[账户限制](sources/m2-accounts.md)。只做本人非商业研究、当次内存处理，未获长期留存、代查或转发权限。SDK 不开通、不试用、不购买。需要合计多客户端和个人账户的剩余额度。拒权、超额或许可失效即停，不跨产品重试。

<a id="tickflow"></a>
## TickFlow

`tickflow.NewDepthClient` 要求本人已获对应沪深北股票 REST 五档权限与额度。只允许 `ConfirmedCNY` 中核实的标的，不共享报价、推送及匿名服务的权限。示例读取 `TICKFLOW_API_KEY`，使用 `X-API-Key`，单并发、每次至少间隔六秒，实际更严的额度另行遵守。

[接口索引](https://docs.tickflow.org/llms.txt)及 [OpenAPI](https://docs.tickflow.org/zh-Hans/api-reference/openapi.json) 的 `GET /v1/depth?symbol=600000.SH` 以毫秒报时。同侧价量数组分别最多五项且必须等长。未明示数量单位时只保留整数原数，`Shares` 为空并报告单位缺口。若已独立核实该产品、该市场和证券规格，可明确指定 `QuantityUnit` 为股或手，手数还需 `SharesPerLot`。示例相应参数为 `-unit share` 或 `-unit lot -per-lot N`。不能照搬日线或其他提供方规格。

<a id="ashareapi"></a>
## AShareAPI

`ashareapi.NewAccountClient` 显式登记 `StockOrderBook`。本人已获[体验档](https://ashareapi.com/pricing/trial/)或以上的[五档权限](https://ashareapi.com/docs/endpoints/orderbook/)才可使用，不走匿名。示例读取 `ASHAREAPI_KEY`，使用 Bearer 头。每次一只按次计费。含该产品的账户客户端按体验档上限统一收紧至每分钟 30 次，单并发、间隔至少两秒。其他产品的授权独立。

沪深 A 股 `GET /v1/orderbook?code=sh600000` 用上海时间十四位秒标签。按字段名保留 `b1_p/b1_v` 至 `b5_p/b5_v` 及相应 `a` 列，现价来自同帧 `price`。原量为手，每手 100 股。约十秒的刷新间隔没有声明实际时延，收盘后仍可能是最后一帧。未核实北市该产品，不能用沪深路径尝试。来源标旧、降级或报告正退避时保留可用原报及部分错误。

错券、时刻无效、价格或数量非法、档位顺序错误均可按原错误分类核实。即使无法交付这一帧，同一响应里的明示限流或正等待时间也会使错误匹配 `model.ErrRateLimited`，`QueryBatch` 将后续请求标为 `guanchao.ErrBatchStopped`。单纯数据错误不触发限流。

## 对照和缺口

- `Snapshot.At` 为来源时刻，`Snapshot.Received` 为接收时刻。只按原报的上海日期建立覆盖，`Snapshot.AgeAt` 可复算年龄。响应提供的两侧原位保留，`Bids[0]` 是买一，`Asks[0]` 是卖一。正价按买侧递减、卖侧递增核对。没有来源序号，`Sequence` 留空。按每次响应独立保管，同秒两帧不作重复，不能据时间拼档。
- 缺列或不足五档时对应指针为空，明示 null 另带缺失标记。有数值的零价零量保留为零，单边全零不能单凭这一帧推定涨跌停、休市或停牌。一项为零而另一项为正时保留冲突。检查 `Records`、`Failures` 和返回错误，再决定可用范围。
- `CompareLast` 分别计算买一、卖一相对同证券同刻最新价的人民币差额。仅在首档价量均为正时计算该侧，其他档位不能补位。行情时刻、上海日期和币种须可比；时刻相同不能证明两次采样同帧。TickFlow 五档未给现价，需独立持权取得[单股报价](reported-quote.md)。最近成交价可能在当前价差之外。
- 受控响应验证原位、单边、零值、同刻多帧、空档、错码、权限和时刻。未取得真实付费账户或交易时段的个人服务器证据。恢复须先核实权益与单位，再从独立无替换工程按真实预算持续核对盘中首档、数量、同刻报价、延迟、失效停发及恢复，记录允许留存的摘要。

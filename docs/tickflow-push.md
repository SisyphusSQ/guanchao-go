# TickFlow 逐证券推送

<a id="tickflow"></a>
## 使用条件

[统一推送协议](https://docs.tickflow.org/zh-Hans/api-reference/websocket) 要求本人已有相应 WebSocket 权益，五档另需市场深度。逐标的访问，限本人研究，不能复用 REST 权限、对外分发或推断有原始消息长期留存权。见[账户条件](sources/m2-accounts.md#tickflow)。当前仅受控协议，未验证真实账号和个人服务器。

## 从授权到第一条事件

1. 仅在有权使用本人账号时选择 `subscription.NewTickFlow`。用 `TickFlowConfig.Token` 传入应用持有的 [TokenSource](transport.md)，不要把 Key 放在命令行、配置示例或错误里。协议要求在握手地址携带 Key，调用方不得记录握手地址。只向固定 WSS 主机直连，不跟随跳转。无权、额度、限速及协议错误分别返回，不尝试他人凭据或匿名路径。
2. 按本人已核实的沪、深、北人民币股票建立 `ConfirmedCNY`。完整标的包括市场、场所、资产和本地代码。仅使用 `subscription.Quotes` 或 `subscription.OrderBook`，按实际情况选择 `guanchao.Local` 或 `guanchao.Server` 并声明 `admission.PersonalResearch`。未订阅标的池或非股票资产。预检不会读取凭据。通过 `Catalog.Disable` 暂停某市场某频道时，向构造函数传入收窄后的目录。
3. [示例](../examples/tickflowpush/main.go)使用 600000.SH、000001.SZ。运行 `go run ./examples/tickflowpush` 不联网。只有在确认这两只证券和账户条件、已由应用安全注入 `TICKFLOW_API_KEY` 后才加 `-listen`，盘口另加 `-depth`。一次连接，最多等 30 秒，打印确认数、三条通知的原码、阶段及时间后退订。同一标的可以多次更新，三条消息不证明覆盖两只。
4. 用 [Subscribe、Next 和 Close](subscription.md) 控制读取与释放。握手及回执合用 10 秒，退订等待 2 秒，单条消息上限 4 MiB。这些是客户端默认值，可以配置，不是产品额度。退订只认同频道已无标的的回执。等待超时则强制关闭并报告超时。若并发读者先收到拒权，关闭仍保留拒权。

## 解读记录

- 只在回执确认的标的内接收指定频道。按协议对每个新订标的的第一条缓存记录标记 `Snapshot`，此后用 `Update`。协议没有逐条快照标志，不能用这个推断证明缓存新鲜或序列连续。行情时间按 [TickFlow 字段说明](https://docs.tickflow.org/zh-Hans/api-reference/openapi.json)的毫秒时间戳保留，股票报价日按上海时区计算，接收时间按帧保留。未知延迟留空。
- 价格按已确认人民币主单位原报。涨跌幅、振幅及换手率保留比率。累计量、累计金额与每档数量分别读取，`realtime.Units` 未提供的单位留空。原报十进制不经过浮点，金额保留币种。成交量和盘口数量按整数，不能套用日 K 线的手数乘数。零值、明确空值和可选列未提供分别处理。
- 买卖盘按原顺序分别保留实际交付的档数，最多五档。价量长度不等、超出档位或顺序错误时停止，不补档。某一行无效时，已交付的有效事件仍归调用方，未确认的剩余行不能算作已消费。
- 受控 TLS [回环测试](../subscription/tickflow_test.go)覆盖两频道、部分回执、取消、拒权、限速、重定向、错误标的、结构漂移和退订超时。没有取得真实权限、服务器时段及独立行情对照的证据。初次核对前还需确认账号并发和逐市场标的数，分别记录连接、快照、午休、收盘和跨日结果。原始推送内容不入库。

## 心跳与重连

服务端按协议约每 30 秒发送 Ping，读取时用相同载荷回复 Pong。回执完成后默认等待 75 秒，只有 Ping 刷新读期限。可通过 `TickFlowConfig.HeartbeatTimeout` 配置，先前位置式构造请改具名字段。心跳由读取过程驱动，应用停止读取也会影响响应。使用 [有限恢复](subscription.md#有限恢复与消费位置) 时每次重新获取当前凭据、认证并订阅原标的，按新会话识别首次快照。该协议没有可核实的回放游标，不能静默跨过中断。

持续观察、独立工程与时段核对见[交易时段验收](trading-hours.md)。

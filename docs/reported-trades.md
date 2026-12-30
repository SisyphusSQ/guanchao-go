# 股票当日成交明细

两种入口都读取单只已核实身份和人民币币种的股票，返回值嵌入 `stock.TradeDetail`。交易日期按原报时刻在上海的自然日确定，`Received` 和 `Meta.Collected` 是取得时间。跨日旧报仍保留，并标出与接收日不同。盘前、非交易日返回的最新记录可能属于前一交易日。收到时的年龄不代表来源承诺的延迟。

[示例](../examples/reportedtrades/main.go)固定沪市 600000，默认只检查请求。前两行不联网。第三行需要事先核对本人已有的实时成交权益、市场、运行地区、用途与次数，只发一次请求。

```sh
go run ./examples/reportedtrades
go run ./examples/reportedtrades -source ashareapi
go run ./examples/reportedtrades -source moomoo -server -online
```

使用 `guanchao.Query` 并指定 `admission.PersonalResearch`、在线方式和实际来源。仅限本人设备或获准的本人服务器非商业研究，按实际场景选择 `Server`、`Scheduled`。示例仅在线时读取指定产品的环境变量。使用受信任的单跳传输，不记录令牌、请求参数或响应原文。本人统一核算账户、共享出口和其他程序的使用量。未核实长期留存、展示与转发的权利，仅供当次内存读取。不代为注册、开通、购买或切源。

<a id="moomoo"></a>
## Moomoo 最新成交

- `moomoo.NewTickerClient` 只登记 `TickerEndpoint()`（`stock.latest_trades`），与仅供[回购历史](sources/moomoo.md)的 `NewClient` 隔离。需本人 `quote:read`、相应市场实时成交权限及有效的 `MOOMOO_ACCESS_TOKEN`。按[账户与地区](https://open.moomoo.com/zh-cn/api/overview/api-authority)及[限频](https://open.moomoo.com/zh-cn/api/overview/rate-limit)核准，单并发、每 IP 每分钟上限 100 次，另须给出本人账户的剩余请求窗口。
- [实时成交协议](https://open.moomoo.com/api/quote/realtime/rt-ticker)按 `SH`、`SZ`、`BJ` 单股查最近 1 到 750 条。北市只接已核实的 920 代码，不推断发行身份或换码历史。按最新到最早保留，`Complete` 只表示所请求的最新一段读完。明确空数组是该请求的空表，null 记未覆盖。没有游标、历史范围或总数承诺。
- `Sequence` 是来源原始整数序号，不经浮点数。保留毫秒相同的多笔。相同或逆序的序号报告冲突，不补序号、不要求相邻编号差一。按来源逐笔定义填 `stock.Tick`，不能推断具备交易所全部原始逐笔。保留 `period_type`、`trade_type`，方向只按 `ticker_direction` 判断。旧 `tick_type` 与买卖方向有关，不能据它认定迟报或撮合方式。
- 价格和成交额为人民币元。数量保留 `RawVolume` 和 `VolumePrecision`，原数除以相应的十次幂才是股数。缺倍率或不能精确还原整数股时保留原数和缺口。成交额缺报不以价乘量补造。

<a id="ashareapi"></a>
## AShareAPI 分档大单

- 仅向本人已获[机构版](https://ashareapi.com/pricing/unlimited/)权益的账户登记 `LargeTrades` 产品。使用 `ashareapi.NewAccountClient`、`LargeTradeEndpoint()`（`stock.large_trades`）及 `ASHAREAPI_KEY`。单并发，共用客户端上限每分钟 120 次，混合选择五档盘口时收紧至 30 次。还须独立遵守当前套餐、按条扣费与当日端点限额。2026-12-31（上海）查阅[大单说明](https://ashareapi.com/docs/endpoints/bigorder-flow/)，每两条计一次，单只至多 30 条按一次，该产品机构版每日 2,000 次。实际权益和计费需另核。
- 限沪深单股，`MinimumCNY` 明示最低成交额 30、50、100、300 或 1,000 万元之一，参数按元给。每页 `Limit` 为 1 到 200，`MaxPages` 是明确许可的最大页数，含首页。只使用 `/v1/bigorder-flow`，不切到另计费的整日产品。示例单次读取 100 万元起的至多十条。
- 来源只按单票请求关联标的。保留秒标签、成交均价、手数和人民币成交额。主动买、主动卖按方向码及中文名称共同核实。被动买卖留原义，不直接映成对手方向。来源未给稳定成交序号和每行合并笔数，`Grain` 留为未知，不推断交易所粒度。即使两行完全相同，也不会按秒或数值合并。
- `Offset` 是页首偏移。页内 `Counts` 对应来源 `meta`，分别记录金额档、总量、去重后返回数、已去重数、截断标记和摘要覆盖。缺计数留空。金额汇总可能只覆盖本次返回行，不能作为独立全天证据。短页、最后一页、跨页总数相同都不能证明稳定快照。
- 整页有效且仍有预算时才按偏移续取。明确已到底、去重导致原始偏移不明、计数冲突、缺报、降级、退避、拒权和限流时停止。存在可能未取完的范围时报告 `guanchao.ErrTruncated` 或客户端页数预算错误。空响应未覆盖；跨页没有可证的稳定版本和唯一序列，即使收到有效行，仍以部分结果保留覆盖缺口。

## 核对与恢复

先处理 `Records` 和逐页采集时刻，再核 `Failures` 与返回错误。示例只输出状态和条数，部分结果也会非零退出。上述产品均无可用于严格核对的完整时间区间和独立汇总。已有[分笔及区间核对](stock-intraday.md)仅在具备相同范围、粒度、单位和独立依据时适用，不能从盘口差分、历史教材或动态偏移推定当日完整性。

受控响应覆盖权限隔离、同秒多笔、跨页拒权、成交条件、数量倍率、临界金额、错码和旧报。真实连续消费尚缺本人账户和实盘权益。恢复后须在个人服务器的独立无替换工程分别核对所承诺市场、盘中成交与时效、同秒多笔、分页重叠、暂停与恢复。同步取得有权使用的同范围独立统计，或保留未能核对的具体原因。

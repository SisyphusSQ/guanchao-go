# Moomoo 行情读取

## <a id="moomoo"></a>沪深公司回购历史

2026-12-31 根据[股票回购](https://open.moomoo.com/zh-cn/api/quote/fundamentals/buybacks)、[OAuth 及服务器用法](https://open.moomoo.com/zh-cn/api/overview/getting-started)、[行情权限](https://open.moomoo.com/zh-cn/api/overview/api-authority)和[接口限频](https://open.moomoo.com/zh-cn/api/overview/rate-limit)核对。接口说明无需实时行情权限。仍须本人具备当地适用的账户、历史数据和 API 权益，确认应用、运行环境、剩余额度及用途。当前没有实户证据，不能证明费用为零、可在特定区域开通或允许保存、展示与转发。未核准时保持关闭。

- `moomoo.BuybackEndpoint` 对应 `equity.reported_buybacks`，限本人研究，`SH`、`SZ` A 股正股。按已核实身份的单股读取，来源没有逐行证券代码回显，不能证明该代码全历史都属于当前主体。没有北交所、港股、组合查询、当时可知历史或完整公告链承诺。
- [示例](../../examples/buybackreports/main.go)默认离线。仅在已获权时私下配置 `MOOMOO_ACCESS_TOKEN`，运行 `go run ./examples/buybackreports -online`。个人服务器另加 `-server`。仅需 `quote:read`，SDK 不申请授权、不读取刷新令牌、不接触交易。长任务由调用方通过 `guanchao.TokenSource` 提供有效期和获准的刷新回调，拒权即停，不能靠反复重试恢复。
- 凭据只用于 `webapi.moomoo.com` 的 HTTPS 单股回购 GET。传入的单跳传输不得转发或记录令牌、请求参数和原文。单并发、无自动重试。客户端内同时执行行情入口每 IP 每分钟 100 次的上限和必填的账户窗口。账户其他限制、共享出口和跨进程消耗由使用者合并计算。窗口按实例计数，示例的一次请求不能视为新额度。
- `Limit` 每页 1 到 50 条。默认只查一页，有下页时保留已取原报并报 `guanchao.ErrPageLimit`。核实预算后可用 `guanchao.WithPageLimit` 指定正的总页数，含首页。多页即使取到底也缺少同一时点的快照，返回 `moomoo.ErrUnversioned`。不要用游标、页内下标或同日同值去重。缺页、拒权、限流及游标异常停止续取。调用方优先处理失败范围和已有行，再看错误类别。
- `a_buy_back_list=null` 同时用于不适用和无记录，不能证明该股无事件，记作未覆盖。确认证券类型且返回空数组、无续页才是本次查询的空表。混入其他市场、失去必要结构或未知业务错误时不能交付为成功。HTTP 401/403 与业务拒权、HTTP 429 与业务限频分别处理。未知错误不返回上游错误原文。

### 回购计划与已报执行

原报日期为上海市场日，来源同时给 Unix 毫秒与日期文本时核对两者。预案、通过、起止、支付、变动和变更登记日各自保留。`Collected` 为接收时刻。进度、出让方、方式和股份种类保留原文，不能据此推断具体股东、完成日或付款到账。

`PlannedShares`、`PlannedAmount`、`PlannedPrice` 只描述拟回购上下限。`Shares`、`Amount`、`Percent` 为来源报出的已回购股数、人民币元、占总股本的百分值，显式零和缺失不同。合同上下界或起止日期矛盾的行保留冲突供核对，不参与计算。单行无法解析则只保留定位和失败原因。此来源没有给出可靠公告身份、首次披露日、撤回关系、费用和累计口径，不能据此推断实际期间量。

需核实[发行人公告](../ownership.md#reported)和方案版本后另行建立 `equity.OwnershipBook`。不直接把本表作为完整公告输入。停用时撤下产品注册。保留依法可留存的公告依据，勿将分页数据补入旧账。

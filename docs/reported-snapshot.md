# 核对沪深北行情截面

`stock.QueryReportedSnapshot` 按沪、深、北三个场所对账，使用调用方有权处理的[股票池](universe.md)及当前[单券原报](reported-quote.md)。相对 v0.1.0 新增这一入口，既有 `stock.QuerySnapshot` 未复权契约保持不变。先运行[三地合成示例](../examples/reportedsnapshot/main.go)，全部响应来自内存，无实际账号或外部请求。

```sh
CGO_ENABLED=0 go run ./examples/reportedsnapshot
```

## 名单和状态

- `MembershipAt` 取实际核对名单的时刻，上海日期为 `Day`。用这一时刻作为名录、上市、场所日历和停复牌的可见性截止点及场内状态时点。在线端点只读当前报价，不能指定历史时刻回放。使用者须核对名单适用日期及各来源授权。
- 依次查看三地 `Venues`。每地的 `Universe` 保留判断依据，`PoolErr` 说明查询缺口。纳入 `Listed.Status == security.Included` 且身份明确的证券，停牌不剔除。身份未知不纳入已核名单。任一场所资料不全或有冲突，`DenominatorKnown` 为假，`Expected` 仅是已核范围。即使额外收到缺失场所的报价，也不能补作目录证据。
- `Batch.Items[v.First:v.First+v.Expected]` 对应场所 `v` 的各证券，可按完整标识关联 `v.Universe.Records`。按[批量对账](reported-batches.md)查看接收记录、字段缺口、重复、冲突、失败和未读范围。收齐来源记录不能校正原始名单本身的局限。只应在有依据时声明所给名单完整。

## 两种读取方式

<a id="tickflow"></a>
### TickFlow 账号整池

按[账号核查](sources/m2-accounts.md#tickflow)、[查询说明](https://docs.tickflow.org/zh-hans/api-reference/实时行情/查询实时行情)、[标的池定义](https://docs.tickflow.org/zh-Hans/faq)和[套餐](https://tickflow.org/pricing/)核对。注册 Free 不含标的池。Starter 列有池查询，仍须核实本人实际沪深北市场、A 股整池实时报价、账号限额和运行环境。只用于本人控制的设备或个人服务器上的非商业研究，不向第三方展示、转发或存档，不自动开通、升级或购买。

`tickflow.NewMarketQuoteClient` 只注册 `stock.reported_market`。仅在确认已获权的应用中启用 `ConfirmedPool`。按账号总预算传正的 `MinInterval`，串行最短间隔取它与六秒中的较大者。单次响应最多 8 MiB。使用 `x-api-key`，请求 `GET /v1/quotes?universes=CN_Equity_A`。这是 HTTP 整池查询，不含推送。

```go
// confirmed 仅包含已核实的人民币股票。本人账号另需具备读取整池的权利。
client, err := tickflow.NewMarketQuoteClient(tickflow.MarketQuoteConfig{
    QuoteConfig: tickflow.QuoteConfig{Token: token, Transport: tr, ConfirmedCNY: confirmed},
    ConfirmedPool: authorized, MinInterval: interval,
}, guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled))
if err != nil {
    return err
}
sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
r, err := stock.QueryReportedSnapshot(ctx, client, sel, stock.ReportedSnapshotRequest{
    Universe: universe, MembershipAt: time.Now(), Mode: stock.MarketPool,
    MaxAge: 5 * time.Minute, MaxSpan: time.Minute,
})
```

`MarketPool` 要求 `MaxBatches` 留零。一次读取整个原报，输入名单只用于核对，不缩小上游交付。核实名单与 `ConfirmedCNY` 无交集时不读取。不使用未确认的股票推断币种或单位，不将池外证券计入覆盖。额外证券、无法关联的坏行可见于 `Batch.Chunks` 的失败记录。如果上游声明的总量与去重后记录数冲突，组内各场所均标为不完整，已读记录保留。来源未说明量额单位时，按原数保留并报告缺口，不能默认套用其他产品的口径。

### 明确授权的分组组合

只有已单独获准按整份名单取数时，才可选择 `Mode: stock.MarketBatches`，并填正的 `MaxBatches`。普通单券权限不能推定全市场读取权。使用所选来源的[多券入口](reported-batches.md)及相应客户端，TickFlow 按至多五只一组，其他单券来源每组一只。匿名 AShareAPI 不提供这一模式。组数超过上限时不分派任何报价组，返回 `stock.ErrSnapshotBudget` 和 `model.ErrQuota`，可核对每项的 `Skipped`。上限按逻辑分组，分页来源仍要另外约束页数与总耗时。

拒权、限流、取消或读取截断按批量规则停止，两种模式不相互回退。已取得的记录可以逐项核对，但不应把重读结果视为原截面。

## 如何判读覆盖和时间

- 全部及各地均满足 `Expected = Reported + Missing + Uncovered + Failed`。上报中无有效最新价计入 `NoLast`，与未返回该券的 `Missing` 分开。来源未明示无报价时不能据空值推断全天未报价。`Conflicts` 为存在冲突的证券数，`Skipped` 为未分派证券数，两者都包含在 `Failed`。`Repeats` 计额外重复行。
- `Halted` 来自对应时点独立停牌资料，`ReportedHalted` 来自所收到的报价阶段 `halted`。两者可能时点不同，需按证券核对。`ZeroVolume` 只计同日报告的零成交量，不据此推断停牌、未报价或未覆盖。
- `QuoteTimes` 与 `CollectionTimes` 分别保留行情与接收的最早、最晚及有有效时刻的行数，含重复和冲突。分别计算 `QuoteSpan` 和 `CollectionSpan`。任一跨度大于 `MaxSpan` 则 `ExceedsSpan` 为真。单个接收时刻也可能对应多个行情时刻。
- `MaxAge` 在全市场最后接收时刻对所有场所统一判断。逐券按[单只报价](reported-quote.md)核对接收与行情时刻，再核对名单日。时间证据相符的旧日报价计入 `Stale`。若行情时刻与业务日矛盾，保留原报，计入 `FreshnessUnknown`，该场所和总表均不能通过时间窗口。来源明示的延迟另计入 `Delayed`。
- 零上限要求时间相同。只有非空全量、完整、最新价和时效可核且跨度都达标，`WithinWindow` 才为真。这只说明符合所给容忍范围，不能证明零延迟或撮合层同一时点。覆盖完整仍可能不满足时间窗口。

## 验证边界

合成示例的三地各一条，行情跨度两秒，接收跨度为零，一秒上限未通过。受控测试覆盖缺场所、预算不足、乱序、缺价、停牌、零量、重复、冲突、过期和整池账号拒权。未获真实整池账号和完整状态名录。仍需在本人服务器上用无本地替换的独立工程，于多个实际时段持续对照沪深北全量名单、行情时间和遗漏原因，并保留合法的中断恢复证据。

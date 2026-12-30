# 衍生品合约、规则与夜盘日历

`derivative.NewCatalog(source, derivative.Data{Contracts, Rules, Schedules})` 接受有权使用的合约资料、规则和逐品种场次。目录在内存中保存独立副本，可并发查询。数据来源为调用方注册的 `model.MethodCustom`，SDK 不联网取得交易所文件，不分发行情或内置完整交易日历。

上金所的现货实盘、现货即期与延期交收另有成色和交割规格，见[贵金属历史行情](metals.md)。

期权使用 `Rule.Option` 记录标的、行权和调整版本，见[ETF、股指和商品期权链](options.md)。

运行 `CGO_ENABLED=0 go run ./examples/contracts` 查看[合成示例](../examples/contracts/main.go)。原始时刻 `2024-06-14T16:15:00.0030Z` 在上海已到周六凌晨。样本明确把该夜场列在周一 6 月 17 日，命中场次后采用周一生效的规则。原始偏移和小数精度不变。

## 合约身份和代码

`derivative.Key` 可比较，四项共同确定合约。

| 字段 | 含义 |
| --- | --- |
| `ID` | [完整市场、场所、资产、本地代码](instrument-id.md)。资产用 `model.AssetFuture`、`AssetOption` 或 `AssetMetal` |
| `Product` | 在对应场所和资产下的品种标识，大小写按来源保存 |
| `Month` | 月份合约必填四位年、两位月，例如 `2025-09`。不由代码、最后交易日或当前年份拼出 |
| `Kind` | `Listed` 为月份期货或期权。`Spot` 现货、`Deferred` 延期、`Perpetual` 永续和 `Continuous` 连续序列省略月份 |

境内场所沿用准入表的标签，按 `CN` 识别。`SHFE`、`INE`、`CZCE`、`DCE`、`CFFEX`、`GFEX`、`SGE` 分别为上期所、上期能源、郑商所、大商所、中金所、广期所、上金所。交易所 ETF 期权使用 `XSHG` 或 `XSHE`。这些标识不代表具有数据使用权或已接通某类交易资料。其他市场通过完整的市场、场所和时区扩展，调用方核实归属。

- `ID.Code` 是交易场所的实际代码，`Aliases` 只收有依据的等价代码，保留大小写和前导零。例如一个来源把两份不同月份的合约都写成 `T409`，录入时分别核实完整月份，不能按今天的年份选择。`Underlying` 可指向标的完整身份。
- `Listed` 类型要求上市日、最后交易日、到期日分别给出。交易期限含上市当日与最后交易日。合约月份、到期日和最后交易日可不同。无固定期限的品种如有已知起止日也按其限制。未给日期表示资料没有声明该边界，不能由此证明此前已经上市。
- `Continuous` 保留供应商标识和定义出处，记录标为 `OriginDerived`，没有具体合约规则或交易场次。这里只区分身份，不构造连续价格、换月记录或期权链。

## 自备目录和交易时段的使用环境

`RegisterContracts` 与 `RegisterSessions` 沿用本机 `Local` 范围，包括原有的期权资料。已核实个人服务器、定时读取和离线留存权限时，可像[合约示例](../examples/contracts/main.go)一样分开登记两项能力。

```go
const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
client := guanchao.NewClient(guanchao.WithEnvironment(env))
if err := catalog.RegisterContractsFor(client, model.AssetFuture, env); err != nil {
    return err
}
if err := catalog.RegisterSessionsFor(client, model.AssetFuture, env); err != nil {
    return err
}
```

两个端点均选用目录的来源标识和 `model.MethodCustom`。每次只登记一种资产，金属用 `model.AssetMetal` 另行登记，空资产和期权请求注册时返回 `model.ErrInvalidRequest`。混合目录中，即使场所、代码和月份相同，也不能从期货路径读取期权。目录覆盖该资产已载入的场所，时段仅覆盖有品种日历的场所。同一资产内不同品种、场所或版本的权限不一致时，先按实际许可拆分资料和来源标识。

环境声明须包含客户端要求的全部用途。未登记的资产、端点或缺少用途，查询返回 `model.ErrUnsupported`。登记不会订阅行情、启动定时任务或替代上游授权。读取[期货](futures.md)或[金属](metals.md)行情时，调用方还需确认有权在同一环境使用配套目录、规则和场次。

## 查当日规则

`ContractQuery` 必填 `Market`、`Venue`、`Asset`、交易日 `Date` 和信息截止时刻 `AsOf`。选填 `Product`、`Month`、`Kind`。`catalog.Contracts(ctx, q)` 返回满足条件的目录，传入 `Code` 时只接受唯一匹配。`catalog.Resolve(ctx, q)` 要求给出 `Code`，返回单一规格或错误。客户端可用 `RegisterContracts` 与 `ContractEndpoint()` 查询同一目录。

```go
spec, err := catalog.Resolve(ctx, derivative.ContractQuery{
    Market: model.MarketCN, Venue: model.VenueSHFE, Asset: model.AssetFuture,
    Code: "demo409", Month: "2024-09", Date: "2024-06-14", AsOf: asOf,
})
if err != nil {
    return err
}
hit, err := catalog.Session(ctx, derivative.SessionQuery{
    Key: spec.Key, At: rawTime, AsOf: asOf,
})
if err != nil {
    return err
}
fmt.Println(hit.Time.At, hit.Time.TradingDay, hit.Rule.Version)
```

`Contract.Published` 和 `Rule.Published` 分别记录目录、规则已公开或已可用的时点，`Reference` 记录依据。`AsOf` 包含精确公开时刻本身。只有发布地日期时，遵循 [日历的时点规则](calendar.md)，到次日才能确认已知。查询未来已公布的安排只能说明该版本的计划，不证明未来实际成交。

规则只适用于完全相同的 `Key`，使用交易日闭区间 `Valid`。生效区间相接时，旧版本截止日和新版本起始日不能重叠。完全相同的记录只取一次。两个已知规则同时有效时报告冲突，不能靠输入顺序或发布日期猜测哪一个覆盖另一个。

`Tick` 表示 `PriceUnit` 下的最小价位。`Multiplier`、`MultiplierUnit` 表示交易乘数及其分母，`Currency` 给出计价币种。金额和价位均用精确十进制。吨、千克、克、指数点和基金份额不可直接混乘。`OpenInterest` 与 `Settlement` 分别保留持仓统计口径、交收方式，未披露时留空。SDK 不执行换汇或保证金结算。

## 反查场次

1. 按市场、场所、资产和品种选择 `Schedule`。若某个月份提前收市，给 `Contract` 和相应 `Schedule` 填相同的 `SessionGroup`，提供该组的完整安排。缺少指定组时不会套用同品种其他月份的日历。
2. `Schedule.Dates` 是交易日范围。逐日输入 `SessionDay`，内嵌 `calendar.Day`。每个交易日的一版安排有独立 `Version`。临时修订保留首次 `Published`，同时给出 `Revised`、新场次、原因及明确取消的 `Suspensions`。未公布的日期可标 `calendar.Unpublished`。
3. 每个连续交易、集合竞价或夜盘时段都以绝对时刻左闭右开表达。跨周末的夜盘要写在所属交易日内，无需拆午夜。全天休市记录不带可交易时段。明示停盘独立存储，不能和同一版本中的交易时段重叠。
4. `SessionQuery.At` 传原始 `model.Instant`。按绝对时间找候选场次，再由 `calendar.Lookup` 选截止时点已知的整版安排，最后用命中的交易日检查合约存续和规则。找不到时不按自然日加一，不跨越资料缺口，也不把自然日休市当作上一晚必然停盘。
5. `hit.Time.At` 保留原文，`hit.Time.LocalDate()` 给出场所自然日，`hit.Time.TradingDay` 是所属交易日。`hit.Period` 是命中时段，`hit.SchedulePublished`、`hit.Revised` 和 `hit.Version` 记录场次依据。可用 `RegisterSessions` 与 `SessionEndpoint()` 注册客户端，交易日归属按 `OriginDerived` 返回。

| 可定位的限制 | 查询方处理 |
| --- | --- |
| `model.ErrAmbiguousCode` | 用 `errors.As` 取 `*derivative.ContractError` 的 `Candidates`，再补完整月份或品种 |
| `model.ErrCodeNotFound`、`derivative.ErrInactive` | 检查代码、别名、上市及最后交易日 |
| `ErrRuleMissing`、`ErrRuleConflict` | `Contracts` 保留合约和空规则，同时返回失败。检查 `model.ErrPartial` 和 `Result.Failures` |
| `calendar.ErrOutside`、`ErrGap`、`ErrUnpublished`、`ErrSessions` | 分别补充范围、缺日、未发布通知或时段明细 |
| `calendar.ErrConflict`、`model.ErrTimeUncertain` | 解决多日争用同一时刻或公开时间证据不足 |
| `derivative.ErrSuspended`、`calendar.ErrOutsideSession` | 前者能取停盘原因和版本。后者还包括日内休息和已知休市，无匹配结果 |
| `derivative.ErrContinuous` | 改查已定位的具体合约 |

错误中的 `ContractError.Key`、`Date`、`Version`、`Reason` 只在有依据时填写。停盘错误所附日期用于定位通知所在的安排，不产生交易记录。

## 公开规则与独立核对

下列依据仅用于核对合约条款及场次，未取成交、结算、持仓或会员数据。开发时把两所的单项事实放入独立消费模块，在关闭 CGO 且禁止出站网络的环境中，分别通过合约目录和场次端点回放。`Published` 取本地核对样本的生成时点，`Valid` 只覆盖核对区间。这项复核不证明某个历史时刻已取得全部规则。精确披露、修订、缺失和冲突由[合成时点测试](../derivative/session_test.go)另行覆盖。

| 样本 | 规格和依据 | 独立核算 |
| --- | --- | --- |
| 上期所黄金期货 `au2512` | [合约日期表](https://www.shfe.com.cn/eng/reports/BusinessData/ContractParameters/?query_date=20250620&query_options=1&query_params=currinstrumentprop_f&query_product_code=au_f)给出 2024-11-18 上市、2025-12-15 到期。按[黄金期货合约文本](https://www.shfe.com.cn/products/futures/metal/ferrousandpreciousmetal/)记录报价、交易单位和最后交易日规则 | 1,000 克/手 × 0.02 元/克 = 20 元/手。交易单位与实物交割单位分开 |
| 上金所 `Au(T+D)` | [延期交收合约参数](https://www.sge.com.cn/h5_cpfw/Au%28T%2BD%29H5)给出每手 1 千克、按克报价、无到期日 | 1 千克/手 × 1,000 克/千克 × 0.01 元/克 = 10 元/手 |

同一自然日两所的连续交易起点不同。[上期所交易时间](https://www.shfe.com.cn/services/calenderandholidays/tradinghours/)将黄金夜盘连续交易列在 21:00 至次日 02:30。[上金所明细](https://en.sge.com.cn/eng_trading_ProductsIntroduce)把 19:50 开始的撮合准备与 20:00 开始的夜间交易分开，周一夜盘自上周五起。两所分别依据[上期所 2025 年休市公告](https://www.shfe.com.cn/publicnotice/notice/202412/t20241223_824109.html)和[上金所国庆节安排](https://www.sge.com.cn/jjsnotice/10006951)校对停盘及复市。

| 查询时刻 | 上期所黄金 | 上金所延期黄金 |
| --- | --- | --- |
| 2025-09-26 周五 20:10 +08:00 | 场外 | 夜盘，归 9 月 29 日 |
| 2025-09-26 周五 21:30 +08:00 | 归 9 月 29 日 | 归 9 月 29 日 |
| 2025-09-26T16:15:00.0030Z | 上海 27 日凌晨，归 29 日 | 上海 27 日凌晨，归 29 日 |
| 2025-09-30 21:36 +08:00 | 停夜盘 | 停夜市 |
| 2025-10-03 09:22 +08:00 | 假期休市 | 假期休市 |
| 2025-10-09 09:22 +08:00 | 10 月 9 日日盘 | 10 月 9 日日盘 |

另按[港交所恒生指数期货条款](https://www.hkex.com.hk/Products/Listed-Derivatives/Equity-Index/Hang-Seng-Index-%28HSI%29/Hang-Seng-Index-Futures?sc_lang=en)与[香港期交所 2025 年最后交易日表附件二](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/HKFE/2024/MO_DT_114_24_e.pdf#page=5)核对分组合约。`TestSessionGroups` 使用合成代码及上市日期，明确给出香港时区。9 月合约于 2025-09-29 最后交易，16:00 已收市，16:15 查 10 月合约仍在下午交易时段。实际挂牌身份和完整境外假日日历不在这个样本内。

期权标的可以按[上交所 50ETF 期权通知](https://www.sse.com.cn/lawandrules/sselawsrules2025/option/c/c_20250611_10781552.shtml)对应 `CN:XSHG:etf:510050`，区分交易代码与唯一合约编码。[到期公告](https://www.sse.com.cn/assortment/options/disclo/update/c/c_20250916_10791645.shtml)明确 2025 年 9 月相关合约最后交易日及到期日为 9 月 24 日。这里仅对照公开口径，没有验证该系列全部期权代码、报价或调整历史。

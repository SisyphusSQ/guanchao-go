# 按公告查询风险警示

`security.NewWarningBook` 从调用方有权使用的沪深北股票正式记录建立只读副本。对同一稳定身份，独立核对其他风险警示与退市风险警示以及每类下的具体事项。未接入自动公告检索、监控名单或交易指令。

[公开示例](../examples/warnings/main.go)用一份合成资料回放四天。在仓库根目录执行 `CGO_ENABLED=0 GOWORK=off go run ./examples/warnings`。先后出现 `both`、`other`、`none` 和未知。最后一天没有当日有效资料，不能把前一天的撤销结果延续下去。

## 输入依据

每个 `security.Period[security.Warning]` 是一个事件的一版记录，来源由 `NewWarningBook` 的第一个参数指定。同一批只用单一来源，不能把不同产品的警示标记随意合并。

| 字段 | 约定 |
| --- | --- |
| `ID`、`Instrument` | 由有依据的[当期名录](directory.md)确认稳定键和原报所指的完整证券身份。仅有六位代码或简称不能跨期合并 |
| `Category` | 只接受 `OtherWarning` 或 `DelistingWarning`。同一公告同时处理两类时分别输入 |
| `Ground` | 同一类中一项具体原因的稳定标识。个别原因撤销与整类解除分开 |
| `Reported`、`Period.Reference` | 有权保存的原报状态短语或代码和公告编号。勿填正文、凭据、私有地址或签名 |
| `Period.Key`、`Dates` | 在同一场所、证券、类别内为每个事件分配唯一键。生效日和终止日取有依据的自然日闭区间。只有快照则只填一天。原计划可另记 `Planned` |
| `Published`、`Revised`、`Collected` | 首次公开、本版更正公开、本人取得时刻。更正沿用原事件键和首次公开时间。查询按公开时间选版，取得时间仍随记录保留。个人当时能否取得还须另核[可用时间](time.md) |

`WarningApplied` 表示实施或叠加，`WarningContinued` 表示明确继续实施。`WarningRemoved` 只撤销指定的 `Ground`，此时必须提供具体事项。即使撤销的是输入中最后一项，也不能推断该类没有其他警示。仅当正式资料明确整类已撤销或没有警示时，分别使用 `WarningCleared` 或 `WarningAbsent`，两者均不填 `Ground`。申请、计划、简称前缀和价格限制均不能充作正式状态。

同一事件、同一版公告只因重复取得而有不同的 `Collected` 时，保留其中最早的取得时刻。原报、公告编号、适用区间和披露依据等其余字段须完全一致。不同事件即使同日同值也各自保留。同一确切时刻的不同版本仍报冲突，不能用最后一次取得的内容覆盖。

## 查询和缺口

```go
book, err := security.NewWarningBook("my-notices", notices)
if err != nil {
    return err
}
q := security.HistoryQuery{
    Scope: security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock},
    ID: id, Day: day, AsOf: cutoff,
}
result, err := book.Lookup(ctx, q)
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, r := range result.Records {
    v := r.Value
    fmt.Println(v.Day, v.Risk, len(v.Current), len(v.Past))
}
for _, f := range result.Failures {
    fmt.Println(f.Object, f.Err.Kind)
}
```

- 业务日按 `Asia/Shanghai`。只返回截至 `AsOf` 已公开的版本，业务日晚于截止点的上海日期时返回 `model.ErrNotCovered`。同一事件先选可见版本，再判断是否覆盖业务日，更正移走的日期不会重新命中旧版。只有发布日期时，公告日内不能确认时刻，保留 `model.ErrTimeUncertain`。
- `Current` 列出覆盖当日的记录，包括撤销或无警示依据。`Past` 只列当日以前已结束的已知记录。按生效区间起日、类别、事件键排序，顺序不代表同日的公告先后。`Complete` 仅表示本次查询的两类当日状态均已确认，所提供的版本能够判定。它不能证明全部历史事项均已收录。
- `Other` 和 `Delisting` 各自返回真、假或 nil。任一类未知时 `Risk` 为空。两类都已核实时才返回 `NoWarning`、`OtherWarning`、`DelistingWarning` 或 `BothWarnings`。同一事项同时有效且撤销、同一类别既有效又确认解除，或当日绑定不同证券代码，都会保留冲突与可查记录，不能取最后一条覆盖。
- 无可见资料为 `NotCovered`。已有证据但存在缺口时返回 `model.ErrPartial`，检查 `Failures` 中的 `other`、`delisting`、`identity` 或 `past`。无可用记录且版本有冲突或时间不确定时为 `Failed`。
- 查询结果为本地计算。若来源直接给出完整组合状态，可沿用 [History 和 RiskEndpoint](history.md)。个股能否交易还需独立核实[上市阶段](history.md)、[开市时段](cn-calendar.md)和[停复牌](halts.md)。实施或撤销警示当天都可能存在单独的停复牌安排。

## 通过统一客户端查询

`book.Register(client)` 只声明本机用途。已获准在本人服务器定时使用这份资料时，可将上例的 `result, err := book.Lookup(ctx, q)` 一行替换为下列代码，按相同规则处理有效记录与错误。

```go
env := guanchao.Server | guanchao.Scheduled
client := guanchao.NewClient(guanchao.WithEnvironment(env))
if err := book.RegisterFor(client, env); err != nil {
    return err
}
sel := guanchao.Selection{Source: "my-notices", Method: model.MethodCompute}
result, err := guanchao.Query(ctx, client, security.WarningEndpoint(), sel, q)
```

`security.warning_events` 只登记本库实际有资料的场所。结果含原报、编号与已结束的事项，须逐项确认这些资料的使用和留存许可。权限不同时分别建库。来源直接提供的组合风险由 `History.RegisterRiskFor` 单独声明，用 `RiskEndpoint()` 和 `model.MethodCustom` 读取。两条路径不互相开放。

运行 `go run ./examples/warnings -server` 会以组合环境查询同一份合成资料，不访问外部服务或启动定时任务。

## 按交易日核对供应商标记

持权账户可以用 [meoz.STEndpoint](sources/meoz-stocks.md#st) 核对单只股票在实施前、实施日和撤销日的标记。必须分别核准三个日期并单次调用。保留 `ReportedST` 和当次取得时间，再对照正式记录。缺一份返回不能解释为当日警示解除。此入口没有独立警示原因或修订资料，不能据此写入 `WarningBook`。

## 核对实施、转类和撤销

已核准米筐单券全历史方法及目标环境时，可另取[特别处理变更记录](sources/ricequant.md#特别处理变更和撤销)。它分列信息发布日期、变动日、类型和事项说明。按当时身份与正式公告核对撤销究竟针对哪一项。记录中的一种处理已经解除，不能推断另一种也已解除。米筐此方法仅覆盖沪深，尚未核验本人服务器的实际返回。下文北市记录来自手工核实的公开披露。

## 验证范围

### 沪深两只股票的九个日期

2026-12-30 上海时间在 Darwin arm64 以独立 Go 1.25.0 工程、本地替换、关闭 CGO 和外网复核。以下是人工对照公开资料后整理的日期事实。只按该份资料的核定时刻回放，未将其提前到原始公告日或事件生效日。对照结果限所列样本。

| 样本 | 依据及对照结果 |
| --- | --- |
| 深市 002309 | [2024-042](https://static.cninfo.com.cn/finalpage/2024-04-24/1219775285.PDF#page=1)、[2025-074](https://disc.static.szse.cn/disc/disk03/finalpage/2025-06-03/464717f9-a5a0-4ea4-accc-5963720b57dd.pdf#page=1)、[2025-076](https://static.cninfo.com.cn/finalpage/2025-07-08/1224091523.PDF#page=1)。2024-04-24 与 25 日分别有其他警示、两类并存。2025-06-03 与 04 日从两类并存转为仍有其他警示。07-08 与 09 日从仍有其他警示转为解除 |
| 沪市 600831 | [临 2024-080](https://static.cninfo.com.cn/finalpage/2024-10-10/1221355226.PDF#page=1)与[2025-023](https://static.cninfo.com.cn/finalpage/2025-11-07/1224790803.PDF#page=3)。2024-07-09 及 2025-11-07 所取证据只核实了其他风险警示，保留部分结果。2025-11-10 撤销且转出风险警示板 |
| 独立交易状态 | 对照深交所 [2025 年 6 月](https://docs.static.szse.cn/www/market/periodical/month/W020250704340863755711.html)及[7 月](https://docs.static.szse.cn/www/market/periodical/month/W020250805527892740980.html)证券停牌情况，另以 `Halts` 查询 002309 在上述 6 月和 7 月四个日期的 09:30，分别为停牌、复牌、停牌、复牌。没有读取月报的在线适配器 |

九个查询日在资料核定前均不返回该批事件。两只股票最后一个确认日的次日均没有直接证据，查询仅保留过往事件。公开[合成测试](../security/warning_test.go)另覆盖具体原因叠加、局部与全部撤销、同日冲突、公告更正移出生效日、披露时间不确定和取消。

同日上海时间 23:19，独立工程直接引用[提交 bac4225a1056](https://github.com/SisyphusSQ/guanchao-go/commit/bac4225a105627d275edbaa57c924c65d3ab4d8a)，不使用本地替换。以 `WarningBook.Lookup` 回放同一组九个日期，七个完整，两个部分，另核对了表中四个停复牌时刻。

另在 2026-12-31 上海时间 05:17，用 Go 1.27.5 和[提交 0410bb14fe77](https://github.com/SisyphusSQ/guanchao-go/commit/0410bb14fe778c96f571f9ed73ec50ad66f9a054)的独立无替换工程，关闭 CGO 和外连，在服务器定时环境以 `RiskEndpoint()` 单独读取深市 002309 的组合风险。2025 年 6 月 3、4 日和 7 月 8、9 日依次为两类并存、其他、其他、无。停复牌另查。该次核对只覆盖自备的组合状态，逐项警示入口在后续提交加入。

### 通过逐项警示端点回放沪深北

2026-12-31 上海时间，用 Go 1.27.5 在 Darwin arm64 的独立工程直接引用[提交 8253f0326511](https://github.com/SisyphusSQ/guanchao-go/commit/8253f03265114e10dfdc4d0cc4c2d2f4213720d9)，无本地替换，关闭 CGO 和外连。按 `Server | Scheduled` 登记自备事实，用 `WarningEndpoint()` 查询。以下各组资料均以人工核定完成时刻作为这一组可用的起点，不代表当时首次披露或实际收件的历史时刻。

沪深沿用第一组九个日期，七个完整，600831 的两个日期仍为部分。核定前 1 纳秒查不到这批记录，两个样本各自最后一个确认日的次日只保留过往项。这是同一批事实在不同入口的核对，样本数不累加。

北市另核两只股票，以下日期均在 2026 年。先看原公告中的安排，再用交易所通知和发行人事后披露确认实施日。后续披露仅核对下列公开索引对应段落，未核阅 PDF 全文。

| 证券 | 原公告与拟定安排 | 事后依据与可确认范围 |
| --- | --- | --- |
| 920575 康乐卫士 | [2026-042 首页](https://www.bse.cn/disclosure/2026/2026-04-29/d1dcff91d07842ba8115aceb72501fad.pdf#page=1)列明 4 月 30 日停牌、5 月 6 日复牌并实施退市风险警示，代码不变 | [11 月 19 日发行人材料](https://www.bse.cn/disclosure/2026/2026-11-19/8fd42ba0bb8141f6bcd2996395e10121.pdf#page=19)第 2、19 页确认 5 月 6 日实施并更名为 `*ST康乐`。当天记一项，不细分事由。另见[交易所两融标的调整](https://www.bse.cn/rzrq_disclosure/200028252.html) |
| 920023 田野股份 | [2026-034 第 1、2 页](https://www.bse.cn/disclosure/2026/2026-04-28/0b9675b13f1048a49f2d5852f18dbc02.pdf#page=1)列明 4 月 29 日停牌、4 月 30 日复牌并实施退市风险警示，代码不变，拟改称 `*ST田野` | [交易所调整通知](https://www.bse.cn/rzrq_disclosure/200028246.html)及[2026-071 首页](https://www.bse.cn/disclosure/2026/2026-12-11/256fb9693d694a0294b220044dece6ca.pdf#page=1)与原公告对照，4 月 30 日按财务类 10.3.1（三）和规范类 10.4.1（六）记两项。后续公告已使用该简称，实际更名日证据不足。未把 12 月新增事项写入 4 月 |

两股两个实施日共三项，均属退市风险警示。两份结果均为 `Partial`，`Delisting` 指向 `true`，`Other` 为 `nil`，`Risk` 为空。前一天缺少证据，不能据此判为无警示。核定前 1 纳秒两份结果都未覆盖，次日只保留已核日的过往项，不能推断延续或解除。

另按[交易所日历](cn-calendar.md)核对，两次预计复牌日均为拟停牌后的下一开市日。5 月 1 日至 5 日为休市。两股各自的拟停、拟复日均缺[实际停复牌依据](stock-suspensions.md)，不能据此确认复牌时刻或成交。

### 在线限制与恢复

**仍未完成个人服务器在线验收。** [逐产品准入](sources/m2-access.csv)未放行三所自动获取。北交所[风险警示交易条款](https://www.bse.cn/jygl_list/200029608.html)的施行日只说明规则版本，不能推断个股警示。Tushare [st](https://tushare.pro/document/2?doc_id=423) 列出警示事件，[stock_st](https://tushare.pro/document/2?doc_id=397) 是逐日名单，受[第三方接入限制](sources/m2-accounts.md#tushare)未调用。[猫爪数据 st](https://meoz.cn/docs/query/stock/st) 使用六位代码与日级标记，缺少明确场所、独立警示原因和撤销链。须先确认[产品权限](sources/m2-accounts.md#meoz)、服务器、留存及展示范围，再用获权的完整身份、正式事件与修订链，在无本地替换的独立工程核对沪深北多标的、多日期、实际交易状态及异常返回。未据此声明自动覆盖。

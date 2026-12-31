# 历史股票池与名称段

`security.History.StockPool` 回答指定场所、日期和信息截止点上有哪些证券属于上市范围、分别用什么代码和简称。它直接使用调用方核实的[历史名录](directory.md)与[上市阶段和名称段](history.md)。不要求交易日历或停牌记录，不能据此判断个股能否交易。

[TickFlow 股票标的池](stock-directory.md#stock-pools)可为当下目录补充退出证券的代码线索。2026-12-31 上海 11:07 的匿名协议核对中，`002711.SZ` 和 `688086.SH` 在沪深退市池出现，未见于同次 A 股池。沪深退市池不含北市范围。两池均未提供代码生效区间、上市或退市日、原简称和更名记录。不要将 `Meta.Collected` 当成公告时刻，也不要用今天的池成员覆盖历史。

## 按稳定键回放

[可运行示例](../examples/stockhistory/main.go)提供一只合成证券的换码、更名、整理和摘牌样本。在仓库根目录执行 `CGO_ENABLED=0 GOWORK=off go run ./examples/stockhistory`。三天都保留 `partial`，因为样本没有覆盖整个场所。

```go
// history 与 directory 均由调用方构造，两者使用同一套稳定键。
scope := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock}
result, err := history.StockPool(ctx, directory, scope, "2024-02-06", asOf)
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, row := range result.Records {
    v := row.Value
    if v.Identity != nil {
        fmt.Println(v.ID, v.Identity.Instrument.Code, v.ShortName, v.Listed.Status)
    }
}
for _, f := range result.Failures {
    fmt.Println(f.Object, f.Err.Kind)
}
```

1. 按自然日选择当时已公开的整版名录，在当日有效范围内按 `security.ID` 联结历史。换码不改变稳定键，复用同一代码的不同证券需分别建键。场所或资产不同不能直接拼接。
2. `HistoricalStock.Identity` 带当日身份、来源原码、有效期和该名录版本的公开时间。若无当日身份，只补入当日已有可见上市阶段的稳定键。已摘牌证券可以被明确排除，无须从当前名录反查代码。
3. `Listing`、`NamePeriod` 分别保留阶段和独立名称记录及其公告、修订和依据。没有独立名称记录时，可使用同日有效且可见的名录简称。两者相异时保留各自依据，汇总 `ShortName` 留空并报告 `security.ErrHistoryConflict`。同日披露时点不明时保留 `model.ErrTimeUncertain`。
4. `Listed.Status` 中 `included` 涵盖在市、暂停上市、整理期和交易结束待摘牌。上市前与已摘牌为 `excluded`，无可靠阶段为 `undetermined`。恢复上市只在有明确依据的日期用新的 `Listed` 记录。不能把暂停上市当作临时停牌或把计划摘牌日当作已执行。
5. `Meta.Source` 是历史资料标识，`DirectorySource` 是名录标识，结果为日级本地计算。保留各资料原始获取时刻及版本与 `Period.Reference` 的对应关系，不能以下载时刻冒充公告时刻。名录覆盖不足或上市证券缺少身份、简称等时，检查 `Failures` 的场所或 `directory`、`listing`、`short_name`。仅对已明确完整的范围才把无记录解释为完整空集。无任何可见依据返回 `model.ErrNotCovered`，不能裁决的冲突保留错误。未声明的名录范围返回 `model.ErrUnsupported`。

### 核对单券与核对可交易范围

已知稳定键时，用 `history.StockAt(ctx, directory, security.HistoryQuery{Scope: scope, ID: id, Day: day, AsOf: asOf})`。它沿用整池的身份、阶段和名称规则。同一份不完整的场所名录可以给出一只股票已经核实的结果。不要把单券 `Complete` 推广到整池。需要按核实的身份查价时，再看[历史日线](historical-daily.md#先核身份再查行情)。

核对简称时用 `StockAt` 或 `StockPool`。如果公告名称段与当日名录不同，可分别读取 `NamePeriod.Value` 和 `Identity.ShortName`，结合版本和日期排查。两者冲突只令汇总简称不确定，独立证实的上市阶段仍保留。[Universe](universe.md#按交易日重建股票池)另需场所日历与停复牌依据，显示名称优先选用当日有效的历史名称段。仅凭它返回的简称，无法判断名录与公告是否一致。

## 读取获权的名称段响应

已核本人账户、具体产品、服务器用法与共享预算时，可单独选择[猫爪日内库客户端](sources/meoz-stocks.md)，按公告日查一页历史名称，或按指定上市状态查一次上退市资料。它不把当前原报直接写入历史。

`meoz.ReadNameChanges` 离线处理调用方有权使用的单页[猫爪数据 namechange v1.0.59](https://meoz.cn/docs/query/stock/namechange)。[调用示例](../meoz/namechange_test.go)使用合成响应，离线函数不注册在线来源、不读取密钥。向 `meoz.Page` 传入原 HTTP 状态、实际获取时刻及原请求的 `Limit`、`Offset`。页大小默认 500，最大 2,000，输入为最多 8 MiB 的 UTF-8 JSON。只接受默认七列，按列名匹配。

| 原字段 | 返回及边界 |
| --- | --- |
| `code`、`symbol` | 完整原码与六位本地代码须一致。按 SH、SZ、BJ 后缀构造沪深北身份。同码不能证明跨期同一证券 |
| `name`、`change_reason` | 保留名称与原因，源空值为 nil。不能从名称或原因推断正式风险状态 |
| `start_date`、`end_date` | 名称段起止自然日，保留空值和未来生效日。缺结束日不能延至今天 |
| `ann_date` | 公告日，源查询的公告日期筛选对此字段生效。不能代替名称开始日 |

输出来源 `meoz.namechange`，方式 `file`，业务日期按上海解释。校验原 HTTP 与业务码，401/403 按拒权停止，429 表示限流，422 为请求错误，1002 表示 `meoz.ErrNotReady`。不能用响应文本猜测额度或输出密钥。响应结构异常、列缺失、坏行分别按 `model.ErrParse`、`ErrProtocol`、`ErrData` 检查。坏行按本页从 1 开始的 `row.N` 定位，其余可用行保留。名称或关键日期为空时保留原字段及缺口。缺失日期在 Go 中为空值，输出 JSON 时省略对应字段。

非空页达到条数上限或偏移量非零时保留 `meoz.ErrPageBoundary`。即使查到短页也只能说明当前请求范围的返回情况，上游明确列出部分股票没有名称段。空页返回 `NotCovered`，不能推断从未改名。跨页需独立核实同一数据版本、查询范围和漏项。确认稳定身份、区间边界、原始公告及修订链之后，再把有依据的日期闭区间填入 `Timeline.ShortNames`。解析器不会自动合成首版事件、修订顺序或补齐全市场历史。

## 来源核对与未验范围

已持有相应权益时还可按[米筐上市变动原因](sources/ricequant.md#上市变动原因)核对沪深单券。另取官方披露和修订凭据后才能填入 `Listing`。当次 CSV 没有完整历史和日内发布时间承诺，不能取代事件版本。

以下三项于 2026-12-30 上海时间核对。

- [MoneyTree 股票目录](stock-directory.md)只提供当次可见的观察日、上市状态及上退市日期。Darwin arm64 上的独立 Go 1.25.0 工程使用主线 `67b53ed`，关闭 CGO 和本地替换，在本机以 `Server | Scheduled` 非交互调用，22:55 一次签发和一次下载。5,903 行中 318 条已退市，另有一条仍在市且退市日在观察日之后，缺少独立总数仍为部分结果。三所各查一个历史身份，002711、688086 与 832317 均有上退市日期。前两只的四个日期与[公告依据](history.md#复核结果与范围)及[沪市上市日的投资方披露](https://static.cninfo.com.cn/finalpage/2020-03-10/1207358081.PDF#page=1)相符。深市摘牌只对照公告安排，沪市另查交易所事后决定。北市只核日期顺序及已退市状态。观察日及目录采集时刻均不能作为历史公告日。
- 独立 Go 1.25.0 开发工程以本地替换对照[公开公告](history.md#复核结果与范围)，用手工核实的单项事实重放 9 个日期。深市 002711 的 2015-08-17 与 08-18 同一代码前后更名，另核暂停上市和整理期。以 2015-08-26 归档的更名回溯为单一依据，前一天尚不可见，当天日内不确定，次日可见。沪市 688086 于 2023-06-30 整理期届满，07-06 交易结束待摘牌仍属上市范围，07-07 终止后保留稳定键并排除。组合事实仅从本轮核实时刻起用于回顾，没有提前到事件当日。各日只核样本，均为部分覆盖。
- 猫爪的[接入说明](https://meoz.cn/api-docs)与[套餐说明](https://meoz.cn/pricing)要求密钥并按权限计数。本轮仅核格式，未取得该产品的真实响应、本人服务器后台、可留存范围和独立展示权限。另查 [Tushare 曾用名](https://tushare.pro/document/2?doc_id=100)与[使用协议](https://tushare.pro/document/1?doc_id=409)，未获得第三方软件接入许可，未接入或发送业务请求。

### 无本地替换的跨期核对

2026-12-30 上海时间 23:11，Go 1.25.0 独立工程以[提交 1c4957eb860d](https://github.com/SisyphusSQ/guanchao-go/commit/1c4957eb860d319dde83751f5d907070364c979e)复核上述沪深九个日期、三个归档截点和两项不应提前给出的摘牌结论，均与手录依据一致。

2026-12-31 上海时间 06:32，Go 1.27.5、Darwin arm64、关闭 CGO 和外连，独立工程直接引用[提交 6481e6adede8](https://github.com/SisyphusSQ/guanchao-go/commit/6481e6adede88272d8308c7fbc5213bdf0e2b253)。按同一稳定键和日期对照 `StockAt` 和 `StockPool`，共七只、二十个券日，含前述九个日期，未再查询行情。名称段和名录可来自同一公告，因此两种方法返回一致不证明上游独立。

| 场所 | 券日数 | 单项依据与边界 |
| --- | --- | --- |
| 深市 | 8 | 002711 在[上市前一天、更名前后、暂停上市及整理期](history.md#复核结果与范围)共六日，另核[000001 在市两日](historical-daily.md#本机核对与缺口)。未把 2021-07-15 拟摘牌日填作已执行 |
| 沪市 | 5 | 688086 在 2023-06-08、29、30 日的整理期，07-06 结束交易但仍在上市范围，07-07 已摘牌。最后一日只有稳定键和排除依据，不回填当日身份 |
| 北市 | 7 | [安徽凤凰旧码与新码、万达轴承首日](historical-daily.md#本机核对与缺口)三日，另按[两股警示前后公告](risk-history.md)核四日。920575 的实施日简称有后证，920023 的实际更名日未证，2026-04-30 简称留空。这四日均未提供独立上市阶段 |

单券十六个完整、四个部分。按上市范围判断十四个纳入、两个排除、四个未知。整池二十次均为部分结果，未达到市场全量。除两条有单份归档日期的更名记录外，其余十八项只从本次资料核定时刻起回放，提前 1 纳秒均不可见。另用合成的名录冲突核对两份简称依据和空汇总，未把合成冲突计入上述事实。

安徽凤凰 2025-09-30 只使用 832000，10 月 9 日只使用 920000。在换码前查新码、换码后查旧码，这份样本中均无候选。旧码当日的[个股文件与截面缺口](historical-daily.md#个人服务器实测)不能改写历史身份。

另见[广道、云创的换码和摘牌核对](risk-history.md#北市换码前后的警示和摘牌)。按稳定键串联警示原码和当期身份，分开核实拟摘牌日和实际退出。该组未计入上表。

**尚缺个人服务器在线历史验收。** 取得允许后台查询及相应留存的正式历史产品和凭据后，按[用途表](sources/m2-access.csv)核对接口、版本及限额，再用无本地替换的独立工程覆盖沪深北跨期身份、退市后回查、更名、暂停与恢复、公告更正、分页和缺报。目录快照、离线合成响应和人工摘取公告均无法独立证明以上范围。

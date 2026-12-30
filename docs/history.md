# 按日查询上市阶段、名称和风险警示

`security.NewHistory` 使用调用方自备的历史名录和状态变更依据。给定稳定身份、业务日与信息截止时刻，返回在该日有效且截至该时点可知的状态。此对象不附送名录或连接行情服务。个股临时停复牌和成交情况另查。

查询多个证券的历史代码、简称和上市范围可直接调用 [History.StockPool](stock-history.md)。它能在缺少交易日历和停复牌记录时独立回查上市范围。

## 从场所日历查询历史

在仓库根目录运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/history`。[合成示例](../examples/history/main.go)按本人服务器定时使用的条件分别注册上市和警示资料，先用[场所日历](calendar.md)筛出开市日，再在同一个信息截止点查询同一证券。示例中警示类别和简称同时变化，上市阶段保持不变。

```text
2024-06-03 雨辰 listed none
2024-06-04 ST雨辰 listed other
```

1. 通过有历史依据的[证券目录](directory.md)确认 `security.ID`、市场、场所及资产类别。换码前后沿用相同的稳定键。当前目录已经移除的证券仍然保留在历史资料中。
2. 将每个 `Scope` 和 `ID` 对应的全部版本放入一份 `security.Timeline`。用 `security.NewHistory(source, timelines)` 建立只读副本，`source` 使用可公开的自定义来源标识。构造完成后可并发查询。
3. 用 `h.Lookup(ctx, security.HistoryQuery{Scope: scope, ID: id, Day: day, AsOf: cutoff})` 取得 `model.Result[security.State]`。单独查询自然日时也能查到当天生效的事件，不会因此认定场所开市。判断交易日时用同一市场和场所的 `Calendar.Lookup` 或 `TradingDays`，传入相同的截止时刻。
4. 读取已确认的字段，例如 `r.Records[0].Value.Listing.Value`。先检查错误、记录数量和字段是否为 nil。缺少名称的资料仍可能有确切的风险记录。

## 记录与时点

| 输入 | 用法 |
| --- | --- |
| `Timeline.Listings` | `[]security.Period[security.Listing]`，记录上市、暂停上市、恢复上市、整理和摘牌等阶段 |
| `ShortNames`、`FullNames` | 各自用 `[]security.Period[string]`。证券简称和公司全称分别生效，不能按其中之一补另一个日期 |
| `Risks` | `[]security.Period[security.Risk]`，独立记录风险警示的实施、变化及撤销。不依赖名称前缀 |
| `Period.Key`、`Reference` | 在同一证券和同一维度内为每个事件指定唯一键。可另附公开的依据编号，勿放凭据、正文或原始响应 |
| `Dates`、`Planned` | `Dates` 是证据覆盖的生效日期闭区间。可另填原计划日，不能仅凭计划生成实际状态。只有当前快照时起止日都填快照日 |
| `Published`、`Revised` | 首次公开时间及本版更正公开时间。只知道日期时使用 `Day` 和发布地时区，不能把当日零点当成公开时刻 |

例如 3 月 5 日起暂停上市、3 月 12 日恢复上市，且有证据覆盖整个期间，则暂停记录截至 3 月 11 日，恢复记录用新的事件键，自 3 月 12 日起填 `Listed`。只有 3 月 5 日的状态快照时，不能补成整段暂停。已收到终止决定但仍在整理期的日期也不能提前填成 `Delisted`。

每种状态按事件键独立选择[最新可知版本](time.md)。更正时保留原键与首次公开时间，另存带 `Revised` 的整版记录。先选版本再看日期，更正若将实施日移出查询范围，旧版不会重新出现。更正公开前仍可查询当时的版本。同一天可以同时发生改名、警示变更和上市阶段变化。完全重复的同版记录只计一次。同一维度存在两条独立且重叠的可见记录时，保留冲突，不能按录入顺序选取。

## 历史状态表

| 维度 | 已确认的值 | 解释 |
| --- | --- | --- |
| 上市 | `BeforeListing` | 有明确上市前证据。资料缺失不能推出尚未上市 |
| 上市 | `Listed` | 正常上市或有依据的恢复上市 |
| 上市 | `ListingSuspended` | 暂停上市，与临时停牌分开 |
| 上市 | `DelistingPeriod` | 退市整理，仍须另看开市日及个股停牌 |
| 上市 | `TradingEnded` | 交易结束，仍待摘牌 |
| 上市 | `Delisted` | 已终止上市，历史键仍可查询 |
| 风险 | `NoWarning` | 有依据确认无风险警示 |
| 风险 | `OtherWarning`、`DelistingWarning`、`BothWarnings` | 其他风险警示、退市风险警示、两者并存。撤销其中一类后可能仍有另一类 |
| 任一 | nil | 该字段未请求、缺证据或有冲突，结合失败项判断 |

只知道摘牌安排时，等待实际依据再补终止上市记录。后发披露可用于回溯核验，不能将其可知时间提前至实施日。所选日期落在区间之外时，不延用上一个状态。

## 客户端和错误

完整查询使用 `History.Lookup`。通过[公共客户端](client.md)查询时，`h.RegisterListing(client)` 和 `h.RegisterRisk(client)` 默认只声明本机使用。两者都按 `model.MethodCustom`、日粒度、单页返回，只声明有相应输入的市场、场所和资产范围。日期与版本覆盖仍以查询结果为准。

本人服务器定时调用时，将 `env := guanchao.Server | guanchao.Scheduled` 传给 `guanchao.WithEnvironment(env)`。确认每项资料都允许这两种用途后，分别调用 `h.RegisterListingFor(client, env)` 和 `h.RegisterRiskFor(client, env)`。只获准一项时仅注册该项。即使来源相同，某端点只允许服务器或只允许定时使用时，组合环境下对它的 `Check` 和 `Query` 都会返回 `model.ErrUnsupported`。环境声明不启动任务，也不改变上游许可或披露时点。

| 端点 | 能力 | 本次请求字段 |
| --- | --- | --- |
| `security.ListingEndpoint()` | `security.listing` | 上市阶段、简称和全称 |
| `security.RiskEndpoint()` | `security.risk` | 风险警示 |

- 全部请求字段已知时返回一条完整记录。部分已知时保留该条记录并返回 `model.ErrPartial`。`Failures[].Object` 标记 `listing`、`short_name`、`full_name` 或 `risk`。
- 范围未声明时为 `model.ErrUnsupported`。范围内没有该身份或该日没有任何已公开依据时为 `model.ErrNotCovered`。全部字段均无法确认且存在冲突或时间不确定时，结果为 `model.Failed`，保留字段级原因。
- 进程内用 `errors.Is` 判断 `security.ErrHistoryConflict`、`model.ErrVersionConflict` 或 `model.ErrTimeUncertain`。倒置日期、空事件键或无效类别在构造时按 `model.ErrData` 拒绝。

## 复核结果与范围

**合成回归**。运行 `CGO_ENABLED=0 GOWORK=off go test ./security`。[历史用例](../security/history_test.go)逐日核对合成生命周期中的 12 个日期，覆盖上市前后、两种名称分日变化、警示并存及撤销、暂停及恢复上市、整理、交易终止和摘牌后查询。另测更正移动生效区间、同日多事件、重叠冲突、仅有当前快照和端点范围。

**公告单项核对**。2026-12-29，独立 Go 模块以本地替换导入 SDK，用人工整理的三只证券、12 组日期和 16 项单独事实对照。四次风险端点和十次上市端点查询符合手写预期，三处缺证据的查询保持未知。可按下列入口独立抽查。

| 事件 | 公开核对入口 |
| --- | --- |
| 上市、普通更名、退市风险警示、暂停上市、退市整理 | [上市日回溯](https://static.cninfo.com.cn/finalpage/2017-01-25/1203051413.PDF#page=1)、[更名依据](https://static.cninfo.com.cn/finalpage/2015-08-26/1201492354.PDF#page=1)、[警示回溯](https://disc.static.szse.cn/download/disc/disk02/finalpage/2020-01-18/0832d10b-5a53-45a0-9a59-ec0d10d7f821.PDF#page=1)、[暂停上市公告](https://disc.static.szse.cn/download/disc/disk02/finalpage/2020-05-12/8cb7ac43-f2e4-43b7-9286-958d51072bf7.PDF#page=1)和[整理及摘牌安排](https://disc.static.szse.cn/disc/disk02/finalpage/2021-07-14/56e4f1c7-ab66-4324-9f5b-26ac01743d7b.PDF#page=1)。未用最后一份安排推定摘牌已经执行 |
| 整理期届满与实际终止日 | [上市日回溯](https://edu.sse.com.cn/attention/c/5721787.shtml)、[风险警示](https://www.sse.com.cn/disclosure/magin/announcement/ssereport/c/c_20220505_5701824.shtml)、[整理期说明](https://star.sse.com.cn/disclosure/listedinfo/announcement/c/new/2023-06-14/688086_20230614_746M.pdf#page=2)、[摘牌公告](https://www.sse.com.cn/disclosure/announcement/listing/stock/c/c_20230630_90235185.shtml)和[交易所事后决定](https://www.sse.com.cn/disclosure/credibility/supervision/measures/ident/c/10750672/files/19790986b0de4dfbb077cde956b648b2.pdf#page=2) |
| 撤销退市风险警示后仍有其他警示 | [发行人变更公告](https://disc.static.szse.cn/disc/disk03/finalpage/2025-06-03/464717f9-a5a0-4ea4-accc-5963720b57dd.pdf#page=1)及[后续披露](https://static.cninfo.com.cn/finalpage/2025-07-07/1224085254.PDF#page=1)核对简称和警示类别的变化，不判断实际成交 |

对上交所 2022-05-05 的风险警示公告和 2023-06-30 的摘牌公告，另核发布前、发布日内及次日三个时点，六次结果均符合公告自身的日精度。其余回溯资料采用人工组合版本的实际可用时刻。以上结果不证明全市场最早披露、整段连续历史或自动下载权限。真实原件和私有输入不随 SDK 发布。使用者须自行核实[资料取得、处理及留存权限](sources/access.md)。

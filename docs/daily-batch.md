# 沪深北未复权日线与批次查询

`stock.QueryDailyBatch` 对同一来源逐个执行 [QueryDaily](stock-daily.md)，按输入位置保留每只股票、每个日期段的记录、缺口与错误。适合少量已选标的的个人非商业研究。不会自动枚举市场、重试、换源或合并不同快照。

## 来源与使用条件

2026-12-30 按[分产品使用范围](sources/m2-server.md)补核日线路径，准入版本 `2026-12-30.10`。两家在线日线均须由本人确认 `admission.PersonalResearch`，支持本机 `Local` 及本人控制的 `Server`、`Scheduled` 环境。禁用 `Offline`，不提供实时服务、共享访问或调度器。调用方须在查询前独立核实**完整身份、有效日期、人民币 A 股、适用单位和具体使用授权**，再将核实的标的列入 `ConfirmedCNY`。可查[股票目录](stock-directory.md)核对当前资料，历史身份须另据当时的资料。准入与后台运行实证分开记录。

<a id="moneytree"></a>
### MoneyTree

- 按[公开接口](https://money-tree.eyunzhu.com/api)、[数据说明](https://money-tree.eyunzhu.com/data-sources)和[盘后定时任务说明](https://money-tree.eyunzhu.com/articles/daily-market-data-pipeline)读取未复权个股文件或按日截面。仅保留本人研究所需校验与版本，不扫库，不转发。共享出口匿名签发、签发缓存命中与主站直链合计每分钟 5 次、每小时 50 次、每天 200 次。不同客户端和进程需自行协调。
- [沪深候选代码段](tdx.md)沿用原约定。北市以 `CN:BJSE:stock:920xxx` 构造原码 `920xxx.BJ`。按[北交所切换通知](https://www.bse.cn/important_news/200026735.html)，存量股票自 2025-10-09 启用新码。普通入口 `moneytree.NewClient` 只接受自该日起且在所选代码各自有效期内的北市记录。有效期由调用方核实，不能把切换日当作所有标的的上市日。切换前的北市查询返回 `model.ErrNotCovered`，包括未单独核实的早期 920 发行。需要核实旧码或原生发行的 920 时请用[独立历史入口](historical-daily.md#moneytree)。两者均不根据[新旧代码表](https://www.bse.cn/code_mapping/200025792.html)自动拼接旧行情。
- [MoneyTree 字段说明](moneytree.md)列出手数按每手 100 股、千元按 1,000 元换算的规则，量额不含盘后成交。空金额使该行失败。可以查到上海当地今天，实际末日和更新时刻随文件，不能保证已齐。每次查个股都要读取整份文件。多只股票同查一个日期时优先选 `ByDate`，复用最近一次已成功取得的截面。

<a id="tickflow"></a>
### TickFlow

- 仅用[免费研究入口](https://docs.tickflow.org/zh-Hans/quickstart)，按[匿名批量查询接口](https://docs.tickflow.org/zh-hans/api-reference/k线数据/批量查询-k线数据)每次查一只股票，指定 `period=1d`、`adjust=none`。共享出口每分钟最多 60 次。不对外提供查询与行情原文。个人存储限本人控制的本地设备，不能据此推定其他云端存储或共享权利。
- [数据口径与授权](https://docs.tickflow.org/zh-Hans/faq)明确的量额范围限 2024 年以来沪深 A 股及 ETF 日线。`tickflow.NewClient` 仅查沪深人民币 A 股，成交量为手、金额为元，可能舍弃零股，含大宗交易，不含盘后固定价格交易。北市量额换算及成交范围仍未核。[北市独立入口](beijing-bars.md#tickflow)按证券和有效期读取原数，标准日线另须提供量额依据。
- [TickFlow 日线](tickflow.md)仅接受 2024-01-01 起至上海当地今天之前的已结束日期，区间自然日数加一不能超过单次 10,000 行上限。跨界窗口请显式分段。原生整周、整月与日线聚合另见[周期说明](stock-periods.md#tickflow)。

## 批次和分段

[公开示例](../examples/dailybatch/main.go)查询 2025-10-09 和 10 日两个交易日。先确认本人有权使用对应来源、样本股票均为人民币 A 股、当日应有记录且出口额度充足，再选择一条命令。默认不访问网络。MoneyTree 查沪深北三只，按日期优先排成六个单日请求，成功时只签发和下载两个文件。TickFlow 查沪深两只，按证券取完整两天，共两个请求。运行在个人服务器定时任务中时加 `-scheduled`。

```sh
go run ./examples/dailybatch -source moneytree -personal-research
go run ./examples/dailybatch -source tickflow -personal-research
```

已有客户端和选源声明时，传一组 `DailyRequest` 即可。以下示例将一只股票按自然年拆段，另一只股票单独查一段。每个新段的首日必须递增、晚于原起点且在原区间内。分段保留首尾日与原顺序，不会遗漏或重叠。降序时先查较晚的区间。

```go
parts, err := stock.SplitDaily(q, "2025-01-01", "2026-01-01")
if err != nil {
    return err
}
items, batchErr := stock.QueryDailyBatch(ctx, client, sel, append(parts, another))
for _, item := range items {
    if item.Skipped {
        // 因此前拒权、限流、额度不足或取消而未再查询。保留范围和停止原因。
        continue
    }
    r := item.Daily.Result
    fmt.Println(r.Completeness, len(r.Records), len(r.Failures), len(item.Daily.Gaps), item.Err)
}
return batchErr
```

- `Expected` 为调用方确认的完整应报日集合。分段时保留 `nil` 未核日历、非空集合和显式空集合的区别。先取[场所计划](cn-calendar.md)，再核实实际开市、代码有效期及[停复牌](halts.md)。仅在有全天停牌依据且该来源明确不应报行时排除当天，保留外部依据。应有未报记入 `Gaps`，超预期行匹配 `stock.ErrUnexpectedDay`。单个零成交量或缺行都不能证明停牌。
- 不传 `Expected` 时，`Complete` 只能表示实际查询按协议结束，不能证明全部应报日期已经覆盖。MoneyTree 按日模式跨日只取显式列出的日期，要求集合非空。一个多日分段若明确没有应报日，不能据此伪造已读的空文件。需要核对非预期日期时改用本人获准的个股模式，重新核算预算。
- 相同证券不同段的 `DailyResult` 各自保留 `Duplicates`、`Conflicts`、`Gaps` 及已归一记录。自行传入重叠区间不会自动去重。保留 `Request` 和下标，检查每项 `Err` 及 `Result.Failures`。至少一项成功且另一项失败时，总错误匹配 `model.ErrPartial`。同一项内的部分成功也保留。已跳过或分派前拒绝时没有完整来源结果，不能调用空值判断来替代错误检查。此时零值 `Result` 不满足 JSON 编码契约。持久化请逐项提取状态和错误分类，只对有结果的项编码来源记录。
- 窗口越界匹配 `model.ErrNotCovered`，未开通的场所或未加入确认列表的身份匹配 `model.ErrUnsupported`。这些情况不影响其他标的。请求被拒、限流、额度不足或取消后停止余下查询，分别检查 `model.ErrUnauthorized`、`model.ErrRateLimited`、`model.ErrQuota`、`model.ErrCanceled`。总上下文到期时匹配 `model.ErrTimeout`。单次取页超时保留该项失败，仍可处理其他独立请求。只在核实恢复条件后单独重提必要范围，不自动补取。要控制逐页续点，另用[原始分页接口](pagination.md)，逐页记录仍需自行归一和核对跨页覆盖。
- 两家都没有逐行定稿时刻。即便返回已结束的交易日或文件，仍为 `stock.Provisional`。检查 `DailyBar.RecordQuality()` 及 `Status`，不要根据采集时间、文件名、相同价格或批次完整性推断定稿。交易日按上海当地日期，`Collected` 是取得时间，`Version` 标识字段口径，均不能证明历史可见性。

## 开发期实测

2026-12-30 上海时间 23:02 至 23:05，在 Darwin arm64 使用独立 Go 1.25.0 工程，关闭 CGO 和工作区，本地模块替换，匿名单跳读取。查询前取 MoneyTree 当前清单核实三个身份、场所和人民币。清单缺独立总数，仍为部分结果。核对单券与全量验收分开。以下区间内已取记录全部未定稿，分别以独立 CSV、JSON 解码和精确有理数复核价格、股数及元金额，未见换算差异。

| 样本 | MoneyTree 个股文件观测首日 | MoneyTree 核实的查询结果 | TickFlow SDK 核实的查询结果 |
| --- | --- | --- | --- |
| 600000.SH | 1999-11-10 | 2024-01-02 至 2026-12-30，726 条 | 2024-01-02 至 2026-12-29，725 条 |
| 000001.SZ | 1991-04-04 | 2024-01-02 至 2026-12-30，726 条 | 2024-01-02 至 2026-12-29，725 条 |
| 920000.BJ | 2017-03-29 | 2025-10-09 至 2026-12-30，301 条 | 本轮未开放，后续原报样本见[北市核对](beijing-bars.md#tickflow) |

查询从元旦或北市切换日开始，元旦后首个计划开市日是 2024-01-02。三份 MoneyTree 个股文件最后日期都是 2026-12-30。TickFlow 分年度及末段查询，按已结束日的边界止于 12 月 29 日。沪深早于 2024 年的 TickFlow 请求、查询当天的 TickFlow 请求及早于切码日的北市请求在发送前即报未覆盖，其他区间照常取得。所列记录数与对应计划开市日数相同，不代表对未来文件作出保证。

**文件首日不能代替交易所上市日或代码生效日。** 例如北市当前代码文件的最早记录早于目录列出的 2020-12-23，也早于[发行人年报](https://www.bse.cn/disclosure/2026/2026-04-21/00b09b603c6f4560b79b71e972a04284.pdf#page=6)列出的北交所上市日 2021-11-15，更早于 2025-10-09 的存量代码切换。未认定此前的身份和期间。000001.SZ 清单给出 1991-04-03，文件次日才有记录，原因未核。

### 同日对照

按证券和上海交易日期匹配两个不同服务的匿名原价，差值为 MoneyTree 减 TickFlow。共同窗口内未见单边缺日。使用两家服务不证明各自上游独立，也没有指定哪家为权威值。

| 样本 | 匹配日期数 | 四价不同项数 | 成交股数有差日期及累计差 | 元金额有差日期及累计差 |
| --- | ---: | ---: | --- | --- |
| 600000.SH | 725 | 0 | 717 日，−22 股 | 0 日，0 元 |
| 000001.SZ | 725 | 0 | 720 日，−523 股 | 142 日，+5.17 元 |
| 920000.BJ | 300 | 0 | 未核 | 未核 |

北市仅用一次本机协议调查对照切换日至 2026-12-29 的四价，没有用沪深约定解释量额。两家合计对照 7,000 项四价。量额差异可能涉及零股、精度或统计规则，逐日原因未证，保留差值，不做强制取整。

### 异常与验收缺口

- 首轮在应用注入的传输内等待签发额度，首个 2025-10-09 的沪市按日请求在发出前超过单次时限，记录签发超时。其他五项仍取得。随后独立补核同日三只股票的个股文件与日期截面，18 个量价字段相符。避免在已有请求时限内等待外部配额，宜在调用前按共享预算排好窗口。两轮 MoneyTree 共实际发出 10 次签发和 10 次对应文件请求，含一次清单。TickFlow 共 11 次 GET，含一次北市原始价格比对和两次空窗口调查。
- TickFlow 对 2024 年元旦和 2026-12-26 至 27 日周末返回 HTTP 200 及空 `data` 对象，没有证券键。初次实测按协议异常报告，随后将日线空对象改为 `model.NotCovered`。带确切证券键的七列空数组才是完整空集。该修订、触顶保留可用行、拒权停发、全天停牌和零成交的边界均有受控测试，未重复访问在线服务。
- 与 v0.1.0 相比，`QueryDaily` 签名不变，新增批次、分段与已核的北市子集。TickFlow 日线的 `MaxRows` 记录当次请求条数上限，触顶时检查 `stock.ErrSourceLimit` 和 `guanchao.ErrTruncated`。消费方不能只检查协议错误或依据短页推断全量。
- 开发期已覆盖多标的、多日期及真实空窗口。后续[三地同窗复核](reconciliation.md#paired-301)补充了无本地替换、本人的非交互服务器逐券消费。五券共五次签发、五次下载和五次 TickFlow 查询。第二券首次尝试在签发前因等待额度超时，改为在调用前等待，只继续未发出的四券。该轮未覆盖整日停牌与明确零成交，另缺北市量额独立单位依据及上游可追溯性。正式复验需对照相同版本、完整身份、场所日历、可见时间和独立授权资料，不将本机受控 `Server | Scheduled` 分派当作服务器实测。

### 另核批次边界和整日停牌

2026-12-30 的独立工程 [956732083021](https://github.com/SisyphusSQ/guanchao-go/tree/95673208302181d59cf2d0837a3b298de83252da) 在本人服务器用 `Server | Scheduled` 无本地替换运行。MoneyTree 四项批次中，920000.BJ 的 2025-09-30 在该路径范围外。保留前一项沪市结果，后续该股 2025-10-09 起的 301 行及深市 726 行仍可用。TickFlow 分段批次中，600000.SH 的 2023-12-29 也超出范围，后续 000001.SZ 的四段仍取得 725 行。两处均由本地范围检查返回未覆盖，未为越界项发请求。

2026-12-31 另核[沪市个股停复牌](reconciliation.md#halt-window)。实测排除了 6 个整日停牌日，复牌日有行。

### 有零成交报道，为何日线还是缺失

[2005 年年报摘要](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=141814&stockid=000803)可核对金宇车城当时的证券代码。[当年报道](https://finance.sina.cn/sa/2005-12-07/detail-ikkntiak9766218.d.html?vt=4)称 000803.SZ 在 12 月 6 日参与竞价、全天没有成交。报道只用于选样，不能替日线填写数值。

上海 2026-12-31 11:00，本人服务器独立模块 [69f9ff0b6df6](https://github.com/SisyphusSQ/guanchao-go/tree/69f9ff0b6df628fa6f7e516958b57510c295dbcc)，Go 1.27.5、Darwin arm64、关闭 CGO、无本地替换。MoneyTree 原价文件签发和下载各一次，核对 2005-12-05 至 07 三个应报日。前后两日各一行，四价和量额共 12 项与原报相符。6 日没有行，`QueryDailyBatch` 保留邻日和 `Gaps` 中的 6 日，整批为 `partial`。不能从缺行判断当日停牌，也不能把这份记录当成原报明确给出的零量零额。

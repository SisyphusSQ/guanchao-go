# 公司行为的披露回放与实施事件

`equity.NewBook(source, plans)` 读取调用方有权处理的沪深北股票结构化资料。`source` 使用[自定义来源](client.md)的公开名称。每条记录给出[完整证券身份](instrument-id.md)，包括市场、场所、资产类别和本地代码。方案只在同一证券下关联。记录不要求证券当前仍上市。该入口不联网，不下载公告，不启用[待核的内置来源](sources/admission.md)。

## 先选披露版本，再按用途查日期

- `book.Plans(ctx, equity.PlanQuery{ID: id, AsOf: t})` 返回每个方案在 `t` 可知的最新版。指定 `PlanID` 可以只查一个方案。`History: true` 返回该截止点之前含当时的完整版本链。预案、延期、取消均可查。
- `book.Events(ctx, equity.EventQuery{ID: id, AsOf: t, Dates: dates})` 查询实施日落在闭区间内的逐项事件。`By` 可以选择其他日期，`Kinds` 限定行动种类。按业务日、方案号、种类排序。相同日期的派息、送股、转增分别返回，每项保留方案出处和自身的 `Action.Reference`。
- 在客户端用 `book.RegisterPlans(c)` 与 `book.RegisterEvents(c)` 分别注册本机查询，再按 `model.MethodCustom` 选择同一个来源。端点分别为 `equity.PlanEndpoint()` 和 `equity.EventEndpoint()`。

在本人服务器定时离线回放时，先分别核实方案与实施事件的使用许可。按[示例](../examples/actions/main.go)用 `env := guanchao.Server | guanchao.Scheduled | guanchao.Offline` 和 `guanchao.WithEnvironment(env)` 配置客户端。方案用 `book.RegisterPlansFor(c, env)`，实施事件用 `book.RegisterEventsFor(c, env)`，需要哪一路就注册哪一路。两条声明互不授权，均不启用网络产品。直接调用账簿方法不经过客户端环境检查。

客户端中未注册的端点、场所或未获全套环境许可的路径返回 `model.ErrUnsupported`。已注册的查询仍需按证券、时点和日期判断资料是否覆盖。下例直接查询自备账簿。

```go
q := equity.EventQuery{
    ID: id, AsOf: cutoff, Dates: interval, By: equity.ExDate,
    Kinds: []equity.Kind{equity.CashDividend},
}
r, err := book.Events(ctx, q)
if err != nil {
    return err // 也可逐项核对 r.Failures 与 r.Records
}
for _, row := range r.Records {
    e := row.Value
    if e.Action.Tax != equity.Gross || e.Action.Amount.Currency != currency {
        return model.ErrData
    }
    use(e.Date, e.PerShare, e.PlanID, e.Version, e.Reference)
}
```

`Complete` 只描述调用方所交资料在该查询下的结果。完整空集可能表示截至当时没有已披露的实施事件。资料中没有该证券或找不到指名方案返回 `model.ErrNotCovered`。计算历史收益或估值前还须独立确认已收齐所需范围，不能据空集断定市场上没有其他行动。

## 方案身份和状态

`Plan` 嵌入 `Disclosure`。同一证券的同一方案保持稳定 `PlanID`，分批实施或互相独立的方案分别编号。每个版本都是完整快照，修改时要保留仍然适用的项目。`Version` 标识本版，`Replaces` 指向本资料集中被替代的上一版，起始版留空。`Reference` 和项目级的可选 `Action.Reference` 填可公开的公告号或定位，私有请求地址及密钥不要写入输入。

`Published` 记录**本版实际公开时间**，不能用会议日、报告期末、登记日或下载时刻替代。只知道披露日时填 `model.Publication{Day: day, Zone: "Asia/Shanghai"}`，当日盘中无法证明已经公开，返回 `model.ErrTimeUncertain`。精确发布时间包含在可见范围内。详见[时间契约](time.md)。

| 状态 | 历史查询与计算处理 |
| --- | --- |
| `Proposed`、`Revised`、`Approved` | 保留预案、调整和审议通过的条款。尚不生成实施事件 |
| `Postponed`、`Cancelled` | 延期或取消使旧版安排失效。重新实施须有下一版明确的实施条款 |
| `Implemented` | 已有正式实施依据。只有所查项目的对应日期也已到，才生成该日期的事件。后续补充或更正继续链接前一版 |

先排除未来披露，再校验可知的版本链。完全重复的披露或相同条目只用一次。多个独立最新版本、循环、缺少显式前序、披露顺序矛盾和同种项目冲突报告 `equity.ErrPlanConflict`。披露时点精度不足或确切时刻相撞分别检查 `model.ErrTimeUncertain`、`model.ErrVersionConflict`。缺口不妨碍其他方案按自身证据返回。

## 五种日期各有依据

`Action.Planned` 保留预计日期。`Action.Dates` 只填来源已经证实的实施条款或事实。两组日期都可以缺项。`AsOf` 限制披露版本，并按上海当地自然日排除未来业务日期。结果精度为日，不能据此声称某盘中时刻账户已经收款。

| `EventQuery.By` | 读取 `Dates` 中的字段 | 用途 |
| --- | --- | --- |
| 空值或 `EffectiveDate` | `Effective` | 根据实施依据核对执行日。缺少执行日不能挪用其他日期 |
| `RecordDate` | `Record` | 核对权益归属登记日。增发未给出此日期时不推定登记 |
| `ExDate` | `Ex` | 核对除权除息日，供价格调整或明确按除息日统计的股息率使用。增发未明确除权时不以上市日补齐 |
| `ListingDate` | `Listing` | 新增股份上市日，不含现金项。上市不保证解除限售 |
| `CreditDate` | `Credit` | 查已确认的现金或股份到账日。计划代派日仅存 `Planned.Credit`，不能代替到账证据 |

[深交所关于除权除息日的说明](https://www.szse.cn/www/investor/index/update/t20211222_590340.html)区分权益登记日和次一交易日，并保留另有规定的情形。这里不按自然日加一，不自动套用下一交易日。已发布实施条款但缺少适用的日期时报告 `equity.ErrMissingDate`。只有计划日时，日期未到不产生事件，届期后仍缺证据则报告缺口。后续确认需要新增披露版本，不能覆盖早期公告。

## 每股归一与原始基数

`Base` 表示“每多少股”的正整数原始基数，和公司总股本、实际参与分配股数分开。`Amount`、可选 `Price` 和 `Issued` 使用[带单位的精确数值](values.md)。公开的 `Action.PerShare()` 可复核单条比例，事件在 `Event.PerShare` 直接给出计算结果。单条比例函数不判断方案是否生效。

| 种类 | 原始资料和复算规则 |
| --- | --- |
| `CashDividend` | 金额先换成原币种主单位，再除以 `Base`。`Tax` 为 `Gross` 含税、`Net` 扣税后或空值未注明。税前计算必须显式核对 `Gross`，不作税费或汇率推算 |
| `BonusShares`、`Capitalization` | 送股或转增股数除以 `Base`，分别得到新增股数与原股数的比值 |
| `Split` | 拆并后总股数除以 `Base`，例如三股合一为 1/3。该比例已含变更后的全部股份 |
| `RightsIssue` | 可配股数除以 `Base`。`Price` 是每股认配价，`Issued` 另记实际新增总股数。实际认购量和价格缺失时留空，不以认配比例反推 |
| `Placement` | `Amount` 直接给增发总股数，`Base` 和 `PerShare` 为空。若有 `Price`，总股数乘每股价格可核对发行总额 |

每股现金或股数以 `*big.Rat` 保持精确分数。金额的币种沿用 `Action.Amount.Currency`。`Event.IssuePrice` 是转换为发行币种主单位的每股价格，原价仍在 `Action.Price`。需要十进制输出时用 `model.FromRat` 明确小数位和舍入方式，不能在中间步骤按账户零股规则取整。缺少每股基数时保留原始项目和失败，`Event.Issue` 为 `missing_base`，`PerShare` 为空。其他条款异常可见 `invalid_terms`。使用 `errors.As` 提取 `*equity.PlanError`，定位方案、版本和种类。不能把异常项目或缺失的配股价格带入复权。

## 复现与实测边界

运行 `GOWORK=off CGO_ENABLED=0 go run ./examples/actions` 查看[合成示例](../examples/actions/main.go)。年内方案从每十股派 2.50 元变为派现并送 3 股，除权日分别得到每股 0.25 元和 0.30 股。5 月 24 日为预计代派日，5 月 27 日的后续披露才确认实际到账日。运行 `GOWORK=off CGO_ENABLED=0 go test -v ./equity` 检查[时点回放、取消、延期、重复、缺基数和同码隔离](../equity/book_test.go)。

2026-12-29 在独立 Go 模块中人工录入下列公开公告的单项事实并离线核对。仓库不附公告原件、账户资料或批量原始数据。日期精度的资料在披露日盘中报时点不确定，次日才确认可见。

| 证券与依据 | 核对结果 |
| --- | --- |
| 比亚迪 A 股 002594，[2025-026](https://static.cninfo.com.cn/finalpage/2025-03-25/1222881514.PDF)、[2025-033](https://static.cninfo.com.cn/finalpage/2025-04-23/1223212684.PDF)、[2025-047](https://static.cninfo.com.cn/finalpage/2025-07-22/1224237000.PDF)及[年度报告](https://static.cninfo.com.cn/finalpage/2026-03-28/1225045351.PDF#page=105) | 2025 年 3 月 25 日初始预案仅现金，4 月 23 日调整后增加送转。6 月 7 日股东会决议披露日及 2025-043 编号以实施公告和年报回查。7 月 22 日披露实施条款。7 月 28 日三项登记且除权事件为零，29 日三项除权除息。每十股含税 39.74 元、送 8 股、转增 12 股，分别得到 3.974 元、0.8 股、1.2 股。代派安排只作计划，不证明个人实际到账 |
| 中信证券 A 股 600030，[认配提示](https://static.cninfo.com.cn/finalpage/2022-01-24/1212251276.PDF)及[上市公告](https://static.cninfo.com.cn/finalpage/2022-02-10/1212332253.PDF) | 2022 年 2 月 15 日上市。每十股可配 1.5 股，每股 0.15 股，认配价 14.43 元。实际配售 1,552,021,645 股按独立字段核对 |
| 众合科技 000925，[上市公告书第 8 页](https://static.cninfo.com.cn/finalpage/2024-07-29/1220740698.PDF#page=8) | 2024 年 7 月 31 日尚未上市，8 月 1 日新增 130,209,496 股。乘以发行价 5.25 元为 683,599,854.00 元。该次上市首日不除权，新增部分当日可流通量为零 |
| 中达安 300635，[2024-020](https://static.cninfo.com.cn/finalpage/2024-04-02/1219502598.PDF) | 按终止审核公告登记撤回，查询未产生新增上市事件 |

上述核对限于选定的公开字段和相应回放，不验证自动公告解析、行情接口、全市场历史覆盖或个人账户实际收款。复权和股本还需各自的价格、股份类别与生效依据。

## 逐次取得与真实公告的对照

`Plan.Collected` 可选填本版实际取得时刻。同一份重复公布资料只因取数时间不同不会成为修订，保留最早已知取得时刻。查询回执把它放在记录级出处。仍由 `Published` 决定历史可见性，不能据此声称当年的个人库已经保存该资料。迁移时将旧的 `Plan` 位置式字面量改为具名。旧资料未记取数时刻时留空。回退前另存新增字段。

`Action.Issued` 可保留配股、送股和转增已确认的新增股数总量。每股比例和实际总量可能因回购专户、零股及认配率而不同，不用一个替代另一个。向特定对象增发的总股数仍在 `Amount`，发行价在 `Price`。旧版只接受配股的 `Issued`，回退先移出新增的送转总量并保留原始依据。

[分红产品](sources/quantsonar.md#quantsonar)、[配股产品](sources/lixinger.md#allotments)和[增发产品](sources/sparkdata.md#sparkdata)可提供当前原报。以下为按发行人公告逐项核对的事实，用于区分容易混淆的字段。未据此启用公告网站自动采集、承诺全市场覆盖或表明供应商已经返回这些数据。

智元星火增发原报只供当次对照，遵守[使用期限和清理](sources/sparkdata.md#使用期限和清理)。即使与发行人公告一致，也不能把接口结果或可还原原报的版本表存入离线档案。

| 证券和证据 | 复核内容 |
| --- | --- |
| 601398.SH [实施公告](https://www.sse.com.cn/disclosure/listedinfo/announcement/c/new/2024-07-09/601398_20240709_N2N1.pdf) | 2024-07-15 登记、16 日除息，每股 0.3064 元含税。代派安排只作计划，不生成个人到账记录 |
| 001212.SZ [实施方案](https://paper.cnstock.com/html/2025-05/23/content_2071822.htm)及[事后股本确认](https://paper.cnstock.com/html/2025-06/04/content_2076328.htm) | 2025-05-29 除权，每十股派 1 元含税并转增 4 股，事后确认增加 50,810,642 股。每股折算除权值 0.0988848 元和 0.3955395 股不能用股东实得比例替代 |
| 601108.SH [配股结果](https://static.cninfo.com.cn/finalpage/2022-04-12/1212886504.PDF) | 每十股可配 3 股，每股 6.80 元，实际认配 1,054,713,257 股，2022-04-12 除权。按实际认购数核对金额 |
| 301162.SZ [增发上市公告](https://static.cninfo.com.cn/finalpage/2025-07-28/1224317465.PDF)及[上市确认](https://static.cninfo.com.cn/finalpage/2025-08-23/1224555913.PDF) | 发行 12,362,068 股，每股 30.55 元，2025-07-30 上市，不从增发上市日推定发生除权 |

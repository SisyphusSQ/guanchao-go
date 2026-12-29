# 回购、股东增减持和股权质押

`equity.NewOwnershipBook(source, equity.OwnershipData{...})` 接受调用方有权使用的披露记录。支持沪、深、北交所的境内股票，按完整 `model.InstrumentID` 分开。查询只读本地快照，可并发使用。SDK 不抓取网站，不随包分发公告集或股东名册。`Complete` 只表示对已提交资料的查询成功，不能证明全市场或整个历史区间没有遗漏。

## 查询与时间轴

运行 `CGO_ENABLED=0 go run ./examples/ownership` 查看[完整合成示例](../examples/ownership/main.go)。下面按同一方案查条款、执行进度，再把公告日期延长到 6 月 4 日以覆盖 5 月末进度的披露。

```go
q := equity.OwnershipQuery{
    ID: id, PlanID: "buyback", AsOf: asOf,
    Dates: model.DateRange{Start: "2024-04-01", End: "2024-05-31"},
    View: equity.PlanNotices,
}
plans, err := book.Buybacks(ctx, q)
if err != nil {
    return err
}
q.View = equity.Executions
reports, err := book.Buybacks(ctx, q)
if err != nil {
    return err
}
q.View, q.Dates.End = equity.NoticeHistory, "2024-06-04"
history, err := book.Buybacks(ctx, q)
if err != nil {
    return err
}
fmt.Println(len(plans.Records), len(reports.Records), len(history.Records))
```

| 资料 | 直接查询 | 注册到客户端 | 传给 `guanchao.Query` 的端点 |
| --- | --- | --- | --- |
| 股份回购 | `book.Buybacks` | `book.RegisterBuybacks` | `equity.BuybackEndpoint()` |
| 增减持 | `book.Holdings` | `book.RegisterHoldings` | `equity.HoldingEndpoint()` |
| 质押 | `book.Pledges` | `book.RegisterPledges` | `equity.PledgeEndpoint()` |

客户端用建库时的来源名和 `model.MethodCustom` 显式选择。`AsOf` 是含端点的信息截止时刻。`Published.At` 记录精确披露时刻，只有日期时用 `Published.Day` 和 `Zone`。日期级公告到发布地次日才能确认可见，当日查询可能得到 `model.ErrTimeUncertain`。`Dates` 是闭区间，作用于下表中的日期。

| View | 日期 | 选择规则 |
| --- | --- | --- |
| `PlanNotices` | 公告日 | 回购或增减持计划各记录的最新可见版本。含修订、延期、取消，须读取 `Stage` 判断状态 |
| `Executions` | `Cutoff` | 每项事实的有效版本。按交易、操作日或期间截止日筛选，区间前的累计或合同记录可作核对依据 |
| `NoticeHistory` | 公告日 | 全部可见版本，含已被替代的版本。只返回原始字段，不计算相邻差额或合同余额 |

精确公告时刻按上海日界归日，日级公告保留来源日期。实际记录缺 `Cutoff`、发布早于上海业务日或跨时区证据不足时，不参与执行计算，仍可通过历史视图查原始披露。`Start` 仅记录本次实际区间起点，不能把期间总量按天摊开。计划的 `Limits.Start` 和 `Deadline` 可以晚于今天，不影响实际持股。

## 记录编号与覆盖

1. 同一来源和证券内，`PlanID` 是回购或增减持方案、原质押合同或独立披露组的稳定标识。不同方案单独编号。无原合同依据时给公开披露组独立编号，`Previous` 留空。
2. `RecordID` 在组内区分计划条款、每次进度、每笔交易和每项质押操作。重复收录同一事实时沿用原标识。更正时在同一记录上给出完整新版本，`Replaces` 指向前一 `Version`，`Published` 填这一版实际公布时间。`Reference` 保存可公开的公告编号。完全相同的版本只取一次，分支、断链或同版不同值返回冲突。进度公告和单独交易可以同日共存。
3. 仅用 `Holder.ID` 按原资料中已核实的公开身份做精确匹配。`Holder.Name` 供展示。未指明主体时保留空值，查询不传 `HolderID` 才能同时看到匿名行。不从名称、交易大小、对手方或持股比例推测身份，不把增减持当作资金流。
4. 无该证券或指定方案返回 `model.ErrNotCovered`。有资料但没有符合条件的记录时可以成功返回空集。局部矛盾时检查 `Result.Failures` 和 `errors.Is(err, model.ErrPartial)`。对每个失败用 `errors.As` 取 `*equity.PlanError` 的 `PlanID`、`RecordID` 和已知的 `Version`。跨记录核对失败时原始字段仍可供调查。

## 单位与复算

`Bounds` 两侧独立保留下限和上限。`Trade.Limits` 为计划，`Execution.Price` 为实际每股成交价格范围。`Method`、`Channel` 分别保留方式和渠道。`Current` 是公告中的本次或本段，`Cumulative` 是方案开始至截止日的累计量。`InProgress`、`Implemented`、`Finished` 表示实际进度，`Cancelled` 等计划状态不带执行量。终止前已有的实际交易另行保留。

- 股或万股按 1 万股 = 10,000 股精确换算，数量必须可化为整股。金额保留原币种和元、分或万元单位。每个 `Proportion` 都保留原百分值、比率或基点和 `Denominator` 分母口径。来源没写明分母时留空，不能据此比较比例。缺项留空，空字段与占位符保留 [Value.Missing](values.md)，真实零独立表达。
- 回购按同一方案前后两份累计数相减，保留对应的 `Base` 公告和 `Change`。金额仅在 `AmountBasis` 明确一致且币种相同时以主单位差分。累计股数不变可得零。只有本次成交或第一份累计时，保留原值，不猜测未披露的期间增量。不能把 `Current`、`Cumulative`、`Change` 相加。合成示例从 1,000 股增至 1,400 股，本期增加 400 股，末笔仅 50 股。
- 同一方案按统计截止日分组。同日各份累计公告的已知股数须一致，相同金额口径的币种和金额也须一致。相邻两期核对已知股数和双方都有的每种明确金额口径，包括未选作差分基准的公告。可比数值冲突、同口径币种不符或累计倒退时，保留原公告，停用本组差分，下一期也不能用它作基准。
- 无冲突时每组只选一份原公告作差，优先采用同时披露股数和明确金额口径的记录，其次采用有股数的记录，最后采用有明确口径金额的记录。各行原值保持独立，不把不同公告的缺项相互补齐。例如，上期不含费累计 100 元，本期含费 101 元、不含费 99 元，不含费金额倒退会阻止差分。更正为 100.50 元后，从更正公开时起恢复核对。
- 增减持的 `Before` 和 `After` 与 `Current` 对应。三项股数齐全时，增持核对“变动前 + 本次 = 变动后”，减持核对“变动前 − 本次 = 变动后”。同日记录按编号稳定展示，编号不代表交易先后。累计持股、累计买入和当次买入各有独立含义，缺失的余额保持空值。
- 质押的 `Movement` 按本次登记或解除的股数填写，方向由 `Action` 决定。`Previous` 指同一合同上一操作的记录号，和修订字段 `Replaces` 分开。部分解除的合同余额等于上次余额减本次解除，全部解除后为零。`PledgeAmended` 用变更后明示的 `Remaining` 作为新余额，只有到期日变化也不自行假定数量。无关联且无合同明示余额时 `ContractShares` 留空。断链、环路、分支、跨主体或超额解除不会产生可信合同余额。
- 股东或发行人合计放在 `Balance`，明确 `HolderPledges` 或 `IssuerPledges`。笔数、股数、市值和比例独立记录。市值不表示借款余额。与操作同日的合计可附在操作上，独立统计按来源的实际 `Cutoff` 和 `Frequency` 另记 `PledgeSnapshot`。周报之间不填日度存量，不生成股东明细。

含 `Change` 或 `ContractShares` 的记录以 `Record.Meta.Origin == model.OriginDerived` 标记，原始公告值仍在该行内。其余记录沿用批次原始出处。

## 公开单项事实复核

以下金额和股数用于独立核算，原文以巨潮资讯网的上市公司公告为准。示例和单元测试使用合成记录。开发时在独立消费模块中录入下列单项事实，以三个客户端端点回放，用整数和有理数另算并对照。未连接实时供应商，也未验证公告集的长期覆盖率。

### 众合科技 000925

[2025-007 号回购方案](https://static.cninfo.com.cn/finalpage/2025-01-22/1222389806.PDF)的初始金额范围是 4,250 万至 8,500 万元，限价 12.46 元/股。下表从十月末累计起算，同一方案的实际成交额均不含交易费用。最终公告有万元摘要和以元计的正文，按正文精度核对。

| 截止日和依据 | 累计股数 | 较上行增加股数 | 累计金额（元） | 较上行增加金额（元） |
| --- | ---: | ---: | ---: | ---: |
| [2025-10-31](https://static.cninfo.com.cn/finalpage/2025-11-04/1224783383.PDF) | 5,802,883 | — | 44,619,397.91 | — |
| [2025-11-30](https://static.cninfo.com.cn/finalpage/2025-12-02/1224839318.PDF) | 8,212,283 | 2,409,400 | 64,616,797.91 | 19,997,400.00 |
| [2025-12-31](https://static.cninfo.com.cn/finalpage/2026-01-06/1224918206.PDF) | 9,390,383 | 1,178,100 | 74,616,141.91 | 9,999,344.00 |
| [2026-01-16](https://static.cninfo.com.cn/finalpage/2026-01-17/1224937420.PDF) | 10,527,383 | 1,137,000 | 84,615,677.91 | 9,999,536.00 |

起点加三段增量得 10,527,383 股和 84,615,677.91 元。按日级披露录入时，最后一行在上海时间 1 月 18 日才可确定已知。

### 宝钛股份 600456

[2025-045 号增持进度](https://static.cninfo.com.cn/finalpage/2025-09-05/1224639600.PDF)可核对 228,227,298 + 4,795,753 = 233,023,051 股。[2025-046 号权益变动](https://static.cninfo.com.cn/finalpage/2025-09-23/1224673312.PDF)披露 9 月 5 至 19 日的下一段变动。前后 23,302.3051 万股与 23,497.3451 万股之差是 1,950,400 股，变动后共 234,973,451 股。两份材料都只有期间数据，不按日拆单。

### 信捷电气 603416

[2025-047 号解押公告](https://static.cninfo.com.cn/finalpage/2025-09-30/1224688124.PDF)的股东汇总量可核对 26,180,000 − 10,000,000 = 16,180,000 股。[2025-051 号解押公告](https://static.cninfo.com.cn/finalpage/2025-11-15/1224805523.PDF)为 16,180,000 − 1,070,000 = 15,110,000 股。以持股 49,046,593 股作分母，两个时点依次为 32.99% 和 30.81%，公告另列占公司总股本 10.30% 和 9.62%。两笔对应不同质权人，回放中未给出原合同标识，单合同余额均留空。

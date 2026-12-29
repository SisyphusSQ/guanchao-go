# 查债券条款和付款日历

用自己有权处理的完整版本创建 `bond.NewBook(source, rows)`。输入只在进程内使用，覆盖范围由交给它的券种、历史版本和支付记录决定。没有内置行情或假日顺延规则。

```sh
CGO_ENABLED=0 go run ./examples/bonds
```

[合成示例](../examples/bonds/main.go)先查下一年同日付息与还本两项计划，再对照三个独立报价。预期全价为 99.915，实报减计算为 0.000。

## 选对债券和版本

- `bond.Key` 用 `model.AssetBond`、市场、场所、本地代码和发行标识区分不同债券。代码保留前导零。`XSHG`、`XSHE`、`CIBM` 分别指沪市、深市和银行间，本 SDK 用这些标签隔离场所。即使同一期跨市场发行，也要分别建档。
- `Terms` 保存发行人、名称、每张面值 `Face`、币种和合同日期时区 `Zone`。`Interest` 有固定、阶梯、浮动、零息和其他。原始年率用 `model.Value` 标明比率、百分数或基点。`Tenor` 留存原期限，`Months` 只填已明确的月数，`Frequency` 与 `DayCount` 分别为付息频率和计息约定。资料不足保留说明与空值，不反算票息。
- `Edition` 每版都有唯一的 `Version` 和可回查的 `Reference`。新条款或到账更新提交完整快照。`Book.Resolve(ctx, key, date, asOf)` 先排除尚未生效的版本，再从最近的生效日向前找已披露版本。同日使用已公开的最新修订，首次披露 `Published` 和修订披露 `Revised` 分开。只有日级公告且截止在当日时返回 `model.ErrTimeUncertain`。若仅存修订版而缺失当时已公开的原版，返回 `bond.ErrHistory`。
- `Snapshot.Listing` 表达日历区间。最后交易日当日仍在区间，之后和到期日之后标记停止，摘牌日开始标记摘牌。上市区间不保证有成交。`Phase` 区分起息前、计息期、到期日、到期后和已确认兑付。`RemainingDays` 按自然日相减，负数为过期。缺日期时保留未知。到期不自动更新 `Redemption`。只有明确报告实际支付后才录入实付日和兑付状态。

## 筛选和支付

`Book.Lookup(ctx, q)` 必传市场、业务日和信息截止时刻，按需传场所、代码、发行标识、原期限月数、计息方式、付息频率、到期日区间和付款条件。指定代码必须给场所。`Book.Register(client)` 后可用 `bond.TermsEndpoint()` 和 `model.MethodCustom` 调用。结果保留完整入选版本及日历。未覆盖的身份或时点与命中范围内筛选为空不同。

用 `Snapshot.Payments` 传 `PaymentFilter` 取闭区间内的本金、利息或其他特殊现金流。同日不同 ID 可并存，先按所选日期再按 ID 排序。每条的 `Amount` 是每 `PerFace` 面值的货币主单位金额。空指针为缺报。`Notes` 保存特殊约定，原计划取消后仍可以查到取消状态。

| 查询字段 | 日期 | 解释 |
| --- | --- | --- |
| `ContractDate` | `Due` | 合同约定，含取消的原计划 |
| `AdjustedDate` | `Adjusted` | 只有明确给出调整后日期时才使用 |
| `ActualDate` | `PaidOn` | 仅纳入已证实的实付日期，计划、延期或取消都不算实付 |

`ScheduleComplete` 仅在整份计划都已提供时为真。未覆盖全部计划、缺少所选日期等情况下，已知命中和 `bond.ErrScheduleIncomplete` 一起返回。按支付条件查债券时须同时处理批次中的失败项。不会将到期日、付息周期和节假日说明拼成未披露现金流。

## 比较净价、全价和应计利息

`bond.CheckPrices(clean, dirty, accrued)` 要求三笔原报的债券身份、业务日、结算日、币种、报价面值和明确的计息及除息约定一致。`Basis.Face` 是报价基数，可以和每张债券面值不同。三项均使用相同货币主单位。传入缺价不会当作零。比较使用十进制定点数，保留来源、计算全价和差额。

- 计算全价 = 净价 + 应计利息。
- 差额 = 实报全价 − 计算全价。差额可以非零，不默认舍入或认定容差。

## 验证范围

[回放测试](../bond/terms_test.go)覆盖跨场所同码、闰年、调整日与实付日不同、部分提前兑付、披露精度和历史缺口。报价与特殊条款为合成样本。

独立消费模块用以下公告的单项事实手工建了三份局部档案，采用中国标准时间，在不同系统时区下核对起息、上市、首期与末期的约定日。测试面值 100 是算例设定，未取到的实际支付、节假日调整和中间各期均不声称已核实。

- 2023 年记账式附息二十五期的[上海上市通知](https://static.sse.com.cn/disclosure/bond/announcement/bookentry/c/new/2023-11-14/019728_20231114_FI6F.pdf#page=1)和[财政部续发行说明](https://m.mof.gov.cn/czxw/202311/t20231129_3918562.htm)对应 `019728`。年付，2023-11-15 至 2026-11-15 共 1,096 天。约定到期日为周日，未填写实际到账日。
- 2024 年超长期特别国债一期的[财政部发行安排](https://www.mof.gov.cn/jrttts/202405/t20240515_3934819.htm)、[上海上市通知](https://static.sse.com.cn/disclosure/bond/announcement/bookentry/c/new/2024-05-17/019742_20240517_1JIR.pdf#page=1)和[深圳上市通知](https://www.szse.cn/disclosure/notice/t20240520_607287.html)对应沪 `019742`、深 `102267`。半年付，2024-05-20 至 2054-05-20 共 10,957 天，首个约定付息日为 2024-11-20。

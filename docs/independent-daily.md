# MoneyTree 与 SH1 历史日线快照对账

[`reconcile.IndependentDaily`](../stock/reconcile/independent.go) 在内存里对齐同一沪市主板人民币 A 股的两份未复权日线。输入直接取自两次 [`stock.QueryDaily`](stock-daily.md)。当前两侧都没有逐行定稿证据，结果保留 `stock.Provisional`。返回成功只表示指定历史快照可核对，仍须保留核验时间和来源版本。

## 调用条件

1. 按[选源与使用范围](sources/daily.md)核清身份、币种、上市期和本人研究用途。在线端使用 MoneyTree 原价文件或按日截面，文件端读取用户自备的 [SH1 Day](sh1.md)。两条取得路径分开，不能由此推断最终上游独立。对账函数检查声明及行级出处，无法验证人为重写的全部元数据或被改过的原件。
2. 用同一完整证券标识与日期闭区间查询。当前 SH1 读取器每份文件只覆盖一天，实际联验逐日用同一日期查询双方。若上游在分派前失败，先处理原错误。批次已初始化但部分失败时，可继续核对已有证据，同时保留两次查询错误。
3. 给 `reconcile.Request` 填同一标识、区间、核验时的日历披露截止时间 `AsOf` 和[上交所逐日安排](calendar.md)。只接受上海当地日期严格早于截止日的历史数据。每个日期需有当时可见的开休市状态和版本。只有双方均不应报行且有独立整日停牌依据时才填 `Halted`。

以下片段用于返回 `error` 的函数，`online`、`file` 是两次查询取得的 `stock.DailyResult`，`onlineErr`、`fileErr` 为相应查询错误。完整执行入口见[对账说明](reconciliation.md)。

```go
if online.Result.Completeness == "" || file.Result.Completeness == "" {
    return errors.Join(model.ErrInvalidResult, onlineErr, fileErr)
}
r, err := reconcile.IndependentDaily(q, online, file)
if err != nil && !errors.Is(err, reconcile.ErrUnresolved) {
    return errors.Join(err, onlineErr, fileErr)
}
fmt.Println(r)
for _, day := range r.Days {
    for _, field := range day.Fields {
        fmt.Println(day.Date, day.Provisional, field.Name, field.Converted, field.Verdict)
    }
}
return errors.Join(err, onlineErr, fileErr)
```

## 逐日复核

| 证据 | 如何判读 |
| --- | --- |
| `Online`、`File` | `Meta` 包含来源、渠道和覆盖区间。`Rows` 计入已映射的重复行和冲突行，`Unique` 仅数唯一可用记录。坏行、缺页和未覆盖范围另查 `Completeness` 与 `Failures`。 |
| `Days` | 每个自然日保留日历状态、版本和停牌依据。`ExpectedDays` 仅计已知开市且应报的日期。`UnknownDays` 不计入休市或匹配。应报但两侧都缺的日期分别标记 `Missing`。休市或整日停牌却有记录时标记 `Unexpected`。 |
| `Day.Online`、`Day.File` | 分别保留版本、状态、唯一行、重复和冲突原值。版本随日期变化时以逐日证据为准。`Affected` 标记故障或覆盖外日期。`Issues` 按字段列出来源、复权、版本、单位、换算等问题。用 `errors.As` 从失败项取 `*moneytree.Location` 或 `*sh1.Location` 查页、行或列。 |
| `Day.Fields` | 只比较双方均有效且无冲突的应报日。`Online`、`File` 保留原值、换算规格和归一值，`Delta` 为在线归一值减去文件归一值。默认 JSON 不包含量价原值、差额或可选扩展的长桥规格和通达信布局。 |
| `ComparedDays`、`ProvisionalDays` | 前者包括存在实差的可比日期，后者统计其中至少一侧尚未定稿的天数。`Snapshot` 标明当前接口核对的是快照。`UnresolvedDays` 计入日历缺口、证据异常、缺行和实差。无可比日期、任一批次不完整或有未解决日期时，保留报告并返回 `ErrUnresolved`。 |

## 数值与精度

先从原值重建[精确换算](values.md)。价格均为人民币元每股。MoneyTree 成交量以手计，乘 100 得股数，千元成交额乘 1000 得人民币元。SH1 主盘已按股、元计。SH1 盘后专列非零时保留 `sh1.ErrPostMarket` 和行列位置，不合并、不纳入可比记录。

- `equal` 仅计十进制归一后精确相等的字段，末尾零不影响相等。`Converted` 单列发生单位换算的字段，可与其他分类重叠。
- `excel64` 只适用于 SH1 的 XLSX 开、高、低、收。按 [CIIS 手册 6.1.4 的价格精度](sh1.md#布局口径与限制)，工作簿数值就近取偶至三位小数必须等于未经舍入的在线原价。双方精确有理数转为最近的 binary64 必须得到同一位型，且相邻浮点数间距小于千分之一元。再将该位型恢复为精确有理数，按工作簿实际小数位就近取偶，必须重现文件中的十进制数。这只能说明表示精度足以解释差异，不能证明上游的实际写入过程。
- `different` 保留其余数值差异。CSV、股数和成交额只做精确比较。合成价格 `9.15` 与 XLSX 的 `9.1500000000000004` 可重现尾数，差额为 `-0.0000000000000004`。改成 `9.1500000000000003` 就无法按相同位数重现，`9.1504` 也不能靠舍入通过。

在已有 Go 1.25.0 或更高版本的工具链和依赖缓存的源码树运行 `GOWORK=off GOPROXY=off CGO_ENABLED=0 go test -mod=readonly ./stock/reconcile ./examples/reconcile` 可执行[合成对账用例](../stock/reconcile/independent_test.go)与可选扩展示例。真实范围和验证状态见[验收记录](acceptance.md)。

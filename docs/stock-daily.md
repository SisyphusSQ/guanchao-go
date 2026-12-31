# 股票未复权日线

[stock](../stock) 用同一个端点查询自有数据或已注册的适配器。`stock.QueryDaily` 要求调用方指定来源和访问方式，不自动换源，不计算复权。[MoneyTree](moneytree.md)、[TickFlow](tickflow.md) 和 [SH1 离线读取](sh1.md)使用同一接口。MoneyTree 与 SH1 的双源验收只核对已结束日期的临时快照，见[实样范围和逐字段结果](reconciliation.md)。

多只股票或多段窗口使用 [`stock.QueryDailyBatch` 和 `stock.SplitDaily`](daily-batch.md)。逐项保留归一结果、缺口和失败原因。相同批次遇到拒权、限流或额度不足时停止后续查询。

## 运行两份合成表

```sh
GOWORK=off GOPROXY=off CGO_ENABLED=0 go run ./examples/daily
```

[完整程序](../examples/daily/main.go) 用两种字段布局查询同一证券和区间。一份按日期索引，用十进制字符串记录元和股。另一份按倒序给出分和手，成交额与股数的位置、价格字段的次序也不同。示例用人工指定的每手 200 股规格换算，逐行比较开高低收、数量和金额。这个规格仅用于合成样本。结果如下。

```text
同口径相等字段 12 已证独立来源 false
000001 2000-01-31 12.30 200 2440 CNY
000001 2000-02-01 12.50 400 5000 CNY
重复 1 冲突 0 缺日 0
```

两份示例各有来源名，两日六个字段逐一相等，来源独立性仍未证实。行情行依次显示证券本地代码、交易日、收盘价、股数、成交额、币种。日期、开市安排、取得时刻和数值均为自建输入。程序只导入观潮公开包和标准库，可将 `main.go` 放进已引用本模块的独立 Go 工程运行。

## 使用自有数据

以下代码可放在返回 `error` 的函数中。`ctx` 是调用方的上下文，`rows` 为已按下表映射的 `[]stock.DailyInput`。`id` 是带市场、场所、股票类别和本地代码的 [model.InstrumentID](instrument-id.md)。`coverage` 是数据持有人确认的 `model.DateRange`。

```go
client := guanchao.NewClient()
src, err := stock.NewDailySource("my-archive", stock.DailySeries{
    ID: id, Dates: coverage, Rows: rows,
})
if err != nil {
    return err
}
if err := src.Register(client); err != nil {
    return err
}
out, err := stock.QueryDaily(ctx, client,
    guanchao.Selection{Source: "my-archive", Method: model.MethodCustom},
    stock.DailyRequest{
        ID:    id,
        Dates: model.DateRange{Start: "2000-01-31", End: "2000-02-01"},
        Expected: []model.Date{"2000-01-31", "2000-02-01"},
    })
if err != nil {
    fmt.Println(out.Result.Completeness, len(out.Gaps), len(out.Conflicts))
    return err
}
for _, r := range out.Result.Records {
    b := r.Value
    fmt.Println(b.Date, b.Close.Source.Number, b.Close.Normalized.Number, b.Status)
}
```

`NewDailySource` 接受一个或多个证券，每只证券只传一个序列。建表时复制记录，验证身份和日期，再按交易日建立只读快照。查询只读取指定证券和闭区间。输入方必须能证明该证券的来源覆盖范围，不能通过有记录的首末日推算。若读取本身就有未知区间或分页中断，应实现下文的适配器，显式返回缺口。自有快照无数据库连接或后台任务，不需释放。

## 自备资料的取得时刻

`DailyPairs` 和日线合成周、月时都会核对已结束交易日的实收下界。提供了适用场次时以该日末场结束为界，恰到边界可比较。没有场次时只核日期。取件过早时保留原报，[周期查询](stock-bars.md#自备周期资料的取得时刻) 标记对应缺口。收场后取件不会把来源的未定稿状态改为定稿。

`NewDailySource` 保留原行为，`out.Result.Meta.Collected` 为空。若整份不可变快照在同一次取件中取得，可以改用 `stock.NewCollectedDailySource("my-archive", received, series...)`。`received` 为有记录可查的 `model.Instant`，不能传零值。该时刻适用于整批输入，保留原偏移和小数位。不同取件时间分批传入，或由自备适配器逐行给出 `Record.Meta`。不要用文件修改时间、今天的读档时间或最后一根日线的日期填补。

[合成示例](../examples/daily/main.go)的两张表分别于上海时间 2000-02-02 18:00 和 19:00 取得，日历截点为当天 09:00。可以在事后用 [DailyPairs](reconciliation.md#可比较的范围) 核对两张表，但两份取件记录均不能证明 09:00 已取得。回放实际决策还须逐版核对首次公开、来源可用、本人取得和定稿依据。缺取得时刻时可按旧入口查询原表，不能当作取得时刻已证的对照样本。

## 请求与结果

- `ID` 的四个字段共同决定身份，资产类别限 `model.AssetStock`，不接受裸代码。交易日使用交易场所当地的 `model.Date`。首末日均包含，首末相同表示单日，反向区间无效。默认 `stock.Ascending`，可改为 `stock.Descending`。
- `Expected` 描述该证券在请求范围内应有记录的**完整**日期集，请结合已确认的交易日历、证券上市区间和来源对停牌日的处理方式填写。顺序不限，重复、无效日期及越界均拒绝。`nil` 表示不做这项核对，此时 `ExpectedChecked` 为假。`[]model.Date{}` 明确表示预期没有任何记录。
- `out.Result` 是 [`model.Result[stock.DailyBar]`](results.md)。先检查错误和 `Completeness`。只有完整结果才能用 `Empty()` 判断确实没有匹配行。即使来源完整，未传 `Expected` 时也不能从空表断言休市，或从有记录推断日历已覆盖。
- 逐条出处取 `Record.Meta`，为空时继承 `out.Result.Meta`。同样的规则适用于 `Duplicates` 和 `Conflicts`。业务日期不使用采集时刻代替。`Complete` 描述当前请求的返回完整性，临时行情仍须逐行检查 `Status`。

[688981.SH 停复牌实测](reconciliation.md#halt-window)从 59 个开市日中扣除 6 个有依据的整日停牌日，按 53 个应报日核对两家服务。复牌日两边都有记录。停牌日无行不能填成零成交，取齐应报日也不能证明定稿。

### 字段与换算

适配器按真实单位构造 `DailyInput`，可先调用 `stock.NormalizeDaily(input)` 校验单行。结果中的每项 `model.Conversion` 保留 `Source`、`Normalized` 及实际使用的 `Spec`。数字使用[十进制和单位模型](values.md)，转换时拒绝隐式舍入或换汇。

| 字段 | 来源要求 | 输出 |
| --- | --- | --- |
| `ID`、`Date` | 实际证券和交易日，须与请求相符且落在有效出处范围内 | 保留完整身份、场所和交易日 |
| `Basis` | 仅 `stock.Unadjusted`。零值为未知，`stock.Adjusted` 为已复权 | 仅有明确未复权依据的记录进入结果 |
| `Status` | `stock.Final` 或 `stock.Provisional`，不可空 | 已定稿或临时值。不给临时行加收盘确认 |
| `Open`、`High`、`Low`、`Close` | 正的每股价格，须有单位和币种，最高不低于开收，最低不高于开收 | 每股货币主单位。`UnitCent` 为主单位的百分之一 |
| `Volume`、`Lot` | 非负股数或手数。手数必须提供该证券当时每手的正数股数，`Per: UnitLot`、`Unit: UnitShare` | 股数及实际采用的换算规格。零成交量保留为零 |
| `Amount` | 非负成交额，币种与四个价格一致。按明确单位填主单位、百分之一主单位、千主单位或万主单位 | 货币主单位，保留源币种、原金额和原单位 |
| `Turnover` | 可选换手率。支持比率、百分值和基点。未提供用 `nil`，来源明确缺数可带 `Missing` | 小数比率或原缺失原因，不用零代替缺数 |
| `Version`、`MaxRows` | 可选的公开版本名，首位为字母或数字，之后允许字母、数字、点、下划线和连字符，总长至多 64。适配器通过 `LimitDailyPage` 标明页上限 | 版本和每次取页上限。`MaxRows == 0` 表示未声明 |

### 重复、冲突与缺口

- 在所有已读取的页中，以证券和交易日为键。开高低收、量额、原始精度、单位、换算依据、换手率、完成状态和版本等数据完全相同的行保留一条，多余行放进 `Duplicates`。页级采集时间或延迟变化不会单独引发冲突。
- 同日存在不同的有效输入时，`Conflicts` 保留各不同版本及其出处，该日不进入可用记录。即使一个版本是临时值，也不会擅自用最终值覆盖它。`errors.Is(err, stock.ErrConflict)` 可用于判断。记录、冲突组、重复项与缺日按请求顺序排列。
- 适配器已确认证券和日期，但某字段无法映射时，可在指定该证券和单日范围的 `model.Failure` 上保留字段错误并附加 `stock.ErrInvalidDailyRow`。这类行计为已收到，即使全批均为坏行也按 `Expected` 核对日期并保留 `Failed`。不能把表头损坏、下载失败、未读页或证券身份未核实的失败标作已收到。整批失败且无法确认任何行时，`ExpectedChecked` 为假。
- `Gaps` 列出本次没有收到对应证券和日期的预期日，匹配 `stock.ErrMissingDay`。分页中断时这些日期仍待确认。收到但字段错误的行用 `Failures` 定位，冲突用 `Conflicts` 定位。应有日期集之外的行匹配 `stock.ErrUnexpectedDay`。不补零，不以前收填缺口。
- 有可用记录和失败项时检查 `model.ErrPartial`。全批无可用记录且仅有业务错误时返回 `model.Failed`。来源本身声明的部分成功状态会保留。访问范围之外用 `model.ErrNotCovered` 判断。若调用在分派前被拒绝，返回错误且没有已初始化的批次。
- 缺单位、无有效每手股数、币种不符等可匹配 `model.ErrInvalidUnit`、`model.ErrMissingMultiplier`、`model.ErrInvalidCurrency` 等。已复权和未知口径都匹配 `stock.ErrPriceBasis`，已复权另匹配 `model.ErrUnsupported`。用 `var field *stock.FieldError` 和 `errors.As(err, &field)` 查看字段。批次中的每个 `Failure` 另附范围、对象与分类。错误文本不包含供应商回包。

## 接入其他适配器

按[客户端协议](client.md)注册 `stock.DailyEndpoint()`，能力为 `stock.daily`，粒度为 `day`。实现 `FetchPage(context.Context, stock.DailyRequest, string) (guanchao.Page[stock.DailyInput], error)`。先验证来源的实际身份、价格口径、计量单位和完成标记。不能只把请求里的证券代码填进另一个证券的响应。每页的原始记录必须可追溯到 `model.OriginRaw`，逐条出处要包含对应交易日。

页有后续时填写 `Next`。有数量限制的来源在完成逐条映射、去重前调用 `stock.LimitDailyPage(page, maxRows, confirmedEnd)`，此时记录数应等于来源实际返回数。`maxRows` 是来源的正数上限。仍有游标时不能同时声明末页。无后续且正好满页时，只有来源明确证明已取完才设 `confirmedEnd=true`，否则保留该页记录并报告 `stock.ErrSourceLimit`。来源已经提示截断或覆盖不全时，短页也应由适配器给出 `Partial` 和具体失败范围。通用层不能从未知上限或一个空游标推断服务方做了什么。

`guanchao.QueryPage` 和直接使用 `guanchao.Query` 取得的仍是原始映射。消费未复权日线用 `stock.QueryDaily` 完成归一化和跨页检查。内置来源和渠道受[准入规则](sources/admission.md)约束。自定义来源名不授予使用或分享外部数据的权利。

[公开包测试](../stock/daily_test.go) 覆盖单日、跨月、顺序、三页重叠、限额、错误证券、冲突、缺日、临时值、取消与单位错误。示例在 Go 1.23.6、Darwin/arm64 的独立消费模块禁网运行，用本地模块替换，关闭 CGO 和工作区。上述合成测试独立于[真实双源核对](reconciliation.md)。

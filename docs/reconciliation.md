# 沪深 A 股历史日线逐字段对账

**真实对账未执行。** [Longbridge](longbridge.md) 和[通达信盘后文件](tdx.md)均待准入。当前没有获准的账户、可验证的量额规格和可配对的自备文件。[独立程序](../examples/reconcile)可以运行自建数据验算或检查两条正式路径。前者的输出只说明算法结果。

## 从独立 Go 工程复现

使用已准备好 Go 工具链与依赖缓存的开发机。在源码树运行以下命令。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go test -v -run '^TestExternalReconciliation$' .
go run ./examples/reconcile
go run ./examples/reconcile -live
```

[独立消费测试](../consumer_test.go)在仓库外创建临时模块 `example.org/reconcile`，复制示例的 Go 文件，用 `replace` 引用本机 SDK。运行消费侧测试后编译程序，在空目录启动默认模式，检查输出和文件副作用。临时目录随后清理。也可将示例目录的全部 Go 文件复制到已引用 SDK 的独立模块，执行 `go test -v .`、`go run .` 和 `go run . -live`。

- **默认模式**只用两个 `MethodCustom` 自有合成来源和自建日历。单日 6 项，5 项精确相同，1 项符合 binary32 存储精度，另有 5 项发生换算。行号、证券、手数规格、日期、价格和金额都不指代市场事实。没有发送在线请求或读取真实文件。
- **正式模式**调用 [live.go](../examples/reconcile/live.go)。先以 `tdx.Check` 检查文件与日线用途，用 `longbridge.NewClient` 和 `guanchao.Check` 检查在线路线。任意一侧拒绝就停止。当前预期非零退出并提示未执行，不打开文件、不取凭据、不发请求，也不运行合成演示。
- [消费侧用例](../examples/reconcile/main_test.go)注入缺页、坏记录位置、冲突和重复、错证券、未定稿、复权、单位、版本、原始字、时间戳、精度、缺日与未知日历。这里注入的是对账输入。真实文件解析与在线响应解析的独立测试见[文件测试](../tdx/query_test.go)和[在线测试](../longbridge/contract_test.go)。

## 许可和材料齐备后

1. 持有人核实双方协议允许在本人设备查询、解析、对照并查看必要字段，核清账户区域、证券权益、可用日期、口径、规格、额度和文件版本。维护者按照[准入规则](sources/admission.md)核准对应场所的 `longbridge / stock.daily / online` 和 `s23 / file.tdx、stock.daily / file`。等待含这些审查结论的 SDK 版本，不修改清单、不另挂自定义源。正式放行时替换当前待核断言，单独记录实测。
2. 在自己的消费模块里把 `personal()` 接到应用的配置。`OnlineUse`、`FileUse`、`Region` 按核准范围给出。`Token` 是向应用安全存储取本人有效 OAuth 访问令牌的延迟回调。不能放入命令行、日志、源代码、试验数据或输出报告。程序固定调用官方服务，串行核验，分段宽度为 7 个自然日。多次运行时合并核算同一账户额度。
3. 按[选型方案](sources/daily.md)选双方有权限且历史覆盖重叠的一只沪深 A 股。先用[证券名录](directory.md)和[历史身份](history.md)独立确认完整 `Request.ID` 和当时的上市区间，不能只凭六位代码。候选日期为 2024-01-02 至 2024-01-31，真实覆盖不足时重新选取有证据的闭区间。不要据此外推其他市场、证券或年份。
4. `Request.AsOf` 是实际核验时可用的日历披露截止时刻，不能晚于当前时间。只核对上海当地日期严格早于截止日的历史数据，并另核来源已定稿。`Request.Calendar` 填同一市场、场所、`Asia/Shanghai` 时区的[按日安排](calendar.md)。有[整日停牌依据](halts.md)且双方均确认无应报行时，通过 `Halted` 按日期填可公开的依据编号。盘中暂停不能排除整日。无依据时保留缺行。
5. `Spec` 逐标的给出 [Longbridge 规格](longbridge.md)及证据索引，股手、每手股数、价格和成交额单位不得靠数据比值猜测。`Path` 指定合法自备裸文件或 ZIP，ZIP 还要填原始 `Member`。给出已核实的 `Layout`、`Version` 和 `FileDates`。读取和对账期间保持同一文件不变。
6. 在私人终端运行 `go run . -live`。程序在一个客户端上显式绑定两种来源。用 `tdx.Read` 取八个原字和位置，再用 `stock.QueryDaily` 从同一文件句柄独立得到归并结果。在线侧仅执行一次全区间 `stock.QueryDaily`，用 `Config.Observe` 在本机同步保留每个校验通过的字段、页号和行号。没有复权、回填、重试或替代来源。核对首末日、分段边界和有成交的中间日，确认通过的是哪只证券、哪段日期和哪些字段。
7. 私下记录 SDK 版本、核验时间、授权用途与权限类别、标识及上市期、日历和来源版本、声明及实得覆盖、单位依据、行数、异常位置和逐字段结论。示例仅打印本机核对摘要，不打印量价原值、凭据、路径或响应。输出含所选证券和日期，不能直接公开。只分享获准的脱敏结论，不提交原件、终端截屏或原始响应。

## 在应用中使用对账函数

[`reconcile.Daily`](../stock/reconcile/daily.go)只处理内存证据，不替调用方核验权限。`Online` 包含同次请求的 `Spec`、`Raw` 回调记录及 `Bars`。`File` 包含布局、版本、`tdx.Read` 整批结果及文件侧 `Bars`。两份 `Bars` 取自同一证券和区间的 [`stock.QueryDaily`](stock-daily.md)，`Expected` 留为 `nil`，由对账层逐日检查，保留意外出现的行情。输入和结果在核对结束前保持只读。

```go
report, err := reconcile.Daily(q, online, file)
if err != nil && !errors.Is(err, reconcile.ErrUnresolved) {
    return err // 请求范围、标识或输入结构需要先修正
}
for _, day := range report.Days {
    for _, field := range day.Fields {
        fmt.Println(day.Date, field.Name, field.Converted, field.Verdict)
    }
}
return err // 保留缺口或实差，不能只处理可比记录
```

| 位置 | 如何复核 |
| --- | --- |
| `Online`、`File` | `Meta` 保留来源和范围，`Version` 是预期版本。`Rows` 为可用于核验的原行数，含重复与冲突，排除适配器已拒绝的坏行。`Unique` 为日线归并后保留的唯一行数，未必能参与比较。`Duplicates` 数多余行，`ConflictDays` 数冲突日期。 |
| `OpenDays`、`ExpectedDays`、`UnknownDays` | 区分已知开市、扣除独立整日停牌后的应报日、安排不明日。未知时应报数只涵盖已确认日期。休市、整日停牌、日历缺口和两侧都缺的日子都不计匹配。 |
| `Days` | 每个自然日保留场所状态、版本、日历错误、停牌编号和是否应报。`Unexpected` 表示在已知无应报安排时收到记录。`Missing` 指应有但缺少唯一可用行，冲突另列。`Affected` 标出上游故障或覆盖限制。两侧同时缺失也会单独标记。 |
| `Failures`、`ReadFailures` | 保留日线与原始读档各自的受影响区间。通过 `errors.As` 取 `*longbridge.Location` 的页、行和字段，或 `*tdx.Location` 的成员、物理记录、字节偏移和字段。无法判定准确交易日的截断记录只标出受影响的范围，不补造日期。 |
| `Issues` | 逐日逐侧定位 `unit`、`normalization`、`raw_mismatch`、`raw_count`、`not_final`、`not_unadjusted`、`version_mismatch` 等。`file_mapping` 说明原始读档的字段映射与日线查询取得的源字段不一致。核实原始行、币种、规格、复权方式和日期后重新取得一致证据。有冲突时保留各条原值，不选其中一条。 |
| `ComparedDays`、`UnresolvedDays` | 前者包括已做六项比较但存在实差的日期，后者包括未知、缺日、异常和实差。区间没有任何可比交易日、任何批次未完成或存在未解决日期时返回 `ErrUnresolved` 和已有报告，不当作成功空集。 |

### 字段与精度

只有该日独立核验通过的两条唯一、定稿、未复权记录才交给 [`guanchao.Compare`](../compare.go)。用证券标识、交易日和字段对齐 `open/high/low/close/volume/amount`。分别精确换算为人民币元每股、股、人民币元。手数换算必须有对应的每手股数。`Fields` 在内存中同时保留两侧 `Source`、`Normalized` 和 `Spec`，原十进制位数用 `Source.Number.Scale()` 检查。`Observations`、`Records` 对应在线页行和文件位置。原值不写入默认 JSON 摘要。

- `equal` 只计精确相同的字段。`Converted` 单列任一侧做过单位换算的字段，不能与数值分类相加。
- `binary32` 只适用于指定布局的成交额。先核实文件数字精确等于所存的 binary32，再用 [Go 的 Rat.Float32](https://pkg.go.dev/math/big@go1.23.6#Rat.Float32) 从在线归一金额的精确有理数直接取最近值，[恰在中点时取偶](https://go.dev/src/math/big/rat.go#L73)。只有金额确有差异且能重现同一文件位型时才归入这一项。这个结果表示存储精度足以解释差异，无法证明写入前的数值或上游实际舍入方式相同。
- `different` 保留其他数值差异。价格和股数不设容差，不能因金额精度而放宽。合成测试以 16777217 元为中点，对应存储值 16777216 元。在线金额再增加 10⁻¹⁸ 元即列为未解释实差。回查相应来源的交易时段、原始字段、缩放和版本，找不到依据就保留未解决状态。

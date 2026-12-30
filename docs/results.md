# 查询结果、来源与失败恢复

`model.Result[T]` 在同一批次保存成功记录和失败范围。调用方先看返回的错误与 `Completeness`，再决定是否使用已有数据。不要按记录条数或错误文字推断完整性。

## 读一批结果

| 完整性 | 记录和失败项 | `Result.Err()` | 处理方式 |
| --- | --- | --- | --- |
| `Complete` | 记录可为空，无失败项 | `nil` | 只有此状态下的有效空结果才满足 `Empty()` |
| `Partial` | 至少一项失败。成功范围也可能恰好没有记录 | 同时匹配 `ErrPartial` 和各项原因 | 保留可用记录，按失败项决定是否补取。不得当作全量 |
| `NotCovered` | 无记录、无失败项 | `ErrNotCovered` | 当前来源不覆盖该范围，不能解释为没有交易或没有事件 |
| `Failed` | 无可用记录，至少一项失败 | 匹配各项原因 | 核对失败对象、范围和分类 |
| 未初始化或自相矛盾 | 例如已标为完整却仍有失败项 | `ErrInvalidResult` | 拒绝使用。无效日期或标识还可通过相应模型错误判断 |

`Validate()` 检查结果结构及元数据。合法的部分成功、未覆盖、整批失败都能通过结构校验。`Err()` 在校验之后给出业务失败原因。生产者只在有证据时选择 `Complete`。SDK 无法替代适配器判断上游是否截断结果。公开 JSON 始终包含 `records` 数组，成功空集使用 `[]`。字段缺失或 `null` 会被拒绝。

以下片段处理已解码的 `batch`。完整可执行程序见[外部消费示例](../examples/consumer/main.go)。

```go
err := batch.Err()
switch {
case errors.Is(err, model.ErrPartial):
    for _, failure := range batch.Failures {
        fmt.Println(failure.Instrument, failure.Coverage, failure.Err.Kind)
    }
    // 只有允许使用部分数据的业务才继续读取 batch.Records。
case err != nil:
    return err
case batch.Empty():
    fmt.Println("查询完整，没有匹配记录")
}
for _, record := range batch.Records {
    meta := batch.Meta
    if record.Meta != nil {
        meta = *record.Meta
    }
    fmt.Println(meta.Source, meta.Origin)
}
```

## 来源、时间和作用范围

- `Meta.Source` 是适配器预先登记的公开来源标识。`Method` 分为在线直连 `MethodOnline`、用户文件 `MethodFile`、本地计算 `MethodCompute` 和其他自定义方式 `MethodCustom`。方式不代表数据源已经获准接入。
- `OriginRaw` 表示直接采用来源报告的值，`OriginDerived` 表示推导值。批次出处是默认值，`Record.Meta` 非空时完整替换，不能仅覆盖来源名却沿用原来源的区间或延迟。
- `Coverage.Market` 必填。按日查询使用包含首尾日的 `Dates`，按时刻查询使用左闭右开的 `Times`，两种区间不可同时设置。无时间维度时只填市场。完整或部分结果标注已取得的范围；未覆盖或整批失败时标注受影响的请求范围。逐项的 `Failure.Coverage` 用于定位缺口，不得把它当成已读数据。
- `Precision` 记录业务时间精度，可为 `PrecisionDate`、`PrecisionMinute`、`PrecisionSecond`、`PrecisionMillisecond`、`PrecisionMicrosecond`、`PrecisionNanosecond` 或明确的 `PrecisionUnknown`。可选的 `Collected` 单独记录采集时刻，不能代填披露时间，详见[时间语义](time.md)。
- `Delay` 是非负的 `*time.Duration`，JSON 的 `delay_ns` 以纳秒计。缺少证据时留 `nil`，已知零延迟才给出指向零的指针。
- `Failure.Instrument` 指向失败的证券，其市场须与失败范围一致。其他业务对象可用 `Object` 标识。两者都未提供时失败涉及整个指定范围。错误码在 `Failure.Err.Kind`，原始字段和凭据不属于这些元数据。

## 错误字典

均使用 `errors.Is(err, model.Err…)` 判断。部分失败可同时命中多个分类，逐项恢复时查看对应的 `Failure.Err`。

| 分类 | 含义与恢复建议 |
| --- | --- |
| `ErrInvalidRequest` | 检查请求条件、证券标识与区间，不原样重试 |
| `ErrUnsupported` | 该能力不可用或已停用，核对能力声明及准入 |
| `ErrNotCovered` | 请求超出来源覆盖，核对来源、市场、日期或文件范围 |
| `ErrUnauthorized` | 校验授权或账号范围，停止当前访问，不绕过拒权 |
| `ErrQuota` | 额度不足，按来源规则等待恢复或调整请求量 |
| `ErrRateLimited` | 请求过频，在来源允许、操作可重复且剩余预算充足时再试 |
| `ErrCanceled` | 停止本次操作，尊重调用方取消 |
| `ErrTimeout` | 区分传输超时和调用方截止时间，后者到期时停止 |
| `ErrTransport` | 检查传输及读取情况，只对确认可重复的临时故障考虑重试 |
| `ErrProtocol` | 核对响应类型、协议结构或状态，不把异常页面当空集 |
| `ErrParse` | 核对字段格式、单位和文件版本，修正解析规则或输入 |
| `ErrData` | 数据与业务规则矛盾，保留异常对象及范围，核对来源 |
| `ErrPartial` | 查看各失败项，按需要保留成功记录或中止完整计算 |
| `ErrInvalidResult` | 结果与公共契约不一致，修正生产者或序列化逻辑 |

### 判断是否继续

先判取消、拒权、额度和时效，再判是否可以恢复。`ErrPartial` 可能和其他错误同时出现。保留已成功的范围，停止受影响请求。`ErrTimeUncertain` 是时间判断的具体原因，`ErrVersionConflict` 表示版本证据冲突。用 `errors.Is` 在原始错误链取具体原因，序列化后只依赖协议中已有的字段。产品自己的缺口见对应[示例和字段说明](examples.md)。

查看 [`HTTPDiagnostic`](transport.md#排障时只用安全摘要) 时，`Attempts` 计实际出站尝试，状态为 0 时没有可用 HTTP 状态码。`Retryable` 不代表还可继续调用。`RetryAfter` 指至少等待的剩余时长，成功响应中的等待约束同样作用于后续请求。由调用方合并同一出口或账户的额度和等待时间，详见[请求预算](quota.md)。

## 错误链与脱敏

用 `model.NewError(model.ErrTransport, cause)` 附加分类。外层可用 `fmt.Errorf("query: %w", err)` 添加固定阶段。进程内通过 `errors.Is` 判断原始哨兵，通过 `errors.As` 提取 `*model.QueryError` 或底层具体类型。显式提取的底层对象可能含有账号、地址或响应，不能直接记录。为避免逐层打印泄露，`errors.Unwrap` 在 `QueryError` 边界只公开分类。

标准上下文取消和截止时间可分别用 `context.Canceled` 与 `context.DeadlineExceeded` 判断，同时命中对应的 SDK 分类。反过来，普通来源超时不会伪造调用方截止时间。跨 JSON 边界只保留已知分类和上下文原因，不传递任意来源错误类型、文本或堆栈。

`Source` 和 `Object` 使用 1 至 64 位公开标识，首位为 ASCII 字母，其余可用字母、数字、点、下划线或连字符。只从事先定义的名称中取值，格式检查无法识别长得像普通名称的密钥。不要把令牌、请求地址、文件路径、响应正文或传输错误原文复制到元数据或业务载荷。业务载荷 `T` 的可公开字段由适配器选定。

[契约测试](../model/result_test.go) 使用合成失败和占位标记检查错误包装、元数据、结果往返及调试输出。[独立消费测试](../consumer_test.go) 验证关闭 CGO 的外部模块可同时使用证券、时间、单位、局部结果和取消超时判断。执行方式见[本地验证](local-verification.md)。

## 生成公开诊断

将查询使用的 `Selection`、`Scope` 和返回的结果与错误一起交给 `guanchao.Diagnose`，例如 `report, err := guanchao.Diagnose(sel, scope, result, queryErr)`。这里的 `err` 只说明构造报告时的输入问题，原查询是否成功仍看 `queryErr`。对原始页使用 `page.Diagnose(sel, scope, queryErr)`，它会标记 `PageOnly`。一个完整的空页，甚至是最后一页，也不能单独证明整窗为空。

| 观察到的信号 | 消费方可据此判断 |
| --- | --- |
| `Empty` 为真 | 整次查询已确认完整且无记录。待核、未覆盖、截断和部分失败都不满足 |
| `More`、`Truncated` | 前者表示本页仍有后续，后者表示不能证明覆盖。继续翻页或从已提交的[续点](pagination.md)恢复，不把未确认页加入结果 |
| `Meta` 和 `Records[i].Meta` | 批次及每条实际采用的来源、范围、精度、发生延迟声明与取得时间。延迟未知、已知零和已知延迟分别表达，取得时间不能当作报价时刻 |
| `Version`、`Final`、`Missing` | 记录可选实现 `QualityProvider`。版本和定稿按原报，`Final` 未给出时状态未知。缺报字段不能填零，原因和原始精度留在记录中 |
| `Kinds`、`Issues` | 保留嵌套公共分类与逐项失败范围。请求未分派、凭据、传输、分页、解析及字段校验分别定位。错误实现 `FieldName() string` 时只接受公开标识 |

运行 [`go run ./examples/diagnostics`](../examples/diagnostics/main.go) 可看到合成日线的 `partial`、`pagination`、`amount` 和 15 分钟延迟。诊断不含业务值、原始报错、请求体、游标或快照令牌。来源名、场所、版本和字段应使用公开代号，禁止把账号或密钥本身作为代号。记录报告与输入等长，批量消费宜逐页处理。不要用归一值是否为零推断字段缺失，也不要依据同一个版本标签认定行情已定稿。

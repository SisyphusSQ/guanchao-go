# 显式切换来源与多源核对

[客户端](client.md)的 `Query`、`QueryPage`、`Stream` 和 `QueryBatch` 始终使用指定来源。`QueryWithFallback` 接受单独的策略，`On` 或 `Candidates` 为空时也固定主源。要切换的调用必须允许从头查询整个范围。续点只属于原来源，不能带到另一来源继续翻页。

## 选择口径和候选顺序

[独立示例](../examples/fallback/main.go)中三方均为自建合成来源。以下策略只允许在指定的暂时失败后使用已经核权的 `standby`。

```go
limit := 5 * time.Minute
required := guanchao.SourceContract{
    Definition: "close.v1", Basis: "unadjusted", Delay: &limit,
    Fields: map[string]guanchao.FieldUnit{
        "close": {Unit: model.UnitCurrency, Currency: model.CurrencyCNY},
    },
}
policy := guanchao.FallbackPolicy{
    On: []model.ErrorKind{model.ErrTimeout, model.ErrTransport},
    Required: required,
    Candidates: []guanchao.FallbackCandidate{{
        Selection: guanchao.Selection{Source: "standby", Method: model.MethodOnline},
        Authorized: true,
    }},
}
selected, err := guanchao.QueryWithFallback(ctx, client, endpoint, primary, request, policy)
```

1. 先核主源的声明、实际请求和[路径准入](sources/admission.md)。通过后按单源 `Query` 读取，完整成功或完整空集直接返回。部分成功会保留主源记录和失败范围，不能用候选补齐。未通过准入时也不切换。
2. 只有调用仍有效且 `On` 明列了本次故障才考虑切换。自有适配器可报告明确的 `model.ErrTimeout`。使用 `DoHTTP` 时还要求 `HTTPError.Retryable`，只接受超时或已判定为暂时的传输中断。一般传输错误、证书失败、取消、拒权、额度、限流、解析、协议和数据错误均不触发。混合错误含拒权、额度或限流时也会阻止切换。429 按[同来源的预算](transport.md#超时限速与重试)处理，耗尽后仍不换源。整个调用的截止时间由 `ctx` 指定。
3. 主源及准备调用的候选须实现 `ContractProvider[Q]`。实际注册的适配器通过 `SourceContract(q)` 离线回答该请求能提供的口径，不能读取凭据或联网。主源口径不符时保留其失败并停止。已有只实现 `FetchPage` 的适配器仍可按单源方式使用。
4. 按 `Candidates` 顺序逐一核对。`Authorized` 表示使用者已确认该账号和本次用途的权限，默认未确认。SDK 同时校验端点、来源、访问方式、内置用途、环境、市场、场所、资产、粒度和日期或时刻范围。重复来源、未确认权限或范围不符会被拒选。拒选的候选不会进入 `FetchPage`。主动拒权或限流会终止后续切换。
5. 声明和 `Required` 必须使用一致的业务定义及版本 `Definition`、复权方式及基准 `Basis`、历史截止时刻 `AsOf`、字段名和目标单位、币种。定义、基准和字段使用公开标识，遵循[来源命名规则](client.md)。不适用复权的字段显式约定 `none`。`AsOf` 为空表示最新视图，不能替代历史时点。金额原值可以用分或元表达，由适配器保留原始单位并声明共同目标。适配器负责真实数据与声明相符，SDK 无法从任意类型的业务行反推这些条件。

个人服务器定时查询使用 `WithEnvironment(guanchao.Server | guanchao.Scheduled)`。外部适配器只在已核实权限后用 `RegisterFor` 声明支持的环境。单有 `Authorized: true` 无法把本机或仅后台的路径升级为定时路径。通过 `Discover` 和 `Check` 可以先核对声明，仍须按具体产品和用途核对账号、配额、留存与展示范围。研究清单中的候选没有自动选择权。

## 核对时效

策略启用时，`Required.Delay` 指定本次可接受的来源延迟上限。未指定时沿用原有行为，零要求已知无延迟，负值在发送前返回 `model.ErrInvalidRequest`。按上例，先查主源。

* 主源发生可切换故障时，先核实主源、再核实各候选的 `SourceContract.Delay`。声明未知或超过 5 分钟时，主源停止切换，候选被拒选。只有已声明上限不高于 5 分钟的来源可参与。
* 查询时逐页核对[实际延迟](results.md)。逐行优先采用独立 `Record.Meta.Delay`，没有独立出处才继承对应页的批次延迟。每个空页都检查本页的批次延迟，即使其他页有记录。不能把未知当零，也不能用约定上限填补实际报告。
* 整次查询成功后，只要一条记录或一个空页超限或缺延迟，就保留原结果和来源，返回 `model.ErrData` 和 `Stopped == guanchao.RejectDelay`，不继续换源。完整性只说明范围，应先检查错误。续页拒权、中断或截断时保留原始失败和部分结果，时效检查不会覆盖这些错误。
* 延迟与采集时刻 `Collected`、业务日期、历史截止时点和报价年龄各自独立。产品报告无延迟也可能只有上一场交易的报价。独立调用 `Compare` 对齐业务字段，不代替本次选源的时效检查。

从 v0.1.0 迁移时，`SourceContract` 新增末字段 `Delay *time.Duration`。原来按位置填写四个值的字面量需改为上例的具名写法，无时效约束时可省略 `Delay`。既有 `Provider`、`ContractProvider` 的方法签名保持不变。

`Result` 只含最后一次实际查询的记录，最终来源与覆盖范围在 `Result.Meta`。成功切换时 `err == nil`，先前的失败仍在 `Attempts`。全部失败时，返回错误保留主源与后续查询的原因，可用 `errors.Is` 或 `errors.As` 提取。没有可用响应时 `Result` 可能为零值，应先检查错误和轨迹。

| 证据 | 读取方式 |
| --- | --- |
| `Attempts[i].Source`、`Method`、`Coverage` | 判断查询顺序、取得方式和实际提交的请求范围。缺少范围的拒选项没有取页 |
| `Trigger`、`Err`、`Failures` | 前一实际来源触发切换的分类、本次独立错误与失败对象。业务数据和提取的原始错误均不应写入诊断 |
| `Rejected` | 当前候选被跳过的原因。`permission`、`duplicate`、`capability` 分别表示未确认权限、已尝试过该来源、准入或能力不符。后者同时检查 `Err` |
| `Stopped` | `trigger` 表示错误或上下文不允许继续。`contract`、`definition`、`basis`、`as_of`、`fields`、`delay` 分别定位缺少有效声明、业务定义、复权、时点、字段或目标单位、延迟不符，亦可出现在候选的 `Rejected` 中 |

## 逐字段比较

`Compare(left, right)` 接受两组 `ComparisonInput`。各组显式传入 `Contract`、完整的 `model.Result[guanchao.Observation]` 及对应的 `Attempts`。将业务行拆成观测时，保留来源、覆盖范围、逐行出处、原值、单位、币种和适用的数量规格。双方须使用同一市场、时间维度及目标口径。记录来源和范围须与本组相符。使用前先核实历史定义、版本和业务字段，不能把两张不同的榜单用同一字段名强行比较。

- 证券键使用完整的市场、场所、资产和本地代码。`Date` 填来源业务日，或使用 `At` 填明确偏移的时刻。时间按绝对值对齐，保留双方原始偏移与精度。再按 `Field` 对齐。同一组的重复键会报 `model.ErrData`，多版本记录应先选定同一版本。
- 报告按证券、时间和字段排列键的并集。`Matched` 统计无差异键。`Differences` 中一侧为空表示该侧缺行，`OutsideCoverage` 提示该键在一侧的覆盖区间外。双方都没给出的键无法由对比推断。`MissingValue` 表示已有记录、字段缺数，真实零仍参与比较。
- `Left` 和 `Right` 各自保留 `Raw`、`Meta` 和 `Normalized`。`UnitMismatch` 标出原单位、币种、数量规格或可换算性差异。即使归一后相等也能看到原始单位差。`ValueMismatch` 只在双方都有精确归一数值时判断，按十进制数值比较。币种不同、量纲不兼容、缺少乘数或无法精确换算时，`Normalized` 为空。详见[数值与换算](values.md)。
- 只输出双方出处、选源轨迹和比较结果，不合成行情、不评定最优价格，也不将覆盖外数据当作交易日缺口。

## 核对 12 个参考备用入口

按[参考清单](capabilities/references.csv)的 `row` 96–107 对应原文第 361–372 行。[准入声明](../admission/restrictions.go)版本 `2026-12-29.2` 按完整路径展开为 28 条，其中 6 条待核、22 条暂停。**没有获准调用的内置备用路径。** 以下场景只界定审查和核对范围，不能据此联网或获取文件。

| 行与入口 | 来源、方式和可能对照的能力 | 口径差异与当前限制 |
| --- | --- | --- |
| 96 官方龙虎榜备胎 | [s14](sources/access.md#s14) 沪市、[s15](sources/access.md#s15) 深市席位日表文件，`flow.seats` | 按榜单周期对照主表第 21、22 行。席位明细不能直接代替 `flow.leaders`。交易信息文件使用权待核 |
| 97 资金流备胎 | [s10](sources/access.md#s10) 在线个股日资金流，`flow.security` | 仅与第 30 行同分档、同日期的日指标对比，不能代替分钟数据。加工指标未获准，暂停 |
| 98 公告备胎 | [s15](sources/access.md#s15) 深市与 [x-notice](sources/access.md#x-notice) 沪市在线事件索引，`disclosure.notice` | 对照第 43 行的披露主体、时间与版本。索引链接不授予 `content.pdf` 获取权。深市程序化使用和沪市独立接口分别待核 |
| 99 官方两融备胎 | [s14](sources/access.md#s14)、[s15](sources/access.md#s15) 自备日明细文件，`margin.detail` | 对照第 26 行的市场和单位。未披露金额保留缺失，不直接补 `margin.total`。交易信息文件使用权待核 |
| 100 北交所行情备胎 | [s22](sources/access.md#s22) 北交所在线快照，`stock.quote` | 限第 1、7 行对应的 BJSE 时点行情。时延待核，不能补历史和完整盘口。使用方式与地域许可未核，暂停 |
| 101 腾讯资金流备胎 | [s01](sources/access.md#s01) 在线个股日资金流，`flow.security` | 与第 30 行按重叠日期和分档核对，短窗口不能补足 120 日。分档使用范围未明，暂停 |
| 102 腾讯板块备胎 | [s01](sources/access.md#s01) 在线板块排行快照，`sector.rank` | 对照第 24、25 行。核分类体系与排行时点，不拼接不同分类或代替 `sector.flow`。排行授权待核，暂停 |
| 103 腾讯所属板块备胎 | [s01](sources/access.md#s01) 在线归属快照，`sector.members` | 对照第 19 行。同名分类先核版本与层级，当前归属不能回推历史。归属授权待核，暂停 |
| 104 财联社涨停池备胎 | [s12](sources/access.md#s12) 在线最近交易日涨停池，`limit.up` | 第 49–53 行仅最近交易日同定义可比，不能补历史、炸板、跌停或主题归因。池数据与人工归因需分别授权，暂停 |
| 105 通达信大宗备胎 | [s37](sources/access.md#s37) 在线大宗成交日明细，`block.trades` | 与第 27 行按成交身份核对。`block.premium` 需要相同折溢价基准。第三方工具与明细使用受限，暂停 |
| 106 通达信龙虎榜备胎 | [s37](sources/access.md#s37) 在线席位日明细，`flow.seats` | 对照第 21 行，单日榜和多日榜分开核对。第三方工具与明细使用受限，暂停 |
| 107 上交所日 K 备胎 | [s14](sources/access.md#s14) 沪深在线日线，`stock.daily` | 对照第 2、8 行未复权沪深日线，不能替代分钟或北交所数据。日线及非展示权未获准，暂停 |

## 本地复现

```sh
GOWORK=off CGO_ENABLED=0 go run ./examples/fallback
GOWORK=off CGO_ENABLED=0 go test -v -run '^Test(Fallback|Compare|ExternalClientWorkflow)' .
```

示例为合成主源设置两次超时，预算耗尽后选择备用源，并向第三个独立来源查询对照组。可见主源失败、最终覆盖、同值不同单位和对照组缺行。

```text
primary timeout
standby 2024-04-01 2024-04-02
2024-04-01 1230 cent = 12.30 CNY
2024-04-02 missing control
```

[选择测试](../fallback_test.go)记录实际请求顺序 `primary → second → chosen`，分别检查受限准入路径和合成拒选场景。个人服务器定时用例排除本机、缺定时权限、延迟过高和未知四条路径。独立模块还核对续页中断、后页超限和空集缺延迟，均不得再次换源。[对比测试](../compare_test.go)覆盖缺行、数量乘数、零值、缺数、异币种、重复键和同一时刻不同偏移。

[独立工程测试](../consumer_test.go)在临时模块中仅引用公开包，使用本地替换和已缓存依赖，运行[适配器契约与串联用例](../examples/fallback/main_test.go)。串联用例验证能力查询零发送、429 等待 2 秒虚拟时间、取消后从调用方保存的续点恢复、重叠记录去重、批量逐项拒权、传输重试耗尽后的显式切换和两行核对。总计主源 7 次、备用源 1 次合成传输调用。另测双账号并发、上游改字段、重复游标和拒绝切换。这里没有访问真实来源，也没有验证任何账号的实际权益或行情覆盖。

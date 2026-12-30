# 客户端、能力声明与自定义来源

每个 `guanchao.Client` 拥有独立的注册表和内置准入快照。构造、注册、列出声明和校验请求均不调用适配器。查询必须显式给出来源与访问方式，没有默认来源或自动换源。

## 运行一个外部适配器

在仓库根目录执行 `GOWORK=off CGO_ENABLED=0 go run ./examples/provider`。[完整示例](../examples/provider/main.go) 只读本地合成的每股收盘价，预期输出 `example-archive 000001 2024-04-01 12.30 CNY`。它只依赖根包、公开模型和 Go 标准库，不需要真实账户。

1. 定义业务请求 `Q` 和单条结果 `T`。用 `NewEndpoint[Q,T](name, describe)` 构造一次端点，注册和查询共用这个对象。名称相同的另一端点不能替换已注册的请求校验逻辑。
2. `describe(q)` 校验真实业务参数并返回 `Scope`。该函数应为只读计算，不能联网或访问账号。证券请求使用 `q.ID.Validate()`，从该标识提取市场、场所和资产，时间范围取自请求本身。
3. 适配器只实现 `FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error)`。将调用方上下文传给实际读取。无需实现其他业务能力。
4. 以 `Register(client, endpoint, source, method, scopes, provider)` 一次注册一种能力的全部适用范围。名称及来源使用 1 至 64 位公开标识，首位为 ASCII 字母，其余可用字母、数字、点、连字符和下划线。不得填写账号、凭据或请求地址。

注册按来源、方式、端点名称、市场、场所、资产和粒度精确匹配。场所或资产为空表示这个维度不适用，不是通配符。日期闭区间或时间左闭右开区间可以限制声明的覆盖范围。声明没有区间时不在此层限定时段。相同路径不能重复注册，批量注册中一项错误会拒绝整次注册。

## 查询与准入

默认环境是 `Local`。本人服务器上的无人值守调用须显式传入 `guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled)`。路径要满足全部指定条件。`Offline` 表示取数不需网络，不能赋给在线路径。环境声明不会探测主机、创建调度器、获取账号或限制外部代码联网。

自有适配器使用 `Register` 时只声明本机。用 `RegisterFor` 分别声明已经核实的适用环境。选择内置产品时先查看[后台运行条件](sources/m2-server.md)。同一供应商的产品可以有不同准入。完整实例见[个人服务器取数](m2-verification.md#本人服务器非交互取数)。

| 接口 | 返回内容 |
| --- | --- |
| `client.Capabilities(source)` | 该来源已注册的声明副本，含名称、来源、方式、范围与内置身份。顺序没有优先级含义 |
| `client.Discover(selection)` | 按来源和获取方式查看各 `Offering` 的环境位和 `Err`，空列表表示没有匹配注册。可见条目也可能未获准。发现不会取凭据或请求上游 |
| `Check(client, endpoint, selection, q)` | 按实际请求校验声明与内置准入，成功也不表示账号已有权限 |
| `QueryPage(ctx, client, endpoint, selection, q, cursor)` | 一页强类型结果和下一页游标 |
| `Query(ctx, client, endpoint, selection, q)` | 从第一页开始的全量消费结果，发生中断时保留可用部分 |
| `Stream(ctx, client, endpoint, selection, q, plan, from, consume)` | 按业务唯一键逐页交付，返回最后已确认续点和可能的未提交页 |
| `QueryBatch(ctx, client, endpoint, selection, requests, plan)` | 按输入顺序返回每项的记录、错误和续点 |
| `QueryWithFallback(ctx, client, endpoint, primary, q, policy)` | [按显式策略选择备用源](fallback.md)，保留主源失败、拒选原因和最终来源 |
| `Compare(left, right)` | 按证券、时间和字段比较两组独立观测，保留原值、目标单位、缺失项和双方轨迹 |

`Selection{Source: source, Method: method}` 明确指定来源及取得方式。对于内置路径，还需按[准入清单](sources/admission.md)提供真实用途 `Use`。可通过 `WithCatalog` 为客户端传入 `Catalog.Disable` 返回的收窄快照。没有登记、仍待核实、已暂停或已撤销的内置路径均不能调用。适配器自报的声明不能打开内置路径。内置标识由 SDK 保留，自定义实现应使用独立来源名并自行核对外部权限。

例如 `s15` 的 `calendar.sessions` 文件路径限深圳市场日历、日粒度和 `admission.PersonalCalendar` 确认的个人日历用途。它的在线日历路径待核实，股票日线路径没有相同的准入声明。关闭 `s14` 的上海日历文件路径不会改变 `s15`。这些判断只说明准入规则，不能证明某个文件解析器已经接入。

用 `errors.Is` 判断 `model.ErrInvalidRequest`、`model.ErrUnsupported`、`model.ErrNotCovered` 和 `model.ErrUnauthorized`。内置路径还可以检查 `admission.ErrUnregistered`、`ErrPending`、`ErrSuspended`、`ErrRevoked` 或 `ErrConditions`。被拒的请求不会进入 `FetchPage`。

## 分页、出处和错误

需要保存进度、核对声明总数或处理页码、重叠和日期窗口时，使用[分页、批量与增量续取](pagination.md)。其中包含应用自行提交记录和续点的完整示例。以下为直接读取原始页的接口。

首个游标传空字符串。只有页读取成功且 `Next == ""` 才到达末页。单页的 `Complete` 或 `Empty()` 仅描述本页，空页也可能有下一页。游标是来源私有值，不能写入公共日志。格式化输出只显示页摘要，JSON 不包含 `Next`。需要逐页续取时，由调用方在本地保管游标，并配对相同来源、端点和查询条件。

```go
cursor := ""
for {
    page, err := guanchao.QueryPage(ctx, client, endpoint, selection, q, cursor)
    if err != nil {
        // 按业务要求处理 page.Result.Records 和 page.Result.Failures。
        return err
    }
    for _, record := range page.Result.Records {
        consume(record.Value)
    }
    if page.Next == "" {
        break
    }
    cursor = page.Next
}
```

- 每页的批次出处标明相同来源、方式和查询范围。有请求时间区间时，标为完整的页必须以该区间为覆盖口径。记录可单独注明更小的实际区间。来源、方式、市场冲突或覆盖越界会触发 `ErrProtocol`，不能以完整数据通过。
- 全量读取遇到重复游标、续页取消或失败时会停止。已取得的记录和出处保留在 `model.Result[T]`，用 `errors.Is(err, model.ErrPartial)` 判断。没有更细的上游证据时，失败项标注仍需确认的请求范围，不根据已读行猜测缺失的日期。不同业务事件的唯一键由领域接口决定，本层不按值去重。
- 成功页返回有效的 `Result` 和 `nil`。部分失败时提供 `Partial` 及具体的 `Failures`，客户端据此产生聚合错误。没有可用响应时返回零值页和 `model.NewError(kind, cause)`。未分类的来源错误按 `ErrData` 封装。详细的状态、错误链和恢复建议见[结果契约](results.md)。

`Stream` 按页消费。接收原生行情使用[订阅接口](subscription.md)，单独核对连接、回执、撤订、序列和中断后的陈旧状态。成功读到快照不会开通推送。

## 资源与并发

`WithPageLimit` 限制自动取页次数，默认不限制。配合任务截止时间和单页大小控制总工作量。参见[分页与续取](pagination.md)和[取消与内存测量](stability.md)。

在线适配器可通过 [WithHTTP 与 DoHTTP](transport.md) 注入按账号和来源隔离的单跳传输、凭据与诊断。只在通过准入的取页期间使用当前来源的权限。由 `DoHTTP` 读取的响应体在返回前已经关闭。

注册表允许并发查询和新增非冲突声明，调用适配器时不持有注册锁。多个并发查询可能使用同一适配器，适配器需保证读取安全，返回后的结果及其引用数据不能复作下一页的写入缓冲区。请求处理结束前调用方不要修改请求或其引用的数据。

注册不会移交资源所有权。适配器负责关闭每次读取打开的响应体或文件。调用方在所有查询退出后负责关闭自行创建的共享连接、文件或数据库。缓存、持久化和调度由调用方管理。

[外部包测试](../client_test.go) 对比只读表和计数 HTTP 传输的两种布局。[内置接线测试](../client_builtin_test.go) 验证用途、单路径停用和冒名注册。[分页测试](../query_test.go) 覆盖空中间页、取消、游标循环和出处冲突。测试均使用合成数据，不访问在线行情。

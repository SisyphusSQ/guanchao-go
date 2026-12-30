# 请求额度与重试

每个客户端按来源分别约束在线适配器的 `DoHTTP` 请求。已有 `HTTPPolicy` 和 `HTTPConfig` 用法保持不变。需要同时遵守多个滑动窗口时，配合 `WithHTTP` 或 `WithPublicDownload` 使用 `WithHTTPQuota`。未配置窗口时，仍遵守最小间隔、服务端退避和来源自己的限制。

## 按产品配置

以下数字来自[合成名录测试](../examples/quota/quota_test.go)，供演示使用。`transport` 是调用方注入的单跳传输。

```go
client := guanchao.NewClient(
    guanchao.WithHTTP(guanchao.HTTPConfig{
        Source: "example-directory", Origin: "https://example.invalid",
        Transport: transport,
        Policy: guanchao.HTTPPolicy{
            RequestTimeout: 20 * time.Second, AttemptTimeout: time.Second,
            MaxConcurrent: 1, MaxAttempts: 2,
        },
    }),
    guanchao.WithHTTPQuota("example-directory",
        guanchao.HTTPWindow{Requests: 1, Period: 3 * time.Second},
        guanchao.HTTPWindow{Requests: 3, Period: time.Minute},
    ),
)
```

- 按来源名称精确匹配，选项顺序不限。一个来源一次列完所有窗口，重复配置、空列表或非正次数和周期会在发送前返回 `model.ErrInvalidRequest`。只配置额度不会获得网络访问能力。
- 多个窗口同时满足才能发送。每个窗口都从当前时刻向前计算，刚好满一个周期的旧请求不再占用额度。没有自然日清零或跨进程共享。一个来源的所有端点和分页共用该客户端的记录。
- 仅在交给传输时扣额。失败发送和每次重试都计数，校验失败、签名前排队或凭据回调失败不计。文件下载的第二站不重复扣签发额度，两站仍共用并发上限、最小间隔和服务端退避。
- 使用同一账号、计费主体或出口的其他客户端和进程需由应用统一核算。客户端重建后不会恢复原记录。传输内部的额外重发及服务端实际计费以产品规定为准。窗口不授予批量、后台、留存或展示权限。

## 等待、退出与恢复

每次发送前取滑动窗口、`MinInterval`、`Retry-After` 和本次重试退避中最晚的允许时刻。等待可取消，唤醒后重新核算。调用上下文和 `RequestTimeout` 中较早的截止时间覆盖排队、签名、传输、读取和所有重试。`AttemptTimeout` 从该次签名前开始。整项批处理的预算交给调用方上下文。

连续签名的来源可设置 `MaxConcurrent: 1`。正常路径先等待再签名。若生成认证头期间其他请求占用额度或推迟了发送时间，SDK 会放弃这份签名，返回 `HTTPWait`、`model.ErrRateLimited` 和 `RetryAfter`。调用方确认仍可重复读取后，再发起新查询并重新取用凭据。此行为同样适用于只设置最小间隔或收到服务端退避的现有调用。

| 观察结果 | 处理方式 |
| --- | --- |
| 首次发送前等待将用尽预算 | 立即返回 `model.ErrRateLimited`，`Attempts=0`、`Exhausted=HTTPTimeBudget`，按 `RetryAfter` 安排下一次读取 |
| 已发送，重试等待将用尽预算 | 保留上次响应和分类，检查状态码、实际发送次数和等待提示 |
| 已取消或实际超时 | 用 `errors.Is` 和调用方的 `ctx.Err()` 区分取消、整项截止和单次超时，停止已取消的工作 |
| 拒权、来源不支持、范围未覆盖 | 分别处理 `ErrUnauthorized`、`ErrUnsupported`、`ErrNotCovered`。查明授权、能力和覆盖，不据此重试或换源 |

用 `errors.As` 提取 `*guanchao.HTTPError`，完整阶段和暂时性故障分类见[传输契约](transport.md)。`MaxAttempts` 包含首次发送，默认一次。仅来源允许且显式设置 `HTTPRequest.Repeatable` 的暂时性读取失败可在预算内重试。SDK 不重新执行整个 Provider，也不重试解析和业务错误。

[发财树](moneytree.md)维持来源专用限制。按出口 IP 核算的主站签发和直链共用每分钟 5 次、每小时 50 次和每天 200 次的额度。适配器只走签发后下载，按签发返回时刻保守地计入本地 1 分钟、1 小时、24 小时窗口。短窗口受限返回 `ErrRateLimited`，24 小时额度耗尽返回 `ErrQuota`，用 `*moneytree.LimitError` 读取等待提示。该来源串行处理，拒绝自动重试，文件请求还受短链有效期限制，无需再次配置这三组窗口。

## 独立消费验证

在仓库根目录执行 `GOWORK=off CGO_ENABLED=0 go test -v ./examples/quota`，或将[测试文件](../examples/quota/quota_test.go)复制到引用本开发版本的独立 Go 工程，执行 `go test -v .`。Go 1.25 起可使用标准库测试时钟。合成响应依次验证 429 等待五秒后成功、403 不重试、剩余 52 秒超出请求预算、等待中取消以及第 60 秒恢复。全程使用内存传输，不访问真实上游。

[并发与双站用例](../http_quota_test.go)覆盖原子扣额、来源隔离、签名竞争和文件站计数。[来源预算用例](../moneytree/budget_test.go)核对三个实际窗口的到期边界。

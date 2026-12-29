# 在线传输、凭据与诊断

只有调用方显式注入的单跳传输能通过 `DoHTTP` 发起请求。`NewClient`、`Register`、`Capabilities`、`Check` 不扫描账号、不读取凭据、不发请求。SDK 没有默认账号、统一代理、遥测、后台请求或自动换源。来源权限与接入条件仍按[准入规则](sources/admission.md)逐项判断。

## 运行本地示例

在模块根目录执行 `GOWORK=off CGO_ENABLED=0 go run ./examples/transport`。[完整程序](../examples/transport/main.go) 启动一个临时 TLS 回环服务，以占位令牌查询一条合成名录，打印 `example-feed complete 200` 和 `记录数 1`，退出时关闭服务。只需 Go 标准库。该程序不需要真实凭据，不能用于证明供应商权限或线上可用性。

## 为一个账号配置一个来源

```go
transport := &http.Transport{} // 独立连接池，不使用环境代理
defer transport.CloseIdleConnections()

client := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{
    Source: "example-feed",
    Origin: "https://feed.example.invalid",
    Transport: transport,
    Credentials: func(ctx context.Context, req guanchao.HTTPRequest) (http.Header, error) {
        // 仅作占位。应用需按授权的接口核对方法和路径，使用自己的令牌或签名。
        return http.Header{"Authorization": {"Bearer <application-token>"}}, nil
    },
    Diagnose: func(event guanchao.HTTPDiagnostic) {
        fmt.Println(event)
    },
}))
```

- 每个 `Client` 可用多个 `WithHTTP`，每个公开来源名只绑定一次。名称与 `Register` 和 `Selection` 严格一致。重复配置同一来源会拒绝发送。不同账号、地区或正式与测试环境分别建客户端、凭据回调和传输，避免意外复用有状态的连接或账号。`Option` 重用时，传入的函数及传输仍是调用方给出的同一对象。
- `Origin` 只含 HTTPS 协议、主机和可选端口，例如 `https://feed.example.invalid:8443`。请求必须提供同一主机和端口写法的 HTTPS 绝对地址。禁止 URL 用户名、密码、片段和其他目标。所有 3xx 均停止，包括同域跳转。不要自行跟随 `Location` 重发凭据。地区调整需重新核准目标及授权。
- 必须注入可信的 `http.RoundTripper`，每次仅向请求指定的目标发送一次，遵守上下文、TLS 校验和单跳约定。SDK 不修改进程级 HTTP 默认值，不使用自动重定向或共享 CookieJar。应用在全部查询退出后回收自己持有的连接和凭据资源。自定义传输、签名器和适配器属于应用的信任边界，SDK 无法约束其自行联网、记录或转发数据的行为。

## 在适配器中发送请求

在通过[客户端分派](client.md)的 `MethodOnline` 适配器内，直接使用 `FetchPage` 收到的上下文，按来源协议组装 `GET` 或 `POST`。例子里的 `payload` 是已编码的请求体。

```go
response, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{
    Method: http.MethodPost,
    URL: "https://feed.example.invalid/v1/read",
    ContentType: "application/json",
    Body: payload,
    RequireAuth: true,
    Repeatable: true,
})
```

1. 先验证来源和目标，再按需认证。只有 `RequireAuth` 为真才调用 `Credentials`。签名器接收请求副本，可读取方法、完整地址和正文字节。只返回本次必需的单值 `Authorization` 或 `X-*` 认证头。`Host`、`X-Forwarded-*`、`Cookie`、代理认证、正文控制头和含换行的值会被拒绝。SDK 不缓存认证结果，不代为登录或刷新令牌。应用负责密钥保管、有效期、轮换与撤销，回调须能并发执行。
2. 请求权限限当前来源的本次取页，嵌套分派不会继承，取页退出即撤销。不要将上下文交给取页结束后才运行的任务。无传输配置、离线路径和脱离分派的 `DoHTTP` 返回 `ErrUnsupported`。使用 `context.WithTimeout` 约束整次查询及响应读取。`Repeatable` 只在来源明确允许安全重复读取时设置，当前每次调用只执行一次 `RoundTrip`。
3. 响应体在返回前关闭。`MaxResponseBytes` 默认每次 8 MiB，可按来源配置正数上限。读取中断或超限不会返回截断载荷。收到完整的 4xx 或 5xx 时，适配器可在本地读取 `response.Body` 核对业务错误。始终先检查 `err`，不可用业务内容把拒权或限流解释为成功。2xx 仍须验证业务状态、字段和覆盖。

## 排障时只用安全摘要

`Diagnose` 默认关闭。配置后每次完成或失败同步调用，提供公开来源、固定阶段、数值状态码和公共错误分类。检查 `errors.Is(err, model.ErrUnauthorized)` 等分类，或用 `var detail *guanchao.HTTPError` 和 `errors.As(err, &detail)` 区分阶段。诊断阶段指 HTTP 调用本身，`complete` 不代表业务核验成功。

| 阶段或状态 | 调用方的处理 |
| --- | --- |
| `prepare` | 核对来源、是否重复配置、目标、传输和请求格式。不要尝试改写主机 |
| `missing_credentials` 或 `credentials` | 分别表示未配置回调，或回调失败、认证头不合法。在应用内部核对授权材料 |
| 401 或 403 | `ErrUnauthorized`。停止调用，检查账号、地区、令牌和目标权限 |
| 429 | `ErrRateLimited`。按来源限制等待，不轮换账号或目标 |
| 408、504、连接超时 | `ErrTimeout`。区分源端超时与 `context.DeadlineExceeded` |
| `transport` 或 `read` | 通常为 `ErrTransport`。核对网络及取消状态，读取中断时丢弃不完整响应 |
| 3xx、其他异常状态或响应超限 | `ErrProtocol`。核对已批准的地址、状态码和大小上限，不依据跳转地址更新凭据 |

`DoHTTP` 在传输边界舍弃原始错误对象。即使通过 `errors.As` 也不能取回含有请求地址或认证内容的底层错误。标准取消和截止原因仍可用 `errors.Is` 判断。`HTTPConfig`、`HTTPRequest`、`HTTPResponse` 的格式化与 JSON 不展开敏感字段。不要打印这些对象的原始字段、请求头、签名地址、游标、响应或整个上下文，也不要把这些内容塞入来源标识或自定义错误。其他适配器自行创建的错误仍按[通用错误契约](results.md)处理。

[本地传输测试](../http_test.go) 覆盖并发双账号和双来源、签名副本、同域与跨域跳转、离线及嵌套分派、取页结束时尚未完成的签名、认证失败、响应上限、错误链和诊断脱敏。所有标识和接口均为测试构造。

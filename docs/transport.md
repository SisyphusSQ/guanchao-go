# 在线传输、凭据与诊断

`DoHTTP` 只能使用为当前来源配置的单跳传输。自定义来源由调用方注入。专用适配器可在显式选源时绑定固定传输，例如 [ETF 清单直读](pcf.md#直读单份公开公告)只向所选交易所请求单份公告，不使用环境代理、账号、重定向或重试。`NewClient`、`Register`、`Capabilities`、`Check` 不扫描账号、不读取凭据、不发请求。SDK 没有默认账号、统一代理、遥测、后台请求或自动换源。来源权限与接入条件仍按[准入规则](sources/admission.md)逐项判断。

## 运行本地示例

在模块根目录执行 `GOWORK=off CGO_ENABLED=0 go run ./examples/transport`。[完整程序](../examples/transport/main.go) 启动一个临时 TLS 回环服务，以占位令牌查询一条合成名录。服务先返回 429，第二次返回 200。程序打印 `example-feed complete 200`、`发送次数 2` 和 `记录数 1`，退出时关闭服务。只需 Go 标准库。该程序不需要真实凭据，不能用于证明供应商权限或线上可用性。

## 到期、撤销和权限不足

[回环示例](../examples/transport/main.go)中 `NewTokenSource` 保存一个产品、账号和用途的凭据。只在该产品受限请求通过目标检查后，才从 `Credentials` 调用 `Token(ctx)`。已有来源若使用相同签名的回调，也可以传入 `tokens.Token`。不支持交互式登录，不读环境或磁盘，不会因账号变更或刷新失败而换源。匿名请求仍不执行凭据回调。

`AccessToken.ExpiresAt` 是应用给出的可用截止时间，零值只表示没有已知期限。按需预留时钟和传输余量。初值为空或过期时，由应用提供的函数在请求上下文内刷新。并发调用共享正在进行的一次刷新。等待者可独立取消，首个请求取消后仍有效的等待者可接续获取。刷新服务报错时，这一轮等待者共同收到失败，后续独立请求才会按需再试。

| 用 `errors.Is` 判断 | 应用处理 |
| --- | --- |
| `guanchao.ErrCredentialMissing` | 缺少有效初值和刷新入口，或未配置所需凭据。由应用显式注入 |
| `guanchao.ErrCredentialExpired` | 已到截止时刻且无法取得有效新值。核实产品签发时钟和委托范围 |
| `guanchao.ErrCredentialRevoked` | 调用 `Revoke()` 或刷新函数明确报告撤销。该实例及其副本永久停用，重新获权后另建实例 |
| `guanchao.ErrCredentialRefresh` | 刷新失败，原始错误不进入公开错误链。应用在自己的可信边界处理详情 |
| `guanchao.ErrPermissionDenied` | 目标返回 HTTP 403 或应用明确拒绝该产品权限。停止请求并核对权益，不能当成过期自动续签 |

以上错误均属于 `model.ErrUnauthorized`，取消或超时另按上下文分类。只收到 HTTP 401 时保留拒权和状态码，不能推断过期或撤销。应用须检查每个产品的精确方法、路径与权限，不向第三方地址传递令牌。不要记录令牌、签名、临时地址或原始错误。停用时先取消该账号的在途查询并调用 `Revoke`。本机停用只能阻止继续取用和刷新，无法撤回已交出的值或替应用向上游注销。

## 无账号的签发站与文件站

匿名文件接口可用 `WithPublicDownload(config, downloadOrigin)` 绑定签发站和独立的文件站。两站均须为预先核对的 HTTPS 源，共用同一个来源的传输、限速、诊断和响应上限。只允许无请求体、无认证头的 GET，配置凭据回调会使该来源无法发送。普通 `WithHTTP` 仍只允许一个站点。

适配器先向签发站请求一次临时地址，核对协议、主机、资源路径及有效期，再显式调用一次 `DoHTTP` 下载。任何 3xx 都会停止。传入的单跳传输须可信，不能附加账号、代理认证或 Cookie。禁止把临时地址、查询参数和响应原文写进诊断。

[单股分钟快照](ashareminute.md)使用专用传输。先取固定提交、固定证券的 Hub 对象，直接返回文件或由适配器审核一次 302 至列明的 HTTPS CDN。两跳不共享头部，不带凭据，无自动跟随、重试或回退。按单件 SHA-256 核对后才解析。签发参数、临时地址与响应都不进入错误摘要。该路径不改变 `DoHTTP` 的单跳限制。

## 为一个账号配置一个来源

```go
tokens := guanchao.NewTokenSource(guanchao.AccessToken{Value: "<application-token>"}, nil)
defer tokens.Revoke()
transport := &http.Transport{} // 独立连接池，不使用环境代理
defer transport.CloseIdleConnections()

client := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{
    Source: "example-feed",
    Origin: "https://feed.example.invalid",
    Transport: transport,
    Credentials: func(ctx context.Context, req guanchao.HTTPRequest) (http.Header, error) {
        if req.Method != http.MethodPost || req.URL != "https://feed.example.invalid/v1/read" {
            return nil, guanchao.ErrPermissionDenied
        }
        token, err := tokens.Token(ctx)
        if err != nil {
            return nil, err
        }
        return http.Header{"Authorization": {"Bearer " + token}}, nil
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

1. 先验证来源和目标，再按需认证。只有 `RequireAuth` 为真才调用 `Credentials`。签名器接收请求副本，可读取方法、完整地址和正文字节。只返回本次必需的单值 `Authorization` 或 `X-*` 认证头。`Host`、`X-Forwarded-*`、`Cookie`、代理认证、正文控制头和含换行的值会被拒绝。HTTP 传输不缓存认证头。可选的 `TokenSource` 保存令牌并按需调用应用的刷新函数。应用负责密钥保管、有效期、轮换与撤销，回调须能并发执行。
2. 请求权限限当前来源的本次取页，嵌套分派不会继承，取页退出即撤销。不要将上下文交给取页结束后才运行的任务。无传输配置、离线路径和脱离分派的 `DoHTTP` 返回 `ErrUnsupported`。`Repeatable` 只在来源明确允许安全重复读取时设置。默认只发送一次，[显式策略](#超时限速与重试)可允许有限重试。
3. 响应体在返回前关闭。`MaxResponseBytes` 默认每次 8 MiB，可按来源配置正数上限。读取中断或超限不会返回截断载荷。收到完整的 4xx 或 5xx 时，适配器可在本地读取 `response.Body` 核对业务错误。始终先检查 `err`，不可用业务内容把拒权或限流解释为成功。2xx 仍须验证业务状态、字段和覆盖。
4. 响应有唯一的 `Content-Type` 时，`HTTPResponse.ContentType` 提供原值，禁止写入日志。单跳传输声明正数长度时须交齐字节，否则视为读取中断。成功状态的响应超过上限时，同时匹配 `model.ErrProtocol` 和 `guanchao.ErrHTTPResponseTooLarge`。见[原件访问矩阵](content.md)。

## 超时、限速与重试

同一客户端可按来源设置[多窗口请求额度](quota.md)。额度与并发、最短请求间隔和上游退避同时生效，不能单凭某一个窗口仍有余额决定发送。

整次 `Query` 或 `QueryPage` 的截止时间用调用方的 `context.WithTimeout` 设置。跨多次查询共用一个任务预算时，将同一上下文传给每次查询。为某个来源设置 `HTTPConfig.Policy` 可缩短单个请求的预算。各层取更早的截止时间，不因重试或换页延长任务预算。

| `HTTPPolicy` 字段 | 零值行为 | 适用范围 |
| --- | --- | --- |
| `RequestTimeout` | 30 秒 | 一次 `DoHTTP`，包括排队、限速、签名、读取和所有重试 |
| `AttemptTimeout` | 继承剩余时间 | 每次尝试从签名前开始，含发送前再次核对限速、传输和读取 |
| `MaxAttempts` | 1 次 | 一次 `DoHTTP` 的实际发送总数，含首次 |
| `Backoff` | 1 秒 | 首次重试前的最短等待，之后逐次倍增 |
| `MinInterval` | 无固定间隔 | 同一客户端和来源的两次发送之间的最小间隔 |
| `MaxConcurrent` | 无额外上限 | 同一客户端和来源的并发名额。重试退避期间释放名额 |

字段不能为负。下面是合成来源的策略示例。实际值须按供应商、接口和账号的限制选择，SDK 不推断供应商额度，也不跨客户端或跨进程协调账号。

```go
policy := guanchao.HTTPPolicy{
    RequestTimeout: 10 * time.Second,
    AttemptTimeout: 2 * time.Second,
    MaxAttempts: 3,
    Backoff: 250 * time.Millisecond,
    MinInterval: 500 * time.Millisecond,
    MaxConcurrent: 2,
}
// 构造客户端前，将 policy 传给该来源的 HTTPConfig.Policy。
```

- 必须同时满足请求声明 `Repeatable`、故障属于临时情况、次数及时间预算足够。只考虑 HTTP 408、429、502、503、504，连接或读取超时、连接重置和响应体意外中断（`io.ErrUnexpectedEOF`）。即使是 GET 也需明确允许重复。每次重发都在同一来源重建原始请求体和认证头。
- 401、403、确定性参数错误、证书错误及重定向不重试。签名器失败和未配置认证不会发送。重试只作用于 HTTP 读取，业务层的拒权、额度不足、字段缺失或解析失败不会触发重放。来源若用同一 HTTP 状态表示不同业务限制、必须先检查正文才能判断是否可重试，请保持单次发送。
- 收到 2xx 或上述临时 HTTP 状态时，按 `Retry-After` 的非负整数秒或 HTTP 日期更新整个来源的最早发送时间。多个有效值取更晚的限制，无效值不用于排程。实际等待取退避、来源间隔和服务端限制三者中最长的剩余时间。即使本次没有启用重试，后续请求也须遵守来源限制。
- 对 2xx 上的有效提示，SDK 采用保守策略，成功数据照常交付，不重发。成功诊断的 `RetryAfter` 只报告当前响应头在读完时剩余的等待，不含本地间隔、配额或其他并发响应。若多个客户端或进程共用出口，调用方仍需协调额度与等待。参见 [RFC 9110 §10.2.3](https://www.rfc-editor.org/rfc/rfc9110.html#section-10.2.3)。
- 等待和读取都使用调用方上下文。排队或退避结束、签名和发送前，SDK 还会核对分派时的父任务。即使取消尚未传播到当前请求，也会在发现父任务已取消或超时时停止。使用 `context.WithoutCancel` 不能延长取页授权，还会切断等待和在途请求所需的取消通知，适配器应直接传入取页上下文。
- 已交给传输的请求无法撤回。自定义传输与凭据回调必须响应上下文，诊断回调应及时返回。没有后台重试任务。测试可通过 `HTTPConfig.Clock` 注入 `Now() time.Time` 和 `Wait(context.Context, time.Duration) error`，控制排程时间。Go 上下文的实际截止计时依然有效。

## 排障时只用安全摘要

`Diagnose` 默认关闭。配置后在一次 `DoHTTP` 完成或失败时同步调用一次，提供公开来源、固定阶段、数值状态码、公共错误分类和预算摘要。检查 `errors.Is(err, model.ErrUnauthorized)` 等分类，或用 `var detail *guanchao.HTTPError` 和 `errors.As(err, &detail)` 区分阶段。诊断阶段指 HTTP 调用本身，`complete` 不代表业务核验成功。

`Attempts` 只计实际调用 `RoundTrip` 的次数。`Retryable` 提示当前故障和重复读取条件允许重试，`RetryAfter` 给出建议的最短等待时长，JSON 以纳秒计。调用方仍要检查上下文和授权。`Exhausted` 为 `HTTPAttemptBudget` 表示次数用尽，为 `HTTPTimeBudget` 表示期限已到或等待后无法再发。若第一次收到 429 且下一次发送时间已经超出预算，调用会立即返回 `ErrRateLimited`、状态 429 和等待提示，不会假报 `context.DeadlineExceeded`。真正到达上下文截止时间时可用 `errors.Is` 判断，结合调用方的 `ctx.Err()` 区分整项任务和单次尝试。

| 阶段或状态 | 调用方的处理 |
| --- | --- |
| `prepare` | 核对来源、是否重复配置、目标、传输和请求格式。不要尝试改写主机 |
| `wait` | 排队、限速或退避未完成。取消时停止后续工作，检查已用次数和剩余时间。重试等待中取消仍能判断上次失败分类 |
| `missing_credentials` 或 `credentials` | 分别表示未配置回调，或回调失败、认证头不合法。在应用内部核对授权材料 |
| 401 或 403 | `ErrUnauthorized`。停止调用，检查账号、地区、令牌和目标权限 |
| 429 | `ErrRateLimited`。按来源限制等待，不轮换账号或目标 |
| 408、504、连接超时 | `ErrTimeout`。区分源端超时与 `context.DeadlineExceeded` |
| `transport` 或 `read` | 通常为 `ErrTransport`。核对网络及取消状态，读取中断时丢弃不完整响应 |
| 3xx、其他异常状态或响应超限 | `ErrProtocol`。核对已批准的地址、状态码和大小上限，不依据跳转地址更新凭据 |

任务在收到 401、403 或 429 后、读完响应前取消或到期时，主分类仍为取消或超时。用 `errors.Is` 可同时判断拒权或限流，403 还匹配 `ErrPermissionDenied`。其中 429 的有效 `Retry-After` 仍约束后续发送，不能因为没有读完响应体而立即重发。

`DoHTTP` 在传输边界舍弃原始错误对象。即使通过 `errors.As` 也不能取回含有请求地址或认证内容的底层错误。标准取消和截止原因仍可用 `errors.Is` 判断。`HTTPConfig`、`HTTPRequest`、`HTTPResponse` 的格式化与 JSON 不展开敏感字段。不要打印这些对象的原始字段、请求头、签名地址、游标、响应或整个上下文，也不要把这些内容塞入来源标识或自定义错误。其他适配器自行创建的错误仍按[通用错误契约](results.md)处理。

[本地传输测试](../http_test.go) 覆盖并发双账号和双来源、签名副本、同域与跨域跳转、离线及嵌套分派、取页结束时尚未完成的签名、认证失败、响应上限、错误链和诊断脱敏。所有标识和接口均为测试构造。

[预算与重试测试](../http_retry_test.go) 使用可控时钟验证暂时限流后恢复、来源间隔、次数和时间耗尽、重新签名、超时与读取中断。TLS 回环用例在响应读取期间取消调用，核对排队截止、连接释放和后续名额复用。

## 在 JSON 请求体中传递令牌

只在产品明确要求时选择 `WithHTTPJSONToken(config, tokens, field, allow)`。它与同一来源的 `WithHTTP`、`Credentials` 和匿名文件下载互斥。由调用方提供可信的单跳传输、固定 HTTPS 来源和一个产品或账号的 `TokenSource`。字段名使用字母开头，后续可包含字母、数字、下划线、点、短横线，总长至多 64 个 ASCII 字符。

1. 适配器发出 `RequireAuth: true` 的 POST，Content-Type 使用 `application/json`，请求体是**无令牌**的单个 JSON 对象。
2. `allow` 核实完整路径、所选产品和必要参数，仅接收原请求副本。拒绝时不取令牌。对象内存在重名、顶层已有同名凭据或正文无效会返回参数错误。SDK 在原有调度和认证步骤写入一个字符串字段，不改写业务数字，不将认证体拼入 URL，不开放跨站转发。传输实现不得记录请求体。
3. 从模块根目录运行 `GOWORK=off CGO_ENABLED=0 go test ./examples/transport -run TestJSONToken`。[示例](../examples/transport/json_token_test.go)只使用临时 HTTPS 回环服务，验证成功一次后主动撤销，下一次在发送前拒绝。它不代表任何供应商已获权。原有按头认证方式不变，移除该产品即可回退。

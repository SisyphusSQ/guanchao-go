# 公告、研报和节目文字稿的访问范围

运行 `CGO_ENABLED=0 go run ./examples/content`。[自编示例](../examples/content/main.go)先取永久链接，再读自备文字稿，最后在 `Server | Scheduled` 用途中显式调用自己的临时 TLS 服务。三步累计正文请求数依次为 0、0、1。示例只显示请求数和字节数，退出时关闭服务。

## 访问矩阵

先核实具体版本、用户身份、客户端使用范围和用途。每条路径单独判断。索引命中只提供获准的字段，不能据此代用户登录、抓取或缓存原件。

| 路径 | 使用入口 | 权限与输入 | 是否发出正文请求 |
| --- | --- | --- | --- |
| 仅元数据 | [公告](disclosure.md)、[研报](research.md)、[节目目录](news.md) | 自备获权索引。不能保留链接时将 `Origin.URL` 留空 | 否 |
| 永久链接 | [Resource.Link](../content/access.go) | 只返回已允许展示的索引入口，可指向详情页。未提供时返回 `ErrUnavailable` | 否 |
| 本地 PDF | `content.OpenFile` 与 `content.PDF` | 逐件确认有权持有和本地读取的公告、研报或其他 PDF。用户提供文件流 | 否 |
| 本地文字稿 | `content.OpenFile` 与 `content.Transcript` | 自有或获权的 UTF-8 纯文本，独立于节目目录 | 否 |
| PDF 直取 | [RegisterRemote 与 OpenRemote](../content/remote.go) | 授权的单件 PDF、核准的 HTTPS 目标和显式传输 | 仅在用户选择且授权回调通过后 |
| 文字稿直取 | 同上，另行注册 `Transcript` | 文字稿专用授权与目标，不能沿用 PDF 的注册声明 | 同上 |

内置来源仍遵守[准入限制](sources/admission.md)。[公告与附件](sources/access.md#s13)、[深市披露](sources/access.md#s15)、[沪市公告索引](sources/access.md#x-notice)、[研报 PDF](sources/access.md#s06)及[节目素材](sources/access.md#s25)均没有因此开放内置直取。使用者自行提供的授权也不能开放这些内置标识。下载、展示、存档、商用和转发的依据要分别核实。

## 从一条索引记录选定资源

在客户端先筛到目标版本，再选择渠道。公告使用 `disclosure.Item.Sources[i].Origin`，研报和节目使用各自的 `Item.Origin`。不要用跨渠道聚合编号、标题、相近日期或最新版替代用户指定版本。

1. `content.Resource` 中的 `Market`、`Kind`、`Origin.ID` 和 `Part` 共同标明用户要访问的那一件内容。必填 `Part` 是该版本内的附件标识。原渠道编号在不同栏目、类别或语言中可能重用时，用包含该区别的稳定标识逐件映射。不得放入短期地址或账号。
2. 历史查询传入相同的 `AsOf`。本版尚未公开或日期精度不足时不会交付内容。零值表示本次不核对历史时点。授权回调始终核对当前实际使用权，另行确认附件当时的可用性。附件另有发布时间或修订时，应提供附件自己的出处，不能沿用更早的目录日期。
3. 有原始字节数时填 `ExpectedBytes`，指解码传输编码后的原件大小。零值表示未知。它用于比对完整性，读取上限另行指定。

已有获权 PDF 的调用方式如下。`file` 是调用方已打开的 `io.ReadCloser`，`origin`、`market`、`part`、`asOf` 来自用户选择。上限仅为本例预算。

```go
resource := content.Resource{
    Origin: origin, Market: market, Kind: content.PDF, Part: part, AsOf: asOf,
}
doc, err := content.OpenFile(ctx, resource, file, 8<<20)
if err != nil {
    return err
}
defer doc.Close()
_, err = io.Copy(io.Discard, doc)
return err
```

`OpenFile` 从当前位置读取，接管并关闭输入，校验失败或取消也会关闭。取消时会并发调用输入的 `Close`，请使用能安全解除阻塞的读取器。输入文件应由用户在许可范围内自行选取，SDK 不扫描文件系统。

## 显式直取与隐私

通过 [WithHTTP](transport.md) 把自定义来源绑定到唯一 HTTPS 目标和单跳传输，按账号和来源隔离连接与凭据。原有 `RegisterRemote(client, source, market, kind, authorize)` 只登记本机主动使用。已确认后台定时直取授权时，客户端声明 `WithEnvironment(Server | Scheduled)`，分别用 `content.RegisterRemoteFor(client, source, market, kind, authorize, Server | Scheduled)` 为获准的来源、市场和类型登记。登记不访问外部服务。实际读取用 `content.OpenRemote(ctx, client, source, resource)` 取得流。

- 原件直取是在线能力。登记时不得包含 `Offline`。若客户端要求离线或其他未登记用途，查询在授权回调、凭据读取和网络访问之前停止。获权的自备离线文件用 `OpenFile`。查询自备目录的许可不能替代原件授权。
- 对每个原件预先记录已核准的渠道、原编号、版次、`Kind`、`Part`、用途与适用期限。每次调用按该记录和当前权益核对。例如同一公告的主 PDF、附表 PDF 和正文须分别获准。缺少一项、换版或已撤销时拒绝对应目标，不能沿用上次授权。

- 调用方的 `Authorize` 按当前用户、渠道、版本、附件和目的核对真实权限。只有获准才把受信映射中的直取地址交给 `Target.URL`。不要依据索引中任意链接或拼接用户文本生成目标。无权限返回空目标或 `model.ErrUnauthorized`。只有 `RequireAuth` 为真才使用该来源的凭据回调。授权回调、凭据和自定义传输都在使用者的信任范围内。
- 授权返回时若已取消或到期，不再请求文件。拒权、限流和取消等同时发生时，使用 `errors.Is` 分别检查，例如 `model.ErrUnauthorized`、`model.ErrRateLimited` 和 `context.Canceled`。回调的私有错误不进入结果。
- 使用单次 GET。拒绝异源初始地址和全部 3xx 跳转，包括同源跳转，不把凭据发送到新目标。不跟随登录页或解析页面脚本，不回退其他来源。需更换目标时重新核准并单独配置。
- 只有 HTTP 200 和符合约定的唯一响应类型才能交付。在线读取上限由 `HTTPConfig.MaxResponseBytes` 指定，默认为 8 MiB。本地读取要求显式正数上限。两条路径均在内存中有界读完并检查后才返回，原始输入或 HTTP 响应体届时已经关闭。调用方负责关闭返回的内存流，关闭时清除该缓冲区。流绑定调用方上下文，取消后停止交付。按并发量与材料大小分配内存。
- SDK 不保存、打印、转发或自动摘要正文。不要记录请求字段、响应头、临时地址、凭据、上下文或原始错误。只使用公共错误分类、请求次数及 [HTTPDiagnostic](transport.md) 中的安全字段。应用端复制出的字节与日志由应用自行管理。

## 校验范围与失败处理

| 判断 | 可用 `errors.Is` 识别的原因 |
| --- | --- |
| 未配置该能力或未提供相应方式 | `model.ErrUnsupported` |
| 拒权、缺必需凭据、401 或 403 | `model.ErrUnauthorized` |
| 无链接或原件 404、410 | `content.ErrUnavailable` |
| 跳转被拦截 | `content.ErrRedirect` |
| 返回 HTML 或常见登录表单 | `content.ErrHTML`，单靠网页不推断账号状态 |
| 声明类型不符或文字稿非有效纯文本 | `content.ErrMediaType` |
| 超过读取上限 | `content.ErrTooLarge`，成功状态下的 HTTP 超限也匹配 `guanchao.ErrHTTPResponseTooLarge` 和 `model.ErrProtocol` |
| 空响应、已知长度不符、部分响应或读取中断 | `content.ErrInterrupted` |
| PDF 结构损坏或不在支持范围 | `content.ErrInvalidPDF` |
| 取消、超时、连接失败 | `context.Canceled`、`context.DeadlineExceeded` 或在线路径的 `model.ErrTimeout`、`model.ErrTransport` |

[类型核对](../content/check.go)要求直取 PDF 为 `application/pdf`，文字稿为 `text/plain`，声明字符集时只接受 UTF-8。文字稿须有实际内容，逐份检查编码和控制字符，拒绝常见网页标记。不解析字幕格式、网页或音视频。未提供可信原始长度且来源正常结束时，无法仅凭纯文本判断是否缺少尾段。

[PDF 核对](../content/pdf.go)按 [ISO 32000-1 第 7.5 节](https://opensource.adobe.com/dc-acrobat-sdk-docs/standards/pdfstandards/pdf/PDF32000_2008.pdf#page=50)检查 1.0 至 1.7 和 2.0 文件头、结束标记、最后的 `startxref`、根引用与引用表大小。传统表核对末表在用对象的偏移、编号及代号，根对象在末表时核对目录类型。交叉引用流检查字典、直接长度和流边界。对[附录 F](https://opensource.adobe.com/dc-acrobat-sdk-docs/pdfstandards/PDF32000_2008.pdf#page=689)中的一种线性化布局，支持首页结束标记为 `startxref 0`、首页及末段均为交叉引用流的文件，另核文件长度、段间指向和共同根引用。校验只针对容器和传输，未遍历增量版本链、解压对象流、核对所有页面、验证数字签名或识别恶意内容。某些复杂编码、线性化布局或非规范文件可能被拒绝，结构保留的等长改写也可能无法识别。

## 分层证据

- [自制文件](../content/access_test.go)覆盖空白单页的两种交叉引用格式、删去中段仍保留头尾、对象编号损坏、流长度不符、文字稿混入控制字符、输入关闭、读取失败和取消。
- [自有 TLS 回环](../content/remote_test.go)核对 PDF 与文字稿完整消费、授权拒绝、认证、网页登录提示、异源跳转、缺件、超限、部分响应及取消。跳转目标收到零次请求。使用合成资料，不代表外部受限账号验收。
- 2026-12-29 在仓库外独立 Go 模块，用自定义来源单次读取 [W3C WAI 公开 PDF 测试件](https://www.w3.org/WAI/ER/tests/xhtml/testfiles/resources/pdf/dummy.pdf)。依据 [WAI 材料使用说明](https://www.w3.org/WAI/about/using-wai-material/)及 [W3C 测试材料许可](https://www.w3.org/copyright/test-suite-license-2023/)限定为本次内存核验。取链接零请求，直取一次 HTTPS 返回 200，校验后读完 13,264 字节并关闭。未保留或随仓分发原件。该无账号测试不验证真实券商、交易所、公告或节目的授权与可达性。获权后应逐渠道再核对版本、用户权限、字节数及允许用途。

# USGS 矿产品行业年报

## <a id="usgs-mcs"></a>个人服务器使用范围

2026-12-31（上海）核对 [USGS Publications Warehouse 开发接口](https://pubs.usgs.gov/documentation/web_service_documentation)、[USGS 出版物使用说明](https://www.usgs.gov/faqs/are-usgs-reportspublications-copyrighted)和[署名及例外](https://www.usgs.gov/information-policies-and-instructions/copyrights-and-credits)。仅开放美国地质调查局发布的 Mineral Commodity Summaries 年度行业研究目录，以及本人另行确认有权阅读的同站当期 PDF。该路径无账号、无付费、无自动开通。仅限本人非商业研究，标明 U.S. Geological Survey 和 DOI。美国公有领域说明只适用于其自行制作的内容。另行核对适用地区、留存和展示条件，不转载第三方数据、图表、照片或整份原件。

[示例](../../examples/usgs/main.go)默认不联网。本人确认运行环境和用途后，执行 `go run ./examples/usgs -personal-research` 查 2025 年书目。另选出版年用 `-year`。例如 `go run ./examples/usgs -personal-research -year 2026` 只查当年目录。核实该版原件使用权后再加 `-pdf`。示例逐件比对 2025、2026 年的 DOI、修订日和版本说明。其他年份或更新后的版本不会自动获准下载。示例把正文读到 `io.Discard` 后关闭，只记录书目信息和字节数。目录和原件共用一个 `usgs.NewClient`，单并发，两次发送至少相隔 66 秒。每次调用只发一次，不跟随重定向。官方的页大小建议不能用作频率承诺。跨进程额度由调用方协调，遇到限流或拒权即停。

## 书目和版本

- `AnnualEndpoint()` 按四位出版年查 `q=mcs年份&page_size=5`。上游为全文命中，SDK 再限定系列、年份、`indexId`、DOI 及出版机构。少报总数、错页和身份冲突报错。未找到目标记未覆盖，多于一页保留可用行并报 `guanchao.ErrTruncated`，不推断跨页唯一。
- `Entry` 保留标题、出版者、版本说明、出版日期 `PublicationDate`、发布日 `PublishedDate`、修订日 `RevisedDate` 和独立接收时刻 `Received`。`PublicTime`、`ModifiedTime` 原样保存，未声明时区的值不能换算成可知时刻。出版年也不能用作每项统计的报告期。
- `LandingPage()` 只构造书目链接。缺少版本、USGS 作者依据或唯一可核对的 PDF 时，保留合法书目并报告缺口。该路径没有逐章研究员、证券代码、一致预期或历史附件版本，不能据此完成个股研报验收。

## 原件与失败

`research.minerals_annual` 和 `research.minerals_document` 分别准入。`OpenPDF` 需目录响应中的原始 `Report`，并在客户端注册逐件 `AllowPDF`。原报字段被改动或经 JSON 回读后无法取件。仅允许目录明确列出的同站规范地址，不从标题、近似文件大小或 DOI 猜测附件。目录请求与文件请求间的远端换版无法仅凭固定 URL 排除。`Received` 分别标记两次接收时间。

[文件校验](../content.md)要求完整的 HTTP 200、PDF 媒体类型和容器结构。只注册目录时，单响应上限为 16 MiB。显式配置 `AllowPDF` 的客户端共享 20 MiB 的单响应上限，超限可检查 `guanchao.ErrHTTPResponseTooLarge`。原件完全读入内存并验证后才交付，处理时还会占用缓冲空间。`PDFSize` 是目录的展示值，`Document.Bytes` 是实收字节数。出错时可继续使用已获权目录，不尝试其他链接。部分响应、格式不符和容器不合格分别可检查 `content.ErrInterrupted`、`content.ErrMediaType` 和 `content.ErrInvalidPDF`。受控异常见[接口测试](../../usgs/annual_test.go)及[线性化样本](../../content/pdf_linear_test.go)。


## 2025 年样本

U.S. Geological Survey，《[Mineral commodity summaries 2025](https://pubs.usgs.gov/publication/mcs2025)》，DOI [10.3133/mcs2025](https://doi.org/10.3133/mcs2025)。2026-12-31（上海）在本机独立开发工程以 `Server` 模式核对该年唯一书目。初版 2025-01-31，目录列出 1.1 及 1.2，末次修订 2025-03-03。目录标注 9.94 MB，读完当期 PDF 10,431,998 字节，与响应长度一致。只保留元数据，未保存原件。该次开发使用本地模块替换。另在 [f751ee7505d0](https://github.com/SisyphusSQ/guanchao-go/tree/f751ee7505d0) 的无替换独立工程以 Go 1.27.5 取得同一条目录。上海 02:24:18 至 02:25:30，两次请求相隔 66 秒。PDF 响应长度和读取字节数均为 10,431,998。

## 2026 年样本和读取上限

U.S. Geological Survey，《[Mineral commodity summaries 2026](https://pubs.usgs.gov/publication/mcs2026)》，DOI [10.3133/mcs2026](https://doi.org/10.3133/mcs2026)。首发日 2026-02-06，目录列出 1.0 至 1.3，末次修订日 2026-05-27。按整份年报确认当前版本，不能由四条版本说明推断四份历史附件都已取得。

2026-12-31 上海 06:52 至 06:53，[1a7f8727ed56](https://github.com/SisyphusSQ/guanchao-go/tree/1a7f8727ed56746f4dd965fdd3ff0aac0f88f166) 的无替换独立工程收到书目，标注 16.8 MB。原件响应为 HTTP 200、`application/pdf`，声明长度 17,646,709 字节。旧客户端以 `ErrHTTPResponseTooLarge` 停止，不交付截断文件。

调整上限后，06:54:56 至 06:56:04 在开发树以 Go 1.27.5、Darwin arm64、关闭 CGO 和 `Server` 用途读取同一版。校验后流读至结束，共 17,646,709 字节。另用合成容器核对该大小和 20 MiB 均可读，多一字节即拒绝。两组均不保存原件。本次行业样本不能证明券商研报、个股覆盖或第三方转载权限。

合入后在[独立工程](../m2-verification.md#大文件与拒绝取件)按完整提交 [e8227f659686](https://github.com/SisyphusSQ/guanchao-go/tree/e8227f659686f98228c33cba7e0085b3bca01d74) 安装，全部依赖无替换。上海 2026-12-31 07:02:59 至 07:04:08，Go 1.27.5、Darwin/arm64、关闭 CGO，非交互使用 `Server | Scheduled`。目录指向 1.3 版，批准原件读取后校验、读完并关闭 17,646,709 字节的 PDF。另一路拒绝回调保留了目录，原件请求数为零。未留存文件。

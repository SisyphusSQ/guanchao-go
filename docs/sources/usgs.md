# USGS 矿产品行业年报

## <a id="usgs-mcs"></a>个人服务器使用范围

2026-12-31（上海）核对 [USGS Publications Warehouse 开发接口](https://pubs.usgs.gov/documentation/web_service_documentation)、[USGS 出版物使用说明](https://www.usgs.gov/faqs/are-usgs-reportspublications-copyrighted)和[署名及例外](https://www.usgs.gov/information-policies-and-instructions/copyrights-and-credits)。仅开放美国地质调查局发布的 Mineral Commodity Summaries 年度行业研究目录，以及本人另行确认有权阅读的同站当期 PDF。该路径无账号、无付费、无自动开通。仅限本人非商业研究，标明 U.S. Geological Survey 和 DOI。美国公有领域说明只适用于其自行制作的内容。另行核对适用地区、留存和展示条件，不转载第三方数据、图表、照片或整份原件。

[示例](../../examples/usgs/main.go)默认不联网。本人确认运行环境和用途后，执行 `go run ./examples/usgs -personal-research` 查 2025 年目录。另核该版原件后追加 `-pdf`。示例把正文读到 `io.Discard` 后关闭，只记录书目信息和字节数。目录和原件共用一个 `usgs.NewClient`，单并发，两次发送至少相隔 66 秒。每次调用只发一次，不跟随重定向。官方的页大小建议不能用作频率承诺。跨进程额度由调用方协调，遇到限流或拒权即停。

## 书目和版本

- `AnnualEndpoint()` 按四位出版年查 `q=mcs年份&page_size=5`。上游为全文命中，SDK 再限定系列、年份、`indexId`、DOI 及出版机构。少报总数、错页和身份冲突报错。未找到目标记未覆盖，多于一页保留可用行并报 `guanchao.ErrTruncated`，不推断跨页唯一。
- `Entry` 保留标题、出版者、版本说明、出版日期 `PublicationDate`、发布日 `PublishedDate`、修订日 `RevisedDate` 和独立接收时刻 `Received`。`PublicTime`、`ModifiedTime` 原样保存，未声明时区的值不能换算成可知时刻。出版年也不能用作每项统计的报告期。
- `LandingPage()` 只构造书目链接。缺少版本、USGS 作者依据或唯一可核对的 PDF 时，保留合法书目并报告缺口。该路径没有逐章研究员、证券代码、一致预期或历史附件版本，不能据此完成个股研报验收。

## 原件与失败

`research.minerals_annual` 和 `research.minerals_document` 分别准入。`OpenPDF` 需目录响应中的原始 `Report`，并在客户端注册逐件 `AllowPDF`。原报字段被改动或经 JSON 回读后无法取件。仅允许目录明确列出的同站规范地址，不从标题、近似文件大小或 DOI 猜测附件。目录请求与文件请求间的远端换版无法仅凭固定 URL 排除。`Received` 分别标记两次接收时间。

[文件校验](../content.md)要求完整的 HTTP 200、PDF 媒体类型和容器结构。响应上限 16 MiB。`PDFSize` 是目录的展示值，`Document.Bytes` 是实收字节数。出错时可继续使用已获权目录，不尝试其他链接。部分响应、格式不符和容器不合格分别可检查 `content.ErrInterrupted`、`content.ErrMediaType` 和 `content.ErrInvalidPDF`。受控异常见[接口测试](../../usgs/annual_test.go)及[线性化样本](../../content/pdf_linear_test.go)。


## 2025 年样本

U.S. Geological Survey，《[Mineral commodity summaries 2025](https://pubs.usgs.gov/publication/mcs2025)》，DOI [10.3133/mcs2025](https://doi.org/10.3133/mcs2025)。2026-12-31（上海）在本机独立开发工程以 `Server` 模式核对该年唯一书目。初版 2025-01-31，目录列出 1.1 及 1.2，末次修订 2025-03-03。目录标注 9.94 MB，读完当期 PDF 10,431,998 字节，与响应长度一致。只保留元数据，未保存原件。该次使用本地模块替换，正式验收另在无替换模块执行。

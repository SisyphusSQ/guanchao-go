# 公开材料审查记录

最新一次[开发提交清点](#m2-inventory)覆盖下列历史记录之后的主线。用源码或构建程序时，请按实际提交、目标和依赖版本选择对应证据。

2026-12-30 · [免注册路径补充审查](#免注册路径补充审查) · 2026-12-29 [审查提交 a6df885](https://github.com/SisyphusSQ/guanchao-go/tree/a6df885a7f8e18a59ba0973ace12e614cdc7dcce) · Git 树 `dcfa7fde173b7f085b17620fe442e1acd9691189`

**审查范围为这份源码、Git 归档和本地生成的开发版模块 ZIP。** 未发现仓内夹带的受限样本或可用凭据。本次补充了统计网站的显著署名、外汇与清单读取用到的第三方组件说明。每次选定候选提交后还要比对增量和实际分发物。这里不授予数据使用权，也不代表已完成在线验收。

[初始审查](https://github.com/SisyphusSQ/guanchao-go/blob/74bdfe2685d0d5e08d2a411b77af41af55ddc4f8/docs/public-materials.md)覆盖 `c3c6335` 的 35 个文件。当时尚未引入外部模块。在 `74bdfe2` 上清点全树，复审其后[八个变动文件](https://github.com/SisyphusSQ/guanchao-go/compare/74bdfe2...a6df885)，再按本页所标的提交重新生成两种归档和四份编译依赖清单。下表不含本页本次修订及同期补充的引用。

## 源码与构建清单

共 562 个文件，未压缩内容 3,724,660 字节。逐一检查 Git 类型、文件名和内容摘要。559 个普通文件和 3 个可执行的 Shell 脚本，均为 UTF-8 文本。无子模块、符号链接、`vendor`、二进制附件、截图、外部样本包、已提交日志、生成代码标记或 `go:embed` 资源。

| 范围 | 文件数 | 处理 |
| --- | ---: | --- |
| Go 库源码 | 278 | 核对包导入、文件头、协议常量与请求出口。未识别出供应商 SDK 片段或复制的第三方源文件 |
| 示例外的 Go 测试 | 114 | 自编数据、内存适配器、临时文件、故障传输和回环服务。文件格式依据见[依赖与格式说明](file-dependencies.md) |
| [示例](examples.md)的 Go 文件 | 74 | 68 个目录，含 67 个命令和一组纯测试示例。内置演示用合成材料。接收用户输入的入口见下文 |
| Markdown | 87 | 含 README、变更记录和领域文档。按链接或刊名、日期和栏目定位事实来源。核对限制、公开算例和调用方式 |
| [参考入口](capabilities/references.csv)与[任务表](capabilities/tasks.csv) | 2 | 入口与来源映射、字段、公开证据及限制。无逐笔、历史行情或持仓文件 |
| [开发脚本](../scripts) | 3 | 本地验证、公开材料清点、API 对照。维护工具、导出的 API 文件和机器日志不随模块分发 |
| [LICENSE](../LICENSE)、[.gitignore](../.gitignore)、[go.mod](../go.mod)、[go.sum](../go.sum) | 4 | 核对模板出处、许可、依赖版本与校验值 |

按完整提交读取 Git 对象并逐文件计算 SHA-256。分别展开 `git archive --format=tar` 和 [x/mod/zip v0.26.0](https://pkg.go.dev/golang.org/x/mod@v0.26.0/zip) 的 `CreateFromVCS` 归档。对比去掉模块前缀后的路径、重复项和内容。两份归档均匹配全部 562 个文件，模块检查无跳过或无效文件。该维护工具在仓库外运行。

| 本机审查产物 | 标识 |
| --- | --- |
| Git TAR SHA-256 | `154ee4b9a7a154ad0f2494e6a0beb1c51d5ff29eaa2d5e95da98b1316ac08e19` |
| 开发伪版本 | `v0.0.0-20261229141221-a6df885a7f8e` |
| 模块 ZIP SHA-256 | `5cf1a68446276cf4f722b644ec3e2d0f8684c17b600e78ea980f1bd36d462eeb` |
| [模块内容校验值](https://go.dev/ref/mod#authenticating) | `h1:wTj9qZD2xDbl1JEGLIu/bpmSoH7fBE6JTf5vz8QTcZ4=` |

归档的字节摘要只定位这次产物。版本前缀参与模块内容校验，不能把这份伪版本的校验值直接用作其他版本的校验值。

## 代码许可与引用

| 对象 | 依据 | 当前处理及后续要求 |
| --- | --- | --- |
| 观潮源码 | 根目录 [Apache-2.0](../LICENSE) 与 [GitHub 许可模板](https://api.github.com/licenses/apache-2.0) 的正文逐字节一致。SHA-256 为 `c71d239df91726fc519c6eb72d318ec65820627232b2f796219e87dcf35d0ab4`。 | 保留根许可。文末为许可使用示例。按 [第 4 条](https://www.apache.org/licenses/LICENSE-2.0) 核对修改标记、适用署名与上游通知。此树未识别需要另附 NOTICE 的分发内容。 |
| Git 忽略模板 | [github/gitignore 的 Go 模板](https://github.com/github/gitignore/blob/c2043973f0fcbdb3da5d68c46f446fe41350480c/Go.gitignore) 与仓库文件的 Git blob 均为 `8dd1ac9d22a96616e911c5157ce4deea22272baa`，[CC0-1.0](https://github.com/github/gitignore/blob/c2043973f0fcbdb3da5d68c46f446fe41350480c/LICENSE)。 | 保留原文件和出处，不计作程序依赖。 |
| a-stock-data v3.11.3 | [许可](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/LICENSE) 和 [原表定位](capabilities/matrix.md#计数与来源)。 | 仅核对入口及来源，保留项目、版本与原行引用。未分发该实现、说明正文、图像或数据样本。其代码许可不证明任何供应商准入。 |
| Longbridge 示例 SDK | [官方代码](https://github.com/longbridge/openapi-go/tree/db61dc6d295f277fe6fef3c9b979ba66fe8075df)、[Apache-2.0](https://github.com/longbridge/openapi-go/blob/db61dc6d295f277fe6fef3c9b979ba66fe8075df/LICENSE-APACHE) 与 [MIT](https://github.com/longbridge/openapi-go/blob/db61dc6d295f277fe6fef3c9b979ba66fe8075df/LICENSE-MIT)。 | 作为接入说明依据，未依赖、复制或随包发布。未来引入代码时按实际使用版本重新核对。 |
| Go 标准库 | [Go 的 BSD 三条款许可](https://go.dev/LICENSE) 与实际工具链的 `$GOROOT/LICENSE`。 | 当前源码模块引用标准库，未打包工具链或标准库源文件。若另发编译产物，随附实际构建工具链的版权、条件和免责声明，并复核所含其他组件的许可。 |
| 时区资料 | [model/date.go](../model/date.go) 导入 [time/tzdata](https://pkg.go.dev/time/tzdata)。工具链的 `lib/time/README` 说明了 [IANA 数据](https://www.iana.org/time-zones) 出处，[许可](https://data.iana.org/time-zones/tzdb/LICENSE) 区分数据与少数另有 BSD 条款的文件。 | 只引用标准库。仓库中没有单独分发的时区包。打包时应按实际使用的工具链核对。 |

## 模块图、编译与工具

[模块声明](../go.mod)和[依赖校验值](../go.sum)固定实际使用的组件，无本地替换。引入逐证券推送后，完整模块图有 4 个直接和 12 个间接依赖，其中 10 个模块进入 SDK 或测试的编译清单。下表记录 `x/text` 升级前的表格和币种依赖，当前版本见[开发提交清点](#m2-inventory)，后文单列分钟档案的增量。各模块的代码出处、作者、许可原文、附加声明和文件格式依据见[依赖与格式说明](file-dependencies.md)。

| 模块 | 版本和地位 | 编译内容与许可核对 |
| --- | --- | --- |
| `github.com/richardlehane/mscfb` | `v1.0.10` 直接 | 1 个包，读取 CFB。Apache-2.0 |
| `github.com/richardlehane/msoleps` | `v1.0.3` 间接 | 1 个 `types` 包。Apache-2.0 |
| `golang.org/x/text` | `v0.28.0` 直接 | 13 个包。表格及 PCF 解码、币种和相关语言表。BSD-3-Clause，另核生成表的上游依据 |
| `golang.org/x/mod`、`x/sync`、`x/tools` | 分别为 `v0.26.0`、`v0.16.0`、`v0.35.0`，间接 | 来自 `x/text` 的模块图。四个目标清单均未编入，BSD-3-Clause |

原生推送另用 [gorilla/websocket v1.5.3](https://github.com/gorilla/websocket/tree/v1.5.3)，一个外部包，模块声明 Go 1.12，无新增间接依赖。使用 [BSD-2-Clause](https://github.com/gorilla/websocket/blob/v1.5.3/LICENSE)，许可原件 SHA-256 为 `2be1b548b0387ca8948e1bb9434e709126904d15f622cc2d0d8e7f186e4d122d`。源码依赖由 Go 模块解析，分发包含其代码的二进制时需随附相应版权、许可和免责声明。未随库提供供应商凭据或推送原件。

上表六份实际模块中未见独立 NOTICE 文件。两个 Apache 模块的 `LICENSE.txt` 摘要相同，为 `cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30`。四个 Go 扩展模块的 `LICENSE` 摘要相同，为 `911f8f5782931320f5b8d1160a76365b83aea6447ee6c04fa6d5591467db9dad`，均按 SHA-256 计算。Go 扩展模块另保留上游 PATENTS 的位置。

[分钟档案](file-dependencies.md#分钟档案)新增 1 个直接和 8 个间接模块。其中 6 个模块进入构建。复核 [e48bde3](https://github.com/SisyphusSQ/guanchao-go/tree/e48bde3f3f5965b38a6fdd5f6206416e23cc634c) 的模块清单、各目录声明、`go.sum` 和实际导入。无本地替换，无独立子模块。1.25.0 和 1.27.5 在 Linux/amd64 均比 Darwin/arm64 多一个外部包 `github.com/klauspost/compress/internal/cpuinfo`。

| 关闭 CGO 的依赖清单（含测试） | Darwin/arm64 标准包 | Linux/amd64 标准包 | Darwin / Linux 外部包 |
| --- | ---: | ---: | ---: |
| Go 1.25.0 | 216 | 217 | 64 / 65 |
| Go 1.27.5 | 238 | 239 | 64 / 65 |

以上统计的是 `go list -deps -test` 的依赖范围。单个应用的链接结果还取决于实际导入。Darwin 原生执行和 Linux 交叉编译见[本地验证](local-verification.md)。[API 对比工具](release.md#保存和比较公开-api)在独立工程中单独构建，不随 SDK 附带。其依赖版本与表中 SDK 依赖区分记录。

## 用户直连整合复核

[794a9f9](https://github.com/SisyphusSQ/guanchao-go/tree/794a9f90c05131567192165e51a9b00ecfc8ef4f) 的树为 `a7fc10c735d6813731342b19763e2fcabf3a2f28`。Git 文件 618 个，合计 4,213,883 字节。包括业务及工程 Go 源文件 298 个、测试 134 个、示例文件 83 个、Markdown 94 个、CSV 2 个、开发脚本 3 个和根目录另 4 个文件。所有文件均为可读文本。

- 从主仓按完整提交号生成的 TAR 为 618 个文件，SHA-256 为 `5fac7b857576cc6e2d5f686f714c6eb59fff32c09376af594a2fa663e7f3d422`。用 `x/mod/zip` 创建的开发版模块 ZIP 为 618 个有效文件，无遗漏或非法路径。压缩文件 SHA-256 为 `9f0d58b11784c2c68fcc75f41494c1736752d31723135a12b83711a240dabdf2`。解包后与 Git 对象逐文件比较相同。
- [独立工程实际下载](release.md#开发提交的复核记录)的版本、来源和 Go 模块内容摘要一致，解包后按文件清单核对 618/618。未在发行平台创建版本。材料证据限该代码提交，后续调整的文档和清单在选定候选时另核。
- 凭据模式命中 19 处、赋值模式 14 处。新增的地址含测试用非法用户信息，用于确认跳转会被拒绝。其余是测试、占位值、校验模式或摘要字段。个人路径模式命中的是上交所法律声明 URL 中的路径段，媒体模式命中审查脚本自身。未发现可用凭据、签名下载地址、账户文件或原始行情。参见[档案依赖与许可](file-dependencies.md#分钟档案)。

2026-12-30，Darwin/arm64、Go 1.27.5、`CGO_ENABLED=0`，在集成工作副本用 `govulncheck v1.8.0` 对 `./...` 做源码检查。更新压缩库及系统包后，扫描报告未发现命中实际调用的已知漏洞。`x/text v0.28.0` 模块还有 [GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629) 和 [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970) 两条公告，所涉包未导入。结果限本次工具链和漏洞库，不涵盖其他 Go 版本。

本次仅审核源码分发。若另附预编译程序或复制依赖源码，先按产物实际包含的代码、时区和数据表核对归属。随附适用的 Apache、Go BSD、Unicode 和其他许可通知，不能以项目根许可、链接或这份清单替代原文。没有证据的组件不得加入分发包。

## 免注册路径补充审查

[ad1cada](https://github.com/SisyphusSQ/guanchao-go/tree/ad1cada3f90bb69d5041be7ea09c9bb3c1c8dbd8) 的 Git 树为 `6387deaac6765e3895a70aeb9119770b3eba7dc3`。Git 归档、开发模块 ZIP 与独立模块下载结果均为 593 个文件，地址、文件清单和摘要按[消费记录](acceptance.md#免注册路径的独立消费)复核。未引入新依赖。凭据模式和赋值规则分别命中 18 和 14 处，均为合成数据、文档、校验或诊断路径。新增的匿名接口只提交固定的公开主机、路径格式、合成应答与脱敏统计。未包含有效令牌、签发后的下载地址、历史样本、行情文件或真实原始行。后续文档更新不属于这个归档。

## 公开资料与用户权限

| 内容 | 核对和处理 |
| --- | --- |
| 自编样例和附件 | [文件读取](files.md)、[PCF](pcf.md)、[交易日历](szse.md)和[附件读取](content.md)使用自编输入覆盖格式。W3C WAI 测试 PDF 仅在独立工程中内存核验，仓内只留依据和结果。未打包真实原件、业务明细或私有配置 |
| 公司与市场 | [历史回放](historical-replay.md)、[复权](adjustments.md)、[股东与回购](ownership.md)、[涨跌停](price-limits.md)按公开披露或报道定位个别事实，保留计算方法、精度、日期和未核范围。没有原始行情表、研报正文或下载镜像 |
| 指数、基金与衍生品 | [指数资料](index-series.md)、[基金持仓](fund-holdings.md)、[期货](futures.md)、[连续合约](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/continuous.md)分开注明手工观察、独立复算和缺失项。不能由单项事实推出批量使用、自动访问或文件再发行权 |
| 期权金额 | [单位核对](options.md#合约条款与权利金单位核对)采用三组自编权利金。删除教学报价与例题，分别标明合约规格、档数、换算和实际适用边界。未附手册、合约表或交易记录 |
| 资讯引用 | [快报索引](news.md)按 [Eurostat 说明](https://ec.europa.eu/eurostat/help/copyright-notice)补充原题名、发布日、访问日期及链接。未转载原始序列、图片或第三方正文 |
| 宏观、外汇与固收 | 见[宏观](macro.md)、[事件](macro-calendar.md)、[外汇](fx.md)、[债券](bonds.md)中的具体出处。对照[国家统计局网站条款](https://www.stats.gov.cn/wzgl/202302/t20230217_1912857.html)和[波兰汇率表使用说明](https://static.nbp.pl/dokumenty/regulaminy/regulamin_nbppl.pdf#page=1)补充来源、网站、复核及加工说明，不随附数据库或汇率表 |

[来源审查](sources/access.md)逐项记录 37 个基线来源及新增候选。[准入清单](sources/admission.md)按方式区分在线、用户文件与本地计算。除 MoneyTree 和 TickFlow 外，单份沪深 [ETF 公告 XML](pcf.md#交易所正式公告抽查)、[分钟研究快照](sources/access.md#ashareminute)和[单股教学明细](sources/access.md#ddbsample)通过限定用途的直连审查。SH1 Day 只接收个人合法取得的文件。仅限本人有权进行的非商业研究，不能将准入推及行情传播或开发其他产品。不得提交原件、行情值、临时签名、带授权的地址或下载缓存。自定义来源由使用者核实访问资格。

- 可选扩展 [Longbridge](longbridge.md) 待核账号、区域、具体行情权益和实际量额单位。[通达信](tdx.md)待核外部读档权限与文件格式。文件、连接和[双源核对](reconciliation.md)分别记录，不能以其中一项代替其他验收。
- [MoneyTree](sources/access.md#moneytree)、[TickFlow](sources/access.md#tickflow) 与 [SH1](sources/access.md#sh1) 分别限定研究用途。深市月交易日、沪深周月线、沪市盘口和部分盘后逐笔有实样核对。[ETF 禁止替代](pcf.md#禁止现金替代实测)已用管理人正式档案核验，仓库只保留原件公开来源、格式说明、合成输入和核对统计。[原生 1 分钟](stock-bars.md#公开快照的分钟核对)已核沪深北三个窗口。示例只含单件公开对象的路径参数、摘要和核对窗口。没有原始行情、Parquet 文件或 CDN 签名。按源分笔已核对两份单日教材，原生聚合口径与同窗全量汇总未知。旧版研报专用检索未核到服务权限，现已归档。当前阻塞路径见[任务表](capabilities/tasks.csv)的 `blocked` 项。缺口限制相应功能的公开承诺，不随源码提供受限样本。
- [分笔 CSV](stock-intraday.md#本地分笔-csv) 的演示和测试用自编记录。[DolphinDB 教学样本](stock-intraday.md#dolphindb-教学样本核查)及对照日线在仓库外核查。未带入原始文件、真实成交、下载缓存或签发地址，未从教学用途推定行情使用权。 [按源读取](stock-intraday.md#按源返回分笔)的示例与回归输入均为自编。在线示例只含公开教材地址、版本摘要与两个证券标识，默认不联网，主动运行也只输出结构和统计。

## 地址、凭据与诊断

- 检查私钥标记、常见令牌、URL 认证与参数、赋值、个人目录、编码附件、进程调用和输出位置。认证相关的 14 处格式命中与 13 处赋值命中逐处核对，含重复位置。涉及合成占位、拒绝与脱敏测试、文档和令牌回调，未发现可用凭据。两处疑似本机目录均为上交所网站路径。媒体标记出自清点脚本自身。模式筛查不能证明任意格式的秘密均不存在。
- 初审的 URL 字面量包括 [Longbridge 固定域名](../longbridge/client.go)、[PCF 命名空间](../pcf/xml.go)和[交易规则出处](../signal/moves_rules.go)。后两类不发请求。另查[通用传输](transport.md)和[附件访问](content.md)的实际目标由调用者显式配置，不能据此开放内置来源。
- [交易所单份公告直读](../pcf/online.go)只拼接已校验的代码和业务日，不传账号、密钥或用户文件。内存处理的是本人有权用于非商业研究的单份公开 XML，仓库只保留自编测试、文件格式、来源信息和汇总计数。下载路径与 XML 命名空间用途不同。
- [易方达档案](../pcf/efunds.go)校验明确的单份公开文件链接、代码和日期。只向管理人静态文件站发送匿名请求，不接受任意地址、签名、账号、跳转或备用来源。
- 库中两个疑似日志位置是自然对数计算。检查示例、测试及文档中的输出，读取个人文件和对账只应保留允许的本机结果。[对账摘要](../stock/reconcile/report.go)默认格式化为计数。诊断仍可能涉及用户提供的名称、日期、范围、成员位置或机器路径。不得公开原始日志、续点、签名地址、未脱敏标识或未经授权的行情内容。故障与纠错按[维护手册](maintenance.md)处理。

[PCF 读取](pcf.md)的错误现在只显示已知字段别名或结构标签。用自编 XML 核对了表头和成分空扩展，错误文本、Go 格式与 JSON 均不含私有标签，仍能定位行号和成分序号。成功读取的扩展字段保留原文，需要按用户资料处理。[分页示例](../examples/pagination/main.go)创建临时目录或读取续点失败时只记步骤。模拟这两种失败，均未打印机器路径。

## 公开行情材料复核补记

在提交 `590afda` 上单独检查[复权](adjustments.md#公开收盘价对照)、[历史回放](historical-replay.md)和[龙虎榜](flow-seats.md)的报道引用。根据《证券时报》2025 年 4 月 26 日《版权声明》第二项，复核后移除两份收盘统计的原文链接。按刊名、出版时间、标的和栏目定位，只记录独立核算所需的两笔收盘事实、公式与边界。龙虎榜单项核对同样没有附报道原文或原始表格。以上材料均不作为随包行情、内置采集或分发依据。

## 单日明细与公开材料

[分笔整合提交](https://github.com/SisyphusSQ/guanchao-go/tree/b6e05b0a013e78468c8e2754c85fe0327e190e79)沿用已有的标准库 ZIP、HTTP 和 `golang.org/x/text`。与上述分钟整合版本相比未新增模块。固定目录摘要及两个原表的 SHA-256 仅用来标识公开教材版本。原始行情、受限文件、日志和下载缓存不入包。示例无默认外连，无 DolphinDB 数据库、专用驱动或外部脚本依赖。原始字段映射可能包含调用方提供的任意额外列，排障时只分享必要的脱敏统计。

## <a id="toolchain"></a>主用版本与依赖复核

2026-12-31（上海）在 [ec33dfa](https://github.com/SisyphusSQ/guanchao-go/tree/ec33dfac8d204e59f263c5be5d33c80cbc1b29a3) 上核查。Darwin/arm64 原生、CGO 关闭，`govulncheck -test ./...`，工具 v1.8.0，本次取得的官方库时间为 2026-12-16 21:59:06 UTC。以下只覆盖当时可见的公告与编译路径。扫描包括示例和测试，不能代替权限检查，也不能断言任一消费程序实际暴露。

- Go 1.27.2 的可达调用涉及六条标准库公告，分别为 GO-2026-6809、6859、7038、7049、7051、7052。依照 [Go 版本记录](https://go.dev/doc/devel/release#go1.27.0)将 CI 主用版本和独立消费工具链改为 1.27.5，同一代码不再报告可达项。最低 1.25.0 仍作隔离兼容检查。源码依赖不能替调用方升级已链接进二进制的标准库，实际使用应核对 `go version -m` 并重新构建。
- 旧版 `x/text` 还有 [GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629) 和 [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970) 两条模块提示，未命中本项目实际调用。工作副本将其升级到 [v0.41.0](https://github.com/golang/text/blob/v0.41.0/go.mod)，保留 Go 1.25.0 下限。新图的 `x/mod`、`x/sync`、`x/tools` 分别为 v0.38.0、v0.22.0 和 v0.48.0。复核四份 LICENSE 的 SHA-256 均为 `911f8f5782931320f5b8d1160a76365b83aea6447ee6c04fa6d5591467db9dad`，均有 PATENTS，根目录无单独 NOTICE。具体范围见[文件依赖](file-dependencies.md)。
- 组合更新后本机扫描没有报告命中项。实际候选仍须记录所用库快照、新增路径、模块 ZIP 和许可。以上不改写较早版本的统计，也不替代 Linux 原生运行记录。若 CI 工具链不可用，暂停对应验收。不要以有已知问题的版本构建上线。

## <a id="m2-inventory"></a>开发提交清点

### <a id="inventory-69dcbcbc"></a>开发提交 69dcbcbc62b9

上海时间 2026-12-31 11:47，使用 Go 1.27.5、Darwin/arm64，关闭工作区和 CGO，无本地替换，从 Git 直接解析[代码对照提交](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61)。树为 `db39eca6a77a03ba404400cfb7c371d06e35fc72`，Git、源码 tar 和模块 ZIP 的 1,298 份文件逐项一致。

| 核对项 | 本次记录 |
| --- | --- |
| 模块 | `v0.1.1-0.20261231034625-69dcbcbc62b9`，摘要 `h1:kUfImLP+n7YQRzJgv3wboBtAOoF6YH9oboyVQKeNSWY=`，`go.mod` 为 `h1:vtLZkoOLGOotxQNoX4FlO3Kw/FdJJL0CRnpn2oS8UaM=` |
| 模块 ZIP | SHA-256 为 `3dcf0bb7f439fb0aeea2190abade390dd10b7fe9c76174b5b5fec18b148d0412` |
| [相对 dfd5c422ea10 的增量](https://github.com/SisyphusSQ/guanchao-go/compare/dfd5c422ea10...69dcbcbc62b9) | 共 21 份，新增 3 份，无删除。除 4 份 API、CI 与公开材料记录外，其余对应[港美自选](sources/overseas.md#tickflow)及[沪深北按日对照](market-breadth.md#moneytree)。测试使用自编响应，变更文件未见凭据、个人路径、签名链接或受限原件 |

`go.mod`、`go.sum` 未变，新增导入仅涉及标准库和本模块，依赖许可沿用[原记录](#inventory-c1d44ae5)。下列漏洞扫描、六个示例及 Linux 双架构独立消费仍按[原提交](#inventory-dfd5c422)认定。新增入口的验证范围见[开发交接](release.md#m2-handoff)。

### <a id="inventory-dfd5c422"></a>开发提交 dfd5c422ea10

2026-12-31 上海时间 11:24，核对[开发提交 dfd5c422ea10](https://github.com/SisyphusSQ/guanchao-go/tree/dfd5c422ea107e9d2acf6647f2a8064a515311cf) 的树 `7e60cc146ad363164c40ab0eaf71633a1067f1dd`。以下仅覆盖该提交。

| 对象 | 增量核对 |
| --- | --- |
| 归档 | Git、源码 tar、模块 ZIP 各 1,295 个文件，路径和内容逐项相符。ZIP 的 SHA-256 为 `bd471031cd07f440a1312eb0ebcc1e8b734286f0afabd2013fbc53e0eaaba574` |
| 模块 | `v0.1.1-0.20261231032300-dfd5c422ea10`，模块 `h1:1vXCguib/Oz9NQ3u6uO1/edrRXOIKVMfHJ4l22gwklY=`，`go.mod` 为 `h1:vtLZkoOLGOotxQNoX4FlO3Kw/FdJJL0CRnpn2oS8UaM=` |
| 公开范围 | [变动 70 份](https://github.com/SisyphusSQ/guanchao-go/compare/c1d44ae5158d...dfd5c422ea10)，含新增 21 份。唯一新增的带参数地址来自[美联储订阅的合成签名测试](https://github.com/SisyphusSQ/guanchao-go/blob/dfd5c422ea107e9d2acf6647f2a8064a515311cf/fed/client_test.go#L91)。未见可用凭据、真实签名链接、个人路径或受限原件随增量分发 |
| 依赖 | `go.mod`、`go.sum` 和含测试的编译清单中的 11 个外部模块未变，沿用[上次许可核对](#inventory-c1d44ae5)。本次 `govulncheck` 仅检查 Darwin/arm64 下 Go 1.27.5 的含测试代码，覆盖 448 个根包，未报告可达调用。[两条包级及七条模块级提示](#nsdp-dependency)仍在 |
| 独立消费 | 按该版本执行六个[示例](examples.md)的默认入口，`cnb`、`fed`、`fundreference`、`nsdp`、`stockpools` 和 `tickflow/overseas` 均正常退出，工作目录无新增文件。其他示例按原版本记录。[两种 Linux 原生运行](ci.md#native-development)另列，均未验证真实业务服务 |

### <a id="inventory-c1d44ae5"></a>新增分词依赖后的清点

2026-12-31 上海时间 09:38 至 09:41，使用 [c1d44ae5158d](https://github.com/SisyphusSQ/guanchao-go/tree/c1d44ae5158dd4875d906c559e1514ef086aa7f0) 的树 `81c086c5d7b9fc729da1778268277b0e5168daed`。首次直接取件失败，随后按同一完整提交从 Git 成功取得，核对下载记录的来源、完整提交和模块摘要。以下只覆盖该开发提交。

| 对象 | 核对结果 |
| --- | --- |
| 模块 | Go 1.27.5、`v0.1.1-0.20261231013222-c1d44ae5158d`、无替换。模块 `h1:d+e6+MuDS78UulXwIK1dr7O85N3a5LPgaTyuVqPtr6U=`，`go.mod` 为 `h1:vtLZkoOLGOotxQNoX4FlO3Kw/FdJJL0CRnpn2oS8UaM=` |
| 归档 | 1,274 份 Git 文件与源码 tar、模块 ZIP 的路径和内容逐项一致。ZIP 的 SHA-256 为 `e3fdf89cc29a8425e080afa58b512ba771e81e5902916001c8f0249c26e2f100` |
| 变化 | [相对上一轮](https://github.com/SisyphusSQ/guanchao-go/compare/69f9ff0b6df6...c1d44ae5158d) 变动 99 份，含新增 20 份。按类型为 Go 54、Markdown 43 及两份模块文件。变化文件中的 3 处凭据提示和 2 处带参数的地址提示分别为示例变量、测试占位和回环地址，未新增个人路径提示 |
| 依赖 | 模块图有 5 个直接、14 个间接依赖。含测试的编译清单用到 11 个模块。28 份许可和专利声明中，原 22 份摘要未变。新增 [x/net、x/crypto 与 x/term](file-dependencies.md#国家主要数据表) 各两份，仅 x/net 纳入编译 |
| 编译范围 | 关闭 CGO，Darwin/arm64 与 Linux/arm64 各含标准包 240、外部包 67，Linux/amd64 为 241、68。两种 [Linux 原生独立安装](ci.md#native-development)均通过，未向数据源发起请求 |

另在 Darwin/arm64 新建空工程，从已按完整提交校验的本地模块缓存安装，用下载包的 197 份 Go 示例文件逐件与 Git 对照。禁用外网、保留回环、关闭 CGO，执行 169 个[命令](examples.md)。168 个按默认参数正常退出，`tdx` 传入证券标识后因 `s23` 待准入而退出，退出码 1，未尝试打开文件。工作目录没有残留文件。纯测试目录 `providercontract`、`quota`、`reliability` 另行通过。示例的离线运行不证明有权取得在线数据。

在 Darwin/arm64 使用 Go 1.27.5 和 govulncheck v1.8.0，按三个目标分别执行 `govulncheck -test -show verbose ./...`。扫描时 [Go 漏洞库](https://vuln.go.dev/)时间为 2026-12-16 21:59:06 UTC。每个目标均含 436 个根包，未发现调用路径命中，仍有相同的 2 条包级与 7 条模块级提示，详见[分词依赖复核](#nsdp-dependency)。其中两条包级提示指向 HTML 渲染和文档树解析。当前实现仅分词。若引入解析树或渲染，或最低 Go 版本变动，需重查可达性与可用修复版本。该结果不覆盖更新的公告、其他构建条件或最终发行物。

### <a id="inventory-69f9ff0b"></a>较早开发提交 69f9ff0b6df6

2026-12-31 上海时间 08:03 至 08:04，从 Git 独立下载 [69f9ff0b6df6](https://github.com/SisyphusSQ/guanchao-go/tree/69f9ff0b6df628fa6f7e516958b57510c295dbcc)。树为 `6977f2d06123a7708b7fbe616b223f397d5314b6`。这是开发证据，未选定发行候选。

| 检查对象 | 本次结果 |
| --- | --- |
| 模块 | Go 1.27.5、`v0.1.1-0.20261231000259-69f9ff0b6df6`、无替换。模块 `h1:yW6KUmdBwDzRnSXOfyBVSVdU3C+7duiUcgjPS4jI+is=`，`go.mod` 为 `h1:+cV/G3g7SVLckxtBIf05RZX1eSUHJLLxCsYW1vIwpko=` |
| 归档 | Git 跟踪的 1,254 份文件在 tar 和模块 ZIP 中逐项相符。此次 ZIP 的 SHA-256 为 `9a4da230534900cb4400c9b5cafa73d0a07ef88abb3c3d00d76d9992050a83bb` |
| 差异 | [相对 b0fa57aa4e04](https://github.com/SisyphusSQ/guanchao-go/compare/b0fa57aa4e04...69f9ff0b6df6)变动 386 份，其中新增 119 份。共 272 份 Go 文件、106 份 Markdown、7 份 CSV 及 1 份脚本。相对[上一轮](#inventory-e8227f65)新增一份交易日判断及两份回归测试，全树凭据、地址和本地路径的检索位置与上轮一致 |
| 依赖 | 4 个直接和 12 个间接模块，含测试的编译清单仍使用其中 10 个。`go.mod`、`go.sum` 及 22 份许可与专利声明摘要未变。关闭 CGO 时 Darwin/arm64、Linux/arm64 和 Linux/amd64 的包数与上一轮一致 |
| 漏洞检查 | Darwin/arm64、Go 1.27.5、CGO 关闭，以 `govulncheck v1.8.0` 执行 `-test -show verbose ./...`，使用 [Go 漏洞库](https://vuln.go.dev/) 2026-12-16 21:59:06 UTC 快照，未报告命中。其他目标和此后公告未据此判定 |

同一提交的[两种原生安装](ci.md#native-development)与[独立消费](m2-verification.md#batch-recovery)单列。源文件核对不授予数据使用和分发权。

## <a id="inventory-e8227f65"></a>较早开发提交 e8227f659686

2026-12-31（上海）核对 [e8227f659686](https://github.com/SisyphusSQ/guanchao-go/tree/e8227f659686f98228c33cba7e0085b3bca01d74)，树 `4909d790921904cc1042a83dffdb43a1efdca701`。本次只覆盖该开发提交。选定发行候选后仍须核对后续变更和实际归档。

| 对象 | 结果 |
| --- | --- |
| 归档 | Git 跟踪文件、`git archive --format=tar` 和下载的模块 ZIP 各 1,251 项。去除模块前缀后路径及内容逐项相符，均为 UTF-8 文本。此次 ZIP 的 SHA-256 为 `2ffc1ba9d79f9fdca30d5ae3d454ca3cec1285b4fbe67af87be0444ce84997e6` |
| 模块 | Go 1.27.5 按完整提交解析为 `v0.1.1-0.20261230230226-e8227f659686`，无替换。模块 `h1:JvNZcsPN3e1q3xQqOsjbSsRPxH4loUZmzXgQ+Ao50KE=`，`go.mod` 为 `h1:+cV/G3g7SVLckxtBIf05RZX1eSUHJLLxCsYW1vIwpko=` |
| 依赖与许可 | 与[上次记录](#inventory-b0fa57aa)相比，`go.mod`、`go.sum` 及 16 个依赖的 22 份许可与专利声明摘要均未变。4 个直接、12 个间接模块中，10 个进入含测试的编译清单。关闭 CGO 后 Darwin/arm64、Linux/arm64 分别为 240 个标准包、65 个外部包，Linux/amd64 为 241 和 66。这是本机列出的清单，[两种 Linux 原生执行](ci.md#native-development)另记实际提交 |
| 新增与修改 | [变动 358 份](https://github.com/SisyphusSQ/guanchao-go/compare/b0fa57aa4e04...e8227f659686)，其中 116 份新增。包括 248 份 Go 文件、102 份 Markdown、7 份产品与证据清单和 1 份独立安装脚本。未见随包增加的受限原件 |
| 复核线索 | 全树凭据、请求参数、本地路径特征分别有 112、24、3 处。新增凭据特征分布在示例 11 处、测试 11 处和库代码 1 处，核对为环境变量、合成值及分钟历史的调用方令牌传递。新增请求参数特征 1 处来自恒生客户端的合成测试。未发现可用凭据或签名地址。检索结果不授予实际数据的使用或再发布权 |
| 依赖风险 | Darwin/arm64、Go 1.27.5、关闭 CGO，以 `govulncheck v1.8.0` 执行 `-test -show verbose ./...`。在 [Go 漏洞库](https://vuln.go.dev/) 2026-12-16 21:59:06 UTC 快照内未报告命中，后续公告及其他目标需另查 |

## <a id="inventory-b0fa57aa"></a>较早开发提交 b0fa57aa4e04

2026-12-31（上海），审查 [b0fa57aa4e04](https://github.com/SisyphusSQ/guanchao-go/tree/b0fa57aa4e04da613b8c4a9ab934003d08f4f011) 的源码树 `734a6206b7f6140ab74674fdb22787c599dc5a70`。这是开发期抽取的固定提交。后续变更和实际候选需要单独核对。

| 对象 | 核对结果 |
| --- | --- |
| Git 与模块 | `git archive --format=tar`、Git 跟踪文件和远端 Go 模块 ZIP 各 1,135 项。去除模块前缀后逐项核对路径及文件内容，三者一致。文件均为 UTF-8 文本，无符号链接、子模块或二进制附件 |
| 选版 | Go 1.27.5 从仓库按完整提交解析为 `v0.1.1-0.20261230194436-b0fa57aa4e04`。`Origin.Hash` 对应上列提交，无本地替换 |
| 模块校验 | `h1:0tmFuNkIc16w7Kds2gcGaQ5PqctqdXWaPSonaL29CjY=`，`go.mod` 为 `h1:+cV/G3g7SVLckxtBIf05RZX1eSUHJLLxCsYW1vIwpko=` |
| 文件与许可 | 4 个直接和 12 个间接模块均核对根目录许可，6 个含 `PATENTS`。10 个模块进入含测试的编译清单，另 6 个只在依赖图。WebSocket 许可见[模块图](#模块图编译与工具)，文件与压缩组件的内嵌声明见[依赖与格式说明](file-dependencies.md) |
| 凭据与样本 | 按凭据、参数和本地路径特征分别定位 89、23、3 处。凭据项包括 51 处测试、35 处示例和 3 处库代码。参数项中的 22 处在测试，1 处为组装请求的代码。3 处路径都在文档。逐项核对环境变量读取、内存合成值、拒绝带签名地址的测试、请求拼装和文档引用，未发现有效凭据、可使用的签名地址、个人资料目录或受限原始数据包。检索规则不能代替来源授权审查 |
| 已知问题检查 | 在 Darwin/arm64 关闭 CGO，Go 1.27.5、`govulncheck v1.8.0 -test`，使用 [Go 漏洞库](https://vuln.go.dev/) 2026-12-16 21:59:06 UTC 的快照。未报告命中。结论限本次构建范围及该快照 |

当前 `x/text v0.41.0`，图中 `x/mod v0.38.0`、`x/sync v0.22.0`、`x/tools v0.48.0`。其余模块及具体版本见该提交的 [go.mod](https://github.com/SisyphusSQ/guanchao-go/blob/b0fa57aa4e04da613b8c4a9ab934003d08f4f011/go.mod) 和[依赖说明](file-dependencies.md)。在本机用 Go 1.27.5、关闭 CGO 生成的 `go list -deps -test` 中，Darwin/arm64、Linux/arm64 各有 240 个标准包和 65 个外部包，Linux/amd64 为 241 和 66。实际的 [Linux 双架构独立消费](ci.md#native-development)在两个原生环境另行执行。

## <a id="nsdp-dependency"></a>国家主要数据表的分词依赖

2026-12-31 在 [c020306e1b07](https://github.com/SisyphusSQ/guanchao-go/tree/c020306e1b07a17976fcbaa4832121667be0d2e1) 之后的开发工作树核对了[新增模块](file-dependencies.md#国家主要数据表)。`x/net v0.58.0`、`x/crypto v0.55.0`、`x/term v0.45.0` 的根许可 SHA-256 均为 `911f8f5782931320f5b8d1160a76365b83aea6447ee6c04fa6d5591467db9dad`。有界读取使用 `html.Tokenizer`，没有调用 `html.Parse` 或 `html.Render`。

本次仅对 `./nbs/nsdp` 做含测试的源码检查。Darwin/arm64、Go 1.27.5、CGO 关闭，使用 v1.8.0 执行 `govulncheck -test -show verbose ./nbs/nsdp`，官方库时间 2026-12-16 21:59:06 UTC。未发现命中实际调用的公告，仍有以下提示。

- [GO-2026-6866](https://pkg.go.dev/vuln/GO-2026-6866) 和 [GO-2026-6860](https://pkg.go.dev/vuln/GO-2026-6860) 命中所引入的包，涉及渲染和文本节点合并。工具列出的修复版 v0.62.0 要求 Go 1.26。本模块保留 Go 1.25.0 下限。若改用构树或渲染接口，先复核依赖与工具链。
- 模块级另有 GO-2026-7052、7051、6617、6612、6611、6610、6603 七条提示。此处未检查其他目标、之后发布的公告或最终分发物。下一次候选仍须按实际模块图与调用范围重审。

## 下一次候选如何复核

在候选验证阶段使用已检出的目标提交，本地执行 [清点脚本](../scripts/audit-public.sh)。不创建远端任务，不调用金融接口。依赖须已在本机可读。无参数时只清点 HEAD，传入上次审查的提交可以同时查看文件变化。

```sh
./scripts/audit-public.sh a6df885a7f8e18a59ba0973ace12e614cdc7dcce
GOOS=linux GOARCH=amd64 ./scripts/audit-public.sh
```

1. 将候选 SHA、树 ID、工具链和分发形式记入新记录。从上次 SHA 对照变更，包含本页与脚本本身。脚本只提示路径并汇总模块及包数，正常退出不能代替材料审查。
2. 在本机查看 `go.mod`、`go.sum`、`go list -mod=readonly -m -json all`、`go mod graph` 和各目标的 `go list -mod=readonly -deps -test ./...`。对直接、间接、替换、嵌入、生成或复制的内容，逐项记模块与版本、原件出处、实际分发范围、许可位置、保留声明和阻塞项。避免粘贴含本机路径的完整输出。
3. 复查所有增改文件，特别是代码片段、样例、压缩包成员、截图、文件元数据、请求地址和日志。核对新增数据来源的客户端许可、用户访问权和样本再分发权。对照 [来源审查](sources/access.md)、[准入清单](sources/admission.md) 及 [任务表](capabilities/tasks.csv) 的同版本证据。只将脱敏摘要和经核实的公开材料纳入仓库。
4. 对实际候选包核对文件清单和内容、校验值及来源提交，记录与 Git 树的差异。另发二进制时按构建目标复查链接组件和随附许可。若代码、材料或访问条件变化，重新审查受影响范围，再进入候选验收。正式发行与发布后回读另行记录。

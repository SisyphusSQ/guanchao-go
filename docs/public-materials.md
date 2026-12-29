# 公开材料审查记录

2026-12-29 · `TOO-912` · [审查提交 c3c6335d1149a31ccb1e05bf6e51cd74fe73c47e](https://github.com/SisyphusSQ/guanchao-go/tree/c3c6335d1149a31ccb1e05bf6e51cd74fe73c47e)

**该提交的源码材料未发现需要下架的样本、明文凭据或缺失的第三方声明。** 结论限于下述源码树及本地构建抽查。尚无正式标签、Release 附件或发行模块包可验。最终候选、其后变更和实际分发物必须分别核对。本页记录工程审查结果，不能授予数据使用权或代替发行决定。

## 源码与构建清单

Git 树为 `a835d49ab717989d95b5f7dda02acb8c7c848bdc`。本地 `git archive --format=tar` 的 35 个普通文件与提交中的文件路径和内容逐一相同，共 241,821 字节。全部是 UTF-8 文本，无子模块、符号链接、生成代码标记、嵌入指令、供应商源码目录、截图、压缩数据包、二进制或已提交日志。Git 归档与 [Go 模块 ZIP](https://go.dev/ref/mod#zip-files) 的生成规则不同，实际模块包待核。

| 范围 | 数量 | 来源与处理 |
| --- | ---: | --- |
| [LICENSE](../LICENSE)、[.gitignore](../.gitignore)、[go.mod](../go.mod) | 3 | 建项许可、外来模板及项目模块声明。模板出处与许可见下表。 |
| 根包、[model](../model)、[admission](../admission) 的非测试 Go 文件 | 10 | 项目实现的证券标识、时间、数值与准入规则。核对提交差异、导入和文件头，未识别出外来 SDK 片段或供应商生成客户端。 |
| [消费示例](../examples/consumer/main.go) | 1 | 只构造证券身份并做 JSON 往返。代码字符串用于验证前导零，无账户或行情返回值。 |
| 根目录、model、admission 及 [矩阵目录](../docs/capabilities) 的 Go 测试 | 9 | 测试数据为构造的标识、数值、时点、权限状态和本地临时模块。矩阵与来源表只用于核对元数据。 |
| [README](../README.md)、[证券身份](instrument-id.md)、[交易时间](time.md)、[数值](values.md)、[本地验证](local-verification.md) | 5 | 自编 API 说明和例子。日期、市场代码和人工算例仅说明接口规则，没有关联真实的量价序列。 |
| [能力说明](capabilities/matrix.md)、[参考入口](capabilities/references.csv)、[任务表](capabilities/tasks.csv) | 3 | 原表名称与顺序用于定位，其余为项目任务、出处、处置理由和验收办法。两张 CSV 都是清单，无原始行情。 |
| [来源审查](sources/access.md)、[日线选型](sources/daily.md)、[准入说明](sources/admission.md) | 3 | 公开材料链接、规则摘要和选型条件。证券标识、日期及接口参数是拟核验范围，未附响应、合同或受限正文。 |
| [本地验证脚本](../scripts/verify-local.sh) | 1 | 项目开发脚本。会生成临时消费工程，保留在本机的构建输出和诊断不作为发行附件。 |

## 代码许可与引用

| 对象 | 依据 | 当前处理及后续要求 |
| --- | --- | --- |
| 观潮源码 | 根目录 [Apache-2.0](../LICENSE) 与 [GitHub 许可模板](https://api.github.com/licenses/apache-2.0) 的正文逐字节一致。SHA-256 为 `c71d239df91726fc519c6eb72d318ec65820627232b2f796219e87dcf35d0ab4`。 | 保留根许可。文末为许可使用示例。按 [第 4 条](https://www.apache.org/licenses/LICENSE-2.0) 核对修改标记、适用署名与上游通知。此树未识别需要另附 NOTICE 的分发内容。 |
| Git 忽略模板 | [github/gitignore 的 Go 模板](https://github.com/github/gitignore/blob/c2043973f0fcbdb3da5d68c46f446fe41350480c/Go.gitignore) 与仓库文件的 Git blob 均为 `8dd1ac9d22a96616e911c5157ce4deea22272baa`，[CC0-1.0](https://github.com/github/gitignore/blob/c2043973f0fcbdb3da5d68c46f446fe41350480c/LICENSE)。 | 保留原文件和出处，不计作程序依赖。 |
| a-stock-data v3.11.3 | [许可](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/LICENSE) 和 [原表定位](capabilities/matrix.md#计数与来源)。 | 仅核对入口及来源，保留项目、版本与原行引用。未分发该实现、说明正文、图像或数据样本。其代码许可不证明任何供应商准入。 |
| Longbridge 示例 SDK | [官方代码](https://github.com/longbridge/openapi-go/tree/db61dc6d295f277fe6fef3c9b979ba66fe8075df)、[Apache-2.0](https://github.com/longbridge/openapi-go/blob/db61dc6d295f277fe6fef3c9b979ba66fe8075df/LICENSE-APACHE) 与 [MIT](https://github.com/longbridge/openapi-go/blob/db61dc6d295f277fe6fef3c9b979ba66fe8075df/LICENSE-MIT)。 | 作为接入说明依据，未依赖、复制或随包发布。未来引入代码时按实际使用版本重新核对。 |
| Go 标准库 | [Go 的 BSD 三条款许可](https://go.dev/LICENSE) 与实际工具链的 `$GOROOT/LICENSE`。 | 当前源码模块引用标准库，未打包工具链或标准库源文件。若另发编译产物，随附实际构建工具链的版权、条件和免责声明，并复核所含其他组件的许可。 |
| 时区资料 | [model/date.go](../model/date.go) 导入 [time/tzdata](https://pkg.go.dev/time/tzdata)。工具链的 `lib/time/README` 说明了 [IANA 数据](https://www.iana.org/time-zones) 出处，[许可](https://data.iana.org/time-zones/tzdb/LICENSE) 区分数据与少数另有 BSD 条款的文件。 | 只引用标准库。两版本地示例二进制均可见内嵌时区数据，仓库中没有单独分发的时区包。打包时应按实际使用的工具链核对。 |

## 依赖与产物证据

`go.mod` 仅声明当前模块和 Go 1.23.0，无 require、replace、exclude、go.sum 或其他模块。关闭 CGO 和模块下载后，`go list -m all` 只列本模块，`go mod graph` 仅有模块到 Go 版本及其到工具链要求的两条边。**外部直接依赖 0，间接依赖 0**，测试包也未引入外部模块。计划中的文件解析依赖未计入。

| 离线工具链 | Darwin/arm64 标准库包数 | Linux/amd64 标准库包数 |
| --- | ---: | ---: |
| Go 1.23.6 | 68，含测试 100 | 69，含测试 101 |
| Go 1.27.2 | 83，含测试 134 | 85，含测试 136 |

包数取自各目标的 `go list -deps` 与 `go list -deps -test`，按标准库导入路径去重。Linux 只做依赖解析。另从该提交的 Git 归档用两版 Go 在 Darwin/arm64 各构建一次消费示例，指定 `-mod=readonly -trimpath -buildvcs=false`。用 `go version -m` 查得只有本模块，用 `go tool nm` 确认时区组件。制品中未匹配到工作树绝对路径或整份 CSV、Markdown 字节串。两个临时二进制都已清理，未对外分发。

## 样本、访问说明与待处理项

- **凭据与地址。** 对 35 个文件检查私钥起始标记、常见令牌格式、认证值、URL 用户信息及常见凭据赋值，结合人工复查示例、文档参数和日志调用。未发现可用凭据或带认证参数的链接。URL 只出现在许可文件、忽略模板、能力说明、任务表、来源审查和选型说明，两个 HTTP 地址均在许可正文。复查了公开文档的检索参数和较长的文件路径。未发现嵌入图片或编码附件。字符串检查无法证明所有任意格式的秘密都不存在。
- **日志。** [消费测试](../consumer_test.go) 与本地验证脚本会展示本地模块替换路径，故障输出也可能带工作目录。公开前仅摘录版本、目标、计数与结论，去掉个人目录、环境、签名地址及原始输入。不得直接附原始日志。运行时 `Disable` 的原因由调用方提供，只传可公开的脱敏描述。
- **文件与计算。** 按 [s14](https://www.sse.com.cn/home/legal/)、[s15](https://www.szse.cn/application/laws/)、[s19](https://www.stats.gov.cn/wzgl/202302/t20230217_1912857.html) 的官方说明抽核用途。内置清单允许的 3 条文件路径仅限符合条件的沪深原发普通休市资料、深市日历和统计局自行发布的 PMI 文件。6 条计算路径只用获权输入。上述范围均不授权随仓附送真实文件或行情。其余来源未因此获得相同权限。
- **直连限制。** 在 [准入测试](../admission/catalog_test.go) 中逐条关联 108 条参考记录与声明。精确路径共 276 条，9 条有条件准入，151 条待核，116 条暂停，在线准入为零。对照 [历史 K 线接口说明](https://open.longbridge.com/zh-CN/docs/api/list_history_candlesticks) 及 [日线选型](sources/daily.md)，Longbridge 仍缺适用账号、量额依据和可核对样本，通达信文件还须证实外部读档权。阻塞范围包括真实日线取数、文件核对及相应的对外支持声明。不得据选型结果发布原始响应。
- **未决分发物。** 本次未审查尚不存在的最终模块 ZIP、二进制附件、正式版本说明或后续新增样本。涉及新依赖、真实数据、附件或截取第三方文字时，先补齐实际版本、出处、再分发依据和必要声明。若权限未明，排除该材料并重新核对受影响的交付物。若疑似泄露，停止分发该范围，按凭据所有人的流程处置，只保留脱敏定位。

## 公开行情材料复核补记

在提交 `590afda` 上单独检查[复权](adjustments.md#公开收盘价对照)、[历史回放](historical-replay.md)和[龙虎榜](flow-seats.md)的报道引用。这一补记不改变上方历史清单的基准。根据《证券时报》2025 年 4 月 26 日《版权声明》第二项，复核后移除两份收盘统计的原文链接。按刊名、出版时间、标的和栏目定位，只记录独立核算所需的事实、公式与边界。龙虎榜单项核对同样没有附报道原文或原始表格。以上材料均不作为随包行情、内置采集或分发依据。

## 下一次候选如何复核

在候选验证阶段使用已检出的目标提交，本地执行 [清点脚本](../scripts/audit-public.sh)。不创建远端任务，不调用金融接口。依赖须已在本机可读。无参数时只清点 HEAD，传入上次审查的提交可以同时查看文件变化。

```sh
./scripts/audit-public.sh c3c6335d1149a31ccb1e05bf6e51cd74fe73c47e
GOOS=linux GOARCH=amd64 ./scripts/audit-public.sh
```

1. 将候选 SHA、树 ID、工具链和分发形式记入新记录。从上次 SHA 对照变更，包含本页与脚本本身。脚本只提示路径并汇总模块及包数，正常退出不能代替材料审查。
2. 在本机查看 `go.mod`、`go.sum`、`go list -mod=readonly -m -json all`、`go mod graph` 和各目标的 `go list -mod=readonly -deps -test ./...`。对直接、间接、替换、嵌入、生成或复制的内容，逐项记模块与版本、原件出处、实际分发范围、许可位置、保留声明和阻塞项。避免粘贴含本机路径的完整输出。
3. 复查所有增改文件，特别是代码片段、样例、压缩包成员、截图、文件元数据、请求地址和日志。核对新增数据来源的客户端许可、用户访问权和样本再分发权。对照 [来源审查](sources/access.md)、[准入清单](sources/admission.md) 及 [任务表](capabilities/tasks.csv) 的同版本证据。只将脱敏摘要和经核实的公开材料纳入仓库。
4. 对实际候选包核对文件清单和内容、校验值及来源提交，记录与 Git 树的差异。另发二进制时按构建目标复查链接组件和随附许可。若代码、材料或访问条件变化，重新审查受影响范围，再进入候选验收。正式发行与发布后回读另行记录。

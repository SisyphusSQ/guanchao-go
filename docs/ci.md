# 持续集成

[开发回归](../.github/workflows/ci.yml)随面向 `main` 的 PR 运行。它验证 GitHub 为本次 PR 和目标分支生成的合并提交。日志分列 PR 提交和实际检出的提交，合入后不为同一变更再触发一次 push 验证。提交或发行收尾引用已有记录。

## 离线回归

| 原生 Linux 运行器 | `pure`，CGO 关闭 | `race`，CGO 开启 |
| --- | --- | --- |
| amd64 · `ubuntu-24.04` | Go 1.25.0、1.27.5 | Go 1.27.5 |
| arm64 · `ubuntu-24.04-arm` | Go 1.25.0、1.27.5 | 未安排 |

1. 使用 [GitHub 标准运行器](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)。工作流只授予仓库内容读取权限，不持久保存检出凭据，不引用业务密钥。检出和安装 Go 的官方操作均固定到完整提交，关闭模块缓存跨任务恢复。
2. 在可联网阶段核对主机架构和 Go 版本，执行 [`prepare`](../scripts/verify-local.sh) 预取模块依赖。开发回归不访问真实行情、公告或账号。
3. [隔离脚本](../scripts/linux-offline.sh)通过 `sudo -n unshare --net` 新建临时网络命名空间，仅在其中启用回环供 HTTP 契约测试使用。随后用 `setpriv` 恢复普通用户、移除附加组、禁止提权，清空继承环境，仅传入执行路径、用户主目录、构建与模块缓存路径和离线 Go 设置。该脚本仅供获准的临时 Linux 验收机使用，不更改主机接口或路由。
4. 各任务独立执行[本地验证入口](local-verification.md)，单项失败不取消其他组合。`pure` 检查模块、静态分析、构建与测试，包含工作区外的独立 Go 工程，用本地替换指向被测源码。`compile only` 只代表额外目标编译成功。`race` 单独启用 C 工具链运行竞态检测，SDK 自身仍支持关闭 CGO。

2026-12-30（上海），在 [b6e6d09](https://github.com/SisyphusSQ/guanchao-go/tree/b6e6d090da97052c7a20806139f510eacf47200b) 上另行核对 `race` 入口。Darwin 27.0.0/arm64、Go 1.27.2、`CGO_ENABLED=1`，本机沙箱允许回环，51 个包测试通过，69 个包无测试文件。此记录只覆盖本机。Linux 任务按下节逐次核实。

同日，[首轮 Linux 回归](https://github.com/SisyphusSQ/guanchao-go/actions/runs/52768733268)验证 PR 提交 `3558cac` 的合并结果 `0d4929f7df1395bd7f9cd667acd46b226d0a6b6d`。五个任务均通过，每个任务各有 51 个包通过测试。日志记录 x86_64 和 aarch64，网络命名空间中只启用回环。独立工程此时仍引用工作副本。

## 从主线独立安装

需要核对公开仓库的实际消费路径时，在 [主线独立消费](https://github.com/SisyphusSQ/guanchao-go/actions/workflows/native.yml) 手动选择 `main` 运行。[工作流](../.github/workflows/native.yml)只接受主线，分别在 amd64 和 arm64 原生 Linux 主机上使用 Go 1.27.5 和 `CGO_ENABLED=0`。不触发打标或发行。

1. [消费脚本](../scripts/verify-consumer.sh)的 `prepare` 阶段在工作区外创建独立工程和模块缓存。按本次运行的完整 Git SHA 从公开仓库解析模块，核实 `Origin.Hash` 和两项模块摘要。使用解析出的确切版本，复制**下载模块内**的 [customdaily](custom-daily.md) 示例、契约测试、[独立资源回收测试](stability.md#lifecycle)、[自定义推送](../examples/subscription/)和[交易时段](trading-hours.md)示例及测试，整理独立工程的依赖。无需行情账号。
2. `run` 阶段使用同一网络隔离脚本，在回环环境关闭 Go 模块下载。核对模块、版本和摘要，确认所有依赖均无 `replace`。使用受控发布端验证确认、断流和跨日接收，另在下载模块内核对真实 TLS 与 WebSocket 回环。没有使用行情账户。执行外部契约测试、[三轮容量测量](stability.md#capacity)和纯 Go 构建，打印 `go version -m`，在空目录启动消费程序，检查结果和正常退出，确认未生成文件。
3. 合成输入应返回两条自有日线，第三日单列数据缺口。另一日期窗口返回完整空集，分钟请求未支持，取消请求不读取来源。完整说明见[独立日线](custom-daily.md)。手动分步复现见[按提交安装](release.md#从独立工程读取一份开发提交)。

2026-12-30（上海），消费脚本在 Darwin 27.0.0/arm64、Go 1.27.2 上从空模块缓存取得主线 [69e33bb](https://github.com/SisyphusSQ/guanchao-go/tree/69e33bb6077ef465a544277cd91e60f113cf1167)，解析为 `v0.1.1-0.20261230141859-69e33bb6077e`。在禁止外连的本机沙箱中，契约测试和上述查询通过，程序正常退出。另在两个独立副本分别加入本地替换和不一致的模块摘要，均在构建前停止。此记录只覆盖脚本在本机的行为。Linux 独立消费以各架构对应的主线运行记录为准。

### <a id="native-development"></a>主线开发提交的原生执行

[2026-12-31 上海时间的运行记录](https://github.com/SisyphusSQ/guanchao-go/actions/runs/52826507036)使用 [b0fa57aa4e04](https://github.com/SisyphusSQ/guanchao-go/tree/b0fa57aa4e04da613b8c4a9ab934003d08f4f011)，选版及模块校验值见[材料清点](public-materials.md#inventory-b0fa57aa)。Linux/amd64 和 Linux/arm64 的原生任务均使用 Go 1.27.5，关闭 CGO，无本地替换。

- 在两个架构上各运行 12 轮资源回收，12 个工作协程，并发峰值 4。各自发出 49 次回环请求，关闭全部 49 个响应体，停止服务后没有存活连接，请求处理函数均已退出，协程数从 2 回到 2。
- 各有三轮容量记录。另对所下载模块的 `subscription` 包核对 WebSocket 拒绝、取消、重新连接、限流、撤权和缓冲溢出。受控上游只在隔离网络内运行，实际行情订阅、生产凭据及全天连续连接仍须独立取证。

[同日稍后的原生运行](https://github.com/SisyphusSQ/guanchao-go/actions/runs/52856358470)使用 [1a7f8727ed56](https://github.com/SisyphusSQ/guanchao-go/tree/1a7f8727ed56746f4dd965fdd3ff0aac0f88f166)。两种架构均按上述条件独立安装，分别运行新增的[跨时段恢复测试](../examples/tradinghours/recovery_test.go)。在受控的三次会话、五条样本和两次中断中核对午间重订及跨日旧快照。另行运行的 HTTP 回环在各自 12 轮中都关闭了 49/49 个响应体，连接与处理函数归零，协程数均从 2 回到 2。该次运行没有连接真实交易所或行情服务。

[08:03 至 08:04 的原生执行](https://github.com/SisyphusSQ/guanchao-go/actions/runs/52867091335)使用 [69f9ff0b6df6](public-materials.md#inventory-69f9ff0b)。两种架构均从远端独立安装，Go 1.27.5、关闭 CGO，无本地替换。[批量恢复](../examples/reliability/failure_test.go)验证权限恢复后续读，另核对重置连接、短读、超时、拒权、限流、取消及[订阅读取时取消与拒权并存](../examples/subscription/main_test.go)。每种架构的回环负载为 12 轮、12 个工作协程，峰值 4，响应体关闭 49/49，存活连接和处理函数归零，协程数从 2 回到 2。实际供应商访问需另验。

[09:38 至 09:39 的运行](https://github.com/SisyphusSQ/guanchao-go/actions/runs/52880095831)核实新增 HTML 分词依赖后的 [c1d44ae5158d](public-materials.md#inventory-c1d44ae5)。Go 1.27.5 分别在 Linux/arm64 与 Linux/amd64 安装、构建和使用无替换模块，两边均核实相同提交和模块摘要。在各自的 12 轮受控请求中，并发峰值 4、关闭响应体 49/49、剩余连接和处理函数均为零，协程数从 2 回到 2。该运行没有使用真实行情凭据。

[11:24 至 11:25 的运行](https://github.com/SisyphusSQ/guanchao-go/actions/runs/52893530468)使用 [dfd5c422ea10](public-materials.md#inventory-dfd5c422)。Linux/amd64 和 Linux/arm64 均用 Go 1.27.5、关闭 CGO、无本地替换，模块选版与摘要一致。各自 12 轮回环请求的并发峰值为 4，响应体关闭 49/49，剩余连接和处理函数均为零，协程数从 2 回到 2。没有访问业务数据源。

## 核对结果与失败

在 [PR 回归记录](https://github.com/SisyphusSQ/guanchao-go/actions/workflows/ci.yml)按 PR 和提交号定位回归。在 [主线运行记录](https://github.com/SisyphusSQ/guanchao-go/actions/workflows/native.yml)查阅未使用本地替换的消费结果。逐项保存运行链接、时间、内核、架构、Go、CGO、模块选版、验证范围和结果。未触发、排队、跳过、取消或超时须单列。没有成功日志的组合保持未验证。

- 工具链、模块下载或校验失败时，核对版本和代理可用性，保留原校验要求。若运行器不可用，等待同架构的原生环境恢复。
- 网络隔离步骤失败时，核对日志中的架构、命名空间权限、回环接口和降权工具。无法隔离时停止该任务，不能改在连通上游的环境继续。
- 若完整提交来源不明、选版或摘要不一致、发现本地替换，停止消费并核实上游 Git 和模块缓存。不得取消校验或改用工作副本。
- 业务测试、外部消费者或竞态检查失败时，按包名、用例、错误或读写调用栈复现。修复后在开发阶段验证受影响范围。

两类任务均只使用受控业务输入。个人服务器持续运行、真实凭据和在线数据质量仍需另行验收。

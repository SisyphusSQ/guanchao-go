# 版本、兼容与独立消费

两个主版本都要求 Go 1.25.0 或更高版本，支持 `CGO_ENABLED=0`。稳定版使用[原模块路径](#安装正式版本)，主线使用独立的 `/v2` 模块。

## M2 开发分支

[v2.0.0-beta.1](https://github.com/SisyphusSQ/guanchao-go/releases/tag/v2.0.0-beta.1) 供开发接入。按[迁移说明](migration.md)更新导入路径和已移除的调用。该版本未进入稳定候选，公开 API 仍可能调整。

```sh
GOWORK=off CGO_ENABLED=0 go get github.com/SisyphusSQ/guanchao-go/v2@v2.0.0-beta.1
```

后续 Beta、候选版 `v2.0.0-rc.N` 和稳定版 `v2.0.0` 均需分别授权。已发布标签保持不动。

### <a id="m2-handoff"></a>M2 开发交接 · TOO-1042

**2026-12-31，开发版，尚未进入候选。** 本轮代码对照为 [`69dcbcbc62b9`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61)，见[材料清点](public-materials.md#inventory-69dcbcbc)。开发验收覆盖功能实现、定向测试、交叉审查和合并。真实环境按取数时的版本和时点分别判定。

[主流市场入口](../README.md#选择数据路径)覆盖沪深北 A 股、沪深场内 ETF、境内主要指数、港美股票、部分美股指数及晨报所需金融发布。逐产品核对[使用条件](sources/m2-access.csv)和[个人服务器权限](sources/m2-server.md)。匿名历史或延迟产品不能代替持权实时行情。

| 核对项 | 证据与边界 |
| --- | --- |
| 公开 API 与回退 | [六组移除及迁移](migration.md#逐项迁移)、[声明与行为差异](api-changes.md)从 `v0.1.0` 查起。[独立工程升级及回退](api-changes.md#独立消费工程的观察结果)使用 `c1d44ae5158d`。退回时同步还原调用代码、依赖、配置和兼容缓存，见[回退步骤](#兼容性升级和回退)。 |
| 受控验证 | [公开材料、模块摘要与六个示例](public-materials.md#inventory-dfd5c422)和 [Linux 双架构独立安装](ci.md#native-development)对应 `dfd5c422ea10`。原生安装无本地替换，回环测试未访问业务源。[PR 离线回归](ci.md#离线回归)按各自的预合并提交记录。 |
| 后续功能 | [相对 `dfd5c422ea10` 的增量](https://github.com/SisyphusSQ/guanchao-go/compare/dfd5c422ea10...69dcbcbc62b9)中，[港美自选](sources/overseas.md#tickflow)要求调用方确认身份、场所及币种。[沪深北按日方向](market-breadth.md#moneytree)使用同一份文件的涨跌参考价，不能当作原始昨收。[自选用例](../tickflow/overseas_history_test.go)和[按日用例](../moneytree/daily_reference_test.go)均为受控输入，两个新入口尚无真实消费记录。 |
| 真实取数 | [三地目录](m2-verification.md#实际观察)在 `1c63f66208bd` 上遇到 TickFlow 传输失败、MoneyTree 部分成功。后用 `f8d2aa9e6a9e` 取得 TickFlow 目录。[沪深 ETF 目录](fund-reference.md#tickflow)使用 `44a9d6ee739b`，[腾讯与苹果收盘价](sources/overseas.md#tickflow)使用 `2356ccde104e`。其余按[消费记录](capabilities/m2-receipts.csv)逐项查证，不能合并为同版通过。 |

**TOO-1044 承接真实环境未验项。** 按[能力矩阵](capabilities/m2-coverage.md)和[工作台记录](workbench.md)，核心实时行情、公告和财报仍缺持续消费证据，[完整交易日及跨日恢复](capabilities/m2-scenes.csv)待验。本轮于上海时间 11:38 停止新增取数。后续须另行安排，按[产品恢复条件](sources/m2-recovery.md)核权，不回填早先时点。

**TOO-1043 负责稳定版发行。** 本次授权仅覆盖 Beta。待同一提交满足[候选条件](#判断能否进入候选)，再安排候选与正式发行，按[维护手册](maintenance.md#正式发行后的只读核对)回读各版本。

## 安装正式版本

[v1.0.0](https://github.com/SisyphusSQ/guanchao-go/releases/tag/v1.0.0) 与 `v0.1.0` 对应同一提交，维护分支为 [release/v1](https://github.com/SisyphusSQ/guanchao-go/tree/release/v1)。2026-12-31 用空缓存从 Go 官方代理取得 v1.0.0，共 628 份文件与 Git 一致。独立工程在 Darwin/arm64 上以 Go 1.27.2 关闭 CGO 构建，选中 `v1.0.0`，无本地替换。模块摘要为 `h1:ID80S0IbnTF3DhsEft88b/CO6vwGW22Hsht9v6RC1es=`。

```sh
GOWORK=off CGO_ENABLED=0 go get github.com/SisyphusSQ/guanchao-go@v1.0.0
```

### 历史版本

2026-12-30 发布的 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/releases/tag/v0.1.0) 对应 [7a1dfebe0389](https://github.com/SisyphusSQ/guanchao-go/commit/7a1dfebe0389d1f6e607c4869a4620f4dc11cbd8)。在自己的 Go 模块中执行

```sh
GOWORK=off CGO_ENABLED=0 go get github.com/SisyphusSQ/guanchao-go@v0.1.0
```

发行后用空模块缓存从 `proxy.golang.org` 解析正式标签，返回的提交与标签解引用结果相同。下载模块的 628 个文件与该提交逐件一致。独立工程在 Darwin/arm64 使用 Go 1.27.5、关闭 CGO 构建，构建信息记录的依赖为 `v0.1.0`，无本地替换。模块摘要为 `h1:xJDO1i1eqf4/whvIsCkDnudv+/H4lJr+++3D8YqXPYA=`。详见[能力范围](acceptance.md)、[变更记录](../CHANGELOG.md)和[回读方法](maintenance.md#正式发行后的只读核对)。

## 判断能否进入候选

M2 的稳定候选要以同一提交核对全部 P0 和 P1。在线能力分别检查多标的、多日期、异常与实际业务边界，核心实时行情、公告和财报还须提供本人服务器连续消费与质量对照。文件与计算另以获权原件或独立复算验收。显式列出未跑、失败、旧证据复用的差异依据和恢复条件。任一必需项缺证，保留开发状态。候选标签和正式发行均需单独授权。

| 检查对象 | 应当保留的证据 | 停止条件 |
| --- | --- | --- |
| 范围 | [能力表](capabilities/matrix.md)中的路径、版本、输入范围、字段单位、预期、实测与失败，对照[准入清单](sources/admission.md) | 承诺的后台使用、真实产品、所需原件或独立复算缺乏证据。缺账号、费用条件不明或等待真实时段时单独列明。其他市场、合成输入或仅能编译均不能补足 |
| 内容 | 完整提交号、树对象、模块路径、Go 版本、源码清单及摘要、[许可和材料审查](public-materials.md) | 与综合验收的源码不符，缺文件、夹带本机配置、未审查材料或替换依赖 |
| 接口 | 下列包清单、API 差异、受影响的历史调用、[字段与错误](results.md)、[示例](examples.md)和[变更说明](../CHANGELOG.md) | 未解释的不兼容、含义变化、文档所列入口无法调用 |
| 消费 | 空缓存解析出的版本、来源与摘要，独立模块的 `go.mod`、构建信息和使用结果 | 使用私有目录、工作区、本地替换或解析到另一份源码 |
| 发行 | 明确的发行授权、已确认版本和提交、与之相符的发布说明 | 缺授权或任何一项不一致。继续保留未发行状态 |

以一份干净提交作为核对对象。后续有改动时，列出相对已验提交的差异。代码、依赖、数据规格或承诺范围变化应在开发阶段重做受影响的验收。单纯补录证据也要核对新提交的文件清单和发布说明。提交与发布收尾复用既有测试记录。

### 分笔接口的选择与迁移

- 在旧模块内，从 [`c4fb451`](https://github.com/SisyphusSQ/guanchao-go/tree/c4fb4514312a02f95eddedea51c704e0c6536037) 等开发提交升级，已有 `stock.QueryBook`、`stock.QueryTrades`、`tradecsv.Read` 和严格对账调用保持原路径。不要把成交笔数改填到源序号。无需为明细功能迁移既有行情记录。
- 需要按源字段时，显式选择 [`tradecsv.ReadDetails` 或 `stock.QueryTradeDetails`](stock-intraday.md#按源返回分笔)。自备数据按 `NewTradeDetailSource` 注册，内置历史教材通过 `ddbsample.NewClient` 注册。分开保存版本、端点、粒度和单位。不能跨端点复用续点或将未知改记为零。
- 对本次读取检查错误和 `Result.Completeness`。另看 `Missing`、`CoverageVerified` 与 `SummaryChecked`。只有源序列与可比的汇总都已独立核实，才将结果用于要求这些证据的分析。确认市场覆盖和同窗量额时仍采用[严格模式](stock-intraday.md#核对同一时间窗)。

## 从独立工程读取一份开发提交

若要读取实际股票目录，按[已核开发提交的完整命令](m2-verification.md)执行。下面演示如何对其他提交使用合成日线。

准备已迁移到 `/v2` 的完整 `REV` 提交号和所需的 Go 工具链。使用有权访问的公开仓库及正常的依赖校验设置。以下步骤会在本机新建临时目录、从远端解析指定提交、下载依赖，并运行只用合成输入的示例。不要在 SDK 源码目录中改写模块声明。

```sh
set -eu
: "${REV:?请先指定已核对的完整提交号}"
module=github.com/SisyphusSQ/guanchao-go/v2
work=$(mktemp -d)
mkdir "$work/consumer"
cd "$work/consumer"
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOFLAGS=''
export GOPATH="$work/path" GOMODCACHE="$work/modules" GOCACHE="$work/build"
go version
go mod init example.org/market-client
go mod edit -go=1.25.0
go mod download -json "$module@$REV" > resolution.json
```

先核对 [`go mod download`](https://go.dev/ref/mod#go-mod-download) 的成功结果。`Path` 须完全一致，`Version` 是本次解析到的真实版本，`Sum`、`GoModSum` 分别对应模块与其模块声明。直读 Git 时比对 `Origin.Hash` 与完整提交号。经代理没有来源字段时，另以该提交导出的 [Go 模块 ZIP](https://go.dev/ref/mod#zip-files) 核对文件清单与模块摘要，不能只比较短号。未能确认来源时停在此处。

继续在上一个目录执行。复制示例目录中的全部 Go 文件，入口与适配器实现在不同文件中。`VERSION` 填入实际解析出的版本，避免按分支尖端或 `latest` 取回其他提交。

```sh
: "${VERSION:?请从已核对的 resolution.json 取实际版本}"
go mod edit -require="$module@$VERSION"
go mod download "$module"
src=$(go list -mod=readonly -m -f '{{.Dir}}' "$module")
cp "$src"/examples/customdaily/*.go .
go mod tidy
go mod download all
go list -mod=readonly -m all > build-list.txt
export GOPROXY=off GONOPROXY=none
go mod verify
go list -mod=readonly -m -json "$module"
replaced=$(go list -mod=readonly -m -f '{{if .Replace}}{{.Path}} replaced{{end}}' all)
test -z "$replaced"
go build -trimpath -buildvcs=false -mod=readonly -o client .
go version -m ./client
mkdir empty
(cd empty && ../client)
```

核对消费工程没有 `replace`，各依赖未被替换，选择的模块路径、版本和摘要与下载结果相同。示例给出两天自有日线和第三天的缺口，另有完整空集、未支持的分钟请求与取消。对照[日线示例](custom-daily.md)。检查空目录没有新增文件。以上为开发期消费验证，首次准备依赖可能需要网络。`go.work`、本地替换或直接运行源码的结果只能用于相应的开发场景。

如需断网消费，在联网准备期间先复制本次实际使用的所有示例和调用代码，再做 `tidy`、完整依赖下载与模块列表解析。只预取根包可能缺少依赖测试用的校验资料。Go 校验数据库和模块代理各有用途，`GOPROXY=off` 不等于系统网络隔离。准备完成后在独立运行环境限制外网。访问数据源的示例按相应权限另行执行。

### 开发提交的复核记录

M2 开发提交 `69f9ff0b6df6` 的[归档、校验与依赖](public-materials.md#inventory-69f9ff0b)、[双架构原生安装](ci.md#native-development)和[匿名行情限制与公开示例](m2-verification.md#batch-recovery)使用同一模块。另列的九组 HTTP 中断与恢复对照使用 `f4e4096df5f9`。发行前仍须对实际候选核对完整验收范围。下列旧提交不代表 M2 的模块清单或兼容性。

2026-12-30，在空模块缓存中用 Go 1.25.0 直接从 Git 解析 [794a9f9](https://github.com/SisyphusSQ/guanchao-go/tree/794a9f90c05131567192165e51a9b00ecfc8ef4f)。版本为 `v0.0.0-20261230071906-794a9f90c051`，`Sum` 为 `h1:BbRzEjUF3C9EB4f4nBYzubNpEe3JiFZUFgA+RopzPJg=`，`GoModSum` 为 `h1:arwxAOnRe1FCbi7zo4lEw8pJUH9UsIYINwUUZ+6RnsE=`。完整来源提交、文件清单、Go 校验数据库与消费工程构建信息一致。无 `replace`。独立工程复核了 73 个示例目录、37 个既有外部案例及六个实样场景。范围及未核项见[用户直连整合后的独立消费](acceptance.md#用户直连整合后的独立消费)。

此前按 [ad1cada](https://github.com/SisyphusSQ/guanchao-go/tree/ad1cada3f90bb69d5041be7ea09c9bb3c1c8dbd8) 从 Git 直接下载。当时最低 Go 1.23.0、关闭 CGO、全新模块缓存、无本地替换。选中 `v0.0.0-20261230032917-ad1cada3f90b`，Go 模块摘要为 `h1:mkl4TpLDv2iXZLO9lLhXzeYL4xMnKdMv2zPUAoQx6Ic=`。将上述复制路径分别改为 `examples/publicdaily` 和 `examples/publicbars`，在不同目录构建。未确认用途时只提示用法，[验收记录](acceptance.md#免注册路径的独立消费)列明授权后的实际行为及中断情况。

对照 `56ac89b`、`7fbf8c3` 和 `ad1cada`，公开包由 35 增至 37，再增至 38。新增 `moneytree`、`stock/sh1`、`tickflow`。原有包增加匿名传输与研究用途、千元单位、异常日线标记、无表头读取和独立对账等导出声明。`apidiff` 未发现删除或不兼容的声明变化。外部使用者应核对 `Report` 等类型新增字段及 `MarshalJSON` 的影响。建议用具名字段构造，避免无键结构体字面值。`IndependentDaily` 的快照 JSON 省略原始值、长桥规格和通达信布局。原 `Daily` 的结构单独保留。内置研究日线合成新增截止日限制，见[时间边界](stock-bars.md#时间边界)。

以下为此前的开发基线。

用 Go 1.23.0、Darwin/arm64 和空模块缓存，按完整提交从 Git 解析 [ee08dee](https://github.com/SisyphusSQ/guanchao-go/tree/ee08deecea50677e54a783057b2aee8808e9806b)。返回的来源提交一致，版本为 `v0.0.0-20261229135237-ee08deecea50`。从该提交生成的模块 ZIP 和下载结果均为 `h1:Uxrcuh32Pnzrkrf9fkLj/BJGC/T0xroPJW+jl6z0nqc=`。558 个源码文件与 Git 对象逐个相符。

这次只对该未发行模块直接按提交取源码，以本地归档和完整文件摘要核对。第三方依赖来自本机已准备的文件代理，使用提交中的校验值。独立工程没有本地替换，关闭 CGO 和外连后运行示例，两条收盘、第三日缺口、空集、未支持和取消均与上述说明一致。尚未验证正式版本的公共代理传播。

[后续跨领域核对](acceptance.md#独立消费与测试)使用另一份空缓存，从 Git 解析 `dbb7381` 的开发伪版本，核对 562 个文件、示例、独立算例及公开包。网络隔离前请先备好完整依赖图所需的模块元数据。只缓存程序链接到的包，未必足以执行 `go list -m all`。

## 保存和比较公开 API

[比较脚本](../scripts/api-baseline.sh)从已提交的 Go 源码导出所有可导入的公开包，跳过 `main`、仅测试目录与 `internal`。脚本按完整导入路径比较，仅适用于同一模块路径。跨 v1、v2 时请结合[迁移清单](migration.md)和[迁移前的声明差异](api-changes.md)逐包核对。将输出保存在仓库外新目录，导出数据可能含构建路径，不能作为发行附件。已准备好的依赖和 [apidiff](https://pkg.go.dev/golang.org/x/exp/cmd/apidiff) 可在断网时使用。该工具只供维护者审查，不加入 SDK 依赖。

本次开发使用 Go 1.27.2 构建工具。下面的准备命令在独立目录固定已用版本，不修改 SDK 的 `go.mod`。缺少工具依赖时会下载，在已核实的模块环境中执行。

```sh
tools=$(mktemp -d)
(
  set -eu
  cd "$tools"
  export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
  go mod init example.org/api-inspection
  go mod edit -require=golang.org/x/exp@v0.0.0-20251023183803-a4bb9ffd2546 \
    -require=golang.org/x/tools@v0.53.0
  go build -trimpath -mod=mod -o apidiff golang.org/x/exp/cmd/apidiff
  go version -m ./apidiff
)
export PATH="$tools:$PATH"
```

保留工具版本和模块校验值。本次工具还使用 `x/mod v0.43.0`、`x/sync v0.25.0`。比较双方使用相同的工具链和目标平台。在旧版和新版源码根目录分别执行下列第一条和第二条命令，`OLD` 和 `NEW` 为不同且尚未创建的绝对目录。

```sh
./scripts/api-baseline.sh "$OLD"
./scripts/api-baseline.sh "$NEW" "$OLD"
```

检查 `commit`、`tools` 和 `packages`。逐项审查 `removed`、`added` 和共有包的 `changes`。退出成功只说明导出和比较命令完成。首次发行保留首个获准提交的结果，以后对比上一个实际发行版本。若旧版没有脚本，可把新脚本复制到旧版独立工作树的 `scripts/` 目录后使用，保留旧版 Go 文件不变。

开发期在 Darwin/arm64 上对照 [4da20b6](https://github.com/SisyphusSQ/guanchao-go/tree/4da20b614fb589e4d674650be4cb5196c56b5018) 和 [ffe668e](https://github.com/SisyphusSQ/guanchao-go/tree/ffe668ec08fe365bf062ce7cd1865fde6201466f)。两边均为 35 个公开包，包名无增删，工具只报告新增 `model.Publication.SameEvidence`。分页截断、回购累计和收市边界修正会影响已有调用的结果，见[变更记录](../CHANGELOG.md)。该比较不覆盖更早的开发历史。

本轮使用同一份 `apidiff`，以 Go 1.27.5、Darwin/arm64、`CGO_ENABLED=0` 从三个 Git 提交分别导出声明。对照 [794a9f9](https://github.com/SisyphusSQ/guanchao-go/tree/794a9f90c05131567192165e51a9b00ecfc8ef4f) 的 41 个公开包，未发现包移除或工具报告的签名不兼容。

| 开发基准 | 共有包 | 新包 | 共有包中新增的公开声明 |
| --- | ---: | --- | --- |
| [76e231b](https://github.com/SisyphusSQ/guanchao-go/tree/76e231b2459448be776319d549e86d8df11bacec) | 39 | `ashareminute`、`stock/tradecsv` | 13 项。根包 `QueryWithTotal`，`pcf` 的 8 个交易所与管理人入口、类型和常量，`stock` 的 4 个同窗量额比较声明 |
| [ad1cada](https://github.com/SisyphusSQ/guanchao-go/tree/ad1cada3f90bb69d5041be7ea09c9bb3c1c8dbd8) | 38 | 上述两个包和 `stock/minutecsv` | 16 项。另有 `pcf.RegisterExchangeFile`、`SSESource`、`SZSESource` |

公开声明对照不覆盖最低 Go 版本、准入条件和行为变化。[重复记录与截断检查](stock-intraday.md#翻页和缺口)会把唯一条数不足的响应标为部分结果，调用方须处理 `ErrTruncated`。来源条款和可用性另按[准入清单](sources/admission.md)复核。

## 兼容性、升级和回退

从 [e48bde3](https://github.com/SisyphusSQ/guanchao-go/tree/e48bde3f3f5965b38a6fdd5f6206416e23cc634c) 起，单模块最低 Go 版本从 1.23.0 升至 **1.25.0**。读取 Parquet 所选的[压缩库及系统包](file-dependencies.md#分钟档案)要求 Go 1.25。即使只导入根包也受 `go.mod` 的最低要求约束。先核对 `go version`、`GOTOOLCHAIN` 和消费工程的 `go` 指令，升级后对照依赖变化。固定旧工具链的工程无法使用本次提交。按组织要求使用已修补的受支持工具链，避免用旧的解压库绕开版本要求。

- 按 [Go 模块版本](https://go.dev/doc/modules/version-numbers)编号。`v0` 阶段仍可能调整 API。破坏性变更须列出受影响调用、替代方案和数据迁移办法。保持模块路径大小写，v2 的子包路径以模块名和 `/v2/` 开头。
- 对照[兼容性建议](https://go.dev/blog/module-compatibility)。检查导出类型、方法集、泛型约束、接口、常量和 JSON 表示。调用方使用带字段名的结构体字面量。避免给既有 `Provider` 增加必需方法，扩展能力优先用独立可选接口。废弃接口在 Go 文档独立段落中以 `Deprecated:` 指向替代用法，同时更新示例、迁移说明和预计移除版本。
- 核对行为。新客户端默认无注册来源，不自动登录、取数或换源。拒权时停止，使用 `errors.Is` 检查各层原因。`Partial` 仍须处理可用记录与失败范围，不能作完整空集。比对交易所、币种、量额单位、历史可见时间、复权锚点、零与空值，另核续点和缓存能否沿用。
- 在消费工程的独立分支保留变更前的 `go.mod`、`go.sum` 和配置。选择已核实版本执行 `go get github.com/SisyphusSQ/guanchao-go/v2@"$VERSION"`，审查直接和间接依赖差异及实际选版。在开发阶段构建原有调用并核对相同输入。存在前版时还应在隔离副本回退到已知可用版本，检查依赖选择与持久数据。M2 退回 `v1.0.0` 或 `v0.1.0` 时还须还原原有调用和依赖文件。
- 若已升级的应用必须回退，使用原先保存的依赖锁定、配置及可兼容的数据快照重新构建。不要以旧代码直接读写格式不兼容的缓存。若无已验前版，停用受影响功能，等待经核准的更正。

发行回读、错误版本和数据源故障见[维护手册](maintenance.md)。

# 从 v1.0.0 或 v0.1.0 迁移到 v2 Beta

v1.0.0 与 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/tree/v0.1.0) 指向相同提交。v2 要求 Go 1.25.0 或更高版本。历史对照表中的提交和模块摘要仍对应原来的导入路径。

## 更新导入路径

先保存应用代码、依赖文件和配置。将根包和所有子包统一切换到 `/v2`，包名保持不变。例如

```go
import (
    "github.com/SisyphusSQ/guanchao-go/v2"
    "github.com/SisyphusSQ/guanchao-go/v2/model"
    "github.com/SisyphusSQ/guanchao-go/v2/stock"
)
```

v1 和 v2 可以同时安装。共存时可将根包分别命名为 `gc1` 和 `gc2`。来自不同主版本的具名类型（如 `model.InstrumentID`）具有不同的类型标识，适配器、接口和传参应使用同一主版本。

按下表迁移已移除的调用，再[固定依赖并构建](#独立消费和回退)。按[差异说明](api-changes.md)核对结构体、错误、时间、JSON、续点和缓存。按包查找[新增公开声明](api-changes-index.md)。两份对照表均注明所核实的开发提交，后续提交请重新比较。

## 逐项迁移

| 原调用 | 消费者需要改什么 | 可继续使用的示例 |
| --- | --- | --- |
| `derivative.EvaluateOption` | 删除模型参数与 IV 求解分支。读取 `Options.Chain` 或 `Options.Contract` 下的 `Quote.Reported` 和 `Daily.Reported`，分别使用原单位与各自时点。没有报告值就保留缺失，原报不等价于按指定参数求解。 | [期权链](../examples/options/main.go) |
| `Futures.Continuous`、`Futures.RegisterContinuous`、`FutureContinuousEndpoint` | 移除对应注册、选月规则和续取状态。明确指定具体月份和合约，用 `FutureSnapshots.Snapshot` 和 `Futures.Daily`。目录中的连续标识保留来源说明，不能据此推定合约价格或交易场次。 | [期货](../examples/futures/main.go) |
| `indicator.CYQ` | 移除成本区间、衰减与网格配置。基础指标仍按原交易序列报告缺口与预热。持仓成本须另有依据。 | [技术指标](../examples/indicators/main.go) |
| `LimitStats.Yesterday`、`LimitPool.Advancement` | 从持久化结果和报表移除昨日池、次日表现及晋级率列，不能把缺列当零。仍可用 `signal.AnalyzeLimits` 查当日分类、触板、开板和连板。 | [涨跌停](../examples/price-limits/main.go) |
| `Index.RegisterNatural`、`NaturalEndpoint` | 删除提示发送、确认开关、专用鉴权及 `research.nl` 能力查询。按证券、行业、日期和机构用 `Index.Search` 或 `RegisterSearch`。附件仍需逐件核权，历史来源编号 `s05` 仍保留。 | [研报](../examples/research/main.go) |
| `Forecasts.MeanEPS` | 删除机构等权汇总及本地样本数。用 `Forecasts.Lookup` 按报告时点和财年返回逐版预测，用 `ConsensusIndex.Lookup` 单独读取供应商已发表的统计量。供应商没有给出样本量时保留未知。 | [预测与原报共识](../examples/forecasts/main.go) |

## 声明差异

按 [API 比较步骤](release.md#保存和比较公开-api) 对照旧版。下面列出被移除的声明，类型下的方法随之移除。旧版的[能力表](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/capabilities/tasks.csv)和[验收记录](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/acceptance.md)可按版本回查。当前实现另查[能力矩阵](capabilities/matrix.md)和[来源盘点](sources/m2-inventory.md)。

- **TOO-932** · `derivative`（24 项）　`Black76`、`BlackScholesMerton`、`ErrIVConvergence`、`ErrIVNoSolution`、`ErrOptionExpired`、`ErrPremiumMissing`、`ErrPricingInput`、`ErrPricingModel`、`ErrPricingPrecision`、`ErrUnderlyingPrice`、`EvaluateOption`、`IVRequest`、`IVStatus`、`ModelRisk`、`OptionValuation`、`PremiumAsk`、`PremiumBid`、`PremiumClose`、`PremiumField`、`PremiumLast`、`PremiumSettlement`、`PricingInputs`、`PricingModel`、`UnderlyingPrice`。
- **TOO-933** · `derivative`（18 项）　`(*Futures).Continuous`、`(*Futures).RegisterContinuous`、`ContinuousDay`、`ContinuousQuery`、`ErrCandidatePool`、`ErrCloseMissing`、`ErrMainMetric`、`ErrRollPrice`、`FutureContinuousEndpoint`、`MainByInterest`、`MainByVolume`、`MainCandidate`、`MainMetric`、`MainSelection`、`RollExpiry`、`RollMetric`、`RollReason`、`Rollover`。
- **TOO-934** · `indicator`（11 项）　`CYQ`、`CYQDay`、`CYQEstimate`、`CYQInput`、`CYQParams`、`CYQResult`、`CostBand`、`CostInterval`、`ErrCYQFloat`、`ErrCYQHistory`、`ErrCYQTurnover`。
- **TOO-935** · `signal`（10 项）　`LimitExited`、`LimitFlat`、`LimitFollow`、`LimitGain`、`LimitGroup`、`LimitLoss`、`LimitMissing`、`LimitPool`、`LimitStats.Yesterday`、`LimitSuspended`。
- **TOO-936** · `research`（5 项）　`(*Index).RegisterNatural`、`Matches`、`NaturalEndpoint`、`NaturalProvider`、`NaturalQuery`。
- **TOO-937** · `research`（3 项）　`(*Forecasts).MeanEPS`、`LocalMean`、`MeanQuery`。

## 保留原有功能

1. 将外部包的结构体字面量改为具名字段。对已有类型增加字段时，原来的位置初始化可能编译失败。示例中 `guanchao.SourceContract` 用 `Definition`、`Basis`、`AsOf`、`Fields`，原请求不约定延迟时省略 `Delay`。`index.Query` 的原查询不加 `Name` 或 `Publisher`，按原筛选条件重新生成请求。
2. 用[独立消费者](../examples/consumer/main.go)核对单位、时间精度、零值与缺报以及嵌套错误。使用 `errors.Is` 区分拒权、限流、未覆盖和部分成功。先处理失败范围，再决定是否采用有效记录。终止条件出现时不追加取数。
3. 本机自备来源可以沿用 `Register`。获准在本人服务器定时消费时，用 `guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled)` 构建客户端，再通过 `RegisterFor` 或适配器明确支持的注册入口声明允许的环境。按实际用途做 `Check`，另核账户、留存与来源配额。见[适配器契约](provider-contract.md)和[配额](quota.md)。
4. 在新命名空间中从可核实的固定范围重新读取，用业务主键和版本幂等合并。确认记录与续点一同持久化。先核对数量、缺失原因、来源和时间，再切换读流量。详见[分页恢复](pagination.md#确认与保存)。

## 用旧示例定位升级影响

把 [v0.1.0 的示例](https://github.com/SisyphusSQ/guanchao-go/tree/7a1dfebe0389d1f6e607c4869a4620f4dc11cbd8/examples)原样复制到独立模块，先直接依赖原版，再换成[开发提交 8580dcb70c64](https://github.com/SisyphusSQ/guanchao-go/tree/8580dcb70c6445d4adbd18aeae48258f3f0b2862)。这次补充核对仅针对这两个版本，和[完整 API 差异](api-changes.md)各有独立的版本记录。

在 Darwin/arm64、Go 1.27.5、关闭 CGO 和工作区、无本地替换的条件下，原版的 74 个主程序和一个仅含测试的目录均能编译。更换 SDK 后，69 个旧主程序和全部 7 组测试变体仍能编译（其中一组来自仅含测试的目录）。下列 5 个旧主程序编译失败。该检查仅编译源码，不执行示例、测试函数或数据请求。

| 旧版示例 | 失败的调用或类型 | 迁移方式 |
| --- | --- | --- |
| [continuous](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/examples/continuous/main.go#L70) | `RegisterContinuous`、`ContinuousQuery` 等 | 改为指定月份的合约查询 |
| [cyq](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/examples/cyq/main.go#L57) | `CYQInput`、`CYQParams` 和 `CYQ` | 移除成本估算分支 |
| [optionpricing](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/examples/optionpricing/main.go#L77) | `PricingInputs`、`EvaluateOption` 等 | 有来源原报时按原报读取 |
| [forecasts](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/examples/forecasts/main.go#L70) | `MeanEPS` 和 `MeanQuery` | 取逐版预测或供应商原报共识 |
| [price-limits](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/examples/price-limits/main.go#L121) | `LimitStats.Yesterday` | 只读取当日仍支持的统计量 |

前三个示例目录已移除，后两个有更新版本。旧 `research` 示例没有调用 `RegisterNatural`。能编译该示例不代表自然语言检索仍可用，使用过该入口的程序也须按[逐项迁移](#逐项迁移)处理。

### 在独立目录复核

在空目录中运行以下命令。它会复制旧示例，生成独立模块、校验和与编译记录。Go 可能需要获取模块，依赖已缓存时可另设 `GOPROXY=off GONOPROXY=none`。`go list -e` 会继续收集错误，须查看两份 `.log`，不能只看命令退出码。

```sh
set -eu
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
sdk=github.com/SisyphusSQ/guanchao-go
target=v0.1.1-0.20261230214458-8580dcb70c64
go mod init example.org/guanchao-legacy-samples
go mod edit -go=1.25.0 -require="$sdk@v0.1.0"
go mod download "$sdk"
original=$(go list -m -f '{{.Dir}}' "$sdk")
test -d "$original/examples"
cp -R "$original/examples" ./examples
for version in v0.1.0 "$target"; do
    go mod edit -require="$sdk@$version"
    go mod tidy
    go mod verify
    go list -m -json "$sdk"
    go list -mod=readonly -e -test -export -f '{{if .Error}}{{.Error.Err}}{{end}}{{range .DepsErrors}}{{.Err}}{{end}}' ./examples/... > "$version.log"
done
```

## 能编译也可能丢字段

另一个独立模块用同两版 SDK 读取合成配置和统计结果。以下风险涉及 Go 标准库 `encoding/json` 的默认处理。

- **旧统计结果。** 直接把含昨日池的旧 JSON 读入新版 `signal.LimitStats`，当日 `UpperCloses` 仍在，再编码却丢失 `Yesterday`。有留存许可且需留档时保留旧文件，或用带版本的独立结构把该字段作为 `json.RawMessage` 收存。不要用新版结果覆盖旧档案，也不能据此继续计算昨日池。
- **同名嵌入字段。** 应用把 `guanchao.SourceContract` 与自有 `AppSchedule` 并列嵌入，后者有 `Delay time.Duration`。升级后直接写 `cfg.Delay` 会报选择器歧义。即使程序没有这个表达式，两个同层、同名且无标签的字段也会在 JSON 读写中同时被忽略。示例中原有的两秒等待值丢失。按旧版结构读出，再用具名的 `Schedule` 和 `Contract` 分开保存。应用等待时间仍为两秒，来源延迟上限未约定时保留 `Contract.Delay == nil`。
- **同名嵌入方法。** 同时嵌入 `*flow.BlockSource` 和有 `RegisterFor` 方法的应用组件时，新增的同名方法会使 `a.RegisterFor()` 出现歧义。明确选择原组件，例如 `a.Registration.RegisterFor()`，再单独核实是否还满足原来的接口。

对前两种旧输入，`json.Decoder.DisallowUnknownFields` 均能暴露异常。先按格式版本选择解码方式并核对字段，再切换写入。严格解码不能自行迁移数据。

## 从 v0.1.0 迁移在线批次

`QueryBatch` 的请求顺序和续点格式保持不变。若原先依赖某项拒权后仍向同一在线来源发送余下请求，改用 `errors.Is(item.Err, guanchao.ErrBatchStopped)` 区分未派发项。查看最先失败的请求，确认权限恢复、限流窗口结束或额度恢复后，再提交未派发的原请求。已确认的页按[续点规则](pagination.md)继续，不重放成功项。退回旧版本时，需由调用方自行控制在线批次在这些情况下停止。

## 独立消费和回退

在消费工程独立分支保留原先的代码、`go.mod`、`go.sum`、配置与按版本区分的缓存。同步更新示例和调用代码后核对实际选版。检查下列输出中的模块路径、版本和摘要，确认没有本地替换。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
go get github.com/SisyphusSQ/guanchao-go/v2@v2.0.0-beta.1
go mod tidy
go list -m -json github.com/SisyphusSQ/guanchao-go/v2
go list -m all
go mod verify
go build -mod=readonly ./...
```

将 `go list` 中的版本和模块校验和同 `go mod download -json "github.com/SisyphusSQ/guanchao-go/v2@v2.0.0-beta.1"` 核对。查看 `Origin.Hash` 是否与 Beta 标签解引用到的完整提交一致。缺少来源信息时须另行核对提交。将已构建的应用路径放入 `BIN` 后执行 `go version -m "$BIN"`，核实构建版本以及是否存在本地替换。

要保留旧功能，可继续使用旧调用代码并固定已发行版本。先还原应用源码、依赖文件、配置和兼容缓存。下列命令只选择旧版模块，不会自动移除 v2 或恢复已改写的数据。

```sh
GOWORK=off go get github.com/SisyphusSQ/guanchao-go@v1.0.0
GOWORK=off go list -m -json github.com/SisyphusSQ/guanchao-go
```

若应用直接依赖 `golang.org/x/text`，还要检查应用自己的版本选择。在合成配置的独立模块中，应用直接导入 `golang.org/x/text/currency`，从 `v0.28.0` 随 SDK 升级到 `v0.41.0`。随后还原旧应用源码，仅用 `go mod edit -require` 把 SDK 改回 `v0.1.0` 并执行 `go mod tidy`，应用能编译和运行，但 `x/text` 仍为 `v0.41.0`。对照升级前的 `go.mod`、`go.sum`、`go list -m all` 和实际二进制的 `go version -m`，才能确认依赖也已恢复。

实际回退时先停止新写入，恢复原工程版本的代码、`go.mod`、`go.sum`、配置及对应缓存。重新执行模块检查与只读构建，对照原依赖图，检查是否有依赖仍要求更高版本。用同一份已获权输入核对原功能后再切换。不要将已停用的来源、过期凭据或旧续点带入新请求。旧版只能恢复当时的软件行为，不能恢复已失效的数据权限。

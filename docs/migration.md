# 从 v0.1.0 升级到 M2 开发版

模块路径仍为 `github.com/SisyphusSQ/guanchao-go`，最低 Go 1.25.0。以下以 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/tree/v0.1.0) 为对照。开发分支包含破坏性变化，尚未发行新版本。读取旧结果时先区分生产它的版本。移除的统计、模型和检索请求均没有等价的新接口。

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

## 独立消费和回退

在消费工程独立分支保留原先的代码、`go.mod`、`go.sum`、配置与按版本区分的缓存。用已审查的完整提交号设置 `REV`，同步更新示例和调用代码后核对实际选版。检查下列输出中的模块路径、版本和摘要，确认没有本地替换。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
go get "github.com/SisyphusSQ/guanchao-go@${REV:?请指定完整提交号}"
go list -m -json github.com/SisyphusSQ/guanchao-go
go build ./...
```

要保留旧功能，可继续使用旧调用代码并固定已发行版本。

```sh
GOWORK=off go get github.com/SisyphusSQ/guanchao-go@v0.1.0
GOWORK=off go list -m -json github.com/SisyphusSQ/guanchao-go
```

如依赖图仍选用更高版本，恢复消费工程原先保存的模块文件并检查其他依赖的版本要求。连同旧调用代码、配置和对应缓存一起恢复。不要将已停用的来源、过期凭据或旧续点带入新请求。旧版只能恢复当时的软件行为，不能恢复已失效的数据权限。

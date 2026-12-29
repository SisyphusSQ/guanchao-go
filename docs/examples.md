# 公开示例和升级核对

下列路径以模块根目录为起点。使用[快速开始](../README.md#快速开始)中的工具链和环境变量。除传输示例启动临时 TLS 回环服务外，数据从程序内的合成输入读取，无须真实账户。请先确定输入可用于约定用途。

| 命令 | 预期与边界 |
| --- | --- |
| [`go run ./examples/consumer`](../examples/consumer/main.go) | 证券前导零、结果序列化和失败原因。检查 `unauthorized`、`not_covered`、`canceled` 与 `timeout`。 |
| [`go run ./examples/markets`](../examples/markets/main.go) | 内存 CSV 的 `001234` 有两个场所和币种。交易日来自资料，场所自然日另由时区换算。没有推断秒级报价权限或兑换汇率。 |
| [`go run ./examples/directory`](../examples/directory/main.go) | 同码有多个候选，限定范围后按来源原码反查。 |
| [`go run ./examples/history`](../examples/history/main.go) | 在已知交易日按历史信息查询上市阶段、名称与风险警示。 |
| [`go run ./examples/actions`](../examples/actions/main.go) | [公司行为回放](actions.md)。核对按披露时点可见的方案、同日送股与派息，以及计划和已确认的到账日期。 |
| [`go run ./examples/daily`](../examples/daily/main.go) | 两份日线逐日核对，保留重复项，检查分、元与手、股之间的换算依据。 |
| [`go run ./examples/provider`](../examples/provider/main.go) | 注册一个自有端点，取得带来源和币种的收盘价。 |
| [`go run ./examples/customdaily`](../examples/customdaily/) | 注册自定义日线，区分有效记录、缺值、完整空集、未支持和取消。 |
| [`go test -v ./examples/providercontract`](../examples/providercontract/contract_test.go) | 外部合成适配器与反例。未提供真实验证条件时返回 `providertest.ErrNotRun`。 |
| [`go run ./examples/transport`](../examples/transport/main.go) | 本机 TLS 单跳查询，输出完成阶段与记录数。禁止回环的环境请单独记录未执行。 |
| [`go run ./examples/pagination`](../examples/pagination/main.go) | 应用在临时目录保存记录和续点、中断恢复并处理批量拒权，示例结束后清理。 |
| [`go run ./examples/fallback`](../examples/fallback/main.go) | [显式选择与多源核对](fallback.md)。主源超时后保留失败证据，比较备用源和独立对照组的单位与缺行。 |

## 在已有消费模块使用

将选中示例目录内的全部 Go 文件复制到自己模块的独立子目录，不混合不同示例的 `package main`。消费模块先引用已核验的 SDK 版本。在该子目录执行 `GOWORK=off CGO_ENABLED=0 go run .`，纯测试示例执行 `go test -v .`。当前 SDK 还没有正式版本，源码开发者可直接在仓库根目录运行以下测试，让 Go 在临时目录创建三个独立工程。首次在源码开发环境中使用时，先执行 `./scripts/verify-local.sh prepare` 缓存完整模块列表。

```sh
GOWORK=off CGO_ENABLED=0 go test -v -run '^(TestExternalConsumer|TestExternalDailyProvider|TestExternalClientWorkflow)$' .
```

## 读结果

1. 用 [`guanchao.Check`](client.md) 判断能否分派。优先确认来源、接入方式、市场、资产、粒度和日期范围。检查通过不证明某一证券实际有数据。
2. 把 [`model.InstrumentID`](instrument-id.md)、[交易日、披露与修订](time.md) 和[原单位、币种、缺失原因](values.md) 一起保留。没有独立依据时，不把采集时间当成公告时间，不把金额挪到其他币种。
3. 先查看 [`model.Result`](results.md) 的可用记录、逐行出处和失败项。用 `errors.Is` 检查 `model.ErrPartial` 及具体原因。只有 `Empty()` 才是已完成但没有数据。未覆盖、拒权、限流和解析失败分别处理。超时或取消时，先记录已确认的范围，再由调用方决定是否续取。

## 更换 SDK 或上游版本

记录使用的 Go 版本、模块版本或源码提交。升级前对照能力矩阵中该路径的 API、证据、数据规格和所需权限。重新编译应用的调用代码，在开发环境用自有样本核对日期边界、空值、源端单位、错误分类与公开字段。上游接口或条款变化时重新核准。[自定义适配器测试](provider-contract.md) 可离线执行，线上样本另行记录。暂无前一正式发行版可作升级对照。

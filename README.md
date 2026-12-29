# guanchao-go
观潮（Guanchao）· A pure Go SDK for financial data across markets, starting with China A-shares.

观潮是可直接引入 Go 工程的金融数据 SDK。可在本地构造证券身份、校验交易时间、还原历史可知版本、换算金融数值并核对来源准入。导入包不会读取账号、创建持久文件或联网，无须 Python、Node、数据库或常驻服务。

## 引用与安装

仓库只有一个 Go Module，路径区分大小写。根包 `guanchao` 提供调用入口，公开子包 `model` 定义调用方与数据源共用的类型。只依赖公共包即可使用。

目前尚未发布版本。在源码根目录运行 `GOWORK=off CGO_ENABLED=0 go run ./examples/consumer`，或按照下方开发验证步骤从独立工程引用当前源码。

正式发布后，在自己的 Go 工程中用已发布的实际版本号替换 `vX.Y.Z`，执行 `go get github.com/SisyphusSQ/guanchao-go@vX.Y.Z`。安装后可直接使用[完整示例](examples/consumer/main.go)。

```go
package main

import (
    "fmt"
    "log"

    "github.com/SisyphusSQ/guanchao-go"
)

func main() {
    id, err := guanchao.NewInstrumentID("CN", "XSHE", "stock", "000001")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(id.Market, id.Venue, id.Asset, id.Code)
    // 输出 CN XSHE stock 000001
}
```

返回的 [`model.InstrumentID`](model/instrument.go) 由市场、交易场所、资产类别和本地代码组成，可直接作为 map 的键。请用字符串保留前导零。自行构造结构体时可调用 `id.Validate()`。字段缺失或首尾含空白时，可导入 `github.com/SisyphusSQ/guanchao-go/model` 并用 `errors.Is(err, model.ErrInvalidInstrumentID)` 判断。当前校验不核对证券名录，不根据裸码推断交易场所。详见[证券身份字典、扩展市场示例和错误说明](docs/instrument-id.md)。

## 如何使用公共模型

| 要回答的问题 | 接口与约定 |
| --- | --- |
| 同一个代码指哪只证券 | [证券身份](docs/instrument-id.md)保留代码原文。候选不唯一时，用 `model.ResolveCode` 判定歧义，向调用者展示可选择的市场、场所和资产。 |
| 这条修订在当时可见吗 | [时间与版本](docs/time.md)区分生效、公开、更正和采集。业务日期区间含首尾，绝对时刻区间含起点、不含终点。仅知道披露日期时，日内视图可能返回 `model.ErrTimeUncertain`。 |
| 金额和成交量如何换算 | [数值和单位](docs/values.md)保留十进制位数、币种与缺失原因。`model.Value.Convert` 分别返回原值和换算结果，缺手数或合约乘数时返回错误。 |
| 一批查询中只成功了一部分怎么办 | 先读取 [`model.Result`](docs/results.md) 的 `Completeness`，用 `errors.Is` 判断 `ErrPartial` 和具体分类。保留 `Records` 并根据 `Failures` 定位未取得的对象与范围。`Empty()` 只表示完整的空结果。 |

[独立消费示例](examples/consumer/main.go)用两个合成标的演示 JSON 往返，在一个标的拒权时保留另一个标的的零金额和缺失换手率。来源、原始单位、采集时刻、失败原因和区间均可检查。

## 数据来源和限制

按[能力矩阵](docs/capabilities/matrix.md)查具体市场、访问方式、公开接口、版本和证据。[来源审查](docs/sources/access.md)记录各产品的依据和适用范围。[准入清单](docs/sources/admission.md)按路径核对所需用途，调用方须自行确认文件和输入的使用条件。可以用 `admission.Builtin().Entries()` 离线查看，不会触发请求。

所有内置联网路径当前均关闭。[日线接入方案](docs/sources/daily.md)仍需获权账号与同区间的配对样本。代码的 Apache-2.0 许可不授予第三方数据访问或再分发权限。准备分发前还须核对[公开材料与依赖审查](docs/public-materials.md)的具体提交和待查项。

## 开发验证

`go.mod` 声明最低 Go 1.23.0。这一版本系列有本地可复核的构建与消费记录。已在 Darwin/arm64 使用 Go 1.23.6 和 1.27.2 原生构建并执行以下纯 Go 验证。未单独验证 1.23.0 补丁版本，其他平台和并发检测另计。

在源码根目录执行以下命令。先准备依赖，之后禁用模块下载、工作区自动发现和工具链自动切换。

```sh
export GOWORK=off CGO_ENABLED=0 GOTOOLCHAIN=local
go version
go mod download
export GOPROXY=off GONOPROXY=none
go build -mod=readonly ./...
go test -mod=readonly -v ./...
go vet ./...
```

其中 [`TestExternalConsumer`](consumer_test.go) 也可单独用 `go test -count=1 -v -run '^TestExternalConsumer$' .` 执行。它在临时目录创建 `example.org/consumer` 模块，复制示例，使用 `go mod edit` 将测试占位版本 `v0.0.0` 替换为待测源码。替换只写入临时模块。测试记录工具链、模块解析结果（本机替换位置显示为 `[local]`）和示例输出，在空目录运行二进制并检查未留下文件。临时工程随测试清理。

本机验证脚本、跨平台构建范围、并发检查及故障定位见[本地构建与验证](docs/local-verification.md)。

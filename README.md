# guanchao-go
观潮（Guanchao）· A pure Go SDK for financial data across markets, starting with China A-shares.

观潮是可直接引入 Go 工程的金融数据 SDK。当前代码提供跨市场证券标识、序列化和裸码消歧，示例只进行本地计算。导入包不会读取账号、创建持久文件或联网，无须 Python、Node、数据库或常驻服务。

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

## 开发验证

`go.mod` 声明最低 Go 1.23.0。当前仅用标准库，选择本地可复核的最低 Go 版本系列，无须限定更高的工具链。已在 Darwin/arm64 使用 Go 1.23.6 和 1.27.2 原生构建并执行以下纯 Go 验证。未单独验证 1.23.0 补丁版本，其他平台和并发检测另计。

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

其中 [`TestExternalConsumer`](consumer_test.go) 也可单独用 `go test -count=1 -v -run '^TestExternalConsumer$' .` 执行。它在临时目录创建 `example.org/consumer` 模块，复制示例，使用 `go mod edit` 将测试占位版本 `v0.0.0` 替换为待测源码。替换只写入临时模块。测试记录工具链、`go list -m all` 的解析结果和示例输出，在空目录运行二进制并检查未留下文件。临时工程随测试清理。

本机验证脚本、跨平台构建范围、并发检查及故障定位见[本地构建与验证](docs/local-verification.md)。

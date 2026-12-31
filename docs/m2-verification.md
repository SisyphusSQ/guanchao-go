# 在独立工程核对 M2 开发版

先选定模块版本，再按自己拥有的权限选产品。安装 [v2 Beta 或 v1 稳定版](release.md) 请使用对应模块。以下步骤仅用于复盘迁移前的记录，保留原模块路径。下文固定一份已验证的开发提交，便于复现一次真实查询。它没有独立的发行标签，也没有覆盖主线后续新增的全部产品。

复盘时先区分取数时间和市场数据当时的可见性，参阅[四股历史回放与 ETF 持仓](workbench.md)。

## 从空目录安装

需要 Go 1.25.0 或更高版本。本次用 Go 1.27.5。使用有安全修补的工具链访问网络。以下步骤从模块代理或原仓库下载依赖，在临时目录构建独立程序，不更改原有工程。示例与 SDK 必须来自同一提交。

```sh
set -eu
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOFLAGS=''
module=github.com/SisyphusSQ/guanchao-go
REV=1c63f66208bde5b9f466cd65d01bc4b9b3754b70
VERSION=v0.1.1-0.20261230192004-1c63f66208bd
work=$(mktemp -d)
mkdir "$work/consumer"
cd "$work/consumer"
export GOPATH="$work/path" GOMODCACHE="$work/modules" GOCACHE="$work/build"
go version
go mod init example.org/market-client
go mod edit -go=1.25.0
go mod download -json "$module@$REV" > resolution.json
# resolution.json 含本机缓存路径，仅在本机查看，不要分享全文
cat resolution.json
```

先核对 `Path`、`Query` 和 `Version` 与上述取值相同。若有 `Origin.Hash`，比对[完整提交](https://github.com/SisyphusSQ/guanchao-go/commit/1c63f66208bde5b9f466cd65d01bc4b9b3754b70)。本次代理没有返回该字段，另外逐件比对 Git、模块 ZIP 和解压目录中的 1,118 个文件，重新核算两个摘要。取到的版本或摘要不符时停止，保留本地记录，按[版本说明](release.md#从独立工程读取一份开发提交)核实，勿关闭校验。

| 下载字段 | 这份开发提交的值 |
| --- | --- |
| `Sum` | `h1:6OYn/hs9KNJHjweliTz1mYVqXYQWG9tfb931mCsNIME=` |
| `GoModSum` | `h1:+cV/G3g7SVLckxtBIf05RZX1eSUHJLLxCsYW1vIwpko=` |

在同一个终端和目录继续。示例是[股票目录](stock-directory.md)客户端，未指定来源和用途时只打印用法。

```sh
go mod edit -require="$module@$VERSION"
go mod download "$module"
src=$(go list -mod=readonly -m -f '{{.Dir}}' "$module")
cp "$src"/examples/stockdirectory/*.go .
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
(cd empty && ../client </dev/null)
```

所选模块与二进制中的依赖版本、摘要都应与下载结果一致。核对 `CGO_ENABLED=0`。上述 `test` 拒绝构建带替换的依赖，`GOPROXY=off` 只关闭模块下载。后续取数需要正常的 HTTPS 网络。

## 本人服务器非交互取数

先读[个人用途](sources/m2-free.md)、[服务器范围](sources/m2-server.md)和[计费及恢复](sources/m2-recovery.md)。以下是两项独立的选择。只运行已经核实用途、地区、留存范围、共享出口余量且当前可用的一项。两项均使用免注册产品，不需要账号或密钥。限本人非商业研究，不公开目录、签发地址或原始响应。

| `-source` | 一次完整运行的访问范围 | 共享限制 | 如何读结果 |
| --- | --- | --- | --- |
| [moneytree](stock-directory.md#moneytree) | 一次签发与一次文件读取，单券在同一清单内定位 | 每分钟 5、每小时 50、每天 200 次，计入其他客户端的签发、签发缓存命中和直链下载 | 文件无独立应有总数。`partial` 与 `ErrUnverifiedStockCount` 可以和单券命中同时成立 |
| [tickflow](stock-directory.md#tickflow) | 沪、深、北三页和一次单券核对，最多四次 | 每个出口 IP 每分钟 60 次，匿名客户端串行且间隔至少一秒 | 各场所核对自报数，不能据此推断三页同时更新。币种、上市状态或观察日未报时保留未知 |

核实 MoneyTree 条件后可在上面的 `consumer` 目录执行

```sh
(cd empty && ../client -source moneytree -personal-research -scheduled -id CN:XSHE:stock:000001 </dev/null)
```

单独核实 TickFlow 条件后可执行

```sh
(cd empty && ../client -source tickflow -personal-research -scheduled -id CN:XSHE:stock:000001 </dev/null)
```

`-scheduled` 对应 `WithEnvironment(Server | Scheduled)`，只核对准入。调用时间、停止和跨进程共享额度由使用方管理。任一来源故障不会触发另一条命令。运行完可收存版本和去敏诊断，清理由本次创建的临时工程与缓存。

## 实际观察

下表是独立程序在本人控制的 Darwin/arm64 主机上的记录。使用上述开发版，关闭标准输入，无本地替换。时间均为上海时间。本页固定提交的示例只输出计数和核对结果，主线后来新增了传输摘要。历史观察值不能当作将来的断言。

| 2026-12-31 | 所见及影响 |
| --- | --- |
| 03:34–03:36 | TickFlow 首个场所查询两次均以 `ErrTransport` 停止。另做一次单跳诊断，DNS 与 TCP 成功，TLS 握手约 15 秒后收到 EOF，未取得 HTTP 状态。三个零计数不能解释为三地空目录 |
| 03:37 | MoneyTree 返回沪 2,455、深 3,084、北 364，共 5,903 行。未报总数，状态为 `partial`。深市 `000001` 命中，名称、币种、上市状态和观察日均已报。运行目录未新增文件 |

### 在后续版本核实连接恢复

上海 2026-12-31 04:20:04 至 04:20:08，在同一台主机另用[提交 `f8d2aa9e6a9e`](https://github.com/SisyphusSQ/guanchao-go/commit/f8d2aa9e6a9ef975b093bcc6d8af359eaf9333a3)的独立工程运行 TickFlow 命令，仍用原来源和本人研究范围。四次实际查询都只发送一次，三地目录各自与其自报数一致，沪 2,471、深 3,103、北 360。单券与目录一致，名称可见，币种、上市状态和观察日未报。此次成功不能证明版本变化解决了前两次的传输故障。两个产品的计数差也不能直接视为上市或退市数量。

### <a id="linux-guest"></a>在本机 Linux 客机消费同一版本

使用本人 Mac 上独立启动的 Linux 7.3.9-0-virt arm64 客机，主机共用公网出口。每次只运行一个无图形界面的 Go 消费者，退出后释放内存盘。客户端使用 `Server | Scheduled` 和个人研究用途。用 Go 1.27.5、关闭 CGO、无本地替换，在断网客机从已校验的模块包构建[提交 1c63f66208bd](https://github.com/SisyphusSQ/guanchao-go/commit/1c63f66208bde5b9f466cd65d01bc4b9b3754b70)的独立消费工程。主机交叉编译和客机原生编译的可执行文件摘要一致。

- 受控验证在无外网环境下进行。6 组 17 项子用例涉及凭据刷新与撤销、取消、分页、限流、队列和推送恢复。不给授权参数时，真实消费者发出 0 个请求。
- [双架构工作流](https://github.com/SisyphusSQ/guanchao-go/actions/runs/52880095831)使用另一提交 `c1d44ae5158d`。Linux amd64 和 arm64 各关闭 49/49 个受控响应体，结束时处理与连接计数均为零。不得把这些计数归给真实上游。

12 月 31 日上海 10:10，客机首次连通 TickFlow 免注册服务。600000.SH 在 12 月 29、30 日的未复权日线各一根，四价、手数和成交额共 12 个原数及 12 个换算值与同份响应的独立解析一致。一次 HTTP 200，用时约 3.24 秒，关闭响应体，未重试。宿主确认客机和用户态网关已退出。客机和宿主记录有亚秒差。采集时段不能代替行情时刻，历史日线仍未定稿。

### 大文件与拒绝取件

在独立工程中使用 [e8227f659686](https://github.com/SisyphusSQ/guanchao-go/tree/e8227f659686f98228c33cba7e0085b3bca01d74) 的 [USGS 客户端](sources/usgs.md#2026-年样本和读取上限)。同一台 Darwin/arm64 机器以 `Server | Scheduled` 非交互读取年报。目录提供版本和修订日期。要取得 PDF，还须由消费方明确批准该条目。回调拒绝时保留目录，不发送原件请求。若收到 `ErrHTTPResponseTooLarge`，先核对目录和原件大小，不要将部分内容交给下游。

### <a id="batch-recovery"></a>限制、中断和批量恢复

2026-12-31 上海时间，Darwin/arm64、Go 1.27.5、关闭 CGO，两个独立工程均无本地替换，使用 `Server | Scheduled` 和受控传输。以下次数均来自模拟请求，未调用外部数据服务。

- [f4e4096df5f9](https://github.com/SisyphusSQ/guanchao-go/tree/f4e4096df5f90984a23fd357c577c947a00ec75b) 对 401、403、429 分别核对正常读完、读体时取消及超时。每组提交一页，第二页中断，签名、派发与关闭均为两次。后两项均未发送。429 保留等待提示。模拟恢复 403 权限后只续读第二页，再发两项，未重读第一页。遇到 `ErrBatchStopped` 应检查条目错误，未发项没有可序列化的有效结果。
- [69f9ff0b6df6](public-materials.md#inventory-69f9ff0b) 核对三组带限制的可用报价，均保留首项并停止同源批次。普通降级对照发出两项。错券和限流同时出现仍停止。另核对六组空页截断，以及超量响应下的计数。模拟 66 次共返回 1,971 行，剩余 29 行不足下一次 30 行的预留量，第 67 次未发出。

### 核对离线示例

对[提交 `b1fd937a8189`](https://github.com/SisyphusSQ/guanchao-go/commit/b1fd937a81897cbf634f649465ec9725e5c0de72)中的示例，按本页方法另建工程并对照更新后的[索引](examples.md)。用 Go 1.27.5、Darwin/arm64、`CGO_ENABLED=0` 和同版示例源码，禁用公网访问，只允许本机回环。命令行程序 163 个，其中 162 个正常退出，[通达信](tdx.md)按预期以状态码 1 停止并说明未打开文件。其余三个仅含测试的示例包 `providercontract`、`quota` 和 `reliability` 通过。没有为此访问数据服务或验证账户权限。

在[提交 `fa83dca03249`](https://github.com/SisyphusSQ/guanchao-go/commit/fa83dca03249c6dd63a3e27b281519144ac7fa49)上按相同隔离条件另建工程。按完整提交号取得 `v0.1.1-0.20261230222522-fa83dca03249`，无本地替换。逐个对照示例源码与命令索引，169 个目录均可定位。166 个命令行程序中 165 个正常退出，通达信仍按预期报未打开文件。上述三个测试包均通过。所有命令行程序关闭标准输入，在独立的临时工作目录内执行，退出后该目录均为空。[恒生公告](sources/hscloud.md)的账户响应和文件站在本机模拟。

在上面的 `e8227f659686` 上新建独立工程，Go 1.27.5 解析为 `v0.1.1-0.20261230230226-e8227f659686`。核对下载示例的源码与该提交逐文件一致，所有模块无本地替换。关闭 CGO，在 Darwin/arm64 上仅允许回环连接并关闭标准输入。166 个命令中 165 个正常退出，通达信因未打开文件按预期退出，运行目录没有遗留文件。三个测试示例包均通过。这一轮离线运行不计入上面的真实取件。

在 `69f9ff0b6df6` 上，两个新工程最初在下载阶段中断，未进入测试。改用按[完整提交与文件内容](public-materials.md#inventory-69f9ff0b)核对过的 Go 模块缓存，按 `v0.1.1-0.20261231000259-69f9ff0b6df6` 安装并核实校验值，均无本地替换。一个用于前述行情限制验证，一个按同样的 Darwin/arm64 隔离条件核对示例。下载的示例源码与 Git 逐文件一致，166 个命令中 165 个正常退出，通达信因未打开文件按预期退出，各工作目录均无新增文件。三个仅含测试的包均通过。

[订阅接口](subscription.md)另用受控 TLS 与 WebSocket 回环核对接收、关闭与重连。合成事件不能验证真实推送权限、时延或交易时段可用性。Linux 原生验证的实际范围另见[持续集成](ci.md)，其中的隔离测试不代表该机器请求过数据产品。

本轮在线观察止于 12 月 31 日上海 11:38。Linux 客机只取得上述一窗业务数据，未执行该客机午间、收盘和跨日取数。本机沪深股票另见[上午至午休的逐次记录](workbench.md#stock-session)。连续行情、有效账户、凭据失效和长连接恢复的真实环境验证归入 TOO-1044。离线重放和原生构建均保留各自的适用范围。

## 选源、诊断与恢复

1. 查[来源清单](sources/m2-inventory.md)及[能力矩阵](capabilities/matrix.md)。同名产品的免注册、账号、文件和原生推送逐项核权。注册或付费产品须由调用者提供有效权益，按[账号条件](sources/m2-accounts.md)选择对应客户端。程序不代购、代签或自动升级。
2. 用[能力发现与预检](client.md#查询与准入)核对环境、标的、范围和用途。再读[记录、失败与覆盖](results.md)、[单位](values.md)和[时点](time.md)。采集时间无法证明行情时刻，披露日无法证明盘中已知。无更细证据时不补零、不推断停牌或定稿。
3. 本例不自动重试。拒权或额度耗尽时停止相关产品。退避取各进程及服务端要求的最晚截止，成功响应也可能带等待提示。连接失败时先核对网络与上游，保持 TLS 验证。协议、单位或身份冲突时隔离受影响映射，保留成功范围和失败原因。修复后按[维护流程](maintenance.md)重新核实权限、样本、时点和对应版本。
4. 变更 SDK 时重选一份完整提交，重新核对证据范围和[迁移差异](migration.md)。不得把本页摘要挪给另一个提交。正式发行还须核对[候选条件](release.md#判断能否进入候选)和实际发行记录。

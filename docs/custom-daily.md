# 在独立 Go 工程接入自有日线

示例只用 Go 标准库和观潮公开包。来源 `my-ledger` 提供一个合成证券在指定日期内的未复权日线。SDK 不持有存储、不请求在线数据，也不替用户判断是否有权使用实际资料。

## 运行与预期

在观潮源码根目录先执行 `./scripts/verify-local.sh prepare` 准备依赖，再运行

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go test -v -run '^TestExternalDailyProvider$' .
```

[这项测试](../consumer_test.go)将 [示例目录](../examples/customdaily/) 的 Go 文件复制到仓库外的空目录，创建独立模块 `example.org/customdaily`，只在临时模块里引用当前源码。它在模块里运行契约用例、构建可执行文件，再从另一个空目录运行程序并检查输出和文件副作用。测试结束清理临时目录。直接看示例效果可运行 `go run ./examples/customdaily`。

```text
my-ledger 000007 2024-04-01 12.30 CNY
my-ledger 000007 2024-04-02 12.50 CNY
partial 2024-04-03 2024-04-03 data
empty true
minute unsupported
stop canceled
```

前两日收盘价有效，第三日缺必需字段，查询保留两条记录和第三日的失败。4 月 6 至 7 日在自建表覆盖范围内且没有数据。这里的空集不能证明交易所休市。另一证券没有资料，契约测试要求 `ErrNotCovered`。分钟查询没有注册，取消后的日线查询和分钟查询都不会再打开存储。

## 取数前查环境和权限

在[独立工程的用例](../examples/customdaily/provider_test.go)中，`TestOfflineServer` 只注册一项自有日线能力，要求在本人服务器上离线读取。将以下片段放在示例包，沿用其中的 `id`、`coverage`、`selection` 和 `provider`。

```go
const use = guanchao.Server | guanchao.Offline
client := guanchao.NewClient(guanchao.WithEnvironment(use))
ep := stock.DailyEndpoint()
scopes := []guanchao.Scope{{
    Market: id.Market, Venue: id.Venue, Asset: id.Asset,
    Granularity: "day", Dates: &coverage,
}}
if err := guanchao.RegisterFor(client, ep, source, selection.Method, scopes,
    provider{open: openLedger}, use); err != nil {
    return err
}
for _, o := range client.Discover(selection) {
    fmt.Println(o.Name, o.Scope.Market, o.Scope.Venue, o.Scope.Granularity, o.Err)
}
q := stock.DailyRequest{ID: id, Dates: coverage}
return guanchao.Check(client, ep, selection, q)
```

- 默认 `NewClient` 和 `Register` 保留本机主动使用（`Local`）。`RegisterFor` 按同一路径声明适用条件。定时在个人服务器取数时客户端指定 `Server | Scheduled`，来源须同时支持两者。只声明服务器可用不能推定允许定时批量访问。在线方式不能注册 `Offline`。只调用分页查询不能提供实时推送。
- `Capabilities` 返回来源的全部注册声明。`Discover` 按来源和获取方式返回副本，未注册时为空。逐行看 `Err`，再用 `Check` 核实端点、市场、场所、资产、粒度及覆盖。三者均不读取凭据或数据。环境字段由调用者明确声明，不会检测部署地点或阻止代码自行联网。
- `Check` 优先检查内置准入，所需用途未确认时返回 `model.ErrUnauthorized`。准入待核、暂停，或通过准入但未注册、不满足环境时，返回 `model.ErrUnsupported`，可用 `errors.Is` 进一步判断 `admission.ErrPending` 或 `admission.ErrSuspended`。日期超出声明为 `model.ErrNotCovered`。取消查询返回 `model.ErrCanceled`。核对通过后仍须处理运行时账号权限、限额和实际缺报。已注册的内置来源不会因为环境参数扩大其[准入范围](sources/admission.md)。

## 改成自己的数据

1. 在自己的 Go 模块中引入观潮，复制 [provider.go](../examples/customdaily/provider.go)、[main.go](../examples/customdaily/main.go) 与 [provider_test.go](../examples/customdaily/provider_test.go)。选择与源码匹配的[模块版本](migration.md#独立消费和回退)。如固定 v1.0.0 或 v0.1.0，请用[该版示例](https://github.com/SisyphusSQ/guanchao-go/tree/v0.1.0/examples/customdaily)，该版没有环境选项。示例不需要内部包、工作区文件或后台服务。
2. 用自有证券名录替换 `id` 与 `ledger-A07` 的明确映射。保持代码前导零，核实市场、交易所与资产类别。以已知的资料覆盖区间配置 `coverage`，不要按首尾成交行推导。用 `register` 把同一公开来源名、`MethodCustom`、`stock.DailyEndpoint()` 和对应的 `day` 范围绑定到客户端。
3. 把 `openLedger` 换成调用方传入的 `openRows`。它接收上下文和存储键，返回这一证券的自有数据流。示例中每行依次为日期、未复权开高低收、股数、成交额，没有表头。日期为交易场所当地日期，价格为每股人民币元，成交额为人民币元。存储格式不同就同时修改 `mapRow`，保留实际单位和完成标记。
4. 使用数据库时可将 `FetchPage` 中的开流和 CSV 循环换为参数化的 `QueryContext` 和 `Rows.Scan`。核实返回的证券与区间，分别处理扫描错误、`Rows.Err()`、关闭错误与取消。把阻塞 I/O 绑定到请求上下文，读取期间检查取消信号。本例流由取页方关闭。数据库连接池的生命周期由应用管理。
5. 用同一来源名和方法调用 [stock.QueryDaily](stock-daily.md)。先保留可用记录，再按 `errors.Is` 检查错误和失败范围。示例不推测未知日历，不给缺值填零。存储如有上限或分页，应同时处理未确认的末页与游标。
6. 在消费工程执行 `go test -v .`。按[公共契约](provider-contract.md)替换合成输入及独立期望。示例验证完整、部分、空和未覆盖，另检查第二次读取期间取消保留首行、释放一次打开的流并停止继续读取。分钟请求是消费方自定义的未注册端点，无需实现另一个 Provider。

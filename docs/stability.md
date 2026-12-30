# 稳定性与性能基线

分页上限与性能基线使用 `1a10396` 上的工作副本，后续发现的并发取消问题单列记录。使用本地脚本、假时钟、合成文件和回环 TLS 服务，不向第三方发起压力测试。基线按[本地构建与验证](local-verification.md)在 Darwin/arm64 上运行 Go 1.23.6、1.27.2 关闭 CGO 的测试和独立消费，另在 1.27.2 上运行竞态检测，均通过。Linux/amd64 只做了交叉编译。

## <a id="lifecycle"></a>个人服务器模式及取消后的恢复

从 v0.1.0 升级无需修改应用。新增[独立工程测试](../examples/reliability/resources_test.go)使用 Server 和 Scheduled，单独消费公共接口。[主线原生流程](ci.md)从公开仓库按提交取得模块及测试，脱离工作区、外网与图形登录，分别在 Linux amd64、arm64 上运行。开发时可直接运行 `CGO_ENABLED=0 go test -v ./examples/reliability` 和 `CGO_ENABLED=1 go test -race ./examples/reliability`。竞态模式须有相应的本地工具链。

* TLS 回环启用连接复用。每轮 12 个调用竞争 4 个名额，等 4 个正文开始读取后一起取消，重复 12 轮。每轮核对累计派发数、正文关闭数与峰值，等连接和处理器归零才开始下一轮。清理窗口 5 秒。最后复用客户端成功取数、释放空闲连接并停服。正常累计应为 49 个请求和 49 个已关闭的正文。
* 签名阻塞时另外三个调用在排队中过期，未派发。取消签名后下一次能够发送。另一次 503 在进入退避后取消，剩余尝试不得发送，原实例仍能恢复。
* 第 2 页中断时只确认第 1 页，保存并恢复续点后只重新读取第 2 页。两页合计只能提交两条。
* 输出记录实际轮次、并发峰值、耗时、清理前后协程数及显式 GC 后的 Go 堆占用。堆读数包含运行时和首次 TLS 初始化，不能用单次差值判断内存泄漏。失败时按测试阶段复现，先检查上下文、调用方传输和正文关闭，再查窗口与处理器退出。所有压力均在受控环境，结果不代表真实数据服务容量。

## HTTP 与推送恢复

[独立传输测试](../examples/reliability/failure_test.go)通过自有单跳实现注入连接复位、一次尝试超时、短读、503 和 429。只在受控读取可重复且允许继续时重签，验证第二次成功。持续 503 最多发送三次，401、403、400 或无法分类的断网各一次即止。检查诊断、错误链与可打印续点不含测试令牌或内部游标。过期令牌显式刷新一次，撤权后不得再发送。切换来源是调用方另行授权的操作，续点错用时零请求，须从新查询开始。

[推送消费测试](../examples/reliability/push_test.go)在一条已确认消息后中断。第二次成功握手须重发回执及上一条确认位置，重新收到消息也不证明空档已经补齐。重新认证拒绝、限流和协议异常立即停止。持续超时在两次重连后退出，保留未闭合缺口。

[主线独立流程](ci.md)还从相同下载模块运行 [WebSocket 回环测试](../subscription/recovery_test.go)，包括心跳超时、重订、无权和取消。应用端不能为测试改写内置推送的远端地址。三组证据分列，均不会请求真实业务地址或测试服务商容量。

## 分页和资源回收

未设置上限时，来源可以连续返回空页并换用新游标，既没有重复游标，也没有可供判重的记录。独立消费程序在第 2048 次取页手动取消，已确认 2047 页、0 条记录，序列化续点达 190718 字节。请求仍未完成。时间和续点大小会随取页数增加。

在[分页测试](../stream_test.go)中，`WithPageLimit(32)` 让同类来源在 32 次取页后以 `ErrPageLimit` 停止。未确认日期仍是 2024-04-01 至 03 日，0 条记录，续点为 3390 字节。两组输入和游标不同，字节数仅用于说明规模。跨三个日窗口的另一组输入限制为两页，第一次确认到 02 日，再次从续点只读 03 日。恢复时必须先判断是否有业务进展，详见[续取规则](pagination.md)。

[反复取消](../stability_test.go)使用 3 个并发名额，每轮同时发起 9 项，等收到 3 份响应头后取消全部，重复 12 轮。传输禁用长连接以直接核对连接关闭。最后用同一客户端成功读取一次。独立执行该测试时记录如下。

| 指标 | 本机观察 |
| --- | --- |
| 取消 / 取消期间实际发送 / 最后成功 | 108 / 36 / 1 |
| 正文打开 / 关闭 | 37 / 37 |
| 结束时服务端活动连接 / 处理器 | 0 / 0 |
| 测试进程 goroutine 起止数 | 2 → 2 |

逐次检查取消错误、正文归还和诊断脱敏，检查汇总收发与回收计数。进程 goroutine 数受运行时和并行测试影响，只记录趋势。开发验证在 Darwin 限制出站 IP 连接、允许回环。断言覆盖假令牌、错误链和受控诊断，不能保证第三方适配器自己的日志会脱敏。

## 父任务取消时的额外发送

在 Go 1.27.2 运行全包竞态检测时，`TestRepeatedCancellation` 曾在第 8 轮累计发送 25 次，正文打开和关闭也各 25 次，预期均为 24 次。父任务取消后，部分取页请求先退出并归还名额，排队的另一个子任务此时可能还没收到取消通知。只看当前请求的 `ctx.Err()` 会放过这次发送。

[取消回归](../http_cancel_test.go)用受控上下文推迟向子任务传播取消，另外用真实截止时间检查 `WithoutCancel`。Go 1.23.6 在 `51cf3c9` 的原实现上复现了四种错误。退避结束时取消仍会再签名并发送，公开请求也会重发。签名过程中取消、父任务超时后用脱离取消的上下文请求，两者也都各发送 1 次并返回成功。

修复后，等待结束、签名和发送前还要核对分派时的父任务状态。取页退出会一并清除目标和查询父任务状态所需的引用。上述两种退避场景仅发送首次请求，后两种场景均为零发送。取消和截止分别保留 `context.Canceled` 和 `context.DeadlineExceeded`，见[传输约束](transport.md)。

本次在 Darwin/arm64 上通过 Go 1.23.6、1.27.2 的 `pure` 和 1.27.2 的 `race` 全包验证，Linux/amd64 仅交叉编译。

在 Darwin/arm64、Go 1.27.2 的回环沙箱运行以下命令。三档并发度各执行 20 次，原回环断言保持不变。共 720 轮取消、6480 项请求，取消轮内实际发送 2160 次。另有 60 次成功复用，合计 2220 份正文全部关闭。每次结束时活动连接和处理器均为 0，测试进程 goroutine 均为 2 → 2。这些计数只代表本机该组负载。

```sh
export GOWORK=off GONOPROXY=none GOPROXY=off GOTOOLCHAIN=local CGO_ENABLED=1
profile='(version 1) (allow default) (deny network-outbound (remote ip "*:*")) (allow network-outbound (remote ip "localhost:*"))'
/usr/bin/sandbox-exec -p "$profile" go test -mod=readonly -race -v -cpu=1,4,8 -count=20 \
    -run '^Test(RepeatedCancellation|HTTPDispatchCancellation|HTTPDetachedDeadline)$' .
```

## 故障定位

| 入口和故障 | 已核对的结果与处理 |
| --- | --- |
| `TestStreamResumeAtEveryBoundary`，固定 4 页的各页超时 | 分别在每个边界中断一次。每组总计 5 次取页，续取后 4 条唯一记录与连续读取相同。只保存已提交的续点 |
| `TestStreamStopsBeforeUnconfirmedPage`，游标失效、重复、截断或快照变更 | 两次调用后只确认第一页 2 条，未确认范围仍覆盖 04-01 至 04-03。按错误区分重新定位、补数据与更换快照。批量查询保留每个子请求的结果和失败 |
| [限流与传输](../http_retry_test.go)，连续 429 | 假时钟等待 250、500 毫秒，3 次后返回 `model.ErrRateLimited`。服务端要求等 120 秒而请求预算仅 30 秒时只发送 1 次。用 `HTTPError.Attempts` 和 `Exhausted` 定位。取消等待不会再发，暂时性读失败先关正文再重试 |
| [文件](../table/table_test.go)，坏列与超限 | 缺日期在表头报 `ErrHeader`，短行保留此前 1 行并报第 4 行第 3 列 `ErrWidth`。输入字节、行、单元格预算耗尽和 ZIP 展开超限报 `ErrLimit`，压缩包在预检失败时不交付数据 |
| [适配器契约](../examples/providercontract)，格式漂移与单源故障 | `TestDetectBrokenProvider` 识别失去契约的实现。检查期望列、版本和请求范围，按[多源策略](fallback.md)查看每次尝试，不把单源失败转换成完整空表 |

## 单次操作的本机测量

Apple M2 Pro，16 GiB，Darwin/arm64，Go 1.27.2，`GOMAXPROCS=4`，`CGO_ENABLED=0`。每种规模单独启动三次测试进程，每次一轮。耗时为最小值、中位和最大值，吞吐、累计分配字节和分配次数各取中位。RSS 取三个进程的最大驻留集峰值，按 1048576 字节换算为 MiB。它包含运行时和输入构造，排除编译。B/op 是计时区间内累计分配量，包含可能已回收的内存。

| 场景 / 规模 | 输入字节 | 耗时范围，毫秒 | 行/秒 | B/op | allocs/op | 峰值 RSS，MiB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Batch / 8 | 内存请求 | 1.15–1.20–1.47 | 425382 | 869312 | 17155 | 15.09 |
| Batch / 64 | 内存请求 | 8.54–8.77–9.36 | 467149 | 6615872 | 135027 | 18.72 |
| Batch / 512 | 内存请求 | 69.53–69.83–87.74 | 469223 | 52533784 | 1078005 | 22.63 |
| csv / 1000 | 24016 | 0.34–0.38–0.40 | 2608698 | 385056 | 4050 | 14.31 |
| csv / 10000 | 240016 | 3.51–3.77–3.84 | 2652432 | 4508272 | 40063 | 18.20 |
| csv / 100000 | 2400016 | 36.58–67.78–90.99 | 1475286 | 48108688 | 400080 | 51.70 |
| zip / 1000 | 2460 | 0.43–0.52–1.01 | 1917086 | 442608 | 4099 | 15.13 |
| zip / 10000 | 25019 | 5.42–9.47–12.40 | 1056464 | 4619360 | 40119 | 18.78 |
| zip / 100000 | 250993 | 61.25–68.94–110.58 | 1450527 | 48783568 | 400172 | 44.53 |

- `Batch` 的规模是独立请求数，每项 4 页，每页 16 条，共 512、4096 和 32768 条。计时包含内存提供方创建响应、键和摘要处理、排序和结果数量核对。另核对总取页次数。不含远端往返。
- CSV 和 ZIP 的规模是行数。构造代码、日期、价格三列，ZIP 只有一个 Deflate 压缩的 CSV。计时包括 `table.Read` 解压、解析、字段转换和行数核对，排除构造输入。没有用这些数字估算 XLS 或 XLSX。
- 10 万行 CSV 的三次耗时为 36.58 至 90.99 毫秒，ZIP 为 61.25 至 110.58 毫秒。单次运行存在波动，不能据此判断两种格式谁更快。小压缩包也要为展开数据和结果分配内存，按展开规模设[读取限制](files.md)。批次保留所有结果，大批量可分组消费，分页见[流式接口](pagination.md)。续点仍保留判重历史。

## 复现

在上述平台准备好依赖和工具链，从仓库根目录执行。下列命令只在私有临时目录生成测试程序和测量日志，退出时移除该目录。其他系统需要独立提供网络隔离和 RSS 测量方式。

```sh
set -eu
umask 077
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
export GOMAXPROCS=4 CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none
profile='(version 1) (allow default) (deny network-outbound (remote ip "*:*"))'
/usr/bin/sandbox-exec -p "$profile" go test -mod=readonly -c -o "$dir/base.test" .
for pattern in Batch/8 Batch/64 Batch/512 Table/csv/1000 Table/csv/10000 Table/csv/100000 Table/zip/1000 Table/zip/10000 Table/zip/100000
do
    for r in 1 2 3
    do
        file="$dir/$(echo "$pattern" | tr / -)-$r.log"
        /usr/bin/sandbox-exec -p "$profile" /usr/bin/time -l "$dir/base.test" \
            -test.run '^$' -test.bench "^Benchmark${pattern}$" \
            -test.benchtime=1x -test.benchmem -test.count=1 >"$file" 2>&1
        grep -E '^(Benchmark|.*maximum resident set size)' "$file"
    done
done
```

[测量代码](../stability_bench_test.go)定义实际负载。复现故障时按[本地验证](local-verification.md)执行 `pure` 和 `race`，或在允许回环的离线环境使用 `go test -v -run 'TestRepeatedCancellation|TestPageLimit|TestStream|TestHTTP' .` 查看单项记录。

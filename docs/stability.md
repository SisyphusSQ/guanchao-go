# 稳定性与性能基线

这些记录针对本次分页上限变更，基于 `1a10396` 的工作副本。使用本地脚本、假时钟、合成文件和回环 TLS 服务，不向第三方发起压力测试。按[本地构建与验证](local-verification.md)在 Darwin/arm64 上运行 Go 1.23.6、1.27.2 关闭 CGO 的测试和独立消费，另在 1.27.2 上运行竞态检测，均通过。Linux/amd64 只做了交叉编译。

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

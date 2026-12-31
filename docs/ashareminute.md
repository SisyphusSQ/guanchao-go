# 直接读取公开的 A 股一分钟历史快照

[`ashareminute`](../ashareminute) 与观潮共用一个 Go 模块。使用者在本机读取一只股票，查询原生 1 分钟记录或按交易时段合成 5、15、30、60 分钟。可按[所选上午或下午场次](minute-sessions.md)查询，在内存中复用同一数据。只有引入该包的路径才编译 [Parquet 读取依赖](file-dependencies.md#分钟档案)。

资料来自 neigezhu 发布的 [China A-Share Equities 1-Minute OHLCV](https://huggingface.co/datasets/neigezhu/china-a-share-1min-ohlcv/blob/main/README.md)（2026），固定[快照版本](https://huggingface.co/datasets/neigezhu/china-a-share-1min-ohlcv/commit/ba589a11534825044fe5a6b84838f50ba8d8d188)和第一版列定义。发布者允许下载研究，标注 Apache-2.0，说明经过多路分钟流对齐、交叉核对、去重和规范化，未公开底层供应商。不能据此推断交易所或上游逐项授权，也不能确认逐笔成交、个别交易边界或当时可见的历史版本。

仅限本人核实有权进行的非商业研究。先查看[服务条款](https://huggingface.co/terms-of-service)、[匿名访问限额](https://huggingface.co/docs/hub/rate-limits)和[准入条件](sources/admission.md)。不批量采集、建库、转发或绕过访问限制。项目只分发代码。模块不需要账号，不落盘行情，拒绝后直接停止。可参照[国家数据局关于自动化程序收集数据的政策解读](https://www.nda.gov.cn/sjj/zwgk/zcjd/0317/20260317163014624457168_pc.html)理解访问边界，具体权利仍须分别核实。

## 核对一个已检查的样本

在仓库根目录使用 Go 1.25.0 或更高版本。首次构建可能由 Go 下载模块依赖，命令默认不请求行情。

```sh
export GOWORK=off CGO_ENABLED=0
go run ./examples/publicminutes
```

先看[实查日期、证券身份、日历和量额差异](stock-bars.md#公开快照的分钟核对)。满足使用条件且确认示例数据口径后，从本机显式发起一次查询。

```sh
go run ./examples/publicminutes -research -symbol 000001.SZ
```

[示例](../examples/publicminutes/main.go)还可选择 `600519.SH` 或 `920002.BJ`，每次仅选一只。输出时间范围、来源类别、常规分钟和 09:30 的数量、缺口、首日早午场次、量额待核数量与逐段核对结果。北交所示例会显示部分覆盖，独立复算只用每段实际参与行，缺失整个窗口时不输出价格。命令不请求外部日线，不打印行情行。

## 用自己的日期和股票

应用导入 `github.com/SisyphusSQ/guanchao-go/v2/ashareminute`。调用前准备以下输入。

1. 核实人民币 A 股、场所、实际上市与代码沿革。适配器限制在[沪深候选代码段](../internal/ashare/code.go)和北交所 `920xxx`。不会从股票代码推断历史归属或把旧代码拼到新代码上。
2. 在该版本的 `metadata/coverage_by_instrument.csv` 核实单股路径及起止日，同时查看缺日分类和交易日历。标准文件位于 `data/stock_1m/{SH|SZ|BJ}/{六位代码}.parquet`。网页预览只含每只证券最早至多 64 行。快照总体覆盖 2010-01-04 至 2026-08-07 盘中，适配器可选上限为 2026-08-06，各股范围可能更窄。
3. `SHA256` 可留空。SDK 从 Hub 首跳确认 `X-Repo-Commit` 是固定提交，读取 `X-Linked-Etag` 中的 [LFS SHA-256](https://huggingface.co/docs/huggingface_hub/en/package_reference/file_download)，只在直接返回文件时也接受对应的 `ETag`。收到单股文件后逐字节核对摘要。无须手抄散列或另发查询。自行固定单件版本时，可像示例一样预先传入已核实的 64 位十六进制摘要。直返文件时，`ETag`、`X-Linked-Etag` 和手填摘要中提供的值必须一致。跳转响应的 `ETag` 可能只标识跳转本身，不参与文件校验。若手填了摘要且首跳没有文件摘要，仍核对正文。两种模式均拒绝冲突的版本声明。摘要只能核对文件身份，不能证明上游数据准确。
4. 提供同一场所的 [calendar.Calendar](calendar.md)，可以直接使用 [cn.Plan](cn-calendar.md)。区间内交易日按上海时间 09:30–11:30、13:00–15:00 两场分桶。该定义包含收盘阶段，不代表全程连续竞价。仅按证据在 `Halted` 中列出整日不应报行的停牌日及依据。临时场次不符时停止。使用个人研究用途 `admission.PersonalResearch`，可传入已停用相应路径的准入清单来关闭读取。

```go
c := ashareminute.NewClient(admission.Builtin())
s, err := c.Open(ctx, ashareminute.Request{
    ID: id, Dates: span,
    Calendar: cal, Halted: verifiedHalts, Use: admission.PersonalResearch,
})
if err != nil {
    return err
}
raw, err := s.QueryBars(ctx, span)
if err != nil {
    // 先看 raw.Result.Completeness、raw.Gaps 和 raw.Result.Failures。
    return err
}
hour, err := s.Aggregate(ctx, span, stock.Minute60)
if err != nil {
    return err
}
fmt.Println(len(s.At0930), len(s.Missing0930), len(raw.Result.Records), len(hour.Result.Records))
```

- `Open` 先按 `ashareminute / stock.bars / online / 1m` 和场所检查准入，再匿名获取一个完整文件。每个实例串行下载，起始间隔至少 1 秒，排队与网络合计最多 90 秒。只接受 Hub 直返或一次 302 跳转至[官方列明的 CDN](https://huggingface.co/docs/hub/datasets-downloading)中的 `us.aws.cdn.hf.co` 或 `us.gcp.cdn.hf.co`。两跳都使用 HTTPS，禁用环境代理，不读 Cookie、令牌或自定义凭据，不重试。文件上限 32 MiB。摘要不符返回 `ErrChecksum`，不会解码。访问被拒、超限或文件不存在分别检查 `model.ErrUnauthorized`、`model.ErrRateLimited`、`model.ErrNotCovered`。
- 解码时核对证券、交易所和时间列，保留所选范围。时间戳为不带时区的微秒钟面值，按来源的 Asia/Singapore 解释，在此期间与上海同为 UTC+8。以原始整数股和可往返还原 float64 的最短十进制表示量价，未复权，价格为元每股，金额为元。保留来源精度，金额不强制取整或修正到分。
- `At0930` 保留单列的时间和六项输入。`Missing0930` 列出应报日中未见该标签的日期。未知成交区间，不并入首分钟，也不据此推定集合竞价。常规分钟按样本的两组时间格点作右标签处理。解读依据与限制见[采样说明](stock-bars.md#公开快照的分钟核对)。
- 一个 `Snapshot` 可反复选取已加载范围内的子区间，均在内存中处理，不重新取文件。长时间范围宜分段查询以限制结果内存。原生 `raw` 与合成 `derived` 均为 `provisional`。缺行检查 `stock.ErrBarGap` 和 `Bar.Incomplete`。常规分钟不含单列记录，此适配器不由此推算周线、月线或全日量额。
- [契约测试](../ashareminute/contract_test.go)仅用自编 Parquet 和模拟 HTTP。在依赖齐备后，开发时可在根目录执行 `GOWORK=off GOPROXY=off CGO_ENABLED=0 go test ./ashareminute ./examples/publicminutes`。

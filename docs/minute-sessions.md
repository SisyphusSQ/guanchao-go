# 一分钟原始快照与场次核对

如需账户产品交付的五个周期，见[按历史交易日读取分钟线](minute-history.md)。

[ashareminute](ashareminute.md) 读取指定版本的一只股票，限获权的本人本机研究。原生数据只有 1 分钟，`QuerySession` 可在内存中读取一天的上午或下午，也可以按同一场次合成 5、15、30、60 分钟。不会补出缺报、用日线倒推分时，也不会把未定稿数据改为最终值。

## 选取场次

沿用 [Open 的证券、摘要和权限要求](ashareminute.md#用自己的日期和股票)。`Request.Calendar` 可以直接传入 [cn.Plan](cn-calendar.md) 返回的当期场所日历。v0.1.0 已支持的两个独立分桶仍可使用。以下代码从已打开的 `snapshot` 选取一天，`day` 必须在申请范围内。

```go
morning, err := snapshot.QuerySession(ctx, day, ashareminute.Morning, stock.Minute1)
if err != nil {
    return err
}
afternoon, err := snapshot.QuerySession(ctx, day, ashareminute.Afternoon, stock.Minute60)
if err != nil {
    return err
}
fmt.Println(morning.Result.Meta.Origin, afternoon.From, afternoon.Result.Meta.Origin)
```

- 取场所计划中 09:30–11:30 的连续交易和 13:00–14:57、14:57–15:00 的下午两段。下午最后三分钟属于收盘集合竞价时段，文件中的 15:00 仍为第二场最后一条右标签。午休不计入任何一根，盘后不在文件口径内。只接受已核实的常规时段，临时缩短、缺少场次或未知调整返回 `calendar.ErrSessions`，不修改调用方日历。
- `At0930` 仍只保留来源单列，`Missing0930` 另报缺日。该条的实际成交区间未核，不推定它就是开盘集合竞价。第一根常规 1 分钟结束于 09:31。上午两根 60 分钟分别止于 10:30、11:30，下午止于 14:00、15:00。
- 校验 `Result.Completeness`、`Result.Failures`、`Gaps`、`Inputs`、`Count` 与 `Incomplete`。部分分钟缺失时，有效窗口与 `stock.ErrBarGap` 可以并存。完全缺报的窗口没有价格。另一场缺口不会带入所选场次。单场查询在已知休市日或 `Halted` 指定的已确认整日停牌日返回 `calendar.ErrOutsideSession`。若申请打开的区间没有任何应报日，下载前即为 `model.ErrNotCovered`。
- 盘中临停须另外用[正式时段](stock-suspensions.md)核实。个别分钟缺报、零量或单列观察缺失都不足以证明停牌。不要把盘中事件填入整日排除表。
- `Result.Meta.Origin` 对原生 1 分钟为 `raw`，合成为 `derived`，`From` 均为 `stock.Minute1`。实际采集时间、来源和日期范围见 `Input`，场次时间见 `Window.Times`，来源标签见参与行。量价按不复权、股和元处理。未收到来源最终值标记，全部保留 `Provisional`。

[可运行示例](../examples/publicminutes/main.go)按右标签另行分组复算首开、最高、最低、末收、股数与金额。对有量且金额小于最低价乘股数或大于最高价乘股数的情况，单列待核数量，不更改数据。

## 2026-12-30 样本复核

上海时间 23:31，在 Darwin arm64 独立 Go 1.25.0 工程、本地替换、关闭 CGO，分别在内存中读取[同一固定版本](https://huggingface.co/datasets/neigezhu/china-a-share-1min-ohlcv/commit/ba589a11534825044fe5a6b84838f50ba8d8d188)的三个已核股票文件。每只各取一次并核对单件 SHA-256。以 SDK 原生行的十进制值重新分组，用有理数独立加总量额。下表的窗口数包含仅有部分输入的窗口，六项对照只针对实际参与值，不证明来源准确。

| 样本 | 09:30 与常规 1 分钟 | 5 / 15 / 30 / 60 分钟数 | 量额待核，单列及常规 |
| --- | --- | --- | --- |
| 600519.SH，2024-01-02 至 01-31 | 22、5,280 | 1,056 / 352 / 176 / 88 | 13、41 |
| 000001.SZ，同期 | 22、5,280 | 1,056 / 352 / 176 / 88 | 0、107 |
| 920002.BJ，2025-07-01 至 07-31 | 19、4,701 | 941 / 314 / 157 / 79，四档各有 1 个不完整窗口 | 12、217 |

三股分别核对了样本首日的早午两场，每场两根 60 分钟窗口。按档位合计 3,053、1,018、509、255 个窗口，4,835 窗按参与行复算六项均相符。原始文件的浮点数采用可往返十进制表示，低于分的金额精度保留。沪深北金额不是整分的记录分别为 0、54、2,795 条。沪深逐日汇总对照 MoneyTree 与 TickFlow，与[上次同窗对照](stock-bars.md#与同日原价日线对账)列出的六项匹配日数及差值范围一致。

### 北市的 819 个缺口

按[北交所 2025 年休市安排](https://www.bse.cn/important_news/200024437.html)，本次覆盖 23 个计划开市日。7 月 3、4、7 日各缺 240 条，8 日缺少 09:31 至 11:09 的 99 条，余下 141 条常规记录。四天都没有 09:30 单列。未指定全天停牌，SDK 返回部分结果。

按[北交所上市公告](https://www.bse.cn/issue_report_meeting/200021986.html)和[发行人公告](https://www.bse.cn/disclosure/2024/2024-12-16/95191d41dd8c455c9c9e9476de314786.pdf#page=1)核实，万达轴承以 920002 于 2024-05-30 上市，发行人民币普通股。另以 [MoneyTree 公开个股原价日线](https://money-tree.eyunzhu.com/api)做本机独立研究核对。该样本早于存量代码切换日，不扩展 [SDK 的北市日线历史范围](daily-batch.md#moneytree)。

- MoneyTree 在上述四个日期均有非零日量和日额。仅凭快照缺口不能确认停牌，也未核实当天具体缺失分钟内的成交。
- 其余 19 个完整日，含单列观察的六项与日线精确相等的天数依次为 7、2、3、0、8、0。排除单列后为 2、2、3、0、0、0。含单列的分钟汇总减日线，股数差为 −61,556 至 0 股，金额差为 −8,740,955.25 至 +1.21875 元。
- 成交口径、覆盖、精度及修订版本未逐一排除，缺口和量额差异原因仍待查。没有使用日线修正分钟值。

## 使用边界与恢复

[快照说明](https://huggingface.co/datasets/neigezhu/china-a-share-1min-ohlcv/blob/main/README.md)只定义原生 1 分钟。按[逐产品准入](sources/m2-access.csv)，固定快照限本机单股内存使用。[TickFlow 免费服务](https://docs.tickflow.org/zh-Hans/quickstart)不提供分钟周期。账号产品的原生 1、5、15、30、60 分钟须分别核实账户权益、起止日、市场和端点语义，没有自动启用。未完成个人服务器 L4 验收。须先取得允许本人后台使用的产品与明确权限，再在无本地替换的独立工程重查三地标的、午休、收盘阶段、缺报及对照差异。

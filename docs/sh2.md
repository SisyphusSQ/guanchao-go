# 沪市历史成交文件

持权账户的另一入口见[单券历史逐笔原报](sources/meoz-level2.md)，不复用本文件的成交分类。

<a id="sh2"></a>

## 适用范围与取得方式

[CIIS 历史数据简介](https://www.ciis.com.hk/hongkong/sc/historicaldata1/his_introduction/index.shtml)将[样本数据](https://www.ciis.com.hk/hongkong/sc/historicaldata1/sampledata/index.shtml)与付费产品分列。这里只核对合法取得且允许本人在本机作非商业研究的单日文件。调用者须独立确认文件版本、交易所、股票身份、币种和使用权。公开样本不能证明订阅权限。SDK 不自动下载、不开户、不代付，不内置行情原件，不开放服务器或定时获取。禁止转发或转售。完整历史、展示与持久留存须另核合同。

[stock/sh2](../stock/sh2) 按 [CIIS 手册 6.2.4、6.2.5、6.2.8](https://www.ciis.com.hk/hongkong/tc/uploadfiles/202605/20/2026052016514658582589.pdf#page=20) 和[上交所历史说明书 1.1.5 第 3.2.2 节](https://www.sseinfo.com/services/assortment/market/hqywwd/wdzsjk/c/10824356/files/4ddcd5a592f9429f9288b0d2cb0c9549.pdf#page=15)区分三个版本。单日无表头 XLSX 或 UTF-8 CSV，列序见[解码器](../stock/sh2/decode.go)，沿用 [table](../table) 的文件、工作表和解压预算。大于单次上限时停止，不截取前部冒充完整表。持有人可按已知边界自行提供授权分段，每段独立核对。

| 文件 | 布局及业务日 | 业务时刻、序号和通道 |
| --- | --- | --- |
| `sh2.Tick` | 旧竞价成交，12 列，含 BizIndex、SendingTime 的版本。支持 2021-12-01 至 2024-07-07 之间符合此布局的文件，实际供应期取决于授权产品 | TradeTime、TradeIndex、ChannelNo |
| `sh2.FpTradeTick` | 科创板盘后固定价格成交，10 列，支持 2023-06-01 起的三位金额版，只查 15:05 至 15:30 | DateTime、TradeIndex、TradeChannel |
| `sh2.StockTick` | 2023-11-27 起的 12 列竞价逐笔合并文件。只取 T，A、D、S 分别为新增、删除和状态消息，另计入 Other。合并消息流中的一条成交仍是单笔 | TickTime、TickIndex、ChannelNo |

原数为上海时间的 16 位或 17 位年月日时分秒及小数。科学计数法按十进制恢复存储值，`PrecisionUnknown` 保留保存前精度未证的事实。不能将发送时间替换为业务时间。只处理沪市人民币 A 股候选代码段，盘后限 688。场所后缀和代码段不能证明实际身份。竞价入口拦截 15:05 及以后的时刻，不能核实盘后时段。盘后表也不能覆盖普通交易。对所选日的实际开市、竞价、临停和区间边界须另有依据。

## 查询及核对

1. `sh2.Read(ctx, admission.PersonalResearch, input)` 在读取前检查用途。只有行级错误时保留可读行及 `model.ErrPartial`，用 `errors.As` 提取 `sh2.Issue` 的行号和字段。结构错误、文件超限和无有效数据分别检查原始错误和 `model.ErrNotCovered`。通过 `Counts()` 区分已读取行、可用成交、非成交消息、范围外证券及坏行，`Streams()` 只列有可读成交的证券与通道。
2. 调用 `file.Client(sh2.Config{...})` 指定一个已核实的 `Stream`、左闭右开 `Times`、已知缺口 `Gaps`、正数 `PageSize` 和依据编号 `Reference`。不确认的覆盖保留 `ConfirmedCoverage=false`，结果带 `sh2.ErrUnconfirmed`。核对盘后完整阶段时，右界要包含 15:30 本身，可在其后加一纳秒。以返回的版本窗口查询，版本包含布局、通道及输入和配置的摘要。换通道、文件版本、时段或口径后不沿用旧版本续点。
3. 选择 `sh2.Source`、`model.MethodFile`、`admission.PersonalResearch`。通过 `stock.QueryTradeDetails` 保留来源行序、同秒多笔、未解释方向及所有原始列 `Fields`。B、S 表示主动买、卖，其他保留未知。未给合并笔数则保持空缺，不从业务序号猜测。未知数量单位时只看原列，`Volume=nil` 并报告 `model.ErrUnitMismatch`。缺额为空值与缺失原因，不以价乘量补齐。
4. 确认原价为人民币元每股、金额为元。只有成交量单位已证才填 `VolumeUnit`。按股用 `model.UnitShare`，按手须同时提供 `model.UnitLot` 和实证的正整数 `SharesPerLot`。CIIS 手册第 24 页将合并文件 Qty 标为手，而上交所 1.1.5 表 3-13 标为股，不能以成交价和金额的比值直接推定某份历史文件的单位。依据不足时不开放 `stock.QueryTrades`。
5. 单位明确后另可用 `stock.QueryTrades` 和 `stock.Tick` 按源序号检查重放与冲突。单券筛选、非成交消息过滤都可能使源序号不连续。不要用本次首尾序号填 `Expected`，不要将 `Rows` 当作独立总数。`Complete` 只表示在所给依据下读完。不自动确认全天或市场范围，仍须用 [CompareTradeWindow](stock-intraday.md) 和独立同窗终态检查条数、股数及金额。价格、数量或金额的尾差不得以显示精度抹去。

[示例](../examples/sh2/main.go)默认用自编的同秒和稀疏通道序号演示，不访问网络。后一条仅在个人持有获权的 2023-06-01 盘后文件且核实指定身份后运行。另有原件按股依据时才传 `-shares-ref`。

```sh
go run ./examples/sh2
go run ./examples/sh2 -personal-research -file /private/path/FpTradeTick.xlsx -code 688593 -channel 103
```

## 文件样本验证

2026-12-31 在本人 Darwin arm64 设备使用独立 Go 1.25.0 工程，关闭 CGO，开发版通过本地替换引入。手动选择产品站的五份样本，在本机内存分别解析。盘后汇总第一次未在 60 秒内完整读入，只在单独获准后重新读取。五份样本均核对文件摘要，其中三份 2023 年文件与先前校验值相同。独立 ZIP/XML 解码对照 XLSX，按每页两笔读取。以下是证券和通道组合数，不代表全市场证券数。

| 日期与产品 | 读取及排除 | 可读序列和成交 | 同证券同通道同秒多笔组数 | 逐项相符的原始列 |
| --- | --- | --- | --- | --- |
| 2022-12-06 Tick | 3,000 条，排除 76 条范围外成交 | 666 组，2,924 笔 | 443 | 35,088 |
| 2024-07-04 StockTick | 1,001 条消息，459 条新增、173 条删除、9 条范围外成交 | 110 组，360 笔 | 58 | 4,320 |
| 2023-06-01 FpTradeTick | 通道 103 的 111 笔 | 44 组，111 笔 | 11 | 1,110 |

两个竞价片段缺少独立同窗总数与适用量纲依据，按原数验读。盘后另按股读取，111 笔序号及量额都同原始列一致。按代码排序后独立核对盘后逐笔、FpTradeSnap 终态和 SH1 Day 盘后列的精确有理数汇总摘要。526 条终态中 44 只成交，逐券笔数及股数相符，两份汇总金额相符。逐笔金额之和仍有[四处已记录的尾差](stock-intraday.md#科创板盘后固定价格成交)，按该差值复核后摘要一致。三位小数汇总相符，保留原始差异。同一发布方的资料不证明独立上游。

[DolphinDB 单日教材](stock-intraday.md#dolphindb-教学样本核查)只另核来源分笔。相同环境按授权单件读取 2013-01-04 的两只股票，000001.SZ 的 3,434 行含同秒双行 45 组，600519.SH 的 3,569 行没有重复秒。每行保留 28 列和成交笔数，两份均无真实源序号、明确粒度或同窗独立汇总，覆盖和汇总标记均为否。

相对 v0.1.0，新文件来源 `sh2` 为保留名，自定义来源如占用此名称须改名。已有分笔、逐笔和教材入口未改。沪市三日各为局部文件，深市只有教材，北市无可核样本。未验证持有正式多日成交产品、上游修订、全天完整性或服务器授权。正式验收仍需在有权环境对相同阶段、同一交易类型和确有独立汇总的多日资料核对。

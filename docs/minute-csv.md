# 用自备 CSV 核对股票分钟线

[读取器](../stock/minutecsv/read.go)只读一只沪深北股票、一个原生周期、同一口径的文件。支持 1、5、15、30、60 分钟。用 [QueryBars 和 Aggregate](stock-bars.md)分别查原生周期、按实际场次合成。列名相同不能证明来源、授权、原价、单位、时区或定稿状态。

已有合法 CSV 可按下文离线核对。另可用独立模块 [ashareminute](../adapters/ashareminute/README.md) 免注册直读公开研究快照的原生 1 分钟 Parquet。该快照额外保留 09:30 观察值，不能把 241 行直接作为下方的 240 根常规分钟输入。见[沪深北样本、缺口和金额差异](stock-bars.md#公开快照的分钟核对)。

## 单日离线核对

[命令行示例](../examples/minutebars/main.go)有意限定为一份已结束的交易日、人民币元每股、成交额为元、未复权、1 分钟数据，成交量可以是股或手。需核实来源按上海时间 09:30–11:30、13:00–15:00 两段各 120 分钟分桶。确认当日开市、个股交易状态及开收盘竞价的纳入规则。此处的分桶不表示市场全天都处于连续竞价阶段。

下例代码、日期和列格式仅示范参数，须换成自己有权使用且已核实的输入。默认无参数只显示提示。依赖已备齐时可断网执行。

```sh
CGO_ENABLED=0 GOWORK=off GOPROXY=off go run ./examples/minutebars \
  -confirmed -id CN:XSHE:stock:000001 -day 2024-01-02 \
  -layout zh -label end -volume lot -shares-per-lot 100 < minutes.csv
```

- `-volume share` 表示股，此时不传 `-shares-per-lot`。不能默认一手为 100 股。
- `-label end` 的首尾标签是 09:31、11:30 和 13:01、15:00。`-label start` 对应 09:30、11:29 和 13:00、14:59。仅在来源明示时选择。独立竞价行、午间预填、临时场次或停牌时请按实际情况另传日历与范围，不删行以凑足 240 根。
- 命令先按时间对齐原生分钟，再将合成结果与按顺序分组、用有理数复算的六项值逐段比较。完整输入应得到 240 根 `raw` 和 48、16、8、4 根 `derived`。只报告汇总，统一标为未定稿。这是同一份数据的内部核对，无法证明源端量额无误、成交未漏报或历史时点可见。
- 不足 240 根、重复或时段错位均报错。[自编输入测试](../examples/minutebars/main_test.go)覆盖两种标签、午休两侧的换价与换量、额外竞价行、缺行、重复。未计作真实股票分钟实证。

## 文件格式

| 参数与常量 | 列约定 |
| --- | --- |
| `zh` · `minutecsv.Chinese` | 按列名读时间、开盘、收盘、最高、最低、成交量、成交额。可另带均价、涨跌幅、涨跌额、振幅、换手率 |
| `en` · `minutecsv.English` | 按列名读 day、open、high、low、close、volume、amount |
| `split` · `minutecsv.Split` | 无表头，严格按日期、时刻、开、高、低、收、成交量、成交额八列。第一条就是数据 |

前两种表头精确匹配，列序可以变化，未知列、空列名和重复列名均拒绝。单标的文件没有证券代码列，需独立核对文件和证券身份。日期写成 `YYYY-MM-DD`，时刻写成 `HH:MM` 或 `HH:MM:00`，均用 `Asia/Shanghai`。有表头的时间列用一个空格连接日期和时刻。CSV 以逗号分隔，优先使用 UTF-8，可带 BOM。用库时还能显式指定 GBK 或 GB18030。沿用 [table](../table/table.go) 的输入和单元格限制。

```go
o := minutecsv.Options{
    ID: id, Dates: verifiedDates, Layout: minutecsv.English,
    Period: stock.Minute5, Label: stock.StartLabel,
    Basis: stock.Unadjusted, Status: stock.Provisional,
    Currency: model.CurrencyCNY, VolumeUnit: model.UnitShare,
    AmountUnit: model.UnitCurrency,
}
data, err := minutecsv.Read(input, o)
if err != nil {
    return err
}
src, err := stock.NewBarSource("own-minutes", data.Series)
if err != nil {
    return err
}
return src.Register(client)
```

- `Dates` 是独立核实的历史覆盖闭区间，不能用文件首尾的时间猜测。可用 `Version` 标识公开版次。若同一文件混合多只证券、不同口径、修订或定稿状态，须先按来源证据拆分。价格用明确币种主单位，成交额可另用同币种的分、千元等单位。体现在 `Bar.Inputs` 的原始值和换算规则与合成总量分开。
- 文件读取保留原顺序和精度。成功时 `data.Table.Rows[i]` 与 `data.Series.Rows[i]` 对应。附加指标留在原表，不作为换算或求和输入。出错时 `Series` 为空。`Table` 供排错，可能含私有记录，不要直接写日志。`model.ErrPartial` 仅表示底层表格已解出部分完整行。缺列、未知表头、非整分钟、日期越界、无效开盘或缺量额均拒绝。用 `errors.As` 检查 `*table.Error` 或量价校验的 `*stock.FieldError`。
- 查询选用 `Source: "own-minutes", Method: model.MethodCustom`。读取成功后仍需校验实际交易日历、缺口、重复和冲突。查询按交易场次对齐，合成须明确指定较细周期。分钟记录不替代分笔或逐笔。

## AKShare 的分钟来源

本次只研究 [AKShare 源码与软件许可](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/LICENSE)及公开文档，未运行 Python 或调用对应网页行情服务。文件格式兼容不授予上游数据使用权。

- [东财分钟实现](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_hist_em.py#L1039-L1164)分两路。1 分钟是近 5 个交易日的趋势数据，其他四档是可选复权口径的周期数据。[说明及样表](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/docs/data/stock/stock_quote.md#L1933-L2040)写明成交量为手，提示 1 分钟只有最近交易日有开盘价，其他日期以零表示。样表还单列 09:30。不得用上根收盘补开盘或按行号截成 240 根。[行情声明](https://about.eastmoney.com/home/legal)和[来源审查](sources/access.md#s04)没有为本项目提供匿名程序接入许可。
- [新浪分钟实现](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/stock/quote/stock_zh_a_sina.py#L467-L546)取前七列，复权日线获取失败时可能警告后返回原价。请求参数不足以证明导出价格的实际口径。[字段说明](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/docs/data/stock/stock_quote.md#L1875-L1904)没有逐列确认股手、金额单位及时间标签方向。[新浪财经协议第 6、10 条](https://finance.sina.com.cn/roll/2021-05-12/doc-ikmxzfmm2033220.shtml)限制未经许可的复制与程序获取。

## 公开教材中的差异

2026-12-30 在仓库外按 [DolphinDB 教程](https://github.com/dolphindb/Tutorials_CN/blob/7be8d643a571f92b66d43a0b3f07aded1b9ed56f/functional_programming_cases.md#L62-L68)核对其配套教学 CSV，见[教材许可](https://github.com/dolphindb/Tutorials_CN/blob/7be8d643a571f92b66d43a0b3f07aded1b9ed56f/License.txt)。只记录一致性结果，不提供真实证券行情授权推断或分发。文件为 000001.SZ，2018 年 1 月 2 至 30 日共 21 天 5,040 行。上海时区与文件中的毫秒时刻相符，每日两段各 120 行，09:31–11:30、13:01–15:00。可参照[深交所当年休市安排](https://www.szse.cn/disclosure/notice/general/t20171222_502255.html)。

按成交量为股、金额为元的假设，逐日取首开、最高、最低、末收并合计量额，与 [MoneyTree 原价日线](moneytree.md)核对。按开、高、低、收、量、额顺序，完全相符的天数分别为 **7、9、13、21、0、0**。四价同日相符共 3 天。所有日子的分钟合计量额均小于日线。另有 121 行正量记录的金额除以股数后落在该行高低价之外。

再用“日线额减分钟总额”减去“日线开盘价乘以缺少的股数”，21 天残差均非零，绝对值为 0.01 至 0.94 元。不能据此判定缺额来自开盘竞价或反向补出成交。日线也不是当年定稿证明。教材未明确价格复权、标签方向和竞价口径，尚缺适用的来源与用途证明，**不作为原生分钟验收样本**。

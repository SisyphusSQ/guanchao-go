# 沪深港通原报、持仓与可见时间

先确认资料是交易所统计、发行人公告、供应商原报还是估算。汇总成交金额、逐券成交额、额度余额、持有数量分别建序列。持有量是截面，期间成交是流量。持股差额、额度变动和估算都不能替代原报净买入。

## 公开披露与自有档案

`flow.Channel.Disclosure(day)` 返回该日的制度边界。沪股通和深股通目标为沪深两所，时区 `Asia/Shanghai`。港股通（沪）和港股通（深）目标同为香港联交所，时区 `Asia/Hong_Kong`。查询业务开通前日期返回 `flow.ErrConnectField`。该函数不证明证券入选、当日开市、来源有记录或届时已经可见，也不承诺业务开通时就有各字段历史。

- 北向盘中成交统计从 2024-05-13 起调整。2024-08-19 起北向日度成交总额仍可披露，通道买卖方向不再按原样公布。持股转为上季末截面，按沪、深各自通道下一季度的第 5 个交易日安排披露。参见[港交所分阶段实施通知](https://www.hkex.com.hk/-/media/HKEX-Market/Services/Circulars-and-Notices/Participant-and-Members-Circulars/HKSCC/2024/cc_HKSCC_NOM_217_2024.pdf)、[上交所公告](https://www.sse.com.cn/lawandrules/sselawsrules2025/global/hkexsc/c/c_20250613_10781806.shtml)、[深交所公告](https://www.szse.cn/szhk/hkbussiness/news/t20240726_608353.html)和[港交所北向持股查询说明](https://www3.hkexnews.hk/sdw/search/mutualmarket_c.aspx)。
- 南向仍分别保留沪、深通道的盘后方向统计、持有量。相同港股在两条路径各有一行时，按通道区分。交易所的收市后披露安排、供应商可取得日、实际采集时刻彼此独立。
- 用已有权限的版本化记录建立 `flow.NewConnectSource`。对个人服务器明确选 `RegisterFor(client, guanchao.Server|guanchao.Scheduled)`，并匹配客户端环境。调用 [`QueryConnect`](flow-connect.md#互联互通)，把统计截止日放在 `Point.Date`，把该版实际发布证据放在 `Evidence.Published`。仅知日期时，当日给出 `model.ErrTimeUncertain`，至当地次日才确定可见。严格核北向季报的最早披露日需提供相应通道 `NorthCalendar`。普通市场日历和推算出的第 5 日都不能替代发布证据。
- 通过 `Expected` 对照有依据的观察点。`Result.Records` 与 `Gaps` 可同时有值。缺项、尚未披露或停止披露的记录不能补零，不沿用历史值。即使有两期持股也不自动生成持股增减、买卖量或净买入。

<a id="quantsonar"></a>
## QuantSonar 个人研究原报

2026-12-31 核对[接口说明](https://quantsonar.com/docs)、[产品清单](https://quantsonar.com/capabilities)和 [OpenAPI](https://quantsonar.com/openapi.json)。三个产品均要求已具备相应 PRO 或更高权限。按[本人研究准入、额度和留存边界](sources/quantsonar.md#quantsonar)逐项核对产品、用途及实际运行环境。只读直连，不自动购买或试用，不共享、转售或推定取得存储和对外展示权。单实例单并发，仅 PRO 产品按每分钟 200 次控制间隔。账户更紧的限额另配 `Config.Windows`，多个实例共用额度。没有 Key、Key 过期、401、403、429 时停止，不续发探测。

| 产品与查询 | 原报字段 | 不能据此确定的内容 |
| --- | --- | --- |
| `ConnectFundsEndpoint`，`moneyflow-hsgt`，跨市场标签 `CN_HK` | `hgt_ss/hgt_sz` 对应 `ShanghaiNorth/ShenzhenNorth`，`ggt_ss/ggt_sz` 对应 `ShanghaiSouth/ShenzhenSouth`，`north_money/south_money` 对应 `NorthMoney/SouthMoney` | 六列分别保留十进制原数。金额单位、币种、方向定义、是否估算和汇总关系未核。不按净买入、人民币或万元换算，不用加总核平 |
| `NorthboundHoldingsEndpoint`，`northbound-holdings` | 单只沪深股票。按目标 ID 构造带后缀原码，`Symbol` 请求字段留空。只接受与目标匹配的 `SH/SZ` 通道回显 | 文档没有枚举北向 `exchange` 的全部取值，其他口径报协议缺口。历史日值与新制低频披露不能连成每日序列 |
| `SouthboundHoldingsEndpoint`，`southbound-holdings` | 单只 `HK:XHKG` 股票。明确传入已核实的五位原码或相同五位加 `.HK`，原样匹配。回显 `exchange=SH/SZ` 标记沪、深通道 | 产品注明滞后一个交易日。不能由此推断具体发布时间。两种原码写法均须调用方单独核实，不自动尝试另一种 |

- 每次对 `/v1/flows/` 下所选产品发一次 GET。单日用 `trade_date`，日期闭区间用 `start_date` 和 `end_date`。持仓另传 `symbol`。不批量查询股票，不自动扩窗。先核证券身份、历史代码和通道资格，不接受北交所及 ETF。范围以日期标签为准，目录中的 `day` 表示时间精度，不承诺每个交易日有值。
- 持仓逐条保留证券、名称、交易所原码和通道制度 `Disclosure`。`vol` 是股，`ratio` 是百分数，分母未核。缺列或非法值留 nil，持仓数值显式 null 为 `MissingEmpty`。资金表缺失、null 或非法值均留 nil。失败范围标出对应列。原报零与缺失分开。资金列在通道开通前即使报零，也同时标记 `flow.ErrConnectField`。不同列、通道和日期之间不补数。
- `TradeDate` 仅取交易日标签。没有证据证明它就是持股统计截止日或实际披露日。`Meta.Collected` 只表示采集时间。保留可用原报，同时给出 `Partial`、`model.ErrTimeUncertain` 和 `quantsonar.ErrConnectBasis`。不直接转入 `flow.Official`。没有完整性或可见性保证，不能用于严格历史选版。
- 空数组按 `NotCovered` 处理。日期越界、证券不符、通道冲突按行报错。同日同通道多行保留并标 `guanchao.ErrKeyConflict`。无分页协议，达到通用较低的 6000 行上限时标 `guanchao.ErrTruncated`，需核权后人工缩小范围。读结果时同时检查错误、失败范围和有效行。

## 调用与复核

[示例](../examples/connectreports/main.go)默认离线查看制度和自有档案。以下三个参数组合只检查注册及范围，不出站。

```sh
go run ./examples/connectreports
go run ./examples/connectreports -product funds -server
go run ./examples/connectreports -product north -code 601288 -venue XSHG
go run ./examples/connectreports -product south -code 00700 -venue XHKG -symbol 00700
```

要做已获权的直连，先核实实际用途和额度，按环境设置 `-server`、`-scheduled`。用环境变量 `QUANTSONAR_TOKEN` 和显式 `-online`，用 `-start`、`-end` 指定已覆盖范围。示例只打印状态和条数。个人服务器非交互复核需独立 Go 工程无本地替换，按实测记录版本、样本、时段、差异和失败范围。当前缺本人 PRO 权限，真实返回的编码、字段口径、日期覆盖和服务器可用性尚未核实。

公开资料可单独复算，不能代替供应商实测。

- [港交所 2014-11-17 首日摘要](https://www.hkex.com.hk/chi/newsconsul/hkexnews/2014/Documents/174_Highlights_c.pdf#page=1)分别列出额度与成交，沪股通额度余额为零而成交为人民币 12,082 百万元。[2016-12-05 四通道摘要](https://www.hkex.com.hk/-/media/HKEX-Market/News/News-Release/2016/161205news/1612052news.pdf#page=1)中南向上海、深圳分别为港币 4,427 和 923 百万元。只能在同币同口径下验算合计。
- [上交所统计年鉴 2026 卷](https://www.sse.com.cn/aboutus/publication/yearly/documents/c/10840350/files/df13c56c39b14f8f8c3f89b6cadd7f13.pdf#page=15)列有 2023、2024、2025 年沪股通交易金额。按年度保留，不从年值分配到日。
- 农行 [2024 年三季报](https://www.hkexnews.hk/listedco/listconews/sehk/2024/1030/2024103000247_c.pdf#page=3)和 [2025 年三季报](https://www1.hkexnews.hk/listedco/listconews/sehk/2025/1030/2025103000410_c.pdf#page=3)在股东表及注 2 明示沪股通 A 股持有量。按各自 9 月末截面和 10 月 30 日该版发布日核对。H 股代理人行另列，不合并。这两版的公布日期不代表交易所首次披露日期。

# <a id="taifex"></a>台湾期交所黄金和布兰特原油日表

## 使用条件

2026-12-31 复核[开放资料集 11319](https://data.gov.tw/dataset/11319)、[交易所 OAS 1.0.0](https://openapi.taifex.com.tw/swagger.json)和[网站使用条款](https://www.taifex.com.tw/cht/edu/userTerms)。网站条款第一条说明继续使用的含义，第三条区分授权给政府开放平台的资料与其他网站内容。只接入 `GET https://openapi.taifex.com.tw/v1/DailyMarketReportFut` 的 JSON 日表。其他资料、交易网站、分笔和行情转发不在本路径内。

- 由本人先核对并接受当前网站条款和[政府資料開放授權條款第 1 版](https://data.gov.tw/license)，核实个人非商业研究及实际运行环境。未确认时不传 `TermsConfirmed`，构造客户端返回 `model.ErrUnauthorized`。传入该值表示此前已确认，SDK 不代为接受。条款变化后先重新核实。
- 使用原报与衍生结果时保留显名声明。提供机关为金融監督管理委員會證券期貨局，原始发布者为臺灣期貨交易所。标明交易日期所属年份、资料名称「期貨每日交易行情」、[编号 11319](https://data.gov.tw/dataset/11319)和适用的发布版本。该开放资料依[政府資料開放授權條款第 1 版](https://data.gov.tw/license)公开，使用者须遵守该条款的各项规定。此处摘取指定合约，调整日期格式和数值类型，未改算价格。OAS 版本只说明接口，不证明表内各行的修订版本。资料未提供版次时须明示，不能拿编号代替版本。不要声称发布者认可本 SDK。
- 目录列为免费，接口没有账户或查询参数。只按域名访问，使用者提供可信传输，不随请求携带凭据、浏览器信息或签名。未查明公开配额。同一客户端串行，最小间隔一分钟，跨进程统一协调。按日表的发布节奏低频调用，不轮询，不转发，不持续建库。拒权、限流、超时和协议变化均交由调用方处理，不自动重试或换源。目录标示更新频率为每月，不能由接口名称推断实际日期或时延。
- `taifex / TW / TAIFEX / future / commodity.daily_report / day / online` 支持本人 `Local`、`Server` 和 `Scheduled`。`Selection.Use` 须为 `admission.PersonalResearch`，不允许 `Offline`。退回时停止登记和请求该产品，保留已有记录的出处，不能用其他市场的同名合约补缺。

## 按月和时段取数

[示例](../../examples/taifex/main.go)运行 `CGO_ENABLED=0 go run ./examples/taifex` 只打印提示。本人已确认条款并核对目标月份后，显式传 `-terms-confirmed -online` 和 `-gold YYYYMM`、`-brent YYYYMM` 中至少一项。一次取得日表后按 `Query.Keys` 选择明确的月份与时段，不按持仓量选主力，不拼接跨月价差。示例会同时请求一般和盘后两类记录，可以只指定一个 `Key` 调用 `taifex.DailyEndpoint()`。

| 产品和报价 | 合约单位 | 一般及盘后时段，Asia/Taipei | 到期边界 |
| --- | --- | --- | --- |
| [GDF 黄金](https://www.taifex.com.tw/cht/2/gDF)，USD/金衡盎司 | 每口 1 金衡盎司 | 08:45–16:15，17:25–次日 05:00 | 偶数月，到期月最后一个营业日前第二个营业日为最后交易日，当日到期合约没有盘后场 |
| [BRF 布兰特原油](https://www.taifex.com.tw/cht/2/bRF)，TWD/桶 | 每口 200 桶 | 08:45–13:45，15:00–次日 05:00 | 按 ICE 欧洲同月合约最后交易时间及调整公告，到期盘后可能于台北 02:30 或 03:30 截止 |

- `Contract`、`ContractMonth(Week)`、`TradingSession` 和 `Date` 共同定位一行。`Day` 使用交易所日期。[盘后归属](https://www.taifex.com.tw/cht/4/aHIntroduction)按下一一般交易日处理，不能从本机自然日推导。时段仅帮助解释，不据此生成日历、最后交易日、停市、结算日或成交时刻。报价日与合约月份分开，交割月不是到期日。日表不提供撮合时刻、完整挂牌清单和行级发布时间。
- `Open`、`High`、`Low`、`Last` 分别是场内开高低和最后成交，未单列正式收盘价。`SettlementPrice` 是每日结算，通常使用一般时段收盘前一分钟内成交的量加权均价，无成交时适用交易所另定规则，不能用最后成交补算。到期最后结算另有规则，不在此字段中。`Volume` 与 `OpenInterest` 为合约口数。不要叠加口径可能重叠的量与部位。`Meta.Collected` 为接收时间，`Delay` 未知。
- 明确为零的量保留原值。零量时成交价、盘后结算和未平仓列可为空，`Number` 为空且 `Missing` 区分空白和占位。缺列或格式错误使字段指针为空。缺请求场次、缺必要值、损坏或重复行按 `Failures` 报告，其余可读记录保留。重复身份不选任一行。数组内重复键或非对象的单行报解析错误，保留其他无冲突的记录。整份 JSON 截断、格式损坏或媒体类型不符时不返回任何记录。无符合条件的记录不能证明休市。有效结果也只限指定的日表行，不证明其他交割月或历史区间。
- 2026 年 12 月 31 日在本人服务器读取日表。08:31 旧版已收到 HTTP 200，因媒体类型未交付记录。08:34 单次核对确认响应标为 `application/octet-stream`，独立解析得到 JSON 数组。两次各见 2,192 行，原始字节的 UTF-8 合法性尚待新客户端验证。日表读取仅在此产品允许 `application/json` 与上述下载类型，仍要求 UTF-8、完整 JSON 数组和逐行校验。不能从下载类型推定文件格式或放宽其他来源。

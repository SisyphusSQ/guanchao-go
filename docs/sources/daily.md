# 沪深股票未复权日线的选型与验收

2026-12-30 更新。M1 选择**免费、免开户、免注册**的未复权历史日线。用户用自己的 Go 程序直连并在本机核对，观潮不托管账户、不提供数据中转、行情下载站或集中服务。账户型接口和专有格式保留各自的适配代码与限制。

## 主路径

| 环节 | 选择与依据 | 能核对什么 |
| --- | --- | --- |
| 在线日线 | [MoneyTree 匿名 API](https://money-tree.eyunzhu.com/api)，见[使用范围](access.md#moneytree) | 仅已核人民币沪深 A 股。按证券读取历史原价，或按交易日期加载截面。成交量按 100 股一手，成交额按千元，不含盘后。缺额须保留缺失失败。 |
| 断网文件 | [CIIS 官网](https://www.ciis.com.hk/)历史数据的 SH1 Day 展示样本，见[本地条件](access.md#sh1) | 用户自备原始日终文件。核验沪市主板 A 股、原始日期、OHLC、股数与元。盘后专列单独核对，不能重复累加。 |
| 双侧核验 | [上交所休市安排](https://www.sse.com.cn/disclosure/dealinstruc/closed/c/c_20221227_5714459.shtml)与双方重叠日期 | 选 2023-06-01，上海时区，按完整证券身份逐日对齐。文件为单日节选，不以缺席推断停牌、休市或零成交。 |

选择依据是公开的程序化访问说明、个人研究范围和可独立取得的文件。MoneyTree 没有逐行披露上游，不能推断最终数据血缘独立。CIIS 文件与在线请求是两个独立取得的输入，同站导出的两份 CSV 不满足这一条件。两条路径只处理个人有权使用的材料，禁止自动换源。新的市场、商业用途、转载和数据服务须另行核实。

[实样结果和复现步骤](../reconciliation.md)包含深圳按证券、按日截面的查询及上海 904 只股票的单日交集。记录按取数时点解释，不作为未来返回的保证。

### 验收办法

1. 以公开基础列表或独立可靠的证券资料确认交易场所、身份和币种。基础列表不代表历史股票池。显式指定来源和 `admission.PersonalResearch`。不得默认同意用途。
2. 在外部 Go 模块查询深市 2024 年 1 月的 22 个已核交易日，抽查原文和换算值。按证券取得的是一份整表，不宣称远端分页。另以已核相邻交易日分片跨页，逐页检查归属、日期、缺口和重复。按 IP 统筹 5 次/分钟、50 次/小时、200 次/天签发预算，不能故意用尽配额。
3. 取同一份沪市日终文件，在断网和普通环境中读取。核对实际记录、行号、字段和损坏诊断。对账前逐项核查交易日、版本、单位、复权、盘后口径。保留精确差额，只将有证据支持的表示精度差异单列。没有定稿标记时仅核对本次历史快照。
4. 区分未确认用途、无权、限额、签发失败、下载失败和格式变化。拒权和截断测试使用合成输入，不用模拟结果代替真实成功路径。证据只记脱敏范围、时间、来源、版本、条数及差异摘要。

## 其他免注册周期

[TickFlow 研究模式](access.md#tickflow)提供沪深人民币 A 股 2024 年起的未复权日线和完整历史周月线。每次显式指定证券和用途。日线成交量按手、金额按元，不能照搬 MoneyTree 的千元单位。见[同源合成与跨源差异](../stock-bars.md#不同来源的量额差异)。该路径不替换 2023 年 SH1 样本的对账来源。

## 可选扩展与候选

[Longbridge](../longbridge.md) 与 [通达信](../tdx.md) 分别要求账号权益和外部读档权。未完成真实验证，继续保持待核，不作为 M1 主路径条件。以下为 2026-12-29 对原候选的审查。

### 长桥的接入依据

| 要核对的问题 | 证据和决定 |
|---|---|
| 可否提供公开客户端 | [开发者 SDK 目录](https://open.longbridge.com/zh-CN/sdk) 指向[官方 Go 客户端](https://github.com/longbridge/openapi-go/tree/db61dc6d295f277fe6fef3c9b979ba66fe8075df)，软件有 [Apache-2.0](https://github.com/longbridge/openapi-go/blob/db61dc6d295f277fe6fef3c9b979ba66fe8075df/LICENSE-APACHE) 和 [MIT](https://github.com/longbridge/openapi-go/blob/db61dc6d295f277fe6fef3c9b979ba66fe8075df/LICENSE-MIT) 许可。平台同时提供[直接集成规范](https://open.longbridge.com/zh-CN/docs/api)与[该 HTTP 接口定义](https://open.longbridge.com/zh-CN/docs/api/list_history_candlesticks)。观潮按文档独立实现 Go 适配，仅公开自己的程序，不复制上游代码、文档、标识素材和行情样本。 |
| 谁能程序化调用 | [开通与频率说明](https://open.longbridge.com/zh-CN/docs)、[权限说明](https://open.longbridge.com/zh-CN/docs/quote/overview)和[账户差异](https://open.longbridge.com/zh-CN/docs/qa/general)要求核实账户所属地区、OpenAPI 资格、令牌和具体证券权限。App 端可见不证明 OpenAPI 可用。账号持有人自行确认其适用协议、用途和权限，不能使用他人凭据。 |
| 可以保存和发布什么 | 软件许可不授权行情内容。[新加坡平台条款](https://longbridge.com/sg/zh-CN/support/topics/us-trade/user-agreement)对材料使用、存储和分发有限制，其他地区另核。默认不持久化、不公开响应，不将受限行情用于仓库快照、日志或样例。仅在用户有权在本地核对时处理，对外保存不含原值和账号的执行摘要。 |
| 费用和额度 | [定价](https://open.longbridge.com/zh-CN/pricing)与[历史 K 线限制](https://open.longbridge.com/zh-CN/docs/quote/pull/history-candlestick)区分接口和行情权益。基础历史接口标为免费，仍要求账号权限。开户档每自然月 100 只标的，同一标的月内重复请求计一次，更高档看实际账户。历史 K 线每 30 秒最多 60 次，同时遵守行情总限额每秒 10 次、并发至多 5 个和账户更严限制。 |

### 适配边界

1. 只读行情。用户按[官方凭据指引](https://open.longbridge.com/zh-CN/docs/getting-started)准备本人已授权凭据。新集成优先由应用提供有效 OAuth 令牌，旧版 API Key 模式按接口说明使用专属凭据和签名。两种令牌不能互换。只向该地区的官方 HTTPS 地址传递凭据，不在命令行、仓库或错误文本中记录。不能用模拟账户的开关证明数据源或权限。
2. 调用 `POST /v1/quote/history-candlesticks`，按场所映射 `.SH`、`.SZ`。请求 `period=1000`、`adjust_type=0`、`query_type=2`、`trade_session=0`。用交易所本地日期填 `date_request.start_date` 和 `end_date`，格式为 YYYYMMDD。文档标示 A 股日线历史从 1999-11 起，个股实际可用期另核。
3. 服务端双端日期同时指定时最多返回靠近结束日的 1000 根。按不超过 1000 个自然日的闭区间拆分，下一段从前一段结束日的次日开始。逐页核对标识、时段、交易日、范围、次序、缺口和重复。不得以有返回值证明全量覆盖。无行情、无权、频率限制和月度额度耗尽分别识别，参见接口文档的 301603、301604、301606、301607。
4. 价格和成交额用十进制原文解析。时间戳和成交量的 HTTP 表示为整数字符串，保留源值，以交易所时区校对业务日期。历史接口列出 `volume` 和 `turnover`，未在字段定义中明确每种产品的股手倍率和金额缩放。上线前用获准的规格或明确标注单位的原始对照确认股数、币种、元及缩放。缺换算依据时暴露限制，不乘默认手数或猜测单位。

## 备选渠道逐项核对

| 候选 | 范围、未复权模式与历史 | 身份、价格、频率 | 本次不启用的依据 |
|---|---|---|---|
| Tushare Pro | [A 股 daily](https://tushare.pro/document/2?doc_id=27) 为未复权 OHLC，停牌无行，量为手、额为千元，盘后另列。[权限表](https://tushare.pro/document/1?doc_id=108)列全部历史。 | [HTTP 文档](https://tushare.pro/document/1?doc_id=130)要求个人 token。[积分表](https://tushare.pro/document/1?doc_id=290)的 120 积分试用档为 50 次/分钟、8000 次/日。日线页另列 5000 积分档 500 次/分钟、每次 6000 条。 | [用户协议](https://tushare.pro/document/1?doc_id=409)第五部分第 1 项第 5 款限制未获许可的第三方软件。[付费服务协议](https://tushare.pro/document/1?doc_id=405)另限个人用途。需补足第三方开源客户端接入许可和样本核对范围。 |
| 麦蕊智数 | [沪深历史分时交易](https://www.mairuiapi.com/hsdata)按 `d/n` 取未复权日线，未给日期时为全部历史。提供 OHLC、量、额、停牌标志，需独立核对量额单位和品种实际起点。 | [接入说明](https://www.mairui.club/linkmeans)按证书和套餐区分。接口页列常规档 300 次/分钟，体验或包月 1000、包年 3000、钻石 6000。具体费用和余额依证书确认。 | [官方 Go SDK](https://www.mairuiapi.com/sdk) 的 [MIT 许可](https://github.com/MaiRuiApi/mairui-go/blob/main/LICENSE)支持按许可分发软件。[服务条款](https://mairui.club/legal)第 1.1、2.1 和 6 节另限证书、本人使用、转交接口和集成授权。免费证书范围、独立持证用户通过第三方封装接入及对账用途待核。 |
| BaoStock | [K 线说明](https://www.baostock.com/mainContent?file=stockKData.md)列沪深历史行情，日线 `adjustflag=3`，量为股、额为元。停牌可返回前收价格和零量额。按证券核对历史起点。 | [官方 API](https://baostock.com/mainContent?file=pythonAPI.md)使用登录会话，普通通道按[访问规则](https://www.baostock.com/blacklist)每日不超 5 万次且不并发。高速通道另计。 | [免责声明](https://www.baostock.com/disclaimer)对网站内容有限制。尚无足以确认可公开提供独立 Go 协议实现、授权留存与使用实样的依据。不能将 Python 客户端或非官方实现视为获准的纯 Go 路径。 |

### 可选扩展的恢复条件

若未来单独核验长桥与通达信，需由持有人准备有效账户、标的权益、量额规格与允许本地处理的同区间原件。先核对地区与授权范围，再独立验证鉴权、历史分段、日期、换算及差异。原有测试和拒绝原因仍可查阅，匿名日线的结果不能转作这两条路径的证据。

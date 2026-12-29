# 沪深股票未复权日线的选型与验收

核对日期为 2026-12-29。下列判断限于由用户本人在本机运行公开客户端，直连其已获准使用的历史行情服务。不提供中转、账户共享或数据分发。项目不代开通账号、接受协议、购买行情或发起交易。

## 决定

首选 **Longbridge OpenAPI 历史 K 线**，范围限于用户具备行情权限的沪深 A 股。接受这个方案作为适配开发依据。线上调用和文件对账尚未验收，不列为已验证来源。北交所及其他市场不在本次选择内。

没有获准的自动备用渠道。只请求显式选择且满足准入条件的路径。遇到凭据、权限、限频、覆盖或解析问题，返回对应原因和已覆盖范围。禁止悄悄换源、换复权类型或以聚合结果顶替。

### 为什么可以开发，怎样才可以使用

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

## 真实验收步骤与恢复条件

[本人准备项和已核日历](../reconciliation.md#免费渠道与本人准备项)区分基础行情、历史权限和第三方离线读档权。深市候选月份的场所日历已核，其余两条正式路径仍待准入。

1. 在有权限的独立 Go 工程中，确认目标账号能读取历史行情且允许本地比对。准备合法自备并获准解析的沪深未复权盘后文件和同区间交易日历。记录文件版本、覆盖和单位依据，原件保存在仓库外。没有账号、可用区间或对账权限时暂停相应验证。
2. 首组候选为深市股票 `000001.SZ` 和沪市股票 `600000.SH`，区间为 2024-01-02 至 2024-01-31，按 Asia/Shanghai 解释。先确认本地文件和账号均覆盖。测试时限制单段为 7 个自然日以实际跨段取数，复核首末日、分界日和中间样本。若这两只不在授权范围，用双方都有权限且有交易的证券重定范围并留痕。
3. 以市场、场所、证券类型、代码和交易日做连接。比较 OHLC、股数、成交额，按各自记录精度识别可解释的舍入。停牌、休市、缺行、重复、超界、错单位、错复权和实质冲突分别记录。禁止填零或以前收覆盖缺行。独立验证失效令牌、无权限、超额和不完整页的诊断，不人为耗尽真实额度。
4. 记录脱敏的接口版本、账户权限类别、时间、范围、条数、缺口、单位证据和差异结论。仅有合成样本或只读过文档均不能通过真实验收。协议、接口、计量口径、地区或账户权限变化时重新核对对应路径。

尚未获得获准的在线验收账户与可配对的本地样本，未执行真实查询或对账。

# 注册、专用授权和付费来源

本页保留调查时的条件和证据。按具体版本选源时先核对[当前实现与缺口](../capabilities/m2-coverage.md)、[产品许可](m2-access.csv)及[实测日期与范围](m2-quality.csv)。

2026-12-30（上海） · TOO-940 · [按能力反查](m2-data.csv) · [免注册路径](m2-free.md)

**先选能在本人服务器运行且满足时效的产品，再比较价格。** 例如，沪深北日线可以先查免注册来源，盘中少量快照可核注册免费的 TickFlow，持续推送要另核 WebSocket。三种资格不能相互替代。个人服务器只指本人控制、独立持证、不向其他人提供查询的环境。

下列人民币标价、权益和文档状态均按上方观察日记录。另列可定位的条款生效或更新日期。未注明变更日的不猜日期，未显示金额的不估价。开通前复查原页、适用地区、订单和账号实有权益，按较严的产品、账户和端点限制执行。套餐名相同也不能套用旧记录。未代表用户注册、领取、签约、订购、续费、调用试用或接受条款。

| 产品 | 调查结论 | v0.1.0 实现 | 真实验收 |
| --- | --- | --- | --- |
| [TickFlow 账号](#tickflow) | 可优先核本人脚本、专用频道推送，需要相应权益 | 只有[匿名历史](access.md#tickflow)，账号产品未接 | 无账号证据 |
| [QuantSonar](#quantsonar) | 个人工具与研究可评估，需注册和产品授权 | 未接。[分红直连](quantsonar.md#quantsonar)为 M2 受控接入 | 无 Key、有效窗口与截断样本 |
| [AShareAPI](#ashare) | 个人自用脚本可评估，政策、IP 与供应商内部切源需核 | 未接 | 无付费凭据、来源和长期留存实证 |
| [长桥 OpenAPI](#longbridge) | 地区、账户、行情卡、非展示和存储条件待核 | [历史日线扩展](../longbridge.md)，默认关闭 | 仅合成，未实查 |
| [Tushare Pro](#tushare) | 未获许可的第三方软件路径暂停，不由积分或 Token 解锁 | 未接此服务 | 无 SDK 使用许可、账号权益及合规样本 |
| [MoneyTree 商城](#moneytree) | 本人已购文件可离线分析，Token 和压缩包分开 | 只有[匿名日线](access.md#moneytree) | 未取得付费版本 |
| [麦蕊、BaoStock、深证信等](#other) | 部署、技术封装或产品权利不齐，分别待核 | 无这些产品的内置直连 | 无可验证的专用权限 |
| [BLS 与 EIA](#official) | 官方可编程服务，注册层由本人持证 | 未接 | 无注册层实测 |

<a id="tickflow"></a>
## TickFlow

[注册与接入](https://docs.tickflow.org/zh-Hans/quickstart)需要本人邮箱和控制台 API Key。[HTTP 说明](https://docs.tickflow.org/zh-Hans/api-reference/introduction)使用 `x-api-key`。[官网套餐](https://tickflow.org/)与[价格页](https://tickflow.org/pricing/)能核功能。付费档金额、精确每分钟次数和历史上限没有在本次可读的公开内容中完整显示，须按实际市场、周期与加购项询价或回读订单。组合订阅同项额度取最大值，不能相加。

| 档位 | 覆盖与时效 | 仍须复核 |
| --- | --- | --- |
| 注册 Free，0 元 | A 股、港股、美股实时报价及日线。每分钟 10 次、每次至多 5 只，无标的池查询。可评估 Q01–02、G07 | 逐品种核报价时点、状态、ETF 和指数范围。不是[匿名研究模式](m2-free.md#market)的 60 次额度 |
| Starter | 标的池、批量获取、除权因子，Q03、H04 | 按市场核全量集合、是否含退市和停牌、同一时点及缺报。HTTP 池查询不能推出原生全市场推送 |
| Pro | A 股分钟、日内分时和市场深度，分钟历史一年，Q04–05、H03 | 核分钟结束时刻、聚合方式、午休预填与五档字段。境外分钟、完整分笔及竞价未证实 |
| Expert 或单项 | [接口清单](https://docs.tickflow.org/llms.txt)列财务三表、指标、股本，F02–05、F08。Expert 另含报价推送，R01–05 | 核财务覆盖、版本、币种和披露时点。没有发现可覆盖全市场公告、原始分笔、商品与行业概念历史的同等承诺 |
| 专项推送 | [WebSocket](https://docs.tickflow.org/zh-Hans/api-reference/websocket)可单购，Expert 默认 100 标的。报价 `quotes`、盘口 `depth` 分频道，后者另查深度许可。整池推送是按市场开通的专属产品，文档目前列 A 股 | 单标的和标的池回执分开。认证、频道、全市场任一拒绝均标出失败范围，不能改轮询。另核推送速率、保活和断线后漏数 |

[问答](https://docs.tickflow.org/zh-Hans/faq)说明账号可跨本人设备及云服务器使用，多连接仍共享账户频次及标的总量。可在本人控制的本地设备保存研究库、个人备份和派生结果，合法取得的资料到期可留。转发原始数据、改作第三方接口或转售均关闭。云端长期原始存储另核。此次[完整协议页](https://tickflow.org/legal/terms/)只读到标题和导航，新增条款按实际账号重核。缺账号时历史可选免注册，快照另核 QuantSonar，推送另核长桥，不能互相折算验收。

<a id="quantsonar"></a>
## QuantSonar

[常见问题](https://quantsonar.com/faq)要求验证邮箱、在控制台创建 Key，[REST 文档](https://quantsonar.com/docs)要求 `X-API-Key`。[条款](https://quantsonar.com/terms)于 2026-08-07 生效，第 6 条覆盖本人学习、研究、回测和个人工具。禁止共享密钥、规避限制、批量转售、公开再分发或搭建竞争产品。个人脚本可按此使用，不能把团队产品或长期原始库存储权默认带入个人档。

| [公开价格](https://quantsonar.com/pricing) | 频率和期限 | 能力及不足 |
| --- | --- | --- |
| FREE，0 元 | 每天 100 次、每分钟 30 次。价格页列 10 年历史，按各序列实际可得期复核 | B01–02 证券含上市、退市和暂停上市状态，市场分类列北交所，交易所筛选仅列沪深。B05 日历分 SSE、SZSE，无时段。另有 I04 申万三级分类、H01 股票日线、I02 指数日线、U01 ETF 基础与日线、因子、G04 外汇日线。未证历史成员、北市日历或中间价 |
| PRO，连续包月 59 元/月 | 每分钟 200 次，未设日总额。单月及年度非自动续费选项须另看对应价格 | Q01–03 最新快照可传至多 200 只或全市场，休市返回上次收盘，保留 `trade_time`。N05 快讯约延迟 60 秒。财务、ETF、资金等见下 |
| Expert，连续包月 89 元/月 | 每分钟 500 次，未设日总额 | 含 PRO、特色因子与较高频率，无证据表明新增原生推送 |
| Business，4,999 元/年起 | 询价，团队、密钥数量、SLA 按订单 | 授权团队内部使用。个人服务器无需因 Linux 而自动升级，也未据此获权对外服务 |

- [接口目录](https://quantsonar.com/docs)里的 PRO 覆盖 I03 指数成分权重、I05 概念资料及成员、L01 个股资金、L03–06 龙虎榜机构、大宗、两融、互联互通、U02–05 中的 ETF 净值、持仓及规模。板块资金、经理历史、沪深北逐项完整性以及持股披露制度变更仍要另核。
- F01–07、F09–11 可查主营、财务三表、预告快报、指标、分红、股东与披露日期等子项。`actual_date` 和 `modify_date` 不证明能回看历次完整财报。N11 研报预测与评级不能替代有权使用的原文或上游一致预期。快讯需核第三方内容权限。
- 单次固定截断、无通用分页，常规 6,000 行、财务类 20,000 行，优先依端点缩小范围并核覆盖。文档提及缺档每日可试 2 次，此约定不构成正式权限，403 即停。缺权时日线用免费路径，财务可另核 TickFlow，公告另查下节。

<a id="ashare"></a>
## AShareAPI

[条款](https://ashareapi.com/terms/)更新于 2026-12-19，全部档位均限个人非商业研究，自用工具需本人独立持有 API Key，优先 Bearer 头。条款限制多 IP 和共享，禁止向第三方及付费用户展示，供应商可能自动切上游，不承诺 SLA。可见真实来源缺失时标明未知。原始数据长期建库及附件权利须单独确认。匿名和付费刷新口径见[免注册核对](m2-free.md#market)。

| [定价](https://ashareapi.com/pricing/) | 总额、每分钟及每日不同 IP | 产品差别 |
| --- | --- | --- |
| 体验 9.9 元 | 1 万次，30 次/分，2 个 IP | 基础行情、资金、板块等。无全历史包。付费 quote 盘中约 20 秒刷新，仍须看过期及降级标记 |
| 标准 29.9 元 | 10 万次，120 次/分，10 个 IP | [日线与分钟](https://ashareapi.com/docs/endpoints/kline/)另分端点。全历史日线列 2016-08-08 起，多复权方式。沪深分钟近一个月，盘中约迟 5–10 分钟，港美更短，北市无该分钟 OHLC。另有个股公告、新闻、停复牌、指数成分、ETF |
| 专业 99 元 | 50 万次，300 次/分，20 个 IP | 批量端点按品种每次 10–500 只，每端点每天 100–200 次。延伸到上市日需相应参数。评级、研报和港美产品按端点复核 |
| 机构 199 元/月，568 元/季，页面年付优惠 1,999 元 | 每天 10 万次、600 次/分、50 个 IP。批量端点另限每日 300–1,000 次 | 部分 L2 和席位数据。另购[游资席位包](https://ashareapi.com/data-license/)为 199 元/月，须已有机构 Key。不能推断可转发、逐笔完整或支持原生推送 |

前三档按次购买，无固定到期日。计费次数不等于 HTTP 请求数，历史类通常每 2 条扣 1 次，单只不超过 30 条另有 1 次规则。通用页与详细端点冲突时先核具体权益，例如快照字段、批量数和日额。[公告](https://ashareapi.com/docs/endpoints/notice/)为标准起，按代码分页每页最多 100 条，A 股约 16 年是示例范围。按 ID 取详情，可能是文本或 PDF 链接。外部 PDF 须另核来源与下载条件。单股查询不保证 N01 全市场增量、N04 历次撤回，缺失时保留缺口，另核深证信正式产品。

<a id="longbridge"></a>
## 长桥 OpenAPI

[平台说明](https://open.longbridge.com/zh-CN/docs)更新于 2026-10-12。[接入](https://open.longbridge.com/zh-CN/docs/getting-started)由本人按地区取得开发者资格、OpenAPI 权益和凭据。新接入优先 OAuth，旧日线仅实现应用提供访问令牌，不能推断其他 API 接受同一方式。[香港、新加坡的模拟资格](https://open.longbridge.com/zh-CN/docs/qa/general)只用于调试，不能作实有行情和其他地区权限证据。

| 产品 | 频率、范围及成本 | 约束和替代 |
| --- | --- | --- |
| A 股、美股基础报价 | [定价](https://open.longbridge.com/zh-CN/pricing)列美股 LV1 免费，A 股 LV1 推广免费，A 股实时仅中国大陆 IP，其他地区延迟 15 分钟。行情每秒 10 次，并发 5 | 实际账户与部署地点都要满足。禁止换出口。无法满足时另核 TickFlow 账号对应市场 |
| 港股基础与高级 | [行情概览](https://open.longbridge.com/zh-CN/docs/quote/overview)于 2026-10-23 更新，基础 BMP 约迟 15 分钟且无推送，LV1 实时另开。定价页列 LV1 推广免费，LV2 提供十档与经纪队列，金额须在本人行情商店核实 | 以 OpenAPI 行情卡实有权益为准，不沿用网页、App 或 PC 权益。美股夜盘另查[开通及启用条件](https://open.longbridge.com/zh-CN/docs/qa/broker) |
| [WebSocket 订阅](https://open.longbridge.com/zh-CN/docs/quote/subscribe/overview) | 每账户一个长连接，同时最多 500 标的，权限决定报价、盘口及成交明细频道。断开后订阅清空 | Q05–06、R01–05 须核各市场逐笔语义、重订与缺口。端点存在不能替代原生订阅权益 |
| [历史 K 线](https://open.longbridge.com/zh-CN/docs/quote/pull/history-candlestick) | 沿用[原审](access.md#longbridge)，沪深 A 股日线标示 1999-11 起，每 30 秒 60 次，开户档每自然月 100 个不同标的 | 仍缺本人地区授权、规格及配对样本。历史日线优先免注册 |
| [基本面与日历](https://open.longbridge.com/zh-CN/docs/fundamental/overview) | 核心接口无单独使用费。列有[三表](https://open.longbridge.com/zh-CN/docs/fundamental/fundamental/financial-report)、公司、估值、分红、持仓、股东、[指数成分](https://open.longbridge.com/zh-CN/docs/fundamental/market/index-components)和[IPO 日历](https://open.longbridge.com/zh-CN/docs/market/calendar/ipo-calendar) | B06、I03、F01–10 逐市场核可用性、最早期间、时延和调用限制，报告期末非披露时点。替代候选 QuantSonar 不保证同一字段 |

[新加坡平台条款](https://longbridge.com/sg/zh-CN/support/topics/us-trade/user-agreement)的 Schedule A 第 1 节涉及行情个人及展示用途，平台内容个人摘取另有条件。该地区未证明非展示研究、服务器长期缓存、向其他端转发已获权。按实际主体、OpenAPI 协议和交易所授权核对，不把一地限制或许可推给全球。

<a id="tushare"></a>
## Tushare Pro

[多语言 HTTP](https://tushare.pro/document/1?doc_id=130)支持用户用自己的 Token 请求。[用户协议](https://tushare.pro/document/1?doc_id=409)第五部分第 1 项第 (5) 款同时限制未经许可的第三方软件，[付费协议](https://tushare.pro/document/1?doc_id=405)限本人非商业查看且不可转让。网站有[个人存库教程](https://tushare.pro/document/1?doc_id=231)，仍缺这套公开 SDK 作为第三方客户端、后台处理及留存结果的适用依据。**当前暂停此接入方式**。需核清软件范围与账号用途后，再按端点查资格。以下价格只供比对，不构成已获权判断。

### 订阅和积分

[权限表](https://tushare.pro/document/1?doc_id=290)分为年度积分和独立接口。积分从低到高分别为 120、2,000、5,000、10,000、15,000，对应每年 0、200、500、1,000、1,500 元，每分钟 50、200、500、500、500 次。120 档只列不复权日线，每日 8,000 次。2,000 档每天每接口 10 万次。5,000 起常规数据无日总额，特色与独立权限另计，10,000 档特色每分钟 300 次。积分门槛不等于存在同数字的报价档位，未列价格须查本人控制台。

| 独立产品 | 表列价格及额度 | 覆盖、时效与缺口 |
| --- | --- | --- |
| A 股分钟 | 历史 2,000 元/年，实时 1,000 元/月，均 500 次/分 | 历史 2009 年起，每次 8,000 行。实时每次 300 公司。均列 1、5、15、30、60 分钟。不能抵扣股票原生推送及历史逐笔 |
| 股票、指数、申万、ETF 实时日线 | 各 200 元/月，各 50 次/分 | 09:30 起，可取对应市场。竞价为另一项 500 元/年，500 次/分，开市前可查当日集合成交，不推出全程委托 |
| ETF 实时申赎和 IOPV | 300 元/月，50 次/分 | 盘中更新，不能代替 U07 历史清单或视为最终净值 |
| 公告、资讯、政策 | 各 1,000 元/年，分别 500、400、500 次/分 | 公告历史超过 10 年，含标题与 PDF 链接。新闻超过 3 年。政策日更。正文、附件、撤回与留存另核 |
| 沪深互动、研报库、盘前股本 | 各 500 元/年，500 次/分 | 互动表列深圳 25 年、上海 2 年，需复核实际最早日期。研报每天两次，股本近 2 年。互动隐私、研报原文和一致预期独立核实 |
| 期货和外围市场 | 期货历史分钟 2,000 元/年，实时分钟 1,000 元/月。美股日线 2,000 元/年，港、美财报各 500 元/年 | 期货分钟历史自 2010 年，每分钟 500 次、每次 8,000 行。日夜盘实时另开。美股日线每分钟 500 次、每次 8,000 行，港美财报 2000 年起每次 10,000 行。均不能补 G07 最新实时报价 |

### 端点复核

按[更新与积分明细](https://tushare.pro/document/1?doc_id=108)和下表独立页面核对。表内时间是文档预期，不能替代实测。低门槛页面与 120 档仅日线的总表相冲突时，不把该接口列为可用的免费产品。

| 需求 | 端点、积分和关键限制 | 不足或可另核的产品 |
| --- | --- | --- |
| B03–04、B06 | [ST](https://tushare.pro/document/2?doc_id=423) 6,000 分，每次 1,000 行。[停复牌](https://tushare.pro/document/2?doc_id=214) 2,000 分，2000-01-03 起，每次 5,000 行，不定期。[新股](https://tushare.pro/document/2?doc_id=123)单页列 120 分，每次 2,000 行 | 不能由股票列表推断历史事件。另查交易所正式公告或获权 IPO 服务 |
| I01–04 | 指数资料、日线、月度成分权重、申万分类与成员通常 2,000 分，指数每日指标 4,000 起，2004-01 起 | 月度快照不能替代逐日生效变更。另核 QuantSonar 的分类、权重和长桥成分 |
| I05–07、L02 | 自有[概念分类](https://tushare.pro/document/2?doc_id=555)、[成员](https://tushare.pro/document/2?doc_id=557)、[行情](https://tushare.pro/document/2?doc_id=556)均 6,000 分，自 2025-03-28 起，前两项 08:40、行情 19:00 更新。[同花顺概念资金](https://tushare.pro/document/2?doc_id=371)另为 6,000 分 | 不把不同来源的板块按名称直接配对。另核同类成员和资金产品，盘后数据不替代盘中 |
| F02–10、N09 | 财务三表、预告快报、分红、[十大股东](https://tushare.pro/document/2?doc_id=61)与[流通股东](https://tushare.pro/document/2?doc_id=62)等 2,000 分起。[解禁](https://tushare.pro/document/2?doc_id=160)单页 120 分，更新表列 3,000 分，每次 1 万行。[调研](https://tushare.pro/document/2?doc_id=275) 5,000 分，每次 400 行 | 财报更新不能证明支持任意历史时点或更正版本。另核 QuantSonar、TickFlow 和深证信 |
| L01、L03–07 | 个股资金、龙虎榜、大宗、两融等 2,000 分起。个股资金约 19:00，机构明细约 20:00，大宗约 21:00，两融 2010 年起。[交易所重点提示](https://tushare.pro/document/2?doc_id=453) 6,000 分，每次 1,000 行 | 互联互通持股须按披露制度核范围，不能假定每日连续。交易所提示不等同全部监控名单。另核公开披露和 QuantSonar |
| U01–05 | 公募资料与日净值 2,000 分。[沪深 ETF 规模](https://tushare.pro/document/2?doc_id=408) 8,000 分，次日分批更新。[经理](https://tushare.pro/document/2?doc_id=208) 500 分。[季度持仓](https://tushare.pro/document/2?doc_id=121) 5,000 分每分钟 200 次，8,000 分每分钟 500 次 | 境外 ETF 更新可能更迟。需核公布日与应披露比例。另核管理人文件或 QuantSonar 的 ETF 子集 |
| G01–02 | [GDP](https://tushare.pro/document/2?doc_id=227)、[CPI](https://tushare.pro/document/2?doc_id=228)、[PPI](https://tushare.pro/document/2?doc_id=245)、[货币供应](https://tushare.pro/document/2?doc_id=242)各 600 分，[PMI](https://tushare.pro/document/2?doc_id=325) 5,000 分 | 社融、信贷口径与修订前版本另核。以统计局和央行的原发布资料交叉验证 |
| G03–05 | [Shibor](https://tushare.pro/document/2?doc_id=149)单页列 120 分。[LPR](https://tushare.pro/document/2?doc_id=151)正式权限 5,000 分，2013-10-25 起按月。[中间价](https://tushare.pro/document/2?doc_id=517) 2,000 分，1994 年起。[发布日程](https://tushare.pro/document/2?doc_id=461) 2,000 分 | 逐币种核方向与报价单位，核预定和实际发布的差异。境外参考序列只能另列 |

<a id="moneytree"></a>
## MoneyTree 文件与 Token

- [全量 ZIP 产品页](https://eyunzhu.com/store/products/money-tree?sku=01MA1PFZE7FYR110K7B1EFS27S)列 29.98 元，当前版本 1.0.0，每个文件每版本 3 次下载。1990-01 至打包截止日的沪深北股票资料、日线、前后复权与因子，具体证券另核。可以保存于本人电脑、服务器或 NAS 做研究。一次交付，无每日更新承诺。对应 B01、H01、H04–05，不能推演全历史证券池。
- [Token 版本](https://eyunzhu.com/store/products/money-tree?sku=01MA1EX5PF30FJ6WS2CS5NAXF2)列月卡 31 天 9.98 元、年卡 99.98 元。与压缩包不同，月卡未含文件。按[接口](https://money-tree.eyunzhu.com/api)只向授权源站发 Bearer，不带至 CDN。卡片的实际签发限额、适用资源和有效期依本人订单核实，未读到可替代匿名档的具体增量额度。
- [历史归档指南](https://money-tree.eyunzhu.com/data/archive)列出 Token 定时同步，接口文档另明确免费资源脚本可省 Token。只需基础资源时按[匿名额度](m2-free.md#market)核实本人按日处理。切换身份或全量购买需另作选择。服务器文件保存许可不能外推到转售、批量公开或第三方展示。

<a id="other"></a>
## 需补权限范围的产品

| 产品 | 账号、费用及能力 | 暂缺材料和替代 |
| --- | --- | --- |
| 麦蕊智数 | [接入](https://mairui.club/linkmeans)列可免注册，须本人 licence。[价格](https://mairui.club/getlicence)列免费可领，体验 58 元/3 个月共 20 万次，黄金 158 元/3 年每天 1 万次，白金 168 元/3 年共 200 万次。月、年、三年钻石为 168、688、988 元。企业 A/B/C 每年 12,888、14,888、15,888 元起，另核带宽和流量 | [FAQ](https://www.mairui.club/faq)允许本人多系统共享额度，每 60 秒最多 2 个来源 IP，仍有并发与频控告警。[条款](https://www.mairuiapi.com/legal)第 1、2、6 节涉及购买、本人使用及转让集成限制。证书档数、免费证权利与公开 Go 封装适用性有待核清。替代为 MoneyTree、TickFlow |
| 麦蕊具体资源 | [交易日历](https://mairui.club/news/tcalendar-api-launch-20260730/)按年取开放日，约 1990 年起，每交易日更新，不含场次与完整休市标记。沪深日线频率沿用[原审](access.md#mairui)，常规 300、体验或月 1,000、年 3,000、钻石 6,000 次/分。本轮未读到日线专页正文 | 不能将日线额度应用到全部接口。1 分钟 K 线须另核 Quant Pro，企业档按订单。历史、留存和跨境另核。日历另查 QuantSonar 或交易所文件 |
| BaoStock | [发布包](https://pypi.org/project/baostock/)为 Python 登录会话。沪深股票资料、K 线等按[旧审](access.md#s16)普通通道每日上限 5 万次，串行。免费与积分 VIP 分开 | 本轮[访问规则](https://www.baostock.com/blacklist)等只读到页面外壳，VIP 条件、报价、实际回溯、Go 协议实现和留存权均待核。另核免费历史 |
| 深证信数据服务、交易所专用产品 | [深证信](https://webapi.cninfo.com.cn/)入口本轮未读到正文，[终端介绍](https://webapi.cninfo.com.cn/zhongduan.html)不证明 SDK 有权自动取数。查[巨潮](access.md#s13)公告增量与[沪](access.md#s14)、[深](access.md#s15)、[北](access.md#s22)各地授权。另有 [CIIS](access.md#sh1)历史样本 | 需询明是否接受个人，按市场、数据粒度、服务器非展示、目录或附件、修订历史核合同凭据、费用、时延、配额和留存。行情另查 TickFlow，个股公告另查 AShareAPI，单日样本不抵扣长期订阅 |

<a id="official"></a>
## 境外官方注册服务

- G01、G05 可按 [BLS v2 指引](https://www.bls.gov/developers/api_faqs.htm)由本人先核实并确认接受[服务条款](https://www.bls.gov/developers/termsOfService.htm)，再填邮箱与机构信息，完成验证，至少每年续注册一次。未见付费档或报价。每天 500 次，每次最多 50 序列、20 年，每 10 秒 50 次。适用[官方使用说明](https://www.bls.gov/opub/copyright-information.htm)。2026-12-31 补核，访问即视为接受，变更后继续访问亦然。须注明检索日期及条款要求的衍生结果声明。无 Key 时，[免注册 v1](m2-free.md#public)仍有同一前置条件，不能按 v2 额度访问。
- G06 可查美国能源信息署 EIA 的[免费 API Key](https://www.eia.gov/opendata/documentation.php)。2026-12-31 补核，访问 API 视为接受[使用条款](https://www.eia.gov/opendata/terms-of-service.php)，变更后继续访问亦然。本人确认后自行[注册](https://www.eia.gov/opendata/register.php)，按规则检索、分析和展示，注明来源，不误报改动结果，[第三方材料](https://www.eia.gov/about/copyrights_reuse.php)另核。查询串不可进入日志。[频控建议](https://www.eia.gov/opendata/faqs.php)是长期低于约 9,000 次/小时、突发低于每秒 5 次，并非额度承诺。超限冷却。核对 [WTI](https://www.eia.gov/dnav/pet/hist/RWTCD.htm) 1986-01 和 [Brent](https://www.eia.gov/dnav/pet/hist/RBRTEd.htm) 1987-05 起的日度美元/桶现货历史，实际接口窗口另验。EIA 的[原油价格方法说明](https://www.eia.gov/analysis/handbook/pdf/STEO_Crude_Oil_Price.pdf)列明 WTI、Brent 现货历史序列由该署向 Refinitiv 订购。先核对应序列的上游数据权、非交互使用、缓存、留存和展示条件。取得 API Key 不能证明这些条件均已满足。该现货序列不能替代实时、交易所结算、黄金或期货合约。国内商品需另核交易所或获权供应商。

任何服务如缺本人权益、条款冲突、到期或拒权，只关闭相关产品与用途。记录日期、适用条目、响应类别及复核渠道，不保留凭据、订单、原始响应或临时地址。获得对应凭据与适用许可后，重新核字典、历史起点、时延、覆盖及异常，再按[验收目标](m2-inventory.md)记录实际版本和环境。

<a id="meoz"></a>
## 猫爪数据的两条候选

2026-12-30（上海）补查 [接口说明](https://meoz.cn/api-docs)、[股票曾用名](https://meoz.cn/docs/query/stock/namechange)和[股票风险标记](https://meoz.cn/docs/query/stock/st)。查询要求本人 Key，未发起数据请求。曾用名说明列出本次入库有 321 个标准代码缺历史。逐日风险标记单独使用不能证明警示叠加、首次可知、实施和解除事件。对 B02 和 B03，需另核实例适用套餐、费用、额度、原始授权、客户端接入、无人值守后台、留存与展示权限，取得可核对的证券身份和样本后再评估。候选不进入默认来源。

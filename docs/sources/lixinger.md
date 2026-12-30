# 理杏仁开放平台

## <a id="lixinger"></a>个人账户直连

2026-12-31 核对[开放平台接口目录](https://www.lixinger.com/api/open-api/url-doc)、[用户协议](https://www.lixinger.com/marketing/user-agreement)第 4.1、4.6 条和[免责声明](https://www.lixinger.com/marketing/disclaimer)。仅限本人已获相应 API、所选环境和用途权限的非商业个人研究。不在他人界面、共享库、日志或分发物中传播数据。网页权限不能代替开放平台产品。只有持有人另行核实个人服务器、定时调用、显示及留存范围后才可在相应条件下使用。没有核准长期存储或二次分发。

`lixinger.NewClient` 只接受明确的产品和调用者已核实的 `Config.Windows` 请求窗口。传入本人令牌源与受信的单跳传输。同一实例单并发、所有产品共享滑动窗口，禁止在抓包、网关或诊断中记录正文。只有列明接口的 HTTPS POST 才注入 JSON 顶层 `token`，不接受其他路径、重定向或匿名探测。使用 `admission.PersonalResearch`。默认 Local，可选 Server 和 Scheduled。[公募基金资料](../fund-reference.md#lixinger)与[大陆宏观原报](#macro)单独选择产品。公司产品使用者须核实股票代码及有效期间，沪深限支持的 A 股候选号段，北证只收 920 代码，区间起日限 2025-10-09 起。场所声明表示支持协议路由，并不证明相应历史都有数据。

当前没有获权账户。费率、单账户调用频率、流量上限、可用日期与留存规则待逐产品核实。调用前在个人账户确认额度，跨客户端、进程、其他应用和流量消耗由持有人统筹。没有预置套餐，不试用或自动提额。不明时停用。

| 选择与能力 | 官方接口及范围 | 严格边界 |
| --- | --- | --- |
| `EquityChanges` · `equity.capital_changes` | [股本变动](https://www.lixinger.com/api/open-api/html-doc/cn/company/equity-change)，单只、北京时间起止日（跨度至多十年）、正数条数 | 原报的总股本、流通 A、限售 A、流通 H 分列。按股读取整股，变动比例不推断倍率。公告日、生效日与变动原因分别保留。没有完整股类余额、版本及高管锁定口径前不进入历史账 |
| `UnlockOutlooks` · `equity.unlock_outlook` | [限售解禁](https://www.lixinger.com/api/open-api/html-doc/cn/company/hot/elr)，当前单股截面 | 最近一期预计解除限售日及股数与未来一年合计分开。没有最近一期时日期可缺，不能解释为当天。比例及预计市值只保留数值，基准日期、倍率、价格和币种未核。没有实际执行或未来可交易量的保证 |

`Collected` 是请求方收到响应的时刻。日期按上海日历，不把零点解释成发布时刻。股本按请求标识归属，`Echoed` 标记有无代码回显。预计解禁必须核对回显。已知空数值与缺列可借 `Absent` 区分，显式零独立保留。HTTP 401、403、429 分别报告认证、权限与限流，不重试。业务响应须为 `code=1` 及非空指针数组，未核实的业务错误统一停在 `ErrProtocol`，不透传私有报文。公司产品的空数组报未覆盖。股本达到指定行数时保留结果和 `ErrTruncated`，由持有人在预算允许时缩小区间。坏行单列，保留其他有效记录。完整只表示本次所查原报通过读取。

[运行示例](../../examples/sharecapital/main.go)默认不发请求。已获权后仅在本机配置 `LIXINGER_TOKEN`，给 `go run ./examples/sharecapital` 加 `-online -server` 可核对变动，另一次选择 `-outlook` 只取预计截面。每次示例最多发一条，请求预算是示例自身的限制。后续须独立核对三地原报单位、公司公告、解禁前后结构、空集、拒权和计量，不把[公开披露回放](../shares.md)或受控响应充作账户实测。

## 股东人数与两类持仓

[股东人数](https://www.lixinger.com/api/open-api/html-doc/cn/company/shareholders-num)、[前十大股东](https://www.lixinger.com/api/open-api/html-doc/cn/company/majority-shareholders)、[前十大流通股东](https://www.lixinger.com/api/open-api/html-doc/cn/company/nolimit-shareholders)各自需要明确权益，按单股日期区间读取。[字段和分母说明](../flow-holders.md#个人账户的股东原报)区分人数与户数、总股本与流通 A 股，公告日缺失时不能重放。实际排序、限额与三地覆盖仍待持权核对。

### 持股变动与质押

[大股东增减持](https://www.lixinger.com/api/open-api/html-doc/cn/company/major-shareholders-shares-change)、[高管增减持](https://www.lixinger.com/api/open-api/html-doc/cn/company/senior-executive-shares-change)和[股权质押](https://www.lixinger.com/api/open-api/html-doc/cn/company/pledge)对应 `MajorChanges`、`ExecutiveChanges`、`SharePledges`，须分别核实产品及账户许可。按上海数据日发单股闭区间请求，达到 `Limit` 提示可能截断。高管变动原因在表中为数字，示例为字符串，两者均保留为文本。未获账户实测。见[原报与公告的差别](../ownership.md#reported)。
### <a id="allotments"></a>配股

[配股产品](https://www.lixinger.com/api/open-api/html-doc/cn/company/allotment)单独获权后，`Allotments` 对应 `AllotmentEndpoint`。沿用单股查询、账户窗口和历史代码范围。按上海公告日选闭区间，`ExDate` 可在区间外。不能用同日零点查询证明当时已披露。`Echoed` 标记是否返回同一股票代码，未回显时按请求归属。响应无记录按未覆盖处理，达到上限有截断提示。

`Ratio`、`Price`、`Issued` 分别按原报保留配股比例、配股价和实际配股数量，`Currency` 保留原币种。空项不补零。字段表未明确比例基数和数量倍率，不从大小猜每股或每十股。除权日不能替代登记或缴款，拿到实施公告和结果确认后再映射[公司事件](../actions.md)。没有方案版本或明确变更关系时，不合并同日记录。向特定对象增发需另有发行及上市资料。

`go run ./examples/sharecapital -allotment` 离线显示请求。持有人核准账户和运行环境后可按前述说明加 `-online -server`，核对 601108 的 2022-04-12 除权日。示例只输出条数和日期匹配数。当前未持有对应产品，没有线上覆盖或计量单位验证。

## <a id="macro"></a>大陆宏观原报

2026-12-31 依据本页[个人账户与使用条件](#lixinger)核对以下独立的开放平台产品。每项都需要持有人事先确认对应接口和环境的权限。没有账户实测，未核清额度和单价前不得访问。大陆宏观产品没有证券代码与场所，不沿用公司或基金权限。

`MacroQuery` 按北京时间闭区间发一次 HTTPS POST，请求字段为 `areaCode=cn`、`startDate`、`endDate`、`metricsList`、`limit`。起止相隔不超过十年，指标来自所选产品的明确清单，不能重复。`Limit` 为正，约束最近的来源日期行数，每行可能返回多项。到达上限时保留有效项及 `ErrTruncated`，由持有人核对额度后另选更短区间。

日期只表示原报统计日，时间戳先转上海日期。`Collected` 只记录收到响应的时刻。原报没有可用于历史回放的首次发布、首次采集、适用起止和版本证明。来源空数组报未覆盖，空指针和矛盾的地区报协议错误。缺列与空值均报对应指标未覆盖，原报零保留。日期越界、同日重复而无可判别的版次分别报告 `ErrInvalidTime`、`ErrKeyConflict`，不挑选某一版。逐项保留未受影响的日期和指标，全缺时不返回完整结果。即使读取完整，也无法证明未列出的日期是休市、未到发布时间还是漏报。拒权或限流按本页通用规则停止。

### 境内利率与国债

**LPR 和 Shibor 另核上游基准许可。** 中国外汇交易中心（全国银行间同业拆借中心）在[业务与服务](https://www.chinamoney.org.cn/chinese/acserv/)列明这两项基准。[市场数据信息服务说明](https://www.chinamoney.org.cn/chinese/dssjfwgl/)区分面向最终用户的正规获取途径和对外供数授权。[信息商服务与名单](https://www.chinamoney.org.cn/chinese/xxssjfw/)提供授权主体、类别和地区核对入口。

本人令牌只能证明账户有认证途径。选择 `InterestRates` 前还须逐项核实开放平台的二次产品权限、该产品的基准数据取得渠道，并确认适用的书面许可范围覆盖拟用 API、个人后台及处理方式。未从公开资料核实这条授权链时暂停实调。名单未能直接匹配产品名称，不据此推断供数方未获许可。另行保留、展示或转发须独立核权，本 SDK 不代为取得。不得据此自行抓取[中国货币网原始数据](access.md#s28)。国债收益率的权限单独核对。

| 选择与入口 | 已对照的产品和期限 | 边界 |
| --- | --- | --- |
| `InterestRates` · `InterestRateEndpoint` · `rate.reported_interest` | [大陆利率](https://www.lixinger.com/api/open-api/html-doc/macro/interest-rates)的 `shibor_on`、`shibor_w1/w2/m1/m3/m6/m9/y1` 和 `lpr_y1/y5`（斜杠后沿用相同前缀） | 隔夜、周、月、年各自保留。五年及以上 LPR 为 `5YPlus`。`Schedule` 按数据日引用 [rate 的报价规则](../../rate/rules.go)，该日尚无相应期限时报未覆盖。计划时刻不得作为实际发布时间 |
| `NationalDebt` · `TreasuryYieldEndpoint` · `rate.reported_treasury` | [国债收益率](https://www.lixinger.com/api/open-api/html-doc/macro/national-debt)仅收大陆 `tcm_m3/m6/y1/y2/y3/y5/y7/y10/y20/y30` | 五年期为 `5Y`。未确认曲线编制口径、实际定价及披露时刻，不与其他来源的平价、即期或实际收益率曲线合并 |

两项均要求 `areaCode` 回显为 `cn`。`ReportedRate.Raw` 精确保留数值。文档样本不能单独证明比例倍率，只有持有人确认原报为比率、百分值或基点后，才可将相应单位传入 `Percent`，结果同时保留原值和换算值。未将利率水平当作变动值。未取到对应期限时不插值、不携带前值。历史研究还需独立核实有效日期、实际发布、版本和口径，不能自动写入 [rate 历史账](../../rate/book.go)。

`go run ./examples/lixingerrates` 默认离线显示利率请求，`-treasury` 单独选国债。持有人核准后在本机提供 `LIXINGER_TOKEN`，显式加 `-online -server` 才在个人服务器发一次请求，示例仅打印统计。需以实际发布表逐项比对多日、多期限、单位和生效日期，补齐未发布、缺报、限流及权限样本。受控响应不证明实际市场覆盖。

### 大陆货币、社融与人民币贷款

以下三项只查大陆月度。`MacroQuery.Metrics` 按 `m.项目.表达式` 填写，例如 `m.m1.t` 或 `m.sf.c`。每项产品都须单独选用。

| 选择与入口 | 大陆项目 | 适用范围 |
| --- | --- | --- |
| `MoneySupply` · `MoneySupplyEndpoint` · `macro.reported_money` | `m0`、`m1`、`m2` | [货币供应量](https://www.lixinger.com/api/open-api/html-doc/macro/money-supply) |
| `SocialFinancing` · `SocialFinancingEndpoint` · `macro.reported_financing` | `sf`、`sf_rmbl`、`sf_fl`、`sf_el`、`sf_tl`、`sf_ubc`、`sf_nf_cb`、`sf_gb`、`sf_nfef_dsm`、`sf_abs_dfi`、`sf_lwo` | [社会融资规模](https://www.lixinger.com/api/open-api/html-doc/macro/social-financing)总额及十个分项。`sf_rmbl` 只在社融口径内使用 |
| `RMBLoans` · `RMBLoansEndpoint` · `macro.reported_loans` | `rmb_l`、`rmb_d_l`、`rmb_o_l`、`rmb_h_l`、`rmb_h_s_l`、`rmb_h_ml_l`、`rmb_nfeg_l`、`rmb_nfeg_s_l`、`rmb_nfeg_ml_l`、`rmb_nfeg_p_f`、`rmb_nfeg_f_l`、`rmb_nfeg_ta_l`、`rmb_nbfo_l` | [人民币贷款](https://www.lixinger.com/api/open-api/html-doc/macro/rmb-loans)总额及地域、住户、企事业和非银等分类。存在交叉和上下级，不直接相加 |

- 这三份产品说明提到存量和新增，字段表将 `t` 标为“累积”，`c` 为“单月”。`t_y2y`、`t_c2c` 分别对应前者的同比和环比，`c_y2y`、`c_c2c` 对应后者的同比和环比。`ReportedCredit` 按原名保留 `Item`、`Expression` 和 `Raw`。未核对实际报表前，不将 `t` 解释为年初至今累计增量，也不从相邻余额相减制造当月新增。
- 日期按上海日历保留为 `Date` 和观察月 `Month`。`Echoed` 仅表示响应是否回显了正确地区，缺少回显时按请求归属。无月频字段时不借年频补值。同月出现两行且没有版次依据时，两行均作为冲突。首次发布时间和版本仍需单独取得。
- `Normalize` 要求调用者确认原报单位。金额还须确认币种，返回该币种的主单位。同比环比使用已确认的比例单位并换为百分值，不填币种。换算记录保留原始值和单位，不能据此认定官方倍率或变动原因。
- [年报所用的 M1 统计口径](nbs-credit.md)在 2025 年 1 月出现变动。理杏仁是否已回溯调整早期月份需要核实，不按月份推断版次。社融及贷款还需核对各期纳入范围。取得正式的区间定义、脚注、版本和发布依据后，可用 [credit](../../macro/credit/) 对持有人获权的月度表按口径和可知时点回放。

运行 `go run ./examples/lixingercredit -product money-supply` 离线查看查询。同一开关也可选 `social-financing` 或 `rmb-loans`。持有人按本页要求配置 `LIXINGER_TOKEN` 后，可加 `-online -server` 在个人服务器查询一个产品一次。还需将跨月和跨年统计表的存量、新增、年内累计、同比及缺项与实际响应分别核对。当前验证限公开字段契约、受控传输和独立换算。

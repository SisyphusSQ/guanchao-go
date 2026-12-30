# 米筐人民币汇率中间价

<a id="ricequant"></a>
## 适用范围

2026-12-31（上海）核对 [RQData 宏观 API](https://www.ricequant.com/doc/rqdata/python/macro-economy)、[HTTP 方法对应关系](https://www.ricequant.com/doc/rqdata/http/interface-method)、[HTTP 获取协议](https://www.ricequant.com/doc/rqdata/http/data-process)和[配额说明](https://www.ricequant.com/doc/rqdata/python/manual)。选择 `econ.get_cny_reference_rate` 的 `spot`。该方法也有远期序列，本入口只取人民币中间价。公开文档能核对方法、参数、原始方向和表结构。**当前仅做受控验证，未持有账户权益，未调用产品。**

使用前逐层核实下列条件。

1. 本人许可应允许通过 RQData HTTP 在所选环境非交互调用此方法，覆盖拟查币对和历史区间。确认第三方客户端、流量与请求窗口、可用时段、数据处理和保存权。未确认前只用离线预检。个人研究不含代查、对外展示、分发、公共代理或长期建库。
2. [银行间外汇市场管理规定第十七条](https://www.safe.gov.cn/safe/2025/1226/26955.html)区分人民币汇率中间价、收盘价和参考汇率。使用原始基准前核对[交易中心的数据使用要求](https://www.chinamoney.org.cn/chinese/dssjfwgl/)及[信息商授权范围](https://www.chinamoney.org.cn/chinese/xxssjfw/)。需核实具体供数主体、取得途径、地区、授权链、本人后台的非展示用途和保留范围。公开方法说明未列明完整上游，单凭账户开通、产品名称或名单无法认定已获许可，也不能据此断定供应商没有授权。
3. `ricequant.NewClient` 每个实例只注册一个 `Product`。本人提供 `guanchao.AccessToken` 与真实到期时间。令牌有效期按协议最多两小时，重新取得后旧令牌失效。SDK 不请求登录或续签。HTTP 401、403 后当前实例停止使用令牌。429 按要求等待，不自动重试、跳转、翻页或换源。访问限制未解除前停止该路径。

许可证有流量口径，未核实此方法的 HTTP 单价、配额或每账户历史上限。`Config.Windows` 应按已核请求窗口配置。单实例单并发，跨产品、实例、进程及共享出口由调用方统筹。`MaxResponseBytes` 为本机读取上限，最大 8 MiB，不能据此约束上游计费。不要记录令牌或受限原报。

## 示例与报价方向

[示例](../../examples/rqfixing/main.go)使用 `Server | Scheduled`，默认不读凭据、不联网。

```sh
go run ./examples/rqfixing -base JPY -counter CNY
go run ./examples/rqfixing -base USD -counter CNY
go run ./examples/rqfixing -base CNY -counter KRW
```

本人获权并预留额度后，安全提供 `RQDATA_TOKEN` 和带时区的 RFC3339 格式 `RQDATA_EXPIRES_AT`，给选定的一条命令加 `-online`。可用 `-start` 和 `-end` 指定上海日期闭区间。示例仅发一次请求，响应上限 1 MiB，只打印日期、方向、数量基数和状态。缺口与部分成功均非零退出。

- `ricequant.CNYFixings` 注册 `ricequant / CN / fx.reported_cny_fixing / day / online`。以 `ricequant.FixingEndpoint()` 查询，`FixingQuery.Pair` 用币种代码，`Dates` 不接受未指定日期的默认回溯。每次只请求一个 `fields` 字符串和 `tenor=spot`。不以倒数或第三币种补充未提供的币对。
- `ReportedFixing.Key` 标明方法、市场、币对、上海业务日、时区及 `fx.CNYFixing`。`Field` 是源列名。`Quantity` 单位的基准币对应 `Rate` 单位的计价币，精度按原文小数位保留。属于即期中间价序列，并非可成交买卖盘。`Convert` 复用[单价换算](../fx.md)，仅在指定显示精度舍入，结果标为派生。
- 业务日没有首次公开时刻或修订链。`Meta.Collected` 是 SDK 实际取得时间，无法据此推断行业定盘时刻、交割日、延迟或历史可知版本。若需回放当时已知的报价，另核原件、首次公开与历次订正，使用 `fx.FixingEndpoint()` 的自备资料路径。与 [ECB 参考价](ecb.md)分开查询。v0.1.0 的自备资料接口仍保留。

| `Pair.Base` | `Pair.Counter` | 米筐原始方向 | 每条原报基数 |
| --- | --- | --- | --- |
| JPY | CNY | `100JPY/CNY` | 100 日元 |
| AUD、CAD、CHF、EUR、GBP、HKD、NZD、SGD、USD | CNY | 如 `USD/CNY` | 1 单位外币 |
| CNY | AED、DKK、HUF、KRW、MOP、MXN、MYR、NOK、PLN、RUB、SAR、SEK、THB、TRY、ZAR | 如 `CNY/KRW` | 1 元人民币 |

[国家外汇管理局的发布口径](https://www.safe.gov.cn/safe/rmbhlzjj/index.html)分直接与间接两类，页面均按百单位展示。逐项对照时先匹配币对、方向、日期和基数，不可将其数值原样当成米筐的每单位报价。网站公开展示不代表允许无人值守采集。

## 缺口与恢复

使用 HTTP 通用的 UTF-8 CSV 规则和本方法的 DataFrame 说明，只接收表头 `date` 与所选原报列，日期按 `YYYY-MM-DD`，行按业务日升序返回。方法的真实 CSV 仍待确认。头部无报价行时为 `NotCovered`。空单元格按缺报处理，缺自然日按连续范围记录 `fx.ErrDate`，不推断休市或停报原因。连续休市可能在跨日查询中产生部分结果。不会沿用前值。

重复日没有版次可供选择，整日按 `ricequant.ErrHistory` 隔离。负数、零、非法数值及越界日期均报数据错误。列数错位与解析中断保留可用日期和缺口。`Complete` 只证明请求内各自然日有且仅有一条有效报价。版次、当时可见性、报价的市场终值和可交易性均须另证。

恢复时在无本地替换的独立工程，从本人服务器逐次核对美元、日元及至少一个间接标价币种的两个业务日、休市日、缺报和延迟。按本人获权的正式原报对照实际列名、方向、基数、小数位、时区和日期。保留差额与实际取得时间。若协议或授权和已知说明不同，先停用并核实。

# <a id="massive"></a>Massive 美国商品期货合约与场次

## 两层权限

2026-12-31 核对 [Massive 行情条款](https://massive.com/legal/market-data-terms-of-service)第 1、4.3、5、8 节及 [CME 订阅附录](https://www.cmegroup.com/market-data/files/ILA-Subscriber-Addendum-june-2026.pdf)第 4 至 7 条。用户必须自行核实全部条件后才能使用 [massive](../../massive/client.go)。

1. 核实本人账户已有该产品及场所的 API 权限，个人非商业研究、使用程序、实际运行地点和环境、保存和本人查看均在许可范围内。CME 非专业档还涉及有效期货交易账户、从业及自有资产管理等资格，不凭个人身份或持有 Key 推定满足。
2. CME 对非展示用途要求直接许可。SDK 只为本人已另行核准对应后台处理方式的使用者接线，逐项提供 `Grant{Product, Venue, CMENonDisplay}`。历史档或免费档本身不证明持有该许可。仅持展示权限不能用于本接入。若另有展示需求须再核展示许可。使用者负责设备和访问管控、报告与审计记录，包括附录第 7.1 条所列最近五年计量记录。
3. 只能按许可留存，不能向其他使用者展示、转发、代查、建立共享服务、用原报编制基准或另算结算价。降档后重新核对所含数据和时间范围。授权结束时停用并依条款及时清除失去许可的原件、存储副本与缓存，第 8 节的最长期限为 30 天。SDK 不代签、不开户、不自动购买或启用后备来源，也不保存原件。

[个人期货档报价](https://massive.com/pricing?product=futures)在核对日按月分别列 Basic 0 美元、Starter 29 美元、Developer 79 美元、Advanced 199 美元，历史范围依次为 2 年、2 年、5 年、7 年以上。另核交易所费用、所在地、时效和账户实际授权。[Basic 每资产类别每分钟 5 次](https://massive.com/knowledge-base/article/what-is-the-request-limit-for-massives-restful-apis)。同一客户端所有产品和场所共用每分钟 5 次滑动窗口和一条并发请求，即使高档也不提升。用 `Windows` 叠加更紧的限制。多实例、其他进程和账户总量由持有人统一管理。

`Config.Environments` 只列准许的 `Local`、`Server`、`Scheduled`。实际运行通过 `guanchao.WithEnvironment` 选择，对应内置准入仅限 `admission.PersonalResearch`。按[官方 REST 认证](https://massive.com/docs/rest/quickstart)通过 HTTPS 请求头 Bearer 送出凭据，使用受信的单跳传输，禁止记录请求头、页链接和原文。拒权、过期和限流即停。取得新授权或额度恢复后再由持有人决定是否调用。

## 两个独立请求

- [Contracts](https://massive.com/docs/rest/futures/contracts) 对应 `massive.ContractEndpoint()`。传简码、完整交割年月和一个美国交易日。只取指定日期的一个合约，核原报简码、资料日、产品、[场所 MIC](https://massive.com/knowledge-base/article/do-massives-futures-plans-include-vix-futures-or-exchanges-like-ice-and-eurex)、在市状态及日期关系。分别保留首末交易日和合约最终结算日。最终结算早于首次交易或早于明确在市的资料日时拒绝使用，不要求末交易日与结算日相同。`Active` 只表明处于可交易日期范围。2025-03-12 前按文档允许 `type` 和 `provider_id` 为空。此后缺报单列，明确组合合约拒绝。接口档案始于 2017-04-03，实际历史取决于本人档位。
- [Aggregate Bars](https://massive.com/docs/rest/futures/aggregates) 对应 `massive.SessionEndpoint()`。只接受调用方已核实的同日 `Contract`。资料必须能确认末交易日所属月份、处于交易有效期且未截断。未核实则停。按源协议用前一自然日作为 `window_start`，请求 `1session`，不以自然日拼接夜盘。不自动调档案接口。回包须匹配简码和 `session_end_date`。`WindowStart` 按[上游纳秒 UTC](https://massive.com/docs/rest/futures/overview)保存，另保留 `America/Chicago` 场次时区。窗口日期、首笔成交、实际开闭市和上海日期不可互换。休市或无成交可能没有行，不据空行推定无交易。
- `Close` 表示窗口内最后价格，`Settlement` 是上游另报的该场次结算价，不受当场成交高低价约束。未返回结算就留空，不用末笔、昨收或最终结算日推算。`Volume` 以合约份数计，`Transactions` 以成交笔数计。原报可随盘中进展和后续结算更新，不作最新成交、已收盘或已定稿承诺。`Delayed` 只报告显式 [DELAYED](https://massive.com/knowledge-base/article/how-quickly-can-i-access-massives-market-date)，`OK` 不能证明实时。没有可靠延迟量或最后成交时点时不填。
- 选择 `GC`、`HG` 或 `CL` 的单月简码，不选主力，不续接换月。按 [CME 月码](https://www.cmegroup.com/month-codes.html)和年份末位核对简码，再核最后交易日的完整年月以区分相隔十年的同名合约。只校验所属月，不推算节假日或精确到期日。下表按标准合约列报价分母和规模，原数不乘合约规模。账户实报缩放尚待持有人逐项验证。

| 产品 | 市场 | 标准价格单位 | 合约规模 | 核对末交易月 |
| --- | --- | --- | --- | --- |
| [GC 黄金](https://www.cmegroup.com/rulebook/COMEX/1a/113.pdf) | COMEX，XCEC | 美元/金衡盎司 | 100 金衡盎司 | 交割月 |
| [HG 铜](https://www.cmegroup.com/rulebook/COMEX/1a/111.pdf) | COMEX，XCEC | 美元/磅 | 25,000 磅 | 交割月 |
| [CL WTI 原油](https://www.cmegroup.com/content/dam/cmegroup/rulebook/NYMEX/2/200.pdf) | NYMEX，XNYM | 美元/桶 | 1,000 桶 | 交割前月，可跨年 |

## 边界与复核

[示例](../../examples/massive/main.go)默认不取数。已有相应许可者自行安全设置 `MASSIVE_API_KEY` 后，按实际获权日期和合约运行。例如 `go run ./examples/massive -personal -cme -server -venue XCEC -ticker GCJ6 -delivery 2026-04 -day 2026-01-07`。参数是调用方的声明，不能代替持权证明。示例先查档案，仅在完整且允许继续时再查一个场次，最多两次，输出只供获权本人查看。

错票、日期冲突、多行歧义和无法确认的身份拒绝使用。无行返回 `ErrNotCovered`。有效行的个别字段缺报或异常时检查 `Failures`，数量零与缺报分开，[负油价](https://www.eia.gov/TodayinEnergy/detail.php?id=43495)保留。`ohlc` 错误表示高低开收相互矛盾，勿使用该组原数。出现后页链接时报告 `ErrTruncated`，不跟随或回传链接。档案的 `Received` 与行情的 `Received` 分别记录本次收到时间。

目前仅完成协议与受控响应验证。没有 Massive 账户和 CME 用途授权凭证，未实调。恢复后须在本人服务器非交互、无本地替换的独立工程中按实际档位核验两市场、各品种不同月份和交易日，包括跨年与夜盘、交易所正式合约表、价格单位、缺报、异常和结算变更。不得将[匿名品种数据或记账参考值](commodities.md)当作持权合约实证。

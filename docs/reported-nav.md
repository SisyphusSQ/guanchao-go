# 基金单位净值与累计净值原报

[运行示例](../examples/reportednav/main.go) `go run ./examples/reportednav -product unit`。可改选 `cumulative` 或 `etf`，默认只核对参数与准入。先确认本人有权使用所选产品、环境和额度，再在个人服务器私有环境设对应的 `LIXINGER_TOKEN` 或 `QUANTSONAR_API_KEY` 并加 `-online -server`。仅发一次请求，列出行数与缺口数，部分结果也返回非零状态。不要输出密钥、原文或受限数据。

`Days` 是请求的净值日，按升序给出且不重复。来源按上海时间查询首尾闭区间，仅返回指定日期，不按前一个交易日或最近披露日补值。区间内其余日期仍可能消耗流量与行数额度。净值按每一份的货币主单位读取，`Currency` 为本人事先核实的计价币种。两家均未在所列字段保证币种回显。货币基金的每万份收益、估算净值、IOPV 和场内成交价不能填入此处。

## <a id="lixinger"></a>理杏仁开放平台

上海 2026-12-31 核对[单位净值](https://www.lixinger.com/api/open-api/html-doc/cn/fund/net-value)及[累计净值](https://www.lixinger.com/api/open-api/html-doc/cn/fund/total-net-value)。分别核实[本人账户、个人服务器及留存许可](sources/lixinger.md#lixinger)，在同一个 `lixinger.NewClient` 中显式选择。与其他产品共享单并发和本人确认的滑动窗口。没有免费额度假定。每个端点单独 POST，令牌只用于对应的获权地址。

| 产品和能力 | 入口 | 内容 |
| --- | --- | --- |
| `FundNetValues` · `fund.reported_unit` | `FundNetValueEndpoint()` | `netValue` 单位净值。另列 `backwardComplexFactor` 后复权因子 |
| `FundTotalNetValues` · `fund.reported_cumulative` | `FundTotalNetValueEndpoint()` | `totalNetValue` 累计净值，保留来源口径 |

`FundDailyQuery` 还需本人已核对的六位来源代码和正数 `Limit`，首尾跨度最多十年。接口按最近行数截取。官方示例只有日期及数值，无代码回显时按请求归属，`Echoed` 为假。若实际回显不一致则拒绝该行。数据日期中的零点不代表已披露。两次响应没有同版承诺，不能仅因同日就拼成整行或以因子反推另一列。来源未给逐版发布时间。

## <a id="quantsonar"></a>QuantSonar 沪深 ETF

上海 2026-12-31 核对 [REST 文档](https://quantsonar.com/docs)、[产品清单](https://quantsonar.com/capabilities)与 [OpenAPI](https://quantsonar.com/openapi.json)。`quantsonar.ETFNetValues` 为 PRO 的 `nav`，使用[已核账户和环境](sources/quantsonar.md#quantsonar)。PRO 单并发按每分钟 200 次控制间隔，混选 FREE 产品时整个客户端按每分钟 30 次及滚动 24 小时 100 次限制。账户内调用者共同核算额度。

`ETFNAVEndpoint()` 对应 `etf.reported_nav`。用 `ETFDailyQuery` 传本人确认的场内 ETF 标识、币种及净值日。请求 `GET /v1/etf/nav`，按 `symbol` 及日期区间查询，逐行匹配场所后缀、代码和 `nav_date`。保留 `unit_nav`、`accum_nav`、`accum_div` 累计分红、`adj_nav` 复权单位净值以及两个资产原数。资产口径、累计分红倍率与分红再投规则均待独立核实。不得从累计净值与单位净值之差直接认定当日现金分配。缺 `ann_date` 或公告日晚于接收所在的上海日期时，保留原报并报时间不确定。公告日和 `update_flag` 都不能证明更正时刻。

## 版本与核对

- `Meta.Collected` 只说明取得本次响应的时间。用[基金目录](fund-reference.md)核实真实份额代码、场所与币种。取得本版独立披露依据后可调用 `v.ReportedNAV.Disclose(ctx, directory, cutoff, published, version)`。该方法按净值日、截止时点查完整目录中的唯一份额，只接受当时可知的披露。跨时区披露日期横跨原报公告日边界、或只知日期而在当日查询时会报 `model.ErrTimeUncertain`。如需个人实际已知范围，另核当时是否已取得该版本。
- 按同一来源和口径把独立核准的版本交给 [fund.NewNAV](fund-nav.md)，`Lookup` 在每个请求日只选择截止前的可见整行。不同版本不拼接。单有累计净值时，`Lookup` 保留累计值和缺单位净值提示。没有依据时每次分红和申赎状态都留空。
- 空数组不能证明没有净值，返回 `model.ErrNotCovered`。坏行、缺日、零值或同日多行保留可用数据与错误。重复日期不挑选新旧，报告 `model.ErrVersionConflict`。达到理杏仁指定行数或 QuantSonar 6,000 行警戒线会保留截断提示。可在获权预算内缩小区间。认证失败、拒权和限流即停，没有自动换源。
- [招商中证白酒 2021 年度第三次分红公告](https://static.cninfo.com.cn/finalpage/2021-12-29/1212043527.PDF#page=2)和[年报](https://www.cmfchina.com/upload/20220330/202203301648632282985.pdf#page=20)用于独立核对两类份额。基准日为 12 月 24 日，场外 12 月 31 日除息，场内次年 1 月 4 日除息。A、C 的现金划出日期又有区别。比较份额净值不套用场内价格的除息日期。
- [份额与更正](../fund/reported_test.go)、[理杏仁](../lixinger/fund_nav_test.go)、[QuantSonar](../quantsonar/etf_nav_test.go)覆盖受控边界。尚无已授权的本人凭据或真实 API 返回。恢复后在无本地替换的独立模块中，用同产品多份额、两市 ETF 和跨分红日期的实数核对日期过滤、原数、累计口径、公告、更正、截断和拒权。留存、显示和再分发另核。不自行开通。

# 沪深指数报价、分时与滚动日线

相对 v0.1.0 增加三条独立查询。原[指数文件](index-series.md)、[名录](index-directory.md)及历史日线调用不变。只处理本人已核实的沪市 `000xxx` 和深市 `399xxx` 场所标识。代码形态检查不能证明在用、发布机构或编制版本。未覆盖北市和其他代码。

`index.QuoteRequest` 要求 `CN`、场所、`index`、六位场所代码及按原件核对的 `Publisher`。例如 `000001.SH` 指数不能用 `000001.SZ` 股票替代。[示例](../examples/indexquotes/main.go)以[沪深两所联合发布资料](https://big5.sse.com.cn/site/cht/www.sse.com.cn/market/sseindex/diclosure/c/c_20150911_3984893.shtml)和[深交所答记者问](https://www.szse.cn/www/aboutus/trends/news/t20150323_518585.html)中的首发机构标注沪深 300 与深证成指。发布方由调用者提供，不能当作接口回显，也不能据此合并 000300 和 399300 的行情或版本。

```sh
go run ./examples/indexquotes
go run ./examples/indexquotes -mode minute -days 5 -index sz399001
go run ./examples/indexquotes -mode day -index sh000300
```

默认不读密钥、不联网。核实所选产品有权用于本人非商业研究、本人设备或个人服务器、查询范围与共享余额后才加 `-online`，个人服务器另加 `-server`。每次只发一个请求，拒权、限流或失败即停。无自动重试、代购、轮询或切换产品。留存、展示和分发另核。SDK 支持显式声明 Server 和 Scheduled，调用者负责调度。

## <a id="tickflow"></a>TickFlow

- `tickflow.NewIndexQuoteClient` 仅注册 `index.ReportedQuoteEndpoint()`，以 `Confirmed` 限定本人已获沪深指数 REST 账户权限的标识及发布方。示例读取 `TICKFLOW_API_KEY`。名录、股票及推送权限均不推出本产品权限。单客户端单并发、间隔至少 6 秒，其他客户端共享同一账户预算，按账户实际条件收紧。
- 2026-12-31 上海核对 [OpenAPI](https://docs.tickflow.org/zh-Hans/api-reference/openapi.json) 中的 `/v1/quotes?symbols=000300.SH` 及 `Quote`。按原报 `region`、完整 `symbol`、毫秒时间戳和独立接收时刻检查。上海交易日期由行情时间换算，保留原 `Session` 如 `closed` 或 `lunch_break`。实时报价权限及延迟承诺尚需逐产品确认。
- 最新、昨收、开高低和涨跌差均按**指数点**读取。成交量为整数原报，成交额保留十进制原数。单位和统计范围未证实，不套用个股币种、手数或个股扩展字段。`v.Change(8, model.RoundHalfEven)` 仅以同条正昨收与正现值计算点数差和比值，0.01 即涨 1%。缺值或零基准时不可算，零成交量单独保留。

## <a id="ashareapi"></a>AShareAPI

- **账户分时**使用 `NewAccountClient` 的 `IndexMinute` 与 `index.IntradayEndpoint()`。示例读取 `ASHAREAPI_KEY`。按[分时协议](https://ashareapi.com/docs/endpoints/minute/)核实本人标准或更高档账户及条数计费，单客户端每分钟最多 120 次请求，可以加严。每两条折一次，241 条约计 121 次，五日档可能更多。`Days` 仅 1 或 5。每日 HHMM 为来源分钟标签，价格按点，量为累计原数，金额在各分钟的累计定义和量额单位未证实。只查单指数，回显代码必须一致。单日缺日期时不填收包日，五日档缺日期则不能安放该行。成交统计范围和全天应有点数均待单证。
- **匿名滚动日线**使用 `NewClient` 的 `IndexRollingDays` 与 `index.RollingDaysEndpoint()`。按[日线协议](https://ashareapi.com/docs/endpoints/kline/)明确传场所前缀、`period=day`、`count=2`。共享匿名脚本额度，单客户端间隔至少 35 秒，同出口合计每分钟最多 2 次、每日最多 2000 行或次。匿名服务约五分钟刷新，不等同于实际延迟。接口通用说明给出前复权口径，未证明与发布方原始点位完全相同，不再次复权。
- 日线 `RollingRank` 从 1 开始，沿用原始降序位置。首行可能是前次交易日，坏首行不能把次行提升为最新值。缺代码回显时 `Echoed=false`。原报 `last` 为滚动值，缺确切时刻、昨收和定稿证据。即使收盘后也不能当成官方终值。重复日期不选其一。按来源说明，上海收包当日指数成交量为股，有更新一日佐证的历史行按手，1 手为 100 股。仅有较早日期且无法排除跨日缓存时不填单位。金额按元，换手原报为百分数。两行的统计样本未核准，不能相加或据此推断成份股覆盖。

## 核对时效、缺期与消费结果

1. 对 `ReportedQuote` 检查 `FreshnessAt(观测时间, 最大年龄)`，跨日、来源标旧或超窗会标为 `Stale`。当日仅有日线、缺点位或降级无法核实则为 `FreshnessUnknown`。`InWindow` 只表示原报时间在窗口内。闭市、午休与停更需要结合原报场次、[交易日历](calendar.md)和个人获权的指数发布频率判断。就同一时刻比较个股、板块和指数时须都有原报 `At`，先核时间定义、时区和粒度，再比较 `At.Time()`。日期或收包时刻相近只说明采集窗口接近。
2. 将已核当日场次和指数发布约定得到的严格升序分钟标签传入 `index.MissingMinutes(q, result, expected)`，仅检查指定标签是否有有效点位。无日期报 `ErrTimeUncertain`，错市场、越过覆盖和重复标签不任选一条。不要用连续 241 分钟跨过午休，或认定同名标签就是一分钟 K 线的右端。标签检查不取消来源原有缺口。
3. 同时读取 `Records`、`Failures` 和返回错误。原报量额范围未确认会带 `index.ErrUnverifiedTurnover`，匿名另报 `ErrTimeUncertain`。缺列、协议冲突、限流和降级可能与有效行并存。空响应为未覆盖。示例有缺口时非零退出，不能重试掩盖错误。

2026-12-31 上海时间 10:30，个人服务器使用无替换版本 `1c63f66208bd` 查询沪深 300 匿名滚动日线。HTTP 200 没有 `Retry-After` 头，业务响应为 `ok=false`、降级、零行，要求等待 60 秒。查询同时匹配 `model.ErrNotCovered` 和 `model.ErrRateLimited`，第二只指数未发出。当次等待时长取自传输观测。后续版本已用相同条件的受控响应核对 [`ashareapi.RetryAfter(err)`](reported-quote.md#ashareapi) 可读出一分钟，未补发线上请求。

三项均已按公开协议和受控传输开发。未将匿名日线计作实时验收。个人服务器持续消费还需在获权后使用无替换模块核对沪深 300 及第二个实际指数的盘中和收盘、同刻个股及板块、时效、间断、恢复和账户额度。不保存受限原件。

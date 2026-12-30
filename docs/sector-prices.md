# 板块快照、历史日线与分时

原报按来源、板块原码和业务日期分别读取。即使同名，也不能把 AShareAPI 的 `pt` 代码与 QuantSonar 原码当作同一条序列。两者均没有经核准的完整分类版本及变更链。另有[分类档案](concepts.md)时，须核对该日期的来源、代码、有效区间、披露时刻和分类版本。由当日有效成员报价计算的 `sector.Board.Mean` 是有效样本的等权涨跌比例，不能覆盖板块原报或作为其昨收基准。

[示例](../examples/sectorprices/main.go)默认不联网。以下命令分别检查四个请求，不读取凭据。示例代码来自各家接口说明，不表示它们是同一个板块。

```sh
go run ./examples/sectorprices -product quote
go run ./examples/sectorprices -product daily -code pt01801085 -dates 2026-12-28,2026-12-29,2026-12-30
go run ./examples/sectorprices -product minute -window 1
go run ./examples/sectorprices -product concept -code BK0425.DC -day 2026-12-30
```

用于本人非商业研究时选择 `admission.PersonalResearch`、目标来源及 `model.MethodOnline`，如实声明 Local、Server 或 Server 与 Scheduled。须先确认产品、标识、个人服务器权限及本次费用。给示例加 `-online` 只发对应产品的一次请求，`-server` 声明本人服务器。仅打印汇总；遇到部分结果也以非零状态退出。禁止写入请求、认证头及原报到共享日志，不对外提供查询、展示或转发，长期留存需另核。遇拒权、额度、限流或条款变化立即停用受影响路径，不换源或重试。

<a id="ashareapi"></a>
## AShareAPI 原报

2026-12-31（上海）核对[用途条款](https://ashareapi.com/terms/)、[定价](https://ashareapi.com/pricing/)、[端点支持范围](https://ashareapi.com/endpoints/)和[编码差异](https://ashareapi.com/docs/migrate-from-eastmoney/)。只查本人已经确认的 `pt` 加八位数字原码。上海业务日期和实际取得时刻 `Received` 分开。供应商可能更换上游，`Upstream` 只是响应标签，不能据相同标签推断独立来源、相同定义或连续版本。两种客户端均要求可信单跳传输。

### 匿名日线和延迟快照

本人接受条款后，可用 `ashareapi.NewClient` 显式选用 `SectorDaily`、`SectorQuote`。两者共用[匿名预算](sources/m2-free.md#market)，同一客户端单并发、至少间隔 35 秒，单板块、单次最多 30 行，同出口按脚本每分钟不超过两次、滚动 24 小时不超过 2,000 行统筹。多个客户端和进程需另行共用预算。无凭据，不请求分钟或账户产品。

| 入口 | 请求和范围 | 原报边界 |
| --- | --- | --- |
| `SectorDailyEndpoint()` | [kline](https://ashareapi.com/docs/endpoints/kline/)，`SectorDays{Code, Days}`，严格升序的应有交易日，首尾最多跨 30 个公历日且早于上海当日 | 单次请求 day、起止日和区间公历日数。只核对指定日。缺日逐日标注，重复日隔离，`range_capped` 明示裁剪时报截断。接口日线通用口径为前复权，不推断板块另有复权因子 |
| `SectorQuoteEndpoint()` | [quote](https://ashareapi.com/docs/endpoints/quote/)，输入一条板块原码 | 只读最新的首行，不用旧行填补。匿名档约五分钟刷新，仅有日期，报告 `model.ErrTimeUncertain`。缓存年龄表示供应商上次成功取得数据至今的时长，不能据此生成行情时刻 |

两者返回 `SectorPrice`，`Product` 标明入口。未回显标识时按单请求归属，`Echoed` 为假。开、高、低、现值或收盘均按点位。量、额和换手率按接口通用说明标为手、元和百分数。未核板块所含成交、每手对应及涨跌基准，报告 `ErrSectorBasis` 和 `model.Partial`。不能照搬股票每手数量或按大盘汇总。列缺失为 nil。缓存过期、降级和明确等待另带失败范围，服务建议等待期内不发新请求。

### 已获权的板块分时

使用 `ashareapi.NewAccountClient` 显式选用 `SectorMinute`，以 `SectorMinuteQuery{Code, Days}` 调用 `SectorMinuteEndpoint()`。仅限本人已持标准版或以上[分时](https://ashareapi.com/docs/endpoints/minute/)权限及对应服务器、调用和费用预算。只由账户客户端向 `/v1/minute` 注入 Bearer Key，示例取 `ASHAREAPI_KEY`。账号端单并发、每分钟最多 120 请求，`AccountConfig.Windows` 可加严。服务按返回条数计费，通常两条折一次，单只不超过 30 条按一次计。单日 241 条约计 121 次，五日费用可能更高。请求窗口不代表余额，不自动试用、充值或转为匿名请求。

- `Days=1` 是当日档，`Days=5` 是近五交易日。其他值在请求前拒绝。`SectorPoint.Clock` 是上海时分 HHMM。没有回显日期的当日档保留时分，`MinuteLabel()` 报 `model.ErrTimeUncertain`。五日档要求逐行有日期。带日期的分钟标签晚于实际接收时刻时，隔离该行。只在来源日期和时分都能确认时才生成分钟标签。
- 分时价格以点计。成交量保留累计原数，单位及范围未知。板块缺成交额，其他标的 15:30 末点的累计金额口径不适用。不能从相邻行推算分钟量。无明确开市期间、分类版本、上下游发布时间和完整性保证。重号冲突行全部隔离，`minute_coverage` 提醒另核应有时段。只比较同交易日、同窗口、同口径且可知的记录。盘后、停更、缺失及日期不明都不能沿用相邻窗口的最近值。

<a id="quantsonar"></a>
## QuantSonar 单日指标

2026-12-31 核对[产品说明](https://quantsonar.com/docs)及[字段](https://quantsonar.com/openapi.json)。本人须已持有 PRO [概念产品](concepts.md#quantsonar)和所用环境权限，示例取 `QUANTSONAR_API_KEY`。选 `quantsonar.Concepts` 并调用 `ConceptMetricsEndpoint()`，使用已有 `ConceptQuery`。一次访问 `/v1/market/concepts` 即取得名录标签和指标，无需重复请求名录。沿用同日过滤、冲突隔离、6,000 行截断及[账户限额](sources/quantsonar.md#quantsonar)。

`ConceptMetrics` 保留原报涨跌幅、领涨股名称与原码、领涨股涨跌幅、换手率、上涨与下跌家数和总市值（万元）。缺失与真实零区分。没有明确的涨跌基准、倍率、换手分母、分类版本或盘中时刻，返回 `ErrConceptBasis` 和部分结果。总市值不能充当成交额，原报没有板块点位。原有 `ConceptEndpoint()` 只查标签，调用方式和返回类型不变。

## 取证范围与恢复

2026-12-31 上海约 00:55，本人服务器按[板块表的示例代码](https://ashareapi.com/docs/endpoints/sector/)对消费电子 `pt01801085` 匿名核对一次日线和一次快照，分别取得 2026-12-28 至 12-30 三行、11-19 至 12-30 三十行。两者未回显代码、分钟或秒，无明确过期或降级标记。检查两份响应的三个重叠日，开盘、收盘、量、额及换手率分别三日数值相同，最高与最低分别仅两日相同。两份结果仅作协议核对，同源标签不构成交叉验证，未将快照中的历史行写入日线。没有保留原件。

尚无账户分时或概念产品实测。独立工程须在对应版本、无本地替换、获权个人服务器上跨板块、日期和实际盘中窗口，核对发布时间、成交范围、时点和分类变化。再验证中断、过期、换源、拒权及恢复。只有日期的匿名响应不能通过严格盘中对时验收。

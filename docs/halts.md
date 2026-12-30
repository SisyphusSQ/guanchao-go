# 停牌、复牌与行情缺报

`security.NewHalts` 将用户自备的正式停复牌资料与[场所日历](calendar.md)、[上市阶段](history.md)关联。只解释交易状态，不生成日线，不用价格、成交量或行情空缺推断停牌，也不承诺订单能够成交。

[沪深北停复牌历史与公告核对](stock-suspensions.md)说明裸码文件、实际复牌证据和跨市场样本。

## 运行与接入

在仓库根目录运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/halts`。[合成示例](../examples/halts/main.go)比较两次查询。5 月 14 日查 13 日时，只有预告，显示 `unknown`。取得 15 日的确认后，再回放五天。首日为个股停牌，随后两日场所休市，第四日有实际复牌依据。第五日缺报价又无正式状态，输出 `unknown missing` 并报告 `halt` 资料缺口。

1. 用 `security.NewHalts(source, cal, history, inputs)` 提供自定义来源标识、单场所日历、历史状态及 `[]security.HaltTimeline`。每份输入按[名录稳定键](directory.md) `ID` 与 `Scope` 归组，市场及场所须匹配日历。没有停牌记录的证券可提供空的 `Periods`。构造后支持并发只读查询。
2. `h.Lookup(ctx, security.HaltQuery{Scope: scope, ID: id, Dates: dates, AsOf: cutoff})` 按交易日期闭区间逐日返回 `model.Result[security.HaltDay]`。指定非零 `At` 时，`Dates` 的首尾须为同一交易日。用绝对时刻定位场次，允许跨午夜。
3. 也可用 `h.Register(client)` 注册 `security.halt`，再通过 `security.HaltEndpoint()` 与 `guanchao.Selection{Source: source, Method: model.MethodCustom}` 按[客户端契约](client.md)取单页或完整结果。声明包括 `day` 和 `instant` 两种粒度，日期范围取自日历。结果按日组织，精确点查时刻保留在 `At`，停复牌时刻保留在 `Events`。状态是依据多份资料得出的判定，批次标记为 `OriginDerived`。

沪深北股票按 `Asia/Shanghai` 将 `At` 换算为自然日，必须与查询的单日相同。例如 `2024-03-01T16:00:00Z` 已是上海 3 月 2 日零点，按 3 月 1 日查询会返回 `model.ErrInvalidRequest`，按 3 月 2 日查询才判断当天是否休市。这一校验先于场次与个股状态判断。[点查示例](../examples/suspensions/main.go)使用 UTC 时刻核对临停和复牌。跨夜品种仍按日历中实际所属场次处理。

`Register` 默认仅限本机。通过 `h.RegisterFor(client, env)` 声明[其他使用环境](client.md)前，须确认日历、上市状态和停复牌资料均允许这些用途。停复牌端点不自动注册所用的日历或上市端点。

## 事件和版本

每组的 `Periods` 为 `[]security.Period[security.Halt]`，每一版对应一个有独立依据的状态区间。

| 输入 | 含义 |
| --- | --- |
| `Key`、`Published`、`Revised`、`Reference` | 事件键、首次公开时间、延长或更正披露时间以及可公开的参考编号。每次延长、变更预计日期或确认复牌都提交一份完整新版本，保留原键、首次时间与旧版。不要将新版本已知的信息填回原版 |
| `Dates` | 有依据覆盖的交易日期闭区间。只有一天的声明就填同一首尾日。区间结束本身不构成复牌确认 |
| `Value.Status`、`Reason` | 个股停牌填 `Halted` 并注明原因。来源明确证明未停牌时才填 `NoHalt`，该值按整日解释，不能附停牌时段或复牌时间 |
| `Value.Interval` | nil 表示整日。盘中暂停填单一交易日内的绝对时间左闭右开区间。开始时刻与结束前最后一个瞬间都要落在该日的有效场次。多次暂停分别建键 |
| `Value.Expected`、`Value.Actual` | 分别记录预计和实际复牌，均使用 `Resumption{Day, At}`。只有日期时省略 `At`，不补零点。整日停牌的实际复牌日必须晚于已确认停牌的最后一日。盘中同日实际恢复要给出精确时刻，不能早于暂停区间结束 |

选择版本时先按 `AsOf` 核对披露可见性，再看当期有效范围。只有日期的公告在当天不能确定已知。保留当时所见的预计复牌日，过了该日期也不生成复牌。实际复牌按以下两种精度分别处理。

- 只有 `Actual.Day` 时，按所选版的 `Revised` 核实确认日期，初版用 `Published`。换算到场所时区后，整段披露日期早于复牌日会返回 `security.ErrHistoryConflict`。日期范围横跨复牌日前一天和当天时返回 `model.ErrTimeUncertain`。两种情况均保留未知和部分结果，不返回这条实际复牌记录。把查询截止时间往后推不能消除同一版本的证据问题。
- 已独立核实准确时刻时，`Actual.At` 不能晚于 `AsOf`。沪深北股票的时刻换算至上海后必须与 `Actual.Day` 同日，即便只查询停牌日，错日的事件也会报冲突。复牌日的场次仍按交易日历核对。跨午夜品种可在所属交易日的前一自然日复牌，须给出准确时刻。

同日临停通知可以在复牌时刻之前公布，SDK 不把其公布时刻当作恢复时刻。预计时间已到仍须有实际复牌依据。若来源后来才确认，保留最初的 `Expected`，在确认版本中新增 `Actual`。资料实际收到更晚时，调用方还应将输入限制在截止时刻已取得的版本内。

## 判定顺序与返回值

| 顺序 | 检查 | 结果 |
| --- | --- | --- |
| 1 | 日历及点查场次 | 全天休市为 `MarketClosed`。非交易场次为 `OutsideSession`。未知日历或点查缺少场次时停止判断 |
| 2 | 当时的上市阶段 | `Listed`、`DelistingPeriod` 继续核对。上市前、暂停上市、交易结束或摘牌为 `ListingInactive`。风险警示和缺少名称都不单独影响此步 |
| 3 | 停复牌证据 | 整日或点查命中暂停区间为 `Halted`。日摘要有盘中暂停时为 `IntradayHalt`，不按整日停牌排除。已核实的复牌日或准确恢复时刻为 `Resumed`，有明确未停牌依据为 `NoHalt` |
| 4 | 独立核对行情 | 可在 `Reports` 按日期提供截止点已知的 `QuoteMissing` 或 `QuoteReported`。结果 `Quote` 原样保留，空值表示没有核对。调用方应先确认行情源及该日期的应报范围，避免把缺少查询权限或场所休市记成缺报 |

`Events` 返回查明的停牌、未停牌和涉及当日的复牌计划或实际记录。交易所公告只证实某个盘中区间时，区间外未提供独立依据的时刻保持 `TradingUnknown`。日级复牌不能证明日内任意一点恢复。休市或缺少上市依据时，不再执行个股事件判定。

区间超出日历声明范围时返回 `model.ErrNotCovered`。范围内的未知日期保留一行 `TradingUnknown`，同时返回 `model.ErrPartial`。按 `Failures[].Coverage` 定位日期，`Object` 取 `calendar`、`session`、`listing` 或 `halt`。资料缺口可用 `errors.Is(err, model.ErrNotCovered)` 判断。记录重叠、时刻与场次冲突时可判断 `security.ErrHistoryConflict`。没有上报行情时，正式状态已知则保留，未知则继续标明缺口。

## 验收与限制

**公开合成回归**。运行 `CGO_ENABLED=0 GOWORK=off go test ./security`。[停复牌测试](../security/halt_test.go)按公告前后重放跨节假日长停、延期及实际复牌，验证盘中区间与午间场次、日历缺失、摘牌和冲突。将行情从已上报改成缺报，确认已知未停牌和状态未知两项结论均不改变。

**人工单项核对**。2026-12-29，独立 Go 模块本地替换 SDK，用两组自行整理的状态事实核对公共客户端。

- [上市说明](https://www.szse.cn/aboutus/trends/news/t20250304_612164.html)、[上午场次说明](https://www.szse.cn/www/investor/knowledge/stock/deal/t20230621_601276.html)和[盘中临时停牌公告](https://www.szse.cn/disclosure/notice/temp/t20250304_612168.html)用于核对一天内的单个事件。日摘要、停牌开始秒、结束前一秒及公告复牌秒均符合手写预期，未覆盖的暂停前一秒保留未知。
- [场所休市通知](https://www.szse.cn/disclosure/notice/t20250925_616324.html)、[发行人延长停牌公告](https://static.cninfo.com.cn/finalpage/2025-10-09/1224696183.PDF#page=1)和[复牌安排](https://static.cninfo.com.cn/finalpage/2025-10-14/1224710057.PDF#page=2)用于核对节前及节后两个有停牌依据的日期、八个场所休市日。复牌安排只作预计，未认定实际执行。

自建资料使用本地组合时刻核验，不将回溯披露提前到历史时点。不据此承诺所有停复牌事件、其他场次、全市场连续覆盖或实际成交。调用方需自行核实[资料取得、处理和留存权限](sources/access.md)。私有样本和公告原文不随 SDK 发布。

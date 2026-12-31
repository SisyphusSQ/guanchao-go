# 按日核对板块涨跌、资金和排名

`directory.Rankings(ctx, client, sector.RankingQuery{...})` 把[自有分类档案](sectors.md)、[股票快照](stock-quotes.md)和[个股分档资金](flow-connect.md)按当日身份对齐。适用于有权在本地处理的境内股票资料。不会下载成分、改选供应商或补造历史。结果用于复核统计口径。

## 手算两个板块

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/rankings`。[示例](../examples/rankings/main.go)使用六只合成股票和一个收盘截面，乙同时属于两个概念。金额均为示例人民币元。

| 成员 | 板块 | 涨跌幅 | 大单净额 | 同日全档成交额 |
| --- | --- | ---: | ---: | ---: |
| 甲 | A | 2% | 8 | 100 |
| 乙 | A、B | 2% | 4 | 50 |
| 丙 | A | -1% | -2 | 50 |
| 丁 | A | 停牌 | — | — |
| 戊 | B | 0% | 缺报 | 缺报 |
| 己 | B | -2% | -1 | 150 |

- A 有两涨、一下跌、一停牌。等权涨幅为 1%，排名第一，甲乙并列领涨。三只有效股票的大单净额为 10，分母为 200，占比 5%。
- B 有一涨、一跌、一平。等权涨幅为 0%，排名第二，乙领涨。资金交集为两只，净额 3，成交额 200，占比 1.5%。戊只贡献行情，故 B 没有资金排名。
- 并集为六只，剔除停牌后应核对五只，行情覆盖 5/5，资金交集 4/5。交集净额为 `10 + 3 − 4 = 9`，分母为 `200 + 200 − 50 = 350`。乙只算一次。并集不代表全市场。

## 查询与回放

```go
r, err := directory.Rankings(ctx, client, sector.RankingQuery{
    Key: key, Level: 1, Day: end, AsOf: cutoff,
    Frames: frames,
    Flow: &sector.RankingFlow{
        Start: start, Selection: selection, Publisher: publisher,
        Definition: definition, Calendars: calendars,
    },
})
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, day := range r.Days {
    fmt.Println(day.Day, day.Key.Version, day.Edition, day.Issues)
    for _, b := range day.Boards {
        fmt.Println(b.Code, b.Rank, b.Leaders, b.Unpriced, b.Flow)
    }
}
fmt.Println(r.Window, r.Union)
return err // 交回部分结果的原因，调用方据此决定是否可继续
```

- **业务日期与信息时点**　`Day` 为目标交易日，`AsOf` 是整次回放的可知截止时刻。每天分别调用 `Members` 选用该日生效且截止时刻可知的版本，原样保留 `Header`、`Issues` 与成员路径及变更日期。固定截止允许使用截至该时刻已知的更正。要重演各日当时已知情况，按不同截止分别查询。
- **体系和层级**　`Key` 限定市场、体系、版本和类型，`Level` 从 1 起。`Codes` 留空选择全层，也可以只比较其中几个代码。多日要求实际版本、覆盖范围、所选节点和父代码相同。缺档、跨版、无此层级或板块不能拼接。档案不完整或有归属疑点时给出已知成员和缺口，当天和受影响窗口都不排名。
- **快照**　每个 `RankingFrame` 提供同一行情来源、一个业务日的一版 `stock.QuerySnapshot` 结果和这版快照的实际可用时间 `Published`。`Quotes.Window.AsOf` 是报价观察上界，不能晚于信息截止。仅知发布日期时当日无法确认可见。未经证实不得把采集时刻当发布时间。额外交易日、重复日、混版和未来报价将被拒绝。
- **行情单查**　`Flow` 留空，`client` 可为 nil，只传目标日快照。盘中需给出 `FreshSince`，只计实际报价时刻在该下界和观察上界之间的记录，含两端。来源明确为当日收盘时填 `Close: true`，未设下界时允许日期级收盘数据。延迟信息保留在原报价中。
- **资金窗口**　填入已注册的 `Selection`、原发布者和一项 `flow.OrderDefinition`。只使用 `flow.Daily` 和对应的收盘截面。`Start` 留空查当日，多日取 `[Start, Day]`，按各场所 `Calendars` 逐日核准，目标日须开市。日历不明或开市日不一致时不合计。某天少给快照仍保留该日资金查询与 `NoSnapshot`。用 `flow.TradingWindow` 可以先求最近 N 个交易日边界，实际覆盖取决于资料。
- **查询成本**　只向指定的来源按每个非停牌证券日调用一次 `flow.QuerySecurityFlows`，多路径和跨板块复用该次结果。自有来源按证券索引原始行号，保留分页顺序及修订。外部适配器应设置截止时间、页数上限和实际授权范围。返回的 `Sample` 在板块和并集间共享，并引用输入报价，使用期间按只读处理。

### 在线资金源要求停止时

即使 `errors.Is(err, model.ErrPartial)` 成立，也要继续用 `errors.Is` 检查 `model.ErrUnauthorized`、`model.ErrRateLimited` 和 `model.ErrQuota`。首次请求或续页遇到任一限制，`Rankings` 就停止向该在线资金源请求其余证券及后续交易日。已核对的净额与传入的行情仍保留。若同时取消，错误也匹配相应的上下文错误。请先核准权限、余量和等待要求，再决定是否重查。

检查各日 `Union.Samples` 即可区分受影响范围。实际失败项的 `FlowErr` 保留来源原因。其后因限制未发送的项，`Flow` 为空，`FlowErr` 同时匹配 `guanchao.ErrBatchStopped` 和限制分类。停牌仍单列，普通单券缺报不停止其余查询。查询前已经从本地档案核对全窗口的分类和成员，行情由调用方提供，停止后不会另查行情或切换分类。

## 计数和可比性

`len(Board.Samples) = Up + Down + Flat + Halted + Unpriced`。有明确停牌证据的 `security.Halted` 单列。盘中临停后已复牌且有有效收盘报价的股票，可参与当日统计。缺价、过期、冲突、未报告涨跌幅、未上市或场所休市均不作平盘。以行情来源实报、未复权且归一为比例的 `ChangeRate` 正负和真零划分涨跌平，不自行选取昨收或复权基准。详细原因见 `Sample.Quote.Status`、`Trading` 及 `QuoteGap`。

行情有效数为涨跌平之和，覆盖率分母为成员总数减确认停牌数。`Mean` 是有效成员涨跌幅的等权均值。来源行业指数可能使用自由流通市值、调样除数或其他基准，不能直接套用该均值。只有正涨幅才有领涨股，最高值并列时按稳定 ID 保留全部。没有有效成员时均值为空。

资金逐日取有效成员、有效行情和同定义净额的交集。同一父级及所选板块并集内按证券稳定 ID 去重。跨日计数单位为证券日，换码后重新按业务日识别。窗口逐日累加，避免用期末名单反推。

| 字段 | 口径 |
| --- | --- |
| `Members − Halted` | 应核对数，等于 `Matched + QuoteOnly + FlowOnly + Neither`。应核对数为零时覆盖率无定义 |
| `Matched` | 实际交集数，除以应核对数得到交集覆盖率。其余三项分别为仅有有效行情、仅有可比净额、两侧都未满足条件 |
| `Net` | 交集内同一档净额之和。无交集时为空。来源、发布方、阈值、方向、算法、币种及估算或观测属性须一致。定义不明、冲突或截断时查 `Sample.FlowErr` 及 `Sample.Flow` |
| `Turnover`、`WithTurnover` | 同一交集内已知全档成交额小计及实际汇入分母的证券日数。分子和分母以定义币种的主币为单位，原始金额和单位保留在逐日记录中 |
| `Share` | 仅当 `WithTurnover == Matched` 且成交额非零时计算 `Net / Turnover`。多日先加金额再相除。不能跨档重复加同一成交额 |

**排名**　板块列表按代码排序，行情 `Rank`、净额 `NetRank`、占比 `ShareRank` 各自按未舍入的值从大到小竞争排名，例如 1、1、3。显示比例保留八位小数，中点远离零。名次 0 表示没有参排。各榜只比较该项完整的板块，净额齐全但分母缺失时只排净额。缺报不设任意容忍阈值，返回 `model.ErrPartial` 及已知小计，领涨股与均值此时也只代表有效子集。零分母可见且不等于缺报。

## 验证与限制

- [合成用例](../sector/rankings_test.go)覆盖调样及换码、停牌、平盘、多人并列、父级多路径、多概念重叠、跨周末、仅一侧上报、分档不符、零分母、可知时间和舍入前排名。运行 `go test ./sector -run Ranking`。自有资金分页的[交错记录用例](../flow/security_flow_test.go)及[单页基准](../flow/page_bench_test.go)可用 `go test ./flow -run FlowOriginalRows -bench SecurityFlowPage -benchmem` 查看。
- **行情单项**　2026 年 12 月 29 日在仓外独立消费者中，以 [2009 年 10 月 30 日首批创业板上市组的收盘报道](https://www.p5w.net/kuaixun/200910/t2646753.htm)核一只证券的收盘及发行价基准涨幅，按[发行人年报第 51 页](https://static.cninfo.com.cn/finalpage/2011-03-28/59177341.PDF#page=51)复核当时身份。以该组作为本地自定义主题，领涨股与[经济参考报](https://www.jjckb.cn/caijing/2009-11/02/content_188354.htm)一致。单股子集上涨家数较全组少 27，等权均值较[报道首日均值](https://www.jjckb.cn/caijing/2009-11/02/content_188355.htm)高 103.49 个百分点。样本不完整，保留部分结果且无排名。
- **资金单项**　同一仓外消费者以[《证券日报》2013 年 3 月 21 日报道](https://www.jjckb.cn/invest/2013-03/21/content_434858.htm)核前一交易日有色金属板块大单净额及一只股票的金额，以[发行人公告](https://static.cninfo.com.cn/finalpage/2013-03-30/62303295.PDF#page=1)核证券身份。按报道的万元单位归一后，板块总额减该股金额相差 260,350,300 元。仅按报道确认该日有交易，未取得配套行情和完整算法。结果保留单项记录及 `flow.ErrFlowMethod`，没有生成可比净额或资金排名。
- 两项均为事后单项事实核对，按资料已公开后的截止回放，使用自定义分组标识。差额反映样本与报道覆盖范围的差异，不能解释为数据错误或其他证券的精确合计。未重建整组行情或供应商历史分类。复核完整榜单仍需获权取得同日成员及调整档案、收盘版本、成交分档算法、逐股净额与全档成交额、日历和相同样本范围的来源汇总。[来源准入](sources/access.md)保持不变。

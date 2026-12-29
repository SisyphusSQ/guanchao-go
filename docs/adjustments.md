# 股票复权、原价与基准日

`github.com/SisyphusSQ/guanchao-go/stock/adjust` 复用[未复权日线](stock-daily.md)与[公司行为](actions.md)。`Prices` 只在本地计算。用户可分别提供有权使用的历史公告、股数和原价，或选择有版本证据的来源因子。复权价可用于可比价格研究，实际报价和历史市值仍应使用原价。

## 运行与手算

在模块根目录运行 `CGO_ENABLED=0 go run ./examples/adjust`。[完整示例](../examples/adjust/main.go) 使用自建数据，输出方向、基准日、除权参考价，以及各交易日的原收盘价、精确倍率和复权收盘价。

```text
forward 2024-07-03 402/7
2024-07-02 100 201/350 57.4286
2024-07-03 60 1 60
backward 2024-07-02 402/7
2024-07-02 100 1 100
2024-07-03 60 350/201 104.4776
```

7 月 2 日收盘 100 元。次日同一原股基数每十股含税派 20 元、送 2 股、转增 3 股。每十股可配 3 股，原基数 1000 股，实际发行 250 股，每股 10 元。实际比例为 1/4。参考价按 `(100 - 2 + 10/4) / (1 + 2/10 + 3/10 + 1/4) = 402/7`。以前一天为锚，次日收盘 60 元折为 `60 × 350/201` 元。以次日为锚，前一日收盘折为 `100 × 201/350` 元。

[跨两次除权的手算用例](../stock/adjust/prices_test.go)另设 7 月 4 日收盘 63 元，5 日两股拆成三股，收盘 45 元。第二个参考价 `63 ÷ 1.5 = 42`，两步累计倍率 `(350/201) × (3/2) = 175/67`。以 5 日为锚，2 日收盘变为 `100 × 67/175 = 38.2857`。改以 4 日为锚，2 日为 `57.4286`，3、4 日保留 60 和 63，5 日为 `45 × 1.5 = 67.5000`。

## 查询与锚点

```go
q := adjust.Query{
    ID: id, Dates: interval, AsOf: cutoff,
    Direction: adjust.Forward, Base: anchor,
    Scale: 6, Rounding: model.RoundHalfEven,
}
series, err := adjust.Prices(ctx, daily, q, adjust.Input{
    Actions: book,
    ExDates: []adjust.ExDate{{
        Date: exDay, Previous: previousCloseDay,
        Expected: []equity.Kind{equity.CashDividend, equity.BonusShares, equity.Capitalization},
    }},
})
```

`daily` 是上述同一证券和闭区间的 `stock.DailyResult`，`book` 是 `*equity.Book`。`AsOf` 必填，查询末日不能晚于上海当地截止日。报价时间与公告时间分别检查。请用已核验的上市区间、交易日历和停牌资料设置 `stock.DailyRequest.Expected`，区分应有报价与确定无报价。日期排序不影响结果。

| 方向 | 归一约定 |
| --- | --- |
| `Original` | 只查询原价。忽略复权锚点、舍入和因子配置，保留可见报价及原完成状态 |
| `Forward` | 省略 `Base` 时以最后一次有效报价为基准，先前价格向末日口径折算 |
| `Backward` | 省略 `Base` 时以首次有效报价为基准，后续价格向首日口径折算 |
| 指定 `Base` | 在区间内精确命中该日的定稿原价。基准前后分别换到同一日口径，两种方向给出同一结果。`Series.Base` 保留请求，`Anchor` 是实际采用的基准 |

- `QuoteTimes` 可按日期传入当前日线版本的实际公开时间。省略某日时只按原交易日及上海时区处理，当天盘中不能使用该日仅精确到日期的收盘价。若资料有迟发或更正，须按所选版本填写真实发布时间。`Collected` 不代替公开时刻。
- 复权只用定稿原价。`Suspended` 可列出有停牌占位行的日期。停牌、无报价或不确定的指定锚点均返回 `ErrAnchor`，保留可用原价，整个区间没有调整结果。要改用复牌日或前一交易日，查证后显式更改 `Base`。默认锚点也不会跳过可能改变首末报价的缺口。
- `Price.Raw` 保留原始 OHLC、数量、成交额、换手及换算依据。`Price.Source`、`Published` 为原价出处和可知依据。`Adjusted` 只给相同币种每股主单位的 OHLC，**成交量、成交额、换手率一律不调整**。`Ratio` 为精确有理数。倍率等于一时逐位保留原价，其他价格只在最后一次输出时按 `Scale`、`Rounding` 处理。零值参数表示零位小数且要求精确，建议显式指定。`model.ErrInexact` 会保留倍率。

## 本地除权公式

参考[深交所除权除息价说明](https://www.szse.cn/www/investor/knowledge/t20181017_555756.html)、[北交所交易规则第 4.3.2 条](https://www.bse.cn/jygl_list/200028217.html)和[上交所披露的调整公式案例](https://static.sse.com.cn/disclosure/bond/announcement/company/c/new/2026-12-25/155103_20261225_7OH7.pdf#page=26)。这些资料说明参考价、股份变动及个别调整的边界。下列同日合并、拆并和跨日连乘为本包公开的研究口径。交易所参考价、实际开盘成交价和供应商复权价可能不同。

```text
R = (P - D + K × r) / (S + B + C + r)
M = P / R
F(t) = 按日连乘所有 d ≤ t 的 M(d)
复权价(t, A) = 原价(t) × F(t) / F(A)
```

- `P` 是除权前最近一次经独立核实的原收盘价。`D` 为每原股税前现金总额，`B`、`C` 为每原股送股、转增新增股数。`S` 为拆并后股数与原股数之比，没有拆并为 1。`K` 为每股认购价，`r` 为实际配股量除以适用的原股份基数。没有相应行动的现金、送转及配股项为零。实际存在但缺证据时不填零。
- `ExDates` 按独立确认的除权日填写。`nil` 表示覆盖未知，空切片表示确认无事件。每个日期只列一次，`Previous` 必须匹配前一次有效报价，允许跨停牌。两个除权点之间没有报价时不重复使用同一前收。`Expected` 可提供核实过的同日项目清单，同种多项重复列出。未列时由调用方确认当天资料完整。
- `Actions.Events` 只采用当时已公开、已经实施、且除权日已经到达的项目。预案、通过、取消和未来修订不能作为已生效条款。按日期合并同一原股口径的项目，一次计算 `R`，不把前一项的参考价继续当成下一项的前收。`Series.Steps` 留存各公告版本、原始条款、前收、参考价和 `M`。只有处于报价与锚点之间的事件改变倍率，除权日自身已在除权后一侧。
- 配股应录入 `equity.Action.Issued` 和 `Price`，并用 `ExDate.Rights` 提供 `RightsBasis{Shares, Reference, Published}`。基数必须对应同一证券、同一股份范围、同一批实际发行，支持股或万股。`Base` 与 `Amount` 描述的可认配比例不代替实际认购结果。
- 本地仅适用于上述关系可核实的统一派发。差异化分派、重整、非等比例拆并、币种转换、同日多个拆并或配股方案及特别除权公式需另行核实。明示不除权的定增无需加入。不能确定原股口径或发行人另有调整时，应停止本地推导，改查具有明确口径的独立来源。

## 来源因子

`adjust.NewFactorBook(source, rows)` 接受自有 `[]adjust.Factor`。可直接调用 `book.Factors(ctx, adjust.FactorQuery{ID: id, Dates: interval, AsOf: cutoff})`，或通过 `book.Register(client)` 注册后选 `adjust.FactorEndpoint()` 与 `model.MethodCustom`。对照因子原值时先查来源，再独立执行本地公式。使用来源复权时传 `adjust.Input{Factors: book}`，不能同时提供 `Actions` 或 `ExDates`。

每个因子保留 `Date`、`Value`、`Version`、`Published`、`Reference`。先筛选可知版本再按公开顺序取最新。`Definition` 描述算法及税费、送配口径，`Basis` 标明统一的序列归一基准。`Multiply` 表示累计因子直接乘原价，`Divide` 表示使用其倒数。两者均用 `F(t)/F(A)` 归一，要求本日与基准日定义、基准及方向一致，因子为正数且能精确换算为比例。不同基准分开建账。公布日或版本不可靠的最新快照不得回填到早期时点。

`Series.Factors` 保留来源查询和未归一的原值。定义、基准、版本或方向不明的可见行只能核查，不能用于计算。按差额平移、专有舍入或仅有每日增量的序列不能直接作为累计乘数。不承诺不同源逐点相同。

## 失败与影响区间

检查 `err`、`Series.Result.Completeness` 和 `Failures`。已有有效原价但调整失败时保留该行，`Adjusted` 为空。`model.ErrPartial` 可同时匹配具体原因。只有报价日、证券、币种及原价证据相符的定稿报价才能进入复权序列，临时行可另用 `Original` 查询。

| 情况 | 影响范围 |
| --- | --- |
| 来源某日因子缺失、同版冲突、口径不兼容 | 对应该日。基准因子出错影响全区间。可匹配 `ErrMissingFactor`、`ErrFactorConflict`、`ErrFactorBasis` |
| 本地除权日 `d` 缺前收、实际配股基数或完整条款 | `d ≤ A` 时影响区间起点至 `d` 前一日，`d > A` 时影响 `d` 至终点。多个缺口各自标明，保留与锚点之间无断点的部分 |
| 必要行动连日期都无法确认、除权覆盖未知或锚点缺失 | 无法限定更小范围，报告全区间。不能以倍率一填补缺失 |

## 公开收盘价对照

比亚迪 A 股 002594 的[实施公告 2025-047](https://static.cninfo.com.cn/finalpage/2025-07-22/1224237000.PDF)列出每十股派 39.74 元含税、送 8 股、转增 12 股。2025 年 7 月 28 日登记，29 日除权除息。证券时报数据宝记录的收盘价分别为[7 月 28 日 337.00 元](https://www.stcn.com/article/detail/2770822.html)和[7 月 29 日 111.42 元](https://www.stcn.com/article/detail/2794124.html)。

以 7 月 30 日为信息截止，在独立 Go 消费模块回放。以 29 日为锚，前一日换算为 `(337.00 - 3.974) / 3 = 166513/1500` 元，输出 111.008667 元，29 日仍为 111.42 元。以 28 日为锚，28 日保持 337.00 元，29 日为 `111.42 × 505500/166513`，输出 338.248725 元。两次都使用六位小数、就近取偶。仅核对公告条款和两笔收盘价，非收盘列用了自建占位。未核实完整真实日线、专有因子库、自动采集或实际账户收益。

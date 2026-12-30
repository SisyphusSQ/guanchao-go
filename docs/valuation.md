# 按交易日和可知时点核对估值

从仓库根目录执行 `CGO_ENABLED=0 go run ./examples/valuation`。[示例](../examples/valuation/main.go)用自编的四个季度报表、股本表、定稿收盘价和一次分红复算七项结果。SDK 不联网取价，不预测盈利。

## 两个入口

两个入口共用 `finance.ValuationQuery`。`ValuationKey` 指定沪深北完整股票身份、上海当地交易日 `Date` 和计价币种 `Currency`。`AsOf` 是能使用的信息截止时刻，不能早于该日。`Metrics` 是非空、不重复的项目列表，按请求顺序返回有依据的项。不得把第一个成功结果当成第一项，应核对 `Metric`、`Failures` 和错误。

- **原始披露**。将有权使用的一组同源同口径数据交给 `finance.NewValuations(source, rows)`，用 `Lookup(ctx, q)` 查询，或调用 `Register(client)` 后用 `finance.ValuationEndpoint()` 和 `model.MethodCustom` 读取。`ReportedValuation` 保存原始 `Value`、计算范围和期间 `Definition`、公开依据 `Reference` 与 `Version`。更正用 `Replaces` 和本版 `Published`。市值按原币种和金额单位，倍数只用 `UnitRatio`，股息率可以是比率、百分数或基点。原始负数保留原意，明示的缺值保留原行和缺项错误。不同定义分别建库，不以复算值填补来源空列。
- **本地复算**。`finance.Reprice(ctx, q, inputs)` 返回 `Repricing`。`Result.Meta` 说明本地推导，`Close` 保存换算前后值，`PriceVersion`、`Published`、`Reference` 和 `Trading` 说明用价。`Shares.Evidence` 列出股本快照和实际变动。`Estimate.Amount.Inputs` 记录所用报表版本、科目、期间、原始单位和加减符号。`Cash`、`Window` 和 `Events` 给出分红覆盖声明、观察期和实施依据。只有 `Estimate.Value` 非空才有可用数值。

同一交易日可以分别询问当时已知的结果和事后更正的结果。固定交易日而延后 `AsOf` 时仍只用指定交易日的价格和当时有效的股数。区分信息截止和交易日期。只有公告日的材料在披露地当天返回 `model.ErrTimeUncertain`，详见[日期与时间](time.md)。[历史回放对照表](historical-replay.md)给出加入未来资料前后的检查点、手工复算和证据缺口。

## 只有股本总量时

此入口随 [0d3fccd](https://github.com/SisyphusSQ/guanchao-go/commit/0d3fccd34a2304d7d7f9749e08f1f17661390a05) 合入。较早的[四股工作台核对](workbench.md#valuation-inputs)使用 `1c63f66208bd` 的四列股本库，保留了类别或流通依据不足时的缺口。仅见总股本时不能使用下述入口。

指定交易日的原件能核实总股本和报价类别的股数，但未列流通股和限售股时，使用 `PricingInputs.Totals`。这项独立输入只适用于所填当天，不能沿用别日截面、预计发行数或推算的类别。传入 `finance.ClosingTotals` 时将 `Capital` 和 `FloatScope` 留空。两种依据并存时，可用 `errors.Is(err, model.ErrInvalidRequest)` 识别依赖股本的失败项，程序不会在股本库出现缺口时自动改用总量。

- `ID`、`Date` 和 `Class` 必须与当日定稿原价相符。`Total` 为公司股数，`ClassTotal` 为报价类别股数。两列可分别用股、万股，换算后须为正整数股。类别多于公司股数返回 `equity.ErrShareBalance`，少于公司股数时不能按单类价格计算公司市值。
- `Reference`、`Version` 和 `Published` 记录核定这两列的资料、版本和实际披露时间。调用者先核对当日最终有效余额，排除预案并按 `AsOf` 选版。此入口只接收一份已核定版本，不裁决多版冲突。多份资料共同证明时，依据应可逐一定位，用全部必要材料都已可知的时点。早于该交易日的材料不能单独证明当日最终余额，日期精度在披露当天仍不确定。
- `Repricing.Totals` 保留本次使用的原数、单位和披露版本，`Shares` 留空。该路径下 `FloatCap` 始终缺少依据，`Failures` 标注 `missing_circulating` 和 `model.ErrNotCovered`。与可算的总市值同查时返回 `partial`。例如[自编示例](../examples/valuation/main.go)以每股 12 元、总股本和同类股本各 10 万股得到总市值 120 万元，不能据此推断流通市值。

相对 `v0.1.0`，`PricingInputs` 和 `Repricing` 各新增可选 `Totals` 字段。改用具名字段初始化，空指针不写入 JSON。回退时只使用有完整依据的 `Capital` 查询，撤下需要独立总量输入的计算。

## 输入对齐

1. `PricingInputs.Price` 指定当日每股未复权定稿收盘价。可直接取[未复权日线](stock-daily.md)的 `bar.Close.Source`，同时带入 `ID`、`Date`、`Basis`、`Status` 和 `Version`。单独取得正式收盘价时也可只传这些证据，不需要编造开高低。明确 `Class`、该版价格的实际公开时间和依据。用[交易日历](calendar.md)与[交易状态](halts.md)在同一截止点确认当日确有收盘价。`Trading` 仅接受 `NoHalt`、`Resumed` 或有实际收盘价的 `IntradayHalt`。不根据时钟或成交量推断停牌，也不拿采集时间充当公开时间。
2. `Capital` 使用[股本库](shares.md)，`FloatScope` 选择原表的流通范围。按同一证券、类别、交易日、截止点取余额，股和万股精确换为股。不同类别缺少各自报价时，只计算所给类别流通市值。公司总股本和单类股本不相等时，依赖公司总市值的项目报告 `ErrMultipleClasses`。
3. `Statements` 和 `Report` 指向所选[合并报表](financial-statements.md)和明确的准则、财年与报告期。期间末不得晚于估值日，按 `AsOf` 逐表选版。时点余额取期末列，流量用[连续四个单季](periods.md)，不会退回其他期间或由预告补缺。各倍数独立列示所用版本，未把不同表合并成一份同版快照。所有分子和分母使用同一币种，不做隐式汇兑。
4. `Cash` 确认同一证券与类别的现金分红记录完整，范围须覆盖观察窗口，附确认材料的日期和依据。`Actions` 使用[公司行为](actions.md)中已实施且已到除息日的现金项目。仅在完整核实窗口内无分红时设 `NoCash: true`，此时可以不传行动库。没有依据、区间不足、明示无分红却有现金事件或缺少应有事件都不能返回零。税后和税务口径未知的金额不可直接参与税前计算。

## 公式和限制

令 P 表示未复权收盘价，N 为总股数，F 为本次明确范围的流通股数，M 为总市值。金额统一到对应币种的主单位，市值精确相乘。倍数与小数比率在最后一次除法保留 8 位，正中取偶。

| 项目 | 本地公式 | 缺口 |
| --- | --- | --- |
| `MarketCap` | M = P × N | 无法证明同价适用全部股份时不算 |
| `FloatCap` | P × F | 没有实际流通口径时不以总股本代替 |
| `PE` | M ÷ 归母净利润 TTM | 亏损为 `loss` |
| `PB` | M ÷ 归母期末权益 | 负净资产为 `negative_equity` |
| `PS` | M ÷ 营业收入 TTM | 不用营业总收入补列 |
| `PCF` | M ÷ 经营活动产生的现金流量净额 TTM | 负值为 `negative_operating_cash`，不使用净现金增加额 |
| `DividendYield` | 过去十二个月每次每股含税派现金额之和 ÷ P | 按除息日计入，排除上年同日，包含估值日。2 月 29 日上溯取上年 2 月末为排除端 |

本地股息率按各次分红当时每股名义金额相加，不追溯调整拆并股或回购专户差别。存在股本变动时，与现金分红总额除以当期市值的结果可能不同。估值参考[交易所月度指标说明](https://www.sse.com.cn/aboutus/publication/monthly/explain/)和[统计指标指引中的现金分红定义](https://www.sse.com.cn/lawandrules/regulations/csrcannoun/c/10787043/files/6e68fb5e2cf54a3fb3461692ae169297.pdf#page=60)。本地为单只股票的指定期间公式。跨来源对比前核对静态或滚动、归母或全部、合并范围、分派基数和税务口径。

分母为零时可匹配 `model.ErrDivisionByZero`，负值匹配 `finance.ErrNegativeDenominator`。分母已知时保留 `Amount` 和 `Issue`，`Value` 为空。用 `errors.As` 提取 `*finance.InputError` 定位缺失财季。价格过时或错日匹配 `ErrPriceDate`，复权价匹配 `stock.ErrPriceBasis`，交易状态或定稿依据不符匹配 `ErrUnusableClose`。公共价格无效则不计算任何一项，其他失败保留独立可用的项目。

## 手算与公开单项核对

[本地回放](../finance/valuation_test.go)以合成股本和报表检查生效日及盘后更正。两天每股均为 1200 分，股本从 10 万股增至 12 万股，流通 6 万股未变。营业收入 60 万、归母期末权益 40 万、经营现金流 15 万元。两次每十股派现合计 3 元。独立示例将同额现金合为一次，第一行计算相同。

| 截止时刻，上海当地 | 总市值 / 流通市值，万元 | 归母利润，万元 | PE | PB | PS | PCF | 股息率 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 2024-04-18 16:00 | 120 / 72 | 10 | 12 | 3 | 2 | 8 | 0.025 |
| 2024-04-19 16:00 | 144 / 72 | 10 | 14.4 | 3.6 | 2.4 | 9.6 | 0.025 |
| 2024-04-19 17:00 | 144 / 72 | 12 | 12 | 3.6 | 2.4 | 9.6 | 0.025 |

独立消费模块另按[元成环境 2025-117 第 1 页](https://static.cninfo.com.cn/finalpage/2025-10-15/1224711639.PDF#page=1)人工核对 2025 年 10 月 14 日收盘总市值，按原文亿元精度转为万元录入。只凭 15 日披露日，在 14 日、15 日、16 日查询该公告项，分别为未覆盖、时点不确定、来源值可见。该项核对没有用公告四舍五入的市值反推股数，也未验证七项真实行情联查或在线数据服务。

## <a id="reported-metrics"></a>按期末和交易日读取来源指标

相对 v0.1.0 新增 [QuantSonar](sources/quantsonar.md#quantsonar) 两个条件直连入口。`finance.Reprice` 等本地计算接口不变。以单只股票和明示币种为界，只有已核实本人 PRO、服务器环境和人民币计量后才能选 `ConfirmedCNY`。不支持多币种换算。以 `MetricRow.Fields` 的键是否存在判断缺列，显式 null 保留 `Missing`，零值与负利润不当作缺报。

| 原报和日期 | 数值字段及单位 |
| --- | --- |
| `IndicatorEndpoint` · `PeriodEnd` | `eps dt_eps total_revenue_ps revenue_ps bps ocfps` 为元/股。`gross_margin rd_exp` 为万元，其中前者是毛利金额。`roe roe_waa roe_dt roa netprofit_margin grossprofit_margin debt_to_assets roic basic_eps_yoy dt_eps_yoy netprofit_yoy dt_netprofit_yoy` 为百分数，其中 `grossprofit_margin` 是销售毛利率。`current_ratio quick_ratio cash_ratio assets_turn inv_turn ar_turn` 为来源比值或周转次数，不乘 100。`cash_ratio` 按产品表为保守速动比率 |
| `FundamentalEndpoint` · `TradeDate` | `close` 为元/股，`total_mv circ_mv` 为万元，`total_share float_share free_share` 分别为总、流通、自由流通的万股数。`turnover_rate turnover_rate_f dv_ratio dv_ttm` 为百分数。`volume_ratio pe pe_ttm pb ps ps_ttm` 为倍数。`_ttm` 表示滚动口径，无后缀的利润期、股息窗口及权益范围不可由名称推断 |

期末不是披露日。上海日历的 `Announced` 没有明确公开时刻，可能缺失，同期不同披露原样分行。每日记录同键多报返回 `ErrKeyConflict` 并保留各行。原报读取完整不表示在历史时点可见。缺少精确价格时刻、复权方式、版本、股本生效口径或分母时，不能把原报自动变成 `ClosingPrice`、`ReportedValuation` 或本地复算结果。需另核当时可知的定稿价、独立股本与财报版本、税前分红窗口，再分别比较。不能因 PE 无值就推断净利润为零。

[来源示例](../examples/marketmetrics/main.go)默认只列出查询目标，`-report` 选择财务指标。本人配置 `QUANTSONAR_API_KEY` 后可另加 `-online -server` 发一次受权请求，不会切换产品。当前只有公开合同和受控传输证据，还需实测权益、日原报、历史更正可见性和与复算值的差异。

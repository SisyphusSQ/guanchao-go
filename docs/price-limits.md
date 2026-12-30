# 涨跌停、开板与连板

[`signal.AnalyzeLimits`](../signal/limits.go) 在一个场所的固定股票名单上复算盘后状态。输入来自调用方获准处理的日历、交易状态、价格及成交。函数不会取行情、访问网站或采用供应商的涨停标签。输出描述交易事实和本地统计，不提供买卖建议。

**先看证据粒度。** 本页的“封板”和“回封”均按成交价进入限制价定义。没有连续委托簿，无法证明某段时间无法成交。即使逐笔齐全，也不计算封单金额、队列状态或封板时长。

| 已核实的输入 | 可以读取 | 保持未知的内容 |
| --- | --- | --- |
| 只有单日定稿收盘价，有适用规则和上下限 | `AtClose`、连板下界或确数 | 盘中触板、开板、一字、精确时刻 |
| 有成交的完整未复权定稿日线 | 另可读 `Touched`、`Failed`、`Flat` | 触板先后、首末封板时间、开板次数、回封次数 |
| 日线外另有完整逐笔并通过独立核对 | 另可读 `Path`，按源序号追溯各次变化 | 时间精度未知时不报时刻，交易所未提供的更细时间始终未知 |
| 只有快照、分钟线、分笔，或逐笔缺号、覆盖有断层 | 保留已核实的日线或收盘结论 | `Path == nil`，不能把缺口当成开板或从未开板 |
| 缺规则、参考价及限价证据不足、应报日缺数据 | `Status == LimitUnknown`，核对 `Result.Failures` | 不给涨跌停结论，不以缺报推测停牌 |
| 明确不设限、确认整日停牌或非上市交易阶段 | `LimitUnrestricted`、`LimitHalted` 或 `LimitInactive` | 不计入有涨跌停限制的分母 |

盘中按实际快照和风险状态核对三地分母、触及与收盘，见[市场广度](market-breadth.md)。

## 运行示例

已缓存依赖时，在源码根目录运行[合成示例](../examples/price-limits/main.go)及本地用例。

```sh
export CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none
go run -mod=readonly ./examples/price-limits
go test -mod=readonly -count=1 -v -run '^TestLimit' ./signal
```

示例市场首日只交易一分钟。全天四笔各 100 股，依次为 10、11、10、11 元。独立日线为 400 股、4,200 元。第 42 与 43 笔发生在同一秒，按序号可区分首次触板与随后开板。第 44 笔回封。次日只给 12 元的定稿收盘与 11 元的当日参考价。

```text
2026-07-06 涨停价 11.00 收盘 11 收盘涨停 true
首次触板 2026-07-06T10:00:07+08:00 末次进入 2026-07-06T10:00:24+08:00 开板 1 次 回封 1 次
2026-07-07 涨停价 12.10 收盘 12 收盘涨停 false
仅知收盘，盘中路径未知
```

## 组织查询和时点

向 `AnalyzeLimits(ctx, signal.LimitQuery{...})` 传入下列资料。先检查错误。个股或路径有缺口时，`errors.Is(err, model.ErrPartial)` 成立，可按证券、日期和 `Failures[].Object` 区分 `limit.day` 与 `limit.path`。后者不影响已经核实的收盘分类和连板。参数错误或日历缺口应先修正，不能用不连续的日历推断相邻交易日。

| 字段 | 输入要求 |
| --- | --- |
| `Calendar`、`Dates`、`AsOf` | 自备[上海时区的场所日历](calendar.md)，闭区间不晚于信息截止日。开市、周末、节假日、临时休市均以日历在截止点可见的版本为准 |
| `IDs` | 同一场所一组不重复的完整股票身份。按所给顺序输出，无样本的证券也保留。范围限于给定名单，不能声称代表全市场。换码、复用代码或身份变化时应先通过[历史目录](directory.md)核对并拆分查询 |
| `Rules` | 显式选用 `signal.CNLimitRules()` 或提供自己的规则快照。缺省为空。与行情分别提供版本、来源和公开时间 |
| `Policy` | 必填 `LimitHaltBreak` 或 `LimitHaltSkip`。只影响连板，见下文 |
| `Inputs` | 每个证券、开市日最多一条 `LimitInput`。重复、名单外、范围外或休市日输入均拒绝。缺少记录仍输出未知行 |

`LimitInput.Evidence` 的 `Version` 和 `Reference` 必须标识实际采用的同版资料，不能填凭据。组合多种依据时，`Published` 填全部已可知的时刻。只有日期时明确填写发布地时区，发布当天不能证明已知。收盘版的公开时间不得早于业务日。迟报、更正与后取得的完整逐笔，须按其实际可知时刻构建新版本。要保留此前只知日线的历史结果，请按当时可见资料另行调用。截止时刻不是宣称当时已获得某项权限的依据。

- `Profile` 指明股份类别、当日板块、[风险警示](history.md)和上市阶段。使用当日有效身份和状态，禁止用代码段、简称或当前状态回填。首发交易日序号须据上市公告及开市日核实。增发不算首发。
- `Trading` 取[当日停复牌证据](halts.md)。`Halted` 在这里仅表示全天停牌。盘中暂停、复牌、明确未停牌分别用 `IntradayHalt`、`Resumed`、`NoHalt`。可确认当日实际发生交易但无独立停复牌结论时填 `TradingUnknown`。无交易的占位收盘价不能填入。整日停牌及 `ListingInactive` 不得另附成交或收盘记录。
- `Daily` 使用[单证券、单日 QueryDaily](stock-daily.md) 的成功结果，必须为未复权定稿且成交股数为正。若只有独立核实的当日实际收盘价，则用 `FinalClose`。两者互斥。手工提供的价格使用 `model.Value` 的 `UnitCurrency`，填写每股货币主单位和真实币种。
- `Base` 由调用方提供当日实际采用的前收或除权除息参考价。也可从同一证券同日的[原始 Quote](stock-quotes.md) 提供 `PreviousClose`。两处都给必须一致。不会自动取上一行收盘价。原始快照的 `Last` 无论多晚都不能替代定稿收盘。
- `Trades` 和 `Terms` 仅在要求复原逐笔路径时传入。对明确不设限的交易日不定义限价路径。

## 限价规则和版本

[`CNLimitRules`](../signal/limits_rule.go) 每次返回一份独立的规则快照。沪深从 2023-04-10 起覆盖，北交所从 2021-11-15 起覆盖，本版按下列交易规则重新核对，统一截到 2026-12-31。后一个日期是资料核对边界，不能据此推断规则失效。手工规则须填写 `Venue`、`Profile`、日期闭区间 `Dates`、公开依据 `Evidence`、`Currency`、`Tick`、`Rate`、`Rounding`。明确不设限时填 `Unrestricted: true`、`Rate: 0`。例外安排可用 `LimitSpecial` 并提供实际适用依据。替换规则时拆开重叠时段。

| 场所与类别 | 常规涨跌幅 | 不设限阶段及例外 | 最小价档 |
| --- | --- | --- | --- |
| 沪深主板 A 股 | 10% | 首发首日至第 5 个交易日、重新上市首日、退市整理首日。主板风险警示另见下文 | 0.01 人民币元 |
| 沪深主板 B 股 | 10% | 重新上市首日、退市整理首日。未预设 B 股首发阶段 | 沪市 0.001 美元，深市 0.01 港元 |
| 科创板与创业板 A 股 | 20% | 首发前 5 个交易日、退市整理首日。没有沿用主板的警示比例 | 0.01 人民币元 |
| 北交所 A 股 | 30% | 向不特定合格投资者公开发行的上市首日、退市整理首日。首发第 2 至 5 个交易日已有涨跌幅限制 | 0.01 人民币元 |

`LimitRegular` 的沪深主板风险警示股包括 `OtherWarning`、`DelistingWarning` 和 `BothWarnings`，至 2026-07-05 采用 5%，从 2026-07-06 起采用 10%。退市整理期从第二日起按相应板块常规比例处理。无风险警示要显式填 `NoWarning`。同一场所、股份类别、板块、风险及阶段下，只匹配当日生效且在截止点已公开的规则。零条匹配为 `ErrLimitRule`，多条同时匹配为 `ErrLimitConflict`，不会用排列顺序决定优先级。

可按以下正式资料逐项检查。

- 沪市见[交易规则 2023 年版](https://www.sse.com.cn/lawandrules/sselawsrules2025/repeal/rules/c/c_20250612_10824490.shtml)、[2026 年版第 3.3 节与第 6.6 条](https://www.sse.com.cn/lawandrules/sselawsrules2025/trade/universal/c/c_20260424_10816492.shtml)和[主板风险警示比例调整说明](https://star.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20260424_10816474.shtml)。
- 深市见[2023 年版发布通知](https://www.szse.cn/lawrules/rule/repeal/rules/t20230217_598773.html)、[沪深主板首批注册制股票上市日](https://www.szse.cn/aboutus/trends/news/t20230411_599874.html)、[2026 年版发布通知](https://www.szse.cn/lawrules/rule/trade/current/t20260424_620190.html)、[交易规则第 3.3.11 至 3.3.19 条](https://docs.static.szse.cn/www/lawrules/rule/stock/trade/W020260424690713155663.pdf#page=12)及[风险警示板业务指南修订通知](https://www.szse.cn/lawrules/service/member/t20260630_621404.html)。
- 北交所见[2021 年试行规则](https://www.bse.cn/jygl_list/200010919.html)和[2026 年规则第 3.3.10 至 3.3.12 条](https://www.bse.cn/jygl_list/200028217.html)。两版均按各自实际起用日匹配。

### 实报与推导

`Upper`、`Lower` 分别记录涨停侧和跌停侧。先核实适用规则与价格档距，再分别优先采用 `Quote.Fields.UpperLimit`、`LowerLimit`。可复算时同时保留 `Reported` 与 `Calculated`，实际采用值为 `Price`，`OriginRaw` 和 `OriginDerived` 标识采用哪一项。快照与日线的出处、版本见 `QuoteSource`、`DailySource`、`QuoteVersion`、`DailyVersion`。来源零值不能证明不设限。标明不设限却有正限价、币种不一致、价格不在档位或日线越过限价时，均不发布收盘分类。

[计算](../signal/limits_price.go)使用十进制输入及有理数中间值。先算 `(Base / Tick) × (1 ± Rate)`，上限取加号，下限取减号。沪深按四舍五入得到整数档数，若与参考价的距离不足一档，改取参考价上下各一档，最低为一档。最后乘 `Tick`。例如参考价 10.05 元，比例 10%，上下限分别为 11.06 和 9.05 元。北交所上述公开条文可确认比例和档距，本版未独立确认非整档的取整细则，因此使用 `RoundExact`。结果无法精确落档时须有对应原始限价或另提供有据可核的规则，缺少时匹配 `ErrLimitPrice` 与 `model.ErrInexact`。

## 盘中事件和连板

- 日线的 `AtClose` 检查定稿收盘与采用的限价相等，`Touched` 检查最高价到达上限或最低价到达下限。触及而未收在同侧限价记为 `Failed`，涨停侧按此定义统计炸板。最高和最低都等于同侧限价记为 `Flat`，即一字成交形态。缺少高低价时这三项均为空。一字的日线形态不能证明封单始终存在。
- [逐笔路径](../signal/limits_path.go)只接受 [`stock.QueryTrades` 的 `Tick`](stock-intraday.md)。`stock.CompareTradeDay` 核对同一证券、同日、同币种、未复权、全天范围、独立记录总数或连续序号、缺口、股数和成交额。还须逐笔价格在档、时点单调、首末笔与日线开收一致、最高最低一致。若收盘价由其他统计口径产生，或盘后成交影响末笔，须先核实可比性。任何核对失败保留日线结论并返回 `ErrLimitPath`，不会发布部分路径。
- 每侧独立按源序号从未触板开始。首次进入限价记 `LimitFirstHit`，连续同价不重复计数。从限价离开记 `LimitOpened`，之后再次进入记 `LimitResealed`。`First`、`Last` 分别指首次及最后一次进入限价的成交。开板后回封且收在涨停仍计收盘涨停。成功核销且全天未触及时，路径存在、首末事件为空、次数为零。没有可靠路径时整个 `Path` 为空。
- [连续计数](../signal/streak.go)按场所开市日逐行更新，涨停和跌停分开。连板首日计 1，明确非同侧收盘停板时归零。不设限或非上市交易阶段中断。整日停牌选择 `LimitHaltBreak` 中断，或 `LimitHaltSkip` 不加天数地保留已有连板。盘中临时停牌不跳过该交易日。缺报或规则不足时清除既有连续性，绝不套用跳过停牌规则。若窗口首日或未知日后开始连板，`Streak.Days` 只给已观察到的下界，`Exact=false`。要得到确数需往前补到上一次确定中断。

## 当日统计分母

`Stats[i]` 与 `Calendar.Records[i]` 同日，`Result.Records` 按日期升序、同日按 `IDs` 顺序排列。名单总数满足 `Universe = Classified + Unrestricted + Halted + Inactive + Unknown`。收盘涨停和跌停使用 `Classified` 分母。触板与炸板只在有高低价的 `RangeKnown` 子集统计。若求“曾涨停后未封住”的比例，使用 `UpperFailed / UpperTouches`，不能把分母为零写成 0%。

## 从 v0.1.0 迁移

开发版不再输出 `LimitStats.Yesterday`，同时移除 `LimitPool` 及其 `Advancement` 方法、`LimitFollow`、`LimitGroup` 与分组常量。反序列化旧结果时请区分版本，避免把缺少统计字段解释为零收益或零晋级。需要[旧版统计](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/price-limits.md)时可固定 `v0.1.0`，或按自己的样本和收益口径在调用侧处理。继续使用 `LimitDay.Upper.Streak`、`LimitDay.Lower.Streak` 查询连板，整日停牌与资料缺失的处理方式不变。

## 复核记录与缺口

**合成验证。** [规则、报价与连续统计测试](../signal/limits_test.go)覆盖板块及股份类别、警示比例调整前后、首发及整理阶段、半档和低价、实报优先、规则重叠、历史不可见、日历断档及停牌政策。五只股票同日收涨停，下一场所开市日分别涨停、跌停、平收、停牌、缺报，仅前三只计入收盘分类。另核对有原始上下限和定稿收盘时仍能识别连板，不补造参考价。再下一日确认复牌的证券按政策中断或延续，缺报恢复的证券只给下界。复核过追加日线不改变原前缀。

[逐笔测试](../signal/limits_path_test.go)在本地分页取合成记录，对照独立日线，逐条检查一字板、触板即开、两开两回封及跌停回封。只有日线、缺号、时间断层、分笔、缺成交额、缺全天口径、缺独立笔数、量价核对不符等情况均不输出路径。重复计算使用同一输入，结果一致。

**公开个股收盘事实。** 2026-12-29 用仓库外独立 Go 程序，人工整理两组发行人公告中的相邻交易日收盘事实。仅取前一交易日已公告收盘作为候选参考价，按沪市主板 A 股常规交易阶段、无风险警示这一条件推导上下限。后一日的实际收盘价单独输入 `FinalClose`。公告所述收盘方向单独用于比对，没有作为限价或计算标签输入。

| 标的与交易日 | 可复核的依据 | 结果 |
| --- | --- | --- |
| 东百集团 600693，2025-01-02 | [前收所在公告](https://static.cninfo.com.cn/finalpage/2025-01-01/1222191792.PDF#page=1)、[元旦休市安排](https://www.sse.com.cn/disclosure/announcement/general/c/c_20241223_10767108.shtml)、[当日收盘及连续涨停说明](https://static.cninfo.com.cn/finalpage/2025-01-03/1222207117.PDF#page=3) | 取 2024-12-31 为前一开市日，按 2023 年版规则得到收盘涨停，方向相符 |
| 绿地控股 600606，2026-12-21 | [前收所在公告](https://static.cninfo.com.cn/finalpage/2026-12-19/1225735090.PDF#page=1)、[当日收盘及两日跌停说明](https://static.cninfo.com.cn/finalpage/2026-12-22/1225737716.PDF#page=1) | 取 2026-12-18 为前一开市日，按 2026 年版规则得到收盘跌停，方向相符。分别代入其余三类警示状态时结论相同 |

两组去掉候选参考价后均返回未知，没有补造开高低、成交量额或盘中路径。上述对照仅验证指定条件下的两次收盘判断。未独立核实当日原始限价、除权参考价、完整风险状态史、全天委托与逐笔流水，也没有从连续涨跌停描述倒推出此前每天的价格。**从首次涨停起的完整连板历史、开板次数、回封时刻及逐笔与终稿日线核销仍缺获准样本。** 后续须在许可范围内取得单日完整逐笔、独立覆盖和计数依据、同口径日线及状态版本，再逐项复验。发行人原文和实际行情样本不随 SDK 分发。

### 以停复牌公告复核连续性

以天普股份（沪市 605255）的两段独立披露为例。按[交易所安排](https://www.sse.com.cn/disclosure/announcement/general/c/c_20241223_10767108.shtml)及周末排出相应开市日。以 2026-12-29 已知资料进行事后核对，采用沪市主板 A 股、常规交易阶段、无风险警示的假设，前次实际收盘只作候选参考价。独立程序按整数分算上限，再比较 SDK 的输出。公告对涨停的描述只用于检查结果。

| 业务日与证据 | 可复核的结果 |
| --- | --- |
| 2025-09-01 至 02，见[前次收盘](https://static.cninfo.com.cn/finalpage/2025-08-30/1224622414.PDF#page=3)、[第一天](https://static.cninfo.com.cn/finalpage/2025-09-02/1224632578.PDF#page=2)和[第二天](https://static.cninfo.com.cn/finalpage/2025-09-03/1224634879.PDF#page=2)的公告 | 两天均收涨停。左侧历史不完整，只能确认至少 1 板和 2 板。 |
| 2025-09-10 至 17，见[前次收盘](https://static.cninfo.com.cn/finalpage/2025-09-10/1224647460.PDF#page=1)、[停牌核查](https://static.cninfo.com.cn/finalpage/2025-09-11/1224650760.PDF#page=1)和[复牌公告](https://static.cninfo.com.cn/finalpage/2025-09-18/1224666953.PDF#page=1) | 10 日收涨停，11 日起五个开市日停牌。 |
| 2025-09-18 至 19，见[复牌日收盘](https://static.cninfo.com.cn/finalpage/2025-09-19/1224668864.PDF#page=2)和[次日公告](https://static.cninfo.com.cn/finalpage/2025-09-20/1224671680.PDF#page=1) | 19 日按中断口径确认 2 板，按跳过停牌口径至少 3 板。 |

两个窗口之间没有拼接。这里只核对收盘与停复牌，未核实完整历史起点、实际除权参考价、当时可见性或逐笔路径。

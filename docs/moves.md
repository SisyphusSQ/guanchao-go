# 离线复算异常波动、核对事件次数与回放正式名单

[完整示例](../examples/moves/main.go)使用自编日历、证券状态、未复权日线、渠道分类和名单公告。四个入口只读取调用方有权处理的资料，不发起网络请求，也不提供监管预测或交易建议。

| 想确认的事实 | 入口 | 结果的含义 |
| --- | --- | --- |
| 某日适用的数值条件 | [`signal.MoveRules`](../signal/moves_rules.go) | 按场所、板块、风险状态和交易日返回规则版本、起算日期、阈值与原文链接 |
| 哪些窗口达到条件 | [`MoveSeries.Evaluate`](../signal/moves.go) | 逐日、逐条件给出输入和本地判定，`Count.Rows` 可展开至命中明细 |
| 渠道报告了哪些事件，明细和汇总是否一致 | [`MoveSource.Lookup`](../signal/moves_source.go) | 保留渠道明细、去重计数、渠道原报汇总及二者是否一致 |
| 哪些证券处于重点监控或风险名单期间 | [`WatchList.Lookup`](../signal/watch.go) | 只使用该类正式公告的公布、生效、截止与解除依据 |

## 复现示例

准备好 Go 1.25.0 或更高版本及本地模块缓存后，在仓库根目录执行以下命令。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go run ./examples/moves
go test -count=1 -run 'Test(Move|Watch)' ./signal
```

```text
2026-07-08 本地命中 deviation_3，偏离 20.00000000 个百分点，窗口 2026-07-06 至 2026-07-08
本地确认 1 项，资料不足 3 项
来源明细去重后 1 项，原报 1 项
2026-07-08 名单状态 active
2026-07-09 名单状态 released
```

这组主板合成样本从 100 元升至 120 元，基准保持 1,000 点，三日偏离恰为 20 个百分点。缺少换手率、十日和三十日完整窗口，故已确认命中 1 项，完整计数 `Total` 仍为空。示例在相同的 `AsOf` 下另查触发日及翌日的独立名单。

## 规则与版次

仅覆盖下表的有价格涨跌幅限制的竞价交易。单元格中的偏离值以百分点计，达到任一正、负边界即命中。换手条件须同时达到两项门槛。

| 场所与板块 | 对应基准 | 3 日内 | 10 日内 | 30 日内 | 换手条件 |
| --- | --- | --- | --- | --- | --- |
| 沪市主板 A 股 | 上证A股指数 | ±20 | +100 / −50 | +200 / −70 | 有 |
| 深市主板 A 股 | 深证A股指数 | ±20 | +100 / −50 | +200 / −70 | 有 |
| 科创板 | 上证科创板50成份指数 | ±30 | +100 / −50 | +200 / −70 | 无 |
| 创业板 | 创业板综合指数 | ±30 | +100 / −50 | +200 / −70 | 无 |
| 北交所 | 北证50成份指数 | ±40 | +150 / −60 | +300 / −75 | 无 |

- **2023-04-10 至 2026-07-05** 按[沪市 2023 年版](https://www.sse.com.cn/lawandrules/sselawsrules2025/repeal/rules/c/c_20250612_10824490.shtml)和[深市 2023 年版](https://www.szse.cn/lawrules/rule/repeal/rules/t20230217_598773.html)处理。两市风险警示主板股票的三日偏离阈值改用 ±12，参见[主板投教手册](https://investor.szse.cn/institute/bookshelf/manualseriesbook/P020230406356411122849.pdf#page=129)和[深交所主板异常波动问答](https://www.szse.cn/www/investor/knowledge/stock/deal/t20230406_599704.html)。旧版起点按[首批主板注册制股票上市交易安排](https://www.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20230404_5719112.shtml)选取。
- **2026-07-06 起** 使用 2026-04-24 发布的[上交所规则第 5.4 节和第 6.10 至 6.12 条](https://www.sse.com.cn/lawandrules/sselawsrules2025/trade/universal/c/c_20260424_10816492.shtml)、[深交所通知](https://www.szse.cn/lawrules/rule/trade/current/t20260424_620190.html)及[规则第 5.4.3 至 5.4.5 条](https://docs.static.szse.cn/www/lawrules/rule/trade/current/W020260424690713155663.pdf#page=31)、[北交所规则第 5.4.2 至 5.4.5 条](https://www.bse.cn/jygl_list/200028217.html)。沪深风险警示主板股票使用表中 ±20，[沪市交易公开信息说明](https://www.sse.com.cn/disclosure/diclosure/public/inquirydata/index.shtml)也标明了栏目合并日期。
- 北交所旧版、沪深更早版本，以及未核实的场所和板块组合均缺少规则覆盖。以上为离线固定版次，后续修订须另行核对。只计算表内偏离与换手条件，不从本地重叠窗口推断多次同向异常、交易所另行认定的情形或监管措施。

## 准备日线和重算依据

`MoveQuery` 由 `MoveStock`（证券稳定身份及市场、场所、资产、当时代码）、触发日期闭区间和信息截止时刻组成。支持额外提交查询前的预热日。计算过程使用相同的 `AsOf` 查询[交易日历](calendar.md)和[上市、风险警示历史](history.md)。日历按 `Asia/Shanghai` 解释，缺日中断连续窗口，已确认休市不占交易日。证券更名不改变稳定身份，不能用当前简称或代码前缀代填历史板块或风险状态。

逐日提交 `MoveDay`，每只证券每日一版已选定的快照。`Bar` 使用[未复权定稿日线](stock-daily.md)，读取人民币元/股的 `Close.Normalized` 和小数比率的 `Turnover.Normalized`。`Basis` 保留当日板块、竞价交易状态、可比前收价、基准名称和前收及收盘点数。`Origin` 标识这组输入依据及最晚公开时间，须能按该标识回查组成材料。`NormalSince`、`SevereSince` 分别是有资料证明至当日连续可计算的首日，应据相应交易所公布后的次一交易日、复牌日等事实填写。禁止直接把本地命中日当成公布日。

仅有日期的资料在公布日内无法确认已经可见。未公开的日线不进入计算，可见版本冲突返回 `stock.ErrConflict`。上市、风险状态、重算期间、相应数值或可见性缺失时，对应条件为 `unknown`。非正常上市、停牌或无涨跌幅限制的当日明确标为 `excluded`，不跨过这些日期拼窗。跨板块、风险状态或规则版本而无衔接依据时也保留未知。

## 公式及计数

[计算实现](../signal/moves_calc.go)用有理数做判断，展示值保留 8 位小数，正好一半时远离零舍入。

1. 偏离值为 `100 × (期末收盘价 / 期初前收盘价 − 期末指数 / 期初前收指数)`。逐日核对相邻前收，对可比价格比值连乘，等价于用区间两端计算。除权除息日须明确 `ExRight` 并提供经确认的可比前收。基准点位必须连续。对以当日为终点的起点从近向远查找，一旦某段达到阈值就记录最短证明窗口。同条件多个窗口只计一次。未命中且完整窗口不足时为未知。
2. 主板换手比较使用最近 3 日和紧邻此前的 5 个交易日。`(近三日换手率和 / 3) / (前五日换手率和 / 5) ≥ 30` 且 `近三日换手率和 ≥ 0.20` 才命中。前五日均值为零时倍数无定义。`Inputs` 含 8 天，`Window` 标出后 3 天。
3. 本地按证券、触发日、条件及版本计数，同日不同条件分别保留。`Count.Confirmed` 等于 `len(Count.Rows)`，每个零基下标指向 `Details`。`Unknown` 记录未决项数，有未决项时 `Total` 为空。没有规则或输入不足以辨认当日规则时只留一条未决记录，不虚构具体条件。
4. 来源只在同一证券、同一 `Namespace` 和统计口径下按 `Rule + Version + EventID` 去重，编号须能唯一标识该来源的事件。相同身份内容冲突报 `model.ErrVersionConflict`。保留 `Day`、精确触发时刻 `At`（如有）、`Window`、`Fields`、`Label` 与出处，未提供明细不视为零。`Reported` 只取相同日期闭区间的可见汇总，`Agrees` 只比较该渠道自己的重算数与原报数。没有授权或材料不完整时不能据此声明全市场覆盖。

## 北交所规则切换前后的发行人公告

[北交所交易规则](https://www.bse.cn/jygl_list/200028217.html)第 5.4.2 至 5.4.5 条于 2026 年 7 月 6 日生效。`MoveRules` 对前一天的北市日期返回 `model.ErrNotCovered`。回放旧公告时可用 `MoveSource.Lookup` 保留发行人的分类、统计区间和原报幅度，不能倒用新规。

| 发行人公告 | 2026 年统计区间 | 公告中的偏离方向和幅度 | 核对范围 |
| --- | --- | --- | --- |
| [920725 惠丰钻石 2026-065](https://www.bse.cn/disclosure/2026/2026-06-22/bc42a98eb1b245cb87cd6dd4cec2bb7a.pdf#page=1) | 6 月 18 日至 22 日 | 涨幅偏离 40.24% | 旧规期，两个有成交日。按原公告首页索引和[6 月 25 日风险提示](https://static.cninfo.com.cn/finalpage/2026-06-25/1225389081.PDF#page=1)核对同一事件 |
| [920091 大鹏工业 2026-062](https://static.cninfo.com.cn/finalpage/2026-10-26/1225623888.PDF#page=1) | 10 月 23 日至 26 日 | 涨幅偏离 40.82% | 两个交易日，跨周末，达到三日内上行门槛 |
| [920505 九菱科技 2026-065](https://static.cninfo.com.cn/finalpage/2026-12-02/1225703519.PDF#page=1) | 12 月 1 日至 2 日 | 涨幅偏离 40.89% | 两个交易日。与惠丰钻石公告同号，分发行人标识 |
| [920023 田野创新股份有限公司 2026-072](https://static.cninfo.com.cn/finalpage/2026-12-15/1225729042.PDF#page=1) | 12 月 8 日至 15 日 | 跌幅偏离 60.61% | 六个交易日，按下行方向核对十日内的严重异常波动门槛 |

2026 年 12 月 31 日用 `c5583496a3eb` 无替换独立工程在个人服务器禁网回放。逐件按上海日期核对公告日前、当日和次日，依次为不可见、时点不确定、可见。同一事件的两份相同输入只计一次。惠丰钻石后续风险提示的可见性单独核对，依据提示中明示的原公告编号只录入一个事件。四个区间共计 12 个计划开市日，日历不能证明个券实际成交。

尝试把这四份发行人材料分别导入正式事件、重点监控和风险名单时，`ReadRegulation` 共拒绝 12 次。上述核对不含日线和基准行情复算，不能据此认定交易所已列入名单或正式解除。

## 按事件日核对正式名单

对每条待核事件，用相同证券、触发日和信息截止时刻查 `WatchQuery`。分开指定 `WatchPriority` 与 `WatchRisk`，留空 `Stock` 可列出所给资料中的同类名单。`WatchEntry` 按证券、名单类型、公告身份去重，`Release` 只作用于所关联的那一项。`Effective` 和 `Through` 均为包含端点的公告有效日期，`Release.Effective` 是第一天已解除的日期，撤销可早于原定生效日。公开时间与业务日期分开，回看早期时点不会看到后来才公开的解除公告。

`Active` 只包含确认有效的明细下标。缺少公告、公开时间不明或有效期间不明均保留未知。只有生效日且没有截止或已公开解除依据时，只确认生效当日。公告已期满或已解除时不延续。各项按公告分别展示，同一证券不同公告不能相互代为解除。

[深交所 2024 年 8 月 26 日至 30 日市场交易监管动态第二节](https://www.szse.cn/disclosure/supervision/dynamic/P020240830738436649390.pdf#page=1)提到对 `*ST景峰` 重点监控，但没有给出该项完整的生效与解除日期。周报起止日不能填作名单有效期。该项只用于核对披露边界，仓库未收录名单数据。调用方负责核实正式签发主体和使用授权，[来源事件](sources/access.md#x-moves)及[重点监控渠道](sources/access.md#x-watch)的授权状态不因离线计算而改变。

[本地规则用例](../signal/moves_test.go)覆盖版本切换、同时命中、缺口、精确阈值、除权除息、重复及追加记录。[来源和名单用例](../signal/moves_source_test.go)覆盖同日多事件、汇总差异、日期级公开、期满和撤销。合成样本只验证计算与回放语义。

## 获权交易所原件索引

`signal.ReadRegulation(reader)` 读取单份 `signal.RegulationFile` JSON。将已核正式原件的公开索引信息交给 SDK。持有人负责逐项确认签发主体、编号、证券历史身份及处理许可。不要导入原文、账户信息或临时链接。文件只在内存中处理，可在本人已获许可的个人服务器非交互读取。不会访问任何公告网址。

```go
index, err := signal.ReadRegulation(reader)
if err != nil {
    return err
}
r, err := index.Watch(ctx, signal.WatchQuery{
    Stock: &stock, Kind: signal.WatchPriority, Day: day, AsOf: cutoff,
})
for _, row := range r.Records {
    fmt.Println(row.Value.Status)
}
return err
```

- 按场所和类别分别编制。用 `Venue` 选择场所，`Origin.Publisher` 及 `Origin.ID.Namespace` 分别填上海证券交易所与 `sse`、深圳证券交易所与 `szse`、北京证券交易所与 `bse`。核实本版的 `Origin.ID.Value`、`Version` 和实际 `Published`，日期级证据按上海日期与业务日对照。`Origin.URL` 仅在获准且符合[原件身份](../content/origin.go)约束时提供。名称核对不能鉴定文件真伪。券商转告、平台整理和本地命中不得登记成签发原件。
- 事件文件的 `Events` 为 `[]MoveEvent`，`Kind` 留空，`Entries` 不填。用 `index.Events(ctx, signal.MoveQuery{...})` 查询指定证券、触发日期区间和可见截止时刻。`Rule`、`Version`、`EventID` 标识原件中一项实际认定。`Label` 写原件分类，`At` 仅在确有精确触发时间时填写。`Window` 是事件统计区间，`Fields` 可保留获权量值和单位。同版本相同事件去重，矛盾报 `model.ErrVersionConflict`。分开处理历次版本。
- 名单文件的 `Kind` 取 `priority` 或 `risk`，`Entries` 为同类 `WatchList`，`Events` 不填。已核实的独立解除公告写在对应项 `Release` 中，使用独立原件身份和实际生效日。输出的 `WatchDetail.Status` 依前述规则判定。到期只记 `WatchExpired`，不能凭空补一份解除公告。
- `Dates` 为有证据的触发日或名单业务日覆盖区间。`Collected` 记录实际取得索引的时刻，不参与历史可见性判断。`AsOf` 可早于采集时间，不能据此认定本人当时已取得资料。只有可确认截至采集时刻、场所和类别下所有相应版本且没有缺页，才可填 `Complete=true`。空集合显式写 `[]`，符合覆盖要求且无不确定项时才是完整空集。`Truncated=true` 时保留有效行并报告 `guanchao.ErrTruncated`。摘录、交叠但未覆盖整个查询区间或截止点晚于采集时刻时提示缺口。无交集为未覆盖，时点不明保留 `model.ErrTimeUncertain`。

[深交所 2020 年 9 月 22 日决定书](https://www.szse.cn/disclosure/supervision/transaction/restrict/t20200922_581730.html)同份决定涉及两只证券的异常申报。账户的限制交易日期不能拿来填证券重点监控名单。[华西证券风险提示](https://www.hx168.com.cn/main/a/20260210/95684.shtml)给出两只证券的监控日期边界，签发者是券商，仍需核实交易所原公告与实际解除。参见[正式索引与合成解除用例](../signal/regulation_test.go)。

## <a id="meoz"></a>猫爪日内交易监管原报

2026-12-31 上海核对[交易监管 v1.0.52](https://meoz.cn/docs/query/stock/point-monitor)和[账户条件](https://meoz.cn/pricing)。`point_monitor` 仅提供交易所风险提示、严重异常波动两类供应商原报，缺少正式公告编号、公告版本和真实首次可知时点。不能作为交易所重点监控名单、风险名单、解除证明或异常交易行为认定。

[运行示例](../examples/meoz/monitor/main.go)默认只检查配置。本人已确认产品和沪深当日单券、个人服务器及额度后才可提供 `MEOZ_API_KEY` 并追加 `-online`。该示例默认为深市 `000001`，可用 `-day YYYY-MM-DD` 指定交易日。

```sh
go run ./examples/meoz/monitor
```

- `meoz.NewMonitorClient` 只注册日内深圳节点，`meoz.MonitorEndpoint()` 使用 `meoz.Source`、`model.MethodOnline`、`admission.PersonalResearch`。单次 HTTPS POST 发往 `https://sz.meoz.cn:6688/api`，由受信任的单跳传输发送，`apikey` 只写入 JSON 请求体。`params.symbols` 为沪深单只 A 股六码，`enddate` 单独传入表示查该日。禁止记录请求体及响应。单并发、每秒最多两次，SDK 对本产品保守限制为滚动 24 小时 100 次。此为本地预算，实际档位、是否高频及[账户共享额度](sources/meoz-information.md#meoz)须另核。日内与历史客户端之间不自动协调，需统一预留，`Windows` 可以加严。无自动登录、付费、重试或切站。
- `meoz.ReadMonitor` 可处理持有人有权本地使用的同一请求六列文件，`Page` 提供 HTTP 状态与真实采集时刻，不填分页参数。未授权留存时不要保存响应。`ReportedMonitor` 保留类型、原码、可选简称、起止日和原因，日期使用上海时区，不补造原件关系。空数组按未覆盖，非空原报仍有 `meoz.ErrMonitorCoverage`，示例报告缺口并以非零状态退出。拒权、限流或业务码 1002 时分别保留无权、限流或 `meoz.ErrNotReady`。
- 网页样例仅说明结构。当前只完成[受控协议验证](../meoz/monitor_test.go)和公开材料的离线核对。未取得产品账户或可定时获取交易所原件的权限。恢复后在个人服务器运行无替换的独立工程，跨日期、证券和已开通市场核对真实目录，逐件查找原公告、独立解除记录及修订，复核生效前、有效期和解除后的状态。留存、展示与分发须另获许可。

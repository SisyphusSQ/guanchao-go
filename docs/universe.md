# 历史股票池与新股发行日历

在仓库根目录运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/universe`。[合成示例](../examples/universe/main.go)从三个截止点查看同一轮发行。最初计划 3 月 4 日上市，变更后计划为 3 月 5 日，最后可同时看到计划和实际记录。独立核对上市状态后，3 月 4 日排除尚未上市的股票，3 月 5 日有明确未停牌证据才纳入。

两个入口都使用[调用方有权使用的资料](sources/access.md)，支持直接查询或[注册客户端](client.md)。不联网下载名录或公告，不执行申购、缴款或交易。示例中的完整性只针对自造的范围。

`Register` 默认仅限本机。本人服务器定时查询时，使用[组合环境](history.md#客户端和错误)分别调用 `pool.RegisterFor(client, env)` 和 `ipo.RegisterFor(client, env)`。股票池须核对名录、各场所日历、历史状态和停复牌资料的使用许可。注册计算端点不会单独开放这些资料的查询端点。新股发行日历按自身许可独立注册。

## 按交易日重建股票池

1. 按[历史名录](directory.md)构造 `Directory`，明确要核对的市场和场所。默认检查沪深北，股票池仅使用股票。若只声明一个场所，结果只说明该场所。保留旧版和已退市证券的适用期，不能把今天的快照改成覆盖过去。
2. 对每个场所用[日历](calendar.md)、[历史状态](history.md)和[停复牌资料](halts.md)构造 `Halts`，再调用 `security.NewUniverse(source, directory, halts...)`。各资料必须使用一致的 `Scope` 和稳定 `ID`。同码、同名不构成合并依据。
3. 使用 `pool.Lookup(ctx, security.UniverseQuery{Market: market, Day: day, AsOf: cutoff})`。可用 `Venue` 指定场所，用非零 `At` 指定要核对的场内时刻。日期是交易场所的业务日，信息截止点与场内时刻相互独立。也可以 `pool.Register(client)` 后用 `security.UniverseEndpoint()` 查询 `security.universe`，选择 `model.MethodCompute`，支持 `day` 和 `instant` 两种粒度。

沪深北股票池和[停复牌点查](halts.md)采用相同的日期校验。指定单所或把 `Venue` 留空查询内地股票池时，非零 `At` 换算到上海时区后必须与 `Day` 同日。错日返回 `model.ErrInvalidRequest`，不会把错日的股票归入休市或场外排除项。`AsOf` 仍可晚于回放日期。

候选来自当时可见且在该日有效的名录，以及能独立证实上市阶段的稳定键。先按场所分别处理，再在各场所内按稳定键排序。不使用当前幸存者名单过滤旧记录。当日没有身份映射时，`Instrument` 为空，已证实的摘牌仍能解释排除原因。缺少当时有效的身份不能纳入可交易范围。历史简称有当日版本时优先采用，否则仅可使用选中的历史快照。风险不从名称前缀推断。

对每条 `security.Member` 分别检查 `Listed` 和 `Tradable`。两者的 `Status` 取 `Included`、`Excluded` 或 `Undetermined`，`Reason` 是主要依据。原始阶段、风险、市场与个股状态分别在 `Listing`、`Risk`、`Market` 和 `Trading`，可按相同稳定键和截止点回查资料。批次来源标识由创建方指定，应同时留存请求、各份输入的版本与来源。

| 判断 | 依据 |
| --- | --- |
| 已上市范围 | `before_listing` 和 `delisted` 排除。已上市、暂停上市、整理期和交易结束待摘牌仍在上市范围内。缺上市依据为未知 |
| 可交易范围 | 单独检查市场、场次、上市阶段和停复牌。休市、场外时刻、暂停上市、交易结束或停牌等均有明确排除依据。只有 `no_halt` 或 `resumed` 可在通过其余条件后纳入。按日发现 `intraday_halt` 时保留未知，可指定 `At` 继续核对 |
| 额外条件 | 默认不筛除风险警示或整理期。开启 `ExcludeWarnings`、`ExcludeDelistingPeriod` 或列出 `Boards` 后，仅改变可交易判断，分别以 `filter.warning`、`filter.delisting`、`filter.board` 解释排除。板块按当期原值精确匹配，任一命中即可。缺少所需风险或板块依据时不猜测 |

缺口可能在场所、名录、日历、场次、上市、停牌或筛选字段，分别可见 `venue`、`directory`、`calendar`、`session`、`listing`、`halt`、`risk`、`board` 等原因。已有独立依据可排除时仍保留其他查询失败。例如摘牌已确定但日历缺失，成员排除，批次报告日历缺口。只把明确的 `Included` 放进相应名单，另存未知行，不能将其计为已证实不交易。

## 按字段回放发行进度

[新股时间链](ipo-history.md)给出发行代码、申购标识、暂缓、取消和原始资料核对方法。

`security.NewIPOCalendar(source, coverage, events)` 接收每场所一项 `IPOCoverage` 和逐字段的 `IPOEvent`。用 `Scope`、场所时区 `Zone`、业务日期闭区间 `Dates`、覆盖声明公开时间 `Published` 表达可查范围。只有核实该范围内的已公开事件均收录时才设 `Complete`。零散样本、有断档的历史、只取得最新变更的资料都应标明不完整。

调用 `ipo.Lookup(ctx, security.IPOQuery{Market: market, Dates: dates, AsOf: cutoff})`，按需指定 `Venue`、`ID`。内地市场不限定场所时核对沪深北三地，含未提供的场所。客户端使用 `ipo.Register(client)`、`security.IPOEndpoint()`、能力 `security.ipo` 和 `model.MethodCustom`。

- 每个版本写明场所范围、稳定键、发行轮次 `Offering`、`Field`、`Kind` 与事件业务日 `Day`。可用 `Reference` 记录可公开的依据编号。申购代码如与上市代码不同，先核实身份，不以裸码归并。
- 计划用 `IPOPlan`，暂缓、中止和取消修订对应计划。确认结果用 `IPOActual`，同一轮次的每个字段按计划链与实际链各自选版。每个字段独立填写首次公开时间 `Published`。变更沿用首次时间，另填 `Revised`，同时保留旧版。先选出截止点可见的版本，再按变更后的日期过滤并按日期升序返回。只查询旧日期不会让已延期的旧版重新出现。
- `IPORecord.Revised` 表示变更。可确认首次版本且日期改变时 `OriginalDay` 给出原日。若缺原版或原日期不唯一，该项留空。计划到期不能自动生成实际结果。实际记录的业务日晚于场所当地截止日时报告冲突。执行结果另核[当日或事后披露](ipo-history.md#确认实际执行的日期)，日内先后由字段披露时间决定。日期级公告在当地披露日内无法确认可见，返回 `model.ErrTimeUncertain`，详见[时间约定](time.md)。

| 字段 | 业务日期和数值 |
| --- | --- |
| `IssueDate`、`Subscription`、`Allotment`、`Payment`、`ListingDate` | 发行、申购、摇号或配售、缴款、上市日期，`Value` 留空。缴款截止安排只能证明计划，不能证明个人缴款 |
| `IssuePrice`、`IssuePE` | 定价或相应指标的业务日。每股发行价用 `UnitCurrency` 并提供币种，发行市盈率用 `UnitRatio` 表示倍数 |
| `AllotmentRate`、`FirstDayReturn` | 中签率确定日及首日收盘相对发行价的涨跌幅所属日，仅接收已公布结果。使用 `UnitRatio` 或 `UnitPercent`，例如 1% 分别写 0.01 或 1 |

数值使用[精确值与缺失标记](values.md)。没有返回某项结果仅代表该视角没有确认的记录。未公开的信息不能提前填入计划或其他字段，公告更正也不能覆写旧版。发行日历不会替代实际上市、停复牌和时段依据。

## 验收与边界

两类查询都需要同时处理[返回记录和完整性](results.md)。遇到 `model.ErrPartial` 保留已有记录，并检查 `Failures` 的 `Object`、`Instrument` 和日期范围。场所级缺口使用如 `BJSE.stock` 的标识。完全缺史返回 `model.ErrNotCovered`，不能把缺史当作完整空集。资料有冲突可用 `errors.Is(err, security.ErrHistoryConflict)` 判断。

**公开合成测试**。运行 `CGO_ENABLED=0 GOWORK=off go test ./security`。[股票池测试](../security/universe_test.go)回放摘牌前后、停牌与场所休市、筛选和缺少名录。[发行测试](../security/ipo_test.go)核对申购日、延期公告前一秒和公告时刻、首日表现发布前后、北交所缺史与冲突。发行价、市盈率、中签率与首日涨跌幅的数值均为合成输入。

**独立消费核对**。2026-12-29 在仓库外用独立 Go 模块本地替换 SDK，通过公开客户端对照手写预期。Darwin/arm64 上关闭 CGO，Go 1.23.6 与 1.27.2 均分别在 `TZ=UTC` 和 `TZ=Asia/Shanghai` 下得到相同结论。合成名录含同码异所的证券。对 9 个日期执行 10 次回放，含跨周末与假日、停复牌、新上市、更名、风险警示、摘牌、缺日历与缺停牌资料。逐项检查 30 条成员的 60 个判断及可交易原因，读取最新名单后再查首日。另一虚拟市场使用 `America/New_York` 场次，核对夏令时切换前后两日开盘前一秒、开盘秒和收盘边界。

**公开事实单项核对**。另用一家深市发行人的[申购与摇号安排](https://static.cninfo.com.cn/finalpage/2025-02-19/1222570411.PDF#page=2)、[摇号结果与缴款安排](https://static.cninfo.com.cn/finalpage/2025-02-20/1222579561.PDF#page=1)、[上市安排](https://www.szse.cn/disclosure/notice/company/t20250303_612129.html)和[上市说明](https://www.szse.cn/aboutus/trends/news/t20250304_612164.html)，手工核对已申购、计划与实际摇号、计划缴款、计划与实际上市共六项。结合[上午场次说明](https://www.szse.cn/www/investor/knowledge/stock/deal/t20230621_601276.html)和[临停公告](https://www.szse.cn/disclosure/notice/temp/t20250304_612168.html)，核对临停前一秒、开始秒与公告复牌秒。三次均已上市，可交易判断依次为未知、排除、纳入。

以上单项核对在资料整理完成后回看，发行日历与名录都保留部分覆盖。未证明公告日内的最早可知时刻、实际缴款、成交能力或北交所及退市证券的完整历史。自备模块与第三方原件不随 SDK 发布。

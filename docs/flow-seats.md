# 龙虎榜、买卖席位与机构动向

```sh
go run ./examples/seats
```

[离线示例](../examples/seats/main.go)用两页合成披露核对一个同时进入买榜、卖榜的匿名机构席位。两个上榜原因共用同一笔买入 1.25 万元和卖出 600 元。市场查询只算一次，所选前列席位净额为 11,900 元。按另一原因和买方筛选时仍能看到原排名及原币金额。

## 查询与覆盖

1. 使用有权处理的披露资料。通过 [证券目录](../security) 确认当时的市场、场所、资产类别及代码，按[交易日历](../calendar)核实榜单起止交易日。保留原始发布时间及榜单统计口径的出处。接口校验证券标识和日期结构，不通过代码猜交易所，不用自然日相减来确定连续交易日。
2. 为每个场所准备 `flow.BoardSeries`。`Dates` 是上榜或统计截止交易日的覆盖区间。只有可以确认覆盖该范围全部榜单时才声明 `Complete: true`。只有若干席位、个别公告或一只证券的摘录，应保留默认的部分覆盖。来源名使用公开标识，每个口径绑定独立且稳定的 `Scope`。不得混入凭据、下载地址和私有游标。
3. `flow.NewLeaderSource(name, pageSize, series...)` 复制资料。开始查询前调用 `source.Register(client)`，使用 `guanchao.Selection{Source: name, Method: model.MethodCustom}`。同一场所的两个入口共享只读数据。每页最多返回 `pageSize` 个原榜片段。接入自有 Provider 时可按 `SeatsEndpoint()`、`LeadersEndpoint()` 分别注册，设置请求截止时间与 `guanchao.WithPageLimit`。原始取页未做时间过滤，只适合核对原始输入。
4. `flow.QueryLeaders(ctx, client, selection, q)` 在 `Venue` 未指定时分别查沪深北，指定时只查一个场所。`flow.QuerySeats(ctx, client, selection, id, q)` 只查单个标的。两者都取 `q.Dates` 闭区间内截止的榜单，再核对 `q.AsOf` 可见性、完整性、重复及冲突，最后执行 `q.Filter` 和本地汇总。
5. 先看错误、`Result.Completeness` 与 `Venues`，再读取结果。`Partial` 保留已取记录和失败范围，`ErrBoardCoverage` 表示自备资料为摘录，`ErrRankGap` 表示缺行。`NotCovered` 与 `Failed` 都不能解释成无人上榜。仅 `Result.Empty()` 表示已核实的范围内没有可见且匹配的记录。`Result.Meta` 标识本地计算，`Venues[].Meta`、`Reasons[].Meta` 和 `Ranks[].Meta` 可查来源。`Request` 及单票 `Instrument` 保留查询口径。不得把多个入口、多个筛选或多次查询得到的重叠结果直接相加。

`Published.At` 填披露的确切时刻，含该时刻起可见。只有发布日期时用 `Published.Day` 和 `Zone`，例如 `Asia/Shanghai`。同一当地日内返回 `model.ErrTimeUncertain`，次日才确认可见。未来披露不进入结果、冲突或重复明细。不得将采集时刻、收盘或文章提到的成交日当作披露时刻。

榜单以统计期末日为界，多日榜也看最后一天。对已可见的记录，用 `Published.DatesIn("Asia/Shanghai")` 换算披露可能落入的上海日期范围。整个范围早于期末时报 `model.ErrInvalidTime`，跨过期末日零点且包含前一日时报 `model.ErrTimeUncertain`，两者均不参与汇总。范围从期末当日或更晚开始时通过日期核对。

跨场所调用 `QueryLeaders` 时，同一 `MethodOnline` 来源返回拒权、限流或额度不足会停止派发。即使前页已有可用记录，也要检查 `Venues` 中每个场所的 `Failures`。未发场所标为 `Failed`，不设置 `Meta`，可用 `errors.Is(f.Err, guanchao.ErrBatchStopped)` 识别。未发送项保留停止分类，具体状态和等待时间看原始失败。单个场所未覆盖仍可继续查其他场所。限制解除后可用 `Venue` 指定待补场所重新核对，避免把先前的部分合计再次加进总数。

## 事件、席位与榜位

| 层次 | 键和操作 |
| --- | --- |
| 事件 | 同一来源内，`BoardKey` 由证券完整标识、榜单种类、统计首末交易日、`Scope` 和币种组成。`DailyBoard` 起止日相同，`MultiDayBoard` 首日早于末日。不同起点、范围、币种或种类的榜单分组列示。 |
| 原因 | 各个 `BoardInput.Reason` 可分别展开。未披露时留空。一个原因跨页可拆分席位，重复表头须有相同发布时间与排名深度。原因不同不产生第二份同口径成交额。 |
| 席位事实 | 在事件内用 `SeatInput.Fact` 关联同一披露事实。`Fact` 与 `Scope` 是 1 至 64 位的公开标识，以字母或数字开头，另允许 `.`、`_`、`-`。同名营业部、多个机构专用席位或同额记录都不足以认定同一事实。没有依据时分别标识并声明部分覆盖。保留原名、`Kind` 和 `Anonymous`，未知分类填 `SeatUnknown`。不得由名称推断账户或个人。 |
| 榜位 | `Reason + Side + Rank` 在事件内定位一个原始位置。买榜、卖榜分别从 1 开始。重复位置不得指向不同事实，同一事实在同原因同侧不得存在两个名次。`Ranks[].Original` 是具体榜位披露的金额，`Seat.Money` 可由同事实不同榜位彼此补充缺列。 |
| 深度 | `Expected.Buy/Sell` 填有依据的应有行数，0 表示未知。已见排名之间或之前的缺口，以及已知深度内的尾部缺口，均在 `Reasons[].Gaps` 保留闭区间。未知深度不会因读到末页便推断完整。 |
| 资料冲突 | 完全相同片段只算一次，重放另见 `Duplicates`。同一事实的原报数值、单位、明确占位符或名称等矛盾时，`ErrBoardConflict` 与 `Conflicts` 保留不同证据。金额、数量等无效的事件片段另见 `Invalid`。上述问题事件不参与汇总，其他可用事件保留。诊断依据核对过的可见输入，独立于筛选。 |

`SeatFilter` 的条件同时生效。`Board` 选榜种，`Reason` 和 `Name` 按原文匹配，`Kind` 可选营业部、机构等。`Anonymous` 非空时按布尔值过滤。`Side` 与 `Rank` 必须在同一原始榜位匹配。筛选不重排原名次，保留事件本身的成交总额、另报机构金额和筛选前的排名缺口。

## 怎样复算

- `Amounts` 的买、卖和实报净额用 `model.Value`，保留币种与货币主单位、百分之一主单位或万主单位。转换结果同时保留 `Source` 和 `Normalized`。买、卖和成交量额不得为负。成交量支持股、万股，不猜每手数量。缺列用 nil，空值和占位符用 `Missing`，真实零必须有数值。
- `Money.Net` 仅在已知双边时计算买入减卖出。`ReportedNet` 独立保留，可与复算值比较，不能据此补算未披露的另一侧。`Leader.Institutions` 为来源单独公布的机构金额。若只披露一段时间的机构累计结果，使用 `InstitutionWindow`，不附席位与排名，不加入 `Totals`。`Kind: flow.Institution` 查询的是原榜中的机构席位。
- `Totals` 对同一榜种、统计首末日、口径和币种的已选事件跨场所合计。`Buy/Sell` 是所有匹配事实的双边实报分项，`RankedBuy/RankedSell` 只取对应方向原榜实报，每个事实每侧最多一次。`Known` 仅加有数值项，`Missing` 统计已选项中的缺数。整行缺失另看 `Gaps`。`Net` 仅在入选原因的双侧榜深已知、排名无缺口且所选席位都有双边数值时提供。
- `TradingAmount` 是所选事件同口径的完整证券成交额分项，由原始披露单独提供，每个事件最多一次。`TradingVolume` 同理保留在事件上。选中某一席位时，成交总额仍属于整只证券。席位买卖相加会混合交易双方，不能替代完整成交额。`KnownDepth` 只描述所选榜单的已知排名范围，即使为真，仍须检查市场覆盖。前列席位净额不代表全市场资金流或账户持仓变动。

## 可复核的证据和边界

- 同一日榜的人工抽查可在《证券时报》数据宝按 2026 年 12 月 23 日、证通电子和龙虎榜定位。逐项比对当日振幅、涨幅偏离、换手率三个原因与同一个买榜第四位的机构属性、买卖列和万元单位。三个原因共用当日披露。仅人工核对字段，遵守该报 2025 年 4 月 26 日版权声明，未将原表、数值或正文纳入程序和仓库。
- [《上海证券报》2016 年 10 月 27 日报道](https://paper.cnstock.com/html/2016-10/27/content_738181.htm)中回顾的特力 A 6 月 23 日单席，用[发行人复牌公告](https://static.cninfo.com.cn/finalpage/2016-07-05/1202450290.PDF#page=1)核对标识。独立消费模块按报道日期核对该席位名称、买榜首位、万元换算。未由涨停推断上榜原因，未报卖出和净额保持未知。
- [东北电气 2018 年 1 月 18 日异常波动公告](https://static.cninfo.com.cn/finalpage/2018-01-18/1204338963.PDF#page=2)正文第二节第 7 项给出 1 月 16 日至 17 日机构累计信息。独立消费模块以 `InstitutionWindow` 核对买入真零、卖出万元、净额及时间窗。异常波动属于公告背景，未由此编造多日榜或单个席位。两次独立核对均使用局部覆盖，验证发布日期内不提前可见、次日市场和单票结果一致。临时资料未保留。
- [本地测试](../flow/seats_test.go)用合成的分页、重叠原因、同名匿名机构、双向榜位、缺行、单边、跨市场及冲突输入核对计量。公开抽查不证明整榜的获取或分发权限。[交易所来源](sources/access.md)未新增直连许可，尚未接入交易所整榜。获得对应产品、用途、范围许可后，方可用同一统计口径的完整榜单核对原始原因、排名深度和量额，再与同条件个股结果逐项对照。

## 单券单日账户原报

相对 v0.1.0，新增两个独立账户产品及本人明确授权环境的离线入口。`LeaderSource.Register(client)` 仍只注册本机。已获自备资料处理许可时，用 `RegisterFor(client, guanchao.Server|guanchao.Scheduled|guanchao.Offline)` 显式声明可用环境。自备资料不会产生网络请求或启动调度程序。

[账户示例](../examples/disclosedleaders/main.go)选择深市 000001 和 2024-02-21。`go run ./examples/disclosedleaders` 默认离线核对配置。`-source asharehub` 或 `-source quantsonar` 二选一。每次只查榜单统计，改用 `-seats` 时只查席位。本人确认所选账户产品、当前设备或服务器非商业研究、当期证券身份、人民币计量和剩余额度后，才可向进程注入对应 Key 并加 `-online`。不给密钥兜底，不重试或切源。拒权、限流或协议错误时停发。只在内存处理，留存和对外展示需独立核权。

| 入口 | 原报与限制 |
| --- | --- |
| `flow.ReportedListingEndpoint()` | `TopList` 单日统计。`Close` 为收盘价原数，`ChangePercent`、`TurnoverPercent` 为百分数。`Amount` 为该产品标注的成交额，`Buy`、`Sell` 和 `LAmount` 按人民币元保留，不能据此反推披露席位或完整成交额 |
| `flow.ReportedSeatEndpoint()` | `TopInst` 保留明细行、原名、原因、榜单方向代码、双边金额、净买入实报和复算。缺列为 nil，明示空值有 `MissingEmpty`，实报零独立保留。双边非空才计算本行买减卖，不跨行补齐 |
| `flow.TradingDayQuery` | 仅按 `symbol` 和 `trade_date` 查询；`Day` 为上海交易日。响应按原证券和日期逐行核对。`Row` 从 1 开始，限本次响应。`Meta.Collected` 是获取时间，不等同披露日或版本时间 |

### <a id="asharehub"></a>AShareHub

2026-12-31（上海）核对 [V2 榜单](https://asharehub.com/zh/docs/top-list)、[统计字段与样例](https://asharehub.com/en/docs/top-list)和[席位说明](https://asharehub.com/zh/docs/top-inst)。仅本人确认产品与后台权限的沪深股票。使用 [AShareHub 账户](sources/asharehub.md#asharehub)和 `ASHAREHUB_API_KEY`，与调研路径共用单并发和 100 次滚动 24 小时窗口。`/v2/market/top-list` 与 `/v2/market/top-inst` 分别登记。两项都没有稳定分页和版本依据，查询结果只核对当次返回。

- 榜单 `l_amount` 的文字摘要和字段表存在歧义。字段表标机构成交总额，样例可由买入和卖出**相加**复现。按此口径提供 `LAmountBasis="buy+sell"` 和 `Computed`，不据此确认席位集合或全部机构。若未列原因，`Reason` 留空。
- 明细的 `side` 按该来源的 0 买榜、1 卖榜解释。`buy_rate` 和 `sell_rate` 按百分数记录。仅明示“机构专用”的席位按匿名机构处理，不能据此识别具体机构。代码未核准时保留原码。未从字段推断席位排名。

### <a id="quantsonar"></a>QuantSonar

同日核对 [REST 数据约定](https://quantsonar.com/docs)和 [OpenAPI](https://quantsonar.com/openapi.json)。沪深北本人持有 PRO 权益、证券在对应时段的代码已核实时，按[账户限制](sources/quantsonar.md#quantsonar)使用 `QUANTSONAR_API_KEY`。`/v1/market/top-list` 与 `/v1/market/top-inst` 分别登记。通常单客户端共用 200 次/分钟间隔，含 FREE 产品时收紧。6000 行起按可能截断处理。

`l_amount` 在该产品表列为净买入，应用 `LAmountBasis="buy-sell"`。不套用另一产品的合计、席位方向编码、机构分类或比例单位。故 `SideCode` 有原码时仍可同时见到空 `Side`、`Kind=SeatUnknown` 和 `PercentRates=false`。两家原报的复算与实报不同时，同时保留原数和 `flow.ErrBoardConflict`。

### 确认席位和回放

空数组按未覆盖处理。非空结果因明细身份、公告版本和整榜覆盖未获确认，随可用行返回 `flow.ErrBoardCoverage` 和部分错误。示例会以非零状态退出。调用方应按 `Records` 与 `Failures` 分开核对，不能对相邻批次或同日多次响应直接累加。

1. 从获权披露确认日榜或多日榜、统计首末交易日、证券和上榜事由。按交易日历核对，不能仅见“连续三个交易日内”就倒推实际首日。跨公告日保留同样的交易区间，并按各自原件和公开时刻分版本。不要把两次更正前后的行混入同一版本。
2. 用 `ReportedSeat.BoardInput(flow.SeatProof{...})` 明确原榜 `Key`、披露 `Published`、榜深 `Expected`、可验证的 `Fact`、`Side`、`Rank`、`Kind` 和 `Anonymous`。若一致事实出现在两侧或多个原因下，应给同一 `Fact`。同名、同位置或同金额不足以证明是同一席位。无可靠依据时停留在原报层。
3. 用上文的自备入口按 `AsOf` 查询。只有日期级公开证据时按当地次日确认。结合原因、排名和身份核对后再看 `Totals`。单一批次未披露其他排名时不要补齐或认定整榜为空。

[受控接口核对](../internal/tradereport/seats_test.go)及[跨公告日双榜回放](../flow/reported_seats_test.go)仅验证协议和离线计算。未读取任何真实账户或整榜。恢复后须在独立无替换模块、个人服务器中逐项核准收费、可用证券、跨日批次、披露变更、方向和原单位，并对照同券多原因、日榜和多日榜验证实际返回。

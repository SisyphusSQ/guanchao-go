# v0.1.0 到 M2 的公开 API 差异

v1.0.0 与 v0.1.0 代码相同。v2 Beta 的根包和子包已迁入 `github.com/SisyphusSQ/guanchao-go/v2`，参阅[更新导入路径](migration.md#更新导入路径)。

本页对照 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/tree/7a1dfebe0389d1f6e607c4869a4620f4dc11cbd8) 和 [开发提交 69dcbcbc62b9](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61)。这次比较只覆盖表中快照。后续提交和发行候选须重新比对，未核实的破坏性变化会阻塞候选。

| 对照项 | v0.1.0 | 本次开发快照 |
| --- | --- | --- |
| 实际模块版本 | `v0.1.0` | `v0.1.1-0.20261231034625-69dcbcbc62b9` |
| 模块摘要 | `h1:xJDO1i1eqf4/whvIsCkDnudv+/H4lJr+++3D8YqXPYA=` | `h1:kUfImLP+n7YQRzJgv3wboBtAOoF6YH9oboyVQKeNSWY=` |
| 可导入公开包 | 42 | 72，保留全部原包，新增 30 个 |
| 公开接口 | `Provider`、`ContractProvider`、`HTTPClock` | 三个接口的方法要求保持不变，另加可选的 `QualityProvider` |

上表两个历史版本的模块路径均为 `github.com/SisyphusSQ/guanchao-go`，最低 Go 1.25.0。相较 v0.1.0，`go.mod` 增加 `github.com/gorilla/websocket v1.5.3` 和 `golang.org/x/net v0.58.0`，`golang.org/x/text` 从 v0.28.0 升到 v0.41.0。按实际消费工程确认所选版本。仅导入部分包的可执行文件可能不链接上述全部依赖。

## 已使用 M2 开发快照的程序

### 从 dfd5c422ea10 升级

对照[上一份导出](https://github.com/SisyphusSQ/guanchao-go/tree/dfd5c422ea107e9d2acf6647f2a8064a515311cf)，这次仅新增一个类型、两个函数。旧调用可继续使用，既有公开字段、方法集、JSON 格式和模块依赖未改。

- [按日方向对照](market-breadth.md#moneytree)新增 `moneytree.DailyReference` 和 `moneytree.DailyReferenceEndpoint()`。原 `moneytree.NewClient` 选 `ByDate: true` 时多注册 `stock.daily_reference`。枚举客户端能力时不要依赖固定条数。传上海日期 `model.Date`，同日查询可复用最近一次按日文件。结果仅覆盖 `ConfirmedCNY` 名单。`PreClose` 是当日涨跌参考价，不能替代昨收。空基准、原报零和缺行分别处理。原日线字段和查询方式不变。
- [港美普通股日收盘](sources/overseas.md#tickflow)新增 `tickflow.NewOverseasWatchlistClient`，用非空 `map[model.InstrumentID]model.Currency` 明确列出已核场所和币种。只登记所传名单，不附加默认股。美股代码在 XNAS 与 XNYS 重复时同时匹配 `model.ErrInvalidRequest` 和 `model.ErrAmbiguousCode`。沿用 `overseas.ReportedCloseEndpoint()` 及各所当地日历。`NewOverseasHistoryClient` 仍只登记原两只股票。

### 从 c1d44ae5158d 升级

从 [c1d44ae5158d](https://github.com/SisyphusSQ/guanchao-go/tree/c1d44ae5158dd4875d906c559e1514ef086aa7f0) 到 `dfd5c422ea10`，新增 `cnb`、`fed`、`overseas` 三个包，共增 46 项[公开声明](api-changes-index.md)。原有签名、方法集、字段位置、JSON 标签、可比较性及模块依赖均未变。**自定义来源使用 `cnb` 或 `fed-rss` 的程序须先改名**，大小写变体也受限。同步修改选择条件和缓存键，旧续点留给原版本，不能移作内置来源的续点。

| 涉及的调用 | 升级时需要处理的变化 |
| --- | --- |
| [沪深 ETF 匿名快照](etf-quotes.md#匿名快照的手数与份额) | AShareAPI 的 `Lot` 现在给出每手 100 份。原报成交量仍为手，用 `Convert(model.UnitFundShare, v.Lot)` 换算一次。旧缓存缺规格时不要径直按份读取。该项不再因每手数量未知返回 `model.ErrUnitMismatch`，仍要核对时效和其他缺口。分时及 TickFlow 的量纲另查。 |
| [匿名报价等待](reported-quote.md) | 无可交付行时，用 `ashareapi.RetryAfter(err)` 从单次调用的错误链取明确的正等待时长，返回零只说明未取到。已交付的行和 HTTP 诊断分别检查，多个等待要求取最晚截止。`model.QueryError` 的 JSON 不保存业务等待时长，跨进程共享额度时需另存等待截止。 |
| [沪深 ETF 目录](fund-reference.md#tickflow) | `tickflow.NewETFDirectoryClient` 配合 `etf.ReportedListingEndpoint()`，按场所查目录或六位代码。上市日缺失时 JSON 省略 `ReportedListingDate`。场内标识不能替代基金及份额的时点映射。 |
| [股票与行业标的池](stock-directory.md#stock-pools) | `tickflow.NewStockPoolClient` 分开查询目录和显式指定的成员。目录中 `Members` 为 nil，详情完整且确实为空时才是空列表。按完整池 ID 和证券场所反查，不能据采集快照推断历史存续或行业父子关系。 |
| [港美股票日收盘](sources/overseas.md#tickflow) | `tickflow.NewOverseasHistoryClient` 只接入 `00700.HK` 和 `AAPL.US`。用 `overseas.LatestRegular` 按香港或纽约当地日历找已结束的常规时段。缺指定日或缺收盘时检查 `overseas.ErrMissingClose`，不要拿旧价或盘后价补齐。 |
| [国家统计局主表](sources/nsdp.md#nbs-nsdp) | 页眉和唯一数据主表可分开。按 `nsdp.Series` 枚举处理的程序须识别新增的国内信贷及三项债权。四者均为期末余额，`Money` 为空。不可把两期差当作新增信贷，缺总额也不按分项补齐。 |
| [捷克国家银行](sources/cnb.md#cnb) | `cnb.ReferenceEndpoint()` 按布拉格公布日查报价，保留期号。按 `Reference.Quantity` 个基准币对应 `Rate` 个捷克克朗解读，不把百单位报价当成单价，也不把周末沿用的旧价当新报。 |
| [美联储新闻稿](sources/fed.md#fed-rss) | `fed.PressEndpoint()` 读取当次索引。`fed.Page` 的游标仅对原完整结果和同一页长有效。换窗口以 GUID 核对条目，同秒可多条，移出窗口不代表撤回。 |

### 从 c020306e1b07 升级

从 [c020306e1b07](https://github.com/SisyphusSQ/guanchao-go/tree/c020306e1b07a17976fcbaa4832121667be0d2e1) 到 `c1d44ae5158d`，**`ashareapi.ReportedBreadth` 不再可比较**。它是 M2 才有的类型，从 v0.1.0 直接升级的程序不涉及这项破坏性变化。

- [市场广度](market-breadth.md#ashareapi)在 `UpPercent` 后增加 `Buckets []BreadthBucket`，后续七个字段的位置顺延。改用具名初始化。不要再把整个结果用作映射键、传给要求 `comparable` 的泛型或用 `==` 比较。同一快照内可用表号和行号定位，跨快照另核来源和版本。按顺序比较分组可用 `slices.Equal(a.Buckets, b.Buckets)`。同名区间可重复，未报分组不能按零家处理。
- 新版标准 JSON 即使对零值也写出 `"Buckets":null`。旧版严格解码会拒绝该键，普通解码再编码会丢失分组。用新对象读旧 JSON 时，分组未知。新旧缓存分开保存。
- SDK 保守核算匿名额度，将 `structured` 和 `tables` 的行数相加，重复摘要也计入。供应商如何扣除重叠行仍待确认。合计超过 30 行会报 `model.ErrProtocol`。若摘要明确为空数组且有可读区间，会返回部分结果，须另查统计范围和时刻。重用旧账本前先核对漏计的表行，不能按可用分组数计费。

新增包 [`nbs/nsdp`](sources/nsdp.md#nbs-nsdp) 使用 `golang.org/x/net/html` 读取国家统计局主表。外部适配器使用 `nbs-nsdp` 或其大小写变体须先改名，再分开配置、缓存和续点。只有本人获准研究时才选择 `nsdp.NewClient` 和 `admission.PersonalResearch`。旧的 RSS 和自备月表查询不会自动转到主表。

- 每次按 `nsdp.Query.Series` 取各行最新期及前一期。货币 M1、M2 是月末余额，GDP 有当季额和指数，CPI、PPI 是定基指数。不能直接替代年初累计值、同比或环比。按 `Period`、`Previous`、单位和基期辨认。页面更新日和本人取件时刻均不能证明逐项首发或修订时刻。
- 金融部门表头或跨行占列使货币数据错位时，检查 `model.ErrProtocol` 和对应的 `Failures`，仍可读取对齐的其他项目。空白值和零值分开处理。

[期交所日表](sources/taifex.md)的盘后 `SettlementPrice` 另接受字符串 `"NULL"` 作为缺失占位。一般交易时段的同一字符串、JSON `null` 和其他数值列仍按各自原有规则处理。

### 更早的开发快照

从 [21c216873f0c](https://github.com/SisyphusSQ/guanchao-go/tree/21c216873f0cc84c2c0108c58259a1739c6f4378) 到 [69f9ff0b6df6](https://github.com/SisyphusSQ/guanchao-go/tree/69f9ff0b6df628fa6f7e516958b57510c295dbcc)，公开声明仅新增根包错误变量 `guanchao.ErrBatchStopped`。从 `69f9ff0b6df6` 到 `c020306e1b07` 新增两个包、22 项[索引条目](api-changes-index.md#新增包)。既有声明、方法集、字段标签及模块依赖保持不变。

- [香港证监会通函](sources/sfc.md#sfc)的 `sfc.NewClient` 只读当期繁体通函索引，须先确认私人阅览条件并保留版权通知。`sfc.Changes` 比较两次结果，条目移出窗口不证明通函已撤回。
- [ChinaData 月报](sources/chinadata.md#chinadata)的 `chinadata.ReadMonthly` 读取本人获权的内存资料。五条在线路径均已暂停。采集时刻不能当作首发或修订时刻。
- 两个包都新增了保留来源名。与 `69f9ff0b6df6` 对照，即使使用空目录，以 `SFC` 或 `CHINADATA` 注册自定义快照也从成功变为 `model.ErrUnsupported`。升级前先改用独立来源名，分开对应配置、缓存与续点。

从 `69f9ff0b6df6` 升级还须检查以下行为。

| 场景 | 调用方需要注意的变化 |
| --- | --- |
| [跨场所快照](stock-quotes.md)、[龙虎榜](flow-seats.md)和[板块资金排名](sector-rankings.md) | `stock.QuerySnapshot`、`flow.QueryLeaders` 和 `sector.Directory.Rankings` 遇同一在线来源拒权、限流或额度不足时保留已有数据，停止后续派发。用 `errors.Is` 分别检查已发请求的限制和未发项的 `guanchao.ErrBatchStopped`。单项未覆盖不会触发该停止规则。 |
| [账户分时](stock-minutes.md)、[盘口](reported-book.md)和[板块榜](sector-board.md) | 同一响应中的协议或数据错误可以和 `model.ErrRateLimited` 并存。先检查错误链和等待提示，再决定是否补取。不要将一般解码失败推断为限流。 |
| [远程原件](content.md)与[恒生 LIGHT 云](sources/hscloud.md) | 回调返回时如已取消或超时，调用方仍需检查同时发生的拒权、限流或额度不足。不要依赖私有回调错误原文。 |
| [公告](disclosure.md)和[新闻](news.md) | 同一公告在不同渠道指向上版的编号不同时，签发身份须在可见记录中唯一可核。核实时用 `Item.Parent`，原号见 `Sources`。同一证券的新闻映射缺口按档案分别报告，不能只处理首段。 |
| [期交所日表](sources/taifex.md) | 该产品另接受 `application/octet-stream` 下载类型，仍校验 UTF-8、JSON 数组和各行内容。 |

从 `21c216873f0c` 或更早的开发快照升级，还须注意以下变化。

| 场景 | 调用方需要注意的变化 |
| --- | --- |
| [在线批次](pagination.md#批量和中断) | `QueryBatch` 在 `MethodOnline` 下收到拒权、限流或额度不足后停止派发。用 `errors.Is(item.Err, guanchao.ErrBatchStopped)` 找出未发送项。它们保留请求和停止分类，结果和续点为零值，`Pending` 为空。只给实际发出的请求记录 HTTP 状态。限制解除后，失败项按已确认续点恢复，未派发项用原请求新查。回退时由应用自行控制停止。 |
| [响应读取中断](transport.md#超时限速与重试) | 收到 401、403 或 429 后读取响应体时取消或到期，主分类仍是取消或超时。另用 `errors.Is` 判断 `model.ErrUnauthorized` 或 `model.ErrRateLimited`。403 还匹配 `guanchao.ErrPermissionDenied`。429 的有效 `Retry-After` 继续约束后续请求。 |
| [匿名报价](reported-quote.md) | AShareAPI 回显的证券与请求不符时，错误可同时匹配 `model.ErrProtocol` 和 `model.ErrRateLimited`。股票和 ETF 的可用缓存行遇明确限流或正等待仍会保留，检查 `Failures` 的 `availability`。普通降级不能推断为限流。已发请求空报或行数未知时预扣 30 行，合格的非空数组按实收计。超过 30 行的响应不交付，已确认的超额行仍计入预算。指数、板块和商品日线为空且明确裁剪时同时匹配 `guanchao.ErrTruncated` 和 `model.ErrNotCovered`。 |
| [周期行情](stock-bars.md#时间边界) | 整日停牌与明确休市冲突时，`QueryBars` 和 `Aggregate` 报告 `calendar.ErrConflict`。有记录的受影响周月线标为 `Incomplete` 和 `Provisional`，`BarPairs` 跳过该窗口。[北市原报](beijing-bars.md#读取原数)排除冲突窗口，保留其他窗口。日历缺报时不推断休市。 |
| [USGS 年报](sources/usgs.md#原件与失败) | 仅查书目时单响应仍限 16 MiB。配置 `usgs.Config.AllowPDF` 后，该客户端的书目和原件共享 20 MiB 的单响应上限。预留读入和验证原件的缓冲空间，仍需逐件核权。 |

[预测示例](forecasts.md#修订版没列出目标财年时)补充了修订缺年和统计时区的核对方法，`Forecasts.Lookup` 的选择规则未变。

## 从哪些地方开始改

以下检查点以 v0.1.0 为基准。

| 检查点 | 影响与处理 |
| --- | --- |
| 移除接口 | [逐项迁移表](migration.md#逐项迁移)列出六组用途和全部 71 项删除。保留功能选择具体合约、当日统计、获权资料或供应商原报。移除的计算均无等价替代。 |
| 结构体初始化 | 22 个原有类型新增 31 个直接字段，另一个类型 `signal.LimitStats` 移除 `Yesterday`。用字段名初始化，检查嵌入类型新增的同名选择器。 |
| 方法集 | 既有接收者新增 104 个直接方法，`flow` 两种类型别名另可用 `RegisterFor`。检查自有嵌入类型的名称冲突和可选接口断言。没有给原有接口增加必需方法。 |
| 错误 | 旧错误常量值保持不变，随功能删除的哨兵见[声明差异](migration.md#声明差异)。对错误链用 `errors.Is`，可用 `model.ErrorKinds` 汇总公共分类。鉴权、权限和配额错误要停止。错误文本及原始原因对象不能当持久化契约。 |
| 来源与回退 | 按[传输说明](transport.md)处理账号、等待时间和停用条件。成功响应上的 `Retry-After` 也可能限制后续请求。仅在明确开启的[切换策略](fallback.md#核对时效)下使用候选。要求延迟上限后，候选证据不足可被 `RejectDelay` 拒绝，实际完整结果超限时保留结果并返回 `model.ErrData`。 |
| 历史可见性 | `VisibleAt` 以公开时间判断。`VersionTimes.AvailableAt` 还要求来源可用时间。本人何时取得须另查该版采集证据。日期精度在当地当天通常无法判断先后，保留 `model.ErrTimeUncertain`。见[时间口径](time.md#按来源判断可用时间)。 |

### 旧程序还需要检查哪些行为

- 外部适配器使用的来源名不可与内置来源重名，大小写不区分。与旧版相比，新增的 26 个保留名为 `alberta`、`ashareapi`、`asharehub`、`bea`、`chinadata`、`cnb`、`ecb`、`fed-rss`、`hscloud`、`lixinger`、`massive`、`meoz`、`moomoo`、`nbp`、`nbs-nsdp`、`nbs-rss`、`nbu`、`quantsonar`、`ricequant`、`sfc`、`sh2`、`sparkdata`、`taifex`、`top369`、`treasury`、`usgs-mcs`。原有 `s05` 虽已移除最后一条准入声明，名称继续保留。即使传入空目录，外部适配器使用这些名称注册也会得到 `model.ErrUnsupported`。改用独立标识，更新查询、配置、缓存和续点，并按[来源准入](sources/admission.md)核对用途。
- 解析异常页仍须检查错误链。拒权、限流或取消可能与 `model.ErrProtocol` 同时出现。[两融查询](flow-margin.md)的某一路径遇拒权、限流、配额不足、取消或超时会停止后续分派。单个市场明细失败时，不能假定市场总数和核对结果已取得。
- [TickFlow 日线](sources/daily.md)的空数据对象表示未覆盖。须将未覆盖与返回正确证券的完整空列分开。原始行数触达请求上限时须检查 `stock.ErrSourceLimit` 和 `guanchao.ErrTruncated`，不要把满页当作完整历史。使用[内置日线合成周期](stock-periods.md)时，区间末日必须早于截止时刻在上海的日期。

### 自备资料的注册环境

沿用原来的本机入口时，适用范围仍是 `guanchao.Local`。移到本人服务器定时运行前，先确认该产品、资料与处理方式获准用于相应环境。在客户端选用 `guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled)`，再给实际需要的端点登记这两项用途。只登记 `Server` 的路径不满足组合要求，查询时返回 `model.ErrUnsupported`。同一路径只注册一次，在线方法不能声明 `Offline`。见[客户端](client.md)和[环境实测](m2-verification.md#本人服务器非交互取数)。

- [日线](stock-daily.md)、[周期](stock-bars.md)等单入口数据源使用 `RegisterFor`。一个对象有多个产品时，分别选择所需方法。例如上市和风险分别用 `RegisterListingFor` 和 `RegisterRiskFor`。逐项警示由 `WarningBook.RegisterFor` 单独登记。[ETF](etf.md#按用途注册自备资料) 的报价、份额、参考净值和折溢价也须逐项选择。
- 注册用途不改变取数方式。例如自备日线用 `model.MethodCustom`，逐项警示用 `model.MethodCompute`，远端文件 `content.RegisterRemoteFor` 用 `model.MethodOnline`。新增的[恒生 LIGHT 云 896](sources/hscloud.md)和[台湾期货交易所](sources/taifex.md)也各自受产品条件约束。
- 同时嵌入 `*stock.DailySource` 和声明同名方法的应用类型后，原来无歧义的 `RegisterFor` 可能编译失败。明确指定接收者，如 `x.DailySource.RegisterFor(client, env)`。还要复核依赖方法是否存在的接口断言。

### 时间、缺口和错误处理

| 场景 | 升级时如何核对 |
| --- | --- |
| [股票报价](reported-quote.md) | `AgeAt` 只计算报价年龄。实收时刻缺失、晚于观察时刻，或业务时间与收件矛盾时，`FreshnessAt` 返回 `FreshnessUnknown`。已知报价时间不证明已收到。 |
| [日线与周期对账](reconciliation.md#可比较的范围) | `NewCollectedDailySource`、`NewCollectedBarSource` 记录实际同批取件时刻。旧构造函数仍可读原表。缺时刻不得作完整对照。已结束的周月按末个应报日，日线合成按各输入日检查。场次已知时核到末场结束，过早取件检查 `model.ErrTimeUncertain`。整日停牌与休市证据重叠时，检查 `DailyPairs` 对应窗口的日历冲突。 |
| [停复牌](halts.md#事件和版本)与[新股日历](ipo-history.md) | 沪深北股票点查时刻须与上海业务日一致。日级实际复牌和新股执行结果按确认版本的披露日核对，不能把计划当执行。时点证据不足与已知冲突分开处理。发行价和发行市盈率可提前披露。 |
| [ETF 折溢价](etf.md#两种折溢价) | 跨日查询分别核实两日的场内身份。价格与参考日不符时检查 `etf.DifferentDay` 和两侧缺口，保留可核实的一侧，不能用错日数据算比率。 |
| [利率](rates.md#输入和输出)与[汇率](fx.md#选择报价) | 首次公开与更正分别按适用时区换算，确定早于业务日的更正会被拒绝。汇率缺历史原版、尚未发布、披露日期精度不足分别检查 `fx.ErrHistory`、`fx.ErrUnpublished`、`model.ErrTimeUncertain`。 |
| [单券公告](disclosure.md) | 即使没有返回公告，仍逐日核对当期身份。无法确认时检查 `security` 失败范围与 `model.ErrNotCovered`，不要推进旧续点。受损的公告或研报正文另查 `content.ErrMediaType`，不能当作完整正文缓存。 |

### 原有类型新增的取值

对照请求与结果的 `switch`、数据库约束、缓存和解析白名单。未识别的值应保留并提示调用方核对，不能归为成功、无数据或默认类别。

| 类型 | 新增常量 | 解读 |
| --- | --- | --- |
| `guanchao.Rejection` | `RejectDelay` | 候选的延迟条件未满足。 |
| `disclosure.Event` | `Replacement` | 公告明确替代早先版本。 |
| `etf.Issue` | `MissingClose`、`NotReceived` | 缺收盘价与截至当时仍未取得资料分别处理。 |
| `index.Indicator` | `PE` | [PE 与 PETTM](index-history.md#估值文件和迁移)单独读取。 |
| `interaction.AnswerState` | `QuestionWithdrawn`、`RepliesWithdrawn` | 提问已撤回与可见答复均已撤回分别记录。 |
| `macro/credit.Item` | `M1` | 按[货币供应量](credit.md)的统计月份和口径版本比较。 |
| `news.Kind` | `Policy` | 政策流带独立条件，不能直接沿用快讯的续点。 |
| `security.IPOField` | `IssueDate` | 发行日期与申购、定价、上市分开。 |
| `security.IPOKind` | `IPOPostponed`、`IPOSuspended`、`IPOCanceled` | 分别保留延期、中止和取消证据，不按原计划推定后续安排。 |

## 原有结构体新增的字段

这里只列 v0.1.0 已有类型新增的直接字段。经嵌入可见的选择器另见[新增声明索引](api-changes-index.md#受嵌入和别名影响的调用)。

| 包 | 类型与字段 | 消费者需要核实的含义 |
| --- | --- | --- |
| 根包 | `SourceContract.Delay` | `nil` 表示未约定。指向零表示要求已知无延迟。 |
| `disclosure` | `Record.FirstCollected`、`Record.Reason` | [公告](disclosure.md)的首次取得、补充与撤回原因须按版本保存。 |
| `equity` | `HoldingChange.Role`、`Notice.Collected`、`Notice.Withdrawn`、`Plan.Collected` | 区分公告时角色、[权益事件](actions.md)的取得和撤回。[回购差分](ownership.md)遇中断时保留缺口。 |
| `finance` | `PricingInputs.Totals`、`Repricing.Totals` | [同日总量](valuation.md#只有股本总量时)需同时核实公司总股本与报价类别股数。输入与完整股本库互斥。仅有总量时得不到流通市值。 |
| `finance` | `Notice.Withdrawn` | [预告快报](earnings.md)的明确撤回须保留公告证据。 |
| `index` | `Info.AliasPeriods`、`Info.BaseDate`、`Info.History`、`Info.Publisher`、`Query.Name`、`Query.Publisher` | [名称和别名](index-directory.md)按业务日和披露时间核对。发布方与编制方分开。 |
| `index` | `Composition.WeightDenominator`、`WeightFile.Denominator`、`WeightSet.Denominator`、`Ratios.PE` | [权重分母](index-members.md)须明确。[PE](index-history.md#估值文件和迁移)须显式选择，不能补充缺失的 PETTM。 |
| `interaction` | `Version.Withdrawn` | [提问和答复](interaction.md)按版本判断撤回，不能用旧正文填回。 |
| `news` | `Entry.Regulation`、`Query.PolicyFilter` | [政策](news.md)的发布、施行和废止日期不同，原有非政策查询不带政策过滤。 |
| `sector` | `Header.Collected`、`View.Withdrawals` | [成员](sectors.md)的取得时间与退出记录另行读取。 |
| `security` | `IPOEvent.Collected`、`IPOEvent.Instrument`、`IPOEvent.IssueCode`、`IPOEvent.SubscriptionCode` | [新股](ipo-history.md)的证券身份、发行码、申购码和取得时间分开记录。 |
| `stock` | `Bar.InProgress` | [周期](stock-periods.md)是否结束与报价是否定稿分开。旧快照缺少此字段，不能推定当时已经收盘。 |
| `stock/adjust` | `ExDate.Distribution` | [差异化分派](adjustments.md)须有适用的实发依据，试算结果与历史回放分开。 |

## JSON、续点和缓存

- 上表中非空的新增字段可能被旧版严格读取器拒绝。即使只用原字段，标准 JSON 编码也会在 `SourceContract` 写出 `"Delay":null`，在 `index.Query` 写出 `"Name":""`、`"Publisher":""`。上表其余字段声明了 `omitempty` 或 `omitzero`，不保证自定义编码或非零字段的表示不变。对旧来源文件和缓存保留原件，严格读取失败时按版本分开解析。
- `finance.PricingInputs` 和 `finance.Repricing` 的 `Totals` 为空时不写入 JSON。回退时，旧版严格解码会拒收非空字段，普通解码再写回会丢失总量依据。分开保存两种格式。只能取得当天总量的计算须停用，不能据此补齐流通股。
- [通用分页](pagination.md#确认与保存)的二进制续点可以还原，仍须核对来源、用途、方法、端点、范围、请求和规则版本。请求编码变化时即使可还原旧字节，也可能在取页前收到 `guanchao.ErrCursor`。不要改写旧续点或清空错误后直接追加。只对未改变的请求、范围、快照和去重规则恢复读取。
- `news.Index.Changes` 为政策流额外绑定过滤条件。[公告增量](disclosure.md)有自己的续点。普通页游标、不同产品的增量状态以及来源快照不能互换。账号权限、授权范围或环境会影响返回时，用 `Pagination.Version` 区分，不放入密钥或令牌。
- 缓存由消费应用保管。按 SDK 和业务格式版本、来源产品、获权范围、完整身份、复权及单位口径、版本和截止时刻隔离。先用可核实的范围在新空间重建，再按业务键与版本幂等合并。权限已失效时停止使用受限缓存。回退用原应用、依赖图及相应快照，见[回退步骤](migration.md#独立消费和回退)。

## 如何核实这份差异

本次对照 [dfd5c422ea10 至 69dcbcbc62b9 的源码差异](https://github.com/SisyphusSQ/guanchao-go/compare/dfd5c422ea107e9d2acf6647f2a8064a515311cf...69dcbcbc62b95c80be73a373e9acfbcf6a997e61)，仅 `admission`、`moneytree`、`tickflow` 三个 SDK 包有改动。模块清点中 Git、归档及 Go 模块 ZIP 的 1,298 个文件一致。以下工具统计保留上期导出范围，本次未重新导出。

2026-12-31 在本机使用 Go 1.27.5、Darwin/arm64、`CGO_ENABLED=0` 和 `GOWORK=off`，按照[公开 API 比较步骤](release.md#保存和比较公开-api)导出 `dfd5c422ea10`。用固定版本的 `apidiff` 离线比较，沿用已与冻结基线逐包对齐的 42 个旧包，重新导出 8 个涉及变更的包。使用已核提交和摘要的模块缓存，用 `go list -deps -export` 的编译数据核对包级名称、接收者和值与指针方法集、接口、泛型约束、可比较性、常量值、字段类型及标签。与 v0.1.0 对照，保留的同名声明未见上述类型、可比较性或标签变化。共有 18 个保留字段的位置发生变化，涉及 `equity.HoldingChange.After`、`equity.HoldingChange.Before`、`equity.HoldingChange.Direction`、`equity.Notice.Cutoff`、`equity.Notice.Start`、`finance.PricingInputs.Actions`、`finance.PricingInputs.Cash`、`finance.PricingInputs.FloatScope`、`finance.PricingInputs.Report`、`finance.PricingInputs.Statements`、`finance.Repricing.Cash`、`finance.Repricing.Events`、`finance.Repricing.Result`、`finance.Repricing.Shares`、`finance.Repricing.Window`、`sector.View.Issues`、`stock.Bar.Inputs`、`stock/adjust.ExDate.Rights`。请检查字段名映射，勿依赖位置和反射序号。`stock.DailySource` 和 `stock.BarSource` 各增加一个非公开的采集时刻字段。两者原先均无公开字段，这两个内部变化不计入新增公开字段。

- 删除共 71 项，含 30 个类型、17 个常量、15 个变量、4 个函数、原有接收者上的 4 个方法和 1 个字段。随类型删除的 `signal.LimitPool.Advancement` 和 `research.NaturalQuery` 的 `String`、`GoString`、`MarshalJSON` 已含在类型删除内。
- 共有包新增 428 项直接声明和原类型字段，含 `dfd5c422ea10` 的 425 项及本轮从源码核对的 3 项。上一版工具报告新增 457 行，去重为 454 项，其中还包括 23 个嵌入字段选择器及通用方法实例。`flow` 通用接收者及两种实例的 `RegisterFor` 在工具里分列 3 行。`stock.EventSource` 的 `RegisterFor` 按通用接收者及三种实例列出 4 行，索引只计一个方法。`Page[T].Diagnose` 出现 4 次，计为一个方法。
- [逐包索引](api-changes-index.md)还列出新增类型的直接方法和新包声明。共有包新增类型另有 60 个方法。新包有 743 项包级声明和 118 个直接方法。索引共 1,349 项，未重复计入嵌入选择器、通用方法实例或新类型内部字段。

### 独立消费工程的观察结果

以下迁移和回退实测对应 **v0.1.0 与 `c1d44ae5158d`**。后续只核对至 `dfd5c422ea10` 的导出和行为变化，以及至 `69dcbcbc62b9` 的源码增量，未对这两个快照重跑下列消费者。新增两项来源名限制依据内置准入登记和注册规则，不计入下表的注册实测。

从 Go 模块缓存读取两个已按来源提交和摘要核对的版本，无工作区、无本地替换。依赖准备后断网执行。每一阶段均核对所选版本、`go mod verify`、依赖图和 `go version -m`。每个阶段分别运行[通用消费者](../examples/consumer/main.go)、[分页](../examples/pagination/main.go)和迁移表的六组示例。

| 场景 | 实际结果 |
| --- | --- |
| 原样升级 | 旧调用在 v0.1.0 编译。锁定 `c1d44ae5158d` 后，迁移表每组各一个已删调用及 `SourceContract`、`index.Query` 的旧位置初始化分别报错。 |
| 迁移后 | 移除旧调用，改用保留功能和具名字段。八组示例可运行。自备来源仅用 `Register` 时服务器环境拒绝分派，显式声明对应环境后可读取合成页。 |
| 来源名 | 对照两版内置目录，在空目录客户端以大写形式注册各来源名称。旧版曾允许的 24 个新增保留名均被 `c1d44ae5158d` 拒绝，历史编号 `s05` 两版均被拒绝。外部独立名称仍可注册，全程无分派。 |
| 具名初始化和嵌入 | 另用独立模块对照 v0.1.0、[较早的开发快照 bfa9c6e5c28f](https://github.com/SisyphusSQ/guanchao-go/commit/bfa9c6e5c28fc4bf6f23263170752667bbcf8aa9) 和 `c1d44ae5158d`。前两版能编译的两处财务结构位置初始化和一处嵌入选择器，在 `c1d44ae5158d` 均编译失败。改用字段名及明确接收者后可运行。 |
| 当日股本缓存 | 合成输入只给当日两项股数，复算总市值时将流通市值列为缺口。两份旧程序严格读取新输入和新结果都拒绝 `Totals`，普通读取再编码均丢失该字段。 |
| 结果与时间 | 带失败范围的 `model.Result[model.Conversion]` 跨版往返，保留 `0.00`、采集时刻、`ErrPartial` 和 `ErrUnauthorized`，未把底层错误原文写入 JSON。另验日期级同日不确定、已公开但来源尚不可用、来源已可用但本人尚未取得三种情况。 |
| 续点 | 对固定两页合成快照，第一页提交后取消。条件不变时跨版恢复第二页，重叠项去重后共 3 条。以 `index.Query` 作为自备端点请求时，两版 JSON 不同，双向跨版恢复都在分派前报 `ErrCursor`。只变规则版本也会被拒。 |
| 增量新闻 | 用非政策快讯的旧续点读取带迟报和撤回的后续档案。升级和回退各交付一条迟报、一条撤回，无重复，改变频道后拒绝续取。 |
| 估值档案 | 旧档案在新旧两版均可查 PETTM。新版单独查询 PE 与 PETTM 保留两个不同的值，旧版 `index.Read` 读取带 PE 键的新档案报 `model.ErrParse`。 |
| 回退 | 旧严格 JSON 解码器拒绝含新键的 `SourceContract` 和 `index.Query`。恢复旧代码、模块文件和版本对应的缓存后，旧版二进制、模块文件、依赖图、两份通用续点、新闻续点、缓存样本和示例输出逐字节一致。 |

另用同一份批量调用源码，在无替换模块中按顺序提交 A、B、C 三项。注入受控传输让 B 返回 403，模拟恢复权限后只处理尚未成功的项。全程不访问数据源。

| 所选 SDK | 首次在线派发 | 恢复时派发 | 观察结果 |
| --- | --- | --- | --- |
| v0.1.0 和 `21c216873f0c` | A、B、C | B | B 被拒后仍读取 C。回退至旧版后恢复原行为，旧二进制和模块文件逐字节一致。 |
| `c1d44ae5158d` | A、B | B、C | A 已确认，B 保留 403，C 匹配 `ErrBatchStopped`，无 HTTP 错误对象。恢复时不重读 A。 |

用 `MethodCustom` 对照时，三版均继续分派 C。另在收到 401、403、429 后取消任务，三版均报告取消，`c1d44ae5158d` 同时保留对应限制，429 还保留正等待时间。未用本次取消样本验证超时。

另用相同的合成输入核对跨场所快照。按沪、深、北顺序各查一只，沪市成功，深市拒权。限制解除后按失败名单重新查询。

| 快照与方式 | 初次请求 | 应有 / 报价 / 失败 | 恢复时请求 |
| --- | --- | --- | --- |
| `69f9ff0b6df6` 在线、两版自备 | 沪、深、北 | 3 / 2 / 1 | 深 |
| `c1d44ae5158d` 在线 | 沪、深 | 3 / 1 / 2 | 深、北 |

两版都保留沪市报价。`c1d44ae5158d` 在线快照中的北市项匹配停止标记和拒权分类，不携带深市原始错误。这里的“在线”指 `MethodOnline` 调用合同，所有请求都由本地提供者处理。

另用 `c020306e1b07` 和 `c1d44ae5158d` 运行同一套本地合成传输，客户端环境为本人服务器定时使用。两版差异如下。

| 用例 | `c020306e1b07` | `c1d44ae5158d` |
| --- | --- | --- |
| `ReportedBreadth` 四种旧写法 | 位置初始化、直接比较、用作映射键和传给要求可比较类型的泛型均能编译 | 四种写法均编译失败。改用具名字段、表内位置及逐行比较后运行成功。 |
| 7 行摘要和 24 行表格 | 返回摘要 | 拒绝超量响应。另用空摘要和三个有效区间时，旧版未覆盖，新版保留三个区间，包括一行零家数。 |
| 空目录注册 `NBS-NSDP` | 允许 | 拒绝。独立来源名在两版都可注册。 |
| 盘后结算列为字符串 `"NULL"` | 报解析错误 | 保留为缺失。两版都拒绝该列的 JSON `null` 和一般交易时段的字符串 `"NULL"`。 |

另对 `c1d44ae5158d` 注入两份自编国家统计局主表，每份只访问一次本地传输。四项各两期，M2 前期空白时保留七项，其中 M1 前期为零。金融部门表头错列时两项货币各报一处错误，GDP、CPI 的四个观察值仍在。未声明用途和请求货币同比的两种调用都在传输前失败。

另将五套历史示例源码原样放入独立工程，依赖固定在 `c1d44ae5158d`。只用 `go list -e -test -export` 检查编译结果，没有批量运行这些旧示例。检查每个包的 `Error`、`DepsErrors` 与 `Export`，不依赖命令退出码。

| 示例源码 | 主程序编译 | 测试变体编译 | 结果 |
| --- | ---: | ---: | --- |
| v0.1.0 | 69/74 | 7/7 | `continuous`、`cyq`、`forecasts`、`optionpricing`、`price-limits` 直接使用已删除的声明。[旧代码迁移说明](migration.md)列出原始调用和替代路径。 |
| `bfa9c6e5c28f` | 163/163 | 14/14 | 这些示例均可编译。依赖位置初始化、嵌入选择器或严格 JSON 解析的其他程序仍需分别核对。 |
| `21c216873f0c` | 166/166 | 14/14 | 示例源码均可编译。调用方仍需检查在线批次停止条件和恢复行为。 |
| `69f9ff0b6df6` | 166/166 | 15/15 | 编译不检验来源名冲突或限制解除后的恢复范围。 |
| `c020306e1b07` | 168/168 | 15/15 | 这些示例可编译。前述四种市场广度旧写法需要迁移。 |

这些记录的运行范围是 Darwin/arm64、表列提交和合成输入。这些测试未验证真实账户、数据许可、跨平台持久格式或所有来源的游标。后续若导出项、行为或模块图有变化，须更新差异说明，按候选范围核对迁移和回退。未解释项继续阻塞候选。

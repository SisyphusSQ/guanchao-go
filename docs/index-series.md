# 查询指数目录、日线和估值

`index.Read(source, reader)` 读取**调用方有权使用、已映射为下述结构的 JSON 文件**，不连接指数商。一个来源对应一个 `Directory`，查询不会切换来源或合并另一份文件。具体授权范围见[中证](sources/access.md#s20)与[国证](sources/access.md#s21)的准入记录。

在仓库根目录运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/index`。[合成示例](../examples/index/main.go)包含完整的 JSON、代码定位及跨日查询。示例中 6 月 9 日有原始日线，6 月 10 日只有估值快照。输出分别定位缺日、快照不覆盖和缺 PB。

使用匿名在线来源核对当前行情标识，或需要按历史别名、发布方和基日定位时，先读[指数名录](index-directory.md)。按场所标识直查历史点位或核对原报 PE，见[指数行情和估值](index-history.md)。

## 先定位再选择序列

1. 将独立核对的资料按 `[]index.Series` 编码。传给 `Read` 的来源名是自有公开标识，不填 URL、账号或路径。每个完整身份只允许一个目录项。另一个文件或来源使用独立实例。
2. `d.Lookup(ctx, index.Query{Market: "CN", Compiler: compiler, Code: code, Day: day, AsOf: cutoff})` 返回有效区间覆盖业务日且在截止时刻已知的候选。编制方、发布方、名称、代码、类型、币种和方法版本均可作为精确条件。无匹配说明文件不覆盖，不能推出该指数不存在。
3. `d.Resolve` 需要代码、名称或 `Alias` 且要求候选唯一。多解返回 `model.ErrAmbiguousCode`。可直接用已核实的场所行情标识反查，要求 `model.AssetIndex`，同码股票会被拒绝。代码不转整数、不补位、不改大小写。别名必须来自文件，程序不按交易所推断编制方。
4. 持返回的完整 `Info.Key` 调用 `d.Daily` 或 `d.Valuations`。请求的 `Days` 为已核实、严格升序的应有交易日集合。也可用 `index.FromCalendar(ctx, key, cal, dates, cutoff)` 从[交易日历](calendar.md)生成。调用方须确认场所日历适用于该指数。缺日或未公开的安排会阻断生成，全部休市时跳过查询。
5. 估值另给唯一 `index.Basis`。例如只关注滚动市盈率时传 `Fields: []index.Indicator{index.PETTM}`。未指定时检查三项。只改变缺列检查范围，返回行仍是原始披露。只提供静态 PE 的资料不能填入 `PETTM`。原报 PE 另用 `Fields: []index.Indicator{index.PE}`，不改变原默认三项。

### 统一客户端

三个端点可分别注册到同一 Client。市场以指数身份为准，不把别名中的场所当作整个指数的场所。注册时选择 `model.AssetIndex`，调用方用 `guanchao.Selection{Source: source, Method: model.MethodFile}` 查询。缺少整个能力时对应注册返回 `model.ErrUnsupported`。

| 注册 | 端点 | 请求 | 返回记录 |
| --- | --- | --- | --- |
| `d.RegisterDirectory(c)` | `index.DirectoryEndpoint()` · index.directory | `index.Query` | `index.Info` |
| `d.RegisterDaily(c)` | `index.DailyEndpoint()` · index.daily | `index.Request` | `index.Daily` |
| `d.RegisterValuations(c)` | `index.ValuationEndpoint()` · index.valuation | `index.ValuationRequest` | `index.Valuation` |

[自编示例](../examples/index/main.go)分别用 `RegisterDirectoryFor(c, env)`、`RegisterDailyFor(c, env)` 和 `RegisterValuationsFor(c, env)`，对应目录、日线和估值。示例同时声明 `Server`、`Scheduled` 和 `Offline`，在客户端通过 `WithEnvironment` 请求这些用途。实际资料必须逐项确认允许的环境与覆盖市场。只有目录权限时不开放序列，只有日线权限时不能顺带读取估值。

未带 `For` 的方法保留 `v0.1.0` 的本机用途。回退后撤下依赖新入口的服务器查询。不同资料的环境许可不同时应先拆分输入，再分别注册。以上声明不授予发行人或数据商权益。

## 文件与字段

同一 JSON 对象内不得重复字段，大小写折叠或转义后同名也会拒绝。可用 `errors.Is(err, index.ErrDuplicateMember)` 识别。不同交易日、不同记录可使用相同列名。

JSON 数字使用带引号的普通十进制字符串，以保留小数尾零。原始值见[数值契约](values.md)。日期用 YYYY-MM-DD 闭区间。原始文件须按真实语义映射，SDK 不读取指数商私有版式。

| 字段 | 约定 |
| --- | --- |
| Info.Key | `Market`、`Compiler`、`Code`、`Version`、`Kind`、`Currency` 六项共同构成身份。Version 是编制方法版。Kind 分价格 `price`、全收益 `total_return` 和净收益 `net_return`。Currency 是指数计价币种。 |
| Info | `Name` 为原名，`Scope` 说明发布范围，`Effective` 表示该身份和说明适用的业务日区间。可选 `Aliases` 为规范标识字符串数组，例如 `["CN:XSHG:index:009987"]`。 |
| Evidence | 目录及每一行都提供来源文件版本 `Version`、该版公开时间 `Published`、带偏移的采集时刻 `Collected`。公开时间可精确到秒或仅有当地日期与时区。行级出处另见 `Record.Meta`。 |
| Window | 日线和每种估值口径分别声明可证的 `Dates`。仅截面时填 `Snapshot: true`，起止日须相同。文件覆盖范围是资料边界，实际行仍要逐日核对。 |
| Daily | `Statistics` 写明成交统计对象及计算范围，不混入全市场、基金或衍生品量额。`Rows` 中每行以 `Day` 关联业务日。 |
| Open、High、Low、Close | 正的原始指数点位，检查高低区间。不按货币或股票复权价处理。 |
| Volume、Amount | `model.Value`，成交量单位为股或手。金额保留来源币种及元、百分之一货币主单位、万货币主单位等支持单位。不假定每手股数、执行换汇或跨指数相加。未支持单位不得直接贴上相近标签。 |
| Valuations | 每个 `Basis` 单独一组 `Rows`。`Method` 标明估值方法及版本，`Capital` 标明总股本、流通股本或其他来源口径。未知时用 `index.UnknownCapital`，仅作单日核对。 |
| PE、PETTM、PB、DividendYield | 静态或未注明期间的市盈率、滚动市盈率和市净率按倍数原文读取。股息率保留来源的比率、百分数或基点。缺字段省略或写 null，真实零写 `"0"`。 |

## 时点和缺口

`AsOf` 是信息截止时刻。用[披露时间规则](time.md)在同一身份、业务日和估值口径下选择最新可知记录。采集时间不代替发布时间。仅知日期、当天无法判断先后时返回 `model.ErrTimeUncertain`，同一确切时刻有冲突时返回 `model.ErrVersionConflict`。每个版本提供完整的一行，不从旧版补列。

同一来源、指数身份、统计或估值口径和业务日内，若文件版本、公开时间和所有业务字段完全相同，仅 `Collected` 不同，视为同一版的重复采集。按绝对时间保留最早一次，行内 `Evidence.Collected` 和 `Record.Meta.Collected` 取同一值。若最早时刻有不同偏移或小数位写法，则取时间原文中字典序最小的一种，调换输入顺序不影响结果。单位、原值小数位、缺失状态或版本有差异的行仍分别参与选版。重复采集不会提高披露时间精度。

境内（`CN`）已实现的日线和估值不能早于业务日开始就已公开或采集。按 `Asia/Shanghai` 取业务日边界，只有日期的披露按原发布地时区判断其公开窗口。此处只核日期，不推定收盘时刻。目录允许提前公告。其他市场没有套用上海时区，须按相应市场规则核实业务日期。

先检查 `err` 和 `Completeness`，部分成功仍可读取 `Records`。`Failures` 的 `Coverage.Dates` 定位受影响的交易日，`Object` 区分字段，例如 `index.daily.amount` 和 `index.valuation.pb`。批次覆盖是本次请求首尾边界，不代表用户跳过的日期也有记录。

| 可用 errors.Is 判断 | 解释 |
| --- | --- |
| `index.ErrSnapshotOnly` | 请求了单日快照之外的日期 |
| `index.ErrMissingDay` | 在声明区间内缺少某个应有日 |
| `index.ErrNotPublished` | 该日记录在截止时刻还不可知 |
| `index.ErrMissingField` | 该日有记录但缺目标字段，保留其他值 |
| `model.ErrNotCovered` | 无此身份、口径或范围，或有上述覆盖缺口。不要将无值按零参与计算 |

## 验收证据与未核范围

**自编回放**。运行 `CGO_ENABLED=0 GOWORK=off go test ./index`。[测试](../index/index_test.go)覆盖非数字代码、同码股票、不同编制方、方法版本、类型和币种，以及真实零和缺列的区分、量额源单位、日历缺口、快照、修订与客户端。

### 官方日线样本

2026-12-29 在本地核对中国投资信息有限公司（CIIS）“历史数据 → 样本数据 → 新格式 → 中国指数”下的 `20221206_Sample_CSI_Day.xlsx`、`20221206_Sample_CSI_Minute.xlsx` 和 `20221206_Sample_CSI_Snapshot.xlsx`。独立消费模块读取样本单元格，自行映射为 JSON，经 `index.Read` 和统一客户端回查。这里只核对 2022-12-06 的截面，未推断文件的历史首发时刻。

- 依据[上证 50 公告](https://www.sse.com.cn/market/sseindex/diclosure/c/c_20150911_3984876.shtml)及下文的沪深 300 代码说明，分别将日线表第 16、144 行的数字标识对应到价格指数 000016、000300，第 611 行的 H00300 原样保留为全收益指数。三行的开、高、低、收、量、额逐列与原值一致。沪深 300 的两个场所别名都定位到同一价格指数，同码股票被拒绝。指定错误的收益类型或查询前一日均未取到记录。
- CIIS《Historical Data Product Manual》封面版本 3.0.10 第 6.5.2 节列出日线和分钟线字段顺序，未单独标明金额单位。按第 6.5.1 节的股票指数快照，用股和人民币万元核对样本。上证 50 前 10 条分钟记录的累计量额与 09:38:57 快照一致。全天 241 条的成交量、成交额合计与日线相符，金额核到元，最高和最低点位核到小数点后四位。早盘快照只用于这一次交叉核对。
- 另以《每日经济新闻》当日 15:30 发布的《每经操盘必知（下午版）》核对沪深 300 收盘点位和成交额。将万元除以 10,000 转为亿元后，按报道精度比较，结果一致。
- 依据[深证成份指数编制方案第一节](https://docs.static.szse.cn/www/disclosure/notice/general/W020180328433387547610.pdf#page=1)确认 399001 的价格指数身份。上述报道只用于核对该指数的收盘点位，未确认成交统计的样本范围，开、高、低和量额共五项仍缺失。将披露精度限定为日期后，已知目录、截止前一日查询当日日线返回 `index.ErrNotPublished`，披露日内返回 `model.ErrTimeUncertain`。

### 创业板 50 单日复核

第二个来源采用[中财网收盘页](https://quote.cfi.cn/quote_399673.html)的个人查阅结果，遵循页面提示和[免责条款](https://www.cfi.cn/pic/items1.htm)自行核对。页面随交易日更新。下列结果限于 2026-12-29 当次观察，未对接行情接口。

1. 用[编制方案](https://www.cnindex.com.cn/docs/gz_399673.pdf#page=1)和[指数单张](https://www.cnindex.com.cn/html2pdf/preview/jj_399673.pdf#page=2)区分价格指数 399673 与全收益指数 CN2673。将当日记录作为一个独立快照，保留人民币、点、手、万元等原始口径。`Statistics` 仅指中财网该指数展示的量额。[国证历史行情](https://www.cnindex.com.cn/module/index-detail.html?act_menu=1&indexCode=399673)注明该站汇总样本数据，未取得其同日原始值，不能据此把中财网展示值标为国证原报或全板统计。
2. 页面行情时间为北京时间 15:00:03，页面注明延时。仅将实际核对时刻 `2026-12-29T15:44:18.173484Z` 作为这份本地观察记录的可知时间和采集时刻。上游首发时刻未知。将截止时间移至观察前或查询前一交易日均无记录。
3. 在独立 Go 工程中使用 `56ac89b`，Go 1.23.0、`CGO_ENABLED=0`，禁网运行。手工核对单条事实，经内存映射、`index.Read`、`Resolve`、`RegisterDaily` 与 `guanchao.Query` 返回一条完整日线，无失败项。开高低收、量、额及原显示精度 6 项相符。以前收复算涨跌和涨幅均相符。万元转元保持原数值关系，未提供每手规格时拒绝转换为股。
4. 另以[雪球](https://xueqiu.com/S/SZ399673)与[同花顺](https://q.10jqka.com.cn/zs/detail/code/399673/)当日显示作人工旁证。四价相符，量额换成万手和亿元后按两位小数相符。只比较显示精度，不能推出三个页面的上游相互独立、日内分段完全相同或原始量额精确到股与元。

### 公开单项事实

2026-12-29 人工录入下列公开说明中的单项事实，逐组读取自备 JSON 后核对返回值及缺口。各组用隔离的核对标识，未将不明历史编制版本串成序列。

- [中证的沪深 300 说明](https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/indices/detail/files/zh_CN/000300factsheet.pdf#page=2)列出的全收益代码 H00300 与[国证 1000 编制方案](https://www.cnindex.com.cn/docs/gz_399311.pdf#page=1)的 399311 分别核对。按[上交所沪深 300 编制说明](https://www.sse.com.cn/market/sseindex/diclosure/c/c_20150911_3984891.shtml)核对 000300 与 399300 两个场所别名。[深证成指代码说明](https://www.cnindex.com.cn/html2pdf/preview/jj_399001.pdf#page=1)用于定位另一条价格指数。
- [上交所 2008-10-24 联合发布说明](https://www.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20150912_3988252.shtml)给出前一交易日沪深 300 和深证成指滚动市盈率。两条均只核对最近四个季度口径及单项数值。公告未给出完整股本和汇总方法，不能证明可直接横向比较。两条都报告 PB 和股息率未覆盖。
- [证监会 2012-12-20 答复第七问](https://www.csrc.gov.cn/csrc/c100028/c1002371/content.shtml)用于核对 2012-11-30 沪深 300 的市净率和股息率。股息率按百分数保留，除以 100 核对比率。文中用上一年度利润解释市盈率，未填入 `PETTM`。两份估值披露都以 `index.UnknownCapital` 单日核对，只请求有据字段时完整返回。改变估值方法、请求快照前一日或把截止时间设在仅知披露日期的当日，均未取到记录。
- [上海监管局 2011 年 9 月月报](https://www.csrc.gov.cn/shanghai/c103850/c1070790/content.shtml)的沪深 300 现货月末点位结合[上交所休市安排](https://www.sse.com.cn/aboutus/mediacenter/hotandd/c/c_20150912_3988440.shtml)核对 9 月末交易日。[上海市政府刊载的 2024-10-09 报道](https://www.shanghai.gov.cn/nw4411/20241009/45ca9a1e903b48e682a5c8b845e52ae9.html)核对前一交易日深证成指收盘点位。两项均只录入收盘，返回其余五项缺口。期指和两市总成交统计都未转用为指数成分量额。

**补查公开资料**。2026-12-29 另以公开页面核实下列字段的含义和适用范围，此处三项仅作释义核对。

- [外交部驻港公署刊载的新华社报道](https://hk.ocmfa.gov.cn/zt/gjfz/201601/t20160107_8123684.htm)说明 2016 年 1 月 7 日沪深 300 开盘点位也是全天最高，并给出深证成指收盘点位。文中成交额按沪深两市分别统计，无法据此核实两条指数各自样本的成交量额。
- [沪深 300 单张第 1 页](https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/indices/detail/files/zh_CN/000300factsheet.pdf#page=1)的 2026 年 11 月 30 日截面列有滚动市盈率、市净率和股息率，脚注指明使用个股的计算用股本。只核对此版标注，不将该口径改称总股本或套用到 2008 年的历史数据。
- [深证成指单张第 2 页](https://www.cnindex.com.cn/html2pdf/preview/jj_399001.pdf#page=2)的 2026 年 11 月版列出 PE、PB 和 ROE，未注明 PE 是否按最近四个季度计算，未给出估值股本范围和股息率。不能把 PE 直接归入 `PETTM`，也不能把价格指数权重或[行业平均市盈率算法](https://www.cnindex.com.cn/files/syljssm.pdf#page=1)当作该指数的估值依据。单张链接可能随期次更新。

**适用范围**。官方样本和个人查阅结果只用于本地核对。仓库不附原件或行情数据行。创业板 50 的核对不能填补深证成指缺项。深证成指尚未核实完整四价和样本成交量额，补核时需有权使用的原件及相应统计范围说明。[国证服务说明](https://www.cnindex.com.cn/zh_services/data_licensing/index.html?act_menu=4&act_service=3)区分指数产品、行情发布与数据服务。两家内置来源的在线准入仍待核，不能由样本推断历史覆盖、批量获取或再分发权。

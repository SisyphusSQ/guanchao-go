# 期货快照、日表、结算与会员排名

`derivative.ReadFutures` 读取用户有权处理的自备表格。先用[合约目录](contracts.md)确定交易所、品种、合约月和交易日有效规则，再按信息截止时刻查询当时已知的表格版本。用户提供来源和文件，不需要联网或账号。

**从 v0.1.0 迁移**　开发版移除了 `Futures.Continuous`、`RegisterContinuous`、`FutureContinuousEndpoint` 和专用的主力选择、换月、价差调整与回放类型。查询原始价格时指定具体合约和完整月份，按场次读快照或按交易日读日表。SDK 不再自动选月或拼接。重现旧算法可[固定 v0.1.0](release.md#安装正式版本)并查阅[历史说明](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/continuous.md)。

**覆盖边界**　下述五个场所支持各自的自备日表列名，会员榜使用统一的自备长表。没有内置原厂文件下载或交易所账号，不能直接交入含多行表头、多个品种分区或合并单元格的网页导出。公开报道的单项事实只用于核对映射，不能证明持有交易所完整历史资料、日结算或完整会员榜。内置来源状态见[准入表](sources/admission.md)。

## 从两张 CSV 开始

在模块根目录执行 `CGO_ENABLED=0 go run ./examples/futures`。[示例](../examples/futures/main.go)使用自建合约、合成快照和两张合成表。`demo2409` 在 2024-06-17 下午场买一 102、卖一 104，可用时差 2 秒，查询时年龄 3 秒。同一交易日日表原码为 `2409`，收盘 105、结算 103 元/吨，成交额 25.75 万元精确换算为 257500 元。成交榜两名会员共 150 手，持买榜一名。缺持卖榜时只在 `future.members.short` 报缺，不影响另外两榜。

```go
book, err := derivative.ReadFutures(ctx, "my-futures", catalog, prices, ranks)
if err != nil {
    return err
}
bars, err := book.Daily(ctx, derivative.DailyQuery{
    FutureDay: day, AsOf: asOf, Code: "demo2409",
})
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, item := range bars.Failures {
    var where *derivative.FutureError
    if errors.As(item.Err, &where) {
        fmt.Println(where.Venue, where.Product, where.Date, where.Row, where.Column, item.Object)
    }
}
for _, item := range bars.Records {
    bar := item.Value
    fmt.Println(bar.Spec.ID.Code, bar.Spec.Month, bar.Spec.Rule.PriceUnit, bar.Close, bar.Settlement)
}
```

也可通过 `book.RegisterDaily(client)` 与 `book.RegisterMembers(client)` 分别注册已装入相应资料的场所。用 `Selection{Source: "my-futures", Method: model.MethodFile}` 选择同一来源，端点为 `derivative.FutureDailyEndpoint()` 和 `derivative.FutureMembersEndpoint()`。跨市场使用 `guanchao.QueryBatch` 时，一项一个场所、品种及交易日。完整结果在 `Result`，未确认的部分页在 `Pending`，见[分页约定](pagination.md)。

`RegisterDaily`、`RegisterSnapshots` 和 `RegisterMembers` 默认仅限 `Local`。[期货示例](../examples/futures/main.go)用 `RegisterDailyFor(client, env)` 登记日表，用 `RegisterSnapshotsFor(client, env)` 单独登记已有快照，会员文件只在本机独立载入。日表沿用 `model.MethodFile`，快照使用 `model.MethodCustom`。仅登记日表不开放快照或会员排名。

两项声明分别覆盖已提供相应资料的场所，使用前须逐项[确认用途](contracts.md#自备目录和交易时段的使用环境)，权限不同时拆分来源。缺少环境用途时返回 `model.ErrUnsupported`。场所已登记也可能缺少某月合约、某张日表或当时可见的快照，仍须核对返回的具体范围与错误。

### 指明文件范围、版本和统计口径

- `FutureFile` 包含一张带表头的 `Reader` 和 `table.Options`。可指定 CSV 编码、XLS 或 XLSX 工作表、ZIP 成员及资源限制。`Columns` 由映射确定，调用方留空。上下文在各次读取间生效，阻塞的底层流须自行设截止时间并在调用后关闭。[通用文件规则](files.md)说明字节、行列上限和错误坐标。
- `FutureReport.FutureDay` 的 `Venue`、`Product`、`Date` 分别为场所、品种和来源的**交易日**。同一文件只放这一个范围。跨午夜的夜盘按交易所场次所属交易日统计，不用自然日、文件名或导出日期代替。日表的 `Ranking` 为空，会员表另给一组 `RankingScope`。
- 给出 `Reference`、`Version` 及本版的可知时点 `Published`。只摘录部分月份、字段或名次时把 `Excerpt` 设为 `true`。有值的摘录始终部分成功，即便其中有明确结算价。普通完整表中的非必披露空格仍留空。SDK 无法从格式正常的短文件推断是否截断，请按原资料核对摘录状态。
- `AsOf` 必填。精确时刻含边界，日期级披露从发布地下一日才能确认。披露窗口起点不得早于交易日上海零时。同一范围的更正需另给整版文件，按最新可知版本读取。同一时点的冲突、时间精度不足或新版损坏均不回退拼接。不同分组和不同日期互不覆盖。
- `VolumeBasis` 说明成交量与成交额的统计方式，`PositionBasis` 说明持仓及变化的统计方式。支持 `SingleSided`（单边）和 `DoubleSided`（双边），原数不变。空值表示资料未说明，有数量或金额而对应口径缺失时单列 `ErrCountingMissing`。不能沿用今天的统计口径解释历史文件，也不能拿会员榜某方向的和直接代替合约持仓。
- 使用独立的自备来源标识。装入时拒绝占用内置来源标识。无法定位文件范围或分组的输入会拒绝装入，能定位的表格读取、列、版本和业务错误随查询返回。成功建立 `Futures` 不能证明所有表格有效。

## 具体合约快照

用 `derivative.NewFutureSnapshots` 载入有权使用的自备快照，再调用 `Snapshot`。也可以通过 `RegisterSnapshots` 注册 `FutureSnapshotEndpoint()`，使用 `model.MethodCustom` 查询。报价出处为 `model.OriginRaw`。支持范围限下表五所，须提供品种场次、目录和规则。未内置在线报价，拒权后不改用其他来源。

1. `FutureTick.Key` 必须是带场所、品种、完整合约月和原码的 `Listed` 期货。`Reference` 填可安全公开的材料编号。`At` 为报价时刻，`Available` 为这个版本实际可用的时刻，均用带偏移的 `model.Instant`。不能用文件名或抓取日期冒充任一时刻。
2. `SnapshotQuery{Key, AsOf, MaxAge}` 先过滤 `Available > AsOf` 的行，再取最新 `At`，同一时刻取最后可用版本。完全重复行合并，同一报价时刻、同一可用时刻出现相互矛盾的记录则报 `model.ErrVersionConflict`。用报价原始时刻匹配实际场次和当时的交易日规则。场外、停夜盘或超出合约期限时不回退到旧报价。
3. `Last` 只表示最新成交，`Bid`、`Ask` 为买一和卖一，允许单侧缺失。价格用 `Session.Rule.PriceUnit` 解释。数量按整数手，零手与未知有别。累计成交和时点持仓各有单边或双边口径。日线的 `Close`、`Settlement`、`ReferencePrice` 分别表示收盘、正式日结算、结算参考，任何两项都不相互替代。
4. `Meta.Delay = Available − At` 是这条记录的实测可用时差，`Age = AsOf − At` 为报价年龄。两者均为 `time.Duration`。`MaxAge > 0` 且年龄超过上限时，保留带原时刻的记录，返回 `ErrStaleQuote` 和 `model.ErrPartial`。上限为零表示未指定新鲜度要求，可能读到上一场次甚至更早的报价。历史记录不承诺实时或仍可交易。

[快照测试](../derivative/future_snapshot_test.go)覆盖单侧盘口、零手、迟到修订、延迟、过期、停市边界和自定义来源拒权。跨周末夜盘按实际场次定位至对应交易日。

## 供应商连续标识与 A50

供应商连续代码单独存为 `Kind = Continuous`，保留其自身市场、场所、原码和 `Contract.Reference`，在 `Catalog.Contracts` 标作派生。缺少供应商的选月指标、时间、切换映射或调整定义时只能定位目录标识。它没有具体月份的场次或报价，不能填入 `FutureTick` 或作为具体合约查询日线。

[SGX 富时中国 A50 指数期货](https://www.sgx.com/derivatives/products/chinaA50)可在自有目录以市场 `SG`、[衍生品场所 `XSIM`](https://www.tradinghours.com/mic/s/xsim)、品种 `CN` 和资产 `future` 分开表达。`CN` 是该产品的交易代码，不能据此将其归入内地市场，月份合约还要有实际原码和完整月份。SGX 的 T 与 T+1 时段不能借用境内日历。参见 [SGX 数据政策](https://www.datadirect.sgx.com/Market-Data-Policy)与[境外报价准入记录](sources/access.md)。交易所、指数商、地区及使用方式许可尚未核准，本组快照与日表均未开放 A50，也未验证其实时性或盘口深度。

## 各所日表

将有权处理的资料整理为下表列名。列顺序可不同，列名精确匹配。价格及量额列均须存在，未披露值留空。下述名称是 SDK 自有文件格式，未校验交易所原始压缩包或导出模板。一个文件可放多个合约月，不放小计或品种合计。

| 场所 | 代码或月份 | 前结算、开高低收、当日结算 | 成交量、额、持仓、变化 |
| --- | --- | --- | --- |
| 上期所 SHFE | 交割月份 | 前结算、今开盘、最高价、最低价、收盘价、结算价 | 成交手、成交额、持仓手、持仓变化 |
| 上期能源 INE | 交割月份 | 前结算、今开盘、最高价、最低价、收盘价、结算价 | 成交手、成交额、持仓手、持仓变化 |
| 郑商所 CZCE | 合约代码 | 昨结算、今开盘、最高价、最低价、今收盘、今结算 | 成交量(手)、成交额(万元)、持仓量、增减量 |
| 中金所 CFFEX | 合约代码 | 前结算、今开盘、最高价、最低价、今收盘、今结算 | 成交量、成交金额、持仓量、持仓变化 |
| 广期所 GFEX | 合约 | 前结算价、开盘价、最高价、最低价、收盘价、结算价 | 成交量、成交额、持仓量、持仓量变化 |

1. 标识栏保存为文本，`RawCode` 保留原文。上期所与上期能源填四位 `YYMM`，用 `Product` 和月份拼成候选代码，查当日目录后复核完整年月。其他三所直接给出原代码。缩写、大小写差异和别名须有目录依据。不得凭当前年份选取有歧义的合约。
2. 可用 `DailyQuery.Code` 和 `Month` 限定合约。仅接受当日存续且具有唯一规则的 `Listed` 期货。`Spec` 返回当日规格、规则和版本。相同合约完全相同的重复行只取一条，互相矛盾的行均不作为有效行情。
3. `PriceUnit` 必须与规则一致。原价格按该单位解释，指数点与每吨、每桶报价不混用。`PreviousSettlement` 是前结算，`Close` 是收盘，`Settlement` 只放明确的当日结算。挂牌基准价、交割结算、收盘或盘中估值均不代填。上期所与上期能源的参考表须设 `ReferenceOnly`，并将结算列命名为 `结算参考价`。该值只进 `ReferencePrice`，缺日结算另报 `ErrSettlementMissing`。
4. `Volume`、`OpenInterest`、`InterestChange` 按手，数量为整数，变化可为负。`Amount` 在这五种自备格式中均为人民币万元。接入前先核实原件币种、计量单位和是否已完成结算，切勿把元或亿元填入万元列。`Amount.Convert(model.UnitCurrency, nil)` 保留原金额和元值。不能由收盘价乘以成交量推算成交额。
5. 空值、`-` 和 `--` 表示缺项，数值 0 保留。价格为可空精确十进制，量额用 `model.Value`。允许标准的三位千分组，含逗号的 CSV 格须加引号。表格格式错误可用 `errors.As` 再取 `*table.Error`。价格、代码、口径等业务错误可取 `*derivative.FutureError`。

## 会员榜

一个 `MembersQuery` 精确指定上述交易日范围及一个 `RankingScope`。`Group` 保留披露分组，例如期货公司会员或结算会员。`ByContract` 要求原合约代码和完整合约月，`ByProduct` 只按品种，`BySeries` 指明来源的 `Series`。只有合约级可用 `Spec`。品种汇总和系列汇总不拆到各月，也不把多个合约自行相加当作交易所公布的品种排名。

自有长表的列为 `类别,名次,会员代码,会员简称,数量,增减,披露数`。原表三栏并排时按各栏独立整理，不能把三个方向同一名次当作同一会员。代码或简称至少有一项，代码使用文本保留前导零。数量和增减按手。`披露数` 是该方向明确公布的名额数，可在本榜任一行声明，未知留空，不能默认 20。

- `成交`、`持买`、`持卖` 三榜分开。`Members` 按原名次排序，`Row` 保留原表行。相同数量允许不同名次。`ReportedCount` 是原披露数，`len(Members)` 是取到的行数。名次有缺口时保留原名次。
- 合计行的名次填 `明细合计`、`全组合计` 或 `合计`，会员代码和简称留空。第一种仅在明细完整时核对数量，增减全部已知时再核对增减。摘录或截断时，还需要披露人数证明确实读完该榜。第二种可能包含榜外会员，第三种未说明范围，均保留原值。只有合计行时返回该行并报告缺明细。
- 某榜缺失、数量缺失或名次不全时报告 `ErrRankingMissing`。重复名次、同榜重复会员、数量次序矛盾或不符的明细合计报 `ErrRankingConflict`，舍弃矛盾榜，其他榜仍可用。`Failures[].Object` 的 `traded`、`long`、`short` 分别定位三个方向。这里没有客户穿透数据，不能据此推测会员自营或客户的实际头寸。

## 核对记录与限制

### 场所规则和渠道

内置渠道沿用[来源审查](sources/access.md#s29)和[限制清单](../admission/restrictions.go)。[交易所管理办法第 95 条](https://www.shfe.com.cn/regulation/futureslaw/202303/t20230329_799987.html)区分信息发布与行情使用。以下只据公开说明核对字段、单位或披露范围。取得一份文件不代表已获下载、留存或再分发许可。

| 场所 | 可核对的范围 | 原生渠道状态 |
| --- | --- | --- |
| SHFE | [日表说明](https://www.shfe.com.cn/reports/tradedata/dailyandweeklydata/)区分不同报价单位、单边手数和万元。[排名公布标准](https://www.shfe.com.cn/reports/tradedata/dailyandweeklydata/dailyranking/decl/202401/t20240117_331641.html)按品种设置条件，达到条件的月份合约前 20 名与品种分组总数分别披露 | s29 日表、排名文件待核 |
| INE | [日周说明](https://www.ine.cn/reports/tradedata/dailyandweeklydata/)涉及结算前后 TAS 统计差异。[原油合约](https://www.ine.cn/products/futures/energyandchemical/sc_f/)按人民币元/桶报价。排名条件另按上述公布标准的能源中心部分核查 | s30 日表、排名文件待核 |
| CZCE | [期货交易管理办法公开版本](https://www.czce.com.cn/cn/uploadfile/2023/04/27/20230427112409129.pdf#page=12)列最近交割月和活跃月的前 20 名。不能据此填充其他月份或推断每期都有 20 条 | s31 日表、排名文件待核 |
| CFFEX | [深圳证监局的结算说明](https://www.csrc.gov.cn/shenzhen/c105614/c7521985/content.shtml)说明收盘和日结算可以不同。[历史报道](https://www.nbd.com.cn/articles/2015-01-22/892571.html)核到合约级前 20 名的局部数据，未核现行全品种披露条件 | s32 日表、排名文件待核 |
| GFEX | [交易规则公开版本第八十五条](https://www.gfex.com.cn/gfex/llbb/202402/e91439278d3a44b4aefe7ca126167e1a/files/%E5%B9%BF%E5%B7%9E%E6%9C%9F%E8%B4%A7%E4%BA%A4%E6%98%93%E6%89%80%E4%BA%A4%E6%98%93%E8%A7%84%E5%88%99%EF%BC%882022%E5%B9%B44%E6%9C%8829%E6%97%A5%E7%89%88%EF%BC%89.pdf#page=18)列出结算、持仓及排名等类别，未据此推定具体排名层次和覆盖 | s33 日表文件待核，内置排名路径未登记。仅可用自备长表表达自己的资料 |
| DCE | 分别查阅[信息管理办法](https://www.dfitc.com.cn/dfitc/resource/cms/article/383188/371917/%E5%A4%A7%E8%BF%9E%E5%95%86%E5%93%81%E4%BA%A4%E6%98%93%E6%89%80%E4%BF%A1%E6%81%AF%E7%AE%A1%E7%90%86%E5%8A%9E%E6%B3%95.pdf#page=3)和[飞创 Level-2 行情授权指引](https://www.dfitc.com.cn/dfitc/resource/cms/article/372777/372803/%E5%A4%A7%E8%BF%9E%E5%95%86%E5%93%81%E4%BA%A4%E6%98%93%E6%89%80%E8%A1%8C%E6%83%85%E6%8E%88%E6%9D%83%E7%94%B3%E8%AF%B7%E6%8C%87%E5%BC%95%EF%BC%88Level-2%E8%A1%8C%E6%83%85%EF%BC%89.pdf#page=2)。后者涉及行情经营，未找到可据此核准盘后日表和会员明细的证据 | 未登记，未验样本，不读入 DCE 表格，不注册 DCE 日表和会员能力，查询返回 `model.ErrUnsupported` |

### 独立回放

在 Darwin/arm64、Go 1.23.6、关闭 CGO 和禁止出站连接的独立消费模块中，把下列报道的少量事实分别整理成自有 CSV。通过 `ReadFutures`、`RegisterDaily`、`RegisterMembers` 及 `guanchao.Query` 核对字段、合约身份、差值与缺口。每份表都设置 `Excerpt: true`，六项均为 `model.Partial`。原表、会员数值明细和临时模块均未入库。

`Published` 取本次整理的实际时刻，合约存续和规则有效区间仅覆盖各自的测试日。这只检验指定日的身份和字段映射，不能据此判断当时确切披露时刻、实际挂牌或到期日、完整历史规格。该日全部量额和持仓没有随价格样本录入，未拿报道的品种总数填任何单一合约。

| 场所、样本交易日及原码 | 抽样依据及核对项 | 结果 |
| --- | --- | --- |
| SHFE 2023-06-19，`2311` | [上海市委金融办转载报道](https://jrj.sh.gov.cn/SC212/20230620/7e9b841b8e9a4d668d610e63ca63c8dd.html)给出氧化铝开盘和收盘。[合约单位](https://www.shfe.com.cn/products/futures/metal/nonferrousmetal/ao_f/standard_ao_f/202312/t20231205_330053.html)为元/吨 | 映射到 `AO2311`，保留开收两价。无日结算 |
| INE 2018-03-26，`1809` | [首日公开报道](https://finance.sina.com.cn/money/future/2018-03-26/doc-ifysqfnh0380574.shtml)区分开盘、收盘和当日结算。[另一次交割报道](https://jrj.wuhan.gov.cn/ztzl_57/xyrd/dcczbsc/202001/t20200117_888678.shtml)核对合约和首日开盘，未采用其交割结算价 | 映射到 `SC1809`，报道中当日结算减收盘为 3.9 元/桶 |
| CZCE 2023-09-15，`PX2405` | [郑商所通知汇编](https://www.czce.com.cn/cn/rootfiles/2023/10/18/1697226838884489-1697226838904727.pdf#page=60)核对对二甲苯挂牌合约。开盘依据为《期货日报》韩乐《“首秀”活跃！有上市公司当日宣布套保，新品种为何受“追捧”？》（证券时报网转载，2023-09-16 08:01） | 保留元/吨开盘。未取午盘或接近值作收盘，挂牌基准价未填前结算，缺日结算 |
| CFFEX 2022-07-22，`IM2208` | [中国基金报](https://www.chnfund.com/article/AR2022072415193554352654)列中证 1000 股指期货的开盘及收盘。[合约说明](https://jrj.wuhan.gov.cn/ztzl_57/xyrd/dcczbsc/202207/t20220720_2009481.shtml)区分指数点和每点乘数 | 保留开收点位及小数精度，无日结算 |
| GFEX 2023-07-21，`LC2401` | [中国期货业协会转载报道](https://www.cfachina.org/inv/index/mtkqs2/202307/t20230726_48054.html)核对收盘，[兴证期货同期研究首段](https://www.xzfutures.com/files/document/20230724/6382580841281248235747982.pdf#page=1)核对日结算，[广期所品种资料](https://www.gfex.com.cn/gfex/tslpzzl/202307/db1ea6ce118342ba886e5ef5b667ebe1/files/e57713398e094ca8af27b7ba49f82259.pdf#page=19)核对元/吨与吨/手 | 日结算减收盘为 5600 元/吨，未从涨跌幅反推价格 |
| CFFEX 2015-01-21，`IF1502` | [每日经济新闻对前 20 名的报道](https://www.nbd.com.cn/articles/2015-01-22/892571.html)核对一条持买的名次、数量和增减，另核两榜的合计和增减 | 保留持买第 16 名与披露数 20，持卖只保留合计，成交榜缺失。两榜合计之差与报道一致，不能据此推导客户或其他会员持仓 |

**未验范围**　上述两组日结算为报道中的独立字段，均未核交易所原生日结算文件。其他三所的摘录无日结算，各自匹配 `ErrSettlementMissing`。会员榜只有中金所上述局部抽样，五所均未验完整原榜、原始文件版式、全部月份或全品种。合成样本另核五种日表映射、表头漂移、结算参考价、前结算、单位换算、双边口径、规则更替、缺数和跨市场失败隔离。排名顺序、合计精确核算及品种与系列分组也用合成样本验证。见[日表测试](../derivative/future_daily_test.go)和[会员测试](../derivative/future_members_test.go)。

开发期按[本地验证](local-verification.md)在 Darwin/arm64 通过 Go 1.23.6 和 1.27.2 的 `pure`，Go 1.27.2 的 `race`。Linux/amd64 仅交叉编译。随后修正了无披露人数的榜首摘录误核整榜合计的问题，该改动通过 Go 1.23.6 的 `TestFutureMembers` 系列和 1.27.2 的 `./derivative` 竞态检测。

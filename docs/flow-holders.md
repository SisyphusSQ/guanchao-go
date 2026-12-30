# 按披露时间还原股东户数与持仓

```sh
go run ./examples/holders
go run ./examples/holders -server
```

[合成示例](../examples/holders/main.go)在同一个半年报上重放三次。8 月 19 日尚无本期持仓，21 日可见原版，比上季少 10 股，24 日看到更正版，比上季少 20 股。两次变化都以一季度末为基准。更正只涉及持仓，户数仍沿用原披露。股本 2 万股，户数从 100 户增至 125 户，环比增长 25%，期末户均 160 股。

## 输入和查询

1. 先按[证券目录](../security)确认统计期内沪、深、北股票的完整身份。`HolderRequest.Date` 是自然季末，包括半年末和年末。当前只做相邻自然季度比较，不把盘中、月末、临时问答或其他调查日对齐到季末。
2. 每个统计期和每张表按 `HolderScope` 分开提供 `HolderEdition`。`Version` 是该表的版本编号，`Replaces` 指向被替换版本。`Reference` 保存资料编号，`Published` 记录本版实际公开日期及时区，或可核实的确切时刻。使用者应保留编号与原文、口径的对应依据。代码、股类、口径及版本编号不放凭据。日期以实际公开为准，不用统计日、报告签署日或采集日代替。
3. 更正只填写受影响的表。每版须独立描述该次口径及样本，不自动沿用旧字段。若更正只披露若干行，按节选处理，不能声明完整。初版未收录但有明确的替代关系时仍填 `Replaces`，不能把当前下载到的更正版标成首次公开。
4. 用 `flow.NewHolderSource(name, pageSize, editions...)` 注册获权自有资料。每页按版本计。调用 `source.Register(client)` 后选 `model.MethodCustom`，用 `flow.HolderQuery{HolderRequest: request, AsOf: cutoff}` 指定信息截止时点。外部实现可注册 `HolderCountsEndpoint()` 和 `HolderPositionsEndpoint()`。端点返回**全部原始版本**，历史分析须使用下表的查询函数。对外部来源应设上下文截止时刻与 `guanchao.WithPageLimit`。

| 查询函数 | `Table` | 样本 |
| --- | --- | --- |
| `flow.QueryHolderCounts` | `HolderCounts` | 原表明确的股东总户数，单位为户。不能用名单行数代替 |
| `flow.QueryHolderPositions` | `MajorHolders` | 主要股东或无限售条件股东原榜，可含不同性质的股东 |
| `flow.QueryHolderPositions` | `InstitutionHoldings` | 独立的机构或产品持仓披露。仅抽查基金季报中的某只股票时，不能扩展为全部机构 |

### 按用途注册自备资料

`source.Register(client)` 保留本机行为，注册资料中实际存在的户数和持仓端点。已有调用无需修改。只需其中一项或在其他环境运行时，改用相应的独立注册方法。先确认本人获准在目标环境使用资料，再为客户端和端点声明所需用途。

| 注册方法 | 可用范围 |
| --- | --- |
| `source.RegisterCountsFor(client, env)` | `holder.count`，仅股东户数 |
| `source.RegisterPositionsFor(client, env)` | `holder.positions`，主要股东和独立机构持仓。两种资料的授权不同时，构建来源时只装入本次获准的内容 |

`-server` 让示例用 `guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled)`，两次注册都声明相同用途。示例在前台读取合成资料，不联网、不安装定时任务。每个端点只声明有资料的场所。未收录该类资料时，单项注册返回 `model.ErrUnsupported`。未注册的端点、缺少请求场所或环境声明不足时，客户端也会拒绝分派。若需要两项，分别检查注册结果，不能在同一客户端对同一路径重复注册。

## 可见版本与缺历史

仅对已可见版本核对统计期与披露日。按发布地整天换算为上海日期，最晚一天早于季末时报 `model.ErrInvalidTime`，范围跨过季末日零点且包含前一日时报 `model.ErrTimeUncertain`。例如仅知东京 3 月 31 日披露，可能对应上海 3 月 30 日晚，不能确认属于 3 月 31 日季末或之后，需补确切时刻才能计算该期变化。

先检查错误，再看 `Current` 和 `Previous`。两期以同一 `AsOf`、证券、表及完整 `Scope` 独立选版。`Previous` 只查紧邻上季，跨年可比，期间缺季时不向前找替代报告。`Selected` 保留所选版本和来源，`History` 由早到晚列出此前已公开版本，`MissingOriginal` 表示最早可见版本仍指向未收录前版。

- `HolderPublished` 表示已选定可见版本，具体字段仍可能缺报。`HolderUnpublished` 表示收录了初版，但截至查询时尚未披露。此时返回空选版，不能解读为零。
- `HolderUnavailable` 表示没有同口径历史，或仅有尚未公开的更正版，不能证明初版状态。本期缺历史返回 `model.ErrNotCovered`。仅缺上季时保留本期，变化为空。
- `HolderFailed` 表示查询、时间判断、版本或数据有错。只有日期时，当地披露当日返回 `model.ErrTimeUncertain`，到次日才确认可见。确切时刻包含发布瞬间。完全相同的重放只算一次。与[财报选版](../finance/selection.go)共用[版本链规则](../internal/revision/order.go)，分叉、同版不同内容、冲突时间或截断页均不能按输入顺序选定赢家。原始版本分多页时，即使首版可读，漏取后续更正仍不得给出当前结论。

## 口径和计算

- `Scope.Shares` 用 `Class` 标明股类，`Unrestricted=true` 限定无限售条件股份。`Scope.Basis` 单独标明占比的分母或户均所用股本，未知留空。`Scope.Method` 必须区分样本范围、账户合并、出借处理和名义持有等口径。不同方法不能复用同一编号。股类、方法、版本使用以英文字母或数字开头、可含 `_.-` 的编号，最多 64 个字符。
- `Capital` 和 `Holding.Shares` 只填当版已知股数，支持股和万股，归一后为非负整数股。不能将资产负债表中以元列示的股本、总市值或榜内股数合计当作分母股数。`CountDelta` 为本期减上期的户数，`CountGrowth` 为差额除以上期户数。`Average` 是同范围股本除以当期户数，单位为股/户。户数为零、缺失或股本范围不同都不能计算户均。
- `Holding.Ratio` 保留来源披露的股份占比，支持比例、百分数、基点，统一为 1 代表整体的比例。`CalculatedRatio` 为股数除以明确的基准股本。两者并列，允许复核报告中的舍入或矛盾。基准不明不复算、不比较比例。基金的净值权重不能填作持股比例。上述除法结果取八位小数，中点向远离零方向舍入，缺数或零分母不输出商。
- `Positions` 保留披露顺序，`Kind` 保留来源分类。`Rank` 依原榜，未知填零。`Depth` 为前 N 名的 N，不按摘录行数推断。`Complete` 只对持仓名单生效，要求完整覆盖所声明样本，已知深度时须保留并列项及排名。摘录、未知尾部和漏页不能声明完整。基金报告中的股票排名不能用作机构在该股票的持仓排名。
- `Subject.ID` 只填同一来源中可核实且稳定的主体或账户编号，`Name` 只作展示。同名、缺标识、同标识多行均不得凭名称、股数或位次合并。`Nominee` 仅标记名义持有人，不能推断持有人背后的客户，也不能把产品汇入管理人。匹配只允许相同名义持有属性。

`Changes` 先按本期顺序逐行列出，再列无法匹配的上期行。两期均有确定股数时，`ShareDelta` 为本期减上期的股数，`HoldingReduced` 仅表示净持股数减少。`RatioDelta` 为实报小数比例之差，例如 12% 到 10% 输出 -0.02。缺股数但身份匹配时为 `HoldingMatched`，不推断交易方向。只有两期均为完整且同深度前列名单、本行身份唯一、对侧行均可识别时，才判断 `NewlyListed` 或 `NoLongerListed`。未列示不补零，不能据此推断新建仓、清仓或交易路径。证据不足保留 `HoldingUnresolved`。

## 公开资料复核

独立消费模块对以下单项公开事实人工复核，按公开日期和 `Asia/Shanghai` 重放。资料按节选处理，不存原表。仓库示例和[测试](../flow/holders_test.go)全部为自编样本。

- 重药控股 2022 年 3 月 31 日的[一季报第 3 页](https://static.cninfo.com.cn/finalpage/2022-04-30/1213245781.PDF#page=3)和[更正公告](https://static.cninfo.com.cn/finalpage/2022-05-05/1213280522.PDF#page=1)。分别核对前十名股东和前十名无限售条件股东表中同一国有法人的股数。4 月 29 日尚不可见，5 月 1 日可见原版，5 月 5 日更正时刻不明，5 月 6 日可见更正版。统计期不变，原版仍可回查。
- 同一公司的[半年报摘要第 2 页](https://static.cninfo.com.cn/finalpage/2022-08-26/1214403510.PDF#page=2)及[半年报全文第 54 至 57 页](https://static.cninfo.com.cn/finalpage/2022-08-26/1214403512.PDF#page=54)。8 月 27 日回看 6 月 30 日的普通股户数，用前一季原披露户数手算环比。依据股本结构与优先股说明，按半年末股数复核户均和首行持股占比。不倒填一季度股本，不凭股东名称认定跨期身份。
- 上证 50 ETF 的[2022 年一季报第 12 页](https://static.cninfo.com.cn/finalpage/2022-04-21/1213012424.PDF#page=12)和[二季报第 13 页](https://static.cninfo.com.cn/finalpage/2022-07-20/1214092221.PDF#page=13)。用两份报告第 3 页的主代码匹配基金产品，按股票代码核对贵州茅台的持股数量。7 月 19 日还看不到二季度变化，7 月 21 日复算相邻季度股数差额。未把受限证券的公允价值当股数，也未把占净值比例当作占股本比例。

这些复核只覆盖获权本地输入与单项计算。未验证在线取数、完整榜单或供应商的历史深度，内置来源仍受[准入结论](sources/access.md)限制。

### 同一主体在两张名单中的变化

2026 年 12 月 31 日在[指定提交](https://github.com/SisyphusSQ/guanchao-go/commit/1c63f66208bde5b9f466cd65d01bc4b9b3754b70)的独立 Go 工程中，按本机路径核对贵州茅台[2025 年半年报](https://static.cninfo.com.cn/finalpage/2025-08-13/1224462930.PDF#page=21)与[三季报](https://static.cninfo.com.cn/finalpage/2025-10-30/1224764517.PDF#page=3)的股东信息。禁网、无本地替换，手工选取两期的户数及两张前十名表的前两行。保留披露次序，未给名次时不按行号补排。按 8 月 13 日和 10 月 30 日的档案日期回放，前一天未公布，公告日 15 时仍不能确定，次日可见。实际取得时刻与日内首发时间均不能由档案日期还原。

- 普通股股东数增加 17,854 户，较上季增长约 8.091254%。参照[权益变动报告书第一节](https://static.cninfo.com.cn/finalpage/2020-12-26/1208996747.PDF#page=5)的主体标识和[增持计划中的既有持股说明](https://static.cninfo.com.cn/finalpage/2025-08-30/1224628637.PDF)，两张表中同一控股股东的股数均增加 745,915 股。两项不能相加，也不能把三季报附注中截至 10 月 20 日的增持进度当成 9 月末变化。
- 另一行未核到可跨期使用的标识，两期分别保留为 `HoldingUnresolved`，不补零。未核实两期同口径股数分母时，只保留原报比例，不由资产负债表的金额或[拟注销安排](https://static.cninfo.com.cn/finalpage/2025-08-30/1224625694.PDF)推算期末股数、持股占比或户均股数。以上节选核对不代表已取得完整名单或数据服务授权。

## 个人账户的股东原报

相对 v0.1.0，新增四个独立来源入口。[示例](../examples/reportedholders/main.go)默认不联网。`go run ./examples/reportedholders -product major` 选择总股本口径的前十名。下表各项均只需一种产品，按[理杏仁开放平台](sources/lixinger.md#lixinger)或[QuantSonar](sources/quantsonar.md#quantsonar)对应账户条件使用。核实本人产品、额度及运行环境后才可另加 `-online -server`。`free` 是流通榜参数，不表示免费。

| 参数与入口 | 统计口径 | 未知边界 |
| --- | --- | --- |
| `accounts` · `quantsonar.HolderCountEndpoint` | 按 `enddate` 查单股截止日的股东户数，响应 `end_date` 与请求核对；若有 `ann_date` 则保留公告日 | 同一观察日可能多次披露，未给完整版本关系 |
| `persons` · `lixinger.ShareholderNumberEndpoint` | `total` 为股东人数，附人数变化和价格变化原数 | 不拿非契约的 `num` 补缺，不把人数和股东账户户数互换 |
| `major` · `lixinger.MajorityShareholderEndpoint` | 股数、性质和名称，`capitalization` 是公司总股本分母 | 比例保留 `proportionOfCapitalization` 原数 |
| `free` · `lixinger.UnrestrictedShareholderEndpoint` | 股数、性质和名称，`outstandingSharesA` 是流通 A 股分母 | 比例保留 `proportionOfOutstandingSharesA` 原数，不用总股本替换 |

理杏仁按上海日期闭区间查询，统计日和公告日独立。持仓和分母以股计。出现负持股比例或公告日早于统计日时该行按数据错误处理，时序矛盾另可识别 `model.ErrInvalidTime`。同页有效行保留，未知公告日留空。比例以公布的原值记录，复算时须先核实倍率和舍入。来源未给稳定主体编号、公告版本、并列规则或完整排名。记录保持返回次序，不能按行号发明名次。完整仅指原报读取，不等于已取得完整榜单。达到请求上限保留截断，缺席不能补零。

若另有获权公告，以原表名次、相应股本、查实的股东身份和独立版本链录入 `flow.HolderEdition`。只有日期时按实际可见规则处理。分母缺失、名称相同或未给公开时间时不自动对账。同一持有人在两个名单各有一行，不能相加。既有按时点查询接口不变。

# 大宗交易与折溢价复算

```sh
go run ./examples/blocks
```

[离线示例](../examples/blocks/main.go)有两笔合成成交，成交号不同，价格、数量和营业部相同。第二页重复其中一笔。结果保留两笔、40 万股、实报 380 万元，并列出一条重放。两笔每股 9.50 元，参照当日收盘 10 元，得到小数比率 `-0.05000000`，即折价 5%。

## 按交易日和证券查询

- 用合法自备披露创建 `flow.NewBlockSource(name, pageSize, flow.BlockSeries{...})`，查询前调用 `source.Register(client)`。每份资料指定沪、深、北中的一个场所及交易日期覆盖区间，场所间可用同一公开来源名。按 `model.MethodCustom` 选择。局部摘录保留 `Complete: false`。只有能证明整个场所指定范围都覆盖时才声明完整。
- `flow.QueryBlocks(ctx, client, selection, q)` 按 `BlockRequest.Venue` 和 `Dates` 闭区间查询，`ID` 零值取该场所全部股票，填完整标识取单票。用[证券目录](../security)确认历史代码及资产类型。交易日期与披露日期分开。取原始页用 `flow.BlocksEndpoint()`，该层没有按截止时点过滤、去重或复算。
- `BlockInput.Published` 取材料实际公开的时刻或日期及时区。仅可见的成交进入结果和诊断。只有发布日期时，当地日内报 `model.ErrTimeUncertain`，次日才可确认已公开。`AsOf` 同时约束交易和独立参照。成交日期、收盘时间、发现材料的时间均不能代替实际披露时点。
- 底层复用 `guanchao.Query`。对分页来源设置请求截止时间与 `guanchao.WithPageLimit`。检查返回错误、`Result.Completeness` 和 `Failures`，遇到 `model.ErrPartial` 仍可检查成功部分。`ErrBlockCoverage` 表示资料摘录，不得用局部汇总推断全市场或全年无其他成交。

成交和参照报价分别先核对可见性，再按各自业务日核对上海日期范围。若发布地整天都早于成交日，`QueryBlocks` 报 `model.ErrInvalidTime`。若换算后的范围同时覆盖成交日及其前一天，则报 `model.ErrTimeUncertain`。两者均不计入成交汇总。独立调用 `CalculatePremium` 时分别返回 `PremiumInvalid`、`TradeUnavailable`。若仅参照报价有这两种问题，分别返回 `BenchmarkWrongDate`、`BenchmarkTimeUnknown`，保留有效原成交。

## 哪些行能合计

同一来源、完整证券标识和交易日内，优先用实际 `TradeID`。`Evidence` 可填有固定版本的原始清单行号、报道中明确区分的第一笔与第二笔等可复核位置。不要填当前响应页码、临时行号、地址、凭据或猜测的参与人。营业部按披露原样写入 `Buyer` 和 `Seller`，缺失时留空。

来源适配器须跨页使用一致的身份依据。若部分页只给成交号，另一些页只给原始位置，须有同时提供两者的可见记录才能关联。实报字段一致时保留有成交号的原行，其他重叠观察见 `Duplicates`。同一位置指向多个不同成交号时整组冲突。没有关联证据时无法识别两种标识下的潜在重叠，不能声明完整覆盖。

| 输入 | 查询结果 |
| --- | --- |
| 同日同价甚至量额、双方营业部都相同，可靠成交身份不同 | 每笔独立保留。 |
| 同一身份和完全相同的原始成交重复出现 | 只计一次，其余见 `Duplicates`。 |
| 同一身份的原始字段冲突 | 所有不同证据进 `Conflicts`，返回 `ErrBlockConflict`，不采用先到或后到的值。 |
| 无成交号也无稳定位置 | 原始观察行均可查。返回 `ErrBlockIdentity` 并记入 `Unidentified`，不能确认交易笔数，不加入确定量额。 |
| 无效单位、冲突币种等 | 原始证据单列 `Invalid`，失败指向对应证券和交易日。 |

`Totals` 按证券、交易日和币种分组。`Count` 为已确认身份且无冲突的可用成交笔数。`Quantity`、`Amount`、`ComputedAmount` 分别统计股数、实报成交额与复算成交额。每项 `Known` 只累计有数值的行，`Missing` 计缺数笔数。未披露保留 nil，空字段与占位符使用 `model.Value.Missing` 区分，真实零保留数值。

价格按每股货币值，金额按费前货币值，数量按股或万股填入。原始单位见 `Raw` 和各换算项的 `Source`，标准化后为每股货币主单位、主币金额和股数。`ComputedAmount` 等于未复权成交价乘股数，十进制精确计算，`Difference` 为实报减复算。来源金额若只披露到万元的部分小数位，差额可能来自原始精度。缺价格、数量或原价依据时不反推，不用复算值填实报列。

## 选定参照并复算

1. `q.Benchmarks` 用 `flow.BlockDay{ID, Date}` 对应每个标的的成交日。`BlockBenchmark.Target` 明确基准日和 `ReferenceOpen` 或 `ReferenceClose`。允许指定同日或明确的更早日期。需要上一交易日时从相应场所日历取得日期，不按自然日倒推。
2. `Quote` 填实际取得的完整标识、基准日期、价种、每股价格、复权口径、完成状态、停牌状态、发布时间及可公开的来源和版本。若已有 `stock.QueryDaily` 的可用日线，可用 `flow.DailyBlockQuote` 取原始开盘或收盘字段，另传公开时间与停牌依据。函数不会联网补价或自动改用相邻日。
3. 查询结果的 `BlockTrade.Raw.Reported` 保留直接披露的比率、单位、符号约定和已知参照。`PositiveDiscount` 表示正数为折价，`PositivePremium` 表示正数为溢价。口径未知留空。`Premium` 是 SDK 的独立复算，也可用 `flow.CalculatePremium(input, benchmark, asOf)` 单独计算。
4. `Premium.Rate` 为（成交价 − 基准价）÷ 基准价。正为溢价，负为折价，0 为平价。以精确有理数计算，最终的小数比率保留八位，尾数恰好一半时远离零。与直接披露的百分数对照前先核实参照日、价种和符号，再按披露精度换算。展示精度独立于原始披露，不能把约数当精确值。

`Premium.Status` 为 `PremiumReady` 才有结果。报价不可见或发布时间不确定时不返回其值。缺价、零分母、错标的、错日、错价种、不同币种、非未复权原价、未定稿报价各有对应状态。成交日或参照日明确整日停牌、休市或未在上市期时也不计算。未知停牌状态原样保留，日内暂停不等同于全天停牌。若已有可见、可比且定稿的实际价格，允许按该价格复核，不据此推断全天连续交易。上述不可算状态不删除已披露的有效成交。

## 抽查与边界

[《上海证券报》2012 年 3 月 9 日报道](https://paper.cnstock.com/html/2012-03/09/content_182876.htm)前两段分别披露时代科技 3 月 7 日的两笔同价成交及当日收盘参照。可对照[发行人年报的上市场所和代码](https://static.cninfo.com.cn/finalpage/2010-02-11/57603410.PDF#page=4)及[同期半年报的持股表](https://static.cninfo.com.cn/finalpage/2012-08-21/61452354.PDF#page=5)。按报道顺序定位两笔，未虚构交易号，未采信参与者身份推测。

独立消费模块手工核对了营业部、单笔万股和万元换算、原价乘股数及两笔合计。以同日收盘为基准，复算折价按报道一位小数的百分数精度核对一致。保留局部覆盖，日期级披露当天不可提前使用，次日单票与场所筛选一致。临时材料未保留。[合成测试](../flow/blocks_test.go)另覆盖重放、冲突、缺基准和不可比情形。

公开资料抽查不授予整表获取、保存或转发权限。内置产品按下列条件选用，真实账户仍待核验。

## 单券单日账户原报

[示例](../examples/disclosedleaders/main.go)与[龙虎榜](flow-seats.md)共用客户端和账户限额。每次只选一款产品，默认不读取凭据、不联网。

```sh
go run ./examples/disclosedleaders -blocks
go run ./examples/disclosedleaders -blocks -source quantsonar
```

还需确认本人持有大宗交易产品、个人服务器研究和该日证券的权限与预算，才能追加 `-online`。没有免费自动试用、自动重试、订阅、保存或展示。示例只输出条数、缺口数和错误类别。单券为 `000001.SZ`，交易日为 2025-11-13。其他日期和证券按实际授权修改 `flow.TradingDayQuery`，核实当时的标识及人民币计价后设置 `ConfirmedCNY`。

两个产品分别注册 `flow.ReportedBlockEndpoint()`。空数组为未覆盖。非空响应只有原报行与采集时刻，没有可跨版本核对的成交号和公告时间，所以返回 `flow.ErrBlockCoverage` 和部分错误，示例以非零状态退出。按 `Records` 和 `Failures` 分开检查，不能当作当日全集。日期、证券或数值格式有误的行单列失败。方向沿用买方 `Buyer`、卖方 `Seller` 原报。未披露营业部不推断，数值缺键为 nil，显式 null 标为 `MissingEmpty`。

### <a id="asharehub"></a>AShareHub

2026-12-31 上海核对 [V2 字段说明](https://asharehub.com/zh/docs/block-trade)和[示例](https://asharehub.com/en/docs/block-trade)。沪深 [AShareHub 账户](sources/asharehub.md#asharehub)选 `asharehub.BlockTrades`，提供 `ASHAREHUB_API_KEY`。`/v2/market/block-trade` 按单并发和 100 次滚动 24 小时与其他已选产品共用额度。成交价为每股元，量为万股，金额为万元。公开样例中有金额与乘积相差几十元的情况，应保留原数和差额。

### <a id="quantsonar"></a>QuantSonar

同日核对 [OpenAPI](https://quantsonar.com/openapi.json)和[调用规则](https://quantsonar.com/docs)。沪深北 [QuantSonar PRO](sources/quantsonar.md#quantsonar)选 `quantsonar.BlockTrades`，提供 `QUANTSONAR_API_KEY`。`/v1/market/block-trade` 共用 200 次/分钟的间隔，含 FREE 产品时按更紧的额度。6000 行起提示可能截断。量注明万股，价格和金额未在该产品字段中标明数量级，`Unit` 保持空，不能套用另一家单位。

### 从原报复核成交

1. 依据有权使用的原件核对每笔交易和披露版本。为每条 `flow.ReportedBlock` 提供 `flow.BlockProof`，其 `BlockDay` 必须与返回的证券、交易日一致。填写实际 `Published`、价格口径 `Basis` 与交易状态 `Trading`。独立确认来源未明示的 `PriceUnit` 与 `AmountUnit`，缺少单位时报 `model.ErrInvalidUnit`，不能覆盖原报明示的单位。
2. 将原成交号 `TradeID` 或稳定的原件位置 `Evidence` 与该行对应，不能使用当次 `Row`。调 `row.BlockInput(proof)` 取得输入，无法核实身份时留空，后续不计入确定笔数。不同版本分开处理，未证实全覆盖时 `Complete` 保持 false。
3. 依上文创建自备资料源。`Register` 仅注册本地。已获准的后台离线处理可用 `RegisterFor(client, guanchao.Server|guanchao.Scheduled|guanchao.Offline)`，客户端须声明对应环境。按真实 `AsOf` 运行 `QueryBlocks`，用独立的同日定稿收盘价核算折溢价。缺参考价仍保留成交与量额差异。

[受控测试](../internal/tradereport/blocks_test.go)验证持权入口、跨日公告、分页、同价多笔及错日参照。真实账号恢复后，还需在个人服务器用无替换的独立模块分市场、跨日期核查原报、同日多笔、计量、折溢价、缺报与额度，不能凭公开材料或受控回放判定在线通过。

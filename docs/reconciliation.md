# 历史原价日线与周期行情对账

对照两个在线服务、原生与合成窗口，见[日线与周期对照](#history)。对照沪市原价日线和 CIIS 文件，按下面的单日步骤操作。

**免费、免开户、免注册。** 先确认本人有权用于个人非商业研究。[MoneyTree](moneytree.md) 在本机匿名直连，可独立查询。[CIIS SH1 Day](sh1.md) 读取用户自备文件，可单独断网运行。要对照两者，选择沪市主板 A 股的同一历史交易日。无需长桥账户、通达信客户端或任何 API 密钥。

## 用一个交易日复现

[示例](../examples/publicdaily/main.go)使用[工商银行在上交所上市的 601398](https://www.icbc-ltd.com/icbcltd/投资者关系/投资者服务/常见问题/常见问题.htm)，交易日为 2023-06-01。更换标的时请另核对代码、场所、上市期和人民币币种。先看[来源条件](sources/access.md#moneytree)与[文件用途](sources/access.md#sh1)。不满足时只运行无参数命令。

在准备好 Go 1.25.0 或更高版本和依赖的源码树执行。也可把示例的 `main.go` 复制到[已引用本模块的独立工程](../README.md#引用与安装)，复制后在独立工程运行 `GOWORK=off go mod tidy`，再把命令中的 `./examples/publicdaily` 换成 `.`。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
go run ./examples/publicdaily
go run ./examples/publicdaily -research
go run ./examples/publicdaily -research -sh1 /path/to/20230601_Sample_SH1_Day.xlsx
```

1. 无参数只给出用法，不读取行情或请求外站。`-research` 表示已核对用途、证券和访问条件，同意从本机匿名查询。单独使用时在线按证券取历史表，预期筛得一行。
2. 双源模式请从 [CIIS 官网](https://www.ciis.com.hk/)“历史数据 → 样本数据 → 新格式”找到上海 Level-1 的上述原件。用 `-sh1` 指定原文件，或用 `-sh1 -` 从标准输入读入。示例先本地解析，成功后再按日期查在线截面。无需上传文件，SDK 不代取该原件。
3. 两个联网命令各需一次匿名签发和一次下载。合并计算同一出口的签发额度，当前为每分钟 5、每小时 50、每天 200 次，服务端规则为准。只核对一种模式时运行相应命令即可。拒权、限额或下载失败时检查访问条件和失败位置，不要自动换源或循环重试。
4. 示例只输出摘要和字段结论。实测 601398 双侧各一行，开、高、低、量、额均为 `equal`，收盘价为 `excel64`。若当前返回有变化，应重新核对版本、两侧原文与时点。缺失文件、损坏工作簿或未确认用途时不消费签发额度。

## 如何判读结果

两次 [`stock.QueryDaily`](stock-daily.md) 的路由分别指定 `moneytree.Source` 和 `sh1.Source`，用途为 `admission.PersonalResearch`。两端都不自动复权或定稿。用 [`reconcile.IndependentDaily`](../stock/reconcile/independent.go) 对齐原始结果。调用者提供证券身份、闭区间、独立日历及实际核对时刻 `AsOf`。不得把某日未返回直接解释为休市或停牌。

- `OpenDays`、`ExpectedDays` 和两侧的 `Rows`、`Unique`、`Duplicates`、`ConflictDays` 分别记录开市、应报及收到的数量。`Missing` 表示缺少可用的唯一记录，已收到的坏行需查失败项，与查询的 `Gaps` 分开。检查 `Days` 中的 `Missing`、`Affected`、`Issues` 和来源失败项。用 `errors.As` 定位 `*moneytree.Location` 的页、行、字段和 `*sh1.Location` 的行、列、字段。整表损坏时只能确认输入文件和请求日，不能猜出受损的证券行。
- `Snapshot` 为真，`ProvisionalDays` 表示可核对但尚未定稿的日期。即使 `UnresolvedDays` 为零，也只说明两份输入在本次核对时可以相互解释。未知日历、缺页、口径冲突和实差须检查返回的错误及已有报告，不能只看可比行。
- 每个 `Field` 在内存中保留双方 `Source`、`Normalized`、换算规格及 `Delta`（归一后在线减文件）。在线成交量由手乘 100 得股数，成交额由千元乘 1,000 得元。文件已按股和人民币元提供，盘后专列不再累加。转换计数和数值分类分开。原值及差额不写入默认 JSON。
- 归一后严格相同记 `equal`。仅对 SH1 **XLSX 价格**，按手册 §6.1.4 的三位小数半偶舍入必须能回到未改写的在线价格。还要求两侧对应同一最近 binary64、能分辨千分位，且从该位型的精确有理数按文件实际小数位半偶舍入能重建原十进制。全部满足才记 `excel64`。这只解释表示精度，不能推断供应方具体写入过程。成交量、金额和 CSV 没有此例外。其余差异记 `different` 并返回 `ErrUnresolved`。

## 2026-12-30 个人研究实测

仓库外独立 Go 1.23.0 模块，`GOWORK=off`，`CGO_ENABLED=0`。数据按上海时区解释，在不同系统时区运行。只保留核对范围和统计，不附行情、临时下载地址或账号材料。

**深圳在线查询。** 按[深市日历依据](#已核对的候选日历)单独确认 2024 年 1 月的 22 个开市日。000001.SZ 按证券 `moneytree-v1.origin` 一次取表，首末为 1 月 2 日和 31 日，22/22 行，132 个量价字段与原报及独立换算相符。再用 `moneytree-v1.date` 按日查 1 月 2、3 日两片，12 个字段相符。三次签发和三次下载均成功，无缺日、重复或冲突。整表查询不计作服务端分页。

**上海单日交集。** 依据[当时适用的交易规则第 2.4.1 条](https://www.sse.com.cn/lawandrules/sselawsrules2025/repeal/rules/c/c_20250612_10824490.shtml)和[年度休市安排](https://www.sse.com.cn/disclosure/dealinstruc/closed/c/c_20221227_5714459.shtml)，2023-06-01 为周四开市日。日历版本取两份依据均已发布的 2023-02-17。全年按该规则推得 242 天，与[上证统计年鉴 2024 第 11 页](https://www.sse.com.cn/aboutus/publication/yearly/documents/c/10764669/files/d712ddc42b2a460483be185fbbb52ea2.pdf#page=11)一致。年鉴仅供事后复核。

- 离线与普通环境读取同一 `sh1-day-xlsx-15-20230601` 输入，1,474 行中有 904 行沪市主板 A 股。独立解析工作表 XML 逐行核对 13,560 个原始单元格及 5,424 项归一量价，结果一致。
- 在线按日截面的对应代码段有 1,682 行。采用文件内 904 只的交集，其他 778 行不参与。现行列表核对了 900 只，另外 4 只分别查[601059](https://www.sse.com.cn/disclosure/announcement/listing/ipo/c/c_20230131_88217306.shtml)、[601198](https://www.sse.com.cn/disclosure/bond/announcement/company/c/2021-08-02/425315374299206973775026.pdf#page=13)、[603056](https://static.cninfo.com.cn/finalpage/2019-01-11/1205733638.PDF#page=1)、[605081](https://www.sse.com.cn/disclosure/announcement/listing/ipo/c/c_20210208_80588983.shtml) 的历史发行或上市披露，单独再取截面核对。现行列表不能还原历史股票池。
- 每只应有一日，两侧各有一条唯一记录。904/904 可核对，均为未定稿，缺日、重复、冲突和未解释实差均为零。独立读取 CSV 和工作表，用有理数逐项复算精确差额。640 只六项全部相等，264 只有可复现的价格尾数。共 1,808 项量额换算。

| 判定 | 开 | 高 | 低 | 收 | 量 | 额 | 合计 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 精确相同 | 788 | 796 | 805 | 784 | 904 | 904 | 4,981 |
| XLSX 价格尾数 | 116 | 108 | 99 | 120 | 0 | 0 | 443 |
| 未解释实差 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |

两份输入独立取得。MoneyTree 未公开逐行上游，无法证明最初的数据生产者彼此独立。以上结果限已列标的、交易日和核验时点，不能推及全市场、其他品种或定稿值。[故障用例](../stock/reconcile/independent_test.go)另行验证缺页、未知日历、错误单位、复权、坏文件、金额或股数差异及不能重现的尾数。

## 可选扩展

[Longbridge](longbridge.md) 和[通达信盘后文件](tdx.md)保留单独的适配器和对账方法。**这一组合的实样对账未执行**，仍缺账号权益、规格与可验证的专有文件。下文只供有意验证这两项扩展的持有人使用。

### 从独立 Go 工程复现扩展

使用已准备好 Go 工具链与依赖缓存的开发机。在源码树运行以下命令。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go test -v -run '^TestExternalReconciliation$' .
go run ./examples/reconcile
go run ./examples/reconcile -live
```

[独立消费测试](../consumer_test.go)在仓库外创建临时模块 `example.org/reconcile`，复制示例的 Go 文件，用 `replace` 引用本机 SDK。运行消费侧测试后编译程序，在空目录启动默认模式，检查输出和文件副作用。临时目录随后清理。也可将示例目录的全部 Go 文件复制到已引用 SDK 的独立模块，执行 `go test -v .`、`go run .` 和 `go run . -live`。

- **默认模式**只用两个 `MethodCustom` 自有合成来源和自建日历。单日 6 项，5 项精确相同，1 项符合 binary32 存储精度，另有 5 项发生换算。行号、证券、手数规格、日期、价格和金额都不指代市场事实。没有发送在线请求或读取真实文件。
- **可选扩展模式**调用 [live.go](../examples/reconcile/live.go)。先以 `tdx.Check` 检查文件与日线用途，用 `longbridge.NewClient` 和 `guanchao.Check` 检查在线路线。任意一侧拒绝就停止。当前预期非零退出并提示未执行，不打开文件、不取凭据、不发请求，也不运行合成演示。
- [消费侧用例](../examples/reconcile/main_test.go)注入缺页、坏记录位置、冲突和重复、错证券、未定稿、复权、单位、版本、原始字、时间戳、精度、缺日与未知日历。这里注入的是对账输入。真实文件解析与在线响应解析的独立测试见[文件测试](../tdx/query_test.go)和[在线测试](../longbridge/contract_test.go)。

### 免费渠道与本人准备项

截至 2026-12-29 的扩展核查中，账号和自备文件可以分开准备，两份材料都具备后复用同一段日期对账。请先确认用途与权益，无须为本例购买数据。仅准备以下两项。

1. **长桥行情权限**。[定价](https://open.longbridge.com/zh-CN/pricing)列出随账户提供的 A 股一档行情。[官方问答](https://open.longbridge.com/zh-CN/docs/qa/general)说明香港、新加坡账户可使用模拟账户调试行情，行情权益与交易权限分开。需由持有人确认所用地区及本人 OpenAPI 能否查询目标证券的**真实未复权历史日线**、是否允许本机核对。[历史 K 线](https://open.longbridge.com/zh-CN/docs/quote/pull/history-candlestick)有独立权限及配额。免费一档、模拟开关、网页行情都不能证明这个接口可用。若只有模拟数据，不能验收。本人授权的只读行情 OAuth 通过应用的安全存储回调接入，不提供登录密码、验证码或令牌原文，不申请下单权限。
2. **通达信原件及读档依据**。[官方盘后下载说明](https://www.tdx.com.cn/article/vipdata.html)适用于通达信 PC 软件，[用户服务协议](https://www.tdx.com.cn/about/yhxy/index.html?tabindex=0)对第三方接入设有限制。请先确认所持版本允许用独立程序离线解析和本机对照。具备依据后，在仓库外指定一份未修改的 `sz000001.day` 或原 ZIP 中的相应成员，注明来源、版本与日期覆盖。无需提供全盘目录、整套行情或客户端。缺少依据时，先向发布方核实，勿转交文件。

只需说明两端各自可用的市场、区间、许可范围和本地配置位置。维护者据此核对历史行情接口的成交量与金额单位、盘后[候选布局](tdx.md)、两侧定稿及独立停牌证据，处理准入，再用外部 Go 模块运行对账。两条路径获准前，无需反复运行 `-live`。

### 已核对的候选日历

[平安银行的公开披露](https://bank.pingan.com/about/news/1713766834112.shtml)可核对深交所代码 000001。[年度通知](https://www.szse.cn/disclosure/notice/t20231226_605108.html)和[2024 年 1 月市场总貌](https://docs.static.szse.cn/www/market/periodical/month/W020240207344283679715.html)单独用于确认场所日历。已用 [ReadConfirmed](szse.md) 对 1 月 2 至 31 日按每段 7 个自然日手工复核。区间依次为 2–8、9–15、16–22、23–29、30–31 日，分别包含 5、5、5、5、2 个开市日。

这 22 天是场所开市日。个股停牌、来源定稿、实际返回页数和逐字段差异都要分别查证。更换场所或月份需重新核实相应日历。

### 扩展许可和材料齐备后

1. 持有人核实双方协议允许在本人设备查询、解析、对照并查看必要字段，核清账户区域、证券权益、可用日期、口径、规格、额度和文件版本。维护者按照[准入规则](sources/admission.md)核准对应场所的 `longbridge / stock.daily / online` 和 `s23 / file.tdx、stock.daily / file`。等待含这些审查结论的 SDK 版本，不修改清单、不另挂自定义源。正式放行时替换当前待核断言，单独记录实测。
2. 在自己的消费模块里把 `personal()` 接到应用的配置。`OnlineUse`、`FileUse`、`Region` 按核准范围给出。`Token` 是向应用安全存储取本人有效 OAuth 访问令牌的延迟回调。不能放入命令行、日志、源代码、试验数据或输出报告。程序固定调用官方服务，串行核验，分段宽度为 7 个自然日。多次运行时合并核算同一账户额度。
3. 按[选型方案](sources/daily.md)选双方有权限且历史覆盖重叠的一只沪深 A 股。先用[证券名录](directory.md)和[历史身份](history.md)独立确认完整 `Request.ID` 和当时的上市区间，不能只凭六位代码。候选日期为 2024-01-02 至 2024-01-31，真实覆盖不足时重新选取有证据的闭区间。不要据此外推其他市场、证券或年份。
4. `Request.AsOf` 是实际核验时可用的日历披露截止时刻，不能晚于当前时间。只核对上海当地日期严格早于截止日的历史数据，并另核来源已定稿。`Request.Calendar` 填同一市场、场所、`Asia/Shanghai` 时区的[按日安排](calendar.md)。有[整日停牌依据](halts.md)且双方均确认无应报行时，通过 `Halted` 按日期填可公开的依据编号。盘中暂停不能排除整日。无依据时保留缺行。
5. `Spec` 逐标的给出 [Longbridge 规格](longbridge.md)及证据索引，股手、每手股数、价格和成交额单位不得靠数据比值猜测。`Path` 指定合法自备裸文件或 ZIP，ZIP 还要填原始 `Member`。给出已核实的 `Layout`、`Version` 和 `FileDates`。读取和对账期间保持同一文件不变。
6. 在私人终端运行 `go run . -live`。程序在一个客户端上显式绑定两种来源。用 `tdx.Read` 取八个原字和位置，再用 `stock.QueryDaily` 从同一文件句柄独立得到归并结果。在线侧仅执行一次全区间 `stock.QueryDaily`，用 `Config.Observe` 在本机同步保留每个校验通过的字段、页号和行号。没有复权、回填、重试或替代来源。核对首末日、分段边界和有成交的中间日，确认通过的是哪只证券、哪段日期和哪些字段。
7. 私下记录 SDK 版本、核验时间、授权用途与权限类别、标识及上市期、日历和来源版本、声明及实得覆盖、单位依据、行数、异常位置和逐字段结论。示例仅打印本机核对摘要，不打印量价原值、凭据、路径或响应。输出含所选证券和日期，不能直接公开。只分享获准的脱敏结论，不提交原件、终端截屏或原始响应。

### 在应用中使用扩展对账函数

[`reconcile.Daily`](../stock/reconcile/daily.go)只处理内存证据，不替调用方核验权限。`Online` 包含同次请求的 `Spec`、`Raw` 回调记录及 `Bars`。`File` 包含布局、版本、`tdx.Read` 整批结果及文件侧 `Bars`。两份 `Bars` 取自同一证券和区间的 [`stock.QueryDaily`](stock-daily.md)，`Expected` 留为 `nil`，由对账层逐日检查，保留意外出现的行情。输入和结果在核对结束前保持只读。

```go
report, err := reconcile.Daily(q, online, file)
if err != nil && !errors.Is(err, reconcile.ErrUnresolved) {
    return err // 请求范围、标识或输入结构需要先修正
}
for _, day := range report.Days {
    for _, field := range day.Fields {
        fmt.Println(day.Date, field.Name, field.Converted, field.Verdict)
    }
}
return err // 保留缺口或实差，不能只处理可比记录
```

| 位置 | 如何复核 |
| --- | --- |
| `Online`、`File` | `Meta` 保留来源和范围，`Version` 是预期版本。`Rows` 为可用于核验的原行数，含重复与冲突，排除适配器已拒绝的坏行。`Unique` 为日线归并后保留的唯一行数，未必能参与比较。`Duplicates` 数多余行，`ConflictDays` 数冲突日期。 |
| `OpenDays`、`ExpectedDays`、`UnknownDays` | 区分已知开市、扣除独立整日停牌后的应报日、安排不明日。未知时应报数只涵盖已确认日期。休市、整日停牌、日历缺口和两侧都缺的日子都不计匹配。 |
| `Days` | 每个自然日保留场所状态、版本、日历错误、停牌编号和是否应报。`Unexpected` 表示在已知无应报安排时收到记录。`Missing` 指应有但缺少唯一可用行，冲突另列。`Affected` 标出上游故障或覆盖限制。两侧同时缺失也会单独标记。 |
| `Failures`、`ReadFailures` | 保留日线与原始读档各自的受影响区间。通过 `errors.As` 取 `*longbridge.Location` 的页、行和字段，或 `*tdx.Location` 的成员、物理记录、字节偏移和字段。无法判定准确交易日的截断记录只标出受影响的范围，不补造日期。 |
| `Issues` | 逐日逐侧定位 `unit`、`normalization`、`raw_mismatch`、`raw_count`、`not_final`、`not_unadjusted`、`version_mismatch` 等。`file_mapping` 说明原始读档的字段映射与日线查询取得的源字段不一致。核实原始行、币种、规格、复权方式和日期后重新取得一致证据。有冲突时保留各条原值，不选其中一条。 |
| `ComparedDays`、`UnresolvedDays` | 前者包括已做六项比较但存在实差的日期，后者包括未知、缺日、异常和实差。区间没有任何可比交易日、任何批次未完成或存在未解决日期时返回 `ErrUnresolved` 和已有报告，不当作成功空集。 |

### 扩展字段与精度

只有该日独立核验通过的两条唯一、定稿、未复权记录才交给 [`guanchao.Compare`](../compare.go)。用证券标识、交易日和字段对齐 `open/high/low/close/volume/amount`。分别精确换算为人民币元每股、股、人民币元。手数换算必须有对应的每手股数。`Fields` 在内存中同时保留两侧 `Source`、`Normalized` 和 `Spec`，原十进制位数用 `Source.Number.Scale()` 检查。`Observations`、`Records` 对应在线页行和文件位置。原值不写入默认 JSON 摘要。

- `equal` 只计精确相同的字段。`Converted` 单列任一侧做过单位换算的字段，不能与数值分类相加。
- `binary32` 只适用于指定布局的成交额。先核实文件数字精确等于所存的 binary32，再用 [Go 的 Rat.Float32](https://pkg.go.dev/math/big@go1.23.6#Rat.Float32) 从在线归一金额的精确有理数直接取最近值，[恰在中点时取偶](https://go.dev/src/math/big/rat.go#L73)。只有金额确有差异且能重现同一文件位型时才归入这一项。这个结果表示存储精度足以解释差异，无法证明写入前的数值或上游实际舍入方式相同。
- `different` 保留其他数值差异。价格和股数不设容差，不能因金额精度而放宽。合成测试以 16777217 元为中点，对应存储值 16777216 元。在线金额再增加 10⁻¹⁸ 元即列为未解释实差。回查相应来源的交易时段、原始字段、缩放和版本，找不到依据就保留未解决状态。

<a id="history"></a>
## 日线与周期对照

[独立示例](../examples/dailycomparison/main.go)先比较 600519.SH 在 2024-01-02 至 01-31 的 MoneyTree 与 TickFlow 原价日线，再对照 TickFlow 的一月原生月线与同源日线合成。改用 `-shenzhen` 选 000001.SZ，改用 `-week` 只改变第二步，核对 01-01 至 01-28 的四个自然周。日界与开休市取[上海时区交易日历](cn-calendar.md)，不拿当前代码外推历史身份。两个服务的[使用条件](sources/m2-access.csv)、[调用预算](quota.md)、适用证券及个人非商业研究用途均须先确认。

```sh
# 默认不联网
GOWORK=off CGO_ENABLED=0 go run ./examples/dailycomparison
# 一次完整运行消耗 MoneyTree 一次签发及一次文件读取、TickFlow 三次 GET
GOWORK=off CGO_ENABLED=0 go run ./examples/dailycomparison -personal-research -server
```

`-server` 仅在本人服务器运行时使用。两条查询路径显式选择，任一取数失败立即停发，遇到部分结果先查看各自的失败范围。拒权、限流或窗口不符时保留已有证据，待原路径授权、额度或数据齐备后按原条件重取。对账函数只读取传入结果，不接管取数、缓存或重试。

### 可比较的范围

自备日线有同一批资料的实际取得时刻时，用 [NewCollectedDailySource](stock-daily.md#自备资料的取得时刻) 保存该证据。原有 `NewDailySource` 不推测时间。若某侧取件时间缺失、早于该交易日或晚于核对时刻，`DailyPairs` 将该日记为未解决，查 `pair.Issue` 中的 `model.ErrTimeUncertain`。给出适用场次时，取件还须不早于当天最后一场结束。同日提前收市依该日实际场次处理。未提供场次时不猜收盘时间。

自备分钟、周线和月线用 [NewCollectedBarSource](stock-bars.md#自备周期资料的取得时刻) 声明同批取得时间。`NewBarSource` 可用于读取暂未核实取得时刻的原报，`BarPairs` 仍会跳过缺少时间证据的窗口。已结束的原生周月线按最后一个应报日检查实收，日线合成按各输入日分别检查。取得时间早于应报日或该日已知末场结束时，原查询即报告时间缺口。对账保留原始输入与两侧 `Gaps`，不把这条记录计入六项比较。

- `reconcile.DailyPairs` 接受原样的 `stock.QueryDaily` 结果与同一证券、日期和日历请求。`AsOf` 用于选择当时已披露的日历版本，不能据此声称两份报价当时已知。只用有依据的全天停牌排除应报日。双方都缺失的开市日保留在 `Pairs`。确认休市且双方无记录的日期通常不参与核对。如果 `Halted` 将同一天列作整日停牌，即使两侧均无行情，也会把该日保留为跳过的窗口。`errors.Is(pair.Issue, calendar.ErrConflict)` 为真，整体返回 `ErrUnresolved`。先核对日历和停牌依据，不能据此剔除矛盾。其他开市日仍可比较。
- `reconcile.BarPairs` 接受 `stock.QueryBars` 或 `stock.Aggregate` 结果。调用者先核实两边采用的日历、停牌、时段、证券及币种，使用同一目标周期。分钟按实际起止时刻对齐，起始与结束标签可以不同。午休、分场和 09:30 单列按[分钟约定](minute-sessions.md)分别处理。周月按完整自然区间对齐。截断、仍在进行或一侧缺失的窗口不比较。若两侧均无成品行，查各侧的 `Gaps`、`Pending`、`Conflicts` 和 `Failures` 定位输入区间，不能只看 `Pairs`。
- 两个函数都只比较未复权快照。输入在报告使用期间保持只读。`Input` 是底层来源，`Output` 可以是本地合成。`Sample` 保留版本、来源定稿状态、实际出处、原始单位、精度和归一值，合成时逐行原值见 `Inputs`，采集时间优先取输入行的 `Meta`，该行未指定出处才采用输入批次时间。每根分钟输入按自身结束时刻核实，无须等到整段合成完成才采集。已闭合窗口仍可为 `provisional`。取数早于交易日、分钟尚未结束或缺少采集时间的记录不作完整对照。收盘快照不能替代历史可见性证明。
- `Terms.Reference` 记录核查口径的公开依据编号。`Prices` 管开高低收，`Trading` 管成交量额。`SameScope` 只用于已核同一统计范围的字段，按原始精度精确换算，每股价格和成交额用货币主单位，数量用股。每项 `Delta.Value` 为左减右。`UnknownScope` 只列数值差供诊断，零差也不计入 `Equal`。`DifferentScope` 不做减法。后二者均计入 `Unconfirmed`。无可靠单位的裸量不能塞入标准日线，仍走原报入口。
- 只要有未解决项、来源读取不完整或没有任何可比较字段，就保留报告并返回 `ErrUnresolved`。逐窗查 `Issue`，再查原来源失败与范围。默认打印计数，JSON 省去原始数值、差额、依据文字与底层错误。同一来源的原生值与本地合成值标记 `SameSource`，不接受独立性声明。服务名不同也不证明底层独立。只有调用者另提供核实过的 `IndependentReference` 才标为独立，此字段不由 SDK 验真。

### 现有证据与未解决差额

| 样本 | 复核结果 | 仍需核实 |
| --- | --- | --- |
| [沪深原价日线](sources/m2-quality.md#paired) | 上述两股各 22 日，四价 176 项与金额 44 项数值相同。MoneyTree 减 TickFlow 股数均不同，沪市 −45 至 +44 股，累计 +35 股，深市 −42 至 +47 股，累计 +161 股 | 对照示例只确认四价口径。量和额合计 88 项均按待核处理，保留原差值和差额方向。没有依据修正零股或取整 |
| [三地较长日线](daily-batch.md) | 600000.SH、000001.SZ 各 725 日，920000.BJ 另有 300 日。7,000 项四价相同，深市 142 日金额有差，累计 +5.17 元 | [北市周月原报](beijing-bars.md)的 68 个窗口与同源日线复算 408 项相符，量额单位仍未证，不能从比例推出每手股数 |
| [原生和合成周月](stock-periods.md) | 沪深两股 18 个窗口，同一 TickFlow 服务六字段 108 项一致 | 同源复算仅检查转换和日界，未验证独立行情。未结束、边界截断、整周无证券键分别记录 |
| [三地分钟](minute-sessions.md) | 4,835 窗按实际参与行独立复算，包含四个不完整窗口。920002.BJ 在 2025 年 7 月缺 819 个常规分钟，3、4、7 日各缺 240 个，8 日缺 99 个。19 个完整日含 09:30 单列的量差为 −61,556 至 0 股，金额差为 −8,740,955.25 至 +1.21875 元 | 四日均有非零日量额，缺失原因未明。保留[早期同窗差异](stock-bars.md)，不推断停牌或合并集合竞价，固定快照只在获准本机核查 |
| [复权](adjustments.md)和[历史身份](historical-daily.md) | 以同一身份、原价、快照版本、因子分母和锚点分别核算。四股前后复权价 96 项按四位小数一致，未舍入直接相等 9 项 | 四股原报因子比和公告理论倍率仍有差异，601108 配股前收比按分舍入的理论值低 0.01 元。不得把股东实得比例当成差异化除权基数，也不把换码前后不同身份强行并入 |
| [成交明细](sh2.md) | 沪市盘后 111 笔与两份同发布方终态汇总核对，保留四处金额尾差。竞价片段和教材另列 | 盘后不能外推全天，教材同秒多行不能合并。独立同窗总量、正式多日覆盖、深北成交及服务器使用条件仍需分别核实 |

相较 v0.1.0，这两个函数与示例为新增入口，既有 `Daily`、文件精度判定及其定稿要求不变。新入口只做快照数值对照，不能据此宣布任一上游正确、完整或具有独立性。

### <a id="paired-301"></a>三地同一窗口复核

2026-12-31 上海时间 04:30 至 04:33，本人控制的 Darwin/arm64 服务器在非交互环境使用 Go 1.27.5，关闭 CGO 和工作区，从 [1c63f66208bd](https://github.com/SisyphusSQ/guanchao-go/tree/1c63f66208bde5b9f466cd65d01bc4b9b3754b70) 安装到独立工程，无本地替换。按[单券日线规则](daily-batch.md)选 2025-10-09 至 2026-12-30 的人民币普通股未复权原价。各券 301 个交易日均能配对，含首日、末日。五券 6,020 个开、高、低、收价格相同。

| 证券 | 两边成交量相同的天数 | 量差范围（股） | 成交额相同的天数 | 金额最大绝对差（元） |
| --- | ---: | ---: | ---: | ---: |
| 600000.SH | 3 | −50 至 49 | 301 | 0 |
| 600519.SH | 5 | −49 至 49 | 301 | 0 |
| 000858.SZ | 6 | −50 至 49 | 156 | 0.50 |
| 000001.SZ | 2 | −49 至 48 | 159 | 0.50 |
| 920000.BJ | 未比 | 单位未核 | 未比 | 单位未核 |

先在内存中按原列独立解析两边的四价、量和额，逐一核对 18,060 项。再按上海交易日比较两份结果，差额用 MoneyTree 减 TickFlow。沪深使用 `DailyPairs`，量按各自声明的手换成股，金额分别由千元和元统一为元。以精确十进制复算 7,224 个差额，均与函数返回相符。1,204 个沪深样本中，TickFlow 量均为整手，MoneyTree 有 16 个整手。成交阶段、盘后范围、版本和数据链仍待核实，不能校正差额或认定两家独立。

沪深这组日线可以排除两种解释。

- 设 `M`、`T` 分别为 MoneyTree、TickFlow 的日成交股数。`M < T` 有 608 次，`M > T` 有 580 次，另有 16 次相等。只将 `M` 向下取整到整手不会使股数增加，无法解释前 608 次。因为 `T` 均为 100 的倍数，且 `−50 ≤ M − T ≤ 49`，所以这 1,204 次都满足 `T = 100 × floor((M + 50) / 100)`。这只描述样本关系，不能认定上游采用了这个算法。
- 在这组返回中，MoneyTree 的千元列最多五位小数，TickFlow 的元列最多一位小数，统一到分后均为整数。将同一个已到分的日总额再舍入到分不会产生差额。沪市 602 次均相同，深市 602 次中有 287 次不同，差额合计为 +667 分，单次绝对值最大 50 分。显示位数不能证明原始计算精度，合计数也不能反推出某一天的差额。

北市使用 [BeijingBarsEndpoint](beijing-bars.md) 核对原值，只跨源比较价格。量额 602 项保留单位缺口。所有行均为此次回查的未定稿快照，不能推断历史当天首次公开的时间。

### <a id="halt-window"></a>跨周停牌、复牌与国庆短周

[中芯国际 688981.SH](https://www.sse.com.cn/disclosure/announcement/listing/c/c_20200713_5152912.shtml) 的[人民币普通股](https://star.sse.com.cn/disclosure/listedinfo/announcement/c/new/2025-09-09/688981_20250909_XWG6.pdf#page=7)在 2025-09-01 至 11-30 有 **53 个应报日**。按[上交所年度安排](https://www.sse.com.cn/disclosure/announcement/general/c/c_20241223_10767108.shtml)和 [cn.Plan](cn-calendar.md) 核对，91 个自然日中有 59 个开市日。依据[复牌公告](https://star.sse.com.cn/disclosure/listedinfo/announcement/c/new/2025-09-09/688981_20250909_2BQ9.pdf#page=2)和[后续确认](https://star.sse.com.cn/disclosure/listedinfo/announcement/c/new/2025-12-06/688981_20251206_D128.pdf#page=2)，`Halted` 只列 9 月 1 至 5 日及 8 日。6、7 日为周末。9 日按日认定复牌，不能据此确定盘中恢复时刻。

2026-12-31 上海时间 08:38:04 至 08:38:16，在本人 Darwin/arm64 服务器非交互运行独立 Go 1.27.5 工程，关闭 CGO 和工作区，无本地替换，使用 [69f9ff0b6df6](https://github.com/SisyphusSQ/guanchao-go/tree/69f9ff0b6df628fa6f7e516958b57510c295dbcc)。`AsOf` 取本次回查开始时刻，选择日历版本 `sse-10767108` 和 `sse-10767108-2023`，不能证明历史当日已收到行情。08:16 的另一次调用在首次日线请求后因传输错误停止，未取得 HTTP 状态，未请求其他周期或 MoneyTree，未并入本次统计。

1. 按[日线](daily-batch.md)与[周期](stock-periods.md#tickflow)的本人非商业研究权限，声明 `Server | Scheduled` 和 `PersonalResearch`。TickFlow `tickflow-v1.none` 依次读未复权 `1d`、`1w`、`1M` 各一次，`count` 分别为 92、14、4。MoneyTree `moneytree-v1.origin` 按证券签发和取文件各一次。全程串行，拒权、限流或异常即停。
2. 从 `stock.DailyEndpoint()` 取 TickFlow 日线，连同实收时刻用 `NewCollectedDailySource` 保留在内存中。两边均用 `QueryDaily` 核对同一 `Expected`，各得 53 行，首尾为 9 月 9 日和 11 月 28 日，无缺日、重复、冲突或停牌日记录。另从两份原报分别按十进制有理数核对 318 项。成交量由手乘 100 换成股，MoneyTree 成交额由千元换成元，TickFlow 按元。
3. 用 `QueryBars` 取 TickFlow 原生周月线，用 `Aggregate` 从上述同一份日线合成。按首开、最高、最低、末收及量额合计复算，按自然周或自然月配对，逐项核实差额。

首周 9 月 1 至 7 日无应报日，两路都没有周线。9 月 8 日当周有 4 个输入日，标签为 9 月 12 日。10 月 1 至 8 日休市，9 月 29 日当周只计 29、30 日，10 月 6 日当周只计 9、10 日。9 至 11 月各用 16、17、20 日。周月标签均为末个应报日。

| 对账方式（左减右） | 配对窗口 | 六列数值相同 | 四价 `Equal` | 量额 `Unconfirmed` |
| --- | ---: | ---: | ---: | ---: |
| `DailyPairs`，MoneyTree 减 TickFlow | 53 日 | 267 / 318 | 212 | 106 |
| `BarPairs`，TickFlow 原生减日线合成 | 12 周 | 72 / 72 | 48 | 24 |
| `BarPairs`，TickFlow 原生减日线合成 | 3 月 | 18 / 18 | 12 | 6 |

日成交股数 **51 天不同**，MoneyTree 较小 27 天、较大 24 天、相同 2 天。成交额 53 天数值相同。只对名义未复权四价声明 `SameScope`。零股、盘后范围及上游精度未证，量额均保留 `ErrUnresolved`，不能据此认定差异原因或修正股数。

原生与合成周月共 90 项数值相同。因日线以自备来源别名复用，`SameSource=false`，两路实际均来自 TickFlow。两家日线服务的底层独立性也未证。三组对照均未跳过窗口，`Independent=false`。输入和周期覆盖完整，所有行仍为 `Provisional`，没有定稿依据。

### 事后能对账的八行不代表当时已收到

[工作台四券回查](workbench.md#实际回查)使用独立工程 `1c63f66208bd` 的匿名读数。交易日是 2024-12-31，信息截点是上海时间 2025-04-04 09:00。实际收到两家服务的四只股票日线是在 2026-12-31 04:54。四价 16 项和金额 4 项的数值分别一致，股数 4 项均不同。八行均晚于截点且为 `provisional`，能证明截至当时已收到定稿行情的行数为零。

该次实测只核对当次取得的原表，未测试后来新增的自备日线构造入口。汇总只用于核对时点和差异范围，不能还原报价、补出正式收盘版本或证明上游独立。

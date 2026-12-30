# 核对 ETF 申购赎回清单

跨日查询、自备更正档案和 AShareHub 两市成分原报见[历史清单](pcf-history.md)。

`pcf` 读取一只 ETF、一个业务日、一个最小申赎单位的清单。可以[离线读文件](#从份额定位到清单)，也可以[本人直连交易所](#直读单份公开公告)核对一份公开 XML。[易方达深证 100 历史档案](#易方达深证-100-历史档案)按管理人原件链接单独取件。已核 10 份不同的正式 XML 和 1 份管理人历史文本，共 1,398 行，覆盖禁止、允许、必须和退补。SDK 不判定开市日期，不承诺历史覆盖，也不发送申赎指令或计算结算金额。

## 从份额定位到清单

先从[基金目录](funds.md)按目标日期和可知时间定位份额，再用 `candidate.Instrument(venue)` 取二级市场工具。也可以传入已独立核实的 `model.InstrumentID`。市场须为 `CN`，资产须为 `model.AssetETF`。不要把份额代码、申赎代码或拟合指数代码代入 ETF 交易代码。代码按字符串比对，保留前导零。

```go
q := pcf.Query{
    ETF: instrument, Day: expectedDay, Format: pcf.SSEXML,
    Input: file, // 调用方已获权并打开的 io.Reader
}
basket, err := pcf.Read(ctx, q)
if err != nil {
    var at *pcf.Error
    if errors.As(err, &at) {
        fmt.Println(at.Line, at.Component, at.Field, at.Problem)
    }
    return err
}
fmt.Println(basket.Day, basket.EstimatedCash, basket.Previous.Day, basket.Previous.Cash)
```

也可 `pcf.Register(client, "own-pcf")`，再用 `guanchao.Query(ctx, client, pcf.Endpoint(), guanchao.Selection{Source: "own-pcf", Method: model.MethodFile}, q)`。端点为 `etf.basket`，粒度为 `day`。一次查询消费一份输入，调用方负责关闭文件，重读前须重开或复位。成功时只返回一个篮子，来源覆盖仅指该业务日。整份清单错误时无可用记录，不静默更换格式、来源或交易日。

## 免注册核对交易所公告

从[上交所清单](https://www.sse.com.cn/disclosure/fund/etflist/)或[深交所 ETF 公告](https://www.szse.cn/disclosure/fund/etf/index.html)选择已核实的交易代码和业务日，手动下载一份 XML。先查[上交所条件](sources/access.md#s14)、[深交所条件](sources/access.md#s15)和对应基金的披露约定。仅限本人有权用于个人非商业研究的文件。下面两个日期是实测日期，页面可能已经滚动，须改成自己核实的日期。

```sh
CGO_ENABLED=0 GOWORK=off go run ./examples/pcf -research -symbol 510300.SH -day 2026-12-30 < sh.xml
CGO_ENABLED=0 GOWORK=off go run ./examples/pcf -research -symbol 159949.SZ -day 2026-12-29 < sz.xml
```

[示例](../examples/pcf/exchange.go)默认从标准输入读取一份清单，只输出来源、方式、两期日期、行数和各类替代数量。深市另列仅揭示行数和虚拟券数，这两项已包含在总数内。比如“禁止 0”表示禁止替代的行数为零。无参数时仍演示自编输入。`-research` 表示本人已经核对文件来源和用途，单独指定它不会联网。

程序里按场所注册对应的内置文件路径。沪市使用 `pcf.SSESource` 和 `pcf.SSEXML`，下例为深市。

```go
c := guanchao.NewClient()
if err := pcf.RegisterExchangeFile(c, pcf.SZSESource); err != nil {
    return err
}
sel := guanchao.Selection{
    Source: pcf.SZSESource, Method: model.MethodFile, Use: admission.PersonalResearch,
}
q := pcf.Query{
    ETF: instrument, Day: expectedDay, Format: pcf.SZSE10,
    SZRoot: "PCFFile", Input: file,
}
r, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, q)
if err != nil {
    return err
}
basket := r.Records[0].Value
```

按[内置准入清单](sources/admission.md)逐一核对来源、用途、方式和场所。适配器另在读取前核对所选文件格式，沪市管理人定义文件和文本公告继续走自备输入。解析时再核 XML 结构、交易代码和业务日。无法鉴定发布者、还原历史版次或证明文档为当天最终版。

## 直读单份公开公告

先核实所选交易代码、业务日和该基金的披露条件。限[上交所](sources/access.md#s14)或[深交所](sources/access.md#s15)向公众提供、本人有权用于个人非商业研究的申赎清单。两所网站声明第三项列明非商业浏览、下载条件。这里仅由本人发起单次下载，在本机内存中核对。不要定时或批量采集、建库、转发或向他人提供查询服务。网站下载条件没有说明通用程序接口授权、调用配额或历史可用范围。

示例显式指定 `-online` 和 `-research` 后才发请求，忽略标准输入。下例的历史日期已通过深市文件核对。沪市改用 `.SH` 及当前公告的业务日。

```sh
CGO_ENABLED=0 GOWORK=off go run ./examples/pcf -online -research -symbol 159919.SZ -day 2024-08-23
```

程序中用 `NewExchangeClient` 选择一个来源。交易所直读和本地文件共用 `etf.basket` 的结果类型，使用不同的请求类型、取得方式和准入声明。以下代码中 `instrument` 须为深市 ETF，`expectedDay` 为独立核实的 `model.Date`。

```go
source := pcf.SZSESource
c, err := pcf.NewExchangeClient(source)
if err != nil {
    return err
}
sel := guanchao.Selection{
    Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch,
}
q := pcf.ExchangeQuery{ETF: instrument, Day: expectedDay}
r, err := guanchao.Query(ctx, c, pcf.ExchangeEndpoint(), sel, q)
if err != nil {
    return err
}
basket := r.Records[0].Value
```

| 来源和代码范围 | 文件选择及核验 |
| --- | --- |
| `pcf.SSESource` · XSHG · 5 开头的六位交易代码 | `query.sse.com.cn` 按代码提供当前 XML 公告。预期日仅用于核验 `TradingDay`。日期不符时返回 `model.ErrData`，可用 `errors.As` 定位到 `*pcf.Error` 的 `TradingDay` 字段。上交所栏目写明交易日 08:30 披露，和证通云盘发布信息不一致时以后者为准。此处只读网站版本。 |
| `pcf.SZSESource` · XSHE · 15 开头的六位交易代码 | `reportdocs.static.szse.cn` 按代码和预期业务日定位 `pcf_代码_YYYYMMDD.xml`。固定根名 `PCFFile`，另核命名空间、版本、场所、交易代码及文件内部日期。不读取公告索引、不回溯其他日期。 |

[客户端](../pcf/online.go)构造时不联网。每次查询使用专用无代理传输发送一次 HTTPS GET，不读取账号、Cookie 或环境代理，不发送浏览器来源头，不跟随重定向、不重试、不缓存。每个客户端最多一项在途 HTTP 请求，两次发送至少间隔一秒。该间隔是本地约束。单次 HTTP 预算为 30 秒，可用上下文缩短。成功后 `Meta.Collected` 记录取得响应的时刻，业务日以核对过的清单为准。

HTTP 401 或 403 返回 `model.ErrUnauthorized`，429 返回 `model.ErrRateLimited`，404 返回 `model.ErrNotCovered`，仅表示本次地址没有提供文件。重定向、部分响应及不符合要求的文件类型返回 `model.ErrProtocol`。只接收 200 且类型为 XML 或二进制附件的响应，再按本页的文件规则整份验证。请求失败或文件不符均不返回可用篮子。拒绝或限流时停止调用，不变更主机、身份或来源重试。

## 易方达深证 100 历史档案

在[易方达 159901 产品页](https://www.efunds.com.cn/fund/159901.shtml)打开「场内申赎清单」，选定日期并核对公告日期、上期交易日及基金代码。对照「成份股信息」，从「下载文件」取得该日原件的公开链接。仅限[本人有权进行的非商业研究](sources/access.md#efunds100)。下面是已核对的日期和该日[公开文本](https://cdn.efunds.com.cn/owch/data/pcf_etf/159901/ETF100EFundBulletin20060526_159901_1.txt)。

```sh
CGO_ENABLED=0 GOWORK=off go run ./examples/pcf -online -research \
  -symbol 159901.SZ -day 2006-05-26 \
  -efunds-url 'https://cdn.efunds.com.cn/owch/data/pcf_etf/159901/ETF100EFundBulletin20060526_159901_1.txt'
```

```go
client, err := pcf.NewEFundsClient()
if err != nil {
    return err
}
sel := guanchao.Selection{
    Source: pcf.EFundsSource, Method: model.MethodOnline, Use: admission.PersonalResearch,
}
q := pcf.EFundsQuery{ETF: instrument, Day: expectedDay, BulletinURL: publishedURL}
r, err := guanchao.Query(ctx, client, pcf.EFundsEndpoint(), sel, q)
if err != nil {
    return err
}
basket := r.Records[0].Value
```

客户端只接受管理人该产品的 HTTPS 原件路径，文件名中的日期须与预期日相同，后缀限 `_159901_1.txt`。不解析网页，不遍历文件名，不接收其他主机、签名参数或跳转。与交易所路径一样，一次仅取一份，不带账号或浏览器身份，不重试。HTTP 成功后仍校验文件头、交易日和产品。无此档案的交易日不保证可读。不要从本例倒推其他日期、版次或产品。

离线时把原件作为 `pcf.Query.Input`，指定 `Format: pcf.EFunds100`，传给 `pcf.Read`。默认按 GBK 解码，自己合法转码的文件须明确指定 `Encoding`。格式由 `[ETF100]`、`Version=null`、竖线分隔的八列和末尾竖线共同识别。`TAGTAG` 与 `ENDENDEND` 分隔头部和成分。`RecordNum` 为总行数，`FundID` 为基金代码，`EstimateCashComponent` 与 `CashComponent` 分属业务日和上期。`null` 是原文字段，不能当作零、正式版本号或不限额。

| 原件列序 | 官网字段 | `Component.Fields` 别名与处理 |
| --- | --- | --- |
| 1、2 | 证券代码、证券简称 | `UnderlyingSecurityID`、`UnderlyingSymbol`。保留前导零与内部空格 |
| 3、4 | 股票数量、现金替代标志 | `ComponentShare`、`SubstituteFlag`。股数与标记分开，必须替代的数量可以为空 |
| 5 | 申购溢价比例 | `PremiumRatio`。小数比率，官网以百分数展示。只适用于允许替代 |
| 6、7 | 申购替代金额、赎回替代金额 | `CreationCashSubstitute`、`RedemptionCashSubstitute`。必须替代时分别以元读取，保留三位小数，不相互代填 |
| 8 | 挂牌市场 | `UnderlyingSecurityIDSource`。保留原列和 `MarketID`，不推断场所或虚拟券。`Physical` 和 `ShenzhenCount` 留空 |

### 禁止现金替代实测

2026-12-30 在管理人官网核对 2006-05-26 的历史清单，上期日为 2006-05-25。[当期招募说明书第八章](https://finance.sina.com.cn/fund/jjgg/20060217/08042350691.shtml)定义三类替代规则。[管理人调整公告](https://finance.sina.com.cn/fund/jjgg/20060605/00002623191.shtml)自 6 月 8 日起执行，不倒推到 5 月。

- 原件与官网展示逐行对照。100 个代码不重复且顺序一致，**禁止 84、允许 10、必须 6**。数量、申购溢价与申赎两方向金额对应。网页折叠连续普通空格，49 行名称的空格显示不同，按网页显示规则核对后一致。SDK 保留原列。
- Pure Go 离线读入同一原件，另用独立分列和有理数运算对照。21 个头部字段、100 行 × 8 列原文全部相符。申赎单位、现金比例、两期现金、两项净值、数量、溢价和双向金额的数值与适用单位相符。挂牌市场全空，未套用新版深市默认值。直连示例单独核得日期和相同分类计数，两次只算一份。
- 这是管理人公开的历史档案。[深交所历史接口规范第 4.2.1 节](https://www.szse.cn/www/marketServices/technicalservice/history/P020180328468173970836.pdf#page=14)列举多种清单布局。不能将 `Version=null` 认作交易所 2.0，或认定存档字节就是 2006 年当日传送版本。核对只覆盖该档案及其所述业务日。

## 格式与来源边界

| Format | 场所和规范 | 识别约束 |
| --- | --- | --- |
| `pcf.SSE21` | XSHG，[上交所 IS118 基金公司卷 2.4](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf) §2.3.4.3 | 2.1 版公告文件。逐行键值头、`TAGTAG`、竖线分列、`ENDENDEND`。支持 CRLF 或 LF，默认 UTF-8，明确知道旧文件编码时可指定 `Encoding: table.GBK` 或 `table.GB18030`。 |
| `pcf.SSEXML` | XSHG，同一规范 §2.3.4.4 及附录一、二、五 | 公告根 `SSEPortfolioCompositionFile`，成分在 `ComponentList/Component`。[管理人公告](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2025-11-24/510010_20251124_7OFP.pdf)中的 3.0 指技术实施指南版次。沪市两种公告格式均拒绝额外的 `Version` 声明。 |
| `pcf.SSEDefinitionXML` | XSHG，[同一规范 §2.3.3.2 表 5](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=21)及[附录二](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=44) | 管理人定义文件，根 `ETFDefinition`，成分在 `ComponentList/Component`。必填的 `Version` 是当日传递序号，详见下文。 |
| `pcf.SZSE10` | XSHE，[深交所基金公司数据接口规范 Ver1.31](https://www.szse.cn/marketServices/technicalservice/interface/P020260918540945321375.pdf#page=19) §4.2.3 | 深交所格式 PCF，`Version=1.0`、`SecurityIDSource=102`，命名空间 `http://ts.szse.cn/Fund`，成分在 `Components/Component`。第 7 项明确命名空间。调用方须依据同版 schema 或另一份已核实的同版正式清单指定根元素本地名 `q.SZRoot`，不可从待验输入反填。下文两份深市原件均为 `PCFFile`。 |
| `pcf.EFunds100` | XSHE，[易方达 159901 档案](#易方达深证-100-历史档案) | `[ETF100]` 八列文本，按管理人原件解读。默认 GBK，不能套用 XML 版本及市场码 |

只核对下列业务字段及结构，不执行完整 XSD、固定宽度或产品交易规则校验。XML 只读 UTF-8、同一命名空间的平级标量字段和单张成分表。要求字段名大小写一致，拒绝重复字段、嵌套扩展和文档类型声明。XML 属性仅接受命名空间声明和 XML Schema 实例命名空间中的 `schemaLocation`、`noNamespaceSchemaLocation`，不会访问外部 schema。其他属性（如根上的版本声明、金额上的币种）返回 `Field=attribute`，定位到所属起始标签行及成分序号。上限为单文件 16 MiB，2.1 版单行使用 Go Scanner 默认上限（约 64 KiB），最多 999 条成分。XML 最多 9,999 条成分。其他定义文件、确认文件、IOPV、中国结算或其他交易所格式、网页展示表、压缩包和旧版深市市场码不在范围内。

### 沪市管理人定义文件

收到管理人披露的 `etfd_…xml` 时，先独立核实产品、交易日与结构，在上例中指定 `Format: pcf.SSEDefinitionXML`。定义文件与 XML 公告的根名及版本字段不同，不能互换。`Header["Version"]` 保留原文，按最多 8 位的正整数校验。表 5 规定同日传递从 1 开始递增，可跳号。单份文件不能证明它是最早、最终或已获交易所确认的版本。跨文件比较须限定同一产品、同一交易日，按数值排序并另核披露时间。

此格式用于篮子对账，不验证管理人报送资格或完整上传条件。要求提供 `TradingDay` 和 `PreTradingDay`，不从文件名猜日期。保留表 5 已启用的业务字段，包括现金分红、指数、申赎开关、各类限额和成分国际代码。没有专门结果字段的值可从 `Header`、`Fields` 取原文本。

申赎账户 `InvestorAccountID` 和交易单元 `PBUID` 可预先从对账副本移除。若提供，检查单层、非空且不重复，跳过身份文本，不写入结果或错误信息。单账户申赎限额是产品约束，仍须保留。未识别、未启用或放错层级的字段会使整份定义文件失败，定位到行和成分序号，字段记为 `field`。输入原件由调用方保管，禁止把原件、身份信息或裸字段映射写入公共日志。

### 沪市 XML 字段何时出现

[IS118 基金公司卷 2.4 第 2.3.2.4 节第（2）项，正文第 7 页](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=12)要求空字段省略标签。以可选的 `PreCashComponent` 为例，省略时 `Previous.Cash.Number` 为空，明示 `0.000` 时保留数值零及三位小数。自闭合、空文本或只有空白的标量标签均报错。

- [第 2.3.4.4 节表 9，正文第 31 页](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=36)列出未启用的头部字段 `AllCashFlag`、`AllCashAmount`、`AllCashPremiumRate`、`AllCashDiscountRate`、`RTGSFlag` 和成分字段 `BuyorSelltoOpen`，填零也不能出现。
- [第 2.3.3.2 节表 5，正文第 20–21 页](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=25)说明表 9 对应的成分字段条件。标志 `0`、`2` 省略 `CreationPremiumRate` 和 `RedemptionDiscountRate`。标志 `0` 或模式 `1` 下标志 `1` 且市场 `101` 的成分，省略 `SubstitutionCashAmount`。

两种沪市 XML 都校验空标量和成分字段适用条件，违反时返回 `model.ErrData`。公告未启用的字段也属此类。定义文件另按表 5 限定字段集合，包含未启用字段（如 `LastTenMinuteRedemptionLimit`）时返回 `model.ErrParse`。`*pcf.Error` 给出字段、起始行和成分序号，头部的序号为 0。空标签属于映射的业务字段时，`Field` 保留原别名。未知扩展的空标签统一返回 `Field=field`，避免在错误文本和 JSON 中披露私有标签名。没有可用的部分篮子。

## 对照原字段

`Header` 和每行 `Fields` 保留业务字段名及原文本。沪市公告和深市 PCF 还保留未知标量扩展，请在传入前排除无权处理的信息。XML 文本已经过实体解码及换行规范化，文件核对仍需原件。2.1 版成分无列名，按顺序使用下表中的沪市 XML 成分别名，第九、十列用 `BuyorSelltoOpen`、`Reserved`，额外列从 `Extra11` 开始。即使尾列为空也要保留对应分隔符。

| 结果 | 沪市 2.1 | 沪市 XML | 深市 XML |
| --- | --- | --- | --- |
| ETF 交易代码 | Fundid1 | FundInstrumentID | SecurityID |
| DeclaredCount | Recordnum | RecordNumber | TotalRecordNum |
| ShenzhenCount | 无 | 无 | RecordNum |
| EstimatedCash | EstimateCashComponent | EstimatedCashComponent | EstimateCashComponent |
| Previous.Cash | CashComponent | PreCashComponent | CashComponent |
| Code、Name | 第 1、2 列 | InstrumentID、InstrumentName | UnderlyingSecurityID、UnderlyingSymbol |
| Quantity、Flag | 第 3、4 列 | Quantity、SubstitutionFlag | ComponentShare、SubstituteFlag |
| Premium、Discount | 第 5、6 列 | CreationPremiumRate、RedemptionDiscountRate | PremiumRatio、DiscountRatio |
| Cash | 第 7 列 | SubstitutionCashAmount | 分列见下 |
| CreationCash、RedemptionCash | 无 | 无 | CreationCashSubstitute、RedemptionCashSubstitute |
| MarketID | 第 8 列，规范中未启用 | UnderlyingSecurityID | UnderlyingSecurityIDSource |

- 五种格式均用 `TradingDay` 作为业务日，须等于独立指定的 `q.Day`。日期按 `YYYYMMDD` 读取。`CreationRedemptionUnit` 是正整数基金份额，`EstimatedCash` 属于业务日。
- `Previous.Day` 取 `PreTradingDay`，须早于业务日。按该日保留 `NAVperCU`、`NAV` 和现金差额，深市可为 T-X。绝不按日历倒推或将上期净值当作实时值。沪市 XML 允许缺少上期每篮子净值或现金差额。
- 申赎单位净值、每份净值、现金项按人民币元读取。`MaxCashRatio`、溢价及折价均为小数比率，0.025 表示 2.5%。金额、份额和比率使用 `model.Value`，缺项的 `Number` 为空，明确披露的零保留数值和精度。成分数量为原文十进制数，单位依证券类型确定，例如股票用股，沪市债券按千元面额，不能统一视作手。
- 沪深 XML 的市场码 101、102、103、106 分别映射 XSHG、XSHE、XHKG、BJSE。105、9999 保留原码且场所留空。XML 按市场原码与成分代码共同查重。沪市 2.1 的第八列尚未启用，即使填了数字也只保留在 `Fields["UnderlyingSecurityID"]`。`MarketID` 和 `Venue` 均留空，同码成分一律报重复。
- 深市 XML 的总数和深市行数分别核对，都包含深市虚拟券 159900（`Virtual`）。其规则须为必须现金替代。实物对价标记 `PhysicalCreationRedemption` 取 Y/N，省略时深市默认为是，其他市场为否。`Physical=false` 的披露行不能据此认定实际申赎对价。

## 现金替代标记

| 格式 | 原始 Flag 与 Rule |
| --- | --- |
| 沪市 2.1 | 0 禁止，1 允许，2 必须。3、5、7 为退补，4、6、8 为必须，分别适用于深京、现金申赎、港市的对应行。 |
| 沪市 XML | 0 禁止，2 必须。1 按 `CreationRedemptionMechanism` 和成分市场再区分。模式 1 的沪市成分为允许，其他支持的市场为退补。模式 0 为现金申赎，标记 1 为退补。模式 3 仅处理 105 的禁止替代。预留模式 2 报错。 |
| 深市 XML | 0 禁止，1 允许，2 必须。另看 `Physical`，不套用沪市退补规则。标记 2 分开读取申购与赎回金额，数量可缺。 |
| 易方达深证 100 历史文本 | 0 禁止，1 允许，2 必须。禁止行不填溢价和替代金额。数量、溢价、申赎金额按[原始列](#易方达深证-100-历史档案)分别处理。 |

`Forbidden` 表示禁止现金替代，`Allowed` 表示可按相应申购条件替代，不代表赎回也能任意用现金。`Required` 和 `Refund` 分别表示必须现金替代和后续退补。沪市允许和退补均核对溢折价比例，退补和必须替代核对单一替代金额。深市允许替代核对申购溢价，折价若披露则另存。每行仍须结合原标记和产品说明使用。

## 错误定位和验收

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/pcf` 查看[合成示例](../examples/pcf/main.go)。示例的第二个成分改成未知标记后，返回 `*pcf.Error`，`Line=15`、`Component=2`、`Field=SubstitutionFlag`。用 `errors.As` 提取位置，`UnknownFlag()` 只供本地核对原码，切勿直接记录到日志。结构截断可用 `errors.Is(err, model.ErrParse)` 识别，未知标记、错日、重复项和申报数不符归为 `model.ErrData`。

`CGO_ENABLED=0 GOWORK=off go test ./pcf ./examples/pcf` 覆盖[沪市公告和深市 PCF](../pcf/pcf_test.go)、[沪市定义文件](../pcf/definition_test.go)和[易方达八列档案](../pcf/efunds_test.go)共五种合成输入，包含同一篮子中的禁止与允许、跨市场同码、深市虚拟券及双重计数、跨日金额、空值与零、尾列截断、错版本、错误定位、私人字段隔离和客户端。通用读取器测试使用合成根名，交易所路径另用固定的 `PCFFile`。[直读测试](../pcf/online_test.go)用内存传输核查请求次数和目标、用途、日期、跳转、拒权、限流及异常 XML，不访问交易所。

### 管理人正式清单抽查

按[《公开募集证券投资基金信息披露管理办法》第三、三十二条](https://www.csrc.gov.cn/csrc/c106256/c1653985/content.shtml)和下列产品合同中关于清单披露、存放与查阅的约定，仅通过华安基金正式披露页的文件下载入口取得单份副本，在本地作非商业核对。页面默认日期会滚动。仓库仅记录核对方法和脱敏结果，不收录原件、身份信息或成分明细。此范围不涵盖批量采集、转售、再分发或接入后台接口。管理人自备文件不挂到交易所来源下。

| 产品与披露依据 | 业务日 / 上期日 | 结构与逐行核对结果 |
| --- | --- | --- |
| [588470 清单页](https://www.huaan.com.cn/etf/588470/sgshqd.jsp) · [基金合同](https://www.huaan.com.cn/upload2010/2026/04/28/005621349_7bb74c2c-3d09-302e-9fad-1b6463c37bc1.pdf) | 2026-12-18 / 12-17 | `ETFDefinition` 传递序号 1、模式 1。50 行中，101 市场允许 24、必须 5，102 市场退补 21。 |
| [159649 清单页](https://www.huaan.com.cn/etf/159649/sgshqd.jsp) · [基金合同](https://www.huaan.com.cn/upload2010/2022/09/22/091057415_0_08639aa7-a7f9-3e59-a380-24df6e514483.pdf) | 2026-12-25 / 12-24 | `PCFFile` 1.0。26 行均为必须替代，102 市场 1 行、9999 市场 25 行。 |
| [159949 清单页](https://www.huaan.com.cn/etf/159949/sgshqd.jsp) · [基金合同](https://www.huaan.com.cn/upload2010/2025/03/19/094854758_65671cdd-915d-3a01-bfd9-2ab0bf766e17.pdf) | 2026-12-29 / 12-28 | `PCFFile` 1.0。50 行均为 102 市场，允许 46、必须 4。 |

先用 159649 确认根名和命名空间，再固定 `SZRoot: "PCFFile"` 读取 159949。两份原件相符，同版完整 XSD 尚未核验。独立 Go 工程在禁止外网连接、`CGO_ENABLED=0` 下另行解码 XML，按十进制有理数对照申赎单位、上期两种净值、上期现金差额、当日预估现金及现金比例，核对原始业务字段、数量、市场、替代标志、溢折价、金额和行数。三份共 126 行相符，沪市返回结果未包含账户和交易单元，深市 76 行的实物对价默认值与场所映射相符。另与 588470 和 159949 同日网页核对日期、单位、净值、现金、比例和行数。

### 交易所正式公告抽查

[AKShare 的 fund_etf_pcf](https://github.com/akfamily/akshare/blob/519594a8a31018d8e0b1e378a6f47c1796843232/akshare/fund/fund_etf_pcf.py#L20-L141)给出了原始 XML 的披露渠道。其沪市入口按代码取最新文件，深市在近一年索引里选最大日期。[深市命名规则](https://www.szse.cn/www/marketServices/technicalservice/interface/P020250314749557875886.pdf#page=38)中的日期是交易日。这里用已知业务日核对文件内部日期，不调用网页索引，不从文件自身反填预期值，也不依赖 Python 或第三方行情估价。

2026-12-30 的四份沪市 `SSEPortfolioCompositionFile` 上期均为 12 月 29 日，申赎模式均为 1。独立 Go 程序在断网环境下从同一输入另行解码，逐个对照头部日期和申赎单位、现金、净值、比例、所有成分原字段和精确十进制数值。

| 发布入口 | 行数 | 允许 | 必须 | 退补 | 核对重点 |
| --- | ---: | ---: | ---: | ---: | --- |
| [510300](https://www.sse.com.cn/disclosure/fund/etflist/detail.shtml?etfClass=33&fundid=510300) · [管理人公告](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2025-11-22/510300_20251122_GI3V.pdf) | 300 | 167 | 28 | 105 | 原码 1 共 272 行。101 市场允许、102 市场退补，按原码直接计数会误判这 105 行 |
| [510050](https://www.sse.com.cn/disclosure/fund/etflist/detail.shtml?fundid=510050) | 50 | 48 | 2 | 0 | 本期未出现历史格式举例所示的禁止行 |
| [510180](https://www.sse.com.cn/disclosure/fund/etflist/detail.shtml?fundid=510180) | 180 | 158 | 22 | 0 | 均为 101 市场 |
| [511010 管理人公告](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2025-11-17/511010_20251117_1DPH.pdf) | 6 | 2 | 4 | 0 | 国债的数量单位不能按股票股数解释 |

深交所的 159649、159949 与管理人披露的对应日文件分别按 SHA-256 比对相同，76 行仅计一次。四份新文件增加 536 行。510300 和 159649 还分别通过内置交易所读取器及命令行核对，两个来源均未触发联网。只保留核对结论，无原件或成分明细。

### 直读实测

参考 [AKShare 1.21.3 的文件定位方式](https://github.com/akfamily/akshare/blob/399b5146075c9b8935a8910fa5038b7522a2a87a/akshare/fund/fund_etf_pcf.py#L102-L141)。验收时使用 Go 1.23.0、`CGO_ENABLED=0`。三份文件的预期业务日为 2026-12-30，上期日为 12-29，分别只发一次匿名请求。沪市两份返回二进制附件，深市返回 XML，均为 HTTP 200。在单跳传输中对同一响应做内存分流，用独立的 XML 结构解码，逐项核对身份、两期日期、申赎单位、净值、现金、比率、申报数量、每行原始字段、市场、证券数量、替代标志与金额。数值按精确有理数比对，未保存原件。

| 代码与产品依据 | 行数 | 禁止 | 允许 | 必须 | 退补 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 551500 · 易方达中证 AAA 科技创新公司债 ETF，2026-04-28 披露的更新招募说明书，申购赎回清单章节 | 251 | 0 | 213 | 0 | 38 |
| 511180 · 海富通上证投资级可转债及可交换债券 ETF，2026-10-22 披露的更新招募说明书，第 50–51 页 | 84 | 0 | 84 | 0 | 0 |
| 159919 · 嘉实沪深 300 ETF，深交所 2019-10-17 关于开通申购赎回的通知 | 301 | 0 | 279 | 22 | 0 |

三份共 636 行全部相符。551500 的原始标志均为 `1`，按成分市场区分允许和退补。159919 的深市行数为 117，其中一行为虚拟券。上表统计披露行的替代规则，是否参与实物申赎另看 `Physical` 和 `Virtual`。

另据[嘉实清单查询页](https://www.jsfund.cn/Services/cn/jsp/pcf/index.jsp?SiteID=1&fundcode=159919)曾列的日期，用上文命令行示例直读深交所 159919 的 2024-08-23 文件。上期日 08-22，301 行中允许 275、必须 26，含仅揭示 186 行、虚拟券 1 行。只核实示例及该日期可读，未做第二次独立解码，不计入 10 份逐行核对的样本。

上述 XML 均未出现 `0`。[管理人历史文本](#禁止现金替代实测)另有真实禁止行。不能用必须替代、退补、停牌状态或技术规范中的示例推断禁止。沪市 2.1 文本公告仍只有合成回放证据。

另有一类可能的实样。[上交所 IS118 附录一](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=42)的 F124 及[深市 PCF 规范注 8](https://www.szse.cn/marketServices/technicalservice/interface/P020260918540945321375.pdf#page=19)规定跨银行间实物申赎债券采用市场码 105 和禁止标志 0。须先确认实际启用该模式的产品和日期。基金投资银行间债券不等于采用实物对价。比如 [159649](https://www.huaan.com.cn/upload2010/2025/06/27/011818826_fe4e7e7b-2061-3911-b838-023d63685870.pdf#page=46) 的本次原件仅见必须替代。

### 历史披露中的禁止替代

[2006 年 5 月的同期报道](https://finance.sina.com.cn/fund/jjdt/20060529/08322604627.shtml)提到 5 月 26 日的深证 100 ETF 清单中有禁止行。按现行公开文件名取 159901 当日 XML 返回 HTTP 404。[2013 年的文件名变更通知](https://www.szse.cn/www/disclosure/notice/general/t20130128_501070.html)说明早期面向会员的传送文件使用 `.PCF` 扩展名。[易方达同日原件](#禁止现金替代实测)已从管理人官网取得并核对。交易所的 404 只说明现行地址未提供这份 XML，不能据此推断当年未公布清单或原件已不存在。

华夏上证 50ETF 的两份更新招募说明书中，申购赎回清单表均标作格式举例。按披露的中文标记逐行核过，禁止、允许、必须三类不能混用。

| 对应数据日 | 禁止 / 允许 / 必须 | 可以核实的范围 |
| --- | --- | --- |
| [2006-06-30](https://pdf.dfcfw.com/pdf/H2_AN201903071303599718_1.pdf#page=30) | 42 / 3 / 5 | [更新说明](https://finance.sina.com.cn/stock/t/20060810/0343850649.shtml)给出取数日期。两段日期相同，不能据此确定上期交易日 |
| [2006-12-29](https://pdf.dfcfw.com/pdf/H2_AN201903071303599620_1.pdf#page=33) | 43 / 0 / 7 | [同期摘要](https://pdf.dfcfw.com/pdf/H22_AN201202270004187562_1.pdf#page=12)说明按该日数据更新。上日 12 月 28 日与当日分列，表头现金替代比例上限不代表存在允许行 |

[上交所 IS118 附录五](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=48)列出禁止标志的双向约束。[国泰基金实施公告](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2025-11-10/516110_20251110_9T5J.pdf#page=2)说明部分标为允许的沪市成分在赎回时同样不允许现金替代。不能把单侧操作限制当成一条标志为 0 的记录。

以上历史样例只核对披露表，未取得对应业务日发布的正式清单及版次。不能把中文标记改写成现行数字代码后充作原件。这 100 行不计入上面的 XML 样本。可从[管理人正式清单](https://www.chinaamc.com/jgb/zszq/etfssqd/?fundcode=510050&type=new)按日期查找，另核版本、上期日期、申赎代码与二级市场代码。历史文件的实际留存范围待核。

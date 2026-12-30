# 离线核对 ETF 申购赎回清单

`pcf` 离线读取一只 ETF、一个业务日、一个最小申赎单位的清单。已抽查沪深三份管理人正式 XML 清单。真实样本覆盖允许、必须和退补，**禁止替代行仍待实证**。不提供清单下载、历史覆盖承诺、交易日认定、申赎指令或结算金额计算。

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

## 格式与来源边界

| Format | 场所和规范 | 识别约束 |
| --- | --- | --- |
| `pcf.SSE21` | XSHG，[上交所 IS118 基金公司卷 2.4](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf) §2.3.4.3 | 2.1 版公告文件。逐行键值头、`TAGTAG`、竖线分列、`ENDENDEND`。支持 CRLF 或 LF，默认 UTF-8，明确知道旧文件编码时可指定 `Encoding: table.GBK` 或 `table.GB18030`。 |
| `pcf.SSEXML` | XSHG，同一规范 §2.3.4.4 及附录一、二、五 | 公告根 `SSEPortfolioCompositionFile`，成分在 `ComponentList/Component`。[管理人公告](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2025-11-24/510010_20251124_7OFP.pdf)中的 3.0 指技术实施指南版次。沪市两种公告格式均拒绝额外的 `Version` 声明。 |
| `pcf.SSEDefinitionXML` | XSHG，[同一规范 §2.3.3.2 表 5](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=21)及[附录二](https://www.sse.com.cn/services/tradingtech/development/c/10806436/files/cd45f499d9f4468bab7e5c29dfc940da.pdf#page=44) | 管理人定义文件，根 `ETFDefinition`，成分在 `ComponentList/Component`。必填的 `Version` 是当日传递序号，详见下文。 |
| `pcf.SZSE10` | XSHE，[深交所基金公司数据接口规范 Ver1.31](https://www.szse.cn/marketServices/technicalservice/interface/P020260918540945321375.pdf#page=19) §4.2.3 | 深交所格式 PCF，`Version=1.0`、`SecurityIDSource=102`，命名空间 `http://ts.szse.cn/Fund`，成分在 `Components/Component`。第 7 项明确命名空间。调用方须依据同版 schema 或另一份已核实的同版正式清单指定根元素本地名 `q.SZRoot`，不可从待验输入反填。下文两份深市原件均为 `PCFFile`。 |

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

- 四种格式均用 `TradingDay` 作为业务日，须等于独立指定的 `q.Day`。日期按 `YYYYMMDD` 读取。`CreationRedemptionUnit` 是正整数基金份额，`EstimatedCash` 属于业务日。
- `Previous.Day` 取 `PreTradingDay`，须早于业务日。按该日保留 `NAVperCU`、`NAV` 和现金差额，深市可为 T-X。绝不按日历倒推或将上期净值当作实时值。沪市 XML 允许缺少上期每篮子净值或现金差额。
- 申赎单位净值、每份净值、现金项按人民币元读取。`MaxCashRatio`、溢价及折价均为小数比率，0.025 表示 2.5%。金额、份额和比率使用 `model.Value`，缺项的 `Number` 为空，明确披露的零保留数值和精度。成分数量为原文十进制数，单位依证券类型确定，例如股票用股，沪市债券按千元面额，不能统一视作手。
- 沪深 XML 的市场码 101、102、103、106 分别映射 XSHG、XSHE、XHKG、BJSE。105、9999 保留原码且场所留空。XML 按市场原码与成分代码共同查重。沪市 2.1 的第八列尚未启用，即使填了数字也只保留在 `Fields["UnderlyingSecurityID"]`。`MarketID` 和 `Venue` 均留空，同码成分一律报重复。
- 深市总数和深市行数分别核对，都包含深市虚拟券 159900（`Virtual`）。其规则须为必须现金替代。实物对价标记 `PhysicalCreationRedemption` 取 Y/N，省略时深市默认为是，其他市场为否。`Physical=false` 的披露行不能据此认定实际申赎对价。

## 现金替代标记

| 格式 | 原始 Flag 与 Rule |
| --- | --- |
| 沪市 2.1 | 0 禁止，1 允许，2 必须。3、5、7 为退补，4、6、8 为必须，分别适用于深京、现金申赎、港市的对应行。 |
| 沪市 XML | 0 禁止，2 必须。1 按 `CreationRedemptionMechanism` 和成分市场再区分。模式 1 的沪市成分为允许，其他支持的市场为退补。模式 0 为现金申赎，标记 1 为退补。模式 3 仅处理 105 的禁止替代。预留模式 2 报错。 |
| 深市 XML | 0 禁止，1 允许，2 必须。另看 `Physical`，不套用沪市退补规则。标记 2 分开读取申购与赎回金额，数量可缺。 |

`Forbidden` 表示禁止现金替代，`Allowed` 表示可按相应申购条件替代，不代表赎回也能任意用现金。`Required` 和 `Refund` 分别表示必须现金替代和后续退补。沪市允许和退补均核对溢折价比例，退补和必须替代核对单一替代金额。深市允许替代核对申购溢价，折价若披露则另存。每行仍须结合原标记和产品说明使用。

## 错误定位和验收

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/pcf` 查看[合成示例](../examples/pcf/main.go)。示例的第二个成分改成未知标记后，返回 `*pcf.Error`，`Line=15`、`Component=2`、`Field=SubstitutionFlag`。用 `errors.As` 提取位置，`UnknownFlag()` 只供本地核对原码，切勿直接记录到日志。结构截断可用 `errors.Is(err, model.ErrParse)` 识别，未知标记、错日、重复项和申报数不符归为 `model.ErrData`。

`CGO_ENABLED=0 GOWORK=off go test ./pcf` 覆盖[沪市公告和深市 PCF](../pcf/pcf_test.go)、[沪市定义文件](../pcf/definition_test.go)共四种合成输入，包含同一篮子中的禁止与允许、跨市场同码、深市虚拟券及双重计数、跨日金额、空值与零、尾列截断、错版本、错误定位、私人字段隔离和客户端。深市测试根名仅为合成输入约定。

### 管理人正式清单抽查

按[《公开募集证券投资基金信息披露管理办法》第三、三十二条](https://www.csrc.gov.cn/csrc/c106256/c1653985/content.shtml)和下列产品合同中关于清单披露、存放与查阅的约定，仅通过华安基金正式披露页的文件下载入口取得单份副本，在本地作非商业核对。页面默认日期会滚动。仓库仅记录核对方法和脱敏结果，不收录原件、身份信息或成分明细。此范围不涵盖批量采集、转售、再分发或接入后台接口。[上交所](sources/access.md#s14)与[深交所](sources/access.md#s15)内置 PCF 路径保持待核。

| 产品与披露依据 | 业务日 / 上期日 | 结构与逐行核对结果 |
| --- | --- | --- |
| [588470 清单页](https://www.huaan.com.cn/etf/588470/sgshqd.jsp) · [基金合同](https://www.huaan.com.cn/upload2010/2026/04/28/005621349_7bb74c2c-3d09-302e-9fad-1b6463c37bc1.pdf) | 2026-12-18 / 12-17 | `ETFDefinition` 传递序号 1、模式 1。50 行中，101 市场允许 24、必须 5，102 市场退补 21。 |
| [159649 清单页](https://www.huaan.com.cn/etf/159649/sgshqd.jsp) · [基金合同](https://www.huaan.com.cn/upload2010/2022/09/22/091057415_0_08639aa7-a7f9-3e59-a380-24df6e514483.pdf) | 2026-12-25 / 12-24 | `PCFFile` 1.0。26 行均为必须替代，102 市场 1 行、9999 市场 25 行。 |
| [159949 清单页](https://www.huaan.com.cn/etf/159949/sgshqd.jsp) · [基金合同](https://www.huaan.com.cn/upload2010/2025/03/19/094854758_65671cdd-915d-3a01-bfd9-2ab0bf766e17.pdf) | 2026-12-29 / 12-28 | `PCFFile` 1.0。50 行均为 102 市场，允许 46、必须 4。 |

先用 159649 确认根名和命名空间，再固定 `SZRoot: "PCFFile"` 读取 159949。两份原件相符，同版完整 XSD 尚未核验。独立 Go 工程在禁止外网连接、`CGO_ENABLED=0` 下另行解码 XML，按十进制有理数对照申赎单位、上期两种净值、上期现金差额、当日预估现金及现金比例，核对原始业务字段、数量、市场、替代标志、溢折价、金额和行数。三份共 126 行相符，沪市返回结果未包含账户和交易单元，深市 76 行的实物对价默认值与场所映射相符。另与 588470 和 159949 同日网页核对日期、单位、净值、现金、比例和行数。

上述原件均未出现 `0`。仍需取得有权使用且含禁止现金替代成分的正式清单，按同一场所的定义对照已核实的允许行。不能用必须替代、退补、停牌状态或技术规范中的示例推断禁止。沪市两种公告格式目前仅有合成回放证据。

### 历史披露中的禁止替代

华夏上证 50ETF 的两份更新招募说明书中，申购赎回清单表均标作格式举例。按披露的中文标记逐行核过，禁止、允许、必须三类不能混用。

| 对应数据日 | 禁止 / 允许 / 必须 | 可以核实的范围 |
| --- | --- | --- |
| [2006-06-30](https://pdf.dfcfw.com/pdf/H2_AN201903071303599718_1.pdf#page=30) | 42 / 3 / 5 | [更新说明](https://finance.sina.com.cn/stock/t/20060810/0343850649.shtml)给出取数日期。两段日期相同，不能据此确定上期交易日 |
| [2006-12-29](https://pdf.dfcfw.com/pdf/H2_AN201903071303599620_1.pdf#page=33) | 43 / 0 / 7 | [同期摘要](https://pdf.dfcfw.com/pdf/H22_AN201202270004187562_1.pdf#page=12)说明按该日数据更新。上日 12 月 28 日与当日分列，表头现金替代比例上限不代表存在允许行 |

以上只核对披露表，未取得对应业务日发布的正式清单及版次。不能把中文标记改写成现行数字代码后充作原件。这 100 行不计入上面的 XML 样本。可从[管理人正式清单](https://www.chinaamc.com/jgb/zszq/etfssqd/?fundcode=510050&type=new)按日期查找，另核版本、上期日期、申赎代码与二级市场代码。历史文件的实际留存范围待核。

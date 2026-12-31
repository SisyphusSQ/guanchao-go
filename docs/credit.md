# 社融、人民币贷款与货币供应量

相对 v0.1.0，月表新增 `credit.M1`，沿用 `credit.MoneyEndpoint()`。2025 年起修订的 M1 和按新口径追溯的早期月份须与原报分开指定 `Edition`。已有权使用完整 JSON 时可[读取 ChinaData 月度快照](sources/chinadata.md#chinadata)，其五项在线路径均已暂停。需要在线取得全国年度公报，见[年度货币、社融与信贷](sources/nbs-credit.md#nbs-rss)。

[国家主要数据页](sources/nsdp.md)按月提供 M1、M2 最近两期的余额。两期各有自己的月末，前一期日期按主表说明推算。没有货币同比或社融增量时不要据此补值。

`CGO_ENABLED=0 go run ./examples/credit` 可运行[自编月报](../examples/credit/main.go)。一月社融增量从 10.50 亿元改为 10.49 亿元。第一次查询只能看见旧版，第二次能同时追查两次发布。月报只列一项企业债，程序拒绝把它与总额对账。另一张表独立披露 M1 余额 1.20 万亿元。

## 输入一张月报

用 `credit.Read(ctx, source, sheets...)` 建库。一个库使用一个自有来源标识。每个 `credit.Sheet` 对应一张有使用权、已整理为矩形的表，`Reader` 和 `Options` 遵循[文件读取约定](files.md)。不接受预选列，不读 PDF、网页、合并表头或隐含单位。对于跨列表头，先将父标题和子标题无歧义展开为独立列，在 `Reference` 中记录原表、页码和整理依据。

| 字段 | 用途 |
| --- | --- |
| `Publisher`、`Region`、`Edition`、`Method` | 发布者、统计地区、口径版本和范围说明。区域、统计对象、计算口径发生改变时分建序列 |
| `Version`、`Published`、`Reference` | 资料版本、首次可用时刻或上海日期、公开依据或内部资料编号。日期精度不能确认当日盘中是否可见 |
| `Archive`、`Replaces` | 有可靠历史链时用 `macro.Vintages`。按 `Position{Item, Kind, End}` 给旧月份指定直接前一版，新月份不填。只有一份快照时用 `macro.LatestOnly`，即便知道该文件的时间也不能据此还原完整历史 |
| `Layout.Label`、`Rows`、`Columns` | 左上角原名、由首列原文索引的行、由完整表头索引的列。逐项精确核对，重排列不影响映射。行列缺失、重复键、未识别标签不能忽略 |
| `Layout.Note`、`Placeholders` | 如有脚注，在末行首格写“注”，第二格保留脚注原文，其余格留空。声明和内容须一致。非空缺失标记按来源声明，显式空格或空格子与数值 0 不同 |

两种方向都要求分别声明月份和项目，不能按列号猜。`Column` 还须给出 `Kind` 和 `Unit`。`Cell` 保留输入表的工作表、压缩成员、行列位置、首列表头、行标签、列名、原始文本、原单位及脚注。

| 形式 | 行 | 列 |
| --- | --- | --- |
| 一行一个观察月 | `Axis{End: "2025-01-31"}` | 项目与统计含义，如 `SocialTotal`、`Flow`、`UnitHundredMillion` |
| 一行一个项目 | `Axis{Item: credit.M2}` 等 | 月份与统计含义，如同一月的 `Stock` 和 `StockYoY` 各一列 |

月份必须是自然月末。预印未来月份填 `Reserved: true`，该轴上的格必须全空，不计入覆盖。已经进入统计的空值保留原格及缺失类型，并报告 `macro.ErrMissingValue`。从未出现的分项返回 `macro.ErrUnknownSeries`。已知范围内缺月和范围外月份分别按[宏观序列](macro.md)规则处理。

## 查询与对账

`Book.Lookup` 接受 `credit.Query`，用 `Key{Region, Edition, Item, Kind}` 及 `Ends` 闭区间选择，信息截止时刻 `AsOf` 和显式 `Latest` 二选一。`Selected` 与按时间排序的 `Earlier` 均包含来源和原格。`Definition.Ends` 表示库中该序列的资料范围，不代表历史上已公布的上界。

- `Flow` 是当月增量，`Cumulative` 是年初至本月累计，`Stock` 是月末余额。金额按人民币元输出，来源可为元、万元、亿元或万亿元。负增量按原符号换算。`StockYoY` 是发布方给出的期末同比，原值可为小数比率或百分数，按百分值输出。没有明示的增量或同比不反推。
- `SocialTotal` 为社融总额。`RealEconomyRMB` 和 `RealEconomyFX` 对应向实体经济发放的人民币贷款及来源已折人民币的外币贷款。`BankLoans` 是金融机构人民币各项贷款。`M1`、`M2` 独立查询，不属于社融分项。
- `EntrustedLoans`、`TrustLoans`、`UndiscountedBills` 分别为委托、信托贷款和未贴现银行承兑汇票。`CorporateBonds`、`GovernmentBonds`、`LocalSpecialBonds` 和 `DomesticShares` 对应企业债、政府债、地方专项债和非金融企业境内股票融资。`DepositoryABS`、`LoanWriteOffs` 对应存款类机构资产支持证券和贷款核销。`OtherResidual` 仅可用于来源明确列出的、不含已列分项的余项，不能自行用差额填入。
- 客户端按 `model.MethodFile`、CN、month 查询。`Book.RegisterCredit` 配 `credit.Endpoint()`，`Book.RegisterMoney` 配 `credit.MoneyEndpoint()`。两者默认只声明本机使用，缺少对应资料的注册会返回 `model.ErrNotCovered`。

本人服务器已获准定时读取时，用 `env := guanchao.Server | guanchao.Scheduled` 和 `guanchao.NewClient(guanchao.WithEnvironment(env))` 创建客户端。分别调用 `book.RegisterCreditFor(client, env)` 和 `book.RegisterMoneyFor(client, env)`，只注册获准的端点。同一文件含两个产品也不能互借权限。若 M1、M2 等同一端点内的授权有别，按许可分别建库。月表注册不启用年度公报、账户或下载权限。加 `-server` 运行上述示例会在内存中读取两张合成表，不创建定时任务。

只有资料明确证明分项互斥、完整并归属同一总额时，填 `Layout.Partition.Reference` 和 `Parts`。没有这项证明就留空，包括仅列“其中”的表。`Book.Reconcile` 要求一个观察月的 `SocialTotal` 金额，逐项核对同一可见版本、地区、口径、期间和同一张表。不合并地方专项债与已包含它的政府债，不加总增速、贷款总表、M1 或 M2。缺项或不满足条件返回 `credit.ErrIncomparable`。`Difference` 为公布总额减各项之和，保留精度造成的差异，不改写原数。

## 统计范围变化

[较早的增量表脚注](https://www.pbc.gov.cn/diaochatongjisi/fileDir/resource/cms/2024/01/2024011510325118235.pdf#page=1)和[后续说明](https://www.pbc.gov.cn/diaochatongjisi/attachDir/2025/11/2025111416251551316.pdf#page=1)给出以下核对节点。跨节点比较前确认是否有同口径追溯版。只在同一统计定义下用 `Replaces` 连接直接修订。不同统计范围各用独立 `Edition`，未设项不填历史零。

| 节点 | 要核对的变化 |
| --- | --- |
| 2018 年 7 月、9 月 | 先后纳入存款类机构资产支持证券和贷款核销、地方政府专项债 |
| 2019 年 9 月、12 月 | 企业债范围扩大至交易所企业资产支持证券。之后国债和地方一般债同地方专项债合为政府债栏目 |
| 2023 年 1 月 | 消费金融、理财、金融资产投资三类机构进入统计，核对实体人民币贷款、贷款核销等分项 |
| 2024 年 4 月 | 按行业分类追溯调整当年此前的公司债数据，不能覆盖历史已知版本 |
| 2025 年 1 月 | [货币供应量表](https://www.pbc.gov.cn/diaochatongjisi/attachDir/2025/11/2025111913535682666.pdf#page=1)所述调整针对 M1，不能由此认定 M2 也被重算 |

## 单项核对与边界

独立消费程序按 2025 年 1 月的公开单项自建矩形输入，核对两种方向、金额缩放、版本差异及无历史链时的拒绝行为。未复制整表或将文件路径日期用作公布证据。

- [当期增量表](https://www.pbc.gov.cn/eportal/fileDir/diaochatongjisi/resource/cms/2025/02/2025021419411722071.pdf#page=1)与[后续增量表](https://www.pbc.gov.cn/diaochatongjisi/attachDir/2025/11/2025111913535757500.pdf#page=1)同一月份总额减少 21 亿元，未贴现票据增加 1 亿元。分项为选列，不能据此解释全部差异。分别用快照核对，未断言首次变化日期。
- [存量表](https://www.pbc.gov.cn/eportal/fileDir/diaochatongjisi/resource/cms/2025/02/2025021419411781490.pdf#page=1)的余额与同比成对读取。415.20 万亿元对应 415200000000000 元，同比增长 8.0% 的输出为百分值 8.0。另将社融口径的实体人民币贷款与[金融机构各项贷款](https://www.pbc.gov.cn/eportal/fileDir/diaochatongjisi/resource/cms/2025/02/2025021419375994796.pdf#page=1)、M2 分开核对。

[自编用例](../macro/credit/credit_test.go)覆盖有日期的版本回放、脚注变更、缺列、预留栏、旧口径、负数、真实零及缺值。未接通人民银行网站，未取得整批文件下载或提取授权。内置路径仍按[准入条件](sources/access.md)限制。

### 月报累计数的独立核对

以中国人民银行 2026 年[8 月](https://jrj.sh.gov.cn/SCGK194/20260915/8b8f76bb432e4c4b8aa290646d19231b.html)、[前三季度](https://jrj.sh.gov.cn/SCGK194/20261015/24a15f78c09947de9eb58a48c2fdb451.html)、[10 月](https://jrj.sh.gov.cn/SCGK194/20261116/00d09e641a1148d5bdee81e3f0f483de.html)和[11 月](https://jrj.sh.gov.cn/SCGK194/20261215/2e32f261ee514fc2b90323d259a3d889.html)《金融统计数据报告》的上海转载页为依据，按报告分开手录社融与人民币贷款的年内累计增加额，另取后三期 M1 同比、M2 余额和社融存量。用自备月表核对 17 项原值、期间和单位换算，未见差异。各页转载日无法证明原始首发时刻，四份快照均不提供修订链。

按两份报告展示的精度，10 月报告所列人民币贷款累计增加额减去前三季度报告所列累计增加额，差为 −1,000 亿元。这项算术核对保留负号。不同批次的初步数可能修订，各自还有舍入，不能据此认定 10 月正式新增数。不同统计范围或币种的累计值不能直接相减。上述核对没有使用 ChinaData 的响应。

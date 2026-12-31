# 从原始报表到季报摘要

`finance.NewBook` 处理调用方有权使用的结构化科目。每份 `Sheet` 包含一条[报表披露依据](filings.md)和这一版实际取得的 `Lines`。按报表、版本分别登记，没有取得的表留缺。相同披露重复导入时字段内容与顺序须一致，冲突报 `ErrFilingConflict`。将多批摘录合在一起前先核对口径和版本。

## 按来源取得资产负债表

[独立示例](../examples/financials/main.go)默认用示例金额演示千元到元的差额。拥有对应权限后，可调用 [QuantSonar 报表](sources/quantsonar.md#statements) 查询实际期末。先检查每条原报和失败范围，再用正式公告确认主体、准则、币种、倍率、版本和当期列。`Report.ConfirmedSheet` 按 `finance.Edition` 生成可供 `NewBook` 使用的表。实际公告早于报告期末、错版、缺倍率或时点不确定时停止确认。已披露的空项和整行未提供分开处理。

- `Statement.BalanceDifference(finance.Current)` 按同表同列同日计算资产减负债和所有者权益，单位为报告币种主单位。数值比较用 `Sign()`，不以小数位数判断。权益为含少数股东的合计，不拿归母权益代替。不差分期末余额。
- 比较或重述列须取自**这一版**正式披露，使用 `Column: finance.Comparative` 并把 `Period` 首尾都设为该比较日。原报没有比较列时留缺。将前一报告期当期列复制到本期会掩盖重述。用 `BalanceDifference(finance.Comparative)` 单列核对，缺项、无值或比较日期不同会返回错误。
- 2026-12-31 对照吉峰科技 300022 在 2025 年的[初次一季报](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=10955593&stockid=300022)、[重发版](https://static.cninfo.com.cn/finalpage/2025-05-16/1223570881.PDF)、[半年报](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=11378433&stockid=300022)、[三季报](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=11537469&stockid=300022)及[年报](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=12090175&stockid=300022)。在独立模块录入 5 张合并、2 张母公司报表的 42 项事实，本期和比较列共 14 处平衡，7 处披露当日的可知时点均不确定。此次核对未使用供应商账户。

## 查询和复算

从仓库根目录运行 `CGO_ENABLED=0 go run ./examples/statements`。[完整示例](../examples/statements/main.go)用自编三表核对资产是否等于负债加权益。资产原值为 1.25 万元，换算成 12500 元，与 7500 元负债加 5000 元权益相等。经营净现金流为负，输出保留负号。

- `book.Statement(ctx, finance.FilingQuery{Report: k, Kind: finance.IncomeStatement, AsOf: t})` 按时点选择一张表。`Statement.Find(finance.Revenue, finance.Current)` 只查营业收入。`TotalRevenue` 是独立的营业总收入。原表名、币种、范围、期间、版本与发布依据分别见 `Filing` 与 `Item.Source`。
- `book.Snapshot(ctx, finance.SnapshotQuery{Report: k, AsOf: t})` 选择同一报告口径和同一版号的三张表。每张表的发布依据见 `Filings`。不同版号不能拼接，更正后不得将未被重新确认的项目移入新版本。可回查指定 `Version`，也可按[版本选取规则](filings.md)显式选择 `Latest`。
- 本机注册分别用 `RegisterStatements` 与 `RegisterSnapshots`，其他用途见[按端点声明环境](filings.md#environments)，查询端点为 `StatementEndpoint()` 与 `SnapshotEndpoint()`，选择同名自有来源和 `model.MethodCustom`。不下载附件，也不提供自动抓取。
- `Highlights` 只收录可唯一定位的本期项目，含资产、负债、权益、归母权益、营业收入、营业成本、营业利润、净利润、归母净利润、经营、投资及筹资净现金流、期末现金及现金等价物余额。未采集摘要科目时键不存在。某些表未取得时仍可读取其余同版表，必须同时检查 `model.ErrPartial` 与 `Failures`。三表均无依据时报未覆盖，三表都明确尚未披露时返回完整空集。

## 字段和期间

[映射表](../finance/account.go)给出每个 `Account` 的名称、表种及期间属性。`Account.Label()` 为精确匹配名。若来源更名或含序号和前缀，保留原始 `Label`，填写 `Account` 并以 `Mapping` 交代对应依据。不把已知的其他科目名强制改绑。

| 表种 | 支持的通用货币字段 | 期间 |
| --- | --- | --- |
| 资产负债表 | 货币资金、应收账款、存货、流动资产、固定资产、总资产，短期借款、应付账款、流动负债、长期借款、负债合计，股本、所有者权益、归母权益和少数股东权益 | 期末时点。股本为账面金额，不能代替股数 |
| 利润表 | 营业总收入、营业收入及成本，销售、管理、研发、财务费用，营业利润、利润总额、所得税费用、净利润、归母净利润、少数股东损益 | 期间流量 |
| 现金流量表 | 经营、投资及筹资净现金流、汇率影响、现金及现金等价物净增加额、期初与期末余额 | 前五项为流量，余额分别按报告首日的期初和末日的期末表示。与货币资金分列 |

`Current` 按报告期和科目属性解释，`Comparative` 须另给早于本报告期末的比较期间，余额起止同日。`SingleQuarter` 须明确声明本期内、与本期同日结束的单季流量。表级接口保存声明的列，使用者须先确认实际财季，不能把年初至今累计列标成单季。`Item.Period` 总是给出采用的期间，来源未单独给出期间时 `Source` 在 JSON 中省略这一字段。

`Raw` 录入带原符号的普通十进制数字串，不带千分符或单位后缀。按来源指定 `UnitCurrency`、`UnitCent` 或 `UnitTenThousand`，换算系数依次为 1、0.01、10000。币种必须和报表一致。`Amount.Source` 和 `Amount.Normalized` 分别给出原尺度和货币主单位，精确换算，超限报错。不根据“减”字再次反转金额，不静默换汇。

| 来源情形 | 返回方式 |
| --- | --- |
| 该表未提供此行 | `Find` 返回 `ErrMissingLine` |
| 给出了空格或空串 | `Amount == nil` 且 `Source.Absence == Blank` |
| 已确认未披露或不适用 | 显式指定 `Undisclosed` 或 `NotApplicable`，原始占位符保留，金额为空 |
| 原文为数字零 | 保留精确的 0，禁止同时标缺失 |
| 同列同名或同科目冲突 | 歧义行全部保留在 `Issues`，不选第一行，错误可匹配 `ErrLineConflict` |
| 无法映射、错表、期间错误或单位不符 | 查 `Issues` 内从 1 开始的行号、原始行和原因，同时检查 `Failures` |

保险已赚保费、银行净利息收入等行业专属项目没有通用映射。保留专属原行和 `Mapping` 的来源解释，不能直接并入营业收入。没有证据时不要通过更名把不相容的项目归并。

需要按会计期间推导数值时，参见[单季、累计和滚动计算](periods.md)。

## 可核对的公开样本

会计期间和现金流列示可对照财政部[中期财务报告准则](https://kjs.mof.gov.cn/zt/kjzzss/kuaijizhunzeshishi/200806/t20080618_46249.htm)和[现金流量表准则](https://kjs.mof.gov.cn/zt/kjzzss/kuaijizhunzeshishi/200806/t20080618_46250.htm)。

2026-12-29 在独立 Go 模块人工对照吉峰科技 2025 年一季度[更正说明第 2 页](https://static.cninfo.com.cn/finalpage/2025-05-16/1223570883.PDF#page=2)及[更正后报告第 5 至 10 页](https://static.cninfo.com.cn/finalpage/2025-05-16/1223570881.PDF#page=5)。按说明回到更正前，将合并三表的 17 个本期项目和 5 个比较项目在两个截止点分别核对。每版检查期末和比较日的资产负债平衡、三类现金流加汇率影响等于净增加额、期初加净增加额等于期末。44 次字段核对和 8 次勾稽均通过。更正日仅有日期依据，盘中回放明确报时点不确定。仅使用人工核对的单项事实，未验证自动解析文档或第三方在线覆盖。

### 603398 的合并与母公司更正

2026-12-31 在独立模块核对江西沐邦高科的 [2024 年报第 7、97～109 页](https://static.cninfo.com.cn/finalpage/2025-04-30/1223426841.PDF#page=7)、[2025-048 号公告第二部分](https://static.cninfo.com.cn/finalpage/2025-04-30/1223426854.PDF#page=2)和 [2025-100 号公告第一部分第 1～18 组](https://static.cninfo.com.cn/finalpage/2025-08-28/1224600459.PDF#page=2)。仅回放选取的公开字段，截止 2025-08-29 上海零时，未使用供应商账户。38 组前值加更正额与后值一致，其中 26 个前值另由 4 月披露核对。其余 12 项保留前版缺口。母公司现金流量表中汇率影响的横线不按零填入。更正公告未列明的现金余额不能沿用旧版。

按 4 月更正后的累计归母净利润和同日原年报全年数推算，四个单季各自减原年报第 7 页所列数，差额依次为 134,937.90、−7,668,378.62、−2,061,122.27 和 9,594,562.99 元。合计为零，逐季差异仍须分别保留。更正前的依据不完整时须单独列出。[上交所披露记录](https://www.sse.com.cn/disclosure/credibility/supervision/measures/ident/c/10787761/files/9e8ca3e590214678a96978a92992d36c.pdf#page=2)还列有 3 月 1 日的更正，不能把 4 月所列的前值当成最初公告数。

## 利润表对齐

在[已获权的查询](sources/quantsonar.md#statements)中指定 `-product income`。`IncomeStatementEndpoint()` 将营业总收入、营业收入、营业利润、利润总额、净利润及归母净利润分开。少数股东损益没有单列时不逆推。基本和稀释每股收益保留原数，不能当作总额。母公司报表不使用归母净利润替代净利润。

`report_type` 的 1 或 6 表示范围。使用 `ConfirmedSheet` 前必须核对该版实际披露、财年起点、合并边界和累计口径。只有独立确认了累计列，才能用 `Current`。仅有单季列时按[单季列规则](periods.md)另行登记，不能仅凭期末当作累计。不同的会计政策或不可比的修订基础须分开填 `ReportKey.Standard`。在同一截止时间使用 `Book.Periods` 查询 `Reported` 与 `Quarter`，前期缺失或口径变化时保留可用原值和失败项。各期的披露版本和加减项见 `Current.Inputs`。

按上列吉峰科技更正后一季报至年报，2026-12-31 对照四期合并口径的营业收入、营业利润、净利润、归母净利润共 16 项。用独立有理数复算 16 处单季金额，再和[年报分季度表](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=12090175&stockid=300022)披露的四季收入和归母净利润对照，8 项一致。仅验证原文事实与复算，PRO 取数仍待本人授权账户。

## 现金流量表的两项核对

[本人获权示例](sources/quantsonar.md#statements)使用 `-product cash_flow`。`CashFlowStatementEndpoint()` 保留来源列出的三类活动净额、现金及等价物净增加额、期初和期末余额及其他原报数字。API 字段清单未单列汇率影响。只能从同一版确切披露另录 `ExchangeEffect`，不能用总额差倒算或填零。原始金额按原符号登记，支付项目不重复取反。余额不同于资产负债表的货币资金。

同表同列分别调用以下方法。结果是报告币种主单位的差额，返回错误时不能采用其数值。

- `Statement.CashBalanceDifference(finance.Current)` 计算期末减期初再减净增加额。期初、期末分别与期间首日和末日对齐。可单独核对，不依赖汇率行。
- `Statement.CashFlowDifference(finance.Current)` 计算净增加额减三类活动净额和汇率影响。比较列可以指定 `Comparative`。显式单季列可以指定 `SingleQuarter`，此时仅检查各项期间一致，季度起止与[财年口径](periods.md)由 `Book.Periods` 另核。余额不能从两期累计差分得到。

2026-12-31 按上列吉峰科技更正后一季报、半年报、三季报和年报核对 28 个合并报表原值。用独立有理数复算 20 处单季流量，四季经营净额又与年报分季度表逐项相符。两项核对各四次，差额均为零。该样本的汇率影响来自报告原文，未验证 PRO 字段覆盖或持续消费。

## 核实其他财报来源时的限制

2026-12-31 核对 F02 至 F04、F11 的替代资料。以下两种产品都没有登记为 SDK 可用入口，不能据此开启后台查询。

- [SEC Company Facts](https://www.sec.gov/search-filings/edgar-application-programming-interfaces)按申报主体汇列标准分类的 XBRL 事实。上海时间 09:16:50 至 09:16:52，个人服务器上以独立 Go 1.27.5 程序按[脚本访问说明](https://www.sec.gov/search-filings/edgar-search-assistance/accessing-edgar-data)声明项目和公开联系入口，正常验证 TLS。对 CIK `0001123658` 的一次请求收到 HTTP 403，没有 `Retry-After`，未读取正文。拒绝原因未确定，整个来源停止。需先确认[访问条件](https://www.sec.gov/about/privacy-information)并恢复正常许可，再按主体和申报编号核对币种、期间和更正版本。境外主体级事实不能证明境内母公司报表、首次披露时间或修订链。
- [DataBull 个股财务](https://www.databull.cn/docs/financials)虽列为公开接口，[接入说明](https://www.databull.cn/docs)要求 API 密钥。未取得账户，未请求。起止日期筛选公告日，返回的报告期须另核。余额科目按期末，不能对余额差分来求本季金额。即使取得 `report_table`，也要确认报表范围、币种、倍率和版本。需先取得本人账户及后台、留存许可，再用[实际披露记录](filings.md)对照。

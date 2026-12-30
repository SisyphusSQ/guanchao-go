# 按观察期和公布时点查询宏观数据

从有权使用的资料建立一个来源的目录。查询分两步，先用 `Catalog.Find` 找到具体的序列版本，再给 `Catalog.Lookup` 传入完整的 `Key`、观察期末区间和信息截止时刻。`Find` 返回的是已载入的静态字段说明，不能据此认定某个数值在历史上已经公开。

```sh
CGO_ENABLED=0 go run ./examples/macro
```

[合成示例](../examples/macro/main.go)以季度末为索引。8 月 10 日 16:59:59 只能取得一季度初值 15.20 亿元，17:00 可取得核实值 15.11 亿元和一条旧版。10 月 19 日查前三季，第一、三季度可见，6 月 30 日缺期，结果为 `partial`。

社融、人民币贷款及 M2 可按发布表的行列直接映射，见[信贷和货币供应](credit.md)。按报价适用日期和可知时点查 LPR、Shibor、FR 和 FDR，见[利率查询](rates.md)。人民币中间价、计价方向和买卖侧换算见[外汇报价](fx.md)。

[经济事件日历](macro-calendar.md)可将预告、前值和预期关联到目录中的初值与修订，并按用户时区筛选。

## 如何定位序列

`macro.NewCatalog(source, []macro.Series{...})` 可直接接收结构化资料。每条序列只有一个 `Definition`，各期 `Release` 分别列出。`source` 是公开来源标识。查询不同来源时分别建库，不能用同名序列相互补缺。

| 字段 | 查询和对账规则 |
| --- | --- |
| `Market`、`Region`、`Publisher`、`Zone` | 市场、统计地区、发布者、发布地 IANA 时区。地区可为全国、地方或来源定义的区域 |
| `Indicator`、`Code`、`Component` | 统计对象、原表代码和具体分项。原表无代码时用明确的字段标签并在说明中注明。分项还可表达企业规模、行业或调查样本。`Name` 仅供展示 |
| `Edition`、`Base`、`Method` | 口径版本、基期或计价依据、统计范围与方法。基期、名称、行业分类或定义改变时另建版本。两个定义共用一个完整键会被拒绝 |
| `Frequency` | `Monthly`、`Quarterly`、`Annual` 分别指自然月、季、年。起止期末日必须符合频率，不从年末值拆出第四季 |
| `Basis` | `Current` 当期、`YearToDate` 年初累计、`AtEnd` 期末存量。`Observation.Period` 保存对应的闭区间 |
| `Measure`、`Seasonal` | `Level` 原值、`YearOnYear` 同比率、`PreviousPeriod` 环比率。`Adjusted`、`Unadjusted`、`Unspecified` 表示已季调、未季调和未说明。缺依据时不自行季调 |
| `Unit`、`Currency` | 保留[来源单位和币种](values.md)。同比率和环比率接受比率、百分值或基点。原始百分点差、指数点位、人数与金额各自独立 |
| `Archive`、`Ends` | 可回放版本链或只存终值，以及资料首末观察期末日。覆盖上下限内可能缺期。只有一个快照时不能自行扩大覆盖 |

`Filter` 只检查已填写的字段，精确匹配，候选顺序与目录一致。查询时使用找到的完整 `Key`。调用方可扩展 `Indicator`，须保留本来源独立的代码、范围和解释。

| 统计对象 | 典型字段与不可混用的口径 |
| --- | --- |
| `GDP` | 国内生产总值。季度、年度和累计分别查询。现价总量与可比价增速分列 |
| `CPI`、`PPI` | 居民消费价格、工业生产者价格。地区、分项、基期、同比和环比分列 |
| `ManufacturingPMI`、`NonManufacturingPMI` | 制造业采购经理指数按规模分项。非制造业商务活动指数独立存放。原表百分值不解释为同比增幅 |
| `IndustrialOutput`、`Investment`、`RetailSales` | 规模以上工业增加值、固定资产投资、社会消费品零售总额。明确企业范围、是否含农户、名义或可比价及当期或累计 |
| `Employment` | 调查失业率、就业人数等分项各用原单位。月度率与全年平均值不能拼接 |
| `Imports`、`Exports`、`TradeTotal` | 进口额、出口额、来源报告的进出口总额。保存计价币种及各自精度，分项之和不能覆盖来源总额 |

## 读取自有表格

`macro.Read(ctx, source, reader, sheet)` 接受按下表整理的长表。`Sheet.Options` 选择 [CSV、XLS、XLSX 或 ZIP 成员](files.md)，无需指定 `Columns`。`Definitions` 将文件内的 `series` 标签映射到完整定义。每个系列使用一个标签。导入按实际出现顺序建立目录，未出现在文件中的映射不会声明覆盖。表头按名称读取，所列各列均须存在。其他列不参与计算，如有决定口径的额外列，应先拆成不同的序列。

| 列 | 填写要求 |
| --- | --- |
| `series`、`end` | 映射标签与观察期末日。`end` 用 `YYYY-MM-DD` 或工作簿整日序号 |
| `published` | 本版实际公布时刻，带偏移的 RFC 3339 字符串。只有日期时用 `YYYY-MM-DD`，按定义中的时区解释。只存终值且缺时间依据时允许留空 |
| `version`、`replaces` | 本期内的版本标识与直接前序。初值的前序留空。重复的相同行只计一次，同版异值、分支、断链、公布时间倒置或不可排序均报错 |
| `value`、`unit`、`currency` | 原值、`model.Unit` 字符串和原币种。非金额币种留空。空字段或 `Sheet.Placeholders` 声明的占位符保留缺失原因，数字 0 仍为已披露的零 |
| `reference` | 每版可复核的材料编号。保留来源网址和发布解释的索引，勿写凭据或私有地址 |

这个长表是 SDK 的输入格式。原始公报、网页和数据库导出格式可能不同，应先按原表说明核对日期、基期、币种、增速类型和单位。读取失败时不返回半份目录。

## 查询、准入与错误

将自备目录通过 `RegisterFor(client, env)` 登记，仅声明各序列均已获准的环境。权限不同的序列须拆成独立目录。旧方法 `Register(client)` 仅供本人本机使用，内置 `ReadPMI` 手工文件只允许 `Local`，不可经新入口开通服务器或计划任务。登记序列不会登记经济日历。注册后用 `guanchao.Query` 查询。自有结构化资料和文件均用 `macro.SeriesEndpoint()`，取得方式分别为 `model.MethodCustom` 与 `model.MethodFile`。也可以直接调用 `Catalog.Lookup`。

国家统计局本局发布的月度 PMI 另有单独入口。在[服务条款](https://www.stats.gov.cn/wzgl/202302/t20230217_1912857.html)和具体栏目允许的用途内手动取得，并保留来源与指标说明。打开文件前先调用 `macro.CheckPMI(admission.PublishedStatistics)`，再使用 `macro.ReadPMI` 读取按上述格式整理的资料。限定 `CN`、`Asia/Shanghai`、发布者“国家统计局”、制造业或非制造业、当期月度原始百分值。客户端使用 `macro.PMIEndpoint()`，`Selection` 中填 `Source: macro.PMISource`、`Method: model.MethodFile`、`Use: admission.PublishedStatistics`。流程不访问数据库，不自动下载，不授予第三方数据加工或再分发权。其他统计序列不能继承此路径的[准入](sources/admission.md)。

- `Query.Ends` 按观察期末筛选，区间内没有任何相应频率的期末日时返回成功空集。未知键返回 `ErrUnknownSeries`，其他维度相同而频率不符返回 `ErrFrequency`。
- `AsOf` 与 `Latest: true` 只能选一个。前者在 `Vintages` 链中按实际可知时间选版，精确至时刻的披露含该时刻，只有日期时当日返回 `model.ErrTimeUncertain`。`Latest` 取所给资料的最后一版，并不向外查询。`Selected` 为选中记录，`Earlier` 只含当时已可见的前序。`LatestOnly` 无法证明历史版本，严格查询返回 `ErrArchive`。
- `ErrPeriod` 表示覆盖内缺期，`ErrUnpublished` 表示截止时仍无可见版本，`ErrMissingValue` 伴随已披露的空值行。超出该版覆盖的期末日逐项返回 `model.ErrNotCovered`。查看 `Failures[].Coverage.Dates` 确定具体日期。保留可用期间，不用插值或零填充缺口。

## 公开发布资料抽查

**统计资料引自国家统计局网站（[www.stats.gov.cn](https://www.stats.gov.cn/)）**，各项下列出具体发布页面。计算差额和 SDK 回放结论由本项目独立核对。

下列单项均由独立消费工程在仓库外按公开表头核对。采用公布日精度，当日不补造精确秒数。编号来自发布页面，未携带整份原表或假定数据库接口代码。

- 国家统计局[2024 年经济运行](https://www.stats.gov.cn/sj/zxfb/202501/t20250117_1958332.html?os=0)、[四季度与全年初步核算](https://www.stats.gov.cn/sj/zxfb/202501/t20250118_1958363.html)和[年度最终核实](https://www.stats.gov.cn/sj/zxfb/202512/t20251226_1962144.html)。年度现价总量修订减少 1018 亿元。追加最终值后，以初次公告次日回查结果相同。核实当日不选确定版本，次日可查修订值和一条旧版。相同期末的第四季度仍是独立序列。另核当月工业、就业、进口、出口与进出口总额。以发布精度相加，进出口两个分项合计比公布总额少 1 亿元，三项均保留。
- 国家统计局[2026 年 1 月 CPI](https://www.stats.gov.cn/sj/zxfbhjd/202602/t20260211_1962588.html)、[PPI](https://www.stats.gov.cn/sj/zxfbhjd/202602/t20260211_1962587.html)与[基期轮换说明](https://www.stats.gov.cn/sj/sjjd/202602/t20260211_1962589.html)。分别核对新基期下同比的正值和负值。另查[投资](https://www.stats.gov.cn/sj/zxfbhjd/202601/t20260119_1962326.html)和[社零](https://www.stats.gov.cn/sj/zxfbhjd/202601/t20260119_1962323.html)，区分年初累计与 12 月当期。
- 国家统计局[2026 年 1 月采购经理指数](https://www.stats.gov.cn/sj/zxfbhjd/202601/t20260131_1962416.html)。用 `ReadPMI` 和客户端文件路径核对制造业、三种企业规模及非制造业商务活动五个原始百分值，保留各自系列与日期。
- [本地回归](../macro/series_test.go)另用合成记录验证跨季度、闰月、不同地区和口径、仅终值与错误版本链。真实核对限于上列发布资料，其他地区和年份、完整历史档案、外部数据库取数均未验证。

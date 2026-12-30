# 全国年度公报的货币、社融与信贷

<a id="nbs-rss"></a>
## 来源和用途

**引自国家统计局网站 [www.stats.gov.cn](https://www.stats.gov.cn/)**。金融统计由中国人民银行供数。2026-12-30 核对国家统计局[订阅说明](https://www.stats.gov.cn/wzgl/rss/)、[网站服务条款第三章](https://www.stats.gov.cn/wzgl/202302/t20230217_1912857.html)及国家统计局发布的 [2024 年](https://www.stats.gov.cn/sj/zxfb/202502/t20250228_1958817.html)和 [2025 年](https://www.stats.gov.cn/sj/zxfb/202602/t20260228_1962662.html)《国民经济和社会发展统计公报》。核准范围限本人有权开展的非商业研究，只处理当前[数据发布 RSS](https://www.stats.gov.cn/sj/zxfb/rss.xml)内统计局发布的全国公报数据。保留来源和解释，避免抓取网页、复制原文、建库、转发或对外展示。该判断不授权自行采集央行网站或使用他人转载稿。

相比 v0.1.0 新增 `nbs.AnnualCreditEndpoint()`，调用 `nbs.NewClient`，明确选择 `admission.PersonalResearch`。路径为 `nbs-rss / CN / macro.credit_annual / event / online`，可在本机和获准的个人服务器低频读取。同一客户端与[发布索引](nbs-rss.md#nbs-rss)共享每分钟至多一次、单并发、8 MiB、无重试的限制。官方未明示数字额度，按发布节奏使用，多进程或多客户端自行协调。拒权即停，收到限流先核频率，禁止自动改源。

## 调用

[公开示例](../../examples/nbs/credit/main.go)默认离线校验用途和统计项目，确认用途后可在线读取一次。`AnnualCreditQuery.Points` 可以组合不同报告年和项目，按输入顺序处理，一次请求取同一份订阅。

```sh
go run ./examples/nbs/credit
go run ./examples/nbs/credit -online
```

| `credit.Item` | 可选 `credit.Kind` | 公报口径 |
| --- | --- | --- |
| `M1`、`M2` | `Stock`、`StockYoY` | 狭义、广义货币的年末余额和公报同比 |
| `SocialTotal` | `Stock`、`StockYoY`、`Cumulative` | 社会融资规模年末存量、可比增速和全年增量 |
| `RealEconomyRMB` | `Stock`、`StockYoY` | 社融项下对实体经济发放的人民币贷款 |
| `BankLoans` | `Stock`、`Cumulative` | 全部金融机构人民币各项贷款余额与当年增加额，不混入外币 |

- `Frequency` 固定为 `macro.Annual`。`Period` 是年末单日或全年自然日闭区间。`ID` 是统计局公报编号，`Published` 是该公报的上海发布日期。`Meta.Collected` 是取得当前订阅的时间。公报公开日不能替代央行较早的月报日期。
- `Value.Source` 保留人民币万亿元或百分值，`Value.Normalized` 精确换算至人民币元或小数比率。金额披露到小数点后一位时，换算没有提高来源精度。同比直接取原报，不计算跨期差额，不从年增量倒推某月新增。
- `Key.Edition` 按报告年分开，M1 另标 `m1-before-2025`、`m1-from-2025`。前者表示公报使用旧口径，后者表示 2025 年 1 月起启用的新口径。新口径纳入个人活期存款、非银行支付机构客户备付金。2025 年公报的 M1 增速按可比口径公布。不能用两年原报余额相除复现，不把 M1 口径变化套到 M2。
- 指定 `Latest: true` 或 `AsOf` 其一。截点早于公报日期返回 `macro.ErrUnpublished`，落在当日返回 `model.ErrTimeUncertain`。可核对的范围限当前订阅保留的独立公报，无法证明此前正文是否有未标出的更改。同年多份不同编号不择一，返回 `model.ErrVersionConflict`。同号异文或同一项目有矛盾来源时检查 `guanchao.ErrKeyConflict`。
- 订阅中无此年返回 `macro.ErrPeriod`，缺项目、数值或无法识别的表述返回 `macro.ErrMissingValue`。有效值可与 `model.ErrPartial` 同时出现，检查每个 `Failure.Object` 的项目、类型和 `Coverage.Dates`。月度 `Flow`、不支持的项目组合分别在发请求前返回 `macro.ErrFrequency`、`macro.ErrUnknownSeries`。

## 开发核对和未覆盖项

2026-12-30 上海时间，Go 1.25.0、Darwin arm64、`CGO_ENABLED=0`，本机独立工程使用开发树替换。23:27:56 与[经济指标](nbs-rss.md#indicators)的同一次订阅核对公报结构，未额外请求。23:37:56 一次 SDK 订阅取到 500 项，按两份公报逐项核 22 个值、单位、统计期、编号和日期，用有理数独立换算 22 项，均一致。2011 年不在当前订阅，另有一条明确缺期。未保存公报正文。

[自备月表](../credit.md)另按公开单项手工整理，独立核对 6 项输入和单位，并确认只有一期快照时拒绝历史回放。

- 2024 年公报的 M1 年末余额为 67.1 万亿元。[央行货币供应量表脚注](https://www.pbc.gov.cn/diaochatongjisi/attachDir/2025/11/2025111913535682666.pdf#page=1)按新口径回溯的同月余额为 1,113,069 亿元。两者在独立口径下保存，另核 2025 年 1 月 M1 和 M2 余额。
- [2025 年 10 月社融增量表](https://www.pbc.gov.cn/diaochatongjisi/attachDir/2025/11/2025111913535757500.pdf#page=1)的当月增量为 8,161 亿元，[央行金融统计数据报告](https://app.www.gov.cn/govdata/gov/202511/13/540033/article.html)的前十个月累计为 30.9 万亿元。两者分别输入，统计区间始于 10 月 1 日和 1 月 1 日。

独立月表示例没有自动访问人民银行主站。央行直接调用、月频在线、原始月报历次发布时间、服务器长期使用及无替换独立消费仍需各自证据。恢复月度接入前先核[产品权限](access.md#s18)、机器入口、配额、报告版本、后台用途及可用样本。公开文件、年度取数和离线核对都不能替代月频在线验收。

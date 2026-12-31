# 中国国家主要数据页的两期快照

<a id="nbs-nsdp"></a>
## 来源与用途

**引自国家统计局网站 [www.stats.gov.cn](https://www.stats.gov.cn/)**。仅查询该局公开的[中国国家主要数据页](https://www.stats.gov.cn/english/Statisticaldata/nsdp/201508/t20150819_1232260.html)主表。货币项目相关资料指向中国人民银行，不访问外链。统计局的 [SDDS 说明](https://www.stats.gov.cn/zs/tjws/tjbz/202301/t20230101_1903725.html)介绍了本局维护的最近两期资料及另列的历史链接。

[中文服务条款](https://www.stats.gov.cn/wzgl/202302/t20230217_1912857.html)和[英文服务条款](https://www.stats.gov.cn/english/nbs/200701/t20070104_59236.html)第三节允许下载使用本局发布的统计数据。仅本人有权进行的非商业研究，保留署名和来源。排除第三方转载、数据库、附件及其他站点。只在本人设备或本人控制的服务器低频读取，禁止据此建库、代查或转发。未查到明确数字配额。客户端单并发，至少间隔一分钟，不自动重试或跟随跳转。不同进程和同站 RSS 由调用者统一控制节奏。遇拒绝、限流或等待信号即停，先复核条款、退避和余量。

## 一次查询

用 [nsdp](../../nbs/nsdp) 的 `NewClient` 注入可信单跳传输，选择 `Source=nsdp.Source`、`Method=model.MethodOnline`、`Use=admission.PersonalResearch`。路径是 `nbs-nsdp / CN / macro.nsdp / snapshot`，支持 `Local`、本人控制的 `Server` 和 `Scheduled`。这条路径与[发布 RSS](nbs-rss.md)、[年度公报](nbs-credit.md)、[自备月表](../credit.md)各自独立。原来的查询不会自动切换到主表。

[示例](../../examples/nsdp/main.go)默认只核对范围。确认有权、同站无退避或未决请求后再用第二条命令。若已在本人的服务器定时任务中运行，可另加 `-scheduled`。程序本身不安排任务，也不保存原报。

```sh
go run ./examples/nsdp
go run ./examples/nsdp -personal-research
```

只需要货币余额时，用 `nsdp.Query{Series: []nsdp.Series{nsdp.M1, nsdp.M2}}` 调用 `guanchao.Query`，端点为 `nsdp.Endpoint()`。同次可选下表多行，只读一次主表。客户端按请求顺序给出每行的最新一期和前一期。示例选取全部 11 行，完整时共 22 个观察值。

| 行 | 统计范围 | 原始单位与处理 |
| --- | --- | --- |
| `M1`、`M2` | 存款性公司概览中的狭义、广义货币，月末存量 | 人民币亿元乘 100,000,000 得元。`Money.Kind` 为 `credit.Stock` |
| `DomesticCredit` | 存款性公司概览的国内信贷余额 | 人民币亿元换成元 |
| `NetClaimsOnGeneralGovernment` | 对政府债权（净） | 人民币亿元换成元 |
| `ClaimsOnNonFinancialSectors` | 对非金融部门债权 | 人民币亿元换成元 |
| `ClaimsOnOtherFinancialSectors` | 对其他金融部门债权 | 人民币亿元换成元 |
| `GDPQuarterCurrent`、`GDPQuarterConstant2025` | 生产法当季总量，分别为现价与 2025 年不变价 | 人民币亿元换成元，分别保留 `Base` |
| `GDPQuarterIndex` | 生产法不变价，上年同季为 100 | 指数点，不转百分比 |
| `CPIBase2025`、`PPIBase2025` | 月度居民消费价格、工业生产者出厂价格，2025 年为 100 | 指数点，不推算同比或环比 |

- 国内信贷及三项明细按[中国人民银行存款性公司概览](https://www.pbc.gov.cn/diaochatongjisi/attachDir/2025/12/2025121517172611493.pdf#page=1)区分类别，取值均来自统计局主表的存款性公司概览栏。四行分别保留月末余额，`Basis=macro.AtEnd`，`Money=nil`。总额只取主表的 `Domestic Credits`，缺报时不以分项加总补值。不能据此填报各项人民币贷款或社会融资规模，也不能把两期余额差当作当月新增。
- 用 `Value.Source` 和 `Value.Normalized` 查看原单位与换算结果。只有 M1、M2 带 `Money`。统计范围标记与页面更新日分开，M1 另分 [2025 年 1 月前后](../credit.md)。早期观察值是否按新口径追溯未证，不能跨版本相减。没有社融、贷款增量、累计或货币同比的映射。
- `Period` 是上海当地的统计期间。余额使用月末单日，其他行用整季或整月。各行可以有不同的最新期。`LatestLabel` 保留该行最新期标。主表脚注 4 说明前期列对应上一观察期，因此 `Previous=true` 时按月或季向前推一期，前期日期没有单独列出。
- `PageUpdated` 为页眉标明的更新日，`Meta.Collected` 为本次实际取得时间。两列是两个观察期，缺少逐格首发、事后修订与季调依据。只返回当前快照，不支持用历史截止时刻回查。页地址中的年份没有统计含义。
- [RSS 指标](nbs-rss.md#indicators)的 GDP 为年初累计，CPI、PPI 包含变动率，不能直接与这些季度额或月度指数相减。PMI 仍需另查。没有为本次查询访问明细资料链接。

## 缺项和版本

2026-12-31 上海时间 10:37 取得的页面中，标题和更新日位于数据表外，当时核对的七项指标都在另一张表内。旧解析要求它们同表，返回协议错误。现在先核对同一页眉里的标题与唯一更新日，再按类别、单位、观察值三项表头定位唯一主表。主表可以与页眉同表或分开。期标、部门和数据行必须属于这张主表，不能从旁表补列。修复后的[版式和信贷回归](../../nbs/nsdp/client_test.go)用自编数值，实际两期值仍须独立核对。

空选列、重复选列和未知项目在发请求前拒绝。每次最多读取 8 MiB，单个 HTML 标记或文本片段限 128 KiB，仅处理主表。主表不唯一、栏目或单位错位、日期无法解释时不猜值。即使只选 M1，也要检查前一行是否跨行占用了它的指标、单位、期标或两期值列。出现占列时该行返回 `model.ErrProtocol`，其他对齐的指标仍可读取。第六列的资料链接跨行不影响这些值。只在已识别的列里区分有效零和空格。查看 `Failures` 的 `Object`、`Coverage` 和 `Err`，例如 `m1.previous` 表示前一期 M1 有问题。缺整个统计行或空白值匹配 `model.ErrNotCovered`。遇到问题仍有有效记录时同时报告 `model.ErrPartial`，不把部分结果当作完整的两期。

相对 v0.1.0 新增保留来源名 `nbs-nsdp`，自有适配器若使用同名须改名。受控用例只使用自编数值，覆盖同表的两期、跨年、空值、真实零、统计范围变化、错列和拒权。真实读取范围和时点以独立的本人服务器核验记录为准。

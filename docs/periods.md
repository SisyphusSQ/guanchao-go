# 单季、累计、同比、环比和滚动十二个月

把有权使用的结构化报表按[三表字段与列约定](financial-statements.md)交给 `finance.NewBook`。用 `book.Periods(ctx, finance.PeriodQuery{Report: k, Account: finance.Revenue, AsOf: t, Metrics: metrics})` 计算同一科目的一组指标。也可先 `book.RegisterPeriods(client)`，再用 `finance.PeriodEndpoint()` 和同名来源的 `model.MethodCompute` 查询。计算只使用显式的 `AsOf`，无读取系统当前时间的路径。

## 组织输入

`Report.Period.Start` 是财年首月的 1 日，`End` 是第 3、6、9 或 12 个月的末日。财年可从任意月开始，按公历月而非固定天数切分。七月开始的财年，次年一月至三月是第三季。短过渡年度、按周编制的年度或中途变更财年不能按这个入口拼接。

每个季度各建一份以**同一财年起点**为开始的报告。即使只取得单季流量，也用年初至该季末定位此报告，填入 `SingleQuarter` 列及它实际的三个月范围。累计流量写入 `Current`。依据各期当时公开的最新版本分别选取，详见[披露时点](filings.md)。保持证券、合并范围、币种和 `Standard` 相同。若合并边界或会计政策变化导致不可比，应以独立 `Standard` 标识区别。不能只凭期号、简称或币种相同认定可比。不将新报告中的比较列当成往年已发布的独立版本。

## 公式

| `PeriodMetric` | 计算方法 |
| --- | --- |
| `Reported` | 直接读取 `Current`，保留其期间或时点 |
| `Quarter` | 优先读取明确披露的本季列。没有该列时，首季取本期累计，其余季度取本期累计减同财年前季累计 |
| `YearToDate` | 优先本期累计。只有单季列时逐季加回同财年初或最近一份可比累计。年度合计查询第四季的累计 |
| `TTM` | 从本季往前取足四个连续单季并求和，跨年从上一财年的第四季衔接。缺一季不以年度数插补 |
| `YoY` | 流量用单季和上财年同季比较，期末余额用两个相应季末比较 |
| `QoQ` | 流量比较相邻两个单季，期末余额比较相邻两个季末。首季和上一财年末季可比较 |
| `YTDYoY` | 本年累计流量和上财年相同进度的累计比较 |

比较定义的出处为国家统计局网站（[www.stats.gov.cn](https://www.stats.gov.cn/)）的[同比与环比](https://www.stats.gov.cn/zs/tjws/tjbk/202301/t20230101_1912960.html)。滚动窗口采用连续四季，见[交易所公布的统计指标说明第 38 页](https://www.sse.com.cn/lawandrules/regulations/csrcannoun/c/10117495/files/18451ca208334c52838ae556b8ca9078.pdf#page=38)。此处给出按本 SDK 定义的未季调结果，不对应每家供应商的全部口径。

- 金额统一到报告币种主单位，精确加减。`Current` 和 `Base` 各自保留金额、期间、公式和原始 `Inputs`。按 `Sign` 对每项 `Item.Amount.Normalized.Number` 加减即可复算。`Filing` 保留所选版号、来源定位和公开时间。单季列与累计列共存时各按对应口径取用，不强制改写其中任何一个。
- 差额 `Change = Current.Number - Base.Number`。基期为正时 `Rate = Change / Base.Number`，以小数比率输出，0.2 表示 20%。最后一步保留 8 位小数，恰好一半时取偶。基期为零报 `model.ErrDivisionByZero`，负基期报 `finance.ErrNegativeBase`，两者均保留差额且 `Rate == nil`。期初余额仅支持 `Reported`。余额不求和。
- 所求列未提供、为空或明确未披露时，只允许按表中其他列的完整证据精确推导。原表保持原样，显式的空项保存在 `PeriodAmount.Gaps`，不能充当加数。`Reported` 始终只取原列。明确不适用、冲突、金额或期间错误不会改走另一列。缺报、未公开、其他币种或合并范围都不能补入当前范围。无法确定公布时点时报 `model.ErrTimeUncertain`。
- 有本期但没有有效基期时，保留本期和 `Issue`，不伪造比率。没有本期则只返回该指标的失败项。可以用 `errors.As(failure.Err, &input)` 提取 `var input *finance.InputError`，定位必需的报告范围、原列和缺数原因。应遍历 `Records` 中的 `Metric`，并检查全部 `Failures`，不能按请求下标取值。

## 手工复算

运行 `CGO_ENABLED=0 go run ./examples/periods`。[示例](../examples/periods/main.go)使用自编的六期累计营业收入。第一年为 100、300、600、1000，第二年为 160、400。还原的单季值分别是 100、200、300、400、160、240。

到第二年第二季，滚动合计为 300 + 400 + 160 + 240 = 1100。单季同比为 40 / 200 = 0.2，环比为 80 / 160 = 0.5，累计同比为 100 / 300，输出 0.33333333。若缺第一年第三季，其他季度的有效本期数据仍可读，滚动合计报告缺口。若第二年首季在盘后更正为 180，半年累计未变，则本季为 220，滚动合计仍是 1100。公告前一秒查询仍取 240。

[回归用例](../finance/periods_test.go)覆盖断档、范围变化、单季明细、负基期和跨年余额。另在独立 Go 模块中对照 12 种财年起始月、累计与单季两种输入、跨闰年的 8 个季度，单季、累计及连续窗口共核对 504 个金额。该组是确定性合成测试。

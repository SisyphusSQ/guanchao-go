# 基金份额净值、收益与历史排行

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/fundnav`。[合成示例](../examples/fundnav/main.go)展示同类 A 份额的年初以来收益。甲除息后每份净值降至 0.90，每十份分红 1，期末净值 0.99。假设按除息后净值立即再投，甲、乙收益均为 10%，并列第一。丙期末暂停赎回，仍可看收益。丁中间缺一天，无收益值，整批返回 `partial`。

## 输入和查询

先建[基金目录](funds.md)，用 `fund.NewNAV(source, directory, records)` 录入同一来源的自备 `[]fund.NAVRecord`。需要可核实的份额身份和分类。来源填自有公开标识。[获权直连](reported-nav.md)可另取来源净值，再按独立证据确认披露版本。目录和净值账本按调用方输入工作，不执行申赎。

| 字段 | 约定 |
| --- | --- |
| Key、Currency | 稳定份额键和份额计价币种。逐日核对目录中的产品、份额、分类和币种。QDII 份额按实际币种处理，不作汇兑 |
| Day、Published、Version | 估值日、本版实际公开时间和版本标识。同一份额同日的多个版本按 AsOf 选择最新可知整行，完全重复的行只记一次，不拼接旧字段 |
| Subscription、Redemption | 估值日适用的申购、赎回状态。Open、Limited、Suspended 分别表示开放、受限和暂停，空值表示未知 |
| Values | 普通份额使用 `NetValues`。Unit 和 Cumulative 分别为单位和累计净值，金额用份额币种的主单位。DailyChangeRatio 为来源报告的日变化小数比率，填报时要注明 ChangeBasis |
| Values.Dividend | 该净值日除息，每 PerShares 份派现金 Cash。每十份派 1 填 Cash=1、PerShares=10。已确认无分红时显式填零和正的份数，nil 表示未知。不要把分配基准日当作除息日 |
| Money | 货币基金使用 `MoneyValues`。IncomePerTenThousand 是当日每万份收益金额，Annualized7DayRatio 是来源七日年化小数比率。两者独立，缺项仍返回另一项。Principal 是每份本金，DailyReinvestmentRef 是每日结转并再投的证据编号 |

一行只填 Values 或 Money。分红、申赎状态等字段若晚于净值获知，应按各自可用时间提交新版本，不得把信息提前。时刻可精确到带偏移的 `model.Instant`。只有日期时用 `model.Publication{Day: day, Zone: zone}`，同日内无法确认披露先后。中国内地市场正式净值不能在上海时区该业务日开始前已公开。跨境产品应核实来源净值日的定义，不能把境外交易日或文件下载日直接替作净值日。见[时间约定](time.md)。

```go
r, err := nav.Lookup(ctx, fund.NAVQuery{Key: key, Days: valuationDays, AsOf: cutoff})
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, item := range r.Records {
    x := item.Value
    fmt.Println(x.Day, x.Published, x.Version, x.Currency, x.Values, x.Money)
}
```

Days 需严格递增。逐日精确匹配，未公布和缺日分别可用 `errors.Is(err, fund.NotPublished)`、`errors.Is(err, fund.MissingNAV)` 识别。日期级披露不确定、同刻版本冲突按 `model.ErrTimeUncertain`、`model.ErrVersionConflict` 判断。来源零净值保留原值并报告 `fund.InvalidNAV`，不用作收益计算或折溢价分母。遇到 `model.ErrPartial` 时检查 Records 和 Failures 的日期，不按数组下标拼接。无已知覆盖时返回 `model.ErrNotCovered`。

## 排行窗口和样本

`nav.Rank(ctx, fund.RankQuery{...})` 的 `Records[0].Value` 是一份 `Ranking`。Criteria 保留输入口径，Ranked 为入选样本，Excluded 为排除样本。仅在成功或部分成功时读取。

- Samples 显式列出同市场的不同份额键，禁止重复。Categories 填可比组的完整标签集合，Class 和 Currency 限定份额类别和币种。逐日核实，不能只因都带 Index 标签就把普通指数和跨境指数同排。资料不含可比细类时，调用方应补充分组依据后再比较。
- Days 必须由调用方按产品估值安排给出完整可比日期序列，首日为基准，末日为共同截止日。缺失所需净值、在来源中发现未列入的可见中间估值日或期间发生份额和产品变动时不拼接。若来源与输入日历都漏掉同一天，SDK 无法发现，不能据此断言历史完整。
- Period 取 OneDay 时给连续两次估值。Interval 表示指定阶段。YearToDate 以去年 12 月最后一次估值为基准，其余估值日在今年。SinceInception 要求所有入选份额的实际成立日与共同基准日相同，不能拿产品成立日替代后增份额的成立日。货币收益需要逐自然日连续资料，包括周末及节假日。
- 截止日的申购和赎回必须都开放才能排名。受限或暂停标为 Restricted，未知标为 UnknownAccess，可算出的 Ratio 仍返回。历史期内曾暂停而期末已开放的份额仍可比较，前提是净值证据完整。该规则限定可比样本，不表示投资者实际可交易。

### 计算口径

令 `Nᵢ` 为第 i 个估值日的单位净值，`Dᵢ = Cash / PerShares` 为每份除息现金。以首日为 0，计入第 1 至 n 日的变动。所有 Ratio 均为小数比率。累计净值和来源日变化仅作原始观察，不进入下列公式。

| Method | 区间计算 | 限制 |
| --- | --- | --- |
| UnitChange | `Nₙ / N₀ − 1` | 只看单位净值，不含分红 |
| CashReturn | `(Nₙ + ΣDᵢ) / N₀ − 1` | 现金不再投，各日须有分红或确认为零的证据 |
| Reinvested | `∏((Nᵢ + Dᵢ) / Nᵢ₋₁) − 1` | 假设除息日按除息后的净值立即再投，忽略费用、税款、到账差异和份额取整 |
| MoneyIncome | `Σrᵢ` | 按固定本金计算，`rᵢ = IncomePerTenThousandᵢ / (10000 × Principal)` |
| MoneyReinvested | `∏(1 + rᵢ) − 1` | 逐日确认 DailyReinvestmentRef 后才能复合。按月结转或仅有七日年化时不套用 |

货币类要求全窗口每份本金一致、为正且每日收益完整。分数精确计算，按实际收益降序排列，完全相等按请求顺序并列，采用 1、1、3 的竞争排名。Ratio 最后保留 12 位小数，正好一半时取偶。显示值相同可能仍有不同名次。

### 排除和客户端

`Performance.Reason` 给出首个排除原因，`On` 定位对应日期，`Established` 在已知时给出份额成立日，Place=0 为未参排。新成立、已知类别或币种不同、已确认的申赎限制等属于明确排除。未知份额、缺净值、未知分红或本金、缺少再投依据、缺失状态、版本冲突等同时标为部分结果。此时 `Failures` 用从 1 开始的请求序号及日期定位，未算收益用 nil。入选数可为零。

| 能力 | 仅本机 | 指定已获准环境 | 端点 | 方式 |
| --- | --- | --- | --- | --- |
| fund.nav | nav.RegisterNAV | nav.RegisterNAVFor | fund.NAVEndpoint() | model.MethodCustom |
| fund.rank | nav.RegisterRank | nav.RegisterRankFor | fund.RankEndpoint() | model.MethodCompute |

两个端点分别注册。个人服务器定时调用时，令 `env := guanchao.Server | guanchao.Scheduled`，客户端用 `guanchao.WithEnvironment(env)`，按需要调用 `nav.RegisterNAVFor(client, env)` 或 `nav.RegisterRankFor(client, env)`。注册排行前应核实用于计算的目录和净值资料允许该用途。排行计算直接读取已提供的内存资料，不会自动开放目录或净值查询。不同环境的同一路径须一次列全，详见[客户端接入](client.md)。

两者均为日粒度，使用同一已注册来源和 `model.AssetFund`，包括 ETF 份额。场内交易行情另用交易工具标识。

## 证据和限制

### 对照净值公告和更正

2026 年 12 月 31 日在[指定提交](https://github.com/SisyphusSQ/guanchao-go/commit/1c63f66208bde5b9f466cd65d01bc4b9b3754b70)的独立 Go 工程中，关闭网络并手工录入公开材料中的必要字段。工程未使用本地替换。下列结果只核对所列资料。档案日用于按上海日期回放，不能证明当年本人已取得该版或来源首次发布的时分。

- 对照国海富兰克林[2017 年末](https://static.cninfo.com.cn/finalpage/2018-01-02/1204301585.PDF)和[2019 年半年末](https://static.cninfo.com.cn/finalpage/2019-07-01/1206413011.PDF)公告第一部分，分别读取新机遇 A/C、恒瑞 A/C 和中小盘的单位净值与累计净值。十组原值按各自份额、估值日和版本返回。其中八组另用[定期报告](fund-size.md#report-samples)里的资产净值除以期末份额，按原报保留三位小数，结果与单位净值一致。新机遇 2019 年半年末两组只核到净值公告。
- 目录的完整性只限上述五个明确份额和两个指定日期。相同输入用于整个市场时，目录不完整，十次 `ReportedNAV.Disclose` 均拒绝由单一候选确认身份。另查样本缺少的 2019-06-26，五个份额均保留缺口，两期公告的原值仍可读取。
- 中小盘 [2018 年报 §7.4.11](https://static.cninfo.com.cn/finalpage/2019-03-29/1205984091.PDF)与 [2019 半年报 §6.4.11](https://static.cninfo.com.cn/finalpage/2019-08-28/1206656373.PDF)列出两次除息，分别为 2018-12-10 和 2019-06-26。每份现金合计为 0.3224 元，两个估值日的「累计净值减单位净值」变化为 0.3220 元，相差 −0.0004 元。原报只保留三位小数，差异原因未确认。保留两列原值，不按分红倒推累计净值，也不把期间分红填到期末净值日。

天治中债 0–3 年政策性金融债指数的[合同生效公告](https://www.chinanature.com.cn/upload/fck/userfiles/file/1747788578462-tzzz0-3nzcxjrzzszqtzjjjjhtsxgg.pdf)列明 A、C 类代码 022650 和 022651。[净值更正公告](https://static.cninfo.com.cn/finalpage/2025-05-27/1223685219.PDF)说明 2025-05-26 当日重新报送。没有原版数值和两次报送时刻，只能核对更正后两列各八位小数。以 5 月 27 日档案日为该版依据，回看 26 日未覆盖，27 日 15 时仍不能确定，28 日可读到更正值。不能将更正版提前用作 26 日已知的原值。

### 其他样本及待验范围

- **自编输入**　运行 `CGO_ENABLED=0 GOWORK=off go test ./fund`，见[净值用例](../fund/nav_test.go)。分别核对净值价差 −1%、现金分红 9%、除息再投 10%，另测并列、舍入、停赎、新份额、缺日、期中变更、七日年化与每日结转、跨时区修订。仓库外独立模块另外按整数分数复算三组自编样本，普通再投 10%、货币每日结转再投 0.050006%、美元份额净值变化 −2.5%。
- **公开单项事实**　2026 年 12 月 29 日用独立模块手工核对[上证 50 ETF 分配公告](https://www.chinaamc.com/upload/resources/file/2025/12/09/442028.pdf#page=1)的分配基准日单位净值，另核每十份方案到每份的换算，未把未来分红计入基准日。按[华夏现金增利历史示例](https://www.chinaamc.com/portal/cn/hxxc/huaxiaxianjinzengli/index.html)分别核对万份收益与七日年化的单位，未假设每日复投。按[华夏纳斯达克 100 ETF 季报](https://www.chinaamc.com/upload/resources/file/2026/01/22/cb2fbc3dc0f5470490120d783bd350f6.pdf#page=3)核对 2025 年末的单位净值与报告送出日，期末尚不能用这份报告。报告时间不能证明每日净值首次公布的时间。
- **范围**　未取得完整的获权历史库、实际跨市场逐日披露延时、全市场排行或完整分红再投原件。仅支持自备输入，[天天基金](sources/access.md#s36)内置路径未开通。真实整窗对照需对应份额的历史目录、连续净值、分红、结转及申赎证据，并保留各版实际公开时间。

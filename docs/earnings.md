# 业绩披露与财务指标

在仓库根目录运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/earnings`。[示例](../examples/earnings/main.go)从合成的单侧预告开始，经过修正和快报，到正式净利润为 −50 元。用正式营业收入 1,000 元复算净利率，得到 −0.05。预告区间不取中点，快报和正式数不互相覆盖。

## 查看当时已知的披露

`finance.NewDisclosures(source, rows)` 接收获权使用的结构化记录。每个 `Notice` 对应一份公司披露，用[报告键](filings.md)区分证券、目标会计期间、合并范围、币种和会计准则。公开时间 `Published` 与目标期分开填写，`Reference` 保留可公开的定位。公司预告和快报均不作为机构预测。

| 阶段 | 记录方式 |
| --- | --- |
| `Guidance` 业绩预告 | `Band.Point` 保存单点，区间给 `Lower` 和 `Upper` 中的一项或两项。亏损带负号，按实际数值由小到大排列。缺少一侧留空 |
| `Flash` 业绩快报 | 保留初步核算的单点值，使用快报自身公开依据 |
| `Formal` 正式报告 | 原样保留实际披露的单点指标。原表字段另见[三表](financial-statements.md)，不以 SDK 计算值回填 |

`Figure.Label` 保存原字段，`Account` 和 `Indicator` 二选一。用 `Basis` 标出扣非等附加口径。每股收益保留币种，`Indicator.Per()` 为股。百分数使用 `UnitPercent`，比值使用 `UnitRatio`，区间两端可用不同倍率的同种量纲。明确的空值用带缺失原因的 `Point`。`Prior` 保存来源采用的比较期与数值，`Change` 记录原披露的变动比率，`Direction`、`Reason` 保留披露分类和原因。不要用计算结果猜测缺失的方向、原因或增长率。

同一阶段修订时写入新版本的全部字段，`Replaces` 指向被更正的上一版。两个阶段在同一天发布时仍各自选版。`Lookup` 默认按预告、快报、正式报告分组，每组取截止时可见的最新版。`History` 为真时组内由旧到新排列，并显式报告缺失的前序版本。

```go
q := finance.DisclosureQuery{Report: report, AsOf: cutoff, History: true}
r, err := index.Lookup(ctx, q, finance.Guidance, finance.Flash)
for _, row := range r.Records {
    n := row.Value
    fmt.Println(n.Stage, n.Version, n.Reference)
}
return err
```

某一阶段既无可见记录也无可知证据时，缺失和只有未来记录都按 `model.ErrNotCovered` 处理。多阶段中仍有资料时保留 `Partial` 和各阶段的失败原因。仅有披露日的公告在当地当天返回 `model.ErrTimeUncertain`。版本分叉和同版内容不一致返回 `ErrFilingConflict`。这些限制见[回放测试](../finance/notices_test.go)。可用 `RegisterGuidance` 与 `RegisterFlash` 分别注册 `GuidanceEndpoint()`、`FlashEndpoint()`，选择 `model.MethodCustom`。正式指标直接通过 `Lookup(ctx, q, finance.Formal)` 查询。

## 用正式报表复算

`Book.Ratios(ctx, RatioQuery{Report: k, AsOf: t, Indicators: ids, Capital: basis})` 只计算显式选择的指标。`Book.RegisterRatios` 将 `RatioEndpoint()` 注册为 `model.MethodCompute`。输出标为 `OriginDerived`。计算使用截至该时点同一报告键和版本的[报表](financial-statements.md)，期间流量用当期全段，余额用期末，未年化。其他期间变换见[单季与 TTM](periods.md)。

| 指标 | 采用的分子、分母及结果 |
| --- | --- |
| `GrossMargin` | （营业收入 − 营业成本）÷ 营业收入 |
| `NetMargin` | 净利润 ÷ 营业收入 |
| `DebtRatio` | 期末负债合计 ÷ 期末资产总计 |
| `CashMargin` | 经营活动现金流量净额 ÷ 营业收入 |
| `CashToProfit` | 经营活动现金流量净额 ÷ 净利润 |
| `MeanROE` | 归母净利润 ÷ 期初期末归母权益算术平均值。仅合并表可用。分子分母同时乘 2，期初取比较列且须对应报告期首日前一天 |
| `WeightedROE` | 归属于普通股股东的当期净利润 ÷ 同口径加权平均净资产 |
| `BasicEPS` | 归属于普通股股东的当期净利润 ÷ 发行在外普通股加权平均股数，结果为报告币种主单位每股 |
| `DilutedEPS` | 只读披露。请求复算时报告 `disclosed_only`，不以基本每股收益替代 |

加权口径的 `CapitalBasis` 必须匹配当时可见的正式利润表及版本，且有独立的公开时间和依据。`OrdinaryProfit`、`WeightedShares`、`WeightedEquity` 来自报告或有据可核的同口径补充资料。每个指标只用所需字段。不把期末股数当作期间加权股数，也不默认归母利润全部归普通股所有。参见[财政部每股收益准则](https://kjs.mof.gov.cn/zt/kjzzss/kuaijizhunzeshishi/200806/t20080618_46247.htm)与[加权净资产口径示例](https://static.cninfo.com.cn/finalpage/2022-04-22/1213021972.PDF#page=27)。

`Ratio.Inputs` 保留表种、版次、原始行、单位和转换结果，加权项目另保留 `IncomeFiling` 与 `Capital`。`Formula`、`Numerator`、`Denominator` 供复核。金额先按报告币种主单位归一，计算到最后一步才按 8 位小数舍入，恰好一半取偶。除每股指标外返回小数比率。负分子照算，零分母与负分母分别报 `zero_denominator` 和 `negative_denominator`。期初列缺失、不同版本、加权要素不足、单位不明或时点不可证均不补数。检查 `Failures` 以及每项 `Issue`，只有非空的 `Value` 才可用于下游计算。无法取得任何输入时仅有失败项。

[手算用例](../finance/ratios_test.go)中归母亏损 40 元，期初期末归母权益为 600 元和 800 元，算术平均口径为 −80 ÷ 1,400 ≈ −0.05714286。同一合成样本的普通股亏损 36 元，按 750 元加权权益、300 股加权股数，结果分别为 −0.048 和每股 −0.12 元。另一例核对现金净流量 125 元与净利润 200 元的比值 0.625。

## 真实披露回放的边界

2026-12-29 在独立 Go 模块中，人工核对骑士乳业 2024 年度的[首次预告 2025-006](https://www.bse.cn/disclosure/2025/2025-01-24/b3d580cebad14b84a37a49e6eeed2835.pdf#page=1)、[修正 2025-008](https://www.bse.cn/disclosure/2025/2025-02-28/d8d73460358c464d93f28bb8dfa4a7a2.pdf#page=1)、[快报 2025-009](https://static.cninfo.com.cn/finalpage/2025-02-28/1222676085.PDF#page=1)和[正式年报](https://static.cninfo.com.cn/finalpage/2025-04-25/1223332377.PDF#page=9)。使用披露时的北交所证券代码，按三次公告日期各取前一日、当日和次日中午，从后往前核对 9 个时点、15 次可见版本。三个公告日的盘中可见性均保持不确定。同日修正与快报一个按万元、一个按元披露，换算后仍相差 4.43 元，两个原值均保留。

公开仓库只含上述定位、核对结论及自制用例。核对范围不包含自动下载、整份公告解析、全市场覆盖或真实加权资料的完整性鉴定。

## 预告原报、快报与撤回

[本人已获权的两个独立产品](sources/quantsonar.md#earnings)按 `quantsonar.BusinessQuery` 查询证券及报告期末。`ForecastEndpoint` 保留预告类型、首次公告日、本次公告日、万元上下界、变动百分数和上年归母净利润。允许财年结束前发布预告。`ExpressEndpoint` 保留元、元每股、百分数及原更新标识，不能将稀释口径当作加权。`yoy_net_profit` 按供应商列名“去年同期净利润增长率”保留，不用它反推本期原值。缺数看 `Missing`，不从区间反推同比。报告主体、币种、完整指标口径和修订关系仍须与实际公告核对。

产品没有稳定公告编号。读取结果仅是供应商原报。逐项确认真实公告后，另按 `Notice` 填写 `Reference`、`Version`、`Published` 及财务口径。不能以证券加期末、更新标志或首次公告日充当这版的凭据。日期级记录无法证明盘中可见。已核实的撤回使用独立公告，`Withdrawn: true`、`Replaces` 指向原版本，`Figures` 留空。截止在撤回前仍见原版，撤回后读到撤回标志；`History` 可查看两次披露。来源空报或缺项不推断为撤回。`Notice` 新增可选字段，按位置初始化的调用改具名，旧版不可读取撤回记录。

2026-12-31 在独立模块对照三所实际披露。除上述骑士乳业预告、修正和快报，还核对了寒武纪 2025 年度[预告](https://static.cninfo.com.cn/finalpage/2026-01-31/1224959389.PDF)与[快报](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=11974953&stockid=688256)，以及立讯精密[财年结束前发布的预告](https://static.cninfo.com.cn/finalpage/2024-10-26/1221522034.PDF)。6 个披露当日的盘中时刻都保留不确定，随后均能定位相应版本。骑士乳业同日两种披露相差 4.43 元，未经改写。撤回仅有受控验证，未核实线上账户或撤回原件。

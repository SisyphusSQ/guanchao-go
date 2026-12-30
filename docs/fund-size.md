# 基金份额数量和规模变化

[示例](../examples/fundsize/main.go) `go run ./examples/fundsize -product fund` 可改选 `etf`。默认只核对调用条件。持有人确认个人程序、当前服务器环境及可用额度后，设对应私有环境变量 `LIXINGER_TOKEN` 或 `QUANTSONAR_API_KEY`，显式加 `-online -server` 才查询一次。只输出状态与数量，遇部分结果以非零状态退出。

## <a id="lixinger"></a>理杏仁公募基金

上海 2026-12-31 核对[份额及规模](https://www.lixinger.com/api/open-api/html-doc/cn/fund/shares)。按[账户和额度](sources/lixinger.md#lixinger)单独选择 `lixinger.FundSizes`。与本人同客户端其他产品共用单并发及显式滑动窗口。单次 POST，固定产品地址。仅限已确认的个人非商业研究，不推定留存和展示许可。

- `FundSizeEndpoint()` 对应 `fund.reported_size`。使用 [FundDailyQuery](reported-nav.md#lixinger) 指定六位来源代码、核实过的币种、递增业务日和正的行数上限。区间最多十年，按最近行数返回。无代码回显时按请求归属，检查 `Echoed`。日期向上海时区转换。
- `s`、`as` 是场内外总份额、总资产规模。是否覆盖全部份额类别仍需确认。`et_shares`、`et_as` 是场内列。可只报场内，不能拿它补总量。缺总量或场内两列仅有其一时，保留其他数据和 `fund.ErrMissingSize`。
- 公开字段未指明倍率。原数保留并报告 `model.ErrUnitMismatch`。独立核实口径和单位后才可用 `v.Measure(channel, quantityUnit, amountUnit)`。渠道为空选择场内外合计，`fund.Exchange` 只选场内。不会推算场外份额。没有披露证明时不要把数据日期当作报告公布日。

## <a id="quantsonar"></a>QuantSonar 沪深 ETF

上海 2026-12-31 核对 [REST 产品](https://quantsonar.com/docs)、[调用档位](https://quantsonar.com/capabilities)和 [OpenAPI](https://quantsonar.com/openapi.json)。`quantsonar.ETFSizes` 对应 PRO 的 `share_size`。限已获本人研究、服务器及该产品权限的账户。[单客户端共享额度](sources/quantsonar.md#quantsonar)中 PRO 按每分钟 200 次控制间隔，混选 FREE 时全部按每分钟 30 次和滚动 24 小时 100 次控制。其他进程共用同账户预算，不擅自开通、共享或分发。

- `ETFSizeEndpoint()` 对应 `etf.reported_size`。用 [ETFDailyQuery](reported-nav.md#quantsonar) 传已核人民币计价 ETF 和交易日。单次 GET `/v1/etf/share-size`，逐行核对场所、带后缀交易代码与 `trade_date`。
- `total_share` 和 `total_size` 按万份与万元保留，分别使用 `model.UnitTenThousandFundShares`、`model.UnitTenThousand`。`nav` 和 `close` 分开存放，不用收盘价估算资产净值。缺少版本与公开时刻，原报并不证明相同名称或相同代码覆盖同一组份额。

两个入口都按精确日期取数，空响应返回未覆盖。行冲突及缺列保留其余数据与错误。理杏仁达到所设行数、QuantSonar 触及 6,000 行警戒线，返回截断提示。遇拒权或限流立即停止。仅在权限和预算恢复后缩小区间另查，不自动换源。

## 同口径比较

通过[份额目录](fund-reference.md)和获权报告确认产品、类别及期间。向 `fund.CompareSize(before, after, cutoff)` 传入相同来源下两份已选定的 `fund.SizeReport`，返回两期余额的精确十进制差值。采集时刻与披露时刻分开，日期级披露在当日内不作已知判断。

1. 产品合计填完整 `Covers`，单份额仅填 `Share`。渠道为空限已确认的全渠道。两期须有相同的份额范围、渠道和 `Basis` 统计口径。资产净值、总资产及份额市值不得混用。
2. `Published` 和可选 `Revised` 约束可见版本。`Reference` 指向版本与延续依据。后期的 `ComparableSince` 须能追溯到前期日或更早。发生合并、折算、份额类别或统计范围改变就重设，无法确认时留空，比较将报 `fund.ErrSizeScope`。函数不自行查公司行动或从两行相似字段认定延续。
3. `Shares` 归一成份，`Assets` 归一成原币主单位，分别用后期余额减前期余额。两期币种不同只保留可比的份额变化，不换汇。缺一列仍可取得另一列和错误。余额变化不能认定为净申购金额，资产规模变化还包含净值变动等因素。

独立核对采用招商中证白酒指数证券投资基金 [2025 年中期报告](https://static.cmfchina.com/fundarticle/20250828/20017889686809.pdf#page=7)与[年度报告](https://static.cmfchina.com/fundarticle/20260331/20021320893072.pdf#page=7)。按两期 A、C 类分别复算份额与资产净值，核对产品合计，并查看[年报第十节](https://static.cmfchina.com/fundarticle/20260331/20021320893072.pdf#page=62)的拆分栏。用报告送出日期作日级回放假设，不能证明首次公开时刻。

[同口径比较](../fund/size_test.go)、[理杏仁](../lixinger/fund_size_test.go)与[QuantSonar](../quantsonar/etf_size_test.go)有受控验证。两条接口尚无本人获权实测。恢复后以无本地替换独立 Go 工程在个人服务器上核两市及多份额产品，比较真实数字、单位、范围、披露时点、场内列、截断和权限异常。展示与留存另核。

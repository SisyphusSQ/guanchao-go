# 贵金属参考价及能源资料

## <a id="nbu"></a>乌克兰国家银行记账价

相对 v0.1.0 新增 [nbu](../../nbu/client.go)。查询 `nbu.ReferenceEndpoint()`，准入路径 `nbu / UA / commodity.metals_reference / day / online`。只取乌克兰国家银行（National Bank of Ukraine）公布的投资贵金属记账价。该价没有买卖方向、盘中成交时刻、交易日、夜盘归属、结算或交割月。它不描述伦敦或纽约交易市场。

| 来源 cc | r030 | 计价品种 |
| --- | --- | --- |
| XAU | 959 | 黄金 |
| XAG | 961 | 白银 |
| XPT | 962 | 铂 |
| XPD | 964 | 钯 |

- [政府数据目录](https://data.gov.ua/dataset/c0e4da17-2e98-4cfd-90c0-03f32a17189b)列出 JSON 与 XML 产品，更新频率为日，标明 Creative Commons Attribution。来源见 [National Bank of Ukraine](https://bank.gov.ua/)。按目录标示的[署名许可](https://creativecommons.org/licenses/by/4.0/)保留发布机构、原始链接和许可，说明已选择记录、调整日期格式。仅审查本人非商业研究，允许 Local、Server、Scheduled 按需低频阅读，无注册、付费或密钥。示例不保留响应，不提供转发、对外展示、代理或建库服务。没有核到公开配额或服务可用性保证。
- [区间请求说明](https://bank.gov.ua/admin_uploads/article/Instr_API_KURS_VAL_data.pdf)及[品种清单](https://bank.gov.ua/admin_uploads/law/Oder_28032025_298-no_list_eng.pdf#page=3)分别用于核对字段及代码。按[央行 2024 年财务报表](https://bank.gov.ua/admin_uploads/article/NBU_2024_consolidated_fsu_eng.pdf?v=13#page=134)记录单位。`Reference.Price` 的币种是 UAH，单位为货币主单位，`Per=troy_ounce` 表示每一金衡盎司。要求 `units=1`，`rate` 和 `rate_per_unit` 均为数值且相等。结果保留前一字段的十进制精度。忽略其他外汇行。
- `exchangedate` 为 `Effective` 生效日，`calcdate` 为 `Calculated` 计算日，均按 `Europe/Kyiv` 的日期解释。二者可以跨周末或跨年。它们不能证明当日何时已知。不会把日期补成零点，按前值填补缺口，或把未来的生效日算作今日。`Meta.Collected` 是取得本次响应的时刻，`Delay` 未知。没有首发及后续修订的历史快照。

显式传入 `admission.PersonalResearch`，需可信的单跳传输。`Query.Dates` 和 `Query.Metals` 都是非空不重复列表，按日期再按品种的请求顺序返回。一份查询的首尾日期最多覆盖七个自然日，SDK 每客户端限单并发，间隔至少一分钟，响应上限 1 MiB。调用方还须协调跨实例频率。这些是客户端限制。[示例](../../examples/nbu/main.go)默认离线检查。确认用途和额度后可加 `-online`，一次读取所指定日期。

```sh
go run ./examples/nbu -online 2024-12-31 2025-01-01
```

检查 `Result.Failures`。`Object` 标明品种，`Coverage.Dates` 标明生效日。没有该行或原数值未报为 `model.ErrNotCovered`，零、负、金额矛盾或计算日晚于生效日为 `model.ErrData`，错误代码配对或单位为 `model.ErrProtocol`，重复日期与品种组合标记 `guanchao.ErrKeyConflict`。仍可使用同批有效记录，此时返回 `model.ErrPartial`。全部缺失不算完整空集。不能识别的报文、重复字段、响应截断或超限使整次读取失败。`model.ErrUnauthorized` 和 `model.ErrRateLimited` 均停止访问，须先核实权限或额度，不自动重试、补值或换源。

## <a id="nbp"></a>波兰国家银行黄金文件

[NBP 黄金口径](https://nbp.pl/statystyka-i-sprawozdawczosc/kursy/cena-zlota/)是成色千分之千的黄金每克参考价，单位 PLN。保留 `Europe/Warsaw` 发布日期。仅支持调用方已有权使用的 [JSON](https://api.nbp.pl/) 资料。参阅[读取示例](../../nbp/gold_test.go)中的 `nbp.ReadGold`。传入完整数组原文、非空且不重复的日期列表、原始获取时间。每行含 `data`（YYYY-MM-DD）和 `cena`（数值）。`MethodFile` 不会发起请求。按 `nbp.pl` [条款第 2 节](https://static.nbp.pl/dokumenty/regulaminy/regulamin_nbppl_en.pdf)保留来源和发布日期、获取时间，说明有选取及格式调整。

未报日或空值是 `model.ErrNotCovered`。同日重复报告 `guanchao.ErrKeyConflict`，同批其他有效项仍可使用。零、负数或发布时间晚于文件获取日为数据错误。缺少字段、重复成员、额外字段、非法日期或混入无关响应时不会当作有效文件。未验证获权实物。`nbp / PL / commodity.gold_reference / day / online` 已暂停。首次匿名调用 HTTP 403 后即停，待官方确认本机 API 的可用条件和允许范围后再核，不以网站页面或其他入口替代。

## <a id="alberta"></a>能源与期货覆盖

[加拿大开放政府能源目录](https://open.canada.ca/data/en/dataset/6dc97b50-5bbb-482d-8dd5-c9b23cd770dc)列有阿尔伯塔政府 WCS 原油（美元/桶）和天然气（加元/吉焦）。Contains information licensed under the [Open Government Licence – Alberta](https://open.alberta.ca/licence). 目录按月更新。`alberta / CA / commodity.energy / month / online` 对应 CSV 首次匿名调用 HTTP 403 后暂停。尚未看到实际表头、期间口径或原文件里的例外条款。须先核实访问方式和产品权限，不能用于证明 WTI、布伦特、日内报价或期货收盘。

[既有金属和期货](../../derivative/)继续接收获权的具体合约资料。上述政府产品都不确定交易合约、主力、换月和延长时段。实际合约的成交、收盘、结算和夜盘仍须独立获权的行情及场次资料。不得凭品种代码拼接或推算主力。

## 开发证据

2026-12-30 上海时间，Go 1.25.0、darwin/arm64、CGO 关闭。23:43:58 NBP、23:48:03 Alberta 各一次请求被拒。23:48:00 NBU 首次结构检查，23:54:55 独立开发工程以本地替换运行一次，收到 244 行。选取 2024-12-30 至 2025-01-02 的四种贵金属，逐项独立核对代码、原数、单位和两个日期，16 项无差。2024-12-30 生效的四条计算日为 12 月 27 日，跨年 1 月 1 日生效的四条计算日为前一年的 12 月 31 日。2024 年末四个单价按分舍入后与央行年报一致。验证仅限上述参考价。

## <a id="ashareapi"></a>AShareAPI 海外商品品种日线

相对 v0.1.0 新增 [ashareapi.CommodityEndpoint](../../ashareapi/commodity.go)。仅在本人已接受[服务条款](https://ashareapi.com/terms/)并确认个人非商业用途、匿名脚本额度后使用。选 `ashareapi.CommodityBar`、`admission.PersonalResearch`，支持 Local、Server 和 Scheduled 低频查询。每次只选一项，不传 Key 或自动提额。执行[同客户端共享限额及保留政策](overseas.md#ashareapi)，不转发、不向第三方展示，不以免费日线取得收费快照或交易所其他授权。

[来源品种清单](https://ashareapi.com/futures-forex/)将以下代码分别列为 COMEX 黄金、WTI 原油和 COMEX 铜。SDK 只按上游品种查询。`CommodityDay.Series` 是供应商的查询代码，`Reference` 列的是同名标准期货的**交易所规则参考**。以下价格单位、代码根和交易场所仅供核对，未证明每行实际交割月或供应商的计价缩放。

| 来源代码与常量 | 对照品种 | 标准报价参考 |
| --- | --- | --- |
| fuGC，COMEXGold | [COMEX 黄金 GC](https://www.cmegroup.com/markets/metals/precious/gold/specs) | USD / 金衡盎司 |
| fuCL，WTICrude | [NYMEX WTI 原油 CL](https://www.cmegroup.com/markets/energy/crude-oil/light-sweet-crude/specs) | USD / 桶 |
| fuHG，COMEXCopper | [COMEX 铜 HG](https://www.cmegroup.com/markets/metals/base/copper/specs) | USD / 磅 |

[日线接口](https://ashareapi.com/docs/endpoints/kline/)固定 `period=day` 和 `count=30`，不传时间范围或复权参数。按 `date` 降序保留 `open`、`high`、`low`、`last`、`volume`、`openInterest` 六个原字段的十进制值。`last` 是该日线的收盘字段，最新行可能仍在更新。没有独立的最新成交时刻、结算价、最终定稿时间、合约月份或到期日。不得从日期推断夜盘归属，从成交量或持仓挑选主力，或把同名代码接成连续合约。`Reference.Zone` 为对照合约的美中时间 `America/Chicago`，日线标签未提供时区。

[公开示例](../../examples/ashareapi/commodities/main.go)默认不联网。确认用途及预算后运行 `go run ./examples/ashareapi/commodities -online -series fuCL`。成功读取有效行也会返回 `model.ErrPartial`，示例先打印原报和缺口，再以非零状态退出。业务侧应并列处理有效记录和失败项。

- `contract` 表示具体合约不明，可用 `errors.Is(err, ashareapi.ErrUnidentifiedContract)` 判断。`source_unit` 与 `session` 分别对应 `model.ErrUnitMismatch`、`model.ErrTimeUncertain`。没有可用原报时不可按部分成功处理。
- `Meta.Collected` 和 `Received` 是本次取得时间。`Echoed=false` 按单票请求关联，`Upstream=multi` 没有说明具体上游。`ServiceStale`、`ServiceAge`、`Degraded`、`Reason`、`RetryAfter` 仅报告服务状态，实际延迟未知。即使返回缓存行，明确标注 `rate_limited` 或 `upstream_rate_limited` 时也一并返回 `model.ErrRateLimited`，停止后续请求。
- 缺字段时对应指针为空，`Failures` 列出品种、字段和日期。有效零量保留，负成交量和负持仓按异常处理。[WTI 曾出现负价](https://www.eia.gov/TodayinEnergy/detail.php?id=43495)，价格不套用股票的正数校验。重复日期拒绝该日，错票或无法识别日期时拒绝混合结果。`range_capped` 截断标记保留 `guanchao.ErrTruncated`，不自动补发。窗口不证明日期连续或全历史完整。
- 若需交割月和交易场次，须再核合同对应关系、报价缩放、单位、时区、结算定义和相关权益。[机构档快照](https://ashareapi.com/docs/endpoints/futures/)是其他产品，没有实际调用或可用凭据。不能用上述日线通过具体合约验收。

2026-12-31 上海时间，00:03:42 白名单所列 `hf_XAU` 匿名日线返回 HTTP 422，未重试、不纳入支持清单，待供应商澄清有效参数和匿名范围。00:04:19、00:04:55、00:05:32 分别查询 `fuGC`、`fuCL`、`fuHG`。均为匿名 200、各 30 条，日期范围为 2026-11-18 至 12-30。记录有七个字段，不含报价币种、结算或交割月。该次仅核实字段和日期形态，未保存响应原文。

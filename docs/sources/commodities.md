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

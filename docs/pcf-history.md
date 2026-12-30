# ETF 历史申赎清单

先按[挂牌身份](fund-reference.md)核实 ETF 在指定日期的二级市场代码与份额，再按[产品公告与当时有效日历](cn-calendar.md)确定业务日。PCF 只说明该业务日一个申赎单位的篮子、数量和现金替代规则。它不能用于断言基金实际持仓、定期报告持股比例或指数权重。

## 按公开版本读自备档案

[示例](../examples/pcfhistory/main.go)默认在内存中构造一份自编清单，按个人服务器离线环境读取。

```sh
go run ./examples/pcfhistory
```

1. 逐份确认当前设备或服务器的来源许可、留存期限和使用方式。使用本人控制的只读文件系统，按需用 Go 的 `os.OpenRoot` 及 `Root.FS()` 限定根目录，生命周期由调用方管理。原件及索引均不入库。
2. 每个 `pcf.ArchiveFile` 记录来源下的相对路径、证券 ID、业务日、[文件格式与字符集](pcf.md#格式与来源边界)，以及独立于文件的版本信息。深圳 XML 的 `SZRoot` 按实际协议提供。取得该版时记录原始字节的 `sha256.Sum256` 及可选字节长度，查询时不要按当前文件反填摘要。摘要只能检查该版内容是否变化，不能证明发布者身份。
3. `Edition.Version` 使用非敏感版次标识，更正时用 `Replaces` 指向同标的同日被替换版。版本链必须能确定唯一的最新版本。只收录更正版时，可读已公开且已取得的更正版，更早时段仍为未覆盖。文件头的 `Version` 在沪市管理人定义文件中是传递序号，在深市是格式版本，均不自动用作披露时间或档案标识。每版独立保存 `Published` 和 `Collected`。只有披露日时必须指定发布地时区，该日之内返回 `model.ErrTimeUncertain`。来源可下载、本人已取得和已公开是不同条件，不可相互推算。
4. 用 `pcf.NewArchive(source, files, entries)` 创建只读索引，来源使用自己的标签，不允许使用内置来源名。按 `pcf.HistoryQuery{ETF: id, Days: days, AsOf: cutoff}` 查询。日期严格递增、按上海自然日列举，范围仅覆盖列明的业务日。可直接用 `a.Lookup(ctx, q)` 或由 `a.RegisterFor(c, env)` 显式声明真实获权环境，再经 `pcf.HistoryEndpoint()`、`etf.basket_history` 和 `model.MethodFile` 读取。只处理单件时可用 `pcf.RegisterFor`，旧入口 `pcf.Register` 仍只登记本机，不改变内置公告下载或使用许可。
5. 截至 `AsOf` 先选择最新可确定的公开版，再要求本人已取得。若该版尚未取到，匹配 `pcf.ErrNotReceived`。同日版本分叉、同刻冲突均不可按输入顺序选取。缺文件按 `model.ErrNotCovered`，短于已知长度按 `guanchao.ErrTruncated`，摘要不符按 `guanchao.ErrSnapshotChanged`，内容中的日期、代码或成分数不符按现有 [PCF 错误](pcf.md#错误定位和验收)处理。单份错误不能留下不完整篮子，也不更换日期、旧版或来源。其他日期可有有效记录，同时检查 `Failures` 和 `model.ErrPartial`。拒权、额度用尽、限流或取消时停止，最后一个失败范围覆盖该日至请求末日，之后的原件不会打开。
6. `ArchivedBasket` 保留版次、原始规则及申赎单位，行级元数据的采集时刻是该版取得时刻。预估现金对应业务日，上期现金及净值用 `Previous.Day`，不自行减一天。沪市标志 1 要结合市场及文件模式区分允许与退补，深市还要看实物对价、虚拟券和申购、赎回两列金额。见[现金替代标记](pcf.md#现金替代标记)。

<a id="asharehub"></a>
## AShareHub 两市成分原报

上海 2026-12-31 对照[沪市篮子](https://asharehub.com/zh/docs/etf-sh-basket)、[深市篮子](https://asharehub.com/zh/docs/etf-sz-basket)、[产品和账户说明](sources/asharehub.md#asharehub)及[使用额度](https://asharehub.com/zh/docs)。通过 X-API-Key 调用本人有权使用的明确市场产品。必须另外确认使用区域、历史范围、所属套餐、本人设备或个人服务器非交互执行许可。留存和展示权未核，默认只作本人非商业研究的内存读取，不共享、不转发。公开说明不能证明账号已获权，不代注册、购买或试用。

- 免费版需注册，按北京时间每日每 Key 100 次。Pro 和 Business 所有接口共享每分钟 100 或 300 次。以官方当期价格页和账号实际权益为准。客户端所有产品共用单并发及滚动 24 小时 100 次上限，外加的 `Windows` 只能收紧，跨进程、重启及其他应用须从同一账号预算扣除。拒权和限流立即停止，不换市场、不重试。
- `asharehub.ShanghaiBasket` 使用 `GET /v2/etf/basket/sh`，`asharehub.ShenzhenBasket` 使用 `GET /v2/etf/basket/sz`。单次仅发一只已核实的二级代码 `symbol` 和上海业务日 `trade_date`。当前按 V2 记录数组解析，场所只接受两页样例对应的 SSE 或 SZSE 标签，跨市场成分保留其原码，不以 ETF 的场所覆盖。协议变更、标的或日期不符单列失败。
- `asharehub.BasketEndpoint()` 返回 `etf.reported_basket`。检查原报 `BasketRow` 的 ETF 身份、成分代码、数量、原始替代标记和接收时刻。沪市只报单项现金金额，深市申购和赎回金额分列。供应商未给出币种、数量单位、比率倍率和替代标志对照表。缺值为 nil，不把数字标记自行转成正式清单规则。
- 交易日不等于公开、修订或获取时刻。无版本、无篮子单位，非空结果带 `ErrBasketScope`。无独立同口径总行数时另有 `ErrBasketCount`。提供 `ExpectedRows` 时以原报行数比较，不足另报 `guanchao.ErrTruncated`。空响应默认未覆盖。仅当独立确认为零行且返回空数组时才是成分明细空集，不能证明存在完整清单。错行或重复项不得合并计算。

本人另行确认 2026-07-31 对应的 510300.SH 或 159919.SZ 身份、账户权限和当日额度后，在私密环境注入 `ASHAREHUB_API_KEY`。用 `go run ./examples/pcfhistory -online` 只查沪市，改用 `-online -sz` 只查深市。每次一笔。缺件时只输出行数及错误类别，部分覆盖以非零状态退出。

## 已核事实及恢复条件

- [上证 50 ETF 两份历史招募说明书](pcf.md#历史披露中的禁止替代)披露的格式举例以一级代码 510051 示意，不能作为二级 510050 的原件。独立检查 [2006 年第 1 号第 30–31 页](https://pdf.dfcfw.com/pdf/H2_AN201903071303599718_1.pdf#page=30)和[下一版第 33–34 页](https://pdf.dfcfw.com/pdf/H2_AN201903071303599620_1.pdf#page=33)。两表序号从 1 到 50，成分代码各自不重复。按禁止、允许、必须三类计数分别为 42、3、5 和 43、0、7，必须行的固定替代金额分别合计人民币 32,854.00 元、50,115.000 元。不能用表头现金替代比例上限推导成分规则。
- M1 [交易所与管理人核对](pcf.md#交易所正式公告抽查)中九份交易所 XML 和[易方达历史文本](pcf.md#禁止现金替代实测)的脱敏汇总共 1,348 行。此次复核了原标记、分类和总行数。历史汇总不证明本版目录中的文件、原件修订次序或长期使用权。
- [交易所与管理人现有单件读取](sources/m2-free.md#market)受限于主动操作和单件许可，不在服务器枚举日期。另核对 [SparkData 的基金与 ETF 接口目录](https://www.spark-data.cn/data/operations/FundBasicInfoReport)，本次可见 54 项中未定位日 PCF，基金持股明细不作替代。[DataBull](https://www.databull.cn/docs/etf-pcf)付费 ETF 功能按代码提供最新交易日清单，未核指定历史日和后台许可。
- 此次没有 AShareHub 产品凭据或另获后台许可的真实档案。恢复时在无替换独立工程按同一主线提交，先核实账户的历史覆盖、服务器、存档及使用权限。对齐两市同日正式文件、独立总行数、不同替代规则、现金方向及每版公开与接收时间，另验缺日、拒权与更正。不得将服务商示例、历史汇总、离线自编清单或空响应当作本版实测。

# 财报披露版本和可知时间

`finance` 从使用者有权处理的资料中选择正式财报。输入是报表级的披露索引，不负责抓取附件、解析 PDF 或推断交易所公告时刻。没有披露依据的业绩预告、快报和市场预测不能登记为正式报告。表种和比较期间可对照财政部[中期财务报告准则](https://kjs.mof.gov.cn/zt/kjzzss/kuaijizhunzeshishi/200806/t20080618_46249.htm)第三至六条和[合并财务报表准则](https://kjs.mof.gov.cn/zhengcefabu/201402/t20140220_1045206.htm)。实际使用的会计口径由调用方按发行人和报告年度核实。

## 从一份报告建立索引

1. 用 `finance.ReportKey` 固定证券身份 `ID`、会计期间闭区间 `Period`、`Consolidated` 或 `Parent`、报表币种 `Currency` 和会计口径 `Standard`。合并与母公司分别建键。报告期不是发布日期。换码前后先按[历史名录](directory.md)核对身份，索引不按简称或裸码猜测同一主体。
2. 按 `BalanceSheet`、`IncomeStatement`、`CashFlowStatement` 分别建立 `Filing`。同一报告包含三张表时分别登记。每版指定独立 `Version` 和可公开复核的 `Reference`。仅修改部分报表时，对照重新披露的内容逐表登记，不自动改写其他表。不得在引用里填认证信息或私有文件地址。
3. `Published` 是**本版**的实际公开证据。首版的 `Replaces` 留空，更正版填直接前一版的标识，保留原版。与[通用版本时间](time.md)的区别在于此处每版各有一条独立的披露记录。精确时间要带 UTC 偏移。只有日期时填 `Day` 和发布地 IANA 时区 `Zone`。不填时间表示未知。
4. `Collected` 记录零次或多次取得这份材料的时刻。相同业务键、版号、更正关系、公开证据和原始定位的重复输入合并为一条，保留取得时间。它们不决定版次。严格回放不返回截止点之后的取得时刻。
5. `finance.NewIndex(source, filings)` 复制记录后可并发查询。使用 `idx.Lookup(ctx, q)`，或 `idx.Register(client)` 后将 `finance.FilingEndpoint()`、同名来源与 `model.MethodCustom` 交给 `guanchao.Query`。粒度为 `report`。可分派与确有该报告分别判断。

## <a id="environments"></a>按用途选择自备财务资料

每个端点分别声明。以下普通入口只注册本机使用的 `guanchao.Local`。需要在本人服务器定时使用时，先核实该份资料允许获取、保存和相应处理，再以 `guanchao.WithEnvironment(env)` 构造客户端，将同一环境传给指定端点的 `For` 方法。注册计算不同时开放底层报表查询。计算结果可能包含输入科目和引用，仍须核实结果展示和留存权限。

| 资料 | 本机入口 | 指定环境的入口 | 端点 | 方式 |
| --- | --- | --- | --- | --- |
| 披露索引 | Index.Register | Index.RegisterFor | FilingEndpoint | MethodCustom |
| [单表](financial-statements.md) | Book.RegisterStatements | Book.RegisterStatementsFor | StatementEndpoint | MethodCustom |
| [三表摘要](financial-statements.md) | Book.RegisterSnapshots | Book.RegisterSnapshotsFor | SnapshotEndpoint | MethodCustom |
| [期间计算](periods.md) | Book.RegisterPeriods | Book.RegisterPeriodsFor | PeriodEndpoint | MethodCompute |
| [指标计算](earnings.md) | Book.RegisterRatios | Book.RegisterRatiosFor | RatioEndpoint | MethodCompute |
| [预告](earnings.md) | Disclosures.RegisterGuidance | Disclosures.RegisterGuidanceFor | GuidanceEndpoint | MethodCustom |
| [快报](earnings.md) | Disclosures.RegisterFlash | Disclosures.RegisterFlashFor | FlashEndpoint | MethodCustom |
| [估值原报](valuation.md) | Valuations.Register | Valuations.RegisterFor | ValuationEndpoint | MethodCustom |

[离线示例](../examples/financials/main.go)只注册一份自编资产负债表。在仓库根目录执行 `GOWORK=off CGO_ENABLED=0 go run ./examples/financials -server`，不指定产品，单次运行、不联网，差额为 1 元。

```go
env := guanchao.Server | guanchao.Scheduled | guanchao.Offline
client := guanchao.NewClient(guanchao.WithEnvironment(env))
if err := book.RegisterStatementsFor(client, env); err != nil {
    return err
}
sel := guanchao.Selection{Source: source, Method: model.MethodCustom}
result, err := guanchao.Query(ctx, client, finance.StatementEndpoint(), sel, query)
```

`source` 与创建账簿时使用的来源标识一致。必须一次声明该路径获准的全部环境。同一客户端不重复注册同一路径。声明未覆盖请求环境时返回 `model.ErrUnsupported`，不读取资料。注册只处理内存中的输入，不改变[内置来源准入](sources/admission.md)，也不创建调度任务。

## 选择版本

`finance.FilingQuery` 必须给定 `Report` 和 `Kind`。下列时间模式只能选其一。需要回查旧版时，再指定 `Version`。

| 模式 | 规则 |
| --- | --- |
| 非零 `AsOf` | 只在该时刻已公开的版本中选择。精确时刻含边界，日期级公告在该地当天无法判断盘中是否已披露 |
| `Latest: true` | 在输入的实际披露中选最后公开的一版，不读取系统时钟，不接受以计划日期冒充实际披露。不能用于历史回测 |

表的会计期间精度为日，`Filing.Published` 单独保留披露精度。若 `AsOf` 在已知初版之前，返回完整空集。所选报告口径未收录、只有后期更正版而缺早期覆盖、指名版本在指定时点不可得，均返回 `model.ErrNotCovered`。无法确认的指定版本不会透露未来是否存在。

没有足够的时间依据时检查 `model.ErrTimeUncertain`，不要改用取得时间或报告期末。可见版本若出现同版不同出处、分叉或前后次序冲突，检查 `finance.ErrFilingConflict`。同一精确时刻多版无法分先后时检查 `model.ErrVersionConflict`。失败按证券、表种和期间定位。只保留较新的连续版本时，查询结果保留 `Replaces`，不能由此认定更早原件也在索引中。指定旧版可追溯原始依据，不能自动消除整条链上的冲突。

字段已取得时，可按[三表字段与季报快照](financial-statements.md)登记原始单位、比较列和缺数依据。

## 复核

[合成示例](../examples/filings/main.go)可在独立模块运行，也可从源码根目录执行 `GOWORK=off CGO_ENABLED=0 go run ./examples/filings`。15 点返回 `v1`，17 点到达更正披露时刻返回 `v2`。测试另覆盖重复下载、母公司隔离、仅有采集时间、未来版号、缺口和矛盾更正。

2026-12-29 的独立本地核对采用[初报提示](https://static.cninfo.com.cn/finalpage/2025-04-25/1223264181.PDF#page=1)、[更正说明](https://static.cninfo.com.cn/finalpage/2025-05-16/1223570883.PDF#page=1)及[重新披露的报告](https://static.cninfo.com.cn/finalpage/2025-05-16/1223570881.PDF#page=1)中的单项日期与表种事实。以当地日精度手工登记两张受影响的合并报表，分别在初报和更正的前一天、当天及次日中午查询。12 次均符合预期，两个公告日的盘中结论保留不确定。未证明精确发布时间、供应商历史覆盖或文件下载权限。原件和私有核对表不随 SDK 发布。

## 正式报告的公告链

同一公司的一份正式报告可同时提供多张表。先逐份核实披露文件的主体、证券、期间、会计准则、范围和币种，再用 [EditionHistory](../finance/editions.go) 按发行主体与 `ReportKey` 查询。传入的是本人有权使用的披露依据。由公告索引接入时，先确认 `disclosure.Record.Origin` 和 `Parent` 属于同一套编号，不能把渠道编号和跨渠道编号混接。

- `Stage` 必须明确为 `Formal`。预告、快报、预约、补充说明都不能自行升格为正式报告。`Notice.ID` 是本版报告的复合身份，`Replaces` 指向直接前件。公告日和实际生效时间 `Effective` 分开保存，缺生效证据就留空。成链依据是实际披露顺序，不能按报告期末、生效日、网页更新时间或文件名判断何时可知。
- `AsOf` 必填。结果从初版排到当时可见的更正，缺前件时保留其余证据并返回 `partial`。指定主体、证券和会计口径未收录为未覆盖。已知初版之前返回完整空集。日期精度的披露当天不会提前显示。只保留截止前最早的采集时刻，重复取得相同依据不新增版本。历史时点之后的采集不限制已公开的事实，也不会暴露未来采集记录。
- `Tables` 只登记该次报告内已核实的表。从选中记录调用 `Filing(kind)` 后，将实际取得的科目交给 [NewBook](financial-statements.md)。三表共享同一版本及修订依据，缺表报 `ErrMissingStatement`，不要沿用旧表。回退可直接使用原有 `Filing`、`NewIndex`，保留原始复合版本键和时区。

[独立示例](../examples/editions/main.go)默认离线。运行 `go run ./examples/editions` 在更正日前后查看同一口径的三表版本。已有本人授权时可选[供应商披露日历](sources/quantsonar.md#disclosure-dates)，日历本身不能替代公告。

2026-12-30 对照吉峰科技 300022 合并一季报的[披露提示](https://static.cninfo.com.cn/finalpage/2025-04-25/1223264181.PDF#page=1)、[原始全文](https://file.finance.sina.com.cn/211.154.219.97%3A9494/MRGG/CNSESZ_STOCK/2025/2025-4/2025-04-25/10955593.PDF#page=1)、[会计更正说明](https://static.cninfo.com.cn/finalpage/2025-05-16/1223570883.PDF#page=1)和[重发全文](https://static.cninfo.com.cn/finalpage/2025-05-16/1223570881.PDF#page=5)。按上海时间 4 月 24、25、26 日及 5 月 15、16、17 日中午逐点核对。初报前为空，两个披露日盘中分别不确定，另三个截止点的三表各一项均与当时版本一致。更正后资产总计与筹资净现金流各增加 1,000 万元，归母净利润不变。只核对独立提取的事实，尚缺真实线上版本链与持续消费证据。

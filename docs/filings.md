# 财报披露版本和可知时间

`finance` 从使用者有权处理的资料中选择正式财报。输入是报表级的披露索引，不负责抓取附件、解析 PDF 或推断交易所公告时刻。没有披露依据的业绩预告、快报和市场预测不能登记为正式报告。表种和比较期间可对照财政部[中期财务报告准则](https://kjs.mof.gov.cn/zt/kjzzss/kuaijizhunzeshishi/200806/t20080618_46249.htm)第三至六条和[合并财务报表准则](https://kjs.mof.gov.cn/zhengcefabu/201402/t20140220_1045206.htm)。实际使用的会计口径由调用方按发行人和报告年度核实。

## 从一份报告建立索引

1. 用 `finance.ReportKey` 固定证券身份 `ID`、会计期间闭区间 `Period`、`Consolidated` 或 `Parent`、报表币种 `Currency` 和会计口径 `Standard`。合并与母公司分别建键。报告期不是发布日期。换码前后先按[历史名录](directory.md)核对身份，索引不按简称或裸码猜测同一主体。
2. 按 `BalanceSheet`、`IncomeStatement`、`CashFlowStatement` 分别建立 `Filing`。同一报告包含三张表时分别登记。每版指定独立 `Version` 和可公开复核的 `Reference`。仅修改部分报表时，对照重新披露的内容逐表登记，不自动改写其他表。不得在引用里填认证信息或私有文件地址。
3. `Published` 是**本版**的实际公开证据。首版的 `Replaces` 留空，更正版填直接前一版的标识，保留原版。与[通用版本时间](time.md)的区别在于此处每版各有一条独立的披露记录。精确时间要带 UTC 偏移。只有日期时填 `Day` 和发布地 IANA 时区 `Zone`。不填时间表示未知。
4. `Collected` 记录零次或多次取得这份材料的时刻。相同业务键、版号、更正关系、公开证据和原始定位的重复输入合并为一条，保留取得时间。它们不决定版次。严格回放不返回截止点之后的取得时刻。
5. `finance.NewIndex(source, filings)` 复制记录后可并发查询。使用 `idx.Lookup(ctx, q)`，或 `idx.Register(client)` 后将 `finance.FilingEndpoint()`、同名来源与 `model.MethodCustom` 交给 `guanchao.Query`。粒度为 `report`。可分派与确有该报告分别判断。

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

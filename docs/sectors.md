# 按日期回放行业、概念和地域归属

`sector` 使用自备分类档案和[证券目录](directory.md)，可从证券查板块，也可从父级或直接板块查成员。查询需同时给业务日期和信息截止时刻。按成员归属核对[板块行情、资金和排名](sector-rankings.md)可使用同一目录。

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/sectors`。在[合成示例](../examples/sectors/main.go)中，证券 6 月 6 日仍在甲行业，9 日切入乙行业。按甲行业反查，成员数从 1 变为 0。10 日分类改版后名称仍为乙，但代码从旧版 B 变为新版 C，结果保留两套版本。

[行业数据来源与版本](industry.md)说明当前申万分类、历史季度结果和取数边界。[概念板块和成分股](concepts.md)说明单日双向查询及如何用 `View.Withdrawals` 区分明确调出和缺席。

## 自备输入

使用 `sector.Read(source, reader, securities)` 读取 UTF-8 JSON 数组 `[]sector.Archive`。每项是一段有证据的档案。匿名嵌入的 `Header` 字段在 JSON 中直接写在该项上。严格检查未知字段、重名键、尾随内容、日期区间及父子关系。自有标识 `source` 不放网址或凭据。

| 字段 | 写法和约束 |
| --- | --- |
| Key | Market、System、Version、Kind 四者共同区分分类。System 指分类体系，Version 是分类标准版本。Kind 取 `industry`、`concept` 或 `region`。同名、同码不跨体系或版本匹配。 |
| Dates、Snapshot | 资料明确适用的闭区间。只有当前截面时填单日并设置 Snapshot。不能把当前资料的开始日提前到分类方法发布日期。 |
| Published、Edition | Published 为这一批次的公开时间，Edition 为批次标识。同一分类、同一窗口、相同范围及快照性质的修订应整批提交。更换名称时保留旧档案，不向前覆盖。 |
| Collected | 可选，实际取得该批资料的时间。按记录保留，不能代替 Published。同版重复取得保留最早已知时刻，晚于查询截止点时不返回该时间。 |
| Scope、Complete | Scope 描述实际覆盖的证券范围。仅在该范围的字典与归属均确认齐全时声明 Complete。只核到一家公司、部分板块或截断文件时应保留 false。完整且确认为空的归属表须显式写 `Rows: []`，不接受缺表或 null。 |
| Nodes | 分类字典。Code 在本档案内唯一，Name 可空。根节点 Level 为 1，Parent 留空。其余节点须引用本版上一级代码。没有中文名时保留空串。 |
| Rows | 每条归属包含证券目录的稳定 ID、最具体的分类 Code、Enter 及可选 Leave。在自有名录中先按当时的市场、场所和证券代码确认 ID，不能依据名称猜测概念。 |
| Enter、Leave | 各自有生效日 Day 和公开时间 Published。Enter 是档案内首次确认在列的日期，Leave 是首个不再在列的日期。调样时给旧归属写 Leave，给新归属写 Enter。两者均限档案范围内。只有快照时 Enter 填快照日，不代表历史首次纳入。 |

日期写为 `YYYY-MM-DD`。精确公开时间使用带时区偏移的 `{"at":"2025-06-06T17:00:00+08:00"}`。只知公告日时用 `{"day":"2025-06-06","zone":"Asia/Shanghai"}`，当日不能断言已公开。具体规则见[时间模型](time.md)。

## 正反查询

```go
q := sector.Query{Key: key, Day: day, AsOf: cutoff, ID: stockID}
r, err := directory.Members(ctx, q)
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
view := r.Records[0].Value
fmt.Println(view.Key.Version, view.Scope, view.Issues)
for _, m := range view.Members {
    fmt.Println(m.Instrument, m.Paths)
}
```

| 目的 | 调用 |
| --- | --- |
| 查询证券当日所属板块 | 在 `Members` 的 Query 填入 ID |
| 查询板块当日所有已确认成员 | 将 ID 留空，Code 填直接分类或任一父级。两者都填只取交集 |
| 取得一套分类的完整查询截面 | ID、Code 均留空。查看 `Completeness` 和 `Issues` 后再决定是否可汇总 |
| 追溯一只证券 | `History(ctx, sector.HistoryRequest{Key: key, ID: stockID, Days: days, AsOf: cutoff})`。日期须严格递增，只返回指定日期，逐日检查适用版本和缺口 |

[自编示例](../examples/sectors/main.go)在本人服务器定时离线回放。按持有人确认的许可分别用 `RegisterMembersFor(c, env)` 和 `RegisterHistoryFor(c, env)` 开放单日归属与历史回放。用 `WithEnvironment` 传客户端所需条件，未获准的查询返回 `model.ErrUnsupported`。声明覆盖同一份输入对应的市场，不按文件内行逐一授权。不同发布方、板块类型或可用环境的资料，若许可不同请分别装载。旧入口保持本机用途，回退时停用新环境的注册。

客户端分别使用 `RegisterMembers` 和 `RegisterHistory`，对应 `sector.MembersEndpoint()` 与 `sector.HistoryEndpoint()`，能力标识为 `sector.members`、`sector.history`。选择同一个已注册的自有来源和 `model.MethodFile`，粒度为日。

- 请求的 Key 可以省略 Version，此时每天必须只有一个适用且已公开的版本。多个版本并行时需显式指定。一个版本的不同覆盖窗口不能相互重叠。同一窗口有修订时，选择截止点已公开的最新整批，不合并旧行。同刻版本冲突或仅凭日期无法定序时拒绝猜测。
- 只在已选择的窗口中应用已公开的纳入和调出。已公告但未生效的退出仍保留成员，已生效但尚未公布的退出按当时可知资料处理，不返回尚未公开的退出信息。版本、字典和成员不会在窗口结束后沿用。
- 当日结果 `View` 保留实际版本、批次、业务日、字典及缺口。每个 `Member` 只出现一次，证券标识按同一日期和截止时间从名录重新确认。每条 `Path.Nodes` 从根排列到直接归属，按板块反查只返回匹配路径。汇总共享父级时按稳定 ID 去重，不能直接累加多组成员数。
- 行业只接受一条确定的路径。若多个同层行业存在冲突，正反查询均隔离该证券。概念和地域允许多条路径，仅隔离不能确认的直接分类。完全相同的可见调整行只计一次。

## 覆盖和错误

有档案但没有符合条件的成员时，检查 `view.Members` 和完整性。来源不完整时不能据空集断定无归属。部分结果同时返回 `model.ErrPartial`，可通过 `errors.Is` 定位下列问题，`View.Issues` 保留稳定 ID、原代码和从 1 开始的行号，0 为非行级问题。

| 原因 | 含义 |
| --- | --- |
| `sector.Incomplete` | 来源未声明完整。保留已确认的路径 |
| `sector.UnknownClass` | 归属行的代码未在当版字典中出现。若查询条件本身指定了未知代码，则整日未覆盖 |
| `sector.UnknownSecurity` | 当日名录不能唯一确认该 ID。需补足涉及的场所、名录日期和披露时间 |
| `sector.Conflict` | 同一代码有不同有效记录，或行业存在并行路径 |
| `sector.Uncertain` | 调整的实际公开时刻不确定，仅留疑问行号，不显示待确认的 ID 和分类代码。同时匹配 `model.ErrTimeUncertain` |

无日期覆盖时返回 `model.ErrNotCovered`。只有其他日期快照时可进一步匹配 `sector.ErrSnapshotOnly`。目标日的档案尚未公开时可匹配 `sector.ErrNotPublished`。历史查询部分日期缺失时按 `Failures[].Coverage.Dates` 找缺日，不按返回数组下标与请求日期配对。

## 验证与权限

- **合成回放**　运行 `CGO_ENABLED=0 GOWORK=off go test ./sector`，见[用例](../sector/sector_test.go)。覆盖公告时点、生效日、调入调出、父级与缺名、多标签、证券换码、同名版本切换、同刻冲突、修订、重复行、快照越界和客户端回放。
- **发行人单项披露**　2026 年 12 月 29 日在仓库外独立消费模块手工核对[佩蒂股份 2025 年报摘要第 1 至 2 页](https://static.cninfo.com.cn/finalpage/2026-04-23/1225147579.PDF#page=2)及[内控评价报告第 1 至 2 页](https://static.cninfo.com.cn/finalpage/2026-04-23/1225147607.PDF#page=1)。以 2025 年 12 月 31 日为报告基准日，按 2026 年 4 月 23 日日期级披露处理。核对申万 2021 版的三级名称路径、直接分类代码及证券标识。前两级仅用本地标识连接已披露名称。按证券正查和按三级及两个父级反查一致，均保留 `partial`。前一日、披露前均无回填。
- **限制**　发行人披露只支持单个报告期的个例，未核实实际入选日、申万整库、正式父级代码、真实调样记录或概念地域全量历史。[申万](sources/access.md#s17)、[东财](sources/access.md#s04)和[腾讯](sources/access.md#s01)的内置路径未开通。后续需取得允许本地处理的分版字典、归属及调整记录、公开时间和范围说明，再对照实际调样前后的正反查询。

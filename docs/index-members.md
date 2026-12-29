# 按历史时点核对指数成员和权重

`index` 使用[指数目录文件](index-series.md)中的完整 `Key` 和[证券目录](directory.md)中的稳定身份。先核实两份资料的来源、许可、日期和代码体系，再回放。SDK 不下载指数商文件，不分发名单或权重表。

运行 `CGO_ENABLED=0 GOWORK=off go run ./examples/indexmembers`。[合成示例](../examples/indexmembers/main.go)的变更在 6 月 6 日公告，6 月 9 日生效。查询 9 日成员、6 日权重时，保留成员的 51.50% 还原为 0.5150。新成员权重为空，已调出成员的 0.485 仅保留在旧权重一侧。结果为 `partial`，不能作为完整组合。

## 输入

给 `index.Read` 的自备 JSON 仍为 `[]index.Series`。同一身份的所有版本放在一个条目，`Info` 记录编制方、代码、编制方法版本、计价币种、价格或收益类型、发布范围、有效区间和公开证据。新增可选的 `Members` 和 `Weights` 数组。每份文件直接填写以下字段，见[完整可运行的构造过程](../examples/indexmembers/main.go)。

| 字段 | 约定 |
| --- | --- |
| Evidence | 本版公开时间 `Published`、采集时刻 `Collected`、来源版本 `Version`。公告可早于生效日。只知道日期时必须保留发布地时区，不虚构午夜的精确公告时刻。 |
| Complete、Declared | Complete 表示来源方或资料维护方明确确认这份文件完整。Declared 是文件申报行数，缺失留空。变更文件的行数只统计变更行。完整性声明与行数比较分别核对，原始声明仍保留在结果中。 |
| Members[].Kind | `full` 表示基准名单文件，允许只取得其中一部分，此时 Complete 必须为 false。`changes` 表示变更集。Temporary 为 true 表示临时调整，不自动推测失效日。 |
| Members[].Window | Dates 是明确确认的有效闭区间。基准须覆盖回放目标日，变更要在自己的有效区间内才适用。只有当天快照时用单日区间及 `Snapshot: true`，不能自行延长。 |
| Members[].Rows | 每行 `Security` 为原码和查询范围。基准的 Action 留空，变更按 `add` 纳入或 `remove` 剔除。同一生效日的一次调整应把调入调出写在一份文件。 |
| Weights[].Day | 实测权重日，另存实际公开时间。只收单日快照，不以预告目标权重代替已测值。境内快照的披露和采集时间不能早于上海时区业务日开始。 |
| Weights[].Rows | 每行 `Security` 和 `Weight`。权重按 `model.Value` 写入，使用 `percent` 或 `ratio`。例如 `{"number":"2.50","unit":"percent"}` 还原为 0.0250。省略或 null 表示缺报，真实零用 `"0"`。 |

`Security` 给出 Market、Asset、Code，建议同时给 Venue。代码按原字符串匹配。若文件使用另一个来源的原码，填写 Provider，并在证券目录 `Entry.Codes` 提供该来源的映射。证券身份必须在同一名录内跨期稳定、每种证券唯一。

先以成分生效首日或权重日检索代码。若剔除通知使用此前的旧代码，可用 CodeDay 指明其已核实的历史日期，不能晚于该行生效日或权重日。随后按稳定 ID 查询目标日的证券标识，不把旧代码套到新证券。证券目录应覆盖所有涉及的日期与市场范围。没有唯一匹配时返回原码和行号，避免凭前缀猜场所。

## 查询和时间规则

```go
q := index.CompositionRequest{
    Key: info.Key, Day: memberDay, AsOf: cutoff, Securities: symbols,
}
r, err := directory.History(ctx, index.HistoryRequest{
    CompositionRequest: q, WeightDay: weightDay,
})
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
view := r.Records[0].Value
fmt.Println(view.MemberDay, view.WeightDay, r.Completeness)
```

| 直接查询 | 客户端注册与端点 | 来源方式 |
| --- | --- | --- |
| `directory.Members(ctx, q)` | `RegisterMembers` 与 `index.MembersEndpoint()`，index.members | `model.MethodFile` |
| `directory.Weights(ctx, q)`，此时 Day 是权重日 | `RegisterWeights` 与 `index.WeightsEndpoint()`，index.weights | `model.MethodFile` |
| `directory.History(ctx, req)` | `RegisterHistory` 与 `index.HistoryEndpoint()`，index.history | `model.MethodCompute` |

- 截止点 `AsOf` 同时用于指数资料和证券目录。先确认指数目录可见，再按生效首日和文件类型分组。同组视为同一份文件的完整版本替换，选择截至该时刻最新可知的一版。精确时刻冲突、日期级披露当天无法定序时报告冲突或时间不确定。
- 从目标日向前找最近生效的已知基准，基准已过期时不复用更老版本。以基准为起点，按生效日顺序应用之后仍在有效区间的变更。同日同时提供全量和独立变更时无法确认是否已合入，返回冲突。只有变更而没有覆盖目标日的基准时报告未覆盖。`Applied` 保留选用版本、有效区间、行数和调样原行。成员的 `Effective` 是本次回放中最近确认其在列的文件日期，不代表首次入选历史。
- 权重只取指定日期公开可知的文件。快照不跨日填充，多个版本整份选择，不拼接旧行。`Value.Source` 保留原精度和单位，`Value.Normalized` 是精确的小数比率。即使只拿到部分记录，也不按总和重标。
- 历史关联必须明确给两套日期。按稳定身份匹配，保留两日各自的场所代码。`Positions` 为成员侧，`Weight == nil` 表示无法关联。`ExtraWeights` 为权重侧多出的记录。两个日期不同，即使两份原件各自完整，也可能出现合理的差异。没有可用名单时不从权重推出成员，可单独读 `Weights`。

## 部分结果和错误

先检查 `err` 与 `Completeness`。没有历史覆盖时 `errors.Is(err, model.ErrNotCovered)` 成立，快照越界另可判断 `index.ErrSnapshotOnly`。有可用文件但存在缺口时返回 `model.ErrPartial`，检查 `Failures` 的能力名和日期，以及结果 `Issues` 的问题类型、原码和从 1 开始的文件行号。行号 0 表示文件级或关联缺口。权重文件整体缺失时检查 `Failures` 和 `WeightInfo == nil`。未取得任何权重时不生成推测的数值。

| 可用 errors.Is 判断的问题 | 处理 |
| --- | --- |
| `IncompleteFile`、`CountMismatch` | 未确认完整或申报行数不符。可用行仍返回。 |
| `UnknownSecurity`、`DuplicateSecurity` | 原码无法唯一解析，或同一文件的多行映射到同一身份。冲突行均隔离。 |
| `AbsentRemoval` | 已识别的剔除项不在此前的成员中。报告差异，保留其余已确认成员。 |
| `UncertainBase` | 变更截断或无法识别剔除项。无法证明存续的旧成员不再沿用，只保留可重新确认的纳入项。 |
| `InvalidWeight`、`MissingWeight` | 非百分数或比率、不能精确换算、来源无权重，或成员在权重文件中缺项。 |
| `MissingMember` | 权重记录未对应到所选成员日的已确认证券。 |

## 可复核证据

**自编回放**。运行 `CGO_ENABLED=0 GOWORK=off go test ./index`，见[回归用例](../index/composition_test.go)。覆盖调样公告前后、正式生效、临时调整、修订、同一证券换码、异日精确权重、部分和截断、重复和不可识别行、拒绝从单日快照回填及客户端查询。

**公开单项事实**。2026-12-29 另用仓库外独立模块手工核对，不发布来源原件或完整清单。

- [深圳证券信息有限公司 2026 年 2 月 3 日临时调样公告](https://www.cnindex.com.cn/zh_information/notices_news/2026/202602/P020260203614688667515.pdf?act_menu=2#page=1)明确了国证 1000 于 2 月 6 日调入太辰光、调出德邦股份。以公告注明的调出项作局部基准，在明确的两日范围回放，2 月 5 日保留调出项，2 月 6 日切至调入项。两日均返回 `partial`。核对的是公告涉及的这对成员，未取得独立的全量前后名单。
- [深圳证监局 2010 年 2 月 24 日投教材料](https://www.csrc.gov.cn/shenzhen/c105614/c1575563/content.shtml)以 2010 年 1 月 28 日的沪深 300 为例给出单只股票权重。单项比对招商银行的百分数与小数比率换算，结果保留原日期、披露日期和未完整标记。投教说明没有提供整份权重原件的授权。

**权限边界**。[中证](sources/access.md#s20)和[国证](sources/access.md#s21)的内置成分与权重路径仍待核。未获取或发布受限名单、权重或授权文件。若需复核全量，须分别取得允许本地核对的调整前后名单、变更公告、权重文件及其发布时间、代码字典与完整性说明。按同一方法版本验证行数、纳入剔除和异日差异，只保留获准的结论。

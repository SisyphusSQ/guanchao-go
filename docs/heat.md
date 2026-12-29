# 回查市场热度、题材和涨停原因

用 [heat](../heat/archive.go) 读取有权在本地处理的沪深北股票榜单和短标签。来源报告名次、编辑或上游算法给出标签，SDK 只计算同口径的名次差。它不请求网络，不从行情补写原因，也不把题材归属当作涨停、成交或监管认定的证据。

## 先看两版合成榜

准备好模块缓存后，在源码根目录运行[完整示例](../examples/heat/main.go)。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go run -mod=readonly ./examples/heat
go test -mod=readonly -count=1 ./heat
```

同一示例栏目在 10 点和 11 点观察前三席，分别在一分钟后发布。10 点 B 和 C 并列第二，11 点只剩 B 在榜。按 **前榜名次减本榜名次** 手算如下。

| 股票 | 10 点 | 11 点 | 结果 |
| --- | ---: | ---: | --- |
| B | 2 | 1 | +1，提升一名 |
| A | 1 | 2 | −1，下降一名 |
| D | 未列 | 3 | 本次新入，前值未知 |
| C | 2 | 未列 | 本次退出，现值未知 |

11 点 15 分还可看到一条单独发布的编辑归因。查询时刻早于这次发布时，榜单仍可查，归因不可见。示例没有用名次、热度或标签推测实际成交。

## 读取自己的资料

`heat.Read(source, reader, securities, boards)` 读取一个 UTF-8 JSON 对象，对应 [heat.Archive](../heat/archive.go)。`Rankings` 填 `[]heat.Snapshot`，`Labels` 填 `[]heat.LabelSet`，可只提供其中一组。嵌入字段直接写到该层对象。整个文件读入内存，按实际文件大小安排资源。示例通过 `json.Marshal` 构造文件，已有文件可直接传 `io.Reader`，由调用方关闭。

- `source` 是本地文件来源的公开标识。原始渠道、条目和版本写入 [Origin.ID](../content/origin.go) 的 Namespace、Value 和 Version。Origin.Publisher 填有证据的发布方，Origin.URL 只填获准保留的永久链接，可空。每版榜在文件内唯一。标签按版本、股票、业务日和类别分组，同一组的多条标签写进同一 Rows。
- `Day` 是业务日期，`Scope` 描述这一版覆盖的样本集合。每行股票 ID 和每组标签 ID 都是 [证券目录](directory.md) 的稳定 `security.ID`，应先按当时的场所、代码与有效区间核实。查询用 Day 和信息截止时刻在传入的 securities 中确认当时的证券身份，支持换码。缺档或歧义时保留原始 ID，Instrument 为空，报告部分结果。
- `Origin.Published` 记录本版本实际公开时间，精确时刻写作 `{"at":"2025-06-09T10:01:00+08:00"}`，仅知日期写作 `{"day":"2025-06-09","zone":"Asia/Shanghai"}`。已知后补入索引时另填 `BackfilledAt`。二者都不得代填采集时间。截止点包含精确公开和补发时刻。仅知日期在当日匹配 `model.ErrTimeUncertain`，至下一当地自然日才可见。未知发布时间也不交付该版，详见[时间模型](time.md)。
- `Status` 必填。完整空表显式写 `"Rows":[]`。可选 `Total` 指原报行数，包含并列股票，不能填最大名次或股票池大小。实际条数不足按截断处理，超出则拒收。结构错误、未知字段、重复 JSON 键或多余顶层内容返回 `model.ErrParse`，重复榜单版本、重复标签组或非法数据返回 `model.ErrData`。

| Status | 使用边界 |
| --- | --- |
| complete | 已核全声明范围。例如某来源只公布前 50 席，须在 Method 中写明这一限制。完整取得这 50 席也无法判断榜外排名 |
| partial | 摘录或覆盖待核。已知行可查，未列不能证明缺席 |
| truncated | 已知缺行或缺页，错误可匹配 `guanchao.ErrTruncated`。名次从 1 起，排序后名次大于其所在位置也按缺行处理 |
| denied | 拒权时只提交有权保留的标识与范围，禁止携带数据行。错误可匹配 `model.ErrUnauthorized` |

## 比较榜单

用 `idx.Ranking(ctx, id, asOf)` 查单版，用 `idx.Compare(ctx, previousID, currentID, asOf)` 对比两版。三个 ID 参数均为相应的 `content.ID`，截止点为 `time.Time`。调用方指定两版，不搜索其他来源或替换为邻近时刻。

1. 榜单的 `Definition` 包括名称 Name、频率 Frequency、排名方法 Method 和热度单位 Unit。在 Method 中明确版本、榜深、窗口与并列规则。每行填一次 ID 和正整数 Rank。Score 可空，有值时须注明 Unit，采用 [model.Decimal](values.md) 的十进制字符串，保留小数位和真实零。热度与成交量分开，名次按来源原报值升序，同名次保留原序。
2. 日内榜填写带时区的 `Observed`，其上海自然日须对应 Day。只知日期时不填。原始渠道、发布方、Scope 和全部 Definition 必须相同。观察与发布两个顺序都须能确认前早后晚。只知同一日、同时发布、同一观察时点的修订、顺序反转或口径改变均不得比较，返回 `heat.ErrIncomparable`。必要时逐版单查。
3. `Comparison.Changes` 先按本榜顺序，再附仅在前榜出现的股票。Previous、Current 保留原值，`Tied` 为真表示确有同名次者，资料不完整且未见并列者时为 nil。名次差只做整数相减，不舍入、不复权、不按分数重排。

| State | 判定与 Delta |
| --- | --- |
| ranked | 两边都有明确身份和名次。正为提升，负为下降，0 为未动。即使部分截断，仍可核实共同出现的行 |
| entered、exited | 另一版完整且未列此股，仅代表相对该版入榜或出榜，Delta 为空 |
| unknown_previous、unknown_current | 另一侧缺榜或覆盖不足，Delta 为空。明确没有前榜时传 `content.ID{}` |
| unknown_identity | 至少一条已列记录无法确认当时身份，不推导变化 |

本榜不可见或被拒时不交付对比。缺前榜、前榜被拒、榜单截断或名录不全时，保留可用行并返回 `model.ErrPartial`，用 `errors.Is` 继续核对 `model.ErrNotCovered`、`model.ErrUnauthorized` 等原因。重演时保存两个版本、目录档案和截止点。后续版本不能代替当时的证据。

## 查标签与板块身份

```go
q := heat.LabelQuery{ID: stockID, Day: day, Kind: heat.Theme, AsOf: cutoff}
batch, err := idx.Labels(ctx, q)
if err != nil && !errors.Is(err, model.ErrPartial) {
    return err
}
for _, failure := range batch.Failures {
    fmt.Println(failure.Object, failure.Err.Kind)
}
for _, record := range batch.Records {
    v := record.Value
    for _, tag := range v.Rows {
        fmt.Println(v.Origin.ID, v.Origin.Publisher, v.Origin.Published, tag.By, tag.Attribution, tag.Text)
    }
}
```

- `Kind` 分别取 `heat.Concept`、`heat.Theme`、`heat.LimitReason`，文件值为 `concept`、`theme`、`limit_reason`。Source 可限定原始渠道 Namespace。结果按文件顺序逐组列出可见版本，不按同名文字去重，也不挑选所谓最终解释。无可见记录为未覆盖，有证据的完整空组保留出处和空 Rows。没有原因时不从其他类别填充。
- `Rows` 的每个 `Tag` 只填获准的短标签 Text、归因方式 Attribution、可选署名或算法标识 By。方式分别为 `editorial`、`algorithm` 和 `unspecified`，后两者表示来源算法与来源未说明。关联[新闻版本](news.md)时复用该版 Origin、BackfilledAt 和当日对应的稳定证券 ID，另行核实该版本提供的标签。不从标题或正文生成解释，也不自动跟踪撤回或代选更正版本。
- 有明确板块引用时，给 Tag.Board 填完整 `sector.Key`（含版本）和 Code，并向 Read 提供[板块目录](sectors.md)。索引按同一 ID、Day、AsOf 调用 Members，在 `Membership` 单列档案来源、批次、路径和缺口。板块路径与来源标签可不同。仅在完整且无问题的档案中，空路径才表示确认不属于该板块。无映射时 Board 留空，不按文字匹配。档案缺失时保留来源标签并报告部分结果。行业对照可用相同条件另查 `sector.Industry`，不同体系的同码节点不能互换。

## 复核证据和限制

- [榜单测试](../heat/ranking_test.go)覆盖沪深北同码、换码、并列、截断、异源、前榜缺失、拒权、时点冲突和重复回放。[标签测试](../heat/labels_test.go)覆盖同股多源、索引补发、公布前后、板块调出、行业和概念同码、空原因与权限隔离。
- 2026 年 12 月 29 日在独立 Go 1.23.6 模块中关闭 CGO 并禁止外连。合成前榜 A、B、C、D 为 1、1、3、4，本榜 C、A、E、B 为 1、2、2、4。逐项对照手算，两次均为 A −1、B −3、C +2、D 退出、E 并列新入。
- 同一模块单独核对一项公开题材事实。[中国新闻网转载的中国经济网报道](https://www.chinanews.com.cn/m/stock/2015/11-18/7628773.shtml)在 2015 年 11 月 16 日市场回顾中将机器人列入智能机器分组。以[发行人同期上市公告书第 1 页](https://static.cninfo.com.cn/finalpage/2015-11-18/1201775746.PDF#page=1)核对深市代码 300024。转载页标注 11 月 18 日 09:05，回放保守采用上海日期级精度，不补秒。用自编名录和局部标签集合在 17 日末、18 日下午和 19 日零点依次取得 0、0、1 条，分别为未覆盖、当日时间不确定和部分覆盖。没有录入文章、榜单或个股涨停原因，未核实原渠道首发时刻、实际交易或整组归属。
- [人气及概念](sources/access.md#x-heat)、[补充行情](sources/access.md#s04)和[热点归因](sources/access.md#s07)的内置接口均未开放。单条公开事实核对不授予批量获取、存储或再分发权。实际榜单全量、长期历史和商业平台的原因标签尚未核验。复核时须另备获权的同口径两版、完整范围说明、时间证据和对应日期的证券与板块资料。

# 证券目录、资料和来源代码转换

`security` 在本地查询用户有权使用的名录。支持沪、深、北股票和指数，也能显式声明其他市场。调用方提供身份对应关系、有效期和披露依据。SDK 不附名录、不联网补资料，也不从当前名单推断历史上市、风险或交易状态。

## 运行示例

在仓库根目录执行 `GOWORK=off CGO_ENABLED=0 go run ./examples/directory`。[完整示例](../examples/directory/main.go)构造只含两组范围的合成名录，以自定义来源注册到[客户端](client.md)，查询未限定场所的代码，再指定深市和来源原码作反查。预期输出为

```text
XSHE 雨辰
XSHG 雨辰指数
s1 000007 000007.A
```

示例的来源代码映射如下。两个来源名都是自定义命名空间，前后缀没有行业通用含义。

| 稳定键 | 规范标识 | `prefix` 原码 | `suffix` 原码 |
| --- | --- | --- | --- |
| s1 | CN:XSHE:stock:000007 | Z.000007 | 000007.A |
| i1 | CN:XSHG:index:000007 | H.000007 | 000007.B |

从调用方名录取得 `Z.000007` 后，将 `Query.Code` 设为该值，`Query.Provider` 设为 `prefix`。用 `Resolve` 获得唯一候选后，`hit.Instrument` 是规范标识，`hit.CodeFor("suffix")` 取到另一个原码。把该原码和来源名再用于相同日期、截止点及范围的查询，就能检查反向对应。一个来源原码若对应多只证券，用场所、资产或稳定键进一步核对。不要用字符串拼接产生映射。

## 准备名录

1. 用 `security.NewDirectory(source, snapshots, expected...)` 建立目录。`source` 是这份名录的公开标识，不能填写地址、凭据或内置来源名。`expected` 中每个 `security.Scope` 指明 `Market`、`Venue`、`Asset`。只用单一场所时也要声明预期范围。省略参数时，按 CN 的 XSHG、XSHE、BJSE 各自的股票和指数共六组核对。只有在已知使用范围时才收窄，不能从实有行反推应有范围。
2. 每个 `Snapshot` 指明一组 `Scope`、有效日期闭区间 `Dates`、本版公开时间 `Published` 和 `Entries`。仅有当日快照就将首尾日期设成同一天。只有明确覆盖了该组在指定期间应包含的全部对象，才设置 `Complete: true`。局部清单保持默认的部分覆盖。按[结果契约](results.md)，有完整依据的空清单也可声明完整。
3. 每个 `Entry` 用稳定键 `ID` 标识证券，用 [`model.InstrumentID`](instrument-id.md) 标识该期间的市场、场所、资产和本地代码。同公司不同证券分别分配键。换码时保留 `ID`，在前后两行写入不同的规范标识，依证据设定互不重叠的日期。`Entry.Dates` 为零值时继承快照日期，否则必须包含在快照内。同版同一有效日内，一个稳定键或一个规范标识只能出现一次。
4. `Board`、`ShortName`、`FullName`、`Aliases` 和补充资料 `Profile` 保留名录实际提供的信息。缺项留空，资料含义及来源由维护方说明。`Codes` 为每个来源保存一个当期原码，保留大小写和前导零。全称、简称、别名、板块、来源码或其他资料在不同日期变更时，按各自实际边界拆行。无法确定历史时段时，缩小覆盖范围。
5. 一份快照是对应范围内的整版资料。相同业务日被多版覆盖时，用 [`model.LatestKnown`](time.md) 选择截止点已公开的最新一版，再筛选这一版内的有效行。新版替换该日旧版，不跨版本补行。更正应另交一版，保留原版，明确新版本覆盖的日期及其发布时点。日期级披露在发布日内无法确定可见性，时间精度冲突时保留错误。

目录复制构造输入和返回的引用字段，可以并发查询。输入只在内存中使用。资料来源、授权和版本凭据由调用方管理，勿在公开诊断中输出原码表、档案或原始记录。

## 查询和消歧

`security.Query` 要求填写 `Market`、`Day` 和非零的 `AsOf`。可用 `Venue` 和 `Asset` 缩小预期范围。每次只用以下一种检索条件，所有文本比较均区分大小写。

| 条件 | 比较对象 |
| --- | --- |
| `ID` | 已知的跨期稳定键，回查指定日期的规范标识和资料 |
| `Code` | 精确本地代码。指定 `Provider` 后只匹配该来源原码 |
| `Name` | 精确简称、全称或别名 |
| `Contains` | 本地代码、简称、全称、别名的子串。只返回候选，不自动选中 |

`Directory.Lookup(ctx, q)` 返回 `model.Result[security.Candidate]` 和错误。每条候选包含 `Entry` 及本版的 `Published`。若已知规范标识，逐字段传给 `Market`、`Venue`、`Asset`、`Code`。反查时用得到的稳定键替换 `Code`，清空 `Provider`。如果已确认存在跨场所变化，按目标日重新设置场所范围。`Directory.Resolve(ctx, q)` 只返回完整覆盖且精确命中的唯一结果。

通过 `d.Register(client)` 将本地名录注册为 `security.directory`，取得方式为 `model.MethodCustom`，粒度为 `day`。使用 `security.DirectoryEndpoint()` 和同一来源的 `guanchao.Selection` 调用 `Check`、`Query` 或 `QueryPage`。本地目录返回单页。客户端的来源指整份名录，与查询原码时的 `Provider` 相互独立。声明只表明能处理该范围的请求，实际日期和版本覆盖以返回结果为准。

`Register` 默认仅限本机。名录许可覆盖本人服务器定时查询时，使用 `d.RegisterFor(client, guanchao.Server | guanchao.Scheduled)` 并在[客户端](client.md)指定相同环境。上市、风险等[历史资料](history.md#客户端和错误)须单独声明。

| 场景 | 处理方式 |
| --- | --- |
| 只取得部分预期范围、快照不完整或本次所查来源的原码不全 | 检查 `model.ErrPartial` 和 `Failures`。每个缺口的 `Object` 为场所和资产组合，如 `BJSE.stock`。仍可使用已返回的候选，单条候选不能据此认定唯一 |
| 范围已声明，全部缺少当日可用版本 | `model.ErrNotCovered`，不能当作无匹配 |
| 市场、场所或资产未声明 | `model.ErrUnsupported`。格式或参数组合错误用 `model.ErrInvalidRequest` |
| 已完整查询，没有候选 | `Lookup` 的 `Empty()` 为真，`Resolve` 返回 `model.ErrCodeNotFound` |
| 精确检索已见多个候选 | `Resolve` 返回 `model.ErrAmbiguousCode`，仍有覆盖缺口时也能匹配 `model.ErrPartial` |
| 时间先后不明或相同精确时刻有多个版本 | 进程内用 `errors.Is` 判断 `model.ErrTimeUncertain` 或 `model.ErrVersionConflict`。不要按输入顺序选择 |

## 验收记录和使用边界

**公开合成回归**。在仓库根目录执行 `CGO_ENABLED=0 GOWORK=off go test ./security`。[外部包用例](../security/directory_test.go)分别覆盖同码异市、同名、前导零、原码双向转换、跨期换码、更正可知边界、范围缺失、扩展市场和可变输入隔离。示例和测试不使用交易所原件或真实行情。

**人工单项核对**。2026-12-29，独立 Go 模块通过本地替换调用公开客户端。依据[发行人介绍](https://bank.pingan.com/about/jianjie.shtml)、[上证综合指数方案](https://www.sse.com.cn/market/sseindex/indexlist/indexdetails/indexmethods/c1/000001_000001_CN.pdf#page=1)、[沪市上市公告](https://www.sse.com.cn/disclosure/announcement/listing/ipo/c/c_20251229_10803265.shtml)、[深市上市说明](https://www.szse.cn/aboutus/trends/news/t20241204_610798.html)及[北交所上市说明](https://www.bse.cn/issue_report_meeting/200021986.html)单独核验身份。另用[北交所映射表第 39 项](https://www.bse.cn/code_mapping/200025792.html)、[切换通知](https://www.bse.cn/important_news/200026735.html)和[切换前](https://www.bse.cn/disclosure/2025/2025-09-19/a00aa609886a4f719df510330aaeaaa2.pdf#page=1)、[切换后](https://www.bse.cn/disclosure/2025/2025-11-13/4d0fe24f5c7943a3b4cdc68284689907.pdf#page=1)发行人披露核对一次换码。

在本机手工建立 6 个身份、7 行有限资料。对 9 组日期和证券依次按代码、名称和稳定键执行 27 次查询，候选与独立手写预期一致。同码跨场所检索返回两个候选。另在 2025-10-08 和 10-09 两个自然日边界反查非当期代码，均未命中。每次保留部分覆盖。公开时间采用自建资料版本可用时刻，这一核对不证明当时可知、当日开市或实际交易。原始材料和私有验收输入不随 SDK 分发。

**调用方义务和未核范围**。按[来源说明](sources/access.md)分别确认取得、工具处理、留存与再分发权限。上述人工比对不能证明全市场名单、完整历史、供应商编码规则或文件和在线接口可用。复核新名录时先独立写下预期身份、有效日期、缺口和披露依据，再逐行检查正反向结果，保留有权留存的证据和脱敏摘要。

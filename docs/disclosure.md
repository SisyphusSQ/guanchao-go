# 公告、后续披露与 F10 提示

[运行示例](../examples/disclosure/main.go)用自编档案登记两个渠道的同一份公告、独立更正及一条 F10 提示。执行 `CGO_ENABLED=0 go run ./examples/disclosure`，可看到原公告的两个出处，以及按原编号找到的一次更正。

## 使用范围与权利

`disclosure.Read(source, reader, directory)` 读取一份用户自有或获准在目标环境处理的 JSON 数组，返回只读的 `*disclosure.Index`。输入在内存中解码，适合按日期分段的文件。代码不发起请求、不读取附件、不缓存原件。若只有标题、发布者和编号的使用权，仅提供这些获准字段及必要的结构化索引信息，URL 可留空。必要索引字段未获许可时不要导入该条。

| 材料 | 本入口处理方式 | 权利边界 |
| --- | --- | --- |
| 公告索引、版本关系 | 用户文件，`disclosure.notice` | 核实标题、关联元数据、历史留存、运行环境和调用用途。公开展示不推定批量许可 |
| F10 资料提示 | 用户文件，`disclosure.hint` | 单独核实提示的出处和类别权限。保留原始发布者，不从公告或当前公司资料生成历史提示 |
| 公开原文入口 | 可选的 HTTPS 永久链接，只随获准元数据返回 | 不探测可达性，不验证下载权。不可附账号密码、临时签名、追踪串或片段。仅接受单值纯数字查询参数 `id`、`docId`、`announcementId`、`stockCode`。其他格式保留原始编号，另用确认可用的永久直达入口或留空，不擅自删除参数 |
| 正文、摘要正文、登录页、PDF、附件 | 不支持，未知结构字段拒绝导入 | 链接可用与原件下载、解析、保留、转发各项权限分别确认。不要把正文放入标题等字段 |

只导入已经清理并审核过的元数据。结构校验无法判断路径或文本中是否藏有隐私。原始输入、业务键、链接、续点与编号不要写到公开日志。[巨潮](sources/access.md#s13)、[沪市](sources/access.md#s14)、[深市](sources/access.md#s15)及[其他公告渠道](sources/access.md#x-notice)的内置路径仍按各自准入记录处理。

## 文件与身份

数组元素是 [Archive](../disclosure/archive.go)。可用 `json.Marshal([]disclosure.Archive{...})` 构造，读入时拒绝未知字段、重名键、尾随值、无效身份和越界日期。

- `Read` 的 source 是文件的公开注册标识。`Archive.Source` 是具体渠道标识，两者可以不同。`Kind` 取 `notice` 或 `hint`，`Venue` 取 `XSHG`、`XSHE`、`BJSE`，`Dates` 是索引披露日闭区间。
- `Rows` 汇入原始各页，空集显式写 `[]`。有截断标记写 `Truncated`，可另填原渠道唯一证券关联数 `Total`。少于声明数量会报告截断，超过则拒收。只有能证明在 `Through` 这个带时区时刻之前及当时，整个窗口内该场所、该类索引和所需历史版本均完整，才填 `Complete=true`。个股摘录、仅最新结果、无法确认页尾等均不能声明全覆盖。
- 每条 `Record` 有规范的 CN 股票 `Instrument`、统一的发行主体 `Issuer`、索引披露日 `Day`、本渠道标题 `Title`、类别 `Category` 和动作 `Event`。F10 的 Category 是提示种类。用 Day 与查询截止点从[证券目录](directory.md)解析跨期 `security.ID`，不会根据裸代码猜场所。
- [content.Origin](../content/origin.go) 中的 `Publisher` 为原发布者，`URL` 为直接入口，`Published` 为该渠道本版本的公开时间。精确时刻包含边界，日期加 IANA 时区须到次日零时才可确定。未知时间留空。不要用索引日、采集时间、今天看到的状态补历史。只有当前快照且不能确认原始发布时间时，历史查询报告缺口。
- `content.ID` 由公开的 `Namespace`、原编号 `Value`、版本 `Version` 组成，区分大小写和前导零。每条 `Origin.ID` 必填，命名空间等于渠道标识。缺少原编号可由资料持有人给独立条目分配稳定的来源侧编号，不能用标题或当次结果行号代替。
- 只有已核实不同渠道指向同一签发主体的同一版本，才共同填写 `Canonical`。不填时仅去除同一渠道的完全重复行。同种索引同证券同来源身份内容冲突报 `guanchao.ErrKeyConflict`。其他同标题、同日、同裸编号的记录独立保留。
- 首发 `original`、补充 `supplement`、更正 `correction`、更新 `update`、明确替代 `replacement` 和撤回 `withdrawal` 均保留独立版本。后五种用 `Parent` 明确指向对应的上版身份，优先采用可证明的跨源标识。未知关联保留动作并报 `disclosure.ErrUnlinked`。引用上版不证明该版也在当前文件、筛选范围或公开时点内。

## 查询与分页

直接调用 `idx.Notices(ctx, q)` 或 `idx.Hints(ctx, q)` 查询整批。客户端用文件标识及 `model.MethodFile` 向 `disclosure.NoticeEndpoint()` 或 `disclosure.HintEndpoint()` 发送 [Query](../disclosure/query.go)。

原有 `RegisterNotices` 和 `RegisterHints` 只允许本机主动使用。个人后台按实际权限分别调用 `idx.RegisterNoticesFor(c, env)` 和 `idx.RegisterHintsFor(c, env)`。[示例](../examples/disclosure/main.go)在 `WithEnvironment(Server | Scheduled | Offline)` 下用自编档案登记三项用途。缺少任一项会拒绝相应查询，公告权限不会同时开启 F10 提示、正文或附件。调用方直接持有 `Index` 时，`Notices`、`Changes`、`StockNotices` 和 `History` 等方法仅处理已经交给它的资料，使用前仍须自行核实许可。

1. 指定 `Dates` 和 `AsOf`。省略场所核对沪深北，限定单场所需明确给出 `Venue`。可按 `Security`、`Category`、`Event`、`Source`、`Version` 精确取交集。按 `Reference` 找来源或签发版本，按 `Parent` 反查后续动作。检查撤回时要覆盖可能发生撤回的后续日期，避免只筛原公告的渠道或版本。
2. 在可见且符合筛选的原始条目中，按索引种类、证券身份、动作、是否采用可信身份和完整身份分组。可信组的统一披露日、发行主体、证券及明确的父版本发生冲突时拒绝合并。保留每条 `Sources` 的标题、链接和独立发布时间。较晚的渠道不能提前进入早期结果。后续动作只作为独立事件出现，不删除或改写原版本。
3. 按 Day 降序、`Item.Key()` 升序返回。客户端 `PageSize` 为零取整批，正数按唯一条目分页。每页由只读文件重新计算。用 `guanchao.Query` 合并，或用 `QueryPage` 持续读取到 `Next` 为空。续取须使用相同文件、目录、端点和请求。[Stream](pagination.md) 的 `Key` 可直接传 `disclosure.Item.Key`，跨窗口恢复时在 `Pagination.Version` 一并标识所用目录版本。
4. `Page.Info.Total` 为当前文件中可交付的唯一条数。非末页的完整性只说明本页，索引缺口随末页返回。检查整批错误和 `Failures` 中的场所及日期，缺失场所、中间断日、超过 Through、证券映射不明、`model.ErrTimeUncertain` 和 `guanchao.ErrTruncated` 都会阻止完整成功。只有明确覆盖的空结果才满足 `Empty()`，仍只表示本次检索范围内无匹配条目。

## 跨档案增量

相对 v0.1.0 新增 `idx.Changes(ctx, q, after)`。适用于能够核实原始编号、版本、精确发布时间和连续覆盖的自备公告档案。完整来源和使用许可由资料持有人核实。不会从索引日、标题、下载链接、HTTP 成功或单券列表推定这些条件。

[运行三地示例](../examples/disclosure/changes/main.go)使用自编的全市场目录，每页至多两次发布。首次消费三只证券同一秒的三条关联，次日取得三条更正，原样重读无新增。

```sh
CGO_ENABLED=0 go run ./examples/disclosure/changes
```

1. 使用 `Notices` 的 `Query` 和零值 `disclosure.Checkpoint`。不填场所时仍核对沪深北。只有本次查询的有效版本都有精确发布时间、应用在截止点能看到它们且索引覆盖完整时，才交付新的一页。日期级材料仍可用 `Notices` 查阅。无法按时刻对账时检查 `model.ErrTimeUncertain` 与失败项的证券、场所或日期。遇源头截断、缺场所或缺页时同样保留旧续点。
2. `Change` 保留稳定证券身份及渠道原始 `Record`。逐渠道版本交付，不把后到的另一个出处吞进先前已消费的跨源组。以精确发布时间升序排列，再按 `Change.Key()` 稳定区分同一时刻的多条发布和同公告涉及的多只证券。键含渠道、原始编号、版本和稳定证券标识。业务侧可据此处理重复投递。
3. `PageSize` 为正时限制每页条数，零值交付这次所有新增。仅在业务成功处理后才将 `page.Checkpoint.MarshalBinary()` 保存到自己的可信私有存储，并用 `disclosure.ParseCheckpoint` 恢复。续点含起始条件摘要、截止日期和时刻、已读键及版本摘要，不含原始标识、标题和 URL。校验和只检查损坏。`More` 为真时继续使用同一快照、时点及证券映射。换档案或变更截止点会报 `guanchao.ErrSnapshotChanged`。恢复不了原档案时，可从上一个已完整处理的快照续点重新对账。
4. `More` 为假后才可推进 `Dates.End`、`AsOf`。起日、来源标识与筛选条件不能变，错用续点或截止倒退报 `guanchao.ErrCursor`。新档案必须包含相同起日以来的已读版本，才能补获早于已读最高发布时间的迟到公告。同身份内容被改写报 `guanchao.ErrKeyConflict`，旧版本消失报 `guanchao.ErrSnapshotChanged`。更正和撤回须作为有独立标识及明确上版依据的动作追加。续点大小随已读版本数增长，不从消失推断撤回，不自动清理历史。

[受控回归](../disclosure/changes_test.go)覆盖三场所、跨日、同秒翻页、同号不同出处、迟到小编号、修订与撤回、损坏及错误范围。该结果只验证档案对账语义。实际全市场授权、ID 与版本证据、持续取数和故障恢复仍待核验。

## 核验记录

- [合成回归](../disclosure/disclosure_test.go)覆盖同标题、同码异场所、双渠道不同时间、原始跨页重叠、补更撤回、反向关联、F10 出处、未知时间、缺场所与日期、上游总数短缺、单页限制、中断恢复及游标错用。链接和身份边界见 [content 测试](../content/origin_test.go)。
- 独立本地消费模块只人工核对四份公开披露的身份、日期、入口及原编号引用。采用自编目录、占位标题和部分覆盖，按每页一条查询。以上海时间后续公告前一日 23 时、当日 08 时、次日零时为界。[皇台酒业原公告](https://static.cninfo.com.cn/finalpage/2025-12-06/1224854143.PDF)与[补充](https://static.cninfo.com.cn/finalpage/2025-12-12/1224869138.PDF)可确认 1、1、2 条。[七彩化学原公告](https://static.cninfo.com.cn/finalpage/2025-06-25/1223980631.PDF)与[更正](https://static.cninfo.com.cn/finalpage/2025-06-26/1223997253.PDF)相隔一天，可确认 0、1、2 条。两组引用及原入口一致，日内证据不足均报时间不确定，四份摘录始终标为部分覆盖。
- 上述人工对照不证明平台接口、全市场覆盖、实际发布秒数、正文读取或跨渠道转载许可。未使用真实批量索引、F10 档案、撤回记录或账户。取得相应授权后，可按相同入口另行核对来源总数、页尾、逐版本时间与追溯关系，勿把第三方原件加入仓库。

<a id="stock-notices"></a>
## 单券历史和多证券公告

`idx.StockNotices(ctx, q)` 沿用授权档案、日期闭区间、截止时点和分类条件。`q.Security` 必填稳定证券 ID，`Venue` 留空时检索沪深北。对每个索引日核对该证券当日名录，记录使用当日有效原码。更名或换码不改变稳定 ID。`Notices`、客户端公告及 `Changes` 指定 `Security` 时也逐日核对，包括没有公告的日期。身份未确认时保留 `security` 缺口和其他可用日期，增量查询不交付新页或推进续点。已核实身份且目录完整时，无匹配公告的日期仍可推进。不指定 `Security` 的全市场目录仅按实际记录解析证券，不额外要求逐日证券名录。长区间会增加核对量，调用方可按连续日期分段。

`StockNotice.Item` 是原目录条目。`Related` 列出同窗中有相同动作、相同已核跨源版本或同一渠道版本的其他证券稳定 ID。冲突的跨源身份报 `guanchao.ErrKeyConflict`，不按相似标题归并。筛选条件和可知时刻同时约束关联方，目录覆盖缺口也可能影响关联清单。[示例](../examples/disclosure/changes/main.go)中的每个版本分别关联三个证券。[受控对照](../disclosure/stock_test.go)按 `Item.Key()` 核对全量与单券查询，包含换码、同标题、同号多券、跨渠道、同窗无公告和未覆盖情形。

授权档案的时区、首发时间和版本条件仍须逐项满足。[账户端的单券公告](sources/ashare-information.md#notices)另有原始编号和字面时间，未证版本与时区时不可直接作为档案输入。

<a id="documents"></a>
## 公告版本与原件

`Item.Resource(disclosure.DocumentRequest{...})` 从本条目的 `Sources` 精确选定某个渠道的 `Origin.ID`。`Source` 需包含渠道、编号、版本三项。跨源分组编号、其他版次或 F10 提示都不能代替。`AsOf` 必填，按所选渠道的实际可知时间检查。`Part` 必须另从授权目录获取，正文、主报告和每份附件各自指定。`Kind` 只支持 `content.Transcript` 纯文本或 `content.PDF` 原件。来源没有提供可信字节数时，`ExpectedBytes` 留零，不能声称已核完整长度。

- `content.Resource.Validate()` 只核对身份、类型和时间，`Link()` 只返回这一版公告已有的永久入口。两者均不取件，也不保证附件存在。
- 调用方先独立核实具体账户、版本、部件、读取和留存权，再用 `content.OpenFile` 读取获权文件，或通过 `content.RegisterRemote` 配置自己的受控来源与逐件授权回调，再调用 `content.OpenRemote`。临时签名只用于该次 `content.Target`，不能根据标题或永久入口推算。禁止自动跟随链接。不同材料的授权不可相互推定。
- 校验通过后才交付内存流，用完须关闭。已知长度不合、跳转、失效、拒权、类型错误及受损 PDF 的判断见[原件访问说明](content.md)。失败保留目录，不能据此推断撤回。SDK 校验传输、结构和已知长度，不能证明持有人所给材料的签名或法定效力。
- [档案示例](../examples/disclosure/changes/main.go)读取自编更正正文。[渠道切换检查](../disclosure/document_test.go)覆盖同公告不同发布时间和版本。[自制 PDF 与本地 TLS 检查](../content/disclosure_test.go)按件拒绝另一附件，核对完整和截断读取。上述均未接触真实账号原件。[单券公告详情](sources/ashare-information.md#notice-detail)仅按编号返回受限文本或链接存在证据，未核版本的详情不自动转成获权原件。

## 从任一版本追溯前后关系

[示例](../examples/disclosure/main.go)通过 `index.History(ctx, disclosure.HistoryQuery{Security: stock.ID, Venue: venue, Dates: dates, AsOf: asOf, Reference: original})` 回查。`Security` 为已核实的稳定证券身份。`Reference` 可选某个渠道的完整 `Origin.ID` 或已核的跨源 `Canonical`。查询日期须同时涵盖旧公告和需要检查的动作。留空场所时核查沪深北三地。按原始发布日期与查询截止判断公开可知性，结果仍按目录披露日及稳定键排列。

- `Revision` 保留原 `Item`，各渠道 `Sources` 分列发布、原始身份与链接。`Reason` 只填可留存的明确变更原因，`FirstCollected` 只填首次取得这一版的带偏移时刻。未知都省略，采集时间不参与公开时点判断。以本地首次收到为界的使用场景应由持有人另核采集时间，缺失时不能还原本地获知过程。
- `Sources` 逐渠道保留原始 `Parent`。同一签发版的后续动作在不同渠道可能各自引用该渠道的上版编号。引用不同时，只有这些编号都能在本次筛选后的可见记录中定位到同一证券的唯一上版，且该上版有核实的 `Canonical`，`Item.Parent` 才采用该签发编号。否则仍报 `guanchao.ErrKeyConflict`。因此核对时要包含原版及涉及的渠道，不能用截止后才可见的编号补齐关系。
- `Previous` 和 `Next` 仅列当前结果内可核实的直接关系，使用对应行的 `ID`。时间先后按每个渠道实际引用的原号核对。一个原公告可有多条独立补充。更正、更新和补充不能推定为替代，只有明确替代才标 `Replacement`。撤回后保留可见的被撤版本及撤回动作。没有可见的后继不能证明版本仍有效。增量处理沿用 `Index.Changes`，每个动作独立追加，不覆盖旧记录。
- 引用的版本不在窗口时，保留可见动作并报 `disclosure.ErrUnlinked`。没有引用时不按标题、日期或版本号串联。入口本身指向多个条目时报 `guanchao.ErrKeyConflict`。其余编号冲突、矛盾时序或循环引用保留可定位的记录及相应失败，不给出有问题的关系。只有日期的撤回在当日仍属时间不确定，未知时刻不补写。
- 旧版档案可继续读取。Go 内的 `Record` 构造请使用具名字段。含新增字段或 `replacement` 的档案无法由旧版严格读取，回退须保留原始档案及对应续点。迁移已有版本时不要逐次改写 `FirstCollected`、原因或旧内容，否则续点会报告内容冲突。

[回归](../disclosure/history_test.go)覆盖更正、替代、撤回、独立补充的关系边界与增量，验证编号冲突和循环。上文两组公开编号复算同样核对了前后继与截止边界。披露后正式撤回仍只有受控样本。尚待持权渠道在个人服务器持续取得实际版本、完整覆盖及故障恢复记录。

### 如何核实披露后的撤回

先核对**谁撤回了什么**。公司收回尚未披露的申请，或在公告中宣布撤回融资申请，都不能记为撤回已公开的公告。[渠道目录中旧编号消失](sources/ashare-notice-changes.md)也不能作为撤回依据。

| 适用范围 | 公开规则给出的判断依据 |
| --- | --- |
| 沪市主板 | [上证发〔2025〕42 号附件 4](https://www.sse.com.cn/lawandrules/sselawsrules2025/stocks/mainipo/c/c_20250515_10779032.shtml)第 28、29 条。符合条件的媒体确认披露后，公司不得修改或撤销文件。直通披露有错漏时应另发补充或更正公告 |
| 沪市科创板 | [信息披露业务办理指南第 19 条](https://www.sse.com.cn/lawandrules/guide2025/stock/kcbxxpljg/c/c_20251211_10801386.shtml)区分尚未上网和已经上网。即使直通车申请已确认发布，上网前仍可按流程收回。在交易所网站披露后，公司不得修改或撤销 |
| 深市 | [深证上〔2025〕223 号](https://www.szse.cn/lawrules/rule/all/t20250328_612605.html)所附[信息披露事务管理指引第 30、31 条](https://docs.static.szse.cn/www/lawrules/rule/allrules/bussiness/W020250327591142579433.pdf#page=10)。符合条件的媒体确认发布后，公司不得修改或撤销文件。直通披露有错漏时应另发补充或更正公告 |

沪市主板和深市两项按 2025-03-28 施行的版本核对。科创板指南的标题写明 2025 年 4 月修订，交易所页面列出的生效日为 2026-01-30。查历史事件要另核当时适用的规则、渠道与操作主体。北交所的对应流程见下文。

1. 从获权档案定位已经公开的原版。只有渠道明确记录了撤回动作，才填 `Withdrawal`。保留撤回动作自己的 `Origin.ID` 和公开时间，`Parent` 填实际引用的版本标识。动作已确认但引用不明时保留缺口，不能猜配。
2. 在覆盖两版的同一窗口分别以原版和撤回动作的编号查 `History`。在撤回可见前，原版的 `Next` 不应包含该动作。两版均可见且关系成立后，核对原版的 `Next` 和撤回版的 `Previous` 能否互指。遇到 `disclosure.ErrUnlinked` 时按原渠道补核上版标识、日期范围与可见时点。
3. 撤回只有公开日期时，当日仍有时间不确定性。即使从该时区次日零点起已能用 `History` 或 `Notices` 查到撤回，包含该动作的 `Changes` 查询仍会报 `model.ErrTimeUncertain`，不交付新页，也不推进续点。
4. 核实各渠道的精确发布时间、证券身份和整个查询区间的完整覆盖后，再用 `Changes` 核对后继动作是否送达。增量送达不能证明引用正确。

2011 年[有关新天科技上市公告被撤下的报道](https://jingji.cntv.cn/20110825/110661.shtml)缺少可核的原版和撤回动作编号，[发行人 2012-056](https://static.cninfo.com.cn/finalpage/2012-08-28/61491191.PDF#page=1)所引深证上〔2011〕266 号是上市通知，不能代填 `Parent`。

### <a id="issuer-versions"></a>更正通知与替代文本如何区分

- **300894 火星人**。[2021-071 第 1 至 3 页](https://static.cninfo.com.cn/finalpage/2021-12-29/1212056075.PDF#page=1)明确引用了 12 月 28 日披露的 2021-069，并指定以随附更正版为准。仅从更正通知回查时将动作记为 `Correction`。另以附件里的完整替代文本为核对对象时，按明确的替代依据验证 `Replacement`。这两次回放使用同一个后继公告号，不能合成两条新增公告。旧版编号及日期来自后继引用，未核实旧版独立原件。
- **000803 金宇车城**。依据 2018 年 12 月 28 日同日披露的[2018-93](https://static.cninfo.com.cn/finalpage/2018-12-28/1205694109.PDF#page=1)和[2018-94](https://static.cninfo.com.cn/finalpage/2018-12-28/1205695566.PDF#page=1)公开索引，按前后文列出的会议年份更正核对原文与通知。后续[2019-01](https://static.cninfo.com.cn/finalpage/2019-01-02/1205701648.PDF#page=1)也引用了原公告编号。未独立核到另发的更新稿，记录更正关系，不据通知补造替代版本。

2026 年 12 月 31 日在本人服务器用 `c5583496a3eb` 的无替换独立工程禁网回放。公告编号与日期手录，证券身份映射和标题为受控输入。按上海时间，取更正披露日零点前 1 纳秒、零点、日末最后 1 纳秒和次日零点。两次火星人回放的可见条数均为 0、1、1、2，金宇车城为 0、0、0、2。日期级证据不能确定日内先后。12 个截止点均报告部分覆盖，`Index.Changes` 均未推进续点。另去掉身份确认后，三组输入都未交付无法确认的记录。以上不能证明供应商已提供对应目录或附件。

### 北交所披露前撤销与披露后更正

北京证券交易所《上市公司业务办理指南第 7 号》[2023 年 2 月 13 日施行的历史版](https://www.bse.cn/cxjg_list/200014453.html)及[2025 年 4 月 25 日修订版](https://www.bse.cn/cxjg_list/200025676.html)第 2.3 节区分提交和披露。对本指南覆盖的上市公司公告，披露前撤销申请不构成已公开版本。披露后按第 2.4.1 条核更正和补充，保留原公告。不要为了生成 `Withdrawal` 而把更正记成撤回，也不要将这一市场的流程推及其他渠道。

恒太照明当时使用 `873339`。[更正通知 2023-057](https://www.bse.cn/disclosure/2023/2023-05-08/92dfaab56a7c43f1bad35222e1de64b2.pdf#page=1)明确指向 2023 年 4 月 3 日披露的 2023-032，涉及辞职生效时间。原版的编号与日期来自该引用。通知按 5 月 8 日的公开索引日核对，标为 `Correction`。通知还提及另发 2023-058，未独立核得该件，不补录为已取得的正文。

在本人服务器按 [e8227f659686](https://github.com/SisyphusSQ/guanchao-go/tree/e8227f659686f98228c33cba7e0085b3bca01d74) 独立安装，Go 1.27.5、Darwin/arm64、关闭 CGO、无替换。2026 年 12 月 31 日上海时间禁网回放手录日期与编号，证券映射为受控输入。依次在 4 月 3 日、4 日零点，5 月 8 日零点前 1 纳秒、零点、日末最后 1 纳秒及 9 日零点查询。可见条数为 **0、1、1、1、1、2**。末次按原版或更正编号查询都得到相同的两条记录。六次均为部分覆盖，增量续点均未推进。未证明完整上游目录、具体首发时刻、首次采集时间或真实撤回。

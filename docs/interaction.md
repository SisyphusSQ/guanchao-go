# 投资者问答与机构调研

运行 `CGO_ENABLED=0 go run ./examples/interaction`。这个[自编示例](../examples/interaction/main.go)用同一提问日先后查到尚未答复、已答复两种状态。调研场次原报 4 家，3 行可见明细只有 1 家能用机构编号确认，另有 1 行重复、1 行匿名。

## 资料与权限

[interaction](../interaction/archive.go) 只接收用户自有或已获权的本地文件。不连平台、不提交提问、不代公司答复、不自动访问原文。问答可指定沪市或深市，调研可指定沪、深、北。文件来源、平台渠道、场所分别选择，互不替代。

| 操作 | 处理边界 |
| --- | --- |
| 本地元数据查询 | `interaction.Read(source, reader, directory)` 禁止问答正文。每个版本须声明 `Access`，分别用 `metadata`、`missing`、`restricted` 表示仅有元数据、文字缺失、明确受限。受限版本可见时只返回可用元数据，并报告 `model.ErrUnauthorized` |
| 本地读取文字 | 只有资料持有人核实每版都允许读入后才用 `ReadWithText`。有文字的版本还须明确标成 `provided`，并填非空 `Text`。其他状态不得带文字。不要提供未获准的原文、个人身份、账户、签名或临时链接 |
| 显示 | 自备文字可读与对用户界面展示是两项权限。由调用方确认所需受众及展示权限，打印结果前选择允许显示的字段 |
| 存储与转发 | 本包在内存中持有索引，不归档文件。获准导入的文字会出现在查询值及其 JSON 中。保存、导出和转发前分别核实许可，避免记录原始输入、结果、诊断原因链或续点 |

[深市互动易](sources/access.md#s13)、[上证 e 互动](sources/access.md#s26)与[调研资料](sources/access.md#s03)按各自路径审查。平台、提问者、回复方和第三方加工库的权利不能互相替代。已获权的[猫爪历史问答](sources/meoz-information.md#questions)可按回答日单独查询。它不提供此处要求的完整提问和修订公开证据。

## 文件及查询

输入为单个 JSON 数组，可由 `json.Marshal([]interaction.Archive{...})` 构造。读取时按结构拒绝未知字段和重复键。source 是自有文件的公开标识，directory 为[证券目录](directory.md)。每个窗口均需声明以下条件。

- `Kind` 为 `qa` 时提供 `Questions`，为 `survey` 时提供 `Sessions`。一份窗口对应单一 `Source` 渠道及 `Venue` 场所。空集显式提供 `[]`。按 `Day` 和 `AsOf` 解析完整 CN 股票 `Instrument` 所对应的跨期证券身份，保留渠道给出的 `Company`。
- `Dates` 为提问日或接待日闭区间，覆盖这些问题的后续答复或场次的后续披露。只有能确认整个窗口至 `Through` 的所需版本都已取得时才声明 `Status=complete`。不完整用 `partial`，已知缺页用 `truncated`，无权使用该层数据用 `denied` 并省略该层记录。可提供原报唯一问题数或场次数 `Total`，实际去重后不足时报告 `guanchao.ErrTruncated`，超过时拒收。
- 每个版本保留 [content.Origin](../content/origin.go)，包括发布者、渠道内版本身份、公开时点和允许提供的永久链接。命名空间须等于渠道标识。编号在对应渠道及角色内应当稳定。匿名提问可用真实的平台发布渠道作发布者，不记录个人身份。不同记录即使内容相同也要独立编号。
- `Versions` 和 `Reports` 均按原始版本到修订版排列，每版都完整保存当时允许读取的字段，用 `Previous` 引用紧邻上版的完整身份。按公开时点逐版判断可见性。只有日期和时区的版本到下一当地自然日才确定可见。时间未知或当天精度不足会报告 `model.ErrTimeUncertain`，不展示该版及其后继。保留此前可见版本，不把新版本回填至历史。

直接调用 `idx.Questions(ctx, q)`、`idx.Surveys(ctx, q)` 返回整批。[Query](../interaction/query.go) 需要 `Venue`、`Source`、`Dates` 和截止点 `AsOf`，可按 `Security` 过滤。超过 Through、日期断档、名录映射缺失或来源受限时检查错误及 `Failures`。仍有已知行时与缺口一起返回。空结果只有在 `Empty()` 成立时才能视为本次检索无匹配项。

自备问答与调研档案分别通过 `idx.RegisterQAFor(client, env)`、`idx.RegisterSurveysFor(client, env)` 声明环境。例如，获准在个人服务器定时离线处理的资料可以传 `Server | Scheduled | Offline`。授权只覆盖各自档案，包含正文时需另核具体环境的读取、存储及展示权。不同权限的场所、渠道或正文须事先拆开，未获正文权限时仅载入元数据。直接在索引上查询不经客户端分派，调用方自行核对授权。

本机主动调用的客户端用 `idx.RegisterQA`、`idx.RegisterSurveys` 注册，选择文件来源和 `model.MethodFile`，分别使用 `interaction.QAEndpoint()`、`interaction.SurveyEndpoint()`。客户端 `PageSize` 为零取整批，正数以整道问题或整场活动为单位。按 Day 逆序、业务键升序排列。相同键的重复结果只保留一次，同键不同值报 `guanchao.ErrKeyConflict`。单页完整只说明该页，文件整体缺口在末页报告。可用 `guanchao.Query` 读完整批，或按[分页契约](pagination.md)用 `Thread.Key`、`Visit.Key` 续取。重用续点须维持文件、目录和请求不变。

## 问题和回复

[Thread](../interaction/qa.go) 用证券与首版问题身份区分独立提问。每个 `Message` 的 `Sent` 记录实际提问或答复时间，未知时留空，不充当公开时间。`Replies` 中每次答复有独立身份和版本序列，`ReplyTo` 必须对应这道问题的明确版本。日期过滤取提问日，答复允许晚于检索日期窗口，但其公开时点不超过 AsOf。只有单独证实该问题的回复覆盖完整时才填 `ReplyStatus=complete`，无回复时给出空数组。

| State | 截至 AsOf 可确认的结论 |
| --- | --- |
| `answered` | 至少有一次已公开且未见撤回的答复，文字可能受限，其他答复也可能未收齐 |
| `unanswered` | 窗口和回复均完整、时间足以判断，尚无可见答复。无法由此判断平台内部是否已处理 |
| `unknown` | 暂无可见答复，且回复范围、可知时间或访问权限不足 |
| `question_withdrawn` | 问题的最后一个可见版本是明确撤回，不把该问题列作未答 |
| `replies_withdrawn` | 已见的答复全部有明确撤回记录。多条答复中仍有未撤回项时保持 `answered` |

问题或答复撤回须追加独立的 `Version`，按其真实公开时点和 `Previous` 指向旧版本。`Withdrawn=true` 时仅写 `Access=interaction.Metadata`，不附正文。使用 `Message.Withdrawn()` 检查可见序列最后一版。历史版本仍按已核持有权限保留。撤回后如不再允许阅读旧文，应先按授权要求清理文件并改用纯元数据。未知公开时间报告缺口，不从无权、缺文字、查不到记录或档案删除推断撤回。旧档案中的省略值默认为未标明撤回。Go 构造请使用具名字段，旧版程序无法读取新增撤回标记。

同一问题出现在重叠窗口时，先核对截至 AsOf 可见的问题和答复。内容一致时只保留一条。回复完整、时间明确且无可见答复时，至少一个实际收录该问题的完整窗口覆盖到 AsOf，才可认定为 `unanswered`。其他窗口的缺页和覆盖不足仍列在 `Failures` 中。

## 调研场次与机构数

[Visit](../interaction/survey.go) 以渠道、证券和独立场次 `Session.ID` 定位。同一份活动记录涉及多场时分别登记。`Day` 是接待日。每个版本的 `Origin` 指向原始活动记录并保留其公布时间，`Announcement` 可关联当时已经明确的[公告版本](disclosure.md)，不明时留空。方式和地点均据当版填写。

- `Report.Reported` 是原报的机构总数，未知用 nil，零必须有依据。不要填人数、记者数、媒体家数或明细行数。
- `DetailStatus` 单独描述机构明细。只有汇总时用 `summary` 并省略明细，部分可用、截断和拒权分别报告。机构未披露编号时保留原行，仅匿名时填 `Anonymous=true`，不识别或补写机构名称。
- `Report.Counts()` 对同场同版的原始行计数。`Rows = Identified + Repeated + Unidentified`，依次对应可见行、明确编号的不同机构、该编号重复出现的额外行、无编号行。同名不推定同一机构，同一机构参加另一场重新统计。
- 按 `Query.Institution` 查询任一可见版本中明确出现过的机构编号。结果保留整场的可见版本，不能据此推断最近一版仍列有该机构。缺少明细或存在未识别条目时，查不到目标机构不代表未参加。

## 分层核验

[问答回归](../interaction/interaction_test.go)和[调研回归](../interaction/survey_test.go)只用自编材料，覆盖未答、同题多次答复、提交与公开时差、修订、受限文字、缺页、同机构多场、同场重行、匿名、汇总和部分明细。共用游标另由[公告回归](../disclosure/disclosure_test.go)核对中断恢复。

独立本地模块手工核对[迪阿股份活动记录](https://static.cninfo.com.cn/finalpage/2025-08-29/1224625637.PDF)与[温氏股份活动记录](https://static.cninfo.com.cn/finalpage/2025-11-04/1224785203.PDF)的单项事实。分别保留机构合计 52、40，未把人数或媒体计入机构合计。仅向本地输入两条汇总，不输入任何名单，故可见明细均为零。按公开入口日期作日期级回放，前晚、当日、次日可确认场次分别为 0、0、1，始终标为部分覆盖。该日期假设不证明真实发布时刻或平台可达性。

未取得真实互动平台问答档案、批量调研明细或账户权限。相关时序和权限回归使用合成记录。获得对应权限后可用本地入口分别核对逐条答复时间、修订关系、原报总数、明细覆盖和缺页状态，勿提交第三方原件。

## 调研原报及纪要

[AShareHub](sources/asharehub.md#asharehub) 可在账户、所选产品和当前环境均已核权后按接待日查活动，另按事件查参与行。接待日、采集时间和纪要公开时点分别保留。原报缺少可靠公开时间和跨修订稳定场次，不自动放入本地版本链。以正式文件复核哪些记录属于同一次活动，再在 `Session.Reports` 中按 `Previous` 关联各版，沿用同一场次编号。文件内的 `Report.Reported` 仍为明确披露的不同机构总数，无法由来源保存的参与行数换算。

已核权的本地场次可通过 `report.Minutes(part, content.PDF, asOf, expectedBytes)` 或 `content.Transcript` 定位具体版本和部件。`part` 取自原件目录，长度未知填零。只使用本版 `Origin`，关联公告与接待日不能覆盖其公开时间。截止时刻不明、早于发布或无法确认可见时不生成请求。访问获权永久入口用 `resource.Link()`，读取已获权文件用 `content.OpenFile`，按[原件访问约定](content.md)限制大小并关闭返回流。新增入口与文件回放相互独立，v0.1.0 的档案及场次查询不变。

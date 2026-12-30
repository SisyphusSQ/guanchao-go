# AShareAPI 账户资讯

<a id="ashareapi"></a>
## 个人账户

2026-12-31（上海）查阅[服务条款](https://ashareapi.com/terms/)、[定价与套餐](https://ashareapi.com/pricing/)和[错误码](https://ashareapi.com/docs/errors/)。仅限已接受适用条款、本人持有相应产品 Key 且获准在当前设备或个人服务器进行非商业研究的调用方。脚本和 SDK 有文档，但无法据此判定具体账户可用的后台环境、IP、第三方文字、留存及展示权。未核清时请停用。不得共用 Key、向第三方展示、转载、转售或批量建库分发。

相对 v0.1.0 新增 `ashareapi.NewAccountClient`。调用方逐项填 `AccountConfig.Products`，传入本人 `Token`、可信单跳 `Transport`，选择 `admission.PersonalResearch`。不自行开通、读取环境变量、购买或升级。与 `ashareapi.NewClient` 的匿名产品独立。程序只向已选产品的固定 HTTPS 接口发送 Bearer 请求头，不向链接站点传递凭据。不要给传输配置自动跳转、请求日志或跨站凭据转发。

- [标准版](https://ashareapi.com/pricing/)列有公告和新闻，29.9 元，10 万次，120 次/分钟，10 个 IP。专业版 99 元，50 万次，300 次/分钟，20 个 IP，另列研报、评级和一致预期。具体权益仍按本人账户核查。没有借用免费通道、体验额度或付费账户做线上验证。
- SDK 单并发，至少间隔 500 毫秒，同一个客户端每分钟最多 120 次。`Windows` 可追加更紧的请求上限，不能计算按行扣费的可用余额。多个客户端、服务或出口须合并预算。单次响应上限 1 MiB，不做自动重试或切源。上游平台可能自行选择渠道，核对每条 `AccountDelivery.Upstream`，不把它当成唯一原始发布单位。
- `Received` 为收到响应的时间，`ServiceStale`、`ServiceAge`、`Degraded`、`Reason`、`RetryAfter` 为服务端缓存与限流证据。未报告的时长为空，原因只输出已知标签或 `other`。显式限流或等待提示与可用行可以同时存在，请按 `model.ErrRateLimited` 停止请求。
- 401、403 或缺少凭据为 `model.ErrUnauthorized`。429 为 `model.ErrRateLimited`，不能单凭状态码区分分钟限制和总量耗尽。先向账户核对余额、IP 和窗口。本地预算按公共 HTTP 规则处理。422 报参数错误。`ok:false`、缺报或空列表都不是已证明的完整空集。其他产品的信封、匿名档结果或错误形态不能作账户数据。

## 个股资讯列表

`StockNews` 对应 `CN / stock / news.reported_stocks / event / online`。仅覆盖沪深 A 股候选代码。依据[个股资讯列表文档](https://ashareapi.com/docs/endpoints/news/)逐只请求 `GET /v1/news`。`StockNewsQuery.Stocks` 填明确的证券标识，去重由调用方在请求前完成。每只 `Limit` 为 1 至 100，单只 30 条内按 1 次，超过后按每 2 条 1 次计，执行前按账户记录核对。`ReportsOnly` 对应 `type=1` 栏目，不取得研报正文权限。

[调用示例](../../examples/ashareapi/news/main.go)默认只在本机核查参数和准入。

```sh
go run ./examples/ashareapi/news
```

仅在已确认本人研究权限和计费预算后向示例进程提供 `ASHAREAPI_KEY` 并加 `-online`。最多请求两只各 10 条，示例只打印数量和失败范围。SDK 不读取变量。请勿把真实 Key 放在命令参数、源代码或日志里。

| 字段 | 含义与限制 |
| --- | --- |
| `NewsItem.ID`、`Publisher`、`Title`、`Category` | 保留原始 `id`、`src`、`title`、`typeStr`。`HasLink` 只记录是否带链接，不回传可能带签名的 URL，不取正文。无价格或计量单位 |
| `Requested`、`Echoed` | 逐证券保留请求命中，同一编号命中多只时分别返回。只有行内 `code` 或 `symbol` 明确回显请求代码才标记回显。文档样例没有回显，不能从标题补充关联。同一证券下相同编号与属性合并，属性冲突隔离该编号并报 `guanchao.ErrKeyConflict` |
| `RawTime`、`Dates` | 保留 `YYYY-MM-DD HH:MM:SS` 原文，未核时区、精确发布时间及版本。`Meta.Precision` 为未知。`Dates` 是按来源原文字面日期在单页内过滤的闭区间。无法据此做跨时区转换、历史可知性判断或证券交易时刻对齐 |
| `Meta.Collected` | 批次保留最后一次取得响应的时间，各记录的 `Meta.Collected` 保留其实际采集时刻。单次查询不保证各证券时间一致 |

每只最多一页，按请求顺序保留索引。无日期过滤时 `Complete` 仅指本次列表返回。达到 `Limit` 报可能截断 `guanchao.ErrTruncated`。指定 `Dates` 时因无历史覆盖证据，即使不足一页也报 `model.ErrNotCovered`。单券无报或行内校验失败不吞掉其他记录。拒权、限流、传输失败或整份响应协议不符时停止后续取数，待发项标为 `skipped`。部分结果与 `model.ErrPartial` 同时出现，`Failures` 按证券和位置定位。

开发用受控单跳响应检查了同号跨证券、无回显、错代码、单券缺报、日期筛选、截断、同号冲突、错端点、拒权、限流和私有字段隔离。尚无本人付费账户。需获权后在个人服务器用独立工程复核沪深多日实际条目和多股关联，核准时区、上游、权限、额度、异常及是否有稳定出处。其他资料可由[自备新闻索引](../../news/archive.go)按其独立契约核对，不能把当前列表直接当作逐版历史档案。

<a id="notices"></a>
## 单券公告历史列表

2026-12-31 上海核对[公告列表协议](https://ashareapi.com/docs/endpoints/notice/)。账户产品 `StockNotices` 对应 `CN / stock / disclosure.reported_stock / event / online`。须单独核实该产品、当前环境和预算。仅查沪深 A 股候选代码，每次指定一只已确认身份的证券。单只 30 条以内按 1 次，更多按每 2 条 1 次计算。`MaxPages` 只限制请求数，不能代替扣费预算。

- `StockNoticeQuery` 的 `Limit` 为 1 至 100，`MaxPages` 为正数。`Type` 仅空或单字符 0 至 7。服务可能忽略错误分类，故返回的 `type`、`symbol` 必须与请求吻合。`NewsType` 是独立的信披码原文，不能传入 `Type`。
- `StockNoticeEndpoint()` 调用 `GET /v1/notice` 列表。`NoticeItem` 保留证券标识、原始代码、`ID`、标题、类别、信披码、链接是否存在、页偏移与行号，不取得正文或原件。`RawTime` 与 `RawUpdateTime` 保留 `time` 与 `update_time` 字面时间，未核时区、实际首发时刻与修订版本，无计量单位。每页实际接收时间见 `AccountDelivery.Received` 与各条 `Meta.Collected`。
- 默认从 `offset=0` 开始。用正的 `Offset` 可抽查已核实位置的历史页，明确报告前段未读。公开样例给出 `data.data[]`，未单列分页元数据的类型。本实现仅在响应 `data.total` 为可核非负整数时按该总数继续翻页。如有 `data.offset`，须与请求位置一致。无总数、页预算用尽、总数变动、重复编号及明显短页均停取并报告 `guanchao.ErrTruncated`，保留可用行。缺报与拒权、显式限流分别报告。相同 ID 属性冲突时隔离该编号并报告 `guanchao.ErrKeyConflict`。跨页没有稳定快照，禁止把偏移量持久化成增量水位。
- `Complete` 只表示本次原报列表已按可核总数读完。缺报、空响应、没有核实历史覆盖的日期筛选都不能证明无公告。指定 `Dates` 后对全部已取页按 `time` 字面日期过滤，不推测服务器排序，不用最早或最新一条猜测覆盖边界。即使匹配到记录也会报告未核实的日期范围。换码前后请按获权名录分别查证，再用[同窗档案回查](../disclosure.md#stock-notices)核对来源编号和证券关系。

[运行示例](../../examples/ashareapi/notices/main.go) `go run ./examples/ashareapi/notices` 只校验参数。本人已核权并提供 `ASHAREAPI_KEY` 后显式加 `-online -pages 2`，每页最多 10 条，最多两次请求。达到上限且仍有余页时示例以非零状态退出，不打印内容或编号。

[受控验证](../../ashareapi/notice_test.go)已覆盖同刻不同公告、冲突 ID、错码、限流、第二页拒权和多种分页边界。尚无本人付费账户，需授权后从个人服务器用独立工程核实真实页形、分类、计费、时区、更新记录和多日期样本，再与同一渠道同一时窗的全量授权目录逐个 ID 核对并持续观察。无法用猫爪无稳定编号的保留目录代替。

<a id="notice-detail"></a>
## 公告详情与正文

2026-12-31 上海核对[公告接口](https://ashareapi.com/docs/endpoints/notice/)、[标准版](https://ashareapi.com/pricing/standard/)和[更新日志](https://ashareapi.com/changelog/)。公告列表和详情共用 `GET /v1/notice`，标准版起，不能用体验版代替。`StockNotices` 和 `NoticeDetails` 必须独立选用，分别核对目录与正文阅读权限。同一客户端按账户合并预算，逐篇发送一次请求。持有 Key 不能证明第三方文字、附件、跨站下载、转发或持久留存的权利。

1. 从已获权的沪深单券公告目录取得 `NoticeItem`，调用 `item.DetailQuery()` 保留原编号、证券和更新时间。已另行确认 UTF-8 正文长度时填 `ExpectedBytes`。选择 `NoticeDetailEndpoint()` 和 `admission.PersonalResearch`，按 `id` 精确查询，不向详情地址传递其他材料的访问凭据。
2. 官方说明给出 `text` 或 `url` 两种形态，尚无可用账户核对完整层次。当前按统一信封下的 `data` 对象取两字段，有一项即可。不识别的结构、错证券或错编号报 `model.ErrProtocol`，两侧都有更新时间且不一致时报 `guanchao.ErrSnapshotChanged`。回显缺失时保留原请求身份并报告 `identity`，不能把它当成已核实的证券归属。`RawUpdateTime` 不保证首发时点、修订号或时区。保留每次采集的 `Received`。
3. 调用 `NoticeDetail.Text()` 只能读到本次响应通过格式和已知长度检查的纯文本。无正文或 JSON 回读后返回 `content.ErrUnavailable`。正文和原始链接不进入普通格式化或 JSON。`HasLink` 仅为存在提示，不能证明 PDF、附件类型或可达性，SDK 不跟随。原件须通过[另行获权渠道](../disclosure.md#documents)逐件核对，禁止把账户凭据转发到外站。
4. `version` 始终标为未覆盖，因来源没有已验证的版本标识。无独立长度还会标记 `length`。即使正文能读，结果仍为 `model.Partial`。HTML、媒体类型和已知长度错配分别检查 `content.ErrHTML`、`content.ErrMediaType` 和 `content.ErrInterrupted`，不得把错误页面或截断文字当作完整公告。单次信封超过账户响应预算时直接失败。不要向日志输出身份、全文或授权材料。

[示例](../../examples/ashareapi/noticedetail/main.go) `go run ./examples/ashareapi/noticedetail` 默认只核对本地请求。获权后设置 `ASHAREAPI_KEY`、`ASHAREAPI_NOTICE_STOCK`（如 `CN:XSHG:stock:600000`）、`ASHAREAPI_NOTICE_ID` 和可选的 `ASHAREAPI_NOTICE_UPDATE`，加 `-online` 才请求。只输出状态与数量，部分结果以非零状态退出。

[受控响应](../../ashareapi/notice_detail_test.go)验证产品隔离、拒权、已知长度、链接、错误页面、错号及时间变化。真实响应层次、回显、原件授权、失效和更新语义仍需本人对应产品及独立版本依据。在个人服务器按原目录匹配编号，逐个核对正文、长报告和附件，记录时效、恢复结果及每项权限，未获权时不得请求。

# 猫爪历史资讯

<a id="meoz"></a>
## 账户和调用条件

2026-12-31 上海核对[开发者入口](https://meoz.cn/)、[价格和权益](https://meoz.cn/pricing)。仅用于本人研究，先逐项确认已获对应历史产品、调用环境、后台运行、留存期限和展示范围的许可。网页或普通 API 访问不足以证明个人服务器能长期无人值守运行。没有明确授权时只看协议和合成示例。不得代购、转售、转载或公开展示。原有证券资料的离线导入仍然独立。

| 版本 | 标价 | 两站共享日额度 | 每秒 |
| --- | --- | --- | --- |
| 体验 | 29 元/周 | 10 万次 | 2 |
| 标准 | 490 元/年 | 10 万次 | 2 |
| 专业 | 990 元/年 | 10 万次 | 5 |
| 旗舰 | 1990 元/年 | 30 万次 | 10 |

猫爪和猫头鹰共享日额度。体验版高频产品另有每接口每日 100 次的约束。页面没有给出可直接推定本账户公告权益的依据。请先在账户核实产品归类、剩余次数及是否另收费。`NewHistoryClient` 单客户端串行、每秒最多 2 次、滚动 24 小时最多 10 万次，`HistoryConfig.Windows` 可进一步收紧。跨站、其他进程和本次启动前已花费的预算需由调用方统一预留。未核实额度不调用。

调用方提供可信单跳传输和 `guanchao.TokenSource`。SDK 仅向 `https://hist.meoz.cn:6688/api` 发 HTTPS POST，按已选产品、字段和用途校验后写入顶层 `apikey`。凭据不放网址，不自动登录或切库。不要记录请求体、响应、标题、原码或业务错误原文。配置不要序列化到共享位置。

<a id="announcements"></a>
## 单日公告留存目录

[历史公告 v1.0.52](https://meoz.cn/docs/query/history/finance/announcement)说明已保留 2025 至 2026 年的数据，实际范围须按日逐证券核对。`CompanyAnnouncements` 对应 `finance_announcement`，选择 `meoz.Source`、`model.MethodOnline`、`admission.PersonalResearch` 和 `AnnouncementEndpoint()`。按 `HistoryQuery.Day` 单日查全证券范围，不传股票代码，显式要求 `version=all`。只访问历史库，不回退日内。`ReadAnnouncements` 可读本人获权、同日同口径的原始分页文件，按当时请求填写 `HistoryPage` 的响应状态、偏移、上限和采集时刻。

- 按列名读取六位原码、披露日期原文、标题、来源类型和是否提供链接。默认六列文件的摘要忽略，在线只请求五列。链接可能含签名，不输出、不下载。原码没有场所，须另取当日证券目录核实。`Day` 仅为 `event_date` 所在原报日，采集时刻逐页见 `Record.Meta.Collected`。类别沿用来源原文，无计量单位。
- 日期零点可能是来源补值，不能认作首次可知。历史响应没有逐条稳定公告编号、修订指针或完整发布时间，不得把标题、行号、链接或摘要散列改作业务键，也不能直接交给[公告增量查询](../disclosure.md)。没有快照号，跨页总数相同也不能排除等量换行。
- `Limit` 每页 1 到 2000 条。`MaxPages` 为本次明确的正整数页预算。SDK 从偏移 0 读到响应 `total`，一次 `Query` 返回本批结果，原报分页位置见 `HistoryPosition`。同标题、同日乃至同原码的各行都保留。`Complete` 和 `Empty()` 只说明历史库本次原报按总数读完或显式为零，无法证明市场没有公告。
- 日期或行字段错误单列 `row.N`，其他有效记录仍可用。状态 401/403、429、业务码 1002 分别报告无权、限流、`ErrNotReady`，该次不再取后页。中途停止在 `offset.N` 保留 `ErrTruncated`，另可匹配 `ErrPageLimit`、`ErrSnapshotChanged` 或 `ErrRepeatedPage`。页偏移仅供复核，恢复时从头核对该日，不能作为下次增量续点。

运行[示例](../../examples/meoz/announcements/main.go) `go run ./examples/meoz/announcements` 只解析一条合成记录。本人明确获权后设置私有环境变量 `MEOZ_API_KEY`，显式加 `-online -day 2026-07-24 -pages 2` 会发送至多两次请求，按真实预算调整。结果只输出统计，失败或部分结果返回非零退出码。

当前只有[受控验证](../../meoz/announcement_test.go)，未取得本人历史公告账户或真实文件。后续用无替换独立工程核对原报逐页总数、沪深北场所、跨日及时效。严格增量还需获权源补足稳定编号、分渠道版本、首发与修订时点，持续消费验证同刻不同公告、故障恢复和空档补查。

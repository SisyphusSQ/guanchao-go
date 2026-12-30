# 全市场财经快讯索引

<a id="ashareapi"></a>
## AShareAPI 的授权边界

2026-12-31（上海）核对[快讯接口](https://ashareapi.com/docs/endpoints/flash/)、[更新记录 2026-10-18](https://ashareapi.com/changelog/)、[标准版](https://ashareapi.com/pricing/standard/)和[服务条款](https://ashareapi.com/terms/)。这条路径只供本人非商业研究，须持有标准版或更高档的有效快讯权限，确认当前个人服务器、后台调用、额度和第三方信息处理范围。**响应含正文，即使只读标题也要先核实接收与处理正文的权利。** 未核清时请停用。

`MarketFlash` 注册 `GLOBAL / news.reported_flash / event / online`。这里的范围仅指该供应商汇编的全市场栏目，不保证每个市场、发布单位或证券都有覆盖。只请求 `GET /v1/flash`。不连接第三方新闻站点，不从个股新闻、统计发布或其他产品借权、补数。SDK 不授予存档、长期建库、展示、转载或分发权。保留标题、来源或续取键前也要核清留存范围。

复用[个人账户配置](ashare-information.md#ashareapi)和同一客户端的并发、限频及退避控制。每页至多发一次请求，跨进程由调用方合计。官方标示每两条折一次，并列出单只证券不超过 30 条的优惠口径。该栏目不传证券代码，不推定享有单只优惠。文档说明缓存一分钟，预算不要依赖命中缓存或空结果退费。按本人实际扣次、IP 和限频确认可用页数。

## 首次查询和续取

相对 v0.1.0 新增独立入口。[示例](../../examples/ashareapi/flash/main.go)使用个人服务器定时环境，默认不读 Key、不联网、不保存数据。

```sh
go run ./examples/ashareapi/flash -limit 10 -pages 2
```

确认权限与预算后才可向进程提供 `ASHAREAPI_KEY` 并加 `-online`。续取时可用 `-previous` 指向同账户、同产品、同用途下已确认的完整 `[]ashareapi.FlashKey` JSON 文件。避免将 Key 放在命令行或日志中。示例仅打印计数，生产程序自行管理处理进度。

1. 将 `MarketFlash` 加入 `ashareapi.AccountConfig.Products`，选择 `admission.PersonalResearch`。使用 `FlashEndpoint()`、`FlashQuery{Limit: 10, MaxPages: 2}`。每页 1 至 200 条，页数必须为正。
2. 每轮从 `index=0` 开始，核对 `meta.returned` 和 `index`，翻页按同一 `limit` 前进。首次查询取最新一页，若最新一秒跨页，则取齐这一秒。按原报时间倒序，同秒保持上游顺序。接口没有指定日期或固定快照参数。
3. 仅在整轮成功、业务处理完成后，将 `ashareapi.FlashBoundary(r)` 返回的首秒全部键与业务进度一并确认。下一轮传到 `FlashQuery.Previous`。不要只保存一项、取末页偏移或跨账户混用。
4. 续取会包含旧边界整秒。按 `Upstream / Publisher / ID / RawTime` 标记 `Overlap`，保留同一秒新出现的编号。重叠只说明键相同，不能证明正文相同。不存在来源级稳定游标，跨页移动、早于边界的迟报、修改和撤回可能无法发现。需要这些保证时，应另取获权历史版本核对。

## 字段、异常和验证范围

- `ID`、`RawTime`、`Title` 和 `Publisher` 取自条目，标题可能为空。来源缺失时留空，不从传输层的 `Upstream` 猜测。时间只保留来源的秒级字符串，时区、首发和更新语义均未核。不能当作交易时刻或精确的可见时间。`Received` 和记录的 `Meta.Collected` 为各页取得时刻，结果层记录最后取得的响应时刻。
- `Index` 是页偏移，`Row` 是从 1 开始的页内行号。`HasContent`、`HasLink` 只反映正文和原链接是否非空。不给出正文、摘要、链接或永久出处保证。
- 空首页报 `model.ErrNotCovered`。失去旧键、乱序或上游改变可查 `guanchao.ErrSnapshotChanged`。同来源同号重复报 `ErrRepeatedPage`，时间、标题或正文与链接的有无冲突报 `ErrKeyConflict`，排除这组冲突记录。连续满页且尚未走完边界时若无下一页证据，报 `ErrTruncated`。超过页数预算还可查 `ErrPageLimit`。
- 存在缺口时，保留已确认的其他行和 `Failures`。遇拒权、限流、陈旧、降级或协议异常停止后续请求，沿用旧进度。等待上游允许后，核清权限、预算和可回溯范围再从首页重读。旧边界已不可见时须人工核清断档，不能自动跳到最新一页。
- 已用受控传输核对跨日、同秒跨页、续取和异常。未持有对应账户，尚无真实跨时段、来源对照、内容处理权及计费证据。恢复验收需在独立无本地替换的 Go 工程，用获权的个人服务器采集多时段窗口，对照原报次序、并列键、字段、取得时刻、计费和中断恢复。仅保留许可范围内的脱敏计数与差异。

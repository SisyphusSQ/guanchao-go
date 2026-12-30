# 分页、批量与增量续取

[可运行示例](../examples/pagination/main.go) 使用本地合成事件，执行 `GOWORK=off CGO_ENABLED=0 go run ./examples/pagination`。程序在临时私有目录中同时保存已消费的数据和续点。提交第一页后取消，重新读取文件并恢复，退出时清理临时目录。预期输出如下。

```text
恢复后共 2 页，3 条记录
第一项 3 条记录，第二项拒权
```

## 选择消费方式

| 入口 | 适用情况 | 结果顺序与身份 |
| --- | --- | --- |
| `QueryPage` | 调试适配器或直接读取原始页 | 保留来源顺序，`Next` 是提供方私有游标 |
| `Query` | 读取同一请求的原始页供领域层校验 | 保留重叠、冲突和来源顺序，不推测业务键 |
| `QueryWithTotal` | 读取原始页并在领域层另核唯一业务键总数 | 与 `Query` 取数相同，完整成功时另返回来源声明的总数副本 |
| `Stream` | 逐页处理，保存续点或中断后继续 | 按首次出现顺序交付每个业务键，可用外部存储另排序 |
| `QueryBatch` | 多标的部分成功、全量聚合，单标的也可用 | 输入顺序逐一返回，每项按业务键字符串升序排列 |

`Stream` 和 `QueryBatch` 均走[客户端分派与准入](client.md)，接受同一份 `Pagination[Q,T]`。`Key` 必须稳定、非空，并在一次请求内区分每笔独立业务。逐笔事件可用证券、业务日、事件号和修订号。选择无歧义的编码，排序有数字含义时可补齐位数。按日期单独去重会合并合法的同日事件。

同键且值的 JSON 一致时只保留首次出现的记录，页级采集时刻等元数据变化不构成值冲突。同键内容不一致时返回 `ErrKeyConflict` 和 `model.ErrData`，应核实快照或业务键。请求和记录须有能稳定表达业务含义的 JSON。`Version` 可加入查询中未序列化的条件、账号的非敏感配置代号、快照约定和键规则版本。改变这些条件时必须一起改变 `Version`。不要用账户密钥、令牌或签名地址作为标识。

## 控制单次取页次数

对自动翻页的客户端，可用 `guanchao.NewClient(guanchao.WithPageLimit(32))` 设置上限。数字仅示例。默认 0 不另设页数上限。来源允许空中间页，客户端无法单凭空页判断是否还有业务数据。持续更换游标可能让请求一直继续，应按来源规则设置页数上限和任务截止时间。

- `Query`、`QueryWithTotal` 和 `Stream` 每次调用计数，跨日期窗口累计。每个 `QueryBatch` 子请求独立计数。空页也占一次，传输层重试另按 [HTTP 策略](transport.md)控制。`QueryPage` 只取一页，外层循环由调用方控制。
- 最后一页恰好用完预算仍可成功。尚有后续时，在下一次取页前停止，返回部分结果。用 `errors.Is(err, guanchao.ErrPageLimit)` 和 `model.ErrNotCovered` 定位，检查失败范围和已提交的数据。
- `Stream` 下次从确认的续点开始，重新获得本次页数预算。若接连看不到记录或确认范围的进展，先检查来源，避免无条件自动续取。页数不能限制单页大小或历史摘要总量，参见[稳定性记录](stability.md)。

## 适配游标、页码和日期窗口

- 游标来源从空字符串开始，在 `Page.Next` 中给出下一游标。游标过期时应返回 `model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)`，不能静默退回第一页。
- 页码来源在 `FetchPage` 内用 `guanchao.PageNumber(cursor)` 读取从 1 开始的页号，填入来源确认的 `Page.Info.Number` 和 `More`，不同时填写 `Next`。空中间页和短页可以有后续。跳转页码与请求不一致时停止。
- 每页 `Complete` 只说明该页可用。只有来源能确认没有下一页时才留空 `Next` 且令 `More` 为假。末页没有证明、触及来源上限、服务端明确截断时，填写 `Info.Truncated` 或主动返回携带失败范围的 `Partial`。不能从条数、最后一行日期或空页猜测终点。
- 若同一页已是 `Partial`，且明确标记 `Info.Truncated` 或游标来源声明 `More` 却未给出 `Next`，客户端保留原失败和截断两项证据。可分别用 `errors.Is` 判断拒权等原始原因和 `ErrTruncated`。已有截断错误时不重复添加。`QueryPage`、`Query` 和 `QueryWithTotal` 保留可用记录，`Stream` 与 `QueryBatch` 把该页留在 `Pending`，续点停在上次确认的位置。
- 如果来源提供一个查询窗口内**唯一业务键**总数，填写 `Info.Total`。零要用指向零的指针，未知留空，不能把总页数或未去重行数当作总数。`Stream` 和 `QueryBatch` 记住已知总数，在窗口终点核对。`Query` 与 `QueryWithTotal` 发现原始行数少于声明值时判定截断，保留重放行供调用方核对。
- `raw, total, err := guanchao.QueryWithTotal(ctx, c, ep, sel, q)` 中的 `total` 是 `*int`。任一页可首次声明总数，后续声明须一致。未声明或查询不完整时返回 `nil`，总数变更时返回 `ErrSnapshotChanged`。即使总数已知，也须按业务身份区分重复与冲突，不能仅比较原始行数。
- [股票盘口和成交](stock-intraday.md#翻页和缺口)在行校验通过后，按同一标的、交易日和版本内的源序号核对已声明的唯一条数。同秒不同序号各计一条，同序号重放只计一次。去重后少于声明值时返回 `ErrTruncated`，多于声明值时返回 `model.ErrProtocol`，保留可读行并标为部分结果。没有声明总数时不从重放推断截断。
- 若有稳定快照标识，在每页 `Info.Snapshot` 中填写相同标识，跨窗口也要保持。SDK 不携带该标识替适配器锁定供应商快照。若来源没有快照保证，翻页时并发新增、删除、改序仍可能造成漏读。需要稳定回放时，使用固定版本输入或来源明确提供的一致性查询。

闭区间日期窗口从请求首日向后切分，包含首尾日，不擅自跳过休市日。每个窗口从第一页取到来源确认的终点，下一窗口从前一个窗口结束后的自然日开始。`Days` 不为零时必须提供 `Window`。它应复制原请求，只改日期和对应的日期子集。客户端复核窗口、市场、场所、资产和粒度，继续窗口内的游标还要核对改写后的请求。

```go
// 此处假设同一日同一版本只对应一条原始日线，q.Expected 未指定。
plan := guanchao.Pagination[stock.DailyRequest, stock.DailyInput]{
    Days: 30,
    Window: func(q stock.DailyRequest, dates model.DateRange) stock.DailyRequest {
        q.Dates = dates
        return q
    },
    Key: func(row stock.DailyInput) string {
        return string(row.Date) + "/" + row.Version
    },
    Version: "daily-date-version-v1",
}
items, err := guanchao.QueryBatch(ctx, client, stock.DailyEndpoint(), selection, []stock.DailyRequest{q}, plan)
```

`stock.DailyEndpoint()` 输出原始映射，窗口示例不执行日线口径归一。需要核对应有交易日、计量单位和同日冲突证据时使用 `stock.QueryDaily`。指定 `Expected` 时，窗口函数要选出对应日期子集并保留空集合与未指定的区别。

## 确认与保存

从 `guanchao.Checkpoint{}` 开始。`Stream` 给消费回调传入去重后的成功页和**候选**续点，空页也会调用。回调返回 `nil` 才确认该页。失败返回的 `StreamResult.Checkpoint` 指向最后一次成功确认的位置，`Pending` 另存来源明确标注失败或截断的未提交页。恢复会重新请求该页，不能把 `Pending.Records` 当成已入库数据。

1. 在同一事务中保存记录和 `next.MarshalBinary()` 返回的字节。若应用无法原子提交，应按业务键幂等写入后再提交续点。调用方可中断上下文来停止继续取页。需要保留本页时，先完成事务再让回调返回 `nil`。
2. 仅从可信私有存储加载续点。使用 `var from guanchao.Checkpoint`、`from.UnmarshalBinary(data)` 后，把 `from` 传给 `Stream`。校验和只识别意外损坏，不提供加密或防伪。普通 JSON 和格式化不会输出游标，不能用它们保存进度。SDK 不落盘，不运行常驻任务。
3. 续点绑定来源、取得方式、用途、端点名称、请求条件、窗口大小和规则版本。使用错误条件或失效游标时停止，确认原因后决定是否从固定快照重新读取。直接调用 `QueryPage` 时使用的是原始游标，调用方必须自行配对来源和条件。需要自动检查绑定时使用 `Stream`。
4. `Checkpoint.Progress()` 给出已确认页数、唯一记录数和覆盖。`Confirmed` 只包含已经完整结束的窗口。`Remaining` 从当前未完成窗口的首日一直保留到请求末日。无窗口时，直到全部读完才确认整个范围。部分失败时还应检查具体 `Failure.Coverage`。
5. 续点按已确认的业务键、值和页保存摘要，用于恢复后的精确去重和重放检测。未完成查询的内存与序列化大小随键数和页数线性增长。SDK 不保存历史正文。完成后只保留进度信息。大范围查询宜划分可独立确认的任务，并给整个任务设置[取消与超时](transport.md#超时限速与重试)。

## 批量和中断

`QueryBatch` 按输入顺序执行，每个请求独立筛选业务键，保留 `Request`、`Result`、`Err`、`Checkpoint` 和可能的 `Pending`。即使两个输入相同也分别返回。任务已取消时，剩余项逐一返回取消，不再访问来源。部分成功时汇总错误匹配 `model.ErrPartial`。

在 `model.MethodOnline` 下，同一来源的任一项返回拒权、限流或额度不足，后续项一律停止分派。已确认的记录与续点保留。用 `errors.Is(item.Err, guanchao.ErrBatchStopped)` 找出因前项限制而未发送的请求。其 `Err` 还匹配停止分类，`Result` 和 `Checkpoint` 为零值，没有 `Pending`。这些请求没有上游响应，不能记为各自收到拒权或空结果。先确认限制已解除，再用原请求新查未发送项。失败项从已确认续点恢复。[受控恢复示例](../examples/reliability/failure_test.go)在第二页返回 403，恢复原权限后先续读第二页，再查询此前未派发的另一项。

单项未覆盖仍可继续下一项。文件、计算及自定义方式的单项权限独立，保持原有处理方式。访问在线产品的适配器应注册为 `model.MethodOnline`。

检查单项 `Err` 后再读取 `Result`。在参数或准入阶段被拒绝时可能没有来源结果。已分派但没有取得可用页时，失败范围表示请求口径。`Result.Records` 只合并确认的页，保留各条的窗口出处。用相同请求和该项的 `Checkpoint` 调用 `Stream` 将后续确认页合入已有记录，整体排序由应用按业务键完成。

| 可识别错误 | 处理 |
| --- | --- |
| `ErrCursor` | 条件不匹配、游标损坏、失效或循环。不要自动从头拼接 |
| `ErrRepeatedPage` | 相同非空业务键集合在不同位置重放，即使顺序或游标已变也停止 |
| `ErrTruncated` | 明确截断、缺少下一游标或实际总数不足。确认供应商限制和失败范围 |
| `ErrSnapshotChanged` | 来源快照或声明总数变化。不可把不同快照当作同一批 |
| `ErrKeyConflict` | 相同业务键有不同内容。核对修订、身份或源端更正 |

## 从一项中断恢复到下一批增量

[批量恢复用例](../examples/pagination/recovery_test.go)在独立消费模块中模拟两只证券。第一只的首版事件已确认，第二页为空但仍有下一游标，第三页被截断。第二只拒权。对同一来源和快照，按以下顺序处理。

1. 分别检查两个 `BatchItem.Err`。保存第一只的 `Result.Records` 和 `Checkpoint`，将 `Pending` 留作诊断。第二只不再请求。若是整个账号或产品被拒，先停止该账号或产品的调用，不能改用其他账号尝试同一请求。
2. 先确认截断原因已解除。用 `item.Request`、原 `Selection` 和原规则调用 `Stream`，从第三页重取。已提交的首版 A 不再交付，修订版 A 与新事件 B 都要保留。改选另一来源后续点不匹配，取数前即返回 `ErrCursor`。账号、权限或环境会改变数据范围时，用不含密钥的 `Pagination.Version` 区分，不能只凭同一来源名继续。
3. 只有 `Progress().Done` 才能推进本次固定范围的完成标记。断点用于恢复同一查询。下次增量须用新的查询范围和零值续点，按来源的**发布或变更时间**覆盖迟报及更正。边界若可能同秒多条，重读交界并由应用按稳定身份和修订号幂等合并。没有变更时间或快照承诺的来源要另做回查，不能从最大业务日宣称增量完整。

在源码根目录可运行 `GOWORK=off CGO_ENABLED=0 go test -v -run '^TestExternalPagination$' .`。示例只用合成事件，应用自己保存进度，SDK 不保存私有游标或执行定时任务。

[确定性分页用例](../stream_test.go) 在首、中、末页分别注入中断，比较一次读取与恢复后的业务键集合、页数、覆盖和请求次数。还覆盖批量拒权、消费回调失败、窗口续点错配、重放、截断及原始日线端点。用例均使用构造输入。

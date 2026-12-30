# AShareHub 机构调研

[沪深 ETF 申赎成分原报](../pcf-history.md#asharehub)使用独立产品和路径，与本页产品共用账号额度。

<a id="asharehub"></a>
## 使用条件

上海 2026-12-31 核对[开发文档](https://asharehub.com/zh/docs)和[价格](https://asharehub.com/zh/console/pricing)。V2 提供 REST、Python 及 MCP，面向开发者和量化研究。仅本人明确确认所选产品允许个人程序读取、当前设备或个人服务器无人值守，以及所需字段处理范围后才可启用。公开接口说明不能代替个人授权。未核实账号、后台适用范围、正文、存档及对外展示许可。禁止据此自动注册、试用、购买或转发。

| 档位 | 标价（美元/月） | 来源上限 |
| --- | --- | --- |
| Free | 0，注册取 Key | 每 Key 100 次/北京时间自然日 |
| Pro | 19.9 限时，标示原价 29.9 | 全接口共 100 次/分钟 |
| Business | 39.9 限时，标示原价 69.9 | 全接口共 300 次/分钟 |

[客户端](../../asharehub/client.go)只接受显式选择的产品，通过固定 HTTPS GET 路径发送 `X-API-Key`，拒绝跳转。与 AShareAPI 没有凭据、价格或权限继承关系。同一客户端单并发，所有产品保守共用滚动 24 小时 100 次限制。`Windows` 可收紧。启动前另核同账号其他客户端、历史用量和剩余额度。单页 4 MiB 上限。明确拒权、429、超额、协议异常或传输失败时停发，保留已取得的有效行和失败范围，不自动续跑。获权者先核实原因和服务端 `Retry-After`，在权限或额度恢复后重新查询原事件和参与记录。

## 原报口径

- [活动](https://asharehub.com/zh/docs/institutional-surveys)以单券、接待日请求。`Limit` 为 1 至 500，正文只在客户端 `AllowMinutes` 与请求 `IncludeContent` 都开启且 `Limit` 不超过 20 时取用。`Survey.Minutes()` 返回本次读取的纯文本，缺文报告未覆盖，网页报告异常，正文不进入 JSON 和默认格式化。只保留公司、接待方式、地点和原报参与记录数，省去接待人员。`EventID` 随修订可能变化，不能计作稳定场次。
- [参与记录](https://asharehub.com/zh/docs/survey-participants)另选产品。用活动的 `ParticipantQuery(limit, maxPages)` 绑定原证券、接待日、事件及原报条数。每页 1 至 1000 条。`ParticipantID` 为记录号，只保留来源已给的机构名称、类型，不导出个人名单，不补匿名机构。同名行保留。原报条数、明细行数、机构总数分别核对，不能替换。
- 依据[官方 Python SDK](https://pypi.org/project/asharehub/)的[公开契约](https://github.com/ChuYiCui1/AshareHub/blob/main/asharehub/public_contract.json)与[实现](https://github.com/ChuYiCui1/AshareHub/blob/main/asharehub/client.py)，受控验证采用 JSON 对象数组、字符串标识、沪深带后缀代码和八位日期，尚待获权实报核对。只接受对应证券及接待日，参与行另核事件号。`Position.Received` 为本页接收时刻，`Day` 为北京时间接待日。无可靠公开时刻、稳定版本、永久链接或全量保证，不转作严格披露回放。
- 从 `offset=0` 按实际行数递增，遇短页结束。`MaxPages` 为正整数预算。满页耗尽预算报 `ErrPageLimit` 和 `ErrTruncated`。多页无快照令牌，短页收尾仍报告 `ErrUnversionedPages`，倒序或重号报告 `ErrSnapshotChanged`。明细条数不符另报 `ErrParticipantCount`，不足加 `ErrTruncated`。活动空数组仅表示该请求无命中。参与记录查空且未取得对应活动原报条数时，不能确认空集。

## 恢复和验证

[默认离线示例](../../examples/asharehub/main.go)不读取密钥或联网。持有人逐项核权后，使用自己的机密注入方式提供 `ASHAREHUB_API_KEY`，在独立模块无本地替换的个人服务器执行 `go run ./examples/asharehub -surveys`，需核对参与记录时另加 `-participants`。示例只查 301177.SZ 在 2025-08-29 的接待活动，原报恰一条且未报错时才查其参与记录，共最多两次 GET。只输出计数或错误类别。

当前仅有受控协议与[正式活动记录的离线核对](../interaction.md)。恢复时先核实可追溯的历史范围和服务器授权，再对照真实行、活动标识、接待日、方法、参与条数及修订。纪要原件和公开时点须独立核对。没有该账户的实取、名单及原件证据，无法确认在线验收。

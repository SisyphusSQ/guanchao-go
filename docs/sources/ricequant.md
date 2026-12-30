# 米筐 RQData 股票状态记录

<a id="ricequant"></a>

2026-12-31（上海）查阅[获取协议](https://www.ricequant.com/doc/rqdata/http/data-process)、[HTTP 与 Python 方法的对应关系](https://www.ricequant.com/doc/rqdata/http/interface-method)、[股票方法和字段表](https://www.ricequant.com/doc/rqdata/python/stock-mod)和[许可证与流量说明](https://www.ricequant.com/doc/rqdata/python/manual)。只支持已经取得相应 RQData HTTP 权益的个人研究。接口说明不证明任何账户、目标环境、第三方客户端、材料留存或展示已获许可。

## 调用边界

- 先核对本人订阅允许的产品、所查证券和历史、个人服务器与非交互执行方式，以及读取和处理所需权限。禁止借用凭据、共享、转发、对外展示或开通服务。未经单独许可不保存上游原报。不能将试用许可、客户端安装或 Python 示例当作 HTTP 方法可用证明。
- 只接受已取得的本人 `guanchao.AccessToken`。必须提供实际有效截止时间，已过期、未设或剩余超出两小时时均拒绝。来源规定重新获取凭据会使旧令牌失效。SDK 不保存登录密码，不访问认证接口，不尝试续签。仅预检时令牌可留空。收到 401 或 403 后本客户端停止使用该令牌，先核实权限与有效期，再由本人另行配置。限流按来源要求等待。
- `ricequant.NewClient` 只为一个 `Product` 注册方法。使用可信且单跳的 `Transport`，禁止记录头、原始响应、请求体或凭据。固定对 `https://rqdata.ricequant.com/api` 提交 JSON，先核对单证券、授权方法及允许的参数。专用传输仅向该目标发送协议要求的 `token` 认证头。不跟随跳转，不重试或切源。
- 按订阅显式传入非空 `Config.Windows` 及 `MaxResponseBytes`。每客户端单并发，单次最多读取 8 MiB。响应字节限制只保护本地读取，不能据此限制计费流量。许可证可能另有每日流量和到期限制，需在请求前核实 HTTP 计费口径与账户跨程序余额。未证实具体账户配额。
- 按[合约代码](https://www.ricequant.com/doc/rqdata/python/generic-api)限定沪深 A 股候选范围，使用六位代码及 `.XSHG` 或 `.XSHE`，`market` 固定为 `cn`。历史身份及有效期须独立核验。此处缺少北市标识、相应方法覆盖和合同依据，北市未准入。

## 上市变动原因

选择 `ricequant.StatusChanges`，用 `StatusQuery` 指定一只股票和变动日闭区间，在 `StatusEndpoint()` 请求 `get_status_change_reason`。向 `order_book_ids` 传一项，起止日期为 `start_date` 和 `end_date`。日期均按上海自然日解释。

- `ReportedStatus` 保留 `order_book_id`、`change_date`、`change_type` 和 `change_reason`，类型与事由原文分列。包括暂停上市、整理、终止和摘牌等类别。原报可能同时含预计安排和实际事项，不从文字自动构造阶段。暂停上市不能说明当天临时停牌的精确时段。
- 覆盖按请求日期及逐条变动日分别标注，`Meta.Collected` 为获取时间。两者都不能推定公告已公开。不要用同一状态补齐中间年份、恢复上市、精确摘牌时刻或首次可见版本。要回放历史股票池，按[证券沿革](../stock-history.md)另查正式公告、修订与生效依据。

[示例](../../examples/rqdata/main.go)默认只核对注册与请求范围。

```sh
go run ./examples/rqdata
go run ./examples/rqdata -venue XSHG -code 688086 -start 2023-06-01 -end 2023-07-31
```

仅在本人确已获权后，安全传入 `RQDATA_TOKEN` 与 `RQDATA_EXPIRES_AT`（带时区的 RFC3339 截止时刻），对所选命令追加 `-online`。示例以 `Server | Scheduled` 仅请求一次，限制本次响应为 1 MiB。只输出条数、状态和错误类别，部分覆盖也非零退出。

## 响应及缺口

按公开的通用 HTTP CSV 规则和逐产品字段表对接。支持 UTF-8 的 `text/csv` 和 `text/plain`，按表头匹配，日期读取 YYYY-MM-DD。缺列、重复、列位漂移、错证券、越界日期或语法损坏均不静默通过。完整表头无数据行表示未覆盖。解析中断保留已取得的有效记录。未获真实响应核对表头、日期编码及运行环境。实际协议不同须先复核再调整。

单批没有稳定事件标识、连续版本和完整性证明。有记录时报部分结果及 `ricequant.ErrHistory`，逐条检查 `Records`、`Failures` 和错误，不自动合并重复事项。当前仅有受控传输和独立配置预检。无已获授权令牌，未发真实产品请求。恢复时在本人服务器的无替换工程对照[退市历史样本](../stock-history.md#来源核对与未验范围)，分别核实两所变动日期、正式事由、历史空缺、可见时点与异常状态。

# 智元星火停复牌日期与事由

<a id="sparkdata"></a>

个人研究需要核对停牌日、复牌日、所报天数和事由时，可选择 [StockHaltResume](https://spark-data.cn/data/operations/StockHaltResume)。它是一次单券的历史查询，不提供交易所公告版本、实际盘中时刻或不曾停牌的证明。另见[停复牌核对顺序](../stock-suspensions.md)。

## 谁可以用

2026-12-31 上海时间核对[产品](https://spark-data.cn/data/operations/StockHaltResume)、[请求规则](https://spark-data.cn/api-reference?operation=queryDataOperation)、[套餐](https://spark-data.cn/plans)及[使用协议](https://spark-data.cn/legal/terms)。基础行情列入注册体验范围，不能据此推定已有 Key、任一证券可查或个人服务器使用权。只供本人核准产品、证券、日期、设备、自动调用环境、费用及租户剩余额度后的个人非商业研究。凭据须来自本人现有有效账户。

- 不自动注册、激活、续费或切换免费池。禁止全市场遍历、批量回填多年档案或高频循环。不得公开展示、转发、提供数据服务、用作对外模型或交给外部代理处理。
- [使用期限和清理](sparkdata.md#使用期限和清理)同样适用于本产品。限本人独占设备，任务结束或单条资料取得满 24 小时，先到即清除。失权立即停用，最迟 24 小时内彻底清除残留。不得落盘、建库、归档可还原资料或记录原报、请求体和密钥。
- `sparkdata.NewHaltClient` 仅注册本产品。配置 `Config.Token`、非空 `Windows` 及可信单跳 `Transport`，不跟随重定向、重发或切源。客户端单并发、每分钟最多 20 次，还执行传入的更紧窗口。计数不跨进程、客户端和同账户其他 Key。注册体验档公开的常规请求限额为每日 200、每月 3000，另有日线跨度 366 天等条件，实际按本人有效权益执行。操作级最大跨度不代表该账户可查到这些数据。

## 单券单页

`HaltQuery` 指明已核的人民币普通股、日期闭区间、从 1 开始的页码和 1 至 2000 的页大小。产品级区间上限按含首尾 3660 天处理。使用[当时有效的代码](../historical-daily.md)，沪深限 A 股候选段。北市 43、83、87 开头的旧码限 2021-11-15 至 2025-10-08，存量换码后的 920 从 2025-10-09 开始。更早的原生 920 需单独核实并显式指定 `Original920`，不早于 2024-05-30。单券实际有效期、旧代码存档与产品覆盖仍需另证，不能自动换码。

[调用示例](../../examples/sparkhalts/main.go)只核对请求，不联网。

```sh
go run ./examples/sparkhalts
go run ./examples/sparkhalts -venue XSHE -code 301557 -start 2025-03-04 -end 2025-03-04
go run ./examples/sparkhalts -venue BJSE -code 839680 -start 2025-06-16 -end 2025-06-17
```

仅在本人逐项获权后安全传入 `SPARKDATA_API_KEY` 并给所选命令追加 `-online`。示例以 `Server | Scheduled` 发送一页请求，只打印计数和错误类别，部分结果也非零退出。请求固定为 `POST https://spark-data.cn/v1/data/operations/StockHaltResume`，使用 Bearer 认证。参数 `stockObject` 仅放一个完整代码，`beginDate`、`endDate` 使用 YYYY-MM-DD，`pageNo`、`pageSize` 为文本。单次限 8 MiB 及 10000 条原始行，不自动翻页。

## 原报与未证实部分

- `ReportedHalt` 区分 `stockobject` 平台内码与 `stockcode` 证券代码。核对响应的完整代码或已确认的六位当期原码。跨场所、跨期时不自动关联。网关生成时间与 `Meta.Collected` 均非首次公告时间。
- `haltdate`、`resumedate` 按上海业务日保留，`haltreason` 为供应商所报事由。两端均有时要求日期顺序合理且区间与请求相交，跨界不截短。只报一端时该日须在请求范围内。产品未明确筛选是依据起日、止日还是交集，不能把缺行解释为正常交易，也不能把日期边界外推为精确复牌时刻。
- `haltcalendardays` 与 `halttradingdays` 分别是自然日、交易日天数，原报零保留为零，缺报用 nil，禁止用未核的差分或周末规则补足。正式事由、临停、恢复与休市按当时可知的公告和场所日历另行判断。
- 空页未覆盖。好坏行并存时保留有效项。短页也没有版本与完整历史依据，返回 `sparkdata.ErrHaltHistory`。满页、多返或不是第一页均有 `guanchao.ErrTruncated`，只读页大小以内的行。401、403、限流及失权停止，不自动补取。
- 目前只经受控传输与本地预检，无本人获权 Key，未向产品发请求。恢复时用无本地替换的独立工程在本人服务器逐项核对[三市正式样本](../stock-suspensions.md#公开事实与验证范围)，包括日内临停、跨休市时段、原因变更和明确不停牌。仅记录获准的不可还原核对结论。

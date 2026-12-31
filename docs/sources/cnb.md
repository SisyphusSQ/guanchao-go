# 捷克克朗计价的外汇市场参考价

<a id="cnb"></a>
## 公布日和使用条件

**Source: the CNB**。捷克国家银行在[英文格式说明](https://www.cnb.cz/en/faq/Format-of-the-foreign-exchange-market-rates)中列出供程序处理的单日 TXT，按工作日约 14:30 更新。按[公布与有效期说明](https://www.cnb.cz/en/financial-markets/foreign-exchange-market/central-bank-exchange-rate-fixing/central-bank-exchange-rate-fixing/)，一张表可能继续适用于后续周末和节假日。SDK 查询布拉格当地的**公布日**，不会按有效自然日顺延报价。该时刻是通常的发布安排，无法证明某个版本首次可见的精确时间。

本人非商业研究按[网站使用条件第 3 节](https://www.cnb.cz/en/privacy-statement-and-disclaimer/disclaimer-copyright/)保留 `Source: the CNB`，可直接取 `cnb.Attribution`。原始文件及内容保持不变，使用者的折算另列。本入口不保存或分发原表，不涉及其他作者资料、图像或标识。调用者须使用可信的匿名单跳传输。仅限本人设备、本人服务器及已确认的定时研究用途。

CNB 提醒避免无必要或过量访问。每个公布日按需合并所有目标币种，一份表只取一次，跨进程自行协调。客户端串行，发送间隔至少一分钟，默认总时限 30 秒，响应上限 1 MiB，不重试、不跟随跳转。间隔是客户端的保守选择，未获官方数字配额。拒权或限流即停，先核清权限和等待信号。

## 查询及结果

`cnb.NewClient` 登记 `cnb / CZ / fx.reference / day / online`，要求显式 `admission.PersonalResearch`。新内置来源名 `cnb` 同时保留，原先使用同名的自定义来源需改名。[示例](../../examples/cnb/main.go)默认离线，加 `-online` 才向 CNB 发送一次请求，不输出原始汇价。

```sh
go run ./examples/cnb -date 2026-10-22
```

`cnb.ReferenceEndpoint()` 接收 `cnb.Query{Date: "2026-10-22", Bases: []model.Currency{"JPY", "USD", "CNY"}}`。日期按 `YYYY-MM-DD` 传入，客户端将查询参数编码为 `daily.txt?date=22.10.2026`。基准币互不重复，不能含计价币 CZK。[捷克实际分币](https://www.cnb.cz/cs/o_cnb/20-let-cnb/milniky-uplynulych-20-let/)前的日期及布拉格未来日期不发请求。最早可请求日为 1993-02-08，具体日期和币种是否有报仍须看来源。

- `Observation.Date` 从响应首行读取，`Issue` 是年内期号，不能跨年单独定位。`Zone` 为 `Europe/Prague`，`Result.Meta.Collected` 为实际取得时刻。未披露逐笔观测、修订链或定稿时间，不用本次回查恢复更早的可见范围。
- 市场汇率段按 `Amount`、`Code`、`Rate` 读取。`Reference.Quantity` 个 `Pair.Base` 对应 `Rate` 个 `Pair.Counter`（CZK），保留十进制尾零。1999–2001 年表后另附的计算汇率不混入市场参考价。百日元折成每一日元时，用 [fx.Reference.Convert](../../fx/reference.go) 指定原方向和数量 1，倒数换算直接取原始数量除以原价。换算仅属使用者推导。CNY 对 CZK 的参考价和倒数都不能当作人民币中间价、可交易买卖价或交割日。
- 早于请求日的表返回 `model.NotCovered`，查询错误同时匹配 `model.ErrNotCovered` 和 `fx.ErrDate`。不能据此确认休息日或停报。晚于请求日报 `model.ErrProtocol`。有效表缺币种只对该币对报未覆盖。同币对重复且数值或精度冲突报 `guanchao.ErrKeyConflict`，数量或价格非正分别报 `fx.ErrQuantity` 或 `fx.ErrPrice`。有可用行和缺口时一并返回 `Records`、`Failures` 和 `model.ErrPartial`。完整性只针对所选币种。

## 已核范围

上海 2026-12-31 10:49 对 2026-10-22 日表做一次匿名请求，HTTP 200，英文首行 `22 Oct 2026 #204`，其后为列名及 30 行数据。JPY 按 100 单位，CNY、EUR、HKD、USD 各按 1 单位，五项原价均有三位小数。这里只核实响应形态。[受控用例](../../cnb/client_test.go)以自编值核日表、百单位换算、旧表和拒权限流，未据此认定独立客户端实测通过。

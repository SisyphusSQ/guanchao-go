# 板块行情榜与同源收盘复算

<a id="ashareapi"></a>
## AShareAPI 付费整表

2026-12-31 按[产品说明](https://ashareapi.com/docs/endpoints/sector/)和[查询指南](https://ashareapi.com/docs/guides/sector-rotation/)核对。当期产品包含行业、概念、地域板块。已列字段没有逐行类别、层级、成员版本、时间、榜单总数、并列规则或数字名次。**行号只能定位原表，不能视为名次。**

- 仅为本人已获权的个人非商业研究注册 `ashareapi.SectorBoard`。先核对[账户条件](sources/m2-accounts.md)、整表权益、运行环境和可用余额。档位名称不能单独证明某一产品已获权。本人服务器和后台调用另需确认许可，按真实环境选择 Local、Server 或 Server 与 Scheduled，使用 `admission.PersonalResearch`。
- 通过 `NewAccountClient` 在可信单跳传输上调用 `SectorBoardEndpoint()`，准入能力 `sector.reported_board`。只向 `GET /v1/sector` 发送本人已有 Bearer Key，无查询参数。匿名板块快照、单板块分时及其他账户产品均不能开放整表。只使用响应顶层 `structured`，正文 `data` 不作后备。
- 按响应体积每 256 KB 计一次，单次请求可能扣多次。共用该客户端的产品均按单并发、每分钟至多 30 请求控制。可用 `AccountConfig.Windows` 叠加更紧窗口。客户端 1 MiB 接收上限和请求控制均不能代替余额或多进程总额。限流、配额不足及拒权即停，遵守服务等待要求。无自动重试、购买、提额、切源或匿名降级。

[示例](../examples/sectorboard/main.go)默认不读取密钥、不联网，先检查配置，再用合成日线核对涨幅。本人确有权限、接受计费且确认额度后，才能设置 `ASHAREAPI_KEY` 并追加 `-online` 请求一次。本人服务器另加 `-server`。示例对部分结果打印汇总后以非零状态退出。

```sh
go run ./examples/sectorboard
go run ./examples/sectorboard -check pt01801085
```

`SectorBoardQuery.CheckCodes` 只在本地标出未见的板块，不会发给服务商，不缩小整表或费用。无论是否提供名单，都不能据此证明已覆盖整个市场。

## 如何读取原报

| 字段 | 语义 |
| --- | --- |
| Position、Code | 原表从 1 开始的位置和原码。只识别与[板块行情](sector-prices.md)一致的 `pt` 加八位数字，未知行保留原位置的失败标记，不重排。重复原码保留所有行并标 `Conflict` |
| Name、RawLeader、RawUpCount | 来源显示文本，限调用方在内存内读取，不随默认 JSON 导出。领涨股文本不拆证券身份或收益，形如 `8/10` 的家数不猜分子分母 |
| ChangePercent | `changePct` 的百分值，1 表示 1%。未证明具体基准、时刻和窗口 |
| RawMainNet、RawMainNet5D、RawMainNet20D | 当期、5d、20d 标记的主力净流入原数，不推测币种、倍率、窗口边界或组成算法 |
| RawMainInflow、RawMainOutflow、RawTurnover、RawTurnoverRate | 分别保留流入、流出、成交及换手列原数。不能按万元或比例换算，不把两侧差额当原报净额 |
| AccountDelivery | 实际采集、上游标签、陈旧和降级证据。接收时间、缓存年龄与业务时间分开。标签一致不能证明分类同版 |

逐列保留明确的零，缺列、空值或坏列不能补零。检查 `Records`、`Failures` 和返回错误。空报表示未覆盖。涉及截断时另报 `guanchao.ErrTruncated`，不自行补榜。即使所有可读列都有数，仍返回 `model.Partial`，包含 `ErrSectorBoardScope`、`ErrSectorBasis`、`model.ErrTimeUncertain` 和 `model.ErrUnitMismatch`。不得把这些行与其他分类体系、其他供应商资金分档或自行复算的名次拼成同一榜。

## 何时可以和板块行情对照

仅在另有证据的收盘场景调用 `SectorBoardRow.CompareDaily`。不能用只有日期的 `SectorQuote` 进行盘中同刻比较。须独立核实下列条件。

1. 用原码、原行号及该次取得时间绑定 `SectorClosingBasis`。证明实际分类、版本、统计范围、业务日、基准收盘日、适用的实际收盘时间 `ClosedAt` 与收盘榜定义。另填证明材料的 `Published`，不从采集日期推断。
2. 提供同原码、同上游标签、同口径的两条 `SectorDaily` 原报，先基准日再业务日。验证正收盘点位、上海日期、收包时刻、证据在截止点的可见性及服务状态。若当天收盘前已取得该榜，或存在同码冲突，拒绝比较。不同板块、不同版本、不同成交范围或不同基准不能声明适用同一依据。
3. 两个返回值均为精确有理数。第一项为 `(本日收盘 / 基准收盘 - 1) × 100`，第二项为原报涨跌百分数减复算百分数，单位为百分点。保留差异，由使用方依据来源规则另行处理精度。不由金额列推算名次，也不给板块轮动建议。

## 已核范围和待恢复项

相对 v0.1.0 为新增入口。测试使用合成数据和受控传输，覆盖原表跳行、重复、缺列、权限、截断、超出浮点精确范围的金额、独立收盘证据和时效。没有已授权的付费整表，未核真实档位、扣额、完整性、个人服务器或跨板块及跨交易日差异。

获得对应本人权益和使用许可后，须在无本地替换的独立工程中，跨行业、概念板块及交易日保留可披露的时间、请求数、缺口和差异。另核总范围、排名及并列规则、资金定义及倍率、成分版本和同源可比价格。无证据的项目仍未核。不得在共享日志保存密钥、请求、原报或响应正文，不向第三方展示或转发，留存权限另核。

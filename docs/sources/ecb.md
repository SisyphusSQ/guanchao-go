# 欧元参考汇率

<a id="ecb"></a>
## 个人研究用途和数据定义

**Source: ECB statistics**。2026-12-30（上海）核对[欧洲中央银行参考汇率](https://www.ecb.europa.eu/stats/policy_and_exchange_rates/euro_reference_exchange_rates/html/index.en.html)、[统计资料复用条件](https://www.ecb.europa.eu/stats/ecb_statistics/governance_and_quality_framework/html/usage_policy.en.html)和[免责声明](https://www.ecb.europa.eu/services/using-our-site/disclaimer/html/index.en.html)。仅取 ECB 自行发布的[最近 90 日 XML](https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist-90d.xml)，限本人低频获取和信息研究。保留来源、统计值和元数据，单独注明使用者的换算。第三方资料另核。

ECB 按一欧元对应的外币数量发布参考价。工作日通常在欧洲中部时间 14:10 左右协商、16:00 左右更新，[TARGET 休市日](https://www.ecb.europa.eu/ecb/contacts/working-hours/html/index.en.html)例外。该时间表不保证每条记录的可见时刻。报价仅供参考，不能将日期推作实时交易时间，也不能作为现汇买卖报价。

### 如何调用

`ecb.NewClient` 注册 `ecb / EA / fx.reference / day / online`，EA 在本路径表示欧元区。实例支持本机、本人控制的服务器和由调用方安排的定时读取，使用 `admission.PersonalResearch`。每次查询取一份固定 XML，按需选多日多币，不按币种分次请求。来源没有在上述说明中列明数字配额。客户端单并发、请求至少间隔一分钟、总时限默认 30 秒、响应上限 1 MiB，无自动重试或跳转。按发布节奏调用，多个进程共用出口须自行协调。限流按响应等待，拒权即停，核清访问条件后再恢复。

[示例](../../examples/ecb/main.go)默认离线核对参数。确认符合用途后执行以下命令之一。

```sh
go run ./examples/ecb -online
go run ./examples/ecb -online 2026-12-24 2026-12-25
```

第一条取最新日。第二条演示一个正常日期和一个休市日，须在近 90 日窗口内选取样本，部分成功会打印可用行和缺口，再以错误退出。

- `ecb.Query.Counters` 给出不重复的计价币。`Dates` 和 `Latest: true` 二选一。日期按源文件自然日，保留请求顺序。`Latest` 只用文件中最大的业务日期，所有币种共用该日，不能把早期某个币种的值填进最新日。请检查实际日期判断是否满足晨报需要。
- `ecb.Observation` 的 `Publisher` 和 `Subject` 保留发布机构和资料名，`Date` 是文件 `Cube.time`，`Zone` 按发布机构所在地记为 `Europe/Berlin`。`Reference` 中 `Pair.Base=EUR`、`Quantity=1`，`Rate` 按原始十进制保留小数位。`Result.Meta.Collected` 是本次采集时间。`Record.Meta.Coverage.Dates` 是单行日期。XML 未列逐项观测时刻、首发时刻、版本号、修订链及生效或交割日。只可核对本次所见版本，不能按更早截止时刻回放，延迟未知。
- 某日无条目同时匹配 `model.ErrNotCovered` 和 `fx.ErrDate`。该日存在但所选币种缺报只匹配前者。检查 `Failures` 中的日期和货币对。不能仅凭空缺断定休市、未发布或永久停报。全表无日期时为 `NotCovered`。同键同精度原报合并。数值冲突报 `guanchao.ErrKeyConflict`，格式损坏报 `model.ErrParse`，非正值报 `fx.ErrPrice`。有效项与失败同时存在则为 `model.ErrPartial`。另区分 `ErrUnauthorized`、`ErrRateLimited`、`ErrProtocol`。
- `fx.Reference.Convert` 只从原报进行同向或反向换算。用 `fx.Format` 明确目标币对、数量、小数位数和舍入方式。以原报基准数量 Q、原报价格 P 表示，目标数量 N 的同向金额为 N × P / Q，反向为 N × Q / P。仅在末步舍入。`Conversion.Origin=derived`，`Rounded` 标识实际精度损失。派生值不填充买卖侧，也不做两条欧元汇率间的交叉换算。

相对 v0.1.0 新增独立参考价入口。原有[人民币中间价和买卖报价](../fx.md)仍使用调用方有权处理的资料。ECB 的 EUR/CNY 及反向折算均不能充当人民币中间价。中国货币网电子采集[仍暂停](access.md#s28)，须有明确的个人后台、币对、引用和留存权，再按获权产品独立核验。不能借第三方转载恢复。

### 开发核对

2026-12-30（上海）Darwin arm64、Go 1.25.0、`GOWORK=off`、`CGO_ENABLED=0`。22:57:33 取样一次。23:01:19 由独立工程以本地替换接入开发树，单次 GET 得到 68,416 字节，63 个报价日 × 29 个币种，共 1,827 个参考价。与官方网页 12 月 29 日当期显示核对，USD 1.0662、JPY 173.57 和 CNY 7.1143 均相同。

按 12 月 24、25、29、30 日和 USD、JPY、CNY、RUB 查询同一文件。独立读取 XML 令牌对照原报字符串，再用有理数计算两种方向的百单位金额，保留 6 位、最接近且中点远离零。9 项原报、18 项换算差异为零。

| 来源日期 | 原报 1 EUR 对应金额 | 使用者换算 100 EUR 对应金额 | 使用者换算 100 单位外币对应欧元 |
| --- | --- | --- | --- |
| 2026-12-24 | 173.21 JPY | 17321.000000 JPY | 0.577334 EUR |
| 2026-12-29 | 7.1143 CNY | 711.430000 CNY | 14.056197 EUR |
| 2026-12-30 | 1.0597 USD | 105.970000 USD | 94.366330 EUR |

12 月 25 日为官方列明的 TARGET 休市日，缺该日四组报价。另三日各缺 RUB，与官方参考汇率页列明的卢布停报一致。程序保留 9 条有效记录和 7 个失败范围。以上为开发环境观察。

同日上海 23:08 本人服务器以无替换模块 [0b4fd83e363a](https://github.com/SisyphusSQ/guanchao-go/tree/0b4fd83e363a8be2ca4c1598569bd9851017a940)、Go 1.25.0、Darwin arm64、关闭 CGO 查询，首次传输中断，程序未取得报价。23:09 另一次独立消费取得 63 日资料，按上述四天及四币种核对，9 项报价、7 项缺口及 18 项百单位换算均与独立解码结果一致。另见[次日开盘前的六项复核](../workbench.md#preopen)。两组换算均由使用方完成。人民币中间价和可成交报价另验。

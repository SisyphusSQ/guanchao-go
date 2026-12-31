# 查询人民币中间价与外汇买卖报价

需从米筐获取人民币中间价原报时，参阅[持权入口](sources/rq-fixing.md)。该查询保留业务日期和来源方向，不提供买卖价或历史发布版本。下文另述已获准资料的本地查询。

个人研究需要央行参考汇率时，可按公布日查[捷克国家银行日表](sources/cnb.md#cnb)，直接保留百日元等原始基准数量。也可查询[欧洲中央银行欧元参考价](sources/ecb.md#ecb)。两类报价均使用 `fx.Reference`，各自保留原始方向和日期，不推算人民币中间价。

用 `fx.Read(source, reader)` 读取有权处理的自有 JSON 数组，每项是一条 [Quote](../fx/book.go)。用 `Book.Lookup(ctx, q)` 指定业务键和可知时点。无需外部程序、账号或联网。没有换汇、交叉盘补值或可成交价格承诺。

```sh
CGO_ENABLED=0 go run ./examples/fx
```

[合成示例](../examples/fx/main.go)按 100 日元买入 4 元、卖出 5 元的虚构报价，反向显示每 1 元人民币买入 20 日元、卖出 25 日元。原始金额和计量基准保持不变。另取示例中独立发布的每 100 日元 4.3000 元中间价。

## 选择报价

`Query.Key` 逐字段匹配源文件。方向必须与来源一致，只有输出设置 `Display` 可以反向。

| 字段 | 约定 |
| --- | --- |
| `Market`、`Channel`、`Zone` | 市场、报价行或渠道的公开标识和业务日的 IANA 时区。同名货币对分市场、渠道和报价类型分别查 |
| `Pair.Base`、`Pair.Counter` | 基准币、计价币。使用大写三字母代码，按当前依赖 `golang.org/x/text/currency` 核对，拒绝未知代码、XXX、XTS 和同币种。不据此认定某个历史日期流通、可兑换或当前可交易 |
| `Kind` | `CNYFixing` 只接受 CN 市场、Asia/Shanghai 且一侧为 CNY。`Spot` 为即期双边，`Transfer` 为银行现汇，`Cash` 为银行现钞，`Indicative` 为其他指示性买卖报价。各自独立，不自动替代 |
| `Date`、`ValueDate` | 市场报价业务日、价值日。价值日未知时省略，只匹配同样未披露的记录，不推算交割日期。`Quote.Effective` 另存来源明示的生效日 |
| `Quantity`、`Prices` | 以 `Quantity` 个基准币为单位，价格是对应的计价币金额。中间价只填 `Rate`。买卖价按报价方买入基准币的 `Bid`、卖出基准币的 `Ask` 输入。量价均用十进制字符串，保留小数尾零。单边缺失留空 |
| `Observed`、`Published`、`Revised` | 观测、首次公开和这次修订公开的时点。`Spot` 必须有带偏移的观测时刻，其他类型只在有依据时提供。同一业务键下不要混入有观测时间与无观测时间两种数据 |
| `Version`、`Reference` | 来源版本和可回查的原始依据。早期版本没有留存时，修订记录仍须提供首次公开时间与修订时间 |

用 `AsOf` 截断。显式时刻包含边界，只有公开日期时须到披露地次日才确认可见。在有效候选中优先取最新观测，再取同一观测的最新已公开版本，早间报价的晚到更正不能替换午后的新观测。没有观测时刻的日资料只按实际公开版本选取。公开时间冲突不按文件行序决定。

只有更正记录且更正尚未公布时，若还不能确定首发是否已公开，返回 `model.ErrTimeUncertain`。确认原版已公开但未留存时才返回 `fx.ErrHistory`。首发和更正都须按报价市场时区核对。已明确早于报价业务日或观测时刻的披露会被拒绝，不能用跨时区的日期窗口提前读取次日报价。

## 按用途注册

也可用根客户端注册 `Book.RegisterFixings`、`Book.RegisterQuotes`，分别对应 `FixingEndpoint()` 与 `QuoteEndpoint()`。选源方式为 `model.MethodFile`。同一输入文件可有多个市场和渠道，查询仍须指定原始业务键。内置渠道的准入状态见[来源说明](sources/access.md#s28)。

原有两个入口只声明本机使用。本人服务器已获准定时处理时，通过 `env := guanchao.Server | guanchao.Scheduled` 和 `client := guanchao.NewClient(guanchao.WithEnvironment(env))` 创建客户端。仅按获准范围调用 `book.RegisterFixingsFor(client, env)` 或 `book.RegisterQuotesFor(client, env)`。每个端点只登记有相应资料的市场，缺少该类资料时注册返回 `model.ErrNotCovered`。不同渠道或品种的权限有别时须分库，不能将中间价授权用于买卖报价。

`go run ./examples/fx -server` 对两类合成数据分别声明上述用途并查询一次，不开通账户，不访问行情服务或启动定时任务。

## 换算与精度

`Observation.Quote` 始终保存原记录。`Display` 为空时不做换算。需要换算时，给 `fx.Format` 指定目标 `Pair`、`Quantity`、`Scale` 及 `Rounding`，例如每单位取 `model.DecimalFromInt(1)`。假设原始基准数量为 Q，目标数量为 N，某一侧原始价格为 P。

| 目标 | 计算 |
| --- | --- |
| 同向 | N × P / Q |
| 反向中间价 | N × Q / P |
| 反向买入 | N × Q / 原卖出价 |
| 反向卖出 | N × Q / 原买入价 |

全程按有理数运算，仅在最后的 `Scale` 位小数作一次舍入。默认 `RoundExact` 要求无损，允许舍入时可显式选 `RoundHalfEven` 等模式，见[十进制约定](../model/decimal.go)。推导结果放在 `Converted`，标明 `OriginDerived`、是否反向及是否实际发生舍入。再次切换单位时使用原始报价，避免重复舍入。

- 价格非正、买入高于卖出、无效数量和未知币种在读入时分别匹配 `ErrPrice`、`ErrQuantity`、`model.ErrInvalidCurrency`。输入文件错误不发布残缺报价库。目标方向涉及第三币种返回 `ErrPair`。
- 指定日期和业务键无对应资料时报告 `ErrDate`，不到发布时间为 `ErrUnpublished`，已确认公开但原版缺失为 `ErrHistory`。日期精度不足为 `model.ErrTimeUncertain`。均不向前搜索其他日期。
- `ErrNoBid` 和 `ErrNoAsk` 指原始侧。只返回有来源的一侧，换向后缺失侧也互换。精度不足、计算溢出或舍入至零不返回错误的零价。这些部分成功保留原价和 `Failures`，用 `errors.Is(err, model.ErrPartial)` 判断。

## 公开事实与合成验证

独立 Go 工程在关闭 CGO、禁止公网出站、系统时区设为 Pacific/Auckland 时，对照以下单项资料。以 19 位小数除法结果复核 12 位小数的五个倒数值，检查四条记录在可知边界前后的差异及原始与换算结果的 JSON 往返。

- [中国人民银行 2025 年 6 月 3 日人民币汇率中间价公告，广东税务转载](https://guangdong.chinatax.gov.cn/gdsw/lvxx/2025-06/03/content_e3691e5f1f214d7593e6eff1d5eaf3a1.shtml)。分别取每 1 美元、每 100 日元对人民币，以及每 1 元人民币对韩元。以转载页时间核验该入口的可见性，未推断首发秒数。
- 来源为 [nbp.pl](https://nbp.pl/) 的[第 107/C/NBP/2025 号买卖价表](https://rss.nbp.pl/kursy/TabRss.aspx?n=2025%2Fc%2F25c107)。表头日期为 2025 年 6 月 3 日，6 月 4 日生效。2026 年 12 月 29 日 14:02 UTC 重新取得并核对上述表头。项目在仓外对美元与波兰兹罗提的买卖方向作倒数换算，按华沙当地日期区分表日和生效日，未把生效日当作价值日。仓库不附汇价、原表或标识图案。参见[来源使用说明第 2 条](https://static.nbp.pl/dokumenty/regulaminy/regulamin_nbppl.pdf#page=1)。
- [合成验证](../fx/query_test.go)另核相同货币对的中间价和即期报价隔离、单边缺失、跨时区、发布滞后与修订。以上不构成对在线接口、商业历史深度或原始价表再发布的验证。

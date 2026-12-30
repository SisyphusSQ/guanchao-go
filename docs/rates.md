# 查询人民币年化利率

使用有权处理的自有资料建立 `rate.NewBook(source, data)`，由 `Book.Lookup(ctx, q)` 按日期和期限查询。查询的是某个日期**实际发布的报价**，即使上一次报价仍然有效，也不会出现在没有新报价的日期。没有内置利率库、自动下载或推算定盘的功能。[中国货币网准入记录](sources/access.md#s28)不能由自定义输入替代。

```sh
CGO_ENABLED=0 go run ./examples/rates
```

[合成示例](../examples/rates/main.go)注册自有资料，以精确到秒的公开时刻查询 FDR 七天和十四天截面。前者 `1.2500%` 转为 `125.00` 个基点，后者未覆盖。把 `Dates` 改为多日闭区间、`Tenors` 只传一个期限即可查时序。

## 代码和制度

`rate.Describe(product, tenor, date)` 给出适用日的常规频率和已核实的上海当地时钟。时间为空时需查当期资料。该函数不能判断这个日期是否真的发布。实际可用期还要查调用者提供的每个 `Definition.Valid`。

| 产品 | 支持的 `Tenor` 和来源代码 | 频率与时间依据 |
| --- | --- | --- |
| `LPR` | `OneYear`、`FiveYearsPlus`，后者指五年期以上 | [2013-10-25 启动](https://www.jjckb.cn/2013-10/26/content_472847.htm)，按工作日报一年期。[2019-08-20 起](https://jrj.sh.gov.cn/YWTBZCCX166/20190816/0031-156302.html)新增五年期以上，改为每月 20 日，遇节假日顺延。常规公布时间从 09:30 调整到 [2022-01-20 的 09:15](https://yueyang.gov.cn/webapp/yueyang/email/viewPublic.jsp?cxm=&id=166982)，再到 [2024-07-22 的 09:00](https://jrj.wuhan.gov.cn/ynzx_57/xwzx/202407/t20240722_2431974.shtml) |
| `Shibor` | `Overnight`、`OneWeek`、`TwoWeeks`、`OneMonth`、`ThreeMonths`、`SixMonths`、`NineMonths`、`OneYear` | [2007-01-04 开始的八个公开期限](https://cj.sina.com.cn/article/detail/6314832590/429955)，按交易日。11:30 在 [2014-08-01](https://www.cfets-nex.com.cn/News/news/newsDetail/?UUID=K8GJ9SZQ8WYM6BXP) 改为 09:30，[2017-01-03](https://ifinance.ifeng.com/c/7ZxxJXBGaSK) 起 11:00。旧制中另报的参考期限不作为公开序列 |
| `FR` | `FR001`、`FR007`、`FR014` 分别对应隔夜、一周、两周 | 银行间回购定盘，按交易日。[2006-03-08 首发](https://finance.sina.com.cn/fund/jjdt/20060312/15432409890.shtml)只含[隔夜、七天](https://finance.sina.com.cn/bond/bondresearch/20060329/05432455785.shtml)。未据实核准 FR014 的统一首发日，须用该期限自己的有效区间和版本证明，不继承七天的历史 |
| `FDR` | `FDR001`、`FDR007`、`FDR014` 同样对应隔夜、一周、两周 | [2017-05-31 启用](https://m.nbd.com.cn/articles/2017-05-31/1112420.html)，按交易日。仅限银银间相应范围，不能与 FR 或成交加权利率互换 |

两类回购定盘的具体预定时间随资料传入，不把今天的时钟用于所有历史交易日。原始代码如为上述六个回购代码，会核对产品和期限。其他自有代码由资料持有人建立映射。

## 输入和输出

- `Data.Series` 每项包括一条 `Definition` 和零或多条 `Quote`。定义中 `Product`、`Tenor` 是业务键。`Code` 是来源原码，`Edition` 是口径版本，`Reference` 指向使用者可复查的定义。`Valid` 是该版资料可证明的适用日期闭区间，同一产品期限不得重叠。版本更换或停报后恢复时分段提供。
- `Basis` 仅记录年化口径。明确实际天数除以 360 或 365 时用 `Actual360` 或 `Actual365`。只知道已经年化则用 `AnnualOnly`。不得按期限或品种猜日数基础，不代算合同利息。
- `Quote.Date` 是报价适用日。`Published` 为初次公开，修订版另传 `Revised`。首发和更正分别按上海日期核实，任何一次披露若确定早于适用日，建库时拒绝。只有其他时区的日期时保留整个可能区间。同一适用日各版 `Version` 不重复，逐版附上 `Reference`。`Raw` 保留原始精度与尾零。`Unit` 只能是 `model.UnitPercent`、`UnitRatio`、`UnitBasisPoint`。`Fixing.Value.Convert(target, nil)` 精确换算，`1% = 0.01 = 100 bp`，不能传百分点变化替代水平值。
- `Data.Days` 可单独输入按产品核实过的日程。`Known` 记录日程何时公开，`Reference` 指向日程依据。`Due` 需要带偏移的 `Planned`，`Holiday` 与 `NoPublication` 分别表示节假日和已知无发布的营业日。不要从周末、股票休市或文件缺行自行推定。存在报价时以实际披露为准，冲突的不发布日程拒收。
- `Query.AsOf` 是绝对时刻。精确时间含该瞬间。资料只有发布日期时，同时给 `Day` 和 `Zone`，当天报 `model.ErrTimeUncertain`，该地次日才确定可见。只有修订版、可知时点处于初次公开与修订之间时报告原版缺失。结果按日期升序，同日按请求的期限顺序。
- 通过根客户端时按产品分别调用 `RegisterLPR`、`RegisterShibor`、`RegisterRepo`，配套端点为 `LPREndpoint`、`ShiborEndpoint`、`RepoEndpoint`，方式为 `model.MethodCustom`。回购查询必须显式指定 FR 或 FDR。来源标识不能使用内置名称。

### 个人服务器上的自备定盘

原有三个注册方法只声明本机用途。本人服务器已获准定时处理时，使用 `env := guanchao.Server | guanchao.Scheduled` 和 `client := guanchao.NewClient(guanchao.WithEnvironment(env))`，按各自许可选择 `book.RegisterLPRFor(client, env)`、`book.RegisterShiborFor(client, env)`、`book.RegisterRepoFor(client, env)`。授权不足的端点会在查询时拒绝分派。某产品没有定义时，注册返回 `model.ErrNotCovered`。

`go run ./examples/rates -server` 仅注册自编回购资料，执行一轮查询，不访问网络或启动定时任务。FR 与 FDR 共用回购端点，查找仍按品种、期限和日期分别进行。只提供 FDR007 不能填充 FR007 或 FDR014。若同一端点内各品种或期限的用途不同，应按许可分库。登记自备序列不会开通在线产品。

## 缺值和历史证据

每项失败由 `Failures[i].Object` 给出产品和期限，`Coverage.Dates` 定位到一天。部分成功时保留已知数值，全无可用值时为 `model.Failed`。用 `errors.Is` 检查具体原因，按 `errors.As` 取得 `*rate.Unavailable` 可读取有证据的日程。这些细分原因仅在本进程可见，公共错误序列化使用[统一分类](../model/error.go)。

| 原因 | 含义 |
| --- | --- |
| `ErrTenor` | 已识别的期限在该日尚不可用或资料未覆盖。非法产品与期限组合为请求错误 |
| `ErrNotYet` | 尚未到实际公开时间，或已知计划尚未到点 |
| `ErrHoliday`、`ErrNoPublication` | 有明确的假期或营业日无发布依据 |
| `ErrGap` | 到计划时刻仍缺值，或缺历史原版 |
| `ErrUnknownSchedule` | 无当日报价，且没有当时可知的日程证据 |

## 核对范围

在关闭 CGO 和公网出站的独立消费工程中，按公开单项事实核对 12 个值的原始精度、日期级边界和 24 次基点、比率换算。使用报道日期作为能确认的资料日期，不能据此还原官方最早公开的具体秒数。

- 核对上述首个一年期 LPR、[2019 年首次双期限](https://jrj.wuhan.gov.cn/ynzx_57/xwzx/202011/t20201119_1507486.shtml)、[2024 年 6 月](https://jrj.sh.gov.cn/ZXYW178/20240620/2759fa987d864af2acf11737e3637076.html)及 7 月的双期限。7 月 19 至 22 日的两期限截面仅 22 日有两条报价。19 日未提供日程，20、21 日按顺延安排标出假期，均不回填。
- [Shibor 三个期限](https://jrj.wuhan.gov.cn/ztzl_57/xyrd/yxy/202502/t20250205_2528515.shtml)按 2025-01-21 的适用日与 02-05 的资料日分开核对。[FR007](https://www.nbd.com.cn/articles/2023-06-07/2860644.html)、[FDR007](https://www.nbd.com.cn/articles/2023-06-08/2862697.html)为相邻两日的不同产品，未算同日利差。
- [合成回放](../rate/rate_test.go)另核同日相同期限分流、修订、准确到秒的边界、日程缺口和输入输出隔离。未核受限渠道的全量历史，未复制来源表格。

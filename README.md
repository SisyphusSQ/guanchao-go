# guanchao-go
观潮（Guanchao）· A pure Go SDK for financial data across markets, starting with China A-shares.

观潮是可直接引入 Go 工程的金融数据 SDK。可以用自有数据回放证券状态、公司行为和当时已知的财报，核对成交与持仓，或在同一时区查看不同经济体的发布日程。统一客户端可接入自己的数据源。导入包不会读取账号、创建持久文件或联网，无须 Python、Node、数据库或常驻服务。

**沪深 A 股历史日线、周线和月线支持免费免注册查询。** 确认有权用于个人非商业研究后，可从本机选择 [MoneyTree 日线](docs/moneytree.md)或 [TickFlow 日周月线](docs/tickflow.md)，也可断网读取自备的[沪市 SH1 日终文件](docs/sh1.md)。无需券商账户。SDK 不附带完整市场数据或凭据。先按[服务器条件](docs/sources/m2-server.md)核对具体产品，再查[能力矩阵](docs/capabilities/matrix.md)。

**当前主线是 M2 开发版。** 已精简模型、统计及专用检索接口。升级前先读[迁移清单](docs/migration.md)。[已发行的 v0.1.0](docs/release.md#安装正式版本)和[历史验收记录](docs/acceptance.md)保留原范围。按[实际覆盖与未通过项](docs/capabilities/m2-coverage.md)找证据，再查[产品、费用及准入](docs/capabilities/m2-admission.md)。来源注册、实测和已获授权三项分别判断。

## 快速开始

使用 Go 1.25.0 或更高版本。请选择与应用相符的入口，示例源码和依赖应来自同一版本。

| 目的 | 操作 |
| --- | --- |
| 试用开发版和真实数据 | [从空工程安装指定提交](docs/m2-verification.md)，在本人控制的服务器核对沪深北股票目录和单券资料。无需账号，须先确认本人研究用途及共享额度 |
| 了解如何接入 | [公开示例](docs/examples.md)按资料和使用条件列出入口。可先用断网示例核对单位、时间、缺项与局部失败 |
| 继续使用已发行版本 | 固定 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/releases/tag/v0.1.0)，使用[同版说明和示例](https://github.com/SisyphusSQ/guanchao-go/tree/v0.1.0/examples)。后续新增 API 需另选对应开发提交 |

在自己的 Go 模块中安装已发行版本

```sh
GOWORK=off CGO_ENABLED=0 go get github.com/SisyphusSQ/guanchao-go@v0.1.0
```

如果已检出开发版源码，可在仓库根目录运行以下命令。第一步准备模块依赖，已缓存后可离线执行其余命令。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
go mod download
export GOPROXY=off GONOPROXY=none
go run ./examples/customdaily
```

示例将两条有效记录与一条缺失收盘价的记录交给同一个查询。先看输出中的证券、日期、单位和来源，再看 `partial` 对应的缺失范围。最后三行分别演示完整空集、未注册的分钟查询和取消。详见[在独立工程接入自有日线](docs/custom-daily.md)。

### 查询一只股票或对照本地文件

[免注册示例](examples/publicdaily/main.go)默认不联网。先核对[使用条件、示例身份与复现说明](docs/reconciliation.md)。确认符合条件后，任选一条带 `-research` 的命令。后者需要你已合法取得的原始样本，两个命令都会从本机访问公开 API。上面的 `GOPROXY=off` 只限制 Go 模块下载。

```sh
go run ./examples/publicdaily
go run ./examples/publicdaily -research
go run ./examples/publicdaily -research -sh1 /path/to/20230601_Sample_SH1_Day.xlsx
```

示例核对 601398 在 2023-06-01 的未复权日线，输出核对状态和字段结论，不打印原始量价。没有官方定稿标记，结果保留为历史快照。独立使用在线或文件接口时可另选有依据的标的与区间。

[周月线示例](examples/publicbars/main.go)默认不联网。确认 [TickFlow 使用条件](docs/tickflow.md)后，用 `go run ./examples/publicbars -research` [核对春节月的 15 个交易日](docs/stock-bars.md#免注册核对一个月)。

[单股分钟快照](docs/ashareminute.md)限获权的个人非商业研究。核对后执行 `go run ./examples/publicminutes -research -symbol 600519.SH`，从本机读取一份固定版本的公开历史档案，复算 2024 年 1 月。省略 `-research` 时不访问数据源。

[分笔按来源字段返回](docs/stock-intraday.md#按源返回分笔)。用 `go run ./examples/tradedetails` 查看同秒重复行、实报零和缺失的区别。本人确认[教学用途](docs/sources/access.md#ddbsample)后，可用 `go run ./examples/publictrades -research -symbol 000001.SZ` 免注册读取 2013-01-04 的单股历史样本。

## 选择数据路径

| 本人服务器场景 | 开发版入口与限制 |
| --- | --- |
| 股份身份、名录与历史 | [股票目录](docs/stock-directory.md)、[历史身份](docs/stock-history.md)、[交易日历](docs/cn-calendar.md)、[指数目录](docs/index-directory.md)。跨期查询保留生效日和可知日期 |
| 行情及订阅 | [原报快照](docs/reported-quote.md)、[批次](docs/reported-batches.md)、[分钟数据](docs/stock-minutes.md)、[原生订阅](docs/subscription.md)。按权限区分延迟查询、历史档案与推送，不能以采集时刻替代数据时刻 |
| 研究资料 | [定期报告](docs/filings.md)、[财务报表](docs/financial-statements.md)、[基金净值](docs/reported-nav.md)、[资金披露](docs/flow-margin.md)、[宏观事件](docs/macro-calendar.md)。字段、单位、发布及修订时间按产品核对 |
| 晨报 | [美国发布日程与修订](docs/sources/bea.md)、[国债收益率](docs/sources/treasury.md)、[港美股](docs/sources/overseas.md)。分别核对当地交易日、数据所属日和上海截点 |
| 自备资料 | 根据[个人服务器的用途示例](docs/examples.md#在个人服务器使用自备资料)分别登记服务器、定时与离线用途。按市场和产品核实，避免把一个账户的权限套用到其他资料 |
| 是否可在后台运行 | 分别查[免注册](docs/sources/m2-free.md)、[账号与付费](docs/sources/m2-accounts.md)及[个人服务器](docs/sources/m2-server.md)条件。预检用 [`Discover` 与 `Check`](docs/client.md#查询与准入)，拒权或限流时按[维护手册](docs/maintenance.md)处理 |

### 文件、证券和行情

| 你手头的资料 | 从哪里开始 |
| --- | --- |
| CSV、XLS、XLSX 或 ZIP 成员 | [读取表格](docs/files.md)使用 `table.Read` 并核对行列位置。[跨市场示例](examples/markets/main.go)在同一个 CSV 中处理各场所的当地日期、时区、同码证券和不同币种。 |
| 证券名录和交易日记录 | [历史状态](docs/history.md)分别选择上市阶段、名称和警示的可知版本。 [证券目录](docs/directory.md)保留换码前后身份和候选项。[交易日历](docs/calendar.md)按公布时点检查开休市、相邻交易日及场次。 |
| 免注册日线和自备日终文件 | 选择[匿名在线](docs/moneytree.md)或[断网读档](docs/sh1.md)，也可[按交易日核对六个字段](docs/reconciliation.md)。 |
| 已有未复权价格 | [股票日线](docs/stock-daily.md)按证券和日期闭区间查询。用 [两份自有表](examples/daily/main.go) 核对来源单位、金额、重复与冲突。 |
| 分钟与周月行情 | [直读沪深北一分钟历史快照](docs/ashareminute.md)，分开报告 09:30、常规分钟和缺口。在本机逐段合成 5、15、30、60 分钟。也可[读取自备分钟 CSV](docs/minute-csv.md)。[周月线及跨源量额差异](docs/stock-bars.md)另列。 |
| 成交明细 | [按源查询](docs/stock-intraday.md#按源返回分笔)保留原始列、同秒记录和未知字段。需要源序列或同窗对账时另用[严格分笔](docs/stock-intraday.md#本地分笔-csv)。 |
| 分时快照、盘口和成交 | [报价截面](docs/stock-quotes.md)区分报价时间、采集时间和延迟。[盘口与成交](docs/stock-intraday.md)说明如何用自有档位和成交流水核对日线。 |
| 停复牌与上市公告 | 结合[停复牌资料](docs/halts.md)、[新股日历与股票池](docs/universe.md)区分整日停牌、临时停牌、休市和行情缺失。 |

### 公司、财报和资讯

| 你手头的资料 | 从哪里开始 |
| --- | --- |
| 分红、送转和发行资料 | 先按披露时间选方案，再按不同业务日查[公司行为](docs/actions.md)。已公布的计划不代表股票已上市或现金已到账。 |
| 登记、解禁与除权 | [股本和解禁](docs/shares.md)按实际有效日和可知时点查询。[价格复权](docs/adjustments.md)同时保留原价和基准日期。 |
| 财报、预告和快报 | 先核[公开版本](docs/filings.md)，再用[三表](docs/financial-statements.md)复算[单季和滚动十二个月](docs/periods.md)。[业绩时间线与指标](docs/earnings.md)并列展示公司披露和本地计算。 |
| 历史市值与估值 | 查[输入和公式](docs/valuation.md)，再按[回放对照表](docs/historical-replay.md)核实各时点可用的股本、原价和报告版本。 |
| 回购、持股与质押 | 沿[公司披露](docs/ownership.md)核对计划、实际变动和未解除余额。 |
| 股东披露与机构持仓 | 用[股东户数和持仓](docs/flow-holders.md)比较口径一致的相邻季末，区分未列示和已确认的净减少。 |
| 公司公告、问答与调研 | 从[公告和 F10 提示](docs/disclosure.md)查原版、补充、更正与撤回。[恒生公告](docs/sources/hscloud.md)的目录、正文和文件需分别确认权限。[问答和调研](docs/interaction.md)分别按提问和接待日期查当时已公开的版本。 |
| 新闻、快讯和节目 | 在[频道目录](docs/news.md)检查补发、更正和撤回。登录页或损坏的附件按[内容访问](docs/content.md)规则分别处理。 |
| 研报与盈利预测 | 用[研报目录](docs/research.md)筛选个股、行业和作者。[机构预测](docs/forecasts.md)按财年和可知时点回查原始版本，原报一致预期另查。 |

### 资金、指数和基金

| 你手头的资料 | 从哪里开始 |
| --- | --- |
| 龙虎榜、大宗交易与两融 | 按[上榜事件和席位](docs/flow-seats.md)核多原因记录。保留[同日同价的多笔成交](docs/flow-blocks.md)，按场所核对[融资融券](docs/flow-margin.md)的发生额和存量。 |
| 个股、ETF 和跨境资金 | [分档资金与互联互通](docs/flow-connect.md)按披露制度确认各项数据何时可查。[板块排行](docs/sector-rankings.md)按当时的成分和比较范围计算。 |
| 指数、行业和概念 | 用[自备目录、日线和估值](docs/index-series.md)区分编制方与价格类型。再按生效日期查[指数成分和权重](docs/index-members.md)或[分类归属](docs/sectors.md)。 |
| 基金目录与定期报告 | 按[产品和份额](docs/funds.md)定位基金，再查[历史持仓](docs/fund-holdings.md)。前十大与完整组合分开。[ETF 申赎清单](docs/pcf.md)另按文件版本和替代规则解析。 |
| 基金收益和 ETF 行情 | 用[净值与同类排行](docs/fund-nav.md)比较不同分红口径。[ETF 折溢价](docs/etf.md)分清收盘对正式净值和盘中对参考净值。 |

### 宏观、固收和衍生品

| 你手头的资料 | 从哪里开始 |
| --- | --- |
| 经济指标、社融和发布日程 | 按[宏观序列](docs/macro.md)的公布时点选版。核对[贷款和货币供应](docs/credit.md)的统计范围，按当地日期查看[经济日历](docs/macro-calendar.md)。 |
| 利率与外汇 | 按日期和期限查[人民币利率](docs/rates.md)，识别假期和缺报。[外汇报价](docs/fx.md)分开中间价和买卖价，注明每份报价对应的币种和数量。 |
| 债券与曲线 | 从[条款和兑付日历](docs/bonds.md)区分净价、全价与应计利息。对[国债与信用债曲线](docs/curves.md)检查观测日，再算利差。 |
| 可转债 | 查[转股价和条款事件](docs/convertibles.md)，用同日正股原价和债券全价[复算转股价值及溢价率](docs/conversion-value.md)。 |
| 合约、夜盘与期货日行情 | 用[合约目录和场次](docs/contracts.md)确认乘数、最小价位和跨午夜交易日。读[期货日表和会员榜](docs/futures.md)时分别核对收盘、结算及各榜的披露范围。 |
| 期货与贵金属 | 按合约月和实际交易场次读取[盘中快照](docs/futures.md#具体合约快照)。用[贵金属日表](docs/metals.md)区分现货、延期和重量单位。读取[台湾期交所日表](docs/sources/taifex.md)前确认条款，分开最后成交和每日结算。 |
| 期权行情与风险字段 | 在[期权链](docs/options.md)定位缺侧和缺档，分别读取快照与日表披露的 IV、Greeks 和原始单位。 |

### 离线计算和数据接入

| 你手头的资料 | 从哪里开始 |
| --- | --- |
| 价格指标和量比 | 计算[九项技术指标](docs/indicators.md)，核对预热窗口、缺失原因和同一交易进度下的累计成交量。 |
| 价格限制与异常波动 | [涨跌停和连板](docs/price-limits.md)按当时规则选择限价。只有逐笔与日线核对成功才报告开板次数。[异常波动](docs/moves.md)分列本地命中、来源归类和正式监控名单。 |
| 自有榜单和标签 | [回放市场热度](docs/heat.md)只对照同源、同范围、同口径的快照。概念与涨停原因保留原始署名。 |
| 自己的存储或适配器 | [客户端](docs/client.md)要求显式指定来源和方式。只注册实现的端点，按[公共契约](docs/provider-contract.md)核对错误、结构变化和分页中断。 |
| 获权在线接入 | 先查[来源准入](docs/sources/admission.md)及[各在线来源的使用条件](docs/sources/daily.md)。[传输与凭据](docs/transport.md)使用临时本机回环服务，另见[分页和恢复](docs/pagination.md)、[本地稳定性测试](docs/stability.md)、[显式切换和多源核对](docs/fallback.md)。 |

[示例索引与升级注意事项](docs/examples.md)列出独立模块的运行方法和各项边界。查字段含义、证据和错误处理见下方公共模型。

## 引用与安装

仓库只有一个 Go Module，路径区分大小写。根包 `guanchao` 提供调用入口，公开子包 `model` 定义调用方与数据源共用的类型。只依赖公共包即可使用。

从源码试用时，在仓库根目录运行 `GOWORK=off CGO_ENABLED=0 go run ./examples/consumer`。独立工程可按[快速开始](#快速开始)安装正式版本，也可以[锁定开发提交](docs/release.md#从独立工程读取一份开发提交)。

核对公开 API、独立解析指定提交和后续升级方法见[版本说明](docs/release.md)与[变更记录](CHANGELOG.md)。上游变动、资料更正和暂停单个来源见[维护手册](docs/maintenance.md)。

```go
package main

import (
    "fmt"
    "log"

    "github.com/SisyphusSQ/guanchao-go"
)

func main() {
    id, err := guanchao.NewInstrumentID("CN", "XSHE", "stock", "000001")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(id.Market, id.Venue, id.Asset, id.Code)
    // 输出 CN XSHE stock 000001
}
```

返回的 [`model.InstrumentID`](model/instrument.go) 由市场、交易场所、资产类别和本地代码组成，可直接作为 map 的键。请用字符串保留前导零。自行构造结构体时可调用 `id.Validate()`。字段缺失或首尾含空白时，可导入 `github.com/SisyphusSQ/guanchao-go/model` 并用 `errors.Is(err, model.ErrInvalidInstrumentID)` 判断。当前校验不核对证券名录，不根据裸码推断交易场所。详见[证券身份字典、扩展市场示例和错误说明](docs/instrument-id.md)。

## 如何使用公共模型

| 要回答的问题 | 接口与约定 |
| --- | --- |
| 同一个代码指哪只证券 | [证券身份](docs/instrument-id.md)保留代码原文。候选不唯一时，用 `model.ResolveCode` 判定歧义，向调用者展示可选择的市场、场所和资产。 |
| 这条修订在当时可见吗 | [时间与版本](docs/time.md)区分生效、公开、更正和采集。业务日期区间含首尾，绝对时刻区间含起点、不含终点。仅知道披露日期时，日内视图可能返回 `model.ErrTimeUncertain`。 |
| 金额和成交量如何换算 | [数值和单位](docs/values.md)保留十进制位数、币种与缺失原因。`model.Value.Convert` 分别返回原值和换算结果，缺手数或合约乘数时返回错误。 |
| 一批查询中只成功了一部分怎么办 | 先读取 [`model.Result`](docs/results.md) 的 `Completeness`，用 `errors.Is` 判断 `ErrPartial` 和具体分类。保留 `Records` 并根据 `Failures` 定位未取得的对象与范围。`Empty()` 只表示完整的空结果。 |

[独立消费示例](examples/consumer/main.go)用两个合成标的演示 JSON 往返，在一个标的拒权时保留另一个标的的零金额和缺失换手率。来源、原始单位、采集时刻、失败原因和区间均可检查。

## 数据来源和限制

按[能力矩阵](docs/capabilities/matrix.md)查具体市场、访问方式、公开接口、版本和证据。[来源审查](docs/sources/access.md)记录各产品的依据和适用范围。[准入清单](docs/sources/admission.md)按路径核对所需用途，调用方须自行确认文件和输入的使用条件。可以用 `admission.Builtin().Entries()` 离线查看，不会触发请求。

[用户直连](docs/sources/access.md#用户直连准入)由本人选源并确认用途。仅允许本机主动读取的产品不能放到服务器。后台定时使用要同时满足 `Server` 和 `Scheduled`。观潮不代理、不收存、不分发行情。公开可下载的资料按具体来源和方式审核，个人研究用途不涵盖批量采集、建库、商用或转发。

[免注册日线](docs/sources/daily.md)按来源和使用条件分别准入。长桥和通达信保留为可选扩展，真实账号及外部读档权限尚未核定。[深市日历文件](docs/szse.md)已用正式休市通知及独立月交易日数核对历史区间，网页 JSON 仍待核。

[指数日线与估值](docs/index-series.md)按各自发布范围核对。[五档与逐笔](docs/stock-intraday.md)的实样覆盖沪市盘口和科创板盘后固定价格交易。[按源分笔](docs/stock-intraday.md#dolphindb-教学样本核查)已逐格复核沪深各一份教材明细。源序号、粒度和方向含义未知，未证实全天覆盖或独立汇总。[ETF 清单](docs/pcf.md)支持自备文件和[单份公告直读](docs/pcf.md#直读单份公开公告)。沪市校验当前文件，深市按指定日取件。另可按[易方达 159901 历史原件](docs/pcf.md#易方达深证-100-历史档案)核对同一篮子的禁止和允许替代。去重后共核 11 份、1,398 行。

代码的 Apache-2.0 许可不授予第三方数据访问或再分发权限。准备分发前还须核对[公开材料与依赖审查](docs/public-materials.md)的具体提交和待查项。

## 开发验证

`go.mod` 声明最低 Go 1.25.0，受[分钟读取依赖](docs/file-dependencies.md#分钟档案)约束。当前组合已在 Darwin/arm64 使用 Go 1.25.0 和 1.27.5 验证纯 Go 构建与独立消费。[持续集成](docs/ci.md)在 Linux/amd64 和 Linux/arm64 原生执行离线回归，另有独立主线消费。平台运行记录与[真实产品访问](docs/m2-verification.md#实际观察)分别核对。依赖旧版 SDK 的工程请先核对[工具链升级说明](docs/release.md#兼容性升级和回退)。

在源码根目录执行以下命令。先准备依赖，之后禁用模块下载、工作区自动发现和工具链自动切换。

```sh
export GOWORK=off CGO_ENABLED=0 GOTOOLCHAIN=local
go version
./scripts/verify-local.sh prepare
export GOPROXY=off GONOPROXY=none
go build -mod=readonly ./...
go test -mod=readonly -v ./...
go vet ./...
```

其中 [`TestExternalConsumer`](consumer_test.go) 也可单独用 `go test -count=1 -v -run '^TestExternalConsumer$' .` 执行。它在临时目录创建 `example.org/consumer` 模块，复制示例和依赖校验文件 `go.sum`，使用 `go mod edit` 将测试占位版本 `v0.0.0` 替换为待测源码。替换只写入临时模块。测试记录工具链、模块解析结果（本机替换位置显示为 `[local]`）和示例输出，在空目录运行二进制并检查未留下文件。临时工程随测试清理。

本机验证脚本、跨平台构建范围、并发检查及故障定位见[本地构建与验证](docs/local-verification.md)。[稳定性与性能基线](docs/stability.md)记录取消后的资源回收、故障复现和多种规模的内存测量。

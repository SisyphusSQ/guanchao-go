# 沪深北股票目录与单券详情

`security.StockListEndpoint()` 查询所选来源当前提供的沪深北股票记录。按交易场所、资产类别和本地代码区分身份，保留带后缀的来源原码。目录可能同时包含已上市和退市证券。结果只覆盖该来源的股票口径，不能代表交易所所有证券品种、完整历史股票池或盘中可交易名单。基金、债券和指数另查各自的能力。

## 从独立工程运行

从已引用本开发版本的独立 Go 工程运行[公开示例](../examples/stockdirectory/main.go)，或在仓库根目录执行以下命令。仅限本人已核实有权使用的非商业研究。默认不访问网络，指定来源并确认用途后才发送请求。两条命令相互独立，按需选择。

```sh
go run ./examples/stockdirectory -source moneytree -personal-research
go run ./examples/stockdirectory -source tickflow -personal-research -id CN:XSHE:stock:000001
```

当前主线示例打印[安全传输摘要](transport.md#排障时只用安全摘要)、各场所数量、覆盖状态和单券核对结果。遇传输故障，先查 `stage`、`status`、`attempts` 和 `retry_after`。未取得响应时不能把零计数当作完整空目录。指定 `-scheduled` 可按本人控制的服务器定时任务核对准入。SDK 不调度任务。使用[能力预检](client.md)和 `admission.PersonalResearch`，支持 `Local`、`Server`、`Scheduled`，不支持 `Offline` 或自动换源。复核[各产品使用范围](sources/m2-server.md)和共享出口已有消耗，不要公开原始目录、下载链接、请求参数或响应。

```go
cfg := security.StockListConfig{Transport: transport}
client, err := moneytree.NewDirectoryClient(cfg,
    guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled))
if err != nil {
    return err
}
sel := guanchao.Selection{
    Source: moneytree.Source, Method: model.MethodOnline, Use: admission.PersonalResearch,
}
list, listErr := guanchao.Query(ctx, client, security.StockListEndpoint(), sel, security.StockListRequest{})
if listErr != nil && !(len(list.Failures) == 1 && errors.Is(listErr, security.ErrUnverifiedStockCount)) {
    return listErr
}
item, err := security.FindStock(list, id)
if err != nil {
    return err
}
// 单券查找成功不改变 list.Completeness，整份目录的缺口仍需分别处理。
use(item.Value, item.Meta, list.Completeness)
```

`transport` 由应用注入，必须遵守[匿名单跳传输要求](transport.md)。两家均禁止自动重试。`security.StockListConfig.Policy` 可设置更严格的超时和间隔。完整列表和后续单券查询的总截止时间由调用方上下文限制。使用后由调用方关闭连接。

<a id="moneytree"></a>
## MoneyTree

[股票基础列表](https://money-tree.eyunzhu.com/api)使用 `/stocks/stocks_list.csv`。一次签发和一次文件下载完成一次查询。签发、主站直链和签发缓存命中共享出口额度，每分钟 5 次、每小时 50 次、每天 200 次。目录和日线客户端分别计数，同一出口须合并核算。目录客户端串行获取短链与文件，拒绝重定向和过期链接。`security.FindStock` 在同一份清单内查详情，不产生额外请求。

- 逐行核对六位代码、交易所简称、交易所代码和原码。按表头读取名称、全称、板块、地区、行业、币种、上市与退市日以及观察日。附加资料留空时不补值。
- 上市状态 L、D、G、P 分别映射为 `Listed`、`Delisted`、`BeforeListing`、`ListingSuspended`。已报告未来摘牌日的上市证券仍保留原状态。暂停上市不能当作临时停牌。
- 文件未声明三场所应有总数。HTTP 读完、表格结构正确和三个场所均有记录，也无法发现所有按整行截尾的文件。默认返回可用记录、`Partial` 和 `ErrUnverifiedStockCount`。可用 `errors.Is` 判断，检查其他失败项后继续查单券。
- 若有与本版本及收录范围一致的独立统计，可在 `StockListRequest.Expected` 填入以 `VenueXSHG`、`VenueXSHE`、`VenueBJSE` 为键的三个正整数，核对各场所全部身份数。不能用同一份响应计算预期，也不能代入另一来源的条数。校验通过仅表示符合这组预期。

<a id="tickflow"></a>
## TickFlow

[免注册研究模式](https://docs.tickflow.org/zh-Hans/quickstart)使用独立匿名主机，共享 IP 每分钟 60 次。客户端串行发送，间隔至少一秒。账户套餐和匿名入口不可混用。

- [按交易所查询](https://docs.tickflow.org/zh-hans/api-reference/交易所/获取交易所的标的列表)固定选择 `type=stock`，沪、深、北各一页。`Query` 顺序读取三次，`QueryPage` 只返回本页，须继续处理非空 `Next`。核对每个场所自己的 `count`、交易所和身份，不能将某一页条数当作三场所总数。某页失败即停止，保留先前成功的记录。三页不承诺同一原子时点，后续页采集时间在记录元数据中。
- [单券接口](https://docs.tickflow.org/zh-hans/api-reference/标的/查询标的元数据)使用 `security.StockDetailEndpoint()` 和完整 `model.InstrumentID` 查询，一次一个标的。只接受与请求相同的唯一股票。空数组表示本次未覆盖，不能推断股票不存在。
- 名录含部分历史股票。未提供币种、上市状态和观察日，这些字段留空。扩展资料未报上市日时也留空。清单通过不代表所有股票已上市或均为人民币股票。不会从另一来源拼接缺失字段。

<a id="stock-pools"></a>
### TickFlow 股票标的池

`tickflow.NewStockPoolClient(security.StockListConfig{Transport: transport})` 使用上述[免费研究模式](https://docs.tickflow.org/zh-Hans/quickstart)。按[数据使用授权](https://docs.tickflow.org/zh-Hans/faq)，本人可本地研究和备份，不向第三方提供原始数据服务。仅在已确认个人研究用途和实际环境权限后使用。该客户端按秒串行，跨客户端和程序的每 IP 每分钟 60 次总额由调用方协调。不会自动改用账户端点或重试。

[示例](../examples/stockpools/main.go)默认仅作预检。每次加 `-personal-research` 只请求一次。本人服务器定时环境另加 `-server`。

```sh
go run ./examples/stockpools -personal-research
go run ./examples/stockpools -personal-research -pools CN_Equity_A,CN_Equity_A_Expired -id CN:XSHE:stock:002711
```

- `StockPoolsEndpoint()` 用 `struct{}{}` 请求[标的池目录](https://docs.tickflow.org/zh-hans/api-reference/标的池/获取标的池列表)。只保留中国股票的沪深北 A 股池、沪深退市 A 股池和[申万行业池](industry.md#tickflow)。`StockPool.ID` 是完整来源编号，`SymbolCount` 是各池原报数，`Members` 为 nil。目录没有独立预期总数，读取成功不证明全市场覆盖。
- `StockPoolMembersEndpoint()` 接受非空且不重复的 `[]string`，一次[批量读取详情](https://docs.tickflow.org/zh-hans/api-reference/标的池/批量获取标的池详情)。结果按请求 ID 对齐，未先查目录。成员保留六位代码和前导零，原码后缀 `.SH`、`.SZ`、`.BJ` 分别对应 `XSHG`、`XSHE`、`BJSE`。只有明确报零且返回空数组才表示该池为空。
- 先检查错误及 `Failures`。漏池或缺成员列报未覆盖，行数少于声明匹配 `guanchao.ErrTruncated`，多于声明或回显 ID 不符报协议错误。重复目录 ID 或同池重复成员均匹配 `guanchao.ErrKeyConflict`，冲突项不参与反查。可读的其他池或成员仍保留。只在成员查询完整时用 `slices.Contains(pool.Members, id)` 判断完整证券身份是否在这次列表内。

2026-12-31 上海 11:06 至 11:08 的匿名协议核对中，目录共 1,015 池，含上述两池和 1,005 个申万池。一次批量响应中，`CN_Equity_A` 有沪 2,319、深 2,907、北 360 个成员，`CN_Equity_A_Expired` 有沪 152、深 196 个。各池内唯一数与声明相同，两池未见重叠。这组观测只说明当时的供应商分组，不能代替[历史上市阶段和证券身份](stock-history.md)或证明 SDK 线上验收。

同日上海 11:23，[无替换独立消费者](https://github.com/SisyphusSQ/guanchao-go/tree/dfd5c422ea107e9d2acf6647f2a8064a515311cf)使用 Go 1.27.5、Darwin/arm64、关闭 CGO。本次目录 1,015 个 ID，属于上述范围的有 1,007 个。取两个 A 股池和[四个行业池](industry.md#tickflow)后，逐券核对同次响应的代码与场所，六池均与目录报数、明细报数和实际成员相符。当前 A 股 5,586 个，退市股 348 个，交集为空。`688066.SH` 属于前者，`002711.SZ` 和 `688086.SH` 属于后者。

两池合计沪 2,471、深 3,103、北 360，与下文零时取得的三地目录数量一致。另取同窗目录以逐券核对时，上海首笔请求未收到 HTTP 响应，本组停止，未发深圳和北京请求。数量相符不能证明成员完全相同。盘中是否停牌还要查[交易状态](stock-suspensions.md)。

## 身份、时点与错误

`StockProfile.ID` 使用 `CN`、交易场所、`stock` 和六位本地代码，保留前导零。`Symbol` 是来源原码，`Version` 是字段口径。`ObservedOn` 仅指来源逐行观察日，`Zone` 为沪深北业务日期适用的 `Asia/Shanghai`。采集时刻见 `Meta.Collected`，不能当作上市日、披露时间或历史已知时间。涉及跨期身份和历史别名时需要[有效期及发布证据](directory.md)。

| 观察结果 | 处理 |
| --- | --- |
| 目录中找到唯一完整身份 | 可取单券记录及其元数据，保留目录整体的覆盖状态 |
| 同一身份重复或字段冲突 | 同一来源响应内排除冲突身份，保留其他有效记录。用 `ErrKeyConflict` 和失败范围定位 |
| 数量不足、缺场所或有未读范围 | 检查 `ErrTruncated`、`ErrPageLimit`、`ErrPartial` 及失败原因，不把已取记录作为全量 |
| 请求被拒、限流或取消 | 分别检查 `ErrUnauthorized`、`ErrRateLimited` 或 `ErrQuota`、`ErrCanceled`，停止继续发送 |
| 正文损坏、身份不符或结构变化 | 查看 `ErrParse`、`ErrData`、`ErrProtocol` 和失败对象，禁止按相似代码猜测身份 |

## 开发期核对

2026-12-30 上海时间 22:40，Darwin arm64，独立 Go 1.25.0 工程，CGO 关闭，使用本地源码替换。本人研究匿名调用，无凭据、无重试。表内是这次调查的统计，不能作为未来查询的预期。

| 来源 | 上海 | 深圳 | 北京 | 覆盖结论 |
| --- | ---: | ---: | ---: | --- |
| MoneyTree | 2,455 | 3,084 | 364 | 共 5,903 条。观察日为 2026-12-30 的 5,585 条，2026-05-24 的 318 条，独立总数未核 |
| TickFlow | 2,471 | 3,103 | 360 | 共 5,934 条，三个场所各自声明的数量均相符。3 条未报上市日 |

完整身份交集 5,899 条，名称文本差异 361 条、上市日期差异 2 条。仅 MoneyTree 收录的 4 条为北市退市记录，仅 TickFlow 收录的沪市 16 条、深市 19 条。上述差异原因未核，不强行对齐。对照 `600000.XSHG`、`000001.XSHE`、`920000.BJSE`，TickFlow 单券与其目录一致，三个名称和上市日与 MoneyTree 一致。`832317.BJSE` 在 MoneyTree 为退市，TickFlow 单券返回空数组。

受控回归见 [MoneyTree](../moneytree/stock_list_test.go) 和 [TickFlow](../tickflow/stock_list_test.go)。上述本机结果保留原始适用范围。

[后续独立工程](https://github.com/SisyphusSQ/guanchao-go/commit/67b53ed33996488b77c8b3e036583c9c8dbd97f6)使用 Go 1.25.0、Darwin/arm64，关闭 CGO 和工作区，无本地替换，按 `Server | Scheduled` 非交互运行。上海 2026-12-30 23:51 和次日 00:00 两轮均取得上述两组数量，三地各一只详情核对一致，退市证券单券的真实未覆盖单列。跨自然日不证明两个业务日快照，来源差异未核清。[另一版本的复现与传输中断](m2-verification.md#实际观察)单独列出。

## 发行主体和证券

公司名称、主营披露和更新日属于[发行主体资料](company.md)，不能从证券简称或行业标签推导。多证券主体按独立的稳定键逐一核对。

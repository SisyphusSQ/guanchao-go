# 查询当前场所标识和历史指数身份

<a id="tickflow"></a>
## TickFlow 当前场所标识

[快速开始](https://docs.tickflow.org/zh-Hans/quickstart)和[常见问题](https://docs.tickflow.org/zh-Hans/faq)提供免注册的标的查询。2026-12-30（上海）按[匿名产品用途](sources/m2-free.md#market)核对。限本人非商业研究，允许本人设备或本人控制的服务器直连，限个人本地留存，不转售、不向第三方提供原始名录。云端长期存储另核。所有进程与客户端共享每个出口 IP 每分钟 60 次的额度。

`tickflow.NewIndexClient(tickflow.IndexConfig{Transport: tr})` 接收可信、无凭据、单跳的 HTTP 传输，固定访问 `free-api.tickflow.org`，单并发且每次至少间隔一秒，不重试。调用时明确选择 `tickflow.Source`、`model.MethodOnline`、`admission.PersonalResearch`。客户端支持 Local、Server、Scheduled，部署环境仍须自查用途和共享额度。

| 端点 | 请求 | 来源路径 |
| --- | --- | --- |
| `index.ListEndpoint()` | 单一场所 `XSHG`、`XSHE` 或 `BJSE` | `/v1/exchanges/{exchange}/instruments?type=index` |
| `index.DetailEndpoint()` | 完整行情标识，例如 `CN:XSHG:index:000300` | `/v1/instruments?symbols=000300.SH` |

`index.Profile` 保留原始代码、场所、指数类别、名称、时区和协议版本。返回记录的时间精度为未知，实际取得时刻见 `Meta.Collected`。若来源提供 `ext.listing_date`，保留为 `ReportedListingDate`。该字段不能充当基日、发布时间、可得历史起点或指数方法版。来源不提供编制方、发布方、计价币种和历史别名时，不从场所或名称补齐这些信息。

[示例](../examples/indexdirectory/main.go)默认只输出用法。确认用途、额度和运行环境后，用 `go run ./examples/indexdirectory -personal-research -id CN:XSHG:index:000300` 核对一个场所和单条详情，最多两次请求。未查到只代表来源未覆盖，不能推定指数不存在。

- `count` 只与当次场所返回的原始行数比较，不能证明跨市场无遗漏、三地同时更新或覆盖整个市场。单场所行数不足、返回空目录会带 `guanchao.ErrTruncated`。单条详情空集为 `model.NotCovered`。
- 按完整指数标识去重。冲突行不选第一条或最后一条。缺名报告 `name` 及可定位的标识，场所、返回类型或请求标识矛盾按协议错误处理。可用行与缺口同时返回时，读取 `Records`、`Failures` 和错误。遇拒权、限流立即停止。
- `000001.SH` 是上证指数，`000001.SZ` 在该接口给出股票。后者按指数详情请求时即使 HTTP 成功也会收到 `model.ErrProtocol`，不返回股票资料。

核实连续有效期后，可用[匿名指数日线](index-history.md)读取历史点位及原报量额。

## 按历史资料反查发布方

[自有指数文件](index-series.md)按来源独立读取。只有另行核实标识和方法版本后，才将当前行情标识作为 `index.Query.Alias` 在相应资料中查询。条件均精确匹配，不能用名称相同证明方法相同。

```go
id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetIndex, Code: "399300"}
info, err := directory.Resolve(ctx, index.Query{
    Market: model.MarketCN, Alias: &id, Publisher: publisher,
    Day: day, AsOf: cutoff,
})
```

- `Info.Publisher` 是该版列明的发布机构，`Key.Compiler` 是编制方，`Key.Currency` 是指数计价币种，`BaseDate` 是基日。`History` 只描述本版资料声明可得的日期闭区间，可以早于正式发布。它不证明调用者取得了区间内所有记录。未核实的可选字段留空。
- `Info.Aliases` 保存整个 `Effective` 区间均有效的场所代码。只在部分日期有效或另有披露依据的名称和场所标识写入 `AliasPeriods`，每项填 `Name`、`ID` 中至少一个、业务日期闭区间 `Effective` 及独立 `Evidence`。有效区间须在主记录范围内。查询只返回当天有效并且截止点已公布的别名。日级披露的当日无法确认先后，已知资料和 `model.ErrTimeUncertain` 可同时出现。
- 用 `Query.Name` 可查原名及有效别名，`Query.Publisher` 单独指定发布方。`Resolve` 要求有代码、名称或场所别名且只命中一项。不同身份同名或同码时可用 `Lookup` 检查全部候选。同一文件内同一完整身份却声明互相冲突的发布方，读入时报告 `model.ErrVersionConflict`。文件缺原名则报告 `index.ErrMissingField`，二者均属于不一致的文件，保留 `index.ErrInvalidSeries`。
- 旧文件继续使用原字段。`index.Info` 与 `index.Query` 的 Go 构造请用字段名，原按位置写入的代码需要调整。股票与指数共用同一匿名目录协议检查，缺名失败位置从笼统的 `profile` 细分为 `name`。

## 抽核和限制

2026-12-30（上海）本地非交互抽核。TickFlow 三个请求分别取得沪市 223、深市 375、北市 1 条场所标识。按场所计数，不能称为 599 个不同指数。4 项详情与当次名录一致。另以人工逐项核实的资料验证发行时的身份，仅为本次整理时可知的事实。未下载点位原件，未转存整张名录。

| 样本 | 核对范围 |
| --- | --- |
| 沪深 300 | [2005 年初版方法](https://www.sse.com.cn/market/sseindex/diclosure/c/c_20150911_3984891.shtml)及[联合发布说明](https://big5.sse.com.cn/site/cht/www.sse.com.cn/market/sseindex/diclosure/c/c_20150911_3984893.shtml)核对 4 月 8 日首发时的沪市 000300、深市 399300，基日 2004-12-31。[中证资料](https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/indices/detail/files/zh_CN/000300factsheet.pdf#page=1)另核人民币计价。初版不能直接作为现行方法 |
| 深证成指 | [编制方案](https://www.cnindex.com.cn/docs/gz_399001.pdf#page=1)核对 399001 和基日 1994-07-20。匿名接口缺 `listing_date`，不能按基日回填 |
| 北证 50 | [初版方案公告](https://www.bse.cn/important_news/200012832.html)与[历史点位通知](https://www.bse.cn/important_news/200013826.html)核对 899050。2022-11-21 正式发布，通知所列历史文件范围为 2022-04-29 至 11-18。[中证资料](https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/indices/detail/files/zh_CN/899050factsheet.pdf#page=1)另核人民币计价 |

[中证](sources/access.md#s20)、[国证](sources/access.md#s21)与[北交所](sources/access.md#s22)的公开材料仅用于抽核。发布机构历次变更、完整历史别名和指数商批量资料仍需逐产品核权。未报告的基日、币种、名称版本与方法版本只能通过独立资料核实。

## 场所与名称的跨期验证

[独立消费提交](https://github.com/SisyphusSQ/guanchao-go/commit/816085761b598946f135a5c6cb45249c7097af24)，本人服务器 Darwin/arm64，关闭 CGO 与工作区，无本地替换。

- 2026-12-30 23:55、12-31 00:00 上海时间，Go 1.25.0，`Server | Scheduled`。两轮分别请求三所目录与五项详情。每轮 223、375、1 条，沪深 300 双标识、北证 50 和上证指数详情与目录一致。把深市同码股票 `000001` 当成指数时均得到协议错误且无可用行。目录业务时点未知，跨自然日仅证明两次取数。
- 12-31 03:30，Go 1.27.5，独立读取本人按公告整理的历史资料。按[原代码规则](https://www.szse.cn/disclosure/notice/general/t20100407_500406.html)、[调整公告](https://www.szse.cn/disclosure/notice/general/t20210205_584701.html)、[实施日期](https://www.szse.cn/disclosure/notice/general/t20210331_585343.html)和[编制方案](https://www.cnindex.com.cn/docs/gz_399005.pdf)，`399005` 于 2021-04-06 从中小板指更名为中小100。以 4 月 2、5、6、7 日核对全称、简称、有效期及发布方。日期只用于选择名称，不能据此判断开市。人为注入发布方冲突和缺名分别报版本冲突和缺字段。
- 这些历史资料以本次整理可知的版本为准。不得将当前目录与后来整理的资料当作历史当日已取得的文件。

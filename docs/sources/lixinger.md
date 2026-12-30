# 理杏仁开放平台

## <a id="lixinger"></a>个人账户直连

2026-12-31 核对[开放平台接口目录](https://www.lixinger.com/api/open-api/url-doc)、[用户协议](https://www.lixinger.com/marketing/user-agreement)第 4.1、4.6 条和[免责声明](https://www.lixinger.com/marketing/disclaimer)。仅限本人已获相应 API、所选环境和用途权限的非商业个人研究。不在他人界面、共享库、日志或分发物中传播数据。网页权限不能代替开放平台产品。只有持有人另行核实个人服务器、定时调用、显示及留存范围后才可在相应条件下使用。没有核准长期存储或二次分发。

`lixinger.NewClient` 只接受明确的产品和调用者已核实的 `Config.Windows` 请求窗口。传入本人令牌源与受信的单跳传输。同一实例单并发、所有产品共享滑动窗口，禁止在抓包、网关或诊断中记录正文。只有列明接口的 HTTPS POST 才注入 JSON 顶层 `token`，不接受其他路径、重定向或匿名探测。使用 `admission.PersonalResearch`。默认 Local，可选 Server 和 Scheduled。[公募基金资料](../fund-reference.md#lixinger)单独选择产品。公司产品使用者须核实股票代码及有效期间，沪深限支持的 A 股候选号段，北证只收 920 代码，区间起日限 2025-10-09 起。场所声明表示支持协议路由，并不证明相应历史都有数据。

当前没有获权账户。费率、单账户调用频率、流量上限、可用日期与留存规则待逐产品核实。调用前在个人账户确认额度，跨客户端、进程、其他应用和流量消耗由持有人统筹。没有预置套餐，不试用或自动提额。不明时停用。

| 选择与能力 | 官方接口及范围 | 严格边界 |
| --- | --- | --- |
| `EquityChanges` · `equity.capital_changes` | [股本变动](https://www.lixinger.com/api/open-api/html-doc/cn/company/equity-change)，单只、北京时间起止日（跨度至多十年）、正数条数 | 原报的总股本、流通 A、限售 A、流通 H 分列。按股读取整股，变动比例不推断倍率。公告日、生效日与变动原因分别保留。没有完整股类余额、版本及高管锁定口径前不进入历史账 |
| `UnlockOutlooks` · `equity.unlock_outlook` | [限售解禁](https://www.lixinger.com/api/open-api/html-doc/cn/company/hot/elr)，当前单股截面 | 最近一期预计解除限售日及股数与未来一年合计分开。没有最近一期时日期可缺，不能解释为当天。比例及预计市值只保留数值，基准日期、倍率、价格和币种未核。没有实际执行或未来可交易量的保证 |

`Collected` 是请求方收到响应的时刻。日期按上海日历，不把零点解释成发布时刻。股本按请求标识归属，`Echoed` 标记有无代码回显。预计解禁必须核对回显。已知空数值与缺列可借 `Absent` 区分，显式零独立保留。HTTP 401、403、429 分别报告认证、权限与限流，不重试。业务响应须为 `code=1` 及非空指针数组，未核实的业务错误统一停在 `ErrProtocol`，不透传私有报文。公司产品的空数组报未覆盖。股本达到指定行数时保留结果和 `ErrTruncated`，由持有人在预算允许时缩小区间。坏行单列，保留其他有效记录。完整只表示本次所查原报通过读取。

[运行示例](../../examples/sharecapital/main.go)默认不发请求。已获权后仅在本机配置 `LIXINGER_TOKEN`，给 `go run ./examples/sharecapital` 加 `-online -server` 可核对变动，另一次选择 `-outlook` 只取预计截面。每次示例最多发一条，请求预算是示例自身的限制。后续须独立核对三地原报单位、公司公告、解禁前后结构、空集、拒权和计量，不把[公开披露回放](../shares.md)或受控响应充作账户实测。

## 股东人数与两类持仓

[股东人数](https://www.lixinger.com/api/open-api/html-doc/cn/company/shareholders-num)、[前十大股东](https://www.lixinger.com/api/open-api/html-doc/cn/company/majority-shareholders)、[前十大流通股东](https://www.lixinger.com/api/open-api/html-doc/cn/company/nolimit-shareholders)各自需要明确权益，按单股日期区间读取。[字段和分母说明](../flow-holders.md#个人账户的股东原报)区分人数与户数、总股本与流通 A 股，公告日缺失时不能重放。实际排序、限额与三地覆盖仍待持权核对。

### 持股变动与质押

[大股东增减持](https://www.lixinger.com/api/open-api/html-doc/cn/company/major-shareholders-shares-change)、[高管增减持](https://www.lixinger.com/api/open-api/html-doc/cn/company/senior-executive-shares-change)和[股权质押](https://www.lixinger.com/api/open-api/html-doc/cn/company/pledge)对应 `MajorChanges`、`ExecutiveChanges`、`SharePledges`，须分别核实产品及账户许可。按上海数据日发单股闭区间请求，达到 `Limit` 提示可能截断。高管变动原因在表中为数字，示例为字符串，两者均保留为文本。未获账户实测。见[原报与公告的差别](../ownership.md#reported)。
### <a id="allotments"></a>配股

[配股产品](https://www.lixinger.com/api/open-api/html-doc/cn/company/allotment)单独获权后，`Allotments` 对应 `AllotmentEndpoint`。沿用单股查询、账户窗口和历史代码范围。按上海公告日选闭区间，`ExDate` 可在区间外。不能用同日零点查询证明当时已披露。`Echoed` 标记是否返回同一股票代码，未回显时按请求归属。响应无记录按未覆盖处理，达到上限有截断提示。

`Ratio`、`Price`、`Issued` 分别按原报保留配股比例、配股价和实际配股数量，`Currency` 保留原币种。空项不补零。字段表未明确比例基数和数量倍率，不从大小猜每股或每十股。除权日不能替代登记或缴款，拿到实施公告和结果确认后再映射[公司事件](../actions.md)。没有方案版本或明确变更关系时，不合并同日记录。向特定对象增发需另有发行及上市资料。

`go run ./examples/sharecapital -allotment` 离线显示请求。持有人核准账户和运行环境后可按前述说明加 `-online -server`，核对 601108 的 2022-04-12 除权日。示例只输出条数和日期匹配数。当前未持有对应产品，没有线上覆盖或计量单位验证。

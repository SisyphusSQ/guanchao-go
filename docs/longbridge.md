# Longbridge 沪深股票历史日线

**可选扩展，长桥实查及配对读档待核。** 使用[免注册主路径](reconciliation.md)无需长桥账户。 [longbridge](../longbridge) 独立实现 REST 请求、OAuth 访问令牌注入、按日期分段和未复权日线映射。只通过 [Client](client.md) 分派到内置 `longbridge / stock.daily / online`。当前[准入清单](sources/admission.md)在取页前返回 `admission.ErrPending` 和 `model.ErrUnsupported`，不读取令牌、不发送请求、不切换来源。不能用自定义注册、改写地址或转发请求绕过。

## 当前可运行的验证

在已准备好 Go 工具链和模块缓存的项目根目录执行以下命令。

```sh
GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go run ./examples/longbridge
GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go test -v ./longbridge
```

[示例](../examples/longbridge/main.go)只运行 `guanchao.Check`，不读取凭据。测试分开核验公开路线的零调用拒绝，以及[离线契约](../longbridge/contract_test.go)中的实际适配代码。仅在 `_test.go` 中，测试把传输固定到内存 `providertest.Recorder`，用合成标识接受[公共契约套件](provider-contract.md)分派，核对正式取页逻辑输出的出处，再将其替换为测试出处。不修改准入，也不允许传入网络传输。合成规格和返回值不能用作实际单位、价格、账户或市场覆盖的证据。

## 接入前提

- 用户本人按[开通指引](https://open.longbridge.com/zh-CN/docs)核清账户所属地区与 OpenAPI 资格。确认具体沪深证券的历史行情权限、用途以及在本人设备核对数据的许可。App 或网页可见不能证明 OpenAPI 有权。基础接口费用与行情权益分开，见[定价](https://open.longbridge.com/zh-CN/pricing)和[选型记录](sources/daily.md)。
- [官方 HTTP API 指南](https://open.longbridge.com/zh-CN/docs/api)对新接入推荐 OAuth 2.0，使用 Bearer 令牌。[快速开始](https://open.longbridge.com/zh-CN/docs/getting-started)说明行情接口一般无需额外账户或交易 scope。[历史 K 线 REST 专页](https://open.longbridge.com/zh-CN/docs/api/list_history_candlesticks)同时展示旧版 App Key 签名头。当前只实现应用提供 **OAuth access token** 的模式。此端点接受该模式的真实情况仍需获准验证，不混用旧版原始令牌、刷新令牌或签名，不回退到旧版。
- 应用负责合法授权、保管、刷新与撤销。通过 `Config.Token` 提供不带 `Bearer ` 前缀的令牌，不把它写入环境变量、命令行、仓库或日志。SDK 不开户、申请客户端、启动浏览器、读取默认配置、保存令牌或代为刷新。使用和发布条件见[准入证据](sources/access.md#longbridge)。
- `Config.Region` 必填且只允许 `Global` 对应 `https://openapi.longbridge.com`，或 `Mainland` 对应 `https://openapi.longbridge.cn`。一个客户端固定一个账户和区域。`Config.Transport` 必须由应用提供可信的单跳 HTTPS 传输，如独立的 `&http.Transport{}`。不得改路由、关闭 TLS 校验或在传输层转发、落盘。回调只在同一官方地址和历史行情 POST 路径上组装认证。重定向、其他域名及同来源重复传输配置均拒绝发送。

## 获准后使用

维护者须先核实真实账户权益、OAuth 与 REST 端点的适用性、规格和获准样本，按[复核规则](sources/admission.md)审查对应场所路径。以下函数供独立 Go 程序在条件具备后使用。导入标准库 `context`、`net/http` 和 `github.com/SisyphusSQ/guanchao-go/v2` 及其 `admission`、`longbridge`、`stock` 子包。配置使用应用已核对的真实值，不能把示例中的合成手数或倍率带入。

```go
func history(ctx context.Context, region longbridge.Region, use admission.Use,
    token func(context.Context) (string, error), spec longbridge.Specification,
    q stock.DailyRequest) (stock.DailyResult, error) {
    transport := &http.Transport{}
    defer transport.CloseIdleConnections()
    client, err := longbridge.NewClient(longbridge.Config{
        Region: region, Transport: transport, Token: token,
        Specifications: []longbridge.Specification{spec}, PageDays: 7,
    })
    if err != nil {
        return stock.DailyResult{}, err
    }
    return stock.QueryDaily(ctx, client, guanchao.Selection{
        Source: longbridge.Source, Method: "online", Use: use,
    }, q)
}
```

此函数演示一次查询。应用有多次请求时，为同一账户重用客户端和连接池，在所有查询完成后关闭空闲连接。`NewClient` 已绑定线上日线并接受其他 `guanchao.Option`，可在同一实例另行注册合法的文件来源。每条路径单独检查，当前[通达信文件](tdx.md)也未放行。

### 每只证券的规格与单位

一个客户端对每个完整证券标识只接收一段同口径的 `Specification`。持有人须从获准的合约规格、字段说明或明确标注的原始对照核实。官方历史接口列明了字段，但未充分说明不同品种的股手和金额缩放规则。

| 字段 | 约束 |
| --- | --- |
| `ID` | `CN / XSHG / stock` 转 `.SH`，`CN / XSHE / stock` 转 `.SZ`，保留 6 位代码和前导零。按[沪深代码子集](tdx.md)排除明显不符的代码，单独核实实际上市期、品种和账户权限。北交所、指数、存托凭证、基金及 B 股不在该适配器范围。 |
| `FinalDates` | 已有证据证明实际适用且日线已定稿的日期闭区间。查询不能越界或晚于上海当日。历史接口标注 A 股日线从 1999 年 11 月开始，个股自身可用日期另核。不能凭系统时间或交易日结束就假定来源已定稿。 |
| `Currency`、`PriceUnit` | 仅 CNY。开高低收必须分别核实为每股元或每股分，对应 `UnitCurrency` 或 `UnitCent`。 |
| `VolumeUnit`、`SharesPerLot` | `UnitShare` 表示股，此时不设手数倍率。`UnitLot` 表示手，此时提供每手实际股数，必须为正整数。无默认每手股数。 |
| `AmountUnit` | `turnover` 为成交额，限定已证明的元、分或万元，对应 `UnitCurrency`、`UnitCent`、`UnitTenThousand`。不映射成换手率。 |
| `Evidence` | 可公开的规格版本索引，1–50 个 ASCII 字母、数字或 `_ . -`，首位为字母或数字。结果 `Version` 为 `longbridge-v1.` 加该索引。实际依据由应用私下留存，不能填入凭据、原始数据或路径。 |

没有规格时取页返回 `ErrUnits`，不发送请求。规格矛盾或重叠时构造失败。完整声明不代表用户已获供应商许可。证据随日期变更时分开核验，不能把一段历史的单位推广到全市场。

## 请求、覆盖和核对

[历史 K 线接口](https://open.longbridge.com/zh-CN/docs/quote/pull/history-candlestick)与[HTTP 定义](https://open.longbridge.com/zh-CN/docs/api/list_history_candlesticks)是参数和字段依据。

1. `POST /v1/quote/history-candlesticks`，仅请求 `period=1000`、`adjust_type=0`、`query_type=2`、`trade_session=0`。`date_request` 的起止日均为 YYYYMMDD。若响应回显周期、复权或交易时段，必须匹配。要求响应明确给出同一 `symbol` 和 `candlesticks` 数组。
2. 双端指定时最多返回靠近结束日的 1000 条。每页一个闭区间，`PageDays` 可设 1–1000，零值用 1000。后一页从前一段结束日的次日开始。`PageInfo.Number` 从 1 开始，使用[统一分页](pagination.md)。中间空页仍继续。触及 1000 条但不能证明本段每个自然日都有对应记录时报告 `stock.ErrSourceLimit`。中断时保留成功行和未核实区间。
3. `timestamp` 和 `volume` 按 HTTP 整数字符串读取，时间戳按接口示例的 Unix 秒格式转换到 `Asia/Shanghai` 核对交易日，实际市场时间语义仍待样本确认。`volume_str` 不替代 `volume`。价格和成交额按十进制字符串解析，保留末尾零和[换算依据](stock-daily.md)。逐条记录的覆盖为对应请求段，批次元数据按完整查询范围填写。`Collected` 仅表示本机收到响应的时刻。
4. `stock.QueryDaily` 处理乱序、同日重复和冲突。提供独立确认的 `Expected` 才能判断缺日，不能把空集解释为休市。建议按[选型中的首组区间](sources/daily.md)用 7 天窗口，逐项核对首日、末日和分段边界。若原始返回也可合法在本地查看，可显式设置 `Config.Observe`，对照已校验的证券、日期、页号、行号、时间戳和 OHLC、量额原文。
5. `Observe` 默认关闭，逐行同步执行，发生在全区间归并和预期日期检查前。收到的行仍可能与后续记录冲突，不能用回调次数代替完整性判定。`Token`、`Diagnose` 和 `Observe` 都可能被并发查询调用，应用负责同步并在查询返回前结束处理。不要打印字段、回调入参、响应正文或原始错误链，不默认保存或外发受限数据。只保留获准的脱敏核对结论。

## 限制与错误

[平台频率规则](https://open.longbridge.com/zh-CN/docs)规定行情每秒至多 10 次、并发至多 5 个，[历史 K 线](https://open.longbridge.com/zh-CN/docs/quote/pull/history-candlestick)另限 30 秒内至多 60 次。客户端保守地均摊为至少 500 毫秒间隔，并发最多 5 个。更严格的本地策略生效。每次仅发送一次，不因 HTTP 状态自动重试。[统一 HTTPS](transport.md)默认每次预算 30 秒、最多读取 8 MiB，另用调用方上下文限制整段查询。各账号档位每自然月可查标的数不同，文档列出 100–3000 只，同一标的重复查询当月只计一次。SDK 不掌握其他进程或应用的消耗，不能替代账户侧配额核算。

使用 `errors.Is` 判断类别，`errors.As` 提取 `*longbridge.Location` 的页、记录和字段，或分别提取 `*guanchao.HTTPError` 与 `*longbridge.BusinessError`。业务码依据[通用错误码](https://open.longbridge.com/zh-CN/docs/error-codes)、[授权说明](https://open.longbridge.com/zh-CN/docs/getting-started)与历史 K 线错误表。实际 HTTP 返回组合尚未核验。

| 现象 | 可检查的结果 |
| --- | --- |
| 缺少回调、令牌格式错误或应用取令牌失败 | `ErrUnauthorized`，传输阶段为 `HTTPMissingCredentials` 或 `HTTPCredentials`。均未发送。 |
| HTTP 401/403、401003、301604 | 前者为拒权，401003 另匹配 `ErrExpired`，301604 另匹配 `ErrPermission`。不把所有 403 归为过期。 |
| HTTP 429、301606、301607 | HTTP 429 或 301606 匹配 `ErrRateLimited`。301607 匹配 `ErrQuota`。两层原因可以同时成立。 |
| 301603 与成功空数组 | 301603 匹配 `ErrNoQuote` 和 `ErrNotCovered`。成功、标的一致且数组明确为空时才作为空页。 |
| 字段变化、无效日期、越界、价格矛盾 | 检查 `ErrParse`、`ErrProtocol`、`ErrData` 和失败记录。部分成功同时匹配 `ErrPartial`。 |


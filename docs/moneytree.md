# MoneyTree 匿名未复权日线

[发财树的公开 API](https://money-tree.eyunzhu.com/api)提供按证券和按日期组织的日线文件。[moneytree](../moneytree) 只使用无需付费、开户、注册或 Token 的访问方式。Go 程序从调用者本机直连签发站和文件站，观潮不转发请求。

本路径限有权使用该资料的个人在本机或本人控制的个人服务器作非商业学习研究。请先核对[站点的数据说明](https://money-tree.eyunzhu.com/data-sources)和[批次与后台使用条件](daily-batch.md#moneytree)。本路径不用于批量建库、转发、再分发、嵌入商业服务或对外提供行情。遇到拒权、规则变化或无法确定用途时停止访问。

## 使用前核对

1. 对每个标的，用合法取得的股票列表核对带后缀的 `symbol`、交易所、证券类别、市场和 `curr_type=CNY`，也可用独立可靠的证券资料核对。另行确认所查区间的身份、上市期及币种。当前股票列表不能还原历史股票池。
2. 只将确认过的证券加入 `Config.ConfirmedCNY`。日线查询不代查股票列表。接受[沪深 A 股候选代码段](tdx.md)内的沪深股票及[2025-10-09 起有效的北市 920 代码](daily-batch.md#moneytree)，保留六位代码和前导零，分别映射到 `.SH`、`.SZ`、`.BJ`。不从后缀推断币种，不处理 B 股、基金、指数或存托凭证。
3. 使用 `moneytree.Source`、`model.MethodOnline` 并显式声明 `admission.PersonalResearch`。客户端构造与 `guanchao.Check` 不联网，检查通过仅表示端点、请求范围和用途符合注册及准入。具体代码、是否在确认列表内、分片日期和游标在取页前校验。

## 从独立 Go 工程直连

以下程序在已引用本模块的工程内执行一次个股查询。运行将消耗一次匿名签发和一次文件下载，只打印状态和计数。示例的证券、日期和预期日须先按本人可用的依据核实。

```go
package main

import (
    "context"
    "fmt"
    "net/http"
    "time"

    "github.com/SisyphusSQ/guanchao-go/v2"
    "github.com/SisyphusSQ/guanchao-go/v2/admission"
    "github.com/SisyphusSQ/guanchao-go/v2/model"
    "github.com/SisyphusSQ/guanchao-go/v2/moneytree"
    "github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
    id := model.InstrumentID{
        Market: model.MarketCN, Venue: model.VenueXSHE,
        Asset: model.AssetStock, Code: "000001",
    }
    tr := &http.Transport{}
    defer tr.CloseIdleConnections()
    client, err := moneytree.NewClient(moneytree.Config{
        Transport: tr, ConfirmedCNY: []model.InstrumentID{id},
    })
    if err != nil {
        fmt.Println(err)
        return
    }
    source := guanchao.Selection{
        Source: moneytree.Source, Method: model.MethodOnline,
        Use: admission.PersonalResearch,
    }
    q := stock.DailyRequest{
        ID: id, Dates: model.DateRange{Start:"2024-01-02", End:"2024-01-03"},
        Expected: []model.Date{"2024-01-02", "2024-01-03"},
    }
    ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
    defer cancel()
    out, err := stock.QueryDaily(ctx, client, source, q)
    fmt.Println(out.Result.Completeness, len(out.Result.Records), len(out.Gaps),
        len(out.Duplicates), len(out.Conflicts), len(out.Result.Failures))
    if err != nil {
        fmt.Println(err)
    }
}
```

应用复用同一客户端和可信的单跳传输，所有查询结束后回收连接。禁止关闭 TLS 验证、重写请求、记录短链、请求头或响应。自定义传输及回调由调用方管理，不要在传输或 `Diagnose` 中重入同一客户端。

## 选择文件和范围

日期均为上海当地日期，首末日都包含，拒绝未来日期。每次读取固定一种资源，不自动换源。

| 配置 | 文件与请求 | 覆盖检查 |
| --- | --- | --- |
| 默认 | `/daily_kline/origin/{symbol}.csv`，`moneytree.OriginVersion`。每次查询取一份个股文件，按区间筛选，不生成续页 | 适合一只股票跨多个交易日。传入已核实的完整 `Expected` 可检查缺日及意外日期 |
| `ByDate: true` | `/daily_kline/date/{YYYYMMDD}.csv`，`moneytree.DateVersion`。一个日期文件对应 SDK 一页 | 单日可以省略 `Expected`。跨日必须提供非空的完整应有日期集。按升序逐日取页，不主动查询集合以外的日期，无法发现集合外的意外记录 |

日期模式下，同一客户端在内存保留最近一次成功解析的日期截面，只索引 `ConfirmedCNY` 中的证券。要核对同日多只股票，先把已确认身份全部传给构造函数，再对同一日逐只调用 `stock.QueryDaily`。并发请求会等候同一次下载，返回独立的记录。切到另一日期并成功取回后替换截面。需要重新观察同一天的修订时重新建立客户端，并继续核算原出口 IP 的已用额度。个股模式不缓存历史文件。两种模式都不保存短链、原件或数据库。

通常由 `stock.QueryDaily` 自动取完各页并按请求顺序归并。分片按[统一分页](pagination.md)由 SDK 生成游标，上游没有分页接口。要逐页审计时改用 `guanchao.QueryPage(ctx, client, stock.DailyEndpoint(), source, q, cursor)`，初次传空字符串，只将返回的 `page.Next` 用于同一请求。只要有续页，即使当前页没有对应证券也继续。原始页保留来源单位，全区间归并见[公共日线契约](stock-daily.md)。不要为了同时走两种入口重复取数。

批次 `Meta.Coverage` 表示请求区间，各行元数据标记相应个股查询区间或分片当日。`Collected` 是本机下载时刻，命中缓存时保留原时刻。版本名标记接口和字段口径，不保证跨文件是同一快照。来源文件可能回补或修订，未给出上游逐行血缘、定稿标记或固定历史深度。所有记录均为 `stock.Unadjusted` 和 `stock.Provisional`，不凭历史日期推定已定稿。

## 字段核对

以[官方字段说明](https://money-tree.eyunzhu.com/api)及[数据口径](https://money-tree.eyunzhu.com/data-sources)为准。按精确列名映射，允许重排及无关扩展。缺列、重名、复权标志或结构损坏均停止使用该文件。

| 来源字段 | 处理 |
| --- | --- |
| `symbol`、`trade_date` | 个股文件逐行核对带场所代码，日期文件逐行核对自然日。无效日期或文件身份不符不能作为空集 |
| `open`、`high`、`low`、`close` | 人民币元每股。按原文十进制精度读取，保留末尾零，价格矛盾时报告字段，不改写数值 |
| `vol` | 来源单位为手，`Volume.Spec` 明确 100 股一手，按十进制精确换算为股 |
| `amount` | 来源单位为千元，`model.UnitThousand` 换算为人民币元。真实零保留，空值匹配 `moneytree.ErrMissingAmount`，该行不进入完整日线 |
| `pre_close`、`change`、`pct_chg` | 允许空值。公共日线不映射这些字段。[按日方向对照](market-breadth.md#moneytree)另读 `pre_close`。涨跌参考价可能受除权除息影响，不能充作前一交易日原始收盘价 |

量、额均不含盘后成交。对账前检查另一输入的成交时段、币种、单位和精度。数值可从 `DailyBar` 各字段的 `Source` 与 `Normalized` 分别读取。获准本机逐行核对时可设置 `Config.Observe`，同步收到已校验行的页号、含表头的 CSV 物理行号、证券、日期、版本和六个数字原文。回调发生在全区间重复、冲突及预期日期检查前，须支持并发，禁止把原始值写进日志。可保留来源、去除签名的资源路径、时间、区间和差异计数等脱敏记录。

## 额度、错误和复核

1. [匿名签发](https://money-tree.eyunzhu.com/api)按出口 IP 每分钟 5 次、每小时 50 次、每天 200 次。直链请求和命中上游签发缓存都计入。一个客户端串行处理签发和下载，按 1 分钟、1 小时和 24 小时滑动窗口限制本实例交给 `RoundTrip` 的签发请求。窗口从签发返回时起保守计数，失败发送也计入。命中本地日期截面不发请求。底层传输可能在复用连接异常时自行重发 GET，SDK 无法单独计数。多个客户端、进程和共享出口的其他应用需自行协调额度，实际消耗以服务端为准。
2. 两次 GET 都经[统一 HTTPS 传输](transport.md)直连。先向 `money-tree.eyunzhu.com/v1/sign` 提交资源路径，只接受指向 `money-tree-data.eyunzhu.com` 同一路径的未过期 HTTPS 链接。校验规定的签名及时间参数形式，签名有效性由文件站判定。拒绝重定向、跨域、额外参数、错误媒体类型和分段响应。SDK 不接收凭据，不主动重试。每次 HTTP 默认 30 秒、8 MiB，签发 JSON 另限 8 KiB。下载还受短链有效期限制。可通过 `Config.Policy` 限制传输时长和间隔，通过上下文限制排队与完整任务，通过 `guanchao.WithPageLimit` 限制自动页数。
3. `errors.As` 可提取 `*moneytree.Location` 的页、行、字段，`*guanchao.HTTPError` 的阶段及状态，`*moneytree.BusinessError` 的签发业务码。每项失败的证券与受影响日期在 `out.Result.Failures` 中。不要输出传输原文。签发成功仍可能下载失败，HTTP 404 匹配 `model.ErrNotCovered`。
4. 未声明用途或 HTTP 401/403 匹配 `model.ErrUnauthorized`。业务码 40101、40102、40301、40302、40303 分别对应要求凭据、凭据无效、禁用或撤销、已过期、资源权限不足。匿名实现不会改走有账户路径。HTTP 429 或业务码 42901 匹配 `model.ErrRateLimited`。本地分钟、小时限制匹配同类错误，每日额度耗尽匹配 `model.ErrQuota`，`*moneytree.LimitError` 提供估计等待时间。遵守服务端 `Retry-After`，禁止更换出口绕过。
5. 调查缺日先检查失败范围、`Gaps`、`Duplicates` 和 `Conflicts`。证券和日期已核实但量价等字段有误的行保留在 `Failures`，可匹配 `stock.ErrInvalidDailyRow` 和具体错误，如 `moneytree.ErrMissingAmount`。核对 `Expected` 时，该日不列入 `Gaps`，缺少记录或尚未读取的应有日期仍列入。未传 `Expected` 时无法核实预期日期。空集、缺行、坏行或未读分片不能直接判作休市、停牌或零成交。分片中断时先前已取得的记录仍可检查，同时报告 `model.ErrPartial`。无法仅靠成功响应识别来源自身的无标记缺行，需独立日历和证券依据。

在仓库根目录运行 `GOWORK=off GOPROXY=off CGO_ENABLED=0 go test -mod=readonly ./moneytree` 可验证[合成的公共契约](../moneytree/contract_test.go)、分页、诊断和额度。测试不连接外部服务。真实访问及文件对账应按[验收办法](sources/daily.md)另行核对，只保存获准的脱敏结论。

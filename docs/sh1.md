# 从 CIIS 上海 Level-1 Day 文件读取 A 股日线

[stock/sh1](../stock/sh1) 在本地读取一份用户指定的文件。可以从 [中国投资信息有限公司（CIIS）官网](https://www.ciis.com.hk/) 的“历史数据 → 样本数据 → 新格式”栏目查找上海 Level-1 的 `20230601_Sample_SH1_Day.xlsx`。使用公开样本无需开立证券账户或注册 SDK 服务。实际历史产品的交付条件须单独核对。SDK 不扫描目录、不下载、不写入磁盘，也不随包分发行情。

仅在确认本人有权将该文件用于个人非商业研究后，才以 [`admission.PersonalResearch`](sources/admission.md) 读取。注册日线时由调用方确认文件来自 SH1 Day、使用未复权价格并独立指定交易日。表格本身不能证明来自哪个场所或是否被编辑过。请勿把其他来源、复权数据、分钟线或其他产品改名导入。

## 读取 XLSX 首行起的原始日线

以下代码用于返回 `error` 的函数，`r` 为调用方持有的 `io.Reader`，`ctx` 为查询上下文。请在流使用完毕后自行关闭。导入路径以 `github.com/SisyphusSQ/guanchao-go/v2` 为根，下用根包、`admission`、`model`、`stock`、`stock/sh1` 和 `table`。

```go
const day model.Date = "2023-06-01"
client := guanchao.NewClient()
file, err := sh1.Register(client, sh1.Input{Reader: r, Format: table.XLSX, Day: day})
if err != nil {
    return err
}
sel := guanchao.Selection{
    Source: sh1.Source, Method: model.MethodFile, Use: admission.PersonalResearch,
}
q := stock.DailyRequest{
    ID: model.InstrumentID{
        Market: model.MarketCN, Venue: model.VenueXSHG,
        Asset: model.AssetStock, Code: "601398",
    },
    Dates: model.DateRange{Start: day, End: day},
}
out, err := stock.QueryDaily(ctx, client, sel, q)
if err != nil {
    fmt.Println(out.Result.Completeness, len(out.Result.Failures), len(out.Conflicts))
    return err
}
rows, err := file.Rows(ctx, sel.Use, q.ID)
if err != nil {
    return err
}
fmt.Println(file.Version(), len(rows), len(out.Result.Records), len(out.Duplicates))
```

同一客户端只注册一份 SH1 文件。改 `q.ID` 即可并发查其他股票。注册不读取文件。首次查询在客户端核对来源、用途、场所、资产和日期，且代码落在支持范围后，才读取一次并在内存中按代码建索引。`Rows` 使用注册时的客户端复核准入，不能绕过暂停。错误也会留在快照中，修复文件后要在新客户端上重新注册。若流可能阻塞，请给流本身设置期限，共用该流的首次解析不能被单个查询中途撤销。

## 布局、口径与限制

CIIS《Historical Data Product Manual》3.0.10 第 3 节和第 6.1、6.1.4 节说明文件格式、上海 Level-1 单位及第 14 页 K 线字段。适配器只支持以下两种载体。

- 原生无表头 XLSX，第一条非空数据行起为 15 列。文件内没有独立接口版本，`sh1.Version(table.XLSX, day)` 以 `sh1-day-xlsx-15-20230601` 这类标识表示已选布局和日期。
- 同样 15 列的 UTF-8 逗号分隔 `Day.csv`，第一行须为 `HEAD:v1,YYYY/MM/DD HH:mm:ss`。仅支持手册示例的 v1 头，`Row.CleanedAt` 保存清洗时刻，与交易日和定稿标记分开。版本示例为 `sh1-day-csv-v1-15-20230601`。CSV 只用合成数据验证，未核对实际交付包。

| 列号（从 1 开始） | SH1 字段 | 处理方式 |
| --- | --- | --- |
| 1 | SecurityID | 六位代码。仅按 CN、XSHG、stock 和 600、601、603、605 号段查主板 A 股。实际身份和当时上市状态另核。 |
| 2、15 | DateTime、TradingDay | 两者均须为与 `Input.Day` 一致的八位年月日。 |
| 4–7 | OpenPx、HighPx、LowPx、LastPx | 开、高、低、收，人民币元每股，按[日线契约](stock-daily.md)校验。 |
| 8、9 | Volume、Amount | 主盘成交股数、人民币元。拒绝分数股，不按手折算。 |
| 11、12 | fp_Volume、fp_Amount | 原值另存为 `PostVolume`、`PostAmount`。任一非零时，日线查询单独报错，不把盘后量额混入可比日线。 |
| 3、10、13、14 | PreClosePx、IOPV、AvgPx、MinuteNum | 保留原始值，不补价、不推算交易状态。 |

`file.Rows` 按物理顺序保留完整行及原始 15 列。`Row.Number` 从 1 开始，`Row.Raw[0]` 是第一列。请只在本机核对。版本标识不区分同日同版文件的不同修订，复核必须保留同一份原件或独立摘要。价格标称三位小数，成交额从 2023-06-01 起由两位调整为三位。XLSX 保存的额外小数位完整保留，解析不经二进制浮点数、不自动舍入。文件无逐条定稿证据，`Status` 为 `stock.Provisional`。不能据文件日期推断已定稿。

## 定位与恢复

- 使用 `table.ReadRows` 按位置读取，第一行也计入预算。外层 ZIP 通过 `Input.Member` 精确选择成员，多工作表通过 `Input.Sheet` 选择。可用 `Input.Limits` 调低[表格与 ZIP 限制](files.md)。读取故障用 `errors.As` 提取 `*table.Error` 查看部件及坐标。文件为空、版本未知、行宽不符、公式、损坏或超限时先核对原件、布局和所选成员。无法确认完整性的容器不交付记录。
- `errors.As(failure.Err, &at)` 可提取 `var at *sh1.Location`，其 `Row`、`Column` 从 1 开始，0 表示未知。盘后专列非零匹配 `sh1.ErrPostMarket` 和 `model.ErrUnsupported`，可用 `Rows` 单独核对。完整坏行可连同 `Rows` 返回的错误一起查看，行宽错误只提供坐标。可定位到某代码的坏值影响该代码，无法识别代码或读取被截断的错误会影响该次文件查询。部分可用时为 `model.Partial`，整批不可用时为 `model.Failed`。
- 同日相同日线的多余行见 `Duplicates`，异值见 `Conflicts`，原始行均可按序回查。只支持所选单日范围，其他日期、超出范围的代码或文件未含该股返回 `model.ErrNotCovered`，未准入的场所或资产返回 `model.ErrUnsupported`。不补零、不推断休市、停牌或全市场覆盖。仅凭格式不能发现恰好删掉整行的文件，须另查预期证券与日期。
- 在已有模块缓存的仓库运行 `GOWORK=off GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go test -mod=readonly ./stock/sh1 ./table`。包括[合成 CSV 示例](../stock/sh1/example_test.go)、工作簿首行、异常和并发读取。实样范围另见[验收记录](acceptance.md)。

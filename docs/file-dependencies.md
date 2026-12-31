# 文件读取依赖与格式依据

本文核对 [table](../table)、[pcf](../pcf)、[fx](../fx) 和 [ashareminute](../ashareminute) 的依赖、格式与样本。以 [go.mod](../go.mod)、[go.sum](../go.sum) 及本机模块内容为据。当前最低 Go 1.25.0。在 Go 1.25.0 和 1.27.5 下按 [Darwin 和 Linux 的构建清单](public-materials.md#模块图编译与工具)复核，均关闭 CGO。

## 模块及声明

| 模块 | 引入范围 | 版本出处与许可 |
| --- | --- | --- |
| `github.com/richardlehane/mscfb` v1.0.10 | 直接依赖，只读 CFB 目录和工作簿流。模块声明 Go 1.18。 | [版本](https://github.com/richardlehane/mscfb/tree/v1.0.10) · [LICENSE.txt](https://github.com/richardlehane/mscfb/blob/v1.0.10/LICENSE.txt) · Apache-2.0，Richard Lehane，2013。 |
| `github.com/richardlehane/msoleps` v1.0.3 | 由 mscfb 引入，实际编译只用 `types`。 | [版本](https://github.com/richardlehane/msoleps/tree/v1.0.3) · [LICENSE.txt](https://github.com/richardlehane/msoleps/blob/v1.0.3/LICENSE.txt) · Apache-2.0，Richard Lehane，2014、2015。 |
| `golang.org/x/text` v0.41.0 | 直接依赖，[表格](../table/csv.go)和[申赎清单](../pcf/text.go)用 `encoding/simplifiedchinese` 读取 GBK 和 GB18030。[汇率](../fx/book.go)用 `currency` 识别币种代码。模块声明 Go 1.25.0。 | [版本](https://github.com/golang/text/tree/v0.41.0) · [LICENSE](https://github.com/golang/text/blob/v0.41.0/LICENSE) · BSD-3-Clause，The Go Authors，2009。另有 [PATENTS](https://github.com/golang/text/blob/v0.41.0/PATENTS)。 |

主模块完整依赖图还包括 `x/text` 的[模块声明](https://github.com/golang/text/blob/v0.41.0/go.mod)列出的 [x/tools v0.48.0](https://github.com/golang/tools/blob/v0.48.0/LICENSE)、[x/mod v0.38.0](https://github.com/golang/mod/blob/v0.38.0/LICENSE) 和 [x/sync v0.22.0](https://github.com/golang/sync/blob/v0.22.0/LICENSE)。三者都未进入本次文件读取编译清单。实查三者均有 `PATENTS`，且 `LICENSE` 与上述 `x/text` 的 BSD-3-Clause 文本逐字节相同。

六个模块均未发现独立 `NOTICE` 文件。没有复制或修改其源文件，没有 `vendor`、`replace` 或随仓工具二进制。CSV、ZIP、XML、UTF-16 及基础数值处理另使用 Go 标准库。

- 发布含第三方代码的源码、二进制或附件前，按实际组件复核。[Apache-2.0 第 4 条](https://www.apache.org/licenses/LICENSE-2.0)要求随附许可，保留适用的版权和归属信息。改动上游文件须标明改动，若后续版本另有通知则按该版本处理。仓库[根许可](../LICENSE)同为 Apache-2.0。
- 若分发包含 `x/text` 的二进制，在配套文档或材料中附上该版本完整的版权、许可条件和免责声明。再分发其源码时保留这些声明，未经许可不以权利人或贡献者名义背书。对照上游的附加专利声明及工具链的[Go 许可](https://go.dev/LICENSE)。仅链接本文不能代替发行材料所需的许可文本。
- `x/text` 自带的[生成表](https://github.com/golang/text/blob/v0.41.0/encoding/simplifiedchinese/tables.go)注明了 [WHATWG 编码索引](https://encoding.spec.whatwg.org/#indexes)出处。本仓库未单独下载或生成该映射表。未引入其他 XLS/XLSX SDK、商业组件、第三方测试语料或数据服务。
- 该版本的[币种表](https://github.com/golang/text/blob/v0.41.0/currency/tables.go)和语言、数字格式表注明来自 [CLDR 32](https://cldr.unicode.org/downloads/cldr-32)。项目源码只导入 Go 包，未复制这些表。若将包含数据表的代码或编译产物另行分发，按实际纳入的文件复核[对应版 Unicode 声明](https://github.com/unicode-org/cldr/blob/release-32/unicode-license.txt)及[数据许可](https://www.unicode.org/license.txt)，保留适用的版权与许可通知，另行检查编码索引的条件。

## 国家主要数据表

[主表读取](../nbs/nsdp/table.go)直接依赖 [golang.org/x/net v0.58.0](https://github.com/golang/net/tree/v0.58.0)，本次编译使用 `html` 与 `html/atom`。只用分词器读取有界响应，不构建或渲染 HTML 树。模块声明 Go 1.25.0，见[许可](https://github.com/golang/net/blob/v0.58.0/LICENSE)和[专利声明](https://github.com/golang/net/blob/v0.58.0/PATENTS)。

[模块依赖](https://github.com/golang/net/blob/v0.58.0/go.mod)另列 [x/crypto v0.55.0](https://github.com/golang/crypto/blob/v0.55.0/LICENSE) 和 [x/term v0.45.0](https://github.com/golang/term/blob/v0.45.0/LICENSE)。二者只进入模块图，主表读取没有编译这些包。已有的 `x/sys` 和 `x/text` 选版不变。新增三份模块的根许可均为 The Go Authors 的 BSD-3-Clause，有 `PATENTS`，没有单独的 `NOTICE`。分发时按实际编入组件随附版权、条件和免责声明。见[依赖审查](public-materials.md#nsdp-dependency)。

## 分钟档案

[ashareminute](ashareminute.md) 按 [Parquet 文件布局](https://parquet.apache.org/docs/file-format/)读取一只股票的已核摘要文件。测试用 Go 自行构造，不分发 Parquet 样本。以下模块来自同一份 `go.mod`，直接引用根包、`stock`、`moneytree` 或 `pcf` 的构建不编入这些解码包。

| 模块和版本 | 编译范围及声明 |
| --- | --- |
| [parquet-go v0.25.1](https://github.com/parquet-go/parquet-go/blob/v0.25.1/LICENSE) | 直接依赖，27 个包，Apache-2.0。另核 [Thrift](https://github.com/parquet-go/parquet-go/blob/v0.25.1/encoding/thrift/LICENSE) 和 [xxHash](https://github.com/parquet-go/parquet-go/blob/v0.25.1/bloom/xxhash/LICENSE) 的 MIT 声明。 |
| [andybalholm/brotli v1.2.7](https://github.com/andybalholm/brotli/blob/v1.2.7/LICENSE) | 间接，2 个包。MIT，另保留 [flate 的 BSD 声明](https://github.com/andybalholm/brotli/blob/v1.2.7/flate/LICENSE)。 |
| [google/uuid v1.6.0](https://github.com/google/uuid/blob/v1.6.0/LICENSE) | 间接，1 个包，BSD-3-Clause。 |
| [klauspost/compress v1.20.5](https://github.com/klauspost/compress/blob/v1.20.5/LICENSE) | 间接，Darwin/arm64 共 13 个包，Linux/amd64 多 `internal/cpuinfo`。模块按目录给出多项许可，复核 BSD 条件及 [S2](https://github.com/klauspost/compress/blob/v1.20.5/s2/LICENSE)、[Snappy](https://github.com/klauspost/compress/blob/v1.20.5/snappy/LICENSE)、[snapref](https://github.com/klauspost/compress/blob/v1.20.5/internal/snapref/LICENSE)、[xxHash](https://github.com/klauspost/compress/blob/v1.20.5/zstd/internal/xxhash/LICENSE.txt) 各自声明。 |
| [pierrec/lz4/v4 v4.1.21](https://github.com/pierrec/lz4/blob/v4.1.21/LICENSE) | 间接，5 个包，BSD-3-Clause。 |
| [x/sys v0.47.0](https://github.com/golang/sys/blob/v0.47.0/LICENSE) | 间接，1 个包，BSD-3-Clause，另见 [PATENTS](https://github.com/golang/sys/blob/v0.47.0/PATENTS)。 |

完整清单还包括 [gotextdiff v1.0.3](https://github.com/hexops/gotextdiff/blob/v1.0.3/LICENSE)、[randomstring v1.0.5](https://github.com/xyproto/randomstring/blob/v1.0.5/LICENSE) 和 [protobuf v1.34.2](https://github.com/protocolbuffers/protobuf-go/blob/v1.34.2/LICENSE) 及其 [PATENTS](https://github.com/protocolbuffers/protobuf-go/blob/v1.34.2/PATENTS)。三者的 BSD 声明均已在模块缓存核对，均未编入本次 SDK 和测试。以上 9 份模块未发现单列的 NOTICE 文件。

Parquet 上游默认的压缩版本涉及 [GO-2026-6888](https://pkg.go.dev/vuln/GO-2026-6888) 和 [GO-2026-6865](https://pkg.go.dev/vuln/GO-2026-6865)。SDK 显式选用上述已修补版本。[压缩库](https://github.com/klauspost/compress/blob/v1.20.5/go.mod)与 [x/sys](https://github.com/golang/sys/blob/v0.47.0/go.mod) 均要求 Go 1.25，故提高整个模块的最低版本。检查只针对实际选版和调用，不能代替持续维护或上游数据权利核对。

## 格式依据和样本

- [MS-CFB](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-cfb/53989ce4-7b05-4f8d-829b-d08d6148375b) 用于理解复合流与扇区边界。容器由上述依赖解析，调用方的资源限制见[文件读取](files.md)。
- 依据 [MS-XLS](https://learn.microsoft.com/en-us/openspecs/office_file_formats/ms-xls/) 自行实现 BIFF8 表格记录子集，重点参考[工作表位置](https://learn.microsoft.com/en-us/openspecs/office_file_formats/ms-xls/b9ec509a-235d-424e-871d-f8e721106501)、[共享字符串续段](https://learn.microsoft.com/en-us/openspecs/office_file_formats/ms-xls/173d9f51-e5d3-43da-8de2-be7f22e119b9)、[RK 数值](https://learn.microsoft.com/en-us/openspecs/office_file_formats/ms-xls/04fa5340-122f-49db-93ea-00cc75501efc)和[日期系统](https://learn.microsoft.com/en-us/openspecs/office_file_formats/ms-xls/4a5e900a-0eb0-4355-8fc1-81aab8f46e8b)。
- XLSX 参考 [SpreadsheetML 工作表](https://learn.microsoft.com/en-us/office/open-xml/spreadsheet/working-with-sheets)、[单元格坐标](https://learn.microsoft.com/en-us/openspecs/office_standards/ms-oi29500/2fd4e47f-0965-4c60-95bd-cff980b6c325)和[行号](https://learn.microsoft.com/en-us/openspecs/office_standards/ms-oi29500/5cf07e31-6868-4d0c-b0e8-6de69c57569f)。测试里的 XML 名称空间和关系类型是格式标识，不是下载地址。
- [构造器](../table/fixtures_test.go)和[测试](../table/table_test.go)自行生成 CSV、CFB、BIFF8、OOXML 和 ZIP 内容，包含刻意截断与错误字段。示例中的编号、日期和金额均用于检验格式。没有真实账户、行情回包、交易所原件或受限表格。代码许可不决定用户文件的使用或再分发权。

## 本地复核

依赖已在本地缓存时，可在开发验证阶段按下面的方式复核所选模块与实际编译包。`go mod verify` 核对缓存内容，不能证明数据权利或替代许可审查。

```sh
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GONOPROXY=none
go mod verify
go list -mod=readonly -m all
go mod graph
go list -mod=readonly -deps -test -f '{{if and .Module (not .Module.Main)}}{{.ImportPath}} {{.Module.Version}} {{.CgoFiles}}{{end}}' ./table
```

加入[推送依赖](public-materials.md#模块图编译与工具)后，主仓 `go list -m all` 列出直接模块 4 个，间接模块 12 个。仅检查 `./table` 时，实际编译来自 2 个直接模块和 1 个间接模块，外部包为 `mscfb`、`msoleps/types`，以及 `x/text` 的 `encoding`、`encoding/internal`、`encoding/internal/identifier`、`encoding/simplifiedchinese` 和 `transform`。这些包在本次构建未含 CGO 文件。把命令中的 `./table` 换成 `./...` 可复核完整清单。

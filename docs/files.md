# 离线读取表格

[table](../table) 从调用方传入的 `io.Reader` 读取一张带表头的表。调用方持有流，从当前游标开始，成功或失败都由调用方关闭。读取器不按路径打开文件、不落盘、不联网。请只使用有权处理的文件。交易所或供应商的自动下载、读取和再分发条件分别按[来源准入](sources/admission.md)核定。

对于[SH1 Day](sh1.md)一类无表头文件，使用 `table.ReadRows`，保持 `Options.Columns` 为空。结果 `Header` 为空，首行计入数据预算，各行保留实际宽度，空表返回零行。调用方应按具体版本核对列数和字段位置。其余限制和错误坐标与 `table.Read` 一致。

## 从 CSV 取两列

```go
package main

import (
    "errors"
    "fmt"
    "strings"

    "github.com/SisyphusSQ/guanchao-go/v2/table"
)

func main() {
    input := strings.NewReader("代码,日期,金额\n000001,2000-02-29,0\n")
    result, err := table.Read(input, table.Options{
        Format: table.CSV,
        Columns: []table.Column{
            {Name: "日期", Kind: table.Date},
            {Name: "代码", Kind: table.Text},
        },
    })
    if err != nil {
        var at *table.Error
        if errors.As(err, &at) {
            fmt.Println(at.Row, at.Column, result.Completeness, len(result.Rows))
        }
        return
    }
    for _, row := range result.Rows {
        fmt.Println(row.Number, row.Cells[0].Text, row.Cells[1].Text)
    }
}
```

示例输出 `2 2000-02-29 000001`。若调用方传入一个 ZIP 流，选项可写为 `table.Options{Format: table.XLSX, Member: "inbox/report.xlsx", Sheet: "明细", Columns: cols}`。`cols` 与示例中的声明方式相同。`Format` 始终描述所选表格。直接传入工作簿时省略 `Member`。多工作表必须显式指定 `Sheet`，单表可省略。名称按原文精确匹配。

## 支持范围

| 格式 | 可读内容 | 限制 |
| --- | --- | --- |
| `table.CSV` | 逗号、双引号转义、引号内换行。`Encoding` 默认 `table.UTF8`，允许开头有 UTF-8 BOM，也可显式选 `table.GBK` 或 `table.GB18030` | 字符集不自动探测。非法序列报错。GBK 兼容 CP936 的单字节欧元符号。空物理行跳过，CRLF 统一为 LF。数据行字段数须与表头相等。 |
| `table.XLS` | CFB 3 或 4 容器中根级 `Workbook` 流，BIFF8 普通工作表。`Label`、`LabelSst`、含续段的 SST、`Number`、`RK`、`MulRk`、`Blank`、`MulBlank` | 不支持旧版 BIFF、裸流、加密、图表或宏表、嵌套子流、`RString`、布尔或错误单元格。BIFF8 的压缩字符用低字节还原。 |
| `table.XLSX` | UTF-8 XML，`xl/workbook.xml` 及对应关系文件。按关系定位所选工作表和共享字符串，支持内联文本、富文本的文字部分、数字和日期 | 需要工作簿内的普通工作表关系，拒绝所需部件的外部引用。未指定坐标时行和格顺延，显式引用可跳过空行或空格。乱序、重复或互相矛盾的坐标报错。布尔和错误单元格不支持。 |
| 外层 ZIP | 只展开 `Member` 精确指定的普通文件，支持标准库可解的存储及 Deflate 压缩 | 成员名须为斜杠分隔的相对路径。目录重名、所选成员缺失、加密、读取或校验和失败均报错。只允许一层外包，内部 XLSX 部件也计入展开预算。 |

两种工作簿均使用文件规定的字符编码，不能再指定 `Encoding`。不执行宏，不求值或采用缓存的公式结果。所选工作表出现公式格或合并声明会报错，包括未投影的列。合并可能影响先前记录，发现时整张表失效。样式、隐藏状态、列宽、批注和链接不是业务值，不应用显示格式或过滤条件。只校验读取所需的结构与值，不检查其余文件或工作表能否打开。

## 列、日期和精度

首个 CSV 记录或首个带单元格的工作表行是表头。列名必须是非空且不重复的文本，不去空格、不猜同义词。`Columns` 中的列必须存在，输出按声明顺序排列。省略时保留全部列和原始顺序。声明某列并不要求每行该格非空。工作表中省略的格按表头补空，越出表宽则报错。没有单元格的工作表行跳过，不据行号空洞生成记录。

- `Header[i]` 对应 `Rows[j].Cells[i]`。行号和 `Cell.Column` 保留源位置，从 1 开始。CSV 行号是记录起始物理行，工作簿使用表内行号。
- `Raw` 是解码后的值，不包含 CSV 引号、XML 转义或显示样式。`Text` 是指定类型转换后的表示。未指定类型时两者相同。原始文件字节如需留存，由调用方另行处理。
- `Blank` 为真表示空文本或空格位。只含空格的文本原样保留，数值零不为空。`table.Text` 要求工作簿中的非空格为文本。含前导零的代码应以文本保存。值为 1 且靠样式显示为 000001 的数字格会报错。
- `table.Date` 接受 `YYYY-MM-DD` 文本或工作簿中的整数日期序列。1900 系统从 1 开始，拒绝不存在的第 60 天。1904 系统从 0 开始。拒绝负数、非整日和越界日期。数字格仅按声明解释，未声明日期的列不做日期推断。
- `table.Number` 使用[公共十进制规则](values.md)，支持移动十进制小数点展开科学计数法。超精度报错，无自动舍入。CSV 和 XLSX 使用文本表示，XLSX 数值格本身须在该精度内。XLS 的二进制浮点数输出能往返该数的最短普通十进制表示。文件保存前已经丢失的精度或小数末尾零不能恢复。跨格式的金额可用 `model.Decimal.Cmp` 按数值比较。

## 失败定位和完整性

**检查返回的错误后再消费结果。** 成功返回 `model.Complete`，仅有表头时可为零行。失败且存在已确认的整行时，返回 `model.Partial` 和匹配 `model.ErrPartial` 及具体原因的错误。没有可交付数据行则为 `model.Failed`。`Rows` 只保留已确认的前缀。最后一条的 `Number` 是最后确认的记录号，不代表中间没有空行或日期缺口。

| 判断 | 含义 |
| --- | --- |
| `errors.As(err, &at)`，`at` 为 `*table.Error` | `Member` 为外层成员，`Part` 为工作簿部件，`Sheet` 为工作表，`Row`、`Column` 为源行列。无法确定的坐标为 0。缺少指定列时看 `Name`。 |
| `errors.Is(err, model.ErrInvalidRequest)` 或 `model.ErrUnsupported` | 选项不合法或格式变体不受支持。未知 CSV 编码还匹配 `table.ErrEncoding`。 |
| `errors.Is(err, model.ErrParse)` | 按原因进一步匹配 `table.ErrHeader`、`ErrWidth`、`ErrCell`、`ErrEncoding`、`ErrLimit`、`ErrMember`、`ErrSheet`、`ErrFormat` 或底层错误。 |
| `errors.Is(err, model.ErrTransport)` | 原始输入流返回错误。底层原因可用 `errors.Is` 或 `errors.As` 提取。 |

例如 `csv.ParseError` 另有物理行和字节列，`xml.SyntaxError` 带 XML 行号，`zip.ErrChecksum` 表示成员校验失败。错误文本不回显文件内容。请勿直接记录私有成员名、原始异常和单元格数据。

原始 CSV 遇到输入流中断或超限时，只确认已换行结束的完整记录。正常 EOF 允许末行不带换行。若截断后恰好仍是合法 CSV 且输入流没有报错，仅凭格式无法判定缺失，应另核摘要、行数或覆盖范围。容器无法打开、所选成员完整性未确认时不返回该成员的记录。读取成功只覆盖指定表格，证券身份、单位、来源、日期区间和业务完整性由上层适配器核对后写入[公共结果](results.md)。

## 资源上限与验证

读取有界缓冲区并在内存中返回记录。`Options.Limits` 各字段的零值取下表上限，调用方可按需调低。负数和超出上限的配置无效。

| 字段 | 默认及最大值 | 计量 |
| --- | ---: | --- |
| `InputBytes` | 16 MiB | 外部输入，判断超限最多额外读 1 字节 |
| `ExpandedBytes` | 32 MiB | 外层所选成员及所读 XLSX 部件的累计展开字节，核对声明大小、实际读取和 CRC |
| `ValueBytes` | 64 MiB | 数据行所有格解码后、转换前的 UTF-8 字节总数，重复引用同一共享字符串按次数计 |
| `Rows` | 100,000 | 数据记录数，表头除外 |
| `Columns` | 1,024 | 原表列数，BIFF8 自身上限 256 |
| `Cells` | 500,000 | 每条数据按原表宽度计，投影不会绕开限额 |

每个 ZIP 最多 4,096 项，工作簿最多 4,096 张表、500,000 条共享字符串。跳过的 XML 子树最多 128 层。CFB 目录构造限 2 MiB 和 100,000 次底层读取，工作簿流分块读取，累计请求字节不超过容器字节数的两倍。连续 100 次零进展的输入返回 `io.ErrNoProgress`。这些是读取预算，进程还需要容器索引、解码和结果内存。如果外部流可能阻塞，调用方应为流本身设置截止时间。

[测试样本](../table/fixtures_test.go) 均在内存中自建。依赖已缓存时，在仓库根目录运行 `GOWORK=off GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go test -mod=readonly ./table`。覆盖跨格式与 ZIP 对照、双工作表、两套日期系统、中文编码、坏行、截断及资源边界。测试不附带供应商文件，也不证明某种业务文件已获权或已通过真实样本验收。详见[依赖与格式依据](file-dependencies.md)。

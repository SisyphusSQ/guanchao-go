// Package table 只读调用方提供的表格流。它保留文件坐标，不推断证券、市场或覆盖区间。
package table

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Format 是表格本身的格式，外层 ZIP 由 Options.Member 指定。
type Format string

const (
	// CSV 表示以逗号分隔、双引号转义的文本。
	CSV Format = "csv"
	// XLS 表示 CFB 容器内的 BIFF8 工作簿。
	XLS Format = "xls"
	// XLSX 表示 OOXML 工作簿。
	XLSX Format = "xlsx"
)

// Encoding 是 CSV 的字符编码。工作簿使用其格式规定的编码。
type Encoding string

const (
	// UTF8 允许文件头有 UTF-8 BOM。
	UTF8 Encoding = "utf-8"
	// GBK 使用含单字节欧元符号的代码页 936。
	GBK Encoding = "gbk"
	// GB18030 允许双字节及四字节编码。
	GB18030 Encoding = "gb18030"
)

// Kind 指定列的解释方式，零值保留原值。
type Kind string

const (
	// Text 只接受文本，不为数字单元格推测前导零。
	Text Kind = "text"
	// Date 接受 YYYY-MM-DD 或工作簿中的整日序列数。
	Date Kind = "date"
	// Number 将十进制数按 model.Decimal 校验，无隐式舍入。
	Number Kind = "number"
)

// Column 指定必需的原始表头和类型。空单元格不做类型转换。
type Column struct {
	Name string
	Kind Kind
}

// Limits 各项为零时使用默认上限，调用方可以调低。
type Limits struct {
	InputBytes    int64 // 输入字节，默认 16 MiB。
	ExpandedBytes int64 // 所选 ZIP 成员与 XLSX 部件累计展开，默认 32 MiB。
	ValueBytes    int64 // 数据格解码后的 UTF-8 字节总数，含重复引用，默认 64 MiB。
	Rows          int   // 数据记录条数，默认 100000。
	Columns       int   // 源表列数，默认 1024。
	Cells         int   // 源表数据行按表宽计数，默认 500000。
}

const (
	maxInput      = 16 << 20
	maxExpanded   = 32 << 20
	maxValueBytes = 64 << 20
	maxRows       = 100_000
	maxColumns    = 1024
	maxCells      = 500_000
)

// Options 配置一次读取。列名、成员名和工作表名均精确匹配。
type Options struct {
	Format   Format
	Member   string   // 非空表示输入为 ZIP，只读取这个相对路径的文件。
	Sheet    string   // 多工作表时必填。
	Encoding Encoding // 仅 CSV 可设，默认 UTF8。
	Columns  []Column // 按声明顺序投影。留空则按源表顺序保留所有列。
	Limits   Limits
}

// Cell 记录一格的来源及归一化文本。Raw 是解码后的值，不包含引号和显示格式。
type Cell struct {
	Column int // 源表列号，从 1 开始。
	Raw    string
	Text   string
	Blank  bool
}

// Row 是一个已经完整解析的记录。Number 是原表行号或 CSV 记录起始物理行号。
type Row struct {
	Number int
	Cells  []Cell
}

// Result 只表示指定表格的读取完整性。Header 和 Cells 均按输出顺序排列。
type Result struct {
	Format       Format
	Member       string
	Sheet        string
	Header       []string
	Rows         []Row
	Completeness model.Completeness
}

var (
	// ErrLimit 表示超出读取或展开预算。
	ErrLimit = errors.New("table limit exceeded")
	// ErrMember 表示指定的 ZIP 成员缺失或不唯一。
	ErrMember = errors.New("missing or ambiguous archive member")
	// ErrSheet 表示选择不到唯一工作表。
	ErrSheet = errors.New("missing or ambiguous sheet")
	// ErrEncoding 表示未知编码或无效字符。
	ErrEncoding = errors.New("invalid table encoding")
	// ErrHeader 表示表头为空、重名或缺少指定列。
	ErrHeader = errors.New("invalid or missing header")
	// ErrWidth 表示记录宽度与表头不一致。
	ErrWidth = errors.New("unexpected row width")
	// ErrFormat 表示文件结构不合法。
	ErrFormat = errors.New("invalid table format")
	// ErrCell 表示单元格不符合声明的类型或格式。
	ErrCell = errors.New("invalid cell")
)

// Error 给出失败的源表坐标。0 表示该坐标不可确定。Name 仅在缺少所需列时填写。
// Member、Part、Sheet、Name 可能含私有信息，错误文本不自动打印这些字段。
type Error struct {
	Member, Part, Sheet, Name string `json:"-"`
	Row, Column               int
	cause                     *model.QueryError
}

// Error 只显示行列号及公共错误分类。
func (e *Error) Error() string {
	return fmt.Sprintf("table row %d column %d: %v", e.Row, e.Column, e.cause)
}

// GoString 避免调试输出展开原始内容。
func (e *Error) GoString() string { return e.Error() }

// Unwrap 保留 errors.Is/As 对分类和底层原因的判断。
func (e *Error) Unwrap() error { return e.cause }

type parser struct {
	opts         Options
	headerless   bool
	out          Result
	pos          Error
	remaining    int64
	valueBytes   int64
	width, cells int
	index        []int
	date1904     bool
}

// Read 从 r 当前游标开始读取一张带表头的表，不关闭 r，也不保留 r。
// 只有 err == nil 才能使用完整结果。部分成功时 Rows 仅包含已确认的整行。
func Read(r io.Reader, opts Options) (Result, error) {
	return read(r, opts, false)
}

// ReadRows 读取无表头表格，首行也计入数据预算。Columns 必须为空。
// Header 为空，各行保留实际宽度，调用方按文件协议校验行型和字段。
// 空表返回零行。其余读取限制、错误坐标与 Read 相同。
func ReadRows(r io.Reader, opts Options) (Result, error) {
	return read(r, opts, true)
}

func read(r io.Reader, opts Options, headerless bool) (Result, error) {
	p := parser{opts: opts, headerless: headerless, out: Result{Format: opts.Format, Member: opts.Member, Sheet: opts.Sheet},
		pos: Error{Member: opts.Member, Sheet: opts.Sheet}}
	err := p.read(r)
	if err == nil && !headerless && p.width == 0 {
		err = ErrHeader
	}
	if err == nil {
		p.out.Completeness = model.Complete
		return p.out, nil
	}
	kind := model.ErrParse
	switch {
	case errors.Is(err, model.ErrInvalidRequest):
		kind = model.ErrInvalidRequest
	case errors.Is(err, model.ErrUnsupported):
		kind = model.ErrUnsupported
	case errors.Is(err, model.ErrTransport):
		kind = model.ErrTransport
	}
	p.out.Completeness = model.Failed
	p.pos.cause = model.NewError(kind, err)
	if len(p.out.Rows) > 0 {
		p.out.Completeness = model.Partial
		p.pos.cause = model.NewError(model.ErrPartial, p.pos.cause)
	}
	return p.out, &p.pos
}

func (p *parser) configure() error {
	o := &p.opts
	if p.headerless && len(o.Columns) != 0 {
		return model.ErrInvalidRequest
	}
	l := &o.Limits
	l.InputBytes = cmp.Or(l.InputBytes, maxInput)
	l.ExpandedBytes = cmp.Or(l.ExpandedBytes, maxExpanded)
	l.ValueBytes = cmp.Or(l.ValueBytes, maxValueBytes)
	l.Rows = cmp.Or(l.Rows, maxRows)
	l.Columns = cmp.Or(l.Columns, maxColumns)
	l.Cells = cmp.Or(l.Cells, maxCells)
	if l.InputBytes < 1 || l.InputBytes > maxInput || l.ExpandedBytes < 1 || l.ExpandedBytes > maxExpanded ||
		l.ValueBytes < 1 || l.ValueBytes > maxValueBytes || l.Rows < 1 || l.Rows > maxRows ||
		l.Columns < 1 || l.Columns > maxColumns || l.Cells < 1 || l.Cells > maxCells ||
		len(o.Columns) > l.Columns || o.Member != "" && (!fs.ValidPath(o.Member) || o.Member == "." || strings.ContainsAny(o.Member, "\\\x00")) {
		return model.ErrInvalidRequest
	}
	p.remaining = l.ExpandedBytes
	switch o.Format {
	case CSV:
		if o.Sheet != "" {
			return model.ErrInvalidRequest
		}
		o.Encoding = cmp.Or(o.Encoding, UTF8)
		if o.Encoding != UTF8 && o.Encoding != GBK && o.Encoding != GB18030 {
			return errors.Join(model.ErrUnsupported, ErrEncoding)
		}
	case XLS, XLSX:
		if o.Encoding != "" {
			return model.ErrInvalidRequest
		}
	default:
		return model.ErrUnsupported
	}
	seen := make(map[string]bool)
	for _, c := range o.Columns {
		if c.Name == "" || !utf8.ValidString(c.Name) || seen[c.Name] || c.Kind != "" && c.Kind != Text && c.Kind != Number && c.Kind != Date {
			return model.ErrInvalidRequest
		}
		seen[c.Name] = true
	}
	return nil
}

func (p *parser) read(r io.Reader) error {
	if r == nil {
		return model.ErrInvalidRequest
	}
	if err := p.configure(); err != nil {
		return err
	}
	b, err := bounded(r, p.opts.Limits.InputBytes)
	if err != nil {
		if !errors.Is(err, ErrLimit) {
			err = model.NewError(model.ErrTransport, err)
		}
		// 原始 CSV 含换行终止的完整记录仍可确认。损坏容器不能证明成员可靠。
		if p.opts.Format == CSV && p.opts.Member == "" {
			if n := bytes.LastIndexByte(b, '\n') + 1; n > 0 {
				if parseErr := p.csv(b[:n]); parseErr != nil {
					return errors.Join(err, parseErr)
				}
			}
			p.pos.Row, p.pos.Column = bytes.Count(b, []byte{'\n'})+1, 0
		}
		return err
	}
	if p.opts.Member != "" {
		z, err := openArchive(b)
		if err != nil {
			return err
		}
		b, err = p.expand(z, p.opts.Member)
		if err != nil {
			return err
		}
	}
	switch p.opts.Format {
	case CSV:
		return p.csv(b)
	case XLS:
		return p.xls(b)
	default:
		return p.xlsx(b)
	}
}

func bounded(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(&progressReader{Reader: r}, limit+1))
	if int64(len(b)) > limit {
		return b[:limit], errors.Join(ErrLimit, err)
	}
	return b, err
}

// 仅限制字节数无法终止持续返回 (0,nil) 的读取器。
type progressReader struct {
	io.Reader
	empty int
}

func (r *progressReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if n > 0 {
		r.empty = 0
	} else if err == nil {
		r.empty++
		if r.empty >= 100 {
			return 0, io.ErrNoProgress
		}
	}
	return n, err
}

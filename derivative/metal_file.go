package derivative

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// MetalSession 区分整交易日和场次表。夜盘按交易日归属，不取时刻的自然日。
type MetalSession string

const (
	MetalDaily MetalSession = "daily"
	MetalDay   MetalSession = "day"
	MetalNight MetalSession = "night"
)

func (s MetalSession) valid() bool {
	return s == MetalDaily || s == MetalDay || s == MetalNight
}

// MetalReport 是一个交易日及场次的一版资料，可包含多个具体品种。
// Date 是原表声明的交易日。VolumeBasis 同时说明成交量和成交额口径。
type MetalReport struct {
	Date        model.Date
	Session     MetalSession
	Published   model.Publication
	Version     string
	Reference   string
	VolumeBasis Counting
	Excerpt     bool
}

// MetalFile 读取自备表格。固定列名见贵金属文档。Options.Columns 留空，调用方关闭流。
type MetalFile struct {
	MetalReport
	Reader  io.Reader
	Options table.Options
}

// MetalError 定位到自备表的交易日、场次、版本和原始行列，零行列表示整表或未知。
type MetalError struct {
	Date        model.Date
	Session     MetalSession
	Version     string
	Row, Column int
	Err         error
}

// Error 省略单元格、路径与原始报错。
func (e *MetalError) Error() string {
	return fmt.Sprintf("metal report row %d column %d", e.Row, e.Column)
}

// GoString 避免调试输出包含原文。
func (e *MetalError) GoString() string { return e.Error() }

// Unwrap 保留表格、时刻、价格和计量错误。
func (e *MetalError) Unwrap() error { return e.Err }

type metalSheetKey struct {
	date    model.Date
	session MetalSession
}

type metalSheet struct {
	MetalReport
	rows []table.Row
	err  error
}

func (s metalSheet) problem(row, column int, cause error) *MetalError {
	var at *table.Error
	if errors.As(cause, &at) {
		row, column = at.Row, at.Column
	}
	return &MetalError{Date: s.Date, Session: s.Session, Version: s.Version, Row: row, Column: column, Err: cause}
}

// Metals 保留本地表格的独立副本与历史合约目录，可并发读取。
type Metals struct {
	source  string
	catalog *Catalog
	files   map[metalSheetKey][]metalSheet
}

func metalColumns() []table.Column {
	var cols []table.Column
	for i, name := range strings.Fields("合约代码 场次时刻 状态 币种 报价重量 开盘价 最高价 最低价 收盘价 结算价 成交量 成交单位 成交额(元)") {
		col := table.Column{Name: name}
		if i < 5 || i == 11 {
			col.Kind = table.Text
		}
		cols = append(cols, col)
	}
	return cols
}

// ReadMetals 从有权使用的自有文件载入上金所现货和延期资料。
// 同日同场次的不同发布版本整体选择，不能拿后来的某列补早期版本。
func ReadMetals(ctx context.Context, source string, catalog *Catalog, files ...MetalFile) (*Metals, error) {
	if catalog == nil || len(files) == 0 {
		return nil, model.ErrInvalidRequest
	}
	meta := model.Provenance{Source: source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN}}
	if meta.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	if err := checkLocalSource(source); err != nil {
		return nil, err
	}
	b := &Metals{source: source, catalog: catalog, files: make(map[metalSheetKey][]metalSheet)}
	columns := metalColumns()
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.Date.Validate() != nil || !f.Session.valid() || strings.TrimSpace(f.Version) == "" || strings.TrimSpace(f.Reference) == "" || !f.VolumeBasis.valid() || len(f.Options.Columns) > 0 {
			return nil, model.ErrInvalidRequest
		}
		f.Options.Columns = columns
		r, err := table.Read(f.Reader, f.Options)
		s := metalSheet{MetalReport: f.MetalReport, rows: r.Rows, err: err}
		s.Published = clonePublication(s.Published)
		key := metalSheetKey{f.Date, f.Session}
		if !slices.ContainsFunc(b.files[key], func(other metalSheet) bool { return reflect.DeepEqual(s, other) }) {
			b.files[key] = append(b.files[key], s)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *Metals) sheet(date model.Date, session MetalSession, asOf time.Time) (metalSheet, error) {
	all := b.files[metalSheetKey{date, session}]
	times := make([]model.VersionTimes, len(all))
	for i, s := range all {
		times[i] = model.VersionTimes{Effective: date, Published: s.Published}
	}
	i, err := model.LatestKnown(times, asOf)
	if err != nil {
		return metalSheet{}, err
	}
	if i < 0 {
		return metalSheet{}, ErrMetalQuote
	}
	s := all[i]
	if s.err != nil {
		return s, s.problem(0, 0, s.err)
	}
	s.Published = clonePublication(s.Published)
	return s, nil
}

func (s metalSheet) row(ctx context.Context, spec Specification) (table.Row, error) {
	var found table.Row
	for _, r := range s.rows {
		if err := ctx.Err(); err != nil {
			return table.Row{}, err
		}
		code := r.Cells[0].Text
		if code != spec.ID.Code && !slices.Contains(spec.Aliases, code) {
			continue
		}
		if found.Number != 0 && !slices.Equal(found.Cells, r.Cells) {
			return table.Row{}, s.problem(r.Number, r.Cells[0].Column, model.ErrVersionConflict)
		}
		found = r
	}
	if found.Number == 0 {
		return table.Row{}, s.problem(0, 0, ErrMetalQuote)
	}
	return found, nil
}

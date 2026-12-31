// Package sh1 从用户自备的 CIIS 上海 Level-1 Day 文件只读查询沪市主板 A 股日线。
package sh1

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Source 是本地 SH1 Day 文件的内置来源名。
const Source = builtin.SH1

// Input 指定一份本人有权用于研究的 SH1 未复权日线文件。Day 由文件说明独立确认。
// XLSX 无表头，CSV 首行为版本和清洗时间。Member 和 Sheet 按 table 的规则选择。
type Input struct {
	Reader        io.Reader
	Format        table.Format
	Day           model.Date
	Member, Sheet string
	Limits        table.Limits
}

// Version 返回支持的 SH1 布局和日期标识。格式或日期无效时返回空字符串。
// 它不是文件摘要，也不证明该日期实际存在行情。
func Version(format table.Format, day model.Date) string {
	if day.Validate() != nil {
		return ""
	}
	d := strings.ReplaceAll(string(day), "-", "")
	switch format {
	case table.XLSX:
		return "sh1-day-xlsx-15-" + d
	case table.CSV:
		return "sh1-day-csv-v1-15-" + d
	}
	return ""
}

// File 与注册它的客户端共用同一个只读快照。可并发查询。
type File struct {
	client  *guanchao.Client
	day     model.Date
	version string
	load    func() snapshot
}

// Version 返回注册时的布局和日期标识。文件内容仍要在读取时校验。
func (f *File) Version() string { return f.version }

var (
	// ErrEmpty 表示没有一行数据。
	ErrEmpty = errors.New("empty SH1 day table")
	// ErrLayout 表示输入格式、版本或行宽不符合 SH1 Day 协议。
	ErrLayout = errors.New("unsupported SH1 day layout")
	// ErrPostMarket 表示盘后有量额，尚不能按普通主盘日线与其他来源比较。
	ErrPostMarket = errors.New("nonzero SH1 after-market fields")
)

// Location 记录源表行列号（从 1 开始，未知为 0）和字段名。
type Location struct {
	Row, Column int
	Field       string
	kind        model.ErrorKind
	cause       error
}

// Error 仅显示位置与字段，不展开数据、文件名和原始错误。
func (e *Location) Error() string {
	return fmt.Sprintf("sh1 row=%d column=%d field=%s", e.Row, e.Column, e.Field)
}

// GoString 避免打印底层错误内容。
func (e *Location) GoString() string { return e.Error() }

// Unwrap 保留行错误和底层格式错误的判断能力。
func (e *Location) Unwrap() error { return e.cause }

func (e Location) err() *model.QueryError {
	// 每次交付独立的定位对象，避免调用方修改已缓存的坐标。
	if at, ok := e.cause.(*table.Error); ok {
		cp := *at
		e.cause = &cp
	}
	return model.NewError(e.kind, &e)
}

// Register 注册单日日线端点，不立即读取。第一次通过准入且代码受支持的查询才消费流。
// 读取和建索引只执行一次，错误也会保留。调用方负责流的截止时间和关闭。
func Register(c *guanchao.Client, in Input) (*File, error) {
	if in.Reader == nil || in.Day.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	version := Version(in.Format, in.Day)
	if version == "" {
		return nil, model.NewError(model.ErrUnsupported, ErrLayout)
	}
	f := &File{client: c, day: in.Day, version: version}
	f.load = sync.OnceValue(func() snapshot { return read(in, version) })
	scope := guanchao.Scope{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock,
		Granularity: "day", Dates: &model.DateRange{Start: in.Day, End: in.Day}}
	if err := guanchao.Register(c, stock.DailyEndpoint(), Source, model.MethodFile, []guanchao.Scope{scope}, builtin.Bind(Source, model.MethodFile, f.fetch)); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *File) lookup(ctx context.Context, id model.InstrumentID) ([]entry, []Location, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if !ashare.InShanghaiMainBoard(id) {
		return nil, nil, model.ErrNotCovered
	}
	s := f.load()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	rows := s.byCode[id.Code]
	if len(rows) == 0 && len(s.issues) == 0 {
		return nil, nil, model.ErrNotCovered
	}
	return rows, s.issues, nil
}

// Rows 按源表顺序返回该标的全部等宽原行（含重复、坏值和非零盘后记录）。
// 必须同时检查错误。部分原行可能无法转换成日线。用途经注册时的客户端重新校验。
func (f *File) Rows(ctx context.Context, use admission.Use, id model.InstrumentID) ([]Row, error) {
	if f == nil || f.client == nil {
		return nil, model.ErrInvalidRequest
	}
	q := stock.DailyRequest{ID: id, Dates: model.DateRange{Start: f.day, End: f.day}}
	sel := guanchao.Selection{Source: Source, Method: model.MethodFile, Use: use}
	if err := guanchao.Check(f.client, stock.DailyEndpoint(), sel, q); err != nil {
		return nil, err
	}
	entries, issues, err := f.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	var failures []error
	for _, issue := range issues {
		failures = append(failures, issue.err())
	}
	rows := make([]Row, 0, len(entries))
	for _, e := range entries {
		if e.bad != nil {
			failures = append(failures, e.bad.err())
		}
		if e.row.Number != 0 {
			rows = append(rows, e.row)
		}
	}
	return rows, errors.Join(failures...)
}

func (f *File) fetch(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	var page guanchao.Page[stock.DailyInput]
	if cursor != "" {
		return page, model.ErrInvalidRequest
	}
	r := &page.Result
	r.Meta = model.Provenance{Source: Source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &q.Dates}}
	entries, issues, err := f.lookup(ctx, q.ID)
	if errors.Is(err, model.ErrNotCovered) {
		r.Completeness = model.NotCovered
		return page, nil
	}
	if err != nil {
		return page, err
	}
	fail := func(at Location) {
		r.Failures = append(r.Failures, model.Failure{Instrument: &q.ID, Object: at.Field, Coverage: r.Meta.Coverage, Err: at.err()})
	}
	for _, issue := range issues {
		fail(issue)
	}
	for _, e := range entries {
		switch {
		case e.bad != nil:
			fail(*e.bad)
		case e.row.PostVolume.Sign() != 0:
			fail(Location{e.row.Number, 11, "post_volume", model.ErrUnsupported, ErrPostMarket})
		case e.row.PostAmount.Sign() != 0:
			fail(Location{e.row.Number, 12, "post_amount", model.ErrUnsupported, ErrPostMarket})
		default:
			r.Records = append(r.Records, model.Record[stock.DailyInput]{Value: e.daily()})
		}
	}
	r.Completeness = model.Complete
	if len(r.Failures) > 0 {
		r.Completeness = model.Partial
		if len(r.Records) == 0 {
			r.Completeness = model.Failed
		}
	}
	return page, nil
}

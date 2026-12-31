// Package sh2 只读用户有权核对的沪市 Level-2 成交文件，不下载、订阅或分发原件。
package sh2

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Source 是本机 SH2 文件的保留来源。
const Source = "sh2"

// Layout 区分交易阶段及消息结构。合并文件仍按单笔成交读取。
type Layout string

const (
	// Tick 对应包含 BizIndex 与 SendingTime 的旧版竞价成交。
	Tick Layout = "Tick"
	// FpTradeTick 仅含科创板盘后固定价格成交。
	FpTradeTick Layout = "FpTradeTick"
	// StockTick 由逐笔合并消息中选出 Type=T 的成交。
	StockTick Layout = "StockTick"
)

// Input 描述单日无表头 XLSX 或 UTF-8 CSV。文件及交易日须预先核实。
type Input struct {
	Reader        io.Reader
	Format        table.Format
	Layout        Layout
	Day           model.Date
	Member, Sheet string
	Limits        table.Limits
}

// Stream 是一个证券在一条来源通道内的序列。不能按同秒、行号或委托编号标识成交。
type Stream struct {
	ID      model.InstrumentID
	Channel uint64
}

// Counts 给出文件内实际读取的行数。Excluded 是超出沪市 A 股候选范围的成交。
// Other 是已识别的非成交消息。不能用这些数字证明交易日覆盖。
type Counts struct{ Rows, Trades, Other, Excluded, Invalid int }

// Issue 将错误定位到数据行与字段，不回显原文。行号从 1 起。
type Issue struct {
	Row   int
	Field string
	cause error
}

func (i Issue) Error() string { return fmt.Sprintf("sh2 row=%d field=%s", i.Row, i.Field) }
func (i Issue) Unwrap() error { return i.cause }

var (
	// ErrLayout 表示布局、版本生效日或行宽不匹配。
	ErrLayout = errors.New("sh2: unsupported layout")
	// ErrUnconfirmed 表示没有独立确认该通道在所选时段的覆盖情况。
	ErrUnconfirmed = errors.New("sh2: coverage unconfirmed")
)

// File 是按证券和通道分类的私有内存快照。
type File struct {
	day       model.Date
	layout    Layout
	digest    string
	collected model.Instant
	records   map[Stream][]entry
	issues    []issue
	counts    Counts
}

type entry struct {
	detail   stock.TradeDetail
	quantity model.Decimal
}
type issue struct {
	Issue
	stream Stream
	at     time.Time
}

// Counts 返回文件读取统计，含已排除的消息。
func (f *File) Counts() Counts { return f.counts }

// Streams 按代码、通道列出至少有一条可读成交的候选序列。实际身份与币种仍须确认。
func (f *File) Streams() []Stream {
	out := slices.Collect(maps.Keys(f.records))
	slices.SortFunc(out, func(a, b Stream) int {
		if n := cmp.Compare(a.ID.Code, b.ID.Code); n != 0 {
			return n
		}
		return cmp.Compare(a.Channel, b.Channel)
	})
	return out
}

// Read 先检查本人非商业研究用途，再读取一份表。格式损坏、超限或无效版本不交付截断表。
// 行错误保留位置并返回部分结果，File.Client 的查询同样会报告影响所选通道的错误。
func Read(ctx context.Context, use admission.Use, in Input) (*File, error) {
	path := admission.Path{Source: Source, Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Capability: "stock.trade_details", Granularity: "trade_detail", Mode: admission.File}
	if _, err := admission.Builtin().Check(path, use); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Reader == nil || in.Day.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	shape, ok := shapes[in.Layout]
	if !ok || in.Day < shape.start || shape.end != "" && in.Day > shape.end || in.Format != table.XLSX && in.Format != table.CSV {
		return nil, model.NewError(model.ErrUnsupported, ErrLayout)
	}
	h := sha256.New()
	rows, err := table.ReadRows(io.TeeReader(in.Reader, h), table.Options{Format: in.Format, Member: in.Member, Sheet: in.Sheet, Limits: in.Limits})
	if err != nil {
		return nil, err
	}
	collected, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	f := &File{day: in.Day, layout: in.Layout, records: make(map[Stream][]entry), collected: collected, digest: fmt.Sprintf("%x", h.Sum(nil))}
	// 同一容器字节可选不同成员或工作表，版本也要区分。
	f.digest += fmt.Sprintf("/%q/%q", in.Member, in.Sheet)
	for _, row := range rows.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f.counts.Rows++
		f.add(shape, row)
	}
	if len(f.issues) > 0 {
		errs := make([]error, len(f.issues))
		for i, v := range f.issues {
			errs[i] = v.Issue
		}
		if len(f.records) == 0 {
			return nil, model.NewError(model.ErrData, errors.Join(errs...))
		}
		return f, model.NewError(model.ErrPartial, errors.Join(errs...))
	}
	if len(f.records) == 0 {
		return f, model.ErrNotCovered
	}
	return f, nil
}

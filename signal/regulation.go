package signal

import (
	"context"
	"io"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// RegulationFile 是已获权的交易所正式公开资料索引。每份只含某个场所的事件或一种名单。
// 事件 Dates 按触发日，名单 Dates 按能够复核的业务日，均为闭区间。
// Complete 须确认截至 Collected 的范围和版本均完整。摘录、缺页或仅最新状态时保持 false。
type RegulationFile struct {
	Venue               model.Venue
	Dates               model.DateRange
	Collected           model.Instant
	Complete, Truncated bool
	Events              []MoveEvent
	Kind                WatchKind `json:",omitempty"`
	Entries             WatchList
}

// RegulationIndex 分开读取原报事件与正式名单，只查询获准文件，不访问原件链接。
type RegulationIndex struct {
	file   RegulationFile
	source string
}

// ReadRegulation 读取单份 JSON。拒绝其他发布主体、混合名单及不符场所的证券。
// 仍须由持有人确认原件、版本和使用权限，发布者文字本身不能证明真实性。
func ReadRegulation(input io.Reader) (*RegulationIndex, error) {
	if input == nil {
		return nil, model.ErrInvalidRequest
	}
	raw, err := io.ReadAll(input)
	var f RegulationFile
	if err != nil || !utf8.Valid(raw) || strictjson.Decode(raw, &f) != nil {
		return nil, model.ErrParse
	}
	if f.Dates.Validate() != nil || f.Collected.Time().IsZero() || f.Truncated && f.Complete {
		return nil, model.ErrData
	}
	var source, publisher string
	switch f.Venue {
	case model.VenueXSHG:
		source, publisher = "sse", "上海证券交易所"
	case model.VenueXSHE:
		source, publisher = "szse", "深圳证券交易所"
	case model.VenueBJSE:
		source, publisher = "bse", "北京证券交易所"
	default:
		return nil, model.ErrUnsupported
	}
	valid := func(o content.Origin) bool {
		if o.ID.Namespace != source || o.Publisher != publisher || o.Validate() != nil {
			return false
		}
		visible, err := o.VisibleAt(f.Collected.Time())
		return visible || err != nil // 同日或公开时间未知，查询时仍需明确报告缺口。
	}
	if f.Kind == "" {
		if f.Events == nil || f.Entries != nil {
			return nil, model.ErrData
		}
		for _, e := range f.Events {
			if !e.Stock.valid() || e.Stock.Instrument.Venue != f.Venue || e.Day.Validate() != nil || !f.Dates.Contains(e.Day) || !valid(e.Origin) {
				return nil, model.ErrData
			}
		}
	} else {
		if f.Kind != WatchPriority && f.Kind != WatchRisk || f.Entries == nil || f.Events != nil {
			return nil, model.ErrData
		}
		for _, e := range f.Entries {
			if !e.Stock.valid() || e.Stock.Instrument.Venue != f.Venue || e.Kind != f.Kind || !valid(e.Origin) ||
				e.Release != nil && (!valid(e.Release.Origin) || e.Release.Origin.ID == e.Origin.ID) {
				return nil, model.ErrData
			}
		}
	}
	return &RegulationIndex{file: f, source: source}, nil
}

func regulationResult[T any](idx *RegulationIndex, dates model.DateRange, asOf time.Time, records []T, uncertain bool) (model.Result[T], error) {
	f := idx.file
	cov := model.Coverage{Market: model.MarketCN, Dates: &dates}
	out := model.Result[T]{Meta: model.Provenance{Source: idx.source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: cov, Collected: &f.Collected}, Completeness: model.Complete}
	if f.Dates.Start > dates.End || f.Dates.End < dates.Start {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	for _, r := range records {
		out.Records = append(out.Records, model.Record[T]{Value: r})
	}
	fail := func(label string, kind model.ErrorKind, cause error) {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Object: label, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	switch {
	case f.Truncated:
		fail("file", model.ErrNotCovered, guanchao.ErrTruncated)
	case !f.Complete || asOf.After(f.Collected.Time()) || !f.Dates.Contains(dates.Start) || !f.Dates.Contains(dates.End):
		fail("coverage", model.ErrNotCovered, nil)
	}
	if uncertain {
		fail("dates", model.ErrNotCovered, model.ErrTimeUncertain)
	}
	return out, out.Err()
}

// Events 按成交涉及的证券查交易所披露的异常交易事件，不由本地规则或供应商分类生成。
func (idx *RegulationIndex) Events(ctx context.Context, q MoveQuery) (model.Result[MoveEvent], error) {
	if idx == nil || !q.valid() {
		return model.Result[MoveEvent]{}, model.ErrInvalidRequest
	}
	if idx.file.Kind != "" || q.Stock.Instrument.Venue != idx.file.Venue {
		return model.Result[MoveEvent]{}, model.ErrUnsupported
	}
	src := MoveSource{Namespace: idx.source, Events: idx.file.Events}
	out, err := src.lookup(ctx, q, true)
	if err != nil {
		return model.Result[MoveEvent]{}, err
	}
	return regulationResult(idx, q.Dates, q.AsOf, out.Details, out.Count.Unknown != 0)
}

// Watch 按有效日及公告可见时间读取指定名单。独立解除只对被引用项目生效。
// 未核实有效区间的记录仍会返回，不作为有效名单项。
func (idx *RegulationIndex) Watch(ctx context.Context, q WatchQuery) (model.Result[WatchDetail], error) {
	if idx == nil || q.Kind == "" {
		return model.Result[WatchDetail]{}, model.ErrInvalidRequest
	}
	if q.Kind != idx.file.Kind || q.Stock != nil && q.Stock.Instrument.Venue != idx.file.Venue {
		return model.Result[WatchDetail]{}, model.ErrUnsupported
	}
	out, err := idx.file.Entries.lookup(ctx, q, true)
	if err != nil {
		return model.Result[WatchDetail]{}, err
	}
	return regulationResult(idx, model.DateRange{Start: q.Day, End: q.Day}, q.AsOf, out.Details, out.Unknown)
}

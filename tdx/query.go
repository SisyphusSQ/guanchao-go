package tdx

import (
	"context"
	"errors"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Request 选择一个标的与交易日期闭区间。查询单日时两端相等。
type Request struct {
	ID    model.InstrumentID
	Dates model.DateRange
}

func scope(id model.InstrumentID) guanchao.Scope {
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day"}
}

var file = guanchao.NewEndpoint[Request, Record]("file.tdx", func(q Request) (guanchao.Scope, error) {
	if prefix(q.ID) == "" {
		return guanchao.Scope{}, model.ErrInvalidInstrumentID
	}
	s := scope(q.ID)
	s.Dates = &q.Dates
	return s, nil
})

func selection(use admission.Use) guanchao.Selection {
	return guanchao.Selection{Source: Source, Method: model.MethodFile, Use: use}
}

// Check 在打开文件前根据内置清单预检该证券的读档与日线用途。
// 成功只代表通过准入，实际请求还须满足客户端的限制和具体文件约束。
func Check(id model.InstrumentID, use admission.Use) error {
	if prefix(id) == "" {
		return model.ErrInvalidRequest
	}
	for _, capability := range []string{"file.tdx", "stock.daily"} {
		_, err := admission.Builtin().Check(admission.Path{
			Source: Source, Mode: admission.File, Capability: capability, Market: id.Market,
			Venue: id.Venue, Asset: id.Asset, Granularity: "day",
		}, use)
		if err != nil {
			kind := model.ErrUnsupported
			if errors.Is(err, admission.ErrConditions) {
				kind = model.ErrUnauthorized
			}
			return model.NewError(kind, err)
		}
	}
	return nil
}

// Register 绑定内置文件和日线端点，复制选择清单，不读流、不取得所有权。
// 首次读取前仍核验两个端点的准入。调用方负责在所有查询结束后关闭 Reader。
func Register(c *guanchao.Client, in Input) error {
	if err := in.validate(); err != nil {
		return err
	}
	in.Members = slices.Clone(in.Members)
	var scopes []guanchao.Scope
	for _, m := range in.Members {
		s := scope(m.ID)
		if !slices.Contains(scopes, s) {
			scopes = append(scopes, s)
		}
	}
	if err := guanchao.Register(c, file, Source, model.MethodFile, scopes, builtin.Bind(Source, model.MethodFile, in.fetch)); err != nil {
		return err
	}
	daily := func(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
		if cursor != "" {
			return guanchao.Page[stock.DailyInput]{}, model.ErrInvalidRequest
		}
		r, err := guanchao.Query(ctx, c, file, selection(in.Use), Request{ID: q.ID, Dates: q.Dates})
		if r.Completeness == "" {
			return guanchao.Page[stock.DailyInput]{}, err
		}
		// 单页完整性与失败项已在原结果中。交给外层 Query 汇总一次。
		return dailyPage(r), nil
	}
	return guanchao.Register(c, stock.DailyEndpoint(), Source, model.MethodFile, scopes, builtin.Bind(Source, model.MethodFile, daily))
}

// Read 按物理顺序读取指定成员，保留同日重复、原始位型和坏记录位置。
// 需分别对每个选定成员调用。排序、归并、换算和交易日核对使用 stock.QueryDaily。
func Read(ctx context.Context, c *guanchao.Client, use admission.Use, q Request) (model.Result[Record], error) {
	if err := guanchao.Check(c, stock.DailyEndpoint(), selection(use), stock.DailyRequest{ID: q.ID, Dates: q.Dates}); err != nil {
		return model.Result[Record]{}, err
	}
	return guanchao.Query(ctx, c, file, selection(use), q)
}

func dailyPage(r model.Result[Record]) guanchao.Page[stock.DailyInput] {
	out := model.Result[stock.DailyInput]{Meta: r.Meta, Completeness: r.Completeness, Failures: r.Failures}
	out.Records = make([]model.Record[stock.DailyInput], len(r.Records))
	for i, v := range r.Records {
		out.Records[i] = model.Record[stock.DailyInput]{Value: v.Value.Input}
	}
	return guanchao.Page[stock.DailyInput]{Result: out}
}

func (in Input) fetch(ctx context.Context, q Request, cursor string) (guanchao.Page[Record], error) {
	if cursor != "" {
		return guanchao.Page[Record]{}, model.ErrInvalidRequest
	}
	r := model.Result[Record]{
		Meta: model.Provenance{Source: Source, Method: model.MethodFile, Origin: model.OriginRaw,
			Precision: model.PrecisionDate, Coverage: coverage(q.Dates)},
		Completeness: model.NotCovered,
	}
	i := slices.IndexFunc(in.Members, func(m Member) bool { return m.ID == q.ID })
	if i < 0 {
		return guanchao.Page[Record]{Result: r}, nil
	}
	m := in.Members[i]
	dates := model.DateRange{Start: max(q.Dates.Start, m.Dates.Start), End: min(q.Dates.End, m.Dates.End)}
	if dates.Start > dates.End {
		return guanchao.Page[Record]{Result: r}, nil
	}
	content, err := in.content(ctx, m)
	if err := ctx.Err(); err != nil {
		return guanchao.Page[Record]{}, err
	}
	if errors.Is(err, errMissingMember) {
		return guanchao.Page[Record]{Result: r}, nil
	}
	if err != nil {
		kind := model.ErrParse
		if errors.Is(err, ErrLayout) {
			kind = model.ErrUnsupported
		}
		r.Completeness = model.Failed
		r.Failures = []model.Failure{{Instrument: &q.ID, Object: "member", Coverage: coverage(q.Dates), Err: located(i+1, "member", kind, err)}}
		return guanchao.Page[Record]{Result: r}, nil
	}
	r.Meta.Coverage = coverage(dates)
	if q.Dates.Start < dates.Start {
		end, _ := dates.Start.AddDays(-1)
		r.Failures = append(r.Failures, missing(q.ID, q.Dates.Start, end))
	}
	if dates.End < q.Dates.End {
		start, _ := dates.End.AddDays(1)
		r.Failures = append(r.Failures, missing(q.ID, start, q.Dates.End))
	}
	missingRanges := len(r.Failures)
	if err := decode(ctx, &r, m, i+1, in.Version, content); err != nil {
		return guanchao.Page[Record]{}, err
	}
	r.Completeness = model.Complete
	if len(r.Failures) > 0 {
		r.Completeness = model.Partial
		if len(r.Records) == 0 && len(r.Failures) > missingRanges {
			r.Completeness = model.Failed
		}
	}
	return guanchao.Page[Record]{Result: r}, nil
}

func coverage(dates model.DateRange) model.Coverage {
	return model.Coverage{Market: model.MarketCN, Dates: &dates}
}

func missing(id model.InstrumentID, start, end model.Date) model.Failure {
	return model.Failure{Instrument: &id, Object: "coverage", Coverage: coverage(model.DateRange{Start: start, End: end}), Err: model.NewError(model.ErrNotCovered, nil)}
}

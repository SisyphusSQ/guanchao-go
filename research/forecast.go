package research

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
)

// Rating 逐项保留原评级体系及版本、评级词、调整方向。空串表示该项未知。
type Rating struct {
	System string
	Label  string
	Change string
}

// Estimate 是一个财年的每股盈利预测。FiscalYear 为财年首尾日，Basis 标明
// 基本、稀释、是否调整等口径。EPS 按每股货币主单位表示，缺数须带缺失原因。
type Estimate struct {
	FiscalYear model.DateRange
	Basis      string
	EPS        model.Value
	Change     string
}

// Forecast 是一版研报对一只股票的判断。评级和目标价可以独立于各财年的预测存在。
// Report 指向原版元数据，Stock 为报告当日的证券标识，TargetHorizon 保留原期限。
type Forecast struct {
	Report        Ref
	Stock         model.InstrumentID
	Rating        Rating
	TargetPrice   *model.Value
	TargetChange  string
	TargetHorizon string
	Estimates     []Estimate
}

// ForecastItem 带回可见版本的发布依据、机构、作者和当时可确认的证券身份。
type ForecastItem struct {
	Forecast
	Metadata Item
	Security security.ID
}

// ForecastQuery 按个股目录、稳定证券身份、报告发布日和截止时点查全部可见版。
// Reports.PageSize 须为零。FiscalYear 不为空时只返回对应财年且裁去其他年度。
type ForecastQuery struct {
	Reports    Query
	FiscalYear *model.DateRange
}

func (q ForecastQuery) describe() (guanchao.Scope, error) {
	r := q.Reports
	if r.Catalog.Kind != Stock || r.Security == "" || r.PageSize != 0 || q.FiscalYear != nil && q.FiscalYear.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return describe(r)
}

// Forecasts 只读保存用户有权使用的机构预测，查询不补录其他研报或财报。
type Forecasts struct {
	source string
	index  *Index
	rows   map[Catalog][]Forecast
}

type estimateKey struct {
	year     model.DateRange
	basis    string
	currency model.Currency
}

func (e Estimate) key() estimateKey {
	return estimateKey{e.FiscalYear, e.Basis, e.EPS.Currency}
}

func perShare(v model.Value) error {
	if v.Unit != model.UnitCurrency {
		return model.ErrUnitMismatch
	}
	return v.Validate()
}

func (e Estimate) validate() error {
	if err := e.FiscalYear.Validate(); err != nil {
		return err
	}
	return perShare(e.EPS)
}

func (f Forecast) validate(idx *Index) error {
	report, ok := idx.reports[f.Report]
	if !ok {
		return model.ErrNotCovered
	}
	if f.Report.Kind != Stock || !slices.Contains(report.Stocks, f.Stock) {
		return model.ErrData
	}
	if f.TargetPrice != nil {
		if err := perShare(*f.TargetPrice); err != nil {
			return err
		}
	}
	seen := make(map[estimateKey]bool)
	for _, e := range f.Estimates {
		if err := e.validate(); err != nil {
			return err
		}
		if seen[e.key()] {
			return guanchao.ErrKeyConflict
		}
		seen[e.key()] = true
	}
	return nil
}

func copyPrice(v model.Value) model.Value {
	if v.Number != nil {
		n := *v.Number
		v.Number = &n
	}
	return v
}

func (f Forecast) clone(year *model.DateRange, mean *MeanQuery) Forecast {
	if f.TargetPrice != nil {
		v := copyPrice(*f.TargetPrice)
		f.TargetPrice = &v
	}
	estimates := f.Estimates
	f.Estimates = nil
	for _, e := range estimates {
		if (year == nil || *year == e.FiscalYear) && (mean == nil || mean.Currency == e.EPS.Currency && mean.Basis == e.Basis) {
			e.EPS = copyPrice(e.EPS)
			f.Estimates = append(f.Estimates, e)
		}
	}
	return f
}

// NewForecasts 按研报版本和原始证券核对引用。同版同证券只提供一行，重复输入不增加样本。
func NewForecasts(source string, idx *Index, rows []Forecast) (*Forecasts, error) {
	if idx == nil || len(rows) == 0 || metadata(source, model.MarketCN, nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	out := &Forecasts{source: source, index: idx, rows: make(map[Catalog][]Forecast)}
	type key struct {
		ref   Ref
		stock model.InstrumentID
	}
	seen := make(map[key]Forecast)
	for i, row := range rows {
		if err := row.validate(idx); err != nil {
			return nil, fmt.Errorf("预测第 %d 行: %w", i+1, model.NewError(model.ErrData, err))
		}
		k := key{row.Report, row.Stock}
		if prev, ok := seen[k]; ok {
			if !reflect.DeepEqual(prev, row) {
				return nil, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			continue
		}
		seen[k] = row
		c := Catalog{Market: row.Report.Market, Kind: Stock, Source: row.Report.ID.Namespace}
		out.rows[c] = append(out.rows[c], row.clone(nil, nil))
	}
	return out, nil
}

func rawResult[T any](source string, market model.Market, span model.DateRange) model.Result[T] {
	meta := metadata(source, market, &span)
	meta.Method, meta.Origin = model.MethodCustom, model.OriginRaw
	return model.Result[T]{Meta: meta}
}

// 只对实际提交的记录声明查询结果。没有命中时不能据此断言市场上没有预测。
func resultOf[T any](r model.Result[T]) (model.Result[T], error) {
	switch {
	case len(r.Failures) != 0 && len(r.Records) != 0:
		r.Completeness = model.Partial
	case len(r.Failures) != 0:
		r.Completeness = model.Failed
	case len(r.Records) == 0:
		r.Completeness = model.NotCovered
	default:
		r.Completeness = model.Complete
	}
	return r, r.Err()
}

// Lookup 按输入顺序保留各个可见报告版本，不能用返回顺序推断修订先后。
// 完整性仅针对提交的预测行，研报目录的整体覆盖另查 Index.Search。
func (f *Forecasts) Lookup(ctx context.Context, q ForecastQuery) (model.Result[ForecastItem], error) {
	return f.lookup(ctx, q, nil)
}

func (f *Forecasts) lookup(ctx context.Context, q ForecastQuery, mean *MeanQuery) (model.Result[ForecastItem], error) {
	var empty model.Result[ForecastItem]
	if _, err := q.describe(); err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	p := q.Reports
	out := rawResult[ForecastItem](f.source, p.Catalog.Market, p.Dates)
	for _, row := range f.rows[p.Catalog] {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		report := f.index.reports[row.Report]
		if !p.Dates.Contains(report.Day) {
			continue
		}
		possible, known := p.matches(report)
		if !possible {
			continue
		}
		if mean != nil && row.Rating.System != mean.RatingSystem {
			continue
		}
		selected := row.clone(q.FiscalYear, mean)
		if q.FiscalYear != nil && len(selected.Estimates) == 0 {
			continue
		}
		item, match, err := f.resolve(ctx, row, p, report.Day)
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		if !match && err == nil {
			continue
		}
		if err != nil || !known {
			span := model.DateRange{Start: report.Day, End: report.Day}
			out.Failures = append(out.Failures, model.Failure{Object: p.Catalog.Source, Coverage: model.Coverage{Market: p.Catalog.Market, Dates: &span}, Err: model.NewError(model.ErrNotCovered, err)})
			continue
		}
		entry := ForecastItem{Forecast: selected, Metadata: item, Security: p.Security}
		out.Records = append(out.Records, model.Record[ForecastItem]{Value: entry})
	}
	return resultOf(out)
}

// 已核准引用的报告未到公开时点时静默排除。时间不确定时只对目标证券报缺口。
func (f *Forecasts) resolve(ctx context.Context, row Forecast, q Query, day model.Date) (Item, bool, error) {
	item, err := f.index.Resolve(ctx, row.Report, q.AsOf)
	if len(item.Stocks) > 0 {
		// 同篇提及的其他股票可能缺少映射，只检查本行所指的证券。
		id := item.Securities[slices.Index(item.Stocks, row.Stock)]
		if id != "" {
			return item, id == q.Security, nil
		}
		return Item{}, false, err
	}
	if errors.Is(err, model.ErrTimeUncertain) {
		s := row.Stock
		mapped, cause := f.index.directory.Resolve(ctx, security.Query{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Code: s.Code, Day: day, AsOf: q.AsOf})
		if cause == nil && mapped.ID != q.Security {
			return Item{}, false, nil
		}
	} else if errors.Is(err, model.ErrNotCovered) {
		// NewForecasts 已检查过索引里存在这一版。
		return Item{}, false, nil
	}
	return Item{}, false, err
}

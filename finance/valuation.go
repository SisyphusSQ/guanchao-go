package finance

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ValuationMetric 标识项目，具体口径由来源定义或本地公式给出。
type ValuationMetric string

const (
	MarketCap     ValuationMetric = "market_cap"     // 公司总市值。
	FloatCap      ValuationMetric = "float_cap"      // 所选股份范围的流通市值。
	PE            ValuationMetric = "pe"             // 市盈率。
	PB            ValuationMetric = "pb"             // 市净率。
	PS            ValuationMetric = "ps"             // 市销率。
	PCF           ValuationMetric = "pcf"            // 市现率。
	DividendYield ValuationMetric = "dividend_yield" // 股息率。
)

// ValuationKey 以交易日和计价币种区分同一证券的历史观察。
type ValuationKey struct {
	ID       model.InstrumentID
	Date     model.Date
	Currency model.Currency
}

// ValuationQuery 只读取指定日，不向前找报价。所有项目共用同一可知时点。
type ValuationQuery struct {
	ValuationKey
	AsOf    time.Time
	Metrics []ValuationMetric
}

func (k ValuationKey) validate() error {
	if err := k.ID.Validate(); err != nil {
		return err
	}
	if k.ID.Asset != model.AssetStock {
		return model.ErrInvalidInstrumentID
	}
	switch k.ID.Venue {
	case model.VenueXSHG, model.VenueXSHE, model.VenueBJSE:
	default:
		return model.ErrUnsupported
	}
	if err := k.Date.Validate(); err != nil {
		return err
	}
	return k.Currency.Validate()
}

func (k ValuationKey) dates() model.DateRange {
	return model.DateRange{Start: k.Date, End: k.Date}
}

func (k ValuationKey) provenance(source string) model.Provenance {
	dates := k.dates()
	return model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: k.ID.Market, Dates: &dates}}
}

func (m ValuationMetric) valid() bool {
	switch m {
	case MarketCap, FloatCap, PE, PB, PS, PCF, DividendYield:
		return true
	}
	return false
}

func (q ValuationQuery) describe() (guanchao.Scope, error) {
	if err := q.ValuationKey.validate(); err != nil {
		return guanchao.Scope{}, err
	}
	if q.AsOf.IsZero() || len(q.Metrics) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	day, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil || day < q.Date {
		return guanchao.Scope{}, model.ErrInvalidTime
	}
	seen := make(map[ValuationMetric]bool)
	for _, m := range q.Metrics {
		if !m.valid() || seen[m] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[m] = true
	}
	dates := q.dates()
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &dates}, nil
}

func (k ValuationKey) failure(object string, err error) model.Failure {
	kind := model.ErrData
	switch {
	case errors.Is(err, model.ErrNotCovered), errors.Is(err, model.ErrTimeUncertain), errors.Is(err, ErrMissingLine), errors.Is(err, ErrMissingAmount):
		kind = model.ErrNotCovered
	case errors.Is(err, model.ErrUnsupported):
		kind = model.ErrUnsupported
	}
	dates := k.dates()
	return model.Failure{Instrument: &k.ID, Object: object, Coverage: model.Coverage{Market: k.ID.Market, Dates: &dates}, Err: model.NewError(kind, err)}
}

func finishValuations[T any](out model.Result[T]) (model.Result[T], error) {
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	default:
		out.Completeness = model.Partial
	}
	return out, out.Err()
}

// ReportedValuation 是来源直接公布的一项估值。Definition 说明计算范围、
// 观察期和股本等口径。每版独立记录实际发布日期，不用交易日替代。
type ReportedValuation struct {
	ValuationKey
	Metric     ValuationMetric
	Definition string
	Value      model.Value
	Version    string
	Replaces   string `json:",omitempty"`
	Reference  string
	Published  model.Publication
}

func (v ReportedValuation) clone() ReportedValuation {
	v.Value = *cloneValue(&v.Value)
	v.Published = clonePublication(v.Published)
	return v
}

func (v ReportedValuation) validate() error {
	if err := v.ValuationKey.validate(); err != nil {
		return err
	}
	if !v.Metric.valid() || strings.TrimSpace(v.Definition) == "" || strings.TrimSpace(v.Reference) == "" ||
		strings.TrimSpace(v.Version) == "" || v.Version == v.Replaces {
		return ErrInvalidDisclosure
	}
	if err := v.Value.Validate(); err != nil {
		return err
	}
	switch v.Metric {
	case MarketCap, FloatCap:
		if v.Value.Currency != v.Currency {
			return model.ErrInvalidCurrency
		}
	case DividendYield:
		if _, err := v.Value.Convert(model.UnitRatio, nil); err != nil {
			return err
		}
	default:
		if v.Value.Unit != model.UnitRatio {
			return model.ErrUnitMismatch
		}
	}
	return nil
}

// Valuations 仅索引调用方持有的一个来源、一个口径系列。不同系列分开创建。
type Valuations struct {
	source string
	rows   map[ValuationKey]map[ValuationMetric][]ReportedValuation
}

// NewValuations 建立披露值的逐日版本索引。重复原行只保留一次。
func NewValuations(source string, rows []ReportedValuation) (*Valuations, error) {
	if len(rows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	b := &Valuations{source: source, rows: make(map[ValuationKey]map[ValuationMetric][]ReportedValuation)}
	if err := rows[0].provenance(source).Validate(); err != nil {
		return nil, err
	}
	for i, v := range rows {
		if err := v.validate(); err != nil {
			return nil, fmt.Errorf("valuation %d: %w", i+1, err)
		}
		if b.rows[v.ValuationKey] == nil {
			b.rows[v.ValuationKey] = make(map[ValuationMetric][]ReportedValuation)
		}
		series := b.rows[v.ValuationKey]
		duplicate := false
		for _, prior := range series[v.Metric] {
			if prior.Version == v.Version && reflect.DeepEqual(prior, v) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			series[v.Metric] = append(series[v.Metric], v.clone())
		}
	}
	return b, nil
}

// Lookup 只选择截至 AsOf 已公开的来源版本。来源明确的空值保留原行并报缺。
func (b *Valuations) Lookup(ctx context.Context, q ValuationQuery) (model.Result[ReportedValuation], error) {
	var out model.Result[ReportedValuation]
	if _, err := q.describe(); err != nil {
		return out, model.NewError(model.ErrInvalidRequest, err)
	}
	out.Meta = q.provenance(b.source)
	for _, m := range q.Metrics {
		if err := ctx.Err(); err != nil {
			return model.Result[ReportedValuation]{}, err
		}
		rows := b.rows[q.ValuationKey][m]
		order, err := disclosureOrder(rows, q.AsOf, "", func(v ReportedValuation) (string, string, model.Publication) {
			return v.Version, v.Replaces, v.Published
		})
		if err == nil && len(order) == 0 {
			err = model.ErrNotCovered
		}
		if err == nil {
			row := rows[order[len(order)-1]].clone()
			if err := announcedFor(row.Date, row.Published); err != nil {
				out.Failures = append(out.Failures, q.failure(string(m), err))
				continue
			}
			out.Records = append(out.Records, model.Record[ReportedValuation]{Value: row})
			if row.Value.Number == nil {
				err = ErrMissingAmount
			}
		}
		if err != nil {
			out.Failures = append(out.Failures, q.failure(string(m), err))
		}
	}
	return finishValuations(out)
}

var valuationEndpoint = guanchao.NewEndpoint[ValuationQuery, ReportedValuation]("finance.valuation", ValuationQuery.describe)

// ValuationEndpoint 返回来源直接披露的历史估值端点。
func ValuationEndpoint() *guanchao.Endpoint[ValuationQuery, ReportedValuation] {
	e := *valuationEndpoint
	return &e
}

// Register 只注册已提供资料的市场和场所。不会从本地复算结果补列。
func (b *Valuations) Register(c *guanchao.Client) error {
	return b.RegisterFor(c, guanchao.Local)
}

// RegisterFor 为已获准的环境注册估值原报查询，使用自备资料的来源和场所。
func (b *Valuations) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	seen := make(map[model.Venue]bool)
	for k := range b.rows {
		if !seen[k.ID.Venue] {
			scopes = append(scopes, guanchao.Scope{Market: k.ID.Market, Venue: k.ID.Venue, Asset: k.ID.Asset, Granularity: "day"})
			seen[k.ID.Venue] = true
		}
	}
	return guanchao.RegisterFor(c, ValuationEndpoint(), b.source, model.MethodCustom, scopes, reportProvider[ValuationQuery, ReportedValuation](b.Lookup), env)
}

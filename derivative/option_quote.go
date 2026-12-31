package derivative

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	// ErrOptionSide 表示一个行权价缺失认购或认沽合约。
	ErrOptionSide = fmt.Errorf("missing option side: %w", model.ErrNotCovered)
	// ErrOptionQuote 表示合约存在，但没有该交易日已可用的报价。
	ErrOptionQuote = fmt.Errorf("missing option quote: %w", model.ErrNotCovered)
	// ErrOptionDepth 表示盘口缺少一档或连续多档的价格。
	ErrOptionDepth = fmt.Errorf("incomplete option depth: %w", model.ErrNotCovered)
)

// BookSide 是买方或卖方盘口，独立于合约的认购和认沽方向。
type BookSide string

const (
	Bid BookSide = "bid"
	Ask BookSide = "ask"
)

// DepthGap 描述同一侧缺价的连续档号，包含首尾。
type DepthGap struct {
	Side     BookSide
	From, To int
}

// OptionError 定位到系列、行权价及方向。盘口缺失可继续查 Gap。
type OptionError struct {
	Date   model.Date
	Series OptionSeries
	Strike model.Decimal
	Right  OptionRight
	Gap    *DepthGap
	Err    error
}

// Error 不回显原始来源内容。
func (e *OptionError) Error() string { return "option evidence unavailable" }

// GoString 省略原始诊断。
func (e *OptionError) GoString() string { return e.Error() }

// Unwrap 保留具体失败原因。
func (e *OptionError) Unwrap() error { return e.Err }

// OptionLeg 保存已知的具体合约、盘中原始快照及日表。三者分别可用，不跨版本拼接价格。
// TradingTime 来自原始报价与合约场次，绝不拿日表发布时间替代行情时刻。
type OptionLeg struct {
	CatalogSource   string
	Source          string
	Spec            Specification
	Date            model.Date
	AsOf            time.Time
	Quote           *OptionQuote
	Daily           *OptionDaily
	TradingTime     *model.TradingTime
	CalendarVersion string
	Gaps            []DepthGap
}

func (b *Options) latestQuote(ctx context.Context, k optionKey, asOf time.Time) (*OptionQuote, error) {
	rows := b.quotes[k]
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if row.Available.Time().After(asOf) {
			continue
		}
		for _, v := range rows[i+1:] {
			if compareOptionTime(row, v) != 0 {
				break
			}
			if !reflect.DeepEqual(row, v) {
				return nil, model.ErrVersionConflict
			}
		}
		q := row.clone()
		return &q, nil
	}
	return nil, ErrOptionQuote
}

// 只走实际档位，不按来源最大档号分配整张深度表。
func depthGaps(side BookSide, levels []OptionLevel, requested int) []DepthGap {
	depth := max(requested, 1)
	if n := len(levels); n > 0 {
		depth = max(depth, levels[n-1].Number)
	}
	var gaps []DepthGap
	last := 0
	for _, l := range levels {
		if l.Price == nil {
			continue
		}
		if l.Number-last > 1 {
			gaps = append(gaps, DepthGap{side, last + 1, l.Number - 1})
		}
		last = l.Number
	}
	if last < depth {
		gaps = append(gaps, DepthGap{side, last + 1, depth})
	}
	return gaps
}

func (b *Options) fillQuote(ctx context.Context, v *OptionLeg, q OptionQuery) error {
	row, err := b.latestQuote(ctx, optionKey{v.Spec.Key, v.Date}, q.AsOf)
	if err != nil {
		return err
	}
	if err := row.checkRule(v.Spec.Rule); err != nil {
		return err
	}
	hit, err := b.catalog.Session(ctx, SessionQuery{Key: row.Key, At: row.At, AsOf: q.AsOf})
	if err != nil {
		return err
	}
	if hit.Time.TradingDay != row.Date {
		return calendar.ErrConflict
	}
	v.Quote = row
	v.TradingTime, v.CalendarVersion = &hit.Time, hit.Version
	v.Gaps = append(depthGaps(Bid, row.Bids, q.Depth), depthGaps(Ask, row.Asks, q.Depth)...)
	return row.Totals.checkBasis(v.Spec.Rule)
}

func (t OptionTotals) checkBasis(rule *Rule) error {
	if t.missingBasis() {
		return ErrCountingMissing
	}
	if t.PositionBasis != "" && (rule.OpenInterest == "单边" || rule.OpenInterest == "双边") && rule.OpenInterest != string(t.PositionBasis) {
		return model.ErrUnitMismatch
	}
	return nil
}

func (b *Options) fillDaily(v *OptionLeg, q OptionQuery) error {
	rows := b.dailies[optionKey{v.Spec.Key, v.Date}]
	d, err := latestOptionVersion(rows, v.Date, q.AsOf, func(d OptionDaily) model.Publication { return d.Published })
	if err != nil {
		return err
	}
	if d == nil {
		if q.RequireSettlement {
			return ErrSettlementMissing
		}
		return nil
	}
	if err := d.checkRule(v.Spec.Rule); err != nil {
		return err
	}
	if s := b.catalog.schedules[v.Spec.product()]; s != nil {
		day, err := s.cal.Lookup(v.Date, q.AsOf)
		if err != nil {
			return err
		}
		if day.Status != calendar.Open {
			return calendar.ErrOutsideSession
		}
		if len(day.Sessions) > 0 {
			end := day.Sessions[len(day.Sessions)-1].Period.End
			if q.AsOf.Before(end) || d.Published.At != nil && d.Published.At.Time().Before(end) {
				return model.ErrInvalidTime
			}
		}
	}
	daily := d.clone()
	v.Daily = &daily
	err = d.Totals.checkBasis(v.Spec.Rule)
	if q.RequireSettlement && d.Settlement == nil {
		return errors.Join(ErrSettlementMissing, err)
	}
	return err
}

func optionFailure[T any](out *model.Result[T], q OptionQuery, series OptionSeries, strike model.Decimal, side OptionRight, gap *DepthGap, cause error) {
	series.Target = series.Target.clone()
	var err error = &OptionError{Date: q.Date, Series: series, Strike: strike, Right: side, Gap: copyPointer(gap), Err: cause}
	if q.Key.ID.Code != "" {
		err = &ContractError{Key: q.Key, Date: q.Date, Err: err}
	}
	fail(out, "option.contract", err)
}

func readLeg[T any](ctx context.Context, b *Options, out *model.Result[T], q OptionQuery, spec Specification) *OptionLeg {
	v := &OptionLeg{CatalogSource: b.catalog.source, Source: b.source, Spec: spec, Date: q.Date, AsOf: q.AsOf}
	q.Key = spec.Key
	series, _ := spec.OptionSeries()
	t := spec.Rule.Option
	if err := b.fillQuote(ctx, v, q); err != nil {
		optionFailure(out, q, series, t.Strike, t.Right, nil, err)
	}
	for _, gap := range v.Gaps {
		optionFailure(out, q, series, t.Strike, t.Right, &gap, ErrOptionDepth)
	}
	if err := b.fillDaily(v, q); err != nil {
		optionFailure(out, q, series, t.Strike, t.Right, nil, err)
	}
	return v
}

func (b *Options) meta(date model.Date) model.Provenance {
	return model.Provenance{Source: b.source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: date, End: date}}}
}

// Contract 按完整合约键查一侧。即使没有报价，仍保留已知合约和独立发布的日结算。
func (b *Options) Contract(ctx context.Context, q OptionQuery) (model.Result[OptionLeg], error) {
	var out model.Result[OptionLeg]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = b.meta(q.Date)
	k := q.Key
	spec, err := b.catalog.Resolve(ctx, ContractQuery{Market: k.ID.Market, Venue: k.ID.Venue, Asset: model.AssetOption, Kind: Listed, Code: k.ID.Code,
		Month: k.Month, Product: k.Product, Date: q.Date, AsOf: q.AsOf})
	if err == nil {
		switch {
		case spec.Key != k:
			err = model.ErrCodeNotFound
		case spec.Rule.Option == nil:
			err = ErrRuleMissing
		}
	}
	if err != nil {
		fail(&out, "option.contract", &ContractError{Key: k, Date: q.Date, Err: err})
		return finish(out)
	}
	v := readLeg(ctx, b, &out, q, spec)
	if err := ctx.Err(); err != nil {
		return model.Result[OptionLeg]{}, err
	}
	if v.Quote != nil {
		delay := v.Quote.Available.Time().Sub(v.Quote.At.Time())
		out.Meta.Delay, out.Meta.Precision = &delay, precision(v.Quote.At)
	}
	out.Records = []model.Record[OptionLeg]{{Value: *v}}
	if b.excerpt {
		fail(&out, "option.excerpt", ErrReportExcerpt)
	}
	return finish(out)
}

// Summary 仅查询指定系列的整版原始汇总。没有独立披露时不从各档加总。
func (b *Options) Summary(ctx context.Context, q OptionSummaryQuery) (model.Result[OptionSummary], error) {
	var out model.Result[OptionSummary]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = b.meta(q.Date)
	if q.Date > q.Series.Expiry {
		fail(&out, "option.summary", ErrInactive)
		return finish(out)
	}
	var matches []OptionSummary
	for _, s := range b.summaries[q.Date] {
		if err := ctx.Err(); err != nil {
			return model.Result[OptionSummary]{}, err
		}
		if s.Series.equal(q.Series) {
			matches = append(matches, s)
		}
	}
	s, err := latestOptionVersion(matches, q.Date, q.AsOf, func(s OptionSummary) model.Publication { return s.Published })
	switch {
	case err != nil:
		fail(&out, "option.summary", err)
	case s == nil:
		fail(&out, "option.summary", model.ErrNotCovered)
	default:
		out.Records = []model.Record[OptionSummary]{{Value: s.clone()}}
		if s.Totals.missingBasis() {
			fail(&out, "option.summary", ErrCountingMissing)
		}
		if b.excerpt {
			fail(&out, "option.excerpt", ErrReportExcerpt)
		}
	}
	return finish(out)
}

package etf

import (
	"context"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (q Query) valid() bool {
	if !q.Listing.valid() || len(q.Days) == 0 || q.AsOf.IsZero() {
		return false
	}
	for i, day := range q.Days {
		if day.Validate() != nil || i > 0 && day <= q.Days[i-1] {
			return false
		}
	}
	return true
}

func (q QuoteQuery) valid() bool { return q.Query.valid() && (q.Kind == Daily || q.Kind == Snapshot) }

func failure(obj string, dates *model.DateRange, cause error) model.Failure {
	kind := model.ErrNotCovered
	if errors.Is(cause, model.ErrVersionConflict) || errors.Is(cause, model.ErrData) || errors.Is(cause, InvalidPrice) ||
		errors.Is(cause, InvalidReference) || errors.Is(cause, DifferentCurrency) || errors.Is(cause, WrongListing) {
		kind = model.ErrData
	}
	return model.Failure{Object: obj, Coverage: model.Coverage{Market: model.MarketCN, Dates: dates}, Err: model.NewError(kind, cause)}
}

func finish[T any](r model.Result[T]) (model.Result[T], error) {
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case len(r.Records) > 0:
		r.Completeness = model.Partial
	default:
		var causes []error
		for _, f := range r.Failures {
			if f.Err.Kind != model.ErrNotCovered {
				r.Completeness = model.Failed
				return r, r.Err()
			}
			causes = append(causes, f.Err)
		}
		r.Completeness, r.Failures = model.NotCovered, nil
		return r, model.NewError(model.ErrNotCovered, errors.Join(causes...))
	}
	return r, r.Err()
}

func query[T interface{ stamp() Stamp }](ctx context.Context, b *Book, q Query, s series[T], obj string, prepare func(T, model.Currency) (T, Issue)) (model.Result[T], error) {
	r := model.Result[T]{Meta: b.meta(&model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]})}
	for _, day := range q.Days {
		if ctx.Err() != nil {
			return model.Result[T]{}, ctx.Err()
		}
		dates := &model.DateRange{Start: day, End: day}
		item, received, err := s.get(q.Listing, day, q.AsOf)
		if err != nil {
			r.Failures = append(r.Failures, failure(obj, dates, err))
			continue
		}
		currency, err := b.currency(ctx, q.Listing, day, q.AsOf)
		if err != nil {
			if ctx.Err() != nil {
				return model.Result[T]{}, ctx.Err()
			}
			r.Failures = append(r.Failures, failure("etf.listing", dates, err))
			continue
		}
		v, issue := prepare(item, currency)
		meta := b.meta(dates)
		meta.Collected = received
		if v.stamp().At != nil {
			meta.Precision = model.PrecisionSecond
		}
		r.Records = append(r.Records, model.Record[T]{Value: v, Meta: &meta})
		if issue != "" {
			r.Failures = append(r.Failures, failure(obj, dates, issue))
		}
	}
	return finish(r)
}

// Quote 返回指定日期的原始口径。缺少日线其他列时保留已确认的收盘价。
func (b *Book) Quote(ctx context.Context, q QuoteQuery) (model.Result[Quote], error) {
	if !q.valid() {
		return model.Result[Quote]{}, model.ErrInvalidRequest
	}
	return query(ctx, b, q.Query, b.prices[q.Kind], "etf.quote", func(v Quote, c model.Currency) (Quote, Issue) {
		return cloneQuote(v), marketIssue(v, c)
	})
}

// Shares 返回逐次披露的份额规模，按披露对应日匹配，不按成交量额推算或填补空白日期。
func (b *Book) Shares(ctx context.Context, q Query) (model.Result[Shares], error) {
	if !q.valid() {
		return model.Result[Shares]{}, model.ErrInvalidRequest
	}
	return query(ctx, b, q, b.shares, "etf.shares", func(v Shares, _ model.Currency) (Shares, Issue) {
		v.Stamp = v.Stamp.clone()
		v.Quantity = cloneValue(v.Quantity)
		if v.Quantity.Normalized.Number == nil {
			return v, MissingShares
		}
		return v, ""
	})
}

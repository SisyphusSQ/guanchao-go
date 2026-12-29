package fund

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// NAVQuery 是一项份额的精确估值日序列与独立的信息截止时刻。
type NAVQuery struct {
	Key  ShareKey
	Days []model.Date
	AsOf time.Time
}

func navDays(days []model.Date) bool {
	if len(days) == 0 {
		return false
	}
	for i, d := range days {
		if d.Validate() != nil || i > 0 && d <= days[i-1] {
			return false
		}
	}
	return true
}

func (q NAVQuery) describe() (guanchao.Scope, error) {
	if !navDays(q.Days) || q.Key.Validate() != nil || q.AsOf.IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return navScope(q.Key.Market, q.Days), nil
}

// Reason 是可由 errors.Is 匹配的净值缺口或排行排除原因。
type Reason string

const (
	MissingNAV        Reason = "missing_nav"
	NotPublished      Reason = "not_published"
	InvalidNAV        Reason = "invalid_nav"
	UncertainNAV      Reason = "uncertain_nav"
	UnknownShare      Reason = "unknown_share"
	ShortHistory      Reason = "short_history"
	DifferentClass    Reason = "different_class"
	DifferentCategory Reason = "different_category"
	DifferentCurrency Reason = "different_currency"
	DifferentWindow   Reason = "different_window"
	UnknownDividend   Reason = "unknown_dividend"
	UnknownBasis      Reason = "unknown_basis"
	Restricted        Reason = "restricted"
	UnknownAccess     Reason = "unknown_access"
)

func (r Reason) Error() string { return "fund: " + string(r) }

func (n *NAV) share(ctx context.Context, k ShareKey, day model.Date, at time.Time) (Candidate, error) {
	return n.directory.Resolve(ctx, Query{Market: k.Market, Day: day, AsOf: at, Product: k.Product, Share: k.Share})
}

func (n *NAV) selectNAV(key ShareKey, day model.Date, at time.Time) (NAVRecord, error) {
	rows := n.data[key][day]
	if len(rows) == 0 {
		return NAVRecord{}, MissingNAV
	}
	times := make([]model.VersionTimes, len(rows))
	for i, r := range rows {
		times[i].Published = r.Published
	}
	i, err := model.LatestKnown(times, at)
	if err != nil {
		return NAVRecord{}, err
	}
	if i < 0 {
		return NAVRecord{}, NotPublished
	}
	return rows[i], nil
}

func (r NAVRecord) check(c Candidate) Reason {
	if len(c.Product.Categories) == 0 || c.Share == nil || c.Share.Currency == "" {
		return UnknownShare
	}
	if c.Share.Currency != r.Currency {
		return DifferentCurrency
	}
	if slices.Contains(c.Product.Categories, MoneyMarket) != (r.Money != nil) {
		return DifferentCategory
	}
	for _, life := range []Lifecycle{c.Product.Life, c.Share.Life} {
		if life.Established > r.Day || life.Terminated != "" && r.Day > life.Terminated {
			return ShortHistory
		}
	}
	return ""
}

func navError(cause error) *model.QueryError {
	kind := model.ErrNotCovered
	if errors.Is(cause, model.ErrVersionConflict) || errors.Is(cause, model.ErrData) || errors.Is(cause, InvalidNAV) ||
		errors.Is(cause, DifferentCurrency) || errors.Is(cause, DifferentCategory) {
		kind = model.ErrData
	}
	return model.NewError(kind, cause)
}

// Lookup 保留停申赎的净值和原始零值。净值日期必须精确匹配，不借用最近可见日期。
func (n *NAV) Lookup(ctx context.Context, q NAVQuery) (model.Result[NAVRecord], error) {
	s, err := q.describe()
	if err != nil {
		return model.Result[NAVRecord]{}, err
	}
	r := model.Result[NAVRecord]{Meta: n.meta(s.Market, s.Dates.Start, s.Dates.End)}
	onlyMissing := true
	for _, day := range q.Days {
		if err := ctx.Err(); err != nil {
			return model.Result[NAVRecord]{}, err
		}
		meta := n.meta(s.Market, day, day)
		gap := func(obj string, cause error) {
			e := navError(cause)
			r.Failures = append(r.Failures, model.Failure{Object: obj, Coverage: meta.Coverage, Err: e})
			if e.Kind != model.ErrNotCovered {
				onlyMissing = false
			}
		}
		v, err := n.selectNAV(q.Key, day, q.AsOf)
		if err != nil {
			gap("fund.nav", err)
			continue
		}
		c, err := n.share(ctx, q.Key, day, q.AsOf)
		if err != nil {
			if ctx.Err() != nil {
				return model.Result[NAVRecord]{}, ctx.Err()
			}
			gap("fund.share", errors.Join(UnknownShare, err))
			continue
		}
		if reason := v.check(c); reason != "" {
			gap("fund.share", reason)
			continue
		}
		r.Records = append(r.Records, model.Record[NAVRecord]{Value: v.clone(), Meta: &meta})
		if v.Values != nil {
			if v.Values.Unit == nil {
				gap("nav.unit", MissingNAV)
			} else if v.Values.Unit.Sign() == 0 {
				gap("nav.unit", InvalidNAV)
			}
		} else {
			if v.Money.IncomePerTenThousand == nil {
				gap("money.income", MissingNAV)
			}
			if v.Money.Annualized7DayRatio == nil {
				gap("money.annualized", MissingNAV)
			}
		}
	}
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case len(r.Records) > 0:
		r.Completeness = model.Partial
	case onlyMissing:
		var causes []error
		for _, f := range r.Failures {
			causes = append(causes, f.Err)
		}
		r.Completeness, r.Failures = model.NotCovered, nil
		return r, model.NewError(model.ErrNotCovered, errors.Join(causes...))
	default:
		r.Completeness = model.Failed
	}
	return r, r.Err()
}

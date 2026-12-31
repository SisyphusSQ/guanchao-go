package rate

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 每个失败只涉及一个产品、期限和适用日。可通过 errors.Is 查明具体原因。
var (
	ErrHoliday         = errors.New("rate publication holiday")
	ErrNoPublication   = errors.New("no rate published on this business day")
	ErrNotYet          = errors.New("rate not yet published")
	ErrUnknownSchedule = errors.New("no known publication schedule")
	ErrGap             = errors.New("missing rate observation or version")
)

// Query 在日期闭区间内按同一可知时点查询。Tenors 非空、不得重复。
type Query struct {
	Product Product
	Tenors  []Tenor
	Dates   model.DateRange
	AsOf    time.Time
}

func (q Query) valid() bool {
	if q.Dates.Validate() != nil || len(q.Tenors) == 0 || q.AsOf.IsZero() {
		return false
	}
	for i, t := range q.Tenors {
		if !supported(q.Product, t) || slices.Contains(q.Tenors[:i], t) {
			return false
		}
	}
	return true
}

// Fixing 是一项实际公布的年化报价，Value 与 Quote 的原始单位一致。
type Fixing struct {
	Definition Definition
	Rule       Rule
	Quote      Quote
	Value      model.Value
}

// Unavailable 仅携带在截止点可确认的日程，不泄露未来报价和修订。
type Unavailable struct {
	Schedule *Day
	cause    error
}

func (e *Unavailable) Error() string { return "rate unavailable" }
func (e *Unavailable) Unwrap() error { return e.cause }

// Lookup 按日期升序、同日按请求的期限顺序返回实际值；每个缺失格单独定位，绝不前填。
func (b *Book) Lookup(ctx context.Context, q Query) (model.Result[Fixing], error) {
	if b == nil || !q.valid() {
		return model.Result[Fixing]{}, model.ErrInvalidRequest
	}
	result := model.Result[Fixing]{Meta: provenance(b.source, &q.Dates), Completeness: model.Complete}
	for date := q.Dates.Start; ; date, _ = date.AddDays(1) {
		if err := ctx.Err(); err != nil {
			return model.Result[Fixing]{}, err
		}
		for _, t := range q.Tenors {
			f, err := b.at(key{q.Product, t}, date, q.AsOf)
			if err == nil {
				result.Records = append(result.Records, model.Record[Fixing]{Value: f})
				continue
			}
			kind := model.ErrNotCovered
			if errors.Is(err, model.ErrVersionConflict) {
				kind = model.ErrData
			}
			result.Failures = append(result.Failures, model.Failure{
				Object:   string(q.Product) + "." + string(t),
				Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: date, End: date}},
				Err:      model.NewError(kind, err),
			})
		}
		if date == q.Dates.End {
			break
		}
	}
	if len(result.Failures) > 0 {
		result.Completeness = model.Partial
		if len(result.Records) == 0 {
			result.Completeness = model.Failed
		}
	}
	return result, result.Err()
}

func (b *Book) at(k key, date model.Date, asOf time.Time) (Fixing, error) {
	for _, seq := range b.series[k] {
		if !seq.def.Valid.Contains(date) {
			continue
		}
		versions := seq.values[date]
		if len(versions) == 0 {
			return Fixing{}, b.missing(dayKey{k.product, date}, asOf)
		}
		times := make([]model.VersionTimes, len(versions))
		for i, f := range versions {
			times[i] = f.Quote.times()
		}
		n, err := model.LatestKnown(times, asOf)
		if err != nil {
			return Fixing{}, err
		}
		if n < 0 {
			// 仅有修订版时，修订前已公开的原版可能没有留存。
			for _, v := range times {
				first, err := v.Published.VisibleAt(asOf)
				if err != nil {
					return Fixing{}, err
				}
				if first {
					return Fixing{}, ErrGap
				}
			}
			return Fixing{}, ErrNotYet
		}
		f := versions[n]
		f.Quote = f.Quote.clone()
		number := *f.Value.Number
		f.Value.Number = &number
		return f, nil
	}
	return Fixing{}, ErrTenor
}

func (b *Book) missing(k dayKey, asOf time.Time) error {
	d, ok := b.days[k]
	if !ok {
		return ErrUnknownSchedule
	}
	visible, err := d.Known.VisibleAt(asOf)
	if err != nil {
		return err
	}
	if !visible {
		return ErrUnknownSchedule
	}
	schedule := d.clone()
	missing := &Unavailable{Schedule: &schedule}
	switch d.State {
	case Holiday:
		missing.cause = ErrHoliday
	case NoPublication:
		missing.cause = ErrNoPublication
	case Due:
		missing.cause = ErrGap
		if asOf.Before(d.Planned.Time()) {
			missing.cause = ErrNotYet
		}
	}
	return missing
}

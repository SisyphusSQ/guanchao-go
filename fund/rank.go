package fund

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Performance 给出一项份额的收益或首个不适用的日期和原因。
// Ratio 为小数比率，未计算时为 nil。名次 0 表示不参与排行。
type Performance struct {
	Key                      ShareKey
	Established              model.Date `json:",omitempty"`
	Subscription, Redemption Access
	Place                    int
	Ratio                    *model.Decimal
	Reason                   Reason
	On                       model.Date `json:",omitempty"`
}

// Ranking 使用竞争排名，精确同收益并列，下一名次跳过并列人数。
// Criteria 保留原始样本、类别、币种、观察日、口径及截止时刻。
type Ranking struct {
	Criteria         RankQuery
	Ranked, Excluded []Performance
}

type score struct {
	Performance
	exact   *big.Rat
	failure error
}

func (p *score) exclude(on model.Date, reason Reason, cause error) {
	p.On, p.Reason = on, reason
	p.failure = cause
	if cause != nil && !errors.Is(cause, reason) {
		p.failure = errors.Join(reason, cause)
	}
}

func (n *NAV) measure(ctx context.Context, q RankQuery, key ShareKey) score {
	out := score{Performance: Performance{Key: key}}
	start, end := q.Days[0], q.Days[len(q.Days)-1]
	last, err := n.share(ctx, key, end, q.AsOf)
	if err != nil {
		out.exclude(end, UnknownShare, err)
		return out
	}
	out.Established = last.Share.Life.Established
	if out.Established > start || last.Product.Life.Established > start {
		out.exclude(start, ShortHistory, nil)
		return out
	}
	if q.Period == SinceInception && out.Established != start {
		if out.Established == "" {
			out.exclude(start, UnknownBasis, UnknownBasis)
		} else {
			out.exclude(start, DifferentWindow, nil)
		}
		return out
	}
	// 日历由请求方声明。若源中还有可见估值日，不允许省略中间净值或分红。
	var skipped model.Date
	for day := range n.data[key] {
		if day <= start || day >= end {
			continue
		}
		if _, ok := slices.BinarySearch(q.Days, day); ok {
			continue
		}
		if _, err := n.selectNAV(key, day, q.AsOf); !errors.Is(err, NotPublished) && (skipped == "" || day < skipped) {
			skipped = day
		}
	}
	if skipped != "" {
		out.exclude(skipped, DifferentWindow, DifferentWindow)
		return out
	}
	rows := make([]NAVRecord, 0, len(q.Days))
	for _, day := range q.Days {
		c := last
		if day != end {
			c, err = n.share(ctx, key, day, q.AsOf)
			if err != nil {
				out.exclude(day, UnknownShare, err)
				return out
			}
		}
		for _, life := range []Lifecycle{c.Share.Life, c.Product.Life} {
			if life.Change != nil && life.Change.Day > start {
				out.exclude(life.Change.Day, DifferentWindow, nil)
				return out
			}
		}
		if c.Share.Class != q.Class {
			out.exclude(day, DifferentClass, nil)
			return out
		}
		if c.Share.Currency == "" || len(c.Product.Categories) == 0 {
			out.exclude(day, UnknownShare, UnknownShare)
			return out
		}
		if c.Share.Currency != q.Currency {
			out.exclude(day, DifferentCurrency, nil)
			return out
		}
		if !slices.Equal(categorySet(c.Product.Categories), q.Categories) {
			out.exclude(day, DifferentCategory, nil)
			return out
		}
		v, err := n.selectNAV(key, day, q.AsOf)
		if err != nil {
			var reason Reason
			if !errors.As(err, &reason) {
				reason = UncertainNAV
			}
			out.exclude(day, reason, err)
			return out
		}
		if reason := v.check(c); reason != "" {
			out.exclude(day, reason, reason)
			return out
		}
		rows = append(rows, v)
	}
	final := rows[len(rows)-1]
	out.Subscription, out.Redemption = final.Subscription, final.Redemption
	exact, reason, on := q.performance(rows)
	if reason != "" {
		out.exclude(on, reason, reason)
		return out
	}
	ratio, err := model.FromRat(exact, 12, model.RoundHalfEven)
	if err != nil {
		out.exclude(end, InvalidNAV, err)
		return out
	}
	out.Ratio = &ratio
	switch {
	case out.Subscription == Suspended || out.Redemption == Suspended || out.Subscription == Limited || out.Redemption == Limited:
		out.exclude(end, Restricted, nil)
	case out.Subscription == "" || out.Redemption == "":
		out.exclude(end, UnknownAccess, UnknownAccess)
	default:
		out.exact = exact
	}
	return out
}

// Rank 核对同一来源、同一窗口下的份额。已知的类别差异和申赎限制列在 Excluded，
// 不构成资料缺口。缺净值、未知申赎状态或无法确认口径时，结果同时带 ErrPartial。
func (n *NAV) Rank(ctx context.Context, q RankQuery) (model.Result[Ranking], error) {
	s, err := q.describe()
	if err != nil {
		return model.Result[Ranking]{}, err
	}
	meta := n.meta(s.Market, s.Dates.Start, s.Dates.End)
	meta.Method, meta.Origin = model.MethodCompute, model.OriginDerived
	r := model.Result[Ranking]{Meta: meta, Completeness: model.Complete}
	q.Categories = categorySet(q.Categories)
	q.Samples = slices.Clone(q.Samples)
	q.Days = slices.Clone(q.Days)
	v := Ranking{Criteria: q}
	var ranked []score
	for i, key := range q.Samples {
		p := n.measure(ctx, q, key)
		if ctx.Err() != nil {
			return model.Result[Ranking]{}, ctx.Err()
		}
		if p.Reason == "" {
			ranked = append(ranked, p)
			continue
		}
		v.Excluded = append(v.Excluded, p.Performance)
		if p.failure != nil {
			r.Completeness = model.Partial
			r.Failures = append(r.Failures, model.Failure{
				Object:   fmt.Sprintf("sample.%d.%s", i+1, string(p.Reason)),
				Coverage: model.Coverage{Market: s.Market, Dates: &model.DateRange{Start: p.On, End: p.On}},
				Err:      navError(p.failure),
			})
		}
	}
	slices.SortStableFunc(ranked, func(a, b score) int { return b.exact.Cmp(a.exact) })
	place := 0
	for i, p := range ranked {
		if i == 0 || p.exact.Cmp(ranked[i-1].exact) != 0 {
			place = i + 1
		}
		p.Place = place
		v.Ranked = append(v.Ranked, p.Performance)
	}
	r.Records = []model.Record[Ranking]{{Value: v}}
	return r, r.Err()
}

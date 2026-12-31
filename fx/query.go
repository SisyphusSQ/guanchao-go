package fx

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Query 的 Key 指原始方向。Display 为空时仅取原价，不自动换向或改变基准数量。
type Query struct {
	Key     Key
	AsOf    time.Time
	Display *Format `json:",omitempty"`
}

// Observation 保留原始报价和可选的推导结果，失败的换算不影响已经确认的原始价格。
type Observation struct {
	Quote     Quote
	Converted *Conversion `json:",omitempty"`
}

func (q Query) validate() error {
	if q.AsOf.IsZero() {
		return model.ErrInvalidRequest
	}
	if err := q.Key.validate(); err != nil {
		return model.NewError(model.ErrInvalidRequest, err)
	}
	if q.Display != nil {
		if err := q.Display.validate(q.Key.Pair); err != nil {
			return model.NewError(model.ErrInvalidRequest, err)
		}
	}
	return nil
}

// 最新观测优先，其次选同一观测的最新公开版本。
// 较早时点行情的晚到修订不会压过已公开的下一时点行情。
func selectQuote(ctx context.Context, rows []Quote, asOf time.Time) (Quote, error) {
	if len(rows) == 0 {
		return Quote{}, ErrDate
	}
	var candidates []int
	var versions []model.VersionTimes
	var last time.Time
	var firstKnown bool
	for i, r := range rows {
		if err := ctx.Err(); err != nil {
			return Quote{}, err
		}
		var observed time.Time
		if r.Observed != nil {
			observed = r.Observed.Time()
			if observed.After(asOf) || observed.Before(last) {
				continue
			}
		}
		visible, err := r.Published.VisibleAt(asOf)
		if !visible && err == nil {
			continue
		}
		// 日期级公开在当天还不能判定。仅当它可能是最新观测时才阻止输出。
		if observed.After(last) {
			last = observed
			firstKnown = false
			candidates = candidates[:0]
			versions = versions[:0]
		}
		firstKnown = firstKnown || visible
		candidates = append(candidates, i)
		versions = append(versions, r.times())
	}
	best, err := model.LatestKnown(versions, asOf)
	if err != nil {
		return Quote{}, err
	}
	if best < 0 {
		if len(candidates) == 0 {
			return Quote{}, ErrUnpublished
		}
		// 仅存更正时，必须先确认所选观测的原版已公开，才能断言历史缺档。
		if !firstKnown {
			return Quote{}, model.ErrTimeUncertain
		}
		return Quote{}, ErrHistory
	}
	return rows[candidates[best]].clone(), nil
}

// Lookup 仅在指定的来源、市场、频道、方向、报价类型及日期内选取当前已知的一条。
// 原始单边价仍可用，返回部分成功及具体缺失侧。
func (b *Book) Lookup(ctx context.Context, q Query) (model.Result[Observation], error) {
	var r model.Result[Observation]
	if b == nil {
		return r, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if err := q.validate(); err != nil {
		return r, err
	}
	day := q.Key.Date
	r.Meta = provenance(b.source, q.Key.Market, &model.DateRange{Start: day, End: day})
	gap := func(label string, kind model.ErrorKind, cause error) {
		r.Failures = append(r.Failures, model.Failure{Object: label, Coverage: r.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	raw, err := selectQuote(ctx, b.rows[q.Key], q.AsOf)
	if err != nil {
		if ctx.Err() != nil {
			return model.Result[Observation]{}, ctx.Err()
		}
		kind := model.ErrNotCovered
		if errors.Is(err, model.ErrVersionConflict) {
			kind = model.ErrData
		}
		gap(q.Key.Kind.capability(), kind, err)
		r.Completeness = model.Failed
		return r, r.Err()
	}
	out := Observation{Quote: raw}
	if raw.Key.Kind != CNYFixing {
		if raw.Prices.Bid == nil {
			gap("fx.bid", model.ErrNotCovered, ErrNoBid)
		}
		if raw.Prices.Ask == nil {
			gap("fx.ask", model.ErrNotCovered, ErrNoAsk)
		}
	}
	if q.Display != nil {
		converted, err := convert(raw, *q.Display)
		if err != nil {
			gap("fx.conversion", model.ErrData, err)
		} else {
			out.Converted = &converted
		}
	}
	r.Records = []model.Record[Observation]{{Value: out}}
	r.Completeness = model.Complete
	if len(r.Failures) > 0 {
		r.Completeness = model.Partial
	}
	return r, r.Err()
}

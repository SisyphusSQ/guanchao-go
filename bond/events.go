package bond

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/revision"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// 不用日级披露的假想时刻选版本。下面的日期下界只控制不同过程的展示顺序。
func announceOrder(a, b TermEvent) int {
	x, _ := a.Announced.DatesIn("UTC")
	y, _ := b.Announced.DatesIn("UTC")
	if c := cmp.Compare(x.Start, y.Start); c != 0 {
		return c
	}
	if a.Announced.At != nil && b.Announced.At != nil {
		if c := a.Announced.At.Time().Compare(b.Announced.At.Time()); c != 0 {
			return c
		}
	} else if a.Announced.At != nil {
		return 1
	} else if b.Announced.At != nil {
		return -1
	}
	return cmp.Compare(a.Version, b.Version)
}

func (s *Conversion) collect(rows []TermEvent, date model.Date, asOf time.Time) error {
	perCase := make(map[string][]TermEvent)
	for _, e := range rows {
		perCase[e.Case] = append(perCase[e.Case], e)
	}
	used := map[string]bool{s.Contract.Version: true}
	for _, key := range slices.Sorted(maps.Keys(perCase)) {
		group := perCase[key]
		order, err := revision.Order(group, asOf, "", model.ErrVersionConflict, func(e TermEvent) (string, string, model.Publication) {
			return e.Version, e.Previous, e.Announced
		})
		if err != nil {
			return err
		}
		var current *TermEvent
		for i, idx := range order {
			e := group[idx]
			if used[e.Version] || e.Kind != group[order[0]].Kind || e.Agency != group[order[0]].Agency {
				return model.ErrVersionConflict
			}
			if i == 0 && e.Previous != "" {
				return ErrHistory
			}
			used[e.Version] = true
			s.Announcements = append(s.Announcements, e.clone())
			switch {
			case e.Stage == Withdrawn:
				// 生效前撤销整项安排。定日撤销只改变该日及以后。
				if e.Effective == "" || e.Effective <= date {
					current = nil
				}
			case e.binding():
				current = &e
			}
		}
		if current != nil {
			s.Calendar = append(s.Calendar, current.clone())
		}
	}
	slices.SortFunc(s.Announcements, announceOrder)
	slices.SortFunc(s.Calendar, func(a, b TermEvent) int {
		if c := cmp.Compare(a.Effective, b.Effective); c != 0 {
			return c
		}
		return strings.Compare(a.Version, b.Version)
	})
	return nil
}

func (s *Conversion) apply(date model.Date) error {
	var lastPrice model.Date
	ratings := make(map[string]int)
	s.Price, s.PriceVersion = clone(s.Contract.InitialPrice), s.Contract.Version
	paused, ended := false, false
	for _, e := range s.Calendar {
		if e.Effective > date {
			break
		}
		if e.Through != "" && date > e.Through {
			continue
		}
		switch e.Kind {
		case AdjustPrice, ResetPrice:
			if e.Effective < s.Contract.Effective {
				continue
			}
			if lastPrice == e.Effective || e.PriorPriceVersion != "" && e.PriorPriceVersion != s.PriceVersion {
				return model.ErrVersionConflict
			}
			s.Price, s.PriceVersion, lastPrice = clone(e.Price), e.Version, e.Effective
		case RatingChange:
			i, ok := ratings[e.Agency]
			if !ok {
				ratings[e.Agency] = len(s.Ratings)
				s.Ratings = append(s.Ratings, e.clone())
			} else if s.Ratings[i].Effective == e.Effective {
				return model.ErrVersionConflict
			} else {
				s.Ratings[i] = e.clone()
			}
		case ConversionPause:
			paused = true
		case TradingPause:
			s.TradingPaused = true
		case ConversionEnd:
			ended = true
		}
	}
	w := s.Contract.Window
	switch {
	case ended || s.Bond.Listing == Delisted || s.Bond.Redemption == Repaid || w != nil && date > w.End:
		s.State = Ended
	case w == nil:
		s.State = ConversionUnknown
	case date < w.Start:
		s.State = NotStarted
	case paused:
		s.State = Paused
	default:
		s.State = InWindow
	}
	return nil
}

func (c *Convertibles) underlying(ctx context.Context, q ConversionQuery, s *Underlying) (*security.Candidate, error) {
	if s == nil || c.directory == nil {
		return nil, ErrUnderlying
	}
	stock, err := c.directory.Resolve(ctx, security.Query{Market: s.Market, Venue: s.Venue, Asset: model.AssetStock, ID: s.ID, Day: q.Date, AsOf: q.AsOf})
	if err != nil {
		return nil, errors.Join(ErrUnderlying, err)
	}
	return &stock, nil
}

// Lookup 回放指定转债。冲突不能产出可供计算的记录。已知条款在缺少名录、价格或转股期时仍可读，
// 同时返回部分错误，调用方不得把这些记录当成完整的计算依据。
func (c *Convertibles) Lookup(ctx context.Context, q ConversionQuery) (model.Result[Conversion], error) {
	if c == nil || !q.valid() {
		return model.Result[Conversion]{}, model.ErrInvalidRequest
	}
	out := model.Result[Conversion]{Meta: provenance(c.book.source, q.ID.Market, &model.DateRange{Start: q.Date, End: q.Date}), Completeness: model.Complete}
	fail := func(cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Coverage: out.Meta.Coverage, Err: asFailure(cause)})
		out.Completeness = model.Partial
	}
	unavailable := func(err error) (model.Result[Conversion], error) {
		if ctx.Err() != nil {
			return model.Result[Conversion]{}, ctx.Err()
		}
		if err == model.ErrNotCovered {
			out.Completeness = model.NotCovered
		} else {
			fail(err)
			out.Completeness = model.Failed
		}
		return out, out.Err()
	}
	snapshot, err := c.book.Resolve(ctx, q.Key, q.Date, q.AsOf)
	if err != nil {
		return unavailable(err)
	}
	contracts := c.contracts[q.Key]
	i, err := choose(contracts, func(x Convertible) Edition { return x.Edition }, q.Date, q.AsOf)
	if err != nil {
		return unavailable(err)
	}
	if i < 0 {
		return unavailable(model.ErrNotCovered)
	}
	s := Conversion{Bond: snapshot, Contract: contracts[i].clone()}
	if err := s.collect(c.events[q.Key], q.Date, q.AsOf); err != nil {
		return unavailable(err)
	}
	if err := s.apply(q.Date); err != nil {
		return unavailable(err)
	}
	s.Stock, err = c.underlying(ctx, q, s.Contract.Stock)
	if ctx.Err() != nil {
		return model.Result[Conversion]{}, ctx.Err()
	}
	if err != nil {
		fail(err)
	}
	if s.Price == nil || s.Price.Sign() == 0 {
		fail(ErrConversionPrice)
	}
	if s.State == ConversionUnknown {
		fail(ErrWindow)
	}
	out.Records = []model.Record[Conversion]{{Value: s}}
	return out, out.Err()
}

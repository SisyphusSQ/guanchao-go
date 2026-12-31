package sector

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Rankings 回放一个分类层级。资金查询使用 c 及显式指定的来源，按当日证券身份去重。
// 只查行情时 c 可以为 nil。部分样本可查看原始缺口，返回的错误匹配 model.ErrPartial。
// 同一在线资金源拒权、限频或额度不足时，保留已确认样本并停止后续证券日的资金查询。
func (d *Directory) Rankings(ctx context.Context, c *guanchao.Client, q RankingQuery) (Rankings, error) {
	if d == nil || !q.Key.valid() || q.Key.Market != model.MarketCN || q.Level < 1 || q.Day.Validate() != nil ||
		q.AsOf.IsZero() || q.Flow != nil && c == nil || q.Flow == nil && len(q.Frames) == 0 {
		return Rankings{}, model.ErrInvalidRequest
	}
	until, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil || until < q.Day {
		return Rankings{}, model.ErrInvalidTime
	}
	days, err := q.tradingDays(ctx)
	if err != nil {
		return Rankings{}, err
	}
	frames, err := q.snapshots(days)
	if err != nil {
		return Rankings{}, err
	}
	out := Rankings{Source: d.source, AsOf: q.AsOf}
	if q.Flow != nil {
		f := *q.Flow
		f.Calendars = maps.Clone(f.Calendars)
		out.Flow = &f
	}
	// 确认整个窗口分类可比后，再向指定的资金来源发出请求。
	for _, day := range days {
		r, err := d.Members(ctx, Query{Key: q.Key, Day: day, AsOf: q.AsOf})
		if err != nil && !errors.Is(err, model.ErrPartial) {
			return Rankings{}, err
		}
		v := r.Records[0].Value
		x, err := q.group(v, frames[day])
		if err != nil {
			return Rankings{}, err
		}
		if len(out.Days) > 0 && !out.Days[0].compatible(x) {
			return Rankings{}, model.ErrVersionConflict
		}
		out.Days = append(out.Days, x)
	}
	var partial bool
	var stop rankingStop
	for i := range out.Days {
		day := &out.Days[i]
		if out.Flow != nil {
			if err := day.fetch(ctx, c, out.Flow, q.AsOf, &stop); err != nil {
				return Rankings{}, err
			}
		}
		if err := day.calculate(out.Flow != nil); err != nil {
			return Rankings{}, err
		}
		u := day.Union
		if len(day.Issues) > 0 || u.Unpriced > 0 || u.Flow != nil && u.Flow.partial() {
			partial = true
		}
	}
	if out.Flow != nil {
		if err := out.aggregate(); err != nil {
			return Rankings{}, err
		}
	}
	if stop.cause != nil {
		return out, errors.Join(model.ErrPartial, stop.cause, ctx.Err())
	}
	if err := ctx.Err(); err != nil {
		return Rankings{}, err
	}
	if partial {
		return out, model.ErrPartial
	}
	return out, nil
}

func (q RankingQuery) tradingDays(ctx context.Context) ([]model.Date, error) {
	f := q.Flow
	if f == nil {
		return []model.Date{q.Day}, nil
	}
	start := f.Start
	if start == "" {
		start = q.Day
	}
	if start.Validate() != nil || start > q.Day || strings.TrimSpace(f.Publisher) == "" ||
		strings.TrimSpace(f.Definition.Band) == "" || f.Definition.Currency.Validate() != nil ||
		f.Definition.Kind != flow.Estimate && f.Definition.Kind != flow.Observation {
		return nil, model.ErrInvalidRequest
	}
	if len(f.Calendars) == 0 {
		return nil, flow.ErrFlowSchedule
	}
	for venue, cal := range f.Calendars {
		if cal == nil || cal.Info().Market != q.Key.Market || cal.Info().Venue != venue || cal.Info().Zone != "Asia/Shanghai" {
			return nil, model.ErrInvalidRequest
		}
	}
	var days []model.Date
	for d := start; ; d, _ = d.AddDays(1) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		open := 0
		for _, cal := range f.Calendars {
			day, err := cal.Lookup(d, q.AsOf)
			if err != nil {
				return nil, err
			}
			if day.Status == calendar.Open {
				open++
			}
		}
		if open == len(f.Calendars) {
			days = append(days, d)
		} else if open != 0 || d == q.Day {
			return nil, flow.ErrFlowSchedule
		}
		if d == q.Day {
			return days, nil
		}
	}
}

func (q RankingQuery) snapshots(days []model.Date) (map[model.Date]RankingFrame, error) {
	frames := make(map[model.Date]RankingFrame)
	for _, f := range q.Frames {
		s := f.Quotes
		w := s.Window
		date, err := model.DateAt(w.AsOf, "Asia/Shanghai")
		_, requested := slices.BinarySearch(days, w.Day)
		if err != nil || date != w.Day || !requested || w.AsOf.After(q.AsOf) || w.FreshSince.After(w.AsOf) ||
			!f.Close && (w.FreshSince.IsZero() || q.Flow != nil) || w.Version == "" || s.Source == "" || s.Method == "" {
			return nil, model.ErrInvalidRequest
		}
		known, err := f.Published.VisibleAt(q.AsOf)
		if err != nil {
			return nil, err
		}
		if !known {
			return nil, ErrNotPublished
		}
		pub, err := f.Published.DatesIn("Asia/Shanghai")
		if err != nil || pub.End < w.Day {
			return nil, model.ErrInvalidTime
		}
		first := q.Frames[0].Quotes
		if _, exists := frames[w.Day]; exists || s.Source != first.Source || s.Method != first.Method {
			return nil, model.ErrVersionConflict
		}
		frames[w.Day] = f
	}
	return frames, nil
}

func (d RankingDay) compatible(other RankingDay) bool {
	return d.Key == other.Key && d.Scope == other.Scope &&
		slices.EqualFunc(d.Boards, other.Boards, func(a, b Board) bool { return a.Node == b.Node })
}

func (q RankingQuery) group(v View, frame RankingFrame) (RankingDay, error) {
	d := RankingDay{Day: v.Day, Header: v.Header, Issues: v.Issues}
	selected := make(map[string]bool)
	for _, code := range q.Codes {
		selected[code] = true
	}
	for _, n := range v.Nodes {
		if n.Level == q.Level && (len(selected) == 0 || selected[n.Code]) {
			d.Boards = append(d.Boards, Board{Node: n})
		}
	}
	if len(d.Boards) == 0 || len(d.Boards) < len(selected) {
		return RankingDay{}, UnknownClass
	}
	slices.SortFunc(d.Boards, func(a, b Board) int { return cmp.Compare(a.Code, b.Code) })
	index := make(map[string]*Board)
	for i := range d.Boards {
		index[d.Boards[i].Code] = &d.Boards[i]
	}
	quotes := make(map[model.InstrumentID]stock.QuoteItem)
	if s := frame.Quotes; s.Source != "" {
		d.Quotes = &QuoteBasis{Source: s.Source, Method: s.Method, Window: s.Window, Published: frame.Published, Close: frame.Close}
		for _, venue := range s.Venues {
			for _, item := range venue.Items {
				if _, exists := quotes[item.ID]; exists || item.ID.Venue != venue.Venue {
					return RankingDay{}, model.ErrInvalidResult
				}
				quotes[item.ID] = item
			}
		}
	}
	for _, m := range v.Members {
		var sample *Sample
		for _, p := range m.Paths {
			if len(p.Nodes) < q.Level {
				continue
			}
			b := index[p.Nodes[q.Level-1].Code]
			// Members 按稳定身份逐一返回；同一证券到同一父板块的多条路径只加一次。
			if b == nil || len(b.Samples) > 0 && b.Samples[len(b.Samples)-1].ID == m.ID {
				continue
			}
			if sample == nil {
				if q.Flow != nil && q.Flow.Calendars[m.Instrument.Venue] == nil {
					return RankingDay{}, flow.ErrFlowSchedule
				}
				s, err := d.observe(m, quotes[m.Instrument])
				if err != nil {
					return RankingDay{}, err
				}
				sample = s
				d.Union.Samples = append(d.Union.Samples, s)
			}
			b.Samples = append(b.Samples, sample)
		}
	}
	return d, nil
}

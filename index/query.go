package index

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Request 只查询调用方明确列出的应有交易日，日期按严格升序排列。
type Request struct {
	Key  Key
	Days []model.Date
	AsOf time.Time
}

func (q Request) valid() bool {
	return q.Key.Validate() == nil && !q.AsOf.IsZero() && validDays(q.Days)
}

func validDays(days []model.Date) bool {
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

// FromCalendar 从已确认适用于该指数的场所日历提取应有交易日。
// 缺日或日历未公开时不生成不完整请求。完整休市区间返回空日期集，调用方可跳过查询。
func FromCalendar(ctx context.Context, k Key, cal *calendar.Calendar, dates model.DateRange, asOf time.Time) (Request, error) {
	if cal == nil || k.Validate() != nil || cal.Info().Market != k.Market {
		return Request{}, model.ErrInvalidRequest
	}
	days, err := cal.TradingDays(ctx, dates, asOf)
	if err != nil {
		return Request{}, err
	}
	q := Request{Key: k, AsOf: asOf}
	for _, v := range days.Records {
		q.Days = append(q.Days, v.Value.Date)
	}
	return q, nil
}

// Indicator 选择需要核对覆盖的估值字段。
type Indicator string

const (
	PE            Indicator = "pe"
	PETTM         Indicator = "pe_ttm"
	PB            Indicator = "pb"
	DividendYield Indicator = "dividend_yield"
)

// ValuationRequest 指定唯一口径。Fields 为空时仍检查 PETTM、PB、DividendYield。
// PE 须显式选择，不能填补 PETTM 缺失。返回行保留所有已披露字段。
type ValuationRequest struct {
	Request
	Basis  Basis
	Fields []Indicator
}

func (q ValuationRequest) valid() bool {
	if !q.Request.valid() || !q.Basis.valid() || q.Basis.Capital == UnknownCapital && len(q.Days) > 1 {
		return false
	}
	seen := map[Indicator]bool{}
	for _, f := range q.Fields {
		if seen[f] || f != PE && f != PETTM && f != PB && f != DividendYield {
			return false
		}
		seen[f] = true
	}
	return true
}

func (h history[T]) at(day model.Date, asOf time.Time) (T, error) {
	var zero T
	if !h.window.Dates.Contains(day) {
		if h.window.Snapshot {
			return zero, ErrSnapshotOnly
		}
		return zero, model.ErrNotCovered
	}
	rows := h.rows[day]
	if len(rows) == 0 {
		return zero, ErrMissingDay
	}
	versions := make([]model.VersionTimes, len(rows))
	for j, v := range rows {
		_, ev := v.stamp()
		versions[j] = model.VersionTimes{Published: ev.Published}
	}
	i, err := model.LatestKnown(versions, asOf)
	if err != nil {
		return zero, err
	}
	if i < 0 {
		return zero, ErrNotPublished
	}
	return rows[i], nil
}

func query[T observation, R any](ctx context.Context, d *Directory, q Request, h history[T], object string,
	record func(T) (R, []string)) (model.Result[R], error) {
	k := q.Key
	r := model.Result[R]{Meta: d.meta(k.Market, q.Days[0], q.Days[len(q.Days)-1])}
	e, found := d.data[k]
	if !found || h.rows == nil {
		return finish(r)
	}
	ok, err := e.info.Evidence.Published.VisibleAt(q.AsOf)
	if err != nil {
		return model.Result[R]{}, model.NewError(model.ErrNotCovered, err)
	}
	if !ok {
		return finish(r)
	}
	for _, day := range q.Days {
		if err := ctx.Err(); err != nil {
			return model.Result[R]{}, err
		}
		v, err := h.at(day, q.AsOf)
		if err != nil {
			fail(&r, day, object, err)
			continue
		}
		value, missing := record(v)
		_, ev := v.stamp()
		meta := d.meta(k.Market, day, day)
		meta.Collected = &ev.Collected
		r.Records = append(r.Records, model.Record[R]{Value: value, Meta: &meta})
		for _, field := range missing {
			fail(&r, day, object+"."+field, ErrMissingField)
		}
	}
	return finish(r)
}

// Daily 按交易日核对点位四价和量额六项，缺列时保留同日其他可用字段。
func (d *Directory) Daily(ctx context.Context, q Request) (model.Result[Daily], error) {
	if !q.valid() {
		return model.Result[Daily]{}, model.ErrInvalidRequest
	}
	e := d.data[q.Key]
	return query(ctx, d, q, e.daily, "index.daily", func(v Bar) (Daily, []string) {
		var missing []string
		for _, field := range []struct {
			name   string
			absent bool
		}{
			{"open", v.Open == nil}, {"high", v.High == nil}, {"low", v.Low == nil}, {"close", v.Close == nil},
			{"volume", v.Volume == nil || v.Volume.Number == nil}, {"amount", v.Amount == nil || v.Amount.Number == nil},
		} {
			if field.absent {
				missing = append(missing, field.name)
			}
		}
		return Daily{Key: q.Key, Window: e.daily.window, Statistics: e.statistics, Bar: v.clone()}, missing
	})
}

// Valuations 只在指定的股本和估值口径内查询，不从别的口径、日期或旧版补缺。
func (d *Directory) Valuations(ctx context.Context, q ValuationRequest) (model.Result[Valuation], error) {
	if !q.valid() {
		return model.Result[Valuation]{}, model.ErrInvalidRequest
	}
	if len(q.Fields) == 0 {
		q.Fields = []Indicator{PETTM, PB, DividendYield}
	}
	h := d.data[q.Key].values[q.Basis]
	return query(ctx, d, q.Request, h, "index.valuation", func(v Ratios) (Valuation, []string) {
		var missing []string
		for _, f := range q.Fields {
			if f == PE && v.PE == nil || f == PETTM && v.PETTM == nil || f == PB && v.PB == nil || f == DividendYield && (v.DividendYield == nil || v.DividendYield.Number == nil) {
				missing = append(missing, string(f))
			}
		}
		return Valuation{Key: q.Key, Basis: q.Basis, Window: h.window, Ratios: v.clone()}, missing
	})
}

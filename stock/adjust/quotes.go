package adjust

import (
	"cmp"
	"context"
	"errors"
	"math/big"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func provenance(p model.Provenance) model.Provenance {
	p.Coverage.Dates = copyOf(p.Coverage.Dates)
	p.Coverage.Times = copyOf(p.Coverage.Times)
	p.Delay = copyOf(p.Delay)
	p.Collected = copyOf(p.Collected)
	return p
}

// 从原始列重新归一，既隔离调用方提供的数字指针，也拒绝被改过的归一价格。
func checkedBar(b stock.DailyBar) (stock.DailyBar, error) {
	in := stock.DailyInput{ID: b.ID, Date: b.Date, Basis: b.Basis, Status: b.Status, Version: b.Version,
		Open: b.Open.Source, High: b.High.Source, Low: b.Low.Source, Close: b.Close.Source,
		Volume: b.Volume.Source, Amount: b.Amount.Source, Lot: b.Volume.Spec}
	if b.Turnover != nil {
		in.Turnover = &b.Turnover.Source
	}
	bar, err := stock.NormalizeDaily(in)
	if err != nil {
		return stock.DailyBar{}, err
	}
	bar.MaxRows = b.MaxRows
	if !reflect.DeepEqual(bar, b) {
		return stock.DailyBar{}, model.ErrInvalidResult
	}
	return bar, nil
}

// 发布时间已确认可见后，还要证明它没有早于报价所属交易日。
func quoteDate(day model.Date, pub model.Publication) error {
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return err
	}
	start, err := time.ParseInLocation(time.DateOnly, string(day), zone)
	if err != nil {
		return err
	}
	if pub.At != nil {
		if pub.At.Time().Before(start) {
			return model.ErrInvalidTime
		}
		return nil
	}
	// 日期区间若在零点已经结束，整天都太早。若包含零点，需区分恰从
	// 零点开始和跨越零点。只有前者能证明该版在交易日开始后才公开。
	ended, err := pub.VisibleAt(start)
	if ended {
		return model.ErrInvalidTime
	}
	if errors.Is(err, model.ErrTimeUncertain) {
		_, err = pub.VisibleAt(start.Add(-time.Nanosecond))
	}
	return err
}

func (q Query) quote(b stock.DailyBar, p model.Provenance, preview bool) (Price, error) {
	if b.ID != q.ID || p.Origin != model.OriginRaw || p.Coverage.Market != q.ID.Market ||
		p.Coverage.Dates == nil || !p.Coverage.Dates.Contains(b.Date) {
		return Price{}, model.ErrInvalidResult
	}
	pub, ok := q.QuoteTimes[b.Date]
	if preview {
		if p.Collected == nil || p.Collected.Time().After(q.AsOf) {
			return Price{}, ErrQuote
		}
		if err := quoteDate(b.Date, model.Publication{At: p.Collected}); err != nil {
			return Price{}, err
		}
	} else if !ok {
		pub = model.Publication{Day: b.Date, Zone: "Asia/Shanghai"}
	}
	if ok || !preview {
		known, err := pub.VisibleAt(q.AsOf)
		if err != nil {
			return Price{}, err
		}
		if !known {
			return Price{}, ErrQuote
		}
	}
	if ok {
		if err := quoteDate(b.Date, pub); err != nil {
			return Price{}, err
		}
	}
	bar, err := checkedBar(b)
	if err != nil {
		return Price{}, err
	}
	pub.At = copyOf(pub.At)
	return Price{Raw: bar, Source: provenance(p), Published: pub}, nil
}

func (s *Series) quotes(ctx context.Context, daily stock.DailyResult, q Query, preview bool) error {
	r := daily.Result
	if err := r.Validate(); err != nil {
		return err
	}
	if r.Completeness != model.Complete && r.Completeness != model.Partial {
		return r.Err()
	}
	if r.Meta.Coverage.Market != q.ID.Market || r.Meta.Coverage.Dates == nil || *r.Meta.Coverage.Dates != q.Dates {
		return model.ErrInvalidResult
	}
	s.Result.Meta = provenance(r.Meta)
	if q.Direction != Original {
		s.Result.Meta = model.Provenance{Source: "stock-adjust", Method: model.MethodCompute, Origin: model.OriginDerived,
			Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}}
	}
	for _, f := range r.Failures {
		f.Instrument = copyOf(f.Instrument)
		f.Err = copyOf(f.Err)
		f.Coverage.Dates = copyOf(f.Coverage.Dates)
		f.Coverage.Times = copyOf(f.Coverage.Times)
		s.Result.Failures = append(s.Result.Failures, f)
	}
	rows := slices.Clone(r.Records)
	slices.SortFunc(rows, func(a, b model.Record[stock.DailyBar]) int { return cmp.Compare(a.Value.Date, b.Value.Date) })
	var currency model.Currency
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := row.Value
		if b.Date.Validate() != nil || !q.Dates.Contains(b.Date) {
			return model.ErrInvalidResult
		}
		if i > 0 && rows[i-1].Value.Date == b.Date {
			return stock.ErrConflict
		}
		meta := r.Meta
		if row.Meta != nil {
			meta = *row.Meta
		}
		p, err := q.quote(b, meta, preview)
		if err != nil {
			fail(&s.Result, q.ID, single(b.Date), "quote", err)
			continue
		}
		if q.Direction != Original {
			if !preview && b.Status != stock.Final || slices.Contains(q.Suspended, b.Date) {
				fail(&s.Result, q.ID, single(b.Date), "quote", ErrQuote)
				continue
			}
			if currency != "" && currency != b.Close.Normalized.Currency {
				return model.ErrInvalidCurrency
			}
			currency = b.Close.Normalized.Currency
		}
		s.Result.Records = append(s.Result.Records, model.Record[Price]{Value: p})
	}
	return nil
}

func (s Series) anchor(q Query) model.Date {
	rows := s.Result.Records
	if q.Base != "" {
		for _, r := range rows {
			if r.Value.Raw.Date == q.Base {
				return q.Base
			}
		}
		return ""
	}
	if len(rows) == 0 {
		return ""
	}
	// 缺价可能改变首末报价时不擅自换基准。区间中部的局部失败不影响两端。
	d := rows[0].Value.Raw.Date
	if q.Direction == Forward {
		d = rows[len(rows)-1].Value.Raw.Date
	}
	for _, failure := range s.Result.Failures {
		gap := failure.Coverage.Dates
		if gap == nil || q.Direction == Forward && gap.End >= d || q.Direction == Backward && gap.Start <= d {
			return ""
		}
	}
	return d
}

// 输出精度不足只影响该行。
func (s *Series) setPrice(q Query, index int, ratio *big.Rat) {
	p := &s.Result.Records[index].Value
	if err := p.apply(ratio, q); err != nil {
		fail(&s.Result, q.ID, single(p.Raw.Date), "price", err)
	}
}

package signal

import (
	"math/big"
	"sort"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func (v *BreadthStock) observe(q BreadthQuery, item stock.ReportedItem) error {
	// 区间临停和整日停牌在名单时刻都可能是 Halted。复牌后必须重取名单。
	if v.Trading == security.Halted {
		v.State, v.Limit = BreadthHalted, LimitHalted
		return nil
	}
	if v.Market == calendar.Closed || v.Trading == security.MarketClosed || v.Trading == security.ListingInactive ||
		v.Listing != "" && v.Listing != security.Listed && v.Listing != security.DelistingPeriod {
		return model.ErrNotCovered
	}
	r, m := item.Quote, item.Meta
	if r == nil || item.Status != stock.QuoteReported || item.Skipped || len(item.Conflicts) > 0 {
		return model.ErrNotCovered
	}
	if r.ID != v.ID || r.Version == "" || r.Zone != "Asia/Shanghai" || m == nil || m.Validate() != nil ||
		m.Source != q.Snapshot.Batch.Source || m.Method != q.Snapshot.Batch.Method || m.Origin != model.OriginRaw || m.Coverage.Market != v.ID.Market {
		return model.ErrInvalidResult
	}
	if r.Date != q.Snapshot.Day || r.ServiceStale || r.Degraded || r.Session == "halted" || r.Session == "pre_market" {
		return model.ErrNotCovered
	}
	if r.At == nil || r.At.Time().IsZero() || r.Received.Time().IsZero() || m.Collected == nil {
		return model.ErrTimeUncertain
	}
	at, received := r.At.Time(), r.Received.Time()
	day, err := model.DateAt(at, r.Zone)
	if err != nil || day != r.Date || at.After(received) || received.After(q.AsOf) || m.Collected.Time().Before(at) || m.Collected.Time().After(q.AsOf) ||
		m.Coverage.Dates != nil && !m.Coverage.Dates.Contains(day) || m.Coverage.Times != nil && !m.Coverage.Times.Contains(at) {
		return model.ErrInvalidTime
	}
	observed, err := model.DateAt(q.AsOf, r.Zone)
	if err != nil || observed != day || q.AsOf.Sub(at) > q.Snapshot.MaxAge {
		return model.ErrNotCovered
	}
	v.QuoteVersion, v.At, v.Received = r.Version, r.At, &r.Received
	f := r.Fields
	if f.Volume == nil || f.Volume.Number == nil {
		return model.ErrNotCovered
	}
	if f.Volume.Number.Sign() < 0 {
		return model.ErrData
	}
	if f.Volume.Number.Sign() == 0 {
		v.State = BreadthNoTrade
		return nil
	}
	if f.Last == nil || f.Last.Number == nil || f.Last.Number.Sign() <= 0 {
		return model.ErrNotCovered
	}
	if model.Value(*f.Last).Validate() != nil || f.Last.Unit != model.UnitCurrency {
		return model.ErrInvalidResult
	}
	v.Last, v.Currency = f.Last.Number, f.Last.Currency
	if f.PreviousClose == nil || f.PreviousClose.Number == nil || f.PreviousClose.Number.Sign() == 0 {
		v.State = BreadthNoBase
		return nil
	}
	prev := f.PreviousClose
	if model.Value(*prev).Validate() != nil || prev.Unit != model.UnitCurrency || prev.Currency != v.Currency || prev.Number.Sign() < 0 {
		return model.ErrData
	}
	v.PreviousClose = prev.Number
	switch v.Last.Cmp(*v.PreviousClose) {
	case 1:
		v.State = BreadthUp
	case -1:
		v.State = BreadthDown
	default:
		v.State = BreadthFlat
	}
	return nil
}

func (v *BreadthStock) limits(q BreadthQuery, b BreadthBasis, r *stock.ReportedQuote, rules limitRules) error {
	if b.ID != v.ID || b.QuoteVersion != v.QuoteVersion || b.Profile.Risk == "" || b.Profile.Risk != v.Risk {
		return ErrLimitRule
	}
	// 只核对同一板块标识，不从其他来源的自由文本或证券代码推断。
	switch board := LimitBoard(v.Board); board {
	case LimitMain, LimitSTAR, LimitChiNext, LimitBeijing:
		if board != b.Profile.Board {
			return ErrLimitRule
		}
	}
	delisting := b.Profile.Stage == LimitDelistFirst || b.Profile.Stage == LimitDelisting
	if v.Listing != "" && b.Profile.Stage != LimitSpecial && (v.Listing == security.DelistingPeriod) != delisting {
		return ErrLimitRule
	}
	if b.Trading != security.NoHalt && b.Trading != security.Resumed ||
		v.Trading != b.Trading && v.Trading != security.OutsideSession {
		return ErrLimitRule
	}
	visible, err := b.Evidence.visible(q.AsOf)
	if err != nil {
		return err
	}
	if !visible {
		return ErrLimitRule
	}
	rule, err := rules.find(b.Profile, b.Day, q.AsOf)
	if err != nil {
		return err
	}
	d := LimitDay{ID: v.ID, Date: b.Day, Rule: rule, Currency: v.Currency}
	if b.Base != nil {
		if err := d.read(*b.Base, &d.Base); err != nil {
			return err
		}
	}
	f := r.Fields
	for _, col := range []struct {
		in  *stock.ReportedValue
		dst **model.Decimal
	}{
		{f.UpperLimit, &d.Upper.Reported}, {f.LowerLimit, &d.Lower.Reported}, {f.High, &d.High}, {f.Low, &d.Low},
	} {
		if col.in != nil && col.in.Number != nil {
			if err := d.read(model.Value(*col.in), col.dst); err != nil {
				return err
			}
		}
	}
	if d.High != nil && d.High.Cmp(*v.Last) < 0 || d.Low != nil && d.Low.Cmp(*v.Last) > 0 {
		return model.ErrData
	}
	if err := d.resolveRange(v.Last); err != nil {
		return err
	}
	v.Limit, v.Rule, v.Evidence, v.Base = d.Status, rule, &b.Evidence, d.Base
	if v.Limit != LimitKnown {
		return nil
	}
	v.Upper = observeLimit(d.Upper, v.Last, d.High)
	v.Lower = observeLimit(d.Lower, v.Last, d.Low)
	if b.Final == nil {
		return nil
	}
	return v.close(q, b, d)
}

func observeLimit(s LimitSide, last, extreme *model.Decimal) LimitObservation {
	current := s.Price.Cmp(*last) == 0
	out := LimitObservation{Reported: s.Reported, Calculated: s.Calculated, Price: s.Price, Origin: s.Origin, Current: &current}
	if current || extreme != nil {
		touched := current || extreme.Cmp(*s.Price) == 0
		out.Touched = &touched
	}
	return out
}

func (v *BreadthStock) close(q BreadthQuery, b BreadthBasis, d LimitDay) error {
	cal := q.Calendars[v.ID.Venue]
	if cal == nil || cal.Info().Venue != v.ID.Venue || cal.Info().Market != v.ID.Market || cal.Info().Zone != "Asia/Shanghai" {
		return model.ErrTimeUncertain
	}
	day, err := cal.Lookup(b.Day, q.AsOf)
	if err != nil {
		return err
	}
	var end time.Time
	for _, s := range day.Sessions {
		if (s.Kind == calendar.Continuous || s.Kind == calendar.ClosingAuction) && s.Period.End.After(end) {
			end = s.Period.End
		}
	}
	if end.IsZero() || q.AsOf.Before(end) {
		return model.ErrTimeUncertain
	}
	// 独立日线另验量、收盘及采集时刻。不以快照时间或最后价推定定稿。
	priorHigh, priorLow := d.High, d.Low
	d.High, d.Low = nil, nil
	if err := d.observations(LimitInput{Daily: b.Final}, q.AsOf); err != nil {
		return err
	}
	m := d.DailySource
	if m.Coverage.Market != v.ID.Market || m.Collected == nil || m.Collected.Time().Before(end) || m.Collected.Time().After(q.AsOf) {
		return model.ErrInvalidTime
	}
	if err := d.classify(); err != nil {
		return err
	}
	if d.High.Cmp(*v.Last) < 0 || d.Low.Cmp(*v.Last) > 0 || priorHigh != nil && d.High.Cmp(*priorHigh) < 0 || priorLow != nil && d.Low.Cmp(*priorLow) > 0 {
		return model.ErrData
	}
	v.Upper.AtClose, v.Lower.AtClose = d.Upper.AtClose, d.Lower.AtClose
	v.FinalSource, v.FinalVersion = m, d.DailyVersion
	return nil
}

func positive(v *bool) bool { return v != nil && *v }

func (c *BreadthCounts) add(row BreadthStock, cuts []model.Decimal) {
	c.Expected++
	switch row.State {
	case BreadthUp:
		c.Up++
	case BreadthDown:
		c.Down++
	case BreadthFlat:
		c.Flat++
	case BreadthHalted:
		c.Halted++
	case BreadthNoBase:
		c.NoBase++
	case BreadthNoTrade:
		c.NoTrade++
	case BreadthMissing:
		c.Missing++
	}
	if len(cuts) > 0 && row.PreviousClose != nil {
		r := new(big.Rat).Quo(row.Last.Rat(), row.PreviousClose.Rat())
		r.Sub(r, big.NewRat(1, 1))
		r.Mul(r, big.NewRat(100, 1))
		c.Buckets[sort.Search(len(cuts), func(i int) bool { return r.Cmp(cuts[i].Rat()) < 0 })]++
	}
	switch row.Limit {
	case LimitKnown:
		c.Limited++
	case LimitUnrestricted:
		c.Unrestricted++
	case LimitUnknown:
		c.LimitUnknown++
	}
	if positive(row.Upper.Current) {
		c.AtUpper++
	}
	if positive(row.Lower.Current) {
		c.AtLower++
	}
	if row.Upper.Touched != nil {
		c.UpperObserved++
	}
	if row.Lower.Touched != nil {
		c.LowerObserved++
	}
	if positive(row.Upper.Touched) {
		c.TouchedUpper++
	}
	if positive(row.Lower.Touched) {
		c.TouchedLower++
	}
	if row.Upper.AtClose != nil && row.Lower.AtClose != nil {
		c.FinalCount++
	}
	if positive(row.Upper.AtClose) {
		c.ClosedUpper++
	}
	if positive(row.Lower.AtClose) {
		c.ClosedLower++
	}
}

package sector

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/flow"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

func (d RankingDay) observe(m Member, item stock.QuoteItem) (*Sample, error) {
	if item.ID == (model.InstrumentID{}) {
		item = stock.QuoteItem{ID: m.Instrument, Status: stock.QuoteMissing, Trading: security.TradingUnknown}
	}
	s := &Sample{Member: m, Quote: item}
	frame := d.Quotes
	q := item.Quote
	if q != nil {
		if q.ID != m.Instrument || q.Version != frame.Window.Version || q.Meta.Source != frame.Source ||
			q.Meta.Method != frame.Method || q.Basis != stock.Unadjusted {
			return nil, model.ErrVersionConflict
		}
		if q.Date > d.Day || q.At != nil && (q.At.Time().After(frame.Window.AsOf) ||
			frame.Published.At != nil && q.At.Time().After(frame.Published.At.Time())) {
			return nil, model.ErrInvalidTime
		}
	}
	switch {
	case frame == nil:
		s.QuoteGap = NoSnapshot
	case item.Trading == security.Halted || item.Trading == security.ListingInactive ||
		item.Trading == security.MarketClosed || !frame.Close && item.Trading == security.OutsideSession:
		s.QuoteGap = NotTrading
	case item.Status != stock.QuoteReported || q == nil || q.NoQuote ||
		q.Fields.Last == nil || q.Fields.Last.Normalized.Number == nil:
		s.QuoteGap = NoPrice
	case q.Date != d.Day || q.Freshness == stock.Stale || !frame.Window.FreshSince.IsZero() &&
		(q.At == nil || q.At.Time().Before(frame.Window.FreshSince)):
		s.QuoteGap = OutOfWindow
	case q.Fields.ChangeRate == nil || q.Fields.ChangeRate.Normalized.Number == nil:
		s.QuoteGap = NoRate
	case q.Fields.ChangeRate.Normalized.Unit != model.UnitRatio:
		return nil, model.ErrUnitMismatch
	default:
		s.Rate = q.Fields.ChangeRate.Normalized.Number
	}
	return s, nil
}

// 整个窗口共用一个资金来源。实际失败项保留原因，未发出的证券日只承接停止分类。
type rankingStop struct {
	cause, skipped error
}

func rankingStopAfter(method model.Method, err error) error {
	if method == model.MethodOnline {
		for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota} {
			if errors.Is(err, kind) {
				return model.NewError(kind, guanchao.ErrBatchStopped)
			}
		}
	}
	return nil
}

func (d *RankingDay) fetch(ctx context.Context, c *guanchao.Client, f *RankingFlow, asOf time.Time, stop *rankingStop) error {
	for _, s := range d.Union.Samples {
		if s.Quote.Trading == security.Halted {
			continue
		}
		if stop.skipped != nil {
			s.FlowErr = stop.skipped
			continue
		}
		q := flow.SecurityFlowQuery{
			SecurityFlowRequest: flow.SecurityFlowRequest{ID: s.Instrument, Frequency: flow.Daily,
				Band: f.Definition.Band, Dates: model.DateRange{Start: d.Day, End: d.Day}},
			AsOf: asOf, Calendar: f.Calendars[s.Instrument.Venue],
		}
		report, err := flow.QuerySecurityFlows(ctx, c, f.Selection, q)
		s.Flow = &report
		if skip := rankingStopAfter(f.Selection.Method, err); skip != nil {
			s.FlowErr = err
			stop.cause, stop.skipped = err, skip
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case err != nil:
			// 来源准入、参数和传输问题不能降级为证券缺报。
			if !errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrPartial) &&
				!errors.Is(err, model.ErrData) && !errors.Is(err, flow.ErrFlowMethod) {
				return err
			}
			s.FlowErr = err
		case report.Window == nil:
			s.FlowErr = model.ErrNotCovered
		case report.Window.Definition != f.Definition || report.Window.Publisher != f.Publisher:
			s.FlowErr = flow.ErrFlowMethod
		}
	}
	return nil
}

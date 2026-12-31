package tickflow

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

type historyRow struct {
	id     model.InstrumentID
	symbol string
	day    model.Date
	col    columns
	i      int
}

type dailyHistory[T any] struct {
	provider
	confirmed map[model.InstrumentID]model.DateRange
	scopes    []guanchao.Scope
	asset     model.AssetClass
	missing   error
	read      func(historyRow, *model.Result[T]) (T, bool)
}

func (h *dailyHistory[T]) setup(config IndexConfig, confirmed map[model.InstrumentID]model.DateRange, check func(model.InstrumentID, model.Date) error, options ...guanchao.Option) (*guanchao.Client, error) {
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	h.provider = provider{location: loc, symbols: make(map[model.InstrumentID]string)}
	h.confirmed = make(map[model.InstrumentID]model.DateRange)

	for _, m := range directoryMarkets {
		before := len(h.confirmed)
		for id, span := range confirmed {
			if id.Venue != m.venue {
				continue
			}
			if check(id, span.Start) != nil || span.Validate() != nil {
				return nil, model.ErrInvalidRequest
			}
			h.confirmed[id] = span
			h.symbols[id] = id.Code + "." + m.exchange
		}
		if len(h.confirmed) > before {
			h.scopes = append(h.scopes, guanchao.Scope{Market: model.MarketCN, Venue: m.venue, Asset: h.asset, Granularity: "day"})
		}
	}
	if len(confirmed) == 0 || len(h.confirmed) != len(confirmed) {
		return nil, model.ErrInvalidRequest
	}
	return c, nil
}

func (h dailyHistory[T]) fetchDaily(ctx context.Context, id model.InstrumentID, days []model.Date, cursor string) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	span, ok := h.confirmed[id]
	if !ok {
		return page, model.ErrUnsupported
	}
	dates := model.DateRange{Start: days[0], End: days[len(days)-1]}
	if !span.Contains(dates.Start) || !span.Contains(dates.End) {
		return page, model.ErrNotCovered
	}
	symbol := h.symbols[id]
	req, count, err := h.request(symbol, dates, stock.Day)
	if err != nil {
		return page, err
	}
	return h.loadDays(ctx, id, days, req, count, "")
}

// loadDays 共用单券日线的取得、逐列校验、按日定位和缺口报告。查询边界由各市场决定。
func (h dailyHistory[T]) loadDays(ctx context.Context, id model.InstrumentID, days []model.Date, req guanchao.HTTPRequest, count int, period string) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	dates := model.DateRange{Start: days[0], End: days[len(days)-1]}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: id.Market, Dates: &dates}}
	resp, err := guanchao.DoHTTP(ctx, req)
	if err == nil {
		collected, e := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
		if e != nil {
			return page, e
		}
		out.Meta.Collected = &collected
		var col columns
		col, err = readBatchColumns(resp, h.symbols[id], count, h.asset, period)
		if errors.Is(err, model.ErrNotCovered) {
			out.Completeness = model.NotCovered
			return page, nil
		}
		if err == nil {
			err = h.readDays(ctx, id, days, col, count, out)
		}
	}
	if ctx.Err() != nil {
		return guanchao.Page[T]{}, ctx.Err()
	}
	if err != nil {
		out.Failures = []model.Failure{failure(id, dates, responseObject(err), err)}
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return page, nil
}

func (h dailyHistory[T]) readDays(ctx context.Context, id model.InstrumentID, days []model.Date, col columns, count int, out *model.Result[T]) error {
	dates := *out.Meta.Coverage.Dates
	// 同日多个值无法确认为哪版。先核对全部时间标签，再逐日提取，避免择一或误配。
	positions := make(map[model.Date]int, len(col.Timestamp))
	for i, raw := range col.Timestamp {
		day, err := h.day(raw, dates)
		if err != nil {
			return &columnError{"timestamp", err}
		}
		if _, duplicate := positions[day]; duplicate {
			positions[day] = -1
		} else {
			positions[day] = i
		}
	}
	if len(col.Timestamp) == count {
		out.Failures = append(out.Failures, failure(id, dates, "source_limit", model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)))
	}
	for _, d := range days {
		if err := ctx.Err(); err != nil {
			return err
		}
		span := model.DateRange{Start: d, End: d}
		i, ok := positions[d]
		if !ok {
			out.Failures = append(out.Failures, failure(id, span, "day", model.NewError(model.ErrNotCovered, h.missing)))
			continue
		}
		if i < 0 {
			out.Failures = append(out.Failures, failure(id, span, "day", model.NewError(model.ErrData, guanchao.ErrKeyConflict)))
			continue
		}
		row := historyRow{id: id, symbol: h.symbols[id], day: d, col: col, i: i}
		if day, ok := h.read(row, out); ok {
			meta := out.Meta
			meta.Coverage.Dates = &span
			out.Records = append(out.Records, model.Record[T]{Value: day, Meta: &meta})
		}
	}
	return nil
}

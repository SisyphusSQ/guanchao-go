package tickflow

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/index"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/table"
)

type indexHistory struct {
	provider
	confirmed map[model.InstrumentID]model.DateRange
}

// NewIndexHistoryClient 查询 2024 年起的沪深北指数已结束日线，限本人非商业研究。
// confirmed 由调用方独立确认每个完整场所标识确为指数及其连续有效区间。
// 行情接口只返回代码，不报告证券类型。不得按当前名称或代码猜测历史身份。
// 量额原数可以读取，单位和覆盖范围未经确认时同时报告 index.ErrUnverifiedTurnover。
func NewIndexHistoryClient(config IndexConfig, confirmed map[model.InstrumentID]model.DateRange, options ...guanchao.Option) (*guanchao.Client, error) {
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	h := indexHistory{provider: provider{location: loc, symbols: make(map[model.InstrumentID]string)}, confirmed: make(map[model.InstrumentID]model.DateRange)}
	var scopes []guanchao.Scope
	for _, m := range directoryMarkets {
		before := len(h.confirmed)
		for id, span := range confirmed {
			if id.Venue != m.venue {
				continue
			}
			q := index.ReportedDailyRequest{ID: id, Days: []model.Date{span.Start}}
			if q.Validate() != nil || span.Validate() != nil {
				return nil, model.ErrInvalidRequest
			}
			h.confirmed[id] = span
			h.symbols[id] = id.Code + "." + m.exchange
		}
		if len(h.confirmed) > before {
			scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: m.venue, Asset: model.AssetIndex, Granularity: "day"})
		}
	}
	if len(confirmed) == 0 || len(h.confirmed) != len(confirmed) {
		return nil, model.ErrInvalidRequest
	}
	const uses = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, index.ReportedDailyEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, h.fetchDaily), uses); err != nil {
		return nil, err
	}
	return c, nil
}

func (h indexHistory) fetchDaily(ctx context.Context, q index.ReportedDailyRequest, cursor string) (guanchao.Page[index.ReportedDay], error) {
	var page guanchao.Page[index.ReportedDay]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	span, ok := h.confirmed[q.ID]
	if !ok {
		return page, model.ErrUnsupported
	}
	dates := model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}
	if !span.Contains(dates.Start) || !span.Contains(dates.End) {
		return page, model.ErrNotCovered
	}
	symbol := h.symbols[q.ID]
	req, count, err := h.request(symbol, dates, stock.Day)
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: &dates}}
	resp, err := guanchao.DoHTTP(ctx, req)
	if err == nil {
		collected, e := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
		if e != nil {
			return page, e
		}
		out.Meta.Collected = &collected
		var col columns
		col, err = readColumns(resp, symbol, count, model.AssetIndex)
		if errors.Is(err, model.ErrNotCovered) {
			out.Completeness = model.NotCovered
			return page, nil
		}
		if err == nil {
			err = h.indexDays(ctx, q, col, count, out)
		}
	}
	if ctx.Err() != nil {
		return guanchao.Page[index.ReportedDay]{}, ctx.Err()
	}
	if err != nil {
		out.Failures = []model.Failure{failure(q.ID, dates, responseObject(err), err)}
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

func (h indexHistory) indexDays(ctx context.Context, q index.ReportedDailyRequest, col columns, count int, out *model.Result[index.ReportedDay]) error {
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
		out.Failures = append(out.Failures, failure(q.ID, dates, "source_limit", model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)))
	}
	for _, d := range q.Days {
		if err := ctx.Err(); err != nil {
			return err
		}
		span := model.DateRange{Start: d, End: d}
		i, ok := positions[d]
		if !ok {
			out.Failures = append(out.Failures, failure(q.ID, span, "day", model.NewError(model.ErrNotCovered, index.ErrMissingDay)))
			continue
		}
		if i < 0 {
			out.Failures = append(out.Failures, failure(q.ID, span, "day", model.NewError(model.ErrData, guanchao.ErrKeyConflict)))
			continue
		}
		day := index.ReportedDay{ID: q.ID, Symbol: h.symbols[q.ID], Version: Version, Zone: zone, Day: d}
		if col.readIndex(i, &day, out) {
			meta := out.Meta
			meta.Coverage.Dates = &span
			out.Records = append(out.Records, model.Record[index.ReportedDay]{Value: day, Meta: &meta})
		}
	}
	return nil
}

func (col columns) readIndex(i int, v *index.ReportedDay, out *model.Result[index.ReportedDay]) bool {
	span := model.DateRange{Start: v.Day, End: v.Day}
	fail := func(name string, err error) {
		out.Failures = append(out.Failures, failure(v.ID, span, name, err))
	}
	for _, f := range []struct {
		name  string
		raw   json.RawMessage
		dest  **model.Decimal
		point bool
	}{
		{"open", col.Open[i], &v.Open, true}, {"high", col.High[i], &v.High, true},
		{"low", col.Low[i], &v.Low, true}, {"close", col.Close[i], &v.Close, true},
		{"volume", col.Volume[i], &v.RawVolume, false}, {"amount", col.Amount[i], &v.RawAmount, false},
	} {
		if len(f.raw) == 0 || string(f.raw) == "null" {
			fail(f.name, model.NewError(model.ErrNotCovered, index.ErrMissingField))
			continue
		}
		n, err := (table.Cell{Raw: string(f.raw)}).Decimal()
		if err != nil || n.Sign() < 0 || f.point && n.Sign() == 0 {
			fail(f.name, model.ErrData)
			continue
		}
		*f.dest = &n
	}
	for _, p := range []*model.Decimal{v.Open, v.High, v.Low, v.Close} {
		if p != nil && (v.Low != nil && p.Cmp(*v.Low) < 0 || v.High != nil && p.Cmp(*v.High) > 0) {
			v.Open, v.High, v.Low, v.Close = nil, nil, nil, nil
			fail("points", model.ErrData)
			break
		}
	}
	if v.RawVolume != nil || v.RawAmount != nil {
		fail("turnover", model.NewError(model.ErrNotCovered, index.ErrUnverifiedTurnover))
		return true
	}
	return v.Open != nil || v.High != nil || v.Low != nil || v.Close != nil
}

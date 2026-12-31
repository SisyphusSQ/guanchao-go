package tickflow

import (
	"context"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/barcalendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// BeijingBar 保留原生量额与未复权人民币四价。Date 是自然周期内最后应报交易日。
// 量额单位未核实则留空，此时只允许核对原数。Status 不从日期推测。
type BeijingBar struct {
	ID                       model.InstrumentID
	Symbol, Zone, Version    string
	Reference, UnitReference string
	Period                   stock.Period
	Window                   model.DateRange
	Date                     model.Date
	Basis                    stock.PriceBasis
	Status                   stock.BarStatus
	Open, High, Low, Close   model.Value
	Volume, Amount           stock.ReportedValue
	Lot                      *model.QuantitySpec `json:",omitempty"`
}

var beijingBars = guanchao.NewEndpoint[stock.BarRequest, BeijingBar]("stock.reported_bars", func(q stock.BarRequest) (guanchao.Scope, error) {
	if q.ID.Validate() != nil || q.ID.Market != model.MarketCN || q.ID.Venue != model.VenueBJSE || q.ID.Asset != model.AssetStock ||
		q.Dates.Validate() != nil || q.Calendar == nil || q.AsOf.IsZero() || q.AsOf.After(time.Now()) ||
		q.Period != stock.Day && q.Period != stock.Week && q.Period != stock.Month {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	info := q.Calendar.Info()
	if info.Market != q.ID.Market || info.Venue != q.ID.Venue || info.Zone != zone {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for day, ref := range q.Halted {
		if day.Validate() != nil || !q.Dates.Contains(day) || strings.TrimSpace(ref) == "" {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: string(q.Period), Dates: &q.Dates}, nil
})

// BeijingBarsEndpoint 取得北交所日线、完整自然周或公历月的原报并核对应报日。
// 未证量额单位时保留原数，返回 model.ErrPartial 与 model.ErrUnitMismatch。
// AsOf 用于选取日历，接口按当前可见版本回查，不证明历史时点已发布。
func BeijingBarsEndpoint() *guanchao.Endpoint[stock.BarRequest, BeijingBar] {
	ep := *beijingBars
	return &ep
}

func (b beijingSource) reported(ctx context.Context, q stock.BarRequest, cursor string) (guanchao.Page[BeijingBar], error) {
	var out guanchao.Page[BeijingBar]
	p, err := b.selectSeries(q.ID, q.Dates, q.Period, false)
	if err != nil {
		return out, err
	}
	if q.Dates.End >= model.Date(q.AsOf.In(p.location).Format(time.DateOnly)) {
		return out, model.NewError(model.ErrNotCovered, stock.ErrBarBoundary)
	}
	days, conflicts, err := barcalendar.Days(ctx, q.Calendar, q.Dates, q.AsOf, q.Halted)
	if err != nil {
		return out, err
	}
	page, err := p.fetch(ctx, q.ID, q.Dates, q.Period, cursor)
	if err != nil {
		return out, err
	}
	src := page.Result
	dst := &out.Result
	dst.Meta, dst.Failures, dst.Completeness = src.Meta, src.Failures, src.Completeness
	if src.Completeness == model.NotCovered || src.Completeness == model.Failed && len(src.Failures) == 1 && (src.Failures[0].Object == "response" || strings.HasPrefix(src.Failures[0].Object, "response.")) {
		return out, nil
	}

	// request 已核实自然周期边界。以日历中的末个应报日核对标签，整段休市跳过。
	byDate := make(map[model.Date][]stock.DailyInput)
	for _, r := range src.Records {
		byDate[r.Value.Date] = append(byDate[r.Value.Date], r.Value)
	}
	bad := map[model.Date]bool{}
	for _, f := range src.Failures {
		if f.Object != "source_limit" {
			bad[f.Coverage.Dates.Start] = true
		}
	}
	day := func(t time.Time) model.Date { return model.Date(t.Format(time.DateOnly)) }
	start, _ := time.Parse(time.DateOnly, string(q.Dates.Start))
	for day(start) <= q.Dates.End {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[BeijingBar]{}, err
		}
		span := model.DateRange{Start: day(start)}
		switch q.Period {
		case stock.Day:
			start = start.AddDate(0, 0, 1)
		case stock.Week:
			start = start.AddDate(0, 0, 7)
		case stock.Month:
			start = start.AddDate(0, 1, 0)
		}
		span.End = day(start.AddDate(0, 0, -1))
		var last model.Date
		for len(days.Records) > 0 && span.Contains(days.Records[0].Value.Date) {
			last = days.Records[0].Value.Date
			days.Records = days.Records[1:]
		}
		if len(conflicts) > 0 && span.Contains(conflicts[0]) {
			// 该原报没有 Incomplete 标记。只排除本窗口，不能将其误记为缺行或标签错误。
			delete(byDate, last)
			for len(conflicts) > 0 && span.Contains(conflicts[0]) {
				d := conflicts[0]
				conflicts = conflicts[1:]
				dst.Failures = append(dst.Failures, failure(q.ID, model.DateRange{Start: d, End: d}, "calendar.halt",
					&calendar.DayError{Date: d, Err: calendar.ErrConflict}))
			}
			continue
		}
		if last == "" {
			continue
		}
		rows := byDate[last]
		delete(byDate, last)
		switch {
		case len(rows) > 1 || len(rows) == 1 && bad[last]:
			dst.Failures = append(dst.Failures, failure(q.ID, span, "duplicate", model.NewError(model.ErrData, stock.ErrBarConflict)))
		case bad[last]:
			// 已有该日字段失败。空缺只报一次。
		case len(rows) == 0:
			dst.Failures = append(dst.Failures, failure(q.ID, span, "gap", model.NewError(model.ErrNotCovered, stock.ErrBarGap)))
		default:
			v := rows[0]
			meta := src.Meta
			meta.Coverage.Dates = &span
			record := BeijingBar{ID: q.ID, Symbol: p.symbols[q.ID], Zone: zone, Version: v.Version, Reference: p.beijing.Reference, UnitReference: p.beijing.UnitReference,
				Period: q.Period, Window: span, Date: last, Basis: v.Basis, Status: v.Status, Open: v.Open, High: v.High, Low: v.Low, Close: v.Close,
				Volume: stock.ReportedValue(v.Volume), Amount: stock.ReportedValue(v.Amount), Lot: v.Lot}
			dst.Records = append(dst.Records, model.Record[BeijingBar]{Value: record, Meta: &meta})
		}
	}
	for _, r := range src.Records {
		d := r.Value.Date
		if byDate[d] != nil {
			dst.Failures = append(dst.Failures, failure(q.ID, model.DateRange{Start: d, End: d}, "label", model.NewError(model.ErrData, stock.ErrBarAlignment)))
			delete(byDate, d)
		}
	}
	if p.beijing.UnitReference == "" && len(dst.Records) > 0 {
		dst.Failures = append(dst.Failures, failure(q.ID, q.Dates, "units", model.NewError(model.ErrNotCovered, model.ErrUnitMismatch)))
	}
	if len(dst.Failures) > 0 {
		dst.Completeness = model.Partial
		if len(dst.Records) == 0 {
			dst.Completeness = model.Failed
		}
	}
	return out, nil
}

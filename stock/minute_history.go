package stock

import (
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MinuteHistoryRequest 选择一只人民币股票在指定上海交易日的一个分钟周期。
// 同一日期不同周期的来源计算口径可能不同，须分别取证。
type MinuteHistoryRequest struct {
	ID       model.InstrumentID
	Date     model.Date
	Period   Period
	Currency model.Currency
}

// Validate 只检查请求本身。是否已获权、在市及有该日历史由对应产品另核。
func (q MinuteHistoryRequest) Validate() error {
	if !validReportedID(q.ID) || len(q.ID.Code) != 6 || strings.Trim(q.ID.Code, "0123456789") != "" || q.Date.Validate() != nil || q.Currency.Validate() != nil {
		return model.ErrInvalidRequest
	}
	if q.Currency != model.CurrencyCNY || q.Period.width() == 0 {
		return model.ErrUnsupported
	}
	return nil
}

// ReportedMinuteBar 保留产品直接交付的分钟行，非 SDK 合成。From 表示上游的基础
// 周期，与 Period 不同时为供应商聚合。At 仅是原始时间标签，不能推断左右端点。
// 量额只保留原数，未获单位证据时不能假定为股、手或元。Received 不表示定稿。
type ReportedMinuteBar struct {
	MinuteHistoryRequest
	From                   Period
	Symbol, Version, Zone  string
	At, Received           model.Instant
	Open, High, Low, Close model.Decimal
	Volume, Amount         model.Decimal
	VolumeUnit, AmountUnit model.Unit
}

var minuteHistoryEndpoint = guanchao.NewEndpoint[MinuteHistoryRequest, ReportedMinuteBar]("stock.reported_minute_history", func(q MinuteHistoryRequest) (guanchao.Scope, error) {
	if err := q.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "minute", Dates: &model.DateRange{Start: q.Date, End: q.Date}}, nil
})

// MinuteHistoryEndpoint 获取指定历史交易日的来源分钟线，不查最新分时或逐笔。
func MinuteHistoryEndpoint() *guanchao.Endpoint[MinuteHistoryRequest, ReportedMinuteBar] {
	ep := *minuteHistoryEndpoint
	return &ep
}

// MinuteHistoryAlignment 按已确认的来源标签和日历给出每个应报区间的行下标。
// Rows 与 Windows 一一对应，-1 代表没有唯一记录。At0930 是右标签之外的独立
// 09:30 原报下标，不参与第一根。左标签时同一时刻归入第一根，不另行复制。
type MinuteHistoryAlignment struct {
	MinuteHistoryRequest
	Source, Version, CalendarVersion string
	Label                            Label
	Reference                        string
	Windows                          []model.TimeRange
	Rows, At0930, Unplaced           []int
	Missing                          int
}

// AlignMinuteHistory 仅在已有证据确认标签方向、连续交易与收盘竞价连续分桶后
// 使用。按当日实际安排切分，不跨午休，不把收盘集合竞价截成额外的三分钟线。
// 保留同一次响应的错误，不因对齐成功就确认单位或定稿。
func AlignMinuteHistory(q MinuteHistoryRequest, plan *calendar.Calendar, r model.Result[ReportedMinuteBar], label Label, reference string) (MinuteHistoryAlignment, error) {
	var out MinuteHistoryAlignment
	if err := q.Validate(); err != nil {
		return out, err
	}
	if plan == nil || label != StartLabel && label != EndLabel || strings.TrimSpace(reference) == "" {
		return out, model.ErrInvalidRequest
	}
	info := plan.Info()
	if info.Market != q.ID.Market || info.Venue != q.ID.Venue || info.Zone != "Asia/Shanghai" {
		return out, model.ErrInvalidRequest
	}
	if err := r.Validate(); err != nil {
		return out, err
	}
	if len(r.Records) == 0 {
		return out, errors.Join(model.ErrNotCovered, r.Err())
	}
	m := r.Meta
	if m.Collected == nil || m.Origin != model.OriginRaw || m.Coverage.Market != q.ID.Market || m.Coverage.Dates == nil || !m.Coverage.Dates.Contains(q.Date) {
		return out, model.ErrInvalidResult
	}
	at := m.Collected.Time()
	today, err := model.DateAt(at, info.Zone)
	if err != nil || q.Date >= today || at.After(time.Now()) {
		return out, model.ErrInvalidTime
	}
	day, err := plan.Lookup(q.Date, at)
	if err != nil {
		return out, errors.Join(err, r.Err())
	}
	if _, _, err = day.SessionAt(at); err != nil {
		return out, errors.Join(err, r.Err())
	}
	if day.Status != calendar.Open {
		return out, errors.Join(calendar.ErrOutsideSession, r.Err())
	}
	windows, err := minuteWindows(day, q.Period.width())
	if err != nil {
		return out, errors.Join(err, r.Err())
	}
	v0 := r.Records[0].Value
	out = MinuteHistoryAlignment{MinuteHistoryRequest: q, Source: m.Source, Version: v0.Version, CalendarVersion: day.Version, Label: label, Reference: reference, Windows: windows, Rows: make([]int, len(windows))}
	index := make(map[time.Time]int, len(windows))
	for i, w := range windows {
		t := w.Start
		if label == EndLabel {
			t = w.End
		}
		index[t.UTC()] = i
		out.Rows[i] = -1
	}
	loc, err := time.LoadLocation(info.Zone)
	if err != nil {
		return MinuteHistoryAlignment{}, err
	}
	conflicts := make(map[int]bool)
	for i, rec := range r.Records {
		v := rec.Value
		if v.MinuteHistoryRequest != q || v.Version == "" || v.Version != v0.Version || v.From != v0.From || v.Symbol != v0.Symbol || v.Zone != info.Zone || !v.Received.Time().Equal(at) ||
			rec.Meta != nil && (rec.Meta.Source != m.Source || rec.Meta.Method != m.Method || rec.Meta.Origin != m.Origin || rec.Meta.Collected == nil || !rec.Meta.Collected.Time().Equal(at) || !v.withinHistory(rec.Meta.Coverage)) {
			return MinuteHistoryAlignment{}, model.ErrInvalidResult
		}
		t := v.At.Time().In(loc)
		if model.Date(t.Format(time.DateOnly)) != q.Date {
			return MinuteHistoryAlignment{}, model.ErrInvalidTime
		}
		if label == EndLabel && t.Hour() == 9 && t.Minute() == 30 && t.Second() == 0 && t.Nanosecond() == 0 && t.Equal(windows[0].Start) {
			out.At0930 = append(out.At0930, i)
			continue
		}
		j, ok := index[t.UTC()]
		if !ok {
			out.Unplaced = append(out.Unplaced, i)
			continue
		}
		if prior := out.Rows[j]; prior >= 0 {
			out.Unplaced = append(out.Unplaced, prior)
			out.Rows[j] = -1
			conflicts[j] = true
		}
		if conflicts[j] {
			out.Unplaced = append(out.Unplaced, i)
			continue
		}
		out.Rows[j] = i
	}
	for _, i := range out.Rows {
		if i < 0 {
			out.Missing++
		}
	}
	issues := []error{r.Err()}
	if len(conflicts) > 0 || len(out.At0930) > 1 {
		issues = append(issues, guanchao.ErrKeyConflict)
	}
	if len(out.Unplaced) > 0 {
		issues = append(issues, ErrBarAlignment)
	}
	if out.Missing > 0 {
		issues = append(issues, ErrBarGap)
	}
	if out.Missing == len(out.Rows) {
		issues = append(issues, model.ErrNotCovered)
	} else if len(issues) > 1 {
		issues = append(issues, model.ErrPartial)
	}
	return out, errors.Join(issues...)
}

func (v ReportedMinuteBar) withinHistory(c model.Coverage) bool {
	return c.Market == v.ID.Market && (c.Dates == nil || c.Dates.Contains(v.Date)) && (c.Times == nil || c.Times.Contains(v.At.Time()))
}

func minuteWindows(day calendar.Day, width time.Duration) ([]model.TimeRange, error) {
	var spans []model.TimeRange
	for _, s := range day.Sessions {
		if s.Kind != calendar.Continuous && s.Kind != calendar.ClosingAuction {
			continue
		}
		if n := len(spans); n > 0 && spans[n-1].End.Equal(s.Period.Start) {
			spans[n-1].End = s.Period.End
		} else {
			spans = append(spans, s.Period)
		}
	}
	if len(spans) == 0 {
		return nil, calendar.ErrSessions
	}
	var windows []model.TimeRange
	for _, span := range spans {
		if span.End.Sub(span.Start)%width != 0 {
			return nil, ErrBarAlignment
		}
		for start := span.Start; start.Before(span.End); start = start.Add(width) {
			windows = append(windows, model.TimeRange{Start: start, End: start.Add(width)})
		}
	}
	return windows, nil
}

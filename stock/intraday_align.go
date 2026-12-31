package stock

import (
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MinuteTerms 指明该产品已核实的一分钟标签和应有场次。
// Reference 是交易时段和来源覆盖的公开依据编号，不能从样本首末行猜测。
type MinuteTerms struct {
	Label     Label
	Sessions  []calendar.SessionKind
	Reference string
}

// MinuteSlot 仅记录接收时已开始的应报区间。Row 为原始记录下标，-1 表示没有唯一可用点价。
// InProgress 按接收时刻判断，不表示此前的点价已定稿或该分钟已发生成交。
type MinuteSlot struct {
	Session    calendar.SessionKind
	Period     model.TimeRange
	Row        int
	InProgress bool
}

// IntradaySeries 只对齐上海当地接收日。Earlier 记录其他历史日期，Unplaced 记录
// 日期不明、场次外、重复和缺报等不能放入序列的下标。各次调用分别保留动态末点。
type IntradaySeries struct {
	ID                               model.InstrumentID
	Date                             model.Date
	Received                         time.Time
	Source, Version, CalendarVersion string
	Terms                            MinuteTerms
	Slots                            []MinuteSlot
	Earlier, Unplaced                []int
	Missing                          int // 已结束而没有唯一可用点价的区间数
}

// AlignIntraday 按同一次原始响应和当时可见的交易日历对齐。不会补值，也不把
// 休市日或盘前取得的上一交易日行情当作今日。返回结果时仍保留原报的部分错误。
func AlignIntraday(id model.InstrumentID, plan *calendar.Calendar, r model.Result[IntradayPoint], terms MinuteTerms) (IntradaySeries, error) {
	var out IntradaySeries
	if !validReportedID(id) || plan == nil || terms.Label != StartLabel && terms.Label != EndLabel || len(terms.Sessions) == 0 || strings.TrimSpace(terms.Reference) == "" {
		return out, model.ErrInvalidRequest
	}
	info := plan.Info()
	if info.Market != id.Market || info.Venue != id.Venue || info.Zone != "Asia/Shanghai" {
		return out, model.ErrInvalidRequest
	}
	kinds := map[calendar.SessionKind]bool{}
	for _, k := range terms.Sessions {
		if kinds[k] || k == "" {
			return out, model.ErrInvalidRequest
		}
		kinds[k] = true
	}
	if err := r.Validate(); err != nil {
		return out, err
	}
	if len(r.Records) == 0 {
		return out, errors.Join(model.ErrNotCovered, r.Err())
	}
	m := r.Meta
	if m.Collected == nil || m.Coverage.Market != id.Market || m.Origin != model.OriginRaw {
		return out, model.ErrInvalidResult
	}
	at := m.Collected.Time()
	today, err := model.DateAt(at, info.Zone)
	if err != nil || at.After(time.Now()) {
		return out, model.ErrInvalidTime
	}
	out = IntradaySeries{ID: id, Date: today, Received: at, Source: m.Source, Version: r.Records[0].Value.Version, Terms: terms}
	day, err := plan.Lookup(today, at)
	if err != nil {
		return out, errors.Join(err, r.Err())
	}
	if _, _, err = day.SessionAt(at); err != nil {
		return out, errors.Join(err, r.Err())
	}
	out.CalendarVersion = day.Version
	loc, err := time.LoadLocation(info.Zone)
	if err != nil {
		return out, err
	}
	index := make(map[int64]int)
	for _, s := range day.Sessions {
		if !kinds[s.Kind] {
			continue
		}
		for start := s.Period.Start; start.Before(s.Period.End) && !start.After(at); start = start.Add(time.Minute) {
			end := start.Add(time.Minute)
			if end.After(s.Period.End) {
				return out, ErrBarAlignment
			}
			label := start
			if terms.Label == EndLabel {
				label = end
			}
			index[label.UnixNano()] = len(out.Slots)
			out.Slots = append(out.Slots, MinuteSlot{Session: s.Kind, Period: model.TimeRange{Start: start, End: end}, Row: -1, InProgress: at.Before(end)})
		}
	}
	var issues []error
	reject := func(i int, err error) {
		out.Unplaced = append(out.Unplaced, i)
		issues = append(issues, err)
	}
	seen := make(map[int]int)
	for i, row := range r.Records {
		v := row.Value
		if v.ID != id || v.Version == "" || v.Version != out.Version || v.Zone != info.Zone || v.Currency != model.CurrencyCNY || !v.Received.Time().Equal(at) ||
			row.Meta != nil && (row.Meta.Source != m.Source || row.Meta.Method != m.Method || row.Meta.Origin != m.Origin || row.Meta.Collected == nil || !row.Meta.Collected.Time().Equal(at)) {
			return IntradaySeries{}, model.ErrInvalidResult
		}
		if !v.withinCoverage(m.Coverage) || row.Meta != nil && !v.withinCoverage(row.Meta.Coverage) {
			return IntradaySeries{}, model.ErrInvalidResult
		}
		if v.At == nil || v.Date == "" {
			reject(i, model.ErrTimeUncertain)
			continue
		}
		when := v.At.Time()
		local := when.In(loc)
		d := model.Date(local.Format(time.DateOnly))
		if d != v.Date || v.Clock != local.Format("1504") || when.After(at) {
			reject(i, model.ErrInvalidTime)
			continue
		}
		if d != today {
			out.Earlier = append(out.Earlier, i)
			continue
		}
		j, ok := index[when.UnixNano()]
		if !ok {
			reject(i, ErrBarAlignment)
			continue
		}
		slot := &out.Slots[j]
		if prior, dup := seen[j]; dup {
			if slot.Row != -1 {
				reject(prior, guanchao.ErrKeyConflict)
				slot.Row = -1
			}
			reject(i, guanchao.ErrKeyConflict)
			continue
		}
		seen[j] = i
		if v.Price == nil || v.Price.Sign() <= 0 {
			reject(i, ErrMissingQuote)
			continue
		}
		slot.Row = i
	}
	used := 0
	for _, slot := range out.Slots {
		if slot.Row >= 0 {
			used++
		} else if !slot.InProgress {
			out.Missing++
		}
	}
	if used == 0 {
		issues = append(issues, model.ErrNotCovered)
	}
	if out.Missing > 0 {
		issues = append(issues, ErrBarGap)
	}
	if len(issues) > 0 && used > 0 {
		issues = append(issues, model.ErrPartial)
	}
	return out, errors.Join(append(issues, r.Err())...)
}

func (v IntradayPoint) withinCoverage(c model.Coverage) bool {
	return c.Market == v.ID.Market &&
		(v.Date == "" || c.Dates == nil || c.Dates.Contains(v.Date)) &&
		(v.At == nil || c.Times == nil || c.Times.Contains(v.At.Time()))
}

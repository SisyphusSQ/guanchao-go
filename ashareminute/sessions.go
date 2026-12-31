package ashareminute

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Session 是文件中的常规分钟分桶，与交易所竞价阶段分开。
type Session string

const (
	Morning   Session = "morning"   // 上海时间 09:31 至 11:30 的右标签，不含 09:30 单列。
	Afternoon Session = "afternoon" // 上海时间 13:01 至 15:00 的右标签，含收盘阶段。
)

// QuerySession 在已有快照中选取一天的上午或下午。仅 Minute1 为原生，
// Minute5、Minute15、Minute30、Minute60 均由同一场的原生分钟合成。
// 休市或有明确整日停牌依据时没有可选场次，返回 calendar.ErrOutsideSession。
func (s *Snapshot) QuerySession(ctx context.Context, day model.Date, part Session, period stock.Period) (stock.BarResult, error) {
	if part != Morning && part != Afternoon {
		return stock.BarResult{}, model.ErrInvalidRequest
	}
	switch period {
	case stock.Minute1, stock.Minute5, stock.Minute15, stock.Minute30, stock.Minute60:
	default:
		return stock.BarResult{}, model.ErrUnsupported
	}
	q, err := s.request(model.DateRange{Start: day, End: day})
	if err != nil {
		return stock.BarResult{}, err
	}
	d, err := q.Calendar.Lookup(day, q.AsOf)
	if err != nil {
		return stock.BarResult{}, err
	}
	if d.Status != calendar.Open || q.Halted[day] != "" {
		return stock.BarResult{}, &calendar.DayError{Date: day, Err: calendar.ErrOutsideSession}
	}
	// Open 已核对两个完整分桶。只截取本次查询的副本，避免另一场的缺报影响结果。
	if part == Morning {
		d.Sessions = d.Sessions[:1]
	} else {
		d.Sessions = d.Sessions[1:]
	}
	info := q.Calendar.Info()
	info.Dates = q.Dates
	q.Calendar, err = calendar.New(info, []calendar.Day{d})
	if err != nil {
		return stock.BarResult{}, err
	}
	q.Period = period
	if period == stock.Minute1 {
		return stock.QueryBars(ctx, s.client, s.sel, q)
	}
	return stock.Aggregate(ctx, s.client, s.sel, q, stock.Minute1)
}

// sessions 只为本次快照建立分桶日历，不改调用方的日历或时点选版。
func sessions(ctx context.Context, q *stock.BarRequest) (map[model.Date]*tradingDay, error) {
	info := q.Calendar.Info()
	page, err := q.Calendar.FetchPage(ctx, calendar.Request{Market: info.Market, Venue: info.Venue, Zone: info.Zone, Dates: q.Dates, AsOf: q.AsOf}, "")
	if err != nil {
		return nil, err
	}
	days := make([]calendar.Day, 0, len(page.Result.Records))
	out := make(map[model.Date]*tradingDay)
	for _, rec := range page.Result.Records {
		day := rec.Value
		if day.Status == calendar.Open && q.Halted[day.Date] == "" {
			day.Sessions = buckets(day)
			if len(day.Sessions) == 0 {
				return nil, &calendar.DayError{Date: day.Date, Err: calendar.ErrSessions}
			}
			out[day.Date] = &tradingDay{}
		}
		days = append(days, day)
	}
	if len(out) == 0 {
		return nil, model.ErrNotCovered
	}
	info.Dates = q.Dates
	q.Calendar, err = calendar.New(info, days)
	return out, err
}

// 来源把连续交易和收盘集合竞价合在下午两小时内，开盘竞价和盘后不在两个分桶中。
// 只接受已核实的完整场次，不能把半日市、临时调整或未知安排补为常规日。
func buckets(day calendar.Day) []calendar.Session {
	z, _ := time.ParseInLocation(time.DateOnly, string(day.Date), utc8)
	match := func(s calendar.Session, start, end int) bool {
		return s.Period.Start.Equal(z.Add(time.Duration(start)*time.Minute)) && s.Period.End.Equal(z.Add(time.Duration(end)*time.Minute))
	}
	s := day.Sessions
	if len(s) == 2 && match(s[0], morningStart, morningEnd) && match(s[1], pmStart, pmEnd) {
		return s
	}
	if len(s) == 5 && s[4].Kind == calendar.AfterHours && match(s[4], 15*60+5, 15*60+30) {
		s = s[:4]
	}
	if len(s) != 4 || s[0].Kind != calendar.OpeningAuction || !match(s[0], 9*60+15, 9*60+25) ||
		s[1].Kind != calendar.Continuous || !match(s[1], morningStart, morningEnd) ||
		s[2].Kind != calendar.Continuous || !match(s[2], pmStart, 14*60+57) ||
		s[3].Kind != calendar.ClosingAuction || !match(s[3], 14*60+57, pmEnd) {
		return nil
	}
	return []calendar.Session{
		{Kind: "minute_bars", Period: s[1].Period},
		{Kind: "minute_bars", Period: model.TimeRange{Start: s[2].Period.Start, End: s[3].Period.End}},
	}
}

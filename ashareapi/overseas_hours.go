package ashareapi

import (
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// USIndexCalendar 对齐美股指数对应的常规市场时段，不代表交易场所或指数定稿时间。
const USIndexCalendar model.Venue = "US_INDEX"

// RegularPrice 把来源价格的日期和截止时应该已结束的常规交易日并列。
// End 为日历中该交易日的常规结束边界。它不代表该笔行情的成交、发布或定稿时刻。
type RegularPrice struct {
	Expected model.Date
	End      time.Time
	Price    *OverseasPrice `json:",omitempty"`
}

// LatestRegular 在单次响应里定位截止时刻前已结束常规时段的最近一期原报。
// 日历必须与该产品和时区相同，连续交易及收盘竞价计入常规时段，延长时段不计。
// 若预期日期缺价或采集仍在盘中，会同时返回可用的旧日价格和 ErrNotCovered。
// 来源标旧或降级时保留原报，同时用 ErrNotCovered 指明时效未满足。
// 获取晚于截止时刻的响应不可用于复原历史。不会把收市后拿到的 last 当作定稿价。
func LatestRegular(r model.Result[OverseasPrice], cal *calendar.Calendar, cutoff time.Time) (RegularPrice, error) {
	var out RegularPrice
	if cal == nil || cutoff.IsZero() {
		return out, model.ErrInvalidRequest
	}
	if err := r.Validate(); err != nil {
		return out, err
	}
	if len(r.Records) == 0 {
		return out, errors.Join(model.ErrNotCovered, r.Err())
	}
	info := cal.Info()
	first := r.Records[0].Value
	venue := first.Venue
	if first.Asset == model.AssetIndex {
		venue = USIndexCalendar
	}
	if info.Zone != first.Zone || info.Market != first.Market || info.Venue != venue {
		return out, model.ErrInvalidRequest
	}
	received := first.Received.Time()
	if received.IsZero() || received.After(cutoff) || r.Meta.Collected == nil || !r.Meta.Collected.Time().Equal(received) {
		return out, model.ErrTimeUncertain
	}
	day, err := model.DateAt(cutoff, info.Zone)
	if err != nil {
		return out, err
	}
	d, err := cal.Previous(day, true, cutoff)
	if err != nil {
		return out, err
	}
	end, err := regularEnd(d, info.Zone)
	if err != nil {
		return out, err
	}
	if end.After(cutoff) {
		d, err = cal.Previous(d.Date, false, cutoff)
		if err != nil {
			return out, err
		}
		end, err = regularEnd(d, info.Zone)
		if err != nil {
			return out, err
		}
	}
	out.Expected, out.End = d.Date, end
	byDate := make(map[model.Date]OverseasPrice, len(r.Records))
	earliest := first.Date
	for _, rec := range r.Records {
		v := rec.Value
		if v.Symbol != first.Symbol || !v.Received.Time().Equal(received) {
			return out, model.ErrInvalidResult
		}
		if _, ok := byDate[v.Date]; ok {
			return out, model.ErrVersionConflict
		}
		earliest = min(earliest, v.Date)
		byDate[v.Date] = v
	}
	// 已报告缓存年龄时，服务取数时刻还可能早于本次采集。
	observed := received
	if first.ServiceAge != nil {
		observed = received.Add(-*first.ServiceAge)
	}
	for {
		if v, ok := byDate[d.Date]; ok && !end.After(observed) {
			out.Price = &v
			if v.Date != out.Expected || v.ServiceStale || v.Degraded {
				return out, errors.Join(model.ErrNotCovered, r.Err())
			}
			return out, r.Err()
		}
		// 有限响应窗口外停止，不越过未知日历去猜上一场。
		if d.Date <= earliest {
			return out, errors.Join(model.ErrNotCovered, r.Err())
		}
		d, err = cal.Previous(d.Date, false, cutoff)
		if err != nil {
			return out, err
		}
		end, err = regularEnd(d, info.Zone)
		if err != nil {
			return out, err
		}
	}
}

func regularEnd(day calendar.Day, zone string) (time.Time, error) {
	var end time.Time
	for _, s := range day.Sessions {
		if s.Kind == calendar.Continuous || s.Kind == calendar.ClosingAuction {
			end = s.Period.End
		}
	}
	if end.IsZero() {
		return time.Time{}, calendar.ErrSessions
	}
	local, err := model.DateAt(end, zone)
	if err != nil || local != day.Date {
		return time.Time{}, calendar.ErrConflict
	}
	return end, nil
}

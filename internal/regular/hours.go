// Package regular 依已知日历定位当地已结束的常规场次，不推定行情已定稿。
package regular

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Latest 使用截止时可见的日历，遇到未发布、缺日或时段不明即返回错误。
func Latest(cal *calendar.Calendar, cutoff time.Time) (calendar.Day, time.Time, error) {
	if cal == nil || cutoff.IsZero() {
		return calendar.Day{}, time.Time{}, model.ErrInvalidRequest
	}
	zone := cal.Info().Zone
	day, err := model.DateAt(cutoff, zone)
	if err != nil {
		return calendar.Day{}, time.Time{}, err
	}
	d, err := cal.Previous(day, true, cutoff)
	if err != nil {
		return calendar.Day{}, time.Time{}, err
	}
	end, err := End(d, zone)
	if err != nil {
		return calendar.Day{}, time.Time{}, err
	}
	if end.After(cutoff) {
		d, err = cal.Previous(d.Date, false, cutoff)
		if err != nil {
			return calendar.Day{}, time.Time{}, err
		}
		end, err = End(d, zone)
		if err != nil {
			return calendar.Day{}, time.Time{}, err
		}
	}
	return d, end, nil
}

// End 只计连续交易和收盘竞价，排除盘后及可能跨午夜的延长时段。
func End(day calendar.Day, zone string) (time.Time, error) {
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

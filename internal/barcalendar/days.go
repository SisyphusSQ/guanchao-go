// Package barcalendar 为股票原报和合成窗口核对整日停牌与场所日历。
package barcalendar

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Days 返回应报日和明确休市却被列作停牌的日期，两者都按日期升序。
// 缺失、未披露或日历自身冲突的日期仍由日历报告，不从缺少开市记录反推休市。
func Days(ctx context.Context, c *calendar.Calendar, dates model.DateRange, asOf time.Time, halted map[model.Date]string) (model.Result[calendar.Day], []model.Date, error) {
	if len(halted) == 0 {
		days, err := c.TradingDays(ctx, dates, asOf)
		return days, nil, err
	}
	// 只读取一次本地日历。TradingDays 会过滤休市日，无法保留这类矛盾。
	info := c.Info()
	page, err := c.FetchPage(ctx, calendar.Request{Market: info.Market, Venue: info.Venue, Zone: info.Zone, Dates: dates, AsOf: asOf}, "")
	days := page.Result
	days.Records = days.Records[:0]
	var conflicts []model.Date
	for _, r := range page.Result.Records {
		d := r.Value
		if halted[d.Date] != "" {
			if d.Status != calendar.Open {
				conflicts = append(conflicts, d.Date)
			}
		} else if d.Status == calendar.Open {
			days.Records = append(days.Records, r)
		}
	}
	return days, conflicts, err
}

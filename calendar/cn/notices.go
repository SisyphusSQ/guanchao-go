package cn

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 同一年三所的通知分别核对，只有公告日与休市区间均一致才共用日期。
// id 保留各原文页面编号。核对入口见 docs/cn-calendar.md。
type notice struct {
	year      int
	published model.Date
	id        map[model.Venue]string
	holidays  []closure
}

type closure struct {
	start, end model.Date
}

func (n notice) status(date model.Date, weekday time.Weekday) calendar.Status {
	for _, c := range n.holidays {
		if c.start <= date && date <= c.end {
			return calendar.Holiday
		}
	}
	// 节假日调休上班的周末，交易所仍按休市处理。
	if weekday == time.Saturday || weekday == time.Sunday {
		return calendar.Weekend
	}
	return calendar.Open
}

var notices = []notice{
	{
		year: 2024, published: "2023-12-26",
		id: map[model.Venue]string{
			model.VenueXSHG: "sse-5733939", model.VenueXSHE: "szse-605108", model.VenueBJSE: "bse-200020259",
		},
		holidays: []closure{
			{"2023-12-30", "2024-01-01"},
			{"2024-02-09", "2024-02-17"},
			{"2024-04-04", "2024-04-06"},
			{"2024-05-01", "2024-05-05"},
			{"2024-06-10", "2024-06-10"},
			{"2024-09-15", "2024-09-17"},
			{"2024-10-01", "2024-10-07"},
		},
	},
	{
		year: 2025, published: "2024-12-23",
		id: map[model.Venue]string{
			model.VenueXSHG: "sse-10767108", model.VenueXSHE: "szse-611283", model.VenueBJSE: "bse-200024437",
		},
		holidays: []closure{
			{"2025-01-01", "2025-01-01"},
			{"2025-01-28", "2025-02-04"},
			{"2025-04-04", "2025-04-06"},
			{"2025-05-01", "2025-05-05"},
			{"2025-05-31", "2025-06-02"},
			{"2025-10-01", "2025-10-08"},
		},
	},
	{
		year: 2026, published: "2025-12-22",
		id: map[model.Venue]string{
			model.VenueXSHG: "sse-10802510", model.VenueXSHE: "szse-618087", model.VenueBJSE: "bse-200027428",
		},
		holidays: []closure{
			{"2026-01-01", "2026-01-03"},
			{"2026-02-15", "2026-02-23"},
			{"2026-04-04", "2026-04-06"},
			{"2026-05-01", "2026-05-05"},
			{"2026-06-19", "2026-06-21"},
			{"2026-09-25", "2026-09-27"},
			{"2026-10-01", "2026-10-07"},
		},
	},
	{
		year: 2027, published: "2026-12-23",
		id: map[model.Venue]string{
			model.VenueXSHG: "sse-10841920", model.VenueXSHE: "szse-624535", model.VenueBJSE: "bse-200030305",
		},
		holidays: []closure{
			{"2027-01-01", "2027-01-03"},
			{"2027-02-05", "2027-02-13"},
			{"2027-04-03", "2027-04-05"},
			{"2027-05-01", "2027-05-05"},
			{"2027-06-09", "2027-06-09"},
			{"2027-09-15", "2027-09-15"},
			{"2027-10-01", "2027-10-07"},
		},
	},
}

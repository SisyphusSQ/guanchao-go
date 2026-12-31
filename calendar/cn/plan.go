// Package cn 按沪深北各所年度通知和股票交易规则计算场所计划。
// 计划不代表事后开市实况、单只股票可交易状态或自动更新的日历。
package cn

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	zone                   = "Asia/Shanghai"
	revisedOn   model.Date = "2026-04-24"
	effectiveOn model.Date = "2026-07-06"
)

// Plan 返回指定场所 2024 至 2027 年的 A 股常规计划。
// revisions 为调用方另行核实的整日修订，保留原版 Published，填写 Revised、Version 和 Reason。
// 临时调整须给出调整后全部场次。开市但不知时段时留空，查询场次将返回 calendar.ErrSessions。
func Plan(venue model.Venue, revisions ...calendar.Day) (*calendar.Calendar, error) {
	switch venue {
	case model.VenueXSHG, model.VenueXSHE, model.VenueBJSE:
	default:
		return nil, model.ErrUnsupported
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	info := calendar.Info{
		Market: model.MarketCN, Venue: venue, Zone: zone, Source: "cn-stock-plan",
		Method: model.MethodCompute, Origin: model.OriginDerived,
		Dates: model.DateRange{Start: "2024-01-01", End: "2027-12-31"},
	}
	priorRule := "-2023"
	if venue == model.VenueBJSE {
		priorRule = "-2021"
	}
	var days []calendar.Day
	special := make(map[model.Date]bool, len(revisions))
	for _, revision := range revisions {
		if revision.Revised == nil || revision.Version == "" || revision.Reason == "" || revision.Status == calendar.Unpublished {
			return nil, &calendar.DayError{Date: revision.Date, Err: model.ErrInvalidRequest}
		}
		// 通用日历允许夜盘。这里的股票场次必须属于修订的上海自然日。
		for _, s := range revision.Sessions {
			if s.Period.Start.In(loc).Format(time.DateOnly) != string(revision.Date) ||
				s.Period.End.In(loc).Format(time.DateOnly) != string(revision.Date) {
				return nil, &calendar.DayError{Date: revision.Date, Err: model.ErrInvalidTime}
			}
		}
		// 专项安排早于常规规则公布时，后者不能撤销已经明确的整日调整。
		// 时间窗重叠时保留两版，由可知时间判断冲突，不能猜测发布顺序。
		window, err := revision.Revised.DatesIn(zone)
		if err != nil {
			return nil, &calendar.DayError{Date: revision.Date, Err: err}
		}
		if window.End < revisedOn {
			special[revision.Date] = true
		}
		days = append(days, revision)
	}
	for _, n := range notices {
		id := n.id[venue]
		if id == "" {
			continue // 不按另一场所的文件推断，区间中对应的年份保留缺口。
		}
		start := time.Date(n.year, 1, 1, 0, 0, 0, 0, loc)
		for at := start; at.Year() == n.year; at = at.AddDate(0, 0, 1) {
			date := model.Date(at.Format(time.DateOnly))
			day := calendar.Day{
				Date: date, Version: id, Published: model.Publication{Day: n.published, Zone: zone},
				Status: n.status(date, at.Weekday()),
			}
			if day.Status != calendar.Open {
				days = append(days, day)
				continue
			}
			day.Sessions = auctions(at)
			// 年度计划先于 2026 版规则公开。查询更早的可知结果时，保留原有竞价安排。
			if n.published < revisedOn {
				original := day
				original.Version += priorRule
				days = append(days, original)
				if special[date] {
					continue
				}
			}
			if date >= effectiveOn {
				day.Version += "-2026"
				if n.published < revisedOn {
					day.Revised = &model.Publication{Day: revisedOn, Zone: zone}
				}
				// 北证公告〔2026〕17 号明确盘后条款另行实施。
				if venue != model.VenueBJSE {
					day.Sessions = append(day.Sessions, session(at, calendar.AfterHours, 15, 5, 15, 30))
				}
				days = append(days, day)
			}
		}
	}
	return calendar.New(info, days)
}

func auctions(at time.Time) []calendar.Session {
	return []calendar.Session{
		session(at, calendar.OpeningAuction, 9, 15, 9, 25),
		session(at, calendar.Continuous, 9, 30, 11, 30),
		session(at, calendar.Continuous, 13, 0, 14, 57),
		session(at, calendar.ClosingAuction, 14, 57, 15, 0),
	}
}

func session(at time.Time, kind calendar.SessionKind, startHour, startMinute, endHour, endMinute int) calendar.Session {
	hm := func(h, m int) time.Time {
		return time.Date(at.Year(), at.Month(), at.Day(), h, m, 0, 0, at.Location())
	}
	return calendar.Session{
		Kind:   kind,
		Period: model.TimeRange{Start: hm(startHour, startMinute), End: hm(endHour, endMinute)},
	}
}

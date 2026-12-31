package szse

import (
	"context"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ConfirmedMonth 把深交所休市通知原件与独立核实的同月全市场交易日数配对。
// Month 和 CountVersion 取自日数依据，不能由通知推算。Confirmed 是两份依据
// 核齐后本次派生版本的可知日，不能倒填到月末或更早的通知日。
type ConfirmedMonth struct {
	Notice       File
	Month        string
	TradingDays  int
	CountVersion string
	Confirmed    model.Date
}

// ReadConfirmed 按深交所交易规则第 2.3.1 条核对已结束月份。
// 调用方须确认规则适用、日期范围和独立日数出处，不能传入预计日数。
// 原有 Read 不使用这一推导。若有未解释的差异，不返回可查询快照。
func ReadConfirmed(ctx context.Context, use admission.Use, months ...ConfirmedMonth) (Result, error) {
	files := make([]File, len(months))
	for i, m := range months {
		files[i] = m.Notice
	}
	return read(ctx, use, files, months)
}

func (m ConfirmedMonth) validate(dates model.DateRange) error {
	if m.Notice.Format != HolidayHTML {
		return ErrFormat
	}
	if m.Month != m.Notice.Month {
		return ErrMonth
	}
	// 2023 年修订于 4 月 10 日生效，首个整月为 5 月。2026 年修订沿用同一交易周。
	if dates.Start < "2023-05-01" {
		return model.ErrUnsupported
	}
	if m.Confirmed.Validate() != nil || m.Confirmed <= dates.End || m.Confirmed < m.Notice.Published {
		return model.ErrInvalidTime
	}
	if m.TradingDays <= 0 || m.TradingDays > 31 || !publicVersion.MatchString(m.CountVersion) {
		return ErrIncomplete
	}
	return nil
}

func (r *Result) confirm(index, first int, dates model.DateRange, m ConfirmedMonth) *Location {
	// 不能用总数消解同日冲突，也不能覆盖通知中已有的休市类型、复市日或发布时间。
	stated := make(map[model.Date]Row)
	for _, row := range r.Rows[first:] {
		if prev, ok := stated[row.Date]; ok {
			cause := ErrDuplicate
			if row.Status != prev.Status || row.Reason != prev.Reason {
				cause = calendar.ErrConflict
			}
			return &Location{File: index, Number: row.Number, First: prev.Number, Date: row.Date, Field: "duplicate", cause: cause}
		}
		stated[row.Date] = row
	}

	// 交易周和公告只给出可能交易的日期集合。只有独立日数恰好等于集合大小，
	// 才能唯一确定每个日期。少一天也不能任选日期补齐。
	var extra []Row
	possible := 0
	for day := dates.Start; ; day, _ = day.AddDays(1) {
		dt, _ := time.Parse(time.DateOnly, string(day))
		weekend := dt.Weekday() == time.Saturday || dt.Weekday() == time.Sunday
		if row, ok := stated[day]; ok {
			if row.Status == calendar.Weekend && !weekend || row.Status == calendar.Open && weekend {
				return &Location{File: index, Number: row.Number, Date: day, Field: "tradingWeek", cause: calendar.ErrConflict}
			}
			if row.Status == calendar.Open {
				possible++
			}
		} else {
			derived := Row{File: index, Date: day, Format: HolidayHTML, Published: m.Confirmed, Version: m.CountVersion}
			if weekend {
				derived.Status, derived.Reason = calendar.Weekend, "交易规则第 2.3.1 条"
			} else {
				derived.Status, derived.Reason = calendar.Open, "交易规则、休市通知及全市场交易日数核齐"
				possible++
			}
			extra = append(extra, derived)
		}
		if day == dates.End {
			break
		}
	}
	if possible > m.TradingDays {
		return &Location{File: index, Field: "tradingDays", cause: ErrIncomplete}
	}
	if possible < m.TradingDays {
		return &Location{File: index, Field: "tradingDays", cause: calendar.ErrConflict}
	}
	r.Headers[index-1] = map[string]string{
		"noticeVersion": m.Notice.Version, "noticePublished": string(m.Notice.Published),
		"month": m.Month, "tradingDays": strconv.Itoa(m.TradingDays),
		"countVersion": m.CountVersion, "confirmed": string(m.Confirmed),
	}
	r.Rows = append(r.Rows, extra...)
	return nil
}

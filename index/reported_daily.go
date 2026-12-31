package index

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportedDailyRequest 按已核实的场所行情标识和严格升序的应有日取数。
// 只检查 Days 中的日期。两个选定日期之间的其他交易日不参与本次查询。
type ReportedDailyRequest struct {
	ID   model.InstrumentID
	Days []model.Date
}

// Validate 检查场所、指数类型及日期序列，不推断标识的实际有效期。
func (q ReportedDailyRequest) Validate() error {
	if _, err := detailScope(q.ID); err != nil || !validDays(q.Days) {
		return model.ErrInvalidRequest
	}
	return nil
}

// ReportedDay 保留来源按日、按场所标识提供的原始点位，不能确定编制版本或可知时间。
// 四价以点计。RawVolume、RawAmount 是未确认单位和统计范围的原数，不能直接相加或折算。
type ReportedDay struct {
	ID                     model.InstrumentID
	Symbol, Zone, Version  string
	Day                    model.Date
	Open, High, Low, Close *model.Decimal
	RawVolume, RawAmount   *model.Decimal
}

// ErrUnverifiedTurnover 表示日线确有原报量额，但单位或统计范围不足以确认。
var ErrUnverifiedTurnover = errors.New("index: turnover units or coverage unconfirmed")

var reportedDailyEndpoint = guanchao.NewEndpoint[ReportedDailyRequest, ReportedDay]("index.reported_daily", func(q ReportedDailyRequest) (guanchao.Scope, error) {
	if err := q.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}}, nil
})

// ReportedDailyEndpoint 读取来源当前提供的历史日线，不将当前回查结果视为当时已知。
func ReportedDailyEndpoint() *guanchao.Endpoint[ReportedDailyRequest, ReportedDay] {
	ep := *reportedDailyEndpoint
	return &ep
}

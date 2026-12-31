package meoz

import (
	"context"
	"encoding/json"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportedSuspension 保留 suspend 四列和已由调用方独立核实的单日身份。
// 原报没有场所、停牌事由、正式公告或实际恢复的确认依据。
type ReportedSuspension struct {
	ID model.InstrumentID
	Suspension
}

func (r ReportedSuspension) rowScope() (*model.InstrumentID, model.Date, bool) {
	_, d, missing := r.Suspension.rowScope()
	return &r.ID, d, missing
}

func (q StockDayQuery) decodeSuspension(raw json.RawMessage, cols map[string]int) (ReportedSuspension, error) {
	var out ReportedSuspension
	v, err := decodeSuspension(raw, cols)
	if err != nil {
		return out, err
	}
	if v.Symbol != q.ID.Code {
		return out, model.ErrInvalidInstrumentID
	}
	if v.Day != q.Day {
		return out, model.ErrInvalidTime
	}
	return ReportedSuspension{ID: q.ID, Suspension: v}, nil
}

var suspensionEP = guanchao.NewEndpoint[StockDayQuery, ReportedSuspension]("security.reported_suspension", StockDayQuery.scope)

// SuspensionEndpoint 返回单券当日停复牌原报。类型及原报时段不能自动生成正式事件。
func SuspensionEndpoint() *guanchao.Endpoint[StockDayQuery, ReportedSuspension] {
	ep := *suspensionEP
	return &ep
}

func fetchSuspension(ctx context.Context, origin string, q StockDayQuery) (guanchao.Page[ReportedSuspension], error) {
	return dayPage(ctx, origin, q, Suspensions, suspensionFields, q.decodeSuspension)
}

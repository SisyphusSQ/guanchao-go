package ricequant

import (
	"context"
	"strings"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/rqwire"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// StatusQuery 选择一只已核历史身份的沪深股票和变动日闭区间。
type StatusQuery struct {
	ID    model.InstrumentID
	Dates model.DateRange
}

func (q StatusQuery) scope() (gc.Scope, error) {
	s, err := stockScope(q.ID)
	if err != nil {
		return gc.Scope{}, err
	}
	if q.Dates.Validate() != nil {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	s.Dates = &q.Dates
	return s, nil
}

// ReportedStatus 保留原报的变动日、类型和原因，不从说明文字生成正式事件。
// Date 不能用作公告日期。类型与事由空字符串表示缺报。
type ReportedStatus struct {
	ID           model.InstrumentID
	Symbol, Zone string
	Date         model.Date
	Type, Reason string
}

var statusEP = gc.NewEndpoint[StatusQuery, ReportedStatus]("security.reported_status_changes", StatusQuery.scope)

// StatusEndpoint 逐行读取证券状态变动原因。
func StatusEndpoint() *gc.Endpoint[StatusQuery, ReportedStatus] { ep := *statusEP; return &ep }

func fetchStatus(ctx context.Context, q StatusQuery, cursor string) (gc.Page[ReportedStatus], error) {
	req := rqwire.Request{Method: rqwire.Status, Start: string(q.Dates.Start), End: string(q.Dates.End)}
	return readEvents(ctx, cursor, q.ID, &q.Dates, req, []string{"change_type", "change_reason"}, func(day model.Date, get func(string) string) (ReportedStatus, bool, error) {
		r := ReportedStatus{ID: q.ID, Symbol: get("order_book_id"), Zone: "Asia/Shanghai", Date: day, Type: get("change_type"), Reason: get("change_reason")}
		return r, strings.TrimSpace(r.Type) == "" || strings.TrimSpace(r.Reason) == "", nil
	})
}

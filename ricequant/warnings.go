package ricequant

import (
	"context"
	"strings"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/rqwire"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// WarningChanges 为本人已获权的单券特别处理、变更和撤销原报。源方法不支持日期过滤。
const WarningChanges Product = rqwire.Warnings

// ReportedWarning 保留单项原报，不能据此判定所有事项已经撤销。
// Symbol 是场所完整代码，Name 是原报证券简称。空字符串和空日期表明资料缺失。
type ReportedWarning struct {
	ID                 model.InstrumentID
	Symbol, Name, Zone string
	Effective          model.Date
	Informed           model.Date `json:",omitempty"`
	Type, Description  string
}

var warningEP = gc.NewEndpoint[model.InstrumentID, ReportedWarning]("security.reported_warning_changes", stockScope)

// WarningEndpoint 返回一只股票所报的特别处理变更。使用前须核实单券历史查询权益和流量。
func WarningEndpoint() *gc.Endpoint[model.InstrumentID, ReportedWarning] {
	ep := *warningEP
	return &ep
}

func fetchWarning(ctx context.Context, id model.InstrumentID, cursor string) (gc.Page[ReportedWarning], error) {
	req := rqwire.Request{Method: rqwire.Warnings}
	return readEvents(ctx, cursor, id, nil, req, []string{"info_date", "symbol", "type", "description"}, func(day model.Date, get func(string) string) (ReportedWarning, bool, error) {
		v := ReportedWarning{ID: id, Symbol: get("order_book_id"), Name: get("symbol"), Zone: "Asia/Shanghai", Effective: day, Type: get("type"), Description: get("description")}
		if s := get("info_date"); s != "" {
			d, err := model.ParseDate(s)
			if err != nil {
				return v, false, model.ErrInvalidTime
			}
			v.Informed = d
		}
		missing := v.Informed == "" || strings.TrimSpace(v.Type) == "" || strings.TrimSpace(v.Description) == "" || strings.TrimSpace(v.Name) == ""
		return v, missing, nil
	})
}

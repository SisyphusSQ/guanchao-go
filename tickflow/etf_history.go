package tickflow

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// ETFHistoryConfig 是匿名单跳历史查询配置，与实时账户、推送权限分开。
type ETFHistoryConfig IndexConfig

// String 隐藏传输和回调。
func (ETFHistoryConfig) String() string { return "tickflow.ETFHistoryConfig" }

// GoString 隐藏调试配置。
func (c ETFHistoryConfig) GoString() string { return c.String() }

// NewETFHistoryClient 限本人非商业研究，读取 2024 年起的沪深 ETF 已结束日线原报收盘。
// confirmedCNY 是已独立确认的人民币计价 ETF 及连续有效区间，不能从代码猜测身份。
// 来源未附正式定稿和逐日发布时间。接口不提供复权、IOPV 或基金单位净值。
func NewETFHistoryClient(config ETFHistoryConfig, confirmedCNY map[model.InstrumentID]model.DateRange, options ...guanchao.Option) (*guanchao.Client, error) {
	h := dailyHistory[etf.ReportedClose]{asset: model.AssetETF, missing: etf.MissingClose, read: readETFClose}
	c, err := h.setup(IndexConfig(config), confirmedCNY, func(id model.InstrumentID, _ model.Date) error {
		return fundseries.Candidate(id)
	}, options...)
	if err != nil {
		return nil, err
	}
	fetch := func(ctx context.Context, q etf.CloseRequest, cursor string) (guanchao.Page[etf.ReportedClose], error) {
		return h.fetchDaily(ctx, q.ID, q.Days, cursor)
	}
	const uses = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, etf.ReportedCloseEndpoint(), Source, model.MethodOnline, h.scopes, builtin.Bind(Source, model.MethodOnline, fetch), uses); err != nil {
		return nil, err
	}
	return c, nil
}

func readETFClose(row historyRow, out *model.Result[etf.ReportedClose]) (etf.ReportedClose, bool) {
	raw := row.col.Close[row.i]
	n, err := (table.Cell{Raw: string(raw)}).Decimal()
	if err != nil || n.Sign() <= 0 {
		cause := model.NewError(model.ErrData, etf.InvalidPrice)
		if string(raw) == "null" {
			cause = model.NewError(model.ErrNotCovered, etf.MissingClose)
		}
		out.Failures = append(out.Failures, failure(row.id, model.DateRange{Start: row.day, End: row.day}, "close", cause))
		return etf.ReportedClose{}, false
	}
	return etf.ReportedClose{ID: row.id, Day: row.day, Symbol: row.symbol, Zone: zone, Version: Version, Received: *out.Meta.Collected, Basis: stock.Unadjusted, Status: stock.Provisional, Close: model.Value{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}}, true
}

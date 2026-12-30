package quotereport

import (
	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/etf"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// ETFPage 复用单券报价检查。手数未取得份额规格时保持原数，不套用每手股数。
func ETFPage(source string, v stock.ReportedQuote) (guanchao.Page[etf.ReportedQuote], error) {
	var page guanchao.Page[etf.ReportedQuote]
	raw, err := Page(source, v)
	if err != nil {
		return page, err
	}
	r := &page.Result
	r.Meta, r.Failures, r.Completeness = raw.Result.Meta, raw.Result.Failures, raw.Result.Completeness
	row := raw.Result.Records[0]
	r.Records = []model.Record[etf.ReportedQuote]{{Value: etf.ReportedQuote{ReportedQuote: row.Value}}}
	fail := func(field string, kind model.ErrorKind, cause error) {
		r.Failures = append(r.Failures, model.Failure{Instrument: &v.ID, Object: field, Coverage: r.Meta.Coverage, Err: model.NewError(kind, cause)})
		r.Completeness = model.Partial
	}
	if size := v.Fields.Volume; size != nil && size.Number != nil && size.Unit == model.UnitLot && v.Lot == nil {
		fail("lot", model.ErrNotCovered, model.ErrUnitMismatch)
	}
	if v.ServiceStale || v.Degraded {
		fail("cache", model.ErrNotCovered, nil)
	}
	if v.Reason == "rate_limited" || v.Reason == "upstream_rate_limited" || v.RetryAfter != nil && *v.RetryAfter > 0 {
		fail("availability", model.ErrRateLimited, nil)
	}
	return page, nil
}

package quotereport

import (
	"fmt"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// BookPage 核验同次取得的五档盘口。缺列、空值和未知单位均保留原报，不移动后续档号。
func BookPage(source string, b stock.ReportedBook, precision model.TimePrecision) (guanchao.Page[stock.ReportedBook], error) {
	var page guanchao.Page[stock.ReportedBook]
	v := &b.Snapshot
	if v.At == nil || v.At.String() == "" || v.At.Time().After(v.Received.Time()) {
		return page, model.NewError(model.ErrData, model.ErrInvalidTime)
	}
	v.Zone = "Asia/Shanghai"
	day, err := model.DateAt(v.At.Time(), v.Zone)
	if err != nil {
		return page, err
	}
	v.Date = day
	out := &page.Result
	out.Meta = model.Provenance{Source: source, Origin: model.OriginRaw, Method: model.MethodOnline, Precision: precision, Collected: &v.Received,
		Coverage: model.Coverage{Market: v.ID.Market, Dates: &model.DateRange{Start: day, End: day}}}
	out.Completeness = model.Complete
	fail := func(field string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: field, Instrument: &v.ID, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
		out.Completeness = model.Partial
	}
	if v.ServiceStale || v.Degraded {
		fail("cache", model.ErrNotCovered, nil)
	}
	if v.Reason == "rate_limited" || v.Reason == "upstream_rate_limited" || v.RetryAfter != nil && *v.RetryAfter > 0 {
		fail("availability", model.ErrRateLimited, nil)
	}
	for _, side := range []struct {
		name   string
		levels *[5]stock.ReportedLevel
	}{{"bid", &b.Bids}, {"ask", &b.Asks}} {
		for i := range side.levels {
			l := &side.levels[i]
			name := fmt.Sprintf("%s.%d", side.name, i+1)
			p, n := l.Price, l.Quantity
			if p == nil || p.Number == nil || n == nil || n.Number == nil {
				fail(name, model.ErrNotCovered, stock.ErrBookDepth)
			} else if (p.Number.Sign() == 0) != (n.Number.Sign() == 0) {
				fail(name, model.ErrData, model.ErrInvalidValue)
			}
			if n == nil || n.Number == nil {
				continue
			}
			c, err := n.Convert(model.UnitShare, v.Lot)
			switch {
			case err != nil:
				fail(name+".shares", model.ErrNotCovered, err)
			case !c.Normalized.Number.Rat().IsInt():
				fail(name+".shares", model.ErrData, model.ErrInvalidValue)
			default:
				l.Shares = c.Normalized.Number
			}
		}
	}
	out.Records = []model.Record[stock.ReportedBook]{{Value: b}}
	return page, nil
}

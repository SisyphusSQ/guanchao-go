package ashareapi

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// SectorMinute 是已获标准版或以上权限的单板块分时，按返回行计费。
const SectorMinute Product = "sector_minute"

// SectorMinuteQuery 仅接受当日 1 或近五个交易日 5，不能把 2 到 4 自动扩到 5。
// 一次可返回多个交易日的整段分时，请事先核实账户和按条计费预算。
type SectorMinuteQuery struct {
	Code string
	Days int
}

// SectorPoint 是分时原报。Clock 保留上海时间 HHMM。无业务日时 Date 为空。
// Price 为点位，RawCumulativeVolume 是累计原数，单位待核，不差分。板块未提供成交金额。
type SectorPoint struct {
	AccountDelivery
	Code, Zone, Clock          string
	Date                       model.Date `json:",omitempty"`
	Price, RawCumulativeVolume *model.Decimal
}

// MinuteLabel 返回上海时区的分钟标签。只精确到分钟，不是成交秒或发布时间。
// 当日档未回显业务日时返回 model.ErrTimeUncertain。
func (p SectorPoint) MinuteLabel() (time.Time, error) {
	return minuteLabel(p.Date, p.Clock, sectorZone)
}

var sectorMinuteEndpoint = guanchao.NewEndpoint[SectorMinuteQuery, SectorPoint]("sector.reported_minute", func(q SectorMinuteQuery) (guanchao.Scope, error) {
	if q.Days != 1 && q.Days != 5 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return sectorScope(q.Code, "minute")
})

// SectorMinuteEndpoint 返回来源顺序的分钟点。不补齐中断或将上个窗口最近一笔移到本分钟。
func SectorMinuteEndpoint() *guanchao.Endpoint[SectorMinuteQuery, SectorPoint] {
	ep := *sectorMinuteEndpoint
	return &ep
}

func (a *account) registerSectorMinute(c *guanchao.Client) error {
	scopes := []guanchao.Scope{{Market: model.MarketCN, Granularity: "minute"}}
	return guanchao.RegisterFor(c, SectorMinuteEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, a.sectorMinute), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) sectorMinute(ctx context.Context, q SectorMinuteQuery, cursor string) (guanchao.Page[SectorPoint], error) {
	var page guanchao.Page[SectorPoint]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionMinute, Coverage: model.Coverage{Market: model.MarketCN}}
	raw, err := a.read(ctx, "minute", url.Values{"code": {q.Code}, "days": {strconv.Itoa(q.Days)}})
	if errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrRateLimited) {
		out.Completeness = model.NotCovered
		return page, nil
	}
	if err != nil {
		return page, err
	}
	rows, err := minuteRows(raw.Data, q.Code, q.Days, raw.Received.Time(), sectorZone)
	if err != nil {
		return page, err
	}
	out.Meta.Collected = &raw.Received
	if raw.limited() {
		sectorGap(out, "availability", model.ErrRateLimited, nil)
	}
	if len(rows) == 0 {
		if len(out.Failures) > 0 {
			out.Completeness = model.Failed
		} else {
			out.Completeness = model.NotCovered
		}
		return page, nil
	}
	if raw.ServiceStale || raw.Degraded {
		sectorGap(out, "cache", model.ErrNotCovered, nil)
	}
	sectorGap(out, "basis", model.ErrNotCovered, ErrSectorBasis)
	sectorGap(out, "minute_coverage", model.ErrNotCovered, nil)
	undated := false
	for i, r := range rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[SectorPoint]{}, err
		}
		pos := "row." + strconv.Itoa(i+1)
		if r.issue != nil {
			out.Failures = append(out.Failures, model.Failure{Object: pos, Coverage: out.Meta.Coverage, Err: r.issue})
			continue
		}
		v := SectorPoint{AccountDelivery: raw.AccountDelivery, Code: r.Code, Zone: sectorZone, Clock: r.Time, Date: r.Date}
		meta := out.Meta
		if r.Date != "" {
			meta.Coverage.Dates = &model.DateRange{Start: r.Date, End: r.Date}
		} else {
			undated = true
		}
		for _, field := range []string{"price", "volume"} {
			data, dst := r.Price, &v.Price
			if field == "volume" {
				data, dst = r.Volume, &v.RawCumulativeVolume
			}
			n, e := rawNumber(data)
			if n != nil && (n.Sign() < 0 || field == "price" && n.Sign() == 0) {
				e = model.NewError(model.ErrData, model.ErrInvalidValue)
			}
			if e != nil {
				out.Failures = append(out.Failures, model.Failure{Object: pos + "." + field, Coverage: meta.Coverage, Err: e})
				continue
			}
			*dst = n
		}
		if v.Price != nil || v.RawCumulativeVolume != nil {
			out.Records = append(out.Records, model.Record[SectorPoint]{Value: v, Meta: &meta})
		}
	}
	if undated {
		sectorGap(out, "date", model.ErrNotCovered, model.ErrTimeUncertain)
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

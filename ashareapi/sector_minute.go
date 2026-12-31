package ashareapi

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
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
	req := minuteRequest{code: q.Code, days: q.Days, basis: "basis", reason: ErrSectorBasis}
	return readMinutes(ctx, a, req, cursor, func(r observedMinute) SectorPoint {
		return SectorPoint{AccountDelivery: r.delivery, Code: r.code, Zone: minuteZone, Date: r.day, Clock: r.clock, Price: r.price, RawCumulativeVolume: r.volume}
	})
}

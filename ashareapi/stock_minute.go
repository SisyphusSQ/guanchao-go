package ashareapi

import (
	"context"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// StockMinute 是本人标准及以上账户获权的人民币股票分时，按返回条数计费。
const StockMinute Product = "cn_stock_minute"

func (a *account) registerStockMinute(c *guanchao.Client) error {
	venues := []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE}
	var scopes []guanchao.Scope
	for _, venue := range venues {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "minute"})
	}
	return guanchao.RegisterFor(c, stock.IntradayEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, a.stockMinute), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) stockMinute(ctx context.Context, q stock.IntradayRequest, cursor string) (guanchao.Page[stock.IntradayPoint], error) {
	id := q.ID
	beijing := id.Venue == model.VenueBJSE
	var code string
	switch {
	case beijing && strings.HasPrefix(id.Code, "920"):
		code = "bj" + id.Code
	case ashare.InSHSZRange(id):
		code = stockCode(id)
	default:
		return guanchao.Page[stock.IntradayPoint]{}, model.ErrUnsupported
	}
	req := minuteRequest{code: code, days: q.Days, id: &id, amount: !beijing, basis: "quantity_units", reason: model.ErrUnitMismatch}
	return readMinutes(ctx, a, req, cursor, func(r observedMinute) stock.IntradayPoint {
		d := r.delivery
		v := stock.IntradayPoint{ID: id, Symbol: r.code, Echoed: true, Version: "ashareapi-v1.minute", Currency: q.Currency,
			Zone: minuteZone, Clock: r.clock, Date: r.day, Received: d.Received, Upstream: d.Upstream, Delivery: stock.Delayed,
			Price: r.price, Meaning: stock.PointPrice, Volume: r.volume, Amount: r.amount, VolumeBasis: stock.CumulativeFlow,
			ServiceStale: d.ServiceStale, Degraded: d.Degraded, Reason: d.Reason, ServiceAge: d.ServiceAge, RetryAfter: d.RetryAfter}
		if r.day != "" {
			// minuteRows 已核实标签及交易日，不能用接收日期填补单日无日期的记录。
			at, _ := minuteLabel(r.day, r.clock, minuteZone)
			label, _ := model.ParseInstant(at.Format(time.RFC3339))
			v.At = &label
		}
		if r.amount != nil && r.clock == "1530" {
			v.AmountBasis = stock.CumulativeFlow
		}
		return v
	})
}

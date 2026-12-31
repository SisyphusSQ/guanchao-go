package ashareapi

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// OpeningAuction 为当日开盘竞价分时，按次计费。
	OpeningAuction Product = "cn_stock_auction"
	// OpeningHistory 为指定交易日的开盘竞价回放，按条计费。
	OpeningHistory Product = "cn_stock_auction_history"
	// OpeningVolume 为当日开盘竞价量与资金净额，按次计费。
	OpeningVolume Product = "cn_stock_auction_volume"
)

// AuctionQuery 读取一只已核实身份、币种和本人竞价权限的股票。
// 仅 OpeningHistory 必须给出 Date；Plan 为核实交易日和开盘时段的场所日历。
type AuctionQuery struct {
	ID       model.InstrumentID
	Currency model.Currency
	Mode     Product
	Date     model.Date         `json:",omitempty"`
	Plan     *calendar.Calendar `json:"-"`
}

func auctionMode(p Product) string {
	switch p {
	case OpeningAuction:
		return "stock"
	case OpeningHistory:
		return "stock-history"
	case OpeningVolume:
		return "volume"
	default:
		return ""
	}
}

func auctionScope(v model.Venue, p Product) guanchao.Scope {
	grain := map[Product]string{OpeningAuction: "minute", OpeningHistory: "second", OpeningVolume: "snapshot"}[p]
	return guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: grain}
}

func (q AuctionQuery) describe() (guanchao.Scope, error) {
	if q.ID.Validate() != nil || q.Currency != model.CurrencyCNY || q.Plan == nil || auctionMode(q.Mode) == "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	info := q.Plan.Info()
	if info.Market != q.ID.Market || info.Venue != q.ID.Venue || info.Zone != minuteZone {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	id := q.ID
	bj := id.Market == model.MarketCN && id.Asset == model.AssetStock && id.Venue == model.VenueBJSE && len(id.Code) == 6 && strings.HasPrefix(id.Code, "920") && strings.Trim(id.Code, "0123456789") == ""
	if !ashare.InSHSZRange(id) && !bj {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	s := auctionScope(id.Venue, q.Mode)
	if q.Mode == OpeningHistory {
		if q.Date.Validate() != nil {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		s.Dates = &model.DateRange{Start: q.Date, End: q.Date}
	} else if q.Date != "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return s, nil
}

func (q AuctionQuery) code() string {
	if q.ID.Venue == model.VenueBJSE {
		return "bj" + q.ID.Code
	}
	return stockCode(q.ID)
}

func (q AuctionQuery) session(day model.Date, now time.Time) (calendar.Day, model.TimeRange, error) {
	d, err := q.Plan.Lookup(day, now)
	if err != nil {
		return d, model.TimeRange{}, err
	}
	if d.Status != calendar.Open {
		return d, model.TimeRange{}, model.ErrNotCovered
	}
	for _, s := range d.Sessions {
		if s.Kind == calendar.OpeningAuction {
			return d, s.Period, nil
		}
	}
	return d, model.TimeRange{}, calendar.ErrSessions
}

var auctionEndpoint = guanchao.NewEndpoint[AuctionQuery, AuctionReport]("stock.opening_auction", AuctionQuery.describe)

// AuctionEndpoint 返回单票开盘竞价入口。三种产品分别授权；未提供收盘阶段或未匹配量。
func AuctionEndpoint() *guanchao.Endpoint[AuctionQuery, AuctionReport] {
	ep := *auctionEndpoint
	return &ep
}

func (a *account) registerAuction(c *guanchao.Client, p Product) error {
	scopes := []guanchao.Scope{auctionScope(model.VenueXSHG, p), auctionScope(model.VenueXSHE, p), auctionScope(model.VenueBJSE, p)}
	return guanchao.RegisterFor(c, AuctionEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, a.auction), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) auction(ctx context.Context, q AuctionQuery, cursor string) (guanchao.Page[AuctionReport], error) {
	var page guanchao.Page[AuctionReport]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	params := url.Values{"code": {q.code()}, "mode": {auctionMode(q.Mode)}}
	if q.Mode == OpeningHistory {
		now := time.Now()
		_, period, err := q.session(q.Date, now)
		if err != nil {
			return page, err
		}
		if now.Before(period.End) {
			return page, model.NewError(model.ErrInvalidRequest, model.ErrInvalidTime)
		}
		params.Set("date", string(q.Date))
	}
	raw, err := a.read(ctx, "auction", params)
	if err != nil {
		return page, err
	}
	return q.decodeAuction(raw)
}

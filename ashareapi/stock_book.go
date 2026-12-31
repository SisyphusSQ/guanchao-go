package ashareapi

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// StockOrderBook 是本人账户已获权的沪深股票五档盘口，按次计费。
const StockOrderBook Product = "cn_stock_orderbook"

func (a *account) registerStockOrderBook(c *guanchao.Client) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "snapshot"})
	}
	return guanchao.RegisterFor(c, stock.ReportedBookEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, a.stockBook), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) stockBook(ctx context.Context, q stock.ReportedBookRequest, cursor string) (guanchao.Page[stock.ReportedBook], error) {
	var page guanchao.Page[stock.ReportedBook]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	if !ashare.InSHSZRange(q.ID) {
		return page, model.ErrUnsupported
	}
	code := stockCode(q.ID)
	r, err := a.read(ctx, "orderbook", url.Values{"code": {code}})
	if err != nil {
		return page, err
	}
	page, err = decodeStockBook(r, q.ID, code)
	if err != nil {
		return page, r.rejected(err)
	}
	return page, nil
}

func decodeStockBook(r accountResponse, id model.InstrumentID, code string) (guanchao.Page[stock.ReportedBook], error) {
	var page guanchao.Page[stock.ReportedBook]
	var row map[string]json.RawMessage
	var echoed, clock string
	if strictjson.Decode(r.Data, &row) != nil || json.Unmarshal(row["code"], &echoed) != nil || echoed != code || json.Unmarshal(row["time"], &clock) != nil {
		return page, model.ErrProtocol
	}
	loc, err := time.LoadLocation(minuteZone)
	if err != nil {
		return page, err
	}
	t, err := time.ParseInLocation("20060102150405", clock, loc)
	if err != nil || len(clock) != 14 {
		return page, model.NewError(model.ErrData, model.ErrInvalidTime)
	}
	at, err := model.ParseInstant(t.Format(time.RFC3339))
	if err != nil {
		return page, err
	}
	b := stock.ReportedBook{Snapshot: stock.ReportedQuote{
		ID: id, Symbol: code, Echoed: true, Version: "ashareapi-v1.orderbook", Upstream: r.Upstream, At: &at, Received: r.Received, Delivery: stock.DelayUnknown,
		RefreshInterval: 10 * time.Second, ServiceStale: r.ServiceStale, ServiceAge: r.ServiceAge, Degraded: r.Degraded, Reason: r.Reason, RetryAfter: r.RetryAfter,
		Lot: &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(100)},
	}}
	b.Snapshot.Fields.Last, err = bookValue(row["price"], model.UnitCurrency)
	if err != nil {
		return page, err
	}
	for _, side := range []struct {
		prefix string
		dst    *[5]stock.ReportedLevel
	}{{"b", &b.Bids}, {"a", &b.Asks}} {
		var previous *model.Decimal
		for i := range side.dst {
			key := side.prefix + strconv.Itoa(i+1)
			p, err := bookValue(row[key+"_p"], model.UnitCurrency)
			if err != nil {
				return page, err
			}
			n, err := bookValue(row[key+"_v"], model.UnitLot)
			if err != nil {
				return page, err
			}
			if p != nil && p.Number != nil && p.Number.Sign() > 0 {
				if previous != nil && (side.prefix == "b" && p.Number.Cmp(*previous) >= 0 || side.prefix == "a" && p.Number.Cmp(*previous) <= 0) {
					return page, model.ErrData
				}
				previous = p.Number
			}
			side.dst[i] = stock.ReportedLevel{Price: p, Quantity: n}
		}
	}
	return quotereport.BookPage(Source, b, model.PrecisionSecond)
}

func bookValue(raw json.RawMessage, unit model.Unit) (*stock.ReportedValue, error) {
	if raw == nil {
		return nil, nil
	}
	v := &stock.ReportedValue{Unit: unit}
	if unit == model.UnitCurrency {
		v.Currency = model.CurrencyCNY
	}
	if string(raw) == "null" {
		v.Missing = model.MissingEmpty
		return v, nil
	}
	n, err := rawNumber(raw)
	if err != nil {
		return nil, err
	}
	if n.Sign() < 0 {
		return nil, model.NewError(model.ErrData, model.ErrInvalidValue)
	}
	v.Number = n
	return v, nil
}

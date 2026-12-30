package ashareapi

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// QuoteVersion 标记匿名 quote 的日期级协议，不代表任何行情已定稿。
const QuoteVersion = "ashareapi-v1.quote"

var label = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

func (p *provider) quote(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[stock.ReportedQuote], error) {
	var empty guanchao.Page[stock.ReportedQuote]
	symbol := p.cn[id]
	if symbol == "" || cursor != "" {
		return empty, model.ErrUnsupported
	}
	raw, err := p.read(ctx, "quote", url.Values{"code": {symbol}})
	if err != nil {
		return empty, err
	}
	v, err := decode(raw, id, symbol)
	if err != nil {
		return empty, raw.rejected(err)
	}
	page, err := quotereport.Page(Source, v)
	return page, raw.rejected(err)
}

func decode(raw envelope, id model.InstrumentID, symbol string) (stock.ReportedQuote, error) {
	var v stock.ReportedQuote
	if !label.MatchString(raw.Source) {
		return v, model.ErrProtocol
	}
	v = stock.ReportedQuote{ID: id, Symbol: symbol, Version: QuoteVersion, Upstream: raw.Source, Received: raw.Received, Delivery: stock.Delayed,
		RefreshInterval: 5 * time.Minute, ServiceStale: raw.Stale, Degraded: raw.Degraded}
	if id.Asset == model.AssetStock {
		v.Lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(100)}
	}
	v.Reason = safeReason(raw.Reason)
	var err error
	v.ServiceAge, err = seconds(raw.Age)
	if err != nil {
		return v, err
	}
	v.RetryAfter, err = seconds(raw.Retry)
	if err != nil {
		return v, err
	}
	for i, row := range raw.Data {
		var header struct {
			Date         model.Date
			Code, Symbol string
		}
		if json.Unmarshal(row, &header) != nil || header.Date.Validate() != nil || header.Code != "" && header.Code != symbol || header.Symbol != "" && header.Symbol != symbol {
			return v, model.ErrProtocol
		}
		if i == 0 {
			v.Date = header.Date
			v.Echoed = header.Code != "" || header.Symbol != ""
		} else if header.Date > v.Date {
			return v, model.ErrProtocol
		} else if header.Date == v.Date {
			return v, model.NewError(model.ErrProtocol, stock.ErrDuplicateQuote)
		}
	}
	var cols map[string]json.RawMessage
	if json.Unmarshal(raw.Data[0], &cols) != nil {
		return v, model.ErrProtocol
	}
	for _, f := range []struct {
		name     string
		to       **stock.ReportedValue
		unit     model.Unit
		currency model.Currency
	}{
		{"last", &v.Fields.Last, model.UnitCurrency, model.CurrencyCNY},
		{"open", &v.Fields.Open, model.UnitCurrency, model.CurrencyCNY},
		{"high", &v.Fields.High, model.UnitCurrency, model.CurrencyCNY},
		{"low", &v.Fields.Low, model.UnitCurrency, model.CurrencyCNY},
		{"volume", &v.Fields.Volume, model.UnitLot, ""},
		{"amount", &v.Fields.Amount, model.UnitCurrency, model.CurrencyCNY},
		{"turnover", &v.Fields.Turnover, model.UnitPercent, ""},
	} {
		value := cols[f.name]
		if value == nil {
			continue
		}
		var s string
		if json.Unmarshal(value, &s) != nil {
			return v, model.ErrProtocol
		}
		n, err := model.ParseValue(s, f.unit, f.currency)
		if err != nil || n.Number != nil && n.Number.Sign() < 0 {
			return v, model.ErrData
		}
		*f.to = (*stock.ReportedValue)(&n)
	}
	return v, nil
}

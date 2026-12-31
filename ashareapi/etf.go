package ashareapi

import (
	"context"
	"net/url"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ETFQuote 是单只沪深人民币 ETF 的匿名延迟快照。
const ETFQuote Product = "etf_quote"

func etfSymbol(id model.InstrumentID) string {
	if id.Venue == model.VenueXSHG {
		return "sh" + id.Code
	}
	return "sz" + id.Code
}

func etfScopes(grain string) []guanchao.Scope {
	return []guanchao.Scope{
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetETF, Granularity: grain},
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetETF, Granularity: grain},
	}
}

func (p *provider) registerETFQuote(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, etf.ReportedQuoteEndpoint(), Source, model.MethodOnline, etfScopes("snapshot"),
		builtin.Bind(Source, model.MethodOnline, p.etfQuote), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p *provider) etfQuote(ctx context.Context, q etf.QuoteRequest, cursor string) (guanchao.Page[etf.ReportedQuote], error) {
	var empty guanchao.Page[etf.ReportedQuote]
	if cursor != "" {
		return empty, guanchao.ErrCursor
	}
	code := etfSymbol(q.ID)
	raw, err := p.read(ctx, "quote", url.Values{"code": {code}})
	if err != nil {
		return empty, err
	}
	v, err := decode(raw, q.ID, code)
	if err != nil {
		return empty, raw.rejected(err)
	}
	// 沪深 ETF 二级市场每手 100 份。保留 /quote 的原报手数，供调用方按需折算。
	v.Lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitFundShare, Multiplier: model.DecimalFromInt(100)}
	page, err := quotereport.ETFPage(Source, v)
	return page, raw.rejected(err)
}

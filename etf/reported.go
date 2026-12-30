package etf

import (
	"context"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/fund"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// QuoteRequest 仅接受本人核实的沪深上市 ETF 和交易币种。暂限人民币报价。
type QuoteRequest struct {
	ID       model.InstrumentID
	Currency model.Currency
}

// Validate 核对场所、资产类别及候选代码段。代码段本身不足以证明这是 ETF。
func (q QuoteRequest) Validate() error {
	id := q.ID
	if id.Validate() != nil || len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" || q.Currency.Validate() != nil {
		return model.ErrInvalidRequest
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetETF || q.Currency != model.CurrencyCNY {
		return model.ErrUnsupported
	}
	switch id.Venue {
	case model.VenueXSHG:
		if strings.HasPrefix(id.Code, "5") {
			return nil
		}
	case model.VenueXSHE:
		if strings.HasPrefix(id.Code, "15") || strings.HasPrefix(id.Code, "16") || strings.HasPrefix(id.Code, "18") {
			return nil
		}
	}
	return model.ErrUnsupported
}

// ReportedQuote 是交易所二级市场报价原报。At 仅限明确的来源报价时刻，
// 不能将其当作最新一笔的成交时刻。量为手时，须另核基金份额乘数。
type ReportedQuote struct{ stock.ReportedQuote }

// ResolveListing 用报价业务日正反核对份额，且该次响应截至 asOf 已取得。
// 不把没有交易日、没有目录映射或币种不明的原报绑定到份额。
func (q ReportedQuote) ResolveListing(ctx context.Context, d *fund.Directory, asOf time.Time) (Listing, error) {
	if q.Received.String() == "" || asOf.Before(q.Received.Time()) {
		return Listing{}, model.ErrTimeUncertain
	}
	if d == nil || (QuoteRequest{ID: q.ID, Currency: model.CurrencyCNY}).Validate() != nil || q.Date.Validate() != nil {
		return Listing{}, model.ErrInvalidRequest
	}
	l, currency, err := resolve(ctx, d, q.ID, q.Date, asOf)
	if err != nil {
		return Listing{}, err
	}
	if currency == "" {
		return Listing{}, model.ErrNotCovered
	}
	if currency != model.CurrencyCNY {
		return Listing{}, model.ErrInvalidCurrency
	}
	return l, nil
}

var reportedQuote = guanchao.NewEndpoint[QuoteRequest, ReportedQuote]("etf.reported_quote", func(q QuoteRequest) (guanchao.Scope, error) {
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "snapshot"}, q.Validate()
})

// ReportedQuoteEndpoint 查询单只场内 ETF 的当前原报，不能替代净值或 IOPV。
func ReportedQuoteEndpoint() *guanchao.Endpoint[QuoteRequest, ReportedQuote] {
	ep := *reportedQuote
	return &ep
}

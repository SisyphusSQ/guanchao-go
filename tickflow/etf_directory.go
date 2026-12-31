package tickflow

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ETFDirectoryConfig 使用可信的匿名单跳传输，不需要账户或报价权限。
type ETFDirectoryConfig IndexConfig

// String 不展开传输和回调。
func (ETFDirectoryConfig) String() string { return "tickflow.ETFDirectoryConfig" }

// GoString 不展开配置。
func (c ETFDirectoryConfig) GoString() string { return c.String() }

// NewETFDirectoryClient 注册沪深 ETF 场内证券目录及详情。限本人非商业研究。
// 来源没有明确资料时点、币种或基金产品映射，不从交易代码或名称推断。
func NewETFDirectoryClient(config ETFDirectoryConfig, options ...guanchao.Option) (*guanchao.Client, error) {
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	var scopes []guanchao.Scope
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Granularity: "snapshot"})
	}
	const uses = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, etf.ReportedListingEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, etfDirectory), uses); err != nil {
		return nil, err
	}
	return c, nil
}

func etfDirectory(ctx context.Context, q etf.ListingRequest, cursor string) (guanchao.Page[etf.ReportedListing], error) {
	var page guanchao.Page[etf.ReportedListing]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	for _, market := range directoryMarkets {
		if market.venue != q.Venue {
			continue
		}
		result, err := readInstruments(ctx, market, q.Code, model.AssetETF, 0, etfRows, func(p instrument) etf.ReportedListing {
			return etf.ReportedListing{ID: p.id, Name: p.name, Symbol: p.symbol, Zone: zone, Version: instrumentVersion, ReportedListingDate: p.listed}
		})
		if err != nil {
			return stocklist.FailedPage[etf.ReportedListing](Source, string(q.Venue), err)
		}
		page.Result = result
		return page, nil
	}
	return page, model.ErrUnsupported
}

func etfRows(source string, precision model.TimePrecision) (*stocklist.Rows[etf.ReportedListing], error) {
	return stocklist.NewRows(source, precision, func(p etf.ReportedListing) (model.InstrumentID, string) { return p.ID, p.Name })
}

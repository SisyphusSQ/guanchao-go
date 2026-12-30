package tickflow

import (
	"context"
	"net/http"
	"net/url"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/index"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// IndexConfig 用于指数名录、单个标识和历史行情查询。Transport 为可信匿名单跳传输。
type IndexConfig struct {
	Transport http.RoundTripper `json:"-"`
	Policy    guanchao.HTTPPolicy
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展开传输和回调。
func (IndexConfig) String() string { return "tickflow.IndexConfig" }

// GoString 不展开配置。
func (c IndexConfig) GoString() string { return c.String() }

// NewIndexClient 注册沪深北指数名录与单个指数标识查询。仅限本人非商业研究。
// 仅报告来源提供的身份，不根据场所、同名或代码推断编制方。
func NewIndexClient(config IndexConfig, options ...guanchao.Option) (*guanchao.Client, error) {
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	var scopes []guanchao.Scope
	for _, market := range directoryMarkets {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: market.venue, Asset: model.AssetIndex, Granularity: "snapshot"})
	}
	const uses = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, index.ListEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, indexList), uses); err != nil {
		return nil, err
	}
	if err := guanchao.RegisterFor(c, index.DetailEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, indexDetail), uses); err != nil {
		return nil, err
	}
	return c, nil
}

func indexList(ctx context.Context, venue model.Venue, cursor string) (guanchao.Page[index.Profile], error) {
	return indexPage(ctx, venue, "", cursor)
}

func indexDetail(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[index.Profile], error) {
	return indexPage(ctx, id.Venue, id.Code, cursor)
}

func indexPage(ctx context.Context, venue model.Venue, code, cursor string) (guanchao.Page[index.Profile], error) {
	var page guanchao.Page[index.Profile]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	for _, market := range directoryMarkets {
		if market.venue != venue {
			continue
		}
		path := "/v1/exchanges/" + market.exchange + "/instruments?type=index"
		var symbol string
		if code != "" {
			symbol = code + "." + market.exchange
			path = "/v1/instruments?symbols=" + url.QueryEscape(symbol)
		}
		result, err := readInstruments(ctx, path, market, symbol, model.AssetIndex, 0, indexRows, func(p instrument) index.Profile {
			return index.Profile{ID: p.id, Name: p.name, Symbol: p.symbol, Zone: zone, Version: instrumentVersion, ReportedListingDate: p.listed}
		})
		if err != nil {
			return stocklist.FailedPage[index.Profile](Source, string(venue), err)
		}
		page.Result = result
		return page, nil
	}
	return page, model.ErrUnsupported
}

func indexRows(source string, precision model.TimePrecision) (*stocklist.Rows[index.Profile], error) {
	return stocklist.NewRows(source, precision, func(p index.Profile) (model.InstrumentID, string) { return p.ID, p.Name })
}

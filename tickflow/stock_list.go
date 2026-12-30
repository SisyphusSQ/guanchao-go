package tickflow

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
)

type directoryMarket struct {
	venue    model.Venue
	exchange string
}

var directoryMarkets = [...]directoryMarket{{model.VenueXSHG, "SH"}, {model.VenueXSHE, "SZ"}, {model.VenueBJSE, "BJ"}}

// NewDirectoryClient 注册沪深北股票目录与单券资料。调用须声明 admission.PersonalResearch。
// 来源按场所返回股票，未提供币种、当前上市状态及资料观察时间。
func NewDirectoryClient(config security.StockListConfig, options ...guanchao.Option) (*guanchao.Client, error) {
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	scope := guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}
	const uses = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, security.StockListEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope},
		builtin.Bind(Source, model.MethodOnline, stockList), uses); err != nil {
		return nil, err
	}
	var scopes []guanchao.Scope
	for _, market := range directoryMarkets {
		scope.Venue = market.venue
		scopes = append(scopes, scope)
	}
	if err := guanchao.RegisterFor(c, security.StockDetailEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, stockDetail), uses); err != nil {
		return nil, err
	}
	return c, nil
}

func stockList(ctx context.Context, q security.StockListRequest, cursor string) (guanchao.Page[security.StockProfile], error) {
	var page guanchao.Page[security.StockProfile]
	n, err := guanchao.PageNumber(cursor)
	if err != nil || n > len(directoryMarkets) {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	market := directoryMarkets[n-1]
	path := "/v1/exchanges/" + market.exchange + "/instruments?type=stock"
	page.Result, err = readStocks(ctx, path, market, "", q.Expected[market.venue])
	if err != nil {
		return stocklist.Failed(Source, string(market.venue), err)
	}
	// 每个 count 只约束单个场所，不能作为全部三页的 PageInfo.Total。
	page.Info.Number = n
	if n < len(directoryMarkets) {
		page.Info.More = page.Result.Completeness == model.Complete
		page.Info.Truncated = page.Result.Completeness == model.Partial
	}
	return page, nil
}

func stockDetail(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[security.StockProfile], error) {
	var page guanchao.Page[security.StockProfile]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	for _, market := range directoryMarkets {
		if market.venue != id.Venue {
			continue
		}
		symbol := id.Code + "." + market.exchange
		result, err := readStocks(ctx, "/v1/instruments?symbols="+url.QueryEscape(symbol), market, symbol, 0)
		if err != nil {
			return stocklist.Failed(Source, string(id.Venue), err)
		}
		page.Result = result
		return page, nil
	}
	return page, model.ErrUnsupported
}

func readStocks(ctx context.Context, path string, market directoryMarket, symbol string, expected int) (model.Result[security.StockProfile], error) {
	var empty model.Result[security.StockProfile]
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: origin + path})
	if err != nil {
		return empty, err
	}
	kind, params, err := mime.ParseMediaType(resp.ContentType)
	if resp.StatusCode != http.StatusOK || err != nil || kind != "application/json" ||
		params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return empty, model.ErrProtocol
	}
	rows, err := stocklist.New(Source, model.PrecisionUnknown)
	if err != nil {
		return empty, err
	}
	var envelope struct {
		Count    *int
		Exchange string
		Data     []json.RawMessage
	}
	if !utf8.Valid(resp.Body) || !json.Valid(resp.Body) {
		return empty, model.ErrParse
	}
	if strictjson.Decode(resp.Body, &envelope) != nil || envelope.Data == nil {
		return empty, model.ErrProtocol
	}
	if symbol == "" {
		if envelope.Count == nil || *envelope.Count < 0 || envelope.Exchange != market.exchange {
			return empty, model.ErrProtocol
		}
	} else {
		if len(envelope.Data) > 1 || envelope.Exchange != "" && envelope.Exchange != market.exchange ||
			envelope.Count != nil && *envelope.Count != len(envelope.Data) {
			return empty, model.ErrProtocol
		}
		if len(envelope.Data) == 0 {
			out := rows.Result()
			out.Completeness = model.NotCovered
			return out, nil
		}
	}
	for _, raw := range envelope.Data {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		entry, err := stockProfile(raw, market.exchange, symbol)
		rows.Add(entry, err)
	}
	if symbol == "" {
		rows.Check(market.venue, len(envelope.Data), envelope.Count, expected)
	}
	return rows.Result(), nil
}

func stockProfile(raw []byte, exchange, symbol string) (security.StockProfile, error) {
	var p security.StockProfile
	var rec struct {
		Code, Exchange, Symbol, Type, Region, Name string
		Ext                                        struct {
			Type        string
			ListingDate string `json:"listing_date"`
		}
	}
	if json.Unmarshal(raw, &rec) != nil || rec.Exchange != exchange || rec.Region != "CN" || rec.Type != "stock" ||
		rec.Ext.Type != "cn_equity" || symbol != "" && rec.Symbol != symbol {
		return p, model.ErrProtocol
	}
	id, err := stocklist.ID(rec.Symbol, rec.Exchange, rec.Code)
	if err != nil {
		return p, err
	}
	p = security.StockProfile{ID: id, Name: rec.Name, Symbol: rec.Symbol, Zone: zone, Version: "tickflow-v1.instruments"}
	if rec.Ext.ListingDate != "" {
		p.ListedOn, err = model.ParseDate(rec.Ext.ListingDate)
		if err != nil {
			return p, model.ErrInvalidTime
		}
	}
	return p, nil
}

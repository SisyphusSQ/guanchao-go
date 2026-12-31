package moneytree

import (
	"bytes"
	"context"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const stockListPath = "/stocks/stocks_list.csv"

// NewDirectoryClient 只注册沪深北股票目录，调用时须声明 admission.PersonalResearch。
// 一次签发、一次下载。获取后可用 security.FindStock 在同一批次查详情。
func NewDirectoryClient(config security.StockListConfig, options ...guanchao.Option) (*guanchao.Client, error) {
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	p := &provider{gate: make(chan struct{}, 1)}
	scopes := []guanchao.Scope{{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}}
	err = guanchao.RegisterFor(c, security.StockListEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, p.stockList), guanchao.Local|guanchao.Server|guanchao.Scheduled)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (p *provider) stockList(ctx context.Context, q security.StockListRequest, cursor string) (guanchao.Page[security.StockProfile], error) {
	var page guanchao.Page[security.StockProfile]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	select {
	case p.gate <- struct{}{}:
		defer func() { <-p.gate }()
	case <-ctx.Done():
		return page, ctx.Err()
	}
	signed, err := p.sign(ctx, stockListPath)
	if err != nil {
		return stocklist.Failed(Source, "sign", err)
	}
	raw, err := download(ctx, signed)
	if err != nil {
		return stocklist.Failed(Source, "download", err)
	}
	page.Result, err = parseStockList(ctx, raw, q)
	if err != nil {
		return stocklist.Failed(Source, "csv", err)
	}
	return page, nil
}

func parseStockList(ctx context.Context, body []byte, q security.StockListRequest) (model.Result[security.StockProfile], error) {
	var empty model.Result[security.StockProfile]
	rows, err := stocklist.New(Source, model.PrecisionDate)
	if err != nil {
		return empty, err
	}
	t, err := table.Read(bytes.NewReader(body), table.Options{Format: table.CSV})
	if err != nil {
		return empty, model.ErrParse
	}
	cols := make(map[string]int, len(t.Header))
	for i, column := range t.Header {
		cols[column] = i
	}
	for _, column := range []string{
		"symbol", "exchange", "exchange_code", "code", "name", "curr_type",
		"list_status", "list_date", "delist_date", "observed_date",
	} {
		if _, ok := cols[column]; !ok {
			return empty, &Location{1, 1, column, model.ErrProtocol}
		}
	}
	for _, record := range t.Rows {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		field := func(name string) string {
			if i, ok := cols[name]; ok {
				return record.Cells[i].Raw
			}
			return ""
		}
		entry, bad := stockProfile(field)
		if bad != "" {
			rows.Add(entry, &Location{1, record.Number, bad, model.ErrData})
		} else {
			rows.Add(entry, nil)
		}
	}
	rows.CheckFile(q.Expected)
	return rows.Result(), nil
}

func stockProfile(field func(string) string) (security.StockProfile, string) {
	p := security.StockProfile{Symbol: field("symbol"), Name: field("name"), FullName: field("fullname"),
		Board: field("market"), Area: field("area"), Industry: field("industry"), Currency: model.Currency(field("curr_type")),
		Zone: "Asia/Shanghai", Version: "moneytree-v1.stocks_list"}
	id, err := stocklist.ID(p.Symbol, field("exchange"), field("code"))
	if err != nil {
		return p, "symbol"
	}
	p.ID = id
	expected := map[model.Venue]string{model.VenueXSHG: "SSE", model.VenueXSHE: "SZSE", model.VenueBJSE: "BSE"}
	if field("exchange_code") != expected[id.Venue] {
		return p, "exchange_code"
	}
	if strings.TrimSpace(p.Name) == "" {
		return p, "name"
	}
	if p.Currency.Validate() != nil {
		return p, "curr_type"
	}
	switch field("list_status") {
	case "L":
		p.Listing = security.Listed
	case "D":
		p.Listing = security.Delisted
	case "G":
		p.Listing = security.BeforeListing
	case "P":
		p.Listing = security.ListingSuspended
	default:
		return p, "list_status"
	}
	for _, date := range []struct {
		name     string
		dst      *model.Date
		optional bool
	}{
		{"observed_date", &p.ObservedOn, false},
		{"list_date", &p.ListedOn, p.Listing == security.BeforeListing},
		{"delist_date", &p.DelistedOn, p.Listing != security.Delisted},
	} {
		stamp := field(date.name)
		if date.optional && stamp == "" {
			continue
		}
		if len(stamp) != 8 {
			return p, date.name
		}
		*date.dst, err = model.ParseDate(stamp[:4] + "-" + stamp[4:6] + "-" + stamp[6:])
		if err != nil {
			return p, date.name
		}
	}
	if p.DelistedOn != "" && p.DelistedOn < p.ListedOn {
		return p, "delist_date"
	}
	return p, ""
}

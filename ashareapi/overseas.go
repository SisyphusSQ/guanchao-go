package ashareapi

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// OverseasQuote 启用匿名 quote 单个境外标的的日期级延迟价格。
// 不提供证券目录、独立延长时段报价、收盘定稿或实际延迟承诺。
const OverseasQuote Product = "overseas_quote"

// OverseasSymbol 限定本产品逐项核对过的来源代码。
type OverseasSymbol string

const (
	Tencent         OverseasSymbol = "hk00700"
	Apple           OverseasSymbol = "usAAPL"
	DowJones        OverseasSymbol = "usDJI"
	NasdaqComposite OverseasSymbol = "usIXIC"
	SP500           OverseasSymbol = "usINX"
)

// OverseasPrice 保留来源的交易日期和 last。指数用点数且 Venue 为空。
// Echoed 只说明该行回显了匹配的来源代码，其他行按单票请求标识归属。
// ServiceAge 为服务最近成功取得数据至响应时的间隔，不能当作行情年龄。
type OverseasPrice struct {
	Symbol          OverseasSymbol
	Market          model.Market
	Asset           model.AssetClass
	Venue           model.Venue `json:",omitempty"`
	Zone            string
	Date            model.Date
	Last            model.Value
	Echoed          bool
	Upstream        string
	Version         string
	Delivery        stock.Delivery
	Received        model.Instant
	RefreshInterval time.Duration
	ServiceStale    bool
	ServiceAge      *time.Duration `json:",omitempty"`
	Degraded        bool
	Reason          string         `json:",omitempty"`
	RetryAfter      *time.Duration `json:",omitempty"`
}

var overseasScopes = []guanchao.Scope{
	{Market: "HK", Venue: "XHKG", Asset: model.AssetStock, Granularity: "day"},
	{Market: "US", Venue: "XNAS", Asset: model.AssetStock, Granularity: "day"},
	{Market: "US", Asset: model.AssetIndex, Granularity: "day"},
}

func overseasScope(symbol OverseasSymbol) (guanchao.Scope, error) {
	switch symbol {
	case Tencent:
		return overseasScopes[0], nil
	case Apple:
		return overseasScopes[1], nil
	case DowJones, NasdaqComposite, SP500:
		return overseasScopes[2], nil
	}
	return guanchao.Scope{}, model.ErrUnsupported
}

var overseasEndpoint = guanchao.NewEndpoint[OverseasSymbol, OverseasPrice]("overseas.quote", overseasScope)

// OverseasEndpoint 读取单标的本次返回的有限日期窗口。完整性仅限响应内的行。
// 每个日期至多一条，按来源日期从新到旧返回；没有全历史或分页承诺。
func OverseasEndpoint() *guanchao.Endpoint[OverseasSymbol, OverseasPrice] {
	ep := *overseasEndpoint
	return &ep
}

func (p *provider) registerOverseas(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, OverseasEndpoint(), Source, model.MethodOnline, overseasScopes,
		builtin.Bind(Source, model.MethodOnline, p.overseas), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p *provider) overseas(ctx context.Context, s OverseasSymbol, cursor string) (guanchao.Page[OverseasPrice], error) {
	var page guanchao.Page[OverseasPrice]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	scope, err := overseasScope(s)
	if err != nil {
		return page, err
	}
	raw, err := p.read(ctx, "quote", url.Values{"code": {string(s)}})
	if err != nil {
		return page, err
	}
	base := OverseasPrice{
		Symbol: s, Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Zone: "America/New_York",
		Upstream: raw.Source, Version: QuoteVersion, Delivery: stock.Delayed, Received: raw.Received,
		RefreshInterval: 5 * time.Minute, ServiceStale: raw.Stale, Degraded: raw.Degraded, Reason: safeReason(raw.Reason),
	}
	if base.Market == "HK" {
		base.Zone = "Asia/Hong_Kong"
	}
	if !label.MatchString(base.Upstream) {
		return page, model.ErrProtocol
	}
	if base.ServiceAge, err = seconds(raw.Age); err != nil {
		return page, err
	}
	if base.RetryAfter, err = seconds(raw.Retry); err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Collected: &raw.Received, Coverage: model.Coverage{Market: base.Market}}
	type row struct {
		Date         model.Date
		Code, Symbol string
		Last         json.RawMessage
	}
	byDay := map[model.Date]row{}
	var dates []model.Date
	for _, b := range raw.Data {
		var v row
		if json.Unmarshal(b, &v) != nil || v.Date == "" || v.Code != "" && v.Code != string(s) || v.Symbol != "" && v.Symbol != string(s) {
			return page, model.ErrProtocol
		}
		if _, dup := byDay[v.Date]; dup {
			byDay[v.Date] = row{}
			continue
		}
		dates = append(dates, v.Date)
		byDay[v.Date] = v
	}
	slices.Sort(dates)
	for _, d := range slices.Backward(dates) {
		v := byDay[d]
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
		item := base
		item.Date = d
		item.Echoed = v.Code != "" || v.Symbol != ""
		var failure *model.QueryError
		if v.Date == "" {
			failure = model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		} else {
			item.Last, failure = item.parse(v.Last)
		}
		if failure != nil {
			out.Failures = append(out.Failures, model.Failure{Object: string(s), Coverage: meta.Coverage, Err: failure})
			continue
		}
		out.Records = append(out.Records, model.Record[OverseasPrice]{Meta: &meta, Value: item})
	}
	out.Completeness = model.Complete
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	} else if len(out.Failures) != 0 {
		out.Completeness = model.Partial
	}
	return page, nil
}

func (v OverseasPrice) parse(b json.RawMessage) (model.Value, *model.QueryError) {
	unit, currency := model.UnitCurrency, model.CurrencyUSD
	if v.Asset == model.AssetIndex {
		unit, currency = model.UnitIndexPoint, ""
	} else if v.Market == "HK" {
		currency = model.CurrencyHKD
	}
	if len(b) == 0 || string(b) == "null" || string(b) == `""` {
		return model.Value{}, model.NewError(model.ErrNotCovered, nil)
	}
	var n json.Number
	if json.Unmarshal(b, &n) != nil {
		return model.Value{}, model.NewError(model.ErrProtocol, nil)
	}
	x, e := model.ParseValue(n.String(), unit, currency)
	if e != nil {
		return model.Value{}, model.NewError(model.ErrParse, e)
	}
	if x.Number == nil || x.Number.Sign() <= 0 {
		return model.Value{}, model.NewError(model.ErrData, nil)
	}
	return x, nil
}

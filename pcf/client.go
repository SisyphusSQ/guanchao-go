package pcf

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// SSESource 标识上交所披露的 ETF 申购赎回清单 XML 公告文件。
	SSESource = "s14"
	// SZSESource 标识深交所披露的 ETF 申购赎回清单 PCFFile 1.0。
	SZSESource = "s15"
)

func scope(venue model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Granularity: "day"}
}

func dayScope(venue model.Venue, day model.Date) guanchao.Scope {
	s := scope(venue)
	s.Dates = &model.DateRange{Start: day, End: day}
	return s
}

var endpoint = guanchao.NewEndpoint[Query, Basket]("etf.basket", func(q Query) (guanchao.Scope, error) {
	if err := q.validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return dayScope(q.ETF.Venue, q.Day), nil
})

// Endpoint 返回用户自备清单端点，先用 Register 或 RegisterExchangeFile 登记本地文件来源。
func Endpoint() *guanchao.Endpoint[Query, Basket] {
	ep := *endpoint
	return &ep
}

// Register 注册离线解析能力，读取路径完全由用户提供，不注册交易所或管理人服务。
func Register(c *guanchao.Client, source string) error {
	return RegisterFor(c, source, guanchao.Local)
}

// RegisterFor 仅为本人已获权使用文件的环境注册单件解析，不授予任何在线下载权限。
func RegisterFor(c *guanchao.Client, source string, env guanchao.Environment) error {
	return guanchao.RegisterFor(c, endpoint, source, model.MethodFile, []guanchao.Scope{scope(model.VenueXSHG), scope(model.VenueXSHE)}, provider(source), env)
}

// RegisterExchangeFile 按 SSESource 或 SZSESource 注册单个交易所的公告 XML 读取器。
// 由调用方手动取得文件并确认有权用于个人非商业研究。查询须指定 admission.PersonalResearch。
// 不访问交易所，也不验证文件的发布者身份。
func RegisterExchangeFile(c *guanchao.Client, source string) error {
	venue := exchangeVenue(source)
	if venue == "" {
		return model.ErrUnsupported
	}
	bound := builtin.Bind(source, model.MethodFile, provider(source).FetchPage)
	return guanchao.Register(c, endpoint, source, model.MethodFile, []guanchao.Scope{scope(venue)}, bound)
}

func exchangeVenue(source string) model.Venue {
	switch source {
	case SSESource:
		return model.VenueXSHG
	case SZSESource:
		return model.VenueXSHE
	}
	return ""
}

type provider string

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Basket], error) {
	if cursor != "" {
		return guanchao.Page[Basket]{}, model.ErrInvalidRequest
	}
	if p == SSESource && q.Format != SSEXML || p == SZSESource && (q.Format != SZSE10 || q.SZRoot != "PCFFile") {
		return guanchao.Page[Basket]{}, model.ErrUnsupported
	}
	b, err := read(ctx, q)
	if err != nil {
		return guanchao.Page[Basket]{}, err
	}
	return basketPage(b, string(p), model.MethodFile, nil), nil
}

func basketPage(b Basket, source string, method model.Method, collected *model.Instant) guanchao.Page[Basket] {
	meta := model.Provenance{Source: source, Method: method, Collected: collected, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: b.ETF.Market, Dates: &model.DateRange{Start: b.Day, End: b.Day}}}
	return guanchao.Page[Basket]{Result: model.Result[Basket]{
		Meta: meta, Completeness: model.Complete, Records: []model.Record[Basket]{{Value: b}},
	}}
}

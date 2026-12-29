package pcf

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func scope(venue model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Granularity: "day"}
}

var endpoint = guanchao.NewEndpoint[Query, Basket]("etf.basket", func(q Query) (guanchao.Scope, error) {
	if err := q.validate(); err != nil {
		return guanchao.Scope{}, err
	}
	s := scope(q.ETF.Venue)
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
})

// Endpoint 返回用户自备清单端点，先用 Register 登记本地文件来源。
func Endpoint() *guanchao.Endpoint[Query, Basket] {
	ep := *endpoint
	return &ep
}

// Register 注册离线解析能力，读取路径完全由用户提供，不注册交易所或管理人服务。
func Register(c *guanchao.Client, source string) error {
	return guanchao.Register(c, endpoint, source, model.MethodFile, []guanchao.Scope{scope(model.VenueXSHG), scope(model.VenueXSHE)}, provider(source))
}

type provider string

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Basket], error) {
	if cursor != "" {
		return guanchao.Page[Basket]{}, model.ErrInvalidRequest
	}
	b, err := read(ctx, q)
	if err != nil {
		return guanchao.Page[Basket]{}, err
	}
	meta := model.Provenance{Source: string(p), Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: b.ETF.Market, Dates: &model.DateRange{Start: b.Day, End: b.Day}}}
	return guanchao.Page[Basket]{Result: model.Result[Basket]{
		Meta: meta, Completeness: model.Complete, Records: []model.Record[Basket]{{Value: b}},
	}}, nil
}

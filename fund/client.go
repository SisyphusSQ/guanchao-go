package fund

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var directoryEndpoint = guanchao.NewEndpoint[Query, Candidate]("fund.directory", func(q Query) (guanchao.Scope, error) {
	if err := q.validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.Market, Venue: q.Venue, Asset: model.AssetFund, Granularity: "snapshot", Dates: &model.DateRange{Start: q.Day, End: q.Day}}, nil
})

// DirectoryEndpoint 返回注册和查询共用的基金目录端点。
func DirectoryEndpoint() *guanchao.Endpoint[Query, Candidate] {
	ep := *directoryEndpoint
	return &ep
}

// Register 为本机注册用户自备基金目录。预期日期范围、资料完整性和版本可见性在查询时核对。
func (d *Directory) Register(c *guanchao.Client) error {
	return d.RegisterFor(c, guanchao.Local)
}

// RegisterFor 仅为基金目录声明自备资料获准使用的环境，不注册净值、排行或持仓。
func (d *Directory) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if d == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	for market, batches := range d.data {
		venues := map[model.Venue]bool{"": true}
		for _, b := range batches {
			for _, e := range b.Entries {
				for _, s := range e.Shares {
					for _, r := range s.Routes {
						venues[r.Venue] = true
					}
				}
			}
		}
		for venue := range venues {
			scopes = append(scopes, guanchao.Scope{Market: market, Venue: venue, Asset: model.AssetFund, Granularity: "snapshot"})
		}
	}
	return guanchao.RegisterFor(c, directoryEndpoint, d.source, model.MethodCustom, scopes, directoryProvider{d}, env)
}

type directoryProvider struct{ d *Directory }

func (p directoryProvider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Candidate], error) {
	if cursor != "" {
		return guanchao.Page[Candidate]{}, model.ErrInvalidRequest
	}
	r, err := p.d.lookup(ctx, q)
	return guanchao.Page[Candidate]{Result: r}, err
}

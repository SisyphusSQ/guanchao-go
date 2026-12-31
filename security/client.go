package security

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var directoryEndpoint = guanchao.NewEndpoint[Query, Candidate]("security.directory", func(q Query) (guanchao.Scope, error) {
	if err := q.validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{
		Market: q.Market, Venue: q.Venue, Asset: q.Asset, Granularity: "day",
		Dates: &model.DateRange{Start: q.Day, End: q.Day},
	}, nil
})

// DirectoryEndpoint 返回注册和查询共用的证券目录端点。
func DirectoryEndpoint() *guanchao.Endpoint[Query, Candidate] {
	ep := *directoryEndpoint
	return &ep
}

// Register 将自备目录注册为本机使用的自定义来源。
func (d *Directory) Register(c *guanchao.Client) error {
	return d.RegisterFor(c, guanchao.Local)
}

// RegisterFor 在已获许可的环境中注册自备目录。允许限定或省略场所、资产，
// 日期、版本和资料完整性在查询时按快照判断。
func (d *Directory) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	var scopes []guanchao.Scope
	seen := make(map[Scope]bool)
	for _, s := range d.scopes {
		for _, venue := range []model.Venue{s.Venue, ""} {
			for _, asset := range []model.AssetClass{s.Asset, ""} {
				key := Scope{Market: s.Market, Venue: venue, Asset: asset}
				if !seen[key] {
					seen[key] = true
					scopes = append(scopes, guanchao.Scope{
						Market: s.Market, Venue: venue, Asset: asset, Granularity: "day",
					})
				}
			}
		}
	}
	return guanchao.RegisterFor(c, directoryEndpoint, d.source, model.MethodCustom, scopes, directoryProvider{d}, env)
}

type directoryProvider struct{ d *Directory }

func (p directoryProvider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Candidate], error) {
	if cursor != "" {
		return guanchao.Page[Candidate]{}, model.ErrInvalidRequest
	}
	result, err := p.d.lookup(ctx, q)
	return guanchao.Page[Candidate]{Result: result}, err
}

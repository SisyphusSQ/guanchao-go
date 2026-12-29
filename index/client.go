package index

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func scope(m model.Market, g string) guanchao.Scope {
	// 指数可以跨交易所，不把任一场所别名当成编制方身份。
	return guanchao.Scope{Market: m, Asset: model.AssetIndex, Granularity: g}
}

func dayScope(q Request) guanchao.Scope {
	s := scope(q.Key.Market, "day")
	s.Dates = &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}
	return s
}

var directoryEndpoint = guanchao.NewEndpoint[Query, Info]("index.directory", func(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.Market, "snapshot")
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
})

var dailyEndpoint = guanchao.NewEndpoint[Request, Daily]("index.daily", func(q Request) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return dayScope(q), nil
})

var valuationEndpoint = guanchao.NewEndpoint[ValuationRequest, Valuation]("index.valuation", func(q ValuationRequest) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return dayScope(q.Request), nil
})

// DirectoryEndpoint 返回指数目录查询端点。
func DirectoryEndpoint() *guanchao.Endpoint[Query, Info] { ep := *directoryEndpoint; return &ep }

// DailyEndpoint 返回指数原始日线端点。
func DailyEndpoint() *guanchao.Endpoint[Request, Daily] { ep := *dailyEndpoint; return &ep }

// ValuationEndpoint 返回指数估值端点。
func ValuationEndpoint() *guanchao.Endpoint[ValuationRequest, Valuation] {
	ep := *valuationEndpoint
	return &ep
}

type provider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (p provider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, guanchao.ErrCursor
	}
	r, err := p(ctx, q)
	if r.Completeness != "" && r.Completeness != model.NotCovered {
		err = nil
	}
	return guanchao.Page[T]{Result: r}, err
}

func (d *Directory) scopes(grain string, include func(entry) bool) []guanchao.Scope {
	seen := map[model.Market]bool{}
	var scopes []guanchao.Scope
	for k, e := range d.data {
		if !seen[k.Market] && include(e) {
			seen[k.Market] = true
			scopes = append(scopes, scope(k.Market, grain))
		}
	}
	return scopes
}

// RegisterDirectory 注册文件中声明的市场和指数目录。
func (d *Directory) RegisterDirectory(c *guanchao.Client) error {
	scopes := d.scopes("snapshot", func(entry) bool { return true })
	return guanchao.Register(c, directoryEndpoint, d.source, model.MethodFile, scopes, provider[Query, Info](d.Lookup))
}

// RegisterDaily 只为含原始日线文件的市场注册端点。
func (d *Directory) RegisterDaily(c *guanchao.Client) error {
	scopes := d.scopes("day", func(e entry) bool { return e.daily.rows != nil })
	if len(scopes) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.Register(c, dailyEndpoint, d.source, model.MethodFile, scopes, provider[Request, Daily](d.Daily))
}

// RegisterValuations 只为含估值文件的市场注册端点。
func (d *Directory) RegisterValuations(c *guanchao.Client) error {
	scopes := d.scopes("day", func(e entry) bool { return len(e.values) > 0 })
	if len(scopes) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.Register(c, valuationEndpoint, d.source, model.MethodFile, scopes, provider[ValuationRequest, Valuation](d.Valuations))
}

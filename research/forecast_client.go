package research

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	forecastEndpoint  = guanchao.NewEndpoint[ForecastQuery, ForecastItem]("research.forecast", ForecastQuery.describe)
	consensusEndpoint = guanchao.NewEndpoint[ConsensusQuery, Consensus]("research.consensus", ConsensusQuery.describe)
)

// ForecastEndpoint 返回机构评级及盈利预测端点。
func ForecastEndpoint() *guanchao.Endpoint[ForecastQuery, ForecastItem] {
	ep := *forecastEndpoint
	return &ep
}

// ConsensusEndpoint 返回供应商原报一致预期端点，不进行本地聚合。
func ConsensusEndpoint() *guanchao.Endpoint[ConsensusQuery, Consensus] {
	ep := *consensusEndpoint
	return &ep
}

type lookup[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (fn lookup[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, model.ErrInvalidRequest
	}
	r, err := fn(ctx, q)
	if r.Completeness != "" {
		err = nil // 客户端从结果汇总失败原因。
	}
	return guanchao.Page[T]{Result: r}, err
}

func stockScopes(markets map[model.Market]bool, grain string) []guanchao.Scope {
	var scopes []guanchao.Scope
	for m := range markets {
		scopes = append(scopes, guanchao.Scope{Market: m, Asset: model.AssetStock, Granularity: grain})
	}
	return scopes
}

// Register 按已提交市场注册自备机构预测。
func (f *Forecasts) Register(c *guanchao.Client) error {
	return f.RegisterFor(c, guanchao.Local)
}

// RegisterFor 仅为明确获准的环境注册自备机构预测及评级。
func (f *Forecasts) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	markets := map[model.Market]bool{}
	for catalog := range f.rows {
		markets[catalog.Market] = true
	}
	return guanchao.RegisterFor(c, forecastEndpoint, f.source, model.MethodCustom, stockScopes(markets, "report"), lookup[ForecastQuery, ForecastItem](f.Lookup), env)
}

// Register 按已提交市场注册供应商原报。
func (idx *ConsensusIndex) Register(c *guanchao.Client) error {
	return idx.RegisterFor(c, guanchao.Local)
}

// RegisterFor 仅为明确获准的环境注册自备供应商原报一致预期。
func (idx *ConsensusIndex) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	markets := map[model.Market]bool{}
	for k := range idx.rows {
		markets[k.market] = true
	}
	return guanchao.RegisterFor(c, consensusEndpoint, idx.source, model.MethodCustom, stockScopes(markets, "fiscal-year"), lookup[ConsensusQuery, Consensus](idx.Lookup), env)
}

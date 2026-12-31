package derivative

import (
	"context"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (m marketKey) scope(grain string) guanchao.Scope {
	return guanchao.Scope{Market: m.market, Venue: m.venue, Asset: m.asset, Granularity: grain}
}

func (q ContractQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Date.Validate() != nil || !validAsset(q.Asset) ||
		q.Kind != "" && !validKind(q.Kind) || q.Month != "" && (!validMonth(q.Month) || q.Kind != "" && q.Kind != Listed) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if err := model.ValidateMarketVenue(q.Market, q.Venue); err != nil {
		return guanchao.Scope{}, err
	}
	if q.Code != "" {
		id := model.InstrumentID{Market: q.Market, Venue: q.Venue, Asset: q.Asset, Code: q.Code}
		if err := id.Validate(); err != nil {
			return guanchao.Scope{}, err
		}
	}
	s := marketKey{q.Market, q.Venue, q.Asset}.scope("day")
	s.Dates = &model.DateRange{Start: q.Date, End: q.Date}
	return s, nil
}

func (q SessionQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.At.String() == "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.Key.market().scope("session"), q.Key.Validate()
}

var (
	contractEndpoint = guanchao.NewEndpoint[ContractQuery, Specification]("derivative.contract", ContractQuery.describe)
	sessionEndpoint  = guanchao.NewEndpoint[SessionQuery, Session]("derivative.session", SessionQuery.describe)
)

// ContractEndpoint 返回当日合约目录及规则查询端点。
func ContractEndpoint() *guanchao.Endpoint[ContractQuery, Specification] {
	ep := *contractEndpoint
	return &ep
}

// SessionEndpoint 返回按原始时刻确定交易日的端点。
func SessionEndpoint() *guanchao.Endpoint[SessionQuery, Session] { ep := *sessionEndpoint; return &ep }

// 自有数据不能占用内置来源标识，直接调用和客户端使用相同的边界。
func checkLocalSource(source string) error {
	if builtin.Reserved(source) {
		return model.ErrUnsupported
	}
	return nil
}

type localReader[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (read localReader[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, guanchao.ErrCursor
	}
	r, err := read(ctx, q)
	if r.Completeness != "" {
		err = nil
	}
	return guanchao.Page[T]{Result: r}, err
}

type sessions struct{ c *Catalog }

func (p sessions) FetchPage(ctx context.Context, q SessionQuery, cursor string) (guanchao.Page[Session], error) {
	if cursor != "" {
		return guanchao.Page[Session]{}, guanchao.ErrCursor
	}
	hit, err := p.c.Session(ctx, q)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return guanchao.Page[Session]{}, err
	}
	var out model.Result[Session]
	out.Meta = p.c.meta(q.Key.ID.Market, hit.Time.TradingDay)
	out.Meta.Origin = model.OriginDerived
	out.Meta.Precision = precision(q.At)
	if err != nil {
		fail(&out, "contract.session", err)
		out.Completeness = model.Failed
	} else {
		out.Records = []model.Record[Session]{{Value: hit}}
		out.Completeness = model.Complete
	}
	return guanchao.Page[Session]{Result: out}, nil
}

func precision(at model.Instant) model.TimePrecision {
	switch digits := at.FractionDigits(); {
	case digits == 0:
		return model.PrecisionSecond
	case digits <= 3:
		return model.PrecisionMillisecond
	case digits <= 6:
		return model.PrecisionMicrosecond
	default:
		return model.PrecisionNanosecond
	}
}

// RegisterContracts 注册本地自有合约目录，不启用交易所网络请求。
func (c *Catalog) RegisterContracts(client *guanchao.Client) error {
	return c.registerContracts(client, "", guanchao.Local)
}

// RegisterContractsFor 按资产和获准环境注册自备目录。仅接受期货或金属，不连带登记其他资产或交易时段。
func (c *Catalog) RegisterContractsFor(client *guanchao.Client, asset model.AssetClass, env guanchao.Environment) error {
	if asset != model.AssetFuture && asset != model.AssetMetal {
		return model.ErrInvalidRequest
	}
	return c.registerContracts(client, asset, env)
}

func (c *Catalog) registerContracts(client *guanchao.Client, asset model.AssetClass, env guanchao.Environment) error {
	var scopes []guanchao.Scope
	for m := range c.byMarket {
		if asset == "" || m.asset == asset {
			scopes = append(scopes, m.scope("day"))
		}
	}
	return guanchao.RegisterFor(client, ContractEndpoint(), c.source, model.MethodCustom, scopes, localReader[ContractQuery, Specification](c.Contracts), env)
}

// RegisterSessions 仅为已提供品种日历的市场、交易所和资产类别注册时刻查询。
func (c *Catalog) RegisterSessions(client *guanchao.Client) error {
	return c.registerSessions(client, "", guanchao.Local)
}

// RegisterSessionsFor 仅为指定资产已有的品种日历登记使用环境。期货和金属须分别注册。
func (c *Catalog) RegisterSessionsFor(client *guanchao.Client, asset model.AssetClass, env guanchao.Environment) error {
	if asset != model.AssetFuture && asset != model.AssetMetal {
		return model.ErrInvalidRequest
	}
	return c.registerSessions(client, asset, env)
}

func (c *Catalog) registerSessions(client *guanchao.Client, asset model.AssetClass, env guanchao.Environment) error {
	seen := make(map[marketKey]bool)
	var scopes []guanchao.Scope
	for k := range c.schedules {
		if (asset == "" || k.asset == asset) && !seen[k.marketKey] {
			scopes = append(scopes, k.scope("session"))
			seen[k.marketKey] = true
		}
	}
	return guanchao.RegisterFor(client, SessionEndpoint(), c.source, model.MethodCustom, scopes, sessions{c}, env)
}

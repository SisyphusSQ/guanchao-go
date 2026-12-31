package guanchao

import (
	"context"
	"reflect"
	"regexp"
	"sync"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Scope 是从业务请求中提取的查询范围，也用于声明某一条可处理的范围。
// 空场所或资产只匹配同样不适用该维度的请求。声明不带时间区间时不限制日期。
type Scope struct {
	Market      model.Market
	Venue       model.Venue
	Asset       model.AssetClass
	Granularity string
	Dates       *model.DateRange
	Times       *model.TimeRange
}

func (s Scope) coverage() model.Coverage {
	return model.Coverage{Market: s.Market, Dates: s.Dates, Times: s.Times}
}

func (s Scope) clone() Scope {
	if s.Dates != nil {
		dates := *s.Dates
		s.Dates = &dates
	}
	if s.Times != nil {
		times := *s.Times
		s.Times = &times
	}
	return s
}

var (
	publicName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)
	grainName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
)

func (s Scope) validate() error {
	if !grainName.MatchString(s.Granularity) {
		return model.ErrInvalidRequest
	}
	if err := s.coverage().Validate(); err != nil {
		return model.NewError(model.ErrInvalidRequest, err)
	}
	if s.Venue != "" {
		if err := model.ValidateMarketVenue(s.Market, s.Venue); err != nil {
			return model.NewError(model.ErrInvalidRequest, err)
		}
	}
	if s.Asset != "" {
		if err := s.Asset.Validate(); err != nil {
			return model.NewError(model.ErrInvalidRequest, err)
		}
	}
	return nil
}

// Selection 要求调用方明确指定来源和方式。Use 仅用于内置路径的用途审查。
type Selection struct {
	Source string
	Method model.Method
	Use    admission.Use
}

// Capability 是某个适配器声明的能力，不表示当前请求已获准。
type Capability struct {
	Name    string
	Source  string
	Method  model.Method
	Scope   Scope
	Builtin bool
}

// Endpoint 绑定能力名称、请求类型和返回的记录类型。注册和查询必须使用同一端点。
type Endpoint[Q, T any] struct {
	def *endpointDefinition[Q]
}

type endpointDefinition[Q any] struct {
	name     string
	describe func(Q) (Scope, error)
}

// NewEndpoint 创建业务端点。describe 必须只校验请求并从中提取真实范围，不读取来源。
// 每个业务能力定义一次，供不同来源共用。无效名称和缺失的描述函数在注册或查询时被拒绝。
func NewEndpoint[Q, T any](name string, describe func(Q) (Scope, error)) *Endpoint[Q, T] {
	return &Endpoint[Q, T]{def: &endpointDefinition[Q]{name: name, describe: describe}}
}

func (e *Endpoint[Q, T]) valid() bool {
	return e != nil && e.def != nil && e.def.describe != nil && publicName.MatchString(e.def.name)
}

// Provider 只需实现一种业务请求的取页方法。初次请求的 cursor 为空。
type Provider[Q, T any] interface {
	FetchPage(ctx context.Context, request Q, cursor string) (Page[T], error)
}

// Client 按实例持有注册表和内置准入快照。可并发注册和查询，注册后不应复制。
type Client struct {
	mu          sync.RWMutex
	catalog     admission.Catalog
	routes      map[admission.Path]registration
	http        map[string]*httpTarget
	pageLimit   uint
	environment Environment
}

// 仅注册表内部擦除类型。取出时同时验证端点身份和适配器类型。
type registration struct {
	capability   Capability
	definition   any
	provider     any
	environments Environment
}

// Option 仅在构造客户端时生效。
type Option struct{ apply func(*Client) }

// WithCatalog 指定内置准入快照。例如使用 Catalog.Disable 的结果缩小可用范围。
// 即使快照为空，随 SDK 发布的来源标识仍不能由外部适配器占用。
func WithCatalog(catalog admission.Catalog) Option {
	return Option{apply: func(c *Client) { c.catalog = catalog }}
}

// WithPageLimit 限制一次自动翻页最多取得的页数，含空页和跨日期窗口的页面。
// 0 不另设页数上限。每个批次子请求、每次 Stream 续取独立计数。
// 限制只约束取页次数，单次请求的超时、单页大小和整个任务的截止时刻由调用方另行指定。
func WithPageLimit(pages uint) Option {
	return Option{apply: func(c *Client) { c.pageLimit = pages }}
}

// NewClient 建立空注册表，不联网，不读取凭据，也没有默认共享实例。
func NewClient(options ...Option) *Client {
	c := &Client{
		environment: Local,
		catalog:     admission.Builtin(),
		routes:      make(map[admission.Path]registration),
		http:        make(map[string]*httpTarget),
	}
	for _, opt := range options {
		if opt.apply != nil {
			opt.apply(c)
		}
	}
	return c
}

func pathFor(name, source string, method model.Method, s Scope) admission.Path {
	return admission.Path{
		Source: source, Mode: admission.Mode(method), Capability: name,
		Market: s.Market, Venue: s.Venue, Asset: s.Asset, Granularity: s.Granularity,
	}
}

func validMethod(m model.Method) bool {
	return m == model.MethodOnline || m == model.MethodFile || m == model.MethodCompute || m == model.MethodCustom
}

// 实现接口的指针或函数自身仍可能为 nil。
func nilImplementation(impl any) bool {
	v := reflect.ValueOf(impl)
	return !v.IsValid() || (v.Kind() == reflect.Pointer || v.Kind() == reflect.Func) && v.IsNil()
}

// Register 一次性注册某个适配器的本机声明。其他环境使用 RegisterFor。同一精确路径不能覆盖或重复注册。
// 适配器由调用方持有，使用结束后由调用方负责关闭。
func Register[Q, T any](c *Client, ep *Endpoint[Q, T], source string, method model.Method, scopes []Scope, provider Provider[Q, T]) error {
	return RegisterFor(c, ep, source, method, scopes, provider, Local)
}

// RegisterFor 为同一组路径声明适用环境。跨环境使用须显式列出全部允许的用途。
// 在线获取不能声明为离线。内置来源仍须通过准入，外部来源由注册方核实授权。
func RegisterFor[Q, T any](c *Client, ep *Endpoint[Q, T], source string, method model.Method, scopes []Scope, provider Provider[Q, T], environments Environment) error {
	if c == nil || c.routes == nil || !ep.valid() || !publicName.MatchString(source) ||
		!environments.valid() || method == model.MethodOnline && environments&Offline != 0 ||
		!validMethod(method) || len(scopes) == 0 || nilImplementation(provider) {
		return model.ErrInvalidRequest
	}
	bound, trusted := provider.(*builtin.Provider[Q, Page[T]])
	if trusted != builtin.ReservedASCII(source) || (trusted && !bound.Matches(source, method)) {
		return model.ErrUnsupported
	}

	entries := make(map[admission.Path]registration, len(scopes))
	for _, scope := range scopes {
		if err := scope.validate(); err != nil {
			return err
		}
		key := pathFor(ep.def.name, source, method, scope)
		if _, duplicate := entries[key]; duplicate {
			return model.ErrInvalidRequest
		}
		entries[key] = registration{
			capability: Capability{Name: ep.def.name, Source: source, Method: method, Scope: scope.clone(), Builtin: trusted},
			definition: ep.def, provider: provider, environments: environments,
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range entries {
		if _, exists := c.routes[key]; exists {
			return model.ErrInvalidRequest
		}
	}
	for key, entry := range entries {
		c.routes[key] = entry
	}
	return nil
}

// Capabilities 返回给定来源的声明副本，次序不代表优先级。实际请求用 Check 判断。
func (c *Client) Capabilities(source string) []Capability {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var caps []Capability
	for key, entry := range c.routes {
		if key.Source == source {
			capability := entry.capability
			capability.Scope = capability.Scope.clone()
			caps = append(caps, capability)
		}
	}
	return caps
}

// Check 校验实际业务请求、适配器声明和内置准入，不调用 Provider。
func Check[Q, T any](c *Client, ep *Endpoint[Q, T], selection Selection, q Q) error {
	_, _, err := resolve(c, ep, selection, q)
	return err
}

func resolve[Q, T any](c *Client, ep *Endpoint[Q, T], selection Selection, q Q) (Provider[Q, T], Scope, error) {
	if c == nil || c.routes == nil || !ep.valid() || !publicName.MatchString(selection.Source) || !validMethod(selection.Method) {
		return nil, Scope{}, model.ErrInvalidRequest
	}
	// describe 来自业务包。校验、准入和分派须始终使用调用开始时的同一份定义。
	def := ep.def
	scope, err := def.describe(q)
	if err != nil {
		return nil, Scope{}, model.NewError(model.ErrInvalidRequest, err)
	}
	if err := scope.validate(); err != nil {
		return nil, Scope{}, err
	}
	key := pathFor(def.name, selection.Source, selection.Method, scope)
	if err := c.admit(key, selection.Use); err != nil {
		return nil, Scope{}, err
	}
	c.mu.RLock()
	entry, ok := c.routes[key]
	c.mu.RUnlock()
	if !ok || entry.definition != def || !entry.supports(c.environment) {
		return nil, Scope{}, model.ErrUnsupported
	}
	p, ok := entry.provider.(Provider[Q, T])
	if !ok {
		return nil, Scope{}, model.ErrUnsupported
	}
	if !covers(entry.capability.Scope.coverage(), scope.coverage()) {
		return nil, Scope{}, model.ErrNotCovered
	}
	return p, scope.clone(), nil
}

func covers(outer, inner model.Coverage) bool {
	if outer.Market != inner.Market {
		return false
	}
	if d := outer.Dates; d != nil {
		return inner.Dates != nil && d.Contains(inner.Dates.Start) && d.Contains(inner.Dates.End)
	}
	if r := outer.Times; r != nil {
		return inner.Times != nil && !inner.Times.Start.Before(r.Start) && !inner.Times.End.After(r.End)
	}
	return true
}

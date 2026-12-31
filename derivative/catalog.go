package derivative

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Data 是调用方有权使用的目录、合约规格与品种场次。缺规则或场次时可独立查询目录。
type Data struct {
	Contracts []Contract
	Rules     []Rule
	Schedules []Schedule
}

type marketKey struct {
	market model.Market
	venue  model.Venue
	asset  model.AssetClass
}

type productKey struct {
	marketKey
	product string
	group   string
}

func (k Key) market() marketKey { return marketKey{k.ID.Market, k.ID.Venue, k.ID.Asset} }

func (c Contract) product() productKey { return productKey{c.market(), c.Product, c.SessionGroup} }

// Catalog 独立保存输入快照，可并发查询。所有代码均按场所原文严格匹配。
type Catalog struct {
	source    string
	contracts map[Key]Contract
	byMarket  map[marketKey][]Key
	byCode    map[model.InstrumentID][]Key
	rules     map[Key][]Rule
	schedules map[productKey]*schedule
}

func (c *Catalog) meta(market model.Market, day model.Date) model.Provenance {
	p := model.Provenance{Source: c.source, Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: market}}
	if day != "" {
		p.Coverage.Dates = &model.DateRange{Start: day, End: day}
	}
	return p
}

func compareKey(a, b Key) int {
	return cmp.Or(cmp.Compare(a.Product, b.Product), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Month, b.Month), cmp.Compare(a.ID.Code, b.ID.Code))
}

// NewCatalog 载入自有资料，按完整身份索引。不同合约可以共用短代码，查询时不得猜测年份。
func NewCatalog(source string, data Data) (*Catalog, error) {
	if len(data.Contracts) == 0 {
		return nil, model.ErrInvalidRequest
	}
	c := &Catalog{source: source, contracts: make(map[Key]Contract), byMarket: make(map[marketKey][]Key),
		byCode: make(map[model.InstrumentID][]Key), rules: make(map[Key][]Rule), schedules: make(map[productKey]*schedule)}
	if err := c.meta(data.Contracts[0].ID.Market, "").Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for _, row := range data.Contracts {
		if err := row.validate(); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		row = row.clone()
		slices.Sort(row.Aliases)
		row.Aliases = slices.Compact(row.Aliases)
		k := row.Key
		if prev, exists := c.contracts[k]; exists {
			if !reflect.DeepEqual(prev, row) {
				return nil, &ContractError{Key: k, Err: model.ErrVersionConflict}
			}
			continue
		}
		c.contracts[k] = row
		c.byMarket[k.market()] = append(c.byMarket[k.market()], k)
		c.byCode[k.ID] = append(c.byCode[k.ID], k)
		for _, alias := range row.Aliases {
			if alias != k.ID.Code {
				id := k.ID
				id.Code = alias
				c.byCode[id] = append(c.byCode[id], k)
			}
		}
	}
	for _, keys := range c.byMarket {
		slices.SortFunc(keys, compareKey)
	}
	for _, keys := range c.byCode {
		slices.SortFunc(keys, compareKey)
	}
	for _, r := range data.Rules {
		if _, ok := c.contracts[r.Key]; !ok {
			return nil, &ContractError{Key: r.Key, Version: r.Version, Err: model.ErrCodeNotFound}
		}
		if err := r.validate(); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		if r.Option != nil && !r.Option.Target.matches(c.contracts[r.Key].Underlying) {
			return nil, &ContractError{Key: r.Key, Version: r.Version, Err: ErrOptionTarget}
		}
		if !slices.ContainsFunc(c.rules[r.Key], func(v Rule) bool { return reflect.DeepEqual(v, r) }) {
			c.rules[r.Key] = append(c.rules[r.Key], r.clone())
		}
	}
	for _, input := range data.Schedules {
		k := productKey{marketKey{input.Market, input.Venue, input.Asset}, input.Product, input.SessionGroup}
		if c.schedules[k] != nil {
			return nil, model.ErrVersionConflict
		}
		if !slices.ContainsFunc(c.byMarket[k.marketKey], func(key Key) bool { return key.Kind != Continuous && c.contracts[key].product() == k }) {
			return nil, model.ErrCodeNotFound
		}
		s, err := newSchedule(source, input)
		if err != nil {
			return nil, err
		}
		c.schedules[k] = s
	}
	return c, nil
}

// 已生效区间重叠时无法仅按发布日期判断哪套规格适用。
func (c *Catalog) spec(contract Contract, day model.Date, asOf time.Time) (Specification, error) {
	spec := Specification{Contract: contract.clone()}
	if contract.Kind == Continuous {
		return spec, nil
	}
	for _, r := range c.rules[contract.Key] {
		if !r.Valid.Contains(day) {
			continue
		}
		visible, err := r.Published.VisibleAt(asOf)
		if err != nil {
			return Specification{Contract: spec.Contract}, err
		}
		if !visible {
			continue
		}
		if spec.Rule != nil {
			return Specification{Contract: spec.Contract}, ErrRuleConflict
		}
		rule := r.clone()
		spec.Rule = &rule
	}
	if spec.Rule == nil {
		return spec, ErrRuleMissing
	}
	return spec, nil
}

func fail[T any](r *model.Result[T], object string, err error) {
	kind := model.ErrData
	switch {
	case errors.Is(err, model.ErrUnsupported):
		kind = model.ErrUnsupported
	case errors.Is(err, model.ErrTimeUncertain), errors.Is(err, model.ErrNotCovered), errors.Is(err, model.ErrCodeNotFound):
		kind = model.ErrNotCovered
	}
	f := model.Failure{Object: object, Coverage: r.Meta.Coverage, Err: model.NewError(kind, err)}
	var detail *ContractError
	if errors.As(err, &detail) {
		id := detail.Key.ID
		f.Instrument = &id
	}
	r.Failures = append(r.Failures, f)
}

func finish[T any](r model.Result[T]) (model.Result[T], error) {
	if len(r.Failures) == 0 {
		r.Completeness = model.Complete
	} else if len(r.Records) > 0 {
		r.Completeness = model.Partial
	} else {
		r.Completeness = model.Failed
	}
	return r, r.Err()
}

func (q ContractQuery) matches(k Key) bool {
	return (q.Product == "" || q.Product == k.Product) && (q.Month == "" || q.Month == k.Month) && (q.Kind == "" || q.Kind == k.Kind)
}

// Contracts 返回指定交易日存续且截至 AsOf 已知的目录。未传 Code 时可按品种列举各月。
// 传入代码时只接受唯一匹配，跨年缩写仍有歧义时返回 model.ErrAmbiguousCode。
func (c *Catalog) Contracts(ctx context.Context, q ContractQuery) (model.Result[Specification], error) {
	var out model.Result[Specification]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = c.meta(q.Market, q.Date)
	keys := c.byMarket[marketKey{q.Market, q.Venue, q.Asset}]
	if len(keys) == 0 {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	id := model.InstrumentID{Market: q.Market, Venue: q.Venue, Asset: q.Asset, Code: q.Code}
	if q.Code != "" {
		keys = c.byCode[id]
	}
	var active []Contract
	var inactive *ContractError
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return model.Result[Specification]{}, err
		}
		if !q.matches(k) {
			continue
		}
		contract := c.contracts[k]
		visible, err := contract.Published.VisibleAt(q.AsOf)
		if err != nil {
			fail(&out, "contract", &ContractError{Key: k, Date: q.Date, Err: err})
			continue
		}
		if !visible {
			continue
		}
		if !contract.active(q.Date) {
			inactive = &ContractError{Key: k, Date: q.Date, Err: ErrInactive}
			continue
		}
		active = append(active, contract)
	}
	if q.Code != "" {
		target := Key{ID: id, Product: q.Product, Month: q.Month, Kind: q.Kind}
		switch {
		case len(active) > 1:
			candidates := make([]Key, len(active))
			for i, candidate := range active {
				candidates[i] = candidate.Key
			}
			fail(&out, "contract", &ContractError{Key: target, Date: q.Date, Candidates: candidates, Err: model.ErrAmbiguousCode})
		case len(active) == 0 && len(out.Failures) == 0:
			if inactive != nil {
				fail(&out, "contract", inactive)
			} else {
				fail(&out, "contract", &ContractError{Key: target, Date: q.Date, Err: model.ErrCodeNotFound})
			}
		}
		if len(out.Failures) > 0 {
			return finish(out)
		}
	}
	for _, contract := range active {
		spec, err := c.spec(contract, q.Date, q.AsOf)
		if err != nil {
			fail(&out, "contract.rule", &ContractError{Key: contract.Key, Date: q.Date, Err: err})
		}
		r := model.Record[Specification]{Value: spec}
		if contract.Kind == Continuous {
			meta := out.Meta
			meta.Origin = model.OriginDerived
			r.Meta = &meta
		}
		out.Records = append(out.Records, r)
	}
	return finish(out)
}

// Resolve 按代码或别名取唯一的当日规格。缺规则时使用 Contracts 可另查已知目录。
func (c *Catalog) Resolve(ctx context.Context, q ContractQuery) (Specification, error) {
	if q.Code == "" {
		return Specification{}, model.ErrInvalidRequest
	}
	result, err := c.Contracts(ctx, q)
	if err != nil {
		return Specification{}, err
	}
	return result.Records[0].Value, nil
}

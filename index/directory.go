package index

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Query 在一个市场、业务日和信息截止时刻下精确匹配所有非空条件。
// Alias 是另行确认的场所行情标识，不覆盖编制方原码。
type Query struct {
	Market                  model.Market
	Compiler, Code, Version string
	Kind                    Kind
	Currency                model.Currency
	Alias                   *model.InstrumentID
	Day                     model.Date
	AsOf                    time.Time
	Publisher               string // 发布方与编制方分别精确匹配。
	Name                    string // 原名或业务日有效且已披露的别名。
}

func (q Query) valid() bool {
	if (model.Coverage{Market: q.Market}).Validate() != nil || q.Day.Validate() != nil || q.AsOf.IsZero() {
		return false
	}
	if a := q.Alias; a != nil && (a.Validate() != nil || a.Asset != model.AssetIndex || a.Market != q.Market) {
		return false
	}
	return (q.Currency == "" || q.Currency.Validate() == nil) && (q.Kind == "" || q.Kind == Price || q.Kind == TotalReturn || q.Kind == NetReturn)
}

func (q Query) matches(i Info) bool {
	k := i.Key
	return k.Market == q.Market && (q.Compiler == "" || q.Compiler == k.Compiler) && (q.Code == "" || q.Code == k.Code) &&
		(q.Version == "" || q.Version == k.Version) && (q.Kind == "" || q.Kind == k.Kind) && (q.Currency == "" || q.Currency == k.Currency) &&
		(q.Publisher == "" || q.Publisher == i.Publisher) && q.matchesAlias(i)
}

func (q Query) matchesAlias(i Info) bool {
	byID := q.Alias == nil || slices.Contains(i.Aliases, *q.Alias)
	byName := q.Name == "" || q.Name == i.Name
	if byID && byName {
		return true
	}
	for _, a := range i.AliasPeriods {
		if !a.Effective.Contains(q.Day) {
			continue
		}
		if q.Alias != nil && a.ID != nil && *a.ID == *q.Alias {
			byID = true
		}
		byName = byName || a.Name == q.Name
	}
	return byID && byName
}

// 先按业务日挑选相关候选，再按披露时点过滤别名。即使按编制方代码查询也不能泄漏未来名称。
func (i Info) visibleAliases(q Query) (Info, error) {
	aliases := i.AliasPeriods
	i.AliasPeriods = nil
	var uncertain error
	for _, a := range aliases {
		if !a.Effective.Contains(q.Day) {
			continue
		}
		known, err := a.Evidence.Published.VisibleAt(q.AsOf)
		if err != nil {
			uncertain = err
			continue
		}
		if !known {
			continue
		}
		a.ID = copyOf(a.ID)
		a.Evidence = a.Evidence.clone()
		i.AliasPeriods = append(i.AliasPeriods, a)
	}
	return i, uncertain
}

func (d *Directory) meta(market model.Market, first, last model.Date) model.Provenance {
	return model.Provenance{Source: d.source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: market, Dates: &model.DateRange{Start: first, End: last}}}
}

func fail[T any](r *model.Result[T], day model.Date, object string, cause error) {
	kind := model.ErrNotCovered
	if errors.Is(cause, model.ErrVersionConflict) || errors.Is(cause, DuplicateSecurity) || errors.Is(cause, InvalidWeight) {
		kind = model.ErrData
	}
	r.Failures = append(r.Failures, model.Failure{Object: object,
		Coverage: model.Coverage{Market: r.Meta.Coverage.Market, Dates: &model.DateRange{Start: day, End: day}},
		Err:      model.NewError(kind, cause)})
}

func finish[T any](r model.Result[T]) (model.Result[T], error) {
	switch {
	case len(r.Failures) > 0 && len(r.Records) == 0:
		r.Completeness = model.Failed
	case len(r.Failures) > 0:
		r.Completeness = model.Partial
	case len(r.Records) == 0:
		r.Completeness = model.NotCovered
	default:
		r.Completeness = model.Complete
	}
	return r, r.Err()
}

// Lookup 返回文件中已生效且可知的候选。未匹配到时不声称市场中不存在该指数。
func (d *Directory) Lookup(ctx context.Context, q Query) (model.Result[Info], error) {
	if !q.valid() {
		return model.Result[Info]{}, model.ErrInvalidRequest
	}
	r := model.Result[Info]{Meta: d.meta(q.Market, q.Day, q.Day)}
	for _, k := range d.keys {
		if err := ctx.Err(); err != nil {
			return model.Result[Info]{}, err
		}
		i := d.data[k].info
		if !q.matches(i) || !i.Effective.Contains(q.Day) {
			continue
		}
		ok, err := i.Evidence.Published.VisibleAt(q.AsOf)
		if err != nil {
			fail(&r, q.Day, "index.directory", err)
			continue
		}
		if !ok {
			continue
		}
		i, err = i.visibleAliases(q)
		if err != nil {
			fail(&r, q.Day, "index.alias", err)
		}
		if !q.matchesAlias(i) {
			continue
		}
		i.History = copyOf(i.History)
		i.Aliases = slices.Clone(i.Aliases)
		i.Evidence = i.Evidence.clone()
		meta := r.Meta
		meta.Collected = copyOf(&i.Evidence.Collected)
		r.Records = append(r.Records, model.Record[Info]{Value: i, Meta: &meta})
	}
	return finish(r)
}

// Resolve 要求有代码、名称或场所别名且候选唯一。同码多版本时须补充身份条件。
func (d *Directory) Resolve(ctx context.Context, q Query) (Info, error) {
	if q.Code == "" && q.Alias == nil && q.Name == "" {
		return Info{}, model.ErrInvalidRequest
	}
	r, err := d.Lookup(ctx, q)
	if len(r.Records) > 1 {
		return Info{}, errors.Join(model.ErrAmbiguousCode, err)
	}
	if err != nil {
		return Info{}, err
	}
	return r.Records[0].Value, nil
}

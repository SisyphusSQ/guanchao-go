package security

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Query 在明确的市场、业务日、信息截止点内检索。场所与资产可省略。
// ID、Code、Name、Contains 必须且只能指定一项。Provider 仅用于来源原码查询。
type Query struct {
	Market   model.Market
	Venue    model.Venue
	Asset    model.AssetClass
	Day      model.Date
	AsOf     time.Time
	ID       ID
	Code     string // Provider 为空时只匹配规范本地代码。
	Provider string
	Name     string // 精确匹配简称、全称或别名。
	Contains string // 在规范代码和各名称中按子串查找，仅供候选检索。
}

func (q Query) validate() error {
	count := 0
	for _, value := range []string{string(q.ID), q.Code, q.Name, q.Contains} {
		if value != "" {
			count++
		}
	}
	if count != 1 || q.Provider != "" && q.Code == "" || q.AsOf.IsZero() || q.Day.Validate() != nil ||
		(model.Coverage{Market: q.Market}).Validate() != nil ||
		q.Venue != "" && model.ValidateMarketVenue(q.Market, q.Venue) != nil ||
		q.Asset != "" && q.Asset.Validate() != nil {
		return model.ErrInvalidRequest
	}
	return nil
}

func (q Query) includes(s Scope) bool {
	return q.Market == s.Market && (q.Venue == "" || q.Venue == s.Venue) && (q.Asset == "" || q.Asset == s.Asset)
}

func (q Query) matches(e Entry) bool {
	switch {
	case q.ID != "":
		return q.ID == e.ID
	case q.Provider != "":
		return q.Code == e.Codes[q.Provider]
	case q.Code != "":
		return q.Code == e.Instrument.Code
	case q.Name != "":
		return q.Name == e.ShortName || q.Name == e.FullName || slices.Contains(e.Aliases, q.Name)
	default:
		contains := func(s string) bool { return strings.Contains(s, q.Contains) }
		return contains(e.Instrument.Code) || contains(e.ShortName) || contains(e.FullName) || slices.ContainsFunc(e.Aliases, contains)
	}
}

// Lookup 返回候选与查询完整性。遇到部分缺失时，候选和错误同时有效。
func (d *Directory) Lookup(ctx context.Context, q Query) (model.Result[Candidate], error) {
	if err := q.validate(); err != nil {
		return model.Result[Candidate]{}, err
	}
	result, err := d.lookup(ctx, q)
	if err != nil {
		return result, err
	}
	return result, result.Err()
}

// Resolve 仅在精确检索覆盖完整、恰有一个候选时返回证券。
func (d *Directory) Resolve(ctx context.Context, q Query) (Candidate, error) {
	if q.Contains != "" {
		return Candidate{}, model.ErrInvalidRequest
	}
	result, err := d.Lookup(ctx, q)
	if len(result.Records) > 1 {
		return Candidate{}, errors.Join(model.ErrAmbiguousCode, err)
	}
	if err != nil {
		return Candidate{}, err
	}
	if len(result.Records) == 0 {
		return Candidate{}, model.ErrCodeNotFound
	}
	return result.Records[0].Value, nil
}

func (d *Directory) lookup(ctx context.Context, q Query) (model.Result[Candidate], error) {
	coverage := model.Coverage{Market: q.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	out := model.Result[Candidate]{Meta: d.meta(coverage)}
	var requested, available int
	onlyMissing := true
	for _, scope := range d.scopes {
		if !q.includes(scope) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return model.Result[Candidate]{}, err
		}
		requested++
		batch, cause := d.selectSnapshot(scope, q.Day, q.AsOf)
		if batch != nil {
			available++
			complete := batch.Complete
			for _, entry := range batch.Entries {
				if err := ctx.Err(); err != nil {
					return model.Result[Candidate]{}, err
				}
				if !entry.Dates.Contains(q.Day) {
					continue
				}
				if q.Provider != "" && entry.Codes[q.Provider] == "" {
					complete = false
				}
				if q.matches(entry) {
					out.Records = append(out.Records, model.Record[Candidate]{Value: Candidate{
						Entry: entry.clone(), Published: clonePublication(batch.Published),
					}})
				}
			}
			if complete {
				continue
			}
		}
		if cause == nil {
			cause = model.NewError(model.ErrNotCovered, nil)
		} else {
			onlyMissing = false
		}
		out.Failures = append(out.Failures, model.Failure{Object: scope.label(), Coverage: coverage, Err: cause})
	}
	switch {
	case requested == 0:
		return model.Result[Candidate]{}, model.ErrUnsupported
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case available > 0:
		out.Completeness = model.Partial
	case onlyMissing:
		out.Completeness = model.NotCovered
		out.Failures = nil
	default:
		out.Completeness = model.Failed
	}
	return out, nil
}

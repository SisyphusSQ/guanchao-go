package security

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// CompanyStock 为一个发行主体的证券。ID 使用同一目录的稳定键。
// 简称、交易币种和原码随证券变化，不作为发行主体的标识。
type CompanyStock struct {
	ID         ID
	Instrument model.InstrumentID
	ShortName  string
	Currency   model.Currency
}

// Company 是有披露依据的一版境内上市公司资料，至少关联一只境内证券，也可列出境外证券。Issuer 由使用者核定，可跨名称和证券代码变化。
// Effective 只覆盖本版全部资料及证券关系共同有效的日期，单日快照不能外推。
// Business 为空表示没有取得主营业务。Updated 是本版资料更新日，不替代公告时间。
type Company struct {
	Issuer     string
	Name       string
	Business   string
	Updated    model.Date `json:",omitempty"`
	Effective  model.DateRange
	Securities []CompanyStock
	Notice     content.Origin
	Collected  *model.Instant `json:",omitempty"`
}

// CompanyQuery 按主体或完整证券身份查公司。Day 为业务日，AsOf 为信息截止时间。
type CompanyQuery struct {
	Issuer     string
	Instrument *model.InstrumentID
	Day        model.Date
	AsOf       time.Time
}

func (c Company) valid() bool {
	if strings.TrimSpace(c.Issuer) == "" || strings.TrimSpace(c.Name) == "" || c.Effective.Validate() != nil ||
		c.Notice.Validate() != nil || c.Updated != "" && c.Updated.Validate() != nil || c.Collected != nil && c.Collected.String() == "" || len(c.Securities) == 0 {
		return false
	}
	domestic := false
	for i, s := range c.Securities {
		domestic = domestic || s.Instrument.Market == model.MarketCN
		if strings.TrimSpace(string(s.ID)) == "" || s.Instrument.Validate() != nil || s.Instrument.Asset != model.AssetStock ||
			s.Currency != "" && s.Currency.Validate() != nil {
			return false
		}
		for _, p := range c.Securities[:i] {
			if p.ID == s.ID || p.Instrument == s.Instrument {
				return false
			}
		}
	}
	return domestic
}

func (c Company) has(id model.InstrumentID) bool {
	return slices.ContainsFunc(c.Securities, func(s CompanyStock) bool { return s.Instrument == id })
}

// CompanyAt 在调用方已核实的公司快照中按时点查询。对同一主体先选版，再核对本版证券，
// 不能用旧版关系把已经移出的证券查回。缺主营业务时保留主体资料及缺口。
func CompanyAt(ctx context.Context, source string, rows []Company, q CompanyQuery) (model.Result[Company], error) {
	var out model.Result[Company]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if (q.Instrument == nil) == (q.Issuer == "") || q.AsOf.IsZero() || q.Day.Validate() != nil || q.Instrument != nil && (q.Instrument.Validate() != nil || q.Instrument.Asset != model.AssetStock) {
		return out, model.ErrInvalidRequest
	}
	coverage := model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	if q.Instrument != nil {
		coverage.Market = q.Instrument.Market
	}
	out.Meta = model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: coverage}
	if err := out.Meta.Validate(); err != nil {
		return model.Result[Company]{}, err
	}
	fail := func(field string, kind model.ErrorKind, cause error) (model.Result[Company], error) {
		out.Completeness = model.Failed
		if len(out.Records) > 0 {
			out.Completeness = model.Partial
		}
		out.Failures = []model.Failure{{Object: field, Err: model.NewError(kind, cause), Coverage: coverage}}
		return out, out.Err()
	}
	var candidates []string
	if q.Instrument == nil {
		candidates = append(candidates, q.Issuer)
	}
	for _, c := range rows {
		if err := ctx.Err(); err != nil {
			return model.Result[Company]{}, err
		}
		if !c.valid() {
			return fail("company", model.ErrData, nil)
		}
		if q.Instrument != nil && c.Effective.Contains(q.Day) && c.has(*q.Instrument) {
			known, err := c.Notice.Published.VisibleAt(q.AsOf)
			if err != nil {
				return fail("published", model.ErrNotCovered, err)
			}
			if known && !slices.Contains(candidates, c.Issuer) {
				candidates = append(candidates, c.Issuer)
			}
		}
	}
	var selected *Company
	for _, issuer := range candidates {
		var times []model.VersionTimes
		var versions []Company
		byNotice := map[content.ID]int{}
		for _, c := range rows {
			if c.Issuer != issuer || !c.Effective.Contains(q.Day) {
				continue
			}
			visible, err := c.Notice.Published.VisibleAt(q.AsOf)
			if err != nil {
				return fail("published", model.ErrNotCovered, err)
			}
			if !visible {
				continue
			}
			if j, ok := byNotice[c.Notice.ID]; ok {
				existing := versions[j]
				existing.Collected = c.Collected
				if !reflect.DeepEqual(existing, c) {
					return fail("company", model.ErrData, model.ErrVersionConflict)
				}
				at := versions[j].Collected
				if c.Collected != nil && (at == nil || c.Collected.Time().Before(at.Time())) {
					versions[j].Collected = c.Collected
				}
				continue
			}
			byNotice[c.Notice.ID] = len(versions)
			times = append(times, model.VersionTimes{Published: c.Notice.Published})
			versions = append(versions, c)
		}
		if len(times) == 0 {
			continue
		}
		best, err := model.LatestPublished(times)
		if err != nil {
			kind := model.ErrData
			if errors.Is(err, model.ErrTimeUncertain) {
				kind = model.ErrNotCovered
			}
			return fail("company", kind, err)
		}
		v := versions[best]
		if q.Instrument != nil && !v.has(*q.Instrument) {
			continue
		}
		if selected != nil {
			return fail("issuer", model.ErrData, model.ErrAmbiguousCode)
		}
		selected = &v
	}
	if selected == nil {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	c := *selected
	c.Notice.Published = clonePublication(c.Notice.Published)
	c.Securities = slices.Clone(c.Securities)
	if c.Collected != nil && !c.Collected.Time().After(q.AsOf) {
		at := *c.Collected
		c.Collected = &at
		out.Meta.Collected = &at
	} else {
		c.Collected = nil
	}
	out.Records = []model.Record[Company]{{Value: c}}
	if strings.TrimSpace(c.Business) == "" {
		return fail("business", model.ErrNotCovered, nil)
	}
	out.Completeness = model.Complete
	return out, nil
}

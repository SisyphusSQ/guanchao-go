package fund

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Query 按市场、适用日与信息截止点选取可见版本，其他条件同时满足。
// Name 精确匹配产品或份额名称。Contains 是名称或代码的子串，只可检索候选。
// Alias 和 Source 必须一起填写。TradingCode、Channel 与 Venue 必须命中同一渠道。
type Query struct {
	Market      model.Market
	Day         model.Date
	AsOf        time.Time
	Product     ProductID
	Share       ShareID
	ProductCode string
	ShareCode   string
	TradingCode string
	Channel     Channel
	Venue       model.Venue
	Name        string
	Contains    string
	Source      string
	Alias       string
	Class       string
	Category    Category
}

func (q Query) validate() error {
	if (model.Coverage{Market: q.Market}).Validate() != nil || q.Day.Validate() != nil || q.AsOf.IsZero() ||
		q.Venue != "" && (q.Channel == OffExchange || model.ValidateMarketVenue(q.Market, q.Venue) != nil) ||
		q.Channel != "" && q.Channel != Exchange && q.Channel != OffExchange || (q.Source == "") != (q.Alias == "") {
		return model.ErrInvalidRequest
	}
	return nil
}

func (q Query) matches(p Product, s *Share) bool {
	if q.Product != "" && q.Product != p.ID || q.ProductCode != "" && q.ProductCode != p.Code ||
		q.Category != "" && len(p.Categories) > 0 && !slices.Contains(p.Categories, q.Category) {
		return false
	}
	if s == nil {
		if q.Share != "" || q.ShareCode != "" || q.TradingCode != "" || q.Channel != "" || q.Venue != "" {
			return false
		}
		s = &Share{}
	}
	if q.Share != "" && q.Share != s.ID || q.ShareCode != "" && q.ShareCode != s.Code ||
		q.Class != "" && s.Class != "" && q.Class != s.Class {
		return false
	}
	if q.Name != "" && q.Name != p.Name && q.Name != s.Name {
		return false
	}
	if q.Alias != "" {
		target := Alias{Source: q.Source, Value: q.Alias}
		if !slices.Contains(p.Aliases, target) && !slices.Contains(s.Aliases, target) {
			return false
		}
	}
	if q.Contains != "" && !strings.Contains(p.Name, q.Contains) && !strings.Contains(p.Code, q.Contains) &&
		!strings.Contains(s.Name, q.Contains) && !strings.Contains(s.Code, q.Contains) &&
		!slices.ContainsFunc(s.Routes, func(r Route) bool { return strings.Contains(r.Code, q.Contains) }) {
		return false
	}
	if q.Channel == "" && q.Venue == "" && q.TradingCode == "" {
		return true
	}
	return slices.ContainsFunc(s.Routes, func(r Route) bool {
		return (q.Channel == "" || q.Channel == r.Channel) && (q.Venue == "" || q.Venue == r.Venue) && (q.TradingCode == "" || q.TradingCode == r.Code)
	})
}

// Lookup 返回匹配的当期份额及其产品。部分覆盖时须同时处理错误和候选。
func (d *Directory) Lookup(ctx context.Context, q Query) (model.Result[Candidate], error) {
	if err := q.validate(); err != nil {
		return model.Result[Candidate]{}, err
	}
	r, err := d.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

// Resolve 只接受完整覆盖下唯一的精确匹配。份额内部键须同时给出所属产品键。
func (d *Directory) Resolve(ctx context.Context, q Query) (Candidate, error) {
	if q.Contains != "" || q.Share != "" && q.Product == "" ||
		q.Product == "" && q.ProductCode == "" && q.ShareCode == "" && q.TradingCode == "" && q.Name == "" && q.Alias == "" {
		return Candidate{}, model.ErrInvalidRequest
	}
	r, err := d.Lookup(ctx, q)
	if len(r.Records) > 1 {
		return Candidate{}, errors.Join(model.ErrAmbiguousCode, err)
	}
	if err != nil {
		return Candidate{}, err
	}
	if len(r.Records) == 0 {
		return Candidate{}, model.ErrCodeNotFound
	}
	return r.Records[0].Value, nil
}

func (d *Directory) lookup(ctx context.Context, q Query) (model.Result[Candidate], error) {
	if err := ctx.Err(); err != nil {
		return model.Result[Candidate]{}, err
	}
	r := model.Result[Candidate]{Meta: d.meta(q.Market, model.DateRange{Start: q.Day, End: q.Day}), Completeness: model.Complete}
	b, err := d.selectSnapshot(q.Market, q.Day, q.AsOf)
	if errors.Is(err, model.ErrUnsupported) {
		return model.Result[Candidate]{}, err
	}
	if err != nil {
		kind := model.ErrData
		if errors.Is(err, model.ErrTimeUncertain) {
			kind = model.ErrNotCovered
		}
		r.Completeness = model.Failed
		r.Failures = []model.Failure{{Object: "directory", Coverage: r.Meta.Coverage, Err: model.NewError(kind, err)}}
		return r, nil
	}
	if b == nil {
		r.Completeness = model.NotCovered
		return r, nil
	}
	gaps := make(map[string]bool)
	gap := func(label string) {
		if !gaps[label] {
			gaps[label] = true
			r.Completeness = model.Partial
			r.Failures = append(r.Failures, model.Failure{Object: label, Coverage: r.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, nil)})
		}
	}
	if !b.Complete {
		gap("directory")
	}
	emit := func(p Product, s *Share) {
		if !q.matches(p, s) {
			return
		}
		c := Candidate{Market: q.Market, Product: p.clone(), Published: clonePublication(b.Published)}
		if q.Category != "" && len(p.Categories) == 0 {
			gap("product.category")
		}
		if s == nil {
			gap("share")
		} else {
			share := s.clone()
			c.Share = &share
			if s.Class == "" {
				gap("share.class")
			}
		}
		r.Records = append(r.Records, model.Record[Candidate]{Value: c})
	}
	for _, entry := range b.Entries {
		if err := ctx.Err(); err != nil {
			return model.Result[Candidate]{}, err
		}
		if !entry.Product.Dates.Contains(q.Day) {
			continue
		}
		active := false
		for i := range entry.Shares {
			share := &entry.Shares[i]
			if share.Dates.Contains(q.Day) {
				active = true
				emit(entry.Product, share)
			}
		}
		if !active {
			emit(entry.Product, nil)
		}
	}
	return r, nil
}

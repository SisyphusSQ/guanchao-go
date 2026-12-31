package hscloud

import (
	"context"
	"fmt"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// MarketPage 将获准留存的跨场所查询及其原始结果配对。
type MarketPage struct {
	Query  MarketRequest
	Result model.Result[MarketEntry]
}

// StockPage 将获准留存的单券查询及其原始结果配对。
type StockPage struct {
	Query  DirectoryRequest
	Result model.Result[Entry]
}

// DirectoryMatch 仅证明两次观测中同一证券、表名、编号、日期及分类相符。
// 保留双方原行和独立采集时间，不证明文本、版次或发布时间相同。
type DirectoryMatch struct {
	Security                        security.ID
	IdentityPublished               model.Publication
	Market                          MarketEntry
	Stock                           Entry
	MarketCollected, StockCollected model.Instant
}

func validOrigin(p model.Provenance, dates model.DateRange) bool {
	return p.Source == Source && p.Method == model.MethodOnline && p.Origin == model.OriginRaw &&
		p.Precision == model.PrecisionDate && p.Collected != nil && p.Coverage.Market == model.MarketCN &&
		p.Coverage.Dates != nil && *p.Coverage.Dates == dates
}

func checkPage[T any](out *model.Result[DirectoryMatch], side string, first, q MarketRequest, previous int, r model.Result[T]) error {
	if !q.valid() || q.Dates != first.Dates || q.Type != first.Type || q.Size != first.Size || q.Page <= previous {
		return model.ErrInvalidRequest
	}
	if r.Validate() != nil || !validOrigin(r.Meta, q.Dates) || len(r.Records) > q.Size {
		return model.ErrInvalidResult
	}
	for _, row := range r.Records {
		if row.Meta != nil && (!validOrigin(*row.Meta, q.Dates) || !row.Meta.Collected.Time().Equal(r.Meta.Collected.Time())) {
			return model.ErrInvalidResult
		}
	}
	if out.Meta.Collected == nil || out.Meta.Collected.Time().Before(r.Meta.Collected.Time()) {
		instant := *r.Meta.Collected
		out.Meta.Collected = &instant
	}
	if q.Page-previous > 1 {
		missing(out, fmt.Sprintf("%s.%d.gap", side, previous+1), model.ErrNotCovered, nil)
	}
	// 失败项沿用原页的错误语义，页码与失败项序号定位到对应的独立请求。
	for i, f := range r.Failures {
		missing(out, fmt.Sprintf("%s.%d.failure.%d", side, q.Page, i+1), f.Err.Kind, f.Err)
	}
	return nil
}

type positions struct {
	market            MarketEntry
	stock             Entry
	marketAt, stockAt model.Instant
	duplicate         bool
}

func inPage(q MarketRequest, page, row, last int, day model.Date, category string) bool {
	return page == q.Page && row > last && row <= q.Size && day.Validate() == nil && q.Dates.Contains(day) && (q.Type == "" || q.Type == category)
}

// 不限定场所的 Resolve 只覆盖构造名录时声明的范围。显式核对两地，
// 防止只登记沪市的名录替跨场所代码消歧。
func resolveIdentity(ctx context.Context, d *security.Directory, asOf time.Time, day model.Date, stock model.InstrumentID) (security.Candidate, error) {
	var match security.Candidate
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		r, err := d.Lookup(ctx, security.Query{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Day: day, AsOf: asOf, Provider: Source, Code: stock.Code})
		if err != nil {
			return security.Candidate{}, err
		}
		for _, row := range r.Records {
			if match.ID != "" {
				return security.Candidate{}, model.ErrAmbiguousCode
			}
			match = row.Value
		}
	}
	if match.Instrument != stock {
		return security.Candidate{}, model.ErrCodeNotFound
	}
	return match, nil
}

// CompareDirectories 核对同一公告日区间、同一分类下，一只股票的若干页与沪深目录的若干页。
// 两侧分别按页码递增传入，侧内每页容量固定。仅比较这次单券请求使用的精确来源原码。
// d 应含两地当期完整名录及 hscloud 代码映射。asOf 只约束身份版本，不代表当时已取得公告。
// 无完整快照和终页依据，即使全部观测相符也返回 ErrPartial。缺号不证明没有公告或已撤回。
func CompareDirectories(ctx context.Context, d *security.Directory, asOf time.Time, market []MarketPage, stock []StockPage) (model.Result[DirectoryMatch], error) {
	var out model.Result[DirectoryMatch]
	if err := ctx.Err(); err != nil {
		return out, model.NewError(model.ErrCanceled, err)
	}
	if d == nil || asOf.IsZero() || len(market) == 0 || len(stock) == 0 {
		return out, model.ErrInvalidRequest
	}
	m, s := market[0].Query, stock[0].Query
	if !ashare.InSHSZRange(s.Stock) || m.Dates != s.Dates || m.Type != s.Type {
		return out, model.ErrInvalidRequest
	}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodCompute, Origin: model.OriginDerived, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &m.Dates}}
	index := map[Reference]*positions{}
	var order []*positions
	lookup := func(k Reference) *positions {
		if pos := index[k]; pos != nil {
			return pos
		}
		pos := new(positions)
		index[k] = pos
		order = append(order, pos)
		return pos
	}
	prev := 0
	for _, batch := range market {
		q, r := batch.Query, batch.Result
		if err := checkPage(&out, "market", m, q, prev, r); err != nil {
			return model.Result[DirectoryMatch]{}, err
		}
		prev = q.Page
		last := 0
		for _, record := range r.Records {
			v := record.Value
			if !inPage(q, v.Page, v.Row, last, v.Day, v.Type) || v.Code == "" {
				return model.Result[DirectoryMatch]{}, model.ErrInvalidResult
			}
			last = v.Row
			if v.Code != s.Stock.Code {
				continue
			}
			if !validDocument(v.Table, v.URLID) {
				missing(&out, fmt.Sprintf("market.%d.row.%d", v.Page, v.Row), model.ErrData, nil)
				continue
			}
			pos := lookup(Reference{s.Stock, v.Table, v.URLID})
			pos.duplicate = pos.duplicate || pos.market.Row != 0
			pos.market, pos.marketAt = v, *r.Meta.Collected
		}
	}
	prev = 0
	for _, batch := range stock {
		q, r := batch.Query, batch.Result
		if q.Stock != s.Stock {
			return model.Result[DirectoryMatch]{}, model.ErrInvalidRequest
		}
		if err := checkPage(&out, "stock", s.window(), q.window(), prev, r); err != nil {
			return model.Result[DirectoryMatch]{}, err
		}
		prev = q.Page
		last := 0
		for _, record := range r.Records {
			v := record.Value
			if !inPage(q.window(), v.Page, v.Row, last, v.Day, v.Type) || v.Stock != q.Stock {
				return model.Result[DirectoryMatch]{}, model.ErrInvalidResult
			}
			last = v.Row
			if !v.Reference.valid() {
				missing(&out, fmt.Sprintf("stock.%d.row.%d", v.Page, v.Row), model.ErrData, nil)
				continue
			}
			pos := lookup(v.Reference)
			pos.duplicate = pos.duplicate || pos.stock.Row != 0
			pos.stock, pos.stockAt = v, *r.Meta.Collected
		}
	}

	identities := make(map[model.Date]security.Candidate)
	for _, p := range order {
		if err := ctx.Err(); err != nil {
			return model.Result[DirectoryMatch]{}, model.NewError(model.ErrCanceled, err)
		}
		a, b := p.market, p.stock
		key := fmt.Sprintf("market.%d.row.%d", a.Page, a.Row)
		if a.Row == 0 {
			key = fmt.Sprintf("stock.%d.row.%d", b.Page, b.Row)
		}
		switch {
		case p.duplicate:
			missing(&out, key+".duplicate", model.ErrData, gc.ErrKeyConflict)
		case a.Row == 0 || b.Row == 0:
			missing(&out, key+".unpaired", model.ErrNotCovered, nil)
		case a.Day != b.Day || a.Type != b.Type || !category(a.Type):
			missing(&out, key+".fields", model.ErrData, nil)
		default:
			candidate, ok := identities[a.Day]
			if !ok {
				var err error
				candidate, err = resolveIdentity(ctx, d, asOf, a.Day, s.Stock)
				if err != nil {
					if ctx.Err() != nil {
						return model.Result[DirectoryMatch]{}, model.NewError(model.ErrCanceled, ctx.Err())
					}
					missing(&out, key+".identity", model.ErrNotCovered, err)
					continue
				}
				identities[a.Day] = candidate
			}
			match := DirectoryMatch{Security: candidate.ID, IdentityPublished: candidate.Published, Market: a, Stock: b, MarketCollected: p.marketAt, StockCollected: p.stockAt}
			out.Records = append(out.Records, model.Record[DirectoryMatch]{Value: match})
		}
	}
	missing(&out, "window.coverage", model.ErrNotCovered, nil)
	return out, out.Err()
}

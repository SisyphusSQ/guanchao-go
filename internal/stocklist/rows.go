// Package stocklist 仅在同一来源的一个目录响应内核对证券身份和条数。
package stocklist

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
)

// ID 校验原码、交易所和本地代码彼此一致，拒绝缺失场所和非六位代码。
func ID(symbol, exchange, code string) (model.InstrumentID, error) {
	var venue model.Venue
	switch exchange {
	case "SH":
		venue = model.VenueXSHG
	case "SZ":
		venue = model.VenueXSHE
	case "BJ":
		venue = model.VenueBJSE
	default:
		return model.InstrumentID{}, model.ErrInvalidInstrumentID
	}
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" || symbol != code+"."+exchange {
		return model.InstrumentID{}, model.ErrInvalidInstrumentID
	}
	return model.InstrumentID{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Code: code}, nil
}

// Rows 以完整证券身份去重，不在不同场所、不同来源或前后两次查询之间补值。
type Rows struct {
	result model.Result[security.StockProfile]
	seen   map[model.InstrumentID]int
}

// New 在取得本页响应后记录采集时间，来源观察时间仍由各记录给出。
func New(source string, precision model.TimePrecision) (*Rows, error) {
	at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	r := &Rows{seen: make(map[model.InstrumentID]int)}
	r.result.Meta = model.Provenance{
		Source: source, Method: model.MethodOnline, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: model.MarketCN}, Precision: precision, Collected: &at,
	}
	return r, nil
}

// Add 保留成功的记录。来源同一代码出现多次时，不能静默取第一条或最后一条。
func (r *Rows) Add(p security.StockProfile, problem error) {
	var id *model.InstrumentID
	if p.ID.Code != "" {
		key := p.ID
		id = &key
		if pos, ok := r.seen[key]; ok {
			if pos < 0 {
				return
			}
			r.result.Records[pos].Value = security.StockProfile{}
			problem = guanchao.ErrKeyConflict
		}
		r.seen[key] = -1
	}
	if id == nil || problem != nil || strings.TrimSpace(p.Name) == "" {
		kind := model.ErrData
		if errors.Is(problem, model.ErrProtocol) {
			kind = model.ErrProtocol
		}
		r.fail("profile", id, kind, problem)
		return
	}
	r.seen[*id] = len(r.result.Records)
	r.result.Records = append(r.result.Records, model.Record[security.StockProfile]{Value: p})
}

func (r *Rows) fail(field string, id *model.InstrumentID, kind model.ErrorKind, err error) {
	r.result.Failures = append(r.result.Failures, model.Failure{
		Coverage: r.result.Meta.Coverage, Instrument: id, Object: field, Err: model.NewError(kind, err),
	})
}

// Check 先核对场所的原始行数。字段错误另报，不能把已收到的坏行当成传输截断。
func (r *Rows) Check(venue model.Venue, n int, declared *int, expected int) {
	switch {
	case n == 0 || declared != nil && n < *declared || n < expected:
		r.fail(string(venue), nil, model.ErrNotCovered, guanchao.ErrTruncated)
	case declared != nil && n > *declared:
		r.fail(string(venue), nil, model.ErrProtocol, nil)
	case expected > 0 && n > expected:
		r.fail(string(venue), nil, model.ErrData, nil)
	}
}

// CheckFile 用于整份文件没有声明总数的来源。按证券身份核对各场所，重复另报。
func (r *Rows) CheckFile(expected map[model.Venue]int) {
	counts := make(map[model.Venue]int)
	for id := range r.seen {
		counts[id.Venue]++
	}
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		r.Check(v, counts[v], nil, expected[v])
	}
	if len(expected) == 0 {
		r.fail("count", nil, model.ErrNotCovered, security.ErrUnverifiedStockCount)
	}
}

// Result 排除身份冲突的行，保留其余记录和失败范围。
func (r *Rows) Result() model.Result[security.StockProfile] {
	out := r.result
	out.Records = slices.DeleteFunc(out.Records, func(row model.Record[security.StockProfile]) bool { return row.Value.ID.Code == "" })
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	default:
		out.Completeness = model.Partial
	}
	return out
}

// Failed 用于本页在获得有效记录前已失败的情况。公共分类保留上游的安全原因。
func Failed(source, object string, err error) (guanchao.Page[security.StockProfile], error) {
	var page guanchao.Page[security.StockProfile]
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return page, err
	}
	var kind model.ErrorKind
	var detail *model.QueryError
	if errors.As(err, &detail) {
		kind = detail.Kind
	} else if !errors.As(err, &kind) {
		kind = model.ErrProtocol
	}
	page.Result.Meta = model.Provenance{
		Source: source, Method: model.MethodOnline, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: model.MarketCN}, Precision: model.PrecisionUnknown,
	}
	page.Result.Completeness = model.Failed
	page.Result.Failures = []model.Failure{{Coverage: page.Result.Meta.Coverage, Object: object, Err: model.NewError(kind, err)}}
	return page, nil
}

package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
)

const (
	// SectorQuote 是匿名板块延迟快照，只有日期精度。
	SectorQuote Product = "sector_quote"
	// SectorDaily 是匿名板块历史日线，限上海当日前的已核实日期。
	SectorDaily Product = "sector_daily"
	sectorZone          = "Asia/Shanghai"
)

// ErrSectorBasis 表示来源没有充分说明分类版本、涨跌基准与成交统计范围。
var ErrSectorBasis = errors.New("ashareapi: sector classification, change basis and turnover scope unconfirmed")

var sectorCode = regexp.MustCompile(`^pt[0-9]{8}$`)

// SectorDays 指定单一来源代码和严格升序的应有交易日。首尾含休市日最多跨 30 个公历日。
// 仅在已核实该标识历史有效期及所属分类体系后使用。
type SectorDays struct {
	Code string
	Days []model.Date
}

// SectorPrice 记录请求代码下的原报，Echoed 表示行内是否回显。
// Last 是快照现值或日线收盘点位。成交量、额沿用接口的手、元标签，换手率为百分数。
// 未证每手数量、覆盖范围及分类版本，不由昨收或成分股填补。
// 快照只标服务刷新周期，ServiceAge 不能作为行情时刻或延迟。
type SectorPrice struct {
	Product                                 Product
	Code, Zone, Upstream                    string
	Echoed                                  bool
	Date                                    model.Date
	Open, High, Low, Last                   *model.Decimal
	VolumeLots, AmountYuan, TurnoverPercent *model.Decimal
	Received                                model.Instant
	RefreshInterval                         time.Duration
	ServiceStale, Degraded                  bool
	ServiceAge, RetryAfter                  *time.Duration `json:",omitempty"`
	Reason                                  string         `json:",omitempty"`
}

func sectorScope(code, grain string) (guanchao.Scope, error) {
	if !sectorCode.MatchString(code) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: model.MarketCN, Granularity: grain}, nil
}

func (q SectorDays) describe() (guanchao.Scope, error) {
	sc, err := sectorScope(q.Code, "day")
	if err != nil || len(q.Days) == 0 || len(q.Days) > pageLimit {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for i, d := range q.Days {
		if d.Validate() != nil || i > 0 && d <= q.Days[i-1] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	dates := &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}
	today, err := model.DateAt(time.Now(), sectorZone)
	if err != nil || dates.End >= today {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if maxDay, e := dates.Start.AddDays(pageLimit - 1); e == nil && dates.End > maxDay {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	sc.Dates = dates
	return sc, nil
}

var sectorQuoteEndpoint = guanchao.NewEndpoint[string, SectorPrice]("sector.reported_quote", func(code string) (guanchao.Scope, error) { return sectorScope(code, "snapshot") })
var sectorDailyEndpoint = guanchao.NewEndpoint[SectorDays, SectorPrice]("sector.reported_daily", SectorDays.describe)

// SectorQuoteEndpoint 仅取来源数组首条，首条异常时不以较早记录替代。
func SectorQuoteEndpoint() *guanchao.Endpoint[string, SectorPrice] {
	ep := *sectorQuoteEndpoint
	return &ep
}

// SectorDailyEndpoint 按指定交易日取日线，不从快照或相邻日补齐。
func SectorDailyEndpoint() *guanchao.Endpoint[SectorDays, SectorPrice] {
	ep := *sectorDailyEndpoint
	return &ep
}

func (p *provider) registerSector(c *guanchao.Client, product Product) error {
	if product == SectorQuote {
		scopes := []guanchao.Scope{{Market: model.MarketCN, Granularity: "snapshot"}}
		return guanchao.RegisterFor(c, SectorQuoteEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, p.sectorQuote), guanchao.Local|guanchao.Server|guanchao.Scheduled)
	}
	scopes := []guanchao.Scope{{Market: model.MarketCN, Granularity: "day"}}
	return guanchao.RegisterFor(c, SectorDailyEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, p.sector), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p *provider) sectorQuote(ctx context.Context, code, cursor string) (guanchao.Page[SectorPrice], error) {
	return p.sector(ctx, SectorDays{Code: code}, cursor)
}

func (p *provider) sector(ctx context.Context, q SectorDays, cursor string) (guanchao.Page[SectorPrice], error) {
	var page guanchao.Page[SectorPrice]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	path := "quote"
	args := url.Values{"code": {q.Code}}
	base := SectorPrice{Product: SectorQuote, Code: q.Code, Zone: sectorZone, RefreshInterval: 5 * time.Minute}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Origin: model.OriginRaw, Method: model.MethodOnline, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN}}
	if len(q.Days) > 0 {
		path = "kline"
		base.Product, base.RefreshInterval = SectorDaily, 0
		span := model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}
		out.Meta.Coverage.Dates = &span
		args.Set("period", "day")
		args.Set("start", string(span.Start))
		args.Set("end", string(span.End))
		count := 1
		for day := span.Start; day < span.End; count++ {
			day, _ = day.AddDays(1)
		}
		args.Set("count", strconv.Itoa(count))
	}
	raw, err := p.read(ctx, path, args)
	if errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrRateLimited) {
		out.Completeness = model.NotCovered
		return page, nil
	}
	if err != nil {
		return page, err
	}
	if !label.MatchString(raw.Source) {
		return page, raw.rejected(model.ErrProtocol)
	}
	base.Received, base.Upstream, base.ServiceStale, base.Degraded = raw.Received, raw.Source, raw.Stale, raw.Degraded
	base.Reason = safeReason(raw.Reason)
	if base.ServiceAge, err = seconds(raw.Age); err != nil {
		return page, raw.rejected(err)
	}
	base.RetryAfter, _ = seconds(raw.Retry)
	out.Meta.Collected = &raw.Received
	out.Failures = raw.priceFailures(q.Code, out.Meta.Coverage)
	if len(out.Failures) == 0 && base.RetryAfter != nil && *base.RetryAfter > 0 {
		sectorGap(out, "availability", model.ErrRateLimited, nil)
	}
	if base.ServiceStale || base.Degraded {
		sectorGap(out, "cache", model.ErrNotCovered, nil)
	}
	if base.Product == SectorQuote {
		sectorGap(out, "quote_time", model.ErrNotCovered, model.ErrTimeUncertain)
	}
	sectorGap(out, "basis", model.ErrNotCovered, ErrSectorBasis)
	if err := sectorPrices(q, raw.Data, base, out); err != nil {
		return guanchao.Page[SectorPrice]{}, raw.rejected(err)
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	switch string(raw.RangeCapped) {
	case "", "false", "null":
	default:
		page.Info.Truncated = true
		if out.Completeness == model.Failed {
			sectorGap(out, "window", model.ErrNotCovered, guanchao.ErrTruncated)
		}
	}
	return page, nil
}

func sectorGap[T any](out *model.Result[T], field string, kind model.ErrorKind, cause error) {
	out.Failures = append(out.Failures, model.Failure{Object: field, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
}

type sectorRow struct {
	priceDay
	Amount, Turnover json.RawMessage
}

func sectorPrices(q SectorDays, rows []json.RawMessage, base SectorPrice, out *model.Result[SectorPrice]) error {
	byDate := map[model.Date]sectorRow{}
	dates := q.Days
	received, _ := model.DateAt(base.Received.Time(), sectorZone)
	for i, b := range rows {
		var row sectorRow
		if json.Unmarshal(b, &row) != nil || row.Date == "" || row.Date > received || row.Code != "" && row.Code != q.Code || row.Symbol != "" && row.Symbol != q.Code {
			if base.Product == SectorQuote && i == 0 {
				return model.ErrProtocol
			}
			sectorGap(out, "row."+strconv.Itoa(i+1), model.ErrProtocol, nil)
			continue
		}
		if base.Product == SectorQuote {
			if i == 0 {
				dates = []model.Date{row.Date}
			} else if row.Date > dates[0] {
				return model.ErrProtocol
			}
		} else if !out.Meta.Coverage.Dates.Contains(row.Date) {
			sectorGap(out, "row."+strconv.Itoa(i+1), model.ErrProtocol, nil)
			continue
		}
		_, row.duplicate = byDate[row.Date]
		byDate[row.Date] = row
	}
	for _, d := range dates {
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
		fail := func(field string, e *model.QueryError) {
			out.Failures = append(out.Failures, model.Failure{Object: field, Coverage: meta.Coverage, Err: e})
		}
		r, ok := byDate[d]
		if !ok {
			fail("day", model.NewError(model.ErrNotCovered, nil))
			continue
		}
		if r.duplicate {
			fail("day", model.NewError(model.ErrData, guanchao.ErrKeyConflict))
			continue
		}
		v := base
		v.Date, v.Echoed = d, r.echoed()
		for _, f := range []struct {
			name  string
			raw   json.RawMessage
			dst   **model.Decimal
			point bool
		}{
			{"open", r.Open, &v.Open, true}, {"high", r.High, &v.High, true}, {"low", r.Low, &v.Low, true}, {"last", r.Last, &v.Last, true},
			{"volume", r.Volume, &v.VolumeLots, false}, {"amount", r.Amount, &v.AmountYuan, false}, {"turnover", r.Turnover, &v.TurnoverPercent, false},
		} {
			n, e := rawNumber(f.raw)
			if e != nil {
				fail(f.name, e)
				continue
			}
			if n.Sign() < 0 || f.point && n.Sign() == 0 {
				fail(f.name, model.NewError(model.ErrData, model.ErrInvalidValue))
				continue
			}
			*f.dst = n
		}
		for _, p := range []*model.Decimal{v.Open, v.High, v.Low, v.Last} {
			if p != nil && (v.Low != nil && p.Cmp(*v.Low) < 0 || v.High != nil && p.Cmp(*v.High) > 0) {
				v.Open, v.High, v.Low, v.Last = nil, nil, nil, nil
				fail("points", model.NewError(model.ErrData, model.ErrInvalidValue))
				break
			}
		}
		if v.Open != nil || v.High != nil || v.Low != nil || v.Last != nil || v.VolumeLots != nil || v.AmountYuan != nil || v.TurnoverPercent != nil {
			out.Records = append(out.Records, model.Record[SectorPrice]{Value: v, Meta: &meta})
		}
	}
	return nil
}

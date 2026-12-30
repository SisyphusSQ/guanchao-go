package security

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// QuoteStatus 是调用方另行核实的行情来源上报情况。零值代表未核实。
type QuoteStatus string

const (
	QuoteReported QuoteStatus = "reported"
	QuoteMissing  QuoteStatus = "missing"
)

// HaltQuery 逐日查询闭区间内的交易状态。At 非零时只允许指定单个交易日。
// 沪深北股票的 At 按上海时区换算后须落在该日。跨夜品种仍按所属交易日的场次判断。
// Reports 可选，仅填写在 AsOf 已知的上报情况，无论有无行情都不改变交易状态。
type HaltQuery struct {
	Scope   Scope
	ID      ID
	Dates   model.DateRange
	AsOf    time.Time
	At      time.Time
	Reports map[model.Date]QuoteStatus
}

// HaltDay 给出判定顺序中的已知部分。Status 为 TradingUnknown 时结合 Failures 定位缺口。
type HaltDay struct {
	Scope   Scope
	ID      ID
	Day     model.Date
	At      *time.Time `json:",omitempty"`
	Market  calendar.Status
	Listing Listing
	Status  TradingStatus
	Quote   QuoteStatus
	Events  []Period[Halt]
}

func (q HaltQuery) describe() (guanchao.Scope, error) {
	s := q.Scope
	if q.AsOf.IsZero() || strings.TrimSpace(string(q.ID)) == "" || model.ValidateMarketVenue(s.Market, s.Venue) != nil ||
		s.Asset.Validate() != nil || q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	grain := "day"
	if !q.At.IsZero() {
		if q.Dates.Start != q.Dates.End || s.Asset == model.AssetStock && !stockPointDay(s.Market, s.Venue, q.Dates.Start, q.At) {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		grain = "instant"
	}
	for d, report := range q.Reports {
		if d.Validate() != nil || !q.Dates.Contains(d) || report != QuoteReported && report != QuoteMissing {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return guanchao.Scope{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Granularity: grain, Dates: &q.Dates}, nil
}

// 沪深北股票不跨自然日。场所为空表示查询该市场的股票池。
func stockPointDay(market model.Market, venue model.Venue, day model.Date, at time.Time) bool {
	if market == model.MarketCN {
		switch venue {
		case "", model.VenueXSHG, model.VenueXSHE, model.VenueBJSE:
			local, err := model.DateAt(at, "Asia/Shanghai")
			return err == nil && local == day
		}
	}
	return true
}

func (h *Halts) meta(dates model.DateRange) model.Provenance {
	return model.Provenance{Source: h.source, Method: model.MethodCustom, Origin: model.OriginDerived, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: h.cal.Info().Market, Dates: &dates}}
}

// Lookup 按场所日历、上市阶段、个股事件的顺序查询。未知日与已经查明的状态均保留。
func (h *Halts) Lookup(ctx context.Context, q HaltQuery) (model.Result[HaltDay], error) {
	if _, err := q.describe(); err != nil {
		return model.Result[HaltDay]{}, err
	}
	r, err := h.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

func (h *Halts) lookup(ctx context.Context, q HaltQuery) (model.Result[HaltDay], error) {
	if _, ok := h.data[q.Scope]; !ok {
		return model.Result[HaltDay]{}, model.ErrUnsupported
	}
	r := model.Result[HaltDay]{Meta: h.meta(q.Dates), Completeness: model.Complete}
	span := h.cal.Info().Dates
	if !span.Contains(q.Dates.Start) || !span.Contains(q.Dates.End) {
		r.Completeness = model.NotCovered
		return r, nil
	}
	for d := q.Dates.Start; ; {
		if err := ctx.Err(); err != nil {
			return model.Result[HaltDay]{}, err
		}
		row := HaltDay{Scope: q.Scope, ID: q.ID, Day: d, Status: TradingUnknown, Quote: q.Reports[d]}
		if !q.At.IsZero() {
			at := q.At
			row.At = &at
		}
		if part, err := h.evaluate(&row, q); err != nil {
			kind := model.ErrData
			if errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) {
				kind = model.ErrNotCovered
			}
			r.Completeness = model.Partial
			r.Failures = append(r.Failures, model.Failure{Object: part, Err: model.NewError(kind, err),
				Coverage: model.Coverage{Market: q.Scope.Market, Dates: &model.DateRange{Start: d, End: d}}})
		}
		r.Records = append(r.Records, model.Record[HaltDay]{Value: row})
		if d == q.Dates.End {
			break
		}
		d, _ = d.AddDays(1) // 日期严格小于已验证的区间右端。
	}
	return r, nil
}

func (h *Halts) evaluate(row *HaltDay, q HaltQuery) (string, error) {
	day, err := h.cal.Lookup(row.Day, q.AsOf)
	if err != nil {
		return "calendar", err
	}
	row.Market = day.Status
	if day.Status != calendar.Open {
		row.Status = MarketClosed
		return "", nil
	}
	if !q.At.IsZero() {
		_, open, err := day.SessionAt(q.At)
		if err != nil {
			return "session", err
		}
		if !open {
			row.Status = OutsideSession
			return "", nil
		}
	}
	rows := h.history.data[q.Scope][q.ID]
	if rows == nil {
		return "listing", model.ErrNotCovered
	}
	phase, err := rows.listings.at(row.Day, q.AsOf)
	if err != nil {
		return "listing", err
	}
	row.Listing = phase.Value
	if phase.Value != Listed && phase.Value != DelistingPeriod {
		row.Status = ListingInactive
		return "", nil
	}
	row.Events, err = eventsFor(h.data[q.Scope][q.ID], row.Day, q.AsOf, h.cal.Info().Zone)
	if err != nil {
		return "halt", err
	}
	row.Status, err = haltStatus(row.Events, day, q.At)
	return "halt", err
}

var haltEndpoint = guanchao.NewEndpoint[HaltQuery, HaltDay]("security.halt", HaltQuery.describe)

// HaltEndpoint 返回停复牌端点，支持逐日区间与单一交易日内的时刻查询。
func HaltEndpoint() *guanchao.Endpoint[HaltQuery, HaltDay] {
	ep := *haltEndpoint
	return &ep
}

// Register 将停复牌查询注册为本机使用。
func (h *Halts) Register(c *guanchao.Client) error {
	return h.RegisterFor(c, guanchao.Local)
}

// RegisterFor 注册停复牌查询。调用方须确认日历、上市与停复牌资料均允许在指定环境使用。
func (h *Halts) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	var scopes []guanchao.Scope
	dates := h.cal.Info().Dates
	for s := range h.data {
		for _, grain := range []string{"day", "instant"} {
			scopes = append(scopes, guanchao.Scope{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Granularity: grain, Dates: &dates})
		}
	}
	return guanchao.RegisterFor(c, haltEndpoint, h.source, model.MethodCustom, scopes, haltProvider{h}, env)
}

type haltProvider struct{ h *Halts }

func (p haltProvider) FetchPage(ctx context.Context, q HaltQuery, cursor string) (guanchao.Page[HaltDay], error) {
	if cursor != "" {
		return guanchao.Page[HaltDay]{}, model.ErrInvalidRequest
	}
	result, err := p.h.lookup(ctx, q)
	return guanchao.Page[HaltDay]{Result: result}, err
}

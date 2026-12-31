package security

import (
	"context"
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type historyPart uint8

const (
	listingPart historyPart = 1 << iota
	riskPart
)

func (q HistoryQuery) describe() (guanchao.Scope, error) {
	s := q.Scope
	if q.Day.Validate() != nil || q.AsOf.IsZero() || strings.TrimSpace(string(q.ID)) == "" ||
		model.ValidateMarketVenue(s.Market, s.Venue) != nil || s.Asset.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{
		Market: s.Market, Venue: s.Venue, Asset: s.Asset, Granularity: "day",
		Dates: &model.DateRange{Start: q.Day, End: q.Day},
	}, nil
}

func (h *History) meta(coverage model.Coverage) model.Provenance {
	return model.Provenance{
		Source: h.source, Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Coverage: coverage,
	}
}

// Lookup 同时读取上市阶段、简称、全称和风险警示。已知字段保留在同一条 State 中。
// 日期是场所当地业务日；是否开市需用相同场所和截止时刻的日历另行判断。
func (h *History) Lookup(ctx context.Context, q HistoryQuery) (model.Result[State], error) {
	if _, err := q.describe(); err != nil {
		return model.Result[State]{}, err
	}
	result, err := h.lookup(ctx, q, listingPart|riskPart)
	if err != nil {
		return result, err
	}
	return result, result.Err()
}

func (h *History) lookup(ctx context.Context, q HistoryQuery, part historyPart) (model.Result[State], error) {
	if err := ctx.Err(); err != nil {
		return model.Result[State]{}, err
	}
	byID, ok := h.data[q.Scope]
	if !ok {
		return model.Result[State]{}, model.ErrUnsupported
	}
	coverage := model.Coverage{Market: q.Scope.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	result := model.Result[State]{Meta: h.meta(coverage), Completeness: model.NotCovered}
	rows := byID[q.ID]
	if rows == nil {
		return result, nil
	}

	state := State{Scope: q.Scope, ID: q.ID, Day: q.Day}
	known, onlyMissing := false, true
	record := func(field string, err error) {
		if err == nil {
			known = true
			return
		}
		onlyMissing = onlyMissing && err == model.ErrNotCovered
		kind := model.ErrData
		if errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) {
			kind = model.ErrNotCovered
		}
		result.Failures = append(result.Failures, model.Failure{
			Object: field, Coverage: coverage, Err: model.NewError(kind, err),
		})
	}
	var err error
	if part&listingPart != 0 {
		state.Listing, err = rows.listings.at(q.Day, q.AsOf)
		record("listing", err)
		state.ShortName, err = rows.shortNames.at(q.Day, q.AsOf)
		record("short_name", err)
		state.FullName, err = rows.fullNames.at(q.Day, q.AsOf)
		record("full_name", err)
	}
	if part&riskPart != 0 {
		state.Risk, err = rows.risks.at(q.Day, q.AsOf)
		record("risk", err)
	}
	switch {
	case known:
		result.Records = []model.Record[State]{{Value: state}}
		result.Completeness = model.Complete
		if len(result.Failures) != 0 {
			result.Completeness = model.Partial
		}
	case onlyMissing:
		result.Failures = nil
	default:
		result.Completeness = model.Failed
	}
	return result, nil
}

var (
	listingEndpoint = guanchao.NewEndpoint[HistoryQuery, State]("security.listing", HistoryQuery.describe)
	riskEndpoint    = guanchao.NewEndpoint[HistoryQuery, State]("security.risk", HistoryQuery.describe)
)

// ListingEndpoint 只查询上市阶段、简称和全称。缺失风险资料不影响该端点。
func ListingEndpoint() *guanchao.Endpoint[HistoryQuery, State] {
	ep := *listingEndpoint
	return &ep
}

// RiskEndpoint 只查询风险警示。缺失名称和上市阶段不影响该端点。
func RiskEndpoint() *guanchao.Endpoint[HistoryQuery, State] {
	ep := *riskEndpoint
	return &ep
}

// RegisterListing 将上市阶段或名称资料注册为本机使用。
func (h *History) RegisterListing(c *guanchao.Client) error {
	return h.RegisterListingFor(c, guanchao.Local)
}

// RegisterListingFor 在已获许可的环境中注册上市阶段或名称资料，不含风险警示。
func (h *History) RegisterListingFor(c *guanchao.Client, env guanchao.Environment) error {
	return h.register(c, listingEndpoint, listingPart, env)
}

// RegisterRisk 将风险警示资料注册为本机使用。
func (h *History) RegisterRisk(c *guanchao.Client) error {
	return h.RegisterRiskFor(c, guanchao.Local)
}

// RegisterRiskFor 在已获许可的环境中注册风险警示资料，不含上市阶段或名称。
func (h *History) RegisterRiskFor(c *guanchao.Client, env guanchao.Environment) error {
	return h.register(c, riskEndpoint, riskPart, env)
}

func (h *History) register(c *guanchao.Client, ep *guanchao.Endpoint[HistoryQuery, State], part historyPart, env guanchao.Environment) error {
	var scopes []guanchao.Scope
	for s, byID := range h.data {
		for _, rows := range byID {
			if part == riskPart && len(rows.risks) != 0 ||
				part == listingPart && len(rows.listings)+len(rows.shortNames)+len(rows.fullNames) != 0 {
				scopes = append(scopes, guanchao.Scope{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Granularity: "day"})
				break
			}
		}
	}
	if len(scopes) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.RegisterFor(c, ep, h.source, model.MethodCustom, scopes, historyProvider{h, part}, env)
}

type historyProvider struct {
	h    *History
	part historyPart
}

func (p historyProvider) FetchPage(ctx context.Context, q HistoryQuery, cursor string) (guanchao.Page[State], error) {
	if cursor != "" {
		return guanchao.Page[State]{}, model.ErrInvalidRequest
	}
	result, err := p.h.lookup(ctx, q, p.part)
	return guanchao.Page[State]{Result: result}, err
}

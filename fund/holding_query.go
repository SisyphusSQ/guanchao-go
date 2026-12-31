package fund

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportLevel 指定查询产品整体组合或单独披露的份额组合，两者不互相替代。
type ReportLevel string

const (
	ProductLevel ReportLevel = "product"
	ShareLevel   ReportLevel = "share"
)

// HoldingQuery 请求同一产品、期间和报告种类。产品层可用 Shares 核对适用份额。
// 份额层必须指定至少一个份额，重复的份额只查询一次。
type HoldingQuery struct {
	Market  model.Market
	Product ProductID
	Shares  []ShareID
	Level   ReportLevel
	Period  model.DateRange
	Kind    ReportKind
	AsOf    time.Time
}

func (q HoldingQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || !q.Kind.valid() || q.Level != ProductLevel && q.Level != ShareLevel ||
		q.Level == ShareLevel && len(q.Shares) == 0 || strings.TrimSpace(string(q.Product)) == "" ||
		(model.Coverage{Market: q.Market, Dates: &q.Period}).Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for _, s := range q.Shares {
		if strings.TrimSpace(string(s)) == "" {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return guanchao.Scope{Market: q.Market, Asset: model.AssetFund, Granularity: string(q.Kind), Dates: &q.Period}, nil
}

func selectReport(versions []HoldingReport, asOf time.Time) (*HoldingReport, error) {
	var visible []HoldingReport
	var times []model.VersionTimes
	seen := make(map[string]bool)
	for _, r := range versions {
		t := model.VersionTimes{Effective: r.Effective, Published: r.Published, Revised: r.Revised}
		ok, err := t.VisibleAt(asOf)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if seen[r.Version] || len(visible) > 0 && !visible[0].Published.SameEvidence(r.Published) {
			return nil, model.ErrVersionConflict
		}
		seen[r.Version] = true
		visible = append(visible, r)
		times = append(times, t)
	}
	if len(visible) == 0 {
		return nil, model.ErrNotCovered
	}
	best, err := model.LatestPublished(times)
	if err != nil {
		return nil, err
	}
	selected := visible[best].clone()
	return &selected, nil
}

// Lookup 返回各自可见的报告版本。前十大、其他节选、缺行或缺映射时保留结果和定位错误。
func (h *Holdings) Lookup(ctx context.Context, q HoldingQuery) (model.Result[HoldingReport], error) {
	if _, err := q.describe(); err != nil {
		return model.Result[HoldingReport]{}, err
	}
	r, err := h.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

func (h *Holdings) lookup(ctx context.Context, q HoldingQuery) (model.Result[HoldingReport], error) {
	r := model.Result[HoldingReport]{Meta: h.meta(q.Market, q.Period), Completeness: model.Complete}
	onlyMissing := true
	gap := func(obj string, err error) {
		kind := model.ErrData
		if errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) {
			kind = model.ErrNotCovered
		}
		if !errors.Is(err, model.ErrNotCovered) {
			onlyMissing = false
		}
		r.Failures = append(r.Failures, model.Failure{Object: obj, Coverage: r.Meta.Coverage, Err: model.NewError(kind, err)})
	}
	targets := q.Shares
	if q.Level == ProductLevel {
		targets = []ShareID{""}
	}
	seen := make(map[ShareID]bool)
	for i, share := range targets {
		if err := ctx.Err(); err != nil {
			return model.Result[HoldingReport]{}, err
		}
		if seen[share] {
			continue
		}
		seen[share] = true
		key := holdingKey{q.Market, q.Product, share, q.Period, q.Kind}
		report, err := selectReport(h.data[key], q.AsOf)
		if err != nil {
			gap(fmt.Sprintf("request.%d.report", i+1), err)
			continue
		}
		if q.Level == ProductLevel && len(q.Shares) > 0 {
			matched := false
			for j, id := range q.Shares {
				if slices.Contains(report.Covers, id) {
					matched = true
				} else {
					gap(fmt.Sprintf("request.%d.share", j+1), model.ErrNotCovered)
				}
			}
			if !matched {
				continue
			}
		}
		r.Records = append(r.Records, model.Record[HoldingReport]{Value: *report})
		prefix := fmt.Sprintf("report.%d.", len(r.Records))
		if report.Scope != FullPortfolio {
			gap(prefix+"scope."+string(report.Scope), model.ErrNotCovered)
		}
		if !report.RowsComplete {
			gap(prefix+"rows", model.ErrNotCovered)
		}
		for j, row := range report.Positions {
			path := fmt.Sprintf("%srow.%d.", prefix, j+1)
			if strings.TrimSpace(row.Raw.Code) == "" {
				gap(path+"code", model.ErrNotCovered)
			} else if strings.TrimSpace(row.Raw.Market) == "" {
				gap(path+"market", model.ErrNotCovered)
			} else if row.Instrument == nil {
				gap(path+"mapping", model.ErrNotCovered)
			}
			if row.Quantity.Number == nil {
				gap(path+"quantity", model.ErrNotCovered)
			}
			if row.MarketValue.Number == nil {
				gap(path+"value", model.ErrNotCovered)
			}
			if row.Weight.Number == nil {
				gap(path+"weight", model.ErrNotCovered)
			}
		}
	}
	if len(r.Failures) > 0 {
		switch {
		case len(r.Records) > 0:
			r.Completeness = model.Partial
		case onlyMissing:
			r.Completeness = model.NotCovered
			r.Failures = nil
		default:
			r.Completeness = model.Failed
		}
	}
	return r, nil
}

var holdingsEndpoint = guanchao.NewEndpoint[HoldingQuery, HoldingReport]("fund.holdings", HoldingQuery.describe)

// HoldingsEndpoint 返回基金定期持仓端点。
func HoldingsEndpoint() *guanchao.Endpoint[HoldingQuery, HoldingReport] {
	ep := *holdingsEndpoint
	return &ep
}

// Register 为本机注册持仓来源。市场指基金产品市场，持仓中的证券可属于其他市场。
func (h *Holdings) Register(client *guanchao.Client) error {
	return h.RegisterFor(client, guanchao.Local)
}

// RegisterFor 为持有人已获准使用的环境注册自备持仓。查询仍按披露版本和截止时刻筛选。
func (h *Holdings) RegisterFor(client *guanchao.Client, env guanchao.Environment) error {
	if h == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	seen := make(map[guanchao.Scope]bool)
	for key := range h.data {
		scope := guanchao.Scope{Market: key.market, Asset: model.AssetFund, Granularity: string(key.kind)}
		if !seen[scope] {
			scopes = append(scopes, scope)
			seen[scope] = true
		}
	}
	return guanchao.RegisterFor(client, holdingsEndpoint, h.source, model.MethodCustom, scopes, holdingProvider{h}, env)
}

type holdingProvider struct{ h *Holdings }

func (p holdingProvider) FetchPage(ctx context.Context, q HoldingQuery, cursor string) (guanchao.Page[HoldingReport], error) {
	if cursor != "" {
		return guanchao.Page[HoldingReport]{}, model.ErrInvalidRequest
	}
	r, err := p.h.lookup(ctx, q)
	return guanchao.Page[HoldingReport]{Result: r}, err
}

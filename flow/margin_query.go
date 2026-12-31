package flow

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// QueryMargin 按同一查询日期和截止时点核对明细与正式总表。单票不拿整市总额作比较。
// 不同场所的状态独立，缺报或截断时仍会保留其他场所的成功记录。
func QueryMargin(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q MarginQuery) (MarginReport, error) {
	if c == nil || q.Date.Validate() != nil || q.AsOf.IsZero() || q.Venue != "" && !validVenue(q.Venue) {
		return MarginReport{}, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return MarginReport{}, err
	}
	req := MarginRequest{Date: q.Date}
	if q.ID != nil {
		if q.ID.Validate() != nil || !validVenue(q.ID.Venue) || marginUnit(*q.ID) == "" || q.Venue != "" && q.Venue != q.ID.Venue {
			return MarginReport{}, model.ErrInvalidRequest
		}
		q.ID = copyOf(q.ID)
		q.Venue = q.ID.Venue
		req.ID = *q.ID
	}
	out := MarginReport{Query: q}
	var causes []error
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		if q.Venue != "" && q.Venue != venue {
			continue
		}
		req.Venue, req.Total = venue, false
		details, err := queryMarginPath(ctx, c, sel, req, q.AsOf)
		if err == model.ErrInvalidRequest {
			return MarginReport{}, err
		}
		causes = append(causes, err)
		m := MarginMarket{Venue: venue, Details: details, Completeness: details.Result.Completeness}
		if q.ID == nil && !stopMargin(err) {
			req.Total = true
			var official MarginData
			official, err = queryMarginPath(ctx, c, sel, req, q.AsOf)
			causes = append(causes, err)
			m.Official = &official
			m.Completeness = combined(m.Completeness, official.Result.Completeness)
			if err := m.reconcile(); err != nil {
				causes = append(causes, err)
				if m.Completeness == model.Complete {
					m.Completeness = model.Partial
				}
			}
		}
		out.Markets = append(out.Markets, m)
		out.Completeness = combined(out.Completeness, m.Completeness)
		if stopMargin(err) {
			break
		}
	}
	if out.Completeness == model.Partial {
		causes = append(causes, model.ErrPartial)
	}
	return out, errors.Join(causes...)
}

// 同一来源在单场所或某一路径已拒权或要求停发时，不再触发后续查询。
func stopMargin(err error) bool {
	return errors.Is(err, model.ErrUnauthorized) || errors.Is(err, model.ErrRateLimited) || errors.Is(err, model.ErrQuota) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func combined(a, b model.Completeness) model.Completeness {
	if a == "" || a == b {
		return b
	}
	if (a == model.Failed || a == model.NotCovered) && (b == model.Failed || b == model.NotCovered) {
		return model.Failed
	}
	return model.Partial
}

type marginKey struct {
	scope MarginScope
	id    model.InstrumentID
}

func (m MarginInput) key() marginKey {
	k := marginKey{scope: m.Scope}
	if m.ID != nil {
		k.id = *m.ID
	}
	return k
}

func (d *MarginData) fail(id *model.InstrumentID, err error) {
	var kind model.ErrorKind
	if !errors.As(err, &kind) {
		kind = model.ErrData
	}
	f := model.Failure{Object: "margin", Instrument: id, Coverage: d.Result.Meta.Coverage, Err: model.NewError(kind, err)}
	if f.Validate() != nil {
		f.Instrument = nil
	}
	d.Result.Failures = append(d.Result.Failures, f)
}

func queryMarginPath(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q MarginRequest, asOf time.Time) (MarginData, error) {
	ep := MarginDetailEndpoint()
	if q.Total {
		ep = MarginTotalEndpoint()
	}
	raw, err := guanchao.Query(ctx, c, ep, sel, q)
	if err == model.ErrInvalidRequest {
		return MarginData{}, err
	}
	d := MarginData{}
	r := &d.Result
	r.Meta, r.Completeness, r.Failures = raw.Meta, raw.Completeness, slices.Clone(raw.Failures)
	if raw.Completeness == "" {
		dates := dayRange(q.Date)
		r.Meta = model.Provenance{Source: sel.Source, Method: sel.Method, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}}
		if errors.Is(err, model.ErrUnsupported) || errors.Is(err, model.ErrNotCovered) {
			r.Completeness = model.NotCovered
		} else {
			r.Completeness = model.Failed
			d.fail(nil, err)
		}
		return d, err
	}
	if raw.Completeness != model.Complete && raw.Completeness != model.Partial {
		return d, err
	}
	for _, f := range raw.Failures {
		if f.Instrument != nil && q.ID != (model.InstrumentID{}) && *f.Instrument != q.ID {
			r.Failures = nil
			d.fail(nil, model.ErrProtocol)
			r.Completeness = model.Failed
			return d, r.Err()
		}
	}
	if raw.Meta.Origin != model.OriginRaw {
		d.fail(nil, model.ErrProtocol)
		r.Completeness = model.Failed
		return d, r.Err()
	}
	groups := make(map[marginKey][]model.Record[MarginInput])
	uncertain := make(map[marginKey]bool)
	future := make(map[marginKey]bool)
	var keys []marginKey
	for _, row := range raw.Records {
		m := row.Value
		if row.Meta == nil {
			row.Meta = &raw.Meta
		}
		if !q.matches(m) || row.Meta.Origin != model.OriginRaw || row.Meta.Coverage.Dates == nil || !row.Meta.Coverage.Dates.Contains(q.Date) {
			d.fail(nil, model.ErrProtocol)
			continue
		}
		k := m.key()
		visible, e := m.times().VisibleAt(asOf)
		if e != nil {
			uncertain[k] = true
			d.fail(nil, e)
		}
		if !visible {
			if e == nil {
				future[k] = true
			}
			continue
		}
		if err := checkDisclosureDate(m.Published, m.Date); err != nil {
			uncertain[k] = true
			d.fail(m.ID, err)
			continue
		}
		if slices.ContainsFunc(groups[k], func(x model.Record[MarginInput]) bool { return reflect.DeepEqual(x.Value, m) }) {
			d.Duplicates = append(d.Duplicates, row)
			continue
		}
		if len(groups[k]) == 0 {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], row)
	}
	for _, k := range keys {
		group := groups[k]
		if uncertain[k] {
			d.Previous = append(d.Previous, group...)
			continue
		}
		d.selectVersion(group)
	}
	// 未来修订不能影响已有版本。仅存在未来记录的标的意味着当前整组仍缺披露。
	if len(r.Records) > 0 {
		for k := range future {
			if len(groups[k]) == 0 {
				d.fail(nil, ErrMarginCoverage)
				break
			}
		}
	}
	switch {
	case len(r.Failures) > 0:
		r.Completeness = model.Partial
		if len(r.Records) == 0 && raw.Completeness == model.Complete {
			r.Completeness = model.Failed
		}
	case len(r.Records) == 0 && (q.Total || len(raw.Records) > 0):
		// 已取到的记录尚未公开或未见应有总表。不能作零值处理。
		r.Completeness = model.NotCovered
	}
	return d, errors.Join(err, r.Err())
}

func (d *MarginData) selectVersion(group []model.Record[MarginInput]) {
	versions := make([]model.VersionTimes, len(group))
	for i, r := range group {
		versions[i] = r.Value.times()
	}
	latest, err := model.LatestPublished(versions)
	if err != nil {
		d.Conflicts = append(d.Conflicts, group)
		d.fail(group[0].Value.ID, err)
		return
	}
	for i, r := range group {
		if i != latest {
			d.Previous = append(d.Previous, r)
		}
	}
	selected := group[latest]
	row, err := normalizeMargin(selected.Value)
	if err != nil {
		d.Invalid = append(d.Invalid, selected)
		d.fail(selected.Value.ID, err)
		return
	}
	d.Result.Records = append(d.Result.Records, model.Record[MarginRow]{Value: row, Meta: selected.Meta})
}

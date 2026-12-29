package flow

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// QuerySeats 按单个标的核对上榜事件和席位。可选的 Venue 必须与证券一致。
func QuerySeats(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, id model.InstrumentID, q LeaderRequest) (LeaderReport, error) {
	if id.Validate() != nil || id.Asset != model.AssetStock || q.Venue != "" && q.Venue != id.Venue {
		return LeaderReport{}, model.ErrInvalidRequest
	}
	q.Venue = id.Venue
	return queryBoards(ctx, c, sel, id, q)
}

// QueryLeaders 按市场日期核对榜单。Venue 为空时逐一核对沪深北，保留部分成功与未覆盖场所。
func QueryLeaders(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q LeaderRequest) (LeaderReport, error) {
	return queryBoards(ctx, c, sel, model.InstrumentID{}, q)
}

func queryBoards(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, id model.InstrumentID, q LeaderRequest) (LeaderReport, error) {
	if c == nil || q.Dates.Validate() != nil || q.AsOf.IsZero() || !q.Filter.valid() || q.Venue != "" && !validVenue(q.Venue) {
		return LeaderReport{}, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return LeaderReport{}, err
	}
	q.Filter.Anonymous = copyOf(q.Filter.Anonymous)
	out := LeaderReport{Request: q}
	req := BoardRequest{Dates: q.Dates, ID: id}
	ep := LeadersEndpoint()
	if req.single() {
		ep = SeatsEndpoint()
		out.Instrument = &id
	}
	r := &out.Result
	r.Meta = model.Provenance{Source: "flow.leaders", Method: model.MethodCompute, Origin: model.OriginDerived,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &req.Dates}, Precision: model.PrecisionDate}
	var available, failed bool
	var causes []error
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		if q.Venue != "" && q.Venue != v {
			continue
		}
		req.Venue = v
		raw, err := guanchao.Query(ctx, c, ep, sel, req)
		if err == model.ErrInvalidRequest {
			return LeaderReport{}, err
		}
		venue := out.reconcile(req, q, raw, err)
		out.Venues = append(out.Venues, venue)
		available = available || venue.Completeness == model.Complete || venue.Completeness == model.Partial
		failed = failed || venue.Completeness == model.Failed
		r.Failures = append(r.Failures, venue.Failures...)
		if err != nil {
			causes = append(causes, err)
		}
	}
	var err error
	out.Totals, err = totals(r.Records)
	if err != nil {
		r.Failures = append(r.Failures, model.Failure{Coverage: r.Meta.Coverage, Object: "totals", Err: model.NewError(model.ErrData, err)})
	}
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case available:
		r.Completeness = model.Partial
	case failed:
		r.Completeness = model.Failed
	default:
		// NotCovered 不携带记录与失败列表。各场所原因仍见 Venues 和返回错误。
		r.Completeness = model.NotCovered
		r.Failures = nil
	}
	return out, errors.Join(append(causes, r.Err())...)
}

func (v *VenueReport) fail(id *model.InstrumentID, dates model.DateRange, err error) {
	var kind model.ErrorKind
	if !errors.As(err, &kind) {
		kind = model.ErrData
	}
	f := model.Failure{Object: string(v.Venue), Instrument: id, Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}, Err: model.NewError(kind, err)}
	if f.Validate() != nil {
		f.Instrument = nil
	}
	v.Failures = append(v.Failures, f)
}

func compareKey(a, b BoardKey) int {
	return cmp.Or(cmp.Compare(a.Period.End, b.Period.End), cmp.Compare(a.Period.Start, b.Period.Start),
		cmp.Compare(a.ID.Code, b.ID.Code), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Currency, b.Currency))
}

type fragments struct {
	event *event
	rows  []BoardInput
	err   error
}

func (o *LeaderReport) reconcile(req BoardRequest, q LeaderRequest, raw model.Result[BoardInput], readErr error) VenueReport {
	v := VenueReport{Venue: req.Venue, Failures: slices.Clone(raw.Failures)}
	if raw.Completeness != "" {
		v.Meta = &raw.Meta
	}
	if readErr != nil && len(raw.Failures) == 0 {
		v.fail(nil, req.Dates, readErr)
	}
	if raw.Completeness == model.NotCovered || raw.Completeness == "" && (errors.Is(readErr, model.ErrUnsupported) || errors.Is(readErr, model.ErrNotCovered)) {
		v.Completeness = model.NotCovered
		return v
	}
	if raw.Completeness == model.Complete && len(raw.Records) == 0 && raw.Meta.Origin != model.OriginRaw {
		v.fail(nil, req.Dates, model.ErrProtocol)
	}
	groups := make(map[BoardKey]*fragments)
	var keys []BoardKey
	for _, record := range raw.Records {
		b := record.Value
		visible, err := b.Published.VisibleAt(q.AsOf)
		if err != nil {
			v.fail(nil, req.Dates, err)
		}
		if !visible {
			continue
		}
		k := b.Key
		meta := raw.Meta
		if record.Meta != nil {
			meta = *record.Meta
		}
		if !k.valid() || !req.matches(k) || meta.Origin != model.OriginRaw || meta.Coverage.Dates == nil || !meta.Coverage.Dates.Contains(k.Period.End) {
			v.fail(nil, req.Dates, model.ErrProtocol)
			continue
		}
		// 原榜的披露不能早于统计截止日。异地日期无法确定先后时不伪造精确时刻。
		if b.Published.At != nil {
			day, err := model.DateAt(b.Published.At.Time(), "Asia/Shanghai")
			if err != nil || day < k.Period.End {
				v.fail(nil, req.Dates, model.ErrInvalidTime)
				continue
			}
		} else if b.Published.Zone == "Asia/Shanghai" && b.Published.Day < k.Period.End {
			v.fail(nil, req.Dates, model.ErrInvalidTime)
			continue
		}
		part := groups[k]
		if part == nil {
			part = &fragments{event: newEvent(k)}
			groups[k] = part
			keys = append(keys, k)
		}
		if slices.ContainsFunc(part.rows, func(old BoardInput) bool { return reflect.DeepEqual(old, b) }) {
			o.Duplicates = append(o.Duplicates, b)
			continue
		}
		part.rows = append(part.rows, b)
		if part.err == nil {
			part.err = part.event.add(b, meta)
		}
	}
	slices.SortFunc(keys, compareKey)
	usable := false
	for _, key := range keys {
		part := groups[key]
		dates := model.DateRange{Start: key.Period.End, End: key.Period.End}
		if part.err != nil {
			v.fail(&key.ID, dates, part.err)
			if errors.Is(part.err, ErrBoardConflict) {
				o.Conflicts = append(o.Conflicts, part.rows)
			} else {
				o.Invalid = append(o.Invalid, part.rows...)
			}
			continue
		}
		usable = true
		if part.event.finish() {
			v.fail(&key.ID, dates, ErrRankGap)
		}
		if matched, ok := q.Filter.match(part.event.Leader); ok {
			o.Result.Records = append(o.Result.Records, model.Record[Leader]{Value: matched})
		}
	}
	switch {
	case len(v.Failures) == 0:
		v.Completeness = model.Complete
	case usable || raw.Completeness == model.Partial:
		v.Completeness = model.Partial
	default:
		v.Completeness = model.Failed
	}
	return v
}

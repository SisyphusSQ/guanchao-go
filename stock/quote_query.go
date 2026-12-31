package stock

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/dispatch"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// SnapshotRequest 的 IDs 与 Universe 二选一。前者仅检查去重后的指定名单，
// 后者按查询日对账沪深北全部已上市股票，包括停牌股票。
type SnapshotRequest struct {
	QuoteWindow
	IDs      []model.InstrumentID
	Universe *security.Universe
}

// QuoteStatus 只说明行情上报结果。停牌、过期、延迟是不同维度。
type QuoteStatus string

const (
	QuoteReported  QuoteStatus = "reported"
	QuoteAbsent    QuoteStatus = "no_quote"
	QuoteMissing   QuoteStatus = "missing"
	QuoteFailed    QuoteStatus = "failed"
	QuoteUncovered QuoteStatus = "not_covered"
	QuoteConflict  QuoteStatus = "conflict"
)

// QuoteItem 对应分母中的一个证券。重复的等值记录另存于 Repeats。
// 冲突时 Quote 为空，Conflicts 保留全部不同值，调用方不能按到达顺序取舍。
type QuoteItem struct {
	ID        model.InstrumentID
	Trading   security.TradingStatus
	Status    QuoteStatus
	Quote     *Quote
	Repeats   []Quote
	Conflicts []Quote
}

// QuoteTimes 是实际观察到的最早和最晚时刻，两个端点均包含。Count 只计范围内
// 有时刻且字段有效的来源行，含保留的重复与冲突证据。
type QuoteTimes struct {
	Earliest, Latest time.Time
	Count            int
}

func (t *QuoteTimes) add(at *model.Instant) {
	if at == nil {
		return
	}
	if t.Count == 0 || at.Time().Before(t.Earliest) {
		t.Earliest = at.Time()
	}
	if t.Count == 0 || at.Time().After(t.Latest) {
		t.Latest = at.Time()
	}
	t.Count++
}

// QuoteCoverage 按唯一证券计数。分母未确认时 Expected 仅为已核实部分。
// Quoted 含延迟和过期的有效报告。Failed 含冲突，次数不含重复行和池外行。
type QuoteCoverage struct {
	Completeness                model.Completeness
	DenominatorKnown            bool
	Expected, Quoted, Absent    int
	Missing, Failed, Uncovered  int
	Stale, Delayed              int
	QuoteTimes, CollectionTimes QuoteTimes
}

func (s *QuoteCoverage) count(item QuoteItem) {
	s.Expected++
	switch item.Status {
	case QuoteReported:
		s.Quoted++
		if item.Quote.Freshness == Stale {
			s.Stale++
		}
		if item.Quote.Delivery == Delayed {
			s.Delayed++
		}
	case QuoteAbsent:
		s.Absent++
	case QuoteMissing:
		s.Missing++
	case QuoteUncovered:
		s.Uncovered++
	default:
		s.Failed++
	}
	observe := func(q Quote) {
		s.QuoteTimes.add(q.At)
		s.CollectionTimes.add(q.Meta.Collected)
	}
	if item.Quote != nil {
		observe(*item.Quote)
	}
	for _, v := range item.Repeats {
		observe(v)
	}
	for _, v := range item.Conflicts {
		observe(v)
	}
}

// VenueQuotes 同时返回场所行情对账和原股票池依据。池外和未确认身份的有效记录
// 放在 Unmatched，既不增加成功数，也不作为当日应有名单的证据。
type VenueQuotes struct {
	QuoteCoverage
	Venue     model.Venue
	Universe  *model.Result[security.Member] `json:",omitempty"`
	Items     []QuoteItem
	Unmatched []Quote
	Failures  []model.Failure
}

// Snapshot 是一次明确来源和公开版本的单票、批量或全市场对账。
// Complete 仅表示请求范围内的上报已核对，仍需逐行检查新旧与延迟。
type Snapshot struct {
	QuoteCoverage
	Source     string
	Method     model.Method
	Window     QuoteWindow
	AllMarkets bool
	Venues     []VenueQuotes
}

// QueryQuote 查询单票，包含来源实报的涨跌停价格。结果与 QuerySnapshot 共用对账逻辑。
func QueryQuote(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, id model.InstrumentID, w QuoteWindow) (Snapshot, error) {
	return queryQuotes(ctx, c, sel, SnapshotRequest{QuoteWindow: w, IDs: []model.InstrumentID{id}}, QuoteEndpoint())
}

// QuerySnapshot 按场所逐一查询，保留已取得的成功记录。
// 同一在线来源拒权、限流或额度不足后，后续场所不再派发，失败原因匹配 guanchao.ErrBatchStopped。
func QuerySnapshot(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q SnapshotRequest) (Snapshot, error) {
	return queryQuotes(ctx, c, sel, q, SnapshotEndpoint())
}

func queryQuotes(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q SnapshotRequest, ep *guanchao.Endpoint[QuoteRequest, QuoteInput]) (Snapshot, error) {
	if c == nil || !q.QuoteWindow.valid() || (q.Universe == nil) == (q.IDs == nil) || q.IDs != nil && len(q.IDs) == 0 {
		return Snapshot{}, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	byVenue := make(map[model.Venue][]model.InstrumentID)
	seen := make(map[model.InstrumentID]bool)
	for _, id := range q.IDs {
		if !cnVenue(id.Venue) || id.Asset != model.AssetStock || id.Validate() != nil {
			return Snapshot{}, model.ErrInvalidRequest
		}
		if !seen[id] {
			byVenue[id.Venue] = append(byVenue[id.Venue], id)
			seen[id] = true
		}
	}
	out := Snapshot{Source: sel.Source, Method: sel.Method, Window: q.QuoteWindow, AllMarkets: q.Universe != nil}
	out.DenominatorKnown = true
	var errs []error
	var stop error
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		ids := byVenue[venue]
		if !out.AllMarkets && ids == nil {
			continue
		}
		req := QuoteRequest{Day: q.Day, Version: q.Version, Venue: venue, IDs: ids}
		m := VenueQuotes{Venue: venue}
		m.DenominatorKnown = true
		if out.AllMarkets {
			pool, err := q.Universe.Lookup(ctx, security.UniverseQuery{Market: model.MarketCN, Venue: venue,
				Day: q.Day, AsOf: q.AsOf, At: q.AsOf})
			if pool.Completeness != "" {
				m.Universe = &pool
			}
			if err != nil {
				m.DenominatorKnown = false
				m.fail(nil, q.Day, "universe", err)
			}
			for _, r := range pool.Records {
				v := r.Value
				if v.Listed.Status == security.Included && v.Instrument != nil {
					m.Items = append(m.Items, QuoteItem{ID: *v.Instrument, Trading: v.Trading})
				}
			}
		} else {
			for _, id := range ids {
				m.Items = append(m.Items, QuoteItem{ID: id, Trading: security.TradingUnknown})
			}
		}
		var raw model.Result[QuoteInput]
		err := stop
		if stop == nil {
			raw, err = guanchao.Query(ctx, c, ep, sel, req)
			if err == model.ErrInvalidRequest {
				return Snapshot{}, model.ErrInvalidRequest
			}
			stop = dispatch.StopAfter(sel.Method, err)
		}
		m.reconcile(q.QuoteWindow, raw, err)
		for _, f := range m.Failures {
			errs = append(errs, f.Err)
		}
		// 原始请求错误已含来源的逐项失败。另行追加对账时新发现的错误。
		if len(raw.Failures) != 0 {
			errs = append(errs, err)
			m.Failures = append(m.Failures, raw.Failures...)
		}
		for _, item := range m.Items {
			out.count(item)
		}
		out.DenominatorKnown = out.DenominatorKnown && m.DenominatorKnown
		switch {
		case out.Completeness == "":
			out.Completeness = m.Completeness
		case out.Completeness != m.Completeness:
			out.Completeness = model.Partial
		}
		out.Venues = append(out.Venues, m)
	}
	if out.Completeness == model.Partial {
		errs = append(errs, model.ErrPartial)
	}
	return out, errors.Join(errs...)
}

func (m *VenueQuotes) fail(id *model.InstrumentID, day model.Date, field string, err error) {
	var kind model.ErrorKind
	if !errors.As(err, &kind) {
		kind = model.ErrData
		if errors.Is(err, context.Canceled) {
			kind = model.ErrCanceled
		} else if errors.Is(err, context.DeadlineExceeded) {
			kind = model.ErrTimeout
		}
	}
	m.Failures = append(m.Failures, model.Failure{Instrument: id, Object: field, Err: model.NewError(kind, err),
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}})
}

func (m *VenueQuotes) reconcile(w QuoteWindow, raw model.Result[QuoteInput], readErr error) {
	items := make(map[model.InstrumentID]*QuoteItem, len(m.Items))
	for i := range m.Items {
		item := &m.Items[i]
		items[item.ID] = item
	}
	if raw.Completeness == model.Complete && len(raw.Records) == 0 && raw.Meta.Origin != model.OriginRaw {
		m.fail(nil, w.Day, "provenance", model.ErrProtocol)
	}
	uncovered := raw.Completeness == model.NotCovered || raw.Completeness == "" &&
		(errors.Is(readErr, model.ErrUnsupported) || errors.Is(readErr, model.ErrNotCovered))
	if readErr != nil && len(raw.Failures) == 0 {
		m.fail(nil, w.Day, "venue", readErr)
	}
	for _, f := range raw.Failures {
		if f.Instrument != nil {
			if item := items[*f.Instrument]; item != nil {
				item.Status = QuoteFailed
			} else if m.Universe == nil {
				m.fail(nil, w.Day, "unexpected_failure", model.ErrProtocol)
			}
		}
	}
	for _, record := range raw.Records {
		v := record.Value
		if v.ID.Validate() != nil || v.ID.Venue != m.Venue || v.ID.Asset != model.AssetStock {
			m.fail(nil, w.Day, "id", model.NewError(model.ErrProtocol, model.ErrInvalidInstrumentID))
			continue
		}
		meta := raw.Meta
		if record.Meta != nil {
			meta = *record.Meta
		}
		value, err := w.normalize(v, meta)
		item := items[v.ID]
		if err != nil {
			field := "record"
			var e *QuoteFieldError
			if errors.As(err, &e) {
				field = e.Field
			}
			m.fail(&v.ID, w.Day, field, err)
			if item != nil {
				item.Status = QuoteFailed
			}
			continue
		}
		if item == nil {
			m.Unmatched = append(m.Unmatched, value)
			m.fail(&v.ID, w.Day, "unexpected", model.ErrProtocol)
			continue
		}
		if err := item.add(value); err != nil {
			m.fail(&v.ID, w.Day, "duplicate", err)
		}
	}
	for i := range m.Items {
		item := &m.Items[i]
		if item.Status == "" {
			switch {
			case uncovered:
				item.Status = QuoteUncovered
			case readErr != nil:
				item.Status = QuoteFailed
			default:
				item.Status = QuoteMissing
				m.fail(&item.ID, w.Day, "missing", model.NewError(model.ErrNotCovered, ErrMissingQuote))
			}
		}
		m.count(*item)
	}
	switch {
	case uncovered:
		m.Completeness = model.NotCovered
	case len(m.Failures) == 0 && readErr == nil:
		m.Completeness = model.Complete
	case m.Quoted+m.Absent > 0 || len(m.Unmatched) > 0 || raw.Completeness == model.Partial:
		m.Completeness = model.Partial
	default:
		m.Completeness = model.Failed
	}
}

func (item *QuoteItem) add(q Quote) error {
	if item.Quote == nil && len(item.Conflicts) == 0 {
		item.Quote = &q
		if item.Status != QuoteFailed {
			item.Status = QuoteReported
			if q.NoQuote {
				item.Status = QuoteAbsent
			}
		}
		return nil
	}
	same := func(v Quote) bool {
		v.Meta.Collected = q.Meta.Collected
		return reflect.DeepEqual(v, q)
	}
	if item.Quote != nil && same(*item.Quote) || slices.ContainsFunc(item.Conflicts, same) {
		item.Repeats = append(item.Repeats, q)
		return model.NewError(model.ErrProtocol, ErrDuplicateQuote)
	}
	if item.Quote != nil {
		item.Conflicts = append(item.Conflicts, *item.Quote)
		item.Quote = nil
	}
	item.Conflicts = append(item.Conflicts, q)
	item.Status = QuoteConflict
	return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
}

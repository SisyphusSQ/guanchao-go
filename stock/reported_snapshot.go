package stock

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
)

// ReportedMode 在有权访问的原生整池与按名单组合之间明确选择。不相互回退。
type ReportedMode string

const (
	// MarketPool 只调用一次整池端点，要求调用方有全量权限。
	MarketPool ReportedMode = "market_pool"
	// MarketBatches 按名单分组查询，要求调用方已获准覆盖整个名单。
	MarketBatches ReportedMode = "market_batches"
)

// ErrSnapshotBudget 表示计划分组超过调用方上限，未开始查询报价。
var ErrSnapshotBudget = errors.New("market snapshot exceeds batch budget")

// ReportedSnapshotRequest 的 MembershipAt 同时决定沪深北名单日期、当时可见的资料及停牌判断。
// 当前报价不提供历史回放。MaxAge 是截至最后一次接收的最大报价年龄。
// MaxSpan 同时约束报价和采集两种跨度，零要求相同时刻。仅分组模式要求 MaxBatches 为正。
type ReportedSnapshotRequest struct {
	Universe        *security.Universe
	MembershipAt    time.Time
	Mode            ReportedMode
	MaxBatches      int
	MaxAge, MaxSpan time.Duration
}

// ReportedCoverage 按唯一证券统计。Expected 等于 Reported、Missing、Uncovered 与 Failed 之和。
// Reported 包括无有效最新价的报告。Skipped 和 Conflicts 都计入 Failed。
// Repeats 计等值重复的额外行。停牌、当日零成交量与无有效最新价独立统计。
type ReportedCoverage struct {
	Completeness                                   model.Completeness
	DenominatorKnown                               bool
	Expected, Reported, Missing, Uncovered, Failed int
	Skipped, Repeats, Conflicts                    int
	Halted, ReportedHalted, ZeroVolume, NoLast     int
	Delayed, Stale, FreshnessUnknown               int
	QuoteTimes, CollectionTimes                    QuoteTimes
	QuoteSpan, CollectionSpan                      time.Duration
	ExceedsSpan, WithinWindow                      bool
}

// ReportedVenue 保存一地股票池查询的原始判断。First 定位 Batch.Items 中连续的 Expected 个成员。
// Universe 为空时该场所没有有效的目录结果，PoolErr 说明缺口。
type ReportedVenue struct {
	ReportedCoverage
	Venue    model.Venue
	First    int
	Universe *model.Result[security.Member]
	PoolErr  error `json:"-"`
}

// ReportedSnapshot 按沪、深、北顺序保留已上市名单，含停牌。Batch 保留原报及分组证据。
// Completeness 单独核对范围和字段。WithinWindow 要求全量完整且时间证据满足调用方窗口。
type ReportedSnapshot struct {
	ReportedCoverage
	Day             model.Date
	MembershipAt    time.Time
	Mode            ReportedMode
	MaxBatches      int
	MaxAge, MaxSpan time.Duration
	Batch           ReportedBatch
	Venues          []ReportedVenue
}

var reportedMarket = guanchao.NewEndpoint[[]model.InstrumentID, ReportedQuote]("stock.reported_market", func(ids []model.InstrumentID) (guanchao.Scope, error) {
	if len(ids) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := make(map[model.InstrumentID]bool, len(ids))
	for _, id := range ids {
		if !validReportedID(id) || seen[id] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[id] = true
	}
	return guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}, nil
})

// ReportedMarketEndpoint 请求原生全市场报价。输入只用于对账，不会缩小来源返回的整池范围。
func ReportedMarketEndpoint() *guanchao.Endpoint[[]model.InstrumentID, ReportedQuote] {
	ep := *reportedMarket
	return &ep
}

// QueryReportedSnapshot 先核对三地各自的当时名单，再取当前报价。
// 有场所缺失仍可使用其他已核实的标的。受限来源、缺日历或未获权都不自动换源。
func QueryReportedSnapshot(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q ReportedSnapshotRequest) (ReportedSnapshot, error) {
	var out ReportedSnapshot
	if c == nil || q.Universe == nil || q.MembershipAt.IsZero() || q.MaxAge < 0 || q.MaxSpan < 0 ||
		!(q.Mode == MarketPool && q.MaxBatches == 0 || q.Mode == MarketBatches && q.MaxBatches > 0) {
		return out, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return out, reportedCancellation(err)
	}
	if sel.Source == "ashareapi" && sel.Method == model.MethodOnline {
		return out, model.ErrUnsupported
	}
	day, err := model.DateAt(q.MembershipAt, "Asia/Shanghai")
	if err != nil {
		return out, err
	}
	out.Day, out.MembershipAt, out.Mode = day, q.MembershipAt, q.Mode
	out.MaxBatches, out.MaxAge, out.MaxSpan = q.MaxBatches, q.MaxAge, q.MaxSpan
	var ids []model.InstrumentID
	var causes []error
	trading := make(map[model.InstrumentID]security.TradingStatus)
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		m := ReportedVenue{Venue: venue, First: len(ids)}
		pool, err := q.Universe.Lookup(ctx, security.UniverseQuery{Market: model.MarketCN, Venue: venue, Day: day, AsOf: q.MembershipAt, At: q.MembershipAt})
		if pool.Completeness != "" {
			m.Universe = &pool
		}
		m.PoolErr = err
		for _, r := range pool.Records {
			v := r.Value
			if v.Listed.Status != security.Included || v.Instrument == nil {
				continue
			}
			id := *v.Instrument
			if _, exists := trading[id]; exists {
				m.PoolErr = errors.Join(m.PoolErr, model.NewError(model.ErrData, guanchao.ErrKeyConflict))
				continue
			}
			ids = append(ids, id)
			trading[id] = v.Trading
		}
		if m.PoolErr != nil {
			causes = append(causes, m.PoolErr)
		}
		m.Expected = len(ids) - m.First
		out.Venues = append(out.Venues, m)
	}
	out.Batch = ReportedBatch{Source: sel.Source, Method: sel.Method, Completeness: model.Complete}
	if len(ids) == 0 && len(causes) > 0 {
		out.Batch.Completeness = model.NotCovered
	}
	if len(ids) > 0 {
		out.Batch, err = queryReported(ctx, c, sel, ids, q.Mode == MarketPool, q.MaxBatches)
		if len(out.Batch.Items) != len(ids) {
			return out, err
		}
	}
	out.ReportedCoverage = measureReports(out.Batch.Items, trading, day, q, len(causes) == 0, err != nil, time.Time{})
	for i := range out.Venues {
		m := &out.Venues[i]
		items := out.Batch.Items[m.First : m.First+m.Expected]
		m.ReportedCoverage = measureReports(items, trading, day, q, m.PoolErr == nil, out.Batch.venueFailure(*m), out.CollectionTimes.Latest)
	}
	if err != nil {
		causes = append(causes, err)
	}
	if out.Completeness == model.Partial {
		causes = append(causes, model.ErrPartial)
	}
	return out, errors.Join(causes...)
}

// 无法归属单券的错误只影响命中的场所或其批次。单券错误和范围缺口由逐项统计处理。
func (b ReportedBatch) venueFailure(m ReportedVenue) bool {
	for _, ch := range b.Chunks {
		for _, f := range ch.Failures {
			if f.Instrument != nil {
				if f.Instrument.Venue == m.Venue {
					return true
				}
			} else if m.First < ch.First+ch.Count && m.First+m.Expected > ch.First {
				return true
			}
		}
	}
	return false
}

func measureReports(items []ReportedItem, trading map[model.InstrumentID]security.TradingStatus, day model.Date, q ReportedSnapshotRequest, known, failed bool, observed time.Time) ReportedCoverage {
	v := ReportedCoverage{Expected: len(items), DenominatorKnown: known}
	observe := func(r ReportedQuote) {
		if r.At != nil && !r.At.Time().IsZero() {
			v.QuoteTimes.add(r.At)
		}
		if !r.Received.Time().IsZero() {
			v.CollectionTimes.add(&r.Received)
		}
	}
	for _, item := range items {
		failed = failed || item.Err != nil
		if trading[item.ID] == security.Halted {
			v.Halted++
		}
		if item.Skipped {
			v.Skipped++
		}
		switch item.Status {
		case QuoteReported:
			v.Reported++
			quote := item.Quote
			observe(*quote)
			if quote.Session == "halted" {
				v.ReportedHalted++
			}
			if quote.Delivery == Delayed {
				v.Delayed++
			}
			if n := quote.Fields.Volume; n != nil && n.Number != nil && n.Number.Sign() == 0 && quote.Date == day {
				v.ZeroVolume++
			}
			if n := quote.Fields.Last; n == nil || n.Number == nil || n.Number.Sign() <= 0 {
				v.NoLast++
			}
		case QuoteMissing:
			v.Missing++
		case QuoteUncovered:
			v.Uncovered++
		default:
			v.Failed++
		}
		v.Repeats += len(item.Repeats)
		for _, repeat := range item.Repeats {
			observe(repeat)
		}
		if len(item.Conflicts) > 0 {
			v.Conflicts++
		}
		for _, conflict := range item.Conflicts {
			observe(conflict)
		}
	}
	v.QuoteSpan = v.QuoteTimes.Latest.Sub(v.QuoteTimes.Earliest)
	v.CollectionSpan = v.CollectionTimes.Latest.Sub(v.CollectionTimes.Earliest)
	v.ExceedsSpan = v.QuoteSpan > q.MaxSpan || v.CollectionSpan > q.MaxSpan
	// 同一次统计用同一观察终点，避免先采集的场所漏算等待其余批次的时间。
	if observed.IsZero() {
		observed = v.CollectionTimes.Latest
	}
	for _, item := range items {
		r := item.Quote
		if r == nil {
			continue
		}
		switch {
		case r.Date < day:
			v.Stale++
		case r.Date != day || r.Received.Time().IsZero() || r.At != nil && r.At.Time().After(r.Received.Time()):
			v.FreshnessUnknown++
		default:
			switch r.FreshnessAt(observed, q.MaxAge) {
			case Stale:
				v.Stale++
			case FreshnessUnknown:
				v.FreshnessUnknown++
			}
		}
	}
	switch {
	case known && !failed && v.Reported == v.Expected:
		v.Completeness = model.Complete
	case v.Reported > 0:
		v.Completeness = model.Partial
	case v.Uncovered == v.Expected:
		v.Completeness = model.NotCovered
	default:
		v.Completeness = model.Failed
	}
	v.WithinWindow = v.Completeness == model.Complete && v.Expected > 0 && v.NoLast == 0 && !v.ExceedsSpan && v.Stale == 0 && v.FreshnessUnknown == 0
	return v
}

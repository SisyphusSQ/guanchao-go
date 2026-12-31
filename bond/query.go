package bond

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Listing 是上市区间的日历判断，不能代替逐日成交或停复牌记录。
type Listing string

const (
	BeforeListing  Listing = "before_listing"
	InListing      Listing = "in_listing"
	Stopped        Listing = "stopped"
	Delisted       Listing = "delisted"
	ListingUnknown Listing = "unknown"
)

// Phase 仅按已披露日期标示合同阶段，不推断逾期计息或日内到账情况。
type Phase string

const (
	BeforeAccrual Phase = "before_accrual"
	Accruing      Phase = "accruing"
	AtMaturity    Phase = "at_maturity"
	PastMaturity  Phase = "past_maturity"
	Redeemed      Phase = "redeemed"
	PhaseUnknown  Phase = "unknown"
)

// Snapshot 保留完整条款与日历判断。RemainingDays 为到期日减业务日，过期为负，未知为 nil。
type Snapshot struct {
	Terms
	Date          model.Date
	AsOf          time.Time
	Listing       Listing
	Phase         Phase
	RemainingDays *int
}

func (t Terms) snapshot(date model.Date, asOf time.Time) Snapshot {
	s := Snapshot{Terms: t.clone(), Date: date, AsOf: asOf, Listing: ListingUnknown, Phase: PhaseUnknown}
	if t.Maturity != "" {
		maturity, _ := time.Parse(time.DateOnly, string(t.Maturity))
		day, _ := time.Parse(time.DateOnly, string(date))
		d := int((maturity.Unix() - day.Unix()) / 86400)
		s.RemainingDays = &d
	}
	switch {
	case t.Delisted != "" && date >= t.Delisted:
		s.Listing = Delisted
	case t.Redemption == Repaid || reversed(date, t.LastTrade) || reversed(date, t.Maturity):
		s.Listing = Stopped
	case date < t.Listed:
		s.Listing = BeforeListing
	case t.Listed != "":
		s.Listing = InListing
	}
	switch {
	case t.Redemption == Repaid:
		s.Phase = Redeemed
	case date == t.Maturity:
		s.Phase = AtMaturity
	case reversed(date, t.Maturity):
		s.Phase = PastMaturity
	case date < t.AccrualStart:
		s.Phase = BeforeAccrual
	case t.AccrualStart != "" && t.Maturity != "":
		s.Phase = Accruing
	}
	return s
}

// choose 逐组检查已按生效日倒序排列的完整快照，不以录入次序打破披露时间冲突。
func choose[T any](rows []T, edition func(T) Edition, date model.Date, asOf time.Time) (int, error) {
	for i := 0; i < len(rows); {
		day := edition(rows[i]).Effective
		if day > date {
			i++
			continue
		}
		start := i
		var versions []model.VersionTimes
		for i < len(rows) && edition(rows[i]).Effective == day {
			versions = append(versions, edition(rows[i]).times())
			i++
		}
		best, err := model.LatestKnown(versions, asOf)
		if err != nil {
			return -1, err
		}
		if best >= 0 {
			return start + best, nil
		}
		for _, v := range versions {
			if v.Revised == nil {
				continue
			}
			first, err := v.Published.VisibleAt(asOf)
			if err != nil {
				return -1, err
			}
			if first {
				return -1, ErrHistory
			}
		}
	}
	return -1, nil
}

// Resolve 查询一只明确发行的债券，不把暂无可见条款解释为已兑付。
func (b *Book) Resolve(ctx context.Context, k Key, date model.Date, asOf time.Time) (Snapshot, error) {
	if b == nil || k.Validate() != nil || date.Validate() != nil || asOf.IsZero() {
		return Snapshot{}, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	rows := b.versions[k]
	i, err := choose(rows, func(t Terms) Edition { return t.Edition }, date, asOf)
	if err != nil {
		return Snapshot{}, asFailure(err)
	}
	if i < 0 {
		return Snapshot{}, model.ErrNotCovered
	}
	return rows[i].snapshot(date, asOf), nil
}

// Query 限定市场、条款生效的业务日和信息截止时刻。其余条件可选。
// 传 Code 时须给 Venue。Months 是原始期限，Maturities 和 Payment 均含首尾日期。
type Query struct {
	Market     model.Market
	Venue      model.Venue
	Code       string
	Issue      string
	Date       model.Date
	AsOf       time.Time
	Months     int
	Interest   Interest
	Frequency  string
	Maturities *model.DateRange
	Payment    *PaymentFilter
}

func (q Query) valid() bool {
	if (model.Coverage{Market: q.Market}).Validate() != nil || q.Date.Validate() != nil || q.AsOf.IsZero() {
		return false
	}
	if q.Venue != "" && model.ValidateMarketVenue(q.Market, q.Venue) != nil {
		return false
	}
	if q.Code != "" && (model.InstrumentID{Market: q.Market, Venue: q.Venue, Code: q.Code, Asset: model.AssetBond}).Validate() != nil {
		return false
	}
	return q.Months >= 0 && (q.Interest == "" || q.Interest.valid()) && strings.TrimSpace(q.Issue) == q.Issue &&
		(q.Maturities == nil || q.Maturities.Validate() == nil) && (q.Payment == nil || q.Payment.valid())
}

func (q Query) selects(k Key) bool {
	return k.ID.Market == q.Market && (q.Venue == "" || q.Venue == k.ID.Venue) && (q.Code == "" || q.Code == k.ID.Code) && (q.Issue == "" || q.Issue == k.Issue)
}

func (q Query) matches(s Snapshot) (bool, error) {
	if q.Interest != "" && q.Interest != s.Interest || q.Months > 0 && s.Months > 0 && q.Months != s.Months ||
		q.Frequency != "" && s.Frequency != "" && q.Frequency != s.Frequency || q.Maturities != nil && s.Maturity != "" && !q.Maturities.Contains(s.Maturity) {
		return false, nil
	}
	if q.Months > 0 && s.Months == 0 || q.Frequency != "" && s.Frequency == "" || q.Maturities != nil && s.Maturity == "" {
		return false, model.ErrNotCovered
	}
	if q.Payment != nil {
		hits, err := s.Payments(*q.Payment)
		return len(hits) > 0, err
	}
	return true, nil
}

func asFailure(err error) *model.QueryError {
	if errors.Is(err, model.ErrVersionConflict) {
		return model.NewError(model.ErrData, err)
	}
	return model.NewError(model.ErrNotCovered, err)
}

// Lookup 返回按首次录入的债券顺序排列的快照，筛选条件只决定是否纳入，不裁剪原日历。
// 仅对本库负责。未覆盖身份和时点、无法判定筛选及匹配为空各有独立状态。
func (b *Book) Lookup(ctx context.Context, q Query) (model.Result[Snapshot], error) {
	if b == nil || !q.valid() {
		return model.Result[Snapshot]{}, model.ErrInvalidRequest
	}
	r := model.Result[Snapshot]{Meta: provenance(b.source, q.Market, &model.DateRange{Start: q.Date, End: q.Date}), Completeness: model.Complete}
	known := false
	for _, k := range b.keys {
		if err := ctx.Err(); err != nil {
			return model.Result[Snapshot]{}, err
		}
		if !q.selects(k) {
			continue
		}
		rows := b.versions[k]
		i, err := choose(rows, func(t Terms) Edition { return t.Edition }, q.Date, q.AsOf)
		if err == nil && i >= 0 {
			known = true
			s := rows[i].snapshot(q.Date, q.AsOf)
			var match bool
			match, err = q.matches(s)
			if match {
				r.Records = append(r.Records, model.Record[Snapshot]{Value: s})
			}
		}
		if err != nil {
			r.Failures = append(r.Failures, model.Failure{Instrument: &k.ID, Coverage: r.Meta.Coverage, Err: asFailure(err)})
		}
	}
	switch {
	case len(r.Failures) > 0 && !known:
		r.Completeness = model.Failed
	case len(r.Failures) > 0:
		r.Completeness = model.Partial
	case !known:
		r.Completeness = model.NotCovered
	}
	return r, r.Err()
}

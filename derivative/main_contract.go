package derivative

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// MainMetric 指定在前一交易日的完整披露中比较的手数。两种指标不互相补缺。
type MainMetric string

const (
	MainByInterest MainMetric = "open_interest" // 持仓量最大。
	MainByVolume   MainMetric = "volume"        // 成交量最大。
)

var (
	// ErrCandidatePool 表示无法确认候选合约齐全或没有跨两个交易日存续的合约。
	ErrCandidatePool = fmt.Errorf("incomplete main contract pool: %w", model.ErrNotCovered)
	// ErrMainMetric 表示候选合约的指定指标未披露。
	ErrMainMetric = fmt.Errorf("main contract metric unavailable: %w", model.ErrNotCovered)
)

// MainCandidate 保留候选的具体身份、原始代码、日表行号及参与比较的手数。
type MainCandidate struct {
	Key     Key
	RawCode string
	Row     int
	Lots    model.Decimal
}

// MainSelection 记录开市时生效的选择。只读取严格早于 Start 的信息。
// Candidates 按合约月和代码排序，手数并列时取最靠前者。Spec 是开市时选中的当日规格。
type MainSelection struct {
	Date            model.Date
	Start           time.Time
	CalendarVersion string
	CatalogSource   string
	Metric          MainMetric
	Basis           Counting
	Signal          FutureReport
	Candidates      []MainCandidate
	Spec            Specification
}

// 使用在首场开始前已生效的安排。若停夜盘通知及时公布，原夜盘的开始时刻不会命中。
// 开市以后再公布的修订，不能反过来推迟该交易日的决策时间。
func (s *schedule) opening(date model.Date, asOf time.Time) (calendar.Day, error) {
	for _, start := range s.first[date] {
		if start.After(asOf) {
			break
		}
		d, err := s.cal.Lookup(date, start.Add(-time.Nanosecond))
		if err != nil {
			if errors.Is(err, calendar.ErrUnpublished) {
				continue
			}
			return calendar.Day{}, err
		}
		if len(d.Sessions) > 0 && d.Sessions[0].Period.Start.Equal(start) {
			return d, nil
		}
	}
	d, err := s.cal.Lookup(date, asOf)
	if err != nil || d.Status != calendar.Open {
		return d, err
	}
	if len(d.Sessions) == 0 {
		return calendar.Day{}, calendar.ErrSessions
	}
	if d.Sessions[0].Period.Start.After(asOf) {
		return calendar.Day{}, model.ErrNotCovered
	}
	return calendar.Day{}, model.ErrTimeUncertain
}

func sessionEnd(d calendar.Day) time.Time {
	return d.Sessions[len(d.Sessions)-1].Period.End
}

// 必须有先前日表的完整候选集合。缺结算不影响独立的手数，统计口径在选定指标上核对。
func (b *Futures) signal(ctx context.Context, day FutureDay, end, cutoff time.Time) (FutureReport, map[Key]FutureDaily, error) {
	result, err := b.Daily(ctx, DailyQuery{FutureDay: day, AsOf: cutoff})
	if len(result.Records) == 0 {
		return FutureReport{}, nil, errors.Join(ErrCandidatePool, err)
	}
	for _, f := range result.Failures {
		if !errors.Is(f.Err, ErrSettlementMissing) && !errors.Is(f.Err, ErrCountingMissing) {
			return FutureReport{}, nil, errors.Join(ErrCandidatePool, f.Err)
		}
	}
	report := result.Records[0].Value.FutureReport
	if report.Published.At != nil && report.Published.At.Time().Before(end) {
		return FutureReport{}, nil, model.ErrInvalidTime
	}
	rows := make(map[Key]FutureDaily, len(result.Records))
	for _, r := range result.Records {
		rows[r.Value.Spec.Key] = r.Value
	}
	return report, rows, nil
}

func (b *Futures) selectMain(ctx context.Context, q ContinuousQuery, cal *calendar.Calendar, d calendar.Day) (MainSelection, map[Key]FutureDaily, error) {
	start := d.Sessions[0].Period.Start
	cutoff := start.Add(-time.Nanosecond)
	prev, err := cal.Previous(d.Date, false, cutoff)
	if err != nil {
		return MainSelection{}, nil, err
	}
	if len(prev.Sessions) == 0 || sessionEnd(prev).After(start) {
		return MainSelection{}, nil, calendar.ErrSessions
	}
	report, rows, err := b.signal(ctx, FutureDay{Venue: q.Venue, Product: q.Product, Date: prev.Date}, sessionEnd(prev), cutoff)
	if err != nil {
		return MainSelection{}, nil, err
	}
	sel := MainSelection{Date: d.Date, Start: start, CalendarVersion: d.Version, CatalogSource: b.catalog.source,
		Signal: report, Metric: q.Metric, Basis: report.PositionBasis}
	if q.Metric == MainByVolume {
		sel.Basis = report.VolumeBasis
	}
	if sel.Basis == "" {
		return MainSelection{}, nil, ErrCountingMissing
	}
	best := -1
	// 独立从当时可见的目录取全集，不能只遍历文件中恰好存在的行。
	for _, k := range b.catalog.byMarket[q.group().marketKey] {
		if err := ctx.Err(); err != nil {
			return MainSelection{}, nil, err
		}
		c := b.catalog.contracts[k]
		if k.Kind != Listed || k.Product != q.Product || c.SessionGroup != q.SessionGroup || !c.active(d.Date) || !c.active(prev.Date) {
			continue
		}
		known, err := c.Published.VisibleAt(cutoff)
		if err != nil {
			return MainSelection{}, nil, &ContractError{Key: k, Date: d.Date, Err: err}
		}
		if !known {
			continue
		}
		row, ok := rows[k]
		if !ok {
			return MainSelection{}, nil, &ContractError{Key: k, Date: prev.Date, Err: ErrCandidatePool}
		}
		n := row.OpenInterest.Number
		if q.Metric == MainByVolume {
			n = row.Volume.Number
		}
		if n == nil {
			return MainSelection{}, nil, &ContractError{Key: k, Date: prev.Date, Err: ErrMainMetric}
		}
		sel.Candidates = append(sel.Candidates, MainCandidate{Key: k, RawCode: row.RawCode, Row: row.Row, Lots: *n})
		if best < 0 || n.Cmp(sel.Candidates[best].Lots) > 0 {
			best = len(sel.Candidates) - 1
		}
	}
	if best < 0 {
		return MainSelection{}, nil, ErrCandidatePool
	}
	winner := sel.Candidates[best].Key
	sel.Spec, err = b.catalog.spec(b.catalog.contracts[winner], d.Date, cutoff)
	if err != nil {
		return MainSelection{}, nil, &ContractError{Key: winner, Date: d.Date, Err: err}
	}
	return sel, rows, nil
}

package index

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MissingMinutes 按外部已核实且严格升序的分钟标签找未取得有效点位的时刻。
// 仅核对标签与点位，缓存状态、来源失败和截断仍需结合原结果单独判断。
// 标签不能确定日期时返回 ErrTimeUncertain，不将未确定的行对齐到收包日。
func MissingMinutes(q QuoteRequest, result model.Result[IntradayPoint], expected []model.Instant) ([]model.Instant, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	if len(expected) == 0 {
		return nil, model.ErrInvalidRequest
	}
	for i, t := range expected {
		if t.Time().IsZero() || t.Time().Second() != 0 || t.Time().Nanosecond() != 0 || i > 0 && !t.Time().After(expected[i-1].Time()) {
			return nil, model.ErrInvalidTime
		}
	}
	if err := result.Validate(); err != nil {
		return nil, err
	}
	seen := map[time.Time]bool{}
	for _, rec := range result.Records {
		v := rec.Value
		if q != v.QuoteRequest || v.Zone != "Asia/Shanghai" {
			return nil, model.ErrInvalidResult
		}
		if _, err := v.AgeAt(v.Received.Time()); err != nil && err != model.ErrNotCovered {
			return nil, err
		}
		at := v.At.Time()
		loc, err := time.LoadLocation(v.Zone)
		if err != nil {
			return nil, err
		}
		if at.In(loc).Format("1504") != v.Clock || at.Second() != 0 || at.Nanosecond() != 0 {
			return nil, model.ErrInvalidTime
		}
		if !includesMinute(result.Meta, v) || rec.Meta != nil && !includesMinute(*rec.Meta, v) {
			return nil, model.ErrInvalidResult
		}
		t := at.UTC()
		if _, ok := seen[t]; ok {
			return nil, guanchao.ErrKeyConflict
		}
		seen[t] = v.Price != nil && v.Price.Sign() > 0
	}
	var gaps []model.Instant
	for _, t := range expected {
		if !seen[t.Time().UTC()] {
			gaps = append(gaps, t)
		}
	}
	return gaps, nil
}

func includesMinute(meta model.Provenance, v IntradayPoint) bool {
	c := meta.Coverage
	return c.Market == v.ID.Market && (c.Dates == nil || c.Dates.Contains(v.Date)) && (c.Times == nil || c.Times.Contains(v.At.Time())) &&
		(meta.Collected == nil || !meta.Collected.Time().Before(v.At.Time()))
}

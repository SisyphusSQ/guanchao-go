package bea

import (
	"context"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Observation 是一份完整日程中对指定 UID 的观察。Event 为空仅表示未列出。
// TimeChanged 要求同一 UID 有两次明确且不同的计划时间，不能从序号或缺席推断。
type Observation struct {
	Collected   model.Instant
	Event       *Event `json:",omitempty"`
	TimeChanged bool
}

// History 按采集顺序回放不晚于截止时刻的完整快照。保留每次观察和原始序号，
// 不从当前快照推断以前何时调整、是否已经公布或缺席的原因。结果引用输入，供只读。
func History(ctx context.Context, uid string, asOf time.Time, snapshots ...model.Result[Event]) ([]Observation, error) {
	if strings.TrimSpace(uid) == "" || asOf.IsZero() {
		return nil, model.ErrInvalidRequest
	}
	var history []Observation
	var previous model.Publication
	var previousDay model.Date
	var last time.Time
	for _, snapshot := range snapshots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m := snapshot.Meta
		if m.Collected == nil {
			return nil, model.ErrInvalidResult
		}
		at := m.Collected.Time()
		if at.After(asOf) {
			continue
		}
		if !at.After(last) {
			return nil, model.ErrVersionConflict
		}
		last = at
		if err := snapshot.Err(); err != nil {
			return nil, err
		}
		if m.Source != Source || m.Method != model.MethodOnline || m.Origin != model.OriginRaw || m.Coverage != (model.Coverage{Market: "US"}) || len(snapshot.Records) == 0 {
			return nil, model.ErrInvalidResult
		}
		obs := Observation{Collected: *m.Collected}
		for _, r := range snapshot.Records {
			v := r.Value
			if meta := r.Meta; meta != nil && (meta.Source != m.Source || meta.Method != m.Method || meta.Origin != m.Origin || meta.Coverage != m.Coverage || meta.Collected == nil || !meta.Collected.Time().Equal(at)) {
				return nil, model.ErrInvalidResult
			}
			if v.ReleaseZone != zone || !v.Known.SameEvidence(model.Publication{At: m.Collected}) {
				return nil, model.ErrInvalidResult
			}
			if v.Reference != uid {
				continue
			}
			if obs.Event != nil {
				return nil, model.ErrVersionConflict
			}
			obs.Event = &v
			if v.Status == macro.Scheduled {
				days, err := v.Planned.DatesIn(zone)
				if err != nil || days.Start != days.End {
					return nil, model.ErrInvalidTime
				}
				// 日期级预告后若仅补齐同一天的具体时间，不能据此断言发生了改期。
				if previous.At != nil && v.Planned.At != nil {
					obs.TimeChanged = !v.Planned.SameEvidence(previous)
				} else {
					obs.TimeChanged = previousDay != "" && previousDay != days.Start
				}
				// 同一日退回到日期级时保留此前的确切时刻，供下一次精确预告比较。
				if previous.At == nil || v.Planned.At != nil || previousDay != days.Start {
					previous, previousDay = v.Planned, days.Start
				}
			} else if v.Status != macro.Canceled {
				return nil, model.ErrInvalidResult
			}
		}
		history = append(history, obs)
	}
	if len(history) == 0 {
		return nil, model.ErrNotCovered
	}
	return history, nil
}

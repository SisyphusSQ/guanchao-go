package ashareapi

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (v AuctionReport) point(clock string, period model.TimeRange) (AuctionPoint, error) {
	var p AuctionPoint
	layout := "15:04"
	if v.Mode == OpeningHistory {
		layout = time.TimeOnly
	}
	t, err := time.Parse(layout, clock)
	if err != nil || len(clock) != len(layout) {
		return p, model.ErrInvalidTime
	}
	p.Clock = clock
	// 阶段按标签分段。09:25 单独处理，不借用连续竞价成交。
	label := t.Format(time.TimeOnly)
	switch {
	case label < "09:15:00" || label > "09:25:00":
		return p, model.ErrInvalidTime
	case label < "09:20:00":
		p.Phase = AuctionCancelable
	case label < "09:25:00":
		p.Phase = AuctionLocked
	default:
		p.Phase = AuctionCutoff
	}
	if v.Date == "" || period.End.IsZero() {
		return p, nil
	}
	loc, err := time.LoadLocation(v.Zone)
	if err != nil {
		return p, err
	}
	local, err := time.ParseInLocation(time.DateTime, string(v.Date)+" "+label, loc)
	if err != nil || local.Before(period.Start) || local.After(period.End) || local.After(v.Received.Time()) {
		return p, model.ErrInvalidTime
	}
	at, err := model.ParseInstant(local.Format(time.RFC3339))
	if err != nil {
		return p, err
	}
	p.At = &at
	return p, nil
}

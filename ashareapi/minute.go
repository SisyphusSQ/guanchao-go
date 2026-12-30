package ashareapi

import (
	"encoding/json"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// minuteRow 仅用于 /minute 的单标的、回显代码产品。time 是 HHMM，
// days=1 可以没有业务日，不能借用接收日期。各品种的量额口径单独处理。
type minuteRow struct {
	Code, Time            string
	Date                  model.Date
	Price, Volume, Amount json.RawMessage
	issue                 *model.QueryError
}

func minuteRows(data json.RawMessage, code string, days int, received time.Time, zone string) ([]minuteRow, error) {
	var raw []json.RawMessage
	if json.Unmarshal(data, &raw) != nil || raw == nil {
		return nil, model.ErrProtocol
	}
	type key struct {
		day   model.Date
		clock string
	}
	seen := make(map[key]int)
	dates := make(map[model.Date]bool)
	rows := make([]minuteRow, len(raw))
	for i, b := range raw {
		r := &rows[i]
		if json.Unmarshal(b, r) != nil || r.Code != code || len(r.Time) != 4 {
			r.issue = model.NewError(model.ErrProtocol, nil)
			continue
		}
		if r.Date != "" {
			at, err := minuteLabel(r.Date, r.Time, zone)
			if err != nil || at.After(received) {
				r.issue = model.NewError(model.ErrData, model.ErrInvalidTime)
				continue
			}
		} else if days == 5 {
			r.issue = model.NewError(model.ErrNotCovered, model.ErrTimeUncertain)
			continue
		} else if _, err := time.Parse("1504", r.Time); err != nil {
			r.issue = model.NewError(model.ErrData, model.ErrInvalidTime)
			continue
		}
		dates[r.Date] = true
		if len(dates) > days {
			return nil, model.ErrProtocol
		}
		k := key{r.Date, r.Time}
		if j, ok := seen[k]; ok {
			r.issue = model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			rows[j].issue = r.issue
		}
		seen[k] = i
	}
	return rows, nil
}

func minuteLabel(d model.Date, clock, zone string) (time.Time, error) {
	if d == "" {
		return time.Time{}, model.ErrTimeUncertain
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	at, err := time.ParseInLocation("2006-01-02 1504", string(d)+" "+clock, loc)
	if err != nil {
		return time.Time{}, model.ErrInvalidTime
	}
	return at, nil
}

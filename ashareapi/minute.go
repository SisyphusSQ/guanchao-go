package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// minuteRow 仅用于 /minute 的单标的、回显代码产品。time 是 HHMM，
// days=1 可以没有业务日，不能借用接收日期。各品种的量额口径单独处理。
// Amount 只保留原数，15:30 末点的当日累计说明不外推到其他分钟。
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

const minuteZone = "Asia/Shanghai"

// 各产品独立选用权限、要求的列和单位证据。仅共用 /minute 的信封、时间和逐行缺口。
type minuteRequest struct {
	code   string
	days   int
	id     *model.InstrumentID
	amount bool
	basis  string
	reason error
}

type observedMinute struct {
	delivery              AccountDelivery
	code, clock           string
	day                   model.Date
	price, volume, amount *model.Decimal
}

func readMinutes[T any](ctx context.Context, a *account, q minuteRequest, cursor string, convert func(observedMinute) T) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionMinute, Coverage: model.Coverage{Market: model.MarketCN}}
	code := q.code
	raw, err := a.read(ctx, "minute", url.Values{"code": {code}, "days": {strconv.Itoa(q.days)}})
	if errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrRateLimited) {
		out.Completeness = model.NotCovered
		return page, nil
	}
	if err != nil {
		return page, err
	}

	rows, err := minuteRows(raw.Data, code, q.days, raw.Received.Time(), minuteZone)
	if err != nil {
		return page, raw.rejected(err)
	}
	out.Meta.Collected = &raw.Received
	fail := func(object string, cov model.Coverage, err *model.QueryError) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Coverage: cov, Instrument: q.id, Err: err})
	}
	if raw.limited() {
		fail("availability", out.Meta.Coverage, model.NewError(model.ErrRateLimited, nil))
	}
	if len(rows) == 0 {
		out.Completeness = model.NotCovered
		if len(out.Failures) > 0 {
			out.Completeness = model.Failed
		}
		return page, nil
	}
	if raw.ServiceStale || raw.Degraded {
		fail("cache", out.Meta.Coverage, model.NewError(model.ErrNotCovered, nil))
	}
	fail("minute_coverage", out.Meta.Coverage, model.NewError(model.ErrNotCovered, nil))
	fail(q.basis, out.Meta.Coverage, model.NewError(model.ErrNotCovered, q.reason))
	undated := false
	for i, r := range rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[T]{}, raw.rejected(err)
		}
		pos := "row." + strconv.Itoa(i+1)
		if r.issue != nil {
			fail(pos, out.Meta.Coverage, r.issue)
			continue
		}
		v := observedMinute{delivery: raw.AccountDelivery, code: r.Code, day: r.Date, clock: r.Time}
		meta := out.Meta
		if r.Date != "" {
			meta.Coverage.Dates = &model.DateRange{Start: r.Date, End: r.Date}
		} else {
			undated = true
		}
		for _, field := range []struct {
			name string
			data []byte
			dst  **model.Decimal
		}{
			{"price", r.Price, &v.price}, {"volume", r.Volume, &v.volume}, {"amount", r.Amount, &v.amount},
		} {
			if field.name == "amount" && !q.amount {
				continue
			}
			n, e := rawNumber(field.data)
			if n != nil && (n.Sign() < 0 || field.name == "price" && n.Sign() == 0) {
				e = model.NewError(model.ErrData, model.ErrInvalidValue)
			}
			if e != nil {
				fail(pos+"."+field.name, meta.Coverage, e)
				continue
			}
			*field.dst = n
		}
		if v.price != nil || v.volume != nil || v.amount != nil {
			out.Records = append(out.Records, model.Record[T]{Value: convert(v), Meta: &meta})
		}
	}
	if undated {
		fail("date", out.Meta.Coverage, model.NewError(model.ErrNotCovered, model.ErrTimeUncertain))
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

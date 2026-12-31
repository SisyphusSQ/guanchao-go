package indicator

import (
	"context"
	"math/big"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 每个交易进度各存一份连续开市日的累计量。中断后重新积累，不能跳过缺日向前凑数。
type baseline struct {
	lastDay int
	history []*big.Rat
	sum     big.Rat
}

func (b *baseline) ratio(day, n int, total *big.Rat) Value {
	if day != b.lastDay+1 {
		b.history = b.history[:0]
		b.sum.SetInt64(0)
	}
	b.lastDay = day
	var result Value
	switch {
	case day < n:
		result.Missing = Warmup
	case len(b.history) < n:
		result.Missing = NoBaseline
	case b.sum.Sign() == 0:
		result.Missing = ZeroDenominator
	default:
		r := new(big.Rat).Mul(total, big.NewRat(int64(n), 1))
		v, _ := r.Quo(r, &b.sum).Float64()
		result = number(v)
	}
	if len(b.history) == n {
		b.sum.Sub(&b.sum, b.history[0])
		b.history = b.history[1:]
	}
	b.sum.Add(&b.sum, total)
	b.history = append(b.history, new(big.Rat).Set(total))
	return result
}

// VolumeRatio 比较本日截至每根分钟线结束的累计股数与此前 days 个开市日
// 同一累计交易时长的均量。cal 只读本地场次。午休不计时，缺段后当天不再计算。
func VolumeRatio(ctx context.Context, bars []stock.Bar, days int, cal *calendar.Calendar, asOf time.Time) (Line, error) {
	if err := ctx.Err(); err != nil {
		return Line{}, err
	}
	if days < 1 || cal == nil || asOf.IsZero() {
		return Line{}, model.ErrInvalidRequest
	}
	if err := checkBars(bars); err != nil {
		return Line{}, err
	}
	if len(bars) == 0 {
		return newLine(bars, model.UnitRatio, ""), nil
	}
	info := cal.Info()
	w := width(bars[0].Period)
	if w == 0 || bars[0].ID.Market != info.Market || bars[0].ID.Venue != info.Venue {
		return Line{}, model.ErrInvalidRequest
	}
	dates := model.DateRange{Start: bars[0].Date, End: bars[len(bars)-1].Date}
	open, err := cal.TradingDays(ctx, dates, asOf)
	if err != nil {
		return Line{}, err
	}
	line := newLine(bars, model.UnitRatio, "")
	past := make(map[time.Duration]*baseline)
	i := 0
	for day, record := range open.Records {
		d := record.Value
		var total big.Rat
		var prior, elapsed time.Duration
		session := 0
		complete := true
		for i < len(bars) && bars[i].Date == d.Date {
			if err := ctx.Err(); err != nil {
				return Line{}, err
			}
			b := &bars[i]
			t := b.Window.Times
			if len(d.Sessions) == 0 {
				return Line{}, calendar.ErrSessions
			}
			for session < len(d.Sessions) && !t.Start.Before(d.Sessions[session].Period.End) {
				s := d.Sessions[session].Period
				prior += s.End.Sub(s.Start)
				session++
			}
			if session == len(d.Sessions) {
				return Line{}, invalidRow(i, stock.ErrBarAlignment)
			}
			s := d.Sessions[session].Period
			offset := t.Start.Sub(s.Start)
			if offset < 0 || offset%w != 0 || t.End.After(s.End) || b.Window.Short && !t.End.Equal(s.End) {
				return Line{}, invalidRow(i, stock.ErrBarAlignment)
			}
			v := b.Volume.Normalized
			if v.Number != nil && (v.Validate() != nil || v.Unit != model.UnitShare || v.Number.Sign() < 0) {
				return Line{}, invalidRow(i, model.ErrInvalidValue)
			}
			complete = complete && prior+offset == elapsed && v.Number != nil && !b.Incomplete && b.Status == stock.Final && !t.End.After(asOf)
			elapsed = prior + t.End.Sub(s.Start)
			if complete {
				total.Add(&total, v.Number.Rat())
				if past[elapsed] == nil {
					past[elapsed] = &baseline{}
				}
				line.Values[i] = past[elapsed].ratio(day, days, &total)
			} else {
				line.Values[i].Missing = Gap
			}
			i++
		}
	}
	if i != len(bars) {
		return Line{}, invalidRow(i, stock.ErrBarAlignment)
	}
	return line, nil
}

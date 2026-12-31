package stock

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (b *barReader) emit(target slot, clipped bool, inputs []slot) {
	out := Bar{Window: target.Window, Period: b.q.Period, Incomplete: clipped, InProgress: !target.closed}
	native := b.q.Period == b.out.From
	if !native && target.Times != nil {
		inputs = nil
		width := b.out.From.width()
		// 只在同一场次内切分目标窗口，不能从午休前延续到午休后。
		for t := target.Times.Start; t.Before(target.Times.End) && t.Before(b.q.AsOf); {
			end := t.Add(width)
			if target.Times.End.Before(end) {
				end = target.Times.End
			}
			inputs = append(inputs, minuteSlot(target.Dates, t, end, width, b.q.AsOf))
			t = end
		}
	}
	var meta *model.Provenance
	var foldErr error
	gaps := len(b.out.Gaps)
	for _, s := range inputs {
		r, v, ok := b.take(s)
		if foldErr != nil {
			continue
		}
		if !ok {
			continue
		}
		if native {
			out.DailyBar = v
			out.Label, out.At = r.Value.Label, copyOf(r.Value.At)
			meta = r.Meta
		} else if foldErr = out.fold(v); foldErr != nil {
			b.gap(out.Period, out.Window, foldErr)
			continue
		}
		out.Inputs = append(out.Inputs, r)
		out.Count++
	}
	if out.Count == 0 || foldErr != nil {
		return
	}
	if !native {
		out.Label = EndLabel
		out.Date = target.last
		if target.Times != nil {
			at, err := model.ParseInstant(target.Times.End.Format(time.RFC3339Nano))
			if err != nil {
				b.gap(out.Period, out.Window, err)
				return
			}
			out.At = &at
		}
	}
	out.Incomplete = out.Incomplete || len(b.out.Gaps) > gaps
	if out.InProgress || out.Incomplete {
		out.Status = Provisional
	}
	b.out.Result.Records = append(b.out.Result.Records, model.Record[Bar]{Value: out, Meta: meta})
}

// 合成的 Source 与 Normalized 都是本地结果，不能将多条来源的原始单位附在加总值上。
func derived(v model.Value) model.Conversion {
	source := v
	source.Number = copyOf(v.Number)
	return model.Conversion{Source: source, Normalized: v}
}

func (out *Bar) fold(v DailyBar) error {
	if out.Count == 0 {
		out.DailyBar = DailyBar{ID: v.ID, Basis: v.Basis, Version: v.Version, Status: v.Status,
			Open: derived(v.Open.Normalized), High: derived(v.High.Normalized), Low: derived(v.Low.Normalized), Close: derived(v.Close.Normalized),
			Volume: derived(v.Volume.Normalized), Amount: derived(v.Amount.Normalized)}
		return nil
	}
	if out.Open.Normalized.Currency != v.Open.Normalized.Currency || out.Version != v.Version {
		return ErrBarTerms
	}
	if v.High.Normalized.Number.Cmp(*out.High.Normalized.Number) > 0 {
		out.High = derived(v.High.Normalized)
	}
	if v.Low.Normalized.Number.Cmp(*out.Low.Normalized.Number) < 0 {
		out.Low = derived(v.Low.Normalized)
	}
	out.Close = derived(v.Close.Normalized)
	volume, err := out.Volume.Normalized.Number.Add(*v.Volume.Normalized.Number)
	if err != nil {
		return err
	}
	amount, err := out.Amount.Normalized.Number.Add(*v.Amount.Normalized.Number)
	if err != nil {
		return err
	}
	out.Volume = derived(model.Value{Number: &volume, Unit: model.UnitShare})
	out.Amount = derived(model.Value{Number: &amount, Unit: model.UnitCurrency, Currency: v.Amount.Normalized.Currency})
	if v.Status != Final {
		out.Status = Provisional
	}
	return nil
}

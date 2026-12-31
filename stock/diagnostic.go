package stock

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// FieldName 只提供失败字段的公开名称。
func (e *FieldError) FieldName() string { return e.Field }

// FieldName 只提供失败字段的公开名称。
func (e *QuoteFieldError) FieldName() string { return e.Field }

func barQuality(version string, status BarStatus) guanchao.RecordQuality {
	q := guanchao.RecordQuality{Version: version}
	if status == Final || status == Provisional {
		final := status == Final
		q.Final = &final
	}
	return q
}

func noteMissing(q *guanchao.RecordQuality, name string, v model.Value) {
	if v.Missing != "" {
		q.Missing = append(q.Missing, name)
	}
}

// RecordQuality 报告原始日线声明的版本、定稿状态和显式缺报。
func (b DailyInput) RecordQuality() guanchao.RecordQuality {
	q := barQuality(b.Version, b.Status)
	noteMissing(&q, "open", b.Open)
	noteMissing(&q, "high", b.High)
	noteMissing(&q, "low", b.Low)
	noteMissing(&q, "close", b.Close)
	noteMissing(&q, "volume", b.Volume)
	noteMissing(&q, "amount", b.Amount)
	if b.Turnover != nil {
		noteMissing(&q, "turnover", *b.Turnover)
	}
	return q
}

// RecordQuality 从归一前的原报字段提取缺数证据。
func (b DailyBar) RecordQuality() guanchao.RecordQuality {
	raw := DailyInput{Version: b.Version, Status: b.Status, Open: b.Open.Source, High: b.High.Source, Low: b.Low.Source, Close: b.Close.Source, Volume: b.Volume.Source, Amount: b.Amount.Source}
	if b.Turnover != nil {
		raw.Turnover = &b.Turnover.Source
	}
	return raw.RecordQuality()
}

// RecordQuality 只报告快照明示的缺数。没有提供的可选列不能认作缺报或零。
func (v Quote) RecordQuality() guanchao.RecordQuality {
	q := guanchao.RecordQuality{Version: v.Version}
	f := v.Fields
	for _, col := range []struct {
		name  string
		value *model.Conversion
	}{
		{"last", f.Last}, {"previous_close", f.PreviousClose}, {"open", f.Open}, {"high", f.High}, {"low", f.Low}, {"change", f.Change}, {"change_rate", f.ChangeRate}, {"volume", f.Volume}, {"amount", f.Amount}, {"turnover", f.Turnover}, {"upper_limit", f.UpperLimit}, {"lower_limit", f.LowerLimit}, {"pe_ttm", f.PETTM}, {"pb", f.PB},
	} {
		if col.value != nil {
			noteMissing(&q, col.name, col.value.Source)
		}
	}
	return q
}

package derivative

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// MetalState 保留已确认的状态。缺文件、空价格、不明场次都不能推断为无成交。
type MetalState string

const (
	MetalTraded   MetalState = "成交"
	MetalNoTrades MetalState = "无成交"
	MetalClosed   MetalState = "停市"
)

var (
	// ErrMetalQuote 表示没有可用表行，或成交行缺少开高低收中的至少一项。
	ErrMetalQuote = fmt.Errorf("metal price unavailable: %w", model.ErrNotCovered)
	// ErrMetalTurnover 表示成交行缺少成交量或成交额。
	ErrMetalTurnover = fmt.Errorf("metal turnover unavailable: %w", model.ErrNotCovered)
)

// MetalQuote 保留已选版本、来源行、原始单位与归一化结果。Amount 为人民币元。
// Prices 使用每 PriceWeight 的报价，PerGram 只按克换算。Grams 保留原统计口径。
// Time 与 Period 仅在原表具有可核对的时刻时填写。
type MetalQuote struct {
	MetalReport
	RawCode         string
	Row             int
	Time            *model.TradingTime `json:",omitempty"`
	Period          *calendar.Session  `json:",omitempty"`
	Currency        model.Currency
	PriceWeight     MetalUnit
	Prices, PerGram MetalPrices
	VolumeUnit      MetalUnit
	Volume, Amount  *model.Decimal
	GramsPerLot     model.Decimal
	Grams           *model.Decimal
}

// MetalBar 是一个具体贵金属品种的整日或场次行情。仅日历确认停市时允许 Quote 为 nil。
type MetalBar struct {
	Date            model.Date
	Session         MetalSession
	Spec            Specification
	CalendarSource  string
	CalendarVersion string
	Reason          string
	State           MetalState
	Quote           *MetalQuote
}

func (s MetalSession) includes(k calendar.SessionKind) bool {
	return s == MetalDaily || s == MetalDay && k == calendar.Continuous || s == MetalNight && k == Night
}

func (s MetalSession) end(d calendar.Day) (time.Time, error) {
	for i := len(d.Sessions) - 1; i >= 0; i-- {
		if s.includes(d.Sessions[i].Kind) {
			return d.Sessions[i].Period.End, nil
		}
	}
	return time.Time{}, calendar.ErrSessions
}

func (b *Metals) checkSession(ctx context.Context, bar *MetalBar, d calendar.Day, raw string, asOf time.Time) error {
	q := bar.Quote
	end, err := bar.Session.end(d)
	if err != nil {
		return err
	}
	if asOf.Before(end) {
		return ErrMetalQuote
	}
	if q.Published.At != nil {
		if q.Published.At.Time().Before(end) {
			return model.ErrInvalidTime
		}
	} else {
		last, err := model.DateAt(end, q.Published.Zone)
		if err != nil {
			return err
		}
		if q.Published.Day < last {
			return model.ErrInvalidTime
		}
	}
	if raw == "" {
		if bar.Session != MetalDaily && bar.State == MetalTraded {
			return model.ErrTimeUncertain
		}
		return nil
	}
	at, err := model.ParseInstant(raw)
	if err != nil {
		return err
	}
	hit, err := b.catalog.Session(ctx, SessionQuery{Key: bar.Spec.Key, At: at, AsOf: asOf})
	if err != nil {
		return err
	}
	if hit.Time.TradingDay != bar.Date || !bar.Session.includes(hit.Period.Kind) {
		return calendar.ErrConflict
	}
	q.Time, q.Period = &hit.Time, &hit.Period
	return nil
}

func (q *MetalQuote) units(rule Rule, cells []table.Cell) (int, error) {
	q.Currency = model.Currency(cells[3].Text)
	q.PriceWeight = MetalUnit(cells[4].Text)
	q.VolumeUnit = MetalUnit(cells[11].Text)
	if q.Currency.Validate() != nil {
		return cells[3].Column, model.ErrInvalidCurrency
	}
	if q.Currency != model.CurrencyCNY || q.Currency != rule.Currency {
		return cells[3].Column, model.ErrUnitMismatch
	}
	if !q.PriceWeight.weight() {
		return cells[4].Column, ErrMetalWeight
	}
	if rule.PriceUnit != "元/"+string(q.PriceWeight) {
		return cells[4].Column, model.ErrUnitMismatch
	}
	if !q.VolumeUnit.weight() && q.VolumeUnit != MetalLot {
		return cells[11].Column, ErrMetalWeight
	}
	var err error
	q.GramsPerLot, err = rule.gramsPerLot()
	return 0, err
}

func (q *MetalQuote) numbers(cells []table.Cell) (int, error) {
	p := &q.Prices
	for _, f := range []struct {
		col int
		dst **model.Decimal
	}{
		{5, &p.Open}, {6, &p.High}, {7, &p.Low}, {8, &p.Close}, {9, &p.Settlement}, {10, &q.Volume}, {12, &q.Amount},
	} {
		cell := cells[f.col]
		raw := numberText(cell)
		if raw == "" || raw == "-" || raw == "--" {
			continue
		}
		v, err := model.ParseDecimal(raw)
		if err != nil {
			return cell.Column, model.NewError(model.ErrParse, err)
		}
		if v.Sign() < 0 {
			return cell.Column, model.ErrInvalidValue
		}
		*f.dst = &v
	}
	for _, n := range []*model.Decimal{p.Open, p.High, p.Low, p.Close} {
		if n != nil && (p.Low != nil && n.Cmp(*p.Low) < 0 || p.High != nil && n.Cmp(*p.High) > 0) {
			return 0, model.ErrInvalidValue
		}
	}
	per, err := p.perGram(q.PriceWeight)
	if err != nil {
		return 0, err
	}
	q.PerGram = per
	if q.Volume != nil {
		var grams model.Decimal
		if q.VolumeUnit == MetalLot {
			if !q.Volume.Rat().IsInt() {
				return cells[10].Column, model.ErrInvalidValue
			}
			grams, err = q.Volume.Mul(q.GramsPerLot)
		} else {
			grams, err = q.VolumeUnit.grams(*q.Volume)
		}
		if err != nil {
			return cells[10].Column, err
		}
		q.Grams = &grams
	}
	return 0, nil
}

func (bar MetalBar) checkState() error {
	q := bar.Quote
	p := q.Prices
	if bar.State == MetalTraded {
		if q.Volume != nil && q.Volume.Sign() == 0 {
			return model.ErrInvalidValue
		}
		return nil
	}
	if p.Open != nil || p.High != nil || p.Low != nil || p.Close != nil || q.Amount != nil && q.Amount.Sign() != 0 || q.Volume != nil && q.Volume.Sign() != 0 {
		return model.ErrInvalidValue
	}
	return nil
}

func (bar MetalBar) missing() error {
	q := bar.Quote
	if q == nil {
		return nil
	}
	var problems []error
	if q.Excerpt {
		problems = append(problems, ErrReportExcerpt)
	}
	if bar.State == MetalTraded {
		p := q.Prices
		if p.Open == nil || p.High == nil || p.Low == nil || p.Close == nil {
			problems = append(problems, ErrMetalQuote)
		}
		if q.Volume == nil || q.Amount == nil {
			problems = append(problems, ErrMetalTurnover)
		}
		if q.VolumeBasis == "" && (q.Volume != nil || q.Amount != nil) {
			problems = append(problems, ErrCountingMissing)
		}
	}
	return errors.Join(problems...)
}

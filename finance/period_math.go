package finance

import (
	"context"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 缓存只在一次查询内复用，证券、口径、科目和截止时间固定。
type periodCalculation struct {
	ctx    context.Context
	book   *Book
	query  PeriodQuery
	tables map[model.DateRange]Statement
}

func (c *periodCalculation) input(f fiscalQuarter, column Column) (PeriodAmount, error) {
	k := c.query.Report
	k.Period = f.cumulative()
	a := c.query.Account
	fail := func(err error) (PeriodAmount, error) {
		return PeriodAmount{}, &InputError{Report: k, Account: a, Column: column, cause: err}
	}
	s, ok := c.tables[k.Period]
	if !ok {
		if k.Period.Validate() != nil {
			return fail(ErrIncomparable)
		}
		r, err := c.book.Statement(c.ctx, FilingQuery{Report: k, Kind: a.Kind(), AsOf: c.query.AsOf})
		if len(r.Records) == 0 {
			if err == nil {
				err = model.ErrNotCovered
			}
			return fail(err)
		}
		// 其他科目有异常时按目标字段单独判断，不能把未用的字段当成输入。
		s = r.Records[0].Value
		c.tables[k.Period] = s
	}
	item, err := s.Find(a, column)
	if err != nil {
		return fail(err)
	}
	if column == SingleQuarter && item.Period != f.single() {
		return fail(ErrIncomparable)
	}
	if item.Amount == nil {
		gap := ColumnGap{Filing: s.Filing.clone(), Item: item}
		return PeriodAmount{Gaps: []ColumnGap{gap}}, &InputError{Report: k, Account: a, Column: column, Absence: item.Source.Absence, cause: ErrMissingAmount}
	}
	term := inputTerm(s.Filing, item, 1)
	return PeriodAmount{Period: item.Period, Currency: k.Currency, Number: *term.Item.Amount.Normalized.Number, Formula: string(column),
		Inputs: []Term{term}}, nil
}

func inputTerm(f Filing, item Item, sign int) Term {
	// 多个指标会引用同一行，输出的原值与归一值不得共享可改指针。
	if item.Amount != nil {
		c := *item.Amount
		raw, n := *c.Source.Number, *c.Normalized.Number
		c.Source.Number, c.Normalized.Number = &raw, &n
		item.Amount = &c
	}
	return Term{Filing: f.clone(), Item: item, Sign: sign}
}

func combine(period model.DateRange, formula string, left, right PeriodAmount, subtract bool) (PeriodAmount, error) {
	if left.Currency != right.Currency {
		return PeriodAmount{}, ErrIncomparable
	}
	var n model.Decimal
	var err error
	if subtract {
		n, err = left.Number.Sub(right.Number)
	} else {
		n, err = left.Number.Add(right.Number)
	}
	if err != nil {
		return PeriodAmount{}, err
	}
	out := PeriodAmount{Period: period, Currency: left.Currency, Formula: formula, Number: n, Inputs: make([]Term, 0, len(left.Inputs)+len(right.Inputs))}
	out.Gaps = append(out.Gaps, left.Gaps...)
	out.Gaps = append(out.Gaps, right.Gaps...)
	out.Inputs = append(out.Inputs, left.Inputs...)
	for _, v := range right.Inputs {
		if subtract {
			v.Sign = -v.Sign
		}
		out.Inputs = append(out.Inputs, v)
	}
	return out, nil
}

// 优先使用声明列。原列缺数时只允许另一条有完整依据的精确公式，
// 不掩盖“不适用”、金额异常、字段冲突、错期或整份报告不可得。
func (c *periodCalculation) valueOrDerive(f fiscalQuarter, col Column, derive func() (PeriodAmount, error)) (PeriodAmount, error) {
	direct, err := c.input(f, col)
	if errors.Is(err, ErrMissingLine) {
		return derive()
	}
	if len(direct.Gaps) == 0 || direct.Gaps[0].Item.Source.Absence == NotApplicable {
		return direct, err
	}
	value, other := derive()
	if other != nil {
		return PeriodAmount{}, errors.Join(err, other)
	}
	value.Gaps = append(value.Gaps, direct.Gaps...)
	return value, nil
}

// 当报表只披露单季列时，必须逐季连续回到年初或已有的同年累计列。
func (c *periodCalculation) ytd(f fiscalQuarter) (PeriodAmount, error) {
	return c.valueOrDerive(f, Current, func() (PeriodAmount, error) {
		single, err := c.input(f, SingleQuarter)
		if err != nil || f.number == 1 {
			return single, err
		}
		prev, err := c.ytd(f.previous())
		if err != nil {
			return PeriodAmount{}, err
		}
		return combine(f.cumulative(), "prior_ytd + quarter", prev, single, false)
	})
}

func (c *periodCalculation) quarter(f fiscalQuarter) (PeriodAmount, error) {
	return c.valueOrDerive(f, SingleQuarter, func() (PeriodAmount, error) {
		current, err := c.input(f, Current)
		if err != nil || f.number == 1 {
			return current, err
		}
		previous, err := c.ytd(f.previous())
		if err != nil {
			return PeriodAmount{}, err
		}
		return combine(f.single(), "ytd - prior_ytd", current, previous, true)
	})
}

func (c *periodCalculation) trailing(f fiscalQuarter) (PeriodAmount, error) {
	// 不能只靠年度合计和两个同期数推测中间没有季度缺口。
	var quarters [4]fiscalQuarter
	for i := 3; i >= 0; i-- {
		quarters[i] = f
		f = f.previous()
	}
	var sum PeriodAmount
	for i, q := range quarters {
		v, err := c.quarter(q)
		if err != nil {
			return PeriodAmount{}, err
		}
		if i == 0 {
			sum = v
			continue
		}
		sum, err = combine(model.DateRange{Start: sum.Period.Start, End: v.Period.End}, "sum(quarters)", sum, v, false)
		if err != nil {
			return PeriodAmount{}, err
		}
	}
	return sum, nil
}

func (c *periodCalculation) basis(f fiscalQuarter, m PeriodMetric) (PeriodAmount, error) {
	switch c.query.Account.Nature() {
	case Closing:
		if m == Reported || m == YoY || m == QoQ {
			return c.input(f, Current)
		}
		return PeriodAmount{}, ErrNonAdditive
	case Opening:
		if m == Reported {
			return c.input(f, Current)
		}
		return PeriodAmount{}, ErrNonAdditive
	}
	switch m {
	case Reported:
		return c.input(f, Current)
	case YearToDate, YTDYoY:
		return c.ytd(f)
	case Quarter, YoY, QoQ:
		return c.quarter(f)
	case TTM:
		return c.trailing(f)
	default:
		return PeriodAmount{}, model.ErrInvalidRequest
	}
}

func (c *periodCalculation) measure(f fiscalQuarter, m PeriodMetric) (PeriodMeasure, error) {
	out := PeriodMeasure{Report: c.query.Report, AsOf: c.query.AsOf, Account: c.query.Account, Metric: m}
	cur, err := c.basis(f, m)
	if err != nil {
		return out, err
	}
	out.Current = cur
	switch m {
	case YoY, YTDYoY:
		f = f.priorYear()
	case QoQ:
		f = f.previous()
	default:
		return out, nil
	}
	out.RateFormula = "(current - base) / base"
	out.RateScale, out.RateRounding = 8, model.RoundHalfEven
	past, err := c.basis(f, m)
	if err != nil {
		return out, err
	}
	out.Base = &past
	diff, err := cur.Number.Sub(past.Number)
	if err != nil {
		return out, err
	}
	out.Change = &diff
	switch past.Number.Sign() {
	case -1:
		return out, ErrNegativeBase
	case 0:
		return out, model.ErrDivisionByZero
	}
	ratio, err := diff.Quo(past.Number, out.RateScale, out.RateRounding)
	if err != nil {
		return out, err
	}
	out.Rate = &ratio
	return out, nil
}

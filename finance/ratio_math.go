package finance

import (
	"context"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type ratioCalculation struct {
	ctx    context.Context
	query  RatioQuery
	book   *Book
	tables map[Kind]Statement
}

func (c *ratioCalculation) statement(kind Kind) (Statement, error) {
	if s, ok := c.tables[kind]; ok {
		return s, nil
	}
	result, err := c.book.Statement(c.ctx, FilingQuery{Report: c.query.Report, Kind: kind, AsOf: c.query.AsOf})
	if len(result.Records) == 0 {
		if err == nil {
			err = model.ErrNotCovered
		}
		return Statement{}, err
	}
	// 未参与计算的列有异常时，逐一检查所需科目。
	s := result.Records[0].Value
	c.tables[kind] = s
	return s, nil
}

func (c *ratioCalculation) read(r *Ratio, a Account, column Column, sign int) (*model.Decimal, error) {
	failure := func(err error) (*model.Decimal, error) {
		return nil, &InputError{Report: r.Report, Account: a, Column: column, cause: err}
	}
	s, err := c.statement(a.Kind())
	if err != nil {
		return failure(err)
	}
	if len(r.Inputs) > 0 && s.Filing.Version != r.Inputs[0].Filing.Version {
		return failure(ErrFilingConflict)
	}
	item, err := s.Find(a, column)
	if err != nil {
		return failure(err)
	}
	if column == Comparative {
		day, err := r.Report.Period.Start.AddDays(-1)
		if err != nil || item.Period.Start != day || item.Period.End != day {
			return failure(ErrIncomparable)
		}
	}
	r.Inputs = append(r.Inputs, inputTerm(s.Filing, item, sign))
	if item.Amount == nil {
		return nil, &InputError{Report: r.Report, Account: a, Column: column, Absence: item.Source.Absence, cause: ErrMissingAmount}
	}
	n := *item.Amount.Normalized.Number
	return &n, nil
}

func (c *ratioCalculation) divide(r *Ratio, numerator, denominator Account) error {
	var err error
	r.Numerator, err = c.read(r, numerator, Current, 1)
	if err != nil {
		return err
	}
	r.Denominator, err = c.read(r, denominator, Current, 1)
	return err
}

func (c *ratioCalculation) gross(r *Ratio) error {
	revenue, err := c.read(r, Revenue, Current, 1)
	if err != nil {
		return err
	}
	r.Denominator = revenue
	cost, err := c.read(r, Cost, Current, -1)
	if err != nil {
		return err
	}
	difference, err := revenue.Sub(*cost)
	if err != nil {
		return err
	}
	r.Numerator = &difference
	return nil
}

func (c *ratioCalculation) meanROE(r *Ratio) error {
	if r.Report.Scope != Consolidated {
		return ErrIncomparable
	}
	profit, err := c.read(r, ParentProfit, Current, 1)
	if err != nil {
		return err
	}
	end, err := c.read(r, ParentEquity, Current, 1)
	if err != nil {
		return err
	}
	start, err := c.read(r, ParentEquity, Comparative, 1)
	if err != nil {
		return err
	}
	// 两边同乘 2，不在最终除法前舍入平均净资产。
	n, err := profit.Mul(model.DecimalFromInt(2))
	if err != nil {
		return err
	}
	d, err := end.Add(*start)
	if err != nil {
		return err
	}
	r.Numerator, r.Denominator = &n, &d
	return nil
}

func basisValue(v *model.Value, unit model.Unit, currency model.Currency) (*model.Value, *model.Decimal, error) {
	if v == nil {
		return nil, nil, ErrMissingBasis
	}
	converted, err := v.Convert(unit, nil)
	if err != nil {
		// 单位不能换算时仍保留合法原值，例如未给每手股数的“手”。
		if v.Validate() == nil {
			return cloneValue(v), nil, err
		}
		return nil, nil, err
	}
	if v.Currency != currency {
		return &converted.Source, nil, model.ErrInvalidCurrency
	}
	if converted.Normalized.Number == nil {
		return &converted.Source, nil, ErrMissingBasis
	}
	return &converted.Source, converted.Normalized.Number, nil
}

func (c *ratioCalculation) weighted(r *Ratio) error {
	income, err := c.statement(IncomeStatement)
	if err != nil {
		return err
	}
	f := income.Filing.clone()
	r.IncomeFiling = &f
	b := c.query.Capital
	if b == nil {
		return ErrMissingBasis
	}
	if b.Report != r.Report {
		return ErrIncomparable
	}
	visible, err := b.Published.VisibleAt(r.AsOf)
	if err != nil {
		return err
	}
	if !visible || strings.TrimSpace(b.Reference) == "" {
		return ErrMissingBasis
	}
	if b.Version != f.Version {
		return ErrFilingConflict
	}
	evidence := CapitalBasis{Report: r.Report, Version: b.Version, Published: b.Published, Reference: b.Reference}
	if b.Published.At != nil {
		at := *b.Published.At
		evidence.Published.At = &at
	}
	r.Capital = &evidence
	evidence.OrdinaryProfit, r.Numerator, err = basisValue(b.OrdinaryProfit, model.UnitCurrency, r.Report.Currency)
	var divisorErr error
	if r.Indicator == BasicEPS {
		evidence.WeightedShares, r.Denominator, divisorErr = basisValue(b.WeightedShares, model.UnitShare, "")
	} else {
		evidence.WeightedEquity, r.Denominator, divisorErr = basisValue(b.WeightedEquity, model.UnitCurrency, r.Report.Currency)
	}
	if err != nil {
		return err
	}
	return divisorErr
}

func (c *ratioCalculation) calculate(r *Ratio) error {
	var err error
	switch r.Indicator {
	case GrossMargin:
		r.Formula = "(revenue - cost) / revenue"
		err = c.gross(r)
	case NetMargin:
		r.Formula = "net_profit / revenue"
		err = c.divide(r, NetProfit, Revenue)
	case DebtRatio:
		r.Formula = "liabilities / assets"
		err = c.divide(r, Liabilities, Assets)
	case CashMargin:
		r.Formula = "operating_cash / revenue"
		err = c.divide(r, OperatingCash, Revenue)
	case CashToProfit:
		r.Formula = "operating_cash / net_profit"
		err = c.divide(r, OperatingCash, NetProfit)
	case MeanROE:
		r.Formula = "2 * parent_profit / (opening_parent_equity + closing_parent_equity)"
		err = c.meanROE(r)
	case WeightedROE:
		r.Formula = "ordinary_profit / weighted_equity"
		err = c.weighted(r)
	case BasicEPS:
		r.Formula = "ordinary_profit / weighted_shares"
		err = c.weighted(r)
	default:
		return model.ErrUnsupported
	}
	if err != nil {
		return err
	}
	switch r.Denominator.Sign() {
	case 0:
		return model.ErrDivisionByZero
	case -1:
		return ErrNegativeDenominator
	}
	result, err := r.Numerator.Quo(*r.Denominator, r.Scale, r.Rounding)
	if err != nil {
		return err
	}
	r.Value = &model.Value{Number: &result, Unit: model.UnitRatio}
	if r.Indicator == BasicEPS {
		r.Value.Unit, r.Value.Currency = model.UnitCurrency, r.Report.Currency
	}
	return nil
}

package finance

import "github.com/SisyphusSQ/guanchao-go/model"

// BalanceDifference 计算同版、同列、同一时点的资产减负债及所有者权益。
// 返回以报告币种主单位计的有符号差额，保留舍入差异，不代替专业判断。
// 任一项为空、未给出或不可比时返回错误，不能使用此时的数值。
func (s Statement) BalanceDifference(column Column) (model.Decimal, error) {
	if s.Filing.Kind != BalanceSheet || column != Current && column != Comparative {
		return model.Decimal{}, model.ErrInvalidRequest
	}
	var amounts [3]model.Decimal
	var day model.Date
	for i, a := range []Account{Assets, Liabilities, Equity} {
		item, err := s.Find(a, column)
		if err != nil {
			return model.Decimal{}, err
		}
		n, err := s.amount(item)
		if err != nil {
			return model.Decimal{}, err
		}
		if i > 0 && item.Period.End != day || item.Period.Start != item.Period.End {
			return model.Decimal{}, ErrIncomparable
		}
		day = item.Period.End
		amounts[i] = n
	}
	total, err := amounts[1].Add(amounts[2])
	if err != nil {
		return model.Decimal{}, err
	}
	return amounts[0].Sub(total)
}

func (s Statement) amount(item Item) (model.Decimal, error) {
	if item.Amount == nil || item.Amount.Normalized.Number == nil {
		return model.Decimal{}, &InputError{Report: s.Filing.Report, Account: item.Account, Column: item.Source.Column, Absence: item.Source.Absence, cause: ErrMissingAmount}
	}
	v := item.Amount.Normalized
	if v.Currency != s.Filing.Report.Currency || v.Unit != model.UnitCurrency {
		return model.Decimal{}, ErrIncomparable
	}
	return *v.Number, nil
}

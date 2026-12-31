package finance

import "github.com/SisyphusSQ/guanchao-go/v2/model"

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

// CashFlowDifference 用净增加额减经营、投资、筹资活动净额和汇率影响。
// 使用同一版的同一期间。缺少汇率调整或任一净额时不倒推，也不以零代入。
func (s Statement) CashFlowDifference(column Column) (model.Decimal, error) {
	if s.Filing.Kind != CashFlowStatement || column != Current && column != Comparative && column != SingleQuarter {
		return model.Decimal{}, model.ErrInvalidRequest
	}
	net, err := s.Find(NetCashChange, column)
	if err != nil {
		return model.Decimal{}, err
	}
	delta, err := s.amount(net)
	if err != nil {
		return model.Decimal{}, err
	}
	for _, a := range []Account{OperatingCash, InvestingCash, FinancingCash, ExchangeEffect} {
		it, err := s.Find(a, column)
		if err != nil {
			return model.Decimal{}, err
		}
		if it.Period != net.Period {
			return model.Decimal{}, ErrIncomparable
		}
		n, err := s.amount(it)
		if err != nil {
			return model.Decimal{}, err
		}
		delta, err = delta.Sub(n)
		if err != nil {
			return model.Decimal{}, err
		}
	}
	return delta, nil
}

// CashBalanceDifference 用期末现金及现金等价物减期初余额和同期间的净增加额。
// 与活动净额的核对相互独立。返回报告币种主单位差额，错误时数值不可用。
func (s Statement) CashBalanceDifference(column Column) (model.Decimal, error) {
	if s.Filing.Kind != CashFlowStatement || column != Current && column != Comparative {
		return model.Decimal{}, model.ErrInvalidRequest
	}
	net, err := s.Find(NetCashChange, column)
	if err != nil {
		return model.Decimal{}, err
	}
	change, err := s.amount(net)
	if err != nil {
		return model.Decimal{}, err
	}
	balance := func(a Account, d model.Date) (model.Decimal, error) {
		it, err := s.Find(a, column)
		if err != nil {
			return model.Decimal{}, err
		}
		if it.Period.Start != d || it.Period.End != d {
			return model.Decimal{}, ErrIncomparable
		}
		return s.amount(it)
	}
	first, err := balance(OpeningCash, net.Period.Start)
	if err != nil {
		return model.Decimal{}, err
	}
	last, err := balance(ClosingCash, net.Period.End)
	if err != nil {
		return model.Decimal{}, err
	}
	diff, err := last.Sub(first)
	if err != nil {
		return model.Decimal{}, err
	}
	return diff.Sub(change)
}

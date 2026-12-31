package equity

import (
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Bounds 保留来源给出的上下限。价格按每股计，数量、金额均为总量。
// 未设某一边界时留空，来源明示空值或占位符时保留 Value.Missing。
type Bounds struct {
	Lower *model.Value `json:",omitempty"`
	Upper *model.Value `json:",omitempty"`
}

// Proportion 保存公告比例及其分母口径。分母不明时 Denominator 留空。
type Proportion struct {
	Ratio       model.Value
	Denominator string
}

// TradeLimits 保存计划期限及数值边界，Deadline 为最后可实施日。
type TradeLimits struct {
	Start       model.Date `json:",omitempty"`
	Deadline    model.Date `json:",omitempty"`
	Price       Bounds
	Shares      Bounds
	Amount      Bounds
	Ratio       Bounds
	Denominator string `json:",omitempty"`
}

// Execution 是一笔、一段期间或自计划开始的实际成交数据。成交价与计划限价分开。
// Amount 按来源说明保留费用口径，不将已成交股数乘成交价推算成公告金额。
type Execution struct {
	Shares *model.Value `json:",omitempty"`
	Amount *model.Value `json:",omitempty"`
	Price  Bounds
	Ratios []Proportion `json:",omitempty"`
}

const (
	InProgress Stage = "in_progress" // 回购或增减持正在实施。
	Finished   Stage = "finished"    // 已披露实施结果。
)

// Trade 区分计划条款、本次执行、方案累计执行。AmountBasis 标识金额口径，例如不含交易费用。
// 计划状态不附执行量，提前终止时已经成交的部分另记一条实际进度。
type Trade struct {
	Notice
	Stage       Stage
	Method      string       `json:",omitempty"`
	Channel     string       `json:",omitempty"`
	AmountBasis string       `json:",omitempty"`
	Limits      *TradeLimits `json:",omitempty"`
	Current     *Execution   `json:",omitempty"`
	Cumulative  *Execution   `json:",omitempty"`
}

func valueCopy(v *model.Value) *model.Value {
	if v == nil {
		return nil
	}
	u := *v
	u.Number = copyOf(u.Number)
	return &u
}

func (b Bounds) clone() Bounds { return Bounds{valueCopy(b.Lower), valueCopy(b.Upper)} }

func copyRatios(ratios []Proportion) []Proportion {
	out := slices.Clone(ratios)
	for i := range out {
		out[i].Ratio.Number = copyOf(out[i].Ratio.Number)
	}
	return out
}

func (x *Execution) clone() *Execution {
	if x == nil {
		return nil
	}
	return &Execution{Shares: valueCopy(x.Shares), Amount: valueCopy(x.Amount), Price: x.Price.clone(), Ratios: copyRatios(x.Ratios)}
}

func (t Trade) clone() Trade {
	t.Disclosure = t.Disclosure.clone()
	t.Current = t.Current.clone()
	t.Cumulative = t.Cumulative.clone()
	if t.Limits != nil {
		l := *t.Limits
		l.Price, l.Shares, l.Amount, l.Ratio = l.Price.clone(), l.Shares.clone(), l.Amount.clone(), l.Ratio.clone()
		t.Limits = &l
	}
	return t
}

// 归一仅用于计算。方向与操作类型单独表达，数量不取绝对值。股数须精确到整股。
func measure(v *model.Value, unit model.Unit) (*model.Value, error) {
	if v == nil {
		return nil, nil
	}
	if unit == model.UnitShare {
		if err := checkUnit(*v); err != nil {
			return nil, err
		}
		if v.Number == nil {
			return nil, nil
		}
		if v.Number.Sign() < 0 {
			return nil, model.ErrInvalidValue
		}
		u, err := asShares(*v)
		if err != nil {
			return nil, err
		}
		return &u, nil
	}
	converted, err := v.Convert(unit, nil)
	if err != nil {
		return nil, err
	}
	u := converted.Normalized
	if u.Number == nil {
		return nil, nil
	}
	if u.Number.Sign() < 0 || unit == model.UnitRatio && u.Number.Cmp(model.DecimalFromInt(1)) > 0 {
		return nil, model.ErrInvalidValue
	}
	return &u, nil
}

func (b Bounds) validate(unit model.Unit) error {
	lo, err := measure(b.Lower, unit)
	if err != nil {
		return err
	}
	hi, err := measure(b.Upper, unit)
	if err != nil {
		return err
	}
	if lo != nil && hi != nil {
		if lo.Currency != hi.Currency {
			return model.ErrInvalidCurrency
		}
		if lo.Number.Cmp(*hi.Number) > 0 {
			return model.ErrInvalidValue
		}
	}
	return nil
}

func checkRatios(ratios []Proportion) error {
	for _, ratio := range ratios {
		if _, err := measure(&ratio.Ratio, model.UnitRatio); err != nil {
			return err
		}
	}
	return nil
}

func (l TradeLimits) validate() error {
	if l.Start != "" && l.Start.Validate() != nil || l.Deadline != "" && (l.Deadline.Validate() != nil || l.Deadline < l.Start) {
		return model.ErrInvalidTime
	}
	if err := l.Price.validate(model.UnitCurrency); err != nil {
		return err
	}
	if err := l.Shares.validate(model.UnitShare); err != nil {
		return err
	}
	if err := l.Amount.validate(model.UnitCurrency); err != nil {
		return err
	}
	return l.Ratio.validate(model.UnitRatio)
}

func (x *Execution) validate() error {
	if x == nil {
		return nil
	}
	if _, err := measure(x.Shares, model.UnitShare); err != nil {
		return err
	}
	if _, err := measure(x.Amount, model.UnitCurrency); err != nil {
		return err
	}
	if err := x.Price.validate(model.UnitCurrency); err != nil {
		return err
	}
	return checkRatios(x.Ratios)
}

func (t Trade) planned() bool {
	return t.Stage != InProgress && t.Stage != Finished && t.Stage != Implemented
}

func (t Trade) validate() error {
	if err := t.Notice.validate(); err != nil {
		return err
	}
	if t.Withdrawn {
		if t.Limits != nil || t.Current != nil || t.Cumulative != nil {
			return model.ErrInvalidRequest
		}
		return nil
	}
	switch t.Stage {
	case Proposed, Revised, Approved, Postponed, Cancelled:
		if t.Current != nil || t.Cumulative != nil || t.Cutoff != "" {
			return model.ErrInvalidRequest
		}
	case InProgress, Implemented, Finished:
	default:
		return model.ErrInvalidRequest
	}
	if t.Limits != nil {
		if err := t.Limits.validate(); err != nil {
			return err
		}
	}
	if err := t.Current.validate(); err != nil {
		return err
	}
	return t.Cumulative.validate()
}

func increase(previous, current *model.Value, unit model.Unit) (*model.Value, error) {
	a, err := measure(previous, unit)
	if err != nil || a == nil {
		return nil, err
	}
	b, err := measure(current, unit)
	if err != nil || b == nil {
		return nil, err
	}
	if a.Currency != b.Currency {
		return nil, model.ErrInvalidCurrency
	}
	n, err := b.Number.Sub(*a.Number)
	if err != nil {
		return nil, err
	}
	if n.Sign() < 0 {
		return nil, ErrPlanConflict
	}
	b.Number = &n
	return b, nil
}

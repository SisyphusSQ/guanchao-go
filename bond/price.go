package bond

import (
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// PriceKind 单独标示净价、全价和所含应计利息。
type PriceKind string

const (
	Clean   PriceKind = "clean"
	Dirty   PriceKind = "dirty"
	Accrued PriceKind = "accrued"
)

// Basis 描述同一笔报价的比较基准。Convention 记录计息、除息和结算口径标识。
// Face 是报价分母，与每张债券的票面金额可以不同。
type Basis struct {
	Key
	Date       model.Date
	Settlement model.Date
	Currency   model.Currency
	Face       model.Decimal
	Convention string
}

// Price 的 Value 为基准面值上以货币主单位表示的原值。nil 表示缺报。
type Price struct {
	Kind      PriceKind
	Basis     Basis
	Value     *model.Decimal
	Reference string
}

// PriceCheck 保留三个原始报价、按净价加应计利息得到的全价和实报减计算的差额。
type PriceCheck struct {
	Clean, Dirty, Accrued Price
	Expected, Difference  model.Decimal
}

// ErrPriceBasis 表示比较所需的口径不同或不完整，无法给出可靠结论。
var ErrPriceBasis = errors.New("incomplete or inconsistent bond price basis")

func (b Basis) valid() bool {
	return b.Key.Validate() == nil && b.Date.Validate() == nil && b.Settlement.Validate() == nil && b.Currency.Validate() == nil &&
		b.Face.Sign() > 0 && strings.TrimSpace(b.Convention) != ""
}

func (b Basis) same(v Basis) bool {
	return b.Key == v.Key && b.Date == v.Date && b.Settlement == v.Settlement && b.Currency == v.Currency &&
		b.Face.Cmp(v.Face) == 0 && b.Convention == v.Convention
}

// CheckPrices 仅做同口径等式核对。不从利率推算应计利息，不消除舍入差额。
func CheckPrices(clean, dirty, accrued Price) (PriceCheck, error) {
	if clean.Kind != Clean || dirty.Kind != Dirty || accrued.Kind != Accrued {
		return PriceCheck{}, model.ErrInvalidRequest
	}
	if !clean.Basis.valid() || !clean.Basis.same(dirty.Basis) || !clean.Basis.same(accrued.Basis) {
		return PriceCheck{}, ErrPriceBasis
	}
	if clean.Value == nil || dirty.Value == nil || accrued.Value == nil {
		return PriceCheck{}, model.ErrNotCovered
	}
	expected, err := clean.Value.Add(*accrued.Value)
	if err != nil {
		return PriceCheck{}, err
	}
	diff, err := dirty.Value.Sub(expected)
	if err != nil {
		return PriceCheck{}, err
	}
	clean.Value, dirty.Value, accrued.Value = clone(clean.Value), clone(dirty.Value), clone(accrued.Value)
	return PriceCheck{Clean: clean, Dirty: dirty, Accrued: accrued, Expected: expected, Difference: diff}, nil
}

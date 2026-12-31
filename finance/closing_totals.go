package finance

import (
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ClosingTotals 是一版同日有效的公司总股本和报价类别股数。
// 调用方须核实实际余额及所属版本，不能用计划数或其他日期快照填入。
// Reference 定位原始披露及类别依据。两列各自保留股或万股。
type ClosingTotals struct {
	ID         model.InstrumentID
	Date       model.Date
	Class      equity.ShareClass
	Total      model.Value
	ClassTotal model.Value
	Published  model.Publication
	Version    string
	Reference  string
}

// shareBasis 仅供本次计算，单位为股。没有流通依据时 circulating 必须为 nil。
type shareBasis struct {
	total, class, circulating *model.Decimal
}

func wholeShares(v model.Value) (*model.Decimal, error) {
	c, err := v.Convert(model.UnitShare, nil)
	if err != nil {
		return nil, err
	}
	if c.Normalized.Number == nil {
		return nil, model.ErrNotCovered
	}
	n, err := c.Normalized.Number.Round(0, model.RoundExact)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (r *Repricing) useTotals(t ClosingTotals) (*shareBasis, error) {
	if t.ID != r.ID {
		return nil, model.ErrInvalidInstrumentID
	}
	if t.Date != r.Date || t.Class != r.Class {
		return nil, ErrIncomparable
	}
	if strings.TrimSpace(t.Reference) == "" || strings.TrimSpace(t.Version) == "" {
		return nil, model.ErrInvalidRequest
	}
	if err := publishedBy(t.Published, r.AsOf); err != nil {
		return nil, err
	}
	if err := announcedFor(r.Date, t.Published); err != nil {
		if err == ErrPriceDate {
			return nil, ErrIncomparable
		}
		return nil, err
	}
	total, err := wholeShares(t.Total)
	if err != nil {
		return nil, err
	}
	class, err := wholeShares(t.ClassTotal)
	if err != nil {
		return nil, err
	}
	if class.Sign() <= 0 || total.Cmp(*class) < 0 {
		return nil, equity.ErrShareBalance
	}
	t.Total = *cloneValue(&t.Total)
	t.ClassTotal = *cloneValue(&t.ClassTotal)
	t.Published = clonePublication(t.Published)
	r.Totals = &t
	return &shareBasis{total: total, class: class}, nil
}

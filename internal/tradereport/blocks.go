package tradereport

import (
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Blocks 逐条核对披露。两产品都注明万股，价格和金额仅在有依据时填写单位。
func Blocks(source, endpoint string) fetcher[flow.ReportedBlock] {
	return fetch(source, endpoint, flow.ErrBlockCoverage, func(f fields, row flow.TradingRow) (flow.ReportedBlock, error) {
		b := flow.ReportedBlock{TradingRow: row}
		var err error
		if b.Buyer, err = f.text("buyer"); err != nil {
			return b, err
		}
		if b.Seller, err = f.text("seller"); err != nil {
			return b, err
		}
		if b.Price, err = f.blockMoney("price"); err != nil {
			return b, err
		}
		if b.Amount, err = f.blockMoney("amount"); err != nil {
			return b, err
		}
		if source == "asharehub" {
			if b.Price != nil {
				b.Price.Unit = model.UnitCurrency
			}
			if b.Amount != nil {
				b.Amount.Unit = model.UnitTenThousand
			}
		}
		if _, ok := f["vol"]; ok {
			quantity, err := f.number("vol")
			if err != nil {
				return b, err
			}
			b.Quantity = &model.Value{Unit: model.UnitTenThousandShares, Number: quantity}
			if quantity == nil {
				b.Quantity.Missing = model.MissingEmpty
			} else if quantity.Sign() <= 0 {
				return b, model.ErrInvalidValue
			}
		}
		if b.Price == nil && b.Amount == nil && b.Quantity == nil && b.Buyer == "" && b.Seller == "" {
			return b, model.ErrProtocol
		}
		return b, nil
	})
}

func (f fields) blockMoney(k string) (*flow.BlockMoney, error) {
	if _, ok := f[k]; !ok {
		return nil, nil
	}
	n, err := f.number(k)
	if err != nil {
		return nil, err
	}
	v := &flow.BlockMoney{Number: n}
	if n == nil {
		v.Missing = model.MissingEmpty
	} else if n.Sign() < 0 || k == "price" && n.Sign() == 0 {
		return nil, model.ErrInvalidValue
	}
	return v, nil
}

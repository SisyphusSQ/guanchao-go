package tradereport

import (
	"context"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MarginValue 仅用于已注明元、股的股票明细。偿还额与偿还量可有带符号的调整。
func MarginValue(field flow.MarginField, n *model.Decimal) (model.Value, error) {
	v := model.Value{Number: n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
	switch field {
	case flow.LendingRemaining, flow.LendingSold, flow.LendingRepaid:
		v.Unit, v.Currency = model.UnitShare, ""
	}
	if n == nil {
		v.Missing = model.MissingEmpty
	} else if n.Sign() < 0 && field != flow.LendingRepaid && field != flow.FinancingRepaid {
		return model.Value{}, model.ErrInvalidValue
	}
	return v, nil
}

// Margins 读取 QuantSonar 单日交易信息，不按名称归并未核清的多行。
func Margins(endpoint string) fetcher[flow.ReportedMargin] {
	read := fetch("quantsonar", endpoint, flow.ErrMarginCoverage, func(f fields, row flow.TradingRow) (flow.ReportedMargin, error) {
		m := flow.ReportedMargin{TradingRow: row, OriginalCode: row.Symbol, Fields: make(map[flow.MarginField]model.Value)}
		for _, p := range []struct {
			key   string
			field flow.MarginField
		}{
			{"rzye", flow.FinancingBalance}, {"rzmre", flow.FinancingBought}, {"rzche", flow.FinancingRepaid},
			{"rqyl", flow.LendingRemaining}, {"rqmcl", flow.LendingSold}, {"rqchl", flow.LendingRepaid},
			{"rqye", flow.LendingBalance}, {"rzrqye", flow.MarginBalance},
		} {
			if _, ok := f[p.key]; !ok {
				continue
			}
			n, err := f.number(p.key)
			if err != nil {
				return m, err
			}
			v, err := MarginValue(p.field, n)
			if err != nil {
				return m, err
			}
			m.Fields[p.field] = v
		}
		if len(m.Fields) == 0 {
			return m, model.ErrProtocol
		}
		return m, nil
	})
	return func(ctx context.Context, q flow.TradingDayQuery, cursor string) (gc.Page[flow.ReportedMargin], error) {
		page, err := read(ctx, q, cursor)
		r := &page.Result
		if len(r.Records) > 1 {
			r.Failures = append(r.Failures, model.Failure{Object: "trade_date", Instrument: &q.ID, Coverage: r.Meta.Coverage, Err: model.NewError(model.ErrData, gc.ErrKeyConflict)})
		}
		return page, err
	}
}

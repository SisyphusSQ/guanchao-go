package tradereport

import (
	"encoding/json"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Listings 将 l_amount 的来源定义与同一行的加减复算一并交付。
func Listings(source, endpoint string) fetcher[flow.ReportedListing] {
	return fetch(source, endpoint, flow.ErrBoardCoverage, func(f fields, row flow.TradingRow) (flow.ReportedListing, error) {
		v := flow.ReportedListing{TradingRow: row}
		var err error
		if v.Name, err = f.text("name"); err != nil {
			return v, err
		}
		if v.Reason, err = f.text("reason"); err != nil {
			return v, err
		}
		for k, dst := range map[string]**model.Decimal{"close": &v.Close, "pct_change": &v.ChangePercent, "turnover_rate": &v.TurnoverPercent} {
			if *dst, err = f.number(k); err != nil {
				return v, err
			}
		}
		for k, dst := range map[string]**model.Value{"amount": &v.Amount, "l_sell": &v.Sell, "l_buy": &v.Buy, "l_amount": &v.LAmount} {
			if *dst, err = f.money(k, k == "l_amount"); err != nil {
				return v, err
			}
		}
		v.LAmountBasis = "buy-sell"
		if source == "asharehub" {
			v.LAmountBasis = "buy+sell"
		}
		v.Computed, err = compare(v.Buy, v.Sell, v.LAmount, v.LAmountBasis == "buy+sell")
		return v, err
	})
}

// Seats 不按名称归并。只有产品给出明确字典时才解释方向与机构标签。
func Seats(source, endpoint string) fetcher[flow.ReportedSeat] {
	return fetch(source, endpoint, flow.ErrBoardCoverage, func(f fields, row flow.TradingRow) (flow.ReportedSeat, error) {
		v := flow.ReportedSeat{TradingRow: row, Kind: flow.SeatUnknown, PercentRates: source == "asharehub"}
		var err error
		if v.Name, err = f.text("exalter"); err != nil {
			return v, err
		}
		if v.Reason, err = f.text("reason"); err != nil {
			return v, err
		}
		if side := f["side"]; len(side) > 0 && string(side) != "null" {
			if side[0] == '"' {
				if v.SideCode, err = f.text("side"); err != nil {
					return v, err
				}
			} else {
				var code json.Number
				if json.Unmarshal(side, &code) != nil {
					return v, model.ErrProtocol
				}
				v.SideCode = code.String()
			}
		}
		if source == "asharehub" {
			switch v.SideCode {
			case "0":
				v.Side = flow.BuySide
			case "1":
				v.Side = flow.SellSide
			}
			if v.Name == "机构专用" {
				v.Kind = flow.Institution
			}
		}
		if strings.TrimSpace(v.Name) == "" && strings.TrimSpace(v.Reason) == "" {
			return v, model.ErrProtocol
		}
		for k, dst := range map[string]**model.Value{"buy": &v.Amounts.Buy, "sell": &v.Amounts.Sell, "net_buy": &v.Amounts.ReportedNet} {
			if *dst, err = f.money(k, k == "net_buy"); err != nil {
				return v, err
			}
		}
		if v.BuyRate, err = f.number("buy_rate"); err != nil {
			return v, err
		}
		if v.SellRate, err = f.number("sell_rate"); err != nil {
			return v, err
		}
		v.Net, err = compare(v.Amounts.Buy, v.Amounts.Sell, v.Amounts.ReportedNet, false)
		return v, err
	})
}

func compare(buy, sell, reported *model.Value, sum bool) (*model.Decimal, error) {
	if buy == nil || sell == nil || buy.Number == nil || sell.Number == nil {
		if sum && reported != nil && reported.Number != nil && reported.Number.Sign() < 0 {
			return nil, flow.ErrBoardConflict
		}
		return nil, nil
	}
	op := buy.Number.Sub
	if sum {
		op = buy.Number.Add
	}
	n, err := op(*sell.Number)
	if err != nil {
		return nil, err
	}
	if reported != nil && reported.Number != nil && n.Cmp(*reported.Number) != 0 {
		return &n, flow.ErrBoardConflict
	}
	return &n, nil
}

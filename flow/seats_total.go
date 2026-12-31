package flow

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func (s *Subtotal) add(v *model.Decimal) error {
	if v == nil {
		s.Missing++
		return nil
	}
	if s.Known == nil {
		s.Known = copyOf(v)
		return nil
	}
	n, err := s.Known.Add(*v)
	if err == nil {
		s.Known = &n
	}
	return err
}

func (t *SeatTotal) add(v Leader) error {
	t.Events++
	if err := t.TradingAmount.add(number(v.TradingAmount)); err != nil {
		return err
	}
	for _, r := range v.Reasons {
		if r.Expected.Buy == 0 || r.Expected.Sell == 0 || len(r.Gaps) > 0 {
			t.KnownDepth = false
		}
	}
	for _, s := range v.Seats {
		b, sell := number(s.Money.Buy), number(s.Money.Sell)
		t.Seats++
		if err := t.Buy.add(b); err != nil {
			return err
		}
		if err := t.Sell.add(sell); err != nil {
			return err
		}
		// 双榜席位两边各计一次。多个上榜原因重复披露同一排名也不多加。
		var buyRank, sellRank bool
		var rankedBuy, rankedSell *model.Decimal
		for _, r := range s.Ranks {
			if r.Side == BuySide {
				buyRank = true
				if r.Original.Buy != nil {
					rankedBuy = b
				}
			} else {
				sellRank = true
				if r.Original.Sell != nil {
					rankedSell = sell
				}
			}
		}
		if buyRank {
			if err := t.RankedBuy.add(rankedBuy); err != nil {
				return err
			}
		}
		if sellRank {
			if err := t.RankedSell.add(rankedSell); err != nil {
				return err
			}
		}
	}
	return nil
}

func totals(records []model.Record[Leader]) ([]SeatTotal, error) {
	type group struct {
		period   model.DateRange
		kind     BoardKind
		scope    string
		currency model.Currency
	}
	var out []SeatTotal
	index := make(map[group]int)
	for _, record := range records {
		v := record.Value
		k := v.Key
		if k.Kind == InstitutionWindow {
			continue
		}
		g := group{k.Period, k.Kind, k.Scope, k.Currency}
		i, ok := index[g]
		if !ok {
			i = len(out)
			index[g] = i
			out = append(out, SeatTotal{Period: k.Period, Board: k.Kind, Scope: k.Scope, Currency: k.Currency, KnownDepth: true})
		}
		if err := out[i].add(v); err != nil {
			return nil, err
		}
	}
	for i := range out {
		t := &out[i]
		if t.KnownDepth && t.Seats > 0 && t.Buy.Missing == 0 && t.Sell.Missing == 0 {
			net, err := t.Buy.Known.Sub(*t.Sell.Known)
			if err != nil {
				return nil, err
			}
			t.Net = &net
		}
	}
	return out, nil
}

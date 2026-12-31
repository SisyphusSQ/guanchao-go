package sector

import (
	"math/big"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/ranking"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func addAmount(dst **model.Decimal, n *model.Decimal) error {
	if n == nil {
		return nil
	}
	if *dst == nil {
		value := *n
		*dst = &value
		return nil
	}
	value, err := (*dst).Add(*n)
	if err == nil {
		*dst = &value
	}
	return err
}

func (f *FlowTotal) add(s *Sample) error {
	f.Members++
	switch {
	case s.Quote.Trading == security.Halted:
		f.Halted++
	case s.FlowErr != nil && s.Rate == nil:
		f.Neither++
	case s.FlowErr != nil:
		f.QuoteOnly++
	case s.Rate == nil:
		f.FlowOnly++
	default:
		f.Matched++
		w := s.Flow.Window
		if err := addAmount(&f.Net, &w.Net); err != nil {
			return err
		}
		if w.Turnover != nil {
			f.WithTurnover++
			return addAmount(&f.Turnover, w.Turnover)
		}
	}
	return nil
}

func (f *FlowTotal) partial() bool {
	return f.QuoteOnly+f.FlowOnly+f.Neither != 0 || f.Matched != f.WithTurnover
}

func (b *Board) count() (*big.Rat, error) {
	sum := new(big.Rat)
	var high model.Decimal
	for _, s := range b.Samples {
		if b.Flow != nil {
			if err := b.Flow.add(s); err != nil {
				return nil, err
			}
		}
		if s.Quote.Trading == security.Halted {
			b.Halted++
			continue
		}
		if s.Rate == nil {
			b.Unpriced++
			continue
		}
		sum.Add(sum, s.Rate.Rat())
		switch s.Rate.Sign() {
		case 0:
			b.Flat++
		case -1:
			b.Down++
		case 1:
			b.Up++
			if s.Rate.Cmp(high) > 0 {
				high = *s.Rate
				b.Leaders = nil
			}
			if s.Rate.Cmp(high) == 0 {
				b.Leaders = append(b.Leaders, s.ID)
			}
		}
	}
	n := b.Up + b.Flat + b.Down
	if n == 0 {
		return nil, nil
	}
	mean := sum.Quo(sum, big.NewRat(int64(n), 1))
	value, err := model.FromRat(mean, 8, model.RoundHalfAway)
	if err != nil {
		return nil, err
	}
	b.Mean = &value
	return mean, nil
}

func rankMoney(boards []*FlowTotal, union *FlowTotal, membershipKnown bool) error {
	var nets, shares []ranking.Entry
	for _, f := range append(boards, union) {
		if f.Net == nil {
			continue
		}
		eligible := membershipKnown && f != union && f.Matched == f.Members-f.Halted
		if eligible {
			nets = append(nets, ranking.Entry{Score: f.Net.Rat(), Rank: &f.NetRank})
		}
		if f.WithTurnover != f.Matched || f.Turnover.Sign() == 0 {
			continue
		}
		score := new(big.Rat).Quo(f.Net.Rat(), f.Turnover.Rat())
		value, err := model.FromRat(score, 8, model.RoundHalfAway)
		if err != nil {
			return err
		}
		f.Share = &value
		if eligible {
			shares = append(shares, ranking.Entry{Score: score, Rank: &f.ShareRank})
		}
	}
	ranking.Descending(nets)
	ranking.Descending(shares)
	return nil
}

func (d *RankingDay) calculate(funds bool) error {
	var means []ranking.Entry
	var money []*FlowTotal
	for i := range d.Boards {
		b := &d.Boards[i]
		if funds {
			b.Flow = new(FlowTotal)
			money = append(money, b.Flow)
		}
		mean, err := b.count()
		if err != nil {
			return err
		}
		if len(d.Issues) == 0 && mean != nil && b.Unpriced == 0 {
			means = append(means, ranking.Entry{Score: mean, Rank: &b.Rank})
		}
	}
	ranking.Descending(means)
	if funds {
		d.Union.Flow = new(FlowTotal)
	}
	if _, err := d.Union.count(); err != nil {
		return err
	}
	if funds {
		return rankMoney(money, d.Union.Flow, len(d.Issues) == 0)
	}
	return nil
}

func (r *Rankings) aggregate() error {
	r.Union = new(FlowTotal)
	var money []*FlowTotal
	for _, b := range r.Days[0].Boards {
		r.Window = append(r.Window, FlowRank{Node: b.Node})
	}
	for i := range r.Window {
		money = append(money, &r.Window[i].FlowTotal)
	}
	known := true
	for _, day := range r.Days {
		known = known && len(day.Issues) == 0
		for i, b := range day.Boards {
			for _, s := range b.Samples {
				if err := money[i].add(s); err != nil {
					return err
				}
			}
		}
		for _, s := range day.Union.Samples {
			if err := r.Union.add(s); err != nil {
				return err
			}
		}
	}
	return rankMoney(money, r.Union, known)
}

package flow

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/model"
)

type rankKey struct {
	reason string
	side   Side
	rank   int
}

type event struct {
	Leader
	reasons   map[string]int
	seats     map[string]int
	positions map[rankKey]string
}

func newEvent(k BoardKey) *event {
	return &event{Leader: Leader{Key: k}, reasons: make(map[string]int), seats: make(map[string]int), positions: make(map[rankKey]string)}
}

// 仅缺列可由同一事实的另一个原始片段补充，已报值（含占位符）不取后到者。
func supplement[T any](dst **T, v *T) error {
	if *dst == nil {
		*dst = v
	} else if v != nil && !reflect.DeepEqual(*dst, v) {
		return ErrBoardConflict
	}
	return nil
}

func (m *Money) merge(v Money) error {
	if err := supplement(&m.Buy, v.Buy); err != nil {
		return err
	}
	if err := supplement(&m.Sell, v.Sell); err != nil {
		return err
	}
	if err := supplement(&m.ReportedNet, v.ReportedNet); err != nil {
		return err
	}
	return m.calculate()
}

func (e *event) add(b BoardInput, meta model.Provenance) error {
	if b.Expected.Buy < 0 || b.Expected.Sell < 0 {
		return model.ErrInvalidValue
	}
	if b.Key.Kind == InstitutionWindow && (b.Institutions == nil || len(b.Seats) != 0 || b.Expected != (Depth{})) {
		return model.ErrInvalidValue
	}
	if i, ok := e.reasons[b.Reason]; ok {
		known := e.Reasons[i]
		if known.Expected != b.Expected || !reflect.DeepEqual(known.Published, b.Published) {
			return ErrBoardConflict
		}
	} else {
		e.reasons[b.Reason] = len(e.Reasons)
		e.Reasons = append(e.Reasons, Reason{Text: b.Reason, Published: b.Published, Expected: b.Expected, Meta: meta})
	}
	amount, err := convert(b.TradingAmount, b.Key.Currency, false)
	if err != nil {
		return err
	}
	volume, err := convert(b.TradingVolume, "", false)
	if err != nil {
		return err
	}
	if err := supplement(&e.TradingAmount, amount); err != nil {
		return err
	}
	if err := supplement(&e.TradingVolume, volume); err != nil {
		return err
	}
	if b.Institutions != nil {
		m, err := money(*b.Institutions, b.Key.Currency)
		if err != nil {
			return err
		}
		if e.Institutions == nil {
			e.Institutions = &m
		} else if err := e.Institutions.merge(m); err != nil {
			return err
		}
	}
	for _, s := range b.Seats {
		if err := e.addSeat(b.Reason, b.Expected, s, meta); err != nil {
			return err
		}
	}
	return nil
}

func (e *event) addSeat(reason string, expected Depth, s SeatInput, meta model.Provenance) error {
	if !label.MatchString(s.Fact) || !s.Kind.valid() || s.Rank <= 0 || s.Side != BuySide && s.Side != SellSide {
		return model.ErrInvalidValue
	}
	limit := expected.Buy
	if s.Side == SellSide {
		limit = expected.Sell
	}
	if limit > 0 && s.Rank > limit {
		return ErrBoardConflict
	}
	position := rankKey{reason, s.Side, s.Rank}
	if old, ok := e.positions[position]; ok && old != s.Fact {
		return ErrBoardConflict
	}
	e.positions[position] = s.Fact
	m, err := money(s.Amounts, e.Key.Currency)
	if err != nil {
		return err
	}
	i, ok := e.seats[s.Fact]
	if !ok {
		i = len(e.Seats)
		e.seats[s.Fact] = i
		e.Seats = append(e.Seats, Seat{Fact: s.Fact, Kind: s.Kind, Name: s.Name, Anonymous: s.Anonymous, Money: m})
	}
	seat := &e.Seats[i]
	if ok {
		if seat.Name != s.Name || seat.Kind != s.Kind || seat.Anonymous != s.Anonymous {
			return ErrBoardConflict
		}
		if err := seat.Money.merge(m); err != nil {
			return err
		}
		for _, r := range seat.Ranks {
			if r.Reason == reason && r.Side == s.Side {
				if r.Number != s.Rank || !reflect.DeepEqual(r.Original, s.Amounts) {
					return ErrBoardConflict
				}
				return nil
			}
		}
	}
	seat.Ranks = append(seat.Ranks, Rank{Reason: reason, Side: s.Side, Number: s.Rank, Original: s.Amounts, Meta: meta})
	return nil
}

// 只按已见排名分配空间。未知深度可以发现中间缺行，不能推定最后一行。
func gaps(side Side, ranks []int, expected int) []RankGap {
	slices.Sort(ranks)
	var out []RankGap
	previous := 0
	for _, rank := range ranks {
		if rank-previous > 1 {
			out = append(out, RankGap{Side: side, First: previous + 1, Last: rank - 1})
		}
		previous = rank
	}
	if previous < expected {
		out = append(out, RankGap{Side: side, First: previous + 1, Last: expected})
	}
	return out
}

func compareRank(a, b Rank) int {
	return cmp.Or(cmp.Compare(a.Reason, b.Reason), cmp.Compare(a.Side, b.Side), cmp.Compare(a.Number, b.Number))
}

func (e *event) finish() bool {
	type axis struct {
		reason string
		side   Side
	}
	rows := make(map[axis][]int)
	for k := range e.positions {
		a := axis{k.reason, k.side}
		rows[a] = append(rows[a], k.rank)
	}
	missing := false
	for i := range e.Reasons {
		r := &e.Reasons[i]
		r.Gaps = append(gaps(BuySide, rows[axis{r.Text, BuySide}], r.Expected.Buy),
			gaps(SellSide, rows[axis{r.Text, SellSide}], r.Expected.Sell)...)
		missing = missing || len(r.Gaps) > 0
	}
	slices.SortFunc(e.Reasons, func(a, b Reason) int { return cmp.Compare(a.Text, b.Text) })
	for i := range e.Seats {
		slices.SortFunc(e.Seats[i].Ranks, compareRank)
	}
	return missing
}

func (f SeatFilter) match(v Leader) (Leader, bool) {
	if f.Board != "" && f.Board != v.Key.Kind {
		return Leader{}, false
	}
	if f.Reason != "" {
		v.Reasons = slices.DeleteFunc(v.Reasons, func(r Reason) bool { return f.Reason != r.Text })
		if len(v.Reasons) == 0 {
			return Leader{}, false
		}
	}
	bySeat := f.Kind != "" || f.Side != "" || f.Rank != 0 || f.Name != "" || f.Anonymous != nil
	v.Seats = slices.DeleteFunc(v.Seats, func(s Seat) bool {
		return f.Kind != "" && f.Kind != s.Kind || f.Name != "" && f.Name != s.Name || f.Anonymous != nil && *f.Anonymous != s.Anonymous
	})
	for i := range v.Seats {
		s := &v.Seats[i]
		s.Ranks = slices.DeleteFunc(s.Ranks, func(r Rank) bool {
			return f.Reason != "" && f.Reason != r.Reason || f.Side != "" && f.Side != r.Side || f.Rank != 0 && f.Rank != r.Number
		})
	}
	v.Seats = slices.DeleteFunc(v.Seats, func(s Seat) bool { return len(s.Ranks) == 0 })
	slices.SortFunc(v.Seats, func(a, b Seat) int { return compareRank(a.Ranks[0], b.Ranks[0]) })
	return v, !bySeat || len(v.Seats) > 0
}

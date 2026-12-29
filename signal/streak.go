package signal

import (
	"math/big"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// LimitHaltPolicy 只控制连板是否跨过已确认的整日停牌。昨日池始终取前一场所交易日。
type LimitHaltPolicy string

const (
	LimitHaltBreak LimitHaltPolicy = "break"
	LimitHaltSkip  LimitHaltPolicy = "skip"
)

// Streak 是收盘连续位于同侧限价的天数。窗口左端或缺报后的连板只给下界，Exact 为假。
type Streak struct {
	Days  int
	Exact bool
}

type streakPair struct{ upper, lower Streak }

func (s *Streak) count(side *LimitSide) {
	if *side.AtClose {
		s.Days++
	} else {
		*s = Streak{Exact: true}
	}
	current := *s
	side.Streak = &current
}

func (p *streakPair) apply(d *LimitDay, policy LimitHaltPolicy) {
	switch d.Status {
	case LimitKnown:
		p.upper.count(&d.Upper)
		p.lower.count(&d.Lower)
	case LimitUnknown:
		*p = streakPair{}
	case LimitHalted:
		if policy == LimitHaltSkip {
			return
		}
		fallthrough
	default:
		*p = streakPair{upper: Streak{Exact: true}, lower: Streak{Exact: true}}
	}
}

// LimitStats 汇总固定名单。Classified 为收盘分类分母，RangeKnown 为已核实最高、最低价的分母。
// UpperFailed 与 LowerFailed 按触及后未收住统计，回封且收在该价不计入。
type LimitStats struct {
	Date                                                             model.Date
	Universe, Classified, Unrestricted, Halted, Inactive, Unknown    int
	UpperCloses, LowerCloses                                         int
	RangeKnown, UpperTouches, LowerTouches, UpperFailed, LowerFailed int
	Yesterday                                                        *LimitPool
}

// LimitGroup 是昨日收盘涨停证券在今日的表现分组。
type LimitGroup string

const (
	LimitGain      LimitGroup = "gain"
	LimitLoss      LimitGroup = "loss"
	LimitFlat      LimitGroup = "flat"
	LimitSuspended LimitGroup = "halted"
	LimitExited    LimitGroup = "inactive"
	LimitMissing   LimitGroup = "missing"
)

// LimitFollow 同时列示昨日收盘、今日使用的参考价和今日收盘。
// Return 是今日收盘相对今日参考价的小数收益率。没有可比价格时为空。
type LimitFollow struct {
	ID             model.InstrumentID
	YesterdayClose model.Decimal
	Base, Close    *model.Decimal
	Return         *big.Rat
	Group          LimitGroup
	AtUpperClose   *bool
}

// LimitPool 保留前一场所开市日全部已知收盘涨停证券。此前未知数另列，不视为非涨停。
// Positive、Negative、Unchanged 合计为 Denominator，Mean 只在该分母为正时提供。
type LimitPool struct {
	Date                                                                  model.Date
	PriorUnknown                                                          int
	Members                                                               []LimitFollow
	Denominator, Positive, Negative, Unchanged, Halted, Inactive, Missing int
	Mean                                                                  *big.Rat
}

// Advancement 统计昨日涨停池中今日仍收涨停的只数、可判断的只数及两者之比。
// 今日是否收涨停有明确结论即可参与，不要求另有计算收益的参考价。
// 停牌、未上市交易、不设限及缺少判断依据的成员不参与，分母为零时比率为空。
func (p LimitPool) Advancement() (advanced, eligible int, rate *big.Rat) {
	for _, m := range p.Members {
		if m.AtUpperClose == nil {
			continue
		}
		eligible++
		if *m.AtUpperClose {
			advanced++
		}
	}
	if eligible > 0 {
		rate = big.NewRat(int64(advanced), int64(eligible))
	}
	return advanced, eligible, rate
}

func (p *LimitPool) add(old, d LimitDay) {
	f := LimitFollow{ID: old.ID, YesterdayClose: *old.Close, Group: LimitMissing}
	switch d.Status {
	case LimitHalted:
		f.Group = LimitSuspended
		p.Halted++
	case LimitInactive:
		f.Group = LimitExited
		p.Inactive++
	case LimitUnknown:
		p.Missing++
	default:
		f.Base, f.Close, f.AtUpperClose = d.Base, d.Close, d.Upper.AtClose
		if d.Base == nil {
			p.Missing++
			break
		}
		f.Return = new(big.Rat).Sub(d.Close.Rat(), d.Base.Rat())
		f.Return.Quo(f.Return, d.Base.Rat())
		if p.Mean == nil {
			p.Mean = new(big.Rat)
		}
		p.Mean.Add(p.Mean, f.Return)
		p.Denominator++
		switch f.Return.Sign() {
		case 1:
			f.Group = LimitGain
			p.Positive++
		case -1:
			f.Group = LimitLoss
			p.Negative++
		default:
			f.Group = LimitFlat
			p.Unchanged++
		}
	}
	p.Members = append(p.Members, f)
}

func limitStats(days, prior []model.Record[LimitDay]) LimitStats {
	s := LimitStats{Date: days[0].Value.Date, Universe: len(days)}
	if len(prior) > 0 {
		s.Yesterday = &LimitPool{Date: prior[0].Value.Date}
	}
	for i, row := range days {
		d := row.Value
		switch d.Status {
		case LimitKnown:
			s.Classified++
			if *d.Upper.AtClose {
				s.UpperCloses++
			}
			if *d.Lower.AtClose {
				s.LowerCloses++
			}
			if d.Upper.Touched != nil {
				s.RangeKnown++
				if *d.Upper.Touched {
					s.UpperTouches++
				}
				if *d.Lower.Touched {
					s.LowerTouches++
				}
				if *d.Upper.Failed {
					s.UpperFailed++
				}
				if *d.Lower.Failed {
					s.LowerFailed++
				}
			}
		case LimitUnrestricted:
			s.Unrestricted++
		case LimitHalted:
			s.Halted++
		case LimitInactive:
			s.Inactive++
		default:
			s.Unknown++
		}
		if p := s.Yesterday; p != nil {
			old := prior[i].Value
			if old.Status == LimitUnknown {
				p.PriorUnknown++
			} else if old.Status == LimitKnown && *old.Upper.AtClose {
				p.add(old, d)
			}
		}
	}
	if p := s.Yesterday; p != nil && p.Denominator > 0 {
		p.Mean.Quo(p.Mean, big.NewRat(int64(p.Denominator), 1))
	}
	return s
}

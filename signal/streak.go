package signal

import "github.com/SisyphusSQ/guanchao-go/v2/model"

// LimitHaltPolicy 只控制连板是否跨过已确认的整日停牌。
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
}

func limitStats(days []model.Record[LimitDay]) LimitStats {
	s := LimitStats{Date: days[0].Value.Date, Universe: len(days)}
	for _, row := range days {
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
	}
	return s
}

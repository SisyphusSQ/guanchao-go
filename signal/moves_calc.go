package signal

import (
	"math/big"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func (out *MoveReport) evaluateDay(venue model.Venue, samples []MoveSample) {
	last := samples[len(samples)-1]
	d := MoveDetail{Day: last.Day, Status: MoveUnknown, Reason: last.Gap, Inputs: []MoveSample{last}}
	switch {
	case last.Listing != nil && last.Listing.Value != security.Listed:
		d.Status, d.Reason = MoveExcluded, "不在正常上市交易阶段"
	case last.Basis != nil && (last.Basis.Trading == MoveUnlimited || last.Basis.Trading == MoveHalted):
		d.Status, d.Reason = MoveExcluded, "无涨跌幅限制或全天停牌"
	case last.Basis != nil && last.Risk != nil && last.Listing != nil:
		rules, err := MoveRules(venue, last.Basis.Board, last.Risk.Value, last.Day)
		if err != nil {
			d.Reason = "缺少相应场所、板块或日期的规则"
			break
		}
		for _, rule := range rules {
			out.record(moveEvaluate(rule, samples))
		}
		return
	}
	out.record(d)
}

func (out *MoveReport) record(d MoveDetail) {
	switch d.Status {
	case MoveHit:
		out.Count.Rows = append(out.Count.Rows, len(out.Details))
	case MoveUnknown:
		out.Count.Unknown++
	}
	out.Details = append(out.Details, d)
}

func moveEvaluate(rule MoveRule, samples []MoveSample) MoveDetail {
	last := samples[len(samples)-1]
	d := MoveDetail{Day: last.Day, Rule: &rule, Inputs: []MoveSample{last}, Status: MoveUnknown}
	since := last.Basis.NormalSince
	if rule.Condition == MoveDeviation10 || rule.Condition == MoveDeviation30 {
		since = last.Basis.SevereSince
	}
	if since.Validate() != nil || since > last.Day {
		d.Reason = "缺少可复核的连续计算期间"
		return d
	}
	// 从期末向前展开所有可用起点。只有通过一致性检查的窗口才参与比较。
	n := rule.Days + rule.PriorDays
	stockRatio, indexRatio := big.NewRat(1, 1), big.NewRat(1, 1)
	for i := 1; i <= n; i++ {
		if i > len(samples) {
			d.Reason = "交易日窗口不足"
			return d
		}
		window := samples[len(samples)-i:]
		d.Inputs = window[:len(window):len(window)]
		p := window[0]
		switch {
		case p.Day < since:
			d.Reason = "连续计算期间不足"
		case p.Gap != "":
			d.Reason = p.Gap
		case p.Day < rule.Effective || p.Basis.Board != rule.Board || p.Risk.Value != last.Risk.Value || p.Listing.Value != security.Listed:
			d.Reason = "跨规则版本、板块或证券状态，缺少衔接依据"
		case rule.Condition == MoveTurnover:
			if p.Turnover == nil || p.Turnover.Sign() < 0 {
				d.Reason = "换手率缺失或无效"
			} else if i == n {
				d.turnover(rule, window)
				return d
			}
		default:
			d.Reason = moveAccumulate(rule.Benchmark, samples[:len(samples)-i+1], stockRatio, indexRatio)
			if d.Reason == "" {
				dev := new(big.Rat).Sub(stockRatio, indexRatio)
				dev.Mul(dev, big.NewRat(100, 1))
				hit := dev.Cmp(big.NewRat(int64(rule.Upper), 1)) >= 0 || dev.Cmp(big.NewRat(int64(rule.Lower), 1)) <= 0
				if hit || i == n {
					d.Window = &model.DateRange{Start: p.Day, End: last.Day}
					d.Deviation = moveDisplay(dev)
					if d.Deviation == nil {
						d.Reason = "偏离值超过可表示范围"
						return d
					}
					d.verdict(hit, "累计涨跌幅偏离值")
					return d
				}
			}
		}
		if d.Reason != "" {
			return d
		}
	}
	return d
}

// 有连续前收证据时，逐段连乘等于期末除以期初前收。除权除息日只接受明示的可比前收。
func moveAccumulate(benchmark string, history []MoveSample, price, index *big.Rat) string {
	p := history[len(history)-1]
	b := p.Basis
	if b.Benchmark != benchmark || b.IndexPrevious == nil || b.IndexClose == nil || b.IndexPrevious.Sign() <= 0 || b.IndexClose.Sign() <= 0 {
		return "基准指数不符或点位缺失"
	}
	if p.Close == nil || b.Previous == nil || p.Close.Sign() <= 0 || b.Previous.Sign() <= 0 {
		return "收盘价或可比前收缺失"
	}
	// 较短窗口一旦命中就会结束搜索，故须在比较前核对该窗口的期初前收。
	if len(history) > 1 {
		prev := history[len(history)-2]
		if !b.ExRight && prev.Close != nil && prev.Close.Cmp(*b.Previous) != 0 ||
			prev.Basis != nil && prev.Basis.Benchmark == benchmark && prev.Basis.IndexClose != nil && prev.Basis.IndexClose.Cmp(*b.IndexPrevious) != 0 {
			return "相邻交易日的前收不连续"
		}
	}
	price.Mul(price, new(big.Rat).Quo(p.Close.Rat(), b.Previous.Rat()))
	index.Mul(index, new(big.Rat).Quo(b.IndexClose.Rat(), b.IndexPrevious.Rat()))
	return ""
}

func (d *MoveDetail) turnover(rule MoveRule, inputs []MoveSample) {
	prior, recent := new(big.Rat), new(big.Rat)
	for i, p := range inputs {
		if i < rule.PriorDays {
			prior.Add(prior, p.Turnover.Rat())
		} else {
			recent.Add(recent, p.Turnover.Rat())
		}
	}
	d.Window = &model.DateRange{Start: inputs[rule.PriorDays].Day, End: d.Day}
	if prior.Sign() == 0 {
		d.Reason = "前期日均换手率为零，倍数无定义"
		return
	}
	multiple := new(big.Rat).Quo(recent, prior)
	multiple.Mul(multiple, big.NewRat(int64(rule.PriorDays), int64(rule.Days)))
	percent := new(big.Rat).Mul(recent, big.NewRat(100, 1))
	d.Multiple, d.TurnoverPercent = moveDisplay(multiple), moveDisplay(percent)
	if d.Multiple == nil || d.TurnoverPercent == nil {
		d.Reason = "换手率计算结果超过可表示范围"
		return
	}
	d.verdict(multiple.Cmp(big.NewRat(int64(rule.Multiple), 1)) >= 0 && percent.Cmp(big.NewRat(int64(rule.TurnoverPercent), 1)) >= 0, "日均换手倍数及累计换手率")
}

func (d *MoveDetail) verdict(hit bool, subject string) {
	d.Status, d.Reason = MoveMiss, subject+"未达条件"
	if hit {
		d.Status, d.Reason = MoveHit, subject+"达到条件"
	}
}

// 结果保留八位小数，不以展示值判定是否达标。
func moveDisplay(r *big.Rat) *model.Decimal {
	v, err := model.FromRat(r, 8, model.RoundHalfAway)
	if err != nil {
		return nil
	}
	return &v
}

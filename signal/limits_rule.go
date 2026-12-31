package signal

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// LimitBoard 表示当日实际所属板块，不由代码或简称推测。
type LimitBoard string

const (
	LimitMain    LimitBoard = "main"
	LimitSTAR    LimitBoard = "star"
	LimitChiNext LimitBoard = "chinext"
	LimitBeijing LimitBoard = "beijing"
)

// LimitStage 是已由上市公告和交易日历核实的阶段。首发不包括增发。
type LimitStage string

const (
	LimitRegular     LimitStage = "regular"
	LimitIPOFirst    LimitStage = "ipo_first"
	LimitIPO2To5     LimitStage = "ipo_2_to_5"
	LimitRelistFirst LimitStage = "relist_first"
	LimitDelistFirst LimitStage = "delist_first"
	LimitDelisting   LimitStage = "delisting"
	LimitSpecial     LimitStage = "special" // 有独立依据的其他阶段，需自备规则。
)

// LimitProfile 必须明确指定当日适用的股份类别、板块、风险警示及上市阶段。
type LimitProfile struct {
	Class equity.ShareClass
	Board LimitBoard
	Risk  security.Risk
	Stage LimitStage
}

// LimitEvidence 记录本版资料及其公开时间。组合资料取本版全部依据都已可知的时刻。
type LimitEvidence struct {
	Version, Reference string
	Published          model.Publication
}

// LimitRule 按场所、完整状态和日期闭区间匹配。比例 0.10 表示 10%。
// RoundExact 只允许整档结果。RoundHalfAway 使用沪深四舍五入和最少一档规则。
type LimitRule struct {
	Venue        model.Venue
	Profile      LimitProfile
	Dates        model.DateRange
	Evidence     LimitEvidence
	Currency     model.Currency
	Tick         model.Decimal
	Unrestricted bool
	Rate         model.Decimal
	Rounding     model.Rounding
}

var (
	// ErrLimitRule 表示未找到当日可见且适用的限价规则。
	ErrLimitRule = fmt.Errorf("缺少适用涨跌幅规则: %w", model.ErrNotCovered)
	// ErrLimitConflict 表示多条可见规则同时命中。
	ErrLimitConflict = fmt.Errorf("涨跌幅规则重叠: %w", model.ErrVersionConflict)
	// ErrLimitPrice 表示缺少足以确认限制价或收盘价的依据。
	ErrLimitPrice = fmt.Errorf("价格依据不足: %w", model.ErrNotCovered)
	// ErrLimitPath 表示无法得到可与定稿日线核对的全天逐笔路径。
	ErrLimitPath = errors.New("无法确认全天逐笔路径")
)

func (e LimitEvidence) visible(asOf time.Time) (bool, error) {
	if strings.TrimSpace(e.Reference) == "" || strings.TrimSpace(e.Version) == "" {
		return false, model.ErrNotCovered
	}
	return e.Published.VisibleAt(asOf)
}

func (r LimitRule) validate() error {
	if r.Venue != model.VenueXSHG && r.Venue != model.VenueXSHE && r.Venue != model.VenueBJSE ||
		r.Profile.Board == "" || r.Profile.Risk == "" || r.Profile.Stage == "" ||
		r.Profile.Class != equity.AShare && r.Profile.Class != equity.BShare ||
		r.Tick.Sign() <= 0 || r.Currency.Validate() != nil || r.Dates.Validate() != nil ||
		r.Rounding != model.RoundExact && r.Rounding != model.RoundHalfAway {
		return model.ErrInvalidRequest
	}
	if r.Unrestricted != (r.Rate.Sign() == 0) || r.Rate.Sign() < 0 || r.Rate.Cmp(model.DecimalFromInt(1)) >= 0 {
		return model.ErrInvalidRequest
	}
	return nil
}

type limitRules map[LimitProfile][]LimitRule

func (rules limitRules) find(p LimitProfile, date model.Date, asOf time.Time) (*LimitRule, error) {
	var chosen *LimitRule
	for _, r := range rules[p] {
		if !r.Dates.Contains(date) {
			continue
		}
		visible, err := r.Evidence.visible(asOf)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		if chosen != nil {
			return nil, ErrLimitConflict
		}
		chosen = &r
	}
	if chosen == nil {
		return nil, ErrLimitRule
	}
	return chosen, nil
}

// CNLimitRules 返回有界的沪深北股票规则快照，每次调用独立。沪深自 2023-04-10、
// 北交所自 2021-11-15 起，均截至 2026-12-31。特殊安排应按实际资料替换对应时段。
func CNLimitRules() []LimitRule {
	type board struct {
		venue      model.Venue
		board      LimitBoard
		class      equity.ShareClass
		currency   model.Currency
		tick, rate string
	}
	boards := []board{
		{model.VenueXSHG, LimitMain, equity.AShare, model.CurrencyCNY, "0.01", "0.10"},
		{model.VenueXSHG, LimitMain, equity.BShare, model.CurrencyUSD, "0.001", "0.10"},
		{model.VenueXSHG, LimitSTAR, equity.AShare, model.CurrencyCNY, "0.01", "0.20"},
		{model.VenueXSHE, LimitMain, equity.AShare, model.CurrencyCNY, "0.01", "0.10"},
		{model.VenueXSHE, LimitMain, equity.BShare, model.CurrencyHKD, "0.01", "0.10"},
		{model.VenueXSHE, LimitChiNext, equity.AShare, model.CurrencyCNY, "0.01", "0.20"},
		{model.VenueBJSE, LimitBeijing, equity.AShare, model.CurrencyCNY, "0.01", "0.30"},
	}
	var rules []LimitRule
	for _, b := range boards {
		tick, _ := model.ParseDecimal(b.tick)
		for _, period := range limitPeriods(b.venue) {
			r := LimitRule{Venue: b.venue, Currency: b.currency, Tick: tick, Dates: period.dates, Evidence: period.evidence, Rounding: model.RoundHalfAway}
			if b.board == LimitBeijing {
				// 北交所规则只核到比例及档距，非整档需实报或另有舍入依据。
				r.Rounding = model.RoundExact
			}
			for _, risk := range []security.Risk{security.NoWarning, security.OtherWarning, security.DelistingWarning, security.BothWarnings} {
				for _, stage := range []LimitStage{LimitRegular, LimitIPOFirst, LimitIPO2To5, LimitRelistFirst, LimitDelistFirst, LimitDelisting} {
					if stage == LimitRelistFirst && b.board != LimitMain ||
						(stage == LimitIPOFirst || stage == LimitIPO2To5) && (b.class != equity.AShare || risk != security.NoWarning) {
						continue
					}
					r.Profile = LimitProfile{b.class, b.board, risk, stage}
					r.Unrestricted = stage == LimitIPOFirst || stage == LimitIPO2To5 && b.board != LimitBeijing || stage == LimitRelistFirst || stage == LimitDelistFirst
					rate := b.rate
					if r.Unrestricted {
						rate = "0"
					} else if b.board == LimitMain && risk != security.NoWarning && stage == LimitRegular && period.dates.End < "2026-07-06" {
						rate = "0.05"
					}
					r.Rate, _ = model.ParseDecimal(rate)
					rules = append(rules, r)
				}
			}
		}
	}
	return rules
}

type limitPeriod struct {
	dates    model.DateRange
	evidence LimitEvidence
}

func limitPeriods(venue model.Venue) []limitPeriod {
	period := func(start, end, published model.Date, version, ref string) limitPeriod {
		return limitPeriod{model.DateRange{Start: start, End: end}, LimitEvidence{Version: version, Reference: ref, Published: model.Publication{Day: published, Zone: "Asia/Shanghai"}}}
	}
	var old limitPeriod
	var next string
	switch venue {
	case model.VenueXSHG:
		old = period("2023-04-10", "2026-07-05", "2023-02-17", "sse-2023", "上证发〔2023〕32号")
		next = "上证发〔2026〕41号"
	case model.VenueXSHE:
		old = period("2023-04-10", "2026-07-05", "2023-02-17", "szse-2023", "深证上〔2023〕98号")
		next = "深交所交易规则（2026年修订）"
	case model.VenueBJSE:
		old = period("2021-11-15", "2026-07-05", "2021-11-02", "bse-2021", "北交所交易规则（试行）")
		next = "北证公告〔2026〕17号"
	}
	return []limitPeriod{old, period("2026-07-06", "2026-12-31", "2026-04-24", string(venue)+"-2026", next)}
}

// 在整数档位上一次舍入，避免先舍入金额再除以档距导致双重舍入。
func (r LimitRule) bound(base model.Decimal, upper bool) (model.Decimal, error) {
	n := new(big.Rat).Quo(base.Rat(), r.Tick.Rat())
	change := new(big.Rat).Mul(n, r.Rate.Rat())
	if !upper {
		change.Neg(change)
	}
	target := new(big.Rat).Add(n, change)
	level, err := model.FromRat(target, 0, r.Rounding)
	if err != nil {
		return model.Decimal{}, err
	}
	x := level.Rat()
	if x.Cmp(n) == 0 && r.Rounding == model.RoundHalfAway {
		if upper {
			x.Add(n, big.NewRat(1, 1))
		} else {
			x.Sub(n, big.NewRat(1, 1))
		}
	}
	if x.Sign() <= 0 {
		x.SetInt64(1)
	}
	return model.FromRat(x.Mul(x, r.Tick.Rat()), r.Tick.Scale(), model.RoundExact)
}

package signal

import (
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// MoveBoard 由当日的证券名录确认。沪深主板只覆盖 A 股。
type MoveBoard string

const (
	MoveMain    MoveBoard = "main_a"  // 沪深主板 A 股。
	MoveSTAR    MoveBoard = "star"    // 上交所科创板。
	MoveChiNext MoveBoard = "chinext" // 深交所创业板。
	MoveBeijing MoveBoard = "beijing" // 北交所股票。
)

// MoveCondition 区分独立的数值条件，不能用本地命中推导交易所认定次数。
type MoveCondition string

const (
	MoveDeviation3  MoveCondition = "deviation_3"  // 普通异常波动的累计偏离值。
	MoveTurnover    MoveCondition = "turnover"     // 主板换手率倍数和累计值同时达标。
	MoveDeviation10 MoveCondition = "deviation_10" // 严重异常波动的十日累计偏离值。
	MoveDeviation30 MoveCondition = "deviation_30" // 严重异常波动的三十日累计偏离值。
)

// MoveRule 记录一个场所、板块、版本下的具体条件和正式出处。
// Upper、Lower 为偏离值阈值，单位为百分点。换手条件另有比较期、倍数与累计百分值。
type MoveRule struct {
	Condition                            MoveCondition
	Venue                                model.Venue
	Board                                MoveBoard
	Version                              string
	Effective                            model.Date
	Reference                            string
	Days                                 int
	Benchmark                            string
	Upper, Lower                         int
	PriorDays, Multiple, TurnoverPercent int
}

const (
	moveFirst  model.Date = "2023-04-10"
	moveReform model.Date = "2026-07-06"

	moveSH23 = "https://www.sse.com.cn/lawandrules/sselawsrules2025/repeal/rules/c/c_20250612_10824490.shtml"
	moveSH26 = "https://www.sse.com.cn/lawandrules/sselawsrules2025/trade/universal/c/c_20260424_10816492.shtml"
	moveSZ23 = "https://www.szse.cn/lawrules/rule/repeal/rules/t20230217_598773.html"
	moveSZ26 = "https://docs.static.szse.cn/www/lawrules/rule/trade/current/W020260424690713155663.pdf"
	moveBJ26 = "https://www.bse.cn/jygl_list/200028217.html"
)

// MoveRules 给出已核实的 A 股数值条件。无相应版本或状态依据时不套用邻近规则。
func MoveRules(venue model.Venue, board MoveBoard, risk security.Risk, day model.Date) ([]MoveRule, error) {
	if day.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	switch risk {
	case security.NoWarning, security.OtherWarning, security.DelistingWarning, security.BothWarnings:
	default:
		return nil, model.ErrNotCovered
	}
	base := MoveRule{Venue: venue, Board: board, Version: "2026", Effective: moveReform}
	limit, up10, down10, up30, down30 := 20, 100, -50, 200, -70
	switch {
	case venue == model.VenueXSHG && board == MoveMain:
		base.Reference, base.Benchmark = moveSH26, "上证A股指数"
	case venue == model.VenueXSHG && board == MoveSTAR:
		base.Reference, base.Benchmark, limit = moveSH26, "上证科创板50成份指数", 30
	case venue == model.VenueXSHE && board == MoveMain:
		base.Reference, base.Benchmark = moveSZ26, "深证A股指数"
	case venue == model.VenueXSHE && board == MoveChiNext:
		base.Reference, base.Benchmark, limit = moveSZ26, "创业板综合指数", 30
	case venue == model.VenueBJSE && board == MoveBeijing:
		base.Reference, base.Benchmark = moveBJ26, "北证50成份指数"
		limit, up10, down10, up30, down30 = 40, 150, -60, 300, -75
	default:
		return nil, model.ErrNotCovered
	}
	if day < moveReform {
		if day < moveFirst || venue == model.VenueBJSE {
			return nil, model.ErrNotCovered
		}
		base.Version, base.Effective, base.Reference = "2023", moveFirst, moveSH23
		if venue == model.VenueXSHE {
			base.Reference = moveSZ23
		}
		if board == MoveMain && risk != security.NoWarning {
			limit = 12
		}
	}

	deviation := func(id MoveCondition, n, upper, lower int) MoveRule {
		r := base
		r.Condition, r.Days, r.Upper, r.Lower = id, n, upper, lower
		return r
	}
	rules := []MoveRule{deviation(MoveDeviation3, 3, limit, -limit)}
	if board == MoveMain {
		r := base
		r.Condition, r.Days, r.Benchmark = MoveTurnover, 3, ""
		r.PriorDays, r.Multiple, r.TurnoverPercent = 5, 30, 20
		rules = append(rules, r)
	}
	return append(rules, deviation(MoveDeviation10, 10, up10, down10), deviation(MoveDeviation30, 30, up30, down30)), nil
}

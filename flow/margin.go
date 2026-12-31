package flow

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MarginField 区分融资金额、融券数量和融券金额。每个字段只使用来源直接披露的值。
type MarginField string

const (
	FinancingBalance MarginField = "financing_balance" // 融资余额。
	FinancingBought  MarginField = "financing_bought"  // 当日融资买入额。
	FinancingRepaid  MarginField = "financing_repaid"  // 当日融资偿还额。
	LendingRemaining MarginField = "lending_remaining" // 融券余量。
	LendingSold      MarginField = "lending_sold"      // 当日融券卖出量。
	LendingRepaid    MarginField = "lending_repaid"    // 当日融券偿还量。
	LendingBalance   MarginField = "lending_balance"   // 融券余额金额。
	MarginBalance    MarginField = "margin_balance"    // 融资融券余额金额。
)

var marginFields = []MarginField{FinancingBalance, FinancingBought, FinancingRepaid, LendingRemaining, LendingSold, LendingRepaid, LendingBalance, MarginBalance}

func (f MarginField) quantity() bool {
	return f == LendingRemaining || f == LendingSold || f == LendingRepaid
}
func (f MarginField) balance() bool {
	return f == FinancingBalance || f == LendingRemaining || f == LendingBalance || f == MarginBalance
}

// MarginMembership 是当日明细纳入依据。零值代表无法确认。
type MarginMembership string

const (
	MarginActive   MarginMembership = "active"   // 当前明细中的标的。
	MarginRemoved  MarginMembership = "removed"  // 有据可查的已调出标的。
	MarginExcluded MarginMembership = "excluded" // 已知在明细统计口径外的品种。
)

// MarginScope 区分同市场同日的不同统计口径。Code 须跨同一明细与总表保持稳定。
type MarginScope struct {
	Code     string
	Currency model.Currency
}

// MarginBalanceScope 表示一张表的余额与余量范围，零值为未知。
type MarginBalanceScope string

const (
	CurrentBalances  MarginBalanceScope = "current"
	IncludingRemoved MarginBalanceScope = "including_removed"
)

// MarginInput 是单个证券或一个正式总表的完整版本。ID 为空表示总表。
// Revised 是更正公开时间，Published 始终保留首次公开依据。Backfill 标识来源回补。
// BalanceScope 填所在表的存量范围，OmittedAssets 由总表声明未纳入明细的品种。
type MarginInput struct {
	Venue         model.Venue
	Date          model.Date
	Scope         MarginScope
	ID            *model.InstrumentID
	Membership    MarginMembership
	BalanceScope  MarginBalanceScope
	OmittedAssets []model.AssetClass
	Published     model.Publication
	Revised       *model.Publication
	Version       string
	Backfill      bool
	Fields        map[MarginField]model.Value
}

// MarginRow 保留当前可见的原始披露和每个已报字段的单位转换。
type MarginRow struct {
	Raw    MarginInput
	Values map[MarginField]model.Conversion
}

// MarginData 是单场所、单路径的查询结果。Previous 仅含已公开的旧版本。
// 时间无法消歧的版本不进入 Result。部分结果须核对 Failures。
type MarginData struct {
	Result     model.Result[MarginRow]
	Previous   []model.Record[MarginInput]
	Duplicates []model.Record[MarginInput]
	Conflicts  [][]model.Record[MarginInput]
	Invalid    []model.Record[MarginInput]
}

// MarginComparison 只比较同一字段与单位。Difference 是总表减去明细可加部分。
// Comparable 为 false 时差额仅用于定位未覆盖部分。参与数不含缺失值。
type MarginComparison struct {
	Field         MarginField
	Unit          model.Unit
	Participating int
	Detail        Subtotal
	Reported      *model.Conversion
	Difference    *model.Decimal
	Comparable    bool
}

// MarginAudit 是单场所单日同口径对账。调出标的仅在明确含其存量时纳入余额及余量。
type MarginAudit struct {
	DetailBalanceScope                 MarginBalanceScope
	Scope                              MarginScope
	Active, Removed, Excluded, Unknown []model.InstrumentID
	Backfilled                         []model.InstrumentID
	Official                           *MarginRow
	Comparisons                        []MarginComparison
}

// MarginMarket 区分两个数据路径的覆盖。单票查询或明细拒权、限流后停止时没有 Official 和 Audits。
type MarginMarket struct {
	Venue        model.Venue
	Details      MarginData
	Official     *MarginData
	Audits       []MarginAudit
	Completeness model.Completeness
}

// MarginQuery 的 Venue 留空时核对沪深北。ID 非空时仅取该标的的明细。
type MarginQuery struct {
	Venue model.Venue
	Date  model.Date
	ID    *model.InstrumentID
	AsOf  time.Time
}

// MarginReport 按场所列明覆盖状态。Completeness 仅判断请求范围的披露，不保证每项可比。
type MarginReport struct {
	Query        MarginQuery
	Markets      []MarginMarket
	Completeness model.Completeness
}

var (
	// ErrMarginCoverage 请求范围内的明细或总表不完整。
	ErrMarginCoverage = errors.New("incomplete margin coverage")
	// ErrMarginScope 明细缺少对应总表或总表没有同口径明细。
	ErrMarginScope = errors.New("unmatched margin scope")
)

func (m MarginInput) clone() MarginInput {
	m.ID = copyOf(m.ID)
	m.OmittedAssets = slices.Clone(m.OmittedAssets)
	m.Published.At = copyOf(m.Published.At)
	m.Revised = copyOf(m.Revised)
	if m.Revised != nil {
		m.Revised.At = copyOf(m.Revised.At)
	}
	m.Fields = maps.Clone(m.Fields)
	for f, v := range m.Fields {
		v.Number = copyOf(v.Number)
		m.Fields[f] = v
	}
	return m
}

func (m MarginInput) times() model.VersionTimes {
	return model.VersionTimes{Effective: m.Date, Published: m.Published, Revised: m.Revised}
}

func marginUnit(id model.InstrumentID) model.Unit {
	switch id.Asset {
	case model.AssetStock:
		return model.UnitShare
	case model.AssetETF, model.AssetFund:
		return model.UnitFundShare
	}
	return ""
}

func normalizeMargin(m MarginInput) (MarginRow, error) {
	out := MarginRow{Raw: m, Values: make(map[MarginField]model.Conversion)}
	if m.Version != "" && !label.MatchString(m.Version) {
		return out, model.ErrInvalidValue
	}
	if m.BalanceScope != "" && m.BalanceScope != CurrentBalances && m.BalanceScope != IncludingRemoved {
		return out, model.ErrInvalidValue
	}
	if m.ID == nil {
		if m.Membership != "" {
			return out, model.ErrInvalidValue
		}
		for _, a := range m.OmittedAssets {
			if err := a.Validate(); err != nil {
				return out, err
			}
		}
	} else if len(m.OmittedAssets) != 0 || m.Membership != "" && m.Membership != MarginActive && m.Membership != MarginRemoved && m.Membership != MarginExcluded {
		return out, model.ErrInvalidValue
	}
	for f, v := range m.Fields {
		if !slices.Contains(marginFields, f) {
			return out, model.ErrInvalidValue
		}
		u := model.UnitCurrency
		if f.quantity() {
			switch v.Unit {
			case model.UnitShare, model.UnitTenThousandShares:
				u = model.UnitShare
			case model.UnitFundShare, model.UnitTenThousandFundShares:
				u = model.UnitFundShare
			default:
				return out, model.ErrUnitMismatch
			}
			if m.ID != nil && u != marginUnit(*m.ID) {
				return out, model.ErrUnitMismatch
			}
		} else if v.Currency != m.Scope.Currency {
			return out, model.ErrInvalidCurrency
		}
		c, err := v.Convert(u, nil)
		if err != nil {
			return out, err
		}
		// 偿还字段可能含权益调整，沿用来源的有符号实报值。
		if n := c.Normalized.Number; n != nil && n.Sign() < 0 && f != LendingRepaid && f != FinancingRepaid {
			return out, model.ErrInvalidValue
		}
		out.Values[f] = c
	}
	return out, nil
}

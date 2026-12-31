package flow

import (
	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportedMargin 是股票单日两融原报，不确定是否在当日标的范围内。
// 金额按人民币元，数量按股。缺键表示未提供，显式空值保留 Missing。
// Symbol 为请求的带市场后缀代码。OriginalCode 为回包原码。
type ReportedMargin struct {
	TradingRow
	OriginalCode string
	Fields       map[MarginField]model.Value
}

var reportedMargin = gc.NewEndpoint[TradingDayQuery, ReportedMargin]("margin.reported_detail", TradingDayQuery.scope)

// ReportedMarginEndpoint 只查询当日单只股票，不推导交易资格或未披露的市场总额。
func ReportedMarginEndpoint() *gc.Endpoint[TradingDayQuery, ReportedMargin] {
	ep := *reportedMargin
	return &ep
}

// WithDisclosure 将原报字段填入有独立披露和身份依据的明细。传入行必须没有字段，
// 其发布日期、统计范围与当日纳入状态不能由抓取时间、返回空表或证券名称推断。
// 历史查询仍需由 QueryMargin 在指定截止时刻选版。
func (r ReportedMargin) WithDisclosure(m MarginInput) (MarginInput, error) {
	q := MarginRequest{Venue: r.ID.Venue, ID: r.ID, Date: r.Day}
	if _, err := q.scope(); err != nil || r.ID.Asset != model.AssetStock || !q.matches(m) || m.Scope.Currency != model.CurrencyCNY || len(m.Fields) > 0 || len(r.Fields) == 0 {
		return MarginInput{}, model.ErrInvalidRequest
	}
	if err := checkDisclosureDate(m.Published, m.Date); err != nil {
		return MarginInput{}, err
	}
	m.Fields = r.Fields
	if _, err := normalizeMargin(m); err != nil {
		return MarginInput{}, err
	}
	return m.clone(), nil
}

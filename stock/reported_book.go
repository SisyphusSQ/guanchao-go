package stock

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportedBookRequest 按完整证券标识取得一次当前原报，仅限已确认人民币的股票。
type ReportedBookRequest struct {
	ID       model.InstrumentID
	Currency model.Currency
}

// ReportedLevel 保留档位的原价和原量。指针为空表示无该列，Missing 表示有列无数。
// Shares 只在单位和每手规格有依据时填写。实报零与没有这一档不同。
type ReportedLevel struct {
	Price, Quantity *ReportedValue
	Shares          *model.Decimal
}

// ReportedBook 的 Snapshot 只含同次响应的身份、时刻、来源和可选报价。
// Bids、Asks 各按原始档号固定存放，首档下标为零。没有序号时 Sequence 为空，
// 不以时间戳去重，也不借另一帧补齐空档。
type ReportedBook struct {
	Snapshot   ReportedQuote
	Sequence   *uint64
	Bids, Asks [5]ReportedLevel
}

var reportedBook = guanchao.NewEndpoint[ReportedBookRequest, ReportedBook]("stock.reported_book", func(q ReportedBookRequest) (guanchao.Scope, error) {
	if !validReportedID(q.ID) || q.Currency != model.CurrencyCNY {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "snapshot"}, nil
})

// ReportedBookEndpoint 返回按原始档号读取单次盘口的入口。核对各档缺报须同时检查返回错误。
func ReportedBookEndpoint() *guanchao.Endpoint[ReportedBookRequest, ReportedBook] {
	ep := *reportedBook
	return &ep
}

// CompareLast 计算买一、卖一分别减去同证券同刻最新价的人民币差额。
// 首档价量不同时为正时该侧为空，不取二档代替。返回差额不表示两份报告是同一帧，
// 也不要求最近成交价落在当前买卖价之间。
func (b ReportedBook) CompareLast(q ReportedQuote) (bid, ask *model.Decimal, err error) {
	s := b.Snapshot
	if !validReportedID(s.ID) || q.ID != s.ID {
		return nil, nil, model.ErrInvalidRequest
	}
	if s.Zone != "Asia/Shanghai" || q.Zone != s.Zone || s.At == nil || q.At == nil || s.At.String() == "" || !q.At.Time().Equal(s.At.Time()) {
		return nil, nil, model.ErrTimeUncertain
	}
	day, e := model.DateAt(s.At.Time(), s.Zone)
	if e != nil || s.Date != day || q.Date != day || s.At.Time().After(s.Received.Time()) || q.At.Time().After(q.Received.Time()) {
		return nil, nil, model.ErrInvalidTime
	}
	last := q.Fields.Last
	if last == nil || last.Number == nil || last.Number.Sign() <= 0 {
		return nil, nil, ErrMissingQuote
	}
	difference := func(level ReportedLevel) (*model.Decimal, error) {
		p, n := level.Price, level.Quantity
		if p == nil || p.Number == nil || p.Number.Sign() <= 0 || n == nil || n.Number == nil || n.Number.Sign() <= 0 {
			return nil, nil
		}
		if p.Unit != model.UnitCurrency || p.Currency != model.CurrencyCNY || last.Unit != p.Unit || last.Currency != p.Currency {
			return nil, model.ErrUnitMismatch
		}
		d, err := p.Number.Sub(*last.Number)
		if err != nil {
			return nil, err
		}
		return &d, nil
	}
	if bid, err = difference(b.Bids[0]); err != nil {
		return nil, nil, err
	}
	if ask, err = difference(b.Asks[0]); err != nil {
		return nil, nil, err
	}
	if bid == nil && ask == nil {
		return nil, nil, ErrBookDepth
	}
	return bid, ask, nil
}

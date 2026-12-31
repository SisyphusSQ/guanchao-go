package meoz

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// NewShares 是历史库新股发行与申购资料，须独立核实权益。
const NewShares Product = "new_share"

// NewShareQuery 只查一只已确认股票。Subscriptions 是申购日闭区间。
// 可选 ListedDay 与区间取交集。Limit 默认 200，最大 6000，Offset 为原始行偏移。
type NewShareQuery struct {
	ID            model.InstrumentID
	Subscriptions model.DateRange
	ListedDay     model.Date `json:",omitempty"`
	Limit, Offset int
}

func (q NewShareQuery) scope() (guanchao.Scope, error) {
	if q.ListedDay != "" && q.ListedDay.Validate() != nil || q.Limit < 0 || q.Limit > 6000 || q.Offset < 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return stockScope(q.ID, &q.Subscriptions)
}

// ReportedNewShare 保留申购日、所报上市日及两项额外日期。
// DeclarationDate 指中签结果公布日期。它与发行公告的首次披露日期无关。
type ReportedNewShare struct {
	NewShare
	DeclarationDate, PaymentDate model.Date `json:",omitempty"`
}

func (r ReportedNewShare) rowScope() (*model.InstrumentID, model.Date, bool) {
	id, d, m := r.NewShare.rowScope()
	return id, d, m || r.DeclarationDate == "" || r.PaymentDate == ""
}

const reportShareFields = shareFields + ",declaration_date,payment_date"

type shareRequest struct {
	Product Product `json:"apiname"`
	Fields  string  `json:"fields"`
	Params  struct {
		Symbol    string `json:"symbols"`
		Market    string `json:"market"`
		Start     string `json:"startdate"`
		End       string `json:"enddate"`
		ListedDay string `json:"listed_date,omitempty"`
		Limit     int    `json:"limit"`
		Offset    int    `json:"offset"`
	} `json:"params"`
}

func permittedShare(body []byte) bool {
	var req shareRequest
	if strictjson.Decode(body, &req) != nil || req.Product != NewShares || req.Fields != reportShareFields {
		return false
	}
	p := req.Params
	code, market, _ := strings.Cut(p.Symbol, ".")
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" || p.Market != market || market != "SH" && market != "SZ" && market != "BJ" {
		return false
	}
	start, e1 := compactDate(p.Start)
	end, e2 := compactDate(p.End)
	_, e3 := compactDate(p.ListedDay)
	return e1 == nil && e2 == nil && start <= end && (p.ListedDay == "" || e3 == nil) && p.Limit >= 1 && p.Limit <= 6000 && p.Offset >= 0
}

func (q NewShareQuery) decode(raw json.RawMessage, cols map[string]int) (ReportedNewShare, error) {
	var r ReportedNewShare
	var cells []json.RawMessage
	if json.Unmarshal(raw, &cells) != nil || len(cells) != len(cols) {
		return r, model.ErrData
	}
	v, err := decodeShareCells(cells, cols)
	if err != nil {
		return r, err
	}
	if v.ID != q.ID {
		return r, model.ErrInvalidInstrumentID
	}
	if !q.Subscriptions.Contains(v.SubscriptionDate) || q.ListedDay != "" && v.ListedDate != q.ListedDay {
		return r, model.ErrInvalidTime
	}
	r.NewShare = v
	for name, dst := range map[string]*model.Date{"declaration_date": &r.DeclarationDate, "payment_date": &r.PaymentDate} {
		var s *string
		if json.Unmarshal(cells[cols[name]], &s) != nil {
			return r, model.ErrData
		}
		if s != nil {
			d, err := compactDate(*s)
			if err != nil || d < r.SubscriptionDate {
				return r, model.ErrInvalidTime
			}
			*dst = d
		}
	}
	return r, nil
}

var newShareEP = guanchao.NewEndpoint[NewShareQuery, ReportedNewShare]("security.reported_new_share", NewShareQuery.scope)

// NewShareEndpoint 读取一页原报，不将申购和上市安排推断为已实施。
func NewShareEndpoint() *guanchao.Endpoint[NewShareQuery, ReportedNewShare] {
	ep := *newShareEP
	return &ep
}

func fetchNewShare(ctx context.Context, origin string, q NewShareQuery) (guanchao.Page[ReportedNewShare], error) {
	m := matrix[ReportedNewShare]{source: "meoz.new_share", fields: strings.Split(reportShareFields, ","), defaultLimit: 200, maxLimit: 6000, decode: q.decode}
	if q.Limit == 0 {
		q.Limit = m.defaultLimit
	}
	req := shareRequest{Product: NewShares, Fields: reportShareFields}
	p := &req.Params
	p.Market = map[model.Venue]string{model.VenueXSHG: "SH", model.VenueXSHE: "SZ", model.VenueBJSE: "BJ"}[q.ID.Venue]
	p.Symbol = q.ID.Code + "." + p.Market
	p.Start, p.End = compact(q.Subscriptions.Start), compact(q.Subscriptions.End)
	p.ListedDay = compact(q.ListedDay)
	p.Limit, p.Offset = q.Limit, q.Offset
	page, err := stockPage(ctx, origin, req, m, Page{Limit: q.Limit, Offset: q.Offset}, &q.Subscriptions)
	unverified(&page.Result)
	return page, err
}

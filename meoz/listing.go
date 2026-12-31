package meoz

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ListingQuery 为公司历史身份已独立确认的一只股票显式选择 L 上市、D 退市或 P 暂停上市。
// 查询的是本次返回的状态，不能指定历史截止日。
type ListingQuery struct {
	ID     model.InstrumentID
	Status string
}

func listingStatus(s string) bool { return s == "L" || s == "D" || s == "P" }

func (q ListingQuery) scope() (guanchao.Scope, error) {
	if !listingStatus(q.Status) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return stockScope(q.ID, nil)
}

// ReportedListing 记录 stockbasic 当次回报。空日期或 nil 表示未提供。
// 上下市日期没有独立公告和生效依据。暂停上市不能说明停复牌区间。
type ReportedListing struct {
	ID                                   model.InstrumentID
	Code, Name, Zone                     string
	FullName, Exchange, Currency, Status *string
	Listed, Delisted                     model.Date `json:",omitempty"`
}

func (v ReportedListing) rowScope() (*model.InstrumentID, model.Date, bool) {
	missing := v.Exchange == nil || v.Currency == nil || v.Listed == "" || v.Status == nil || *v.Status == "D" && v.Delisted == ""
	return &v.ID, "", missing
}

const listingFields = "code,symbol,name,fullname,exchange,curr_type,list_status,list_date,delist_date"

func (q ListingQuery) exchange() string {
	switch q.ID.Venue {
	case model.VenueXSHG:
		return "SSE"
	case model.VenueXSHE:
		return "SZSE"
	default:
		return "BSE"
	}
}

func (q ListingQuery) decode(raw json.RawMessage, cols map[string]int) (ReportedListing, error) {
	var r ReportedListing
	var values []*string
	if json.Unmarshal(raw, &values) != nil || len(values) != len(cols) {
		return r, model.ErrData
	}
	col := func(name string) *string { return values[cols[name]] }
	code, symbol, name := col("code"), col("symbol"), col("name")
	suffix := map[model.Venue]string{model.VenueXSHG: ".SH", model.VenueXSHE: ".SZ", model.VenueBJSE: ".BJ"}[q.ID.Venue]
	if symbol == nil || *symbol != q.ID.Code || code == nil || *code != q.ID.Code+suffix {
		return r, model.ErrInvalidInstrumentID
	}
	if name == nil || strings.TrimSpace(*name) == "" {
		return r, model.ErrData
	}
	r = ReportedListing{ID: q.ID, Code: *code, Zone: "Asia/Shanghai", Name: *name, FullName: col("fullname"), Exchange: col("exchange"), Currency: col("curr_type"), Status: col("list_status")}
	if r.Exchange != nil && *r.Exchange != q.exchange() || r.Status != nil && *r.Status != q.Status {
		return r, model.ErrProtocol
	}
	if r.Currency != nil && *r.Currency != "CNY" {
		return r, model.ErrInvalidValue
	}
	for k, dst := range map[string]*model.Date{"list_date": &r.Listed, "delist_date": &r.Delisted} {
		if s := col(k); s != nil {
			d, err := compactDate(*s)
			if err != nil {
				return r, model.ErrInvalidTime
			}
			*dst = d
		}
	}
	if r.Delisted != "" && r.Delisted < r.Listed {
		return r, model.ErrInvalidTime
	}
	return r, nil
}

var listingEP = guanchao.NewEndpoint[ListingQuery, ReportedListing]("security.reported_listing", ListingQuery.scope)

// ListingEndpoint 读取当次单券的上退市资料，不据此生成历史事件。
func ListingEndpoint() *guanchao.Endpoint[ListingQuery, ReportedListing] {
	ep := *listingEP
	return &ep
}

func fetchListing(ctx context.Context, origin string, q ListingQuery) (guanchao.Page[ReportedListing], error) {
	req := stockRequest{Product: StockBasics, Fields: listingFields, Params: stockParams{Symbol: q.ID.Code, Exchange: q.exchange(), Status: q.Status}}
	m := matrix[ReportedListing]{source: "meoz.stockbasic", fields: strings.Split(listingFields, ","), decode: q.decode}
	page, err := stockPage(ctx, origin, req, m, Page{}, nil)
	if err != nil {
		return page, err
	}
	out := &page.Result
	if len(out.Records) > 1 {
		out.Records = nil
		out.Completeness = model.Failed
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: "listing", Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)})
	}
	return page, nil
}

// NameChangeQuery 请求已核准的一只股票在公告日闭区间内的名称段。
// Limit 默认 500，最多 2000。Offset 是同一数据版本中的原始行偏移。
type NameChangeQuery struct {
	ID            model.InstrumentID
	Announcements model.DateRange
	Limit, Offset int
}

func (q NameChangeQuery) scope() (guanchao.Scope, error) {
	if q.Limit < 0 || q.Limit > 2000 || q.Offset < 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return stockScope(q.ID, &q.Announcements)
}

var namesEP = guanchao.NewEndpoint[NameChangeQuery, NameChange]("security.reported_names", NameChangeQuery.scope)

// NameChangeEndpoint 返回一页原报，不把名称段推断为连续完整的证券历史。
func NameChangeEndpoint() *guanchao.Endpoint[NameChangeQuery, NameChange] { ep := *namesEP; return &ep }

func fetchNames(ctx context.Context, origin string, q NameChangeQuery) (guanchao.Page[NameChange], error) {
	m := nameMatrix()
	if q.Limit == 0 {
		q.Limit = m.defaultLimit
	}
	req := stockRequest{Product: NameChanges, Fields: nameFields, Params: stockParams{Symbol: q.ID.Code, AnnStart: compact(q.Announcements.Start), AnnEnd: compact(q.Announcements.End), Limit: q.Limit, Offset: q.Offset}}
	m.decode = func(raw json.RawMessage, cols map[string]int) (NameChange, error) {
		v, err := decodeName(raw, cols)
		if err != nil {
			return v, err
		}
		if v.ID != q.ID {
			return v, model.ErrInvalidInstrumentID
		}
		if v.Announced != "" && !q.Announcements.Contains(v.Announced) {
			return v, model.ErrInvalidTime
		}
		return v, nil
	}
	page, err := stockPage(ctx, origin, req, m, Page{Limit: q.Limit, Offset: q.Offset}, &q.Announcements)
	unverified(&page.Result)
	return page, err
}

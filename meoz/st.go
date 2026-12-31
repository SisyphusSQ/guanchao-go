package meoz

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// StockDayQuery 查询一个已核证券身份及代码有效期的交易日。上游只返回裸码。
// 北市 920 在存量换码前仅接受已确认原生发行的代码，须显式设置 Original920。
type StockDayQuery struct {
	ID          model.InstrumentID
	Day         model.Date
	Original920 bool
}

func (q StockDayQuery) scope() (guanchao.Scope, error) {
	s, err := stockScope(q.ID, &model.DateRange{Start: q.Day, End: q.Day})
	if err != nil {
		return s, err
	}
	if q.ID.Venue != model.VenueBJSE {
		if q.Original920 {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return s, nil
	}
	c := q.ID.Code
	switch {
	case strings.HasPrefix(c, "920"):
		if q.Day >= "2025-10-09" || q.Original920 && q.Day >= "2024-05-30" {
			return s, nil
		}
	case strings.HasPrefix(c, "43") || strings.HasPrefix(c, "83") || strings.HasPrefix(c, "87"):
		if !q.Original920 && q.Day >= "2021-11-15" && q.Day < "2025-10-09" {
			return s, nil
		}
	}
	return guanchao.Scope{}, model.ErrUnsupported
}

func (q StockDayQuery) params() stockParams {
	return stockParams{Symbol: q.ID.Code, End: compact(q.Day)}
}

// ReportedST 保留 st 返回的五列和按请求核准的 ID。Type 与 Name 独立，nil 表示未报。
// 不能从某日的标记推断正式原因、实施日期、撤销或当日可交易性。
type ReportedST struct {
	ID                   model.InstrumentID
	Symbol, Zone         string
	Day                  model.Date
	Name, Type, TypeName *string
}

func (r ReportedST) rowScope() (*model.InstrumentID, model.Date, bool) {
	return &r.ID, r.Day, r.Name == nil || r.Type == nil || r.TypeName == nil
}

const stFields = "tradedate,symbol,name,type,type_name"

func (q StockDayQuery) decodeST(raw json.RawMessage, cols map[string]int) (ReportedST, error) {
	var v []*string
	var r ReportedST
	if json.Unmarshal(raw, &v) != nil || len(v) != len(cols) {
		return r, model.ErrData
	}
	sym := v[cols["symbol"]]
	if sym == nil || *sym != q.ID.Code {
		return r, model.ErrInvalidInstrumentID
	}
	if day := v[cols["tradedate"]]; day == nil || *day != compact(q.Day) {
		return r, model.ErrInvalidTime
	}
	r = ReportedST{ID: q.ID, Symbol: *sym, Zone: "Asia/Shanghai", Day: q.Day, Name: v[cols["name"]], Type: v[cols["type"]], TypeName: v[cols["type_name"]]}
	if r.Type != nil && *r.Type != "ST" && *r.Type != "*ST" {
		return r, model.ErrProtocol
	}
	if r.Name != nil && strings.TrimSpace(*r.Name) == "" || r.TypeName != nil && strings.TrimSpace(*r.TypeName) == "" {
		return r, model.ErrData
	}
	return r, nil
}

var stEP = guanchao.NewEndpoint[StockDayQuery, ReportedST]("security.reported_st", StockDayQuery.scope)

// STEndpoint 返回当次指定日期的标记，不合成警示事件或撤销链。
func STEndpoint() *guanchao.Endpoint[StockDayQuery, ReportedST] { ep := *stEP; return &ep }

func fetchST(ctx context.Context, origin string, q StockDayQuery) (guanchao.Page[ReportedST], error) {
	return dayPage(ctx, origin, q, STFlags, stFields, q.decodeST)
}

func dayPage[T matrixRow](ctx context.Context, origin string, q StockDayQuery, product Product, fields string, decode func(json.RawMessage, map[string]int) (T, error)) (guanchao.Page[T], error) {
	req := stockRequest{Product: product, Fields: fields, Params: q.params()}
	m := matrix[T]{source: "meoz." + string(product), fields: strings.Split(fields, ","), decode: decode}
	out, err := stockPage(ctx, origin, req, m, Page{}, &model.DateRange{Start: q.Day, End: q.Day})
	unverified(&out.Result)
	return out, err
}

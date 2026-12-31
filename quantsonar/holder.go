package quantsonar

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// HolderCounts 为股东户数原报。
const HolderCounts Product = "shareholders"

// HolderQuery 按单只股票的统计截止日取数。统计日不能证明披露时间。
type HolderQuery struct {
	ID  model.InstrumentID
	End model.Date
}

func (q HolderQuery) describe() (guanchao.Scope, error) {
	if _, err := symbol(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	if q.End.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "report", Dates: &model.DateRange{Start: q.End, End: q.End}}, nil
}

// HolderCount 的 Count 按户计。同一统计日多报分列，不假定账户合并方法。
type HolderCount struct {
	HolderQuery
	Symbol, Zone string
	Announced    model.Date `json:",omitempty"`
	Count        int64
}

var holderEP = guanchao.NewEndpoint[HolderQuery, HolderCount]("holder.reported_households", HolderQuery.describe)

// HolderCountEndpoint 查股东户数，不将当前户数填入缺失历史。
func HolderCountEndpoint() *guanchao.Endpoint[HolderQuery, HolderCount] { ep := *holderEP; return &ep }

func fetchCounts(ctx context.Context, q HolderQuery, cursor string) (guanchao.Page[HolderCount], error) {
	if cursor != "" {
		return guanchao.Page[HolderCount]{}, guanchao.ErrCursor
	}
	sym, _ := symbol(q.ID)
	day := strings.ReplaceAll(string(q.End), "-", "")
	params := url.Values{"symbol": {sym}, "enddate": {day}}
	sc, _ := q.describe()
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: sc.Dates}}
	return rows(ctx, "/v1/market/shareholders", params, meta, 6000, func(raw json.RawMessage) (HolderCount, error) {
		var h struct {
			Symbol string
			End    string          `json:"end_date"`
			Ann    string          `json:"ann_date"`
			Count  json.RawMessage `json:"holder_num"`
		}
		v := HolderCount{HolderQuery: q, Symbol: sym, Zone: "Asia/Shanghai"}
		if strictjson.DecodeExtensible(raw, &h) != nil || h.Symbol != sym || h.End != day {
			return v, model.ErrProtocol
		}
		n, err := number(h.Count, "", "")
		if err != nil || n.Number == nil {
			return v, model.ErrProtocol
		}
		d := n.Number.Rat()
		if !d.IsInt() || d.Sign() < 0 || !d.Num().IsInt64() {
			return v, model.ErrData
		}
		v.Count = d.Num().Int64()
		v.Announced, err = date(h.Ann)
		if err == nil && v.Announced != "" && v.Announced < q.End {
			return v, model.ErrInvalidTime
		}
		return v, err
	})
}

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

// DisclosureDates 为财报披露日历，不能单独作为正式报告或更正链。
const DisclosureDates Product = "disclosure_date"

// DisclosureDateQuery 查询单只股票的日历，可按实际披露日筛选。
type DisclosureDateQuery struct {
	ID     model.InstrumentID
	Actual model.Date
}

func (q DisclosureDateQuery) describe() (guanchao.Scope, error) {
	if _, err := symbol(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	s := guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "event"}
	if q.Actual != "" {
		if q.Actual.Validate() != nil {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		s.Dates = &model.DateRange{Start: q.Actual, End: q.Actual}
	}
	return s, nil
}

// DisclosureDate 保留首次公告日、预约、实际披露、更正四类原报。
// 缺失日期留空。更正日期不表明更正了报表内容，也不代表当日盘中可见。
type DisclosureDate struct {
	ID                                   model.InstrumentID
	Symbol, Zone                         string
	PeriodEnd                            model.Date
	Announced, Planned, Actual, Modified model.Date `json:",omitempty"`
}

var disclosureDateEndpoint = guanchao.NewEndpoint[DisclosureDateQuery, DisclosureDate]("finance.disclosure_dates", DisclosureDateQuery.describe)

// DisclosureDateEndpoint 返回授权产品的日历端点，不自动触发文档下载。
func DisclosureDateEndpoint() *guanchao.Endpoint[DisclosureDateQuery, DisclosureDate] {
	ep := *disclosureDateEndpoint
	return &ep
}

func fetchDisclosureDates(ctx context.Context, q DisclosureDateQuery, cursor string) (guanchao.Page[DisclosureDate], error) {
	if cursor != "" {
		return guanchao.Page[DisclosureDate]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	sym, _ := symbol(q.ID)
	params := url.Values{"symbol": {sym}}
	if q.Actual != "" {
		params.Set("actual_date", strings.ReplaceAll(string(q.Actual), "-", ""))
	}
	scope, _ := q.describe()
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: scope.Dates}}
	return rows(ctx, "/v1/financials/disclosure-date", params, meta, 20000, func(raw json.RawMessage) (DisclosureDate, error) {
		var r struct {
			Symbol   string `json:"symbol"`
			End      string `json:"end_date"`
			Ann      string `json:"ann_date"`
			Pre      string `json:"pre_date"`
			Actual   string `json:"actual_date"`
			Modified string `json:"modify_date"`
		}
		v := DisclosureDate{ID: q.ID, Symbol: sym, Zone: "Asia/Shanghai"}
		if strictjson.DecodeExtensible(raw, &r) != nil || r.Symbol != sym || r.End == "" {
			return v, model.ErrProtocol
		}
		for _, p := range []struct {
			text string
			to   *model.Date
		}{
			{r.End, &v.PeriodEnd}, {r.Ann, &v.Announced}, {r.Pre, &v.Planned}, {r.Actual, &v.Actual}, {r.Modified, &v.Modified},
		} {
			d, err := date(p.text)
			if err != nil {
				return v, err
			}
			*p.to = d
		}
		if q.Actual != "" && v.Actual != q.Actual {
			return v, model.ErrProtocol
		}
		return v, nil
	})
}

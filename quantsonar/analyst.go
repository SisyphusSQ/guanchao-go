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

// AnalystReports 是券商研报预测产品，与公司业绩预告及供应商汇总分别授权。
const AnalystReports Product = "analyst_reports"

// AnalystQuery 按单只股票和研报日期闭区间读取。ConfirmedCNY 要求已核实
// 该时期证券身份和预测金额的人民币计量，不能仅根据境内挂牌推断。
type AnalystQuery struct {
	ID           model.InstrumentID
	Dates        model.DateRange
	ConfirmedCNY bool
}

func (q AnalystQuery) describe() (guanchao.Scope, error) {
	if !q.ConfirmedCNY || q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if _, err := symbol(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "event", Dates: &q.Dates}, nil
}

// AnalystReport 为一条机构预测。Quarter、Rating 及 Updated 保留原始文本，
// 不能据此推定实际财年、评级体系或公开时刻。金额按万元，每股收益按元。
// 估值、比率及目标价只保留原数，不擅自换算或套用每股收益的单位。
type AnalystReport struct {
	ID                                                    model.InstrumentID
	Symbol, Name, Zone                                    string
	ReportDate                                            model.Date
	Title, Type, Class, Institution, Author               string
	Quarter, Rating, Updated                              string
	Revenue, OperatingProfit, TotalProfit, NetProfit, EPS model.Value
	PE, DividendYield, ROE, EVToEBITDA                    *model.Decimal
	MinPrice, MaxPrice                                    *model.Decimal
}

var analystEP = guanchao.NewEndpoint[AnalystQuery, AnalystReport]("research.reported_analyst", AnalystQuery.describe)

// AnalystReportEndpoint 返回研报日期范围内的机构原报，不合并同日或同名报告。
func AnalystReportEndpoint() *guanchao.Endpoint[AnalystQuery, AnalystReport] {
	ep := *analystEP
	return &ep
}

func fetchAnalystReports(ctx context.Context, q AnalystQuery, cursor string) (guanchao.Page[AnalystReport], error) {
	if cursor != "" {
		return guanchao.Page[AnalystReport]{}, guanchao.ErrCursor
	}
	sym, _ := symbol(q.ID)
	compact := func(d model.Date) string { return strings.ReplaceAll(string(d), "-", "") }
	params := url.Values{"symbol": {sym}, "start_date": {compact(q.Dates.Start)}, "end_date": {compact(q.Dates.End)}}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}}
	return rows(ctx, "/v1/financials/analyst-reports", params, meta, 20000, func(raw json.RawMessage) (AnalystReport, error) {
		var fields earningsFields
		v := AnalystReport{ID: q.ID, Zone: "Asia/Shanghai"}
		if strictjson.DecodeExtensible(raw, &fields) != nil {
			return v, model.ErrProtocol
		}
		var day string
		for k, dst := range map[string]*string{
			"symbol": &v.Symbol, "name": &v.Name, "report_date": &day, "report_title": &v.Title, "report_type": &v.Type, "classify": &v.Class,
			"org_name": &v.Institution, "author_name": &v.Author, "quarter": &v.Quarter, "rating": &v.Rating, "create_time": &v.Updated,
		} {
			value, err := fields.text(k)
			if err != nil {
				return v, err
			}
			*dst = value
		}
		if v.Symbol != sym || strings.TrimSpace(v.Institution) == "" {
			return v, model.ErrProtocol
		}
		var err error
		if v.ReportDate, err = date(day); err != nil || !q.Dates.Contains(v.ReportDate) {
			return v, model.ErrInvalidTime
		}
		if err = fields.values(model.UnitTenThousand, model.CurrencyCNY, map[string]*model.Value{
			"op_rt": &v.Revenue, "op_pr": &v.OperatingProfit, "tp": &v.TotalProfit, "np": &v.NetProfit,
		}); err != nil {
			return v, err
		}
		if v.EPS, err = number(fields["eps"], model.UnitCurrency, model.CurrencyCNY); err != nil {
			return v, err
		}
		for k, dst := range map[string]**model.Decimal{
			"pe": &v.PE, "rd": &v.DividendYield, "roe": &v.ROE, "ev_ebitda": &v.EVToEBITDA, "min_price": &v.MinPrice, "max_price": &v.MaxPrice,
		} {
			value, err := number(fields[k], "", "")
			if err != nil {
				return v, err
			}
			*dst = value.Number
		}
		if v.MinPrice != nil && v.MaxPrice != nil && v.MinPrice.Cmp(*v.MaxPrice) > 0 {
			return v, model.ErrData
		}
		return v, nil
	})
}

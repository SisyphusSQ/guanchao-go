package quantsonar

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/fund"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// ETFNetValues 为本人已获权的沪深 ETF 净值产品。
const ETFNetValues Product = "nav"

// ETFDailyQuery 指定已核实的场内 ETF、金额币种和递增且不重复的业务日。
type ETFDailyQuery struct {
	ID       model.InstrumentID
	Currency model.Currency
	Days     []model.Date
}

func (q ETFDailyQuery) describe() (guanchao.Scope, error) {
	dates, err := fundseries.Range(q.Days)
	if err != nil || q.Currency.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if err = fundseries.Candidate(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &dates}, nil
}

func etfSymbol(id model.InstrumentID) string {
	if id.Venue == model.VenueXSHG {
		return id.Code + ".SH"
	}
	return id.Code + ".SZ"
}

func (q ETFDailyQuery) period() (url.Values, model.Provenance) {
	span := &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}
	args := url.Values{"symbol": {etfSymbol(q.ID)}, "start_date": {strings.ReplaceAll(string(span.Start), "-", "")}, "end_date": {strings.ReplaceAll(string(span.End), "-", "")}}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: span}}
	return args, meta
}

func registerETFDaily[T any](c *guanchao.Client, ep *guanchao.Endpoint[ETFDailyQuery, T], fetch func(context.Context, ETFDailyQuery, string) (guanchao.Page[T], error)) error {
	var scopes []guanchao.Scope
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Granularity: "day"})
	}
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

// ETFNAV 中 AccumulatedDividend 是累计分红原数，Adjusted 是复权单位净值。
// 两个资产字段的统计范围和倍率须另核。UpdateFlag 没有独立更正时间。
type ETFNAV struct {
	fund.ReportedNAV
	Symbol, UpdateFlag                                     string
	AccumulatedDividend, Adjusted, NetAsset, TotalNetAsset *model.Decimal
}

var etfNAVEndpoint = guanchao.NewEndpoint[ETFDailyQuery, ETFNAV]("etf.reported_nav", ETFDailyQuery.describe)

// ETFNAVEndpoint 按净值日精确匹配原报，不将公告日解释为当日零点已知。
func ETFNAVEndpoint() *guanchao.Endpoint[ETFDailyQuery, ETFNAV] { ep := *etfNAVEndpoint; return &ep }

func fetchETFNAV(ctx context.Context, q ETFDailyQuery, cursor string) (guanchao.Page[ETFNAV], error) {
	if cursor != "" {
		return guanchao.Page[ETFNAV]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args, meta := q.period()
	page, err := rows(ctx, "/v1/etf/nav", args, meta, 6000, func(raw json.RawMessage) (ETFNAV, error) {
		var m map[string]json.RawMessage
		var symbol, nav, ann string
		var v ETFNAV
		if strictjson.DecodeExtensible(raw, &m) != nil || json.Unmarshal(m["symbol"], &symbol) != nil || symbol != args.Get("symbol") || json.Unmarshal(m["nav_date"], &nav) != nil {
			return v, model.ErrProtocol
		}
		if a := m["ann_date"]; a != nil && json.Unmarshal(a, &ann) != nil {
			return v, model.ErrProtocol
		}
		day, err := date(nav)
		if err != nil || day == "" {
			return v, model.ErrInvalidTime
		}
		announced, err := date(ann)
		if err != nil || announced != "" && announced < day {
			return v, model.ErrInvalidTime
		}
		v.ReportedNAV = fund.ReportedNAV{Code: q.ID.Code, Venue: q.ID.Venue, Currency: q.Currency, Zone: "Asia/Shanghai", Day: day, Announced: announced}
		v.Symbol = symbol
		for key, dst := range map[string]**model.Decimal{"unit_nav": &v.Unit, "accum_nav": &v.Cumulative, "accum_div": &v.AccumulatedDividend, "adj_nav": &v.Adjusted, "net_asset": &v.NetAsset, "total_netasset": &v.TotalNetAsset} {
			n, err := number(m[key], "", "")
			if err != nil {
				return v, err
			}
			*dst = n.Number
		}
		if f := m["update_flag"]; f != nil && json.Unmarshal(f, &v.UpdateFlag) != nil {
			var n json.Number
			if json.Unmarshal(f, &n) != nil {
				return v, model.ErrProtocol
			}
			v.UpdateFlag = n.String()
		}
		return v, nil
	})
	if err != nil {
		return page, err
	}
	fundseries.Select(&page.Result, q.Days, fund.MissingNAV, func(v ETFNAV, today model.Date) (model.Date, error) {
		if v.Unit != nil && v.Unit.Sign() <= 0 || v.Cumulative != nil && v.Cumulative.Sign() <= 0 {
			return v.Day, fund.InvalidNAV
		}
		if v.Announced == "" || v.Announced > today {
			return v.Day, model.ErrTimeUncertain
		}
		if v.Unit == nil || v.Cumulative == nil {
			return v.Day, fund.MissingNAV
		}
		return v.Day, nil
	})
	return page, nil
}

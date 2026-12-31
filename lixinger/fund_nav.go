package lixinger

import (
	"context"
	"encoding/json"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// FundNetValues 是基金单位净值产品。
	FundNetValues Product = "fund/net-value"
	// FundTotalNetValues 是基金累计净值产品，权限独立。
	FundTotalNetValues Product = "fund/total-net-value"
)

// FundDailyQuery 指定已核对的来源原码、币种、递增且不重复的业务日及单次行数上限。
// 来源按首尾闭区间返回最近 Limit 行，跨度不超过十年。不会为缺日另发请求。
type FundDailyQuery struct {
	Code     string
	Currency model.Currency
	Days     []model.Date
	Limit    int
}

var dailyFund = guanchao.Scope{Market: model.MarketCN, Asset: model.AssetFund, Granularity: "day"}

func (q FundDailyQuery) describe() (guanchao.Scope, error) {
	period, err := fundseries.Range(q.Days)
	if err != nil || !fundCode(q.Code) || q.Currency.Validate() != nil || q.Limit < 1 || overTenYears(period) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := dailyFund
	s.Dates = &period
	return s, nil
}

// FundNAV 保留单个产品的原报。BackwardComplexFactor 为来源后复权因子，不能替作累计净值。
type FundNAV struct {
	fund.ReportedNAV
	Echoed                bool // 是否有与请求一致的代码回显。
	BackwardComplexFactor *model.Decimal
}

var unitEndpoint = guanchao.NewEndpoint[FundDailyQuery, FundNAV]("fund.reported_unit", FundDailyQuery.describe)
var totalEndpoint = guanchao.NewEndpoint[FundDailyQuery, FundNAV]("fund.reported_cumulative", FundDailyQuery.describe)

// FundNetValueEndpoint 只查询单位净值和原报后复权因子。
func FundNetValueEndpoint() *guanchao.Endpoint[FundDailyQuery, FundNAV] {
	ep := *unitEndpoint
	return &ep
}

// FundTotalNetValueEndpoint 只查询累计净值。
func FundTotalNetValueEndpoint() *guanchao.Endpoint[FundDailyQuery, FundNAV] {
	ep := *totalEndpoint
	return &ep
}

func registerNAV(c *guanchao.Client, p Product) error {
	ep := FundNetValueEndpoint()
	if p == FundTotalNetValues {
		ep = FundTotalNetValueEndpoint()
	}
	fetch := func(ctx context.Context, q FundDailyQuery, cursor string) (guanchao.Page[FundNAV], error) {
		s, _ := q.describe()
		page, err := historyRows(ctx, p, q.Code, *s.Dates, q.Limit, cursor, func(raw json.RawMessage) (FundNAV, error) {
			var x struct {
				Date                                           string
				StockCode                                      string
				NetValue, TotalNetValue, BackwardComplexFactor json.RawMessage
			}
			var v FundNAV
			if json.Unmarshal(raw, &x) != nil || x.StockCode != "" && x.StockCode != q.Code {
				return v, model.ErrProtocol
			}
			d, err := date(x.Date)
			if err != nil || d == "" {
				return v, model.ErrInvalidTime
			}
			v.Echoed = x.StockCode != ""
			v.ReportedNAV = fund.ReportedNAV{Code: q.Code, Day: d, Zone: zone, Currency: q.Currency}
			if p == FundTotalNetValues {
				v.Cumulative, err = decimal(x.TotalNetValue)
			} else {
				v.Unit, err = decimal(x.NetValue)
				if err == nil {
					v.BackwardComplexFactor, err = decimal(x.BackwardComplexFactor)
				}
			}
			return v, err
		})
		if err != nil {
			return page, err
		}
		fundseries.Select(&page.Result, q.Days, fund.MissingNAV, func(v FundNAV, _ model.Date) (model.Date, error) {
			n := v.Unit
			if p == FundTotalNetValues {
				n = v.Cumulative
			}
			if n == nil {
				return v.Day, fund.MissingNAV
			}
			if n.Sign() <= 0 || v.BackwardComplexFactor != nil && v.BackwardComplexFactor.Sign() <= 0 {
				return v.Day, fund.InvalidNAV
			}
			return v.Day, nil
		})
		return page, nil
	}
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, []guanchao.Scope{dailyFund}, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

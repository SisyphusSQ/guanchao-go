package lixinger

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// FundHoldings 是大陆公募基金持股产品。主代码和各子代码可能返回同一份组合。
const FundHoldings Product = "fund/shareholdings"

// FundHoldingQuery 请求来源原码在一个持仓日的资料，Limit 限制本次读取行数。
type FundHoldingQuery struct {
	Code  string
	Day   model.Date
	Limit int
}

func (q FundHoldingQuery) describe() (guanchao.Scope, error) {
	if !fundCode(q.Code) || q.Day.Validate() != nil || q.Limit < 1 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	scope := dailyFund
	scope.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return scope, nil
}

// FundHolding 原样保留股数、市值、占基金净值比的来源数值，不假定金额币种或倍率。
// Code 是请求中的基金代码，Stock 是响应中的持仓证券地区和原码。Day 不是公告日。
type FundHolding struct {
	Code, Zone                         string
	Day                                model.Date
	Stock                              fund.HoldingCode
	Holdings, MarketCap, NetValueRatio *model.Decimal
}

var fundHoldingEndpoint = guanchao.NewEndpoint[FundHoldingQuery, FundHolding]("fund.reported_holdings", FundHoldingQuery.describe)

// FundHoldingEndpoint 查询单日原报。来源没有逐行声明报告版本、公开时间或披露范围。
func FundHoldingEndpoint() *guanchao.Endpoint[FundHoldingQuery, FundHolding] {
	ep := *fundHoldingEndpoint
	return &ep
}

func fetchFundHoldings(ctx context.Context, q FundHoldingQuery, cursor string) (guanchao.Page[FundHolding], error) {
	period := model.DateRange{Start: q.Day, End: q.Day}
	page, err := historyRows(ctx, FundHoldings, q.Code, period, q.Limit, cursor, func(raw json.RawMessage) (FundHolding, error) {
		var x struct {
			Date, StockCode, StockAreaCode     string
			Holdings, MarketCap, NetValueRatio json.RawMessage
		}
		var v FundHolding
		if json.Unmarshal(raw, &x) != nil || strings.TrimSpace(x.StockCode) == "" || strings.TrimSpace(x.StockAreaCode) == "" {
			return v, model.ErrProtocol
		}
		day, err := date(x.Date)
		if err != nil || day != q.Day {
			return v, model.ErrInvalidTime
		}
		v = FundHolding{Code: q.Code, Zone: zone, Day: day, Stock: fund.HoldingCode{Market: x.StockAreaCode, Code: x.StockCode}}
		if v.Holdings, err = decimal(x.Holdings); err != nil {
			return v, err
		}
		if v.MarketCap, err = decimal(x.MarketCap); err != nil {
			return v, err
		}
		v.NetValueRatio, err = decimal(x.NetValueRatio)
		return v, err
	})
	if err == nil {
		fundseries.Positions(&page.Result, func(v FundHolding) fundseries.Position {
			return fundseries.Position{Period: v.Day, Area: v.Stock.Market, Code: v.Stock.Code, Numbers: []*model.Decimal{v.Holdings, v.MarketCap, v.NetValueRatio}}
		})
	}
	return page, err
}

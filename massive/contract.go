package massive

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Query 同时指明来源简码、完整交割年月 YYYY-MM 和按美国交易日查询的资料日期。
// 例如 CLF6 既可能表示 2026 年 1 月，也可能表示其它十年的 1 月。
type Query struct {
	Ticker, Delivery string
	Day              model.Date
}

// Terms 沿用标准合约规则。Currency 和 Per 表示每一计价单位的币种和分母。
// Size 是一份标准合约包含的单位数，不乘入原报价格。Zone 为场次时区。
type Terms struct {
	Product  string
	Venue    model.Venue
	Currency model.Currency
	Per      string
	Size     int
	Zone     string
}

var products = map[string]Terms{
	"GC": {"GC", COMEX, model.CurrencyUSD, "troy_ounce", 100, "America/Chicago"},
	"HG": {"HG", COMEX, model.CurrencyUSD, "pound", 25000, "America/Chicago"},
	"CL": {"CL", NYMEX, model.CurrencyUSD, "barrel", 1000, "America/Chicago"},
}

// expected 只核末交易日所属月，不推算休市调整后的某一天。
func (q Query) expected() (Terms, string, error) {
	if len(q.Ticker) != 4 || q.Day.Validate() != nil {
		return Terms{}, "", model.ErrInvalidRequest
	}
	spec, ok := products[q.Ticker[:2]]
	if !ok {
		return Terms{}, "", model.ErrUnsupported
	}
	month, err := time.Parse("2006-01", q.Delivery)
	if err != nil || month.Year() < 1 || q.Ticker[2] != "FGHJKMNQUVXZ"[month.Month()-1] || q.Ticker[3] != q.Delivery[3] {
		return Terms{}, "", model.ErrInvalidRequest
	}
	if q.Day < "2017-04-03" {
		return Terms{}, "", model.ErrNotCovered
	}
	if spec.Product == "CL" {
		month = month.AddDate(0, -1, 0)
	}
	return spec, month.Format("2006-01"), nil
}

func (q Query) describe() (guanchao.Scope, error) {
	spec, _, err := q.expected()
	if err != nil {
		return guanchao.Scope{}, err
	}
	s := scope(spec.Venue)
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
}

// Contract 以资料日为准。末交易日与最终结算日分别保留。
// 完整年份不能只靠简码判定。Terms 取自明确匹配的标准合约规则，而非账户返回的报价。
type Contract struct {
	Query
	Terms
	Active                                *bool
	FirstTrade, LastTrade, SettlementDate *model.Date
	Type, ProviderID                      string
	Received                              model.Instant
	Truncated                             bool
}

var contractEndpoint = guanchao.NewEndpoint[Query, Contract]("commodity.contract", Query.describe)

// ContractEndpoint 只查询一个指定合约在指定日期的档案。身份冲突时拒收。
func ContractEndpoint() *guanchao.Endpoint[Query, Contract] {
	ep := *contractEndpoint
	return &ep
}

type rawContract struct {
	Ticker     string      `json:"ticker"`
	Date       model.Date  `json:"date"`
	Product    string      `json:"product_code"`
	Venue      model.Venue `json:"trading_venue"`
	Type       string      `json:"type"`
	Active     *bool       `json:"active"`
	First      *model.Date `json:"first_trade_date"`
	Last       *model.Date `json:"last_trade_date"`
	Settlement *model.Date `json:"settlement_date"`
	ProviderID string      `json:"provider_id"`
}

// conflict 检查返回中已知的身份和日期关系，不把字段缺失当成明确矛盾。
func (c Contract) conflict(spec Terms, lastMonth string) bool {
	if c.Terms != spec || c.Type != "" && c.Type != "single" {
		return true
	}
	if c.LastTrade != nil && (c.LastTrade.Validate() != nil || string(*c.LastTrade)[:7] != lastMonth) {
		return true
	}
	if c.FirstTrade != nil && (c.FirstTrade.Validate() != nil || c.LastTrade != nil && *c.FirstTrade > *c.LastTrade) {
		return true
	}
	if final := c.SettlementDate; final != nil {
		if final.Validate() != nil || c.FirstTrade != nil && *final < *c.FirstTrade || c.Active != nil && *c.Active && *final < c.Day {
			return true
		}
	}
	if c.Active == nil {
		return false
	}
	if c.FirstTrade != nil && *c.FirstTrade > c.Day || c.LastTrade != nil && *c.LastTrade < c.Day {
		return *c.Active
	}
	return !*c.Active && c.FirstTrade != nil && c.LastTrade != nil
}

func contract(ctx context.Context, q Query, cursor string) (guanchao.Page[Contract], error) {
	spec, month, err := q.expected()
	if err != nil {
		return guanchao.Page[Contract]{}, err
	}
	params := url.Values{"ticker": {q.Ticker}, "date": {string(q.Day)}, "product_code": {spec.Product}, "limit": {"2"}}
	return one(ctx, cursor, "contracts", params, q.Day, func(raw json.RawMessage, r *model.Result[Contract], _ bool) (Contract, error) {
		var row rawContract
		if json.Unmarshal(raw, &row) != nil {
			return Contract{}, model.ErrProtocol
		}
		if row.Date != q.Day || row.Ticker != q.Ticker || row.Product != spec.Product || row.Venue != spec.Venue {
			return Contract{}, model.ErrData
		}
		c := Contract{Query: q, Terms: spec, FirstTrade: row.First, LastTrade: row.Last, SettlementDate: row.Settlement,
			Active: row.Active, Type: row.Type, ProviderID: row.ProviderID, Received: *r.Meta.Collected, Truncated: len(r.Failures) > 0}
		if c.conflict(spec, month) {
			return Contract{}, model.ErrData
		}
		if c.FirstTrade == nil {
			fail(r, "first_trade_date", model.ErrNotCovered)
		}
		if c.LastTrade == nil {
			fail(r, "last_trade_date", model.ErrNotCovered)
		}
		if c.SettlementDate == nil {
			fail(r, "settlement_date", model.ErrNotCovered)
		}
		if c.Active == nil {
			fail(r, "active", model.ErrNotCovered)
		}
		if c.Day >= "2025-03-12" {
			if c.Type == "" {
				fail(r, "type", model.ErrNotCovered)
			}
			if c.ProviderID == "" {
				fail(r, "provider_id", model.ErrNotCovered)
			}
		}
		return c, nil
	})
}

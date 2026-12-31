package quantsonar

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ConnectHoldingQuery 限单只已核实股票。北向按身份生成原码，Symbol 留空。
// 南向必填已核实的精确供应商原码，不补零、拼接后缀或按历史别名重试。
type ConnectHoldingQuery struct {
	ID     model.InstrumentID
	Symbol string
	Dates  model.DateRange
}

// ConnectHoldingReport 是持股截面原报，不是期间增减或交易额。Disclosure 仅按
// trade_date 查当时制度，不能确定统计期或可见时间。南向产品说明滞后一个交易日。
// 缺列或无效数字为 nil，显式 null 为 MissingEmpty。
type ConnectHoldingReport struct {
	ID                     model.InstrumentID
	Symbol, Name, Exchange string
	TradeDate              model.Date
	Disclosure             flow.ConnectDisclosure
	Shares, RatioPercent   *model.Value
}

func (q ConnectHoldingQuery) north() (guanchao.Scope, error) {
	if q.Symbol != "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if _, err := symbol(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	channel := flow.ShanghaiNorth
	switch q.ID.Venue {
	case model.VenueXSHE:
		channel = flow.ShenzhenNorth
	case model.VenueXSHG:
	default:
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return q.holdingScope(channel)
}

func (q ConnectHoldingQuery) south() (guanchao.Scope, error) {
	if q.ID.Validate() != nil || len(q.ID.Code) != 5 || strings.Trim(q.ID.Code, "0123456789") != "" ||
		(q.Symbol != q.ID.Code && q.Symbol != q.ID.Code+".HK") {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if q.ID.Market != "HK" || q.ID.Venue != "XHKG" || q.ID.Asset != model.AssetStock {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return q.holdingScope(flow.ShanghaiSouth)
}

func (q ConnectHoldingQuery) holdingScope(c flow.Channel) (guanchao.Scope, error) {
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &q.Dates}, connectDates(q.Dates, c)
}

var northHoldingsEP = guanchao.NewEndpoint[ConnectHoldingQuery, ConnectHoldingReport]("flow.northbound_holdings", ConnectHoldingQuery.north)
var southHoldingsEP = guanchao.NewEndpoint[ConnectHoldingQuery, ConnectHoldingReport]("flow.southbound_holdings", ConnectHoldingQuery.south)

// NorthboundHoldingsEndpoint 查询沪股通或深股通持有量，不能按日补齐季报。
func NorthboundHoldingsEndpoint() *guanchao.Endpoint[ConnectHoldingQuery, ConnectHoldingReport] {
	ep := *northHoldingsEP
	return &ep
}

// SouthboundHoldingsEndpoint 查询港股通持有量。原报按沪深两通道分别保留。
func SouthboundHoldingsEndpoint() *guanchao.Endpoint[ConnectHoldingQuery, ConnectHoldingReport] {
	ep := *southHoldingsEP
	return &ep
}

func (p Product) fetchHoldings(ctx context.Context, q ConnectHoldingQuery, cursor string) (guanchao.Page[ConnectHoldingReport], error) {
	code := q.Symbol
	if p == NorthboundHoldings {
		code, _ = symbol(q.ID)
	}
	return readConnect(ctx, p, cursor, q.Dates, &q.ID, code, func(b *connectBatch, raw json.RawMessage) (ConnectHoldingReport, error) {
		var v ConnectHoldingReport
		var w struct {
			Day                    string `json:"trade_date"`
			Symbol, Name, Exchange string
			Vol, Ratio             json.RawMessage
		}
		if strictjson.DecodeExtensible(raw, &w) != nil || w.Symbol != code {
			return v, model.ErrProtocol
		}
		d, err := b.day(w.Day)
		if err != nil {
			return v, err
		}
		var channel flow.Channel
		switch w.Exchange {
		case "SH":
			channel = flow.ShanghaiNorth
			if p == SouthboundHoldings {
				channel = flow.ShanghaiSouth
			}
		case "SZ":
			channel = flow.ShenzhenNorth
			if p == SouthboundHoldings {
				channel = flow.ShenzhenSouth
			}
		default:
			return v, model.ErrProtocol
		}
		rule, err := channel.Disclosure(d)
		if err != nil || rule.Venue != q.ID.Venue {
			return v, model.ErrProtocol
		}
		b.observe(d, channel)
		v = ConnectHoldingReport{ID: q.ID, Symbol: w.Symbol, Name: w.Name, Exchange: w.Exchange, TradeDate: d, Disclosure: rule}
		field := string(channel) + "."
		v.Shares = b.holdingNumber(w.Vol, model.UnitShare, d, field+"vol")
		v.RatioPercent = b.holdingNumber(w.Ratio, model.UnitPercent, d, field+"ratio")
		if w.Name == "" {
			b.fail(d, field+"name", model.ErrNotCovered, nil)
		}
		return v, nil
	})
}

func (b *connectBatch) holdingNumber(raw json.RawMessage, unit model.Unit, d model.Date, field string) *model.Value {
	v, err := number(raw, unit, "")
	if err != nil {
		b.fail(d, field, model.ErrData, err)
		return nil
	}
	if v.Number == nil {
		b.fail(d, field, model.ErrNotCovered, nil)
		if raw == nil {
			return nil
		}
		return &v
	}
	if n := v.Number; n.Sign() < 0 || unit == model.UnitShare && !n.Rat().IsInt() || unit == model.UnitPercent && n.Cmp(model.DecimalFromInt(100)) > 0 {
		b.fail(d, field, model.ErrData, nil)
		return nil
	}
	return &v
}

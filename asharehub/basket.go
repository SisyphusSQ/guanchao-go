package asharehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// ShanghaiBasket 是已获权的上交所 ETF 每日申赎篮子原报。
	ShanghaiBasket Product = "etf-sh-basket"
	// ShenzhenBasket 是已获权的深交所 ETF 每日申赎篮子原报。
	ShenzhenBasket Product = "etf-sz-basket"
)

// ErrBasketScope 表示接口未给出篮子单位、版本和替代标志对照，不足以还原正式清单。
var ErrBasketScope = errors.New("asharehub: missing basket header and substitution definitions")

// ErrBasketCount 表示未核该版的独立成分总数，或原报行数不符。
var ErrBasketCount = errors.New("asharehub: unverified basket row count")

// BasketQuery 按已核实的二级市场代码和清单业务日读取一次。
// ExpectedRows 可填同口径的独立成分行数，不应由本次响应推得。
type BasketQuery struct {
	ETF          model.InstrumentID
	Day          model.Date
	ExpectedRows *int
}

// BasketRow 是单个成分原报。Symbol、Name 指成分，ID 是 ETF。
// Quantity 沿用成分原始计量，Flag 是供应商原码。倍率和币种未另核，不套用交易所文件语义。
// 沪市只给 Cash，深市分列 CreationCash 和 RedemptionCash。缺值为 nil。
type BasketRow struct {
	Position
	Symbol, Name, Flag                 string
	Quantity                           *int64
	Premium, Discount                  *model.Decimal
	Cash, CreationCash, RedemptionCash *model.Decimal
}

func basketScope(v model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetETF, Granularity: "day"}
}

func (q BasketQuery) describe() (guanchao.Scope, error) {
	id := q.ETF
	if id.Validate() != nil || q.Day.Validate() != nil || q.ExpectedRows != nil && *q.ExpectedRows < 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetETF || id.Venue != model.VenueXSHG && id.Venue != model.VenueXSHE ||
		len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	today, err := model.DateAt(time.Now(), "Asia/Shanghai")
	if err != nil || q.Day > today {
		return guanchao.Scope{}, model.ErrNotCovered
	}
	s := basketScope(id.Venue)
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
}

var basketEndpoint = guanchao.NewEndpoint[BasketQuery, BasketRow]("etf.reported_basket", BasketQuery.describe)

// BasketEndpoint 返回单日申赎成分原报，不是完整 PCF，也不是基金持仓。
func BasketEndpoint() *guanchao.Endpoint[BasketQuery, BasketRow] {
	ep := *basketEndpoint
	return &ep
}

func registerBasket(c *guanchao.Client, p Product) error {
	venue := model.VenueXSHG
	if p == ShenzhenBasket {
		venue = model.VenueXSHE
	}
	return guanchao.RegisterFor(c, BasketEndpoint(), Source, model.MethodOnline, []guanchao.Scope{basketScope(venue)},
		builtin.Bind(Source, model.MethodOnline, p.basket), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p Product) basket(ctx context.Context, q BasketQuery, cursor string) (guanchao.Page[BasketRow], error) {
	var page guanchao.Page[BasketRow]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	day := DayQuery{ID: q.ETF, Day: q.Day}
	rows, at, err := read(ctx, p, url.Values{"symbol": {day.symbol()}, "trade_date": {day.date()}})
	if err != nil {
		return page, err
	}
	out := &page.Result
	cov := model.Coverage{Market: q.ETF.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Collected: &at, Precision: model.PrecisionDate, Coverage: cov}
	if len(rows) == 0 && q.ExpectedRows == nil {
		out.Completeness = model.NotCovered
		return page, nil
	}
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ETF, Object: object, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	if q.ExpectedRows == nil {
		fail("count", model.ErrNotCovered, ErrBasketCount)
	} else if *q.ExpectedRows != len(rows) {
		issue := ErrBasketCount
		if *q.ExpectedRows > len(rows) {
			issue = errors.Join(issue, guanchao.ErrTruncated)
		}
		fail("count", model.ErrData, issue)
	}
	seen := make(map[string]bool)
	for i, raw := range rows {
		v, e := p.basketRow(raw, day)
		object := fmt.Sprintf("row.%d", i+1)
		if e != nil {
			fail(object, model.ErrProtocol, e)
			continue
		}
		v.Position = Position{ID: q.ETF, Day: q.Day, Received: at, Row: i + 1}
		if seen[v.Symbol] {
			fail(object+".con_symbol", model.ErrData, guanchao.ErrKeyConflict)
		}
		seen[v.Symbol] = true
		if v.Flag == "" {
			fail(object+".sub_flag", model.ErrNotCovered, nil)
		}
		out.Records = append(out.Records, model.Record[BasketRow]{Value: v})
	}
	if len(rows) > 0 {
		fail("pcf", model.ErrNotCovered, ErrBasketScope)
	}
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Failed
	}
	return page, nil
}

func (p Product) basketRow(raw json.RawMessage, day DayQuery) (BasketRow, error) {
	var w struct {
		Symbol, Exchange string
		Date             string `json:"trade_date"`
		Code             string `json:"con_symbol"`
		Name             string `json:"con_name"`
		Qty              *int64
		Flag             string `json:"sub_flag"`
		CPR, RDR, SCA    *json.Number
		Create           *json.Number `json:"sub_cc"`
		Redeem           *json.Number `json:"red_cc"`
	}
	if strictjson.DecodeExtensible(raw, &w) != nil || w.Symbol != day.symbol() || w.Date != day.date() || !validKey(w.Code) ||
		w.Qty != nil && *w.Qty < 0 || p == ShanghaiBasket && (w.Exchange != "SSE" || w.Create != nil || w.Redeem != nil) ||
		p == ShenzhenBasket && (w.Exchange != "SZSE" || w.SCA != nil) {
		return BasketRow{}, model.ErrProtocol
	}
	v := BasketRow{Symbol: w.Code, Name: w.Name, Flag: w.Flag, Quantity: w.Qty}
	for _, field := range []struct {
		in  *json.Number
		out **model.Decimal
	}{
		{w.CPR, &v.Premium}, {w.RDR, &v.Discount}, {w.SCA, &v.Cash}, {w.Create, &v.CreationCash}, {w.Redeem, &v.RedemptionCash},
	} {
		if field.in == nil {
			continue
		}
		n, e := model.ParseDecimal(field.in.String())
		if e != nil {
			return BasketRow{}, e
		}
		*field.out = &n
	}
	return v, nil
}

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

const (
	// Stocks 对应 FREE 股票资料。只查单只，不能据此确定跨证券的发行主体。
	Stocks Product = "stocks"
	// MainBusiness 对应 PRO 主营业务构成，不包含历史可知时刻。
	MainBusiness Product = "main_business"
)

// StockReference 是单个证券的当前来源记录。Industry 是分类标签，不是主营业务披露。
type StockReference struct {
	ID                              model.InstrumentID
	Symbol, Zone                    string
	Name, FullName, EnglishName     string
	Area, Industry, Board, Exchange string
	Currency                        model.Currency
	Listing                         string
	Listed, Delisted                model.Date `json:",omitempty"`
}

func referenceScope(id model.InstrumentID) (guanchao.Scope, error) {
	if _, err := symbol(id); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"}, nil
}

var stockReferenceEndpoint = guanchao.NewEndpoint[model.InstrumentID, StockReference]("security.stock_reference", referenceScope)

// StockReferenceEndpoint 返回股票资料查询端点。不传默认市场或隐式调整历史代码。
func StockReferenceEndpoint() *guanchao.Endpoint[model.InstrumentID, StockReference] {
	ep := *stockReferenceEndpoint
	return &ep
}

func (v *StockReference) read(raw json.RawMessage) error {
	var r struct {
		Symbol, Name, FullName, EnName, Area, Industry, Market, Exchange string
		Status                                                           string         `json:"list_status"`
		Currency                                                         model.Currency `json:"curr_type"`
		List                                                             string         `json:"list_date"`
		Delist                                                           string         `json:"delist_date"`
	}
	if strictjson.DecodeExtensible(raw, &r) != nil || r.Symbol != v.Symbol || strings.TrimSpace(r.Name) == "" {
		return model.ErrProtocol
	}
	if r.Currency != "" && r.Currency.Validate() != nil {
		return model.ErrData
	}
	if r.Status != "" && r.Status != "L" && r.Status != "D" && r.Status != "P" {
		return model.ErrProtocol
	}
	if r.Exchange != "" && r.Exchange != map[model.Venue]string{model.VenueXSHG: "SSE", model.VenueXSHE: "SZSE", model.VenueBJSE: "BSE"}[v.ID.Venue] {
		return model.ErrProtocol
	}
	var err error
	if v.Listed, err = date(r.List); err != nil {
		return err
	}
	if v.Delisted, err = date(r.Delist); err != nil {
		return err
	}
	if v.Delisted != "" && v.Delisted < v.Listed {
		return model.ErrData
	}
	v.Name, v.FullName, v.EnglishName = r.Name, r.FullName, r.EnName
	v.Area, v.Industry, v.Board, v.Exchange = r.Area, r.Industry, r.Market, r.Exchange
	v.Currency, v.Listing = r.Currency, r.Status
	return nil
}

func fetchReference(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[StockReference], error) {
	if cursor != "" {
		return guanchao.Page[StockReference]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	sym, _ := symbol(id)
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: id.Market}}
	p, err := rows(ctx, "/v1/reference/stocks", url.Values{"symbol": {sym}}, meta, 6000, func(raw json.RawMessage) (StockReference, error) {
		v := StockReference{ID: id, Symbol: sym, Zone: "Asia/Shanghai"}
		err := v.read(raw)
		return v, err
	})
	if err != nil {
		return p, err
	}
	if len(p.Result.Records) > 1 {
		p.Result.Records = nil
		p.Result.Completeness = model.Failed
		p.Result.Failures = append(p.Result.Failures, model.Failure{Instrument: &id, Object: "stock", Coverage: meta.Coverage, Err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)})
	}
	return p, nil
}

// BusinessQuery 按证券和报告期末查询一次披露口径，不能由期间推断公告日。
type BusinessQuery struct {
	ID        model.InstrumentID
	PeriodEnd model.Date
}

func (q BusinessQuery) describe() (guanchao.Scope, error) {
	s, err := referenceScope(q.ID)
	if err != nil {
		return s, err
	}
	if q.PeriodEnd.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s.Granularity = "report"
	s.Dates = &model.DateRange{Start: q.PeriodEnd, End: q.PeriodEnd}
	return s, nil
}

// BusinessLine 对应主营业务原始一行。不同拆分维度可能重叠，不能按项目名去重或直接相加。
type BusinessLine struct {
	ID                  model.InstrumentID
	Symbol, Zone, Item  string
	PeriodEnd           model.Date
	Sales, Cost, Profit model.Value
}

var businessEndpoint = guanchao.NewEndpoint[BusinessQuery, BusinessLine]("finance.main_business", BusinessQuery.describe)

// BusinessEndpoint 返回主营业务构成端点。
func BusinessEndpoint() *guanchao.Endpoint[BusinessQuery, BusinessLine] {
	ep := *businessEndpoint
	return &ep
}

func fetchBusiness(ctx context.Context, q BusinessQuery, cursor string) (guanchao.Page[BusinessLine], error) {
	if cursor != "" {
		return guanchao.Page[BusinessLine]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	sym, _ := symbol(q.ID)
	args := url.Values{"symbol": {sym}, "period": {strings.ReplaceAll(string(q.PeriodEnd), "-", "")}}
	scope, _ := q.describe()
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: scope.Dates}}
	return rows(ctx, "/v1/financials/main-business", args, meta, 20000, func(raw json.RawMessage) (BusinessLine, error) {
		var r struct {
			Symbol   string          `json:"symbol"`
			End      string          `json:"end_date"`
			Item     string          `json:"bz_item"`
			Sales    json.RawMessage `json:"bz_sales"`
			Profit   json.RawMessage `json:"bz_profit"`
			Cost     json.RawMessage `json:"bz_cost"`
			Currency model.Currency  `json:"curr_type"`
		}
		var v BusinessLine
		if strictjson.DecodeExtensible(raw, &r) != nil || r.Symbol != sym || strings.TrimSpace(r.Item) == "" {
			return v, model.ErrProtocol
		}
		d, err := date(r.End)
		if err != nil || d != q.PeriodEnd {
			return v, model.ErrProtocol
		}
		if r.Currency.Validate() != nil {
			return v, model.ErrData
		}
		v = BusinessLine{ID: q.ID, Symbol: sym, Zone: "Asia/Shanghai", PeriodEnd: d, Item: r.Item}
		for _, p := range []struct {
			raw json.RawMessage
			to  *model.Value
		}{{r.Sales, &v.Sales}, {r.Cost, &v.Cost}, {r.Profit, &v.Profit}} {
			if *p.to, err = number(p.raw, model.UnitCurrency, r.Currency); err != nil {
				return v, err
			}
		}
		return v, nil
	})
}

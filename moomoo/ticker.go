package moomoo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const tickerPath = "/rt-ticker"

var tickerAddress = regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `((SH|SZ)\.[0-9]{6}|BJ\.920[0-9]{3})` + tickerPath + `$`)

// TickerQuery 只读已核实身份、人民币币种和本人实时权益的单股。Limit 为 1 到 750。
// 无日期、时段和分页参数，最新若干笔不代表完整交易日。
type TickerQuery struct {
	ID       model.InstrumentID
	Currency model.Currency
	Limit    int
}

func (q TickerQuery) describe() (guanchao.Scope, error) {
	if q.ID.Validate() != nil || q.Limit < 1 || q.Limit > 750 || q.Currency != model.CurrencyCNY {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	id := q.ID
	bj := id.Market == model.MarketCN && id.Asset == model.AssetStock && id.Venue == model.VenueBJSE && len(id.Code) == 6 && strings.HasPrefix(id.Code, "920") && strings.Trim(id.Code, "0123456789") == ""
	if !ashare.InSHSZRange(id) && !bj {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return tickerScope(id.Venue), nil
}

func tickerScope(venue model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "tick"}
}

func (q TickerQuery) symbol() string {
	switch q.ID.Venue {
	case model.VenueBJSE:
		return "BJ." + q.ID.Code
	case model.VenueXSHG:
		return "SH." + q.ID.Code
	default:
		return "SZ." + q.ID.Code
	}
}

// Ticker 保留原始成交序号、时刻、方向和条件。Volume 是按来源精度还原的股数。
// RawVolume 和 VolumePrecision 是来源未换算的数量与十进制指数。缺少指数时不假设为零。
type Ticker struct {
	stock.TradeDetail
	Symbol, Zone      string
	Received          model.Instant
	Period, TradeType string
	RawVolume         *model.Decimal
	VolumePrecision   *int
}

var tickerEP = guanchao.NewEndpoint[TickerQuery, Ticker]("stock.latest_trades", TickerQuery.describe)

// TickerEndpoint 获取最新若干笔，保持新到旧的来源顺序。没有连续序号或全天总量保证。
func TickerEndpoint() *guanchao.Endpoint[TickerQuery, Ticker] { ep := *tickerEP; return &ep }

// NewTickerClient 仅登记已获实时权益的股票成交端点，不授予回购或其他产品权限。
func NewTickerClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	c, err := newClient(cfg, tickerAddress, opts)
	if err != nil {
		return nil, err
	}
	scopes := []guanchao.Scope{tickerScope(model.VenueXSHG), tickerScope(model.VenueXSHE), tickerScope(model.VenueBJSE)}
	if err = guanchao.RegisterFor(c, TickerEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, readTicker), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func readTicker(ctx context.Context, q TickerQuery, cursor string) (guanchao.Page[Ticker], error) {
	var page guanchao.Page[Ticker]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	target := prefix + q.symbol() + tickerPath + "?num=" + strconv.Itoa(q.Limit)
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: target, RequireAuth: true})
	if err != nil {
		return page, err
	}
	at, err := quotereport.Received(r)
	if err != nil {
		return page, err
	}
	var e struct {
		Code *int `json:"ret_code"`
		Data *struct {
			Symbol string          `json:"code"`
			Rows   json.RawMessage `json:"ticker_list"`
			Scale  *int            `json:"volume_precision"`
		} `json:"data"`
	}
	if strictjson.DecodeExtensible(r.Body, &e) != nil || e.Code == nil {
		return page, model.ErrProtocol
	}
	if err = business(*e.Code); err != nil {
		return page, err
	}
	var rows []json.RawMessage
	if e.Data == nil || e.Data.Symbol != q.symbol() || json.Unmarshal(e.Data.Rows, &rows) != nil || len(rows) > q.Limit {
		return page, model.ErrProtocol
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionMillisecond, Collected: &at, Coverage: model.Coverage{Market: q.ID.Market}}
	if rows == nil {
		out.Completeness = model.NotCovered
		return page, nil
	}
	out.Completeness = model.Complete
	today, err := model.DateAt(at.Time(), "Asia/Shanghai")
	if err != nil {
		return page, err
	}
	var previous *Ticker
	var sequence *uint64
	for i, raw := range rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[Ticker]{}, err
		}
		fail := func(label string, kind model.ErrorKind, cause error) {
			out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: fmt.Sprintf("trade.%d.%s", i+1, label), Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
			out.Completeness = model.Partial
		}
		v, err := q.ticker(raw, e.Data.Scale, at, fail)
		if err != nil {
			fail("row", model.ErrData, err)
			continue
		}
		if v.Day != today {
			fail("day", model.ErrNotCovered, model.ErrTimeUncertain)
		}
		if previous != nil {
			if v.At.Time().After(previous.At.Time()) {
				fail("order", model.ErrData, model.ErrInvalidTime)
			}
		}
		if v.Sequence != nil {
			if sequence != nil && *v.Sequence >= *sequence {
				fail("sequence", model.ErrData, guanchao.ErrKeyConflict)
			}
			sequence = v.Sequence
		}
		out.Records = append(out.Records, model.Record[Ticker]{Value: v})
		previous = &v
	}
	if len(out.Failures) > 0 && len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

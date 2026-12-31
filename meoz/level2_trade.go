package meoz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Level2Trades 为本人已获权的历史逐笔成交明细，可能包含撤单。
// 与历史库公告、问答和日内分笔快照分别授权。
const Level2Trades Product = "level2_trade_history"
const level2Fields = "symbol,tradedate,time,trade_id,trade_code,order_code,bs_flag,bid_order_id,ask_order_id,price,volume,amount"

// Level2Query 每次查询一个已核证券在一个已发布交易日的记录。
// PageSize 取 1 至 10000，MaxPages 为本次明确分配的实际请求次数上限。
type Level2Query struct {
	StockDayQuery
	PageSize, MaxPages int
}

func (q Level2Query) scope() (gc.Scope, error) {
	if q.PageSize < 1 || q.PageSize > 10000 || q.MaxPages < 1 {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	s, err := q.StockDayQuery.scope()
	s.Granularity = "tick"
	return s, err
}

var level2EP = gc.NewEndpoint[Level2Query, stock.TradeDetail]("stock.reported_level2_trades", Level2Query.scope)

// Level2TradeEndpoint 返回历史产品的逐行明细，按来源位置保留同毫秒及同编号记录。
// 成交编号不是全局序号。未按交易所口径排除撤单前不能作为成交汇总。
func Level2TradeEndpoint() *gc.Endpoint[Level2Query, stock.TradeDetail] { ep := *level2EP; return &ep }

type level2Data struct {
	Fields   []string
	Items    []json.RawMessage
	Day      *string `json:"tradedate"`
	PageSize *int    `json:"page_size"`
	More     *bool   `json:"has_more"`
	Next     *string `json:"next_cursor"`
}

func (q Level2Query) parse(raw []byte) (level2Data, map[string]int, error) {
	var env struct {
		Code int
		Data json.RawMessage
	}
	var d level2Data
	if strictjson.DecodeExtensible(raw, &env) != nil {
		return d, nil, model.ErrParse
	}
	if env.Code == 1002 {
		return d, nil, model.NewError(model.ErrNotCovered, ErrNotReady)
	}
	if env.Code != 200 {
		return d, nil, statusKind(env.Code)
	}
	if json.Unmarshal(env.Data, &d) != nil || d.More == nil || d.PageSize == nil || *d.PageSize != q.PageSize || d.Items == nil || len(d.Items) > q.PageSize || d.Day != nil && *d.Day != compact(q.Day) {
		return d, nil, model.ErrProtocol
	}
	if *d.More && (d.Next == nil || strings.TrimSpace(*d.Next) == "" || len(d.Items) == 0) || !*d.More && d.Next != nil && *d.Next != "" {
		return d, nil, model.NewError(model.ErrProtocol, gc.ErrCursor)
	}
	product := historyProduct[stock.TradeDetail]{product: Level2Trades, fields: level2Fields}
	cols := product.columns(d.Fields, model.MethodOnline)
	if cols == nil {
		return d, nil, model.ErrProtocol
	}
	return d, cols, nil
}

func (q Level2Query) decode(raw json.RawMessage, cols map[string]int, loc *time.Location) (stock.TradeDetail, error) {
	var d stock.TradeDetail
	var cells []json.RawMessage
	if json.Unmarshal(raw, &cells) != nil || len(cells) != len(cols) {
		return d, model.ErrProtocol
	}
	values := make(map[string]string, len(cols))
	for name, i := range cols {
		switch name {
		case "trade_id", "bid_order_id", "ask_order_id", "volume":
			if _, err := strconv.ParseUint(string(cells[i]), 10, 64); err != nil {
				return d, model.ErrInvalidValue
			}
			values[name] = string(cells[i])
		case "price", "amount":
			values[name] = string(cells[i])
		default:
			var s *string
			if json.Unmarshal(cells[i], &s) != nil || s == nil {
				return d, model.ErrProtocol
			}
			values[name] = *s
		}
	}
	if values["symbol"] != q.ID.Code {
		return d, model.ErrInvalidInstrumentID
	}
	clock := values["time"]
	if values["tradedate"] != compact(q.Day) || len(clock) != 9 || strings.Trim(clock, "0123456789") != "" {
		return d, model.ErrInvalidTime
	}
	t, err := time.ParseInLocation("20060102 150405.000", values["tradedate"]+" "+clock[:6]+"."+clock[6:], loc)
	if err != nil {
		return d, model.ErrInvalidTime
	}
	at, err := model.ParseInstant(t.Format(time.RFC3339Nano))
	if err != nil {
		return d, err
	}
	d = stock.TradeDetail{ID: q.ID, Day: q.Day, At: at, Version: "meoz.level2_trade_history", Direction: stock.DirectionUnknown, RawDirection: values["bs_flag"], Fields: values}
	for _, field := range []struct {
		name string
		dest **model.Value
	}{
		{"price", &d.Price}, {"volume", &d.Volume}, {"amount", &d.Amount},
	} {
		n, err := (table.Cell{Raw: values[field.name]}).Decimal()
		if err != nil || n.Sign() < 0 {
			return d, model.ErrInvalidValue
		}
		v := model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Number: &n}
		if field.name == "volume" {
			v.Unit = model.UnitShare
			v.Currency = ""
		}
		*field.dest = &v
	}
	return d, d.Validate()
}

type level2Fetch func(string) ([]byte, model.Instant, error)

func (q Level2Query) collect(ctx context.Context, loc *time.Location, read level2Fetch) model.Result[stock.TradeDetail] {
	cov := model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	out := model.Result[stock.TradeDetail]{Meta: model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionMillisecond, Coverage: cov}}
	fail := func(object string, err error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Instrument: &q.ID, Coverage: cov, Err: model.NewError(historyKind(err), err)})
	}
	cursor := ""
	seen := map[string]bool{}
	pages := map[[sha256.Size]byte]bool{}
	for i := 0; i < q.MaxPages; i++ {
		obj := fmt.Sprintf("page.%d", i+1)
		if err := ctx.Err(); err != nil {
			fail(obj, err)
			break
		}
		raw, received, err := read(cursor)
		if !received.Time().IsZero() {
			out.Meta.Collected = &received
		}
		if err != nil {
			if i > 0 {
				err = errors.Join(err, gc.ErrTruncated)
			}
			fail(obj, err)
			break
		}
		d, cols, err := q.parse(raw)
		if err != nil {
			fail(obj, errors.Join(err, gc.ErrTruncated))
			break
		}
		if len(d.Items) == 0 {
			if i == 0 {
				out.Completeness = model.NotCovered
				return out
			}
			fail(obj, model.NewError(model.ErrNotCovered, gc.ErrTruncated))
			break
		}
		for j, row := range d.Items {
			if ctx.Err() != nil {
				fail(obj, ctx.Err())
				break
			}
			v, e := q.decode(row, cols, loc)
			if e == nil && v.At.Time().After(received.Time()) {
				e = model.ErrInvalidTime
			}
			if e != nil {
				fail(fmt.Sprintf("%s.row.%d", obj, j+1), model.NewError(model.ErrData, e))
				continue
			}
			meta := out.Meta
			out.Records = append(out.Records, model.Record[stock.TradeDetail]{Value: v, Meta: &meta})
		}
		// 游标可能变化而整页顺序及所有原字段仍相同。不能凭编号去重，
		// 保留两页记录但暂停，避免把无法排除的重放当成独立成交。
		h := sha256.New()
		for _, field := range d.Fields {
			h.Write([]byte(field))
			h.Write([]byte{0})
		}
		for _, row := range d.Items {
			h.Write(row)
			h.Write([]byte{0})
		}
		var digest [sha256.Size]byte
		copy(digest[:], h.Sum(nil))
		if pages[digest] {
			fail(obj, model.NewError(model.ErrProtocol, errors.Join(gc.ErrRepeatedPage, gc.ErrTruncated)))
			break
		}
		pages[digest] = true
		if !*d.More {
			break
		}
		if len(out.Failures) > 0 {
			fail(obj, model.NewError(model.ErrNotCovered, gc.ErrTruncated))
			break
		}
		cursor = *d.Next
		if seen[cursor] {
			fail(obj, model.NewError(model.ErrProtocol, errors.Join(gc.ErrCursor, gc.ErrTruncated)))
			break
		}
		seen[cursor] = true
		if i+1 == q.MaxPages {
			fail(obj, model.NewError(model.ErrNotCovered, errors.Join(gc.ErrPageLimit, gc.ErrTruncated)))
		}
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return out
}

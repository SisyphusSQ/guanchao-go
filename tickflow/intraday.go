package tickflow

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// NewIntradayClient 仅登记本人已获权的最新交易日分钟 K 线。不查询历史、不合成分时均价。
// 单只请求，保留六秒以上的间隔。跨客户端及账户共用频次须另行管理。
func NewIntradayClient(cfg StockAccountConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	const prefix = quoteOrigin + "/v1/klines/intraday?period=1m&symbol="
	return singleStockClient(cfg, "minute", prefix, stock.IntradayEndpoint(), singleStock.intraday, opts)
}

func (p singleStock) intraday(ctx context.Context, q stock.IntradayRequest, cursor string) (guanchao.Page[stock.IntradayPoint], error) {
	var page guanchao.Page[stock.IntradayPoint]
	if q.Days != 1 {
		return page, model.ErrUnsupported
	}
	data, at, err := p.read(ctx, q.ID, cursor)
	if err != nil {
		return page, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return page, model.ErrProtocol
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionMillisecond, Collected: &at, Coverage: model.Coverage{Market: q.ID.Market}}
	symbol := p.symbols[q.ID]
	if v := fields["symbol"]; v != nil {
		var echoed string
		if json.Unmarshal(v, &echoed) != nil || echoed != symbol {
			return page, model.ErrProtocol
		}
	}
	if len(fields) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	// 单只单日的一分钟标签，不接受超过一自然日的元素个数。
	col, err := unpackColumns(fields, 24*60, model.AssetStock)
	if err != nil {
		return page, err
	}
	if len(col.Timestamp) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Instrument: &q.ID, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return page, err
	}
	today := model.Date(at.Time().In(loc).Format(time.DateOnly))
	var day model.Date
	for i, raw := range col.Timestamp {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[stock.IntradayPoint]{}, err
		}
		pos := "row." + strconv.Itoa(i+1)
		ms, e := strconv.ParseInt(string(raw), 10, 64)
		t := time.UnixMilli(ms).In(loc)
		d := model.Date(t.Format(time.DateOnly))
		if e != nil || d.Validate() != nil || t.After(at.Time()) {
			fail(pos, model.ErrData, model.ErrInvalidTime)
			continue
		}
		if day != "" && day != d {
			return guanchao.Page[stock.IntradayPoint]{}, model.ErrProtocol
		}
		day = d
		label, e := model.ParseInstant(t.Format(time.RFC3339Nano))
		if e != nil {
			return page, e
		}
		v := stock.IntradayPoint{ID: q.ID, Symbol: symbol, Echoed: fields["symbol"] != nil, Version: "tickflow-v1.intraday", Zone: zone, Date: d, Clock: t.Format("1504"), At: &label,
			Received: at, Currency: q.Currency, Meaning: stock.MinuteClose, Delivery: stock.DelayUnknown}
		if field, err := col.minute(i, &v); err != nil {
			fail(pos+"."+field, model.ErrData, err)
			continue
		}
		out.Records = append(out.Records, model.Record[stock.IntradayPoint]{Value: v})
	}
	if day != "" {
		out.Meta.Coverage.Dates = &model.DateRange{Start: day, End: day}
		if day != today {
			fail("today", model.ErrNotCovered, model.ErrTimeUncertain)
		}
	}
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
		return page, nil
	}
	fail("minute_coverage", model.ErrNotCovered, nil)
	fail("quantity_units", model.ErrNotCovered, model.ErrUnitMismatch)
	out.Completeness = model.Partial
	return page, nil
}

func (col columns) minute(i int, v *stock.IntradayPoint) (string, error) {
	for _, field := range []struct {
		name string
		raw  json.RawMessage
		to   **model.Decimal
	}{
		{"open", col.Open[i], &v.Open}, {"high", col.High[i], &v.High}, {"low", col.Low[i], &v.Low}, {"close", col.Close[i], &v.Price}, {"volume", col.Volume[i], &v.Volume}, {"amount", col.Amount[i], &v.Amount},
	} {
		if field.name == "volume" {
			if _, err := strconv.ParseInt(string(field.raw), 10, 64); err != nil {
				return field.name, model.ErrInvalidValue
			}
		}
		n, err := (table.Cell{Raw: string(field.raw)}).Decimal()
		if err != nil {
			return field.name, err
		}
		if n.Sign() < 0 || n.Sign() == 0 && field.name != "volume" && field.name != "amount" {
			return field.name, model.ErrInvalidValue
		}
		*field.to = &n
	}
	if v.Low.Cmp(*v.Open) > 0 || v.Low.Cmp(*v.Price) > 0 || v.High.Cmp(*v.Open) < 0 || v.High.Cmp(*v.Price) < 0 {
		return "price", model.ErrInvalidValue
	}
	return "", nil
}

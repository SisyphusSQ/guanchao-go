// Package tradereport 负责两个持权产品的单券、单日原报校验。
// 相同字段名的计量和统计定义保留各产品自身依据。
package tradereport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

type fields map[string]json.RawMessage

type fetcher[T any] func(context.Context, flow.TradingDayQuery, string) (guanchao.Page[T], error)
type decode[T any] func(fields, flow.TradingRow) (T, error)

func fetch[T any](source, endpoint string, gap error, read decode[T]) fetcher[T] {
	return func(ctx context.Context, q flow.TradingDayQuery, cursor string) (guanchao.Page[T], error) {
		var page guanchao.Page[T]
		if cursor != "" {
			return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
		suffix := map[model.Venue]string{model.VenueXSHG: ".SH", model.VenueXSHE: ".SZ", model.VenueBJSE: ".BJ"}
		symbol := q.ID.Code + suffix[q.ID.Venue]
		date := strings.ReplaceAll(string(q.Day), "-", "")
		params := url.Values{"symbol": {symbol}, "trade_date": {date}}
		r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: endpoint + "?" + params.Encode(), RequireAuth: true})
		if err != nil {
			if r.StatusCode == http.StatusUnprocessableEntity {
				err = model.NewError(model.ErrInvalidRequest, err)
			}
			return page, err
		}
		at, err := quotereport.Received(r)
		if err != nil {
			return page, err
		}
		var rows []json.RawMessage
		if json.Unmarshal(r.Body, &rows) != nil || rows == nil {
			return page, model.ErrProtocol
		}
		out := &page.Result
		cov := model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
		out.Meta = model.Provenance{Source: source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: cov, Collected: &at}
		if len(rows) == 0 {
			out.Completeness = model.NotCovered
			return page, nil
		}
		fail := func(label string, kind model.ErrorKind, err error) {
			out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Coverage: cov, Object: label, Err: model.NewError(kind, err)})
		}
		// 两端均没有版本和稳定明细号，不能将当次资料当作完整正式披露。
		fail("coverage", model.ErrNotCovered, gap)
		if source == "quantsonar" && len(rows) >= 6000 {
			fail("limit", model.ErrNotCovered, guanchao.ErrTruncated)
		}
		for i, raw := range rows {
			if err := ctx.Err(); err != nil {
				return guanchao.Page[T]{}, err
			}
			var row fields
			var code, day string
			label := fmt.Sprintf("row.%d", i+1)
			if strictjson.DecodeExtensible(raw, &row) != nil || json.Unmarshal(row["symbol"], &code) != nil || code != symbol || json.Unmarshal(row["trade_date"], &day) != nil {
				fail(label, model.ErrProtocol, nil)
				continue
			}
			if day != date {
				fail(label, model.ErrData, model.ErrInvalidTime)
				continue
			}
			v, err := read(row, flow.TradingRow{ID: q.ID, Symbol: symbol, Day: q.Day, Zone: "Asia/Shanghai", Row: i + 1})
			if err != nil {
				if errors.Is(err, model.ErrProtocol) {
					fail(label, model.ErrProtocol, nil)
					continue
				}
				fail(label, model.ErrData, err)
				if !errors.Is(err, flow.ErrBoardConflict) {
					continue
				}
			}
			out.Records = append(out.Records, model.Record[T]{Value: v})
		}
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
		return page, nil
	}
}

func (f fields) text(k string) (string, error) {
	var v string
	if raw, ok := f[k]; ok && json.Unmarshal(raw, &v) != nil {
		return "", model.ErrProtocol
	}
	return v, nil
}

func (f fields) number(k string) (*model.Decimal, error) {
	raw := f[k]
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return nil, model.ErrProtocol
	}
	n, err := (table.Cell{Raw: string(raw)}).Decimal()
	if err != nil {
		return nil, model.ErrData
	}
	return &n, nil
}

func (f fields) money(k string, signed bool) (*model.Value, error) {
	if _, ok := f[k]; !ok {
		return nil, nil
	}
	n, err := f.number(k)
	if err != nil {
		return nil, err
	}
	v := &model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Number: n}
	if n == nil {
		v.Missing = model.MissingEmpty
	} else if !signed && n.Sign() < 0 {
		return nil, model.ErrData
	}
	return v, nil
}

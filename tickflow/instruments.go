package tickflow

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const instrumentVersion = "tickflow-v1.instruments"

func readInstruments[T any](ctx context.Context, market directoryMarket, code string, asset model.AssetClass, expected int,
	newRows func(string, model.TimePrecision) (*stocklist.Rows[T], error), convert func(instrument) T) (model.Result[T], error) {
	var empty model.Result[T]
	path := "/v1/exchanges/" + market.exchange + "/instruments?type=" + string(asset)
	var symbol string
	if code != "" {
		symbol = code + "." + market.exchange
		path = "/v1/instruments?symbols=" + url.QueryEscape(symbol)
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: origin + path})
	if err != nil {
		return empty, err
	}
	kind, params, err := mime.ParseMediaType(resp.ContentType)
	if resp.StatusCode != http.StatusOK || err != nil || kind != "application/json" ||
		params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return empty, model.ErrProtocol
	}
	rows, err := newRows(Source, model.PrecisionUnknown)
	if err != nil {
		return empty, err
	}
	var envelope struct {
		Count    *int
		Exchange string
		Data     []json.RawMessage
	}
	if !utf8.Valid(resp.Body) || !json.Valid(resp.Body) {
		return empty, model.ErrParse
	}
	if strictjson.Decode(resp.Body, &envelope) != nil || envelope.Data == nil {
		return empty, model.ErrProtocol
	}
	if symbol == "" {
		if envelope.Count == nil || *envelope.Count < 0 || envelope.Exchange != market.exchange {
			return empty, model.ErrProtocol
		}
	} else {
		if len(envelope.Data) > 1 || envelope.Exchange != "" && envelope.Exchange != market.exchange ||
			envelope.Count != nil && *envelope.Count != len(envelope.Data) {
			return empty, model.ErrProtocol
		}
		if len(envelope.Data) == 0 {
			out := rows.Result()
			out.Completeness = model.NotCovered
			return out, nil
		}
	}
	for _, raw := range envelope.Data {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		entry, err := decodeInstrument(raw, market.exchange, symbol, asset)
		rows.Add(convert(entry), err)
	}
	if symbol == "" {
		rows.Check(market.venue, len(envelope.Data), envelope.Count, expected)
	}
	return rows.Result(), nil
}

type instrument struct {
	id           model.InstrumentID
	name, symbol string
	listed       model.Date
}

func decodeInstrument(raw []byte, exchange, symbol string, asset model.AssetClass) (instrument, error) {
	var p instrument
	var rec struct {
		Code, Exchange, Symbol, Type, Region, Name string
		Ext                                        struct {
			Type        string
			ListingDate string `json:"listing_date"`
		}
	}
	if json.Unmarshal(raw, &rec) != nil || rec.Exchange != exchange || rec.Region != "CN" || rec.Type != string(asset) ||
		rec.Ext.Type != "cn_equity" || symbol != "" && rec.Symbol != symbol {
		return p, model.ErrProtocol
	}
	id, err := stocklist.Instrument(rec.Symbol, rec.Exchange, rec.Code, asset)
	if err != nil {
		return p, err
	}
	p = instrument{id: id, name: rec.Name, symbol: rec.Symbol}
	if rec.Ext.ListingDate != "" {
		p.listed, err = model.ParseDate(rec.Ext.ListingDate)
		if err != nil {
			return p, model.ErrInvalidTime
		}
	}
	return p, nil
}

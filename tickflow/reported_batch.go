package tickflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 外层仅允许一个 data 数组。行内字段由各行独立核实，单行异常不吞掉其他证券。
func readQuotes(ctx context.Context, target string) ([]json.RawMessage, model.Instant, error) {
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: target, RequireAuth: true})
	if err != nil {
		return nil, model.Instant{}, err
	}
	received, err := quotereport.Received(resp)
	if err != nil {
		return nil, model.Instant{}, err
	}
	var rows []json.RawMessage
	d := json.NewDecoder(bytes.NewReader(resp.Body))
	expect := func(value any) bool {
		t, err := d.Token()
		return err == nil && t == value
	}
	if !expect(json.Delim('{')) || !expect("data") || d.Decode(&rows) != nil || rows == nil || !expect(json.Delim('}')) {
		return nil, received, model.ErrProtocol
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, received, model.ErrProtocol
	}
	return rows, received, nil
}

func (p quoteProvider) batch(ctx context.Context, ids []model.InstrumentID, cursor string) (guanchao.Page[stock.ReportedQuote], error) {
	if cursor != "" {
		return guanchao.Page[stock.ReportedQuote]{}, model.ErrUnsupported
	}
	var symbols []string
	for _, id := range ids {
		if sym := p.symbols[id]; sym != "" {
			symbols = append(symbols, sym)
		}
	}
	if len(symbols) == 0 {
		return guanchao.Page[stock.ReportedQuote]{}, model.ErrUnsupported
	}
	target := quotePath + url.QueryEscape(strings.Join(symbols, ","))
	return p.collectQuotes(ctx, ids, target)
}

func (p quoteProvider) market(ctx context.Context, ids []model.InstrumentID, cursor string) (guanchao.Page[stock.ReportedQuote], error) {
	if cursor == "" {
		for _, id := range ids {
			if p.symbols[id] != "" {
				return p.collectQuotes(ctx, ids, marketQuotePath)
			}
		}
	}
	return guanchao.Page[stock.ReportedQuote]{}, model.ErrUnsupported
}

func (p quoteProvider) collectQuotes(ctx context.Context, ids []model.InstrumentID, target string) (guanchao.Page[stock.ReportedQuote], error) {
	var page guanchao.Page[stock.ReportedQuote]
	r := &page.Result
	r.Meta = model.Provenance{Source: Source, Origin: model.OriginRaw, Method: model.MethodOnline, Precision: model.PrecisionMillisecond, Coverage: model.Coverage{Market: model.MarketCN}}
	rows, received, readErr := readQuotes(ctx, target)
	if readErr != nil && target == marketQuotePath {
		return guanchao.Page[stock.ReportedQuote]{}, readErr
	}
	if received.String() != "" {
		r.Meta.Collected = &received
	}
	fail := func(id *model.InstrumentID, field string, err error) {
		var kind model.ErrorKind
		if !errors.As(err, &kind) {
			kind = model.ErrData
		}
		r.Failures = append(r.Failures, model.Failure{Instrument: id, Object: field, Coverage: r.Meta.Coverage, Err: model.NewError(kind, err)})
	}
	wanted := make(map[string]model.InstrumentID, len(ids))
	for _, id := range ids {
		switch sym := p.symbols[id]; {
		case sym == "":
			fail(&id, "symbol", model.ErrUnsupported)
		case readErr != nil:
			fail(&id, "quotes", readErr)
		default:
			wanted[sym] = id
		}
	}
	seen := make(map[model.InstrumentID]bool, len(rows))
	for _, raw := range rows {
		var identity struct {
			Symbol string `json:"symbol"`
		}
		if strictjson.DecodeExtensible(raw, &identity) != nil {
			fail(nil, "identifier", model.ErrProtocol)
			continue
		}
		id, ok := wanted[identity.Symbol]
		if !ok {
			code, venue, _ := strings.Cut(identity.Symbol, ".")
			if extra, err := stocklist.ID(identity.Symbol, venue, code); err == nil {
				fail(&extra, "unexpected", model.ErrProtocol)
			} else {
				fail(nil, "unexpected", model.ErrProtocol)
			}
			continue
		}
		seen[id] = true
		single, err := p.decodeQuote(raw, id, received)
		if err != nil {
			fail(&id, "record", err)
			continue
		}
		record := single.Result.Records[0]
		record.Meta = &single.Result.Meta
		r.Records = append(r.Records, record)
		r.Failures = append(r.Failures, single.Result.Failures...)
	}
	if readErr == nil {
		for _, id := range ids {
			if p.symbols[id] != "" && !seen[id] {
				fail(&id, "missing", model.NewError(model.ErrNotCovered, stock.ErrMissingQuote))
			}
		}
	}
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case len(r.Records) > 0:
		r.Completeness = model.Partial
	default:
		r.Completeness = model.Failed
	}
	return page, nil
}

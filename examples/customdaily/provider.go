package main

import (
	"context"
	"encoding/csv"
	"errors"
	"io"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const source = "my-ledger"

var (
	id        = model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}
	coverage  = model.DateRange{Start: "2024-04-01", End: "2024-04-07"}
	selection = guanchao.Selection{Source: source, Method: model.MethodCustom}
)

// 替换存储时只需提供这个入口。存储键到证券的映射由名录确定，绝不猜测交易所。
// Open 成功后，由 FetchPage 持有流并负责释放。阻塞读取时底层也应响应 ctx。
type openRows func(ctx context.Context, key string) (io.ReadCloser, error)

type provider struct{ open openRows }

func register(open openRows) (*guanchao.Client, error) {
	c := guanchao.NewClient()
	scopes := []guanchao.Scope{{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day", Dates: &coverage}}
	return c, guanchao.Register(c, stock.DailyEndpoint(), source, model.MethodCustom, scopes, provider{open})
}

func (p provider) FetchPage(ctx context.Context, q stock.DailyRequest, cursor string) (page guanchao.Page[stock.DailyInput], err error) {
	if cursor != "" {
		return page, model.ErrInvalidRequest
	}
	result := &page.Result
	result.Meta = model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}}
	if q.ID != id || !coverage.Contains(q.Dates.Start) || !coverage.Contains(q.Dates.End) {
		result.Completeness = model.NotCovered
		return page, nil
	}

	stream, err := p.open(ctx, "ledger-A07")
	if err != nil {
		return guanchao.Page[stock.DailyInput]{}, err
	}
	// 已有记录依然可用。无法定位到单日的故障保留整个待核区间。
	fail := func(where model.DateRange, kind model.ErrorKind, cause error) {
		result.Failures = append(result.Failures, model.Failure{
			Instrument: &q.ID, Coverage: model.Coverage{Market: id.Market, Dates: &where}, Err: model.NewError(kind, cause),
		})
	}
	defer func() {
		if closeErr := stream.Close(); closeErr != nil {
			fail(q.Dates, model.ErrTransport, closeErr)
		}
		switch {
		case len(result.Failures) == 0:
			result.Completeness = model.Complete
		case len(result.Records) > 0:
			result.Completeness = model.Partial
		default:
			result.Completeness = model.Failed
		}
	}()

	reader := csv.NewReader(stream)
	reader.FieldsPerRecord = 7
	for {
		if ctx.Err() != nil {
			fail(q.Dates, contextKind(ctx.Err()), ctx.Err())
			break
		}
		cols, readErr := reader.Read()
		if ctx.Err() != nil {
			fail(q.Dates, contextKind(ctx.Err()), ctx.Err())
			break
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			var parse *csv.ParseError
			if errors.As(readErr, &parse) {
				fail(q.Dates, model.ErrParse, readErr)
			} else {
				fail(q.Dates, model.ErrTransport, readErr)
			}
			break
		}
		day := model.Date(cols[0])
		if day.Validate() != nil || !coverage.Contains(day) {
			fail(q.Dates, model.ErrData, model.ErrInvalidTime)
			continue
		}
		if !q.Dates.Contains(day) {
			continue
		}
		row, mapErr := mapRow(day, cols[1:])
		if mapErr != nil {
			fail(model.DateRange{Start: day, End: day}, model.ErrData, mapErr)
			continue
		}
		result.Records = append(result.Records, model.Record[stock.DailyInput]{Value: row})
	}
	return page, nil
}

func contextKind(err error) model.ErrorKind {
	if errors.Is(err, context.DeadlineExceeded) {
		return model.ErrTimeout
	}
	return model.ErrCanceled
}

// 表中开高低收为未复权的每股人民币元，成交量为股，金额为人民币元。
func mapRow(day model.Date, values []string) (stock.DailyInput, error) {
	var fields [6]model.Value
	for i, s := range values {
		unit, ccy := model.UnitCurrency, model.CurrencyCNY
		if i == 4 {
			unit, ccy = model.UnitShare, ""
		}
		v, err := model.ParseValue(s, unit, ccy)
		if err != nil {
			return stock.DailyInput{}, err
		}
		if v.Number == nil {
			return stock.DailyInput{}, model.ErrInvalidValue
		}
		fields[i] = v
	}
	return stock.DailyInput{ID: id, Date: day, Basis: stock.Unadjusted, Status: stock.Final,
		Open: fields[0], High: fields[1], Low: fields[2], Close: fields[3], Volume: fields[4], Amount: fields[5]}, nil
}

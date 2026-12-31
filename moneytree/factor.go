package moneytree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/adjust"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// NewFactorClient 仅注册沪深北个人研究用的单股累计因子快照。
// 按已核实的人民币证券和适用日期查询，不读取日期截面、原价或复权价。
// ByDate 和日线 Observe 不适用。共享出口的其他客户端额度须由应用统筹。
func NewFactorClient(config Config, options ...guanchao.Option) (*guanchao.Client, error) {
	if config.ByDate || config.Observe != nil {
		return nil, model.ErrInvalidRequest
	}
	p, err := stockProvider(config)
	if err != nil {
		return nil, err
	}
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	if err := guanchao.RegisterFor(c, adjust.SnapshotEndpoint(), Source, model.MethodOnline, stockDayScopes(),
		builtin.Bind(Source, model.MethodOnline, p.fetchFactors), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func (p *provider) fetchFactors(ctx context.Context, q adjust.SnapshotQuery, cursor string) (guanchao.Page[adjust.Factor], error) {
	var page guanchao.Page[adjust.Factor]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	ticker := symbol(q.ID)
	if !p.symbols[ticker] {
		return page, model.ErrUnsupported
	}
	dates, err := q.Dates()
	if err != nil {
		return page, err
	}
	today, err := model.DateAt(time.Now(), "Asia/Shanghai")
	if err != nil || dates.End > today || q.ID.Venue == model.VenueBJSE && dates.Start < changedBJ {
		return page, model.ErrNotCovered
	}
	select {
	case p.gate <- struct{}{}:
		defer func() { <-p.gate }()
	case <-ctx.Done():
		return page, ctx.Err()
	}
	path := "/adj_factor/stock/" + ticker + ".csv"
	signed, err := p.sign(ctx, path)
	if err != nil {
		return page, err
	}
	body, err := download(ctx, signed)
	if err != nil {
		return page, err
	}
	page.Result, err = decodeFactors(ctx, q, dates, ticker, path, body)
	return page, err
}

func decodeFactors(ctx context.Context, q adjust.SnapshotQuery, dates model.DateRange, ticker, path string, body []byte) (model.Result[adjust.Factor], error) {
	var result model.Result[adjust.Factor]
	at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return result, err
	}
	data, err := table.Read(bytes.NewReader(body), table.Options{Format: table.CSV})
	if err != nil {
		return result, model.ErrParse
	}
	symbolCol := slices.Index(data.Header, "symbol")
	dateCol := slices.Index(data.Header, "trade_date")
	factorCol := slices.Index(data.Header, "adj_factor")
	if symbolCol < 0 || dateCol < 0 || factorCol < 0 || slices.Contains(data.Header, "adjust") || slices.Contains(data.Header, "adjust_anchor_factor") {
		return result, model.NewError(model.ErrProtocol, &Location{1, 1, "header", model.ErrProtocol})
	}
	type cell struct {
		number int
		raw    string
		cause  error
	}
	values := make(map[model.Date]cell)
	for _, row := range data.Rows {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if row.Cells[symbolCol].Raw != ticker {
			return result, model.NewError(model.ErrProtocol, &Location{1, row.Number, "symbol", model.ErrProtocol})
		}
		stamp := row.Cells[dateCol].Raw
		if len(stamp) != 8 {
			return result, model.NewError(model.ErrProtocol, &Location{1, row.Number, "trade_date", model.ErrProtocol})
		}
		day, err := model.ParseDate(stamp[:4] + "-" + stamp[4:6] + "-" + stamp[6:])
		if err != nil {
			return result, model.NewError(model.ErrProtocol, &Location{1, row.Number, "trade_date", model.ErrProtocol})
		}
		if _, wanted := slices.BinarySearch(q.Expected, day); !wanted {
			continue
		}
		c := cell{number: row.Number, raw: row.Cells[factorCol].Raw}
		if prev, exists := values[day]; exists && (prev.cause != nil || c.raw != prev.raw) {
			c.cause = model.NewError(model.ErrData, adjust.ErrFactorConflict)
		}
		values[day] = c
	}
	result.Meta = metadata(dates, at)
	version := fmt.Sprintf("moneytree-v1.adj_factor.%x", sha256.Sum256(body))
	for _, day := range q.Expected {
		cell := values[day]
		n, err := model.ParseDecimal(cell.raw)
		switch {
		case cell.cause != nil:
		case cell.raw == "":
			cell.cause = model.NewError(model.ErrNotCovered, adjust.ErrMissingFactor)
		case err != nil || n.Sign() <= 0:
			cell.cause = model.NewError(model.ErrData, model.ErrInvalidValue)
		}
		if cell.cause != nil {
			location := &Location{1, cell.number, "adj_factor", cell.cause}
			result.Failures = append(result.Failures, location.failure(q.ID, model.DateRange{Start: day, End: day}))
			continue
		}
		f := adjust.Factor{ID: q.ID, Date: day, Value: model.Value{Number: &n, Unit: model.UnitRatio}, Convention: adjust.Multiply,
			Definition: "moneytree.v1 原价乘累计因子，现金送配事件算法未披露", Basis: "moneytree.v1.hfq", Version: version, Reference: path}
		result.Records = append(result.Records, model.Record[adjust.Factor]{Value: f})
	}
	result.Completeness = model.Complete
	if len(result.Failures) > 0 {
		result.Completeness = model.Partial
	}
	if len(result.Records) == 0 {
		result.Completeness = model.Failed
	}
	return result, nil
}

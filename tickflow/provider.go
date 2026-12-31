package tickflow

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func (p provider) daily(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	return p.fetch(ctx, q.ID, q.Dates, stock.Day, cursor)
}

func (p provider) bars(ctx context.Context, q stock.BarRequest, cursor string) (guanchao.Page[stock.BarInput], error) {
	var page guanchao.Page[stock.BarInput]
	if q.Calendar.Info().Zone != zone || q.AsOf.After(time.Now()) {
		return page, model.ErrInvalidRequest
	}
	if q.Dates.End >= model.Date(q.AsOf.In(p.location).Format(time.DateOnly)) {
		return page, model.NewError(model.ErrNotCovered, stock.ErrBarBoundary)
	}
	data, err := p.fetch(ctx, q.ID, q.Dates, q.Period, cursor)
	daily := data.Result
	page.Result = model.Result[stock.BarInput]{Meta: daily.Meta, Completeness: daily.Completeness, Failures: daily.Failures}
	for _, r := range daily.Records {
		in := stock.BarInput{DailyInput: r.Value, Period: q.Period, Label: stock.EndLabel}
		page.Result.Records = append(page.Result.Records, model.Record[stock.BarInput]{Value: in})
	}
	return page, err
}

// 采用上海本地日界。完整自然周期内每段最多一条，多请求一个位置用来识别触顶。
// API 不提供续页，不能让上限截掉请求区间的前部。
func (p provider) request(symbol string, dates model.DateRange, period stock.Period) (guanchao.HTTPRequest, int, error) {
	var req guanchao.HTTPRequest
	if dates.Start < "2024-01-01" || dates.End >= model.Date(time.Now().In(p.location).Format(time.DateOnly)) {
		return req, 0, model.ErrNotCovered
	}
	// 公共端点已校验日期有效，且本范围内上海时区没有夏令时。
	start, _ := time.ParseInLocation(time.DateOnly, string(dates.Start), p.location)
	last, _ := time.ParseInLocation(time.DateOnly, string(dates.End), p.location)
	end := last.AddDate(0, 0, 1)
	n := int(end.Sub(start) / (24 * time.Hour))
	var freq string
	switch period {
	case stock.Day:
		freq = "1d"
	case stock.Week:
		if start.Weekday() != time.Monday || end.Weekday() != time.Monday {
			return req, 0, model.NewError(model.ErrNotCovered, stock.ErrBarBoundary)
		}
		freq, n = "1w", n/7
	case stock.Month:
		if start.Day() != 1 || end.Day() != 1 {
			return req, 0, model.NewError(model.ErrNotCovered, stock.ErrBarBoundary)
		}
		freq, n = "1M", (end.Year()-start.Year())*12+int(end.Month()-start.Month())
	default:
		return req, 0, model.ErrUnsupported
	}
	count := n + 1
	if count > 10000 {
		return req, 0, model.NewError(model.ErrNotCovered, stock.ErrSourceLimit)
	}
	req.Method = http.MethodGet
	req.URL = klineURL(origin, symbol, freq, count, start, end)
	return req, count, nil
}

// end 为下一日零点，接口使用毫秒闭区间。
func klineURL(host, symbol, freq string, count int, start, end time.Time) string {
	values := url.Values{
		"symbols": {symbol}, "adjust": {"none"}, "period": {freq}, "count": {strconv.Itoa(count)},
		"start_time": {strconv.FormatInt(start.UnixMilli(), 10)},
		"end_time":   {strconv.FormatInt(end.UnixMilli()-1, 10)},
	}
	return host + "/v1/klines/batch?" + values.Encode()
}

func (p provider) fetch(ctx context.Context, id model.InstrumentID, dates model.DateRange, period stock.Period, cursor string) (guanchao.Page[stock.DailyInput], error) {
	var page guanchao.Page[stock.DailyInput]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	symbol, ok := p.symbols[id]
	if !ok {
		return page, model.ErrUnsupported
	}
	req, count, err := p.request(symbol, dates, period)
	if err != nil {
		return page, err
	}
	result := &page.Result
	result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: id.Market, Dates: &dates}}
	resp, err := guanchao.DoHTTP(ctx, req)
	if err == nil {
		collected, e := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
		if e != nil {
			return page, e
		}
		result.Meta.Collected = &collected
		err = p.decode(ctx, resp, id, symbol, count, period, result)
		if errors.Is(err, model.ErrNotCovered) {
			result.Completeness = model.NotCovered
			return page, nil
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return guanchao.Page[stock.DailyInput]{}, ctx.Err()
		}
		result.Records = nil
		result.Failures = []model.Failure{failure(id, dates, responseObject(err), err)}
	}
	result.Completeness = model.Complete
	if len(result.Failures) != 0 {
		result.Completeness = model.Partial
		if len(result.Records) == 0 {
			result.Completeness = model.Failed
		}
	}
	if period == stock.Day {
		return stock.LimitDailyPage(page, count, false)
	}
	return page, nil
}

func failure(id model.InstrumentID, dates model.DateRange, field string, err error) model.Failure {
	var classified *model.QueryError
	if !errors.As(err, &classified) {
		var kind model.ErrorKind
		if !errors.As(err, &kind) {
			kind = model.ErrData
		}
		classified = model.NewError(kind, err)
	}
	return model.Failure{Instrument: &id, Object: field, Coverage: model.Coverage{Market: id.Market, Dates: &dates}, Err: classified}
}

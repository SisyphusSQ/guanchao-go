package lixinger

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MacroQuery 按北京时间的日期闭区间查询明确列出的大陆原报指标。
// Limit 是来源最近日期行数的上限，不是拆分到各指标后的记录数。
type MacroQuery struct {
	Dates   model.DateRange
	Metrics []string
	Limit   int
}

func macroEndpoint[T any](name, grain string, allowed func(string) bool) *gc.Endpoint[MacroQuery, T] {
	return gc.NewEndpoint[MacroQuery, T](name, func(q MacroQuery) (gc.Scope, error) {
		if q.Dates.Validate() != nil || overTenYears(q.Dates) || q.Limit <= 0 || len(q.Metrics) == 0 {
			return gc.Scope{}, model.ErrInvalidRequest
		}
		seen := make(map[string]bool)
		for _, m := range q.Metrics {
			if !allowed(m) || seen[m] {
				return gc.Scope{}, model.ErrInvalidRequest
			}
			seen[m] = true
		}
		return gc.Scope{Market: model.MarketCN, Granularity: grain, Dates: &q.Dates}, nil
	})
}

// macroReader 按日期解码一次，再逐指标返回原报。不得把取得时刻填成公开时间。
type macroReader[T any] func(model.Date, map[string]json.RawMessage) (metricReader[T], error)
type metricReader[T any] func(string) (T, error)

func registerMacro[T any](c *gc.Client, p Product, ep *gc.Endpoint[MacroQuery, T], grain string, read macroReader[T]) error {
	fetch := func(ctx context.Context, q MacroQuery, cursor string) (gc.Page[T], error) {
		if cursor != "" {
			return gc.Page[T]{}, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
		}
		reply, err := post(ctx, p, map[string]any{"areaCode": "cn", "startDate": q.Dates.Start, "endDate": q.Dates.End, "metricsList": q.Metrics, "limit": q.Limit})
		if err != nil {
			return gc.Page[T]{}, err
		}
		return macroPage(ctx, q, reply, grain, read)
	}
	scopes := []gc.Scope{{Market: model.MarketCN, Granularity: grain}}
	return gc.RegisterFor(c, ep, Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), gc.Local|gc.Server|gc.Scheduled)
}

func macroPage[T any](ctx context.Context, q MacroQuery, reply reply, grain string, read macroReader[T]) (gc.Page[T], error) {
	var page gc.Page[T]
	out := &page.Result
	cov := model.Coverage{Market: model.MarketCN, Dates: &q.Dates}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &reply.received, Coverage: cov}
	if len(reply.Data) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	fail := func(object string, scope model.Coverage, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Coverage: scope, Err: model.NewError(kind, cause)})
	}
	// 同一统计期没有版次，若出现多行则都不选。先核实全部日期，避免先交付后冲突。
	type line struct {
		day    model.Date
		period string
		fields map[string]json.RawMessage
	}
	lines := make([]line, 0, min(q.Limit, len(reply.Data)))
	counts := make(map[string]int)
	for i, b := range reply.Data {
		if err := ctx.Err(); err != nil {
			return gc.Page[T]{}, err
		}
		object := "row." + strconv.Itoa(i+1)
		var fields map[string]json.RawMessage
		if json.Unmarshal(b, &fields) != nil || fields == nil {
			fail(object, cov, model.ErrProtocol, nil)
			continue
		}
		var day, area string
		if v, ok := fields["areaCode"]; ok && (json.Unmarshal(v, &area) != nil || area != "cn") {
			fail(object, cov, model.ErrProtocol, nil)
			continue
		}
		if json.Unmarshal(fields["date"], &day) != nil {
			fail(object, cov, model.ErrProtocol, nil)
			continue
		}
		d, err := date(day)
		if err != nil || d == "" || !q.Dates.Contains(d) {
			fail(object, cov, model.ErrData, model.ErrInvalidTime)
			continue
		}
		period := string(d)
		if grain == "month" {
			period = period[:7]
		}
		counts[period]++
		if i < q.Limit {
			lines = append(lines, line{d, period, fields})
		}
	}
	for _, v := range lines {
		if err := ctx.Err(); err != nil {
			return gc.Page[T]{}, err
		}
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: v.day, End: v.day}
		if counts[v.period] > 1 {
			fail("date", meta.Coverage, model.ErrData, gc.ErrKeyConflict)
			continue
		}
		get, err := read(v.day, v.fields)
		if err != nil {
			fail("row", meta.Coverage, model.ErrProtocol, err)
			continue
		}
		for _, metric := range q.Metrics {
			value, err := get(metric)
			if err != nil {
				kind := model.ErrData
				if errors.Is(err, model.ErrProtocol) {
					kind = model.ErrProtocol
				}
				if errors.Is(err, model.ErrNotCovered) {
					kind = model.ErrNotCovered
				}
				fail(metric, meta.Coverage, kind, err)
				continue
			}
			out.Records = append(out.Records, model.Record[T]{Value: value, Meta: &meta})
		}
	}
	if len(reply.Data) >= q.Limit {
		fail("limit", cov, model.ErrNotCovered, gc.ErrTruncated)
	}
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Failed
	}
	return page, nil
}

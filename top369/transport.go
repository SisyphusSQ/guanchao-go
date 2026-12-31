package top369

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type response struct {
	Code int
	Data *batch
}

type batch struct {
	Source           System
	Code, Date, Name string
	Total            *int
	Rows             []json.RawMessage
}

func (p Product) fetch(ctx context.Context, q FlowQuery, cursor string) (gc.Page[SectorFlow], error) {
	var page gc.Page[SectorFlow]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	resp, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: http.MethodGet, URL: origin + string(p) + "?" + q.params().Encode(), RequireAuth: true})
	scope, _ := p.describe(q)
	out := &page.Result
	cov := model.Coverage{Market: scope.Market, Dates: scope.Dates}
	out.Meta = model.Provenance{Source: Source, Origin: model.OriginRaw, Method: model.MethodOnline, Precision: model.PrecisionDate, Coverage: cov}
	if err != nil {
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			return page, model.NewError(model.ErrInvalidRequest, err)
		case http.StatusNotFound:
			out.Completeness = model.NotCovered
			return page, nil
		case http.StatusTooManyRequests:
			var failure struct{ Reason string }
			if strictjson.DecodeExtensible(resp.Body, &failure) == nil && failure.Reason == "quota_exhausted" {
				return page, model.NewError(model.ErrQuota, err)
			}
		}
		return page, err
	}
	received, err := quotereport.Received(resp)
	if err != nil {
		return page, err
	}
	out.Meta.Collected = &received
	var env response
	if strictjson.DecodeExtensible(resp.Body, &env) != nil || env.Code != 200 || env.Data == nil {
		return page, model.ErrProtocol
	}
	b := env.Data
	if b.Source != q.System || q.System.normalize(b.Code) != q.System.normalize(q.Code) || b.Rows == nil || b.Total == nil || *b.Total < 0 || b.Date != string(q.Day) && (q.Code == "" || b.Date != "") {
		return page, model.ErrProtocol
	}
	today, err := model.DateAt(received.Time(), "Asia/Shanghai")
	if err != nil || q.Day > today && len(b.Rows) > 0 {
		return page, model.NewError(model.ErrData, model.ErrInvalidTime)
	}
	fail := func(label string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: label, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	if *b.Total > len(b.Rows) {
		fail("total", model.ErrNotCovered, gc.ErrTruncated)
	} else if *b.Total < len(b.Rows) {
		fail("total", model.ErrProtocol, nil)
	}
	if len(b.Rows) == 0 {
		out.Completeness = model.NotCovered
		if len(out.Failures) > 0 {
			out.Completeness = model.Failed
		}
		return page, nil
	}
	seen := make(map[string]bool)
	for i, raw := range b.Rows {
		if err := ctx.Err(); err != nil {
			return gc.Page[SectorFlow]{}, err
		}
		label := fmt.Sprintf("row.%d", i+1)
		v, err := p.identity(q, raw, b.Code, b.Name)
		if err != nil {
			fail(label, model.ErrProtocol, err)
			continue
		}
		v.Row, v.Total, v.Received = i+1, *b.Total, received
		if seen[v.Code] {
			fail(label+".code", model.ErrData, gc.ErrKeyConflict)
		}
		seen[v.Code] = true
		v.readNumbers(q.System, raw, func(key string, kind model.ErrorKind, cause error) { fail(label+"."+key, kind, cause) })
		out.Records = append(out.Records, model.Record[SectorFlow]{Value: v})
	}
	fail("history", model.ErrNotCovered, ErrFlowCoverage)
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

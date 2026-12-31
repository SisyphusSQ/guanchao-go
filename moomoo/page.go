package moomoo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ErrUnversioned 表示多页没有可核对的一致性快照。保留已返回的原报，不能据此声称无重叠或缺失。
var ErrUnversioned = errors.New("moomoo: no stable buyback snapshot")

type envelope struct {
	Code *int `json:"ret_code"`
	Data *struct {
		A  json.RawMessage   `json:"a_buy_back_list"`
		HK []json.RawMessage `json:"hk_buy_back_list"`
	} `json:"data"`
	Pagination *struct {
		More *bool  `json:"has_more"`
		Key  string `json:"next_key"`
	} `json:"pagination"`
}

func business(code int) error {
	switch code {
	case 0:
		return nil
	case -3:
		return model.ErrInvalidRequest
	case -5:
		return model.ErrTransport
	case -7:
		return model.ErrNotCovered
	case -8:
		return model.ErrUnsupported
	case -9:
		return model.ErrUnauthorized
	case -11:
		return model.ErrRateLimited
	default:
		return model.ErrProtocol
	}
}

func fetch(ctx context.Context, q BuybackQuery, cursor string) (guanchao.Page[Buyback], error) {
	var page guanchao.Page[Buyback]
	params := url.Values{"limit": {strconv.Itoa(q.Limit)}}
	if cursor != "" {
		params.Set("next_key", cursor)
	}
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: prefix + q.symbol() + path + "?" + params.Encode(), RequireAuth: true})
	if err != nil {
		return page, err
	}
	at, err := quotereport.Received(r)
	if err != nil {
		return page, err
	}
	var e envelope
	if strictjson.DecodeExtensible(r.Body, &e) != nil || e.Code == nil {
		return page, model.ErrProtocol
	}
	if err := business(*e.Code); err != nil {
		return page, err
	}
	p := e.Pagination
	if p == nil || p.More == nil || e.Data == nil || len(e.Data.HK) > 0 || e.Data.A == nil {
		return page, model.ErrProtocol
	}
	if *p.More {
		if p.Key == "-1" || strings.TrimSpace(p.Key) == "" || p.Key == cursor {
			return page, model.NewError(model.ErrProtocol, guanchao.ErrCursor)
		}
		page.Next = p.Key
	} else if p.Key != "-1" {
		return page, model.NewError(model.ErrProtocol, guanchao.ErrCursor)
	}
	var rows []json.RawMessage
	if json.Unmarshal(e.Data.A, &rows) != nil || len(rows) > q.Limit || *p.More && len(rows) == 0 {
		return guanchao.Page[Buyback]{}, model.ErrProtocol
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &at, Coverage: model.Coverage{Market: q.ID.Market}}
	if rows == nil {
		out.Completeness = model.NotCovered
		return page, nil
	}
	fail := func(name string, kind model.ErrorKind, err error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: name, Coverage: out.Meta.Coverage, Err: model.NewError(kind, err)})
	}
	for i, raw := range rows {
		value, field, err := q.decode(raw)
		if err != nil {
			kind := model.ErrData
			if errors.Is(err, model.ErrProtocol) {
				kind = model.ErrProtocol
			}
			fail(fmt.Sprintf("row.%d.%s", i+1, field), kind, err)
			if value.Symbol == "" {
				continue
			}
		}
		out.Records = append(out.Records, model.Record[Buyback]{Value: value})
	}
	// 残缺页按 Query 约定停止，不越过错误继续读。空指针与空数组含义不同。
	if len(out.Failures) > 0 && page.Next != "" {
		page.Next = ""
		fail("pages", model.ErrNotCovered, guanchao.ErrTruncated)
	}
	if cursor != "" && page.Next == "" {
		fail("snapshot", model.ErrNotCovered, ErrUnversioned)
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return page, nil
}
